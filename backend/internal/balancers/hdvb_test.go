package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// rewriteTransport forwards requests for any host to a local httptest server
// while recording the original hosts. Tests can therefore use production-like
// public URLs (so SSRF validation behaves exactly as in production) without
// making any external network call.
type rewriteTransport struct {
	target *url.URL
	base   *http.Transport
	mu     sync.Mutex
	hosts  []string
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	rt.hosts = append(rt.hosts, req.URL.Host)
	rt.mu.Unlock()
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	clone.Host = rt.target.Host
	resp, err := rt.base.RoundTrip(clone)
	if resp != nil {
		// Keep the original (public) request URL visible to the caller so SSRF
		// validation of the final URL behaves exactly as in production.
		resp.Request = req
	}
	return resp, err
}

func (rt *rewriteTransport) seenHosts() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]string(nil), rt.hosts...)
}

func newRewriteClient(t *testing.T, server *httptest.Server) (*http.Client, *rewriteTransport) {
	t.Helper()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	rt := &rewriteTransport{target: target, base: &http.Transport{}}
	return &http.Client{Transport: rt, Timeout: 5 * time.Second}, rt
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func hdvbTestRecord(titleRu, titleEn string, year, kp int, translator, quality, iframePath string) map[string]any {
	return map[string]any{
		"title_ru":     titleRu,
		"title_en":     titleEn,
		"year":         year,
		"kinopoisk_id": kp,
		"translator":   translator,
		"token":        fmt.Sprintf("tok-%d-%s", kp, quality),
		"type":         "movie",
		"iframe_url":   "https://iframe.example" + iframePath,
		"quality":      quality,
	}
}

func hdvbIframeHTML(file, key, href string) string {
	return `<html><body><script>let p2aCon = {"file":"/playlist/` + file + `.txt","key":"` + key + `","href":"` + href + `","rek":{"key":"ignored-banner-key"}}; var p2a = new Playerjs(p2aCon);</script></body></html>`
}

const hdvbTestMaster = "#EXTM3U\n" +
	"#EXT-X-STREAM-INF:BANDWIDTH=400000,RESOLUTION=640x360\n360/index.m3u8\n" +
	"#EXT-X-STREAM-INF:BANDWIDTH=1200000,RESOLUTION=1280x720\n720/index.m3u8\n"

func TestHDVBMovieResolve(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			if r.URL.Query().Get("token") != "test-token" {
				http.Error(w, "bad token", http.StatusUnauthorized)
				return
			}
			writeJSON(w, http.StatusOK, []any{
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж [Лицензия]", "HDRip", "/movie/e08/iframe"),
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж [Лицензия]", "WEBRip", "/movie/a48/iframe"),
			})
		case "/movie/e08/iframe":
			if r.Header.Get("Referer") != "https://movielab.one/" {
				t.Errorf("iframe Referer = %q", r.Header.Get("Referer"))
			}
			fmt.Fprint(w, hdvbIframeHTML("file-e08", "csrf-e08", "sevstar933krop.com"))
		case "/movie/a48/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-a48", "csrf-a48", "sevstar933krop.com"))
		case "/playlist/file-e08.txt":
			if r.Method != http.MethodPost || r.Header.Get("x-csrf-token") != "csrf-e08" ||
				r.Header.Get("Origin") != "https://iframe.example" || r.Header.Get("Referer") != "https://iframe.example/" {
				http.Error(w, "bad playlist request", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, "https://cdn.example/stream/e08/index.m3u8")
		case "/playlist/file-a48.txt":
			if r.Header.Get("x-csrf-token") != "csrf-a48" {
				http.Error(w, "bad csrf", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `"https://cdn.example/stream/a48/index.m3u8"`)
		case "/stream/e08/index.m3u8", "/stream/a48/index.m3u8":
			if r.Header.Get("Origin") != "https://iframe.example" ||
				r.Header.Get("Referer") != "https://iframe.example/" ||
				!strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("master headers missing: %+v", r.Header)
			}
			fmt.Fprint(w, hdvbTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "https://movielab.one/", "vid11", "test-token", "hdvb_adapter", client)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2: %+v", len(options), options)
	}
	first := options[0]
	if first.ProviderName != "hdvb" || first.SourceType != "hls" || first.Quality != "720p" {
		t.Fatalf("unexpected option: %+v", first)
	}
	if first.VoiceStudio == nil || *first.VoiceStudio != "Дубляж [Лицензия]" {
		t.Fatalf("voice_studio = %v", first.VoiceStudio)
	}
	if !strings.HasPrefix(first.PlayURL, "https://cdn.example/stream/") {
		t.Fatalf("play_url = %q", first.PlayURL)
	}
	if first.Headers["Origin"] != "https://iframe.example" || first.Headers["Referer"] != "https://iframe.example/" ||
		!strings.Contains(first.Headers["User-Agent"], "Chrome") {
		t.Fatalf("headers = %+v", first.Headers)
	}
	hosts := strings.Join(rt.seenHosts(), ",")
	for _, want := range []string{"apivb.com", "iframe.example", "vid11.sevstar933krop.com", "cdn.example"} {
		if !strings.Contains(hosts, want) {
			t.Fatalf("transport did not contact %s; hosts=%s", want, hosts)
		}
	}
}

func TestHDVBMovieTitleSearchUsesKinopoiskCard(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			mu.Lock()
			queries = append(queries, r.URL.RawQuery)
			mu.Unlock()
			if r.URL.Query().Get("title") != "" {
				writeJSON(w, http.StatusOK, []any{
					hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "WEBRip", "/movie/a/iframe"),
				})
				return
			}
			if r.URL.Query().Get("id_kp") == "301" {
				writeJSON(w, http.StatusOK, []any{
					hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "WEBRip", "/movie/a/iframe"),
					hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "HDRip", "/movie/b/iframe"),
				})
				return
			}
			writeJSON(w, http.StatusOK, []any{})
		case "/movie/a/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-a", "csrf-a", "sevstar933krop.com"))
		case "/movie/b/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-b", "csrf-b", "sevstar933krop.com"))
		case "/playlist/file-a.txt":
			fmt.Fprint(w, "https://cdn.example/stream/a/index.m3u8")
		case "/playlist/file-b.txt":
			fmt.Fprint(w, "https://cdn.example/stream/b/index.m3u8")
		case "/stream/a/index.m3u8", "/stream/b/index.m3u8":
			fmt.Fprint(w, hdvbTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2", len(options))
	}
	mu.Lock()
	joined := strings.Join(queries, "&")
	mu.Unlock()
	if !strings.Contains(joined, "title=") || !strings.Contains(joined, "id_kp=301") {
		t.Fatalf("expected title search followed by id_kp fetch, queries=%s", joined)
	}
}

func TestHDVBSerialEpisodeResolve(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			writeJSON(w, http.StatusOK, []any{map[string]any{
				"title_ru":     "Игра престолов",
				"title_en":     "Game of Thrones",
				"year":         2011,
				"kinopoisk_id": 464963,
				"translator":   "LostFilm",
				"token":        "serial-token",
				"type":         "serial",
				"iframe_url":   "https://iframe.example/serial/iframe",
				"quality":      "WEB-DL",
				"serial_episodes": []any{
					map[string]any{"season_number": 1, "episodes": []int{1, 2}},
					map[string]any{"season_number": 2, "episodes": []int{1}},
				},
			}})
		case "/serial/iframe":
			fmt.Fprint(w, hdvbIframeHTML("serial-root", "csrf-serial", "sevstar933krop.com"))
		case "/playlist/serial-root.txt":
			if r.Header.Get("x-csrf-token") != "csrf-serial" {
				http.Error(w, "bad csrf", http.StatusForbidden)
				return
			}
			writeJSON(w, http.StatusOK, []any{
				map[string]any{"id": "1", "title": "Сезон 1", "folder": []any{
					map[string]any{"episode": "1", "title": "1 серия", "id": "1-1", "folder": []any{
						map[string]any{"title": "Украинский", "file": "/playlist/ep-uk.txt"},
						map[string]any{"title": "LostFilm", "file": "/playlist/ep-lostfilm.txt"},
					}},
					map[string]any{"episode": "2", "title": "2 серия", "id": "1-2", "folder": []any{
						map[string]any{"title": "LostFilm", "file": "/playlist/ep2.txt"},
					}},
				}},
				map[string]any{"id": "2", "title": "Сезон 2", "folder": []any{
					map[string]any{"episode": 1, "title": "1 серия", "id": "2-1", "folder": []any{
						map[string]any{"title": "LostFilm", "file": "/playlist/s2e1.txt"},
					}},
				}},
			})
		case "/playlist/ep-lostfilm.txt":
			if r.Method != http.MethodPost || r.Header.Get("x-csrf-token") != "csrf-serial" {
				http.Error(w, "bad episode request", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, "https://cdn.example/stream/s1e1/index.m3u8")
		case "/stream/s1e1/index.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=3000000,RESOLUTION=1920x1080\nhls/1080.m3u8\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Игра престолов", Year: 2011, Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1", len(options))
	}
	opt := options[0]
	if opt.Quality != "1080p" || opt.SourceType != "hls" || !strings.Contains(opt.Title, "сезон 1, серия 1") {
		t.Fatalf("unexpected option: %+v", opt)
	}
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "LostFilm" {
		t.Fatalf("voice = %v", opt.VoiceStudio)
	}
}

func TestHDVBPreferredStudioOrdering(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			writeJSON(w, http.StatusOK, []any{
				hdvbTestRecord("Дюна", "Dune", 2021, 4360824, "Дубляж [Лицензия]", "WEBRip", "/movie/dub/iframe"),
				hdvbTestRecord("Дюна", "Dune", 2021, 4360824, "Украинский", "WEBRip", "/movie/uk/iframe"),
			})
		case "/movie/dub/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-dub", "csrf-dub", "sevstar933krop.com"))
		case "/movie/uk/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-uk", "csrf-uk", "sevstar933krop.com"))
		case "/playlist/file-dub.txt":
			fmt.Fprint(w, "https://cdn.example/stream/dub/index.m3u8")
		case "/playlist/file-uk.txt":
			fmt.Fprint(w, "https://cdn.example/stream/uk/index.m3u8")
		case "/stream/dub/index.m3u8", "/stream/uk/index.m3u8":
			fmt.Fprint(w, hdvbTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 2021, Category: "movies", PreferredStudio: "Украинский",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) == 0 || options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Украинский" {
		t.Fatalf("preferred studio not first: %+v", options)
	}
}

func TestHDVBExplicitKinopoiskIDAndPartialFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			if r.URL.Query().Get("id_kp") != "301" || r.URL.Query().Get("title") != "" {
				t.Errorf("expected id_kp-only lookup, query=%s", r.URL.RawQuery)
			}
			writeJSON(w, http.StatusOK, []any{
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "WEBRip", "/movie/ok/iframe"),
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "HDRip", "/movie/bad/iframe"),
			})
		case "/movie/ok/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-ok", "csrf-ok", "sevstar933krop.com"))
		case "/movie/bad/iframe":
			http.Error(w, "embed gone", http.StatusInternalServerError)
		case "/playlist/file-ok.txt":
			fmt.Fprint(w, "https://cdn.example/stream/ok/index.m3u8")
		case "/stream/ok/index.m3u8":
			fmt.Fprint(w, hdvbTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "kp:301", Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("partial failure must return successful options: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1", len(options))
	}
}

func TestHDVBNoMatchAndErrors(t *testing.T) {
	noMatchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []any{
			hdvbTestRecord("Совсем другой фильм", "Another Film", 1990, 1, "Дубляж", "WEBRip", "/x/iframe"),
		})
	}))
	defer noMatchServer.Close()
	client, _ := newRewriteClient(t, noMatchServer)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}

	errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer errorServer.Close()
	client2, _ := newRewriteClient(t, errorServer)
	adapter2 := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client2)
	_, err := adapter2.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица"})
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want transport failure", err)
	}

	emptyToken := NewHDVB("https://apivb.com", "", "vid11", "", "hdvb_adapter", client)
	if _, err := emptyToken.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица"}); err == nil {
		t.Fatal("expected token error")
	}
}

func TestHDVBRejectsSSRFAndMaliciousPlaylistTargets(t *testing.T) {
	// The API answers with a localhost iframe URL: validateEmbedURL must reject it.
	ssrfServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []any{map[string]any{
			"title_ru": "Матрица", "title_en": "The Matrix", "year": 1999, "kinopoisk_id": 301,
			"translator": "Дубляж", "token": "t", "type": "movie", "quality": "WEBRip",
			"iframe_url": "http://127.0.0.1:9/movie/iframe",
		}})
	}))
	defer ssrfServer.Close()
	ssrfClient, _ := newRewriteClient(t, ssrfServer)
	ssrfAdapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", ssrfClient)
	_, err := ssrfAdapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !strings.Contains(err.Error(), "локальный") && !strings.Contains(err.Error(), "приватный") {
		t.Fatalf("expected SSRF rejection, got %v", err)
	}

	// Hostile iframe payload: href points to an IP / path instead of a domain.
	badHostServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			writeJSON(w, http.StatusOK, []any{
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "WEBRip", "/movie/hostile/iframe"),
			})
		case "/movie/hostile/iframe":
			fmt.Fprint(w, hdvbIframeHTML("file-x", "csrf-x", "127.0.0.1"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer badHostServer.Close()
	badHostClient, badHostRT := newRewriteClient(t, badHostServer)
	badHostAdapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", badHostClient)
	if _, err := badHostAdapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err == nil {
		t.Fatal("expected hostile playlist host rejection")
	}
	for _, host := range badHostRT.seenHosts() {
		if strings.Contains(host, "127.0.0.1") || strings.Contains(host, "vid11.127.0.0.1") {
			t.Fatalf("adapter contacted hostile host %q", host)
		}
	}
}

func TestHDVBInlinePlaylistNestedFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/videos.json":
			writeJSON(w, http.StatusOK, []any{
				hdvbTestRecord("Матрица", "The Matrix", 1999, 301, "Дубляж", "WEBRip", "/movie/n/iframe"),
			})
		case "/movie/n/iframe":
			fmt.Fprint(w, hdvbIframeHTML("nested-1", "csrf-n", "sevstar933krop.com"))
		case "/playlist/nested-1.txt":
			fmt.Fprint(w, `{"file":"/playlist/nested-2.txt"}`)
		case "/playlist/nested-2.txt":
			fmt.Fprint(w, "https://cdn.example/stream/nested/index.m3u8")
		case "/stream/nested/index.m3u8":
			fmt.Fprint(w, hdvbTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewHDVB("https://apivb.com", "", "vid11", "test-token", "hdvb_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].PlayURL, "/stream/nested/") {
		t.Fatalf("unexpected options: %+v", options)
	}
}

func TestHDVBAppliesToAndCategories(t *testing.T) {
	adapter := NewHDVB("https://apivb.com", "", "", "token", "hdvb_adapter", nil)
	adapter.SetCategories([]string{"movies", "series"})
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want bool
	}{
		{"movies", streams.ResolveRequest{Category: "movies", ProfileType: "standard"}, true},
		{"series", streams.ResolveRequest{Category: "series", ProfileType: "standard"}, true},
		{"empty standard", streams.ResolveRequest{ProfileType: "standard"}, true},
		{"kids category", streams.ResolveRequest{Category: "kids", ProfileType: "standard"}, false},
		{"kids profile", streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{"doramas", streams.ResolveRequest{Category: "doramas"}, false},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("%s: AppliesTo = %v, want %v", tc.name, got, tc.want)
		}
	}
	if adapter.ID() != "hdvb_adapter" {
		t.Fatalf("ID = %q", adapter.ID())
	}
}
