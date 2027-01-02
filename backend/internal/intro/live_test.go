package intro

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Live integration tests are opt-in and never run in the default suite. They
// hit the real providers through the network (or VPN/proxy configured on the
// machine), so they are gated by explicit environment variables.
//
//	OMNICINEMA_LIVE_ANISKIP=1        (MAL 21, episode 1, 1420s -> op + ed)
//	OMNICINEMA_LIVE_SPONSORBLOCK=1   (video aqz-KE-bpKQ -> outro segment)
//
// OMNICINEMA_LIVE_SPONSORBLOCK may also carry an explicit 11-char YouTube
// video id to probe a different video.

func liveHTTPClient() func(string) *http.Client {
	return func(string) *http.Client {
		return &http.Client{Timeout: 15 * time.Second}
	}
}

func TestLiveAniSkipChain(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ANISKIP")) == "" {
		t.Skip("OMNICINEMA_LIVE_ANISKIP не задан")
	}
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: "https://api.aniskip.com",
		AniSkipTimeout: 10 * time.Second,
	}, liveHTTPClient())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	markers, err := svc.MarkersFor(ctx, MarkerRequest{
		MALID:            21,
		Episode:          1,
		EpisodeLengthSec: 1420,
	})
	if err != nil {
		t.Fatalf("live AniSkip: %v", err)
	}
	if len(markers.Intro) == 0 {
		t.Fatalf("live AniSkip: no intro segment: %+v", markers)
	}
	if len(markers.Credits) == 0 {
		t.Fatalf("live AniSkip: no credits segment: %+v", markers)
	}
	if markers.Provider != "aniskip" {
		t.Fatalf("live AniSkip provider = %q", markers.Provider)
	}
	hasIntroSeg, hasOutroSeg := false, false
	for _, seg := range markers.Segments {
		switch seg.Category {
		case "intro":
			hasIntroSeg = true
		case "outro":
			hasOutroSeg = true
		}
	}
	if !hasIntroSeg || !hasOutroSeg {
		t.Fatalf("live AniSkip segments = %+v", markers.Segments)
	}
	t.Logf("live AniSkip OK: intro=%+v credits=%+v", markers.Intro, markers.Credits)
}

func TestLiveSponsorBlockChain(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_SPONSORBLOCK"))
	if raw == "" {
		t.Skip("OMNICINEMA_LIVE_SPONSORBLOCK не задан")
	}
	videoID := "aqz-KE-bpKQ"
	if raw != "1" && raw != "true" && ytPattern.MatchString(raw) {
		videoID = raw
	}
	svc := NewService(Config{
		Enabled:             true,
		SponsorBlockBaseURL: "https://sponsor.ajay.app",
		SponsorBlockTimeout: 10 * time.Second,
	}, liveHTTPClient())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	markers, err := svc.MarkersFor(ctx, MarkerRequest{YouTubeID: videoID})
	if err != nil {
		t.Fatalf("live SponsorBlock: %v", err)
	}
	if markers.Provider != "sponsorblock" {
		t.Fatalf("live SponsorBlock provider = %q", markers.Provider)
	}
	if len(markers.Segments) == 0 {
		t.Fatalf("live SponsorBlock: no segments for %s: %+v", videoID, markers)
	}
	for _, seg := range markers.Segments {
		if seg.Category == "" || seg.EndMS == nil || *seg.EndMS <= seg.StartMS {
			t.Fatalf("live SponsorBlock invalid segment: %+v", seg)
		}
	}
	t.Logf("live SponsorBlock OK: video=%s segments=%+v", videoID, markers.Segments)
}
