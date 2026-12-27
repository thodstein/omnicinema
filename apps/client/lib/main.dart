import 'dart:async';

import 'package:http/http.dart' as http;
import 'package:material_ui/material_ui.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api/omni_hub_client.dart';
import 'app.dart';
import 'core/app_version.dart';
import 'features/account/account_controller.dart';
import 'features/account/pocketbase_client.dart';
import 'features/catalog/catalog_controller.dart';
import 'features/localization/hub_settings_store.dart';
import 'features/localization/localization_api.dart';
import 'features/localization/localization_controller.dart';
import 'features/updates/update_controller.dart';
import 'features/updates/update_service.dart';
import 'features/vpn/vpn_controller.dart';
import 'features/vpn/vpn_platform.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();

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
  final updateController = UpdateController(service: updateService);

  final vpnController = VpnController(platform: MethodChannelVpnPlatform());
  await vpnController.init();

  final accountController = AccountController(
    client: PocketBaseClient(
      client: http.Client(),
      baseUrl: AccountController.defaultBaseUrl,
    ),
    preferences: preferences,
  );
  await accountController.init();

  final localizationController = LocalizationController(
    api: LocalizationApi(client: http.Client()),
    store: SharedPreferencesHubSettingsStore(preferences: preferences),
  );
  await localizationController.init();
  final catalogController = CatalogController(
    api: OmniHubClient(client: http.Client()),
    hub: localizationController,
  );
  unawaited(catalogController.init());

  runApp(
    OmniCinemaApp(
      updateController: updateController,
      vpnController: vpnController,
      accountController: accountController,
      localizationController: localizationController,
      catalogController: catalogController,
    ),
  );
}
