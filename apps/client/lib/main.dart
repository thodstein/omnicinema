import 'dart:async';

import 'package:http/http.dart' as http;
import 'package:material_ui/material_ui.dart';
import 'package:media_kit/media_kit.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api/omni_hub_client.dart';
import 'app.dart';
import 'core/app_version.dart';
import 'core/biometric_verifier.dart';
import 'core/doh_http.dart';
import 'core/embedded_hub.dart';
import 'core/secret_store.dart';
import 'data/app_database_opener.dart';
import 'data/library_repository.dart';
import 'features/account/account_controller.dart';
import 'features/account/pocketbase_client.dart';
import 'features/catalog/catalog_controller.dart';
import 'features/downloads/download_manager.dart';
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
    ),
  );
}
