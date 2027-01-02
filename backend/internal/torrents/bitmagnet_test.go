package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const bitmagnetTestResponse = `{"data":{"torrentContent":{"search":{"totalCount":5,"items":[
	{"id":"1","infoHash":"D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","title":"The Matrix (1999) 1080p","contentType":"movie","seeders":852,"leechers":10,"publishedAt":"2026-01-01T10:00:00Z","torrent":{"infoHash":"D7A46713EAEE18C746B3254B7D1492A50FD9D6CE","name":"The.Matrix.1999.1080p.mkv","size":1992277407,"magnetUri":"magnet:?xt=urn:btih:D7A46713EAEE18C746B3254B7D1492A50FD9D6CE&dn=The+Matrix","seeders":850,"leechers":12}},
	{"id":"2","infoHash":"5f67a9966aa41c5e3cfd7c25226d49e1a656c982","title":"","contentType":"tv_show","seeders":null,"leechers":null,"publishedAt":"2026-01-02T10:00:00Z","torrent":{"infoHash":"5f67a9966aa41c5e3cfd7c25226d49e1a656c982","name":"Show.S01E01.mkv","size":1000,"magnetUri":"","seeders":12,"leechers":3}},
	{"id":"3","infoHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","title":"Adult content","contentType":"xxx","seeders":100,"publishedAt":"2026-01-03T10:00:00Z","torrent":{"infoHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"xxx.mp4","size":1,"magnetUri":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","seeders":100}},
	{"id":"4","infoHash":"not-a-hash","title":"Broken","contentType":"movie","seeders":1,"publishedAt":"2026-01-03T10:00:00Z","torrent":{"infoHash":"","name":"broken","size":1,"magnetUri":""}},
	{"id":"5","infoHash":"d7a46713eaee18c746b3254b7d1492a50fd9d6ce","title":"Duplicate","contentType":"movie","seeders":1,"torrent":{"name":"dup","size":1,"magnetUri":""}}
]}}}}`

func TestBitmagnetSearch(t *testing.T) {
	var gotMethod, gotPath, gotContentType, gotAccept, gotUserAgent string
	var gotBody bitmagnetRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotAccept = r.Header.Get("Accept")
		gotUserAgent = r.Header.Get("User-Agent")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(bitmagnetTestResponse))
	}))
	defer server.Close()

	client := NewBitmagnet(server.URL+"/", "bitmagnet_custom", server.Client())
	if client.ID() != "bitmagnet_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "Матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/graphql" {
		t.Fatalf("request = %s %s, want POST /graphql", gotMethod, gotPath)
	}
	if gotContentType != "application/json" || gotAccept != "application/json" || gotUserAgent != "OmniCinema-Hub/1.0" {
		t.Fatalf("headers: content-type=%q accept=%q ua=%q", gotContentType, gotAccept, gotUserAgent)
	}
	for _, want := range []string{"torrentContent", "search(input:", "infoHash", "magnetUri", "TorrentContentSearchQueryInput"} {
		if !strings.Contains(gotBody.Query, want) {
			t.Errorf("GraphQL query missing %q: %s", want, gotBody.Query)
		}
	}
	if gotBody.Variables.Input.QueryString != "Матрица" {
		t.Fatalf("variables.input.queryString = %q, want Матрица", gotBody.Variables.Input.QueryString)
	}
	if gotBody.Variables.Input.Limit != bitmagnetSearchLimit {
		t.Fatalf("variables.input.limit = %d, want %d", gotBody.Variables.Input.Limit, bitmagnetSearchLimit)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}

	first := results[0]
	if first.Title != "The Matrix (1999) 1080p" ||
		first.MagnetURI != "magnet:?xt=urn:btih:D7A46713EAEE18C746B3254B7D1492A50FD9D6CE&dn=The+Matrix" ||
		first.InfoHash != "d7a46713eaee18c746b3254b7d1492a50fd9d6ce" ||
		first.Seeders != 852 || first.SizeBytes != 1992277407 ||
		first.Tracker != "Bitmagnet" || first.Category != "Movies" ||
		first.PublishDate != "2026-01-01T10:00:00Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Title != "Show.S01E01.mkv" ||
		second.MagnetURI != "magnet:?xt=urn:btih:5f67a9966aa41c5e3cfd7c25226d49e1a656c982" ||
		second.InfoHash != "5f67a9966aa41c5e3cfd7c25226d49e1a656c982" ||
		second.Seeders != 12 || second.SizeBytes != 1000 ||
		second.Category != "TV" || second.PublishDate != "2026-01-02T10:00:00Z" {
		t.Fatalf("infohash-to-magnet fallback result mismatch: %+v", second)
	}
}

func TestBitmagnetLimit(t *testing.T) {
	var gotLimit int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body bitmagnetRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotLimit = body.Variables.Input.Limit
		items := make([]map[string]any, 0, 30)
		for i := 1; i <= 30; i++ {
			hash := fmt.Sprintf("%040x", i)
			items = append(items, map[string]any{
				"id":          fmt.Sprintf("%d", i),
				"infoHash":    hash,
				"title":       fmt.Sprintf("Title %d", i),
				"contentType": "movie",
				"seeders":     i,
				"torrent": map[string]any{
					"name":      fmt.Sprintf("title.%d.mkv", i),
					"size":      i * 100,
					"magnetUri": "",
				},
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"torrentContent": map[string]any{
					"search": map[string]any{"totalCount": 30, "items": items},
				},
			},
		})
	}))
	defer server.Close()
	client := NewBitmagnet(server.URL, "bitmagnet_local", server.Client())
	results, err := client.Search(context.Background(), "many")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotLimit != bitmagnetSearchLimit {
		t.Fatalf("requested limit = %d, want %d", gotLimit, bitmagnetSearchLimit)
	}
	if len(results) != bitmagnetSearchLimit {
		t.Fatalf("results = %d, want capped at %d", len(results), bitmagnetSearchLimit)
	}
	if results[0].InfoHash != fmt.Sprintf("%040x", 1) ||
		results[0].MagnetURI != "magnet:?xt=urn:btih:"+fmt.Sprintf("%040x", 1) {
		t.Fatalf("unexpected first capped result: %+v", results[0])
	}
}

func TestBitmagnetEmptyAndDefaultID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"torrentContent":{"search":{"totalCount":0,"items":[]}}}}`))
	}))
	defer server.Close()
	client := NewBitmagnet(server.URL, "", server.Client())
	if client.ID() != "bitmagnet_local" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "nothing")
	if err != nil {
		t.Fatalf("empty result must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0: %+v", len(results), results)
	}
}

func TestBitmagnetGraphQLErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"validation failed: unknown field"}],"data":null}`))
	}))
	defer server.Close()
	client := NewBitmagnet(server.URL, "bitmagnet_local", server.Client())
	_, err := client.Search(context.Background(), "matrix")
	if err == nil || !strings.Contains(err.Error(), "Bitmagnet") || !strings.Contains(err.Error(), "validation failed") {
		t.Fatalf("GraphQL error = %v", err)
	}
}

func TestBitmagnetErrors(t *testing.T) {
	if _, err := NewBitmagnet("http://example.invalid", "id", nil).Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := NewBitmagnet("", "id", nil).Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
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
				_, _ = w.Write([]byte(`{"data":`))
			},
			wantErr: "Bitmagnet",
		},
		{
			name: "wrong-shape",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{}`))
			},
			wantErr: "некорректный ответ GraphQL",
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
			client := NewBitmagnet(server.URL, "bitmagnet_local", server.Client())
			_, err := client.Search(context.Background(), "matrix")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			<-release
		}))
		defer server.Close()
		defer close(release)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		client := NewBitmagnet(server.URL, "bitmagnet_local", server.Client())
		if _, err := client.Search(ctx, "matrix"); err == nil {
			t.Fatal("expected timeout error")
		}
	})
}

func TestLiveBitmagnet(t *testing.T) {
	base := torrentAggregatorLiveBase("OMNICINEMA_LIVE_BITMAGNET_URL", "")
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_BITMAGNET_URL не задан (нужен запущенный bitmagnet/Docker)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := NewBitmagnet(base, "bitmagnet_local", &http.Client{Timeout: 20 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("Bitmagnet live search: %v", err)
	}
	t.Logf("Bitmagnet live OK: %d results", len(results))
}
