// Package config loads Hub configuration from environment variables.
package config

import (
	"net"
	"os"
	"strings"
)

// Config holds all runtime settings of the OmniCinema Go Hub.
type Config struct {
	Port                 string
	BindHost             string
	HubAPIToken          string
	TorrServerURL        string
	ProwlarrURL          string
	ProwlarrAPIKey       string
	JacRedURL            string
	PocketBaseURL        string
	TMDBAPIKey           string
	KPAPIKey             string
	TraktClientID        string
	ParserProxyURL       string
	ManifestPath         string
	ManifestRemoteURL    string
	CacheDBPath          string
	DisableSQLiteCache   bool
	LocalizationDir      string
	VaultToken           string
	KodikToken           string
	RezkaCookie          string
	RezkaSNIFronting     string
	CollapsToken         string
	AllohaToken          string
	AllohaTokenFallbacks []string
	AllohaSecretToken    string
	AllohaPublicIP       string
	HDVBToken            string
}

// Load reads configuration from the process environment and applies defaults
// that match docker-compose.yml.
func Load() Config {
	return FromLookup(os.Getenv)
}

// FromLookup builds Config using the provided lookup function (used in tests).
func FromLookup(get func(string) string) Config {
	return Config{
		Port:                 valueOr(get("HUB_PORT"), "8080"),
		BindHost:             strings.TrimSpace(get("HUB_BIND_HOST")),
		HubAPIToken:          strings.TrimSpace(get("HUB_API_TOKEN")),
		TorrServerURL:        trimSlash(valueOr(get("TORRSERVER_URL"), "http://torrserver:8090")),
		ProwlarrURL:          trimSlash(valueOr(get("PROWLARR_URL"), "http://prowlarr:9696")),
		ProwlarrAPIKey:       strings.TrimSpace(get("PROWLARR_API_KEY")),
		JacRedURL:            trimSlash(valueOr(get("JACRED_URL"), "http://jacred:9117")),
		PocketBaseURL:        trimSlash(valueOr(get("POCKETBASE_URL"), "http://pocketbase:8090")),
		TMDBAPIKey:           strings.TrimSpace(get("TMDB_API_KEY")),
		KPAPIKey:             strings.TrimSpace(get("KP_API_KEY")),
		TraktClientID:        strings.TrimSpace(get("TRAKT_CLIENT_ID")),
		ParserProxyURL:       strings.TrimSpace(get("PARSER_PROXY_URL")),
		ManifestPath:         valueOr(get("MANIFEST_PATH"), "backend/config/sources.manifest.json"),
		ManifestRemoteURL:    strings.TrimSpace(get("MANIFEST_REMOTE_URL")),
		CacheDBPath:          valueOr(get("CACHE_DB_PATH"), "data/cache.db"),
		DisableSQLiteCache:   boolEnv(get("OMNICINEMA_DISABLE_SQLITE")),
		LocalizationDir:      valueOr(get("LOCALIZATION_DIR"), "data/localization"),
		VaultToken:           strings.TrimSpace(get("VAULT_TOKEN")),
		KodikToken:           strings.TrimSpace(get("KODIK_TOKEN")),
		RezkaCookie:          strings.TrimSpace(get("REZKA_COOKIE")),
		RezkaSNIFronting:     strings.TrimSpace(get("REZKA_SNI_FRONTING")),
		CollapsToken:         strings.TrimSpace(get("COLLAPS_TOKEN")),
		AllohaToken:          strings.TrimSpace(get("ALLOHA_TOKEN")),
		AllohaTokenFallbacks: splitList(get("ALLOHA_TOKEN_FALLBACKS")),
		AllohaSecretToken:    strings.TrimSpace(get("ALLOHA_SECRET_TOKEN")),
		AllohaPublicIP:       strings.TrimSpace(get("ALLOHA_PUBLIC_IP")),
		HDVBToken:            strings.TrimSpace(get("HDVB_TOKEN")),
	}
}

// Addr returns the listen address for the HTTP server. HUB_BIND_HOST lets
// embedded sidecars listen on loopback only (127.0.0.1); empty means all
// interfaces, preserving the Docker/network default.
func (c Config) Addr() string {
	host := strings.TrimSpace(c.BindHost)
	if host == "" {
		return ":" + c.Port
	}
	return net.JoinHostPort(host, c.Port)
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func trimSlash(value string) string {
	return strings.TrimRight(strings.TrimSpace(value), "/")
}

func boolEnv(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// splitList parses a comma-separated env value into trimmed, de-duplicated
// items preserving order. Empty items are ignored.
func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(value, ",") {
		item := strings.TrimSpace(part)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
