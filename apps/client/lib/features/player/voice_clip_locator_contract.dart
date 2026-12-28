import 'dart:typed_data';

/// Turns downloaded voice-over cue clip bytes (or a cached file) into a
/// locator string accepted by [PlaybackBackend.open].
///
/// Native platforms use a local file path; Web creates an object (blob) URL
/// that is revoked on [dispose].
abstract class VoiceClipLocator {
  Future<String> locate(
    String clipName, {
    Uint8List? bytes,
    String? cachedFilePath,
  });

  Future<void> dispose();
}
