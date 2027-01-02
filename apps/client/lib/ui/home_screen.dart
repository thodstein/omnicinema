import 'dart:async';

import 'package:flutter/scheduler.dart' show SchedulerPhase;
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import '../data/app_database.dart'
    show Bookmark, DownloadTask, WatchProgressData;
import '../data/library_repository.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/downloads_screen.dart';
import '../features/downloads/smart_downloads.dart';
import '../features/iptv/iptv_api.dart';
import '../features/iptv/iptv_controller.dart';
import '../features/iptv/iptv_prefs_store.dart';
import '../features/iptv/iptv_screen.dart';
import '../features/localization/localization_clip_cache.dart';
import '../features/localization/localization_controller.dart';
import '../features/localization/localization_screen.dart';
import '../features/player/media_kit_backend.dart';
import '../features/player/mini_player_controller.dart';
import '../features/player/playback_backend.dart'
    show PlaybackBackend, PlaybackBackendFactory, formatPlaybackTime;
import '../features/player/player_controller.dart'
    show PlaybackRequest, PlayerController;
import '../features/player/player_opener.dart';
import '../features/profiles/pin_dialogs.dart';
import '../features/profiles/profile_controller.dart';
import '../features/settings/playback_preferences.dart';
import '../features/settings/translation_preferences.dart';
import '../features/settings/tv_preferences.dart';
import '../features/vault/vault_controller.dart';
import '../features/vault/vault_screen.dart';
import '../features/vpn/vpn_controller.dart';
import 'ambient_background.dart';
import 'brand_mark.dart';
import 'catalog_browse_screen.dart';
import 'design_tokens.dart';
import 'hero_trailer.dart';
import 'layout_detector.dart';
import 'library_screen.dart';
import 'media_detail_screen.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'schedule_screen.dart';
import 'search_screen.dart';
import 'theme.dart';

/// Adaptive home screen ("OmniCinema Aurora"): cinema spotlight hero,
/// continue-watching rail, "because you watched" recommendations, library rows
/// and catalog shelves when a [CatalogController] is available, or an honest
/// static status scaffold otherwise.
class HomeScreen extends StatefulWidget {
  const HomeScreen({
    super.key,
    required this.onOpenSettings,
    this.catalogController,
    this.localizationController,
    this.library,
    this.downloads,
    this.profiles,
    this.vault,
    this.clipCache,
    this.playerControllerBuilder,
    this.playbackPreferencesStore,
    this.translationPreferencesStore,
    this.vpnController,
    this.tvPreferences,
    this.clock,
    this.onOpenSearch,
    this.onOpenSchedule,
    this.onOpenLibrary,
    this.onOpenIptv,
    this.onOpenLocalization,
    this.playerOpener,
    this.miniPlayer,
    this.smartDownloads,
    this.heroTrailerEnabled,
    this.heroTrailerResolver,
    this.heroTrailerBackendFactory,
    this.isTvOverride,
  });

  final VoidCallback onOpenSettings;
  final PlaybackPreferencesStore? playbackPreferencesStore;
  final TranslationPreferencesStore? translationPreferencesStore;

  /// Overrides `PlaybackPreferences.heroTrailerEnabled` for tests/DI; when
  /// null the value is read from [playbackPreferencesStore] (or the platform
  /// default when no store is wired).
  final bool? heroTrailerEnabled;

  /// Test/DI hook replacing the production `/catalog/videos` →
  /// `/streams/resolve` hero trailer lookup.
  final HeroTrailerResolver? heroTrailerResolver;

  /// Test/DI hook replacing the production `MediaKitBackend(video: true)`
  /// factory of the muted hero trailer preview.
  final PlaybackBackendFactory? heroTrailerBackendFactory;

  /// Overrides the TV / low-power build decision for tests; when null the
  /// build variant decides ([AppConfig.isTvVariant]).
  final bool? isTvOverride;

  /// Built-in VPN controller: while connected on desktop its sidecar proxy is
  /// propagated to active players and new playback sessions.
  final VpnController? vpnController;

  /// Optional clock override used for the time-of-day greeting (tests/DI).
  final DateTime Function()? clock;

  /// Shared TV/10-foot preferences (home row order/visibility); when omitted
  /// the screen uses an in-memory default controller.
  final TvPreferencesController? tvPreferences;
  final CatalogController? catalogController;
  final LocalizationController? localizationController;
  final LibraryRepository? library;
  final DownloadManager? downloads;
  final ProfileController? profiles;
  final VaultController? vault;
  final LocalizationClipCache? clipCache;

  /// Test/override hook: builds the playback controller used by the player.
  final PlayerController Function()? playerControllerBuilder;

  /// Shell navigation hooks. When omitted the screen pushes the corresponding
  /// full-screen route itself (Search, Schedule, Library, IPTV, Localization).
  /// Opens the search tab/screen; when a recent search chip is tapped the
  /// query is passed so the shell can start searching immediately.
  final void Function([String? query])? onOpenSearch;
  final VoidCallback? onOpenSchedule;
  final VoidCallback? onOpenLibrary;
  final VoidCallback? onOpenIptv;
  final VoidCallback? onOpenLocalization;

  /// Shared playback opener; when omitted the screen creates and owns one.
  final PlayerOpener? playerOpener;

  /// App-wide mini-player controller (playback continuity owned by AppShell).
  final MiniPlayerController? miniPlayer;

  /// Smart auto-download service for series episodes.
  final SmartDownloadService? smartDownloads;

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> with WidgetsBindingObserver {
  List<WatchProgressData> _continueWatching = const [];
  List<Bookmark> _bookmarks = const [];
  List<Bookmark> _watchlist = const [];
  List<String> _searchHistory = const [];
  String _libraryProfile = 'standard';
  int _heroIndex = 0;
  bool _libraryLoading = false;
  IptvController? _iptv;
  int _hiddenVaultTaps = 0;
  Timer? _hiddenVaultTimer;
  TvPreferencesController? _ownedTvPrefs;
  List<MediaCard> _becauseYouWatched = const [];
  bool _becauseYouWatchedLoading = false;
  String _becauseYouWatchedSeedTitle = '';
  int _similarLoadSeq = 0;
  int _libraryLoadSeq = 0;
  bool _lastCatalogConnected = false;
  bool _catalogRebuildScheduled = false;
  int _homeRetries = 0;
  Timer? _homeRetryTimer;
  bool _homeRetryScheduled = false;
  PlayerOpener? _ownOpener;
  bool _heroTrailerPrefEnabled = false;
  int _heroTrailerPrefSeq = 0;
  HeroTrailerController? _heroTrailer;

  TvPreferencesController get _tvPrefs =>
      widget.tvPreferences ?? _ownedTvPrefs!;

  PlayerOpener get _opener => widget.playerOpener ?? _ownOpener!;

  /// TV / low-power build decision (override for tests, variant otherwise).
  bool get _isTv => widget.isTvOverride ?? AppConfig.isTvVariant;

  static const _seriesTypes = {'series', 'dorama', 'anime', 'ai_series'};
  static const _kidsCategories = <(String, String)>[
    ('', 'Всё'),
    ('movies', 'Мультфильмы'),
    ('series', 'Сериалы'),
    ('kids', 'Детям'),
  ];

  static const _legacyCategories = <(String, IconData)>[
    ('Фильмы и сериалы', Icons.local_movies_outlined),
    ('Дорамы', Icons.translate_outlined),
    ('ИИ-сериалы', Icons.auto_awesome_outlined),
    ('Детское', Icons.child_care_outlined),
    ('IPTV', Icons.live_tv_outlined),
  ];

  static const _categories = <(String, String)>[
    ('', 'Все'),
    ('movies', 'Фильмы'),
    ('series', 'Сериалы'),
    ('doramas', 'Дорамы'),
    ('ai_series', 'ИИ-сериалы'),
    ('kids', 'Детям'),
    ('concerts', 'Концерты'),
    ('clips', 'Клипы'),
  ];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    widget.catalogController?.addListener(_onCatalogChanged);
    widget.vpnController?.addListener(_onVpnChanged);
    HardwareKeyboard.instance.addHandler(_onHardwareKey);
    _libraryProfile = widget.catalogController?.profileType ?? 'standard';
    _lastCatalogConnected = widget.catalogController?.connected ?? false;
    _buildOwnOpener();
    _bindTvPreferences();
    unawaited(_loadHeroTrailerPref(notify: false));
    unawaited(_reloadLibrary());
  }

  /// Creates the internal [PlayerOpener] used when the shell does not inject
  /// one. Keeps already active player controllers across rebuilds so VPN
  /// proxy updates still reach them.
  void _buildOwnOpener() {
    if (widget.playerOpener != null) {
      _ownOpener = null;
      return;
    }
    final previousActive =
        _ownOpener?.activePlayers.toSet() ?? const <PlayerController>{};
    final opener = PlayerOpener(
      catalog: widget.catalogController,
      localization: widget.localizationController,
      library: widget.library,
      playbackPreferencesStore: widget.playbackPreferencesStore,
      vpnController: widget.vpnController,
      clipCache: widget.clipCache,
      controllerFactory: widget.playerControllerBuilder,
      onMessage: _showSnack,
      miniPlayer: widget.miniPlayer,
    );
    opener.activePlayers.addAll(previousActive);
    _ownOpener = opener;
  }

  /// Pushes the current VPN proxy URL to every live player controller when
  /// the VPN connects/disconnects or changes state.
  void _onVpnChanged() {
    _opener.applyVpnProxy(widget.vpnController?.proxyUrl);
  }

  void _bindTvPreferences() {
    widget.tvPreferences?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.dispose();
    _ownedTvPrefs = null;
    final injected = widget.tvPreferences;
    if (injected != null) {
      injected.addListener(_onTvPrefsChanged);
      return;
    }
    final owned = TvPreferencesController(store: MemoryTvPreferencesStore());
    unawaited(owned.init());
    owned.addListener(_onTvPrefsChanged);
    _ownedTvPrefs = owned;
  }

  void _onTvPrefsChanged() {
    if (mounted) setState(() {});
  }

  /// Loads `PlaybackPreferences.heroTrailerEnabled` without blocking Home.
  ///
  /// The initial value stays `false` until the store answers: an explicit
  /// preference off must never be raced by a trailer starting on the first
  /// frame. TV / low-power builds never start a trailer regardless of the
  /// stored value (hard gate in [_syncHeroTrailer]).
  Future<void> _loadHeroTrailerPref({bool notify = true}) async {
    final override = widget.heroTrailerEnabled;
    if (override != null) {
      _applyHeroTrailerPref(override, notify: notify);
      return;
    }
    final store = widget.playbackPreferencesStore;
    if (store == null) {
      _applyHeroTrailerPref(
        PlaybackPreferences.defaultHeroTrailerEnabled(tvVariant: _isTv),
        notify: notify,
      );
      return;
    }
    final seq = ++_heroTrailerPrefSeq;
    bool enabled;
    try {
      final prefs = await store.load();
      enabled = prefs.heroTrailerEnabled;
    } catch (_) {
      enabled = PlaybackPreferences.defaultHeroTrailerEnabled(tvVariant: _isTv);
    }
    if (!mounted || seq != _heroTrailerPrefSeq) return;
    if (widget.heroTrailerEnabled != null) return;
    _applyHeroTrailerPref(enabled, notify: true);
  }

  void _applyHeroTrailerPref(bool enabled, {bool notify = true}) {
    final changed = _heroTrailerPrefEnabled != enabled;
    _heroTrailerPrefEnabled = enabled;
    _syncHeroTrailer();
    if (notify && changed && mounted) setState(() {});
  }

  /// Creates or disposes the hero trailer controller following the preference,
  /// connection state, profile and TV economy gates.
  void _syncHeroTrailer() {
    final catalog = widget.catalogController;
    final allowed =
        !_isTv &&
        !OmniTheme.lowPower() &&
        _heroTrailerPrefEnabled &&
        catalog != null &&
        catalog.connected &&
        catalog.profileType != 'kids' &&
        !_kidsMode;
    final existing = _heroTrailer;
    if (!allowed) {
      if (existing != null) {
        _heroTrailer = null;
        existing.dispose();
      }
      return;
    }
    if (existing != null) return;
    _heroTrailer = HeroTrailerController(
      resolveTrailer: widget.heroTrailerResolver ?? _resolveHeroTrailerForCard,
      createBackend:
          widget.heroTrailerBackendFactory ?? _createHeroTrailerBackend,
    );
  }

  Future<HeroTrailerData?> _resolveHeroTrailerForCard(MediaCard card) {
    final catalog = widget.catalogController;
    final localization = widget.localizationController;
    if (catalog == null || localization == null) {
      return Future<HeroTrailerData?>.value();
    }
    return resolveCatalogHeroTrailer(
      catalog: catalog,
      settings: localization.settings,
      card: card,
    );
  }

  PlaybackBackend _createHeroTrailerBackend() => MediaKitBackend(video: true);

  void _disposeHeroTrailer() {
    final existing = _heroTrailer;
    _heroTrailer = null;
    existing?.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    switch (state) {
      case AppLifecycleState.resumed:
        unawaited(_heroTrailer?.resume() ?? Future<void>.value());
        unawaited(_loadHeroTrailerPref());
      case AppLifecycleState.inactive:
      case AppLifecycleState.hidden:
      case AppLifecycleState.paused:
      case AppLifecycleState.detached:
        unawaited(_heroTrailer?.pause() ?? Future<void>.value());
    }
  }

  @override
  void didUpdateWidget(covariant HomeScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    final heroTrailerConfigChanged =
        oldWidget.heroTrailerEnabled != widget.heroTrailerEnabled ||
        oldWidget.heroTrailerResolver != widget.heroTrailerResolver ||
        oldWidget.heroTrailerBackendFactory !=
            widget.heroTrailerBackendFactory ||
        oldWidget.isTvOverride != widget.isTvOverride ||
        oldWidget.catalogController != widget.catalogController ||
        oldWidget.localizationController != widget.localizationController ||
        oldWidget.playbackPreferencesStore != widget.playbackPreferencesStore ||
        oldWidget.profiles != widget.profiles;
    if (heroTrailerConfigChanged) {
      _disposeHeroTrailer();
      _heroTrailerPrefSeq++;
      unawaited(_loadHeroTrailerPref(notify: false));
    } else if (widget.playbackPreferencesStore != null &&
        widget.heroTrailerEnabled == null) {
      // AppShell rebuilds the tab widgets when switching tabs: re-reading the
      // store picks up a hero trailer switch changed in Settings without an
      // app restart (asynchronously, outside this build pass).
      unawaited(_loadHeroTrailerPref(notify: false));
    }
    if (oldWidget.catalogController != widget.catalogController) {
      oldWidget.catalogController?.removeListener(_onCatalogChanged);
      widget.catalogController?.addListener(_onCatalogChanged);
      _libraryProfile = widget.catalogController?.profileType ?? 'standard';
      _lastCatalogConnected = widget.catalogController?.connected ?? false;
      _resetBecauseYouWatched();
      unawaited(_reloadLibrary());
    }
    if (oldWidget.library != widget.library) {
      unawaited(_reloadLibrary());
    }
    if (oldWidget.tvPreferences != widget.tvPreferences) {
      oldWidget.tvPreferences?.removeListener(_onTvPrefsChanged);
      _bindTvPreferences();
    }
    if (oldWidget.vpnController != widget.vpnController) {
      oldWidget.vpnController?.removeListener(_onVpnChanged);
      widget.vpnController?.addListener(_onVpnChanged);
    }
    final openerChanged =
        oldWidget.playerOpener != widget.playerOpener ||
        oldWidget.catalogController != widget.catalogController ||
        oldWidget.localizationController != widget.localizationController ||
        oldWidget.library != widget.library ||
        oldWidget.playbackPreferencesStore != widget.playbackPreferencesStore ||
        oldWidget.clipCache != widget.clipCache ||
        oldWidget.miniPlayer != widget.miniPlayer ||
        oldWidget.playerControllerBuilder != widget.playerControllerBuilder;
    if (openerChanged) {
      _buildOwnOpener();
    }
    if (openerChanged || oldWidget.vpnController != widget.vpnController) {
      _onVpnChanged();
    }
  }

  @override
  void dispose() {
    _similarLoadSeq++;
    _homeRetryTimer?.cancel();
    _homeRetryTimer = null;
    _heroTrailerPrefSeq++;
    WidgetsBinding.instance.removeObserver(this);
    HardwareKeyboard.instance.removeHandler(_onHardwareKey);
    widget.catalogController?.removeListener(_onCatalogChanged);
    widget.vpnController?.removeListener(_onVpnChanged);
    widget.tvPreferences?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.dispose();
    _disposeHeroTrailer();
    _hiddenVaultTimer?.cancel();
    _iptv?.dispose();
    super.dispose();
  }

  bool get _kidsMode =>
      (widget.profiles?.isKids ?? false) ||
      widget.catalogController?.profileType == 'kids';

  Future<void> _enterKids() async {
    final profiles = widget.profiles;
    final catalog = widget.catalogController;
    if (profiles == null) {
      await catalog?.setProfile('kids');
      return;
    }
    if (!profiles.pinConfigured) {
      final saved = await showSetPinDialog(context, profiles);
      if (!saved || !mounted) return;
    }
    final error = await profiles.enterKids();
    if (!mounted) return;
    if (error != null) {
      _showSnack(error);
    }
  }

  Future<void> _exitKids() async {
    final profiles = widget.profiles;
    if (profiles == null) return;
    final ok = await showExitKidsDialog(context, profiles);
    if (!mounted) return;
    if (ok) {
      _showSnack('Выход из детского профиля выполнен');
    }
  }

  /// Hidden Vault gesture: five taps within three seconds on the brand title.
  /// Kids profile ignores the gesture completely.
  void _registerHiddenTitleTap() {
    final profiles = widget.profiles;
    if (_kidsMode || (profiles != null && profiles.isKids)) return;
    _hiddenVaultTimer?.cancel();
    _hiddenVaultTaps++;
    _hiddenVaultTimer = Timer(const Duration(seconds: 3), () {
      _hiddenVaultTaps = 0;
    });
    if (_hiddenVaultTaps >= 5) {
      _hiddenVaultTaps = 0;
      _hiddenVaultTimer?.cancel();
      unawaited(_openVault());
    }
  }

  Future<void> _openVault() async {
    final vault = widget.vault;
    final profiles = widget.profiles;
    if (vault == null) return;
    if (_kidsMode || (profiles != null && profiles.isKids)) return;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (vaultContext) => VaultScreen(
          controller: vault,
          onPlay: (request) async {
            Navigator.of(vaultContext).pop();
            await _openPlayer(request);
          },
        ),
      ),
    );
  }

  void _onCatalogChanged() {
    final catalog = widget.catalogController;
    final profile = catalog?.profileType ?? 'standard';
    final connected = catalog?.connected ?? false;
    final connectionChanged = _lastCatalogConnected != connected;
    _lastCatalogConnected = connected;
    if (profile != _libraryProfile) {
      _libraryProfile = profile;
      unawaited(_reloadLibrary());
      unawaited(widget.downloads?.setProfile(profile) ?? Future<void>.value());
    } else if (connectionChanged) {
      if (connected) {
        unawaited(_reloadLibrary());
      } else {
        _resetBecauseYouWatched();
      }
    }
    _syncHeroTrailer();
    _scheduleHomeRetryIfEmpty(catalog);
    _requestCatalogRebuild();
  }

  /// A cold embedded Hub on a slow TV sometimes answers the very first
  /// `/catalog/home` with an empty shelf list (providers did not finish within
  /// the 4.5 s budget). Retry automatically a couple of times instead of
  /// leaving the user on "Витрины пока пусты".
  void _scheduleHomeRetryIfEmpty(CatalogController? catalog) {
    final empty =
        catalog != null &&
        catalog.connected &&
        !catalog.loading &&
        catalog.shelves.isEmpty &&
        catalog.error == null;
    if (!empty) {
      _homeRetries = 0;
      _homeRetryTimer?.cancel();
      _homeRetryTimer = null;
      _homeRetryScheduled = false;
      return;
    }
    if (!mounted || _homeRetryScheduled || _homeRetries >= 2) return;
    _homeRetryScheduled = true;
    _homeRetryTimer = Timer(const Duration(seconds: 3), () {
      _homeRetryScheduled = false;
      _homeRetryTimer = null;
      if (!mounted) return;
      final controller = widget.catalogController;
      if (controller == null) return;
      if (controller.loading ||
          controller.shelves.isNotEmpty ||
          controller.error != null) {
        return;
      }
      _homeRetries++;
      unawaited(controller.loadHome());
    });
  }

  /// Rebuilds the screen after a [CatalogController] notification. When the
  /// notification arrives while the framework is building (e.g. a route
  /// mounted on top of Home starts resolving its card), the rebuild is
  /// deferred to the end of the frame instead of marking a listening widget
  /// dirty mid-build.
  void _requestCatalogRebuild() {
    if (!mounted) return;
    if (WidgetsBinding.instance.schedulerPhase ==
        SchedulerPhase.persistentCallbacks) {
      if (_catalogRebuildScheduled) return;
      _catalogRebuildScheduled = true;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        _catalogRebuildScheduled = false;
        if (mounted) setState(() {});
      });
      return;
    }
    setState(() {});
  }

  /// Drops the "Потому что вы смотрели" shelf and invalidates in-flight loads.
  void _resetBecauseYouWatched() {
    _similarLoadSeq++;
    if (_becauseYouWatched.isEmpty &&
        !_becauseYouWatchedLoading &&
        _becauseYouWatchedSeedTitle.isEmpty) {
      return;
    }
    if (!mounted) {
      _becauseYouWatched = const [];
      _becauseYouWatchedLoading = false;
      _becauseYouWatchedSeedTitle = '';
      return;
    }
    setState(() {
      _becauseYouWatched = const [];
      _becauseYouWatchedLoading = false;
      _becauseYouWatchedSeedTitle = '';
    });
  }

  Future<void> _reloadLibrary() async {
    final library = widget.library;
    final catalog = widget.catalogController;
    final profile = catalog?.profileType ?? _libraryProfile;
    _libraryProfile = profile;
    _lastCatalogConnected = catalog?.connected ?? _lastCatalogConnected;
    final seq = ++_libraryLoadSeq;
    if (library == null) {
      _resetBecauseYouWatched();
      return;
    }
    _similarLoadSeq++;
    if (mounted) {
      setState(() {
        _libraryLoading = true;
        // Never keep rows of a previous profile (e.g. standard) visible while
        // the new profile loads or if its query fails.
        _continueWatching = const [];
        _bookmarks = const [];
        _watchlist = const [];
        _searchHistory = const [];
        _becauseYouWatched = const [];
        _becauseYouWatchedLoading = false;
        _becauseYouWatchedSeedTitle = '';
      });
    }
    try {
      final progress = await library.recentProgress(
        profile,
        limit: 12,
        minPositionMs: 5000,
      );
      final bookmarks = await library.listBookmarks(
        profile,
        limit: 24,
        listType: LibraryRepository.listFavorite,
      );
      final watchlist = await library.listBookmarks(
        profile,
        limit: 24,
        listType: LibraryRepository.listWatchlist,
      );
      final searches = await library.recentSearches(profile, limit: 8);
      if (!mounted || seq != _libraryLoadSeq) return;
      if (profile != _libraryProfile) return;
      setState(() {
        _continueWatching = progress;
        _bookmarks = bookmarks;
        _watchlist = watchlist;
        _searchHistory = searches;
        _libraryLoading = false;
      });
      if (progress.isNotEmpty) {
        await _loadBecauseYouWatched(progress.first, profile);
      }
    } catch (_) {
      if (mounted && seq == _libraryLoadSeq) {
        setState(() => _libraryLoading = false);
      }
    }
  }

  /// Loads "Потому что вы смотрели" for the most recently watched title.
  ///
  /// Runs only in the standard profile with an active Hub connection; stale
  /// responses are dropped via [_similarLoadSeq] and profile checks.
  Future<void> _loadBecauseYouWatched(
    WatchProgressData seed,
    String profile,
  ) async {
    final catalog = widget.catalogController;
    final seq = ++_similarLoadSeq;
    if (catalog == null ||
        !catalog.connected ||
        profile != 'standard' ||
        catalog.profileType != 'standard' ||
        _kidsMode) {
      if (!mounted) return;
      setState(() {
        _becauseYouWatched = const [];
        _becauseYouWatchedLoading = false;
        _becauseYouWatchedSeedTitle = '';
      });
      return;
    }
    final seedCard = _cardFromProgress(seed);
    if (!mounted) return;
    setState(() {
      _becauseYouWatched = const [];
      _becauseYouWatchedLoading = true;
      _becauseYouWatchedSeedTitle = seed.title;
    });
    final items = await catalog.similarFor(seedCard, limit: 12);
    if (!mounted || seq != _similarLoadSeq) return;
    if (!catalog.connected || catalog.profileType != 'standard' || _kidsMode) {
      setState(() {
        _becauseYouWatched = const [];
        _becauseYouWatchedLoading = false;
        _becauseYouWatchedSeedTitle = '';
      });
      return;
    }
    // Never duplicate titles already shown in "Продолжить просмотр" or the
    // seed card itself.
    final seen = <String>{seedCard.id};
    for (final entry in _continueWatching) {
      if (entry.mediaId.isNotEmpty) seen.add(entry.mediaId);
    }
    final filtered = items
        .where((card) => card.id.isNotEmpty && seen.add(card.id))
        .toList(growable: false);
    setState(() {
      if (filtered.isEmpty) {
        _becauseYouWatched = const [];
        _becauseYouWatchedLoading = false;
        _becauseYouWatchedSeedTitle = '';
      } else {
        _becauseYouWatched = filtered;
        _becauseYouWatchedLoading = false;
        _becauseYouWatchedSeedTitle = seed.title;
      }
    });
  }

  Future<void> _clearSearchHistory(String profile) async {
    final library = widget.library;
    if (library == null) return;
    try {
      await library.clearSearchHistory(profile);
    } catch (_) {
      // Clearing the convenience history must never break the home screen.
    }
    if (!mounted) return;
    setState(() => _searchHistory = const []);
  }

  Future<void> _openLibrary() async {
    final onOpenLibrary = widget.onOpenLibrary;
    if (onOpenLibrary != null) {
      onOpenLibrary();
      return;
    }
    final library = widget.library;
    if (library == null) return;
    final profile = widget.catalogController?.profileType ?? _libraryProfile;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => LibraryScreen(
          library: library,
          profileType: profile,
          playbackPreferencesStore: widget.playbackPreferencesStore,
          onOpenCard: (card, season, episode) =>
              _openCard(card, season: season, episode: episode),
        ),
      ),
    );
    if (mounted) await _reloadLibrary();
  }

  Future<void> _openHomeRowsSettings() async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (_) => _HomeRowsSheet(controller: _tvPrefs),
    );
  }

  void _openBrowse(String title, List<MediaCard> items) {
    Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => CatalogBrowseScreen(
          title: title,
          items: items,
          largeCards: _kidsMode || AppConfig.isTvVariant,
          onOpenCard: (card) => unawaited(_openCard(card)),
        ),
      ),
    );
  }

  Future<void> _refreshAll() async {
    final catalog = widget.catalogController;
    if (catalog != null) await catalog.loadHome();
    await _reloadLibrary();
  }

  MediaCard _cardFromProgress(WatchProgressData entry) {
    return MediaCard(
      id: entry.mediaId,
      mediaType: entry.mediaType,
      category: entry.category,
      title: entry.title,
      posterUrl: entry.posterUrl,
      imdbId: entry.imdbId,
    );
  }

  MediaCard _cardFromBookmark(Bookmark entry) {
    return MediaCard(
      id: entry.mediaId,
      mediaType: entry.mediaType,
      category: entry.category,
      title: entry.title,
      posterUrl: entry.posterUrl,
      imdbId: entry.imdbId,
      year: entry.year,
    );
  }

  void _openLocalization(MediaCard? card) {
    final onOpenLocalization = widget.onOpenLocalization;
    if (card == null && onOpenLocalization != null) {
      onOpenLocalization();
      return;
    }
    final loc = widget.localizationController;
    if (loc == null) {
      widget.onOpenSettings();
      return;
    }
    Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => LocalizationScreen(
          controller: loc,
          initialImdbId: card?.localizationImdbId ?? '',
          initialTitle: card?.title ?? '',
          initialYear: (card != null && card.year > 0) ? '${card.year}' : '',
        ),
      ),
    );
  }

  /// Opens the full media detail screen and refreshes the library rows after
  /// it closes (progress/bookmarks may have changed).
  Future<void> _openCard(
    MediaCard card, {
    int season = 0,
    int episode = 0,
  }) async {
    final controller = widget.catalogController;
    if (controller == null) return;
    var initialSeason = season;
    var initialEpisode = episode;
    if (_seriesTypes.contains(card.mediaType)) {
      if (initialSeason <= 0) initialSeason = 1;
      if (initialEpisode <= 0) initialEpisode = 1;
    }
    await openMediaDetail(
      context,
      card: card,
      catalog: controller,
      library: widget.library,
      localization: widget.localizationController,
      downloads: widget.downloads,
      profiles: widget.profiles,
      playerOpener: _opener,
      smartDownloads: widget.smartDownloads,
      translationPreferences: widget.translationPreferencesStore,
      season: initialSeason,
      episode: initialEpisode,
    );
    if (mounted) await _reloadLibrary();
  }

  Future<void> _openSearch({String initialQuery = ''}) async {
    final onOpenSearch = widget.onOpenSearch;
    if (onOpenSearch != null) {
      final query = initialQuery.trim();
      onOpenSearch(query.isEmpty ? null : query);
      return;
    }
    final catalog = widget.catalogController;
    if (catalog == null) return;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        // SearchScreen is designed as an embedded tab (AppShell provides the
        // Scaffold); when opened directly from Home it needs its own page
        // chrome so Material widgets and the back button work.
        builder: (_) => Scaffold(
          appBar: AppBar(title: const Text('Поиск')),
          body: SearchScreen(
            catalog: catalog,
            localization: widget.localizationController,
            library: widget.library,
            downloads: widget.downloads,
            profiles: widget.profiles,
            playerOpener: _opener,
            smartDownloads: widget.smartDownloads,
            initialQuery: initialQuery,
            autofocus: true,
          ),
        ),
      ),
    );
    if (mounted) await _reloadLibrary();
  }

  void _openSchedule() {
    final onOpenSchedule = widget.onOpenSchedule;
    if (onOpenSchedule != null) {
      onOpenSchedule();
      return;
    }
    final catalog = widget.catalogController;
    if (catalog == null) return;
    Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => ScheduleScreen(
          catalog: catalog,
          localization: widget.localizationController,
          library: widget.library,
          downloads: widget.downloads,
          profiles: widget.profiles,
          playerOpener: _opener,
          smartDownloads: widget.smartDownloads,
        ),
      ),
    );
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  IptvController? _ensureIptv() {
    final catalog = widget.catalogController;
    final loc = widget.localizationController;
    if (catalog == null || loc == null) return null;
    return _iptv ??= IptvController(
      api: IptvApi(client: loc.api.client),
      hub: loc,
      prefsStore: SharedIptvPrefsStore(),
    );
  }

  Future<void> _openIptv() async {
    final onOpenIptv = widget.onOpenIptv;
    if (onOpenIptv != null) {
      onOpenIptv();
      return;
    }
    final controller = _ensureIptv();
    if (controller == null) {
      _showSnack('IPTV недоступен: не настроены Hub или локальные настройки');
      return;
    }
    if (controller.initialized) {
      unawaited(controller.load());
    } else {
      unawaited(controller.init());
    }
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => IptvScreen(
          controller: controller,
          onPlay: (request) => _openPlayer(request),
        ),
      ),
    );
  }

  Future<void> _openDownloads() async {
    final manager = widget.downloads;
    if (manager == null) return;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => DownloadsScreen(
          manager: manager,
          onPlayLocal: (task) => unawaited(_playDownloaded(task)),
        ),
      ),
    );
  }

  Future<void> _playDownloaded(DownloadTask task) async {
    if (!mounted) return;
    await _opener.openLocalFile(
      context,
      card: MediaCard(
        id: task.mediaId,
        mediaType: 'local',
        category: 'downloads',
        title: task.title,
        posterUrl: task.posterUrl,
      ),
      filePath: task.filePath,
      profileType: widget.catalogController?.profileType ?? _libraryProfile,
      saveHistory: false,
    );
  }

  Future<void> _openPlayer(PlaybackRequest request) async {
    if (!mounted) return;
    await _opener.open(context, request);
    if (mounted) await _reloadLibrary();
  }

  /// Global Ctrl/Cmd+K shortcut: opens search even when no descendant holds
  /// focus (the root of the screen never takes focus itself, so D-Pad focus
  /// always lands on a visible action).
  bool _onHardwareKey(KeyEvent event) {
    if (event is KeyDownEvent &&
        (HardwareKeyboard.instance.isControlPressed ||
            HardwareKeyboard.instance.isMetaPressed) &&
        event.logicalKey == LogicalKeyboardKey.keyK) {
      unawaited(_openSearch());
      return true;
    }
    return false;
  }

  @override
  Widget build(BuildContext context) {
    final catalog = widget.catalogController;
    if (catalog == null) return _buildLegacy(context);
    return FocusTraversalGroup(
      policy: ReadingOrderTraversalPolicy(),
      child: _buildCatalog(context, catalog),
    );
  }

  Widget _buildCatalog(BuildContext context, CatalogController c) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final device = LayoutDetector.detect(
          size: Size(
            width,
            constraints.maxHeight.isFinite ? constraints.maxHeight : 0,
          ),
          isTv: AppConfig.isTvVariant,
        );
        final isTv = device == DeviceType.tv;
        final outerPadding = isTv ? OmniSpacing.xl : OmniSpacing.md;
        final centered = (width - OmniTheme.contentMaxWidth) / 2;
        final horizontal = centered > outerPadding ? centered : outerPadding;
        final stackedHeader = width < OmniBreakpoints.tablet;
        final hero = _buildHero(context, c);
        final rows = c.connected
            ? _buildHomeRows(context, c, device: device)
            : const <Widget>[];
        return OmniAmbientBackground(
          child: RefreshIndicator(
            onRefresh: _refreshAll,
            child: CustomScrollView(
              physics: const AlwaysScrollableScrollPhysics(),
              slivers: [
                SliverPadding(
                  padding: EdgeInsets.fromLTRB(
                    horizontal,
                    isTv ? OmniSpacing.md : OmniSpacing.lg,
                    horizontal,
                    0,
                  ),
                  sliver: SliverToBoxAdapter(
                    child: _buildHeader(
                      context,
                      c,
                      device: device,
                      stacked: stackedHeader,
                    ),
                  ),
                ),
                if (c.connected && hero != null)
                  SliverPadding(
                    padding: EdgeInsets.fromLTRB(
                      horizontal,
                      isTv ? OmniSpacing.md : OmniSpacing.lg,
                      horizontal,
                      0,
                    ),
                    sliver: SliverToBoxAdapter(child: hero),
                  ),
                if (c.connected)
                  SliverPadding(
                    padding: EdgeInsets.fromLTRB(
                      horizontal,
                      isTv ? OmniSpacing.md : OmniSpacing.xl,
                      horizontal,
                      OmniSpacing.xxl,
                    ),
                    sliver: SliverToBoxAdapter(
                      child: FocusTraversalGroup(
                        policy: ReadingOrderTraversalPolicy(),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: rows,
                        ),
                      ),
                    ),
                  )
                else
                  const SliverToBoxAdapter(
                    child: SizedBox(height: OmniSpacing.xxl),
                  ),
              ],
            ),
          ),
        );
      },
    );
  }

  // --------------------------------------------------------------------------
  // Header ("OmniCinema Aurora"): brand, greeting, actions, profile/category.
  // --------------------------------------------------------------------------

  Widget _buildHeader(
    BuildContext context,
    CatalogController c, {
    required DeviceType device,
    required bool stacked,
  }) {
    final isTv = device == DeviceType.tv;
    final brand = _buildBrandRow(context, isTv: isTv);
    final greeting = _buildGreetingBlock(context, c, isTv: isTv);
    final actions = _buildHeaderActions(context, c, stacked: stacked);
    final children = <Widget>[];
    if (stacked) {
      children
        ..add(brand)
        ..add(const SizedBox(height: OmniSpacing.sm))
        ..add(greeting)
        ..add(const SizedBox(height: OmniSpacing.md))
        ..add(actions);
    } else {
      children.add(
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  brand,
                  const SizedBox(height: OmniSpacing.sm),
                  greeting,
                ],
              ),
            ),
            const SizedBox(width: OmniSpacing.xl),
            SizedBox(width: 460, child: actions),
          ],
        ),
      );
    }
    children
      ..add(const SizedBox(height: OmniSpacing.md))
      ..add(_buildProfileAndCategoryChips(context, c));
    // Recent queries duplicate the Search tab; on TV they only push the hero
    // banner and shelves below the fold.
    if (c.connected && _searchHistory.isNotEmpty && !isTv) {
      children.add(_buildRecentSearches(context, c));
    }
    if (!c.connected) {
      children
        ..add(const SizedBox(height: OmniSpacing.lg))
        ..add(_connectCard(context));
    }
    if (c.connected && c.error != null) {
      children
        ..add(const SizedBox(height: OmniSpacing.sm))
        ..add(
          OmniErrorBanner(
            message: c.error!,
            title: 'Не удалось загрузить каталог',
            onRetry: () => unawaited(c.loadHome()),
          ),
        );
    }
    if (c.connected && (c.loading || c.searching)) {
      children
        ..add(const SizedBox(height: OmniSpacing.sm))
        ..add(
          ClipRRect(
            borderRadius: BorderRadius.circular(OmniRadii.pill),
            child: const LinearProgressIndicator(minHeight: 2),
          ),
        );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: children,
    );
  }

  Widget _buildBrandRow(BuildContext context, {required bool isTv}) {
    final theme = Theme.of(context);
    return Row(
      children: [
        if (_kidsMode)
          Container(
            padding: const EdgeInsets.all(8),
            decoration: BoxDecoration(
              color: theme.colorScheme.primaryContainer.withValues(alpha: 0.7),
              borderRadius: BorderRadius.circular(OmniRadii.chip),
            ),
            child: Icon(
              Icons.child_care,
              color: theme.colorScheme.onPrimaryContainer,
              size: 24,
            ),
          )
        else
          OmniBrandMark(size: isTv ? 44 : 36),
        const SizedBox(width: 10),
        Expanded(
          child: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: _registerHiddenTitleTap,
            child: Text(
              _kidsMode ? 'Детский режим' : 'OmniCinema',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style:
                  (isTv
                          ? theme.textTheme.headlineMedium
                          : theme.textTheme.headlineSmall)
                      ?.copyWith(fontWeight: FontWeight.w800),
            ),
          ),
        ),
        if (_kidsMode && widget.profiles != null)
          IconButton.filledTonal(
            tooltip: 'Выйти из детского режима',
            onPressed: () => unawaited(_exitKids()),
            icon: const Icon(Icons.lock_outline),
          ),
      ],
    );
  }

  Widget _buildGreetingBlock(
    BuildContext context,
    CatalogController c, {
    required bool isTv,
  }) {
    final theme = Theme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          _homeGreeting(),
          key: const ValueKey('home-greeting'),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style:
              (isTv
                      ? theme.textTheme.headlineSmall
                      : theme.textTheme.titleLarge)
                  ?.copyWith(
                    fontWeight: FontWeight.w800,
                    color: theme.colorScheme.primary,
                  ),
        ),
        const SizedBox(height: 2),
        Text(
          _kidsMode
              ? 'Только безопасный контент для детей.'
              : 'Каталог, поиск, источники и плеер — всё в одном приложении.',
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
          style: theme.textTheme.bodySmall?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        if (c.connected) ...[
          const SizedBox(height: 6),
          _buildCatalogStats(context, c),
        ],
      ],
    );
  }

  Widget _buildHeaderActions(
    BuildContext context,
    CatalogController c, {
    required bool stacked,
  }) {
    final searchButton = _SearchPillButton(
      fullWidth: stacked,
      showShortcutHint: !stacked,
      onPressed: () => unawaited(_openSearch()),
    );
    final actions = <Widget>[
      IconButton.filledTonal(
        key: const ValueKey('home-schedule-button'),
        tooltip: 'Расписание',
        onPressed: _openSchedule,
        icon: const Icon(Icons.calendar_month_outlined),
      ),
      if (!_kidsMode) ...[
        if (widget.library != null || widget.onOpenLibrary != null)
          IconButton.filledTonal(
            key: const ValueKey('open-library-button'),
            tooltip: 'Моя библиотека',
            onPressed: () => unawaited(_openLibrary()),
            icon: const Icon(Icons.collections_bookmark_outlined),
          ),
        IconButton.filledTonal(
          key: const ValueKey('home-customize-rows-button'),
          tooltip: 'Настроить ряды',
          onPressed: () => unawaited(_openHomeRowsSettings()),
          icon: const Icon(Icons.tune),
        ),
        if (widget.downloads != null)
          IconButton.filledTonal(
            key: const ValueKey('home-downloads-button'),
            tooltip: 'Офлайн-загрузки',
            onPressed: () => unawaited(_openDownloads()),
            icon: const Icon(Icons.download_outlined),
          ),
        if (widget.onOpenIptv != null ||
            (widget.catalogController != null &&
                widget.localizationController != null))
          IconButton.filledTonal(
            key: const ValueKey('home-iptv-button'),
            tooltip: 'IPTV и EPG',
            onPressed: () => unawaited(_openIptv()),
            icon: const Icon(Icons.live_tv_outlined),
          ),
        if (widget.localizationController != null)
          IconButton.filledTonal(
            key: const ValueKey('home-localization-button'),
            tooltip: 'RU-локализация',
            onPressed: () => _openLocalization(null),
            icon: const Icon(Icons.translate),
          ),
      ],
    ];
    if (stacked) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          searchButton,
          const SizedBox(height: OmniSpacing.xs),
          Wrap(
            spacing: OmniSpacing.xs,
            runSpacing: OmniSpacing.xs,
            children: actions,
          ),
        ],
      );
    }
    return Wrap(
      alignment: WrapAlignment.end,
      crossAxisAlignment: WrapCrossAlignment.center,
      spacing: OmniSpacing.xs,
      runSpacing: OmniSpacing.xs,
      children: [
        SizedBox(width: 260, child: searchButton),
        ...actions,
      ],
    );
  }

  Widget _buildProfileAndCategoryChips(
    BuildContext context,
    CatalogController c,
  ) {
    final isTv = AppConfig.isTvVariant;
    Widget chip(String label, bool selected, VoidCallback onSelected) {
      return ChoiceChip(
        label: Text(label),
        selected: selected,
        onSelected: (_) => onSelected(),
        // Compact TV chips: keep all categories available but fit the header
        // into a single/second row on a 720p screen.
        materialTapTargetSize: isTv
            ? MaterialTapTargetSize.shrinkWrap
            : MaterialTapTargetSize.padded,
        visualDensity: isTv ? VisualDensity.compact : null,
      );
    }

    if (_kidsMode) {
      return Wrap(
        spacing: 8,
        runSpacing: 6,
        children: [
          for (final item in _kidsCategories)
            chip(
              item.$2,
              c.category == item.$1,
              () => unawaited(c.setCategory(item.$1)),
            ),
        ],
      );
    }
    final profileChips = <Widget>[
      chip('Стандарт', c.profileType == 'standard', () {
        if (widget.profiles == null) unawaited(c.setProfile('standard'));
      }),
      chip(
        'Детский профиль',
        c.profileType == 'kids',
        () => unawaited(_enterKids()),
      ),
    ];
    final categoryChips = <Widget>[
      for (final item in _categories)
        chip(
          item.$2,
          c.category == item.$1,
          () => unawaited(c.setCategory(item.$1)),
        ),
    ];
    if (isTv) {
      // One compact wrap on TV (profiles + categories) instead of two blocks.
      return Wrap(
        spacing: 6,
        runSpacing: 4,
        children: [...profileChips, ...categoryChips],
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(spacing: 8, runSpacing: 6, children: profileChips),
        const SizedBox(height: 8),
        Wrap(spacing: 8, runSpacing: 6, children: categoryChips),
      ],
    );
  }

  Widget _buildRecentSearches(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: OmniSpacing.sm),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  'Недавние запросы',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
              ),
              TextButton(
                onPressed: () => unawaited(_clearSearchHistory(c.profileType)),
                child: const Text('Очистить'),
              ),
            ],
          ),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
              for (final item in _searchHistory)
                ActionChip(
                  avatar: const Icon(Icons.history, size: 16),
                  label: Text(
                    item,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  onPressed: () => unawaited(_openSearch(initialQuery: item)),
                ),
            ],
          ),
        ],
      ),
    );
  }

  /// Time-of-day greeting (Russian) shown in the home header.
  String _homeGreeting() {
    final now = (widget.clock ?? DateTime.now)();
    final hour = now.hour;
    if (hour >= 5 && hour < 12) return 'Доброе утро!';
    if (hour >= 12 && hour < 18) return 'Добрый день!';
    if (hour >= 18 && hour < 23) return 'Добрый вечер!';
    return 'Доброй ночи!';
  }

  /// Compact catalog statistics line under the header ("В каталоге: N …").
  Widget _buildCatalogStats(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    final ids = <String>{};
    for (final shelf in c.shelves) {
      for (final card in shelf.items) {
        if (card.id.isNotEmpty) ids.add(card.id);
      }
    }
    final String text;
    if (c.loading && c.shelves.isEmpty) {
      text = 'Загружаем каталог…';
    } else if (ids.isEmpty) {
      text = 'В каталоге пока нет тайтлов';
    } else {
      final titles = ids.length;
      final shelves = c.shelves.length;
      text =
          'В каталоге: $titles ${_pluralRu(titles, 'тайтл', 'тайтла', 'тайтлов')}'
          '${shelves > 1 ? ' • $shelves ${_pluralRu(shelves, 'витрина', 'витрины', 'витрин')}' : ''}';
    }
    return Row(
      key: const ValueKey('home-catalog-stats'),
      children: [
        Icon(
          Icons.auto_awesome_outlined,
          size: 14,
          color: theme.colorScheme.secondary,
        ),
        const SizedBox(width: 5),
        Expanded(
          child: Text(
            text,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.labelMedium?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
        ),
      ],
    );
  }

  Widget _connectCard(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.all(OmniSpacing.lg),
      gradient: LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: <Color>[palette.heroGradientStart, palette.heroGradientEnd],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.hub_outlined, color: theme.colorScheme.primary),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  'Подключите Go Hub',
                  style: theme.textTheme.titleMedium?.copyWith(
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            _kidsMode
                ? 'Попросите родителей подключить Hub в стандартном профиле.'
                : 'Укажите URL и токен Hub (HUB_API_TOKEN) — после этого здесь появятся '
                      'витрины каталога, поиск, потоки и RU-локализация.',
            style: theme.textTheme.bodyMedium?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
          if (!_kidsMode) ...[
            const SizedBox(height: 14),
            OmniPillButton(
              label: 'Настроить Hub',
              icon: Icons.settings_ethernet,
              onPressed: () => _openLocalization(null),
            ),
          ],
        ],
      ),
    );
  }

  // --------------------------------------------------------------------------
  // Hero spotlight.
  // --------------------------------------------------------------------------

  List<MediaCard> _featuredCards(CatalogController c) {
    if (_kidsMode) return const [];
    final seen = <String>{};
    final backdrops = <MediaCard>[];
    final posters = <MediaCard>[];
    for (final shelf in c.shelves) {
      for (final card in shelf.items) {
        if (!card.hasBackdrop && !card.hasPoster) continue;
        if (!seen.add(card.id)) continue;
        if (card.hasBackdrop) {
          backdrops.add(card);
        } else {
          posters.add(card);
        }
      }
    }
    return <MediaCard>[...backdrops, ...posters].take(5).toList();
  }

  // Адаптировано из debrify/lib/features/spotlight_board/ (docs/11_OPEN_SOURCE_DONORS.md §10)
  // Адаптировано из plezy/lib/widgets/tv_spotlight_scaffold.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
  // Единый spotlight-баннер с действиями «Смотреть»/«Подробнее» и закладкой.
  Widget? _buildHero(BuildContext context, CatalogController c) {
    final featured = _featuredCards(c);
    if (featured.isEmpty) return null;
    final index = _heroIndex.clamp(0, featured.length - 1);
    final library = widget.library;
    final isTv = _isTv;
    return KeyedSubtree(
      key: const ValueKey('hero-banner'),
      child: SpotlightHero(
        slides: featured,
        index: index,
        onIndexChanged: (value) {
          if (mounted) setState(() => _heroIndex = value);
        },
        onPlay: _openHeroCard,
        onDetails: _openHeroCard,
        onBookmark: library == null ? null : _toggleHeroBookmark,
        isBookmarked: library == null
            ? null
            : (card) => _bookmarks.any((b) => b.mediaId == card.id),
        // On TV the hero never auto-advances (no timer, no background
        // Ken Burns/fade churn) and the primary action owns the initial focus.
        autoAdvanceEnabled: !isTv,
        autofocusPrimaryAction: isTv,
        tvOptimized: isTv,
        trailer: _heroTrailer,
      ),
    );
  }

  /// Pauses the muted hero trailer while the title detail screen sits on top
  /// of Home and resumes it when the user returns.
  Future<void> _openHeroCard(MediaCard card) async {
    final trailer = _heroTrailer;
    if (trailer != null) await trailer.pause();
    try {
      await _openCard(card);
    } finally {
      if (mounted) await _heroTrailer?.resume();
    }
  }

  Future<void> _toggleHeroBookmark(MediaCard card) async {
    final library = widget.library;
    if (library == null) return;
    try {
      final added = await library.toggleBookmark(
        profileType: widget.catalogController?.profileType ?? _libraryProfile,
        mediaId: card.id,
        title: card.title,
        mediaType: card.mediaType,
        posterUrl: card.posterUrl,
        category: card.category,
        imdbId: card.imdbId,
        year: card.year,
      );
      if (!mounted) return;
      _showSnack(added ? 'Добавлено в избранное' : 'Удалено из избранного');
      await _reloadLibrary();
    } catch (_) {
      if (mounted) _showSnack('Не удалось изменить избранное');
    }
  }

  // --------------------------------------------------------------------------
  // Home rows.
  // --------------------------------------------------------------------------

  static (int, int) _parseEpisodeKey(String key) {
    final match = RegExp(r's(\d+)e(\d+)').firstMatch(key.trim());
    if (match == null) return (0, 0);
    return (
      int.tryParse(match.group(1) ?? '') ?? 0,
      int.tryParse(match.group(2) ?? '') ?? 0,
    );
  }

  /// Builds the home rows in the order/visibility configured by
  /// [TvPreferences] (continue watching, favorites, watch later, catalog
  /// shelves). Empty library rows are skipped; loading shows a skeleton.
  List<Widget> _buildHomeRows(
    BuildContext context,
    CatalogController c, {
    required DeviceType device,
  }) {
    final prefs = _tvPrefs.value;
    final library = widget.library;
    final libraryLoadingAndEmpty =
        library != null &&
        _libraryLoading &&
        _continueWatching.isEmpty &&
        _bookmarks.isEmpty &&
        _watchlist.isEmpty;
    var skeletonShown = false;
    final out = <Widget>[];
    for (final row in prefs.rowOrder) {
      if (!prefs.isRowVisible(row)) continue;
      if (library != null &&
          libraryLoadingAndEmpty &&
          !skeletonShown &&
          row != TvHomeRow.catalogShelves) {
        skeletonShown = true;
        out.add(
          const Padding(
            padding: EdgeInsets.only(bottom: 18),
            child: ShelfSkeleton(count: 4, cardWidth: 132, artworkHeight: 191),
          ),
        );
      }
      switch (row) {
        case TvHomeRow.continueWatching:
          if (library != null && _continueWatching.isNotEmpty) {
            out.add(_buildContinueSection(context, device: device));
            if (_becauseYouWatchedLoading || _becauseYouWatched.isNotEmpty) {
              out.add(_buildBecauseYouWatchedSection(context));
            }
          }
        case TvHomeRow.favorites:
          if (library != null && _bookmarks.isNotEmpty) {
            out.add(
              _buildBookmarkSection(
                context,
                bookmarks: _bookmarks,
                device: device,
              ),
            );
          }
        case TvHomeRow.watchlist:
          if (library != null && _watchlist.isNotEmpty) {
            out.add(
              _buildBookmarkSection(
                context,
                bookmarks: _watchlist,
                device: device,
              ),
            );
          }
        case TvHomeRow.catalogShelves:
          out.add(_buildShelves(context, c, device: device));
      }
    }
    return out;
  }

  // Адаптировано из stremio-web/src/components/ContinueWatchingItem/ContinueWatchingItem.js (docs/11_OPEN_SOURCE_DONORS.md §10)
  // Карточка «Продолжить просмотр» с отклонением (убрать из истории) и
  // переходом к серии.
  Widget _buildContinueSection(
    BuildContext context, {
    required DeviceType device,
  }) {
    final isTv = device == DeviceType.tv;
    final cardWidth = isTv
        ? 400.0
        : (device == DeviceType.desktop ? 360.0 : 320.0);
    final largeCards = _kidsMode || isTv;
    final height = cardWidth / OmniSizes.landscapeAspect;
    return Padding(
      padding: const EdgeInsets.only(bottom: 22),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: 'Продолжить просмотр',
            actionLabel: 'Вся библиотека',
            onAction: () => unawaited(_openLibrary()),
          ),
          const SizedBox(height: 10),
          SizedBox(
            height: height,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
              itemCount: _continueWatching.length,
              separatorBuilder: (_, _) =>
                  const SizedBox(width: OmniTheme.shelfGap),
              itemBuilder: (context, index) {
                final entry = _continueWatching[index];
                return _buildContinueCard(
                  entry,
                  width: cardWidth,
                  largeCards: largeCards,
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildContinueCard(
    WatchProgressData entry, {
    required double width,
    required bool largeCards,
  }) {
    final progress = entry.durationMs > 0
        ? (entry.positionMs / entry.durationMs).clamp(0.0, 1.0)
        : 0.0;
    final remaining = entry.durationMs > entry.positionMs
        ? Duration(milliseconds: entry.durationMs - entry.positionMs)
        : Duration.zero;
    final (season, episode) = _parseEpisodeKey(entry.episodeKey);
    final episodeLabel = season > 0 && episode > 0 ? 'S$season E$episode' : '';
    final subtitle = remaining > Duration.zero
        ? 'осталось ${formatPlaybackTime(remaining)}'
        : 'Продолжить';
    final card = _cardFromProgress(entry);
    return ContinueWatchingCard(
      key: ValueKey('continue-${entry.key}'),
      title: entry.title,
      backdropUrl: '',
      posterUrl: entry.posterUrl,
      progress: progress,
      subtitle: subtitle,
      episodeLabel: episodeLabel,
      width: width,
      largeCards: largeCards,
      removeKey: ValueKey('continue-remove-${entry.key}'),
      onTap: () => unawaited(_openCard(card, season: season, episode: episode)),
      onRemove: () => unawaited(_removeContinueEntry(entry)),
    );
  }

  Future<void> _removeContinueEntry(WatchProgressData entry) async {
    final library = widget.library;
    if (library == null) return;
    final profile = widget.catalogController?.profileType ?? _libraryProfile;
    try {
      await library.clearProgress(
        profile,
        entry.mediaId,
        episodeKey: entry.episodeKey,
      );
    } catch (_) {
      if (mounted) _showSnack('Не удалось убрать из истории');
      return;
    }
    if (mounted) await _reloadLibrary();
  }

  /// "Потому что вы смотрели" rail based on the last continued title.
  ///
  /// Hidden entirely when the Hub returns nothing or fails; while loading a
  /// poster skeleton keeps the layout stable.
  Widget _buildBecauseYouWatchedSection(BuildContext context) {
    const cardWidth = 138.0;
    const artworkHeight = 200.0;
    const railHeight = artworkHeight + 82;
    final loading = _becauseYouWatchedLoading;
    final hasItems = !loading && _becauseYouWatched.isNotEmpty;
    return Padding(
      key: const ValueKey('because-you-watched-section'),
      padding: const EdgeInsets.only(bottom: 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            key: const ValueKey('because-you-watched-header'),
            title: 'Потому что вы смотрели',
            subtitle: _becauseYouWatchedSeedTitle,
            actionLabel: hasItems ? 'Все' : null,
            onAction: hasItems
                ? () =>
                      _openBrowse('Потому что вы смотрели', _becauseYouWatched)
                : null,
          ),
          const SizedBox(height: 10),
          if (loading)
            const ShelfSkeleton(
              count: 4,
              cardWidth: cardWidth,
              artworkHeight: artworkHeight,
            )
          else
            SizedBox(
              height: railHeight,
              child: ListView.separated(
                scrollDirection: Axis.horizontal,
                scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                itemCount: _becauseYouWatched.length,
                separatorBuilder: (_, _) =>
                    const SizedBox(width: OmniTheme.shelfGap),
                itemBuilder: (context, index) {
                  final card = _becauseYouWatched[index];
                  return MediaPosterCard(
                    key: ValueKey('because-${card.id}'),
                    card: card,
                    width: cardWidth,
                    artworkHeight: artworkHeight,
                    meta: _cardMeta(card),
                    onTap: () => unawaited(_openCard(card)),
                  );
                },
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildBookmarkSection(
    BuildContext context, {
    required List<Bookmark> bookmarks,
    required DeviceType device,
  }) {
    final largeCards = _kidsMode || device == DeviceType.tv;
    final cardWidth = largeCards ? 176.0 : 142.0;
    final artworkHeight = cardWidth * OmniSizes.posterAspect;
    final railHeight = artworkHeight + 82;
    final isWatchlist =
        bookmarks.isNotEmpty &&
        bookmarks.first.listType == LibraryRepository.listWatchlist;
    final title = isWatchlist ? 'Смотреть позже' : 'Избранное';
    final keyPrefix = isWatchlist ? 'watchlist' : 'favorite';
    return Padding(
      padding: const EdgeInsets.only(bottom: 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: title,
            actionLabel: 'Открыть',
            onAction: () => unawaited(_openLibrary()),
          ),
          const SizedBox(height: 10),
          SizedBox(
            height: railHeight,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
              itemCount: bookmarks.length,
              separatorBuilder: (_, _) =>
                  const SizedBox(width: OmniTheme.shelfGap),
              itemBuilder: (context, index) {
                final entry = bookmarks[index];
                final card = _cardFromBookmark(entry);
                return MediaPosterCard(
                  key: ValueKey('$keyPrefix-${entry.key}'),
                  card: card,
                  width: cardWidth,
                  artworkHeight: artworkHeight,
                  meta: _cardMeta(card),
                  onTap: () => unawaited(_openCard(card)),
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildShelves(
    BuildContext context,
    CatalogController c, {
    required DeviceType device,
  }) {
    if (c.loading && c.shelves.isEmpty) {
      return const Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          ShelfSkeleton(),
          SizedBox(height: 24),
          ShelfSkeleton(),
          SizedBox(height: 20),
        ],
      );
    }
    if (c.shelves.isEmpty) {
      return OmniEmptyState(
        icon: Icons.movie_outlined,
        title: 'Витрины пока пусты',
        subtitle: 'Проверьте подключение к Hub и повторите обновление.',
        actionLabel: 'Обновить',
        actionAutofocus: AppConfig.isTvVariant,
        onAction: () {
          _homeRetries = 0;
          unawaited(c.loadHome());
        },
      );
    }
    final largeCards = _kidsMode || device == DeviceType.tv;
    final cardWidth = largeCards ? 176.0 : 142.0;
    final artworkHeight = cardWidth * OmniSizes.posterAspect;
    final railHeight = artworkHeight + 82;
    // "Топ-10" numbers go to the `trending` shelf, or to the first shelf when
    // the Hub has no trending shelf.
    final rankedShelfId = c.shelves.any((shelf) => shelf.id == 'trending')
        ? 'trending'
        : c.shelves.first.id;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        for (final shelf in c.shelves)
          Padding(
            padding: const EdgeInsets.only(bottom: 22),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SectionHeader(
                  key: ValueKey('home-shelf-${shelf.id}'),
                  title: shelf.title,
                  subtitle: shelf.id == rankedShelfId && shelf.items.length > 10
                      ? 'Топ-10 • ${shelf.items.length} тайтлов'
                      : '${shelf.items.length} тайтлов',
                  actionLabel: shelf.items.length > 4 ? 'Все' : null,
                  onAction: shelf.items.length > 4
                      ? () => _openBrowse(shelf.title, shelf.items)
                      : null,
                ),
                const SizedBox(height: 10),
                SizedBox(
                  height: railHeight,
                  child: ListView.separated(
                    scrollDirection: Axis.horizontal,
                    scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                    itemCount: shelf.items.length,
                    separatorBuilder: (_, _) =>
                        const SizedBox(width: OmniTheme.shelfGap),
                    itemBuilder: (context, index) {
                      final card = shelf.items[index];
                      final rank = shelf.id == rankedShelfId && index < 10
                          ? index + 1
                          : null;
                      return MediaPosterCard(
                        key: ValueKey('shelf-${shelf.id}-$index-${card.id}'),
                        card: card,
                        width: cardWidth,
                        artworkHeight: artworkHeight,
                        meta: _cardMeta(card),
                        titleMaxLines: 2,
                        rank: rank,
                        onTap: () => unawaited(_openCard(card)),
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }

  String _cardMeta(MediaCard card) {
    final parts = <String>[
      card.typeLabel,
      if (card.year > 0) '${card.year}',
      if (card.ageRating.isNotEmpty) card.ageRating,
      if (card.displayRating > 0) '★ ${card.displayRating.toStringAsFixed(1)}',
    ];
    return parts.join(' • ');
  }

  Widget _buildLegacy(BuildContext context) {
    final theme = Theme.of(context);
    return ListView(
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 32),
      children: [
        Text(
          'OmniCinema',
          style: theme.textTheme.headlineMedium?.copyWith(
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 8),
        Text(
          'Личный кроссплатформенный кинотеатр: один профиль для телефона, компьютера и телевизора.',
          style: theme.textTheme.bodyLarge?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: 24),
        Wrap(
          spacing: 12,
          runSpacing: 12,
          children: [
            for (final category in _legacyCategories)
              Chip(
                avatar: Icon(category.$2, size: 18),
                label: Text(category.$1),
              ),
          ],
        ),
        const SizedBox(height: 24),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Icon(Icons.info_outline, color: theme.colorScheme.primary),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Text(
                        'Каркас приложения готов (M0)',
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                Text(
                  'Каталог, поиск и витрины подключаются к Go Hub на этапах M1–M4, плеер и офлайн-загрузки — на M5. '
                  'В настройках уже доступны обновления по кнопке, встроенный VPN и RU-локализация.',
                  style: theme.textTheme.bodyMedium,
                ),
                const SizedBox(height: 16),
                FilledButton.tonalIcon(
                  onPressed: widget.onOpenSettings,
                  icon: const Icon(Icons.settings_outlined),
                  label: const Text('Открыть настройки'),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Card(
          child: ListTile(
            leading: const Icon(Icons.hub_outlined),
            title: const Text('Сервер Go Hub'),
            subtitle: Text('Репозиторий проекта: ${AppConfig.repoUrl}'),
          ),
        ),
      ],
    );
  }
}

/// Russian plural form picker: 1 тайтл, 2 тайтла, 5 тайтлов.
String _pluralRu(int count, String one, String few, String many) {
  final abs = count.abs();
  final mod10 = abs % 10;
  final mod100 = abs % 100;
  if (mod10 == 1 && mod100 != 11) return one;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few;
  return many;
}

/// Translucent glass search pill of the home header. Shows the «Поиск…»
/// label and the Ctrl/Cmd+K shortcut hint on wide layouts.
class _SearchPillButton extends StatelessWidget {
  const _SearchPillButton({
    required this.fullWidth,
    required this.showShortcutHint,
    required this.onPressed,
  });

  final bool fullWidth;
  final bool showShortcutHint;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final labelStyle = theme.textTheme.bodyMedium?.copyWith(
      color: theme.colorScheme.onSurfaceVariant,
      fontWeight: FontWeight.w600,
    );
    final label = Text(
      'Поиск…',
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
      style: labelStyle,
    );
    final rowChildren = <Widget>[
      Icon(
        Icons.search_rounded,
        size: 20,
        color: theme.colorScheme.onSurfaceVariant,
      ),
      const SizedBox(width: 8),
      if (fullWidth) Expanded(child: label) else Flexible(child: label),
      if (showShortcutHint) ...[
        const SizedBox(width: 10),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
          decoration: BoxDecoration(
            color: palette.glassFill,
            borderRadius: BorderRadius.circular(OmniRadii.badge),
            border: Border.all(color: palette.glassBorder),
          ),
          child: Text(
            'Ctrl K',
            style: theme.textTheme.labelSmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
              fontSize: 10,
            ),
          ),
        ),
      ],
    ];
    return OutlinedButton(
      key: const ValueKey('home-search-button'),
      onPressed: onPressed,
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(48, OmniSizes.minTouchTarget),
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
        alignment: Alignment.centerLeft,
      ),
      child: Row(
        mainAxisSize: fullWidth ? MainAxisSize.max : MainAxisSize.min,
        children: rowChildren,
      ),
    );
  }
}

/// Bottom sheet for reordering and hiding home rows (D-Pad friendly).
class _HomeRowsSheet extends StatelessWidget {
  const _HomeRowsSheet({required this.controller});

  final TvPreferencesController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) {
        final prefs = controller.value;
        final rows = prefs.rowOrder;
        return SafeArea(
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.of(context).size.height * 0.85,
            ),
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
              children: [
                Text(
                  'Ряды главного экрана',
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  'Скрывайте и меняйте порядок рядов. Изменения сохраняются '
                  'сразу и действуют на всех форм-факторах.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 12),
                for (var index = 0; index < rows.length; index++)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Card(
                      key: ValueKey('home-row-${rows[index].id}'),
                      margin: EdgeInsets.zero,
                      child: Padding(
                        padding: const EdgeInsets.fromLTRB(12, 6, 6, 6),
                        child: Row(
                          children: [
                            Expanded(
                              child: Text(
                                rows[index].label,
                                style: theme.textTheme.bodyMedium?.copyWith(
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                            IconButton(
                              key: ValueKey('home-row-up-${rows[index].id}'),
                              tooltip: 'Переместить выше',
                              onPressed: index == 0
                                  ? null
                                  : () => unawaited(
                                      controller.moveRow(rows[index], -1),
                                    ),
                              icon: const Icon(Icons.arrow_upward),
                            ),
                            IconButton(
                              key: ValueKey('home-row-down-${rows[index].id}'),
                              tooltip: 'Переместить ниже',
                              onPressed: index == rows.length - 1
                                  ? null
                                  : () => unawaited(
                                      controller.moveRow(rows[index], 1),
                                    ),
                              icon: const Icon(Icons.arrow_downward),
                            ),
                            Switch(
                              key: ValueKey(
                                'home-row-switch-${rows[index].id}',
                              ),
                              value: prefs.isRowVisible(rows[index]),
                              onChanged: (value) => unawaited(
                                controller.setRowVisible(rows[index], value),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    OutlinedButton.icon(
                      key: const ValueKey('home-rows-reset'),
                      onPressed: () => unawaited(controller.resetRows()),
                      icon: const Icon(Icons.restore),
                      label: const Text('Сбросить'),
                    ),
                    const Spacer(),
                    FilledButton(
                      key: const ValueKey('home-rows-done'),
                      onPressed: () => Navigator.of(context).pop(),
                      child: const Text('Готово'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}
