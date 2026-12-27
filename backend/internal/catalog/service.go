package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/health"
)

// Default TTLs from the specification: 1 hour for catalog shelves and 5
// minutes for dynamic data such as search and fresh episodes.
const (
	CatalogTTL = time.Hour
	DynamicTTL = 5 * time.Minute
)

// Service aggregates metadata providers.
type Service struct {
	providers  []Provider
	cache      *Cache
	allowlist  map[string]bool
	timeout    time.Duration
	tracker    *health.Tracker
	logger     *zap.Logger
	persistent *cache.Store
}

// WithCacheStore enables the persistent SQLite second-level cache for shelves and search.
func (s *Service) WithCacheStore(store *cache.Store) *Service {
	s.persistent = store
	return s
}

// Options configures a Service.
type Options struct {
	Providers []Provider
	Cache     *Cache
	Allowlist []string
	Timeout   time.Duration
	Tracker   *health.Tracker
	Logger    *zap.Logger
}

// NewService builds the catalog service.
func NewService(opts Options) *Service {
	if opts.Cache == nil {
		opts.Cache = NewCache()
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 4500 * time.Millisecond
	}
	allow := make(map[string]bool)
	for _, rating := range opts.Allowlist {
		allow[NormalizeRating(rating)] = true
	}
	if len(allow) == 0 {
		for _, rating := range []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"} {
			allow[NormalizeRating(rating)] = true
		}
	}
	if opts.Logger == nil {
		opts.Logger = zap.NewNop()
	}
	return &Service{
		providers: opts.Providers,
		cache:     opts.Cache,
		allowlist: allow,
		timeout:   opts.Timeout,
		tracker:   opts.Tracker,
		logger:    opts.Logger,
	}
}

// NormalizeRating canonicalizes an age rating for allowlist comparison.
func NormalizeRating(rating string) string {
	return strings.ToUpper(strings.TrimSpace(rating))
}

// AllowedForKids reports whether a card passes the strict kids allowlist.
func (s *Service) AllowedForKids(card MediaCard) bool {
	if card.MediaType == "adult" {
		return false
	}
	rating := NormalizeRating(card.AgeRating)
	if rating == "" {
		return false
	}
	return s.allowlist[rating]
}

// Search merges providers for the given profile and category.
func (s *Service) Search(ctx context.Context, query, profileType, category string) ([]MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("параметр q обязателен")
	}
	if category == "all" {
		category = ""
	}
	cacheKey := fmt.Sprintf("search:%s:%s:%s", profileType, category, strings.ToLower(query))
	if cached, ok := s.cache.Get(cacheKey); ok {
		return cloneCards(cached.([]MediaCard)), nil
	}
	if s.persistent != nil {
		if data, found, err := s.persistent.Get(ctx, "catalog:"+cacheKey); err == nil && found {
			var cards []MediaCard
			if json.Unmarshal(data, &cards) == nil {
				s.cache.Set(cacheKey, cards, DynamicTTL)
				return cloneCards(cards), nil
			}
		}
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var group errgroup.Group
	type result struct {
		provider string
		cards    []MediaCard
	}
	results := make([]result, len(s.providers))
	for i, provider := range s.providers {
		i, provider := i, provider
		if !providerServes(provider, category) {
			continue
		}
		if s.tracker != nil && !s.tracker.IsAvailable(provider.ID()) {
			continue
		}
		group.Go(func() error {
			started := time.Now()
			cards, err := provider.Search(groupCtx, query, 20)
			if err != nil {
				if s.tracker != nil {
					s.tracker.RecordFailure(provider.ID(), err)
				}
				s.logger.Warn("provider search failed", zap.String("provider", provider.ID()), zap.Error(err))
				return nil
			}
			if s.tracker != nil {
				s.tracker.RecordSuccess(provider.ID(), time.Since(started))
			}
			results[i] = result{provider: provider.ID(), cards: cards}
			return nil
		})
	}
	_ = group.Wait()

	var merged []MediaCard
	successes := 0
	for i, provider := range s.providers {
		if !providerServes(provider, category) {
			continue
		}
		if results[i].provider != "" {
			successes++
			merged = append(merged, results[i].cards...)
		}
	}
	if successes == 0 && len(s.providers) > 0 {
		return nil, errors.New("ни один провайдер метаданных не ответил")
	}
	merged = s.finalize(filterByCategory(merged, category), profileType)
	s.cache.Set(cacheKey, merged, DynamicTTL)
	if s.persistent != nil {
		if data, err := json.Marshal(merged); err == nil {
			_ = s.persistent.Set(ctx, "catalog:"+cacheKey, data, DynamicTTL)
		}
	}
	return cloneCards(merged), nil
}

func filterByCategory(cards []MediaCard, category string) []MediaCard {
	if category == "" {
		return cards
	}
	out := make([]MediaCard, 0, len(cards))
	for _, card := range cards {
		if card.Category == category {
			out = append(out, card)
		}
	}
	return out
}

// Home builds home shelves for the given profile and optional category.
func (s *Service) Home(ctx context.Context, profileType, category string) ([]Shelf, error) {
	if category == "all" {
		category = ""
	}
	cacheKey := fmt.Sprintf("home:%s:%s", profileType, category)
	if cached, ok := s.cache.Get(cacheKey); ok {
		return cloneShelves(cached.([]Shelf)), nil
	}
	if s.persistent != nil {
		if data, found, err := s.persistent.Get(ctx, "catalog:"+cacheKey); err == nil && found {
			var shelves []Shelf
			if json.Unmarshal(data, &shelves) == nil {
				s.cache.Set(cacheKey, shelves, CatalogTTL)
				return cloneShelves(shelves), nil
			}
		}
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var group errgroup.Group
	shelfResults := make([][]Shelf, len(s.providers))
	for i, provider := range s.providers {
		homeProvider, ok := provider.(HomeProvider)
		if !ok || !providerServes(provider, category) {
			continue
		}
		if s.tracker != nil && !s.tracker.IsAvailable(provider.ID()) {
			continue
		}
		i, provider, homeProvider := i, provider, homeProvider
		group.Go(func() error {
			started := time.Now()
			shelves, err := homeProvider.Home(groupCtx, category)
			if err != nil {
				if s.tracker != nil {
					s.tracker.RecordFailure(provider.ID(), err)
				}
				s.logger.Warn("provider home failed", zap.String("provider", provider.ID()), zap.Error(err))
				return nil
			}
			if s.tracker != nil {
				s.tracker.RecordSuccess(provider.ID(), time.Since(started))
			}
			shelfResults[i] = shelves
			return nil
		})
	}
	_ = group.Wait()

	var shelves []Shelf
	index := map[string]int{}
	for _, list := range shelfResults {
		for _, shelf := range list {
			shelf.Items = s.finalize(shelf.Items, profileType)
			if len(shelf.Items) == 0 {
				continue
			}
			if pos, ok := index[shelf.ID]; ok {
				shelves[pos].Items = s.finalize(append(shelves[pos].Items, shelf.Items...), profileType)
				continue
			}
			index[shelf.ID] = len(shelves)
			shelves = append(shelves, shelf)
		}
	}
	if shelves == nil {
		shelves = []Shelf{}
	}
	s.cache.Set(cacheKey, shelves, CatalogTTL)
	if s.persistent != nil {
		if data, err := json.Marshal(shelves); err == nil {
			_ = s.persistent.Set(ctx, "catalog:"+cacheKey, data, CatalogTTL)
		}
	}
	return cloneShelves(shelves), nil
}

// finalize applies profile filtering and cross-provider deduplication.
func (s *Service) finalize(cards []MediaCard, profileType string) []MediaCard {
	filtered := make([]MediaCard, 0, len(cards))
	seen := make(map[string]bool, len(cards))
	for _, card := range cards {
		if card.MediaType == "adult" {
			continue
		}
		if profileType == ProfileKids && !s.AllowedForKids(card) {
			continue
		}
		keys := dedupeKeys(card)
		duplicate := false
		for _, key := range keys {
			if seen[key] {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		for _, key := range keys {
			seen[key] = true
		}
		filtered = append(filtered, card)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Title < filtered[j].Title
	})
	return filtered
}

func dedupeKeys(card MediaCard) []string {
	var keys []string
	if card.TMDBID != nil {
		keys = append(keys, fmt.Sprintf("tmdb:%d", *card.TMDBID))
	}
	if card.KPID != nil {
		keys = append(keys, fmt.Sprintf("kp:%d", *card.KPID))
	}
	if card.IMDBID != nil && *card.IMDBID != "" {
		keys = append(keys, "imdb:"+strings.ToLower(*card.IMDBID))
	}
	// Cross-provider duplicates often have no shared ids yet, so title+year+type
	// is always used as an additional heuristic key.
	if title := strings.ToLower(strings.TrimSpace(card.Title)); title != "" {
		keys = append(keys, fmt.Sprintf("title:%s:%d:%s", title, card.Year, card.MediaType))
	}
	if len(keys) == 0 {
		keys = append(keys, "id:"+card.ID)
	}
	return keys
}

func providerServes(provider Provider, category string) bool {
	if category == "" {
		return true
	}
	for _, supported := range provider.Categories() {
		if supported == category {
			return true
		}
	}
	return false
}

func cloneCards(cards []MediaCard) []MediaCard {
	out := make([]MediaCard, len(cards))
	copy(out, cards)
	return out
}

func cloneShelves(shelves []Shelf) []Shelf {
	out := make([]Shelf, len(shelves))
	for i, shelf := range shelves {
		out[i] = Shelf{ID: shelf.ID, Title: shelf.Title, Items: cloneCards(shelf.Items)}
	}
	return out
}
