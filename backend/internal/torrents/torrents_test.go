package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProwlarrSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "prowlarr-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/search" || r.URL.Query().Get("query") != "дюна" || r.URL.Query().Get("type") != "search" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[
			{"title":"Dune.2021.2160p.DV.HDR.HEVC","size":50000000000,"seeders":120,"magnetUrl":"magnet:?xt=urn:btih:aaaa","infoHash":"AAAA","indexer":"rutracker","categories":[{"id":2000,"name":"Movies"}]},
			{"title":"Dune.2021.1080p","size":1000,"seeders":30,"infoHash":"bbbb","indexer":"rutor"},
			{"title":"Missing magnet","seeders":1}
		]`))
	}))
	defer server.Close()

	client := NewProwlarr(server.URL, "prowlarr-key", server.Client())
	if client.ID() != "prowlarr_local" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "дюна")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}
	first := results[0]
	if first.MagnetURI != "magnet:?xt=urn:btih:aaaa" || first.Seeders != 120 || first.Tracker != "rutracker" || first.Category != "Movies" || first.InfoHash != "aaaa" || first.SizeBytes != 50000000000 {
		t.Fatalf("unexpected first result: %+v", first)
	}
	if results[1].MagnetURI != "magnet:?xt=urn:btih:bbbb" || results[1].InfoHash != "bbbb" {
		t.Fatalf("magnet must be built from infoHash: %+v", results[1])
	}
}

func TestProwlarrMissingKeyAndHTTPError(t *testing.T) {
	if _, err := NewProwlarr("http://example", "", nil).Search(context.Background(), "q"); err == nil || !strings.Contains(err.Error(), "PROWLARR_API_KEY") {
		t.Fatalf("missing key must fail, got %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer server.Close()
	if _, err := NewProwlarr(server.URL, "key", server.Client()).Search(context.Background(), "q"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected HTTP 502 error, got %v", err)
	}
}

func TestJacRedSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1.0/torrents" || r.URL.Query().Get("search") != "сериал" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[
			{"name":"Сериал.S01E01.1080p.WEB-DL.LostFilm","magnet":"magnet:?xt=urn:btih:cccc","size":3000000000,"sid":42,"pir":7,"tracker":"rutracker","createTime":"2026-01-01"},
			{"title":"Old title","link":"magnet:?xt=urn:btih:dddd","sid":3},
			{"name":"No magnet","sid":9}
		]`))
	}))
	defer server.Close()

	client := NewJacRed(server.URL, server.Client())
	if client.ID() != "jacred_local" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "сериал")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}
	if results[0].Title != "Сериал.S01E01.1080p.WEB-DL.LostFilm" || results[0].Seeders != 42 || results[0].Tracker != "rutracker" {
		t.Fatalf("unexpected first result: %+v", results[0])
	}
	if results[1].Title != "Old title" || results[1].MagnetURI != "magnet:?xt=urn:btih:dddd" {
		t.Fatalf("unexpected second result: %+v", results[1])
	}
}
