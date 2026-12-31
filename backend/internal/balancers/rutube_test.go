package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	rutubeTestGoodID       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rutubeTestUnlicensedID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	rutubeTestWrongID      = "cccccccccccccccccccccccccccccccc"
	rutubeTestOtherID      = "dddddddddddddddddddddddddddddddd"
)

func rutubeTestResult(id, title string, duration int, category string, extra map[string]any) map[string]any {
	item := map[string]any{
		"id":         id,
		"title":      title,
		"duration":   duration,
		"category":   map[string]any{"name": category},
		"author":     map[string]any{"name": "Автор"},
		"is_adult":   false,
		"is_hidden":  false,
		"is_deleted": false,
		"is_locked":  false,
	}
	for key, value := range extra {
		item[key] = value
	}
	return item
}

func TestRutubeMovieResolve(t *testing.T) {
	var mu sync.Mutex
	var playRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/search/video/":
			if r.Header.Get("Referer") == "" || !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("search headers missing: %+v", r.Header)
			}
			if r.URL.Query().Get("query") != "Дюна" {
				t.Errorf("search query = %q", r.URL.Query().Get("query"))
			}
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestGoodID, "Дюна (фильм, 2021)", 9351, "Фильмы", map[string]any{"is_official": true}),
				rutubeTestResult(rutubeTestUnlicensedID, "Дюна | Dune (2021)", 9300, "Фильмы", nil),
				rutubeTestResult(rutubeTestWrongID, "Дюна: Часть вторая (2024)", 10016, "Фильмы", nil),
				rutubeTestResult(rutubeTestOtherID, "Дюна (2021)", 9000, "Фильмы", map[string]any{"is_adult": true}),
				rutubeTestResult(rutubeTestOtherID, "Дюна (2021)", 38, "Фильмы", nil),
				rutubeTestResult(rutubeTestOtherID, "Дюна (2021)", 9000, "Видеоигры", nil),
				rutubeTestResult(rutubeTestOtherID, "Дюна (2021) — трейлер", 9000, "Фильмы", nil),
				rutubeTestResult("../etc", "Дюна (2021)", 9000, "Фильмы", nil),
			}})
		case strings.HasPrefix(r.URL.Path, "/api/play/options/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/play/options/"), "/")
			mu.Lock()
			playRequests = append(playRequests, id)
			mu.Unlock()
			if r.Header.Get("Referer") != serverURLFromRequest(r)+"/video/"+id+"/" {
				t.Errorf("play options Referer = %q", r.Header.Get("Referer"))
			}
			if id == rutubeTestUnlicensedID {
				writeJSON(w, http.StatusOK, map[string]any{
					"id": id, "is_licensed": false, "is_adult": false,
					"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/bad.m3u8"},
				})
				return
			}
			if id == rutubeTestGoodID {
				writeJSON(w, http.StatusOK, map[string]any{
					"id": id, "is_licensed": true, "is_adult": false,
					"video_balancer": map[string]any{
						"default": "https://bl.rutube.example/route/good.m3u8?guids=1_1920x1080_2",
						"m3u8":    "https://bl2.rutube.example/route/good.m3u8?guids=1_1280x720_2",
					},
				})
				return
			}
			http.NotFound(w, r)
		case r.URL.Path == "/route/good.m3u8":
			if r.Header.Get("Referer") != serverURLFromRequest(r)+"/video/"+rutubeTestGoodID+"/" ||
				!strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("manifest headers missing: %+v", r.Header)
			}
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080\n1080.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewRutube(server.URL, "rutube_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", OriginalTitle: "Dune", Year: 2021, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1: %+v", len(options), options)
	}
	opt := options[0]
	if opt.ProviderName != "rutube" || opt.SourceType != "hls" || opt.Quality != "1080p" {
		t.Fatalf("unexpected option: %+v", opt)
	}
	if !strings.Contains(opt.SourceID, rutubeTestGoodID) {
		t.Fatalf("source_id = %q", opt.SourceID)
	}
	if opt.Headers["Referer"] != server.URL+"/video/"+rutubeTestGoodID+"/" ||
		!strings.Contains(opt.Headers["User-Agent"], "Chrome") {
		t.Fatalf("headers = %+v", opt.Headers)
	}
	if len(opt.FallbackURLs) != 1 || !strings.Contains(opt.FallbackURLs[0], "bl2.rutube.example") {
		t.Fatalf("fallback_urls = %+v", opt.FallbackURLs)
	}
	mu.Lock()
	seenPlay := strings.Join(playRequests, ",")
	mu.Unlock()
	if !strings.Contains(seenPlay, rutubeTestGoodID) || !strings.Contains(seenPlay, rutubeTestUnlicensedID) {
		t.Fatalf("play options requests = %s", seenPlay)
	}
	if strings.Contains(seenPlay, rutubeTestWrongID) {
		t.Fatalf("filtered candidate must not reach play options: %s", seenPlay)
	}
	for _, host := range rt.seenHosts() {
		if host == "127.0.0.1:9" || strings.Contains(host, "localhost:9") {
			t.Fatalf("unexpected private host request: %s", host)
		}
	}
}

func TestRutubeMovieFallsBackToOriginalTitle(t *testing.T) {
	var queries []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/video/":
			query := r.URL.Query().Get("query")
			mu.Lock()
			queries = append(queries, query)
			mu.Unlock()
			if query == "Дюна" {
				writeJSON(w, http.StatusOK, map[string]any{"results": []any{
					rutubeTestResult(rutubeTestWrongID, "Дюна: Часть вторая (2024)", 10016, "Фильмы", nil),
				}})
				return
			}
			if query == "Dune" {
				writeJSON(w, http.StatusOK, map[string]any{"results": []any{
					rutubeTestResult(rutubeTestGoodID, "Dune (2021)", 9000, "Фильмы", nil),
				}})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
		case "/api/play/options/" + rutubeTestGoodID + "/":
			writeJSON(w, http.StatusOK, map[string]any{
				"id": rutubeTestGoodID, "is_licensed": true,
				"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/dune.m3u8"},
			})
		case "/route/dune.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\n720.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewRutube(server.URL, "rutube_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", OriginalTitle: "Dune", Year: 2021, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "720p" || options[0].Title != "Дюна" {
		t.Fatalf("unexpected options: %+v", options)
	}
	mu.Lock()
	got := strings.Join(queries, ",")
	mu.Unlock()
	if got != "Дюна,Dune" {
		t.Fatalf("queries = %q, want Дюна,Dune", got)
	}
}

func TestRutubeSeriesResolve(t *testing.T) {
	var seenQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/video/":
			seenQuery = r.URL.Query().Get("query")
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestGoodID, "Древние 1 сезон 1 серия «Всегда и навечно» (сериал, 2013 – 2018)", 2548, "Сериалы", nil),
				rutubeTestResult(rutubeTestOtherID, "Древние 1 сезон 2 серия", 2543, "Сериалы", nil),
				rutubeTestResult(rutubeTestOtherID, "Древние 1 сезон 1 серия", 100, "Сериалы", nil),
				rutubeTestResult(rutubeTestOtherID, "Древние 1 сезон 1 серия", 2500, "Лайфстайл", nil),
			}})
		case "/api/play/options/" + rutubeTestGoodID + "/":
			writeJSON(w, http.StatusOK, map[string]any{
				"id": rutubeTestGoodID, "is_licensed": true,
				"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/ep.m3u8"},
			})
		case "/route/ep.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\n720.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewRutube(server.URL, "rutube_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Древние", Year: 2013, Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if seenQuery != "Древние 1 сезон 1 серия" {
		t.Fatalf("query = %q", seenQuery)
	}
	if len(options) != 1 || options[0].Title != "Древние — сезон 1, серия 1" || options[0].Quality != "720p" {
		t.Fatalf("unexpected options: %+v", options)
	}
}

func TestRutubeAllowsAge18StandardRejectsKidsAndNumericPlayID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/video/":
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestGoodID, "Кухня 1 сезон 1 серия (сериал, 2012)", 1500, "Сериалы", map[string]any{
					"pg_rating": map[string]any{"age": 18},
				}),
			}})
		case "/api/play/options/" + rutubeTestGoodID + "/":
			// Rutube returns the play-options id as a JSON number.
			writeJSON(w, http.StatusOK, map[string]any{
				"id": 123456, "is_licensed": true, "is_adult": false,
				"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/kitchen.m3u8"},
			})
		case "/route/kitchen.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\n720.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewRutube(server.URL, "rutube_adapter", client)
	if adapter.AppliesTo(streams.ResolveRequest{Category: "series", ProfileType: "kids"}) {
		t.Fatal("Rutube must be rejected for the kids profile")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "series", ProfileType: "standard"}) {
		t.Fatal("Rutube must be available for the standard profile")
	}
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Кухня", Year: 2012, Category: "series", Season: 1, Episode: 1,
		ProfileType: "standard",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "720p" {
		t.Fatalf("unexpected options: %+v", options)
	}
}

func TestRutubeNoMatchAndErrors(t *testing.T) {
	noMatchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search/video/" {
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestOtherID, "Совсем другой фильм (2020)", 9000, "Фильмы", nil),
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer noMatchServer.Close()
	client, _ := newRewriteClient(t, noMatchServer)
	adapter := NewRutube(noMatchServer.URL, "rutube_adapter", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021, Category: "movies"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}

	unlicensedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/video/":
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestGoodID, "Дюна (фильм, 2021)", 9000, "Фильмы", nil),
			}})
		case "/api/play/options/" + rutubeTestGoodID + "/":
			writeJSON(w, http.StatusOK, map[string]any{
				"id": rutubeTestGoodID, "is_licensed": false,
				"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/unlicensed.m3u8"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer unlicensedServer.Close()
	client2, _ := newRewriteClient(t, unlicensedServer)
	adapter2 := NewRutube(unlicensedServer.URL, "rutube_adapter", client2)
	if _, err := adapter2.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021, Category: "movies"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("unlicensed err = %v, want ErrNoMatch", err)
	}

	errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer errorServer.Close()
	client3, _ := newRewriteClient(t, errorServer)
	adapter3 := NewRutube(errorServer.URL, "rutube_adapter", client3)
	_, err := adapter3.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Category: "movies"})
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want HTTP error", err)
	}

	badJSONServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "{not-json")
	}))
	defer badJSONServer.Close()
	client4, _ := newRewriteClient(t, badJSONServer)
	adapter4 := NewRutube(badJSONServer.URL, "rutube_adapter", client4)
	if _, err := adapter4.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Category: "movies"}); err == nil {
		t.Fatal("expected JSON parse error")
	}
}

func TestRutubeRejectsSSRFStreamURLs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/video/":
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(rutubeTestGoodID, "Дюна (фильм, 2021)", 9000, "Фильмы", nil),
			}})
		case "/api/play/options/" + rutubeTestGoodID + "/":
			writeJSON(w, http.StatusOK, map[string]any{
				"id": rutubeTestGoodID, "is_licensed": true,
				"video_balancer": map[string]any{"default": "http://127.0.0.1:9/private.m3u8"},
			})
		case "/private.m3u8":
			t.Error("adapter followed a private stream URL")
			fmt.Fprint(w, "#EXTM3U\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewRutube("https://rutube.ru", "rutube_adapter", client)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021, Category: "movies"})
	if err == nil {
		t.Fatal("expected SSRF validation error")
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}
}

func TestRutubeAppliesToAndCategories(t *testing.T) {
	adapter := NewRutube("https://rutube.ru", "rutube_adapter", nil)
	// Default categories include concerts/clips (matching the manifest).
	for _, category := range []string{"movies", "series", "concerts", "clips"} {
		if !adapter.AppliesTo(streams.ResolveRequest{Category: category, ProfileType: "standard"}) {
			t.Errorf("default AppliesTo(%q) = false, want true", category)
		}
	}
	adapter.SetCategories([]string{"movies", "series", "concerts", "clips"})
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want bool
	}{
		{"movies standard", streams.ResolveRequest{Category: "movies", ProfileType: "standard"}, true},
		{"series standard", streams.ResolveRequest{Category: "series", ProfileType: "standard"}, true},
		{"concerts standard", streams.ResolveRequest{Category: "concerts", ProfileType: "standard"}, true},
		{"clips standard", streams.ResolveRequest{Category: "clips", ProfileType: "standard"}, true},
		{"empty standard", streams.ResolveRequest{ProfileType: "standard"}, true},
		{"kids profile", streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{"kids category", streams.ResolveRequest{Category: "kids", ProfileType: "standard"}, false},
		{"doramas", streams.ResolveRequest{Category: "doramas"}, false},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("%s: AppliesTo = %v, want %v", tc.name, got, tc.want)
		}
	}
	adapter.SetCategories([]string{"movies", "series"})
	if adapter.AppliesTo(streams.ResolveRequest{Category: "clips"}) {
		t.Fatal("manifest categories must still restrict Rutube")
	}
	if adapter.ID() != "rutube_adapter" {
		t.Fatalf("ID = %q", adapter.ID())
	}
	if _, err := NewRutube("", "rutube_adapter", nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("expected base_url error")
	}
}

func TestRutubeConcertAndClipCategoryResolve(t *testing.T) {
	const (
		clipID    = "e1000000000000000000000000000001"
		concertID = "e2000000000000000000000000000002"
		movieID   = "e3000000000000000000000000000003"
	)
	var mu sync.Mutex
	var playRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/search/video/":
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{
				rutubeTestResult(clipID, "Лето (2021)", 180, "Клипы", nil),
				rutubeTestResult(concertID, "Концерт (2021)", 3600, "Концерты", nil),
				rutubeTestResult(movieID, "Лето (2021)", 9000, "Фильмы", nil),
			}})
		case strings.HasPrefix(r.URL.Path, "/api/play/options/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/play/options/"), "/")
			mu.Lock()
			playRequests = append(playRequests, id)
			mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"id": id, "is_licensed": true, "is_adult": false,
				"video_balancer": map[string]any{"default": "https://bl.rutube.example/route/" + id + ".m3u8"},
			})
		case strings.HasPrefix(r.URL.Path, "/route/"):
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080\n1080.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewRutube(server.URL, "rutube_adapter", client)
	adapter.SetCategories([]string{"movies", "series", "concerts", "clips"})

	moment := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), playRequests...)
	}
	clips, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Лето", Year: 2021, Category: "clips",
	})
	if err != nil || len(clips) != 1 || !strings.Contains(clips[0].SourceID, clipID) || clips[0].Quality != "1080p" {
		t.Fatalf("clip resolve = %+v, %v", clips, err)
	}
	if afterClipSearch := moment(); len(afterClipSearch) != 1 || afterClipSearch[0] != clipID {
		t.Fatalf("clip search requested wrong play options: %v", afterClipSearch)
	}
	exactClip, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "rutube:" + clipID, Category: "clips",
	})
	if err != nil || len(exactClip) != 1 || !strings.Contains(exactClip[0].SourceID, clipID) {
		t.Fatalf("exact clip resolve = %+v, %v", exactClip, err)
	}
	concerts, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Концерт", Year: 2021, Category: "concerts",
	})
	if err != nil || len(concerts) != 1 || !strings.Contains(concerts[0].SourceID, concertID) || concerts[0].Quality != "1080p" {
		t.Fatalf("concert resolve = %+v, %v", concerts, err)
	}
	movies, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Лето", Year: 2021, Category: "movies",
	})
	if err != nil || len(movies) != 1 || !strings.Contains(movies[0].SourceID, movieID) {
		t.Fatalf("movie resolve = %+v, %v", movies, err)
	}
	requested := strings.Join(moment(), ",")
	if strings.Count(requested, clipID) != 2 || strings.Count(requested, concertID) != 1 || strings.Count(requested, movieID) != 1 {
		t.Fatalf("category filter leaked play options requests: %s", requested)
	}
}

func TestRutubeBalancerURLsCollectsMirrors(t *testing.T) {
	raw := func(v any) json.RawMessage {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return data
	}
	balancer := map[string]json.RawMessage{
		"default": raw("https://bl.rutube.ru/route/a.m3u8"),
		"m3u8":    raw("https://bl.rutube.ru/route/a.m3u8"),
		"backup":  raw([]string{"https://bl2.rutube.ru/route/a.m3u8"}),
	}
	urls := rutubeBalancerURLs(balancer, raw(map[string]any{"hls": "https://bl3.rutube.ru/route/a.m3u8"}))
	joined := strings.Join(urls, ",")
	if len(urls) != 3 || !strings.Contains(joined, "bl2.rutube.ru") || !strings.Contains(joined, "bl3.rutube.ru") {
		t.Fatalf("urls = %v", urls)
	}
}

func serverURLFromRequest(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
