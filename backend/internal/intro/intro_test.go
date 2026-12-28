package intro

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

func TestMarkersQueriesProviderParsesSegmentsAndCaches(t *testing.T) {
	var hits atomic.Int32
	var lastQuery string
	var lastPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		lastPath = r.URL.Path
		lastQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tmdb_id": 1399,
			"type": "tv",
			"season": 1,
			"episode": 1,
			"intro": [{"start_ms": 445393, "end_ms": 544366}],
			"credits": [{"start_ms": 3630210, "end_ms": null}]
		}`))
	}))
	defer server.Close()

	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	svc := NewService(Config{
		Enabled:  true,
		Provider: "theintrodb",
		BaseURL:  server.URL + "/v2",
		Timeout:  2 * time.Second,
		CacheTTL: time.Hour,
	}, func(string) *http.Client { return server.Client() }).WithCacheStore(store)
	if !svc.Enabled() {
		t.Fatal("service must be enabled")
	}
	markers, err := svc.Markers(context.Background(), "TT0944947", 0, 1, 1)
	if err != nil {
		t.Fatalf("Markers: %v", err)
	}
	if lastPath != "/v2/media" {
		t.Fatalf("path = %q, want /v2/media", lastPath)
	}
	if lastQuery != "episode=1&imdb_id=tt0944947&season=1" {
		t.Fatalf("query = %q", lastQuery)
	}
	if markers.Type != "tv" || markers.Provider != "theintrodb" {
		t.Fatalf("markers meta = %+v", markers)
	}
	if len(markers.Intro) != 1 || markers.Intro[0].StartMS != 445393 || markers.Intro[0].EndMS == nil || *markers.Intro[0].EndMS != 544366 {
		t.Fatalf("intro = %+v", markers.Intro)
	}
	if len(markers.Credits) != 1 || markers.Credits[0].StartMS != 3630210 || markers.Credits[0].EndMS != nil {
		t.Fatalf("credits = %+v", markers.Credits)
	}

	// Second call is served from SQLite cache without provider traffic.
	again, err := svc.Markers(context.Background(), "tt0944947", 0, 1, 1)
	if err != nil {
		t.Fatalf("cached Markers: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("provider hits = %d, want 1 (cached)", hits.Load())
	}
	if !again.Cached || len(again.Intro) != 1 {
		t.Fatalf("cached markers = %+v", again)
	}

	// A fresh service on the same SQLite store also hits the cache.
	svc2 := NewService(Config{Enabled: true, Provider: "theintrodb", BaseURL: server.URL + "/v2", Timeout: time.Second},
		func(string) *http.Client { return server.Client() }).WithCacheStore(store)
	if _, err := svc2.Markers(context.Background(), "tt0944947", 0, 1, 1); err != nil {
		t.Fatalf("restart Markers: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("provider hits after restart = %d, want 1", hits.Load())
	}
}

func TestMarkersValidation404AndProviderErrors(t *testing.T) {
	status := http.StatusNotFound
	body := `{}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	svc := NewService(Config{Enabled: true, BaseURL: server.URL, Timeout: time.Second},
		func(string) *http.Client { return server.Client() })

	for _, tc := range []struct {
		name       string
		imdb       string
		tmdb, s, e int
	}{
		{"empty", "", 0, 0, 0},
		{"bad imdb", "1234", 0, 0, 0},
		{"season without episode", "tt0133093", 0, 0, 1},
		{"episode without season", "tt0133093", 0, 1, 0},
		{"negative tmdb", "tt0133093", -1, 0, 0},
	} {
		if _, err := svc.Markers(context.Background(), tc.imdb, tc.tmdb, tc.s, tc.e); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("%s: err = %v, want ErrInvalidQuery", tc.name, err)
		}
	}

	// 404 means "no markers", not an error.
	markers, err := svc.Markers(context.Background(), "tt0133093", 0, 0, 0)
	if err != nil {
		t.Fatalf("404 Markers: %v", err)
	}
	if len(markers.Intro) != 0 || len(markers.Credits) != 0 || markers.Type != "movie" {
		t.Fatalf("404 markers = %+v", markers)
	}

	// Provider failures are surfaced so the Hub can answer 502.
	status = http.StatusBadGateway
	if _, err := svc.Markers(context.Background(), "tt0133093", 0, 0, 0); err == nil {
		t.Fatal("expected provider error for HTTP 502")
	}

	// Invalid JSON is rejected.
	status = http.StatusOK
	body = `{not json`
	if _, err := svc.Markers(context.Background(), "tt0133093", 0, 0, 0); err == nil {
		t.Fatal("expected decode error")
	}

	// Disabled service.
	disabled := NewService(Config{Enabled: false, BaseURL: server.URL}, nil)
	if disabled.Enabled() {
		t.Fatal("disabled service must report Enabled=false")
	}
	if _, err := disabled.Markers(context.Background(), "tt0133093", 0, 0, 0); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled err = %v, want ErrDisabled", err)
	}
}

func TestMarkersSanitizesAndUsesTMDBQuery(t *testing.T) {
	var lastQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":    "movie",
			"intro":   []map[string]any{{"start_ms": 1000, "end_ms": 5000}, {"start_ms": 9000, "end_ms": 100}, {"start_ms": -5, "end_ms": 100}},
			"credits": []map[string]any{},
		})
	}))
	defer server.Close()
	svc := NewService(Config{Enabled: true, BaseURL: server.URL}, func(string) *http.Client { return server.Client() })
	markers, err := svc.Markers(context.Background(), "", 603, 0, 0)
	if err != nil {
		t.Fatalf("Markers: %v", err)
	}
	if lastQuery != "tmdb_id=603" {
		t.Fatalf("query = %q", lastQuery)
	}
	if len(markers.Intro) != 1 || markers.Intro[0].StartMS != 1000 {
		t.Fatalf("sanitized intro = %+v", markers.Intro)
	}
	// Hot reload config disables the provider.
	svc.SetConfig(Config{Enabled: false, BaseURL: server.URL})
	if svc.Enabled() {
		t.Fatal("SetConfig must disable service")
	}
}
