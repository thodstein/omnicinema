import 'package:http/http.dart' as http;

import '../localization/localization_api.dart';
import '../localization/localization_models.dart';
import 'voice_track_contract.dart';

VoiceTrackResolver createDefaultVoiceTrackResolver({
  required http.Client client,
}) {
  return _NativeVoiceTrackResolver(client: client);
}

class _NativeVoiceTrackResolver implements VoiceTrackResolver {
  _NativeVoiceTrackResolver({required this.client});

  final http.Client client;

  @override
  Future<VoiceTrackSource> resolve(
    HubSettings settings,
    String artifactPath,
  ) async {
    final base = normalizeHubBaseUrl(settings.baseUrl);
    final path = artifactPath.startsWith('/') ? artifactPath : '/$artifactPath';
    return VoiceTrackSource(
      url: '$base$path',
      headers: {'Authorization': 'Bearer ${settings.token.trim()}'},
    );
  }

  @override
  Future<void> dispose() async {}
}
