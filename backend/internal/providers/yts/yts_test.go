package yts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const ytsMoviesFixture = `{
  "status": "ok",
  "data": {
    "movie_count": 5,
    "movies": [
      {
        "id": 59406,
        "imdb_code": " tt30849138 ",
        "title": "Matrix: Generation",
        "year": 2024,
        "rating": 6.3,
        "mpa_rating": " pg ",
        "synopsis": "  A documentary about the Matrix.  ",
        "genres": ["Action", " Action ", "", "Sci-Fi"],
        "small_cover_image": "https://img.example/small-59406.jpg",
        "medium_cover_image": "https://img.example/medium-59406.jpg",
        "large_cover_image": "https://img.example/large-59406.jpg",
        "torrents": [
          {"hash": "937C000000000000000000000000000000000001", "quality": "720p", "type": "web", "seeds": 5, "peers": 6, "size_bytes": 511568773}
        ]
      },
      {
        "id": 59407,
        "imdb_code": "   ",
        "title": "Kids Movie",
        "year": 2020,
        "rating": 7.1,
        "mpa_rating": "g",
        "genres": ["Animation"],
        "small_cover_image": "https://img.example/small-59407.jpg",
        "medium_cover_image": "ftp://bad.example/medium-59407.jpg",
        "large_cover_image": "https://img.example/large-59407.jpg",
        "torrents": []
      },
      {
        "id": 59408,
        "imdb_code": "tt00000003",
        "title": "Tiny Film",
        "year": 2019,
        "rating": 5.2,
        "mpa_rating": "R",
        "genres": ["Drama"],
        "small_cover_image": "https://img.example/small-59408.jpg",
        "medium_cover_image": "",
        "large_cover_image": "",
        "torrents": []
      },
      {
        "id": 59409,
        "imdb_code": "",
        "title": "No Rating Film",
        "year": 2018,
        "rating": 4.4,
        "mpa_rating": "   ",
        "genres": ["Comedy"],
        "small_cover_image": "",
        "medium_cover_image": "https://img.example/medium-59409.jpg",
        "large_cover_image": "",
        "torrents": []
      },
      {
        "id": 59410,
        "imdb_code": "tt00000005",
        "title": "Teen Film",
        "year": 2021,
        "rating": 6.0,
        "mpa_rating": "PG-13",
        "genres": ["Adventure"],
        "small_cover_image": "https://img.example/small-59410.jpg",
        "medium_cover_image": "https://img.example/medium-59410.jpg",
        "large_cover_image": "https://img.example/large-59410.jpg",
        "torrents": []
      }
    ]
  }
}`

type ytsCapture struct {
	mu     sync.Mutex
	params []url.Values
	paths  []string
}

func (c *ytsCapture) record(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.params = append(c.params, r.URL.Query())
	c.paths = append(c.paths, r.URL.Path)
}

func (c *ytsCapture) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.params)
}

func (c *ytsCapture) at(index int) url.Values {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= len(c.params) {
		return nil
	}
	return c.params[index]
}

func (c *ytsCapture) pathAt(index int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= len(c.paths) {
		return ""
	}
	return c.paths[index]
}

func newYTSFixtureServer(t *testing.T, body string) (*httptest.Server, *ytsCapture) {
	t.Helper()
	capture := &ytsCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.record(r)
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, capture
}

func TestYTSSearchMappingAndEncoding(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2/", Options{}, server.Client())

	if client.ID() != "yts" {
		t.Fatalf("ID() = %q, want yts", client.ID())
	}
	if categories := client.Categories(); len(categories) != 1 || categories[0] != "movies" {
		t.Fatalf("Categories() = %v, want [movies]", categories)
	}

	query := "Matrix: Generation & More"
	cards, err := client.Search(context.Background(), query, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 5 {
		t.Fatalf("cards = %d, want 5: %+v", len(cards), cards)
	}
	if capture.calls() != 1 {
		t.Fatalf("HTTP calls = %d, want 1", capture.calls())
	}
	if path := capture.pathAt(0); path != "/api/v2/list_movies.json" {
		t.Fatalf("path = %q, want /api/v2/list_movies.json", path)
	}
	params := capture.at(0)
	if params.Get("query_term") != query {
		t.Fatalf("query_term = %q, want %q", params.Get("query_term"), query)
	}
	if params.Get("limit") != "20" || params.Get("page") != "1" {
		t.Fatalf("limit/page = %q/%q, want 20/1", params.Get("limit"), params.Get("page"))
	}
	if params.Has("sort_by") {
		t.Fatalf("unexpected sort_by=%q", params.Get("sort_by"))
	}
	if params.Has("genre") {
		t.Fatalf("unexpected genre=%q on Search", params.Get("genre"))
	}

	first := cards[0]
	if first.ID != "yts:59406" || first.MediaType != "movie" || first.Category != "movies" {
		t.Fatalf("first identity = %+v", first)
	}
	if first.Title != "Matrix: Generation" || first.OriginalTitle != "Matrix: Generation" || first.Year != 2024 {
		t.Fatalf("first title/year = %+v", first)
	}
	if first.IMDBID == nil || *first.IMDBID != "tt30849138" {
		t.Fatalf("first IMDBID = %v, want tt30849138", first.IMDBID)
	}
	if first.PosterURL != "https://img.example/medium-59406.jpg" {
		t.Fatalf("first PosterURL = %q", first.PosterURL)
	}
	if first.AgeRating != "PG" {
		t.Fatalf("first AgeRating = %q, want PG", first.AgeRating)
	}
	if first.RatingTMDB != 0 || first.RatingKP != 0 {
		t.Fatalf("YTS rating must not be mapped to TMDB/KP: %+v", first)
	}
	if first.Overview != "A documentary about the Matrix." {
		t.Fatalf("first Overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Action" || first.Genres[1] != "Sci-Fi" {
		t.Fatalf("first Genres = %v, want [Action Sci-Fi]", first.Genres)
	}

	second := cards[1]
	if second.ID != "yts:59407" || second.Title != "Kids Movie" {
		t.Fatalf("second card = %+v", second)
	}
	if second.IMDBID != nil {
		t.Fatalf("blank imdb_code must produce nil IMDBID, got %q", *second.IMDBID)
	}
	if second.PosterURL != "https://img.example/large-59407.jpg" {
		t.Fatalf("second PosterURL = %q, want large fallback", second.PosterURL)
	}
	if second.AgeRating != "G" {
		t.Fatalf("second AgeRating = %q, want G", second.AgeRating)
	}

	third := cards[2]
	if third.PosterURL != "https://img.example/small-59408.jpg" {
		t.Fatalf("third PosterURL = %q, want small fallback", third.PosterURL)
	}
	if third.AgeRating != "R" {
		t.Fatalf("third AgeRating = %q, want R", third.AgeRating)
	}

	fourth := cards[3]
	if fourth.AgeRating != "" {
		t.Fatalf("fourth AgeRating = %q, want empty", fourth.AgeRating)
	}
	if fourth.IMDBID != nil {
		t.Fatalf("empty imdb_code must produce nil IMDBID")
	}
	if fourth.PosterURL != "https://img.example/medium-59409.jpg" {
		t.Fatalf("fourth PosterURL = %q", fourth.PosterURL)
	}
}

func TestYTSSearchLimitClampAndSortBy(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2", Options{SortBy: "year"}, server.Client())

	cards, err := client.Search(context.Background(), "Matrix", 2)
	if err != nil {
		t.Fatalf("Search limit=2: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(cards))
	}
	params := capture.at(0)
	if params.Get("limit") != "2" || params.Get("sort_by") != "year" || params.Get("page") != "1" {
		t.Fatalf("params = %v", params)
	}

	cards, err = client.Search(context.Background(), "Matrix", 999)
	if err != nil {
		t.Fatalf("Search limit=999: %v", err)
	}
	if len(cards) != 5 {
		t.Fatalf("cards = %d, want 5", len(cards))
	}
	if limit := capture.at(1).Get("limit"); limit != "50" {
		t.Fatalf("clamped limit = %q, want 50", limit)
	}

	if _, err := client.Search(context.Background(), "Matrix", -5); err != nil {
		t.Fatalf("Search negative limit: %v", err)
	}
	if limit := capture.at(2).Get("limit"); limit != "20" {
		t.Fatalf("default limit = %q, want 20", limit)
	}
}

func TestYTSSearchValidationAndBaseURL(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2", Options{}, server.Client())
	_, err := client.Search(context.Background(), "   ", 5)
	if err == nil || err.Error() != "YTS: пустой поисковый запрос" {
		t.Fatalf("empty query err = %v", err)
	}
	if capture.calls() != 0 {
		t.Fatalf("empty query must not perform HTTP requests, got %d", capture.calls())
	}

	noBase := New("", Options{}, nil)
	if _, err := noBase.Search(context.Background(), "Matrix", 5); err == nil || err.Error() != "YTS: base_url не задан" {
		t.Fatalf("Search without base_url err = %v", err)
	}
	if _, err := noBase.Home(context.Background(), ""); err == nil || err.Error() != "YTS: base_url не задан" {
		t.Fatalf("Home without base_url err = %v", err)
	}
	shelves, err := New("", Options{Category: "movies"}, nil).Home(context.Background(), "kids")
	if err != nil || shelves != nil {
		t.Fatalf("Home wrong category = %v, %v; want nil, nil", shelves, err)
	}
}

func TestYTSSearchHTTPJSONAndEmptyHandling(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantSubstr []string
		wantEmpty  bool
	}{
		{
			name:       "rate limited",
			status:     http.StatusTooManyRequests,
			body:       `too many requests`,
			wantSubstr: []string{"YTS", "429", "лимит"},
		},
		{
			name:       "server error",
			status:     http.StatusInternalServerError,
			body:       `oops`,
			wantSubstr: []string{"YTS", "500"},
		},
		{
			name:       "broken json",
			status:     http.StatusOK,
			body:       `{"status":"ok","data":`,
			wantSubstr: []string{"YTS", "JSON"},
		},
		{
			name:       "api error status",
			status:     http.StatusOK,
			body:       `{"status":"error","status_message":"bad query"}`,
			wantSubstr: []string{"YTS", "bad query"},
		},
		{
			name:      "empty movies",
			status:    http.StatusOK,
			body:      `{"status":"ok","data":{"movie_count":0,"movies":[]}}`,
			wantEmpty: true,
		},
		{
			name:      "missing data",
			status:    http.StatusOK,
			body:      `{"status":"ok","data":{}}`,
			wantEmpty: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := New(server.URL+"/api/v2", Options{}, server.Client())
			cards, err := client.Search(context.Background(), "Matrix", 5)
			if tc.wantEmpty {
				if err != nil {
					t.Fatalf("Search: %v", err)
				}
				if len(cards) != 0 {
					t.Fatalf("cards = %d, want 0", len(cards))
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error, got cards=%+v", cards)
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestYTSKidsRatingFilter(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2", Options{
		ID:             "yts_kids",
		Category:       "kids",
		MediaType:      "movie",
		AllowedRatings: []string{" g ", "PG"},
		Genre:          "Animation",
	}, server.Client())

	if client.ID() != "yts_kids" {
		t.Fatalf("ID() = %q", client.ID())
	}
	if categories := client.Categories(); len(categories) != 1 || categories[0] != "kids" {
		t.Fatalf("Categories() = %v, want [kids]", categories)
	}

	cards, err := client.Search(context.Background(), "kids", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("filtered cards = %d, want 2: %+v", len(cards), cards)
	}
	if cards[0].ID != "yts:59406" || cards[0].AgeRating != "PG" || cards[0].Category != "kids" {
		t.Fatalf("card[0] = %+v", cards[0])
	}
	if cards[1].ID != "yts:59407" || cards[1].AgeRating != "G" || cards[1].Category != "kids" {
		t.Fatalf("card[1] = %+v", cards[1])
	}
	if genre := capture.at(0).Get("genre"); genre != "" {
		t.Fatalf("Search must not send genre, got %q", genre)
	}

	// Fail-closed: an allowlist containing only blank values drops every card.
	blankAllow := New(server.URL+"/api/v2", Options{AllowedRatings: []string{"  "}}, server.Client())
	cards, err = blankAllow.Search(context.Background(), "kids", 10)
	if err != nil {
		t.Fatalf("Search blank allowlist: %v", err)
	}
	if len(cards) != 0 {
		t.Fatalf("blank allowlist must drop all cards, got %d", len(cards))
	}
}

func TestYTSHomeMoviesShelfAndParams(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2", Options{}, server.Client())

	shelves, err := client.Home(context.Background(), "movies")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 {
		t.Fatalf("shelves = %d, want 1", len(shelves))
	}
	shelf := shelves[0]
	if shelf.ID != "movies" || shelf.Title != "Фильмы YTS" {
		t.Fatalf("shelf meta = %+v", shelf)
	}
	if len(shelf.Items) != 5 {
		t.Fatalf("shelf items = %d, want 5", len(shelf.Items))
	}
	params := capture.at(0)
	if params.Get("limit") != "24" || params.Get("page") != "1" || params.Get("sort_by") != "rating" {
		t.Fatalf("Home params = %v", params)
	}
	if params.Has("genre") {
		t.Fatalf("unexpected genre=%q", params.Get("genre"))
	}
	if params.Has("query_term") {
		t.Fatalf("Home must not send query_term: %v", params)
	}

	shelves, err = client.Home(context.Background(), "")
	if err != nil || len(shelves) != 1 || shelves[0].ID != "movies" {
		t.Fatalf("Home empty category = %+v, %v", shelves, err)
	}
	shelves, err = client.Home(context.Background(), "kids")
	if err != nil || shelves != nil {
		t.Fatalf("Home wrong category = %+v, %v; want nil, nil", shelves, err)
	}
	if capture.calls() != 2 {
		t.Fatalf("HTTP calls = %d, want 2 (wrong category must not query)", capture.calls())
	}
}

func TestYTSHomeKidsGenreAndFilter(t *testing.T) {
	server, capture := newYTSFixtureServer(t, ytsMoviesFixture)
	client := New(server.URL+"/api/v2", Options{
		Category:       "kids",
		AllowedRatings: []string{"G", "PG"},
		Genre:          "Animation",
	}, server.Client())

	shelves, err := client.Home(context.Background(), "kids")
	if err != nil {
		t.Fatalf("Home kids: %v", err)
	}
	if len(shelves) != 1 {
		t.Fatalf("shelves = %d, want 1", len(shelves))
	}
	if shelves[0].ID != "kids" || shelves[0].Title != "Детям YTS" {
		t.Fatalf("kids shelf meta = %+v", shelves[0])
	}
	if len(shelves[0].Items) != 2 {
		t.Fatalf("kids items = %d, want 2", len(shelves[0].Items))
	}
	params := capture.at(0)
	if params.Get("genre") != "Animation" || params.Get("sort_by") != "rating" || params.Get("limit") != "24" || params.Get("page") != "1" {
		t.Fatalf("kids Home params = %v", params)
	}

	custom := New(server.URL+"/api/v2", Options{
		Category:       "kids",
		AllowedRatings: []string{"G"},
		Genre:          "Animation",
		ShelfTitle:     "Мультфильмы YTS",
	}, server.Client())
	shelves, err = custom.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home custom shelf: %v", err)
	}
	if len(shelves) != 1 || shelves[0].Title != "Мультфильмы YTS" || len(shelves[0].Items) != 1 {
		t.Fatalf("custom shelf = %+v", shelves)
	}

	empty := New(server.URL+"/api/v2", Options{
		Category:       "kids",
		AllowedRatings: []string{"NC-17"},
	}, server.Client())
	shelves, err = empty.Home(context.Background(), "kids")
	if err != nil || shelves != nil {
		t.Fatalf("Home empty after filter = %+v, %v; want nil, nil", shelves, err)
	}
}

func TestYTSHomeErrorAndTimeout(t *testing.T) {
	t.Run("home http error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream down", http.StatusBadGateway)
		}))
		defer server.Close()
		client := New(server.URL+"/api/v2", Options{}, server.Client())
		if _, err := client.Home(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "YTS") || !strings.Contains(err.Error(), "502") {
			t.Fatalf("Home error = %v", err)
		}
	})

	t.Run("search timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()
		client := New(server.URL+"/api/v2", Options{}, server.Client())
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err := client.Search(ctx, "Matrix", 5)
		if err == nil || !strings.Contains(err.Error(), "YTS") {
			t.Fatalf("timeout error = %v", err)
		}
	})
}
