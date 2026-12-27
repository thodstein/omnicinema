package kitsu

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveKitsu(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_KITSU_URL")
	if os.Getenv("OMNICINEMA_LIVE_KITSU") == "" && baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_KITSU / OMNICINEMA_LIVE_KITSU_URL не задан")
	}
	if baseURL == "" {
		t.Fatal("OMNICINEMA_LIVE_KITSU_URL не задан")
	}
	httpClient := &http.Client{Timeout: 20 * time.Second}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := New(baseURL, Options{}, httpClient)
	cards, err := client.Search(ctx, "Gravity Falls", 3)
	if err != nil {
		t.Fatalf("live Kitsu search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live Kitsu search returned no cards")
	}
	if cards[0].ID == "" || cards[0].Title == "" || cards[0].Category != "doramas" {
		t.Fatalf("unexpected live card: %+v", cards[0])
	}
	t.Logf("Kitsu live search OK: %s (%d) id=%s age=%q", cards[0].Title, cards[0].Year, cards[0].ID, cards[0].AgeRating)
}

// TestLiveKitsuKidsHome is opt-in separately because Kitsu can stream large
// category responses very slowly (throttling), which exceeds normal live-test
// timeouts. Run with OMNICINEMA_LIVE_KITSU_HOME=1 and OMNICINEMA_LIVE_KITSU_URL.
func TestLiveKitsuKidsHome(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_KITSU_URL")
	if os.Getenv("OMNICINEMA_LIVE_KITSU_HOME") == "" {
		t.Skip("OMNICINEMA_LIVE_KITSU_HOME не задан")
	}
	if baseURL == "" {
		t.Fatal("OMNICINEMA_LIVE_KITSU_URL не задан")
	}
	httpClient := &http.Client{Timeout: 90 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	kidsClient := New(baseURL, Options{
		ID:             "kitsu_kids",
		Category:       "kids",
		MediaType:      "kids",
		ShelfTitle:     "Детям",
		AllowedRatings: []string{"PG", "G", "TV-Y", "TV-Y7", "TV-G"},
	}, httpClient)
	shelves, err := kidsClient.Home(ctx, "kids")
	if err != nil {
		t.Fatalf("live Kitsu kids home: %v", err)
	}
	if len(shelves) == 0 || len(shelves[0].Items) == 0 {
		t.Fatalf("live Kitsu kids home returned no shelves: %+v", shelves)
	}
	t.Logf("Kitsu live kids home OK: %d items, first=%s (%q)", len(shelves[0].Items), shelves[0].Items[0].Title, shelves[0].Items[0].AgeRating)
}
