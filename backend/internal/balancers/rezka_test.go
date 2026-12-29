package balancers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
