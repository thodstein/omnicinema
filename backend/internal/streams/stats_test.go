package streams

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestStreamerStatsReturnsLiveCacheState(t *testing.T) {
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Action != "list" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"hash":"` + hash + `","title":"Матрица","stat":3,"stat_string":"Torrent in DL",
			 "seeders":17,"peers":6,"download_speed":3145728,"upload_speed":1024,
			 "preloaded_bytes":104857600,"preload_size":209715200},
			{"hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","title":"Другой","stat":0}
		]`))
	}))
	defer server.Close()
	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))

	stats, found, err := streamer.Stats(context.Background(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if !found {
		t.Fatal("expected torrent to be found")
	}
	if stats.Stat != "3" || stats.StatString != "Torrent in DL" {
		t.Fatalf("unexpected stat fields: %+v", stats)
	}
	if stats.Seeders != 17 || stats.Peers != 6 {
		t.Fatalf("unexpected peers: %+v", stats)
	}
	if stats.DownloadSpeed != 3145728 || stats.PreloadedBytes != 104857600 || stats.PreloadSize != 209715200 {
		t.Fatalf("unexpected speeds/bytes: %+v", stats)
	}

	if _, found, err := streamer.Stats(context.Background(), "cccccccccccccccccccccccccccccccccccccccc"); err != nil || found {
		t.Fatalf("unknown hash: found=%v err=%v, want false,nil", found, err)
	}
	if _, _, err := streamer.Stats(context.Background(), "bad hash!"); !errors.Is(err, ErrInvalidTorrentHash) {
		t.Fatalf("invalid hash err = %v, want ErrInvalidTorrentHash", err)
	}
	empty := NewStreamer(NewTorrServer("", nil))
	if _, _, err := empty.Stats(context.Background(), hash); err == nil {
		t.Fatal("expected error for empty TORRSERVER_URL")
	}
}

func TestStreamerStatsPropagatesTorrServerErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))
	if _, _, err := streamer.Stats(context.Background(), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
		t.Fatal("expected TorrServer error")
	}
}

func TestStreamerStopValidatesAndNormalizesHash(t *testing.T) {
	var mu sync.Mutex
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Action string `json:"action"`
			Hash   string `json:"hash"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload.Action != "drop" {
			http.Error(w, "bad action", http.StatusBadRequest)
			return
		}
		mu.Lock()
		received = append(received, payload.Hash)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))

	for _, invalid := range []string{"", "   ", "short", "bad hash!", strings.Repeat("a", 65), "hash/with/slash"} {
		if err := streamer.Stop(context.Background(), invalid); !errors.Is(err, ErrInvalidTorrentHash) {
			t.Fatalf("Stop(%q) err = %v, want ErrInvalidTorrentHash", invalid, err)
		}
	}
	mu.Lock()
	if len(received) != 0 {
		mu.Unlock()
		t.Fatalf("invalid hashes must not reach TorrServer: %v", received)
	}
	mu.Unlock()

	upper := "  ABCDEF0123456789ABCDEF0123456789ABCDEF01  "
	if err := streamer.Stop(context.Background(), upper); err != nil {
		t.Fatalf("Stop(valid): %v", err)
	}
	// Idempotent repeated stop.
	if err := streamer.Stop(context.Background(), upper); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[0] != "abcdef0123456789abcdef0123456789abcdef01" || received[1] != received[0] {
		t.Fatalf("received hashes = %v, want lowercase hash twice", received)
	}

	noClient := NewStreamer(nil)
	if err := noClient.Stop(context.Background(), "abcdef0123456789abcdef0123456789abcdef01"); err == nil {
		t.Fatal("Stop without TorrServer client must fail")
	}
}

func TestNormalizeTorrentHash(t *testing.T) {
	hash, err := NormalizeTorrentHash("  AbCdEf01  ")
	if err != nil || hash != "abcdef01" {
		t.Fatalf("NormalizeTorrentHash = %q, %v", hash, err)
	}
	if _, err := NormalizeTorrentHash(""); !errors.Is(err, ErrInvalidTorrentHash) {
		t.Fatalf("empty hash err = %v", err)
	}
}
