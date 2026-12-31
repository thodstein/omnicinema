package torrents

import (
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestApibaySearch(t *testing.T) {
	const matrixName = "The Matrix (1999) 1080p BrRip x264 - 1.85GB - YIFY"
	var gotPath, gotQuery, gotCat, gotAcceptEncoding string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("q")
		gotCat = r.URL.Query().Get("cat")
		gotAcceptEncoding = r.Header.Get("Accept-Encoding")
		payload := `[
			{"id":"7349687","name":"` + matrixName + `","info_hash":"D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","leechers":"115","seeders":"852","size":"1992277407","num_files":"6","username":"YIFY","added":"1339543961","status":"vip","category":"207","imdb":"tt0133093"},
			{"id":"7349692","name":"The Matrix Reloaded S01E01 720p","info_hash":"5F67A9966AA41C5E3CFD7C25226D49E1A656C982","seeders":"308","size":"1991942667","added":"not-a-number","category":"205"},
			{"id":"99","name":"Matrix 4K","info_hash":"cf109d8d0cfe46bfe7ac5378b587d27b71dd87a8","seeders":"169","size":"bad","added":"0","category":"211"},
			{"id":"100","name":"Matrix 3D","info_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","seeders":"10","size":"100","added":"1339543961","category":"209"},
			{"id":"101","name":"Duplicate hash","info_hash":"d7a46713eaee18c746b3254b7d1492a50fd9d6ce","seeders":"999","size":"1","added":"1339543961","category":"207"},
			{"id":"0","name":"No results returned","info_hash":"0000000000000000000000000000000000000000","seeders":"0","size":"0","added":"0","category":"0"},
			{"id":"102","name":"","info_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","seeders":"1","size":"1","added":"1","category":"207"},
			{"id":"103","name":"Empty hash","info_hash":"","seeders":"1","size":"1","added":"1","category":"207"}
		]`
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

	client := NewApibay(server.URL, "apibay_custom", server.Client())
	if client.ID() != "apibay_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "matrix")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/q.php" || gotQuery != "matrix" || gotCat != "200" {
		t.Fatalf("request = %s?q=%s&cat=%s", gotPath, gotQuery, gotCat)
	}
	if len(results) != 4 {
		t.Fatalf("results = %d, want 4: %+v", len(results), results)
	}
	first := results[0]
	wantMagnet := "magnet:?xt=urn:btih:d7a46713eaee18c746b3254b7d1492a50fd9d6ce&dn=" + url.QueryEscape(matrixName)
	if first.Title != matrixName || first.MagnetURI != wantMagnet || first.InfoHash != "d7a46713eaee18c746b3254b7d1492a50fd9d6ce" ||
		first.Seeders != 852 || first.SizeBytes != 1992277407 || first.Tracker != "The Pirate Bay" ||
		first.Category != "Movies" || first.PublishDate != time.Unix(1339543961, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Category != "TV" || second.Seeders != 308 || second.PublishDate != "not-a-number" ||
		second.InfoHash != "5f67a9966aa41c5e3cfd7c25226d49e1a656c982" {
		t.Fatalf("unexpected second result: %+v", second)
	}
	third := results[2]
	if third.Category != "Movies" || third.SizeBytes != 0 || third.PublishDate != "0" || third.Seeders != 169 {
		t.Fatalf("unexpected third result: %+v", third)
	}
	fourth := results[3]
	if fourth.Category != "Movies" || fourth.InfoHash != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || fourth.Seeders != 10 {
		t.Fatalf("unexpected fourth result: %+v", fourth)
	}
	if !strings.Contains(gotAcceptEncoding, "gzip") {
		t.Fatalf("Accept-Encoding = %q, gzip must stay enabled", gotAcceptEncoding)
	}
}

func TestApibayNoResultsSentinel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"0","name":"No results returned","info_hash":"0000000000000000000000000000000000000000","leechers":"0","seeders":"0","num_files":"0","size":"0","username":"","added":"0","status":"member","category":"0","imdb":"","total_found":"1"}]`))
	}))
	defer server.Close()
	client := NewApibay(server.URL, "", server.Client())
	if client.ID() != "apibay_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "zzzznotexist")
	if err != nil {
		t.Fatalf("sentinel row must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0: %+v", len(results), results)
	}
}

func TestApibayErrorsAndTimeout(t *testing.T) {
	if _, err := NewApibay("http://example.invalid", "id", nil).Search(context.Background(), ""); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := NewApibay("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url must fail, got %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		case "bad-json":
			_, _ = w.Write([]byte(`[{"id":`))
		case "slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	client := NewApibay(server.URL, "apibay_public", server.Client())
	if _, err := client.Search(context.Background(), "http-error"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected HTTP 502 error, got %v", err)
	}
	if _, err := client.Search(context.Background(), "bad-json"); err == nil || !strings.Contains(err.Error(), "Apibay") {
		t.Fatalf("expected JSON error, got %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "slow"); err == nil {
		t.Fatal("expected timeout error")
	}
}
