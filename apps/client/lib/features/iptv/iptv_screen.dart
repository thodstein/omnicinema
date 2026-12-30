import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../player/player_controller.dart';
import 'iptv_controller.dart';
import 'iptv_models.dart';

/// IPTV channel list + EPG grid (channel × time) with failover mirrors,
/// catch-up markers and EPG reminders. Works with touch, mouse and D-Pad
/// (focusable tiles).
class IptvScreen extends StatefulWidget {
  const IptvScreen({
    super.key,
    required this.controller,
    required this.onPlay,
    this.clock,
    this.reminderCheckInterval = const Duration(seconds: 30),
  });

  final IptvController controller;
  final Future<void> Function(PlaybackRequest request) onPlay;

  /// Injectable clock for deterministic reminder tests.
  final DateTime Function()? clock;

  /// How often due reminders are checked (default 30 s).
  final Duration reminderCheckInterval;

  @override
  State<IptvScreen> createState() => _IptvScreenState();
}

class _IptvScreenState extends State<IptvScreen> {
  final _searchController = TextEditingController();
  bool _gridMode = false;
  DateTime _now = DateTime.now();
  Timer? _reminderTimer;

  IptvController get _c => widget.controller;

  DateTime _readNow() => (widget.clock ?? DateTime.now)();

  @override
  void initState() {
    super.initState();
    _now = _readNow();
    unawaited(_initController());
    _reminderTimer = Timer.periodic(
      widget.reminderCheckInterval,
      (_) => _onReminderTick(),
    );
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _checkDueReminders();
    });
  }

  Future<void> _initController() async {
    await _c.init();
    if (!mounted) return;
    _checkDueReminders();
  }

  @override
  void dispose() {
    _reminderTimer?.cancel();
    _reminderTimer = null;
    _searchController.dispose();
    super.dispose();
  }

  void _onReminderTick() {
    if (!mounted) return;
    setState(() => _now = _readNow());
    _checkDueReminders();
  }

  void _checkDueReminders() {
    if (!mounted) return;
    // Do not pop reminders over a pushed player/other route or consume them
    // when no ScaffoldMessenger is available.
    if (ModalRoute.of(context)?.isCurrent == false) return;
    final messenger = ScaffoldMessenger.maybeOf(context);
    if (messenger == null) return;
    final now = _readNow();
    final due = _c.takeDueReminders(now);
    if (due.isEmpty) return;
    for (final reminder in due) {
      final startsIn = reminder.start.difference(now);
      final live = !reminder.start.isAfter(now);
      final message = live
          ? 'Сейчас в эфире: ${reminder.programTitle} на ${reminder.channelName}'
          : 'Через ${_minutesUntilLabel(startsIn)}: '
                '${reminder.programTitle} на ${reminder.channelName}';
      messenger.showSnackBar(
        SnackBar(
          key: ValueKey('iptv-reminder-banner-${reminder.key}'),
          duration: const Duration(seconds: 8),
          content: Text(
            message,
            key: ValueKey('iptv-reminder-banner-text-${reminder.key}'),
          ),
          action: SnackBarAction(
            label: 'Смотреть',
            onPressed: () => unawaited(_playReminder(reminder)),
          ),
        ),
      );
    }
  }

  static String _minutesUntilLabel(Duration remaining) {
    final minutes = (remaining.inSeconds / 60).ceil().clamp(1, 5);
    final word = minutes == 1
        ? 'минуту'
        : (minutes >= 2 && minutes <= 4 ? 'минуты' : 'минут');
    return '$minutes $word';
  }

  Future<void> _playReminder(IptvReminder reminder) async {
    final channel = _c.channelById(reminder.channelId);
    if (channel == null) {
      _snack('Канал «${reminder.channelName}» не найден в текущем плейлисте');
      return;
    }
    await _playLive(channel);
  }

  Future<void> _toggleReminder(IptvChannel channel, IptvProgram program) async {
    final wasSet = _c.hasReminderForProgram(channel, program);
    final nowSet = await _c.toggleReminder(channel, program);
    if (!mounted) return;
    if (nowSet) {
      _snack(
        'Напоминание установлено: ${program.title} — ${channel.name} '
        'в ${_hm(program.start)}',
      );
    } else if (wasSet) {
      _snack('Напоминание удалено: ${program.title}');
    }
  }

  Future<void> _openRemindersSheet() async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (_) => _IptvRemindersSheet(controller: _c, clock: widget.clock),
    );
  }

  Future<void> _refresh() async {
    setState(() => _now = _readNow());
    await _c.load();
    if (mounted) _checkDueReminders();
  }

  Future<void> _playLive(IptvChannel channel) async {
    if (!channel.hasPlayableMirror) {
      _snack('У канала нет воспроизводимых зеркал');
      return;
    }
    unawaited(_c.markPlayed(channel.id));
    await widget.onPlay(_c.buildPlaybackRequest(channel));
  }

  Future<void> _onProgramTap(IptvChannel channel, IptvProgram program) async {
    final now = _now;
    if (!program.isPast(now)) {
      await _playLive(channel);
      return;
    }
    final url = channel.catchupUrlFor(program, now: now);
    if (url == null) {
      _snack(
        channel.hasCatchup
            ? 'Архив этой передачи недоступен (нет шаблона или истёк срок хранения)'
            : 'Архив (catch-up) не поддерживается этим каналом',
      );
      return;
    }
    unawaited(_c.markPlayed(channel.id));
    await widget.onPlay(
      _c.buildPlaybackRequest(channel, catchupProgram: program),
    );
  }

  void _snack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('IPTV и EPG'),
        actions: [
          IconButton(
            tooltip: 'Обновить',
            onPressed: _c.loading ? null : () => unawaited(_refresh()),
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 8),
                child: TextField(
                  controller: _searchController,
                  onChanged: _c.setQuery,
                  decoration: InputDecoration(
                    hintText: 'Поиск канала или передачи…',
                    prefixIcon: const Icon(Icons.search),
                    border: const OutlineInputBorder(),
                    isDense: true,
                    suffixIcon: _c.query.isNotEmpty
                        ? IconButton(
                            tooltip: 'Очистить',
                            icon: const Icon(Icons.close),
                            onPressed: () {
                              _searchController.clear();
                              _c.setQuery('');
                            },
                          )
                        : null,
                  ),
                ),
              ),
              if (_c.loading) const LinearProgressIndicator(),
              if (_c.error != null)
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
                  child: Container(
                    width: double.infinity,
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: Theme.of(context).colorScheme.errorContainer,
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Row(
                      children: [
                        Expanded(
                          child: Text(
                            _c.error!,
                            style: TextStyle(
                              color: Theme.of(context)
                                  .colorScheme
                                  .onErrorContainer,
                            ),
                          ),
                        ),
                        TextButton(
                          onPressed: () => unawaited(_c.load()),
                          child: const Text('Повторить'),
                        ),
                      ],
                    ),
                  ),
                ),
              if (_c.channels.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              'Каналов: ${_c.filteredChannels.length} из ${_c.channels.length}',
                              style: Theme.of(context).textTheme.bodySmall,
                            ),
                          ),
                          ChoiceChip(
                            label: const Text('Список'),
                            selected: !_gridMode,
                            onSelected: (_) =>
                                setState(() => _gridMode = false),
                          ),
                          const SizedBox(width: 8),
                          ChoiceChip(
                            label: const Text('Сетка EPG'),
                            selected: _gridMode,
                            onSelected: (_) => setState(() => _gridMode = true),
                          ),
                        ],
                      ),
                      if (_c.channels.isNotEmpty) ...[
                        const SizedBox(height: 8),
                        SizedBox(
                          height: 38,
                          child: ListView(
                            scrollDirection: Axis.horizontal,
                            children: [
                              Padding(
                                padding: const EdgeInsets.only(right: 8),
                                child: ActionChip(
                                  key: const ValueKey('iptv-reminders-chip'),
                                  avatar: const Icon(
                                    Icons.notifications_active_outlined,
                                    size: 18,
                                  ),
                                  label: Text(
                                    'Напоминания '
                                    '(${_c.upcomingReminders(_now).length})',
                                  ),
                                  onPressed: () =>
                                      unawaited(_openRemindersSheet()),
                                ),
                              ),
                              Padding(
                                padding: const EdgeInsets.only(right: 8),
                                child: FilterChip(
                                  key: const ValueKey('iptv-favorites-filter'),
                                  avatar: Icon(
                                    _c.favoritesOnly
                                        ? Icons.star
                                        : Icons.star_border,
                                    size: 18,
                                  ),
                                  label: Text(
                                    'Избранные (${_c.favorites.length})',
                                  ),
                                  selected: _c.favoritesOnly,
                                  onSelected: _c.setFavoritesOnly,
                                ),
                              ),
                              Padding(
                                padding: const EdgeInsets.only(right: 8),
                                child: ChoiceChip(
                                  label: const Text('Все группы'),
                                  selected: _c.selectedGroup.isEmpty,
                                  onSelected: (_) => _c.setGroup(''),
                                ),
                              ),
                              for (final group in _c.groups)
                                Padding(
                                  padding: const EdgeInsets.only(right: 8),
                                  child: ChoiceChip(
                                    label: Text(group),
                                    selected: _c.selectedGroup == group,
                                    onSelected: (_) => _c.setGroup(group),
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ],
                      if (_c.recentChannels.isNotEmpty &&
                          !_c.favoritesOnly &&
                          _c.selectedGroup.isEmpty &&
                          _c.query.trim().isEmpty) ...[
                        const SizedBox(height: 8),
                        SizedBox(
                          height: 36,
                          child: ListView(
                            scrollDirection: Axis.horizontal,
                            children: [
                              Padding(
                                padding: const EdgeInsets.only(right: 8),
                                child: Center(
                                  child: Text(
                                    'Недавние:',
                                    style: Theme.of(context)
                                        .textTheme
                                        .labelSmall,
                                  ),
                                ),
                              ),
                              for (final channel in _c.recentChannels)
                                Padding(
                                  padding: const EdgeInsets.only(right: 8),
                                  child: ActionChip(
                                    key: ValueKey('iptv-recent-${channel.id}'),
                                    avatar: const Icon(Icons.history, size: 16),
                                    label: Text(channel.name),
                                    onPressed: () =>
                                        unawaited(_playLive(channel)),
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
              Expanded(child: _buildBody(context)),
            ],
          );
        },
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    if (_c.loading && _c.channels.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_c.channels.isEmpty) {
      final message = _c.error ?? 'IPTV-каналы не найдены';
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(
                Icons.live_tv_outlined,
                size: 52,
                color: Theme.of(context).colorScheme.onSurfaceVariant,
              ),
              const SizedBox(height: 12),
              Text(
                message,
                textAlign: TextAlign.center,
                style: Theme.of(context).textTheme.titleSmall,
              ),
              const SizedBox(height: 6),
              Text(
                'Плейлисты M3U/M3U Plus и EPG XMLTV настраиваются в '
                'sources.manifest.json на Hub.',
                textAlign: TextAlign.center,
                style: Theme.of(context).textTheme.bodySmall,
              ),
              const SizedBox(height: 12),
              FilledButton.icon(
                onPressed: () => unawaited(_c.load()),
                icon: const Icon(Icons.refresh),
                label: const Text('Повторить'),
              ),
            ],
          ),
        ),
      );
    }
    final filtered = _c.filteredChannels;
    if (filtered.isEmpty) {
      return Center(
        child: Text(
          'Каналы не найдены по фильтру',
          style: Theme.of(context).textTheme.bodyMedium,
        ),
      );
    }
    if (_gridMode) return _buildGrid(context);
    return RefreshIndicator(
      onRefresh: _refresh,
      child: ListView.builder(
        padding: const EdgeInsets.fromLTRB(12, 0, 12, 24),
        itemCount: filtered.length,
        itemBuilder: (context, index) =>
            _buildChannelTile(context, filtered[index]),
      ),
    );
  }

  Widget _buildLogo(BuildContext context, IptvChannel channel) {
    final placeholder = CircleAvatar(
      backgroundColor: Theme.of(context).colorScheme.surfaceContainerHighest,
      child: const Icon(Icons.live_tv, size: 20),
    );
    final logo = channel.logo.trim();
    if (!logo.startsWith('http://') && !logo.startsWith('https://')) {
      return placeholder;
    }
    return ClipOval(
      child: Image.network(
        logo,
        width: 40,
        height: 40,
        fit: BoxFit.cover,
        errorBuilder: (_, _, _) => placeholder,
      ),
    );
  }

  Widget _buildChannelTile(BuildContext context, IptvChannel channel) {
    final theme = Theme.of(context);
    final current = channel.currentProgram;
    final next = channel.nextProgram;
    final progress = current == null
        ? null
        : (DateTime.now().difference(current.start).inMilliseconds /
                  current.stop.difference(current.start).inMilliseconds)
              .clamp(0.0, 1.0);
    final mirrors = channel.streams.length;
    return Card(
      margin: const EdgeInsets.only(bottom: 8),
      child: InkWell(
        borderRadius: BorderRadius.circular(12),
        onTap: () => unawaited(_playLive(channel)),
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              _buildLogo(context, channel),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            channel.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                        if (channel.group.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(left: 8),
                            child: Text(
                              channel.group,
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: theme.colorScheme.onSurfaceVariant,
                              ),
                            ),
                          ),
                      ],
                    ),
                    const SizedBox(height: 2),
                    Text(
                      current != null
                          ? 'Сейчас: ${current.title}'
                          : 'Программа передач недоступна',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall,
                    ),
                    if (current != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 4),
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(3),
                          child: LinearProgressIndicator(
                            value: progress,
                            minHeight: 3,
                          ),
                        ),
                      ),
                    if (next != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 2),
                        child: Text(
                          'Далее: ${next.title}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                          ),
                        ),
                      ),
                    const SizedBox(height: 4),
                    Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      children: [
                        if (mirrors > 1) _tag(context, 'Зеркал: $mirrors'),
                        if (channel.hasCatchup)
                          _tag(
                            context,
                            channel.catchup!.days > 0
                                ? 'Архив ${channel.catchup!.days} дн.'
                                : 'Архив',
                            highlight: true,
                          ),
                        if ((current != null &&
                                _c.hasReminderForProgram(channel, current)) ||
                            (next != null &&
                                _c.hasReminderForProgram(channel, next)))
                          _tag(
                            context,
                            'Напоминание установлено',
                            highlight: true,
                          ),
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 4),
              if (next != null)
                IconButton(
                  key: ValueKey(
                    'iptv-remind-${channel.id}-${next.start.millisecondsSinceEpoch}',
                  ),
                  visualDensity: VisualDensity.compact,
                  tooltip: _c.hasReminderForProgram(channel, next)
                      ? 'Убрать напоминание'
                      : 'Напомнить',
                  onPressed: () => unawaited(_toggleReminder(channel, next)),
                  icon: Icon(
                    _c.hasReminderForProgram(channel, next)
                        ? Icons.notifications_active
                        : Icons.notifications_none,
                    color: _c.hasReminderForProgram(channel, next)
                        ? theme.colorScheme.tertiary
                        : theme.colorScheme.onSurfaceVariant,
                  ),
                ),
              IconButton(
                key: ValueKey('iptv-fav-${channel.id}'),
                tooltip: _c.isFavorite(channel.id)
                    ? 'Убрать из избранного'
                    : 'В избранное',
                onPressed: () => unawaited(_c.toggleFavorite(channel.id)),
                icon: Icon(
                  _c.isFavorite(channel.id) ? Icons.star : Icons.star_border,
                  color: _c.isFavorite(channel.id)
                      ? theme.colorScheme.tertiary
                      : theme.colorScheme.onSurfaceVariant,
                ),
              ),
              Icon(Icons.play_circle_fill, color: theme.colorScheme.primary),
            ],
          ),
        ),
      ),
    );
  }

  Widget _tag(BuildContext context, String text, {bool highlight = false}) {
    final theme = Theme.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: highlight
            ? theme.colorScheme.tertiaryContainer
            : theme.colorScheme.surfaceContainerHighest,
        borderRadius: BorderRadius.circular(6),
      ),
      child: Text(
        text,
        style: theme.textTheme.labelSmall?.copyWith(
          color: highlight
              ? theme.colorScheme.onTertiaryContainer
              : theme.colorScheme.onSurfaceVariant,
        ),
      ),
    );
  }

  Widget _buildGrid(BuildContext context) {
    final theme = Theme.of(context);
    final channels = _c.epgChannels;
    if (channels.isEmpty) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text(
            'Для выбранных каналов нет программы передач (EPG). '
            'Проверьте источники XMLTV на Hub.',
            textAlign: TextAlign.center,
            style: theme.textTheme.bodyMedium,
          ),
        ),
      );
    }
    final now = _now;
    // Window: 1 hour back (rounded to 30 min) and 8 hours forward.
    final flooredMinute = (now.minute ~/ 30) * 30;
    final windowStart = DateTime(
      now.year,
      now.month,
      now.day,
      now.hour,
      flooredMinute,
    ).subtract(const Duration(minutes: 30));
    const windowMinutes = 8 * 60;
    const pxPerMinute = 4.6;
    final timelineWidth = windowMinutes * pxPerMinute;
    final nowLeft = now.difference(windowStart).inMinutes * pxPerMinute;
    const nameWidth = 132.0;

    String timeLabel(DateTime value) =>
        '${value.hour.toString().padLeft(2, '0')}:'
        '${value.minute.toString().padLeft(2, '0')}';

    final ticks = <Widget>[];
    for (var minute = 0; minute <= windowMinutes; minute += 30) {
      final time = windowStart.add(Duration(minutes: minute));
      final left = minute * pxPerMinute;
      ticks.add(
        Positioned(
          left: left,
          top: 6,
          child: Container(
            width: 1,
            height: 14,
            color: theme.colorScheme.outlineVariant,
          ),
        ),
      );
      ticks.add(
        Positioned(
          left: left + 4,
          top: 2,
          child: Text(
            timeLabel(time),
            style: theme.textTheme.labelSmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (_c.epgTruncated)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 6),
            child: Text(
              'Показаны первые 120 каналов с EPG — уточните группу или поиск.',
              style: theme.textTheme.labelSmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ),
        Expanded(
          child: SingleChildScrollView(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SizedBox(
                  width: nameWidth,
                  child: Column(
                    children: [
                      SizedBox(
                        height: 28,
                        child: Padding(
                          padding: const EdgeInsets.only(left: 10),
                          child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(
                              'Канал',
                              style: theme.textTheme.labelSmall,
                            ),
                          ),
                        ),
                      ),
                      for (final channel in channels)
                        InkWell(
                          onTap: () => unawaited(_playLive(channel)),
                          child: Container(
                            height: 54,
                            padding: const EdgeInsets.symmetric(horizontal: 8),
                            decoration: BoxDecoration(
                              border: Border(
                                bottom: BorderSide(
                                  color: theme.colorScheme.outlineVariant
                                      .withValues(alpha: 0.4),
                                ),
                              ),
                            ),
                            child: Row(
                              children: [
                                Expanded(
                                  child: Text(
                                    channel.name,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.bodySmall?.copyWith(
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ),
                                if (channel.hasCatchup)
                                  Icon(
                                    Icons.history,
                                    size: 14,
                                    color: theme.colorScheme.tertiary,
                                  ),
                              ],
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
                Expanded(
                  child: SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: SizedBox(
                      width: timelineWidth,
                      child: Column(
                        children: [
                          SizedBox(height: 28, child: Stack(children: ticks)),
                          for (final channel in channels)
                            _buildGridRow(
                              context,
                              channel,
                              windowStart,
                              windowMinutes,
                              pxPerMinute,
                              timelineWidth,
                              now,
                            ),
                        ],
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
        if (nowLeft >= 0 && nowLeft <= timelineWidth)
          // The "now" marker is painted inside each row via a border line.
          const SizedBox.shrink(),
      ],
    );
  }

  Widget _buildGridRow(
    BuildContext context,
    IptvChannel channel,
    DateTime windowStart,
    int windowMinutes,
    double pxPerMinute,
    double timelineWidth,
    DateTime now,
  ) {
    final theme = Theme.of(context);
    final windowEnd = windowStart.add(Duration(minutes: windowMinutes));
    final blocks = <Widget>[];
    for (final program in channel.programs) {
      if (!program.stop.isAfter(windowStart) ||
          !program.start.isBefore(windowEnd)) {
        continue;
      }
      final startMin =
          program.start.difference(windowStart).inMilliseconds / 60000;
      final stopMin =
          program.stop.difference(windowStart).inMilliseconds / 60000;
      final left = (startMin.clamp(0, windowMinutes)) * pxPerMinute;
      final right = (stopMin.clamp(0, windowMinutes)) * pxPerMinute;
      final width = (right - left) < 28 ? 28.0 : (right - left);
      final current = program.isCurrent(now);
      final past = program.isPast(now);
      final canCatchup =
          past && channel.catchupUrlFor(program, now: now) != null;
      final bg = current
          ? theme.colorScheme.primaryContainer
          : past
          ? theme.colorScheme.surfaceContainerHighest.withValues(alpha: 0.6)
          : theme.colorScheme.surfaceContainerHigh;
      final fg = current
          ? theme.colorScheme.onPrimaryContainer
          : theme.colorScheme.onSurface;
      final hasReminder = _c.hasReminderForProgram(channel, program);
      final showRemindButton = !past && width >= 64;
      blocks.add(
        Positioned(
          left: left,
          top: 4,
          width: width - 2,
          height: 46,
          child: Material(
            color: bg,
            borderRadius: BorderRadius.circular(8),
            child: InkWell(
              borderRadius: BorderRadius.circular(8),
              onTap: () => unawaited(_onProgramTap(channel, program)),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(8, 2, 2, 2),
                child: Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Text(
                            program.title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.labelMedium?.copyWith(
                              color: fg,
                              fontWeight: current
                                  ? FontWeight.w800
                                  : FontWeight.w600,
                            ),
                          ),
                          Text(
                            '${_hm(program.start)}–${_hm(program.stop)}'
                            '${canCatchup ? ' • архив' : ''}'
                            '${hasReminder ? ' • напоминание' : ''}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: fg.withValues(alpha: 0.75),
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (showRemindButton)
                      IconButton(
                        key: ValueKey(
                          'iptv-epg-remind-${channel.id}-'
                          '${program.start.millisecondsSinceEpoch}',
                        ),
                        style: IconButton.styleFrom(
                          minimumSize: const Size(28, 28),
                          padding: EdgeInsets.zero,
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                        ),
                        iconSize: 17,
                        tooltip: hasReminder
                            ? 'Убрать напоминание'
                            : 'Напомнить',
                        onPressed: () =>
                            unawaited(_toggleReminder(channel, program)),
                        icon: Icon(
                          hasReminder
                              ? Icons.notifications_active
                              : Icons.notifications_none,
                          color: hasReminder
                              ? theme.colorScheme.tertiary
                              : fg.withValues(alpha: 0.75),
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
    final nowLeft = now.difference(windowStart).inMinutes * pxPerMinute;
    return Container(
      height: 54,
      width: timelineWidth,
      decoration: BoxDecoration(
        border: Border(
          bottom: BorderSide(
            color: theme.colorScheme.outlineVariant.withValues(alpha: 0.4),
          ),
        ),
      ),
      child: Stack(
        children: [
          if (nowLeft >= 0 && nowLeft <= timelineWidth)
            Positioned(
              left: nowLeft,
              top: 0,
              bottom: 0,
              child: Container(width: 2, color: theme.colorScheme.primary),
            ),
          ...blocks,
        ],
      ),
    );
  }

  static String _hm(DateTime value) =>
      '${value.hour.toString().padLeft(2, '0')}:${value.minute.toString().padLeft(2, '0')}';
}

/// Bottom sheet listing saved EPG reminders with removal.
class _IptvRemindersSheet extends StatelessWidget {
  const _IptvRemindersSheet({required this.controller, this.clock});

  final IptvController controller;
  final DateTime Function()? clock;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) {
        final now = (clock ?? DateTime.now)();
        final reminders = controller.upcomingReminders(now);
        return SafeArea(
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.of(context).size.height * 0.82,
            ),
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
              children: [
                Text(
                  'Напоминания (${reminders.length})',
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  'За 5 минут до начала передачи появится уведомление с '
                  'кнопкой «Смотреть».',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 12),
                if (reminders.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 16),
                    child: Column(
                      children: [
                        Icon(
                          Icons.notifications_off_outlined,
                          size: 44,
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                        const SizedBox(height: 8),
                        Text(
                          'Напоминаний нет',
                          style: theme.textTheme.titleSmall,
                        ),
                        const SizedBox(height: 4),
                        Text(
                          'Нажмите на колокольчик у передачи в списке каналов '
                          'или в сетке EPG, чтобы напомнить о ней.',
                          textAlign: TextAlign.center,
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  )
                else
                  for (final reminder in reminders)
                    Card(
                      key: ValueKey('iptv-reminder-${reminder.key}'),
                      margin: const EdgeInsets.only(bottom: 8),
                      child: Padding(
                        padding: const EdgeInsets.fromLTRB(12, 8, 4, 8),
                        child: Row(
                          children: [
                            Icon(
                              reminder.start.isAfter(now)
                                  ? Icons.notifications_active_outlined
                                  : Icons.live_tv_outlined,
                              color: theme.colorScheme.tertiary,
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    reminder.programTitle.isEmpty
                                        ? 'Передача без названия'
                                        : reminder.programTitle,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.titleSmall,
                                  ),
                                  const SizedBox(height: 2),
                                  Text(
                                    '${reminder.channelName} • '
                                    '${_IptvScreenState._hm(reminder.start)}–'
                                    '${_IptvScreenState._hm(reminder.stop)}'
                                    '${reminder.start.isAfter(now) ? '' : ' • сейчас в эфире'}',
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.bodySmall?.copyWith(
                                      color: theme.colorScheme.onSurfaceVariant,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            IconButton(
                              key: ValueKey(
                                'iptv-reminder-remove-${reminder.key}',
                              ),
                              tooltip: 'Удалить напоминание',
                              onPressed: () => unawaited(
                                controller.removeReminder(
                                  reminder.channelId,
                                  reminder.startEpochMs,
                                ),
                              ),
                              icon: const Icon(Icons.delete_outline),
                            ),
                          ],
                        ),
                      ),
                    ),
                const SizedBox(height: 4),
                Align(
                  alignment: Alignment.centerRight,
                  child: FilledButton(
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('Закрыть'),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}
