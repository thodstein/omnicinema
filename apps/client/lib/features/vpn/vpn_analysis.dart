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
  final hasHijackDns = _hasHijackDns(decoded);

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
      if (server is String) {
        final address = server.trim();
        if (address.isEmpty) continue;
        final lower = address.toLowerCase();
        if (!_isEncryptedAddress(lower) && !_isSafeLocalAddress(lower)) {
          plain.add(address);
        }
        continue;
      }
      if (server is! Map) continue;
      final type = (server['type'] ?? '').toString().trim().toLowerCase();
      final rawAddress = (server['address'] ?? server['server'] ?? '')
          .toString()
          .trim();
      if (type.isNotEmpty) {
        // Typed sing-box 1.15 DNS server: {"type":"https","server":"..."}.
        if (_isEncryptedType(type) || _isSafeLocalType(type)) continue;
        if (type == 'udp' || type == 'tcp') {
          // With route hijack-dns, sing-box owns DNS resolution and only the
          // generated profile's bootstrap/direct resolvers are expected.
          if (hasHijackDns && _isTrustedBootstrapServer(server, rawAddress)) {
            continue;
          }
          final label = rawAddress.isNotEmpty
              ? rawAddress
              : (server['tag'] ?? '').toString().trim();
          if (label.isNotEmpty) plain.add(label);
          continue;
        }
        // Unknown typed server: fall back to address heuristics.
        if (rawAddress.isEmpty) continue;
        final lower = rawAddress.toLowerCase();
        if (!_isEncryptedAddress(lower) && !_isSafeLocalAddress(lower)) {
          plain.add(rawAddress);
        }
        continue;
      }
      // Legacy string-style address inside an object.
      final address = rawAddress.isNotEmpty
          ? rawAddress
          : (server['tag'] ?? '').toString().trim();
      if (address.isEmpty) continue;
      final lower = address.toLowerCase();
      final encrypted = _isEncryptedAddress(lower);
      final safeLocal = _isSafeLocalAddress(lower);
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

bool _isTrustedBootstrapServer(Map server, String rawAddress) {
  final tag = (server['tag'] ?? '').toString().trim().toLowerCase();
  if (tag != 'dns-direct' && tag != 'dns-bootstrap') return false;
  final address = rawAddress.trim().toLowerCase();
  return const {
    '77.88.8.8',
    '77.88.8.1',
    '1.1.1.1',
    '8.8.8.8',
  }.contains(address);
}

bool _hasHijackDns(Map<String, dynamic> root) {
  final route = root['route'];
  if (route is! Map) return false;
  final rules = route['rules'];
  if (rules is! List) return false;
  for (final rule in rules) {
    if (rule is! Map) continue;
    final protocol = (rule['protocol'] ?? '').toString().trim().toLowerCase();
    final action = (rule['action'] ?? '').toString().trim().toLowerCase();
    if (protocol == 'dns' && action == 'hijack-dns') return true;
  }
  return false;
}

bool _isEncryptedAddress(String lower) {
  return lower.startsWith('tls://') ||
      lower.startsWith('https://') ||
      lower.startsWith('h3://') ||
      lower.startsWith('quic://');
}

bool _isSafeLocalAddress(String lower) {
  return lower == 'local' ||
      lower == 'fakeip' ||
      lower.startsWith('fakeip') ||
      lower.startsWith('rcode://');
}

bool _isEncryptedType(String type) {
  return const {'tls', 'https', 'quic', 'h3', 'http3'}.contains(type);
}

bool _isSafeLocalType(String type) {
  return const {'local', 'fakeip', 'rcode', 'dhcp'}.contains(type);
}
