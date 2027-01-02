package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

const rhsTestMaster = "#EXTM3U\n" +
	"#EXT-X-STREAM-INF:BANDWIDTH=400000,RESOLUTION=640x360\n360/index.m3u8\n" +
	"#EXT-X-STREAM-INF:BANDWIDTH=2400000,RESOLUTION=1920x1080\n1080/index.m3u8\n" +
	"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=1280x720\n720/index.m3u8\n"

func rhsLatHTMLPage(payload map[string]any) string {
	encoded, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return "<!doctype html><html><body><script>window.playerData = " + string(encoded) + ";</script></body></html>"
}

func rhsMovieData(video string, voices map[string]string, currentVoice int) map[string]any {
	return map[string]any{
		"config": map[string]any{"video": video},
		"voices": voices,
		"playlist": map[string]any{
			"serial": map[string]any{
				"current": map[string]any{"season": 0, "episode": 0, "voiceId": currentVoice},
			},
		},
	}
}

func rhsSeriesData(video string, voices map[string]string, currentSeason, currentEpisode, currentVoice int, seasons [][]map[string]any) map[string]any {
	list := make([]any, 0, len(seasons))
	for _, eps := range seasons {
		seasonList := make([]any, 0, len(eps))
		for _, ep := range eps {
			seasonList = append(seasonList, ep)
		}
		list = append(list, seasonList)
	}
	return map[string]any{
		"config": map[string]any{"video": video},
		"voices": voices,
		"playlist": map[string]any{
			"serial": map[string]any{
				"current": map[string]any{"season": currentSeason, "episode": currentEpisode, "voiceId": currentVoice},
				"list":    list,
			},
		},
	}
}

func rhsEpisodeData(num int, voices ...map[string]any) map[string]any {
	return map[string]any{"num": num, "voices": voices}
}

func rhsVoiceRef(videoID int64, voiceID int) map[string]any {
	return map[string]any{"video_id": videoID, "voice_id": voiceID}
}

func rhsTestCardHTML(name, latURL, extra string) string {
	iframe := ""
	if latURL != "" {
		iframe = `<iframe src="` + latURL + `"></iframe>`
	}
	return `<!doctype html><html><head><title>` + name + ` — RedHeadSound</title>` +
		`<meta name="description" content="` + name + ` смотреть онлайн"></head><body><h1>` + name + `</h1>` +
		iframe + extra + `</body></html>`
}

func rhsTestSearchPage(links ...string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><body><div class="sres-wrap">`)
	for _, link := range links {
		b.WriteString(`<div class="shortstory"><a href="` + link + `">item</a></div>`)
	}
	b.WriteString(`</div></body></html>`)
	return b.String()
}

// rhsFixture serves a local RedHeadSound site mock and a local ladoni player
// mock on two separate httptest servers.
type rhsFixture struct {
	siteServer *httptest.Server
	latServer  *httptest.Server

	mu       sync.Mutex
	stats    map[string]int
	headers  map[string]http.Header
	queries  []url.Values
	referers []string

	searchStatus int
	searchHTML   func(r *http.Request) string
	cardStatus   map[string]int
	cardHTML     func(cid string, r *http.Request) string
	latStatus    int
	latHTML      func(id string, q url.Values, r *http.Request) (string, int)
	masterStatus int
	masterBody   string
	masterCheck  func(r *http.Request) bool
}

func newRHSFixture(t *testing.T) *rhsFixture {
	t.Helper()
	fx := &rhsFixture{
		stats:      map[string]int{},
		headers:    map[string]http.Header{},
		cardStatus: map[string]int{},
		masterBody: rhsTestMaster,
	}
	fx.siteServer = httptest.NewServer(http.HandlerFunc(fx.handleSite))
	fx.latServer = httptest.NewServer(http.HandlerFunc(fx.handleLat))
	t.Cleanup(func() {
		fx.siteServer.Close()
		fx.latServer.Close()
	})
	return fx
}

func (fx *rhsFixture) setSearchHTML(fn func(r *http.Request) string) {
	fx.mu.Lock()
	fx.searchHTML = fn
	fx.mu.Unlock()
}

func (fx *rhsFixture) setSearchStatus(status int) {
	fx.mu.Lock()
	fx.searchStatus = status
	fx.mu.Unlock()
}

func (fx *rhsFixture) setCardHTML(fn func(cid string, r *http.Request) string) {
	fx.mu.Lock()
	fx.cardHTML = fn
	fx.mu.Unlock()
}

func (fx *rhsFixture) setCardStatus(cid string, status int) {
	fx.mu.Lock()
	fx.cardStatus[cid] = status
	fx.mu.Unlock()
}

func (fx *rhsFixture) setLatHTML(fn func(id string, q url.Values, r *http.Request) (string, int)) {
	fx.mu.Lock()
	fx.latHTML = fn
	fx.mu.Unlock()
}

func (fx *rhsFixture) setLatStatus(status int) {
	fx.mu.Lock()
	fx.latStatus = status
	fx.mu.Unlock()
}

func (fx *rhsFixture) setMasterStatus(status int) {
	fx.mu.Lock()
	fx.masterStatus = status
	fx.mu.Unlock()
}

func (fx *rhsFixture) setMasterBody(body string) {
	fx.mu.Lock()
	fx.masterBody = body
	fx.mu.Unlock()
}

func (fx *rhsFixture) setMasterCheck(check func(r *http.Request) bool) {
	fx.mu.Lock()
	fx.masterCheck = check
	fx.mu.Unlock()
}

func (fx *rhsFixture) adapter() *RHS {
	return NewRHS(RHSOptions{BaseURL: fx.siteServer.URL, ID: "rhs_adapter", HTTP: fx.siteServer.Client()})
}

func (fx *rhsFixture) record(event string, r *http.Request) {
	fx.mu.Lock()
	fx.stats[event]++
	fx.headers[event] = r.Header.Clone()
	if strings.HasPrefix(event, "search") {
		fx.referers = append(fx.referers, r.Header.Get("Referer"))
	}
	fx.mu.Unlock()
}

func (fx *rhsFixture) count(event string) int {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.stats[event]
}

func (fx *rhsFixture) header(event string) http.Header {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.headers[event].Clone()
}

func (fx *rhsFixture) queryLog() []url.Values {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	out := make([]url.Values, len(fx.queries))
	for i := range fx.queries {
		out[i] = fx.queries[i]
	}
	return out
}

func (fx *rhsFixture) handleSite(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/index.php":
		fx.record("search", r)
		fx.mu.Lock()
		status := fx.searchStatus
		htmlFn := fx.searchHTML
		fx.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		body := ""
		if htmlFn != nil {
			body = htmlFn(r)
		}
		_, _ = io.WriteString(w, body)
	case strings.HasSuffix(r.URL.Path, ".html"):
		cid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".html")
		fx.record("card:"+cid, r)
		fx.mu.Lock()
		status := fx.cardStatus[cid]
		htmlFn := fx.cardHTML
		fx.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		body := ""
		if htmlFn != nil {
			body = htmlFn(cid, r)
		}
		if body == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	default:
		http.NotFound(w, r)
	}
}

func (fx *rhsFixture) handleLat(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/lat/"):
		id := strings.TrimPrefix(r.URL.Path, "/lat/")
		fx.record("lat:"+id, r)
		fx.mu.Lock()
		query := r.URL.Query()
		fx.queries = append(fx.queries, query)
		status := fx.latStatus
		fn := fx.latHTML
		fx.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		body, customStatus := "", 0
		if fn != nil {
			body, customStatus = fn(id, query, r)
		}
		if customStatus != 0 && customStatus != http.StatusOK {
			w.WriteHeader(customStatus)
			return
		}
		if body == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	case strings.HasSuffix(r.URL.Path, ".m3u8"):
		fx.record("master", r)
		fx.mu.Lock()
		status := fx.masterStatus
		body := fx.masterBody
		check := fx.masterCheck
		fx.mu.Unlock()
		if check != nil && !check(r) {
			http.Error(w, "bad headers", http.StatusForbidden)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		_, _ = io.WriteString(w, body)
	default:
		http.NotFound(w, r)
	}
}

func TestRHSMovieResolveAndCache(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "10001-test-film-2020"
	fx.setSearchHTML(func(r *http.Request) string {
		if r.URL.Query().Get("story") != "Тестовый фильм" || r.URL.Query().Get("do") != "search" {
			t.Errorf("unexpected search query: %v", r.URL.Query())
		}
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		if gotCID != cid {
			t.Errorf("unexpected card cid %q", gotCID)
		}
		return rhsTestCardHTML("Тестовый фильм (2020)", fx.latServer.URL+"/lat/44", "")
	})
	masterURL := fx.latServer.URL + "/hls/master.m3u8?sig=abc"
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		if id != "44" {
			return "", http.StatusNotFound
		}
		if len(q) > 0 {
			t.Errorf("movie lat request must not carry season/episode/voice params: %v", q)
		}
		if r.Header.Get("Referer") != fx.siteServer.URL+"/" {
			t.Errorf("lat Referer = %q", r.Header.Get("Referer"))
		}
		if r.Header.Get("sec-fetch-dest") != "iframe" {
			t.Errorf("lat sec-fetch-dest = %q", r.Header.Get("sec-fetch-dest"))
		}
		return rhsLatHTMLPage(rhsMovieData(masterURL, map[string]string{"1": "Red Head Sound", "2": "LostFilm"}, 1)), 0
	})
	fx.setMasterCheck(func(r *http.Request) bool {
		return r.Header.Get("Origin") == fx.latServer.URL &&
			r.Header.Get("Referer") == fx.latServer.URL+"/" &&
			strings.Contains(r.Header.Get("User-Agent"), "Chrome")
	})

	adapter := fx.adapter()
	req := streams.ResolveRequest{Title: "Тестовый фильм", Year: 2020, Category: "movies"}
	options, err := adapter.SearchRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1: %+v", len(options), options)
	}
	opt := options[0]
	if opt.ProviderName != "rhs" || opt.SourceType != "hls" || opt.Quality != "1080p" {
		t.Fatalf("unexpected option: %+v", opt)
	}
	if opt.PlayURL != masterURL {
		t.Fatalf("play_url = %q, want %q", opt.PlayURL, masterURL)
	}
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "Red Head Sound" {
		t.Fatalf("voice = %v", opt.VoiceStudio)
	}
	if !strings.Contains(opt.Title, "Тестовый фильм") {
		t.Fatalf("title = %q", opt.Title)
	}
	if !strings.Contains(opt.SourceID, "rhs_adapter:"+cid+":movie") {
		t.Fatalf("source_id = %q", opt.SourceID)
	}
	if opt.Headers["Origin"] != fx.latServer.URL || opt.Headers["Referer"] != fx.latServer.URL+"/" ||
		!strings.Contains(opt.Headers["User-Agent"], "Chrome") {
		t.Fatalf("headers = %+v", opt.Headers)
	}
	if fx.count("search") != 1 || fx.count("card:"+cid) != 1 || fx.count("lat:44") != 1 || fx.count("master") != 1 {
		t.Fatalf("stats = search:%d card:%d lat:%d master:%d",
			fx.count("search"), fx.count("card:"+cid), fx.count("lat:44"), fx.count("master"))
	}
	searchHeaders := fx.header("search")
	if searchHeaders.Get("Referer") != fx.siteServer.URL+"/" || !strings.Contains(searchHeaders.Get("User-Agent"), "Chrome") {
		t.Fatalf("search headers = %v", searchHeaders)
	}

	// Second identical request is served from caches: only the master probe
	// repeats (signed playlists are probed per resolve).
	if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
		t.Fatalf("second SearchRequest: %v", err)
	}
	if fx.count("search") != 1 || fx.count("card:"+cid) != 1 || fx.count("lat:44") != 1 || fx.count("master") != 2 {
		t.Fatalf("cached stats = search:%d card:%d lat:%d master:%d",
			fx.count("search"), fx.count("card:"+cid), fx.count("lat:44"), fx.count("master"))
	}
}

func TestRHSMoviePreferredStudioReload(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "10002-test-film-2020"
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML("Тестовый фильм (2020)", fx.latServer.URL+"/lat/45", "")
	})
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		voices := map[string]string{"1": "Red Head Sound", "2": "Кубик в Кубе"}
		switch q.Get("voice") {
		case "":
			return rhsLatHTMLPage(rhsMovieData(fx.latServer.URL+"/hls/dub.m3u8", voices, 1)), 0
		case "2":
			return rhsLatHTMLPage(rhsMovieData(fx.latServer.URL+"/hls/kubik.m3u8", voices, 2)), 0
		default:
			return "", http.StatusForbidden
		}
	})
	options, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый фильм", Category: "movies", PreferredStudio: "Кубик в Кубе",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].PlayURL, "kubik.m3u8") {
		t.Fatalf("options = %+v", options)
	}
	if options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Кубик в Кубе" {
		t.Fatalf("voice = %v", options[0].VoiceStudio)
	}
	if fx.count("lat:45") != 2 {
		t.Fatalf("lat hits = %d, want 2 (base + preferred voice reload)", fx.count("lat:45"))
	}
}

func rhsSeriesFixture(t *testing.T, cardName, cid string, latID string) *rhsFixture {
	t.Helper()
	fx := newRHSFixture(t)
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML(cardName, fx.latServer.URL+"/lat/"+latID, "")
	})
	voices := map[string]string{"1": "Red Head Sound", "2": "LostFilm"}
	seasons := [][]map[string]any{
		{
			rhsEpisodeData(1, rhsVoiceRef(101, 1), rhsVoiceRef(102, 2)),
			rhsEpisodeData(2, rhsVoiceRef(201, 1), rhsVoiceRef(202, 2)),
		},
		{
			rhsEpisodeData(1, rhsVoiceRef(301, 1), rhsVoiceRef(302, 2)),
			rhsEpisodeData(2, rhsVoiceRef(401, 1), rhsVoiceRef(402, 2)),
			rhsEpisodeData(3, rhsVoiceRef(501, 2)),
		},
	}
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		if id != latID {
			return "", http.StatusNotFound
		}
		if q.Get("episode") == "" {
			return rhsLatHTMLPage(rhsSeriesData(
				fx.latServer.URL+"/hls/base.m3u8", voices, 1, 1, 1, seasons,
			)), 0
		}
		s := q.Get("season")
		e := q.Get("episode")
		v := q.Get("voice")
		return rhsLatHTMLPage(rhsSeriesData(
			fx.latServer.URL+"/hls/s"+s+"e"+e+"v"+v+".m3u8", voices,
			atoiSafe(s), atoiSafe(e), atoiSafe(v), seasons,
		)), 0
	})
	return fx
}

func TestRHSSeriesEpisodeSelection(t *testing.T) {
	fx := rhsSeriesFixture(t, "Тестовый сериал (2024)", "20001-test-serial-2024", "55")
	adapter := fx.adapter()

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Year: 2024, Category: "series", Season: 2, Episode: 2,
		PreferredStudio: "LostFilm",
	})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1: %+v", len(options), options)
	}
	opt := options[0]
	if !strings.Contains(opt.PlayURL, "s2e2v2.m3u8") {
		t.Fatalf("play_url = %q", opt.PlayURL)
	}
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "LostFilm" {
		t.Fatalf("voice = %v", opt.VoiceStudio)
	}
	if !strings.Contains(opt.Title, "сезон 2, серия 2") {
		t.Fatalf("title = %q", opt.Title)
	}
	if !strings.Contains(opt.SourceID, ":s2:e2:v2") {
		t.Fatalf("source_id = %q", opt.SourceID)
	}
	queries := fx.queryLog()
	if len(queries) != 2 {
		t.Fatalf("lat queries = %d, want 2", len(queries))
	}
	if queries[1].Get("season") != "2" || queries[1].Get("episode") != "2" || queries[1].Get("voice") != "2" {
		t.Fatalf("episode query = %v", queries[1])
	}

	// Without preferred studio the RHS voice (id 1) is selected.
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("series default voice: %v", err)
	}
	if len(options) != 1 || options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Red Head Sound" {
		t.Fatalf("default voice options = %+v", options)
	}
	if !strings.Contains(options[0].PlayURL, "s1e1v1.m3u8") {
		t.Fatalf("default voice play_url = %q", options[0].PlayURL)
	}

	// Missing episode/season -> ErrNoMatch.
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Category: "series", Season: 2, Episode: 9,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("missing episode error = %v, want ErrNoMatch", err)
	}
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Category: "series", Season: 7, Episode: 1,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("missing season error = %v, want ErrNoMatch", err)
	}
}

func TestRHSSingleSeasonCardTitleMappingAndMismatch(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "30003-serial-5-sezon-2025"
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML("Сериал 5 сезон", fx.latServer.URL+"/lat/66", "")
	})
	voices := map[string]string{"1": "Red Head Sound"}
	oneSeason := [][]map[string]any{{
		rhsEpisodeData(1, rhsVoiceRef(11, 1)),
		rhsEpisodeData(2, rhsVoiceRef(22, 1)),
	}}
	var mismatch atomic.Bool
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		if q.Get("episode") == "" {
			return rhsLatHTMLPage(rhsSeriesData(fx.latServer.URL+"/hls/base.m3u8", voices, 1, 1, 1, oneSeason)), 0
		}
		currentSeason := 1
		if mismatch.Load() {
			currentSeason = 9
		}
		return rhsLatHTMLPage(rhsSeriesData(
			fx.latServer.URL+"/hls/s1e2.m3u8", voices,
			currentSeason, atoiSafe(q.Get("episode")), atoiSafe(q.Get("voice")), oneSeason,
		)), 0
	})
	adapter := fx.adapter()
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Сериал", Category: "series", Season: 5, Episode: 2,
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || !strings.Contains(options[0].Title, "сезон 5, серия 2") {
		t.Fatalf("options = %+v", options)
	}
	queries := fx.queryLog()
	if len(queries) != 2 || queries[1].Get("season") != "1" || queries[1].Get("episode") != "2" {
		t.Fatalf("query log = %v, want lat season=1 episode=2", queries)
	}

	mismatch.Store(true)
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Сериал", Category: "series", Season: 5, Episode: 1,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("mismatch error = %v, want ErrNoMatch", err)
	}
}

func TestRHSParseLatPageTable(t *testing.T) {
	movieJSON := `{"config":{"video":"https://lat.example/v.m3u8"},"voices":{"1":"Red Head Sound","7":"LostFilm","bad":"ignored"},"playlist":{"serial":{"current":{"season":0,"episode":0,"voiceId":1}}}}`
	page := func(raw string) string {
		return `<!doctype html><html><body><script>window.playerData = ` + raw + `;</script></body></html>`
	}
	data, err := rhsParseLatPage(page(movieJSON))
	if err != nil {
		t.Fatalf("movie playerData: %v", err)
	}
	if data.Video != "https://lat.example/v.m3u8" || data.Voice != 1 || len(data.Voices) != 2 ||
		data.Voices[1] != "Red Head Sound" || data.Voices[7] != "LostFilm" || len(data.Seasons) != 0 {
		t.Fatalf("movie parsed = %+v", data)
	}

	seriesJSON := `{
		"config": {"video": "https://lat.example/s.m3u8"},
		"voices": {"1": "Red Head Sound", "2": "LostFilm"},
		"playlist": {"serial": {
			"current": {"season": "2", "episode": "3", "voiceId": "2"},
			"list": [
				[{"num": 1, "voices": [{"video_id": "101", "voice_id": 1}, {"video_id": 102, "voice_id": "2"}]}],
				[
					{"num": "2", "voices": [{"video_id": 201, "voice_id": 2}]},
					{"num": 0, "voices": [{"video_id": 999, "voice_id": 1}]}
				]
			]
		}}
	}`
	data, err = rhsParseLatPage(page(seriesJSON))
	if err != nil {
		t.Fatalf("series playerData: %v", err)
	}
	if data.Season != 2 || data.Episode != 3 || data.Voice != 2 {
		t.Fatalf("series current = s%d e%d v%d", data.Season, data.Episode, data.Voice)
	}
	if len(data.Seasons) != 2 || len(data.Seasons[0]) != 1 || len(data.Seasons[1]) != 1 {
		t.Fatalf("series seasons = %+v", data.Seasons)
	}
	if data.Seasons[0][0].Num != 1 || len(data.Seasons[0][0].Voices) != 2 ||
		data.Seasons[0][0].Voices[0].VideoID != 101 || data.Seasons[0][0].Voices[1].VoiceID != 2 {
		t.Fatalf("season 1 = %+v", data.Seasons[0])
	}
	if data.Seasons[1][0].Num != 2 || len(data.Seasons[1][0].Voices) != 1 || data.Seasons[1][0].Voices[0].VideoID != 201 {
		t.Fatalf("season 2 = %+v", data.Seasons[1])
	}

	// 545-byte stub page (no playerData) is rejected with the stub sentinel.
	stub := `<html><head><title>RedHeadSound</title></head><body>` + strings.Repeat("x", 450) + `</body></html>`
	if _, err := rhsParseLatPage(stub); !errors.Is(err, errRHSStub) {
		t.Fatalf("545-byte stub error = %v, want errRHSStub", err)
	}
	// Geo-blocked player stub (HTTP 200, player_unavailable reason geo).
	geoStub := `<html><head><title>404 Not Found</title></head><body><center><h1>404 Not Found</h1></center><script>(function () { var REASON = "geo"; if (window.parent === window) { return; } window.parent.postMessage( { event: "player_unavailable", data: { reason: REASON } } ); })();</script></body></html>`
	if _, err := rhsParseLatPage(geoStub); !errors.Is(err, errRHSStub) {
		t.Fatalf("geo stub error = %v, want errRHSStub", err)
	}
	// Invalid JSON inside window.playerData.
	if _, err := rhsParseLatPage(page("{broken")); err == nil || errors.Is(err, errRHSStub) || !strings.Contains(err.Error(), "playerData") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	// Valid JSON without streams -> ErrNoMatch.
	if _, err := rhsParseLatPage(page("{}")); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty playerData error = %v, want ErrNoMatch", err)
	}
	// Large HTML without the marker is an error (not a stub).
	noMarker := "<html><body>" + strings.Repeat("y", 2000) + "</body></html>"
	if _, err := rhsParseLatPage(noMarker); err == nil || errors.Is(err, errRHSStub) || !strings.Contains(err.Error(), "playerData") {
		t.Fatalf("no marker error = %v", err)
	}
	if _, err := rhsParseLatPage(""); !errors.Is(err, errRHSStub) {
		t.Fatalf("empty page error = %v, want errRHSStub", err)
	}
}

func TestRHSMasterParsing(t *testing.T) {
	master := "#EXTM3U\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=1280x720\n720/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=2,RESOLUTION=1920x1080\n/abs/1080/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=3,RESOLUTION=3840x2160\nhttps://cdn.example/4k/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=4\n540/index.m3u8\n"
	masterURL := "https://lat.example/hls/master.m3u8?sig=1"
	variants := rhsParseMasterVariants(master, masterURL)
	if len(variants) != 4 {
		t.Fatalf("variants = %d, want 4: %+v", len(variants), variants)
	}
	wantHeights := []int{2160, 1080, 720, 540}
	wantURLs := []string{
		"https://cdn.example/4k/index.m3u8",
		"https://lat.example/abs/1080/index.m3u8",
		"https://lat.example/hls/720/index.m3u8",
		"https://lat.example/hls/540/index.m3u8",
	}
	for i := range wantHeights {
		if variants[i].Height != wantHeights[i] || variants[i].URL != wantURLs[i] {
			t.Fatalf("variant[%d] = %d %q, want %d %q", i, variants[i].Height, variants[i].URL, wantHeights[i], wantURLs[i])
		}
	}
	qualityCases := []struct {
		master string
		want   string
	}{
		{"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1920x1080\n1080.m3u8\n", "1080p"},
		{"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1440x1080\n1080.m3u8\n", "1080p"},
		{"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=3840x2160\n4k.m3u8\n", "4K"},
		{"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1280x720\n720.m3u8\n", "720p"},
		{"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=854x480\n480.m3u8\n", "SD"},
		{"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n/1080/index.m3u8\n", "1080p"},
		{"#EXTM3U\n#EXTINF:10,\nseg.ts\n", "Auto"},
	}
	for _, tc := range qualityCases {
		if got := rhsMasterQuality(tc.master, "https://lat.example/hls/master.m3u8"); got != tc.want {
			t.Errorf("rhsMasterQuality = %q, want %q for %q", got, tc.want, tc.master)
		}
	}
}

func TestRHSStubAndEmptyFlowRejection(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "40004-film-2020"
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/77", "")
	})
	adapter := fx.adapter()
	req := streams.ResolveRequest{Title: "Фильм", Year: 2020, Category: "movies"}

	stub := `<html><head><title>404 Not Found</title></head><body>` + strings.Repeat("z", 480) + `</body></html>`
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return stub, 0
	})
	_, err := adapter.SearchRequest(context.Background(), req)
	if !errors.Is(err, errRHSStub) || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("stub flow error = %v, want errRHSStub", err)
	}
	if !strings.Contains(err.Error(), "заглушк") {
		t.Fatalf("stub flow message = %v", err)
	}

	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return rhsLatHTMLPage(map[string]any{}), 0
	})
	_, err = adapter.SearchRequest(context.Background(), req)
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty playerData flow error = %v, want ErrNoMatch", err)
	}

	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return "<html><script>window.playerData = {broken;</script></html>", 0
	})
	_, err = adapter.SearchRequest(context.Background(), req)
	if err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("invalid JSON flow error = %v, want parse error", err)
	}
}

func TestRHSSSRFRejectsPrivatePlayerAndStream(t *testing.T) {
	var mu sync.Mutex
	var cardHTML, videoURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		card := cardHTML
		video := videoURL
		mu.Unlock()
		switch {
		case r.URL.Path == "/index.php":
			_, _ = io.WriteString(w, rhsTestSearchPage("https://redheadsound.example/50005-film-2020.html"))
		case r.URL.Path == "/50005-film-2020.html":
			_, _ = io.WriteString(w, card)
		case r.URL.Path == "/lat/44":
			_, _ = io.WriteString(w, rhsLatHTMLPage(rhsMovieData(video, map[string]string{"1": "Red Head Sound"}, 1)))
		case r.URL.Path == "/hls/master.m3u8":
			_, _ = io.WriteString(w, rhsTestMaster)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// Case A: card iframe points at a local/private player host.
	mu.Lock()
	cardHTML = rhsTestCardHTML("Фильм (2020)", "http://127.0.0.1:9/lat/77", "")
	videoURL = "https://ladoni.example/hls/master.m3u8"
	mu.Unlock()
	client, rt := newRewriteClient(t, server)
	adapter := NewRHS(RHSOptions{BaseURL: "https://redheadsound.example", HTTP: client})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Year: 2020, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("private player error = %v, want ErrNoMatch", err)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("private player host contacted: %q", host)
		}
	}

	// Case B: player page (public host) returns a local/private video URL.
	mu.Lock()
	cardHTML = rhsTestCardHTML("Фильм (2020)", "https://ladoni.example/lat/44", "")
	videoURL = "http://127.0.0.1:9/secret.m3u8"
	mu.Unlock()
	client2, rt2 := newRewriteClient(t, server)
	adapter2 := NewRHS(RHSOptions{BaseURL: "https://redheadsound.example", HTTP: client2})
	_, err = adapter2.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Year: 2020, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("private stream error = %v, want ErrNoMatch", err)
	}
	for _, host := range rt2.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("private stream host contacted: %q", host)
		}
	}
}

func TestRHSMirrorFailoverAndAliveRootCache(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "60006-film-2020"
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/88", "")
	})
	masterURL := fx.latServer.URL + "/hls/master.m3u8"
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return rhsLatHTMLPage(rhsMovieData(masterURL, map[string]string{"1": "Red Head Sound"}, 1)), 0
	})

	var badHits atomic.Int32
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()

	adapter := NewRHS(RHSOptions{
		BaseURL: bad.URL,
		Mirrors: []string{fx.siteServer.URL},
		ID:      "rhs_adapter",
		HTTP:    fx.siteServer.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Фильм", Year: 2020, Category: "movies",
	})
	if err != nil || len(options) != 1 {
		t.Fatalf("mirror failover resolve: options=%d err=%v", len(options), err)
	}
	if badHits.Load() != 1 {
		t.Fatalf("bad mirror hits = %d, want 1", badHits.Load())
	}
	if fx.count("search") != 1 {
		t.Fatalf("good mirror search hits = %d, want 1", fx.count("search"))
	}

	// Alive root is cached for 30 minutes: a different query goes straight to
	// the working mirror without touching the failing one again.
	if _, err := adapter.rawCards(context.Background(), "другой запрос"); err != nil {
		t.Fatalf("rawCards second query: %v", err)
	}
	if badHits.Load() != 1 {
		t.Fatalf("bad mirror hits after alive cache = %d, want 1", badHits.Load())
	}
	if fx.count("search") != 2 {
		t.Fatalf("good mirror search hits = %d, want 2", fx.count("search"))
	}
}

func TestRHSAppliesToAndTargets(t *testing.T) {
	adapter := NewRHS(RHSOptions{BaseURL: "https://redheadsound3.top"})
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want bool
	}{
		{"movies", streams.ResolveRequest{Category: "movies"}, true},
		{"series", streams.ResolveRequest{Category: "series"}, true},
		{"doramas", streams.ResolveRequest{Category: "doramas"}, true},
		{"clips", streams.ResolveRequest{Category: "clips"}, false},
		{"kids", streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{"media id", streams.ResolveRequest{Category: "clips", MediaID: "rhs:123-film"}, true},
		{"source url", streams.ResolveRequest{Category: "clips", SourceURL: "https://redheadsound3.top/123-film.html"}, true},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("%s: AppliesTo = %v, want %v", tc.name, got, tc.want)
		}
	}
	adapter.SetCategories([]string{"concerts"})
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "concerts"}) ||
		adapter.AppliesTo(streams.ResolveRequest{Category: "movies"}) {
		t.Fatal("SetCategories was not applied")
	}
	if adapter.AppliesTo(streams.ResolveRequest{Category: "concerts", ProfileType: "kids"}) {
		t.Fatal("kids must always be rejected")
	}
}

func TestRHSParseTargetTable(t *testing.T) {
	adapter := NewRHS(RHSOptions{BaseURL: "https://redheadsound3.top"})
	adapter.rememberLatHost(44, "https://ladoni.pro")

	cid, lat, ok := adapter.parseTarget(streams.ResolveRequest{MediaID: "rhs:12345-film-2020"})
	if !ok || cid != "12345-film-2020" || lat != nil {
		t.Fatalf("media id cid target = %q %v %v", cid, lat, ok)
	}
	_, lat, ok = adapter.parseTarget(streams.ResolveRequest{MediaID: "rhs:44"})
	if !ok || lat == nil || lat.ID != 44 || lat.Host != "https://ladoni.pro" {
		t.Fatalf("media id lat target = %v %v", lat, ok)
	}
	_, lat, ok = adapter.parseTarget(streams.ResolveRequest{
		MediaID: "rhs:lat:45", SourceURL: "https://ladoni.pro/lat/45?adult_mode=1",
	})
	if !ok || lat == nil || lat.ID != 45 || !lat.Adult {
		t.Fatalf("media id lat with source = %v %v", lat, ok)
	}
	cid, lat, ok = adapter.parseTarget(streams.ResolveRequest{SourceURL: "https://redheadsound3.top/47727-pacany-5-sezon-2026.html"})
	if !ok || cid != "47727-pacany-5-sezon-2026" || lat != nil {
		t.Fatalf("source cid target = %q %v %v", cid, lat, ok)
	}
	_, lat, ok = adapter.parseTarget(streams.ResolveRequest{SourceURL: "https://ladoni.pro/lat/55"})
	if !ok || lat == nil || lat.ID != 55 || lat.Host != "https://ladoni.pro" {
		t.Fatalf("source lat target = %v %v", lat, ok)
	}
	if _, _, ok := adapter.parseTarget(streams.ResolveRequest{MediaID: "kp:123"}); ok {
		t.Fatal("unrelated media id must not be a target")
	}
	if _, _, ok := adapter.parseTarget(streams.ResolveRequest{SourceURL: "https://example.com/page"}); ok {
		t.Fatal("unrelated source url must not be a target")
	}
}

func TestRHSMediaIDCardFlowAndSourceLatFlow(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "70007-direct-film-2020"
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		if gotCID != cid {
			return ""
		}
		return rhsTestCardHTML("Прямой фильм (2020)", fx.latServer.URL+"/lat/99", "")
	})
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return rhsLatHTMLPage(rhsMovieData(fx.latServer.URL+"/hls/direct.m3u8", map[string]string{"1": "Red Head Sound"}, 1)), 0
	})
	adapter := fx.adapter()
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "rhs:" + cid, Category: "movies",
	})
	if err != nil || len(options) != 1 || !strings.Contains(options[0].PlayURL, "direct.m3u8") {
		t.Fatalf("MediaID card flow: options=%+v err=%v", options, err)
	}
	if fx.count("search") != 0 || fx.count("card:"+cid) != 1 {
		t.Fatalf("MediaID stats = search:%d card:%d, want 0/1", fx.count("search"), fx.count("card:"+cid))
	}

	// Lat direct source URL skips site search/card entirely.
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		SourceURL: fx.latServer.URL + "/lat/99", Title: "Прямой фильм", Category: "movies",
	})
	if err != nil || len(options) != 1 || !strings.Contains(options[0].PlayURL, "direct.m3u8") {
		t.Fatalf("lat source flow: options=%+v err=%v", options, err)
	}
	if fx.count("search") != 0 || fx.count("card:"+cid) != 1 {
		t.Fatalf("lat source must not search/card: search=%d card=%d", fx.count("search"), fx.count("card:"+cid))
	}
}

func TestRHSSearchEmptyAndUpstreamErrors(t *testing.T) {
	t.Run("search empty HTML is ErrNoMatch", func(t *testing.T) {
		fx := newRHSFixture(t)
		fx.setSearchHTML(func(r *http.Request) string { return `<html><body>ничего</body></html>` })
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("title mismatch is ErrNoMatch", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80008-other-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Совсем другой фильм (2020)", fx.latServer.URL+"/lat/12", "")
		})
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Year: 2020, Category: "movies"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("year mismatch is ErrNoMatch", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80009-film-2010"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Фильм (2010)", fx.latServer.URL+"/lat/12", "")
		})
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Year: 2020, Category: "movies"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("search 503 is an upstream error", func(t *testing.T) {
		fx := newRHSFixture(t)
		fx.setSearchStatus(http.StatusServiceUnavailable)
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HTTP 503") {
			t.Fatalf("error = %v, want HTTP 503 upstream error", err)
		}
	})
	t.Run("card 500 is an upstream error", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80010-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardStatus(cid, http.StatusInternalServerError)
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("error = %v, want card HTTP 500 error", err)
		}
	})
	t.Run("card without lat player is ErrNoMatch", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80011-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Фильм (2020)", "", "")
		})
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("lat HTTP 500 is an upstream error", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80012-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/13", "")
		})
		fx.setLatStatus(http.StatusInternalServerError)
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("error = %v, want lat HTTP 500 error", err)
		}
	})
	t.Run("master 500 and non-HLS body are errors", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80013-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/14", "")
		})
		fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
			return rhsLatHTMLPage(rhsMovieData(fx.latServer.URL+"/hls/master.m3u8", map[string]string{"1": "Red Head Sound"}, 1)), 0
		})
		fx.setMasterStatus(http.StatusInternalServerError)
		_, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("master 500 error = %v", err)
		}
		fx.setMasterStatus(0)
		fx.setMasterBody("<html>not a playlist</html>")
		_, err = fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HLS") {
			t.Fatalf("non-HLS error = %v", err)
		}
	})
	t.Run("context timeout", func(t *testing.T) {
		fx := newRHSFixture(t)
		const cid = "80014-film-2020"
		fx.setSearchHTML(func(r *http.Request) string {
			return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
		})
		fx.setCardHTML(func(gotCID string, r *http.Request) string {
			return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/15", "")
		})
		block := make(chan struct{})
		fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
			select {
			case <-r.Context().Done():
			case <-block:
			}
			return "", http.StatusOK
		})
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err := fx.adapter().SearchRequest(ctx, streams.ResolveRequest{Title: "Фильм", Category: "movies"})
		if !errors.Is(err, context.DeadlineExceeded) {
			close(block)
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		close(block)
		if time.Since(started) > 2*time.Second {
			t.Fatalf("timeout took too long: %v", time.Since(started))
		}
	})
}

func TestRHSConcurrentResolves(t *testing.T) {
	fx := newRHSFixture(t)
	const cid = "90001-film-2020"
	fx.setSearchHTML(func(r *http.Request) string {
		return rhsTestSearchPage(fx.siteServer.URL + "/" + cid + ".html")
	})
	fx.setCardHTML(func(gotCID string, r *http.Request) string {
		return rhsTestCardHTML("Фильм (2020)", fx.latServer.URL+"/lat/21", "")
	})
	fx.setLatHTML(func(id string, q url.Values, r *http.Request) (string, int) {
		return rhsLatHTMLPage(rhsMovieData(fx.latServer.URL+"/hls/master.m3u8", map[string]string{"1": "Red Head Sound"}, 1)), 0
	})
	adapter := fx.adapter()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				Title: "Фильм", Year: 2020, Category: "movies",
			})
			if err != nil {
				errs <- err
				return
			}
			if len(options) != 1 {
				errs <- errors.New("unexpected option count")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SearchRequest: %v", err)
	}
}

func TestRHSNoBaseAndEmptyQuery(t *testing.T) {
	if _, err := NewRHS(RHSOptions{}).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("missing base_url must fail")
	}
	fx := newRHSFixture(t)
	if _, err := fx.adapter().SearchRequest(context.Background(), streams.ResolveRequest{}); err == nil {
		t.Fatal("empty request must fail")
	}
}

func TestRHSHelperTables(t *testing.T) {
	// rhsNorm strips punctuation/space and folds ё.
	if got := rhsNorm("Пацаны: 5 сезон"); got != "пацаны5сезон" {
		t.Errorf("rhsNorm = %q", got)
	}
	if got := rhsNorm("Ёлки"); got != "елки" {
		t.Errorf("rhsNorm ё = %q", got)
	}
	if got := rhsNorm("   "); got != "" {
		t.Errorf("rhsNorm blank = %q", got)
	}

	titleCases := []struct {
		name, wanted string
		want         bool
	}{
		{"пацаны5сезон", "пацаны", true},
		{"пацаны", "пацаны", true},
		{"пацанысезон", "пацаны", true},
		{"пацанысериал", "пацаны", true},
		{"пацаныфильм", "пацаны", true},
		{"пацаны2020", "пацаны", true},
		{"пацанымексика", "пацаны", false},
		{"другое", "пацаны", false},
		{"пацаны", "", false},
		{"", "пацаны", false},
	}
	for _, tc := range titleCases {
		if got := rhsTitleMatch(tc.name, tc.wanted); got != tc.want {
			t.Errorf("rhsTitleMatch(%q,%q) = %v, want %v", tc.name, tc.wanted, got, tc.want)
		}
	}

	episodeCases := []struct {
		text string
		want int
	}{
		{"8 серия", 8},
		{"1-10 серия", 10},
		{"серии 1–10", 10},
		{"серия 3", 3},
		{"12 серий", 12},
		{"1000 серия", 0},
		{"нет серий", 0},
		{"Сериал 5 сезон", 0},
	}
	for _, tc := range episodeCases {
		if got := rhsLastEpisode(tc.text); got != tc.want {
			t.Errorf("rhsLastEpisode(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}

	card := parseRHSCardHTML("12345-test-2020", "https://redheadsound.example/12345-test-2020.html",
		`<html><head><title>Игнор</title></head><body><h1><span>Тестовый сериал</span> 2 сезон</h1>`+
			`<a href="/12345-test-2-sezon-3-seriya.html">3</a>`+
			`<iframe data-src="//ladoni.pro/lat/77?season=1&adult_mode=1"></iframe></body></html>`)
	if card.CID != "12345-test-2020" || card.Name != "Тестовый сериал 2 сезон" || card.Season != 2 || card.Episodes != 3 {
		t.Fatalf("parsed card = %+v", card)
	}
	if card.Lat == nil || card.Lat.ID != 77 || card.Lat.Host != "https://ladoni.pro" || !card.Lat.Adult {
		t.Fatalf("parsed card lat = %+v", card.Lat)
	}

	card2 := parseRHSCardHTML("22222-alt", "https://redheadsound.example/22222-alt.html",
		`<html><head><title>Другой сериал: сезон 3 (2024)</title>`+
			`<meta name="description" content="вышло 7 серий"></head><body></body></html>`)
	if card2.Season != 3 || card2.Episodes != 7 || card2.Lat != nil {
		t.Fatalf("parsed card2 = %+v", card2)
	}

	// Voice selection.
	ep := rhsLatEpisode{Num: 1, Voices: []rhsLatVoice{{VideoID: 1, VoiceID: 1}, {VideoID: 2, VoiceID: 2}}}
	voices := map[int]string{1: "Red Head Sound", 2: "LostFilm"}
	if got := rhsPickVoice(ep, voices, "LostFilm"); got != 2 {
		t.Errorf("preferred voice = %d, want 2", got)
	}
	if got := rhsPickVoice(ep, voices, ""); got != 1 {
		t.Errorf("RHS default voice = %d, want 1", got)
	}
	if got := rhsPickVoice(ep, voices, "Неизвестная"); got != 1 {
		t.Errorf("unknown preferred voice = %d, want 1", got)
	}
	otherOnly := rhsLatEpisode{Num: 2, Voices: []rhsLatVoice{{VideoID: 3, VoiceID: 3}}}
	if got := rhsPickVoice(otherOnly, map[int]string{3: "Кубик в Кубе"}, ""); got != 3 {
		t.Errorf("fallback first voice = %d, want 3", got)
	}
	if got := rhsPickVoice(rhsLatEpisode{Num: 3}, voices, ""); got != 0 {
		t.Errorf("empty voices = %d, want 0", got)
	}
	if !rhsIsRHSVoice("Red Head Sound") || !rhsIsRHSVoice("RedHead") || rhsIsRHSVoice("LostFilm") {
		t.Error("rhsIsRHSVoice detection mismatch")
	}
}

// Compile-time interface assertions.
var (
	_ streams.RequestBalancer    = (*RHS)(nil)
	_ streams.ApplicableBalancer = (*RHS)(nil)
)
