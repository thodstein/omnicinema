package torrents

import (
	"context"
	"net/http"
	"os"
	"strings"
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

// liveBaseURL resolves a live-test base URL env value: "1" selects the
// default public endpoint, any other non-empty value overrides it.
func liveBaseURL(envName, defaultURL string) string {
	value := strings.TrimSpace(os.Getenv(envName))
	if value == "" {
		return ""
	}
	if value == "1" {
		return defaultURL
	}
	return value
}

func validateLiveTorrentResults(t *testing.T, label string, results []Result) {
	t.Helper()
	if len(results) == 0 {
		t.Fatalf("%s live search returned 0 results", label)
	}
	first := results[0]
	lowerMagnet := strings.ToLower(first.MagnetURI)
	if !strings.HasPrefix(lowerMagnet, "magnet:?xt=urn:btih:") {
		t.Fatalf("%s first result has invalid magnet: %q", label, first.MagnetURI)
	}
	if first.InfoHash == "" || len(first.InfoHash) != 40 {
		t.Fatalf("%s first result has invalid info hash: %q", label, first.InfoHash)
	}
	if !strings.Contains(lowerMagnet, first.InfoHash) {
		t.Fatalf("%s magnet %q does not contain hash %q", label, first.MagnetURI, first.InfoHash)
	}
	if first.Title == "" {
		t.Fatalf("%s first result has empty title", label)
	}
	if first.Seeders <= 0 {
		t.Fatalf("%s first result must have seeders > 0: %+v", label, first)
	}
	t.Logf("%s live OK: %d results; first: title=%q hash=%s seeders=%d size=%d tracker=%q category=%q date=%s",
		label, len(results), first.Title, first.InfoHash, first.Seeders, first.SizeBytes, first.Tracker, first.Category, first.PublishDate)
}

func TestLiveKnaben(t *testing.T) {
	baseURL := liveBaseURL("OMNICINEMA_LIVE_KNABEN_BASE", "https://api.knaben.org")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_KNABEN_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := NewKnaben(baseURL, "knaben_public", &http.Client{Timeout: 15 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("Knaben live search: %v", err)
	}
	validateLiveTorrentResults(t, "Knaben", results)
	// Cyrillic queries are not indexed by Knaben: an empty response is a valid
	// successful result (not an error).
	ruResults, err := client.Search(ctx, "Матрица")
	if err != nil {
		t.Fatalf("Knaben live Cyrillic query must not error: %v", err)
	}
	t.Logf("Knaben live Cyrillic query OK: %d results (empty is expected)", len(ruResults))
}

func TestLiveApibay(t *testing.T) {
	baseURL := liveBaseURL("OMNICINEMA_LIVE_APIBAY_BASE", "https://apibay.org")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_APIBAY_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := NewApibay(baseURL, "apibay_public", &http.Client{Timeout: 15 * time.Second})
	results, err := client.Search(ctx, "matrix")
	if err != nil {
		t.Fatalf("Apibay live search: %v", err)
	}
	validateLiveTorrentResults(t, "Apibay", results)
	notice := strings.Index(results[0].Title, "The Matrix")
	if notice < 0 {
		t.Logf("Apibay live WARN: first title does not mention The Matrix: %q", results[0].Title)
	}
}
