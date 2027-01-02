import 'dart:convert';

/// High-level state of the built-in VPN subsystem.
enum VpnState {
  unsupported,
  notConfigured,
  disconnected,
  connecting,
  connected,

  /// Kill-switch is active: the tunnel dropped (revoked/error) and all traffic
  /// is blocked by a black-hole VPN interface until the user reconnects or
  /// explicitly disconnects.
  blocked,
  error,
}

/// User-facing explanation of the [VpnState.blocked] state (Android
/// kill-switch). Shown in the VPN card and used as the fallback status text.
const String vpnKillSwitchBlockedMessage =
    'VPN отключён — сеть заблокирована до переподключения';

/// Capabilities reported by the platform channel.
class VpnCapabilities {
  const VpnCapabilities({
    required this.supported,
    required this.engineReady,
    required this.platform,
    this.engine = '',
    this.engineVersion = '',
    this.reason = '',
  });

  const VpnCapabilities.unsupported({
    this.platform = 'unknown',
    this.engine = '',
    this.engineVersion = '',
    this.reason = '',
  }) : supported = false,
       engineReady = false;

  final bool supported;

  /// True when the native sing-box engine is bundled and wired into VpnService.
  final bool engineReady;
  final String platform;

  /// Human-readable engine name and version, e.g. the sing-box libbox build
  /// ported from the NahemVPN (RoadShield) project.
  final String engine;
  final String engineVersion;
  final String reason;

  factory VpnCapabilities.fromMap(Map<Object?, Object?> map) {
    return VpnCapabilities(
      supported: map['supported'] == true,
      engineReady: map['engineReady'] == true,
      platform: (map['platform'] ?? 'unknown').toString(),
      engine: (map['engine'] ?? '').toString(),
      engineVersion: (map['engineVersion'] ?? '').toString(),
      reason: (map['reason'] ?? '').toString(),
    );
  }
}

/// Parsed sing-box JSON profile (the native engine is sing-box libbox).
class VpnConfig {
  const VpnConfig({
    required this.name,
    required this.rawJson,
    required this.outboundTags,
  });

  final String name;
  final String rawJson;
  final List<String> outboundTags;

  /// Safe summary for the UI: never exposes keys, UUIDs or passwords.
  String get summary {
    final tags = outboundTags.isEmpty ? '—' : outboundTags.join(', ');
    return 'Профиль «$name» · outbounds: $tags';
  }
}

/// Validates a sing-box JSON configuration before it is handed to libbox.
class SingBoxConfigParser {
  SingBoxConfigParser._();

  static VpnConfig parse(String text, {String name = 'sing-box'}) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) {
      throw const FormatException('Пустая конфигурация');
    }
    final Object? decoded;
    try {
      decoded = jsonDecode(trimmed);
    } on FormatException {
      throw const FormatException('Конфигурация не является валидным JSON');
    }
    if (decoded is! Map<String, dynamic>) {
      throw const FormatException(
        'Корень конфигурации должен быть JSON-объектом',
      );
    }
    final outbounds = decoded['outbounds'];
    if (outbounds is! List || outbounds.isEmpty) {
      throw const FormatException(
        'В конфигурации нет непустого массива «outbounds»',
      );
    }
    final inbounds = decoded['inbounds'];
    if (inbounds != null && inbounds is! List) {
      throw const FormatException('Поле «inbounds» должно быть массивом');
    }
    final tags = <String>[];
    for (final item in outbounds) {
      if (item is Map && item['tag'] is String) {
        final tag = (item['tag'] as String).trim();
        if (tag.isNotEmpty && !tags.contains(tag)) tags.add(tag);
      }
    }
    return VpnConfig(name: name, rawJson: trimmed, outboundTags: tags);
  }
}
