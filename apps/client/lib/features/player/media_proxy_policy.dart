/// Proxy routing policy for media URLs played through mpv (desktop VPN).
///
/// The desktop sing-box sidecar exposes a local HTTP proxy; mpv's
/// `http-proxy` is global and has no bypass list, so local/LAN requests
/// (TorrServer `127.0.0.1`, embedded Hub, LAN servers) must never be sent to
/// the proxy. Public http(s) hosts (YouTube/GoogleVideo, VK, OK.ru CDNs, ...)
/// are routed through [proxy].
library;

/// Returns true when [url] points to a loopback/local/LAN host:
/// `127.0.0.0/8`, `localhost`, `::1`, `10/8`, `172.16/12`, `192.168/16`,
/// link-local `169.254/16` / `fe80::/10`, `fc00::/7`, single-label host names
/// and `.localhost`, `.local`, `.lan`, `.internal`, `.home.arpa` suffixes.
///
/// Returns false for public hosts (including `*.googlevideo.com`,
/// `*.vkuser.net`, `*.okcdn.ru`) and for invalid/relative/empty URLs.
bool isLoopbackOrLocalMediaUrl(String url) {
  final trimmed = url.trim();
  if (trimmed.isEmpty) return false;
  final uri = Uri.tryParse(trimmed);
  if (uri == null || !uri.hasScheme || uri.host.isEmpty) return false;
  var host = uri.host.toLowerCase();
  if (host.startsWith('[') && host.endsWith(']')) {
    host = host.substring(1, host.length - 1);
  }
  while (host.endsWith('.')) {
    host = host.substring(0, host.length - 1);
  }
  if (host.isEmpty) return false;
  if (host == 'localhost' || host == '::1') return true;
  for (final suffix in const [
    '.localhost',
    '.local',
    '.lan',
    '.internal',
    '.home.arpa',
  ]) {
    if (host.endsWith(suffix)) return true;
  }
  if (host.contains(':')) {
    return _isLocalIpv6(host);
  }
  final ipv4 = _parseIpv4(host);
  if (ipv4 != null) return _isLocalIpv4(ipv4);
  // Single-label host names are local service/Docker names (torrserver, hub).
  return !host.contains('.');
}

/// Computes the effective mpv `http-proxy` value for [url].
///
/// Returns the (trimmed) [proxy] only for external `http`/`https` URLs;
/// returns an empty string (`''`, direct) for empty/invalid/relative URLs,
/// non-http(s) schemes, loopback/LAN/local hosts and when no proxy is set.
String effectiveMpvHttpProxy({required String url, required String? proxy}) {
  final trimmedProxy = proxy?.trim() ?? '';
  if (trimmedProxy.isEmpty) return '';
  final trimmedUrl = url.trim();
  if (trimmedUrl.isEmpty) return '';
  final uri = Uri.tryParse(trimmedUrl);
  if (uri == null || !uri.hasScheme || uri.host.isEmpty) return '';
  final scheme = uri.scheme.toLowerCase();
  if (scheme != 'http' && scheme != 'https') return '';
  if (isLoopbackOrLocalMediaUrl(trimmedUrl)) return '';
  return trimmedProxy;
}

/// Tracks the last `http-proxy` value pushed to mpv so redundant property
/// updates are skipped and switching from an external stream to a local one
/// always resets the proxy to `''`.
class MpvHttpProxyTracker {
  String? _applied;

  /// Last value handed to mpv, or `null` when nothing was applied yet.
  String? get applied => _applied;

  /// Returns the new effective value to apply, or `null` when it is unchanged
  /// for the current [url] and [proxy].
  String? update({required String? url, required String? proxy}) {
    final next = effectiveMpvHttpProxy(url: url ?? '', proxy: proxy);
    if (next == _applied) return null;
    _applied = next;
    return next;
  }
}

bool _isLocalIpv4(List<int> bytes) {
  final a = bytes[0];
  final b = bytes[1];
  if (a == 0 || a == 10 || a == 127) return true;
  if (a == 172 && b >= 16 && b <= 31) return true;
  if (a == 192 && b == 168) return true;
  if (a == 169 && b == 254) return true;
  return false;
}

List<int>? _parseIpv4(String host) {
  final parts = host.split('.');
  if (parts.length != 4) return null;
  final out = <int>[];
  for (final part in parts) {
    if (part.isEmpty || part.length > 3) return null;
    for (final codeUnit in part.codeUnits) {
      if (codeUnit < 0x30 || codeUnit > 0x39) return null;
    }
    final value = int.tryParse(part);
    if (value == null || value < 0 || value > 255) return null;
    out.add(value);
  }
  return out;
}

bool _isLocalIpv6(String host) {
  final groups = _parseIpv6(host);
  if (groups == null) return false;
  final firstSixZero =
      groups[0] == 0 &&
      groups[1] == 0 &&
      groups[2] == 0 &&
      groups[3] == 0 &&
      groups[4] == 0 &&
      groups[5] == 0;
  // Unspecified (::) and loopback (::1).
  if (firstSixZero && groups[6] == 0 && (groups[7] == 0 || groups[7] == 1)) {
    return true;
  }
  // fc00::/7 unique local addresses.
  if ((groups[0] & 0xfe00) == 0xfc00) return true;
  // fe80::/10 link-local addresses.
  if ((groups[0] & 0xffc0) == 0xfe80) return true;
  // IPv4-mapped ::ffff:a.b.c.d — inspect the embedded IPv4 part.
  if (groups[0] == 0 &&
      groups[1] == 0 &&
      groups[2] == 0 &&
      groups[3] == 0 &&
      groups[4] == 0 &&
      groups[5] == 0xffff) {
    final v4 = [
      (groups[6] >> 8) & 0xff,
      groups[6] & 0xff,
      (groups[7] >> 8) & 0xff,
      groups[7] & 0xff,
    ];
    return _isLocalIpv4(v4);
  }
  return false;
}

List<int>? _parseIpv6(String input) {
  var host = input;
  if (host.startsWith('[') && host.endsWith(']')) {
    host = host.substring(1, host.length - 1);
  }
  final zone = host.indexOf('%');
  if (zone >= 0) host = host.substring(0, zone);
  if (!host.contains(':')) return null;
  if (host.contains('.')) {
    final lastColon = host.lastIndexOf(':');
    if (lastColon < 0) return null;
    final v4 = _parseIpv4(host.substring(lastColon + 1));
    if (v4 == null) return null;
    final hi = ((v4[0] << 8) | v4[1]).toRadixString(16);
    final lo = ((v4[2] << 8) | v4[3]).toRadixString(16);
    host = '${host.substring(0, lastColon + 1)}$hi:$lo';
  }
  final doubleColon = host.indexOf('::');
  if (doubleColon >= 0) {
    if (host.indexOf('::', doubleColon + 2) >= 0) return null;
    final leftRaw = host.substring(0, doubleColon);
    final rightRaw = host.substring(doubleColon + 2);
    final left = leftRaw.isEmpty ? <String>[] : leftRaw.split(':');
    final right = rightRaw.isEmpty ? <String>[] : rightRaw.split(':');
    final missing = 8 - left.length - right.length;
    if (missing < 1) return null;
    return _parseIpv6Groups([
      ...left,
      ...List<String>.filled(missing, '0'),
      ...right,
    ]);
  }
  final parts = host.split(':');
  if (parts.length != 8) return null;
  return _parseIpv6Groups(parts);
}

List<int>? _parseIpv6Groups(List<String> parts) {
  if (parts.length != 8) return null;
  final out = <int>[];
  for (final part in parts) {
    if (part.isEmpty || part.length > 4) return null;
    for (final codeUnit in part.codeUnits) {
      final isDigit = codeUnit >= 0x30 && codeUnit <= 0x39;
      final isHexLower = codeUnit >= 0x61 && codeUnit <= 0x66;
      final isHexUpper = codeUnit >= 0x41 && codeUnit <= 0x46;
      if (!isDigit && !isHexLower && !isHexUpper) return null;
    }
    final value = int.tryParse(part, radix: 16);
    if (value == null) return null;
    out.add(value);
  }
  return out;
}
