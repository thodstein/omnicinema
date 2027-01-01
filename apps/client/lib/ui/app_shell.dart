import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import '../data/library_repository.dart';
import '../features/account/account_controller.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/smart_downloads.dart';
import '../features/iptv/iptv_api.dart';
import '../features/iptv/iptv_controller.dart';
import '../features/iptv/iptv_prefs_store.dart';
import '../features/iptv/iptv_screen.dart';
import '../features/localization/localization_controller.dart';
import '../features/player/mini_player_controller.dart';
import '../features/player/mini_player_overlay.dart';
import '../features/player/player_opener.dart';
import '../features/player/player_screen.dart';

import '../features/profiles/profile_controller.dart';
import '../features/settings/playback_preferences.dart';
import '../features/settings/settings_screen.dart';
import '../features/settings/translation_preferences.dart';
import '../features/settings/tv_preferences.dart';
import '../features/tv/tv_platform.dart';
import '../features/updates/update_controller.dart';
import '../features/vault/vault_controller.dart';
import '../features/vpn/vpn_controller.dart';
import 'brand_mark.dart';
import 'home_screen.dart';
import 'layout_detector.dart';
import 'library_screen.dart';
import 'media_detail_screen.dart';
import 'screensaver_controller.dart';
import 'schedule_screen.dart';
import 'search_screen.dart';
import 'theme.dart';
import 'theme_controller.dart';
import 'tv_screensaver_overlay.dart';

/// Navigator observer used by [AppShell] to pause the TV idle screensaver
/// while another route (player, library, IPTV, etc.) is on top.
final RouteObserver<ModalRoute<void>> omniRouteObserver =
    RouteObserver<ModalRoute<void>>();

enum _ShellDestination { home, search, library, iptv, settings }

/// Adaptive application shell: BottomNavigationBar (Mobile), NavigationRail
/// (Desktop) and a large-focus Leanback layout for Android TV.
///
/// Owns the top-level destinations (Главная, Поиск, Библиотека, IPTV,
/// Настройки), the shared [PlayerOpener], the in-app mini-player and the TV
/// idle screensaver. Kids mode hides IPTV and keeps the remaining destinations.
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
    this.tvPlatform,
    this.iptvController,
    this.iptvPrefsStore,
    this.smartDownloads,
    this.playerOpener,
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

  /// Android TV platform bridge (launcher channels, voice search, deep links).
  /// Defaults to [createDefaultTvPlatform].
  final TvPlatform? tvPlatform;

  /// Optional shared IPTV controller; when omitted the shell owns one backed
  /// by the Hub client and [iptvPrefsStore].
  final IptvController? iptvController;

  /// Optional IPTV preferences store override (tests/DI).
  final IptvPrefsStore? iptvPrefsStore;

  /// Smart auto-download service for series episodes.
  final SmartDownloadService? smartDownloads;

  /// Optional playback opener override (tests/DI).
  final PlayerOpener? playerOpener;

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> with RouteAware {
  static const List<_ShellDestination> _destinationOrder = <_ShellDestination>[
    _ShellDestination.home,
    _ShellDestination.search,
    _ShellDestination.library,
    _ShellDestination.iptv,
    _ShellDestination.settings,
  ];

  _ShellDestination _selected = _ShellDestination.home;
  late TvPreferencesController _tvPrefs;
  late bool _ownsTvPrefs;
  late TvScreensaverController _screensaver;
  final TranslationPreferencesStore _fallbackTranslationPrefs =
      MemoryTranslationPreferencesStore();
  ModalRoute<void>? _subscribedRoute;
  bool _routeActive = true;

  final MiniPlayerController _miniPlayer = MiniPlayerController();
  late PlayerOpener _playerOpener;
  TvPlatform? _tvPlatform;
  IptvController? _ownedIptv;

  /// Tabs mounted so far. Unvisited tabs are not built at all, so a cold start
  /// on a low-end TV only builds Home (no hidden Search/Library/Settings
  /// subtrees, no background Drift loads) while visited tabs stay alive in the
  /// [IndexedStack] and keep their state.
  final Set<_ShellDestination> _visited = <_ShellDestination>{
    _ShellDestination.home,
  };
  final StreamController<String> _searchRequests =
      StreamController<String>.broadcast();

  TranslationPreferencesStore get _translationPrefs =>
      widget.translationPreferencesStore ?? _fallbackTranslationPrefs;

  IptvController? get _iptv => widget.iptvController ?? _ownedIptv;

  List<_ShellDestination> _visibleDestinations(bool kidsMode) {
    return <_ShellDestination>[
      for (final destination in _destinationOrder)
        if (!(kidsMode && destination == _ShellDestination.iptv)) destination,
    ];
  }

  static String _destinationLabel(_ShellDestination destination) {
    return switch (destination) {
      _ShellDestination.home => 'Главная',
      _ShellDestination.search => 'Поиск',
      _ShellDestination.library => 'Библиотека',
      _ShellDestination.iptv => 'IPTV',
      _ShellDestination.settings => 'Настройки',
    };
  }

  static IconData _destinationIcon(_ShellDestination destination) {
    return switch (destination) {
      _ShellDestination.home => Icons.movie_outlined,
      _ShellDestination.search => Icons.search_outlined,
      _ShellDestination.library => Icons.collections_bookmark_outlined,
      _ShellDestination.iptv => Icons.live_tv_outlined,
      _ShellDestination.settings => Icons.settings_outlined,
    };
  }

  static IconData _destinationSelectedIcon(_ShellDestination destination) {
    return switch (destination) {
      _ShellDestination.home => Icons.movie,
      _ShellDestination.search => Icons.search,
      _ShellDestination.library => Icons.collections_bookmark,
      _ShellDestination.iptv => Icons.live_tv,
      _ShellDestination.settings => Icons.settings,
    };
  }

  @override
  void initState() {
    super.initState();
    widget.profileController?.addListener(_onProfileChanged);
    widget.vaultController?.addListener(_onVaultChanged);
    widget.vpnController.addListener(_onVpnChanged);
    _initTvPreferences();
    _initPlayerOpener();
    _syncIptvController();
    _initTvPlatform();
    _watchPendingTvIntents();
    HardwareKeyboard.instance.addHandler(_onHardwareKey);
  }

  void _initPlayerOpener() {
    _playerOpener =
        widget.playerOpener ??
        PlayerOpener(
          catalog: widget.catalogController,
          localization: widget.localizationController,
          library: widget.libraryRepository,
          playbackPreferencesStore: widget.playbackPreferencesStore,
          vpnController: widget.vpnController,
          miniPlayer: _miniPlayer,
          onMessage: _showSnack,
        );
    _playerOpener.applyVpnProxy(widget.vpnController.proxyUrl);
  }

  void _showSnack(String message) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(message)));
  }

  void _onVpnChanged() {
    _playerOpener.applyVpnProxy(widget.vpnController.proxyUrl);
  }

  void _syncIptvController() {
    if (widget.iptvController != null) {
      _ownedIptv?.dispose();
      _ownedIptv = null;
      return;
    }
    final loc = widget.localizationController;
    if (loc == null) {
      _ownedIptv?.dispose();
      _ownedIptv = null;
      return;
    }
    _ownedIptv?.dispose();
    _ownedIptv = IptvController(
      api: IptvApi(client: loc.api.client),
      hub: loc,
      prefsStore: widget.iptvPrefsStore ?? SharedIptvPrefsStore(),
    );
  }

  void _initTvPlatform() {
    _tvPlatform = widget.tvPlatform ?? createDefaultTvPlatform();
    _tvPlatform?.setHandlers(
      onSearchQuery: _onTvSearchQuery,
      onDeepLink: _onTvDeepLink,
    );
  }

  Future<void> _onTvSearchQuery(String query) async {
    if (!mounted) return;
    _runSearch(query);
  }

  Future<void> _onTvDeepLink(String deepLink) async {
    if (!mounted) return;
    _handleDeepLink(deepLink);
  }

  void _watchPendingTvIntents() {
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      final platform = _tvPlatform;
      if (platform == null || !mounted) return;
      try {
        final query = await platform.takePendingSearchQuery();
        if (mounted && query != null && query.trim().isNotEmpty) {
          _runSearch(query);
        }
        if (!mounted) return;
        final link = await platform.takePendingDeepLink();
        if (mounted && link != null && link.trim().isNotEmpty) {
          _handleDeepLink(link);
        }
      } catch (_) {
        // TV platform intents are optional and must never break startup.
      }
    });
  }

  void _runSearch(String raw) {
    var query = raw.trim();
    if (query.isEmpty) return;
    final runes = query.runes;
    if (runes.length > 200) {
      query = String.fromCharCodes(runes.take(200));
    }
    final wasMounted = _visited.contains(_ShellDestination.search);
    _select(_ShellDestination.search);
    if (wasMounted) {
      if (!_searchRequests.isClosed) _searchRequests.add(query);
      return;
    }
    // The search tab mounts lazily on the next frame and subscribes to
    // [_searchRequests] in initState; deliver external queries after that.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && !_searchRequests.isClosed) _searchRequests.add(query);
    });
  }

  Future<void> _openTvChannel(String channelId) async {
    _select(_ShellDestination.iptv);
    final iptv = _iptv;
    if (iptv == null) return;
    if (iptv.channels.isEmpty && !iptv.loading) {
      unawaited(iptv.load());
    }
    var channel = iptv.channelById(channelId);
    for (var i = 0; channel == null && i < 20; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (!mounted) return;
      channel = iptv.channelById(channelId);
    }
    if (channel == null || !mounted) return;
    final request = iptv.buildPlaybackRequest(channel);
    try {
      await _playerOpener.open(context, request);
    } catch (_) {
      _showSnack('Не удалось открыть канал');
    }
  }

  void _handleDeepLink(String raw) {
    var link = raw.trim();
    if (link.isEmpty) return;
    if (link.length > 512) link = link.substring(0, 512);
    if (link.startsWith('omnicinema://channel/')) {
      final rawId = link
          .substring('omnicinema://channel/'.length)
          .split('?')
          .first;
      String id;
      try {
        id = Uri.decodeComponent(rawId).trim();
      } catch (_) {
        id = '';
      }
      if (id.isNotEmpty && id.length <= 128) {
        unawaited(_openTvChannel(id));
      } else {
        _select(_ShellDestination.iptv);
      }
      return;
    }
    if (link.startsWith('omnicinema://search')) {
      final uri = Uri.tryParse(link);
      final query = uri?.queryParameters['q']?.trim() ?? '';
      if (query.isNotEmpty) {
        _runSearch(query);
      } else {
        _select(_ShellDestination.search);
      }
    }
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
    if (!mounted) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) setState(() {});
    });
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
    if (_miniPlayer.isActive) {
      final profile = _miniPlayer.controller?.request?.profileType;
      if (active || profile == 'vault') _miniPlayer.close();
    }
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
      if (event is KeyDownEvent &&
          (HardwareKeyboard.instance.isControlPressed ||
              HardwareKeyboard.instance.isMetaPressed) &&
          event.logicalKey == LogicalKeyboardKey.keyK) {
        _select(_ShellDestination.search);
      }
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
    if (oldWidget.vpnController != widget.vpnController) {
      oldWidget.vpnController.removeListener(_onVpnChanged);
      widget.vpnController.addListener(_onVpnChanged);
    }
    final openerChanged =
        oldWidget.vpnController != widget.vpnController ||
        oldWidget.catalogController != widget.catalogController ||
        oldWidget.localizationController != widget.localizationController ||
        oldWidget.libraryRepository != widget.libraryRepository ||
        oldWidget.playbackPreferencesStore != widget.playbackPreferencesStore;
    if (openerChanged) _initPlayerOpener();
    if (oldWidget.iptvController != widget.iptvController ||
        oldWidget.localizationController != widget.localizationController ||
        oldWidget.iptvPrefsStore != widget.iptvPrefsStore) {
      _syncIptvController();
      if (_iptv == null && _selected == _ShellDestination.iptv) {
        _selected = _ShellDestination.home;
      }
    }
    if (oldWidget.tvPlatform != widget.tvPlatform) {
      _initTvPlatform();
      _watchPendingTvIntents();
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
    widget.vpnController.removeListener(_onVpnChanged);
    _screensaver.dispose();
    if (_ownsTvPrefs) _tvPrefs.dispose();
    _ownedIptv?.dispose();
    _ownedIptv = null;
    _miniPlayer.dispose();
    unawaited(_searchRequests.close());
    _tvPlatform?.setHandlers(
      onSearchQuery: (_) async {},
      onDeepLink: (_) async {},
    );
    super.dispose();
  }

  void _onProfileChanged() {
    final profiles = widget.profileController;
    final catalog = widget.catalogController;
    if (profiles == null) return;
    if (profiles.isKids) {
      widget.vaultController?.lock();
    }
    // A profile switch must never leave the previous profile's playback
    // (standard/Kids/Vault) running in the mini-player overlay.
    if (_miniPlayer.isActive) _miniPlayer.close();
    if (catalog != null && catalog.profileType != profiles.activeProfile) {
      unawaited(catalog.setProfile(profiles.activeProfile));
    }
    if (profiles.isKids && _selected == _ShellDestination.iptv) {
      _selected = _ShellDestination.home;
    }
    _syncScreensaverSuppression();
    if (mounted) setState(() {});
  }

  void _select(_ShellDestination destination) {
    final kidsMode = widget.profileController?.isKids ?? false;
    final visible = _visibleDestinations(kidsMode);
    if (!visible.contains(destination)) return;
    _visited.add(destination);
    if (_selected == destination) {
      if (mounted) setState(() {});
      return;
    }
    if (!mounted) return;
    setState(() => _selected = destination);
  }

  Future<void> _openCard(
    MediaCard card, {
    int season = 0,
    int episode = 0,
  }) async {
    final catalog = widget.catalogController;
    if (catalog == null) {
      _showSnack('Сначала настройте подключение к Hub');
      return;
    }
    await openMediaDetail(
      context,
      card: card,
      catalog: catalog,
      library: widget.libraryRepository,
      localization: widget.localizationController,
      downloads: widget.downloadManager,
      profiles: widget.profileController,
      playerOpener: _playerOpener,
      smartDownloads: widget.smartDownloads,
      season: season,
      episode: episode,
    );
  }

  Future<void> _openScheduleRoute() async {
    final catalog = widget.catalogController;
    if (catalog == null) {
      _showSnack('Расписание недоступно: сначала настройте подключение к Hub');
      return;
    }
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => ScheduleScreen(
          catalog: catalog,
          localization: widget.localizationController,
          library: widget.libraryRepository,
          downloads: widget.downloadManager,
          profiles: widget.profileController,
          playerOpener: _playerOpener,
          smartDownloads: widget.smartDownloads,
        ),
      ),
    );
  }

  Future<void> _openRecording(String path, String title) async {
    final catalog = widget.catalogController;
    final cleanTitle = title.trim();
    await _playerOpener.openLocalFile(
      context,
      card: MediaCard(
        id: 'recording:$path',
        mediaType: 'recording',
        category: 'iptv',
        title: cleanTitle.isEmpty ? 'Запись IPTV' : cleanTitle,
      ),
      filePath: path,
      profileType:
          catalog?.profileType ??
          widget.profileController?.activeProfile ??
          'standard',
    );
  }

  Future<void> _expandMiniPlayer() async {
    if (!mounted || !_miniPlayer.isActive) return;
    final controller = _miniPlayer.detach();
    if (controller == null) return;
    try {
      await Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) =>
              PlayerScreen(controller: controller, miniPlayer: _miniPlayer),
        ),
      );
    } catch (_) {
      controller.dispose();
      rethrow;
    }
  }

  Future<ScrobbleStatus> _loadScrobbleStatus() {
    final catalog = widget.catalogController;
    final localization = widget.localizationController;
    if (catalog == null || localization == null) {
      return Future<ScrobbleStatus>.value(const ScrobbleStatus());
    }
    return catalog.api.scrobbleStatus(localization.settings);
  }

  bool get _canLoadScrobbleStatus =>
      widget.catalogController != null && widget.localizationController != null;

  @override
  Widget build(BuildContext context) {
    final isTv = widget.isTvOverride ?? AppConfig.isTvVariant;
    final kidsMode = widget.profileController?.isKids ?? false;
    return AnimatedBuilder(
      animation: Listenable.merge([_screensaver, _miniPlayer]),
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

  Widget _withMiniPlayer(Widget child) {
    final miniProfile =
        _miniPlayer.controller?.request?.profileType ?? 'standard';
    final activeProfile =
        widget.profileController?.activeProfile ??
        widget.catalogController?.profileType ??
        'standard';
    final allowed = miniProfile != 'vault' && miniProfile == activeProfile;
    final showMini = _miniPlayer.isActive && _routeActive && allowed;
    if (!showMini) return child;
    return Stack(
      fit: StackFit.expand,
      children: [
        child,
        Positioned.fill(
          child: MiniPlayerOverlay(
            controller: _miniPlayer,
            onExpand: () => unawaited(_expandMiniPlayer()),
            onClose: _miniPlayer.close,
          ),
        ),
      ],
    );
  }

  Widget _buildTab(
    BuildContext context,
    _ShellDestination destination,
    bool kidsMode,
  ) {
    // Lazily mount tabs on first visit: a cold start builds only Home, and
    // hidden tabs never load data or animate until the user opens them.
    if (!_visited.contains(destination)) return const SizedBox.shrink();
    switch (destination) {
      case _ShellDestination.home:
        return HomeScreen(
          onOpenSettings: () => _select(_ShellDestination.settings),
          onOpenSearch: ([String? query]) {
            final q = (query ?? '').trim();
            if (q.isEmpty) {
              _select(_ShellDestination.search);
            } else {
              _runSearch(q);
            }
          },
          onOpenSchedule: () => unawaited(_openScheduleRoute()),
          onOpenLibrary: () => _select(_ShellDestination.library),
          onOpenIptv: () => _select(_ShellDestination.iptv),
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
          playerOpener: _playerOpener,
          miniPlayer: _miniPlayer,
          smartDownloads: widget.smartDownloads,
        );
      case _ShellDestination.search:
        final catalog = widget.catalogController;
        if (catalog == null) {
          return _ShellPlaceholder(
            icon: Icons.search,
            title: 'Поиск недоступен',
            message:
                'Поиск работает после подключения к Go Hub. Укажите адрес и '
                'токен Hub в настройках.',
            actionLabel: 'Открыть настройки',
            onAction: () => _select(_ShellDestination.settings),
          );
        }
        return SearchScreen(
          catalog: catalog,
          localization: widget.localizationController,
          library: widget.libraryRepository,
          downloads: widget.downloadManager,
          profiles: widget.profileController,
          playerOpener: _playerOpener,
          smartDownloads: widget.smartDownloads,
          externalQueries: _searchRequests.stream,
          autofocus: _selected == _ShellDestination.search,
        );
      case _ShellDestination.library:
        final library = widget.libraryRepository;
        if (library == null) {
          return const _ShellPlaceholder(
            icon: Icons.collections_bookmark_outlined,
            title: 'Библиотека недоступна',
            message:
                'Локальная библиотека ещё не инициализирована. Перезапустите '
                'приложение или проверьте хранилище.',
          );
        }
        final profile =
            widget.catalogController?.profileType ??
            widget.profileController?.activeProfile ??
            'standard';
        return LibraryScreen(
          key: ValueKey('library-tab-$profile'),
          library: library,
          profileType: profile,
          playbackPreferencesStore: widget.playbackPreferencesStore,
          onOpenCard: (card, season, episode) =>
              _openCard(card, season: season, episode: episode),
        );
      case _ShellDestination.iptv:
        return _buildIptvTab(context);
      case _ShellDestination.settings:
        return SettingsScreen(
          updateController: widget.updateController,
          vpnController: widget.vpnController,
          accountController: widget.accountController,
          localizationController: widget.localizationController,
          profileController: widget.profileController,
          themeController: widget.themeController,
          playbackPreferencesStore: widget.playbackPreferencesStore,
          translationPreferencesStore: _translationPrefs,
          kidsMode: kidsMode,
          scrobbleStatusLoader: _canLoadScrobbleStatus
              ? _loadScrobbleStatus
              : null,
        );
    }
  }

  Widget _buildIptvTab(BuildContext context) {
    final controller = _iptv;
    if (controller == null) {
      return const _ShellPlaceholder(
        icon: Icons.live_tv_outlined,
        title: 'IPTV недоступен',
        message: 'Для IPTV нужно подключение к Go Hub и настройки локализации.',
      );
    }
    return IptvScreen(
      controller: controller,
      onPlay: (request) => _playerOpener.open(context, request),
      tvPlatform: _tvPlatform,
      onPlayRecording: _openRecording,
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
        final destinations = _visibleDestinations(kidsMode);
        final selectedIndex = destinations.contains(_selected)
            ? destinations.indexOf(_selected)
            : (destinations.contains(_ShellDestination.home)
                  ? destinations.indexOf(_ShellDestination.home)
                  : 0);
        final effectiveSelected = destinations.isEmpty
            ? _ShellDestination.home
            : destinations[selectedIndex];
        final body = IndexedStack(
          index: selectedIndex,
          children: [
            for (var i = 0; i < destinations.length; i++)
              TickerMode(
                // Hidden tabs keep their state but stop every animation ticker
                // (shimmer, progress, carousels) so they do not burn CPU/GPU on
                // low-end TV boxes.
                enabled: i == selectedIndex,
                child: KeyedSubtree(
                  key: ValueKey('shell-tab-${destinations[i].name}'),
                  child: _buildTab(context, destinations[i], kidsMode),
                ),
              ),
          ],
        );

        switch (device) {
          case DeviceType.mobile:
            final ownTopBar =
                effectiveSelected == _ShellDestination.library ||
                effectiveSelected == _ShellDestination.iptv;
            return Scaffold(
              appBar: ownTopBar
                  ? null
                  : AppBar(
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
              body: _withMiniPlayer(SafeArea(child: body)),
              bottomNavigationBar: NavigationBar(
                selectedIndex: selectedIndex,
                onDestinationSelected: (index) {
                  if (index < 0 || index >= destinations.length) return;
                  _select(destinations[index]);
                },
                destinations: [
                  for (final destination in destinations)
                    NavigationDestination(
                      icon: Icon(_destinationIcon(destination)),
                      selectedIcon: Icon(_destinationSelectedIcon(destination)),
                      label: _destinationLabel(destination),
                    ),
                ],
              ),
            );
          case DeviceType.desktop:
            final extended = constraints.maxWidth >= 1200;
            return Scaffold(
              body: SafeArea(
                child: Row(
                  children: [
                    // Адаптировано из donors/plezy/lib/widgets/side_navigation_rail.dart
                    // (docs/11_OPEN_SOURCE_DONORS.md §10).
                    NavigationRail(
                      selectedIndex: selectedIndex,
                      onDestinationSelected: (index) {
                        if (index < 0 || index >= destinations.length) return;
                        _select(destinations[index]);
                      },
                      extended: extended,
                      labelType: extended
                          ? NavigationRailLabelType.none
                          : NavigationRailLabelType.all,
                      leading: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 16),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const OmniBrandMark(size: 44),
                            if (extended) ...[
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
                        for (final destination in destinations)
                          NavigationRailDestination(
                            icon: Icon(_destinationIcon(destination)),
                            selectedIcon: Icon(
                              _destinationSelectedIcon(destination),
                            ),
                            label: Text(_destinationLabel(destination)),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(
                      child: Align(
                        alignment: Alignment.topCenter,
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(
                            maxWidth: OmniTheme.contentMaxWidth,
                          ),
                          child: _withMiniPlayer(body),
                        ),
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
                      selectedIndex: selectedIndex,
                      onDestinationSelected: (index) {
                        if (index < 0 || index >= destinations.length) return;
                        _select(destinations[index]);
                      },
                      extended: true,
                      minExtendedWidth: 240,
                      labelType: NavigationRailLabelType.none,
                      leading: const Padding(
                        padding: EdgeInsets.symmetric(vertical: 24),
                        child: OmniBrandMark(size: 48),
                      ),
                      destinations: [
                        for (final destination in destinations)
                          NavigationRailDestination(
                            icon: Icon(_destinationIcon(destination), size: 34),
                            selectedIcon: Icon(
                              _destinationSelectedIcon(destination),
                              size: 34,
                            ),
                            label: Text(
                              _destinationLabel(destination),
                              style: const TextStyle(fontSize: 22),
                            ),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(child: _withMiniPlayer(body)),
                  ],
                ),
              ),
            );
        }
      },
    );
  }
}

class _ShellPlaceholder extends StatelessWidget {
  const _ShellPlaceholder({
    required this.icon,
    required this.title,
    required this.message,
    this.actionLabel,
    this.onAction,
  });

  final IconData icon;
  final String title;
  final String message;
  final String? actionLabel;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 48, color: theme.colorScheme.onSurfaceVariant),
              const SizedBox(height: 12),
              Text(
                title,
                textAlign: TextAlign.center,
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w800,
                ),
              ),
              const SizedBox(height: 6),
              Text(
                message,
                textAlign: TextAlign.center,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                  height: 1.4,
                ),
              ),
              if (actionLabel != null && onAction != null) ...[
                const SizedBox(height: 16),
                FilledButton(onPressed: onAction, child: Text(actionLabel!)),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
