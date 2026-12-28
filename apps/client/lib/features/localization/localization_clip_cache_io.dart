import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import '../../data/library_repository.dart';
import 'localization_clip_cache_contract.dart';

LocalizationClipCache createDefaultLocalizationClipCache({
  LibraryRepository? library,
}) => IoLocalizationClipCache();

/// Stores cue clips as files under
/// `<app support>/localization_clips/<sha256(cacheKey)>/<clipName>`.
class IoLocalizationClipCache implements LocalizationClipCache {
  IoLocalizationClipCache({
    this.rootDirectory,
    this.maxTotalBytes = 300 * 1024 * 1024,
  });

  static final RegExp _clipPattern = RegExp(r'^voice\.cue\.\d{5}\.wav$');

  final Directory Function()? rootDirectory;
  final int maxTotalBytes;

  bool _bytesInitialized = false;
  int _trackedBytes = 0;

  Future<Directory> _root() async {
    final custom = rootDirectory;
    if (custom != null) return custom();
    final support = await getApplicationSupportDirectory();
    return Directory(p.join(support.path, 'localization_clips'));
  }

  void _validate(String cacheKey, String clipName) {
    if (cacheKey.trim().isEmpty) {
      throw ArgumentError('Не указан ключ кэша озвучки');
    }
    if (!_clipPattern.hasMatch(clipName)) {
      throw ArgumentError('Недопустимое имя клипа озвучки');
    }
  }

  String _cacheHash(String cacheKey) =>
      sha256.convert(utf8.encode(cacheKey)).toString();

  Future<File> _fileFor(String cacheKey, String clipName) async {
    final root = await _root();
    return File(p.join(root.path, _cacheHash(cacheKey), clipName));
  }

  @override
  Future<CachedClip?> get(String cacheKey, String clipName) async {
    _validate(cacheKey, clipName);
    try {
      final file = await _fileFor(cacheKey, clipName);
      if (!await file.exists()) return null;
      final size = await file.length();
      try {
        await file.setLastModified(DateTime.now());
      } catch (_) {
        // LRU timestamp is best-effort.
      }
      return CachedClip(filePath: file.path, sizeBytes: size);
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
    final file = await _fileFor(cacheKey, clipName);
    final dir = file.parent;
    if (!await dir.exists()) {
      await dir.create(recursive: true);
    }
    if (maxTotalBytes > 0 && !_bytesInitialized) {
      await _refreshTrackedBytes();
    }
    var previousSize = 0;
    try {
      if (await file.exists()) previousSize = await file.length();
    } catch (_) {
      previousSize = 0;
    }
    final temp = File('${file.path}.tmp');
    await temp.writeAsBytes(bytes, flush: true);
    if (await file.exists()) {
      await file.delete();
    }
    await temp.rename(file.path);
    if (maxTotalBytes > 0) {
      _trackedBytes += bytes.length - previousSize;
      if (_trackedBytes < 0) _trackedBytes = 0;
      if (_trackedBytes > maxTotalBytes) {
        await _pruneIfNeeded();
      }
    }
    return CachedClip(filePath: file.path, sizeBytes: bytes.length);
  }

  Future<void> _refreshTrackedBytes() async {
    try {
      final root = await _root();
      if (!await root.exists()) {
        _trackedBytes = 0;
        _bytesInitialized = true;
        return;
      }
      var total = 0;
      await for (final entity in root.list(
        recursive: true,
        followLinks: false,
      )) {
        if (entity is! File || !entity.path.endsWith('.wav')) continue;
        try {
          total += await entity.length();
        } catch (_) {
          // Ignore files removed concurrently.
        }
      }
      _trackedBytes = total;
    } catch (_) {
      _trackedBytes = 0;
    }
    _bytesInitialized = true;
  }

  Future<void> _pruneIfNeeded() async {
    if (maxTotalBytes <= 0) return;
    try {
      final root = await _root();
      if (!await root.exists()) {
        _trackedBytes = 0;
        return;
      }
      final files = <({File file, int size, DateTime modified})>[];
      var total = 0;
      await for (final entity in root.list(
        recursive: true,
        followLinks: false,
      )) {
        if (entity is! File) continue;
        if (!entity.path.endsWith('.wav')) continue;
        final stat = await entity.stat();
        total += stat.size;
        files.add((file: entity, size: stat.size, modified: stat.modified));
      }
      if (total <= maxTotalBytes) {
        _trackedBytes = total;
        return;
      }
      files.sort((a, b) => a.modified.compareTo(b.modified));
      for (final entry in files) {
        if (total <= maxTotalBytes) break;
        try {
          await entry.file.delete();
          total -= entry.size;
        } catch (_) {
          // Keep pruning remaining files.
        }
      }
      _trackedBytes = total;
    } catch (_) {
      // Pruning is best-effort and must never break playback.
      _bytesInitialized = false;
    }
  }

  @override
  Future<void> clear(String cacheKey) async {
    try {
      final root = await _root();
      final dir = Directory(p.join(root.path, _cacheHash(cacheKey)));
      if (await dir.exists()) {
        await dir.delete(recursive: true);
      }
      _bytesInitialized = false;
      _trackedBytes = 0;
    } catch (_) {
      // Best-effort cleanup.
    }
  }

  @override
  Future<void> clearAll() async {
    try {
      final root = await _root();
      if (await root.exists()) {
        await root.delete(recursive: true);
      }
      _bytesInitialized = false;
      _trackedBytes = 0;
    } catch (_) {
      // Best-effort cleanup.
    }
  }
}
