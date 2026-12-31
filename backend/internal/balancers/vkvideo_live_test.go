package balancers

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// TestLiveVKVideo performs a real anonymous VK Video search/resolve and probes
// the returned stream URL with a ranged GET (200/206). Disabled unless
// OMNICINEMA_LIVE_VKVIDEO_BASE is set ("1" uses the manifest defaults).
func TestLiveVKVideo(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VKVIDEO_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_VKVIDEO_BASE не задан")
	}
	if base == "1" {
		base = "https://web.api.vk.ru"
	}
	auth := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VKVIDEO_AUTH"))
	if auth == "" {
		auth = "https://login.vk.ru/?act=get_anonym_token"
	}
	clientID := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VKVIDEO_CLIENT_ID"))
	if clientID == "" {
		clientID = "6287487"
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VKVIDEO_TITLE"))
	if title == "" {
		title = "Матрица"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	adapter := NewVKVideo(base, auth, clientID, "vkvideo_adapter", &http.Client{Timeout: 25 * time.Second})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: title, OriginalTitle: "The Matrix", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("VK Video live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("VK Video live: no options")
	}
	opt := options[0]
	t.Logf("VK Video live OK: %d options, first=%s %s play=%s fallbacks=%d",
		len(options), opt.Quality, opt.SourceType, opt.PlayURL[:minIntLive(len(opt.PlayURL), 80)], len(opt.FallbackURLs))
	probeLiveStream(ctx, t, opt)
}

func minIntLive(a, b int) int {
	if a < b {
		return a
	}
	return b
}
