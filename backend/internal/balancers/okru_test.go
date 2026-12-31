package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func okruCardFixture(id, title, duration string) string {
	escapedTitle := html.EscapeString(title)
	return fmt.Sprintf(
		`<div class="video-card js-movie-card null" data-id="%s" tsid="movie-card">`+
			`<div class="video-card_img-w" id="video-card_img_%sC">`+
			`<a href="/video/%s" class="video-card_lk"><img src="https://iv.okcdn.ru/p.jpg" alt="%s" class="video-card_img"></a>`+
			`<div class="video-card_duration-w"><div class="video-card_duration">%s</div></div>`+
			`</div>`+
			`<div class="video-card_n-w"><h3 class="video_search_result_name" title="%s">`+
			`<a href="/video/%s" class="video_search_result_link">%s</a></h3></div>`+
			`</div>`,
		id, id, id, escapedTitle, duration, escapedTitle, id, escapedTitle,
	)
}

func okruSearchFixture(cards ...string) string {
	// Include an HTML-escaped template copy (like OK.ru's JS payload) to make
	// sure the parser only reads rendered cards and does not double-count them.
	var rendered strings.Builder
	var escaped strings.Builder
	for _, card := range cards {
		rendered.WriteString(card)
		escaped.WriteString(html.EscapeString(card))
	}
	return `<!doctype html><html><body><script>var tpl = "` + strings.ReplaceAll(escaped.String(), `"`, `\"`) +
		`";</script><div id="hook_Block_VideoSearchResultBlock">` + rendered.String() + `</div></body></html>`
}

func okruDetailFixture(options map[string]any) string {
	encoded, err := json.Marshal(options)
	if err != nil {
		panic(err)
	}
	return `<!doctype html><html><body><div class="video_box_wrap"><div data-options="` +
		html.EscapeString(string(encoded)) + `"></div></div></body></html>`
}

func okruMetadataMap(metadata map[string]any) map[string]any {
	return map[string]any{
		"provider": "UPLOADED_ODKL",
		"flashvars": map[string]any{
			"metadata": metadata,
		},
	}
}

func TestOKRuMovieResolve(t *testing.T) {
	var mu sync.Mutex
	var detailRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/video/search":
			if r.URL.Query().Get("st.v.sq") != "Дюна" {
				t.Errorf("search query = %q", r.URL.Query().Get("st.v.sq"))
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("search User-Agent = %q", r.Header.Get("User-Agent"))
			}
			_, _ = io.WriteString(w, okruSearchFixture(
				okruCardFixture("11229552183854", "Дюна(1984)", "2:14:29"),
				okruCardFixture("22222222222222", "Дюна (2021)", "2:35:00"),
				okruCardFixture("33333333333333", "Дюна - Дорефана [HQ]", "3:20"),
				okruCardFixture("44444444444444", "Дюна (1984) трейлер", "2:00"),
				okruCardFixture("55555555555555", "Дюна (1984)", "0:30"),
				okruCardFixture("../etc", "Дюна (1984)", "2:00:00"),
			))
		case strings.HasPrefix(r.URL.Path, "/video/"):
			id := strings.TrimPrefix(r.URL.Path, "/video/")
			mu.Lock()
			detailRequests = append(detailRequests, id)
			mu.Unlock()
			if id != "11229552183854" {
				t.Errorf("unexpected detail request for %q", id)
				http.NotFound(w, r)
				return
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("detail User-Agent = %q", r.Header.Get("User-Agent"))
			}
			_, _ = io.WriteString(w, okruDetailFixture(okruMetadataMap(map[string]any{
				"provider":       "UPLOADED_ODKL",
				"hlsManifestUrl": "https://cdn.okru.example/video.m3u8?expires=1&sig=abc",
				"movie": map[string]any{
					"id": "11229552183854", "title": "Дюна(1984)", "width": 1920, "height": 1080,
					"isLive": false, "status": "OK",
				},
				"videos": []map[string]any{
					{"name": "mobile", "url": "https://cdn.okru.example/v.mp4?type=4", "disallowed": false},
					{"name": "lowest", "url": "https://cdn.okru.example/v.mp4?type=0", "disallowed": true},
					{"name": "sd", "url": "https://cdn.okru.example/v.mp4?type=2", "disallowed": false},
					{"name": "hd", "url": "https://cdn.okru.example/v.mp4?type=5", "disallowed": false},
					{"name": "full", "url": "https://cdn.okru.example/v.mp4?type=6", "disallowed": false},
				},
			})))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 1984, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 5 {
		t.Fatalf("options = %d, want 5 (hls + 4 mp4): %+v", len(options), options)
	}
	first := options[0]
	if first.SourceType != "hls" || first.Quality != "1080p" || first.ProviderName != "okru" {
		t.Fatalf("unexpected HLS option: %+v", first)
	}
	if first.PlayURL != "https://cdn.okru.example/video.m3u8?expires=1&sig=abc" {
		t.Fatalf("HLS URL = %q", first.PlayURL)
	}
	if first.Headers["Referer"] != server.URL+"/" || !strings.Contains(first.Headers["User-Agent"], "Chrome") {
		t.Fatalf("HLS headers = %+v", first.Headers)
	}
	if !strings.Contains(first.SourceID, "okru_adapter:11229552183854:hls") {
		t.Fatalf("HLS source id = %q", first.SourceID)
	}
	wantQualities := []string{"1080p", "720p", "SD", "SD"}
	for i, want := range wantQualities {
		opt := options[i+1]
		if opt.SourceType != "mp4" || opt.Quality != want {
			t.Fatalf("option[%d] = %s/%s, want mp4/%s: %+v", i+1, opt.SourceType, opt.Quality, want, opt)
		}
		if opt.Headers["Referer"] != server.URL+"/" {
			t.Fatalf("option[%d] headers = %+v", i+1, opt.Headers)
		}
	}
	for _, opt := range options {
		if strings.Contains(opt.PlayURL, "type=0") {
			t.Fatalf("disallowed video leaked into options: %+v", opt)
		}
	}
	mu.Lock()
	requested := append([]string(nil), detailRequests...)
	mu.Unlock()
	if len(requested) != 1 || requested[0] != "11229552183854" {
		t.Fatalf("detail requests = %v, want only the matching card", requested)
	}
}

func TestOKRuParsesSearchPropsWithoutRenderedCards(t *testing.T) {
	props := map[string]any{
		"searchQuery": "Дюна",
		"videos": map[string]any{
			"list": []map[string]any{
				{
					"name":          "Дюна (1984)",
					"openMovieLink": "/video/2510709590684?st._aid=VideoState_open_search",
					"movie": map[string]any{
						"id": "2510709590684", "provider": "UploadedODKL",
						"title": "Дюна (1984)", "duration": 10634683,
					},
				},
				{
					"name":          "Клип",
					"openMovieLink": "/video/777",
					"movie": map[string]any{
						"id": "777", "provider": "YoutubeUser",
						"title": "Дюна - клип", "duration": 200000,
					},
				},
				{
					"name":          "Число ID",
					"openMovieLink": "/video/888",
					"movie": map[string]any{
						"id": 888, "provider": "UploadedODKL",
						"title": "Дюна | Dune (1984)", "duration": "8206073",
					},
				},
			},
		},
	}
	encoded, err := json.Marshal(props)
	if err != nil {
		t.Fatal(err)
	}
	searchPage := `<!doctype html><html><body><video-search-result data-props="` +
		html.EscapeString(string(encoded)) + `"></video-search-result></body></html>`
	cards := parseOKRuSearchCards(searchPage)
	if len(cards) != 2 {
		t.Fatalf("props cards = %d, want 2 (YoutubeUser skipped): %+v", len(cards), cards)
	}
	if cards[0].ID != "2510709590684" || cards[0].Title != "Дюна (1984)" || cards[0].Duration != 10634 {
		t.Fatalf("props card[0] = %+v", cards[0])
	}
	if cards[1].ID != "888" || cards[1].Title != "Дюна | Dune (1984)" || cards[1].Duration != 8206 {
		t.Fatalf("props card[1] = %+v", cards[1])
	}

	var mu sync.Mutex
	var detailIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/video/search":
			_, _ = io.WriteString(w, searchPage)
		case strings.HasPrefix(r.URL.Path, "/video/"):
			id := strings.TrimPrefix(r.URL.Path, "/video/")
			mu.Lock()
			detailIDs = append(detailIDs, id)
			mu.Unlock()
			_, _ = io.WriteString(w, okruDetailFixture(okruMetadataMap(map[string]any{
				"movie":          map[string]any{"id": id, "title": "Дюна", "height": 1080, "status": "OK"},
				"hlsManifestUrl": "https://cdn.okru.example/" + id + ".m3u8",
			})))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 1984, Category: "movies",
	})
	if err != nil {
		t.Fatalf("props-only resolve: %v", err)
	}
	// resolveCandidates returns the first non-empty candidate result early
	// (cancelling the rest), so only one of the two matched cards resolves.
	if len(options) != 1 {
		t.Fatalf("props-only options = %d, want 1 (first non-empty candidate): %+v", len(options), options)
	}
	if options[0].SourceID != "okru_adapter:2510709590684:hls" && options[0].SourceID != "okru_adapter:888:hls" {
		t.Fatalf("unexpected option source: %+v", options[0])
	}
	mu.Lock()
	requested := append([]string(nil), detailIDs...)
	mu.Unlock()
	for _, id := range requested {
		if id == "777" {
			t.Fatalf("external YoutubeUser card must not be resolved: %v", requested)
		}
	}
}

func TestOKRuFallsBackToOriginalTitleAndMetadataURL(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	var metadataForm string
	var metadataHeaders http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/search":
			query := r.URL.Query().Get("st.v.sq")
			mu.Lock()
			queries = append(queries, query)
			mu.Unlock()
			if query == "Матрица" {
				_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("777", "Другое кино (1999)", "2:00:00")))
				return
			}
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("888", "Matrix (1999)", "2:16:00")))
		case "/video/888":
			options := map[string]any{
				"provider": "UPLOADED_ODKL",
				"flashvars": map[string]any{
					"metadataUrl": serverURLFromRequest(r) + "/metadata/888",
					"location":    "st.location=test",
				},
			}
			encoded, _ := json.Marshal(options)
			_, _ = io.WriteString(w, `<html><body><div data-options="`+html.EscapeString(string(encoded))+`"></div></body></html>`)
		case "/metadata/888":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			metadataForm = string(body)
			metadataHeaders = r.Header.Clone()
			mu.Unlock()
			if r.Method != http.MethodPost || r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"provider": "UPLOADED_ODKL",
				"movie": map[string]any{
					"id": "888", "title": "Matrix", "width": 1280, "height": 720,
					"isLive": false, "status": "OK",
				},
				"hlsManifestUrl": "https://cdn.okru.example/matrix.m3u8",
				"videos": []map[string]any{
					{"name": "hd", "url": "https://cdn.okru.example/matrix-720.mp4", "disallowed": false},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999, Category: "movies",
	})
	if err == nil {
		t.Fatalf("expected no match for unrelated Матрица/Matrix queries, got %+v", options)
	}
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("expected ErrNoMatch, got %v", err)
	}
	mu.Lock()
	gotQueries := strings.Join(queries, ",")
	mu.Unlock()
	if gotQueries != "Матрица,The Matrix" {
		t.Fatalf("queries = %q, want Матрица,The Matrix", gotQueries)
	}

	// Use a title that the first query resolves via metadataUrl POST fallback.
	mu.Lock()
	queries = nil
	mu.Unlock()
	server3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/search":
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("888", "Matrix (1999)", "2:16:00")))
		case "/video/888":
			options := map[string]any{
				"provider": "UPLOADED_ODKL",
				"flashvars": map[string]any{
					"metadataUrl": "/metadata/888",
					"location":    "loc-value",
				},
			}
			encoded, _ := json.Marshal(options)
			_, _ = io.WriteString(w, `<html><body><div data-options="`+html.EscapeString(string(encoded))+`"></div></body></html>`)
		case "/metadata/888":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read metadata body: %v", err)
			}
			mu.Lock()
			metadataForm = string(body)
			metadataHeaders = r.Header.Clone()
			mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"provider": "UPLOADED_ODKL",
				"movie": map[string]any{
					"id": "888", "title": "Matrix", "width": 1280, "height": 720,
					"isLive": false, "status": "OK",
				},
				"hlsManifestUrl": "https://cdn.okru.example/matrix.m3u8",
				"videos": []map[string]any{
					{"name": "hd", "url": "https://cdn.okru.example/matrix-720.mp4", "disallowed": false},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server3.Close()
	adapter3 := NewOKRu(server3.URL, "okru_adapter", server3.Client())
	resolved, err := adapter3.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Matrix", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("metadataUrl fallback resolve: %v", err)
	}
	if len(resolved) != 2 || resolved[0].SourceType != "hls" || resolved[0].Quality != "720p" || resolved[1].Quality != "720p" {
		t.Fatalf("metadataUrl fallback options = %+v", resolved)
	}
	mu.Lock()
	form := metadataForm
	headers := metadataHeaders
	mu.Unlock()
	if !strings.Contains(form, "st.location=loc-value") {
		t.Fatalf("metadata POST form = %q", form)
	}
	if headers.Get("Referer") != server3.URL+"/video/888" || headers.Get("X-Requested-With") != "XMLHttpRequest" {
		t.Fatalf("metadata headers = %+v", headers)
	}
}

func TestOKRuMetadataURLPrivateTargetRejected(t *testing.T) {
	var mu sync.Mutex
	var requested []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requested = append(requested, r.URL.Host+r.URL.Path)
		mu.Unlock()
		if r.URL.Host != "ok.ru" {
			return nil, fmt.Errorf("unexpected host %q", r.URL.Host)
		}
		var body string
		if r.URL.Path == "/video/search" {
			body = okruSearchFixture(okruCardFixture("999", "Дюна (1984)", "2:14:00"))
		} else {
			options := map[string]any{
				"flashvars": map[string]any{
					"metadataUrl": "http://127.0.0.1:9/secret",
					"location":    "x",
				},
			}
			encoded, _ := json.Marshal(options)
			body = `<html><body><div data-options="` + html.EscapeString(string(encoded)) + `"></div></body></html>`
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	adapter := NewOKRu("https://ok.ru", "okru_adapter", client)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 1984, Category: "movies",
	})
	if err == nil {
		t.Fatal("private metadataUrl must fail resolution")
	}
	mu.Lock()
	hosts := append([]string(nil), requested...)
	mu.Unlock()
	if len(hosts) != 2 || hosts[0] != "ok.ru/video/search" || hosts[1] != "ok.ru/video/999" {
		t.Fatalf("requests = %v, want ok.ru search + video page only", hosts)
	}
}

func TestOKRuRedirectToPrivateHostRejected(t *testing.T) {
	var mu sync.Mutex
	privateCalled := false
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "127.0.0.1" {
			mu.Lock()
			privateCalled = true
			mu.Unlock()
			return nil, errors.New("private host must not be contacted")
		}
		header := make(http.Header)
		header.Set("Location", "http://127.0.0.1:9/secret")
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	})}
	adapter := NewOKRu("https://ok.ru", "okru_adapter", client)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 1984})
	if err == nil {
		t.Fatal("redirect to private host must be rejected")
	}
	mu.Lock()
	called := privateCalled
	mu.Unlock()
	if called {
		t.Fatal("redirect to private host must never be followed")
	}
}

func TestOKRuNoMatchAndErrors(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"unrelated": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("1", "Совсем другое кино (1984)", "2:00:00")))
		},
		"wrong-year": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("2", "Дюна (2021)", "2:35:00")))
		},
		"band": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("3", "Дюна - Дорефана [HQ]", "3:20")))
		},
		"empty": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `<html><body>no results</body></html>`)
		},
	}
	for name, handler := range handlers {
		handler := handler
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				Title: "Дюна", Year: 1984, Category: "movies",
			})
			if !errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want ErrNoMatch", err)
			}
		})
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("HTTP 500 error = %v, want non-ErrNoMatch error", err)
	}
}

func TestOKRuSkipsLiveAndDeletedVideos(t *testing.T) {
	for name, metadata := range map[string]map[string]any{
		"live": {
			"movie":          map[string]any{"id": "1", "title": "Дюна", "isLive": true, "status": "OK"},
			"hlsManifestUrl": "https://cdn.okru.example/live.m3u8",
		},
		"deleted": {
			"movie":          map[string]any{"id": "1", "title": "Дюна", "isLive": false, "status": "DELETED"},
			"hlsManifestUrl": "https://cdn.okru.example/x.m3u8",
		},
		"external": {
			"hlsManifestUrl": "https://cdn.okru.example/x.m3u8",
			"movie":          map[string]any{"id": "1", "title": "Дюна", "status": "OK"},
		},
	} {
		metadata := metadata
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/video/search") {
					_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("1", "Дюна (1984)", "2:00:00")))
					return
				}
				if name == "external" {
					options := map[string]any{"isExternalPlayer": true}
					encoded, _ := json.Marshal(options)
					_, _ = io.WriteString(w, `<html><body><div data-options="`+html.EscapeString(string(encoded))+`"></div></body></html>`)
					return
				}
				_, _ = io.WriteString(w, okruDetailFixture(okruMetadataMap(metadata)))
			}))
			defer server.Close()
			adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				Title: "Дюна", Year: 1984, Category: "movies",
			})
			if !errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want ErrNoMatch", err)
			}
		})
	}
}

func TestOKRuSeriesResolve(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/video/search":
			_, _ = io.WriteString(w, okruSearchFixture(
				okruCardFixture("101", "Игра престолов 1 сезон 1 серия", "58:00"),
				okruCardFixture("102", "Игра престолов 1 сезон 2 серия", "57:00"),
				okruCardFixture("103", "Другой сериал 1 сезон 1 серия", "40:00"),
			))
		case r.URL.Path == "/video/101":
			_, _ = io.WriteString(w, okruDetailFixture(okruMetadataMap(map[string]any{
				"movie":          map[string]any{"id": "101", "title": "Игра престолов 1 сезон 1 серия", "height": 720, "status": "OK"},
				"hlsManifestUrl": "https://cdn.okru.example/got.m3u8",
				"videos":         []map[string]any{{"name": "hd", "url": "https://cdn.okru.example/got.mp4"}},
			})))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Игра престолов", Year: 2011, Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("series resolve: %v", err)
	}
	if len(options) == 0 || !strings.Contains(options[0].Title, "сезон 1, серия 1") {
		t.Fatalf("series options = %+v", options)
	}
}

func TestOKRuTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Дюна"})
	if err == nil {
		t.Fatal("timeout must return an error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestOKRuHandlesVKIDAutologinInterstitial(t *testing.T) {
	interstitial := `<!DOCTYPE html><html><body>` +
		`<form method="POST" action="/dk?st.cmd=anonymVKIDAutologin&amp;cmd=AnonymVKIDAutologin" id="anonymVKIDAutologin"></form>` +
		`<script nonce="x">let params = {"state":"abc123","errorCode":"11300","errorText":"invalid user"};` +
		`let form = document.getElementById("anonymVKIDAutologin"); form.submit();</script></body></html>`
	var mu sync.Mutex
	searchAttempts, detailAttempts, autologinHits := 0, 0, 0
	var autologinForms []string
	var autologinReferers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/search":
			mu.Lock()
			searchAttempts++
			attempt := searchAttempts
			mu.Unlock()
			if attempt == 1 {
				_, _ = io.WriteString(w, interstitial)
				return
			}
			_, _ = io.WriteString(w, okruSearchFixture(okruCardFixture("12345", "Дюна (1984)", "2:14:29")))
		case "/dk":
			if r.Method != http.MethodPost {
				t.Errorf("autologin method = %s", r.Method)
			}
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			autologinHits++
			autologinForms = append(autologinForms, string(body))
			autologinReferers = append(autologinReferers, r.Header.Get("Referer"))
			mu.Unlock()
			if r.URL.Query().Get("st.cmd") != "anonymVKIDAutologin" {
				t.Errorf("autologin query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `<html><body>ok</body></html>`)
		case "/video/12345":
			mu.Lock()
			detailAttempts++
			attempt := detailAttempts
			mu.Unlock()
			if attempt == 1 {
				_, _ = io.WriteString(w, interstitial)
				return
			}
			_, _ = io.WriteString(w, okruDetailFixture(okruMetadataMap(map[string]any{
				"movie":          map[string]any{"id": "12345", "title": "Дюна (1984)", "height": 1080, "status": "OK"},
				"hlsManifestUrl": "https://cdn.okru.example/video.m3u8",
			})))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 1984, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest with interstitial: %v", err)
	}
	if len(options) != 1 || options[0].SourceType != "hls" || options[0].Quality != "1080p" {
		t.Fatalf("options = %+v", options)
	}
	mu.Lock()
	hits := autologinHits
	forms := append([]string(nil), autologinForms...)
	referers := append([]string(nil), autologinReferers...)
	mu.Unlock()
	if hits != 2 {
		t.Fatalf("autologin submissions = %d, want 2 (search + detail)", hits)
	}
	for _, form := range forms {
		if !strings.Contains(form, "state=abc123") || !strings.Contains(form, "errorCode=11300") {
			t.Fatalf("autologin form = %q", form)
		}
	}
	if len(referers) != 2 || !strings.Contains(referers[0], "/video/search") || !strings.Contains(referers[1], "/video/12345") {
		t.Fatalf("autologin referers = %v", referers)
	}
}

func TestOKRuAppliesToAndHelpers(t *testing.T) {
	adapter := NewOKRu("https://ok.ru", "okru_adapter", nil)
	if adapter.ID() != "okru_adapter" {
		t.Fatalf("ID = %q", adapter.ID())
	}
	adapter.SetCategories([]string{"movies", "concerts"})
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want bool
	}{
		{"movies", streams.ResolveRequest{Category: "movies", ProfileType: "standard"}, true},
		{"concerts", streams.ResolveRequest{Category: "concerts", ProfileType: "standard"}, true},
		{"series outside manifest", streams.ResolveRequest{Category: "series"}, false},
		{"kids profile", streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{"all category", streams.ResolveRequest{ProfileType: "standard"}, true},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("%s: AppliesTo = %v, want %v", tc.name, got, tc.want)
		}
	}
	if _, err := NewOKRu("", "okru_adapter", nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("empty base_url must fail")
	}
	if _, err := adapter.Search(context.Background(), "   "); err == nil {
		t.Fatal("empty query must fail")
	}
	if got := parseOKRuDuration("2:14:29"); got != 8069 {
		t.Fatalf("duration = %d, want 8069", got)
	}
	if got := parseOKRuDuration("58:00"); got != 3480 {
		t.Fatalf("duration = %d, want 3480", got)
	}
	if got := parseOKRuDuration("bad"); got != 0 {
		t.Fatalf("invalid duration = %d, want 0", got)
	}
	years := extractOKRuYears("Дюна / Dune (1984) [4K] 2021")
	if len(years) != 2 || years[0] != 1984 || years[1] != 2021 {
		t.Fatalf("years = %v", years)
	}
	if got := okruVideoQuality("full", 0); got != "1080p" {
		t.Fatalf("quality full = %q", got)
	}
	if got := okruVideoQuality("hd", 0); got != "720p" {
		t.Fatalf("quality hd = %q", got)
	}
	if got := okruVideoQuality("sd", 0); got != "SD" {
		t.Fatalf("quality sd = %q", got)
	}
	if got := okruVideoQuality("quad", 0); got != "4K" {
		t.Fatalf("quality quad = %q", got)
	}
	if got := okruVideoQuality("unknown", 1080); got != "1080p" {
		t.Fatalf("quality unknown = %q", got)
	}
}
