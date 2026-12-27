package streams

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

type fakeBalancer struct {
	id      string
	options []StreamOption
	err     error
	calls   int
}

func (f *fakeBalancer) ID() string { return f.id }
func (f *fakeBalancer) Search(ctx context.Context, query string) ([]StreamOption, error) {
	f.calls++
	return f.options, f.err
}

func TestResolverFallbackMatrixHealthyTorrentThenHLSThenLowSeed(t *testing.T) {
	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Film.2024.2160p.DV.HDR.HEVC", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 120, Tracker: "rutracker"},
		{Title: "Film.2024.1080p.WEB-DL", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 2, Tracker: "rutor"},
	}}
	balancer := &fakeBalancer{id: "kodik", options: []StreamOption{
		{Title: "Фильм (озвучка 1)", Quality: "1080p", PlayURL: "https://cdn.example/film/1080p.m3u8", VoiceStudio: ptr("Дубляж"), HasRUSubs: true},
		{Title: "Некорректный поток", Quality: "1080p", PlayURL: "ftp://bad.example/x"},
	}}
	tracker := health.NewTracker(3, time.Minute)
	resolver := NewResolver([]torrents.Searcher{searcher}, tracker, 2*time.Second).WithBalancers(balancer)

	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Фильм", PreferredStudio: "Дубляж"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3 (invalid balancer url filtered): %+v", len(options), options)
	}
	if options[0].SourceType != "torrent" || options[0].LowSeeders {
		t.Fatalf("healthy torrent must be first: %+v", options[0])
	}
	hls := options[1]
	if hls.SourceType != "hls" || hls.ProviderName != "kodik" || hls.SourceID == "" || hls.PlayURL != "https://cdn.example/film/1080p.m3u8" || hls.LowSeeders {
		t.Fatalf("HLS balancer option must be second: %+v", hls)
	}
	if options[2].SourceType != "torrent" || !options[2].LowSeeders {
		t.Fatalf("low-seed torrent must be last: %+v", options[2])
	}
	if hls.HealthScore != 25 {
		t.Fatalf("HLS score must use Resolution_Weight without seeds/dub: %v", hls.HealthScore)
	}
	// Cached call also returns balancer results and does not re-query providers.
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Фильм", PreferredStudio: "Дубляж"}); err != nil {
		t.Fatal(err)
	}
	if balancer.calls != 1 || searcher.calls.Load() != 1 {
		t.Fatalf("cache must cover balancers too: balancer=%d searcher=%d", balancer.calls, searcher.calls.Load())
	}
}

func TestResolverBalancerOnlyAndFailureIsolation(t *testing.T) {
	bad := &fakeBalancer{id: "rezka_adapter", err: errors.New("captcha")}
	good := &fakeBalancer{id: "collaps_adapter", options: []StreamOption{{Title: "Сериал", Quality: "720p", PlayURL: "https://cdn.example/s/720.m3u8"}}}
	tracker := health.NewTracker(3, time.Minute)
	// No torrent searchers at all: balancer-only mode must work.
	resolver := NewResolver(nil, tracker, time.Second).WithBalancers(bad, good)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Сериал"})
	if err != nil {
		t.Fatalf("balancer-only resolve: %v", err)
	}
	if len(options) != 1 || options[0].SourceType != "hls" || options[0].ProviderName != "collaps_adapter" {
		t.Fatalf("unexpected balancer-only options: %+v", options)
	}
	if state, ok := tracker.Get("rezka_adapter"); !ok || state.ConsecutiveFailures != 1 {
		t.Fatalf("failed balancer must be recorded: %+v", state)
	}
	// All balancers failing (no torrents) => honest error.
	onlyBad := NewResolver(nil, nil, time.Second).WithBalancers(bad)
	if _, err := onlyBad.Resolve(context.Background(), ResolveRequest{Title: "Сериал"}); err == nil {
		t.Fatal("all balancers failed must return error")
	}
}

func ptr(value string) *string { return &value }
