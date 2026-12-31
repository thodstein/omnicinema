import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:cryptography/cryptography.dart';
import 'package:drift/drift.dart' show Value;
import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;

import '../../core/app_config.dart';
import '../../data/app_database.dart';
import '../../data/library_repository.dart';
import 'download_storage.dart';
import 'hls_playlist.dart';

/// User-facing offline download error with a Russian explanation.
class DownloadException implements Exception {
  DownloadException(this.message);

  final String message;

  @override
  String toString() => message;
}

enum _DownloadOutcome { done, paused, cancelled }

/// Background offline download manager (Mobile sandbox / Desktop directory,
/// disabled on TV and Web). Supports direct HTTP files with Range resume and
/// unencrypted HLS (m3u8) streams by concatenating segments into `.ts`.
class DownloadManager extends ChangeNotifier {
  DownloadManager({
    required this.library,
    required this.client,
    DownloadStorage? storage,
    this.checkTvVariant = true,
  }) : _storage = storage ?? createDefaultDownloadStorage();

  final LibraryRepository library;
  final http.Client client;
  final DownloadStorage _storage;
  final bool checkTvVariant;

  String profileType = 'standard';
  List<DownloadTask> tasks = const [];
  bool initialized = false;
  String? error;
  String? message;

  bool _workerRunning = false;
  String? _activeId;
  bool _pauseCurrent = false;
  bool _cancelCurrent = false;
  bool _disposed = false;
  DateTime _lastNotify = DateTime.fromMillisecondsSinceEpoch(0);
  final List<void Function(DownloadTask task)> _completionListeners = [];
  final Set<String> _notifiedCompleted = <String>{};

  /// Registers a callback invoked once per task when it finishes downloading.
  ///
  /// Listeners run synchronously on the worker loop right after the task is
  /// marked `done`; async work started by a listener (e.g. smart downloads
  /// enqueueing the next episode) must not block it.
  void addCompletionListener(void Function(DownloadTask task) listener) {
    if (!_completionListeners.contains(listener)) {
      _completionListeners.add(listener);
    }
  }

  /// Removes a callback registered with [addCompletionListener].
  void removeCompletionListener(void Function(DownloadTask task) listener) {
    _completionListeners.remove(listener);
  }

  void _notifyCompleted(DownloadTask task) {
    if (!_notifiedCompleted.add(task.id)) return;
    for (final listener in List.of(_completionListeners)) {
      try {
        listener(task);
      } catch (_) {
        // A failing listener must never break the download worker loop.
      }
    }
  }

  bool get supported =>
      _storage.supported && !(checkTvVariant && AppConfig.isTvVariant);

  bool get allowsCustomDirectory => supported && _storage.allowsCustomDirectory;

  String? get activeId => _activeId;

  Future<void> init({String? profileType}) async {
    if (profileType != null && profileType.trim().isNotEmpty) {
      this.profileType = profileType.trim();
    }
    try {
      final loaded = await library.listDownloads(this.profileType);
      // Downloads interrupted by app termination become resumable.
      for (final task in loaded) {
        if (task.status == 'active') {
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: task.downloadedBytes,
            status: 'paused',
            error: 'Загрузка была прервана — нажмите «Продолжить»',
          );
        }
      }
      tasks = await library.listDownloads(this.profileType);
    } catch (e) {
      error = 'Не удалось загрузить список загрузок: $e';
    }
    initialized = true;
    if (!_disposed) notifyListeners();
    if (supported && tasks.any((t) => t.status == 'queued')) {
      unawaited(_runQueue());
    }
  }

  Future<void> setProfile(String profile) async {
    if (profile == profileType) return;
    profileType = profile;
    await refresh();
    if (supported && tasks.any((t) => t.status == 'queued')) {
      unawaited(_runQueue());
    }
  }

  Future<void> refresh() async {
    tasks = await library.listDownloads(profileType);
    if (!_disposed) notifyListeners();
  }

  void clearMessages() {
    error = null;
    message = null;
    if (!_disposed) notifyListeners();
  }

  Future<String?> customDirectory() =>
      library.getSetting(profileType, 'downloads', 'directory');

  Future<void> resetCustomDirectory() async {
    if (!allowsCustomDirectory) return;
    await library.setSetting(profileType, 'downloads', 'directory', '');
    message = 'Используется папка загрузок по умолчанию';
    error = null;
    notifyListeners();
  }

  Future<bool> setCustomDirectory(String path) async {
    if (!allowsCustomDirectory) {
      error = 'Выбор папки доступен только на компьютере';
      notifyListeners();
      return false;
    }
    final trimmed = path.trim();
    if (trimmed.isEmpty) {
      error = 'Укажите папку для загрузок';
      notifyListeners();
      return false;
    }
    try {
      await _storage.createDirectory(trimmed);
      await library.setSetting(profileType, 'downloads', 'directory', trimmed);
      message = 'Папка загрузок сохранена';
      error = null;
      notifyListeners();
      return true;
    } catch (e) {
      error = 'Не удалось использовать папку: $e';
      notifyListeners();
      return false;
    }
  }

  Future<String> _directoryFor(String profile) async {
    final custom = await library.getSetting(profile, 'downloads', 'directory');
    if (allowsCustomDirectory && custom != null && custom.trim().isNotEmpty) {
      await _storage.createDirectory(custom.trim());
      return custom.trim();
    }
    return _storage.defaultDirectory(profile);
  }

  String _sanitizeFileName(String input) {
    var value = input
        .replaceAll(RegExp(r'[\\/:*?"<>|\x00-\x1F]'), ' ')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    if (value.length > 90) value = value.substring(0, 90).trim();
    if (value.isEmpty) value = 'omnicinema';
    return value;
  }

  bool _isHls(String url) {
    final path = Uri.tryParse(url)?.path.toLowerCase() ?? '';
    return path.endsWith('.m3u8');
  }

  Future<DownloadTask?> enqueue({
    required String mediaId,
    required String title,
    required String url,
    String posterUrl = '',
    String sourceLabel = '',
    String? profileType,
  }) async {
    final profile = (profileType ?? this.profileType).trim();
    if (!supported) {
      error = 'Офлайн-загрузки недоступны на этом устройстве (ТВ/Web): используется потоковое воспроизведение';
      notifyListeners();
      return null;
    }
    final trimmedUrl = url.trim();
    final uri = Uri.tryParse(trimmedUrl);
    if (uri == null ||
        !(uri.scheme == 'http' || uri.scheme == 'https') ||
        uri.host.isEmpty) {
      error = 'Источник не вернул ссылку для скачивания';
      notifyListeners();
      return null;
    }
    try {
      final existing = await library.listDownloads(profile);
      for (final task in existing) {
        if (task.url == trimmedUrl &&
            task.status != 'error' &&
            task.status != 'cancelled') {
          message = task.status == 'done'
              ? 'Этот поток уже скачан'
              : 'Этот поток уже есть в загрузках';
          error = null;
          tasks = existing;
          notifyListeners();
          return task;
        }
      }
      final dir = await _directoryFor(profile);
      final now = DateTime.now();
      final id = 'dl-${now.microsecondsSinceEpoch}';
      final hls = _isHls(trimmedUrl);
      final ext = hls ? 'ts' : 'mp4';
      final fileName = '${_sanitizeFileName(title)}-$id.$ext';
      final path = _joinPath(dir, fileName);
      await library.upsertDownload(
        DownloadTasksCompanion.insert(
          id: id,
          profileType: profile,
          mediaId: mediaId,
          title: title,
          posterUrl: Value(posterUrl),
          sourceLabel: Value(sourceLabel),
          url: trimmedUrl,
          filePath: path,
          createdAt: now.millisecondsSinceEpoch,
          updatedAt: now.millisecondsSinceEpoch,
        ),
      );
      error = null;
      message = 'Загрузка добавлена в очередь';
      tasks = await library.listDownloads(this.profileType);
      notifyListeners();
      unawaited(_runQueue());
      return tasks.where((t) => t.id == id).firstOrNull;
    } catch (e) {
      error = 'Не удалось начать загрузку: $e';
      notifyListeners();
      return null;
    }
  }

  static String _joinPath(String dir, String name) {
    final normalized = dir.endsWith('/') || dir.endsWith('\\')
        ? dir.substring(0, dir.length - 1)
        : dir;
    final sep = normalized.contains('\\') ? '\\' : '/';
    return '$normalized$sep$name';
  }

  Future<void> pause(String id) async {
    final task = tasks.where((t) => t.id == id).firstOrNull;
    if (task == null) return;
    if (_activeId == id) {
      _pauseCurrent = true;
      return;
    }
    if (task.status == 'queued' || task.status == 'active') {
      await library.updateDownloadProgress(
        id,
        downloadedBytes: task.downloadedBytes,
        status: 'paused',
        error: '',
      );
      await refresh();
    }
  }

  Future<void> resume(String id) async {
    final task =
        (await library.getDownload(id)) ??
        tasks.where((t) => t.id == id).firstOrNull;
    if (task == null || !supported) return;
    if (task.status == 'done') return;
    await library.updateDownloadProgress(
      id,
      downloadedBytes: task.downloadedBytes,
      status: 'queued',
      error: '',
    );
    await refresh();
    unawaited(_runQueue());
  }

  Future<void> remove(String id) async {
    final target = _activeId == id;
    if (target) {
      _cancelCurrent = true;
      // Wait briefly for the worker loop to release the file handles.
      for (var i = 0; i < 100 && _activeId == id; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
    }
    final task =
        (await library.getDownload(id)) ??
        tasks.where((t) => t.id == id).firstOrNull;
    if (task != null) {
      try {
        await _storage.deleteFile('${task.filePath}.part');
        await _storage.deleteFile(task.filePath);
      } catch (_) {}
    }
    await library.deleteDownload(id);
    await refresh();
  }

  Future<void> retryAllFailed() async {
    for (final task in await library.listDownloads(profileType)) {
      if (task.status == 'error' || task.status == 'paused') {
        await resume(task.id);
      }
    }
  }

  /// Waits for the worker queue to drain (used by tests and retry flows).
  Future<void> settle() async {
    for (var i = 0; i < 600; i++) {
      final pending = tasks.any(
        (t) => t.status == 'queued' || t.status == 'active',
      );
      if (!_workerRunning && !pending) return;
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
  }

  Future<void> _runQueue() async {
    if (_workerRunning || _disposed || !supported) return;
    _workerRunning = true;
    if (!_disposed) notifyListeners();
    try {
      while (!_disposed) {
        final current = await library.listDownloads(profileType);
        final next = current.where((t) => t.status == 'queued').toList()
          ..sort((a, b) => a.createdAt.compareTo(b.createdAt));
        if (next.isEmpty) break;
        final task = next.first;
        _activeId = task.id;
        _pauseCurrent = false;
        _cancelCurrent = false;
        await library.updateDownloadProgress(
          task.id,
          downloadedBytes: task.downloadedBytes,
          status: 'active',
          error: '',
        );
        await _applyTaskUpdate(task.id, status: 'active', error: '');
        notifyListeners();
        _DownloadOutcome outcome;
        try {
          outcome = await _downloadTask(task);
          if (outcome == _DownloadOutcome.paused) {
            final last = await library.getDownload(task.id);
            await library.updateDownloadProgress(
              task.id,
              downloadedBytes: last?.downloadedBytes ?? task.downloadedBytes,
              status: 'paused',
              error: '',
            );
            await _applyTaskUpdate(task.id, status: 'paused', error: '');
          } else if (outcome == _DownloadOutcome.cancelled) {
            await _storage.deleteFile('${task.filePath}.part');
            await library.updateDownloadProgress(
              task.id,
              downloadedBytes: 0,
              status: 'paused',
              error: '',
            );
            await _applyTaskUpdate(
              task.id,
              status: 'paused',
              downloadedBytes: 0,
              error: '',
            );
          } else {
            final last = await library.getDownload(task.id);
            final doneBytes =
                _lastReportedBytes[task.id] ??
                last?.downloadedBytes ??
                task.downloadedBytes;
            final reportedTotal = _lastReportedTotals[task.id] ?? 0;
            final doneTotal = reportedTotal > 0
                ? reportedTotal
                : (last?.totalBytes ?? 0) > 0
                ? last!.totalBytes
                : doneBytes;
            await library.updateDownloadProgress(
              task.id,
              downloadedBytes: doneBytes,
              totalBytes: doneTotal,
              status: 'done',
              error: '',
            );
            await _applyTaskUpdate(
              task.id,
              status: 'done',
              error: '',
              downloadedBytes: doneBytes,
              totalBytes: doneTotal,
            );
            _lastReportedBytes.remove(task.id);
            _lastReportedTotals.remove(task.id);
            final completed = tasks.where((t) => t.id == task.id).firstOrNull;
            if (completed != null) _notifyCompleted(completed);
          }
        } catch (e) {
          final message = _friendlyError(e);
          final last = await library.getDownload(task.id);
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: last?.downloadedBytes ?? task.downloadedBytes,
            status: 'error',
            error: message,
          );
          await _applyTaskUpdate(
            task.id,
            status: 'error',
            error: message,
            downloadedBytes: last?.downloadedBytes ?? task.downloadedBytes,
          );
        } finally {
          _activeId = null;
          await refresh();
        }
      }
    } finally {
      _workerRunning = false;
      if (!_disposed) notifyListeners();
    }
  }

  final Map<String, int> _lastReportedBytes = {};
  final Map<String, int> _lastReportedTotals = {};

  Future<void> _applyTaskUpdate(
    String id, {
    String? status,
    String? error,
    int? downloadedBytes,
    int? totalBytes,
  }) async {
    tasks = [
      for (final task in tasks)
        if (task.id == id)
          task.copyWith(
            status: status ?? task.status,
            error: error ?? task.error,
            downloadedBytes: downloadedBytes ?? task.downloadedBytes,
            totalBytes: totalBytes ?? task.totalBytes,
          )
        else
          task,
    ];
    if (!_disposed) notifyListeners();
  }

  void _reportProgress(
    String id,
    int downloaded,
    int total,
    String etag,
    bool supportsRange,
  ) {
    _lastReportedBytes[id] = downloaded;
    if (total > 0) _lastReportedTotals[id] = total;
    tasks = [
      for (final task in tasks)
        if (task.id == id)
          task.copyWith(
            downloadedBytes: downloaded,
            totalBytes: total > 0 ? total : task.totalBytes,
            etag: etag,
            supportsRange: supportsRange,
          )
        else
          task,
    ];
    final now = DateTime.now();
    if (now.difference(_lastNotify) > const Duration(milliseconds: 200)) {
      _lastNotify = now;
      if (!_disposed) notifyListeners();
    }
  }

  String _friendlyError(Object e) {
    if (e is DownloadException) return e.message;
    if (e is TimeoutException) {
      return 'Сервер не отвечает (таймаут). Нажмите «Продолжить», чтобы возобновить загрузку.';
    }
    final text = e.toString();
    if (text.contains('SocketException') || text.contains('Connection')) {
      return 'Обрыв соединения. Нажмите «Продолжить», чтобы возобновить загрузку.';
    }
    return 'Ошибка загрузки: $e';
  }

  Future<_DownloadOutcome> _downloadTask(DownloadTask task) {
    if (_isHls(task.url)) return _downloadHls(task);
    return _downloadDirect(task);
  }

  int? _parseTotal(http.StreamedResponse response, int existing) {
    final range = response.headers['content-range'];
    if (range != null) {
      final match = RegExp(r'/(\d+)$').firstMatch(range);
      final total = int.tryParse(match?.group(1) ?? '');
      if (total != null && total > 0) return total;
    }
    final length = int.tryParse(response.headers['content-length'] ?? '');
    if (length != null && length > 0) {
      return response.statusCode == 206 ? existing + length : length;
    }
    return null;
  }

  Future<_DownloadOutcome> _downloadDirect(DownloadTask task) async {
    final partPath = '${task.filePath}.part';
    var existing = await _storage.fileLength(partPath);
    final canResume = existing > 0 && task.supportsRange;
    final request = http.Request('GET', Uri.parse(task.url));
    request.headers['User-Agent'] = 'OmniCinema';
    if (canResume) {
      request.headers['Range'] = 'bytes=$existing-';
      if (task.etag.isNotEmpty) {
        request.headers['If-Range'] = task.etag;
      }
    }
    final response = await client
        .send(request)
        .timeout(const Duration(seconds: 30));
    var append = false;
    if (response.statusCode == 206 && existing > 0) {
      append = true;
    } else if (response.statusCode == 200) {
      existing = 0;
      append = false;
      if (await _storage.fileExists(partPath)) {
        await _storage.deleteFile(partPath);
      }
    } else if (response.statusCode == 416 && existing > 0) {
      // The partial file already covers the whole resource.
      await _storage.rename(partPath, task.filePath);
      _reportProgress(task.id, existing, existing, task.etag, true);
      return _DownloadOutcome.done;
    } else if (response.statusCode >= 200 && response.statusCode < 300) {
      existing = 0;
      append = false;
    } else {
      throw DownloadException(
        'Сервер вернул ошибку ${response.statusCode} при загрузке',
      );
    }
    final total = _parseTotal(response, existing) ?? 0;
    final etag = response.headers['etag'] ?? '';
    final supportsRange =
        (response.headers['accept-ranges']?.toLowerCase().contains('bytes') ??
            false) ||
        response.statusCode == 206;
    final sink = await _storage.openWrite(partPath, append: append);
    var downloaded = existing;
    var lastPersist = DateTime.fromMillisecondsSinceEpoch(0);
    final iterator = StreamIterator<List<int>>(
      response.stream.timeout(
        const Duration(seconds: 45),
        onTimeout: (streamSink) =>
            streamSink.addError(TimeoutException('Поток данных не отвечает')),
      ),
    );
    try {
      while (await iterator.moveNext()) {
        if (_pauseCurrent) {
          await iterator.cancel();
          await sink.close();
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: downloaded,
            totalBytes: total,
            etag: etag,
            supportsRange: supportsRange,
            status: 'paused',
            error: '',
          );
          return _DownloadOutcome.paused;
        }
        if (_cancelCurrent || _disposed) {
          await iterator.cancel();
          await sink.abort();
          return _DownloadOutcome.cancelled;
        }
        final chunk = iterator.current;
        sink.add(chunk);
        downloaded += chunk.length;
        _reportProgress(task.id, downloaded, total, etag, supportsRange);
        final now = DateTime.now();
        if (now.difference(lastPersist) > const Duration(milliseconds: 700)) {
          lastPersist = now;
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: downloaded,
            totalBytes: total,
            etag: etag,
            supportsRange: supportsRange,
            status: 'active',
          );
        }
      }
    } catch (_) {
      await sink.abort();
      await library.updateDownloadProgress(
        task.id,
        downloadedBytes: downloaded,
        totalBytes: total,
        etag: etag,
        supportsRange: supportsRange,
        status: 'error',
      );
      rethrow;
    }
    await sink.close();
    if (_pauseCurrent) {
      await library.updateDownloadProgress(
        task.id,
        downloadedBytes: downloaded,
        totalBytes: total,
        etag: etag,
        supportsRange: supportsRange,
        status: 'paused',
        error: '',
      );
      return _DownloadOutcome.paused;
    }
    if (_cancelCurrent) return _DownloadOutcome.cancelled;
    await _storage.rename(partPath, task.filePath);
    _reportProgress(
      task.id,
      downloaded,
      total > 0 ? total : downloaded,
      etag,
      supportsRange,
    );
    return _DownloadOutcome.done;
  }

  Future<String> _fetchPlaylist(Uri uri) async {
    final response = await client
        .get(uri, headers: {'User-Agent': 'OmniCinema'})
        .timeout(const Duration(seconds: 30));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw DownloadException(
        'Не удалось загрузить HLS-плейлист (HTTP ${response.statusCode})',
      );
    }
    if (response.bodyBytes.length > 4 * 1024 * 1024) {
      throw DownloadException('HLS-плейлист слишком большой');
    }
    return utf8.decode(response.bodyBytes, allowMalformed: true);
  }

  Future<_DownloadOutcome> _downloadHls(DownloadTask task) async {
    final partPath = '${task.filePath}.part';
    if (await _storage.fileExists(partPath)) {
      await _storage.deleteFile(partPath);
    }
    var playlistUrl = Uri.parse(task.url);
    var text = await _fetchPlaylist(playlistUrl);
    if (text.contains('#EXT-X-STREAM-INF')) {
      final lines = const LineSplitter()
          .convert(text)
          .map((e) => e.trim())
          .toList();
      double bestBandwidth = -1;
      Uri? bestUri;
      for (var i = 0; i < lines.length; i++) {
        if (!lines[i].startsWith('#EXT-X-STREAM-INF')) continue;
        final bwMatch = RegExp(r'BANDWIDTH=(\d+)').firstMatch(lines[i]);
        final bandwidth = double.tryParse(bwMatch?.group(1) ?? '') ?? 0;
        for (var j = i + 1; j < lines.length; j++) {
          if (lines[j].isEmpty || lines[j].startsWith('#')) continue;
          if (bandwidth >= bestBandwidth) {
            bestBandwidth = bandwidth;
            bestUri = playlistUrl.resolve(lines[j]);
          }
          break;
        }
      }
      if (bestUri == null) {
        throw DownloadException('В HLS-мастере не найдено вариантов качества');
      }
      playlistUrl = bestUri;
      text = await _fetchPlaylist(playlistUrl);
    }
    final HlsMediaPlaylist playlist;
    try {
      playlist = parseHlsMediaPlaylist(text, playlistUrl);
    } on FormatException catch (error) {
      throw DownloadException('Ошибка HLS-плейлиста: ${error.message}');
    }
    if (playlist.segments.isEmpty) {
      throw DownloadException('В HLS-плейлисте не найдено сегментов');
    }
    final sink = await _storage.openWrite(partPath, append: false);
    var downloaded = 0;
    var lastPersist = DateTime.fromMillisecondsSinceEpoch(0);
    final keyCache = <String, List<int>>{};

    Future<List<int>> fetchBytes(
      Uri uri, {
      required String label,
      int maxBytes = 512 * 1024 * 1024,
    }) async {
      final request = http.Request('GET', uri)
        ..headers['User-Agent'] = 'OmniCinema';
      final response = await client
          .send(request)
          .timeout(const Duration(seconds: 30));
      if (response.statusCode < 200 || response.statusCode >= 300) {
        throw DownloadException('$label: HTTP ${response.statusCode}');
      }
      final builder = BytesBuilder(copy: false);
      final iterator = StreamIterator<List<int>>(
        response.stream.timeout(
          const Duration(seconds: 45),
          onTimeout: (streamSink) =>
              streamSink.addError(TimeoutException('$label не отвечает')),
        ),
      );
      while (await iterator.moveNext()) {
        if (_pauseCurrent) {
          await iterator.cancel();
          throw const _HlsInterrupted(paused: true);
        }
        if (_cancelCurrent || _disposed) {
          await iterator.cancel();
          throw const _HlsInterrupted(paused: false);
        }
        builder.add(iterator.current);
        if (builder.length > maxBytes) {
          await iterator.cancel();
          throw DownloadException('$label слишком большой');
        }
      }
      return builder.takeBytes();
    }

    Future<_DownloadOutcome> handleInterrupted(_HlsInterrupted error) async {
      await sink.abort();
      await _storage.deleteFile(partPath);
      if (error.paused) {
        await library.updateDownloadProgress(
          task.id,
          downloadedBytes: 0,
          status: 'paused',
          error: '',
        );
        return _DownloadOutcome.paused;
      }
      return _DownloadOutcome.cancelled;
    }

    try {
      // fMP4 init segment (`#EXT-X-MAP`) is prepended before media segments.
      if (playlist.initUri != null) {
        final initBytes = await fetchBytes(
          playlist.initUri!,
          label: 'Инициализирующий сегмент HLS',
          maxBytes: 64 * 1024 * 1024,
        );
        sink.add(initBytes);
        downloaded += initBytes.length;
        _reportProgress(task.id, downloaded, 0, '', false);
      }
      for (var i = 0; i < playlist.segments.length; i++) {
        if (_pauseCurrent) {
          await sink.close();
          await _storage.deleteFile(partPath);
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: 0,
            status: 'paused',
            error: '',
          );
          return _DownloadOutcome.paused;
        }
        if (_cancelCurrent || _disposed) {
          await sink.abort();
          await _storage.deleteFile(partPath);
          return _DownloadOutcome.cancelled;
        }
        final segment = playlist.segments[i];
        if (segment.key != null) {
          // AES-128-CBC encrypted segment: fetch key + ciphertext, decrypt.
          final keyUri = segment.key!.uri;
          var keyBytes = keyCache[keyUri.toString()];
          if (keyBytes == null) {
            keyBytes = await fetchBytes(
              keyUri,
              label: 'Ключ HLS AES-128',
              maxBytes: 1024,
            );
            if (keyBytes.length != 16) {
              throw DownloadException(
                'Ключ HLS AES-128 должен быть 16 байт (получено ${keyBytes.length})',
              );
            }
            keyCache[keyUri.toString()] = keyBytes;
          }
          final cipherText = await fetchBytes(
            segment.uri,
            label: 'Сегмент ${i + 1}/${playlist.segments.length}',
          );
          final iv = segment.key!.iv ?? hlsSequenceIv(segment.sequence);
          final clear = await _decryptAes128(cipherText, keyBytes, iv);
          sink.add(clear);
          downloaded += clear.length;
          _reportProgress(task.id, downloaded, 0, '', false);
        } else {
          final response = await client
              .send(
                http.Request('GET', segment.uri)
                  ..headers['User-Agent'] = 'OmniCinema',
              )
              .timeout(const Duration(seconds: 30));
          if (response.statusCode < 200 || response.statusCode >= 300) {
            throw DownloadException(
              'Сегмент ${i + 1}/${playlist.segments.length}: HTTP ${response.statusCode}',
            );
          }
          final iterator = StreamIterator<List<int>>(
            response.stream.timeout(
              const Duration(seconds: 45),
              onTimeout: (streamSink) => streamSink.addError(
                TimeoutException('Сегмент HLS не отвечает'),
              ),
            ),
          );
          while (await iterator.moveNext()) {
            if (_pauseCurrent || _cancelCurrent || _disposed) {
              await iterator.cancel();
              await sink.abort();
              await _storage.deleteFile(partPath);
              if (_pauseCurrent) {
                await library.updateDownloadProgress(
                  task.id,
                  downloadedBytes: 0,
                  status: 'paused',
                  error: '',
                );
                return _DownloadOutcome.paused;
              }
              return _DownloadOutcome.cancelled;
            }
            final chunk = iterator.current;
            sink.add(chunk);
            downloaded += chunk.length;
          }
          _reportProgress(task.id, downloaded, 0, '', false);
        }
        final now = DateTime.now();
        if (now.difference(lastPersist) > const Duration(milliseconds: 700)) {
          lastPersist = now;
          await library.updateDownloadProgress(
            task.id,
            downloadedBytes: downloaded,
            totalBytes: 0,
            status: 'active',
          );
        }
      }
    } on _HlsInterrupted catch (error) {
      return handleInterrupted(error);
    } catch (_) {
      await sink.abort();
      await _storage.deleteFile(partPath);
      await library.updateDownloadProgress(
        task.id,
        downloadedBytes: 0,
        status: 'error',
      );
      rethrow;
    }
    await sink.close();
    if (_pauseCurrent) {
      await _storage.deleteFile(partPath);
      await library.updateDownloadProgress(
        task.id,
        downloadedBytes: 0,
        status: 'paused',
        error: '',
      );
      return _DownloadOutcome.paused;
    }
    if (_cancelCurrent) {
      await _storage.deleteFile(partPath);
      return _DownloadOutcome.cancelled;
    }
    await _storage.rename(partPath, task.filePath);
    _reportProgress(task.id, downloaded, downloaded, '', false);
    return _DownloadOutcome.done;
  }

  Future<List<int>> _decryptAes128(
    List<int> cipherText,
    List<int> keyBytes,
    List<int> iv,
  ) async {
    if (cipherText.isEmpty || cipherText.length % 16 != 0) {
      throw DownloadException(
        'Повреждён зашифрованный HLS-сегмент (длина не кратна 16 байт)',
      );
    }
    if (iv.length != 16) {
      throw DownloadException('Некорректный IV для HLS AES-128');
    }
    final aes = AesCbc.with128bits(macAlgorithm: MacAlgorithm.empty);
    try {
      final clear = await aes.decrypt(
        SecretBox(cipherText, nonce: iv, mac: Mac.empty),
        secretKey: SecretKey(keyBytes),
      );
      return clear;
    } on SecretBoxPaddingError {
      throw DownloadException(
        'Не удалось расшифровать HLS-сегмент (неверный ключ, IV или повреждены данные)',
      );
    } catch (error) {
      throw DownloadException('Не удалось расшифровать HLS-сегмент: $error');
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _pauseCurrent = true;
    super.dispose();
  }
}

class _HlsInterrupted implements Exception {
  const _HlsInterrupted({required this.paused});

  final bool paused;
}
