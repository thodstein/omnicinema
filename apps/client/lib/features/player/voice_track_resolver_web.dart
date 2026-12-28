import 'dart:js_interop';
import 'dart:typed_data';

import 'package:http/http.dart' as http;
import 'package:web/web.dart' as web;

import '../localization/localization_api.dart';
import '../localization/localization_models.dart';
import 'voice_track_contract.dart';

VoiceTrackResolver createDefaultVoiceTrackResolver({
  required http.Client client,
}) {
  return _WebVoiceTrackResolver(client: client);
}

class _WebVoiceTrackResolver implements VoiceTrackResolver {
  _WebVoiceTrackResolver({required this.client});

  final http.Client client;
  final List<String> _objectUrls = [];

  @override
  Future<VoiceTrackSource> resolve(
    HubSettings settings,
    String artifactPath,
  ) async {
    final base = normalizeHubBaseUrl(settings.baseUrl);
    final path = artifactPath.startsWith('/') ? artifactPath : '/$artifactPath';
    final response = await client
        .get(
          Uri.parse('$base$path'),
          headers: {
            'Authorization': 'Bearer ${settings.token.trim()}',
            'Accept': 'audio/*',
          },
        )
        .timeout(const Duration(seconds: 60));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw StateError(
        'Не удалось загрузить голосовую дорожку (${response.statusCode})',
      );
    }
    final Uint8List bytes = response.bodyBytes;
    final blob = web.Blob([bytes.toJS].toJS);
    final objectUrl = web.URL.createObjectURL(blob);
    _objectUrls.add(objectUrl);
    return VoiceTrackSource(url: objectUrl);
  }

  @override
  Future<void> dispose() async {
    for (final url in _objectUrls) {
      web.URL.revokeObjectURL(url);
    }
    _objectUrls.clear();
  }
}
