package nasa

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveNASAProvider searches the real NASA Image and Video Library API.
// Enabled by OMNICINEMA_LIVE_NASA ("1" uses https://images-api.nasa.gov, any
// other value is used as the manifest base_url).
func TestLiveNASAProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_NASA"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_NASA не задан")
	}
	if base == "1" {
		base = "https://images-api.nasa.gov"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "nasa",
		BaseURL:           base,
		Query:             "apollo",
		ShelfTitle:        "NASA",
		SourceURLTemplate: "https://images.nasa.gov/details/{video_id}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "apollo", 5)
	if err != nil {
		t.Fatalf("live NASA provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live NASA provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "nasa:") || first.Title == "" || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("NASA provider live OK: %d cards, first=%s (%d) %s poster=%s",
		len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL)
}
