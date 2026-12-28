package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const atomFixture = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns:media="http://search.yahoo.com/mrss/" xmlns="http://www.w3.org/2005/Atom">
  <title>AI Cinema</title>
  <entry>
    <id>yt:video:abc123</id>
    <yt:videoId>abc123</yt:videoId>
    <title>Neon Horizons — Sora short film</title>
    <link rel="alternate" href="https://www.youtube.com/watch?v=abc123"/>
    <published>2026-11-02T10:00:00+00:00</published>
    <media:group>
      <media:thumbnail url="https://i.ytimg.com/vi/abc123/hq.jpg" width="480" height="360"/>
      <media:description>Generated with Sora and upscaled.</media:description>
    </media:group>
  </entry>
  <entry>
    <id>yt:video:def456</id>
    <yt:videoId>def456</yt:videoId>
    <title>Kling 2.0 experiment</title>
    <link rel="alternate" href="https://www.youtube.com/watch?v=def456"/>
    <published>2026-10-20T10:00:00+00:00</published>
  </entry>
</feed>`

const rssFixture = `<?xml version="1.0"?>
<rss version="2.0"><channel><title>AI RSS</title>
  <item>
    <title>Runway Gen-3: короткометражка</title>
    <link>https://example.org/runway-film</link>
    <guid>runway-1</guid>
    <pubDate>Mon, 01 Dec 2026 10:00:00 GMT</pubDate>
    <description>Сделано в Runway Gen-3</description>
    <enclosure url="https://example.org/thumb.jpg" type="image/jpeg"/>
  </item>
</channel></rss>`

const jsonFixture = `{"items":[
  {"id":"j1","title":"Veo 3 trailer","url":"https://aivideo.example/j1","thumbnail_url":"https://aivideo.example/j1.jpg","description":"Made with Google Veo 3","published":"2026-09-09","tags":["AI-Series","4K"]},
  {"id":"","title":"","url":"https://aivideo.example/skip"}
]}`

func TestParseFeedFormats(t *testing.T) {
	entries, err := ParseFeed([]byte(atomFixture), "Sci-Fi")
	if err != nil {
		t.Fatalf("Atom: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("atom entries = %d, want 2", len(entries))
	}
	first := entries[0]
	if first.ID != "abc123" || first.Title == "" || first.URL != "https://www.youtube.com/watch?v=abc123" || !strings.Contains(first.ThumbnailURL, "ytimg") {
		t.Fatalf("unexpected atom entry: %+v", first)
	}
	if len(first.EngineTags) != 1 || first.EngineTags[0] != "Sora" {
		t.Fatalf("engine tags = %v, want [Sora]", first.EngineTags)
	}
	if len(entries[1].EngineTags) != 1 || entries[1].EngineTags[0] != "Kling" {
		t.Fatalf("second entry tags = %v", entries[1].EngineTags)
	}

	rssEntries, err := ParseFeed([]byte(rssFixture))
	if err != nil || len(rssEntries) != 1 {
		t.Fatalf("RSS: %v, %v", rssEntries, err)
	}
	if rssEntries[0].ID != "runway-1" || rssEntries[0].ThumbnailURL != "https://example.org/thumb.jpg" || len(rssEntries[0].EngineTags) != 1 || rssEntries[0].EngineTags[0] != "Runway" {
		t.Fatalf("unexpected RSS entry: %+v", rssEntries[0])
	}

	jsonEntries, err := ParseFeed([]byte(jsonFixture))
	if err != nil || len(jsonEntries) != 1 {
		t.Fatalf("JSON: %v, %v", jsonEntries, err)
	}
	if jsonEntries[0].ID != "j1" || len(jsonEntries[0].EngineTags) != 1 || jsonEntries[0].EngineTags[0] != "Veo" {
		t.Fatalf("unexpected JSON entry: %+v", jsonEntries[0])
	}

	if _, err := ParseFeed([]byte("not a feed")); err == nil {
		t.Fatal("garbage feed must fail")
	}
	if _, err := ParseFeed([]byte("")); err == nil {
		t.Fatal("empty feed must fail")
	}
}

func TestCuratedIndependentJSONFeedRepositoryFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "feeds", "ai_independent.json"))
	if err != nil {
		t.Fatalf("read curated feed: %v", err)
	}
	entries, err := ParseFeed(raw, "Independent", "4K")
	if err != nil {
		t.Fatalf("parse curated feed: %v", err)
	}
	if len(entries) < 8 {
		t.Fatalf("curated feed entries = %d, want >= 8", len(entries))
	}
	for _, entry := range entries {
		if entry.Title == "" || entry.URL == "" || entry.ThumbnailURL == "" || !strings.HasPrefix(entry.URL, "https://archive.org/details/") {
			t.Fatalf("invalid curated entry: %+v", entry)
		}
	}
}

func TestParseRSSDescriptionImageAndJSONFeed10(t *testing.T) {
	rss := `<?xml version="1.0"?><rss version="2.0"><channel><title>Archive</title>
	  <item><title>AI Film</title><link>https://archive.org/details/ai-film</link>
	  <guid>ai-film</guid><pubDate>Mon, 01 Dec 2026 10:00:00 GMT</pubDate>
	  <description>&lt;img src="https://archive.org/services/img/ai-film"/&gt;&lt;p&gt;Made with Runway Gen-3&lt;/p&gt;</description>
	  </item></channel></rss>`
	entries, err := ParseFeed([]byte(rss))
	if err != nil || len(entries) != 1 {
		t.Fatalf("RSS image fallback: %v, %v", entries, err)
	}
	if entries[0].ThumbnailURL != "https://archive.org/services/img/ai-film" {
		t.Fatalf("rss thumbnail = %q", entries[0].ThumbnailURL)
	}
	if len(entries[0].EngineTags) != 1 || entries[0].EngineTags[0] != "Runway" {
		t.Fatalf("rss engine tags = %v", entries[0].EngineTags)
	}

	jsonFeed := `{
	  "version": "https://jsonfeed.org/version/1.1",
	  "title": "AI Creators",
	  "items": [
	    {
	      "id": "https://aivideo.example/w/1",
	      "url": "https://aivideo.example/w/1",
	      "title": "Kling 3 short film",
	      "summary": "A short made with Kling",
	      "image": "https://aivideo.example/images/1.jpg",
	      "date_published": "2026-12-20T10:00:00Z",
	      "tags": ["AI", "Sci-Fi"]
	    },
	    {
	      "id": "https://aivideo.example/w/2",
	      "title": "Attachment poster film",
	      "content_text": "Made with Sora",
	      "date_modified": "2026-12-21T10:00:00Z",
	      "attachments": [
	        {"url": "https://aivideo.example/images/2.jpg", "mime_type": "image/jpeg"}
	      ]
	    }
	  ]
	}`
	jsonEntries, err := ParseFeed([]byte(jsonFeed))
	if err != nil || len(jsonEntries) != 2 {
		t.Fatalf("JSON Feed 1.1: %v, %v", jsonEntries, err)
	}
	first := jsonEntries[0]
	if first.ThumbnailURL != "https://aivideo.example/images/1.jpg" || first.Description != "A short made with Kling" || first.Published != "2026-12-20T10:00:00Z" {
		t.Fatalf("standard JSON Feed fields not mapped: %+v", first)
	}
	if len(first.EngineTags) != 1 || first.EngineTags[0] != "Kling" {
		t.Fatalf("json engine tags = %v", first.EngineTags)
	}
	second := jsonEntries[1]
	if second.URL != "" || second.ThumbnailURL != "https://aivideo.example/images/2.jpg" || second.Published != "2026-12-21T10:00:00Z" || second.Description != "Made with Sora" {
		t.Fatalf("attachment/date_modified mapping: %+v", second)
	}
	if len(second.EngineTags) != 1 || second.EngineTags[0] != "Sora" {
		t.Fatalf("second json engine tags = %v", second.EngineTags)
	}
}

func TestParseJSONFeedRejectsNonHTTPURLs(t *testing.T) {
	raw := `{"items":[
	  {"id":"x","title":"Bad scheme","url":"javascript:alert(1)","thumbnail_url":"data:image/png;base64,AA","image":"https://ok.example/img.jpg"},
	  {"id":"y","title":"Bad thumb","url":"file:///etc/passwd","thumbnail_url":"javascript:x"}
	]}`
	entries, err := ParseFeed([]byte(raw))
	if err != nil || len(entries) != 2 {
		t.Fatalf("ParseFeed: %v, %v", entries, err)
	}
	if entries[0].URL != "" || entries[0].ThumbnailURL != "https://ok.example/img.jpg" {
		t.Fatalf("non-HTTP URL/thumbnail must not leak, fallback image expected: %+v", entries[0])
	}
	if entries[1].URL != "" || entries[1].ThumbnailURL != "" {
		t.Fatalf("non-HTTP URL/thumbnail accepted: %+v", entries[1])
	}
}

func TestDetectEngineTagsMultiple(t *testing.T) {
	tags := DetectEngineTags("Sora meets Runway Gen-3 and Kling, plus Veo 3", "random text")
	if strings.Join(tags, ",") != "Sora,Runway,Kling,Veo" {
		t.Fatalf("tags = %v", tags)
	}
	if tags := DetectEngineTags("sorasaurus klingon"); len(tags) != 0 {
		t.Fatalf("substring false positives: %v", tags)
	}
}

func TestProviderSkipsPlaceholdersAndSearches(t *testing.T) {
	var placeholderRequested atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/atom.xml":
			_, _ = w.Write([]byte(atomFixture))
		case "/feed.json":
			_, _ = w.Write([]byte(jsonFixture))
		default:
			placeholderRequested.Store(true)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	feeds := []manifest.AIFeed{
		{ID: "atom", Name: "Atom", Type: "youtube_channel_rss", Enabled: true, URL: server.URL + "/atom.xml", Tags: []string{"Sci-Fi"}},
		{ID: "json", Name: "JSON", Type: "json_feed", Enabled: true, URL: server.URL + "/feed.json"},
		{ID: "placeholder", Name: "Placeholder", Type: "json_feed", Enabled: true, URL: "REPLACE_WITH_CUSTOM_JSON_FEED"},
		{ID: "disabled", Name: "Disabled", Type: "rss", Enabled: false, URL: server.URL + "/disabled.xml"},
	}
	provider := NewProvider(feeds, func(string) *http.Client { return server.Client() }, nil)
	if provider.ActiveFeeds() != 2 {
		t.Fatalf("active feeds = %d, want 2", provider.ActiveFeeds())
	}
	if placeholderRequested.Load() {
		t.Fatal("placeholder feed must never be requested")
	}

	cards, err := provider.Search(context.Background(), "sora", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 || cards[0].MediaType != "ai_series" || cards[0].Year != 2026 || len(cards[0].AIEngineTags) != 1 || cards[0].AIEngineTags[0] != "Sora" {
		t.Fatalf("unexpected search cards: %+v", cards)
	}
	if !strings.HasPrefix(cards[0].ID, "ai:atom:") {
		t.Fatalf("card id = %q", cards[0].ID)
	}

	shelves, err := provider.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 || shelves[0].ID != "ai_series" || len(shelves[0].Items) != 3 {
		t.Fatalf("unexpected shelves: %+v", shelves)
	}
	other, err := provider.Home(context.Background(), "movies")
	if err != nil || len(other) != 0 {
		t.Fatalf("other category must be empty: %+v, %v", other, err)
	}

	// A provider without active feeds fails honestly.
	empty := NewProvider(feeds[2:], func(string) *http.Client { return server.Client() }, nil)
	if _, err := empty.Search(context.Background(), "x", 5); err == nil {
		t.Fatal("provider without active feeds must fail")
	}
}

func TestProviderPartialFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.json" {
			_, _ = w.Write([]byte(jsonFixture))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	provider := NewProvider([]manifest.AIFeed{
		{ID: "bad", Enabled: true, URL: server.URL + "/bad.xml"},
		{ID: "ok", Enabled: true, URL: server.URL + "/ok.json"},
	}, func(string) *http.Client { return server.Client() }, nil)
	cards, err := provider.Search(context.Background(), "veo", 10)
	if err != nil || len(cards) != 1 {
		t.Fatalf("partial failure must still return results: %+v, %v", cards, err)
	}
}
