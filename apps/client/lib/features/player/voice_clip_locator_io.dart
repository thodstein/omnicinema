import 'dart:io';
import 'dart:typed_data';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'voice_clip_locator_contract.dart';

VoiceClipLocator createDefaultVoiceClipLocator() => IoVoiceClipLocator();

/// Native locator: returns cached clip files directly and materializes
/// in-memory bytes into a temporary cache file when needed.
class IoVoiceClipLocator implements VoiceClipLocator {
  static final RegExp _clipPattern = RegExp(r'^voice\.cue\.\d{5}\.wav$');

  Directory? _tempDir;
  bool _disposed = false;

  @override
  Future<String> locate(
    String clipName, {
    Uint8List? bytes,
    String? cachedFilePath,
  }) async {
    if (!_clipPattern.hasMatch(clipName)) {
      throw ArgumentError('Некорректное имя клипа озвучки');
    }
    if (_disposed) {
      throw StateError('Загрузчик озвучки остановлен');
    }
    if (cachedFilePath != null && cachedFilePath.trim().isNotEmpty) {
      final cached = File(cachedFilePath);
      if (await cached.exists()) return cachedFilePath;
    }
    if (bytes == null) {
      throw StateError('Нет данных клипа озвучки «$clipName»');
    }
    Directory dir;
    final existing = _tempDir;
    if (existing != null) {
      dir = existing;
    } else {
      Directory base;
      try {
        base = await getTemporaryDirectory();
      } catch (_) {
        base = Directory.systemTemp;
      }
      dir = Directory(
        p.join(
          base.path,
          'omnicinema_voice_${DateTime.now().microsecondsSinceEpoch}_${identityHashCode(this)}',
        ),
      );
      await dir.create(recursive: true);
      _tempDir = dir;
    }
    if (_disposed) {
      throw StateError('Загрузчик озвучки остановлен');
    }
    final file = File(p.join(dir.path, clipName));
    await file.writeAsBytes(bytes, flush: true);
    return file.path;
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    final dir = _tempDir;
    _tempDir = null;
    if (dir == null) return;
    try {
      if (await dir.exists()) {
        await dir.delete(recursive: true);
      }
    } catch (_) {
      // Temp cleanup is best-effort.
    }
  }
}
