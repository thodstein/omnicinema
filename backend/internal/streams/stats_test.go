package streams

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
