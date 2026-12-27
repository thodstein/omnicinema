package streams

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveTorrServer(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_TORRSERVER_URL")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_TORRSERVER_URL не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := NewTorrServer(baseURL, &http.Client{Timeout: 20 * time.Second})
	list, err := client.List(ctx)
	if err != nil {
		t.Fatalf("TorrServer /torrents: %v", err)
	}
	t.Logf("TorrServer live OK: list returned %d items", len(list))
	if url := client.StreamURL("0123456789abcdef0123456789abcdef01234567", 0); url == "" {
		t.Fatal("StreamURL must not be empty")
	}
	magnet := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_MAGNET"))
	if magnet == "" {
		t.Skip("OMNICINEMA_LIVE_MAGNET не задан — проверка add/stream/stop пропущена")
	}
	streamer := NewStreamer(client)
	result, err := streamer.Stream(ctx, StreamRequest{MagnetURI: magnet, DeviceClass: "mobile"})
	if err != nil {
		t.Fatalf("live Streamer.Stream: %v", err)
	}
	t.Logf("TorrServer live stream OK: hash=%s title=%q file_index=%d files=%d profile=%s", result.Hash, result.Title, result.FileIndex, len(result.Files), result.Profile.DeviceClass)
	if result.FileIndex <= 0 {
		t.Fatalf("expected auto-selected file index, got %d (files=%+v)", result.FileIndex, result.Files)
	}
	if !strings.Contains(result.StreamURL, "link="+result.Hash) || !strings.Contains(result.StreamURL, "index=") {
		t.Fatalf("unexpected stream URL: %q", result.StreamURL)
	}
	// Verify the generated URL is accepted by TorrServer (stream endpoint).
	probeCtx, probeCancel := context.WithTimeout(ctx, 10*time.Second)
	defer probeCancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, result.StreamURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("live stream URL probe: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live stream URL %s returned HTTP %d", result.StreamURL, resp.StatusCode)
	}
	if err := streamer.Stop(ctx, result.Hash); err != nil {
		t.Fatalf("live Streamer.Stop: %v", err)
	}
	after, err := client.List(ctx)
	if err != nil {
		t.Fatalf("list after stop: %v", err)
	}
	for _, item := range after {
		if strings.EqualFold(item.Hash, result.Hash) {
			t.Fatalf("torrent %s must be removed after Stop", result.Hash)
		}
	}
	t.Logf("TorrServer live stop OK: remaining=%d", len(after))
}
