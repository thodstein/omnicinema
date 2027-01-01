package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestTorrentsCSVAggregatorValidation(t *testing.T) {
	appendAgg := func(raw map[string]any, item map[string]any) {
		providers := raw["torrent_providers"].(map[string]any)
		providers["aggregators"] = append(providers["aggregators"].([]any), item)
	}

	// Valid torrents_csv aggregator is accepted without unknown-type warnings.
	raw := syntheticManifest()
	appendAgg(raw, map[string]any{
		"id": "torrents_csv_public", "type": "torrents_csv", "base_url": "https://torrents-csv.com",
		"priority": 5, "enabled": true, "categories": []string{"movies", "series", "anime"},
	})
	m, warnings, err := parseRawManifest(t, raw)
	if err != nil {
		t.Fatalf("valid torrents_csv rejected: %v", err)
	}
	for _, warning := range warnings {
		if strings.Contains(warning, "torrents_csv") || strings.Contains(warning, "неизвестный type") {
			t.Fatalf("unexpected torrents_csv warning: %s", warning)
		}
	}
	found := false
	for _, agg := range m.TorrentProviders.Aggregators {
		if agg.ID == "torrents_csv_public" && agg.Type == "torrents_csv" && agg.Enabled && agg.BaseURL == "https://torrents-csv.com" {
			found = true
		}
	}
	if !found {
		t.Fatalf("torrents_csv aggregator not parsed: %+v", m.TorrentProviders.Aggregators)
	}

	// Enabled aggregator without base_url fails.
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{
		"id": "torrents_csv_public", "type": "torrents_csv", "priority": 5, "enabled": true, "categories": []string{"movies"},
	})
	if _, _, err := parseRawManifest(t, raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("torrents_csv without base_url must fail, got %v", err)
	}

	// Non-http base_url fails.
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{
		"id": "torrents_csv_public", "type": "torrents_csv", "base_url": "torrents-csv.com",
		"priority": 5, "enabled": true, "categories": []string{"movies"},
	})
	if _, _, err := parseRawManifest(t, raw); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("torrents_csv with non-http base_url must fail, got %v", err)
	}

	// Placeholder base_url warns instead of failing (defensive handling).
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{
		"id": "torrents_csv_public", "type": "torrents_csv", "base_url": "REPLACE_WITH_TORRENTS_CSV_URL",
		"priority": 5, "enabled": true, "categories": []string{"movies"},
	})
	if _, warnings, err := parseRawManifest(t, raw); err != nil {
		t.Fatalf("placeholder torrents_csv must not fail validation: %v", err)
	} else if !strings.Contains(strings.Join(warnings, "\n"), "torrents_csv_public") {
		t.Fatalf("placeholder torrents_csv warning missing: %v", warnings)
	}

	// Disabled aggregator without base_url is allowed.
	raw = syntheticManifest()
	appendAgg(raw, map[string]any{
		"id": "torrents_csv_public", "type": "torrents_csv", "priority": 5, "enabled": false, "categories": []string{"movies"},
	})
	if _, _, err := parseRawManifest(t, raw); err != nil {
		t.Fatalf("disabled torrents_csv without base_url must be valid: %v", err)
	}
}

func TestManifestOpenSubtitlesRESTValidation(t *testing.T) {
	withSubtitle := func(source map[string]any) map[string]any {
		raw := syntheticManifest()
		raw["subtitle_sources"] = []any{source}
		return raw
	}

	// Valid opensubtitles_rest source passes.
	m, _, err := parseRawManifest(t, withSubtitle(map[string]any{
		"id": "opensubtitles_rest", "type": "opensubtitles_rest",
		"base_url": "https://rest.opensubtitles.org", "priority": 2, "enabled": true,
	}))
	if err != nil {
		t.Fatalf("valid opensubtitles_rest rejected: %v", err)
	}
	if len(m.SubtitleSources) != 1 || m.SubtitleSources[0].Type != "opensubtitles_rest" ||
		m.SubtitleSources[0].BaseURL != "https://rest.opensubtitles.org" {
		t.Fatalf("opensubtitles_rest not parsed: %+v", m.SubtitleSources)
	}

	// Existing stremio_addons source stays valid.
	if _, _, err := parseRawManifest(t, withSubtitle(map[string]any{
		"id": "opensubtitles_v3", "type": "stremio_addons",
		"base_url": "https://opensubtitles-v3.strem.io", "priority": 1, "enabled": true,
	})); err != nil {
		t.Fatalf("stremio_addons source rejected: %v", err)
	}

	// Non-http base_url fails.
	if _, _, err := parseRawManifest(t, withSubtitle(map[string]any{
		"id": "opensubtitles_rest", "type": "opensubtitles_rest", "base_url": "rest.opensubtitles.org", "enabled": true,
	})); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("opensubtitles_rest with non-http base_url must fail, got %v", err)
	}

	// Placeholder base_url fails for enabled subtitle sources.
	if _, _, err := parseRawManifest(t, withSubtitle(map[string]any{
		"id": "opensubtitles_rest", "type": "opensubtitles_rest", "base_url": "REPLACE_WITH_OS_URL", "enabled": true,
	})); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("opensubtitles_rest with placeholder base_url must fail, got %v", err)
	}

	// Unknown type fails.
	if _, _, err := parseRawManifest(t, withSubtitle(map[string]any{
		"id": "bad_source", "type": "mystery", "base_url": "https://example.org", "enabled": true,
	})); err == nil || !strings.Contains(err.Error(), "неизвестный type") {
		t.Fatalf("unknown subtitle source type must fail, got %v", err)
	}
}

func TestRepositoryManifestWaveSources(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, warnings, err := Parse(raw)
	if err != nil {
		t.Fatalf("repository manifest must be valid: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected manifest warnings: %v", warnings)
	}

	var csvAgg *Aggregator
	for i := range m.TorrentProviders.Aggregators {
		if m.TorrentProviders.Aggregators[i].ID == "torrents_csv_public" {
			csvAgg = &m.TorrentProviders.Aggregators[i]
		}
	}
	if csvAgg == nil || !csvAgg.Enabled || csvAgg.Type != "torrents_csv" ||
		csvAgg.BaseURL != "https://torrents-csv.com" || csvAgg.Priority != 5 {
		t.Fatalf("torrents_csv_public aggregator not configured: %+v", csvAgg)
	}
	for _, want := range []string{"movies", "series", "doramas", "kids", "anime"} {
		found := false
		for _, cat := range csvAgg.Categories {
			if cat == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("torrents_csv_public category %q missing: %v", want, csvAgg.Categories)
		}
	}

	var osRest *SubtitleSource
	for i := range m.SubtitleSources {
		if m.SubtitleSources[i].ID == "opensubtitles_rest" {
			osRest = &m.SubtitleSources[i]
		}
	}
	if osRest == nil || !osRest.Enabled || osRest.Type != "opensubtitles_rest" ||
		osRest.BaseURL != "https://rest.opensubtitles.org" || osRest.Priority != 2 {
		t.Fatalf("opensubtitles_rest subtitle source not configured: %+v", osRest)
	}

	wantPlaylists := map[string]struct {
		name     string
		priority int
		url      string
	}{
		"iptv_series":        {"Сериалы (iptv-org)", 4, "https://iptv-org.github.io/iptv/categories/series.m3u"},
		"iptv_kids":          {"Детские каналы (iptv-org)", 5, "https://iptv-org.github.io/iptv/categories/kids.m3u"},
		"iptv_classic":       {"Классическое кино (iptv-org)", 6, "https://iptv-org.github.io/iptv/categories/classic.m3u"},
		"iptv_documentary":   {"Документальное (iptv-org)", 7, "https://iptv-org.github.io/iptv/categories/documentary.m3u"},
		"iptv_sports":        {"Спорт (iptv-org)", 8, "https://iptv-org.github.io/iptv/categories/sports.m3u"},
		"iptv_news":          {"Новости (iptv-org)", 9, "https://iptv-org.github.io/iptv/categories/news.m3u"},
		"iptv_music":         {"Музыка (iptv-org)", 10, "https://iptv-org.github.io/iptv/categories/music.m3u"},
		"iptv_entertainment": {"Развлекательные (iptv-org)", 11, "https://iptv-org.github.io/iptv/categories/entertainment.m3u"},
		"iptv_animation":     {"Анимация (iptv-org)", 12, "https://iptv-org.github.io/iptv/categories/animation.m3u"},
	}
	byID := map[string]IPTVPlaylist{}
	for _, pl := range m.IPTVSources.Playlists {
		byID[pl.ID] = pl
	}
	for id, want := range wantPlaylists {
		pl, ok := byID[id]
		if !ok || !pl.Enabled || pl.Type != "m3u8" || pl.Name != want.name || pl.Priority != want.priority || pl.URL != want.url {
			t.Fatalf("iptv playlist %s not configured: %+v", id, pl)
		}
	}
	epgFound := false
	for _, url := range m.IPTVSources.EPGXMLTVURLs {
		if url == "https://www.teleguide.info/download/new3/xmltv.xml.gz" {
			epgFound = true
		}
	}
	if !epgFound {
		t.Fatalf("teleguide EPG URL missing: %v", m.IPTVSources.EPGXMLTVURLs)
	}
}
