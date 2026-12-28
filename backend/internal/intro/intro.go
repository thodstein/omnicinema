// Package intro provides skip markers (intro / credits) from a declarative
// TheIntroDB-compatible provider. It is used by the player to offer
// "Пропустить интро" and "Пропустить титры" without hardcoding external URLs.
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

var imdbPattern = regexp.MustCompile(`^tt\d{5,12}$`)

// Config mirrors intro_markers in sources.manifest.json.
type Config struct {
	Enabled  bool
	Provider string
	BaseURL  string
	Timeout  time.Duration
	CacheTTL time.Duration
}

// Segment is a skip range in milliseconds. EndMS == nil means "until the end".
type Segment struct {
	StartMS int  `json:"start_ms"`
	EndMS   *int `json:"end_ms"`
}

// Markers is the provider response shape returned to clients.
type Markers struct {
	Type     string    `json:"type,omitempty"`
	Intro    []Segment `json:"intro"`
	Credits  []Segment `json:"credits"`
	Provider string    `json:"provider,omitempty"`
	Cached   bool      `json:"-"`
}

type providerResponse struct {
	Type    string    `json:"type"`
	Intro   []Segment `json:"intro"`
	Credits []Segment `json:"credits"`
}

// Service resolves and caches skip markers.
type Service struct {
	mu         sync.RWMutex
	cfg        Config
	clientFor  func(string) *http.Client
	persistent *cache.Store
	now        func() time.Time
}

// NewService creates an intro marker service. Config can be updated on manifest
// hot reload via SetConfig.
func NewService(cfg Config, clientFor func(string) *http.Client) *Service {
	normalized := normalizeConfig(cfg)
	if clientFor == nil {
		clientFor = func(string) *http.Client {
			return &http.Client{Timeout: 4 * time.Second}
		}
	}
	return &Service{
		cfg:       normalized,
		clientFor: clientFor,
		now:       time.Now,
	}
}

func normalizeConfig(cfg Config) Config {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Provider == "" {
		cfg.Provider = "theintrodb"
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = 4500 * time.Millisecond
	}
	if cfg.Timeout > 15*time.Second {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 12 * time.Hour
	}
	return cfg
}

// WithCacheStore enables persistent SQLite caching (shared Hub cache.Store).
func (s *Service) WithCacheStore(store *cache.Store) *Service {
	s.mu.Lock()
	s.persistent = store
	s.mu.Unlock()
	return s
}

// SetConfig applies manifest hot reload settings atomically.
func (s *Service) SetConfig(cfg Config) {
	s.mu.Lock()
	s.cfg = normalizeConfig(cfg)
	s.mu.Unlock()
}

// Enabled reports whether the provider is active and configured.
func (s *Service) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Enabled && s.cfg.Provider == "theintrodb" && strings.HasPrefix(s.cfg.BaseURL, "http")
}

// Config returns the active normalized configuration (for diagnostics).
func (s *Service) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func cacheKey(cfg Config, imdbID string, tmdbID, season, episode int) string {
	media := "imdb:" + imdbID
	if imdbID == "" {
		media = "tmdb:" + strconv.Itoa(tmdbID)
	}
	return fmt.Sprintf("intro:v1:%s:%s:s%de%d", cfg.Provider, media, season, episode)
}

// Markers returns intro/credits skip markers for a movie or an episode.
func (s *Service) Markers(ctx context.Context, imdbID string, tmdbID, season, episode int) (Markers, error) {
	s.mu.RLock()
	cfg := s.cfg
	persistent := s.persistent
	s.mu.RUnlock()
	if !cfg.Enabled || cfg.Provider != "theintrodb" || !strings.HasPrefix(cfg.BaseURL, "http") {
		return Markers{}, ErrDisabled
	}
	imdbID = strings.ToLower(strings.TrimSpace(imdbID))
	if imdbID != "" && !imdbPattern.MatchString(imdbID) {
		return Markers{}, fmt.Errorf("%w: некорректный imdb_id", ErrInvalidQuery)
	}
	if tmdbID < 0 || tmdbID > 10_000_000 {
		return Markers{}, fmt.Errorf("%w: некорректный tmdb_id", ErrInvalidQuery)
	}
	if imdbID == "" && tmdbID == 0 {
		return Markers{}, fmt.Errorf("%w: нужен imdb_id или tmdb_id", ErrInvalidQuery)
	}
	if season < 0 || season > 1000 || episode < 0 || episode > 10000 || (season > 0) != (episode > 0) {
		return Markers{}, fmt.Errorf("%w: для сериала нужны оба параметра season и episode", ErrInvalidQuery)
	}
	empty := Markers{Type: "movie", Intro: []Segment{}, Credits: []Segment{}, Provider: cfg.Provider}
	if season > 0 {
		empty.Type = "tv"
	}

	key := cacheKey(cfg, imdbID, tmdbID, season, episode)
	if persistent != nil {
		if data, found, err := persistent.Get(ctx, key); err == nil && found {
			var cached providerResponse
			if json.Unmarshal(data, &cached) == nil {
				parsed := sanitize(cached)
				return Markers{Type: parsed.Type, Intro: parsed.Intro, Credits: parsed.Credits, Provider: cfg.Provider, Cached: true}, nil
			}
		}
	}

	query := url.Values{}
	if imdbID != "" {
		query.Set("imdb_id", imdbID)
	} else {
		query.Set("tmdb_id", strconv.Itoa(tmdbID))
	}
	if season > 0 {
		query.Set("season", strconv.Itoa(season))
		query.Set("episode", strconv.Itoa(episode))
	}
	endpoint := cfg.BaseURL + "/media?" + query.Encode()
	reqCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Markers{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := s.clientFor(endpoint).Do(req)
	if err != nil {
		return Markers{}, fmt.Errorf("провайдер маркеров недоступен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// No markers for this title is a normal answer; cache it briefly.
		if persistent != nil {
			if data, err := json.Marshal(providerResponse{Type: empty.Type, Intro: []Segment{}, Credits: []Segment{}}); err == nil {
				_ = persistent.Set(ctx, key, data, cfg.CacheTTL)
			}
		}
		return empty, nil
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return Markers{}, fmt.Errorf("провайдер маркеров вернул HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Markers{}, fmt.Errorf("не удалось прочитать ответ маркеров: %w", err)
	}
	var raw providerResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return Markers{}, fmt.Errorf("некорректный ответ провайдера маркеров: %w", err)
	}
	parsed := sanitize(raw)
	if parsed.Type == "" {
		parsed.Type = empty.Type
	}
	if persistent != nil {
		if data, err := json.Marshal(parsed); err == nil {
			_ = persistent.Set(ctx, key, data, cfg.CacheTTL)
		}
	}
	return Markers{Type: parsed.Type, Intro: parsed.Intro, Credits: parsed.Credits, Provider: cfg.Provider}, nil
}

const maxSegments = 20

func sanitize(raw providerResponse) providerResponse {
	out := providerResponse{Type: strings.TrimSpace(raw.Type), Intro: []Segment{}, Credits: []Segment{}}
	normalize := func(items []Segment) []Segment {
		result := make([]Segment, 0, len(items))
		for _, seg := range items {
			if seg.StartMS < 0 || seg.StartMS > 24*3600*1000 {
				continue
			}
			var endCopy *int
			if seg.EndMS != nil {
				if *seg.EndMS <= seg.StartMS || *seg.EndMS > 24*3600*1000 {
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
