package balancers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const archiveMetadataFixture = `{
  "metadata": {"identifier":"ninja-connection","title":"Ninja Connection","language":"eng"},
  "files": [
    {"name":"Ninja-Connection.mp4","format":"MPEG4","size":"275662794","height":"480","width":"654","length":"5400.5"},
    {"name":"Ninja-Connection.webm","format":"WebM","size":"200000000","height":"720","width":"1280","length":"5400"},
    {"name":"trailer.mp4","format":"MPEG4","size":"100","height":"1080"},
    {"name":"../evil.mp4","format":"MPEG4","size":"200000000","height":"1080"}
  ]
}`

func TestInternetArchiveBalancerResolvesDirectMP4(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metadata/ninja-connection":
			_, _ = io.WriteString(w, archiveMetadataFixture)
		case "/advancedsearch.php":
			if strings.Contains(r.URL.Query().Get("q"), "Ninja") {
				_, _ = io.WriteString(w, `{"response":{"docs":[{"identifier":"ninja-connection","title":"Ninja Connection","year":1980}]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"response":{"docs":[]}}`)
		case "/metadata/gone":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	balancer := NewInternetArchive(server.URL, "internetarchive", nil, server.Client())
	if balancer.ID() != "internetarchive" {
		t.Fatalf("ID = %q", balancer.ID())
	}
	if !balancer.AppliesTo(streams.ResolveRequest{Title: "Film", Category: "movies"}) {
		t.Fatal("must apply to movies")
	}
	for _, req := range []streams.ResolveRequest{
		{Title: "Show", Category: "series"},
		{Title: "Clip", Category: "clips"},
		{Title: "Film", Season: 1},
		{Title: "Anime", MediaID: "anilibria:3401"},
		{Title: "YTS", MediaID: "yts:123"},
	} {
		if balancer.AppliesTo(req) {
			t.Errorf("must not apply to %+v", req)
		}
	}

	options, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "ia:ninja-connection"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1 mp4 (webm/traversal/tiny skipped): %+v", len(options), options)
	}
	opt := options[0]
	if opt.SourceType != "mp4" || opt.ProviderName != "internetarchive" || opt.Quality != "SD" || opt.SizeBytes != 275662794 {
		t.Fatalf("unexpected option: %+v", opt)
	}
	wantURL := server.URL + "/download/ninja-connection/Ninja-Connection.mp4"
	if opt.PlayURL != wantURL || opt.SourceID != "internetarchive:ninja-connection:Ninja-Connection.mp4" {
		t.Fatalf("option URL/sourceID mismatch: %+v", opt)
	}

	// Resolve by source_url /details/... path.
	byURL, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{SourceURL: server.URL + "/details/ninja-connection"})
	if err != nil || len(byURL) != 1 || byURL[0].PlayURL != wantURL {
		t.Fatalf("by source_url: %+v, %v", byURL, err)
	}
	// Resolve by title through advancedsearch.
	byTitle, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Ninja Connection"})
	if err != nil || len(byTitle) != 1 {
		t.Fatalf("by title: %+v, %v", byTitle, err)
	}
	// Missing item / unknown title are empty successes, not errors.
	if opts, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "ia:gone"}); err != nil || len(opts) != 0 {
		t.Fatalf("missing item = %+v, %v", opts, err)
	}
	if opts, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Totally Unknown"}); err != nil || len(opts) != 0 {
		t.Fatalf("unknown title = %+v, %v", opts, err)
	}
}

func TestInternetArchiveBalancerErrors(t *testing.T) {
	if _, err := NewInternetArchive("", "", nil, nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty base_url error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	balancer := NewInternetArchive(server.URL, "", nil, server.Client())
	if _, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "ia:test"}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("metadata 500 error = %v", err)
	}
	if _, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{Title: "test"}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("search 500 error = %v", err)
	}
	if _, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty request error = %v", err)
	}
}
