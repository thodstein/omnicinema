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
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/release"
	"github.com/thodstein/omnicinema/backend/internal/scoring"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

// StreamOption mirrors the StreamOption schema in openapi.yaml.
type StreamOption struct {
	SourceID     string  `json:"source_id"`
	ProviderName string  `json:"provider_name"`
	SourceType   string  `json:"source_type"`
	Title        string  `json:"title"`
	Quality      string  `json:"quality"`
	SizeBytes    int64   `json:"size_bytes"`
	Seeders      *int    `json:"seeders,omitempty"`
	VoiceStudio  *string `json:"voice_studio,omitempty"`
	HasRUSubs    bool    `json:"has_ru_subs"`
	MagnetURI    *string `json:"magnet_uri,omitempty"`
	PlayURL      string  `json:"play_url"`
	HealthScore  float64 `json:"health_score"`
	LowSeeders   bool    `json:"-"`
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
}

type resolveCacheEntry struct {
	options []StreamOption
	expires time.Time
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

// WithBalancers registers HTTP/HLS fallback balancers queried in parallel with torrent aggregators.
func (r *Resolver) WithBalancers(balancers ...Balancer) *Resolver {
	r.balancers = append(r.balancers, balancers...)
	return r
}

// NewResolver creates a stream resolver.
func NewResolver(searchers []torrents.Searcher, tracker *health.Tracker, timeout time.Duration) *Resolver {
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	return &Resolver{
		searchers: searchers,
		tracker:   tracker,
		timeout:   timeout,
		ttl:       5 * time.Minute,
		now:       time.Now,
		cache:     make(map[string]resolveCacheEntry),
	}
}

func (r *Resolver) cacheKey(query, preferred string) string {
	return strings.ToLower(query) + "|" + strings.ToLower(preferred)
}

func (r *Resolver) cached(key string) ([]StreamOption, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.cache[key]
	if ok && r.now().Before(entry.expires) {
		out := make([]StreamOption, len(entry.options))
		copy(out, entry.options)
		return out, true
	}
	if r.persistent != nil {
		if data, found, err := r.persistent.Get(context.Background(), "resolve:"+key); err == nil && found {
			var options []StreamOption
			if json.Unmarshal(data, &options) == nil {
				return options, true
			}
		}
	}
	return nil, false
}

func (r *Resolver) store(key string, options []StreamOption) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ttl > 0 {
		stored := make([]StreamOption, len(options))
		copy(stored, options)
		r.cache[key] = resolveCacheEntry{options: stored, expires: r.now().Add(r.ttl)}
		if r.persistent != nil {
			if data, err := json.Marshal(options); err == nil {
				_ = r.persistent.Set(context.Background(), "resolve:"+key, data, r.ttl)
			}
		}
	}
}

// Resolve queries all searchers concurrently and returns ranked StreamOptions.
// Partial provider failures are tolerated; the hard deadline is the manifest
// failover_policy.timeout_ms.
func (r *Resolver) Resolve(ctx context.Context, req ResolveRequest) ([]StreamOption, error) {
	query := strings.TrimSpace(strings.Join(nonEmpty(req.Title, req.OriginalTitle), " "))
	if query == "" {
		return nil, errors.New("не указано название для поиска")
	}
	if len(r.searchers) == 0 && len(r.balancers) == 0 {
		return nil, errors.New("не настроены торрент-агрегаторы и балансеры")
	}
	preferred := release.NormalizeStudio(req.PreferredStudio)
	key := r.cacheKey(query, preferred)
	if cached, ok := r.cached(key); ok {
		return cached, nil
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
	hits := make([]hit, len(r.searchers))
	for i, searcher := range r.searchers {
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
	// HTTP/HLS balancers run in parallel within the same hard deadline.
	if len(r.balancers) > 0 {
		var bg errgroup.Group
		type balHit struct {
			id      string
			options []StreamOption
			latency int
			ok      bool
		}
		bhits := make([]balHit, len(r.balancers))
		for i, balancer := range r.balancers {
			i, balancer := i, balancer
			if r.tracker != nil && !r.tracker.IsAvailable(balancer.ID()) {
				continue
			}
			bg.Go(func() error {
				started := time.Now()
				found, err := balancer.Search(groupCtx, query)
				latency := int(time.Since(started).Milliseconds())
				if err != nil {
					if r.tracker != nil {
						r.tracker.RecordFailure(balancer.ID(), err)
					}
					return nil
				}
				if r.tracker != nil {
					r.tracker.RecordSuccess(balancer.ID(), time.Since(started))
				}
				bhits[i] = balHit{id: balancer.ID(), options: found, latency: latency, ok: true}
				return nil
			})
		}
		_ = bg.Wait()
		for _, bh := range bhits {
			if !bh.ok {
				continue
			}
			successes++
			for _, opt := range bh.options {
				if opt.SourceType == "" {
					opt.SourceType = "hls"
				}
				if opt.ProviderName == "" {
					opt.ProviderName = bh.id
				}
				if opt.SourceID == "" {
					opt.SourceID = bh.id + ":" + opt.Title
				}
				opt.PlayURL = strings.TrimSpace(opt.PlayURL)
				if opt.PlayURL == "" || !(strings.HasPrefix(opt.PlayURL, "http://") || strings.HasPrefix(opt.PlayURL, "https://")) {
					continue
				}
				opt.LowSeeders = false
				opt.HealthScore = scoring.Score(0, opt.Quality, false, bh.latency)
				options = append(options, opt)
			}
		}
	}
	if successes == 0 {
		return nil, errors.New("ни один источник потоков не ответил")
	}
	// TZ: seeders < 5 demotes a torrent behind healthy options; within a group
	// higher score wins.
	// Fallback matrix: healthy torrents (>=5 seeds) → HTTP/HLS balancers → low-seed torrents.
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
	if len(options) > 60 {
		options = options[:60]
	}
	r.store(key, options)
	result := make([]StreamOption, len(options))
	copy(result, options)
	return result, nil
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

// TorrentStatus is a TorrServer /torrents entry.
type TorrentStatus struct {
	Title          string `json:"title"`
	Hash           string `json:"hash"`
	Stat           string `json:"stat"`
	StatString     string `json:"stat_string"`
	Seeders        int    `json:"seeders"`
	Peers          int    `json:"peers"`
	DownloadSpeed  int64  `json:"download_speed"`
	UploadSpeed    int64  `json:"upload_speed"`
	PreloadedBytes int64  `json:"preloaded_bytes"`
	PreloadSize    int64  `json:"preload_size"`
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

func (c *TorrServerClient) postJSON(ctx context.Context, path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("TorrServer %s: HTTP %d", path, resp.StatusCode)
	}
	return nil
}

// Add registers a magnet/torrent link in TorrServer (in-memory, not saved to DB).
func (c *TorrServerClient) Add(ctx context.Context, link, title string) error {
	if c.baseURL == "" {
		return fmt.Errorf("TORRSERVER_URL не задан")
	}
	return c.postJSON(ctx, "/torrent/add", map[string]any{"link": link, "title": title, "save_to_db": false})
}

// List returns current TorrServer torrents.
func (c *TorrServerClient) List(ctx context.Context) ([]TorrentStatus, error) {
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

// Remove stops and removes a torrent from TorrServer.
func (c *TorrServerClient) Remove(ctx context.Context, hash string) error {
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
	StreamURL string       `json:"stream_url"`
	Hash      string       `json:"hash"`
	Title     string       `json:"title"`
	FileIndex int          `json:"file_index"`
	Profile   RAMProfile   `json:"cache_profile"`
	Stats     TorrentStats `json:"cache_stats"`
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
	for attempt := 0; attempt < 8; attempt++ {
		list, err := s.client.List(ctx)
		if err != nil {
			return TorrentStream{}, err
		}
		for i := range list {
			if strings.EqualFold(list[i].Hash, hash) {
				item := list[i]
				found = &item
				break
			}
		}
		if found != nil && found.StatString != "Torrent adding download..." && found.Stat != "0" {
			break
		}
		if found != nil && attempt >= 2 {
			break
		}
		if err := s.sleep(ctx, 250*time.Millisecond); err != nil {
			return TorrentStream{}, err
		}
	}
	if found == nil {
		return TorrentStream{}, errors.New("TorrServer не зарегистрировал торрент вовремя")
	}
	return TorrentStream{
		StreamURL: s.client.StreamURL(hash, req.FileIndex),
		Hash:      hash,
		Title:     found.Title,
		FileIndex: req.FileIndex,
		Profile:   profile,
		Stats: TorrentStats{
			Stat:           found.Stat,
			StatString:     found.StatString,
			Seeders:        found.Seeders,
			Peers:          found.Peers,
			DownloadSpeed:  found.DownloadSpeed,
			UploadSpeed:    found.UploadSpeed,
			PreloadedBytes: found.PreloadedBytes,
			PreloadSize:    found.PreloadSize,
		},
	}, nil
}

// Stop removes a torrent from TorrServer and frees its RAM buffer.
func (s *Streamer) Stop(ctx context.Context, hash string) error {
	if s.client == nil {
		return errors.New("TorrServer не настроен")
	}
	return s.client.Remove(ctx, hash)
}
