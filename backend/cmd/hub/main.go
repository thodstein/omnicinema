// Command hub runs the OmniCinema Go Aggregator & API Gateway.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/ai"
	"github.com/thodstein/omnicinema/backend/internal/api"
	"github.com/thodstein/omnicinema/backend/internal/balancers"
	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/iptv"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/providers/itunes"
	"github.com/thodstein/omnicinema/backend/internal/providers/kinopoisk"
	"github.com/thodstein/omnicinema/backend/internal/providers/shikimori"
	"github.com/thodstein/omnicinema/backend/internal/providers/tmdb"
	"github.com/thodstein/omnicinema/backend/internal/providers/trakt"
	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/vault"
)

func main() {
	if err := run(); err != nil {
		println("omnicinema-hub: " + err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	logger, err := zap.NewProduction()
	if err != nil {
		return err
	}
	defer func() { _ = logger.Sync() }()

	gin.SetMode(gin.ReleaseMode)

	split, err := transport.New(cfg.ParserProxyURL, 30*time.Second)
	if err != nil {
		return err
	}
	defer split.CloseIdleConnections()

	// Manifest loader: local file is mandatory, remote URL is an optional hot update source.
	manifestClient, err := split.ClientForURL(defaultString(cfg.ManifestRemoteURL, "https://example.invalid/"))
	if err != nil {
		manifestClient = split.Direct()
	}
	loader := manifest.NewLoader(cfg.ManifestPath, cfg.ManifestRemoteURL, manifestClient, 0)
	loadCtx, cancelLoad := context.WithTimeout(context.Background(), 30*time.Second)
	snap, err := loader.Load(loadCtx)
	cancelLoad()
	if err != nil {
		return err
	}
	policy := snap.Manifest.FailoverPolicy
	logger.Info("manifest loaded",
		zap.String("source", snap.Source),
		zap.String("version", snap.Manifest.ManifestVersion),
		zap.Int("warnings", len(snap.Warnings)),
	)
	for _, warning := range snap.Warnings {
		logger.Warn("manifest warning", zap.String("warning", warning))
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Health tracker + background checker (interval from the manifest, Q1).
	tracker := health.NewTracker(policy.MaxConsecutiveFailuresBeforeDemote, health.DefaultCooldown)
	probeTimeout := time.Duration(policy.TimeoutMS) * time.Millisecond
	if probeTimeout <= 0 {
		probeTimeout = 4500 * time.Millisecond
	}
	targets := []health.Target{
		health.HTTPReachableTarget("torrserver", cfg.TorrServerURL+"/", split.Direct(), nil),
		health.HTTPReachableTarget("prowlarr", cfg.ProwlarrURL+"/ping", split.Direct(), map[string]string{"X-Api-Key": cfg.ProwlarrAPIKey}),
		health.HTTPReachableTarget("jacred", cfg.JacRedURL+"/", split.Direct(), nil),
		health.HTTPReachableTarget("pocketbase", cfg.PocketBaseURL+"/api/health", split.Direct(), nil),
	}
	checkerInterval := time.Duration(policy.HealthcheckIntervalMinutes) * time.Minute
	if checkerInterval <= 0 {
		checkerInterval = 15 * time.Minute
	}
	checker := health.NewChecker(tracker, checkerInterval, probeTimeout, targets)
	go checker.Run(rootCtx)

	// Remote manifest refresh loop (auto_update_interval_hours).
	go func() {
		interval := time.Duration(snap.Manifest.AutoUpdateIntervalHours) * time.Hour
		if interval <= 0 || cfg.ManifestRemoteURL == "" {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-rootCtx.Done():
				return
			case <-ticker.C:
				refreshCtx, cancel := context.WithTimeout(rootCtx, 20*time.Second)
				if err := loader.MaybeRefresh(refreshCtx); err != nil {
					logger.Warn("manifest refresh failed", zap.Error(err))
				}
				cancel()
			}
		}
	}()

	// Metadata providers. External metadata/parser requests go through the
	// parser proxy when PARSER_PROXY_URL is configured (split-tunnel).
	providers := buildProviders(cfg, snap.Manifest, split, logger)
	catalogService := catalog.NewService(catalog.Options{
		Providers: providers,
		Allowlist: snap.Manifest.KidsAllowlist(),
		Timeout:   probeTimeout,
		Tracker:   tracker,
		Logger:    logger,
	})
	logger.Info("catalog providers registered", zap.Int("count", len(providers)))
	go warmShelves(rootCtx, catalogService, logger)

	// Torrent aggregators (local services => direct transport) + stream pipeline.
	searchers := []torrents.Searcher{
		torrents.NewProwlarr(cfg.ProwlarrURL, cfg.ProwlarrAPIKey, split.Direct()),
		torrents.NewJacRed(cfg.JacRedURL, split.Direct()),
	}
	resolver := streams.NewResolver(searchers, tracker, probeTimeout)
	// Persistent SQLite cache (ModernC, no CGO): resolve results survive restarts.
	cacheStore, cacheErr := cache.Open(cfg.CacheDBPath)
	if cacheErr != nil {
		logger.Warn("SQLite-кэш недоступен, используется только in-memory кэш", zap.Error(cacheErr))
	} else {
		resolver.WithCacheStore(cacheStore)
		catalogService.WithCacheStore(cacheStore)
		go func() {
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-rootCtx.Done():
					_ = cacheStore.Close()
					return
				case <-ticker.C:
					_, _ = cacheStore.DeleteExpired(rootCtx)
				}
			}
		}()
	}
	// Key-free HTTP/MP4 fallback balancer: official iTunes preview streams (works without TMDB/KP keys).
	var balancerIDs []string
	if p, ok := snap.Manifest.MetadataProviderByID("itunes_fallback"); ok && p.Enabled {
		resolver.WithBalancers(balancers.NewITunesPreview(p.BaseURL, split.Proxied()))
		balancerIDs = append(balancerIDs, "itunes_preview")
	}
	// Declarative HTTP/HLS balancers (Kodik, Rezka, Collaps, Alloha) from the manifest.
	for _, b := range snap.Manifest.HTTPBalancers {
		if !b.Enabled {
			continue
		}
		var adapter streams.Balancer
		switch b.ID {
		case "kodik":
			token := envValue(b.TokenEnv, cfg.KodikToken)
			if token == "" {
				logger.Warn("балансер kodik не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "KODIK_TOKEN")))
				continue
			}
			adapter = balancers.NewKodik(b.BaseURL, b.PlayerHost, token, b.ID, split.Proxied())
		case "rezka_adapter":
			adapter = balancers.NewRezka(b.BaseURL, b.Mirrors, envValue(b.CookieEnv, cfg.RezkaCookie), b.ID, split.Proxied())
		case "collaps_adapter":
			token := envValue(b.TokenEnv, cfg.CollapsToken)
			if token == "" {
				logger.Warn("балансер collaps_adapter не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "COLLAPS_TOKEN")))
				continue
			}
			adapter = balancers.NewCollaps(b.BaseURL, b.EmbedHost, b.Origin, token, b.ID, split.Proxied())
		case "alloha_adapter":
			token := envValue(b.TokenEnv, cfg.AllohaToken)
			if token == "" {
				logger.Warn("балансер alloha_adapter не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "ALLOHA_TOKEN")))
				continue
			}
			secret := envValue(b.SecretTokenEnv, cfg.AllohaSecretToken)
			adapter = balancers.NewAlloha(b.BaseURL, b.LinkHost, token, secret, cfg.AllohaPublicIP, b.ID, split.Proxied())
		default:
			logger.Warn("неизвестный балансер в манифесте", zap.String("id", b.ID))
		}
		if adapter == nil {
			continue
		}
		resolver.WithBalancers(adapter)
		balancerIDs = append(balancerIDs, adapter.ID())
		logger.Info("балансер зарегистрирован", zap.String("id", adapter.ID()))
	}
	streamer := streams.NewStreamer(streams.NewTorrServer(cfg.TorrServerURL, split.Direct()))
	iptvService := iptv.NewService(
		snap.Manifest.IPTVSources.Playlists,
		func(rawURL string) *http.Client {
			client, err := split.ClientForURL(rawURL)
			if err != nil {
				return split.Direct()
			}
			return client
		},
		time.Duration(snap.Manifest.IPTVSources.AutoRefreshHours)*time.Hour,
	).WithEPGURLs(snap.Manifest.IPTVSources.EPGXMLTVURLs)

	vaultService := vault.NewService(
		torrents.NewProwlarr(cfg.ProwlarrURL, cfg.ProwlarrAPIKey, split.Direct()),
		snap.Manifest.AdultVaultSources.TorrentIndexers,
		probeTimeout,
	)

	router := api.NewRouter(api.Deps{
		Token:      cfg.HubAPIToken,
		Manifest:   loader,
		Health:     tracker,
		Catalog:    catalogService,
		Resolver:   resolver,
		Streamer:   streamer,
		IPTV:       iptvService,
		Vault:      vaultService,
		VaultToken: cfg.VaultToken,
		Logger:     logger,
		HealthProviders: append([]string{
			"torrserver", "prowlarr", "jacred", "pocketbase", "prowlarr_local", "jacred_local",
		}, balancerIDs...),
	})
	if cfg.HubAPIToken == "" {
		logger.Warn("HUB_API_TOKEN не задан — API будет отвечать 503 до настройки токена")
	}

	server := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("omnicinema-hub listening", zap.String("addr", cfg.Addr()))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-rootCtx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			return err
		}
		return nil
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// buildProviders registers metadata providers that are enabled in the manifest
// and have the required credentials. External requests use the proxied client
// (split-tunnel: metadata/parsing goes through PARSER_PROXY_URL when set).
func buildProviders(cfg config.Config, m *manifest.Manifest, split *transport.SplitTunnel, logger *zap.Logger) []catalog.Provider {
	var providers []catalog.Provider
	enabled := func(id string) bool {
		p, ok := m.MetadataProviderByID(id)
		return ok && p.Enabled
	}

	// TMDB (movies & series) and TMDB Asia (doramas share the same base URL/key).
	tmdbBase, tmdbLanguage := "", ""
	if p, ok := m.MetadataProviderByID("tmdb"); ok {
		tmdbBase, tmdbLanguage = p.BaseURL, p.Language
	}
	if cfg.TMDBAPIKey != "" {
		if enabled("tmdb") {
			providers = append(providers, tmdb.New(tmdbBase, cfg.TMDBAPIKey, tmdbLanguage, split.Proxied()))
		}
		if asia, ok := m.MetadataProviderByID("tmdb_asia"); ok && asia.Enabled {
			countries := asia.OriginCountries
			if len(countries) == 0 {
				countries = []string{"KR", "JP", "CN", "TW", "TH"}
			}
			providers = append(providers, tmdb.NewAsia(tmdbBase, cfg.TMDBAPIKey, tmdbLanguage, countries, split.Proxied()))
		}
	} else {
		logger.Warn("TMDB_API_KEY не задан — провайдеры tmdb и tmdb_asia отключены")
	}

	if cfg.KPAPIKey != "" {
		if p, ok := m.MetadataProviderByID("kinopoisk_unofficial"); ok && p.Enabled {
			providers = append(providers, kinopoisk.New(p.BaseURL, cfg.KPAPIKey, split.Proxied()))
		}
	} else {
		logger.Warn("KP_API_KEY не задан — провайдер kinopoisk_unofficial отключён")
	}

	if cfg.TraktClientID != "" {
		if p, ok := m.MetadataProviderByID("trakt"); ok && p.Enabled {
			providers = append(providers, trakt.New(p.BaseURL, cfg.TraktClientID, split.Proxied()))
		}
	} else {
		logger.Warn("TRAKT_CLIENT_ID не задан — провайдер trakt отключён")
	}

	if p, ok := m.MetadataProviderByID("shikimori"); ok && p.Enabled {
		providers = append(providers, shikimori.New(p.BaseURL, "ru-RU", split.Proxied()))
	}

	// Key-free fallback metadata (iTunes Search API): keeps search working without TMDB/KP/Trakt keys.
	if p, ok := m.MetadataProviderByID("itunes_fallback"); ok && p.Enabled {
		providers = append(providers, itunes.New(p.BaseURL, p.Language, p.ID, split.Proxied()))
	}

	aiProvider := ai.NewProvider(m.AISeriesSources.Feeds, func(rawURL string) *http.Client {
		client, err := split.ClientForURL(rawURL)
		if err != nil {
			return split.Direct()
		}
		return client
	}, logger)
	if aiProvider.ActiveFeeds() > 0 {
		providers = append(providers, aiProvider)
	}
	return providers
}

// warmShelves periodically pre-builds home shelves for both profiles so the
// first client request is served from the catalog cache (TZ: shelves by Cron).
func warmShelves(ctx context.Context, service *catalog.Service, logger *zap.Logger) {
	warm := func() {
		for _, profile := range []string{catalog.ProfileStandard, catalog.ProfileKids} {
			warmCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			shelves, err := service.Home(warmCtx, profile, "")
			cancel()
			if err != nil {
				logger.Warn("shelf warm-up failed", zap.String("profile", profile), zap.Error(err))
				continue
			}
			logger.Info("shelf warm-up done", zap.String("profile", profile), zap.Int("shelves", len(shelves)))
		}
	}
	warm()
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			warm()
		}
	}
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func envValue(envName, fallback string) string {
	if name := strings.TrimSpace(envName); name != "" {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return strings.TrimSpace(fallback)
}
