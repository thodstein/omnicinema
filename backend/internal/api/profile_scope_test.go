package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/profiles"
)

const (
	testKidsDeniedError = "активен детский профиль: стандартный профиль недоступен"
	testInvalidSession  = "недействительная или истёкшая сессия профиля"
)

func doScopedRequest(router http.Handler, method, path, bearer, body string, headers map[string]string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func issueProfileToken(t *testing.T, router http.Handler, profileType string) (string, map[string]any) {
	t.Helper()
	rec := doScopedRequest(router, http.MethodPost, "/api/v1/profiles/session", "secret-token",
		`{"profile_type":"`+profileType+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /profiles/session %s status = %d: %s", profileType, rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	token, _ := payload["token"].(string)
	if token == "" {
		t.Fatalf("POST /profiles/session %s returned empty token: %v", profileType, payload)
	}
	return token, payload
}

func profileHeaders(token string) map[string]string {
	return map[string]string{"X-Omni-Profile": token}
}

func assertRussianError(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	payload := decode(t, rec)
	message, _ := payload["error"].(string)
	if message != want {
		t.Fatalf("error = %q, want %q (body=%s)", message, want, rec.Body.String())
	}
}

func TestProfileSessionIssueAndValidation(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	// Bearer auth is still required.
	rec := doScopedRequest(router, http.MethodPost, "/api/v1/profiles/session", "", `{"profile_type":"kids"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("session without bearer status = %d, want 401", rec.Code)
	}

	// Invalid bodies are rejected with 400.
	for _, body := range []string{
		"",
		"{bad",
		`{}`,
		`{"profile_type":""}`,
		`{"profile_type":"adult"}`,
		`{"profile_type":"teen"}`,
		`{"profile_type":123}`,
	} {
		rec = doScopedRequest(router, http.MethodPost, "/api/v1/profiles/session", "secret-token", body, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q status = %d, want 400 (%s)", body, rec.Code, rec.Body.String())
		}
	}
	// Oversized body is rejected with 413 before parsing.
	oversized := `{"profile_type":"kids","padding":"` + strings.Repeat("a", 70<<10) + `"}`
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/profiles/session", "secret-token", oversized, nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized session body status = %d, want 413", rec.Code)
	}

	for _, profileType := range []string{"kids", "standard", " KIDS "} {
		token, payload := issueProfileToken(t, router, profileType)
		wantProfile := strings.ToLower(strings.TrimSpace(profileType))
		if payload["profile_type"] != wantProfile {
			t.Fatalf("profile_type = %v, want %q", payload["profile_type"], wantProfile)
		}
		expiresRaw, ok := payload["expires_at"].(string)
		if !ok || expiresRaw == "" {
			t.Fatalf("expires_at missing: %v", payload)
		}
		expiresAt, err := time.Parse(time.RFC3339, expiresRaw)
		if err != nil {
			t.Fatalf("expires_at %q is not RFC3339: %v", expiresRaw, err)
		}
		remaining := time.Until(expiresAt)
		if remaining <= 0 || remaining > profiles.DefaultTTL+time.Minute {
			t.Fatalf("expires_at %v not within default TTL %v", expiresAt, profiles.DefaultTTL)
		}
		if len(strings.Split(token, ".")) != 2 {
			t.Fatalf("token %q is not payload.signature", token)
		}
	}

	// Disabled profiles (no signing secret) => 503 with Russian error.
	disabled := NewRouter(Deps{
		Token:    "secret-token",
		Profiles: profiles.NewSessionManager("", time.Hour),
		Logger:   zap.NewNop(),
	})
	rec = doScopedRequest(disabled, http.MethodPost, "/api/v1/profiles/session", "secret-token", `{"profile_type":"kids"}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled profiles status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	assertRussianError(t, rec, "профильные сессии не настроены")
}

func TestProfileScopeBackwardCompatibleWithoutHeader(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	// Legacy requests without X-Omni-Profile behave exactly as before.
	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test&profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK || decode(t, rec)["total"].(float64) != 2 {
		t.Fatalf("standard search without header: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token")
	if rec.Code != http.StatusOK || decode(t, rec)["total"].(float64) != 2 {
		t.Fatalf("default search without header: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK || decode(t, rec)["total"].(float64) != 1 {
		t.Fatalf("kids search without header: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("standard home without header: %d %s", rec.Code, rec.Body.String())
	}
	// Existing validation rules still hold without the header.
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/home", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing profile_type without header status = %d, want 400", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/search?profile_type=teen&q=test", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid profile_type without header status = %d, want 400", rec.Code)
	}
}

func TestProfileScopeKidsEnforcementCatalog(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	kidsToken, payload := issueProfileToken(t, router, "kids")
	if payload["profile_type"] != "kids" {
		t.Fatalf("issued profile_type = %v", payload["profile_type"])
	}
	headers := profileHeaders(kidsToken)

	// Any explicit standard profile request under an active kids scope is 403.
	contradictions := []string{
		"/api/v1/catalog/home?profile_type=standard",
		"/api/v1/catalog/search?q=test&profile_type=standard",
		"/api/v1/catalog/search?profile_type=standard",
		"/api/v1/catalog/similar?profile_type=standard&limit=5",
	}
	for _, path := range contradictions {
		rec := doScopedRequest(router, http.MethodGet, path, "secret-token", "", headers)
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s with kids scope status = %d, want 403 (%s)", path, rec.Code, rec.Body.String())
			continue
		}
		assertRussianError(t, rec, testKidsDeniedError)
	}

	// Kids-scoped search returns only allowlisted content, never 18+.
	rec := doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test&profile_type=kids", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids search status = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if payload := decode(t, rec); payload["total"].(float64) != 1 {
		t.Fatalf("kids search total = %v, want 1: %s", payload["total"], body)
	}
	items := decode(t, rec)["items"].([]any)
	item := items[0].(map[string]any)
	if item["id"] != "m1" || item["age_rating"] != "0+" {
		t.Fatalf("kids search item = %v, want allowlisted m1", item)
	}
	if strings.Contains(body, `"m2"`) || strings.Contains(body, "18+") {
		t.Fatalf("kids search leaked 18+ item: %s", body)
	}

	// Missing profile_type under kids scope is forced to kids (not standard).
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids search without profile_type status = %d: %s", rec.Code, rec.Body.String())
	}
	if decode(t, rec)["total"].(float64) != 1 || strings.Contains(rec.Body.String(), "18+") {
		t.Fatalf("search without profile_type must be forced to kids: %s", rec.Body.String())
	}

	// Kids home returns only the allowlisted shelf item and forces kids when omitted.
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=kids", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids home status = %d: %s", rec.Code, rec.Body.String())
	}
	shelves := decode(t, rec)["shelves"].([]any)
	homeItems := shelves[0].(map[string]any)["items"].([]any)
	if len(homeItems) != 1 || homeItems[0].(map[string]any)["id"] != "m1" {
		t.Fatalf("kids home items = %v, want only m1", homeItems)
	}
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/home", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids home without profile_type status = %d: %s", rec.Code, rec.Body.String())
	}
	homeItems = decode(t, rec)["shelves"].([]any)[0].(map[string]any)["items"].([]any)
	if len(homeItems) != 1 || homeItems[0].(map[string]any)["id"] != "m1" {
		t.Fatalf("home without profile_type under kids scope = %v, want only m1", homeItems)
	}

	// Similar with kids scope: kids params allowed, missing profile forced to kids.
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=kids&limit=5", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids similar status = %d: %s", rec.Code, rec.Body.String())
	}
	if payload := decode(t, rec); payload["total"].(float64) != 1 {
		t.Fatalf("kids similar total = %v, want 1", payload["total"])
	}
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/similar?limit=5", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("similar without profile_type under kids scope status = %d: %s", rec.Code, rec.Body.String())
	}
	if payload := decode(t, rec); payload["total"].(float64) != 1 {
		t.Fatalf("similar without profile_type must be forced to kids: %v", payload)
	}
}

func TestProfileScopeKidsEnforcementCatalogExtras(t *testing.T) {
	provider := &extrasStubProvider{id: "tmdb"}
	provider.seasonsFn = func(context.Context, string, int) ([]catalog.Season, error) {
		return []catalog.Season{{SeasonNumber: 1, Name: "Сезон 1"}}, nil
	}
	provider.videosFn = func(context.Context, catalog.VideoRequest) ([]catalog.Video, error) {
		return []catalog.Video{{Key: "yt1", Name: "Трейлер", Site: "YouTube", Type: "Trailer"}}, nil
	}
	provider.peopleFn = func(context.Context, string, int) ([]catalog.Person, error) {
		return []catalog.Person{{ID: 525, Name: "Кристофер Нолан"}}, nil
	}
	provider.scheduleFn = func(context.Context, []catalog.ScheduleShow, time.Time, time.Time) ([]catalog.ScheduleEpisode, error) {
		return []catalog.ScheduleEpisode{{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 1}}, nil
	}
	router := newExtrasRouter(t, provider)
	kidsToken, _ := issueProfileToken(t, router, "kids")
	headers := profileHeaders(kidsToken)

	// Contradictory profile_type=standard is rejected with 403 on every extras endpoint.
	contradictions := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/catalog/seasons?profile_type=standard&media_id=tmdb:1399", ""},
		{http.MethodGet, "/api/v1/catalog/videos?profile_type=standard&media_id=tmdb:603", ""},
		{http.MethodGet, "/api/v1/catalog/videos?profile_type=standard&title=Матрица", ""},
		{http.MethodGet, "/api/v1/catalog/people?profile_type=standard&q=нолан", ""},
		{http.MethodGet, "/api/v1/catalog/people?profile_type=standard&id=525", ""},
		{http.MethodPost, "/api/v1/catalog/schedule", `{"shows":[],"profile_type":"standard"}`},
		{http.MethodPost, "/api/v1/catalog/schedule?profile_type=standard", `{"shows":[]}`},
	}
	for _, tc := range contradictions {
		rec := doScopedRequest(router, tc.method, tc.path, "secret-token", tc.body, headers)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with kids scope status = %d, want 403 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		assertRussianError(t, rec, testKidsDeniedError)
	}

	// Without a kids header the extras endpoints keep working for standard.
	before := provider.calls.Load()
	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399&profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Сезон 1") {
		t.Fatalf("standard seasons without header: %d %s", rec.Code, rec.Body.String())
	}
	if provider.calls.Load() <= before {
		t.Fatal("standard seasons without header must reach the provider")
	}

	// With a kids scope, omitting profile_type is forced to kids (fail-closed
	// empty responses, no provider calls).
	callsBeforeKids := provider.calls.Load()
	kidsRequests := []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399", "", `"seasons":[]`},
		{http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399&profile_type=kids", "", `"seasons":[]`},
		{http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603", "", `"videos":[]`},
		{http.MethodGet, "/api/v1/catalog/people?q=нолан", "", `"total":0`},
		{http.MethodGet, "/api/v1/catalog/people?id=525&profile_type=kids", "", `"total":0`},
		{http.MethodPost, "/api/v1/catalog/schedule", `{"shows":[{"media_id":"tvmaze:900"}]}`, `"episodes":[]`},
	}
	for _, tc := range kidsRequests {
		rec := doScopedRequest(router, tc.method, tc.path, "secret-token", tc.body, headers)
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s with kids scope status = %d, want 200 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s %s with kids scope body = %s, want %s", tc.method, tc.path, rec.Body.String(), tc.want)
		}
	}
	if provider.calls.Load() != callsBeforeKids {
		t.Fatalf("kids-scoped extras requests must not call providers: %d -> %d", callsBeforeKids, provider.calls.Load())
	}
}

func TestProfileScopeKidsEnforcementStreamsResolve(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	kidsToken, _ := issueProfileToken(t, router, "kids")
	headers := profileHeaders(kidsToken)

	// Contradictory standard profile in the resolve body => 403.
	rec := doScopedRequest(router, http.MethodPost, "/api/v1/streams/resolve", "secret-token",
		`{"title":"Матрица","profile_type":"standard"}`, headers)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("resolve standard with kids scope status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	assertRussianError(t, rec, testKidsDeniedError)
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/streams/resolve", "secret-token",
		`{"title":"Матрица","profile_type":"STANDARD"}`, headers)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("resolve STANDARD with kids scope status = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// Kids / omitted profile under kids scope pass the scope check and reach
	// the resolver (unconfigured in this test => 503).
	for _, body := range []string{
		`{"title":"Матрица","profile_type":"kids"}`,
		`{"title":"Матрица"}`,
	} {
		rec = doScopedRequest(router, http.MethodPost, "/api/v1/streams/resolve", "secret-token", body, headers)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("resolve %s with kids scope status = %d, want 503 (%s)", body, rec.Code, rec.Body.String())
		}
	}

	// Without the header the existing validation and behavior are unchanged.
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/streams/resolve", "secret-token",
		`{"title":"Матрица","profile_type":"standard"}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("resolve standard without header status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	rec = doScopedRequest(router, http.MethodPost, "/api/v1/streams/resolve", "secret-token",
		`{"title":"Матрица","profile_type":"teen"}`, headers)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("resolve invalid profile_type status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestProfileScopeStandardTokenAllowed(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	stdToken, payload := issueProfileToken(t, router, "standard")
	if payload["profile_type"] != "standard" {
		t.Fatalf("issued profile_type = %v", payload["profile_type"])
	}
	headers := profileHeaders(stdToken)

	rec := doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test&profile_type=standard", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("standard token standard search status = %d: %s", rec.Code, rec.Body.String())
	}
	if decode(t, rec)["total"].(float64) != 2 {
		t.Fatalf("standard token must see both cards: %s", rec.Body.String())
	}
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", headers)
	if rec.Code != http.StatusOK || decode(t, rec)["total"].(float64) != 2 {
		t.Fatalf("standard token default search: %d %s", rec.Code, rec.Body.String())
	}
	// A standard session may still ask for the kids profile explicitly.
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=kids", "secret-token", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("standard token kids home status = %d: %s", rec.Code, rec.Body.String())
	}
	if items := decode(t, rec)["shelves"].([]any)[0].(map[string]any)["items"].([]any); len(items) != 1 {
		t.Fatalf("standard token kids home items = %v, want 1", items)
	}
}

func TestProfileScopeSessionRouteExemptFromHeader(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	// Even an invalid or expired X-Omni-Profile header must not block issuing a
	// new session token (clients refresh stale sessions through this route).
	for _, header := range []string{"garbage", "a.b", "eyJzY29wZSI6ImtpZHMifQ.bad"} {
		rec := doScopedRequest(router, http.MethodPost, "/api/v1/profiles/session", "secret-token",
			`{"profile_type":"kids"}`, profileHeaders(header))
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /profiles/session with stale header %q status = %d, want 200: %s", header, rec.Code, rec.Body.String())
		}
		if token, _ := decode(t, rec)["token"].(string); token == "" {
			t.Fatalf("POST /profiles/session with stale header %q returned empty token", header)
		}
	}
}

func TestProfileScopeInvalidAndExpiredHeader(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	// Invalid header => 401 on regular routes.
	for _, header := range []string{"garbage", "a.b", "eyJzY29wZSI6ImtpZHMifQ.invalid", "x.y.z"} {
		rec := doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", profileHeaders(header))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("invalid header %q status = %d, want 401 (%s)", header, rec.Code, rec.Body.String())
			continue
		}
		assertRussianError(t, rec, testInvalidSession)
	}

	// Tampered token => 401.
	kidsToken, _ := issueProfileToken(t, router, "kids")
	parts := strings.Split(kidsToken, ".")
	tamperedSig := parts[0] + "." + strings.Repeat("A", len(parts[1]))
	tamperedPayload := strings.Repeat("A", len(parts[0])) + "." + parts[1]
	for _, candidate := range []string{tamperedSig, tamperedPayload} {
		rec := doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", profileHeaders(candidate))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("tampered token status = %d, want 401 (%s)", rec.Code, rec.Body.String())
		}
	}

	// Expired token (deterministic clock) => 401.
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	manager := profiles.NewSessionManagerWithClock("secret-token", time.Hour, func() time.Time { return now })
	clockRouter := NewRouter(Deps{Token: "secret-token", Profiles: manager, Logger: zap.NewNop()})
	expiringToken, _ := issueProfileToken(t, clockRouter, "kids")

	rec := doScopedRequest(clockRouter, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1", "secret-token", "", profileHeaders(expiringToken))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("valid token must pass middleware (nil catalog => 503), got %d: %s", rec.Code, rec.Body.String())
	}

	now = now.Add(2 * time.Hour)
	rec = doScopedRequest(clockRouter, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1", "secret-token", "", profileHeaders(expiringToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	assertRussianError(t, rec, testInvalidSession)

	// A token signed with a different secret is rejected.
	foreignManager := profiles.NewSessionManager("other-secret", time.Hour)
	foreignRouter := NewRouter(Deps{Token: "secret-token", Profiles: foreignManager, Logger: zap.NewNop()})
	foreignToken, _ := issueProfileToken(t, foreignRouter, "kids")
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", profileHeaders(foreignToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("foreign-secret token status = %d, want 401: %s", rec.Code, rec.Body.String())
	}

	// Valid token but wrong bearer token is still 401 from bearer auth.
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test", "wrong", "", profileHeaders(kidsToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer with valid profile token status = %d, want 401", rec.Code)
	}

	// Header present while session manager is disabled => 401.
	disabled := NewRouter(Deps{
		Token:    "secret-token",
		Profiles: profiles.NewSessionManager("", time.Hour),
		Logger:   zap.NewNop(),
	})
	rec = doScopedRequest(disabled, http.MethodGet, "/api/v1/catalog/search?q=test", "secret-token", "", profileHeaders(kidsToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled manager with header status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestProfileScopeDoesNotAlterVaultContract(t *testing.T) {
	router := newVaultRouter(t, "vault-secret")
	kidsToken, _ := issueProfileToken(t, router, "kids")
	headers := profileHeaders(kidsToken)

	// Vault still requires X-Vault-Token; a valid kids session alone is 403.
	rec := doScopedRequest(router, http.MethodGet, "/api/v1/vault/adult/catalog?q=test", "secret-token", "", headers)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("vault without X-Vault-Token status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if msg, _ := decode(t, rec)["error"].(string); !strings.Contains(msg, "X-Vault-Token") {
		t.Fatalf("vault error = %q, want X-Vault-Token message", msg)
	}

	// Without any profile header vault still requires X-Vault-Token (403).
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/vault/adult/catalog?q=test", "secret-token", "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("vault without headers status = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// With X-Vault-Token the vault route works regardless of the profile header.
	rec = doScopedRequest(router, http.MethodGet, "/api/v1/vault/adult/catalog?q=test", "secret-token", "",
		map[string]string{"X-Omni-Profile": kidsToken, "X-Vault-Token": "vault-secret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("vault with valid vault token status = %d: %s", rec.Code, rec.Body.String())
	}
}

// Ensure session response JSON keys stay exactly token/profile_type/expires_at.
func TestProfileSessionResponseShape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newTestRouter(t, "secret-token")
	token, payload := issueProfileToken(t, router, "kids")
	if len(payload) != 3 {
		t.Fatalf("session response keys = %v, want token/profile_type/expires_at", payload)
	}
	if payload["token"] != token || payload["profile_type"] != "kids" {
		t.Fatalf("session response = %v", payload)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"token"`, `"profile_type"`, `"expires_at"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("session response %s missing %s", raw, key)
		}
	}
}
