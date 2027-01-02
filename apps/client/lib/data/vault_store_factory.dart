import '../core/secret_store.dart';
import 'vault_store.dart';
import 'vault_store_factory_io.dart'
    if (dart.library.js_interop) 'vault_store_factory_web.dart'
    as impl;

/// Creates the platform Vault store: encrypted `vault_separate.db` on
/// Mobile/Desktop (IO) and RAM-only [MemoryVaultStore] on Web.
VaultStore createDefaultVaultStore({required SecretStore secrets}) =>
    impl.createDefaultVaultStore(secrets: secrets);
