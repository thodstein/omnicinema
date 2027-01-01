package anilist

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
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

func TestLiveAniListSchedule(t *testing.T) {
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
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -7)
	to := from.AddDate(0, 0, 14)
	episodes, err := client.ScheduleEpisodes(ctx, []catalog.ScheduleShow{
		{MediaID: "anilist:21"},
		{Title: "One Piece", Year: 1999},
	}, from, to)
	if err != nil {
		t.Fatalf("live AniList schedule: %v", err)
	}
	if episodes == nil {
		t.Fatal("live AniList schedule returned nil slice")
	}
	if len(episodes) == 0 {
		t.Log("AniList live schedule OK: no episodes in the 3-week window")
		return
	}
	first := episodes[0]
	if first.MediaID == "" || first.ShowTitle == "" || first.Airdate == "" || first.Network != "AniList" {
		t.Fatalf("unexpected live schedule episode: %+v", first)
	}
	t.Logf("AniList live schedule OK: %d episodes, first=%s (%s) S%dE%d %s %s",
		len(episodes), first.ShowTitle, first.MediaID, first.Season, first.Episode, first.Airdate, first.Airtime)
}
