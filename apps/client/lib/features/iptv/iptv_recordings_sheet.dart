import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../ui/design_tokens.dart';
import 'dvr_recorder.dart';
import 'iptv_models.dart';

/// Duration choices offered before starting an IPTV recording.
const List<int> kIptvRecordDurations = <int>[15, 30, 60, 120];

/// Human-readable size of a recording file (Russian units).
String formatDvrRecordingSize(int bytes) {
  if (bytes < 1024) return '$bytes Б';
  final kb = bytes / 1024;
  if (kb < 1024) {
    final value = kb.toStringAsFixed(kb >= 100 ? 0 : 1).replaceAll('.', ',');
    return '$value КБ';
  }
  final mb = kb / 1024;
  if (mb < 1024) {
    final value = mb.toStringAsFixed(mb >= 100 ? 0 : 1).replaceAll('.', ',');
    return '$value МБ';
  }
  final gb = mb / 1024;
  return '${gb.toStringAsFixed(2).replaceAll('.', ',')} ГБ';
}

String _two(int value) => value.toString().padLeft(2, '0');

String formatDvrRecordingDate(DateTime value) {
  final local = value.toLocal();
  return '${_two(local.day)}.${_two(local.month)}.${local.year} '
      '${_two(local.hour)}:${_two(local.minute)}';
}

/// Bottom sheet with recording duration options (15/30/60/120 minutes).
///
/// Adapted from `donors/plezy/lib/screens/livetv/record_options_sheet.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
Future<Duration?> showIptvRecordOptionsSheet(
  BuildContext context, {
  required IptvChannel channel,
}) {
  return showModalBottomSheet<Duration>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (_) => _IptvRecordOptionsSheet(channel: channel),
  );
}

class _IptvRecordOptionsSheet extends StatelessWidget {
  const _IptvRecordOptionsSheet({required this.channel});

  final IptvChannel channel;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final current = channel.currentProgram;
    return SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text('Запись эфира', style: theme.textTheme.titleLarge),
            const SizedBox(height: 4),
            Text(
              channel.name,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.titleSmall?.copyWith(
                fontWeight: FontWeight.w800,
              ),
            ),
            if (current != null) ...[
              const SizedBox(height: 2),
              Text(
                'Сейчас в эфире: ${current.title}',
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ],
            const SizedBox(height: 10),
            Text(
              'Запись начнётся сразу и остановится по таймеру или вручную. '
              'Файл сохранится в папке записей устройства.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 12),
            for (final minutes in kIptvRecordDurations)
              Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: ListTile(
                  key: ValueKey('record-duration-$minutes'),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(OmniRadii.control),
                    side: BorderSide(color: scheme.outlineVariant),
                  ),
                  tileColor: scheme.surfaceContainerHigh.withValues(alpha: 0.5),
                  leading: const Icon(Icons.fiber_manual_record_outlined),
                  title: Text('$minutes мин'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () =>
                      Navigator.of(context).pop(Duration(minutes: minutes)),
                ),
              ),
            const SizedBox(height: 4),
            Align(
              alignment: Alignment.centerRight,
              child: TextButton(
                onPressed: () => Navigator.of(context).pop(),
                child: const Text('Отмена'),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Bottom sheet listing saved and active DVR recordings.
///
/// Adapted from
/// `donors/moonfin/lib/ui/screens/livetv/live_tv_recordings_screen.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
Future<void> showIptvRecordingsSheet(
  BuildContext context, {
  required DvrRecorder recorder,
  Future<void> Function(String path, String title)? onPlayRecording,
  VoidCallback? onChanged,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (_) => _IptvRecordingsSheet(
      recorder: recorder,
      onPlayRecording: onPlayRecording,
      onChanged: onChanged,
    ),
  );
}

class _IptvRecordingsSheet extends StatefulWidget {
  const _IptvRecordingsSheet({
    required this.recorder,
    required this.onPlayRecording,
    required this.onChanged,
  });

  final DvrRecorder recorder;
  final Future<void> Function(String path, String title)? onPlayRecording;
  final VoidCallback? onChanged;

  @override
  State<_IptvRecordingsSheet> createState() => _IptvRecordingsSheetState();
}

class _IptvRecordingsSheetState extends State<_IptvRecordingsSheet> {
  List<DvrRecording> _recordings = const <DvrRecording>[];
  bool _loading = true;
  String? _error;
  StreamSubscription<DvrRecording>? _subscription;

  @override
  void initState() {
    super.initState();
    _subscription = widget.recorder.updates.listen(_onUpdate);
    unawaited(_load());
  }

  @override
  void dispose() {
    _subscription?.cancel();
    _subscription = null;
    super.dispose();
  }

  void _onUpdate(DvrRecording recording) {
    if (!mounted) return;
    final next = <DvrRecording>[
      for (final item in _recordings)
        if (item.id != recording.id) item,
      recording,
    ]..sort((a, b) => b.startedAtMs.compareTo(a.startedAtMs));
    setState(() {
      _recordings = next;
      _loading = false;
      _error = null;
    });
  }

  Future<void> _load() async {
    try {
      final list = await widget.recorder.listRecordings();
      if (!mounted) return;
      setState(() {
        _recordings = list;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = 'Не удалось загрузить записи: $e';
      });
    }
  }

  Future<void> _stop(String id) async {
    try {
      await widget.recorder.stopRecording(id);
      widget.onChanged?.call();
      await _load();
    } catch (e) {
      _snack('Не удалось остановить запись: $e');
    }
  }

  Future<void> _delete(String id) async {
    try {
      await widget.recorder.deleteRecording(id);
      if (mounted) {
        setState(() {
          _recordings = _recordings
              .where((recording) => recording.id != id)
              .toList(growable: false);
        });
      }
      widget.onChanged?.call();
    } catch (e) {
      _snack('Не удалось удалить запись: $e');
    }
  }

  Future<void> _play(DvrRecording recording) async {
    final callback = widget.onPlayRecording;
    if (callback == null) {
      _snack('Воспроизведение недоступно. Файл: ${recording.filePath}');
      return;
    }
    try {
      await callback(recording.filePath, recording.title);
    } catch (e) {
      _snack('Не удалось открыть запись: $e');
    }
  }

  void _snack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  String _statusLabel(String status) {
    return switch (status) {
      'recording' => 'Идёт запись',
      'done' => 'Готово',
      'failed' => 'Ошибка',
      'stopped' => 'Остановлено',
      _ => status,
    };
  }

  IconData _statusIcon(String status) {
    return switch (status) {
      'recording' => Icons.fiber_manual_record_rounded,
      'done' => Icons.check_circle_outline_rounded,
      'failed' => Icons.error_outline_rounded,
      'stopped' => Icons.stop_circle_outlined,
      _ => Icons.video_file_outlined,
    };
  }

  Color _statusColor(ColorScheme scheme, String status) {
    return switch (status) {
      'recording' => scheme.error,
      'done' => scheme.tertiary,
      'failed' => scheme.error,
      _ => scheme.onSurfaceVariant,
    };
  }

  Widget _buildCard(BuildContext context, DvrRecording recording) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final status = recording.status;
    final title = recording.title.trim().isEmpty
        ? recording.channelName
        : recording.title;
    final meta =
        '${_statusLabel(status)} • ${formatDvrRecordingSize(recording.bytes)}'
        ' • ${formatDvrRecordingDate(recording.startedAt)}';
    return Card(
      key: ValueKey('recording-card-${recording.id}'),
      margin: const EdgeInsets.only(bottom: 8),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Padding(
                  padding: const EdgeInsets.only(top: 2),
                  child: Icon(
                    _statusIcon(status),
                    size: 20,
                    color: _statusColor(scheme, status),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        title,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        meta,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            if (recording.error != null &&
                recording.error!.trim().isNotEmpty) ...[
              const SizedBox(height: 4),
              Text(
                recording.error!,
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
              ),
            ],
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: [
                if (recording.isRecording)
                  FilledButton.tonal(
                    key: ValueKey('recording-stop-${recording.id}'),
                    onPressed: () => unawaited(_stop(recording.id)),
                    child: const Text('Остановить'),
                  )
                else if (!recording.isFailed)
                  FilledButton(
                    key: ValueKey('recording-play-${recording.id}'),
                    onPressed: () => unawaited(_play(recording)),
                    child: const Text('Смотреть'),
                  ),
                OutlinedButton(
                  key: ValueKey('recording-delete-${recording.id}'),
                  onPressed: () => unawaited(_delete(recording.id)),
                  child: const Text('Удалить'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * 0.85,
        ),
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          children: [
            Text('Записи эфира', style: theme.textTheme.titleLarge),
            const SizedBox(height: 4),
            Text(
              'Записи сохраняются на устройстве. Активную запись можно '
              'остановить, готовую — открыть в плеере.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 12),
            if (_loading)
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 20),
                child: Center(child: CircularProgressIndicator()),
              )
            else if (_error != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 12),
                child: Column(
                  children: [
                    Text(
                      _error!,
                      textAlign: TextAlign.center,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: scheme.error,
                      ),
                    ),
                    const SizedBox(height: 8),
                    OutlinedButton(
                      onPressed: () => unawaited(_load()),
                      child: const Text('Повторить'),
                    ),
                  ],
                ),
              )
            else if (_recordings.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 16),
                child: Column(
                  children: [
                    Icon(
                      Icons.video_library_outlined,
                      size: 44,
                      color: scheme.onSurfaceVariant,
                    ),
                    const SizedBox(height: 8),
                    Text('Записей пока нет', style: theme.textTheme.titleSmall),
                    const SizedBox(height: 4),
                    Text(
                      'Нажмите «Записать эфир» на канале, чтобы сохранить '
                      'передачу.',
                      textAlign: TextAlign.center,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              )
            else
              for (final recording in _recordings)
                _buildCard(context, recording),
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
  }
}
