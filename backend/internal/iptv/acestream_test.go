package iptv

import (
	"context"
	"encoding/json"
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

const testAceID = "0123456789abcdef0123456789abcdef01234567"

type aceRequestRecord struct {
	path        string
	contentType string
	body        map[string]any
}

func newAceTestServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body map[string]any)) (*httptest.Server, func() []aceRequestRecord) {
	t.Helper()
	var mu sync.Mutex
	records := make([]aceRequestRecord, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		mu.Lock()
		records = append(records, aceRequestRecord{path: r.URL.Path, contentType: r.Header.Get("Content-Type"), body: body})
		mu.Unlock()
		handler(w, r, body)
	}))
	t.Cleanup(server.Close)
	return server, func() []aceRequestRecord {
		mu.Lock()
		defer mu.Unlock()
		out := make([]aceRequestRecord, len(records))
		copy(out, records)
		return out
	}
}

func TestAceStreamStartSuccessLocalEngine(t *testing.T) {
	var server *httptest.Server
	server, records := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
		}
		if r.URL.Path != "/ace/start" {
			t.Errorf("path = %s, want /ace/start", r.URL.Path)
		}
		if body["id"] != testAceID || body["format"] != "hls" {
			t.Errorf("unexpected start body: %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"play_url":   server.URL + "/hls/session-1/index.m3u8",
			"session_id": "sess-1",
		})
	})
	engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL, Timeout: 5 * time.Second})
	if !engine.Enabled() {
		t.Fatal("engine must be enabled")
	}
	playURL, err := engine.Start(context.Background(), testAceID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	want := server.URL + "/hls/session-1/index.m3u8"
	if playURL != want {
		t.Fatalf("playURL = %q, want %q", playURL, want)
	}
	recs := records()
	if len(recs) != 1 || recs[0].path != "/ace/start" {
		t.Fatalf("records = %+v", recs)
	}
}

func TestAceStreamResponseFieldAliasesAndRelativeURLs(t *testing.T) {
	t.Run("url field resolved against endpoint", func(t *testing.T) {
		var server *httptest.Server
		server, _ = newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"url":"/ace/hls/abc.m3u8"}`))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		playURL, err := engine.Start(context.Background(), testAceID)
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		if playURL != server.URL+"/ace/hls/abc.m3u8" {
			t.Fatalf("playURL = %q", playURL)
		}
	})

	t.Run("hls field relative joined with HLSPrefix", func(t *testing.T) {
		var server *httptest.Server
		server, _ = newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"hls":"streams/abc/index.m3u8"}`))
		})
		prefixServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		defer prefixServer.Close()
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL, HLSPrefix: prefixServer.URL + "/hls-prefix/"})
		playURL, err := engine.Start(context.Background(), testAceID)
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		want := prefixServer.URL + "/hls-prefix/streams/abc/index.m3u8"
		if playURL != want {
			t.Fatalf("playURL = %q, want %q", playURL, want)
		}
	})

	t.Run("play_url field wins over url/hls", func(t *testing.T) {
		var server *httptest.Server
		server, _ = newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"play_url":"https://cdn.example/1.m3u8","url":"https://cdn.example/2.m3u8","hls":"https://cdn.example/3.m3u8"}`))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		playURL, err := engine.Start(context.Background(), testAceID)
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		if playURL != "https://cdn.example/1.m3u8" {
			t.Fatalf("playURL = %q", playURL)
		}
	})
}

func TestAceStreamErrors(t *testing.T) {
	t.Run("invalid id rejected before any request", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
		}))
		defer server.Close()
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		for _, id := range []string{"", "short", strings.Repeat("a", 65), "bad-id-with-dashes-123456"} {
			if _, err := engine.Start(context.Background(), id); !errors.Is(err, ErrAceStreamInvalidID) {
				t.Fatalf("id %q: err = %v, want ErrAceStreamInvalidID", id, err)
			}
		}
		if calls.Load() != 0 {
			t.Fatalf("invalid ids must not reach engine, calls=%d", calls.Load())
		}
	})

	t.Run("disabled engine", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("disabled engine must not be called")
		}))
		defer server.Close()
		engine := NewAceStream(AceStreamConfig{Enabled: false, Endpoint: server.URL})
		if engine.Enabled() {
			t.Fatal("disabled engine reported enabled")
		}
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
	})

	t.Run("5xx response", func(t *testing.T) {
		server, _ := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("engine down"))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		_, err := engine.Start(context.Background(), testAceID)
		if !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
		if !strings.Contains(err.Error(), "502") {
			t.Fatalf("error must mention HTTP status: %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL, Timeout: 40 * time.Millisecond})
		started := time.Now()
		_, err := engine.Start(context.Background(), testAceID)
		if !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want wrapped context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("timeout took %v", elapsed)
		}
	})

	t.Run("bad json", func(t *testing.T) {
		server, _ := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte("<html>not json</html>"))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
	})

	t.Run("empty play url stops session", func(t *testing.T) {
		var server *httptest.Server
		server, records := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			switch r.URL.Path {
			case "/ace/start":
				_, _ = w.Write([]byte(`{"play_url":"","session_id":"sess-empty"}`))
			case "/ace/stop":
				_, _ = w.Write([]byte(`{"ok":true}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
		recs := records()
		if len(recs) != 2 || recs[1].path != "/ace/stop" || recs[1].body["session_id"] != "sess-empty" {
			t.Fatalf("expected best-effort stop with session_id, records=%+v", recs)
		}
	})
}

func TestAceStreamSSRFValidation(t *testing.T) {
	t.Run("private host other than engine rejected and session stopped", func(t *testing.T) {
		var server *httptest.Server
		server, records := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			switch r.URL.Path {
			case "/ace/start":
				_, _ = w.Write([]byte(`{"play_url":"http://127.0.0.2:9/evil.m3u8","session_id":42}`))
			case "/ace/stop":
				_, _ = w.Write([]byte(`{}`))
			}
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
		recs := records()
		if len(recs) != 2 || recs[1].path != "/ace/stop" || recs[1].body["session_id"] != "42" {
			t.Fatalf("expected numeric session_id stop, records=%+v", recs)
		}
	})

	t.Run("other local port on same host rejected", func(t *testing.T) {
		server, _ := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"play_url":"http://127.0.0.1:9/other-service.m3u8"}`))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
	})

	t.Run("non-http scheme rejected", func(t *testing.T) {
		server, _ := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"play_url":"ftp://cdn.example/stream.m3u8"}`))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		if _, err := engine.Start(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
			t.Fatalf("err = %v, want ErrAceStreamUnavailable", err)
		}
	})

	t.Run("public host allowed", func(t *testing.T) {
		server, _ := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, _ = w.Write([]byte(`{"play_url":"https://cdn.example.com/live/stream.m3u8"}`))
		})
		engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
		playURL, err := engine.Start(context.Background(), testAceID)
		if err != nil || playURL != "https://cdn.example.com/live/stream.m3u8" {
			t.Fatalf("Start = %q, %v", playURL, err)
		}
	})
}

func TestAceStreamStopPayloads(t *testing.T) {
	server, records := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	engine := NewAceStream(AceStreamConfig{Enabled: true, Endpoint: server.URL})
	if err := engine.Stop(context.Background(), testAceID, ""); err != nil {
		t.Fatalf("Stop by id: %v", err)
	}
	if err := engine.Stop(context.Background(), testAceID, "sess-9"); err != nil {
		t.Fatalf("Stop by session: %v", err)
	}
	recs := records()
	if len(recs) != 2 {
		t.Fatalf("records = %+v", recs)
	}
	if recs[0].path != "/ace/stop" || recs[0].body["id"] != testAceID {
		t.Fatalf("stop by id payload = %+v", recs[0])
	}
	if _, hasID := recs[1].body["id"]; hasID || recs[1].body["session_id"] != "sess-9" {
		t.Fatalf("stop by session payload = %+v", recs[1])
	}
}

func TestParseM3UAceStreamChannels(t *testing.T) {
	input := `#EXTM3U
#EXTINF:-1 tvg-id="ace1.ru" group-title="Кино",AceStream Канал
acestream://0123456789abcdef0123456789abcdef01234567
#EXTINF:-1 group-title="Кино",AceStream Query
acestream://?id=abcdef0123456789abcdef0123456789abcd
#EXTINF:-1 group-title="Кино",AceStream Invalid
acestream://too-short
#EXTINF:-1 group-title="Кино",Обычный
https://stream.example/ok.m3u8
`
	channels, err := ParseM3U(strings.NewReader(input), "pl1", 1)
	if err != nil {
		t.Fatalf("ParseM3U: %v", err)
	}
	if len(channels) != 3 {
		t.Fatalf("channels = %d, want 3: %+v", len(channels), channels)
	}
	first := channels[0]
	if first.AceStreamID != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("ace id = %q", first.AceStreamID)
	}
	if len(first.Streams) != 1 || first.Streams[0].URL != "acestream://0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("acestream URL must be preserved in streams: %+v", first.Streams)
	}
	if first.ID != "epg:ace1.ru" {
		t.Fatalf("id = %q", first.ID)
	}
	second := channels[1]
	if second.AceStreamID != "abcdef0123456789abcdef0123456789abcd" || second.Streams[0].URL != "acestream://?id=abcdef0123456789abcdef0123456789abcd" {
		t.Fatalf("query acestream channel = %+v", second)
	}
	if channels[2].AceStreamID != "" || channels[2].Streams[0].URL != "https://stream.example/ok.m3u8" {
		t.Fatalf("plain channel = %+v", channels[2])
	}
	if channels[0].HasAceStream {
		t.Fatal("ParseM3U cannot know engine state; HasAceStream must stay false")
	}
}

func TestServiceAceStreamIntegration(t *testing.T) {
	var engine *httptest.Server
	engine, records := newAceTestServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		switch r.URL.Path {
		case "/ace/start":
			_, _ = w.Write([]byte(`{"play_url":"` + engine.URL + `/hls/live/index.m3u8","session_id":"s1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	playlist := "#EXTM3U\n#EXTINF:-1 group-title=\"Кино\",AceStream Фильм HD\nacestream://" + testAceID + "\n"
	var playlistCalls atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list.m3u" {
			playlistCalls.Add(1)
			_, _ = w.Write([]byte(playlist))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer cdn.Close()

	service := NewService([]manifest.IPTVPlaylist{
		{ID: "main", Priority: 1, URL: cdn.URL + "/list.m3u", Enabled: true},
	}, func(string) *http.Client { return cdn.Client() }, time.Hour)
	service.SetAceStream(AceStreamConfig{Enabled: true, Endpoint: engine.URL})

	channels, err := service.Channels(context.Background())
	if err != nil || len(channels) != 1 {
		t.Fatalf("Channels: %d, %v", len(channels), err)
	}
	if channels[0].AceStreamID != testAceID || !channels[0].HasAceStream {
		t.Fatalf("channel = %+v", channels[0])
	}

	// Disabling the engine flips has_acestream on the cached channel list
	// without refetching playlists.
	service.SetAceStream(AceStreamConfig{Enabled: false, Endpoint: engine.URL})
	callsBefore := playlistCalls.Load()
	channels, err = service.Channels(context.Background())
	if err != nil || len(channels) != 1 {
		t.Fatalf("Channels after disable: %d, %v", len(channels), err)
	}
	if channels[0].HasAceStream || channels[0].AceStreamID != testAceID {
		t.Fatalf("disabled engine channel = %+v", channels[0])
	}
	if playlistCalls.Load() != callsBefore {
		t.Fatal("engine toggle must not refetch playlists")
	}

	service.SetAceStream(AceStreamConfig{Enabled: true, Endpoint: engine.URL})
	playURL, err := service.StartAceStream(context.Background(), testAceID)
	if err != nil {
		t.Fatalf("StartAceStream: %v", err)
	}
	if playURL != engine.URL+"/hls/live/index.m3u8" {
		t.Fatalf("playURL = %q", playURL)
	}
	if recs := records(); len(recs) != 1 || recs[0].body["id"] != testAceID {
		t.Fatalf("engine records = %+v", recs)
	}

	unconfigured := NewService(nil, nil, 0)
	if _, err := unconfigured.StartAceStream(context.Background(), testAceID); !errors.Is(err, ErrAceStreamUnavailable) {
		t.Fatalf("unconfigured StartAceStream err = %v", err)
	}
}

func TestAceStreamConfigFromManifest(t *testing.T) {
	cfg := AceStreamConfigFromManifest(manifest.AceStreamEngine{
		Enabled:   true,
		Endpoint:  "http://acestream:6878",
		HLSPrefix: "http://acestream:6878/hls",
		TimeoutMS: 4500,
	})
	if !cfg.Enabled || cfg.Endpoint != "http://acestream:6878" || cfg.HLSPrefix != "http://acestream:6878/hls" || cfg.Timeout != 4500*time.Millisecond {
		t.Fatalf("cfg = %+v", cfg)
	}
}
