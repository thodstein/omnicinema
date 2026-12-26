package trakt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAgainstFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("trakt-api-key") != "trakt-key" || r.Header.Get("trakt-api-version") != "2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/search/movie,show" || r.URL.Query().Get("query") != "дюна" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[
			{"type":"movie","score":100.5,"movie":{"title":"Дюна","year":2021,"rating":7.8,"ids":{"trakt":101,"slug":"dune-2021","imdb":"tt1160419","tmdb":438631}}},
			{"type":"show","score":90.1,"show":{"title":"Дюна: Пророчество","year":2024,"ids":{"trakt":202,"slug":"dune-prophecy","imdb":"tt10466872","tmdb":90228}}},
			{"type":"list","score":1}
		]}`))
	}))
	defer server.Close()

	client := New(server.URL, "trakt-key", server.Client())
	if client.ID() != "trakt" {
		t.Fatalf("id = %q", client.ID())
	}
	cards, err := client.Search(context.Background(), "дюна", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(cards))
	}
	movie := cards[0]
	if movie.ID != "trakt:101" || movie.MediaType != "movie" || movie.Category != "movies" || movie.Year != 2021 {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if movie.TMDBID == nil || *movie.TMDBID != 438631 || movie.IMDBID == nil || *movie.IMDBID != "tt1160419" {
		t.Fatalf("cross ids missing: %+v", movie)
	}
	if cards[1].MediaType != "series" || cards[1].Category != "series" || cards[1].Year != 2024 {
		t.Fatalf("unexpected show card: %+v", cards[1])
	}
	limited, err := client.Search(context.Background(), "дюна", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit broken: %+v %v", limited, err)
	}
}

func TestMissingKeyAndHTTPError(t *testing.T) {
	if _, err := New("", "", nil).Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "TRAKT_CLIENT_ID") {
		t.Fatalf("missing key must fail, got %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	if _, err := New(server.URL, "key", server.Client()).Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected HTTP 429 error, got %v", err)
	}
}
