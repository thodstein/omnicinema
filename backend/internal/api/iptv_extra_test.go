package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/iptv"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const testAceContentID = "0123456789abcdef0123456789abcdef01234567"

func iptvTestServer(t *testing.T, aceStatus int, aceBody string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	starts := 0
	stops := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/playlist.m3u", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"ch1\",Канал Один\nhttp://example.invalid/1.m3u8\n"+
			"#EXTINF:-1,Аце канал\nacestream://"+testAceContentID+"\n")
	})
	mux.HandleFunc("/epg.xml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="ch1"><display-name>Канал Один</display-name></channel>
  <programme start="20270102180000 +0000" stop="20270102190000 +0000" channel="ch1">
    <title>Вечерние новости</title>
    <desc>Главные события дня</desc>
  </programme>
</tv>`)
	})
	mux.HandleFunc("/ace/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		starts++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(aceStatus)
		_, _ = io.WriteString(w, aceBody)
	})
	mux.HandleFunc("/ace/stop", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		stops++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(func() {
		server.Close()
		mu.Lock()
		defer mu.Unlock()
		if starts == 0 && aceStatus == http.StatusOK {
			t.Logf("acestream start was not called")
		}
		_ = stops
	})
	return server
}

func newIPTVTestRouter(t *testing.T, aceStatus int, aceBody string, engineEnabled bool, endpoint string) (*gin.Engine, *httptest.Server) {
	t.Helper()
	server := iptvTestServer(t, aceStatus, aceBody)
	svc := iptv.NewService(
		[]manifest.IPTVPlaylist{{ID: "test", Name: "Test", URL: server.URL + "/playlist.m3u", Enabled: true, Priority: 1}},
		func(string) *http.Client { return server.Client() },
		time.Hour,
	).WithEPGURLs([]string{server.URL + "/epg.xml"})
	aceEndpoint := server.URL
	if !engineEnabled {
		aceEndpoint = ""
	}
	svc.SetAceStream(iptv.AceStreamConfig{
		Enabled: engineEnabled, Endpoint: aceEndpoint, Timeout: 2 * time.Second,
	})
	router := NewRouter(Deps{Token: "secret-token", IPTV: svc, Logger: zap.NewNop()})
	return router, server
}

func TestIPTVExtraRoutesUnavailable(t *testing.T) {
	router := NewRouter(Deps{Token: "secret-token", Logger: zap.NewNop()})
	rec := doScopedRequest(router, http.MethodGet, "/api/v1/iptv/programs/search?q=новости", "secret-token", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("programs search without IPTV status = %d, want 503", rec.Code)
	}
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":"`+testAceContentID+`"}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("acestream start without IPTV status = %d, want 503", rec.Code)
	}
}

func TestIPTVChannelsAndProgramSearch(t *testing.T) {
	router, _ := newIPTVTestRouter(t, http.StatusOK, `{"play_url":"/ace/stream/1.m3u8","session_id":"s1"}`, true, "")

	rec := doScopedRequest(router, http.MethodGet, "/api/v1/iptv/channels", "secret-token", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("channels status = %d: %s", rec.Code, rec.Body.String())
	}
	var channelsPayload struct {
		Channels []iptv.Channel `json:"channels"`
		Total    int            `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &channelsPayload); err != nil {
		t.Fatalf("decode channels: %v", err)
	}
	if len(channelsPayload.Channels) != 2 {
		t.Fatalf("channels = %d, want 2 (body=%s)", len(channelsPayload.Channels), rec.Body.String())
	}
	aceFound := false
	for _, ch := range channelsPayload.Channels {
		if ch.AceStreamID == testAceContentID {
			aceFound = true
			if !ch.HasAceStream {
				t.Fatalf("acestream channel has_acestream = false: %+v", ch)
			}
		}
	}
	if !aceFound {
		t.Fatalf("acestream channel not found in %+v", channelsPayload.Channels)
	}
	if !strings.Contains(rec.Body.String(), `"has_acestream":true`) {
		t.Fatalf("channels JSON does not expose has_acestream: %s", rec.Body.String())
	}

	rec = doScopedRequest(router, http.MethodGet, "/api/v1/iptv/programs/search?q=новости", "secret-token", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("program search status = %d: %s", rec.Code, rec.Body.String())
	}
	var searchPayload struct {
		Items []iptv.ProgramHit `json:"items"`
		Total int               `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &searchPayload); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(searchPayload.Items) != 1 || searchPayload.Total != 1 {
		t.Fatalf("search items = %+v, want 1", searchPayload)
	}
	hit := searchPayload.Items[0]
	if hit.Title != "Вечерние новости" || hit.ChannelName != "Канал Один" || hit.ChannelID == "" {
		t.Fatalf("unexpected hit: %+v", hit)
	}

	rec = doScopedRequest(router, http.MethodGet, "/api/v1/iptv/programs/search?q=", "secret-token", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty query result = %d %s", rec.Code, rec.Body.String())
	}
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/iptv/programs/search?q=новости&limit=0", "secret-token", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit status = %d, want 400", rec.Code)
	}
	longQuery := strings.Repeat("а", 121)
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/iptv/programs/search?q="+longQuery, "secret-token", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("long query status = %d, want 400", rec.Code)
	}
}

func TestIPTVAceStreamStartRoutes(t *testing.T) {
	router, server := newIPTVTestRouter(t, http.StatusOK, `{"play_url":"/ace/stream/1.m3u8","session_id":"s1"}`, true, "")

	rec := doScopedRequest(router, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":"`+testAceContentID+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("acestream start status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	playURL, _ := payload["play_url"].(string)
	if !strings.HasPrefix(playURL, server.URL) || !strings.HasSuffix(playURL, "/ace/stream/1.m3u8") {
		t.Fatalf("play_url = %q, want resolved against %s", playURL, server.URL)
	}

	rec = doScopedRequest(router, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":""}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty id status = %d, want 400", rec.Code)
	}
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":"bad id!"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id status = %d, want 400", rec.Code)
	}
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed body status = %d, want 400", rec.Code)
	}

	disabledRouter, _ := newIPTVTestRouter(t, http.StatusOK, `{}`, false, "")
	rec = doScopedRequest(disabledRouter, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":"`+testAceContentID+`"}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled engine status = %d, want 503", rec.Code)
	}
	if msg, _ := decode(t, rec)["error"].(string); !strings.Contains(msg, "AceStream недоступен") {
		t.Fatalf("disabled engine error = %q", msg)
	}

	failingRouter, _ := newIPTVTestRouter(t, http.StatusInternalServerError, `engine error`, true, "")
	rec = doScopedRequest(failingRouter, http.MethodPost, "/api/v1/iptv/acestream/start", "secret-token", `{"id":"`+testAceContentID+`"}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("failing engine status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
}
