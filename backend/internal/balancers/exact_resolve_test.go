package balancers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestVKVideoExactMediaIDSkipsSearch(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			writeJSON(w, http.StatusOK, map[string]any{
				"type": "okay", "data": map[string]any{"access_token": "tok"},
			})
		case "/method/video.get":
			_ = r.ParseForm()
			if r.Form.Get("videos") != "100_456" {
				t.Errorf("video.get videos = %q", r.Form.Get("videos"))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"response": map[string]any{"items": []map[string]any{{
					"id": 456, "owner_id": 100, "title": "Матрица (1999)", "duration": 8000,
					"type": "video", "height": 1080,
					"files": map[string]any{
						"mp4_1080": "https://cdn.vk.example/video.mp4",
						"hls":      "https://cdn.vk.example/video.m3u8",
					},
				}}},
			})
		case "/method/catalog.getVideoSearchWeb2":
			searchCalls.Add(1)
			writeJSON(w, http.StatusOK, map[string]any{"response": map[string]any{"catalog_videos": []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewVKVideo(server.URL, server.URL+"/auth", "6287487", "vkvideo_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "vkvideo:100_456", Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("exact resolve: %v", err)
	}
	if len(options) == 0 || options[0].ProviderName != "vkvideo" || options[0].PlayURL == "" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0 for exact media_id", searchCalls.Load())
	}

	// SourceURL resolves exactly as well (vk.com/video<owner>_<id>).
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://vk.com/video100_456",
	}); err != nil {
		t.Fatalf("source_url resolve: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls after source_url = %d, want 0", searchCalls.Load())
	}

	// Invalid media_id falls back to the title search.
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "vkvideo:bad", Title: "Матрица", Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid media_id err = %v, want ErrNoMatch from search", err)
	}
	if searchCalls.Load() == 0 {
		t.Fatal("invalid media_id must fall back to search")
	}
}

func TestOKRuExactMediaIDSkipsSearch(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/video/") && r.URL.Path != "/video/search":
			id := strings.TrimPrefix(r.URL.Path, "/video/")
			if id != "456" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(okruDetailFixture(okruMetadataMap(map[string]any{
				"provider":       "UPLOADED_ODKL",
				"hlsManifestUrl": "https://cdn.okru.example/video.m3u8",
				"movie": map[string]any{
					"id": "456", "title": "Матрица (1999)", "width": 1920, "height": 1080,
					"isLive": false, "status": "OK",
				},
				"videos": []map[string]any{
					{"name": "hd", "url": "https://cdn.okru.example/video.mp4", "disallowed": false},
				},
			}))))
		case r.URL.Path == "/video/search":
			searchCalls.Add(1)
			_, _ = w.Write([]byte(okruSearchFixture()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewOKRu(server.URL, "okru_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "okru:456", Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("exact resolve: %v", err)
	}
	if len(options) == 0 || options[0].ProviderName != "okru" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0", searchCalls.Load())
	}

	// SourceURL ok.ru/video/<id> resolves exactly.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://ok.ru/video/456",
	}); err != nil {
		t.Fatalf("source_url resolve: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls after source_url = %d, want 0", searchCalls.Load())
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "okru:abc", Title: "Матрица", Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid media_id err = %v, want ErrNoMatch", err)
	}
	if searchCalls.Load() == 0 {
		t.Fatal("invalid media_id must fall back to search")
	}
}

func TestPeerTubeExactMediaIDSkipsSearch(t *testing.T) {
	const exactUUID = "11111111-1111-1111-1111-111111111111"
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/videos/"+exactUUID:
			_, _ = w.Write([]byte(peerTubeDetailJSON(exactUUID, "Documentary Film",
				[]map[string]any{
					{"fileUrl": "https://cdn.peertube.example/1080.mp4", "resolution": map[string]any{"id": 1080, "label": "1080p"}, "size": 1000},
				},
				[]map[string]any{
					{
						"playlistUrl": "https://cdn.peertube.example/hls/master.m3u8",
						"files":       []map[string]any{{"resolution": map[string]any{"id": 1080, "label": "1080p"}}},
					},
				},
				nil,
			)))
		case r.URL.Path == "/api/v1/search/videos":
			searchCalls.Add(1)
			_, _ = w.Write([]byte(peerTubeSearchJSON()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	adapter := NewPeerTube(server.URL, "peertube_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "peertube:" + host + ":" + exactUUID, Title: "Documentary Film", Category: "movies",
	})
	if err != nil {
		t.Fatalf("exact resolve: %v", err)
	}
	if len(options) == 0 || options[0].ProviderName != "peertube" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0", searchCalls.Load())
	}

	// SourceURL form resolves exactly too.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: server.URL + "/w/" + exactUUID,
	}); err != nil {
		t.Fatalf("source_url resolve: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls after source_url = %d, want 0", searchCalls.Load())
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "peertube:bad", Title: "Documentary Film", Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid media_id err = %v, want ErrNoMatch", err)
	}
	if searchCalls.Load() == 0 {
		t.Fatal("invalid media_id must fall back to search")
	}
}

func TestRutubeExactMediaIDSkipsSearch(t *testing.T) {
	const exactID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/play/options/"+exactID+"/":
			if r.Header.Get("Referer") != serverURLFromRequest(r)+"/video/"+exactID+"/" {
				t.Errorf("Referer = %q", r.Header.Get("Referer"))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"id": exactID, "is_licensed": true, "is_adult": false,
				"video_balancer": map[string]any{
					"default": serverURLFromRequest(r) + "/route/good.m3u8?guids=1_1920x1080_2",
				},
			})
		case r.URL.Path == "/route/good.m3u8":
			_, _ = fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080\n1080.m3u8\n")
		case r.URL.Path == "/api/search/video/":
			searchCalls.Add(1)
			writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewRutube(server.URL, "rutube_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "rutube:" + exactID, Title: "Матрица", Category: "movies",
	})
	if err != nil {
		t.Fatalf("exact resolve: %v", err)
	}
	if len(options) == 0 || options[0].ProviderName != "rutube" || options[0].SourceType != "hls" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0", searchCalls.Load())
	}

	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: "https://rutube.ru/video/" + exactID + "/",
	}); err != nil {
		t.Fatalf("source_url resolve: %v", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls after source_url = %d, want 0", searchCalls.Load())
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "rutube:bad", Title: "Матрица", Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid media_id err = %v, want ErrNoMatch", err)
	}
	if searchCalls.Load() == 0 {
		t.Fatal("invalid media_id must fall back to search")
	}
}

func TestIVIExactMediaIDSkipsSearch(t *testing.T) {
	var searchCalls atomic.Int32
	var lightCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/light/":
			lightCalls.Add(1)
			body := make([]byte, 512)
			n, _ := r.Body.Read(body)
			if !strings.Contains(string(body[:n]), `"contentid":123`) {
				t.Errorf("light body = %q", string(body[:n]))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"result": map[string]any{
					"id": 123,
					"files": []map[string]any{
						{"content_format": "h264_1080", "url": "https://cdn.ivi.example/123.mp4", "size_in_bytes": 100, "width": "1920", "height": "1080"},
					},
				},
			})
		case "/mobileapi/search/v7/":
			searchCalls.Add(1)
			writeJSON(w, http.StatusOK, map[string]any{"result": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewIVI(server.URL, "http://movie.opera.ivi.ru/", "ivi_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "ivi:123", Title: "Матрица", Category: "movies",
	})
	if err != nil {
		t.Fatalf("exact resolve: %v", err)
	}
	if len(options) == 0 || options[0].PlayURL != "https://cdn.ivi.example/123.mp4" || options[0].Quality != "1080p" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if searchCalls.Load() != 0 || lightCalls.Load() != 1 {
		t.Fatalf("search calls = %d, light calls = %d", searchCalls.Load(), lightCalls.Load())
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "ivi:bad", Title: "Матрица", Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid media_id err = %v, want ErrNoMatch", err)
	}
	if searchCalls.Load() == 0 {
		t.Fatal("invalid media_id must fall back to search")
	}
}
