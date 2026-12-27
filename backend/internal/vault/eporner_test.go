package vault

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEpornerAdapterSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/search/" || r.URL.Query().Get("format") != "json" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("query") != "sample query" || r.URL.Query().Get("per_page") != "30" {
			t.Errorf("unexpected query: %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"count":2,"videos":[
			{"id":"abc123","title":"Sample Video","url":"https://www.eporner.com/video-abc123/sample/","length_sec":125,"embed":"https://www.eporner.com/embed/abc123/","default_thumb":{"src":"https://cdn.example/abc.jpg"}},
			{"id":"def456","title":"Second Video","length_min":"02:05","thumbs":[{"src":"https://cdn.example/def.jpg"}]},
			{"id":"","title":"Broken"}
		]}`)
	}))
	defer server.Close()
	adapter := NewEporner(server.URL, "eporner_tube", server.Client())
	if adapter.ID() != "eporner_tube" {
		t.Fatalf("id = %q", adapter.ID())
	}
	items, err := adapter.Search(context.Background(), "sample query")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d: %+v", len(items), items)
	}
	first := items[0]
	if first.ID != "eporner:abc123" || first.MediaType != "adult" || first.Category != "adult" || first.Title != "Sample Video" ||
		first.Provider != "eporner_tube" || first.PosterURL != "https://cdn.example/abc.jpg" ||
		first.EmbedURL != "https://www.eporner.com/embed/abc123/" || first.Duration != 125 {
		t.Fatalf("unexpected item: %+v", first)
	}
	if items[1].Duration != 125 || items[1].EmbedURL != server.URL+"/embed/def456/" || items[1].PosterURL != "https://cdn.example/def.jpg" {
		t.Fatalf("fallbacks failed: %+v", items[1])
	}
	// Unsafe poster/embed URLs and invalid ids are dropped.
	unsafe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"videos":[{"id":"bad/id","title":"Bad id"},{"id":"ok1","title":"Unsafe URLs","embed":"javascript:alert(1)","default_thumb":{"src":"data:image/png;base64,AAA"}}]}`)
	}))
	defer unsafe.Close()
	unsafeItems, err := NewEporner(unsafe.URL, "eporner_tube", unsafe.Client()).Search(context.Background(), "x")
	if err != nil || len(unsafeItems) != 1 {
		t.Fatalf("unsafe items: %+v, %v", unsafeItems, err)
	}
	if unsafeItems[0].PosterURL != "" || unsafeItems[0].EmbedURL != unsafe.URL+"/embed/ok1/" {
		t.Fatalf("unsafe URLs must be sanitized: %+v", unsafeItems[0])
	}
	if _, err := adapter.Search(context.Background(), "  "); err == nil {
		t.Fatal("empty query must fail")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer bad.Close()
	if _, err := NewEporner(bad.URL, "", bad.Client()).Search(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("429 error = %v", err)
	}
	if _, err := NewEporner("", "x", nil).Search(context.Background(), "x"); err == nil {
		t.Fatal("missing base_url must fail")
	}
}
