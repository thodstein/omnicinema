package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

type stubProvider struct{}

func (stubProvider) ID() string           { return "stub" }
func (stubProvider) Categories() []string { return []string{"movies", "kids"} }
func (stubProvider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	return []catalog.MediaCard{
		{ID: "m1", MediaType: "movie", Category: "movies", Title: "Мультфильм для детей", AgeRating: "0+"},
		{ID: "m2", MediaType: "movie", Category: "movies", Title: "Взрослый боевик", AgeRating: "18+"},
	}, nil
}
func (stubProvider) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	return []catalog.Shelf{{ID: "trending", Title: "Тренды недели", Items: []catalog.MediaCard{
		{ID: "m1", MediaType: "movie", Category: "movies", Title: "Мультфильм для детей", AgeRating: "0+"},
		{ID: "m2", MediaType: "movie", Category: "movies", Title: "Взрослый боевик", AgeRating: "18+"},
	}}}, nil
}

func newTestRouter(t *testing.T, token string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	raw := []byte(`{
		"manifest_version":"1.0.0","auto_update_interval_hours":12,
		"failover_policy":{"healthcheck_interval_minutes":15,"timeout_ms":4500,"max_consecutive_failures_before_demote":3,"use_proxy_for_parsers_only":true,"direct_stream_bypass_proxy":true},
		"metadata_providers":{"movies_and_series":[{"id":"tmdb","priority":1,"base_url":"https://api.themoviedb.org/3","enabled":true}],"doramas":[{"id":"shikimori","priority":1,"enabled":true}],"ai_series":[{"id":"curated_ai_catalog","priority":1,"enabled":true}],"kids":[{"id":"tmdb_kids","priority":1,"enabled":true,"certifications_allowlist":["0+","G"]}]},
		"torrent_providers":{"aggregators":[{"id":"jacred_local","type":"jacred","priority":1,"enabled":true,"categories":["movies"]},{"id":"prowlarr_local","type":"prowlarr","priority":2,"enabled":true,"categories":["movies","adult"]}],"preconfigured_indexers":[{"id":"pornolab","categories":["adult"],"priority":1,"needs_auth":true,"isolated_vault":true}]},
		"http_balancers":[{"id":"kodik","priority":1,"categories":["movies"],"enabled":true}],
		"ai_series_sources":{"adapter":"native_rss_and_oembed_extractor","ai_subtitle_translation":{"enabled":true,"target_language":"ru","provider_mode":"configurable_llm_or_local_endpoint"},"feeds":[]},
		"iptv_sources":{"auto_refresh_hours":6,"failover_by_channel_name":true,"epg_xmltv_urls":["https://epg.example/epg.xml.gz"],"playlists":[]},
		"adult_vault_sources":{"isolated":true,"require_vault_token":true,"disable_disk_thumbnail_cache":true,"disable_global_history":true,"torrent_indexers":["pornolab"],"http_adapters":["tube_adapter_1"],"tube_adapters":[{"id":"tube_adapter_1","type":"eporner","base_url":"https://tube.example/api","enabled":true}]}
	}`)
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := writeFile(path, raw); err != nil {
		t.Fatal(err)
	}
	loader := manifest.NewLoader(path, "", nil, time.Hour)
	if _, err := loader.Load(context.Background()); err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	tracker := health.NewTracker(3, time.Minute)
	tracker.RecordSuccess("torrserver", 25*time.Millisecond)
	tracker.RecordFailure("jacred", context.DeadlineExceeded)
	service := catalog.NewService(catalog.Options{
		Providers: []catalog.Provider{stubProvider{}},
		Allowlist: []string{"0+", "G"},
	})
	return NewRouter(Deps{Token: token, Manifest: loader, Health: tracker, Catalog: service})
}

func writeFile(path string, data []byte) error {
	return osWriteFile(path, data)
}

func doRequest(router http.Handler, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON response: %v: %s", err, rec.Body.String())
	}
	return payload
}

func TestStreamsResolveRequestValidation(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/streams/resolve", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	invalid := []string{
		`{"title":""}`,
		`{"title":"x","media_id":"../../etc/passwd"}`,
		`{"title":"x","source_url":"file:///etc/passwd"}`,
		`{"title":"x","source_url":"http://"}`,
		`{"title":"x","source_url":"https://user:pass@example.com/v"}`,
		`{"title":"x","category":"adult"}`,
		`{"title":"x","category":"unknown"}`,
		`{"title":"x","profile_type":"teen"}`,
		`{"title":"x","imdb_id":"tt123;drop"}`,
		`{"title":"x","year":9999}`,
		`{"title":"x","season":-1}`,
	}
	for _, body := range invalid {
		if rec := post(body); rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400 (%s)", body, rec.Code, rec.Body.String())
		}
	}
	// Valid payload reaches the resolver (unconfigured in this test => 503).
	if rec := post(`{"title":"Дюна","media_id":"yts:42","source_url":"https://www.dailymotion.com/video/x71oeo5","category":"movies","profile_type":"standard","year":2021,"imdb_id":"tt1160419"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("valid resolve payload blocked: %d %s", rec.Code, rec.Body.String())
	}
	// Oversized JSON body is rejected before parsing (64 KiB limit).
	oversized := `{"title":"` + strings.Repeat("a", 70<<10) + `"}`
	if rec := post(oversized); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized resolve body status = %d, want 413", rec.Code)
	}
	torrentReq := httptest.NewRequest(http.MethodPost, "/api/v1/torrents/stream", strings.NewReader(oversized))
	torrentReq.Header.Set("Authorization", "Bearer secret-token")
	torrentReq.Header.Set("Content-Type", "application/json")
	torrentRec := httptest.NewRecorder()
	router.ServeHTTP(torrentRec, torrentReq)
	if torrentRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized torrent body status = %d, want 413", torrentRec.Code)
	}
}

func TestAuthRequiredAndTokenChecks(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	if rec := doRequest(router, http.MethodGet, "/api/v1/health", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status = %d, want 401", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/health", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: status = %d, want 401", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/health", "secret-token"); rec.Code != http.StatusOK {
		t.Fatalf("valid token: status = %d, want 200", rec.Code)
	}

	unconfigured := newTestRouter(t, "")
	if rec := doRequest(unconfigured, http.MethodGet, "/api/v1/health", "anything"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty HUB_API_TOKEN must yield 503, got %d", rec.Code)
	}
}

func TestHealthAndSourcesManifest(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	rec := doRequest(router, http.MethodGet, "/api/v1/health", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	payload := decode(t, rec)
	if payload["status"] != "ok" || payload["service"] != "omnicinema-hub" {
		t.Fatalf("unexpected health payload: %v", payload)
	}
	providers := payload["providers"].([]any)
	if len(providers) != 4 {
		t.Fatalf("providers = %d, want 4", len(providers))
	}
	first := providers[0].(map[string]any)
	if first["name"] != "torrserver" || first["status"] != "ok" || first["latency_ms"].(float64) != 25 {
		t.Fatalf("unexpected torrserver state: %v", first)
	}

	rec = doRequest(router, http.MethodGet, "/api/v1/sources/manifest", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("manifest status = %d", rec.Code)
	}
	body := decode(t, rec)
	manifestObj := body["manifest"].(map[string]any)
	if manifestObj["manifest_version"] != "1.0.0" {
		t.Fatalf("manifest payload wrong: %v", manifestObj)
	}
	if _, leaked := body["env"]; leaked {
		t.Fatal("manifest response must not expose env")
	}
}

func TestCatalogHomeValidationAndKidsFilter(t *testing.T) {
	router := newTestRouter(t, "secret-token")

	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/home", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing profile_type: %d, want 400", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=teen", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid profile_type: %d, want 400", rec.Code)
	}
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=standard&category=unknown", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid category: %d, want 400", rec.Code)
	}

	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids home: %d %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	shelves := payload["shelves"].([]any)
	if len(shelves) != 1 {
		t.Fatalf("shelves = %d", len(shelves))
	}
	items := shelves[0].(map[string]any)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "Мультфильм для детей" {
		t.Fatalf("kids filter leaked items: %v", items)
	}

	standard := decode(t, doRequest(router, http.MethodGet, "/api/v1/catalog/home?profile_type=standard", "secret-token"))
	if len(standard["shelves"].([]any)[0].(map[string]any)["items"].([]any)) != 2 {
		t.Fatal("standard profile must see both items")
	}
}

func TestCatalogSearch(t *testing.T) {
	router := newTestRouter(t, "secret-token")
	if rec := doRequest(router, http.MethodGet, "/api/v1/catalog/search", "secret-token"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing q: %d, want 400", rec.Code)
	}
	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/search?q=test&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	if payload["total"].(float64) != 1 {
		t.Fatalf("kids search total = %v, want 1", payload["total"])
	}
}
