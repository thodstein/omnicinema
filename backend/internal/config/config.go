// Package config loads Hub configuration from environment variables.
package config

import (
	"os"
	"strings"
)

// Config holds all runtime settings of the OmniCinema Go Hub.
type Config struct {
	Port              string
	HubAPIToken       string
	TorrServerURL     string
	ProwlarrURL       string
	ProwlarrAPIKey    string
	JacRedURL         string
	PocketBaseURL     string
	TMDBAPIKey        string
	KPAPIKey          string
	TraktClientID     string
	ParserProxyURL    string
	ManifestPath      string
	ManifestRemoteURL string
	CacheDBPath       string
	LocalizationDir   string
	VaultToken        string
	KodikToken        string
	RezkaCookie       string
	RezkaSNIFronting  string
	CollapsToken      string
	AllohaToken       string
	AllohaSecretToken string
	AllohaPublicIP    string
}

// Load reads configuration from the process environment and applies defaults
// that match docker-compose.yml.
func Load() Config {
	return FromLookup(os.Getenv)
}

// FromLookup builds Config using the provided lookup function (used in tests).
func FromLookup(get func(string) string) Config {
	return Config{
		Port:              valueOr(get("HUB_PORT"), "8080"),
		HubAPIToken:       strings.TrimSpace(get("HUB_API_TOKEN")),
		TorrServerURL:     trimSlash(valueOr(get("TORRSERVER_URL"), "http://torrserver:8090")),
		ProwlarrURL:       trimSlash(valueOr(get("PROWLARR_URL"), "http://prowlarr:9696")),
		ProwlarrAPIKey:    strings.TrimSpace(get("PROWLARR_API_KEY")),
		JacRedURL:         trimSlash(valueOr(get("JACRED_URL"), "http://jacred:9117")),
		PocketBaseURL:     trimSlash(valueOr(get("POCKETBASE_URL"), "http://pocketbase:8090")),
		TMDBAPIKey:        strings.TrimSpace(get("TMDB_API_KEY")),
		KPAPIKey:          strings.TrimSpace(get("KP_API_KEY")),
		TraktClientID:     strings.TrimSpace(get("TRAKT_CLIENT_ID")),
		ParserProxyURL:    strings.TrimSpace(get("PARSER_PROXY_URL")),
		ManifestPath:      valueOr(get("MANIFEST_PATH"), "backend/config/sources.manifest.json"),
		ManifestRemoteURL: strings.TrimSpace(get("MANIFEST_REMOTE_URL")),
		CacheDBPath:       valueOr(get("CACHE_DB_PATH"), "data/cache.db"),
		LocalizationDir:   valueOr(get("LOCALIZATION_DIR"), "data/localization"),
		VaultToken:        strings.TrimSpace(get("VAULT_TOKEN")),
		KodikToken:        strings.TrimSpace(get("KODIK_TOKEN")),
		RezkaCookie:       strings.TrimSpace(get("REZKA_COOKIE")),
		RezkaSNIFronting:  strings.TrimSpace(get("REZKA_SNI_FRONTING")),
		CollapsToken:      strings.TrimSpace(get("COLLAPS_TOKEN")),
		AllohaToken:       strings.TrimSpace(get("ALLOHA_TOKEN")),
		AllohaSecretToken: strings.TrimSpace(get("ALLOHA_SECRET_TOKEN")),
		AllohaPublicIP:    strings.TrimSpace(get("ALLOHA_PUBLIC_IP")),
	}
}

// Addr returns the listen address for the HTTP server.
func (c Config) Addr() string {
	return ":" + c.Port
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
