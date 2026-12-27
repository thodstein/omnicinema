package main

import (
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

func TestBuildProvidersReflectsManifestChanges(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	cfg := config.Config{TMDBAPIKey: "test-key"}
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{ID: "tmdb", BaseURL: "https://api.themoviedb.org/3", Language: "ru-RU", Enabled: true},
			},
			Doramas: []manifest.MetadataProvider{
				{ID: "mydramalist_adapter", BaseURL: "https://mydramalist.com", Enabled: false},
				{ID: "jikan", BaseURL: "https://api.jikan.moe/v4", Enabled: true},
			},
			Kids: []manifest.MetadataProvider{
				{ID: "tmdb_kids", BaseURL: "https://api.themoviedb.org/3", Language: "ru-RU", Enabled: true,
					CertificationsAllow: []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}, GenresInclude: []int{16, 10751}},
			},
		},
	}
	ids := func(providers []catalog.Provider) map[string]bool {
		out := map[string]bool{}
		for _, p := range providers {
			out[p.ID()] = true
		}
		return out
	}
	first := ids(buildProviders(cfg, m, split, zap.NewNop()))
	for _, want := range []string{"tmdb", "tmdb_kids", "jikan"} {
		if !first[want] {
			t.Fatalf("missing provider %q in %v", want, first)
		}
	}
	if first["mydramalist_adapter"] {
		t.Fatal("disabled provider must not be registered")
	}
	// Simulate manifest hot reload enabling MyDramaList.
	m.MetadataProviders.Doramas[0].Enabled = true
	second := ids(buildProviders(cfg, m, split, zap.NewNop()))
	if !second["mydramalist_adapter"] {
		t.Fatalf("hot-reloaded manifest must register mydramalist_adapter: %v", second)
	}
}

func TestBuildProvidersWithoutKeysStillRegistersKeyFreeSources(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{ID: "tmdb", Enabled: true},
				{ID: "tvmaze", BaseURL: "https://api.tvmaze.com", Enabled: true},
				{ID: "yts", Type: "yts", BaseURL: "https://yts.example/api/v2", Enabled: true},
				{ID: "internetarchive", Type: "internetarchive", BaseURL: "https://archive.example", Collections: []string{"feature_films"}, Enabled: true},
			},
			Doramas: []manifest.MetadataProvider{
				{ID: "mydramalist_adapter", Enabled: true},
				{ID: "jikan", Enabled: true},
				{ID: "anilibria", Type: "anilibria", BaseURL: "https://anilibria.example", Enabled: true},
				{ID: "kitsu", Type: "kitsu", BaseURL: "https://kitsu.example/api/edge", Enabled: true},
				{ID: "anilist", Type: "anilist", BaseURL: "https://anilist.example", Enabled: true},
			},
			Kids: []manifest.MetadataProvider{
				{ID: "tmdb_kids", Enabled: true},
				{ID: "yts_kids", Type: "yts", BaseURL: "https://yts.example/api/v2", Genre: "animation", CertificationsAllow: []string{"0+", "PG"}, Enabled: true},
				{ID: "kitsu_kids", Type: "kitsu", BaseURL: "https://kitsu.example/api/edge", CertificationsAllow: []string{"0+", "PG"}, Enabled: true},
			},
		},
		MediaFeeds: manifest.MediaFeeds{
			Concerts: []manifest.AIFeed{{ID: "c1", Enabled: true, URL: "REPLACE_WITH_FEED"}},
			Clips:    []manifest.AIFeed{{ID: "k1", Enabled: true, URL: "https://feeds.example/clips.xml"}},
		},
	}
	got := map[string]bool{}
	for _, p := range buildProviders(config.Config{}, m, split, zap.NewNop()) {
		got[p.ID()] = true
	}
	for _, want := range []string{
		"tvmaze", "mydramalist_adapter", "jikan", "media_clips",
		"yts", "yts_kids", "anilibria", "kitsu", "kitsu_kids", "anilist", "internetarchive",
	} {
		if !got[want] {
			t.Fatalf("key-free provider %q missing: %v", want, got)
		}
	}
	if got["tmdb"] || got["tmdb_kids"] || got["media_concerts"] {
		t.Fatalf("key/feed-gated providers must be skipped: %v", got)
	}
}

func TestBuildLocalizationComponents(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{ID: "yts", Type: "yts", BaseURL: "https://yts.example/api/v2", Enabled: true},
			},
		},
		SubtitleSources: []manifest.SubtitleSource{
			{ID: "opensubtitles_v3", Type: "stremio_addons", BaseURL: "https://subs.example", Enabled: true},
			{ID: "disabled", Type: "stremio_addons", BaseURL: "https://disabled.example", Enabled: false},
		},
		Localization: manifest.LocalizationConfig{
			Enabled:               true,
			TargetLanguage:        "ru",
			DefaultSourceLanguage: "en",
			Translation: manifest.LocalizationTranslation{
				Engine: "bergamot",
				Models: []manifest.LocalizationModel{{From: "en", To: "ru"}},
			},
			TTS: manifest.LocalizationTTS{
				Engine:       "piper",
				DefaultVoice: "ru-test",
				Voices: []manifest.LocalizationVoice{
					{ID: "ru-test", ArchiveURL: "https://voices.example/ru-test.tar.gz"},
				},
			},
			Limits: manifest.LocalizationLimits{MaxCues: 100, MaxSubtitleBytes: 2048, MaxJobs: 2, JobTTLHours: 3},
		},
	}
	comp := buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, m, split, zap.NewNop())
	if !comp.Enabled || comp.TargetLanguage != "ru" || comp.DefaultVoice != "ru-test" {
		t.Fatalf("unexpected components: %+v", comp)
	}
	if len(comp.Providers) != 1 || comp.Providers[0].ID() != "opensubtitles_v3" {
		t.Fatalf("subtitle providers = %+v", comp.Providers)
	}
	if comp.Translator == nil || comp.Synthesizer == nil {
		t.Fatalf("engines not initialized: translator=%v synth=%v", comp.Translator, comp.Synthesizer)
	}
	if len(comp.Voices) != 1 || comp.Voices[0] != "ru-test" || comp.YTSBaseURL != "https://yts.example/api/v2" {
		t.Fatalf("voices/yts not configured: %+v", comp)
	}
	if comp.MaxCues != 100 || comp.MaxSubtitleBytes != 2048 || comp.JobTTL != 3*time.Hour {
		t.Fatalf("limits lost: %+v", comp)
	}
	// Disabled localization returns disabled components without engines/providers.
	m.Localization.Enabled = false
	off := buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, m, split, zap.NewNop())
	if off.Enabled || off.Translator != nil || off.Synthesizer != nil || len(off.Providers) != 0 {
		t.Fatalf("disabled components leaked engines: %+v", off)
	}
}

func TestIsolatedTrackerNamesAndManifestNamespace(t *testing.T) {
	m := &manifest.Manifest{
		ManifestVersion: "1.0.0",
		TorrentProviders: manifest.TorrentProviders{
			PreconfiguredIndexers: []manifest.Indexer{
				{ID: "pornolab", IsolatedVault: true},
				{ID: "sukebei_nyaa", IsolatedVault: true},
				{ID: "rutracker"},
			},
		},
		AdultVaultSources: manifest.AdultVaultSources{TorrentIndexers: []string{"pornolab", "extra_vault"}},
	}
	names := isolatedTrackerNames(m)
	want := map[string]bool{"pornolab": true, "sukebei_nyaa": true, "extra_vault": true}
	if len(names) != len(want) {
		t.Fatalf("isolated names = %v", names)
	}
	for _, name := range names {
		if !want[name] {
			t.Fatalf("unexpected isolated tracker %q", name)
		}
	}
	nsA := manifestNamespace(m, []byte(`{"a":1}`))
	nsB := manifestNamespace(m, []byte(`{"a":2}`))
	if nsA == nsB || nsA[:5] != "1.0.0" {
		t.Fatalf("namespace must change with manifest content: %q vs %q", nsA, nsB)
	}
}
