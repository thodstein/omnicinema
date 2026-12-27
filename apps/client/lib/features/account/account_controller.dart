import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'pocketbase_client.dart';
import 'sync_models.dart';

/// Lightweight account + cross-device sync controller.
///
/// Local changes (history/progress, favorites, watchlist, settings) are saved
/// immediately on the device; "Синхронизировать" pulls the remote state,
/// merges it with LWW per item/setting, pushes the result back and stores it.
class AccountController extends ChangeNotifier {
  AccountController({required this.client, required this.preferences}) {
    _loadLocal();
  }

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
    await preferences.setString(stateKey, jsonEncode(snapshot.toJson()));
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
