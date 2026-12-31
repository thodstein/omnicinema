package transport

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveSNIFrontedChainGoogle exercises the real Google edge certificate via
// the chain-verified SNI-fronted client: with decoy SNI www.google.com the
// certificate must match the decoy hostname, not www.youtube.com. Enabled by
// OMNICINEMA_LIVE_YOUTUBE (same flag as the balancers live test).
func TestLiveSNIFrontedChainGoogle(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE")) == "" {
		t.Skip("OMNICINEMA_LIVE_YOUTUBE не задан")
	}
	sni := "www.google.com"
	if raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_SNI")); raw != "" {
		sni = raw
	}
	target := "https://www.youtube.com/youtubei/v1/player"
	if raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_YOUTUBE_PLAYER_URL")); raw != "" {
		target = raw
	}
	client, err := NewSNIFrontedChainClient(sni, 20*time.Second)
	if err != nil {
		t.Fatalf("NewSNIFrontedChainClient: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("SNI-fronted request to %s with decoy %s failed (certificate SAN mismatch?): %v", target, sni, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	t.Logf("SNI-fronted chain OK: sni=%s target=%s status=%d body=%q", sni, target, resp.StatusCode, strings.TrimSpace(string(body)))
}
