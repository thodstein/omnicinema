package dailymotion

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveDailymotionSearch(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_DAILYMOTION") == "" {
		t.Skip("OMNICINEMA_LIVE_DAILYMOTION не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const playerBase = "https://cdndirector.dailymotion.com"
	httpClient := &http.Client{Timeout: 15 * time.Second}
	client := New("dailymotion_concerts", "https://api.dailymotion.com", playerBase, "concerts", "concert", "Концерты", "live concert", httpClient)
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
	t.Logf("Dailymotion live search OK: %s (%d) url=%s", cards[0].Title, cards[0].Year, cards[0].SourceURL)

	// Player metadata must be reachable through cdndirector.dailymotion.com
	// (www.dailymotion.com is unreachable from RU networks).
	id := strings.TrimPrefix(cards[0].ID, "dailymotion:")
	if id == "" || id == cards[0].ID {
		t.Fatalf("unexpected card id: %q", cards[0].ID)
	}
	metaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, playerBase+"/player/metadata/video/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	metaReq.Header.Set("Accept", "application/json")
	metaReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := httpClient.Do(metaReq)
	if err != nil {
		t.Fatalf("live Dailymotion metadata: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live Dailymotion metadata HTTP %d", resp.StatusCode)
	}
	t.Logf("Dailymotion live metadata OK: %s status=%d", playerBase, resp.StatusCode)
}
