package animevost

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveAnimeVostProvider searches the real AnimeVost catalog.
// Enabled by OMNICINEMA_LIVE_ANIMEVOST ("1" uses https://api.animevost.org,
// any other value is used as the manifest base_url).
func TestLiveAnimeVostProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ANIMEVOST"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_ANIMEVOST не задан")
	}
	if base == "1" {
		base = "https://api.animevost.org"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "animevost",
		BaseURL:           base,
		ShelfTitle:        "АнимеВост",
		SourceURLTemplate: "https://animevost.org/watch/{video_id}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "naruto", 5)
	if err != nil {
		t.Fatalf("live AnimeVost provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live AnimeVost provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "animevost:") || first.SourceURL == "" || first.Title == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	homeCards, homeErr := New(Options{ID: "animevost", BaseURL: base, ShelfTitle: "АнимеВост"}).Home(ctx, "doramas")
	if homeErr != nil {
		t.Fatalf("live AnimeVost provider home: %v", homeErr)
	}
	if len(homeCards) != 1 || len(homeCards[0].Items) == 0 {
		t.Fatalf("live AnimeVost provider home returned no cards: %+v", homeCards)
	}
	t.Logf("AnimeVost provider live OK: %d cards, first=%s (%d) %s poster=%s; home=%d cards",
		len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL, len(homeCards[0].Items))
}
