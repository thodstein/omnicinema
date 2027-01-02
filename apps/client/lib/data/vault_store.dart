import 'dart:typed_data';

/// Decrypted Vault record returned by [VaultStore.readKind].
class VaultStoredEntry {
  const VaultStoredEntry({
    required this.id,
    required this.kind,
    required this.bytes,
    required this.updatedAt,
  });

  final String id;
  final String kind;
  final Uint8List bytes;
  final int updatedAt;
}

/// Storage contract for the hidden 18+ Vault contour.
///
/// Implementations must never expose Vault content to the main Drift database,
/// SharedPreferences or PocketBase. `EncryptedVaultStore` (IO) keeps an
/// AES-256-GCM encrypted file `vault_separate.db`; `MemoryVaultStore` keeps
/// records in RAM only (Web and tests).
abstract class VaultStore {
  /// Stores [bytes] under [kind]/[id]. When [maxEntriesPerKind] is set, the
  /// oldest records of that kind (by `updatedAt`, then `id`) are evicted.
  Future<void> putEntry(
    String kind,
    String id,
    Uint8List bytes, {
    int? maxEntriesPerKind,
  });

  /// Decrypted bytes for [id], or `null` when missing, wiped or unreadable
  /// (wrong key, tampered payload). Never throws on decryption failures.
  Future<Uint8List?> readEntry(String id);

  /// All readable records of [kind] ordered oldest first.
  Future<List<VaultStoredEntry>> readKind(String kind);

  Future<void> deleteEntry(String id);

  /// Drops every record and the encryption key; the next write starts from a
  /// fresh key and an empty database.
  Future<void> wipe();

  /// Releases open resources without deleting stored data.
  Future<void> close();
}

/// RAM-only [VaultStore] for Web and tests. Nothing is written to disk.
class MemoryVaultStore implements VaultStore {
  final Map<String, VaultStoredEntry> _entries = <String, VaultStoredEntry>{};
  int _clock = 0;

  /// Number of records currently held in memory.
  int get entryCount => _entries.length;

  @override
  Future<void> putEntry(
    String kind,
    String id,
    Uint8List bytes, {
    int? maxEntriesPerKind,
  }) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    // Keep a monotonic component so rapid inserts retain insertion order.
    final stamp = now * 1000 + (_clock++ % 1000);
    _entries[id] = VaultStoredEntry(
      id: id,
      kind: kind,
      bytes: Uint8List.fromList(bytes),
      updatedAt: stamp,
    );
    if (maxEntriesPerKind != null && maxEntriesPerKind > 0) {
      final ofKind = _entries.values.where((e) => e.kind == kind).toList()
        ..sort(_compareEntries);
      if (ofKind.length > maxEntriesPerKind) {
        for (final entry in ofKind.take(ofKind.length - maxEntriesPerKind)) {
          _entries.remove(entry.id);
        }
      }
    }
  }

  static int _compareEntries(VaultStoredEntry a, VaultStoredEntry b) {
    final byTime = a.updatedAt.compareTo(b.updatedAt);
    if (byTime != 0) return byTime;
    return a.id.compareTo(b.id);
  }

  @override
  Future<Uint8List?> readEntry(String id) async {
    final entry = _entries[id];
    return entry == null ? null : Uint8List.fromList(entry.bytes);
  }

  @override
  Future<List<VaultStoredEntry>> readKind(String kind) async {
    final list = _entries.values.where((e) => e.kind == kind).toList()
      ..sort(_compareEntries);
    return list
        .map(
          (e) => VaultStoredEntry(
            id: e.id,
            kind: e.kind,
            bytes: Uint8List.fromList(e.bytes),
            updatedAt: e.updatedAt,
          ),
        )
        .toList(growable: false);
  }

  @override
  Future<void> deleteEntry(String id) async {
    _entries.remove(id);
  }

  @override
  Future<void> wipe() async {
    _entries.clear();
  }

  @override
  Future<void> close() async {
    // Nothing to release: RAM-only storage.
  }
}
