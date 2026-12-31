package balancers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func encodeRezkaFixture(raw string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(raw))
	if len(encoded) < 20 {
		return "#x" + encoded
	}
	// Insert a 21-char trash chunk after //_// (removed by the APK decoder).
	withTrash := encoded[:10] + "//_//" + strings.Repeat("A", 16) + encoded[10:]
	return "#x" + withTrash
}

func TestRezkaMovieSeriesAndMirrorFallback(t *testing.T) {
	movieStreams := `[1080p]https://cdn.example/rezka/1080.m3u8 or https://backup.example/1080.m3u8,[720p]https://cdn.example/rezka/720.m3u8`
	episodeStreams := `[720p]https://cdn.example/rezka/s1e2.m3u8`
	var lastForm map[string]string
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/":
			if r.URL.Query().Get("q") == "Дюна" {
				_, _ = io.WriteString(w, `<div class="b-content__inline_item"><a href="`+serverURL(r)+`/films/123-dune.html">Дюна</a><div>2021</div></div>`)
				return
			}
			_, _ = io.WriteString(w, `<div class="b-content__inline_item"><a href="/series/456-prophecy.html">Дюна: Пророчество</a><div>2024</div></div>`)
		case r.URL.Path == "/films/123-dune.html":
			_, _ = io.WriteString(w, `<div><a href="#" data-translator_id="87">Дубляж</a>
<a href="#" class="prem_translator" data-translator_id="99">Prem</a>
<script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`)
		case r.URL.Path == "/series/456-prophecy.html":
			_, _ = io.WriteString(w, `<div><a href="#" data-translator_id="87">Дубляж</a>
<script>initCDNSeriesEvents(456, 87, 1, 1)</script>
<li data-cdn_url="x" data-season_id="1" data-episode_id="1">1 серия</li>
<li data-cdn_url="y" data-season_id="1" data-episode_id="2">2 серия</li></div>`)
		case r.URL.Path == "/ajax/get_cdn_series/":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if r.Header.Get("Cookie") != "dle_user_id=1" || r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_ = r.ParseForm()
			lastForm = map[string]string{}
			for k := range r.Form {
				lastForm[k] = r.Form.Get(k)
			}
			switch r.Form.Get("action") {
			case "get_movie":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"url":      encodeRezkaFixture(movieStreams),
					"subtitle": "[Русские](https://sub.example/rezka.vtt)",
				})
			case "get_stream":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"url":      encodeRezkaFixture(episodeStreams),
					"subtitle": "[Русские](https://sub.example/rezka-e2.vtt)",
				})
			default:
				_, _ = io.WriteString(w, `{"url":false}`)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mirror.Close()

	// Primary mirror fails with 500 so mirror_auto_resolve must pick the second one.
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer primary.Close()

	adapter := NewRezka(primary.URL, []string{mirror.URL}, "dle_user_id=1", "rezka_adapter", mirror.Client())
	if adapter.ID() != "rezka_adapter" {
		t.Fatalf("id = %q", adapter.ID())
	}
	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("movie SearchRequest: %v", err)
	}
	if len(movie) != 2 {
		t.Fatalf("movie options = %d, want 2: %+v", len(movie), movie)
	}
	if movie[0].Quality != "1080p" || movie[0].PlayURL != "https://cdn.example/rezka/1080.m3u8" || movie[0].SourceType != "hls" || !movie[0].HasRUSubs {
		t.Fatalf("unexpected 1080p option: %+v", movie[0])
	}
	if movie[0].VoiceStudio == nil || *movie[0].VoiceStudio != "Дубляж" {
		t.Fatalf("voice = %v", movie[0].VoiceStudio)
	}
	if lastForm["action"] != "get_movie" || lastForm["id"] != "123" || lastForm["translator_id"] != "87" || lastForm["is_camrip"] != "0" {
		t.Fatalf("get_movie form mismatch: %+v", lastForm)
	}

	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна: Пророчество", Season: 1, Episode: 2,
	})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	if len(series) != 1 || series[0].PlayURL != "https://cdn.example/rezka/s1e2.m3u8" || !strings.Contains(series[0].Title, "сезон 1, серия 2") || !strings.Contains(series[0].SourceID, ":s1:e2") {
		t.Fatalf("unexpected series option: %+v", series)
	}
	if lastForm["action"] != "get_stream" || lastForm["season"] != "1" || lastForm["episode"] != "2" {
		t.Fatalf("get_stream form mismatch: %+v", lastForm)
	}
}

func TestRezkaSolvesAnubisChallenge(t *testing.T) {
	const randomData = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	challengeHTML := fmt.Sprintf(`<!doctype html><html><head><title>Проверяем, что вы не робот!</title></head><body><script id="anubis_challenge" type="application/json">{"rules":{"algorithm":"fast","difficulty":2},"challenge":{"id":"ch-1","method":"fast","randomData":%q,"difficulty":2}}</script></body></html>`, randomData)
	passes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/":
			_, _ = io.WriteString(w, `<div class="b-content__inline_item"><a href="/films/123-dune.html">Дюна</a><div>2021</div></div>`)
		case "/films/123-dune.html":
			if c, err := r.Cookie("anubis-pass"); err != nil || c.Value != "ok" {
				http.SetCookie(w, &http.Cookie{Name: "anubis-verification", Value: "v1", Path: "/"})
				_, _ = io.WriteString(w, challengeHTML)
				return
			}
			_, _ = io.WriteString(w, `<div><input type="hidden" id="ctrl_favs" value="fav-1" /><a href="#" data-translator_id="87">Дубляж</a><script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`)
		case rezkaAnubisAPI:
			q := r.URL.Query()
			if q.Get("id") != "ch-1" || q.Get("redir") != "/" {
				http.Error(w, "bad challenge params", http.StatusBadRequest)
				return
			}
			if c, err := r.Cookie("anubis-verification"); err != nil || c.Value != "v1" {
				http.Error(w, "missing verification cookie", http.StatusBadRequest)
				return
			}
			sum := sha256.Sum256([]byte(randomData + q.Get("nonce")))
			if want := hex.EncodeToString(sum[:]); q.Get("response") != want || !strings.HasPrefix(want, "00") {
				http.Error(w, "bad solution", http.StatusBadRequest)
				return
			}
			if q.Get("elapsedTime") == "" {
				http.Error(w, "missing elapsedTime", http.StatusBadRequest)
				return
			}
			passes++
			http.SetCookie(w, &http.Cookie{Name: "anubis-pass", Value: "ok", Path: "/"})
			http.Redirect(w, r, "/", http.StatusFound)
		case "/ajax/get_cdn_series/":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if c, err := r.Cookie("anubis-pass"); err != nil || c.Value != "ok" {
				http.Error(w, "missing pass cookie", http.StatusForbidden)
				return
			}
			_ = r.ParseForm()
			if r.Form.Get("action") != "get_movie" || r.Form.Get("id") != "123" || r.Form.Get("translator_id") != "87" || r.Form.Get("favs") != "fav-1" {
				http.Error(w, "unexpected form", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":      encodeRezkaFixture("[1080p]https://cdn.example/rezka/1080.m3u8"),
				"subtitle": "[Русские](https://sub.example/rezka.vtt)",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("SearchRequest with Anubis: %v", err)
	}
	if passes != 1 {
		t.Fatalf("pass-challenge calls = %d, want 1", passes)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/rezka/1080.m3u8" || options[0].Quality != "1080p" {
		t.Fatalf("unexpected options: %+v", options)
	}
}

func TestSolveAnubisChallengeContextDifficultyAndBudget(t *testing.T) {
	const randomData = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	challenge := func(difficulty int) string {
		return fmt.Sprintf(`<script id="anubis_challenge" type="application/json">{"rules":{"algorithm":"fast","difficulty":%d},"challenge":{"id":"ch-cap","method":"fast","randomData":%q,"difficulty":%d}}</script>`, difficulty, randomData, difficulty)
	}

	// Difficulty above the cap fails fast with a clear error.
	if _, _, _, err := solveAnubisChallenge(context.Background(), challenge(maxAnubisDifficulty+1), 0); err == nil || !strings.Contains(err.Error(), "слишком высокая сложность") {
		t.Fatalf("high difficulty error = %v", err)
	}

	// Cancelled context must abort the PoW loop immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	if _, _, _, err := solveAnubisChallenge(ctx, challenge(maxAnubisDifficulty), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ctx error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("cancelled solve took too long: %v", elapsed)
	}

	// Exhausted budget aborts the loop.
	started = time.Now()
	if _, _, _, err := solveAnubisChallenge(context.Background(), challenge(maxAnubisDifficulty), time.Nanosecond); err == nil || !strings.Contains(err.Error(), "лимит времени") {
		t.Fatalf("budget error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("budget-limited solve took too long: %v", elapsed)
	}

	// Valid challenge still solves and returns a verifiable nonce.
	id, nonce, response, err := solveAnubisChallenge(context.Background(), challenge(2), 0)
	if err != nil {
		t.Fatalf("valid challenge: %v", err)
	}
	sum := sha256.Sum256([]byte(randomData + nonce))
	if id != "ch-cap" || response != hex.EncodeToString(sum[:]) || !strings.HasPrefix(response, "00") {
		t.Fatalf("invalid solution: id=%q nonce=%q response=%q", id, nonce, response)
	}
}

func TestRezkaSearchRequestDropsPrivateStreamLinks(t *testing.T) {
	var mu sync.Mutex
	streamsPayload := `[1080p]http://127.0.0.1:9/private.m3u8`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-dune.html"><span class="enty">Дюна</span> (Dune, 2021)</a>`)
		case "/films/123-dune.html":
			_, _ = io.WriteString(w, `<div><a href="#" data-translator_id="87">Дубляж</a>
<script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`)
		case "/ajax/get_cdn_series/":
			mu.Lock()
			payload := streamsPayload
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"url": encodeRezkaFixture(payload)})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewRezka("https://rezka.example", nil, "", "rezka_adapter", client)

	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021}); err == nil || !strings.Contains(err.Error(), "нет валидных ссылок") {
		t.Fatalf("private stream URL must be dropped, err=%v", err)
	}

	mu.Lock()
	streamsPayload = `[1080p]http://127.0.0.1:9/private.m3u8,[720p]https://cdn.example/rezka/720.m3u8`
	mu.Unlock()
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("public+private resolve: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/rezka/720.m3u8" || options[0].Quality != "720p" {
		t.Fatalf("only public stream link must survive: %+v", options)
	}
}

func TestRezkaValidationAndSearchError(t *testing.T) {
	if _, err := NewRezka("", nil, "", "rezka_adapter", nil).Search(context.Background(), "x"); err == nil {
		t.Fatal("missing base_url must fail")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<html>ничего не найдено</html>`)
	}))
	defer server.Close()
	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	if _, err := adapter.Search(context.Background(), "нет такого"); err == nil {
		t.Fatal("empty search must fail")
	}
}

type rezkaRecordedRequest struct {
	Host    string
	Method  string
	Path    string
	Header  http.Header
	Cookies string
}

// TestRezkaAPKHeadersOnlyForAppHosts verifies the HDrezka Android app HTTP
// profile is applied to app_headers_hosts only.
func TestRezkaAPKHeadersOnlyForAppHosts(t *testing.T) {
	var mu sync.Mutex
	var recorded []rezkaRecordedRequest
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		recorded = append(recorded, rezkaRecordedRequest{
			Host: r.Host, Method: r.Method, Path: r.URL.Path,
			Header: r.Header.Clone(), Cookies: r.Header.Get("Cookie"),
		})
		mu.Unlock()
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			_, _ = io.WriteString(w, `<div><input type="hidden" id="ctrl_favs" value="fav-1" /><a href="#" data-translator_id="87">Дубляж</a><script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`)
		case "/ajax/get_cdn_series/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":      encodeRezkaFixture("[1080p]https://cdn.example/rezka/1080.m3u8"),
				"subtitle": "",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	backend := httptest.NewServer(handler)
	defer backend.Close()
	backendURL, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Hostname()
		if host != "hdrzk.org" && host != "rezka.ag" {
			return nil, fmt.Errorf("unexpected upstream host %q", host)
		}
		clone := req.Clone(req.Context())
		clone.Host = req.URL.Host
		clone.URL.Scheme = backendURL.Scheme
		clone.URL.Host = backendURL.Host
		return http.DefaultTransport.RoundTrip(clone)
	})
	reset := func() {
		mu.Lock()
		recorded = nil
		mu.Unlock()
	}
	snapshot := func() []rezkaRecordedRequest {
		mu.Lock()
		defer mu.Unlock()
		out := make([]rezkaRecordedRequest, len(recorded))
		copy(out, recorded)
		return out
	}

	appAdapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         "https://hdrzk.org",
		AppHeadersHosts: []string{"hdrzk.org"},
		ID:              "rezka_adapter",
		HTTP:            &http.Client{Transport: transport},
	})
	if options, err := appAdapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err != nil || len(options) != 1 {
		t.Fatalf("app-host SearchRequest: %+v, %v", options, err)
	}
	appLog := snapshot()
	var appPage, appAjax *rezkaRecordedRequest
	for i := range appLog {
		switch appLog[i].Path {
		case "/films/123-matrica.html":
			appPage = &appLog[i]
		case "/ajax/get_cdn_series/":
			appAjax = &appLog[i]
		}
	}
	if appPage == nil || appAjax == nil {
		t.Fatalf("missing recorded requests for app host: %+v", appLog)
	}
	if appPage.Header.Get("User-Agent") != rezkaAPKUserAgent {
		t.Fatalf("app page UA = %q", appPage.Header.Get("User-Agent"))
	}
	if appPage.Header.Get("X-Hdrezka-Android-App") != "1" || appPage.Header.Get("X-Hdrezka-Android-App-Version") != "2.2.5" {
		t.Fatalf("app page headers missing: %+v", appPage.Header)
	}
	if appPage.Header.Get("X-Requested-With") != rezkaAPKPackage {
		t.Fatalf("app page X-Requested-With = %q", appPage.Header.Get("X-Requested-With"))
	}
	for _, cookie := range []string{"hdmbbs=1", "dle_user_taken=1", "allowed_comments=1", "_ym_isad=1", "_ym_visorc=b", "dle_newpm=0"} {
		if !strings.Contains(appPage.Cookies, cookie) {
			t.Fatalf("app page cookies missing %q: %q", cookie, appPage.Cookies)
		}
	}
	if appPage.Header.Get("Referer") != "https://hdrzk.org/" {
		t.Fatalf("app page Referer = %q", appPage.Header.Get("Referer"))
	}
	if appAjax.Header.Get("X-Requested-With") != "XMLHttpRequest" || appAjax.Header.Get("X-Hdrezka-Android-App") != "1" {
		t.Fatalf("app ajax headers wrong: %+v", appAjax.Header)
	}
	if appAjax.Header.Get("Origin") != "https://hdrzk.org" || appAjax.Header.Get("Content-Type") != "application/x-www-form-urlencoded; charset=UTF-8" {
		t.Fatalf("app ajax origin/content-type wrong: %+v", appAjax.Header)
	}

	reset()
	browserAdapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         "https://rezka.ag",
		AppHeadersHosts: []string{"hdrzk.org"},
		ID:              "rezka_adapter",
		HTTP:            &http.Client{Transport: transport},
	})
	if options, err := browserAdapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err != nil || len(options) != 1 {
		t.Fatalf("browser-host SearchRequest: %+v, %v", options, err)
	}
	browserLog := snapshot()
	var browserPage, browserAjax *rezkaRecordedRequest
	for i := range browserLog {
		switch browserLog[i].Path {
		case "/films/123-matrica.html":
			browserPage = &browserLog[i]
		case "/ajax/get_cdn_series/":
			browserAjax = &browserLog[i]
		}
	}
	if browserPage == nil || browserAjax == nil {
		t.Fatalf("missing recorded requests for browser host: %+v", browserLog)
	}
	if browserPage.Header.Get("User-Agent") != rezkaBrowserUA {
		t.Fatalf("browser page UA = %q", browserPage.Header.Get("User-Agent"))
	}
	if browserPage.Header.Get("X-Hdrezka-Android-App") != "" || browserPage.Header.Get("X-Hdrezka-Android-App-Version") != "" {
		t.Fatalf("browser host must not send APK headers: %+v", browserPage.Header)
	}
	if browserPage.Header.Get("X-Requested-With") != "" {
		t.Fatalf("browser page X-Requested-With = %q, want empty", browserPage.Header.Get("X-Requested-With"))
	}
	if strings.Contains(browserPage.Cookies, "hdmbbs=1") {
		t.Fatalf("browser host must not send APK cookies: %q", browserPage.Cookies)
	}
	if browserAjax.Header.Get("X-Requested-With") != "XMLHttpRequest" || browserAjax.Header.Get("X-Hdrezka-Android-App") != "" {
		t.Fatalf("browser ajax headers wrong: %+v", browserAjax.Header)
	}
}

var rezkaUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestRezkaLoginFlowAndRandomFavs verifies the AJAX login on 403, cookie
// persistence into the jar and the UUID v4 favs fallback.
func TestRezkaLoginFlowAndRandomFavs(t *testing.T) {
	var mu sync.Mutex
	loginCalls := 0
	var loginForm url.Values
	var loginHeaders http.Header
	var loginCookies string
	pageCookies := []string{}
	favsSeen := []string{}
	authed := func(r *http.Request) bool {
		c, err := r.Cookie("dle_user_id")
		return err == nil && c.Value == "42"
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/ajax/login/":
			_ = r.ParseForm()
			mu.Lock()
			loginCalls++
			loginForm = url.Values{}
			for k := range r.Form {
				loginForm[k] = append([]string(nil), r.Form[k]...)
			}
			loginHeaders = r.Header.Clone()
			loginCookies = r.Header.Get("Cookie")
			mu.Unlock()
			if r.Form.Get("login_name") == "user@example.test" && r.Form.Get("login_password") == "rezka-pass-1" && r.Form.Get("login_not_save") == "0" {
				http.SetCookie(w, &http.Cookie{Name: "dle_user_id", Value: "42", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "dle_password", Value: "hashed", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: "sess-1", Path: "/"})
				_, _ = io.WriteString(w, `{"success":true}`)
				return
			}
			_, _ = io.WriteString(w, `{"success":false,"message":"Введен неверный email или пароль"}`)
		case "/films/123-matrica.html":
			mu.Lock()
			pageCookies = append(pageCookies, r.Header.Get("Cookie"))
			mu.Unlock()
			if !authed(r) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `<html>Доступ только для авторизованных пользователей</html>`)
				return
			}
			_, _ = io.WriteString(w, `<div><a href="#" data-translator_id="87">Дубляж</a><script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`)
		case "/ajax/get_cdn_series/":
			if !authed(r) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"success":false,"message":"Время сессии истекло"}`)
				return
			}
			_ = r.ParseForm()
			mu.Lock()
			favsSeen = append(favsSeen, r.Form.Get("favs"))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":      encodeRezkaFixture("[1080p]https://cdn.example/rezka/1080.m3u8"),
				"subtitle": "[Русские](https://sub.example/rezka.vtt)",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         server.URL,
		AppHeadersHosts: []string{"127.0.0.1"},
		Login:           "user@example.test",
		Password:        "rezka-pass-1",
		ID:              "rezka_adapter",
		HTTP:            server.Client(),
	})
	for i := 0; i < 2; i++ {
		options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
		if err != nil || len(options) != 1 {
			t.Fatalf("SearchRequest #%d: %+v, %v", i, options, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if loginCalls != 1 {
		t.Fatalf("login calls = %d, want 1 (session cached)", loginCalls)
	}
	if loginForm.Get("login_name") != "user@example.test" || loginForm.Get("login_password") != "rezka-pass-1" || loginForm.Get("login_not_save") != "0" {
		t.Fatalf("login form = %v", loginForm)
	}
	if loginHeaders.Get("X-Hdrezka-Android-App") != "1" || loginHeaders.Get("X-Requested-With") != "XMLHttpRequest" ||
		loginHeaders.Get("Referer") != server.URL+"/" || loginHeaders.Get("Origin") != server.URL {
		t.Fatalf("login headers wrong: %+v", loginHeaders)
	}
	if !strings.Contains(loginCookies, "hdmbbs=1") {
		t.Fatalf("login request missing APK cookies: %q", loginCookies)
	}
	if len(pageCookies) < 2 || !strings.Contains(pageCookies[len(pageCookies)-1], "hdmbbs=1") ||
		!strings.Contains(pageCookies[len(pageCookies)-1], "dle_user_id=42") {
		t.Fatalf("page cookies must merge APK cookies and jar cookies: %v", pageCookies)
	}
	if len(favsSeen) != 2 {
		t.Fatalf("favs seen = %v", favsSeen)
	}
	for _, favs := range favsSeen {
		if !rezkaUUIDPattern.MatchString(favs) {
			t.Fatalf("favs = %q, want random UUID v4", favs)
		}
	}
	if favsSeen[0] == favsSeen[1] {
		t.Fatalf("favs must be random per request: %v", favsSeen)
	}
}

func TestRezkaLoginFailureDoesNotLeakPassword(t *testing.T) {
	var mu sync.Mutex
	loginCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `<html>Доступ только для авторизованных пользователей</html>`)
		case "/ajax/login/":
			mu.Lock()
			loginCalls++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"success":false,"message":"Введен неверный email или пароль"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:  server.URL,
		Login:    "user@example.test",
		Password: "wrong-pass-1",
		HTTP:     server.Client(),
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil {
		t.Fatal("wrong credentials must fail")
	}
	if !strings.Contains(err.Error(), "rezka: вход не выполнен") || !strings.Contains(err.Error(), "Введен неверный email или пароль") {
		t.Fatalf("unexpected login error: %v", err)
	}
	if strings.Contains(err.Error(), "wrong-pass-1") || strings.Contains(err.Error(), "user@example.test") {
		t.Fatalf("credentials leaked into error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if loginCalls != 1 {
		t.Fatalf("login calls = %d, want 1", loginCalls)
	}
}

func rezkaTestPageHandler(pageStatus int, pageBody string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			if pageStatus != http.StatusOK {
				w.WriteHeader(pageStatus)
			}
			_, _ = io.WriteString(w, pageBody)
		case "/ajax/get_cdn_series/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":      encodeRezkaFixture("[1080p]https://cdn.example/rezka/1080.m3u8"),
				"subtitle": "",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

const rezkaGoodPageHTML = `<div><input type="hidden" id="ctrl_favs" value="fav-1" /><a href="#" data-translator_id="87">Дубляж</a><script>initCDNSeriesEvents(123, 87, 1, 1)</script></div>`

func TestRezkaMirrorFallbackOnPortalAndIPBlock(t *testing.T) {
	// Primary serves search but a login-portal page for film pages: the adapter
	// must not parse it and must move to the mirror (remembering it).
	var mu sync.Mutex
	primaryPageHits := 0
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			mu.Lock()
			primaryPageHits++
			mu.Unlock()
			_, _ = io.WriteString(w, `<html><head><title>Вход на HDrezka</title></head><body><form action="/ajax/login/"><input name="login_name"><input name="login_password"><input name="login_not_save"></form></body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer primary.Close()
	mirror := httptest.NewServer(rezkaTestPageHandler(http.StatusOK, rezkaGoodPageHTML))
	defer mirror.Close()

	adapter := NewRezka(primary.URL, []string{mirror.URL}, "", "rezka_adapter", mirror.Client())
	if options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err != nil || len(options) != 1 {
		t.Fatalf("mirror fallback failed: %+v, %v", options, err)
	}
	if options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err != nil || len(options) != 1 {
		t.Fatalf("second SearchRequest: %+v, %v", options, err)
	}
	mu.Lock()
	hits := primaryPageHits
	mu.Unlock()
	if hits != 1 {
		t.Fatalf("primary page hits = %d, want 1 (working mirror cached)", hits)
	}

	// Primary returns HTTP 403 "Ошибка доступа (105)/(403)": fail over to mirror.
	blocked := httptest.NewServer(rezkaTestPageHandler(http.StatusForbidden, `<html><body>Ошибка доступа (105)</body></html>`))
	defer blocked.Close()
	adapter = NewRezka(blocked.URL, []string{mirror.URL}, "", "rezka_adapter", mirror.Client())
	if options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err != nil || len(options) != 1 {
		t.Fatalf("IP-block mirror fallback failed: %+v, %v", options, err)
	}

	// A single IP-blocked mirror returns the explicit error, not ErrNoMatch.
	adapter = NewRezka(blocked.URL, nil, "", "rezka_adapter", blocked.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err == nil ||
		!strings.Contains(err.Error(), "доступ ограничен по IP/VPN (403/105)") {
		t.Fatalf("IP-block error = %v", err)
	}
}

func TestRezkaLoginPortalRedirectAndSessionClassification(t *testing.T) {
	// 301/302 to hdrezka.sb login portal must be classified, not parsed.
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			http.Redirect(w, r, "https://hdrezka.sb/login/", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer redirectServer.Close()
	adapter := NewRezka(redirectServer.URL, nil, "", "rezka_adapter", redirectServer.Client())
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !strings.Contains(err.Error(), "требуется вход в аккаунт") || !strings.Contains(err.Error(), "hdrezka.sb login-портал") {
		t.Fatalf("portal redirect error = %v", err)
	}

	// Login portal served as HTTP 200 without credentials: explicit error.
	portalServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<html><head><title>Вход на HDrezka</title></head><body><form><input name="login_name"><input name="login_password"><input name="login_not_save"></form></body></html>`)
	}))
	defer portalServer.Close()
	adapter = NewRezka(portalServer.URL, nil, "", "rezka_adapter", portalServer.Client())
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !strings.Contains(err.Error(), "требуется вход в аккаунт") {
		t.Fatalf("portal page error = %v", err)
	}

	// AJAX "Время сессии истекло" without credentials: explicit session error.
	sessionServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			_, _ = io.WriteString(w, rezkaGoodPageHTML)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":false,"message":"Время сессии истекло. Обновите страницу."}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sessionServer.Close()
	adapter = NewRezka(sessionServer.URL, nil, "", "rezka_adapter", sessionServer.Client())
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !strings.Contains(err.Error(), "сессия истекла — задайте REZKA_LOGIN/REZKA_PASSWORD или REZKA_COOKIE") {
		t.Fatalf("session expired error = %v", err)
	}

	// 405 on /ajax/get_cdn_series/ is a portal marker, not "no voice track".
	portalAjax := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<a href="/films/123-matrica.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a>`)
		case "/films/123-matrica.html":
			_, _ = io.WriteString(w, rezkaGoodPageHTML)
		case "/ajax/get_cdn_series/":
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer portalAjax.Close()
	adapter = NewRezka(portalAjax.URL, nil, "", "rezka_adapter", portalAjax.Client())
	_, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !strings.Contains(err.Error(), "требуется вход в аккаунт") {
		t.Fatalf("ajax 405 error = %v", err)
	}
}

func TestRezkaJSONBoolAndMessageHelpers(t *testing.T) {
	if !rezkaJSONBool(json.RawMessage(`true`)) || !rezkaJSONBool(json.RawMessage(`"1"`)) || rezkaJSONBool(json.RawMessage(`false`)) {
		t.Fatal("rezkaJSONBool mismatch")
	}
	if got := rezkaResponseMessage([]byte(`{"success":false,"message":"Время сессии истекло"}`)); got != "Время сессии истекло" {
		t.Fatalf("rezkaResponseMessage = %q", got)
	}
	if got := rezkaResponseMessage([]byte(`{"error":"bad"}`)); got != "bad" {
		t.Fatalf("rezkaResponseMessage error field = %q", got)
	}
	uuid := randomUUIDv4()
	if !rezkaUUIDPattern.MatchString(uuid) {
		t.Fatalf("randomUUIDv4 = %q", uuid)
	}
	if randomUUIDv4() == uuid {
		t.Fatal("randomUUIDv4 must be random")
	}
}
