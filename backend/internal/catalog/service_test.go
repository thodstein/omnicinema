package catalog

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/health"
)

type fakeProvider struct {
	id         string
	categories []string
	searchFn   func(ctx context.Context, query string, limit int) ([]MediaCard, error)
	homeFn     func(ctx context.Context, category string) ([]Shelf, error)
	calls      atomic.Int32
}

func (f *fakeProvider) ID() string           { return f.id }
func (f *fakeProvider) Categories() []string { return f.categories }
func (f *fakeProvider) Search(ctx context.Context, query string, limit int) ([]MediaCard, error) {
	f.calls.Add(1)
	if f.searchFn != nil {
		return f.searchFn(ctx, query, limit)
	}
	return nil, nil
}
func (f *fakeProvider) Home(ctx context.Context, category string) ([]Shelf, error) {
	f.calls.Add(1)
	if f.homeFn != nil {
		return f.homeFn(ctx, category)
	}
	return nil, nil
}

func intPtr(v int) *int { return &v }

func TestSearchMergesAndDeduplicates(t *testing.T) {
	providerA := &fakeProvider{id: "tmdb", categories: []string{"movies", "series"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "tmdb:1", TMDBID: intPtr(1), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021, AgeRating: "12+"},
			{ID: "tmdb:2", TMDBID: intPtr(2), MediaType: "series", Category: "series", Title: "Сериал", Year: 2020},
		}, nil
	}}
	providerB := &fakeProvider{id: "kinopoisk", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "kp:100", KPID: intPtr(100), IMDBID: strPtr("tt1"), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021},
			{ID: "kp:200", KPID: intPtr(200), MediaType: "movie", Category: "movies", Title: "Другое кино", Year: 2022},
		}, nil
	}}
	service := NewService(Options{Providers: []Provider{providerA, providerB}})

	got, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 deduplicated movies, got %d: %+v", len(got), got)
	}
	if providerA.calls.Load() != 1 || providerB.calls.Load() != 1 {
		t.Fatal("both providers must be queried")
	}
	// Cached second call must not hit providers again.
	if _, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies"); err != nil {
		t.Fatal(err)
	}
	if providerA.calls.Load() != 1 {
		t.Fatal("second search must be served from cache")
	}
}

func strPtr(v string) *string { return &v }

func TestSearchKidsFilterStrictAllowlist(t *testing.T) {
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "1", MediaType: "movie", Category: "movies", Title: "Малыш", AgeRating: "0+"},
			{ID: "2", MediaType: "movie", Category: "movies", Title: "Семейный", AgeRating: "PG"},
			{ID: "3", MediaType: "movie", Category: "movies", Title: "Взрослый", AgeRating: "18+"},
			{ID: "4", MediaType: "movie", Category: "movies", Title: "Без рейтинга"},
			{ID: "5", MediaType: "movie", Category: "movies", Title: "TV-Y7", AgeRating: "tv-y7"},
			{ID: "6", MediaType: "adult", Category: "adult", Title: "Vault"},
		}, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Allowlist: []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}})

	kids, err := service.Search(context.Background(), "x", ProfileKids, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 3 {
		t.Fatalf("kids must see exactly 3 allowed cards, got %d: %+v", len(kids), kids)
	}
	for _, card := range kids {
		if card.Title == "Взрослый" || card.Title == "Без рейтинга" || card.MediaType == "adult" {
			t.Fatalf("kids filter leaked %+v", card)
		}
	}

	standard, err := service.Search(context.Background(), "x", ProfileStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(standard) != 5 {
		t.Fatalf("standard must see 5 non-adult cards, got %d", len(standard))
	}
}

func TestSearchPartialFailureAndAllFailed(t *testing.T) {
	good := &fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "1", Title: "Ок", MediaType: "movie", Category: "movies"}}, nil
	}}
	bad := &fakeProvider{id: "kp", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return nil, errors.New("boom")
	}}
	tracker := health.NewTracker(3, time.Minute)
	service := NewService(Options{Providers: []Provider{good, bad}, Tracker: tracker})
	got, err := service.Search(context.Background(), "ok", ProfileStandard, "movies")
	if err != nil || len(got) != 1 {
		t.Fatalf("partial result expected, got %v, %v", got, err)
	}
	state, ok := tracker.Get("catalog:kp")
	if !ok || state.Status != health.StatusDegraded || state.ConsecutiveFailures != 1 {
		t.Fatalf("failed provider must be recorded in tracker: %+v (tracked=%v)", state, ok)
	}

	onlyBad := NewService(Options{Providers: []Provider{bad}})
	if _, err := onlyBad.Search(context.Background(), "q", ProfileStandard, "movies"); err == nil {
		t.Fatal("all providers failed must return error")
	}
}

func TestSearchValidatesQueryAndSkipsCooldownProviders(t *testing.T) {
	if _, err := NewService(Options{}).Search(context.Background(), "   ", ProfileStandard, ""); err == nil {
		t.Fatal("empty query must fail")
	}
	tracker := health.NewTracker(1, time.Hour)
	tracker.RecordFailure("catalog:tmdb", errors.New("down"))
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		t.Fatal("provider in cooldown must not be called")
		return nil, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Tracker: tracker})
	_, err := service.Search(context.Background(), "q", ProfileStandard, "movies")
	if err == nil {
		t.Fatal("all providers skipped by cooldown must return error")
	}
}

func TestHomeCacheTTLAndKidsFilter(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cache := NewCache().WithClock(func() time.Time { return now })
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
		return []Shelf{{ID: "trending", Title: "Тренды недели", Items: []MediaCard{
			{ID: "1", Title: "Мульт", MediaType: "movie", AgeRating: "0+"},
			{ID: "2", Title: "Хоррор", MediaType: "movie", AgeRating: "18+"},
		}}}, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Cache: cache})
	shelves, err := service.Home(context.Background(), ProfileStandard, "")
	if err != nil || len(shelves) != 1 || len(shelves[0].Items) != 2 {
		t.Fatalf("standard home: %+v, %v", shelves, err)
	}
	// Cached: TTL is 1 hour for catalog shelves.
	now = now.Add(59 * time.Minute)
	if _, err := service.Home(context.Background(), ProfileStandard, ""); err != nil {
		t.Fatal(err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("home cache must live 1 hour, calls = %d", provider.calls.Load())
	}
	now = now.Add(2 * time.Minute)
	if _, err := service.Home(context.Background(), ProfileStandard, ""); err != nil {
		t.Fatal(err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("expired home cache must refetch, calls = %d", provider.calls.Load())
	}

	kids, err := service.Home(context.Background(), ProfileKids, "")
	if err != nil || len(kids) != 1 || len(kids[0].Items) != 1 || kids[0].Items[0].Title != "Мульт" {
		t.Fatalf("kids home: %+v, %v", kids, err)
	}
}
