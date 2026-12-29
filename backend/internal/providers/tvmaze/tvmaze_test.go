package tvmaze

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const fixture = `[
  {
    "score": 0.9,
    "show": {
      "id": 139,
      "name": "The Matrix",
      "premiered": "1993-01-01",
      "genres": ["Action", "Adventure"],
      "rating": {"average": 7.2},
      "image": {"medium": "https://static.tvmaze.com/medium.jpg", "original": "https://static.tvmaze.com/original.jpg"},
      "externals": {"imdb": "tt0106062", "thetvdb": 123},
      "type": "Scripted",
      "language": "English",
      "network": {"name": "CBS", "country": {"code": "US"}},
      "summary": "<p>Summary &amp; <b>more</b></p><br/>Line   two"
    }
  },
  {
    "score": 0.4,
    "show": {
      "id": 42,
      "name": "Hidden Gem",
      "premiered": null,
      "rating": {"average": null},
      "image": null,
      "externals": {"imdb": null, "thetvdb": null}
    }
  },
  {
    "score": 0.1,
    "show": {"id": 0, "name": "Broken"}
  },
  {
    "score": 0.1,
    "show": {"id": 7, "name": "   "}
  }
]`

func TestSearchSuccess(t *testing.T) {
	var gotQ, gotRawQuery, gotAccept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/search/shows" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotQ = r.URL.Query().Get("q")
		gotRawQuery = r.URL.RawQuery
		gotAccept = r.Header.Get("Accept")
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, server.Client())
	if client.ID() != "tvmaze" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 1 || cats[0] != "series" {
		t.Fatalf("Categories = %v", cats)
	}

	cards, err := client.Search(context.Background(), "matrix & more", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQ != "matrix & more" {
		t.Fatalf("q = %q", gotQ)
	}
	if !strings.Contains(gotRawQuery, "q=matrix+%26+more") {
		t.Fatalf("query not encoded: %q", gotRawQuery)
	}
	if gotAccept != "application/json" {
		t.Fatalf("Accept = %q", gotAccept)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}

	first := cards[0]
	if first.ID != "tvmaze:139" || first.MediaType != "series" || first.Category != "series" {
		t.Fatalf("unexpected first identity: %+v", first)
	}
	if first.Title != "The Matrix" || first.OriginalTitle != "The Matrix" || first.Year != 1993 {
		t.Fatalf("unexpected first title/year: %+v", first)
	}
	if first.PosterURL != "https://static.tvmaze.com/original.jpg" {
		t.Fatalf("poster = %q", first.PosterURL)
	}
	if first.IMDBID == nil || *first.IMDBID != "tt0106062" {
		t.Fatalf("imdb = %v", first.IMDBID)
	}
	if first.RatingTMDB != 0 || first.RatingKP != 0 || first.AgeRating != "" {
		t.Fatalf("unexpected ratings/age: %+v", first)
	}
	if first.Overview != "Summary & more Line two" {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Action" || first.Genres[1] != "Adventure" {
		t.Fatalf("genres = %v", first.Genres)
	}

	second := cards[1]
	if second.ID != "tvmaze:42" || second.Title != "Hidden Gem" || second.OriginalTitle != "Hidden Gem" {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.Year != 0 || second.PosterURL != "" || second.IMDBID != nil {
		t.Fatalf("unexpected second extras: %+v", second)
	}
	if second.Overview != "" || second.Genres != nil {
		t.Fatalf("missing summary/genres must map to empty values: %+v", second)
	}

	limited, err := client.Search(context.Background(), "matrix", 1)
	if err != nil {
		t.Fatalf("limited Search: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != "tvmaze:139" {
		t.Fatalf("limit broken: %+v", limited)
	}
}

func TestPosterMediumFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"score":1,"show":{"id":5,"name":"Fallback","premiered":"","image":{"original":null,"medium":"https://static.tvmaze.com/medium.jpg"},"externals":{"imdb":"  tt0000005  "}}}]`))
	}))
	defer server.Close()

	cards, err := New(server.URL, server.Client()).Search(context.Background(), "fallback", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %+v", cards)
	}
	if cards[0].PosterURL != "https://static.tvmaze.com/medium.jpg" {
		t.Fatalf("poster = %q", cards[0].PosterURL)
	}
	if cards[0].IMDBID == nil || *cards[0].IMDBID != "tt0000005" {
		t.Fatalf("imdb not trimmed: %v", cards[0].IMDBID)
	}
}

func TestSearchHTTPErrors(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()
			_, err := New(server.URL, server.Client()).Search(context.Background(), "matrix", 5)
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
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	_, err := New(server.URL, server.Client()).Search(context.Background(), "   ", 5)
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

	_, err := New(server.URL, server.Client()).Search(context.Background(), "matrix", 5)
	if err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v, want JSON error", err)
	}
}

func TestNewRequiresBaseURL(t *testing.T) {
	client := New("", nil)
	if client.baseURL != "" || client.http == nil {
		t.Fatalf("empty baseURL must stay empty: %+v", client)
	}
	if _, err := New("", &http.Client{}).Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL search error = %v", err)
	}
	if trimmed := New("https://example.test/api/", nil); trimmed.baseURL != "https://example.test/api" {
		t.Fatalf("baseURL = %q", trimmed.baseURL)
	}
}
