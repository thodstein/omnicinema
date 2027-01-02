package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const directAnilibertySearchFixture = `[
 {"id":413,"type":{"value":"TV","description":"ТВ"},"year":2007,"name":{"main":"Наруто Ураганные хроники","english":"Naruto: Shippuuden"},"alias":"naruto-shippuuden-naruto-uragannye-khroniki"},
 {"id":3996,"type":{"value":"TV","description":"ТВ"},"year":2017,"name":{"main":"Боруто: Новое поколение Наруто","english":"Boruto: Naruto Next Generations"},"alias":"boruto-naruto-next-generations"}
]`

const directAnilibertyTorrents413Fixture = `[
 {"id":6892,"hash":"5bc94db3566c3934bff688fd3b7a861c4ac1c862","size":52787876553,"type":{"value":"HDTVRip","description":"HDTVRip"},"label":"Naruto- Shippuuden - AniLiberty.TOP [HDTVRip 720p][AVC][370-500]","magnet":"magnet:?xt=urn:btih:5bc94db3566c3934bff688fd3b7a861c4ac1c862&dn=Naruto-+Shippuuden+-+AniLiberty.TOP+%5BHDTVRip+720p%5D%5BAVC%5D%5B370-500%5D&xl=52787876553&tr=http://tr.libria.fun:2710/announce&tr=http://retracker.local/announce","seeders":8,"leechers":0,"quality":{"value":"720p","description":"720p"},"created_at":"2019-05-01T17:53:00+00:00","updated_at":"2019-05-01T17:53:00+00:00","release":{"id":413,"type":{"value":"TV","description":"ТВ"},"year":2007,"name":{"main":"Наруто Ураганные хроники","english":"Naruto: Shippuuden"}}},
 {"id":6893,"hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","size":1000,"type":{"value":"WEB-DL","description":"WEB-DL"},"label":"","magnet":"","seeders":-5,"leechers":3,"quality":{"value":"1080p","description":"1080p"},"created_at":"2020-01-02 03:04:05","updated_at":"2020-01-02 03:04:05","release":{"id":413,"type":{"value":"MOVIE","description":"Фильм"},"year":2020,"name":{"main":"Тестовый фильм","english":"Test Movie"}}},
 {"id":6894,"hash":"5BC94DB3566C3934BFF688FD3B7A861C4AC1C862","size":1,"type":{"value":"HDTVRip"},"label":"duplicate","magnet":"magnet:?xt=urn:btih:5bc94db3566c3934bff688fd3b7a861c4ac1c862","seeders":99,"leechers":0,"created_at":"2019-05-01T17:53:00+00:00"}
]`

const directAnilibertySearchPartialFixture = `[
 {"id":413,"type":{"value":"TV"},"year":2007,"name":{"main":"Наруто Ураганные хроники","english":"Naruto: Shippuuden"},"alias":"naruto"},
 {"id":5000,"type":{"value":"TV"},"year":2026,"name":{"main":"Падающий релиз"},"alias":"falling"}
]`

func TestDirectAnilibertySearch(t *testing.T) {
	var gotQuery, gotAccept string
	var torrentsCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/app/search/releases":
			gotQuery = r.URL.Query().Get("query")
			gotAccept = r.Header.Get("Accept")
			switch gotQuery {
			case "наруто":
				_, _ = w.Write([]byte(directAnilibertySearchFixture))
			case "partial":
				_, _ = w.Write([]byte(directAnilibertySearchPartialFixture))
			case "empty":
				_, _ = w.Write([]byte(`[]`))
			case "allfail":
				_, _ = w.Write([]byte(`[{"id":5000,"type":{"value":"TV"},"name":{"main":"Падающий релиз"}}]`))
			case "err":
				w.WriteHeader(http.StatusInternalServerError)
			case "badjson":
				_, _ = w.Write([]byte(`{"data":[]`))
			case "wrongshape":
				_, _ = w.Write([]byte(`{"error":"bad"}`))
			case "huge":
				_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
			case "slow":
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/api/v1/anime/torrents/release/413":
			torrentsCalls.Add(1)
			_, _ = w.Write([]byte(directAnilibertyTorrents413Fixture))
		case "/api/v1/anime/torrents/release/3996":
			torrentsCalls.Add(1)
			_, _ = w.Write([]byte(`[]`))
		case "/api/v1/anime/torrents/release/5000":
			torrentsCalls.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("aniliberty", server.URL, "direct_aniliberty", server.Client())
	results, err := searcher.Search(context.Background(), "  наруто ")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery != "наруто" || !strings.Contains(gotAccept, "application/json") {
		t.Fatalf("search request: query=%q accept=%q", gotQuery, gotAccept)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2 (duplicate skipped): %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Naruto- Shippuuden - AniLiberty.TOP [HDTVRip 720p][AVC][370-500]" ||
		first.InfoHash != "5bc94db3566c3934bff688fd3b7a861c4ac1c862" ||
		!strings.HasPrefix(first.MagnetURI, "magnet:?xt=urn:btih:5bc94db3566c3934bff688fd3b7a861c4ac1c862&dn=") ||
		first.SizeBytes != 52787876553 || first.Seeders != 8 || first.Category != "TV" ||
		first.PublishDate != "2019-05-01T17:53:00Z" || first.Tracker != "AniLiberty" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Title != "Тестовый фильм WEB-DL 1080p" ||
		second.InfoHash != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" ||
		second.MagnetURI != "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" ||
		second.SizeBytes != 1000 || second.Seeders != 0 || second.Category != "Movies" ||
		second.PublishDate != "2020-01-02T03:04:05Z" {
		t.Fatalf("unexpected second result: %+v", second)
	}

	partial, err := searcher.Search(context.Background(), "partial")
	if err != nil || len(partial) != 2 {
		t.Fatalf("partial failure must keep successful release: %+v, %v", partial, err)
	}
	empty, err := searcher.Search(context.Background(), "empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty search must be success: %+v, %v", empty, err)
	}
	before := torrentsCalls.Load()
	if emptyAgain, err := searcher.Search(context.Background(), "empty"); err != nil || len(emptyAgain) != 0 || torrentsCalls.Load() != before {
		t.Fatalf("empty search must not request torrents: calls %d -> %d, err=%v", before, torrentsCalls.Load(), err)
	}
	if _, err := searcher.Search(context.Background(), "allfail"); err == nil || !strings.Contains(err.Error(), "раздачи релизов") {
		t.Fatalf("all releases failure error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "err"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "badjson"); err == nil || !strings.Contains(err.Error(), "AniLiberty") {
		t.Fatalf("malformed JSON error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "wrongshape"); err == nil {
		t.Fatal("wrong shape response must fail to decode")
	}
	if _, err := searcher.Search(context.Background(), "huge"); err == nil || !strings.Contains(err.Error(), "лимит") {
		t.Fatalf("oversized error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := searcher.Search(ctx, "slow"); err == nil {
		t.Fatal("timeout must fail")
	}
}

func TestDirectAnilibertyCategory(t *testing.T) {
	cases := map[string]string{
		"MOVIE":   "Movies",
		"TV":      "TV",
		"WEB":     "TV",
		"DORAMA":  "Dorama",
		"OVA":     "Anime",
		"ONA":     "Anime",
		"SPECIAL": "Anime",
		"":        "",
		"other":   "",
	}
	for raw, want := range cases {
		if got := directAnilibertyCategory(raw); got != want {
			t.Fatalf("directAnilibertyCategory(%q) = %q, want %q", raw, got, want)
		}
	}
}
