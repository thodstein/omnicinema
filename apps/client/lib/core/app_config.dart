import 'package:flutter/foundation.dart';

/// Static build-time configuration of the OmniCinema client.
class AppConfig {
  AppConfig._();

  static const String repoOwner = 'thodstein';
  static const String repoName = 'omnicinema';
  static const String updatesBranch = 'updates';
  static const String manifestFileName = 'omnicinema_update.json';

  /// Build variant: `mobile` (default) or `tv` (Android TV / Leanback build).
  static const String variant = String.fromEnvironment(
    'OMNI_VARIANT',
    defaultValue: 'mobile',
  );

  /// Optional comma-separated override of update manifest URLs.
  static const String manifestUrlsOverride = String.fromEnvironment(
    'OMNI_UPDATE_MANIFEST_URLS',
    defaultValue: '',
  );

  /// Optional comma-separated override of asset mirror templates (`{url}` placeholder).
  static const String mirrorTemplatesOverride = String.fromEnvironment(
    'OMNI_UPDATE_MIRROR_TEMPLATES',
    defaultValue: '',
  );

  static bool get isTvVariant => variant == 'tv';

  /// Ed25519 public keys (`key_id:base64` pairs, 32-byte raw keys) used to
  /// verify `signature` of omnicinema_update.json. Override at build time with
  /// `--dart-define=OMNI_UPDATE_PUBLIC_KEYS=key_id:base64,...`.
  static const String updateSigningPublicKeysRaw = String.fromEnvironment(
    'OMNI_UPDATE_PUBLIC_KEYS',
    defaultValue: 'omnicinema-1:gLnnFeSHlAclwmW7K8lQQsFl0DU9IxZ2hWy8xOrNLos=',
  );

  /// Unsigned/tampered manifests are rejected by default.
  static const bool updateSignatureRequired = bool.fromEnvironment(
    'OMNI_UPDATE_REQUIRE_SIGNATURE',
    defaultValue: true,
  );

  static Map<String, String> get updateSigningPublicKeys {
    final result = <String, String>{};
    for (final entry in updateSigningPublicKeysRaw.split(',')) {
      final trimmed = entry.trim();
      final split = trimmed.indexOf(':');
      if (split <= 0 || split == trimmed.length - 1) continue;
      final id = trimmed.substring(0, split).trim();
      final key = trimmed.substring(split + 1).trim();
      if (id.isNotEmpty && key.isNotEmpty) result[id] = key;
    }
    return result;
  }

  static String get repoUrl => 'https://github.com/$repoOwner/$repoName';

  static String get releasesUrl => '$repoUrl/releases';

  /// Update manifest sources ordered from the most VPN-friendly mirror to GitHub itself.
  static List<String> get manifestUrls {
    final override = _splitList(manifestUrlsOverride);
    if (override.isNotEmpty) return override;
    return [
      // jsDelivr CDN mirrors the `updates` branch and usually works without VPN.
      'https://cdn.jsdelivr.net/gh/$repoOwner/$repoName@$updatesBranch/$manifestFileName',
      'https://raw.githubusercontent.com/$repoOwner/$repoName/$updatesBranch/$manifestFileName',
      '$repoUrl/releases/download/auto-latest/$manifestFileName',
      '$repoUrl/releases/latest/download/$manifestFileName',
    ];
  }

  /// Templates for asset download mirrors. `{url}` is replaced with the primary
  /// GitHub release URL.
  static List<String> get mirrorTemplates {
    final override = _splitList(mirrorTemplatesOverride);
    if (override.isNotEmpty) return override;
    return const [
      'https://gh-proxy.com/{url}',
      'https://ghproxy.net/{url}',
      'https://ghfast.top/{url}',
    ];
  }

  /// Asset key in omnicinema_update.json for the current platform.
  static String get platformAssetKey {
    if (kIsWeb) return 'web';
    if (defaultTargetPlatform == TargetPlatform.android) {
      return isTvVariant ? 'android_tv' : 'android';
    }
    if (defaultTargetPlatform == TargetPlatform.windows) return 'windows';
    if (defaultTargetPlatform == TargetPlatform.linux) return 'linux';
    if (defaultTargetPlatform == TargetPlatform.macOS) return 'macos';
    return 'android';
  }

  static String get platformLabel {
    if (kIsWeb) return 'Веб / PWA';
    if (defaultTargetPlatform == TargetPlatform.android) {
      return isTvVariant ? 'Android TV' : 'Android';
    }
    if (defaultTargetPlatform == TargetPlatform.windows) return 'Windows';
    if (defaultTargetPlatform == TargetPlatform.linux) return 'Linux';
    if (defaultTargetPlatform == TargetPlatform.macOS) return 'macOS';
    return 'Неизвестная платформа';
  }

  static List<String> _splitList(String raw) {
    return raw
        .split(',')
        .map((item) => item.trim())
        .where((item) => item.isNotEmpty)
        .toList(growable: false);
  }
}
