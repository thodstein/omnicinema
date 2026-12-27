// Package vault implements the isolated 18+ Vault catalog. Only indexers marked
// isolated_vault in the manifest may be queried; every API route requires a
// valid X-Vault-Token (TZ §1 «18+ Vault», M3.4–M3.5).
package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

// ErrEmptyQuery is returned when the catalog is requested without a query.
var ErrEmptyQuery = errors.New("параметр q обязателен")

// Item is an isolated adult catalog entry (never appears in /catalog/*).
type Item struct {
	ID        string `json:"id"`
	MediaType string `json:"media_type"`
	Category  string `json:"category"`
	Title     string `json:"title"`
	SizeBytes int64  `json:"size_bytes"`
	Seeders   int    `json:"seeders"`
	MagnetURI string `json:"magnet_uri,omitempty"`
	Tracker   string `json:"tracker,omitempty"`
	Provider  string `json:"provider,omitempty"`
	PosterURL string `json:"poster_url,omitempty"`
	PlayURL   string `json:"play_url,omitempty"`
	EmbedURL  string `json:"embed_url,omitempty"`
	Duration  int    `json:"duration_seconds,omitempty"`
}

// Adapter is implemented by isolated adult HTTP/tube adapters configured in
// the manifest (adult_vault_sources.tube_adapters). Results are merged only
// inside the Vault API, never into the general catalog.
type Adapter interface {
	ID() string
	Search(ctx context.Context, query string) ([]Item, error)
}

// Service searches only isolated vault indexers and configured adult adapters.
type Service struct {
	mu       sync.RWMutex
	searcher torrents.Searcher
	isolated map[string]bool
	timeout  time.Duration
	adapters []Adapter
}

func buildIsolatedSet(ids []string) map[string]bool {
	allowed := make(map[string]bool, len(ids))
	for _, id := range ids {
		if name := strings.ToLower(strings.TrimSpace(id)); name != "" {
			allowed[name] = true
		}
	}
	return allowed
}

// WithAdapters registers isolated adult HTTP/tube adapters for the Vault.
func (s *Service) WithAdapters(adapters ...Adapter) *Service {
	s.SetAdapters(adapters...)
	return s
}

// SetAdapters atomically replaces the Vault tube adapters (manifest hot reload).
func (s *Service) SetAdapters(adapters ...Adapter) {
	copied := make([]Adapter, len(adapters))
	copy(copied, adapters)
	s.mu.Lock()
	s.adapters = copied
	s.mu.Unlock()
}

// SetIsolatedIndexers atomically updates the strict Vault tracker allowlist.
func (s *Service) SetIsolatedIndexers(ids []string) {
	allowed := buildIsolatedSet(ids)
	s.mu.Lock()
	s.isolated = allowed
	s.mu.Unlock()
}

// NewService creates a vault catalog service. isolatedIndexers is the manifest
// list adult_vault_sources.torrent_indexers (e.g. pornolab, sukebei_nyaa).
func NewService(searcher torrents.Searcher, isolatedIndexers []string, timeout time.Duration) *Service {
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	return &Service{searcher: searcher, isolated: buildIsolatedSet(isolatedIndexers), timeout: timeout}
}

// Catalog returns hits from isolated indexers and adult adapters only.
func (s *Service) Catalog(ctx context.Context, query string) ([]Item, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, ErrEmptyQuery
	}
	if len([]rune(query)) > 200 {
		return nil, errors.New("слишком длинный запрос")
	}
	s.mu.RLock()
	adapters := make([]Adapter, len(s.adapters))
	copy(adapters, s.adapters)
	isolated := make(map[string]bool, len(s.isolated))
	for k, v := range s.isolated {
		isolated[k] = v
	}
	s.mu.RUnlock()
	if s.searcher == nil && len(adapters) == 0 {
		return nil, fmt.Errorf("Vault-поиск не настроен (Prowlarr)")
	}
	reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var (
		results    []torrents.Result
		searchErr  error
		adapterHit [][]Item
		adapterErr []error
		group      errgroup.Group
	)
	if s.searcher != nil {
		group.Go(func() error {
			results, searchErr = s.searcher.Search(reqCtx, query)
			return nil
		})
	}
	adapterHit = make([][]Item, len(adapters))
	adapterErr = make([]error, len(adapters))
	for i, adapter := range adapters {
		i, adapter := i, adapter
		group.Go(func() error {
			items, err := adapter.Search(reqCtx, query)
			adapterHit[i] = items
			adapterErr[i] = err
			return nil
		})
	}
	_ = group.Wait()

	items := make([]Item, 0, len(results))
	seen := map[string]bool{}
	if searchErr == nil {
		for _, res := range results {
			// Strict isolation: anything from a non-isolated tracker is dropped.
			if !isolated[strings.ToLower(strings.TrimSpace(res.Tracker))] {
				continue
			}
			key := strings.ToLower(res.MagnetURI)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			id := res.InfoHash
			if id == "" {
				id = fmt.Sprintf("vault:%d", len(items))
			} else {
				id = "adult:" + id
			}
			items = append(items, Item{
				ID:        id,
				MediaType: "adult",
				Category:  "adult",
				Title:     res.Title,
				SizeBytes: res.SizeBytes,
				Seeders:   res.Seeders,
				MagnetURI: res.MagnetURI,
				Tracker:   res.Tracker,
			})
		}
	}
	successes := 0
	if searchErr == nil && s.searcher != nil {
		successes++
	}
	for i, adapter := range adapters {
		if adapterErr[i] != nil {
			continue
		}
		successes++
		for _, item := range adapterHit[i] {
			if strings.TrimSpace(item.Title) == "" {
				continue
			}
			// Vault isolation contract: every item is adult regardless of what
			// an adapter returned.
			item.MediaType = "adult"
			item.Category = "adult"
			if item.Provider == "" {
				item.Provider = adapter.ID()
			}
			key := strings.ToLower(firstNonEmpty(item.PlayURL, item.MagnetURI, item.ID, item.Title))
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, item)
		}
	}
	if successes == 0 {
		if searchErr != nil {
			return nil, sanitizeVaultError(searchErr)
		}
		return nil, fmt.Errorf("Vault-адаптеры недоступны")
	}
	return items, nil
}

// sanitizeVaultError strips URLs/query strings from upstream client errors so
// private Vault search terms never end up in logs or API error payloads.
func sanitizeVaultError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Vault-источник не ответил вовремя")
	}
	return errors.New("Vault-источник недоступен")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
