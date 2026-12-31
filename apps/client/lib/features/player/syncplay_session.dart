import 'dart:async';

import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../localization/localization_models.dart';
import 'player_controller.dart';

// Адаптировано из moonfin/lib/syncplay/sync_correction_policy.dart и moonfin/lib/syncplay/syncplay_manager.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
/// Synchronizes playback inside a SyncPlay (watch together) room through the
/// Hub.
///
/// The host publishes its playback state (`play`/`pause`/`seek`/`media`/
/// `progress`) on every change and periodically while playing; guests poll the
/// room and apply play/pause/seek/rate using a drift tolerance. The host key is
/// kept in memory only and is never exposed in the UI or logs.
class SyncPlaySession extends ChangeNotifier {
  SyncPlaySession({
    required this.api,
    required this.settings,
    required this.controller,
    this.pollInterval = const Duration(milliseconds: 1500),
    this.broadcastInterval = const Duration(seconds: 2),
    DateTime Function()? clock,
  }) : _clock = clock ?? DateTime.now;

  final OmniHubClient api;
  final HubSettings Function() settings;
  final PlayerController Function() controller;
  final Duration pollInterval;
  final Duration broadcastInterval;
  final DateTime Function() _clock;

  /// Position drift (ms) tolerated before a guest seeks.
  static const int seekToleranceMs = 1200;

  /// How far the position must jump beyond real playback to count as a seek.
  static const int hostSeekThresholdMs = 1500;

  static const int _maxPositionMs = 86400000;

  bool _active = false;
  bool _isHost = false;
  bool _disposed = false;
  String? _roomId;
  String? _hostKey;
  String? _memberId;
  int _members = 0;
  int _version = 0;
  String? _error;
  String? _mediaMismatch;

  Timer? _pollTimer;
  Timer? _broadcastTimer;
  bool _pollBusy = false;
  bool _publishBusy = false;
  String? _queuedAction;

  // Host change tracking (play/pause/seek/media).
  bool _lastPlaying = false;
  int _lastPositionMs = 0;
  int _lastTickMs = 0;
  String _lastUrl = '';
  String _lastTitle = '';
  double _lastRate = 1.0;

  // Guest tracking.
  int _lastAppliedVersion = -1;
  bool _hasRemoteState = false;
  int _lastRttMs = 0;

  bool get active => _active;
  bool get isHost => _isHost;
  String? get roomId => _roomId;

  /// Host key of the room; never rendered in the UI.
  String? get hostKey => _hostKey;
  String? get memberId => _memberId;
  int get members => _members;
  int get version => _version;
  String? get error => _error;

  String get statusLabel {
    if (!_active) return 'Не подключено';
    return _isHost ? 'Вы ведущий' : 'Участник';
  }

  // ------------------------------------------------------------- room actions

  /// Creates a new room and becomes its host. Returns `true` on success.
  Future<bool> createRoom({String hostName = ''}) async {
    if (_disposed || _active) return false;
    _error = null;
    _notify();
    try {
      final result = await api.createSyncPlayRoom(
        settings(),
        hostName: hostName,
      );
      if (_disposed) return false;
      final room = result.room;
      if (room.roomId.trim().isEmpty || result.hostKey.trim().isEmpty) {
        _error = 'Hub не вернул параметры комнаты';
        _notify();
        return false;
      }
      _roomId = room.roomId;
      _hostKey = result.hostKey;
      _memberId = null;
      _isHost = true;
      _active = true;
      _members = room.members;
      _version = room.version;
      _lastAppliedVersion = room.version;
      _hasRemoteState = false;
      _syncHostTracking();
      _startTimers();
      _notify();
      await publishNow('media');
      return true;
    } on HubApiException catch (e) {
      _error = _describeError(e);
      _notify();
      return false;
    } catch (_) {
      _error = _networkError;
      _notify();
      return false;
    }
  }

  /// Joins the room with [code]. Returns `true` on success.
  Future<bool> joinRoom(String code, {String name = ''}) async {
    if (_disposed || _active) return false;
    final roomId = code.trim().toUpperCase();
    if (!RegExp(r'^[A-Z0-9]{4,12}$').hasMatch(roomId)) {
      _error = 'Неверный код комнаты';
      _notify();
      return false;
    }
    _error = null;
    _notify();
    try {
      final result = await api.joinSyncPlayRoom(
        settings(),
        roomId: roomId,
        name: name,
      );
      if (_disposed) return false;
      final room = result.room;
      final joinedRoomId = room.roomId.trim().isNotEmpty
          ? room.roomId.trim()
          : roomId;
      if (result.memberId.trim().isEmpty) {
        _error = 'Hub не вернул идентификатор участника';
        _notify();
        return false;
      }
      _roomId = joinedRoomId;
      _memberId = result.memberId;
      _hostKey = null;
      _isHost = false;
      _active = true;
      _members = room.members;
      _version = room.version;
      _lastRttMs = 0;
      _startTimers();
      _notify();
      if (_hasRemoteActivity(room.state)) {
        await _applyRemoteState(room, force: true);
      }
      _lastAppliedVersion = room.version;
      _hasRemoteState = true;
      return true;
    } on HubApiException catch (e) {
      _error = _describeError(e);
      _notify();
      return false;
    } catch (_) {
      _error = _networkError;
      _notify();
      return false;
    }
  }

  /// Leaves the room (deletes it when host) and stops all timers. Best-effort:
  /// Hub errors are swallowed because the room expires on its own.
  Future<void> leave() async {
    final wasActive = _active;
    final roomId = _roomId;
    final wasHost = _isHost;
    final hostKey = _hostKey;
    final memberId = _memberId;
    _stopTimers();
    _active = false;
    _isHost = false;
    _roomId = null;
    _hostKey = null;
    _memberId = null;
    _members = 0;
    _version = 0;
    _error = null;
    _queuedAction = null;
    _lastAppliedVersion = -1;
    _hasRemoteState = false;
    _notify();
    if (!wasActive || roomId == null || roomId.isEmpty) return;
    try {
      final current = settings();
      if (wasHost && hostKey != null && hostKey.isNotEmpty) {
        await api.deleteSyncPlayRoom(current, roomId: roomId, hostKey: hostKey);
      } else if (!wasHost && memberId != null && memberId.isNotEmpty) {
        await api.leaveSyncPlayRoom(
          current,
          roomId: roomId,
          memberId: memberId,
        );
      }
    } catch (_) {
      // Best-effort cleanup.
    }
  }

  // ------------------------------------------------------------- host publish

  /// Publishes the current controller state with [action] (`play`, `pause`,
  /// `seek`, `media` or `progress`). Only the host publishes.
  Future<void> publishNow(String action) async {
    if (_disposed || !_active || !_isHost) return;
    if (_roomId == null || _hostKey == null) return;
    if (_publishBusy) {
      _queuedAction = action;
      return;
    }
    _publishBusy = true;
    try {
      var next = action;
      while (true) {
        await _publishOnce(next);
        final queued = _queuedAction;
        _queuedAction = null;
        if (queued == null || _disposed || !_active || !_isHost) break;
        next = queued;
      }
    } finally {
      _publishBusy = false;
    }
  }

  Future<void> _publishOnce(String action) async {
    final roomId = _roomId;
    final hostKey = _hostKey;
    if (roomId == null || hostKey == null) return;
    final c = controller();
    final positionMs = c.position.inMilliseconds.clamp(0, _maxPositionMs);
    final rate = c.playbackRate.isFinite && c.playbackRate > 0
        ? c.playbackRate.clamp(0.25, 4.0).toDouble()
        : 1.0;
    final state = SyncPlayState(
      mediaTitle: c.card?.title ?? '',
      mediaUrl: _normalizedMediaUrl(c.activePlaybackUrl),
      positionMs: positionMs,
      isPlaying: c.playing,
      rate: rate,
      action: action,
      updatedAtMs: _clock().millisecondsSinceEpoch,
    );
    try {
      final room = await api.updateSyncPlayState(
        settings(),
        roomId: roomId,
        hostKey: hostKey,
        state: state,
      );
      if (_disposed || !_active || _roomId != roomId) return;
      _members = room.members;
      if (room.version >= _version) _version = room.version;
      if (_error != null) _error = null;
      _notify();
    } on HubApiException catch (e) {
      if (_disposed || _roomId != roomId) return;
      if (e.statusCode == 404) {
        _handleRoomGone();
      } else {
        _error = _describeError(e);
        _notify();
      }
    } catch (_) {
      if (_disposed || _roomId != roomId) return;
      _error = _networkError;
      _notify();
    }
  }

  /// Detects play/pause/seek/media/rate changes on the host controller and
  /// publishes them. Guests never publish.
  void onControllerChanged() {
    if (_disposed || !_active || !_isHost) return;
    final c = controller();
    final nowMs = _clock().millisecondsSinceEpoch;
    final url = _normalizedMediaUrl(c.activePlaybackUrl);
    final title = c.card?.title ?? '';
    final playing = c.playing;
    final positionMs = c.position.inMilliseconds.clamp(0, _maxPositionMs);
    final rate = c.playbackRate;

    final wasPlaying = _lastPlaying;
    final elapsed = _lastTickMs == 0 ? 0 : nowMs - _lastTickMs;
    final expectedMs =
        _lastPositionMs +
        (wasPlaying && elapsed > 0 && _lastRate > 0
            ? (elapsed * _lastRate).round()
            : 0);

    String? action;
    if (url != _lastUrl || title != _lastTitle) {
      action = 'media';
    } else if (playing != _lastPlaying) {
      action = playing ? 'play' : 'pause';
    } else if ((rate - _lastRate).abs() > 0.01) {
      action = 'progress';
    } else if ((positionMs - expectedMs).abs() > hostSeekThresholdMs) {
      action = 'seek';
    }

    _lastUrl = url;
    _lastTitle = title;
    _lastPlaying = playing;
    _lastPositionMs = positionMs;
    _lastRate = rate;
    _lastTickMs = nowMs;
    if (action != null) {
      unawaited(publishNow(action));
    }
  }

  // -------------------------------------------------------------- guest sync

  /// Polls the room once. Hosts refresh members/version; guests also apply
  /// remote playback changes and drift corrections.
  Future<void> pollOnce() async {
    if (_disposed || !_active || _pollBusy) return;
    final roomId = _roomId;
    if (roomId == null || roomId.isEmpty) return;
    _pollBusy = true;
    final startedAt = _clock();
    try {
      final room = await api.getSyncPlayRoom(
        settings(),
        roomId: roomId,
        memberId: _memberId,
      );
      if (_disposed || !_active || _roomId != roomId) return;
      final rtt = _clock().difference(startedAt).inMilliseconds;
      _lastRttMs = rtt < 0 ? 0 : (rtt > 5000 ? 5000 : rtt);
      var changed = false;
      if (room.members != _members) {
        _members = room.members;
        changed = true;
      }
      if (room.version != _version) {
        _version = room.version;
        changed = true;
      }
      if (_isHost) {
        if (room.version > _version) _version = room.version;
        if (_error != null && _error != _mediaMismatch) {
          _error = null;
          changed = true;
        }
        if (changed) _notify();
        return;
      }
      final state = room.state;
      if (_hasRemoteActivity(state)) {
        final versionChanged =
            !_hasRemoteState || room.version != _lastAppliedVersion;
        final now = _clock();
        final targetMs = remotePositionMs(state, now: now, rttMs: _lastRttMs);
        final c = controller();
        final localMs = c.position.inMilliseconds;
        final drift = shouldSeek(
          localMs: localMs,
          targetMs: state.isPlaying ? targetMs : state.positionMs,
          toleranceMs: seekToleranceMs,
        );
        final playingMismatch = c.playing != state.isPlaying;
        final rateMismatch = (c.playbackRate - state.rate).abs() > 0.01;
        if (versionChanged || drift || playingMismatch || rateMismatch) {
          await _applyRemoteState(room, force: false);
        }
      }
      _lastAppliedVersion = room.version;
      _hasRemoteState = true;
      if (_error != null && _error != _mediaMismatch) {
        _error = null;
        changed = true;
      }
      if (changed) _notify();
    } on HubApiException catch (e) {
      if (_disposed) return;
      if (e.statusCode == 404) {
        _handleRoomGone();
      } else {
        _error = _describeError(e);
        _notify();
      }
    } catch (_) {
      if (_disposed) return;
      _error = _networkError;
      _notify();
    } finally {
      _pollBusy = false;
    }
  }

  /// Alias for [pollOnce] used by tests and periodic ticks.
  Future<void> tick() => pollOnce();

  Future<void> _applyRemoteState(
    SyncPlayRoom room, {
    bool force = false,
  }) async {
    if (_disposed || !_active || _isHost) return;
    final state = room.state;
    final c = controller();
    // Never apply the host's pause/seek to a different title the guest may
    // have opened locally; show a notice instead.
    final localTitle = c.card?.title ?? '';
    if (!sameMediaTitle(localTitle, state.mediaTitle)) {
      const notice = 'Ведущий смотрит другое видео';
      _mediaMismatch = notice;
      _error = notice;
      _notify();
      return;
    }
    if (_mediaMismatch != null) {
      if (_error == _mediaMismatch) _error = null;
      _mediaMismatch = null;
    }
    final rate = state.rate.isFinite && state.rate > 0
        ? state.rate.clamp(0.25, 4.0).toDouble()
        : 1.0;
    if ((c.playbackRate - rate).abs() > 0.01) {
      try {
        await c.setRate(rate);
      } catch (_) {}
    }
    if (state.isPlaying) {
      if (!c.playing) {
        try {
          await c.play();
        } catch (_) {}
      }
      final targetMs = remotePositionMs(
        state,
        now: _clock(),
        rttMs: _lastRttMs,
      );
      if (force ||
          shouldSeek(
            localMs: c.position.inMilliseconds,
            targetMs: targetMs,
            toleranceMs: seekToleranceMs,
          )) {
        await _seekToMs(c, targetMs);
      }
    } else {
      if (c.playing) {
        try {
          await c.pause();
        } catch (_) {}
      }
      if (force ||
          shouldSeek(
            localMs: c.position.inMilliseconds,
            targetMs: state.positionMs,
            toleranceMs: seekToleranceMs,
          )) {
        await _seekToMs(c, state.positionMs);
      }
    }
  }

  Future<void> _seekToMs(PlayerController c, int targetMs) async {
    var target = targetMs < 0 ? 0 : targetMs;
    if (target > _maxPositionMs) target = _maxPositionMs;
    final duration = c.duration;
    if (duration > Duration.zero && target > duration.inMilliseconds) {
      target = duration.inMilliseconds;
    }
    try {
      await c.seek(Duration(milliseconds: target));
    } catch (_) {}
  }

  /// Case/whitespace-insensitive title comparison used to decide whether the
  /// guest is watching the same media as the host. Empty titles are treated as
  /// "unknown" and do not block synchronization.
  static bool sameMediaTitle(String local, String remote) {
    String norm(String value) =>
        value.toLowerCase().replaceAll(RegExp(r'\s+'), ' ').trim();
    final a = norm(local);
    final b = norm(remote);
    if (a.isEmpty || b.isEmpty) return true;
    return a == b;
  }

  /// Position a guest should aim for given the shared [state]: while playing
  /// the position advances by elapsed time × rate (minus half the RTT).
  static int remotePositionMs(
    SyncPlayState state, {
    DateTime? now,
    int rttMs = 0,
  }) {
    final base = state.positionMs < 0 ? 0 : state.positionMs;
    if (!state.isPlaying) return base;
    final rate = state.rate.isFinite && state.rate > 0 ? state.rate : 1.0;
    final nowMs = (now ?? DateTime.now()).millisecondsSinceEpoch;
    var elapsed = state.updatedAtMs > 0 ? nowMs - state.updatedAtMs : 0;
    if (rttMs > 0) elapsed -= rttMs ~/ 2;
    if (elapsed <= 0) return base;
    final advanced = base + (elapsed * rate).round();
    if (advanced < 0) return 0;
    return advanced > _maxPositionMs ? _maxPositionMs : advanced;
  }

  /// Whether the guest position deviates from [targetMs] by more than
  /// [toleranceMs].
  static bool shouldSeek({
    required int localMs,
    required int targetMs,
    int toleranceMs = seekToleranceMs,
  }) {
    return (localMs - targetMs).abs() > toleranceMs;
  }

  // ------------------------------------------------------------------ helpers

  static const String _networkError = 'Нет связи с Hub. Проверьте подключение';

  String _describeError(HubApiException e) {
    switch (e.statusCode) {
      case 400:
        return 'Неверный код комнаты';
      case 403:
        return 'Нет доступа к комнате';
      case 404:
        return 'Комната не найдена или истекла';
      case 409:
        return 'Комната заполнена';
      case 503:
        return 'Совместный просмотр недоступен на Hub';
    }
    final message = e.message.trim();
    return message.isEmpty ? 'Ошибка совместного просмотра' : message;
  }

  static String _normalizedMediaUrl(String raw) {
    final trimmed = raw.trim();
    if (trimmed.startsWith('http://') || trimmed.startsWith('https://')) {
      return trimmed.length > 2048 ? trimmed.substring(0, 2048) : trimmed;
    }
    return '';
  }

  static bool _hasRemoteActivity(SyncPlayState state) =>
      state.isPlaying ||
      state.positionMs > 0 ||
      state.mediaTitle.trim().isNotEmpty ||
      state.mediaUrl.trim().isNotEmpty;

  void _syncHostTracking() {
    final c = controller();
    _lastUrl = _normalizedMediaUrl(c.activePlaybackUrl);
    _lastTitle = c.card?.title ?? '';
    _lastPlaying = c.playing;
    _lastPositionMs = c.position.inMilliseconds.clamp(0, _maxPositionMs);
    _lastRate = c.playbackRate;
    _lastTickMs = _clock().millisecondsSinceEpoch;
  }

  void _handleRoomGone() {
    _stopTimers();
    _active = false;
    _isHost = false;
    _roomId = null;
    _hostKey = null;
    _memberId = null;
    _members = 0;
    _version = 0;
    _queuedAction = null;
    _lastAppliedVersion = -1;
    _hasRemoteState = false;
    _error = 'Комната не найдена или истекла';
    _notify();
  }

  void _startTimers() {
    _stopTimers();
    _pollTimer = Timer.periodic(pollInterval, (_) {
      if (_disposed || !_active) return;
      unawaited(pollOnce());
    });
    _broadcastTimer = Timer.periodic(broadcastInterval, (_) {
      if (_disposed || !_active || !_isHost) return;
      if (!controller().playing) return;
      unawaited(publishNow('progress'));
    });
  }

  void _stopTimers() {
    _pollTimer?.cancel();
    _pollTimer = null;
    _broadcastTimer?.cancel();
    _broadcastTimer = null;
  }

  void _notify() {
    if (_disposed) return;
    notifyListeners();
  }

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _stopTimers();
    super.dispose();
  }
}
