import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';

import '../../core/secret_store.dart';
import '../../data/vault_store.dart';
import '../../data/vault_store_factory.dart';
import '../localization/localization_controller.dart';
import '../profiles/profile_controller.dart';
import 'vault_api.dart';
import 'vault_models.dart';

/// Hidden 18+ Vault controller.
///
/// * Hidden from navigation, search, history, downloads and sync — never writes
///   to the main Drift database, SharedPreferences or PocketBase.
/// * Requires the profile PIN before accepting `X-Vault-Token`.
/// * Items and poster bytes live in memory only; additionally the catalog and
///   small posters (≤ [maxPersistedPosterBytes]) are cached in the dedicated
///   encrypted [VaultStore] (`vault_separate.db` on IO, RAM on Web).
/// * On [lock] (app pause/background, closing the screen, before playback) the
///   RAM maps are cleared and [VaultStore.wipe] deletes the key and encrypted
///   file; the next unlock creates a fresh key.
/// * The Vault token itself is stored only in the OS secure storage.
class VaultController extends ChangeNotifier {
  VaultController({
    required this.api,
    required this.hub,
    required this.secrets,
    required this.profiles,
    VaultStore? store,
  }) : store = store ?? createDefaultVaultStore(secrets: secrets);

  static const String tokenSecretKey = 'vault.token';

  /// Entry identifiers/kinds of the encrypted Vault cache.
  static const String catalogKind = 'catalog';
  static const String catalogEntryId = 'catalog:default';
  static const String posterKind = 'poster';

  /// Poster cache limits: larger posters stay RAM-only; the store evicts the
  /// oldest records above [maxPersistedPosterEntries].
  static const int maxPersistedPosterBytes = 512 * 1024;
  static const int maxPersistedPosterEntries = 200;

  static String posterEntryId(String itemId) => 'poster:$itemId';

  final VaultApi api;
  final LocalizationController hub;
  final SecretStore secrets;
  final ProfileController profiles;
  final VaultStore store;

  bool pinVerified = false;
  bool tokenRequired = false;
  bool unlocked = false;
  bool loading = false;
  String? error;
  String query = '';
  List<VaultItem> items = const [];

  final Map<String, Uint8List> _posterBytes = {};
  String _token = '';
  int _generation = 0;
  bool _disposed = false;

  /// Serializes encrypted-store work so writes and wipes keep their order.
  Future<void> _storeChain = Future<void>.value();

  Uint8List? posterFor(String itemId) => _posterBytes[itemId];
  int get posterCount => _posterBytes.length;

  Future<void> _enqueueStore(Future<void> Function() action) async {
    final previous = _storeChain;
    final gate = Completer<void>();
    _storeChain = gate.future;
    try {
      await previous;
      try {
        await action();
      } catch (_) {
        // Encrypted store is a best-effort cache: RAM state is authoritative
        // and storage failures must never crash or leak Vault content.
      }
    } finally {
      gate.complete();
    }
  }

  Future<T> _readStore<T>(Future<T> Function() action, T fallback) async {
    final previous = _storeChain;
    final gate = Completer<void>();
    _storeChain = gate.future;
    try {
      await previous;
      return await action();
    } catch (_) {
      return fallback;
    } finally {
      gate.complete();
    }
  }

  /// Completes when all queued encrypted-store writes/wipes have finished.
  Future<void> flushStore() => _storeChain;

  /// Persists the catalog snapshot into the encrypted Vault store. Storage
  /// errors are swallowed: the cache must never break an unlocked session.
  Future<void> persistCatalog(List<VaultItem> source) async {
    final payload = Uint8List.fromList(
      utf8.encode(
        jsonEncode(<String, dynamic>{
          'version': 1,
          'items': source.map((item) => item.toJson()).toList(growable: false),
        }),
      ),
    );
    await _enqueueStore(
      () => store.putEntry(catalogKind, catalogEntryId, payload),
    );
  }

  /// Reads the catalog snapshot from the encrypted Vault store. Returns `null`
  /// when absent, wiped or unreadable (wrong key / corrupt payload).
  Future<List<VaultItem>?> loadCachedCatalog() async {
    final bytes = await _readStore<Uint8List?>(
      () => store.readEntry(catalogEntryId),
      null,
    );
    if (bytes == null || bytes.isEmpty) return null;
    try {
      final decoded = jsonDecode(utf8.decode(bytes));
      if (decoded is! Map<String, dynamic>) return null;
      final raw = decoded['items'];
      if (raw is! List) return null;
      final cached = raw
          .whereType<Map<String, dynamic>>()
          .map(VaultItem.fromJson)
          .where((item) => item.id.isNotEmpty)
          .toList(growable: false);
      return cached.isEmpty ? null : cached;
    } catch (_) {
      return null;
    }
  }

  /// Persists a poster into the encrypted Vault store when it fits the limit.
  Future<void> persistPoster(String itemId, Uint8List bytes) async {
    final id = itemId.trim();
    if (id.isEmpty || bytes.isEmpty) return;
    if (bytes.length > maxPersistedPosterBytes) return;
    await _enqueueStore(
      () => store.putEntry(
        posterKind,
        posterEntryId(id),
        bytes,
        maxEntriesPerKind: maxPersistedPosterEntries,
      ),
    );
  }

  /// Reads a cached poster from the encrypted Vault store (`null` if absent).
  Future<Uint8List?> loadCachedPoster(String itemId) async {
    final id = itemId.trim();
    if (id.isEmpty) return null;
    final bytes = await _readStore<Uint8List?>(
      () => store.readEntry(posterEntryId(id)),
      null,
    );
    if (bytes == null || bytes.isEmpty) return null;
    return bytes;
  }

  /// First step: verify the profile PIN. If a token is already stored it is
  /// validated immediately against the Hub.
  Future<String?> unlockWithPin(String pin) async {
    error = null;
    if (!hub.settings.hasConnection) {
      error = 'Сначала настройте подключение к Hub в стандартном профиле';
      notifyListeners();
      return error;
    }
    if (!profiles.pinConfigured) {
      error = 'PIN не задан — задайте PIN в настройках стандартного профиля';
      notifyListeners();
      return error;
    }
    final ok = await profiles.verifyPin(pin.trim());
    if (!ok) {
      error = 'Неверный PIN';
      pinVerified = false;
      notifyListeners();
      return error;
    }
    pinVerified = true;
    return _unlockWithStoredToken();
  }

  /// First step via OS biometrics (Android BiometricPrompt/Windows Hello).
  /// PIN remains configured as the required fallback.
  Future<String?> unlockWithBiometrics() async {
    error = null;
    if (!hub.settings.hasConnection) {
      error = 'Сначала настройте подключение к Hub в стандартном профиле';
      notifyListeners();
      return error;
    }
    if (!profiles.pinConfigured) {
      error = 'PIN не задан — задайте PIN в настройках стандартного профиля';
      notifyListeners();
      return error;
    }
    final ok = await profiles.authenticateWithBiometrics(
      'Разблокировка Vault 18+',
    );
    if (!ok) {
      error = 'Биометрическая аутентификация не пройдена';
      pinVerified = false;
      notifyListeners();
      return error;
    }
    pinVerified = true;
    return _unlockWithStoredToken();
  }

  Future<String?> _unlockWithStoredToken() async {
    final stored = (await secrets.read(tokenSecretKey))?.trim() ?? '';
    if (stored.isEmpty) {
      tokenRequired = true;
      error = null;
      if (!_disposed) notifyListeners();
      return null;
    }
    final submitError = await _loadWithToken(stored, persistToken: false);
    if (submitError == null) return null;
    // Stored token rejected -> ask for a fresh one, never keep it in RAM.
    tokenRequired = true;
    await secrets.delete(tokenSecretKey);
    _token = '';
    if (!_disposed) notifyListeners();
    return submitError;
  }

  /// Second step: save and verify the `X-Vault-Token`. Stored only in secure
  /// storage after the Hub accepts it.
  Future<String?> submitToken(String token) async {
    if (!pinVerified) {
      error = 'Сначала подтвердите PIN';
      notifyListeners();
      return error;
    }
    final trimmed = token.trim();
    if (trimmed.isEmpty) {
      error = 'Укажите X-Vault-Token';
      notifyListeners();
      return error;
    }
    return _loadWithToken(trimmed, persistToken: true);
  }

  Future<String?> _loadWithToken(
    String token, {
    required bool persistToken,
  }) async {
    final gen = ++_generation;
    loading = true;
    error = null;
    notifyListeners();
    try {
      final result = await api.fetchCatalog(hub.settings, token, query: query);
      if (gen != _generation || _disposed) return null;
      _token = token;
      unlocked = true;
      tokenRequired = false;
      items = result;
      if (persistToken) {
        await secrets.write(tokenSecretKey, token);
      }
      loading = false;
      notifyListeners();
      unawaited(persistCatalog(result));
      unawaited(_loadPosters(gen, result));
      return null;
    } on VaultApiException catch (e) {
      if (gen != _generation || _disposed) return null;
      // A previously trusted token may open the encrypted offline cache while
      // the Hub is unreachable; auth failures never fall back.
      if (!persistToken &&
          !e.isAuthError &&
          await _restoreCachedCatalog(gen, token)) {
        return null;
      }
      if (gen != _generation || _disposed) return null;
      loading = false;
      error = e.isAuthError
          ? 'Vault отклонил X-Vault-Token (${e.statusCode}): ${e.message}'
          : e.message;
      if (persistToken) tokenRequired = true;
      notifyListeners();
      return error;
    } catch (e) {
      if (gen != _generation || _disposed) return null;
      if (!persistToken && await _restoreCachedCatalog(gen, token)) {
        return null;
      }
      if (gen != _generation || _disposed) return null;
      loading = false;
      error = 'Vault-каталог недоступен: $e';
      notifyListeners();
      return error;
    }
  }

  Future<bool> _restoreCachedCatalog(int gen, String token) async {
    final cached = await loadCachedCatalog();
    if (gen != _generation || _disposed) return false;
    if (cached == null || cached.isEmpty) return false;
    _token = token;
    unlocked = true;
    tokenRequired = false;
    loading = false;
    error = null;
    items = cached;
    if (!_disposed) notifyListeners();
    unawaited(_loadPosters(gen, cached));
    return true;
  }

  /// Reloads the catalog (search/filter) while unlocked.
  Future<void> reload({String? nextQuery}) async {
    if (!unlocked || _token.isEmpty) return;
    if (nextQuery != null) query = nextQuery;
    final gen = ++_generation;
    loading = true;
    error = null;
    notifyListeners();
    try {
      final result = await api.fetchCatalog(hub.settings, _token, query: query);
      if (gen != _generation || _disposed) return;
      items = result;
      _posterBytes.clear();
      loading = false;
      notifyListeners();
      unawaited(persistCatalog(result));
      unawaited(_loadPosters(gen, result));
    } on VaultApiException catch (e) {
      if (gen != _generation || _disposed) return;
      loading = false;
      if (e.isAuthError) {
        // Token revoked while open: drop everything immediately.
        lock(forgetToken: true);
        return;
      }
      error = e.message;
      notifyListeners();
    } catch (e) {
      if (gen != _generation || _disposed) return;
      loading = false;
      error = 'Не удалось обновить Vault-каталог: $e';
      notifyListeners();
    }
  }

  Future<void> search(String value) => reload(nextQuery: value);

  Future<void> _loadPosters(int gen, List<VaultItem> source) async {
    final batch = source
        .where((i) => i.hasHttpsPoster && !_posterBytes.containsKey(i.id))
        .take(48)
        .toList();
    if (batch.isEmpty) return;
    // Fetch in small waves to avoid flooding the network and memory.
    for (var offset = 0; offset < batch.length; offset += 6) {
      if (gen != _generation || !unlocked || _disposed) return;
      final wave = batch.skip(offset).take(6);
      final results = await Future.wait(
        wave.map((item) async {
          try {
            final bytes = await api.fetchPosterBytes(item.posterUrl);
            return MapEntry(item.id, bytes);
          } catch (_) {
            // Fall back to the encrypted cache when the network fails.
            final cached = await loadCachedPoster(item.id);
            if (cached == null || cached.isEmpty) return null;
            return MapEntry(item.id, cached);
          }
        }),
      );
      if (gen != _generation || !unlocked || _disposed) return;
      var changed = false;
      for (final entry in results) {
        if (entry != null) {
          _posterBytes[entry.key] = entry.value;
          changed = true;
          unawaited(persistPoster(entry.key, entry.value));
        }
      }
      if (changed) notifyListeners();
    }
  }

  /// Clears every RAM trace of Vault content and wipes the encrypted cache.
  /// On background/pause the stored token stays in OS secure storage;
  /// [forgetToken] also removes it.
  void lock({bool forgetToken = false}) {
    _generation++;
    pinVerified = false;
    tokenRequired = false;
    unlocked = false;
    loading = false;
    error = null;
    query = '';
    items = const [];
    _posterBytes.clear();
    _token = '';
    if (forgetToken) {
      unawaited(secrets.delete(tokenSecretKey));
    }
    unawaited(_wipeStore());
    if (!_disposed) notifyListeners();
  }

  Future<void> _wipeStore() => _enqueueStore(() => store.wipe());

  Future<void> _handlePause() async {
    if (unlocked ||
        pinVerified ||
        items.isNotEmpty ||
        _posterBytes.isNotEmpty) {
      lock();
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _generation++;
    _posterBytes.clear();
    items = const [];
    _token = '';
    unawaited(_wipeStore());
    super.dispose();
  }
}

/// Small helper for lifecycle callbacks in the Vault screen/tests.
Future<void> lockVaultOnBackground(VaultController controller) =>
    controller._handlePause();
