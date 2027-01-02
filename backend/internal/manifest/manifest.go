// Package manifest loads, validates and hot-swaps the declarative sources
// manifest (backend/config/sources.manifest.json). All external endpoints of
// OmniCinema are configured here, never hardcoded in clients.
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var (
	rePlaylistHostPrefix  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,62}$`)
	reHostname            = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$`)
	reTemplatePlaceholder = regexp.MustCompile(`\{([a-zA-Z0-9_]*)\}`)
)

// templateSampleValues maps every allowed URL-template placeholder to a sample
// value used for validation and documents the supported placeholder set.
var templateSampleValues = map[string]string{
	"imdb_id":  "tt0000000",
	"video_id": "dQw4w9WgXcQ",
	"owner_id": "-12345",
	"host":     "example.org",
	"uuid":     "11111111-1111-1111-1111-111111111111",
}

func templateUnknownPlaceholder(raw string) string {
	for _, match := range reTemplatePlaceholder.FindAllStringSubmatch(raw, -1) {
		if _, ok := templateSampleValues[match[1]]; !ok {
			return match[1]
		}
	}
	cleaned := reTemplatePlaceholder.ReplaceAllString(raw, "x")
	if strings.ContainsAny(cleaned, "{}") {
		return "{"
	}
	return ""
}

func expandTemplateForValidation(raw string) string {
	out := raw
	for key, value := range templateSampleValues {
		out = strings.ReplaceAll(out, "{"+key+"}", value)
	}
	return out
}

func isValidHostname(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 253 && reHostname.MatchString(value)
}

// FailoverPolicy mirrors failover_policy in the manifest.
type FailoverPolicy struct {
	HealthcheckIntervalMinutes         int  `json:"healthcheck_interval_minutes"`
	TimeoutMS                          int  `json:"timeout_ms"`
	MaxConsecutiveFailuresBeforeDemote int  `json:"max_consecutive_failures_before_demote"`
	UseProxyForParsersOnly             bool `json:"use_proxy_for_parsers_only"`
	DirectStreamBypassProxy            bool `json:"direct_stream_bypass_proxy"`
}

// MetadataProvider describes a metadata provider entry.
type MetadataProvider struct {
	ID                  string   `json:"id"`
	Type                string   `json:"type,omitempty"`
	Priority            int      `json:"priority"`
	BaseURL             string   `json:"base_url,omitempty"`
	PlayerBaseURL       string   `json:"player_base_url,omitempty"`
	WikidataURL         string   `json:"wikidata_sparql_url,omitempty"`
	Query               string   `json:"query,omitempty"`
	Language            string   `json:"language,omitempty"`
	Enabled             bool     `json:"enabled"`
	Mode                string   `json:"mode,omitempty"`
	OriginCountries     []string `json:"origin_countries,omitempty"`
	CertificationsAllow []string `json:"certifications_allowlist,omitempty"`
	GenresInclude       []int    `json:"genres_include,omitempty"`
	Genre               string   `json:"genre,omitempty"`
	ShelfTitle          string   `json:"shelf_title,omitempty"`
	Collections         []string `json:"collections,omitempty"`
	// SourceURLTemplate is an optional declarative page URL template for
	// MediaCard.source_url (e.g. https://www.imdb.com/title/{imdb_id}/).
	SourceURLTemplate string `json:"source_url_template,omitempty"`
	// ThumbnailURLTemplate builds MediaCard.poster_url when the upstream
	// response omits a thumbnail (e.g. https://i.ytimg.com/vi/{video_id}/hqdefault.jpg).
	ThumbnailURLTemplate string `json:"thumbnail_url_template,omitempty"`
	// AuthURL is the declarative anonymous-token endpoint (VK Video metadata).
	AuthURL string `json:"auth_url,omitempty"`
	// ClientID is a public application identifier (VK Video anonymous flow).
	ClientID string `json:"client_id,omitempty"`
	// Instances lists interchangeable public API instances (YouTube via Piped).
	Instances []string `json:"instances,omitempty"`
}

// MetadataProviders groups providers by content segment.
type MetadataProviders struct {
	MoviesAndSeries []MetadataProvider `json:"movies_and_series"`
	Doramas         []MetadataProvider `json:"doramas"`
	AISeries        []MetadataProvider `json:"ai_series"`
	Kids            []MetadataProvider `json:"kids"`
	Concerts        []MetadataProvider `json:"concerts,omitempty"`
	Clips           []MetadataProvider `json:"clips,omitempty"`
}

// All returns every metadata provider grouped with its section name.
func (m MetadataProviders) All() []struct {
	Section  string
	Provider MetadataProvider
} {
	var out []struct {
		Section  string
		Provider MetadataProvider
	}
	for _, section := range []struct {
		name  string
		items []MetadataProvider
	}{
		{"movies_and_series", m.MoviesAndSeries},
		{"doramas", m.Doramas},
		{"ai_series", m.AISeries},
		{"kids", m.Kids},
		{"concerts", m.Concerts},
		{"clips", m.Clips},
	} {
		for _, p := range section.items {
			out = append(out, struct {
				Section  string
				Provider MetadataProvider
			}{section.name, p})
		}
	}
	return out
}

// Aggregator is a torrent aggregator (jacred / prowlarr / knaben / apibay / torrents_csv).
type Aggregator struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	BaseURL    string   `json:"base_url,omitempty"`
	Priority   int      `json:"priority"`
	Enabled    bool     `json:"enabled"`
	Categories []string `json:"categories"`
}

// Indexer is a preconfigured Prowlarr indexer entry.
type Indexer struct {
	ID             string   `json:"id"`
	Categories     []string `json:"categories"`
	Lang           string   `json:"lang"`
	Priority       int      `json:"priority"`
	NeedsAuth      bool     `json:"needs_auth"`
	IsolatedVault  bool     `json:"isolated_vault,omitempty"`
	MirrorStrategy string   `json:"mirror_strategy,omitempty"`
}

// TorrentProviders groups torrent aggregators and indexers.
type TorrentProviders struct {
	Aggregators           []Aggregator `json:"aggregators"`
	PreconfiguredIndexers []Indexer    `json:"preconfigured_indexers"`
}

// HTTPBalancer describes a direct HTTP/HLS balancer adapter.
type HTTPBalancer struct {
	ID                   string   `json:"id"`
	Priority             int      `json:"priority"`
	Categories           []string `json:"categories"`
	SupportsDubSelection bool     `json:"supports_dub_selection,omitempty"`
	SupportsSubtitles    bool     `json:"supports_subtitles,omitempty"`
	SupportsHLS          bool     `json:"supports_hls,omitempty"`
	MirrorAutoResolve    bool     `json:"mirror_auto_resolve,omitempty"`
	Enabled              bool     `json:"enabled"`
	BaseURL              string   `json:"base_url,omitempty"`
	Mirrors              []string `json:"mirrors,omitempty"`
	PlayerHost           string   `json:"player_host,omitempty"`
	LinkHost             string   `json:"link_host,omitempty"`
	EmbedHost            string   `json:"embed_host,omitempty"`
	// EmbedHosts lists the rotating embed host pool (Collaps).
	EmbedHosts []string `json:"embed_hosts,omitempty"`
	// AppHeadersHosts lists mirror hostnames that require the Android app
	// HTTP profile (Rezka: hdrzk.org).
	AppHeadersHosts []string `json:"app_headers_hosts,omitempty"`
	// WorkerBaseURL/WorkerKPBaseURL declare the community HDRezka JSON proxy
	// keyed by Kinopoisk id (AhueRezka workers): /info, /episodes,
	// /movie-stream, /episode-stream on the base and /search, /film on the KP
	// host. WorkerReferer is the Referer header that proxy requires.
	// WorkerMirrors/WorkerKPMirrors are optional failover lists.
	WorkerBaseURL      string   `json:"worker_base_url,omitempty"`
	WorkerMirrors      []string `json:"worker_mirrors,omitempty"`
	WorkerKPBaseURL    string   `json:"worker_kp_base_url,omitempty"`
	WorkerKPMirrors    []string `json:"worker_kp_mirrors,omitempty"`
	WorkerReferer      string   `json:"worker_referer,omitempty"`
	LoginEnv           string   `json:"login_env,omitempty"`
	PasswordEnv        string   `json:"password_env,omitempty"`
	Origin             string   `json:"origin,omitempty"`
	TokenEnv           string   `json:"token_env,omitempty"`
	TokenFallbacksEnv  string   `json:"token_fallbacks_env,omitempty"`
	SecretTokenEnv     string   `json:"secret_token_env,omitempty"`
	CookieEnv          string   `json:"cookie_env,omitempty"`
	IframeReferer      string   `json:"iframe_referer,omitempty"`
	PlaylistHostPrefix string   `json:"playlist_host_prefix,omitempty"`
	// AuthURL is the declarative anonymous-token endpoint (VK Video).
	AuthURL string `json:"auth_url,omitempty"`
	// ClientID is a public application identifier (VK Video anonymous token
	// flow); not a secret, but still declared in the manifest.
	ClientID string `json:"client_id,omitempty"`
	// Instances lists interchangeable public API instances (YouTube/Piped).
	Instances []string `json:"instances,omitempty"`
	// FrontSNI is the decoy TLS SNI used by the SNI-fronted player client
	// (YouTube InnerTube behind SNI filtering).
	FrontSNI string `json:"front_sni,omitempty"`
}

// AIFeed is a curated AI-series feed entry.
type AIFeed struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Tags      []string `json:"tags"`
	Enabled   bool     `json:"enabled"`
	URL       string   `json:"url"`
	OEmbedURL string   `json:"oembed_url,omitempty"`
}

// AISubtitleTranslation configures the subtitle translation hook.
type AISubtitleTranslation struct {
	Enabled        bool   `json:"enabled"`
	TargetLanguage string `json:"target_language"`
	ProviderMode   string `json:"provider_mode"`
}

// AISeriesSources describes AI-series feeds and subtitle translation.
type AISeriesSources struct {
	Adapter               string                `json:"adapter"`
	AISubtitleTranslation AISubtitleTranslation `json:"ai_subtitle_translation"`
	Feeds                 []AIFeed              `json:"feeds"`
}

// IPTVPlaylist is an M3U/M3U Plus playlist entry.
type IPTVPlaylist struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
	Type     string `json:"type"`
	URL      string `json:"url"`
	Enabled  bool   `json:"enabled"`
}

// AceStreamEngine configures the optional AceStream engine.
type AceStreamEngine struct {
	Enabled   bool   `json:"enabled"`
	Endpoint  string `json:"endpoint"`
	HLSPrefix string `json:"hls_prefix,omitempty"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

// IPTVXtreamSource describes an Xtream Codes-compatible provider. Credentials
// are referenced by env name only and validated against the manifest allowlist.
type IPTVXtreamSource struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	BaseURL     string `json:"base_url"`
	UsernameEnv string `json:"username_env,omitempty"`
	PasswordEnv string `json:"password_env,omitempty"`
	Enabled     bool   `json:"enabled"`
	Priority    int    `json:"priority,omitempty"`
}

// IPTVStalkerSource describes a Stalker Portal (MAC-auth) provider.
type IPTVStalkerSource struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	BaseURL  string `json:"base_url"`
	MACEnv   string `json:"mac_env,omitempty"`
	Enabled  bool   `json:"enabled"`
	Priority int    `json:"priority,omitempty"`
}

// IPTVSources describes IPTV playlists, EPG and failover settings.
type IPTVSources struct {
	AutoRefreshHours      int                 `json:"auto_refresh_hours"`
	FailoverByChannelName bool                `json:"failover_by_channel_name"`
	EPGXMLTVURLs          []string            `json:"epg_xmltv_urls"`
	Playlists             []IPTVPlaylist      `json:"playlists"`
	AceStreamEngine       AceStreamEngine     `json:"acestream_engine,omitempty"`
	XtreamSources         []IPTVXtreamSource  `json:"xtream_sources,omitempty"`
	StalkerSources        []IPTVStalkerSource `json:"stalker_sources,omitempty"`
}

// TubeAdapterConfig declares an isolated adult HTTP/tube adapter in the
// manifest (adult_vault_sources.tube_adapters). Endpoints are declarative and
// used only inside the Vault service.
type TubeAdapterConfig struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	BaseURL string `json:"base_url"`
	Enabled bool   `json:"enabled"`
}

// AdultVaultSources configures the isolated 18+ Vault.
type AdultVaultSources struct {
	Isolated                  bool                `json:"isolated"`
	RequireVaultToken         bool                `json:"require_vault_token"`
	DisableDiskThumbnailCache bool                `json:"disable_disk_thumbnail_cache"`
	DisableGlobalHistory      bool                `json:"disable_global_history"`
	TorrentIndexers           []string            `json:"torrent_indexers"`
	HTTPAdapters              []string            `json:"http_adapters"`
	TubeAdapters              []TubeAdapterConfig `json:"tube_adapters,omitempty"`
}

// SubtitleSource declares a subtitle search provider (Stremio-compatible
// addon endpoint).
type SubtitleSource struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	BaseURL  string `json:"base_url"`
	Priority int    `json:"priority,omitempty"`
	Enabled  bool   `json:"enabled"`
}

// LocalizationModel declares a downloadable Bergamot/Marian model pair.
type LocalizationModel struct {
	From        string `json:"from"`
	To          string `json:"to"`
	ModelURL    string `json:"model_url,omitempty"`
	LexURL      string `json:"lex_url,omitempty"`
	VocabURL    string `json:"vocab_url,omitempty"`
	ModelSHA256 string `json:"model_sha256,omitempty"`
	LexSHA256   string `json:"lex_sha256,omitempty"`
	VocabSHA256 string `json:"vocab_sha256,omitempty"`
}

// LocalizationVoice declares a Piper voice: either a tar.gz archive with
// *.onnx + *.onnx.json or direct model/config files. Binary is "embedded"
// (default legacy Piper binary) or "external" (Piper 1.9+ binary declared in
// tts.binaries).
type LocalizationVoice struct {
	ID           string `json:"id"`
	Language     string `json:"language,omitempty"`
	ArchiveURL   string `json:"archive_url,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	ModelURL     string `json:"model_url,omitempty"`
	ConfigURL    string `json:"config_url,omitempty"`
	ModelSHA256  string `json:"model_sha256,omitempty"`
	ConfigSHA256 string `json:"config_sha256,omitempty"`
	Binary       string `json:"binary,omitempty"`
}

// LocalizationLLM configures the optional OpenAI-compatible translator.
// API keys are never stored inline: only env variable names are allowed.
type LocalizationLLM struct {
	Enabled       bool   `json:"enabled"`
	BaseURL       string `json:"base_url,omitempty"`
	BaseURLEnv    string `json:"base_url_env,omitempty"`
	APIKeyEnv     string `json:"api_key_env,omitempty"`
	Model         string `json:"model,omitempty"`
	TimeoutMS     int    `json:"timeout_ms,omitempty"`
	MaxBatch      int    `json:"max_batch,omitempty"`
	MaxBatchChars int    `json:"max_batch_chars,omitempty"`
	MaxRetries    *int   `json:"max_retries,omitempty"`
}

// LocalizationTranslation configures the embedded/optional translator.
type LocalizationTranslation struct {
	Engine             string              `json:"engine"`
	Models             []LocalizationModel `json:"models,omitempty"`
	AllowDownload      bool                `json:"allow_download,omitempty"`
	FallbackToBergamot *bool               `json:"fallback_to_bergamot,omitempty"`
	LLM                *LocalizationLLM    `json:"llm,omitempty"`
}

// LocalizationPiperBinary declares an externally downloaded Piper 1.9+ binary
// archive (only HTTPS + mandatory SHA-256; extracted under LOCALIZATION_DIR).
type LocalizationPiperBinary struct {
	OS                string `json:"os"`
	Version           string `json:"version,omitempty"`
	URL               string `json:"url"`
	SHA256            string `json:"sha256"`
	Archive           string `json:"archive"`
	Exe               string `json:"exe"`
	EspeakData        string `json:"espeak_data,omitempty"`
	MaxArchiveBytes   int64  `json:"max_archive_bytes,omitempty"`
	MaxExtractedBytes int64  `json:"max_extracted_bytes,omitempty"`
}

// LocalizationTTS configures voice synthesis.
type LocalizationTTS struct {
	Engine        string                    `json:"engine"`
	DefaultVoice  string                    `json:"default_voice"`
	Voices        []LocalizationVoice       `json:"voices"`
	Binaries      []LocalizationPiperBinary `json:"binaries,omitempty"`
	AllowDownload bool                      `json:"allow_download,omitempty"`
}

// LocalizationLimits bounds subtitle sizes and job resources.
type LocalizationLimits struct {
	MaxCues          int   `json:"max_cues,omitempty"`
	MaxSubtitleBytes int64 `json:"max_subtitle_bytes,omitempty"`
	MaxJobs          int   `json:"max_jobs,omitempty"`
	JobTTLHours      int   `json:"job_ttl_hours,omitempty"`
	TTSWorkers       int   `json:"tts_workers,omitempty"`
	TTSConcurrency   int   `json:"tts_concurrency,omitempty"`
	MaxClipSeconds   int   `json:"max_clip_seconds,omitempty"`
	MaxAudioBytes    int64 `json:"max_audio_bytes,omitempty"`
}

// LocalizationConfig groups RU-localization settings (subtitles + voice).
type LocalizationConfig struct {
	Enabled               bool                    `json:"enabled"`
	TargetLanguage        string                  `json:"target_language"`
	DefaultSourceLanguage string                  `json:"default_source_language,omitempty"`
	Translation           LocalizationTranslation `json:"translation"`
	TTS                   LocalizationTTS         `json:"tts"`
	Limits                LocalizationLimits      `json:"limits"`
}

// IntroMarkersConfig declares the external skip-marker provider (TheIntroDB).
// IntroSubProvider configures an auxiliary skip-marker provider in the
// TheIntroDB -> AniSkip -> SponsorBlock chain (base URL, timeout, categories).
type IntroSubProvider struct {
	Enabled    bool     `json:"enabled"`
	BaseURL    string   `json:"base_url"`
	TimeoutMS  int      `json:"timeout_ms,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

type IntroMarkersConfig struct {
	Enabled         bool              `json:"enabled"`
	Provider        string            `json:"provider,omitempty"`
	BaseURL         string            `json:"base_url,omitempty"`
	TimeoutMS       int               `json:"timeout_ms,omitempty"`
	CacheTTLMinutes int               `json:"cache_ttl_minutes,omitempty"`
	AniSkip         *IntroSubProvider `json:"aniskip,omitempty"`
	SponsorBlock    *IntroSubProvider `json:"sponsorblock,omitempty"`
}

// ScrobblingConfig declares the declarative endpoints of external watch
// history services (Trakt, Shikimori). Secrets (OAuth tokens) are read from
// environment variables only and never stored in the manifest.
type ScrobblingConfig struct {
	Enabled          bool   `json:"enabled"`
	TraktBaseURL     string `json:"trakt_base_url,omitempty"`
	ShikimoriBaseURL string `json:"shikimori_base_url,omitempty"`
	TimeoutMS        int    `json:"timeout_ms,omitempty"`
}

// Manifest is the typed representation of sources.manifest.json.
type Manifest struct {
	ManifestVersion         string             `json:"manifest_version"`
	AutoUpdateIntervalHours int                `json:"auto_update_interval_hours"`
	FailoverPolicy          FailoverPolicy     `json:"failover_policy"`
	MetadataProviders       MetadataProviders  `json:"metadata_providers"`
	TorrentProviders        TorrentProviders   `json:"torrent_providers"`
	HTTPBalancers           []HTTPBalancer     `json:"http_balancers"`
	AISeriesSources         AISeriesSources    `json:"ai_series_sources"`
	IPTVSources             IPTVSources        `json:"iptv_sources"`
	AdultVaultSources       AdultVaultSources  `json:"adult_vault_sources"`
	MediaFeeds              MediaFeeds         `json:"media_feeds,omitempty"`
	SubtitleSources         []SubtitleSource   `json:"subtitle_sources,omitempty"`
	Localization            LocalizationConfig `json:"localization"`
	IntroMarkers            IntroMarkersConfig `json:"intro_markers,omitempty"`
	Scrobbling              ScrobblingConfig   `json:"scrobbling,omitempty"`
}

// MediaFeeds groups declarative RSS/Atom/JSON feeds for non-AI content
// categories (concerts, clips, etc.). Items are parsed with the same native
// feed/oEmbed extractor as AI series feeds and exposed as catalog providers.
type MediaFeeds struct {
	Concerts []AIFeed `json:"concerts,omitempty"`
	Clips    []AIFeed `json:"clips,omitempty"`
}

// IsPlaceholder reports whether a manifest value is an unresolved placeholder
// such as REPLACE_WITH_CURATED_RSS_1. Such entries must never be fetched.
func IsPlaceholder(value string) bool {
	return strings.Contains(value, "REPLACE_WITH_") || strings.Contains(value, "replace_with_")
}

// MetadataProviderByID finds an enabled provider by id across all sections.
func (m *Manifest) MetadataProviderByID(id string) (MetadataProvider, bool) {
	for _, entry := range m.MetadataProviders.All() {
		if entry.Provider.ID == id {
			return entry.Provider, true
		}
	}
	return MetadataProvider{}, false
}

// KidsAllowlist returns the rating allowlist configured for the kids profile.
func (m *Manifest) KidsAllowlist() []string {
	for _, p := range m.MetadataProviders.Kids {
		if p.Enabled && len(p.CertificationsAllow) > 0 {
			return p.CertificationsAllow
		}
	}
	return []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}
}

// KidsGenres returns the allowed genre ids for the kids profile.
func (m *Manifest) KidsGenres() []int {
	for _, p := range m.MetadataProviders.Kids {
		if p.Enabled && len(p.GenresInclude) > 0 {
			return p.GenresInclude
		}
	}
	return []int{16, 10751}
}

var (
	semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	envNameRe     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,63}$`)
	sha256Re      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	voiceIDRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	reNumericID   = regexp.MustCompile(`^\d{1,20}$`)
)

const (
	llmAPIKeyEnvAllowlist  = "LLM_TRANSLATION_API_KEY"
	llmBaseURLEnvAllowlist = "LLM_TRANSLATION_BASE_URL"
)

// balancerEnvAllowlist maps HTTP balancer env-reference fields to the exact
// environment variable names the manifest may reference. Any other name is
// rejected by validation and ignored at runtime (defense in depth against
// exfiltrating Hub secrets through a crafted manifest).
var balancerEnvAllowlist = map[string]map[string]bool{
	"login_env":           {"REZKA_LOGIN": true, "FILMIX_USER": true},
	"password_env":        {"REZKA_PASSWORD": true, "FILMIX_PASS": true, "XTREAM_PASSWORD": true},
	"token_env":           {"KODIK_TOKEN": true, "COLLAPS_TOKEN": true, "ALLOHA_TOKEN": true, "HDVB_TOKEN": true},
	"token_fallbacks_env": {"ALLOHA_TOKEN_FALLBACKS": true},
	"secret_token_env":    {"ALLOHA_SECRET_TOKEN": true},
	"cookie_env":          {"REZKA_COOKIE": true},
	"username_env":        {"XTREAM_USERNAME": true},
	"mac_env":             {"STALKER_MAC": true},
}

var reservedEnvPrefixes = []string{
	"HUB_", "VAULT_", "LLM_", "OMNI_", "ANDROID_", "GITHUB_", "UPDATE_", "TMDB_", "KP_", "TRAKT_",
	"OMDB_", "POISKKINO_", "PARSER_", "PROWLARR_", "CORS_", "SENTRY_", "JACRED_", "TORRSERVER_",
	"POCKETBASE_", "FLARESOLVERR_",
}

var reservedEnvNames = map[string]bool{
	"HOME": true, "PATH": true, "HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true,
	"ALL_PROXY": true, "USERPROFILE": true, "TEMP": true, "TMP": true, "HOSTNAME": true,
	"PORT": true, "PWD": true, "SHELL": true, "COMSPEC": true, "SYSTEMROOT": true,
}

func isReservedEnvName(name string) bool {
	if reservedEnvNames[name] {
		return true
	}
	for _, prefix := range reservedEnvPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// IsAllowedManifestEnvName reports whether name is one of the exact env
// variables the manifest schema is allowed to reference (balancer credential
// allowlist, excluding reserved prefixes). Used as runtime defense in depth.
func IsAllowedManifestEnvName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || !envNameRe.MatchString(name) || isReservedEnvName(name) {
		return false
	}
	for _, allowed := range balancerEnvAllowlist {
		if allowed[name] {
			return true
		}
	}
	return false
}

// validateManifestEnvRef validates an env-reference field outside the
// http_balancers section (IPTV xtream/stalker credentials) against the same
// allowlist mechanism.
func validateManifestEnvRef(section, field, value string) error {
	name := strings.TrimSpace(value)
	if name == "" {
		return nil
	}
	if !envNameRe.MatchString(name) {
		return fmt.Errorf("%s: %s %q должен быть именем переменной окружения", section, field, value)
	}
	if isReservedEnvName(name) {
		return fmt.Errorf("%s: %s %q использует зарезервированную переменную окружения", section, field, value)
	}
	allowed, ok := balancerEnvAllowlist[field]
	if !ok || !allowed[name] {
		return fmt.Errorf("%s: %s %q не входит в allowlist переменных окружения", section, field, value)
	}
	return nil
}

var sponsorBlockCategories = map[string]bool{
	"sponsor": true, "selfpromo": true, "interaction": true, "intro": true, "outro": true,
	"preview": true, "music_offtopic": true, "filler": true, "poi_highlight": true,
}

func validateIntroSubProvider(name string, cfg *IntroSubProvider, allowCategories bool) []string {
	var errs []string
	if cfg == nil || !cfg.Enabled {
		return errs
	}
	if !isHTTPURL(cfg.BaseURL) || IsPlaceholder(cfg.BaseURL) {
		errs = append(errs, fmt.Sprintf("intro_markers.%s.base_url должен быть абсолютным http(s) URL без плейсхолдеров", name))
	}
	if cfg.TimeoutMS < 0 || cfg.TimeoutMS > 30000 {
		errs = append(errs, fmt.Sprintf("intro_markers.%s.timeout_ms должен быть в диапазоне 0..30000", name))
	}
	if allowCategories {
		seen := map[string]bool{}
		for _, raw := range cfg.Categories {
			category := strings.ToLower(strings.TrimSpace(raw))
			if category == "" {
				continue
			}
			if !sponsorBlockCategories[category] {
				errs = append(errs, fmt.Sprintf("intro_markers.%s.categories: неизвестная категория %q", name, raw))
			}
			if seen[category] {
				errs = append(errs, fmt.Sprintf("intro_markers.%s.categories: дублирующаяся категория %q", name, raw))
			}
			seen[category] = true
		}
	} else if len(cfg.Categories) > 0 {
		errs = append(errs, fmt.Sprintf("intro_markers.%s.categories не поддерживается этим провайдером", name))
	}
	return errs
}

func validateBalancerEnvName(balancerID, field, value string) error {
	name := strings.TrimSpace(value)
	if name == "" {
		return nil
	}
	if !envNameRe.MatchString(name) {
		return fmt.Errorf("http_balancers.%s: %s %q должен быть именем переменной окружения", balancerID, field, value)
	}
	if isReservedEnvName(name) {
		return fmt.Errorf("http_balancers.%s: %s %q использует зарезервированную переменную окружения", balancerID, field, value)
	}
	allowed, ok := balancerEnvAllowlist[field]
	if !ok || !allowed[name] {
		return fmt.Errorf("http_balancers.%s: %s %q не входит в allowlist переменных окружения", balancerID, field, value)
	}
	return nil
}

func isPrivateOrLocalHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".")
}

// isPublicHTTPSURL accepts only HTTPS URLs with a public host and no userinfo.
// Local/private HTTP endpoints may be supplied by local environment variables,
// but never by a (potentially remote) manifest.
func isPublicHTTPSURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return false
	}
	return !isPrivateOrLocalHost(parsed.Hostname())
}

func isSafeRelativePath(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\:") {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func rejectInlineLLMSecrets(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil
	}
	var walk func(any, string) error
	walk = func(node any, path string) error {
		switch typed := node.(type) {
		case map[string]any:
			for key, value := range typed {
				lower := strings.ToLower(strings.TrimSpace(key))
				switch lower {
				case "api_key", "api-key", "apikey", "x-api-key", "llm_api_key", "client_secret",
					"token", "secret", "password", "authorization", "bearer":
					label := path
					if label != "" {
						label += "."
					}
					return fmt.Errorf("секрет %s%s нельзя хранить в манифесте — используйте api_key_env", label, key)
				}
				if err := walk(value, path+"."+key); err != nil {
					return err
				}
			}
		case []any:
			for i, value := range typed {
				if err := walk(value, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(root, "")
}

// kidsCertAllowlist is the fixed TZ white-list; manifests can only narrow it.
var kidsCertAllowlist = map[string]bool{
	"0+": true, "6+": true, "G": true, "PG": true, "TV-Y": true, "TV-Y7": true, "TV-G": true,
}

func isHTTPURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

var validCategories = map[string]bool{
	"movies": true, "series": true, "doramas": true, "kids": true, "anime": true, "adult": true,
	"concerts": true, "clips": true,
}

// Parse decodes and validates a manifest document. Warnings describe known
// unresolved entries (placeholders, undefined tube adapters) and do not fail
// the load.
func Parse(raw []byte) (*Manifest, []string, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, fmt.Errorf("манифест не является валидным JSON: %w", err)
	}
	warnings, err := Validate(&m, string(raw))
	if err != nil {
		return nil, warnings, err
	}
	return &m, warnings, nil
}

// Validate checks the structural and security invariants of the manifest.
func Validate(m *Manifest, raw string) ([]string, error) {
	var errs []string
	var warnings []string
	addErr := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	if err := rejectInlineLLMSecrets(raw); err != nil {
		addErr("манифест: %v", err)
	}

	if !semverPattern.MatchString(m.ManifestVersion) {
		addErr("manifest_version %q не в формате X.Y.Z", m.ManifestVersion)
	}
	if m.AutoUpdateIntervalHours <= 0 {
		addErr("auto_update_interval_hours должен быть > 0")
	}

	p := m.FailoverPolicy
	if p.HealthcheckIntervalMinutes <= 0 {
		addErr("failover_policy.healthcheck_interval_minutes должен быть > 0")
	}
	if p.TimeoutMS <= 0 {
		addErr("failover_policy.timeout_ms должен быть > 0")
	} else if p.TimeoutMS != 4500 {
		warnings = append(warnings, fmt.Sprintf("failover_policy.timeout_ms = %d, в ТЗ лимит 4500 мс", p.TimeoutMS))
	}
	if p.MaxConsecutiveFailuresBeforeDemote < 1 {
		addErr("failover_policy.max_consecutive_failures_before_demote должен быть >= 1")
	}
	if !p.UseProxyForParsersOnly {
		addErr("failover_policy.use_proxy_for_parsers_only должен быть true (split-tunnel)")
	}
	if !p.DirectStreamBypassProxy {
		addErr("failover_policy.direct_stream_bypass_proxy должен быть true (split-tunnel)")
	}

	// Metadata providers.
	for _, section := range []struct {
		name     string
		items    []MetadataProvider
		required bool
	}{
		{"movies_and_series", m.MetadataProviders.MoviesAndSeries, true},
		{"doramas", m.MetadataProviders.Doramas, true},
		{"ai_series", m.MetadataProviders.AISeries, true},
		{"kids", m.MetadataProviders.Kids, true},
		{"concerts", m.MetadataProviders.Concerts, false},
		{"clips", m.MetadataProviders.Clips, false},
	} {
		if len(section.items) == 0 {
			if section.required {
				addErr("metadata_providers.%s: пустой список провайдеров", section.name)
			}
			continue
		}
		seen := map[string]bool{}
		for _, provider := range section.items {
			if strings.TrimSpace(provider.ID) == "" {
				addErr("metadata_providers.%s: элемент без id", section.name)
				continue
			}
			if seen[provider.ID] {
				addErr("metadata_providers.%s: дублирующийся id %q", section.name, provider.ID)
			}
			seen[provider.ID] = true
			for _, target := range []struct {
				field    string
				value    string
				template bool
			}{
				{"base_url", provider.BaseURL, false},
				{"player_base_url", provider.PlayerBaseURL, false},
				{"wikidata_sparql_url", provider.WikidataURL, false},
				{"auth_url", provider.AuthURL, false},
				{"source_url_template", provider.SourceURLTemplate, true},
				{"thumbnail_url_template", provider.ThumbnailURLTemplate, true},
			} {
				rawURL := strings.TrimSpace(target.value)
				if rawURL == "" {
					continue
				}
				if provider.Enabled && IsPlaceholder(rawURL) {
					warnings = append(warnings, fmt.Sprintf("metadata_providers.%s.%s: заглушка %q", section.name, provider.ID, rawURL))
					continue
				}
				checkURL := rawURL
				if target.template {
					if unknown := templateUnknownPlaceholder(rawURL); unknown != "" {
						addErr("metadata_providers.%s.%s: неизвестный плейсхолдер {%s} в %s", section.name, provider.ID, unknown, target.field)
						continue
					}
					checkURL = expandTemplateForValidation(rawURL)
				}
				if provider.Enabled && !isHTTPURL(checkURL) {
					addErr("metadata_providers.%s.%s: %s должен быть абсолютным http(s) URL", section.name, provider.ID, target.field)
				}
			}
			for index, instance := range provider.Instances {
				rawInstance := strings.TrimSpace(instance)
				if rawInstance == "" {
					if provider.Enabled {
						addErr("metadata_providers.%s.%s: instances[%d] пустой", section.name, provider.ID, index)
					}
					continue
				}
				if provider.Enabled && IsPlaceholder(rawInstance) {
					warnings = append(warnings, fmt.Sprintf("metadata_providers.%s.%s: instances[%d] заглушка %q", section.name, provider.ID, index, rawInstance))
					continue
				}
				if provider.Enabled && !isHTTPURL(rawInstance) {
					addErr("metadata_providers.%s.%s: instances[%d] должен быть абсолютным http(s) URL", section.name, provider.ID, index)
				}
			}
			if provider.Enabled && provider.ID == "wikipedia_wikidata" {
				if strings.TrimSpace(provider.BaseURL) == "" || !isHTTPURL(provider.BaseURL) {
					addErr("metadata_providers.%s.%s: base_url обязателен (Wikipedia API)", section.name, provider.ID)
				}
				if strings.TrimSpace(provider.WikidataURL) == "" || !isHTTPURL(provider.WikidataURL) {
					addErr("metadata_providers.%s.%s: wikidata_sparql_url обязателен (Wikidata SPARQL)", section.name, provider.ID)
				}
			}
			if provider.Type != "" {
				switch provider.Type {
				case "yts", "anilibria", "kitsu", "anilist", "dailymotion", "internetarchive", "ivi", "omdb", "poiskkino",
					"vkvideo", "okru", "peertube", "rutube", "youtube",
					"animevost", "wikimedia", "nasa", "vimeo", "anime365":
				default:
					if provider.Enabled {
						warnings = append(warnings, fmt.Sprintf("metadata_providers.%s.%s: неизвестный type %q будет пропущен", section.name, provider.ID, provider.Type))
					}
				}
			}
			for _, cert := range provider.CertificationsAllow {
				if !kidsCertAllowlist[strings.ToUpper(strings.TrimSpace(cert))] {
					addErr("metadata_providers.%s.%s: сертификация %q вне детского white-list ТЗ (0+,6+,G,PG,TV-Y,TV-Y7,TV-G)", section.name, provider.ID, cert)
				}
			}
			if section.name == "kids" && provider.Enabled && len(provider.CertificationsAllow) == 0 {
				addErr("metadata_providers.kids.%s: certifications_allowlist обязателен (fail-closed)", provider.ID)
			}
			switch provider.Type {
			case "yts", "anilibria", "kitsu", "anilist", "dailymotion", "internetarchive", "ivi", "omdb", "poiskkino",
				"vkvideo", "okru", "peertube", "rutube", "youtube",
				"animevost", "wikimedia", "nasa", "vimeo", "anime365":
				if provider.Enabled && strings.TrimSpace(provider.BaseURL) == "" {
					addErr("metadata_providers.%s.%s: base_url обязателен для типа %q", section.name, provider.ID, provider.Type)
				}
				if provider.Type == "dailymotion" && provider.Enabled {
					if strings.TrimSpace(provider.PlayerBaseURL) == "" || !isHTTPURL(provider.PlayerBaseURL) {
						addErr("metadata_providers.%s.%s: player_base_url должен быть http(s) URL", section.name, provider.ID)
					}
				}
				if provider.Type == "vkvideo" && provider.Enabled {
					if strings.TrimSpace(provider.AuthURL) == "" || !isHTTPURL(provider.AuthURL) {
						addErr("metadata_providers.%s.%s: auth_url обязателен и должен быть http(s) URL", section.name, provider.ID)
					}
					clientID := strings.TrimSpace(provider.ClientID)
					if clientID == "" || !reNumericID.MatchString(clientID) {
						addErr("metadata_providers.%s.%s: client_id обязателен и должен быть числовым идентификатором", section.name, provider.ID)
					}
				}
				if provider.Type == "youtube" && provider.Enabled {
					if len(provider.Instances) == 0 {
						addErr("metadata_providers.%s.%s: instances обязателен для типа %q", section.name, provider.ID, provider.Type)
					}
					if tpl := strings.TrimSpace(provider.SourceURLTemplate); tpl == "" || !strings.Contains(tpl, "{video_id}") {
						addErr("metadata_providers.%s.%s: source_url_template обязателен и должен содержать {video_id}", section.name, provider.ID)
					}
					if tpl := strings.TrimSpace(provider.ThumbnailURLTemplate); tpl == "" || !strings.Contains(tpl, "{video_id}") {
						addErr("metadata_providers.%s.%s: thumbnail_url_template обязателен и должен содержать {video_id}", section.name, provider.ID)
					}
				}
			}
		}
	}

	// Torrent providers.
	aggregators := m.TorrentProviders.Aggregators
	if len(aggregators) == 0 {
		addErr("torrent_providers.aggregators: пустой список")
	}
	seenAgg := map[string]bool{}
	enabledTypes := map[string]bool{}
	for _, agg := range aggregators {
		if seenAgg[agg.ID] {
			addErr("torrent_providers.aggregators: дублирующийся id %q", agg.ID)
		}
		seenAgg[agg.ID] = true
		if agg.Enabled {
			enabledTypes[agg.Type] = true
		}
		for _, category := range agg.Categories {
			if !validCategories[category] {
				addErr("torrent_providers.aggregators.%s: неизвестная категория %q", agg.ID, category)
			}
		}
		directTracker := strings.HasPrefix(agg.Type, "direct_")
		switch agg.Type {
		case "jacred", "prowlarr", "knaben", "apibay", "torrents_csv", "bt4g", "eztv", "animegarden", "bitmagnet":
		default:
			if agg.Enabled && !directTracker {
				warnings = append(warnings, fmt.Sprintf("torrent_providers.aggregators.%s: неизвестный type %q будет пропущен", agg.ID, agg.Type))
			}
		}
		if agg.Type == "knaben" || agg.Type == "apibay" || agg.Type == "torrents_csv" ||
			agg.Type == "bt4g" || agg.Type == "eztv" || agg.Type == "animegarden" || agg.Type == "bitmagnet" || directTracker {
			rawURL := strings.TrimSpace(agg.BaseURL)
			if agg.Enabled {
				switch {
				case rawURL == "":
					addErr("torrent_providers.aggregators.%s: base_url обязателен для типа %q", agg.ID, agg.Type)
				case IsPlaceholder(rawURL):
					warnings = append(warnings, fmt.Sprintf("torrent_providers.aggregators.%s: заглушка %q", agg.ID, rawURL))
				case !isHTTPURL(rawURL):
					addErr("torrent_providers.aggregators.%s: base_url должен быть абсолютным http(s) URL", agg.ID)
				}
			}
		}
	}
	for _, required := range []string{"jacred", "prowlarr"} {
		if !enabledTypes[required] {
			addErr("torrent_providers.aggregators: нет включённого агрегатора типа %q", required)
		}
	}
	isolatedIndexers := map[string]bool{}
	seenIdx := map[string]bool{}
	for _, idx := range m.TorrentProviders.PreconfiguredIndexers {
		if seenIdx[idx.ID] {
			addErr("torrent_providers.preconfigured_indexers: дублирующийся id %q", idx.ID)
		}
		seenIdx[idx.ID] = true
		hasAdult := false
		for _, category := range idx.Categories {
			if !validCategories[category] {
				addErr("indexer.%s: неизвестная категория %q", idx.ID, category)
			}
			if category == "adult" {
				hasAdult = true
			}
		}
		if hasAdult && !idx.IsolatedVault {
			addErr("indexer.%s: индексер с категорией adult обязан иметь isolated_vault: true", idx.ID)
		}
		isolatedIndexers[idx.ID] = idx.IsolatedVault
	}

	// HTTP balancers.
	seenBal := map[string]bool{}
	for _, bal := range m.HTTPBalancers {
		if seenBal[bal.ID] {
			addErr("http_balancers: дублирующийся id %q", bal.ID)
		}
		seenBal[bal.ID] = true
		for _, category := range bal.Categories {
			if !validCategories[category] {
				addErr("http_balancers.%s: неизвестная категория %q", bal.ID, category)
			}
		}
		endpoints := append([]string{bal.BaseURL, bal.PlayerHost, bal.LinkHost, bal.EmbedHost, bal.Origin, bal.IframeReferer, bal.AuthURL}, bal.Mirrors...)
		endpoints = append(endpoints, bal.EmbedHosts...)
		endpoints = append(endpoints, bal.Instances...)
		endpoints = append(endpoints, bal.WorkerBaseURL, bal.WorkerKPBaseURL)
		endpoints = append(endpoints, bal.WorkerMirrors...)
		endpoints = append(endpoints, bal.WorkerKPMirrors...)
		if referer := strings.TrimSpace(bal.WorkerReferer); referer != "" && !isHTTPURL(referer) {
			addErr("http_balancers.%s: worker_referer должен быть абсолютным http(s) URL", bal.ID)
		}
		if strings.TrimSpace(bal.WorkerBaseURL) != "" && strings.TrimSpace(bal.WorkerReferer) == "" {
			addErr("http_balancers.%s: worker_referer обязателен при заданном worker_base_url", bal.ID)
		}
		if strings.TrimSpace(bal.WorkerKPBaseURL) != "" && strings.TrimSpace(bal.WorkerBaseURL) == "" {
			addErr("http_balancers.%s: worker_kp_base_url задан без worker_base_url", bal.ID)
		}
		for _, endpoint := range endpoints {
			if strings.TrimSpace(endpoint) == "" {
				continue
			}
			if IsPlaceholder(endpoint) {
				if bal.Enabled {
					warnings = append(warnings, fmt.Sprintf("http_balancers.%s: заглушка %q", bal.ID, endpoint))
				}
				continue
			}
			if !isHTTPURL(endpoint) {
				addErr("http_balancers.%s: endpoint %q должен начинаться с http(s)://", bal.ID, endpoint)
			}
		}
		if sni := strings.TrimSpace(bal.FrontSNI); sni != "" && !isValidHostname(sni) {
			addErr("http_balancers.%s: front_sni %q должен быть корректным именем хоста", bal.ID, bal.FrontSNI)
		}
		if prefix := strings.TrimSpace(bal.PlaylistHostPrefix); prefix != "" && !rePlaylistHostPrefix.MatchString(prefix) {
			addErr("http_balancers.%s: playlist_host_prefix %q должен быть именем хоста без схемы и пути", bal.ID, prefix)
		}
		if envName := strings.TrimSpace(bal.TokenFallbacksEnv); envName != "" && !envNameRe.MatchString(envName) {
			addErr("http_balancers.%s: token_fallbacks_env %q должен быть именем переменной окружения", bal.ID, bal.TokenFallbacksEnv)
		} else if err := validateBalancerEnvName(bal.ID, "token_fallbacks_env", bal.TokenFallbacksEnv); err != nil {
			addErr("%s", err.Error())
		}
		for idx, host := range bal.AppHeadersHosts {
			rawHost := strings.TrimSpace(host)
			if rawHost == "" {
				if bal.Enabled {
					addErr("http_balancers.%s: app_headers_hosts[%d] пустой", bal.ID, idx)
				}
				continue
			}
			if IsPlaceholder(rawHost) {
				if bal.Enabled {
					warnings = append(warnings, fmt.Sprintf("http_balancers.%s: app_headers_hosts[%d] заглушка %q", bal.ID, idx, rawHost))
				}
				continue
			}
			if !isValidHostname(rawHost) {
				addErr("http_balancers.%s: app_headers_hosts[%d] %q должен быть именем хоста без схемы", bal.ID, idx, rawHost)
			}
		}
		for _, target := range []struct {
			field string
			value string
		}{
			{"login_env", bal.LoginEnv},
			{"password_env", bal.PasswordEnv},
			{"token_env", bal.TokenEnv},
			{"token_fallbacks_env", bal.TokenFallbacksEnv},
			{"secret_token_env", bal.SecretTokenEnv},
			{"cookie_env", bal.CookieEnv},
		} {
			if target.field == "token_fallbacks_env" {
				// Already validated above with its dedicated message.
				continue
			}
			if err := validateBalancerEnvName(bal.ID, target.field, target.value); err != nil {
				addErr("%s", err.Error())
			}
		}
		if clientID := strings.TrimSpace(bal.ClientID); clientID != "" && !reNumericID.MatchString(clientID) {
			addErr("http_balancers.%s: client_id %q должен быть числовым идентификатором", bal.ID, bal.ClientID)
		}
		if bal.Enabled && bal.ID == "vkvideo_adapter" && strings.TrimSpace(bal.ClientID) == "" {
			addErr("http_balancers.%s: client_id обязателен и должен быть числовым идентификатором", bal.ID)
		}
		if bal.Enabled && (bal.ID == "vkvideo_adapter" || bal.ID == "ivi_adapter" || bal.ID == "youtube_adapter") && strings.TrimSpace(bal.BaseURL) == "" {
			addErr("http_balancers.%s: base_url обязателен", bal.ID)
		}
		if bal.Enabled && bal.ID == "vkvideo_adapter" && (strings.TrimSpace(bal.AuthURL) == "" || !isHTTPURL(bal.AuthURL)) {
			addErr("http_balancers.%s: auth_url обязателен и должен быть абсолютным http(s) URL", bal.ID)
		}
		if bal.Enabled && bal.ID == "youtube_adapter" {
			if len(bal.Instances) == 0 {
				addErr("http_balancers.%s: instances должен быть непустым", bal.ID)
			}
			if strings.TrimSpace(bal.FrontSNI) == "" || !isValidHostname(bal.FrontSNI) {
				addErr("http_balancers.%s: front_sni обязателен и должен быть корректным именем хоста", bal.ID)
			}
		}
	}

	// AI series feeds.
	if strings.TrimSpace(m.AISeriesSources.Adapter) == "" {
		addErr("ai_series_sources.adapter обязателен")
	}
	seenFeed := map[string]bool{}
	for _, feed := range m.AISeriesSources.Feeds {
		if seenFeed[feed.ID] {
			addErr("ai_series_sources.feeds: дублирующийся id %q", feed.ID)
		}
		seenFeed[feed.ID] = true
		if IsPlaceholder(feed.URL) {
			if feed.Enabled {
				warnings = append(warnings, fmt.Sprintf("ai_series_sources.feeds.%s: включён с заглушкой %q — не индексируется до замены", feed.ID, feed.URL))
			}
			continue
		}
		if feed.Enabled && !isHTTPURL(feed.URL) {
			addErr("ai_series_sources.feeds.%s: url должен начинаться с http(s)://", feed.ID)
		}
		if rawOEmbed := strings.TrimSpace(feed.OEmbedURL); rawOEmbed != "" {
			if IsPlaceholder(rawOEmbed) {
				if feed.Enabled {
					warnings = append(warnings, fmt.Sprintf("ai_series_sources.feeds.%s: oembed_url содержит заглушку %q", feed.ID, rawOEmbed))
				}
			} else if !isHTTPURL(rawOEmbed) {
				addErr("ai_series_sources.feeds.%s: oembed_url должен начинаться с http(s)://", feed.ID)
			}
		}
	}

	// IPTV.
	if m.IPTVSources.AutoRefreshHours <= 0 {
		addErr("iptv_sources.auto_refresh_hours должен быть > 0")
	}
	if len(m.IPTVSources.EPGXMLTVURLs) == 0 {
		addErr("iptv_sources.epg_xmltv_urls должен быть непустым")
	}
	seenPlaylist := map[string]bool{}
	for _, pl := range m.IPTVSources.Playlists {
		if seenPlaylist[pl.ID] {
			addErr("iptv_sources.playlists: дублирующийся id %q", pl.ID)
		}
		seenPlaylist[pl.ID] = true
		if IsPlaceholder(pl.URL) {
			if pl.Enabled {
				warnings = append(warnings, fmt.Sprintf("iptv_sources.playlists.%s: включён с заглушкой %q — не загружается по сети", pl.ID, pl.URL))
			}
			continue
		}
		if pl.Enabled && !strings.HasPrefix(pl.URL, "http") {
			addErr("iptv_sources.playlists.%s: url должен начинаться с http(s)://", pl.ID)
		}
	}
	seenXtream := map[string]bool{}
	for _, src := range m.IPTVSources.XtreamSources {
		if seenXtream[src.ID] || seenPlaylist[src.ID] {
			addErr("iptv_sources.xtream_sources: дублирующийся id %q", src.ID)
		}
		seenXtream[src.ID] = true
		if strings.TrimSpace(src.ID) == "" {
			addErr("iptv_sources.xtream_sources: элемент без id")
			continue
		}
		if src.Enabled && (!isHTTPURL(src.BaseURL) || IsPlaceholder(src.BaseURL)) {
			addErr("iptv_sources.xtream_sources.%s: base_url должен быть абсолютным http(s) URL", src.ID)
		}
		for _, target := range []struct {
			field string
			value string
		}{{"username_env", src.UsernameEnv}, {"password_env", src.PasswordEnv}} {
			if err := validateManifestEnvRef("iptv_sources.xtream_sources."+src.ID, target.field, target.value); err != nil {
				addErr("%s", err.Error())
			}
		}
		if src.Enabled && (strings.TrimSpace(src.UsernameEnv) == "" || strings.TrimSpace(src.PasswordEnv) == "") {
			addErr("iptv_sources.xtream_sources.%s: username_env и password_env обязательны", src.ID)
		}
	}
	for _, src := range m.IPTVSources.StalkerSources {
		if src.ID != "" && (seenXtream[src.ID] || seenPlaylist[src.ID]) {
			addErr("iptv_sources.stalker_sources: дублирующийся id %q", src.ID)
		}
		seenXtream[src.ID] = true
		if strings.TrimSpace(src.ID) == "" {
			addErr("iptv_sources.stalker_sources: элемент без id")
			continue
		}
		if src.Enabled && (!isHTTPURL(src.BaseURL) || IsPlaceholder(src.BaseURL)) {
			addErr("iptv_sources.stalker_sources.%s: base_url должен быть абсолютным http(s) URL", src.ID)
		}
		if err := validateManifestEnvRef("iptv_sources.stalker_sources."+src.ID, "mac_env", src.MACEnv); err != nil {
			addErr("%s", err.Error())
		}
		if src.Enabled && strings.TrimSpace(src.MACEnv) == "" {
			addErr("iptv_sources.stalker_sources.%s: mac_env обязателен", src.ID)
		}
	}
	if ace := m.IPTVSources.AceStreamEngine; ace.Enabled {
		if !isHTTPURL(ace.Endpoint) || IsPlaceholder(ace.Endpoint) {
			addErr("iptv_sources.acestream_engine.endpoint должен быть абсолютным http(s) URL")
		}
		if ace.TimeoutMS < 0 || ace.TimeoutMS > 60000 {
			addErr("iptv_sources.acestream_engine.timeout_ms должен быть в диапазоне 0..60000")
		}
		if prefix := strings.TrimSpace(ace.HLSPrefix); prefix != "" && (len(prefix) > 512 || strings.ContainsAny(prefix, " \t\r\n")) {
			addErr("iptv_sources.acestream_engine.hls_prefix должен быть не длиннее 512 символов без пробелов")
		}
	}

	// Media feeds (concerts, clips): validate URLs/placeholders like AI feeds.
	for _, section := range []struct {
		name  string
		feeds []AIFeed
	}{
		{"concerts", m.MediaFeeds.Concerts},
		{"clips", m.MediaFeeds.Clips},
	} {
		seenFeed := map[string]bool{}
		for _, feed := range section.feeds {
			if strings.TrimSpace(feed.ID) == "" {
				addErr("media_feeds.%s: запись без id", section.name)
				continue
			}
			if seenFeed[feed.ID] {
				addErr("media_feeds.%s: дублирующийся id %q", section.name, feed.ID)
			}
			seenFeed[feed.ID] = true
			if feed.Enabled && IsPlaceholder(feed.URL) {
				warnings = append(warnings, fmt.Sprintf("media_feeds.%s.%s: заглушка %q будет пропущена", section.name, feed.ID, feed.URL))
				continue
			}
			if feed.Enabled && !isHTTPURL(feed.URL) {
				addErr("media_feeds.%s.%s: url должен начинаться с http(s)://", section.name, feed.ID)
			}
			if rawOEmbed := strings.TrimSpace(feed.OEmbedURL); rawOEmbed != "" {
				if IsPlaceholder(rawOEmbed) {
					if feed.Enabled {
						warnings = append(warnings, fmt.Sprintf("media_feeds.%s.%s: oembed_url содержит заглушку %q", section.name, feed.ID, rawOEmbed))
					}
				} else if !isHTTPURL(rawOEmbed) {
					addErr("media_feeds.%s.%s: oembed_url должен начинаться с http(s)://", section.name, feed.ID)
				}
			}
		}
	}

	// Localization: subtitle sources and RU translation/voice settings.
	seenSubtitleSource := map[string]bool{}
	for _, src := range m.SubtitleSources {
		if strings.TrimSpace(src.ID) == "" {
			addErr("subtitle_sources: элемент без id")
			continue
		}
		if seenSubtitleSource[src.ID] {
			addErr("subtitle_sources: дублирующийся id %q", src.ID)
		}
		seenSubtitleSource[src.ID] = true
		if !src.Enabled {
			continue
		}
		switch src.Type {
		case "stremio_addons", "opensubtitles_v3", "opensubtitles_rest", "subf2m", "fansubs", "subvault", "bsplayer":
		default:
			addErr("subtitle_sources.%s: неизвестный type %q (ожидается stremio_addons, opensubtitles_v3, opensubtitles_rest, subf2m, fansubs, subvault или bsplayer)", src.ID, src.Type)
		}
		if !isHTTPURL(src.BaseURL) || IsPlaceholder(src.BaseURL) {
			addErr("subtitle_sources.%s: base_url должен быть абсолютным http(s) URL без плейсхолдеров", src.ID)
		}
	}
	loc := m.Localization
	if loc.Enabled {
		lang := strings.ToLower(strings.TrimSpace(loc.TargetLanguage))
		if lang == "" || len(lang) < 2 || len(lang) > 3 {
			addErr("localization.target_language должен быть кодом языка (например ru)")
		}
		if strings.TrimSpace(loc.DefaultSourceLanguage) != "" {
			dl := strings.ToLower(strings.TrimSpace(loc.DefaultSourceLanguage))
			if len(dl) < 2 || len(dl) > 3 {
				addErr("localization.default_source_language должен быть кодом языка")
			}
		}
		engine := strings.ToLower(strings.TrimSpace(loc.Translation.Engine))
		if engine == "" {
			engine = "bergamot"
		}
		if engine == "openai_compatible" {
			engine = "llm"
		}
		if engine != "bergamot" && engine != "llm" {
			addErr("localization.translation.engine: поддерживается bergamot, llm или openai_compatible (получено %q)", loc.Translation.Engine)
		}
		fallback := loc.Translation.FallbackToBergamot == nil || *loc.Translation.FallbackToBergamot
		if engine == "llm" {
			llmCfg := loc.Translation.LLM
			if llmCfg == nil || !llmCfg.Enabled {
				addErr("localization.translation.llm: для engine=llm требуется объект llm с enabled=true")
			} else {
				if strings.TrimSpace(llmCfg.Model) == "" {
					addErr("localization.translation.llm.model обязателен при engine=llm")
				}
				if strings.TrimSpace(llmCfg.BaseURL) == "" && strings.TrimSpace(llmCfg.BaseURLEnv) == "" {
					addErr("localization.translation.llm: нужен base_url или base_url_env")
				}
				if baseURL := strings.TrimSpace(llmCfg.BaseURL); baseURL != "" && (!isPublicHTTPSURL(baseURL) || IsPlaceholder(baseURL)) {
					addErr("localization.translation.llm.base_url должен быть публичным https:// URL (локальный endpoint задавайте через base_url_env)")
				}
				if envName := strings.TrimSpace(llmCfg.APIKeyEnv); envName != llmAPIKeyEnvAllowlist || !envNameRe.MatchString(envName) {
					addErr("localization.translation.llm.api_key_env: разрешена только переменная %s", llmAPIKeyEnvAllowlist)
				}
				if envName := strings.TrimSpace(llmCfg.BaseURLEnv); envName != "" && (envName != llmBaseURLEnvAllowlist || !envNameRe.MatchString(envName)) {
					addErr("localization.translation.llm.base_url_env: разрешена только переменная %s", llmBaseURLEnvAllowlist)
				}
				if llmCfg.TimeoutMS != 0 && (llmCfg.TimeoutMS < 1000 || llmCfg.TimeoutMS > 120000) {
					addErr("localization.translation.llm.timeout_ms должен быть 0 или 1000..120000")
				}
				if llmCfg.MaxBatch != 0 && (llmCfg.MaxBatch < 1 || llmCfg.MaxBatch > 64) {
					addErr("localization.translation.llm.max_batch должен быть 0 или 1..64")
				}
				if llmCfg.MaxBatchChars != 0 && (llmCfg.MaxBatchChars < 200 || llmCfg.MaxBatchChars > 32000) {
					addErr("localization.translation.llm.max_batch_chars должен быть 0 или 200..32000")
				}
				if llmCfg.MaxRetries != nil && (*llmCfg.MaxRetries < 0 || *llmCfg.MaxRetries > 3) {
					addErr("localization.translation.llm.max_retries должен быть 0..3")
				}
			}
		} else if loc.Translation.LLM != nil && loc.Translation.LLM.Enabled {
			addErr("localization.translation.llm.enabled=true требует engine=llm (или openai_compatible)")
		}
		if len(loc.Translation.Models) == 0 && (engine == "bergamot" || fallback) {
			addErr("localization.translation.models: нужна хотя бы одна модель перевода (например en->ru)")
		}
		seenPair := map[string]bool{}
		for i, model := range loc.Translation.Models {
			from := strings.ToLower(strings.TrimSpace(model.From))
			to := strings.ToLower(strings.TrimSpace(model.To))
			if len(from) < 2 || len(from) > 3 || len(to) < 2 || len(to) > 3 || from == to {
				addErr("localization.translation.models[%d]: некорректная пара языков %q->%q", i, model.From, model.To)
			}
			pair := from + ">" + to
			if seenPair[pair] {
				addErr("localization.translation.models[%d]: дублирующаяся пара %s", i, pair)
			}
			seenPair[pair] = true
			for _, rawURL := range []string{model.ModelURL, model.LexURL, model.VocabURL} {
				if strings.TrimSpace(rawURL) != "" && !isHTTPURL(rawURL) {
					addErr("localization.translation.models[%d]: URL модели должен быть http(s)", i)
				}
			}
			allURLEmpty := strings.TrimSpace(model.ModelURL) == "" && strings.TrimSpace(model.LexURL) == "" && strings.TrimSpace(model.VocabURL) == ""
			if allURLEmpty && !(from == "en" && to == "ru") {
				addErr("localization.translation.models[%d]: для пары %s->%s нужны model_url/lex_url/vocab_url", i, from, to)
			}
			for _, hash := range []string{model.ModelSHA256, model.LexSHA256, model.VocabSHA256} {
				if strings.TrimSpace(hash) != "" && len(strings.TrimSpace(hash)) != 64 {
					addErr("localization.translation.models[%d]: SHA-256 должен быть 64 hex-символа", i)
				}
			}
		}
		ttsEngine := strings.ToLower(strings.TrimSpace(loc.TTS.Engine))
		if ttsEngine == "" {
			ttsEngine = "piper"
		}
		if ttsEngine != "piper" {
			addErr("localization.tts.engine: поддерживается только piper (получено %q)", loc.TTS.Engine)
		}
		if strings.TrimSpace(loc.TTS.DefaultVoice) == "" {
			addErr("localization.tts.default_voice обязателен")
		}
		seenVoice := map[string]bool{}
		for i, voice := range loc.TTS.Voices {
			id := strings.TrimSpace(voice.ID)
			if id == "" {
				addErr("localization.tts.voices[%d]: пустой id", i)
				continue
			}
			if !voiceIDRe.MatchString(id) {
				addErr("localization.tts.voices[%d]: некорректный id %q (только буквы/цифры/._-, без ведущей точки)", i, id)
			}
			if seenVoice[id] {
				addErr("localization.tts.voices: дублирующийся id %q", id)
			}
			seenVoice[id] = true
			binaryKind := strings.ToLower(strings.TrimSpace(voice.Binary))
			if binaryKind == "" {
				binaryKind = "embedded"
			}
			if binaryKind != "embedded" && binaryKind != "external" {
				addErr("localization.tts.voices.%s: binary должен быть embedded или external", id)
			}
			directModel := strings.TrimSpace(voice.ModelURL) != "" || strings.TrimSpace(voice.ConfigURL) != ""
			if strings.TrimSpace(voice.ArchiveURL) == "" && !directModel {
				addErr("localization.tts.voices.%s: нужен archive_url или model_url+config_url", id)
			}
			archiveURL := strings.TrimSpace(voice.ArchiveURL)
			if archiveURL != "" {
				if !isPublicHTTPSURL(archiveURL) || IsPlaceholder(archiveURL) {
					addErr("localization.tts.voices.%s: archive_url должен быть публичным https:// URL", id)
				}
				if !sha256Re.MatchString(strings.ToLower(strings.TrimSpace(voice.SHA256))) {
					addErr("localization.tts.voices.%s: sha256 архива голоса обязателен (64 hex-символа)", id)
				}
			}
			if directModel {
				if !isPublicHTTPSURL(voice.ModelURL) || IsPlaceholder(voice.ModelURL) || !isPublicHTTPSURL(voice.ConfigURL) || IsPlaceholder(voice.ConfigURL) {
					addErr("localization.tts.voices.%s: model_url и config_url должны быть публичными https:// URL", id)
				}
				if !sha256Re.MatchString(strings.ToLower(strings.TrimSpace(voice.ModelSHA256))) {
					addErr("localization.tts.voices.%s: model_sha256 обязателен (64 hex-символа)", id)
				}
				if !sha256Re.MatchString(strings.ToLower(strings.TrimSpace(voice.ConfigSHA256))) {
					addErr("localization.tts.voices.%s: config_sha256 обязателен (64 hex-символа)", id)
				}
			}
			for _, hash := range []string{voice.SHA256, voice.ModelSHA256, voice.ConfigSHA256} {
				if trimmed := strings.TrimSpace(hash); trimmed != "" && !sha256Re.MatchString(strings.ToLower(trimmed)) {
					addErr("localization.tts.voices.%s: sha256 должен быть 64 hex-символа", id)
				}
			}
		}
		if len(seenVoice) > 0 && !seenVoice[strings.TrimSpace(loc.TTS.DefaultVoice)] {
			addErr("localization.tts.default_voice %q не найден в voices", loc.TTS.DefaultVoice)
		}
		hasExternalVoice := false
		for _, voice := range loc.TTS.Voices {
			if strings.EqualFold(strings.TrimSpace(voice.Binary), "external") {
				hasExternalVoice = true
			}
		}
		if hasExternalVoice && len(loc.TTS.Binaries) == 0 {
			addErr("localization.tts.binaries: для голосов с binary=external нужен хотя бы один бинарник Piper 1.9+")
		}
		seenBinaryOS := map[string]bool{}
		for i, bin := range loc.TTS.Binaries {
			osName := strings.ToLower(strings.TrimSpace(bin.OS))
			if osName != "windows" && osName != "linux" {
				addErr("localization.tts.binaries[%d]: os должен быть windows или linux", i)
			}
			if seenBinaryOS[osName] {
				addErr("localization.tts.binaries: дублирующийся os %q", osName)
			}
			seenBinaryOS[osName] = true
			if !isPublicHTTPSURL(bin.URL) || IsPlaceholder(bin.URL) {
				addErr("localization.tts.binaries[%d]: url должен быть публичным https:// URL", i)
			}
			if !sha256Re.MatchString(strings.ToLower(strings.TrimSpace(bin.SHA256))) {
				addErr("localization.tts.binaries[%d]: sha256 обязателен (64 hex-символа)", i)
			}
			archive := strings.ToLower(strings.TrimSpace(bin.Archive))
			if archive != "zip" && archive != "tar.gz" {
				addErr("localization.tts.binaries[%d]: archive должен быть zip или tar.gz", i)
			}
			if !isSafeRelativePath(bin.Exe) {
				addErr("localization.tts.binaries[%d]: exe должен быть безопасным относительным путём", i)
			}
			if strings.TrimSpace(bin.EspeakData) != "" && !isSafeRelativePath(bin.EspeakData) {
				addErr("localization.tts.binaries[%d]: espeak_data должен быть безопасным относительным путём", i)
			}
			if bin.MaxArchiveBytes < 0 || bin.MaxArchiveBytes > 200<<20 {
				addErr("localization.tts.binaries[%d]: max_archive_bytes вне диапазона 0..209715200", i)
			}
			if bin.MaxExtractedBytes < 0 || bin.MaxExtractedBytes > 400<<20 {
				addErr("localization.tts.binaries[%d]: max_extracted_bytes вне диапазона 0..419430400", i)
			}
		}
		if loc.Limits.MaxCues < 0 || loc.Limits.MaxSubtitleBytes < 0 || loc.Limits.MaxJobs < 0 || loc.Limits.JobTTLHours < 0 {
			addErr("localization.limits: отрицательные значения недопустимы")
		}
		if loc.Limits.TTSWorkers < 0 || loc.Limits.TTSWorkers > 4 {
			addErr("localization.limits.tts_workers должен быть 0..4")
		}
		if loc.Limits.TTSConcurrency < 0 || loc.Limits.TTSConcurrency > 8 {
			addErr("localization.limits.tts_concurrency должен быть 0..8")
		}
		if loc.Limits.MaxClipSeconds < 0 || loc.Limits.MaxClipSeconds > 120 {
			addErr("localization.limits.max_clip_seconds должен быть 0..120")
		}
		if loc.Limits.MaxAudioBytes < 0 || loc.Limits.MaxAudioBytes > 2<<30 {
			addErr("localization.limits.max_audio_bytes должен быть 0..2147483648")
		}
	}

	// Intro/credits skip markers (TheIntroDB-compatible provider).
	if im := m.IntroMarkers; im.Enabled {
		provider := strings.ToLower(strings.TrimSpace(im.Provider))
		if provider != "" && provider != "theintrodb" {
			addErr("intro_markers.provider: поддерживается только theintrodb (получено %q)", im.Provider)
		}
		if !isHTTPURL(im.BaseURL) || IsPlaceholder(im.BaseURL) {
			addErr("intro_markers.base_url должен быть абсолютным http(s) URL")
		}
		if im.TimeoutMS < 0 || im.TimeoutMS > 30000 {
			addErr("intro_markers.timeout_ms должен быть в диапазоне 0..30000")
		}
		if im.CacheTTLMinutes < 0 {
			addErr("intro_markers.cache_ttl_minutes не может быть отрицательным")
		}
		for _, errMsg := range validateIntroSubProvider("aniskip", im.AniSkip, false) {
			addErr("%s", errMsg)
		}
		for _, errMsg := range validateIntroSubProvider("sponsorblock", im.SponsorBlock, true) {
			addErr("%s", errMsg)
		}
	}

	// External scrobbling endpoints (Trakt / Shikimori). Optional section:
	// empty URLs keep the integration disabled.
	if sc := m.Scrobbling; sc.Enabled {
		for _, item := range []struct {
			name string
			url  string
		}{
			{"trakt_base_url", sc.TraktBaseURL},
			{"shikimori_base_url", sc.ShikimoriBaseURL},
		} {
			if strings.TrimSpace(item.url) != "" && (!isHTTPURL(item.url) || IsPlaceholder(item.url)) {
				addErr("scrobbling.%s должен быть http(s) URL без плейсхолдеров", item.name)
			}
		}
		if sc.TimeoutMS < 0 || sc.TimeoutMS > 30000 {
			addErr("scrobbling.timeout_ms должен быть в диапазоне 0..30000")
		}
	}

	// Adult vault isolation invariants.
	v := m.AdultVaultSources
	if !v.Isolated {
		addErr("adult_vault_sources.isolated обязан быть true")
	}
	if !v.RequireVaultToken {
		addErr("adult_vault_sources.require_vault_token обязан быть true")
	}
	if !v.DisableDiskThumbnailCache {
		addErr("adult_vault_sources.disable_disk_thumbnail_cache обязан быть true")
	}
	if !v.DisableGlobalHistory {
		addErr("adult_vault_sources.disable_global_history обязан быть true")
	}
	if len(v.TorrentIndexers) == 0 {
		addErr("adult_vault_sources.torrent_indexers должен быть непустым")
	}
	for _, id := range v.TorrentIndexers {
		isolated, ok := isolatedIndexers[id]
		if !ok {
			addErr("adult_vault_sources.torrent_indexers: %q не описан в preconfigured_indexers", id)
		} else if !isolated {
			addErr("adult_vault_sources.torrent_indexers: %q не имеет isolated_vault: true", id)
		}
	}
	if len(v.HTTPAdapters) == 0 {
		addErr("adult_vault_sources.http_adapters должен быть непустым")
	}
	for idx, id := range v.HTTPAdapters {
		defined := false
		for _, adapter := range v.TubeAdapters {
			if adapter.ID == id && adapter.Enabled {
				defined = true
				break
			}
		}
		if !defined {
			addErr("adult_vault_sources.http_adapters[%d]: %q не описан среди включённых tube_adapters", idx, id)
		}
	}
	httpAdapterSet := map[string]bool{}
	for _, id := range v.HTTPAdapters {
		httpAdapterSet[strings.TrimSpace(id)] = true
	}
	seenTube := map[string]bool{}
	for _, adapter := range v.TubeAdapters {
		if strings.TrimSpace(adapter.ID) == "" {
			addErr("adult_vault_sources.tube_adapters: адаптер без id")
			continue
		}
		if seenTube[adapter.ID] {
			addErr("adult_vault_sources.tube_adapters: дублирующийся id %q", adapter.ID)
		}
		seenTube[adapter.ID] = true
		if adapter.Enabled && !httpAdapterSet[adapter.ID] {
			addErr("adult_vault_sources.tube_adapters.%s: адаптер не указан в http_adapters", adapter.ID)
		}
		if adapter.Enabled && adapter.BaseURL == "" {
			addErr("adult_vault_sources.tube_adapters.%s: base_url обязателен", adapter.ID)
		}
		if adapter.BaseURL != "" && !isHTTPURL(adapter.BaseURL) {
			addErr("adult_vault_sources.tube_adapters.%s: base_url должен начинаться с http(s)://", adapter.ID)
		}
	}

	if len(errs) > 0 {
		return warnings, errors.New("манифест не прошёл валидацию: " + strings.Join(errs, "; "))
	}
	return warnings, nil
}
