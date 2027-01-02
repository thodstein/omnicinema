import '../core/secret_store.dart';
import 'vault_store.dart';

/// Web has no persistent Vault database: content stays in RAM only.
VaultStore createDefaultVaultStore({required SecretStore secrets}) =>
    MemoryVaultStore();
