import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../api/omni_hub_client.dart';
import '../core/app_config.dart';
import '../data/app_database.dart'
    show Bookmark, DownloadTask, WatchProgressData;
import '../data/library_repository.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/downloads_screen.dart';
import '../features/iptv/iptv_api.dart';
import '../features/iptv/iptv_controller.dart';
import '../features/iptv/iptv_screen.dart';
import '../features/localization/localization_clip_cache.dart';
import '../features/localization/localization_controller.dart';
import '../features/localization/localization_screen.dart';
import '../features/player/media_kit_backend.dart';
import '../features/player/playback_backend.dart';
import '../features/player/player_controller.dart';
import '../features/player/player_screen.dart';
import '../features/profiles/pin_dialogs.dart';
import '../features/profiles/profile_controller.dart';
import '../features/vault/vault_controller.dart';
import '../features/vault/vault_screen.dart';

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
  });

  final VoidCallback onOpenSettings;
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
  List<WatchProgressData> _continueWatching = const [];
  List<Bookmark> _bookmarks = const [];
  String _libraryProfile = 'standard';
  bool _libraryLoading = false;
  IptvController? _iptv;
  LocalizationClipCache? _clipCache;
  int _hiddenVaultTaps = 0;
  Timer? _hiddenVaultTimer;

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
    _libraryProfile = widget.catalogController?.profileType ?? 'standard';
    unawaited(_reloadLibrary());
  }

  @override
  void didUpdateWidget(covariant HomeScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.catalogController != widget.catalogController) {
      oldWidget.catalogController?.removeListener(_onCatalogChanged);
      widget.catalogController?.addListener(_onCatalogChanged);
      _libraryProfile = widget.catalogController?.profileType ?? 'standard';
      unawaited(_reloadLibrary());
    }
    if (oldWidget.library != widget.library) {
      _clipCache = null;
      unawaited(_reloadLibrary());
    }
  }

  @override
  void dispose() {
    widget.catalogController?.removeListener(_onCatalogChanged);
    _hiddenVaultTimer?.cancel();
    _searchController.dispose();
    _searchFocus.dispose();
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
    final profile = widget.catalogController?.profileType ?? 'standard';
    if (profile != _libraryProfile) {
      _libraryProfile = profile;
      unawaited(_reloadLibrary());
      unawaited(widget.downloads?.setProfile(profile) ?? Future<void>.value());
    }
  }

  Future<void> _reloadLibrary() async {
    final library = widget.library;
    final profile = widget.catalogController?.profileType ?? _libraryProfile;
    _libraryProfile = profile;
    if (library == null) return;
    if (mounted) setState(() => _libraryLoading = true);
    try {
      final progress = await library.recentProgress(
        profile,
        limit: 12,
        minPositionMs: 5000,
      );
      final bookmarks = await library.listBookmarks(profile, limit: 24);
      if (!mounted) return;
      if (profile != _libraryProfile) return;
      setState(() {
        _continueWatching = progress;
        _bookmarks = bookmarks;
        _libraryLoading = false;
      });
    } catch (_) {
      if (mounted) setState(() => _libraryLoading = false);
    }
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

  void _openCard(MediaCard card, {int season = 0, int episode = 0}) {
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
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (sheetContext) => _CardSheet(
        controller: controller,
        localizationAvailable: widget.localizationController != null,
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
        downloadsAvailable: widget.downloads?.supported ?? false,
        onDownload: (option) => _downloadStream(card, option),
        onLibraryChanged: _reloadLibrary,
      ),
    ).whenComplete(() {
      if (controller.selectedCard?.id == card.id) {
        controller.closeCard();
      }
    });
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
          saveHistory: false,
          autoLocalize: false,
        ),
      ),
    );
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => PlayerScreen(controller: controller),
      ),
    );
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
    return widget.playerControllerBuilder?.call() ??
        PlayerController(
          api: catalog.api,
          localizationApi: loc.api,
          hub: loc,
          library: widget.library,
          clipCache: clipCache,
          backendFactory: () => MediaKitBackend(video: true),
          voiceBackendFactory: () => MediaKitBackend(video: false),
        );
  }

  Future<void> _openPlayer(PlaybackRequest request) async {
    final controller = await _newPlayerController();
    if (!mounted || controller == null) return;
    unawaited(controller.open(request));
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => PlayerScreen(controller: controller),
      ),
    );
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
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 20, 20, 32),
        physics: const AlwaysScrollableScrollPhysics(),
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTap: _registerHiddenTitleTap,
                      child: Text(
                        _kidsMode ? 'Детский режим' : 'OmniCinema',
                        style: theme.textTheme.headlineMedium?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    const SizedBox(height: 4),
                    Text(
                      _kidsMode
                          ? 'Только безопасный контент для детей.'
                          : 'Каталог, поиск и потоки из вашего Go Hub.',
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              if (_kidsMode && widget.profiles != null)
                IconButton.filledTonal(
                  tooltip: 'Выйти из детского режима',
                  onPressed: () => unawaited(_exitKids()),
                  icon: const Icon(Icons.lock_outline),
                )
              else ...[
                if (!_kidsMode && widget.downloads != null)
                  IconButton.filledTonal(
                    tooltip: 'Офлайн-загрузки',
                    onPressed: () => unawaited(_openDownloads()),
                    icon: const Icon(Icons.download_outlined),
                  ),
                if (!_kidsMode &&
                    widget.catalogController != null &&
                    widget.localizationController != null) ...[
                  const SizedBox(width: 6),
                  IconButton.filledTonal(
                    tooltip: 'IPTV и EPG',
                    onPressed: () => unawaited(_openIptv()),
                    icon: const Icon(Icons.live_tv_outlined),
                  ),
                ],
                if (!_kidsMode && widget.localizationController != null) ...[
                  const SizedBox(width: 6),
                  IconButton.filledTonal(
                    tooltip: 'RU-локализация',
                    onPressed: () => _openLocalization(null),
                    icon: const Icon(Icons.translate),
                  ),
                ],
              ],
            ],
          ),
          const SizedBox(height: 16),
          if (!c.connected)
            _connectCard(context)
          else ...[
            _buildSearchBar(context, c),
            const SizedBox(height: 12),
            _buildFilters(context, c),
            if (c.error != null) ...[
              const SizedBox(height: 12),
              _banner(context, c.error!, isError: true),
            ],
            if (c.loading || c.searching) ...[
              const SizedBox(height: 12),
              const LinearProgressIndicator(),
            ],
            const SizedBox(height: 16),
            if (showingSearch)
              _buildSearchResults(context, c)
            else ...[
              _buildLibrarySections(context, c),
              _buildShelves(context, c),
            ],
          ],
        ],
      ),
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

  Widget _buildSearchBar(BuildContext context, CatalogController c) {
    return TextField(
      controller: _searchController,
      focusNode: _searchFocus,
      textInputAction: TextInputAction.search,
      onSubmitted: (value) => c.search(value),
      decoration: InputDecoration(
        hintText: _kidsMode
            ? 'Поиск мультфильмов и детских сериалов…'
            : 'Поиск фильмов, сериалов, дорам, концертов…',
        prefixIcon: const Icon(Icons.search),
        border: const OutlineInputBorder(),
        suffixIcon: c.searchQuery.isNotEmpty
            ? IconButton(
                tooltip: 'Очистить',
                icon: const Icon(Icons.close),
                onPressed: () {
                  _searchController.clear();
                  c.clearSearch();
                },
              )
            : IconButton(
                tooltip: 'Найти',
                icon: const Icon(Icons.arrow_forward),
                onPressed: () => c.search(_searchController.text),
              ),
      ),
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

  Widget _buildSearchResults(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    if (c.searching && c.searchResults.isEmpty) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 24),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    if (c.searchResults.isEmpty) {
      return _emptyState(
        context,
        icon: Icons.search_off,
        title: 'Ничего не найдено',
        subtitle: 'Попробуйте другое название, профиль или категорию.',
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          'Результаты поиска: ${c.searchResults.length}',
          style: theme.textTheme.titleMedium?.copyWith(
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 8),
        for (final card in c.searchResults)
          Card(
            margin: const EdgeInsets.only(bottom: 8),
            child: ListTile(
              leading: _poster(context, card, width: 44, height: 64),
              title: Text(
                card.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(_cardMeta(card)),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => _openCard(card),
            ),
          ),
      ],
    );
  }

  Widget _buildLibrarySections(BuildContext context, CatalogController c) {
    if (widget.library == null) return const SizedBox.shrink();
    final theme = Theme.of(context);
    final sections = <Widget>[];
    if (_libraryLoading && _continueWatching.isEmpty && _bookmarks.isEmpty) {
      return const Padding(
        padding: EdgeInsets.only(bottom: 12),
        child: LinearProgressIndicator(),
      );
    }
    if (_continueWatching.isNotEmpty) {
      sections.add(
        Padding(
          padding: const EdgeInsets.only(bottom: 18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Продолжить просмотр',
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 10),
              SizedBox(
                height: 250,
                child: ListView.separated(
                  scrollDirection: Axis.horizontal,
                  itemCount: _continueWatching.length,
                  separatorBuilder: (_, _) => const SizedBox(width: 12),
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
                    return SizedBox(
                      width: 132,
                      child: InkWell(
                        borderRadius: BorderRadius.circular(10),
                        onTap: () => _openCard(card),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            _poster(context, card, width: 132, height: 186),
                            const SizedBox(height: 4),
                            ClipRRect(
                              borderRadius: BorderRadius.circular(4),
                              child: LinearProgressIndicator(
                                value: progress,
                                minHeight: 4,
                              ),
                            ),
                            const SizedBox(height: 4),
                            Text(
                              card.title,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.bodySmall?.copyWith(
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            Text(
                              progress > 0
                                  ? 'Осталось ${formatPlaybackTime(remaining)}'
                                  : 'Продолжить',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: theme.colorScheme.onSurfaceVariant,
                              ),
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
              ),
            ],
          ),
        ),
      );
    }
    if (_bookmarks.isNotEmpty) {
      sections.add(
        Padding(
          padding: const EdgeInsets.only(bottom: 18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Избранное',
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 10),
              SizedBox(
                height: 222,
                child: ListView.separated(
                  scrollDirection: Axis.horizontal,
                  itemCount: _bookmarks.length,
                  separatorBuilder: (_, _) => const SizedBox(width: 12),
                  itemBuilder: (context, index) {
                    final card = _cardFromBookmark(_bookmarks[index]);
                    return SizedBox(
                      width: 132,
                      child: InkWell(
                        borderRadius: BorderRadius.circular(10),
                        onTap: () => _openCard(card),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            _poster(context, card, width: 132, height: 186),
                            const SizedBox(height: 6),
                            Text(
                              card.title,
                              maxLines: 2,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.bodySmall?.copyWith(
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
              ),
            ],
          ),
        ),
      );
    }
    if (sections.isEmpty) return const SizedBox.shrink();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: sections,
    );
  }

  Widget _buildShelves(BuildContext context, CatalogController c) {
    final theme = Theme.of(context);
    if (c.loading && c.shelves.isEmpty) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 32),
        child: Center(child: CircularProgressIndicator()),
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
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        for (final shelf in c.shelves)
          Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        shelf.title,
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    Text(
                      '${shelf.items.length}',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                SizedBox(
                  height: _kidsMode ? 306 : 228,
                  child: ListView.separated(
                    scrollDirection: Axis.horizontal,
                    itemCount: shelf.items.length,
                    separatorBuilder: (_, _) => const SizedBox(width: 12),
                    itemBuilder: (context, index) {
                      final card = shelf.items[index];
                      final cardWidth = _kidsMode ? 168.0 : 132.0;
                      final posterHeight = _kidsMode ? 240.0 : 186.0;
                      return SizedBox(
                        width: cardWidth,
                        child: InkWell(
                          borderRadius: BorderRadius.circular(10),
                          onTap: () => _openCard(card),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              _poster(
                                context,
                                card,
                                width: cardWidth,
                                height: posterHeight,
                              ),
                              const SizedBox(height: 6),
                              Text(
                                card.title,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style:
                                    (_kidsMode
                                            ? theme.textTheme.bodyMedium
                                            : theme.textTheme.bodySmall)
                                        ?.copyWith(fontWeight: FontWeight.w600),
                              ),
                            ],
                          ),
                        ),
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

  Widget _poster(
    BuildContext context,
    MediaCard card, {
    required double width,
    required double height,
  }) {
    final theme = Theme.of(context);
    final placeholder = Container(
      width: width,
      height: height,
      color: theme.colorScheme.surfaceContainerHighest,
      alignment: Alignment.center,
      child: Icon(
        card.mediaType == 'concert' || card.mediaType == 'clip'
            ? Icons.music_video_outlined
            : Icons.movie_outlined,
        color: theme.colorScheme.onSurfaceVariant,
      ),
    );
    return ClipRRect(
      borderRadius: BorderRadius.circular(10),
      child: card.hasPoster
          ? Image.network(
              card.posterUrl,
              width: width,
              height: height,
              fit: BoxFit.cover,
              errorBuilder: (_, _, _) => placeholder,
            )
          : placeholder,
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

class _CardSheet extends StatefulWidget {
  const _CardSheet({
    required this.controller,
    required this.localizationAvailable,
    required this.profileType,
    required this.initialSeason,
    required this.initialEpisode,
    required this.onClose,
    required this.onOpenLocalization,
    required this.onPlay,
    this.library,
    this.onLibraryChanged,
    this.downloadsAvailable = false,
    this.onDownload,
  });

  final CatalogController controller;
  final bool localizationAvailable;
  final String profileType;
  final int initialSeason;
  final int initialEpisode;
  final LibraryRepository? library;
  final VoidCallback onClose;
  final ValueChanged<MediaCard> onOpenLocalization;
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
  bool _bookmarkBusy = false;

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
    _loadBookmark();
  }

  @override
  void dispose() {
    _seasonController.dispose();
    _episodeController.dispose();
    super.dispose();
  }

  Future<void> _loadBookmark() async {
    final library = widget.library;
    final card = widget.controller.selectedCard;
    if (library == null || card == null) return;
    try {
      final value = await library.isBookmarked(widget.profileType, card.id);
      if (mounted) setState(() => _bookmarked = value);
    } catch (_) {
      // local storage errors do not block the card
    }
  }

  Future<void> _toggleBookmark(MediaCard card) async {
    final library = widget.library;
    if (library == null || _bookmarkBusy) return;
    setState(() => _bookmarkBusy = true);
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
      );
      if (!mounted) return;
      setState(() => _bookmarked = added);
      widget.onLibraryChanged?.call();
      final messenger = ScaffoldMessenger.maybeOf(context);
      messenger?.showSnackBar(
        SnackBar(
          content: Text(
            added ? 'Добавлено в избранное' : 'Удалено из избранного',
          ),
        ),
      );
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          SnackBar(content: Text('Не удалось изменить избранное: $e')),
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
        return SafeArea(
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.of(context).size.height * 0.86,
            ),
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            card.title,
                            style: theme.textTheme.titleLarge?.copyWith(
                              fontWeight: FontWeight.w700,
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
                        ],
                      ),
                    ),
                    if (widget.library != null)
                      IconButton(
                        tooltip: _bookmarked
                            ? 'Удалить из избранного'
                            : 'Добавить в избранное',
                        onPressed: _bookmarkBusy
                            ? null
                            : () => _toggleBookmark(card),
                        icon: Icon(
                          _bookmarked ? Icons.bookmark : Icons.bookmark_border,
                        ),
                      ),
                    IconButton(
                      tooltip: 'Закрыть',
                      icon: const Icon(Icons.close),
                      onPressed: widget.onClose,
                    ),
                  ],
                ),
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
                for (
                  var index = 0;
                  index < controller.streams.length && index < 30;
                  index++
                )
                  _buildStreamCard(
                    context,
                    theme,
                    card,
                    controller.streams[index],
                    sources,
                    index,
                  ),
              ],
            ),
          ),
        );
      },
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
    final isSeries = _seriesTypes.contains(card.mediaType);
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
                      ? () {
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
