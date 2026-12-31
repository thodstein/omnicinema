package peertube

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	peerTestUUID1 = "11111111-1111-1111-1111-111111111111"
	peerTestUUID2 = "22222222-2222-2222-2222-222222222222"
	peerTestUUID3 = "33333333-3333-3333-3333-333333333333"
)

func peertubeTestOptions(serverURL string) Options {
	return Options{
		ID:                "peertube",
		BaseURL:           serverURL,
		Query:             "documentary",
		ShelfTitle:        "PeerTube",
		SourceURLTemplate: "https://{host}/w/{uuid}",
	}
}

func peertubeWriteJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

func TestPeerTubeProviderSearchAndHome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search/videos" || r.URL.Query().Get("search") != "documentary" ||
			r.URL.Query().Get("nsfw") != "false" {
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		peertubeWriteJSON(w, map[string]any{"total": 8, "data": []map[string]any{
			{
				"uuid": peerTestUUID1, "name": "Documentary Film", "description": "Long description",
				"truncatedDescription": "Short desc", "duration": 3600,
				"thumbnailUrl": "https://sepiasearch.org/thumb1.jpg",
				"url":          "https://peertube.example/videos/watch/" + peerTestUUID1,
				"publishedAt":  "2020-05-01T00:00:00.000Z", "tags": []string{"Documentary", "documentary"},
				"isLive": false, "nsfw": false,
			},
			{
				"uuid": peerTestUUID2, "name": "Path Thumb Film", "description": "",
				"duration": 4000, "thumbnailUrl": "", "thumbnailPath": "/lazy-static/thumb2.jpg",
				"url":         "https://peertube.example/videos/watch/" + peerTestUUID2,
				"publishedAt": "2019-02-03T00:00:00.000Z", "isLive": false, "nsfw": false,
			},
			{"uuid": peerTestUUID3, "name": "NSFW Film", "duration": 3600, "url": "https://x.example/w/" + peerTestUUID3, "nsfw": true},
			{"uuid": peerTestUUID3, "name": "Live Film", "duration": 3600, "url": "https://x.example/w/" + peerTestUUID3, "isLive": true},
			{"uuid": peerTestUUID3, "name": "Short Film", "duration": 30, "url": "https://x.example/w/" + peerTestUUID3},
			{"uuid": peerTestUUID3, "name": "Trailer Documentary", "duration": 3600, "url": "https://x.example/w/" + peerTestUUID3},
			{"uuid": "../bad", "name": "Bad UUID", "duration": 3600, "url": "https://x.example/w/bad"},
		}})
	}))
	defer server.Close()

	client := New(peertubeTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "documentary", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "peertube:peertube.example:"+peerTestUUID1 {
		t.Fatalf("id = %q", first.ID)
	}
	if first.Title != "Documentary Film" || first.Year != 2020 || first.Category != "movies" || first.MediaType != "movie" {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.PosterURL != "https://sepiasearch.org/thumb1.jpg" || first.Overview != "Short desc" {
		t.Fatalf("unexpected poster/overview: %+v", first)
	}
	if first.SourceURL != "https://peertube.example/w/"+peerTestUUID1 {
		t.Fatalf("source url = %q", first.SourceURL)
	}
	if len(first.Genres) != 1 || first.Genres[0] != "Documentary" {
		t.Fatalf("genres = %v", first.Genres)
	}
	second := cards[1]
	if second.ID != "peertube:peertube.example:"+peerTestUUID2 || second.PosterURL != "https://peertube.example/lazy-static/thumb2.jpg" {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.Overview != "" {
		t.Fatalf("unexpected overview: %q", second.Overview)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil || len(shelves) != 2 || shelves[0].ID != "peertube" || shelves[0].Title != "PeerTube" || shelves[1].ID != "all_sources" {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves, err := client.Home(context.Background(), "kids"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}
}

func TestPeerTubeProviderHomeFiltersByCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search/videos" {
			http.NotFound(w, r)
			return
		}
		peertubeWriteJSON(w, map[string]any{"total": 3, "data": []map[string]any{
			{"uuid": peerTestUUID1, "name": "Documentary Film", "duration": 3600, "url": "https://peertube.example/videos/watch/" + peerTestUUID1},
			{"uuid": peerTestUUID2, "name": "Clip Video", "duration": 120, "url": "https://peertube.example/videos/watch/" + peerTestUUID2},
			{"uuid": peerTestUUID3, "name": "Concert Live", "duration": 3600, "url": "https://peertube.example/videos/watch/" + peerTestUUID3},
		}})
	}))
	defer server.Close()
	client := New(peertubeTestOptions(server.URL))
	client.http = server.Client()
	wantIDs := map[string]string{
		"movies":   "peertube:peertube.example:" + peerTestUUID1,
		"clips":    "peertube:peertube.example:" + peerTestUUID2,
		"concerts": "peertube:peertube.example:" + peerTestUUID3,
	}
	for category, wantID := range wantIDs {
		shelves, err := client.Home(context.Background(), category)
		if err != nil || len(shelves) != 2 {
			t.Fatalf("Home(%q) = %+v, %v", category, shelves, err)
		}
		for _, shelf := range shelves {
			if len(shelf.Items) != 1 || shelf.Items[0].ID != wantID || shelf.Items[0].Category != category {
				t.Fatalf("Home(%q) shelf %q leaked items: %+v", category, shelf.ID, shelf.Items)
			}
		}
	}
}

func TestPeerTubeProviderErrorsAndTimeout(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peertubeWriteJSON(w, map[string]any{"total": 0, "data": []any{}})
	}))
	defer empty.Close()
	client := New(peertubeTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "documentary", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty = %v, %v", cards, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client = New(peertubeTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "documentary", 5); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(peertubeTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "documentary", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "documentary", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(peertubeTestOptions(empty.URL)).Search(context.Background(), " ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestPeerTubeClientCapsTLS12WithoutMutatingBase(t *testing.T) {
	baseTransport := &http.Transport{}
	base := &http.Client{Transport: baseTransport}
	client := New(Options{BaseURL: "https://sepiasearch.org", HTTPClient: base})
	tr, ok := client.http.Transport.(*http.Transport)
	if !ok || tr == baseTransport || tr.TLSClientConfig == nil {
		t.Fatalf("unexpected transport: %T", client.http.Transport)
	}
	if tr.TLSClientConfig.MaxVersion != tls.VersionTLS12 || tr.TLSClientConfig.MinVersion != tls.VersionTLS12 ||
		!tr.DisableKeepAlives || tr.ForceAttemptHTTP2 {
		t.Fatalf("unexpected transport config: tls=%+v keepalive=%v h2=%v", tr.TLSClientConfig, tr.DisableKeepAlives, tr.ForceAttemptHTTP2)
	}
	if baseTransport.TLSClientConfig != nil || baseTransport.ForceAttemptHTTP2 || baseTransport.DisableKeepAlives {
		t.Fatalf("base transport must not be mutated: %+v", baseTransport)
	}
}
