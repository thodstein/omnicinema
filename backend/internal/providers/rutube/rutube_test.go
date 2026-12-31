package rutube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	rutubeTestMovieID  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rutubeTestSeriesID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	rutubeTestOtherID  = "cccccccccccccccccccccccccccccccc"
)

func rutubeTestOptions(serverURL string) Options {
	return Options{
		ID:                "rutube",
		BaseURL:           serverURL,
		Query:             "фильм",
		ShelfTitle:        "RuTube",
		SourceURLTemplate: "https://rutube.ru/video/{video_id}/",
	}
}

func rutubeWriteJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

func TestRutubeProviderSearchAndHome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/search/video/" || r.URL.Query().Get("query") != "фильм" {
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") || r.Header.Get("Referer") == "" {
			t.Errorf("headers missing: %+v", r.Header)
		}
		rutubeWriteJSON(w, map[string]any{"results": []map[string]any{
			{
				"id": rutubeTestMovieID, "title": "Матрица (1999)", "description": "Описание фильма",
				"duration": 8000, "thumbnail_url": "https://pic.rtbcdn.ru/movie.jpg",
				"author": map[string]any{"name": "Канал"}, "category": map[string]any{"name": "Фильмы"},
				"pg_rating": map[string]any{"age": 16}, "is_adult": false,
			},
			{
				"id": rutubeTestSeriesID, "title": "Сериал (2021)", "duration": 2700,
				"category": map[string]any{"name": "Сериалы"},
			},
			{"id": rutubeTestOtherID, "title": "Adult Film (2020)", "duration": 7000, "category": map[string]any{"name": "Фильмы"}, "is_adult": true},
			{"id": rutubeTestOtherID, "title": "Hidden Film (2020)", "duration": 7000, "category": map[string]any{"name": "Фильмы"}, "is_hidden": true},
			{"id": rutubeTestOtherID, "title": "Short (2020)", "duration": 45, "category": map[string]any{"name": "Фильмы"}},
			{"id": rutubeTestOtherID, "title": "Фильм трейлер", "duration": 7000, "category": map[string]any{"name": "Фильмы"}},
			{"id": "../bad", "title": "Bad ID (2020)", "duration": 7000, "category": map[string]any{"name": "Фильмы"}},
		}})
	}))
	defer server.Close()

	client := New(rutubeTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	movie := cards[0]
	if movie.ID != "rutube:"+rutubeTestMovieID || movie.Title != "Матрица (1999)" || movie.Year != 1999 {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if movie.MediaType != "movie" || movie.Category != "movies" || movie.AgeRating != "" {
		t.Fatalf("unexpected movie classification/age: %+v", movie)
	}
	if movie.PosterURL != "https://pic.rtbcdn.ru/movie.jpg" || movie.Overview != "Описание фильма" {
		t.Fatalf("unexpected poster/overview: %+v", movie)
	}
	if movie.SourceURL != "https://rutube.ru/video/"+rutubeTestMovieID+"/" {
		t.Fatalf("source url = %q", movie.SourceURL)
	}
	series := cards[1]
	if series.ID != "rutube:"+rutubeTestSeriesID || series.MediaType != "series" || series.Category != "series" {
		t.Fatalf("unexpected series card: %+v", series)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil || len(shelves) != 2 || shelves[0].ID != "rutube" || shelves[0].Title != "RuTube" || shelves[1].ID != "all_sources" {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves, err := client.Home(context.Background(), "kids"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}
}

func TestRutubeProviderHomeFiltersByCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/search/video/" {
			http.NotFound(w, r)
			return
		}
		rutubeWriteJSON(w, map[string]any{"results": []map[string]any{
			{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "title": "Матрица (1999)", "duration": 8000, "category": map[string]any{"name": "Фильмы"}},
			{"id": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "title": "Сериал (2021)", "duration": 2700, "category": map[string]any{"name": "Сериалы"}},
			{"id": "cccccccccccccccccccccccccccccccc", "title": "Концерт (2021)", "duration": 3600, "category": map[string]any{"name": "Концерты"}},
			{"id": "dddddddddddddddddddddddddddddddd", "title": "Клип (2021)", "duration": 180, "category": map[string]any{"name": "Клипы"}},
		}})
	}))
	defer server.Close()
	client := New(rutubeTestOptions(server.URL))
	client.http = server.Client()
	wantIDs := map[string]string{
		"movies":   "rutube:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"series":   "rutube:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"concerts": "rutube:cccccccccccccccccccccccccccccccc",
		"clips":    "rutube:dddddddddddddddddddddddddddddddd",
	}
	for category, wantID := range wantIDs {
		shelves, err := client.Home(context.Background(), category)
		if err != nil || len(shelves) != 2 {
			t.Fatalf("Home(%q) = %+v, %v", category, shelves, err)
		}
		for _, shelf := range shelves {
			if len(shelf.Items) != 1 || shelf.Items[0].ID != wantID || shelf.Items[0].Category != category {
				t.Fatalf("Home(%q) shelf %q leaked items: %+v", category, shelf.ID, shelf.Items)
			}
		}
	}
}

func TestRutubeProviderErrorsAndTimeout(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rutubeWriteJSON(w, map[string]any{"results": []any{}})
	}))
	defer empty.Close()
	client := New(rutubeTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty = %v, %v", cards, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusTooManyRequests)
	}))
	defer failing.Close()
	client = New(rutubeTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "фильм", 5); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(rutubeTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "фильм", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "фильм", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(rutubeTestOptions(empty.URL)).Search(context.Background(), " ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
}
