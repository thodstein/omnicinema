package youtube

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveYouTubeProvider searches real Piped instances for documentaries.
// Enabled by OMNICINEMA_LIVE_YOUTUBE (any non-empty value).
func TestLiveYouTubeProvider(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE")) == "" {
		t.Skip("OMNICINEMA_LIVE_YOUTUBE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                   "youtube",
		BaseURL:              "https://www.youtube.com",
		Instances:            []string{"https://api.piped.private.coffee", "https://pipedapi.ducks.party"},
		Query:                "documentary",
		ShelfTitle:           "YouTube",
		SourceURLTemplate:    "https://www.youtube.com/watch?v={video_id}",
		ThumbnailURLTemplate: "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
		HTTPClient:           &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "documentary", 5)
	if err != nil {
		t.Fatalf("live YouTube provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live YouTube provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "youtube:") || first.SourceURL == "" || first.PosterURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("YouTube provider live OK: %d cards, first=%s (%d) %s poster=%s", len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL)

	items, err := client.searchInnerTube(ctx, "documentary")
	if err != nil {
		t.Fatalf("live InnerTube provider search: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("live InnerTube provider search returned no items")
	}
	t.Logf("YouTube provider InnerTube search OK: %d items, first=%q (%ds)", len(items), items[0].Title, items[0].Duration)
}
