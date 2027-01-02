import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../data/library_repository.dart';
import 'pocketbase_client.dart';
import 'sync/outbox.dart';
import 'sync/realtime_sync.dart';
import 'sync_models.dart';

/// Lightweight account + cross-device sync controller.
///
/// Local changes (history/progress, favorites, watchlist, settings) are saved
/// immediately on the device. "Синхронизировать" performs a full pull/merge/
/// push through REST; when realtime sync is enabled the controller also keeps
/// an SSE subscription open (`GET /api/realtime`), applies remote records with
/// LWW merging, pushes coalesced local deltas and queues failed pushes in a
/// persistent offline outbox.
class AccountController extends ChangeNotifier {
  AccountController({
    required this.client,
    required SharedPreferences preferences,
    this.library,
    this.realtimeWatch,
    this.realtimeEnabled = true,
    SyncOutbox? outbox,
    this.realtimeInitialBackoff = const Duration(seconds: 1),
    this.realtimeBackoffFactor = 2,
    this.realtimeMaxBackoff = const Duration(seconds: 30),
    this.pushDebounce = const Duration(milliseconds: 800),
  }) : preferences = preferences,
       _outbox = outbox ?? SyncOutbox(preferences: preferences) {
    _loadLocal();
  }

  /// Optional Drift library used to mirror the sync snapshot and apply remote
  /// playback progress/bookmarks/settings to the local database.
  final LibraryRepository? library;

  /// Optional realtime watcher factory (tests/custom transports). When null
  /// the controller uses [PocketBaseClient.watchState] over SSE.
  final SessionRealtimeWatch? realtimeWatch;

  final PocketBaseClient client;
  final SharedPreferences preferences;
  final SyncOutbox _outbox;
  final Duration realtimeInitialBackoff;
  final double realtimeBackoffFactor;
  final Duration realtimeMaxBackoff;

  /// Debounce window for coalesced local pushes (`Duration.zero` pushes
  /// immediately).
  final Duration pushDebounce;

  /// Whether realtime sync (SSE subscription + delta pushes) is enabled.
  /// Runtime flag toggled from settings via [setRealtimeEnabled].
  bool realtimeEnabled;

  static const String sessionKey = 'account.session';
  static const String baseUrlKey = 'account.pocketbase_url';
  static const String stateKey = 'sync.local_state';
  static const String outboxStateId = 'state';
  static const String outboxStateKind = 'snapshot';
  static const String defaultBaseUrl = String.fromEnvironment(
    'OMNI_POCKETBASE_URL',
    defaultValue: 'http://127.0.0.1:8095',
  );

  AuthSession? session;
  SyncSnapshot snapshot = SyncSnapshot();
  String baseUrl = defaultBaseUrl;
  bool busy = false;
  String? message;
  bool initialized = false;

  RealtimeSyncEngine? _engine;
  bool _disposed = false;
  String? _remoteRecordId;
  int _remoteCursorMs = 0;
  int _lastPushedUpdatedAt = 0;
  Future<void>? _pushFuture;
  bool _pushQueued = false;
  Timer? _pushTimer;
  Completer<void>? _scheduledPushCompleter;

  /// Persistent offline outbox used by realtime pushes.
  SyncOutbox get outbox => _outbox;

  /// Current realtime connection status.
  RealtimeSyncStatus get realtimeStatus =>
      _engine?.status.value ?? RealtimeSyncStatus.disabled;

  /// Consecutive SSE reconnect attempts of the active engine.
  int get realtimeReconnectAttempts => _engine?.reconnectAttempts ?? 0;

  /// Whether a realtime engine is currently attached.
  bool get realtimeActive => _engine != null;

  /// Sets a transient UI message and notifies listeners.
  void setMessage(String text) {
    message = text;
    notifyListeners();
  }

  void _loadLocal() {
    final savedUrl = preferences.getString(baseUrlKey);
    if (savedUrl != null && savedUrl.trim().isNotEmpty) {
      baseUrl = savedUrl.trim();
    } else if (client.baseUrl.isNotEmpty) {
      baseUrl = client.baseUrl;
    }
    client.setBaseUrl(baseUrl);
    session = AuthSession.fromJson(_decode(preferences.getString(sessionKey)));
    final rawState = preferences.getString(stateKey);
    if (rawState != null && rawState.trim().isNotEmpty) {
      final decoded = _decode(rawState);
      if (decoded is Map<String, dynamic>) {
        snapshot = SyncSnapshot.fromJson(decoded);
      }
    }
  }

  Future<void> init() async {
    final lib = library;
    if (lib != null) {
      try {
        final rawDrift = await lib.getSetting('standard', 'sync', 'snapshot');
        if (rawDrift != null && rawDrift.trim().isNotEmpty) {
          final decoded = _decode(rawDrift);
          if (decoded is Map<String, dynamic>) {
            snapshot = snapshot.merge(SyncSnapshot.fromJson(decoded));
          }
        }
        final rows = await lib.recentProgress(
          'standard',
          limit: 500,
          minPositionMs: 0,
        );
        for (final row in rows) {
          final existing = snapshot.progress[row.mediaId];
          final existingTs = (existing?['updated_at'] as num?)?.toInt() ?? 0;
          if (row.updatedAt > existingTs) {
            snapshot.progress[row.mediaId] = {
              'position_ms': row.positionMs,
              'duration_ms': row.durationMs,
              'updated_at': row.updatedAt,
              'title': row.title,
            };
          }
        }
      } catch (_) {
        // Drift mirror is best-effort; prefs snapshot remains available.
      }
    }
    initialized = true;
    if (!_disposed) notifyListeners();
    if (signedIn && realtimeEnabled) {
      await startRealtime();
    }
  }

  Object? _decode(String? raw) {
    if (raw == null || raw.isEmpty) return null;
    try {
      return jsonDecode(raw);
    } catch (_) {
      return null;
    }
  }

  bool get signedIn => session != null;

  Future<void> setBaseUrl(String value) async {
    final normalized = PocketBaseClient.normalizeBaseUrl(value);
    if (normalized.isEmpty) return;
    baseUrl = normalized;
    client.setBaseUrl(normalized);
    await preferences.setString(baseUrlKey, normalized);
    notifyListeners();
  }

  Future<bool> register(String email, String password) async {
    final ok = await _auth(
      () => client.signUp(email, password),
      'Регистрация выполнена.',
    );
    if (ok && initialized) await startRealtime();
    return ok;
  }

  Future<bool> login(String email, String password) async {
    final ok = await _auth(
      () => client.signIn(email, password),
      'Вход выполнен.',
    );
    if (ok && initialized) await startRealtime();
    return ok;
  }

  Future<bool> _auth(
    Future<AuthSession> Function() action,
    String successMessage,
  ) async {
    if (busy) return false;
    busy = true;
    message = null;
    notifyListeners();
    try {
      final result = await action();
      final previous = session;
      session = result;
      _resetPushState();
      if (previous == null || previous.userId != result.userId) {
        await _outbox.clear();
      }
      await preferences.setString(sessionKey, jsonEncode(result.toJson()));
      message = successMessage;
      return true;
    } on SyncException catch (error) {
      message = error.message;
      return false;
    } catch (error) {
      message = 'Сервер аккаунтов недоступен: $error';
      return false;
    } finally {
      busy = false;
      if (!_disposed) notifyListeners();
    }
  }

  Future<void> logout() async {
    await stopRealtime();
    session = null;
    _resetPushState();
    await _outbox.clear();
    await preferences.remove(sessionKey);
    message = 'Вы вышли из аккаунта. Локальные данные сохранены.';
    if (!_disposed) notifyListeners();
  }

  /// Enables or disables realtime sync at runtime and starts/stops the SSE
  /// subscription accordingly.
  void setRealtimeEnabled(bool value) {
    if (realtimeEnabled == value) return;
    realtimeEnabled = value;
    if (!value) {
      unawaited(stopRealtime());
    } else if (initialized && session != null) {
      unawaited(startRealtime());
    }
    if (!_disposed) notifyListeners();
  }

  /// Starts the realtime SSE engine for the signed-in session (idempotent).
  Future<void> startRealtime() async {
    if (_disposed) return;
    final current = session;
    if (!realtimeEnabled || current == null) return;
    if (_engine != null) return;
    final injected = realtimeWatch;
    final engine = RealtimeSyncEngine(
      watch: (onOpen) => injected != null
          ? injected(current, onOpen)
          : client.watchState(
              current,
              topic: PocketBaseClient.syncCollection,
              onOpen: onOpen,
            ),
      onRemoteState: _handleRemoteState,
      onConnected: _handleRealtimeConnected,
      initialBackoff: realtimeInitialBackoff,
      backoffFactor: realtimeBackoffFactor,
      maxBackoff: realtimeMaxBackoff,
    );
    engine.status.addListener(_handleRealtimeStatusChanged);
    _engine = engine;
    await engine.start();
    if (_disposed && identical(_engine, engine)) {
      _engine = null;
      engine.status.removeListener(_handleRealtimeStatusChanged);
      engine.dispose();
    }
  }

  /// Stops the realtime engine (cancels the subscription and retry timers).
  Future<void> stopRealtime() async {
    final engine = _engine;
    if (engine == null) return;
    _engine = null;
    engine.status.removeListener(_handleRealtimeStatusChanged);
    await engine.stop();
    engine.dispose();
    if (!_disposed) notifyListeners();
  }

  void _handleRealtimeStatusChanged() {
    if (!_disposed) notifyListeners();
  }

  Future<void> _handleRemoteState(SyncSnapshot remote, String recordId) async {
    if (_disposed) return;
    if (recordId.isNotEmpty) _remoteRecordId = recordId;
    await _applyRemoteSnapshot(remote);
  }

  Future<void> _applyRemoteSnapshot(SyncSnapshot remote) async {
    if (_disposed) return;
    final remoteTs = remote.latestUpdatedAt;
    if (remoteTs > _remoteCursorMs) _remoteCursorMs = remoteTs;
    final previous = snapshot;
    final merged = previous.merge(remote);
    if (merged.equivalentTo(previous)) return;
    snapshot = merged;
    await _persistLocal();
    await _mirrorToDrift(merged);
    if (!_disposed) notifyListeners();
  }

  Future<void> _handleRealtimeConnected() async {
    final current = session;
    if (_disposed || current == null) return;
    try {
      final remote = await client.pullChanges(
        current,
        sinceUpdatedMs: _remoteCursorMs,
      );
      if (remote != null && !_disposed && session?.userId == current.userId) {
        await _applyRemoteSnapshot(remote);
      }
    } catch (_) {
      // Best-effort catch-up; live events and the outbox still follow.
    }
    if (_disposed || session?.userId != current.userId) return;
    await retryOutbox();
  }

  void _resetPushState() {
    _remoteRecordId = null;
    _remoteCursorMs = 0;
    _lastPushedUpdatedAt = 0;
    _pushQueued = false;
    _pushTimer?.cancel();
    _pushTimer = null;
    final pending = _scheduledPushCompleter;
    _scheduledPushCompleter = null;
    if (pending != null && !pending.isCompleted) pending.complete();
  }

  /// Pulls the remote state, merges it with local (LWW) and pushes the result.
  Future<void> syncNow() async {
    final current = session;
    if (current == null) {
      message = 'Сначала войдите или зарегистрируйтесь.';
      notifyListeners();
      return;
    }
    if (busy) return;
    busy = true;
    message = null;
    notifyListeners();
    try {
      final remote = await client.pullState(current);
      final merged = remote == null ? snapshot : snapshot.merge(remote);
      final stamped = SyncSnapshot(
        progress: merged.progress,
        favorites: merged.favorites,
        watchlist: merged.watchlist,
        settings: merged.settings,
        settingTimes: merged.settingTimes,
      );
      await client.pushState(current, stamped);
      snapshot = stamped;
      final ts = stamped.latestUpdatedAt;
      if (ts > _lastPushedUpdatedAt) _lastPushedUpdatedAt = ts;
      if (ts > _remoteCursorMs) _remoteCursorMs = ts;
      await _persistLocal();
      await _applyProgressToDrift(stamped);
      await _applyBookmarksToDrift(stamped);
      await _applySettingsToDrift(stamped);
      await retryOutbox();
      if (!_disposed) {
        message =
            'Синхронизация завершена: избранное ${snapshot.favorites.length}, что посмотреть ${snapshot.watchlist.length}, прогресс ${snapshot.progress.length}.';
      }
    } on SyncException catch (error) {
      message = error.message;
    } catch (error) {
      message = 'Не удалось синхронизировать данные: $error';
    } finally {
      busy = false;
      if (!_disposed) notifyListeners();
    }
    if (!_disposed &&
        initialized &&
        realtimeEnabled &&
        session == current &&
        _engine == null) {
      unawaited(startRealtime());
    }
  }

  Future<void> _persistLocal() async {
    final encoded = jsonEncode(snapshot.toJson());
    await preferences.setString(stateKey, encoded);
    final lib = library;
    if (lib != null) {
      try {
        await lib.setSetting('standard', 'sync', 'snapshot', encoded);
      } catch (_) {
        // Drift mirror is best-effort; prefs already persisted.
      }
    }
  }

  Future<void> _mirrorToDrift(SyncSnapshot merged) async {
    await _applyProgressToDrift(merged);
    await _applyBookmarksToDrift(merged);
    await _applySettingsToDrift(merged);
  }

  /// Materializes merged cloud progress into Drift local history so
  /// "Продолжить просмотр" picks up titles watched on other devices.
  Future<void> _applyProgressToDrift(SyncSnapshot merged) async {
    final lib = library;
    if (lib == null) return;
    for (final entry in merged.progress.entries) {
      final item = entry.value;
      final ts = (item['updated_at'] as num?)?.toInt() ?? 0;
      final position = (item['position_ms'] as num?)?.toInt() ?? 0;
      final duration = (item['duration_ms'] as num?)?.toInt() ?? 0;
      if (ts <= 0 || position <= 0) continue;
      try {
        final existing = await lib.getProgress('standard', entry.key);
        if (existing != null && existing.updatedAt > ts) continue;
        await lib.saveProgress(
          profileType: 'standard',
          mediaId: entry.key,
          title: (item['title']?.toString().isNotEmpty ?? false)
              ? item['title'].toString()
              : (existing?.title ?? entry.key),
          positionMs: position,
          durationMs: duration,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(ts),
        );
      } catch (_) {
        // Skip unparsable/foreign progress keys.
      }
    }
  }

  /// Mirrors synced favorites/watchlist into Drift bookmarks (idempotent).
  Future<void> _applyBookmarksToDrift(SyncSnapshot merged) async {
    final lib = library;
    if (lib == null) return;
    Future<void> syncList(Map<String, int> entries, String listType) async {
      for (final entry in entries.entries) {
        final active = entry.value > 0;
        try {
          final existing = await lib.getBookmark('standard', entry.key);
          final inList = existing != null && existing.listType == listType;
          if (active && !inList) {
            await lib.toggleBookmark(
              profileType: 'standard',
              mediaId: entry.key,
              title: existing != null && existing.title.isNotEmpty
                  ? existing.title
                  : entry.key,
              mediaType: existing?.mediaType ?? '',
              posterUrl: existing?.posterUrl ?? '',
              category: existing?.category ?? '',
              imdbId: existing?.imdbId ?? '',
              year: existing?.year ?? 0,
              listType: listType,
            );
          } else if (!active && inList) {
            await lib.toggleBookmark(
              profileType: 'standard',
              mediaId: entry.key,
              title: existing.title,
              mediaType: existing.mediaType,
              posterUrl: existing.posterUrl,
              category: existing.category,
              imdbId: existing.imdbId,
              year: existing.year,
              listType: listType,
            );
          }
        } catch (_) {
          // Drift bookmark mirror is best-effort.
        }
      }
    }

    await syncList(merged.favorites, LibraryRepository.listFavorite);
    await syncList(merged.watchlist, LibraryRepository.listWatchlist);
  }

  /// Mirrors synced settings into the `sync` scope of the Drift settings
  /// table (individual keys, keeping the `snapshot` mirror untouched).
  Future<void> _applySettingsToDrift(SyncSnapshot merged) async {
    final lib = library;
    if (lib == null) return;
    for (final entry in merged.settings.entries) {
      final key = entry.key.trim();
      if (key.isEmpty || key == 'snapshot') continue;
      try {
        await lib.setSetting('standard', 'sync', key, entry.value);
      } catch (_) {
        // Drift settings mirror is best-effort.
      }
    }
  }

  /// Applies a partial snapshot JSON patch locally (LWW), persists it and
  /// notifies listeners.
  Future<void> _applyLocalPatch(Map<String, dynamic> patch) async {
    final parsed = SyncSnapshot.fromJson(patch);
    final merged = snapshot.merge(parsed);
    if (merged.equivalentTo(snapshot)) return;
    snapshot = merged;
    if (_pushFuture != null) _pushQueued = true;
    await _persistLocal();
    if (!_disposed) notifyListeners();
  }

  /// Coalesced local push with a debounce window ([pushDebounce]).
  ///
  /// Merges an optional partial snapshot [patch] first. When signed in and
  /// realtime sync is enabled the push runs after the debounce; multiple
  /// triggers within the window share one request/single-flight push.
  Future<void> schedulePush({Map<String, dynamic>? patch}) async {
    if (patch != null) await _applyLocalPatch(patch);
    if (_disposed || session == null || !realtimeEnabled) return;
    if (pushDebounce <= Duration.zero) {
      await pushLocalDelta();
      return;
    }
    final completer = _scheduledPushCompleter ??= Completer<void>();
    _pushTimer?.cancel();
    _pushTimer = Timer(pushDebounce, () {
      _pushTimer = null;
      final pending = _scheduledPushCompleter;
      _scheduledPushCompleter = null;
      unawaited(
        pushLocalDelta()
            .then<void>((_) {}, onError: (Object _) {})
            .whenComplete(() {
              if (pending != null && !pending.isCompleted) pending.complete();
            }),
      );
    });
    return completer.future;
  }

  /// Immediately pushes local changes (single-flight) and drains the offline
  /// outbox on success; failures enqueue the snapshot into [outbox].
  Future<void> pushLocalDelta({Map<String, dynamic>? patch}) async {
    if (patch != null) await _applyLocalPatch(patch);
    final current = session;
    if (_disposed || current == null || !realtimeEnabled) return;
    final active = _pushFuture;
    if (active != null) {
      _pushQueued = true;
      return active;
    }
    final future = _runPush(current);
    _pushFuture = future;
    try {
      await future;
    } finally {
      if (identical(_pushFuture, future)) {
        _pushFuture = null;
        if (_pushQueued &&
            !_disposed &&
            session?.userId == current.userId &&
            realtimeEnabled) {
          _pushQueued = false;
          unawaited(pushLocalDelta());
        } else {
          _pushQueued = false;
        }
      }
    }
  }

  Future<void> _runPush(AuthSession current) async {
    if (_disposed || session?.userId != current.userId) return;
    if (_outbox.isEmpty && snapshot.latestUpdatedAt <= _lastPushedUpdatedAt) {
      return;
    }
    final pushSnapshot = snapshot;
    try {
      final recordId = await client.upsertState(
        current,
        pushSnapshot,
        recordId: _remoteRecordId,
      );
      if (_disposed || session?.userId != current.userId) return;
      if (recordId.isNotEmpty) _remoteRecordId = recordId;
      final ts = pushSnapshot.latestUpdatedAt;
      if (ts > _lastPushedUpdatedAt) _lastPushedUpdatedAt = ts;
      if (ts > _remoteCursorMs) _remoteCursorMs = ts;
    } on SyncException catch (_) {
      await _enqueueSnapshot(pushSnapshot);
      return;
    } catch (_) {
      await _enqueueSnapshot(pushSnapshot);
      return;
    }
    await retryOutbox();
  }

  Future<void> _enqueueSnapshot(SyncSnapshot snapshotToQueue) async {
    await _outbox.add(
      id: outboxStateId,
      kind: outboxStateKind,
      updatedAt: snapshotToQueue.latestUpdatedAt,
      payload: snapshotToQueue.toJson(),
    );
  }

  /// Drains queued offline pushes in LWW order; remaining entries stay queued
  /// when a send fails.
  Future<void> retryOutbox() async {
    final current = session;
    if (_disposed || current == null) return;
    if (_outbox.isEmpty) return;
    try {
      await _outbox.drain((entry) async {
        if (_disposed || session?.userId != current.userId) {
          throw SyncException('Сеанс синхронизации завершён');
        }
        final queued = SyncSnapshot.fromJson(entry.payload);
        final merged = snapshot.merge(queued);
        final recordId = await client.upsertState(
          current,
          merged,
          recordId: _remoteRecordId,
        );
        if (_disposed || session?.userId != current.userId) return;
        final changed = !merged.equivalentTo(snapshot);
        snapshot = merged;
        if (recordId.isNotEmpty) _remoteRecordId = recordId;
        final ts = merged.latestUpdatedAt;
        if (ts > _lastPushedUpdatedAt) _lastPushedUpdatedAt = ts;
        if (ts > _remoteCursorMs) _remoteCursorMs = ts;
        if (changed) {
          await _persistLocal();
          if (!_disposed) notifyListeners();
        }
      });
    } catch (_) {
      // Entries stay queued until a later reconnect/push succeeds.
    }
  }

  /// Saves playback progress for a media item (device-local until sync).
  Future<void> saveProgress(
    String mediaId,
    int positionMs, {
    int durationMs = 0,
    String? title,
  }) async {
    snapshot.progress[mediaId] = {
      'position_ms': positionMs,
      'duration_ms': durationMs,
      'updated_at': DateTime.now().millisecondsSinceEpoch,
      if (title != null && title.isNotEmpty) 'title': title,
    };
    await _persistLocal();
    notifyListeners();
    unawaited(schedulePush());
  }

  Future<void> toggleFavorite(String mediaId) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (snapshot.favorites.containsKey(mediaId)) {
      // Tombstone with a newer timestamp so the removal wins over older devices.
      snapshot.favorites[mediaId] = -now;
    } else {
      snapshot.favorites[mediaId] = now;
    }
    await _persistLocal();
    notifyListeners();
    unawaited(schedulePush());
  }

  Future<void> toggleWatchlist(String mediaId) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (snapshot.watchlist.containsKey(mediaId)) {
      snapshot.watchlist[mediaId] = -now;
    } else {
      snapshot.watchlist[mediaId] = now;
    }
    await _persistLocal();
    notifyListeners();
    unawaited(schedulePush());
  }

  Future<void> setSetting(String key, String value) async {
    snapshot.settings[key] = value;
    snapshot.settingTimes[key] = DateTime.now().millisecondsSinceEpoch;
    await _persistLocal();
    notifyListeners();
    unawaited(schedulePush());
  }

  @override
  void dispose() {
    _disposed = true;
    final engine = _engine;
    _engine = null;
    if (engine != null) {
      engine.status.removeListener(_handleRealtimeStatusChanged);
      engine.dispose();
    }
    _pushTimer?.cancel();
    _pushTimer = null;
    final pending = _scheduledPushCompleter;
    _scheduledPushCompleter = null;
    if (pending != null && !pending.isCompleted) pending.complete();
    super.dispose();
  }
}
