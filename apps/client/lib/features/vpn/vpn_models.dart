import 'dart:convert';

/// High-level state of the built-in VPN subsystem.
enum VpnState {
  unsupported,
  notConfigured,
  disconnected,
  connecting,
  connected,
  error,
}

/// Capabilities reported by the platform channel.
class VpnCapabilities {
  const VpnCapabilities({
    required this.supported,
    required this.engineReady,
    required this.platform,
    this.reason = '',
  });

  const VpnCapabilities.unsupported({
    this.platform = 'unknown',
    this.reason = '',
  }) : supported = false,
       engineReady = false;

  final bool supported;

  /// True when the WireGuard/AmneziaWG engine is wired into the platform
  /// VpnService. Foundation builds report `false` and the UI explains it.
  final bool engineReady;
  final String platform;
  final String reason;

  factory VpnCapabilities.fromMap(Map<Object?, Object?> map) {
    return VpnCapabilities(
      supported: map['supported'] == true,
      engineReady: map['engineReady'] == true,
      platform: (map['platform'] ?? 'unknown').toString(),
      reason: (map['reason'] ?? '').toString(),
    );
  }
}

/// One WireGuard peer parsed from a `.conf` file.
class WireGuardPeer {
  const WireGuardPeer({
    required this.publicKey,
    required this.endpoint,
    this.presharedKey = '',
    this.allowedIps = const ['0.0.0.0/0', '::/0'],
    this.persistentKeepalive = 25,
  });

  final String publicKey;
  final String endpoint;
  final String presharedKey;
  final List<String> allowedIps;
  final int persistentKeepalive;
}

/// Parsed WireGuard configuration (the foundation profile for the built-in VPN).
class VpnConfig {
  const VpnConfig({
    required this.name,
    required this.privateKey,
    required this.addresses,
    required this.dns,
    required this.mtu,
    required this.peers,
  });

  final String name;
  final String privateKey;
  final List<String> addresses;
  final List<String> dns;
  final int mtu;
  final List<WireGuardPeer> peers;

  String get primaryEndpoint => peers.isEmpty ? '' : peers.first.endpoint;

  /// Safe summary for the UI: never exposes the private key.
  String get summary {
    final peerList = peers
        .map((peer) => peer.endpoint)
        .where((value) => value.isNotEmpty)
        .join(', ');
    return 'Профиль «$name» · peer: $peerList · адреса: ${addresses.join(', ')}';
  }
}

/// Parser and validator for WireGuard `.conf` text.
class WireGuardConfigParser {
  WireGuardConfigParser._();

  static VpnConfig parse(String text, {String name = 'WireGuard'}) {
    final sections = <String, Map<String, List<String>>>{};
    String? currentSection;
    String? currentPeerKey;
    var lineNumber = 0;
    for (final rawLine in const LineSplitter().convert(text)) {
      lineNumber++;
      final line = rawLine.trim();
      if (line.isEmpty || line.startsWith('#') || line.startsWith(';')) {
        continue;
      }
      if (line.startsWith('[') && line.endsWith(']')) {
        final section = line.substring(1, line.length - 1).trim().toLowerCase();
        if (section == 'interface') {
          currentSection = 'interface';
          sections.putIfAbsent('interface', () => <String, List<String>>{});
          currentPeerKey = null;
        } else if (section == 'peer') {
          currentSection = 'peer';
          currentPeerKey =
              'peer_${sections.keys.where((key) => key.startsWith('peer_')).length}';
          sections[currentPeerKey] = <String, List<String>>{};
        } else {
          currentSection = null;
          currentPeerKey = null;
        }
        continue;
      }
      final separator = line.indexOf('=');
      if (separator <= 0 || currentSection == null) {
        throw FormatException(
          'Строка $lineNumber: ожидается «ключ = значение» внутри секции',
        );
      }
      final key = line.substring(0, separator).trim().toLowerCase();
      final value = line.substring(separator + 1).trim();
      final target = currentSection == 'interface'
          ? sections['interface']!
          : sections[currentPeerKey]!;
      target.putIfAbsent(key, () => <String>[]).add(value);
    }

    final iface = sections['interface'];
    if (iface == null) {
      throw const FormatException('В конфигурации нет секции [Interface]');
    }
    final privateKey = _first(iface, 'privatekey');
    if (privateKey == null || privateKey.isEmpty) {
      throw const FormatException('В [Interface] не указан PrivateKey');
    }
    if (!_isWireGuardKey(privateKey)) {
      throw const FormatException(
        'PrivateKey не является корректным ключом WireGuard (base64, 32 байта)',
      );
    }
    final addresses = _splitCsv(iface['address']);
    if (addresses.isEmpty) {
      throw const FormatException('В [Interface] не указан Address');
    }
    final dns = _splitCsv(iface['dns']);
    final mtu = int.tryParse(_first(iface, 'mtu') ?? '') ?? 1280;
    if (mtu < 576 || mtu > 65535) {
      throw const FormatException('MTU вне допустимого диапазона 576–65535');
    }

    final peers = <WireGuardPeer>[];
    for (final entry in sections.entries.where(
      (entry) => entry.key.startsWith('peer_'),
    )) {
      final peer = entry.value;
      final publicKey = _first(peer, 'publickey');
      if (publicKey == null || !_isWireGuardKey(publicKey)) {
        throw FormatException(
          '${entry.key}: отсутствует или некорректен PublicKey',
        );
      }
      final endpoint = _first(peer, 'endpoint');
      if (endpoint == null || !_isValidEndpoint(endpoint)) {
        throw FormatException(
          '${entry.key}: Endpoint должен быть в формате host:port',
        );
      }
      final presharedKey = _first(peer, 'presharedkey') ?? '';
      if (presharedKey.isNotEmpty && !_isWireGuardKey(presharedKey)) {
        throw FormatException('${entry.key}: некорректный PresharedKey');
      }
      final allowedIps = _splitCsv(peer['allowedips']);
      final keepalive =
          int.tryParse(_first(peer, 'persistentkeepalive') ?? '') ?? 25;
      peers.add(
        WireGuardPeer(
          publicKey: publicKey,
          endpoint: endpoint,
          presharedKey: presharedKey,
          allowedIps: allowedIps.isEmpty
              ? const ['0.0.0.0/0', '::/0']
              : allowedIps,
          persistentKeepalive: keepalive.clamp(0, 65535),
        ),
      );
    }
    if (peers.isEmpty) {
      throw const FormatException('В конфигурации нет ни одной секции [Peer]');
    }
    return VpnConfig(
      name: name,
      privateKey: privateKey,
      addresses: addresses,
      dns: dns.isEmpty ? const ['1.1.1.1'] : dns,
      mtu: mtu,
      peers: peers,
    );
  }

  static String? _first(Map<String, List<String>> map, String key) {
    final values = map[key];
    if (values == null || values.isEmpty) return null;
    return values.first;
  }

  static List<String> _splitCsv(List<String>? values) {
    if (values == null) return const [];
    return values
        .expand((value) => value.split(','))
        .map((value) => value.trim())
        .where((value) => value.isNotEmpty)
        .toList(growable: false);
  }

  static bool _isWireGuardKey(String value) {
    if (value.length != 44) return false;
    try {
      return base64.decode(value).length == 32;
    } on FormatException {
      return false;
    }
  }

  static bool _isValidEndpoint(String endpoint) {
    final separator = endpoint.lastIndexOf(':');
    if (separator <= 0 || separator == endpoint.length - 1) return false;
    final host = endpoint
        .substring(0, separator)
        .replaceAll('[', '')
        .replaceAll(']', '');
    final port = int.tryParse(endpoint.substring(separator + 1));
    return host.isNotEmpty && port != null && port > 0 && port <= 65535;
  }
}
