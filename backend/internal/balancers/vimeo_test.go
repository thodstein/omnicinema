package balancers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const vimeoTestBase = "https://player.vimeo.com"

func vimeoConfigFixture() map[string]any {
	return map[string]any{
		"video": map[string]any{
			"id":       76979871,
			"title":    "The New Vimeo Player (You Know, For Videos)",
			"width":    1280,
			"height":   720,
			"duration": 62,
		},
		"request": map[string]any{
			"files": map[string]any{
				"hls": map[string]any{
					"default_cdn": "akfire_interconnect_quic",
					"cdns": map[string]any{
						"akfire_interconnect_quic": map[string]any{
							"url":          "https://vod-adaptive-ak.vimeocdn.com/video/master.m3u8?token=ak",
							"avc_url":      "https://vod-adaptive-ak.vimeocdn.com/video/master-avc.m3u8?token=ak",
							"fallback_url": "https://vod-adaptive-ak.vimeocdn.com/video/master-fallback.m3u8?token=ak",
						},
						"fastly_skyfire": map[string]any{
							"url": "https://skyfire.vimeocdn.com/video/master.m3u8?token=fastly",
						},
					},
					"streams": []map[string]any{
						{"profile": "116", "quality": "240p"},
						{"profile": "113", "quality": "720p"},
					},
				},
				"progressive": []map[string]any{
					{
						"url":     "https://vod-progressive.vimeocdn.com/video/1080.mp4?token=p1080",
						"quality": "1080p",
						"width":   1920,
						"height":  1080,
					},
					{
						"url":     "https://vod-progressive.vimeocdn.com/video/360.mp4?token=p360",
						"quality": "360p",
						"width":   640,
						"height":  360,
					},
					{
						"url":     "http://127.0.0.1:9/evil.mp4",
						"quality": "2160p",
					},
				},
			},
		},
	}
}

func TestVimeoResolveSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/76979871/config" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Referer") != vimeoReferer {
			t.Errorf("Referer = %q, want %q", r.Header.Get("Referer"), vimeoReferer)
		}
		if r.Header.Get("Origin") != vimeoOrigin {
			t.Errorf("Origin = %q, want %q", r.Header.Get("Origin"), vimeoOrigin)
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
			t.Errorf("User-Agent = %q, want browser UA", r.Header.Get("User-Agent"))
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/json") {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		writeJSON(w, http.StatusOK, vimeoConfigFixture())
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewVimeo(vimeoTestBase, "vimeo", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "vimeo:76979871",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3 (progressive 1080p, HLS 720p, progressive 360p): %+v", len(options), options)
	}
	// Sorted by quality: progressive 1080p first.
	prog1080 := options[0]
	if prog1080.Quality != "1080p" || prog1080.SourceType != "mp4" ||
		prog1080.PlayURL != "https://vod-progressive.vimeocdn.com/video/1080.mp4?token=p1080" {
		t.Fatalf("first option = %+v", prog1080)
	}
	if prog1080.ProviderName != "vimeo" || prog1080.Title != "The New Vimeo Player (You Know, For Videos)" {
		t.Fatalf("first option fields = %+v", prog1080)
	}
	hls := options[1]
	if hls.Quality != "720p" || hls.SourceType != "hls" ||
		hls.PlayURL != "https://vod-adaptive-ak.vimeocdn.com/video/master.m3u8?token=ak" {
		t.Fatalf("HLS option = %+v", hls)
	}
	wantFallbacks := []string{
		"https://vod-adaptive-ak.vimeocdn.com/video/master-avc.m3u8?token=ak",
		"https://vod-adaptive-ak.vimeocdn.com/video/master-fallback.m3u8?token=ak",
		"https://skyfire.vimeocdn.com/video/master.m3u8?token=fastly",
	}
	if len(hls.FallbackURLs) != len(wantFallbacks) {
		t.Fatalf("HLS fallbacks = %v, want %v", hls.FallbackURLs, wantFallbacks)
	}
	for i, want := range wantFallbacks {
		if hls.FallbackURLs[i] != want {
			t.Fatalf("HLS fallback[%d] = %q, want %q", i, hls.FallbackURLs[i], want)
		}
	}
	if !strings.Contains(hls.SourceID, "vimeo:76979871:hls:akfire_interconnect_quic") {
		t.Fatalf("HLS source_id = %q", hls.SourceID)
	}
	sdProg := options[2]
	if sdProg.Quality != "SD" || sdProg.SourceType != "mp4" {
		t.Fatalf("progressive 360p option = %+v", sdProg)
	}
	for _, opt := range options {
		if opt.Headers["Referer"] != vimeoReferer || opt.Headers["Origin"] != vimeoOrigin {
			t.Fatalf("option headers = %+v, want Referer+Origin for CDN", opt.Headers)
		}
		if strings.Contains(opt.PlayURL, "127.0.0.1") {
			t.Fatalf("private URL leaked into options: %+v", opt)
		}
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") || strings.Contains(host, "vimeocdn.com") {
			t.Fatalf("adapter contacted unexpected host %q", host)
		}
	}
}

func TestVimeoSourceURLAndHash(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/123456/config":
			if r.URL.Query().Get("h") != "abcdef1234" {
				t.Errorf("h = %q, want abcdef1234", r.URL.Query().Get("h"))
			}
			writeJSON(w, http.StatusOK, vimeoConfigFixture())
		case "/video/765432/config":
			if r.URL.Query().Get("h") != "deadbeef" {
				t.Errorf("h = %q, want deadbeef", r.URL.Query().Get("h"))
			}
			writeJSON(w, http.StatusOK, vimeoConfigFixture())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewVimeo(vimeoTestBase, "vimeo", client)

	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://vimeo.com/123456/abcdef1234",
	}); err != nil {
		t.Fatalf("vimeo.com source URL resolve: %v", err)
	}
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://player.vimeo.com/video/765432?h=deadbeef",
	}); err != nil {
		t.Fatalf("player.vimeo.com source URL resolve: %v", err)
	}
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "vimeo:765432:deadbeef",
	}); err != nil {
		t.Fatalf("media id with hash resolve: %v", err)
	}

	if id, hash := parseVimeoMediaID("vimeo:76979871"); id != "76979871" || hash != "" {
		t.Fatalf("parseVimeoMediaID = %q %q", id, hash)
	}
	if id, hash := parseVimeoMediaID("vimeo:abc"); id != "" || hash != "" {
		t.Fatalf("invalid media id parsed: %q %q", id, hash)
	}
	if id, hash := parseVimeoSourceURL("https://vimeo.com/76979871"); id != "76979871" || hash != "" {
		t.Fatalf("parseVimeoSourceURL = %q %q", id, hash)
	}
	if id, hash := parseVimeoSourceURL("https://example.com/76979871"); id != "" || hash != "" {
		t.Fatalf("foreign URL parsed: %q %q", id, hash)
	}
	if id, hash := parseVimeoSourceURL("https://vimeo.com/channels/staffpicks"); id != "" || hash != "" {
		t.Fatalf("channel URL parsed: %q %q", id, hash)
	}
}

func TestVimeoNoMatchAndErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    any
		rawBody string
		noMatch bool
	}{
		{
			name:   "empty-files",
			status: http.StatusOK,
			body: map[string]any{
				"video": map[string]any{"id": 1, "title": "Empty"},
				"request": map[string]any{
					"files": map[string]any{
						"hls":         map[string]any{"cdns": map[string]any{}},
						"progressive": []any{},
					},
				},
			},
			noMatch: true,
		},
		{
			name:   "only-private-urls",
			status: http.StatusOK,
			body: map[string]any{
				"video": map[string]any{"id": 1, "title": "Private"},
				"request": map[string]any{
					"files": map[string]any{
						"hls": map[string]any{
							"default_cdn": "bad",
							"cdns": map[string]any{
								"bad": map[string]any{"url": "http://127.0.0.1:9/x.m3u8"},
							},
						},
						"progressive": []map[string]any{
							{"url": "http://192.168.1.5/x.mp4", "quality": "720p"},
						},
					},
				},
			},
			noMatch: true,
		},
		{
			name:    "malformed-json",
			status:  http.StatusOK,
			rawBody: `{not-json`,
		},
		{
			name:   "forbidden",
			status: http.StatusForbidden,
			body:   map[string]any{"error": "forbidden"},
		},
		{
			name:   "not-found",
			status: http.StatusNotFound,
			body:   map[string]any{},
		},
		{
			name:   "http-500",
			status: http.StatusInternalServerError,
			body:   map[string]any{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.rawBody != "" {
					if tc.status != 0 {
						w.WriteHeader(tc.status)
					}
					_, _ = io.WriteString(w, tc.rawBody)
					return
				}
				if tc.status != 0 && tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, `{}`)
					return
				}
				writeJSON(w, http.StatusOK, tc.body)
			}))
			defer server.Close()
			client, _ := newRewriteClient(t, server)
			adapter := NewVimeo(vimeoTestBase, "vimeo", client)
			options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				MediaID: "vimeo:76979871",
			})
			if tc.noMatch {
				if !errors.Is(err, streams.ErrNoMatch) {
					t.Fatalf("error = %v (options=%+v), want ErrNoMatch", err, options)
				}
				return
			}
			if err == nil || errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want non-ErrNoMatch upstream error", err)
			}
		})
	}

	// Request without a Vimeo id/URL: ErrNoMatch, no request issued.
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.NotFound(w, r)
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewVimeo(vimeoTestBase, "vimeo", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Some Clip"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("no-id error = %v, want ErrNoMatch", err)
	}
	if called {
		t.Fatal("config endpoint must not be requested for a request without a Vimeo id")
	}
	noBase := NewVimeo("", "vimeo", nil)
	if _, err := noBase.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "vimeo:76979871"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty base error = %v, want configuration error", err)
	}
}

func TestVimeoRejectsPrivateRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:9/secret", http.StatusFound)
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewVimeo(vimeoTestBase, "vimeo", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "vimeo:76979871"}); err == nil {
		t.Fatal("redirect to private host must fail resolution")
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("redirect target was contacted: %q", host)
		}
	}
}

func TestVimeoTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewVimeo(vimeoTestBase, "vimeo", client)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "vimeo:76979871"}); err == nil {
		t.Fatal("timeout must return an error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestVimeoAppliesToAndCategories(t *testing.T) {
	adapter := NewVimeo(vimeoTestBase, "", nil)
	if adapter.ID() != "vimeo" {
		t.Fatalf("default ID = %q", adapter.ID())
	}
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "vimeo:76979871"}) {
		t.Fatal("vimeo media id must be applicable")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{SourceURL: "https://vimeo.com/76979871"}) {
		t.Fatal("vimeo source URL must be applicable")
	}
	for _, req := range []streams.ResolveRequest{
		{},
		{Title: "Some Clip"},
		{MediaID: "tmdb:123"},
		{MediaID: "vimeo:abc"},
		{MediaID: "vimeo:76979871", ProfileType: "kids"},
		{SourceURL: "https://example.com/76979871"},
	} {
		if adapter.AppliesTo(req) {
			t.Errorf("AppliesTo(%+v) = true, want false", req)
		}
	}
	adapter.SetCategories([]string{"clips", "concerts"})
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "vimeo:76979871", Category: "clips"}) {
		t.Fatal("AppliesTo(clips) = false, want true")
	}
	if adapter.AppliesTo(streams.ResolveRequest{MediaID: "vimeo:76979871", Category: "movies"}) {
		t.Fatal("AppliesTo(movies) = true, want false")
	}
}

func TestVimeoLive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_VIMEO") == "" {
		t.Skip("OMNICINEMA_LIVE_VIMEO not set")
	}
	adapter := NewVimeo("https://player.vimeo.com", "vimeo", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "vimeo:76979871"})
	if err != nil {
		t.Fatalf("live Vimeo: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live Vimeo returned no options")
	}
	t.Logf("live Vimeo options=%d first=%s quality=%s", len(options), options[0].PlayURL, options[0].Quality)
}
