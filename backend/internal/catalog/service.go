package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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

// defaultKidsAllowlist is the fixed TZ white-list; manifest values may only
// narrow (or repeat) this set, never expand it.
var defaultKidsAllowlist = []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}

// Service aggregates metadata providers. Providers can be hot-swapped when the
// manifest is reloaded (SetProviders); in-flight calls keep their snapshot.
type Service struct {
	mu         sync.RWMutex
	providers  []Provider
	cache      *Cache
	allowlist  map[string]bool
	timeout    time.Duration
	tracker    *health.Tracker
	logger     *zap.Logger
	persistent *cache.Store
	version    atomic.Uint64
	namespace  string
}

func buildAllowlist(ratings []string) map[string]bool {
	allowedBase := make(map[string]bool, len(defaultKidsAllowlist))
	for _, r := range defaultKidsAllowlist {
		allowedBase[NormalizeRating(r)] = true
	}
	allow := make(map[string]bool)
	for _, rating := range ratings {
		norm := NormalizeRating(rating)
		if norm == "" {
			continue
		}
		if allowedBase[norm] {
			allow[norm] = true
		}
	}
	if len(allow) == 0 {
		for k := range allowedBase {
			allow[k] = true
		}
	}
	return allow
}

// SetKidsAllowlist updates the kids white-list on manifest hot reload. Values
// are always intersected with the fixed TZ allowlist. Allowlist, cache
// version and in-memory cache are swapped atomically under one lock.
func (s *Service) SetKidsAllowlist(ratings []string) {
	allow := buildAllowlist(ratings)
	s.mu.Lock()
	s.allowlist = allow
	s.version.Add(1)
	s.cache.Clear()
	s.mu.Unlock()
}

// SetCacheNamespace scopes persistent cache keys to the active manifest
// generation (prevents stale entries across restart/hot reload).
func (s *Service) SetCacheNamespace(namespace string) {
	s.mu.Lock()
	s.namespace = strings.TrimSpace(namespace)
	s.version.Add(1)
	s.cache.Clear()
	s.mu.Unlock()
}

// SetProviders atomically replaces the provider set (manifest hot reload) and
// invalidates cached catalog responses so new providers take effect at once.
// The swap, version bump and cache clear happen under the same lock so no
// request can observe new providers with a stale cache version.
func (s *Service) SetProviders(providers []Provider) {
	copied := make([]Provider, len(providers))
	copy(copied, providers)
	s.mu.Lock()
	s.providers = copied
	s.version.Add(1)
	s.cache.Clear()
	s.mu.Unlock()
}

// WithCacheStore enables the persistent SQLite second-level cache for shelves and search.
func (s *Service) WithCacheStore(store *cache.Store) *Service {
	s.mu.Lock()
	s.persistent = store
	s.mu.Unlock()
	return s
}

func (s *Service) snapshot() ([]Provider, uint64, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Provider, len(s.providers))
	copy(out, s.providers)
	return out, s.version.Load(), s.namespace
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
	allow := buildAllowlist(opts.Allowlist)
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

func catalogTrackerID(id string) string {
	return "catalog:" + strings.TrimSpace(id)
}

// AllowedForKids reports whether a card passes the strict kids allowlist.
func (s *Service) AllowedForKids(card MediaCard) bool {
	if card.MediaType == "adult" || card.Category == "adult" {
		return false
	}
	rating := NormalizeRating(card.AgeRating)
	if rating == "" {
		return false
	}
	s.mu.RLock()
	allowed := s.allowlist[rating]
	s.mu.RUnlock()
	return allowed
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
	providers, version, namespace := s.snapshot()
	cacheKey := fmt.Sprintf("%s:v%d:search:%s:%s:%s", namespace, version, profileType, category, strings.ToLower(query))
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
	results := make([]result, len(providers))
	for i, provider := range providers {
		i, provider := i, provider
		if !providerServes(provider, category) {
			continue
		}
		if s.tracker != nil && !s.tracker.IsAvailable(catalogTrackerID(provider.ID())) {
			continue
		}
		group.Go(func() error {
			started := time.Now()
			cards, err := provider.Search(groupCtx, query, 20)
			if err != nil {
				if s.tracker != nil {
					s.tracker.RecordFailure(catalogTrackerID(provider.ID()), err)
				}
				s.logger.Warn("provider search failed", zap.String("provider", provider.ID()), zap.Error(err))
				return nil
			}
			if s.tracker != nil {
				s.tracker.RecordSuccess(catalogTrackerID(provider.ID()), time.Since(started))
			}
			results[i] = result{provider: provider.ID(), cards: cards}
			return nil
		})
	}
	_ = group.Wait()

	var merged []MediaCard
	successes := 0
	for i, provider := range providers {
		if !providerServes(provider, category) {
			continue
		}
		if results[i].provider != "" {
			successes++
			merged = append(merged, results[i].cards...)
		}
	}
	if successes == 0 && len(providers) > 0 {
		return nil, errors.New("ни один провайдер метаданных не ответил")
	}
	merged = s.finalize(ctx, filterByCategory(merged, category), profileType)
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
	providers, version, namespace := s.snapshot()
	cacheKey := fmt.Sprintf("%s:v%d:home:%s:%s", namespace, version, profileType, category)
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
	shelfResults := make([][]Shelf, len(providers))
	for i, provider := range providers {
		homeProvider, ok := provider.(HomeProvider)
		if !ok || !providerServes(provider, category) {
			continue
		}
		if s.tracker != nil && !s.tracker.IsAvailable(catalogTrackerID(provider.ID())) {
			continue
		}
		i, provider, homeProvider := i, provider, homeProvider
		group.Go(func() error {
			started := time.Now()
			shelves, err := homeProvider.Home(groupCtx, category)
			if err != nil {
				if s.tracker != nil {
					s.tracker.RecordFailure(catalogTrackerID(provider.ID()), err)
				}
				s.logger.Warn("provider home failed", zap.String("provider", provider.ID()), zap.Error(err))
				return nil
			}
			if s.tracker != nil {
				s.tracker.RecordSuccess(catalogTrackerID(provider.ID()), time.Since(started))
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
			shelf.Items = s.finalize(ctx, shelf.Items, profileType)
			if len(shelf.Items) == 0 {
				continue
			}
			if pos, ok := index[shelf.ID]; ok {
				shelves[pos].Items = s.finalize(ctx, append(shelves[pos].Items, shelf.Items...), profileType)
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

// Similar returns media cards related to the excluded seed card (when present
// in the profile home shelves) or to the supplied media type, category and
// genre. Candidates are ranked by media type, category, shared genres and year
// proximity; the display rating and title break ties.
func (s *Service) Similar(ctx context.Context, profileType, category, excludeID, mediaType, genre string, limit int) ([]MediaCard, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}
	excludeID = strings.TrimSpace(excludeID)
	mediaType = strings.TrimSpace(mediaType)
	genre = strings.TrimSpace(genre)

	shelves, err := s.Home(ctx, profileType, category)
	if err != nil {
		return nil, err
	}

	cards := make([]MediaCard, 0)
	seen := make(map[string]bool)
	for _, shelf := range shelves {
		for _, card := range shelf.Items {
			if card.MediaType == "adult" || card.Category == "adult" {
				continue
			}
			if profileType == ProfileKids && !s.AllowedForKids(card) {
				continue
			}
			keys := append([]string{"id:" + card.ID}, dedupeKeys(card)...)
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
			cards = append(cards, card)
		}
	}

	type seedInfo struct {
		mediaType string
		category  string
		genres    []string
		year      int
	}
	seed := seedInfo{
		mediaType: mediaType,
		category:  strings.TrimSpace(category),
		genres:    splitGenreList(genre),
	}
	if excludeID != "" {
		for _, card := range cards {
			if card.ID == excludeID {
				seed = seedInfo{
					mediaType: card.MediaType,
					category:  card.Category,
					genres:    card.Genres,
					year:      card.Year,
				}
				break
			}
		}
	}
	seedGenres := make(map[string]bool, len(seed.genres))
	for _, value := range seed.genres {
		if norm := strings.ToLower(strings.TrimSpace(value)); norm != "" {
			seedGenres[norm] = true
		}
	}

	type candidate struct {
		card   MediaCard
		score  int
		rating float64
	}
	candidates := make([]candidate, 0, len(cards))
	for _, card := range cards {
		if excludeID != "" && card.ID == excludeID {
			continue
		}
		score := 0
		if seed.mediaType != "" && strings.EqualFold(strings.TrimSpace(card.MediaType), seed.mediaType) {
			score += 100
		}
		if seed.category != "" && strings.EqualFold(strings.TrimSpace(card.Category), seed.category) {
			score += 30
		}
		if len(seedGenres) > 0 {
			cardGenres := make(map[string]bool, len(card.Genres))
			for _, value := range card.Genres {
				norm := strings.ToLower(strings.TrimSpace(value))
				if norm == "" || cardGenres[norm] {
					continue
				}
				cardGenres[norm] = true
				if seedGenres[norm] {
					score += 25
				}
			}
		}
		if seed.year > 0 && card.Year > 0 {
			diff := seed.year - card.Year
			if diff < 0 {
				diff = -diff
			}
			if diff < 30 {
				score += 30 - diff
			}
		}
		candidates = append(candidates, candidate{
			card:   card,
			score:  score,
			rating: displayRating(card),
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].rating != candidates[j].rating {
			return candidates[i].rating > candidates[j].rating
		}
		return candidates[i].card.Title < candidates[j].card.Title
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	result := make([]MediaCard, 0, len(candidates))
	for _, item := range candidates {
		result = append(result, item.card)
	}
	return result, nil
}

func splitGenreList(raw string) []string {
	parts := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool { return r == ',' || r == ';' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// displayRating picks the first populated rating field for tie-breaking.
func displayRating(card MediaCard) float64 {
	if card.Rating > 0 {
		return card.Rating
	}
	if card.RatingTMDB > 0 {
		return card.RatingTMDB
	}
	if card.RatingKP > 0 {
		return card.RatingKP
	}
	return 0
}

// finalize applies cross-reference enrichment, profile filtering and
// cross-provider deduplication.
func (s *Service) finalize(ctx context.Context, cards []MediaCard, profileType string) []MediaCard {
	if s.persistent != nil && len(cards) > 0 {
		// Two passes so links learned from later cards propagate to earlier ones
		// (imdb ↔ tmdb ↔ kp union stored in SQLite).
		for pass := 0; pass < 2; pass++ {
			changed := false
			for i := range cards {
				ref, err := s.persistent.UpsertXRef(ctx, cardXRef(cards[i]))
				if err != nil {
					s.logger.Warn("xref upsert failed", zap.String("card", cards[i].ID), zap.Error(err))
					continue
				}
				if ref.Empty() {
					continue
				}
				if applyXRef(&cards[i], ref) {
					changed = true
				}
			}
			if !changed {
				break
			}
		}
	}
	filtered := make([]MediaCard, 0, len(cards))
	seen := make(map[string]bool, len(cards))
	for _, card := range cards {
		if card.MediaType == "adult" || card.Category == "adult" {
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

func cardXRef(card MediaCard) cache.XRef {
	ref := cache.XRef{}
	if card.TMDBID != nil {
		ref.TMDBID = *card.TMDBID
	}
	if card.KPID != nil {
		ref.KPID = *card.KPID
	}
	if card.IMDBID != nil {
		ref.IMDBID = *card.IMDBID
	}
	return ref
}

func applyXRef(card *MediaCard, ref cache.XRef) bool {
	changed := false
	if ref.TMDBID > 0 && (card.TMDBID == nil || *card.TMDBID == 0) {
		id := ref.TMDBID
		card.TMDBID = &id
		changed = true
	}
	if ref.KPID > 0 && (card.KPID == nil || *card.KPID == 0) {
		id := ref.KPID
		card.KPID = &id
		changed = true
	}
	if ref.IMDBID != "" && (card.IMDBID == nil || *card.IMDBID == "") {
		id := ref.IMDBID
		card.IMDBID = &id
		changed = true
	}
	return changed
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
