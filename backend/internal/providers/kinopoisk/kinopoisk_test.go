package kinopoisk

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAgainstFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "kp-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v2.1/films/search-by-keyword" || r.URL.Query().Get("keyword") != "мастер" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"films":[
			{"filmId":4321,"nameRu":"Мастер и Маргарита","nameEn":"Master and Margarita","year":"2024","rating":"8.1","posterUrl":"https://kp.example/p.jpg","type":"FILM"},
			{"filmId":8765,"nameRu":"Мастер","nameEn":"","year":"2023","rating":"7.0","posterUrlPreview":"https://kp.example/p2.jpg","type":"TV_SERIES"}
		]}`))
	}))
	defer server.Close()

	client := New(server.URL, "kp-key", server.Client())
	if client.ID() != "kinopoisk_unofficial" {
		t.Fatalf("id = %q", client.ID())
	}
	cards, err := client.Search(context.Background(), "мастер", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(cards))
	}
	first := cards[0]
	if first.ID != "kp:4321" || first.KPID == nil || *first.KPID != 4321 || first.Title != "Мастер и Маргарита" || first.Year != 2024 || first.RatingKP != 8.1 || first.MediaType != "movie" {
		t.Fatalf("unexpected first card: %+v", first)
	}
	second := cards[1]
	if second.MediaType != "series" || second.Category != "series" || second.PosterURL != "https://kp.example/p2.jpg" || second.Title != "Мастер" {
		t.Fatalf("unexpected second card: %+v", second)
	}
	// Limit is respected.
	limited, err := client.Search(context.Background(), "мастер", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit broken: %+v, %v", limited, err)
	}
}

func TestMissingKeyAndHTTPError(t *testing.T) {
	if _, err := New("", "", nil).Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "KP_API_KEY") {
		t.Fatalf("missing key must fail, got %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	if _, err := New(server.URL, "key", server.Client()).Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
}
