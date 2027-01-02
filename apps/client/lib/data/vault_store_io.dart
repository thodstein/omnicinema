import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:cryptography/cryptography.dart';
import 'package:drift/drift.dart';
import 'package:drift/native.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import '../core/secret_store.dart';
import 'vault_database.dart';
import 'vault_store.dart';

/// Encrypted, file-backed [VaultStore] for Mobile/Desktop.
///
/// * Records live in a dedicated SQLite file `vault_separate.db` (never in the
///   main `omnicinema.sqlite` database).
/// * Each record payload is encrypted with AES-256-GCM; the record `id` is
///   bound as additional authenticated data (AAD).
/// * The random 256-bit key is stored only in the OS secure storage via
///   [SecretStore] (`vault.db.key`).
/// * [wipe] deletes the key, all rows and the database file; the next write
///   creates a fresh key.
class EncryptedVaultStore implements VaultStore {
  EncryptedVaultStore({
    required this.secrets,
    Future<Directory> Function()? directoryProvider,
    this.fileName = defaultFileName,
    this.keySecretKey = defaultKeySecretKey,
  }) : _directoryProvider = directoryProvider ?? getApplicationSupportDirectory;

  static const String defaultFileName = 'vault_separate.db';
  static const String defaultKeySecretKey = 'vault.db.key';
  static const int keyLengthBytes = 32;
  static const int _formatVersion = 1;
  static const int _nonceLength = 12;
  static const int _macLength = 16;

  static final AesGcm _algorithm = AesGcm.with256bits();

  final SecretStore secrets;
  final Future<Directory> Function() _directoryProvider;
  final String fileName;
  final String keySecretKey;

  VaultDatabase? _db;
  Future<VaultDatabase>? _opening;
  SecretKey? _cachedKey;

  /// Absolute path of the encrypted Vault database file.
  Future<String> get databasePath async {
    final dir = await _directoryProvider();
    return p.join(dir.path, fileName);
  }

  Future<File> _databaseFile() async {
    final dir = await _directoryProvider();
    await dir.create(recursive: true);
    return File(p.join(dir.path, fileName));
  }

  Future<VaultDatabase> _open() async {
    final existing = _db;
    if (existing != null) return existing;
    final pending = _opening;
    if (pending != null) return pending;
    final future = _openFresh();
    _opening = future;
    try {
      return await future;
    } finally {
      if (identical(_opening, future)) _opening = null;
    }
  }

  Future<VaultDatabase> _openFresh() async {
    final file = await _databaseFile();
    final db = VaultDatabase(NativeDatabase(file));
    _db = db;
    return db;
  }

  Future<SecretKey?> _readKey() async {
    final cached = _cachedKey;
    if (cached != null) return cached;
    final raw = (await secrets.read(keySecretKey))?.trim() ?? '';
    if (raw.isEmpty) return null;
    try {
      final bytes = base64Decode(raw);
      if (bytes.length != keyLengthBytes) return null;
      final key = SecretKey(bytes);
      _cachedKey = key;
      return key;
    } on FormatException {
      // Malformed key material -> treat as missing (fail closed).
      return null;
    }
  }

  Future<SecretKey> _ensureKey() async {
    final existing = await _readKey();
    if (existing != null) return existing;
    final key = await _algorithm.newSecretKey();
    final bytes = await key.extractBytes();
    await secrets.write(keySecretKey, base64Encode(bytes));
    _cachedKey = key;
    return key;
  }

  Uint8List _encodeBlob(SecretBox box) {
    final builder = BytesBuilder(copy: false)
      ..addByte(_formatVersion)
      ..add(box.nonce)
      ..add(box.mac.bytes)
      ..add(box.cipherText);
    return builder.toBytes();
  }

  Future<Uint8List?> _decodeBlob(
    SecretKey key,
    String id,
    Uint8List blob,
  ) async {
    final header = 1 + _nonceLength + _macLength;
    if (blob.length <= header || blob[0] != _formatVersion) return null;
    final nonce = Uint8List.sublistView(blob, 1, 1 + _nonceLength);
    final macBytes = Uint8List.sublistView(
      blob,
      1 + _nonceLength,
      1 + _nonceLength + _macLength,
    );
    final cipherText = Uint8List.sublistView(blob, header);
    try {
      final clear = await _algorithm.decrypt(
        SecretBox(cipherText, nonce: nonce, mac: Mac(macBytes)),
        secretKey: key,
        aad: utf8.encode(id),
      );
      return Uint8List.fromList(clear);
    } catch (_) {
      // Wrong key, tampered blob or corrupt data -> unreadable, fail closed.
      return null;
    }
  }

  @override
  Future<void> putEntry(
    String kind,
    String id,
    Uint8List bytes, {
    int? maxEntriesPerKind,
  }) async {
    final key = await _ensureKey();
    final nonce = _algorithm.newNonce();
    final box = await _algorithm.encrypt(
      bytes,
      secretKey: key,
      nonce: nonce,
      aad: utf8.encode(id),
    );
    final db = await _open();
    await db
        .into(db.vaultEntries)
        .insertOnConflictUpdate(
          VaultEntriesCompanion.insert(
            id: id,
            kind: kind,
            payload: _encodeBlob(box),
            updatedAt: DateTime.now().millisecondsSinceEpoch,
          ),
        );
    if (maxEntriesPerKind != null && maxEntriesPerKind > 0) {
      await _evictOldest(db, kind, maxEntriesPerKind);
    }
  }

  Future<void> _evictOldest(
    VaultDatabase db,
    String kind,
    int maxEntries,
  ) async {
    final countExp = db.vaultEntries.id.count();
    final countRow =
        await (db.selectOnly(db.vaultEntries)
              ..addColumns([countExp])
              ..where(db.vaultEntries.kind.equals(kind)))
            .getSingle();
    final count = countRow.read(countExp) ?? 0;
    if (count <= maxEntries) return;
    final excess = count - maxEntries;
    final rows =
        await (db.select(db.vaultEntries)
              ..where((t) => t.kind.equals(kind))
              ..orderBy([
                (t) => OrderingTerm.asc(t.updatedAt),
                (t) => OrderingTerm.asc(t.id),
              ])
              ..limit(excess))
            .get();
    final ids = rows.map((row) => row.id).toList(growable: false);
    if (ids.isEmpty) return;
    await (db.delete(db.vaultEntries)..where((t) => t.id.isIn(ids))).go();
  }

  @override
  Future<Uint8List?> readEntry(String id) async {
    try {
      final key = await _readKey();
      if (key == null) return null;
      final db = await _open();
      final row = await (db.select(
        db.vaultEntries,
      )..where((t) => t.id.equals(id))).getSingleOrNull();
      if (row == null) return null;
      return await _decodeBlob(key, row.id, row.payload);
    } catch (_) {
      // Storage unavailable or corrupt -> no plaintext leaks, fail closed.
      return null;
    }
  }

  @override
  Future<List<VaultStoredEntry>> readKind(String kind) async {
    try {
      final key = await _readKey();
      if (key == null) return const [];
      final db = await _open();
      final rows =
          await (db.select(db.vaultEntries)
                ..where((t) => t.kind.equals(kind))
                ..orderBy([
                  (t) => OrderingTerm.asc(t.updatedAt),
                  (t) => OrderingTerm.asc(t.id),
                ]))
              .get();
      final out = <VaultStoredEntry>[];
      for (final row in rows) {
        final bytes = await _decodeBlob(key, row.id, row.payload);
        if (bytes == null) continue;
        out.add(
          VaultStoredEntry(
            id: row.id,
            kind: row.kind,
            bytes: bytes,
            updatedAt: row.updatedAt,
          ),
        );
      }
      return out;
    } catch (_) {
      return const [];
    }
  }

  @override
  Future<void> deleteEntry(String id) async {
    try {
      final db = await _open();
      await (db.delete(db.vaultEntries)..where((t) => t.id.equals(id))).go();
    } catch (_) {
      // Best-effort cleanup: unreadable storage has nothing to delete.
    }
  }

  Future<void> _deleteFileQuietly(File file) async {
    try {
      if (await file.exists()) await file.delete();
    } on FileSystemException {
      // A locked leftover file is unreadable without the deleted key and is
      // overwritten/removed on the next wipe.
    }
  }

  @override
  Future<void> wipe() async {
    _cachedKey = null;
    try {
      await secrets.delete(keySecretKey);
    } catch (_) {
      // Continue wiping the database even if secure storage is unavailable.
    }
    final db = _db;
    _db = null;
    if (db != null) {
      try {
        await db.delete(db.vaultEntries).go();
      } catch (_) {
        // Fall through to deleting the file below.
      }
      try {
        await db.close();
      } catch (_) {
        // File deletion below is best-effort on platforms with open handles.
      }
    }
    try {
      final file = await _databaseFile();
      await _deleteFileQuietly(file);
      await _deleteFileQuietly(File('${file.path}-wal'));
      await _deleteFileQuietly(File('${file.path}-shm'));
      await _deleteFileQuietly(File('${file.path}-journal'));
    } catch (_) {
      // Storage directory unavailable (e.g. plugin-less test environment):
      // key deletion above already makes any leftover data unreadable.
    }
  }

  @override
  Future<void> close() async {
    _cachedKey = null;
    final pending = _opening;
    if (pending != null) {
      try {
        await pending;
      } catch (_) {
        // Opening failed; nothing to close.
      }
    }
    final db = _db;
    _db = null;
    if (db != null) {
      await db.close();
    }
  }
}
