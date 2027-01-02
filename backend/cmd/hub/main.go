// Command hub runs the OmniCinema Go Aggregator & API Gateway.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	"github.com/thodstein/omnicinema/backend/internal/intro"
	"github.com/thodstein/omnicinema/backend/internal/iptv"
	"github.com/thodstein/omnicinema/backend/internal/localization"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/providers/anilibria"
	"github.com/thodstein/omnicinema/backend/internal/providers/anilist"
	"github.com/thodstein/omnicinema/backend/internal/providers/anime365"
	"github.com/thodstein/omnicinema/backend/internal/providers/animevost"
	"github.com/thodstein/omnicinema/backend/internal/providers/dailymotion"
	"github.com/thodstein/omnicinema/backend/internal/providers/internetarchive"
	"github.com/thodstein/omnicinema/backend/internal/providers/itunes"
	"github.com/thodstein/omnicinema/backend/internal/providers/ivi"
	"github.com/thodstein/omnicinema/backend/internal/providers/jikan"
	"github.com/thodstein/omnicinema/backend/internal/providers/kinopoisk"
	"github.com/thodstein/omnicinema/backend/internal/providers/kitsu"
	"github.com/thodstein/omnicinema/backend/internal/providers/mediafeeds"
	"github.com/thodstein/omnicinema/backend/internal/providers/mydramalist"
	"github.com/thodstein/omnicinema/backend/internal/providers/nasa"
	"github.com/thodstein/omnicinema/backend/internal/providers/okru"
	"github.com/thodstein/omnicinema/backend/internal/providers/omdb"
	"github.com/thodstein/omnicinema/backend/internal/providers/peertube"
	"github.com/thodstein/omnicinema/backend/internal/providers/poiskkino"
	"github.com/thodstein/omnicinema/backend/internal/providers/rutube"
	"github.com/thodstein/omnicinema/backend/internal/providers/shikimori"
	"github.com/thodstein/omnicinema/backend/internal/providers/tmdb"
	"github.com/thodstein/omnicinema/backend/internal/providers/trakt"
	"github.com/thodstein/omnicinema/backend/internal/providers/tvmaze"
	"github.com/thodstein/omnicinema/backend/internal/providers/vimeo"
	"github.com/thodstein/omnicinema/backend/internal/providers/vkvideo"
	"github.com/thodstein/omnicinema/backend/internal/providers/wikimedia"
	"github.com/thodstein/omnicinema/backend/internal/providers/wikipedia"
	"github.com/thodstein/omnicinema/backend/internal/providers/youtube"
	"github.com/thodstein/omnicinema/backend/internal/providers/yts"
	"github.com/thodstein/omnicinema/backend/internal/scrobble"
	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/subtitles/bergamot"
	"github.com/thodstein/omnicinema/backend/internal/subtitles/llm"
	"github.com/thodstein/omnicinema/backend/internal/syncplay"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/tts"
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
	// Embedded sidecar life-cycle: the mobile/desktop client keeps the child's
	// stdin pipe open; EOF means the parent exited (even on a crash), so the
	// local Hub shuts down gracefully and releases its port/SQLite handles.
	if strings.TrimSpace(os.Getenv("OMNICINEMA_EMBEDDED")) == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}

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

	// Torrent aggregators from the manifest: local services (Prowlarr/JacRed)
	// use the direct transport and are skipped when unconfigured (standalone
	// Hub without Docker); public key-free aggregators (Knaben/Apibay) use the
	// proxied parser transport. The list is rebuilt on manifest hot reload.
	searchers := buildSearchers(cfg, snap.Manifest, split, logger)
	healthRegistry := &healthProviderRegistry{}
	healthRegistry.setSearchers(searcherIDsOf(searchers))
	resolver := streams.NewResolver(searchers, tracker, probeTimeout)
	// Persistent SQLite cache (ModernC, no CGO): resolve results survive restarts.
	// Embedded Android disables it explicitly: Android seccomp blocks legacy
	// syscalls used by modernc's musl libc, while all API features keep working
	// with the in-memory TTL caches.
	var cacheStore *cache.Store
	if cfg.DisableSQLiteCache {
		logger.Info("SQLite-кэш отключён (OMNICINEMA_DISABLE_SQLITE=1), используется in-memory кэш")
	} else {
		var cacheErr error
		cacheStore, cacheErr = cache.Open(cfg.CacheDBPath)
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
	}
	// Key-free HTTP/MP4 fallback balancer + declarative HTTP/HLS balancers
	// (Kodik, Rezka, Collaps, Alloha) from the manifest.
	balancerList, balancerIDs := buildBalancers(cfg, snap.Manifest, split, probeTimeout, logger)
	healthRegistry.setBalancers(balancerIDs)
	resolver.WithBalancers(balancerList...)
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
	iptvService.SetAceStream(iptv.AceStreamConfigFromManifest(snap.Manifest.IPTVSources.AceStreamEngine))
	iptvService.SetXtreamSources(snap.Manifest.IPTVSources.XtreamSources, manifestEnvLookup)
	iptvService.SetStalkerSources(snap.Manifest.IPTVSources.StalkerSources, manifestEnvLookup)
	if cacheStore != nil {
		iptvService.WithCacheStore(cacheStore)
	}
	introService := intro.NewService(
		introConfigFromManifest(snap.Manifest.IntroMarkers),
		func(rawURL string) *http.Client {
			client, err := split.ClientForURL(rawURL)
			if err != nil {
				return split.Proxied()
			}
			return client
		},
	)
	if cacheStore != nil {
		introService.WithCacheStore(cacheStore)
	}

	// Isolated adult tube adapters from the manifest (Vault-only). Only ids
	// explicitly listed in adult_vault_sources.http_adapters are registered.
	buildVaultAdapters := func(m *manifest.Manifest) []vault.Adapter {
		allow := map[string]bool{}
		for _, id := range m.AdultVaultSources.HTTPAdapters {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				allow[trimmed] = true
			}
		}
		var adapters []vault.Adapter
		for _, adapterCfg := range m.AdultVaultSources.TubeAdapters {
			if !adapterCfg.Enabled || !allow[strings.TrimSpace(adapterCfg.ID)] {
				continue
			}
			switch adapterCfg.Type {
			case "eporner":
				adapters = append(adapters, vault.NewEporner(adapterCfg.BaseURL, adapterCfg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
				logger.Info("Vault tube-адаптер зарегистрирован", zap.String("id", adapterCfg.ID))
			default:
				logger.Warn("неизвестный Vault tube-адаптер в манифесте", zap.String("id", adapterCfg.ID), zap.String("type", adapterCfg.Type))
			}
		}
		return adapters
	}
	vaultAdapters := buildVaultAdapters(snap.Manifest)
	vaultService := vault.NewService(
		torrents.NewProwlarr(cfg.ProwlarrURL, cfg.ProwlarrAPIKey, split.Direct()),
		snap.Manifest.AdultVaultSources.TorrentIndexers,
		probeTimeout,
	).WithAdapters(vaultAdapters...)

	// RU localization: subtitle search/download, embedded Bergamot translation
	// and Piper voice synthesis (components are applied in applyManifestRuntime).
	localizationService, locErr := localization.NewService(localization.Options{
		Dir: cfg.LocalizationDir,
		ClientFor: func(rawURL string) *http.Client {
			client, err := split.ClientForURL(rawURL)
			if err != nil {
				return transport.NewRedirectGuardedClient(split.Proxied())
			}
			// Every redirect hop of a subtitle download is re-validated so an
			// upstream source cannot funnel the Hub to LAN/loopback services.
			return transport.NewRedirectGuardedClient(client)
		},
		Logger: logger,
	})
	if locErr != nil {
		logger.Warn("сервис RU-локализации недоступен", zap.Error(locErr))
	} else {
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			localizationService.Close(ctx)
		}()
	}

	// Scrobbling providers (Trakt/Shikimori) are built from the manifest
	// endpoints + environment tokens; the holder lets manifest hot reloads
	// swap endpoints without rebuilding the router.
	buildScrobble := func(m *manifest.Manifest) *scrobble.Service {
		sc := m.Scrobbling
		return scrobble.New(scrobble.Options{
			Enabled:               sc.Enabled,
			TraktBaseURL:          sc.TraktBaseURL,
			ShikimoriBaseURL:      sc.ShikimoriBaseURL,
			TraktClientID:         cfg.TraktClientID,
			TraktAccessToken:      cfg.TraktAccessToken,
			ShikimoriToken:        cfg.ShikimoriToken,
			ShikimoriRefreshToken: cfg.ShikimoriRefreshToken,
			ShikimoriClientID:     cfg.ShikimoriClientID,
			ShikimoriClientSecret: cfg.ShikimoriClientSecret,
			ShikimoriTokenFile:    cfg.ShikimoriTokenPath(),
			Timeout:               time.Duration(sc.TimeoutMS) * time.Millisecond,
			HTTPClient:            transport.NewRedirectGuardedClient(split.Proxied()),
			Logger:                logger,
		})
	}
	scrobbleHolder := api.NewScrobbleHolder(buildScrobble(snap.Manifest))
	syncplayService := syncplay.New(syncplay.Options{})

	// Cache generation + strict tracker isolation are derived from the active
	// manifest so hot reloads never serve stale cached responses or leak
	// isolated Vault trackers into the general resolve pipeline.
	applyManifestRuntime := func(m *manifest.Manifest, raw []byte) string {
		namespace := manifestNamespace(m, raw)
		excluded := isolatedTrackerNames(m)
		catalogService.SetKidsAllowlist(m.KidsAllowlist())
		catalogService.SetCacheNamespace(namespace)
		resolver.SetExcludedTrackers(excluded...)
		resolver.SetCacheNamespace(namespace)
		newSearchers := buildSearchers(cfg, m, split, logger)
		resolver.SetSearchers(newSearchers...)
		healthRegistry.setSearchers(searcherIDsOf(newSearchers))
		vaultService.SetIsolatedIndexers(m.AdultVaultSources.TorrentIndexers)
		vaultService.SetAdapters(buildVaultAdapters(m)...)
		iptvService.SetSources(
			m.IPTVSources.Playlists,
			m.IPTVSources.EPGXMLTVURLs,
			time.Duration(m.IPTVSources.AutoRefreshHours)*time.Hour,
		)
		iptvService.SetAceStream(iptv.AceStreamConfigFromManifest(m.IPTVSources.AceStreamEngine))
		iptvService.SetXtreamSources(m.IPTVSources.XtreamSources, manifestEnvLookup)
		iptvService.SetStalkerSources(m.IPTVSources.StalkerSources, manifestEnvLookup)
		introService.SetConfig(introConfigFromManifest(m.IntroMarkers))
		if localizationService != nil {
			localizationService.SetComponents(buildLocalizationComponents(cfg, m, split, logger))
		}
		scrobbleHolder.Set(buildScrobble(m))
		return namespace
	}
	applyManifestRuntime(snap.Manifest, snap.Raw)
	// Warm shelves only after cache store and manifest runtime settings are in
	// place (no startup race on Service.persistent/allowlist/namespace).
	go warmShelves(rootCtx, catalogService, logger)

	// Hot reload: rebuild metadata providers, balancers, Vault adapters and
	// isolation/allowlist settings after a successful manifest refresh without
	// restarting Hub. Runtime settings are applied first, then new providers
	// and balancers are published atomically.
	unsubscribe := loader.Subscribe(func(newSnap *manifest.Snapshot) {
		if newSnap == nil || newSnap.Manifest == nil {
			return
		}
		namespace := applyManifestRuntime(newSnap.Manifest, newSnap.Raw)
		newProviders := buildProviders(cfg, newSnap.Manifest, split, logger)
		catalogService.SetProviders(newProviders)
		newBalancers, newBalancerIDs := buildBalancers(cfg, newSnap.Manifest, split, probeTimeout, logger)
		healthRegistry.setBalancers(newBalancerIDs)
		resolver.SetBalancers(newBalancers...)
		logger.Info("манифест перечитан: провайдеры и балансеры обновлены",
			zap.String("version", newSnap.Manifest.ManifestVersion),
			zap.String("cache_namespace", namespace),
			zap.Int("providers", len(newProviders)),
			zap.Int("balancers", len(newBalancers)),
		)
	})
	defer unsubscribe()

	router := api.NewRouter(api.Deps{
		Token:               cfg.HubAPIToken,
		Manifest:            loader,
		Health:              tracker,
		Catalog:             catalogService,
		Resolver:            resolver,
		Streamer:            streamer,
		IPTV:                iptvService,
		Vault:               vaultService,
		VaultToken:          cfg.VaultToken,
		Localization:        localizationService,
		Intro:               introService,
		Scrobble:            scrobbleHolder,
		SyncPlay:            syncplayService,
		Logger:              logger,
		HealthProvidersFunc: healthRegistry.names,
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

// healthProviderRegistry keeps the dynamic provider name list served by
// /health and /sources/manifest in sync with manifest hot reload.
type healthProviderRegistry struct {
	mu        sync.RWMutex
	searchers []string
	balancers []string
}

func (r *healthProviderRegistry) setSearchers(ids []string) {
	r.mu.Lock()
	r.searchers = append([]string(nil), ids...)
	r.mu.Unlock()
}

func (r *healthProviderRegistry) setBalancers(ids []string) {
	r.mu.Lock()
	r.balancers = append([]string(nil), ids...)
	r.mu.Unlock()
}

func (r *healthProviderRegistry) names() []string {
	r.mu.RLock()
	searchers := append([]string(nil), r.searchers...)
	balancers := append([]string(nil), r.balancers...)
	r.mu.RUnlock()
	out := make([]string, 0, 4+len(searchers)+len(balancers))
	out = append(out, "torrserver", "prowlarr", "jacred", "pocketbase")
	out = append(out, searchers...)
	for _, id := range balancers {
		out = append(out, streams.BalancerHealthID(id))
	}
	return out
}

func searcherIDsOf(searchers []torrents.Searcher) []string {
	out := make([]string, 0, len(searchers))
	for _, searcher := range searchers {
		if searcher == nil {
			continue
		}
		out = append(out, searcher.ID())
	}
	return out
}

// buildBalancers registers the declarative HTTP/HLS fallback balancers from
// the manifest. External clients (including SNI-fronted ones) are wrapped with
// the redirect guard so upstream redirects can never reach local/private
// targets.
func buildBalancers(cfg config.Config, m *manifest.Manifest, split *transport.SplitTunnel, probeTimeout time.Duration, logger *zap.Logger) ([]streams.Balancer, []string) {
	var list []streams.Balancer
	var ids []string
	guardedProxied := func() *http.Client {
		return transport.NewRedirectGuardedClient(split.Proxied())
	}
	if p, ok := m.MetadataProviderByID("itunes_fallback"); ok && p.Enabled {
		list = append(list, balancers.NewITunesPreview(p.BaseURL, guardedProxied()))
		ids = append(ids, "itunes_preview")
	}
	for _, b := range m.HTTPBalancers {
		if !b.Enabled {
			continue
		}
		var adapter streams.Balancer
		switch b.ID {
		case "kodik":
			token := envValue(logger, b.TokenEnv, cfg.KodikToken)
			if token == "" {
				logger.Warn("балансер kodik не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "KODIK_TOKEN")))
				continue
			}
			adapter = balancers.NewKodik(b.BaseURL, b.PlayerHost, token, b.ID, guardedProxied())
		case "rezka_adapter":
			rezkaClient := guardedProxied()
			if cfg.RezkaSNIFronting != "" {
				fronted, frontErr := transport.NewSNIFrontedClient(cfg.RezkaSNIFronting, 30*time.Second)
				if frontErr != nil {
					logger.Warn("Rezka: SNI-фронтинг недоступен", zap.Error(frontErr))
				} else {
					rezkaClient = transport.NewRedirectGuardedClient(fronted)
					logger.Info("Rezka: включён SNI-фронтинг", zap.String("sni", cfg.RezkaSNIFronting))
				}
			}
			adapter = balancers.NewRezkaWithOptions(balancers.RezkaOptions{
				BaseURL:         b.BaseURL,
				Mirrors:         b.Mirrors,
				WorkerBaseURL:   b.WorkerBaseURL,
				WorkerMirrors:   b.WorkerMirrors,
				WorkerKPBaseURL: b.WorkerKPBaseURL,
				WorkerKPMirrors: b.WorkerKPMirrors,
				WorkerReferer:   b.WorkerReferer,
				Cookie:          envValue(logger, b.CookieEnv, cfg.RezkaCookie),
				Login:           envValue(logger, b.LoginEnv, cfg.RezkaLogin),
				Password:        envValue(logger, b.PasswordEnv, cfg.RezkaPassword),
				AppHeadersHosts: b.AppHeadersHosts,
				ID:              b.ID,
				HTTP:            rezkaClient,
			})
		case "collaps_adapter":
			token := envValue(logger, b.TokenEnv, cfg.CollapsToken)
			if token == "" {
				logger.Warn("балансер collaps_adapter не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "COLLAPS_TOKEN")))
				continue
			}
			adapter = balancers.NewCollapsWithOptions(balancers.CollapsOptions{
				BaseURL:    b.BaseURL,
				Mirrors:    b.Mirrors,
				EmbedHost:  b.EmbedHost,
				EmbedHosts: b.EmbedHosts,
				Origin:     b.Origin,
				Token:      token,
				ID:         b.ID,
				HTTP:       guardedProxied(),
			})
		case "alloha_adapter":
			token := envValue(logger, b.TokenEnv, cfg.AllohaToken)
			tokens := mergeTokens(token, envList(logger, b.TokenFallbacksEnv, cfg.AllohaTokenFallbacks))
			if len(tokens) == 0 {
				logger.Warn("балансер alloha_adapter не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "ALLOHA_TOKEN")))
				continue
			}
			secret := envValue(logger, b.SecretTokenEnv, cfg.AllohaSecretToken)
			adapter = balancers.NewAllohaWithTokens(b.BaseURL, b.LinkHost, tokens, secret, cfg.AllohaPublicIP, b.ID, guardedProxied())
		case "hdvb_adapter":
			token := envValue(logger, b.TokenEnv, cfg.HDVBToken)
			if token == "" {
				logger.Warn("балансер hdvb_adapter не зарегистрирован: не задан токен", zap.String("env", defaultString(b.TokenEnv, "HDVB_TOKEN")))
				continue
			}
			adapter = balancers.NewHDVB(b.BaseURL, b.IframeReferer, b.PlaylistHostPrefix, token, b.ID, guardedProxied())
		case "rutube_adapter":
			adapter = balancers.NewRutube(b.BaseURL, b.ID, guardedProxied())
		case "okru_adapter":
			adapter = balancers.NewOKRu(b.BaseURL, b.ID, guardedProxied())
		case "peertube_adapter":
			adapter = balancers.NewPeerTube(b.BaseURL, b.ID, guardedProxied())
		case "vkvideo_adapter":
			if strings.TrimSpace(b.AuthURL) == "" || strings.TrimSpace(b.ClientID) == "" {
				logger.Warn("балансер vkvideo_adapter не зарегистрирован: не заданы auth_url/client_id в манифесте", zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewVKVideo(b.BaseURL, b.AuthURL, b.ClientID, b.ID, guardedProxied())
		case "ivi_adapter":
			adapter = balancers.NewIVI(b.BaseURL, b.IframeReferer, b.ID, guardedProxied())
		case "youtube_adapter":
			adapter = buildYouTubeBalancer(b, split, probeTimeout, logger)
			if adapter == nil {
				continue
			}
		case "animevost_adapter":
			if strings.TrimSpace(b.BaseURL) == "" {
				logger.Warn("балансер animevost_adapter не зарегистрирован: не задан base_url", zap.String("id", b.ID))
				continue
			}
			av := balancers.NewAnimeVost(b.BaseURL, b.ID, guardedProxied())
			if host := strings.TrimSpace(b.PlayerHost); host != "" {
				av.SetPlayerHost(host)
			}
			adapter = av
		case "wikimedia_adapter":
			if strings.TrimSpace(b.BaseURL) == "" {
				logger.Warn("балансер wikimedia_adapter не зарегистрирован: не задан base_url", zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewWikimedia(b.BaseURL, b.ID, guardedProxied())
		case "nasa_adapter":
			if strings.TrimSpace(b.BaseURL) == "" {
				logger.Warn("балансер nasa_adapter не зарегистрирован: не задан base_url", zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewNASA(b.BaseURL, b.ID, guardedProxied())
		case "vimeo_adapter":
			if strings.TrimSpace(b.BaseURL) == "" {
				logger.Warn("балансер vimeo_adapter не зарегистрирован: не задан base_url", zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewVimeo(b.BaseURL, b.ID, guardedProxied())
		case "filmix_adapter":
			login := envValue(logger, b.LoginEnv, "")
			password := envValue(logger, b.PasswordEnv, "")
			if login == "" || password == "" {
				logger.Info("балансер filmix_adapter не зарегистрирован: не заданы FILMIX_USER/FILMIX_PASS",
					zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewFilmix(balancers.FilmixOptions{
				BaseURL:  b.BaseURL,
				Mirrors:  b.Mirrors,
				Login:    login,
				Password: password,
				ID:       b.ID,
				HTTP:     guardedProxied(),
			})
		case "rhs_adapter":
			if strings.TrimSpace(b.BaseURL) == "" {
				logger.Warn("балансер rhs_adapter не зарегистрирован: не задан base_url", zap.String("id", b.ID))
				continue
			}
			adapter = balancers.NewRHS(balancers.RHSOptions{
				BaseURL: b.BaseURL,
				Mirrors: b.Mirrors,
				ID:      b.ID,
				HTTP:    guardedProxied(),
			})
		default:
			logger.Warn("неизвестный балансер в манифесте", zap.String("id", b.ID))
		}
		if adapter == nil {
			continue
		}
		if setter, ok := adapter.(interface{ SetCategories([]string) }); ok && len(b.Categories) > 0 {
			setter.SetCategories(b.Categories)
		}
		list = append(list, adapter)
		ids = append(ids, adapter.ID())
		logger.Info("балансер зарегистрирован", zap.String("id", adapter.ID()))
	}
	dailymotionPlayerBase := ""
	for _, provider := range append(append([]manifest.MetadataProvider{}, m.MetadataProviders.Concerts...), m.MetadataProviders.Clips...) {
		if provider.Enabled && provider.Type == "dailymotion" && strings.TrimSpace(provider.PlayerBaseURL) != "" {
			dailymotionPlayerBase = strings.TrimRight(strings.TrimSpace(provider.PlayerBaseURL), "/")
			break
		}
	}
	addedBalancers := map[string]bool{}
	for _, entry := range m.MetadataProviders.All() {
		p := entry.Provider
		if !p.Enabled || strings.TrimSpace(p.BaseURL) == "" || addedBalancers[p.Type] {
			continue
		}
		switch p.Type {
		case "yts":
			list = append(list, balancers.NewYTS(p.BaseURL, p.ID, guardedProxied()))
			ids = append(ids, p.ID)
			addedBalancers[p.Type] = true
			logger.Info("торрент-балансер зарегистрирован", zap.String("id", p.ID))
		case "anilibria":
			list = append(list, balancers.NewAnilibria(p.BaseURL, p.ID, guardedProxied()))
			ids = append(ids, p.ID)
			addedBalancers[p.Type] = true
			logger.Info("HLS-балансер зарегистрирован", zap.String("id", p.ID))
		case "internetarchive":
			list = append(list, balancers.NewInternetArchive(p.BaseURL, p.ID, p.Collections, guardedProxied()))
			ids = append(ids, p.ID)
			addedBalancers[p.Type] = true
			logger.Info("балансер прямых MP4 зарегистрирован", zap.String("id", p.ID))
		}
	}
	if dailymotionPlayerBase != "" {
		list = append(list, balancers.NewDailymotion(dailymotionPlayerBase, "dailymotion", guardedProxied()))
		ids = append(ids, "dailymotion")
		logger.Info("балансер зарегистрирован", zap.String("id", "dailymotion"))
	}
	return list, ids
}

// buildSearchers registers torrent aggregators enabled in the manifest.
// Prowlarr and JacRed are local services: they use the direct transport and are
// skipped unless configured, so standalone/embedded Hub builds (no Docker) keep
// resolving through the public key-free aggregators (Knaben, Apibay). Public
// aggregators go through the proxied parser transport (split-tunnel).
func buildSearchers(cfg config.Config, m *manifest.Manifest, split *transport.SplitTunnel, logger *zap.Logger) []torrents.Searcher {
	if m == nil {
		return nil
	}
	var searchers []torrents.Searcher
	for _, agg := range m.TorrentProviders.Aggregators {
		if !agg.Enabled {
			continue
		}
		switch agg.Type {
		case "prowlarr":
			if strings.TrimSpace(cfg.ProwlarrAPIKey) == "" {
				logger.Info("агрегатор prowlarr_local не зарегистрирован: не задан PROWLARR_API_KEY")
				continue
			}
			if strings.TrimSpace(cfg.ProwlarrURL) == "" {
				logger.Warn("агрегатор prowlarr_local не зарегистрирован: не задан PROWLARR_URL")
				continue
			}
			searchers = append(searchers, torrents.NewProwlarr(cfg.ProwlarrURL, cfg.ProwlarrAPIKey, split.Direct()))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", "prowlarr_local"))
		case "jacred":
			if strings.TrimSpace(cfg.JacRedURL) == "" {
				logger.Warn("агрегатор jacred_local не зарегистрирован: не задан JACRED_URL")
				continue
			}
			searchers = append(searchers, torrents.NewJacRed(cfg.JacRedURL, split.Direct()))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", "jacred_local"))
		case "knaben":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор knaben не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewKnaben(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "apibay":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор apibay не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewApibay(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "torrents_csv":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор torrents_csv не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewTorrentsCSV(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "bt4g":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор bt4g не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewBT4G(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "eztv":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор eztv не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewEZTV(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "animegarden":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Warn("агрегатор animegarden не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			searchers = append(searchers, torrents.NewAnimeGarden(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied())))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		case "bitmagnet":
			if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
				logger.Info("агрегатор bitmagnet не зарегистрирован: не задан base_url", zap.String("id", agg.ID))
				continue
			}
			bitmagnetClient, clientErr := split.ClientForURL(agg.BaseURL)
			if clientErr != nil {
				bitmagnetClient = split.Direct()
			}
			searchers = append(searchers, torrents.NewBitmagnet(agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(bitmagnetClient)))
			logger.Info("торрент-агрегатор зарегистрирован", zap.String("id", agg.ID))
		default:
			if strings.HasPrefix(agg.Type, "direct_") {
				if strings.TrimSpace(agg.BaseURL) == "" || manifest.IsPlaceholder(agg.BaseURL) {
					logger.Warn("прямой трекер не зарегистрирован: не задан base_url", zap.String("id", agg.ID), zap.String("type", agg.Type))
					continue
				}
				name := strings.TrimPrefix(agg.Type, "direct_")
				searcher, ok := torrents.NewDirectTracker(name, agg.BaseURL, agg.ID, transport.NewRedirectGuardedClient(split.Proxied()))
				if !ok {
					logger.Warn("неизвестный прямой трекер в манифесте", zap.String("id", agg.ID), zap.String("type", agg.Type))
					continue
				}
				searchers = append(searchers, searcher)
				logger.Info("прямой трекер зарегистрирован", zap.String("id", agg.ID), zap.String("type", agg.Type))
				continue
			}
			logger.Warn("неизвестный торрент-агрегатор в манифесте",
				zap.String("id", agg.ID), zap.String("type", agg.Type))
		}
	}
	return searchers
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
			providers = append(providers, tmdb.New(tmdbBase, cfg.TMDBAPIKey, tmdbLanguage, transport.NewRedirectGuardedClient(split.Proxied())))
		}
		if asia, ok := m.MetadataProviderByID("tmdb_asia"); ok && asia.Enabled {
			countries := asia.OriginCountries
			if len(countries) == 0 {
				countries = []string{"KR", "JP", "CN", "TW", "TH"}
			}
			providers = append(providers, tmdb.NewAsia(tmdbBase, cfg.TMDBAPIKey, tmdbLanguage, countries, transport.NewRedirectGuardedClient(split.Proxied())))
		}
		if kids, ok := m.MetadataProviderByID("tmdb_kids"); ok && kids.Enabled {
			kidsBase := kids.BaseURL
			if kidsBase == "" {
				kidsBase = tmdbBase
			}
			kidsLanguage := kids.Language
			if kidsLanguage == "" {
				kidsLanguage = tmdbLanguage
			}
			providers = append(providers, tmdb.NewKids(kidsBase, cfg.TMDBAPIKey, kidsLanguage, kids.CertificationsAllow, kids.GenresInclude, transport.NewRedirectGuardedClient(split.Proxied())))
		}
	} else {
		logger.Warn("TMDB_API_KEY не задан — провайдеры tmdb, tmdb_asia и tmdb_kids отключены")
	}

	if cfg.KPAPIKey != "" {
		if p, ok := m.MetadataProviderByID("kinopoisk_unofficial"); ok && p.Enabled {
			providers = append(providers, kinopoisk.New(p.BaseURL, cfg.KPAPIKey, transport.NewRedirectGuardedClient(split.Proxied())))
		}
	} else {
		logger.Warn("KP_API_KEY не задан — провайдер kinopoisk_unofficial отключён")
	}

	if cfg.TraktClientID != "" {
		if p, ok := m.MetadataProviderByID("trakt"); ok && p.Enabled {
			providers = append(providers, trakt.New(p.BaseURL, cfg.TraktClientID, transport.NewRedirectGuardedClient(split.Proxied())))
		}
	} else {
		logger.Warn("TRAKT_CLIENT_ID не задан — провайдер trakt отключён")
	}

	if p, ok := m.MetadataProviderByID("shikimori"); ok && p.Enabled {
		providers = append(providers, shikimori.New(p.BaseURL, "ru-RU", transport.NewRedirectGuardedClient(split.Proxied())))
	}
	if p, ok := m.MetadataProviderByID("mydramalist_adapter"); ok && p.Enabled {
		providers = append(providers, mydramalist.New(p.BaseURL, transport.NewRedirectGuardedClient(split.Proxied())))
	}

	// Key-free fallback metadata (iTunes Search API): keeps search working without TMDB/KP/Trakt keys.
	if p, ok := m.MetadataProviderByID("itunes_fallback"); ok && p.Enabled {
		providers = append(providers, itunes.New(p.BaseURL, p.Language, p.ID, transport.NewRedirectGuardedClient(split.Proxied())))
	}
	// Key-free TV series metadata (TVMaze) and anime/dorama metadata (Jikan).
	if p, ok := m.MetadataProviderByID("tvmaze"); ok && p.Enabled {
		providers = append(providers, tvmaze.New(p.BaseURL, transport.NewRedirectGuardedClient(split.Proxied())))
	}
	if p, ok := m.MetadataProviderByID("jikan"); ok && p.Enabled {
		providers = append(providers, jikan.New(p.BaseURL, transport.NewRedirectGuardedClient(split.Proxied())))
	}
	// Key-free Wikipedia/Wikidata metadata (overview, genres, year, cross IDs).
	if p, ok := m.MetadataProviderByID("wikipedia_wikidata"); ok && p.Enabled {
		if strings.TrimSpace(p.BaseURL) != "" && strings.TrimSpace(p.WikidataURL) != "" {
			providers = append(providers, wikipedia.New(wikipedia.Options{
				ID:               p.ID,
				WikipediaBaseURL: p.BaseURL,
				WikidataURL:      p.WikidataURL,
				Language:         p.Language,
				HTTPClient:       transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		} else {
			logger.Warn("провайдер wikipedia_wikidata не зарегистрирован: не заданы base_url/wikidata_sparql_url")
		}
	}
	// Key-free IVI metadata (RU catalog: films/series, ratings, age restrict).
	if p, ok := m.MetadataProviderByID("ivi"); ok && p.Enabled {
		if strings.TrimSpace(p.BaseURL) != "" {
			providers = append(providers, ivi.New(ivi.Options{
				ID:         p.ID,
				BaseURL:    p.BaseURL,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		} else {
			logger.Warn("провайдер ivi не зарегистрирован: не задан base_url")
		}
	}
	// Keyed OMDb metadata (OMDB_API_KEY / OMDB_API_KEY_FALLBACKS).
	if p, ok := m.MetadataProviderByID("omdb"); ok && p.Enabled {
		keys := mergeTokens(cfg.OMDBAPIKey, cfg.OMDBAPIKeyFallbacks)
		switch {
		case len(keys) == 0:
			logger.Warn("OMDB_API_KEY не задан — провайдер omdb отключён")
		case strings.TrimSpace(p.BaseURL) == "":
			logger.Warn("провайдер omdb не зарегистрирован: не задан base_url")
		default:
			providers = append(providers, omdb.New(omdb.Options{
				ID:                p.ID,
				BaseURL:           p.BaseURL,
				Keys:              keys,
				SourceURLTemplate: p.SourceURLTemplate,
				HTTPClient:        transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		}
	}
	// Keyed PoiskKino metadata (POISKKINO_API_KEY / POISKKINO_API_KEY_FALLBACKS).
	if p, ok := m.MetadataProviderByID("poiskkino"); ok && p.Enabled {
		keys := mergeTokens(cfg.PoiskKinoAPIKey, cfg.PoiskKinoAPIKeyFallbacks)
		switch {
		case len(keys) == 0:
			logger.Warn("POISKKINO_API_KEY не задан — провайдер poiskkino отключён")
		case strings.TrimSpace(p.BaseURL) == "":
			logger.Warn("провайдер poiskkino не зарегистрирован: не задан base_url")
		default:
			providers = append(providers, poiskkino.New(poiskkino.Options{
				ID:         p.ID,
				BaseURL:    p.BaseURL,
				Keys:       keys,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		}
	}

	clientFor := func(rawURL string) *http.Client {
		client, err := split.ClientForURL(rawURL)
		if err != nil {
			return transport.NewRedirectGuardedClient(split.Direct())
		}
		return transport.NewRedirectGuardedClient(client)
	}
	aiProvider := ai.NewProvider(m.AISeriesSources.Feeds, clientFor, logger)
	templates := make(map[string]string)
	for _, feed := range m.AISeriesSources.Feeds {
		if feed.Enabled && !manifest.IsPlaceholder(feed.OEmbedURL) && strings.Contains(feed.OEmbedURL, "{url}") {
			templates[feed.ID] = feed.OEmbedURL
		}
	}
	if len(templates) > 0 {
		aiProvider.WithOEmbed(templates)
	}
	if aiProvider.ActiveFeeds() > 0 {
		providers = append(providers, aiProvider)
	}
	// Concerts and clips: declarative RSS/JSON feeds + oEmbed enrichment.
	if len(m.MediaFeeds.Concerts) > 0 {
		concerts := mediafeeds.NewProvider(mediafeeds.Options{
			ID: "media_concerts", Category: "concerts", MediaType: "concert",
			ShelfID: "concerts", ShelfTitle: "Концерты",
			Feeds: m.MediaFeeds.Concerts, ClientFor: clientFor, Logger: logger, OEmbed: false,
		})
		if concerts.ActiveFeeds() > 0 {
			providers = append(providers, concerts)
		}
	}
	if len(m.MediaFeeds.Clips) > 0 {
		clips := mediafeeds.NewProvider(mediafeeds.Options{
			ID: "media_clips", Category: "clips", MediaType: "clip",
			ShelfID: "clips", ShelfTitle: "Клипы",
			Feeds: m.MediaFeeds.Clips, ClientFor: clientFor, Logger: logger, OEmbed: false,
		})
		if clips.ActiveFeeds() > 0 {
			providers = append(providers, clips)
		}
	}
	// Concerts/clips metadata providers (Dailymotion Data API, key-free).
	for _, section := range []struct {
		items     []manifest.MetadataProvider
		category  string
		mediaType string
		shelf     string
	}{
		{m.MetadataProviders.Concerts, "concerts", "concert", "Концерты"},
		{m.MetadataProviders.Clips, "clips", "clip", "Клипы"},
	} {
		for _, p := range section.items {
			if !p.Enabled || p.Type != "dailymotion" {
				continue
			}
			if d := dailymotion.New(p.ID, p.BaseURL, p.PlayerBaseURL, section.category, section.mediaType, section.shelf, p.Query, transport.NewRedirectGuardedClient(split.Proxied())); d != nil {
				providers = append(providers, d)
			}
		}
	}
	// Typed metadata providers: YTS movies/kids and AniLibria anime + HLS.
	for _, entry := range m.MetadataProviders.All() {
		p := entry.Provider
		if !p.Enabled {
			continue
		}
		allowed := p.CertificationsAllow
		if entry.Section == "kids" && len(allowed) == 0 {
			// Defense in depth: manifest validation already rejects this, but a
			// constructed manifest must never expose unfiltered kids content.
			allowed = m.KidsAllowlist()
		}
		switch p.Type {
		case "yts":
			opts := yts.Options{
				ID: p.ID, AllowedRatings: allowed,
				Genre: p.Genre, ShelfTitle: p.ShelfTitle,
			}
			if entry.Section == "kids" {
				opts.Category = "kids"
				opts.MediaType = "movie"
			} else {
				opts.Category = "movies"
				opts.MediaType = "movie"
			}
			providers = append(providers, yts.New(p.BaseURL, opts, transport.NewRedirectGuardedClient(split.Proxied())))
		case "anilibria":
			genre := strings.TrimSpace(p.Genre)
			if genre == "" && len(p.GenresInclude) > 0 {
				genre = strconv.Itoa(p.GenresInclude[0])
			}
			opts := anilibria.Options{
				Category: "doramas", MediaType: "dorama",
				ShelfTitle: p.ShelfTitle, AllowedRatings: allowed, Genre: genre,
			}
			if entry.Section == "kids" {
				opts.Category = "kids"
			}
			providers = append(providers, anilibria.New(p.BaseURL, p.ID, opts, transport.NewRedirectGuardedClient(split.Proxied())))
		case "kitsu":
			opts := kitsu.Options{
				ID: p.ID, Category: "doramas", MediaType: "dorama",
				ShelfTitle: p.ShelfTitle, AllowedRatings: allowed,
			}
			if entry.Section == "kids" {
				opts.Category = "kids"
			}
			providers = append(providers, kitsu.New(p.BaseURL, opts, transport.NewRedirectGuardedClient(split.Proxied())))
		case "anilist":
			opts := anilist.Options{
				ID: p.ID, Category: "doramas", MediaType: "dorama",
				ShelfTitle: p.ShelfTitle,
			}
			if entry.Section == "kids" {
				opts.Category = "kids"
			}
			providers = append(providers, anilist.New(p.BaseURL, opts, transport.NewRedirectGuardedClient(split.Proxied())))
		case "internetarchive":
			providers = append(providers, internetarchive.New(p.BaseURL, internetarchive.Options{
				ID: p.ID, Category: "movies", MediaType: "movie",
				ShelfTitle: p.ShelfTitle, Collections: p.Collections,
			}, transport.NewRedirectGuardedClient(split.Proxied())))
		case "animevost":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер animevost не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, animevost.New(animevost.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate,
				HTTPClient:        transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "wikimedia":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер wikimedia не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, wikimedia.New(wikimedia.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate, Collections: p.Collections,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "nasa":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер nasa не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, nasa.New(nasa.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate,
				HTTPClient:        transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "vimeo":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер vimeo не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, vimeo.New(vimeo.Options{
				ID: p.ID, BaseURL: p.BaseURL, PlayerBaseURL: p.PlayerBaseURL,
				Query: p.Query, ShelfTitle: p.ShelfTitle, SourceURLTemplate: p.SourceURLTemplate,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "anime365":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер anime365 не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, anime365.New(anime365.Options{
				ID: p.ID, BaseURL: p.BaseURL, ShelfTitle: p.ShelfTitle,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "vkvideo":
			if strings.TrimSpace(p.BaseURL) == "" || strings.TrimSpace(p.AuthURL) == "" {
				logger.Warn("провайдер vkvideo не зарегистрирован: не заданы base_url/auth_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, vkvideo.New(vkvideo.Options{
				ID: p.ID, BaseURL: p.BaseURL, AuthURL: p.AuthURL, ClientID: p.ClientID,
				Query: p.Query, ShelfTitle: p.ShelfTitle, SourceURLTemplate: p.SourceURLTemplate,
				HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "okru":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер okru не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, okru.New(okru.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate, HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "peertube":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер peertube не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, peertube.New(peertube.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate, HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "rutube":
			if strings.TrimSpace(p.BaseURL) == "" {
				logger.Warn("провайдер rutube не зарегистрирован: не задан base_url", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, rutube.New(rutube.Options{
				ID: p.ID, BaseURL: p.BaseURL, Query: p.Query, ShelfTitle: p.ShelfTitle,
				SourceURLTemplate: p.SourceURLTemplate, HTTPClient: transport.NewRedirectGuardedClient(split.Proxied()),
			}))
		case "youtube":
			if strings.TrimSpace(p.BaseURL) == "" || len(p.Instances) == 0 {
				logger.Warn("провайдер youtube не зарегистрирован: не заданы base_url/instances", zap.String("id", p.ID))
				continue
			}
			providers = append(providers, youtube.New(youtube.Options{
				ID: p.ID, BaseURL: p.BaseURL, Instances: p.Instances, Query: p.Query,
				ShelfTitle: p.ShelfTitle, SourceURLTemplate: p.SourceURLTemplate,
				ThumbnailURLTemplate: p.ThumbnailURLTemplate,
				HTTPClient:           transport.NewRedirectGuardedClient(split.Proxied()),
				InnerTubeClient:      youtubeProviderInnerTubeClient(m, split, logger),
			}))
		}
	}
	return providers
}

// youtubeProviderInnerTubeClient returns the client for the YouTube metadata
// provider's InnerTube search fallback (www.youtube.com/youtubei): when the
// manifest declares front_sni (youtube_adapter) the provider uses the same
// SNI-fronted chain-verified client as the balancer; otherwise the guarded
// split-tunnel client. The Piped instance requests keep the split-tunnel
// HTTPClient and never go through SNI fronting.
func youtubeProviderInnerTubeClient(m *manifest.Manifest, split *transport.SplitTunnel, logger *zap.Logger) *http.Client {
	client := transport.NewRedirectGuardedClient(split.Proxied())
	if m == nil {
		return client
	}
	for _, b := range m.HTTPBalancers {
		if !strings.EqualFold(strings.TrimSpace(b.ID), "youtube_adapter") {
			continue
		}
		sni := strings.TrimSpace(b.FrontSNI)
		if sni == "" {
			break
		}
		fronted, frontErr := transport.NewSNIFrontedChainClient(sni, 30*time.Second)
		if frontErr != nil {
			logger.Warn("YouTube: SNI-фронтинг провайдера недоступен", zap.Error(frontErr))
			break
		}
		logger.Info("YouTube: SNI-фронтинг провайдера включён", zap.String("sni", sni))
		return transport.NewRedirectGuardedClient(fronted)
	}
	return client
}

// buildYouTubeBalancer registers the YouTube InnerTube/Piped balancer adapter.
// The player endpoint is called through the SNI-fronted chain-verified client
// when the manifest declares front_sni; otherwise the split-tunnel client is
// used. Piped search always goes through the parser proxy client.
func buildYouTubeBalancer(b manifest.HTTPBalancer, split *transport.SplitTunnel, timeout time.Duration, logger *zap.Logger) streams.Balancer {
	if strings.TrimSpace(b.BaseURL) == "" || len(b.Instances) == 0 {
		logger.Warn("балансер youtube_adapter не зарегистрирован: не заданы base_url/instances", zap.String("id", b.ID))
		return nil
	}
	playerClient := transport.NewRedirectGuardedClient(split.Proxied())
	if sni := strings.TrimSpace(b.FrontSNI); sni != "" {
		fronted, frontErr := transport.NewSNIFrontedChainClient(sni, timeout)
		if frontErr != nil {
			logger.Warn("YouTube: SNI-фронтинг недоступен", zap.Error(frontErr))
		} else {
			playerClient = transport.NewRedirectGuardedClient(fronted)
			logger.Info("YouTube: включён SNI-фронтинг", zap.String("sni", sni))
		}
	}
	return balancers.NewYouTube(b.BaseURL, b.Instances, b.ID, transport.NewRedirectGuardedClient(split.Proxied()), playerClient)
}

// buildLocalizationComponents derives subtitle providers, the embedded
// Bergamot translation engine and Piper TTS configuration from the manifest.
func buildLocalizationComponents(cfg config.Config, m *manifest.Manifest, split *transport.SplitTunnel, logger *zap.Logger) localization.Components {
	loc := m.Localization
	cfgDir := strings.TrimSpace(cfg.LocalizationDir)
	if cfgDir == "" {
		cfgDir = "data/localization"
	}
	comp := localization.Components{
		Enabled:          loc.Enabled,
		TargetLanguage:   loc.TargetLanguage,
		SourceLanguage:   loc.DefaultSourceLanguage,
		MaxCues:          loc.Limits.MaxCues,
		MaxSubtitleBytes: loc.Limits.MaxSubtitleBytes,
		MaxJobs:          loc.Limits.MaxJobs,
		JobTTL:           time.Duration(loc.Limits.JobTTLHours) * time.Hour,
		TTSWorkers:       loc.Limits.TTSWorkers,
		TTSConcurrency:   loc.Limits.TTSConcurrency,
		MaxClipSeconds:   loc.Limits.MaxClipSeconds,
		MaxAudioBytes:    loc.Limits.MaxAudioBytes,
	}
	if !loc.Enabled {
		return comp
	}
	for _, entry := range m.MetadataProviders.All() {
		p := entry.Provider
		if p.Enabled && p.Type == "yts" && comp.YTSBaseURL == "" {
			comp.YTSBaseURL = p.BaseURL
		}
	}
	for _, src := range m.SubtitleSources {
		if !src.Enabled {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(src.Type))
		var provider subtitles.Provider
		var err error
		switch kind {
		case "stremio_addons", "opensubtitles_v3":
			provider, err = subtitles.NewStremioProvider(subtitles.StremioOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		case "opensubtitles_rest":
			provider, err = subtitles.NewOpenSubtitlesREST(subtitles.OpenSubtitlesRestOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		case "subf2m":
			provider, err = subtitles.NewSubf2mProvider(subtitles.Subf2mOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		case "fansubs":
			provider, err = subtitles.NewFansubsProvider(subtitles.FansubsOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		case "subvault":
			provider, err = subtitles.NewSubvaultProvider(subtitles.SubvaultOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		case "bsplayer":
			provider, err = subtitles.NewBSPlayerProvider(subtitles.BSPlayerOptions{
				ID:           src.ID,
				BaseURL:      src.BaseURL,
				HTTPClient:   transport.NewRedirectGuardedClient(split.Proxied()),
				AllowPrivate: false,
			})
		default:
			logger.Warn("неизвестный источник субтитров пропущен", zap.String("id", src.ID), zap.String("type", src.Type))
			continue
		}
		if err != nil {
			logger.Warn("источник субтитров не зарегистрирован", zap.String("id", src.ID), zap.Error(err))
			continue
		}
		comp.Providers = append(comp.Providers, provider)
	}
	models := make([]bergamot.ModelSpec, 0, len(loc.Translation.Models))
	for _, lm := range loc.Translation.Models {
		from := subtitles.NormalizeLanguage(lm.From)
		to := subtitles.NormalizeLanguage(lm.To)
		if from == "" || to == "" {
			continue
		}
		models = append(models, bergamot.ModelSpec{
			From: lm.From, To: lm.To,
			ModelURL: lm.ModelURL, LexURL: lm.LexURL, VocabURL: lm.VocabURL,
			ModelSHA256: lm.ModelSHA256, LexSHA256: lm.LexSHA256, VocabSHA256: lm.VocabSHA256,
		})
	}
	translationEngine := strings.ToLower(strings.TrimSpace(loc.Translation.Engine))
	if translationEngine == "" {
		translationEngine = "bergamot"
	}
	if translationEngine == "openai_compatible" {
		translationEngine = "llm"
	}
	fallback := loc.Translation.FallbackToBergamot == nil || *loc.Translation.FallbackToBergamot
	var bergamotTranslator subtitles.Translator
	if translationEngine == "bergamot" || (translationEngine == "llm" && fallback) {
		bergamotTranslator = bergamot.New(bergamot.Options{
			Models:        models,
			ModelDir:      filepath.Join(cfgDir, "models"),
			HTTPClient:    split.Proxied(),
			AllowDownload: loc.Translation.AllowDownload,
			PoolSize:      2,
		})
	}
	switch translationEngine {
	case "llm":
		var llmTranslator subtitles.Translator
		llmCfg := loc.Translation.LLM
		if llmCfg != nil && llmCfg.Enabled {
			baseURL := strings.TrimSpace(llmCfg.BaseURL)
			if envName := strings.TrimSpace(llmCfg.BaseURLEnv); envName != "" {
				if envName != "LLM_TRANSLATION_BASE_URL" {
					logger.Warn("LLM-перевод: base_url_env вне разрешённого списка проигнорирован", zap.String("base_url_env", envName))
				} else if value := strings.TrimSpace(os.Getenv(envName)); value != "" {
					baseURL = value
				}
			}
			apiKey := ""
			if envName := strings.TrimSpace(llmCfg.APIKeyEnv); envName != "" {
				if envName != "LLM_TRANSLATION_API_KEY" {
					logger.Warn("LLM-перевод: api_key_env вне разрешённого списка проигнорирован", zap.String("api_key_env", envName))
				} else {
					apiKey = strings.TrimSpace(os.Getenv(envName))
				}
			}
			model := strings.TrimSpace(llmCfg.Model)
			if baseURL == "" || apiKey == "" || model == "" {
				missing := make([]string, 0, 3)
				if baseURL == "" {
					missing = append(missing, "base_url")
				}
				if apiKey == "" {
					missing = append(missing, "api_key")
				}
				if model == "" {
					missing = append(missing, "model")
				}
				logger.Warn("LLM-перевод не настроен: не заданы обязательные параметры, используется резервный переводчик",
					zap.String("missing", strings.Join(missing, ",")),
					zap.String("api_key_env", strings.TrimSpace(llmCfg.APIKeyEnv)),
				)
			} else {
				retries := 0 // default 1 attempt retry
				if llmCfg.MaxRetries != nil {
					if *llmCfg.MaxRetries == 0 {
						retries = -1 // explicit 0 disables retries
					} else {
						retries = *llmCfg.MaxRetries
					}
				}
				llmEngine, err := llm.New(llm.Options{
					BaseURL:       baseURL,
					APIKey:        apiKey,
					Model:         model,
					HTTPClient:    llmHTTPClient(split, baseURL),
					Timeout:       time.Duration(llmCfg.TimeoutMS) * time.Millisecond,
					MaxBatchItems: llmCfg.MaxBatch,
					MaxBatchRunes: llmCfg.MaxBatchChars,
					MaxRetries:    retries,
				})
				if err != nil {
					logger.Warn("LLM-перевод недоступен: ошибка конфигурации", zap.Error(err))
				} else {
					llmTranslator = llmEngine
				}
			}
		} else {
			logger.Warn("LLM-перевод не настроен: для engine=llm нужна включённая конфигурация llm")
		}
		switch {
		case llmTranslator != nil && fallback && bergamotTranslator != nil:
			comp.Translator = subtitles.NewFallbackTranslator(llmTranslator, bergamotTranslator, func(err error) {
				logger.Warn("LLM-перевод недоступен, использован Bergamot", zap.Error(err))
			})
			comp.TranslationEngine = "llm+bergamot"
			comp.TranslationFallback = true
		case llmTranslator != nil:
			comp.Translator = llmTranslator
			comp.TranslationEngine = "llm"
		case fallback && bergamotTranslator != nil:
			comp.Translator = bergamotTranslator
			comp.TranslationEngine = "bergamot"
		default:
			comp.Translator = nil
			comp.TranslationEngine = "unavailable"
		}
	default:
		if bergamotTranslator != nil {
			comp.Translator = bergamotTranslator
			comp.TranslationEngine = "bergamot"
		} else {
			comp.Translator = nil
			comp.TranslationEngine = "unavailable"
		}
	}
	voices := make([]tts.VoiceSpec, 0, len(loc.TTS.Voices))
	for _, v := range loc.TTS.Voices {
		voices = append(voices, tts.VoiceSpec{
			ID:           v.ID,
			Language:     v.Language,
			ArchiveURL:   v.ArchiveURL,
			SHA256:       v.SHA256,
			ModelURL:     v.ModelURL,
			ConfigURL:    v.ConfigURL,
			ModelSHA256:  v.ModelSHA256,
			ConfigSHA256: v.ConfigSHA256,
			Binary:       v.Binary,
		})
		comp.Voices = append(comp.Voices, v.ID)
	}
	binaries := make([]tts.BinarySpec, 0, len(loc.TTS.Binaries))
	for _, b := range loc.TTS.Binaries {
		binaries = append(binaries, tts.BinarySpec{
			OS:                b.OS,
			Version:           b.Version,
			URL:               b.URL,
			SHA256:            b.SHA256,
			Archive:           b.Archive,
			Exe:               b.Exe,
			EspeakData:        b.EspeakData,
			MaxArchiveBytes:   b.MaxArchiveBytes,
			MaxExtractedBytes: b.MaxExtractedBytes,
		})
	}
	comp.DefaultVoice = loc.TTS.DefaultVoice
	if engine := strings.ToLower(strings.TrimSpace(loc.TTS.Engine)); engine == "" || engine == "piper" {
		maxConcurrent := comp.TTSConcurrency
		if maxConcurrent <= 0 {
			maxConcurrent = 2
		} else if maxConcurrent > 8 {
			maxConcurrent = 8
		}
		piper, err := tts.NewPiper(tts.PiperOptions{
			DataDir:       cfgDir,
			Voices:        voices,
			Binaries:      binaries,
			DefaultVoice:  comp.DefaultVoice,
			HTTPClient:    split.Proxied(),
			AllowDownload: loc.TTS.AllowDownload,
			MaxConcurrent: maxConcurrent,
		})
		if err != nil {
			logger.Warn("Piper TTS недоступен — голосовой режим будет деградировать", zap.Error(err))
		} else {
			comp.Synthesizer = piper
		}
	}
	return comp
}

// llmHTTPClient chooses the split-tunnel client for the LLM endpoint using
// the shared transport policy: local service names, loopback and private
// networks bypass the parser proxy; public endpoints use it.
func llmHTTPClient(split *transport.SplitTunnel, baseURL string) *http.Client {
	if split == nil {
		return nil
	}
	client, err := split.ClientForURL(strings.TrimSpace(baseURL))
	if err != nil {
		return split.Proxied()
	}
	return client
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

// manifestNamespace builds a short stable generation id from the manifest
// version and content hash for persistent cache keys.
func manifestNamespace(m *manifest.Manifest, raw []byte) string {
	if len(raw) == 0 {
		if encoded, err := json.Marshal(m); err == nil {
			raw = encoded
		}
	}
	sum := sha256.Sum256(raw)
	version := "v0"
	if m != nil && strings.TrimSpace(m.ManifestVersion) != "" {
		version = strings.TrimSpace(m.ManifestVersion)
	}
	return version + "-" + hex.EncodeToString(sum[:8])
}

// isolatedTrackerNames lists every tracker/indexer that belongs exclusively to
// the 18+ Vault: preconfigured indexers marked isolated_vault plus the
// adult_vault_sources.torrent_indexers allowlist.
func isolatedTrackerNames(m *manifest.Manifest) []string {
	seen := map[string]bool{}
	var names []string
	add := func(id string) {
		normalized := strings.ToLower(strings.TrimSpace(id))
		if normalized == "" || seen[normalized] {
			return
		}
		seen[normalized] = true
		names = append(names, normalized)
	}
	for _, idx := range m.TorrentProviders.PreconfiguredIndexers {
		if idx.IsolatedVault {
			add(idx.ID)
		}
	}
	for _, id := range m.AdultVaultSources.TorrentIndexers {
		add(id)
	}
	return names
}

func introConfigFromManifest(c manifest.IntroMarkersConfig) intro.Config {
	timeout := time.Duration(c.TimeoutMS) * time.Millisecond
	if c.TimeoutMS <= 0 {
		timeout = 4500 * time.Millisecond
	}
	ttl := time.Duration(c.CacheTTLMinutes) * time.Minute
	if c.CacheTTLMinutes <= 0 {
		ttl = 12 * time.Hour
	}
	cfg := intro.Config{
		Enabled:  c.Enabled,
		Provider: c.Provider,
		BaseURL:  c.BaseURL,
		Timeout:  timeout,
		CacheTTL: ttl,
	}
	if c.AniSkip != nil && c.AniSkip.Enabled {
		cfg.AniSkipBaseURL = strings.TrimSpace(c.AniSkip.BaseURL)
		if c.AniSkip.TimeoutMS > 0 {
			cfg.AniSkipTimeout = time.Duration(c.AniSkip.TimeoutMS) * time.Millisecond
		}
	}
	if c.SponsorBlock != nil && c.SponsorBlock.Enabled {
		cfg.SponsorBlockBaseURL = strings.TrimSpace(c.SponsorBlock.BaseURL)
		if c.SponsorBlock.TimeoutMS > 0 {
			cfg.SponsorBlockTimeout = time.Duration(c.SponsorBlock.TimeoutMS) * time.Millisecond
		}
		cfg.SponsorBlockCategories = append([]string(nil), c.SponsorBlock.Categories...)
	}
	return cfg
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// manifestEnvLookup resolves env variables referenced by the manifest while
// enforcing the same allowlist at runtime (defense in depth).
func manifestEnvLookup(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || !manifest.IsAllowedManifestEnvName(trimmed) {
		return ""
	}
	return strings.TrimSpace(os.Getenv(trimmed))
}

// envValue resolves an env variable name declared by the manifest. Names
// outside the manifest allowlist (see manifest.IsAllowedManifestEnvName) are
// rejected with a warning that never logs the value, returning an empty
// string as defense in depth against manifest-driven secret exfiltration.
func envValue(logger *zap.Logger, envName, fallback string) string {
	name := strings.TrimSpace(envName)
	if name == "" {
		return strings.TrimSpace(fallback)
	}
	if !manifest.IsAllowedManifestEnvName(name) {
		if logger != nil {
			logger.Warn("env-переменная из манифеста отклонена allowlist", zap.String("env", name))
		}
		return ""
	}
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return strings.TrimSpace(fallback)
}

// envList parses a comma-separated environment variable named by the manifest
// (token_fallbacks_env) and falls back to the configured list. Disallowed env
// names are rejected with a warning (no value logged) and yield nil.
func envList(logger *zap.Logger, envName string, fallback []string) []string {
	name := strings.TrimSpace(envName)
	if name != "" {
		if !manifest.IsAllowedManifestEnvName(name) {
			if logger != nil {
				logger.Warn("env-переменная из манифеста отклонена allowlist", zap.String("env", name))
			}
			return nil
		}
		if raw := strings.TrimSpace(os.Getenv(name)); raw != "" {
			return splitEnvList(raw)
		}
	}
	out := make([]string, 0, len(fallback))
	for _, item := range fallback {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func splitEnvList(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		item := strings.TrimSpace(part)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// mergeTokens builds the ordered Alloha token pool: primary first, then
// fallbacks, without empty or duplicate entries.
func mergeTokens(primary string, fallbacks []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(value string) {
		token := strings.TrimSpace(value)
		if token == "" || seen[token] {
			return
		}
		seen[token] = true
		out = append(out, token)
	}
	add(primary)
	for _, fallback := range fallbacks {
		add(fallback)
	}
	return out
}
