package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const animeVostTestBase = "https://api.animevost.org"

func animeVostFrameFixture(playID string) string {
	return `<html><body><script>var player = new Playerjs({ "id":"player", ` +
		`"file":"[SD (480p)]https://std.miskuzi.link/` + playID + `.mp4?md5=sd1&time=9999999999 or ` +
		`https://std.miskuzi.link/` + playID + `.mp4?md5=sd2&time=9999999999 or ` +
		`https://old.trn.su/` + playID + `.mp4?md5=old&time=1,[HD (720р)]` +
		`https://hd.miskuzi.link/720/` + playID + `.mp4?md5=hd1&time=9999999999 or ` +
		`https://std.miskuzi.link/` + playID + `.mp4?md5=sd1&time=9999999999" });</script></body></html>`
}

func animeVostInfoFixture(title, series string) map[string]any {
	return map[string]any{
		"state": []map[string]string{{"status": "ok"}},
		"data": []map[string]any{{
			"id":     1000,
			"title":  title,
			"year":   "2012",
			"series": series,
		}},
	}
}

func TestAnimeVostResolveSuccess(t *testing.T) {
	var apiCalls, frameCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			atomic.AddInt32(&apiCalls, 1)
			if r.Header.Get("User-Agent") != animeVostAPIUserAgent {
				t.Errorf("API User-Agent = %q, want %q", r.Header.Get("User-Agent"), animeVostAPIUserAgent)
			}
			if !strings.Contains(r.Header.Get("Accept"), "application/json") {
				t.Errorf("API Accept = %q", r.Header.Get("Accept"))
			}
			writeJSON(w, http.StatusOK, animeVostInfoFixture(
				"Волшебник Кайто / Magic Kaito [1-12 из 12]",
				"{'1 серия':'111','2 серия':'222'}",
			))
		case "/frame5.php":
			atomic.AddInt32(&frameCalls, 1)
			if got := r.URL.Query().Get("play"); got != "111" {
				t.Errorf("play = %q, want 111", got)
			}
			if r.Header.Get("Referer") != "https://animevost.org/" {
				t.Errorf("frame Referer = %q", r.Header.Get("Referer"))
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
				t.Errorf("frame User-Agent = %q", r.Header.Get("User-Agent"))
			}
			_, _ = io.WriteString(w, animeVostFrameFixture("111"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID:     "animevost:1000",
		Episode:     1,
		Category:    "anime",
		ProfileType: "standard",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2 (720p + SD): %+v", len(options), options)
	}
	hd := options[0]
	if hd.Quality != "720p" || hd.SourceType != "mp4" || hd.ProviderName != "animevost" {
		t.Fatalf("unexpected HD option: %+v", hd)
	}
	if hd.PlayURL != "https://hd.miskuzi.link/720/111.mp4?md5=hd1&time=9999999999" {
		t.Fatalf("HD play URL = %q", hd.PlayURL)
	}
	if hd.VoiceStudio == nil || *hd.VoiceStudio != "AnimeVost (RU)" {
		t.Fatalf("VoiceStudio = %v", hd.VoiceStudio)
	}
	if hd.HasRUSubs {
		t.Fatal("AnimeVost streams are RU voice-over, HasRUSubs must be false")
	}
	if hd.Title != "Волшебник Кайто / Magic Kaito [1-12 из 12] — серия 1" {
		t.Fatalf("title = %q", hd.Title)
	}
	if !strings.Contains(hd.SourceID, "animevost_adapter:1000:111") {
		t.Fatalf("source_id = %q", hd.SourceID)
	}
	if len(hd.FallbackURLs) != 0 {
		t.Fatalf("HD fallbacks = %v, want none (std URL belongs to the SD option)", hd.FallbackURLs)
	}
	sd := options[1]
	if sd.Quality != "SD" {
		t.Fatalf("SD quality = %q", sd.Quality)
	}
	if sd.PlayURL != "https://std.miskuzi.link/111.mp4?md5=sd1&time=9999999999" {
		t.Fatalf("SD play URL = %q", sd.PlayURL)
	}
	if len(sd.FallbackURLs) != 1 || sd.FallbackURLs[0] != "https://std.miskuzi.link/111.mp4?md5=sd2&time=9999999999" {
		t.Fatalf("SD fallbacks = %v", sd.FallbackURLs)
	}
	for _, opt := range options {
		if strings.Contains(opt.PlayURL, "old.trn.su") || strings.Contains(opt.PlayURL, "time=1") {
			t.Fatalf("expired URL leaked into options: %+v", opt)
		}
	}
	if got := atomic.LoadInt32(&apiCalls); got != 1 {
		t.Fatalf("API calls = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&frameCalls); got != 1 {
		t.Fatalf("frame calls = %d, want 1", got)
	}
	hosts := strings.Join(rt.seenHosts(), ",")
	if !strings.Contains(hosts, "api.animevost.org") || !strings.Contains(hosts, "animevost.org") {
		t.Fatalf("seen hosts = %q, want api.animevost.org and derived frame host animevost.org", hosts)
	}
}

func TestAnimeVostEpisodeSelectionAndFrameField(t *testing.T) {
	var mu sync.Mutex
	var requestedPlays []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111','2 серия':'222'}"))
		case "/animevost/api/v0.2/GetInfo/2000":
			writeJSON(w, http.StatusOK, map[string]any{
				"state": []map[string]string{{"status": "ok"}},
				"data":  []map[string]any{{"id": 2000, "title": "Фильм", "frame": "https://animevost.org/frame5.php?play=333"}},
			})
		case "/frame5.php":
			play := r.URL.Query().Get("play")
			mu.Lock()
			requestedPlays = append(requestedPlays, play)
			mu.Unlock()
			_, _ = io.WriteString(w, animeVostFrameFixture(play))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "animevost:1000", Episode: 2,
	})
	if err != nil {
		t.Fatalf("episode 2: %v", err)
	}
	if len(options) == 0 || !strings.Contains(options[0].PlayURL, "/222.mp4") {
		t.Fatalf("episode 2 options = %+v", options)
	}
	if !strings.Contains(options[0].Title, "— серия 2") {
		t.Fatalf("episode 2 title = %q", options[0].Title)
	}

	// Episode 0 defaults to the first episode.
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"})
	if err != nil {
		t.Fatalf("default episode: %v", err)
	}
	if len(options) == 0 || !strings.Contains(options[0].PlayURL, "/111.mp4") {
		t.Fatalf("default episode options = %+v", options)
	}

	// Missing episode / season: ErrNoMatch and no extra frame requests.
	before := len(requestedPlays)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000", Episode: 99}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("episode 99 error = %v, want ErrNoMatch", err)
	}
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000", Episode: 1, Season: 2}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("season 2 error = %v, want ErrNoMatch", err)
	}
	mu.Lock()
	after := len(requestedPlays)
	mu.Unlock()
	if after != before {
		t.Fatalf("frame requested for missing episode/season: %v", requestedPlays)
	}

	// API record with a direct frame URL and no series dict.
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:2000"})
	if err != nil {
		t.Fatalf("frame field resolve: %v", err)
	}
	if len(options) == 0 || !strings.Contains(options[0].PlayURL, "/333.mp4") {
		t.Fatalf("frame field options = %+v", options)
	}
	mu.Lock()
	plays := strings.Join(requestedPlays, ",")
	mu.Unlock()
	if plays != "222,111,333" {
		t.Fatalf("requested play ids = %q, want 222,111,333", plays)
	}
}

func TestAnimeVostSeriesShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "python-dict",
			raw:  `"{'2 серия':'222','1 серия':'111'}"`,
			want: []string{"111", "222"},
		},
		{
			name: "json-object",
			raw:  `{"2 серия":"222","1 серия":"111"}`,
			want: []string{"111", "222"},
		},
		{
			name: "json-array",
			raw:  `["111","222"]`,
			want: []string{"111", "222"},
		},
		{
			name: "bare-id",
			raw:  `"2098179235"`,
			want: []string{"2098179235"},
		},
		{
			name: "empty",
			raw:  `""`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			episodes := parseAnimeVostSeries(json.RawMessage(tc.raw))
			if len(episodes) != len(tc.want) {
				t.Fatalf("episodes = %+v, want %v", episodes, tc.want)
			}
			for i, want := range tc.want {
				if episodes[i].PlayID != want || episodes[i].Number != i+1 {
					t.Fatalf("episode[%d] = %+v, want play %s number %d", i, episodes[i], want, i+1)
				}
			}
		})
	}
}

func TestAnimeVostAppliesToCategoriesAndPlayerHost(t *testing.T) {
	adapter := NewAnimeVost(animeVostTestBase, "", nil)
	if adapter.ID() != "animevost_adapter" {
		t.Fatalf("default ID = %q", adapter.ID())
	}
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "animevost:1000"}) {
		t.Fatal("AppliesTo(animevost:1000) = false, want true")
	}
	for _, req := range []streams.ResolveRequest{
		{MediaID: "tmdb:123"},
		{MediaID: "animevost:abc"},
		{MediaID: "animevost:"},
		{Title: "Волшебник Кайто"},
		{MediaID: "animevost:1000", ProfileType: "kids"},
	} {
		if adapter.AppliesTo(req) {
			t.Errorf("AppliesTo(%+v) = true, want false", req)
		}
	}
	adapter.SetCategories([]string{"anime", "series"})
	if !adapter.AppliesTo(streams.ResolveRequest{MediaID: "animevost:1000", Category: "anime"}) {
		t.Fatal("AppliesTo(category anime) = false, want true")
	}
	if adapter.AppliesTo(streams.ResolveRequest{MediaID: "animevost:1000", Category: "movies"}) {
		t.Fatal("AppliesTo(category movies) = true, want false")
	}

	// SetPlayerHost overrides the derived frame host.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111'}"))
		case "/frame5.php":
			_, _ = io.WriteString(w, animeVostFrameFixture("111"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	custom := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)
	custom.SetPlayerHost("player.example")
	if _, err := custom.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"}); err != nil {
		t.Fatalf("custom player host resolve: %v", err)
	}
	if !strings.Contains(strings.Join(rt.seenHosts(), ","), "player.example") {
		t.Fatalf("frame request did not use player.example: %v", rt.seenHosts())
	}
}

func TestAnimeVostCachedBackgroundResolution(t *testing.T) {
	frameStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	var apiCalls, frameCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			atomic.AddInt32(&apiCalls, 1)
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111','2 серия':'222'}"))
		case "/frame5.php":
			atomic.AddInt32(&frameCalls, 1)
			select {
			case frameStarted <- struct{}{}:
			default:
			}
			<-release
			_, _ = io.WriteString(w, animeVostFrameFixture("111"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "animevost:1000", Episode: 1})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cutoff error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("cutoff returned too slowly: %v", elapsed)
	}
	select {
	case <-frameStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background chain never reached the frame page")
	}

	// The chain keeps running after the caller deadline and the follow-up
	// request is served from its cached result without new upstream calls.
	releaseOnce.Do(func() { close(release) })
	followCtx, followCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer followCancel()
	options, err := adapter.SearchRequest(followCtx, streams.ResolveRequest{MediaID: "animevost:1000", Episode: 1})
	if err != nil {
		t.Fatalf("follow-up resolve: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("follow-up options = %d, want 2", len(options))
	}
	if got := atomic.LoadInt32(&apiCalls); got != 1 {
		t.Fatalf("API calls = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&frameCalls); got != 1 {
		t.Fatalf("frame calls = %d, want 1", got)
	}
}

func TestAnimeVostSingleflight(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	var apiCalls, frameCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			atomic.AddInt32(&apiCalls, 1)
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111'}"))
		case "/frame5.php":
			atomic.AddInt32(&frameCalls, 1)
			entered <- struct{}{}
			<-release
			_, _ = io.WriteString(w, animeVostFrameFixture("111"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	counts := make([]int, 2)
	for i := 0; i < 2; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "animevost:1000", Episode: 1})
			errs[i] = err
			counts[i] = len(options)
		}()
	}
	<-entered
	releaseOnce.Do(func() { close(release) })
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d error: %v", i, errs[i])
		}
		if counts[i] != 2 {
			t.Fatalf("goroutine %d options = %d, want 2", i, counts[i])
		}
	}
	if got := atomic.LoadInt32(&apiCalls); got != 1 {
		t.Fatalf("API calls = %d, want 1 (singleflight)", got)
	}
	if got := atomic.LoadInt32(&frameCalls); got != 1 {
		t.Fatalf("frame calls = %d, want 1 (singleflight)", got)
	}
}

func TestAnimeVostCacheTTLsWithFakeClock(t *testing.T) {
	var mu sync.Mutex
	apiCalls, frameCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			apiCalls++
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111','2 серия':'222'}"))
		case "/frame5.php":
			frameCalls++
			_, _ = io.WriteString(w, animeVostFrameFixture(r.URL.Query().Get("play")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)
	now := time.Unix(1800000000, 0)
	adapter.now = func() time.Time { return now }
	counts := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return apiCalls, frameCalls
	}
	resolve := func(episode int) {
		t.Helper()
		options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000", Episode: episode})
		if err != nil {
			t.Fatalf("resolve episode %d: %v", episode, err)
		}
		if len(options) != 2 {
			t.Fatalf("resolve episode %d options = %d", episode, len(options))
		}
	}

	resolve(1)
	if api, frame := counts(); api != 1 || frame != 1 {
		t.Fatalf("after first resolve api=%d frame=%d, want 1/1", api, frame)
	}
	resolve(1)
	if api, frame := counts(); api != 1 || frame != 1 {
		t.Fatalf("cached resolve api=%d frame=%d, want 1/1", api, frame)
	}
	now = now.Add(4 * time.Minute)
	resolve(1)
	if api, frame := counts(); api != 1 || frame != 1 {
		t.Fatalf("within stream TTL api=%d frame=%d, want 1/1", api, frame)
	}
	// Stream cache (5 min) expired; metadata cache (30 min) still valid.
	now = now.Add(2 * time.Minute)
	resolve(1)
	if api, frame := counts(); api != 1 || frame != 2 {
		t.Fatalf("after stream TTL api=%d frame=%d, want 1/2", api, frame)
	}
	// New episode reuses cached metadata (still within 30 min).
	resolve(2)
	if api, frame := counts(); api != 1 || frame != 3 {
		t.Fatalf("episode 2 with cached metadata api=%d frame=%d, want 1/3", api, frame)
	}
	// Metadata cache expired (31 min from initial store): both refetched.
	now = now.Add(25 * time.Minute)
	resolve(1)
	if api, frame := counts(); api != 2 || frame != 4 {
		t.Fatalf("after metadata TTL api=%d frame=%d, want 2/4", api, frame)
	}
}

func TestAnimeVostNoMatchAndErrors(t *testing.T) {
	cases := []struct {
		name     string
		apiBody  string
		apiCode  int
		frame    string
		frameErr bool
		noMatch  bool
	}{
		{
			name:    "api-failed-state",
			apiCode: http.StatusOK,
			apiBody: `{"state":[{"status":"failed"}],"data":[]}`,
			noMatch: true,
		},
		{
			name:    "api-empty-series",
			apiCode: http.StatusOK,
			apiBody: `{"state":[{"status":"ok"}],"data":[{"id":1000,"title":"Пусто","series":""}]}`,
			noMatch: true,
		},
		{
			name:    "api-malformed-json",
			apiCode: http.StatusOK,
			apiBody: `{not-json`,
		},
		{
			name:    "api-http-500",
			apiCode: http.StatusInternalServerError,
			apiBody: `oops`,
		},
		{
			name:    "frame-malformed-html",
			apiCode: http.StatusOK,
			apiBody: `{"state":[{"status":"ok"}],"data":[{"id":1000,"title":"Сериал","series":"{'1 серия':'111'}"}]}`,
			frame:   `<html><body>no player here</body></html>`,
			noMatch: true,
		},
		{
			name:     "frame-http-500",
			apiCode:  http.StatusOK,
			apiBody:  `{"state":[{"status":"ok"}],"data":[{"id":1000,"title":"Сериал","series":"{'1 серия':'111'}"}]}`,
			frame:    `boom`,
			frameErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/animevost/api/v0.2/GetInfo/1000":
					w.WriteHeader(tc.apiCode)
					_, _ = io.WriteString(w, tc.apiBody)
				case "/frame5.php":
					if tc.frameErr {
						w.WriteHeader(http.StatusInternalServerError)
					}
					_, _ = io.WriteString(w, tc.frame)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, _ := newRewriteClient(t, server)
			adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)
			options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"})
			if tc.noMatch {
				if !errors.Is(err, streams.ErrNoMatch) {
					t.Fatalf("error = %v (options=%+v), want ErrNoMatch", err, options)
				}
				return
			}
			if err == nil || errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want non-ErrNoMatch upstream error", err)
			}
		})
	}

	// Non-applicable media id is an empty result.
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", nil)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Сериал"}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("title-only request error = %v, want ErrNoMatch", err)
	}
	// Missing base URL is a configuration error, not ErrNoMatch.
	noBase := NewAnimeVost("", "animevost_adapter", nil)
	if _, err := noBase.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty base error = %v, want configuration error", err)
	}
}

func TestAnimeVostRejectsPrivateStreamURLs(t *testing.T) {
	// Frame page with only private/userinfo/invalid stream URLs: nothing is emitted.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/animevost/api/v0.2/GetInfo/1000":
			writeJSON(w, http.StatusOK, animeVostInfoFixture("Сериал", "{'1 серия':'111'}"))
		case "/frame5.php":
			_, _ = io.WriteString(w, `<script>var player = new Playerjs({ "file":"[HD (720p)]http://127.0.0.1:9/private.mp4 or http://192.168.1.5/x.mp4 or https://user:pass@cdn.example/x.mp4 or https://std.miskuzi.link/111.mp4?md5=ok&time=9999999999" });</script>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://std.miskuzi.link/111.mp4?md5=ok&time=9999999999" {
		t.Fatalf("private URLs must be dropped, got %+v", options)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") || strings.Contains(host, "192.168.1.5") || strings.Contains(host, "cdn.example") {
			t.Fatalf("adapter contacted private/invalid host %q", host)
		}
	}

	// Frame record pointing to a local player URL is rejected.
	localServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/animevost/api/v0.2/GetInfo/1000" {
			writeJSON(w, http.StatusOK, map[string]any{
				"state": []map[string]string{{"status": "ok"}},
				"data":  []map[string]any{{"id": 1000, "title": "Сериал", "frame": "http://127.0.0.1:9/frame5.php?play=111"}},
			})
			return
		}
		t.Errorf("unexpected request to %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer localServer.Close()
	localClient, localRT := newRewriteClient(t, localServer)
	localAdapter := NewAnimeVost(animeVostTestBase, "animevost_adapter", localClient)
	if _, err := localAdapter.SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "animevost:1000"}); err == nil {
		t.Fatal("local frame URL must be rejected")
	}
	for _, host := range localRT.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted local host %q", host)
		}
	}
}

func TestAnimeVostLive(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_ANIMEVOST") == "" {
		t.Skip("OMNICINEMA_LIVE_ANIMEVOST not set")
	}
	adapter := NewAnimeVost("https://api.animevost.org", "animevost_adapter", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		MediaID: "animevost:1000", Episode: 1, Category: "anime",
	})
	if err != nil {
		t.Fatalf("live AnimeVost: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("live AnimeVost returned no options")
	}
	t.Logf("live AnimeVost options=%d first=%s quality=%s", len(options), options[0].PlayURL, options[0].Quality)
}
