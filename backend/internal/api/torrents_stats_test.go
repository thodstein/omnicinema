package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestTorrentStatsEndpoint(t *testing.T) {
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	torr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Action != "list" {
			http.Error(w, "bad action", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"hash":"` + hash + `","title":"Фильм","stat":3,"stat_string":"Torrent in DL","seeders":9,"peers":2,"download_speed":2048,"preloaded_bytes":50,"preload_size":100}]`))
	}))
	defer torr.Close()

	router := NewRouter(Deps{
		Token:    "test-token",
		Streamer: streams.NewStreamer(streams.NewTorrServer(torr.URL, torr.Client())),
	})
	apiSrv := httptest.NewServer(router)
	defer apiSrv.Close()

	get := func(path, token string) (int, map[string]any) {
		req, _ := http.NewRequest(http.MethodGet, apiSrv.URL+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		var payload map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&payload)
		return resp.StatusCode, payload
	}

	if status, _ := get("/api/v1/torrents/stats?hash="+hash, ""); status != http.StatusUnauthorized {
		t.Fatalf("без токена status=%d, want 401", status)
	}
	status, payload := get("/api/v1/torrents/stats?hash="+hash, "test-token")
	if status != http.StatusOK {
		t.Fatalf("status=%d payload=%v, want 200", status, payload)
	}
	if payload["hash"] != hash {
		t.Fatalf("hash=%v", payload["hash"])
	}
	stats, ok := payload["cache_stats"].(map[string]any)
	if !ok {
		t.Fatalf("cache_stats=%v", payload["cache_stats"])
	}
	if stats["stat_string"] != "Torrent in DL" || stats["seeders"] != float64(9) {
		t.Fatalf("unexpected cache_stats: %v", stats)
	}

	if status, _ := get("/api/v1/torrents/stats", "test-token"); status != http.StatusBadRequest {
		t.Fatalf("без hash status=%d, want 400", status)
	}
	if status, _ := get("/api/v1/torrents/stats?hash=bad%20hash", "test-token"); status != http.StatusBadRequest {
		t.Fatalf("некорректный hash status=%d, want 400", status)
	}
	if status, _ := get("/api/v1/torrents/stats?hash=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "test-token"); status != http.StatusNotFound {
		t.Fatalf("неизвестный torrent status=%d, want 404", status)
	}

	// TorrServer unavailable -> 502.
	torr.Close()
	if status, _ := get("/api/v1/torrents/stats?hash="+hash, "test-token"); status != http.StatusBadGateway {
		t.Fatalf("недоступный TorrServer status=%d, want 502", status)
	}

	// Streamer not configured -> 503.
	routerNoStreamer := NewRouter(Deps{Token: "test-token"})
	srv2 := httptest.NewServer(routerNoStreamer)
	defer srv2.Close()
	req, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/v1/torrents/stats?hash="+hash, nil)
	req.Header.Set("Authorization", "Bearer test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET no streamer: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("без Streamer status=%d, want 503", resp.StatusCode)
	}
}
