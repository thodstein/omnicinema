import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';

import '../sync_models.dart';

/// Realtime synchronization connection state.
enum RealtimeSyncStatus { disabled, connecting, connected, reconnecting }

/// Opens a realtime record stream and calls `onOpen` once the transport is
/// established (the first call is per connection attempt).
typedef RealtimeWatch = Stream<Map<String, dynamic>> Function(
  void Function() onOpen,
);

/// Session-aware watcher factory injected into [AccountController] (tests or
/// custom transports).
typedef SessionRealtimeWatch = Stream<Map<String, dynamic>> Function(
  AuthSession session,
  void Function() onOpen,
);

/// Called for every decoded remote record carrying a usable sync state.
typedef RealtimeRemoteHandler = Future<void> Function(
  SyncSnapshot remote,
  String recordId,
);

/// Emits connection status changes via a [ValueNotifier].
///
/// Manages the SSE subscription lifecycle, reconnects with capped exponential
/// backoff and forwards decoded `record.state` snapshots to
/// [onRemoteState]. Malformed payloads and delete/empty records are ignored.
class RealtimeSyncEngine {
  RealtimeSyncEngine({
    required this.watch,
    required this.onRemoteState,
    this.onConnected,
    Duration initialBackoff = const Duration(seconds: 1),
    double backoffFactor = 2,
    Duration maxBackoff = const Duration(seconds: 30),
    this.jitter,
  }) : _initialBackoff = initialBackoff,
       _backoffFactor = backoffFactor,
       _maxBackoff = maxBackoff,
       _nextDelay = initialBackoff {
    if (initialBackoff.isNegative) {
      throw ArgumentError.value(initialBackoff, 'initialBackoff', '< 0');
    }
    if (backoffFactor < 1) {
      throw ArgumentError.value(backoffFactor, 'backoffFactor', '< 1');
    }
    if (maxBackoff.isNegative) {
      throw ArgumentError.value(maxBackoff, 'maxBackoff', '< 0');
    }
  }

  final RealtimeWatch watch;
  final RealtimeRemoteHandler onRemoteState;
  final FutureOr<void> Function()? onConnected;

  final Duration _initialBackoff;
  final double _backoffFactor;
  final Duration _maxBackoff;

  /// Optional deterministic jitter hook applied to the capped backoff delay.
  final Duration Function(Duration base)? jitter;

  /// Observable connection status; listeners are notified on transitions.
  final ValueNotifier<RealtimeSyncStatus> status = ValueNotifier(
    RealtimeSyncStatus.disabled,
  );

  bool _running = false;
  bool _connected = false;
  bool _disposed = false;
  int _attempts = 0;
  int _generation = 0;
  Duration _nextDelay;
  Object? _lastError;
  Timer? _timer;
  StreamSubscription<Map<String, dynamic>>? _subscription;
  Future<void> _records = Future<void>.value();

  bool get connected => _connected;

  bool get isRunning => _running;

  /// Consecutive failed connection attempts since the last successful open.
  int get reconnectAttempts => _attempts;

  /// Delay scheduled for the next reconnect attempt.
  Duration get nextDelay => _nextDelay;

  /// Last transport failure (cleared after a successful open).
  Object? get lastError => _lastError;

  /// Exponential backoff delay for the given 1-based attempt number:
  /// `base * factor^(attempt-1)`, capped at [maxBackoff], optionally passed
  /// through the deterministic [jitter] hook.
  Duration delayForAttempt(int attempt) {
    if (attempt <= 0) return Duration.zero;
    final maxMs = _maxBackoff.inMilliseconds;
    final baseMs = _initialBackoff.inMilliseconds;
    var delayMs = baseMs * math.pow(_backoffFactor, attempt - 1);
    if (!delayMs.isFinite || delayMs < 0) delayMs = maxMs.toDouble();
    final capped = delayMs.round().clamp(0, maxMs).toInt();
    final nominal = Duration(milliseconds: capped);
    final jitterFn = jitter;
    if (jitterFn == null) return nominal;
    final jittered = jitterFn(nominal);
    if (jittered.isNegative) return Duration.zero;
    if (jittered > _maxBackoff) return _maxBackoff;
    return jittered;
  }

  void _setStatus(RealtimeSyncStatus value) {
    if (_disposed) return;
    if (status.value == value) return;
    status.value = value;
  }

  /// Starts connecting and keeps reconnecting on errors until [stop].
  Future<void> start() async {
    if (_disposed || _running) return;
    _running = true;
    _attempts = 0;
    _lastError = null;
    _nextDelay = _initialBackoff;
    _connect();
  }

  /// Cancels the active subscription and any pending reconnect timer.
  Future<void> stop() async {
    _running = false;
    _connected = false;
    _generation++;
    _timer?.cancel();
    _timer = null;
    final sub = _subscription;
    _subscription = null;
    _attempts = 0;
    _nextDelay = _initialBackoff;
    _setStatus(RealtimeSyncStatus.disabled);
    await sub?.cancel();
  }

  /// Releases all resources including the status notifier.
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _running = false;
    _connected = false;
    _generation++;
    _timer?.cancel();
    _timer = null;
    final sub = _subscription;
    _subscription = null;
    if (sub != null) unawaited(sub.cancel());
    status.dispose();
  }

  void _connect() {
    if (!_running || _disposed) return;
    _timer?.cancel();
    _timer = null;
    final gen = ++_generation;
    _setStatus(
      _attempts > 0
          ? RealtimeSyncStatus.reconnecting
          : RealtimeSyncStatus.connecting,
    );
    Stream<Map<String, dynamic>> stream;
    try {
      stream = watch(() => _handleOpen(gen));
    } catch (error, stackTrace) {
      _handleFailure(gen, error, stackTrace);
      return;
    }
    StreamSubscription<Map<String, dynamic>> sub;
    try {
      sub = stream.listen(
        (record) => _handleRecord(gen, record),
        onError: (Object error, StackTrace stackTrace) {
          _handleFailure(gen, error, stackTrace);
        },
        onDone: () => _handleFailure(gen),
        cancelOnError: true,
      );
    } catch (error, stackTrace) {
      _handleFailure(gen, error, stackTrace);
      return;
    }
    if (_disposed || !_running || gen != _generation) {
      unawaited(sub.cancel());
      return;
    }
    _subscription = sub;
  }

  void _handleOpen(int gen) {
    if (_disposed || !_running || gen != _generation) return;
    _connected = true;
    _attempts = 0;
    _lastError = null;
    _nextDelay = _initialBackoff;
    _setStatus(RealtimeSyncStatus.connected);
    final callback = onConnected;
    if (callback != null) {
      unawaited(
        Future<void>.sync(callback).then<void>((_) {}, onError: (Object _) {}),
      );
    }
  }

  void _handleFailure(int gen, [Object? error, StackTrace? stackTrace]) {
    if (_disposed || !_running || gen != _generation) return;
    _generation++;
    _connected = false;
    _lastError = error;
    final sub = _subscription;
    _subscription = null;
    if (sub != null) unawaited(sub.cancel());
    _attempts++;
    _nextDelay = delayForAttempt(_attempts);
    _setStatus(RealtimeSyncStatus.reconnecting);
    _timer?.cancel();
    final scheduledGen = _generation;
    _timer = Timer(_nextDelay, () {
      _timer = null;
      if (_disposed || !_running || scheduledGen != _generation) return;
      _connect();
    });
  }

  void _handleRecord(int gen, Map<String, dynamic> record) {
    if (_disposed || !_running || gen != _generation) return;
    final rawState = record['state'];
    SyncSnapshot? remote;
    try {
      if (rawState is String) {
        final trimmed = rawState.trim();
        if (trimmed.isEmpty) return;
        final decoded = jsonDecode(trimmed);
        if (decoded is Map) {
          remote = SyncSnapshot.fromJson(Map<String, dynamic>.from(decoded));
        }
      } else if (rawState is Map) {
        remote = SyncSnapshot.fromJson(Map<String, dynamic>.from(rawState));
      }
    } catch (_) {
      // Malformed payload: keep the stream alive and wait for the next event.
      return;
    }
    if (remote == null) return;
    final snapshot = remote;
    final recordId = record['id']?.toString() ?? '';
    _records = _records.then((_) async {
      if (_disposed || !_running || gen != _generation) return;
      try {
        await onRemoteState(snapshot, recordId);
      } catch (_) {
        // A failing handler must never break the SSE subscription.
      }
    });
  }
}
