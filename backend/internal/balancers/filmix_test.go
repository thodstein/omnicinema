package balancers

import (
	"context"
	"encoding/base64"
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

// filmixEncodeTest wraps payload in a #2 envelope that filmixDecode unwraps
// (mirrors n0madic/go-filmix site.EncodeForTesting).
func filmixEncodeTest(payload string) string {
	return "#2" + strings.Join(filmixGarbageChunks, "") + base64.StdEncoding.EncodeToString([]byte(payload))
}

func filmixMovieSearchJSON() string {
	return `[
		{"id": 999, "title": "Интерстеллар: блуждающие земляне", "original_title": "Interstellar", "year": 2019, "section": 0},
		{"id": 81482, "title": "Интерстеллар", "original_title": "Interstellar", "year": 2014, "section": 0}
	]`
}

func filmixSeriesSearchJSON() string {
	return `[
		{"id": 11111, "title": "Тестовый сериал", "original_title": "Test Series", "year": 2020, "section": 7}
	]`
}

const filmixTestMovieManifest = `[{"title":"Интерстеллар","id":"film","file":"[4K UHD]https://cdn.example/inter_2160.mp4,[1080p]https://cdn.example/inter_1080.mp4,[720p]https://cdn.example/inter_720.mp4,[480p]https://cdn.example/inter_480.mp4"}]`

const filmixTestSeriesManifest = `[
	{"title":" Сезон 1","id":"s1","folder":[
		{"title":"Серия 1","id":"s1e1","file":"[1080p]https://cdn.example/s1e1.mp4"},
		{"title":"Серия 2","id":"s1e2","file":"[1080p]https://cdn.example/s1e2.mp4"}
	]},
	{"title":" Сезон 2","id":"s2","folder":[
		{"title":"Серия 1","id":"s2e1","file":"[1080p]https://cdn.example/s2e1.mp4"},
		{"title":"Серия 2","id":"s2e2","file":"[720p]https://cdn.example/s2e2.mp4"}
	]}
]`

const filmixTestMobileMoviePost = `{
	"id": 81482, "title": "Интерстеллар", "original_title": "Interstellar", "year": 2014, "section": 0,
	"player_links": {
		"movie": [{"translation": "Дубляж", "link": "https://cdn.example/movie_[2160,1440,1080,720,480,].mp4"}],
		"playlist": [], "trailer": []
	}
}`

const filmixTestMobileSeriesPost = `{
	"id": 11111, "title": "Тестовый сериал", "original_title": "Test Series", "year": 2020, "section": 7,
	"player_links": {
		"playlist": {
			"2": {
				"Дубляж": [
					{"link": "https://cdn.example/ts_s2e1_[1080,720].mp4"},
					{"link": "https://cdn.example/ts_s2e2_[1080,720,480].mp4"}
				]
			}
		}
	}
}`

func filmixPlayerDataJSON(locked bool, video map[string]string) string {
	payload := map[string]any{
		"type": "success",
		"message": map[string]any{
			"translations": map[string]any{
				"lv":      locked,
				"video":   video,
				"trailer": map[string]any{},
			},
		},
	}
	encoded, _ := json.Marshal(payload)
	return string(encoded)
}

// filmixSiteServer wires a full local Filmix mock: mobile API, priming, login,
// warm-up, player-data and #2-encoded manifests. manifestBody may be changed
// via setManifest.
type filmixSiteServer struct {
	server *httptest.Server
	base   string

	mu            sync.Mutex
	searchHits    int
	authHits      int
	primingHits   int
	warmHits      int
	playerHits    int
	manifestHits  int
	postHits      int
	searchQuery   string
	authForm      url.Values
	authHeader    http.Header
	playerForm    url.Values
	playerReferer string
	lastPostID    string
	manifestBody  string
	manifests     map[string]string
	searchJSON    string
	postJSON      string
	translations  map[string]string
	locked        bool
	searchStatus  int
	authStatus    int
	authBody      string
	playerStatus  int
	postStatus    int
	manifestFail  map[string]int

	requireCookie bool
	authDelay     time.Duration
	playerHook    func(call int, w http.ResponseWriter) bool
}

func newFilmixSiteServer(t *testing.T) *filmixSiteServer {
	t.Helper()
	fx := &filmixSiteServer{
		searchJSON:    filmixMovieSearchJSON(),
		postJSON:      filmixTestMobileMoviePost,
		manifests:     map[string]string{},
		manifestFail:  map[string]int{},
		searchStatus:  http.StatusOK,
		authStatus:    http.StatusOK,
		authBody:      "AUTHORIZED",
		playerStatus:  http.StatusOK,
		postStatus:    http.StatusOK,
		requireCookie: true,
	}
	fx.server = httptest.NewServer(http.HandlerFunc(fx.handle))
	fx.base = fx.server.URL
	t.Cleanup(fx.server.Close)
	return fx
}

func (fx *filmixSiteServer) setTranslations(translations map[string]string) {
	fx.mu.Lock()
	fx.translations = translations
	fx.mu.Unlock()
}

func (fx *filmixSiteServer) handle(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == "/api/v2/search":
		fx.mu.Lock()
		fx.searchHits++
		fx.searchQuery = r.URL.Query().Get("story")
		status := fx.searchStatus
		body := fx.searchJSON
		fx.mu.Unlock()
		if q := r.URL.Query(); q.Get("user_dev_id") == "" || q.Get("user_dev_name") == "" ||
			q.Get("user_dev_vendor") == "" || q.Get("user_dev_os") == "" || q.Get("user_dev_apk") == "" {
			http.Error(w, "missing device params", http.StatusBadRequest)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	case strings.HasPrefix(path, "/api/v2/post/"):
		fx.mu.Lock()
		fx.postHits++
		fx.lastPostID = strings.TrimPrefix(path, "/api/v2/post/")
		status := fx.postStatus
		body := fx.postJSON
		fx.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	case path == "/":
		fx.mu.Lock()
		fx.primingHits++
		fx.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "fx_sess", Value: "ok", Path: "/"})
		_, _ = io.WriteString(w, "<html></html>")
	case path == "/engine/ajax/user_auth.php":
		fx.mu.Lock()
		delay := fx.authDelay
		fx.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		_ = r.ParseForm()
		fx.mu.Lock()
		fx.authHits++
		fx.authForm = r.PostForm
		fx.authHeader = r.Header.Clone()
		status := fx.authStatus
		body := fx.authBody
		fx.mu.Unlock()
		if status == http.StatusOK && body == "AUTHORIZED" {
			http.SetCookie(w, &http.Cookie{Name: "fx_auth", Value: "1", Path: "/"})
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	case strings.HasPrefix(path, "/play/"):
		fx.mu.Lock()
		fx.warmHits++
		fx.mu.Unlock()
		if fx.requireCookie && !hasFilmixCookie(r, "fx_auth") {
			http.Error(w, "no auth cookie", http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "<html>page</html>")
	case path == "/api/movies/player-data":
		if fx.requireCookie && !hasFilmixCookie(r, "fx_auth") {
			http.Error(w, "no auth cookie", http.StatusForbidden)
			return
		}
		_ = r.ParseForm()
		fx.mu.Lock()
		fx.playerHits++
		call := fx.playerHits
		fx.playerForm = r.PostForm
		fx.playerReferer = r.Header.Get("Referer")
		hook := fx.playerHook
		fx.mu.Unlock()
		if hook != nil && hook(call, w) {
			return
		}
		fx.mu.Lock()
		status := fx.playerStatus
		locked := fx.locked
		translations := make(map[string]string, len(fx.translations))
		for k, v := range fx.translations {
			translations[k] = v
		}
		fx.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, filmixPlayerDataJSON(locked, translations))
	case strings.HasPrefix(path, "/pl/"):
		fx.mu.Lock()
		fx.manifestHits++
		status := fx.manifestFail[path]
		body := fx.manifests[path]
		if body == "" {
			body = fx.manifestBody
		}
		fx.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = io.WriteString(w, body)
	default:
		http.NotFound(w, r)
	}
}

func hasFilmixCookie(r *http.Request, name string) bool {
	cookie, err := r.Cookie(name)
	return err == nil && cookie.Value != ""
}

func (fx *filmixSiteServer) localAdapter(t *testing.T) *Filmix {
	t.Helper()
	return NewFilmix(FilmixOptions{
		BaseURL:  fx.base + "/api/v2",
		Mirrors:  []string{fx.base},
		Login:    "filmix-user",
		Password: "filmix-pass",
		ID:       "filmix_adapter",
		HTTP:     fx.server.Client(),
	})
}

func TestFilmixMovieResolveFullFlow(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	encoded := filmixEncodeTest(fx.base + "/pl/interstellar.txt")
	fx.setTranslations(map[string]string{"Дубляж": encoded})

	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Интерстеллар", OriginalTitle: "Interstellar", Year: 2014, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 4 {
		t.Fatalf("options = %d, want 4: %+v", len(options), options)
	}
	want := []struct {
		quality string
		url     string
	}{
		{"4K", "https://cdn.example/inter_2160.mp4"},
		{"1080p", "https://cdn.example/inter_1080.mp4"},
		{"720p", "https://cdn.example/inter_720.mp4"},
		{"SD", "https://cdn.example/inter_480.mp4"},
	}
	for i, w := range want {
		opt := options[i]
		if opt.Quality != w.quality || opt.PlayURL != w.url {
			t.Fatalf("option[%d] = %s/%s, want %s/%s", i, opt.Quality, opt.PlayURL, w.quality, w.url)
		}
		if opt.ProviderName != "filmix" || opt.SourceType != "mp4" {
			t.Fatalf("option[%d] provider/source = %s/%s", i, opt.ProviderName, opt.SourceType)
		}
		if opt.VoiceStudio == nil || *opt.VoiceStudio != "Дубляж" {
			t.Fatalf("option[%d] voice = %v", i, opt.VoiceStudio)
		}
		if !strings.Contains(opt.Title, "Интерстеллар") {
			t.Fatalf("option[%d] title = %q", i, opt.Title)
		}
		if !strings.Contains(opt.SourceID, "filmix_adapter:81482") {
			t.Fatalf("option[%d] source_id = %q", i, opt.SourceID)
		}
	}

	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.searchHits != 1 || fx.searchQuery != "Интерстеллар" {
		t.Fatalf("search hits/query = %d/%q", fx.searchHits, fx.searchQuery)
	}
	if fx.authHits != 1 || fx.primingHits != 1 {
		t.Fatalf("auth/priming hits = %d/%d, want 1/1", fx.authHits, fx.primingHits)
	}
	if fx.warmHits != 1 || fx.playerHits != 1 || fx.manifestHits != 1 {
		t.Fatalf("warm/player/manifest hits = %d/%d/%d", fx.warmHits, fx.playerHits, fx.manifestHits)
	}
	if fx.authForm.Get("login_name") != "filmix-user" || fx.authForm.Get("login_password") != "filmix-pass" ||
		fx.authForm.Get("login_not_save") != "1" || fx.authForm.Get("login") != "submit" {
		t.Fatalf("auth form = %v", fx.authForm)
	}
	if fx.authHeader.Get("X-Requested-With") != "XMLHttpRequest" ||
		fx.authHeader.Get("Origin") != fx.base ||
		fx.authHeader.Get("Referer") != fx.base+"/" ||
		!strings.Contains(fx.authHeader.Get("User-Agent"), "Chrome") {
		t.Fatalf("auth headers = %v", fx.authHeader)
	}
	if fx.playerForm.Get("post_id") != "81482" || fx.playerForm.Get("showfull") != "true" {
		t.Fatalf("player form = %v", fx.playerForm)
	}
	if fx.playerReferer != fx.base+"/play/81482" {
		t.Fatalf("player referer = %q", fx.playerReferer)
	}
}

func TestFilmixPreferredStudioAndTranslationFallback(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.manifests["/pl/dub.txt"] = filmixEncodeTest(`[{"title":"Дуб","id":"d","file":"[720p]https://cdn.example/dub_720.mp4"}]`)
	fx.manifests["/pl/orig.txt"] = filmixEncodeTest(`[{"title":"Ориг","id":"o","file":"[1080p]https://cdn.example/orig_1080.mp4"}]`)
	fx.manifests["/pl/broken.txt"] = filmixEncodeTest(`[{"title":"Bad","id":"b","file":"[1080p]https://cdn.example/bad.mp4"}]`)
	fx.manifestFail["/pl/broken.txt"] = http.StatusInternalServerError
	fx.setTranslations(map[string]string{
		"Дубляж":   filmixEncodeTest(fx.base + "/pl/dub.txt"),
		"Оригинал": filmixEncodeTest(fx.base + "/pl/orig.txt"),
	})

	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Интерстеллар", Year: 2014, Category: "movies", PreferredStudio: "Оригинал",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2: %+v", len(options), options)
	}
	if options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Оригинал" || options[0].Quality != "1080p" {
		t.Fatalf("preferred option not first: %+v", options[0])
	}
	if options[1].VoiceStudio == nil || *options[1].VoiceStudio != "Дубляж" || options[1].Quality != "720p" {
		t.Fatalf("second option = %+v", options[1])
	}

	// First (alphabetical) translation has a failing manifest, second works:
	// the adapter must fall back to the working translation.
	fx.setTranslations(map[string]string{
		"Дубляж":   filmixEncodeTest(fx.base + "/pl/broken.txt"),
		"Оригинал": filmixEncodeTest(fx.base + "/pl/orig.txt"),
	})
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Интерстеллар", Year: 2014, Category: "movies",
	})
	if err != nil {
		t.Fatalf("fallback SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "1080p" || options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Оригинал" {
		t.Fatalf("fallback options = %+v", options)
	}

	// A translation with a payload that cannot be decoded is skipped as well.
	fx.setTranslations(map[string]string{
		"Битый":    "#2not-a-valid-payload",
		"Оригинал": filmixEncodeTest(fx.base + "/pl/orig.txt"),
	})
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Интерстеллар", Year: 2014, Category: "movies",
	})
	if err != nil {
		t.Fatalf("decode-fallback SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Оригинал" {
		t.Fatalf("decode-fallback options = %+v", options)
	}

	// An unrelated title matches nothing -> ErrNoMatch.
	fx.setTranslations(map[string]string{"Оригинал": filmixEncodeTest(fx.base + "/pl/orig.txt")})
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Несуществующий фильм", Year: 2014, Category: "movies",
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("unrelated title error = %v, want ErrNoMatch", err)
	}
}

func TestFilmixDirectFileFieldShortcut(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.setTranslations(map[string]string{
		"Дубляж": filmixEncodeTest("[4K UHD]https://cdn.example/hevc_2160.mp4,[1080p]https://cdn.example/hevc_1080.mp4"),
	})
	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 || options[0].Quality != "4K" || options[1].Quality != "1080p" {
		t.Fatalf("options = %+v", options)
	}
	fx.mu.Lock()
	manifests := fx.manifestHits
	fx.mu.Unlock()
	if manifests != 0 {
		t.Fatalf("manifest requests = %d, want 0 for direct file field", manifests)
	}
}

func TestFilmixSeriesEpisodeSelection(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.searchJSON = filmixSeriesSearchJSON()
	fx.postJSON = filmixTestMobileSeriesPost
	fx.manifestBody = filmixEncodeTest(filmixTestSeriesManifest)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/series.txt")})
	adapter := fx.localAdapter(t)

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", OriginalTitle: "Test Series", Year: 2020, Category: "series",
		Season: 2, Episode: 2,
	})
	if err != nil {
		t.Fatalf("SearchRequest series s2e2: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/s2e2.mp4" || options[0].Quality != "720p" {
		t.Fatalf("series options = %+v", options)
	}
	if !strings.Contains(options[0].Title, "сезон 2, серия 2") {
		t.Fatalf("series title = %q", options[0].Title)
	}
	if !strings.Contains(options[0].SourceID, ":s2:e2:") {
		t.Fatalf("series source_id = %q", options[0].SourceID)
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", OriginalTitle: "Test Series", Year: 2020, Category: "series",
		Season: 2, Episode: 9,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("missing episode error = %v, want ErrNoMatch", err)
	}

	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", OriginalTitle: "Test Series", Year: 2020, Category: "series",
		Season: 7, Episode: 1,
	})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("missing season error = %v, want ErrNoMatch", err)
	}
}

func TestFilmixSeriesDefaultsFirstSeasonFirstEpisode(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.searchJSON = filmixSeriesSearchJSON()
	fx.postJSON = filmixTestMobileSeriesPost
	fx.manifestBody = filmixEncodeTest(filmixTestSeriesManifest)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/series.txt")})
	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Category: "series",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/s1e1.mp4" {
		t.Fatalf("default episode options = %+v", options)
	}
	if !strings.Contains(options[0].Title, "сезон 1, серия 1") {
		t.Fatalf("title = %q", options[0].Title)
	}
}

func TestFilmixSSRFRejectsPrivateStreamURLs(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.postJSON = `{"id":81482,"title":"Интерстеллар","player_links":{"movie":[],"playlist":[]}}`
	fx.manifestBody = filmixEncodeTest(`[{"title":"M","id":"m","file":"[1080p]http://127.0.0.1:9/private.mp4,[720p]https://cdn.example/public_720.mp4,[480p]http://192.168.1.10/lan.mp4"}]`)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest("https://filmix.example/pl/m.txt")})
	fx.manifestFail["/pl/m.txt"] = 0

	client, rt := newRewriteClient(t, fx.server)
	adapter := NewFilmix(FilmixOptions{
		BaseURL:  "https://filmix.example/api/v2",
		Mirrors:  []string{"https://filmix.example"},
		Login:    "u",
		Password: "p",
		HTTP:     client,
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/public_720.mp4" || options[0].Quality != "720p" {
		t.Fatalf("only public stream must survive: %+v", options)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") || strings.Contains(host, "192.168.1.10") {
			t.Fatalf("private host contacted: %q", host)
		}
	}

	// All stream URLs private -> ErrNoMatch (unplayable).
	fx.mu.Lock()
	fx.manifestBody = filmixEncodeTest(`[{"title":"M","id":"m","file":"[1080p]http://127.0.0.1:9/private.mp4"}]`)
	fx.mu.Unlock()
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("all-private error = %v, want ErrNoMatch", err)
	}
}

func TestFilmixSSRFRejectsPrivateManifestURL(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.postJSON = `{"id":81482,"title":"Интерстеллар","player_links":{"movie":[],"playlist":[]}}`
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest("http://127.0.0.1:9/manifest.txt")})
	client, rt := newRewriteClient(t, fx.server)
	adapter := NewFilmix(FilmixOptions{
		BaseURL:  "https://filmix.example/api/v2",
		Mirrors:  []string{"https://filmix.example"},
		Login:    "u",
		Password: "p",
		HTTP:     client,
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("private manifest error = %v, want ErrNoMatch", err)
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("private manifest host contacted: %q", host)
		}
	}
}

func TestFilmixAuthRequiredWithoutCredentials(t *testing.T) {
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.Error(w, "must not be called", http.StatusInternalServerError)
	}))
	defer server.Close()
	adapter := NewFilmix(FilmixOptions{BaseURL: server.URL + "/api/v2", Mirrors: []string{server.URL}})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("error = %v, want ErrNoMatch", err)
	}
	if !strings.Contains(err.Error(), "вход") {
		t.Fatalf("error = %v, want auth required hint", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("network calls = %d, want 0 without credentials", hits)
	}
}

func TestFilmixLoginCachedSequentialAndConcurrent(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/m.txt")})
	adapter := fx.localAdapter(t)
	req := streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"}
	for i := 0; i < 2; i++ {
		if _, err := adapter.SearchRequest(context.Background(), req); err != nil {
			t.Fatalf("SearchRequest #%d: %v", i, err)
		}
	}
	fx.mu.Lock()
	authHits, playerHits := fx.authHits, fx.playerHits
	fx.mu.Unlock()
	if authHits != 1 {
		t.Fatalf("auth hits = %d, want 1 (session cache hit)", authHits)
	}
	if playerHits != 2 {
		t.Fatalf("player hits = %d, want 2", playerHits)
	}

	// Concurrent resolves share a single in-flight login (singleflight).
	fx2 := newFilmixSiteServer(t)
	fx2.authDelay = 40 * time.Millisecond
	fx2.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx2.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx2.base + "/pl/m.txt")})
	concurrent := fx2.localAdapter(t)
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := concurrent.SearchRequest(context.Background(), req); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SearchRequest: %v", err)
	}
	fx2.mu.Lock()
	concurrentAuth := fx2.authHits
	fx2.mu.Unlock()
	if concurrentAuth != 1 {
		t.Fatalf("concurrent auth hits = %d, want 1", concurrentAuth)
	}
}

func TestFilmixSessionExpiryReloginAndLockedContent(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/m.txt")})
	fx.playerHook = func(call int, w http.ResponseWriter) bool {
		if call == 1 {
			http.Error(w, "session expired", http.StatusForbidden)
			return true
		}
		return false
	}
	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil || len(options) == 0 {
		t.Fatalf("relogin resolve: options=%d err=%v", len(options), err)
	}
	fx.mu.Lock()
	if fx.authHits != 2 {
		t.Fatalf("auth hits = %d, want 2 (initial + relogin after 403)", fx.authHits)
	}
	fx.mu.Unlock()

	// Locked player-data (lv=true) -> ErrNoMatch.
	fx2 := newFilmixSiteServer(t)
	fx2.locked = true
	fx2.postStatus = http.StatusNotFound
	adapter2 := fx2.localAdapter(t)
	_, err = adapter2.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("locked error = %v, want ErrNoMatch", err)
	}
}

func TestFilmixEmptyVideoReloginOnce(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx.playerHook = func(call int, w http.ResponseWriter) bool {
		if call == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"type":"success","message":{"translations":{"lv":false,"video":[],"trailers":[]}}}`)
			return true
		}
		return false
	}
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/m.txt")})
	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil || len(options) == 0 {
		t.Fatalf("empty-video retry: options=%d err=%v", len(options), err)
	}
	fx.mu.Lock()
	if fx.authHits != 2 || fx.playerHits != 2 {
		t.Fatalf("auth/player hits = %d/%d, want 2/2", fx.authHits, fx.playerHits)
	}
	fx.mu.Unlock()
}

func TestFilmixInvalidCredentialsDoNotLeakPassword(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.authBody = "ERROR: invalid password fx-pass"
	adapter := NewFilmix(FilmixOptions{
		BaseURL:  fx.base + "/api/v2",
		Mirrors:  []string{fx.base},
		Login:    "filmix-user",
		Password: "fx-pass",
		HTTP:     fx.server.Client(),
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err == nil {
		t.Fatal("expected auth error")
	}
	var authErr *filmixAuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("error = %v, want *filmixAuthError", err)
	}
	if strings.Contains(err.Error(), "fx-pass") {
		t.Fatalf("password leaked into error: %v", err)
	}
}

func TestFilmixMirrorFailoverAPIAndSite(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	fx := newFilmixSiteServer(t)
	fx.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx.base + "/pl/m.txt")})

	// API failover: BaseURL points to a dead API host, the working API host is
	// listed first in Mirrors.
	adapter := NewFilmix(FilmixOptions{
		BaseURL:  deadURL + "/api/v2",
		Mirrors:  []string{fx.base + "/api/v2", fx.base},
		Login:    "u",
		Password: "p",
		HTTP:     fx.server.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil || len(options) != 4 {
		t.Fatalf("API failover: options=%d err=%v", len(options), err)
	}

	// Site mirror failover: first site base is dead, second serves the site.
	deadSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadSiteURL := deadSite.URL
	deadSite.Close()
	adapterSite := NewFilmix(FilmixOptions{
		BaseURL:  fx.base + "/api/v2",
		Mirrors:  []string{deadSiteURL, fx.base},
		Login:    "u",
		Password: "p",
		HTTP:     fx.server.Client(),
	})
	options, err = adapterSite.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err != nil || len(options) != 4 {
		t.Fatalf("site failover: options=%d err=%v", len(options), err)
	}
}

func TestFilmixSiteStopsOnNonNetworkResponse(t *testing.T) {
	fx := newFilmixSiteServer(t)
	fx.authStatus = http.StatusForbidden
	fx.authBody = "FORBIDDEN"

	var secondAuth int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/user_auth.php":
			atomic.AddInt32(&secondAuth, 1)
			_, _ = io.WriteString(w, "AUTHORIZED")
		default:
			_, _ = io.WriteString(w, "<html></html>")
		}
	}))
	defer second.Close()
	fx.postStatus = http.StatusNotFound

	// fx.base is both the API host (/api/v2) and the first site base; the
	// second site mirror must NOT be contacted because the first answered with
	// a non-network HTTP error.
	adapter := NewFilmix(FilmixOptions{
		BaseURL:  fx.base + "/api/v2",
		Mirrors:  []string{fx.base, second.URL},
		Login:    "u",
		Password: "p",
		HTTP:     fx.server.Client(),
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if err == nil {
		t.Fatal("expected login HTTP 403 error")
	}
	if !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("error = %v, want HTTP 403", err)
	}
	if atomic.LoadInt32(&secondAuth) != 0 {
		t.Fatalf("second mirror auth hits = %d, want 0 (stop on non-network response)", secondAuth)
	}
}

func TestFilmixUpstreamErrorsAndNoMatch(t *testing.T) {
	t.Run("search 500 is an error", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.searchStatus = http.StatusInternalServerError
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар"})
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") || errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want HTTP 500 upstream error", err)
		}
	})
	t.Run("search invalid JSON is an error", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.searchJSON = "{not json"
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар"})
		if err == nil || errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want JSON parse error", err)
		}
	})
	t.Run("search empty list is ErrNoMatch", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.searchJSON = "[]"
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар"})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("unrelated search results are ErrNoMatch", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.searchJSON = `[{"id": 5, "title": "Другой фильм", "original_title": "Other", "year": 2001, "section": 0}]`
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014})
		if !errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want ErrNoMatch", err)
		}
	})
	t.Run("player-data invalid JSON is an error", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.playerHook = func(call int, w http.ResponseWriter) bool {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "{broken")
			return true
		}
		fx.postJSON = `{"id":81482,"title":"Интерстеллар","player_links":{"movie":[],"playlist":[]}}`
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014})
		if err == nil || errors.Is(err, streams.ErrNoMatch) {
			t.Fatalf("error = %v, want player-data parse error", err)
		}
	})
	t.Run("player-data 500 is an error when mobile fallback empty", func(t *testing.T) {
		fx := newFilmixSiteServer(t)
		fx.playerStatus = http.StatusBadGateway
		fx.postJSON = `{"id":81482,"title":"Интерстеллар","player_links":{"movie":[],"playlist":[]}}`
		_, err := fx.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{Title: "Интерстеллар", Year: 2014})
		if err == nil || !strings.Contains(err.Error(), "player-data HTTP 502") {
			t.Fatalf("error = %v, want player-data HTTP 502", err)
		}
	})
	t.Run("timeout respects ctx", func(t *testing.T) {
		block := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-block:
			}
		}))
		defer server.Close()
		defer close(block)
		adapter := NewFilmix(FilmixOptions{
			BaseURL: server.URL + "/api/v2", Mirrors: []string{server.URL},
			Login: "u", Password: "p", HTTP: server.Client(),
		})
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Интерстеллар"})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		if time.Since(started) > 2*time.Second {
			t.Fatalf("timeout took too long: %v", time.Since(started))
		}
	})
}

func TestFilmixMobileFallbackAndDirectID(t *testing.T) {
	fx := newFilmixSiteServer(t)
	// Force the site path to fail after login with a 500 -> mobile fallback.
	fx.playerHook = func(call int, w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}

	adapter := fx.localAdapter(t)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Интерстеллар", Year: 2014, Category: "movies",
	})
	if err != nil {
		t.Fatalf("mobile fallback: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "SD" ||
		options[0].PlayURL != "https://cdn.example/movie_480.mp4" ||
		options[0].VoiceStudio == nil || *options[0].VoiceStudio != "Дубляж" {
		t.Fatalf("mobile fallback option = %+v", options)
	}
	fx.mu.Lock()
	postHits := fx.postHits
	searchHits := fx.searchHits
	fx.mu.Unlock()
	if postHits != 1 || searchHits != 1 {
		t.Fatalf("post/search hits = %d/%d, want 1/1", postHits, searchHits)
	}

	// Series fallback picks the requested episode from playlist map.
	fx2 := newFilmixSiteServer(t)
	fx2.searchJSON = filmixSeriesSearchJSON()
	fx2.postJSON = filmixTestMobileSeriesPost
	fx2.playerHook = func(call int, w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	options, err = fx2.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Тестовый сериал", Category: "series", Season: 2, Episode: 2,
	})
	if err != nil {
		t.Fatalf("series mobile fallback: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/ts_s2e2_480.mp4" ||
		!strings.Contains(options[0].Title, "сезон 2, серия 2") {
		t.Fatalf("series mobile option = %+v", options)
	}

	// Direct MediaID skips the search endpoint entirely.
	fx3 := newFilmixSiteServer(t)
	fx3.manifestBody = filmixEncodeTest(filmixTestMovieManifest)
	fx3.setTranslations(map[string]string{"Дубляж": filmixEncodeTest(fx3.base + "/pl/m.txt")})
	options, err = fx3.localAdapter(t).SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "filmix:81482", Title: "Интерстеллар", Category: "movies",
	})
	if err != nil || len(options) != 4 {
		t.Fatalf("direct MediaID: options=%d err=%v", len(options), err)
	}
	fx3.mu.Lock()
	if fx3.searchHits != 0 || fx3.postHits != 1 || fx3.lastPostID != "81482" {
		t.Fatalf("direct MediaID search/post hits = %d/%d (post id %q)", fx3.searchHits, fx3.postHits, fx3.lastPostID)
	}
	fx3.mu.Unlock()
}

func TestFilmixDirectIDParsingAndFiltering(t *testing.T) {
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want int
	}{
		{"media id", streams.ResolveRequest{MediaID: "filmix:81482"}, 81482},
		{"media id with episode", streams.ResolveRequest{MediaID: "Filmix:81482:s1e2"}, 81482},
		{"source page url", streams.ResolveRequest{SourceURL: "https://filmix.fm/filmi/drama/81482-intersctellar-2014.html"}, 81482},
		{"other media id", streams.ResolveRequest{MediaID: "kp:81482"}, 0},
		{"bad source url", streams.ResolveRequest{SourceURL: "https://filmix.fm/search/?q=81482"}, 0},
		{"empty", streams.ResolveRequest{}, 0},
	}
	for _, tc := range cases {
		if got := filmixDirectID(tc.req); got != tc.want {
			t.Errorf("%s: direct id = %d, want %d", tc.name, got, tc.want)
		}
	}

	items := []filmixSearchItem{
		{ID: 1, Title: "Интерстеллар", OriginalTitle: "Interstellar", Year: 2014, Section: 0},
		{ID: 2, Title: "Интерстеллар", Year: 2014, Section: 7},
		{ID: 3, Title: "Интерстеллар: другое", Year: 2019, Section: 0},
	}
	got := filmixFilterSearchItems(items, streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "movies"})
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("movie filter = %+v, want movie id 1", got)
	}
	got = filmixFilterSearchItems(items, streams.ResolveRequest{Title: "Интерстеллар", Year: 2014, Category: "series"})
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("series filter = %+v, want series id 2", got)
	}
}

func TestFilmixAppliesTo(t *testing.T) {
	adapter := NewFilmix(FilmixOptions{})
	cases := []struct {
		req  streams.ResolveRequest
		want bool
	}{
		{streams.ResolveRequest{Category: "movies"}, true},
		{streams.ResolveRequest{Category: "series"}, true},
		{streams.ResolveRequest{Category: "doramas"}, true},
		{streams.ResolveRequest{Category: "clips"}, false},
		{streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{streams.ResolveRequest{Category: "movies", ProfileType: "standard"}, true},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("AppliesTo(%+v) = %v, want %v", tc.req, got, tc.want)
		}
	}
	adapter.SetCategories([]string{"concerts", "clips"})
	if !adapter.AppliesTo(streams.ResolveRequest{Category: "clips"}) || adapter.AppliesTo(streams.ResolveRequest{Category: "movies"}) {
		t.Fatal("SetCategories was not applied")
	}
}

func TestFilmixQualityHelpers(t *testing.T) {
	qualities := filmixParseQualities("https://cdn.example/movie_[2160,1440,1080,720,480,].mp4")
	if len(qualities) != 5 || qualities[0] != 2160 || qualities[4] != 480 {
		t.Fatalf("qualities = %v", qualities)
	}
	if got := filmixApplyQuality("https://cdn.example/movie_[2160,1080,480].mp4", 720); got != "https://cdn.example/movie_720.mp4" {
		t.Fatalf("apply = %q", got)
	}
	if got := filmixApplyQuality("https://cdn.example/s1e1_%s.mp4", 1080); got != "https://cdn.example/s1e1_1080.mp4" {
		t.Fatalf("apply printf = %q", got)
	}
	if got := filmixApplyQuality("https://cdn.example/plain.mp4", 720); got != "https://cdn.example/plain.mp4" {
		t.Fatalf("apply plain = %q", got)
	}
	if u, q, ok := filmixSelectQuality("https://cdn.example/v_[2160,1080,720,480,].mp4", nil, 480); !ok || q != 480 || !strings.HasSuffix(u, "_480.mp4") {
		t.Fatalf("select cap 480 = %q/%d/%v", u, q, ok)
	}
	if _, _, ok := filmixSelectQuality("https://cdn.example/v_[2160,1440].mp4", nil, 480); ok {
		t.Fatal("no quality under cap must not be selectable")
	}
	if u, q, ok := filmixSelectQuality("https://cdn.example/plain.mp4", nil, 480); !ok || q != 0 || !strings.HasSuffix(u, "plain.mp4") {
		t.Fatalf("plain link = %q/%d/%v", u, q, ok)
	}
	if u, q, ok := filmixSelectQuality("https://cdn.example/e_%s.mp4", []int{1080, 720}, 480); ok {
		t.Fatalf("printf no eligible quality must fail, got %q/%d/%v", u, q, ok)
	}
	if u, q, ok := filmixSelectQuality("https://cdn.example/e_%s.mp4", []int{1080, 720, 480}, 720); !ok || q != 720 || !strings.HasSuffix(u, "_720.mp4") {
		t.Fatalf("printf select = %q/%d/%v", u, q, ok)
	}

	parsed := filmixParseFileField("[4K UHD]https://cdn.example/a.mp4,[1080p]https://cdn.example/b.mp4,[480p]https://cdn.example/c.mp4")
	if parsed[2160] != "https://cdn.example/a.mp4" || parsed[1080] != "https://cdn.example/b.mp4" || parsed[480] != "https://cdn.example/c.mp4" {
		t.Fatalf("parseFileField = %+v", parsed)
	}
}

func TestFilmixPlaylistParsing(t *testing.T) {
	movie, err := filmixParsePlaylist([]byte(filmixTestMovieManifest))
	if err != nil || movie.Movie == nil || len(movie.Movie.Qualities) != 4 {
		t.Fatalf("movie playlist = %+v, err=%v", movie, err)
	}
	single, err := filmixParsePlaylist([]byte(`{"title":"M","id":"m","file":"[720p]https://cdn.example/m.mp4"}`))
	if err != nil || single.Movie == nil || single.Movie.Qualities[720] != "https://cdn.example/m.mp4" {
		t.Fatalf("single object playlist = %+v, err=%v", single, err)
	}
	series, err := filmixParsePlaylist([]byte(filmixTestSeriesManifest))
	if err != nil || len(series.Seasons) != 2 || len(series.Seasons[2]) != 2 {
		t.Fatalf("series playlist = %+v, err=%v", series, err)
	}
	if series.Seasons[2][1].Qualities[720] != "https://cdn.example/s2e2.mp4" {
		t.Fatalf("season 2 episode 2 = %+v", series.Seasons[2][1])
	}
	if _, err := filmixParsePlaylist([]byte("[]")); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty playlist error = %v, want ErrNoMatch", err)
	}
	if _, err := filmixParsePlaylist([]byte("{bad")); err == nil {
		t.Fatal("invalid playlist JSON must fail")
	}
}

// --- Decoder tests (real vectors from n0madic/go-filmix site/decoder_test.go) ---

func TestFilmixDecodeRealSamples(t *testing.T) {
	cases := []struct {
		name       string
		encoded    string
		wantPrefix string
		wantSuffix string
	}{
		{
			name:       "IdeaFilm video link",
			encoded:    "#2aHR0cHM6Ly9maWxtaXgubXkvcGwvRkhze:<:MTluMWlLQnI4OXVic2tTNXpUENtMmRWS:<:Mm93S0RVb0d6c3:<:SURhQnQwOEM5V2Y3bFl:<:bE5qSTlWNVUxZ01uc3h0NFFyyMGVIVMTkV5aE54TNaMGFMQVMwdElnVlgwRkJRVUZCUW1jMF:<:bzl3UHQwaWk0MkdXZVM3TDdBNGVkZValZHVUZOQ1prb3hiMWxGUFEuOUNDQnZzMzY1MXFBcE5hdjBNTElDZU5yczhheXI4WXc0c1JvUGcvdXAvTm9ybWFsLVBlb3BsZS0yMDIwLUJDQy50eHQ=",
			wantPrefix: "https://filmix.my/pl/FH",
			wantSuffix: "Normal-People-2020-BCC.txt",
		},
		{
			name:       "TVShows video link",
			encoded:    "#2aHR0cHM6Ly9maWxtaXgubXkvcGwvRkhzeENtMmRWSTNaMGFMQVMwdElnVlgwRkJRVUZCUW1jMFNGVkZValZHVUZOQ1prb3hiMWx:<:Mm93S0RVb0d:<:bzl3UHQwaWk0MkdXZVM3TDdB6c3VMTkV5aE54GUFE:<:bE5qSTlWNVUxZ01uc3h0NFFyuOUNDQnZzMzY1MXFBcE5hdjBNTE:<:SURhQnQwOEM5V2Y3bFlyMGVIlDZU5yczhheXI4WXc0c1JvUGcvdXAvTm9ybWFsLVBlb3BsZS0yMDIwLUJDQy1UVlNob3dzLn:<:MTluMWlLQnI4OXVic2tTNXpUR4dA==",
			wantPrefix: "https://filmix.my/pl/FH",
			wantSuffix: "Normal-People-2020-BCC-TVShows.txt",
		},
		{
			name:       "Kirilica video link",
			encoded:    "#2aHR0cHM6Ly9maWx:<:bE5qSTlWNVUxZ01uc3h0NFFytaXgu:<:SURhQnQwOEM5V2Y3bFlyMGVIbXkvcGwvRkhzeENtMmRWSTNaMGFMQVMwdElnVlgwRkJRVUZCUW1jMFNGVkZValZHVUZOQ1prb3hiMWxGUFEuOUNDQnZzMzY1MXFBcE5hdjB:<:MTluMWlLQnI4OXVic2tTNXpUNTElDZU5yczhheXI4WXc0c1JvUGcvdXAvbm9ybWFsLnBlb3BsZS5raXJpbGljYS0yMD:<:Mm93S0RVb:<:bzl3UHQwaWk0MkdXZVM3TDdB0d6c3VMTkV5aE54IwLnR4dA==",
			wantPrefix: "https://filmix.my/pl/FH",
			wantSuffix: "normal.people.kirilica-2020.txt",
		},
		{
			name:       "MVO video link",
			encoded:    "#2aHR0cHM6Ly9maWxtaXgubXkvcGwvRkhzeENtMmRWSTNaMGFMQVMwdElnVlgwRk:<:MTluMWlLQnI4OXVic2tTNXpUJRVUZCUW1jMFNGVkZValZHVUZOQ1prb3hiMWxGUFEuOUNDQnZzMzY1MXFBcE5hdjBNTElDZU5yczhheXI4WXc0c:<:bE5qSTlWNVUxZ01uc3h0NFFy1JvUGcvdXAvTm9ybWFsLVBlb3BsZS1:<:SURhQnQwOEM5V2Y3bFlyMGVIHYXlkY:<:Mm93S0RVb0d6c3VMTkV5aE54W1hay0yMDI1LnR4dA:<:bzl3UHQwaWk0MkdXZVM3TDdB==",
			wantPrefix: "https://filmix.my/pl/FH",
			wantSuffix: "Normal-People-Gaydamak-2025.txt",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := filmixDecode(tc.encoded)
			if err != nil {
				t.Fatalf("filmixDecode: %v", err)
			}
			if !strings.HasPrefix(got, tc.wantPrefix) {
				t.Errorf("missing prefix %q; got=%q", tc.wantPrefix, got)
			}
			if !strings.HasSuffix(got, tc.wantSuffix) {
				t.Errorf("missing suffix %q; got=%q", tc.wantSuffix, got)
			}
		})
	}
}

func TestFilmixDecodeRejectsBadInputs(t *testing.T) {
	if _, err := filmixDecode("foo"); err == nil {
		t.Fatal("expected error for non-#2 input")
	}
	if _, err := filmixDecode("#1abcd"); err == nil {
		t.Fatal("expected error for #1 input")
	}
	// Truncated payload misses garbage chunks.
	if _, err := filmixDecode("#2aHR0cHM6Ly9maWxtaXg="); !errors.Is(err, errFilmixCannotDecode) {
		t.Fatalf("truncated payload error = %v, want errFilmixCannotDecode", err)
	}
	// Payload that decodes to bytes with a control character is rejected.
	raw := []byte("https://filmix.\x1bevil/path")
	envelope := "#2" + strings.Join(filmixGarbageChunks, "") + base64.StdEncoding.EncodeToString(raw)
	if _, err := filmixDecode(envelope); !errors.Is(err, errFilmixCannotDecode) {
		t.Fatalf("non-text payload error = %v, want errFilmixCannotDecode", err)
	}
	// Round-trip helper produces valid #2 payloads.
	if got, err := filmixDecode(filmixEncodeTest("https://cdn.example/ok.mp4")); err != nil || got != "https://cdn.example/ok.mp4" {
		t.Fatalf("round-trip = %q, %v", got, err)
	}
}

func TestFilmixRemoveChunk(t *testing.T) {
	if out, ok := filmixRemoveChunk("AAAGARBAGEBBB", "GARBAGE"); !ok || out != "AAABBB" {
		t.Fatalf("contiguous removeChunk = %q, %v", out, ok)
	}
	if out, ok := filmixRemoveChunk("AAAGARBmiddleAGEBBB", "GARBAGE"); !ok || out != "AAAmiddleBBB" {
		t.Fatalf("split removeChunk = %q, %v", out, ok)
	}
	if out, ok := filmixRemoveChunk("nothing here", "GARBAGE"); ok || out != "nothing here" {
		t.Fatalf("missing removeChunk = %q, %v", out, ok)
	}
}

func TestFilmixSplitBases(t *testing.T) {
	api, site := filmixSplitBases("https://filmix.cc/api/v2", []string{
		"https://filmix.my/", "https://filmix.gg", "https://filmix.cc/api/v2/", "",
	})
	if len(api) != 1 || api[0] != "https://filmix.cc/api/v2" {
		t.Fatalf("api bases = %v", api)
	}
	if len(site) != 2 || site[0] != "https://filmix.my" || site[1] != "https://filmix.gg" {
		t.Fatalf("site bases = %v", site)
	}
	api, site = filmixSplitBases("https://filmix.my", []string{"https://filmix.gg"})
	if len(api) != 2 || api[0] != "https://filmix.my/api/v2" || api[1] != "https://filmix.gg/api/v2" {
		t.Fatalf("derived api bases = %v", api)
	}
	if len(site) != 2 {
		t.Fatalf("site bases = %v", site)
	}
	api, site = filmixSplitBases("", nil)
	if len(api) != 0 || len(site) != 0 {
		t.Fatalf("empty split = %v / %v", api, site)
	}
}

// Compile-time interface assertions.
var (
	_ streams.RequestBalancer    = (*Filmix)(nil)
	_ streams.ApplicableBalancer = (*Filmix)(nil)
)
