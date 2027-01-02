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

const nasaTestBase = "https://images-api.nasa.gov"

func nasaSearchFixture(items ...map[string]any) map[string]any {
	return map[string]any{
		"collection": map[string]any{
			"version": "1.1",
			"items":   items,
		},
	}
}

func nasaSearchItemFixture(id, title, href string, extra map[string]any) map[string]any {
	data := map[string]any{
		"nasa_id":      id,
		"title":        title,
		"media_type":   "video",
		"date_created": "2020-05-01T00:00:00Z",
		"center":       "KSC",
	}
	for key, value := range extra {
		data[key] = value
	}
	return map[string]any{
		"href": href,
		"data": []map[string]any{data},
	}
}

func TestNASAResolveByID(t *testing.T) {
	collectionBase := "https://images-assets.nasa.gov/video/TEST-VIDEO-1/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if r.Header.Get("User-Agent") != nasaUserAgent {
				t.Errorf("search User-Agent = %q, want %q", r.Header.Get("User-Agent"), nasaUserAgent)
			}
			if !strings.Contains(r.Header.Get("Accept"), "application/json") {
				t.Errorf("search Accept = %q", r.Header.Get("Accept"))
			}
			query := r.URL.Query()
			if query.Get("media_type") != "video" {
				t.Errorf("media_type = %q", query.Get("media_type"))
			}
			if query.Get("nasa_id") != "TEST-VIDEO-1" {
				t.Errorf("nasa_id = %q", query.Get("nasa_id"))
			}
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("TEST-VIDEO-1", "Test Mission Video", collectionBase+"collection.json", nil),
			))
		case "/video/TEST-VIDEO-1/collection.json":
			if r.Header.Get("User-Agent") != nasaUserAgent {
				t.Errorf("collection User-Agent = %q, want %q", r.Header.Get("User-Agent"), nasaUserAgent)
			}
			writeJSON(w, http.StatusOK, []string{
				"http://images-assets.nasa.gov/video/TEST-VIDEO-1/TEST-VIDEO-1~orig.mp4",
				collectionBase + "TEST-VIDEO-1~large.mp4",
				collectionBase + "TEST-VIDEO-1~medium.mp4",
				collectionBase + "TEST-VIDEO-1~small.mp4",
				collectionBase + "TEST-VIDEO-1~mobile.mp4",
				collectionBase + "TEST-VIDEO-1~preview.mp4",
				collectionBase + "TEST-VIDEO-1.srt",
				collectionBase + "TEST-VIDEO-1~medium.jpg",
				"http://127.0.0.1:9/evil.mp4",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewNASA(nasaTestBase, "nasa", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "nasa:TEST-VIDEO-1",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 5 {
		t.Fatalf("options = %d, want 5 (large/medium/small/mobile/preview; orig dropped): %+v", len(options), options)
	}
	if options[0].Quality != "720p" || !strings.Contains(options[0].PlayURL, "~medium.mp4") {
		t.Fatalf("first option = %+v, want medium 720p preferred over orig", options[0])
	}
	if options[0].ProviderName != "nasa" || options[0].SourceType != "mp4" || options[0].Title != "Test Mission Video" {
		t.Fatalf("first option fields = %+v", options[0])
	}
	if !strings.Contains(options[0].SourceID, "TEST-VIDEO-1") || !strings.Contains(options[0].SourceID, "medium") {
		t.Fatalf("source_id = %q", options[0].SourceID)
	}
	wantQualities := []string{"720p", "1080p", "SD", "SD", "SD"}
	for i, want := range wantQualities {
		if options[i].Quality != want {
			t.Fatalf("option[%d] quality = %q, want %q", i, options[i].Quality, want)
		}
		if !strings.HasPrefix(options[i].PlayURL, "https://images-assets.nasa.gov/") {
			t.Fatalf("option[%d] URL must be upgraded to https and public: %q", i, options[i].PlayURL)
		}
		if strings.Contains(options[i].PlayURL, "~orig.mp4") || strings.Contains(options[i].PlayURL, "127.0.0.1") {
			t.Fatalf("unexpected URL in options: %q", options[i].PlayURL)
		}
	}
	hosts := strings.Join(rt.seenHosts(), ",")
	if !strings.Contains(hosts, "images-api.nasa.gov") || !strings.Contains(hosts, "images-assets.nasa.gov") {
		t.Fatalf("seen hosts = %q", hosts)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}
}

func TestNASATitleSearchAndOrigFallback(t *testing.T) {
	collectionBase := "https://images-assets.nasa.gov/video/ARTEMIS-1/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			query := r.URL.Query()
			if query.Get("q") != "Artemis I Launch Collage" || query.Get("page_size") != "10" {
				t.Errorf("unexpected search params: %v", query)
			}
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("OTHER", "Unrelated Clip", "https://images-assets.nasa.gov/video/OTHER/collection.json", nil),
				nasaSearchItemFixture("ARTEMIS-1", "Artemis I Launch Collage", collectionBase+"collection.json", nil),
			))
		case "/video/ARTEMIS-1/collection.json":
			// Only the original MP4 is available: it must be kept.
			writeJSON(w, http.StatusOK, []string{
				"http://images-assets.nasa.gov/video/ARTEMIS-1/ARTEMIS-1~orig.mp4",
				"http://images-assets.nasa.gov/video/ARTEMIS-1/ARTEMIS-1~orig.jpg",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewNASA(nasaTestBase, "nasa", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Artemis I Launch Collage", Year: 2020, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "1080p" || !strings.Contains(options[0].PlayURL, "~orig.mp4") {
		t.Fatalf("options = %+v, want single orig option", options)
	}
	if !strings.HasPrefix(options[0].PlayURL, "https://images-assets.nasa.gov/") {
		t.Fatalf("orig URL must be https: %q", options[0].PlayURL)
	}
	hosts := strings.Join(rt.seenHosts(), ",")
	if strings.Contains(hosts, "images-assets.nasa.gov/video/OTHER") {
		t.Fatalf("unrelated item collection must not be fetched: %q", hosts)
	}
}

func TestNASASpacesEncodedInPlayURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("Space Video", "Space Video", "https://images-assets.nasa.gov/video/Space Video/collection.json", nil),
			))
		case "/video/Space Video/collection.json", "/video/Space%20Video/collection.json":
			writeJSON(w, http.StatusOK, []string{
				"https://images-assets.nasa.gov/video/Space Video/Space Video~medium.mp4",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewNASA(nasaTestBase, "nasa", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "nasa:Space Video"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %+v", options)
	}
	if options[0].PlayURL != "https://images-assets.nasa.gov/video/Space%20Video/Space%20Video~medium.mp4" {
		t.Fatalf("play URL = %q, want percent-encoded spaces", options[0].PlayURL)
	}
}

func TestNASANoMatchAndErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    any
		rawBody string
		noMatch bool
	}{
		{
			name:    "empty-items",
			status:  http.StatusOK,
			body:    nasaSearchFixture(),
			noMatch: true,
		},
		{
			name:   "unrelated-title",
			status: http.StatusOK,
			body: nasaSearchFixture(
				nasaSearchItemFixture("OTHER", "Unrelated Clip", "https://images-assets.nasa.gov/video/OTHER/collection.json", nil),
			),
			noMatch: true,
		},
		{
			name:   "audio-item",
			status: http.StatusOK,
			body: nasaSearchFixture(
				nasaSearchItemFixture("AUDIO-1", "Some Audio", "https://images-assets.nasa.gov/audio/AUDIO-1/collection.json", map[string]any{"media_type": "audio"}),
			),
			noMatch: true,
		},
		{
			name:    "malformed-search-json",
			status:  http.StatusOK,
			rawBody: `{not-json`,
		},
		{
			name:   "search-http-500",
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
			adapter := NewNASA(nasaTestBase, "nasa", client)
			options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				MediaID: "nasa:TEST-1",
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

	// Collection responses: malformed JSON and no MP4 files.
	for _, tc := range []struct {
		name    string
		body    string
		noMatch bool
	}{
		{name: "collection-malformed", body: `{not-json`},
		{name: "collection-no-mp4", body: `["https://images-assets.nasa.gov/video/X/X.jpg","https://images-assets.nasa.gov/video/X/X.srt"]`, noMatch: true},
		{name: "collection-empty", body: `[]`, noMatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/search":
					writeJSON(w, http.StatusOK, nasaSearchFixture(
						nasaSearchItemFixture("TEST-1", "Test", "https://images-assets.nasa.gov/video/TEST-1/collection.json", nil),
					))
				case "/video/TEST-1/collection.json":
					_, _ = io.WriteString(w, tc.body)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, _ := newRewriteClient(t, server)
			adapter := NewNASA(nasaTestBase, "nasa", client)
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "nasa:TEST-1"})
			if tc.noMatch {
				if !errors.Is(err, streams.ErrNoMatch) {
					t.Fatalf("error = %v, want ErrNoMatch", err)
				}
				return
			}
			if err == nil || errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want non-ErrNoMatch upstream error", err)
			}
		})
	}

	// Empty request and empty media id without title are empty results.
	adapter := NewNASA(nasaTestBase, "nasa", nil)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty request error = %v, want ErrNoMatch", err)
	}
	noBase := NewNASA("", "nasa", nil)
	if _, err := noBase.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Test"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty base error = %v, want configuration error", err)
	}
}

func TestNASARejectsPrivateURLsAndRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("BAD-HREF", "Bad Href", "http://127.0.0.1:9/collection.json", nil),
			))
			return
		}
		t.Errorf("unexpected request to %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewNASA(nasaTestBase, "nasa", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "nasa:BAD-HREF"}); err == nil {
		t.Fatal("private collection href must fail resolution")
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}

	// Collection with only private MP4 URLs yields ErrNoMatch.
	privateServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("PRIV-1", "Private", "https://images-assets.nasa.gov/video/PRIV-1/collection.json", nil),
			))
		case "/video/PRIV-1/collection.json":
			writeJSON(w, http.StatusOK, []string{
				"http://127.0.0.1:9/secret.mp4",
				"https://user:pass@images-assets.nasa.gov/x.mp4",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer privateServer.Close()
	privateClient, privateRT := newRewriteClient(t, privateServer)
	privateAdapter := NewNASA(nasaTestBase, "nasa", privateClient)
	if _, err := privateAdapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "nasa:PRIV-1"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("private files error = %v, want ErrNoMatch", err)
	}
	for _, host := range privateRT.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}

	// Redirect to a private host is rejected by the redirect-validating client.
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			writeJSON(w, http.StatusOK, nasaSearchFixture(
				nasaSearchItemFixture("REDIR-1", "Redirect", "https://images-assets.nasa.gov/video/REDIR-1/collection.json", nil),
			))
			return
		}
		http.Redirect(w, r, "http://127.0.0.1:9/secret", http.StatusFound)
	}))
	defer redirectServer.Close()
	redirectClient, redirectRT := newRewriteClient(t, redirectServer)
	redirectAdapter := NewNASA(nasaTestBase, "nasa", redirectClient)
	if _, err := redirectAdapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "nasa:REDIR-1"}); err == nil {
		t.Fatal("redirect to private host must fail resolution")
	}
	for _, host := range redirectRT.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("redirect target was contacted: %q", host)
		}
	}
}

func TestNASATimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewNASA(nasaTestBase, "nasa", client)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "nasa:TEST-1"}); err == nil {
		t.Fatal("timeout must return an error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestNASAAppliesToAndCategories(t *testing.T) {
	adapter := NewNASA(nasaTestBase, "", nil)
	if adapter.ID() != "nasa" {
		t.Fatalf("default ID = %q", adapter.ID())
	}
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "nasa:A1Launch"}) {
		t.Fatal("nasa media id must be applicable")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{Title: "Apollo 11 Productions"}) {
		t.Fatal("title request must be applicable")
	}
	for _, req := range []streams.ResolveRequest{
		{},
		{MediaID: "nasa:"},
		{MediaID: "nasa:bad/id"},
	} {
		if adapter.AppliesTo(req) {
			t.Errorf("AppliesTo(%+v) = true, want false", req)
		}
	}
	// Unknown media id with a title still allows title search.
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "tmdb:1", Title: "Apollo"}) {
		t.Fatal("title fallback with foreign media id must be applicable")
	}
	adapter.SetCategories([]string{"movies"})
	if !adapter.AppliesTo(streams.ResolveRequest{Title: "Apollo", Category: "movies"}) {
		t.Fatal("AppliesTo(movies) = false, want true")
	}
	if adapter.AppliesTo(streams.ResolveRequest{Title: "Apollo", Category: "clips"}) {
		t.Fatal("AppliesTo(clips) = true, want false")
	}
}

func TestNASALive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_NASA") == "" {
		t.Skip("OMNICINEMA_LIVE_NASA not set")
	}
	adapter := NewNASA("https://images-api.nasa.gov", "nasa", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "nasa:A1Launch"})
	if err != nil {
		t.Fatalf("live NASA: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live NASA returned no options")
	}
	t.Logf("live NASA options=%d first=%s quality=%s", len(options), options[0].PlayURL, options[0].Quality)
}
