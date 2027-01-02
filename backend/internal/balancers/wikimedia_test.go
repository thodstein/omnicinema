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

const wikimediaTestBase = "https://commons.wikimedia.org"

func wikimediaVideoInfoFixture(title string) map[string]any {
	return map[string]any{
		"batchcomplete": "",
		"query": map[string]any{
			"pages": map[string]any{
				"81916645": map[string]any{
					"pageid": 81916645,
					"ns":     6,
					"title":  title,
					"videoinfo": []map[string]any{{
						"size":     2928602,
						"width":    1920,
						"height":   1080,
						"duration": 15.472,
						"url":      "https://upload.wikimedia.org/wikipedia/commons/5/5d/Ocean_in_Sommaroy.webm",
						"mime":     "video/webm",
						"derivatives": []map[string]any{
							{
								"src":          "https://upload.wikimedia.org/wikipedia/commons/transcoded/5/5d/Ocean_in_Sommaroy.webm/Ocean_in_Sommaroy.webm.240p.vp9.webm",
								"type":         `video/webm; codecs="vp9, opus"`,
								"transcodekey": "240p.vp9.webm",
								"width":        426,
								"height":       240,
								"bandwidth":    154024,
							},
							{
								"src":          "https://upload.wikimedia.org/wikipedia/commons/transcoded/5/5d/Ocean_in_Sommaroy.webm/Ocean_in_Sommaroy.webm.480p.vp9.webm",
								"type":         `video/webm; codecs="vp9, opus"`,
								"transcodekey": "480p.vp9.webm",
								"width":        854,
								"height":       480,
								"bandwidth":    368488,
							},
							{
								"src":          "https://upload.wikimedia.org/wikipedia/commons/transcoded/5/5d/Ocean_in_Sommaroy.webm/Ocean_in_Sommaroy.webm.1080p.vp9.webm",
								"type":         `video/webm; codecs="vp9, opus"`,
								"transcodekey": "1080p.vp9.webm",
								"width":        1920,
								"height":       1080,
								"bandwidth":    1346800,
							},
							{
								"src":          "http://127.0.0.1:9/evil.mp4",
								"type":         "video/mp4",
								"transcodekey": "2160p.evil.mp4",
								"width":        3840,
								"height":       2160,
							},
						},
					}},
				},
			},
		},
	}
}

func TestWikimediaResolveSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") != wikimediaUserAgent {
			t.Errorf("User-Agent = %q, want %q", r.Header.Get("User-Agent"), wikimediaUserAgent)
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/json") {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		query := r.URL.Query()
		if query.Get("action") != "query" || query.Get("prop") != "videoinfo" {
			t.Errorf("unexpected query params: %v", query)
		}
		if query.Get("titles") != "File:Ocean in Sommaroy.webm" {
			t.Errorf("titles = %q", query.Get("titles"))
		}
		if !strings.Contains(query.Get("viprop"), "derivatives") || !strings.Contains(query.Get("viprop"), "url") {
			t.Errorf("viprop = %q", query.Get("viprop"))
		}
		if query.Get("format") != "json" {
			t.Errorf("format = %q", query.Get("format"))
		}
		writeJSON(w, http.StatusOK, wikimediaVideoInfoFixture("File:Ocean in Sommaroy.webm"))
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewWikimedia(wikimediaTestBase, "wikimedia", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "wikimedia:File:Ocean in Sommaroy.webm",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 4 {
		t.Fatalf("options = %d, want 4 (original + 3 derivatives; local evil dropped): %+v", len(options), options)
	}
	first := options[0]
	if first.Quality != "1080p" || first.PlayURL != "https://upload.wikimedia.org/wikipedia/commons/transcoded/5/5d/Ocean_in_Sommaroy.webm/Ocean_in_Sommaroy.webm.1080p.vp9.webm" {
		t.Fatalf("first option = %+v, want 1080p transcode before original", first)
	}
	if first.ProviderName != "wikimedia" || first.SourceType != "mp4" || first.Title != "Ocean in Sommaroy" {
		t.Fatalf("first option fields = %+v", first)
	}
	if !strings.Contains(first.SourceID, "1080p.vp9.webm") {
		t.Fatalf("first source_id = %q", first.SourceID)
	}
	second := options[1]
	if second.Quality != "1080p" || second.SizeBytes != 2928602 ||
		second.PlayURL != "https://upload.wikimedia.org/wikipedia/commons/5/5d/Ocean_in_Sommaroy.webm" {
		t.Fatalf("second option = %+v, want original webm with size", second)
	}
	if !strings.Contains(second.SourceID, "original") {
		t.Fatalf("original source_id = %q", second.SourceID)
	}
	wantQualities := []string{"1080p", "1080p", "SD", "SD"}
	for i, want := range wantQualities {
		if options[i].Quality != want {
			t.Fatalf("option[%d] quality = %q, want %q", i, options[i].Quality, want)
		}
		if strings.Contains(options[i].PlayURL, "127.0.0.1") {
			t.Fatalf("private derivative leaked: %+v", options[i])
		}
		if options[i].HasRUSubs || options[i].VoiceStudio != nil {
			t.Fatalf("unexpected subs/voice on Wikimedia option: %+v", options[i])
		}
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}
}

func TestWikimediaSearchByTitleAndSourceURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		switch query.Get("list") {
		case "search":
			if !strings.Contains(query.Get("srsearch"), "filetype:video") || !strings.Contains(query.Get("srsearch"), "Ocean in Sommaroy") {
				t.Errorf("srsearch = %q", query.Get("srsearch"))
			}
			if query.Get("srnamespace") != "6" {
				t.Errorf("srnamespace = %q", query.Get("srnamespace"))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"query": map[string]any{
					"search": []map[string]any{
						{"ns": 6, "title": "File:Another Ocean.webm"},
						{"ns": 6, "title": "File:Ocean in Sommaroy.webm"},
					},
				},
			})
		default:
			if got := strings.ReplaceAll(query.Get("titles"), "_", " "); got != "File:Ocean in Sommaroy.webm" {
				t.Errorf("titles = %q", query.Get("titles"))
			}
			writeJSON(w, http.StatusOK, wikimediaVideoInfoFixture("File:Ocean in Sommaroy.webm"))
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewWikimedia(wikimediaTestBase, "wikimedia", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Ocean in Sommaroy",
	})
	if err != nil {
		t.Fatalf("title search resolve: %v", err)
	}
	if len(options) == 0 || options[0].Quality != "1080p" {
		t.Fatalf("title search options = %+v", options)
	}

	// Title-only requests are not triggered by AppliesTo, but a Commons source
	// URL is accepted and normalized.
	if adapter.AppliesTo(streams.ResolveRequest{Title: "Ocean in Sommaroy"}) {
		t.Fatal("title-only request must not be applicable for automatic resolve")
	}
	sourceReq := streams.ResolveRequest{SourceURL: "https://commons.wikimedia.org/wiki/File:Ocean_in_Sommaroy.webm"}
	if !adapter.AppliesTo(sourceReq) {
		t.Fatal("Commons source URL must be applicable")
	}
	if _, err := adapter.SearchRequest(context.Background(), sourceReq); err != nil {
		t.Fatalf("source URL resolve: %v", err)
	}
}

func TestWikimediaNoMatchAndErrors(t *testing.T) {
	cases := []struct {
		name    string
		body    map[string]any
		rawBody string
		status  int
		noMatch bool
	}{
		{
			name: "missing-page",
			body: map[string]any{
				"query": map[string]any{
					"pages": map[string]any{
						"-1": map[string]any{"ns": 6, "title": "File:Nope.webm", "missing": ""},
					},
				},
			},
			noMatch: true,
		},
		{
			name: "no-videoinfo",
			body: map[string]any{
				"query": map[string]any{
					"pages": map[string]any{
						"1": map[string]any{"pageid": 1, "ns": 6, "title": "File:Audio.ogg"},
					},
				},
			},
			noMatch: true,
		},
		{
			name: "empty-derivatives",
			body: map[string]any{
				"query": map[string]any{
					"pages": map[string]any{
						"1": map[string]any{
							"pageid": 1, "title": "File:Empty.webm",
							"videoinfo": []map[string]any{{"mime": "video/webm"}},
						},
					},
				},
			},
			noMatch: true,
		},
		{
			name: "api-error",
			body: map[string]any{
				"error": map[string]any{"code": "badtitle", "info": "invalid title"},
			},
		},
		{
			name:    "malformed-json",
			rawBody: `{not-json`,
			status:  http.StatusOK,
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
				if tc.body != nil {
					writeJSON(w, http.StatusOK, tc.body)
					return
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer server.Close()
			client, _ := newRewriteClient(t, server)
			adapter := NewWikimedia(wikimediaTestBase, "wikimedia", client)
			options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				MediaID: "wikimedia:File:Example.webm",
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

	// Search returning unrelated results: ErrNoMatch.
	searchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"query": map[string]any{
				"search": []map[string]any{{"ns": 6, "title": "File:Unrelated.webm"}},
			},
		})
	}))
	defer searchServer.Close()
	searchClient, _ := newRewriteClient(t, searchServer)
	adapter := NewWikimedia(wikimediaTestBase, "wikimedia", searchClient)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Ocean"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("search no-match error = %v, want ErrNoMatch", err)
	}
	// Empty request and missing base URL are configuration errors.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{}); err == nil {
		t.Fatal("empty request must fail")
	}
	noBase := NewWikimedia("", "wikimedia", nil)
	if _, err := noBase.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "wikimedia:File:Example.webm"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty base error = %v, want configuration error", err)
	}
}

func TestWikimediaRejectsPrivateURLsAndRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"query": map[string]any{
				"pages": map[string]any{
					"1": map[string]any{
						"pageid": 1, "title": "File:Private.webm",
						"videoinfo": []map[string]any{{
							"url":    "http://127.0.0.1:9/private.webm",
							"height": 1080,
							"derivatives": []map[string]any{
								{"src": "http://192.168.1.5/x.mp4", "height": 720},
								{"src": "https://user:pass@upload.wikimedia.org/x.mp4", "height": 720},
							},
						}},
					},
				},
			},
		})
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewWikimedia(wikimediaTestBase, "wikimedia", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "wikimedia:File:Private.webm"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("private URLs error = %v, want ErrNoMatch", err)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") || strings.Contains(host, "192.168.1.5") || strings.Contains(host, "upload.wikimedia.org") {
			t.Fatalf("adapter contacted unexpected host %q", host)
		}
	}

	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:9/secret", http.StatusFound)
	}))
	defer redirectServer.Close()
	redirectClient, redirectRT := newRewriteClient(t, redirectServer)
	redirectAdapter := NewWikimedia(wikimediaTestBase, "wikimedia", redirectClient)
	if _, err := redirectAdapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "wikimedia:File:Example.webm"}); err == nil {
		t.Fatal("redirect to private host must fail resolution")
	}
	for _, host := range redirectRT.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("redirect target was contacted: %q", host)
		}
	}
}

func TestWikimediaTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewWikimedia(wikimediaTestBase, "wikimedia", client)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "wikimedia:File:Example.webm"}); err == nil {
		t.Fatal("timeout must return an error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestWikimediaAppliesToAndCategories(t *testing.T) {
	adapter := NewWikimedia(wikimediaTestBase, "", nil)
	if adapter.ID() != "wikimedia" {
		t.Fatalf("default ID = %q", adapter.ID())
	}
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "wikimedia:File:Ocean in Sommaroy.webm"}) {
		t.Fatal("wikimedia media id must be applicable")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "wikimedia:Ocean.webm"}) {
		t.Fatal("wikimedia media id without File: prefix must be normalized and applicable")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{SourceURL: "https://commons.wikimedia.org/wiki/File:Ocean.webm"}) {
		t.Fatal("commons source URL must be applicable")
	}
	for _, req := range []streams.ResolveRequest{
		{},
		{MediaID: "tmdb:123"},
		{MediaID: "wikimedia:"},
		{SourceURL: "https://example.com/wiki/File:Ocean.webm"},
		{SourceURL: "https://commons.wikimedia.org/wiki/Category:Videos"},
	} {
		if adapter.AppliesTo(req) {
			t.Errorf("AppliesTo(%+v) = true, want false", req)
		}
	}
	adapter.SetCategories([]string{"movies", "clips"})
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "wikimedia:File:Ocean.webm", Category: "clips"}) {
		t.Fatal("AppliesTo(clips) = false, want true")
	}
	if adapter.AppliesTo(streams.ResolveRequest{MediaID: "wikimedia:File:Ocean.webm", Category: "series"}) {
		t.Fatal("AppliesTo(series) = true, want false")
	}
}

func TestWikimediaLive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_WIKIMEDIA") == "" {
		t.Skip("OMNICINEMA_LIVE_WIKIMEDIA not set")
	}
	adapter := NewWikimedia("https://commons.wikimedia.org", "wikimedia", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		MediaID: "wikimedia:File:Ocean in Sommaroy.webm",
	})
	if err != nil {
		t.Fatalf("live Wikimedia: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live Wikimedia returned no options")
	}
	t.Logf("live Wikimedia options=%d first=%s quality=%s", len(options), options[0].PlayURL, options[0].Quality)
}
