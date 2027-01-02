import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../../ui/design_tokens.dart';
import 'iptv_controller.dart';
import 'iptv_models.dart';
import 'iptv_program_sheet.dart';

/// Debounce applied to the EPG programme search input.
const Duration kIptvProgramSearchDebounce = Duration(milliseconds: 350);

/// Formats an EPG search hit time range (`HH:mm–HH:mm`, adding `dd.MM` when
/// the day differs from [now] or between start and stop).
String formatProgramHitRange(DateTime? start, DateTime? stop, DateTime now) {
  String two(int value) => value.toString().padLeft(2, '0');
  String hm(DateTime value) => '${two(value.hour)}:${two(value.minute)}';
  String dm(DateTime value) => '${two(value.day)}.${two(value.month)}';
  bool sameDay(DateTime a, DateTime b) =>
      a.year == b.year && a.month == b.month && a.day == b.day;

  final localNow = now.toLocal();
  final startLocal = start?.toLocal();
  final stopLocal = stop?.toLocal();
  if (startLocal == null && stopLocal == null) return '';
  if (startLocal != null && stopLocal != null) {
    final startLabel = sameDay(startLocal, localNow)
        ? hm(startLocal)
        : '${dm(startLocal)} ${hm(startLocal)}';
    final stopLabel = sameDay(stopLocal, startLocal)
        ? hm(stopLocal)
        : '${dm(stopLocal)} ${hm(stopLocal)}';
    return '$startLabel–$stopLabel';
  }
  final single = (startLocal ?? stopLocal)!;
  return sameDay(single, localNow) ? hm(single) : '${dm(single)} ${hm(single)}';
}

/// Builds an [IptvProgram] from a Hub search hit when both timestamps are
/// valid; returns `null` for hits without a usable time range.
IptvProgram? programFromProgramHit(ProgramHit hit) {
  final start = hit.start?.toLocal();
  final stop = hit.stop?.toLocal();
  if (start == null || stop == null || !stop.isAfter(start)) return null;
  return IptvProgram(
    title: hit.title,
    description: hit.description,
    start: start,
    stop: stop,
  );
}

enum _ProgramHitInfoAction { watchChannel }

/// Opens the EPG programme search sheet (`GET /iptv/programs/search`).
///
/// The sheet debounces the query, renders loading/empty/error states and on a
/// result tap either opens the existing channel programme sheet (when the
/// channel is present in the loaded list) or shows the hit details with a
/// «Смотреть канал» action (or an honest "channel not found" note).
Future<void> showIptvProgramSearchSheet(
  BuildContext context, {
  required IptvController controller,
  required DateTime Function() now,
  required Future<void> Function(IptvChannel channel, IptvProgram program)
  onToggleReminder,
  required Future<void> Function(
    IptvChannel channel,
    IptvProgram program,
    IptvProgramSheetAction action,
  )
  onProgramAction,
  required Future<void> Function(IptvChannel channel) onPlayChannel,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (_) => _IptvProgramSearchSheet(
      controller: controller,
      now: now,
      onToggleReminder: onToggleReminder,
      onProgramAction: onProgramAction,
      onPlayChannel: onPlayChannel,
    ),
  );
}

class _IptvProgramSearchSheet extends StatefulWidget {
  const _IptvProgramSearchSheet({
    required this.controller,
    required this.now,
    required this.onToggleReminder,
    required this.onProgramAction,
    required this.onPlayChannel,
  });

  final IptvController controller;
  final DateTime Function() now;
  final Future<void> Function(IptvChannel channel, IptvProgram program)
  onToggleReminder;
  final Future<void> Function(
    IptvChannel channel,
    IptvProgram program,
    IptvProgramSheetAction action,
  )
  onProgramAction;
  final Future<void> Function(IptvChannel channel) onPlayChannel;

  @override
  State<_IptvProgramSearchSheet> createState() =>
      _IptvProgramSearchSheetState();
}

class _IptvProgramSearchSheetState extends State<_IptvProgramSearchSheet> {
  final TextEditingController _textController = TextEditingController();
  Timer? _debounce;
  int _seq = 0;
  String _query = '';
  String _submittedQuery = '';
  List<ProgramHit> _results = const <ProgramHit>[];
  bool _loading = false;
  bool _searched = false;
  String? _error;

  @override
  void dispose() {
    _debounce?.cancel();
    _textController.dispose();
    super.dispose();
  }

  void _onChanged(String raw) {
    final q = raw.trim();
    _debounce?.cancel();
    _seq++;
    if (q.isEmpty) {
      setState(() {
        _query = '';
        _submittedQuery = '';
        _results = const <ProgramHit>[];
        _loading = false;
        _searched = false;
        _error = null;
      });
      return;
    }
    if (q != _query) {
      setState(() {
        _query = q;
        _error = null;
        if (q != _submittedQuery) {
          _results = const <ProgramHit>[];
          _searched = false;
        }
      });
    }
    _debounce = Timer(kIptvProgramSearchDebounce, () => _runSearch(q));
  }

  void _submit() {
    _debounce?.cancel();
    final q = _query.trim();
    if (q.isEmpty) return;
    unawaited(_runSearch(q));
  }

  Future<void> _runSearch(String raw) async {
    final query = raw.trim();
    if (query.isEmpty) return;
    final seq = ++_seq;
    if (!mounted) return;
    setState(() {
      _loading = true;
      _error = null;
      _searched = true;
      _submittedQuery = query;
    });
    try {
      final hits = await widget.controller.searchPrograms(query);
      if (!mounted || seq != _seq) return;
      setState(() {
        _results = hits;
        _loading = false;
        _error = null;
      });
    } catch (error) {
      if (!mounted || seq != _seq) return;
      setState(() {
        _loading = false;
        _results = const <ProgramHit>[];
        _error = _errorText(error);
      });
    }
  }

  String _errorText(Object error) {
    if (error is HubApiException) {
      final message = error.message.trim();
      if (message.isNotEmpty) return message;
    }
    return 'Не удалось выполнить поиск по программам';
  }

  String _channelNameFor(ProgramHit hit) {
    final name = hit.channelName.trim();
    if (name.isNotEmpty) return name;
    final channel = widget.controller.channelById(hit.channelId);
    if (channel != null && channel.name.trim().isNotEmpty) {
      return channel.name.trim();
    }
    final id = hit.channelId.trim();
    return id.isEmpty ? 'Канал' : id;
  }

  Future<void> _onResultTap(int index) async {
    if (index < 0 || index >= _results.length) return;
    final hit = _results[index];
    final channel = widget.controller.channelById(hit.channelId);
    final program = programFromProgramHit(hit);
    if (channel != null && program != null) {
      final action = await showIptvProgramSheet(
        context,
        controller: widget.controller,
        channel: channel,
        program: program,
        now: widget.now(),
        playLabel: 'Смотреть канал',
        onToggleReminder: () => widget.onToggleReminder(channel, program),
      );
      if (!mounted || action == null) return;
      Navigator.of(context).pop();
      await widget.onProgramAction(channel, program, action);
      return;
    }
    final infoAction = await _showHitInfoSheet(context, hit: hit);
    if (!mounted) return;
    if (infoAction == _ProgramHitInfoAction.watchChannel && channel != null) {
      Navigator.of(context).pop();
      await widget.onPlayChannel(channel);
    }
  }

  Future<_ProgramHitInfoAction?> _showHitInfoSheet(
    BuildContext context, {
    required ProgramHit hit,
  }) {
    final channel = widget.controller.channelById(hit.channelId);
    return showModalBottomSheet<_ProgramHitInfoAction>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (_) => _ProgramHitInfoSheet(
        hit: hit,
        channelName: _channelNameFor(hit),
        channelFound: channel != null,
        now: widget.now(),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final keyboardInset = MediaQuery.viewInsetsOf(context).bottom;
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(bottom: keyboardInset),
        child: ConstrainedBox(
          constraints: BoxConstraints(
            maxHeight: MediaQuery.sizeOf(context).height * 0.86,
          ),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    Icon(Icons.manage_search_rounded, color: scheme.primary),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        'Поиск по программам',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleLarge?.copyWith(
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ),
                    IconButton(
                      key: const ValueKey('iptv-program-search-close'),
                      tooltip: 'Закрыть',
                      onPressed: () => Navigator.of(context).maybePop(),
                      icon: const Icon(Icons.close_rounded),
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                TextField(
                  key: const ValueKey('iptv-program-search-field'),
                  controller: _textController,
                  autofocus: true,
                  textInputAction: TextInputAction.search,
                  onChanged: _onChanged,
                  onSubmitted: (_) => _submit(),
                  decoration: InputDecoration(
                    hintText: 'Название передачи или канала…',
                    prefixIcon: const Icon(Icons.search_rounded),
                    isDense: true,
                    suffixIcon: _query.isEmpty
                        ? null
                        : IconButton(
                            key: const ValueKey('iptv-program-search-clear'),
                            tooltip: 'Очистить',
                            icon: const Icon(Icons.close),
                            onPressed: () {
                              _textController.clear();
                              _onChanged('');
                            },
                          ),
                  ),
                ),
                const SizedBox(height: 10),
                Flexible(child: _buildBody(context)),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    if (_query.isEmpty) {
      return _centeredMessage(
        key: const ValueKey('iptv-program-search-hint'),
        icon: Icons.live_tv_outlined,
        title: 'Введите название передачи или канал',
        subtitle: 'Поиск идёт по программе передач всех загруженных каналов.',
      );
    }
    if (_loading) {
      return const Padding(
        key: ValueKey('iptv-program-search-loading'),
        padding: EdgeInsets.symmetric(vertical: 32),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    if (_error != null) {
      return SingleChildScrollView(
        key: const ValueKey('iptv-program-search-error'),
        padding: const EdgeInsets.symmetric(vertical: 20, horizontal: 8),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.error_outline_rounded, size: 40, color: scheme.error),
            const SizedBox(height: 8),
            Text(
              'Не удалось выполнить поиск',
              textAlign: TextAlign.center,
              style: theme.textTheme.titleSmall,
            ),
            const SizedBox(height: 4),
            Text(
              _error!,
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              key: const ValueKey('iptv-program-search-retry'),
              onPressed: () => unawaited(_runSearch(_query)),
              icon: const Icon(Icons.refresh),
              label: const Text('Повторить'),
            ),
          ],
        ),
      );
    }
    if (_searched && _results.isEmpty) {
      return _centeredMessage(
        key: const ValueKey('iptv-program-search-empty'),
        icon: Icons.search_off_rounded,
        title: 'Программы не найдены',
        subtitle: 'Попробуйте изменить запрос или проверить название канала.',
      );
    }
    if (_results.isEmpty) {
      return _centeredMessage(
        key: const ValueKey('iptv-program-search-hint'),
        icon: Icons.live_tv_outlined,
        title: 'Введите название передачи или канал',
        subtitle: 'Поиск идёт по программе передач всех загруженных каналов.',
      );
    }
    final now = widget.now();
    return ListView.builder(
      shrinkWrap: true,
      padding: const EdgeInsets.only(bottom: 4),
      itemCount: _results.length,
      itemBuilder: (context, index) =>
          _buildResultTile(context, index, _results[index], now),
    );
  }

  Widget _centeredMessage({
    required Key key,
    required IconData icon,
    required String title,
    required String subtitle,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return SingleChildScrollView(
      key: key,
      padding: const EdgeInsets.symmetric(vertical: 24, horizontal: 8),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 44, color: scheme.onSurfaceVariant),
          const SizedBox(height: 10),
          Text(
            title,
            textAlign: TextAlign.center,
            style: theme.textTheme.titleSmall,
          ),
          const SizedBox(height: 4),
          Text(
            subtitle,
            textAlign: TextAlign.center,
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildResultTile(
    BuildContext context,
    int index,
    ProgramHit hit,
    DateTime now,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final start = hit.start?.toLocal();
    final stop = hit.stop?.toLocal();
    final live =
        start != null &&
        stop != null &&
        !now.isBefore(start) &&
        now.isBefore(stop);
    final range = formatProgramHitRange(start, stop, now);
    final title = hit.title.trim().isEmpty
        ? 'Передача без названия'
        : hit.title.trim();
    final description = hit.description.trim();
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Material(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.72),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.5)),
        ),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          key: ValueKey('iptv-program-search-result-$index'),
          onTap: () => unawaited(_onResultTap(index)),
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        _channelNameFor(hit),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.labelLarge?.copyWith(
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ),
                    if (live) ...[
                      const SizedBox(width: 8),
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 8,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: scheme.tertiaryContainer,
                          borderRadius: BorderRadius.circular(OmniRadii.pill),
                        ),
                        child: Text(
                          'Сейчас в эфире',
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onTertiaryContainer,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
                const SizedBox(height: 2),
                Text(
                  title,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                if (range.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(
                    range,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
                if (description.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(
                    description,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _ProgramHitInfoSheet extends StatelessWidget {
  const _ProgramHitInfoSheet({
    required this.hit,
    required this.channelName,
    required this.channelFound,
    required this.now,
  });

  final ProgramHit hit;
  final String channelName;
  final bool channelFound;
  final DateTime now;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final title = hit.title.trim().isEmpty
        ? 'Передача без названия'
        : hit.title.trim();
    final description = hit.description.trim();
    final range = formatProgramHitRange(
      hit.start?.toLocal(),
      hit.stop?.toLocal(),
      now,
    );
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * 0.85,
        ),
        child: SingleChildScrollView(
          key: const ValueKey('iptv-program-search-details'),
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                channelName,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w800,
                ),
              ),
              const SizedBox(height: 6),
              Text(
                title,
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.titleLarge,
              ),
              if (range.isNotEmpty) ...[
                const SizedBox(height: 4),
                Text(
                  range,
                  style: theme.textTheme.labelLarge?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
              if (description.isNotEmpty) ...[
                const SizedBox(height: 10),
                Text(
                  description,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
              const SizedBox(height: 14),
              if (channelFound)
                FilledButton.icon(
                  key: const ValueKey('iptv-program-search-watch-button'),
                  onPressed: () =>
                      Navigator.of(context)
                          .pop(_ProgramHitInfoAction.watchChannel),
                  icon: const Icon(Icons.play_arrow_rounded),
                  label: const Text('Смотреть канал'),
                )
              else
                Row(
                  key: const ValueKey('iptv-program-search-channel-missing'),
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(
                      Icons.info_outline_rounded,
                      size: 18,
                      color: scheme.onSurfaceVariant,
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        'Канал не найден в текущем плейлисте — '
                        'дождитесь загрузки списка каналов или обновите IPTV.',
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                  ],
                ),
              const SizedBox(height: 12),
              Align(
                alignment: Alignment.centerRight,
                child: OutlinedButton(
                  key: const ValueKey('iptv-program-search-details-close'),
                  onPressed: () => Navigator.of(context).pop(),
                  child: const Text('Закрыть'),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
