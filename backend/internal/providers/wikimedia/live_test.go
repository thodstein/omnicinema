package wikimedia

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveWikimediaProvider searches the real Commons API.
// Enabled by OMNICINEMA_LIVE_WIKIMEDIA ("1" uses https://commons.wikimedia.org,
// any other value is used as the manifest base_url).
func TestLiveWikimediaProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_WIKIMEDIA"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_WIKIMEDIA не задан")
	}
	if base == "1" {
		base = "https://commons.wikimedia.org"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := New(Options{
		ID:         "wikimedia",
		BaseURL:    base,
		ShelfTitle: "Викисклад",
		HTTPClient: &http.Client{Timeout: 25 * time.Second},
	})
	// CirrusSearch occasionally answers cirrussearch-too-busy-error for a
	// while; the provider retries once per call and the live test repeats a
	// few calls to prove the retry path against the real API.
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		cards, err := client.Search(ctx, "matrix", 5)
		if err == nil && len(cards) > 0 {
			first := cards[0]
			if !strings.HasPrefix(first.ID, "wikimedia:File:") || first.Title == "" {
				t.Fatalf("unexpected live card: %+v", first)
			}
			t.Logf("Wikimedia provider live OK: %d cards, first=%s (%d) %s poster=%s",
				len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL)
			return
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("live Wikimedia provider search: %v", lastErr)
	}
	t.Fatal("live Wikimedia provider search returned no cards")
}
