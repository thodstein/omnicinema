package torrents

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

// Live integration tests run only when the corresponding env variables are
// set (for example against locally started native Prowlarr/JacRed binaries).

func TestLiveProwlarr(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_PROWLARR_URL")
	apiKey := os.Getenv("OMNICINEMA_LIVE_PROWLARR_API_KEY")
	if baseURL == "" || apiKey == "" {
		t.Skip("OMNICINEMA_LIVE_PROWLARR_URL/OMNICINEMA_LIVE_PROWLARR_API_KEY не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := NewProwlarr(baseURL, apiKey, &http.Client{Timeout: 15 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("Prowlarr live search: %v", err)
	}
	t.Logf("Prowlarr live OK: %d results", len(results))
}

func TestLiveJacRed(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_JACRED_URL")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_JACRED_URL не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := NewJacRed(baseURL, &http.Client{Timeout: 15 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("JacRed live search: %v", err)
	}
	t.Logf("JacRed live OK: %d results", len(results))
}
