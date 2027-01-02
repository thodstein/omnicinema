package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const eztvTestPage1 = `{"torrents_count":1115324,"limit":100,"page":1,"torrents":[
	{"id":1,"hash":"AEEF1EB5A5EAADDF552EFC2C565A8E51445CD1FB","filename":"Its.Florida.Man.S03E05.1080p.HEVC.x265-MeGusta[EZTVx.to].mkv","magnet_url":"magnet:?xt=urn:btih:aeef1eb5a5eaaddf552efc2c565a8e51445cd1fb&dn=Its.Florida.Man&tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce","title":"Its Florida Man S03E05 1080p HEVC x265-MeGusta EZTV","imdb_id":"33745056","season":"3","episode":"5","seeds":80,"peers":37,"date_released_unix":1798872137,"size_bytes":"441775584"},
	{"id":2,"hash":"2af605259c3ea0b452b3ec94e87c8894d77d699a","filename":"The.Great.Pottery.Throw.Down.S09E00.1080p.mkv","magnet_url":"","title":"The Great Pottery Throw Down S09E00 1080p EZTV","seeds":30,"peers":20,"size_bytes":694645843,"date_released_unix":0},
	{"id":3,"hash":"93943aeb9a8cb59f48100aaaa35fa9c76fcf2733","filename":"Its.Florida.Man.S03E05.720p.mkv","magnet_url":"magnet:?xt=urn:btih:93943aeb9a8cb59f48100aaaa35fa9c76fcf2733","title":"Its Florida Man S03E05 720p EZTV","seeds":41,"peers":37,"size_bytes":"295884699","date_released_unix":1798871656},
	{"id":4,"hash":"badhash","filename":"broken","magnet_url":"","title":"Its Florida Man broken","seeds":1,"size_bytes":"1"}
]}`

const eztvTestPage2 = `{"torrents_count":1115324,"limit":100,"page":2,"torrents":[
	{"id":5,"hash":"a5bdc35c070e43b9a304ca910746b37b5a189075","filename":"Crime.and.Punishment.in.America.S01E04.1080p.mkv","magnet_url":"","title":"Crime and Punishment in America S01E04 EZTV","seeds":12,"size_bytes":"295884699","date_released_unix":1798871656},
	{"id":6,"hash":"AEEF1EB5A5EAADDF552EFC2C565A8E51445CD1FB","filename":"dup","magnet_url":"magnet:?xt=urn:btih:aeef1eb5a5eaaddf552efc2c565a8e51445cd1fb","title":"Its Florida Man S03E05 duplicate","seeds":99,"size_bytes":"1"}
]}`

func TestEZTVSearch(t *testing.T) {
	var gotPath, gotLimit, gotUserAgent string
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotLimit = r.URL.Query().Get("limit")
		gotUserAgent = r.Header.Get("User-Agent")
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		switch page {
		case "1":
			_, _ = w.Write([]byte(eztvTestPage1))
		case "2":
			_, _ = w.Write([]byte(eztvTestPage2))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := NewEZTV(server.URL+"/", "eztv_custom", server.Client())
	if client.ID() != "eztv_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "Its, Florida!")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/api/get-torrents" || gotLimit != "100" || gotUserAgent != "OmniCinema-Hub/1.0" {
		t.Fatalf("request = path %q limit %q ua %q", gotPath, gotLimit, gotUserAgent)
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("pages requested = %v, want [1 2]", pages)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}
	first := results[0]
	wantDate := time.Unix(1798872137, 0).UTC().Format(time.RFC3339)
	if first.Title != "Its Florida Man S03E05 1080p HEVC x265-MeGusta EZTV" ||
		first.MagnetURI != "magnet:?xt=urn:btih:aeef1eb5a5eaaddf552efc2c565a8e51445cd1fb&dn=Its.Florida.Man&tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce" ||
		first.InfoHash != "aeef1eb5a5eaaddf552efc2c565a8e51445cd1fb" ||
		first.Seeders != 80 || first.SizeBytes != 441775584 ||
		first.Tracker != "EZTV" || first.Category != "TV" || first.PublishDate != wantDate {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Title != "Its Florida Man S03E05 720p EZTV" ||
		second.MagnetURI != "magnet:?xt=urn:btih:93943aeb9a8cb59f48100aaaa35fa9c76fcf2733" ||
		second.InfoHash != "93943aeb9a8cb59f48100aaaa35fa9c76fcf2733" ||
		second.Seeders != 41 || second.SizeBytes != 295884699 ||
		second.PublishDate != time.Unix(1798871656, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("magnet fallback result mismatch: %+v", second)
	}

	// Punctuation-insensitive AND filtering: both tokens must match.
	filtered, err := client.Search(context.Background(), "florida 720p")
	if err != nil {
		t.Fatalf("filtered Search: %v", err)
	}
	if len(filtered) != 1 || filtered[0].InfoHash != "93943aeb9a8cb59f48100aaaa35fa9c76fcf2733" {
		t.Fatalf("filtered results = %+v, want only 720p entry", filtered)
	}
}

func TestEZTVBareArrayAndCyrillic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":7,"hash":"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB","filename":"serial.mkv","magnet_url":"","title":"Матрица (1999) сериал","seeds":5,"size_bytes":123,"date_released_unix":0}]`))
	}))
	defer server.Close()
	client := NewEZTV(server.URL, "eztv_public", server.Client())
	results, err := client.Search(context.Background(), "МАТРИЦА")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1: %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Матрица (1999) сериал" || first.InfoHash != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" ||
		first.MagnetURI != "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" ||
		first.Seeders != 5 || first.SizeBytes != 123 || first.PublishDate != "" {
		t.Fatalf("unexpected bare-array result: %+v", first)
	}
	empty, err := client.Search(context.Background(), "matrix")
	if err != nil {
		t.Fatalf("non-matching Search: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("Cyrillic title must not match latin query: %+v", empty)
	}
}

func TestEZTVPartialPage2Failure(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"torrents":[{"id":1,"hash":"cccccccccccccccccccccccccccccccccccccccc","magnet_url":"","title":"Matrix Reloaded 2003","seeds":10,"size_bytes":"1000"}]}`))
	}))
	defer server.Close()
	client := NewEZTV(server.URL, "eztv_public", server.Client())
	results, err := client.Search(context.Background(), "matrix")
	if err != nil {
		t.Fatalf("partial page2 failure must keep page1 results: %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}
	if len(results) != 1 || results[0].InfoHash != "cccccccccccccccccccccccccccccccccccccccc" {
		t.Fatalf("results = %+v, want page1 matrix entry", results)
	}
}

func TestEZTVEmptyAndDefaultID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"torrents":[]}`))
	}))
	defer server.Close()
	client := NewEZTV(server.URL, "", server.Client())
	if client.ID() != "eztv_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "matrix")
	if err != nil {
		t.Fatalf("empty result must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0: %+v", len(results), results)
	}
}

func TestEZTVErrors(t *testing.T) {
	if _, err := NewEZTV("http://example.invalid", "id", nil).Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := NewEZTV("http://example.invalid", "id", nil).Search(context.Background(), "!!!"); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("punctuation-only query error = %v", err)
	}
	if _, err := NewEZTV("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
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
			name: "malformed-json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"torrents":[`))
			},
			wantErr: "EZTV",
		},
		{
			name: "malformed-array",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`[{"hash":`))
			},
			wantErr: "EZTV",
		},
		{
			name: "wrong-shape",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"foo":[]}`))
			},
			wantErr: "EZTV",
		},
		{
			name: "empty-body",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
			wantErr: "EZTV",
		},
		{
			name: "oversized",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
			},
			wantErr: "лимит",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			client := NewEZTV(server.URL, "eztv_public", server.Client())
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
		client := NewEZTV(server.URL, "eztv_public", server.Client())
		if _, err := client.Search(ctx, "matrix"); err == nil {
			t.Fatal("expected timeout error")
		}
	})
}

func TestLiveEZTV(t *testing.T) {
	base := torrentAggregatorLiveBase("OMNICINEMA_LIVE_EZTV_BASE", "https://eztvx.to")
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_EZTV_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := NewEZTV(base, "eztv_public", &http.Client{Timeout: 20 * time.Second})
	results, err := client.Search(ctx, "florida")
	if err != nil {
		t.Fatalf("EZTV live search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("EZTV live search returned 0 results")
	}
	first := results[0]
	if first.Title == "" || first.InfoHash == "" || !strings.HasPrefix(strings.ToLower(first.MagnetURI), "magnet:?") || first.Tracker != "EZTV" {
		t.Fatalf("EZTV live first result invalid: %+v", first)
	}
	t.Logf("EZTV live OK: %d results; first: title=%q hash=%s seeders=%d size=%d date=%s",
		len(results), first.Title, first.InfoHash, first.Seeders, first.SizeBytes, first.PublishDate)
}
