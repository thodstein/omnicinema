package poiskkino

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const pkMatrixDoc = `{
  "id": 301,
  "name": "Матрица",
  "alternativeName": "The Matrix",
  "enName": "",
  "type": "movie",
  "year": 1999,
  "description": "<p>Жизнь Томаса Андерсона разделена на две части.</p>",
  "shortDescription": "Хакер Нео узнает правду.",
  "movieLength": 136,
  "isSeries": false,
  "ageRating": 18,
  "ratingMpaa": "r",
  "rating": {"kp": 8.501, "imdb": 8.7, "tmdb": 8.2},
  "externalId": {"kpHD": "4824a95e", "imdb": "tt0133093", "tmdb": 603},
  "poster": {"url": "https://cdn.example/poster.jpg", "previewUrl": "https://cdn.example/poster-preview.jpg"},
  "backdrop": {"url": "https://cdn.example/backdrop.jpg", "previewUrl": "https://cdn.example/backdrop-preview.jpg"},
  "genres": [{"id": 2, "name": "фантастика"}, {"id": 3, "name": "боевик"}],
  "names": [
    {"language": "EN", "name": "The Matrix", "type": "Original title on tmdb"},
    {"language": "RU", "name": "Матрица", "type": "Russian title on tmdb"}
  ]
}`

const pkSeriesDoc = `{
  "id": 464963,
  "name": "Игра престолов",
  "alternativeName": "Game of Thrones",
  "enName": "",
  "type": "tv-series",
  "year": 2011,
  "description": "Борьба за Железный трон.",
  "isSeries": true,
  "ageRating": 18,
  "rating": {"kp": 9.0, "imdb": 9.2},
  "externalId": {"imdb": "tt0944947", "tmdb": 1399},
  "poster": {"url": "https://cdn.example/got.jpg"},
  "genres": [{"name": "фэнтези"}],
  "names": [{"language": "EN", "name": "Game of Thrones"}]
}`

func TestPoiskKinoSearchMapping(t *testing.T) {
	var mu sync.Mutex
	var gotKey, gotQuery, gotLimit string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.4/movie/search" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		gotKey = r.Header.Get("X-API-KEY")
		gotQuery = r.URL.Query().Get("query")
		gotLimit = r.URL.Query().Get("limit")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"docs":[` + pkMatrixDoc + `,` + pkSeriesDoc + `],"total":2,"limit":2,"page":1,"pages":1}`))
	}))
	defer server.Close()
	client := New(Options{ID: "poiskkino", BaseURL: server.URL + "/v1.4", Keys: []string{"key-one"}, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d", len(cards))
	}
	mu.Lock()
	if gotKey != "key-one" || gotQuery != "Матрица" || gotLimit != "2" {
		t.Fatalf("request key=%q query=%q limit=%q", gotKey, gotQuery, gotLimit)
	}
	mu.Unlock()
	first := cards[0]
	if first.ID != "poiskkino:301" || first.MediaType != "movie" || first.Category != "movies" ||
		first.Title != "Матрица" || first.OriginalTitle != "The Matrix" || first.Year != 1999 {
		t.Fatalf("unexpected movie card: %+v", first)
	}
	if first.TMDBID == nil || *first.TMDBID != 603 || first.KPID == nil || *first.KPID != 301 ||
		first.IMDBID == nil || *first.IMDBID != "tt0133093" {
		t.Fatalf("cross ids missing: %+v", first)
	}
	if first.PosterURL != "https://cdn.example/poster.jpg" || first.BackdropURL != "https://cdn.example/backdrop.jpg" {
		t.Fatalf("images: %q %q", first.PosterURL, first.BackdropURL)
	}
	if !strings.Contains(first.Overview, "Томаса Андерсона") || strings.Contains(first.Overview, "<p>") {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "фантастика" {
		t.Fatalf("genres = %v", first.Genres)
	}
	if first.Rating != 8.501 || first.RatingKP != 8.501 || first.RatingSource != "kp" {
		t.Fatalf("rating = %v/%v (%q)", first.Rating, first.RatingKP, first.RatingSource)
	}
	if first.AgeRating != "18+" {
		t.Fatalf("age rating = %q", first.AgeRating)
	}
	second := cards[1]
	if second.ID != "poiskkino:464963" || second.MediaType != "series" || second.Category != "series" ||
		second.Title != "Игра престолов" || second.OriginalTitle != "Game of Thrones" || second.Year != 2011 {
		t.Fatalf("unexpected series card: %+v", second)
	}
	if second.IMDBID == nil || *second.IMDBID != "tt0944947" || second.TMDBID == nil || *second.TMDBID != 1399 {
		t.Fatalf("series ids: %+v", second)
	}
	if second.Rating != 9.0 || second.RatingSource != "kp" {
		t.Fatalf("series rating = %v (%q)", second.Rating, second.RatingSource)
	}
	if cats := client.Categories(); len(cats) != 2 || cats[0] != "movies" || cats[1] != "series" {
		t.Fatalf("categories = %v", cats)
	}
	if shelves, err := client.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("Home = %v, %v", shelves, err)
	}
}

func TestPoiskKinoCacheTTLAndClone(t *testing.T) {
	var calls int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		_, _ = w.Write([]byte(`{"docs":[` + pkMatrixDoc + `]}`))
	}))
	defer server.Close()
	now := time.Unix(1_800_000_000, 0)
	client := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-one"}, HTTPClient: server.Client()})
	client.now = func() time.Time { return now }
	first, err := client.Search(context.Background(), "Матрица", 5)
	if err != nil || len(first) != 1 {
		t.Fatalf("first search = %v, %v", first, err)
	}
	first[0].Title = "mutated"
	second, err := client.Search(context.Background(), "Матрица", 5)
	if err != nil || len(second) != 1 {
		t.Fatalf("second search = %v, %v", second, err)
	}
	if second[0].Title != "Матрица" {
		t.Fatalf("cache must not expose mutable slice: %q", second[0].Title)
	}
	mu.Lock()
	if calls != 1 {
		t.Fatalf("cache calls = %d, want 1", calls)
	}
	mu.Unlock()
	now = now.Add(24*time.Hour + time.Minute)
	if _, err := client.Search(context.Background(), "Матрица", 5); err != nil {
		t.Fatalf("expired search: %v", err)
	}
	mu.Lock()
	if calls != 2 {
		t.Fatalf("cache expiry calls = %d, want 2", calls)
	}
	mu.Unlock()
}

func TestPoiskKinoGetByIDAndNotFound(t *testing.T) {
	var calls int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		switch r.URL.Path {
		case "/v1.4/movie/301":
			_, _ = w.Write([]byte(pkMatrixDoc))
		case "/v1.4/movie/999":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found","statusCode":404}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-one"}, HTTPClient: server.Client()})
	card, err := client.GetByID(context.Background(), 301)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if card.ID != "poiskkino:301" || card.Title != "Матрица" || card.KPID == nil || *card.KPID != 301 {
		t.Fatalf("card = %+v", card)
	}
	if _, err := client.GetByID(context.Background(), 301); err != nil {
		t.Fatalf("cached GetByID: %v", err)
	}
	mu.Lock()
	if calls != 1 {
		t.Fatalf("detail cache calls = %d, want 1", calls)
	}
	mu.Unlock()
	if _, err := client.GetByID(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 must return ErrNotFound, got %v", err)
	}
	if _, err := client.GetByID(context.Background(), 0); err == nil {
		t.Fatal("invalid id must error")
	}
}

func TestPoiskKinoRotatesKeysOn401AndKeepsStickyKey(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-KEY")
		mu.Lock()
		seen = append(seen, key)
		mu.Unlock()
		if key == "key-bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Переданный токен некорректен!","error":"Unauthorized","statusCode":401}`))
			return
		}
		_, _ = w.Write([]byte(`{"docs":[` + pkMatrixDoc + `]}`))
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-bad", "key-good"}, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 1)
	if err != nil || len(cards) != 1 {
		t.Fatalf("Search with rotation = %v, %v", cards, err)
	}
	// Different query avoids the cache; sticky key must be tried first.
	if _, err := client.Search(context.Background(), "Дюна", 1); err != nil {
		t.Fatalf("second Search: %v", err)
	}
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	want := []string{"key-bad", "key-good", "key-good"}
	if len(got) != len(want) {
		t.Fatalf("keys seen = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("keys seen = %v, want %v", got, want)
		}
	}
}

func TestPoiskKinoRotatesKeysOn429AndLimitError(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-KEY")
		mu.Lock()
		seen = append(seen, key)
		mu.Unlock()
		switch key {
		case "key-one":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"too many requests"}`))
		case "key-two":
			_, _ = w.Write([]byte(`{"message":"daily request limit exceeded"}`))
		default:
			_, _ = w.Write([]byte(`{"docs":[` + pkMatrixDoc + `]}`))
		}
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-one", "key-two", "key-three"}, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 1)
	if err != nil || len(cards) != 1 {
		t.Fatalf("Search = %v, %v", cards, err)
	}
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	want := []string{"key-one", "key-two", "key-three"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("keys seen = %v, want %v", got, want)
	}
	// All keys exhausted -> explicit error.
	exhausted := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-one"}, HTTPClient: server.Client()})
	if _, err := exhausted.Search(context.Background(), "Матрица", 1); err == nil || !strings.Contains(err.Error(), "исчерпаны") {
		t.Fatalf("exhausted keys error = %v", err)
	}
}

func TestPoiskKinoEmptyAndErrors(t *testing.T) {
	var handler func(w http.ResponseWriter, r *http.Request)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL + "/v1.4", Keys: []string{"key-one"}, HTTPClient: server.Client()})
	handler = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"docs":[]}`))
	}
	cards, err := client.Search(context.Background(), "Ничего", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty docs = %v, %v", cards, err)
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}
	if _, err := client.Search(context.Background(), "Матрица", 5); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}
	if _, err := client.Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("invalid JSON must error")
	}
	if _, err := client.Search(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must error")
	}
	if _, err := New(Options{BaseURL: server.URL}).Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("missing API key must error")
	}
	if _, err := New(Options{Keys: []string{"key-one"}}).Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("missing base_url must error")
	}
	// Timeout.
	handler = func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		_, _ = w.Write([]byte(`{"docs":[]}`))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "Матрица", 5); err == nil {
		t.Fatal("timeout must error")
	}
}

func TestPoiskKinoCardFallbacks(t *testing.T) {
	var rawDoc map[string]any
	if err := json.Unmarshal([]byte(pkMatrixDoc), &rawDoc); err != nil {
		t.Fatal(err)
	}
	rawDoc["rating"] = map[string]any{"imdb": 7.5}
	rawDoc["ageRating"] = 0
	rawDoc["poster"] = map[string]any{"url": "not-a-url"}
	client := New(Options{BaseURL: "https://api.poiskkino.dev/v1.4", Keys: []string{"key-one"}})
	encoded, _ := json.Marshal(rawDoc)
	var parsed doc
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		t.Fatal(err)
	}
	card, ok := client.toCard(parsed)
	if !ok {
		t.Fatal("card must be built")
	}
	if card.Rating != 7.5 || card.RatingSource != "imdb" || card.AgeRating != "" || card.PosterURL != "" {
		t.Fatalf("fallback mapping = %+v", card)
	}
}
