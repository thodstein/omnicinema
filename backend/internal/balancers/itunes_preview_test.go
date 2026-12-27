package balancers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestITunesPreviewSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("term") != "дюна" || r.URL.Query().Get("media") != "movie" || r.URL.Query().Get("entity") != "movie" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"results":[
			{"trackId":1,"trackName":"Дюна","previewUrl":"https://video.example/dune.m4v"},
			{"trackId":2,"trackName":"Дюна: Трейлер 2","previewUrl":"https://video.example/dune2.m4v"},
			{"trackId":3,"trackName":"Без трейлера","previewUrl":""},
			{"trackId":4,"trackName":"Плохая ссылка","previewUrl":"ftp://bad/x"}
		]}`))
	}))
	defer server.Close()

	balancer := NewITunesPreview(server.URL, server.Client())
	if balancer.ID() != "itunes_preview" {
		t.Fatalf("id = %q", balancer.ID())
	}
	options, err := balancer.Search(context.Background(), "дюна")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2: %+v", len(options), options)
	}
	first := options[0]
	if first.SourceID != "itunes_preview:1" || first.SourceType != "mp4" || first.ProviderName != "itunes_preview" || first.PlayURL != "https://video.example/dune.m4v" || !strings.Contains(first.Title, "трейлер") {
		t.Fatalf("unexpected option: %+v", first)
	}
	if _, err := balancer.Search(context.Background(), "   "); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestITunesPreviewHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer server.Close()
	_, err := NewITunesPreview(server.URL, server.Client()).Search(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected HTTP 502 error, got %v", err)
	}
}
