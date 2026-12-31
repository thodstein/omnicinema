package vkvideo

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveVKVideoProvider searches public VK Video via the anonymous API.
// Enabled by OMNICINEMA_LIVE_VKVIDEO_BASE ("1" uses the manifest defaults).
func TestLiveVKVideoProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VKVIDEO_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_VKVIDEO_BASE не задан")
	}
	if base == "1" {
		base = "https://web.api.vk.ru"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "vkvideo",
		BaseURL:           base,
		AuthURL:           "https://login.vk.ru/?act=get_anonym_token",
		ClientID:          "6287487",
		Query:             "фильм",
		ShelfTitle:        "VK Видео",
		SourceURLTemplate: "https://vk.com/video{owner_id}_{video_id}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "фильм", 5)
	if err != nil {
		t.Fatalf("live VK Video provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live VK Video provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "vkvideo:") || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("VK Video provider live OK: %d cards, first=%s (%d) %s", len(cards), first.Title, first.Year, first.SourceURL)
}
