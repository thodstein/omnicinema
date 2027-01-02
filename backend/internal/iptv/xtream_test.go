package iptv

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const xtreamStreamsFixture = `[
 {"stream_id":101,"name":"Первый канал","stream_icon":"https://logos.example/1.png","category_id":"1","epg_channel_id":"ch1.ru","tv_archive":1,"tv_archive_duration":7},
 {"stream_id":"102","name":"Киноканал","stream_icon":"","category_id":2,"epg_channel_id":null,"tv_archive":"0","tv_archive_duration":0},
 {"stream_id":"","name":"Без ID","category_id":"1","epg_channel_id":"","tv_archive":0,"tv_archive_duration":0}
]`

const xtreamCategoriesFixture = `[
 {"category_id":"1","category_name":"Новости"},
 {"category_id":2,"category_name":"Кино"}
]`

type xtreamTestServer struct {
	server *httptest.Server
	mu     sync.Mutex
	paths  []string
}

func newXtreamTestServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *xtreamTestServer {
	t.Helper()
	ts := &xtreamTestServer{}
	ts.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts.mu.Lock()
		ts.paths = append(ts.paths, r.URL.Path+"?"+r.URL.RawQuery)
		ts.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(ts.server.Close)
	return ts
}

func (ts *xtreamTestServer) calls() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return len(ts.paths)
}

func xtreamOKHandler(t *testing.T) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/player_api.php" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		query := r.URL.Query()
		if query.Get("username") != "user1" || query.Get("password") != "pass1" {
			_, _ = w.Write([]byte(`{"user_info":{"auth":0}}`))
			return
		}
		switch query.Get("action") {
		case "":
			_, _ = w.Write([]byte(`{"user_info":{"auth":1,"status":"Active"}}`))
		case "get_live_categories":
			_, _ = w.Write([]byte(xtreamCategoriesFixture))
		case "get_live_streams":
			_, _ = w.Write([]byte(xtreamStreamsFixture))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}
}

func TestXtreamChannelsMapping(t *testing.T) {
	ts := newXtreamTestServer(t, xtreamOKHandler(t))
	service := NewService(nil, func(string) *http.Client { return ts.server.Client() }, time.Hour)
	env := map[string]string{"X_USER": "user1", "X_PASS": "pass1"}
	service.SetXtreamSources([]manifest.IPTVXtreamSource{{
		ID:          "src1",
		Name:        "Provider One",
		BaseURL:     ts.server.URL + "/",
		UsernameEnv: "X_USER",
		PasswordEnv: "X_PASS",
		Enabled:     true,
		Priority:    2,
	}}, func(key string) string { return env[key] })

	if service.ActivePlaylists() != 0 || service.ActiveSources() != 1 {
		t.Fatalf("active playlists=%d sources=%d", service.ActivePlaylists(), service.ActiveSources())
	}
	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	if len(channels) != 2 {
		t.Fatalf("channels = %d, want 2: %+v", len(channels), channels)
	}
	byID := map[string]Channel{}
	for _, ch := range channels {
		byID[ch.ID] = ch
	}
	first, ok := byID["xtream:src1:101"]
	if !ok {
		t.Fatalf("missing xtream:src1:101 in %+v", channels)
	}
	if first.Name != "Первый канал" || first.Group != "Новости" || first.Logo != "https://logos.example/1.png" ||
		first.EPGID != "ch1.ru" || first.Source != "xtream:src1" {
		t.Fatalf("unexpected first channel: %+v", first)
	}
	wantURL := ts.server.URL + "/live/user1/pass1/101.m3u8"
	if len(first.Streams) != 1 || first.Streams[0].URL != wantURL || first.Streams[0].Source != "xtream:src1" || first.Streams[0].Priority != 2 {
		t.Fatalf("unexpected first streams: %+v (want url %s)", first.Streams, wantURL)
	}
	if first.Catchup == nil || !first.Catchup.Enabled || first.Catchup.Type != "xtream" || first.Catchup.Days != 7 {
		t.Fatalf("unexpected catchup: %+v", first.Catchup)
	}

	second := byID["xtream:src1:102"]
	if second.Name != "Киноканал" || second.Group != "Кино" || second.Catchup != nil || second.EPGID != "" {
		t.Fatalf("unexpected second channel: %+v", second)
	}
	if second.Streams[0].URL != ts.server.URL+"/live/user1/pass1/102.m3u8" {
		t.Fatalf("second url = %q", second.Streams[0].URL)
	}
	// Auth, categories and streams must each be requested once.
	if ts.calls() != 3 {
		t.Fatalf("API calls = %d, want 3", ts.calls())
	}
}

func TestXtreamSkipsMissingCredentialsAndDisabledSources(t *testing.T) {
	ts := newXtreamTestServer(t, xtreamOKHandler(t))
	service := NewService(nil, func(string) *http.Client { return ts.server.Client() }, time.Hour)
	env := map[string]string{"X_USER": "user1"} // X_PASS missing
	service.SetXtreamSources([]manifest.IPTVXtreamSource{
		{ID: "nocreds", BaseURL: ts.server.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true},
		{ID: "disabled", BaseURL: ts.server.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: false},
		{ID: "placeholder", BaseURL: "REPLACE_WITH_XTREAM_URL", UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true},
		{ID: "badurl", BaseURL: "ftp://example", UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true},
	}, func(key string) string { return env[key] })
	if service.ActiveSources() != 0 {
		t.Fatalf("active sources = %d, want 0", service.ActiveSources())
	}
	if ts.calls() != 0 {
		t.Fatalf("skipped sources must not call network, calls=%d", ts.calls())
	}
	if _, err := service.Channels(context.Background()); err == nil || !strings.Contains(err.Error(), "IPTV") {
		t.Fatalf("no active sources must fail with IPTV error, got %v", err)
	}
	// nil env lookup must not panic.
	service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "x", BaseURL: ts.server.URL, UsernameEnv: "A", PasswordEnv: "B", Enabled: true}}, nil)
	if service.ActiveSources() != 0 {
		t.Fatal("nil env must skip sources")
	}
}

func TestXtreamAuthFailureAndInvalidJSONSkipSilently(t *testing.T) {
	t.Run("auth 0", func(t *testing.T) {
		ts := newXtreamTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"user_info":{"auth":0}}`))
		})
		service := NewService(nil, func(string) *http.Client { return ts.server.Client() }, time.Hour)
		service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "bad", BaseURL: ts.server.URL, UsernameEnv: "U", PasswordEnv: "P", Enabled: true}},
			func(string) string { return "x" })
		channels, err := service.Channels(context.Background())
		if err != nil || len(channels) != 0 {
			t.Fatalf("auth failure must skip silently: channels=%d err=%v", len(channels), err)
		}
		if ts.calls() != 1 {
			t.Fatalf("calls = %d, want only auth request", ts.calls())
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		ts := newXtreamTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`<html>not json</html>`))
		})
		service := NewService(nil, func(string) *http.Client { return ts.server.Client() }, time.Hour)
		service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "broken", BaseURL: ts.server.URL, UsernameEnv: "U", PasswordEnv: "P", Enabled: true}},
			func(string) string { return "x" })
		channels, err := service.Channels(context.Background())
		if err != nil || len(channels) != 0 {
			t.Fatalf("invalid json must skip silently: channels=%d err=%v", len(channels), err)
		}
	})

	t.Run("invalid streams payload", func(t *testing.T) {
		ts := newXtreamTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("action") {
			case "":
				_, _ = w.Write([]byte(`{"user_info":{"auth":1,"status":"Active"}}`))
			case "get_live_categories":
				_, _ = w.Write([]byte(`[]`))
			default:
				_, _ = w.Write([]byte(`{"unexpected":"object"}`))
			}
		})
		service := NewService(nil, func(string) *http.Client { return ts.server.Client() }, time.Hour)
		service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "weird", BaseURL: ts.server.URL, UsernameEnv: "U", PasswordEnv: "P", Enabled: true}},
			func(string) string { return "x" })
		channels, err := service.Channels(context.Background())
		if err != nil || len(channels) != 0 {
			t.Fatalf("invalid streams payload must skip silently: channels=%d err=%v", len(channels), err)
		}
	})
}

func TestXtreamErrorRedactionAndPartialFailure(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()
	good := newXtreamTestServer(t, xtreamOKHandler(t))

	service := NewService(nil, func(rawURL string) *http.Client {
		if strings.HasPrefix(rawURL, bad.URL) {
			return bad.Client()
		}
		return good.server.Client()
	}, time.Hour)
	env := map[string]string{"X_USER": "user1", "X_PASS": "pass1"}
	service.SetXtreamSources([]manifest.IPTVXtreamSource{
		{ID: "bad", BaseURL: bad.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true},
		{ID: "good", BaseURL: good.server.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true},
	}, func(key string) string { return env[key] })

	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("partial failure must succeed: %v", err)
	}
	if len(channels) != 2 {
		t.Fatalf("channels = %d, want 2 from good source", len(channels))
	}
	for _, ch := range channels {
		if !strings.HasPrefix(ch.ID, "xtream:good:") {
			t.Fatalf("channel from failed source leaked: %+v", ch)
		}
	}

	onlyBad := NewService(nil, func(string) *http.Client { return bad.Client() }, time.Hour)
	onlyBad.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "bad", BaseURL: bad.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true}},
		func(key string) string { return env[key] })
	_, err = onlyBad.Channels(context.Background())
	if err == nil {
		t.Fatal("all-failed xtream must return error")
	}
	if strings.Contains(err.Error(), "pass1") || strings.Contains(err.Error(), "user1") {
		t.Fatalf("error leaks credentials: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("error must include HTTP status: %v", err)
	}
}

func TestXtreamTimeout(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-block:
		}
	}))
	defer server.Close()
	service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour)
	service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "slow", BaseURL: server.URL, UsernameEnv: "U", PasswordEnv: "P", Enabled: true}},
		func(string) string { return "secret" })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err := service.Channels(ctx)
	if err == nil {
		t.Fatal("timeout must fail when the only source times out")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want wrapped context.DeadlineExceeded", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaks password: %v", err)
	}
}

func TestSetSourcesKeepsXtreamSources(t *testing.T) {
	xtream := newXtreamTestServer(t, xtreamOKHandler(t))
	var m3uCalls atomic.Int32
	m3u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m3uCalls.Add(1)
		switch r.URL.Path {
		case "/a.m3u":
			_, _ = w.Write([]byte(playlistA))
		case "/b.m3u":
			_, _ = w.Write([]byte(playlistB))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer m3u.Close()
	service := NewService([]manifest.IPTVPlaylist{{ID: "primary", Priority: 1, URL: m3u.URL + "/a.m3u", Enabled: true}},
		func(rawURL string) *http.Client {
			if strings.HasPrefix(rawURL, m3u.URL) {
				return m3u.Client()
			}
			return xtream.server.Client()
		}, time.Hour)
	env := map[string]string{"X_USER": "user1", "X_PASS": "pass1"}
	service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "src1", BaseURL: xtream.server.URL, UsernameEnv: "X_USER", PasswordEnv: "X_PASS", Enabled: true}},
		func(key string) string { return env[key] })
	if service.ActivePlaylists() != 1 || service.ActiveSources() != 2 {
		t.Fatalf("active playlists=%d sources=%d", service.ActivePlaylists(), service.ActiveSources())
	}
	first, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("first Channels: %v", err)
	}
	hasXtream := false
	for _, ch := range first {
		if ch.ID == "xtream:src1:101" {
			hasXtream = true
		}
	}
	if !hasXtream {
		t.Fatalf("xtream channel missing on first load: %+v", first)
	}

	service.SetSources([]manifest.IPTVPlaylist{{ID: "backup", Priority: 2, URL: m3u.URL + "/b.m3u", Enabled: true}}, nil, time.Hour)
	if service.ActivePlaylists() != 1 || service.ActiveSources() != 2 {
		t.Fatalf("after reload active playlists=%d sources=%d", service.ActivePlaylists(), service.ActiveSources())
	}
	second, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("second Channels: %v", err)
	}
	hasXtream = false
	hasOldPlaylist := false
	for _, ch := range second {
		if ch.ID == "xtream:src1:101" {
			hasXtream = true
		}
		if ch.ID == "epg:channel1.ru" && len(ch.Streams) == 1 && ch.Streams[0].Source == "primary" {
			hasOldPlaylist = true
		}
	}
	if !hasXtream {
		t.Fatalf("SetSources dropped xtream source: %+v", second)
	}
	if hasOldPlaylist {
		t.Fatalf("SetSources did not replace playlist: %+v", second)
	}
}
