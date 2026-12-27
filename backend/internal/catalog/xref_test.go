package catalog

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

func TestCrossReferenceDedupAndHotReloadProviders(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	tmdbCard := MediaCard{ID: "tmdb:100", TMDBID: intPtr(100), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021}
	traktCard := MediaCard{ID: "trakt:1", TMDBID: intPtr(100), IMDBID: strPtr("tt1160419"), MediaType: "movie", Category: "movies", Title: "Dune", Year: 2021}
	kpCard := MediaCard{ID: "kp:409424", KPID: intPtr(409424), IMDBID: strPtr("tt1160419"), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021}
	providers := []Provider{
		staticProvider{id: "tmdb", categories: []string{"movies", "series"}, cards: []MediaCard{tmdbCard}},
		staticProvider{id: "trakt", categories: []string{"movies", "series"}, cards: []MediaCard{traktCard}},
		staticProvider{id: "kinopoisk_unofficial", categories: []string{"movies", "series"}, cards: []MediaCard{kpCard}},
	}
	service := NewService(Options{Providers: providers}).WithCacheStore(store)
	cards, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	// All three cards are the same film via tmdb↔imdb↔kp and must collapse to one.
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1: %+v", len(cards), cards)
	}
	got := cards[0]
	if got.TMDBID == nil || *got.TMDBID != 100 || got.KPID == nil || *got.KPID != 409424 || got.IMDBID == nil || *got.IMDBID != "tt1160419" {
		t.Fatalf("cross-reference IDs not merged: %+v", got)
	}
	if count, err := store.CountXRefs(context.Background()); err != nil || count != 1 {
		t.Fatalf("xref rows = %d, err=%v", count, err)
	}

	// A card carrying only KP id must resolve to the same canonical entity even
	// in a fresh service instance (persistent SQLite xref table).
	kpOnly := staticProvider{id: "kp_only", categories: []string{"movies"}, cards: []MediaCard{{ID: "kp:409424", KPID: intPtr(409424), MediaType: "movie", Category: "movies", Title: "Дюна (КП)", Year: 2021}}}
	fresh := NewService(Options{Providers: []Provider{kpOnly}}).WithCacheStore(store)
	merged, err := fresh.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil || len(merged) != 1 {
		t.Fatalf("fresh search: %+v, %v", merged, err)
	}
	if merged[0].TMDBID == nil || *merged[0].TMDBID != 100 || merged[0].IMDBID == nil || *merged[0].IMDBID != "tt1160419" {
		t.Fatalf("persistent xref not applied: %+v", merged[0])
	}

	// Hot reload: SetProviders must invalidate cached results immediately.
	service.SetProviders([]Provider{staticProvider{
		id: "new_provider", categories: []string{"movies", "series"},
		cards: []MediaCard{{ID: "new:1", MediaType: "movie", Category: "movies", Title: "Новый провайдер", Year: 2026}},
	}})
	reloaded, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil || len(reloaded) != 1 || reloaded[0].ID != "new:1" {
		t.Fatalf("hot reload did not take effect: %+v, %v", reloaded, err)
	}
	// Home cache must also be invalidated and served by the new provider.
	service.SetProviders([]Provider{homeStaticProvider{staticProvider: staticProvider{
		id: "home_new", categories: []string{"kids"},
		cards: []MediaCard{{ID: "new:2", MediaType: "kids", Category: "kids", Title: "Мульт", AgeRating: "0+"}},
	}}})
	shelves, err := service.Home(context.Background(), ProfileKids, "kids")
	if err != nil || len(shelves) != 1 || shelves[0].Items[0].ID != "new:2" {
		t.Fatalf("home hot reload: %+v, %v", shelves, err)
	}
}

type staticProvider struct {
	id         string
	categories []string
	cards      []MediaCard
}

func (p staticProvider) ID() string           { return p.id }
func (p staticProvider) Categories() []string { return p.categories }
func (p staticProvider) Search(context.Context, string, int) ([]MediaCard, error) {
	return p.cards, nil
}

type homeStaticProvider struct{ staticProvider }

func (p homeStaticProvider) Home(context.Context, string) ([]Shelf, error) {
	return []Shelf{{ID: "kids", Title: "Детям", Items: p.cards}}, nil
}
