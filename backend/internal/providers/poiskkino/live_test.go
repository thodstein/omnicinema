package poiskkino

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

// TestLivePoiskKino queries the public PoiskKino API with environment-provided
// keys (POISKKINO_API_KEY / POISKKINO_API_KEY_FALLBACKS). Enabled by
// OMNICINEMA_LIVE_POISKKINO=1.
func TestLivePoiskKino(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_POISKKINO")) == "" {
		t.Skip("OMNICINEMA_LIVE_POISKKINO не задан")
	}
	keys := liveKeys("POISKKINO_API_KEY", "POISKKINO_API_KEY_FALLBACKS")
	if len(keys) == 0 {
		t.Skip("POISKKINO_API_KEY/POISKKINO_API_KEY_FALLBACKS не заданы")
	}
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_POISKKINO_BASE"))
	if base == "" {
		base = "https://api.poiskkino.dev/v1.4"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := New(Options{
		ID:         "poiskkino",
		BaseURL:    base,
		Keys:       keys,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	})
	cards, err := client.Search(ctx, "Матрица", 2)
	if err != nil {
		t.Fatalf("PoiskKino live search: %v", err)
	}
	var matrix *catalog.MediaCard
	for i := range cards {
		if cards[i].ID == "poiskkino:301" {
			matrix = &cards[i]
			break
		}
	}
	if matrix == nil {
		t.Fatalf("poiskkino:301 not found: %+v", cards)
	}
	if matrix.Year != 1999 || matrix.TMDBID == nil || *matrix.TMDBID != 603 ||
		matrix.IMDBID == nil || *matrix.IMDBID != "tt0133093" ||
		matrix.KPID == nil || *matrix.KPID != 301 {
		t.Fatalf("unexpected Matrix card: %+v", *matrix)
	}
	detail, err := client.GetByID(ctx, 301)
	if err != nil {
		t.Fatalf("PoiskKino live GetByID: %v", err)
	}
	if detail.Title != "Матрица" || detail.Year != 1999 {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	t.Logf("PoiskKino live OK: %s (%d) kp=%s tmdb=%s imdb=%s rating=%.3f(%s) age=%s",
		matrix.Title, matrix.Year, formatIntPtr(matrix.KPID), formatIntPtr(matrix.TMDBID), formatStrPtr(matrix.IMDBID),
		matrix.Rating, matrix.RatingSource, matrix.AgeRating)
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

func formatIntPtr(value *int) string {
	if value == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%d", *value)
}

func formatStrPtr(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}
