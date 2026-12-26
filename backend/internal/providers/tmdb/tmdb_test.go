package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndHomeAgainstFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("include_adult") != "false" {
			t.Errorf("include_adult must be false, got %q", r.URL.Query().Get("include_adult"))
		}
		switch r.URL.Path {
		case "/search/multi":
			if r.URL.Query().Get("query") != "дюна" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"results":[
				{"id":438631,"media_type":"movie","title":"Дюна","original_title":"Dune","release_date":"2021-09-15","vote_average":7.8,"poster_path":"/dune.jpg","backdrop_path":"/dune_bg.jpg","adult":false},
				{"id":90228,"media_type":"tv","name":"Дюна: Пророчество","original_name":"Dune: Prophecy","first_air_date":"2024-11-17","vote_average":7.1,"poster_path":"/prophecy.jpg","adult":false},
				{"id":999,"media_type":"person","name":"Тимоти Шаламе"},
				{"id":666,"media_type":"movie","title":"Adult film","adult":true}
			]}`))
		case "/trending/all/week":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"media_type":"movie","title":"Тренд","release_date":"2025-01-01"}]}`))
		case "/movie/now_playing":
			_, _ = w.Write([]byte(`{"results":[{"id":2,"title":"Новинка","release_date":"2026-02-02"}]}`))
		case "/tv/on_the_air":
			_, _ = w.Write([]byte(`{"results":[{"id":3,"name":"Онгоинг","first_air_date":"2026-03-03"}]}`))
		case "/trending/movie/week":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"media_type":"movie","title":"Тренд","release_date":"2025-01-01"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())
	if client.ID() != "tmdb" || len(client.Categories()) != 2 {
		t.Fatal("provider metadata mismatch")
	}

	cards, err := client.Search(context.Background(), "дюна", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("expected 2 cards (person and adult filtered), got %d: %+v", len(cards), cards)
	}
	movie := cards[0]
	if movie.ID != "tmdb:438631" || movie.MediaType != "movie" || movie.Category != "movies" || movie.Year != 2021 || movie.TMDBID == nil || *movie.TMDBID != 438631 {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if !strings.HasPrefix(movie.PosterURL, "https://image.tmdb.org/t/p/w500/") {
		t.Fatalf("poster url = %q", movie.PosterURL)
	}
	series := cards[1]
	if series.MediaType != "series" || series.Category != "series" || series.Title != "Дюна: Пророчество" || series.Year != 2024 {
		t.Fatalf("unexpected series card: %+v", series)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 3 {
		t.Fatalf("expected 3 shelves, got %d", len(shelves))
	}
	titles := []string{shelves[0].Title, shelves[1].Title, shelves[2].Title}
	if titles[0] != "Тренды недели" || titles[1] != "Новые релизы в 4K HDR" || titles[2] != "Онгоинги с новыми сериями" {
		t.Fatalf("shelf titles = %v", titles)
	}
	if shelves[1].Items[0].Category != "movies" || shelves[2].Items[0].MediaType != "series" {
		t.Fatalf("shelf item mapping broken: %+v", shelves)
	}

	moviesOnly, err := client.Home(context.Background(), "movies")
	if err != nil || len(moviesOnly) != 2 {
		t.Fatalf("movies-only shelves: %+v, %v", moviesOnly, err)
	}
}

func TestErrorsAreReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	client := New(server.URL, "key", "", server.Client())
	if _, err := client.Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected HTTP 429 error, got %v", err)
	}
	noKey := New(server.URL, "", "", server.Client())
	if _, err := noKey.Search(context.Background(), "q", 5); err == nil {
		t.Fatal("missing API key must fail without network call")
	}
}

func TestImageURLAndYearHelpers(t *testing.T) {
	if got := imageURL(defaultImageBase, ""); got != "" {
		t.Fatalf("empty path => %q", got)
	}
	if got := imageURL(defaultImageBase, "https://cdn.example/a.jpg"); got != "https://cdn.example/a.jpg" {
		t.Fatalf("absolute url => %q", got)
	}
	if parseYear("bad") != 0 || parseYear("2024-01-01") != 2024 || fmt.Sprint(parseYear("")) != "0" {
		t.Fatal("parseYear mismatch")
	}
}
