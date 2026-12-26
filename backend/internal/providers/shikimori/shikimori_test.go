package shikimori

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAgainstFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api/animes" || r.URL.Query().Get("search") != "дорам" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[
			{"id":51009,"name":"Jujutsu Kaisen","russian":"Магическая битва","kind":"tv","score":"8.6","aired_on":"2020-10-03","image":{"original":"/system/animes/original/51009.jpg","preview":"/system/animes/preview/51009.jpg"}},
			{"id":777,"name":"No Russian Title","russian":"","kind":"movie","score":7.1,"aired_on":"2023-01-01","image":{"preview":"https://cdn.example/p.jpg"}}
		]}`))
	}))
	defer server.Close()

	client := New(server.URL+"/api", "ru-RU", server.Client())
	if client.ID() != "shikimori" || len(client.Categories()) != 1 || client.Categories()[0] != "doramas" {
		t.Fatal("provider metadata mismatch")
	}
	cards, err := client.Search(context.Background(), "дорам", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "shikimori:51009" || first.Title != "Магическая битва" || first.OriginalTitle != "Jujutsu Kaisen" || first.MediaType != "dorama" || first.Category != "doramas" || first.Year != 2020 {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.PosterURL != server.URL+"/system/animes/original/51009.jpg" {
		t.Fatalf("poster url = %q", first.PosterURL)
	}
	second := cards[1]
	if second.Title != "No Russian Title" || second.PosterURL != "https://cdn.example/p.jpg" || second.Year != 2023 {
		t.Fatalf("unexpected second card: %+v", second)
	}
	limited, err := client.Search(context.Background(), "дорам", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit broken: %+v %v", limited, err)
	}
}

func TestHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	if _, err := New(server.URL, "", server.Client()).Search(context.Background(), "x", 5); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected HTTP 503 error, got %v", err)
	}
}
