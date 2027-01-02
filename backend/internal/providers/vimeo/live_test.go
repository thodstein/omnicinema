package vimeo

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveVimeoProvider reads the real Vimeo Staff Picks feed.
// Enabled by OMNICINEMA_LIVE_VIMEO ("1" uses the Staff Picks channel feed,
// any other value is used as the manifest base_url).
func TestLiveVimeoProvider(t *testing.T) {
	feed := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VIMEO"))
	if feed == "" {
		t.Skip("OMNICINEMA_LIVE_VIMEO не задан")
	}
	if feed == "1" {
		feed = "https://vimeo.com/channels/staffpicks/videos/rss"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "vimeo_staff_picks",
		BaseURL:           feed,
		PlayerBaseURL:     "https://player.vimeo.com",
		ShelfTitle:        "Vimeo Staff Picks",
		SourceURLTemplate: "https://vimeo.com/{video_id}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	shelves, err := client.Home(ctx, "clips")
	if err != nil {
		t.Fatalf("live Vimeo provider home: %v", err)
	}
	if len(shelves) == 0 || len(shelves[0].Items) == 0 {
		t.Fatal("live Vimeo provider home returned no cards")
	}
	first := shelves[0].Items[0]
	if !strings.HasPrefix(first.ID, "vimeo:") || first.Title == "" || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	token := strings.Fields(first.Title)[0]
	matches, err := client.Search(ctx, token, 5)
	if err != nil {
		t.Fatalf("live Vimeo provider search: %v", err)
	}
	if len(matches) == 0 {
		t.Fatalf("live Vimeo provider search %q returned no cards", token)
	}
	t.Logf("Vimeo provider live OK: home=%d cards, search(%q)=%d, first=%s %s poster=%s",
		len(shelves[0].Items), token, len(matches), first.ID, first.Title, first.PosterURL)
}
