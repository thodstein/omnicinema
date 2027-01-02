package wikimedia

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func wikimediaTestOptions(serverURL string) Options {
	return Options{
		ID:                "wikimedia",
		BaseURL:           serverURL,
		Query:             "matrix",
		ShelfTitle:        "Викисклад",
		SourceURLTemplate: "https://commons.example/wiki/{video_id}",
	}
}

const wikimediaSearchFixture = `{"batchcomplete":true,"query":{"pages":[
{"pageid":1,"ns":6,"title":"File:Harris matrix planning.webm","index":2,"videoinfo":[{"url":"https://upload.wikimedia.org/wikipedia/commons/f/fe/Harris_matrix_planning.webm","descriptionurl":"https://commons.wikimedia.org/wiki/File:Harris_matrix_planning.webm","thumburl":"https://thumb.wikimedia.org/wikipedia/commons/thumb/f/fe/Harris_matrix_planning.webm/500px-Harris_matrix_planning.webm.jpg","extmetadata":{"ObjectName":{"value":"Matrix documentary"},"ImageDescription":{"value":"Animation showing <b>matrix</b> phasing &amp; grouping."},"DateTimeOriginal":{"value":"2024-09-27 15:41:47"},"CommonsMetadataExtension":{"value":1.2}}}]},
{"pageid":2,"ns":6,"title":"File:Position-position density matrix evolution.webm","index":1,"videoinfo":[{"url":"https://upload.wikimedia.org/wikipedia/commons/1/10/Position-position_density_matrix_evolution.webm","descriptionurl":"https://commons.wikimedia.org/wiki/File:Position-position_density_matrix_evolution.webm","thumburl":"https://thumb.wikimedia.org/wikipedia/commons/thumb/1/10/Position-position_density_matrix_evolution.webm/500px-Position.jpg","extmetadata":{"ImageDescription":{"value":"Density matrix"},"DateTime":{"value":"2023-01-02 00:00:00"}}}]},
{"pageid":3,"ns":6,"title":"File:Still image.jpg","index":3,"videoinfo":[]},
{"pageid":4,"ns":6,"title":"File:Harris matrix planning.webm","index":4,"videoinfo":[{"url":"https://upload.wikimedia.org/wikipedia/commons/f/fe/Harris_matrix_planning.webm","thumburl":"https://thumb.wikimedia.org/duplicate.jpg"}]}
]}}`

func TestWikimediaProviderSearch(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			http.NotFound(w, r)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		q := r.URL.Query()
		if q.Get("action") != "query" || q.Get("format") != "json" || q.Get("formatversion") != "2" {
			t.Errorf("unexpected base params: %s", r.URL.RawQuery)
		}
		if q.Get("generator") != "search" || q.Get("gsrsearch") != "filetype:video matrix" ||
			q.Get("gsrnamespace") != "6" {
			t.Errorf("unexpected search params: %s", r.URL.RawQuery)
		}
		if q.Get("prop") != "videoinfo" || !strings.Contains(q.Get("viprop"), "extmetadata") ||
			!strings.Contains(q.Get("viprop"), "derivatives") || q.Get("viurlwidth") != "800" {
			t.Errorf("unexpected videoinfo params: %s", r.URL.RawQuery)
		}
		if r.Header.Get("User-Agent") != userAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wikimediaSearchFixture))
	}))
	defer server.Close()

	client := New(wikimediaTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "matrix", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	if len(queries) == 0 || !strings.Contains(queries[0], "gsrsearch=filetype%3Avideo+matrix") || !strings.Contains(queries[0], "gsrlimit=10") {
		t.Fatalf("queries = %v", queries)
	}

	first := cards[0]
	if first.ID != "wikimedia:File:Position-position density matrix evolution.webm" ||
		first.MediaType != "movie" || first.Category != "movies" {
		t.Fatalf("unexpected first card identity: %+v", first)
	}
	if first.Title != "Position-position density matrix evolution" || first.OriginalTitle != "" || first.Year != 2023 {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.PosterURL != "https://thumb.wikimedia.org/wikipedia/commons/thumb/1/10/Position-position_density_matrix_evolution.webm/500px-Position.jpg" ||
		first.BackdropURL != first.PosterURL || first.Overview != "Density matrix" {
		t.Fatalf("unexpected first media: %+v", first)
	}
	if first.SourceURL != "https://commons.wikimedia.org/wiki/File:Position-position_density_matrix_evolution.webm" {
		t.Fatalf("source url = %q", first.SourceURL)
	}

	second := cards[1]
	if second.ID != "wikimedia:File:Harris matrix planning.webm" {
		t.Fatalf("unexpected second id: %q", second.ID)
	}
	if second.Title != "Matrix documentary" || second.OriginalTitle != "Harris matrix planning" || second.Year != 2024 {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.Overview != "Animation showing matrix phasing & grouping." {
		t.Fatalf("overview = %q", second.Overview)
	}
	if second.PosterURL != "https://thumb.wikimedia.org/wikipedia/commons/thumb/f/fe/Harris_matrix_planning.webm/500px-Harris_matrix_planning.webm.jpg" {
		t.Fatalf("poster = %q", second.PosterURL)
	}

	limited, err := client.Search(context.Background(), "matrix", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != first.ID {
		t.Fatalf("limited = %+v, %v", limited, err)
	}
	if len(queries) != 2 || !strings.Contains(queries[1], "gsrlimit=1") {
		t.Fatalf("limited queries = %v", queries)
	}
}

func TestWikimediaProviderRetriesTransientErrors(t *testing.T) {
	var attempts atomic.Int32
	busyThenOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy."}}`))
			return
		}
		_, _ = w.Write([]byte(wikimediaSearchFixture))
	}))
	defer busyThenOK.Close()
	client := New(wikimediaTestOptions(busyThenOK.URL))
	client.http = busyThenOK.Client()
	client.retryDelay = time.Millisecond
	cards, err := client.Search(context.Background(), "matrix", 5)
	if err != nil || len(cards) != 2 {
		t.Fatalf("retry search = %+v, %v", cards, err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}

	var busyAttempts atomic.Int32
	alwaysBusy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		busyAttempts.Add(1)
		_, _ = w.Write([]byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"busy"}}`))
	}))
	defer alwaysBusy.Close()
	client = New(wikimediaTestOptions(alwaysBusy.URL))
	client.http = alwaysBusy.Client()
	client.retryDelay = time.Millisecond
	if _, err := client.Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "временно недоступен") {
		t.Fatalf("busy error = %v", err)
	}
	if busyAttempts.Load() != 2 {
		t.Fatalf("busy attempts = %d, want 2", busyAttempts.Load())
	}

	var retry503 atomic.Int32
	server503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if retry503.Add(1) == 1 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(wikimediaSearchFixture))
	}))
	defer server503.Close()
	client = New(wikimediaTestOptions(server503.URL))
	client.http = server503.Client()
	client.retryDelay = time.Millisecond
	cards, err = client.Search(context.Background(), "matrix", 5)
	if err != nil || len(cards) != 2 || retry503.Load() != 2 {
		t.Fatalf("503 retry = %+v, %v attempts=%d", cards, err, retry503.Load())
	}
}

func TestWikimediaProviderErrorsAndLimits(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"batchcomplete":true,"query":{"pages":[]}}`))
	}))
	defer empty.Close()
	client := New(wikimediaTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "nothing", 5)
	if err != nil || len(cards) != 0 || cards == nil {
		t.Fatalf("empty = %#v, %v", cards, err)
	}

	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":{"pages":`))
	}))
	defer malformed.Close()
	client = New(wikimediaTestOptions(malformed.URL))
	client.http = malformed.Client()
	if _, err := client.Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "некорректный JSON") {
		t.Fatalf("malformed error = %v", err)
	}

	var forbiddenAttempts atomic.Int32
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forbiddenAttempts.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer forbidden.Close()
	client = New(wikimediaTestOptions(forbidden.URL))
	client.http = forbidden.Client()
	client.retryDelay = time.Millisecond
	if _, err := client.Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("403 error = %v", err)
	}
	if forbiddenAttempts.Load() != 1 {
		t.Fatalf("403 must not retry, attempts = %d", forbiddenAttempts.Load())
	}

	apiError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":"badvalue","info":"bad"}}`))
	}))
	defer apiError.Close()
	client = New(wikimediaTestOptions(apiError.URL))
	client.http = apiError.Client()
	if _, err := client.Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "badvalue") {
		t.Fatalf("api error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1<<20)
		for i := 0; i <= maxBodyBytes/(1<<20); i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer oversized.Close()
	client = New(wikimediaTestOptions(oversized.URL))
	client.http = oversized.Client()
	if _, err := client.Search(context.Background(), "matrix", 5); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(wikimediaTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "matrix", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "matrix", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(wikimediaTestOptions(empty.URL)).Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := New(Options{}).Home(context.Background(), ""); err == nil {
		t.Fatal("Home without base_url must fail")
	}
}

func TestWikimediaProviderHomeCollections(t *testing.T) {
	var titles []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/w/api.php" || q.Get("generator") != "categorymembers" ||
			q.Get("gcmtype") != "file" || q.Get("gcmlimit") != "24" || q.Get("prop") != "videoinfo" {
			t.Errorf("unexpected collection request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		titles = append(titles, q.Get("gcmtitle"))
		switch q.Get("gcmtitle") {
		case "Category:Videos of NASA":
			_, _ = w.Write([]byte(`{"query":{"pages":[{"pageid":10,"ns":6,"title":"File:Apollo 11 landing.webm","videoinfo":[{"url":"https://upload.wikimedia.org/apollo.webm","descriptionurl":"https://commons.wikimedia.org/wiki/File:Apollo_11_landing.webm","thumburl":"https://thumb.wikimedia.org/apollo.jpg","extmetadata":{"ImageDescription":{"value":"Apollo 11"},"DateTimeOriginal":{"value":"1969-07-20"}}}]}]}}`))
		case "Category:Space videos":
			_, _ = w.Write([]byte(`{"query":{"pages":[{"pageid":11,"ns":6,"title":"File:Apollo 11 landing.webm","videoinfo":[{"url":"https://upload.wikimedia.org/apollo.webm","thumburl":"https://thumb.wikimedia.org/apollo.jpg"}]},{"pageid":12,"ns":6,"title":"File:Mars rover.webm","videoinfo":[{"url":"https://upload.wikimedia.org/mars.webm","descriptionurl":"","thumburl":"","extmetadata":{"ObjectName":{"value":"Mars rover"}}}]}]}}`))
		default:
			_, _ = w.Write([]byte(`{"query":{"pages":[]}}`))
		}
	}))
	defer server.Close()

	client := New(Options{
		ID:          "wikimedia",
		BaseURL:     server.URL,
		Collections: []string{"Videos of NASA", "Category:Space videos"},
	})
	client.http = server.Client()
	shelves, err := client.Home(context.Background(), "movies")
	if err != nil || len(shelves) != 1 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves[0].ID != "wikimedia" || shelves[0].Title != "Викисклад" || len(shelves[0].Items) != 2 {
		t.Fatalf("unexpected shelf: %+v", shelves[0])
	}
	if strings.Join(titles, ",") != "Category:Videos of NASA,Category:Space videos" {
		t.Fatalf("gcmtitles = %v", titles)
	}
	apollo := shelves[0].Items[0]
	if apollo.ID != "wikimedia:File:Apollo 11 landing.webm" || apollo.Year != 1969 || apollo.Overview != "Apollo 11" {
		t.Fatalf("unexpected apollo card: %+v", apollo)
	}
	mars := shelves[0].Items[1]
	if mars.ID != "wikimedia:File:Mars rover.webm" || mars.Title != "Mars rover" {
		t.Fatalf("unexpected mars card: %+v", mars)
	}
	if mars.SourceURL != server.URL+"/wiki/File:Mars_rover.webm" {
		t.Fatalf("fallback source url = %q", mars.SourceURL)
	}

	if shelves, err := client.Home(context.Background(), "kids"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}

	noCollections := New(Options{BaseURL: "http://127.0.0.1:1"})
	noCollections.http = server.Client()
	if shelves, err := noCollections.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("no collections Home = %+v, %v", shelves, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	failingClient := New(Options{BaseURL: failing.URL, Collections: []string{"Videos"}})
	failingClient.http = failing.Client()
	failingClient.retryDelay = time.Millisecond
	if _, err := failingClient.Home(context.Background(), "movies"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("failing Home error = %v", err)
	}
}

func TestWikimediaEndpointHelpers(t *testing.T) {
	apiURL, wikiBase := apiEndpoints("https://commons.wikimedia.org/")
	if apiURL != "https://commons.wikimedia.org/w/api.php" || wikiBase != "https://commons.wikimedia.org" {
		t.Fatalf("apiEndpoints = %q, %q", apiURL, wikiBase)
	}
	apiURL, wikiBase = apiEndpoints("https://commons.wikimedia.org/w/api.php")
	if apiURL != "https://commons.wikimedia.org/w/api.php" || wikiBase != "https://commons.wikimedia.org" {
		t.Fatalf("apiEndpoints(api) = %q, %q", apiURL, wikiBase)
	}
	if api, base := apiEndpoints(""); api != "" || base != "" {
		t.Fatalf("apiEndpoints(empty) = %q, %q", api, base)
	}
	client := New(Options{BaseURL: "https://commons.wikimedia.org"})
	if client.ID() != "wikimedia" || len(client.Categories()) != 1 || client.Categories()[0] != "movies" {
		t.Fatalf("provider metadata wrong: %q %v", client.ID(), client.Categories())
	}
	if client.shelfTitle != "Викисклад" {
		t.Fatalf("default shelf title = %q", client.shelfTitle)
	}
	if _, _, err := decodePages([]byte("not-json")); err == nil {
		t.Fatal("decodePages must reject malformed JSON")
	}
	if pages, retryable, err := decodePages([]byte(`{"query":{"pages":[{"title":"File:A.webm"}]}}`)); err != nil || retryable || len(pages) != 1 || pages[0].Title != "File:A.webm" {
		t.Fatalf("decodePages valid = %+v retryable=%v err=%v", pages, retryable, err)
	}
}
