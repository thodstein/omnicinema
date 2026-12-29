package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func homeProvider(id string, categories []string, shelves []Shelf) *fakeProvider {
	return &fakeProvider{
		id:         id,
		categories: categories,
		homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			return shelves, nil
		},
	}
}

func TestSimilarExcludesSeedAndRanksByAttributes(t *testing.T) {
	seed := MediaCard{ID: "seed", MediaType: "movie", Category: "movies", Title: "Seed", Year: 2020,
		Genres: []string{"Боевик", "Фантастика"}, Rating: 7}
	sameType := MediaCard{ID: "a", MediaType: "movie", Category: "movies", Title: "A", Year: 2021,
		Genres: []string{"Боевик"}, RatingTMDB: 8}
	sameTypeNoGenre := MediaCard{ID: "d", MediaType: "movie", Category: "movies", Title: "D", Year: 2020, Rating: 5}
	sameTypeOld := MediaCard{ID: "c", MediaType: "movie", Category: "movies", Title: "C", Year: 2005,
		Genres: []string{"Комедия"}, Rating: 1}
	otherType := MediaCard{ID: "b", MediaType: "series", Category: "series", Title: "B", Year: 2020,
		Genres: []string{"Боевик"}, Rating: 9}
	adult := MediaCard{ID: "adult", MediaType: "adult", Category: "adult", Title: "Adult"}
	provider := homeProvider("tmdb", []string{"movies", "series"}, []Shelf{
		{ID: "trending", Title: "Тренды", Items: []MediaCard{seed, sameType, sameTypeNoGenre}},
		{ID: "other", Title: "Другое", Items: []MediaCard{sameType, sameTypeOld, otherType, adult}},
	})
	service := NewService(Options{Providers: []Provider{provider}})

	got, err := service.Similar(context.Background(), ProfileStandard, "", "seed", "", "", 10)
	if err != nil {
		t.Fatalf("Similar: %v", err)
	}
	// sameType: 100+30+25+29=184, sameTypeNoGenre: 100+30+30=160,
	// sameTypeOld: 100+30+0+15=145, otherType: 0+0+25+30=55.
	wantIDs := []string{"a", "d", "c", "b"}
	if len(got) != len(wantIDs) {
		t.Fatalf("items = %d, want %d: %+v", len(got), len(wantIDs), got)
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("item[%d] = %q, want %q (full %+v)", i, got[i].ID, want, got)
		}
	}
	for _, card := range got {
		if card.ID == "seed" || card.MediaType == "adult" || card.Category == "adult" {
			t.Fatalf("seed/adult leaked: %+v", card)
		}
	}
	// Duplicate across shelves must be returned once.
	count := 0
	for _, card := range got {
		if card.ID == "a" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("duplicate card returned %d times", count)
	}
}

func TestSimilarSeedFallbackAndRatingTitleTieBreak(t *testing.T) {
	seriesDrama := MediaCard{ID: "sd", MediaType: "series", Category: "series", Title: "Драма сериал", Year: 2020,
		Genres: []string{"Драма"}, Rating: 5}
	seriesComedy := MediaCard{ID: "sc", MediaType: "series", Category: "series", Title: "Комедия сериал", Year: 2020,
		Genres: []string{"Комедия"}, Rating: 9}
	movieDrama := MediaCard{ID: "md", MediaType: "movie", Category: "movies", Title: "Драма фильм", Year: 2020,
		Genres: []string{"Драма"}, Rating: 9}
	provider := homeProvider("tmdb", []string{"movies", "series"}, []Shelf{
		{ID: "trending", Title: "Тренды", Items: []MediaCard{seriesDrama, seriesComedy, movieDrama}},
	})
	service := NewService(Options{Providers: []Provider{provider}})

	got, err := service.Similar(context.Background(), ProfileStandard, "series", "missing", "series", "драма", 10)
	if err != nil {
		t.Fatalf("Similar: %v", err)
	}
	// sd: 100+30+25=155, sc: 100+30=130, md: 25.
	wantIDs := []string{"sd", "sc", "md"}
	if len(got) != len(wantIDs) {
		t.Fatalf("items = %+v", got)
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("item[%d] = %q, want %q (full %+v)", i, got[i].ID, want, got)
		}
	}

	// Equal scores fall back to displayRating (rating/rating_tmdb/rating_kp),
	// then to title ascending.
	rated := []MediaCard{
		{ID: "z1", MediaType: "movie", Category: "movies", Title: "Я", RatingTMDB: 8, RatingKP: 9},
		{ID: "a1", MediaType: "movie", Category: "movies", Title: "А", Rating: 8},
		{ID: "b1", MediaType: "movie", Category: "movies", Title: "Б", RatingKP: 8.5},
	}
	provider2 := homeProvider("tmdb", []string{"movies"}, []Shelf{{ID: "trending", Title: "Тренды", Items: rated}})
	service2 := NewService(Options{Providers: []Provider{provider2}})
	got, err = service2.Similar(context.Background(), ProfileStandard, "", "", "movie", "", 10)
	if err != nil {
		t.Fatalf("Similar tie-break: %v", err)
	}
	if len(got) != 3 || got[0].ID != "b1" || got[1].ID != "a1" || got[2].ID != "z1" {
		t.Fatalf("tie-break order = %+v, want [b1 a1 z1]", got)
	}
}

func TestSimilarKidsFailClosed(t *testing.T) {
	allowed := MediaCard{ID: "kid-ok", MediaType: "kids", Category: "kids", Title: "Добрый", AgeRating: "0+",
		Genres: []string{"Мультфильм"}, Rating: 7}
	disallowed := MediaCard{ID: "kid-old", MediaType: "kids", Category: "kids", Title: "Страшный", AgeRating: "18+",
		Genres: []string{"Мультфильм"}, Rating: 9}
	unrated := MediaCard{ID: "kid-none", MediaType: "kids", Category: "kids", Title: "Без рейтинга",
		Genres: []string{"Мультфильм"}, Rating: 9}
	adult := MediaCard{ID: "vault", MediaType: "adult", Category: "adult", Title: "Vault", AgeRating: "18+",
		Genres: []string{"Мультфильм"}}
	provider := homeProvider("tmdb_kids", []string{"kids"}, []Shelf{
		{ID: "kids", Title: "Детям", Items: []MediaCard{allowed, disallowed, unrated, adult}},
	})
	service := NewService(Options{Providers: []Provider{provider}, Allowlist: []string{"0+", "6+", "G", "PG"}})

	got, err := service.Similar(context.Background(), ProfileKids, "kids", "", "kids", "Мультфильм", 10)
	if err != nil {
		t.Fatalf("Similar kids: %v", err)
	}
	if len(got) != 1 || got[0].ID != "kid-ok" {
		t.Fatalf("kids similar leaked disallowed cards: %+v", got)
	}
}

func TestSimilarLimitDefaultsAndClamping(t *testing.T) {
	cards := make([]MediaCard, 0, 40)
	for i := 0; i < 40; i++ {
		cards = append(cards, MediaCard{
			ID:        fmt.Sprintf("card-%02d", i),
			MediaType: "movie",
			Category:  "movies",
			Title:     fmt.Sprintf("Фильм %02d", i),
			Year:      2020,
		})
	}
	provider := homeProvider("tmdb", []string{"movies"}, []Shelf{{ID: "trending", Title: "Тренды", Items: cards}})
	service := NewService(Options{Providers: []Provider{provider}})

	got, err := service.Similar(context.Background(), ProfileStandard, "", "", "movie", "", 0)
	if err != nil {
		t.Fatalf("Similar default limit: %v", err)
	}
	if len(got) != 12 {
		t.Fatalf("default limit = %d, want 12", len(got))
	}
	got, err = service.Similar(context.Background(), ProfileStandard, "", "", "movie", "", -3)
	if err != nil || len(got) != 12 {
		t.Fatalf("negative limit => %d items, err=%v; want 12", len(got), err)
	}
	got, err = service.Similar(context.Background(), ProfileStandard, "", "", "movie", "", 5)
	if err != nil || len(got) != 5 {
		t.Fatalf("limit 5 => %d items, err=%v", len(got), err)
	}
	got, err = service.Similar(context.Background(), ProfileStandard, "", "", "movie", "", 100)
	if err != nil || len(got) != 30 {
		t.Fatalf("limit clamp => %d items, err=%v; want 30", len(got), err)
	}
}

func TestSimilarEmptyHome(t *testing.T) {
	emptyProvider := homeProvider("empty", []string{"movies"}, nil)
	service := NewService(Options{Providers: []Provider{emptyProvider}})
	got, err := service.Similar(context.Background(), ProfileStandard, "", "", "movie", "", 5)
	if err != nil {
		t.Fatalf("empty home must not fail: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty home => %v, want non-nil empty slice", got)
	}
}

func TestMediaCardJSONIncludesOverviewAndGenres(t *testing.T) {
	card := MediaCard{
		ID:        "tmdb:1",
		MediaType: "movie",
		Category:  "movies",
		Title:     "Дюна",
		Overview:  "Пустынная планета",
		Genres:    []string{"Фантастика", "Боевик"},
	}
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload["overview"] != "Пустынная планета" {
		t.Fatalf("overview = %v", payload["overview"])
	}
	genres, ok := payload["genres"].([]any)
	if !ok || len(genres) != 2 || genres[0] != "Фантастика" || genres[1] != "Боевик" {
		t.Fatalf("genres = %v", payload["genres"])
	}

	emptyRaw, err := json.Marshal(MediaCard{ID: "x", MediaType: "movie", Category: "movies", Title: "X"})
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	var emptyPayload map[string]any
	if err := json.Unmarshal(emptyRaw, &emptyPayload); err != nil {
		t.Fatalf("unmarshal empty: %v", err)
	}
	if _, exists := emptyPayload["overview"]; exists {
		t.Fatalf("empty overview must be omitted: %s", emptyRaw)
	}
	if _, exists := emptyPayload["genres"]; exists {
		t.Fatalf("empty genres must be omitted: %s", emptyRaw)
	}
}
