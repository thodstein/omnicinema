import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../core/app_config.dart';
import '../data/library_repository.dart';
import '../features/account/account_controller.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/localization/localization_controller.dart';
import '../features/profiles/profile_controller.dart';
import '../features/settings/playback_preferences.dart';
import '../features/settings/settings_screen.dart';
import '../features/settings/translation_preferences.dart';
import '../features/settings/tv_preferences.dart';
import '../features/updates/update_controller.dart';
import '../features/vault/vault_controller.dart';
import '../features/vpn/vpn_controller.dart';
import 'brand_mark.dart';
import 'home_screen.dart';
import 'layout_detector.dart';
import 'screensaver_controller.dart';
import 'theme_controller.dart';
import 'tv_screensaver_overlay.dart';

/// Navigator observer used by [AppShell] to pause the TV idle screensaver
/// while another route (player, library, IPTV, etc.) is on top.
final RouteObserver<ModalRoute<void>> omniRouteObserver =
    RouteObserver<ModalRoute<void>>();

/// Adaptive application shell: BottomNavigationBar (Mobile), NavigationRail
/// (Desktop) and a large-focus Leanback layout for Android TV.
class AppShell extends StatefulWidget {
  const AppShell({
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
    this.tvPreferencesController,
    this.screensaverTimeoutOverride,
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

  /// Optional shared TV preferences controller; when omitted the shell owns a
  /// SharedPreferences-backed one.
  final TvPreferencesController? tvPreferencesController;

  /// Test/embedded override of the screensaver idle timeout.
  final Duration? screensaverTimeoutOverride;

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> with RouteAware {
  int _index = 0;
  late TvPreferencesController _tvPrefs;
  late bool _ownsTvPrefs;
  late TvScreensaverController _screensaver;
  final TranslationPreferencesStore _fallbackTranslationPrefs =
      MemoryTranslationPreferencesStore();
  ModalRoute<void>? _subscribedRoute;
  bool _routeActive = true;

  TranslationPreferencesStore get _translationPrefs =>
      widget.translationPreferencesStore ?? _fallbackTranslationPrefs;

  static const _destinations =
      <({String label, IconData icon, IconData selectedIcon})>[
        (
          label: 'Главная',
          icon: Icons.movie_outlined,
          selectedIcon: Icons.movie,
        ),
        (
          label: 'Настройки',
          icon: Icons.settings_outlined,
          selectedIcon: Icons.settings,
        ),
      ];

  @override
  void initState() {
    super.initState();
    widget.profileController?.addListener(_onProfileChanged);
    widget.vaultController?.addListener(_onVaultChanged);
    _initTvPreferences();
    HardwareKeyboard.instance.addHandler(_onHardwareKey);
  }

  void _initTvPreferences() {
    final injected = widget.tvPreferencesController;
    _ownsTvPrefs = injected == null;
    _tvPrefs = injected ?? TvPreferencesController();
    if (_ownsTvPrefs) unawaited(_tvPrefs.init());
    _screensaver = TvScreensaverController(
      preferences: _tvPrefs,
      timeoutOverride: widget.screensaverTimeoutOverride,
      canShow: () => mounted && _routeActive,
    )..start();
    _syncScreensaverSuppression();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final route = ModalRoute.of(context);
    if (route == _subscribedRoute) return;
    if (_subscribedRoute != null) {
      omniRouteObserver.unsubscribe(this);
    }
    _subscribedRoute = route;
    if (route != null) {
      omniRouteObserver.subscribe(this, route);
    }
  }

  @override
  void didPush() => _setRouteActive(true);

  @override
  void didPop() => _setRouteActive(true);

  @override
  void didPushNext() => _setRouteActive(false);

  @override
  void didPopNext() => _setRouteActive(true);

  void _setRouteActive(bool active) {
    if (_routeActive == active) return;
    _routeActive = active;
    _syncScreensaverSuppression();
    if (active) _screensaver.registerActivity();
  }

  bool get _vaultActive {
    final vault = widget.vaultController;
    return vault != null &&
        (vault.unlocked || vault.pinVerified || vault.tokenRequired);
  }

  void _syncScreensaverSuppression() {
    _screensaver.setSuppressed(_vaultActive || !_routeActive);
  }

  void _onVaultChanged() {
    final active = _vaultActive;
    _syncScreensaverSuppression();
    if (!active) _screensaver.registerActivity();
  }

  bool _onHardwareKey(KeyEvent event) {
    if (event is KeyDownEvent || event is KeyRepeatEvent) {
      if (_screensaver.visible) {
        _screensaver.registerActivity();
        return true;
      }
      _screensaver.registerActivity();
    }
    return false;
  }

  void _onPointerDown(PointerDownEvent event) {
    _screensaver.registerActivity();
  }

  String _screensaverBackdrop() {
    if (widget.profileController?.isKids ?? false) return '';
    final catalog = widget.catalogController;
    if (catalog == null) return '';
    for (final shelf in catalog.shelves) {
      for (final card in shelf.items) {
        if (card.hasBackdrop) return card.backdropUrl;
      }
    }
    return '';
  }

  @override
  void didUpdateWidget(covariant AppShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.profileController != widget.profileController) {
      oldWidget.profileController?.removeListener(_onProfileChanged);
      widget.profileController?.addListener(_onProfileChanged);
    }
    if (oldWidget.vaultController != widget.vaultController) {
      oldWidget.vaultController?.removeListener(_onVaultChanged);
      widget.vaultController?.addListener(_onVaultChanged);
      _syncScreensaverSuppression();
    }
    if (oldWidget.tvPreferencesController != widget.tvPreferencesController ||
        oldWidget.screensaverTimeoutOverride !=
            widget.screensaverTimeoutOverride) {
      _screensaver.dispose();
      if (_ownsTvPrefs) _tvPrefs.dispose();
      _initTvPreferences();
    }
  }

  @override
  void dispose() {
    HardwareKeyboard.instance.removeHandler(_onHardwareKey);
    if (_subscribedRoute != null) {
      omniRouteObserver.unsubscribe(this);
      _subscribedRoute = null;
    }
    widget.profileController?.removeListener(_onProfileChanged);
    widget.vaultController?.removeListener(_onVaultChanged);
    _screensaver.dispose();
    if (_ownsTvPrefs) _tvPrefs.dispose();
    super.dispose();
  }

  void _onProfileChanged() {
    final profiles = widget.profileController;
    final catalog = widget.catalogController;
    if (profiles == null) return;
    if (profiles.isKids) {
      widget.vaultController?.lock();
    }
    if (catalog != null && catalog.profileType != profiles.activeProfile) {
      unawaited(catalog.setProfile(profiles.activeProfile));
    }
    if (mounted) setState(() {});
  }

  void _select(int index) {
    if (_index == index) return;
    setState(() => _index = index);
  }

  @override
  Widget build(BuildContext context) {
    final isTv = widget.isTvOverride ?? AppConfig.isTvVariant;
    final kidsMode = widget.profileController?.isKids ?? false;
    return AnimatedBuilder(
      animation: _screensaver,
      builder: (context, _) => TvPreferencesScope(
        controller: _tvPrefs,
        child: Listener(
          behavior: HitTestBehavior.translucent,
          onPointerDown: _onPointerDown,
          child: Stack(
            fit: StackFit.expand,
            children: [
              IgnorePointer(
                ignoring: _screensaver.visible,
                child: ExcludeFocus(
                  excluding: _screensaver.visible,
                  child: _buildShell(context, isTv: isTv, kidsMode: kidsMode),
                ),
              ),
              if (_screensaver.visible)
                TvScreensaverOverlay(
                  backdropUrl: _screensaverBackdrop(),
                  onDismiss: _screensaver.registerActivity,
                ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildShell(
    BuildContext context, {
    required bool isTv,
    required bool kidsMode,
  }) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final device = LayoutDetector.detect(
          size: constraints.biggest,
          isTv: isTv,
        );
        final body = IndexedStack(
          index: _index,
          children: [
            HomeScreen(
              onOpenSettings: () => _select(1),
              catalogController: widget.catalogController,
              localizationController: widget.localizationController,
              library: widget.libraryRepository,
              downloads: widget.downloadManager,
              profiles: widget.profileController,
              vault: widget.vaultController,
              vpnController: widget.vpnController,
              playbackPreferencesStore: widget.playbackPreferencesStore,
              translationPreferencesStore: _translationPrefs,
              tvPreferences: _tvPrefs,
            ),
            SettingsScreen(
              updateController: widget.updateController,
              vpnController: widget.vpnController,
              accountController: widget.accountController,
              localizationController: widget.localizationController,
              profileController: widget.profileController,
              themeController: widget.themeController,
              playbackPreferencesStore: widget.playbackPreferencesStore,
              translationPreferencesStore: _translationPrefs,
              kidsMode: kidsMode,
            ),
          ],
        );

        switch (device) {
          case DeviceType.mobile:
            return Scaffold(
              appBar: AppBar(
                title: const Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    OmniBrandMark(size: 28),
                    SizedBox(width: 8),
                    Text('OmniCinema'),
                  ],
                ),
                centerTitle: false,
              ),
              body: SafeArea(child: body),
              bottomNavigationBar: NavigationBar(
                selectedIndex: _index,
                onDestinationSelected: _select,
                destinations: [
                  for (final item in _destinations)
                    NavigationDestination(
                      icon: Icon(item.icon),
                      selectedIcon: Icon(item.selectedIcon),
                      label: item.label,
                    ),
                ],
              ),
            );
          case DeviceType.desktop:
            return Scaffold(
              body: SafeArea(
                child: Row(
                  children: [
                    NavigationRail(
                      selectedIndex: _index,
                      onDestinationSelected: _select,
                      extended: constraints.maxWidth >= 1200,
                      labelType: constraints.maxWidth >= 1200
                          ? NavigationRailLabelType.none
                          : NavigationRailLabelType.all,
                      leading: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 16),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const OmniBrandMark(size: 44),
                            if (constraints.maxWidth >= 1200) ...[
                              const SizedBox(height: 8),
                              Text(
                                'OmniCinema',
                                style: Theme.of(context).textTheme.titleMedium
                                    ?.copyWith(fontWeight: FontWeight.w800),
                              ),
                            ],
                          ],
                        ),
                      ),
                      destinations: [
                        for (final item in _destinations)
                          NavigationRailDestination(
                            icon: Icon(item.icon),
                            selectedIcon: Icon(item.selectedIcon),
                            label: Text(item.label),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 1240),
                        child: body,
                      ),
                    ),
                  ],
                ),
              ),
            );
          case DeviceType.tv:
            return Scaffold(
              body: SafeArea(
                child: Row(
                  children: [
                    NavigationRail(
                      selectedIndex: _index,
                      onDestinationSelected: _select,
                      extended: true,
                      minExtendedWidth: 240,
                      labelType: NavigationRailLabelType.none,
                      leading: const Padding(
                        padding: EdgeInsets.symmetric(vertical: 24),
                        child: Icon(Icons.theaters, size: 44),
                      ),
                      destinations: [
                        for (final item in _destinations)
                          NavigationRailDestination(
                            icon: Icon(item.icon, size: 34),
                            selectedIcon: Icon(item.selectedIcon, size: 34),
                            label: Text(
                              item.label,
                              style: const TextStyle(fontSize: 22),
                            ),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(child: body),
                  ],
                ),
              ),
            );
        }
      },
    );
  }
}
