package mediafeeds

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

func TestMediaFeedsSearchHomeAndOEmbed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			_, _ = io.WriteString(w, `<?xml version="1.0"?><rss><channel>
				<item><title>Live Concert 2026</title><link>`+serverURL(r)+`/watch/1</link><guid>yt:1</guid><pubDate>Sat, 27 Dec 2026 10:00:00 +0000</pubDate><description>Full show</description></item>
				<item><title>Acoustic Session</title><link>`+serverURL(r)+`/watch/2</link><guid>yt:2</guid><pubDate>Fri, 26 Dec 2026 10:00:00 +0000</pubDate><enclosure url="https://img.example/2.jpg"/></item>
			</channel></rss>`)
		case "/oembed":
			if strings.Contains(r.URL.Query().Get("url"), "/watch/2") {
				t.Errorf("oEmbed must not be called for entries that already have title and thumbnail")
			}
			if r.URL.Query().Get("format") != "json" || !strings.Contains(r.URL.Query().Get("url"), "/watch/") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"title":"Live Concert 2026","author_name":"Music Channel","provider_name":"VideoHost","thumbnail_url":"https://img.example/1.jpg"}`)
		case "/json":
			_, _ = io.WriteString(w, `{"items":[{"id":"clip-1","title":"Music Clip","url":"`+serverURL(r)+`/watch/3","thumbnail_url":"https://img.example/3.jpg","published":"2026-12-25"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	feeds := []manifest.AIFeed{
		{ID: "concerts_rss", Name: "Concerts", Type: "rss", Enabled: true, URL: server.URL + "/rss",
			OEmbedURL: server.URL + "/oembed?url={url}&format=json"},
		{ID: "clips_json", Name: "Clips", Type: "json_feed", Enabled: true, URL: server.URL + "/json"},
		{ID: "placeholder", Name: "Placeholder", Type: "rss", Enabled: true, URL: "REPLACE_WITH_FEED"},
		{ID: "disabled", Name: "Disabled", Type: "rss", Enabled: false, URL: server.URL + "/missing"},
	}
	provider := NewProvider(Options{ID: "media_concerts", Category: "concerts", MediaType: "concert", ShelfID: "concerts", ShelfTitle: "Концерты", Feeds: feeds, ClientFor: func(string) *http.Client { return server.Client() }, AllowPrivateOEmbed: true})
	if provider.ID() != "media_concerts" || provider.ActiveFeeds() != 2 {
		t.Fatalf("provider metadata wrong: id=%q feeds=%d", provider.ID(), provider.ActiveFeeds())
	}
	cards, err := provider.Search(context.Background(), "concert", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("search cards = %d: %+v", len(cards), cards)
	}
	card := cards[0]
	if card.ID != "feeds:concerts:concerts_rss:yt:1" || card.MediaType != "concert" || card.Category != "concerts" ||
		card.Title != "Live Concert 2026" || card.Year != 2026 ||
		card.PosterURL != "https://img.example/1.jpg" || card.SourceURL != server.URL+"/watch/1" {
		t.Fatalf("unexpected search card: %+v", card)
	}
	shelves, err := provider.Home(context.Background(), "concerts")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 || shelves[0].ID != "concerts" || shelves[0].Title != "Концерты" || len(shelves[0].Items) != 3 {
		t.Fatalf("unexpected shelves: %+v", shelves)
	}
	// Existing thumbnail must not be overwritten by oEmbed; JSON feed also works.
	for _, item := range shelves[0].Items {
		if item.Title == "Acoustic Session" && item.PosterURL != "https://img.example/2.jpg" {
			t.Fatalf("existing thumbnail overwritten: %+v", item)
		}
	}
	if other, err := provider.Home(context.Background(), "movies"); err != nil || other != nil {
		t.Fatalf("wrong category Home must be nil: %+v, %v", other, err)
	}
}

func TestMediaFeedsPartialFailureAndPlaceholders(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"1","title":"Clip","url":"https://video.example/1"}]}`)
	}))
	defer good.Close()
	provider := NewProvider(Options{
		Category: "clips", MediaType: "clip", ShelfTitle: "Клипы",
		Feeds: []manifest.AIFeed{
			{ID: "ok", Enabled: true, URL: good.URL},
			{ID: "bad", Enabled: true, URL: good.URL + "/404"},
			{ID: "placeholder", Enabled: true, URL: "REPLACE_WITH_CUSTOM"},
		},
		ClientFor: func(string) *http.Client { return good.Client() },
	})
	cards, err := provider.Search(context.Background(), "", 10)
	if err != nil || len(cards) != 1 || cards[0].Category != "clips" {
		t.Fatalf("partial failure must return available cards: %+v, %v", cards, err)
	}
	if provider.ActiveFeeds() != 2 {
		t.Fatalf("placeholder must be skipped, active=%d", provider.ActiveFeeds())
	}
	empty := NewProvider(Options{Category: "clips", Feeds: []manifest.AIFeed{{ID: "p", Enabled: true, URL: "REPLACE_WITH_X"}}})
	if _, err := empty.Home(context.Background(), "clips"); err == nil {
		t.Fatal("no active feeds must return an error")
	}
}

func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
