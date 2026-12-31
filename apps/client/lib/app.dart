import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:material_ui/material_ui.dart';

import 'core/embedded_hub.dart';
import 'data/library_repository.dart';
import 'features/account/account_controller.dart';
import 'features/catalog/catalog_controller.dart';
import 'features/downloads/download_manager.dart';
import 'features/downloads/smart_downloads.dart';
import 'features/localization/localization_controller.dart';
import 'features/profiles/profile_controller.dart';
import 'features/settings/playback_preferences.dart';
import 'features/settings/translation_preferences.dart';
import 'features/updates/update_controller.dart';
import 'features/vault/vault_controller.dart';
import 'features/vpn/vpn_controller.dart';
import 'ui/app_shell.dart' show AppShell, omniRouteObserver;
import 'ui/theme.dart';
import 'ui/theme_controller.dart';

class OmniCinemaApp extends StatefulWidget {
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
    this.themeController,
    this.playbackPreferencesStore,
    this.translationPreferencesStore,
    this.embeddedHub,
    this.smartDownloads,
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
  final ThemeController? themeController;
  final PlaybackPreferencesStore? playbackPreferencesStore;
  final TranslationPreferencesStore? translationPreferencesStore;
  final EmbeddedHubLauncher? embeddedHub;
  final SmartDownloadService? smartDownloads;

  @override
  State<OmniCinemaApp> createState() => _OmniCinemaAppState();
}

class _OmniCinemaAppState extends State<OmniCinemaApp> {
  late ThemeController _theme;
  late bool _ownsTheme;
  AppLifecycleListener? _lifecycle;

  @override
  void initState() {
    super.initState();
    _lifecycle = AppLifecycleListener(
      onExitRequested: () async {
        await widget.embeddedHub?.stop();
        return AppExitResponse.exit;
      },
      onDetach: () => unawaited(widget.embeddedHub?.stop()),
    );
    final injected = widget.themeController;
    if (injected != null) {
      _theme = injected;
      _ownsTheme = false;
    } else {
      _theme = ThemeController();
      _ownsTheme = true;
    }
  }

  @override
  void dispose() {
    _lifecycle?.dispose();
    if (_ownsTheme) _theme.dispose();
    unawaited(widget.embeddedHub?.stop());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: _theme,
      builder: (context, _) => MaterialApp(
        title: 'OmniCinema',
        debugShowCheckedModeBanner: false,
        theme: OmniTheme.light(accent: _theme.accent),
        darkTheme: OmniTheme.dark(accent: _theme.accent),
        themeMode: _theme.themeMode,
        navigatorObservers: [omniRouteObserver],
        home: AppShell(
          updateController: widget.updateController,
          vpnController: widget.vpnController,
          accountController: widget.accountController,
          localizationController: widget.localizationController,
          catalogController: widget.catalogController,
          libraryRepository: widget.libraryRepository,
          downloadManager: widget.downloadManager,
          profileController: widget.profileController,
          vaultController: widget.vaultController,
          isTvOverride: widget.isTvOverride,
          themeController: _theme,
          playbackPreferencesStore: widget.playbackPreferencesStore,
          translationPreferencesStore: widget.translationPreferencesStore,
          smartDownloads: widget.smartDownloads,
        ),
      ),
    );
  }
}
