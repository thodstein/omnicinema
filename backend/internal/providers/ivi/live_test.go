package ivi

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

// TestLiveIVIProvider searches the public IVI catalog for real films/series.
// Enabled by OMNICINEMA_LIVE_IVI_BASE ("1" uses https://api.ivi.ru).
func TestLiveIVIProvider(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_IVI_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_IVI_BASE не задан")
	}
	if base == "1" {
		base = "https://api.ivi.ru"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := New(Options{ID: "ivi", BaseURL: base, HTTPClient: &http.Client{Timeout: 20 * time.Second}})

	filmCards, err := client.Search(ctx, "Матрица времени", 5)
	if err != nil {
		t.Fatalf("live search Матрица времени: %v", err)
	}
	if len(filmCards) == 0 {
		t.Fatal("live search Матрица времени: empty result")
	}
	var film *catalog.MediaCard
	for i := range filmCards {
		if filmCards[i].ID == "ivi:156542" {
			film = &filmCards[i]
			break
		}
	}
	if film == nil {
		t.Fatalf("ivi:156542 not found in live results: %+v", filmCards)
	}
	if film.Year != 2017 || film.AgeRating != "16+" || film.PosterURL == "" || len(film.Genres) == 0 || film.Rating == 0 {
		t.Fatalf("unexpected live film card: %+v", *film)
	}
	t.Logf("IVI provider live film OK: %s (%d) age=%s rating=%.2f(%s) genres=%v poster=%s",
		film.Title, film.Year, film.AgeRating, film.Rating, film.RatingSource, film.Genres, film.PosterURL)

	titanicCards, err := client.Search(ctx, "Титаник", 5)
	if err != nil {
		t.Fatalf("live search Титаник: %v", err)
	}
	if len(titanicCards) == 0 {
		t.Fatal("live search Титаник: empty result")
	}
	t.Logf("IVI provider live search Титаник OK: %d cards, first=%s (%d)", len(titanicCards), titanicCards[0].Title, titanicCards[0].Year)
}
