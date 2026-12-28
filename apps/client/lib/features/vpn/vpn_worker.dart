import 'vpn_validation.dart';

final RegExp _workerUuidPattern = RegExp(
  r'^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$',
);

/// Normalizes and validates a Cloudflare Worker domain (hostname only).
String normalizeWorkerDomain(String raw) {
  final value = raw.trim().toLowerCase();
  if (value.isEmpty) {
    throw const FormatException('Укажите домен Cloudflare Worker.');
  }
  if (RegExp(r'\s').hasMatch(value) ||
      value.contains('/') ||
      value.contains('?') ||
      value.contains('#') ||
      value.contains(':') ||
      value.contains('@')) {
    throw const FormatException(
      'Домен Worker должен быть доменом без схемы, порта и пути.',
    );
  }
  if (!isValidDomainName(value)) {
    throw const FormatException('Некорректный домен Worker.');
  }
  return value;
}

/// Normalizes and validates a VLESS UUID (lowercase 8-4-4-4-12).
String normalizeWorkerUuid(String raw) {
  final value = raw.trim().toLowerCase();
  if (value.isEmpty) {
    throw const FormatException('Укажите UUID Worker.');
  }
  if (value.length > 36 || !_workerUuidPattern.hasMatch(value)) {
    throw const FormatException(
      'UUID Worker должен быть в формате 8-4-4-4-12 (шестнадцатеричные символы).',
    );
  }
  return value;
}

/// Cloudflare Worker VLESS configuration (Worker-only or combined profile).
class WorkerConfig {
  const WorkerConfig({
    this.domain = '',
    this.server = '',
    this.uuid = '',
    this.proxyIp = '',
    this.backupProxyIps = const [],
  });

  final String domain;

  /// Optional server IP/host[:port=443]; empty means the Worker [domain].
  final String server;
  final String uuid;

  /// ProxyIP target(s); comma-separated input is split on normalization.
  final String proxyIp;
  final List<String> backupProxyIps;

  bool get isEmpty =>
      domain.trim().isEmpty &&
      server.trim().isEmpty &&
      uuid.trim().isEmpty &&
      proxyIp.trim().isEmpty &&
      backupProxyIps.every((item) => item.trim().isEmpty);

  String get effectiveServer {
    final value = server.trim();
    return value.isEmpty ? domain.trim() : value;
  }

  WorkerConfig copyWith({
    String? domain,
    String? server,
    String? uuid,
    String? proxyIp,
    List<String>? backupProxyIps,
  }) {
    return WorkerConfig(
      domain: domain ?? this.domain,
      server: server ?? this.server,
      uuid: uuid ?? this.uuid,
      proxyIp: proxyIp ?? this.proxyIp,
      backupProxyIps: backupProxyIps ?? this.backupProxyIps,
    );
  }

  /// Validates and returns the canonical configuration or throws
  /// [FormatException] with a Russian message (never echoing the UUID).
  WorkerConfig normalized() {
    final normalizedDomain = normalizeWorkerDomain(domain);
    final normalizedUuid = normalizeWorkerUuid(uuid);
    final normalizedServer = _normalizeServer(server, normalizedDomain);
    final targets = _normalizeProxyTargets(proxyIp, backupProxyIps);
    return WorkerConfig(
      domain: normalizedDomain,
      server: normalizedServer,
      uuid: normalizedUuid,
      proxyIp: targets.isEmpty ? '' : targets.first,
      backupProxyIps: targets.length <= 1
          ? const <String>[]
          : List<String>.unmodifiable(targets.sublist(1)),
    );
  }

  static String _normalizeServer(String raw, String domain) {
    final value = raw.trim();
    if (value.isEmpty) return domain;
    if (RegExp(r'\s').hasMatch(value) ||
        value.contains('/') ||
        value.contains('?') ||
        value.contains('#') ||
        value.contains('&') ||
        value.contains('@')) {
      throw const FormatException('Некорректный адрес сервера Worker.');
    }
    String host;
    int? port;
    if (value.startsWith('[')) {
      final close = value.indexOf(']');
      if (close <= 1) {
        throw const FormatException('Некорректный IPv6-адрес сервера Worker.');
      }
      host = value.substring(1, close).toLowerCase();
      if (!isValidIpv6Address(host)) {
        throw const FormatException('Некорректный IPv6-адрес сервера Worker.');
      }
      final rest = value.substring(close + 1);
      if (rest.isNotEmpty) {
        if (!rest.startsWith(':')) {
          throw const FormatException('Некорректный адрес сервера Worker.');
        }
        port = int.tryParse(rest.substring(1));
        if (port == null) {
          throw const FormatException('Некорректный порт сервера Worker.');
        }
      }
    } else {
      final colonCount = ':'.allMatches(value).length;
      if (colonCount > 1) {
        host = value.toLowerCase();
        if (!isValidIpv6Address(host)) {
          throw const FormatException(
            'Некорректный IPv6-адрес сервера Worker.',
          );
        }
      } else if (colonCount == 1) {
        final index = value.indexOf(':');
        host = value.substring(0, index).toLowerCase();
        port = int.tryParse(value.substring(index + 1));
        if (port == null) {
          throw const FormatException('Некорректный порт сервера Worker.');
        }
        if (!isValidIpv4Address(host) && !isValidDomainName(host)) {
          throw const FormatException('Некорректный адрес сервера Worker.');
        }
      } else {
        host = value.toLowerCase();
        if (!isValidIpv4Address(host) && !isValidDomainName(host)) {
          throw const FormatException('Некорректный адрес сервера Worker.');
        }
      }
    }
    if (port != null && port != 443) {
      throw const FormatException(
        'Сервер Worker должен использовать порт 443.',
      );
    }
    return host;
  }

  static List<String> _normalizeProxyTargets(
    String primary,
    List<String> backups,
  ) {
    final rawTargets = <String>[];
    void addTargets(String raw) {
      for (final part in raw.split(',')) {
        final trimmed = part.trim();
        if (trimmed.isNotEmpty) rawTargets.add(trimmed);
      }
    }

    addTargets(primary);
    for (final backup in backups) {
      addTargets(backup);
    }
    final result = <String>[];
    final seen = <String>{};
    for (final raw in rawTargets) {
      final normalized = _normalizeProxyTarget(raw);
      if (seen.add(normalized.toLowerCase())) result.add(normalized);
    }
    if (result.length > 5) {
      throw const FormatException('Можно указать не более 5 ProxyIP.');
    }
    return result;
  }

  static String _normalizeProxyTarget(String raw) {
    final value = raw.trim();
    if (value.isEmpty) {
      throw const FormatException('Пустой ProxyIP.');
    }
    if (RegExp(r'\s').hasMatch(value) ||
        value.contains('/') ||
        value.contains('?') ||
        value.contains('#') ||
        value.contains('&') ||
        value.contains(',') ||
        value.contains('@')) {
      throw const FormatException(
        'ProxyIP должен быть host[:port] без лишних символов.',
      );
    }
    if (value.startsWith('[')) {
      final close = value.indexOf(']');
      if (close <= 1) {
        throw const FormatException('Некорректный IPv6 в ProxyIP.');
      }
      final host = value.substring(1, close).toLowerCase();
      if (!isValidIpv6Address(host)) {
        throw const FormatException('Некорректный IPv6 в ProxyIP.');
      }
      final rest = value.substring(close + 1);
      var port = 443;
      if (rest.isNotEmpty) {
        if (!rest.startsWith(':')) {
          throw const FormatException('Некорректный порт ProxyIP.');
        }
        final parsed = int.tryParse(rest.substring(1));
        if (parsed == null || parsed < 1 || parsed > 65535) {
          throw const FormatException('Некорректный порт ProxyIP.');
        }
        port = parsed;
      }
      return '[$host]:$port';
    }
    final colonCount = ':'.allMatches(value).length;
    if (colonCount > 1) {
      final host = value.toLowerCase();
      if (!isValidIpv6Address(host)) {
        throw const FormatException('Некорректный IPv6 в ProxyIP.');
      }
      return '[$host]:443';
    }
    if (colonCount == 1) {
      final index = value.indexOf(':');
      final host = value.substring(0, index).toLowerCase();
      final port = int.tryParse(value.substring(index + 1));
      if (port == null || port < 1 || port > 65535) {
        throw const FormatException('Некорректный порт ProxyIP.');
      }
      if (!isValidIpv4Address(host) && !isValidDomainName(host)) {
        throw const FormatException('Некорректный адрес ProxyIP.');
      }
      return '$host:$port';
    }
    final host = value.toLowerCase();
    if (!isValidIpv4Address(host) && !isValidDomainName(host)) {
      throw const FormatException('Некорректный адрес ProxyIP.');
    }
    return '$host:443';
  }

  /// Normalized ProxyIP targets (deduplicated, `host:443` default).
  List<String> get normalizedProxyTargets =>
      _normalizeProxyTargets(proxyIp, backupProxyIps);

  /// WebSocket path for sing-box: `/?ed=2048&proxyip=...` or `/?ed=2048`.
  String get webSocketPath {
    final targets = normalizedProxyTargets;
    if (targets.isEmpty) return '/?ed=2048';
    return '/?ed=2048&proxyip=${targets.take(5).join(',')}';
  }

  /// Optional share URI (`vless://`) for importing into other clients.
  String toShareUri() {
    final canonical = normalized();
    final host = canonical.effectiveServer;
    final uriHost = host.contains(':') && !host.startsWith('[')
        ? '[$host]'
        : host;
    final query = <String, String>{
      'encryption': 'none',
      'security': 'tls',
      'sni': canonical.domain,
      'fp': 'chrome',
      'type': 'ws',
      'host': canonical.domain,
      'path': canonical.webSocketPath,
    };
    final queryString = query.entries
        .map(
          (entry) =>
              '${Uri.encodeQueryComponent(entry.key)}=${Uri.encodeQueryComponent(entry.value)}',
        )
        .join('&');
    return 'vless://${canonical.uuid}@$uriHost:443?$queryString'
        '#${Uri.encodeComponent(canonical.domain)}';
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'domain': domain,
    'server': server,
    'uuid': uuid,
    'proxy_ip': proxyIp,
    'backup_proxy_ips': backupProxyIps,
  };

  factory WorkerConfig.fromJson(Map<String, dynamic> json) {
    final backupsRaw = json['backup_proxy_ips'];
    final backups = <String>[];
    if (backupsRaw is List) {
      for (final item in backupsRaw) {
        if (item is String) backups.add(item);
      }
    }
    return WorkerConfig(
      domain: (json['domain'] ?? '').toString(),
      server: (json['server'] ?? '').toString(),
      uuid: (json['uuid'] ?? '').toString(),
      proxyIp: (json['proxy_ip'] ?? '').toString(),
      backupProxyIps: backups,
    );
  }
}
