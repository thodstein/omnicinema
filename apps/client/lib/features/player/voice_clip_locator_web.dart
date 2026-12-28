import 'dart:js_interop';
import 'dart:typed_data';

import 'package:web/web.dart' as web;

import 'voice_clip_locator_contract.dart';

VoiceClipLocator createDefaultVoiceClipLocator() => WebVoiceClipLocator();

/// Web locator: browsers cannot attach Bearer headers to media elements, so
/// fetched clip bytes are exposed as a Blob object URL and revoked on dispose.
class WebVoiceClipLocator implements VoiceClipLocator {
  static final RegExp _clipPattern = RegExp(r'^voice\.cue\.\d{5}\.wav$');

  final Map<String, String> _urls = {};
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
    final existing = _urls[clipName];
    if (existing != null) return existing;
    if (bytes == null) {
      throw StateError('Нет данных клипа озвучки «$clipName»');
    }
    final blob = web.Blob([bytes.toJS].toJS);
    final url = web.URL.createObjectURL(blob);
    _urls[clipName] = url;
    return url;
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    for (final url in _urls.values) {
      web.URL.revokeObjectURL(url);
    }
    _urls.clear();
  }
}
