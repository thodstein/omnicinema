// Package streams implements the stream resolution pipeline (torrent search +
// scoring + ranking) and TorrServer playback registration with device RAM
// profiles.
package streams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/release"
	"github.com/thodstein/omnicinema/backend/internal/scoring"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

// ErrNoMatch marks a balancer response where the source answered successfully
// but no matching title/episode exists. It is not a source health failure and
// must not trip the circuit breaker.
var ErrNoMatch = errors.New("ничего не найдено")

// StreamOption mirrors the StreamOption schema in openapi.yaml.
type StreamOption struct {
	SourceID     string            `json:"source_id"`
	ProviderName string            `json:"provider_name"`
	SourceType   string            `json:"source_type"`
	Title        string            `json:"title"`
	Quality      string            `json:"quality"`
	SizeBytes    int64             `json:"size_bytes"`
	Seeders      *int              `json:"seeders,omitempty"`
	VoiceStudio  *string           `json:"voice_studio,omitempty"`
	HasRUSubs    bool              `json:"has_ru_subs"`
	MagnetURI    *string           `json:"magnet_uri,omitempty"`
	PlayURL      string            `json:"play_url"`
	Headers      map[string]string `json:"headers,omitempty"`
	// FallbackURLs lists equivalent mirror URLs for the same stream (e.g.
	// Alloha CDN "url1 or url2"); the client retries them in order before
	// switching to another source.
	FallbackURLs []string `json:"fallback_urls,omitempty"`
	HealthScore  float64  `json:"health_score"`
	LowSeeders   bool     `json:"-"`
}

// ResolveRequest is the body of POST /api/v1/streams/resolve.
type ResolveRequest struct {
	MediaID         string `json:"media_id"`
	Title           string `json:"title"`
	OriginalTitle   string `json:"original_title"`
	IMDBID          string `json:"imdb_id"`
	Category        string `json:"category"`
	PreferredStudio string `json:"preferred_studio"`
	ProfileType     string `json:"profile_type"`
	Year            int    `json:"year"`
	Season          int    `json:"season"`
	Episode         int    `json:"episode"`
	KPID            int    `json:"kp_id,omitempty"`
	SourceURL       string `json:"source_url,omitempty"`
}

type resolveCacheEntry struct {
	options []StreamOption
	expires time.Time
	// pending lists the balancers cut off by the shared resolve deadline.
	// A follow-up resolve after partialTopUpGrace re-queries only these and
	// merges their options into the cached partial list.
	pending   []string
	createdAt time.Time
}

// Resolver performs parallel multi-source lookup with a hard timeout and a
// short dynamic TTL cache (TZ §2.1: 5 minutes for dynamic data).
type Resolver struct {
	searchers  []torrents.Searcher
	balancers  []Balancer
	tracker    *health.Tracker
	timeout    time.Duration
	ttl        time.Duration
	now        func() time.Time
	mu         sync.Mutex
	cache      map[string]resolveCacheEntry
	persistent *cache.Store
	cfgMu      sync.RWMutex
	balVersion atomic.Uint64
	excluded   map[string]bool
	namespace  string
	// topUpBudget overrides partialTopUpBudget (tests only).
	topUpBudget time.Duration
}

// SetBalancers atomically replaces HTTP/HLS balancers (manifest hot reload)
// and invalidates cached resolve results.
func (r *Resolver) SetBalancers(balancers ...Balancer) *Resolver {
	copied := make([]Balancer, len(balancers))
	copy(copied, balancers)
	r.cfgMu.Lock()
	r.balancers = copied
	r.balVersion.Add(1)
	r.invalidateCacheLocked()
	r.cfgMu.Unlock()
	return r
}

// SetSearchers atomically replaces torrent aggregators (manifest hot reload)
// and invalidates cached resolve results.
func (r *Resolver) SetSearchers(searchers ...torrents.Searcher) *Resolver {
	copied := make([]torrents.Searcher, 0, len(searchers))
	for _, searcher := range searchers {
		if searcher != nil {
			copied = append(copied, searcher)
		}
	}
	r.cfgMu.Lock()
	r.searchers = copied
	r.balVersion.Add(1)
	r.invalidateCacheLocked()
	r.cfgMu.Unlock()
	return r
}

func (r *Resolver) copySearchers() []torrents.Searcher {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	out := make([]torrents.Searcher, len(r.searchers))
	copy(out, r.searchers)
	return out
}

// SetExcludedTrackers defines tracker names whose results must never appear
// in the general resolve pipeline (isolated 18+ Vault indexers). The cache
// generation is bumped so persistent SQLite entries from before the change can
// never be served.
func (r *Resolver) SetExcludedTrackers(names ...string) *Resolver {
	excluded := make(map[string]bool, len(names))
	for _, name := range names {
		if normalized := strings.ToLower(strings.TrimSpace(name)); normalized != "" {
			excluded[normalized] = true
		}
	}
	r.cfgMu.Lock()
	r.excluded = excluded
	r.balVersion.Add(1)
	r.invalidateCacheLocked()
	r.cfgMu.Unlock()
	return r
}

// SetCacheNamespace scopes persistent cache keys to a manifest generation so
// stale entries from a previous manifest/provider set are never served after
// restart or hot reload.
func (r *Resolver) SetCacheNamespace(namespace string) *Resolver {
	r.cfgMu.Lock()
	r.namespace = strings.TrimSpace(namespace)
	r.balVersion.Add(1)
	r.invalidateCacheLocked()
	r.cfgMu.Unlock()
	return r
}

func (r *Resolver) isExcludedTracker(tracker string) bool {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.excluded[strings.ToLower(strings.TrimSpace(tracker))]
}

func (r *Resolver) invalidateCache() {
	r.mu.Lock()
	r.cache = make(map[string]resolveCacheEntry)
	r.mu.Unlock()
}

// invalidateCacheLocked clears the in-memory cache while cfgMu is held.
func (r *Resolver) invalidateCacheLocked() {
	r.mu.Lock()
	r.cache = make(map[string]resolveCacheEntry)
	r.mu.Unlock()
}

func (r *Resolver) copyBalancers() []Balancer {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	out := make([]Balancer, len(r.balancers))
	copy(out, r.balancers)
	return out
}

// WithCacheStore enables the persistent SQLite write-through cache (survives restarts).
func (r *Resolver) WithCacheStore(store *cache.Store) *Resolver {
	r.persistent = store
	return r
}

// Balancer is implemented by HTTP/HLS balancer adapters (Kodik, Rezka, Collaps, Alloha).
type Balancer interface {
	ID() string
	Search(ctx context.Context, query string) ([]StreamOption, error)
}

// RequestBalancer is an optional richer contract: adapters that can use
// original title, IMDB id, year, season and episode receive the full request.
type RequestBalancer interface {
	ID() string
	SearchRequest(ctx context.Context, req ResolveRequest) ([]StreamOption, error)
}

// ApplicableBalancer is an optional contract for adapters that only serve a
// subset of requests (e.g. YTS movies only, Dailymotion/AniLibria by id).
// Inapplicable balancers are skipped before any goroutine or health failure is
// recorded.
type ApplicableBalancer interface {
	AppliesTo(req ResolveRequest) bool
}

// BalancerHealthID returns the health-tracker key of a balancer. The prefix
// avoids collisions with catalog metadata providers sharing the same id.
func BalancerHealthID(id string) string {
	return "balancer:" + strings.TrimSpace(id)
}

// WithBalancers registers HTTP/HLS fallback balancers queried in parallel with torrent aggregators.
func (r *Resolver) WithBalancers(balancers ...Balancer) *Resolver {
	r.cfgMu.Lock()
	r.balancers = append(r.balancers, balancers...)
	r.cfgMu.Unlock()
	return r
}

// NewResolver creates a stream resolver.
func NewResolver(searchers []torrents.Searcher, tracker *health.Tracker, timeout time.Duration) *Resolver {
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	copied := make([]torrents.Searcher, 0, len(searchers))
	for _, searcher := range searchers {
		if searcher != nil {
			copied = append(copied, searcher)
		}
	}
	return &Resolver{
		searchers: copied,
		tracker:   tracker,
		timeout:   timeout,
		ttl:       5 * time.Minute,
		now:       time.Now,
		cache:     make(map[string]resolveCacheEntry),
	}
}

func (r *Resolver) cacheKey(req ResolveRequest, preferred string) string {
	r.cfgMu.RLock()
	namespace := r.namespace
	r.cfgMu.RUnlock()
	return strings.Join([]string{
		namespace,
		fmt.Sprintf("v%d", r.balVersion.Load()),
		strings.ToLower(strings.TrimSpace(req.Title)),
		strings.ToLower(strings.TrimSpace(req.OriginalTitle)),
		strings.ToLower(strings.TrimSpace(req.MediaID)),
		strings.ToLower(strings.TrimSpace(req.SourceURL)),
		preferred,
		strings.ToLower(strings.TrimSpace(req.IMDBID)),
		fmt.Sprintf("%d|%d|%d|%d", req.Year, req.Season, req.Episode, req.KPID),
		strings.ToLower(strings.TrimSpace(req.Category)),
		// The same title may resolve differently for standard and kids profiles:
		// balancers such as OK.ru/PeerTube/Rutube reject kids via AppliesTo, so a
		// shared cache entry would leak standard-only options into the kids UI.
		strings.ToLower(strings.TrimSpace(req.ProfileType)),
	}, "|")
}

func (r *Resolver) cached(key string) (resolveCacheEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.cache[key]
	if ok && r.now().Before(entry.expires) {
		out := resolveCacheEntry{
			options:   make([]StreamOption, len(entry.options)),
			expires:   entry.expires,
			createdAt: entry.createdAt,
		}
		copy(out.options, entry.options)
		if len(entry.pending) > 0 {
			out.pending = append([]string(nil), entry.pending...)
		}
		return out, true
	}
	if r.persistent != nil {
		if data, found, err := r.persistent.Get(context.Background(), "resolve:"+key); err == nil && found {
			var options []StreamOption
			if json.Unmarshal(data, &options) == nil {
				return resolveCacheEntry{options: options, expires: r.now().Add(r.ttl)}, true
			}
		}
	}
	return resolveCacheEntry{}, false
}

// partialResolveTTL caps how long a resolve result is cached when a balancer
// hit the shared resolve deadline: the user can retry shortly afterwards and
// recover the timed-out source instead of being stuck with the partial list
// for the full cache TTL.
const partialResolveTTL = 30 * time.Second

// partialTopUpGrace is how long a cached partial result is served as-is
// before a repeat request re-queries its pending balancers. Adapters with a
// slow warm-up (Rezka's community proxy chain) finish in the background
// during this window, so the top-up answers from their cache.
const partialTopUpGrace = 1500 * time.Millisecond

// partialTopUpBudget bounds how long a top-up request waits for the pending
// balancers; it stays well inside the shared resolve deadline.
const partialTopUpBudget = 2000 * time.Millisecond

func (r *Resolver) store(key string, options []StreamOption, ttl time.Duration, pending []string) {
	if ttl <= 0 {
		return
	}
	now := r.now()
	stored := make([]StreamOption, len(options))
	copy(stored, options)
	var pendingCopy []string
	if len(pending) > 0 {
		pendingCopy = append([]string(nil), pending...)
	}
	r.mu.Lock()
	r.cache[key] = resolveCacheEntry{
		options:   stored,
		expires:   now.Add(ttl),
		pending:   pendingCopy,
		createdAt: now,
	}
	r.mu.Unlock()
	// Partial entries live in memory only: the pending sources must stay
	// attached to the entry so a top-up can finish them.
	if r.persistent != nil && len(pendingCopy) == 0 {
		if data, err := json.Marshal(options); err == nil {
			_ = r.persistent.Set(context.Background(), "resolve:"+key, data, ttl)
		}
	}
}

// Resolve queries all searchers concurrently and returns ranked StreamOptions.
// Partial provider failures are tolerated; the hard deadline is the manifest
// failover_policy.timeout_ms.
func (r *Resolver) Resolve(ctx context.Context, req ResolveRequest) ([]StreamOption, error) {
	options, _, err := r.ResolveDetailed(ctx, req)
	return options, err
}

// ResolveDetailed is Resolve plus the partial flag: it reports true when a
// balancer was cut off by the shared deadline. Such a balancer's options can
// still arrive on a follow-up request once the source has warmed up: the
// partial result is cached briefly together with the pending balancer IDs,
// and the next resolve (after partialTopUpGrace) re-queries only those and
// merges their options into the cached list.
func (r *Resolver) ResolveDetailed(ctx context.Context, req ResolveRequest) ([]StreamOption, bool, error) {
	query := strings.TrimSpace(strings.Join(nonEmpty(req.Title, req.OriginalTitle), " "))
	if query == "" {
		return nil, false, errors.New("не указано название для поиска")
	}
	if strings.EqualFold(strings.TrimSpace(req.Category), "adult") {
		return nil, false, errors.New("контент для взрослых доступен только через Vault")
	}
	searchers := r.copySearchers()
	if len(searchers) == 0 && len(r.copyBalancers()) == 0 {
		return nil, false, errors.New("не настроены торрент-агрегаторы и балансеры")
	}
	preferred := release.NormalizeStudio(req.PreferredStudio)
	key := r.cacheKey(req, preferred)
	if entry, ok := r.cached(key); ok {
		if len(entry.pending) > 0 && r.now().Sub(entry.createdAt) >= partialTopUpGrace {
			return r.topUpPartial(ctx, key, entry, req)
		}
		return entry.options, len(entry.pending) > 0, nil
	}
	groupCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var group errgroup.Group
	type hit struct {
		searcher string
		results  []torrents.Result
		latency  int
		ok       bool
	}
	type balHit struct {
		id       string
		options  []StreamOption
		latency  int
		ok       bool
		timedOut bool
	}
	hits := make([]hit, len(searchers))
	balancers := r.copyBalancers()
	bhits := make([]balHit, len(balancers))
	var balancerTimedOut atomic.Bool
	for i, searcher := range searchers {
		i, searcher := i, searcher
		if r.tracker != nil && !r.tracker.IsAvailable(searcher.ID()) {
			continue
		}
		group.Go(func() error {
			started := time.Now()
			results, err := searcher.Search(groupCtx, query)
			latency := int(time.Since(started).Milliseconds())
			if err != nil {
				if r.tracker != nil {
					r.tracker.RecordFailure(searcher.ID(), err)
				}
				return nil
			}
			if r.tracker != nil {
				r.tracker.RecordSuccess(searcher.ID(), time.Since(started))
			}
			hits[i] = hit{searcher: searcher.ID(), results: results, latency: latency, ok: true}
			return nil
		})
	}
	// HTTP/HLS/torrent balancers run in parallel with torrent aggregators in the same hard deadline.
	for i, balancer := range balancers {
		i, balancer := i, balancer
		if applicable, ok := balancer.(ApplicableBalancer); ok && !applicable.AppliesTo(req) {
			continue
		}
		trackerID := BalancerHealthID(balancer.ID())
		if r.tracker != nil && !r.tracker.IsAvailable(trackerID) {
			continue
		}
		group.Go(func() error {
			started := time.Now()
			var (
				found []StreamOption
				err   error
			)
			if rich, ok := balancer.(RequestBalancer); ok {
				found, err = rich.SearchRequest(groupCtx, req)
			} else {
				found, err = balancer.Search(groupCtx, query)
			}
			latency := int(time.Since(started).Milliseconds())
			if err != nil {
				if errors.Is(err, ErrNoMatch) {
					if r.tracker != nil {
						r.tracker.RecordSuccess(trackerID, time.Since(started))
					}
					bhits[i] = balHit{id: balancer.ID(), latency: latency, ok: true}
					return nil
				}
				if ctx.Err() == nil && errors.Is(groupCtx.Err(), context.DeadlineExceeded) {
					// The shared resolve deadline is not a source failure: a
					// slow-but-healthy adapter (Rezka's worker chain) keeps its
					// circuit closed and is topped up on the next request.
					balancerTimedOut.Store(true)
					bhits[i] = balHit{id: balancer.ID(), latency: latency, timedOut: true}
					return nil
				}
				if r.tracker != nil {
					r.tracker.RecordFailure(trackerID, err)
				}
				return nil
			}
			if r.tracker != nil {
				r.tracker.RecordSuccess(trackerID, time.Since(started))
			}
			bhits[i] = balHit{id: balancer.ID(), options: found, latency: latency, ok: true}
			return nil
		})
	}
	_ = group.Wait()

	seen := map[string]bool{}
	options := make([]StreamOption, 0)
	successes := 0
	for _, h := range hits {
		if !h.ok {
			continue
		}
		successes++
		for _, res := range h.results {
			// Strict Vault isolation: adult-only indexers never leak into the
			// general resolve stream or its persistent cache.
			if r.isExcludedTracker(res.Tracker) {
				continue
			}
			key := strings.ToLower(res.MagnetURI)
			if seen[key] {
				continue
			}
			seen[key] = true
			info := release.Parse(res.Title)
			quality := info.Quality
			dubMatch := preferred != "" && info.VoiceStudio != "" && release.NormalizeStudio(info.VoiceStudio) == preferred
			score := scoring.Score(res.Seeders, quality, dubMatch, h.latency)
			seeders := res.Seeders
			magnet := res.MagnetURI
			sourceID := h.searcher + ":" + res.InfoHash
			if res.InfoHash == "" {
				sourceID = h.searcher + ":" + fmt.Sprintf("%d", len(options))
			}
			option := StreamOption{
				SourceID:     sourceID,
				ProviderName: res.Tracker,
				SourceType:   "torrent",
				Title:        res.Title,
				Quality:      quality,
				SizeBytes:    res.SizeBytes,
				Seeders:      &seeders,
				HasRUSubs:    info.HasRUSubs,
				MagnetURI:    &magnet,
				PlayURL:      res.MagnetURI,
				HealthScore:  score,
				LowSeeders:   scoring.IsLowSeed(res.Seeders),
			}
			if info.VoiceStudio != "" {
				studio := info.VoiceStudio
				option.VoiceStudio = &studio
			}
			options = append(options, option)
		}
	}
	seenPlayURL := map[string]bool{}
	for _, bh := range bhits {
		if !bh.ok {
			continue
		}
		successes++
		options = appendBalancerOptions(options, bh.id, bh.options, bh.latency, seenPlayURL)
	}
	if successes == 0 {
		return nil, false, errors.New("ни один источник потоков не ответил")
	}
	pending := make([]string, 0, len(bhits))
	for _, bh := range bhits {
		if bh.timedOut && bh.id != "" {
			pending = append(pending, bh.id)
		}
	}
	rankStreamOptions(options)
	if len(options) > 60 {
		options = options[:60]
	}
	ttl := r.ttl
	timedOut := len(pending) > 0 || balancerTimedOut.Load() ||
		(ctx.Err() == nil && errors.Is(groupCtx.Err(), context.DeadlineExceeded))
	if timedOut && ttl > partialResolveTTL {
		ttl = partialResolveTTL
	}
	r.store(key, options, ttl, pending)
	result := make([]StreamOption, len(options))
	copy(result, options)
	return result, len(pending) > 0, nil
}

// appendBalancerOptions applies the shared balancer-option sanitisation and
// cross-balancer dedupe (extracted so the partial top-up uses the same rules).
func appendBalancerOptions(dst []StreamOption, balancerID string, incoming []StreamOption, latency int, seenPlayURL map[string]bool) []StreamOption {
	for _, opt := range incoming {
		if opt.ProviderName == "" {
			opt.ProviderName = balancerID
		}
		if opt.SourceID == "" {
			opt.SourceID = balancerID + ":" + opt.Title
		}
		opt.PlayURL = strings.TrimSpace(opt.PlayURL)
		if opt.SourceType == "torrent" {
			// Torrent adapters (YTS) return magnet options. They are
			// re-validated here so malformed links never reach the client.
			magnet := opt.PlayURL
			if magnet == "" {
				continue
			}
			if _, err := TorrentInfoHash(magnet); err != nil {
				continue
			}
			if opt.MagnetURI == nil {
				opt.MagnetURI = &magnet
			}
		} else {
			if opt.PlayURL == "" || !(strings.HasPrefix(opt.PlayURL, "http://") || strings.HasPrefix(opt.PlayURL, "https://")) {
				continue
			}
			urlKey := strings.ToLower(opt.PlayURL)
			if seenPlayURL[urlKey] {
				continue
			}
			seenPlayURL[urlKey] = true
			opt.SourceType = strings.TrimSpace(opt.SourceType)
			if opt.SourceType == "" {
				opt.SourceType = "hls"
			}
			opt.LowSeeders = false
			opt.Headers = sanitizeStreamHeaders(opt.Headers)
			opt.FallbackURLs = sanitizeFallbackURLs(opt.FallbackURLs, opt.PlayURL)
			if opt.HealthScore == 0 {
				opt.HealthScore = scoring.Score(0, opt.Quality, false, latency)
			}
		}
		dst = append(dst, opt)
	}
	return dst
}

// rankStreamOptions orders the fallback matrix: healthy torrents (>=5 seeds)
// → HTTP/HLS balancers → low-seed torrents; higher score first inside a tier.
func rankStreamOptions(options []StreamOption) {
	rank := func(opt StreamOption) int {
		if opt.SourceType != "torrent" {
			return 1
		}
		if opt.LowSeeders {
			return 2
		}
		return 0
	}
	sort.SliceStable(options, func(i, j int) bool {
		ri, rj := rank(options[i]), rank(options[j])
		if ri != rj {
			return ri < rj
		}
		return options[i].HealthScore > options[j].HealthScore
	})
}

// topUpPartial re-queries only the balancers that were cut off by the shared
// deadline on the previous resolve and merges their options into the cached
// partial list. The call is bounded by partialTopUpBudget so a still-slow
// source never blocks the response: the pending list is returned unchanged
// and the client simply retries later.
func (r *Resolver) topUpPartial(ctx context.Context, key string, entry resolveCacheEntry, req ResolveRequest) ([]StreamOption, bool, error) {
	balancers := r.copyBalancers()
	byID := make(map[string]Balancer, len(balancers))
	for _, balancer := range balancers {
		byID[balancer.ID()] = balancer
	}
	targets := make([]Balancer, 0, len(entry.pending))
	for _, id := range entry.pending {
		if balancer, ok := byID[id]; ok {
			targets = append(targets, balancer)
		}
	}
	if len(targets) == 0 {
		// The pending sources are gone (manifest hot reload): the cached list
		// is as complete as it can be.
		r.store(key, entry.options, r.ttl, nil)
		return cloneStreamOptions(entry.options), false, nil
	}
	budget := r.topUpBudget
	if budget <= 0 {
		budget = partialTopUpBudget
	}
	if r.timeout > 0 && r.timeout < budget {
		budget = r.timeout
	}
	topCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	query := strings.TrimSpace(strings.Join(nonEmpty(req.Title, req.OriginalTitle), " "))
	type topHit struct {
		id       string
		options  []StreamOption
		latency  int
		ok       bool
		timedOut bool
	}
	results := make([]topHit, len(targets))
	var group errgroup.Group
	for i, balancer := range targets {
		i, balancer := i, balancer
		if applicable, ok := balancer.(ApplicableBalancer); ok && !applicable.AppliesTo(req) {
			results[i] = topHit{id: balancer.ID(), ok: true}
			continue
		}
		trackerID := BalancerHealthID(balancer.ID())
		if r.tracker != nil && !r.tracker.IsAvailable(trackerID) {
			results[i] = topHit{id: balancer.ID(), ok: true}
			continue
		}
		group.Go(func() error {
			started := time.Now()
			var (
				found []StreamOption
				err   error
			)
			if rich, ok := balancer.(RequestBalancer); ok {
				found, err = rich.SearchRequest(topCtx, req)
			} else {
				found, err = balancer.Search(topCtx, query)
			}
			latency := int(time.Since(started).Milliseconds())
			if err != nil {
				if errors.Is(err, ErrNoMatch) {
					if r.tracker != nil {
						r.tracker.RecordSuccess(trackerID, time.Since(started))
					}
					results[i] = topHit{id: balancer.ID(), ok: true}
					return nil
				}
				if ctx.Err() == nil && errors.Is(topCtx.Err(), context.DeadlineExceeded) {
					results[i] = topHit{id: balancer.ID(), latency: latency, timedOut: true}
					return nil
				}
				if r.tracker != nil {
					r.tracker.RecordFailure(trackerID, err)
				}
				// A real failure resolves the pending state: retrying it
				// within the cache window would only repeat the error.
				results[i] = topHit{id: balancer.ID(), ok: true}
				return nil
			}
			if r.tracker != nil {
				r.tracker.RecordSuccess(trackerID, time.Since(started))
			}
			results[i] = topHit{id: balancer.ID(), options: found, latency: latency, ok: true}
			return nil
		})
	}
	_ = group.Wait()
	if ctx.Err() != nil {
		return nil, true, ctx.Err()
	}
	merged := cloneStreamOptions(entry.options)
	seenPlayURL := make(map[string]bool, len(merged))
	for _, opt := range merged {
		if opt.SourceType != "torrent" {
			seenPlayURL[strings.ToLower(strings.TrimSpace(opt.PlayURL))] = true
		}
	}
	remaining := make([]string, 0, len(results))
	for _, res := range results {
		if res.timedOut {
			remaining = append(remaining, res.id)
			continue
		}
		if !res.ok {
			continue
		}
		merged = appendBalancerOptions(merged, res.id, res.options, res.latency, seenPlayURL)
	}
	rankStreamOptions(merged)
	if len(merged) > 60 {
		merged = merged[:60]
	}
	partial := len(remaining) > 0
	ttl := r.ttl
	if partial && ttl > partialResolveTTL {
		ttl = partialResolveTTL
	}
	r.store(key, merged, ttl, remaining)
	return cloneStreamOptions(merged), partial, nil
}

func cloneStreamOptions(options []StreamOption) []StreamOption {
	out := make([]StreamOption, len(options))
	copy(out, options)
	return out
}

const (
	maxFallbackURLs      = 8
	maxStreamHeaders     = 16
	maxHeaderValueLength = 1024
)

var streamHeaderNameRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func sanitizeFallbackURLs(values []string, primary string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(primary)): true}
	var out []string
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		lower := strings.ToLower(trimmed)
		if trimmed == "" || seen[lower] ||
			(!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) {
			continue
		}
		if len(out) >= maxFallbackURLs {
			break
		}
		seen[lower] = true
		out = append(out, trimmed)
	}
	return out
}

func sanitizeStreamHeaders(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		name := strings.TrimSpace(key)
		if !streamHeaderNameRe.MatchString(name) || isSensitiveHeader(name) {
			continue
		}
		if strings.ContainsAny(value, "\r\n") {
			continue
		}
		cleaned := strings.TrimSpace(value)
		if cleaned == "" || len(cleaned) > maxHeaderValueLength || len(out) >= maxStreamHeaders {
			continue
		}
		out[name] = cleaned
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isSensitiveHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie",
		"host", "content-length", "transfer-encoding", "connection":
		return true
	}
	return false
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

/* ------------------------------------------------------------------ TorrServer */

// ErrInvalidMagnet is returned for malformed magnet links.
var ErrInvalidMagnet = errors.New("некорректная magnet-ссылка: ожидается magnet:?xt=urn:btih:…")

// ErrInvalidDeviceClass is returned for unknown device_class values.
var ErrInvalidDeviceClass = errors.New("device_class должен быть mobile, desktop или tv")

// RAMProfile describes the device-adaptive TorrServer cache limits (TZ §2.3).
type RAMProfile struct {
	DeviceClass string `json:"device_class"`
	MinRAMMB    int    `json:"min_ram_mb"`
	MaxRAMMB    int    `json:"max_ram_mb"`
	ReadAheadMB int    `json:"read_ahead_mb"`
}

// RAMProfileFor returns the profile for mobile/desktop/tv.
func RAMProfileFor(deviceClass string) (RAMProfile, bool) {
	switch strings.ToLower(strings.TrimSpace(deviceClass)) {
	case "tv":
		return RAMProfile{DeviceClass: "tv", MinRAMMB: 64, MaxRAMMB: 128, ReadAheadMB: 16}, true
	case "mobile":
		return RAMProfile{DeviceClass: "mobile", MinRAMMB: 96, MaxRAMMB: 128, ReadAheadMB: 24}, true
	case "desktop":
		return RAMProfile{DeviceClass: "desktop", MinRAMMB: 512, MaxRAMMB: 512, ReadAheadMB: 96}, true
	default:
		return RAMProfile{}, false
	}
}

// TorrentInfoHash extracts the btih hash from a magnet URI (lowercase).
func TorrentInfoHash(magnet string) (string, error) {
	trimmed := strings.TrimSpace(magnet)
	if len(trimmed) == 0 || len(trimmed) > 4096 || !strings.HasPrefix(strings.ToLower(trimmed), "magnet:?") {
		return "", ErrInvalidMagnet
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", ErrInvalidMagnet
	}
	for _, xt := range parsed.Query()["xt"] {
		if strings.HasPrefix(strings.ToLower(xt), "urn:btih:") {
			hash := strings.ToLower(strings.TrimSpace(xt[len("urn:btih:"):]))
			if len(hash) >= 32 && len(hash) <= 64 {
				return hash, nil
			}
		}
	}
	return "", ErrInvalidMagnet
}

// TorrentStatus is a TorrServer /torrents entry. It accepts both MatriX.153
// (POST /torrents action=list with numeric stat / peer fields) and legacy
// responses (GET /torrents at /torrent/add).
type TorrentStatus struct {
	Title          string        `json:"title"`
	Name           string        `json:"name"`
	Hash           string        `json:"hash"`
	Stat           flexString    `json:"stat"`
	StatString     string        `json:"stat_string"`
	Seeders        int           `json:"seeders"`
	Peers          int           `json:"peers"`
	ConnectedSeed  int           `json:"connected_seeders"`
	TotalPeers     int           `json:"total_peers"`
	ActivePeers    int           `json:"active_peers"`
	DownloadSpeed  float64       `json:"download_speed"`
	UploadSpeed    float64       `json:"upload_speed"`
	PreloadedBytes int64         `json:"preloaded_bytes"`
	PreloadSize    int64         `json:"preload_size"`
	TorrentSize    int64         `json:"torrent_size"`
	FileStats      []TorrentFile `json:"file_stats"`
}

// TorrentFile is a file entry returned by MatriX.153 /torrents action=get/list.
type TorrentFile struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Length int64  `json:"length"`
}

type flexString string

// UnmarshalJSON accepts both JSON strings ("3") and numbers (3).
func (f *flexString) UnmarshalJSON(data []byte) error {
	value := strings.TrimSpace(string(data))
	if value == "" || value == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(value, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(value)
	return nil
}

// TorrServerClient talks to the TorrServer MatriX HTTP API.
type TorrServerClient struct {
	baseURL string
	http    *http.Client
}

// NewTorrServer creates a TorrServer client.
func NewTorrServer(baseURL string, httpClient *http.Client) *TorrServerClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &TorrServerClient{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), http: httpClient}
}

func (c *TorrServerClient) postRaw(ctx context.Context, path string, payload any) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func (c *TorrServerClient) postJSON(ctx context.Context, path string, payload any) error {
	status, _, err := c.postRaw(ctx, path, payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("TorrServer %s: HTTP %d", path, status)
	}
	return nil
}

func isJSONArray(body []byte) bool {
	return len(bytes.TrimSpace(body)) > 0 && bytes.TrimSpace(body)[0] == '['
}

// Add registers a magnet/torrent link in TorrServer (in-memory, not saved to
// DB). MatriX.153 uses POST /torrents {"action":"add"}; older servers use
// POST /torrent/add and are detected automatically.
func (c *TorrServerClient) Add(ctx context.Context, link, title string) error {
	if c.baseURL == "" {
		return fmt.Errorf("TORRSERVER_URL не задан")
	}
	status, body, err := c.postRaw(ctx, "/torrents", map[string]any{
		"action": "add", "link": link, "title": title, "save_to_db": false,
	})
	if err == nil && status >= 200 && status < 300 && !isJSONArray(body) {
		return nil
	}
	if err == nil && !(status == http.StatusNotFound || status == http.StatusMethodNotAllowed || (status >= 200 && status < 300 && isJSONArray(body))) {
		return fmt.Errorf("TorrServer /torrents add: HTTP %d", status)
	}
	if err != nil && status == 0 {
		return err
	}
	return c.postJSON(ctx, "/torrent/add", map[string]any{"link": link, "title": title, "save_to_db": false})
}

// List returns current TorrServer torrents (MatriX POST /torrents action=list,
// falling back to legacy GET /torrents).
func (c *TorrServerClient) List(ctx context.Context) ([]TorrentStatus, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("TORRSERVER_URL не задан")
	}
	status, body, err := c.postRaw(ctx, "/torrents", map[string]any{"action": "list"})
	if err == nil && status >= 200 && status < 300 {
		var list []TorrentStatus
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("TorrServer /torrents: %w", err)
		}
		return list, nil
	}
	if err != nil && status == 0 {
		return nil, err
	}
	if err == nil && !(status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusBadRequest) {
		return nil, fmt.Errorf("TorrServer /torrents list: HTTP %d", status)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/torrents", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("TorrServer /torrents: HTTP %d", resp.StatusCode)
	}
	var list []TorrentStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&list); err != nil {
		return nil, fmt.Errorf("TorrServer /torrents: %w", err)
	}
	return list, nil
}

// StreamURL builds the direct sequential HTTP stream URL served by TorrServer.
func (c *TorrServerClient) StreamURL(hash string, fileIndex int) string {
	params := url.Values{}
	params.Set("link", hash)
	params.Set("index", fmt.Sprintf("%d", fileIndex))
	params.Set("play", "")
	return c.baseURL + "/stream?" + params.Encode()
}

// Remove stops and removes a torrent from TorrServer (MatriX action=drop,
// falling back to legacy POST /torrent/remove).
func (c *TorrServerClient) Remove(ctx context.Context, hash string) error {
	if c.baseURL == "" {
		return fmt.Errorf("TORRSERVER_URL не задан")
	}
	status, body, err := c.postRaw(ctx, "/torrents", map[string]any{"action": "drop", "hash": hash})
	if err == nil && status >= 200 && status < 300 && !isJSONArray(body) {
		return nil
	}
	if err == nil && !(status == http.StatusNotFound || status == http.StatusMethodNotAllowed || (status >= 200 && status < 300 && isJSONArray(body))) {
		return fmt.Errorf("TorrServer /torrents drop: HTTP %d", status)
	}
	if err != nil && status == 0 {
		return err
	}
	return c.postJSON(ctx, "/torrent/remove", map[string]any{"hash": hash})
}

/* ------------------------------------------------------------------ Streamer */

// StreamRequest is the body of POST /api/v1/torrents/stream.
type StreamRequest struct {
	MagnetURI   string `json:"magnet_uri"`
	FileIndex   int    `json:"file_index"`
	DeviceClass string `json:"device_class"`
}

// TorrentStream is the response of POST /api/v1/torrents/stream.
type TorrentStream struct {
	StreamURL string        `json:"stream_url"`
	Hash      string        `json:"hash"`
	Title     string        `json:"title"`
	FileIndex int           `json:"file_index"`
	Files     []TorrentFile `json:"files,omitempty"`
	Profile   RAMProfile    `json:"cache_profile"`
	Stats     TorrentStats  `json:"cache_stats"`
}

// TorrentStats is the active TorrServer cache state.
type TorrentStats struct {
	Stat           string `json:"stat"`
	StatString     string `json:"stat_string"`
	Seeders        int    `json:"seeders"`
	Peers          int    `json:"peers"`
	DownloadSpeed  int64  `json:"download_speed"`
	UploadSpeed    int64  `json:"upload_speed"`
	PreloadedBytes int64  `json:"preloaded_bytes"`
	PreloadSize    int64  `json:"preload_size"`
}

// Streamer registers a magnet in TorrServer and returns its direct stream URL.
type Streamer struct {
	client *TorrServerClient
	sleep  func(context.Context, time.Duration) error
}

// NewStreamer creates a streamer.
func NewStreamer(client *TorrServerClient) *Streamer {
	return &Streamer{client: client, sleep: func(ctx context.Context, d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}}
}

// Stream validates the request, applies the RAM profile and registers the magnet.
func (s *Streamer) Stream(ctx context.Context, req StreamRequest) (TorrentStream, error) {
	hash, err := TorrentInfoHash(req.MagnetURI)
	if err != nil {
		return TorrentStream{}, err
	}
	if req.FileIndex < 0 {
		return TorrentStream{}, errors.New("file_index не может быть отрицательным")
	}
	profile, ok := RAMProfileFor(req.DeviceClass)
	if !ok {
		return TorrentStream{}, ErrInvalidDeviceClass
	}
	if s.client == nil || s.client.baseURL == "" {
		return TorrentStream{}, errors.New("TORRSERVER_URL не задан")
	}
	if err := s.client.Add(ctx, strings.TrimSpace(req.MagnetURI), ""); err != nil {
		return TorrentStream{}, err
	}
	var found *TorrentStatus
	for attempt := 0; attempt < 12; attempt++ {
		list, err := s.client.List(ctx)
		if err != nil {
			return TorrentStream{}, err
		}
		found = nil
		for i := range list {
			if strings.EqualFold(list[i].Hash, hash) {
				item := list[i]
				found = &item
				break
			}
		}
		if found != nil {
			statString := found.StatString
			ready := statString != "Torrent getting info" && statString != "Torrent adding download..." && string(found.Stat) != "0" && string(found.Stat) != ""
			if req.FileIndex == 0 {
				if len(found.FileStats) > 0 {
					break
				}
			} else if ready {
				break
			}
			if attempt >= 5 {
				break
			}
		}
		if err := s.sleep(ctx, 300*time.Millisecond); err != nil {
			return TorrentStream{}, err
		}
	}
	if found == nil {
		return TorrentStream{}, errors.New("TorrServer не зарегистрировал торрент вовремя")
	}
	fileIndex := req.FileIndex
	if fileIndex == 0 && len(found.FileStats) > 0 {
		fileIndex = pickTorrentFileIndex(found.FileStats)
	}
	title := found.Title
	if strings.TrimSpace(title) == "" {
		title = found.Name
	}
	return TorrentStream{
		StreamURL: s.client.StreamURL(hash, fileIndex),
		Hash:      hash,
		Title:     title,
		FileIndex: fileIndex,
		Files:     found.FileStats,
		Profile:   profile,
		Stats:     torrentStatsFromStatus(*found),
	}, nil
}

// torrentStatsFromStatus maps a TorrServer torrent entry to the API shape.
func torrentStatsFromStatus(found TorrentStatus) TorrentStats {
	seeders := found.Seeders
	if seeders == 0 {
		seeders = found.ConnectedSeed
	}
	peers := found.Peers
	if peers == 0 {
		peers = found.TotalPeers
	}
	if peers == 0 {
		peers = found.ActivePeers
	}
	return TorrentStats{
		Stat:           string(found.Stat),
		StatString:     found.StatString,
		Seeders:        seeders,
		Peers:          peers,
		DownloadSpeed:  int64(found.DownloadSpeed + 0.5),
		UploadSpeed:    int64(found.UploadSpeed + 0.5),
		PreloadedBytes: found.PreloadedBytes,
		PreloadSize:    found.PreloadSize,
	}
}

var torrentHashPattern = regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`)

// NormalizeTorrentHash trims, lowercases and validates a torrent hash
// (8..64 alphanumeric characters).
func NormalizeTorrentHash(hash string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(hash))
	if !torrentHashPattern.MatchString(normalized) {
		return "", ErrInvalidTorrentHash
	}
	return normalized, nil
}

// Stats returns the live TorrServer cache state for an active torrent hash.
// The bool result is false when the torrent is not registered in TorrServer.
func (s *Streamer) Stats(ctx context.Context, hash string) (TorrentStats, bool, error) {
	hash, err := NormalizeTorrentHash(hash)
	if err != nil {
		return TorrentStats{}, false, err
	}
	if s.client == nil || s.client.baseURL == "" {
		return TorrentStats{}, false, errors.New("TORRSERVER_URL не задан")
	}
	list, err := s.client.List(ctx)
	if err != nil {
		return TorrentStats{}, false, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Hash, hash) {
			return torrentStatsFromStatus(list[i]), true, nil
		}
	}
	return TorrentStats{}, false, nil
}

// ErrInvalidTorrentHash is returned for a malformed torrent hash query.
var ErrInvalidTorrentHash = errors.New("некорректный hash торрента")

func pickTorrentFileIndex(files []TorrentFile) int {
	bestVideoID, bestVideoSize := 0, int64(-1)
	bestAnyID, bestAnySize := 0, int64(-1)
	for _, file := range files {
		if file.ID <= 0 {
			continue
		}
		if file.Length > bestAnySize {
			bestAnyID, bestAnySize = file.ID, file.Length
		}
		lower := strings.ToLower(file.Path)
		video := false
		for _, ext := range []string{".mp4", ".mkv", ".avi", ".webm", ".mov", ".m4v", ".ts", ".m2ts"} {
			if strings.HasSuffix(lower, ext) {
				video = true
				break
			}
		}
		if video && file.Length > bestVideoSize {
			bestVideoID, bestVideoSize = file.ID, file.Length
		}
	}
	if bestVideoID > 0 {
		return bestVideoID
	}
	return bestAnyID
}

// Stop removes a torrent from TorrServer and frees its RAM buffer. The hash is
// normalized (trim/lowercase) and validated before any network call.
func (s *Streamer) Stop(ctx context.Context, hash string) error {
	normalized, err := NormalizeTorrentHash(hash)
	if err != nil {
		return err
	}
	if s.client == nil {
		return errors.New("TorrServer не настроен")
	}
	return s.client.Remove(ctx, normalized)
}
