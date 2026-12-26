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
	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/providers/kinopoisk"
	"github.com/thodstein/omnicinema/backend/internal/providers/tmdb"
	"github.com/thodstein/omnicinema/backend/internal/transport"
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

	router := api.NewRouter(api.Deps{
		Token:    cfg.HubAPIToken,
		Manifest: loader,
		Health:   tracker,
		Catalog:  catalogService,
		Logger:   logger,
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

func buildProviders(cfg config.Config, m *manifest.Manifest, split *transport.SplitTunnel, logger *zap.Logger) []catalog.Provider {
	var providers []catalog.Provider

	if cfg.TMDBAPIKey != "" {
		baseURL, language := "", ""
		if p, ok := m.MetadataProviderByID("tmdb"); ok {
			baseURL, language = p.BaseURL, p.Language
		}
		providers = append(providers, tmdb.New(baseURL, cfg.TMDBAPIKey, language, split.Proxied()))
	} else {
		logger.Warn("TMDB_API_KEY не задан — провайдер tmdb отключён")
	}

	if cfg.KPAPIKey != "" {
		baseURL := ""
		if p, ok := m.MetadataProviderByID("kinopoisk_unofficial"); ok {
			baseURL = p.BaseURL
		}
		providers = append(providers, kinopoisk.New(baseURL, cfg.KPAPIKey, split.Proxied()))
	} else {
		logger.Warn("KP_API_KEY не задан — провайдер kinopoisk_unofficial отключён")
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

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
