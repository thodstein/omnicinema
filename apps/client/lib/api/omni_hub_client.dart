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

/// Result of `POST /api/v1/streams/resolve`: ranked options plus whether the
/// Hub cut slow sources off at its 4.5 s deadline (`X-Omni-Partial: 1`).
///
/// A partial result is topped up by repeating the request shortly after: the
/// Hub then re-queries only the timed-out balancers and merges their warmed
/// options into the cached list.
class StreamsResolveResult {
  const StreamsResolveResult({required this.options, this.partial = false});

  final List<StreamOption> options;
  final bool partial;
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
  OmniHubClient({required this.client, this.profileToken});

  final http.Client client;
  static const Duration _timeout = Duration(seconds: 15);

  /// Optional profile scope token issued by [createProfileSession]; sent as
  /// `X-Omni-Profile` on every request when non-empty.
  String? profileToken;

  void setProfileToken(String? token) {
    final trimmed = token?.trim() ?? '';
    profileToken = trimmed.isEmpty ? null : trimmed;
  }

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
    final profile = profileToken?.trim() ?? '';
    if (profile.isNotEmpty) {
      headers['X-Omni-Profile'] = profile;
    }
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

  /// Issues a profile scope token (`POST /api/v1/profiles/session`) used as
  /// `X-Omni-Profile` so the Hub can enforce profile restrictions (Kids
  /// rating white-list) server-side.
  Future<ProfileSession> createProfileSession(
    HubSettings settings,
    String profileType,
  ) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/profiles/session'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{
            'profile_type': profileType.trim(),
          }),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось создать сессию профиля',
    );
    final session = ProfileSession.fromJson(payload);
    if (session.token.isEmpty) {
      throw HubApiException(
        'Некорректный ответ сервера',
        statusCode: response.statusCode,
      );
    }
    return session;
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
    final result = await resolveStreamsResult(settings, request);
    return result.options;
  }

  /// Resolves streams and reports whether the Hub cut slow sources off at its
  /// 4.5 s deadline (`X-Omni-Partial: 1`).
  ///
  /// A partial result is topped up by repeating the request shortly after:
  /// the Hub re-queries only the timed-out balancers and merges their warmed
  /// options in.
  Future<StreamsResolveResult> resolveStreamsResult(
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
    final partial = response.headers.entries.any(
      (entry) =>
          entry.key.toLowerCase() == 'x-omni-partial' &&
          entry.value.trim() == '1',
    );
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is List) {
        return StreamsResolveResult(
          options: decoded
              .whereType<Map<String, dynamic>>()
              .map(StreamOption.fromJson)
              .toList(growable: false),
          partial: partial,
        );
      }
      if (decoded == null) {
        return StreamsResolveResult(
          options: const <StreamOption>[],
          partial: partial,
        );
      }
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
    int malId = 0,
    int season = 0,
    int episode = 0,
    int episodeLength = 0,
    String youtubeId = '',
    List<String> categories = const [],
  }) async {
    final query = <String, String>{};
    if (imdbId.trim().isNotEmpty) query['imdb_id'] = imdbId.trim();
    if (tmdbId > 0) query['tmdb_id'] = '$tmdbId';
    if (malId > 0) query['mal_id'] = '$malId';
    if (season > 0 && episode > 0) {
      query['season'] = '$season';
      query['episode'] = '$episode';
    }
    if (episodeLength > 0) query['episode_length'] = '$episodeLength';
    if (youtubeId.trim().isNotEmpty) query['youtube_id'] = youtubeId.trim();
    final cleanedCategories = <String>[];
    for (final raw in categories) {
      final value = raw.trim();
      if (value.isNotEmpty && !cleanedCategories.contains(value)) {
        cleanedCategories.add(value);
      }
    }
    if (cleanedCategories.isNotEmpty) {
      query['categories'] = cleanedCategories.join(',');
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

  /// Searches EPG programs across channels
  /// (`GET /api/v1/iptv/programs/search?q=&limit=`).
  Future<List<ProgramHit>> searchPrograms(
    HubSettings settings,
    String query, {
    int limit = 30,
  }) async {
    final safeLimit = limit < 1 ? 1 : (limit > 100 ? 100 : limit);
    final params = <String, String>{'q': query.trim(), 'limit': '$safeLimit'};
    final response = await client
        .get(
          _uri(settings, '/api/v1/iptv/programs/search', params),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось выполнить поиск по телепрограмме',
    );
    final raw = (payload['items'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(ProgramHit.fromJson)
        .toList(growable: false);
  }

  /// Starts an AceStream session (`POST /api/v1/iptv/acestream/start`) and
  /// returns the `play_url` from the Hub. Non-2xx responses raise
  /// [HubApiException] with the server-provided `error` message when present.
  Future<String> startAceStream(HubSettings settings, String contentId) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/iptv/acestream/start'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{'id': contentId.trim()}),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(response, 'AceStream недоступен');
    final playUrl = (payload['play_url'] ?? '').toString().trim();
    if (playUrl.isEmpty) {
      throw HubApiException(
        'AceStream не вернул ссылку на поток',
        statusCode: response.statusCode,
      );
    }
    return playUrl;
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

  /// Seasons with episodes for a series (`GET /catalog/seasons`).
  Future<List<MediaSeason>> catalogSeasons(
    HubSettings settings, {
    required String mediaId,
    int? season,
    String profileType = 'standard',
  }) async {
    final query = <String, String>{
      'media_id': mediaId.trim(),
      'profile_type': profileType,
    };
    if (season != null) query['season'] = '$season';
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/seasons', query),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить список сезонов и серий',
    );
    final raw = (payload['seasons'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MediaSeason.fromJson)
        .toList(growable: false);
  }

  /// Trailers and featurettes for a title (`GET /catalog/videos`).
  Future<List<MediaVideo>> catalogVideos(
    HubSettings settings, {
    required String mediaId,
    String? title,
    int? year,
    String? mediaType,
    String profileType = 'standard',
  }) async {
    final query = <String, String>{
      'media_id': mediaId.trim(),
      'profile_type': profileType,
    };
    if (title != null && title.trim().isNotEmpty) {
      query['title'] = title.trim();
    }
    if (year != null && year > 0) query['year'] = '$year';
    if (mediaType != null && mediaType.trim().isNotEmpty) {
      query['media_type'] = mediaType.trim();
    }
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/videos', query),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить трейлеры и видео',
    );
    final raw = (payload['videos'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MediaVideo.fromJson)
        .toList(growable: false);
  }

  /// Searches people by name (`GET /catalog/people?q=`).
  Future<List<MediaPerson>> searchPeople(
    HubSettings settings, {
    required String query,
    int limit = 10,
    String profileType = 'standard',
  }) async {
    final safeLimit = limit < 1 ? 1 : (limit > 20 ? 20 : limit);
    final params = <String, String>{
      'q': query.trim(),
      'limit': '$safeLimit',
      'profile_type': profileType,
    };
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/people', params),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось найти людей по запросу',
    );
    final raw = (payload['people'] as List?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MediaPerson.fromJson)
        .toList(growable: false);
  }

  /// Person details and their works (`GET /catalog/people?id=`).
  Future<PersonWorks> personWorks(
    HubSettings settings, {
    required int personId,
    int limit = 18,
    String profileType = 'standard',
  }) async {
    final safeLimit = limit < 1 ? 1 : (limit > 30 ? 30 : limit);
    final params = <String, String>{
      'id': '$personId',
      'limit': '$safeLimit',
      'profile_type': profileType,
    };
    final response = await client
        .get(
          _uri(settings, '/api/v1/catalog/people', params),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить работы персоны',
    );
    return PersonWorks.fromJson(payload);
  }

  /// Episode release calendar for followed shows (`POST /catalog/schedule`).
  Future<ScheduleResult> catalogSchedule(
    HubSettings settings, {
    required List<ScheduleShowRequest> shows,
    int days = 7,
    String profileType = 'standard',
  }) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/catalog/schedule'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{
            'shows': shows.map((show) => show.toJson()).toList(growable: false),
            'days': days,
            'profile_type': profileType,
          }),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось загрузить расписание премьер',
    );
    return ScheduleResult.fromJson(payload);
  }

  /// Scrobble providers configured on the Hub (`GET /scrobble/status`).
  Future<ScrobbleStatus> scrobbleStatus(HubSettings settings) async {
    final response = await client
        .get(
          _uri(settings, '/api/v1/scrobble/status'),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить статус скробблинга',
    );
    return ScrobbleStatus.fromJson(payload);
  }

  /// Reports watch progress to the configured provider (`POST /scrobble`).
  Future<ScrobbleResult> scrobble(
    HubSettings settings,
    ScrobbleRequest request,
  ) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/scrobble'),
          headers: _headers(settings, json: true),
          body: jsonEncode(request.toJson()),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось отправить отметку о просмотре',
    );
    return ScrobbleResult.fromJson(payload);
  }

  /// Creates a SyncPlay room (`POST /syncplay/rooms`).
  Future<SyncPlayCreateResult> createSyncPlayRoom(
    HubSettings settings, {
    String hostName = '',
  }) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/syncplay/rooms'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{'host_name': hostName.trim()}),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось создать комнату совместного просмотра',
    );
    return SyncPlayCreateResult.fromJson(payload);
  }

  /// Joins an existing SyncPlay room (`POST /syncplay/rooms/{id}/join`).
  Future<SyncPlayJoinResult> joinSyncPlayRoom(
    HubSettings settings, {
    required String roomId,
    String name = '',
  }) async {
    final id = Uri.encodeComponent(roomId.trim());
    final response = await client
        .post(
          _uri(settings, '/api/v1/syncplay/rooms/$id/join'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{'name': name.trim()}),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось подключиться к комнате совместного просмотра',
    );
    return SyncPlayJoinResult.fromJson(payload);
  }

  /// Fetches the current SyncPlay room view
  /// (`GET /syncplay/rooms/{id}`). Returns the room object itself.
  Future<SyncPlayRoom> getSyncPlayRoom(
    HubSettings settings, {
    required String roomId,
    String? memberId,
  }) async {
    final id = Uri.encodeComponent(roomId.trim());
    final member = memberId?.trim() ?? '';
    final response = await client
        .get(
          _uri(
            settings,
            '/api/v1/syncplay/rooms/$id',
            member.isEmpty ? null : <String, String>{'member_id': member},
          ),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить состояние комнаты совместного просмотра',
    );
    return SyncPlayRoom.fromJson(payload);
  }

  /// Publishes the host playback state (`POST /syncplay/rooms/{id}/state`).
  Future<SyncPlayRoom> updateSyncPlayState(
    HubSettings settings, {
    required String roomId,
    required String hostKey,
    required SyncPlayState state,
  }) async {
    final id = Uri.encodeComponent(roomId.trim());
    final response = await client
        .post(
          _uri(settings, '/api/v1/syncplay/rooms/$id/state'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{
            'host_key': hostKey.trim(),
            'media_title': state.mediaTitle,
            'media_url': state.mediaUrl,
            'position_ms': state.positionMs,
            'is_playing': state.isPlaying,
            'rate': state.rate,
            'action': state.action,
          }),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось обновить состояние комнаты совместного просмотра',
    );
    return SyncPlayRoom.fromJson(payload);
  }

  /// Leaves a SyncPlay room as a member
  /// (`POST /syncplay/rooms/{id}/leave`).
  Future<bool> leaveSyncPlayRoom(
    HubSettings settings, {
    required String roomId,
    required String memberId,
  }) async {
    final id = Uri.encodeComponent(roomId.trim());
    final response = await client
        .post(
          _uri(settings, '/api/v1/syncplay/rooms/$id/leave'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{'member_id': memberId.trim()}),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось покинуть комнату совместного просмотра',
    );
    return payload['left'] == true;
  }

  /// Closes a SyncPlay room as the host
  /// (`DELETE /syncplay/rooms/{id}`).
  Future<bool> deleteSyncPlayRoom(
    HubSettings settings, {
    required String roomId,
    required String hostKey,
  }) async {
    final id = Uri.encodeComponent(roomId.trim());
    final response = await client
        .delete(
          _uri(settings, '/api/v1/syncplay/rooms/$id'),
          headers: _headers(settings, json: true),
          body: jsonEncode(<String, dynamic>{'host_key': hostKey.trim()}),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось закрыть комнату совместного просмотра',
    );
    return payload['deleted'] == true;
  }
}
