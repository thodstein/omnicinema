package config

import "testing"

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

func TestFromLookupOverrides(t *testing.T) {
	env := map[string]string{
		"HUB_PORT":                  "9090",
		"HUB_BIND_HOST":             " 127.0.0.1 ",
		"HUB_API_TOKEN":             "  secret  ",
		"TORRSERVER_URL":            "http://ts:8090/",
		"MANIFEST_PATH":             "/app/config/sources.manifest.json",
		"PARSER_PROXY_URL":          "socks5://127.0.0.1:1080",
		"CACHE_DB_PATH":             "/app/data/cache.db",
		"OMNICINEMA_DISABLE_SQLITE": "1",
		"KODIK_TOKEN":               " kodik-token ",
		"COLLAPS_TOKEN":             "collaps-token",
		"ALLOHA_TOKEN":              "alloha-token",
		"ALLOHA_TOKEN_FALLBACKS":    " fallback-1, fallback-2 ,,fallback-1 ",
		"HDVB_TOKEN":                " hdvb-token ",
		"REZKA_COOKIE":              "dle_user_id=1",
		"REZKA_SNI_FRONTING":        " example.com ",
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
	if len(cfg.AllohaTokenFallbacks) != 2 || cfg.AllohaTokenFallbacks[0] != "fallback-1" || cfg.AllohaTokenFallbacks[1] != "fallback-2" {
		t.Fatalf("AllohaTokenFallbacks = %v, want [fallback-1 fallback-2]", cfg.AllohaTokenFallbacks)
	}
	if fallbacks := FromLookup(func(key string) string { return "" }).AllohaTokenFallbacks; len(fallbacks) != 0 {
		t.Fatalf("default AllohaTokenFallbacks = %v, want empty", fallbacks)
	}
	if cfg.BindHost != "127.0.0.1" || cfg.Addr() != "127.0.0.1:9090" {
		t.Fatalf("BindHost/Addr = %q/%q", cfg.BindHost, cfg.Addr())
	}
}
