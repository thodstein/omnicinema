package catalog

import (
	"context"
	"testing"
)

func TestKidsProfileNeverQueriesNonKidsProviders(t *testing.T) {
	movies := &fakeProvider{
		id:         "ugc_movies",
		categories: []string{"movies"},
		searchFn: func(context.Context, string, int) ([]MediaCard, error) {
			return []MediaCard{{ID: "ugc:1", MediaType: "movie", Category: "movies", Title: "Взрослый фильм", AgeRating: "18+"}}, nil
		},
		homeFn: func(context.Context, string) ([]Shelf, error) {
			return []Shelf{{ID: "ugc", Title: "UGC", Items: []MediaCard{{ID: "ugc:1", MediaType: "movie", Category: "movies", Title: "Взрослый фильм", AgeRating: "18+"}}}}, nil
		},
	}
	kids := &fakeProvider{
		id:         "tmdb_kids",
		categories: []string{"kids"},
		searchFn: func(context.Context, string, int) ([]MediaCard, error) {
			return []MediaCard{{ID: "kid:1", MediaType: "kids", Category: "kids", Title: "Добрый мульт", AgeRating: "0+"}}, nil
		},
		homeFn: func(context.Context, string) ([]Shelf, error) {
			return []Shelf{{ID: "kids", Title: "Детям", Items: []MediaCard{{ID: "kid:1", MediaType: "kids", Category: "kids", Title: "Добрый мульт", AgeRating: "0+"}}}}, nil
		},
	}
	service := NewService(Options{
		Providers: []Provider{movies, kids},
		Allowlist: []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"},
	})

	cards, err := service.Search(context.Background(), "мультик", ProfileKids, "")
	if err != nil {
		t.Fatalf("kids search: %v", err)
	}
	if movies.calls.Load() != 0 {
		t.Fatalf("kids search must not query movies-only provider, calls = %d", movies.calls.Load())
	}
	if kids.calls.Load() != 1 {
		t.Fatalf("kids provider must be queried once, calls = %d", kids.calls.Load())
	}
	if len(cards) != 1 || cards[0].ID != "kid:1" {
		t.Fatalf("kids search cards = %+v", cards)
	}

	movies.calls.Store(0)
	kids.calls.Store(0)
	shelves, err := service.Home(context.Background(), ProfileKids, "")
	if err != nil {
		t.Fatalf("kids home: %v", err)
	}
	if movies.calls.Load() != 0 {
		t.Fatalf("kids home must not query movies-only provider, calls = %d", movies.calls.Load())
	}
	if kids.calls.Load() != 1 {
		t.Fatalf("kids home provider must be queried once, calls = %d", kids.calls.Load())
	}
	if len(shelves) != 1 || len(shelves[0].Items) != 1 || shelves[0].Items[0].ID != "kid:1" {
		t.Fatalf("kids home shelves = %+v", shelves)
	}

	// Standard profile queries every provider for search and home.
	movies.calls.Store(0)
	kids.calls.Store(0)
	if _, err := service.Search(context.Background(), "фильм", ProfileStandard, ""); err != nil {
		t.Fatalf("standard search: %v", err)
	}
	if movies.calls.Load() != 1 || kids.calls.Load() != 1 {
		t.Fatalf("standard search calls: movies=%d kids=%d", movies.calls.Load(), kids.calls.Load())
	}
	movies.calls.Store(0)
	kids.calls.Store(0)
	if _, err := service.Home(context.Background(), ProfileStandard, ""); err != nil {
		t.Fatalf("standard home: %v", err)
	}
	if movies.calls.Load() != 1 || kids.calls.Load() != 1 {
		t.Fatalf("standard home calls: movies=%d kids=%d", movies.calls.Load(), kids.calls.Load())
	}
}

func TestKidsProfileCategoryStillFiltersKidsProviders(t *testing.T) {
	movies := &fakeProvider{id: "ugc_movies", categories: []string{"movies"}}
	kids := &fakeProvider{id: "tmdb_kids", categories: []string{"kids"}}
	service := NewService(Options{Providers: []Provider{movies, kids}})
	// No provider matches both the requested category (movies) and the kids
	// profile requirement, so none is queried.
	if _, err := service.Search(context.Background(), "q", ProfileKids, "movies"); err == nil {
		t.Fatal("no eligible provider must surface the aggregate error")
	}
	if movies.calls.Load() != 0 {
		t.Fatalf("movies-only provider must be skipped for kids: %d", movies.calls.Load())
	}
	if kids.calls.Load() != 0 {
		t.Fatalf("kids-only provider does not serve movies category: %d", kids.calls.Load())
	}
}
