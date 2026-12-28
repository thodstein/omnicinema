import 'dart:async';

import 'package:file_selector/file_selector.dart';
import 'package:material_ui/material_ui.dart';

import '../../data/app_database.dart';
import 'download_manager.dart';

/// Offline downloads screen: queue, progress, resume/pause, delete, directory
/// selection on Desktop and honest unsupported state on TV/Web.
class DownloadsScreen extends StatefulWidget {
  const DownloadsScreen({
    super.key,
    required this.manager,
    this.onPlayLocal,
    this.pickDirectory,
  });

  final DownloadManager manager;

  /// Opens a finished download in the player.
  final ValueChanged<DownloadTask>? onPlayLocal;

  /// Test hook overriding the platform directory picker.
  final Future<String?> Function()? pickDirectory;

  @override
  State<DownloadsScreen> createState() => _DownloadsScreenState();
}

class _DownloadsScreenState extends State<DownloadsScreen> {
  String _customDir = '';

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    await widget.manager.refresh();
    final dir = await widget.manager.customDirectory();
    if (!mounted) return;
    setState(() => _customDir = dir ?? '');
  }

  Future<void> _pickDirectory() async {
    String? path;
    try {
      if (widget.pickDirectory != null) {
        path = await widget.pickDirectory!();
      } else {
        path = await getDirectoryPath(confirmButtonText: 'Выбрать папку');
      }
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        SnackBar(content: Text('Не удалось открыть выбор папки: $e')),
      );
      return;
    }
    if (path == null || path.trim().isEmpty) return;
    final ok = await widget.manager.setCustomDirectory(path);
    if (!mounted) return;
    setState(() => _customDir = ok ? path!.trim() : _customDir);
    final text = ok
        ? 'Папка загрузок: ${path.trim()}'
        : (widget.manager.error ?? 'Не удалось изменить папку');
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _resetDirectory() async {
    await widget.manager.resetCustomDirectory();
    if (!mounted) return;
    setState(() => _customDir = '');
  }

  static String _fmtBytes(int bytes) {
    if (bytes <= 0) return '0 Б';
    const units = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'];
    var value = bytes.toDouble();
    var index = 0;
    while (value >= 1024 && index < units.length - 1) {
      value /= 1024;
      index++;
    }
    return '${value.toStringAsFixed(index == 0 ? 0 : 1)} ${units[index]}';
  }

  static String _statusLabel(DownloadTask task) {
    switch (task.status) {
      case 'queued':
        return 'В очереди';
      case 'active':
        return 'Загружается';
      case 'paused':
        return 'Пауза';
      case 'done':
        return 'Готово';
      case 'error':
        return 'Ошибка';
      default:
        return task.status;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Офлайн-загрузки'),
        actions: [
          if (widget.manager.supported)
            IconButton(
              tooltip: 'Обновить',
              onPressed: () => unawaited(_load()),
              icon: const Icon(Icons.refresh),
            ),
        ],
      ),
      body: AnimatedBuilder(
        animation: widget.manager,
        builder: (context, _) {
          final manager = widget.manager;
          if (!manager.supported) {
            return Center(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      Icons.cloud_off_outlined,
                      size: 56,
                      color: Theme.of(context).colorScheme.onSurfaceVariant,
                    ),
                    const SizedBox(height: 12),
                    Text(
                      'Офлайн-загрузки недоступны на этом устройстве',
                      style: Theme.of(context).textTheme.titleMedium,
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 6),
                    Text(
                      'На телевизоре и в браузере используется потоковое '
                      'воспроизведение. Скачивание работает на телефоне '
                      'и компьютере.',
                      style: Theme.of(context).textTheme.bodySmall,
                      textAlign: TextAlign.center,
                    ),
                  ],
                ),
              ),
            );
          }
          final tasks = manager.tasks;
          return ListView(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 28),
            children: [
              if (manager.allowsCustomDirectory)
                Card(
                  child: ListTile(
                    leading: const Icon(Icons.folder_outlined),
                    title: const Text('Папка загрузок'),
                    subtitle: Text(
                      _customDir.isEmpty
                          ? 'По умолчанию (папка загрузок системы)'
                          : _customDir,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                    trailing: Wrap(
                      spacing: 4,
                      children: [
                        if (_customDir.isNotEmpty)
                          TextButton(
                            onPressed: () => unawaited(_resetDirectory()),
                            child: const Text('Сбросить'),
                          ),
                        FilledButton.tonal(
                          onPressed: () => unawaited(_pickDirectory()),
                          child: const Text('Выбрать'),
                        ),
                      ],
                    ),
                  ),
                ),
              if (manager.error != null)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 6),
                  child: Text(
                    manager.error!,
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
              if (manager.message != null)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 6),
                  child: Text(
                    manager.message!,
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
              if (tasks.isEmpty)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 48),
                  child: Column(
                    children: [
                      Icon(
                        Icons.download_outlined,
                        size: 52,
                        color: Theme.of(context).colorScheme.onSurfaceVariant,
                      ),
                      const SizedBox(height: 10),
                      const Text('Загрузок пока нет'),
                      const SizedBox(height: 4),
                      Text(
                        'Откройте карточку фильма или сериала и нажмите '
                        '«Скачать» у подходящего потока.',
                        textAlign: TextAlign.center,
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ],
                  ),
                ),
              for (final task in tasks) _buildTaskCard(context, task),
            ],
          );
        },
      ),
    );
  }

  Widget _buildTaskCard(BuildContext context, DownloadTask task) {
    final manager = widget.manager;
    final theme = Theme.of(context);
    final active = task.status == 'active';
    final paused = task.status == 'paused';
    final queued = task.status == 'queued';
    final done = task.status == 'done';
    final error = task.status == 'error';
    final ratio = task.totalBytes > 0
        ? (task.downloadedBytes / task.totalBytes).clamp(0.0, 1.0)
        : null;
    final sizeText = [
      if (task.downloadedBytes > 0) _fmtBytes(task.downloadedBytes),
      if (task.totalBytes > 0) '/ ${_fmtBytes(task.totalBytes)}',
      if (ratio != null) '(${(ratio * 100).round()}%)',
      if (task.sourceLabel.trim().isNotEmpty) task.sourceLabel.trim(),
    ].join(' ');
    return Card(
      margin: const EdgeInsets.only(bottom: 10),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(
                  done
                      ? Icons.offline_pin
                      : error
                      ? Icons.error_outline
                      : paused
                      ? Icons.pause_circle_outline
                      : queued
                      ? Icons.schedule
                      : Icons.downloading,
                  color: error
                      ? theme.colorScheme.error
                      : theme.colorScheme.primary,
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        task.title,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '${_statusLabel(task)}${sizeText.isEmpty ? '' : ' • $sizeText'}',
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            if (active || paused || error) ...[
              const SizedBox(height: 8),
              LinearProgressIndicator(value: ratio),
            ],
            if (error && task.error.trim().isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(
                task.error,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.error,
                ),
              ),
            ],
            const SizedBox(height: 6),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                if (done && widget.onPlayLocal != null)
                  FilledButton.icon(
                    onPressed: () => widget.onPlayLocal!(task),
                    icon: const Icon(Icons.play_arrow_rounded),
                    label: const Text('Смотреть'),
                  ),
                if (queued || active)
                  TextButton.icon(
                    onPressed: () => unawaited(manager.pause(task.id)),
                    icon: const Icon(Icons.pause),
                    label: const Text('Пауза'),
                  ),
                if (paused || error)
                  FilledButton.tonalIcon(
                    onPressed: () => unawaited(manager.resume(task.id)),
                    icon: const Icon(Icons.play_arrow),
                    label: const Text('Продолжить'),
                  ),
                const SizedBox(width: 4),
                IconButton(
                  tooltip: 'Удалить загрузку',
                  onPressed: () => unawaited(manager.remove(task.id)),
                  icon: const Icon(Icons.delete_outline),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
