package balancers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/scoring"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const ytsBalancerFixture = `{
  "status": "ok",
  "data": {
    "movie_count": 2,
    "movies": [
      {
        "id": 59406,
        "imdb_code": "tt30849138",
        "title": "Matrix: Generation",
        "year": 2024,
        "rating": 6.3,
        "mpa_rating": "M",
        "genres": ["Action"],
        "small_cover_image": "https://img.example/small-59406.jpg",
        "medium_cover_image": "https://img.example/medium-59406.jpg",
        "large_cover_image": "https://img.example/large-59406.jpg",
        "torrents": [
          {"hash": "937C000000000000000000000000000000000001", "quality": "720p", "type": "web", "seeds": 5, "peers": 6, "size_bytes": 511568773},
          {"hash": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "quality": "1080p", "type": "bluray", "seeds": 2, "peers": 3, "size_bytes": 1500000000}
        ]
      },
      {
        "id": 59407,
        "imdb_code": "tt0000059407",
        "title": "Another Film",
        "year": 2020,
        "rating": 7.0,
        "mpa_rating": "PG",
        "genres": ["Animation"],
        "small_cover_image": "https://img.example/small-59407.jpg",
        "medium_cover_image": "https://img.example/medium-59407.jpg",
        "large_cover_image": "https://img.example/large-59407.jpg",
        "torrents": [
          {"hash": "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB", "quality": "2160p", "type": "bluray", "seeds": 120, "peers": 50, "size_bytes": 8000000000},
          {"hash": "   ", "quality": "720p", "type": "web", "seeds": 10, "peers": 2, "size_bytes": 100}
        ]
      }
    ]
  }
}`

type ytsBalancerCapture struct {
	mu     sync.Mutex
	calls  int
	paths  []string
	params []url.Values
}

func (c *ytsBalancerCapture) record(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.paths = append(c.paths, r.URL.Path)
	c.params = append(c.params, r.URL.Query())
}

func (c *ytsBalancerCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *ytsBalancerCapture) pathAt(index int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= len(c.paths) {
		return ""
	}
	return c.paths[index]
}

func (c *ytsBalancerCapture) paramsAt(index int) url.Values {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= len(c.params) {
		return nil
	}
	return c.params[index]
}

func newYTSBalancerServer(t *testing.T, body string) (*httptest.Server, *ytsBalancerCapture) {
	t.Helper()
	capture := &ytsBalancerCapture{}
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

func TestYTSBalancerSearchRequestMapping(t *testing.T) {
	server, capture := newYTSBalancerServer(t, ytsBalancerFixture)
	client := NewYTS(server.URL+"/api/v2/", "", server.Client())
	if client.ID() != "yts" {
		t.Fatalf("ID() = %q, want yts", client.ID())
	}

	started := time.Now()
	options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{
		Title:         "Матрица",
		OriginalTitle: "Matrix: Generation & More",
		MediaID:       "yts:59406",
	})
	elapsed := int(time.Since(started).Milliseconds())
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if capture.count() != 1 {
		t.Fatalf("HTTP calls = %d, want 1", capture.count())
	}
	if path := capture.pathAt(0); path != "/api/v2/list_movies.json" {
		t.Fatalf("path = %q, want /api/v2/list_movies.json", path)
	}
	params := capture.paramsAt(0)
	if params.Get("query_term") != "Matrix: Generation & More" {
		t.Fatalf("query_term = %q, want original title", params.Get("query_term"))
	}
	if params.Get("limit") != "10" || params.Get("page") != "1" {
		t.Fatalf("limit/page = %q/%q, want 10/1", params.Get("limit"), params.Get("page"))
	}

	if len(options) != 3 {
		t.Fatalf("options = %d, want 3: %+v", len(options), options)
	}

	first := options[0]
	firstHash := "937c000000000000000000000000000000000001"
	firstMagnet := "magnet:?xt=urn:btih:" + firstHash
	if first.SourceID != "yts:59406:"+firstHash {
		t.Fatalf("first SourceID = %q", first.SourceID)
	}
	if first.ProviderName != "yts" || first.SourceType != "torrent" {
		t.Fatalf("first provider/type = %+v", first)
	}
	if first.Title != "Matrix: Generation [720p]" || first.Quality != "720p" {
		t.Fatalf("first title/quality = %+v", first)
	}
	if first.SizeBytes != 511568773 {
		t.Fatalf("first SizeBytes = %d", first.SizeBytes)
	}
	if first.Seeders == nil || *first.Seeders != 5 || first.LowSeeders {
		t.Fatalf("first Seeders/LowSeeders = %v/%v", first.Seeders, first.LowSeeders)
	}
	if first.MagnetURI == nil || *first.MagnetURI != firstMagnet || first.PlayURL != firstMagnet {
		t.Fatalf("first magnet = %v play = %q, want %q", first.MagnetURI, first.PlayURL, firstMagnet)
	}
	if first.HasRUSubs {
		t.Fatalf("first HasRUSubs must be false")
	}

	second := options[1]
	secondHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if second.SourceID != "yts:59406:"+secondHash {
		t.Fatalf("second SourceID = %q", second.SourceID)
	}
	if second.Title != "Matrix: Generation [1080p]" || second.Quality != "1080p" {
		t.Fatalf("second title/quality = %+v", second)
	}
	if second.Seeders == nil || *second.Seeders != 2 || !second.LowSeeders {
		t.Fatalf("second Seeders/LowSeeders = %v/%v, want low seed", second.Seeders, second.LowSeeders)
	}
	if second.SizeBytes != 1500000000 {
		t.Fatalf("second SizeBytes = %d", second.SizeBytes)
	}
	if second.MagnetURI == nil || *second.MagnetURI != "magnet:?xt=urn:btih:"+secondHash {
		t.Fatalf("second magnet = %v", second.MagnetURI)
	}

	third := options[2]
	thirdHash := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if third.SourceID != "yts:59407:"+thirdHash {
		t.Fatalf("third SourceID = %q", third.SourceID)
	}
	if third.Title != "Another Film [2160p]" || third.Quality != "4K" {
		t.Fatalf("third title/quality = %+v", third)
	}
	if third.Seeders == nil || *third.Seeders != 120 || third.LowSeeders {
		t.Fatalf("third Seeders/LowSeeders = %v/%v", third.Seeders, third.LowSeeders)
	}
	if third.SizeBytes != 8000000000 {
		t.Fatalf("third SizeBytes = %d", third.SizeBytes)
	}
	if third.MagnetURI == nil || *third.MagnetURI != "magnet:?xt=urn:btih:"+thirdHash {
		t.Fatalf("third magnet = %v", third.MagnetURI)
	}

	for i, opt := range options {
		if opt.MagnetURI == nil || strings.TrimSpace(*opt.MagnetURI) == "" {
			t.Fatalf("option %d has empty magnet", i)
		}
		if opt.Seeders == nil {
			t.Fatalf("option %d has nil Seeders", i)
		}
		if opt.SourceID == "" || !strings.HasPrefix(opt.SourceID, "yts:") {
			t.Fatalf("option %d SourceID = %q", i, opt.SourceID)
		}
		base := scoring.Score(*opt.Seeders, opt.Quality, false, 0)
		lower := scoring.Score(*opt.Seeders, opt.Quality, false, elapsed)
		if opt.HealthScore > base+1e-9 || opt.HealthScore < lower-1e-9 {
			t.Fatalf("option %d HealthScore = %v, want within [%v, %v]", i, opt.HealthScore, lower, base)
		}
	}
}

func TestYTSBalancerYearIMDBAndApplicability(t *testing.T) {
	server, capture := newYTSBalancerServer(t, ytsBalancerFixture)
	client := NewYTS(server.URL+"/api/v2", "yts", server.Client())

	if !client.AppliesTo(streams.ResolveRequest{Title: "Matrix", Category: "movies"}) {
		t.Fatal("YTS must apply to movie requests")
	}
	for _, req := range []streams.ResolveRequest{
		{Title: "Show", Category: "series"},
		{Title: "Drama", Category: "doramas"},
		{Title: "Clip", Category: "clips"},
		{Title: "Concert", Category: "concerts"},
		{Title: "Series", Season: 1, Episode: 2},
		{Title: "Anime", MediaID: "anilibria:3401"},
		{Title: "Clip", MediaID: "dailymotion:x71oeo5"},
	} {
		if client.AppliesTo(req) {
			t.Errorf("YTS must not apply to %+v", req)
		}
	}

	// Year filter keeps only movies of the requested year.
	options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix", Year: 2024})
	if err != nil || len(options) != 2 {
		t.Fatalf("year 2024 options = %+v, %v (want 2)", options, err)
	}
	for _, opt := range options {
		if !strings.Contains(opt.SourceID, "yts:59406:") {
			t.Fatalf("wrong movie leaked for year filter: %+v", opt)
		}
	}
	// Non-matching year returns empty success, not an error.
	if options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix", Year: 1999}); err != nil || len(options) != 0 {
		t.Fatalf("year 1999 options = %+v, %v (want empty)", options, err)
	}
	// IMDB filter takes precedence over same-named movies.
	options, err = client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix", IMDBID: "tt0000059407"})
	if err != nil || len(options) != 1 || !strings.Contains(options[0].SourceID, "yts:59407:") {
		t.Fatalf("imdb filter options = %+v, %v", options, err)
	}
	if options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix", IMDBID: "tt9999999"}); err != nil || len(options) != 0 {
		t.Fatalf("unknown imdb options = %+v, %v (want empty)", options, err)
	}
	// Year + IMDB together must both match.
	if options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix", Year: 2020, IMDBID: "tt30849138"}); err != nil || len(options) != 0 {
		t.Fatalf("conflicting year/imdb options = %+v, %v (want empty)", options, err)
	}
	if capture.count() != 5 {
		t.Fatalf("capture calls = %d, want 5", capture.count())
	}
}

func TestYTSBalancerSearchDelegatesAndCustomID(t *testing.T) {
	server, capture := newYTSBalancerServer(t, ytsBalancerFixture)
	client := NewYTS(server.URL+"/api/v2", "yts_custom", server.Client())
	if client.ID() != "yts_custom" {
		t.Fatalf("ID() = %q", client.ID())
	}
	options, err := client.Search(context.Background(), "Matrix: Generation")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3", len(options))
	}
	for _, opt := range options {
		if opt.ProviderName != "yts_custom" {
			t.Fatalf("ProviderName = %q, want yts_custom", opt.ProviderName)
		}
	}
	params := capture.paramsAt(0)
	if params.Get("query_term") != "Matrix: Generation" || params.Get("limit") != "10" || params.Get("page") != "1" {
		t.Fatalf("Search params = %v", params)
	}
}

func TestYTSBalancerValidationAndEmpty(t *testing.T) {
	noBase := NewYTS("", "", nil)
	if noBase.ID() != "yts" {
		t.Fatalf("default ID = %q, want yts", noBase.ID())
	}
	if _, err := noBase.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix"}); err == nil || err.Error() != "YTS: base_url не задан" {
		t.Fatalf("empty base_url err = %v", err)
	}
	if _, err := noBase.Search(context.Background(), "Matrix"); err == nil || err.Error() != "YTS: base_url не задан" {
		t.Fatalf("Search empty base_url err = %v", err)
	}

	server, capture := newYTSBalancerServer(t, ytsBalancerFixture)
	client := NewYTS(server.URL+"/api/v2", "yts", server.Client())
	for _, req := range []streams.ResolveRequest{
		{},
		{Title: "   ", OriginalTitle: "  "},
		{MediaID: "yts:59406"},
	} {
		if _, err := client.SearchRequest(context.Background(), req); err == nil || err.Error() != "YTS: пустой запрос" {
			t.Fatalf("req %+v err = %v", req, err)
		}
	}
	if capture.count() != 0 {
		t.Fatalf("empty requests must not perform HTTP calls, got %d", capture.count())
	}

	emptyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","data":{"movie_count":0,"movies":[]}}`))
	}))
	defer emptyServer.Close()
	emptyClient := NewYTS(emptyServer.URL+"/api/v2", "yts", emptyServer.Client())
	if opts, err := emptyClient.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Nothing"}); err != nil || len(opts) != 0 {
		t.Fatalf("empty movies result = %+v, %v", opts, err)
	}

	blankHashServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","data":{"movies":[{"id":1,"title":"Film","torrents":[{"hash":"  ","quality":"720p","seeds":10},{"quality":"1080p","seeds":20}]}]}}`))
	}))
	defer blankHashServer.Close()
	blankClient := NewYTS(blankHashServer.URL+"/api/v2", "yts", blankHashServer.Client())
	if opts, err := blankClient.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Film"}); err != nil || len(opts) != 0 {
		t.Fatalf("blank hashes result = %+v, %v", opts, err)
	}
}

func TestYTSBalancerHTTPJSONAndStatusErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantSubstr []string
	}{
		{
			name:       "rate limited",
			status:     http.StatusTooManyRequests,
			body:       `slow down`,
			wantSubstr: []string{"YTS", "429", "лимит"},
		},
		{
			name:       "server error",
			status:     http.StatusInternalServerError,
			body:       `boom`,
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := NewYTS(server.URL+"/api/v2", "yts", server.Client())
			options, err := client.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Matrix"})
			if err == nil {
				t.Fatalf("expected error, got options=%+v", options)
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestYTSBalancerTimeoutAndCancel(t *testing.T) {
	t.Run("context timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()
		client := NewYTS(server.URL+"/api/v2", "yts", server.Client())
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err := client.SearchRequest(ctx, streams.ResolveRequest{Title: "Matrix"})
		if err == nil || !strings.Contains(err.Error(), "YTS") {
			t.Fatalf("timeout error = %v", err)
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		server, _ := newYTSBalancerServer(t, ytsBalancerFixture)
		client := NewYTS(server.URL+"/api/v2", "yts", server.Client())
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := client.SearchRequest(ctx, streams.ResolveRequest{Title: "Matrix"})
		if err == nil || !strings.Contains(err.Error(), "YTS") {
			t.Fatalf("canceled error = %v", err)
		}
	})
}
