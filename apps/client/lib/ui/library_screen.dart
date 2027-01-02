import 'dart:async';
import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import '../data/app_database.dart' show Bookmark, WatchProgressData;
import '../data/library_repository.dart';
import '../features/player/playback_backend.dart' show formatPlaybackTime;
import '../features/settings/playback_preferences.dart';
import 'ambient_background.dart';
import 'collections_screen.dart';
import 'design_tokens.dart';
import 'layout_detector.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';

enum _LibraryMode { continueWatching, history, favorites, watchLater, statuses }

enum _LibrarySort { newest, title }

/// Full personal library: continue watching, watch history, favorites,
/// "watch later" and viewing statuses — profile-scoped, offline-first (Drift),
/// with JSON export/import and user collections.
class LibraryScreen extends StatefulWidget {
  const LibraryScreen({
    super.key,
    required this.library,
    required this.profileType,
    required this.onOpenCard,
    this.playbackPreferencesStore,
  });

  final LibraryRepository library;
  final String profileType;
  final Future<void> Function(MediaCard card, int season, int episode)
  onOpenCard;

  /// Optional playback settings store: exported with the library and updated
  /// from an imported `playback_preferences` section.
  final PlaybackPreferencesStore? playbackPreferencesStore;

  @override
  State<LibraryScreen> createState() => _LibraryScreenState();
}

class _LibraryScreenState extends State<LibraryScreen> {
  static const double _listMaxWidth = 1080;

  _LibraryMode _mode = _LibraryMode.continueWatching;
  List<WatchProgressData> _continue = const [];
  List<WatchProgressData> _history = const [];
  List<Bookmark> _favorites = const [];
  List<Bookmark> _watchlist = const [];
  List<Bookmark> _statusEntries = const [];
  String _statusFilter = LibraryRepository.statusNone;
  _LibrarySort _sort = _LibrarySort.newest;
  String _query = '';
  final _searchController = TextEditingController();
  bool _loading = true;
  bool _transferBusy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void didUpdateWidget(covariant LibraryScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.profileType != widget.profileType ||
        !identical(oldWidget.library, widget.library)) {
      unawaited(_load());
    }
  }

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  /// Case-insensitive title normalization for search/sort (ё → е).
  static String _normalizeTitle(String value) =>
      value.trim().toLowerCase().replaceAll('ё', 'е');

  bool _matchesSearch(String title) {
    final query = _normalizeTitle(_query);
    if (query.isEmpty) return true;
    return _normalizeTitle(title).contains(query);
  }

  void _resetSearch() {
    _searchController.clear();
    if (_query.isEmpty) return;
    setState(() => _query = '');
  }

  bool _isLargeLayout(BuildContext context) {
    final size = MediaQuery.sizeOf(context);
    final device = LayoutDetector.detect(
      size: size,
      isTv: AppConfig.isTvVariant,
    );
    return device == DeviceType.tv || size.width >= 1440;
  }

  List<WatchProgressData> _visibleProgress(List<WatchProgressData> entries) {
    final list = entries
        .where((entry) => _matchesSearch(entry.title))
        .toList(growable: false);
    final sorted = List<WatchProgressData>.of(list);
    sorted.sort((a, b) {
      switch (_sort) {
        case _LibrarySort.title:
          final byTitle = _normalizeTitle(a.title)
              .compareTo(_normalizeTitle(b.title));
          return byTitle != 0 ? byTitle : b.updatedAt.compareTo(a.updatedAt);
        case _LibrarySort.newest:
          final byUpdated = b.updatedAt.compareTo(a.updatedAt);
          return byUpdated != 0
              ? byUpdated
              : _normalizeTitle(a.title).compareTo(_normalizeTitle(b.title));
      }
    });
    return sorted;
  }

  List<Bookmark> _visibleBookmarks(List<Bookmark> entries) {
    final sorted = entries
        .where((entry) => _matchesSearch(entry.title))
        .toList();
    sorted.sort((a, b) {
      switch (_sort) {
        case _LibrarySort.title:
          final byTitle = _normalizeTitle(a.title)
              .compareTo(_normalizeTitle(b.title));
          return byTitle != 0 ? byTitle : a.createdAt.compareTo(b.createdAt);
        case _LibrarySort.newest:
          final byCreated = b.createdAt.compareTo(a.createdAt);
          return byCreated != 0
              ? byCreated
              : _normalizeTitle(a.title).compareTo(_normalizeTitle(b.title));
      }
    });
    return sorted;
  }

  /// Number of distinct titles present anywhere in the library.
  int get _libraryTitleCount {
    final ids = <String>{};
    void collectProgress(List<WatchProgressData> entries) {
      for (final entry in entries) {
        if (entry.mediaId.isNotEmpty) ids.add(entry.mediaId);
      }
    }

    void collectBookmarks(List<Bookmark> entries) {
      for (final entry in entries) {
        if (entry.mediaId.isNotEmpty) ids.add(entry.mediaId);
      }
    }

    collectProgress(_continue);
    collectProgress(_history);
    collectBookmarks(_favorites);
    collectBookmarks(_watchlist);
    collectBookmarks(_statusEntries);
    return ids.length;
  }

  static String _titlesWord(int count) {
    final mod10 = count % 10;
    final mod100 = count % 100;
    if (mod10 == 1 && mod100 != 11) return 'тайтл';
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
      return 'тайтла';
    }
    return 'тайтлов';
  }

  String get _summaryText {
    final total = _libraryTitleCount;
    return 'В библиотеке: $total ${_titlesWord(total)} • '
        '${_continue.length} в процессе';
  }

  Future<void> _load() async {
    if (mounted) setState(() => _loading = true);
    try {
      final results = await Future.wait([
        widget.library.recentProgress(
          widget.profileType,
          limit: 60,
          minPositionMs: 5000,
        ),
        widget.library.recentProgress(
          widget.profileType,
          limit: 200,
          minPositionMs: 1,
        ),
        widget.library.listBookmarks(
          widget.profileType,
          limit: 200,
          listType: LibraryRepository.listFavorite,
        ),
        widget.library.listBookmarks(
          widget.profileType,
          limit: 200,
          listType: LibraryRepository.listWatchlist,
        ),
        widget.library.listBookmarks(
          widget.profileType,
          limit: 500,
          withStatusOnly: true,
        ),
      ]);
      if (!mounted) return;
      setState(() {
        _continue = results[0] as List<WatchProgressData>;
        _history = results[1] as List<WatchProgressData>;
        _favorites = results[2] as List<Bookmark>;
        _watchlist = results[3] as List<Bookmark>;
        _statusEntries = results[4] as List<Bookmark>;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = 'Не удалось загрузить библиотеку: $e';
      });
    }
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  static (int, int) _parseEpisodeKey(String key) {
    final match = RegExp(r's(\d+)e(\d+)').firstMatch(key.trim());
    if (match == null) return (0, 0);
    return (
      int.tryParse(match.group(1) ?? '') ?? 0,
      int.tryParse(match.group(2) ?? '') ?? 0,
    );
  }

  MediaCard _cardFromProgress(WatchProgressData entry) => MediaCard(
    id: entry.mediaId,
    mediaType: entry.mediaType,
    category: entry.category,
    title: entry.title,
    posterUrl: entry.posterUrl,
    imdbId: entry.imdbId,
  );

  MediaCard _cardFromBookmark(Bookmark entry) => MediaCard(
    id: entry.mediaId,
    mediaType: entry.mediaType,
    category: entry.category,
    title: entry.title,
    posterUrl: entry.posterUrl,
    imdbId: entry.imdbId,
    year: entry.year,
  );

  Future<void> _openProgress(WatchProgressData entry) async {
    final (season, episode) = _parseEpisodeKey(entry.episodeKey);
    await widget.onOpenCard(_cardFromProgress(entry), season, episode);
    if (mounted) await _load();
  }

  Future<void> _openBookmark(Bookmark entry) async {
    await widget.onOpenCard(_cardFromBookmark(entry), 0, 0);
    if (mounted) await _load();
  }

  Future<void> _removeProgress(WatchProgressData entry) async {
    await widget.library.clearProgress(
      widget.profileType,
      entry.mediaId,
      episodeKey: entry.episodeKey,
    );
    if (mounted) await _load();
  }

  Future<void> _removeBookmark(Bookmark entry) async {
    await widget.library.removeBookmark(widget.profileType, entry.mediaId);
    if (mounted) await _load();
  }

  Future<void> _setStatus(Bookmark entry, String status) async {
    final next = entry.status == status ? LibraryRepository.statusNone : status;
    try {
      await widget.library.setBookmarkStatus(
        widget.profileType,
        entry.mediaId,
        next,
        title: entry.title,
        mediaType: entry.mediaType,
        posterUrl: entry.posterUrl,
        category: entry.category,
        imdbId: entry.imdbId,
        year: entry.year,
        listType: entry.listType,
      );
      if (!mounted) return;
      _showSnack(
        next == LibraryRepository.statusNone
            ? 'Статус сброшен'
            : 'Статус: ${LibraryRepository.statusLabel(next)}',
      );
      await _load();
    } catch (e) {
      if (mounted) _showSnack('Не удалось изменить статус: $e');
    }
  }

  Future<void> _clearHistory() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('Очистить историю?'),
        content: const Text(
          'История просмотров и позиции продолжения для этого профиля будут '
          'удалены с устройства.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('Отмена'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('Очистить'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    await widget.library.clearHistory(widget.profileType);
    if (mounted) await _load();
  }

  Future<void> _openCollections() async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => CollectionsScreen(
          library: widget.library,
          profileType: widget.profileType,
          onOpenCard: widget.onOpenCard,
        ),
      ),
    );
    if (mounted) await _load();
  }

  Future<void> _exportLibrary() async {
    if (_transferBusy) return;
    if (widget.profileType == 'kids') {
      _showSnack('Экспорт библиотеки недоступен в детском профиле');
      return;
    }
    setState(() => _transferBusy = true);
    try {
      final store = widget.playbackPreferencesStore;
      final prefs = store == null ? null : await store.load();
      final json = await widget.library.exportLibrary(
        widget.profileType,
        playbackPreferences: prefs?.toJson(),
      );
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (_) =>
            _ExportLibraryDialog(json: json, profile: widget.profileType),
      );
    } catch (e) {
      if (mounted) _showSnack('Не удалось экспортировать библиотеку: $e');
    } finally {
      if (mounted) setState(() => _transferBusy = false);
    }
  }

  Future<void> _importLibrary() async {
    if (_transferBusy) return;
    if (widget.profileType == 'kids') {
      _showSnack('Импорт библиотеки недоступен в детском профиле');
      return;
    }
    final result = await showDialog<LibraryImportResult>(
      context: context,
      builder: (_) => _ImportLibraryDialog(
        library: widget.library,
        profileType: widget.profileType,
      ),
    );
    if (result == null || !mounted) return;
    var message = result.summaryRu();
    final store = widget.playbackPreferencesStore;
    final importedPrefs = result.playbackPreferences;
    if (store != null && importedPrefs != null) {
      try {
        final prefs = PlaybackPreferences.fromJson(importedPrefs);
        await store.save(prefs);
        message = '$message Настройки воспроизведения применены.';
      } catch (e) {
        message = '$message Не удалось применить настройки воспроизведения: $e';
      }
    }
    if (!mounted) return;
    _showSnack(message);
    await _load();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final isKids = widget.profileType == 'kids';
    return Scaffold(
      backgroundColor: theme.scaffoldBackgroundColor,
      body: OmniAmbientBackground(
        child: SafeArea(
          bottom: false,
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(
                maxWidth: OmniTheme.contentMaxWidth,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  _buildHeader(context, isKids: isKids),
                  if (_error != null)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(
                        OmniSpacing.md,
                        OmniSpacing.xs,
                        OmniSpacing.md,
                        0,
                      ),
                      child: _buildErrorBox(context, _error!),
                    ),
                  Expanded(child: _buildBody(context)),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  /// Glass header with the kicker/title, summary, actions, search/sort and the
  /// pill mode selector.
  ///
  /// Адаптировано из donors/fladder/lib/screens/favourites/favourites_screen.dart
  /// (docs/11_OPEN_SOURCE_DONORS.md §10).
  Widget _buildHeader(BuildContext context, {required bool isKids}) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final canPop = Navigator.of(context).canPop();
    final canClearHistory =
        _mode == _LibraryMode.history && _history.isNotEmpty;
    final actions = <Widget>[
      if (!isKids)
        Tooltip(
          message: 'Коллекции',
          child: OmniGlassButton(
            key: const ValueKey('library-collections-button'),
            label: 'Коллекции',
            icon: Icons.collections_bookmark_outlined,
            compact: true,
            onPressed: () => unawaited(_openCollections()),
          ),
        ),
      if (!isKids)
        OmniGlassButton(
          key: const ValueKey('library-export-button'),
          label: 'Экспорт',
          icon: Icons.file_upload_outlined,
          compact: true,
          onPressed: _transferBusy ? null : () => unawaited(_exportLibrary()),
        ),
      if (!isKids)
        OmniGlassButton(
          key: const ValueKey('library-import-button'),
          label: 'Импорт',
          icon: Icons.file_download_outlined,
          compact: true,
          onPressed: _transferBusy ? null : () => unawaited(_importLibrary()),
        ),
      if (canClearHistory)
        OmniGlassButton(
          key: const ValueKey('library-clear-history-button'),
          label: 'Очистить',
          icon: Icons.delete_sweep_outlined,
          compact: true,
          onPressed: () => unawaited(_clearHistory()),
        ),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        OmniSpacing.xs,
        OmniSpacing.md,
        0,
      ),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final wide = constraints.maxWidth >= 720;
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  if (canPop) ...<Widget>[
                    IconButton(
                      key: const ValueKey('library-back-button'),
                      tooltip: 'Назад',
                      onPressed: () => Navigator.of(context).maybePop(),
                      icon: const Icon(Icons.arrow_back_rounded),
                    ),
                    const SizedBox(width: 4),
                  ],
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        const OmniEyebrow(text: 'Библиотека'),
                        const SizedBox(height: 2),
                        Text(
                          'Моя библиотека',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleLarge?.copyWith(
                            fontWeight: FontWeight.w900,
                            letterSpacing: -0.4,
                          ),
                        ),
                      ],
                    ),
                  ),
                  if (wide)
                    for (final action in actions)
                      Padding(
                        padding: const EdgeInsets.only(left: OmniSpacing.xs),
                        child: action,
                      ),
                  IconButton(
                    key: const ValueKey('library-refresh-button'),
                    tooltip: 'Обновить',
                    onPressed: _loading ? null : () => unawaited(_load()),
                    icon: const Icon(Icons.refresh_rounded),
                  ),
                ],
              ),
              if (!_loading && _libraryTitleCount > 0)
                Padding(
                  padding: const EdgeInsets.only(top: 2),
                  child: Text(
                    _summaryText,
                    key: const ValueKey('library-summary'),
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              if (!wide && actions.isNotEmpty) ...<Widget>[
                const SizedBox(height: OmniSpacing.xs),
                Wrap(
                  spacing: OmniSpacing.xs,
                  runSpacing: OmniSpacing.xs,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: actions,
                ),
              ],
              const SizedBox(height: OmniSpacing.xs),
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      key: const ValueKey('library-search-field'),
                      controller: _searchController,
                      onChanged: (value) {
                        if (value != _query) setState(() => _query = value);
                      },
                      textInputAction: TextInputAction.search,
                      style: theme.textTheme.bodyMedium,
                      decoration: InputDecoration(
                        hintText: 'Поиск по названию…',
                        prefixIcon: const Icon(Icons.search, size: 20),
                        isDense: true,
                        border: const OutlineInputBorder(),
                        suffixIcon: _query.isEmpty
                            ? null
                            : IconButton(
                                key: const ValueKey('library-search-clear'),
                                tooltip: 'Очистить поиск',
                                icon: const Icon(Icons.close, size: 18),
                                onPressed: _resetSearch,
                              ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 4),
                  PopupMenuButton<_LibrarySort>(
                    key: const ValueKey('library-sort-menu'),
                    tooltip: 'Сортировка',
                    initialValue: _sort,
                    icon: const Icon(Icons.sort_rounded),
                    onSelected: (value) {
                      if (value != _sort) setState(() => _sort = value);
                    },
                    itemBuilder: (_) => const <PopupMenuEntry<_LibrarySort>>[
                      PopupMenuItem<_LibrarySort>(
                        value: _LibrarySort.newest,
                        child: Text('Сначала новые'),
                      ),
                      PopupMenuItem<_LibrarySort>(
                        value: _LibrarySort.title,
                        child: Text('По названию'),
                      ),
                    ],
                  ),
                ],
              ),
              const SizedBox(height: OmniSpacing.xs),
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: SegmentedButton<_LibraryMode>(
                  key: const ValueKey('library-mode-segmented'),
                  showSelectedIcon: false,
                  style: SegmentedButton.styleFrom(
                    shape: const StadiumBorder(),
                  ),
                  segments: <ButtonSegment<_LibraryMode>>[
                    ButtonSegment<_LibraryMode>(
                      value: _LibraryMode.continueWatching,
                      label: Text('Продолжить (${_continue.length})'),
                    ),
                    ButtonSegment<_LibraryMode>(
                      value: _LibraryMode.history,
                      label: Text('История (${_history.length})'),
                    ),
                    ButtonSegment<_LibraryMode>(
                      value: _LibraryMode.favorites,
                      label: Text('Избранное (${_favorites.length})'),
                    ),
                    if (!isKids)
                      ButtonSegment<_LibraryMode>(
                        value: _LibraryMode.watchLater,
                        label: Text('Позже (${_watchlist.length})'),
                      ),
                    ButtonSegment<_LibraryMode>(
                      value: _LibraryMode.statuses,
                      label: Text('Статусы (${_statusEntries.length})'),
                    ),
                  ],
                  selected: <_LibraryMode>{_mode},
                  onSelectionChanged: (selection) =>
                      setState(() => _mode = selection.first),
                ),
              ),
              const SizedBox(height: OmniSpacing.xs),
            ],
          );
        },
      ),
    );
  }

  Widget _buildErrorBox(BuildContext context, String message) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      borderColor: scheme.error.withValues(alpha: 0.42),
      child: Row(
        children: <Widget>[
          Icon(Icons.error_outline_rounded, color: scheme.error, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              message,
              style: theme.textTheme.bodyMedium?.copyWith(
                color: scheme.onSurface,
                height: 1.35,
              ),
            ),
          ),
          const SizedBox(width: 8),
          TextButton(
            key: const ValueKey('library-retry-button'),
            onPressed: () => unawaited(_load()),
            child: const Text('Повторить'),
          ),
        ],
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    final largeCards = _isLargeLayout(context);
    switch (_mode) {
      case _LibraryMode.continueWatching:
        return _buildProgressList(
          context,
          entries: _continue,
          emptyIcon: Icons.play_circle_outline,
          emptyTitle: 'Нет незавершённых просмотров',
          emptySubtitle:
              'Начните смотреть фильм или серию — прогресс сохранится здесь '
              'и синхронизируется с другими устройствами.',
          showRemaining: true,
          largeCards: largeCards,
        );
      case _LibraryMode.history:
        return _buildProgressList(
          context,
          entries: _history,
          emptyIcon: Icons.history,
          emptyTitle: 'История просмотров пуста',
          emptySubtitle: 'Просмотренные фильмы и серии появятся здесь.',
          showRemaining: false,
          largeCards: largeCards,
        );
      case _LibraryMode.favorites:
        return _buildBookmarkList(
          context,
          entries: _favorites,
          emptyIcon: Icons.bookmark_border,
          emptyTitle: 'В избранном пока пусто',
          emptySubtitle:
              'Добавляйте фильмы и сериалы в избранное кнопкой-закладкой в '
              'карточке тайтла.',
          largeCards: largeCards,
        );
      case _LibraryMode.watchLater:
        return _buildBookmarkList(
          context,
          entries: _watchlist,
          emptyIcon: Icons.watch_later_outlined,
          emptyTitle: 'Список «Смотреть позже» пуст',
          emptySubtitle: 'Отмечайте тайтлы на будущее — они не пропадут и синхронизируются.',
          largeCards: largeCards,
        );
      case _LibraryMode.statuses:
        return _buildStatuses(context, largeCards: largeCards);
    }
  }

  Widget _frame(Widget child) {
    return Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: _listMaxWidth),
        child: child,
      ),
    );
  }

  Widget _empty(
    BuildContext context, {
    required IconData icon,
    required String title,
    required String subtitle,
  }) {
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(vertical: OmniSpacing.md),
        child: OmniEmptyState(icon: icon, title: title, subtitle: subtitle),
      ),
    );
  }

  /// Empty state shown when the search query filters out every entry of the
  /// current tab.
  Widget _searchEmpty(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final query = _query.trim();
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(OmniSpacing.xl),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 400),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Container(
                width: 72,
                height: 72,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[
                      scheme.primary.withValues(alpha: 0.24),
                      scheme.tertiary.withValues(alpha: 0.16),
                    ],
                  ),
                  border: Border.all(
                    color: scheme.primary.withValues(alpha: 0.36),
                  ),
                ),
                child: Icon(
                  Icons.search_off_rounded,
                  size: 32,
                  color: scheme.primary,
                ),
              ),
              const SizedBox(height: 14),
              Text(
                'Ничего не найдено по запросу',
                textAlign: TextAlign.center,
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w800,
                ),
              ),
              const SizedBox(height: 6),
              Text(
                'По запросу «$query» в этом разделе ничего нет. '
                'Измените запрос или сбросьте поиск.',
                textAlign: TextAlign.center,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                  height: 1.4,
                ),
              ),
              const SizedBox(height: 16),
              OmniPillButton(
                key: const ValueKey('library-search-reset-empty'),
                label: 'Сбросить',
                icon: Icons.restart_alt,
                compact: true,
                onPressed: _resetSearch,
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildSkeleton(BuildContext context, {required bool largeCards}) {
    final palette = OmniTheme.paletteOf(context);
    final compact = MediaQuery.sizeOf(context).width < 420;
    final thumbWidth = largeCards ? 192.0 : (compact ? 96.0 : 136.0);
    final thumbHeight = thumbWidth * 9 / 16;
    Widget bar(double widthFactor, double height) => FractionallySizedBox(
      alignment: Alignment.centerLeft,
      widthFactor: widthFactor,
      child: Container(
        height: height,
        decoration: BoxDecoration(
          color: palette.skeletonBase,
          borderRadius: BorderRadius.circular(6),
        ),
      ),
    );
    return _frame(
      ListView.separated(
        physics: const NeverScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
        itemCount: 3,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (_, _) => OmniShimmer(
          baseColor: palette.skeletonBase,
          highlightColor: palette.skeletonHighlight,
          child: Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: palette.glassFill,
              borderRadius: BorderRadius.circular(20),
            ),
            child: Row(
              children: <Widget>[
                Container(
                  width: thumbWidth,
                  height: thumbHeight,
                  decoration: BoxDecoration(
                    color: palette.skeletonBase,
                    borderRadius: BorderRadius.circular(12),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      bar(0.72, 14),
                      const SizedBox(height: 8),
                      bar(0.44, 11),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildProgressList(
    BuildContext context, {
    required List<WatchProgressData> entries,
    required IconData emptyIcon,
    required String emptyTitle,
    required String emptySubtitle,
    required bool showRemaining,
    required bool largeCards,
  }) {
    if (_loading && entries.isEmpty) {
      return _buildSkeleton(context, largeCards: largeCards);
    }
    if (entries.isEmpty) {
      return _empty(
        context,
        icon: emptyIcon,
        title: emptyTitle,
        subtitle: emptySubtitle,
      );
    }
    final visible = _visibleProgress(entries);
    if (visible.isEmpty) return _searchEmpty(context);
    return _frame(
      ListView.separated(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
        itemCount: visible.length,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (context, index) => _progressRow(
          context,
          visible[index],
          showRemaining: showRemaining,
          largeCards: largeCards,
        ),
      ),
    );
  }

  /// Refined glass row of a continue-watching / history entry with a 16:9
  /// artwork thumbnail, progress bar, resume and remove actions.
  ///
  /// Адаптировано из donors/kazumi/lib/pages/collect/collect_library_card.dart
  /// (docs/11_OPEN_SOURCE_DONORS.md §10).
  Widget _progressRow(
    BuildContext context,
    WatchProgressData entry, {
    required bool showRemaining,
    required bool largeCards,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final card = _cardFromProgress(entry);
    final progress = entry.durationMs > 0
        ? (entry.positionMs / entry.durationMs).clamp(0.0, 1.0)
        : 0.0;
    final remaining = entry.durationMs > entry.positionMs
        ? Duration(milliseconds: entry.durationMs - entry.positionMs)
        : Duration.zero;
    final compact = MediaQuery.sizeOf(context).width < 420;
    final thumbWidth = largeCards ? 192.0 : (compact ? 96.0 : 136.0);
    final parts = <String>[
      if (entry.mediaType.isNotEmpty) card.typeLabel,
      if (entry.episodeKey.isNotEmpty) entry.episodeKey.toUpperCase(),
      if (showRemaining && progress > 0 && remaining > Duration.zero)
        'Осталось ${formatPlaybackTime(remaining)}'
      else if (progress > 0)
        'Просмотрено ${(progress * 100).round()}%'
      else
        'На паузе',
    ];
    return _LibraryCardShell(
      key: ValueKey('library-progress-${entry.key}'),
      onTap: () => unawaited(_openProgress(entry)),
      padding: EdgeInsets.all(compact ? 8 : 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: <Widget>[
          _LibraryProgressThumbnail(
            posterUrl: entry.posterUrl,
            progress: progress,
            width: thumbWidth,
            radius: compact ? 10 : 12,
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(
                  entry.title,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontSize: largeCards ? 17 : 15,
                    fontWeight: FontWeight.w800,
                    height: 1.25,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  parts.join(' • '),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Container(
                width: 36,
                height: 36,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: OmniTheme.buttonGradient(scheme),
                  boxShadow: OmniTheme.lowPower()
                      ? const <BoxShadow>[]
                      : <BoxShadow>[
                          BoxShadow(
                            color: scheme.primary.withValues(alpha: 0.35),
                            blurRadius: 10,
                            offset: const Offset(0, 3),
                          ),
                        ],
                ),
                child: Icon(
                  Icons.play_arrow_rounded,
                  size: 22,
                  color: scheme.onPrimary,
                ),
              ),
              IconButton(
                key: ValueKey('library-progress-remove-${entry.key}'),
                tooltip: 'Удалить из истории',
                visualDensity: VisualDensity.compact,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 40, minHeight: 40),
                onPressed: () => unawaited(_removeProgress(entry)),
                icon: const Icon(Icons.close_rounded, size: 20),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildStatuses(BuildContext context, {required bool largeCards}) {
    if (_loading && _statusEntries.isEmpty) {
      return _buildSkeleton(context, largeCards: largeCards);
    }
    if (_statusEntries.isEmpty) {
      return _empty(
        context,
        icon: Icons.flag_outlined,
        title: 'Статусы не заданы',
        subtitle:
            'Отметьте фильмы и сериалы как «Смотрю», «В планах», '
            '«Просмотрено» или «Брошено» — они появятся здесь.',
      );
    }
    final searched = _visibleBookmarks(_statusEntries);
    if (searched.isEmpty) return _searchEmpty(context);
    final filtered = _statusFilter.isEmpty
        ? searched
        : searched
              .where((entry) => entry.status == _statusFilter)
              .toList(growable: false);
    final counts = <String, int>{
      for (final status in LibraryRepository.statusValues)
        status: searched.where((e) => e.status == status).length,
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
          child: Wrap(
            spacing: 8,
            runSpacing: 6,
            children: <Widget>[
              ChoiceChip(
                key: const ValueKey('library-status-filter-all'),
                label: Text('Все (${searched.length})'),
                selected: _statusFilter.isEmpty,
                onSelected: (_) => setState(
                  () => _statusFilter = LibraryRepository.statusNone,
                ),
              ),
              for (final status in LibraryRepository.statusValues)
                ChoiceChip(
                  key: ValueKey('library-status-filter-$status'),
                  label: Text(
                    '${LibraryRepository.statusLabel(status)} '
                    '(${counts[status] ?? 0})',
                  ),
                  selected: _statusFilter == status,
                  onSelected: (_) => setState(() => _statusFilter = status),
                ),
            ],
          ),
        ),
        Expanded(
          child: filtered.isEmpty
              ? _empty(
                  context,
                  icon: Icons.filter_alt_off_outlined,
                  title: 'Нет тайтлов с этим статусом',
                  subtitle:
                      'Выберите другой статус или измените статус на карточке.',
                )
              : _frame(
                  ListView.separated(
                    padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
                    itemCount: filtered.length,
                    separatorBuilder: (_, _) => const SizedBox(height: 10),
                    itemBuilder: (context, index) => _bookmarkCard(
                      context,
                      filtered[index],
                      emptyHint: false,
                      largeCards: largeCards,
                    ),
                  ),
                ),
        ),
      ],
    );
  }

  Widget _buildBookmarkList(
    BuildContext context, {
    required List<Bookmark> entries,
    required IconData emptyIcon,
    required String emptyTitle,
    required String emptySubtitle,
    required bool largeCards,
  }) {
    if (_loading && entries.isEmpty) {
      return _buildSkeleton(context, largeCards: largeCards);
    }
    if (entries.isEmpty) {
      return _empty(
        context,
        icon: emptyIcon,
        title: emptyTitle,
        subtitle: emptySubtitle,
      );
    }
    final visible = _visibleBookmarks(entries);
    if (visible.isEmpty) return _searchEmpty(context);
    return _frame(
      ListView.separated(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
        itemCount: visible.length,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (context, index) => _bookmarkCard(
          context,
          visible[index],
          emptyHint: true,
          largeCards: largeCards,
        ),
      ),
    );
  }

  Widget _bookmarkCard(
    BuildContext context,
    Bookmark entry, {
    required bool emptyHint,
    required bool largeCards,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final card = _cardFromBookmark(entry);
    final statusLabel = LibraryRepository.statusLabel(entry.status);
    final compact = MediaQuery.sizeOf(context).width < 420;
    final posterWidth = largeCards ? 76.0 : (compact ? 48.0 : 64.0);
    final posterHeight = posterWidth * OmniSizes.posterAspect;
    final meta = <String>[
      if (entry.mediaType.isNotEmpty) card.typeLabel,
      if (entry.year > 0) '${entry.year}',
      if (entry.listType == LibraryRepository.listWatchlist)
        'Смотреть позже'
      else
        'Избранное',
    ].join(' • ');
    return _LibraryCardShell(
      key: ValueKey('library-bookmark-${entry.key}'),
      onTap: () => unawaited(_openBookmark(entry)),
      padding: EdgeInsets.all(compact ? 8 : 10),
      child: Row(
        children: <Widget>[
          _libraryPoster(context, card, posterWidth, posterHeight),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(
                  entry.title,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontSize: largeCards ? 17 : 14,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  meta,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                if (statusLabel.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 6),
                  FittedBox(
                    fit: BoxFit.scaleDown,
                    alignment: Alignment.centerLeft,
                    child: _StatusPill(
                      key: ValueKey('library-status-badge-${entry.key}'),
                      label: statusLabel,
                    ),
                  ),
                ] else if (!emptyHint) ...<Widget>[
                  const SizedBox(height: 4),
                  Text(
                    'Без статуса',
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ],
            ),
          ),
          SizedBox(
            width: 40,
            height: 40,
            child: PopupMenuButton<String>(
              key: ValueKey('library-status-menu-${entry.key}'),
              tooltip: 'Статус просмотра',
              padding: EdgeInsets.zero,
              iconSize: 22,
              icon: Icon(
                entry.status.isEmpty ? Icons.flag_outlined : Icons.flag,
                color: entry.status.isEmpty
                    ? scheme.onSurfaceVariant
                    : scheme.tertiary,
              ),
              onSelected: (value) => unawaited(_setStatus(entry, value)),
              itemBuilder: (menuContext) => <PopupMenuEntry<String>>[
                for (final status in LibraryRepository.statusValues)
                  PopupMenuItem<String>(
                    value: status,
                    child: Row(
                      children: <Widget>[
                        Icon(
                          entry.status == status
                              ? Icons.radio_button_checked
                              : Icons.radio_button_unchecked,
                          size: 18,
                        ),
                        const SizedBox(width: 8),
                        Text(LibraryRepository.statusLabel(status)),
                      ],
                    ),
                  ),
                if (entry.status.isNotEmpty) ...<PopupMenuEntry<String>>[
                  const PopupMenuDivider(),
                  const PopupMenuItem<String>(
                    value: LibraryRepository.statusNone,
                    child: Text('Убрать статус'),
                  ),
                ],
              ],
            ),
          ),
          IconButton(
            tooltip: 'Убрать из списка',
            visualDensity: VisualDensity.compact,
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints(minWidth: 40, minHeight: 40),
            onPressed: () => unawaited(_removeBookmark(entry)),
            icon: const Icon(Icons.delete_outline, size: 22),
          ),
        ],
      ),
    );
  }

  /// Poster with a subtle themed frame/glow shared by library cards.
  Widget _libraryPoster(
    BuildContext context,
    MediaCard card,
    double width,
    double height,
  ) {
    final theme = Theme.of(context);
    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(16),
        border: Border.all(
          color: theme.colorScheme.primary.withValues(alpha: 0.35),
        ),
        boxShadow: OmniTheme.lowPower()
            ? const <BoxShadow>[]
            : <BoxShadow>[
                BoxShadow(
                  color: theme.colorScheme.primary.withValues(alpha: 0.22),
                  blurRadius: 12,
                  offset: const Offset(0, 4),
                ),
              ],
      ),
      child: PosterArtwork(
        card: card,
        width: width,
        height: height,
        radius: 14,
        showRating: false,
        showAgeBadge: false,
      ),
    );
  }
}

/// Glass pill of the viewing status ("Смотрю", "В планах", ...).
class _StatusPill extends StatelessWidget {
  const _StatusPill({super.key, required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final accent = theme.colorScheme.tertiary;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: accent.withValues(alpha: 0.18),
        borderRadius: BorderRadius.circular(OmniRadii.pill),
        border: Border.all(color: accent.withValues(alpha: 0.42), width: 0.9),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Icon(Icons.flag_rounded, size: 13, color: accent),
          const SizedBox(width: 4),
          Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              color: accent,
              fontWeight: FontWeight.w700,
            ),
          ),
        ],
      ),
    );
  }
}

/// 16:9 artwork thumbnail of a progress row with a fallback gradient, play
/// glyph and the bottom progress bar.
class _LibraryProgressThumbnail extends StatelessWidget {
  const _LibraryProgressThumbnail({
    required this.posterUrl,
    required this.progress,
    required this.width,
    this.radius = 12,
  });

  final String posterUrl;
  final double progress;
  final double width;
  final double radius;

  static bool _isRemote(String url) =>
      url.startsWith('http://') || url.startsWith('https://');

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final height = width * 9 / 16;
    final fallback = DecoratedBox(
      decoration: BoxDecoration(
        gradient: OmniTheme.posterPlaceholderGradient(palette),
      ),
      child: Center(
        child: Icon(
          Icons.movie_outlined,
          size: width * 0.26,
          color: palette.posterPlaceholderGlyph.withValues(alpha: 0.55),
        ),
      ),
    );
    final artwork = _isRemote(posterUrl)
        ? Image.network(
            posterUrl,
            fit: BoxFit.cover,
            gaplessPlayback: true,
            cacheWidth: (width * MediaQuery.devicePixelRatioOf(context))
                .round()
                .clamp(64, 640),
            errorBuilder: (_, _, _) => fallback,
          )
        : fallback;
    return SizedBox(
      width: width,
      height: height,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: Stack(
          fit: StackFit.expand,
          children: <Widget>[
            artwork,
            const DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: <Color>[Color(0x2205060B), Color(0xAA05060B)],
                ),
              ),
            ),
            Center(
              child: Container(
                width: height * 0.42,
                height: height * 0.42,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: const Color(0x8005060B),
                  border: Border.all(
                    color: Colors.white.withValues(alpha: 0.34),
                  ),
                ),
                child: Icon(
                  Icons.play_arrow_rounded,
                  size: height * 0.3,
                  color: Colors.white,
                ),
              ),
            ),
            if (progress > 0)
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                child: LinearProgressIndicator(
                  value: progress.clamp(0.0, 1.0),
                  minHeight: 4,
                  backgroundColor: Colors.black45,
                  color: theme.colorScheme.secondary,
                ),
              ),
            Positioned.fill(
              child: IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(radius),
                    border: Border.all(color: palette.posterBorder),
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Translucent glass surface with hover/focus feedback and a visible D-Pad
/// focus ring around tappable library cards.
class _LibraryCardShell extends StatefulWidget {
  const _LibraryCardShell({
    super.key,
    required this.child,
    this.onTap,
    this.padding = const EdgeInsets.all(10),
  });

  final Widget child;
  final VoidCallback? onTap;
  final EdgeInsetsGeometry padding;

  @override
  State<_LibraryCardShell> createState() => _LibraryCardShellState();
}

class _LibraryCardShellState extends State<_LibraryCardShell> {
  static const double _radius = 20;

  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final scheme = Theme.of(context).colorScheme;
    final radius = BorderRadius.circular(_radius);
    final base = OmniTheme.glassDecoration(
      context,
      radius: _radius,
      borderColor: _focused ? palette.focusRing : null,
    );
    final decoration = _focused
        ? base.copyWith(
            border: Border.all(
              color: palette.focusRing,
              width: OmniSizes.focusRingWidth,
            ),
            boxShadow: <BoxShadow>[
              ...OmniTheme.focusGlow(palette),
              ...?base.boxShadow,
            ],
          )
        : base;
    return AnimatedContainer(
      duration: OmniTheme.lowPower() ? Duration.zero : OmniMotion.fast,
      curve: OmniMotion.standard,
      decoration: decoration,
      child: ClipRRect(
        borderRadius: radius,
        child: Material(
          type: MaterialType.transparency,
          child: InkWell(
            onTap: widget.onTap,
            onFocusChange: (value) {
              if (value != _focused) setState(() => _focused = value);
            },
            borderRadius: radius,
            focusColor: scheme.primary.withValues(alpha: 0.12),
            hoverColor: scheme.primary.withValues(alpha: 0.08),
            child: Padding(padding: widget.padding, child: widget.child),
          ),
        ),
      ),
    );
  }
}

class _ExportLibraryDialog extends StatelessWidget {
  const _ExportLibraryDialog({required this.json, required this.profile});

  final String json;
  final String profile;

  Future<void> _copy(BuildContext context) async {
    String message = 'JSON скопирован в буфер обмена';
    try {
      await Clipboard.setData(ClipboardData(text: json));
    } catch (_) {
      message =
          'Не удалось скопировать в буфер обмена '
          '(слишком большой объём)';
    }
    if (!context.mounted) return;
    ScaffoldMessenger.maybeOf(context)
      ?..removeCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
  }

  static const int _previewLimit = 4000;

  String get _preview {
    if (json.length <= _previewLimit) return json;
    return '${json.substring(0, _previewLimit)}\n… (показаны первые '
        '$_previewLimit из ${json.length} символов; кнопка копирует весь JSON)';
  }

  /// Summary line with the number of exported records, including the
  /// `коллекций: N` section added with Drift schema v6.
  String get _summaryLine {
    try {
      final decoded = jsonDecode(json);
      if (decoded is Map<String, dynamic>) {
        int listCount(String key) {
          final value = decoded[key];
          return value is List ? value.length : 0;
        }

        var collectionItems = 0;
        final collections = decoded['collections'];
        if (collections is List) {
          for (final collection in collections) {
            if (collection is Map && collection['items'] is List) {
              collectionItems += (collection['items'] as List).length;
            }
          }
        }
        return 'Профиль «$profile» • формат 1 • прогресс: '
            '${listCount('watch_progress')}, закладки: '
            '${listCount('bookmarks')}, коллекций: '
            '${listCount('collections')} (тайтлов: $collectionItems)';
      }
    } catch (_) {
      // Fall through to the generic description for unexpected payloads.
    }
    return 'Профиль «$profile» • формат 1 • прогресс, закладки и настройки';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AlertDialog(
      key: const ValueKey('library-export-dialog'),
      title: const Text('Экспорт библиотеки'),
      content: SizedBox(
        width: double.maxFinite,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              _summaryLine,
              key: const ValueKey('library-export-summary'),
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 320),
              child: Container(
                width: double.infinity,
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: theme.colorScheme.surfaceContainerHighest,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: SingleChildScrollView(
                  child: SelectableText(
                    _preview,
                    key: const ValueKey('library-export-json'),
                    style: theme.textTheme.bodySmall?.copyWith(
                      fontFamily: 'monospace',
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton.icon(
          key: const ValueKey('library-copy-json-button'),
          onPressed: () => unawaited(_copy(context)),
          icon: const Icon(Icons.copy_outlined),
          label: const Text('Скопировать в буфер'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Закрыть'),
        ),
      ],
    );
  }
}

class _ImportLibraryDialog extends StatefulWidget {
  const _ImportLibraryDialog({
    required this.library,
    required this.profileType,
  });

  final LibraryRepository library;
  final String profileType;

  @override
  State<_ImportLibraryDialog> createState() => _ImportLibraryDialogState();
}

class _ImportLibraryDialogState extends State<_ImportLibraryDialog> {
  final _controller = TextEditingController();
  String _mode = LibraryRepository.importModeMerge;
  bool _busy = false;
  String? _error;
  String? _preview;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  /// Tolerant preview of a pasted dump: counts of progress/bookmark records and
  /// collections so the user sees what is about to be imported.
  static String? _previewSummary(String raw) {
    final text = raw.trim();
    if (text.isEmpty) return null;
    try {
      final decoded = jsonDecode(text);
      if (decoded is! Map<String, dynamic>) return null;
      int listCount(String key) {
        final value = decoded[key];
        return value is List ? value.length : 0;
      }

      var collectionTitles = 0;
      final collections = decoded['collections'];
      if (collections is List) {
        for (final collection in collections) {
          if (collection is Map && collection['items'] is List) {
            collectionTitles += (collection['items'] as List).length;
          }
        }
      }
      return 'В JSON: прогресс — ${listCount('watch_progress')}, '
          'закладки — ${listCount('bookmarks')}, коллекций: '
          '${listCount('collections')} (тайтлов: $collectionTitles)';
    } catch (_) {
      return null;
    }
  }

  Future<void> _submit() async {
    if (_busy) return;
    final raw = _controller.text.trim();
    if (raw.isEmpty) {
      setState(() => _error = 'Вставьте JSON библиотеки');
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final result = await widget.library.importLibrary(
        widget.profileType,
        raw,
        importMode: _mode,
      );
      if (!mounted) return;
      Navigator.of(context).pop(result);
    } on FormatException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } on ArgumentError catch (e) {
      if (mounted) {
        setState(
          () => _error =
              e.message?.toString() ?? 'Некорректные параметры импорта',
        );
      }
    } catch (e) {
      if (mounted) setState(() => _error = 'Не удалось импортировать: $e');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final replacing = _mode == LibraryRepository.importModeReplace;
    return AlertDialog(
      key: const ValueKey('library-import-dialog'),
      title: const Text('Импорт библиотеки'),
      content: SizedBox(
        width: double.maxFinite,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Вставьте JSON, полученный через «Экспорт библиотеки». '
                'Импорт выполняется в профиль «${widget.profileType}».',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                key: const ValueKey('library-import-field'),
                controller: _controller,
                minLines: 5,
                maxLines: 8,
                enabled: !_busy,
                onChanged: (value) =>
                    setState(() => _preview = _previewSummary(value)),
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                decoration: const InputDecoration(
                  labelText: 'Вставьте JSON',
                  alignLabelWithHint: true,
                  border: OutlineInputBorder(),
                ),
              ),
              if (_preview != null) ...[
                const SizedBox(height: 8),
                Text(
                  _preview!,
                  key: const ValueKey('library-import-preview'),
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
              ],
              const SizedBox(height: 10),
              SegmentedButton<String>(
                key: const ValueKey('library-import-mode-segmented'),
                showSelectedIcon: false,
                segments: const [
                  ButtonSegment(
                    value: LibraryRepository.importModeMerge,
                    label: Text('Объединить'),
                  ),
                  ButtonSegment(
                    value: LibraryRepository.importModeReplace,
                    label: Text('Заменить'),
                  ),
                ],
                selected: {_mode},
                onSelectionChanged: _busy
                    ? null
                    : (selection) => setState(() => _mode = selection.first),
              ),
              const SizedBox(height: 8),
              Text(
                replacing
                    ? 'Режим «Заменить»: текущие прогресс, закладки и '
                          'настройки профиля будут удалены и заменены данными '
                          'из JSON. Загрузки не затрагиваются.'
                    : 'Режим «Объединить»: записи из JSON добавляются к текущим; '
                          'более старые данные не перезаписывают новые (LWW).',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: replacing
                      ? theme.colorScheme.error
                      : theme.colorScheme.onSurfaceVariant,
                ),
              ),
              if (_error != null) ...[
                const SizedBox(height: 8),
                Text(
                  _error!,
                  key: const ValueKey('library-import-error'),
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.error,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(),
          child: const Text('Отмена'),
        ),
        FilledButton(
          key: const ValueKey('library-import-submit'),
          onPressed: _busy ? null : () => unawaited(_submit()),
          child: _busy
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Text('Импортировать'),
        ),
      ],
    );
  }
}
