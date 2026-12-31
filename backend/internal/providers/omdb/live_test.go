package omdb

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

// TestLiveOMDb queries the public OMDb API with environment-provided keys
// (OMDB_API_KEY / OMDB_API_KEY_FALLBACKS). Enabled by OMNICINEMA_LIVE_OMDB=1.
func TestLiveOMDb(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_OMDB")) == "" {
		t.Skip("OMNICINEMA_LIVE_OMDB не задан")
	}
	keys := liveKeys("OMDB_API_KEY", "OMDB_API_KEY_FALLBACKS")
	if len(keys) == 0 {
		t.Skip("OMDB_API_KEY/OMDB_API_KEY_FALLBACKS не заданы")
	}
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_OMDB_BASE"))
	if base == "" {
		base = "https://www.omdbapi.com"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := New(Options{
		ID:                "omdb",
		BaseURL:           base,
		Keys:              keys,
		SourceURLTemplate: "https://www.imdb.com/title/{imdb_id}/",
		HTTPClient:        &http.Client{Timeout: 20 * time.Second},
	})
	cards, err := client.Search(ctx, "Matrix", 5)
	if err != nil {
		t.Fatalf("OMDb live search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("OMDb live search: empty result")
	}
	var matrix *catalog.MediaCard
	for i := range cards {
		if cards[i].ID == "omdb:tt0133093" {
			matrix = &cards[i]
			break
		}
	}
	if matrix == nil {
		t.Fatalf("omdb:tt0133093 not found: %+v", cards)
	}
	if matrix.Year != 1999 || matrix.Rating != 8.7 || matrix.AgeRating != "R" || matrix.IMDBID == nil || *matrix.IMDBID != "tt0133093" {
		t.Fatalf("unexpected Matrix card: %+v", *matrix)
	}
	card, err := client.LookupByIMDBID(ctx, "tt0133093")
	if err != nil {
		t.Fatalf("OMDb live lookup: %v", err)
	}
	if card.Title != "The Matrix" || card.Overview == "" || len(card.Genres) == 0 {
		t.Fatalf("unexpected lookup card: %+v", card)
	}
	t.Logf("OMDb live OK: %s (%d) rating=%.1f age=%s genres=%v source=%s",
		card.Title, card.Year, card.Rating, card.AgeRating, card.Genres, card.SourceURL)
}

func liveKeys(primaryEnv, fallbacksEnv string) []string {
	var keys []string
	if value := strings.TrimSpace(os.Getenv(primaryEnv)); value != "" {
		keys = append(keys, value)
	}
	for _, part := range strings.Split(os.Getenv(fallbacksEnv), ",") {
		if value := strings.TrimSpace(part); value != "" {
			keys = append(keys, value)
		}
	}
	return keys
}
