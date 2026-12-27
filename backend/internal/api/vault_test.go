package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
	"github.com/thodstein/omnicinema/backend/internal/vault"
)

type vaultSearcher struct{}

func (vaultSearcher) ID() string { return "prowlarr_local" }
func (vaultSearcher) Search(ctx context.Context, query string) ([]torrents.Result, error) {
	return []torrents.Result{
		{Title: "Vault item", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 5, Tracker: "pornolab"},
		{Title: "Public item", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 99, Tracker: "rutracker"},
	}, nil
}

func newVaultRouter(t *testing.T, vaultToken string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	raw := []byte(`{
		"manifest_version":"1.0.0","auto_update_interval_hours":12,
		"failover_policy":{"healthcheck_interval_minutes":15,"timeout_ms":4500,"max_consecutive_failures_before_demote":3,"use_proxy_for_parsers_only":true,"direct_stream_bypass_proxy":true},
		"metadata_providers":{"movies_and_series":[{"id":"tmdb","priority":1,"enabled":true}],"doramas":[{"id":"shikimori","priority":1,"enabled":true}],"ai_series":[{"id":"curated","priority":1,"enabled":true}],"kids":[{"id":"tmdb_kids","priority":1,"enabled":true,"certifications_allowlist":["0+","G"]}]},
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
	service := catalog.NewService(catalog.Options{Providers: []catalog.Provider{stubProvider{}}})
	vaultService := vault.NewService(vaultSearcher{}, []string{"pornolab"}, time.Second)
	return NewRouter(Deps{
		Token:      "secret-token",
		Manifest:   loader,
		Health:     health.NewTracker(3, time.Minute),
		Catalog:    service,
		Vault:      vaultService,
		VaultToken: vaultToken,
	})
}

func vaultRequest(router http.Handler, path, vaultToken string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	if vaultToken != "" {
		req.Header.Set("X-Vault-Token", vaultToken)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestVaultRequiresValidToken(t *testing.T) {
	router := newVaultRouter(t, "vault-secret")
	if rec := vaultRequest(router, "/api/v1/vault/adult/catalog?q=test", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("missing vault token: status = %d, want 403", rec.Code)
	}
	if rec := vaultRequest(router, "/api/v1/vault/adult/catalog?q=test", "wrong"); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong vault token: status = %d, want 403", rec.Code)
	}
	unconfigured := newVaultRouter(t, "")
	if rec := vaultRequest(unconfigured, "/api/v1/vault/adult/catalog?q=test", "anything"); rec.Code != http.StatusForbidden {
		t.Fatalf("unconfigured VAULT_TOKEN: status = %d, want 403", rec.Code)
	}
	// A normal bearer token alone must not open the Vault route.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/vault/adult/catalog?q=test", nil)
	req.Header.Set("Authorization", "Bearer vault-secret")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
		t.Fatalf("vault token in Authorization must not be accepted: status = %d", rec.Code)
	}
}

func TestVaultCatalogIsolation(t *testing.T) {
	router := newVaultRouter(t, "vault-secret")
	rec := vaultRequest(router, "/api/v1/vault/adult/catalog?q=test&page=2", "vault-secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog status = %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	items := payload["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("vault items = %d, want 1 isolated item: %v", len(items), items)
	}
	item := items[0].(map[string]any)
	if item["media_type"] != "adult" || item["title"] != "Vault item" || item["tracker"] != "pornolab" {
		t.Fatalf("unexpected vault item: %v", item)
	}
	if payload["page"].(float64) != 2 || payload["total"].(float64) != 1 {
		t.Fatalf("unexpected page metadata: %v", payload)
	}
	if rec := vaultRequest(router, "/api/v1/vault/adult/catalog", "vault-secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing q must be 400, got %d", rec.Code)
	}
	if rec := vaultRequest(router, "/api/v1/vault/adult/catalog?q=test&page=0", "vault-secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid page must be 400, got %d", rec.Code)
	}
}
