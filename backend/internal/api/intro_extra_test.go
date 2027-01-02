package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/intro"
)

func newIntroTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v2/skip-times/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"found":true,"results":[`+
				`{"interval":{"startTime":22.3,"endTime":112.3},"skipType":"op"},`+
				`{"interval":{"startTime":1300.0,"endTime":1390.0},"skipType":"ed"}]}`)
		case strings.HasPrefix(r.URL.Path, "/api/skipSegments/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[{"videoID":"dQw4w9WgXcQ","segments":[`+
				`{"category":"sponsor","segment":[10.0,25.0]},`+
				`{"category":"outro","segment":[200.0,210.0]}]}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	svc := intro.NewService(intro.Config{
		Enabled:             true,
		Provider:            "theintrodb",
		BaseURL:             server.URL + "/theintrodb",
		AniSkipBaseURL:      server.URL,
		SponsorBlockBaseURL: server.URL,
	}, func(string) *http.Client { return server.Client() })
	return NewRouter(Deps{Token: "secret-token", Intro: svc, Logger: zap.NewNop()})
}

func TestIntroMarkersExtendedQuery(t *testing.T) {
	router := newIntroTestRouter(t)

	rec := doScopedRequest(router, http.MethodGet,
		"/api/v1/intro/markers?mal_id=21&season=1&episode=1&episode_length=1420&youtube_id=dQw4w9WgXcQ",
		"secret-token", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("markers status = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{`"enabled":true`, `"category":"intro"`, `"category":"outro"`, `"category":"sponsor"`, `"segments":[`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("markers response missing %s: %s", needle, body)
		}
	}
	if !strings.Contains(body, `"intro":[{`) || !strings.Contains(body, `"credits":[{`) {
		t.Fatalf("markers response missing intro/credits from AniSkip: %s", body)
	}

	rec = doScopedRequest(router, http.MethodGet,
		"/api/v1/intro/markers?youtube_id=dQw4w9WgXcQ&categories=sponsor,outro",
		"secret-token", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("categories override status = %d: %s", rec.Code, rec.Body.String())
	}

	rec = doScopedRequest(router, http.MethodGet, "/api/v1/intro/markers?youtube_id=dQw4w9WgXcQ&categories=bogus",
		"secret-token", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown category status = %d, want 400", rec.Code)
	}

	rec = doScopedRequest(router, http.MethodGet, "/api/v1/intro/markers?youtube_id=short",
		"secret-token", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid youtube_id status = %d, want 400", rec.Code)
	}

	rec = doScopedRequest(router, http.MethodGet, "/api/v1/intro/markers?mal_id=-1",
		"secret-token", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("negative mal_id status = %d, want 400", rec.Code)
	}
}
