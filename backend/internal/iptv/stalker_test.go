package iptv

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const (
	stalkerTestMAC  = "00:1A:79:AA:BB:CC"
	stalkerTestTok  = "tok123"
	stalkerChannels = `{"js":{"data":[
 {"id":"1","name":"Первый","cmd":"ffmpeg http://cdn.example/live/1.m3u8","logo":"http://logos.example/1.png","number":"1","xmltv_id":"perviy.ru","tv_archive":1,"tv_archive_duration":5},
 {"id":2,"name":"Второй","cmd":"ffmpeg http://cdn.example/live/2.ts","logo":"","number":"2"},
 {"id":"3","name":"Без ссылки","cmd":"ffmpeg rtmp://cdn.example/live/3","number":"3"},
 {"id":"4","name":"","cmd":"auto http://cdn.example/live/4.m3u8","number":"4"},
 {"id":"","name":"Без id","cmd":"ffmpeg http://cdn.example/live/5.m3u8","number":"5"}
]}}`
)

type stalkerCaptured struct {
	mu        sync.Mutex
	handshake []http.Header
	channels  []http.Header
	queries   []string
}

func (c *stalkerCaptured) record(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries = append(c.queries, r.URL.RawQuery)
	if r.URL.Query().Get("action") == "handshake" {
		c.handshake = append(c.handshake, r.Header.Clone())
	} else {
		c.channels = append(c.channels, r.Header.Clone())
	}
}

func newStalkerTestServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *stalkerCaptured) {
	t.Helper()
	captured := &stalkerCaptured{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.record(r)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return server, captured
}

func stalkerOKHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/portal.php" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch r.URL.Query().Get("action") {
	case "handshake":
		_, _ = w.Write([]byte(`{"js":{"token":"` + stalkerTestTok + `","random":"abc"}}`))
	case "get_all_channels":
		if r.Header.Get("Authorization") != "Bearer "+stalkerTestTok {
			_, _ = w.Write([]byte(`{"js":{"data":[]}}`))
			return
		}
		_, _ = w.Write([]byte(stalkerChannels))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func TestStalkerChannelsMappingAndHeaders(t *testing.T) {
	server, captured := newStalkerTestServer(t, stalkerOKHandler)
	service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour)
	env := map[string]string{"STALKER_MAC": stalkerTestMAC}
	service.SetStalkerSources([]manifest.IPTVStalkerSource{{
		ID:       "portal",
		Name:     "Portal",
		BaseURL:  server.URL + "/",
		MACEnv:   "STALKER_MAC",
		Enabled:  true,
		Priority: 3,
	}}, func(key string) string { return env[key] })
	if service.ActiveSources() != 1 {
		t.Fatalf("active sources = %d", service.ActiveSources())
	}
	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	if len(channels) != 3 {
		t.Fatalf("channels = %d, want 3: %+v", len(channels), channels)
	}
	byID := map[string]Channel{}
	for _, ch := range channels {
		byID[ch.ID] = ch
	}
	first := byID["stalker:portal:1"]
	if first.Name != "Первый" || first.Logo != "http://logos.example/1.png" || first.EPGID != "perviy.ru" || first.Source != "stalker:portal" {
		t.Fatalf("unexpected first channel: %+v", first)
	}
	if len(first.Streams) != 1 || first.Streams[0].URL != "http://cdn.example/live/1.m3u8" ||
		first.Streams[0].Source != "stalker:portal" || first.Streams[0].Priority != 3 {
		t.Fatalf("unexpected first streams: %+v", first.Streams)
	}
	if first.Catchup == nil || !first.Catchup.Enabled || first.Catchup.Type != "stalker" || first.Catchup.Days != 5 {
		t.Fatalf("unexpected catchup: %+v", first.Catchup)
	}
	second := byID["stalker:portal:2"]
	if second.Name != "Второй" || second.Streams[0].URL != "http://cdn.example/live/2.ts" || second.Catchup != nil {
		t.Fatalf("unexpected second channel: %+v", second)
	}
	fallback := byID["stalker:portal:4"]
	if fallback.Name != "4" || fallback.Streams[0].URL != "http://cdn.example/live/4.m3u8" {
		t.Fatalf("unexpected fallback-name channel: %+v", fallback)
	}
	if _, exists := byID["stalker:portal:3"]; exists {
		t.Fatal("channel without http stream URL must be skipped")
	}

	// Headers must follow the Stalker STB protocol exactly.
	captured.mu.Lock()
	defer captured.mu.Unlock()
	if len(captured.handshake) != 1 || len(captured.channels) != 1 {
		t.Fatalf("requests handshake=%d channels=%d", len(captured.handshake), len(captured.channels))
	}
	wantCookie := "mac=" + stalkerTestMAC + "; stb_lang=en; timezone=Europe/Moscow"
	for _, headers := range []http.Header{captured.handshake[0], captured.channels[0]} {
		if headers.Get("Cookie") != wantCookie {
			t.Errorf("Cookie = %q, want %q", headers.Get("Cookie"), wantCookie)
		}
		if headers.Get("User-Agent") != stalkerUserAgent {
			t.Errorf("User-Agent = %q", headers.Get("User-Agent"))
		}
	}
	if got := captured.handshake[0].Get("Authorization"); got != "" {
		t.Errorf("handshake must not send Authorization, got %q", got)
	}
	if got := captured.channels[0].Get("Authorization"); got != "Bearer "+stalkerTestTok {
		t.Errorf("Authorization = %q", got)
	}
	if !strings.Contains(captured.queries[0], "type=stb") || !strings.Contains(captured.queries[0], "action=handshake") || !strings.Contains(captured.queries[0], "JsHttpRequest=1-xml") {
		t.Errorf("handshake query = %q", captured.queries[0])
	}
	if !strings.Contains(captured.queries[1], "type=itv") || !strings.Contains(captured.queries[1], "action=get_all_channels") {
		t.Errorf("channels query = %q", captured.queries[1])
	}
}

func TestStalkerSkipsMissingMACAndDisabled(t *testing.T) {
	server, captured := newStalkerTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("skipped stalker source must not be called")
	})
	service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour)
	env := map[string]string{} // STALKER_MAC missing
	service.SetStalkerSources([]manifest.IPTVStalkerSource{
		{ID: "a", BaseURL: server.URL, MACEnv: "STALKER_MAC", Enabled: true},
		{ID: "b", BaseURL: server.URL, MACEnv: "", Enabled: true},
		{ID: "c", BaseURL: server.URL, MACEnv: "STALKER_MAC", Enabled: false},
		{ID: "d", BaseURL: "REPLACE_WITH_PORTAL", MACEnv: "STALKER_MAC", Enabled: true},
	}, func(key string) string { return env[key] })
	if service.ActiveSources() != 0 {
		t.Fatalf("active sources = %d, want 0", service.ActiveSources())
	}
	service.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "a", BaseURL: server.URL, MACEnv: "STALKER_MAC", Enabled: true}}, nil)
	if service.ActiveSources() != 0 {
		t.Fatal("nil env must skip stalker sources")
	}
	captured.mu.Lock()
	defer captured.mu.Unlock()
	if len(captured.queries) != 0 {
		t.Fatalf("unexpected network calls: %v", captured.queries)
	}
}

func TestStalkerInvalidResponsesSkipSilently(t *testing.T) {
	cases := []struct {
		name    string
		handler func(w http.ResponseWriter, r *http.Request)
		calls   int
	}{
		{
			name: "empty token",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"js":{}}`))
			},
			calls: 1,
		},
		{
			name: "invalid handshake json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`<html>login</html>`))
			},
			calls: 1,
		},
		{
			name: "invalid channels json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("action") == "handshake" {
					_, _ = w.Write([]byte(`{"js":{"token":"t"}}`))
					return
				}
				_, _ = w.Write([]byte(`not json`))
			},
			calls: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, captured := newStalkerTestServer(t, tc.handler)
			service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour)
			service.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "p", BaseURL: server.URL, MACEnv: "MAC", Enabled: true}},
				func(string) string { return stalkerTestMAC })
			channels, err := service.Channels(context.Background())
			if err != nil || len(channels) != 0 {
				t.Fatalf("invalid response must skip silently: channels=%d err=%v", len(channels), err)
			}
			captured.mu.Lock()
			defer captured.mu.Unlock()
			if len(captured.queries) != tc.calls {
				t.Fatalf("calls = %d, want %d", len(captured.queries), tc.calls)
			}
		})
	}
}

func TestStalkerErrorsPartialFailureAndRedaction(t *testing.T) {
	bad, _ := newStalkerTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	m3uServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(playlistA))
	}))
	defer m3uServer.Close()

	service := NewService([]manifest.IPTVPlaylist{{ID: "primary", Priority: 1, URL: m3uServer.URL + "/a.m3u", Enabled: true}},
		func(rawURL string) *http.Client {
			if strings.HasPrefix(rawURL, m3uServer.URL) {
				return m3uServer.Client()
			}
			return bad.Client()
		}, time.Hour)
	service.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "bad", BaseURL: bad.URL, MACEnv: "MAC", Enabled: true}},
		func(string) string { return stalkerTestMAC })
	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("partial failure must succeed: %v", err)
	}
	if len(channels) != 3 {
		t.Fatalf("channels = %d, want 3 from playlist: %+v", len(channels), channels)
	}

	onlyBad := NewService(nil, func(string) *http.Client { return bad.Client() }, time.Hour)
	onlyBad.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "bad", BaseURL: bad.URL, MACEnv: "MAC", Enabled: true}},
		func(string) string { return stalkerTestMAC })
	_, err = onlyBad.Channels(context.Background())
	if err == nil {
		t.Fatal("all-failed stalker must return error")
	}
	if strings.Contains(err.Error(), stalkerTestMAC) {
		t.Fatalf("error leaks MAC: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("error must include HTTP status: %v", err)
	}
}

func TestStalkerChannelsEndpointError(t *testing.T) {
	const secretToken = "stk-bearer-9"
	server, _ := newStalkerTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("action") == "handshake" {
			_, _ = w.Write([]byte(`{"js":{"token":"` + secretToken + `"}}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	})
	service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour)
	service.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "p", BaseURL: server.URL, MACEnv: "MAC", Enabled: true}},
		func(string) string { return stalkerTestMAC })
	_, err := service.Channels(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("err = %v, want HTTP 403 error", err)
	}
	if strings.Contains(err.Error(), secretToken) || strings.Contains(err.Error(), stalkerTestMAC) {
		t.Fatalf("error leaks secrets: %v", err)
	}
}

func TestStalkerTimeout(t *testing.T) {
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
	service.SetStalkerSources([]manifest.IPTVStalkerSource{{ID: "slow", BaseURL: server.URL, MACEnv: "MAC", Enabled: true}},
		func(string) string { return stalkerTestMAC })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err := service.Channels(ctx)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if strings.Contains(err.Error(), stalkerTestMAC) {
		t.Fatalf("error leaks MAC: %v", err)
	}
}

func TestExtractStalkerStreamURL(t *testing.T) {
	cases := map[string]string{
		"ffmpeg http://cdn.example/live/1.m3u8":            "http://cdn.example/live/1.m3u8",
		"ffmpeg  https://cdn.example/live/2.ts ":           "https://cdn.example/live/2.ts",
		`ffmpeg "http://cdn.example/live/3.m3u8"`:          "http://cdn.example/live/3.m3u8",
		"ffmpeg http://cdn.example/1.m3u8|User-Agent=Test": "http://cdn.example/1.m3u8",
		"ffmpeg rtmp://cdn.example/live/1":                 "",
		"":                                                 "",
	}
	for cmd, want := range cases {
		if got := extractStalkerStreamURL(cmd); got != want {
			t.Errorf("extractStalkerStreamURL(%q) = %q, want %q", cmd, got, want)
		}
	}
}
