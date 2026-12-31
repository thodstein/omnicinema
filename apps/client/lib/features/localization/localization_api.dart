import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import 'localization_models.dart';
import 'text_translation.dart';

class LocalizationApiException implements Exception {
  LocalizationApiException(this.message, {this.statusCode = 0});

  final String message;
  final int statusCode;

  @override
  String toString() => message;
}

String normalizeHubBaseUrl(String raw) {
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
  // Keep only origin + optional base path (strip /api/v1 if the user pasted it).
  if (parsed.path.endsWith('/api/v1')) {
    final trimmed = parsed.path.substring(0, parsed.path.length - 7);
    return parsed
        .replace(path: trimmed)
        .toString()
        .replaceAll(RegExp(r'/$'), '');
  }
  return value;
}

class LocalizationApi {
  LocalizationApi({required this.client});

  final http.Client client;

  static const _timeout = Duration(seconds: 30);

  Uri _uri(HubSettings settings, String path, [Map<String, String>? query]) {
    final base = normalizeHubBaseUrl(settings.baseUrl);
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
    throw LocalizationApiException(message, statusCode: status);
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
    throw LocalizationApiException(
      'Некорректный ответ сервера',
      statusCode: response.statusCode,
    );
  }

  Future<LocalizationInfo> fetchInfo(HubSettings settings) async {
    final response = await client
        .get(
          _uri(settings, '/api/v1/localization/config'),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить настройки локализации',
    );
    return LocalizationInfo.fromJson(payload);
  }

  Future<List<SubtitleCandidate>> searchSubtitles(
    HubSettings settings, {
    String? imdbId,
    String? title,
    int? year,
    int? season,
    int? episode,
  }) async {
    final query = <String, String>{};
    if (imdbId != null && imdbId.trim().isNotEmpty) {
      query['imdb_id'] = imdbId.trim();
    }
    if (title != null && title.trim().isNotEmpty) {
      query['title'] = title.trim();
    }
    if (year != null && year > 0) query['year'] = '$year';
    if (season != null && season > 0) query['season'] = '$season';
    if (episode != null && episode > 0) query['episode'] = '$episode';
    final response = await client
        .get(
          _uri(settings, '/api/v1/subtitles/search', query),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(response, 'Не удалось найти субтитры');
    final items = (payload['items'] as List?) ?? const [];
    return items
        .whereType<Map<String, dynamic>>()
        .map(SubtitleCandidate.fromJson)
        .toList(growable: false);
  }

  Future<LocalizationJob> createJob(
    HubSettings settings,
    LocalizationJobRequest request,
  ) async {
    final response = await client
        .post(
          _uri(settings, '/api/v1/localization/jobs'),
          headers: _headers(settings, json: true),
          body: jsonEncode(request.toJson()),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось запустить локализацию',
    );
    return LocalizationJob.fromJson(payload);
  }

  /// Translates plain text (card title/overview) via the Hub's built-in
  /// translator (`POST /api/v1/subtitles/translate`, format `text`).
  ///
  /// Sends `source_language: en` for Latin-script text and lets the Hub
  /// auto-detect the source for everything else. Throws
  /// [LocalizationApiException] on empty input, Hub errors and timeouts.
  Future<String> translateText(
    HubSettings settings,
    String text, {
    String target = 'ru',
  }) async {
    final trimmed = text.trim();
    if (trimmed.isEmpty) {
      throw LocalizationApiException('Пустой текст для перевода');
    }
    final normalizedTarget = target.trim().isEmpty ? 'ru' : target.trim();
    final payload = <String, dynamic>{
      'format': 'text',
      'content': trimmed,
      'target_language': normalizedTarget,
    };
    if (needsRussianTranslation(trimmed)) {
      payload['source_language'] = 'en';
    }
    try {
      final response = await client
          .post(
            _uri(settings, '/api/v1/subtitles/translate'),
            headers: _headers(settings, json: true),
            body: jsonEncode(payload),
          )
          .timeout(_timeout);
      final decoded = await _decodeJson(response, 'Не удалось перевести текст');
      final content = decoded['content'];
      if (content is! String || content.trim().isEmpty) {
        throw LocalizationApiException('Переводчик вернул пустой текст');
      }
      return content.trim();
    } on LocalizationApiException {
      rethrow;
    } on TimeoutException {
      throw LocalizationApiException('Превышено время ожидания перевода');
    } catch (_) {
      throw LocalizationApiException(
        'Не удалось перевести текст: нет связи с Hub',
      );
    }
  }

  Future<LocalizationJob> getJob(HubSettings settings, String id) async {
    final response = await client
        .get(
          _uri(settings, '/api/v1/localization/jobs/$id'),
          headers: _headers(settings),
        )
        .timeout(_timeout);
    final payload = await _decodeJson(
      response,
      'Не удалось получить статус задания',
    );
    return LocalizationJob.fromJson(payload);
  }

  Future<Uint8List> fetchArtifactBytes(
    HubSettings settings,
    String relativePath, {
    int maxBytes = 8 * 1024 * 1024,
  }) {
    return _fetchArtifactBytes(
      settings,
      relativePath,
      maxBytes: maxBytes,
      truncate: false,
    );
  }

  Future<Uint8List> _fetchArtifactBytes(
    HubSettings settings,
    String relativePath, {
    required int maxBytes,
    required bool truncate,
  }) async {
    if (maxBytes <= 0) {
      throw LocalizationApiException('Некорректный лимит размера файла');
    }
    final base = normalizeHubBaseUrl(settings.baseUrl);
    if (base.isEmpty) {
      throw LocalizationApiException('Некорректный адрес Hub');
    }
    final path = relativePath.startsWith('/') ? relativePath : '/$relativePath';
    final request = http.Request('GET', Uri.parse('$base$path'))
      ..headers['Authorization'] = 'Bearer ${settings.token.trim()}'
      ..headers['Accept'] = '*/*';
    try {
      final streamed = await client
          .send(request)
          .timeout(
            _timeout,
            onTimeout: () => throw LocalizationApiException(
              'Превышено время ожидания загрузки файла',
            ),
          );
      if (streamed.statusCode < 200 || streamed.statusCode >= 300) {
        final errorBytes = await _readLimited(
          streamed.stream,
          maxBytes: 64 * 1024,
          truncate: true,
          tooLargeMessage: 'Файл превышает допустимый размер ($maxBytes байт)',
        );
        _throwHttp(
          streamed.statusCode,
          utf8.decode(errorBytes, allowMalformed: true),
          'Не удалось загрузить файл',
        );
      }
      final declaredLength =
          int.tryParse(streamed.headers['content-length']?.trim() ?? '') ??
          streamed.contentLength;
      if (!truncate && declaredLength != null && declaredLength > maxBytes) {
        await streamed.stream.listen(null).cancel();
        throw LocalizationApiException(
          'Файл превышает допустимый размер ($maxBytes байт)',
        );
      }
      return await _readLimited(
        streamed.stream,
        maxBytes: maxBytes,
        truncate: truncate,
        tooLargeMessage: 'Файл превышает допустимый размер ($maxBytes байт)',
      );
    } on LocalizationApiException {
      rethrow;
    } on TimeoutException {
      throw LocalizationApiException('Превышено время ожидания загрузки файла');
    } catch (_) {
      throw LocalizationApiException(
        'Не удалось загрузить файл: нет связи с Hub',
      );
    }
  }

  Future<Uint8List> _readLimited(
    http.ByteStream stream, {
    required int maxBytes,
    required bool truncate,
    required String tooLargeMessage,
  }) {
    final completer = Completer<Uint8List>();
    final builder = BytesBuilder(copy: false);
    var total = 0;
    StreamSubscription<List<int>>? subscription;
    Timer? timer;

    void fail(Object error) {
      if (completer.isCompleted) return;
      timer?.cancel();
      subscription?.cancel();
      completer.completeError(error);
    }

    void succeed() {
      if (completer.isCompleted) return;
      timer?.cancel();
      subscription?.cancel();
      completer.complete(builder.takeBytes());
    }

    timer = Timer(_timeout, () {
      fail(TimeoutException('artifact stream timeout'));
    });
    subscription = stream.listen(
      (chunk) {
        if (completer.isCompleted || chunk.isEmpty) return;
        if (total + chunk.length > maxBytes) {
          if (!truncate) {
            fail(LocalizationApiException(tooLargeMessage));
            return;
          }
          final allowed = maxBytes - total;
          if (allowed > 0) {
            builder.add(chunk.sublist(0, allowed));
          }
          total = maxBytes;
          succeed();
          return;
        }
        builder.add(chunk);
        total += chunk.length;
      },
      onError: (Object error, StackTrace stackTrace) => fail(error),
      onDone: succeed,
      cancelOnError: true,
    );
    if (completer.isCompleted) {
      unawaited(subscription.cancel());
    }
    return completer.future;
  }

  Future<String> fetchArtifactText(
    HubSettings settings,
    String relativePath, {
    int maxBytes = 1 << 20,
  }) async {
    final bytes = await _fetchArtifactBytes(
      settings,
      relativePath,
      maxBytes: maxBytes,
      truncate: true,
    );
    return utf8.decode(bytes, allowMalformed: true);
  }
}
