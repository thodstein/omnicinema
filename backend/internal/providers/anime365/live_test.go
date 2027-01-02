package anime365

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveAnime365Provider searches the real Smotret-Anime API.
// Enabled by OMNICINEMA_LIVE_ANIME365 ("1" uses https://smotret-anime.online/api,
// any other value is used as the manifest base_url).
func TestLiveAnime365Provider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ANIME365"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_ANIME365 не задан")
	}
	if base == "1" {
		base = "https://smotret-anime.online/api"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:         "anime365",
		BaseURL:    base,
		ShelfTitle: "Anime365",
		HTTPClient: &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "frieren", 5)
	if err != nil {
		t.Fatalf("live anime365 provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live anime365 provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "anime365:") || first.Title == "" || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	shelves, err := client.Home(ctx, "doramas")
	if err != nil {
		t.Fatalf("live anime365 provider home: %v", err)
	}
	if len(shelves) == 0 || len(shelves[0].Items) == 0 {
		t.Fatal("live anime365 provider home returned no cards")
	}
	t.Logf("Anime365 provider live OK: search=%d cards, first=%s (%d) %s poster=%s; home=%d cards",
		len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL, len(shelves[0].Items))
}
