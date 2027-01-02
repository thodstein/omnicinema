package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFromLookupDefaults(t *testing.T) {
	cfg := FromLookup(func(string) string { return "" })
	if cfg.Port != "8080" {
		t.Fatalf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.TorrServerURL != "http://torrserver:8090" {
		t.Fatalf("TorrServerURL = %q", cfg.TorrServerURL)
	}
	if cfg.ManifestPath != "backend/config/sources.manifest.json" {
		t.Fatalf("ManifestPath = %q", cfg.ManifestPath)
	}
	if cfg.Addr() != ":8080" {
		t.Fatalf("Addr = %q", cfg.Addr())
	}
	if cfg.BindHost != "" {
		t.Fatalf("BindHost = %q, want empty", cfg.BindHost)
	}
}

func TestHubAPITokenPlaceholderIsIgnored(t *testing.T) {
	for _, raw := range []string{
		"replace-with-random-32-plus-chars",
		"  replace-with-random-32-plus-chars  ",
		"REPLACE-WITH-random-32-plus-chars",
	} {
		cfg := FromLookup(func(key string) string {
			if key == "HUB_API_TOKEN" {
				return raw
			}
			return ""
		})
		if cfg.HubAPIToken != "" {
			t.Fatalf("placeholder %q must normalize to empty, got %q", raw, cfg.HubAPIToken)
		}
	}
	cfg := FromLookup(func(key string) string {
		if key == "HUB_API_TOKEN" {
			return "  real-secret-token  "
		}
		return ""
	})
	if cfg.HubAPIToken != "real-secret-token" {
		t.Fatalf("real token = %q, want trimmed value", cfg.HubAPIToken)
	}
}

func TestFromLookupOverrides(t *testing.T) {
	env := map[string]string{
		"HUB_PORT":                    "9090",
		"HUB_BIND_HOST":               " 127.0.0.1 ",
		"HUB_API_TOKEN":               "  secret  ",
		"TORRSERVER_URL":              "http://ts:8090/",
		"MANIFEST_PATH":               "/app/config/sources.manifest.json",
		"PARSER_PROXY_URL":            "socks5://127.0.0.1:1080",
		"CACHE_DB_PATH":               "/app/data/cache.db",
		"OMNICINEMA_DISABLE_SQLITE":   "1",
		"KODIK_TOKEN":                 " kodik-token ",
		"COLLAPS_TOKEN":               "collaps-token",
		"ALLOHA_TOKEN":                "alloha-token",
		"ALLOHA_TOKEN_FALLBACKS":      " fallback-1, fallback-2 ,,fallback-1 ",
		"HDVB_TOKEN":                  " hdvb-token ",
		"OMDB_API_KEY":                " omdb-primary ",
		"OMDB_API_KEY_FALLBACKS":      " omdb-fb1, omdb-fb2 ,,omdb-fb1 ",
		"POISKKINO_API_KEY":           " poiskkino-primary ",
		"POISKKINO_API_KEY_FALLBACKS": " pk-fb1, pk-fb2 ",
		"REZKA_COOKIE":                "dle_user_id=1",
		"REZKA_LOGIN":                 " rezka-user@example.test ",
		"REZKA_PASSWORD":              " rezka-password ",
		"REZKA_SNI_FRONTING":          " example.com ",
	}
	cfg := FromLookup(func(key string) string { return env[key] })
	if cfg.Port != "9090" || cfg.HubAPIToken != "secret" || cfg.TorrServerURL != "http://ts:8090" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.ParserProxyURL != "socks5://127.0.0.1:1080" || cfg.CacheDBPath != "/app/data/cache.db" || !cfg.DisableSQLiteCache {
		t.Fatalf("unexpected proxy/cache config: %+v", cfg)
	}
	if cfg.KodikToken != "kodik-token" || cfg.CollapsToken != "collaps-token" || cfg.AllohaToken != "alloha-token" || cfg.HDVBToken != "hdvb-token" || cfg.RezkaCookie != "dle_user_id=1" || cfg.RezkaSNIFronting != "example.com" {
		t.Fatalf("unexpected balancer credentials config: %+v", cfg)
	}
	if cfg.RezkaLogin != "rezka-user@example.test" || cfg.RezkaPassword != "rezka-password" {
		t.Fatalf("RezkaLogin/RezkaPassword = %q/%q", cfg.RezkaLogin, cfg.RezkaPassword)
	}
	if len(cfg.AllohaTokenFallbacks) != 2 || cfg.AllohaTokenFallbacks[0] != "fallback-1" || cfg.AllohaTokenFallbacks[1] != "fallback-2" {
		t.Fatalf("AllohaTokenFallbacks = %v, want [fallback-1 fallback-2]", cfg.AllohaTokenFallbacks)
	}
	if cfg.OMDBAPIKey != "omdb-primary" || len(cfg.OMDBAPIKeyFallbacks) != 2 || cfg.OMDBAPIKeyFallbacks[0] != "omdb-fb1" || cfg.OMDBAPIKeyFallbacks[1] != "omdb-fb2" {
		t.Fatalf("OMDb config = %q %v", cfg.OMDBAPIKey, cfg.OMDBAPIKeyFallbacks)
	}
	if cfg.PoiskKinoAPIKey != "poiskkino-primary" || len(cfg.PoiskKinoAPIKeyFallbacks) != 2 || cfg.PoiskKinoAPIKeyFallbacks[0] != "pk-fb1" || cfg.PoiskKinoAPIKeyFallbacks[1] != "pk-fb2" {
		t.Fatalf("PoiskKino config = %q %v", cfg.PoiskKinoAPIKey, cfg.PoiskKinoAPIKeyFallbacks)
	}
	empty := FromLookup(func(key string) string { return "" })
	if len(empty.AllohaTokenFallbacks) != 0 || len(empty.OMDBAPIKeyFallbacks) != 0 || len(empty.PoiskKinoAPIKeyFallbacks) != 0 || empty.OMDBAPIKey != "" || empty.PoiskKinoAPIKey != "" {
		t.Fatalf("default key fallbacks must be empty: %+v", empty)
	}
	if empty.RezkaLogin != "" || empty.RezkaPassword != "" {
		t.Fatalf("default Rezka credentials must be empty: %+v", empty)
	}
	if cfg.BindHost != "127.0.0.1" || cfg.Addr() != "127.0.0.1:9090" {
		t.Fatalf("BindHost/Addr = %q/%q", cfg.BindHost, cfg.Addr())
	}
}

func TestJacRedURLDefaultsForEmbeddedAndDocker(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		expected string
	}{
		{
			name:     "docker default",
			env:      map[string]string{},
			expected: "http://jacred:9117",
		},
		{
			name:     "embedded unset stays empty",
			env:      map[string]string{"OMNICINEMA_EMBEDDED": "1"},
			expected: "",
		},
		{
			name:     "embedded explicit env wins",
			env:      map[string]string{"OMNICINEMA_EMBEDDED": "1", "JACRED_URL": " http://192.168.1.5:9117/ "},
			expected: "http://192.168.1.5:9117",
		},
		{
			name:     "docker explicit env wins",
			env:      map[string]string{"JACRED_URL": "http://jacred.local:9117/"},
			expected: "http://jacred.local:9117",
		},
		{
			name:     "embedded whitespace env is treated as unset",
			env:      map[string]string{"OMNICINEMA_EMBEDDED": "true", "JACRED_URL": "   "},
			expected: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := FromLookup(func(key string) string { return tc.env[key] })
			if cfg.JacRedURL != tc.expected {
				t.Fatalf("JacRedURL = %q, want %q", cfg.JacRedURL, tc.expected)
			}
		})
	}
}

func TestShikimoriAuthConfigAndTokenPath(t *testing.T) {
	env := map[string]string{
		"SHIKIMORI_TOKEN":         " access ",
		"SHIKIMORI_REFRESH_TOKEN": " refresh ",
		"SHIKIMORI_CLIENT_ID":     " client-id ",
		"SHIKIMORI_CLIENT_SECRET": " client-secret ",
		"CACHE_DB_PATH":           "/app/data/cache.db",
	}
	cfg := FromLookup(func(key string) string { return env[key] })
	if cfg.ShikimoriToken != "access" || cfg.ShikimoriRefreshToken != "refresh" ||
		cfg.ShikimoriClientID != "client-id" || cfg.ShikimoriClientSecret != "client-secret" {
		t.Fatalf("shikimori config = %+v", cfg)
	}
	if got := filepath.ToSlash(cfg.ShikimoriTokenPath()); got != "/app/data/shikimori_token.json" {
		t.Fatalf("ShikimoriTokenPath = %q, want next to CACHE_DB_PATH", cfg.ShikimoriTokenPath())
	}

	env["SHIKIMORI_TOKEN_FILE"] = " /custom/tokens.json "
	explicit := FromLookup(func(key string) string { return env[key] })
	if got := explicit.ShikimoriTokenPath(); got != "/custom/tokens.json" {
		t.Fatalf("explicit ShikimoriTokenPath = %q", got)
	}

	noCache := FromLookup(func(key string) string { return "" })
	if got := noCache.ShikimoriTokenPath(); !strings.HasSuffix(filepath.ToSlash(got), "data/shikimori_token.json") {
		t.Fatalf("default ShikimoriTokenPath = %q, want data/shikimori_token.json", got)
	}
	memory := FromLookup(func(key string) string {
		if key == "CACHE_DB_PATH" {
			return ":memory:"
		}
		return ""
	})
	if got := memory.ShikimoriTokenPath(); got != "" {
		t.Fatalf("memory ShikimoriTokenPath = %q, want empty", got)
	}
}
