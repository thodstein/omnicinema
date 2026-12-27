package catalog

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

func TestPersistentSQLiteCacheForSearchAndHome(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "tmdb:1", TMDBID: intPtr(1), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021, AgeRating: "0+"}}, nil
	}, homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
		return []Shelf{{ID: "trending", Title: "Тренды недели", Items: []MediaCard{{ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "Дюна", AgeRating: "0+"}}}}, nil
	}}

	first := NewService(Options{Providers: []Provider{provider}}).WithCacheStore(store)
	if cards, err := first.Search(context.Background(), "дюна", ProfileStandard, "movies"); err != nil || len(cards) != 1 {
		t.Fatalf("first search: %+v, %v", cards, err)
	}
	if shelves, err := first.Home(context.Background(), ProfileKids, ""); err != nil || len(shelves) != 1 {
		t.Fatalf("first home: %+v, %v", shelves, err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("provider calls = %d, want 2", provider.calls.Load())
	}

	// New Service instance (modeling a Hub restart) shares only the SQLite file:
	// both search and home results must come from the persistent cache.
	second := NewService(Options{Providers: []Provider{provider}}).WithCacheStore(store)
	cards, err := second.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil || len(cards) != 1 || cards[0].Title != "Дюна" || cards[0].TMDBID == nil || *cards[0].TMDBID != 1 {
		t.Fatalf("persistent search corrupted: %+v, %v", cards, err)
	}
	shelves, err := second.Home(context.Background(), ProfileKids, "")
	if err != nil || len(shelves) != 1 || shelves[0].Title != "Тренды недели" || len(shelves[0].Items) != 1 {
		t.Fatalf("persistent home corrupted: %+v, %v", shelves, err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("persistent cache hits must not call providers again: calls = %d", provider.calls.Load())
	}
}

func TestCatalogHotReloadNamespaceAndKidsAllowlist(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "Дюна", AgeRating: "PG"}}, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Allowlist: []string{"0+", "PG"}}).WithCacheStore(store)
	if cards, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies"); err != nil || len(cards) != 1 {
		t.Fatalf("first search: %+v, %v", cards, err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", provider.calls.Load())
	}
	service.SetCacheNamespace("manifest-gen-2")
	if _, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies"); err != nil {
		t.Fatalf("search after namespace change: %v", err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("namespace change must bypass persistent cache: calls = %d", provider.calls.Load())
	}
	// Kids allowlist reload can only narrow the fixed TZ white-list; R never
	// becomes allowed even if a manifest tries to add it.
	service.SetKidsAllowlist([]string{"0+", "R"})
	service.SetCacheNamespace("manifest-gen-3")
	kids, err := service.Search(context.Background(), "дюна", ProfileKids, "")
	if err != nil || len(kids) != 0 {
		t.Fatalf("narrowed allowlist must drop PG cards: %+v, %v", kids, err)
	}
	if service.AllowedForKids(MediaCard{AgeRating: "R", Category: "movies"}) {
		t.Fatal("R must never pass kids allowlist")
	}
	if !service.AllowedForKids(MediaCard{AgeRating: "0+", Category: "movies"}) {
		t.Fatal("0+ must pass kids allowlist")
	}
}
