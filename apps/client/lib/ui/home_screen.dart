import 'dart:async';
import 'dart:ui' show ImageFilter;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../api/omni_hub_client.dart';
import '../core/app_config.dart';
import '../data/app_database.dart'
    show Bookmark, DownloadTask, WatchProgressData;
import '../data/library_repository.dart';
import '../features/catalog/card_source.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/downloads_screen.dart';
import '../features/iptv/iptv_api.dart';
import '../features/iptv/iptv_controller.dart';
import '../features/iptv/iptv_screen.dart';
import '../features/localization/localization_api.dart';
import '../features/localization/localization_clip_cache.dart';
import '../features/localization/localization_controller.dart';
import '../features/localization/localization_screen.dart';
import '../features/localization/text_translation.dart';
import '../features/player/media_kit_backend.dart';
import '../features/player/playback_backend.dart';
import '../features/player/player_controller.dart';
import '../features/player/player_screen.dart';
import '../features/profiles/pin_dialogs.dart';
import '../features/profiles/profile_controller.dart';
import '../features/settings/playback_preferences.dart';
import '../features/settings/translation_preferences.dart';
import '../features/settings/tv_preferences.dart';
import '../features/iptv/iptv_prefs_store.dart';
import '../features/vault/vault_controller.dart';
import '../features/vault/vault_screen.dart';
import '../features/vpn/vpn_controller.dart';
import 'brand_mark.dart';
import 'catalog_browse_screen.dart';
import 'library_screen.dart';
import 'media_widgets.dart';
import 'theme.dart';

/// Adaptive home screen: catalog shelves/search/streams when a [CatalogController]
/// is available, or an honest static status scaffold otherwise.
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
  });

  final VoidCallback onOpenSettings;
  final PlaybackPreferencesStore? playbackPreferencesStore;
  final TranslationPreferencesStore? translationPreferencesStore;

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

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  final _searchController = TextEditingController();
  final _searchFocus = FocusNode(debugLabel: 'catalog-search');
  final PageController _heroController = PageController();
  List<WatchProgressData> _continueWatching = const [];
  List<Bookmark> _bookmarks = const [];
  List<Bookmark> _watchlist = const [];
  List<String> _searchHistory = const [];
  String _searchDraft = '';
  String _libraryProfile = 'standard';
  int _heroIndex = 0;
  bool _libraryLoading = false;
  IptvController? _iptv;
  LocalizationClipCache? _clipCache;
  int _hiddenVaultTaps = 0;
  Timer? _hiddenVaultTimer;
  TvPreferencesController? _ownedTvPrefs;
  List<MediaCard> _becauseYouWatched = const [];
  bool _becauseYouWatchedLoading = false;
  String _becauseYouWatchedSeedTitle = '';
  int _similarLoadSeq = 0;
  bool _lastCatalogConnected = false;
  final Set<PlayerController> _activePlayers = <PlayerController>{};
  final TranslationPreferencesStore _fallbackTranslationPrefs =
      MemoryTranslationPreferencesStore();

  TranslationPreferencesStore get _translationPrefs =>
      widget.translationPreferencesStore ?? _fallbackTranslationPrefs;

  TvPreferencesController get _tvPrefs =>
      widget.tvPreferences ?? _ownedTvPrefs!;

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
    widget.catalogController?.addListener(_onCatalogChanged);
    widget.vpnController?.addListener(_onVpnChanged);
    _libraryProfile = widget.catalogController?.profileType ?? 'standard';
    _lastCatalogConnected = widget.catalogController?.connected ?? false;
    _bindTvPreferences();
    unawaited(_reloadLibrary());
  }

  /// Pushes the current VPN proxy URL to every live player controller when
  /// the VPN connects/disconnects or changes state.
  void _onVpnChanged() {
    final proxy = widget.vpnController?.proxyUrl;
    for (final player in List<PlayerController>.of(_activePlayers)) {
      unawaited(player.setHttpProxy(proxy));
    }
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

  @override
  void didUpdateWidget(covariant HomeScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.catalogController != widget.catalogController) {
      oldWidget.catalogController?.removeListener(_onCatalogChanged);
      widget.catalogController?.addListener(_onCatalogChanged);
      _libraryProfile = widget.catalogController?.profileType ?? 'standard';
      _lastCatalogConnected = widget.catalogController?.connected ?? false;
      _resetBecauseYouWatched();
      unawaited(_reloadLibrary());
    }
    if (oldWidget.library != widget.library) {
      _clipCache = null;
      unawaited(_reloadLibrary());
    }
    if (oldWidget.tvPreferences != widget.tvPreferences) {
      oldWidget.tvPreferences?.removeListener(_onTvPrefsChanged);
      _bindTvPreferences();
    }
    if (oldWidget.vpnController != widget.vpnController) {
      oldWidget.vpnController?.removeListener(_onVpnChanged);
      widget.vpnController?.addListener(_onVpnChanged);
      _onVpnChanged();
    }
  }

  @override
  void dispose() {
    _similarLoadSeq++;
    widget.catalogController?.removeListener(_onCatalogChanged);
    widget.vpnController?.removeListener(_onVpnChanged);
    _activePlayers.clear();
    widget.tvPreferences?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.removeListener(_onTvPrefsChanged);
    _ownedTvPrefs?.dispose();
    _hiddenVaultTimer?.cancel();
    _searchController.dispose();
    _searchFocus.dispose();
    _heroController.dispose();
    _iptv?.dispose();
    super.dispose();
  }

  bool get _kidsMode => widget.profiles?.isKids ?? false;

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

  void _registerHiddenTitleTap() {
    final profiles = widget.profiles;
    if (profiles != null && profiles.isKids) return;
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
    if (profiles != null && profiles.isKids) return;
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
  }

  int _libraryLoadSeq = 0;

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

  Future<void> _submitSearch(String raw, CatalogController c) async {
    final query = raw.trim();
    if (query.isEmpty) return;
    _searchController.text = query;
    _searchFocus.unfocus();
    if (mounted) setState(() => _searchDraft = query);
    final library = widget.library;
    if (library != null) {
      try {
        final history = await library.recordSearch(
          c.profileType,
          query,
          limit: 8,
        );
        if (!mounted) return;
        setState(() => _searchHistory = history);
      } catch (_) {
        // Search history is a convenience and must not block search.
      }
    }
    await c.search(query);
  }

  Future<void> _clearSearchHistory(String profile) async {
    final library = widget.library;
    if (library == null) return;
    try {
      await library.clearSearchHistory(profile);
    } catch (_) {}
    if (!mounted) return;
    setState(() => _searchHistory = const []);
  }

  Future<void> _openLibrary() async {
    final library = widget.library;
    if (library == null) return;
    final profile = widget.catalogController?.profileType ?? _libraryProfile;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => LibraryScreen(
          library: library,
          profileType: profile,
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
          largeCards: _kidsMode,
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
    controller.resolveCard(
      card,
      season: initialSeason,
      episode: initialEpisode,
    );
    try {
      await showModalBottomSheet<void>(
        context: context,
        isScrollControlled: true,
        showDragHandle: true,
        builder: (sheetContext) => _CardSheet(
          controller: controller,
          localizationAvailable: widget.localizationController != null,
          localizationController: widget.localizationController,
          translationPreferencesStore: _translationPrefs,
          profileType: controller.profileType,
          library: widget.library,
          initialSeason: initialSeason,
          initialEpisode: initialEpisode,
          onClose: () {
            controller.closeCard();
            Navigator.of(sheetContext).pop();
          },
          onOpenLocalization: (selected) {
            Navigator.of(sheetContext).pop();
            _openLocalization(selected);
          },
          onPlay: (request) {
            Navigator.of(sheetContext).pop();
            unawaited(_openPlayer(request));
          },
          onOpenCard: (next) {
            Navigator.of(sheetContext).pop();
            unawaited(_openCard(next));
          },
          downloadsAvailable: widget.downloads?.supported ?? false,
          onDownload: (option) => _downloadStream(card, option),
          onLibraryChanged: _reloadLibrary,
        ),
      );
    } finally {
      if (controller.selectedCard?.id == card.id) {
        controller.closeCard();
      }
      if (mounted) await _reloadLibrary();
    }
  }

  Future<void> _downloadStream(MediaCard card, StreamOption option) async {
    final manager = widget.downloads;
    final catalog = widget.catalogController;
    final loc = widget.localizationController;
    if (manager == null || !manager.supported) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('Офлайн-загрузки недоступны на этом устройстве'),
        ),
      );
      return;
    }
    if (catalog == null || loc == null) return;
    String? url;
    if (option.isTorrent) {
      final magnet = option.magnetUri?.trim() ?? '';
      if (magnet.isEmpty) {
        _showSnack('В потоке отсутствует magnet-ссылка');
        return;
      }
      _showSnack('Получение ссылки TorrServer для скачивания…');
      try {
        final resolved = await catalog.api.torrentStream(
          loc.settings,
          magnetUri: magnet,
          deviceClass: PlayerController.defaultDeviceClass(),
        );
        url = resolved.streamUrl;
      } on HubApiException catch (e) {
        _showSnack('Не удалось подготовить загрузку: ${e.message}');
        return;
      } catch (e) {
        _showSnack('Не удалось подготовить загрузку: $e');
        return;
      }
    } else if (option.isDirectHttp) {
      url = option.playUrl;
    } else {
      _showSnack('Источник не вернул ссылку для скачивания');
      return;
    }
    if (url.trim().isEmpty) {
      _showSnack('Источник не вернул ссылку для скачивания');
      return;
    }
    final quality = option.quality.trim();
    final title = quality.isNotEmpty ? '${card.title} ($quality)' : card.title;
    final task = await manager.enqueue(
      mediaId: card.id,
      title: title,
      url: url,
      posterUrl: card.posterUrl,
      sourceLabel: [
        option.providerName.trim(),
        quality,
      ].where((e) => e.isNotEmpty).join(' '),
      profileType: catalog.profileType,
    );
    if (task != null) {
      _showSnack(manager.message ?? 'Загрузка добавлена в очередь');
    } else {
      _showSnack(manager.error ?? 'Не удалось добавить загрузку');
    }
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
    final controller = await _newPlayerController();
    if (!mounted || controller == null) return;
    final card = MediaCard(
      id: task.mediaId,
      mediaType: 'local',
      category: 'downloads',
      title: task.title,
      posterUrl: task.posterUrl,
    );
    unawaited(
      controller.open(
        PlaybackRequest(
          card: card,
          sources: const [],
          localFilePath: task.filePath,
          profileType: widget.catalogController?.profileType ?? _libraryProfile,
          saveHistory: false,
          autoLocalize: false,
        ),
      ),
    );
    try {
      await Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) => PlayerScreen(controller: controller),
        ),
      );
    } finally {
      _activePlayers.remove(controller);
    }
  }

  Future<PlayerController?> _newPlayerController() async {
    final catalog = widget.catalogController;
    final loc = widget.localizationController;
    if (catalog == null || loc == null) {
      _showSnack('Плеер недоступен: не настроены Hub или RU-локализация');
      return null;
    }
    final clipCache =
        widget.clipCache ??
        (_clipCache ??= createDefaultLocalizationClipCache(
          library: widget.library,
        ));
    final controller =
        widget.playerControllerBuilder?.call() ??
        PlayerController(
          api: catalog.api,
          localizationApi: loc.api,
          hub: loc,
          library: widget.library,
          clipCache: clipCache,
          playbackPreferences:
              widget.playbackPreferencesStore ??
              MemoryPlaybackPreferencesStore(),
          backendFactory: () => MediaKitBackend(video: true),
          voiceBackendFactory: () => MediaKitBackend(video: false),
        );
    unawaited(controller.setHttpProxy(widget.vpnController?.proxyUrl));
    _activePlayers.add(controller);
    return controller;
  }

  Future<void> _openPlayer(PlaybackRequest request) async {
    final controller = await _newPlayerController();
    if (!mounted || controller == null) return;
    unawaited(controller.open(request));
    try {
      await Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) => PlayerScreen(controller: controller),
        ),
      );
    } finally {
      _activePlayers.remove(controller);
    }
    if (!mounted) return;
    await _reloadLibrary();
  }

  void _focusSearch() {
    if (!_searchFocus.hasFocus) {
      _searchFocus.requestFocus();
    }
  }

  KeyEventResult _onRootKey(FocusNode node, KeyEvent event) {
    if (event is KeyDownEvent &&
        (HardwareKeyboard.instance.isControlPressed ||
            HardwareKeyboard.instance.isMetaPressed) &&
        event.logicalKey == LogicalKeyboardKey.keyK) {
      _focusSearch();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final catalog = widget.catalogController;
    if (catalog == null) return _buildLegacy(context);
    return Focus(
      autofocus: true,
      onKeyEvent: _onRootKey,
      child: FocusTraversalGroup(
        policy: ReadingOrderTraversalPolicy(),
        child: AnimatedBuilder(
          animation: catalog,
          builder: (context, _) => _buildCatalog(context, catalog),
        ),
      ),
    );
  }

  Widget _buildCatalog(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    final showingSearch = c.searchQuery.trim().isNotEmpty;
    return RefreshIndicator(
      onRefresh: _refreshAll,
      child: CustomScrollView(
        physics: const AlwaysScrollableScrollPhysics(),
        slivers: [
          SliverPadding(
            padding: const EdgeInsets.fromLTRB(20, 20, 20, 32),
            sliver: SliverList(
              delegate: SliverChildListDelegate([
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              if (_kidsMode)
                                Container(
                                  padding: const EdgeInsets.all(8),
                                  decoration: BoxDecoration(
                                    color: theme.colorScheme.primaryContainer
                                        .withValues(alpha: 0.7),
                                    borderRadius: BorderRadius.circular(12),
                                  ),
                                  child: Icon(
                                    Icons.child_care,
                                    color: theme.colorScheme.onPrimaryContainer,
                                    size: 24,
                                  ),
                                )
                              else
                                const OmniBrandMark(size: 40),
                              const SizedBox(width: 10),
                              Expanded(
                                child: GestureDetector(
                                  behavior: HitTestBehavior.opaque,
                                  onTap: _registerHiddenTitleTap,
                                  child: Text(
                                    _kidsMode ? 'Детский режим' : 'OmniCinema',
                                    style: theme.textTheme.headlineMedium
                                        ?.copyWith(fontWeight: FontWeight.w800),
                                  ),
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 6),
                          Text(
                            _homeGreeting(),
                            key: const ValueKey('home-greeting'),
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w700,
                              color: theme.colorScheme.primary,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            _kidsMode ? 'Только безопасный контент для детей.' : 'Каталог, поиск, источники и плеер — всё в одном приложении.',
                            style: theme.textTheme.bodyMedium?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                            ),
                          ),
                          if (c.connected) ...[
                            const SizedBox(height: 6),
                            _buildCatalogStats(context, c),
                          ],
                        ],
                      ),
                    ),
                    if (_kidsMode && widget.profiles != null)
                      IconButton.filledTonal(
                        tooltip: 'Выйти из детского режима',
                        onPressed: () => unawaited(_exitKids()),
                        icon: const Icon(Icons.lock_outline),
                      ),
                  ],
                ),
                if (!_kidsMode) ...[
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      if (widget.library != null)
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
                          tooltip: 'Офлайн-загрузки',
                          onPressed: () => unawaited(_openDownloads()),
                          icon: const Icon(Icons.download_outlined),
                        ),
                      if (widget.catalogController != null &&
                          widget.localizationController != null)
                        IconButton.filledTonal(
                          tooltip: 'IPTV и EPG',
                          onPressed: () => unawaited(_openIptv()),
                          icon: const Icon(Icons.live_tv_outlined),
                        ),
                      if (widget.localizationController != null)
                        IconButton.filledTonal(
                          tooltip: 'RU-локализация',
                          onPressed: () => _openLocalization(null),
                          icon: const Icon(Icons.translate),
                        ),
                    ],
                  ),
                ],
                const SizedBox(height: 16),
                if (!c.connected)
                  _connectCard(context)
                else ...[
                  _buildSearchArea(context, c),
                  const SizedBox(height: 12),
                  _buildFilters(context, c),
                  if (c.error != null) ...[
                    const SizedBox(height: 12),
                    _banner(context, c.error!, isError: true),
                  ],
                  if (c.loading || c.searching) ...[
                    const SizedBox(height: 12),
                    const LinearProgressIndicator(minHeight: 2),
                  ],
                  const SizedBox(height: 16),
                ],
              ]),
            ),
          ),
          if (c.connected && showingSearch)
            _buildSearchResultsSliver(context, c)
          else if (c.connected)
            SliverPadding(
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 32),
              sliver: SliverToBoxAdapter(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (_buildHero(context, c) case final hero?) ...[
                      hero,
                      const SizedBox(height: 20),
                    ],
                    ..._buildHomeRows(context, c),
                  ],
                ),
              ),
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
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(18),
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
                      fontWeight: FontWeight.w700,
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
              const SizedBox(height: 12),
              FilledButton.icon(
                onPressed: () => _openLocalization(null),
                icon: const Icon(Icons.settings_ethernet),
                label: const Text('Настроить Hub'),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _buildSearchArea(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    final showingSearch = c.searchQuery.trim().isNotEmpty;
    final draft = _searchDraft.trim();
    final suggestions = <String>[];
    if (draft.isNotEmpty && !showingSearch) {
      final lower = draft.toLowerCase();
      for (final item in _searchHistory) {
        if (item.toLowerCase().contains(lower) && !suggestions.contains(item)) {
          suggestions.add(item);
        }
      }
      for (final shelf in c.shelves) {
        for (final card in shelf.items) {
          if (suggestions.length >= 6) break;
          if (card.title.toLowerCase().contains(lower) &&
              !suggestions.contains(card.title)) {
            suggestions.add(card.title);
          }
        }
        if (suggestions.length >= 6) break;
      }
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        TextField(
          controller: _searchController,
          focusNode: _searchFocus,
          textInputAction: TextInputAction.search,
          onChanged: (value) {
            if (value != _searchDraft) setState(() => _searchDraft = value);
          },
          onSubmitted: (value) => unawaited(_submitSearch(value, c)),
          decoration: InputDecoration(
            hintText: _kidsMode
                ? 'Поиск мультфильмов и детских сериалов…'
                : 'Поиск фильмов, сериалов, дорам, концертов…',
            prefixIcon: const Icon(Icons.search),
            border: const OutlineInputBorder(),
            suffixIcon: showingSearch || _searchDraft.isNotEmpty
                ? IconButton(
                    tooltip: 'Очистить',
                    icon: const Icon(Icons.close),
                    onPressed: () {
                      _searchController.clear();
                      setState(() => _searchDraft = '');
                      c.clearSearch();
                    },
                  )
                : IconButton(
                    tooltip: 'Найти',
                    icon: const Icon(Icons.arrow_forward),
                    onPressed: () =>
                        unawaited(_submitSearch(_searchController.text, c)),
                  ),
          ),
        ),
        if (suggestions.isNotEmpty) ...[
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
              for (final suggestion in suggestions)
                ActionChip(
                  avatar: const Icon(Icons.north_west, size: 16),
                  label: Text(suggestion),
                  onPressed: () => unawaited(_submitSearch(suggestion, c)),
                ),
            ],
          ),
        ],
        if (!showingSearch && draft.isEmpty && _searchHistory.isNotEmpty) ...[
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: Text(
                  'Недавние запросы',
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
                  label: Text(item),
                  onPressed: () => unawaited(_submitSearch(item, c)),
                ),
            ],
          ),
        ],
      ],
    );
  }

  Widget _buildFilters(BuildContext context, CatalogController c) {
    if (_kidsMode) {
      return Wrap(
        spacing: 8,
        runSpacing: 6,
        children: [
          for (final item in _kidsCategories)
            ChoiceChip(
              label: Text(item.$2),
              selected: c.category == item.$1,
              onSelected: (_) => c.setCategory(item.$1),
            ),
        ],
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 6,
          children: [
            ChoiceChip(
              label: const Text('Стандарт'),
              selected: c.profileType == 'standard',
              onSelected: (_) {
                if (widget.profiles != null) {
                  // Standard is selected; nothing to do.
                } else {
                  c.setProfile('standard');
                }
              },
            ),
            ChoiceChip(
              label: const Text('Детский профиль'),
              selected: c.profileType == 'kids',
              onSelected: (_) => unawaited(_enterKids()),
            ),
          ],
        ),
        const SizedBox(height: 8),
        Wrap(
          spacing: 8,
          runSpacing: 6,
          children: [
            for (final item in _categories)
              ChoiceChip(
                label: Text(item.$2),
                selected: c.category == item.$1,
                onSelected: (_) => c.setCategory(item.$1),
              ),
          ],
        ),
      ],
    );
  }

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

  Widget? _buildHero(BuildContext context, CatalogController c) {
    final featured = _featuredCards(c);
    if (featured.isEmpty) return null;
    final theme = Theme.of(context);
    final index = _heroIndex.clamp(0, featured.length - 1);
    final card = featured[index];
    final width = MediaQuery.of(context).size.width;
    final height = width < 600 ? 252.0 : (width < 1000 ? 300.0 : 340.0);
    final isBookmarked = _bookmarks.any((b) => b.mediaId == card.id);
    final meta = <String>[
      card.typeLabel,
      if (card.year > 0) '${card.year}',
      if (card.ageRating.trim().isNotEmpty) card.ageRating.trim(),
      if (card.displayRating > 0) '★ ${card.displayRating.toStringAsFixed(1)}',
    ].join(' • ');
    return Column(
      key: const ValueKey('hero-banner'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        ClipRRect(
          borderRadius: BorderRadius.circular(OmniTheme.heroRadius),
          child: SizedBox(
            height: height,
            child: Stack(
              fit: StackFit.expand,
              children: [
                PageView.builder(
                  controller: _heroController,
                  itemCount: featured.length,
                  onPageChanged: (value) => setState(() => _heroIndex = value),
                  itemBuilder: (context, slideIndex) {
                    final slide = featured[slideIndex];
                    Widget fallback() => DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topLeft,
                          end: Alignment.bottomRight,
                          colors: [
                            theme.colorScheme.primaryContainer,
                            theme.colorScheme.surfaceContainerHigh,
                          ],
                        ),
                      ),
                    );
                    final Widget artwork;
                    if (slide.hasBackdrop) {
                      artwork = Image.network(
                        slide.backdropUrl,
                        fit: BoxFit.cover,
                        errorBuilder: (_, _, _) => fallback(),
                      );
                    } else {
                      artwork = ImageFiltered(
                        imageFilter: ImageFilter.blur(sigmaX: 18, sigmaY: 18),
                        child: Image.network(
                          slide.posterUrl,
                          fit: BoxFit.cover,
                          alignment: Alignment.topCenter,
                          errorBuilder: (_, _, _) => fallback(),
                        ),
                      );
                    }
                    return Stack(
                      fit: StackFit.expand,
                      children: [
                        artwork,
                        const DecoratedBox(
                          decoration: BoxDecoration(
                            gradient: LinearGradient(
                              begin: Alignment.centerLeft,
                              end: Alignment.centerRight,
                              stops: [0.0, 0.55, 1.0],
                              colors: [
                                Color(0xF208090E),
                                Color(0xB308090E),
                                Color(0x1A08090E),
                              ],
                            ),
                          ),
                        ),
                        const DecoratedBox(
                          decoration: BoxDecoration(
                            gradient: LinearGradient(
                              begin: Alignment.topCenter,
                              end: Alignment.bottomCenter,
                              stops: [0.5, 1.0],
                              colors: [Color(0x00000000), Color(0xCC08090E)],
                            ),
                          ),
                        ),
                      ],
                    );
                  },
                ),
                Positioned(
                  left: 18,
                  right: 18,
                  bottom: 16,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Wrap(
                        spacing: 6,
                        runSpacing: 6,
                        children: [
                          MetaBadge(
                            label: card.typeLabel,
                            color: theme.colorScheme.secondary,
                            filled: true,
                          ),
                          if (card.genres.isNotEmpty)
                            MetaBadge(label: card.genres.take(2).join(' • ')),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Text(
                        card.title,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.headlineSmall?.copyWith(
                          color: Colors.white,
                          fontWeight: FontWeight.w800,
                          shadows: const [
                            Shadow(color: Colors.black54, blurRadius: 12),
                          ],
                        ),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        meta,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          color: Colors.white70,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 10),
                      Row(
                        children: [
                          FilledButton.icon(
                            key: ValueKey('hero-play-${card.id}'),
                            onPressed: () => unawaited(_openCard(card)),
                            icon: const Icon(Icons.play_arrow_rounded),
                            label: const Text('Смотреть'),
                          ),
                          const SizedBox(width: 8),
                          if (widget.library != null)
                            IconButton.filledTonal(
                              key: const ValueKey('hero-bookmark-button'),
                              tooltip: isBookmarked
                                  ? 'Удалить из избранного'
                                  : 'В избранное',
                              onPressed: () =>
                                  unawaited(_toggleHeroBookmark(card)),
                              icon: Icon(
                                isBookmarked
                                    ? Icons.bookmark
                                    : Icons.bookmark_border,
                              ),
                            ),
                          const Spacer(),
                          if (featured.length > 1)
                            Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                for (var i = 0; i < featured.length; i++)
                                  Container(
                                    width: i == index ? 18 : 6,
                                    height: 6,
                                    margin: const EdgeInsets.only(left: 4),
                                    decoration: BoxDecoration(
                                      color: i == index
                                          ? theme.colorScheme.secondary
                                          : Colors.white38,
                                      borderRadius: BorderRadius.circular(3),
                                    ),
                                  ),
                              ],
                            ),
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    );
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

  Widget _buildSearchResultsSliver(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    if (c.searching && c.searchResults.isEmpty) {
      return const SliverPadding(
        padding: EdgeInsets.fromLTRB(20, 0, 20, 32),
        sliver: SliverToBoxAdapter(
          child: Padding(
            padding: EdgeInsets.symmetric(vertical: 24),
            child: Center(child: CircularProgressIndicator()),
          ),
        ),
      );
    }
    if (c.searchResults.isEmpty) {
      return SliverPadding(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 32),
        sliver: SliverToBoxAdapter(
          child: _emptyState(
            context,
            icon: Icons.search_off,
            title: 'Ничего не найдено',
            subtitle: 'Попробуйте другое название, профиль или категорию.',
          ),
        ),
      );
    }
    return SliverPadding(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 32),
      sliver: SliverMainAxisGroup(
        slivers: [
          SliverToBoxAdapter(
            child: Text(
              'Результаты поиска: ${c.searchResults.length}',
              style: theme.textTheme.titleMedium?.copyWith(
                fontWeight: FontWeight.w800,
              ),
            ),
          ),
          const SliverToBoxAdapter(child: SizedBox(height: 12)),
          SliverLayoutBuilder(
            builder: (context, constraints) {
              final width = constraints.crossAxisExtent;
              final columns = width < 520
                  ? 2
                  : (width < 800 ? 3 : (width < 1200 ? 4 : 6));
              const spacing = 12.0;
              final cardWidth = (width - spacing * (columns - 1)) / columns;
              final artworkHeight = cardWidth * 1.45;
              return SliverGrid(
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: columns,
                  crossAxisSpacing: spacing,
                  mainAxisSpacing: 16,
                  mainAxisExtent: artworkHeight + 70,
                ),
                delegate: SliverChildBuilderDelegate((context, index) {
                  final card = c.searchResults[index];
                  return MediaPosterCard(
                    key: ValueKey('search-${card.id}-$index'),
                    card: card,
                    width: cardWidth,
                    artworkHeight: artworkHeight,
                    meta: _cardMeta(card),
                    onTap: () => unawaited(_openCard(card)),
                  );
                }, childCount: c.searchResults.length),
              );
            },
          ),
        ],
      ),
    );
  }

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
  List<Widget> _buildHomeRows(BuildContext context, CatalogController c) {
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
            out.add(_buildContinueSection(context));
            if (_becauseYouWatchedLoading || _becauseYouWatched.isNotEmpty) {
              out.add(_buildBecauseYouWatchedSection(context));
            }
          }
        case TvHomeRow.favorites:
          if (library != null && _bookmarks.isNotEmpty) {
            out.add(_buildBookmarkSection(context, bookmarks: _bookmarks));
          }
        case TvHomeRow.watchlist:
          if (library != null && _watchlist.isNotEmpty) {
            out.add(_buildBookmarkSection(context, bookmarks: _watchlist));
          }
        case TvHomeRow.catalogShelves:
          out.add(_buildShelves(context, c));
      }
    }
    return out;
  }

  Widget _buildContinueSection(BuildContext context) {
    const cardWidth = 138.0;
    const artworkHeight = 200.0;
    const railHeight = artworkHeight + 82;
    return Padding(
      padding: const EdgeInsets.only(bottom: 20),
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
            height: railHeight,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: _continueWatching.length,
              separatorBuilder: (_, _) =>
                  const SizedBox(width: OmniTheme.shelfGap),
              itemBuilder: (context, index) {
                final entry = _continueWatching[index];
                final card = _cardFromProgress(entry);
                final progress = entry.durationMs > 0
                    ? (entry.positionMs / entry.durationMs).clamp(0.0, 1.0)
                    : 0.0;
                final remaining = entry.durationMs > entry.positionMs
                    ? Duration(
                        milliseconds: entry.durationMs - entry.positionMs,
                      )
                    : Duration.zero;
                final (season, episode) = _parseEpisodeKey(entry.episodeKey);
                return MediaPosterCard(
                  key: ValueKey('continue-${entry.key}'),
                  card: card,
                  width: cardWidth,
                  artworkHeight: artworkHeight,
                  progress: progress,
                  meta: progress > 0
                      ? 'Осталось ${formatPlaybackTime(remaining)}'
                      : 'Продолжить',
                  onTap: () => unawaited(
                    _openCard(card, season: season, episode: episode),
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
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
  }) {
    const cardWidth = 138.0;
    const artworkHeight = 200.0;
    const railHeight = artworkHeight + 82;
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

  Widget _buildShelves(BuildContext context, CatalogController c) {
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
      return _emptyState(
        context,
        icon: Icons.movie_outlined,
        title: 'Витрины пока пусты',
        subtitle: 'Проверьте подключение к Hub и повторите обновление.',
        action: OutlinedButton.icon(
          onPressed: c.loadHome,
          icon: const Icon(Icons.refresh),
          label: const Text('Обновить'),
        ),
      );
    }
    final cardWidth = _kidsMode ? 176.0 : 142.0;
    final artworkHeight = cardWidth * 1.45;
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

  Widget _emptyState(
    BuildContext context, {
    required IconData icon,
    required String title,
    required String subtitle,
    Widget? action,
  }) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 28),
      child: Center(
        child: Column(
          children: [
            Icon(icon, size: 44, color: theme.colorScheme.onSurfaceVariant),
            const SizedBox(height: 10),
            Text(title, style: theme.textTheme.titleMedium),
            const SizedBox(height: 4),
            Text(
              subtitle,
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            if (action != null) ...[const SizedBox(height: 12), action],
          ],
        ),
      ),
    );
  }

  Widget _banner(BuildContext context, String text, {required bool isError}) {
    final theme = Theme.of(context);
    final bg = isError
        ? theme.colorScheme.errorContainer
        : theme.colorScheme.secondaryContainer;
    final fg = isError
        ? theme.colorScheme.onErrorContainer
        : theme.colorScheme.onSecondaryContainer;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(10),
      ),
      child: Text(text, style: theme.textTheme.bodyMedium?.copyWith(color: fg)),
    );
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

class _CardSheet extends StatefulWidget {
  const _CardSheet({
    required this.controller,
    required this.localizationAvailable,
    required this.localizationController,
    required this.translationPreferencesStore,
    required this.profileType,
    required this.initialSeason,
    required this.initialEpisode,
    required this.onClose,
    required this.onOpenLocalization,
    required this.onOpenCard,
    required this.onPlay,
    this.library,
    this.onLibraryChanged,
    this.downloadsAvailable = false,
    this.onDownload,
  });

  final CatalogController controller;
  final bool localizationAvailable;
  final LocalizationController? localizationController;
  final TranslationPreferencesStore translationPreferencesStore;
  final String profileType;
  final int initialSeason;
  final int initialEpisode;
  final LibraryRepository? library;
  final VoidCallback onClose;
  final ValueChanged<MediaCard> onOpenLocalization;
  final ValueChanged<MediaCard> onOpenCard;
  final ValueChanged<PlaybackRequest> onPlay;
  final VoidCallback? onLibraryChanged;
  final bool downloadsAvailable;
  final ValueChanged<StreamOption>? onDownload;

  @override
  State<_CardSheet> createState() => _CardSheetState();
}

class _CardSheetState extends State<_CardSheet> {
  late final TextEditingController _seasonController;
  late final TextEditingController _episodeController;
  bool _bookmarked = false;
  bool _inWatchlist = false;
  bool _bookmarkBusy = false;
  int _progressPositionMs = 0;
  String _streamFilter = 'all';
  String _status = LibraryRepository.statusNone;
  bool _translating = false;
  String? _translationError;
  String? _translatedTitle;
  String? _translatedOverview;
  bool _showTranslation = false;
  bool _translationRequested = false;

  static const _seriesTypes = {'series', 'dorama', 'anime', 'ai_series'};

  @override
  void initState() {
    super.initState();
    _seasonController = TextEditingController(
      text: widget.initialSeason > 0 ? '${widget.initialSeason}' : '1',
    );
    _episodeController = TextEditingController(
      text: widget.initialEpisode > 0 ? '${widget.initialEpisode}' : '1',
    );
    unawaited(_loadLibraryState());
    unawaited(_initTranslation());
  }

  @override
  void dispose() {
    _seasonController.dispose();
    _episodeController.dispose();
    super.dispose();
  }

  /// Starts the opt-in automatic translation (settings → «Каталог и перевод»)
  /// for foreign titles/overviews without blocking the sheet. Failures stay
  /// silent and keep the original text.
  Future<void> _initTranslation() async {
    final card = widget.controller.selectedCard;
    final loc = widget.localizationController;
    if (card == null || loc == null) return;
    if (!needsRussianTranslation(card.title) &&
        !needsRussianTranslation(card.overview)) {
      return;
    }
    TranslationPreferences prefs;
    try {
      prefs = await widget.translationPreferencesStore.load();
    } catch (_) {
      return;
    }
    if (!mounted || !prefs.autoTranslate) return;
    if (!loc.settings.hasConnection) return;
    unawaited(_translate(auto: true));
  }

  Future<void> _translate({required bool auto}) async {
    if (_translating || _translationRequested) return;
    final card = widget.controller.selectedCard;
    final loc = widget.localizationController;
    if (card == null || loc == null) return;
    final title = card.title.trim();
    final overview = card.overview.trim();
    final needTitle = needsRussianTranslation(title);
    final needOverview = needsRussianTranslation(overview);
    if (!needTitle && !needOverview) return;
    if (!loc.settings.hasConnection) {
      if (auto) return;
      setState(() {
        _translationError =
            'Не удалось перевести: не настроено подключение к Hub';
      });
      return;
    }
    _translationRequested = true;
    setState(() {
      _translating = true;
      _translationError = null;
    });
    String? translatedTitle;
    String? translatedOverview;
    try {
      final settings = loc.settings;
      if (needTitle) {
        translatedTitle = (await loc.api.translateText(settings, title)).trim();
      }
      if (needOverview) {
        translatedOverview = (await loc.api.translateText(
          settings,
          overview,
        )).trim();
      }
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = null;
        if (translatedTitle != null && translatedTitle.isNotEmpty) {
          _translatedTitle = translatedTitle;
        }
        if (translatedOverview != null && translatedOverview.isNotEmpty) {
          _translatedOverview = translatedOverview;
        }
        _showTranslation =
            _translatedTitle != null || _translatedOverview != null;
      });
    } on LocalizationApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = auto
            ? null
            : (error.message.trim().isEmpty
                  ? 'Не удалось перевести текст'
                  : error.message);
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = auto ? null : 'Не удалось перевести текст';
      });
    } finally {
      _translationRequested = false;
    }
  }

  Future<void> _loadLibraryState() async {
    final library = widget.library;
    final card = widget.controller.selectedCard;
    if (library == null || card == null) return;
    try {
      final isSeries = _seriesTypes.contains(card.mediaType);
      final season = widget.initialSeason > 0 ? widget.initialSeason : 1;
      final episode = widget.initialEpisode > 0 ? widget.initialEpisode : 1;
      final episodeKey = isSeries ? 's${season}e$episode' : '';
      final favorite = await library.isBookmarked(
        widget.profileType,
        card.id,
        listType: LibraryRepository.listFavorite,
      );
      final watchlist = await library.isBookmarked(
        widget.profileType,
        card.id,
        listType: LibraryRepository.listWatchlist,
      );
      final progress = await library.getProgress(
        widget.profileType,
        card.id,
        episodeKey: episodeKey,
      );
      final bookmark = await library.getBookmark(widget.profileType, card.id);
      if (!mounted) return;
      setState(() {
        _bookmarked = favorite;
        _inWatchlist = watchlist;
        _progressPositionMs = progress?.positionMs ?? 0;
        _status = bookmark?.status ?? LibraryRepository.statusNone;
      });
    } catch (_) {
      // local storage errors do not block the card
    }
  }

  Future<void> _setStatus(MediaCard card, String status) async {
    final library = widget.library;
    if (library == null || _bookmarkBusy) return;
    final next = _status == status ? LibraryRepository.statusNone : status;
    setState(() => _bookmarkBusy = true);
    try {
      await library.setBookmarkStatus(
        widget.profileType,
        card.id,
        next,
        title: card.title,
        mediaType: card.mediaType,
        posterUrl: card.posterUrl,
        category: card.category,
        imdbId: card.imdbId,
        year: card.year,
      );
      if (!mounted) return;
      final bookmark = await library.getBookmark(widget.profileType, card.id);
      if (!mounted) return;
      setState(() {
        _status = bookmark?.status ?? next;
        if (bookmark != null) {
          _bookmarked = bookmark.listType == LibraryRepository.listFavorite;
          _inWatchlist = bookmark.listType == LibraryRepository.listWatchlist;
        }
      });
      widget.onLibraryChanged?.call();
      final label = next == LibraryRepository.statusNone
          ? 'Статус сброшен'
          : 'Статус: ${LibraryRepository.statusLabel(next)}';
      ScaffoldMessenger.maybeOf(context)
          ?.showSnackBar(SnackBar(content: Text(label)));
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          SnackBar(content: Text('Не удалось изменить статус: $e')),
        );
      }
    } finally {
      if (mounted) setState(() => _bookmarkBusy = false);
    }
  }

  Future<void> _toggleBookmark(
    MediaCard card, {
    String listType = LibraryRepository.listFavorite,
  }) async {
    final library = widget.library;
    if (library == null || _bookmarkBusy) return;
    setState(() => _bookmarkBusy = true);
    final isFavorite = listType == LibraryRepository.listFavorite;
    try {
      final added = await library.toggleBookmark(
        profileType: widget.profileType,
        mediaId: card.id,
        title: card.title,
        mediaType: card.mediaType,
        posterUrl: card.posterUrl,
        category: card.category,
        imdbId: card.imdbId,
        year: card.year,
        listType: listType,
      );
      if (!mounted) return;
      setState(() {
        if (isFavorite) {
          _bookmarked = added;
          if (added) _inWatchlist = false;
        } else {
          _inWatchlist = added;
          if (added) _bookmarked = false;
        }
      });
      widget.onLibraryChanged?.call();
      final label = isFavorite ? 'избранное' : '«Смотреть позже»';
      final messenger = ScaffoldMessenger.maybeOf(context);
      messenger?.showSnackBar(
        SnackBar(
          content: Text(added ? 'Добавлено в $label' : 'Удалено из $label'),
        ),
      );
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          SnackBar(content: Text('Не удалось изменить список: $e')),
        );
      }
    } finally {
      if (mounted) setState(() => _bookmarkBusy = false);
    }
  }

  void _applyEpisode(MediaCard card) {
    final season = int.tryParse(_seasonController.text.trim()) ?? 0;
    final episode = int.tryParse(_episodeController.text.trim()) ?? 0;
    if (season <= 0 || episode <= 0) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('Укажите сезон и серию положительными числами'),
        ),
      );
      return;
    }
    widget.controller.resolveCard(card, season: season, episode: episode);
    unawaited(_loadLibraryState());
  }

  List<int> _visibleStreamIndices(List<StreamOption> streams) {
    final indices = <int>[];
    for (var i = 0; i < streams.length; i++) {
      final option = streams[i];
      final matches = switch (_streamFilter) {
        'ru' => option.hasRuSubs || option.hasRuVoice,
        'torrent' => option.isTorrent,
        'online' => !option.isTorrent,
        _ => true,
      };
      if (matches) indices.add(i);
    }
    return indices;
  }

  int get _selectedSeason => int.tryParse(_seasonController.text.trim()) ?? 0;
  int get _selectedEpisode => int.tryParse(_episodeController.text.trim()) ?? 0;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: widget.controller,
      builder: (context, _) {
        final controller = widget.controller;
        final card = controller.selectedCard;
        if (card == null) {
          return const SizedBox(
            height: 120,
            child: Center(child: Text('Карточка закрыта')),
          );
        }
        final theme = Theme.of(context);
        final isSeries = _seriesTypes.contains(card.mediaType);
        final sources = controller.streams
            .map(PlayableSource.fromStreamOption)
            .toList(growable: false);
        final cardSource = CardSource.forId(card.id);
        final canTranslate =
            widget.localizationController != null &&
            (needsRussianTranslation(card.title) ||
                needsRussianTranslation(card.overview));
        final hasTranslation =
            _translatedTitle != null || _translatedOverview != null;
        final shownTitle = _showTranslation && _translatedTitle != null
            ? _translatedTitle!
            : card.title;
        final originalOverview = card.overview.trim();
        final shownOverview = _showTranslation && _translatedOverview != null
            ? _translatedOverview!
            : originalOverview;
        return SafeArea(
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.of(context).size.height * 0.9,
            ),
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
              children: [
                if (card.hasBackdrop)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(18),
                      child: SizedBox(
                        height: 150,
                        child: Stack(
                          fit: StackFit.expand,
                          children: [
                            Image.network(
                              card.backdropUrl,
                              fit: BoxFit.cover,
                              errorBuilder: (_, _, _) =>
                                  const SizedBox.shrink(),
                            ),
                            const DecoratedBox(
                              decoration: BoxDecoration(
                                gradient: LinearGradient(
                                  begin: Alignment.topCenter,
                                  end: Alignment.bottomCenter,
                                  stops: [0.3, 1.0],
                                  colors: [
                                    Color(0x11000000),
                                    Color(0xE608090E),
                                  ],
                                ),
                              ),
                            ),
                            if (card.genres.isNotEmpty)
                              Positioned(
                                left: 12,
                                bottom: 10,
                                right: 12,
                                child: Wrap(
                                  spacing: 6,
                                  runSpacing: 4,
                                  children: [
                                    for (final genre in card.genres.take(4))
                                      MetaBadge(label: genre),
                                  ],
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                  ),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            shownTitle,
                            key: const ValueKey('card-title-text'),
                            style: theme.textTheme.titleLarge?.copyWith(
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                          const SizedBox(height: 4),
                          Text(
                            [
                              card.typeLabel,
                              if (card.year > 0) '${card.year}',
                              if (card.ageRating.isNotEmpty) card.ageRating,
                              if (card.displayRating > 0)
                                '★ ${card.displayRating.toStringAsFixed(1)}',
                            ].join(' • '),
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                            ),
                          ),
                          if (card.originalTitle.isNotEmpty &&
                              card.originalTitle != card.title) ...[
                            const SizedBox(height: 2),
                            Text(
                              card.originalTitle,
                              style: theme.textTheme.bodySmall,
                            ),
                          ],
                          if (hasTranslation) ...[
                            const SizedBox(height: 4),
                            TextButton.icon(
                              key: const ValueKey('detail-translation-toggle'),
                              onPressed: () => setState(
                                () => _showTranslation = !_showTranslation,
                              ),
                              icon: const Icon(Icons.translate, size: 16),
                              label: Text(
                                _showTranslation ? 'Оригинал' : 'Перевод',
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                    if (widget.library != null)
                      IconButton(
                        key: const ValueKey('card-bookmark-button'),
                        tooltip: _bookmarked
                            ? 'Удалить из избранного'
                            : 'Добавить в избранное',
                        onPressed: _bookmarkBusy
                            ? null
                            : () => unawaited(_toggleBookmark(card)),
                        icon: Icon(
                          _bookmarked ? Icons.bookmark : Icons.bookmark_border,
                        ),
                      ),
                    if (widget.library != null)
                      IconButton(
                        key: const ValueKey('card-watchlist-button'),
                        tooltip: _inWatchlist
                            ? 'Убрать из «Смотреть позже»'
                            : 'Смотреть позже',
                        onPressed: _bookmarkBusy
                            ? null
                            : () => unawaited(
                                _toggleBookmark(
                                  card,
                                  listType: LibraryRepository.listWatchlist,
                                ),
                              ),
                        icon: Icon(
                          _inWatchlist
                              ? Icons.watch_later
                              : Icons.watch_later_outlined,
                        ),
                      ),
                    IconButton(
                      tooltip: 'Закрыть',
                      icon: const Icon(Icons.close),
                      onPressed: widget.onClose,
                    ),
                  ],
                ),
                if (_progressPositionMs > 5000)
                  Container(
                    margin: const EdgeInsets.only(top: 8),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 7,
                    ),
                    decoration: BoxDecoration(
                      color: theme.colorScheme.secondaryContainer.withValues(
                        alpha: 0.7,
                      ),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.play_circle_outline,
                          size: 18,
                          color: theme.colorScheme.onSecondaryContainer,
                        ),
                        const SizedBox(width: 6),
                        Flexible(
                          child: Text(
                            'Вы остановились на '
                            '${formatPlaybackTime(Duration(milliseconds: _progressPositionMs))}',
                            style: theme.textTheme.labelMedium?.copyWith(
                              color: theme.colorScheme.onSecondaryContainer,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                if (widget.library != null) ...[
                  const SizedBox(height: 10),
                  Row(
                    children: [
                      Icon(
                        Icons.flag_outlined,
                        size: 18,
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                      const SizedBox(width: 6),
                      Expanded(
                        child: Text(
                          'В библиотеке: ${_status.isEmpty ? 'без статуса' : LibraryRepository.statusLabel(_status)}',
                          key: const ValueKey('card-status-label'),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelLarge?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 6),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final status in LibraryRepository.statusValues)
                        ChoiceChip(
                          key: ValueKey('card-status-$status'),
                          label: Text(LibraryRepository.statusLabel(status)),
                          selected: _status == status,
                          onSelected: _bookmarkBusy
                              ? null
                              : (_) => unawaited(_setStatus(card, status)),
                        ),
                    ],
                  ),
                ],
                if (card.genres.isNotEmpty && !card.hasBackdrop) ...[
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final genre in card.genres.take(5))
                        MetaBadge(label: genre),
                    ],
                  ),
                ],
                if (cardSource != null) ...[
                  const SizedBox(height: 10),
                  Row(
                    children: [
                      Icon(
                        cardSource.icon,
                        size: 16,
                        color: cardSource.color(context),
                      ),
                      const SizedBox(width: 6),
                      Flexible(
                        child: Text(
                          'Источник: ${cardSource.label}',
                          key: const ValueKey('card-source-label'),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelMedium?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                    ],
                  ),
                ],
                if (canTranslate) ...[
                  const SizedBox(height: 8),
                  if (_translating) ...[
                    const LinearProgressIndicator(
                      key: ValueKey('detail-translate-progress'),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      'Перевод описания…',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ] else if (_translationError != null) ...[
                    Text(
                      _translationError!,
                      key: const ValueKey('detail-translate-error'),
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.error,
                      ),
                    ),
                    const SizedBox(height: 4),
                    OutlinedButton.icon(
                      key: const ValueKey('detail-translate-retry'),
                      onPressed: () => unawaited(_translate(auto: false)),
                      icon: const Icon(Icons.refresh, size: 18),
                      label: const Text('Повторить'),
                    ),
                  ] else if (!hasTranslation) ...[
                    OutlinedButton.icon(
                      key: const ValueKey('detail-translate-button'),
                      onPressed: () => unawaited(_translate(auto: false)),
                      icon: const Icon(Icons.translate, size: 18),
                      label: const Text('Перевести на русский'),
                    ),
                  ],
                ],
                if (shownOverview.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(
                    shownOverview,
                    key: const ValueKey('card-overview-text'),
                    maxLines: 6,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                      height: 1.35,
                    ),
                  ),
                ],
                const SizedBox(height: 8),
                if (isSeries) ...[
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      SizedBox(
                        width: 92,
                        child: TextField(
                          controller: _seasonController,
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(
                            labelText: 'Сезон',
                            isDense: true,
                            border: OutlineInputBorder(),
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                      SizedBox(
                        width: 92,
                        child: TextField(
                          controller: _episodeController,
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(
                            labelText: 'Серия',
                            isDense: true,
                            border: OutlineInputBorder(),
                          ),
                          onSubmitted: (_) => _applyEpisode(card),
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: controller.resolving
                              ? null
                              : () => _applyEpisode(card),
                          icon: const Icon(Icons.refresh, size: 18),
                          label: const Text('Найти потоки'),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                ],
                if (widget.localizationAvailable) ...[
                  if (controller.selectedNeedsLocalization &&
                      !controller.resolving)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 8),
                      child: Text(
                        'Русская озвучка или субтитры не найдены в потоках — '
                        'включите RU-локализацию.',
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: theme.colorScheme.error,
                        ),
                      ),
                    ),
                  FilledButton.tonalIcon(
                    onPressed: () => widget.onOpenLocalization(card),
                    icon: const Icon(Icons.translate),
                    label: const Text('RU-локализация (субтитры / голос)'),
                  ),
                  const SizedBox(height: 12),
                ],
                if (controller.resolving)
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 16),
                    child: Column(
                      children: [
                        LinearProgressIndicator(),
                        SizedBox(height: 8),
                        Text('Подбор потоков…'),
                      ],
                    ),
                  ),
                if (!controller.resolving && controller.streamError != null)
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.all(12),
                    margin: const EdgeInsets.only(bottom: 8),
                    decoration: BoxDecoration(
                      color: theme.colorScheme.errorContainer,
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Text(
                      controller.streamError!,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: theme.colorScheme.onErrorContainer,
                      ),
                    ),
                  ),
                if (!controller.resolving &&
                    controller.streams.isEmpty &&
                    controller.streamError == null)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    child: Text(
                      'Потоки не найдены. Можно сгенерировать русские субтитры '
                      'или озвучку по субтитрам.',
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                if (!controller.resolving && controller.streams.length > 1) ...[
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final entry in const [
                        ('all', 'Все'),
                        ('ru', 'С RU'),
                        ('torrent', 'Торренты'),
                        ('online', 'Онлайн'),
                      ])
                        ChoiceChip(
                          key: ValueKey('stream-filter-${entry.$1}'),
                          label: Text(entry.$2),
                          selected: _streamFilter == entry.$1,
                          onSelected: (_) =>
                              setState(() => _streamFilter = entry.$1),
                        ),
                    ],
                  ),
                  const SizedBox(height: 8),
                ],
                for (final index in _visibleStreamIndices(
                  controller.streams,
                ).where((index) => index < 30))
                  _buildStreamCard(
                    context,
                    theme,
                    card,
                    controller.streams[index],
                    sources,
                    index,
                  ),
                if (controller.relatedLoading)
                  const Padding(
                    padding: EdgeInsets.only(top: 8, bottom: 4),
                    child: Row(
                      children: [
                        SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        ),
                        SizedBox(width: 8),
                        Text('Подбираем похожее…'),
                      ],
                    ),
                  ),
                if (!controller.relatedLoading &&
                    controller.related.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  const Divider(),
                  const SizedBox(height: 12),
                  SectionHeader(title: 'Похожее'),
                  const SizedBox(height: 10),
                  SizedBox(
                    height: 232,
                    child: ListView.separated(
                      scrollDirection: Axis.horizontal,
                      itemCount: controller.related.length,
                      separatorBuilder: (_, _) => const SizedBox(width: 12),
                      itemBuilder: (context, index) {
                        final relatedCard = controller.related[index];
                        return MediaPosterCard(
                          key: ValueKey('related-${relatedCard.id}'),
                          card: relatedCard,
                          width: 122,
                          artworkHeight: 172,
                          meta: [
                            relatedCard.typeLabel,
                            if (relatedCard.year > 0) '${relatedCard.year}',
                          ].join(' • '),
                          onTap: () => widget.onOpenCard(relatedCard),
                        );
                      },
                    ),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    );
  }

  void _playSource(MediaCard card, List<PlayableSource> sources, int index) {
    final isSeries = _seriesTypes.contains(card.mediaType);
    widget.onPlay(
      PlaybackRequest(
        card: card,
        sources: sources,
        initialIndex: index,
        season: isSeries ? _selectedSeason : 0,
        episode: isSeries ? _selectedEpisode : 0,
        profileType: widget.profileType,
      ),
    );
  }

  Widget _buildStreamCard(
    BuildContext context,
    ThemeData theme,
    MediaCard card,
    StreamOption option,
    List<PlayableSource> sources,
    int index,
  ) {
    final playable = PlayableSource.fromStreamOption(option).canPlay;
    final copyValue = (option.magnetUri?.trim().isNotEmpty ?? false)
        ? option.magnetUri!.trim()
        : option.playUrl.trim();
    return Card(
      margin: const EdgeInsets.only(bottom: 8),
      child: Padding(
        padding: const EdgeInsets.all(10),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              option.title.isEmpty ? option.sourceId : option.title,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodyMedium?.copyWith(
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(height: 4),
            Wrap(
              spacing: 6,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                Chip(
                  visualDensity: VisualDensity.compact,
                  label: Text(option.providerName),
                ),
                Chip(
                  visualDensity: VisualDensity.compact,
                  label: Text('${option.sourceType} ${option.quality}'),
                ),
                if (option.seeders != null)
                  Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('сиды ${option.seeders}'),
                  ),
                if (option.hasRuSubs)
                  const Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('RU субтитры'),
                  ),
                if (option.hasRuVoice)
                  Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('RU: ${option.voiceStudio}'),
                  ),
                if (option.sizeBytes > 0)
                  Text(
                    _sizeLabel(option.sizeBytes),
                    style: theme.textTheme.bodySmall,
                  ),
              ],
            ),
            const SizedBox(height: 4),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                if (widget.downloadsAvailable && widget.onDownload != null)
                  IconButton(
                    tooltip: 'Скачать для офлайна',
                    onPressed: playable && !widget.controller.resolving
                        ? () => widget.onDownload!(option)
                        : null,
                    icon: const Icon(Icons.download_outlined, size: 20),
                  ),
                if (copyValue.isNotEmpty)
                  IconButton(
                    tooltip: 'Копировать ссылку',
                    onPressed: () =>
                        _copy(context, 'Ссылка на поток', copyValue),
                    icon: const Icon(Icons.copy_outlined, size: 20),
                  ),
                const SizedBox(width: 4),
                FilledButton.icon(
                  onPressed: playable && !widget.controller.resolving
                      ? () => _playSource(card, sources, index)
                      : null,
                  icon: const Icon(Icons.play_arrow_rounded, size: 18),
                  label: Text(playable ? 'Смотреть' : 'Нет ссылки'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _copy(BuildContext context, String label, String value) async {
    if (value.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: value));
    if (!context.mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text('$label скопирована')));
  }

  static String _sizeLabel(int bytes) {
    if (bytes <= 0) return '';
    const gb = 1024 * 1024 * 1024;
    const mb = 1024 * 1024;
    if (bytes >= gb) return '${(bytes / gb).toStringAsFixed(2)} ГБ';
    return '${(bytes / mb).toStringAsFixed(0)} МБ';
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
