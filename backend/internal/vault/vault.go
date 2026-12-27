// Package vault implements the isolated 18+ Vault catalog. Only indexers marked
// isolated_vault in the manifest may be queried; every API route requires a
// valid X-Vault-Token (TZ §1 «18+ Vault», M3.4–M3.5).
package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
	Tracker   string `json:"tracker"`
}

// Service searches only isolated vault indexers.
type Service struct {
	searcher torrents.Searcher
	isolated map[string]bool
	timeout  time.Duration
}

// NewService creates a vault catalog service. isolatedIndexers is the manifest
// list adult_vault_sources.torrent_indexers (e.g. pornolab, sukebei_nyaa).
func NewService(searcher torrents.Searcher, isolatedIndexers []string, timeout time.Duration) *Service {
	allowed := make(map[string]bool, len(isolatedIndexers))
	for _, id := range isolatedIndexers {
		if name := strings.ToLower(strings.TrimSpace(id)); name != "" {
			allowed[name] = true
		}
	}
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	return &Service{searcher: searcher, isolated: allowed, timeout: timeout}
}

// Catalog returns hits from isolated indexers only.
func (s *Service) Catalog(ctx context.Context, query string) ([]Item, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, ErrEmptyQuery
	}
	if len([]rune(query)) > 200 {
		return nil, errors.New("слишком длинный запрос")
	}
	if s.searcher == nil {
		return nil, fmt.Errorf("Vault-поиск не настроен (Prowlarr)")
	}
	reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	results, err := s.searcher.Search(reqCtx, query)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(results))
	seen := map[string]bool{}
	for _, res := range results {
		// Strict isolation: anything from a non-isolated tracker is dropped.
		if !s.isolated[strings.ToLower(strings.TrimSpace(res.Tracker))] {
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
	return items, nil
}
