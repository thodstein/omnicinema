package itunes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchMoviesAndSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("term") != "дюна" || r.URL.Query().Get("country") != "RU" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Query().Get("media") {
		case "movie":
			_, _ = w.Write([]byte(`{"resultCount":3,"results":[
				{"trackId":1001,"trackName":"Дюна","releaseDate":"2021-09-16T07:00:00Z","artworkUrl100":"https://is1.mzstatic.com/dune/100x100bb.jpg","primaryGenreName":"Фантастика"},
				{"trackId":0,"trackName":"Без id"},
				{"trackId":1001,"trackName":"Дубль","releaseDate":"2021-01-01T00:00:00Z"}
			]}`))
		case "tvShow":
			_, _ = w.Write([]byte(`{"resultCount":1,"results":[
				{"collectionId":2002,"collectionName":"Дюна: Пророчество","artistName":"HBO","releaseDate":"2024-11-17T08:00:00Z","artworkUrl100":"https://is1.mzstatic.com/prophecy/100x100bb.jpg"}
			]}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := New(server.URL, "ru_ru", "itunes_fallback", server.Client())
	if client.ID() != "itunes_fallback" || len(client.Categories()) != 2 {
		t.Fatal("provider metadata mismatch")
	}
	cards, err := client.Search(context.Background(), "дюна", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2 (dupes/empty filtered): %+v", len(cards), cards)
	}
	movie := cards[0]
	if movie.ID != "itunes:movie:1001" || movie.MediaType != "movie" || movie.Category != "movies" || movie.Year != 2021 {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if movie.PosterURL != "https://is1.mzstatic.com/dune/600x600bb.jpg" {
		t.Fatalf("poster must be upscaled: %q", movie.PosterURL)
	}
	series := cards[1]
	if series.ID != "itunes:series:2002" || series.MediaType != "series" || series.Category != "series" || series.Title != "Дюна: Пророчество" || series.OriginalTitle != "HBO" {
		t.Fatalf("unexpected series card: %+v", series)
	}

	limited, err := client.Search(context.Background(), "дюна", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit broken: %+v, %v", limited, err)
	}
	if _, err := client.Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestSearchPartialFailureAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("media") == "movie" {
			_, _ = w.Write([]byte(`{"resultCount":1,"results":[{"trackId":7,"trackName":"Фильм","releaseDate":"2020-01-01T00:00:00Z"}]}`))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	client := New(server.URL, "", "", server.Client())
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil || len(cards) != 1 || cards[0].Title != "Фильм" {
		t.Fatalf("partial failure must return available cards: %+v, %v", cards, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer failing.Close()
	if _, err := New(failing.URL, "", "", failing.Client()).Search(context.Background(), "x", 5); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("both failures must return an error, got %v", err)
	}
}
