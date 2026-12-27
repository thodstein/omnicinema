package balancers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const anilibriaSeriesDetail = `{
  "id":3401,
  "alias":"mahou-shoujo-madoka-magica",
  "name":{"main":"Девочка-волшебница Мадока★Магика","english":"Mahou Shoujo Madoka★Magica"},
  "is_blocked_by_geo":false,
  "episodes":[
    {"ordinal":1,"hls_480":"https://cdn.example/3401/1/480.m3u8","hls_720":"https://cdn.example/3401/1/720.m3u8","hls_1080":null},
    {"ordinal":2,"hls_480":"https://cdn.example/3401/2/480.m3u8","hls_720":"https://cdn.example/3401/2/720.m3u8?token=a&b=1","hls_1080":null}
  ]
}`

func TestAniLibriaEpisodeSelection(t *testing.T) {
	if got := NewAnilibria("https://example.test", "", nil).ID(); got != "anilibria" {
		t.Fatalf("default ID = %q, want anilibria", got)
	}
	requestedPath := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api/v1/anime/releases/3401" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(anilibriaSeriesDetail))
	}))
	defer server.Close()

	adapter := NewAnilibria(server.URL, "anilibria", server.Client())
	if adapter.ID() != "anilibria" {
		t.Fatalf("ID = %q", adapter.ID())
	}

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "anilibria:3401",
		Episode: 2,
	})
	if err != nil {
		t.Fatalf("SearchRequest episode 2: %v", err)
	}
	if requestedPath != "/api/v1/anime/releases/3401" {
		t.Fatalf("requested path = %q", requestedPath)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2 (hls_1080 null skipped): %+v", len(options), options)
	}
	byQuality := map[string]streams.StreamOption{}
	for _, opt := range options {
		byQuality[opt.Quality] = opt
		if opt.ProviderName != "anilibria" || opt.SourceType != "hls" {
			t.Fatalf("unexpected provider/type: %+v", opt)
		}
		if opt.Title != "Девочка-волшебница Мадока★Магика — серия 2" {
			t.Fatalf("title = %q", opt.Title)
		}
		if opt.VoiceStudio == nil || *opt.VoiceStudio != "AniLibria" || opt.HasRUSubs {
			t.Fatalf("voice/subtitles mismatch: %+v", opt)
		}
		if !strings.Contains(opt.PlayURL, "/3401/2/") {
			t.Fatalf("episode 2 URL expected, got %q", opt.PlayURL)
		}
	}
	hd, ok := byQuality["720p"]
	if !ok || hd.SourceID != "anilibria:3401:e2:720p" || hd.PlayURL != "https://cdn.example/3401/2/720.m3u8?token=a&b=1" {
		t.Fatalf("720p option mismatch: %+v", hd)
	}
	sd, ok := byQuality["SD"]
	if !ok || sd.SourceID != "anilibria:3401:e2:SD" || sd.PlayURL != "https://cdn.example/3401/2/480.m3u8" {
		t.Fatalf("480p option mismatch: %+v", sd)
	}

	// Without explicit episode the first episode is selected.
	first, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401"})
	if err != nil {
		t.Fatalf("SearchRequest default episode: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("first episode options = %d, want 2", len(first))
	}
	for _, opt := range first {
		if !strings.Contains(opt.Title, "— серия 1") || !strings.Contains(opt.PlayURL, "/3401/1/") {
			t.Fatalf("first episode expected, got %+v", opt)
		}
		if opt.SourceID != "anilibria:3401:e1:"+opt.Quality {
			t.Fatalf("first episode source_id = %q quality=%q", opt.SourceID, opt.Quality)
		}
	}
}

func TestAniLibriaSourceURLRefs(t *testing.T) {
	lastPath := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		switch r.URL.Path {
		case "/api/v1/anime/releases/mahou-shoujo-madoka-magica", "/api/v1/anime/releases/3401":
			_, _ = w.Write([]byte(anilibriaSeriesDetail))
		case "/api/v1/anime/releases/777":
			_, _ = w.Write([]byte(`{"id":777,"name":{"main":"Медиа-ID"},"episodes":[{"ordinal":1,"hls_720":"https://cdn.example/777/720.m3u8"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewAnilibria(server.URL, "anilibria", server.Client())

	cases := []struct {
		name     string
		req      streams.ResolveRequest
		wantPath string
		wantURL  string
	}{
		{
			name:     "alias source url",
			req:      streams.ResolveRequest{SourceURL: "https://anilibria.top/anime/releases/release/mahou-shoujo-madoka-magica"},
			wantPath: "/api/v1/anime/releases/mahou-shoujo-madoka-magica",
			wantURL:  "https://cdn.example/3401/1/480.m3u8",
		},
		{
			name:     "numeric detail source url",
			req:      streams.ResolveRequest{SourceURL: "https://anilibria.top/anime/releases/3401"},
			wantPath: "/api/v1/anime/releases/3401",
			wantURL:  "https://cdn.example/3401/1/480.m3u8",
		},
		{
			name:     "media id with suffix",
			req:      streams.ResolveRequest{MediaID: "anilibria:777:e1:720p"},
			wantPath: "/api/v1/anime/releases/777",
			wantURL:  "https://cdn.example/777/720.m3u8",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lastPath = ""
			options, err := adapter.SearchRequest(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("SearchRequest: %v", err)
			}
			if lastPath != tc.wantPath {
				t.Fatalf("path = %q, want %q", lastPath, tc.wantPath)
			}
			found := false
			for _, opt := range options {
				if opt.PlayURL == tc.wantURL {
					found = true
				}
			}
			if !found {
				t.Fatalf("options = %+v, want URL %q", options, tc.wantURL)
			}
		})
	}
}

func TestAniLibriaFilmTopLevelHLS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/anime/releases/2495" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{
			"id":2495,
			"name":{"main":"Боруто (Фильм)","english":"Boruto: Naruto the Movie"},
			"episodes":[],
			"hls_480":"",
			"hls_720":"https://cdn.example/2495/720.m3u8",
			"hls_1080":"https://cdn.example/2495/1080.m3u8"
		}`))
	}))
	defer server.Close()
	adapter := NewAnilibria(server.URL, "", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:2495"})
	if err != nil {
		t.Fatalf("SearchRequest film: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("film options = %d, want 2: %+v", len(options), options)
	}
	qualities := map[string]streams.StreamOption{}
	for _, opt := range options {
		qualities[opt.Quality] = opt
		if opt.Title != "Боруто (Фильм)" || strings.Contains(opt.Title, "серия") {
			t.Fatalf("film title = %q", opt.Title)
		}
		if opt.SourceType != "hls" || opt.ProviderName != "anilibria" {
			t.Fatalf("film option type/provider mismatch: %+v", opt)
		}
		if opt.VoiceStudio == nil || *opt.VoiceStudio != "AniLibria" || opt.HasRUSubs {
			t.Fatalf("film voice/subtitles mismatch: %+v", opt)
		}
	}
	if opt, ok := qualities["1080p"]; !ok || opt.SourceID != "anilibria:2495:e0:1080p" || opt.PlayURL != "https://cdn.example/2495/1080.m3u8" {
		t.Fatalf("film 1080p option = %+v (ok=%v)", opt, ok)
	}
	if opt, ok := qualities["720p"]; !ok || opt.SourceID != "anilibria:2495:e0:720p" || opt.PlayURL != "https://cdn.example/2495/720.m3u8" {
		t.Fatalf("film 720p option = %+v (ok=%v)", opt, ok)
	}
}

func TestAniLibriaSkipsNonHTTPAndDedup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"id":50,
			"name":{"main":"Дедуп"},
			"episodes":[{
				"ordinal":1,
				"hls_480":"rtmp://cdn.example/live",
				"hls_720":"https://cdn.example/50/same.m3u8",
				"hls_1080":"https://cdn.example/50/same.m3u8"
			}]
		}`))
	}))
	defer server.Close()
	adapter := NewAnilibria(server.URL, "anilibria", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:50"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1 after URL dedup: %+v", len(options), options)
	}
	opt := options[0]
	if opt.Quality != "720p" || opt.PlayURL != "https://cdn.example/50/same.m3u8" || opt.SourceID != "anilibria:50:e1:720p" {
		t.Fatalf("unexpected dedup option: %+v", opt)
	}
}

func TestAniLibriaErrors(t *testing.T) {
	t.Run("applicability", func(t *testing.T) {
		adapter := NewAnilibria("https://anilibria.example", "anilibria", nil)
		if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "anilibria:3401"}) ||
			!adapter.AppliesTo(streams.ResolveRequest{SourceURL: "https://anilibria.example/anime/releases/release/x"}) {
			t.Fatal("AniLibria must apply with release id/source_url")
		}
		if adapter.AppliesTo(streams.ResolveRequest{Title: "Наруто"}) || adapter.AppliesTo(streams.ResolveRequest{MediaID: "dailymotion:x"}) {
			t.Fatal("AniLibria must not apply without release id")
		}
	})
	t.Run("empty base url", func(t *testing.T) {
		adapter := NewAnilibria("  ", "", nil)
		_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401"})
		if err == nil || err.Error() != "AniLibria: base_url не задан" {
			t.Fatalf("error = %v", err)
		}
		if _, err := adapter.Search(context.Background(), "Наруто"); err == nil || err.Error() != "AniLibria: base_url не задан" {
			t.Fatalf("Search error = %v", err)
		}
	})

	t.Run("missing release id", func(t *testing.T) {
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			_, _ = w.Write([]byte(`{}`))
		}))
		defer server.Close()
		adapter := NewAnilibria(server.URL, "anilibria", server.Client())
		for _, req := range []streams.ResolveRequest{
			{Title: "Наруто"},
			{MediaID: "other:123"},
			{SourceURL: "https://anilibria.top/anime/releases/release/"},
		} {
			if opts, err := adapter.SearchRequest(context.Background(), req); err != nil || len(opts) != 0 {
				t.Fatalf("req %+v result = %+v, %v", req, opts, err)
			}
		}
		if requests != 0 {
			t.Fatalf("requests = %d, want 0", requests)
		}
	})

	t.Run("geo blocked", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":3401,"is_blocked_by_geo":true,"name":{"main":"Гео"},"episodes":[{"ordinal":1,"hls_720":"https://cdn.example/g.m3u8"}]}`))
		}))
		defer server.Close()
		adapter := NewAnilibria(server.URL, "anilibria", server.Client())
		if opts, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401"}); err != nil || len(opts) != 0 {
			t.Fatalf("geo-blocked result = %+v, %v", opts, err)
		}
	})

	t.Run("no hls streams", func(t *testing.T) {
		bodies := []string{
			`{"id":5,"name":{"main":"Без потоков"},"episodes":[{"ordinal":1,"hls_480":null,"hls_720":"","hls_1080":null}]}`,
			`{"id":6,"name":{"main":"Фильм без потоков"}}`,
		}
		for _, body := range bodies {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			adapter := NewAnilibria(server.URL, "anilibria", server.Client())
			opts, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:5"})
			server.Close()
			if err != nil || len(opts) != 0 {
				t.Fatalf("no-HLS result = %+v, %v", opts, err)
			}
		}
	})

	t.Run("episode not found", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(anilibriaSeriesDetail))
		}))
		defer server.Close()
		adapter := NewAnilibria(server.URL, "anilibria", server.Client())
		if opts, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401", Episode: 99}); err != nil || len(opts) != 0 {
			t.Fatalf("episode not found result = %+v, %v", opts, err)
		}
	})

	httpCases := []struct {
		name       string
		status     int
		wantSubstr []string
	}{
		{name: "500", status: http.StatusInternalServerError, wantSubstr: []string{"AniLibria", "500"}},
		{name: "503", status: http.StatusServiceUnavailable, wantSubstr: []string{"AniLibria", "503", "недоступен"}},
		{name: "429", status: http.StatusTooManyRequests, wantSubstr: []string{"AniLibria", "429", "лимит"}},
		{name: "404", status: http.StatusNotFound, wantSubstr: []string{"AniLibria", "404"}},
		{name: "403", status: http.StatusForbidden, wantSubstr: []string{"AniLibria", "403"}},
	}
	for _, tc := range httpCases {
		t.Run("http "+tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			adapter := NewAnilibria(server.URL, "anilibria", server.Client())
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401"})
			if err == nil {
				t.Fatal("expected error")
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}

	bodyCases := []struct {
		name       string
		body       string
		wantSubstr []string
	}{
		{name: "xml body", body: `<html><body>blocked</body></html>`, wantSubstr: []string{"AniLibria", "разбор"}},
		{name: "broken json", body: `{"id":`, wantSubstr: []string{"AniLibria", "разбор"}},
		{name: "empty body", body: "   ", wantSubstr: []string{"AniLibria", "пуст"}},
	}
	for _, tc := range bodyCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			adapter := NewAnilibria(server.URL, "anilibria", server.Client())
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "anilibria:3401"})
			if err == nil {
				t.Fatal("expected error")
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestAniLibriaContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			_, _ = w.Write([]byte(`{"id":1,"hls_720":"https://cdn.example/x.m3u8"}`))
		}
	}))
	defer server.Close()
	adapter := NewAnilibria(server.URL, "anilibria", server.Client())
	req := streams.ResolveRequest{MediaID: "anilibria:1"}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := adapter.SearchRequest(canceled, req); err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "AniLibria") {
		t.Fatalf("canceled error = %v", err)
	}

	timed, stop := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer stop()
	if _, err := adapter.SearchRequest(timed, req); err == nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "AniLibria") {
		t.Fatalf("timeout error = %v", err)
	}
}
