import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../data/app_database.dart' show Bookmark, WatchProgressData;
import '../data/library_repository.dart';
import '../features/player/playback_backend.dart' show formatPlaybackTime;
import 'media_widgets.dart';

enum _LibraryMode { continueWatching, history, favorites, watchLater }

/// Full personal library: continue watching, watch history, favorites and
/// "watch later" — profile-scoped, offline-first (Drift).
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
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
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
      ]);
      if (!mounted) return;
      setState(() {
        _continue = results[0] as List<WatchProgressData>;
        _history = results[1] as List<WatchProgressData>;
        _favorites = results[2] as List<Bookmark>;
        _watchlist = results[3] as List<Bookmark>;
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
                    icon: const Icon(Icons.play_circle_outline),
                    label: Text('Продолжить (${_continue.length})'),
                  ),
                  ButtonSegment(
                    value: _LibraryMode.history,
                    icon: const Icon(Icons.history),
                    label: Text('История (${_history.length})'),
                  ),
                  ButtonSegment(
                    value: _LibraryMode.favorites,
                    icon: const Icon(Icons.bookmark_outline),
                    label: Text('Избранное (${_favorites.length})'),
                  ),
                  if (!isKids)
                    ButtonSegment(
                      value: _LibraryMode.watchLater,
                      icon: const Icon(Icons.watch_later_outlined),
                      label: Text('Позже (${_watchlist.length})'),
                    ),
                ],
                selected: {_mode},
                onSelectionChanged: (selection) =>
                    setState(() => _mode = selection.first),
              ),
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
                child: Text(
                  _error!,
                  style: TextStyle(color: theme.colorScheme.onErrorContainer),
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
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
      itemCount: entries.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) {
        final entry = entries[index];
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
          child: InkWell(
            onTap: () => unawaited(_openProgress(entry)),
            child: Padding(
              padding: const EdgeInsets.all(10),
              child: Row(
                children: [
                  PosterArtwork(
                    card: card,
                    width: 56,
                    height: 84,
                    radius: 10,
                    showRating: false,
                    showAgeBadge: false,
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          entry.title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: Theme.of(context).textTheme.titleSmall,
                        ),
                        const SizedBox(height: 4),
                        Text(
                          parts.join(' • '),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: Theme.of(context).textTheme.bodySmall
                              ?.copyWith(
                                color: Theme.of(context)
                                    .colorScheme
                                    .onSurfaceVariant,
                              ),
                        ),
                        if (progress > 0) ...[
                          const SizedBox(height: 8),
                          ClipRRect(
                            borderRadius: BorderRadius.circular(4),
                            child: LinearProgressIndicator(
                              value: progress,
                              minHeight: 4,
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                  IconButton(
                    tooltip: 'Удалить из истории',
                    onPressed: () => unawaited(_removeProgress(entry)),
                    icon: const Icon(Icons.close),
                  ),
                  Icon(
                    Icons.play_circle_fill,
                    color: Theme.of(context).colorScheme.primary,
                  ),
                ],
              ),
            ),
          ),
        );
      },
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
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 28),
      itemCount: entries.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) {
        final entry = entries[index];
        final card = _cardFromBookmark(entry);
        return Card(
          key: ValueKey('library-bookmark-${entry.key}'),
          child: InkWell(
            onTap: () => unawaited(_openBookmark(entry)),
            child: Padding(
              padding: const EdgeInsets.all(10),
              child: Row(
                children: [
                  PosterArtwork(
                    card: card,
                    width: 56,
                    height: 84,
                    radius: 10,
                    showRating: false,
                    showAgeBadge: false,
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          entry.title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: Theme.of(context).textTheme.titleSmall,
                        ),
                        const SizedBox(height: 4),
                        Text(
                          [
                            if (entry.mediaType.isNotEmpty) card.typeLabel,
                            if (entry.year > 0) '${entry.year}',
                            if (entry.listType ==
                                LibraryRepository.listWatchlist)
                              'Смотреть позже'
                            else
                              'Избранное',
                          ].join(' • '),
                          style: Theme.of(context).textTheme.bodySmall
                              ?.copyWith(
                                color: Theme.of(context)
                                    .colorScheme
                                    .onSurfaceVariant,
                              ),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    tooltip: 'Убрать из списка',
                    onPressed: () => unawaited(_removeBookmark(entry)),
                    icon: const Icon(Icons.delete_outline),
                  ),
                  const Icon(Icons.chevron_right),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}
