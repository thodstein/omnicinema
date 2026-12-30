import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import '../features/localization/localization_models.dart';
import 'hub_models.dart';

class HubApiException implements Exception {
  HubApiException(this.message, {this.statusCode = 0});

  final String message;
  final int statusCode;

  @override
  String toString() => message;
}

String normalizeHubUrl(String raw) {
  var value = raw.trim();
  while (value.endsWith('/')) {
    value = value.substring(0, value.length - 1);
  }
  if (value.isEmpty) return '';
  final parsed = Uri.tryParse(value);
  if (parsed == null ||
      !(parsed.scheme == 'http' || parsed.scheme == 'https') ||
      parsed.host.isEmpty) {
    return '';
  }
  if (parsed.path.endsWith('/api/v1')) {
    final trimmed = parsed.path.substring(0, parsed.path.length - 7);
    return parsed
        .replace(path: trimmed)
        .toString()
        .replaceAll(RegExp(r'/$'), '');
  }
  return value;
}

/// Typed HTTP client for the OmniCinema Hub (catalog, streams, torrents).
class OmniHubClient {
  OmniHubClient({required this.client});

  final http.Client client;
  static const Duration _timeout = Duration(seconds: 15);

  Uri _uri(HubSettings settings, String path, [Map<String, String>? query]) {
    final base = normalizeHubUrl(settings.baseUrl);
    final uri = Uri.parse('$base$path');
    return query == null ? uri : uri.replace(queryParameters: query);
  }

  Map<String, String> _headers(HubSettings settings, {bool json = false}) {
    final headers = <String, String>{
      'Authorization': 'Bearer ${settings.token.trim()}',
      'Accept': 'application/json',
    };
    if (json) headers['Content-Type'] = 'application/json';
    return headers;
  }

  Never _throwHttp(int status, String body, String fallback) {
    var message = fallback;
    try {
      final decoded = jsonDecode(body);
      if (decoded is Map<String, dynamic> && decoded['error'] is String) {
        message = decoded['error'] as String;
      }
    } catch (_) {
      // keep fallback
    }
    throw HubApiException(message, statusCode: status);
  }

  Future<Map<String, dynamic>> _decodeJson(
    http.Response response,
    String fallback,
  ) async {
    if (response.statusCode < 200 || response.statusCode >= 300) {
      _throwHttp(response.statusCode, response.body, fallback);
    }
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map<String, dynamic>) return decoded;
    } catch (_) {
      // fall through
    }
    throw HubApiException(
      'Некорректный ответ сервера',
      statusCode: response.statusCode,
    );
  }

  Future<List<CatalogShelf>> catalogHome(
    HubSettings settings, {
    String profileType = 'standard',
    String? category,
  }) async {
    final query = <String, String>{'profile_type': profileType};
    if (category != null && category.trim().isNotEmpty) {
      query['category'] = category.trim();
    }
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/home', query),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить витрины каталога',
    );
    final raw = (payload['shelves'] as List?) ?? const [];
    final shelves = raw
        .whereType<Map<String, dynamic>>()
        .map(CatalogShelf.fromJson)
        .toList(growable: false);
    // Empty shelves on a healthy Hub (no providers configured) is valid.
    return shelves;
  }

  Future<List<MediaCard>> catalogSearch(
    HubSettings settings,
    String query, {
    String profileType = 'standard',
    String? category,
  }) async {
    final params = <String, String>{
      'q': query.trim(),
      'profile_type': profileType,
    };
    if (category != null && category.trim().isNotEmpty) {
      params['category'] = category.trim();
    }
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/search', params),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(response, 'Не удалось выполнить поиск');
    final raw = (payload['items'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MediaCard.fromJson)
        .toList(growable: false);
  }

  Future<List<MediaCard>> similar(
    HubSettings settings, {
    required String profileType,
    String? category,
    String excludeId = '',
    String mediaType = '',
    String genre = '',
    int limit = 12,
  }) async {
    final params = <String, String>{
      'profile_type': profileType,
      'limit': '$limit',
    };
    if (category != null && category.trim().isNotEmpty) {
      params['category'] = category.trim();
    }
    if (excludeId.trim().isNotEmpty) {
      params['exclude_id'] = excludeId.trim();
    }
    if (mediaType.trim().isNotEmpty) {
      params['media_type'] = mediaType.trim();
    }
    if (genre.trim().isNotEmpty) {
      params['genre'] = genre.trim();
    }
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/similar', params),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить похожие материалы',
    );
    final raw = (payload['items'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MediaCard.fromJson)
        .toList(growable: false);
  }

  /// Reports whether the Hub health matrix marks TorrServer as "ok".
  /// Missing/unreadable health data is treated as available so callers never
  /// reorder streams when the endpoint cannot be queried.
  Future<bool> isTorrentServerAvailable(HubSettings settings) async {
    try {
      final response = await client
          .get(_uri(settings, '/api/v1/health'), headers: _headers(settings))
          .timeout(const Duration(seconds: 4));
      if (response.statusCode < 200 || response.statusCode >= 300) {
        return true;
      }
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is! Map<String, dynamic>) return true;
      final providers = decoded['providers'];
      if (providers is! List) return true;
      for (final item in providers) {
        if (item is Map && item['name'] == 'torrserver') {
          return item['status'] == 'ok';
        }
      }
      return true;
    } catch (_) {
      return true;
    }
  }

  Future<void> stopTorrent(HubSettings settings, {required String hash}) async {
    final clean = hash.trim();
    if (clean.isEmpty) return;
    final response = await client
        .post(
          _uri(settings, '/api/v1/torrents/stop'),
          headers: _headers(settings, json: true),
          body: jsonEncode({'hash': clean}),
        )
        .timeout(const Duration(seconds: 10));
    await _decodeJson(response, 'Не удалось освободить буфер TorrServer');
  }

  Future<List<StreamOption>> resolveStreams(
    HubSettings settings,
    ResolveRequest request,
  ) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/streams/resolve'),
          headers: _headers(settings, json: true),
          body: jsonEncode(request.toJson()),
        )
        .timeout(_timeout);
    if (response.statusCode < 200 || response.statusCode >= 300) {
      _throwHttp(
        response.statusCode,
        response.body,
        'Не удалось подобрать потоки',
      );
    }
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is List) {
        return decoded
            .whereType<Map<String, dynamic>>()
            .map(StreamOption.fromJson)
            .toList(growable: false);
      }
      if (decoded == null) return const [];
    } catch (_) {
      // fall through
    }
    throw HubApiException(
      'Некорректный ответ сервера',
      statusCode: response.statusCode,
    );
  }

  Future<SkipMarkers> introMarkers(
    HubSettings settings, {
    String imdbId = '',
    int tmdbId = 0,
    int season = 0,
    int episode = 0,
  }) async {
    final query = <String, String>{};
    if (imdbId.trim().isNotEmpty) query['imdb_id'] = imdbId.trim();
    if (tmdbId > 0) query['tmdb_id'] = '$tmdbId';
    if (season > 0 && episode > 0) {
      query['season'] = '$season';
      query['episode'] = '$episode';
    }
    final response = await client
        .get(
          _uri(settings, '/api/v1/intro/markers', query),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить маркеры интро и титров',
    );
    if (payload['enabled'] == false) return const SkipMarkers();
    return SkipMarkers.fromJson(payload);
  }

  Future<TorrentCacheStats> torrentStats(
    HubSettings settings, {
    required String hash,
  }) async {
    final response = await client
        .get(
          _uri(settings, '/api/v1/torrents/stats', {'hash': hash.trim()}),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить статистику TorrServer',
    );
    final stats = payload['cache_stats'];
    if (stats is Map<String, dynamic>) {
      return TorrentCacheStats.fromJson(stats);
    }
    throw HubApiException(
      'Некорректный ответ сервера',
      statusCode: response.statusCode,
    );
  }

  Future<TorrentStreamResult> torrentStream(
    HubSettings settings, {
    required String magnetUri,
    required String deviceClass,
    int fileIndex = 0,
  }) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/torrents/stream'),
          headers: _headers(settings, json: true),
          body: jsonEncode({
            'magnet_uri': magnetUri,
            'device_class': deviceClass,
            'file_index': fileIndex,
          }),
        )
        .timeout(const Duration(seconds: 30));
    final payload = await _decodeJson(
      response,
      'TorrServer недоступен или не принял торрент',
    );
    return TorrentStreamResult.fromJson(payload);
  }
}
