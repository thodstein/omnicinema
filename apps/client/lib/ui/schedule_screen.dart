import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../api/omni_hub_client.dart' show HubApiException;
import '../data/library_repository.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/smart_downloads.dart';
import '../features/localization/localization_controller.dart';
import '../features/player/player_opener.dart';
import '../features/profiles/profile_controller.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'media_detail_screen.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';

// Адаптировано из donors/kazumi/lib/pages/timeline/timeline_page.dart,
// donors/kazumi/lib/pages/timeline/timeline_week_selector.dart и
// donors/moonfin/lib/ui/screens/calendar/calendar_countdown_view.dart
// (docs/11_OPEN_SOURCE_DONORS.md §10)
/// Episode release calendar for the next 7 days: a week strip with per-day
/// counts (Kazumi timetable), an episode agenda for the selected day and a
/// popular rail (Moonfin calendar), built on `POST /api/v1/catalog/schedule`.
///
/// Followed shows are derived from the local library (favorites, watchlist,
/// viewing statuses and recently watched series). Works as a pushed route
/// from the shell/Home and exposes loading, error (+ «Повторить»), empty and
/// Kids states.
class ScheduleScreen extends StatefulWidget {
  const ScheduleScreen({
    super.key,
    required this.catalog,
    this.localization,
    this.library,
    this.downloads,
    this.profiles,
    this.playerOpener,
    this.smartDownloads,
    this.clock,
  });

  final CatalogController catalog;
  final LocalizationController? localization;
  final LibraryRepository? library;
  final DownloadManager? downloads;
  final ProfileController? profiles;
  final PlayerOpener? playerOpener;
  final SmartDownloadService? smartDownloads;

  /// Injectable clock for deterministic week/day logic (tests/DI).
  final DateTime Function()? clock;

  @override
  State<ScheduleScreen> createState() => _ScheduleScreenState();
}

class _ScheduleScreenState extends State<ScheduleScreen> {
  static const String _hubNotConnected = 'Сначала настройте подключение к Hub';
  static const Set<String> _seriesTypes = {
    'series',
    'dorama',
    'anime',
    'ai_series',
  };
  static const List<String> _weekdayShort = [
    'Пн',
    'Вт',
    'Ср',
    'Чт',
    'Пт',
    'Сб',
    'Вс',
  ];
  static const List<String> _weekdayFull = [
    'Понедельник',
    'Вторник',
    'Среда',
    'Четверг',
    'Пятница',
    'Суббота',
    'Воскресенье',
  ];
  static const List<String> _monthShort = [
    'янв',
    'фев',
    'мар',
    'апр',
    'мая',
    'июн',
    'июл',
    'авг',
    'сен',
    'окт',
    'ноя',
    'дек',
  ];
  static const List<String> _monthGenitive = [
    'января',
    'февраля',
    'марта',
    'апреля',
    'мая',
    'июня',
    'июля',
    'августа',
    'сентября',
    'октября',
    'ноября',
    'декабря',
  ];

  late DateTime _today;
  late List<DateTime> _days;
  late DateTime _selectedDay;
  ScheduleResult? _result;
  bool _loading = true;
  String? _error;
  int _loadSeq = 0;

  DateTime _readNow() => (widget.clock ?? DateTime.now)();

  static DateTime _dateOnly(DateTime value) =>
      DateTime(value.year, value.month, value.day);

  static bool _sameDay(DateTime a, DateTime b) =>
      a.year == b.year && a.month == b.month && a.day == b.day;

  static String _dayKey(DateTime day) =>
      '${day.year.toString().padLeft(4, '0')}-'
      '${day.month.toString().padLeft(2, '0')}-'
      '${day.day.toString().padLeft(2, '0')}';

  bool get _isKids =>
      (widget.profiles?.isKids ?? false) ||
      widget.catalog.profileType == 'kids';

  @override
  void initState() {
    super.initState();
    final now = _readNow();
    _today = _dateOnly(now);
    _days = List<DateTime>.generate(
      7,
      (index) => DateTime(_today.year, _today.month, _today.day + index),
    );
    _selectedDay = _today;
    widget.profiles?.addListener(_onProfileChanged);
    unawaited(_load());
  }

  @override
  void didUpdateWidget(covariant ScheduleScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.profiles != widget.profiles) {
      oldWidget.profiles?.removeListener(_onProfileChanged);
      widget.profiles?.addListener(_onProfileChanged);
    }
    if (oldWidget.catalog != widget.catalog ||
        oldWidget.library != widget.library ||
        oldWidget.profiles != widget.profiles) {
      unawaited(_load());
    }
  }

  @override
  void dispose() {
    widget.profiles?.removeListener(_onProfileChanged);
    super.dispose();
  }

  void _onProfileChanged() {
    if (mounted) unawaited(_load());
  }

  DateTime? _parseAirdate(String raw) {
    final value = raw.trim();
    if (value.isEmpty) return null;
    final parsed = DateTime.tryParse(value);
    if (parsed != null) return _dateOnly(parsed);
    final match = RegExp(r'(\d{4})-(\d{2})-(\d{2})').firstMatch(value);
    if (match == null) return null;
    final year = int.tryParse(match.group(1) ?? '');
    final month = int.tryParse(match.group(2) ?? '');
    final day = int.tryParse(match.group(3) ?? '');
    if (year == null || month == null || day == null) return null;
    return DateTime(year, month, day);
  }

  DateTime _episodeDay(ScheduleEpisode episode) =>
      _parseAirdate(episode.airdate) ?? _today;

  List<ScheduleEpisode> _episodesForDay(DateTime day) {
    final result = _result;
    if (result == null) return const [];
    final list = result.episodes
        .where((episode) => _sameDay(_episodeDay(episode), day))
        .toList(growable: false);
    final sorted = List<ScheduleEpisode>.of(list);
    sorted.sort((a, b) {
      final at = a.airtime.trim();
      final bt = b.airtime.trim();
      if (at.isEmpty && bt.isNotEmpty) return 1;
      if (at.isNotEmpty && bt.isEmpty) return -1;
      final byTime = at.compareTo(bt);
      if (byTime != 0) return byTime;
      final byTitle = a.showTitle.compareTo(b.showTitle);
      if (byTitle != 0) return byTitle;
      return a.episode.compareTo(b.episode);
    });
    return sorted;
  }

  Future<List<MediaCard>> _loadShows(String profile) async {
    final library = widget.library;
    if (library == null) return const <MediaCard>[];
    final cards = <MediaCard>[];
    final seen = <String>{};
    void addCard(MediaCard card) {
      final id = card.id.trim();
      if (id.isEmpty) return;
      if (!_seriesTypes.contains(card.mediaType.trim())) return;
      if (cards.length >= 30) return;
      if (!seen.add(id)) return;
      cards.add(card);
    }

    try {
      final bookmarks = await library.listBookmarks(profile, limit: 30);
      for (final entry in bookmarks) {
        addCard(
          MediaCard(
            id: entry.mediaId,
            mediaType: entry.mediaType,
            category: entry.category,
            title: entry.title,
            posterUrl: entry.posterUrl,
            imdbId: entry.imdbId,
            year: entry.year,
          ),
        );
      }
    } catch (_) {
      // Library bookmarks are a convenience; the schedule still loads.
    }
    if (cards.length < 30) {
      try {
        final progress = await library.recentProgress(profile, limit: 30);
        for (final entry in progress) {
          addCard(
            MediaCard(
              id: entry.mediaId,
              mediaType: entry.mediaType,
              category: entry.category,
              title: entry.title,
              posterUrl: entry.posterUrl,
              imdbId: entry.imdbId,
            ),
          );
        }
      } catch (_) {
        // Recent progress is optional as well.
      }
    }
    return List<MediaCard>.unmodifiable(cards.take(30));
  }

  Future<void> _load() async {
    final catalog = widget.catalog;
    if (!mounted) return;
    final seq = ++_loadSeq;
    setState(() {
      _loading = true;
      _error = null;
    });
    if (!catalog.connected) {
      setState(() {
        _loading = false;
        _result = null;
        _error = _hubNotConnected;
      });
      return;
    }
    final kids = _isKids;
    try {
      final shows = kids
          ? const <MediaCard>[]
          : await _loadShows(catalog.profileType);
      if (!mounted || seq != _loadSeq) return;
      final result = await catalog.loadSchedule(shows, days: 7);
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _result = result;
        _loading = false;
        _error = null;
      });
    } on HubApiException catch (e) {
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _loading = false;
        _result = null;
        _error = e.message;
      });
    } catch (e) {
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _loading = false;
        _result = null;
        _error = 'Не удалось загрузить расписание: $e';
      });
    }
  }

  Future<void> _openEpisode(ScheduleEpisode episode) async {
    final mediaId = episode.mediaId.trim();
    final title = episode.showTitle.trim();
    final card = MediaCard(
      id: mediaId.isEmpty
          ? 'schedule:${_dayKey(_episodeDay(episode))}:$title'
          : mediaId,
      mediaType: 'series',
      category: 'series',
      title: title,
      posterUrl: episode.imageUrl,
      backdropUrl: episode.imageUrl,
      overview: episode.overview,
    );
    await openMediaDetail(
      context,
      card: card,
      catalog: widget.catalog,
      library: widget.library,
      localization: widget.localization,
      downloads: widget.downloads,
      profiles: widget.profiles,
      playerOpener: widget.playerOpener,
      smartDownloads: widget.smartDownloads,
      season: episode.season,
      episode: episode.episode,
    );
  }

  Future<void> _openCard(MediaCard card) async {
    await openMediaDetail(
      context,
      card: card,
      catalog: widget.catalog,
      library: widget.library,
      localization: widget.localization,
      downloads: widget.downloads,
      profiles: widget.profiles,
      playerOpener: widget.playerOpener,
      smartDownloads: widget.smartDownloads,
    );
  }

  void _selectDay(DateTime day) {
    if (_sameDay(day, _selectedDay)) return;
    setState(() => _selectedDay = day);
  }

  static String _cardMeta(MediaCard card) {
    return <String>[
      card.typeLabel,
      if (card.year > 0) '${card.year}',
    ].where((part) => part.trim().isNotEmpty).join(' • ');
  }

  String _dayLongLabel(DateTime day) {
    final weekday = _weekdayFull[day.weekday - 1];
    final month = _monthGenitive[day.month - 1];
    if (_sameDay(day, _today)) {
      return 'Сегодня, ${day.day} $month';
    }
    return '$weekday, ${day.day} $month';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: OmniAmbientBackground(
        child: SafeArea(
          child: LayoutBuilder(
            builder: (context, constraints) {
              final width = constraints.maxWidth;
              final extra = width > OmniTheme.contentMaxWidth
                  ? (width - OmniTheme.contentMaxWidth) / 2
                  : 0.0;
              final side = OmniBreakpoints.gridPadding(width) + extra;
              return FocusTraversalGroup(
                policy: ReadingOrderTraversalPolicy(),
                child: RefreshIndicator(
                  onRefresh: _load,
                  child: CustomScrollView(
                    physics: const AlwaysScrollableScrollPhysics(),
                    slivers: _buildSlivers(context, side, width),
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }

  Widget _sliverBox(double side, Widget child, {double top = OmniSpacing.md}) {
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, top, side, 0),
      sliver: SliverToBoxAdapter(child: child),
    );
  }

  List<Widget> _buildSlivers(BuildContext context, double side, double width) {
    final theme = Theme.of(context);
    final slivers = <Widget>[
      SliverPadding(
        padding: EdgeInsets.fromLTRB(side, OmniSpacing.lg, side, 0),
        sliver: SliverToBoxAdapter(child: _buildHeader(context)),
      ),
    ];
    if (_loading && _result == null) {
      slivers.add(
        const SliverPadding(
          padding: EdgeInsets.only(top: OmniSpacing.md),
          sliver: SliverToBoxAdapter(
            child: LinearProgressIndicator(minHeight: 2),
          ),
        ),
      );
      slivers.add(_buildLoadingSliver(context, side));
      return slivers;
    }
    if (_error != null) {
      if (_error == _hubNotConnected) {
        slivers.add(
          _sliverBox(
            side,
            const OmniEmptyState(
              key: ValueKey('schedule-hub-disconnected'),
              icon: Icons.hub_outlined,
              title: _hubNotConnected,
              subtitle:
                  'Расписание новых серий загружается с Go Hub — откройте '
                  '«Настройки» и проверьте адрес и токен.',
            ),
            top: OmniSpacing.lg,
          ),
        );
        return slivers;
      }
      slivers.add(
        _sliverBox(
          side,
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              OmniErrorBanner(
                key: const ValueKey('schedule-error-banner'),
                title: 'Не удалось загрузить расписание',
                message: _error!,
              ),
              const SizedBox(height: OmniSpacing.xs),
              Align(
                alignment: Alignment.centerLeft,
                child: OutlinedButton.icon(
                  key: const ValueKey('schedule-retry-button'),
                  onPressed: _loading ? null : () => unawaited(_load()),
                  icon: const Icon(Icons.refresh),
                  label: const Text('Повторить'),
                ),
              ),
            ],
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    final result = _result;
    if (result == null) return slivers;
    if (_isKids && result.episodes.isEmpty) {
      slivers.add(
        _sliverBox(
          side,
          const OmniEmptyState(
            key: ValueKey('schedule-kids-empty'),
            icon: Icons.child_care,
            title: 'Расписание недоступно в детском профиле',
            subtitle: 'Расписание новых серий доступно в стандартном профиле.',
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    slivers.add(
      SliverPadding(
        padding: EdgeInsets.fromLTRB(side, OmniSpacing.md, side, 0),
        sliver: SliverToBoxAdapter(
          child: _buildWeekStrip(context, width - side * 2),
        ),
      ),
    );
    if (_loading) {
      slivers.add(
        const SliverPadding(
          padding: EdgeInsets.only(top: OmniSpacing.xs),
          sliver: SliverToBoxAdapter(
            child: LinearProgressIndicator(minHeight: 2),
          ),
        ),
      );
    }
    if (result.episodes.isEmpty) {
      slivers.add(
        _sliverBox(
          side,
          const OmniEmptyState(
            key: ValueKey('schedule-empty'),
            icon: Icons.event_busy_outlined,
            title: 'На этой неделе новых серий нет',
            subtitle:
                'Добавьте сериалы в избранное или начните смотреть — '
                'расписание подстроится под ваши интересы.',
          ),
          top: OmniSpacing.lg,
        ),
      );
    } else {
      final episodes = _episodesForDay(_selectedDay);
      slivers.add(
        SliverPadding(
          padding: EdgeInsets.fromLTRB(
            side,
            OmniSpacing.lg,
            side,
            OmniSpacing.sm,
          ),
          sliver: SliverToBoxAdapter(
            child: Text(
              'Новые серии — ${_dayLongLabel(_selectedDay)}',
              key: const ValueKey('schedule-selected-day'),
              style: theme.textTheme.titleMedium?.copyWith(
                fontWeight: FontWeight.w800,
              ),
            ),
          ),
        ),
      );
      if (episodes.isEmpty) {
        slivers.add(
          _sliverBox(
            side,
            Padding(
              padding: const EdgeInsets.symmetric(vertical: OmniSpacing.sm),
              child: Text(
                'В этот день новых серий нет',
                key: const ValueKey('schedule-day-empty'),
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
            ),
            top: 0,
          ),
        );
      } else {
        slivers.add(
          SliverPadding(
            padding: EdgeInsets.fromLTRB(side, 0, side, 0),
            sliver: SliverList(
              delegate: SliverChildBuilderDelegate((context, index) {
                final episode = episodes[index];
                return Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: _EpisodeCard(
                    key: ValueKey(
                      'schedule-episode-${episode.mediaId}-'
                      '${episode.season}-${episode.episode}',
                    ),
                    episode: episode,
                    onTap: () => unawaited(_openEpisode(episode)),
                  ),
                );
              }, childCount: episodes.length),
            ),
          ),
        );
      }
    }
    final popular = _isKids ? const <MediaCard>[] : result.popular;
    if (popular.isNotEmpty) {
      slivers.add(_buildPopularSliver(context, side, popular));
    }
    slivers.add(const SliverToBoxAdapter(child: SizedBox(height: 32)));
    return slivers;
  }

  Widget _buildHeader(BuildContext context) {
    final theme = Theme.of(context);
    final canPop = Navigator.of(context).canPop();
    return Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        if (canPop) ...[
          IconButton(
            key: const ValueKey('schedule-back-button'),
            tooltip: 'Назад',
            onPressed: () => Navigator.of(context).maybePop(),
            icon: const Icon(Icons.arrow_back),
          ),
          const SizedBox(width: 4),
        ],
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Semantics(
                header: true,
                child: Text(
                  'Расписание',
                  style: theme.textTheme.headlineSmall?.copyWith(
                    fontWeight: FontWeight.w800,
                    letterSpacing: -0.4,
                  ),
                ),
              ),
              const SizedBox(height: 2),
              Text(
                'Когда выходят новые серии',
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
            ],
          ),
        ),
        IconButton(
          key: const ValueKey('schedule-refresh-button'),
          tooltip: 'Обновить',
          onPressed: _loading ? null : () => unawaited(_load()),
          icon: const Icon(Icons.refresh),
        ),
      ],
    );
  }

  Widget _buildWeekStrip(BuildContext context, double availableWidth) {
    final result = _result;
    final counts = <int>[
      for (final day in _days) result == null ? 0 : _episodesForDay(day).length,
    ];
    const gap = 8.0;
    const minChipWidth = 78.0;
    final fits =
        availableWidth >=
        _days.length * minChipWidth + gap * (_days.length - 1);
    final chipWidth = fits
        ? (availableWidth - gap * (_days.length - 1)) / _days.length
        : minChipWidth;
    Widget chip(int index) {
      final day = _days[index];
      return _DayChip(
        key: ValueKey('schedule-day-${_dayKey(day)}'),
        dayLabel: _sameDay(day, _today)
            ? 'Сегодня'
            : _weekdayShort[day.weekday - 1],
        dateLabel: '${day.day} ${_monthShort[day.month - 1]}',
        semanticsLabel:
            '${_weekdayFull[day.weekday - 1]}, ${day.day} '
            '${_monthGenitive[day.month - 1]}${_sameDay(day, _today) ? ', сегодня' : ''}'
            ', серий: ${counts[index]}',
        countLabel: _loading && result == null ? '—' : '${counts[index]}',
        selected: _sameDay(day, _selectedDay),
        onTap: () => _selectDay(day),
      );
    }

    if (fits) {
      return Row(
        children: [
          for (var i = 0; i < _days.length; i++) ...[
            if (i > 0) const SizedBox(width: gap),
            Expanded(child: chip(i)),
          ],
        ],
      );
    }
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Row(
        children: [
          for (var i = 0; i < _days.length; i++) ...[
            if (i > 0) const SizedBox(width: gap),
            SizedBox(width: chipWidth, child: chip(i)),
          ],
        ],
      ),
    );
  }

  Widget _buildPopularSliver(
    BuildContext context,
    double side,
    List<MediaCard> popular,
  ) {
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, OmniSpacing.xl, side, 0),
      sliver: SliverToBoxAdapter(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const SectionHeader(
              title: 'Популярно на этой неделе',
              subtitle: 'Часто добавляют в библиотеку',
            ),
            const SizedBox(height: OmniSpacing.sm),
            SizedBox(
              height: 268,
              child: MediaQuery.withClampedTextScaling(
                maxScaleFactor: 1.2,
                child: ListView.separated(
                  scrollDirection: Axis.horizontal,
                  clipBehavior: Clip.none,
                  itemCount: popular.length,
                  separatorBuilder: (_, _) => const SizedBox(width: 12),
                  itemBuilder: (context, index) {
                    final card = popular[index];
                    return MediaPosterCard(
                      key: ValueKey('schedule-popular-${card.id}'),
                      card: card,
                      width: 128,
                      artworkHeight: 184,
                      meta: _cardMeta(card),
                      onTap: () => unawaited(_openCard(card)),
                    );
                  },
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildLoadingSliver(BuildContext context, double side) {
    final scheme = Theme.of(context).colorScheme;
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, OmniSpacing.lg, side, 32),
      sliver: SliverToBoxAdapter(
        child: Column(
          children: [
            for (var i = 0; i < 4; i++)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: OmniShimmer(
                  child: Container(
                    height: 108,
                    decoration: BoxDecoration(
                      color: scheme.surfaceContainerHighest.withValues(
                        alpha: 0.6,
                      ),
                      borderRadius: BorderRadius.circular(OmniRadii.control),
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

class _DayChip extends StatefulWidget {
  const _DayChip({
    super.key,
    required this.dayLabel,
    required this.dateLabel,
    required this.semanticsLabel,
    required this.countLabel,
    required this.selected,
    required this.onTap,
  });

  final String dayLabel;
  final String dateLabel;
  final String semanticsLabel;
  final String countLabel;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_DayChip> createState() => _DayChipState();
}

class _DayChipState extends State<_DayChip> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final scheme = theme.colorScheme;
    final selected = widget.selected;
    final fg = selected ? scheme.onPrimary : scheme.onSurface;
    final mutedFg = selected
        ? scheme.onPrimary.withValues(alpha: 0.82)
        : scheme.onSurfaceVariant;
    return Semantics(
      button: true,
      selected: selected,
      label: widget.semanticsLabel,
      excludeSemantics: true,
      child: MediaQuery.withClampedTextScaling(
        maxScaleFactor: 1.3,
        child: Material(
          color: Colors.transparent,
          child: InkWell(
            borderRadius: BorderRadius.circular(OmniRadii.control),
            onTap: widget.onTap,
            onFocusChange: (value) {
              if (_focused != value) setState(() => _focused = value);
            },
            child: AnimatedContainer(
              duration: OmniMotion.fast,
              curve: OmniMotion.standard,
              constraints: const BoxConstraints(minHeight: 74),
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 8),
              decoration: BoxDecoration(
                color: selected
                    ? scheme.primary
                    : scheme.surfaceContainerLow.withValues(alpha: 0.85),
                borderRadius: BorderRadius.circular(OmniRadii.control),
                border: Border.all(
                  color: _focused
                      ? palette.focusRing
                      : selected
                      ? scheme.primary
                      : scheme.outlineVariant.withValues(alpha: 0.5),
                  width: _focused ? OmniSizes.focusRingWidthStrong : 1,
                ),
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Text(
                    widget.dayLabel,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: mutedFg,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    widget.dateLabel,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.titleSmall?.copyWith(
                      color: fg,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 1,
                    ),
                    decoration: BoxDecoration(
                      color: selected
                          ? scheme.onPrimary.withValues(alpha: 0.22)
                          : scheme.surfaceContainerHighest,
                      borderRadius: BorderRadius.circular(OmniRadii.pill),
                    ),
                    child: Text(
                      widget.countLabel,
                      maxLines: 1,
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: selected ? scheme.onPrimary : mutedFg,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _EpisodeCard extends StatefulWidget {
  const _EpisodeCard({super.key, required this.episode, required this.onTap});

  final ScheduleEpisode episode;
  final VoidCallback onTap;

  @override
  State<_EpisodeCard> createState() => _EpisodeCardState();
}

class _EpisodeCardState extends State<_EpisodeCard> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final scheme = theme.colorScheme;
    final episode = widget.episode;
    final title = episode.showTitle.trim().isEmpty
        ? 'Без названия'
        : episode.showTitle.trim();
    final seasonEpisode = episode.season > 0
        ? 'Сезон ${episode.season} • Серия ${episode.episode}'
        : 'Серия ${episode.episode}';
    final meta = <String>[
      if (episode.airtime.trim().isNotEmpty) episode.airtime.trim(),
      if (episode.network.trim().isNotEmpty) episode.network.trim(),
    ].join(' • ');
    final rawEpisodeName = episode.name.trim();
    final normalizedEpisodeName = rawEpisodeName.toLowerCase();
    final episodeName =
        normalizedEpisodeName.isEmpty ||
            normalizedEpisodeName == 'эпизод ${episode.episode}' ||
            normalizedEpisodeName == 'серия ${episode.episode}'
        ? ''
        : rawEpisodeName;
    final overview = episode.overview.trim();
    final semantics =
        '$title, $seasonEpisode'
        '${meta.isEmpty ? '' : ', $meta'}'
        '${episodeName.isEmpty ? '' : ', $episodeName'}';
    return Semantics(
      button: true,
      label: semantics,
      excludeSemantics: true,
      child: Material(
        color: scheme.surfaceContainerLow.withValues(alpha: 0.88),
        borderRadius: BorderRadius.circular(OmniRadii.control),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: widget.onTap,
          onFocusChange: (value) {
            if (_focused != value) setState(() => _focused = value);
          },
          child: AnimatedContainer(
            duration: OmniMotion.fast,
            curve: OmniMotion.standard,
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(OmniRadii.control),
              border: Border.all(
                color: _focused
                    ? palette.focusRing
                    : scheme.outlineVariant.withValues(alpha: 0.45),
                width: _focused ? OmniSizes.focusRingWidthStrong : 1,
              ),
            ),
            child: LayoutBuilder(
              builder: (context, constraints) {
                final narrow = constraints.maxWidth < 420;
                final info = Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleSmall?.copyWith(
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Wrap(
                      spacing: 6,
                      runSpacing: 2,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(
                          seasonEpisode,
                          style: theme.textTheme.labelMedium?.copyWith(
                            color: scheme.primary,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        if (meta.isNotEmpty)
                          Text(
                            meta,
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                      ],
                    ),
                    if (episodeName.isNotEmpty) ...[
                      const SizedBox(height: 3),
                      Text(
                        episodeName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                    if (overview.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text(
                        overview,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                          height: 1.35,
                        ),
                      ),
                    ],
                  ],
                );
                if (narrow) {
                  return Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      AspectRatio(
                        aspectRatio: 16 / 9,
                        child: _EpisodeThumb(
                          url: episode.imageUrl,
                          width: constraints.maxWidth,
                        ),
                      ),
                      const SizedBox(height: 8),
                      info,
                    ],
                  );
                }
                return Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SizedBox(
                      width: 148,
                      height: 148 * 9 / 16,
                      child: _EpisodeThumb(url: episode.imageUrl, width: 148),
                    ),
                    const SizedBox(width: 12),
                    Expanded(child: info),
                    const SizedBox(width: 4),
                    Icon(Icons.chevron_right, color: scheme.onSurfaceVariant),
                  ],
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}

class _EpisodeThumb extends StatelessWidget {
  const _EpisodeThumb({required this.url, required this.width});

  final String url;
  final double width;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final clean = url.trim();
    final remote = clean.startsWith('http://') || clean.startsWith('https://');
    final placeholder = DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(OmniRadii.chip),
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            scheme.primaryContainer.withValues(alpha: 0.55),
            scheme.surfaceContainerHigh,
          ],
        ),
      ),
      child: Center(
        child: Icon(
          Icons.movie_outlined,
          color: scheme.onPrimaryContainer.withValues(alpha: 0.85),
        ),
      ),
    );
    return ClipRRect(
      borderRadius: BorderRadius.circular(OmniRadii.chip),
      child: remote
          ? Image.network(
              clean,
              fit: BoxFit.cover,
              cacheWidth: (width * MediaQuery.devicePixelRatioOf(context))
                  .round()
                  .clamp(64, 640),
              errorBuilder: (_, _, _) => placeholder,
            )
          : placeholder,
    );
  }
}
