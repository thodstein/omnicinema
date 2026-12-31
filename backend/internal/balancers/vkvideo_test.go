package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func vkFixtureVideo(id, ownerID int64, title string, duration int, mediaBase string) vkVideo {
	return vkVideo{
		ID:          id,
		OwnerID:     ownerID,
		Title:       title,
		Description: "Описание",
		Duration:    duration,
		Type:        "video",
		Width:       3840,
		Height:      2160,
		ShareURL:    "https://vkvideo.ru/video" + fmt.Sprintf("%d_%d", ownerID, id),
		Files: vkVideoFiles{
			MP4144:  mediaBase + "/media/144.mp4",
			MP4720:  mediaBase + "/media/720.mp4",
			MP41080: mediaBase + "/media/1080.mp4",
			MP42160: mediaBase + "/media/2160.mp4",
			HLS:     mediaBase + "/media/master.m3u8",
			HLSFMP4: mediaBase + "/media/master-fmp4.m3u8",
		},
		Subtitles: []vkVideoSubtitle{{Lang: "ru", Title: "ru_auto.vtt", IsAuto: true}},
	}
}

type vkTestServer struct {
	server       *httptest.Server
	authCalls    atomic.Int32
	searchCalls  atomic.Int32
	videoGetCall atomic.Int32
	mu           sync.Mutex
	tokens       []string
	lastVideos   string
	expires      int64
	tokenValue   string
	failSearch   bool
	emptySearch  bool
	emptyGet     bool
	apiErrorCode int
	rejectToken  string
	authStatus   int
	searchStatus int
	videoHeader  http.Header
	delay        time.Duration
}

func newVKTestServer(t *testing.T, tokenValue string, expires int64) *vkTestServer {
	t.Helper()
	ts := &vkTestServer{tokenValue: tokenValue, expires: expires}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		ts.authCalls.Add(1)
		if ts.delay > 0 {
			time.Sleep(ts.delay)
		}
		if ts.authStatus != 0 {
			w.WriteHeader(ts.authStatus)
			return
		}
		if r.Method != http.MethodPost || !strings.Contains(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			http.Error(w, "bad method", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.Form.Get("app_id") != "6287487" || r.Form.Get("client_id") != "6287487" || r.Form.Get("version") != "1" ||
			!strings.Contains(r.Form.Get("scopes"), "video_anonymous") {
			http.Error(w, "bad token form", http.StatusBadRequest)
			return
		}
		ts.mu.Lock()
		token := ts.tokenValue
		ts.tokens = append(ts.tokens, token)
		expires := ts.expires
		ts.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "okay",
			"data": map[string]any{"access_token": token, "expires": expires, "expired_at": expires},
		})
	})
	api := func(w http.ResponseWriter, r *http.Request, method string, handle func(form url.Values, w http.ResponseWriter)) {
		if r.Method != http.MethodPost {
			http.Error(w, "bad method", http.StatusMethodNotAllowed)
			return
		}
		ts.mu.Lock()
		ts.videoHeader = r.Header.Clone()
		ts.mu.Unlock()
		if ts.delay > 0 {
			time.Sleep(ts.delay)
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("v") != "5.264" || r.URL.Query().Get("client_id") != "6287487" {
			http.Error(w, "bad api query", http.StatusBadRequest)
			return
		}
		token := r.Form.Get("access_token")
		if token == "" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		ts.mu.Lock()
		rejected := ts.rejectToken
		ts.mu.Unlock()
		if rejected != "" && token == rejected {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"error_code": 1116, "error_msg": "Anonymous token is invalid"}})
			return
		}
		if ts.apiErrorCode != 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"error_code": ts.apiErrorCode, "error_msg": "Anonymous token is invalid"}})
			return
		}
		handle(r.Form, w)
	}
	mux.HandleFunc("/method/catalog.getVideoSearchWeb2", func(w http.ResponseWriter, r *http.Request) {
		ts.searchCalls.Add(1)
		api(w, r, "catalog.getVideoSearchWeb2", func(form url.Values, w http.ResponseWriter) {
			if ts.searchStatus != 0 {
				w.WriteHeader(ts.searchStatus)
				return
			}
			if ts.failSearch {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if ts.emptySearch {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"catalog_videos": []any{}}})
				return
			}
			q := form.Get("q")
			mediaBase := "http://" + r.Host
			videos := []vkVideo{}
			if strings.Contains(strings.ToLower(q), "матрица") {
				videos = append(videos,
					vkFixtureVideo(456239349, -218359460, "Матрица (1999) 4K UHD", 8178, mediaBase),
					vkFixtureVideo(456239244, -240629538, "Матрица: Перезагрузка 2003", 8297, mediaBase),
					vkFixtureVideo(456239999, -240629538, "Матрица (1999) трейлер", 120, mediaBase),
				)
			}
			items := make([]map[string]any, 0, len(videos))
			for _, video := range videos {
				items = append(items, map[string]any{"video": video})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"catalog_videos": items}})
		})
	})
	mux.HandleFunc("/method/video.get", func(w http.ResponseWriter, r *http.Request) {
		ts.videoGetCall.Add(1)
		api(w, r, "video.get", func(form url.Values, w http.ResponseWriter) {
			ts.mu.Lock()
			ts.lastVideos = form.Get("videos")
			ts.mu.Unlock()
			if ts.emptyGet {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"items": []any{}}})
				return
			}
			mediaBase := "http://" + r.Host
			fresh := vkFixtureVideo(456239349, -218359460, "Матрица (1999) 4K UHD", 8178, mediaBase+"?fresh=1")
			fresh.Files = vkVideoFiles{
				MP4144:  mediaBase + "/fresh/144.mp4",
				MP4720:  mediaBase + "/fresh/720.mp4",
				MP41080: mediaBase + "/fresh/1080.mp4",
				MP42160: mediaBase + "/fresh/2160.mp4",
				HLS:     mediaBase + "/fresh/master.m3u8",
				HLSFMP4: mediaBase + "/fresh/master-fmp4.m3u8",
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"items": []vkVideo{fresh}}})
		})
	})
	// Local media endpoint so live fallback URLs stay on the test server.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("test"))
	})
	ts.server = httptest.NewServer(mux)
	t.Cleanup(ts.server.Close)
	return ts
}

func (ts *vkTestServer) adapter(id string) *VKVideo {
	return NewVKVideo(ts.server.URL, ts.server.URL+"/auth?act=get_anonym_token", "6287487", id, ts.server.Client())
}

func TestVKVideoSearchResolvesMovieWithFreshVideoGetAndFallbacks(t *testing.T) {
	ts := newVKTestServer(t, "tok-one", time.Now().Add(time.Hour).Unix())
	adapter := ts.adapter("vkvideo_adapter")
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1: %+v", len(options), options)
	}
	opt := options[0]
	if opt.ProviderName != "vkvideo" || opt.SourceType != "mp4" || opt.Quality != "4K" {
		t.Fatalf("unexpected option: %+v", opt)
	}
	if !strings.Contains(opt.PlayURL, "/fresh/2160.mp4") {
		t.Fatalf("play_url must come from video.get refresh, got %q", opt.PlayURL)
	}
	if len(opt.FallbackURLs) == 0 || len(opt.FallbackURLs) > vkVideoMaxFallbacks {
		t.Fatalf("fallback urls = %v", opt.FallbackURLs)
	}
	joined := strings.Join(opt.FallbackURLs, " ")
	for _, want := range []string{"/fresh/1080.mp4", "/fresh/master-fmp4.m3u8", "/fresh/master.m3u8", "/fresh/720.mp4"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("fallback urls missing %q: %v", want, opt.FallbackURLs)
		}
	}
	if strings.Contains(joined, "/fresh/2160.mp4") {
		t.Fatalf("play_url must not duplicate in fallback_urls: %v", opt.FallbackURLs)
	}
	if !opt.HasRUSubs {
		t.Fatal("RU subtitles must be detected")
	}
	if opt.Headers["User-Agent"] == "" {
		t.Fatalf("browser UA header expected: %+v", opt.Headers)
	}
	if ts.authCalls.Load() != 1 || ts.searchCalls.Load() != 1 || ts.videoGetCall.Load() != 1 {
		t.Fatalf("calls auth=%d search=%d videoGet=%d", ts.authCalls.Load(), ts.searchCalls.Load(), ts.videoGetCall.Load())
	}
	ts.mu.Lock()
	videos := ts.lastVideos
	ts.mu.Unlock()
	if videos != "-218359460_456239349" {
		t.Fatalf("video.get videos = %q", videos)
	}
	if !strings.HasPrefix(opt.SourceID, "vkvideo_adapter:-218359460_456239349:") {
		t.Fatalf("source_id = %q", opt.SourceID)
	}
}

func TestVKVideoTokenCachedAndRefreshedByExpiry(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	expires := now.Add(2 * time.Hour).Unix()
	ts := newVKTestServer(t, "tok-cached", expires)
	adapter := ts.adapter("vkvideo_adapter")
	adapter.now = func() time.Time { return now }
	req := streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"}
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("first search: %v", err)
	}
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("second search: %v", err)
	}
	if ts.authCalls.Load() != 1 {
		t.Fatalf("token must be cached, auth calls = %d", ts.authCalls.Load())
	}
	// Advance past expiry: next request must fetch a fresh token.
	now = now.Add(3 * time.Hour)
	ts.mu.Lock()
	ts.tokenValue = "tok-refreshed"
	ts.mu.Unlock()
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("search after expiry: %v", err)
	}
	if ts.authCalls.Load() != 2 {
		t.Fatalf("expired token must be refreshed, auth calls = %d", ts.authCalls.Load())
	}
	ts.mu.Lock()
	tokens := append([]string(nil), ts.tokens...)
	ts.mu.Unlock()
	if len(tokens) != 2 || tokens[0] != "tok-cached" || tokens[1] != "tok-refreshed" {
		t.Fatalf("tokens = %v", tokens)
	}
}

func TestVKVideoRefreshesTokenOnAPIError1116(t *testing.T) {
	ts := newVKTestServer(t, "tok-stale", time.Now().Add(time.Hour).Unix())
	ts.rejectToken = "tok-stale"
	adapter := ts.adapter("vkvideo_adapter")
	// Seed a cached token, then switch the token endpoint to the fresh value.
	if _, err := adapter.accessToken(context.Background(), false); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	ts.mu.Lock()
	ts.tokenValue = "tok-fresh"
	ts.mu.Unlock()
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("search after token refresh: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("options empty after token refresh")
	}
	if ts.authCalls.Load() != 2 {
		t.Fatalf("invalid API token must trigger re-auth, auth calls = %d", ts.authCalls.Load())
	}
	ts.mu.Lock()
	tokens := append([]string(nil), ts.tokens...)
	ts.mu.Unlock()
	if len(tokens) != 2 || tokens[0] != "tok-stale" || tokens[1] != "tok-fresh" {
		t.Fatalf("tokens = %v", tokens)
	}
}

func TestVKVideoRefreshesTokenOnHTTP401(t *testing.T) {
	var authCalls, apiCalls atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			authCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type": "okay",
				"data": map[string]any{"access_token": fmt.Sprintf("tok-%d", authCalls.Load()), "expires": time.Now().Add(time.Hour).Unix()},
			})
		case "/method/catalog.getVideoSearchWeb2":
			apiCalls.Add(1)
			if apiCalls.Load() == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			video := vkFixtureVideo(456239349, -218359460, "Матрица (1999)", 8178, "http://"+r.Host)
			_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"catalog_videos": []any{map[string]any{"video": video}}}})
		case "/method/video.get":
			video := vkFixtureVideo(456239349, -218359460, "Матрица (1999)", 8178, "http://"+r.Host)
			_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"items": []vkVideo{video}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewVKVideo(server.URL, server.URL+"/auth", "6287487", "vkvideo_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if err != nil {
		t.Fatalf("SearchRequest after 401: %v", err)
	}
	if len(options) != 1 || authCalls.Load() != 2 || apiCalls.Load() < 2 {
		t.Fatalf("options=%d auth=%d api=%d", len(options), authCalls.Load(), apiCalls.Load())
	}
}

func TestVKVideoFallbackToSearchFilesWhenVideoGetEmpty(t *testing.T) {
	ts := newVKTestServer(t, "tok-one", time.Now().Add(time.Hour).Unix())
	ts.emptyGet = true
	adapter := ts.adapter("vkvideo_adapter")
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].PlayURL, "/media/2160.mp4") {
		t.Fatalf("search files fallback failed: %+v", options)
	}
}

func TestVKVideoErrNoMatchAndErrors(t *testing.T) {
	ts := newVKTestServer(t, "tok-one", time.Now().Add(time.Hour).Unix())
	ts.emptySearch = true
	adapter := ts.adapter("vkvideo_adapter")
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Несуществующий фильм", Year: 1999, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty search must return ErrNoMatch, got %v", err)
	}
	if ts.videoGetCall.Load() != 0 {
		t.Fatalf("video.get must not be called for no-match: %d", ts.videoGetCall.Load())
	}
	// Year mismatch yields ErrNoMatch without video.get.
	ts.emptySearch = false
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1985, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("year mismatch must return ErrNoMatch, got %v", err)
	}
	// Server error must be a real failure, not ErrNoMatch.
	ts.failSearch = true
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("HTTP 500 must not be ErrNoMatch: %v", err)
	}
}

func TestVKVideoFiltersDurationYearMarkersAndSeries(t *testing.T) {
	videos := []vkVideo{
		{ID: 1, OwnerID: -1, Title: "Матрица (1999) 4K UHD", Duration: 8178, Type: "video"},
		{ID: 2, OwnerID: -2, Title: "Матрица (1999) трейлер", Duration: 120, Type: "video"},
		{ID: 3, OwnerID: -3, Title: "Матрица: Перезагрузка 2003", Duration: 8297, Type: "video"},
		{ID: 4, OwnerID: -4, Title: "Матрица", Duration: 300, Type: "video", Description: "Год: 1999"},
		{ID: 5, OwnerID: -5, Title: "Матрица (1999)", Duration: 5000, Type: "music"},
		{ID: 6, OwnerID: -6, Title: "Шоу S01E02", Duration: 3600, Type: "video"},
		{ID: 7, OwnerID: -7, Title: "Шоу S01E03", Duration: 3600, Type: "video"},
		{ID: 8, OwnerID: -8, Title: "Шоу без маркеров", Duration: 3600, Type: "video"},
		{ID: 9, OwnerID: -9, Title: "Клип группы", Duration: 60, Type: "video"},
	}
	movies := filterVKVideoCandidates(videos, streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if len(movies) != 1 || movies[0].ID != 1 {
		t.Fatalf("movie candidates = %+v, want only id=1", movies)
	}
	// Without year, marker/duration still filter and the exact cleaned title matches.
	movies = filterVKVideoCandidates(videos, streams.ResolveRequest{Title: "Матрица", Category: "movies"})
	if len(movies) != 1 || movies[0].ID != 1 {
		t.Fatalf("movie candidates without year = %+v", movies)
	}
	series := filterVKVideoCandidates(videos, streams.ResolveRequest{Title: "Шоу", Category: "series", Season: 1, Episode: 2})
	if len(series) != 1 || series[0].ID != 6 {
		t.Fatalf("series candidates = %+v, want id=6", series)
	}
	clips := filterVKVideoCandidates(videos, streams.ResolveRequest{Title: "Клип группы", Category: "clips"})
	if len(clips) != 1 || clips[0].ID != 9 {
		t.Fatalf("clips candidates = %+v, want id=9", clips)
	}
}

func TestVKVideoTitleCleaningAndMatching(t *testing.T) {
	cases := []struct {
		title string
		req   streams.ResolveRequest
		want  bool
	}{
		{"Матрица (1999) 4K UHD", streams.ResolveRequest{Title: "Матрица"}, true},
		{"🎬Матрица (1999) - 4K UHD 📽", streams.ResolveRequest{Title: "Матрица"}, true},
		{"Матрица 1 [ 4K ] [ Blu-Ray ] 1999", streams.ResolveRequest{Title: "Матрица", Year: 1999}, true},
		{"Матрица: Перезагрузка 2003", streams.ResolveRequest{Title: "Матрица", Year: 1999}, false},
		{"Дюна (2021) Dune: Part One 18+", streams.ResolveRequest{Title: "Дюна", Year: 2021}, true},
		{"The Matrix (1999) 1080p", streams.ResolveRequest{Title: "Матрица", OriginalTitle: "The Matrix"}, true},
		{"Другое кино (1999)", streams.ResolveRequest{Title: "Матрица"}, false},
	}
	for _, tc := range cases {
		if got := vkVideoTitleMatches(tc.title, tc.req); got != tc.want {
			t.Errorf("vkVideoTitleMatches(%q, %+v) = %v, want %v", tc.title, tc.req, got, tc.want)
		}
	}
}

func TestVKVideoAppliesToRejectsKidsAndRespectsCategories(t *testing.T) {
	adapter := NewVKVideo("https://web.api.vk.ru", "https://login.vk.ru/?act=get_anonym_token", "", "", nil)
	if adapter.ID() != "vkvideo_adapter" {
		t.Fatalf("default id = %q", adapter.ID())
	}
	if adapter.AppliesTo(streams.ResolveRequest{Category: "movies", ProfileType: "kids"}) {
		t.Fatal("vkvideo must reject Kids profile")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "movies", ProfileType: "standard"}) {
		t.Fatal("vkvideo must accept standard movies by default")
	}
	adapter.SetCategories([]string{"movies", "series"})
	if adapter.AppliesTo(streams.ResolveRequest{Category: "clips"}) {
		t.Fatal("manifest categories must restrict vkvideo")
	}
}

func TestVKVideoSSRFValidationDropsPrivateFileURLs(t *testing.T) {
	adapter := NewVKVideo("https://web.api.vk.ru", "https://login.vk.ru/?act=get_anonym_token", "6287487", "vkvideo_adapter", nil)
	video := vkVideo{
		ID: 1, OwnerID: -1, Title: "Матрица (1999)", Duration: 8178, Type: "video", Height: 1080,
		Files: vkVideoFiles{
			MP42160: "http://127.0.0.1:8080/private.mp4",
			MP41440: "http://192.168.1.10/lan.mp4",
			MP41080: "http://user:pass@cdn.example/public.mp4",
			MP4720:  "https://cdn.example/720.mp4",
		},
	}
	options, err := adapter.buildOptions(video, streams.ResolveRequest{Title: "Матрица"})
	if err != nil || len(options) != 1 {
		t.Fatalf("buildOptions: %+v, %v", options, err)
	}
	if options[0].PlayURL != "https://cdn.example/720.mp4" {
		t.Fatalf("private/userinfo URLs must be dropped, play_url = %q", options[0].PlayURL)
	}
	for _, fallback := range options[0].FallbackURLs {
		if strings.Contains(fallback, "127.0.0.1") || strings.Contains(fallback, "192.168.1.10") || strings.Contains(fallback, "user:pass") {
			t.Fatalf("unsafe URL leaked into fallback_urls: %v", options[0].FallbackURLs)
		}
	}
}

func TestVKVideoTimeoutAndMissingConfig(t *testing.T) {
	ts := newVKTestServer(t, "tok-one", time.Now().Add(time.Hour).Unix())
	adapter := ts.adapter("vkvideo_adapter")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	ts.delay = 100 * time.Millisecond
	_, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Матрица", Year: 1999, Category: "movies"})
	if err == nil {
		t.Fatal("timeout must return an error")
	}
	empty := NewVKVideo("", "", "", "", nil)
	if _, err := empty.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица"}); err == nil {
		t.Fatal("empty base_url must fail")
	}
	noAuth := NewVKVideo("https://web.api.vk.ru", "", "", "", nil)
	if _, err := noAuth.accessToken(context.Background(), false); err == nil {
		t.Fatal("missing auth_url must fail")
	}
	noClient := NewVKVideo("https://web.api.vk.ru", "https://login.vk.ru/?act=get_anonym_token", "", "vkvideo_adapter", nil)
	if _, err := noClient.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица"}); err == nil || !strings.Contains(err.Error(), "client_id") {
		t.Fatalf("missing client_id must fail, got %v", err)
	}
}
