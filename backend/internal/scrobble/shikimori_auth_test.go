package scrobble

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// shikimoriStub emulates the Shikimori endpoints used by the scrobbling
// service: POST /oauth/token, GET /api/users/whoami and POST
// /api/v2/user_rates (which only accepts the configured valid access token).
type shikimoriStub struct {
	*httptest.Server

	mu            sync.Mutex
	barrier       *sync.Cond
	validAccess   string
	nextAccess    string
	nextRefresh   string
	expiresIn     int
	whoamiID      int
	whoamiStatus  int
	refreshStatus int
	refreshDelay  time.Duration
	// staleBarrier, when > 0, holds every rejected user_rates request until
	// that many stale requests have arrived, so a concurrency test can make
	// sure all callers hit the stale token before the first 401 triggers the
	// refresh (otherwise a late goroutine may already see the fresh token).
	staleBarrier int
	tokenCalls   int
	whoamiCalls  int
	rateCalls    int
	rateRejected int
	lastForm     url.Values
	lastAuth     string
	lastRateBody []byte
}

func newShikimoriStub(t *testing.T) *shikimoriStub {
	t.Helper()
	stub := &shikimoriStub{
		validAccess:   "fresh-access",
		nextAccess:    "fresh-access",
		nextRefresh:   "fresh-refresh",
		expiresIn:     3600,
		whoamiID:      1923246,
		whoamiStatus:  http.StatusOK,
		refreshStatus: http.StatusOK,
	}
	stub.barrier = sync.NewCond(&stub.mu)
	stub.Server = httptest.NewServer(http.HandlerFunc(stub.handle))
	t.Cleanup(stub.Close)
	return stub
}

func (s *shikimoriStub) handle(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/oauth/token":
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		s.mu.Lock()
		s.tokenCalls++
		s.lastForm = form
		delay := s.refreshDelay
		status := s.refreshStatus
		access, refresh, expiresIn := s.nextAccess, s.nextRefresh, s.expiresIn
		s.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  access,
			"refresh_token": refresh,
			"token_type":    "Bearer",
			"expires_in":    expiresIn,
			"scope":         "user_rates",
		})
	case r.Method == http.MethodGet && r.URL.Path == "/api/users/whoami":
		s.mu.Lock()
		s.whoamiCalls++
		status, id := s.whoamiStatus, s.whoamiID
		s.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "nickname": "tester"})
	case r.Method == http.MethodPost && r.URL.Path == "/api/v2/user_rates":
		raw, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		s.mu.Lock()
		s.rateCalls++
		s.lastAuth = auth
		s.lastRateBody = raw
		valid := "Bearer " + s.validAccess
		if auth != valid {
			s.rateRejected++
			limit := s.staleBarrier
			for limit > 0 && s.rateRejected < limit {
				s.barrier.Wait()
			}
			if limit > 0 {
				s.barrier.Broadcast()
			}
			s.mu.Unlock()
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		s.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeShikimoriTokenFile(t *testing.T, path string, tf shikimoriTokenFile) {
	t.Helper()
	data, err := json.Marshal(tf)
	if err != nil {
		t.Fatalf("marshal token file: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
}

func TestShikimoriRefreshesTokenOnUnauthorizedAndPersistsIt(t *testing.T) {
	stub := newShikimoriStub(t)
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tokenFile := filepath.Join(t.TempDir(), "nested", "shikimori_token.json")
	opts := Options{
		Enabled:               true,
		ShikimoriBaseURL:      stub.URL,
		ShikimoriToken:        "stale-access",
		ShikimoriRefreshToken: "old-refresh",
		ShikimoriClientID:     "client-id",
		ShikimoriClientSecret: "client-secret",
		ShikimoriTokenFile:    tokenFile,
		Now:                   func() time.Time { return now },
	}
	svc := New(opts)
	res, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err != nil || !res.Sent || res.Skipped {
		t.Fatalf("Scrobble = %+v, %v, want sent", res, err)
	}
	stub.mu.Lock()
	tokenCalls, rateCalls, rejected := stub.tokenCalls, stub.rateCalls, stub.rateRejected
	form, lastAuth := stub.lastForm, stub.lastAuth
	stub.mu.Unlock()
	if tokenCalls != 1 || rateCalls != 2 || rejected != 1 {
		t.Fatalf("calls token=%d rate=%d rejected=%d, want 1/2/1", tokenCalls, rateCalls, rejected)
	}
	for key, want := range map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     "client-id",
		"client_secret": "client-secret",
		"refresh_token": "old-refresh",
	} {
		if got := form.Get(key); got != want {
			t.Fatalf("refresh form %s = %q, want %q", key, got, want)
		}
	}
	if lastAuth != "Bearer fresh-access" {
		t.Fatalf("retry Authorization = %q, want Bearer fresh-access", lastAuth)
	}

	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatalf("token file: %v", err)
	}
	var tf shikimoriTokenFile
	if err := json.Unmarshal(raw, &tf); err != nil {
		t.Fatalf("token file json: %v", err)
	}
	if tf.AccessToken != "fresh-access" || tf.RefreshToken != "fresh-refresh" || !tf.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("token file = %+v, want rotated pair with expires_at %v", tf, now.Add(time.Hour))
	}

	// A fresh Service (process restart) seeded with the stale env tokens must
	// pick up the rotated pair from the file without calling /oauth/token.
	stub.mu.Lock()
	stub.rateCalls, stub.rateRejected = 0, 0
	stub.mu.Unlock()
	restarted := New(opts)
	if res, err := restarted.Scrobble(context.Background(), validShikimoriStop()); err != nil || !res.Sent {
		t.Fatalf("restarted Scrobble = %+v, %v, want sent", res, err)
	}
	stub.mu.Lock()
	tokenCalls, rateCalls, rejected, lastAuth = stub.tokenCalls, stub.rateCalls, stub.rateRejected, stub.lastAuth
	stub.mu.Unlock()
	if tokenCalls != 1 || rateCalls != 1 || rejected != 0 {
		t.Fatalf("restart calls token=%d rate=%d rejected=%d, want 1/1/0", tokenCalls, rateCalls, rejected)
	}
	if lastAuth != "Bearer fresh-access" {
		t.Fatalf("restart Authorization = %q, want Bearer fresh-access", lastAuth)
	}
}

func TestShikimoriRefreshesExpiredTokenBeforeRequest(t *testing.T) {
	stub := newShikimoriStub(t)
	stub.validAccess = "fresh-expired"
	stub.nextAccess = "fresh-expired"
	stub.nextRefresh = "refresh-3"
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tokenFile := filepath.Join(t.TempDir(), "shikimori_token.json")
	writeShikimoriTokenFile(t, tokenFile, shikimoriTokenFile{
		AccessToken:  "expired-access",
		RefreshToken: "refresh-2",
		ExpiresAt:    now.Add(-time.Hour),
	})
	svc := New(Options{
		Enabled:               true,
		ShikimoriBaseURL:      stub.URL,
		ShikimoriClientID:     "client-id",
		ShikimoriClientSecret: "client-secret",
		ShikimoriTokenFile:    tokenFile,
		Now:                   func() time.Time { return now },
	})
	enabled, providers := svc.Status()
	if !enabled || len(providers) != 2 || !providers[1].Configured {
		t.Fatalf("Status = %v, %+v, want enabled with shikimori configured from token file", enabled, providers)
	}
	res, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v, want sent", res, err)
	}
	stub.mu.Lock()
	tokenCalls, rateCalls, rejected, lastAuth := stub.tokenCalls, stub.rateCalls, stub.rateRejected, stub.lastAuth
	stub.mu.Unlock()
	if tokenCalls != 1 || rateCalls != 1 || rejected != 0 {
		t.Fatalf("calls token=%d rate=%d rejected=%d, want 1/1/0 (proactive refresh)", tokenCalls, rateCalls, rejected)
	}
	if lastAuth != "Bearer fresh-expired" {
		t.Fatalf("Authorization = %q, want Bearer fresh-expired", lastAuth)
	}
}

func TestShikimoriRefreshOnlyConfigurationRefreshesOnDemand(t *testing.T) {
	stub := newShikimoriStub(t)
	svc := New(Options{
		Enabled:               true,
		ShikimoriBaseURL:      stub.URL,
		ShikimoriRefreshToken: "refresh-only",
		ShikimoriClientID:     "client-id",
		ShikimoriClientSecret: "client-secret",
		ShikimoriTokenFile:    filepath.Join(t.TempDir(), "shikimori_token.json"),
	})
	enabled, providers := svc.Status()
	if !enabled || !providers[1].Configured {
		t.Fatalf("Status = %v, %+v, want shikimori configured with refresh token only", enabled, providers)
	}
	res, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v, want sent", res, err)
	}
	stub.mu.Lock()
	tokenCalls, rateCalls, rejected, form := stub.tokenCalls, stub.rateCalls, stub.rateRejected, stub.lastForm
	stub.mu.Unlock()
	if tokenCalls != 1 || rateCalls != 1 || rejected != 0 {
		t.Fatalf("calls token=%d rate=%d rejected=%d, want 1/1/0", tokenCalls, rateCalls, rejected)
	}
	if form.Get("refresh_token") != "refresh-only" || form.Get("grant_type") != "refresh_token" {
		t.Fatalf("refresh form = %v", form)
	}
}

func TestShikimoriWhoamiResolvesMissingUserID(t *testing.T) {
	stub := newShikimoriStub(t)
	svc := New(Options{
		Enabled:          true,
		ShikimoriBaseURL: stub.URL,
		ShikimoriToken:   "fresh-access",
	})
	req := validShikimoriStop()
	req.ShikimoriUserID = 0
	for i := 0; i < 2; i++ {
		res, err := svc.Scrobble(context.Background(), req)
		if err != nil || !res.Sent {
			t.Fatalf("Scrobble #%d = %+v, %v, want sent", i, res, err)
		}
	}
	stub.mu.Lock()
	whoamiCalls, rateCalls, raw := stub.whoamiCalls, stub.rateCalls, stub.lastRateBody
	stub.mu.Unlock()
	if whoamiCalls != 1 || rateCalls != 2 {
		t.Fatalf("calls whoami=%d rate=%d, want 1/2 (user id cached)", whoamiCalls, rateCalls)
	}
	top := decodeJSONMap(t, raw)
	rate, ok := top["user_rate"].(map[string]any)
	if !ok {
		t.Fatalf("user_rate missing: %s", raw)
	}
	if rate["user_id"] != float64(1923246) {
		t.Fatalf("user_id = %v, want resolved 1923246", rate["user_id"])
	}
}

func TestShikimoriWhoamiUnauthorizedWithoutRefreshReturnsTokenError(t *testing.T) {
	stub := newShikimoriStub(t)
	stub.whoamiStatus = http.StatusUnauthorized
	svc := New(Options{
		Enabled:          true,
		ShikimoriBaseURL: stub.URL,
		ShikimoriToken:   "fresh-access",
	})
	req := validShikimoriStop()
	req.ShikimoriUserID = 0
	_, err := svc.Scrobble(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "Shikimori отклонил токен (HTTP 401)") {
		t.Fatalf("err = %v, want rejected-token error", err)
	}
}

func TestShikimoriRefreshRejectedReturnsTokenErrorWithoutSecrets(t *testing.T) {
	stub := newShikimoriStub(t)
	stub.refreshStatus = http.StatusBadRequest
	svc := New(Options{
		Enabled:               true,
		ShikimoriBaseURL:      stub.URL,
		ShikimoriToken:        "stale-access",
		ShikimoriRefreshToken: "old-refresh",
		ShikimoriClientID:     "client-id",
		ShikimoriClientSecret: "client-secret",
		ShikimoriTokenFile:    filepath.Join(t.TempDir(), "shikimori_token.json"),
	})
	_, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err == nil || !strings.Contains(err.Error(), "Shikimori отклонил токен (HTTP 401)") {
		t.Fatalf("err = %v, want rejected-token error", err)
	}
	for _, secret := range []string{"stale-access", "old-refresh", "client-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaks secret %q: %v", secret, err)
		}
	}
	stub.mu.Lock()
	tokenCalls := stub.tokenCalls
	stub.mu.Unlock()
	if tokenCalls != 1 {
		t.Fatalf("tokenCalls = %d, want 1", tokenCalls)
	}
}

func TestShikimoriConcurrentScrobblesRefreshOnce(t *testing.T) {
	const n = 8
	stub := newShikimoriStub(t)
	stub.refreshDelay = 30 * time.Millisecond
	// Hold the 401 answers until all n stale requests are in flight, so every
	// caller deterministically hits the stale token before the refresh starts.
	stub.staleBarrier = n
	svc := New(Options{
		Enabled:               true,
		ShikimoriBaseURL:      stub.URL,
		ShikimoriToken:        "stale-access",
		ShikimoriRefreshToken: "old-refresh",
		ShikimoriClientID:     "client-id",
		ShikimoriClientSecret: "client-secret",
		ShikimoriTokenFile:    filepath.Join(t.TempDir(), "shikimori_token.json"),
	})
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := svc.Scrobble(context.Background(), validShikimoriStop())
			if err != nil {
				errs[i] = err
				return
			}
			if !res.Sent {
				errs[i] = fmt.Errorf("Scrobble #%d = %+v, want sent", i, res)
			}
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	stub.mu.Lock()
	tokenCalls, rateCalls, rejected := stub.tokenCalls, stub.rateCalls, stub.rateRejected
	stub.mu.Unlock()
	if tokenCalls != 1 {
		t.Fatalf("tokenCalls = %d, want 1 (single-flight refresh)", tokenCalls)
	}
	if rateCalls != 2*n || rejected != n {
		t.Fatalf("rate calls=%d rejected=%d, want %d/%d", rateCalls, rejected, 2*n, n)
	}
}

func TestShikimoriMalformedTokenFileFallsBackToEnvToken(t *testing.T) {
	stub := newShikimoriStub(t)
	tokenFile := filepath.Join(t.TempDir(), "shikimori_token.json")
	if err := os.WriteFile(tokenFile, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write malformed token file: %v", err)
	}
	svc := New(Options{
		Enabled:            true,
		ShikimoriBaseURL:   stub.URL,
		ShikimoriToken:     "fresh-access",
		ShikimoriTokenFile: tokenFile,
	})
	res, err := svc.Scrobble(context.Background(), validShikimoriStop())
	if err != nil || !res.Sent {
		t.Fatalf("Scrobble = %+v, %v, want sent", res, err)
	}
	stub.mu.Lock()
	tokenCalls, rateCalls := stub.tokenCalls, stub.rateCalls
	stub.mu.Unlock()
	if tokenCalls != 0 || rateCalls != 1 {
		t.Fatalf("calls token=%d rate=%d, want 0/1", tokenCalls, rateCalls)
	}
}
