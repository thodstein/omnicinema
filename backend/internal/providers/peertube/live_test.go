package peertube

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLivePeerTubeProvider searches the real SepiaSearch index.
// Enabled by OMNICINEMA_LIVE_PEERTUBE_BASE ("1" uses https://sepiasearch.org).
func TestLivePeerTubeProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_PEERTUBE_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_PEERTUBE_BASE не задан")
	}
	if base == "1" {
		base = "https://sepiasearch.org"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "peertube",
		BaseURL:           base,
		Query:             "documentary",
		ShelfTitle:        "PeerTube",
		SourceURLTemplate: "https://{host}/w/{uuid}",
		HTTPClient:        &http.Client{Timeout: 25 * time.Second},
	})
	cards, err := client.Search(ctx, "documentary", 5)
	if err != nil {
		t.Fatalf("live PeerTube provider search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live PeerTube provider search returned no cards")
	}
	first := cards[0]
	if !strings.HasPrefix(first.ID, "peertube:") || first.SourceURL == "" {
		t.Fatalf("unexpected live card: %+v", first)
	}
	t.Logf("PeerTube provider live OK: %d cards, first=%s (%d) %s poster=%s", len(cards), first.Title, first.Year, first.SourceURL, first.PosterURL)
}
