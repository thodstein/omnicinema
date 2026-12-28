import 'dart:collection';
import 'dart:typed_data';

/// Location of a cached voice-over cue clip.
///
/// Native platforms return a file path, Web returns in-memory bytes (stored in
/// Drift/IndexedDB) and tests may use the in-memory implementation directly.
class CachedClip {
  const CachedClip({this.filePath, this.bytes, this.sizeBytes = 0});

  final String? filePath;
  final Uint8List? bytes;
  final int sizeBytes;

  bool get hasFilePath => filePath != null && filePath!.trim().isNotEmpty;
  bool get hasBytes => bytes != null;

  int get effectiveSize {
    if (sizeBytes > 0) return sizeBytes;
    return bytes?.length ?? 0;
  }
}

/// Persistent cache for cue voice-over clips keyed by localization cache key.
abstract class LocalizationClipCache {
  Future<CachedClip?> get(String cacheKey, String clipName);

  Future<CachedClip> put(String cacheKey, String clipName, Uint8List bytes);

  Future<void> clear(String cacheKey);

  Future<void> clearAll();
}

/// In-memory LRU cache used by tests and as a safe fallback.
class MemoryLocalizationClipCache implements LocalizationClipCache {
  MemoryLocalizationClipCache({this.maxBytes = 300 * 1024 * 1024});

  final int maxBytes;
  final LinkedHashMap<String, Uint8List> _entries = LinkedHashMap();
  int _totalBytes = 0;

  String _key(String cacheKey, String clipName) => '$cacheKey\u0000$clipName';

  @override
  Future<CachedClip?> get(String cacheKey, String clipName) async {
    final key = _key(cacheKey, clipName);
    final bytes = _entries.remove(key);
    if (bytes == null) return null;
    _entries[key] = bytes;
    return CachedClip(bytes: bytes, sizeBytes: bytes.length);
  }

  @override
  Future<CachedClip> put(
    String cacheKey,
    String clipName,
    Uint8List bytes,
  ) async {
    final key = _key(cacheKey, clipName);
    final previous = _entries.remove(key);
    if (previous != null) _totalBytes -= previous.length;
    _entries[key] = bytes;
    _totalBytes += bytes.length;
    if (maxBytes > 0) {
      while (_totalBytes > maxBytes && _entries.isNotEmpty) {
        final oldestKey = _entries.keys.first;
        final removed = _entries.remove(oldestKey);
        if (removed != null) _totalBytes -= removed.length;
      }
    }
    return CachedClip(bytes: bytes, sizeBytes: bytes.length);
  }

  @override
  Future<void> clear(String cacheKey) async {
    final prefix = '$cacheKey\u0000';
    final keys = _entries.keys.where((k) => k.startsWith(prefix)).toList();
    for (final key in keys) {
      final removed = _entries.remove(key);
      if (removed != null) _totalBytes -= removed.length;
    }
  }

  @override
  Future<void> clearAll() async {
    _entries.clear();
    _totalBytes = 0;
  }
}
