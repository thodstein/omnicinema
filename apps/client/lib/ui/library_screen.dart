import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../data/app_database.dart' show Bookmark, WatchProgressData;
import '../data/library_repository.dart';
import '../features/player/playback_backend.dart' show formatPlaybackTime;
import 'media_widgets.dart';

enum _LibraryMode { continueWatching, history, favorites, watchLater, statuses }

enum _LibrarySort { newest, title }

/// Full personal library: continue watching, watch history, favorites,
/// "watch later" and viewing statuses — profile-scoped, offline-first (Drift),
/// with JSON export/import.
class LibraryScreen extends StatefulWidget {
  const LibraryScreen({
    super.key,
    required this.library,
    required this.profileType,
    required this.onOpenCard,
  });

  final LibraryRepository library;
  final String profileType;
  final Future<void> Function(MediaCard card, int season, int episode)
  onOpenCard;

  @override
  State<LibraryScreen> createState() => _LibraryScreenState();
}

class _LibraryScreenState extends State<LibraryScreen> {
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
          return byTitle != 0 ? byTitle : b.createdAt.compareTo(a.createdAt);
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

  Future<void> _exportLibrary() async {
    if (_transferBusy) return;
    if (widget.profileType == 'kids') {
      _showSnack('Экспорт библиотеки недоступен в детском профиле');
      return;
    }
    setState(() => _transferBusy = true);
    try {
      final json = await widget.library.exportLibrary(widget.profileType);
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
    _showSnack(result.summaryRu());
    await _load();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final isKids = widget.profileType == 'kids';
    return Scaffold(
      appBar: AppBar(
        title: const Text('Моя библиотека'),
        actions: [
          if (_mode == _LibraryMode.history && _history.isNotEmpty)
            TextButton(
              onPressed: () => unawaited(_clearHistory()),
              child: const Text('Очистить'),
            ),
          if (!isKids) ...[
            IconButton(
              key: const ValueKey('library-export-button'),
              tooltip: 'Экспорт',
              onPressed: _transferBusy
                  ? null
                  : () => unawaited(_exportLibrary()),
              icon: const Icon(Icons.file_upload_outlined),
            ),
            IconButton(
              key: const ValueKey('library-import-button'),
              tooltip: 'Импорт',
              onPressed: _transferBusy
                  ? null
                  : () => unawaited(_importLibrary()),
              icon: const Icon(Icons.file_download_outlined),
            ),
          ],
          IconButton(
            tooltip: 'Обновить',
            onPressed: _loading ? null : () => unawaited(_load()),
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 6),
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: SegmentedButton<_LibraryMode>(
                key: const ValueKey('library-mode-segmented'),
                showSelectedIcon: false,
                segments: [
                  ButtonSegment(
                    value: _LibraryMode.continueWatching,
                    label: Text('Продолжить (${_continue.length})'),
                  ),
                  ButtonSegment(
                    value: _LibraryMode.history,
                    label: Text('История (${_history.length})'),
                  ),
                  ButtonSegment(
                    value: _LibraryMode.favorites,
                    label: Text('Избранное (${_favorites.length})'),
                  ),
                  if (!isKids)
                    ButtonSegment(
                      value: _LibraryMode.watchLater,
                      label: Text('Позже (${_watchlist.length})'),
                    ),
                  ButtonSegment(
                    value: _LibraryMode.statuses,
                    label: Text('Статусы (${_statusEntries.length})'),
                  ),
                ],
                selected: {_mode},
                onSelectionChanged: (selection) =>
                    setState(() => _mode = selection.first),
              ),
            ),
          ),
          if (!_loading && _libraryTitleCount > 0)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 2),
              child: Text(
                _summaryText,
                key: const ValueKey('library-summary'),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.labelMedium?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 8, 2),
            child: Row(
              children: [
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
                PopupMenuButton<_LibrarySort>(
                  key: const ValueKey('library-sort-menu'),
                  tooltip: 'Сортировка',
                  initialValue: _sort,
                  icon: const Icon(Icons.sort),
                  onSelected: (value) {
                    if (value != _sort) setState(() => _sort = value);
                  },
                  itemBuilder: (_) => const [
                    PopupMenuItem(
                      value: _LibrarySort.newest,
                      child: Text('Сначала новые'),
                    ),
                    PopupMenuItem(
                      value: _LibrarySort.title,
                      child: Text('По названию'),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (_loading) const LinearProgressIndicator(minHeight: 2),
          if (_error != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
              child: Container(
                width: double.infinity,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: theme.colorScheme.errorContainer,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        _error!,
                        style: TextStyle(
                          color: theme.colorScheme.onErrorContainer,
                        ),
                      ),
                    ),
                    TextButton(
                      key: const ValueKey('library-retry-button'),
                      onPressed: () => unawaited(_load()),
                      child: const Text('Повторить'),
                    ),
                  ],
                ),
              ),
            ),
          Expanded(child: _buildBody(context)),
        ],
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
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
        );
      case _LibraryMode.history:
        return _buildProgressList(
          context,
          entries: _history,
          emptyIcon: Icons.history,
          emptyTitle: 'История просмотров пуста',
          emptySubtitle: 'Просмотренные фильмы и серии появятся здесь.',
          showRemaining: false,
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
        );
      case _LibraryMode.watchLater:
        return _buildBookmarkList(
          context,
          entries: _watchlist,
          emptyIcon: Icons.watch_later_outlined,
          emptyTitle: 'Список «Смотреть позже» пуст',
          emptySubtitle: 'Отмечайте тайтлы на будущее — они не пропадут и синхронизируются.',
        );
      case _LibraryMode.statuses:
        return _buildStatuses(context);
    }
  }

  Widget _empty(
    BuildContext context, {
    required IconData icon,
    required String title,
    required String subtitle,
  }) {
    final theme = Theme.of(context);
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(28),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 52, color: theme.colorScheme.onSurfaceVariant),
            const SizedBox(height: 10),
            Text(
              title,
              textAlign: TextAlign.center,
              style: theme.textTheme.titleMedium,
            ),
            const SizedBox(height: 6),
            Text(
              subtitle,
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
    );
  }

  /// Empty state shown when the search query filters out every entry of the
  /// current tab.
  Widget _searchEmpty(BuildContext context) {
    final theme = Theme.of(context);
    final query = _query.trim();
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 380),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 64,
                height: 64,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: theme.colorScheme.surfaceContainerHigh.withValues(
                    alpha: 0.85,
                  ),
                  border: Border.all(
                    color: theme.colorScheme.outlineVariant.withValues(
                      alpha: 0.8,
                    ),
                  ),
                ),
                child: Icon(
                  Icons.search_off,
                  size: 30,
                  color: theme.colorScheme.onSurfaceVariant,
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
                  color: theme.colorScheme.onSurfaceVariant,
                  height: 1.4,
                ),
              ),
              const SizedBox(height: 16),
              OutlinedButton.icon(
                key: const ValueKey('library-search-reset-empty'),
                onPressed: _resetSearch,
                icon: const Icon(Icons.restart_alt),
                label: const Text('Сбросить'),
              ),
            ],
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
  }) {
    if (_loading && entries.isEmpty) {
      return const SizedBox.shrink();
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
    final theme = Theme.of(context);
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
      itemCount: visible.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) {
        final entry = visible[index];
        final card = _cardFromProgress(entry);
        final progress = entry.durationMs > 0
            ? (entry.positionMs / entry.durationMs).clamp(0.0, 1.0)
            : 0.0;
        final remaining = entry.durationMs > entry.positionMs
            ? Duration(milliseconds: entry.durationMs - entry.positionMs)
            : Duration.zero;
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
        return Card(
          key: ValueKey('library-progress-${entry.key}'),
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: () => unawaited(_openProgress(entry)),
            child: Padding(
              padding: const EdgeInsets.all(10),
              child: Row(
                children: [
                  _libraryPoster(context, card),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          entry.title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleSmall?.copyWith(
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(height: 4),
                        Text(
                          parts.join(' • '),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                          ),
                        ),
                        if (progress > 0) ...[
                          const SizedBox(height: 8),
                          ClipRRect(
                            borderRadius: BorderRadius.circular(4),
                            child: LinearProgressIndicator(
                              value: progress,
                              minHeight: 5,
                              backgroundColor:
                                  theme.colorScheme.surfaceContainerHighest,
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                  const SizedBox(width: 4),
                  Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Container(
                        width: 36,
                        height: 36,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          color: theme.colorScheme.primary,
                          boxShadow: [
                            BoxShadow(
                              color: theme.colorScheme.primary.withValues(
                                alpha: 0.35,
                              ),
                              blurRadius: 10,
                              offset: const Offset(0, 3),
                            ),
                          ],
                        ),
                        child: Icon(
                          Icons.play_arrow_rounded,
                          size: 22,
                          color: theme.colorScheme.onPrimary,
                        ),
                      ),
                      IconButton(
                        tooltip: 'Удалить из истории',
                        visualDensity: VisualDensity.compact,
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints(
                          minWidth: 40,
                          minHeight: 40,
                        ),
                        onPressed: () => unawaited(_removeProgress(entry)),
                        icon: const Icon(Icons.close, size: 20),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  /// Poster with a subtle themed frame/glow shared by library cards.
  Widget _libraryPoster(BuildContext context, MediaCard card) {
    final theme = Theme.of(context);
    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(12),
        border: Border.all(
          color: theme.colorScheme.primary.withValues(alpha: 0.35),
          width: 1,
        ),
        boxShadow: [
          BoxShadow(
            color: theme.colorScheme.primary.withValues(alpha: 0.22),
            blurRadius: 12,
            offset: const Offset(0, 4),
          ),
        ],
      ),
      child: PosterArtwork(
        card: card,
        width: 56,
        height: 84,
        radius: 10,
        showRating: false,
        showAgeBadge: false,
      ),
    );
  }

  Widget _buildStatuses(BuildContext context) {
    final theme = Theme.of(context);
    if (_loading && _statusEntries.isEmpty) {
      return const SizedBox.shrink();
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
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
          child: Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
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
                    '${LibraryRepository.statusLabel(status)} (${counts[status] ?? 0})',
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
              : ListView.separated(
                  padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
                  itemCount: filtered.length,
                  separatorBuilder: (_, _) => const SizedBox(height: 8),
                  itemBuilder: (context, index) => _bookmarkCard(
                    context,
                    filtered[index],
                    theme: theme,
                    emptyHint: false,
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
  }) {
    if (_loading && entries.isEmpty) {
      return const SizedBox.shrink();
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
    final theme = Theme.of(context);
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
      itemCount: visible.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) =>
          _bookmarkCard(context, visible[index], theme: theme, emptyHint: true),
    );
  }

  Widget _bookmarkCard(
    BuildContext context,
    Bookmark entry, {
    required ThemeData theme,
    required bool emptyHint,
  }) {
    final card = _cardFromBookmark(entry);
    final statusLabel = LibraryRepository.statusLabel(entry.status);
    return Card(
      key: ValueKey('library-bookmark-${entry.key}'),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () => unawaited(_openBookmark(entry)),
        child: Padding(
          padding: const EdgeInsets.all(10),
          child: Row(
            children: [
              _libraryPoster(context, card),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      entry.title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleSmall,
                    ),
                    const SizedBox(height: 4),
                    Text(
                      [
                        if (entry.mediaType.isNotEmpty) card.typeLabel,
                        if (entry.year > 0) '${entry.year}',
                        if (entry.listType == LibraryRepository.listWatchlist)
                          'Смотреть позже'
                        else
                          'Избранное',
                      ].join(' • '),
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                    if (statusLabel.isNotEmpty) ...[
                      const SizedBox(height: 6),
                      FittedBox(
                        fit: BoxFit.scaleDown,
                        alignment: Alignment.centerLeft,
                        child: MetaBadge(
                          key: ValueKey('library-status-badge-${entry.key}'),
                          label: statusLabel,
                          icon: Icons.flag,
                          color: theme.colorScheme.tertiary,
                          filled: true,
                        ),
                      ),
                    ] else if (!emptyHint) ...[
                      const SizedBox(height: 4),
                      Text(
                        'Без статуса',
                        style: theme.textTheme.labelSmall?.copyWith(
                          color: theme.colorScheme.onSurfaceVariant,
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
                        ? theme.colorScheme.onSurfaceVariant
                        : theme.colorScheme.tertiary,
                  ),
                  onSelected: (value) => unawaited(_setStatus(entry, value)),
                  itemBuilder: (menuContext) => <PopupMenuEntry<String>>[
                    for (final status in LibraryRepository.statusValues)
                      PopupMenuItem<String>(
                        value: status,
                        child: Row(
                          children: [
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
                    if (entry.status.isNotEmpty) ...[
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
              'Профиль «$profile» • формат 1 • прогресс, закладки и настройки',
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

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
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
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                decoration: const InputDecoration(
                  labelText: 'Вставьте JSON',
                  alignLabelWithHint: true,
                  border: OutlineInputBorder(),
                ),
              ),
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
