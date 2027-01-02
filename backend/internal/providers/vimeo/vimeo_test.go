package vimeo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func vimeoTestOptions(serverURL string) Options {
	return Options{
		ID:                "vimeo_staff_picks",
		BaseURL:           serverURL + "/channels/staffpicks/videos/rss",
		PlayerBaseURL:     "https://player.vimeo.com/",
		ShelfTitle:        "Vimeo Staff Picks",
		SourceURLTemplate: "https://vimeo.com/{video_id}",
	}
}

const vimeoRSSFixture = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/" xml:lang="en-US">
<channel>
<title>Vimeo / Vimeo Staff Picks</title>
<link>https://vimeo.com/channels/staffpicks/videos</link>
<item><title>Phantasmagoric</title><pubDate>Fri, 01 Jan 2027 14:49:29 -0500</pubDate><link>https://vimeo.com/channels/staffpicks/1245187922</link><description>Phantasmagoric is a visually immersive short film &amp;hellip;</description><guid isPermaLink="false">tag:vimeo,2027-01-01:clip1245187922</guid><media:content medium="video" duration="143"><media:player url="https://player.vimeo.com/video/1245187922?h=deb869529d"/><media:credit role="author" scheme="urn:ebu">lilfuchs</media:credit><media:thumbnail height="540" width="960" url="https://i.vimeocdn.com/video/2225652715-d_960?region=us"/><media:title>Phantasmagoric</media:title></media:content></item>
<item><title>Hidden In Pieces - A Yeah Yeah Yeahs concert film</title><pubDate>Wed, 30 Dec 2026 11:06:26 -0500</pubDate><link>https://vimeo.com/channels/staffpicks/1170851093</link><description>&lt;p&gt;Concert &lt;b&gt;film&lt;/b&gt; from the Orpheum&lt;/p&gt;</description><guid isPermaLink="false">tag:vimeo,2026-12-30:clip1170851093</guid><media:content medium="video" duration="1297"><media:player url="https://player.vimeo.com/video/1170851093?h=ca24f2e581"/><media:thumbnail height="540" width="960" url="https://i.vimeocdn.com/video/2130148110-d_960?region=us"/></media:content></item>
<item><title>Phantasmagoric duplicate</title><link>https://vimeo.com/channels/staffpicks/1245187922</link><description>duplicate</description><guid>tag:vimeo,2027-01-01:clip1245187922</guid></item>
<item><title>Broken thumbnail</title><pubDate>Mon, 28 Dec 2026 10:00:00 -0500</pubDate><link>https://vimeo.com/channels/staffpicks/555</link><description>No thumb</description><guid>tag:vimeo,2026-12-28:clip555</guid><media:content medium="video"><media:thumbnail url="javascript:alert(1)"/></media:content></item>
<item><title>No identifier</title><link>https://vimeo.com/channels/staffpicks</link><description>Broken</description><guid>tag:vimeo,2026-12-27:unknown</guid></item>
<item><title>No link item</title><pubDate>2026-12-26T12:00:00Z</pubDate><description>Fallback link</description><guid>tag:vimeo,2026-12-26:clip777</guid><media:content medium="video"><media:thumbnail url="https://i.vimeocdn.com/video/777.jpg"/></media:content></item>
</channel>
</rss>`

func TestVimeoProviderSearchAndHome(t *testing.T) {
	var gotUA, gotAccept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/channels/staffpicks/videos/rss" {
			http.NotFound(w, r)
			return
		}
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = w.Write([]byte(vimeoRSSFixture))
	}))
	defer server.Close()

	client := New(vimeoTestOptions(server.URL))
	client.http = server.Client()
	if got := client.PlayerBaseURL(); got != "https://player.vimeo.com" {
		t.Fatalf("PlayerBaseURL = %q", got)
	}
	cards, err := client.Search(context.Background(), "concert film", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1: %+v", len(cards), cards)
	}
	card := cards[0]
	if card.ID != "vimeo:1170851093" || card.MediaType != "clip" || card.Category != "clips" {
		t.Fatalf("unexpected card identity: %+v", card)
	}
	if card.Title != "Hidden In Pieces - A Yeah Yeah Yeahs concert film" || card.Year != 2026 {
		t.Fatalf("unexpected title/year: %+v", card)
	}
	if card.Overview != "Concert film from the Orpheum" {
		t.Fatalf("overview = %q", card.Overview)
	}
	if card.PosterURL != "https://i.vimeocdn.com/video/2130148110-d_960?region=us" {
		t.Fatalf("poster = %q", card.PosterURL)
	}
	if card.SourceURL != "https://vimeo.com/1170851093" {
		t.Fatalf("source url = %q", card.SourceURL)
	}
	if gotUA != userAgent || !strings.Contains(gotAccept, "application/rss+xml") {
		t.Fatalf("headers = ua=%q accept=%q", gotUA, gotAccept)
	}

	// entity decoding and year from RFC1123Z pubDate
	cards, err = client.Search(context.Background(), "phantasmagoric", 10)
	if err != nil || len(cards) != 1 {
		t.Fatalf("phrase search = %+v, %v", cards, err)
	}
	if cards[0].ID != "vimeo:1245187922" || cards[0].Year != 2027 {
		t.Fatalf("unexpected phrase card: %+v", cards[0])
	}
	if cards[0].Overview != "Phantasmagoric is a visually immersive short film …" {
		t.Fatalf("overview = %q", cards[0].Overview)
	}

	// limit
	limited, err := client.Search(context.Background(), "film", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited = %+v, %v", limited, err)
	}
	if empty, err := client.Search(context.Background(), "zzzz-not-found", 10); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty search = %#v, %v", empty, err)
	}

	// Home: own shelf + shared gallery shelf.
	shelves, err := client.Home(context.Background(), "clips")
	if err != nil || len(shelves) != 2 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves[0].ID != "vimeo_staff_picks" || shelves[0].Title != "Vimeo Staff Picks" || len(shelves[0].Items) != 4 {
		t.Fatalf("unexpected own shelf: %+v", shelves[0])
	}
	if shelves[1].ID != "all_sources" || len(shelves[1].Items) != 4 {
		t.Fatalf("unexpected gallery shelf: %+v", shelves[1])
	}
	broken := shelves[0].Items[2]
	if broken.ID != "vimeo:555" || broken.PosterURL != "" {
		t.Fatalf("unexpected broken-thumb card: %+v", broken)
	}
	if shelves, err := client.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}
	if shelves, err := client.Home(context.Background(), ""); err != nil || len(shelves) != 2 {
		t.Fatalf("all-category Home = %+v, %v", shelves, err)
	}
}

func TestVimeoProviderAtomAndSourceFallbacks(t *testing.T) {
	atom := `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/">
<title>Vimeo Staff Picks</title>
<entry>
<title>Atom Clip</title>
<link rel="alternate" type="text/html" href="https://vimeo.com/42"/>
<link rel="enclosure" href="https://vimeo.com/42/attachment"/>
<id>tag:vimeo,2026-01-01:clip42</id>
<published>2026-01-01T00:00:00Z</published>
<summary>Atom summary</summary>
<media:thumbnail url="https://i.vimeocdn.com/atom.jpg"/>
<media:player url="https://player.vimeo.com/video/42"/>
</entry>
</feed>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = w.Write([]byte(atom))
	}))
	defer server.Close()

	client := New(Options{ID: "vimeo", BaseURL: server.URL + "/feed.xml"})
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "atom", 5)
	if err != nil || len(cards) != 1 {
		t.Fatalf("atom search = %+v, %v", cards, err)
	}
	card := cards[0]
	if card.ID != "vimeo:42" || card.Title != "Atom Clip" || card.Year != 2026 || card.Overview != "Atom summary" {
		t.Fatalf("unexpected atom card: %+v", card)
	}
	if card.PosterURL != "https://i.vimeocdn.com/atom.jpg" || card.SourceURL != "https://vimeo.com/42" {
		t.Fatalf("unexpected atom urls: %+v", card)
	}

	// RSS items without link use the feed origin as page URL fallback.
	rssServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(vimeoRSSFixture))
	}))
	defer rssServer.Close()
	fallback := New(Options{ID: "vimeo", BaseURL: rssServer.URL + "/rss"})
	fallback.http = rssServer.Client()
	cards, err = fallback.Search(context.Background(), "no link", 5)
	if err != nil || len(cards) != 1 {
		t.Fatalf("fallback search = %+v, %v", cards, err)
	}
	if cards[0].ID != "vimeo:777" || cards[0].SourceURL != rssServer.URL+"/777" {
		t.Fatalf("unexpected fallback card: %+v", cards[0])
	}
	if fallback.ID() != "vimeo" || fallback.shelfTitle != "Vimeo Staff Picks" || len(fallback.Categories()) != 1 || fallback.Categories()[0] != "clips" {
		t.Fatalf("defaults wrong: id=%q shelf=%q cat=%v", fallback.ID(), fallback.shelfTitle, fallback.Categories())
	}
}

func TestVimeoProviderErrorsAndLimits(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>Empty</title></channel></rss>`))
	}))
	defer empty.Close()
	client := New(vimeoTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "film", 5)
	if err != nil || len(cards) != 0 || cards == nil {
		t.Fatalf("empty feed = %#v, %v", cards, err)
	}
	if shelves, err := client.Home(context.Background(), "clips"); err != nil || len(shelves) != 0 {
		t.Fatalf("empty Home = %+v, %v", shelves, err)
	}

	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<rss><channel><item><title>broken`))
	}))
	defer malformed.Close()
	client = New(vimeoTestOptions(malformed.URL))
	client.http = malformed.Client()
	if _, err := client.Search(context.Background(), "film", 5); err == nil || !strings.Contains(err.Error(), "разбор фида") {
		t.Fatalf("malformed error = %v", err)
	}

	blank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer blank.Close()
	client = New(vimeoTestOptions(blank.URL))
	client.http = blank.Client()
	if _, err := client.Search(context.Background(), "film", 5); err == nil || !strings.Contains(err.Error(), "пустой ответ") {
		t.Fatalf("blank error = %v", err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client = New(vimeoTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "film", 5); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := client.Home(context.Background(), "clips"); err == nil {
		t.Fatal("Home 500 must fail")
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer notFound.Close()
	client = New(vimeoTestOptions(notFound.URL))
	client.http = notFound.Client()
	if _, err := client.Search(context.Background(), "film", 5); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404 error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1<<20)
		for i := 0; i <= maxBodyBytes/(1<<20); i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer oversized.Close()
	client = New(vimeoTestOptions(oversized.URL))
	client.http = oversized.Client()
	if _, err := client.Search(context.Background(), "film", 5); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(vimeoTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "film", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "film", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(vimeoTestOptions(empty.URL)).Search(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := New(Options{}).Home(context.Background(), "clips"); err == nil {
		t.Fatal("Home without base_url must fail")
	}
}
