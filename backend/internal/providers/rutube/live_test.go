package rutube

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveRutubeProvider searches the real Rutube search API.
// Enabled by OMNICINEMA_LIVE_RUTUBE_BASE ("1" uses https://rutube.ru).
func TestLiveRutubeProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_RUTUBE_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_RUTUBE_BASE не задан")
	}
	if base == "1" {
		base = "https://rutube.ru"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "rutube",
		BaseURL:           base,
		Query:             "фильм",
		ShelfTitle:        "RuTube",
		SourceURLTemplate: "https://rutube.ru/video/{video_id}/",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "фильм", 5)
	if err != nil {
		t.Fatalf("live RuTube provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live RuTube provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "rutube:") || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("RuTube provider live OK: %d cards, first=%s (%d) %s", len(cards), first.Title, first.Year, first.SourceURL)
}
