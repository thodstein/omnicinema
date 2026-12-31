package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/scrobble"
	"github.com/thodstein/omnicinema/backend/internal/syncplay"
)

func newScrobbleTestRouter(svc *scrobble.Service) *gin.Engine {
	router := gin.New()
	logger := zap.NewNop()
	holder := NewScrobbleHolder(svc)
	router.GET("/api/v1/scrobble/status", scrobbleStatusHandler(holder, logger))
	router.POST("/api/v1/scrobble", scrobblePostHandler(holder, logger))
	return router
}

func scrobbleRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestScrobbleStatusNilService(t *testing.T) {
	router := newScrobbleTestRouter(nil)
	rec := scrobbleRequest(t, router, http.MethodGet, "/api/v1/scrobble/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload struct {
		Enabled   bool                      `json:"enabled"`
		Providers []scrobble.ProviderStatus `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Enabled {
		t.Fatalf("enabled = true for nil service")
	}
	if len(payload.Providers) != 0 {
		t.Fatalf("providers = %v, want empty", payload.Providers)
	}
}

func TestScrobbleStatusConfiguredProviders(t *testing.T) {
	svc := scrobble.New(scrobble.Options{
		Enabled:          true,
		TraktBaseURL:     "https://api.trakt.tv",
		TraktClientID:    "client-id",
		TraktAccessToken: "secret-token",
	})
	router := newScrobbleTestRouter(svc)
	rec := scrobbleRequest(t, router, http.MethodGet, "/api/v1/scrobble/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload struct {
		Enabled   bool                      `json:"enabled"`
		Providers []scrobble.ProviderStatus `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !payload.Enabled {
		t.Fatalf("enabled = false, want true")
	}
	configured := map[string]bool{}
	for _, p := range payload.Providers {
		configured[p.ID] = p.Configured
	}
	if !configured["trakt"] {
		t.Fatalf("trakt should be configured: %+v", payload.Providers)
	}
	if configured["shikimori"] {
		t.Fatalf("shikimori should not be configured: %+v", payload.Providers)
	}
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatalf("status leaked access token")
	}
}

func TestScrobblePostNilService(t *testing.T) {
	router := newScrobbleTestRouter(nil)
	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble", `{}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestScrobblePostValidationAndBodyLimit(t *testing.T) {
	svc := scrobble.New(scrobble.Options{Enabled: true})
	router := newScrobbleTestRouter(svc)

	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble", `{`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed json status = %d, want 400", rec.Code)
	}
	rec = scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble",
		`{"provider":"unknown","action":"start","media_type":"movie","title":"T","progress":10}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "провайдер") {
		t.Fatalf("error should mention provider: %s", rec.Body.String())
	}
	big := `{"provider":"trakt","action":"start","media_type":"movie","title":"` + strings.Repeat("a", maxJSONBodyBytes+1024) + `","progress":10}`
	rec = scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble", big)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", rec.Code)
	}
}

func TestScrobblePostDisabledSkips(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
	}))
	defer ts.Close()
	svc := scrobble.New(scrobble.Options{
		Enabled:          false,
		TraktBaseURL:     ts.URL,
		TraktClientID:    "client-id",
		TraktAccessToken: "token",
		Timeout:          2 * time.Second,
	})
	router := newScrobbleTestRouter(svc)
	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble",
		`{"provider":"trakt","action":"start","media_type":"movie","title":"Матрица","progress":12}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var result scrobble.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Sent || !result.Skipped || result.Reason != "not_configured" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if calls != 0 {
		t.Fatalf("disabled service made %d upstream calls", calls)
	}
}

func TestScrobblePostForwardsToTrakt(t *testing.T) {
	var gotPath, gotAuth, gotKey, gotVersion, gotUA string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("trakt-api-key")
		gotVersion = r.Header.Get("trakt-api-version")
		gotUA = r.Header.Get("User-Agent")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1,"action":"start","progress":42.5}`))
	}))
	defer ts.Close()
	svc := scrobble.New(scrobble.Options{
		Enabled:          true,
		TraktBaseURL:     ts.URL,
		TraktClientID:    "client-id",
		TraktAccessToken: "token-123",
		Timeout:          2 * time.Second,
	})
	router := newScrobbleTestRouter(svc)
	body := `{"provider":"trakt","action":"start","media_type":"movie","title":"Матрица","year":1999,"imdb_id":"tt0133093","tmdb_id":603,"progress":42.5}`
	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if gotPath != "/scrobble/start" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer token-123" || gotKey != "client-id" || gotVersion != "2" {
		t.Fatalf("headers auth=%q key=%q version=%q", gotAuth, gotKey, gotVersion)
	}
	if gotUA != "OmniCinema-Hub/1.0" {
		t.Fatalf("user-agent = %q", gotUA)
	}
	movie, _ := gotBody["movie"].(map[string]any)
	if movie == nil || movie["title"] != "Матрица" {
		t.Fatalf("movie payload = %v", gotBody)
	}
	if gotBody["progress"] != 42.5 {
		t.Fatalf("progress = %v", gotBody["progress"])
	}
	if strings.Contains(rec.Body.String(), "token-123") {
		t.Fatalf("response leaked token")
	}
	var result scrobble.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !result.Sent || result.Provider != "trakt" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestScrobblePostUpstreamFailureIs502WithoutSecrets(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()
	svc := scrobble.New(scrobble.Options{
		Enabled:          true,
		TraktBaseURL:     ts.URL,
		TraktClientID:    "client-id",
		TraktAccessToken: "super-secret",
		Timeout:          2 * time.Second,
	})
	router := newScrobbleTestRouter(svc)
	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble",
		`{"provider":"trakt","action":"pause","media_type":"movie","title":"Матрица","imdb_id":"tt0133093","progress":30}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "super-secret") || strings.Contains(rec.Body.String(), ts.URL) {
		t.Fatalf("error leaked secret or upstream URL: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Скробблинг") {
		t.Fatalf("expected Russian error, got %s", rec.Body.String())
	}
}

func TestScrobblePostEmptyBody(t *testing.T) {
	svc := scrobble.New(scrobble.Options{Enabled: true})
	router := newScrobbleTestRouter(svc)
	rec := scrobbleRequest(t, router, http.MethodPost, "/api/v1/scrobble", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty body status = %d, want 400", rec.Code)
	}
}

func TestScrobbleAndSyncPlayRoutesRequireBearer(t *testing.T) {
	router := NewRouter(Deps{
		Token:    "test-token",
		Scrobble: NewScrobbleHolder(scrobble.New(scrobble.Options{Enabled: true})),
		SyncPlay: syncplay.New(syncplay.Options{}),
	})
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/scrobble/status", ""},
		{http.MethodPost, "/api/v1/scrobble", `{}`},
		{http.MethodPost, "/api/v1/syncplay/rooms", `{}`},
		{http.MethodGet, "/api/v1/syncplay/rooms/ABC234", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without bearer = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/scrobble/status", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status with bearer = %d, body=%s", rec.Code, rec.Body.String())
	}

	create := httptest.NewRequest(http.MethodPost, "/api/v1/syncplay/rooms", strings.NewReader(`{"host_name":"Тест"}`))
	create.Header.Set("Authorization", "Bearer test-token")
	create.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, create)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create room with bearer = %d, body=%s", createRec.Code, createRec.Body.String())
	}
}

func TestScrobbleHandlerJSONContentType(t *testing.T) {
	svc := scrobble.New(scrobble.Options{Enabled: false})
	router := newScrobbleTestRouter(svc)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/scrobble",
		bytes.NewBufferString(`{"provider":"trakt","action":"stop","media_type":"episode","title":"Шоу","season":1,"episode":2,"progress":90}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
}
