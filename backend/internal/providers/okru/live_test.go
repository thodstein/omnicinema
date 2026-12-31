package okru

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveOKRuProvider searches real OK.ru video search pages.
// Enabled by OMNICINEMA_LIVE_OKRU_BASE ("1" uses https://ok.ru).
func TestLiveOKRuProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_OKRU_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_OKRU_BASE не задан")
	}
	if base == "1" {
		base = "https://ok.ru"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "okru",
		BaseURL:           base,
		Query:             "фильм",
		ShelfTitle:        "OK.ru",
		SourceURLTemplate: "https://ok.ru/video/{video_id}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "фильм", 5)
	if err != nil {
		t.Fatalf("live OK.ru provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live OK.ru provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "okru:") || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("OK.ru provider live OK: %d cards, first=%s (%d) %s", len(cards), first.Title, first.Year, first.SourceURL)
}
