package balancers

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// TestLiveYouTube exercises the real Piped search instances and the InnerTube
// player endpoint through the SNI-fronted chain-verified client. It never
// downloads googlevideo streams (blocked from RU without VPN). Enabled by
// OMNICINEMA_LIVE_YOUTUBE (any non-empty value).
func TestLiveYouTube(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE")) == "" {
		t.Skip("OMNICINEMA_LIVE_YOUTUBE не задан")
	}
	sni := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_SNI"))
	if sni == "" {
		sni = "www.google.com"
	}
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_BASE"))
	if base == "" {
		base = "https://www.youtube.com"
	}
	instances := []string{"https://api.piped.private.coffee", "https://pipedapi.ducks.party"}
	if raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_INSTANCES")); raw != "" {
		instances = nil
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				instances = append(instances, trimmed)
			}
		}
	}
	playerClient, err := transport.NewSNIFrontedChainClient(sni, 30*time.Second)
	if err != nil {
		t.Fatalf("NewSNIFrontedChainClient: %v", err)
	}
	adapter := NewYouTube(base, instances, "youtube_adapter", liveClient(25*time.Second), playerClient)
	adapter.SetCategories([]string{"movies", "series", "concerts", "clips"})

	searchCtx, searchCancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer searchCancel()
	items, err := adapter.pipedSearch(searchCtx, "documentary")
	if err != nil {
		t.Fatalf("live Piped search: %v", err)
	}
	ids := 0
	var sampleID string
	for _, item := range items {
		if id := youtubeIDFromPipedURL(item.URL); id != "" {
			ids++
			if sampleID == "" {
				sampleID = id
			}
		}
	}
	if ids == 0 {
		t.Fatalf("live Piped search returned no video ids: %+v", items)
	}
	t.Logf("YouTube live Piped search OK: %d items, %d ids, sample=%s", len(items), ids, sampleID)

	// The InnerTube WEB search fallback (used when every Piped instance is
	// down) must answer on its own as well.
	innerCtx, innerCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer innerCancel()
	innerItems, err := adapter.innertubeSearch(innerCtx, "documentary")
	if err != nil {
		t.Fatalf("live InnerTube search: %v", err)
	}
	innerIDs := 0
	for _, item := range innerItems {
		if id := youtubeIDFromPipedURL(item.URL); id != "" {
			innerIDs++
		}
	}
	if innerIDs == 0 {
		t.Fatalf("live InnerTube search returned no video ids: %+v", innerItems)
	}
	t.Logf("YouTube live InnerTube search OK: %d items, %d ids", len(innerItems), innerIDs)

	playCtx, playCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer playCancel()
	videoID := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_VIDEO_ID"))
	if videoID == "" {
		videoID = "dQw4w9WgXcQ"
	}
	options, err := adapter.SearchRequest(playCtx, streams.ResolveRequest{
		MediaID: "youtube:" + videoID, Title: "Live YouTube check",
	})
	if err != nil {
		t.Fatalf("live InnerTube player %s: %v", videoID, err)
	}
	if len(options) == 0 {
		t.Fatal("live InnerTube player returned no options")
	}
	for _, opt := range options {
		if !strings.HasPrefix(opt.PlayURL, "http") || opt.ProviderName != "YouTube" || opt.SourceType == "" {
			t.Fatalf("unexpected live option: %+v", opt)
		}
	}
	t.Logf("YouTube live InnerTube OK: %d options, first=%s %s play=%s fallbacks=%d",
		len(options), options[0].Quality, options[0].SourceType,
		options[0].PlayURL[:minIntLive(len(options[0].PlayURL), 90)], len(options[0].FallbackURLs))
	probeLiveStream(playCtx, t, options[0])
}
