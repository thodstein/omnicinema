import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/data/vault_store.dart';
import 'package:omnicinema/data/vault_store_io.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:omnicinema/features/vault/vault_api.dart';
import 'package:omnicinema/features/vault/vault_controller.dart';
import 'package:omnicinema/features/vault/vault_models.dart';
import 'package:path/path.dart' as p;
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

bool _containsBytes(List<int> haystack, List<int> needle) {
  if (needle.isEmpty || needle.length > haystack.length) return false;
  final first = needle[0];
  for (var i = 0; i <= haystack.length - needle.length; i++) {
    if (haystack[i] != first) continue;
    var matched = true;
    for (var j = 1; j < needle.length; j++) {
      if (haystack[i + j] != needle[j]) {
        matched = false;
        break;
      }
    }
    if (matched) return true;
  }
  return false;
}

class _VaultMockHub {
  int catalogStatus = 200;
  String catalogError = 'Vault временно недоступен';
  String vaultToken = 'vault-tok-1';
  int catalogCalls = 0;
  int posterCalls = 0;

  final Uint8List posterBytes = Uint8List.fromList(
    List<int>.generate(64, (i) => (i * 13 + 7) & 0xFF),
  );

  late final MockClient client = MockClient((request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/vault/adult/catalog') {
      catalogCalls++;
      if (request.headers['X-Vault-Token'] != vaultToken) {
        return http.Response(
          jsonEncode({'error': 'требуется действующий X-Vault-Token'}),
          403,
          headers: _jsonHeaders(),
        );
      }
      if (catalogStatus != 200) {
        return http.Response(
          jsonEncode({'error': catalogError}),
          catalogStatus,
          headers: _jsonHeaders(),
        );
      }
      return http.Response(
        jsonEncode({
          'items': [
            {
              'id': 'vault:1',
              'media_type': 'adult',
              'category': 'adult',
              'title': 'Скрытый фильм',
              'provider': 'eporner',
              'poster_url': 'https://cdn.example/vault/1.jpg',
              'play_url': 'https://cdn.example/vault/1.mp4',
              'duration_seconds': 600,
              'seeders': 5,
            },
            {
              'id': 'vault:2',
              'media_type': 'adult',
              'category': 'adult',
              'title': 'Без потока',
              'magnet_uri': 'magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
            },
          ],
          'page': 1,
          'total': 2,
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path.endsWith('.jpg')) {
      posterCalls++;
      return http.Response.bytes(
        posterBytes,
        200,
        headers: {'content-type': 'image/jpeg'},
      );
    }
    return http.Response(
      jsonEncode({'error': 'not found: $path'}),
      404,
      headers: _jsonHeaders(),
    );
  });
}

class _SpyVaultStore implements VaultStore {
  final MemoryVaultStore inner = MemoryVaultStore();
  int wipeCalls = 0;
  int putCalls = 0;

  @override
  Future<void> putEntry(
    String kind,
    String id,
    Uint8List bytes, {
    int? maxEntriesPerKind,
  }) {
    putCalls++;
    return inner.putEntry(
      kind,
      id,
      bytes,
      maxEntriesPerKind: maxEntriesPerKind,
    );
  }

  @override
  Future<Uint8List?> readEntry(String id) => inner.readEntry(id);

  @override
  Future<List<VaultStoredEntry>> readKind(String kind) => inner.readKind(kind);

  @override
  Future<void> deleteEntry(String id) => inner.deleteEntry(id);

  @override
  Future<void> wipe() {
    wipeCalls++;
    return inner.wipe();
  }

  @override
  Future<void> close() => inner.close();
}

Future<ProfileController> _makeProfiles(SecretStore secrets) async {
  final profiles = ProfileController(
    preferences: await SharedPreferences.getInstance(),
    secrets: secrets,
  );
  await profiles.init();
  return profiles;
}

Future<LocalizationController> _makeHub(http.Client client) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
  );
  await hub.init();
  return hub;
}

Future<Directory> _tempDir(String prefix) async {
  final dir = await Directory.systemTemp.createTemp(prefix);
  addTearDown(() async {
    if (await dir.exists()) await dir.delete(recursive: true);
  });
  return dir;
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('Vault stores content only in encrypted vault_separate.db (never main DB/SharedPreferences) and lock wipes it', () async {
    SharedPreferences.setMockInitialValues({});
    final dir = await _tempDir('omni_vault_iso_');
    final secrets = MemorySecretStore();
    final profiles = await _makeProfiles(secrets);
    expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
    final mock = _VaultMockHub();
    final hub = await _makeHub(mock.client);
    final store = EncryptedVaultStore(
      secrets: secrets,
      directoryProvider: () async => dir,
    );
    final vault = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
      store: store,
    );

    expect(await vault.unlockWithPin('1234'), isNull);
    expect(await vault.submitToken('vault-tok-1'), isNull);
    expect(vault.unlocked, isTrue);
    expect(vault.items, hasLength(2));
    for (var i = 0; i < 100 && vault.posterFor('vault:1') == null; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(vault.posterFor('vault:1'), mock.posterBytes);
    await vault.flushStore();

    // Poster bytes are persisted encrypted in the dedicated store only.
    expect(
      await store.readEntry(VaultController.posterEntryId('vault:1')),
      mock.posterBytes,
    );

    final vaultFile = File(
      p.join(dir.path, EncryptedVaultStore.defaultFileName),
    );
    expect(p.basename(vaultFile.path), 'vault_separate.db');
    expect(vaultFile.existsSync(), isTrue);
    final vaultRaw = await vaultFile.readAsBytes();
    expect(vaultRaw, isNotEmpty);
    // Entry ids are plaintext row keys; payloads (title, provider, URLs,
    // poster bytes) never hit the file unencrypted.
    expect(_containsBytes(vaultRaw, utf8.encode('Скрытый фильм')), isFalse);
    expect(_containsBytes(vaultRaw, utf8.encode('eporner')), isFalse);
    expect(_containsBytes(vaultRaw, utf8.encode('cdn.example')), isFalse);
    expect(_containsBytes(vaultRaw, mock.posterBytes), isFalse);

    // Main app database lives in a different file and holds no Vault data.
    final mainFile = File(p.join(dir.path, 'omnicinema.sqlite'));
    expect(mainFile.path, isNot(vaultFile.path));
    final mainDb = AppDatabase(NativeDatabase(mainFile));
    final repo = LibraryRepository(mainDb);
    await repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:normal',
      title: 'Обычный фильм',
      positionMs: 1000,
      durationMs: 5000,
    );
    await expectLater(repo.listBookmarks('vault'), throwsArgumentError);
    await mainDb.close();
    expect(mainFile.existsSync(), isTrue);
    final mainRaw = await mainFile.readAsBytes();
    expect(_containsBytes(mainRaw, utf8.encode('Скрытый фильм')), isFalse);
    expect(_containsBytes(mainRaw, utf8.encode('vault:1')), isFalse);
    expect(_containsBytes(mainRaw, mock.posterBytes), isFalse);

    // SharedPreferences has neither Vault keys nor Vault content.
    final prefs = await SharedPreferences.getInstance();
    for (final key in prefs.getKeys()) {
      expect(key.toLowerCase(), isNot(contains('vault')));
      expect('${prefs.get(key)}', isNot(contains('Скрытый фильм')));
      expect('${prefs.get(key)}', isNot(contains('vault:1')));
    }

    // Token and database key live only in the OS secure store.
    expect(secrets.values[VaultController.tokenSecretKey], 'vault-tok-1');
    final oldKey = secrets.values[EncryptedVaultStore.defaultKeySecretKey];
    expect(oldKey, isNotNull);
    expect(base64Decode(oldKey!), hasLength(32));

    // Lock clears RAM, deletes the key and the encrypted file.
    vault.lock();
    expect(vault.unlocked, isFalse);
    expect(vault.items, isEmpty);
    expect(vault.posterFor('vault:1'), isNull);
    expect(vault.posterCount, 0);
    await vault.flushStore();
    expect(vaultFile.existsSync(), isFalse);
    expect(
      secrets.values.containsKey(EncryptedVaultStore.defaultKeySecretKey),
      isFalse,
    );
    expect(secrets.values[VaultController.tokenSecretKey], 'vault-tok-1');
    final reader = EncryptedVaultStore(
      secrets: secrets,
      directoryProvider: () async => dir,
    );
    expect(await reader.readEntry(VaultController.catalogEntryId), isNull);
    expect(await reader.readKind(VaultController.posterKind), isEmpty);
    await reader.close();

    // Next unlock with the stored token creates a fresh key and works.
    expect(await vault.unlockWithPin('1234'), isNull);
    expect(vault.unlocked, isTrue);
    await vault.flushStore();
    final newKey = secrets.values[EncryptedVaultStore.defaultKeySecretKey];
    expect(newKey, isNotNull);
    expect(newKey, isNot(oldKey));
    expect(vaultFile.existsSync(), isTrue);

    // Dispose wipes the encrypted store again and clears RAM.
    vault.dispose();
    await vault.flushStore();
    expect(vaultFile.existsSync(), isFalse);
    expect(
      secrets.values.containsKey(EncryptedVaultStore.defaultKeySecretKey),
      isFalse,
    );
    hub.dispose();
    profiles.dispose();
    await store.close();
  });

  test('Vault unlock restores the encrypted catalog cache when Hub is unreachable but never on auth errors', () async {
    SharedPreferences.setMockInitialValues({});
    final dir = await _tempDir('omni_vault_cache_');
    final secrets = MemorySecretStore();
    final profiles = await _makeProfiles(secrets);
    expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
    await secrets.write(VaultController.tokenSecretKey, 'vault-tok-1');
    final mock = _VaultMockHub();
    final hub = await _makeHub(mock.client);

    // Pre-populate the encrypted cache (e.g. previous process was killed
    // before lock and kept the encrypted file + key).
    final writerStore = EncryptedVaultStore(
      secrets: secrets,
      directoryProvider: () async => dir,
    );
    final writer = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
      store: writerStore,
    );
    const cachedItems = [
      VaultItem(
        id: 'vault:cached',
        mediaType: 'adult',
        category: 'adult',
        title: 'Из кэша',
        provider: 'cache',
        playUrl: 'https://cdn.example/cached.mp4',
      ),
    ];
    await writer.persistCatalog(cachedItems);
    await writer.flushStore();
    final roundTrip = await writer.loadCachedCatalog();
    expect(roundTrip, hasLength(1));
    expect(roundTrip!.single.title, 'Из кэша');
    expect(roundTrip.single.playUrl, 'https://cdn.example/cached.mp4');
    await writerStore.close();

    // Hub unreachable (503 non-auth): trusted stored token opens the cache.
    mock.catalogStatus = 503;
    mock.catalogError = 'Vault временно недоступен';
    final offlineStore = EncryptedVaultStore(
      secrets: secrets,
      directoryProvider: () async => dir,
    );
    final offline = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
      store: offlineStore,
    );
    expect(await offline.unlockWithPin('1234'), isNull);
    expect(offline.unlocked, isTrue);
    expect(offline.error, isNull);
    expect(offline.items.single.title, 'Из кэша');
    expect(offline.tokenRequired, isFalse);
    await offline.flushStore();
    offline.lock();
    await offline.flushStore();
    expect(offline.unlocked, isFalse);
    expect(offline.items, isEmpty);
    await offlineStore.close();
    offline.dispose();

    // Re-persist cache, then return 403: auth errors must never fall back.
    await writer.persistCatalog(cachedItems);
    await writer.flushStore();
    await writerStore.close();
    mock.catalogStatus = 403;
    mock.catalogError = 'требуется действующий X-Vault-Token';
    final authStore = EncryptedVaultStore(
      secrets: secrets,
      directoryProvider: () async => dir,
    );
    final rejected = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
      store: authStore,
    );
    final rejectedError = await rejected.unlockWithPin('1234');
    expect(rejectedError, contains('Vault отклонил'));
    expect(rejected.unlocked, isFalse);
    expect(rejected.items, isEmpty);
    expect(rejected.error, contains('Vault отклонил'));
    expect(await rejected.loadCachedCatalog(), isNotNull);
    // Stored token is forgotten on auth rejection.
    expect(secrets.values.containsKey(VaultController.tokenSecretKey), isFalse);
    rejected.dispose();
    await rejected.flushStore();
    await authStore.close();
    hub.dispose();
    profiles.dispose();
  });

  test(
    'VaultController lock/dispose wipe the store and enforce poster limits',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(secrets);
      final hub = await _makeHub(
        MockClient(
          (_) async => http.Response(
            jsonEncode({'error': 'offline'}),
            503,
            headers: _jsonHeaders(),
          ),
        ),
      );
      final spy = _SpyVaultStore();
      final controller = VaultController(
        api: VaultApi(
          client: MockClient((_) async => http.Response('{}', 404)),
        ),
        hub: hub,
        secrets: secrets,
        profiles: profiles,
        store: spy,
      );

      // Small posters persist encrypted; oversized ones stay RAM-only.
      final small = Uint8List.fromList([1, 2, 3, 4, 5]);
      await controller.persistPoster('vault:small', small);
      expect(await controller.loadCachedPoster('vault:small'), small);
      expect(
        await spy.readEntry(VaultController.posterEntryId('vault:small')),
        small,
      );
      final big = Uint8List(VaultController.maxPersistedPosterBytes + 1)
        ..fillRange(0, VaultController.maxPersistedPosterBytes + 1, 7);
      await controller.persistPoster('vault:big', big);
      expect(await controller.loadCachedPoster('vault:big'), isNull);
      expect(
        await spy.readEntry(VaultController.posterEntryId('vault:big')),
        isNull,
      );
      final exact = Uint8List(VaultController.maxPersistedPosterBytes)
        ..fillRange(0, VaultController.maxPersistedPosterBytes, 3);
      await controller.persistPoster('vault:exact', exact);
      expect(await controller.loadCachedPoster('vault:exact'), exact);

      // Catalog round-trip through the encrypted store.
      const items = [
        VaultItem(
          id: 'vault:1',
          mediaType: 'adult',
          category: 'adult',
          title: 'Скрытый',
          provider: 'eporner',
          playUrl: 'https://cdn.example/1.mp4',
          posterUrl: 'https://cdn.example/1.jpg',
          durationSeconds: 600,
          seeders: 5,
        ),
      ];
      await controller.persistCatalog(items);
      final loaded = await controller.loadCachedCatalog();
      expect(loaded, hasLength(1));
      expect(loaded!.single.id, 'vault:1');
      expect(loaded.single.title, 'Скрытый');
      expect(loaded.single.playUrl, 'https://cdn.example/1.mp4');
      expect(loaded.single.durationSeconds, 600);

      // Poster eviction: the oldest entries above 200 are dropped.
      for (var i = 0; i < 205; i++) {
        await controller.persistPoster('p$i', Uint8List.fromList([i & 0xFF]));
      }
      final posters = await spy.readKind(VaultController.posterKind);
      expect(posters, hasLength(VaultController.maxPersistedPosterEntries));
      expect(await controller.loadCachedPoster('p0'), isNull);
      expect(await controller.loadCachedPoster('p4'), isNull);
      expect(await controller.loadCachedPoster('p5'), isNotNull);
      expect(await controller.loadCachedPoster('p204'), isNotNull);
      // Catalog entry is not touched by poster eviction.
      expect(await controller.loadCachedCatalog(), hasLength(1));

      // lock() clears RAM and calls store.wipe().
      controller.unlocked = true;
      controller.items = items;
      final wipesBefore = spy.wipeCalls;
      controller.lock();
      expect(controller.unlocked, isFalse);
      expect(controller.items, isEmpty);
      await controller.flushStore();
      expect(spy.wipeCalls, wipesBefore + 1);
      expect(await spy.readKind(VaultController.posterKind), isEmpty);
      expect(await controller.loadCachedCatalog(), isNull);

      // dispose() also calls store.wipe().
      controller.dispose();
      await controller.flushStore();
      expect(spy.wipeCalls, wipesBefore + 2);
      hub.dispose();
      profiles.dispose();
    },
  );
}
