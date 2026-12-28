import 'dart:typed_data';

import '../../data/library_repository.dart';
import 'localization_clip_cache_contract.dart';

LocalizationClipCache createDefaultLocalizationClipCache({
  LibraryRepository? library,
}) {
  if (library == null) return MemoryLocalizationClipCache();
  return WebLocalizationClipCache(library);
}

/// Web has no persistent app file-system cache, so cue clips are stored as
/// blobs in Drift (IndexedDB/OPFS via sqlite3.wasm).
class WebLocalizationClipCache implements LocalizationClipCache {
  WebLocalizationClipCache(
    this.library, {
    this.maxTotalBytes = 300 * 1024 * 1024,
  });

  static final RegExp _clipPattern = RegExp(r'^voice\.cue\.\d{5}\.wav$');

  final LibraryRepository library;
  final int maxTotalBytes;

  void _validate(String cacheKey, String clipName) {
    if (cacheKey.trim().isEmpty) {
      throw ArgumentError('Не указан ключ кэша озвучки');
    }
    if (!_clipPattern.hasMatch(clipName)) {
      throw ArgumentError('Некорректное имя клипа озвучки');
    }
  }

  @override
  Future<CachedClip?> get(String cacheKey, String clipName) async {
    _validate(cacheKey, clipName);
    try {
      final row = await library.getLocalizationClip(cacheKey, clipName);
      final data = row?.data;
      if (data == null || data.isEmpty) return null;
      return CachedClip(bytes: data, sizeBytes: data.length);
    } catch (_) {
      return null;
    }
  }

  @override
  Future<CachedClip> put(
    String cacheKey,
    String clipName,
    Uint8List bytes,
  ) async {
    _validate(cacheKey, clipName);
    await library.saveLocalizationClip(
      cacheKey,
      clipName,
      data: bytes,
      sizeBytes: bytes.length,
    );
    try {
      await library.pruneLocalizationClips(maxTotalBytes);
    } catch (_) {
      // Pruning is best-effort and must never break playback.
    }
    return CachedClip(bytes: bytes, sizeBytes: bytes.length);
  }

  @override
  Future<void> clear(String cacheKey) async {
    try {
      await library.deleteLocalizationClips(cacheKey);
    } catch (_) {
      // Best-effort cleanup.
    }
  }

  @override
  Future<void> clearAll() async {
    try {
      await library.clearAllLocalizationClips();
    } catch (_) {
      // Best-effort cleanup.
    }
  }
}
