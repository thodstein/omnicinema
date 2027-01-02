package balancers

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// filmixLiveManifestBalancer reads the repository manifest and returns the
// declarative base_url/mirrors of the given HTTP balancer id. Live tests use
// it instead of hardcoding external hosts.
func filmixLiveManifestBalancer(t *testing.T, id string) (base string, mirrors []string, ok bool) {
	t.Helper()
	path := filepath.Join("..", "..", "config", "sources.manifest.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, false
	}
	var doc struct {
		HTTPBalancers []struct {
			ID      string   `json:"id"`
			BaseURL string   `json:"base_url"`
			Mirrors []string `json:"mirrors"`
		} `json:"http_balancers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", nil, false
	}
	for _, balancer := range doc.HTTPBalancers {
		if strings.EqualFold(strings.TrimSpace(balancer.ID), id) && strings.TrimSpace(balancer.BaseURL) != "" {
			return strings.TrimSpace(balancer.BaseURL), balancer.Mirrors, true
		}
	}
	return "", nil, false
}

// TestFilmixLive runs against the real Filmix API/site only when
// OMNICINEMA_LIVE_FILMIX=1 and FILMIX_USER/FILMIX_PASS are configured. The
// manifest entry filmix_adapter (or OMNICINEMA_LIVE_FILMIX_BASE) supplies the
// endpoints; without an account or entry the test skips.
func TestFilmixLive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_FILMIX") != "1" {
		t.Skip("OMNICINEMA_LIVE_FILMIX != 1")
	}
	user := strings.TrimSpace(os.Getenv("FILMIX_USER"))
	pass := strings.TrimSpace(os.Getenv("FILMIX_PASS"))
	if user == "" || pass == "" {
		t.Skip("FILMIX_USER/FILMIX_PASS не заданы")
	}
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_FILMIX_BASE"))
	var mirrors []string
	if raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_FILMIX_MIRRORS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				mirrors = append(mirrors, trimmed)
			}
		}
	}
	if base == "" {
		var ok bool
		base, mirrors, ok = filmixLiveManifestBalancer(t, "filmix_adapter")
		if !ok {
			t.Skip("filmix_adapter не найден в backend/config/sources.manifest.json")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	adapter := NewFilmix(FilmixOptions{BaseURL: base, Mirrors: mirrors, Login: user, Password: pass})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: "Интерстеллар", OriginalTitle: "Interstellar", Year: 2014, Category: "movies",
	})
	if err != nil {
		t.Fatalf("live SearchRequest: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live SearchRequest returned no options")
	}
	for i, opt := range options {
		parsed, parseErr := url.Parse(opt.PlayURL)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			t.Fatalf("option[%d] has non-http play_url", i)
		}
		voice := ""
		if opt.VoiceStudio != nil {
			voice = *opt.VoiceStudio
		}
		t.Logf("filmix live option[%d]: quality=%s type=%s host=%s voice=%s", i, opt.Quality, opt.SourceType, parsed.Host, voice)
	}
}
