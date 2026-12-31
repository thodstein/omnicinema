package streams

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

type fakeApplicableBalancer struct {
	fakeBalancer
	applies func(ResolveRequest) bool
}

func (f *fakeApplicableBalancer) AppliesTo(req ResolveRequest) bool {
	return f.applies == nil || f.applies(req)
}

func TestResolverCacheKeySeparatesKidsProfile(t *testing.T) {
	balancer := &fakeApplicableBalancer{
		fakeBalancer: fakeBalancer{
			id: "okru_adapter",
			options: []StreamOption{{
				Title: "Фильм", Quality: "SD", PlayURL: "https://cdn.example/film.m3u8",
			}},
		},
		applies: func(req ResolveRequest) bool {
			return req.ProfileType != "kids"
		},
	}
	resolver := NewResolver(nil, nil, time.Second).WithBalancers(balancer)
	req := ResolveRequest{Title: "Фильм", Category: "movies", ProfileType: "standard"}
	standard, err := resolver.Resolve(context.Background(), req)
	if err != nil || len(standard) != 1 {
		t.Fatalf("standard resolve = %d options, err=%v", len(standard), err)
	}
	kidsReq := req
	kidsReq.ProfileType = "kids"
	kids, err := resolver.Resolve(context.Background(), kidsReq)
	if err == nil && len(kids) > 0 {
		t.Fatalf("kids resolve returned cached standard-only options: %+v", kids)
	}
	if balancer.calls != 1 {
		t.Fatalf("kids request must not call the balancer again, calls=%d", balancer.calls)
	}
}

func TestResolverSkipsInapplicableBalancersWithoutHealthFailures(t *testing.T) {
	applicable := &fakeApplicableBalancer{
		fakeBalancer: fakeBalancer{id: "yts", err: errors.New("upstream down")},
		applies: func(req ResolveRequest) bool {
			return req.Category == "movies"
		},
	}
	tracker := health.NewTracker(1, time.Hour)
	resolver := NewResolver(nil, tracker, time.Second).WithBalancers(applicable)

	// Inapplicable request: balancer is not called and no failure recorded.
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Clip", Category: "clips"}); err == nil {
		t.Fatal("no applicable source must return error")
	}
	if applicable.calls != 0 {
		t.Fatalf("inapplicable balancer was called %d times", applicable.calls)
	}
	if _, ok := tracker.Get("balancer:yts"); ok {
		t.Fatal("inapplicable balancer must not create health state")
	}
	// Applicable request fails once -> balancer:* cooldown, not metadata id.
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film", Category: "movies"}); err == nil {
		t.Fatal("failing balancer must return error")
	}
	if applicable.calls != 1 {
		t.Fatalf("applicable balancer calls = %d, want 1", applicable.calls)
	}
	state, ok := tracker.Get("balancer:yts")
	if !ok || state.Status != health.StatusCooldown {
		t.Fatalf("balancer failure not tracked under namespaced id: %+v (%v)", state, ok)
	}
	if _, ok := tracker.Get("yts"); ok {
		t.Fatal("balancer failure must not collide with metadata provider id")
	}
}

func TestResolverIsolatesVaultTrackersAndRejectsAdultCategory(t *testing.T) {
	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Film.2024.1080p", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 50, Tracker: "rutracker"},
		{Title: "Vault leak.1080p", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 500, Tracker: "PornoLab"},
		{Title: "Vault leak 2.1080p", MagnetURI: "magnet:?xt=urn:btih:cccc", InfoHash: "cccc", Seeders: 500, Tracker: "sukebei_nyaa"},
	}}
	resolver := NewResolver([]torrents.Searcher{searcher}, nil, time.Second)
	resolver.SetExcludedTrackers("pornolab", "sukebei_nyaa")
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "magnet:?xt=urn:btih:aaaa" {
		t.Fatalf("isolated Vault trackers leaked into resolve: %+v", options)
	}
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film", Category: "adult"}); err == nil {
		t.Fatal("adult category must be rejected by general resolver")
	}
	// Namespace changes must never reuse cached entries from another manifest.
	searcher.calls.Store(0)
	resolver.SetCacheNamespace("gen-2")
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"}); err != nil {
		t.Fatalf("Resolve after namespace change: %v", err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatalf("cache namespace change must invalidate cache, searcher calls = %d", searcher.calls.Load())
	}
}

func TestResolverAcceptsTorrentBalancerMagnetOptions(t *testing.T) {
	hash := strings.Repeat("ab", 20)
	magnet := "magnet:?xt=urn:btih:" + hash
	balancer := &fakeBalancer{id: "yts", options: []StreamOption{
		{
			SourceID: "yts:42:" + hash, ProviderName: "yts", SourceType: "torrent",
			Title: "Film [1080p]", Quality: "1080p", Seeders: intPtr(30),
			MagnetURI: &magnet, PlayURL: magnet, HealthScore: 70, LowSeeders: false,
		},
		{SourceID: "yts:bad", SourceType: "torrent", Title: "Bad magnet", PlayURL: "magnet:?xt=urn:btih:short"},
	}}
	resolver := NewResolver(nil, nil, time.Second).WithBalancers(balancer)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(options) != 1 || options[0].SourceType != "torrent" || options[0].PlayURL != magnet || options[0].HealthScore != 70 {
		t.Fatalf("torrent balancer option not preserved: %+v", options)
	}
}

type deadlineBalancer struct {
	id      string
	release bool
	calls   int
}

func (b *deadlineBalancer) ID() string { return b.id }
func (b *deadlineBalancer) Search(ctx context.Context, query string) ([]StreamOption, error) {
	b.calls++
	if b.release {
		return []StreamOption{{
			SourceID: "slow:1", SourceType: "hls", Title: "Slow option",
			Quality: "1080p", PlayURL: "https://cdn.example/slow.m3u8", HealthScore: 99,
		}}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestResolverCachesPartialResultBrieflyAfterBalancerTimeout(t *testing.T) {
	slow := &deadlineBalancer{id: "slow"}
	fast := &fakeBalancer{id: "fast", options: []StreamOption{{
		SourceID: "fast:1", SourceType: "hls", Title: "Fast option",
		Quality: "1080p", PlayURL: "https://cdn.example/fast.m3u8", HealthScore: 50,
	}}}
	resolver := NewResolver(nil, nil, 40*time.Millisecond).WithBalancers(slow, fast)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	resolver.now = func() time.Time { return now }

	first, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Фильм"})
	if err != nil || len(first) != 1 || first[0].SourceID != "fast:1" {
		t.Fatalf("partial resolve = %+v, err=%v", first, err)
	}
	if slow.calls != 1 {
		t.Fatalf("slow balancer calls = %d, want 1", slow.calls)
	}

	// Past the 30s partial TTL (but well within the 5m full TTL) a retry must
	// query the timed-out balancer again and merge its options.
	now = now.Add(time.Minute)
	slow.release = true
	second, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Фильм"})
	if err != nil {
		t.Fatalf("retry resolve: %v", err)
	}
	if slow.calls != 2 {
		t.Fatalf("timed-out partial cache must expire after 30s: slow calls = %d", slow.calls)
	}
	if len(second) != 2 {
		t.Fatalf("retry must include recovered balancer option: %+v", second)
	}
}

type noMatchBalancer struct {
	id    string
	calls int
}

func (b *noMatchBalancer) ID() string { return b.id }
func (b *noMatchBalancer) Search(ctx context.Context, query string) ([]StreamOption, error) {
	b.calls++
	return nil, fmt.Errorf("test: %w", ErrNoMatch)
}

type sanitizeBalancer struct {
	id      string
	options []StreamOption
}

func (b *sanitizeBalancer) ID() string { return b.id }
func (b *sanitizeBalancer) Search(ctx context.Context, query string) ([]StreamOption, error) {
	return b.options, nil
}

func TestResolverNoMatchIsHealthySuccess(t *testing.T) {
	balancer := &noMatchBalancer{id: "kodik"}
	tracker := health.NewTracker(3, time.Hour)
	resolver := NewResolver(nil, tracker, time.Second).WithBalancers(balancer)
	for i := 0; i < 4; i++ {
		options, err := resolver.Resolve(context.Background(), ResolveRequest{
			Title:    fmt.Sprintf("Уникальный запрос %d", i),
			Category: "movies",
		})
		if err != nil {
			t.Fatalf("no-match resolve %d must be a successful empty result: %v", i, err)
		}
		if len(options) != 0 {
			t.Fatalf("no-match resolve %d returned options: %+v", i, options)
		}
	}
	if balancer.calls != 4 {
		t.Fatalf("no-match must not put the balancer into cooldown: calls = %d", balancer.calls)
	}
	state, ok := tracker.Get(BalancerHealthID("kodik"))
	if !ok || state.ConsecutiveFailures != 0 || state.Status == health.StatusCooldown {
		t.Fatalf("no-match must not be recorded as a failure: %+v (tracked=%v)", state, ok)
	}
}

func TestResolverSanitizesHeadersAndFallbackURLs(t *testing.T) {
	balancer := &sanitizeBalancer{id: "alloha_adapter", options: []StreamOption{{
		SourceID:   "alloha:1",
		SourceType: "hls",
		Title:      "Матрица",
		Quality:    "1080p",
		PlayURL:    "https://cdn.example/master.m3u8",
		Headers: map[string]string{
			"Origin":          "https://embed.example",
			"Referer":         "https://embed.example/\r\nX-Injected: 1",
			"Authorization":   "Bearer secret",
			"Cookie":          "session=secret",
			"X-Bad Name":      "value",
			"Accept-Language": "ru-RU",
		},
		FallbackURLs: []string{
			"https://mirror.example/master.m3u8",
			"https://mirror.example/master.m3u8",
			"ftp://bad.example/master.m3u8",
			"javascript:alert(1)",
			"https://cdn.example/master.m3u8",
		},
	}}}
	resolver := NewResolver(nil, nil, time.Second).WithBalancers(balancer)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Матрица", Category: "movies"})
	if err != nil || len(options) != 1 {
		t.Fatalf("Resolve: %+v, %v", options, err)
	}
	got := options[0]
	if got.Headers["Origin"] != "https://embed.example" ||
		got.Headers["Accept-Language"] != "ru-RU" {
		t.Fatalf("valid headers lost: %+v", got.Headers)
	}
	if _, ok := got.Headers["Authorization"]; ok {
		t.Fatalf("Authorization header must be stripped: %+v", got.Headers)
	}
	if strings.Contains(got.Headers["Referer"], "Injected") || strings.ContainsAny(got.Headers["Referer"], "\r\n") {
		t.Fatalf("CRLF must be stripped from headers: %q", got.Headers["Referer"])
	}
	if _, ok := got.Headers["X-Bad Name"]; ok {
		t.Fatalf("invalid header name must be dropped: %+v", got.Headers)
	}
	if len(got.FallbackURLs) != 1 || got.FallbackURLs[0] != "https://mirror.example/master.m3u8" {
		t.Fatalf("fallback URLs not sanitized: %+v", got.FallbackURLs)
	}
}

func intPtr(v int) *int { return &v }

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

func TestResolverSetBalancersInvalidatesCache(t *testing.T) {
	first := &fakeBalancer{id: "first", options: []StreamOption{{Title: "A", Quality: "1080p", PlayURL: "https://cdn.example/a.m3u8"}}}
	second := &fakeBalancer{id: "second", options: []StreamOption{{Title: "B", Quality: "720p", PlayURL: "https://cdn.example/b.m3u8"}}}
	resolver := NewResolver(nil, nil, time.Second).WithBalancers(first)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "x"})
	if err != nil || len(options) != 1 || options[0].ProviderName != "first" {
		t.Fatalf("initial resolve: %+v, %v", options, err)
	}
	resolver.SetBalancers(second)
	options, err = resolver.Resolve(context.Background(), ResolveRequest{Title: "x"})
	if err != nil || len(options) != 1 || options[0].ProviderName != "second" {
		t.Fatalf("after SetBalancers: %+v, %v", options, err)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("cache invalidation wrong: first=%d second=%d", first.calls, second.calls)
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
	// Balancer-only resolve: inapplicable categories are skipped by ApplicableBalancer.
	if len(options) != 1 || options[0].SourceType != "hls" || options[0].ProviderName != "collaps_adapter" {
		t.Fatalf("unexpected balancer-only options: %+v", options)
	}
	if state, ok := tracker.Get("balancer:rezka_adapter"); !ok || state.ConsecutiveFailures != 1 {
		t.Fatalf("failed balancer must be recorded: %+v", state)
	}
	// All balancers failing (no torrents) => honest error.
	onlyBad := NewResolver(nil, nil, time.Second).WithBalancers(bad)
	if _, err := onlyBad.Resolve(context.Background(), ResolveRequest{Title: "Сериал"}); err == nil {
		t.Fatal("all balancers failed must return error")
	}
}

func ptr(value string) *string { return &value }
