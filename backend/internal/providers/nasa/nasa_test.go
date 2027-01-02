package nasa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func nasaTestOptions(serverURL string) Options {
	return Options{
		ID:                "nasa",
		BaseURL:           serverURL,
		Query:             "apollo",
		ShelfTitle:        "NASA",
		SourceURLTemplate: "https://images.nasa.gov/details/{video_id}",
	}
}

const nasaSearchFixture = `{"collection":{"version":"1.1","items":[
{"href":"https://images-assets.nasa.gov/video/MSFC_10112024_Trades in Space/collection.json","data":[{"nasa_id":"MSFC_10112024_Trades in Space","title":"Trades in Space","description":"Description <b>with</b> HTML &amp; entities","date_created":"2024-10-11T00:00:00Z","media_type":"video","keywords":["Space","NASA","space"]}],"links":[{"href":"https://images-assets.nasa.gov/video/MSFC_10112024_Trades in Space/MSFC_10112024_Trades in Space~large.jpg","rel":"alternate","render":"image","width":800,"height":450}]},
{"href":"https://images-assets.nasa.gov/video/Space-247365/collection.json","data":[{"nasa_id":"Space-247365","title":"Space 24/7/365","description":"Station benefits","date_created":"2022-07-25T00:00:00Z","media_type":"video","keywords":["ISS"]}],"links":[]},
{"data":[{"nasa_id":"Space-247365","title":"Duplicate","date_created":"2022-07-25T00:00:00Z","media_type":"video"}]},
{"data":[{"nasa_id":"image-1","title":"Still","media_type":"image"}]},
{"data":[{"nasa_id":"","title":"Missing id","media_type":"video"}]},
{"data":[{"nasa_id":"no-title","title":"   ","media_type":"video"}]},
{"data":[]}
]}}`

func TestNASAProviderSearch(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		q := r.URL.Query()
		if q.Get("media_type") != "video" || q.Get("q") != "space" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		if r.Header.Get("User-Agent") != userAgent || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected headers: %+v", r.Header)
		}
		_, _ = w.Write([]byte(nasaSearchFixture))
	}))
	defer server.Close()

	client := New(nasaTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "space", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	if len(queries) == 0 || !strings.Contains(queries[0], "media_type=video") ||
		!strings.Contains(queries[0], "q=space") || !strings.Contains(queries[0], "page_size=10") {
		t.Fatalf("queries = %v", queries)
	}
	first := cards[0]
	if first.ID != "nasa:MSFC_10112024_Trades in Space" || first.MediaType != "movie" || first.Category != "movies" {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.Title != "Trades in Space" || first.Year != 2024 {
		t.Fatalf("unexpected title/year: %+v", first)
	}
	if first.Overview != "Description with HTML & entities" {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Space" || first.Genres[1] != "NASA" {
		t.Fatalf("genres = %v", first.Genres)
	}
	wantPoster := "https://images-assets.nasa.gov/video/MSFC_10112024_Trades%20in%20Space/MSFC_10112024_Trades%20in%20Space~large.jpg"
	if first.PosterURL != wantPoster {
		t.Fatalf("poster = %q", first.PosterURL)
	}
	if first.SourceURL != "https://images.nasa.gov/details/MSFC_10112024_Trades%20in%20Space" {
		t.Fatalf("source url = %q", first.SourceURL)
	}

	second := cards[1]
	if second.ID != "nasa:Space-247365" || second.PosterURL != "" || second.SourceURL != "https://images.nasa.gov/details/Space-247365" {
		t.Fatalf("unexpected second card: %+v", second)
	}

	limited, err := client.Search(context.Background(), "space", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != first.ID {
		t.Fatalf("limited = %+v, %v", limited, err)
	}
	if len(queries) != 2 || !strings.Contains(queries[1], "page_size=1") {
		t.Fatalf("limited queries = %v", queries)
	}
}

func TestNASAProviderHomeAndSourceFallback(t *testing.T) {
	var gotQ string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		gotQ = r.URL.Query().Get("q")
		if r.URL.Query().Get("page_size") != "24" {
			t.Errorf("home page_size = %q", r.URL.Query().Get("page_size"))
		}
		_, _ = w.Write([]byte(`{"collection":{"items":[{"data":[{"nasa_id":"Space-247365","title":"Space 24/7/365","description":"Station benefits","date_created":"2022-07-25T00:00:00Z","media_type":"video","keywords":["ISS"]}],"links":[{"href":"https://images-assets.nasa.gov/video/Space-247365/Space-247365~large.jpg"}]}]}}`))
	}))
	defer server.Close()

	client := New(Options{ID: "nasa_custom", BaseURL: server.URL, Query: "apollo", ShelfTitle: "Космос NASA"})
	client.http = server.Client()
	shelves, err := client.Home(context.Background(), "")
	if err != nil || len(shelves) != 1 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if gotQ != "apollo" {
		t.Fatalf("home query = %q", gotQ)
	}
	if shelves[0].ID != "nasa_custom" || shelves[0].Title != "Космос NASA" || len(shelves[0].Items) != 1 {
		t.Fatalf("unexpected shelf: %+v", shelves[0])
	}
	card := shelves[0].Items[0]
	if card.SourceURL != server.URL+"/asset/Space-247365" {
		t.Fatalf("fallback source url = %q", card.SourceURL)
	}
	if shelves, err := client.Home(context.Background(), "series"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}

	defaults := New(Options{BaseURL: server.URL})
	if defaults.query != "space" || defaults.shelfTitle != "NASA" || defaults.ID() != "nasa" {
		t.Fatalf("defaults wrong: %+v", defaults)
	}
	if len(defaults.Categories()) != 1 || defaults.Categories()[0] != "movies" {
		t.Fatalf("categories = %v", defaults.Categories())
	}
}

func TestNASAProviderErrorsAndLimits(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"collection":{"version":"1.1","items":[],"metadata":{"total_hits":0}}}`))
	}))
	defer empty.Close()
	client := New(nasaTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "nothing", 5)
	if err != nil || len(cards) != 0 || cards == nil {
		t.Fatalf("empty = %#v, %v", cards, err)
	}

	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"collection":{"items":`))
	}))
	defer malformed.Close()
	client = New(nasaTestOptions(malformed.URL))
	client.http = malformed.Client()
	if _, err := client.Search(context.Background(), "space", 5); err == nil || !strings.Contains(err.Error(), "некорректный JSON") {
		t.Fatalf("malformed error = %v", err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client = New(nasaTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "space", 5); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := client.Home(context.Background(), "movies"); err == nil {
		t.Fatal("Home 500 must fail")
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer notFound.Close()
	client = New(nasaTestOptions(notFound.URL))
	client.http = notFound.Client()
	if _, err := client.Search(context.Background(), "space", 5); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404 error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1<<20)
		for i := 0; i <= maxBodyBytes/(1<<20); i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer oversized.Close()
	client = New(nasaTestOptions(oversized.URL))
	client.http = oversized.Client()
	if _, err := client.Search(context.Background(), "space", 5); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(nasaTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "space", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "space", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(nasaTestOptions(empty.URL)).Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := New(Options{}).Home(context.Background(), ""); err == nil {
		t.Fatal("Home without base_url must fail")
	}
	if got := encodeAssetURL("javascript:alert(1)"); got != "" {
		t.Fatalf("encodeAssetURL javascript = %q", got)
	}
	if got := cleanKeywords([]string{" ", "A", "a", "B"}); len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("cleanKeywords = %v", got)
	}
}
