// Package config loads Hub configuration from environment variables.
package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Config holds all runtime settings of the OmniCinema Go Hub.
type Config struct {
	Port                     string
	BindHost                 string
	HubAPIToken              string
	TorrServerURL            string
	ProwlarrURL              string
	ProwlarrAPIKey           string
	JacRedURL                string
	PocketBaseURL            string
	TMDBAPIKey               string
	KPAPIKey                 string
	TraktClientID            string
	ParserProxyURL           string
	ManifestPath             string
	ManifestRemoteURL        string
	CacheDBPath              string
	DisableSQLiteCache       bool
	LocalizationDir          string
	VaultToken               string
	KodikToken               string
	RezkaCookie              string
	RezkaLogin               string
	RezkaPassword            string
	RezkaSNIFronting         string
	CollapsToken             string
	AllohaToken              string
	AllohaTokenFallbacks     []string
	AllohaSecretToken        string
	AllohaPublicIP           string
	HDVBToken                string
	OMDBAPIKey               string
	OMDBAPIKeyFallbacks      []string
	PoiskKinoAPIKey          string
	PoiskKinoAPIKeyFallbacks []string
	TraktAccessToken         string
	ShikimoriToken           string
	ShikimoriRefreshToken    string
	ShikimoriClientID        string
	ShikimoriClientSecret    string
	ShikimoriTokenFile       string
}

// hubAPITokenPlaceholderPrefix marks the public placeholder value shipped in
// .env.example. Treating it as "not configured" keeps the API fail-closed
// (503) when the example file is copied to .env without a real token.
const hubAPITokenPlaceholderPrefix = "replace-with"

func normalizeHubAPIToken(raw string) string {
	token := strings.TrimSpace(raw)
	if token == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(token), hubAPITokenPlaceholderPrefix) {
		return ""
	}
	return token
}

// Load reads configuration from the process environment and applies defaults
// that match docker-compose.yml.
func Load() Config {
	return FromLookup(os.Getenv)
}

// FromLookup builds Config using the provided lookup function (used in tests).
func FromLookup(get func(string) string) Config {
	embedded := boolEnv(get("OMNICINEMA_EMBEDDED"))
	return Config{
		Port:                     valueOr(get("HUB_PORT"), "8080"),
		BindHost:                 strings.TrimSpace(get("HUB_BIND_HOST")),
		HubAPIToken:              normalizeHubAPIToken(get("HUB_API_TOKEN")),
		TorrServerURL:            trimSlash(valueOr(get("TORRSERVER_URL"), "http://torrserver:8090")),
		ProwlarrURL:              trimSlash(valueOr(get("PROWLARR_URL"), "http://prowlarr:9696")),
		ProwlarrAPIKey:           strings.TrimSpace(get("PROWLARR_API_KEY")),
		JacRedURL:                jacRedURL(get("JACRED_URL"), embedded),
		PocketBaseURL:            trimSlash(valueOr(get("POCKETBASE_URL"), "http://pocketbase:8090")),
		TMDBAPIKey:               strings.TrimSpace(get("TMDB_API_KEY")),
		KPAPIKey:                 strings.TrimSpace(get("KP_API_KEY")),
		TraktClientID:            strings.TrimSpace(get("TRAKT_CLIENT_ID")),
		ParserProxyURL:           strings.TrimSpace(get("PARSER_PROXY_URL")),
		ManifestPath:             valueOr(get("MANIFEST_PATH"), "backend/config/sources.manifest.json"),
		ManifestRemoteURL:        strings.TrimSpace(get("MANIFEST_REMOTE_URL")),
		CacheDBPath:              valueOr(get("CACHE_DB_PATH"), "data/cache.db"),
		DisableSQLiteCache:       boolEnv(get("OMNICINEMA_DISABLE_SQLITE")),
		LocalizationDir:          valueOr(get("LOCALIZATION_DIR"), "data/localization"),
		VaultToken:               strings.TrimSpace(get("VAULT_TOKEN")),
		KodikToken:               strings.TrimSpace(get("KODIK_TOKEN")),
		RezkaCookie:              strings.TrimSpace(get("REZKA_COOKIE")),
		RezkaLogin:               strings.TrimSpace(get("REZKA_LOGIN")),
		RezkaPassword:            strings.TrimSpace(get("REZKA_PASSWORD")),
		RezkaSNIFronting:         strings.TrimSpace(get("REZKA_SNI_FRONTING")),
		CollapsToken:             strings.TrimSpace(get("COLLAPS_TOKEN")),
		AllohaToken:              strings.TrimSpace(get("ALLOHA_TOKEN")),
		AllohaTokenFallbacks:     splitList(get("ALLOHA_TOKEN_FALLBACKS")),
		AllohaSecretToken:        strings.TrimSpace(get("ALLOHA_SECRET_TOKEN")),
		AllohaPublicIP:           strings.TrimSpace(get("ALLOHA_PUBLIC_IP")),
		HDVBToken:                strings.TrimSpace(get("HDVB_TOKEN")),
		OMDBAPIKey:               strings.TrimSpace(get("OMDB_API_KEY")),
		OMDBAPIKeyFallbacks:      splitList(get("OMDB_API_KEY_FALLBACKS")),
		PoiskKinoAPIKey:          strings.TrimSpace(get("POISKKINO_API_KEY")),
		PoiskKinoAPIKeyFallbacks: splitList(get("POISKKINO_API_KEY_FALLBACKS")),
		TraktAccessToken:         strings.TrimSpace(get("TRAKT_ACCESS_TOKEN")),
		ShikimoriToken:           strings.TrimSpace(get("SHIKIMORI_TOKEN")),
		ShikimoriRefreshToken:    strings.TrimSpace(get("SHIKIMORI_REFRESH_TOKEN")),
		ShikimoriClientID:        strings.TrimSpace(get("SHIKIMORI_CLIENT_ID")),
		ShikimoriClientSecret:    strings.TrimSpace(get("SHIKIMORI_CLIENT_SECRET")),
		ShikimoriTokenFile:       strings.TrimSpace(get("SHIKIMORI_TOKEN_FILE")),
	}
}

// ShikimoriTokenPath returns the rotated Shikimori OAuth token file path:
// SHIKIMORI_TOKEN_FILE when set, otherwise "shikimori_token.json" next to the
// Hub cache database (writable on desktop, Android embedded sidecar and Docker
// volume alike). Empty when neither is configured.
func (c Config) ShikimoriTokenPath() string {
	if path := strings.TrimSpace(c.ShikimoriTokenFile); path != "" {
		return path
	}
	cachePath := strings.TrimSpace(c.CacheDBPath)
	if cachePath == "" || cachePath == ":memory:" {
		return ""
	}
	dir := filepath.Dir(cachePath)
	if dir == "." || dir == "" {
		return "shikimori_token.json"
	}
	return filepath.Join(dir, "shikimori_token.json")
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

// jacRedURL resolves JACRED_URL. An explicit non-empty env value always wins;
// otherwise the Docker service default is used only outside the embedded
// sidecar (Android/Windows clients run Hub standalone without a Docker
// network, so a "jacred" hostname would never resolve there and must stay
// unconfigured instead).
func jacRedURL(value string, embedded bool) string {
	if trimmed := trimSlash(value); trimmed != "" {
		return trimmed
	}
	if embedded {
		return ""
	}
	return "http://jacred:9117"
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
