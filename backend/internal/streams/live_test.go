package streams

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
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

func liveTorrentBaseURL(envName, defaultURL string) string {
	value := strings.TrimSpace(os.Getenv(envName))
	if value == "" {
		return ""
	}
	if value == "1" {
		return defaultURL
	}
	return value
}

// TestLiveResolverWithKnabenApibay verifies the standalone delivery path: a
// resolver with only the public key-free aggregators (no Prowlarr/JacRed)
// returns ranked torrent options within the manifest timeout.
func TestLiveResolverWithKnabenApibay(t *testing.T) {
	knabenBase := liveTorrentBaseURL("OMNICINEMA_LIVE_KNABEN_BASE", "https://api.knaben.org")
	apibayBase := liveTorrentBaseURL("OMNICINEMA_LIVE_APIBAY_BASE", "https://apibay.org")
	if knabenBase == "" && apibayBase == "" {
		t.Skip("OMNICINEMA_LIVE_KNABEN_BASE/OMNICINEMA_LIVE_APIBAY_BASE не заданы")
	}
	httpClient := &http.Client{Timeout: 15 * time.Second}
	var searchers []torrents.Searcher
	if knabenBase != "" {
		searchers = append(searchers, torrents.NewKnaben(knabenBase, "knaben_public", httpClient))
	}
	if apibayBase != "" {
		searchers = append(searchers, torrents.NewApibay(apibayBase, "apibay_public", httpClient))
	}
	tracker := health.NewTracker(3, time.Minute)
	resolver := NewResolver(searchers, tracker, 4500*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started := time.Now()
	options, err := resolver.Resolve(ctx, ResolveRequest{Title: "Matrix"})
	if err != nil {
		t.Fatalf("live Resolve: %v", err)
	}
	var top *StreamOption
	torrentOptions := 0
	for i := range options {
		if options[i].SourceType != "torrent" || options[i].MagnetURI == nil || *options[i].MagnetURI == "" {
			continue
		}
		torrentOptions++
		if top == nil {
			top = &options[i]
		}
	}
	if torrentOptions == 0 {
		t.Fatalf("live Resolve returned no torrent options: %+v", options)
	}
	for _, searcher := range searchers {
		state, ok := tracker.Get(searcher.ID())
		if !ok || state.ConsecutiveFailures != 0 {
			t.Fatalf("searcher %s failed in live resolve: %+v", searcher.ID(), state)
		}
	}
	t.Logf("live Resolve OK: %d torrent options in %v; top: provider=%q title=%q seeders=%d source_id=%s",
		torrentOptions, time.Since(started).Round(time.Millisecond), top.ProviderName, top.Title, *top.Seeders, top.SourceID)
}
