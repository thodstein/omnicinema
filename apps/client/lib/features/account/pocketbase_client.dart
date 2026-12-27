import 'dart:convert';

import 'package:http/http.dart' as http;

import 'sync_models.dart';

/// Minimal PocketBase REST client for lightweight accounts and sync:
/// - built-in `users` collection: `auth-with-password`, record creation;
/// - `omnicinema_sync` collection: one JSON state record per user.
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

  Future<SyncSnapshot?> pullState(AuthSession session) async {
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
    try {
      final state = jsonDecode(rawState);
      if (state is Map<String, dynamic>) return SyncSnapshot.fromJson(state);
    } catch (_) {
      throw SyncException('На сервере повреждено состояние синхронизации');
    }
    return null;
  }
}
