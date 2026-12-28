import '../localization/localization_models.dart';

/// Playable voice-track location returned by a [VoiceTrackResolver].
class VoiceTrackSource {
  const VoiceTrackSource({required this.url, this.headers});

  final String url;
  final Map<String, String>? headers;
}

/// Resolves an authenticated Hub artifact URL into something the playback
/// backend can open. Native engines can send Bearer headers directly; web
/// browsers load media/tracks without custom headers, so the web resolver
/// fetches the artifact in Dart and hands out an object/blob URL.
abstract class VoiceTrackResolver {
  Future<VoiceTrackSource> resolve(HubSettings settings, String artifactPath);
  Future<void> dispose();
}
