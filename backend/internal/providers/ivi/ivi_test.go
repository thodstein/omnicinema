package ivi

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const iviSearchFixture = `{"result":[
  {
    "id":156542,"kind":1,"object_type":"video","title":"Матрица времени","orig_title":"Before I Fall",
    "year":2017,"kp_id":556944,"kp_rating":"6.52","imdb_rating":"6.40","ivi_rating_10":7.42,
    "restrict":16,"drm_only":false,"content_paid_types":["AVOD","SVOD"],
    "genres":[127,105,97],
    "short_description":"Краткое описание фильма.",
    "description":"<p>Полное описание.</p>",
    "posters":[
      {"type":"poster-vertical","url":"https://thumbs.dfs.ivi.ru/storage0/poster.jpg"},
      {"type":"poster-horizontal","url":"https://thumbs.dfs.ivi.ru/storage0/backdrop.jpg"}
    ]
  },
  {
    "id":13695,"kind":2,"object_type":"compilation","title":"Игра престолов","orig_title":"Game of Thrones",
    "years":[2013,2011,2012],"kp_id":464963,"kp_rating":"9.00","imdb_rating":"9.20","ivi_rating_10":8.87,
    "restrict":18,"drm_only":true,"content_paid_types":["SVOD"],
    "genres":[236,100],
    "description":"<p>Борьба за трон.</p>",
    "posters":[
      {"type":"poster-horizontal","url":"https://thumbs.dfs.ivi.ru/storage0/got-horizontal.jpg"},
      {"type":"poster-vertical","url":"javascript:alert(1)"}
    ]
  }
]}`

const iviGenresFixture = `[
  {"id":14,"title":"Фильмы","genres":[{"id":127,"title":"Триллеры"},{"id":105,"title":"Драмы"},{"id":97,"title":"Детективы"}]},
  {"id":15,"title":"Сериалы","genres":[{"id":236,"title":"Фэнтези"},{"id":100,"title":"Приключения"}]}
]`

func TestIVIProviderSearchMapping(t *testing.T) {
	var mu sync.Mutex
	var searchQuery, appVersion, from, to string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mobileapi/search/v7/":
			mu.Lock()
			searchQuery = r.URL.Query().Get("query")
			appVersion = r.URL.Query().Get("app_version")
			from = r.URL.Query().Get("from")
			to = r.URL.Query().Get("to")
			mu.Unlock()
			_, _ = w.Write([]byte(iviSearchFixture))
		case "/mobileapi/categories/v3/":
			if r.URL.Query().Get("app_version") != "870" {
				http.Error(w, "app_version missing", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(iviGenresFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(Options{ID: "ivi", BaseURL: server.URL, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d", len(cards))
	}
	mu.Lock()
	if searchQuery != "Матрица" || appVersion != "870" || from != "0" || to != "5" {
		t.Fatalf("request query=%q app_version=%q from=%q to=%q", searchQuery, appVersion, from, to)
	}
	mu.Unlock()
	film := cards[0]
	if film.ID != "ivi:156542" || film.MediaType != "movie" || film.Category != "movies" ||
		film.Title != "Матрица времени" || film.OriginalTitle != "Before I Fall" || film.Year != 2017 {
		t.Fatalf("film card = %+v", film)
	}
	if film.KPID == nil || *film.KPID != 556944 {
		t.Fatalf("film kp_id = %+v", film.KPID)
	}
	if film.PosterURL != "https://thumbs.dfs.ivi.ru/storage0/poster.jpg" ||
		film.BackdropURL != "https://thumbs.dfs.ivi.ru/storage0/backdrop.jpg" {
		t.Fatalf("film images = %q %q", film.PosterURL, film.BackdropURL)
	}
	if film.Overview != "Краткое описание фильма." {
		t.Fatalf("film overview = %q", film.Overview)
	}
	if len(film.Genres) != 3 || film.Genres[0] != "Триллеры" || film.Genres[2] != "Детективы" {
		t.Fatalf("film genres = %v", film.Genres)
	}
	if film.AgeRating != "16+" {
		t.Fatalf("film age = %q", film.AgeRating)
	}
	if math.Abs(film.Rating-7.42) > 1e-9 || film.RatingSource != "ivi" || math.Abs(film.RatingKP-6.52) > 1e-9 {
		t.Fatalf("film rating = %v %v (%q)", film.Rating, film.RatingKP, film.RatingSource)
	}
	series := cards[1]
	if series.ID != "ivi:13695" || series.MediaType != "series" || series.Category != "series" ||
		series.Title != "Игра престолов" || series.OriginalTitle != "Game of Thrones" || series.Year != 2011 {
		t.Fatalf("series card = %+v", series)
	}
	if series.AgeRating != "18+" || len(series.Genres) != 2 || series.Genres[0] != "Фэнтези" {
		t.Fatalf("series genres/age = %v %q", series.Genres, series.AgeRating)
	}
	if series.PosterURL != "https://thumbs.dfs.ivi.ru/storage0/got-horizontal.jpg" || series.BackdropURL != "https://thumbs.dfs.ivi.ru/storage0/got-horizontal.jpg" {
		t.Fatalf("series images = %q %q", series.PosterURL, series.BackdropURL)
	}
	if strings.Contains(series.Overview, "<p>") {
		t.Fatalf("series overview not cleaned: %q", series.Overview)
	}
	if cats := client.Categories(); len(cats) != 2 || cats[0] != "movies" || cats[1] != "series" {
		t.Fatalf("categories = %v", cats)
	}
	if shelves, err := client.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("Home = %v, %v", shelves, err)
	}
}

func TestIVIProviderGenresFailureDegradesGracefully(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mobileapi/categories/v3/" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(iviSearchFixture))
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 5)
	if err != nil || len(cards) != 2 {
		t.Fatalf("Search = %v, %v", cards, err)
	}
	if len(cards[0].Genres) != 0 {
		t.Fatalf("genres must be omitted when dictionary is unavailable: %v", cards[0].Genres)
	}
}

func TestIVIProviderRatingFallbacksAndRestrict(t *testing.T) {
	fixture := `{"result":[
	  {"id":1,"kind":1,"title":"Без IVI","year":2020,"kp_rating":"7.1","restrict":0,"posters":[{"type":"poster-vertical","url":"javascript:alert(1)"},{"type":"poster-vertical","url":"https://cdn.example/ok.jpg"}]},
	  {"id":2,"kind":1,"title":"Только IMDb","year":2021,"imdb_rating":"6.2","restrict":6,"posters":[{"type":"poster-vertical","url":"ftp://bad"}]},
	  {"id":3,"kind":1,"title":"Без рейтинга","year":2022,"restrict":12}
	]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mobileapi/categories/v3/" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Тест", 5)
	if err != nil || len(cards) != 3 {
		t.Fatalf("Search = %v, %v", cards, err)
	}
	if cards[0].Rating != 7.1 || cards[0].RatingSource != "kp" || cards[0].AgeRating != "" || cards[0].PosterURL != "https://cdn.example/ok.jpg" {
		t.Fatalf("kp fallback = %+v", cards[0])
	}
	if cards[1].Rating != 6.2 || cards[1].RatingSource != "imdb" || cards[1].AgeRating != "6+" || cards[1].PosterURL != "" {
		t.Fatalf("imdb fallback = %+v", cards[1])
	}
	if cards[2].Rating != 0 || cards[2].RatingSource != "" || cards[2].AgeRating != "12+" {
		t.Fatalf("no rating = %+v", cards[2])
	}
}

func TestIVIProviderEmptyAndErrors(t *testing.T) {
	var handler func(w http.ResponseWriter, r *http.Request)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, HTTPClient: server.Client()})
	handler = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mobileapi/categories/v3/" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{"result":[]}`))
	}
	cards, err := client.Search(context.Background(), "Ничего", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty = %v, %v", cards, err)
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}
	if _, err := client.Search(context.Background(), "Ошибка", 5); err == nil {
		t.Fatal("HTTP 500 must error")
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mobileapi/categories/v3/" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`not-json`))
	}
	if _, err := client.Search(context.Background(), "Битый", 5); err == nil {
		t.Fatal("invalid JSON must error")
	}
	if _, err := client.Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must error")
	}
	if _, err := New(Options{}).Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("missing base_url must error")
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mobileapi/categories/v3/" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		time.Sleep(120 * time.Millisecond)
		_, _ = w.Write([]byte(`{"result":[]}`))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "Медленно", 5); err == nil {
		t.Fatal("timeout must error")
	}
}

func TestIVIProviderCacheAndTTL(t *testing.T) {
	var mu sync.Mutex
	var searchCalls, genreCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.URL.Path == "/mobileapi/categories/v3/" {
			genreCalls++
		} else {
			searchCalls++
		}
		mu.Unlock()
		if r.URL.Path == "/mobileapi/categories/v3/" {
			_, _ = w.Write([]byte(iviGenresFixture))
			return
		}
		_, _ = w.Write([]byte(iviSearchFixture))
	}))
	defer server.Close()
	now := time.Unix(1_800_000_000, 0)
	client := New(Options{BaseURL: server.URL, HTTPClient: server.Client()})
	client.now = func() time.Time { return now }
	if _, err := client.Search(context.Background(), "Матрица", 5); err != nil {
		t.Fatalf("first search: %v", err)
	}
	if _, err := client.Search(context.Background(), "Матрица", 5); err != nil {
		t.Fatalf("cached search: %v", err)
	}
	mu.Lock()
	if searchCalls != 1 || genreCalls != 1 {
		t.Fatalf("cache calls search=%d genres=%d, want 1/1", searchCalls, genreCalls)
	}
	mu.Unlock()
	now = now.Add(cacheTTL + time.Minute)
	if _, err := client.Search(context.Background(), "Матрица", 5); err != nil {
		t.Fatalf("expired search: %v", err)
	}
	mu.Lock()
	if searchCalls != 2 || genreCalls != 2 {
		t.Fatalf("expiry calls search=%d genres=%d, want 2/2", searchCalls, genreCalls)
	}
	mu.Unlock()
}
