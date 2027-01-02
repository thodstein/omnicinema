package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const bt4gTestFeed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>BT4G - Search RSS for Матрица</title>
<item>
<title>Матрица - The Matrix (1999)[Open Matte] 4K.mkv</title>
<link>magnet:?xt=urn:btih:EB28447C995A7251166BE82A4BD6FA1ED3DCA13C&amp;dn=%D0%9C%D0%B0%D1%82%D1%80%D0%B8%D1%86%D0%B0&amp;tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce</link>
<guid isPermaLink="true">https://bt4gprx.com/magnet/haam77ceG19kEiBW5Xysjz9mXosGUbyiA</guid>
<pubDate>Fri,1 Jan 2027 19:17:39 -0000</pubDate>
<description><![CDATA[Матрица - The Matrix (1999)[Open Matte] 4K.mkv<br>11.74GB<br>Movie<br>eb28447c995a7251166be82a4bd6fa1ed3dca13c]]></description>
</item>
<item>
<title>Matrix Reloaded 1080p</title>
<link>https://bt4gprx.com/magnet/not-a-magnet</link>
<enclosure url="magnet:?xt=urn:btih:779b017276034d2dd7d40d99b9b402fd467edb8b&amp;dn=Matrix" type="application/x-bittorrent" length="0"/>
<pubDate>Wed, 23 Dec 2026 10:03:07 -0000</pubDate>
<description><![CDATA[Matrix Reloaded 1080p<br>994.64MB<br>Movie<br>ca7779ba08b9e2dda9fa8e218edee33f72a89c70]]></description>
</item>
<item>
<title>Matrix Description Magnet</title>
<link>https://bt4gprx.com/magnet/page-not-magnet</link>
<description><![CDATA[Matrix Description Magnet<br>2.5GiB<br>Other<br>see magnet:?xt=urn:btih:1111111111111111111111111111111111111111&amp;dn=Desc here]]></description>
</item>
<item>
<title>Matrix Hash Only</title>
<description><![CDATA[Matrix Hash Only<br>512 KB<br>Other<br>2222222222222222222222222222222222222222]]></description>
</item>
<item>
<title>Broken Matrix</title>
<description><![CDATA[Broken Matrix<br>1GB<br>Movie<br>not-a-hash]]></description>
</item>
<item>
<title>Duplicate Matrix</title>
<link>magnet:?xt=urn:btih:eb28447c995a7251166be82a4bd6fa1ed3dca13c</link>
<description><![CDATA[Duplicate Matrix<br>1GB<br>Movie<br>eb28447c995a7251166be82a4bd6fa1ed3dca13c]]></description>
</item>
<item>
<title>Adult Matrix sxyprn.porn</title>
<link>magnet:?xt=urn:btih:4444444444444444444444444444444444444444</link>
<description><![CDATA[Adult Matrix sxyprn.porn<br>366.05MB<br>Movie<br>4444444444444444444444444444444444444444]]></description>
</item>
</channel></rss>`

func TestBT4GSearch(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	var gotRawQuery string
	var gotAccept, gotUserAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		gotRawQuery = r.URL.RawQuery
		gotAccept = r.Header.Get("Accept")
		gotUserAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(bt4gTestFeed))
	}))
	defer server.Close()

	client := NewBT4G(server.URL+"/", "bt4g_custom", server.Client())
	if client.ID() != "bt4g_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "Матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/search" {
		t.Fatalf("path = %q, want /search", gotPath)
	}
	if gotQuery.Get("q") != "Матрица" || gotQuery.Get("page") != "rss" {
		t.Fatalf("query = %v", gotQuery)
	}
	wantRaw := (url.Values{"q": {"Матрица"}, "page": {"rss"}}).Encode()
	if gotRawQuery != wantRaw {
		t.Fatalf("raw query = %q, want %q", gotRawQuery, wantRaw)
	}
	if !strings.Contains(gotAccept, "xml") || gotUserAgent != "OmniCinema-Hub/1.0" {
		t.Fatalf("headers: accept=%q ua=%q", gotAccept, gotUserAgent)
	}
	if len(results) != 4 {
		t.Fatalf("results = %d, want 4: %+v", len(results), results)
	}

	first := results[0]
	wantMagnet := "magnet:?xt=urn:btih:EB28447C995A7251166BE82A4BD6FA1ED3DCA13C&dn=%D0%9C%D0%B0%D1%82%D1%80%D0%B8%D1%86%D0%B0&tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce"
	if first.Title != "Матрица - The Matrix (1999)[Open Matte] 4K.mkv" ||
		first.MagnetURI != wantMagnet ||
		first.InfoHash != "eb28447c995a7251166be82a4bd6fa1ed3dca13c" ||
		first.SizeBytes != 11740000000 || first.Seeders != 0 ||
		first.Tracker != "BT4G" || first.Category != "Movie" ||
		first.PublishDate != "2027-01-01T19:17:39Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}

	second := results[1]
	if second.Title != "Matrix Reloaded 1080p" ||
		second.MagnetURI != "magnet:?xt=urn:btih:779b017276034d2dd7d40d99b9b402fd467edb8b&dn=Matrix" ||
		second.InfoHash != "779b017276034d2dd7d40d99b9b402fd467edb8b" ||
		second.SizeBytes != 994640000 || second.Category != "Movie" ||
		second.PublishDate != "2026-12-23T10:03:07Z" {
		t.Fatalf("enclosure magnet result mismatch: %+v", second)
	}

	third := results[2]
	if third.Title != "Matrix Description Magnet" ||
		third.MagnetURI != "magnet:?xt=urn:btih:1111111111111111111111111111111111111111&dn=Desc" ||
		third.InfoHash != "1111111111111111111111111111111111111111" ||
		third.SizeBytes != 2684354560 || third.Category != "Other" {
		t.Fatalf("description magnet result mismatch: %+v", third)
	}

	fourth := results[3]
	if fourth.Title != "Matrix Hash Only" ||
		fourth.MagnetURI != "magnet:?xt=urn:btih:2222222222222222222222222222222222222222" ||
		fourth.InfoHash != "2222222222222222222222222222222222222222" ||
		fourth.SizeBytes != 512000 || fourth.Category != "Other" {
		t.Fatalf("hash-only result mismatch: %+v", fourth)
	}
}

func TestBT4GSizeParsing(t *testing.T) {
	sizeCases := []struct {
		raw  string
		want int64
	}{
		{"3.30MB", 3300000},
		{"1.16GB", 1160000000},
		{"512KB", 512000},
		{"1024 B", 1024},
		{"2,5GiB", 2684354560},
		{"1 TiB", 1099511627776},
		{"1.5TB", 1500000000000},
		{"12", 12},
		{"bad", 0},
		{"", 0},
		{"-5MB", 0},
	}
	for _, tc := range sizeCases {
		if got := bt4gParseSize(tc.raw); got != tc.want {
			t.Errorf("bt4gParseSize(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
	if got := bt4gSizeFromText("The.Matrix.1999.1080p.4.93GB.x264"); got != 4930000000 {
		t.Errorf("bt4gSizeFromText = %d, want 4930000000", got)
	}
	if got := bt4gSizeFromText("The Matrix 1999 1080p"); got != 0 {
		t.Errorf("bt4gSizeFromText without unit = %d, want 0", got)
	}
}

func TestBT4GParsePubDate(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"Fri,1 Jan 2027 19:17:39 -0000", "2027-01-01T19:17:39Z"},
		{"Wed, 23 Dec 2026 10:03:07 -0000", "2026-12-23T10:03:07Z"},
		{"not a date", "not a date"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := bt4gParsePubDate(tc.raw); got != tc.want {
			t.Errorf("bt4gParsePubDate(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestBT4GEmptyAndDefaultID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<rss version="2.0"><channel><title>BT4G</title></channel></rss>`))
	}))
	defer server.Close()
	client := NewBT4G(server.URL, "", server.Client())
	if client.ID() != "bt4g_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "nothing")
	if err != nil {
		t.Fatalf("empty RSS result must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0: %+v", len(results), results)
	}
}

func TestBT4GErrors(t *testing.T) {
	if _, err := NewBT4G("http://example.invalid", "id", nil).Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := NewBT4G("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url error = %v", err)
	}

	cases := []struct {
		name    string
		handler http.HandlerFunc
		wantErr string
	}{
		{
			name: "http-500",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantErr: "HTTP 500",
		},
		{
			name: "malformed-xml",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`<rss version="2.0"><channel><item>`))
			},
			wantErr: "BT4G",
		},
		{
			name: "wrong-root",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`<html><body>blocked</body></html>`))
			},
			wantErr: "BT4G",
		},
		{
			name: "oversized",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/rss+xml")
				_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
			},
			wantErr: "лимит",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			client := NewBT4G(server.URL, "bt4g_public", server.Client())
			_, err := client.Search(context.Background(), "matrix")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		client := NewBT4G(server.URL, "bt4g_public", server.Client())
		if _, err := client.Search(ctx, "matrix"); err == nil {
			t.Fatal("expected timeout error")
		}
	})
}

func TestLiveBT4G(t *testing.T) {
	base := torrentAggregatorLiveBase("OMNICINEMA_LIVE_BT4G_BASE", "https://bt4gprx.com")
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_BT4G_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := NewBT4G(base, "bt4g_public", &http.Client{Timeout: 20 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("BT4G live search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("BT4G live search returned 0 results")
	}
	first := results[0]
	if first.Title == "" || !strings.HasPrefix(strings.ToLower(first.MagnetURI), "magnet:?") || first.InfoHash == "" || first.Tracker != "BT4G" {
		t.Fatalf("BT4G live first result invalid: %+v", first)
	}
	t.Logf("BT4G live OK: %d results; first: title=%q hash=%s size=%d category=%q date=%s",
		len(results), first.Title, first.InfoHash, first.SizeBytes, first.Category, first.PublishDate)
}

// torrentAggregatorLiveBase resolves a live-test base URL env value: "1"
// selects the default public endpoint, any other non-empty value overrides it.
func torrentAggregatorLiveBase(envName, defaultURL string) string {
	value := strings.TrimSpace(os.Getenv(envName))
	if value == "" {
		return ""
	}
	if value == "1" {
		return defaultURL
	}
	return value
}
