import 'dart:convert';

/// Static, offline analysis of a sing-box JSON profile for common privacy
/// issues (DNS leaks) and platform-specific mode limitations.
List<String> analyzeSingBoxConfig(String rawJson, {String platform = ''}) {
  final Object? decoded;
  try {
    decoded = jsonDecode(rawJson);
  } catch (_) {
    return const [];
  }
  if (decoded is! Map<String, dynamic>) return const [];
  final warnings = <String>[];

  final dns = decoded['dns'];
  final servers = dns is Map<String, dynamic> ? dns['servers'] : null;
  if (servers is! List || servers.isEmpty) {
    warnings.add(
      'DNS не настроен в профиле: возможна утечка DNS-запросов. Добавьте '
      'DNS-over-TLS/HTTPS (tls:// или https://) или fakeip в раздел dns.',
    );
  } else {
    final plain = <String>[];
    for (final server in servers) {
      String? address;
      String type = '';
      if (server is String) {
        address = server.trim();
      } else if (server is Map) {
        type = (server['type'] ?? '').toString().trim().toLowerCase();
        final raw =
            (server['address'] ?? server['server'] ?? server['tag'] ?? '')
                .toString()
                .trim();
        address = raw;
      }
      if (address == null || address.isEmpty) continue;
      final lower = address.toLowerCase();
      final encrypted =
          lower.startsWith('tls://') ||
          lower.startsWith('https://') ||
          lower.startsWith('h3://') ||
          lower.startsWith('quic://') ||
          const {'tls', 'https', 'quic', 'h3', 'http3'}.contains(type);
      final safeLocal =
          lower == 'local' ||
          lower == 'fakeip' ||
          lower.startsWith('fakeip') ||
          type == 'local' ||
          type == 'fakeip';
      if (!encrypted && !safeLocal) {
        plain.add(address);
      }
    }
    if (plain.isNotEmpty) {
      final listed = plain.take(3).join(', ');
      warnings.add(
        'DNS без шифрования ($listed): запросы могут утекать провайдеру. '
        'Используйте tls:// или https:// DNS в профиле sing-box.',
      );
    }
  }

  final normalizedPlatform = platform.trim().toLowerCase();
  if (normalizedPlatform == 'windows' || normalizedPlatform == 'linux') {
    warnings.add(
      'Режим sidecar + системный прокси: приложения, игнорирующие системный '
      'прокси (игры, консоль, часть приложений), идут мимо VPN.',
    );
  }
  return warnings;
}
