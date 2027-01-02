import 'dart:async';

import 'package:http/http.dart' as http;
import 'package:material_ui/material_ui.dart';
import 'package:media_kit/media_kit.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api/hub_models.dart';
import 'api/omni_hub_client.dart';
import 'app.dart';
import 'core/app_version.dart';
import 'core/biometric_verifier.dart';
import 'core/doh_http.dart';
import 'core/embedded_hub.dart';
import 'core/image_cache_policy.dart';
import 'core/secret_store.dart';
import 'data/app_database_opener.dart';
import 'data/library_repository.dart';
import 'features/account/account_controller.dart';
import 'features/account/pocketbase_client.dart';
import 'features/catalog/catalog_controller.dart';
import 'features/downloads/download_manager.dart';
import 'features/downloads/smart_downloads.dart';
import 'features/localization/hub_settings_store.dart';
import 'features/localization/localization_api.dart';
import 'features/localization/localization_controller.dart';
import 'features/profiles/profile_controller.dart';
import 'features/settings/playback_preferences.dart';
import 'features/settings/translation_preferences.dart';
import 'features/updates/update_controller.dart';
import 'features/updates/update_service.dart';
import 'features/vault/vault_api.dart';
import 'features/vault/vault_controller.dart';
import 'features/vpn/vpn_controller.dart';
import 'features/vpn/vpn_hub_probe.dart';
import 'features/vpn/vpn_platform_factory.dart';
import 'ui/theme_controller.dart';

Future<void> main() async {
  installDohHttpOverrides();
  WidgetsFlutterBinding.ensureInitialized();
  MediaKit.ensureInitialized();

  final libraryRepository = LibraryRepository(openAppDatabase());
  final downloadManager = DownloadManager(
    library: libraryRepository,
    client: http.Client(),
  );
  unawaited(downloadManager.init(profileType: 'standard'));

  final packageInfo = await PackageInfo.fromPlatform();
  final preferences = await SharedPreferences.getInstance();
  final currentVersion = AppVersion.parse(
    packageInfo.version,
    build: int.tryParse(packageInfo.buildNumber) ?? 0,
  );

  final updateService = UpdateService(
    client: http.Client(),
    currentVersion: currentVersion,
  );
  final updateController = UpdateController(
    service: updateService,
    channelStore: SharedPreferencesUpdateChannelStore(preferences: preferences),
  );
  await updateController.init();

  final accountController = AccountController(
    client: PocketBaseClient(
      client: http.Client(),
      baseUrl: AccountController.defaultBaseUrl,
    ),
    preferences: preferences,
    library: libraryRepository,
  );
  await accountController.init();

  final hubStore = SharedPreferencesHubSettingsStore(preferences: preferences);
  final savedHubSettings = await hubStore.load();
  final embeddedHub = createEmbeddedHubLauncher();
  if (shouldAutoStartEmbeddedHub(
    hasConnection: savedHubSettings.hasConnection,
    baseUrl: savedHubSettings.baseUrl,
  )) {
    final embeddedInfo = await embeddedHub.start();
    if (embeddedInfo != null) {
      await hubStore.save(
        savedHubSettings.copyWith(
          baseUrl: embeddedInfo.baseUrl,
          token: embeddedInfo.token,
        ),
      );
    }
  }
  final localizationController = LocalizationController(
    api: LocalizationApi(client: http.Client()),
    store: hubStore,
  );
  await localizationController.init();
  final vpnController = VpnController(
    platform: createDefaultVpnPlatform(),
    hubProbe: createHubProbe(
      client: http.Client(),
      settings: () => localizationController.settings,
    ),
  );
  await vpnController.init();
  // Desktop sing-box runs as a local sidecar with a system proxy; dart:io
  // HTTP clients (API, images, downloads) must use that proxy too. Android
  // TUN and web return null (no-op).
  setRuntimeHttpProxy(vpnController.proxyUrl);
  vpnController.addListener(() {
    setRuntimeHttpProxy(vpnController.proxyUrl);
  });
  final secretStore = FlutterSecureSecretStore();
  final profileController = ProfileController(
    preferences: preferences,
    secrets: secretStore,
    biometrics: LocalAuthBiometricVerifier(),
  );
  await profileController.init();
  final playbackPreferencesStore = SharedPlaybackPreferencesStore(
    preferences: preferences,
  );
  PlaybackPreferences startupPlaybackPreferences;
  try {
    startupPlaybackPreferences = await playbackPreferencesStore.load();
  } catch (_) {
    startupPlaybackPreferences = const PlaybackPreferences();
  }
  // Poster cache limit and low-memory mode apply from the first frame.
  applyImageCachePolicy(startupPlaybackPreferences);
  // Runtime flags derived from persisted playback preferences: realtime sync
  // engine and Android VPN kill-switch start with the user's last choice.
  accountController.setRealtimeEnabled(
    startupPlaybackPreferences.realtimeSyncEnabled,
  );
  unawaited(
    vpnController.setKillSwitch(startupPlaybackPreferences.killSwitchEnabled),
  );
  final translationPreferencesStore = SharedTranslationPreferencesStore(
    preferences: preferences,
  );
  final themeController = ThemeController(preferences: preferences);
  await themeController.init();
  final catalogController = CatalogController(
    api: OmniHubClient(client: http.Client()),
    hub: localizationController,
    initialProfileType: profileController.activeProfile,
    playbackPreferences: playbackPreferencesStore,
  );
  unawaited(catalogController.init());
  // Profile-scope token (X-Omni-Profile): the Hub enforces kids filtering
  // server-side whenever the active profile is kids; tokens are re-issued on
  // profile switches and when the Hub connection settings change.
  var profileScopeHubKey = '';
  Future<void> refreshProfileScope() async {
    final settings = localizationController.settings;
    final hubKey = '${settings.baseUrl}|${settings.token}';
    if (hubKey != profileScopeHubKey) {
      profileScopeHubKey = hubKey;
      profileController.clearHubScopeToken();
    }
    final token = await profileController.ensureHubScopeToken(
      issue: (profileType) =>
          catalogController.api.createProfileSession(settings, profileType),
    );
    catalogController.api.setProfileToken(token);
  }

  unawaited(refreshProfileScope());
  profileController.addListener(() => unawaited(refreshProfileScope()));
  localizationController.addListener(() => unawaited(refreshProfileScope()));
  // Smart downloads: when an episode download finishes (and the setting is
  // on), resolve streams for the next episode and enqueue it automatically.
  final smartDownloads = SmartDownloadService(
    downloads: downloadManager,
    library: libraryRepository,
    preferences: playbackPreferencesStore,
    resolveStreams: (card, season, episode) async {
      final prefs = await playbackPreferencesStore.load();
      return catalogController.api.resolveStreams(
        localizationController.settings,
        ResolveRequest(
          mediaId: card.id,
          title: card.title,
          originalTitle: card.originalTitle,
          imdbId: card.imdbId,
          category: card.category,
          preferredStudio: prefs.preferredStudio,
          profileType: catalogController.profileType,
          year: card.year,
          season: season,
          episode: episode,
          sourceUrl: card.sourceUrl,
          kpId: card.kpId ?? 0,
        ),
      );
    },
    nextEpisode: (card, season, episode) async {
      try {
        final seasonList = await catalogController.loadSeasons(
          card,
          season: season,
        );
        final episodes = seasonList
            .expand((s) => s.episodes)
            .where((e) => e.seasonNumber == season)
            .map((e) => e.episodeNumber)
            .toList();
        if (episodes.contains(episode + 1)) {
          return (season: season, episode: episode + 1);
        }
        final nextList = await catalogController.loadSeasons(
          card,
          season: season + 1,
        );
        final nextEpisodes = nextList
            .expand((s) => s.episodes)
            .where((e) => e.seasonNumber == season + 1)
            .map((e) => e.episodeNumber)
            .toList();
        if (nextEpisodes.isNotEmpty) {
          return (
            season: season + 1,
            episode: nextEpisodes.reduce((a, b) => a < b ? a : b),
          );
        }
        return null;
      } catch (_) {
        // Episode metadata may be unavailable (e.g. not a TMDB/TVMaze title):
        // fall back to the next episode number in the same season.
        return (season: season, episode: episode + 1);
      }
    },
  );
  downloadManager.addCompletionListener(
    (task) => unawaited(smartDownloads.onEpisodeDownloadCompleted(task: task)),
  );
  final vaultController = VaultController(
    api: VaultApi(client: http.Client()),
    hub: localizationController,
    secrets: secretStore,
    profiles: profileController,
  );

  runApp(
    OmniCinemaApp(
      updateController: updateController,
      vpnController: vpnController,
      accountController: accountController,
      localizationController: localizationController,
      catalogController: catalogController,
      libraryRepository: libraryRepository,
      downloadManager: downloadManager,
      profileController: profileController,
      vaultController: vaultController,
      themeController: themeController,
      playbackPreferencesStore: playbackPreferencesStore,
      translationPreferencesStore: translationPreferencesStore,
      embeddedHub: embeddedHub,
      smartDownloads: smartDownloads,
    ),
  );
}
