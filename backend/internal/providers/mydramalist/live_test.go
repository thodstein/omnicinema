package mydramalist

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveMyDramaListSearch(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_MYDRAMALIST") == "" {
		t.Skip("OMNICINEMA_LIVE_MYDRAMALIST не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	base := "https://mydramalist.com"
	client := New(base, &http.Client{Timeout: 15 * time.Second}).WithDetails(false)
	cards, err := client.Search(ctx, "Crash Landing on You", 3)
	if err != nil {
		t.Fatalf("live MyDramaList search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live MyDramaList search returned no cards")
	}
	if cards[0].ID == "" || cards[0].Title == "" || cards[0].Category != "doramas" {
		t.Fatalf("unexpected live card: %+v", cards[0])
	}
	t.Logf("MyDramaList live OK: %s (%d) id=%s", cards[0].Title, cards[0].Year, cards[0].ID)
}
