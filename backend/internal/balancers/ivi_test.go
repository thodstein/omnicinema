package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

type iviTestServer struct {
	server *httptest.Server

	mu                sync.Mutex
	searchCalls       int
	episodeCalls      int
	lightCalls        int
	lightByID         map[int]int
	episodeRequests   []string
	lastReferer       string
	lastContentType   string
	lastLightBody     string
	delay             time.Duration
	failSearch        bool
	searchStatus      int
	failEpisodes      bool
	lightStatus       int
	emptySearchResult bool
}

func newIVITestServer(t *testing.T) *iviTestServer {
	t.Helper()
	ts := &iviTestServer{lightByID: map[int]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/mobileapi/search/v7/", func(w http.ResponseWriter, r *http.Request) {
		ts.mu.Lock()
		ts.searchCalls++
		delay := ts.delay
		fail := ts.failSearch
		status := ts.searchStatus
		empty := ts.emptySearchResult
		ts.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("app_version") != "870" {
			http.Error(w, "app_version missing", http.StatusBadRequest)
			return
		}
		if empty {
			_, _ = w.Write([]byte(`{"result":[]}`))
			return
		}
		query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
		base := "http://" + r.Host
		var result []map[string]any
		switch query {
		case "матрица времени":
			result = []map[string]any{{
				"id": 156542, "kind": 1, "object_type": "video",
				"title": "Матрица времени", "orig_title": "Before I Fall",
				"year": 2017, "kp_id": 556944, "kp_rating": "6.52", "imdb_rating": "6.40", "ivi_rating_10": 7.42,
				"restrict": 16, "drm_only": false, "content_paid_types": []string{"AVOD", "SVOD"},
				"genres":      []int{127, 105},
				"posters":     []map[string]any{{"type": "poster-vertical", "url": "https://thumbs.ivi.example/poster.jpg"}},
				"description": "<p>Школьница попадает в ловушку времени.</p>",
			}}
		case "волшебная кухня":
			result = []map[string]any{{
				"id": 20991, "kind": 2, "object_type": "compilation",
				"title": "Волшебная кухня", "years": []int{2026}, "restrict": 6,
				"drm_only": false, "content_paid_types": []string{"SVOD", "AVOD"},
				"seasons": []map[string]any{{"season_id": 17447, "number": 1, "episode_count": 155, "content_paid_types": []string{"SVOD", "AVOD"}, "fake": false}},
			}}
		case "папины дочки":
			result = []map[string]any{{
				"id": 7498, "kind": 2, "object_type": "compilation",
				"title": "Папины дочки", "years": []int{2007, 2011}, "restrict": 6,
				"drm_only": false, "content_paid_types": []string{"AVOD"},
				"seasons": []map[string]any{
					{"season_id": 771, "number": 1, "episode_count": 20, "content_paid_types": []string{"AVOD"}, "fake": false},
					{"season_id": 1320, "number": 2, "episode_count": 20, "content_paid_types": []string{"AVOD"}, "fake": false},
				},
			}}
		case "скан серий":
			result = []map[string]any{{
				"id": 7500, "kind": 2, "object_type": "compilation",
				"title": "Скан серий", "years": []int{2020}, "restrict": 12,
				"drm_only": false, "content_paid_types": []string{"AVOD"},
				"seasons": []map[string]any{
					{"season_id": 0, "number": 1, "episode_count": 0, "content_paid_types": []string{"AVOD"}, "fake": false},
					{"season_id": 0, "number": 2, "episode_count": 0, "content_paid_types": []string{"AVOD"}, "fake": false},
				},
			}}
		case "игра престолов":
			result = []map[string]any{{
				"id": 13695, "kind": 2, "object_type": "compilation",
				"title": "Игра престолов", "years": []int{2011, 2012}, "restrict": 18,
				"drm_only": true, "content_paid_types": []string{"SVOD"},
				"seasons": []map[string]any{{"season_id": 6487, "number": 1, "episode_count": 10, "content_paid_types": []string{"SVOD"}, "fake": false}},
			}}
		case "ошибка 4500":
			result = []map[string]any{{
				"id": 9001, "kind": 1, "object_type": "video", "title": "Ошибка 4500", "year": 2020,
				"restrict": 16, "drm_only": false, "content_paid_types": []string{"AVOD"},
			}}
		case "ошибка 4506":
			result = []map[string]any{{
				"id": 9002, "kind": 1, "object_type": "video", "title": "Ошибка 4506", "year": 2020,
				"restrict": 16, "drm_only": false, "content_paid_types": []string{"AVOD"},
			}}
		case "ошибка api":
			result = []map[string]any{{
				"id": 9003, "kind": 1, "object_type": "video", "title": "Ошибка API", "year": 2020,
				"restrict": 16, "drm_only": false, "content_paid_types": []string{"AVOD"},
			}}
		case "пустые файлы":
			result = []map[string]any{{
				"id": 9004, "kind": 1, "object_type": "video", "title": "Пустые файлы", "year": 2020,
				"restrict": 16, "drm_only": false, "content_paid_types": []string{"AVOD"},
			}}
		default:
			result = []map[string]any{}
		}
		_ = base
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
	})
	mux.HandleFunc("/mobileapi/videofromcompilation/v5/", func(w http.ResponseWriter, r *http.Request) {
		ts.mu.Lock()
		ts.episodeCalls++
		ts.episodeRequests = append(ts.episodeRequests, r.URL.RawQuery)
		fail := ts.failEpisodes
		ts.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("app_version") != "870" {
			http.Error(w, "app_version missing", http.StatusBadRequest)
			return
		}
		id := r.URL.Query().Get("id")
		from := r.URL.Query().Get("from")
		var episodes []map[string]any
		switch id {
		case "20991":
			if from == "0" {
				episodes = []map[string]any{
					{"id": 634246, "title": "Английский кекс", "season": 1, "episode": 1},
					{"id": 634247, "title": "Вареники", "season": 1, "episode": 2},
				}
			}
		case "7498":
			if from == "20" {
				episodes = []map[string]any{{"id": 777001, "title": "Серия 1", "season": 2, "episode": 1}}
			} else if from == "0" {
				episodes = []map[string]any{{"id": 700001, "title": "Серия 1", "season": 1, "episode": 1}}
			}
		case "7500":
			switch from {
			case "0":
				episodes = make([]map[string]any, 0, 100)
				for episode := 1; episode <= 100; episode++ {
					episodes = append(episodes, map[string]any{"id": 800000 + episode, "title": "Серия", "season": 1, "episode": episode})
				}
			case "100":
				episodes = []map[string]any{{"id": 888001, "title": "Серия", "season": 2, "episode": 1}}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": episodes})
	})
	mux.HandleFunc("/light/", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		ts.mu.Lock()
		ts.lightCalls++
		ts.lastReferer = r.Header.Get("Referer")
		ts.lastContentType = r.Header.Get("Content-Type")
		ts.lastLightBody = string(raw)
		delay := ts.delay
		status := ts.lightStatus
		ts.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		var payload struct {
			Params []json.RawMessage `json:"params"`
			Method string            `json:"method"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil || payload.Method != "da.content.get" || len(payload.Params) != 2 {
			http.Error(w, "bad light body", http.StatusBadRequest)
			return
		}
		var contentID int
		if err := json.Unmarshal(payload.Params[0], &contentID); err != nil {
			http.Error(w, "bad content id", http.StatusBadRequest)
			return
		}
		var meta struct {
			ContentID int    `json:"contentid"`
			Site      string `json:"site"`
			Device    string `json:"device"`
		}
		if err := json.Unmarshal(payload.Params[1], &meta); err != nil || meta.ContentID != contentID || meta.Site != "s173" {
			http.Error(w, "bad content meta", http.StatusBadRequest)
			return
		}
		ts.mu.Lock()
		ts.lightByID[contentID]++
		ts.mu.Unlock()
		mediaBase := "http://" + r.Host
		file := func(format, name string, size int64) map[string]any {
			return map[string]any{"content_format": format, "url": mediaBase + "/media/" + name, "size_in_bytes": size, "width": "1280", "height": "720"}
		}
		switch contentID {
		case 156542:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": contentID, "files": []map[string]any{
				file("MP4-HD720", "matrix-time-720.mp4", 887029082),
				file("MP4-SHQ", "matrix-time-shq.mp4", 496389743),
				file("MP4-hi", "matrix-time-hi.mp4", 386655489),
				file("MP4-lo", "matrix-time-lo.mp4", 202910068),
			}}})
		case 634246, 777001, 888001:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": contentID, "files": []map[string]any{
				file("MP4-HD720", fmt.Sprintf("ep-%d-720.mp4", contentID), 1000),
				file("MP4-SHQ", fmt.Sprintf("ep-%d-shq.mp4", contentID), 500),
			}}})
		case 9001:
			_, _ = w.Write([]byte(`{"error":{"code":4500,"message":"files_are_unavailable","origin":"NotAllowedError"}}`))
		case 9002:
			_, _ = w.Write([]byte(`{"error":{"code":4506,"message":"no data","origin":"NoRedisValidData"}}`))
		case 9003:
			_, _ = w.Write([]byte(`{"error":{"code":5000,"message":"internal error","origin":"Unknown"}}`))
		case 9004:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": contentID, "files": []any{}}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": contentID, "files": []any{}}})
		}
	})
	ts.server = httptest.NewServer(mux)
	t.Cleanup(ts.server.Close)
	return ts
}

func (ts *iviTestServer) adapter(id string) *IVI {
	adapter := NewIVI(ts.server.URL, "http://movie.opera.ivi.ru/", id, ts.server.Client())
	adapter.SetCategories([]string{"movies", "series"})
	return adapter
}

func TestIVIMovieResolveAVOD(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица времени", Year: 2017, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d: %+v", len(options), options)
	}
	opt := options[0]
	if opt.ProviderName != "ivi" || opt.SourceType != "mp4" || opt.Quality != "720p" {
		t.Fatalf("unexpected option: %+v", opt)
	}
	if !strings.HasSuffix(opt.PlayURL, "/media/matrix-time-720.mp4") {
		t.Fatalf("play_url = %q", opt.PlayURL)
	}
	if len(opt.FallbackURLs) != 3 || !strings.Contains(strings.Join(opt.FallbackURLs, " "), "matrix-time-shq.mp4") {
		t.Fatalf("fallback_urls = %v", opt.FallbackURLs)
	}
	if opt.Headers["User-Agent"] == "" {
		t.Fatalf("browser UA headers expected: %+v", opt.Headers)
	}
	if !strings.Contains(opt.Title, "Матрица времени") {
		t.Fatalf("title = %q", opt.Title)
	}
	ts.mu.Lock()
	referer, contentType, body := ts.lastReferer, ts.lastContentType, ts.lastLightBody
	lightCalls := ts.lightByID[156542]
	ts.mu.Unlock()
	if referer != "http://movie.opera.ivi.ru/" {
		t.Fatalf("Referer = %q", referer)
	}
	if !strings.Contains(contentType, "application/x-www-form-urlencoded") {
		t.Fatalf("Content-Type = %q", contentType)
	}
	if !strings.Contains(body, `"method":"da.content.get"`) || !strings.Contains(body, `"site":"s173"`) {
		t.Fatalf("light body = %q", body)
	}
	if lightCalls != 1 {
		t.Fatalf("light calls for film = %d", lightCalls)
	}
}

func TestIVISeriesResolvesEpisode(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Волшебная кухня", Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d: %+v", len(options), options)
	}
	if !strings.Contains(options[0].Title, "сезон 1, серия 1") {
		t.Fatalf("title = %q", options[0].Title)
	}
	if !strings.Contains(options[0].PlayURL, "ep-634246-720.mp4") || !strings.HasPrefix(options[0].SourceID, "ivi_adapter:634246:") {
		t.Fatalf("option = %+v", options[0])
	}
	ts.mu.Lock()
	calls := ts.lightByID[634246]
	ts.mu.Unlock()
	if calls != 1 {
		t.Fatalf("episode light calls = %d", calls)
	}
}

func TestIVISeriesUsesSeasonOffsetAndPaginationFallback(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Папины дочки", Category: "series", Season: 2, Episode: 1,
	})
	if err != nil {
		t.Fatalf("offset series: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].PlayURL, "ep-777001-720.mp4") {
		t.Fatalf("offset series options = %+v", options)
	}
	ts.mu.Lock()
	requests := append([]string(nil), ts.episodeRequests...)
	ts.mu.Unlock()
	if len(requests) == 0 || !strings.Contains(requests[0], "from=20") {
		t.Fatalf("season offset must request from=20 first: %v", requests)
	}

	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Скан серий", Category: "series", Season: 2, Episode: 1,
	})
	if err != nil {
		t.Fatalf("paginated series: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].PlayURL, "ep-888001-720.mp4") {
		t.Fatalf("paginated series options = %+v", options)
	}
	ts.mu.Lock()
	requests = append([]string(nil), ts.episodeRequests...)
	ts.mu.Unlock()
	foundSecondPage := false
	for _, request := range requests {
		if strings.Contains(request, "id=7500") && strings.Contains(request, "from=100") {
			foundSecondPage = true
		}
	}
	if !foundSecondPage {
		t.Fatalf("pagination must scan page from=100: %v", requests)
	}
}

func TestIVIRejectsSVODDRMAndTrailers(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	// SVOD + drm_only series must not even call the light endpoint.
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Игра престолов", Category: "series", Season: 1, Episode: 1,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("SVOD/DRM must return ErrNoMatch, got %v", err)
	}
	ts.mu.Lock()
	lightCalls := ts.lightCalls
	ts.mu.Unlock()
	if lightCalls != 0 {
		t.Fatalf("light must not be called for SVOD/DRM: %d", lightCalls)
	}
	// Wrong year and trailer-like markers are rejected without light calls.
	for _, req := range []streams.ResolveRequest{
		{Title: "Матрица времени", Year: 1995, Category: "movies"},
		{Title: "Матрица времени трейлер", Category: "movies"},
		{Title: "Неизвестный фильм", Category: "movies"},
	} {
		if _, err := adapter.SearchRequest(context.Background(), req); !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("request %+v must return ErrNoMatch, got %v", req, err)
		}
	}
}

func TestIVILightErrorCodesMapping(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	for _, title := range []string{"Ошибка 4500", "Ошибка 4506"} {
		_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: title, Year: 2020, Category: "movies"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("%s must map to ErrNoMatch, got %v", title, err)
		}
	}
	// Non-4500/4506 API errors stay real failures (health signal).
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Ошибка API", Year: 2020, Category: "movies"})
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("API error 5000 must be a real error, got %v", err)
	}
	// Empty files list is a no-match, not a failure.
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Пустые файлы", Year: 2020, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty files must return ErrNoMatch, got %v", err)
	}
}

func TestIVIAppliesToRejectsKidsAndSearchErrors(t *testing.T) {
	ts := newIVITestServer(t)
	adapter := ts.adapter("ivi_adapter")
	if adapter.AppliesTo(streams.ResolveRequest{Category: "movies", ProfileType: "kids"}) {
		t.Fatal("ivi must reject Kids profile")
	}
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "series", ProfileType: "standard"}) {
		t.Fatal("ivi must accept standard series")
	}
	if adapter.AppliesTo(streams.ResolveRequest{Category: "clips"}) {
		t.Fatal("manifest categories must reject clips")
	}
	ts.failSearch = true
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица времени", Category: "movies"})
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("HTTP 500 search must be a real error: %v", err)
	}
	ts.failSearch = false
	ts.emptySearchResult = true
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица времени", Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty search must be ErrNoMatch: %v", err)
	}
	// Context timeout.
	ts.delay = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	_, err = adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Матрица времени", Category: "movies"})
	if err == nil {
		t.Fatal("timeout must error")
	}
	if _, err := NewIVI("", "", "", nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица времени"}); err == nil {
		t.Fatal("empty base_url must error")
	}
}

func TestIVISSVODropsPrivateFileURLs(t *testing.T) {
	adapter := NewIVI("https://api.ivi.ru", "http://movie.opera.ivi.ru/", "ivi_adapter", nil)
	item := iviItem{ID: 1, Kind: 1, Title: "Матрица времени"}
	files := []iviLightFile{
		{ContentFormat: "MP4-HD1080", URL: "http://127.0.0.1:8080/private.mp4"},
		{ContentFormat: "MP4-HD720", URL: "http://192.168.1.5/lan.mp4"},
		{ContentFormat: "MP4-SHQ", URL: "http://user:pass@cdn.example/file.mp4"},
		{ContentFormat: "MP4-hi", URL: "http://region.dfs.ivi.ru/public.mp4", SizeInBytes: 100},
	}
	options := adapter.buildOptions(item, 1, files, streams.ResolveRequest{Title: "Матрица времени"}, false, 1, 1)
	if len(options) != 1 || options[0].PlayURL != "http://region.dfs.ivi.ru/public.mp4" {
		t.Fatalf("private/userinfo URLs must be dropped: %+v", options)
	}
	if options[0].Quality != "SD" {
		t.Fatalf("MP4-hi quality = %q", options[0].Quality)
	}
	for _, fallback := range options[0].FallbackURLs {
		if strings.Contains(fallback, "127.0.0.1") || strings.Contains(fallback, "192.168.1.5") || strings.Contains(fallback, "user:pass") {
			t.Fatalf("unsafe fallback leaked: %v", options[0].FallbackURLs)
		}
	}
}

func TestIVITitleMatchingAndHelperFunctions(t *testing.T) {
	cases := []struct {
		title string
		req   streams.ResolveRequest
		want  bool
	}{
		{"Матрица времени", streams.ResolveRequest{Title: "Матрица времени"}, true},
		{"Титаник (2012)", streams.ResolveRequest{Title: "Титаник"}, true},
		{"Титаник", streams.ResolveRequest{Title: "Матрица времени"}, false},
		{"Игра престолов", streams.ResolveRequest{Title: "Игра престолов", OriginalTitle: "Game of Thrones"}, true},
	}
	for _, tc := range cases {
		if got := iviTitleMatches(tc.title, tc.req); got != tc.want {
			t.Errorf("iviTitleMatches(%q, %+v) = %v, want %v", tc.title, tc.req, got, tc.want)
		}
	}
	if got := iviSeriesOffset([]iviSeason{{Number: 1, EpisodeCount: 10}, {Number: 2, EpisodeCount: 8}}, 2); got != 10 {
		t.Fatalf("iviSeriesOffset = %d, want 10", got)
	}
	if got := iviSeriesOffset([]iviSeason{{Number: 1, EpisodeCount: 0}}, 3); got != -1 {
		t.Fatalf("iviSeriesOffset missing counts = %d, want -1", got)
	}
	if got := pickIVIEpisode([]iviEpisode{{ID: 1, Season: 1, Episode: 1}, {ID: 2, Season: 1, Episode: 2}}, 1, 2); got != 2 {
		t.Fatalf("pickIVIEpisode = %d", got)
	}
}
