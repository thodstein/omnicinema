import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import 'sync_models.dart';

/// Minimal PocketBase REST/SSE client for lightweight accounts and sync:
/// - built-in `users` collection: `auth-with-password`, record creation;
/// - `omnicinema_sync` collection: one JSON state record per user;
/// - realtime SSE endpoint `GET /api/realtime?topic=omnicinema_sync`.
class PocketBaseClient {
  PocketBaseClient({required this.client, required String baseUrl})
    : _baseUrl = normalizeBaseUrl(baseUrl);

  final http.Client client;
  String _baseUrl;

  static const String usersCollection = 'users';
  static const String syncCollection = 'omnicinema_sync';

  String get baseUrl => _baseUrl;

  static String normalizeBaseUrl(String value) {
    var url = value.trim();
    while (url.endsWith('/')) {
      url = url.substring(0, url.length - 1);
    }
    return url;
  }

  void setBaseUrl(String value) {
    final normalized = normalizeBaseUrl(value);
    if (normalized.isNotEmpty) _baseUrl = normalized;
  }

  Uri _uri(String path, [Map<String, String>? query]) {
    final base = _baseUrl.isEmpty ? 'http://127.0.0.1:8095' : _baseUrl;
    return Uri.parse(base).replace(path: path, queryParameters: query);
  }

  Never _fail(String action, http.Response response) {
    var detail = 'HTTP ${response.statusCode}';
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map &&
          decoded['message'] is String &&
          (decoded['message'] as String).isNotEmpty) {
        detail = decoded['message'] as String;
      }
    } catch (_) {
      // Keep the HTTP status as the error detail.
    }
    throw SyncException('$action: $detail');
  }

  Future<AuthSession> signIn(String email, String password) async {
    if (_baseUrl.isEmpty) {
      throw SyncException('Укажите адрес сервера PocketBase');
    }
    final response = await client
        .post(
          _uri('/api/collections/$usersCollection/auth-with-password'),
          headers: const {'Content-Type': 'application/json'},
          body: jsonEncode({'identity': email.trim(), 'password': password}),
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200) _fail('Не удалось войти', response);
    final decoded = jsonDecode(utf8.decode(response.bodyBytes));
    if (decoded is! Map) throw SyncException('Неожиданный ответ сервера входа');
    final record = decoded['record'];
    final userId = record is Map ? (record['id']?.toString() ?? '') : '';
    final token = decoded['token']?.toString() ?? '';
    if (token.isEmpty || userId.isEmpty) {
      throw SyncException('Сервер входа не вернул токен');
    }
    return AuthSession(
      token: token,
      userId: userId,
      email: record is Map
          ? (record['email']?.toString() ?? email.trim())
          : email.trim(),
    );
  }

  Future<AuthSession> signUp(String email, String password) async {
    if (_baseUrl.isEmpty) {
      throw SyncException('Укажите адрес сервера PocketBase');
    }
    final trimmed = email.trim();
    final response = await client
        .post(
          _uri('/api/collections/$usersCollection/records'),
          headers: const {'Content-Type': 'application/json'},
          body: jsonEncode({
            'email': trimmed,
            'password': password,
            'passwordConfirm': password,
            'emailVisibility': true,
            'name': trimmed.split('@').first,
          }),
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200 && response.statusCode != 201) {
      _fail('Не удалось зарегистрироваться', response);
    }
    return signIn(trimmed, password);
  }

  /// Full-snapshot write kept for backwards compatibility (creates a new
  /// record on every call, as before).
  Future<void> pushState(AuthSession session, SyncSnapshot snapshot) async {
    final response = await client
        .post(
          _uri('/api/collections/$syncCollection/records'),
          headers: {
            'Content-Type': 'application/json',
            'Authorization': session.token,
          },
          body: jsonEncode({
            'user': session.userId,
            'state': jsonEncode(snapshot.toJson()),
            'updated_at': snapshot.updatedAt,
          }),
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200 && response.statusCode != 201) {
      _fail('Не удалось сохранить данные на сервере', response);
    }
  }

  /// Latest server state with its record id and update timestamp.
  Future<({SyncSnapshot snapshot, String recordId, DateTime updatedAt})?>
  fetchState(AuthSession session) async {
    final response = await client
        .get(
          _uri('/api/collections/$syncCollection/records', {
            'filter': "(user='${session.userId}')",
            'sort': '-updated_at',
            'perPage': '1',
          }),
          headers: {'Authorization': session.token},
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200) {
      _fail('Не удалось получить данные с сервера', response);
    }
    final decoded = jsonDecode(utf8.decode(response.bodyBytes));
    if (decoded is! Map) return null;
    final items = decoded['items'];
    if (items is! List || items.isEmpty) return null;
    final first = items.first;
    if (first is! Map) return null;
    final rawState = first['state'];
    if (rawState is! String || rawState.trim().isEmpty) return null;
    SyncSnapshot? snapshot;
    try {
      final state = jsonDecode(rawState);
      if (state is Map<String, dynamic>) {
        snapshot = SyncSnapshot.fromJson(state);
      } else if (state is Map) {
        snapshot = SyncSnapshot.fromJson(Map<String, dynamic>.from(state));
      }
    } catch (_) {
      throw SyncException('На сервере повреждено состояние синхронизации');
    }
    if (snapshot == null) return null;
    final recordId = first['id']?.toString() ?? '';
    final rawUpdated = first['updated_at'];
    final updatedMs = rawUpdated is num
        ? rawUpdated.toInt()
        : snapshot.latestUpdatedAt;
    return (
      snapshot: snapshot,
      recordId: recordId,
      updatedAt: DateTime.fromMillisecondsSinceEpoch(updatedMs),
    );
  }

  Future<SyncSnapshot?> pullState(AuthSession session) async {
    final remote = await fetchState(session);
    return remote?.snapshot;
  }

  /// Pulls records updated strictly after [sinceUpdatedMs] (`updated > cursor`),
  /// returns the newest decodable snapshot or `null` when nothing changed.
  Future<SyncSnapshot?> pullChanges(
    AuthSession session, {
    required int sinceUpdatedMs,
  }) async {
    final since = sinceUpdatedMs < 0 ? 0 : sinceUpdatedMs;
    final response = await client
        .get(
          _uri('/api/collections/$syncCollection/records', {
            'filter': "(user='${session.userId}' && updated_at > $since)",
            'sort': '-updated_at',
            'perPage': '50',
          }),
          headers: {'Authorization': session.token},
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200) {
      _fail('Не удалось получить изменения с сервера', response);
    }
    final decoded = jsonDecode(utf8.decode(response.bodyBytes));
    if (decoded is! Map) return null;
    final items = decoded['items'];
    if (items is! List || items.isEmpty) return null;
    SyncSnapshot? newest;
    var newestTs = -1;
    for (final item in items) {
      if (item is! Map) continue;
      final rawState = item['state'];
      if (rawState is! String || rawState.trim().isEmpty) continue;
      final rawUpdated = item['updated_at'];
      final updatedMs = rawUpdated is num ? rawUpdated.toInt() : 0;
      SyncSnapshot snapshot;
      try {
        final state = jsonDecode(rawState);
        if (state is Map<String, dynamic>) {
          snapshot = SyncSnapshot.fromJson(state);
        } else if (state is Map) {
          snapshot = SyncSnapshot.fromJson(Map<String, dynamic>.from(state));
        } else {
          continue;
        }
      } catch (_) {
        throw SyncException('На сервере повреждено состояние синхронизации');
      }
      if (newest == null || updatedMs > newestTs) {
        newest = snapshot;
        newestTs = updatedMs;
      }
    }
    return newest;
  }

  /// Creates or updates the user's sync record and returns its record id.
  ///
  /// When [recordId] is given the record is patched; a missing record (404)
  /// transparently falls back to creating a new one.
  Future<String> upsertState(
    AuthSession session,
    SyncSnapshot snapshot, {
    String? recordId,
  }) async {
    final body = jsonEncode({
      'user': session.userId,
      'state': jsonEncode(snapshot.toJson()),
      'updated_at': snapshot.latestUpdatedAt,
    });
    final headers = {
      'Content-Type': 'application/json',
      'Authorization': session.token,
    };
    final id = recordId?.trim() ?? '';
    if (id.isNotEmpty) {
      final response = await client
          .patch(
            _uri('/api/collections/$syncCollection/records/$id'),
            headers: headers,
            body: body,
          )
          .timeout(const Duration(seconds: 15));
      if (response.statusCode == 200 || response.statusCode == 204) {
        return _recordIdFrom(response, id);
      }
      if (response.statusCode != 404) {
        _fail('Не удалось сохранить данные на сервере', response);
      }
    }
    final response = await client
        .post(
          _uri('/api/collections/$syncCollection/records'),
          headers: headers,
          body: body,
        )
        .timeout(const Duration(seconds: 15));
    if (response.statusCode != 200 && response.statusCode != 201) {
      _fail('Не удалось сохранить данные на сервере', response);
    }
    return _recordIdFrom(response, '');
  }

  String _recordIdFrom(http.Response response, String fallback) {
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map) {
        final id = decoded['id']?.toString() ?? '';
        if (id.isNotEmpty) return id;
      }
    } catch (_) {
      // Keep fallback id when the server returns an empty body.
    }
    return fallback;
  }

  /// Opens the PocketBase realtime SSE stream for [topic].
  ///
  /// Emits decoded record maps (`record` envelope unwrapped). Comments,
  /// multi-line `data:` events, split chunks and malformed payloads are
  /// handled robustly. Cancelling the returned subscription aborts the HTTP
  /// request and closes the underlying response stream. Connection errors and
  /// non-200 responses surface as stream errors.
  Stream<Map<String, dynamic>> watchState(
    AuthSession session, {
    required String topic,
    required void Function() onOpen,
  }) {
    late final StreamController<Map<String, dynamic>> controller;
    final abort = Completer<void>();
    StreamSubscription<String>? textSub;
    var cancelled = false;
    var opened = false;

    void emitData(String data) {
      final trimmed = data.trim();
      if (trimmed.isEmpty) return;
      Object? decoded;
      try {
        decoded = jsonDecode(trimmed);
      } catch (_) {
        return;
      }
      if (decoded is! Map) return;
      var map = Map<String, dynamic>.from(decoded);
      final record = map['record'];
      if (record is Map) {
        map = Map<String, dynamic>.from(record);
      }
      if (cancelled || controller.isClosed) return;
      controller.add(map);
    }

    Future<void> start() async {
      final request = http.AbortableRequest(
        'GET',
        _uri('/api/realtime', {'topic': topic}),
        abortTrigger: abort.future,
      );
      request.headers.addAll({
        'Accept': 'text/event-stream',
        'Authorization': session.token,
        'Cache-Control': 'no-cache',
      });
      http.StreamedResponse response;
      try {
        response = await client.send(request);
      } catch (error, stackTrace) {
        if (!cancelled && !controller.isClosed) {
          controller.addError(error, stackTrace);
          await controller.close();
        }
        return;
      }
      if (cancelled) {
        unawaited(response.stream.listen((_) {}).cancel());
        return;
      }
      if (response.statusCode != 200) {
        var detail = 'HTTP ${response.statusCode}';
        try {
          final body = await response.stream.bytesToString().timeout(
            const Duration(seconds: 5),
          );
          final decoded = jsonDecode(body);
          if (decoded is Map &&
              decoded['message'] is String &&
              (decoded['message'] as String).isNotEmpty) {
            detail = decoded['message'] as String;
          }
        } catch (_) {
          // Keep the HTTP status as the error detail.
        }
        if (!cancelled && !controller.isClosed) {
          controller.addError(
            SyncException('Не удалось открыть поток синхронизации: $detail'),
          );
          await controller.close();
        }
        return;
      }
      if (!opened) {
        opened = true;
        try {
          onOpen();
        } catch (_) {
          if (!cancelled && !controller.isClosed) {
            controller.addError(
              SyncException('Не удалось обработать подключение синхронизации'),
            );
            await controller.close();
          }
          return;
        }
      }
      var buffer = '';
      var pendingData = <String>[];
      void dispatchPending() {
        if (pendingData.isEmpty) return;
        final data = pendingData.join('\n');
        pendingData = <String>[];
        emitData(data);
      }

      void processLine(String line) {
        final normalized = line.endsWith('\r')
            ? line.substring(0, line.length - 1)
            : line;
        if (normalized.isEmpty) {
          dispatchPending();
          return;
        }
        if (normalized.startsWith(':')) return;
        final colon = normalized.indexOf(':');
        final String field;
        var value = '';
        if (colon < 0) {
          field = normalized;
        } else {
          field = normalized.substring(0, colon);
          value = normalized.substring(colon + 1);
          if (value.startsWith(' ')) value = value.substring(1);
        }
        if (field == 'data') pendingData.add(value);
      }

      textSub = response.stream
          .transform(utf8.decoder)
          .listen(
            (chunk) {
              if (cancelled || controller.isClosed) return;
              buffer += chunk;
              while (true) {
                final index = buffer.indexOf('\n');
                if (index < 0) break;
                final line = buffer.substring(0, index);
                buffer = buffer.substring(index + 1);
                processLine(line);
                if (cancelled || controller.isClosed) return;
              }
            },
            onError: (Object error, StackTrace stackTrace) {
              if (cancelled || controller.isClosed) return;
              controller.addError(error, stackTrace);
              unawaited(controller.close());
            },
            onDone: () {
              if (cancelled) return;
              if (buffer.isNotEmpty) {
                for (final line in buffer.split('\n')) {
                  processLine(line);
                }
                buffer = '';
              }
              dispatchPending();
              if (!controller.isClosed) unawaited(controller.close());
            },
          );
    }

    controller = StreamController<Map<String, dynamic>>(
      onListen: () => unawaited(start()),
      onCancel: () async {
        cancelled = true;
        if (!abort.isCompleted) abort.complete();
        final sub = textSub;
        textSub = null;
        await sub?.cancel();
      },
    );
    return controller.stream;
  }
}
