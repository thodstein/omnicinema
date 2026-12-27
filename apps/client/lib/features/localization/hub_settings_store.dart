import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'localization_api.dart';
import 'localization_models.dart';

/// Persistence contract for Hub connection + localization preferences.
abstract class HubSettingsStore {
  Future<HubSettings> load();
  Future<void> save(HubSettings settings);
}

class SharedPreferencesHubSettingsStore implements HubSettingsStore {
  SharedPreferencesHubSettingsStore({
    required this.preferences,
    FlutterSecureStorage? secureStorage,
  }) : _secureStorage = secureStorage ?? const FlutterSecureStorage();

  final SharedPreferences preferences;
  final FlutterSecureStorage _secureStorage;

  static const String baseUrlKey = 'hub.base_url';
  static const String tokenKey = 'hub.api_token';
  static const String modeKey = 'localization.mode';
  static const String voiceKey = 'localization.voice';
  static const String speedKey = 'localization.speed';

  @override
  Future<HubSettings> load() async {
    var baseUrl =
        preferences.getString(baseUrlKey) ?? HubSettings.defaultBaseUrl;
    baseUrl = normalizeHubBaseUrl(baseUrl);
    if (baseUrl.isEmpty) baseUrl = HubSettings.defaultBaseUrl;
    var token = '';
    try {
      token = await _secureStorage.read(key: tokenKey) ?? '';
    } catch (_) {
      // Secure storage may be unavailable on some desktop targets; in that
      // case the user re-enters the token for the session.
      token = '';
    }
    final mode = LocalizationMode.fromApi(preferences.getString(modeKey));
    final voice = preferences.getString(voiceKey) ?? HubSettings.defaultVoice;
    final speed = (preferences.getDouble(speedKey) ?? 1.0).clamp(0.5, 2.0);
    return HubSettings(
      baseUrl: baseUrl,
      token: token,
      mode: mode,
      voice: voice.trim().isEmpty ? HubSettings.defaultVoice : voice.trim(),
      speed: speed,
    );
  }

  @override
  Future<void> save(HubSettings settings) async {
    await preferences.setString(
      baseUrlKey,
      normalizeHubBaseUrl(settings.baseUrl),
    );
    await preferences.setString(modeKey, settings.mode.apiValue);
    await preferences.setString(voiceKey, settings.voice);
    await preferences.setDouble(speedKey, settings.speed);
    await _secureStorage.write(key: tokenKey, value: settings.token);
  }
}
