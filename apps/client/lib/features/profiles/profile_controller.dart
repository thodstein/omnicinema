import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../api/hub_models.dart';
import '../../core/biometric_verifier.dart';
import '../../core/secret_store.dart';

/// Profiles: standard (all content except Vault) and Kids (strict white-list,
/// exit only by PIN). Vault is a hidden contour outside both profiles.
class ProfileController extends ChangeNotifier {
  ProfileController({
    required this.preferences,
    required this.secrets,
    this.biometrics,
  });

  static const String activeKey = 'profile.active';
  static const String pinSecretKey = 'profile.pin_hash';
  static const String standardProfile = 'standard';
  static const String kidsProfile = 'kids';

  final SharedPreferences preferences;
  final SecretStore secrets;

  /// Optional OS biometric verifier (BiometricPrompt/Windows Hello/Face ID).
  final BiometricVerifier? biometrics;

  String activeProfile = standardProfile;
  bool pinConfigured = false;
  bool initialized = false;
  String? error;

  String? _hubScopeToken;
  String? _hubScopeProfile;

  bool get isKids => activeProfile == kidsProfile;
  bool get isStandard => activeProfile == standardProfile;

  /// Cached Hub profile scope token (`X-Omni-Profile`) for [activeProfile].
  String? get hubScopeToken => _hubScopeToken;

  /// Returns a Hub profile scope token for [activeProfile], reusing the cached
  /// one until the profile changes. [issue] performs the Hub call
  /// (`POST /api/v1/profiles/session`); failures return `null` and never throw.
  Future<String?> ensureHubScopeToken({
    required Future<ProfileSession> Function(String profileType) issue,
  }) async {
    final profile = activeProfile;
    final cached = _hubScopeToken;
    if (cached != null && _hubScopeProfile == profile) return cached;
    try {
      final session = await issue(profile);
      final token = session.token.trim();
      if (token.isEmpty) return null;
      // Profile switched while the request was in flight: never cache or use
      // a token issued for a different profile.
      if (activeProfile != profile) return null;
      _hubScopeToken = token;
      _hubScopeProfile = profile;
      return token;
    } catch (_) {
      return null;
    }
  }

  /// Drops the cached Hub profile scope token; the next call asks the Hub.
  void clearHubScopeToken() {
    _hubScopeToken = null;
    _hubScopeProfile = null;
  }

  Future<void> init() async {
    final saved = preferences.getString(activeKey);
    activeProfile = saved == kidsProfile ? kidsProfile : standardProfile;
    // A kids session can never survive without a PIN (defensive recovery).
    final hash = await secrets.read(pinSecretKey);
    pinConfigured = hash != null && hash.trim().isNotEmpty;
    if (activeProfile == kidsProfile && !pinConfigured) {
      activeProfile = standardProfile;
      await preferences.setString(activeKey, activeProfile);
    }
    clearHubScopeToken();
    initialized = true;
    notifyListeners();
  }

  static String _hashPin(String pin, String salt) {
    return '$salt:${sha256.convert(utf8.encode('$salt:$pin'))}';
  }

  static bool _isValidPin(String pin) => RegExp(r'^\d{4,6}$').hasMatch(pin);

  Future<String?> _persistPin(String pin) async {
    if (!_isValidPin(pin)) {
      return 'PIN должен состоять из 4–6 цифр';
    }
    final random = Random.secure();
    final saltBytes = List<int>.generate(16, (_) => random.nextInt(256));
    final salt = base64UrlEncode(saltBytes);
    await secrets.write(pinSecretKey, _hashPin(pin, salt));
    pinConfigured = true;
    return null;
  }

  /// Sets or changes the profile PIN. When a PIN already exists, [currentPin]
  /// must match it.
  Future<String?> setPin({
    required String pin,
    required String confirm,
    String currentPin = '',
  }) async {
    if (pin != confirm) {
      return 'PIN и подтверждение не совпадают';
    }
    if (pinConfigured) {
      if (currentPin.isEmpty || !await verifyPin(currentPin)) {
        return 'Текущий PIN введён неверно';
      }
    }
    final error = await _persistPin(pin);
    if (error != null) return error;
    this.error = null;
    notifyListeners();
    return null;
  }

  Future<bool> verifyPin(String pin) async {
    final stored = await secrets.read(pinSecretKey);
    if (stored == null || !stored.contains(':')) return false;
    final split = stored.indexOf(':');
    final salt = stored.substring(0, split);
    final expected = stored.substring(split + 1);
    final actual = sha256.convert(utf8.encode('$salt:$pin')).toString();
    return actual == expected;
  }

  /// Enters the Kids profile. Requires a configured PIN (set one first via
  /// [setPin]) so the child cannot leave the profile freely.
  Future<String?> enterKids() async {
    if (!pinConfigured) {
      return 'Сначала задайте PIN — без него детский профиль нельзя будет закрыть';
    }
    activeProfile = kidsProfile;
    clearHubScopeToken();
    await preferences.setString(activeKey, activeProfile);
    error = null;
    notifyListeners();
    return null;
  }

  /// Exits Kids into the standard profile only with the correct PIN.
  Future<String?> exitKidsWithPin(String pin) async {
    if (!isKids) return null;
    if (!pinConfigured) return 'PIN не настроен';
    final ok = await verifyPin(pin);
    if (!ok) return 'Неверный PIN';
    activeProfile = standardProfile;
    clearHubScopeToken();
    await preferences.setString(activeKey, activeProfile);
    error = null;
    notifyListeners();
    return null;
  }

  /// Whether OS biometric authentication is available on this device.
  Future<bool> isBiometricsAvailable() async {
    final verifier = biometrics;
    if (verifier == null || !pinConfigured) return false;
    try {
      return await verifier.isAvailable();
    } catch (_) {
      return false;
    }
  }

  /// Runs OS biometric verification. PIN always remains the fallback.
  Future<bool> authenticateWithBiometrics(String reason) async {
    final verifier = biometrics;
    if (verifier == null || !pinConfigured) return false;
    try {
      return await verifier.authenticate(reason: reason);
    } catch (_) {
      return false;
    }
  }

  /// Exits Kids via OS biometrics (or device credential) with PIN fallback.
  Future<String?> exitKidsWithBiometric() async {
    if (!isKids) return null;
    if (!pinConfigured) return 'PIN не настроен';
    final ok = await authenticateWithBiometrics(
      'Подтвердите выход из детского профиля',
    );
    if (!ok) return 'Биометрическая аутентификация не пройдена';
    activeProfile = standardProfile;
    clearHubScopeToken();
    await preferences.setString(activeKey, activeProfile);
    error = null;
    notifyListeners();
    return null;
  }

  void lock() {
    activeProfile = standardProfile;
    clearHubScopeToken();
  }
}
