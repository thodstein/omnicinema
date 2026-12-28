import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../core/secret_store.dart';

/// Profiles: standard (all content except Vault) and Kids (strict white-list,
/// exit only by PIN). Vault is a hidden contour outside both profiles.
class ProfileController extends ChangeNotifier {
  ProfileController({required this.preferences, required this.secrets});

  static const String activeKey = 'profile.active';
  static const String pinSecretKey = 'profile.pin_hash';
  static const String standardProfile = 'standard';
  static const String kidsProfile = 'kids';

  final SharedPreferences preferences;
  final SecretStore secrets;

  String activeProfile = standardProfile;
  bool pinConfigured = false;
  bool initialized = false;
  String? error;

  bool get isKids => activeProfile == kidsProfile;
  bool get isStandard => activeProfile == standardProfile;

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
    await preferences.setString(activeKey, activeProfile);
    error = null;
    notifyListeners();
    return null;
  }

  void lock() {
    activeProfile = standardProfile;
  }
}
