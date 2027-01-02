// Package intro provides skip markers (intro / credits / sponsor segments)
// from a declarative provider chain: TheIntroDB -> AniSkip -> SponsorBlock.
// It is used by the player to offer "Пропустить интро" and "Пропустить титры"
// without hardcoding external URLs.
package intro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

// ErrDisabled is returned when intro markers are disabled in the manifest.
var ErrDisabled = errors.New("маркеры интро/титров отключены в манифесте")

// ErrInvalidQuery is returned for malformed marker queries.
var ErrInvalidQuery = errors.New("некорректный запрос маркеров")

var (
	imdbPattern = regexp.MustCompile(`^tt\d{5,12}$`)
	ytPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
)

const (
	defaultProviderTimeout   = 4500 * time.Millisecond
	maxProviderTimeout       = 30 * time.Second
	defaultMarkerCacheTTL    = 12 * time.Hour
	maxProviderResponseBytes = 1 << 20
	maxMarkerMS              = 24 * 60 * 60 * 1000
	maxSegments              = 20
	theIntroDBProviderName   = "theintrodb"
	aniSkipProviderName      = "aniskip"
	sponsorBlockProviderName = "sponsorblock"
)

// Config mirrors intro_markers in sources.manifest.json.
type Config struct {
	Enabled                bool
	Provider               string
	BaseURL                string
	Timeout                time.Duration
	CacheTTL               time.Duration
	AniSkipBaseURL         string
	AniSkipTimeout         time.Duration
	SponsorBlockBaseURL    string
	SponsorBlockTimeout    time.Duration
	SponsorBlockCategories []string
}

// Segment is a skip range in milliseconds. EndMS == nil means "until the end".
// Category is set for entries in Markers.Segments (for example "intro",
// "outro", "sponsor") and omitted for the legacy intro/credits lists.
type Segment struct {
	StartMS  int    `json:"start_ms"`
	EndMS    *int   `json:"end_ms"`
	Category string `json:"category,omitempty"`
}

// Markers is the provider response shape returned to clients.
type Markers struct {
	Type     string    `json:"type,omitempty"`
	Intro    []Segment `json:"intro"`
	Credits  []Segment `json:"credits"`
	Segments []Segment `json:"segments,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Cached   bool      `json:"-"`
}

// MarkerRequest is the full marker lookup query. IMDBID/TMDBID drive
// TheIntroDB, MALID+Episode drive AniSkip and YouTubeID drives SponsorBlock.
type MarkerRequest struct {
	IMDBID           string
	TMDBID           string
	MALID            int
	Season           int
	Episode          int
	EpisodeLengthSec int
	YouTubeID        string
	Categories       []string // optional override of configured SponsorBlock categories
}

type providerResponse struct {
	Type    string    `json:"type"`
	Intro   []Segment `json:"intro"`
	Credits []Segment `json:"credits"`
}

type providerOutcome struct {
	name      string
	attempted bool
	succeeded bool
	cached    bool
	network   bool
	typ       string
	intro     []Segment
	credits   []Segment
	segments  []Segment
	err       error
}

func (o providerOutcome) produced() bool {
	return len(o.intro) > 0 || len(o.credits) > 0 || len(o.segments) > 0
}

// Service resolves and caches skip markers.
type Service struct {
	mu                  sync.RWMutex
	cfg                 Config
	clientFor           func(string) *http.Client
	persistent          *cache.Store
	now                 func() time.Time
	aniskipBreaker      *breaker
	sponsorBlockBreaker *breaker
}

// NewService creates an intro marker service. Config can be updated on manifest
// hot reload via SetConfig.
func NewService(cfg Config, clientFor func(string) *http.Client) *Service {
	normalized := normalizeConfig(cfg)
	if clientFor == nil {
		// Every provider request is bounded by context.WithTimeout; the client
		// itself carries no extra timeout so configured timeouts up to 30s work.
		clientFor = func(string) *http.Client {
			return &http.Client{}
		}
	}
	return &Service{
		cfg:                 normalized,
		clientFor:           clientFor,
		now:                 time.Now,
		aniskipBreaker:      newBreaker(defaultBreakerFailures, defaultBreakerCooldown),
		sponsorBlockBreaker: newBreaker(defaultBreakerFailures, defaultBreakerCooldown),
	}
}

func normalizeProviderTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return defaultProviderTimeout
	}
	if timeout > maxProviderTimeout {
		return maxProviderTimeout
	}
	return timeout
}

func normalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func validHTTPBaseURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if strings.Contains(raw, "REPLACE_WITH_") || strings.Contains(raw, "replace_with_") {
		return false
	}
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

func normalizeConfig(cfg Config) Config {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Provider == "" {
		cfg.Provider = theIntroDBProviderName
	}
	cfg.BaseURL = normalizeBaseURL(cfg.BaseURL)
	cfg.Timeout = normalizeProviderTimeout(cfg.Timeout)
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = defaultMarkerCacheTTL
	}
	cfg.AniSkipBaseURL = normalizeBaseURL(cfg.AniSkipBaseURL)
	cfg.AniSkipTimeout = normalizeProviderTimeout(cfg.AniSkipTimeout)
	cfg.SponsorBlockBaseURL = normalizeBaseURL(cfg.SponsorBlockBaseURL)
	cfg.SponsorBlockTimeout = normalizeProviderTimeout(cfg.SponsorBlockTimeout)
	valid, _ := NormalizeSponsorBlockCategories(cfg.SponsorBlockCategories)
	if len(valid) == 0 {
		valid = DefaultSponsorBlockCategories()
	}
	cfg.SponsorBlockCategories = valid
	return cfg
}

// WithCacheStore enables persistent SQLite caching (shared Hub cache.Store).
func (s *Service) WithCacheStore(store *cache.Store) *Service {
	s.mu.Lock()
	s.persistent = store
	s.mu.Unlock()
	return s
}

// WithClock overrides the clock used by provider circuit breakers (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.mu.Lock()
	if now == nil {
		now = time.Now
	}
	s.now = now
	s.mu.Unlock()
	return s
}

// WithBreaker overrides the auxiliary provider circuit breaker policy
// (defaults: 3 consecutive failures, 30 minutes cooldown).
func (s *Service) WithBreaker(maxFailures int, cooldown time.Duration) *Service {
	s.mu.Lock()
	if s.aniskipBreaker == nil {
		s.aniskipBreaker = newBreaker(defaultBreakerFailures, defaultBreakerCooldown)
	}
	if s.sponsorBlockBreaker == nil {
		s.sponsorBlockBreaker = newBreaker(defaultBreakerFailures, defaultBreakerCooldown)
	}
	aniskipBreaker := s.aniskipBreaker
	sponsorBlockBreaker := s.sponsorBlockBreaker
	s.mu.Unlock()
	aniskipBreaker.configure(maxFailures, cooldown)
	sponsorBlockBreaker.configure(maxFailures, cooldown)
	return s
}

// SetConfig applies manifest hot reload settings atomically.
func (s *Service) SetConfig(cfg Config) {
	s.mu.Lock()
	s.cfg = normalizeConfig(cfg)
	s.mu.Unlock()
}

func primaryConfigured(cfg Config) bool {
	return cfg.Provider == theIntroDBProviderName && validHTTPBaseURL(cfg.BaseURL)
}

func anyProviderConfigured(cfg Config) bool {
	return primaryConfigured(cfg) ||
		validHTTPBaseURL(cfg.AniSkipBaseURL) ||
		validHTTPBaseURL(cfg.SponsorBlockBaseURL)
}

// Enabled reports whether at least one provider in the chain is active and
// configured.
func (s *Service) Enabled() bool {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	return cfg.Enabled && anyProviderConfigured(cfg)
}

// Config returns the active normalized configuration (for diagnostics).
func (s *Service) Config() Config {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	if cfg.SponsorBlockCategories != nil {
		cfg.SponsorBlockCategories = append([]string(nil), cfg.SponsorBlockCategories...)
	}
	return cfg
}

func (s *Service) clockNow() time.Time {
	s.mu.RLock()
	now := s.now
	s.mu.RUnlock()
	if now == nil {
		return time.Now()
	}
	return now()
}

func (s *Service) httpClientFor(endpoint string) *http.Client {
	s.mu.RLock()
	clientFor := s.clientFor
	s.mu.RUnlock()
	if clientFor == nil {
		return &http.Client{}
	}
	if client := clientFor(endpoint); client != nil {
		return client
	}
	return http.DefaultClient
}

func (s *Service) cacheSet(ctx context.Context, store *cache.Store, key string, data []byte, ttl time.Duration) {
	if store == nil || ttl <= 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = store.Set(writeCtx, key, data, ttl)
}

func cacheKey(cfg Config, imdbID, tmdbID string, season, episode int) string {
	media := "imdb:" + imdbID
	if imdbID == "" {
		media = "tmdb:" + tmdbID
	}
	return fmt.Sprintf("intro:v1:%s:%s:s%de%d", cfg.Provider, media, season, episode)
}

// Markers returns intro/credits skip markers for a movie or an episode using
// the TheIntroDB identifiers. tmdbID accepts string (current contract) as well
// as int (legacy callers).
func (s *Service) Markers(ctx context.Context, imdbID string, tmdbID any, season, episode int) (Markers, error) {
	var tmdb string
	switch value := tmdbID.(type) {
	case nil:
		tmdb = ""
	case string:
		tmdb = value
	case int:
		tmdb = strconv.Itoa(value)
	case int64:
		tmdb = strconv.FormatInt(value, 10)
	default:
		return Markers{}, fmt.Errorf("%w: некорректный tmdb_id", ErrInvalidQuery)
	}
	return s.MarkersFor(ctx, MarkerRequest{
		IMDBID:  imdbID,
		TMDBID:  tmdb,
		Season:  season,
		Episode: episode,
	})
}

func normalizeTMDBID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id < 0 || id > 10_000_000 {
		return "", fmt.Errorf("%w: некорректный tmdb_id", ErrInvalidQuery)
	}
	if id == 0 {
		return "", nil
	}
	return strconv.Itoa(id), nil
}

func normalizeMarkerRequest(req MarkerRequest) (MarkerRequest, string, error) {
	req.IMDBID = strings.ToLower(strings.TrimSpace(req.IMDBID))
	req.YouTubeID = strings.TrimSpace(req.YouTubeID)
	if req.IMDBID != "" && !imdbPattern.MatchString(req.IMDBID) {
		return req, "", fmt.Errorf("%w: некорректный imdb_id", ErrInvalidQuery)
	}
	normalizedTMDB, err := normalizeTMDBID(req.TMDBID)
	if err != nil {
		return req, "", err
	}
	req.TMDBID = normalizedTMDB
	if req.Season < 0 || req.Season > 1000 || req.Episode < 0 || req.Episode > 10000 {
		return req, "", fmt.Errorf("%w: для сериала нужны оба параметра season и episode", ErrInvalidQuery)
	}
	if (req.Season > 0) != (req.Episode > 0) {
		// AniSkip addresses episodes by MAL id without a season component.
		aniSkipEpisodeOnly := req.MALID > 0 && req.Season == 0 && req.Episode > 0
		if !aniSkipEpisodeOnly {
			return req, "", fmt.Errorf("%w: для сериала нужны оба параметра season и episode", ErrInvalidQuery)
		}
	}
	if req.EpisodeLengthSec < 0 || req.EpisodeLengthSec > 24*3600 {
		return req, "", fmt.Errorf("%w: некорректная длительность эпизода", ErrInvalidQuery)
	}
	hasIMDB := req.IMDBID != ""
	hasTMDB := req.TMDBID != ""
	hasMAL := req.MALID > 0
	hasYouTube := ytPattern.MatchString(req.YouTubeID)
	if !hasIMDB && !hasTMDB && !hasMAL && !hasYouTube {
		return req, "", fmt.Errorf("%w: нужен imdb_id или tmdb_id", ErrInvalidQuery)
	}
	typ := "movie"
	if req.Season > 0 || (hasMAL && req.Episode > 0) {
		typ = "tv"
	}
	return req, typ, nil
}

// MarkersFor resolves markers across the configured provider chain
// (TheIntroDB -> AniSkip -> SponsorBlock). Providers run concurrently, each
// bounded by its own timeout and the parent context deadline.
func (s *Service) MarkersFor(ctx context.Context, req MarkerRequest) (Markers, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	cfg := s.cfg
	store := s.persistent
	s.mu.RUnlock()
	if !cfg.Enabled || !anyProviderConfigured(cfg) {
		return Markers{}, ErrDisabled
	}
	normalized, defaultType, err := normalizeMarkerRequest(req)
	if err != nil {
		return Markers{}, err
	}
	req = normalized

	usePrimary := primaryConfigured(cfg) &&
		(req.IMDBID != "" || req.TMDBID != "") &&
		!(req.Season == 0 && req.Episode > 0)
	useAniSkip := validHTTPBaseURL(cfg.AniSkipBaseURL) && req.MALID > 0 && req.Episode > 0
	sponsorBlockCategories, categoriesValid := resolveSponsorBlockCategories(cfg, req)
	useSponsorBlock := validHTTPBaseURL(cfg.SponsorBlockBaseURL) &&
		ytPattern.MatchString(req.YouTubeID) && categoriesValid

	var (
		primaryOutcome      providerOutcome
		aniSkipOutcome      providerOutcome
		sponsorBlockOutcome providerOutcome
		wg                  sync.WaitGroup
	)
	if usePrimary {
		wg.Add(1)
		go func() {
			defer wg.Done()
			primaryOutcome = s.fetchTheIntroDB(ctx, cfg, store, req, defaultType)
		}()
	}
	if useAniSkip {
		lengthSec := req.EpisodeLengthSec
		if lengthSec < 0 {
			lengthSec = 0
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			aniSkipOutcome = s.fetchAniSkip(ctx, cfg, store, req, lengthSec)
		}()
	}
	if useSponsorBlock {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sponsorBlockOutcome = s.fetchSponsorBlock(ctx, cfg, store, req, sponsorBlockCategories)
		}()
	}
	wg.Wait()

	outcomes := []providerOutcome{primaryOutcome, aniSkipOutcome, sponsorBlockOutcome}
	auxProduced := aniSkipOutcome.produced() || sponsorBlockOutcome.produced()
	if primaryOutcome.attempted && primaryOutcome.err != nil && !auxProduced {
		return Markers{}, joinOutcomeErrors(outcomes)
	}
	attempted := 0
	failed := 0
	for _, outcome := range outcomes {
		if !outcome.attempted {
			continue
		}
		attempted++
		if outcome.err != nil {
			failed++
		}
	}
	if attempted > 0 && failed == attempted {
		return Markers{}, joinOutcomeErrors(outcomes)
	}
	return combineOutcomes(defaultType, outcomes), nil
}

func joinOutcomeErrors(outcomes []providerOutcome) error {
	errs := make([]error, 0, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.err != nil {
			errs = append(errs, outcome.err)
		}
	}
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return errs[0]
	default:
		return errors.Join(errs...)
	}
}

func (s *Service) fetchTheIntroDB(ctx context.Context, cfg Config, store *cache.Store, req MarkerRequest, defaultType string) providerOutcome {
	out := providerOutcome{name: theIntroDBProviderName, attempted: true}
	key := cacheKey(cfg, req.IMDBID, req.TMDBID, req.Season, req.Episode)
	if store != nil {
		if data, found, err := store.Get(ctx, key); err == nil && found {
			var cached providerResponse
			if json.Unmarshal(data, &cached) == nil {
				parsed := sanitize(cached)
				out.succeeded = true
				out.cached = true
				out.typ = parsed.Type
				out.intro = parsed.Intro
				out.credits = parsed.Credits
				out.segments = taggedMarkerSegments(parsed.Intro, parsed.Credits)
				return out
			}
		}
	}
	out.network = true

	query := url.Values{}
	if req.IMDBID != "" {
		query.Set("imdb_id", req.IMDBID)
	} else {
		query.Set("tmdb_id", req.TMDBID)
	}
	if req.Season > 0 {
		query.Set("season", strconv.Itoa(req.Season))
		query.Set("episode", strconv.Itoa(req.Episode))
	}
	endpoint := cfg.BaseURL + "/media?" + query.Encode()
	reqCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		out.err = err
		return out
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := s.httpClientFor(endpoint).Do(httpReq)
	if err != nil {
		out.err = fmt.Errorf("провайдер маркеров недоступен: %w", err)
		return out
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// No markers for this title is a normal answer; empty results are not
		// cached so newly added markers (or auxiliary providers) can be fetched.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		out.succeeded = true
		return out
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		out.err = fmt.Errorf("провайдер маркеров вернул HTTP %d", resp.StatusCode)
		return out
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderResponseBytes))
	if err != nil {
		out.err = fmt.Errorf("не удалось прочитать ответ маркеров: %w", err)
		return out
	}
	var raw providerResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		out.err = fmt.Errorf("некорректный ответ провайдера маркеров: %w", err)
		return out
	}
	parsed := sanitize(raw)
	if parsed.Type == "" {
		parsed.Type = defaultType
	}
	out.succeeded = true
	out.typ = parsed.Type
	out.intro = parsed.Intro
	out.credits = parsed.Credits
	out.segments = taggedMarkerSegments(parsed.Intro, parsed.Credits)
	if len(parsed.Intro)+len(parsed.Credits) > 0 && store != nil {
		if data, err := json.Marshal(parsed); err == nil {
			s.cacheSet(ctx, store, key, data, cfg.CacheTTL)
		}
	}
	return out
}

func taggedMarkerSegments(intro, credits []Segment) []Segment {
	segments := make([]Segment, 0, len(intro)+len(credits))
	for _, seg := range intro {
		segments = append(segments, Segment{StartMS: seg.StartMS, EndMS: seg.EndMS, Category: "intro"})
	}
	for _, seg := range credits {
		segments = append(segments, Segment{StartMS: seg.StartMS, EndMS: seg.EndMS, Category: "outro"})
	}
	return segments
}

func cloneSegment(seg Segment, category string) Segment {
	out := Segment{StartMS: seg.StartMS, Category: category}
	if seg.EndMS != nil {
		end := *seg.EndMS
		out.EndMS = &end
	}
	return out
}

func segmentEndValue(seg Segment) int {
	if seg.EndMS == nil {
		return -1
	}
	return *seg.EndMS
}

func segmentRangeKey(seg Segment) string {
	return fmt.Sprintf("%d:%d", seg.StartMS, segmentEndValue(seg))
}

func segmentFullKey(seg Segment) string {
	return fmt.Sprintf("%d:%d:%s", seg.StartMS, segmentEndValue(seg), seg.Category)
}

func combineOutcomes(defaultType string, outcomes []providerOutcome) Markers {
	typ := defaultType
	if typ == "" {
		typ = "movie"
	}
	for _, outcome := range outcomes {
		if outcome.typ != "" {
			typ = outcome.typ
			break
		}
	}
	intro := []Segment{}
	credits := []Segment{}
	segments := []Segment{}
	seenIntro := make(map[string]bool)
	seenCredits := make(map[string]bool)
	seenSegments := make(map[string]bool)
	anyCached := false
	networkUsed := false

	addSegment := func(seg Segment) {
		key := segmentFullKey(seg)
		if seenSegments[key] {
			return
		}
		seenSegments[key] = true
		segments = append(segments, seg)
	}

	for _, outcome := range outcomes {
		if outcome.cached {
			anyCached = true
		}
		if outcome.network {
			networkUsed = true
		}
		for _, seg := range outcome.intro {
			clean := cloneSegment(seg, "")
			key := segmentRangeKey(clean)
			if !seenIntro[key] {
				seenIntro[key] = true
				intro = append(intro, clean)
			}
			addSegment(cloneSegment(seg, "intro"))
		}
		for _, seg := range outcome.credits {
			clean := cloneSegment(seg, "")
			key := segmentRangeKey(clean)
			if !seenCredits[key] {
				seenCredits[key] = true
				credits = append(credits, clean)
			}
			addSegment(cloneSegment(seg, "outro"))
		}
		for _, seg := range outcome.segments {
			addSegment(cloneSegment(seg, seg.Category))
		}
	}
	sort.SliceStable(segments, func(i, j int) bool {
		if segments[i].StartMS != segments[j].StartMS {
			return segments[i].StartMS < segments[j].StartMS
		}
		ei, ej := segmentEndValue(segments[i]), segmentEndValue(segments[j])
		if ei != ej {
			return ei < ej
		}
		return segments[i].Category < segments[j].Category
	})

	providerNames := make([]string, 0, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.produced() {
			providerNames = append(providerNames, outcome.name)
		}
	}
	if len(providerNames) == 0 {
		for _, outcome := range outcomes {
			if outcome.attempted && outcome.err == nil && outcome.succeeded {
				providerNames = append(providerNames, outcome.name)
			}
		}
	}
	markers := Markers{
		Type:     typ,
		Intro:    intro,
		Credits:  credits,
		Provider: strings.Join(providerNames, "+"),
		Cached:   !networkUsed && anyCached,
	}
	if len(segments) > 0 {
		markers.Segments = segments
	}
	return markers
}

func sanitize(raw providerResponse) providerResponse {
	out := providerResponse{Type: strings.TrimSpace(raw.Type), Intro: []Segment{}, Credits: []Segment{}}
	normalize := func(items []Segment) []Segment {
		result := make([]Segment, 0, len(items))
		for _, seg := range items {
			if seg.StartMS < 0 || seg.StartMS > maxMarkerMS {
				continue
			}
			var endCopy *int
			if seg.EndMS != nil {
				if *seg.EndMS <= seg.StartMS || *seg.EndMS > maxMarkerMS {
					continue
				}
				value := *seg.EndMS
				endCopy = &value
			}
			result = append(result, Segment{StartMS: seg.StartMS, EndMS: endCopy})
			if len(result) >= maxSegments {
				break
			}
		}
		return result
	}
	out.Intro = normalize(raw.Intro)
	out.Credits = normalize(raw.Credits)
	return out
}
