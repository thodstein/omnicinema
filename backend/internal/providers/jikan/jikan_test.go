package jikan

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const fixture = `{
  "data": [
    {
      "mal_id": 20,
      "title": "Naruto",
      "title_english": "Naruto",
      "title_japanese": "ナルト",
      "titles": [
        {"type": "Default", "title": "Naruto"},
        {"type": "Russian", "title": "Наруто"}
      ],
      "year": null,
      "aired": {"from": "2002-10-03T00:00:00+00:00", "to": null},
      "score": 7.97,
      "type": "TV",
      "images": {
        "jpg": {
          "image_url": "https://cdn.myanimelist.net/images/anime/13/17405.jpg",
          "large_image_url": "https://cdn.myanimelist.net/images/anime/13/17405l.jpg",
          "small_image_url": "https://cdn.myanimelist.net/images/anime/13/17405s.jpg"
        },
        "webp": {
          "image_url": "https://cdn.myanimelist.net/images/anime/13/17405.webp",
          "large_image_url": "https://cdn.myanimelist.net/images/anime/13/17405l.webp",
          "small_image_url": "https://cdn.myanimelist.net/images/anime/13/17405s.webp"
        }
      }
    },
    {
      "mal_id": 21,
      "title": "One Piece",
      "title_english": null,
      "title_japanese": "ワンピース",
      "titles": [{"type": "Default", "title": "One Piece"}],
      "year": 1999,
      "aired": {"from": null},
      "score": 8.7,
      "type": "TV",
      "images": {
        "jpg": {
          "image_url": "https://cdn.myanimelist.net/images/anime/6/73245.jpg",
          "large_image_url": null,
          "small_image_url": "https://cdn.myanimelist.net/images/anime/6/73245s.jpg"
        },
        "webp": {
          "image_url": null,
          "large_image_url": "https://cdn.myanimelist.net/images/anime/6/73245l.webp",
          "small_image_url": null
        }
      }
    },
    {
      "mal_id": 0,
      "title": "Broken",
      "titles": [],
      "images": {"jpg": {}, "webp": {}}
    }
  ]
}`

func TestSearchSuccess(t *testing.T) {
	var lastQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/anime" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		lastQuery = r.URL.Query()
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL+"/", server.Client())
	if client.ID() != "jikan" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 1 || cats[0] != "doramas" {
		t.Fatalf("Categories = %v", cats)
	}

	cards, err := client.Search(context.Background(), "naruto", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if lastQuery.Get("q") != "naruto" || lastQuery.Get("limit") != "10" || lastQuery.Get("sfw") != "true" {
		t.Fatalf("query params = %v", lastQuery)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}

	first := cards[0]
	if first.ID != "jikan:20" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first identity: %+v", first)
	}
	if first.Title != "Наруто" || first.OriginalTitle != "ナルト" || first.Year != 2002 {
		t.Fatalf("unexpected first title/year: %+v", first)
	}
	if first.PosterURL != "https://cdn.myanimelist.net/images/anime/13/17405l.jpg" {
		t.Fatalf("poster = %q", first.PosterURL)
	}
	if first.RatingTMDB != 0 || first.RatingKP != 0 || first.AgeRating != "" {
		t.Fatalf("unexpected ratings/age: %+v", first)
	}

	second := cards[1]
	if second.ID != "jikan:21" || second.Title != "One Piece" || second.OriginalTitle != "ワンピース" || second.Year != 1999 {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.PosterURL != "https://cdn.myanimelist.net/images/anime/6/73245.jpg" {
		t.Fatalf("poster fallback = %q", second.PosterURL)
	}

	limited, err := client.Search(context.Background(), "naruto", 1)
	if err != nil {
		t.Fatalf("limited Search: %v", err)
	}
	if lastQuery.Get("limit") != "1" {
		t.Fatalf("limit param = %q", lastQuery.Get("limit"))
	}
	if len(limited) != 1 || limited[0].ID != "jikan:20" {
		t.Fatalf("limit broken: %+v", limited)
	}

	if _, err := client.Search(context.Background(), "naruto", 50); err != nil {
		t.Fatalf("capped Search: %v", err)
	}
	if lastQuery.Get("limit") != "20" {
		t.Fatalf("limit param should be capped at 20: %q", lastQuery.Get("limit"))
	}

	if _, err := client.Search(context.Background(), "naruto", 0); err != nil {
		t.Fatalf("default limit Search: %v", err)
	}
	if lastQuery.Get("limit") != "20" {
		t.Fatalf("default limit param = %q", lastQuery.Get("limit"))
	}
}

func TestPosterWebPFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"mal_id":5,"title":"WebP Only","title_english":null,"title_japanese":null,"titles":[],"year":2020,"aired":{"from":null},"images":{"jpg":{"image_url":null,"large_image_url":null,"small_image_url":null},"webp":{"image_url":null,"large_image_url":null,"small_image_url":"https://cdn.myanimelist.net/images/small.webp"}}}]}`))
	}))
	defer server.Close()

	cards, err := New(server.URL, server.Client()).Search(context.Background(), "webp", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %+v", cards)
	}
	if cards[0].PosterURL != "https://cdn.myanimelist.net/images/small.webp" {
		t.Fatalf("poster = %q", cards[0].PosterURL)
	}
	if cards[0].OriginalTitle != "WebP Only" {
		t.Fatalf("original title = %q", cards[0].OriginalTitle)
	}
	if cards[0].Year != 2020 {
		t.Fatalf("year = %d", cards[0].Year)
	}
}

func TestSearchHTTPErrors(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()
			_, err := New(server.URL, server.Client()).Search(context.Background(), "naruto", 5)
			if err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("err = %v, want HTTP %d", err, status)
			}
			if status == http.StatusTooManyRequests && !strings.Contains(err.Error(), "лимит") {
				t.Fatalf("429 error should mention limit: %v", err)
			}
		})
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	_, err := New(server.URL, server.Client()).Search(context.Background(), "  ", 5)
	if err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("err = %v, want empty query error", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestSearchInvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))
	defer server.Close()

	_, err := New(server.URL, server.Client()).Search(context.Background(), "naruto", 5)
	if err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v, want JSON error", err)
	}
}

func TestNewRequiresBaseURL(t *testing.T) {
	client := New("", nil)
	if client.baseURL != "" || client.http == nil {
		t.Fatalf("empty baseURL must stay empty: %+v", client)
	}
	if _, err := New("", &http.Client{}).Search(context.Background(), "naruto", 5); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL search error = %v", err)
	}
	if trimmed := New("https://example.test/v4/", nil); trimmed.baseURL != "https://example.test/v4" {
		t.Fatalf("baseURL = %q", trimmed.baseURL)
	}
}
