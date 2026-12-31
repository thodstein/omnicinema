package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTorrentsCSVSearch(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	var gotAccept, gotUserAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		gotAccept = r.Header.Get("Accept")
		gotUserAgent = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{"torrents":[
			{"id":1,"infohash":"D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","name":"Матрица (1999) 1080p","size_bytes":1992277407,"created_unix":1700000000,"seeders":852,"leechers":10,"completed":100,"scraped_date":1700000100},
			{"id":2,"infohash":"5f67a9966aa41c5e3cfd7c25226d49e1a656c982","name":"The Matrix Reloaded 720p","size_bytes":1991942667,"created_unix":0,"seeders":308},
			{"id":3,"infohash":"d7a46713eaee18c746b3254b7d1492a50fd9d6ce","name":"Матрица duplicate","size_bytes":1,"created_unix":1700000000,"seeders":1},
			{"id":4,"infohash":"not-a-valid-hash","name":"Broken hash","size_bytes":2,"seeders":99},
			{"id":5,"infohash":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz","name":"Non-hex hash","seeders":99},
			{"id":6,"infohash":"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB","name":"Hash only","seeders":-5}
		]}`))
	}))
	defer server.Close()

	client := NewTorrentsCSV(server.URL+"/", "torrents_csv_custom", server.Client())
	if client.ID() != "torrents_csv_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/service/search" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotQuery.Get("q") != "матрица" || gotQuery.Get("size") != "20" {
		t.Fatalf("query = %v", gotQuery)
	}
	if gotAccept != "application/json" || gotUserAgent != "OmniCinema-Hub/1.0" {
		t.Fatalf("headers: accept=%q ua=%q", gotAccept, gotUserAgent)
	}
	// Verify the wire encoding of the Cyrillic query.
	rawQuery := "q=" + url.QueryEscape("матрица") + "&size=20"
	if gotQuery.Encode() != rawQuery {
		t.Fatalf("encoded query = %q, want %q", gotQuery.Encode(), rawQuery)
	}
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3 (dedupe + invalid hash skipped): %+v", len(results), results)
	}
	first := results[0]
	wantHash := "d7a46713eaee18c746b3254b7d1492a50fd9d6ce"
	if first.Title != "Матрица (1999) 1080p" || first.InfoHash != wantHash ||
		first.Seeders != 852 || first.SizeBytes != 1992277407 || first.Tracker != "Torrents-CSV" ||
		first.Category != "" || first.PublishDate != "2023-11-14T22:13:20Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	wantMagnet := "magnet:?xt=urn:btih:" + wantHash + "&dn=" + url.QueryEscape("Матрица (1999) 1080p")
	if first.MagnetURI != wantMagnet {
		t.Fatalf("magnet = %q, want %q", first.MagnetURI, wantMagnet)
	}
	second := results[1]
	if second.InfoHash != "5f67a9966aa41c5e3cfd7c25226d49e1a656c982" || second.PublishDate != "" || second.Seeders != 308 {
		t.Fatalf("unexpected second result: %+v", second)
	}
	third := results[2]
	if third.Title != "Hash only" || third.Seeders != 0 || third.PublishDate != "" {
		t.Fatalf("unexpected third result: %+v", third)
	}
}

func TestTorrentsCSVEmptyAndCap(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"torrents":[]}`))
	}))
	defer empty.Close()
	client := NewTorrentsCSV(empty.URL, "", empty.Client())
	if client.ID() != "torrents_csv_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "nothing")
	if err != nil || len(results) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", results, err)
	}

	items := make([]map[string]any, 0, 60)
	for i := 0; i < 60; i++ {
		items = append(items, map[string]any{
			"infohash": fmt.Sprintf("%040x", i+1),
			"name":     fmt.Sprintf("Title %d", i+1),
			"seeders":  i + 1,
		})
	}
	payload, err := json.Marshal(map[string]any{"torrents": items})
	if err != nil {
		t.Fatal(err)
	}
	capped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer capped.Close()
	results, err = NewTorrentsCSV(capped.URL, "", capped.Client()).Search(context.Background(), "many")
	if err != nil {
		t.Fatalf("cap search: %v", err)
	}
	if len(results) != 50 {
		t.Fatalf("capped results = %d, want 50", len(results))
	}
}

func TestTorrentsCSVErrors(t *testing.T) {
	if _, err := NewTorrentsCSV("http://example.invalid", "id", nil).Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := NewTorrentsCSV("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url error = %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		case "bad-json":
			_, _ = w.Write([]byte(`{"torrents":`))
		case "wrong-shape":
			_, _ = w.Write([]byte(`[{"infohash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]`))
		case "slow":
			<-r.Context().Done()
		case "oversized":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	client := NewTorrentsCSV(server.URL, "torrents_csv_public", server.Client())
	if _, err := client.Search(context.Background(), "http-error"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	if _, err := client.Search(context.Background(), "bad-json"); err == nil || !strings.Contains(err.Error(), "Torrents-CSV") {
		t.Fatalf("malformed JSON error = %v", err)
	}
	if _, err := client.Search(context.Background(), "wrong-shape"); err == nil {
		t.Fatal("bare array response must fail to decode")
	}
	if _, err := client.Search(context.Background(), "oversized"); err == nil || !strings.Contains(err.Error(), "лимит") {
		t.Fatalf("oversized response error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "slow"); err == nil {
		t.Fatal("expected timeout error")
	}
	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := client.Search(canceled, "slow"); err == nil {
		t.Fatal("expected canceled context error")
	}
}
