package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

type testRequestLog struct {
	mu       sync.Mutex
	requests []string
}

func (l *testRequestLog) add(value string) {
	l.mu.Lock()
	l.requests = append(l.requests, value)
	l.mu.Unlock()
}

func (l *testRequestLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.requests))
	copy(out, l.requests)
	return out
}

func writeOEmbedJSON(w http.ResponseWriter, author, provider, thumbnail string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"type":          "video",
		"title":         "oEmbed Title",
		"author_name":   author,
		"author_url":    "https://author.invalid/studio",
		"provider_name": provider,
		"thumbnail_url": thumbnail,
	})
}

func TestEnrichEntriesWithTemplate(t *testing.T) {
	var requests atomic.Int32
	var rawQueries testRequestLog
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oembed" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		requests.Add(1)
		rawQueries.add(r.URL.RawQuery)
		if r.URL.Query().Get("url") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeOEmbedJSON(w, "Studio X", "TubeHub", "https://cdn.invalid/thumb.jpg")
	}))
	defer server.Close()

	original := []Entry{
		{ID: "1", Title: "Existing One", URL: "https://media.invalid/watch?id=1&lang=ru"},
		{ID: "2", Title: "Existing Two", URL: "https://media.invalid/watch?id=2", ThumbnailURL: "https://cdn.invalid/existing.jpg"},
		{ID: "3", Title: "Placeholder", URL: "REPLACE_WITH_URL"},
		{ID: "4", Title: "No URL"},
	}
	template := server.URL + "/oembed?format=json&url={url}"
	var clientURLs testRequestLog
	resolver := OEmbedResolver{
		ClientFor: func(rawURL string) *http.Client {
			clientURLs.add(rawURL)
			return server.Client()
		},
		TemplateURL:       template,
		AllowPrivateHosts: true,
	}
	enriched := EnrichEntries(context.Background(), original, resolver)
	if len(enriched) != len(original) {
		t.Fatalf("enriched len = %d, want %d", len(enriched), len(original))
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("oEmbed requests = %d, want 2 (only http(s) entries)", got)
	}
	if original[0].ThumbnailURL != "" || original[0].AuthorName != "" {
		t.Fatalf("input slice must not be mutated: %+v", original[0])
	}

	first := enriched[0]
	if first.Title != "Existing One" {
		t.Fatalf("existing title overwritten: %q", first.Title)
	}
	if first.ThumbnailURL != "https://cdn.invalid/thumb.jpg" {
		t.Fatalf("empty thumbnail not filled: %q", first.ThumbnailURL)
	}
	if first.AuthorName != "Studio X" || first.AuthorURL != "https://author.invalid/studio" || first.ProviderName != "TubeHub" {
		t.Fatalf("oEmbed author/provider not applied: %+v", first)
	}
	wantEndpoint := strings.ReplaceAll(template, "{url}", url.QueryEscape(first.URL))
	if first.OEmbedURL != wantEndpoint {
		t.Fatalf("OEmbedURL = %q, want %q", first.OEmbedURL, wantEndpoint)
	}

	second := enriched[1]
	if second.ThumbnailURL != "https://cdn.invalid/existing.jpg" {
		t.Fatalf("existing thumbnail overwritten: %q", second.ThumbnailURL)
	}
	if second.AuthorName != "Studio X" || second.ProviderName != "TubeHub" {
		t.Fatalf("second entry not enriched: %+v", second)
	}
	if enriched[2].AuthorName != "" || enriched[2].OEmbedURL != "" || enriched[3].AuthorName != "" {
		t.Fatalf("non-http entries must stay untouched: %+v %+v", enriched[2], enriched[3])
	}

	expectedQuery := "format=json&url=" + url.QueryEscape(first.URL)
	found := false
	for _, query := range rawQueries.snapshot() {
		if query == expectedQuery {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("template did not substitute QueryEscape(url): queries=%v, want %q", rawQueries.snapshot(), expectedQuery)
	}

	clientGot := clientURLs.snapshot()
	if len(clientGot) != 2 {
		t.Fatalf("clientFor calls = %d, want 2", len(clientGot))
	}
	for _, raw := range clientGot {
		if raw != wantEndpoint && raw != strings.ReplaceAll(template, "{url}", url.QueryEscape(second.URL)) {
			t.Fatalf("unexpected clientFor URL: %q", raw)
		}
	}
}

func TestEnrichWithOEmbedWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOEmbedJSON(w, "Wrapper Author", "Wrapper Provider", "https://cdn.invalid/wrapper.jpg")
	}))
	defer server.Close()

	entries := []Entry{{ID: "w1", Title: "Wrapper", URL: "https://media.invalid/w1"}}
	enriched := EnrichEntries(context.Background(), entries, OEmbedResolver{
		ClientFor:         func(string) *http.Client { return server.Client() },
		TemplateURL:       server.URL + "/oembed?url={url}",
		AllowPrivateHosts: true,
	})
	if len(enriched) != 1 || enriched[0].AuthorName != "Wrapper Author" || enriched[0].ProviderName != "Wrapper Provider" || enriched[0].ThumbnailURL != "https://cdn.invalid/wrapper.jpg" {
		t.Fatalf("wrapper enrichment failed: %+v", enriched)
	}
	if entries[0].AuthorName != "" {
		t.Fatalf("wrapper must not mutate input slice: %+v", entries[0])
	}
}

func TestEnrichEntriesDiscovery(t *testing.T) {
	const xmlOEmbed = `<?xml version="1.0" encoding="utf-8"?>
<oembed>
  <title>XML Episode</title>
  <author_name>XML Author</author_name>
  <author_url>https://author.invalid/xml</author_url>
  <provider_name>XML Provider</provider_name>
  <thumbnail_url>https://cdn.invalid/xml.jpg</thumbnail_url>
</oembed>`

	var jsonHits, xmlHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page/json":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><link rel="alternate" type="application/json+oembed" href="/oembed?id=1"></head><body>video</body></html>`))
		case "/page/xml":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><link rel="alternate" type="text/xml+oembed" href="/oembed.xml?id=2"></head></html>`))
		case "/oembed":
			if r.URL.Query().Get("id") != "1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			jsonHits.Add(1)
			writeOEmbedJSON(w, "Discovery Author", "Discovery Provider", "https://cdn.invalid/discovery.jpg")
		case "/oembed.xml":
			xmlHits.Add(1)
			w.Header().Set("Content-Type", "text/xml")
			_, _ = w.Write([]byte(xmlOEmbed))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	entries := []Entry{
		{ID: "j1", Title: "JSON Page", URL: server.URL + "/page/json"},
		{ID: "x1", Title: "XML Page", URL: server.URL + "/page/xml"},
	}
	var clientURLs testRequestLog
	resolver := OEmbedResolver{
		ClientFor: func(rawURL string) *http.Client {
			clientURLs.add(rawURL)
			return server.Client()
		},
		FallbackDiscovery: true,
		AllowPrivateHosts: true,
	}
	enriched := EnrichEntries(context.Background(), entries, resolver)

	jsonEntry := enriched[0]
	if jsonEntry.Title != "JSON Page" {
		t.Fatalf("title overwritten: %q", jsonEntry.Title)
	}
	if jsonEntry.ThumbnailURL != "https://cdn.invalid/discovery.jpg" || jsonEntry.AuthorName != "Discovery Author" || jsonEntry.ProviderName != "Discovery Provider" {
		t.Fatalf("JSON discovery enrichment failed: %+v", jsonEntry)
	}
	if jsonEntry.OEmbedURL != server.URL+"/oembed?id=1" {
		t.Fatalf("discovered OEmbedURL = %q", jsonEntry.OEmbedURL)
	}

	xmlEntry := enriched[1]
	if xmlEntry.ThumbnailURL != "https://cdn.invalid/xml.jpg" || xmlEntry.AuthorName != "XML Author" || xmlEntry.ProviderName != "XML Provider" {
		t.Fatalf("XML discovery enrichment failed: %+v", xmlEntry)
	}
	if xmlEntry.OEmbedURL != server.URL+"/oembed.xml?id=2" {
		t.Fatalf("discovered XML OEmbedURL = %q", xmlEntry.OEmbedURL)
	}
	if jsonHits.Load() != 1 || xmlHits.Load() != 1 {
		t.Fatalf("oEmbed hits json=%d xml=%d, want 1/1", jsonHits.Load(), xmlHits.Load())
	}

	seen := strings.Join(clientURLs.snapshot(), " ")
	for _, want := range []string{"/page/json", "/page/xml", "/oembed?id=1", "/oembed.xml?id=2"} {
		if !strings.Contains(seen, want) {
			t.Fatalf("clientFor did not see %q; got %q", want, seen)
		}
	}
}

func TestFindOEmbedLink(t *testing.T) {
	body := []byte(`<html><head>
	  <link type="text/xml+oembed" rel="alternate" href="/xml-endpoint">
	  <link rel="alternate" type="application/json+oembed" href="../oembed?url=x">
	</head></html>`)
	link, err := findOEmbedLink(body, "https://page.invalid/watch/episode")
	if err != nil {
		t.Fatalf("findOEmbedLink: %v", err)
	}
	if link != "https://page.invalid/oembed?url=x" {
		t.Fatalf("link = %q, want JSON oEmbed link resolved", link)
	}
	if _, err := findOEmbedLink([]byte(`<html><head></head></html>`), "https://page.invalid/"); err == nil {
		t.Fatal("missing oEmbed link must return error")
	}
	if _, err := findOEmbedLink([]byte(`<link rel="alternate" type="application/json+oembed" href="javascript:alert(1)">`), "https://page.invalid/"); err == nil {
		t.Fatal("non-http oEmbed link must be rejected")
	}
}

func TestEnrichEntriesTemplateFallbackToDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			_, _ = w.Write([]byte(`<html><head><link rel="alternate" type="application/json+oembed" href="/oembed?id=fallback"></head></html>`))
		case "/oembed":
			writeOEmbedJSON(w, "Fallback Author", "Fallback Provider", "https://cdn.invalid/fallback.jpg")
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	entries := []Entry{{ID: "f1", Title: "Fallback", URL: server.URL + "/page"}}
	resolver := OEmbedResolver{
		ClientFor:         func(string) *http.Client { return server.Client() },
		TemplateURL:       server.URL + "/broken?url={url}",
		FallbackDiscovery: true,
		AllowPrivateHosts: true,
	}
	enriched := EnrichEntries(context.Background(), entries, resolver)
	if enriched[0].AuthorName != "Fallback Author" || enriched[0].ThumbnailURL != "https://cdn.invalid/fallback.jpg" {
		t.Fatalf("template failure must fall back to discovery: %+v", enriched[0])
	}
}

func TestEnrichEntriesErrorsAndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oembed" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		entryURL := r.URL.Query().Get("url")
		switch {
		case strings.Contains(entryURL, "/slow"):
			<-r.Context().Done()
		case strings.Contains(entryURL, "/fail"):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			writeOEmbedJSON(w, "Fast Author", "Fast Provider", "https://cdn.invalid/fast.jpg")
		}
	}))
	defer server.Close()

	template := server.URL + "/oembed?url={url}"
	clientFor := func(string) *http.Client { return server.Client() }

	t.Run("http error leaves entry unchanged", func(t *testing.T) {
		entries := []Entry{{ID: "fail", Title: "Keep Me", URL: "https://media.invalid/fail"}}
		enriched := EnrichEntries(context.Background(), entries, OEmbedResolver{ClientFor: clientFor, TemplateURL: template, AllowPrivateHosts: true})
		if enriched[0].Title != "Keep Me" || enriched[0].AuthorName != "" || enriched[0].ThumbnailURL != "" || enriched[0].OEmbedURL != "" {
			t.Fatalf("failed lookup must not alter entry: %+v", enriched[0])
		}
	})

	t.Run("timeout returns partial result", func(t *testing.T) {
		entries := []Entry{
			{ID: "fast", Title: "Fast", URL: "https://media.invalid/fast"},
			{ID: "slow", Title: "Slow", URL: "https://media.invalid/slow"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		started := time.Now()
		enriched := EnrichEntries(ctx, entries, OEmbedResolver{ClientFor: clientFor, TemplateURL: template, AllowPrivateHosts: true})
		elapsed := time.Since(started)
		if elapsed > 3*time.Second {
			t.Fatalf("timeout not respected, elapsed %v", elapsed)
		}
		if enriched[0].AuthorName != "Fast Author" || enriched[0].ThumbnailURL != "https://cdn.invalid/fast.jpg" {
			t.Fatalf("fast entry must be enriched despite slow peer: %+v", enriched[0])
		}
		if enriched[1].Title != "Slow" || enriched[1].AuthorName != "" || enriched[1].ThumbnailURL != "" {
			t.Fatalf("timed-out entry must stay unchanged: %+v", enriched[1])
		}
	})

	t.Run("oversized response is rejected", func(t *testing.T) {
		if _, err := readLimitedBody(strings.NewReader(strings.Repeat("a", maxOEmbedResponseBytes+1)), maxOEmbedResponseBytes); err == nil {
			t.Fatal("oversized body must be rejected")
		}
		if body, err := readLimitedBody(strings.NewReader(strings.Repeat("a", maxOEmbedResponseBytes)), maxOEmbedResponseBytes); err != nil || len(body) != maxOEmbedResponseBytes {
			t.Fatalf("body at limit must pass: len=%d err=%v", len(body), err)
		}
	})
}

func TestProviderWithOEmbed(t *testing.T) {
	var oembedRequests atomic.Int32
	var oembedURLs testRequestLog
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/atom.xml":
			_, _ = w.Write([]byte(atomFixture))
		case "/feed.json":
			_, _ = w.Write([]byte(jsonFixture))
		case "/oembed":
			oembedRequests.Add(1)
			oembedURLs.add(r.URL.Query().Get("url"))
			writeOEmbedJSON(w, "Studio X", "TubeHub", "https://cdn.invalid/from-oembed.jpg")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	feeds := []manifest.AIFeed{
		{ID: "atom", Name: "Atom", Type: "youtube_channel_rss", Enabled: true, URL: server.URL + "/atom.xml", Tags: []string{"Sci-Fi"}},
		{ID: "json", Name: "JSON", Type: "json_feed", Enabled: true, URL: server.URL + "/feed.json"},
	}
	clientFor := func(string) *http.Client { return server.Client() }
	provider := NewProvider(feeds, clientFor, nil).
		WithOEmbedAllowPrivate(true).
		WithOEmbed(map[string]string{"atom": server.URL + "/oembed?url={url}"})

	items, err := provider.fetchAll(context.Background())
	if err != nil {
		t.Fatalf("fetchAll: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	var atomItems, jsonItems int
	for _, item := range items {
		switch item.feed.ID {
		case "atom":
			atomItems++
			if item.entry.AuthorName != "Studio X" || item.entry.ProviderName != "TubeHub" || item.entry.AuthorURL != "https://author.invalid/studio" || item.entry.OEmbedURL == "" {
				t.Fatalf("atom entry not enriched: %+v", item.entry)
			}
			switch item.entry.ID {
			case "abc123":
				if !strings.Contains(item.entry.ThumbnailURL, "ytimg") {
					t.Fatalf("existing thumbnail must be kept: %q", item.entry.ThumbnailURL)
				}
			case "def456":
				if item.entry.ThumbnailURL != "https://cdn.invalid/from-oembed.jpg" {
					t.Fatalf("missing thumbnail must be filled from oEmbed: %q", item.entry.ThumbnailURL)
				}
			default:
				t.Fatalf("unexpected atom entry id %q", item.entry.ID)
			}
		case "json":
			jsonItems++
			if item.entry.AuthorName != "" || item.entry.OEmbedURL != "" || item.entry.ThumbnailURL != "https://aivideo.example/j1.jpg" {
				t.Fatalf("feed without oEmbed template must not be enriched: %+v", item.entry)
			}
		}
	}
	if atomItems != 2 || jsonItems != 1 {
		t.Fatalf("atom items=%d json items=%d, want 2/1", atomItems, jsonItems)
	}
	if got := oembedRequests.Load(); got != 2 {
		t.Fatalf("oEmbed requests = %d, want 2 (only atom feed entries)", got)
	}
	for _, raw := range oembedURLs.snapshot() {
		if !strings.Contains(raw, "youtube.com/watch") {
			t.Fatalf("unexpected oEmbed target: %q", raw)
		}
	}

	shelves, err := provider.Home(context.Background(), "ai_series")
	if err != nil || len(shelves) != 1 || len(shelves[0].Items) != 3 {
		t.Fatalf("Home: %+v, %v", shelves, err)
	}
	for _, card := range shelves[0].Items {
		switch {
		case strings.HasSuffix(card.ID, ":abc123"):
			if !strings.Contains(card.PosterURL, "ytimg") {
				t.Fatalf("existing poster overwritten: %q", card.PosterURL)
			}
		case strings.HasSuffix(card.ID, ":def456"):
			if card.PosterURL != "https://cdn.invalid/from-oembed.jpg" {
				t.Fatalf("oEmbed poster not mapped to MediaCard: %q", card.PosterURL)
			}
		}
	}

	// Invalid or placeholder templates must not cause any oEmbed traffic.
	baseline := oembedRequests.Load()
	invalid := NewProvider(feeds, clientFor, nil).WithOEmbed(map[string]string{
		"atom": "REPLACE_WITH_OEMBED_URL",
		"json": server.URL + "/oembed-without-placeholder",
	})
	if _, err := invalid.fetchAll(context.Background()); err != nil {
		t.Fatalf("invalid templates fetchAll: %v", err)
	}
	if got := oembedRequests.Load(); got != baseline {
		t.Fatalf("invalid templates triggered %d oEmbed requests", got-baseline)
	}
}

func TestOEmbedRejectsPrivateAndLocalTargets(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/oembed",
		"http://localhost:8080/oembed",
		"http://[::1]/oembed",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.5/oembed",
		"http://torrserver:8090/stream",
		"http://prowlarr:9696/api/v1/search",
		"http://host.docker.internal/oembed",
		"javascript:alert(1)",
		"file:///etc/passwd",
	} {
		if err := ValidateOEmbedTarget(context.Background(), raw); err == nil {
			t.Errorf("target %q must be rejected", raw)
		}
	}
	if err := ValidateOEmbedTarget(context.Background(), "https://8.8.8.8/oembed"); err != nil {
		t.Fatalf("public IP literal must be accepted without DNS: %v", err)
	}

	// Discovery pointing to a loopback endpoint must be rejected in production mode.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><link rel="alternate" type="application/json+oembed" href="http://127.0.0.1:1/oembed"></head></html>`))
	}))
	defer server.Close()
	enriched := EnrichEntries(context.Background(), []Entry{{ID: "1", Title: "T", URL: server.URL}}, OEmbedResolver{
		ClientFor:         func(string) *http.Client { return server.Client() },
		FallbackDiscovery: true,
	})
	if enriched[0].AuthorName != "" || enriched[0].OEmbedURL != "" {
		t.Fatalf("private discovery target must not enrich: %+v", enriched[0])
	}
	// Template pointing to localhost is rejected too.
	enriched = EnrichEntries(context.Background(), []Entry{{ID: "1", Title: "T", URL: "https://media.invalid/1"}}, OEmbedResolver{
		ClientFor:   func(string) *http.Client { return server.Client() },
		TemplateURL: server.URL + "/oembed?url={url}",
	})
	if enriched[0].AuthorName != "" || enriched[0].OEmbedURL != "" {
		t.Fatalf("private template target must not enrich: %+v", enriched[0])
	}
}

func TestProviderWithOEmbedDiscovery(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.rss":
			_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>AI</title>
  <item><title>Discovery episode</title><link>%s/watch/ep1</link><guid>ep1</guid></item>
</channel></rss>`, server.URL)
		case "/watch/ep1":
			_, _ = w.Write([]byte(`<html><head><link rel="alternate" type="application/json+oembed" href="/oembed?id=ep1"></head></html>`))
		case "/oembed":
			writeOEmbedJSON(w, "Discovery Author", "Discovery Provider", "https://cdn.invalid/discovery.jpg")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := NewProvider([]manifest.AIFeed{
		{ID: "rss", Name: "RSS", Type: "rss", Enabled: true, URL: server.URL + "/feed.rss"},
	}, func(string) *http.Client { return server.Client() }, nil).WithOEmbedAllowPrivate(true).WithOEmbedDiscovery(true)

	items, err := provider.fetchAll(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("fetchAll: %+v, %v", items, err)
	}
	entry := items[0].entry
	if entry.AuthorName != "Discovery Author" || entry.ProviderName != "Discovery Provider" || entry.ThumbnailURL != "https://cdn.invalid/discovery.jpg" {
		t.Fatalf("provider discovery enrichment failed: %+v", entry)
	}
	shelves, err := provider.Home(context.Background(), "ai_series")
	if err != nil || len(shelves) != 1 || shelves[0].Items[0].PosterURL != "https://cdn.invalid/discovery.jpg" {
		t.Fatalf("discovery poster not mapped to MediaCard: %+v, %v", shelves, err)
	}
}
