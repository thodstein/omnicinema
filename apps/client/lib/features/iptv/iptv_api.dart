import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import '../localization/localization_api.dart';
import '../localization/localization_models.dart';
import 'iptv_models.dart';

class IptvApiException implements Exception {
  IptvApiException(this.message, {this.statusCode = 0});

  final String message;
  final int statusCode;

  @override
  String toString() => message;
}

/// HTTP client for the Hub IPTV endpoints.
class IptvApi {
  IptvApi({required this.client});

  final http.Client client;

  Future<List<IptvChannel>> fetchChannels(
    HubSettings settings, {
    String? group,
  }) async {
    final base = normalizeHubBaseUrl(settings.baseUrl);
    var uri = Uri.parse('$base/api/v1/iptv/channels');
    if (group != null && group.trim().isNotEmpty) {
      uri = uri.replace(queryParameters: {'group': group.trim()});
    }
    final response = await client
        .get(
          uri,
          headers: {
            'Authorization': 'Bearer ${settings.token.trim()}',
            'Accept': 'application/json',
          },
        )
        .timeout(const Duration(seconds: 35));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      var message = 'Не удалось загрузить IPTV-каналы';
      try {
        final decoded = jsonDecode(utf8.decode(response.bodyBytes));
        if (decoded is Map<String, dynamic> && decoded['error'] is String) {
          message = decoded['error'] as String;
        }
      } catch (_) {}
      throw IptvApiException(message, statusCode: response.statusCode);
    }
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map<String, dynamic>) {
        final raw = (decoded['channels'] as List?) ?? const [];
        return raw
            .whereType<Map<String, dynamic>>()
            .map(IptvChannel.fromJson)
            .where((c) => c.id.isNotEmpty && c.name.isNotEmpty)
            .toList(growable: false);
      }
    } catch (_) {
      // fall through
    }
    throw IptvApiException(
      'Некорректный ответ сервера IPTV',
      statusCode: response.statusCode,
    );
  }
}
