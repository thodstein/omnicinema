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

// hdrezkaMeMoviePage mirrors the current hdrezka.me markup: translator anchors
// with data-translator_id, ctrl_favs, and the 9-argument initCDNMoviesEvents
// call (extra is_fullmode flag) whose player JSON carries plain-text streams
// with an HTML-wrapped "1080p Ultra" premium label and " or "-separated
// HLS/MP4 variants.
const hdrezkaMeMoviePage = `<html><body>
<input type="hidden" id="ctrl_favs" value="26e58026-f946-420a-b214-62fb37bb1cae" />
<ul>
<li><a title="Дубляж" class="b-translator__items" data-id="981" data-translator_id="56" data-camrip="0" data-ads="0" data-director="0">Дубляж</a></li>
<li><a title="Octopus" class="b-translator__items" data-id="981" data-translator_id="316" data-camrip="0" data-ads="0" data-director="0">Octopus</a></li>
</ul>
<script>sof.tv.initCDNMoviesEvents(981, 56, 0, 0, 0, 'hdrezka.me', false, true, {"id":"cdnplayer","streams":"[360p]https:\/\/stream.voidboost.one\/aaa:2027010217:xyz\/3\/5\/0\/1\/2\/2\/re0yu.mp4:hls:manifest.m3u8 or https:\/\/stream.voidboost.one\/aaa:2027010217:xyz\/3\/5\/0\/1\/2\/2\/re0yu.mp4,[<span class=\"pjs-prem-quality\">1080p Ultra<img src=\"https:\/\/static.hdrezka.ac\/images\/prem-icon.svg\" alt=\"\"><\/span>]https:\/\/stream.voidboost.one\/bbb:2027010217:xyz\/1\/5\/3\/6\/4\/2\/4\/zrkms.mp4:hls:manifest.m3u8 or https:\/\/stream.voidboost.one\/bbb:2027010217:xyz\/1\/5\/3\/6\/4\/2\/4\/zrkms.mp4","default_quality":"480p","subtitle":"[Русский](https:\/\/static.voidboost.com\/subs\/sub.vtt)","subtitle_lns":{"Русский":"ru"},"geo_ip":"1.2.3.4","geo_iso":"md"});
</script></body></html>`

func TestRezkaHdrezkaMePageConfigFallbackAndPlainStreams(t *testing.T) {
	var lastForm map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div class="b-search__live_section"><ul class="b-search__section_list"><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, hdrezkaMeMoviePage)
		case "/ajax/get_cdn_series/":
			_ = r.ParseForm()
			lastForm = map[string]string{}
			for k := range r.Form {
				lastForm[k] = r.Form.Get(k)
			}
			// AJAX fails; the adapter must fall back to the page initCDN config.
			_, _ = io.WriteString(w, `{"success":false,"message":"Ошибка #1"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2: %+v", len(options), options)
	}
	if lastForm["action"] != "get_movie" || lastForm["id"] != "981" || lastForm["translator_id"] != "56" || lastForm["favs"] != "26e58026-f946-420a-b214-62fb37bb1cae" {
		t.Fatalf("get_movie form mismatch: %+v", lastForm)
	}
	low := options[0]
	if low.Quality != "SD" || low.PlayURL != "https://stream.voidboost.one/aaa:2027010217:xyz/3/5/0/1/2/2/re0yu.mp4" || low.SourceType != "mp4" {
		t.Fatalf("unexpected 360p option: %+v", low)
	}
	if len(low.FallbackURLs) != 1 || low.FallbackURLs[0] != "https://stream.voidboost.one/aaa:2027010217:xyz/3/5/0/1/2/2/re0yu.mp4:hls:manifest.m3u8" {
		t.Fatalf("360p fallbacks = %v", low.FallbackURLs)
	}
	if low.VoiceStudio == nil || *low.VoiceStudio != "Дубляж" || !low.HasRUSubs {
		t.Fatalf("voice/subs mismatch: %+v", low)
	}
	ultra := options[1]
	if ultra.Quality != "1080p" || ultra.PlayURL != "https://stream.voidboost.one/bbb:2027010217:xyz/1/5/3/6/4/2/4/zrkms.mp4" {
		t.Fatalf("unexpected 1080p Ultra option: %+v", ultra)
	}
	if len(ultra.FallbackURLs) != 1 || ultra.FallbackURLs[0] != "https://stream.voidboost.one/bbb:2027010217:xyz/1/5/3/6/4/2/4/zrkms.mp4:hls:manifest.m3u8" {
		t.Fatalf("Ultra fallbacks = %v", ultra.FallbackURLs)
	}
	if !strings.Contains(ultra.SourceID, ":1080p:1080p-ultra") {
		t.Fatalf("Ultra source id = %q, want quality slug 1080p-ultra", ultra.SourceID)
	}
}

func TestRezkaPageConfigFallbackOnlyForDefaultTranslator(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, hdrezkaMeMoviePage)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":false,"message":"Ошибка #1"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, PreferredStudio: "Octopus",
	}); err == nil || !strings.Contains(err.Error(), "Ошибка #1") {
		t.Fatalf("non-default translator must not use the page config: err = %v", err)
	}
	// The default translator (56) still resolves through the page config.
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil || len(options) != 2 {
		t.Fatalf("default translator fallback = %+v, %v", options, err)
	}
}

func TestRezkaSeriesInitArgsEpisodeAndPlainAjaxStreams(t *testing.T) {
	var lastForm map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/series/fantasy/45-igra-prestolov-2011-latest.html"><span class="enty">Игра престолов</span> (Game of Thrones, 2011)</a></li></ul></div>`)
		case "/series/fantasy/45-igra-prestolov-2011-latest.html":
			_, _ = io.WriteString(w, `<html><body><input type="hidden" id="ctrl_favs" value="fav-2" />
<a title="Дубляж" class="b-translator__items" data-id="45" data-translator_id="1">Дубляж</a>
<script>sof.tv.initCDNSeriesEvents(45, 1, 1, 4, false, 'hdrezka.me', false, false, {"streams":"[720p]https:\/\/stream.voidboost.one\/ccc:2027010217:xyz\/3\/5\/0\/1\/2\/2\/mknet.mp4:hls:manifest.m3u8 or https:\/\/stream.voidboost.one\/ccc:2027010217:xyz\/3\/5\/0\/1\/2\/2\/mknet.mp4","subtitle":false});</script>
</body></html>`)
		case "/ajax/get_cdn_series/":
			_ = r.ParseForm()
			lastForm = map[string]string{}
			for k := range r.Form {
				lastForm[k] = r.Form.Get(k)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":  true,
				"quality":  "720p",
				"url":      "[720p]https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4:hls:manifest.m3u8 or https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4",
				"subtitle": "[Русский](https://static.voidboost.com/subs/s1e4.vtt)",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Игра престолов", Year: 2011})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if lastForm["action"] != "get_stream" || lastForm["season"] != "1" || lastForm["episode"] != "4" || lastForm["translator_id"] != "1" || lastForm["favs"] != "fav-2" {
		t.Fatalf("get_stream form mismatch: %+v", lastForm)
	}
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1: %+v", len(options), options)
	}
	opt := options[0]
	if opt.Quality != "720p" || opt.PlayURL != "https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4" || opt.SourceType != "mp4" {
		t.Fatalf("unexpected episode option: %+v", opt)
	}
	if len(opt.FallbackURLs) != 1 || opt.FallbackURLs[0] != "https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4:hls:manifest.m3u8" {
		t.Fatalf("episode fallbacks = %v", opt.FallbackURLs)
	}
	if !opt.HasRUSubs || !strings.Contains(opt.SourceID, ":s1:e4") || !strings.Contains(opt.Title, "сезон 1, серия 4") {
		t.Fatalf("episode metadata mismatch: %+v", opt)
	}
}

func TestRezkaParseInitCallAndPlainLinkParsing(t *testing.T) {
	movieCall, ok := parseRezkaInitCall(hdrezkaMeMoviePage)
	if !ok || movieCall.Script != "Movies" || len(movieCall.Args) != 8 {
		t.Fatalf("movie init call = %+v (ok=%v), want Movies with 8 args", movieCall, ok)
	}
	if movieCall.Args[0] != "981" || movieCall.Args[1] != "56" || movieCall.Args[7] != "true" {
		t.Fatalf("movie init args = %v", movieCall.Args)
	}
	if movieCall.Streams == "" || !strings.Contains(movieCall.Subtitle, ".vtt") {
		t.Fatalf("movie init config incomplete: %+v", movieCall)
	}
	links := parseRezkaLinks(movieCall.streamsText())
	if len(links) != 2 {
		t.Fatalf("links = %d, want 2: %+v", len(links), links)
	}
	if links[0].quality != "SD" || links[0].label != "360p" || !strings.HasSuffix(links[0].url, "/re0yu.mp4") || len(links[0].fallbacks) != 1 {
		t.Fatalf("360p link = %+v", links[0])
	}
	if links[1].quality != "1080p" || links[1].label != "1080p Ultra" || !strings.HasSuffix(links[1].url, "/zrkms.mp4") || len(links[1].fallbacks) != 1 {
		t.Fatalf("1080p Ultra link = %+v", links[1])
	}

	seriesCall, ok := parseRezkaInitCall(`<script>sof.tv.initCDNSeriesEvents(45, 1, 1, 4, false, 'hdrezka.me', false, false, {"url":false});</script>`)
	if !ok || seriesCall.Script != "Series" || len(seriesCall.Args) != 8 {
		t.Fatalf("series init call = %+v (ok=%v), want Series with 8 args", seriesCall, ok)
	}
	episodes := initCallEpisode(seriesCall)
	if len(episodes) != 1 || episodes[0].Season != 1 || episodes[0].Episode != 4 {
		t.Fatalf("initCallEpisode = %+v", episodes)
	}

	legacy := parseRezkaLinks(`[1080p]https://legacy.example/1080.mp4,[720p]https://legacy.example/720.mp4`)
	if len(legacy) != 2 || legacy[0].url != "https://legacy.example/1080.mp4" || legacy[0].quality != "1080p" {
		t.Fatalf("legacy links = %+v", legacy)
	}
}

// The live rezka.fi / hdrezka.me AJAX answer repeats the very same file URL
// under every quality label ([360p] … [1080p Ultra]); the adapter collapses
// them into one option that keeps the highest label and merges the mirrors.
func TestRezkaRepeatedFileKeepsBestQualityLabel(t *testing.T) {
	decoded := `[360p]https://voidslam.org/tok/file.mp4:hls:manifest.m3u8 or https://stream.voidboost.one/tok/file.mp4:hls:manifest.m3u8 or https://voidslam.org/tok/file.mp4 or https://stream.voidboost.one/tok/file.mp4,` +
		`[480p]https://voidslam.org/tok/file.mp4:hls:manifest.m3u8 or https://voidslam.org/tok/file.mp4,` +
		`[720p]https://voidslam.org/tok/file.mp4:hls:manifest.m3u8 or https://voidslam.org/tok/file.mp4,` +
		`[1080p]https://voidslam.org/tok/file.mp4:hls:manifest.m3u8 or https://voidslam.org/tok/file.mp4,` +
		`[<span class="pjs-prem-quality">1080p Ultra<img src="https://static.hdrezka.ac/images/prem-icon.svg" alt=""></span>]https://voidslam.org/tok/file.mp4:hls:manifest.m3u8 or https://voidslam.org/tok/file.mp4`
	links := parseRezkaLinks(decoded)
	if len(links) != 1 {
		t.Fatalf("links = %d, want 1 collapsed option: %+v", len(links), links)
	}
	link := links[0]
	if link.label != "1080p Ultra" || link.quality != "1080p" || link.url != "https://voidslam.org/tok/file.mp4" {
		t.Fatalf("best label mismatch: %+v", link)
	}
	if len(link.fallbacks) != 3 {
		t.Fatalf("fallbacks = %v, want 3 unique mirror URLs", link.fallbacks)
	}
	// A 4K label outranks 1080p Ultra for the same file; 2K maps to 1080p.
	with4k := parseRezkaLinks(`[<span class="pjs-prem-quality">1080p Ultra</span>]https://voidslam.org/tok/file2.mp4,` +
		`[4K]https://voidslam.org/tok/file2.mp4,[2K]https://voidslam.org/tok/file2.mp4`)
	if len(with4k) != 1 || with4k[0].quality != "4K" || with4k[0].label != "4K" {
		t.Fatalf("4K winner = %+v", with4k)
	}
	if got := normalizeQuality("2K"); got != "1080p" {
		t.Fatalf("normalizeQuality(2K) = %q, want 1080p", got)
	}
}

func TestRezkaTranslatorFlagsEchoedInForm(t *testing.T) {
	page := `<html><body><input type="hidden" id="ctrl_favs" value="fav-3" />
<ul id="translators-list" class="b-translators__list">
<li title="Дубляж" class="b-translator__item active" data-id="981" data-translator_id="56" data-camrip="0" data-ads="0" data-director="0">Дубляж</li>
<li title="CamRip" class="b-translator__item" data-id="981" data-translator_id="58" data-camrip="1" data-ads="1" data-director="0">CamRip</li>
</ul>
<script>sof.tv.initCDNMoviesEvents(981, 56, 0, 0, 0, 'rezka.fi', true, false, {"streams":"[1080p]https://voidslam.org/tok/m.mp4"});
</script></body></html>`

	translators := parseRezkaTranslators(page)
	if len(translators) != 2 {
		t.Fatalf("translators = %+v, want 2", translators)
	}
	if translators[0].ID != "56" || translators[0].Camrip != "0" || translators[0].Director != "0" {
		t.Fatalf("default translator flags = %+v", translators[0])
	}
	if translators[1].ID != "58" || translators[1].Camrip != "1" || translators[1].Ads != "1" || translators[1].Director != "0" {
		t.Fatalf("camrip translator flags = %+v", translators[1])
	}

	var lastForm map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, page)
		case "/ajax/get_cdn_series/":
			_ = r.ParseForm()
			lastForm = map[string]string{}
			for k := range r.Form {
				lastForm[k] = r.Form.Get(k)
			}
			_, _ = io.WriteString(w, `{"success":true,"url":"[1080p]https://voidslam.org/tok/m.mp4"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, PreferredStudio: "CamRip",
	})
	if err != nil || len(options) != 1 {
		t.Fatalf("SearchRequest = %+v, %v", options, err)
	}
	if lastForm["translator_id"] != "58" || lastForm["is_camrip"] != "1" || lastForm["is_ads"] != "1" || lastForm["is_director"] != "0" {
		t.Fatalf("get_movie form must echo translator flags: %+v", lastForm)
	}
}

func TestRezkaPremiumLockDetectionAndNoMatch(t *testing.T) {
	cases := []struct {
		name string
		page string
		want bool
	}{
		{"premium catalog page", `<html><head><title>HDrezka Premium — эксклюзивная озвучка от HDrezka Studio</title></head><body></body></html>`, true},
		{"movie overlay visible", `<html><body><div id="cdnplayer-container"><div id="b-post__prem_holder" style="display: block; position: absolute; top: 0;">Перейти на Premium</div></div></body></html>`, true},
		{"style before id", `<html><body><div style="display: block;" id="b-post__prem_holder">Перейти на Premium</div></body></html>`, true},
		{"single quotes", `<html><body><div id='b-post__prem_holder' style='display:block'>Перейти на Premium</div></body></html>`, true},
		{"movie overlay hidden", `<html><body><div id="b-post__prem_holder" style="display: none;"></div></body></html>`, false},
		{"hidden before id", `<html><body><div style="display:none" id="b-post__prem_holder"></div></body></html>`, false},
		{"hidden attribute", `<html><body><div id="b-post__prem_holder" hidden style="display: block"></div></body></html>`, false},
		{"hidden attribute last before gt", `<html><body><div id="b-post__prem_holder" hidden></div></body></html>`, false},
		{"visibility hidden", `<html><body><div id="b-post__prem_holder" style="visibility: hidden"></div></body></html>`, false},
		{"class with overlay", `<html><body><div class="prem b-post__prem_holder" style="display: block"></div></body></html>`, true},
		{"inside script only", `<html><body><script>var tpl = '<div id="b-post__prem_holder" style="display: block">';</script></body></html>`, false},
		{"inside style only", `<html><body><style>.b-post__prem_holder { color: red }</style><div>ok</div></body></html>`, false},
		{"inside comment only", `<html><body><!-- <div id="b-post__prem_holder" style="display: block"> --></body></html>`, false},
		{"data attribute mention", `<html><body><div data-target="#b-post__prem_holder">x</div></body></html>`, false},
		{"plain text mention", `<html><body><p>b-post__prem_holder</p></body></html>`, false},
		{"regular title page", `<html><head><title>Смотреть фильм Матрица онлайн</title></head><body><input id="ctrl_favs" value="x"></body></html>`, false},
		{"empty", ``, false},
	}
	for _, tc := range cases {
		if got := isRezkaPremiumLocked(tc.page); got != tc.want {
			t.Fatalf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}

	premiumPage := `<html><head><title>HDrezka Premium — эксклюзивная озвучка от HDrezka Studio и Кубик в Кубе</title></head><body>Оформить Premium</body></html>`
	overlayMovie := `<html><body><div id="b-post__prem_holder" style="display: block;">Перейти на Premium и смотреть</div></body></html>`
	for name, page := range map[string]string{"premium page": premiumPage, "overlay page": overlayMovie} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/engine/ajax/search.php":
				_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
			case "/films/fiction/981-matrica-1999-latest.html":
				_, _ = io.WriteString(w, page)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
		_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
		server.Close()
		if err == nil {
			t.Fatalf("%s: premium title must not produce streams", name)
		}
		if !errors.Is(err, streams.ErrNoMatch) || !strings.Contains(err.Error(), "HDrezka Premium") {
			t.Fatalf("%s: err = %v, want ErrNoMatch with HDrezka Premium reason", name, err)
		}
	}
}

// A page that carries the premium overlay only in a hidden form (Premium
// account or a free title) must still resolve its streams.
func TestRezkaHiddenPremiumOverlayStillResolves(t *testing.T) {
	page := strings.Replace(hdrezkaMeMoviePage, `<ul>`,
		`<div id="b-post__prem_holder" style="display: none;"></div><ul>`, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, page)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":true,"url":"[1080p]https://stream.voidboost.one/bbb:2027010217:xyz/1/5/3/6/4/2/4/zrkms.mp4"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil || len(options) != 1 || options[0].Quality != "1080p" {
		t.Fatalf("hidden overlay must not block streams: options=%+v err=%v", options, err)
	}
}

// The page player config is rendered for the page's default translator only:
// when that translator is unknown the config must not be served for another
// (preferred) voice.
func TestRezkaPageConfigFallbackRequiresKnownDefaultTranslator(t *testing.T) {
	page := `<html><body><input type="hidden" id="ctrl_favs" value="fav-4" />
<a title="Дубляж" class="b-translator__item" data-translator_id="56">Дубляж</a>
<a title="Octopus" class="b-translator__item" data-translator_id="316">Octopus</a>
<script>sof.tv.initCDNMoviesEvents(981, abc, 0, 0, 0, 'hdrezka.me', false, true, {"streams":"[720p]https://stream.voidboost.one/eee:2027010217:xyz/3/5/0/1/2/2/mknet.mp4"});</script>
</body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, page)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":false,"message":"Ошибка #1"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, PreferredStudio: "Octopus",
	}); err == nil || !strings.Contains(err.Error(), "Ошибка #1") {
		t.Fatalf("unknown default translator must not fall back to page config: err=%v", err)
	}
}

func TestRezka4KSourceIDHasNoDuplicateSlug(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, hdrezkaMeMoviePage)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":true,"url":"[360p]https://voidslam.org/tok/f.mp4,[4K]https://voidslam.org/tok/f.mp4"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezka(server.URL, nil, "", "rezka_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil || len(options) != 1 || options[0].Quality != "4K" {
		t.Fatalf("4K options = %+v err=%v", options, err)
	}
	if strings.HasSuffix(options[0].SourceID, ":4k") || !strings.HasSuffix(options[0].SourceID, ":4K") {
		t.Fatalf("4K source_id = %q, want plain :4K suffix without duplicate 4k slug", options[0].SourceID)
	}
}

type rezkaWorkerMovieStub struct {
	server *httptest.Server
	mu     sync.Mutex
	paths  []string
}

func (s *rezkaWorkerMovieStub) recordPath(path string) {
	s.mu.Lock()
	s.paths = append(s.paths, path)
	s.mu.Unlock()
}

func (s *rezkaWorkerMovieStub) snapshotPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

func (s *rezkaWorkerMovieStub) resetPaths() {
	s.mu.Lock()
	s.paths = nil
	s.mu.Unlock()
}

func newRezkaWorkerMovieStub(t *testing.T) *rezkaWorkerMovieStub {
	t.Helper()
	stub := &rezkaWorkerMovieStub{}
	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://metrpiva.com/" {
			t.Errorf("worker Referer = %q", r.Header.Get("Referer"))
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("worker Accept = %q", r.Header.Get("Accept"))
		}
		stub.recordPath(r.URL.RequestURI())
		switch r.URL.Path {
		case "/search":
			if r.URL.Query().Get("q") != "Матрица" {
				t.Errorf("search q = %q", r.URL.Query().Get("q"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"films": []map[string]any{
				{"filmId": 999, "nameRu": "Матрица: Перезагрузка", "nameEn": "The Matrix Reloaded", "year": "2003"},
				{"filmId": 301, "nameRu": "Матрица", "nameEn": "The Matrix", "year": "1999"},
			}})
		case "/info":
			if r.URL.Query().Get("id") != "301" {
				t.Errorf("info id = %q", r.URL.Query().Get("id"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators":       []map[string]any{{"id": "56", "name": "Дубляж"}, {"id": "337", "name": "РТР"}},
				"defaultTranslator": "56",
				"hasSeasons":        false,
			})
		case "/movie-stream":
			if r.URL.Query().Get("id") != "301" {
				t.Errorf("movie-stream id = %q", r.URL.Query().Get("id"))
			}
			if r.URL.Query().Get("translator_id") != "56" {
				// The upstream video balancer intermittently rejects voice
				// tracks; the adapter probes them in parallel and falls back.
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":  "STREAM_FETCH_FAIL",
					"error": "Не удалось получить видео-поток",
				})
				return
			}
			stream := `[360p]https://voidslam.org/t/360.mp4:hls:manifest.m3u8 or https://voidslam.org/t/360.mp4,` +
				`[720p]https://voidslam.org/t/720.mp4:hls:manifest.m3u8 or https://voidslam.org/t/720.mp4,` +
				`[1080p]https://voidslam.org/t/1080.mp4:hls:manifest.m3u8 or https://voidslam.org/t/1080.mp4,` +
				`[<span class="pjs-prem-quality">1080p Ultra</span>]https://voidslam.org/stub/ultra.mp4,` +
				`[2K]https://voidslam.org/stub/2k.mp4,` +
				`[4K]https://voidslam.org/stub/4k.mp4`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream":     stream,
				"subtitle":   "[Русский](https://static.example/s.vtt)",
				"thumbnails": "/t/thumb",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	return stub
}

func TestRezkaWorkerResolvesMovieWithoutAccount(t *testing.T) {
	stub := newRezkaWorkerMovieStub(t)
	defer stub.server.Close()
	// Direct site: premium-locked page (the worker must win before it).
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, `<html><head><title>Смотреть фильм Матрица онлайн</title></head><body><div id="b-post__prem_holder" style="display: block">Перейти на Premium</div></body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer site.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         site.URL,
		WorkerBaseURL:   stub.server.URL,
		WorkerKPBaseURL: stub.server.URL,
		WorkerReferer:   "https://metrpiva.com/",
		ID:              "rezka_adapter",
		HTTP:            stub.server.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3 (360p/720p/1080p, premium tiers dropped): %+v", len(options), options)
	}
	var q1080 *streams.StreamOption
	for i := range options {
		if options[i].Quality == "1080p" {
			q1080 = &options[i]
		}
	}
	if q1080 == nil {
		t.Fatalf("no 1080p option: %+v", options)
	}
	if q1080.PlayURL != "https://voidslam.org/t/1080.mp4:hls:manifest.m3u8" {
		t.Fatalf("1080p play_url = %q, want HLS master", q1080.PlayURL)
	}
	if len(q1080.FallbackURLs) != 1 || q1080.FallbackURLs[0] != "https://voidslam.org/t/1080.mp4" {
		t.Fatalf("1080p fallbacks = %v", q1080.FallbackURLs)
	}
	if q1080.ProviderName != "rezka_adapter" || q1080.Title != "Матрица" || q1080.VoiceStudio == nil || *q1080.VoiceStudio != "Дубляж" || !q1080.HasRUSubs {
		t.Fatalf("meta mismatch: %+v", q1080)
	}
	if !strings.Contains(q1080.SourceID, ":worker:301:56:1080p") {
		t.Fatalf("source_id = %q", q1080.SourceID)
	}
	for _, opt := range options {
		if opt.Quality == "4K" || strings.Contains(strings.ToLower(opt.SourceID), "ultra") || strings.Contains(strings.ToLower(opt.PlayURL), "stub") {
			t.Fatalf("premium tier leaked: %+v", opt)
		}
	}
	paths := stub.snapshotPaths()
	if len(paths) < 3 || !strings.HasPrefix(paths[0], "/search?q=") {
		t.Fatalf("worker requests = %v, want search -> info -> movie-stream", paths)
	}
	sawDefaultTranslator := false
	for _, path := range paths {
		if strings.Contains(path, "/movie-stream?") && strings.Contains(path, "translator_id=56") {
			sawDefaultTranslator = true
		}
	}
	if !sawDefaultTranslator {
		t.Fatalf("worker requests = %v, want a movie-stream probe for the default translator 56", paths)
	}

	// A KP id in the request skips the kp-worker search entirely.
	stub.resetPaths()
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, KPID: 301})
	if err != nil || len(options) != 3 {
		t.Fatalf("KPID resolve = %+v, %v", options, err)
	}
	for _, path := range stub.snapshotPaths() {
		if strings.HasPrefix(path, "/search?") {
			t.Fatalf("kp search must be skipped when kp_id is provided: %v", stub.snapshotPaths())
		}
	}
}

func TestRezkaWorkerSeriesEpisodeSelection(t *testing.T) {
	var episodeQueries []string
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators":       []map[string]any{{"id": "111", "name": "HDrezka Studio"}, {"id": "56", "name": "Дубляж"}},
				"defaultTranslator": "111",
				"hasSeasons":        true,
			})
		case "/episodes":
			if r.URL.Query().Get("id") != "464963" {
				t.Errorf("episodes id = %q", r.URL.Query().Get("id"))
			}
			if r.URL.Query().Get("translator_id") != "111" {
				// The parallel probe of the second voice track fails upstream.
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":  "SEASONS_EPISODES_FETCH_FAIL",
					"error": "Не удалось получить список серий",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"seasons": []map[string]any{{"id": 1, "name": "Сезон 1"}, {"id": 2, "name": "Сезон 2"}},
				"episodes": map[string]any{
					"1": []map[string]any{{"id": 1, "title": "Серия 1"}, {"id": 2, "title": "Серия 2"}},
					"2": []map[string]any{{"id": 1, "title": "Серия 1"}, {"id": 3, "title": "Серия 3"}},
				},
			})
		case "/episode-stream":
			episodeQueries = append(episodeQueries, r.URL.RawQuery)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream":   `[720p]https://voidslam.org/t/e.mp4:hls:manifest.m3u8 or https://voidslam.org/t/e.mp4`,
				"subtitle": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Игра престолов", KPID: 464963, Season: 2, Episode: 3,
	})
	if err != nil || len(options) != 1 {
		t.Fatalf("series resolve = %+v, %v", options, err)
	}
	opt := options[0]
	if opt.Quality != "720p" || !strings.Contains(opt.Title, "сезон 2, серия 3") || !strings.Contains(opt.SourceID, ":s2:e3") {
		t.Fatalf("episode option mismatch: %+v", opt)
	}
	if opt.PlayURL != "https://voidslam.org/t/e.mp4:hls:manifest.m3u8" || len(opt.FallbackURLs) != 1 {
		t.Fatalf("episode urls mismatch: %+v", opt)
	}
	if len(episodeQueries) == 0 || !strings.Contains(episodeQueries[0], "s=2&e=3") {
		t.Fatalf("episode-stream queries = %v, want s=2&e=3", episodeQueries)
	}

	// Without season/episode the first season and its first episode are used.
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Игра престолов", KPID: 464963})
	if err != nil || len(options) != 1 {
		t.Fatalf("default episode resolve = %+v, %v", options, err)
	}
	if !strings.Contains(options[0].Title, "сезон 1, серия 1") || !strings.Contains(episodeQueries[len(episodeQueries)-1], "s=1&e=1") {
		t.Fatalf("default episode = %+v queries=%v", options[0], episodeQueries)
	}
	if options[0].HasRUSubs {
		t.Fatalf("subtitle=false must not mark RU subs: %+v", options[0])
	}
}

func TestRezkaWorkerFailureFallsBackToDirectSite(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"code":"FILM_INFO_FETCH_FAIL","error":"Не удалось получить информацию о фильме"}`)
	}))
	defer worker.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, hdrezkaMeMoviePage)
		case "/ajax/get_cdn_series/":
			_, _ = io.WriteString(w, `{"success":true,"url":"[720p]https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4:hls:manifest.m3u8 or https://stream.voidboost.one/ccc:2027010217:xyz/3/5/0/1/2/2/mknet.mp4"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:       server.URL,
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          server.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err != nil || len(options) != 1 || options[0].Quality != "720p" {
		t.Fatalf("direct fallback = %+v, %v", options, err)
	}
	if options[0].ProviderName != "rezka_adapter" || !strings.Contains(options[0].PlayURL, "mknet.mp4") {
		t.Fatalf("unexpected direct option: %+v", options[0])
	}
	if strings.Contains(options[0].SourceID, ":worker:") {
		t.Fatalf("direct option must keep the site source id: %q", options[0].SourceID)
	}
}

func TestRezkaWorkerFailureKeepsPremiumReasonOnLockedSite(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer worker.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/engine/ajax/search.php":
			_, _ = io.WriteString(w, `<div><ul><li><a href="`+serverURL(r)+`/films/fiction/981-matrica-1999-latest.html"><span class="enty">Матрица</span> (The Matrix, 1999)</a></li></ul></div>`)
		case "/films/fiction/981-matrica-1999-latest.html":
			_, _ = io.WriteString(w, `<html><head><title>Смотреть фильм Матрица онлайн</title></head><body><div id="b-post__prem_holder" style="display: block">Перейти на Premium</div></body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer site.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         site.URL,
		WorkerBaseURL:   worker.URL,
		WorkerKPBaseURL: worker.URL,
		WorkerReferer:   "https://metrpiva.com/",
		ID:              "rezka_adapter",
		HTTP:            worker.Client(),
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999})
	if err == nil || !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
	if !strings.Contains(err.Error(), "HDrezka Premium") || !strings.Contains(err.Error(), "прокси") {
		t.Fatalf("err = %v, want premium reason and proxy failure", err)
	}
}

func TestRezkaWorkerNoKPMatchIsNoMatch(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"films": []any{}})
		default:
			t.Errorf("unexpected worker request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL:   worker.URL,
		WorkerKPBaseURL: worker.URL,
		WorkerReferer:   "https://metrpiva.com/",
		ID:              "rezka_adapter",
		HTTP:            worker.Client(),
	})
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Несуществующий фильм"})
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch", err)
	}
	// An empty request is a no-match as well.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{}); !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("empty request err = %v, want ErrNoMatch", err)
	}
}

func TestRezkaWorkerChainSurvivesResolveDeadlineAndWarmsCache(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	release := make(chan struct{})
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/info":
			<-release
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators":       []map[string]any{{"id": "56", "name": "Дубляж"}},
				"defaultTranslator": "56",
				"hasSeasons":        false,
			})
		case "/movie-stream":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream": `[1080p]https://voidslam.org/t/1080.mp4:hls:manifest.m3u8 or https://voidslam.org/t/1080.mp4`,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	req := streams.ResolveRequest{Title: "Матрица", Year: 1999, KPID: 301}

	// The resolver deadline cuts the first caller off mid-chain.
	deadlineCtx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := adapter.SearchRequest(deadlineCtx, req); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline err = %v, want DeadlineExceeded", err)
	}

	// A second caller joins the still-running chain (singleflight) instead of
	// starting another worker round-trip.
	type outcome struct {
		options []streams.StreamOption
		err     error
	}
	second := make(chan outcome, 1)
	go func() {
		options, err := adapter.SearchRequest(context.Background(), req)
		second <- outcome{options: options, err: err}
	}()
	time.Sleep(30 * time.Millisecond)
	close(release)
	result := <-second
	if result.err != nil || len(result.options) != 1 || result.options[0].Quality != "1080p" {
		t.Fatalf("joined caller = %+v, %v", result.options, result.err)
	}
	if result.options[0].PlayURL != "https://voidslam.org/t/1080.mp4:hls:manifest.m3u8" {
		t.Fatalf("play_url = %q, want HLS master", result.options[0].PlayURL)
	}

	// A third call is served entirely from the options cache.
	cached, err := adapter.SearchRequest(context.Background(), req)
	if err != nil || len(cached) != 1 || cached[0].SourceID != result.options[0].SourceID {
		t.Fatalf("cached resolve = %+v, %v", cached, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["/info"] != 1 || counts["/movie-stream"] != 1 {
		t.Fatalf("worker calls = %v, want one /info and one /movie-stream", counts)
	}
}

func TestRezkaWorkerCachesTranslatorsAndEpisodesAcrossEpisodes(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	var episodeQueries []string
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators":       []map[string]any{{"id": "111", "name": "HDrezka Studio"}},
				"defaultTranslator": "111",
				"hasSeasons":        true,
			})
		case "/episodes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"seasons": []map[string]any{{"id": 1, "name": "Сезон 1"}},
				"episodes": map[string]any{
					"1": []map[string]any{
						{"id": 1, "title": "Серия 1"},
						{"id": 2, "title": "Серия 2"},
					},
				},
			})
		case "/episode-stream":
			mu.Lock()
			episodeQueries = append(episodeQueries, r.URL.RawQuery)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream": `[720p]https://voidslam.org/t/ep.mp4:hls:manifest.m3u8 or https://voidslam.org/t/ep.mp4`,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	for _, episode := range []int{1, 2} {
		options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
			Title: "Игра престолов", KPID: 464963, Season: 1, Episode: episode,
		})
		if err != nil || len(options) != 1 {
			t.Fatalf("episode %d resolve = %+v, %v", episode, options, err)
		}
		if !strings.Contains(options[0].SourceID, fmt.Sprintf(":s1:e%d", episode)) {
			t.Fatalf("episode %d source_id = %q", episode, options[0].SourceID)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["/info"] != 1 || counts["/episodes"] != 1 || counts["/episode-stream"] != 2 {
		t.Fatalf("worker calls = %v, want /info=1 /episodes=1 /episode-stream=2", counts)
	}
	if len(episodeQueries) != 2 || !strings.Contains(episodeQueries[0], "e=1") || !strings.Contains(episodeQueries[1], "e=2") {
		t.Fatalf("episode-stream queries = %v", episodeQueries)
	}
}

// TestRezkaWorkerFailureIsNotCachedAndRetries verifies a failed chain is never
// cached: the next resolve starts a new worker round-trip and succeeds.
func TestRezkaWorkerFailureIsNotCachedAndRetries(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	fail := true
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		failNow := fail
		mu.Unlock()
		switch r.URL.Path {
		case "/info":
			if failNow {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"code":"FILM_INFO_FETCH_FAIL","error":"Не удалось получить информацию о фильме"}`)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators":       []map[string]any{{"id": "56", "name": "Дубляж"}},
				"defaultTranslator": "56",
				"hasSeasons":        false,
			})
		case "/movie-stream":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream": `[720p]https://voidslam.org/t/720.mp4:hls:manifest.m3u8 or https://voidslam.org/t/720.mp4`,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	req := streams.ResolveRequest{Title: "Матрица", Year: 1999, KPID: 301}
	if _, err := adapter.SearchRequest(context.Background(), req); err == nil {
		t.Fatal("expected worker failure")
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	options, err := adapter.SearchRequest(context.Background(), req)
	if err != nil || len(options) != 1 || options[0].Quality != "720p" {
		t.Fatalf("retry after failure = %+v, %v", options, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls < 3 {
		t.Fatalf("worker calls = %d, want failed /info + retry /info + /movie-stream", calls)
	}
}

func TestRezkaWorkerFallsBackToNextTranslator(t *testing.T) {
	var mu sync.Mutex
	requested := map[string]int{}
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"translators": []map[string]any{
					{"id": "56", "name": "Дубляж"},
					{"id": "337", "name": "РТР"},
					{"id": "412", "name": "DDV"},
				},
				"defaultTranslator": "56",
				"hasSeasons":        false,
			})
		case "/movie-stream":
			translator := r.URL.Query().Get("translator_id")
			mu.Lock()
			requested[translator]++
			mu.Unlock()
			if translator != "337" {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":  "STREAM_FETCH_FAIL",
					"error": "Не удалось получить видео-поток",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stream": `[1080p]https://voidslam.org/t/1080.mp4:hls:manifest.m3u8 or https://voidslam.org/t/1080.mp4`,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	adapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999, KPID: 301})
	if err != nil || len(options) != 1 {
		t.Fatalf("fallback resolve = %+v, %v", options, err)
	}
	opt := options[0]
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "РТР" {
		t.Fatalf("voice studio = %v, want РТР (the default Дубляж track failed upstream)", opt.VoiceStudio)
	}
	if !strings.Contains(opt.SourceID, ":worker:301:337:1080p") {
		t.Fatalf("source_id = %q, want the working translator 337", opt.SourceID)
	}
	// Requesting a preferred studio keeps that voice track in the result.
	preferredAdapter := NewRezkaWithOptions(RezkaOptions{
		WorkerBaseURL: worker.URL,
		WorkerReferer: "https://metrpiva.com/",
		ID:            "rezka_adapter",
		HTTP:          worker.Client(),
	})
	options, err = preferredAdapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Матрица", Year: 1999, KPID: 301, PreferredStudio: "РТР",
	})
	if err != nil || len(options) != 1 || options[0].VoiceStudio == nil || *options[0].VoiceStudio != "РТР" {
		t.Fatalf("preferred resolve = %+v, %v", options, err)
	}
}
