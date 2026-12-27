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
	// Known unresolved entries from Q3/Q4 must be surfaced as warnings.
	var placeholderWarnings, adapterWarnings int
	for _, w := range warnings {
		if strings.Contains(w, "REPLACE_WITH_") {
			placeholderWarnings++
		}
		if strings.Contains(w, "tube_adapter") {
			adapterWarnings++
		}
	}
	if placeholderWarnings != 3 {
		t.Fatalf("placeholder warnings = %d, want 3: %v", placeholderWarnings, warnings)
	}
	if adapterWarnings != 0 {
		t.Fatalf("tube adapter warnings = %d, want 0 (Q3 resolved by tube_adapters): %v", adapterWarnings, warnings)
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
		"kodik":           "https://kodik-api.com",
		"rezka_adapter":   "https://rezka.ag",
		"collaps_adapter": "https://api.bhcesh.me",
		"alloha_adapter":  "https://apbugall.org/v2",
	} {
		b, ok := balancersByID[id]
		if !ok || b.BaseURL != wantURL || !b.Enabled {
			t.Fatalf("balancer %s not configured: %+v", id, b)
		}
	}
	if len(balancersByID["rezka_adapter"].Mirrors) == 0 || balancersByID["collaps_adapter"].Origin == "" {
		t.Fatal("mirrors/origin must be declarative in manifest")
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
			"doramas":           []any{map[string]any{"id": "shikimori", "priority": 1, "base_url": "https://shikimori.one/api", "enabled": true}},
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
	if len(snap.Warnings) == 0 {
		t.Fatal("expected placeholder warnings to survive remote load")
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

func TestLoaderMissingFile(t *testing.T) {
	loader := NewLoader(filepath.Join(t.TempDir(), "missing.json"), "", nil, time.Hour)
	if _, err := loader.Load(context.Background()); err == nil {
		t.Fatal("expected error for missing manifest file")
	}
}
