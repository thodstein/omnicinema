import 'dart:convert';

import 'package:cryptography/cryptography.dart';

import 'update_manifest.dart';

export 'update_canonical.dart';

/// Verifies Ed25519 signatures of update manifests.
class UpdateSignatureVerifier {
  UpdateSignatureVerifier({required this.publicKeys});

  final Map<String, String> publicKeys;

  /// Returns null when the manifest is authentic, otherwise a Russian error.
  Future<String?> verify({
    required UpdateManifest manifest,
    required bool requireSignature,
  }) async {
    final signature = manifest.signature;
    if (signature == null) {
      return requireSignature
          ? 'манифест обновления не подписан (нужна Ed25519-подпись)'
          : null;
    }
    if (signature.algorithm.toLowerCase() != 'ed25519') {
      return 'неподдерживаемый алгоритм подписи манифеста: '
          '${signature.algorithm}';
    }
    final encodedKey = publicKeys[signature.keyId];
    if (encodedKey == null || encodedKey.trim().isEmpty) {
      return 'неизвестный ключ подписи манифеста: ${signature.keyId}';
    }
    final List<int> keyBytes;
    final List<int> signatureBytes;
    try {
      keyBytes = base64Decode(encodedKey.trim());
      signatureBytes = base64Decode(signature.value.trim());
      if (keyBytes.length != 32 || signatureBytes.length != 64) {
        return 'подпись манифеста обновления недействительна';
      }
    } catch (_) {
      return 'подпись манифеста обновления недействительна';
    }
    try {
      final publicKey = SimplePublicKey(keyBytes, type: KeyPairType.ed25519);
      final ok = await Ed25519().verify(
        utf8.encode(manifest.signingPayload),
        signature: Signature(signatureBytes, publicKey: publicKey),
      );
      return ok
          ? null
          : 'подпись манифеста обновления недействительна (SHA/ключ/канал)';
    } catch (_) {
      return 'подпись манифеста обновления недействительна';
    }
  }
}
