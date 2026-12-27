package dailymotion

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveDailymotionSearch(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_DAILYMOTION") == "" {
		t.Skip("OMNICINEMA_LIVE_DAILYMOTION не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := New("dailymotion_concerts", "https://api.dailymotion.com", "https://www.dailymotion.com", "concerts", "concert", "Концерты", "live concert", &http.Client{Timeout: 15 * time.Second})
	cards, err := client.Search(ctx, "live concert", 2)
	if err != nil {
		t.Fatalf("live Dailymotion search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live Dailymotion search returned no cards")
	}
	if cards[0].SourceURL == "" || cards[0].PosterURL == "" || cards[0].Category != "concerts" {
		t.Fatalf("unexpected live card: %+v", cards[0])
	}
	t.Logf("Dailymotion live OK: %s (%d) url=%s", cards[0].Title, cards[0].Year, cards[0].SourceURL)
}
