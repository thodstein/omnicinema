package streams

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

type fakeSearcher struct {
	id      string
	results []torrents.Result
	err     error
	delay   time.Duration
	calls   atomic.Int32
}

func (f *fakeSearcher) ID() string { return f.id }
func (f *fakeSearcher) Search(ctx context.Context, query string) ([]torrents.Result, error) {
	f.calls.Add(1)
	if f.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(f.delay):
		}
	}
	return f.results, f.err
}

func TestResolverSetSearchersHotSwap(t *testing.T) {
	first := &fakeSearcher{id: "knaben_public", results: []torrents.Result{
		{Title: "Matrix.1999.1080p", MagnetURI: "magnet:?xt=urn:btih:1111111111111111111111111111111111111111", InfoHash: "1111111111111111111111111111111111111111", Seeders: 20},
	}}
	second := &fakeSearcher{id: "apibay_public", results: []torrents.Result{
		{Title: "Matrix.1999.720p", MagnetURI: "magnet:?xt=urn:btih:2222222222222222222222222222222222222222", InfoHash: "2222222222222222222222222222222222222222", Seeders: 15, Tracker: "The Pirate Bay"},
	}}
	resolver := NewResolver([]torrents.Searcher{first}, nil, time.Second)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Matrix"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(options) != 1 || options[0].SourceID != "knaben_public:1111111111111111111111111111111111111111" {
		t.Fatalf("unexpected initial options: %+v", options)
	}
	// Replacing searchers at runtime must invalidate cached results and route
	// the same request through the new aggregator.
	resolver.SetSearchers(second)
	options, err = resolver.Resolve(context.Background(), ResolveRequest{Title: "Matrix"})
	if err != nil {
		t.Fatalf("Resolve after SetSearchers: %v", err)
	}
	if len(options) != 1 || options[0].SourceID != "apibay_public:2222222222222222222222222222222222222222" || options[0].ProviderName != "The Pirate Bay" {
		t.Fatalf("unexpected hot-swapped options: %+v", options)
	}
	if first.calls.Load() != 1 {
		t.Fatalf("old searcher must not be queried after swap: calls=%d", first.calls.Load())
	}
	// SetSearchers(nil) removes all aggregators when no balancers exist.
	resolver.SetSearchers()
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Matrix"}); err == nil {
		t.Fatal("resolver without searchers/balancers must fail")
	}
}

func TestResolverSetSearchersConcurrent(t *testing.T) {
	first := &fakeSearcher{id: "knaben_public", results: []torrents.Result{
		{Title: "Matrix.1999.1080p", MagnetURI: "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", InfoHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Seeders: 10},
	}}
	second := &fakeSearcher{id: "apibay_public", results: []torrents.Result{
		{Title: "Matrix.1999.720p", MagnetURI: "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", InfoHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Seeders: 8},
	}}
	resolver := NewResolver([]torrents.Searcher{first}, nil, 2*time.Second)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				resolver.SetSearchers(first, second)
				if (worker+i)%2 == 0 {
					resolver.SetSearchers(second)
				} else {
					resolver.SetSearchers(first)
				}
			}
		}(w)
	}
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Matrix"})
				if err != nil {
					t.Errorf("Resolve under concurrent SetSearchers: %v", err)
					return
				}
				if len(options) == 0 {
					t.Errorf("Resolve returned no options under concurrent SetSearchers")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestResolverRanksAndDemotesLowSeeders(t *testing.T) {
	prowlarr := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Dune.2021.2160p.DV.HEVC.LostFilm", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 100, Tracker: "rutracker", SizeBytes: 50 << 30},
		{Title: "Dune.2021.1080p.WEB-DL.Дубляж", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 4, Tracker: "rutor"},
	}}
	jacred := &fakeSearcher{id: "jacred_local", results: []torrents.Result{
		{Title: "Dune.2021.1080p.WEB-DL.Дубляж", MagnetURI: "magnet:?xt=urn:btih:cccc", InfoHash: "cccc", Seeders: 40, Tracker: "kinozal"},
		// Duplicate magnet from another aggregator must be deduplicated.
		{Title: "Dune.2021.2160p.DV.HEVC.LostFilm", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 100, Tracker: "rutracker"},
	}}
	resolver := NewResolver([]torrents.Searcher{prowlarr, jacred}, health.NewTracker(3, time.Minute), 2*time.Second)
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Дюна", PreferredStudio: "Дубляж"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3: %+v", len(options), options)
	}
	if options[2].Seeders == nil || *options[2].Seeders != 4 || !options[2].LowSeeders {
		t.Fatalf("low-seed torrent must be demoted to the end: %+v", options[2])
	}
	for i, opt := range options[:2] {
		if opt.LowSeeders {
			t.Fatalf("option %d must not be low-seed", i)
		}
	}
	// The healthy dubbed 1080p (40 seeds, +50 dub) outranks healthy 4K DV (100 seeds, 40 weight):
	// 60+25+50=135 vs 150+40=190 -> 4K DV is first, dubbed second.
	if options[0].Quality != "4K_DV" || options[1].VoiceStudio == nil || *options[1].VoiceStudio != "Дубляж" {
		t.Fatalf("unexpected ranking: %+v", options)
	}
	if options[0].SourceType != "torrent" || options[0].PlayURL != "magnet:?xt=urn:btih:aaaa" || options[0].MagnetURI == nil {
		t.Fatalf("unexpected option shape: %+v", options[0])
	}
	if options[0].HealthScore <= options[1].HealthScore {
		t.Fatalf("scores must be sorted: %v vs %v", options[0].HealthScore, options[1].HealthScore)
	}
	if options[1].HasRUSubs {
		t.Fatal("no subs marker in title => HasRUSubs must stay false")
	}
}

func TestResolverPartialFailureAndTimeout(t *testing.T) {
	good := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{{Title: "Film.1080p", MagnetURI: "magnet:?xt=urn:btih:dddd", Seeders: 20}}}
	bad := &fakeSearcher{id: "jacred_local", err: errors.New("down")}
	slow := &fakeSearcher{id: "slow", results: []torrents.Result{{Title: "Slow.720p", MagnetURI: "magnet:?xt=urn:btih:eeee", Seeders: 50}}, delay: 2 * time.Second}
	tracker := health.NewTracker(3, time.Minute)
	resolver := NewResolver([]torrents.Searcher{good, bad, slow}, tracker, 150*time.Millisecond)

	started := time.Now()
	options, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 900*time.Millisecond {
		t.Fatalf("hard timeout was not respected: %v", elapsed)
	}
	if len(options) != 1 || options[0].Title != "Film.1080p" {
		t.Fatalf("expected partial results only, got %+v", options)
	}
	state, ok := tracker.Get("jacred_local")
	if !ok || state.ConsecutiveFailures != 1 {
		t.Fatalf("failed searcher must be recorded: %+v", state)
	}

	allBad := NewResolver([]torrents.Searcher{bad}, nil, time.Second)
	if _, err := allBad.Resolve(context.Background(), ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("all searchers failed must return error")
	}
	if _, err := NewResolver(nil, nil, 0).Resolve(context.Background(), ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("no searchers configured must return error")
	}
	if _, err := NewResolver([]torrents.Searcher{good}, nil, 0).Resolve(context.Background(), ResolveRequest{Title: "   "}); err == nil {
		t.Fatal("empty title must fail")
	}
}

func TestResolverSkipsCooldownSearcher(t *testing.T) {
	tracker := health.NewTracker(1, time.Hour)
	tracker.RecordFailure("prowlarr_local", errors.New("down"))
	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{{Title: "x", MagnetURI: "magnet:?xt=urn:btih:ffff"}}}
	resolver := NewResolver([]torrents.Searcher{searcher}, tracker, time.Second)
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("all searchers in cooldown must return an error")
	}
	if searcher.calls.Load() != 0 {
		t.Fatal("searcher in cooldown must not be called")
	}
}

func TestMagnetAndRAMProfiles(t *testing.T) {
	hash, err := TorrentInfoHash("magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=Test")
	if err != nil || hash != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Fatalf("hash = %q, err = %v", hash, err)
	}
	for _, bad := range []string{"", "http://example.org/file.torrent", "magnet:?xt=urn:sha1:abc", "magnet:?dn=no-hash"} {
		if _, err := TorrentInfoHash(bad); !errors.Is(err, ErrInvalidMagnet) {
			t.Errorf("TorrentInfoHash(%q) error = %v, want ErrInvalidMagnet", bad, err)
		}
	}
	tv, ok := RAMProfileFor("tv")
	if !ok || tv.MinRAMMB != 64 || tv.MaxRAMMB != 128 {
		t.Fatalf("tv profile = %+v", tv)
	}
	mobile, _ := RAMProfileFor("MOBILE")
	if mobile.MinRAMMB != 96 || mobile.MaxRAMMB != 128 {
		t.Fatalf("mobile profile = %+v", mobile)
	}
	desktop, _ := RAMProfileFor("desktop")
	if desktop.MinRAMMB != 512 || desktop.MaxRAMMB != 512 {
		t.Fatalf("desktop profile = %+v", desktop)
	}
	if _, ok := RAMProfileFor("toaster"); ok {
		t.Fatal("unknown device_class must be rejected")
	}
}

func TestStreamerWithFakeTorrServer(t *testing.T) {
	var added atomic.Int32
	var removed atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torrent/add":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if payload["link"] == "" || payload["save_to_db"] != false {
				t.Errorf("unexpected add payload: %v", payload)
			}
			added.Add(1)
			_, _ = w.Write([]byte(`{"title":"Dune"}`))
		case "/torrents":
			_, _ = w.Write([]byte(`[
				{"title":"Other","hash":"1111","stat":"3","stat_string":"Torrent working"},
				{"title":"Dune 2021","hash":"ABCDEF0123456789ABCDEF0123456789ABCDEF01","stat":"3","stat_string":"Torrent working","seeders":77,"peers":12,"download_speed":1048576,"upload_speed":2048,"preloaded_bytes":268435456,"preload_size":536870912}
			]`))
		case "/torrent/remove":
			removed.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))
	streamer.sleep = func(context.Context, time.Duration) error { return nil }
	ctx := context.Background()
	magnet := "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=Dune"

	result, err := streamer.Stream(ctx, StreamRequest{MagnetURI: magnet, FileIndex: 1, DeviceClass: "tv"})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if added.Load() != 1 {
		t.Fatal("torrent must be added to TorrServer")
	}
	if result.Hash != "abcdef0123456789abcdef0123456789abcdef01" || result.Title != "Dune 2021" || result.FileIndex != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Profile.MaxRAMMB != 128 || result.Profile.DeviceClass != "tv" {
		t.Fatalf("RAM profile not applied: %+v", result.Profile)
	}
	if result.Stats.Seeders != 77 || result.Stats.PreloadedBytes != 268435456 || result.Stats.PreloadSize != 536870912 {
		t.Fatalf("stats not mapped: %+v", result.Stats)
	}
	if !strings.Contains(result.StreamURL, "/stream?") || !strings.Contains(result.StreamURL, "index=1") || !strings.Contains(result.StreamURL, "link=abcdef0123456789abcdef0123456789abcdef01") {
		t.Fatalf("stream url = %q", result.StreamURL)
	}

	if err := streamer.Stop(ctx, result.Hash); err != nil || removed.Load() != 1 {
		t.Fatalf("Stop failed: %v (removed=%d)", err, removed.Load())
	}

	if _, err := streamer.Stream(ctx, StreamRequest{MagnetURI: "http://evil.example/x", DeviceClass: "tv"}); !errors.Is(err, ErrInvalidMagnet) {
		t.Fatalf("bad magnet error = %v", err)
	}
	if _, err := streamer.Stream(ctx, StreamRequest{MagnetURI: magnet, DeviceClass: "toaster"}); !errors.Is(err, ErrInvalidDeviceClass) {
		t.Fatalf("bad device error = %v", err)
	}
	if _, err := streamer.Stream(ctx, StreamRequest{MagnetURI: magnet, FileIndex: -1, DeviceClass: "tv"}); err == nil {
		t.Fatal("negative file_index must fail")
	}
}

func TestStreamerWithMatrixAPI(t *testing.T) {
	var actions []string
	hash := "abcdef0123456789abcdef0123456789abcdef01"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		action, _ := payload["action"].(string)
		actions = append(actions, action)
		switch action {
		case "add":
			if payload["link"] == "" || payload["save_to_db"] != false {
				t.Errorf("unexpected add payload: %v", payload)
			}
			_, _ = w.Write([]byte(`{"title":"Dune","hash":"` + hash + `","stat":1,"stat_string":"Torrent getting info"}`))
		case "list":
			_, _ = w.Write([]byte(`[{
				"title":"Dune 2021","name":"Dune.2021.mkv","hash":"` + hash + `","stat":3,"stat_string":"Torrent working",
				"torrent_size":5000000000,"download_speed":1048576.5,"upload_speed":2048,
				"total_peers":120,"active_peers":15,"connected_seeders":77,
				"file_stats":[
					{"id":1,"path":"Dune.2021.srt","length":1000},
					{"id":2,"path":"Dune.2021.1080p.mkv","length":4500000000},
					{"id":3,"path":"cover.jpg","length":50000}
				]
			}]`))
		case "drop":
			if payload["hash"] != hash {
				t.Errorf("unexpected drop payload: %v", payload)
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"unknown action"}`))
		}
	}))
	defer server.Close()

	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))
	streamer.sleep = func(context.Context, time.Duration) error { return nil }
	magnet := "magnet:?xt=urn:btih:" + hash + "&dn=Dune"
	result, err := streamer.Stream(context.Background(), StreamRequest{MagnetURI: magnet, DeviceClass: "desktop"})
	if err != nil {
		t.Fatalf("Stream with MatriX API: %v", err)
	}
	if result.FileIndex != 2 || len(result.Files) != 3 {
		t.Fatalf("auto file selection failed: file_index=%d files=%+v", result.FileIndex, result.Files)
	}
	if result.Title != "Dune 2021" || result.Stats.Seeders != 77 || result.Stats.Peers != 120 || result.Stats.DownloadSpeed != 1048577 || result.Stats.Stat != "3" {
		t.Fatalf("MatriX stats mapping wrong: %+v", result)
	}
	if !strings.Contains(result.StreamURL, "index=2") {
		t.Fatalf("stream URL must use selected file index: %s", result.StreamURL)
	}
	if err := streamer.Stop(context.Background(), hash); err != nil {
		t.Fatalf("Stop with MatriX API: %v", err)
	}
	if len(actions) != 3 || actions[0] != "add" || actions[1] != "list" || actions[2] != "drop" {
		t.Fatalf("unexpected MatriX actions: %v", actions)
	}
}

func TestStreamerFailsWhenTorrentNeverAppears(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/torrents" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	streamer := NewStreamer(NewTorrServer(server.URL, server.Client()))
	streamer.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := streamer.Stream(context.Background(), StreamRequest{MagnetURI: "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", DeviceClass: "mobile"})
	if err == nil || !strings.Contains(err.Error(), "не зарегистрировал") {
		t.Fatalf("expected registration timeout error, got %v", err)
	}
}

func TestStreamerFailsWithoutTorrServerURL(t *testing.T) {
	streamer := NewStreamer(NewTorrServer("", nil))
	if _, err := streamer.Stream(context.Background(), StreamRequest{MagnetURI: "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", DeviceClass: "tv"}); err == nil {
		t.Fatal("empty TORRSERVER_URL must fail")
	}
}

func TestResolveRequestKPIDBindingAndCacheKey(t *testing.T) {
	var req ResolveRequest
	if err := json.Unmarshal([]byte(`{"title":"Матрица","kp_id":301}`), &req); err != nil {
		t.Fatalf("kp_id JSON bind: %v", err)
	}
	if req.KPID != 301 {
		t.Fatalf("KPID = %d, want 301", req.KPID)
	}
	resolver := NewResolver(nil, nil, time.Second)
	base := resolver.cacheKey(ResolveRequest{Title: "Матрица"}, "")
	withKP := resolver.cacheKey(ResolveRequest{Title: "Матрица", KPID: 301}, "")
	if base == withKP {
		t.Fatal("cache key must include kp_id")
	}
}
