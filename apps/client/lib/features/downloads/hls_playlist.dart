/// Parsed HLS media playlist segment with optional AES-128 encryption info.
class HlsKeyInfo {
  const HlsKeyInfo({required this.uri, this.iv});

  final Uri uri;

  /// Explicit 16-byte IV from `#EXT-X-KEY:IV=0x...`; null means the IV is
  /// derived from the media sequence number (RFC 8216 §5.2).
  final List<int>? iv;
}

class HlsSegment {
  const HlsSegment({required this.uri, required this.sequence, this.key});

  final Uri uri;
  final int sequence;
  final HlsKeyInfo? key;
}

class HlsMediaPlaylist {
  const HlsMediaPlaylist({this.initUri, required this.segments});

  final Uri? initUri;
  final List<HlsSegment> segments;

  bool get isEncrypted => segments.any((segment) => segment.key != null);
}

/// Parses attributes of an HLS tag line such as
/// `METHOD=AES-128,URI="key.bin",IV=0x...` into a map.
Map<String, String> parseHlsAttributes(String raw) {
  final result = <String, String>{};
  final pattern = RegExp(r'([A-Za-z0-9-]+)=("[^"]*"|[^,]*)');
  for (final match in pattern.allMatches(raw)) {
    final key = match.group(1)?.toUpperCase();
    if (key == null) continue;
    var value = match.group(2)?.trim() ?? '';
    if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) {
      value = value.substring(1, value.length - 1);
    }
    result[key] = value;
  }
  return result;
}

/// Parses a 128-bit hex IV (`0x...`) into 16 bytes.
List<int> parseHlsIv(String raw) {
  var hex = raw.trim();
  if (hex.toLowerCase().startsWith('0x')) hex = hex.substring(2);
  if (hex.isEmpty || !RegExp(r'^[0-9a-fA-F]+$').hasMatch(hex)) {
    throw const FormatException('некорректный IV в HLS-плейлисте');
  }
  if (hex.length > 32) {
    throw const FormatException('IV в HLS-плейлисте слишком длинный');
  }
  hex = hex.padLeft(32, '0');
  final out = <int>[];
  for (var i = 0; i < 32; i += 2) {
    out.add(int.parse(hex.substring(i, i + 2), radix: 16));
  }
  return out;
}

/// Default HLS AES-128 IV: 128-bit big-endian media sequence number.
List<int> hlsSequenceIv(int sequence) {
  final value = sequence < 0 ? 0 : sequence;
  final out = List<int>.filled(16, 0);
  var remaining = value;
  for (var i = 15; i >= 8; i--) {
    out[i] = remaining & 0xff;
    remaining >>= 8;
  }
  return out;
}

/// Parses an HLS media playlist (not a master playlist) resolving segment,
/// key and init-map URIs against [baseUri]. Throws [FormatException] for
/// unsupported encryption methods, missing key URIs or byte-range playlists.
HlsMediaPlaylist parseHlsMediaPlaylist(String text, Uri baseUri) {
  var mediaSequence = 0;
  HlsKeyInfo? currentKey;
  Uri? initUri;
  final segments = <HlsSegment>[];
  final lines = text
      .split(RegExp(r'\r?\n'))
      .map((line) => line.trim())
      .where((line) => line.isNotEmpty);
  for (final line in lines) {
    if (line.startsWith('#EXT-X-MEDIA-SEQUENCE:')) {
      mediaSequence =
          int.tryParse(
            line.substring('#EXT-X-MEDIA-SEQUENCE:'.length).trim(),
          ) ??
          0;
      if (mediaSequence < 0) mediaSequence = 0;
      continue;
    }
    if (line.startsWith('#EXT-X-KEY:')) {
      final attrs = parseHlsAttributes(line.substring('#EXT-X-KEY:'.length));
      final method = (attrs['METHOD'] ?? '').toUpperCase();
      if (method.isEmpty || method == 'NONE') {
        currentKey = null;
        continue;
      }
      if (method != 'AES-128') {
        throw FormatException(
          'метод шифрования HLS $method не поддерживается для офлайн-загрузки '
          '(поддерживается только AES-128)',
        );
      }
      final rawUri = attrs['URI']?.trim() ?? '';
      if (rawUri.isEmpty) {
        throw const FormatException('в HLS-ключе отсутствует URI');
      }
      final keyUri = Uri.tryParse(rawUri);
      if (keyUri == null) {
        throw const FormatException('в HLS-ключе некорректный URI');
      }
      final resolvedKey = baseUri.resolveUri(keyUri);
      if (!(resolvedKey.scheme == 'http' || resolvedKey.scheme == 'https')) {
        throw const FormatException('URI HLS-ключа должен быть http(s)');
      }
      final rawIv = attrs['IV'] ?? '';
      final iv = rawIv.isEmpty ? null : parseHlsIv(rawIv);
      currentKey = HlsKeyInfo(uri: resolvedKey, iv: iv);
      continue;
    }
    if (line.startsWith('#EXT-X-MAP:')) {
      final attrs = parseHlsAttributes(line.substring('#EXT-X-MAP:'.length));
      final rawUri = attrs['URI'] ?? '';
      final uri = Uri.tryParse(rawUri);
      if (uri != null) {
        initUri = baseUri.resolveUri(uri);
      }
      continue;
    }
    if (line.startsWith('#EXT-X-BYTERANGE')) {
      throw const FormatException(
        'HLS с EXT-X-BYTERANGE не поддерживается для офлайн-загрузки',
      );
    }
    if (line.startsWith('#')) continue;
    final uri = baseUri.resolve(line);
    segments.add(
      HlsSegment(
        uri: uri,
        sequence: mediaSequence + segments.length,
        key: currentKey,
      ),
    );
  }
  return HlsMediaPlaylist(initUri: initUri, segments: segments);
}
