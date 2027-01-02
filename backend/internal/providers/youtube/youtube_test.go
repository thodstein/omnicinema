package youtube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func youtubeOptions(instances ...string) Options {
	return Options{
		ID:                   "youtube",
		BaseURL:              "https://www.youtube.com",
		Instances:            instances,
		Query:                "documentary",
		ShelfTitle:           "YouTube",
		SourceURLTemplate:    "https://www.youtube.com/watch?v={video_id}",
		ThumbnailURLTemplate: "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
	}
}

func writePipedJSON(w http.ResponseWriter, items []map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
}

func TestYouTubeSearchAndTemplateFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("q") != "documentary" || r.URL.Query().Get("filter") != "videos" {
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		writePipedJSON(w, []map[string]any{
			{"url": "/watch?v=abcdefghijk", "type": "stream", "title": "Deep Documentary (2020)", "uploaderName": "Docs Channel", "duration": 3600, "thumbnailUrl": ""},
			{"url": "/watch?v=lmnopqrstuv", "type": "stream", "title": "With Thumb", "uploaderName": "Other", "duration": 720, "thumbnail": "https://piped.example/thumb.jpg"},
			{"url": "/watch?v=shortshort1", "type": "stream", "title": "Short clip", "duration": 30, "isShort": true},
			{"url": "/watch?v=shortclip22", "type": "stream", "title": "Short clip 2", "duration": 45},
			{"url": "/watch?v=trailer1234", "type": "stream", "title": "Film Trailer", "duration": 180},
			{"url": "/watch?v=channelxyz1", "type": "channel", "title": "Channel Item", "duration": 1000},
			{"url": "/watch?v=bad id", "type": "stream", "title": "Bad id", "duration": 1000},
			{"url": "/watch?v=abcdefghijk", "type": "stream", "title": "Duplicate", "duration": 3600},
		})
	}))
	defer server.Close()

	client := New(youtubeOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "documentary", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "youtube:abcdefghijk" || first.Title != "Deep Documentary (2020)" || first.Year != 2020 {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.MediaType != "movie" || first.Category != "movies" {
		t.Fatalf("unexpected classification: %+v", first)
	}
	if first.PosterURL != "https://i.ytimg.com/vi/abcdefghijk/hqdefault.jpg" {
		t.Fatalf("thumbnail template not applied: %q", first.PosterURL)
	}
	if first.SourceURL != "https://www.youtube.com/watch?v=abcdefghijk" {
		t.Fatalf("source template not applied: %q", first.SourceURL)
	}
	if first.Overview != "Канал: Docs Channel" || first.AgeRating != "" || len(first.Genres) != 0 {
		t.Fatalf("unexpected fields: %+v", first)
	}
	if cards[1].ID != "youtube:lmnopqrstuv" || cards[1].PosterURL != "https://piped.example/thumb.jpg" {
		t.Fatalf("unexpected second card: %+v", cards[1])
	}
}

func TestYouTubeInstanceFailoverAndCooldown(t *testing.T) {
	var deadHits atomic.Int32
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadHits.Add(1)
		http.Error(w, "broken", http.StatusBadGateway)
	}))
	defer dead.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writePipedJSON(w, []map[string]any{
			{"url": "/watch?v=goodvideo01", "type": "stream", "title": "Good Video", "duration": 900},
		})
	}))
	defer good.Close()

	opts := youtubeOptions(dead.URL, good.URL)
	client := New(opts)
	client.http = &http.Client{Timeout: 5 * time.Second}
	now := time.Now()
	client.now = func() time.Time { return now }

	if _, err := client.Search(context.Background(), "documentary", 5); err != nil {
		t.Fatalf("first search: %v", err)
	}
	if deadHits.Load() != 1 {
		t.Fatalf("dead instance hits = %d, want 1", deadHits.Load())
	}
	if _, err := client.Search(context.Background(), "documentary", 5); err != nil {
		t.Fatalf("second search: %v", err)
	}
	if deadHits.Load() != 1 {
		t.Fatalf("dead instance must be cooled down, hits = %d", deadHits.Load())
	}
	now = now.Add(instanceCooldown + time.Second)
	if _, err := client.Search(context.Background(), "documentary", 5); err != nil {
		t.Fatalf("third search: %v", err)
	}
	if deadHits.Load() != 2 {
		t.Fatalf("dead instance must be retried after cooldown, hits = %d", deadHits.Load())
	}
}

func TestYouTubeErrorsEmptyAndTimeout(t *testing.T) {
	// Empty result is a successful empty slice.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writePipedJSON(w, nil)
	}))
	defer empty.Close()
	client := New(youtubeOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "documentary", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty result = %v, %v; want empty slice nil", cards, err)
	}

	// All instances failing is an error (the InnerTube fallback targets the
	// same failing origin, so no live network is touched).
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	failingOpts := youtubeOptions(failing.URL)
	failingOpts.BaseURL = failing.URL
	client = New(failingOpts)
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "documentary", 5); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("failing search err = %v", err)
	}

	// Context timeout aborts slow instances.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	slowOpts := youtubeOptions(slow.URL)
	slowOpts.BaseURL = slow.URL
	client = New(slowOpts)
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "documentary", 5); err == nil {
		t.Fatal("timeout search must fail")
	}

	if _, err := New(youtubeOptions()).Search(context.Background(), "documentary", 5); err == nil {
		t.Fatal("missing instances must fail")
	}
	if _, err := New(youtubeOptions(empty.URL)).Search(context.Background(), " ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestYouTubeHomeShelves(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "documentary" {
			t.Errorf("home query = %q", r.URL.Query().Get("q"))
		}
		writePipedJSON(w, []map[string]any{
			{"url": "/watch?v=homevideo01", "type": "stream", "title": "Home Video", "duration": 1800},
		})
	}))
	defer server.Close()
	client := New(youtubeOptions(server.URL))
	client.http = server.Client()

	shelves, err := client.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 2 {
		t.Fatalf("shelves = %d, want 2: %+v", len(shelves), shelves)
	}
	if shelves[0].ID != "youtube" || shelves[0].Title != "YouTube" || len(shelves[0].Items) != 1 {
		t.Fatalf("own shelf = %+v", shelves[0])
	}
	if shelves[1].ID != "all_sources" || shelves[1].Title != "Все источники" || len(shelves[1].Items) != 1 {
		t.Fatalf("all_sources shelf = %+v", shelves[1])
	}
	if shelves[0].Items[0].ID != shelves[1].Items[0].ID {
		t.Fatalf("gallery items differ: %+v vs %+v", shelves[0].Items, shelves[1].Items)
	}
	if shelves, err := client.Home(context.Background(), "doramas"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}
}

func TestYouTubeHomeFiltersByCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		writePipedJSON(w, []map[string]any{
			{"url": "/watch?v=movie0001", "type": "stream", "title": "Documentary Film", "duration": 3600},
			{"url": "/watch?v=clip00001", "type": "stream", "title": "Clip Video", "duration": 120},
			{"url": "/watch?v=conc00001", "type": "stream", "title": "Concert Live", "duration": 3600},
		})
	}))
	defer server.Close()
	client := New(youtubeOptions(server.URL))
	client.http = server.Client()
	wantIDs := map[string]string{"movies": "youtube:movie0001", "clips": "youtube:clip00001", "concerts": "youtube:conc00001"}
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

func TestYouTubeCategories(t *testing.T) {
	client := New(youtubeOptions("https://piped.example"))
	cats := client.Categories()
	want := []string{"movies", "series", "concerts", "clips"}
	if len(cats) != len(want) {
		t.Fatalf("categories = %v", cats)
	}
	for i := range want {
		if cats[i] != want[i] {
			t.Fatalf("categories = %v, want %v", cats, want)
		}
	}
	if client.ID() != "youtube" {
		t.Fatalf("ID = %q", client.ID())
	}
}

// The InnerTube WEB search takes over when every Piped instance is down, so
// the YouTube catalog shelf keeps working without Piped mirrors.
func TestYouTubeInnerTubeSearchFallback(t *testing.T) {
	var pipedHits, innerTubeHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			pipedHits.Add(1)
			http.Error(w, "piped down", http.StatusBadGateway)
		case "/youtubei/v1/search":
			innerTubeHits.Add(1)
			if r.URL.Query().Get("prettyPrint") != "false" {
				t.Errorf("prettyPrint = %q", r.URL.Query().Get("prettyPrint"))
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "Chrome/131") {
				t.Errorf("InnerTube UA = %q", r.Header.Get("User-Agent"))
			}
			var body struct {
				Query   string `json:"query"`
				Context struct {
					Client map[string]any `json:"client"`
				} `json:"context"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Query != "documentary" || body.Context.Client["clientName"] != "WEB" {
				t.Errorf("InnerTube search body = %+v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"contents": map[string]any{"twoColumnSearchResultsRenderer": map[string]any{"primaryContents": map[string]any{
					"sectionListRenderer": map[string]any{"contents": []map[string]any{
						{"itemSectionRenderer": map[string]any{"contents": []map[string]any{
							{"videoRenderer": map[string]any{
								"videoId":    "abcdefghijk",
								"title":      map[string]any{"runs": []map[string]any{{"text": "Deep Documentary (2020)"}}},
								"ownerText":  map[string]any{"runs": []map[string]any{{"text": "Docs Channel"}}},
								"lengthText": map[string]any{"simpleText": "1:00:00"},
							}},
							{"videoRenderer": map[string]any{
								"videoId":            "shortreel01",
								"title":              map[string]any{"runs": []map[string]any{{"text": "Short clip"}}},
								"navigationEndpoint": map[string]any{"reelWatchEndpoint": map[string]any{"videoId": "shortreel01"}},
								"lengthText":         map[string]any{"simpleText": "0:30"},
							}},
						}}},
					}},
				}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := youtubeOptions(server.URL)
	opts.BaseURL = server.URL
	client := New(opts)
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "documentary", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if pipedHits.Load() != 1 || innerTubeHits.Load() != 1 {
		t.Fatalf("piped=%d innerTube=%d, want 1/1", pipedHits.Load(), innerTubeHits.Load())
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1 (short skipped): %+v", len(cards), cards)
	}
	card := cards[0]
	if card.ID != "youtube:abcdefghijk" || card.Title != "Deep Documentary (2020)" || card.Year != 2020 {
		t.Fatalf("unexpected card: %+v", card)
	}
	if card.PosterURL != "https://i.ytimg.com/vi/abcdefghijk/hqdefault.jpg" || card.SourceURL != "https://www.youtube.com/watch?v=abcdefghijk" {
		t.Fatalf("templates not applied: %+v", card)
	}
	if card.Overview != "Канал: Docs Channel" {
		t.Fatalf("overview = %q", card.Overview)
	}
}

// A valid InnerTube answer without videoRenderer entries is an empty result,
// not a provider failure.
func TestYouTubeInnerTubeEmptyResultIsNotAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			http.Error(w, "piped down", http.StatusBadGateway)
		case "/youtubei/v1/search":
			_, _ = w.Write([]byte(`{"contents":{"twoColumnSearchResultsRenderer":{"primaryContents":{"sectionListRenderer":{"contents":[]}}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := youtubeOptions(server.URL)
	opts.BaseURL = server.URL
	client := New(opts)
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "documentary", 5)
	if err != nil {
		t.Fatalf("empty InnerTube result must not be an error: %v", err)
	}
	if len(cards) != 0 {
		t.Fatalf("cards = %+v, want empty", cards)
	}
}

// The Piped requests use HTTPClient (split-tunnel/parser proxy) while the
// InnerTube fallback uses InnerTubeClient (SNI-fronted), so the fronted client
// never carries Piped traffic and vice versa.
func TestYouTubeProviderSeparateInnerTubeClient(t *testing.T) {
	var pipedHits, innerTubeHits atomic.Int32
	piped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pipedHits.Add(1)
		writePipedJSON(w, []map[string]any{
			{"url": "/watch?v=pipedvideo1", "type": "stream", "title": "Piped Video", "duration": 1800},
		})
	}))
	defer piped.Close()
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/search" {
			t.Errorf("InnerTube client received unexpected path %s", r.URL.Path)
		}
		innerTubeHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"contents": map[string]any{"twoColumnSearchResultsRenderer": map[string]any{"primaryContents": map[string]any{
				"sectionListRenderer": map[string]any{"contents": []map[string]any{
					{"itemSectionRenderer": map[string]any{"contents": []map[string]any{
						{"videoRenderer": map[string]any{
							"videoId":    "innertubvid1",
							"title":      map[string]any{"runs": []map[string]any{{"text": "InnerTube Video"}}},
							"lengthText": map[string]any{"simpleText": "30:00"},
						}},
					}}},
				}},
			}}},
		})
	}))
	defer inner.Close()

	opts := youtubeOptions(piped.URL)
	opts.BaseURL = inner.URL
	opts.HTTPClient = piped.Client()
	opts.InnerTubeClient = inner.Client()
	client := New(opts)
	cards, err := client.Search(context.Background(), "documentary", 5)
	if err != nil || len(cards) != 1 || cards[0].ID != "youtube:pipedvideo1" {
		t.Fatalf("piped search = %+v, %v", cards, err)
	}
	if pipedHits.Load() != 1 || innerTubeHits.Load() != 0 {
		t.Fatalf("piped=%d innerTube=%d, want 1/0", pipedHits.Load(), innerTubeHits.Load())
	}

	// Piped is down: the fallback must use the dedicated InnerTube client.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer dead.Close()
	opts2 := youtubeOptions(dead.URL)
	opts2.BaseURL = inner.URL
	opts2.HTTPClient = dead.Client()
	opts2.InnerTubeClient = inner.Client()
	client2 := New(opts2)
	cards, err = client2.Search(context.Background(), "documentary", 5)
	if err != nil || len(cards) != 1 || cards[0].ID != "youtube:innertubvid1" {
		t.Fatalf("InnerTube fallback = %+v, %v", cards, err)
	}
	if innerTubeHits.Load() != 1 {
		t.Fatalf("innerTube hits = %d, want 1", innerTubeHits.Load())
	}
}
