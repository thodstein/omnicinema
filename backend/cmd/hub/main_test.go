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

func TestBuildLocalizationComponentsLLMSelection(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	baseManifest := func() *manifest.Manifest {
		return &manifest.Manifest{
			Localization: manifest.LocalizationConfig{
				Enabled:        true,
				TargetLanguage: "ru",
				Translation: manifest.LocalizationTranslation{
					Engine: "llm",
					Models: []manifest.LocalizationModel{{From: "en", To: "ru"}},
					LLM: &manifest.LocalizationLLM{
						Enabled:    true,
						BaseURL:    "https://api.example.org/v1",
						APIKeyEnv:  "LLM_TRANSLATION_API_KEY",
						Model:      "test-model",
						TimeoutMS:  5000,
						MaxRetries: intPtr(1),
					},
				},
				TTS: manifest.LocalizationTTS{
					Engine:       "piper",
					DefaultVoice: "ru-test",
					Voices:       []manifest.LocalizationVoice{{ID: "ru-test", ArchiveURL: "https://voices.example/v.tar.gz"}},
				},
			},
		}
	}

	t.Setenv("LLM_TRANSLATION_API_KEY", "test-key-value")
	comp := buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, baseManifest(), split, zap.NewNop())
	if comp.Translator == nil || comp.TranslationEngine != "llm+bergamot" || !comp.TranslationFallback {
		t.Fatalf("LLM + Bergamot fallback not configured: engine=%q fallback=%v translator=%T", comp.TranslationEngine, comp.TranslationFallback, comp.Translator)
	}

	// Missing API key must not create an LLM client or send subtitles anywhere;
	// the embedded Bergamot fallback remains active.
	t.Setenv("LLM_TRANSLATION_API_KEY", "")
	comp = buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, baseManifest(), split, zap.NewNop())
	if comp.Translator == nil || comp.TranslationEngine != "bergamot" || comp.TranslationFallback {
		t.Fatalf("missing key must fall back to Bergamot: engine=%q fallback=%v translator=%T", comp.TranslationEngine, comp.TranslationFallback, comp.Translator)
	}

	// Engine=llm without Bergamot fallback and explicit key uses LLM only.
	t.Setenv("LLM_TRANSLATION_API_KEY", "test-key-value")
	m := baseManifest()
	fallback := false
	m.Localization.Translation.FallbackToBergamot = &fallback
	comp = buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, m, split, zap.NewNop())
	if comp.Translator == nil || comp.TranslationEngine != "llm" || comp.TranslationFallback {
		t.Fatalf("LLM-only not configured: engine=%q fallback=%v translator=%T", comp.TranslationEngine, comp.TranslationFallback, comp.Translator)
	}
}

func intPtr(value int) *int { return &value }

func TestLLMHTTPClientUsesSplitTunnelPolicy(t *testing.T) {
	split, err := transport.New("socks5://127.0.0.1:1", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	for _, local := range []string{
		"http://localhost:11434/v1",
		"http://host.docker.internal:11434/v1",
		"http://prowlarr:9696/v1",
		"http://192.168.1.20:11434/v1",
		"http://127.0.0.1:11434/v1",
	} {
		if got := llmHTTPClient(split, local); got != split.Direct() {
			t.Errorf("llmHTTPClient(%q) must use direct client", local)
		}
	}
	if got := llmHTTPClient(split, "https://api.openai.com/v1"); got != split.Proxied() {
		t.Fatal("public LLM endpoint must use proxied client")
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

func TestBuildProvidersRegistersWikipedia(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{
					ID: "wikipedia_wikidata", Priority: 8, Enabled: true,
					BaseURL:     "https://ru.wikipedia.org",
					WikidataURL: "https://query.wikidata.org/sparql",
					Language:    "ru",
				},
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
	got := ids(buildProviders(config.Config{}, m, split, zap.NewNop()))
	if !got["wikipedia_wikidata"] {
		t.Fatalf("wikipedia_wikidata provider must be registered: %v", got)
	}
	// Missing Wikidata SPARQL endpoint must skip the provider instead of
	// registering a broken client.
	m.MetadataProviders.MoviesAndSeries[0].WikidataURL = ""
	got = ids(buildProviders(config.Config{}, m, split, zap.NewNop()))
	if got["wikipedia_wikidata"] {
		t.Fatalf("wikipedia_wikidata without wikidata_sparql_url must be skipped: %v", got)
	}
}

func TestAllohaTokenEnvHelpers(t *testing.T) {
	t.Setenv("CUSTOM_ALLOHA_FALLBACKS", " fallback-b, fallback-a ,,fallback-b ")
	got := envList("CUSTOM_ALLOHA_FALLBACKS", []string{"ignored"})
	if len(got) != 2 || got[0] != "fallback-b" || got[1] != "fallback-a" {
		t.Fatalf("envList = %v", got)
	}
	if got := envList("UNSET_ALLOHA_FALLBACKS", []string{"x", " y "}); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("envList fallback = %v", got)
	}
	tokens := mergeTokens("primary", []string{"primary", " second ", "", "second"})
	if len(tokens) != 2 || tokens[0] != "primary" || tokens[1] != "second" {
		t.Fatalf("mergeTokens = %v", tokens)
	}
	if tokens := mergeTokens("", nil); len(tokens) != 0 {
		t.Fatalf("mergeTokens empty = %v", tokens)
	}
	cfg := config.FromLookup(func(key string) string {
		if key == "ALLOHA_TOKEN_FALLBACKS" {
			return "one, two"
		}
		return ""
	})
	if len(cfg.AllohaTokenFallbacks) != 2 || cfg.AllohaTokenFallbacks[1] != "two" {
		t.Fatalf("config fallbacks = %v", cfg.AllohaTokenFallbacks)
	}
}
