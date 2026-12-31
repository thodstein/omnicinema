package scrobble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const (
	testTraktClientID  = "trakt-client-id-1234"
	testTraktToken     = "test_trakt_access_token_abcdef"
	testShikimoriToken = "test_shikimori_access_token_xyz"
)

type capturedRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

type captureServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []capturedRequest
	status   int
	body     string
}

func newCaptureServer(t *testing.T, status int) *captureServer {
	t.Helper()
	cs := &captureServer{status: status}
	cs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cs.mu.Lock()
		cs.requests = append(cs.requests, capturedRequest{
			method: r.Method,
			path:   r.URL.Path,
			header: r.Header.Clone(),
			body:   body,
		})
		status := cs.status
		respBody := cs.body
		cs.mu.Unlock()
		w.WriteHeader(status)
		if respBody != "" {
			_, _ = w.Write([]byte(respBody))
		}
	}))
	t.Cleanup(cs.Close)
	return cs
}

func (c *captureServer) snapshot() []capturedRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]capturedRequest, len(c.requests))
	copy(out, c.requests)
	return out
}

func (c *captureServer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.requests)
}

func (c *captureServer) last(t *testing.T) capturedRequest {
	t.Helper()
	reqs := c.snapshot()
	if len(reqs) == 0 {
		t.Fatal("ожидался хотя бы один HTTP-запрос, получено 0")
	}
	return reqs[len(reqs)-1]
}

func validTraktMovie(action string) Request {
	return Request{
		Provider:  "trakt",
		Action:    action,
		MediaType: "movie",
		Title:     "Матрица",
		Year:      1999,
		IMDBID:    "tt0133093",
		TMDBID:    603,
		Progress:  42.5,
		Duration:  8160,
	}
}

func validTraktEpisode(action string) Request {
	return Request{
		Provider:  "trakt",
		Action:    action,
		MediaType: "episode",
		Title:     "Игра престолов",
		Year:      2011,
		IMDBID:    "tt0944947",
		TMDBID:    1399,
		Season:    1,
		Episode:   1,
		Progress:  55,
		Duration:  3600,
	}
}

func validShikimoriStop() Request {
	return Request{
		Provider:        "shikimori",
		Action:          "stop",
		MediaType:       "episode",
		Title:           "Атака титанов",
		Season:          1,
		Episode:         5,
		Progress:        90,
		ShikimoriID:     16498,
		ShikimoriUserID: 777,
	}
}

func decodeJSONMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("некорректный JSON тела запроса: %v; тело: %s", err, raw)
	}
	return out
}

func TestStatusReportsEnabledAndConfiguredProviders(t *testing.T) {
	cases := []struct {
		name         string
		opts         Options
		wantEnabled  bool
		wantTrakt    bool
		wantShikimor bool
	}{
		{
			name: "всё настроено и включено",
			opts: Options{
				Enabled: true, TraktBaseURL: "https://api.trakt.tv", TraktClientID: "id", TraktAccessToken: "tok",
				ShikimoriBaseURL: "https://shikimori.one", ShikimoriToken: "st",
			},
			wantEnabled: true, wantTrakt: true, wantShikimor: true,
		},
		{
			name: "выключено но настроено",
			opts: Options{
				Enabled: false, TraktBaseURL: "https://api.trakt.tv", TraktClientID: "id", TraktAccessToken: "tok",
				ShikimoriBaseURL: "https://shikimori.one", ShikimoriToken: "st",
			},
			wantEnabled: false, wantTrakt: true, wantShikimor: true,
		},
		{
			name:        "trakt без токена",
			opts:        Options{Enabled: true, TraktBaseURL: "https://api.trakt.tv", TraktClientID: "id"},
			wantEnabled: true, wantTrakt: false, wantShikimor: false,
		},
		{
			name:        "trakt без client id",
			opts:        Options{Enabled: true, TraktBaseURL: "https://api.trakt.tv", TraktAccessToken: "tok"},
			wantEnabled: true, wantTrakt: false, wantShikimor: false,
		},
		{
			name:        "trakt без base url",
			opts:        Options{Enabled: true, TraktClientID: "id", TraktAccessToken: "tok"},
			wantEnabled: true, wantTrakt: false, wantShikimor: false,
		},
		{
			name:        "shikimori без токена",
			opts:        Options{Enabled: true, ShikimoriBaseURL: "https://shikimori.one"},
			wantEnabled: true, wantTrakt: false, wantShikimor: false,
		},
		{
			name:        "shikimori без base url",
			opts:        Options{Enabled: true, ShikimoriToken: "st"},
			wantEnabled: true, wantTrakt: false, wantShikimor: false,
		},
		{
			name:        "ничего не настроено",
			opts:        Options{},
			wantEnabled: false, wantTrakt: false, wantShikimor: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(tc.opts)
			enabled, providers := svc.Status()
			if enabled != tc.wantEnabled {
				t.Fatalf("enabled = %v, want %v", enabled, tc.wantEnabled)
			}
			if svc.Enabled() != tc.wantEnabled {
				t.Fatalf("Enabled() = %v, want %v", svc.Enabled(), tc.wantEnabled)
			}
			if len(providers) != 2 {
				t.Fatalf("providers = %+v, want 2 entries", providers)
			}
			if providers[0].ID != "trakt" || providers[0].Configured != tc.wantTrakt {
				t.Fatalf("providers[0] = %+v, want trakt configured=%v", providers[0], tc.wantTrakt)
			}
			if providers[1].ID != "shikimori" || providers[1].Configured != tc.wantShikimor {
				t.Fatalf("providers[1] = %+v, want shikimori configured=%v", providers[1], tc.wantShikimor)
			}
		})
	}
}

func TestDisabledSkipsWithoutHTTP(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          false,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
	})
	for _, req := range []Request{validTraktMovie("stop"), validShikimoriStop()} {
		res, err := svc.Scrobble(context.Background(), req)
		if err != nil {
			t.Fatalf("Scrobble(%s) error = %v, want nil", req.Provider, err)
		}
		if !res.Skipped || res.Sent || res.Reason != "not_configured" || res.Provider != req.Provider {
			t.Fatalf("Scrobble(%s) = %+v, want skipped not_configured", req.Provider, res)
		}
	}
	if got := server.count(); got != 0 {
		t.Fatalf("HTTP requests = %d, want 0 for disabled service", got)
	}
}

func TestUnconfiguredProviderSkipsWithoutHTTP(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	cases := []struct {
		name string
		opts Options
		req  Request
	}{
		{
			name: "trakt без токена",
			opts: Options{Enabled: true, TraktBaseURL: server.URL, TraktClientID: testTraktClientID},
			req:  validTraktMovie("stop"),
		},
		{
			name: "trakt без client id",
			opts: Options{Enabled: true, TraktBaseURL: server.URL, TraktAccessToken: testTraktToken},
			req:  validTraktEpisode("stop"),
		},
		{
			name: "shikimori без токена",
			opts: Options{Enabled: true, ShikimoriBaseURL: server.URL},
			req:  validShikimoriStop(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(tc.opts)
			res, err := svc.Scrobble(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("Scrobble error = %v, want nil", err)
			}
			if !res.Skipped || res.Sent || res.Reason != "not_configured" || res.Provider != tc.req.Provider {
				t.Fatalf("Scrobble = %+v, want skipped not_configured", res)
			}
		})
	}
	if got := server.count(); got != 0 {
		t.Fatalf("HTTP requests = %d, want 0 for unconfigured providers", got)
	}
}

func TestTraktMoviePayloadAndHeadersForAllActions(t *testing.T) {
	for _, action := range []string{"start", "pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			server := newCaptureServer(t, http.StatusCreated)
			svc := New(Options{
				Enabled:          true,
				TraktBaseURL:     server.URL,
				TraktClientID:    testTraktClientID,
				TraktAccessToken: testTraktToken,
			})
			res, err := svc.Scrobble(context.Background(), validTraktMovie(action))
			if err != nil {
				t.Fatalf("Scrobble error = %v", err)
			}
			if !res.Sent || res.Skipped || res.Provider != "trakt" {
				t.Fatalf("result = %+v, want sent trakt", res)
			}
			captured := server.last(t)
			if captured.method != http.MethodPost {
				t.Fatalf("method = %q, want POST", captured.method)
			}
			if captured.path != "/scrobble/"+action {
				t.Fatalf("path = %q, want /scrobble/%s", captured.path, action)
			}
			if got := captured.header.Get("Content-Type"); got != "application/json" {
				t.Fatalf("Content-Type = %q", got)
			}
			if got := captured.header.Get("trakt-api-version"); got != "2" {
				t.Fatalf("trakt-api-version = %q, want 2", got)
			}
			if got := captured.header.Get("trakt-api-key"); got != testTraktClientID {
				t.Fatalf("trakt-api-key = %q", got)
			}
			if got := captured.header.Get("Authorization"); got != "Bearer "+testTraktToken {
				t.Fatalf("Authorization = %q", got)
			}
			if got := captured.header.Get("User-Agent"); got != "OmniCinema-Hub/1.0" {
				t.Fatalf("User-Agent = %q", got)
			}

			top := decodeJSONMap(t, captured.body)
			if len(top) != 2 {
				t.Fatalf("top-level keys = %v, want movie and progress only (body=%s)", top, captured.body)
			}
			movie, ok := top["movie"].(map[string]any)
			if !ok {
				t.Fatalf("movie field missing: %s", captured.body)
			}
			if movie["title"] != "Матрица" {
				t.Fatalf("movie.title = %v", movie["title"])
			}
			if movie["year"] != float64(1999) {
				t.Fatalf("movie.year = %v", movie["year"])
			}
			ids, ok := movie["ids"].(map[string]any)
			if !ok {
				t.Fatalf("movie.ids missing: %s", captured.body)
			}
			if ids["imdb"] != "tt0133093" || ids["tmdb"] != float64(603) {
				t.Fatalf("movie.ids = %v", ids)
			}
			if top["progress"] != float64(42.5) {
				t.Fatalf("progress = %v, want 42.5", top["progress"])
			}
		})
	}
}

func TestTraktMovieOmitsEmptyFields(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
	})
	req := Request{
		Provider: "trakt", Action: "start", MediaType: "movie",
		Title: "Только TMDB", TMDBID: 603, Progress: 0,
	}
	res, err := svc.Scrobble(context.Background(), req)
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v", res, err)
	}
	raw := string(server.last(t).body)
	if strings.Contains(raw, `"imdb"`) {
		t.Fatalf("body must not contain empty imdb id: %s", raw)
	}
	if strings.Contains(raw, `"year"`) {
		t.Fatalf("body must not contain zero year: %s", raw)
	}
	if !strings.Contains(raw, `"tmdb":603`) {
		t.Fatalf("body must contain tmdb id: %s", raw)
	}
	if !strings.Contains(raw, `"progress":0`) {
		t.Fatalf("body must contain progress: %s", raw)
	}

	req = Request{
		Provider: "trakt", Action: "stop", MediaType: "movie",
		Title: "Только IMDB", IMDBID: "tt0133093", Year: 1999, Progress: 100,
	}
	if res, err = svc.Scrobble(context.Background(), req); err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v", res, err)
	}
	raw = string(server.last(t).body)
	if strings.Contains(raw, `"tmdb"`) {
		t.Fatalf("body must not contain zero tmdb id: %s", raw)
	}
	if !strings.Contains(raw, `"imdb":"tt0133093"`) {
		t.Fatalf("body must contain imdb id: %s", raw)
	}
}

func TestTraktEpisodePayload(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
	})
	res, err := svc.Scrobble(context.Background(), validTraktEpisode("start"))
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v", res, err)
	}
	captured := server.last(t)
	if captured.method != http.MethodPost || captured.path != "/scrobble/start" {
		t.Fatalf("request = %s %s", captured.method, captured.path)
	}
	top := decodeJSONMap(t, captured.body)
	if len(top) != 3 {
		t.Fatalf("top-level keys = %v, want episode, show and progress only (body=%s)", top, captured.body)
	}
	ep, ok := top["episode"].(map[string]any)
	if !ok {
		t.Fatalf("episode missing: %s", captured.body)
	}
	if ep["season"] != float64(1) || ep["number"] != float64(1) {
		t.Fatalf("episode = %v", ep)
	}
	show, ok := top["show"].(map[string]any)
	if !ok {
		t.Fatalf("show missing: %s", captured.body)
	}
	if show["title"] != "Игра престолов" || show["year"] != float64(2011) {
		t.Fatalf("show = %v", show)
	}
	ids, ok := show["ids"].(map[string]any)
	if !ok || ids["imdb"] != "tt0944947" || ids["tmdb"] != float64(1399) {
		t.Fatalf("show.ids = %v", show["ids"])
	}
	if top["progress"] != float64(55) {
		t.Fatalf("progress = %v, want 55", top["progress"])
	}
}

func TestTraktMissingIDsSkippedWithoutHTTP(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
	})
	movie := validTraktMovie("stop")
	movie.IMDBID = ""
	movie.TMDBID = 0
	episode := validTraktEpisode("stop")
	episode.IMDBID = ""
	episode.TMDBID = 0
	for _, req := range []Request{movie, episode} {
		res, err := svc.Scrobble(context.Background(), req)
		if err != nil {
			t.Fatalf("Scrobble(%s) error = %v", req.MediaType, err)
		}
		if !res.Skipped || res.Sent || res.Reason != "missing_ids" || res.Provider != "trakt" {
			t.Fatalf("Scrobble(%s) = %+v, want skipped missing_ids", req.MediaType, res)
		}
	}
	if got := server.count(); got != 0 {
		t.Fatalf("HTTP requests = %d, want 0", got)
	}
}

func TestScrobbleValidationErrors(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
	})
	cases := []struct {
		name   string
		mutate func(Request) Request
	}{
		{"неизвестный провайдер", func(r Request) Request { r.Provider = "letterboxd"; return r }},
		{"пустой провайдер", func(r Request) Request { r.Provider = "  "; return r }},
		{"неизвестное действие", func(r Request) Request { r.Action = "seek"; return r }},
		{"пустое действие", func(r Request) Request { r.Action = ""; return r }},
		{"неизвестный тип медиа", func(r Request) Request { r.MediaType = "series"; return r }},
		{"пустое название", func(r Request) Request { r.Title = "   "; return r }},
		{"слишком длинное название", func(r Request) Request { r.Title = strings.Repeat("ж", 301); return r }},
		{"NaN прогресс", func(r Request) Request { r.Progress = math.NaN(); return r }},
		{"+Inf прогресс", func(r Request) Request { r.Progress = math.Inf(1); return r }},
		{"-Inf прогресс", func(r Request) Request { r.Progress = math.Inf(-1); return r }},
		{"отрицательный год", func(r Request) Request { r.Year = -1; return r }},
		{"отрицательный tmdb id", func(r Request) Request { r.TMDBID = -5; return r }},
		{"отрицательный сезон", func(r Request) Request { r.Season = -1; return r }},
		{"отрицательный эпизод", func(r Request) Request { r.Episode = -1; return r }},
		{"отрицательная длительность", func(r Request) Request { r.Duration = -1; return r }},
		{"отрицательный shikimori id", func(r Request) Request { r.ShikimoriID = -3; return r }},
		{"отрицательный shikimori user id", func(r Request) Request { r.ShikimoriUserID = -3; return r }},
		{"эпизод без номера серии", func(r Request) Request {
			r.MediaType = "episode"
			r.Season = 1
			r.Episode = 0
			return r
		}},
		{"эпизод trakt без сезона", func(r Request) Request {
			r.MediaType = "episode"
			r.Season = 0
			r.Episode = 3
			return r
		}},
		{"shikimori эпизод без номера", func(r Request) Request {
			r.Provider = "shikimori"
			r.Action = "stop"
			r.MediaType = "episode"
			r.Season = 0
			r.Episode = 0
			r.ShikimoriID = 16498
			return r
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.mutate(validTraktMovie("stop"))
			res, err := svc.Scrobble(context.Background(), req)
			if err == nil {
				t.Fatalf("Scrobble = %+v, want ErrInvalidRequest", res)
			}
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("error = %v, want wrapping ErrInvalidRequest", err)
			}
		})
	}
	if got := server.count(); got != 0 {
		t.Fatalf("HTTP requests = %d, want 0 for invalid requests", got)
	}
}

func TestValidationBoundaryAcceptsMaxTitleAndEpisode(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
	})
	req := validTraktEpisode("start")
	req.Title = strings.Repeat("ж", 300)
	res, err := svc.Scrobble(context.Background(), req)
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v, want sent for 300-rune title", res, err)
	}
}

func TestProgressClampedToRange(t *testing.T) {
	cases := []struct {
		name     string
		progress float64
		want     float64
	}{
		{"отрицательный", -12.5, 0},
		{"ноль", 0, 0},
		{"в диапазоне", 42.5, 42.5},
		{"сто", 100, 100},
		{"больше ста", 250, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newCaptureServer(t, http.StatusCreated)
			svc := New(Options{
				Enabled:          true,
				TraktBaseURL:     server.URL,
				TraktClientID:    testTraktClientID,
				TraktAccessToken: testTraktToken,
			})
			req := validTraktMovie("start")
			req.Progress = tc.progress
			if _, err := svc.Scrobble(context.Background(), req); err != nil {
				t.Fatalf("Scrobble error = %v", err)
			}
			top := decodeJSONMap(t, server.last(t).body)
			if top["progress"] != tc.want {
				t.Fatalf("progress = %v, want %v", top["progress"], tc.want)
			}
		})
	}
}

func TestTraktStatusHandling(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		wantSent   bool
		wantSkip   bool
		wantReason string
		wantErr    string
	}{
		{"200", http.StatusOK, true, false, "", ""},
		{"201", http.StatusCreated, true, false, "", ""},
		{"204", http.StatusNoContent, true, false, "", ""},
		{"409 дубликат", http.StatusConflict, false, true, "duplicate", ""},
		{"422 прогресс менее 1%", http.StatusUnprocessableEntity, false, true, "ignored_progress", ""},
		{"401 токен", http.StatusUnauthorized, false, false, "", "Trakt отклонил токен (HTTP 401)"},
		{"403 токен", http.StatusForbidden, false, false, "", "Trakt отклонил токен (HTTP 403)"},
		{"429 лимит", http.StatusTooManyRequests, false, false, "", "Trakt: превышен лимит запросов (HTTP 429)"},
		{"500", http.StatusInternalServerError, false, false, "", "Trakt недоступен: HTTP 500"},
		{"503", http.StatusServiceUnavailable, false, false, "", "Trakt недоступен: HTTP 503"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newCaptureServer(t, tc.status)
			svc := New(Options{
				Enabled:          true,
				TraktBaseURL:     server.URL,
				TraktClientID:    testTraktClientID,
				TraktAccessToken: testTraktToken,
			})
			res, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
			assertOutcome(t, res, err, "trakt", tc.wantSent, tc.wantSkip, tc.wantReason, tc.wantErr, testTraktToken, testTraktClientID)
		})
	}
}

func TestShikimoriStopPayloadAndHeaders(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
	})
	res, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err != nil || !res.Sent || res.Skipped || res.Provider != "shikimori" {
		t.Fatalf("Scrobble = %+v, %v, want sent shikimori", res, err)
	}
	captured := server.last(t)
	if captured.method != http.MethodPost {
		t.Fatalf("method = %q, want POST", captured.method)
	}
	if captured.path != "/api/v2/user_rates" {
		t.Fatalf("path = %q, want /api/v2/user_rates", captured.path)
	}
	if got := captured.header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := captured.header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q", got)
	}
	if got := captured.header.Get("Authorization"); got != "Bearer "+testShikimoriToken {
		t.Fatalf("Authorization = %q", got)
	}
	if got := captured.header.Get("User-Agent"); got != "OmniCinema-Hub/1.0" {
		t.Fatalf("User-Agent = %q", got)
	}
	top := decodeJSONMap(t, captured.body)
	if len(top) != 1 {
		t.Fatalf("top-level keys = %v, want user_rate only (body=%s)", top, captured.body)
	}
	rate, ok := top["user_rate"].(map[string]any)
	if !ok {
		t.Fatalf("user_rate missing: %s", captured.body)
	}
	if rate["target_id"] != float64(16498) {
		t.Fatalf("target_id = %v", rate["target_id"])
	}
	if rate["target_type"] != "Anime" {
		t.Fatalf("target_type = %v", rate["target_type"])
	}
	if rate["status"] != float64(1) {
		t.Fatalf("status = %v, want numeric 1 (watching)", rate["status"])
	}
	if rate["episodes"] != float64(5) {
		t.Fatalf("episodes = %v", rate["episodes"])
	}
	if rate["user_id"] != float64(777) {
		t.Fatalf("user_id = %v", rate["user_id"])
	}
	raw := string(captured.body)
	if !strings.Contains(raw, `"status":1`) {
		t.Fatalf("status must be numeric in JSON: %s", raw)
	}

	// user_id is optional and must be omitted when not provided.
	req := validShikimoriStop()
	req.ShikimoriUserID = 0
	if _, err := svc.Scrobble(context.Background(), req); err != nil {
		t.Fatalf("Scrobble without user id error = %v", err)
	}
	raw = string(server.last(t).body)
	if strings.Contains(raw, "user_id") {
		t.Fatalf("body must omit user_id when zero: %s", raw)
	}
}

func TestShikimoriSkippedCasesWithoutHTTP(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
	})
	start := validShikimoriStop()
	start.Action = "start"
	pause := validShikimoriStop()
	pause.Action = "pause"
	movie := validShikimoriStop()
	movie.MediaType = "movie"
	missingID := validShikimoriStop()
	missingID.ShikimoriID = 0
	cases := []struct {
		name       string
		req        Request
		wantReason string
	}{
		{"start", start, "unsupported"},
		{"pause", pause, "unsupported"},
		{"movie", movie, "unsupported"},
		{"без shikimori_id", missingID, "missing_ids"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := svc.Scrobble(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("Scrobble error = %v, want nil", err)
			}
			if !res.Skipped || res.Sent || res.Reason != tc.wantReason || res.Provider != "shikimori" {
				t.Fatalf("Scrobble = %+v, want skipped %s", res, tc.wantReason)
			}
		})
	}
	if got := server.count(); got != 0 {
		t.Fatalf("HTTP requests = %d, want 0", got)
	}
}

func TestShikimoriStatusHandling(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		wantErr string
	}{
		{"200", http.StatusOK, ""},
		{"201", http.StatusCreated, ""},
		{"401 токен", http.StatusUnauthorized, "Shikimori отклонил токен (HTTP 401)"},
		{"403 токен", http.StatusForbidden, "Shikimori отклонил токен (HTTP 403)"},
		{"429", http.StatusTooManyRequests, "Shikimori недоступен: HTTP 429"},
		{"500", http.StatusInternalServerError, "Shikimori недоступен: HTTP 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newCaptureServer(t, tc.status)
			svc := New(Options{
				Enabled:          true,
				ShikimoriBaseURL: server.URL,
				ShikimoriToken:   testShikimoriToken,
			})
			res, err := svc.Scrobble(context.Background(), validShikimoriStop())
			assertOutcome(t, res, err, "shikimori", tc.wantErr == "", false, "", tc.wantErr, testShikimoriToken)
		})
	}
}

func assertOutcome(t *testing.T, res Result, err error, provider string, wantSent, wantSkip bool, wantReason, wantErr string, secrets ...string) {
	t.Helper()
	if res.Provider != provider {
		t.Fatalf("result provider = %q, want %q", res.Provider, provider)
	}
	if wantErr != "" {
		if err == nil {
			t.Fatalf("error = nil, want %q", wantErr)
		}
		if err.Error() != wantErr {
			t.Fatalf("error = %q, want %q", err.Error(), wantErr)
		}
		for _, secret := range secrets {
			if secret != "" && strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaks secret %q: %s", secret, err.Error())
			}
		}
		if res.Sent {
			t.Fatalf("result.Sent = true on error: %+v", res)
		}
		return
	}
	if err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	if res.Sent != wantSent || res.Skipped != wantSkip || res.Reason != wantReason {
		t.Fatalf("result = %+v, want sent=%v skipped=%v reason=%q", res, wantSent, wantSkip, wantReason)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestNetworkErrorsAreSanitized(t *testing.T) {
	t.Run("trakt закрытый сервер", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		baseURL := server.URL
		server.Close()
		svc := New(Options{
			Enabled:          true,
			TraktBaseURL:     baseURL,
			TraktClientID:    testTraktClientID,
			TraktAccessToken: testTraktToken,
		})
		res, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
		if err == nil {
			t.Fatalf("Scrobble = %+v, want network error", res)
		}
		if !strings.HasPrefix(err.Error(), "Trakt недоступен:") {
			t.Fatalf("error = %q, want prefix «Trakt недоступен:»", err.Error())
		}
		if strings.Contains(err.Error(), testTraktToken) || strings.Contains(err.Error(), testTraktClientID) {
			t.Fatalf("error leaks credentials: %s", err.Error())
		}
	})
	t.Run("shikimori закрытый сервер", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		baseURL := server.URL
		server.Close()
		svc := New(Options{
			Enabled:          true,
			ShikimoriBaseURL: baseURL,
			ShikimoriToken:   testShikimoriToken,
		})
		_, err := svc.Scrobble(context.Background(), validShikimoriStop())
		if err == nil {
			t.Fatal("Scrobble want network error")
		}
		if !strings.HasPrefix(err.Error(), "Shikimori недоступен:") {
			t.Fatalf("error = %q, want prefix «Shikimori недоступен:»", err.Error())
		}
		if strings.Contains(err.Error(), testShikimoriToken) {
			t.Fatalf("error leaks token: %s", err.Error())
		}
	})
	t.Run("url с query не попадает в ошибку", func(t *testing.T) {
		transportErr := &url.Error{
			Op:  "Post",
			URL: "https://api.trakt.tv/scrobble/stop?token=test_query_value_77",
			Err: errors.New("dial tcp: connection refused"),
		}
		svc := New(Options{
			Enabled:          true,
			TraktBaseURL:     "https://api.trakt.tv",
			TraktClientID:    testTraktClientID,
			TraktAccessToken: testTraktToken,
			HTTPClient:       &http.Client{Transport: failingTransport{err: transportErr}},
		})
		_, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
		if err == nil {
			t.Fatal("Scrobble want network error")
		}
		if strings.Contains(err.Error(), "test_query_value_77") || strings.Contains(err.Error(), testTraktToken) {
			t.Fatalf("error leaks secret: %s", err.Error())
		}
		if !strings.Contains(err.Error(), "api.trakt.tv") {
			t.Fatalf("error should still identify host: %s", err.Error())
		}
	})
}

func TestRequestTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()

	cases := []struct {
		name   string
		opts   Options
		req    Request
		prefix string
	}{
		{
			name: "trakt",
			opts: Options{
				Enabled: true, TraktBaseURL: slow.URL, TraktClientID: testTraktClientID,
				TraktAccessToken: testTraktToken, Timeout: 60 * time.Millisecond,
			},
			req:    validTraktMovie("stop"),
			prefix: "Trakt недоступен:",
		},
		{
			name: "shikimori",
			opts: Options{
				Enabled: true, ShikimoriBaseURL: slow.URL, ShikimoriToken: testShikimoriToken,
				Timeout: 60 * time.Millisecond,
			},
			req:    validShikimoriStop(),
			prefix: "Shikimori недоступен:",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(tc.opts)
			started := time.Now()
			res, err := svc.Scrobble(context.Background(), tc.req)
			elapsed := time.Since(started)
			if err == nil {
				t.Fatalf("Scrobble = %+v, want timeout error", res)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("error = %v, want wrapping context.DeadlineExceeded", err)
			}
			if !strings.HasPrefix(err.Error(), tc.prefix) {
				t.Fatalf("error = %q, want prefix %q", err.Error(), tc.prefix)
			}
			if elapsed > 1500*time.Millisecond {
				t.Fatalf("timeout took %v, want well below 1.5s", elapsed)
			}
		})
	}
}

func TestBaseURLValidation(t *testing.T) {
	t.Run("trakt ftp схема", func(t *testing.T) {
		svc := New(Options{
			Enabled:          true,
			TraktBaseURL:     "ftp://api.trakt.tv",
			TraktClientID:    testTraktClientID,
			TraktAccessToken: testTraktToken,
		})
		_, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
		if err == nil || strings.Contains(err.Error(), testTraktToken) {
			t.Fatalf("error = %v, want invalid base URL error without token", err)
		}
		if !strings.Contains(err.Error(), "некорректный адрес API") {
			t.Fatalf("error = %v, want invalid API address message", err)
		}
	})
	t.Run("trakt userinfo в адресе", func(t *testing.T) {
		svc := New(Options{
			Enabled:          true,
			TraktBaseURL:     "https://user:topsecretpass@api.trakt.tv",
			TraktClientID:    testTraktClientID,
			TraktAccessToken: testTraktToken,
		})
		_, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
		if err == nil {
			t.Fatal("Scrobble want invalid base URL error")
		}
		if strings.Contains(err.Error(), "topsecretpass") {
			t.Fatalf("error leaks userinfo: %s", err.Error())
		}
	})
	t.Run("shikimori javascript схема", func(t *testing.T) {
		svc := New(Options{
			Enabled:          true,
			ShikimoriBaseURL: "javascript:alert(1)",
			ShikimoriToken:   testShikimoriToken,
		})
		_, err := svc.Scrobble(context.Background(), validShikimoriStop())
		if err == nil || !strings.Contains(err.Error(), "некорректный адрес API") {
			t.Fatalf("error = %v, want invalid API address message", err)
		}
	})
	t.Run("пустой base url считается ненастроенным", func(t *testing.T) {
		svc := New(Options{Enabled: true, TraktBaseURL: "   ", TraktClientID: testTraktClientID, TraktAccessToken: testTraktToken})
		enabled, providers := svc.Status()
		if !enabled || providers[0].Configured {
			t.Fatalf("status = %v %+v, want enabled but trakt unconfigured", enabled, providers)
		}
		res, err := svc.Scrobble(context.Background(), validTraktMovie("stop"))
		if err != nil || !res.Skipped || res.Reason != "not_configured" {
			t.Fatalf("Scrobble = %+v, %v, want skipped not_configured", res, err)
		}
	})
}

func TestNormalizesProviderActionAndMediaType(t *testing.T) {
	server := newCaptureServer(t, http.StatusCreated)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
	})
	req := Request{
		Provider: " Trakt ", Action: " STOP ", MediaType: "Movie",
		Title: "  Матрица  ", IMDBID: " tt0133093 ", TMDBID: 603, Year: 1999, Progress: 95,
	}
	res, err := svc.Scrobble(context.Background(), req)
	if err != nil || !res.Sent || res.Provider != "trakt" {
		t.Fatalf("Scrobble = %+v, %v, want sent trakt", res, err)
	}
	captured := server.last(t)
	if captured.path != "/scrobble/stop" {
		t.Fatalf("path = %q, want /scrobble/stop", captured.path)
	}
	top := decodeJSONMap(t, captured.body)
	movie := top["movie"].(map[string]any)
	if movie["title"] != "Матрица" {
		t.Fatalf("title = %v, want trimmed Матрица", movie["title"])
	}
	ids := movie["ids"].(map[string]any)
	if ids["imdb"] != "tt0133093" {
		t.Fatalf("imdb = %v, want trimmed", ids["imdb"])
	}
}

func TestConcurrentScrobblesAreSafe(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
		hits.Add(1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
	})
	const workers = 30
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var (
				res Result
				err error
			)
			if i%3 == 0 {
				res, err = svc.Scrobble(context.Background(), validShikimoriStop())
			} else if i%3 == 1 {
				res, err = svc.Scrobble(context.Background(), validTraktMovie("start"))
			} else {
				res, err = svc.Scrobble(context.Background(), validTraktEpisode("stop"))
			}
			if err != nil {
				errCh <- fmt.Errorf("worker %d: %w", i, err)
				return
			}
			if !res.Sent {
				errCh <- fmt.Errorf("worker %d: result %+v not sent", i, res)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
	if got := hits.Load(); got != workers {
		t.Fatalf("server hits = %d, want %d", got, workers)
	}
}

func TestLogsNeverContainSecrets(t *testing.T) {
	server := newCaptureServer(t, http.StatusUnauthorized)
	core, logs := observer.New(zapcore.DebugLevel)
	svc := New(Options{
		Enabled:          true,
		TraktBaseURL:     server.URL,
		TraktClientID:    testTraktClientID,
		TraktAccessToken: testTraktToken,
		ShikimoriBaseURL: server.URL,
		ShikimoriToken:   testShikimoriToken,
		Logger:           zap.New(core),
	})
	if _, err := svc.Scrobble(context.Background(), validTraktMovie("stop")); err == nil {
		t.Fatal("trakt 401 must return error")
	}
	if _, err := svc.Scrobble(context.Background(), validShikimoriStop()); err == nil {
		t.Fatal("shikimori 401 must return error")
	}
	// Skipped path is logged too and must not leak secrets.
	disabled := New(Options{
		Enabled: false, TraktBaseURL: server.URL, TraktClientID: testTraktClientID,
		TraktAccessToken: testTraktToken, Logger: zap.New(core),
	})
	if _, err := disabled.Scrobble(context.Background(), validTraktMovie("start")); err != nil {
		t.Fatalf("disabled Scrobble error = %v", err)
	}

	entries := logs.All()
	if len(entries) == 0 {
		t.Fatal("expected log entries")
	}
	sawTrakt401 := false
	for _, entry := range entries {
		fields := entry.ContextMap()
		text := entry.Message + fmt.Sprint(fields)
		for _, secret := range []string{testTraktToken, testTraktClientID, testShikimoriToken} {
			if strings.Contains(text, secret) {
				t.Fatalf("log entry leaks secret %q: %s", secret, text)
			}
		}
		if strings.Contains(strings.ToLower(text), "authorization") {
			t.Fatalf("log entry must not include Authorization header: %s", text)
		}
		if entry.Message == "scrobble token rejected" && fields["provider"] == "trakt" &&
			fields["action"] == "stop" && fields["status"] == int64(http.StatusUnauthorized) {
			sawTrakt401 = true
		}
	}
	if !sawTrakt401 {
		t.Fatalf("expected trakt 401 log with provider/action/status fields, got %+v", entries)
	}
}
