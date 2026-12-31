package torrents

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestKnabenSearch(t *testing.T) {
	var gotPath string
	var gotQuery map[string]string
	var gotAcceptEncoding string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAcceptEncoding = r.Header.Get("Accept-Encoding")
		q := r.URL.Query()
		gotQuery = map[string]string{
			"q":  q.Get("q"),
			"sf": q.Get("sf"),
			"c":  q.Get("c"),
			"o":  q.Get("o"),
			"d":  q.Get("d"),
			"s":  q.Get("s"),
		}
		payload := `{"hits":[
			{"title":"The Matrix (1999) 1080p","hash":"D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","magnetUrl":"magnet:?xt=urn:btih:D7A46713EAEE18C746B3254B7D1492A50FD9D6CE&dn=The+Matrix","seeders":852,"liveSeeders":900,"bytes":1992277407,"category":"Movies / HD","date":"2012-06-12T23:32:41+00:00","tracker":"The Pirate Bay"},
			{"title":"The Matrix Reloaded (2003) 720p","hash":"5F67A9966AA41C5E3CFD7C25226D49E1A656C982","magnetUrl":"","seeders":308,"liveSeeders":null,"bytes":1991942667,"category":"Movies / HD","date":"2012-06-12T23:35:23+00:00","tracker":"YTS"},
			{"title":"The Matrix duplicate","hash":"d7a46713eaee18c746b3254b7d1492a50fd9d6ce","magnetUrl":"magnet:?xt=urn:btih:D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","seeders":1},
			{"title":"","hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","magnetUrl":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","seeders":5},
			{"title":"No hash and no magnet","hash":"","magnetUrl":"","seeders":5},
			{"title":"Magnet without btih","hash":"","magnetUrl":"magnet:?dn=NoHash","seeders":5},
			{"title":"Hash only","hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","seeders":-3,"tracker":""}
		]}`
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = zw.Write([]byte(payload))
			_ = zw.Close()
			return
		}
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()

	client := NewKnaben(server.URL, "knaben_custom", server.Client())
	if client.ID() != "knaben_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "matrix")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/v2/search" {
		t.Fatalf("path = %q", gotPath)
	}
	wantQuery := map[string]string{
		"q":  "matrix",
		"sf": "title",
		"c":  "2000000,3000000,6000000",
		"o":  "seeders",
		"d":  "desc",
		"s":  "20",
	}
	for key, want := range wantQuery {
		if gotQuery[key] != want {
			t.Errorf("query %s = %q, want %q", key, gotQuery[key], want)
		}
	}
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3: %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "The Matrix (1999) 1080p" || first.InfoHash != "d7a46713eaee18c746b3254b7d1492a50fd9d6ce" ||
		first.Seeders != 900 || first.SizeBytes != 1992277407 || first.Tracker != "The Pirate Bay" ||
		first.Category != "Movies / HD" || first.PublishDate != "2012-06-12T23:32:41+00:00" ||
		first.MagnetURI != "magnet:?xt=urn:btih:D7A46713EAEE18C746B3254B7D1492A50FD9D6CE&dn=The+Matrix" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.MagnetURI != "magnet:?xt=urn:btih:5f67a9966aa41c5e3cfd7c25226d49e1a656c982" || second.Seeders != 308 {
		t.Fatalf("magnet fallback from hash failed: %+v", second)
	}
	third := results[2]
	if third.Title != "Hash only" || third.Seeders != 0 || third.Tracker != "Knaben" ||
		third.MagnetURI != "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("unexpected third result: %+v", third)
	}
	// The server only gzips when the client advertises support; the client must
	// not disable gzip (response got compressed and was decoded transparently).
	if !strings.Contains(gotAcceptEncoding, "gzip") {
		t.Fatalf("Accept-Encoding = %q, gzip must stay enabled", gotAcceptEncoding)
	}
}

func TestKnabenEmptyResultIsSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"hits":[],"max_score":null,"total":{"relation":"eq","value":0}}`))
	}))
	defer server.Close()
	client := NewKnaben(server.URL, "", server.Client())
	if client.ID() != "knaben_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "Матрица")
	if err != nil {
		t.Fatalf("empty result must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0", len(results))
	}
}

func TestKnabenErrorsAndTimeout(t *testing.T) {
	if _, err := NewKnaben("http://example.invalid", "id", nil).Search(context.Background(), " "); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := NewKnaben("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url must fail, got %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		case "bad-json":
			_, _ = w.Write([]byte(`{"hits":`))
		case "slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	client := NewKnaben(server.URL, "knaben_public", server.Client())
	if _, err := client.Search(context.Background(), "http-error"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected HTTP 503 error, got %v", err)
	}
	if _, err := client.Search(context.Background(), "bad-json"); err == nil || !strings.Contains(err.Error(), "Knaben") {
		t.Fatalf("expected JSON error, got %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "slow"); err == nil {
		t.Fatal("expected timeout error")
	}
}

// Guard against accidental response shape drift: Knaben returns an object
// with the "hits" array (not a bare array).
func TestKnabenRejectsUnexpectedShape(t *testing.T) {
	body, _ := json.Marshal([]map[string]any{{"title": "Matrix"}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()
	client := NewKnaben(server.URL, "knaben_public", server.Client())
	if _, err := client.Search(context.Background(), "matrix"); err == nil {
		t.Fatal("bare array response must fail to decode")
	}
}
