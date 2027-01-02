package balancers

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// TestRHSLive runs against the real RedHeadSound site and its ladoni player
// only when OMNICINEMA_LIVE_RHS=1 is set. The site and player serve only
// Russian IP addresses: from any other exit the player answers with a 545-byte
// geo stub and this test fails by design (use a Russian IP/proxy or leave the
// gate off). Endpoints come from OMNICINEMA_LIVE_RHS_BASE or the manifest
// entry (redheadsound_adapter / rhs_adapter), never from hardcoded hosts.
func TestRHSLive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_RHS") != "1" {
		t.Skip("OMNICINEMA_LIVE_RHS != 1")
	}
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_RHS_BASE"))
	var mirrors []string
	if raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_RHS_MIRRORS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				mirrors = append(mirrors, trimmed)
			}
		}
	}
	if base == "" {
		for _, id := range []string{"redheadsound_adapter", "rhs_adapter"} {
			if manifestBase, manifestMirrors, ok := filmixLiveManifestBalancer(t, id); ok {
				base, mirrors = manifestBase, manifestMirrors
				break
			}
		}
	}
	if base == "" {
		t.Skip("redheadsound_adapter/rhs_adapter не найден в манифесте и OMNICINEMA_LIVE_RHS_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	adapter := NewRHS(RHSOptions{BaseURL: base, Mirrors: mirrors, ID: "rhs_adapter"})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: "Пацаны", Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("live RHS SearchRequest (нужен российский IP): %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live RHS SearchRequest returned no options")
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
		t.Logf("rhs live option[%d]: quality=%s type=%s host=%s voice=%s", i, opt.Quality, opt.SourceType, parsed.Host, voice)
	}
}
