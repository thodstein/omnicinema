package omdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const omdbSearchMatrix = `{"Search":[
  {"Title":"The Matrix","Year":"1999","imdbID":"tt0133093","Type":"movie","Poster":"https://m.media-amazon.com/images/matrix.jpg"},
  {"Title":"The Matrix Reloaded","Year":"2003","imdbID":"tt0234215","Type":"movie","Poster":"N/A"}
],"totalResults":"2","Response":"True"}`

const omdbDetailMatrix = `{
  "Title":"The Matrix","Year":"1999","Rated":"R","Runtime":"136 min",
  "Genre":"Action, Sci-Fi","Plot":"<p>A computer hacker discovers the truth.</p>",
  "Poster":"https://m.media-amazon.com/images/matrix.jpg","imdbRating":"8.7",
  "imdbID":"tt0133093","Type":"movie","Response":"True"
}`

const omdbDetailReloaded = `{
  "Title":"The Matrix Reloaded","Year":"2003","Rated":"PG-13","Runtime":"138 min",
  "Genre":"Action, Sci-Fi","Plot":"Neo fights the machines.",
  "Poster":"N/A","imdbRating":"7.2",
  "imdbID":"tt0234215","Type":"movie","Response":"True"
}`

func TestOMDbSearchMappingAndDetailEnrichment(t *testing.T) {
	var mu sync.Mutex
	var searchKeys, detailQueries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		mu.Lock()
		if got := query.Get("s"); got != "" {
			searchKeys = append(searchKeys, query.Get("apikey"))
			if got != "Matrix" {
				mu.Unlock()
				http.Error(w, "bad query", http.StatusBadRequest)
				return
			}
			mu.Unlock()
			_, _ = w.Write([]byte(omdbSearchMatrix))
			return
		}
		id := query.Get("i")
		detailQueries = append(detailQueries, id+"|"+query.Get("plot"))
		mu.Unlock()
		switch id {
		case "tt0133093":
			_, _ = w.Write([]byte(omdbDetailMatrix))
		case "tt0234215":
			_, _ = w.Write([]byte(omdbDetailReloaded))
		default:
			_, _ = w.Write([]byte(`{"Response":"False","Error":"Incorrect IMDb ID."}`))
		}
	}))
	defer server.Close()
	client := New(Options{
		ID:                "omdb",
		BaseURL:           server.URL,
		Keys:              []string{"key-one"},
		SourceURLTemplate: "https://www.imdb.com/title/{imdb_id}/",
		HTTPClient:        server.Client(),
	})
	cards, err := client.Search(context.Background(), "Matrix", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d", len(cards))
	}
	first := cards[0]
	if first.ID != "omdb:tt0133093" || first.MediaType != "movie" || first.Category != "movies" ||
		first.Title != "The Matrix" || first.Year != 1999 {
		t.Fatalf("first card = %+v", first)
	}
	if first.IMDBID == nil || *first.IMDBID != "tt0133093" {
		t.Fatalf("imdb id = %+v", first.IMDBID)
	}
	if first.PosterURL != "https://m.media-amazon.com/images/matrix.jpg" {
		t.Fatalf("poster = %q", first.PosterURL)
	}
	if first.Overview != "A computer hacker discovers the truth." {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Action" || first.Genres[1] != "Sci-Fi" {
		t.Fatalf("genres = %v", first.Genres)
	}
	if first.Rating != 8.7 || first.RatingSource != "imdb" {
		t.Fatalf("rating = %v (%q)", first.Rating, first.RatingSource)
	}
	if first.AgeRating != "R" {
		t.Fatalf("age rating = %q", first.AgeRating)
	}
	if first.SourceURL != "https://www.imdb.com/title/tt0133093/" {
		t.Fatalf("source url = %q", first.SourceURL)
	}
	second := cards[1]
	if second.ID != "omdb:tt0234215" || second.Title != "The Matrix Reloaded" || second.Year != 2003 {
		t.Fatalf("second card = %+v", second)
	}
	if second.PosterURL != "" || second.AgeRating != "PG-13" || second.Rating != 7.2 {
		t.Fatalf("second mapping = %+v", second)
	}
	mu.Lock()
	if len(searchKeys) != 1 || searchKeys[0] != "key-one" {
		t.Fatalf("search keys = %v", searchKeys)
	}
	detailSet := map[string]bool{}
	for _, query := range detailQueries {
		detailSet[query] = true
	}
	if len(detailQueries) != 2 || !detailSet["tt0133093|short"] || !detailSet["tt0234215|short"] {
		t.Fatalf("detail queries = %v", detailQueries)
	}
	mu.Unlock()
	// Second call must be served completely from the cache (search + details).
	if _, err := client.Search(context.Background(), "Matrix", 5); err != nil {
		t.Fatalf("cached Search: %v", err)
	}
	mu.Lock()
	if len(searchKeys) != 1 || len(detailQueries) != 2 {
		t.Fatalf("cache miss: searches=%d details=%d", len(searchKeys), len(detailQueries))
	}
	mu.Unlock()
	if cats := client.Categories(); len(cats) != 2 || cats[0] != "movies" || cats[1] != "series" {
		t.Fatalf("categories = %v", cats)
	}
	if shelves, err := client.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("Home = %v, %v", shelves, err)
	}
}

func TestOMDbKeyRotationAndSticky(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("apikey")
		mu.Lock()
		seen = append(seen, key)
		mu.Unlock()
		switch key {
		case "key-bad":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Response":"False","Error":"Invalid API key!"}`))
		case "key-limit":
			_, _ = w.Write([]byte(`{"Response":"False","Error":"Request limit reached!"}`))
		case "key-429":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			if r.URL.Query().Get("s") != "" {
				_, _ = w.Write([]byte(omdbSearchMatrix))
				return
			}
			_, _ = w.Write([]byte(omdbDetailMatrix))
		}
	}))
	defer server.Close()
	client := New(Options{
		BaseURL:    server.URL,
		Keys:       []string{"key-bad", "key-limit", "key-good"},
		HTTPClient: server.Client(),
	})
	cards, err := client.Search(context.Background(), "Matrix", 1)
	if err != nil || len(cards) != 1 {
		t.Fatalf("Search with rotation = %v, %v", cards, err)
	}
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	// Search: bad -> limit -> good; detail: good (sticky) only.
	want := []string{"key-bad", "key-limit", "key-good", "key-good"}
	if len(got) != len(want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	}
	// Different query (cache miss) starts from sticky key-good; failed keys are not retried.
	if _, err := client.Search(context.Background(), "Matrix 2", 1); err != nil {
		t.Fatalf("second Search: %v", err)
	}
	mu.Lock()
	got = append([]string(nil), seen...)
	mu.Unlock()
	// The detail for tt0133093 is cached, so only the search request hits the API.
	if len(got) != 5 || got[4] != "key-good" {
		t.Fatalf("sticky keys = %v, want +[key-good]", got)
	}
	// HTTP 429 rotation: invalid key-429 first, then key-good.
	rot429 := New(Options{BaseURL: server.URL, Keys: []string{"key-429", "key-good"}, HTTPClient: server.Client()})
	if _, err := rot429.Search(context.Background(), "Matrix", 1); err != nil {
		t.Fatalf("429 rotation: %v", err)
	}
	// All keys failing -> explicit exhausted error.
	exhausted := New(Options{BaseURL: server.URL, Keys: []string{"key-bad", "key-limit"}, HTTPClient: server.Client()})
	if _, err := exhausted.Search(context.Background(), "Matrix", 1); err == nil || !strings.Contains(err.Error(), "исчерпаны") {
		t.Fatalf("exhausted error = %v", err)
	}
}

func TestOMDbEmptyResultsAndErrors(t *testing.T) {
	var handler func(w http.ResponseWriter, r *http.Request)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r)
	}))
	defer server.Close()
	client := New(Options{BaseURL: server.URL, Keys: []string{"key-one"}, HTTPClient: server.Client()})
	for _, body := range []string{
		`{"Response":"False","Error":"Movie not found!"}`,
		`{"Response":"False","Error":"Too many results."}`,
	} {
		body := body
		handler = func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}
		cards, err := client.Search(context.Background(), "Unknown", 5)
		if err != nil || len(cards) != 0 {
			t.Fatalf("non-fatal empty %q => %v, %v", body, cards, err)
		}
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Response":"False","Error":"Unexpected oops"}`))
	}
	if _, err := client.Search(context.Background(), "Broken", 5); err == nil {
		t.Fatal("unknown Response=False error must be returned")
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}
	if _, err := client.Search(context.Background(), "ServerDown", 5); err == nil {
		t.Fatal("HTTP 500 must error")
	}
	handler = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}
	if _, err := client.Search(context.Background(), "BadJSON", 5); err == nil {
		t.Fatal("invalid JSON must error")
	}
	if _, err := client.Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must error")
	}
	if _, err := New(Options{BaseURL: server.URL}).Search(context.Background(), "Matrix", 5); err == nil {
		t.Fatal("missing keys must error")
	}
	if _, err := New(Options{Keys: []string{"key-one"}}).Search(context.Background(), "Matrix", 5); err == nil {
		t.Fatal("missing base_url must error")
	}
	// Detail failure degrades to the basic search fields instead of failing.
	handler = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("s") != "" {
			_, _ = w.Write([]byte(omdbSearchMatrix))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}
	cards, err := client.Search(context.Background(), "Matrix", 2)
	if err != nil || len(cards) != 2 {
		t.Fatalf("detail failure must degrade: %v, %v", cards, err)
	}
	if cards[0].Title != "The Matrix" || cards[0].Overview != "" || cards[0].Rating != 0 {
		t.Fatalf("degraded card = %+v", cards[0])
	}
	// Timeout.
	handler = func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		_, _ = w.Write([]byte(`{"Response":"False","Error":"Movie not found!"}`))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "Slow", 2); err == nil {
		t.Fatal("timeout must error")
	}
}

func TestOMDbLookupByIMDBIDAndCacheTTL(t *testing.T) {
	var calls int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		if r.URL.Query().Get("i") == "tt0133093" {
			_, _ = w.Write([]byte(omdbDetailMatrix))
			return
		}
		_, _ = w.Write([]byte(`{"Response":"False","Error":"Incorrect IMDb ID."}`))
	}))
	defer server.Close()
	now := time.Unix(1_800_000_000, 0)
	client := New(Options{BaseURL: server.URL, Keys: []string{"key-one"}, HTTPClient: server.Client()})
	client.now = func() time.Time { return now }
	card, err := client.LookupByIMDBID(context.Background(), "tt0133093")
	if err != nil {
		t.Fatalf("LookupByIMDBID: %v", err)
	}
	if card.ID != "omdb:tt0133093" || card.Title != "The Matrix" || card.Rating != 8.7 || card.AgeRating != "R" {
		t.Fatalf("card = %+v", card)
	}
	if _, err := client.LookupByIMDBID(context.Background(), "tt0133093"); err != nil {
		t.Fatalf("cached lookup: %v", err)
	}
	mu.Lock()
	if calls != 1 {
		t.Fatalf("detail cache calls = %d, want 1", calls)
	}
	mu.Unlock()
	if _, err := client.LookupByIMDBID(context.Background(), "bad-id"); err == nil {
		t.Fatal("invalid imdb id must error")
	}
	if _, err := client.LookupByIMDBID(context.Background(), "tt9999999"); err == nil {
		t.Fatal("not found must error")
	}
	now = now.Add(24*time.Hour + time.Minute)
	if _, err := client.LookupByIMDBID(context.Background(), "tt0133093"); err != nil {
		t.Fatalf("lookup after expiry: %v", err)
	}
	mu.Lock()
	if calls != 3 {
		t.Fatalf("calls after expiry = %d, want 3 (detail + notfound + refreshed)", calls)
	}
	mu.Unlock()
}

func TestOMDbRatedAndYearHelpers(t *testing.T) {
	cases := map[string]string{
		"G": "G", "PG": "PG", "PG-13": "PG-13", "R": "R", "TV-Y7": "TV-Y7", "TV-G": "TV-G",
		"N/A": "", "Not Rated": "", "Unrated": "", "": "",
	}
	for input, want := range cases {
		if got := normalizeRated(input); got != want {
			t.Errorf("normalizeRated(%q) = %q, want %q", input, got, want)
		}
	}
	if got := parseYear("1999–2003"); got != 1999 {
		t.Fatalf("parseYear range = %d", got)
	}
	if got := parseYear("N/A"); got != 0 {
		t.Fatalf("parseYear N/A = %d", got)
	}
	if got := parseYear("2003"); got != 2003 {
		t.Fatalf("parseYear 2003 = %d", got)
	}
}
