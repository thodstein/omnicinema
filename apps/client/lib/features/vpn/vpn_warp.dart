import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:cryptography/cryptography.dart';
import 'package:http/http.dart' as http;

import 'vpn_validation.dart';

/// Cloudflare WARP registration constants (single source of truth).
const String warpRegistrationUrl =
    'https://api.cloudflareclient.com/v0a5641/reg';
const String warpClientVersion = 'a-6.38.9-5641';
const String warpUserAgent = '1.1.1.1/6.38.9-5641 (Android 16.0.0)';
const String warpAndroidOsVersion = '16';
const String warpPeerPublicKey = 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=';
const String warpDefaultEndpointHost = '162.159.192.1';
const int warpDefaultEndpointPort = 2408;

/// Error of WARP registration/response parsing. Messages never contain the
/// response body, keys or client identifiers.
class WarpRegistrationException implements Exception {
  WarpRegistrationException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// AmneziaWG obfuscation preset compatible with WARP.
class AmneziaPreset {
  const AmneziaPreset({
    this.jc = 4,
    this.jmin = 40,
    this.jmax = 80,
    this.s1 = 0,
    this.s2 = 0,
    this.h1 = 1,
    this.h2 = 2,
    this.h3 = 3,
    this.h4 = 4,
  });

  final int jc;
  final int jmin;
  final int jmax;
  final int s1;
  final int s2;
  final int h1;
  final int h2;
  final int h3;
  final int h4;

  List<String> validate() {
    final problems = <String>[];
    if (jc < 3 || jc > 6) {
      problems.add('jc должен быть в диапазоне 3..6');
    }
    if (jmin < 40 || jmin > 60) {
      problems.add('jmin должен быть в диапазоне 40..60');
    }
    if (jmax < 80 || jmax > 120) {
      problems.add('jmax должен быть в диапазоне 80..120');
    }
    if (jmin >= jmax) {
      problems.add('jmin должен быть меньше jmax');
    }
    if (s1 != 0) {
      problems.add('s1 должен быть равен 0 для совместимости с WARP');
    }
    if (s2 != 0) {
      problems.add('s2 должен быть равен 0 для совместимости с WARP');
    }
    if (h1 != 1 || h2 != 2 || h3 != 3 || h4 != 4) {
      problems.add('h1..h4 должны быть 1, 2, 3, 4 для совместимости с WARP');
    }
    return problems;
  }

  AmneziaPreset requireValid() {
    final problems = validate();
    if (problems.isNotEmpty) {
      throw FormatException(
        'Некорректный пресет AmneziaWG: ${problems.join('; ')}',
      );
    }
    return this;
  }

  static AmneziaPreset generate({Random? random}) {
    final rng = random ?? Random.secure();
    return AmneziaPreset(
      jc: 3 + rng.nextInt(4),
      jmin: 40 + rng.nextInt(21),
      jmax: 80 + rng.nextInt(41),
    ).requireValid();
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'jc': jc,
    'jmin': jmin,
    'jmax': jmax,
    's1': s1,
    's2': s2,
    'h1': h1,
    'h2': h2,
    'h3': h3,
    'h4': h4,
  };

  factory AmneziaPreset.fromJson(Map<String, dynamic> json) {
    int readInt(String key, int fallback) {
      final value = json[key];
      if (value is num) return value.toInt();
      if (value is String) return int.tryParse(value) ?? fallback;
      return fallback;
    }

    return AmneziaPreset(
      jc: readInt('jc', 4),
      jmin: readInt('jmin', 40),
      jmax: readInt('jmax', 80),
      s1: readInt('s1', 0),
      s2: readInt('s2', 0),
      h1: readInt('h1', 1),
      h2: readInt('h2', 2),
      h3: readInt('h3', 3),
      h4: readInt('h4', 4),
    );
  }

  @override
  bool operator ==(Object other) =>
      other is AmneziaPreset &&
      other.jc == jc &&
      other.jmin == jmin &&
      other.jmax == jmax &&
      other.s1 == s1 &&
      other.s2 == s2 &&
      other.h1 == h1 &&
      other.h2 == h2 &&
      other.h3 == h3 &&
      other.h4 == h4;

  @override
  int get hashCode => Object.hash(jc, jmin, jmax, s1, s2, h1, h2, h3, h4);
}

/// Result of an anonymous WARP account registration.
class WarpRegistration {
  const WarpRegistration({
    required this.privateKeyBase64,
    required this.publicKeyBase64,
    required this.peerPublicKey,
    required this.ipv4Address,
    required this.ipv6Address,
    required this.clientIdBase64,
    required this.reserved,
  });

  final String privateKeyBase64;
  final String publicKeyBase64;
  final String peerPublicKey;
  final String ipv4Address;
  final String ipv6Address;
  final String clientIdBase64;
  final List<int> reserved;

  WarpConfig toWarpConfig({
    AmneziaPreset preset = const AmneziaPreset(),
    String server = warpDefaultEndpointHost,
    int serverPort = warpDefaultEndpointPort,
  }) {
    return WarpConfig(
      privateKeyBase64: privateKeyBase64,
      publicKeyBase64: publicKeyBase64,
      peerPublicKey: peerPublicKey,
      ipv4Address: ipv4Address,
      ipv6Address: ipv6Address,
      clientIdBase64: clientIdBase64,
      reserved: reserved,
      server: server,
      serverPort: serverPort,
      preset: preset,
    );
  }
}

/// WARP connection parameters used by the sing-box generator.
class WarpConfig {
  const WarpConfig({
    required this.privateKeyBase64,
    this.publicKeyBase64 = '',
    required this.peerPublicKey,
    required this.ipv4Address,
    required this.ipv6Address,
    this.clientIdBase64 = '',
    this.reserved = const [0, 0, 0],
    this.server = warpDefaultEndpointHost,
    this.serverPort = warpDefaultEndpointPort,
    this.preset = const AmneziaPreset(),
  });

  final String privateKeyBase64;
  final String publicKeyBase64;
  final String peerPublicKey;
  final String ipv4Address;
  final String ipv6Address;
  final String clientIdBase64;
  final List<int> reserved;
  final String server;
  final int serverPort;
  final AmneziaPreset preset;

  WarpConfig copyWith({
    String? privateKeyBase64,
    String? publicKeyBase64,
    String? peerPublicKey,
    String? ipv4Address,
    String? ipv6Address,
    String? clientIdBase64,
    List<int>? reserved,
    String? server,
    int? serverPort,
    AmneziaPreset? preset,
  }) {
    return WarpConfig(
      privateKeyBase64: privateKeyBase64 ?? this.privateKeyBase64,
      publicKeyBase64: publicKeyBase64 ?? this.publicKeyBase64,
      peerPublicKey: peerPublicKey ?? this.peerPublicKey,
      ipv4Address: ipv4Address ?? this.ipv4Address,
      ipv6Address: ipv6Address ?? this.ipv6Address,
      clientIdBase64: clientIdBase64 ?? this.clientIdBase64,
      reserved: reserved ?? this.reserved,
      server: server ?? this.server,
      serverPort: serverPort ?? this.serverPort,
      preset: preset ?? this.preset,
    );
  }

  List<String> validate() {
    final problems = <String>[];
    if (privateKeyBase64.trim().isEmpty) {
      problems.add('Приватный ключ WARP не задан');
    } else if (!_isValidKey32(privateKeyBase64)) {
      problems.add('Приватный ключ WARP должен быть 32 байта в base64');
    }
    if (publicKeyBase64.trim().isNotEmpty && !_isValidKey32(publicKeyBase64)) {
      problems.add('Публичный ключ WARP должен быть 32 байта в base64');
    }
    if (peerPublicKey.trim().isEmpty) {
      problems.add('Публичный ключ пира WARP не задан');
    } else if (!_isValidKey32(peerPublicKey)) {
      problems.add('Публичный ключ пира WARP должен быть 32 байта в base64');
    }
    if (!_isValidAddressWithOptionalPrefix(ipv4Address, ipv4: true)) {
      problems.add('Некорректный IPv4-адрес WARP');
    }
    if (!_isValidAddressWithOptionalPrefix(ipv6Address, ipv4: false)) {
      problems.add('Некорректный IPv6-адрес WARP');
    }
    final serverHost = server.trim();
    if (serverHost.isEmpty ||
        RegExp(r'\s').hasMatch(serverHost) ||
        serverHost.contains('/') ||
        serverHost.contains('?') ||
        serverHost.contains('#')) {
      problems.add('Некорректный адрес WARP endpoint');
    } else if (!isValidIpv4Address(serverHost) &&
        !isValidIpv6Address(serverHost) &&
        !isValidDomainName(serverHost.toLowerCase())) {
      problems.add('Некорректный адрес WARP endpoint');
    }
    if (serverPort < 1 || serverPort > 65535) {
      problems.add('Некорректный порт WARP endpoint');
    }
    if (reserved.length != 3 ||
        reserved.any((byte) => byte < 0 || byte > 255)) {
      problems.add('reserved должен состоять из 3 байт');
    }
    problems.addAll(preset.validate());
    return problems;
  }

  WarpConfig requireValid() {
    final problems = validate();
    if (problems.isNotEmpty) {
      throw FormatException(
        'Некорректные параметры WARP: ${problems.join('; ')}',
      );
    }
    return this;
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'private_key': privateKeyBase64,
    'public_key': publicKeyBase64,
    'peer_public_key': peerPublicKey,
    'ipv4_address': ipv4Address,
    'ipv6_address': ipv6Address,
    'client_id': clientIdBase64,
    'reserved': reserved,
    'server': server,
    'server_port': serverPort,
    'preset': preset.toJson(),
  };

  factory WarpConfig.fromJson(Map<String, dynamic> json) {
    final reservedRaw = json['reserved'];
    final reserved = <int>[];
    if (reservedRaw is List) {
      for (final item in reservedRaw) {
        if (item is num) reserved.add(item.toInt());
      }
    }
    final presetRaw = json['preset'];
    return WarpConfig(
      privateKeyBase64: (json['private_key'] ?? '').toString(),
      publicKeyBase64: (json['public_key'] ?? '').toString(),
      peerPublicKey: (json['peer_public_key'] ?? '').toString(),
      ipv4Address: (json['ipv4_address'] ?? '').toString(),
      ipv6Address: (json['ipv6_address'] ?? '').toString(),
      clientIdBase64: (json['client_id'] ?? '').toString(),
      reserved: reserved.length == 3 ? reserved : const [0, 0, 0],
      server: (json['server'] ?? warpDefaultEndpointHost).toString(),
      serverPort:
          (json['server_port'] as num?)?.toInt() ?? warpDefaultEndpointPort,
      preset: presetRaw is Map
          ? AmneziaPreset.fromJson(Map<String, dynamic>.from(presetRaw))
          : const AmneziaPreset(),
    );
  }
}

bool _isValidKey32(String value) {
  final trimmed = value.trim();
  if (trimmed.isEmpty || trimmed.length > 64) return false;
  final bytes = _decodeBase64FlexibleOrNull(trimmed);
  return bytes != null && bytes.length == 32;
}

bool _isValidAddressWithOptionalPrefix(String value, {required bool ipv4}) {
  final trimmed = value.trim();
  if (trimmed.isEmpty) return false;
  final slash = trimmed.indexOf('/');
  final host = slash >= 0 ? trimmed.substring(0, slash) : trimmed;
  final prefix = slash >= 0 ? int.tryParse(trimmed.substring(slash + 1)) : null;
  if (slash >= 0) {
    if (prefix == null) return false;
    final maxPrefix = ipv4 ? 32 : 128;
    if (prefix < 0 || prefix > maxPrefix) return false;
  }
  return ipv4 ? isValidIpv4Address(host) : isValidIpv6Address(host);
}

List<int>? _decodeBase64FlexibleOrNull(String value) {
  final normalized = value.trim().replaceAll('-', '+').replaceAll('_', '/');
  if (normalized.isEmpty) return null;
  final padding = (4 - normalized.length % 4) % 4;
  final padded = normalized + '=' * padding;
  try {
    return base64Decode(padded);
  } on FormatException {
    return null;
  }
}

/// X25519 key exchange backed by `package:cryptography` (RFC 7748).
class WarpX25519 {
  WarpX25519._();

  static const int keySize = 32;
  static final X25519 _algorithm = X25519();

  /// Applies the RFC 7748 scalar clamping.
  static List<int> clamp(List<int> privateKey) {
    if (privateKey.length != keySize) {
      throw ArgumentError('X25519 private key must be 32 bytes');
    }
    final key = List<int>.from(privateKey);
    key[0] = key[0] & 248;
    key[31] = (key[31] & 127) | 64;
    return key;
  }

  static Future<WarpKeyPair> generateKeyPair({Random? random}) async {
    final rng = random ?? Random.secure();
    final seed = List<int>.generate(keySize, (_) => rng.nextInt(256));
    return keyPairFromSeed(seed);
  }

  static Future<WarpKeyPair> keyPairFromSeed(List<int> seed) async {
    if (seed.length != keySize) {
      throw ArgumentError('X25519 private key must be 32 bytes');
    }
    final clamped = clamp(seed);
    final keyPair = await _algorithm.newKeyPairFromSeed(clamped);
    final publicKey = await keyPair.extractPublicKey();
    return WarpKeyPair(
      privateKey: clamped,
      publicKey: List<int>.from(publicKey.bytes),
    );
  }

  static Future<List<int>> publicKeyFromPrivate(List<int> privateKey) async {
    final pair = await keyPairFromSeed(privateKey);
    return pair.publicKey;
  }

  static Future<List<int>> sharedSecret(
    List<int> privateKey,
    List<int> peerPublicKey,
  ) async {
    if (privateKey.length != keySize || peerPublicKey.length != keySize) {
      throw ArgumentError('X25519 keys must be 32 bytes');
    }
    final keyPair = await _algorithm.newKeyPairFromSeed(clamp(privateKey));
    final secret = await _algorithm.sharedSecretKey(
      keyPair: keyPair,
      remotePublicKey: SimplePublicKey(peerPublicKey, type: KeyPairType.x25519),
    );
    return secret.extractBytes();
  }
}

class WarpKeyPair {
  const WarpKeyPair({required this.privateKey, required this.publicKey});

  final List<int> privateKey;
  final List<int> publicKey;
}

/// Abstraction of the WARP registrar for tests and the controller.
abstract class WarpRegistrar {
  Future<WarpRegistration> register();
}

/// Registers an anonymous free WARP account via the Cloudflare Client API.
class CloudflareWarpRegistrar implements WarpRegistrar {
  CloudflareWarpRegistrar({
    http.Client? httpClient,
    Random? random,
    DateTime Function()? now,
    Future<void> Function(Duration duration)? sleep,
  }) : _client = httpClient ?? http.Client(),
       _random = random ?? Random.secure(),
       _now = now ?? DateTime.now,
       _sleep = sleep ?? ((duration) => Future<void>.delayed(duration));

  static const int maxRetries = 2;
  static const int maxResponseBytes = 64 * 1024;
  static const int _maxClientIdBase64Length = 128;
  static const int _maxPeerKeyBase64Length = 64;
  static const int _keySizeBytes = 32;
  static const int _reservedBytes = 3;
  static const List<Duration> retryDelays = [
    Duration(seconds: 1),
    Duration(seconds: 2),
  ];
  static const Duration _requestTimeout = Duration(seconds: 20);

  final http.Client _client;
  final Random _random;
  final DateTime Function() _now;
  final Future<void> Function(Duration duration) _sleep;

  @override
  Future<WarpRegistration> register() async {
    final keyPair = await WarpX25519.generateKeyPair(random: _random);
    final privateKeyBase64 = base64Encode(keyPair.privateKey);
    final publicKeyBase64 = base64Encode(keyPair.publicKey);
    final payload = jsonEncode(<String, String>{
      'key': publicKeyBase64,
      'install_id': '',
      'fcm_token': '',
      'tos': _formatTos(_now()),
      'model': 'Android',
      'serial_number': '',
      'locale': 'en_US',
      'os_version': warpAndroidOsVersion,
      'key_type': 'curve25519',
      'tunnel_type': 'wireguard',
    });
    final uri = Uri.parse(warpRegistrationUrl);
    var retry = 0;
    while (true) {
      http.Response? response;
      try {
        response = await _client
            .post(
              uri,
              headers: const {
                'Content-Type': 'application/json; charset=utf-8',
                'CF-Client-Version': warpClientVersion,
                'User-Agent': warpUserAgent,
              },
              body: payload,
            )
            .timeout(_requestTimeout);
      } catch (_) {
        if (retry >= maxRetries) {
          throw WarpRegistrationException(
            'Не удалось зарегистрировать WARP: сетевая ошибка',
          );
        }
        await _sleep(retryDelays[retry]);
        retry++;
        continue;
      }
      final code = response.statusCode;
      if (code >= 200 && code < 300) {
        final bytes = response.bodyBytes;
        if (bytes.length > maxResponseBytes) {
          throw WarpRegistrationException('Ответ WARP слишком большой');
        }
        String text;
        try {
          text = utf8.decode(bytes);
        } on FormatException {
          throw WarpRegistrationException(
            'Ответ WARP не является корректным JSON',
          );
        }
        return parseRegistrationResponse(
          json: text,
          privateKeyBase64: privateKeyBase64,
          publicKeyBase64: publicKeyBase64,
        );
      }
      final retryable = code == 429 || (code >= 500 && code <= 599);
      if (!retryable || retry >= maxRetries) {
        throw WarpRegistrationException(
          'Не удалось зарегистрировать WARP: HTTP $code',
        );
      }
      await _sleep(retryDelays[retry]);
      retry++;
    }
  }

  static String _formatTos(DateTime time) {
    final utc = time.toUtc();
    String two(int value) => value.toString().padLeft(2, '0');
    return '${utc.year.toString().padLeft(4, '0')}-${two(utc.month)}-${two(utc.day)}'
        'T${two(utc.hour)}:${two(utc.minute)}:${two(utc.second)}Z';
  }

  /// Parses the Cloudflare registration response. Error messages never echo
  /// response fields or payload markers.
  static WarpRegistration parseRegistrationResponse({
    required String json,
    required String privateKeyBase64,
    required String publicKeyBase64,
  }) {
    if (json.trim().isEmpty) {
      throw WarpRegistrationException('Ответ WARP не является корректным JSON');
    }
    if (json.length > maxResponseBytes) {
      throw WarpRegistrationException('Ответ WARP слишком большой');
    }
    final Object? decoded;
    try {
      decoded = jsonDecode(json);
    } catch (_) {
      throw WarpRegistrationException('Ответ WARP не является корректным JSON');
    }
    if (decoded is! Map<String, dynamic>) {
      throw WarpRegistrationException('Ответ WARP не является корректным JSON');
    }
    final configRaw = decoded['config'];
    if (configRaw is! Map<String, dynamic>) {
      throw WarpRegistrationException('В ответе WARP нет раздела config');
    }
    final config = configRaw;
    final interfaceRaw = config['interface'];
    if (interfaceRaw is! Map<String, dynamic>) {
      throw WarpRegistrationException('В ответе WARP нет config.interface');
    }
    final addressesRaw = interfaceRaw['addresses'];
    if (addressesRaw is! Map<String, dynamic>) {
      throw WarpRegistrationException(
        'В ответе WARP нет config.interface.addresses',
      );
    }
    final ipv4 = _stringField(addressesRaw, 'v4')?.trim() ?? '';
    if (ipv4.isEmpty) {
      throw WarpRegistrationException('В ответе WARP нет IPv4-адреса');
    }
    if (!isValidIpv4Address(ipv4)) {
      throw WarpRegistrationException('В ответе WARP некорректный IPv4-адрес');
    }
    final ipv6 = _stringField(addressesRaw, 'v6')?.trim() ?? '';
    if (ipv6.isEmpty) {
      throw WarpRegistrationException('В ответе WARP нет IPv6-адреса');
    }
    if (!isValidIpv6Address(ipv6)) {
      throw WarpRegistrationException('В ответе WARP некорректный IPv6-адрес');
    }
    final peersRaw = config['peers'];
    if (peersRaw is! List) {
      throw WarpRegistrationException('В ответе WARP нет config.peers');
    }
    if (peersRaw.isEmpty) {
      throw WarpRegistrationException('В ответе WARP пустой config.peers');
    }
    final peerRaw = peersRaw.first;
    if (peerRaw is! Map<String, dynamic>) {
      throw WarpRegistrationException('В ответе WARP некорректный пир');
    }
    final peerKeyRaw = _stringField(peerRaw, 'public_key')?.trim() ?? '';
    if (peerKeyRaw.isEmpty) {
      throw WarpRegistrationException(
        'В ответе WARP нет публичного ключа пира',
      );
    }
    final peerPublicKey = normalizePeerPublicKey(peerKeyRaw);
    var clientId = _stringField(config, 'client_id')?.trim() ?? '';
    if (clientId.isEmpty) {
      clientId = _stringField(decoded, 'client_id')?.trim() ?? '';
    }
    if (clientId.isEmpty) {
      throw WarpRegistrationException('В ответе WARP нет client_id');
    }
    final reserved = reservedFromClientId(clientId);
    return WarpRegistration(
      privateKeyBase64: privateKeyBase64,
      publicKeyBase64: publicKeyBase64,
      peerPublicKey: peerPublicKey,
      ipv4Address: ipv4,
      ipv6Address: ipv6,
      clientIdBase64: clientId,
      reserved: reserved,
    );
  }

  static String? _stringField(Map<String, dynamic> map, String key) {
    final value = map[key];
    return value is String ? value : null;
  }

  /// Normalizes a 32-byte X25519 peer key to standard padded base64.
  static String normalizePeerPublicKey(String raw) {
    final value = raw.trim();
    if (value.isEmpty) {
      throw WarpRegistrationException('Публичный ключ пира WARP не задан');
    }
    if (value.length > _maxPeerKeyBase64Length) {
      throw WarpRegistrationException(
        'Публичный ключ пира WARP слишком длинный',
      );
    }
    final bytes = decodeBase64Flexible(value, 'Публичный ключ пира WARP');
    if (bytes.length != _keySizeBytes) {
      throw WarpRegistrationException(
        'Публичный ключ пира WARP должен быть 32 байта',
      );
    }
    return base64Encode(bytes);
  }

  /// Decodes base64 (standard or URL-safe, with/without padding).
  static List<int> decodeBase64Flexible(String value, String fieldName) {
    final trimmed = value.trim();
    if (trimmed.isEmpty) {
      throw WarpRegistrationException('$fieldName не задан');
    }
    final normalized = trimmed.replaceAll('-', '+').replaceAll('_', '/');
    final padding = (4 - normalized.length % 4) % 4;
    final padded = normalized + '=' * padding;
    try {
      return base64Decode(padded);
    } on FormatException {
      throw WarpRegistrationException(
        '$fieldName не является корректным base64',
      );
    }
  }

  /// Derives the 3 WARP `reserved` bytes from the base64 `client_id`.
  static List<int> reservedFromClientId(String clientIdBase64) {
    final trimmed = clientIdBase64.trim();
    if (trimmed.isEmpty) {
      throw WarpRegistrationException('client_id не задан');
    }
    if (trimmed.length > _maxClientIdBase64Length) {
      throw WarpRegistrationException('client_id слишком длинный');
    }
    final bytes = decodeBase64Flexible(trimmed, 'client_id');
    if (bytes.length < _reservedBytes) {
      throw WarpRegistrationException(
        'client_id слишком короткий для reserved',
      );
    }
    return <int>[bytes[0] & 0xFF, bytes[1] & 0xFF, bytes[2] & 0xFF];
  }
}
