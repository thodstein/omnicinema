import 'package:material_ui/material_ui.dart';

import 'data/library_repository.dart';
import 'features/account/account_controller.dart';
import 'features/catalog/catalog_controller.dart';
import 'features/downloads/download_manager.dart';
import 'features/localization/localization_controller.dart';
import 'features/profiles/profile_controller.dart';
import 'features/updates/update_controller.dart';
import 'features/vault/vault_controller.dart';
import 'features/vpn/vpn_controller.dart';
import 'ui/app_shell.dart';
import 'ui/theme.dart';

class OmniCinemaApp extends StatelessWidget {
  const OmniCinemaApp({
    super.key,
    required this.updateController,
    required this.vpnController,
    required this.accountController,
    this.localizationController,
    this.catalogController,
    this.libraryRepository,
    this.downloadManager,
    this.profileController,
    this.vaultController,
    this.isTvOverride,
  });

  final UpdateController updateController;
  final VpnController vpnController;
  final AccountController accountController;
  final LocalizationController? localizationController;
  final CatalogController? catalogController;
  final LibraryRepository? libraryRepository;
  final DownloadManager? downloadManager;
  final ProfileController? profileController;
  final VaultController? vaultController;
  final bool? isTvOverride;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'OmniCinema',
      debugShowCheckedModeBanner: false,
      theme: OmniTheme.light(),
      darkTheme: OmniTheme.dark(),
      themeMode: ThemeMode.dark,
      home: AppShell(
        updateController: updateController,
        vpnController: vpnController,
        accountController: accountController,
        localizationController: localizationController,
        catalogController: catalogController,
        libraryRepository: libraryRepository,
        downloadManager: downloadManager,
        profileController: profileController,
        vaultController: vaultController,
        isTvOverride: isTvOverride,
      ),
    );
  }
}
