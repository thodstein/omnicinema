package main

import (
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

func TestBuildSearchersFromManifest(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		TorrentProviders: manifest.TorrentProviders{
			Aggregators: []manifest.Aggregator{
				{ID: "jacred_local", Type: "jacred", Priority: 1, Enabled: true},
				{ID: "prowlarr_local", Type: "prowlarr", Priority: 2, Enabled: true},
				{ID: "knaben_public", Type: "knaben", BaseURL: "https://api.knaben.org", Priority: 3, Enabled: true},
				{ID: "apibay_public", Type: "apibay", BaseURL: "https://apibay.org", Priority: 4, Enabled: true},
				{ID: "disabled_public", Type: "knaben", BaseURL: "https://disabled.example", Priority: 5, Enabled: false},
				{ID: "missing_url", Type: "apibay", Priority: 6, Enabled: true},
				{ID: "unknown_agg", Type: "mystery", Priority: 7, Enabled: true},
			},
		},
	}
	byID := func(searchers []torrents.Searcher) map[string]torrents.Searcher {
		out := map[string]torrents.Searcher{}
		for _, s := range searchers {
			out[s.ID()] = s
		}
		return out
	}

	// Standalone Hub without PROWLARR_API_KEY: local Prowlarr is skipped,
	// JacRed stays (default URL), public key-free aggregators are registered.
	cfg := config.Config{JacRedURL: "http://jacred:9117", ProwlarrURL: "http://prowlarr:9696"}
	got := byID(buildSearchers(cfg, m, split, zap.NewNop()))
	if len(got) != 3 {
		t.Fatalf("searchers = %d, want 3: %v", len(got), got)
	}
	if _, ok := got["jacred_local"].(*torrents.JacRedClient); !ok {
		t.Fatalf("jacred_local missing or wrong type: %T", got["jacred_local"])
	}
	if _, ok := got["knaben_public"].(*torrents.KnabenClient); !ok {
		t.Fatalf("knaben_public missing or wrong type: %T", got["knaben_public"])
	}
	if _, ok := got["apibay_public"].(*torrents.ApibayClient); !ok {
		t.Fatalf("apibay_public missing or wrong type: %T", got["apibay_public"])
	}
	for _, skipped := range []string{"prowlarr_local", "disabled_public", "missing_url", "unknown_agg"} {
		if _, ok := got[skipped]; ok {
			t.Fatalf("searcher %q must not be registered: %v", skipped, got)
		}
	}

	// PROWLARR_API_KEY set: Prowlarr is registered (Docker topology).
	cfg.ProwlarrAPIKey = "test-key"
	got = byID(buildSearchers(cfg, m, split, zap.NewNop()))
	if len(got) != 4 {
		t.Fatalf("searchers with key = %d, want 4: %v", len(got), got)
	}
	if _, ok := got["prowlarr_local"].(*torrents.ProwlarrClient); !ok {
		t.Fatalf("prowlarr_local missing or wrong type: %T", got["prowlarr_local"])
	}

	// Manifest hot reload: disabling public aggregators or clearing base_url
	// removes them on the next build.
	m.TorrentProviders.Aggregators[2].Enabled = false
	m.TorrentProviders.Aggregators[3].BaseURL = ""
	got = byID(buildSearchers(cfg, m, split, zap.NewNop()))
	if _, ok := got["knaben_public"]; ok {
		t.Fatal("disabled knaben_public must be dropped after manifest reload")
	}
	if _, ok := got["apibay_public"]; ok {
		t.Fatal("apibay_public without base_url must be skipped")
	}

	// Fully unconfigured local services are skipped, and nil manifest is safe.
	if searchers := buildSearchers(config.Config{}, m, split, zap.NewNop()); len(searchers) != 0 {
		t.Fatalf("unconfigured local searchers must be skipped: %v", searchers)
	}
	if searchers := buildSearchers(cfg, nil, split, zap.NewNop()); len(searchers) != 0 {
		t.Fatalf("nil manifest must return no searchers: %v", searchers)
	}
}

func TestBuildSearchersRegistersTorrentsCSV(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		TorrentProviders: manifest.TorrentProviders{
			Aggregators: []manifest.Aggregator{
				{ID: "torrents_csv_public", Type: "torrents_csv", BaseURL: "https://torrents-csv.com", Priority: 5, Enabled: true},
				{ID: "csv_no_url", Type: "torrents_csv", Priority: 6, Enabled: true},
				{ID: "csv_placeholder", Type: "torrents_csv", BaseURL: "REPLACE_WITH_TORRENTS_CSV_URL", Priority: 7, Enabled: true},
				{ID: "csv_disabled", Type: "torrents_csv", BaseURL: "https://disabled.example", Priority: 8, Enabled: false},
			},
		},
	}
	searchers := buildSearchers(config.Config{}, m, split, zap.NewNop())
	if len(searchers) != 1 {
		t.Fatalf("searchers = %d, want 1: %v", len(searchers), searchers)
	}
	if searchers[0].ID() != "torrents_csv_public" {
		t.Fatalf("searcher ID = %q, want torrents_csv_public", searchers[0].ID())
	}
	if _, ok := searchers[0].(*torrents.TorrentsCSVClient); !ok {
		t.Fatalf("searcher type = %T, want *torrents.TorrentsCSVClient", searchers[0])
	}
	// Hot reload: clearing base_url removes the searcher on the next build.
	m.TorrentProviders.Aggregators[0].BaseURL = ""
	if searchers := buildSearchers(config.Config{}, m, split, zap.NewNop()); len(searchers) != 0 {
		t.Fatalf("torrents_csv without base_url must be skipped: %v", searchers)
	}
}

func TestBuildLocalizationComponentsRegistersOpenSubtitlesREST(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		SubtitleSources: []manifest.SubtitleSource{
			{ID: "opensubtitles_rest", Type: "opensubtitles_rest", BaseURL: "https://rest.opensubtitles.org", Priority: 2, Enabled: true},
			{ID: "bad_rest_private", Type: "opensubtitles_rest", BaseURL: "http://127.0.0.1:9999", Priority: 3, Enabled: true},
			{ID: "unknown_source", Type: "mystery", BaseURL: "https://example.org", Enabled: true},
			{ID: "disabled_rest", Type: "opensubtitles_rest", BaseURL: "https://rest.opensubtitles.org", Enabled: false},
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
				Voices:       []manifest.LocalizationVoice{{ID: "ru-test", ArchiveURL: "https://voices.example/ru-test.tar.gz"}},
			},
			Limits: manifest.LocalizationLimits{MaxCues: 100, MaxSubtitleBytes: 2048, MaxJobs: 2, JobTTLHours: 3},
		},
	}
	comp := buildLocalizationComponents(config.Config{LocalizationDir: t.TempDir()}, m, split, zap.NewNop())
	if len(comp.Providers) != 1 {
		t.Fatalf("subtitle providers = %d, want 1: %+v", len(comp.Providers), comp.Providers)
	}
	if comp.Providers[0].ID() != "opensubtitles_rest" {
		t.Fatalf("provider ID = %q, want opensubtitles_rest", comp.Providers[0].ID())
	}
	if _, ok := comp.Providers[0].(*subtitles.OpenSubtitlesRESTProvider); !ok {
		t.Fatalf("provider type = %T, want *subtitles.OpenSubtitlesRESTProvider", comp.Providers[0])
	}
}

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

func TestBuildProvidersRegistersIVIAndKeyedProviders(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{ID: "ivi", Type: "ivi", BaseURL: "https://api.ivi.ru", Enabled: true},
				{ID: "omdb", Type: "omdb", BaseURL: "https://www.omdbapi.com",
					SourceURLTemplate: "https://www.imdb.com/title/{imdb_id}/", Enabled: true},
				{ID: "poiskkino", Type: "poiskkino", BaseURL: "https://api.poiskkino.dev/v1.4", Enabled: true},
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
	// Without API keys only the key-free IVI provider is registered.
	got := ids(buildProviders(config.Config{}, m, split, zap.NewNop()))
	if !got["ivi"] || got["omdb"] || got["poiskkino"] {
		t.Fatalf("keyless providers = %v, want only ivi", got)
	}
	cfg := config.Config{
		OMDBAPIKey:               "omdb-1",
		OMDBAPIKeyFallbacks:      []string{"omdb-2"},
		PoiskKinoAPIKey:          "pk-1",
		PoiskKinoAPIKeyFallbacks: []string{"pk-2"},
	}
	got = ids(buildProviders(cfg, m, split, zap.NewNop()))
	for _, want := range []string{"ivi", "omdb", "poiskkino"} {
		if !got[want] {
			t.Fatalf("provider %q missing with keys: %v", want, got)
		}
	}
	// Hot reload disabling a provider removes it from the next build.
	m.MetadataProviders.MoviesAndSeries[0].Enabled = false
	m.MetadataProviders.MoviesAndSeries[1].Enabled = false
	got = ids(buildProviders(cfg, m, split, zap.NewNop()))
	if got["ivi"] || got["omdb"] || !got["poiskkino"] {
		t.Fatalf("hot-reloaded providers = %v", got)
	}
}

func TestAllohaTokenEnvHelpers(t *testing.T) {
	t.Setenv("ALLOHA_TOKEN_FALLBACKS", " fallback-b, fallback-a ,,fallback-b ")
	got := envList(zap.NewNop(), "ALLOHA_TOKEN_FALLBACKS", []string{"ignored"})
	if len(got) != 2 || got[0] != "fallback-b" || got[1] != "fallback-a" {
		t.Fatalf("envList = %v", got)
	}
	t.Setenv("ALLOHA_TOKEN_FALLBACKS", "")
	if got := envList(zap.NewNop(), "ALLOHA_TOKEN_FALLBACKS", []string{"x", " y "}); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("envList fallback = %v", got)
	}
	if got := envList(zap.NewNop(), "HUB_API_TOKEN", []string{"should-not-leak"}); got != nil {
		t.Fatalf("disallowed envList must be rejected: %v", got)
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
