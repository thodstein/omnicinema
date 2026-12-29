package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func postStop(router http.Handler, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/torrents/stop", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestTorrentStopMatrixAPI(t *testing.T) {
	const hash = "abcdef0123456789abcdef0123456789abcdef01"
	var mu sync.Mutex
	var dropped []string
	calls := 0
	torr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		if r.URL.Path != "/torrents" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Action string `json:"action"`
			Hash   string `json:"hash"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Action != "drop" {
			http.Error(w, "bad action", http.StatusBadRequest)
			return
		}
		mu.Lock()
		dropped = append(dropped, body.Hash)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer torr.Close()

	router := NewRouter(Deps{
		Token:    "test-token",
		Streamer: streams.NewStreamer(streams.NewTorrServer(torr.URL, torr.Client())),
	})

	// Unauthorized without Bearer.
	if rec := postStop(router, `{"hash":"`+hash+`"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("без токена status=%d, want 401", rec.Code)
	}
	if rec := postStop(router, `{"hash":"`+hash+`"}`, "wrong-token"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("неверный токен status=%d, want 401", rec.Code)
	}

	// Missing/invalid hash -> 400 and no TorrServer call.
	for _, body := range []string{
		`{}`,
		`{"hash":""}`,
		`{"hash":"short"}`,
		`{"hash":"bad hash!"}`,
		`{"hash":"` + strings.Repeat("a", 65) + `"}`,
		`not json`,
	} {
		rec := postStop(router, body, "test-token")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status=%d, want 400 (%s)", body, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("body %s: missing Russian error message: %s", body, rec.Body.String())
		}
	}
	mu.Lock()
	if calls != 0 {
		mu.Unlock()
		t.Fatalf("invalid requests must not reach TorrServer, calls=%d", calls)
	}
	mu.Unlock()

	// Valid stop with uppercase/whitespace hash: normalized to lowercase.
	rec := postStop(router, `{"hash":"  `+strings.ToUpper(hash)+`  "}`, "test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("stop status=%d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	if payload["stopped"] != true || payload["hash"] != hash {
		t.Fatalf("unexpected stop payload: %v", payload)
	}
	mu.Lock()
	if len(dropped) != 1 || dropped[0] != hash {
		mu.Unlock()
		t.Fatalf("TorrServer dropped hashes = %v, want [%s]", dropped, hash)
	}
	mu.Unlock()

	// Repeated stop stays idempotent (TorrServer accepts drop again).
	if rec := postStop(router, `{"hash":"`+hash+`"}`, "test-token"); rec.Code != http.StatusOK {
		t.Fatalf("repeat stop status=%d: %s", rec.Code, rec.Body.String())
	}

	// Oversized body -> 413.
	oversized := `{"hash":"` + strings.Repeat("a", 70<<10) + `"}`
	if rec := postStop(router, oversized, "test-token"); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status=%d, want 413", rec.Code)
	}
}

func TestTorrentStopLegacyAPI(t *testing.T) {
	const hash = "abcdef0123456789abcdef0123456789abcdef01"
	var mu sync.Mutex
	removed := ""
	torr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torrent/remove":
			var body struct {
				Hash string `json:"hash"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			removed = body.Hash
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer torr.Close()

	router := NewRouter(Deps{
		Token:    "test-token",
		Streamer: streams.NewStreamer(streams.NewTorrServer(torr.URL, torr.Client())),
	})
	rec := postStop(router, `{"hash":"`+hash+`"}`, "test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy stop status=%d: %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	gotRemoved := removed
	mu.Unlock()
	if gotRemoved != hash {
		t.Fatalf("legacy /torrent/remove hash = %q, want %q", gotRemoved, hash)
	}
	if payload := decode(t, rec); payload["stopped"] != true || payload["hash"] != hash {
		t.Fatalf("unexpected payload: %v", payload)
	}
}

func TestTorrentStopErrorsAndUnconfigured(t *testing.T) {
	const hash = "abcdef0123456789abcdef0123456789abcdef01"

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()
	router := NewRouter(Deps{
		Token:    "test-token",
		Streamer: streams.NewStreamer(streams.NewTorrServer(failing.URL, failing.Client())),
	})
	rec := postStop(router, `{"hash":"`+hash+`"}`, "test-token")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("TorrServer error status=%d, want 502 (%s)", rec.Code, rec.Body.String())
	}
	if payload := decode(t, rec); !strings.Contains(payload["error"].(string), "TorrServer") {
		t.Fatalf("502 error must be Russian TorrServer message: %v", payload)
	}

	// Streamer not configured -> 503.
	noStreamer := NewRouter(Deps{Token: "test-token"})
	if rec := postStop(noStreamer, `{"hash":"`+hash+`"}`, "test-token"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("без Streamer status=%d, want 503", rec.Code)
	}
	// Invalid hash still 400 before the unconfigured check.
	if rec := postStop(noStreamer, `{"hash":"bad"}`, "test-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("без Streamer + bad hash status=%d, want 400", rec.Code)
	}
}
