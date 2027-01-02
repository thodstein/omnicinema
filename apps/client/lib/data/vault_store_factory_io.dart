import '../core/secret_store.dart';
import 'vault_store.dart';
import 'vault_store_io.dart';

/// IO platforms keep Vault records in the encrypted `vault_separate.db` file.
VaultStore createDefaultVaultStore({required SecretStore secrets}) =>
    EncryptedVaultStore(secrets: secrets);
