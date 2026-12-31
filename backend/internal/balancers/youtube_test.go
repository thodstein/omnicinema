package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func youtubeTestPlayerResponse(status string, withFormats bool) map[string]any {
	response := map[string]any{
		"playabilityStatus": map[string]any{"status": status},
		"videoDetails": map[string]any{
			"title": "Матрица (1999)", "author": "Movie Channel", "lengthSeconds": "8000",
		},
	}
	if withFormats {
		response["streamingData"] = map[string]any{
			"formats": []map[string]any{
				{"itag": 18, "url": "https://rr1---sn.googlevideo.com/videoplayback?itag=18", "mimeType": `video/mp4; codecs="avc1"`, "height": 360, "bitrate": 500000},
				{"itag": 22, "url": "https://rr1---sn.googlevideo.com/videoplayback?itag=22", "mimeType": `video/mp4; codecs="avc1"`, "height": 720, "bitrate": 1500000},
				{"itag": 999, "url": "javascript:alert(1)", "mimeType": "video/mp4", "height": 1080},
			},
			"adaptiveFormats": []map[string]any{
				{"itag": 137, "mimeType": "video/mp4", "height": 1080},
			},
			"hlsManifestUrl": "https://manifest.googlevideo.com/api/manifest/hls_variant/index.m3u8",
		}
		response["captions"] = map[string]any{
			"playerCaptionsTracklistRenderer": map[string]any{
				"captionTracks": []map[string]any{{"languageCode": "ru", "kind": "asr"}},
			},
		}
	}
	return response
}

func TestYouTubeExactMediaIDResolvesFormats(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			searchCalls.Add(1)
			http.Error(w, "Piped search must not be called for exact media_id", http.StatusBadRequest)
		case "/youtubei/v1/player":
			if r.URL.Query().Get("prettyPrint") != "false" {
				t.Errorf("prettyPrint = %q", r.URL.Query().Get("prettyPrint"))
			}
			if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-YouTube-Client-Name") != "28" ||
				!strings.Contains(r.Header.Get("User-Agent"), "oculus") {
				t.Errorf("unexpected headers: %+v", r.Header)
			}
			var body struct {
				VideoID string `json:"videoId"`
				Context struct {
					Client map[string]any `json:"client"`
				} `json:"context"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			if body.VideoID != "dQw4w9WgXcQ" || body.Context.Client["clientName"] != "ANDROID_VR" {
				t.Errorf("unexpected body: %+v", body)
			}
			_ = json.NewEncoder(w).Encode(youtubeTestPlayerResponse("OK", true))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewYouTube(server.URL, []string{server.URL}, "youtube_adapter", server.Client(), server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "youtube:dQw4w9WgXcQ", Category: "concerts",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("Piped search called %d times for exact media_id", searchCalls.Load())
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3 (hls + 720p + 360p): %+v", len(options), options)
	}
	hls := options[0]
	if hls.SourceType != "hls" || hls.Quality != "1080p" || hls.ProviderName != "YouTube" ||
		hls.SourceID != "youtube:dQw4w9WgXcQ:hls" ||
		hls.PlayURL != "https://manifest.googlevideo.com/api/manifest/hls_variant/index.m3u8" {
		t.Fatalf("unexpected HLS option: %+v", hls)
	}
	if !strings.Contains(hls.Headers["User-Agent"], "oculus") || !hls.HasRUSubs || hls.Title != "Матрица (1999)" {
		t.Fatalf("unexpected HLS metadata: %+v", hls)
	}
	if len(hls.FallbackURLs) != 2 || !strings.Contains(hls.FallbackURLs[0], "itag=22") {
		t.Fatalf("HLS fallbacks = %v", hls.FallbackURLs)
	}
	mp4 := options[1]
	if mp4.SourceType != "mp4" || mp4.Quality != "720p" || mp4.SourceID != "youtube:dQw4w9WgXcQ:mp4:22" ||
		mp4.PlayURL != "https://rr1---sn.googlevideo.com/videoplayback?itag=22" {
		t.Fatalf("unexpected 720p option: %+v", mp4)
	}
	if len(mp4.FallbackURLs) != 2 || mp4.FallbackURLs[0] != hls.PlayURL {
		t.Fatalf("720p fallbacks = %v", mp4.FallbackURLs)
	}
	sd := options[2]
	if sd.SourceType != "mp4" || sd.Quality != "SD" || sd.SourceID != "youtube:dQw4w9WgXcQ:mp4:18" {
		t.Fatalf("unexpected 360p option: %+v", sd)
	}

	// SourceURL (youtu.be) resolves the same id without Piped search.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://youtu.be/dQw4w9WgXcQ",
	}); err != nil {
		t.Fatalf("SourceURL resolve: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("Piped search must not be called for YouTube URL")
	}
}

func TestYouTubePipedSearchAndClientFallback(t *testing.T) {
	var searchCalls atomic.Int32
	var mu sync.Mutex
	var clientOrder []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			searchCalls.Add(1)
			if r.URL.Query().Get("q") != "Матрица" || r.URL.Query().Get("filter") != "videos" {
				t.Errorf("unexpected Piped query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"url": "/watch?v=matrix12345", "type": "stream", "title": "Матрица (1999)", "duration": 8000},
					{"url": "/watch?v=trailer1234", "type": "stream", "title": "Матрица (1999) трейлер", "duration": 120},
					{"url": "/watch?v=short123456", "type": "stream", "title": "Матрица", "duration": 20},
					{"url": "/watch?v=other123456", "type": "stream", "title": "Другой фильм", "duration": 8000},
				},
			})
		case "/youtubei/v1/player":
			headerName := r.Header.Get("X-YouTube-Client-Name")
			var body struct {
				VideoID string `json:"videoId"`
				Context struct {
					Client map[string]any `json:"client"`
				} `json:"context"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.VideoID != "matrix12345" {
				t.Errorf("player videoId = %q", body.VideoID)
			}
			mu.Lock()
			clientOrder = append(clientOrder, headerName)
			mu.Unlock()
			switch headerName {
			case "28":
				if body.Context.Client["clientName"] != "ANDROID_VR" {
					t.Errorf("VR client context = %v", body.Context.Client)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"playabilityStatus": map[string]any{"status": "UNPLAYABLE", "reason": "Video unavailable"},
				})
			case "3":
				if body.Context.Client["clientName"] != "ANDROID" {
					t.Errorf("Android client context = %v", body.Context.Client)
				}
				_ = json.NewEncoder(w).Encode(youtubeTestPlayerResponse("OK", true))
			default:
				t.Errorf("unexpected client %q", headerName)
				http.Error(w, "unexpected client", http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewYouTube(server.URL, []string{server.URL}, "youtube_adapter", server.Client(), server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if searchCalls.Load() != 1 {
		t.Fatalf("search calls = %d, want 1", searchCalls.Load())
	}
	if len(options) == 0 || options[0].SourceType != "hls" {
		t.Fatalf("unexpected options: %+v", options)
	}
	mu.Lock()
	order := append([]string(nil), clientOrder...)
	mu.Unlock()
	if len(order) != 2 || order[0] != "28" || order[1] != "3" {
		t.Fatalf("client order = %v, want [28 3]", order)
	}
	if options[0].Title != "Матрица (1999)" || !strings.Contains(options[0].Headers["User-Agent"], "com.google.android.youtube/21.26.364") {
		t.Fatalf("unexpected option metadata: %+v", options[0])
	}
}

func TestYouTubeAllClientsNotOKIsNoMatch(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searchCalls.Add(1)
			http.Error(w, "not expected", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"playabilityStatus": map[string]any{"status": "LOGIN_REQUIRED", "reason": "Sign in"},
		})
	}))
	defer server.Close()
	adapter := NewYouTube(server.URL, []string{server.URL}, "youtube_adapter", server.Client(), server.Client())
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "youtube:dQw4w9WgXcQ"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search must not be called without title")
	}

	// Playability OK but no formats also maps to ErrNoMatch.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(youtubeTestPlayerResponse("OK", false))
	}))
	defer empty.Close()
	adapter = NewYouTube(empty.URL, []string{empty.URL}, "youtube_adapter", empty.Client(), empty.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "youtube:dQw4w9WgXcQ"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("no formats err = %v, want ErrNoMatch", err)
	}
}

func TestYouTubeErrorsTimeoutAndConfig(t *testing.T) {
	if _, err := NewYouTube("", nil, "youtube_adapter", nil, nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url err = %v", err)
	}
	if _, err := NewYouTube("https://www.youtube.com", nil, "youtube_adapter", nil, nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil || !strings.Contains(err.Error(), "instances") {
		t.Fatalf("missing instances err = %v", err)
	}
	adapter := NewYouTube("https://www.youtube.com", []string{"https://piped.example"}, "youtube_adapter", nil, nil)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "пустой запрос") {
		t.Fatalf("empty request err = %v", err)
	}

	server500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server500.Close()
	adapter = NewYouTube(server500.URL, []string{server500.URL}, "youtube_adapter", server500.Client(), server500.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "youtube:dQw4w9WgXcQ"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("HTTP 500 err = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	adapter = NewYouTube(slow.URL, []string{slow.URL}, "youtube_adapter", slow.Client(), slow.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "youtube:dQw4w9WgXcQ"}); err == nil {
		t.Fatal("timeout must fail")
	}
}

func TestYouTubePipedFailoverAndCooldown(t *testing.T) {
	var deadHits atomic.Int32
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadHits.Add(1)
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer dead.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
				{"url": "/watch?v=matrix12345", "type": "stream", "title": "Матрица (1999)", "duration": 8000},
			}})
		case "/youtubei/v1/player":
			_ = json.NewEncoder(w).Encode(youtubeTestPlayerResponse("OK", true))
		default:
			http.NotFound(w, r)
		}
	}))
	defer good.Close()
	adapter := NewYouTube(good.URL, []string{dead.URL, good.URL}, "youtube_adapter", good.Client(), good.Client())
	req := streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"}
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if deadHits.Load() != 1 {
		t.Fatalf("dead hits = %d, want 1", deadHits.Load())
	}
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if deadHits.Load() != 1 {
		t.Fatalf("dead instance must stay cooled down, hits = %d", deadHits.Load())
	}
}

func TestYouTubeAppliesToAndCategories(t *testing.T) {
	adapter := NewYouTube("https://www.youtube.com", []string{"https://piped.example"}, "youtube_adapter", nil, nil)
	if adapter.ID() != "youtube_adapter" {
		t.Fatalf("ID = %q", adapter.ID())
	}
	if adapter.AppliesTo(streams.ResolveRequest{ProfileType: "kids", Category: "movies"}) {
		t.Fatal("kids profile must be rejected")
	}
	for _, category := range []string{"movies", "series", "concerts", "clips", ""} {
		if !adapter.AppliesTo(streams.ResolveRequest{Category: category}) {
			t.Fatalf("category %q must be allowed by default", category)
		}
	}
	adapter.SetCategories([]string{"movies"})
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "movies"}) {
		t.Fatal("movies must be allowed after SetCategories")
	}
	if adapter.AppliesTo(streams.ResolveRequest{Category: "clips"}) {
		t.Fatal("clips must be rejected after SetCategories([movies])")
	}
}
