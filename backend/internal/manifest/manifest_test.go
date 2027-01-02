package manifest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseRepositoryManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	m, warnings, err := Parse(raw)
	if err != nil {
		t.Fatalf("repository manifest must be valid: %v", err)
	}
	if m.FailoverPolicy.TimeoutMS != 4500 || m.FailoverPolicy.MaxConsecutiveFailuresBeforeDemote != 3 {
		t.Fatalf("unexpected failover policy: %+v", m.FailoverPolicy)
	}
	if m.FailoverPolicy.HealthcheckIntervalMinutes != 15 {
		t.Fatalf("healthcheck interval = %d", m.FailoverPolicy.HealthcheckIntervalMinutes)
	}
	if !m.AdultVaultSources.Isolated || !m.AdultVaultSources.RequireVaultToken {
		t.Fatalf("vault flags must be isolated: %+v", m.AdultVaultSources)
	}
	if len(m.TorrentProviders.PreconfiguredIndexers) != 11 {
		t.Fatalf("indexers = %d, want 11", len(m.TorrentProviders.PreconfiguredIndexers))
	}
	// All Q3/Q4 placeholders are resolved: no warnings remain in the manifest.
	var placeholderWarnings, adapterWarnings int
	for _, w := range warnings {
		if strings.Contains(w, "REPLACE_WITH_") {
			placeholderWarnings++
		}
		if strings.Contains(w, "tube_adapter") {
			adapterWarnings++
		}
	}
	if placeholderWarnings != 0 || len(warnings) != 0 {
		t.Fatalf("unexpected manifest warnings (placeholders=%d): %v", placeholderWarnings, warnings)
	}
	if adapterWarnings != 0 {
		t.Fatalf("tube adapter warnings = %d, want 0 (Q3 resolved by tube_adapters): %v", adapterWarnings, warnings)
	}
	if m.ManifestVersion != "1.6.0" {
		t.Fatalf("manifest_version = %q, want 1.6.0", m.ManifestVersion)
	}
	if len(m.AISeriesSources.Feeds) != 3 {
		t.Fatalf("ai feeds = %d, want 3", len(m.AISeriesSources.Feeds))
	}
	for _, feed := range m.AISeriesSources.Feeds {
		if !feed.Enabled || feed.URL == "" || strings.Contains(feed.URL, "REPLACE_WITH_") {
			t.Fatalf("ai feed not configured: %+v", feed)
		}
	}
	var backup *IPTVPlaylist
	for i := range m.IPTVSources.Playlists {
		if m.IPTVSources.Playlists[i].ID == "iptv_backup_general" {
			backup = &m.IPTVSources.Playlists[i]
		}
	}
	if backup == nil || !backup.Enabled || !strings.HasPrefix(backup.URL, "https://iptv-org.github.io/") {
		t.Fatalf("iptv backup playlist not configured: %+v", backup)
	}
	if m.Localization.Translation.Engine != "bergamot" || m.Localization.Translation.LLM == nil ||
		m.Localization.Translation.LLM.Enabled || len(m.Localization.TTS.Binaries) != 2 ||
		len(m.Localization.TTS.Voices) < 4 || m.Localization.Limits.TTSWorkers == 0 ||
		m.Localization.Limits.MaxAudioBytes == 0 {
		t.Fatalf("localization manifest incomplete: %+v", m.Localization)
	}
	if len(m.MediaFeeds.Concerts) == 0 || len(m.MediaFeeds.Clips) == 0 {
		t.Fatal("media_feeds concerts/clips must be configured")
	}
	if len(m.AdultVaultSources.TubeAdapters) == 0 || m.AdultVaultSources.TubeAdapters[0].Type != "eporner" {
		t.Fatalf("adult tube adapter not configured: %+v", m.AdultVaultSources.TubeAdapters)
	}
	allow := m.KidsAllowlist()
	if len(allow) != 7 {
		t.Fatalf("kids allowlist = %v", allow)
	}
	tmdb, ok := m.MetadataProviderByID("tmdb")
	if !ok || tmdb.BaseURL != "https://api.themoviedb.org/3" {
		t.Fatalf("tmdb provider not found: %+v", tmdb)
	}
	if !IsPlaceholder("REPLACE_WITH_CUSTOM_JSON_FEED") || IsPlaceholder("https://example.org/feed") {
		t.Fatal("IsPlaceholder mismatch")
	}
	balancersByID := map[string]HTTPBalancer{}
	for _, b := range m.HTTPBalancers {
		balancersByID[b.ID] = b
	}
	for id, wantURL := range map[string]string{
		"kodik":            "https://kodik-api.com",
		"rezka_adapter":    "https://rezka.fi",
		"collaps_adapter":  "https://api.bhcesh.me",
		"alloha_adapter":   "https://apbugall.org/v2",
		"okru_adapter":     "https://ok.ru",
		"peertube_adapter": "https://sepiasearch.org",
		"vkvideo_adapter":  "https://web.api.vk.ru",
		"ivi_adapter":      "https://api.ivi.ru",
	} {
		b, ok := balancersByID[id]
		if !ok || b.BaseURL != wantURL || !b.Enabled {
			t.Fatalf("balancer %s not configured: %+v", id, b)
		}
	}
	if b := balancersByID["vkvideo_adapter"]; b.AuthURL != "https://login.vk.ru/?act=get_anonym_token" || b.ClientID != "6287487" || !b.SupportsHLS {
		t.Fatalf("vkvideo_adapter not configured: %+v", b)
	}
	if b := balancersByID["ivi_adapter"]; b.IframeReferer != "http://movie.opera.ivi.ru/" || b.SupportsHLS {
		t.Fatalf("ivi_adapter not configured: %+v", b)
	}
	aggregatorsByID := map[string]Aggregator{}
	for _, agg := range m.TorrentProviders.Aggregators {
		aggregatorsByID[agg.ID] = agg
	}
	if len(m.TorrentProviders.Aggregators) != 16 {
		t.Fatalf("aggregators = %d, want 16", len(m.TorrentProviders.Aggregators))
	}
	for id, want := range map[string]struct {
		typ     string
		baseURL string
	}{
		"knaben_public": {"knaben", "https://api.knaben.org"},
		"apibay_public": {"apibay", "https://apibay.org"},
	} {
		agg, ok := aggregatorsByID[id]
		if !ok || !agg.Enabled || agg.Type != want.typ || agg.BaseURL != want.baseURL {
			t.Fatalf("aggregator %s not configured: %+v", id, agg)
		}
		for _, cat := range agg.Categories {
			if cat == "adult" {
				t.Fatalf("aggregator %s must not cover adult: %v", id, agg.Categories)
			}
		}
	}
	if agg, ok := aggregatorsByID["jacred_local"]; !ok || !agg.Enabled || agg.Type != "jacred" {
		t.Fatalf("jacred_local must stay enabled: %+v", agg)
	}
	if agg, ok := aggregatorsByID["prowlarr_local"]; !ok || !agg.Enabled || agg.Type != "prowlarr" {
		t.Fatalf("prowlarr_local must stay enabled: %+v", agg)
	}
	if len(balancersByID["rezka_adapter"].Mirrors) == 0 || balancersByID["collaps_adapter"].Origin == "" {
		t.Fatal("mirrors/origin must be declarative in manifest")
	}
	rezka := balancersByID["rezka_adapter"]
	if len(rezka.AppHeadersHosts) != 1 || rezka.AppHeadersHosts[0] != "hdrzk.org" ||
		rezka.LoginEnv != "REZKA_LOGIN" || rezka.PasswordEnv != "REZKA_PASSWORD" {
		t.Fatalf("rezka app headers/login env not configured: %+v", rezka)
	}
	if rezka.BaseURL != "https://rezka.fi" {
		t.Fatalf("rezka base_url = %q, want rezka.fi account mirror", rezka.BaseURL)
	}
	if len(rezka.Mirrors) != 3 || rezka.Mirrors[0] != "https://rezka.ag" || rezka.Mirrors[1] != "https://rezka-ua.tv" ||
		rezka.Mirrors[2] != "https://hdrezka.me" {
		t.Fatalf("rezka mirrors = %v", rezka.Mirrors)
	}
	if rezka.WorkerBaseURL != "https://rezka.metrpiva.com" || rezka.WorkerKPBaseURL != "https://kp.metrpiva.com" ||
		rezka.WorkerReferer != "https://metrpiva.com/" {
		t.Fatalf("rezka worker proxy not configured: %+v", rezka)
	}
	collaps := balancersByID["collaps_adapter"]
	if len(collaps.EmbedHosts) != 6 || collaps.EmbedHosts[0] != "https://api.datavex.ws" ||
		len(collaps.Mirrors) != 1 || collaps.Mirrors[0] != "https://apicollaps.cc" ||
		collaps.EmbedHost != "https://api.luxembd.ws" {
		t.Fatalf("collaps embed_hosts/mirrors not configured: %+v", collaps)
	}
	if got := balancersByID["alloha_adapter"].TokenFallbacksEnv; got != "ALLOHA_TOKEN_FALLBACKS" {
		t.Fatalf("alloha token_fallbacks_env = %q", got)
	}
	wiki, ok := m.MetadataProviderByID("wikipedia_wikidata")
	if !ok || !wiki.Enabled || wiki.BaseURL != "https://ru.wikipedia.org" ||
		wiki.WikidataURL != "https://query.wikidata.org/sparql" || wiki.Language != "ru" {
		t.Fatalf("wikipedia_wikidata provider not configured: %+v", wiki)
	}
	iviProvider, ok := m.MetadataProviderByID("ivi")
	if !ok || !iviProvider.Enabled || iviProvider.Type != "ivi" || iviProvider.BaseURL != "https://api.ivi.ru" {
		t.Fatalf("ivi provider not configured: %+v", iviProvider)
	}
	omdbProvider, ok := m.MetadataProviderByID("omdb")
	if !ok || !omdbProvider.Enabled || omdbProvider.Type != "omdb" ||
		omdbProvider.BaseURL != "https://www.omdbapi.com" ||
		omdbProvider.SourceURLTemplate != "https://www.imdb.com/title/{imdb_id}/" {
		t.Fatalf("omdb provider not configured: %+v", omdbProvider)
	}
	poiskKino, ok := m.MetadataProviderByID("poiskkino")
	if !ok || !poiskKino.Enabled || poiskKino.Type != "poiskkino" ||
		poiskKino.BaseURL != "https://api.poiskkino.dev/v1.4" {
		t.Fatalf("poiskkino provider not configured: %+v", poiskKino)
	}
}

func TestManifestPublicAggregatorValidation(t *testing.T) {
	parse := func(raw map[string]any) (*Manifest, []string, error) {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		return Parse(encoded)
	}
	appendAgg := func(raw map[string]any, items ...any) {
		providers := raw["torrent_providers"].(map[string]any)
		providers["aggregators"] = append(providers["aggregators"].([]any), items...)
	}

	// Enabled knaben/apibay require an absolute http(s) base_url.
	raw := syntheticManifest()
	appendAgg(raw, map[string]any{"id": "knaben_public", "type": "knaben", "priority": 3, "enabled": true, "categories": []string{"movies"}})
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("enabled knaben without base_url must fail, got %v", err)
	}
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{"id": "apibay_public", "type": "apibay", "base_url": "apibay.org", "priority": 4, "enabled": true, "categories": []string{"movies"}})
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("enabled apibay with non-http base_url must fail, got %v", err)
	}
	// Disabled public aggregators do not require base_url.
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{"id": "knaben_public", "type": "knaben", "priority": 3, "enabled": false, "categories": []string{"movies"}})
	if _, _, err := parse(raw); err != nil {
		t.Fatalf("disabled knaben without base_url must be valid: %v", err)
	}
	// Valid public aggregators pass validation without aggregator warnings.
	raw = syntheticManifest()
	appendAgg(raw,
		map[string]any{"id": "knaben_public", "type": "knaben", "base_url": "https://api.knaben.org", "priority": 3, "enabled": true, "categories": []string{"movies", "series", "anime"}},
		map[string]any{"id": "apibay_public", "type": "apibay", "base_url": "https://apibay.org", "priority": 4, "enabled": true, "categories": []string{"movies", "series", "kids"}},
	)
	m, warnings, err := parse(raw)
	if err != nil {
		t.Fatalf("valid public aggregators rejected: %v", err)
	}
	if len(m.TorrentProviders.Aggregators) != 4 {
		t.Fatalf("aggregators = %d, want 4", len(m.TorrentProviders.Aggregators))
	}
	for _, warning := range warnings {
		if strings.Contains(warning, "aggregators") || strings.Contains(warning, "knaben") || strings.Contains(warning, "apibay") {
			t.Fatalf("unexpected aggregator warning: %s", warning)
		}
	}
	// Placeholder base_url warns instead of failing (Q4 defensive handling).
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{"id": "knaben_public", "type": "knaben", "base_url": "REPLACE_WITH_KNABEN_URL", "priority": 3, "enabled": true, "categories": []string{"movies"}})
	if _, warnings, err := parse(raw); err != nil {
		t.Fatalf("placeholder knaben must not fail validation: %v", err)
	} else if !strings.Contains(strings.Join(warnings, "\n"), "knaben_public") {
		t.Fatalf("placeholder knaben warning missing: %v", warnings)
	}
	// Unknown aggregator type warns and does not fail.
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{"id": "mystery_index", "type": "mystery", "priority": 9, "enabled": true, "categories": []string{"movies"}})
	if _, warnings, err := parse(raw); err != nil {
		t.Fatalf("unknown aggregator type must warn, not fail: %v", err)
	} else if !strings.Contains(strings.Join(warnings, "\n"), "неизвестный type") {
		t.Fatalf("unknown aggregator warning missing: %v", warnings)
	}
}

func syntheticManifest() map[string]any {
	return map[string]any{
		"manifest_version":           "1.0.0",
		"auto_update_interval_hours": 12,
		"failover_policy": map[string]any{
			"healthcheck_interval_minutes":           15,
			"timeout_ms":                             4500,
			"max_consecutive_failures_before_demote": 3,
			"use_proxy_for_parsers_only":             true,
			"direct_stream_bypass_proxy":             true,
		},
		"metadata_providers": map[string]any{
			"movies_and_series": []any{map[string]any{"id": "tmdb", "priority": 1, "base_url": "https://api.themoviedb.org/3", "enabled": true}},
			"doramas":           []any{map[string]any{"id": "shikimori", "priority": 1, "base_url": "https://shikimori.io/api", "enabled": true}},
			"ai_series":         []any{map[string]any{"id": "curated", "priority": 1, "enabled": true}},
			"kids":              []any{map[string]any{"id": "tmdb_kids", "priority": 1, "enabled": true, "certifications_allowlist": []string{"0+", "G"}}},
		},
		"torrent_providers": map[string]any{
			"aggregators": []any{
				map[string]any{"id": "jacred_local", "type": "jacred", "priority": 1, "enabled": true, "categories": []string{"movies"}},
				map[string]any{"id": "prowlarr_local", "type": "prowlarr", "priority": 2, "enabled": true, "categories": []string{"movies", "adult"}},
			},
			"preconfigured_indexers": []any{
				map[string]any{"id": "rutracker", "categories": []string{"movies"}, "priority": 1, "needs_auth": false},
				map[string]any{"id": "pornolab", "categories": []string{"adult"}, "priority": 1, "needs_auth": true, "isolated_vault": true},
			},
		},
		"http_balancers": []any{map[string]any{"id": "kodik", "priority": 1, "categories": []string{"movies"}, "enabled": true}},
		"ai_series_sources": map[string]any{
			"adapter":                 "native_rss_and_oembed_extractor",
			"ai_subtitle_translation": map[string]any{"enabled": true, "target_language": "ru", "provider_mode": "configurable_llm_or_local_endpoint"},
			"feeds":                   []any{map[string]any{"id": "f1", "name": "Feed", "type": "json_feed", "enabled": true, "url": "REPLACE_WITH_CUSTOM_JSON_FEED"}},
		},
		"iptv_sources": map[string]any{
			"auto_refresh_hours":       6,
			"failover_by_channel_name": true,
			"epg_xmltv_urls":           []string{"https://epg.example/epg.xml.gz"},
			"playlists":                []any{map[string]any{"id": "p1", "name": "P1", "priority": 1, "type": "m3u8", "enabled": true, "url": "https://iptv.example/ru.m3u"}},
			"acestream_engine":         map[string]any{"enabled": false, "endpoint": "http://acestream:6878"},
		},
		"adult_vault_sources": map[string]any{
			"isolated":                     true,
			"require_vault_token":          true,
			"disable_disk_thumbnail_cache": true,
			"disable_global_history":       true,
			"torrent_indexers":             []string{"pornolab"},
			"http_adapters":                []string{"tube_adapter_1"},
			"tube_adapters":                []any{map[string]any{"id": "tube_adapter_1", "type": "eporner", "base_url": "https://tube.example/api", "enabled": true}},
		},
	}
}

func TestValidateRejectsBrokenInvariants(t *testing.T) {
	m := &Manifest{}
	_, err := Validate(m, "{}")
	if err == nil {
		t.Fatal("empty manifest must fail validation")
	}
	for _, want := range []string{"manifest_version", "use_proxy_for_parsers_only", "adult_vault_sources.isolated", "torrent_providers.aggregators"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err.Error(), want)
		}
	}
}

func TestLoaderLocalAndRemoteSwap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	write := func(target string) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		if target != "" {
			raw = []byte(strings.Replace(string(raw), `"timeout_ms": 4500`, `"timeout_ms": `+target, 1))
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("")

	remoteRaw, _ := os.ReadFile(path)
	remoteRaw = []byte(strings.Replace(string(remoteRaw), `"timeout_ms": 4500`, `"timeout_ms": 5000`, 1))
	var failRemote bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failRemote {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(remoteRaw)
	}))
	defer server.Close()

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	loader := NewLoader(path, server.URL, server.Client(), time.Hour).WithClock(func() time.Time { return now })
	snap, err := loader.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if snap.Source != "remote" || snap.Manifest.FailoverPolicy.TimeoutMS != 5000 {
		t.Fatalf("expected remote manifest to win, got source=%s timeout=%d", snap.Source, snap.Manifest.FailoverPolicy.TimeoutMS)
	}
	for _, warning := range snap.Warnings {
		if strings.Contains(warning, "REPLACE_WITH_") {
			t.Fatalf("unexpected placeholder warning after remote load: %v", snap.Warnings)
		}
	}

	// Remote is now failing and not due: MaybeRefresh must not touch it.
	failRemote = true
	if err := loader.MaybeRefresh(context.Background()); err != nil {
		t.Fatalf("MaybeRefresh when not due: %v", err)
	}

	// After the interval the remote refresh fails, but the active snapshot stays.
	now = now.Add(2 * time.Hour)
	if err := loader.MaybeRefresh(context.Background()); err == nil {
		t.Fatal("expected remote error after interval")
	}
	active := loader.Active()
	if active == nil || active.Manifest.FailoverPolicy.TimeoutMS != 5000 {
		t.Fatalf("previous snapshot must stay active after failed refresh: %+v", active)
	}
	if loader.RefreshError() == "" {
		t.Fatal("RefreshError must report the last failure")
	}

	// Explicit refresh falls back to local only when no remote is configured.
	localLoader := NewLoader(path, "", nil, time.Hour).WithClock(func() time.Time { return now })
	write("")
	write("")
	snapLocal, err := localLoader.Load(context.Background())
	if err != nil || snapLocal.Source != "local" || snapLocal.Manifest.FailoverPolicy.TimeoutMS != 4500 {
		t.Fatalf("local load: %+v, %v", snapLocal, err)
	}
}

func TestLoaderSubscribeHotSwap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	remoteRaw := raw
	var fail bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(remoteRaw)
	}))
	defer server.Close()
	now := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	loader := NewLoader(path, server.URL, server.Client(), time.Hour).WithClock(func() time.Time { return now })
	if _, err := loader.Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	var snapshots []*Snapshot
	unsubscribe := loader.Subscribe(func(snap *Snapshot) { snapshots = append(snapshots, snap) })
	// Identical manifest refresh must not notify subscribers.
	now = now.Add(2 * time.Hour)
	if err := loader.MaybeRefresh(context.Background()); err != nil {
		t.Fatalf("MaybeRefresh identical: %v", err)
	}
	if len(snapshots) != 0 {
		t.Fatalf("identical manifest must not notify: %d", len(snapshots))
	}
	// Changed manifest triggers hot swap.
	remoteRaw = []byte(strings.Replace(string(raw), `"timeout_ms": 4500`, `"timeout_ms": 5200`, 1))
	now = now.Add(2 * time.Hour)
	if err := loader.MaybeRefresh(context.Background()); err != nil {
		t.Fatalf("MaybeRefresh: %v", err)
	}
	if len(snapshots) != 1 || snapshots[0].Manifest.FailoverPolicy.TimeoutMS != 5200 || snapshots[0].Source != "remote" {
		t.Fatalf("hot-swap callback mismatch: %+v", snapshots)
	}
	// Failed refresh must not notify subscribers.
	fail = true
	now = now.Add(2 * time.Hour)
	if err := loader.MaybeRefresh(context.Background()); err == nil {
		t.Fatal("expected remote error")
	}
	if len(snapshots) != 1 {
		t.Fatalf("failed refresh must not notify: %d", len(snapshots))
	}
	// Local refresh triggers subscribers too; unsubscribe stops notifications.
	localLoader := NewLoader(path, "", nil, time.Hour).WithClock(func() time.Time { return now })
	if _, err := localLoader.Load(context.Background()); err != nil {
		t.Fatalf("local Load: %v", err)
	}
	var localNotified int
	localUnsubscribe := localLoader.Subscribe(func(*Snapshot) { localNotified++ })
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), `"timeout_ms": 4500`, `"timeout_ms": 4600`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := localLoader.Refresh(context.Background()); err != nil {
		t.Fatalf("local Refresh: %v", err)
	}
	if localNotified != 1 {
		t.Fatalf("local refresh notification = %d, want 1", localNotified)
	}
	localUnsubscribe()
	unsubscribe()
	fail = false
	now = now.Add(2 * time.Hour)
	if err := loader.MaybeRefresh(context.Background()); err != nil {
		t.Fatalf("second successful refresh: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("unsubscribed callback fired: %d", len(snapshots))
	}
}

func TestManifestRejectsInvalidOEmbedURL(t *testing.T) {
	raw := syntheticManifest()
	feeds := raw["ai_series_sources"].(map[string]any)["feeds"].([]any)
	feeds[0].(map[string]any)["url"] = "https://example.org/feed"
	feeds[0].(map[string]any)["oembed_url"] = "ftp://oembed.example/?url={url}"
	encoded, _ := json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "oembed_url") {
		t.Fatalf("invalid oembed_url must be rejected, got %v", err)
	}
	feeds[0].(map[string]any)["oembed_url"] = "https://oembed.example/api?url={url}"
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err != nil {
		t.Fatalf("valid oembed_url rejected: %v", err)
	}
}

func TestManifestMediaFeedsValidation(t *testing.T) {
	base := syntheticManifest()
	base["media_feeds"] = map[string]any{
		"concerts": []any{
			map[string]any{"id": "live", "enabled": true, "url": "https://feeds.example/concerts.xml", "oembed_url": "https://oembed.example/?url={url}"},
			map[string]any{"id": "placeholder", "enabled": true, "url": "REPLACE_WITH_LIVE_FEED"},
		},
	}
	encoded, _ := json.Marshal(base)
	if _, warnings, err := Parse(encoded); err != nil {
		t.Fatalf("valid media feeds rejected: %v", err)
	} else if len(warnings) == 0 {
		t.Fatal("placeholder media feed warning expected")
	}
	base["media_feeds"] = map[string]any{"clips": []any{map[string]any{"id": "bad", "enabled": true, "url": "ftp://bad"}}}
	encoded, _ = json.Marshal(base)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "media_feeds.clips.bad") {
		t.Fatalf("invalid clips feed must fail, got %v", err)
	}
}

func TestManifestUnknownTypeWarnAndKidsAllowlistRequired(t *testing.T) {
	raw := syntheticManifest()
	kids := raw["metadata_providers"].(map[string]any)["kids"].([]any)
	kids = append(kids, map[string]any{"id": "unfiltered_kids", "type": "yts", "enabled": true, "base_url": "https://yts.example/api/v2"})
	raw["metadata_providers"].(map[string]any)["kids"] = kids
	encoded, _ := json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "certifications_allowlist") {
		t.Fatalf("kids provider without allowlist must be rejected, got %v", err)
	}

	raw = syntheticManifest()
	movies := raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	movies = append(movies, map[string]any{"id": "mystery", "type": "unknown_type", "base_url": "https://mystery.example", "enabled": true})
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movies
	encoded, _ = json.Marshal(raw)
	if _, warnings, err := Parse(encoded); err != nil {
		t.Fatalf("unknown provider type must warn, not fail: %v", err)
	} else {
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "неизвестный type") {
				found = true
			}
		}
		if !found {
			t.Fatalf("unknown provider type warning missing: %v", warnings)
		}
	}
}

func TestManifestStrictURLsAndKidsAllowlist(t *testing.T) {
	raw := syntheticManifest()
	movies := raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	movies[0].(map[string]any)["base_url"] = "http://"
	encoded, _ := json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("hostless URL must be rejected, got %v", err)
	}

	raw = syntheticManifest()
	kids := raw["metadata_providers"].(map[string]any)["kids"].([]any)
	kids = append(kids, map[string]any{
		"id": "unsafe_kids", "enabled": true,
		"certifications_allowlist": []any{"0+", "R", "PG-13"},
	})
	raw["metadata_providers"].(map[string]any)["kids"] = kids
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "вне детского white-list") {
		t.Fatalf("kids allowlist outside TZ must be rejected, got %v", err)
	}

	raw = syntheticManifest()
	vault := raw["adult_vault_sources"].(map[string]any)
	vault["http_adapters"] = []any{"tube_adapter_1", "not_defined"}
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "not_defined") {
		t.Fatalf("undefined vault http adapter must be rejected, got %v", err)
	}
}

func TestManifestLocalizationLLMAndPiper19Validation(t *testing.T) {
	base := func() map[string]any {
		raw := syntheticManifest()
		raw["localization"] = map[string]any{
			"enabled":                 true,
			"target_language":         "ru",
			"default_source_language": "en",
			"translation": map[string]any{
				"engine":               "bergamot",
				"fallback_to_bergamot": true,
				"models":               []any{map[string]any{"from": "en", "to": "ru"}},
			},
			"tts": map[string]any{
				"engine":         "piper",
				"default_voice":  "ru-legacy",
				"allow_download": true,
				"voices": []any{
					map[string]any{
						"id": "ru-legacy", "language": "ru",
						"archive_url": "https://example.org/ru-legacy.tar.gz",
						"sha256":      strings.Repeat("a", 64), "binary": "embedded",
					},
				},
			},
			"limits": map[string]any{
				"max_cues": 3000, "max_jobs": 2, "tts_workers": 2, "tts_concurrency": 2,
				"max_clip_seconds": 30, "max_audio_bytes": 268435456,
			},
		}
		return raw
	}
	parse := func(raw map[string]any) (*Manifest, []string, error) {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		return Parse(encoded)
	}

	raw := base()
	if _, _, err := parse(raw); err != nil {
		t.Fatalf("valid bergamot localization rejected: %v", err)
	}

	// External Piper 1.9+ binary + direct model/config voice.
	raw = base()
	tts := raw["localization"].(map[string]any)["tts"].(map[string]any)
	tts["voices"] = append(tts["voices"].([]any), map[string]any{
		"id": "ru-new", "language": "ru", "binary": "external",
		"model_url": "https://example.org/model.onnx", "config_url": "https://example.org/model.onnx.json",
		"model_sha256": strings.Repeat("b", 64), "config_sha256": strings.Repeat("c", 64),
	})
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "binaries") {
		t.Fatalf("external voice without binaries must fail, got %v", err)
	}
	tts["binaries"] = []any{
		map[string]any{
			"os": "windows", "version": "1.9.2", "url": "https://example.org/piper.zip",
			"sha256": strings.Repeat("d", 64), "archive": "zip", "exe": "piper_exe.exe",
			"espeak_data": "espeak-ng-data",
		},
		map[string]any{
			"os": "linux", "version": "1.9.2", "url": "https://example.org/piper.tar.gz",
			"sha256": strings.Repeat("e", 64), "archive": "tar.gz", "exe": "piper_exe",
			"espeak_data": "espeak-ng-data",
		},
	}
	if _, _, err := parse(raw); err != nil {
		t.Fatalf("valid external Piper config rejected: %v", err)
	}
	// Security invariants: https only, mandatory sha256, safe exe path.
	badBin := raw["localization"].(map[string]any)["tts"].(map[string]any)["binaries"].([]any)
	badBin[0].(map[string]any)["url"] = "http://example.org/piper.zip"
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatalf("http binary URL must fail, got %v", err)
	}
	badBin[0].(map[string]any)["url"] = "https://example.org/piper.zip"
	badBin[0].(map[string]any)["exe"] = "../piper.exe"
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "exe") {
		t.Fatalf("traversal exe must fail, got %v", err)
	}
	badBin[0].(map[string]any)["exe"] = "piper_exe.exe"
	badBin[0].(map[string]any)["sha256"] = "short"
	if _, _, err := parse(raw); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("invalid binary sha must fail, got %v", err)
	}

	// LLM config: engine=llm requires enabled=true, model, env-based key.
	llmRaw := base()
	translation := llmRaw["localization"].(map[string]any)["translation"].(map[string]any)
	translation["engine"] = "llm"
	translation["fallback_to_bergamot"] = false
	translation["models"] = []any{}
	translation["llm"] = map[string]any{
		"enabled": true, "base_url": "https://api.example.org/v1",
		"base_url_env": "LLM_TRANSLATION_BASE_URL", "api_key_env": "LLM_TRANSLATION_API_KEY",
		"model": "test-model", "timeout_ms": 45000, "max_batch": 16, "max_batch_chars": 6000,
		"max_retries": 1,
	}
	if _, _, err := parse(llmRaw); err != nil {
		t.Fatalf("valid LLM config rejected: %v", err)
	}
	// Inline secret is forbidden even when hidden in nested object.
	llmRaw["localization"].(map[string]any)["translation"].(map[string]any)["llm"].(map[string]any)["api_key"] = "sk-should-not-be-here"
	if _, _, err := parse(llmRaw); err == nil || !strings.Contains(err.Error(), "api_key_env") {
		t.Fatalf("inline LLM secret must fail, got %v", err)
	}
	llmObj := base()["localization"].(map[string]any)["translation"].(map[string]any)
	llmObj["engine"] = "llm"
	llmObj["llm"] = map[string]any{
		"enabled": false, "base_url": "https://api.example.org/v1",
		"api_key_env": "LLM_TRANSLATION_API_KEY", "model": "test-model",
	}
	if _, _, err := parse(baseWithTranslation(llmObj)); err == nil || !strings.Contains(err.Error(), "enabled=true") {
		t.Fatalf("engine=llm without enabled must fail, got %v", err)
	}
	// llm.enabled=true with engine=bergamot is rejected.
	berg := base()
	berg["localization"].(map[string]any)["translation"].(map[string]any)["llm"] = map[string]any{
		"enabled": true, "base_url": "https://api.example.org/v1",
		"api_key_env": "LLM_TRANSLATION_API_KEY", "model": "test-model",
	}
	if _, _, err := parse(berg); err == nil || !strings.Contains(err.Error(), "engine=llm") {
		t.Fatalf("llm enabled under bergamot must fail, got %v", err)
	}

	// Security: env allowlist and HTTPS/public LLM endpoint; no arbitrary env exfiltration.
	badEnv := base()
	badTrans := badEnv["localization"].(map[string]any)["translation"].(map[string]any)
	badTrans["engine"] = "llm"
	badTrans["fallback_to_bergamot"] = false
	badTrans["models"] = []any{}
	badTrans["llm"] = map[string]any{
		"enabled": true, "base_url": "https://api.example.org/v1",
		"base_url_env": "LLM_TRANSLATION_BASE_URL", "api_key_env": "VAULT_TOKEN",
		"model": "test-model",
	}
	if _, _, err := parse(badEnv); err == nil || !strings.Contains(err.Error(), "api_key_env") {
		t.Fatalf("non-allowlisted api_key_env must fail, got %v", err)
	}
	badURL := base()
	badTrans = badURL["localization"].(map[string]any)["translation"].(map[string]any)
	badTrans["engine"] = "llm"
	badTrans["fallback_to_bergamot"] = false
	badTrans["models"] = []any{}
	badTrans["llm"] = map[string]any{
		"enabled": true, "base_url": "http://127.0.0.1:11434/v1",
		"api_key_env": "LLM_TRANSLATION_API_KEY", "model": "test-model",
	}
	if _, _, err := parse(badURL); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("private HTTP LLM base_url in manifest must fail, got %v", err)
	}
	inlineDisabled := base()
	inlineDisabled["localization"].(map[string]any)["translation"].(map[string]any)["llm"] = map[string]any{
		"enabled": false, "base_url": "https://api.example.org/v1",
		"api_key": strings.Repeat("x", 24),
	}
	if _, _, err := parse(inlineDisabled); err == nil || !strings.Contains(err.Error(), "api_key_env") {
		t.Fatalf("inline secret in disabled LLM block must fail, got %v", err)
	}

	// Voice IDs/paths and download integrity invariants.
	badVoice := base()
	badVoices := badVoice["localization"].(map[string]any)["tts"].(map[string]any)["voices"].([]any)
	badVoices[0].(map[string]any)["id"] = ".."
	if _, _, err := parse(badVoice); err == nil || !strings.Contains(err.Error(), "id") {
		t.Fatalf("voice id traversal must fail, got %v", err)
	}
	badVoice = base()
	badVoices = badVoice["localization"].(map[string]any)["tts"].(map[string]any)["voices"].([]any)
	badVoices[0].(map[string]any)["archive_url"] = "http://example.org/voice.tar.gz"
	if _, _, err := parse(badVoice); err == nil || !strings.Contains(err.Error(), "archive_url") {
		t.Fatalf("HTTP voice URL must fail, got %v", err)
	}
	badVoice = base()
	badVoices = badVoice["localization"].(map[string]any)["tts"].(map[string]any)["voices"].([]any)
	delete(badVoices[0].(map[string]any), "sha256")
	if _, _, err := parse(badVoice); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("voice without sha256 must fail, got %v", err)
	}

	// Limits ranges.
	lim := base()
	lim["localization"].(map[string]any)["limits"].(map[string]any)["tts_workers"] = 9
	if _, _, err := parse(lim); err == nil || !strings.Contains(err.Error(), "tts_workers") {
		t.Fatalf("invalid tts_workers must fail, got %v", err)
	}
}

func baseWithTranslation(translation map[string]any) map[string]any {
	raw := syntheticManifest()
	raw["localization"] = map[string]any{
		"enabled":         true,
		"target_language": "ru",
		"translation":     translation,
		"tts": map[string]any{
			"engine": "piper", "default_voice": "ru-legacy",
			"voices": []any{map[string]any{"id": "ru-legacy", "archive_url": "https://example.org/v.tar.gz", "sha256": strings.Repeat("a", 64)}},
		},
	}
	return raw
}

func TestLoaderMissingFile(t *testing.T) {
	loader := NewLoader(filepath.Join(t.TempDir(), "missing.json"), "", nil, time.Hour)
	if _, err := loader.Load(context.Background()); err == nil {
		t.Fatal("expected error for missing manifest file")
	}
}

func TestManifestNewSourcesValidation(t *testing.T) {
	pending := func(raw map[string]any) (*Manifest, []string, error) {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		return Parse(encoded)
	}

	// Valid vkvideo/ivi balancers with declarative auth_url/client_id/referer.
	raw := syntheticManifest()
	raw["http_balancers"] = []any{
		map[string]any{
			"id": "vkvideo_adapter", "priority": 9, "categories": []string{"movies", "series"},
			"enabled": true, "base_url": "https://web.api.vk.ru",
			"auth_url": "https://login.vk.ru/?act=get_anonym_token", "client_id": "6287487",
		},
		map[string]any{
			"id": "ivi_adapter", "priority": 10, "categories": []string{"movies"},
			"enabled": true, "base_url": "https://api.ivi.ru", "iframe_referer": "http://movie.opera.ivi.ru/",
		},
	}
	if _, _, err := pending(raw); err != nil {
		t.Fatalf("valid new balancers rejected: %v", err)
	}
	// vkvideo requires auth_url.
	raw = syntheticManifest()
	raw["http_balancers"] = []any{map[string]any{
		"id": "vkvideo_adapter", "priority": 9, "categories": []string{"movies"},
		"enabled": true, "base_url": "https://web.api.vk.ru",
	}}
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "auth_url") {
		t.Fatalf("vkvideo without auth_url must fail, got %v", err)
	}
	// client_id must be numeric.
	raw = syntheticManifest()
	raw["http_balancers"] = []any{map[string]any{
		"id": "vkvideo_adapter", "priority": 9, "categories": []string{"movies"},
		"enabled": true, "base_url": "https://web.api.vk.ru",
		"auth_url": "https://login.vk.ru/?act=get_anonym_token", "client_id": "not-a-number",
	}}
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "client_id") {
		t.Fatalf("non-numeric client_id must fail, got %v", err)
	}
	// client_id is mandatory for vkvideo_adapter (no hardcoded fallback).
	raw = syntheticManifest()
	raw["http_balancers"] = []any{map[string]any{
		"id": "vkvideo_adapter", "priority": 9, "categories": []string{"movies"},
		"enabled": true, "base_url": "https://web.api.vk.ru",
		"auth_url": "https://login.vk.ru/?act=get_anonym_token",
	}}
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "client_id") {
		t.Fatalf("missing client_id must fail, got %v", err)
	}
	// ivi_adapter requires base_url.
	raw = syntheticManifest()
	raw["http_balancers"] = []any{map[string]any{
		"id": "ivi_adapter", "priority": 10, "categories": []string{"movies"}, "enabled": true,
	}}
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("ivi_adapter without base_url must fail, got %v", err)
	}

	// Metadata providers: new typed providers require base_url; templates must be http(s).
	newProviders := []map[string]any{
		{"id": "ivi", "type": "ivi", "priority": 9, "enabled": true, "base_url": "https://api.ivi.ru"},
		{"id": "omdb", "type": "omdb", "priority": 10, "enabled": true, "base_url": "https://www.omdbapi.com",
			"source_url_template": "https://www.imdb.com/title/{imdb_id}/"},
		{"id": "poiskkino", "type": "poiskkino", "priority": 11, "enabled": true, "base_url": "https://api.poiskkino.dev/v1.4"},
	}
	raw = syntheticManifest()
	movies := raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	for _, p := range newProviders {
		movies = append(movies, p)
	}
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movies
	if _, warnings, err := pending(raw); err != nil {
		t.Fatalf("valid new metadata providers rejected: %v", err)
	} else {
		for _, warning := range warnings {
			if strings.Contains(warning, "ivi") || strings.Contains(warning, "omdb") ||
				strings.Contains(warning, "poiskkino") || strings.Contains(warning, "неизвестный type") {
				t.Fatalf("unexpected warnings for new providers: %v", warnings)
			}
		}
	}
	// Invalid source_url_template scheme.
	raw = syntheticManifest()
	movies = raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	movies = append(movies, map[string]any{
		"id": "omdb", "type": "omdb", "priority": 10, "enabled": true,
		"base_url": "https://www.omdbapi.com", "source_url_template": "ftp://www.imdb.com/title/{imdb_id}/",
	})
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movies
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "source_url_template") {
		t.Fatalf("invalid source_url_template must fail, got %v", err)
	}
	// Missing base_url for typed provider.
	raw = syntheticManifest()
	movies = raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	movies = append(movies, map[string]any{"id": "ivi", "type": "ivi", "priority": 9, "enabled": true})
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movies
	if _, _, err := pending(raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("typed ivi without base_url must fail, got %v", err)
	}
}

func TestManifestWikipediaAndTokenFallbacksEnvValidation(t *testing.T) {
	raw := syntheticManifest()
	movieSection := raw["metadata_providers"].(map[string]any)["movies_and_series"].([]any)
	wiki := map[string]any{
		"id": "wikipedia_wikidata", "priority": 9, "enabled": true,
		"base_url": "https://ru.wikipedia.org",
	}
	movieSection = append(movieSection, wiki)
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movieSection

	encoded, _ := json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "wikidata_sparql_url") {
		t.Fatalf("wikipedia provider without wikidata_sparql_url must fail, got %v", err)
	}

	wiki["wikidata_sparql_url"] = "https://query.wikidata.org/sparql"
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err != nil {
		t.Fatalf("valid wikipedia provider rejected: %v", err)
	}

	// Restore the baseline metadata section and check token_fallbacks_env.
	raw["metadata_providers"].(map[string]any)["movies_and_series"] = movieSection[:len(movieSection)-1]
	raw["http_balancers"] = []any{map[string]any{
		"id": "alloha_adapter", "priority": 1, "categories": []string{"movies"},
		"enabled": true, "token_fallbacks_env": "not an env",
	}}
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err == nil || !strings.Contains(err.Error(), "token_fallbacks_env") {
		t.Fatalf("invalid token_fallbacks_env must fail, got %v", err)
	}

	raw["http_balancers"] = []any{map[string]any{
		"id": "alloha_adapter", "priority": 1, "categories": []string{"movies"},
		"enabled": true, "token_fallbacks_env": "ALLOHA_TOKEN_FALLBACKS",
	}}
	encoded, _ = json.Marshal(raw)
	if _, _, err := Parse(encoded); err != nil {
		t.Fatalf("valid token_fallbacks_env rejected: %v", err)
	}
}

func TestManifestBalancerEnvAllowlistValidation(t *testing.T) {
	parse := func(raw map[string]any) error {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = Parse(encoded)
		return err
	}
	// Exact allowlisted env names from the manifest pass validation.
	raw := syntheticManifest()
	raw["http_balancers"] = []any{
		map[string]any{"id": "kodik", "priority": 1, "categories": []string{"movies"}, "enabled": true, "token_env": "KODIK_TOKEN"},
		map[string]any{"id": "collaps_adapter", "priority": 2, "categories": []string{"movies"}, "enabled": true, "token_env": "COLLAPS_TOKEN"},
		map[string]any{"id": "alloha_adapter", "priority": 3, "categories": []string{"movies"}, "enabled": true,
			"token_env": "ALLOHA_TOKEN", "token_fallbacks_env": "ALLOHA_TOKEN_FALLBACKS", "secret_token_env": "ALLOHA_SECRET_TOKEN"},
		map[string]any{"id": "hdvb_adapter", "priority": 4, "categories": []string{"movies"}, "enabled": true, "token_env": "HDVB_TOKEN"},
		map[string]any{"id": "rezka_adapter", "priority": 5, "categories": []string{"movies"}, "enabled": true,
			"login_env": "REZKA_LOGIN", "password_env": "REZKA_PASSWORD", "cookie_env": "REZKA_COOKIE"},
	}
	if err := parse(raw); err != nil {
		t.Fatalf("allowlisted balancer env names rejected: %v", err)
	}

	cases := []struct {
		name  string
		field string
		value string
	}{
		{"login_env hub token", "login_env", "HUB_API_TOKEN"},
		{"password_env vault token", "password_env", "VAULT_TOKEN"},
		{"login_env other rezka-like", "login_env", "REZKA_API_KEY"},
		{"token_env vault token", "token_env", "VAULT_TOKEN"},
		{"token_env tmdb reserved", "token_env", "TMDB_API_KEY"},
		{"token_env unlisted", "token_env", "RANDOM_SERVICE_TOKEN"},
		{"token_fallbacks_env wrong name", "token_fallbacks_env", "ALLOHA_TOKEN"},
		{"secret_token_env omni reserved", "secret_token_env", "OMNI_SECRET_TOKEN"},
		{"cookie_env path", "cookie_env", "PATH"},
		{"cookie_env unlisted", "cookie_env", "OTHER_COOKIE"},
		{"token_env path", "token_env", "HTTP_PROXY"},
	}
	for _, tc := range cases {
		raw := syntheticManifest()
		entry := map[string]any{
			"id": "kodik", "priority": 1, "categories": []string{"movies"}, "enabled": true,
		}
		entry[tc.field] = tc.value
		raw["http_balancers"] = []any{entry}
		err := parse(raw)
		if err == nil {
			t.Errorf("%s: expected validation error for %s=%s", tc.name, tc.field, tc.value)
			continue
		}
		if !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: error %q must mention field %s", tc.name, err.Error(), tc.field)
		}
	}
	if IsAllowedManifestEnvName("HUB_API_TOKEN") || IsAllowedManifestEnvName("TMDB_API_KEY") {
		t.Fatal("reserved env names must never be allowed")
	}
	if !IsAllowedManifestEnvName("KODIK_TOKEN") || !IsAllowedManifestEnvName("REZKA_COOKIE") {
		t.Fatal("allowlisted env names must be accepted")
	}
}

func TestManifestCollapsRezkaFieldsValidation(t *testing.T) {
	parse := func(raw map[string]any) error {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = Parse(encoded)
		return err
	}

	raw := syntheticManifest()
	raw["http_balancers"] = []any{
		map[string]any{
			"id": "collaps_adapter", "priority": 3, "categories": []string{"movies", "series"},
			"enabled": true, "base_url": "https://api.bhcesh.me",
			"mirrors":     []string{"https://apicollaps.cc"},
			"embed_host":  "https://api.luxembd.ws",
			"embed_hosts": []string{"https://api.datavex.ws", "https://api.zenithjs.ws"},
			"origin":      "https://kinokrad.my",
			"token_env":   "COLLAPS_TOKEN",
		},
		map[string]any{
			"id": "rezka_adapter", "priority": 2, "categories": []string{"movies", "series"},
			"enabled": true, "base_url": "https://rezka.ag",
			"mirrors":            []string{"https://hdrzk.org", "https://rezka-ua.tv"},
			"app_headers_hosts":  []string{"hdrzk.org"},
			"worker_base_url":    "https://rezka.metrpiva.com",
			"worker_kp_base_url": "https://kp.metrpiva.com",
			"worker_referer":     "https://metrpiva.com/",
			"login_env":          "REZKA_LOGIN",
			"password_env":       "REZKA_PASSWORD",
			"cookie_env":         "REZKA_COOKIE",
		},
	}
	if err := parse(raw); err != nil {
		t.Fatalf("valid collaps/rezka balancers rejected: %v", err)
	}

	cases := []struct {
		name    string
		field   string
		value   any
		wantErr string
	}{
		{"embed_hosts bad URL", "embed_hosts", []string{"ftp://api.datavex.ws"}, "ftp://api.datavex.ws"},
		{"mirrors bad URL", "mirrors", []string{"api.datavex.ws"}, "api.datavex.ws"},
		{"app_headers_hosts with scheme", "app_headers_hosts", []string{"https://hdrzk.org"}, "app_headers_hosts"},
		{"app_headers_hosts empty", "app_headers_hosts", []string{"  "}, "app_headers_hosts"},
		{"login_env invalid", "login_env", "not an env", "login_env"},
		{"password_env invalid", "password_env", "rezka-password", "password_env"},
		{"worker_base_url bad URL", "worker_base_url", "rezka.metrpiva.com", "worker_base_url"},
		{"worker_kp_base_url bad URL", "worker_kp_base_url", "ftp://kp.metrpiva.com", "worker_kp_base_url"},
		{"worker_mirrors bad URL", "worker_mirrors", []string{"rezka.metrpiva.com"}, "rezka.metrpiva.com"},
		{"worker_referer bad URL", "worker_referer", "not-a-url", "worker_referer"},
	}
	for _, tc := range cases {
		raw := syntheticManifest()
		entry := map[string]any{
			"id": "rezka_adapter", "priority": 2, "categories": []string{"movies"},
			"enabled": true, "base_url": "https://rezka.ag",
		}
		entry[tc.field] = tc.value
		raw["http_balancers"] = []any{entry}
		err := parse(raw)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: expected %q error, got %v", tc.name, tc.wantErr, err)
		}
	}

	// worker_referer is required whenever a worker base URL is declared.
	rawNoReferer := syntheticManifest()
	rawNoReferer["http_balancers"] = []any{map[string]any{
		"id": "rezka_adapter", "priority": 2, "categories": []string{"movies"}, "enabled": true,
		"base_url": "https://rezka.fi", "worker_base_url": "https://rezka.metrpiva.com",
	}}
	if err := parse(rawNoReferer); err == nil || !strings.Contains(err.Error(), "worker_referer") {
		t.Fatalf("worker_referer missing error = %v", err)
	}
	// worker_kp_base_url requires worker_base_url.
	rawKPOnly := syntheticManifest()
	rawKPOnly["http_balancers"] = []any{map[string]any{
		"id": "rezka_adapter", "priority": 2, "categories": []string{"movies"}, "enabled": true,
		"base_url": "https://rezka.fi", "worker_kp_base_url": "https://kp.metrpiva.com",
		"worker_referer": "https://metrpiva.com/",
	}}
	if err := parse(rawKPOnly); err == nil || !strings.Contains(err.Error(), "worker_kp_base_url") {
		t.Fatalf("worker_kp_base_url without worker_base_url error = %v", err)
	}
}
