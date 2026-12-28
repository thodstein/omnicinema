import 'package:local_auth/local_auth.dart';

/// Platform boundary for biometric/OS authentication (Android BiometricPrompt,
/// Windows Hello, iOS Face ID/Touch ID). Never stores or reads biometric data —
/// the OS performs verification and only returns a boolean result.
abstract class BiometricVerifier {
  Future<bool> isAvailable();
  Future<bool> authenticate({required String reason});
}

class LocalAuthBiometricVerifier implements BiometricVerifier {
  LocalAuthBiometricVerifier({LocalAuthentication? auth})
    : _auth = auth ?? LocalAuthentication();

  final LocalAuthentication _auth;

  @override
  Future<bool> isAvailable() async {
    try {
      final supported = await _auth.isDeviceSupported();
      if (!supported) return false;
      final canCheck = await _auth.canCheckBiometrics;
      if (!canCheck) return false;
      final types = await _auth.getAvailableBiometrics();
      return types.isNotEmpty;
    } catch (_) {
      return false;
    }
  }

  @override
  Future<bool> authenticate({required String reason}) async {
    try {
      return await _auth.authenticate(
        localizedReason: reason,
        persistAcrossBackgrounding: true,
      );
    } catch (_) {
      return false;
    }
  }
}

/// Disabled verifier for platforms/tests without biometrics.
class UnsupportedBiometricVerifier implements BiometricVerifier {
  const UnsupportedBiometricVerifier();

  @override
  Future<bool> isAvailable() async => false;

  @override
  Future<bool> authenticate({required String reason}) async => false;
}
