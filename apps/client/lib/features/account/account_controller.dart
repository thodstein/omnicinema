import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../data/library_repository.dart';
import 'pocketbase_client.dart';
import 'sync_models.dart';

/// Lightweight account + cross-device sync controller.
///
/// Local changes (history/progress, favorites, watchlist, settings) are saved
/// immediately on the device; "Синхронизировать" pulls the remote state,
/// merges it with LWW per item/setting, pushes the result back and stores it.
class AccountController extends ChangeNotifier {
  AccountController({
    required this.client,
    required this.preferences,
    this.library,
  }) {
    _loadLocal();
  }

  /// Optional Drift library used to mirror the sync snapshot and apply remote
  /// playback progress to local history (offline-first Drift ↔ PocketBase).
  final LibraryRepository? library;

  static const String sessionKey = 'account.session';
  static const String baseUrlKey = 'account.pocketbase_url';
  static const String stateKey = 'sync.local_state';
  static const String defaultBaseUrl = String.fromEnvironment(
    'OMNI_POCKETBASE_URL',
    defaultValue: 'http://127.0.0.1:8095',
  );

  final PocketBaseClient client;
  final SharedPreferences preferences;

  AuthSession? session;
  SyncSnapshot snapshot = SyncSnapshot();
  String baseUrl = defaultBaseUrl;
  bool busy = false;
  String? message;
  bool initialized = false;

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
    notifyListeners();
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

  Future<bool> register(String email, String password) =>
      _auth(() => client.signUp(email, password), 'Регистрация выполнена.');
  Future<bool> login(String email, String password) =>
      _auth(() => client.signIn(email, password), 'Вход выполнен.');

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
      session = result;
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
      notifyListeners();
    }
  }

  Future<void> logout() async {
    session = null;
    await preferences.remove(sessionKey);
    message = 'Вы вышли из аккаунта. Локальные данные сохранены.';
    notifyListeners();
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
      await _persistLocal();
      await _applyProgressToDrift(stamped);
      message =
          'Синхронизация завершена: избранное ${snapshot.favorites.length}, что посмотреть ${snapshot.watchlist.length}, прогресс ${snapshot.progress.length}.';
    } on SyncException catch (error) {
      message = error.message;
    } catch (error) {
      message = 'Не удалось синхронизировать данные: $error';
    } finally {
      busy = false;
      notifyListeners();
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
  }

  Future<void> setSetting(String key, String value) async {
    snapshot.settings[key] = value;
    snapshot.settingTimes[key] = DateTime.now().millisecondsSinceEpoch;
    await _persistLocal();
    notifyListeners();
  }
}
