import 'dart:async';
import 'dart:convert';
import 'dart:io';

/// Installs DNS-over-HTTPS resolution for all dart:io HTTP clients (API,
/// images, downloads). System DNS may be poisoned or filtered by the ISP
/// (e.g. api.themoviedb.org / image.tmdb.org -> 127.0.0.1), which otherwise
/// leaves the standalone catalog empty and posters missing.
void installDohHttpOverrides() {
  if (_installed) return;
  _installed = true;
  HttpOverrides.global = _DohHttpOverrides();
}

bool _installed = false;

class _DohHttpOverrides extends HttpOverrides {
  @override
  HttpClient createHttpClient(SecurityContext? context) {
    final client = super.createHttpClient(context);
    client.connectionFactory = createDohConnectionFactory();
    return client;
  }
}

/// Creates a connection factory that resolves public hostnames through DoH
/// and establishes IPv4 TCP/TLS connections to the resolved address.
Future<ConnectionTask<Socket>> Function(Uri, String?, int?)
createDohConnectionFactory() => _dohConnectionFactory;

const List<String> _defaultDohEndpoints = [
  'https://1.1.1.1/dns-query',
  'https://8.8.8.8/resolve',
];

List<String> _dohEndpoints = _defaultDohEndpoints;
bool _allowPrivateDohAnswers = false;

/// Test hooks: point DoH at a local server and allow loopback answers.
void configureDohForTesting({
  List<String>? endpoints,
  bool allowPrivateAnswers = false,
}) {
  _dohEndpoints = endpoints ?? _defaultDohEndpoints;
  _allowPrivateDohAnswers = allowPrivateAnswers;
  clearDohCacheForTesting();
}

void clearDohCacheForTesting() {
  _dnsCache.clear();
  _inflight.clear();
}

final Map<String, _DnsCacheEntry> _dnsCache = {};
final Map<String, Future<List<InternetAddress>>> _inflight = {};
HttpClient? _dohClient;

const Duration _dohTimeout = Duration(seconds: 3);
const Duration _connectTimeout = Duration(seconds: 7);
const int _maxCacheEntries = 128;

Future<ConnectionTask<Socket>> _dohConnectionFactory(
  Uri uri,
  String? proxyHost,
  int? proxyPort,
) async {
  final host = proxyHost ?? uri.host;
  final port = proxyPort ?? uri.port;
  final directTls = proxyHost == null && uri.scheme == 'https';
  final addresses = await _resolveHost(host);
  var lastError = 'не удалось подключиться к $host:$port';
  for (final address in addresses) {
    ConnectionTask<Socket> task;
    try {
      task = await Socket.startConnect(address, port);
    } catch (error) {
      lastError = '$error';
      continue;
    }
    Socket socket;
    try {
      socket = await task.socket.timeout(_connectTimeout);
    } catch (error) {
      task.cancel();
      lastError = '$error';
      continue;
    }
    if (!directTls) {
      return ConnectionTask.fromSocket(Future.value(socket), task.cancel);
    }
    final secureFuture = SecureSocket.secure(socket, host: uri.host).catchError(
      (Object error, StackTrace stackTrace) {
        socket.destroy();
        throw error;
      },
    );
    return ConnectionTask.fromSocket(secureFuture, task.cancel);
  }
  throw SocketException(lastError);
}

Future<List<InternetAddress>> _resolveHost(String rawHost) {
  final host = rawHost.trim().toLowerCase().replaceFirst(RegExp(r'\.$'), '');
  final literal = InternetAddress.tryParse(host);
  if (literal != null) return Future.value([literal]);
  if (host == 'localhost' || host.endsWith('.localhost')) {
    return Future.value([InternetAddress.loopbackIPv4]);
  }
  if (!host.contains('.') && !host.contains(':')) {
    return _systemLookup(host);
  }
  final now = DateTime.now();
  final cached = _dnsCache[host];
  if (cached != null && cached.expiresAt.isAfter(now)) {
    return Future.value(cached.addresses);
  }
  final existing = _inflight[host];
  if (existing != null) return existing;
  final future = _resolvePublicHost(host).whenComplete(() {
    _inflight.remove(host);
  });
  _inflight[host] = future;
  return future;
}

Future<List<InternetAddress>> _resolvePublicHost(String host) async {
  try {
    final answer = await _queryDohParallel(host);
    _storeCache(host, answer.addresses, answer.ttl);
    return answer.addresses;
  } catch (_) {
    // DoH endpoints may be blocked on some networks; fall back to the system
    // resolver but still reject loopback/private poisoning for public names.
    final addresses = await _systemLookup(host);
    _storeCache(host, addresses, const Duration(seconds: 60));
    return addresses;
  }
}

Future<List<InternetAddress>> _systemLookup(String host) async {
  final results = await InternetAddress.lookup(host);
  if (_allowPrivateDohAnswers) return results;
  final public = results.where(_isPublicAddress).toList(growable: false);
  if (public.isEmpty) {
    throw SocketException(
      'DNS вернул только локальные/приватные адреса для $host',
    );
  }
  return public;
}

void _storeCache(String host, List<InternetAddress> addresses, Duration ttl) {
  if (_dnsCache.length >= _maxCacheEntries) {
    final now = DateTime.now();
    _dnsCache.removeWhere((_, entry) => !entry.expiresAt.isAfter(now));
    if (_dnsCache.length >= _maxCacheEntries) {
      _dnsCache.remove(_dnsCache.keys.first);
    }
  }
  _dnsCache[host] = _DnsCacheEntry(
    addresses: addresses,
    expiresAt: DateTime.now().add(ttl),
  );
}

class _DnsCacheEntry {
  const _DnsCacheEntry({required this.addresses, required this.expiresAt});

  final List<InternetAddress> addresses;
  final DateTime expiresAt;
}

class DohAnswer {
  const DohAnswer(this.addresses, this.ttl);

  final List<InternetAddress> addresses;
  final Duration ttl;
}

Future<DohAnswer> _queryDohParallel(String host) {
  final endpoints = List<String>.of(_dohEndpoints);
  if (endpoints.isEmpty) {
    return Future.error(StateError('DoH endpoints are not configured'));
  }
  final completer = Completer<DohAnswer>();
  var pending = endpoints.length;
  Object? lastError;
  StackTrace? lastStack;
  for (final endpoint in endpoints) {
    _queryDohEndpoint(endpoint, host).then(
      (answer) {
        if (!completer.isCompleted) completer.complete(answer);
      },
      onError: (Object error, StackTrace stackTrace) {
        pending--;
        lastError = error;
        lastStack = stackTrace;
        if (pending == 0 && !completer.isCompleted) {
          completer.completeError(lastError!, lastStack);
        }
      },
    );
  }
  return completer.future;
}

HttpClient get _sharedDohClient {
  final existing = _dohClient;
  if (existing != null) return existing;
  final client = HttpClient()
    ..connectionTimeout = _dohTimeout
    ..findProxy = ((_) => 'DIRECT');
  _dohClient = client;
  return client;
}

Future<DohAnswer> _queryDohEndpoint(String endpoint, String host) async {
  final separator = endpoint.contains('?') ? '&' : '?';
  final uri = Uri.parse(
    '$endpoint${separator}name=${Uri.encodeQueryComponent(host)}&type=A',
  );
  final client = _sharedDohClient;
  final request = await client.getUrl(uri).timeout(_dohTimeout);
  request.headers.set(HttpHeaders.acceptHeader, 'application/dns-json');
  final response = await request.close().timeout(_dohTimeout);
  final body = await response
      .transform(utf8.decoder)
      .join()
      .timeout(_dohTimeout);
  if (response.statusCode != HttpStatus.ok) {
    throw HttpException('DoH HTTP ${response.statusCode}', uri: uri);
  }
  return parseDohJson(body, allowPrivate: _allowPrivateDohAnswers);
}

/// Parses a DNS-over-HTTPS JSON response and returns public IPv4 addresses
/// with the cache TTL (clamped to 30..600 seconds).
DohAnswer parseDohJson(String body, {bool allowPrivate = false}) {
  final Object? decoded;
  try {
    decoded = jsonDecode(body);
  } catch (error) {
    throw FormatException('Некорректный DoH-ответ: $error');
  }
  if (decoded is! Map<String, dynamic>) {
    throw const FormatException('Некорректный DoH-ответ');
  }
  final status = decoded['Status'];
  if (status is num && status != 0) {
    throw FormatException('DoH Status=$status');
  }
  final rawAnswers = decoded['Answer'];
  final answers = rawAnswers is List ? rawAnswers : const [];
  final addresses = <InternetAddress>[];
  final seen = <String>{};
  var minTtl = 0;
  for (final raw in answers) {
    if (raw is! Map<String, dynamic>) continue;
    if (raw['type'] != 1) continue;
    final data = (raw['data'] ?? '').toString().trim();
    final address = InternetAddress.tryParse(data);
    if (address == null || address.type != InternetAddressType.IPv4) {
      continue;
    }
    if (!allowPrivate && !_isPublicAddress(address)) continue;
    if (!seen.add(address.address)) continue;
    addresses.add(address);
    final ttl = raw['ttl'];
    if (ttl is num && ttl > 0) {
      final ttlSeconds = ttl.toInt();
      if (minTtl == 0 || ttlSeconds < minTtl) minTtl = ttlSeconds;
    }
  }
  if (addresses.isEmpty) {
    throw const FormatException('DoH не вернул публичных A-записей');
  }
  if (minTtl == 0) minTtl = 60;
  if (minTtl < 30) minTtl = 30;
  if (minTtl > 600) minTtl = 600;
  return DohAnswer(addresses, Duration(seconds: minTtl));
}

bool _isPublicAddress(InternetAddress address) {
  if (address.isLoopback || address.isLinkLocal || address.isMulticast) {
    return false;
  }
  final raw = address.rawAddress;
  if (address.type == InternetAddressType.IPv4) {
    if (raw.length != 4) return false;
    final a = raw[0];
    final b = raw[1];
    if (a == 0 || a == 10 || a == 127) return false;
    if (a == 169 && b == 254) return false;
    if (a == 172 && b >= 16 && b <= 31) return false;
    if (a == 192 && b == 168) return false;
    if (a >= 224) return false;
    return true;
  }
  if (raw.length == 16) {
    final unspecified = raw.every((byte) => byte == 0);
    if (unspecified) return false;
    // fc00::/7 unique local addresses.
    if ((raw[0] & 0xfe) == 0xfc) return false;
    return true;
  }
  return false;
}
