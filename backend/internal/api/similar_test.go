package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestCatalogSimilarAuthAndValidation(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", rec.Code)
	}

	invalid := []string{
		"/api/v1/catalog/similar",
		"/api/v1/catalog/similar?profile_type=teen",
		"/api/v1/catalog/similar?profile_type=standard&category=unknown",
		"/api/v1/catalog/similar?profile_type=standard&exclude_id=" + strings.Repeat("a", 201),
		"/api/v1/catalog/similar?profile_type=standard&media_type=" + strings.Repeat("m", 41),
		"/api/v1/catalog/similar?profile_type=standard&genre=" + strings.Repeat("ж", 61),
		"/api/v1/catalog/similar?profile_type=standard&limit=abc",
		"/api/v1/catalog/similar?profile_type=standard&limit=0",
		"/api/v1/catalog/similar?profile_type=standard&limit=31",
		"/api/v1/catalog/similar?profile_type=standard&limit=-1",
	}
	for _, path := range invalid {
		rec := doRequest(router, http.MethodGet, path, "secret-token")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: status = %d, want 400 (%s)", path, rec.Code, rec.Body.String())
		}
	}
}

func TestCatalogSimilarStandardAndKids(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	// Missing exclude_id: both stub cards are candidates.
	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard&limit=5", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("similar status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	items, ok := payload["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("items = %v, want 2 cards", payload["items"])
	}
	if payload["total"].(float64) != 2 {
		t.Fatalf("total = %v, want 2", payload["total"])
	}

	// Excluding the seed card removes it from the response.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard&exclude_id=m1&media_type=movie&category=movies&genre=Боевик&limit=30", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("similar seed status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	items = payload["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "m2" || payload["total"].(float64) != 1 {
		t.Fatalf("seed exclusion failed: %v", payload)
	}

	// Kids profile must only see the allowlisted card.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids similar status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	items = payload["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "m1" || payload["total"].(float64) != 1 {
		t.Fatalf("kids similar leaked items: %v", payload)
	}

	// Empty catalog result is a non-nil JSON array, not an error.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard&category=series", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty similar status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty similar must return []: %s", rec.Body.String())
	}
	payload = decode(t, rec)
	if payload["total"].(float64) != 0 {
		t.Fatalf("empty total = %v", payload["total"])
	}
}

func TestCatalogSimilarNotConfigured(t *testing.T) {
	router := NewRouter(Deps{Token: "secret-token"})
	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/similar?profile_type=standard", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no catalog status = %d, want 503", rec.Code)
	}
}
