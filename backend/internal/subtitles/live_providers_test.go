package subtitles

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Live provider tests are opt-in via environment variables and are never run
// in CI. Value "1" uses the canonical production base URL; an http(s) URL
// overrides it (useful for local mirrors/proxies).
//
//	OMNICINEMA_LIVE_SUBF2M
//	OMNICINEMA_LIVE_FANSUBS   (fansubs.ru requires an RU IP; downloads are RAR)
//	OMNICINEMA_LIVE_SUBVAULT
//	OMNICINEMA_LIVE_BSPLAYER
func liveProviderBase(t *testing.T, envName, defaultBase string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(envName))
	if value == "" {
		t.Skipf("%s не задан", envName)
	}
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return strings.TrimRight(value, "/")
	}
	return defaultBase
}

func liveContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestLiveSubf2m(t *testing.T) {
	base := liveProviderBase(t, "OMNICINEMA_LIVE_SUBF2M", "https://subf2m.co")
	provider, err := NewSubf2mProvider(Subf2mOptions{ID: "subf2m", BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	ctx := liveContext(t)
	cands, err := provider.Search(ctx, Query{Title: "Inception", Year: 2010})
	if err != nil {
		t.Fatalf("live subf2m search: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("live subf2m returned no candidates")
	}
	raw, err := provider.DownloadCandidate(ctx, cands[0], false, 4<<20)
	if err != nil {
		t.Fatalf("live subf2m download: %v", err)
	}
	if !strings.Contains(string(raw), "-->") || strings.TrimSpace(string(raw)) == "" {
		t.Fatalf("live subf2m download is not a subtitle: %q", string(raw[:minInt(len(raw), 120)]))
	}
}

func TestLiveFansubs(t *testing.T) {
	base := liveProviderBase(t, "OMNICINEMA_LIVE_FANSUBS", "http://fansubs.ru")
	provider, err := NewFansubsProvider(FansubsOptions{ID: "fansubs", BaseURL: base, RetryDelay: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx := liveContext(t)
	cands, err := provider.Search(ctx, Query{Title: "Devil May Cry", Year: 2025, Season: 1, Episode: 8})
	if err != nil {
		t.Fatalf("live fansubs search: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("live fansubs returned no candidates (RU-IP required)")
	}
	raw, err := provider.DownloadCandidate(ctx, cands[0], false, 4<<20)
	if err != nil {
		// Live fansubs currently wraps episodes into RAR v4 solid archives;
		// the provider reports this explicitly instead of faking a download.
		if !strings.Contains(err.Error(), "RAR") && !strings.Contains(err.Error(), "7z") {
			t.Fatalf("live fansubs download: %v", err)
		}
		return
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		t.Fatal("live fansubs download is empty")
	}
}

func TestLiveSubvault(t *testing.T) {
	base := liveProviderBase(t, "OMNICINEMA_LIVE_SUBVAULT", "https://api.subvault.tv")
	provider, err := NewSubvaultProvider(SubvaultOptions{ID: "subvault", BaseURL: base, LockedRetryDelay: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx := liveContext(t)
	cands, err := provider.Search(ctx, Query{
		Title: "Breaking Bad", Season: 1, Episode: 1, Language: "en",
	})
	if err != nil {
		t.Fatalf("live subvault search: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("live subvault returned no candidates")
	}
	raw, err := provider.DownloadCandidate(ctx, cands[0], false, 4<<20)
	if err != nil {
		t.Fatalf("live subvault download: %v", err)
	}
	if !strings.Contains(string(raw), "-->") {
		t.Fatalf("live subvault download is not an SRT: %q", string(raw[:minInt(len(raw), 120)]))
	}
}

func TestLiveBSPlayer(t *testing.T) {
	base := liveProviderBase(t, "OMNICINEMA_LIVE_BSPLAYER", "http://s1.api.bsplayer-subtitles.com/v1.php")
	provider, err := NewBSPlayerProvider(BSPlayerOptions{ID: "bsplayer", BaseURL: base, RetryDelay: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx := liveContext(t)
	cands, err := provider.Search(ctx, Query{
		VideoHash: "0000000000000000", FileSize: 123456789, IMDBID: "tt1234567", Language: "en",
	})
	if err != nil {
		t.Fatalf("live bsplayer search: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("live bsplayer returned no candidates")
	}
	raw, err := provider.DownloadCandidate(ctx, cands[0], false, 4<<20)
	if err != nil {
		t.Fatalf("live bsplayer download: %v", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		t.Fatal("live bsplayer download is empty")
	}
}
