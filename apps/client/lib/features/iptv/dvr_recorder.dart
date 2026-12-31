import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import 'dvr_directory.dart';
import 'dvr_storage.dart';
import 'iptv_models.dart';

export 'dvr_directory.dart' show DvrDirectory;
export 'dvr_storage.dart' show DvrSink, DvrStorage;

/// One recorded IPTV broadcast (active, finished or failed).
class DvrRecording {
  const DvrRecording({
    required this.id,
    required this.channelId,
    required this.channelName,
    required this.title,
    required this.filePath,
    required this.startedAtMs,
    required this.durationSeconds,
    this.endedAt,
    this.status = 'recording',
    this.bytes = 0,
    this.error,
  });

  final String id;
  final String channelId;
  final String channelName;
  final String title;
  final String filePath;
  final int startedAtMs;
  final int durationSeconds;
  final DateTime? endedAt;

  /// `recording` | `done` | `failed` | `stopped`.
  final String status;
  final int bytes;
  final String? error;

  bool get isRecording => status == 'recording';
  bool get isFinished => status == 'done' || status == 'stopped';
  bool get isFailed => status == 'failed';

  DateTime get startedAt => DateTime.fromMillisecondsSinceEpoch(startedAtMs);

  Map<String, Object?> toJson() => <String, Object?>{
    'id': id,
    'channel_id': channelId,
    'channel_name': channelName,
    'title': title,
    'file_path': filePath,
    'started_at_ms': startedAtMs,
    'duration_seconds': durationSeconds,
    'ended_at_ms': endedAt?.millisecondsSinceEpoch,
    'status': status,
    'bytes': bytes,
    'error': error,
  };

  static DvrRecording? tryFromJson(Object? raw) {
    if (raw is! Map<String, dynamic>) return null;
    final id = (raw['id'] ?? '').toString().trim();
    final channelId = (raw['channel_id'] ?? '').toString().trim();
    final filePath = (raw['file_path'] ?? '').toString().trim();
    final startedRaw = raw['started_at_ms'];
    final durationRaw = raw['duration_seconds'];
    if (id.isEmpty || channelId.isEmpty || filePath.isEmpty) return null;
    if (startedRaw is! num || durationRaw is! num) return null;
    final endedRaw = raw['ended_at_ms'];
    final statusRaw = (raw['status'] ?? '').toString().trim();
    final status =
        const <String>{
          'recording',
          'done',
          'failed',
          'stopped',
        }.contains(statusRaw)
        ? statusRaw
        : 'done';
    final bytesRaw = raw['bytes'];
    return DvrRecording(
      id: id,
      channelId: channelId,
      channelName: (raw['channel_name'] ?? '').toString(),
      title: (raw['title'] ?? '').toString(),
      filePath: filePath,
      startedAtMs: startedRaw.toInt(),
      durationSeconds: durationRaw.toInt(),
      endedAt: endedRaw is num
          ? DateTime.fromMillisecondsSinceEpoch(endedRaw.toInt())
          : null,
      status: status,
      bytes: bytesRaw is num ? bytesRaw.toInt() : 0,
      error: raw['error'] is String ? raw['error'] as String : null,
    );
  }

  @override
  String toString() =>
      'DvrRecording(id: $id, channel: $channelName, status: $status, '
      'bytes: $bytes)';
}

class _ActiveRecording {
  _ActiveRecording({
    required this.id,
    required this.sink,
    required this.recording,
  });

  final String id;
  final DvrSink sink;
  DvrRecording recording;
  Timer? timer;
  StreamSubscription<List<int>>? subscription;
  int bytes = 0;
  bool completed = false;
}

/// Streams an IPTV live channel into a local file for a chosen duration.
///
/// Pure HTTP + file IO: works on Android/Desktop, reports unsupported on Web.
/// Metadata of every recording is persisted next to the media file as
/// `<file>.json`, so recordings survive an app restart.
///
/// Recording lifecycle adapted from
/// `donors/moonfin/lib/ui/screens/livetv/live_tv_recordings_screen.dart` and
/// `donors/plezy/lib/screens/livetv/record_options_sheet.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class DvrRecorder {
  DvrRecorder({
    http.Client? client,
    this.directoryProvider,
    DateTime Function()? clock,
    DvrStorage? storage,
  }) : _client = client ?? http.Client(),
       _ownsClient = client == null,
       _clock = clock ?? DateTime.now,
       _storage = storage ?? createDefaultDvrStorage();

  static const String unsupportedMessage =
      'Запись эфира доступна на Android и Desktop';

  final http.Client _client;
  final bool _ownsClient;

  /// Overrides the recordings directory (defaults to the storage one).
  final Future<DvrDirectory> Function()? directoryProvider;
  final DateTime Function() _clock;
  final DvrStorage _storage;

  final Map<String, DvrRecording> _recordings = <String, DvrRecording>{};
  final Map<String, _ActiveRecording> _active = <String, _ActiveRecording>{};
  final StreamController<DvrRecording> _updates =
      StreamController<DvrRecording>.broadcast(sync: true);

  String? _directoryCache;
  bool _disposed = false;

  /// Whether recording is available on the current target (false on Web).
  Future<bool> get supported async => _storage.supported;

  /// Broadcast stream of recording state transitions (start, progress,
  /// completion, failure).
  Stream<DvrRecording> get updates => _updates.stream;

  Future<String> _directory() async {
    final cached = _directoryCache;
    if (cached != null) return cached;
    String dir;
    final provider = directoryProvider;
    if (provider != null) {
      dir = (await provider()).path;
    } else {
      dir = await _storage.defaultDirectory();
    }
    await _storage.createDirectory(dir);
    _directoryCache = dir;
    return dir;
  }

  static String _sanitizeName(String input) {
    var value = input
        .replaceAll(RegExp(r'[\\/:*?"<>|\x00-\x1F]'), ' ')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    if (value.length > 60) value = value.substring(0, 60).trim();
    if (value.isEmpty) value = 'channel';
    return value;
  }

  static String _joinPath(String dir, String name) {
    final normalized = dir.endsWith('/') || dir.endsWith('\\')
        ? dir.substring(0, dir.length - 1)
        : dir;
    final sep = normalized.contains('\\') ? '\\' : '/';
    return '$normalized$sep$name';
  }

  String _nextId(int startedAtMs) {
    var id = 'dvr-$startedAtMs';
    var suffix = 1;
    while (_recordings.containsKey(id) || _active.containsKey(id)) {
      suffix++;
      id = 'dvr-$startedAtMs-$suffix';
    }
    return id;
  }

  Future<String> _uniqueFilePath(
    String dir,
    IptvChannel channel,
    int startedAtMs,
    String url,
  ) async {
    final path = Uri.tryParse(url)?.path.toLowerCase() ?? '';
    final ext = path.endsWith('.mp4') ? 'mp4' : 'ts';
    final base = '${_sanitizeName(channel.name)}_$startedAtMs';
    var candidate = _joinPath(dir, '$base.$ext');
    var suffix = 2;
    while (await _storage.exists(candidate)) {
      candidate = _joinPath(dir, '${base}_$suffix.$ext');
      suffix++;
    }
    return candidate;
  }

  IptvMirror? _selectMirror(IptvChannel channel) {
    for (final mirror in channel.streams) {
      final url = mirror.url.trim().toLowerCase();
      if (url.startsWith('http://') || url.startsWith('https://')) {
        return mirror;
      }
    }
    return null;
  }

  String _friendlyError(Object error) {
    if (error is UnsupportedError) {
      return error.message?.toString() ?? unsupportedMessage;
    }
    if (error is TimeoutException) {
      return 'Сервер не отвечает (таймаут записи эфира)';
    }
    final text = error.toString();
    if (text.contains('SocketException') ||
        text.contains('Connection') ||
        text.contains('ClientException')) {
      return 'Обрыв соединения при записи эфира';
    }
    return 'Ошибка записи эфира';
  }

  String _titleFor(IptvChannel channel) {
    final current = channel.currentProgram;
    if (current != null && current.title.trim().isNotEmpty) {
      return '${channel.name} — ${current.title}';
    }
    return channel.name;
  }

  /// Starts recording [channel] (or its explicit [mirror]) for [duration].
  ///
  /// Returns the initial `recording` snapshot immediately; stream completion,
  /// timer expiry, [stopRecording] and network errors are pushed through
  /// [updates] and persisted in the JSON sidecar. Transport errors produce a
  /// `failed` recording with a Russian [DvrRecording.error] instead of throwing;
  /// an unsupported target throws [UnsupportedError].
  Future<DvrRecording> startRecording({
    required IptvChannel channel,
    required Duration duration,
    IptvMirror? mirror,
  }) async {
    if (_disposed) {
      throw StateError('Запись эфира уже остановлена');
    }
    if (!_storage.supported) {
      throw UnsupportedError(unsupportedMessage);
    }
    final now = _clock();
    final startedAtMs = now.millisecondsSinceEpoch;
    final id = _nextId(startedAtMs);
    final dir = await _directory();
    final selected = mirror ?? _selectMirror(channel);
    final filePath = await _uniqueFilePath(
      dir,
      channel,
      startedAtMs,
      selected?.url ?? '',
    );
    final recording = DvrRecording(
      id: id,
      channelId: channel.id,
      channelName: channel.name,
      title: _titleFor(channel),
      filePath: filePath,
      startedAtMs: startedAtMs,
      durationSeconds: duration.isNegative ? 0 : duration.inSeconds,
      status: 'recording',
      bytes: 0,
    );
    _recordings[id] = recording;
    await _persist(recording);
    _emit(recording);

    if (selected == null) {
      final message = channel.hasPlayableMirror
          ? 'Запись поддерживается только для HTTP/HTTPS-потоков'
          : 'У канала нет воспроизводимых зеркал';
      return _markFailed(id, recording, message);
    }
    final uri = Uri.tryParse(selected.url.trim());
    if (uri == null ||
        !(uri.scheme == 'http' || uri.scheme == 'https') ||
        uri.host.isEmpty) {
      return _markFailed(
        id,
        recording,
        'Запись поддерживается только для HTTP/HTTPS-потоков',
      );
    }

    final request = http.Request('GET', uri);
    request.headers.addAll(selected.headers);
    request.headers.putIfAbsent('User-Agent', () => 'OmniCinema');
    final http.StreamedResponse response;
    try {
      response = await _client
          .send(request)
          .timeout(const Duration(seconds: 30));
    } catch (error) {
      return _markFailed(id, recording, _friendlyError(error));
    }
    if (response.statusCode < 200 || response.statusCode >= 300) {
      try {
        await response.stream.drain<void>();
      } catch (_) {
        // Draining a failed body is best-effort.
      }
      return _markFailed(
        id,
        recording,
        'Сервер вернул ошибку ${response.statusCode} при записи эфира',
      );
    }

    final DvrSink sink;
    try {
      sink = await _storage.openWrite(filePath);
    } catch (error) {
      // Close the HTTP stream so the upstream connection is not left hanging.
      try {
        await response.stream.listen(null).cancel();
      } catch (_) {
        // Cancelling the failed body is best-effort.
      }
      return _markFailed(
        id,
        recording,
        'Не удалось создать файл записи: ${_friendlyError(error)}',
      );
    }

    final active = _ActiveRecording(id: id, sink: sink, recording: recording);
    _active[id] = active;
    if (duration > Duration.zero) {
      active.timer = Timer(duration, () {
        unawaited(_finish(id, status: 'done'));
      });
    }
    active.subscription = response.stream.listen(
      (chunk) {
        if (active.completed || chunk.isEmpty) return;
        try {
          active.sink.add(chunk);
        } catch (_) {
          unawaited(_markFailed(id, active.recording, 'Ошибка записи файла'));
          return;
        }
        active.bytes += chunk.length;
        active.recording = _copy(active.recording, bytes: active.bytes);
        _recordings[id] = active.recording;
        _emit(active.recording);
      },
      onError: (Object error, StackTrace _) {
        if (active.completed) return;
        unawaited(_markFailed(id, active.recording, _friendlyError(error)));
      },
      onDone: () {
        if (active.completed) return;
        unawaited(_finish(id, status: 'done'));
      },
      cancelOnError: true,
    );
    return recording;
  }

  /// Stops an active recording, finalizing it as `done`.
  Future<void> stopRecording(String id) async {
    await _finish(id, status: 'done');
  }

  static void _cancelSubscription(StreamSubscription<List<int>>? sub) {
    if (sub == null) return;
    try {
      unawaited(sub.cancel().then<void>((_) {}, onError: (Object _) {}));
    } catch (_) {
      // Cancelling an already closed stream is best-effort.
    }
  }

  Future<void> _finish(String id, {required String status}) async {
    final active = _active.remove(id);
    if (active == null || active.completed) return;
    active.completed = true;
    active.timer?.cancel();
    active.timer = null;
    _cancelSubscription(active.subscription);
    active.subscription = null;
    try {
      if (status == 'failed') {
        await active.sink.abort();
      } else {
        await active.sink.close();
      }
    } catch (_) {
      // The file may already be closed by an OS error.
    }
    final updated = _copy(
      active.recording,
      status: status,
      endedAt: _clock(),
      bytes: active.bytes,
    );
    _recordings[id] = updated;
    await _persist(updated);
    _emit(updated);
  }

  Future<DvrRecording> _markFailed(
    String id,
    DvrRecording recording,
    String message,
  ) async {
    final active = _active.remove(id);
    final existing = _recordings[id];
    if (active == null && existing != null && existing.status != 'recording') {
      return existing;
    }
    if (active != null) {
      active.completed = true;
      active.timer?.cancel();
      active.timer = null;
      _cancelSubscription(active.subscription);
      active.subscription = null;
      try {
        await active.sink.abort();
      } catch (_) {
        // Best-effort cleanup.
      }
    }
    final base = active?.recording ?? existing ?? recording;
    final failed = _copy(
      base,
      status: 'failed',
      endedAt: _clock(),
      bytes: active?.bytes ?? base.bytes,
      error: message,
    );
    _recordings[id] = failed;
    await _persist(failed);
    _emit(failed);
    return failed;
  }

  static DvrRecording _copy(
    DvrRecording source, {
    String? status,
    DateTime? endedAt,
    int? bytes,
    String? error,
  }) {
    return DvrRecording(
      id: source.id,
      channelId: source.channelId,
      channelName: source.channelName,
      title: source.title,
      filePath: source.filePath,
      startedAtMs: source.startedAtMs,
      durationSeconds: source.durationSeconds,
      endedAt: endedAt ?? source.endedAt,
      status: status ?? source.status,
      bytes: bytes ?? source.bytes,
      error: error ?? source.error,
    );
  }

  Future<void> _persist(DvrRecording recording) async {
    try {
      await _storage.writeText(
        '${recording.filePath}.json',
        jsonEncode(recording.toJson()),
      );
    } catch (_) {
      // Metadata persistence is best-effort; the recording itself continues.
    }
  }

  void _emit(DvrRecording recording) {
    if (_updates.isClosed) return;
    _updates.add(recording);
  }

  Future<List<DvrRecording>> _diskRecordings() async {
    final byId = <String, DvrRecording>{};
    try {
      final dir = await _directory();
      final files = await _storage.listFiles(dir);
      for (final path in files) {
        if (!path.toLowerCase().endsWith('.json')) continue;
        final raw = await _storage.readText(path);
        if (raw == null || raw.trim().isEmpty) continue;
        try {
          final parsed = DvrRecording.tryFromJson(jsonDecode(raw));
          if (parsed != null) byId[parsed.id] = parsed;
        } catch (_) {
          // Skip corrupted sidecars; the rest still loads.
        }
      }
    } catch (_) {
      // Missing directory or unreadable storage: fall back to memory.
    }
    return byId.values.toList(growable: false);
  }

  /// Lists persisted and in-memory recordings, newest first.
  Future<List<DvrRecording>> listRecordings() async {
    final byId = <String, DvrRecording>{};
    for (final recording in await _diskRecordings()) {
      byId[recording.id] = recording;
    }
    // In-memory state is authoritative for the current session.
    byId.addAll(_recordings);
    final out = byId.values.toList()
      ..sort((a, b) => b.startedAtMs.compareTo(a.startedAtMs));
    return out;
  }

  /// Stops (if needed) and removes the recording plus its sidecar.
  Future<void> deleteRecording(String id) async {
    final active = _active.remove(id);
    if (active != null) {
      active.completed = true;
      active.timer?.cancel();
      active.timer = null;
      _cancelSubscription(active.subscription);
      active.subscription = null;
      try {
        await active.sink.abort();
      } catch (_) {
        // Best-effort cleanup.
      }
    }
    DvrRecording? target = _recordings.remove(id);
    if (target == null) {
      final all = await _diskRecordings();
      for (final recording in all) {
        if (recording.id == id) {
          target = recording;
          break;
        }
      }
    }
    if (target == null) return;
    await _storage.deleteFile(target.filePath);
    await _storage.deleteFile('${target.filePath}.json');
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    for (final active in _active.values) {
      active.completed = true;
      active.timer?.cancel();
      active.timer = null;
      _cancelSubscription(active.subscription);
      active.subscription = null;
      unawaited(active.sink.abort());
      final stopped = _copy(
        active.recording,
        status: 'stopped',
        endedAt: _clock(),
        bytes: active.bytes,
        error: 'Запись прервана',
      );
      _recordings[active.id] = stopped;
      unawaited(_persist(stopped));
    }
    _active.clear();
    unawaited(_updates.close());
    if (_ownsClient) _client.close();
  }
}
