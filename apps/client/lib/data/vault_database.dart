import 'package:drift/drift.dart';

part 'vault_database.g.dart';

/// One encrypted record of the hidden 18+ Vault database.
///
/// `payload` is an opaque AEAD blob (`version | nonce | mac | ciphertext`):
/// plaintext Vault content, poster bytes and titles are never stored in the
/// main `omnicinema.sqlite` database, SharedPreferences or PocketBase.
@DataClassName('VaultEntryRow')
class VaultEntries extends Table {
  TextColumn get id => text()();
  TextColumn get kind => text()();

  /// AEAD ciphertext with nonce and authentication tag (AES-256-GCM).
  BlobColumn get payload => blob()();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {id};
}

/// Separate Drift database for the Vault contour (`vault_separate.db`).
///
/// The file lives in the application support directory next to — and never
/// inside — the main `omnicinema.sqlite` database. The encryption key is kept
/// in the OS secure storage; wiping the Vault drops both the key and the file.
@DriftDatabase(tables: [VaultEntries])
class VaultDatabase extends _$VaultDatabase {
  VaultDatabase(super.e);

  @override
  int get schemaVersion => 1;

  @override
  MigrationStrategy get migration => MigrationStrategy(
    onCreate: (m) async {
      await m.createAll();
    },
  );
}
