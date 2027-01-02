import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:drift/drift.dart' show Value, driftRuntimeOptions;
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/data/vault_database.dart';
import 'package:omnicinema/data/vault_store.dart';
import 'package:omnicinema/data/vault_store_io.dart';
import 'package:path/path.dart' as p;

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

Uint8List _bytesOf(String text) => Uint8List.fromList(utf8.encode(text));

Future<Directory> _tempDir(String prefix) async {
  final dir = await Directory.systemTemp.createTemp(prefix);
  addTearDown(() async {
    if (await dir.exists()) await dir.delete(recursive: true);
  });
  return dir;
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('EncryptedVaultStore', () {
    test('persists AES-GCM encrypted entries in vault_separate.db across instances', () async {
      final dir = await _tempDir('omni_vault_store_');
      final secrets = MemorySecretStore();
      EncryptedVaultStore makeStore() => EncryptedVaultStore(
        secrets: secrets,
        directoryProvider: () async => dir,
      );

      final store = makeStore();
      final payload = _bytesOf('Скрытый фильм vault:1 https://cdn/vault/1');
      await store.putEntry('catalog', 'catalog:default', payload);

      final file = File(p.join(dir.path, EncryptedVaultStore.defaultFileName));
      expect(p.basename(file.path), 'vault_separate.db');
      expect(file.existsSync(), isTrue);
      final raw = await file.readAsBytes();
      expect(raw, isNotEmpty);
      // Plaintext markers never hit the encrypted file.
      expect(_containsBytes(raw, utf8.encode('Скрытый фильм')), isFalse);
      expect(_containsBytes(raw, utf8.encode('vault:1')), isFalse);

      // Key: random 32 bytes stored base64-encoded in the secret store only.
      final storedKey = secrets.values[EncryptedVaultStore.defaultKeySecretKey];
      expect(storedKey, isNotNull);
      final keyBytes = base64Decode(storedKey!);
      expect(keyBytes, hasLength(EncryptedVaultStore.keyLengthBytes));
      expect(storedKey, isNot(contains('vault:1')));

      await store.close();

      // A fresh instance with the same key reads the same entries.
      final second = makeStore();
      expect(await second.readEntry('catalog:default'), payload);
      final entries = await second.readKind('catalog');
      expect(entries, hasLength(1));
      expect(entries.single.id, 'catalog:default');
      expect(entries.single.kind, 'catalog');
      expect(entries.single.bytes, payload);
      expect(await second.readKind('poster'), isEmpty);

      // Wrong key fails closed: unreadable -> null, no crash.
      final wrongKey = base64Encode(
        List<int>.generate(32, (i) => (i * 11 + 5) & 0xFF),
      );
      expect(wrongKey, isNot(storedKey));
      await secrets.write(EncryptedVaultStore.defaultKeySecretKey, wrongKey);
      final third = makeStore();
      expect(await third.readEntry('catalog:default'), isNull);
      expect(await third.readKind('catalog'), isEmpty);

      // Missing key fails closed as well.
      await secrets.delete(EncryptedVaultStore.defaultKeySecretKey);
      final fourth = makeStore();
      expect(await fourth.readEntry('catalog:default'), isNull);
      expect(await fourth.readKind('catalog'), isEmpty);

      await second.close();
      await third.close();
      await fourth.close();
    });

    test('binds entry id as AAD and rejects tampered ciphertext', () async {
      final dir = await _tempDir('omni_vault_aad_');
      final secrets = MemorySecretStore();
      EncryptedVaultStore makeStore() => EncryptedVaultStore(
        secrets: secrets,
        directoryProvider: () async => dir,
      );
      final store = makeStore();
      final payloadA = Uint8List.fromList(List<int>.generate(32, (i) => i));
      final payloadB = Uint8List.fromList(
        List<int>.generate(32, (i) => 255 - i),
      );
      await store.putEntry('catalog', 'entry-a', payloadA);
      await store.putEntry('catalog', 'entry-b', payloadB);
      await store.close();

      final file = File(p.join(dir.path, EncryptedVaultStore.defaultFileName));
      final db = VaultDatabase(NativeDatabase(file));
      final rows = await db.select(db.vaultEntries).get();
      final rowA = rows.firstWhere((row) => row.id == 'entry-a');
      final rowB = rows.firstWhere((row) => row.id == 'entry-b');
      expect(rowA.payload, isNot(rowB.payload));

      // Move entry-a's ciphertext under entry-b's id: AAD mismatch must fail.
      await (db.update(db.vaultEntries)..where((t) => t.id.equals('entry-b')))
          .write(VaultEntriesCompanion(payload: Value(rowA.payload)));
      // Flip one ciphertext byte of entry-a.
      final corrupted = Uint8List.fromList(rowA.payload);
      corrupted[corrupted.length - 1] ^= 0xFF;
      await (db.update(db.vaultEntries)..where((t) => t.id.equals('entry-a')))
          .write(VaultEntriesCompanion(payload: Value(corrupted)));
      await db.close();

      final reopened = makeStore();
      expect(await reopened.readEntry('entry-a'), isNull);
      expect(await reopened.readEntry('entry-b'), isNull);
      expect(await reopened.readKind('catalog'), isEmpty);
      await reopened.close();
    });

    test('wipe deletes file and key; next write creates a fresh key', () async {
      final dir = await _tempDir('omni_vault_wipe_');
      final secrets = MemorySecretStore();
      EncryptedVaultStore makeStore() => EncryptedVaultStore(
        secrets: secrets,
        directoryProvider: () async => dir,
      );
      final file = File(p.join(dir.path, EncryptedVaultStore.defaultFileName));

      final store = makeStore();
      await store.putEntry('catalog', 'catalog:default', _bytesOf('old'));
      final oldKey = secrets.values[EncryptedVaultStore.defaultKeySecretKey];
      expect(oldKey, isNotNull);
      expect(file.existsSync(), isTrue);

      await store.wipe();
      expect(file.existsSync(), isFalse);
      expect(
        secrets.values.containsKey(EncryptedVaultStore.defaultKeySecretKey),
        isFalse,
      );
      expect(await store.readEntry('catalog:default'), isNull);
      expect(await store.readKind('catalog'), isEmpty);

      // Wiping an already empty store is a no-op and never throws.
      await store.wipe();

      // Next write creates a fresh key and an empty-then-filled database.
      await store.putEntry('catalog', 'catalog:default', _bytesOf('new'));
      final newKey = secrets.values[EncryptedVaultStore.defaultKeySecretKey];
      expect(newKey, isNotNull);
      expect(newKey, isNot(oldKey));
      expect(await store.readEntry('catalog:default'), _bytesOf('new'));
      expect(await store.readEntry('old-id'), isNull);
      expect(file.existsSync(), isTrue);
      await store.close();

      // A separate instance sees only the fresh database.
      final reopened = makeStore();
      expect(await reopened.readEntry('catalog:default'), _bytesOf('new'));
      await reopened.close();
    });

    test(
      'evicts oldest entries beyond maxEntriesPerKind (200 posters)',
      () async {
        final dir = await _tempDir('omni_vault_evict_');
        final secrets = MemorySecretStore();
        final store = EncryptedVaultStore(
          secrets: secrets,
          directoryProvider: () async => dir,
        );
        await store.putEntry('catalog', 'catalog:default', _bytesOf('keep'));
        for (var i = 0; i < 202; i++) {
          final id = 'poster:p${i.toString().padLeft(3, '0')}';
          await store.putEntry(
            'poster',
            id,
            Uint8List.fromList([i & 0xFF, 1, 2, 3]),
            maxEntriesPerKind: 200,
          );
        }
        final posters = await store.readKind('poster');
        expect(posters, hasLength(200));
        expect(posters.first.id, 'poster:p002');
        expect(posters.last.id, 'poster:p201');
        // Other kinds are untouched.
        expect(await store.readEntry('catalog:default'), _bytesOf('keep'));
        await store.close();
      },
    );
  });

  group('MemoryVaultStore', () {
    test('keeps data in RAM, supports eviction and wipe', () async {
      final store = MemoryVaultStore();
      await store.putEntry('catalog', 'catalog:default', _bytesOf('RAM'));
      expect(await store.readEntry('catalog:default'), _bytesOf('RAM'));
      expect(await store.readEntry('missing'), isNull);

      for (var i = 0; i < 5; i++) {
        await store.putEntry(
          'poster',
          'poster:p$i',
          Uint8List.fromList([i]),
          maxEntriesPerKind: 3,
        );
      }
      final posters = await store.readKind('poster');
      expect(posters.map((e) => e.id).toList(), [
        'poster:p2',
        'poster:p3',
        'poster:p4',
      ]);
      expect(store.entryCount, 4);

      await store.deleteEntry('poster:p3');
      expect(await store.readEntry('poster:p3'), isNull);

      await store.wipe();
      expect(await store.readEntry('catalog:default'), isNull);
      expect(await store.readKind('poster'), isEmpty);
      expect(store.entryCount, 0);

      // No persistence across instances (Web/RAM-only semantics).
      await store.putEntry('catalog', 'catalog:default', _bytesOf('again'));
      final other = MemoryVaultStore();
      expect(await other.readEntry('catalog:default'), isNull);
      await store.close();
      await other.close();
    });
  });
}
