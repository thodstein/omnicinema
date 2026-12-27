package anilist

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveAniList(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_ANILIST_URL")
	if os.Getenv("OMNICINEMA_LIVE_ANILIST") == "" && baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_ANILIST / OMNICINEMA_LIVE_ANILIST_URL не задан")
	}
	if baseURL == "" {
		t.Fatal("OMNICINEMA_LIVE_ANILIST_URL не задан")
	}
	httpClient := &http.Client{Timeout: 20 * time.Second}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := New(baseURL, Options{}, httpClient)
	cards, err := client.Search(ctx, "Naruto", 3)
	if err != nil {
		t.Fatalf("live AniList search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live AniList search returned no cards")
	}
	if cards[0].ID == "" || cards[0].Title == "" || cards[0].Category != "doramas" {
		t.Fatalf("unexpected live card: %+v", cards[0])
	}
	t.Logf("AniList live search OK: %s (%d) id=%s source=%s", cards[0].Title, cards[0].Year, cards[0].ID, cards[0].SourceURL)

	homeCtx, homeCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer homeCancel()
	shelves, err := client.Home(homeCtx, "doramas")
	if err != nil {
		t.Fatalf("live AniList home: %v", err)
	}
	if len(shelves) == 0 || len(shelves[0].Items) == 0 {
		t.Fatalf("live AniList home returned no shelves: %+v", shelves)
	}
	t.Logf("AniList live home OK: %d items, first=%s", len(shelves[0].Items), shelves[0].Items[0].Title)
}
