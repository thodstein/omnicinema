import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/account/sync_models.dart';
import 'package:shared_preferences/shared_preferences.dart';

http.Response jsonResponse(String body, [int status = 200]) => http.Response(
  body,
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

void main() {
  test(
    'SyncSnapshot merges per-item last-write-wins with delete tombstones',
    () {
      final local = SyncSnapshot(
        progress: {
          'm1': {'position_ms': 5000, 'updated_at': 300},
          'm2': {'position_ms': 100, 'updated_at': 100},
        },
        favorites: {'a': 100, 'shared': 200},
        watchlist: {'w1': 150},
        settings: {'theme': 'dark'},
        settingTimes: {'theme': 100},
      );
      final remote = SyncSnapshot(
        progress: {
          'm1': {'position_ms': 11, 'updated_at': 50},
          'm2': {'position_ms': 9000, 'updated_at': 500},
          'm3': {'position_ms': 1, 'updated_at': 400},
        },
        favorites: {'a': -400, 'b': 250},
        watchlist: {'w1': -160},
        settings: {'theme': 'light', 'lang': 'ru'},
        settingTimes: {'theme': 300, 'lang': 300},
      );
      final merged = local.merge(remote);
      expect(merged.progress['m1']!['position_ms'], 5000);
      expect(merged.progress['m2']!['position_ms'], 9000);
      expect(merged.progress['m3']!['position_ms'], 1);
      expect(merged.favoriteIds, ['b', 'shared']);
      expect(merged.favoriteIds, isNot(contains('a')));
      expect(merged.favorites['shared'], 200);
      expect(merged.watchlistIds, isEmpty);
      expect(merged.settings['theme'], 'light');
      expect(merged.settings['lang'], 'ru');
      expect(merged.updatedAt, 500);
    },
  );

  test('AccountController login, sync pull/merge/push and logout', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final requests = <String>[];
    var pushedState = '';
    const remoteState =
        '{"progress":{"m9":{"position_ms":777,"updated_at":9000000000000}},'
        '"favorites":{"remote-fav":9000000000001},"watchlist":{},"settings":{},"setting_times":{}}';
    final mock = MockClient((request) async {
      requests.add('${request.method} ${request.url.path}');
      final path = request.url.path;
      if (path.contains('auth-with-password')) {
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        if (body['password'] != 'secret123') {
          return jsonResponse('{"message":"Failed to authenticate."}', 400);
        }
        return jsonResponse(
          '{"token":"tok","record":{"id":"u1","email":"user@example.com"}}',
        );
      }
      if (path.contains('/api/collections/users/records')) {
        return jsonResponse('{"id":"u1","email":"new@example.com"}', 201);
      }
      if (request.method == 'GET' && path.contains('omnicinema_sync/records')) {
        return jsonResponse(
          jsonEncode({
            'items': [
              {'id': 'r1', 'state': remoteState},
            ],
          }),
        );
      }
      if (request.method == 'POST' &&
          path.contains('omnicinema_sync/records')) {
        pushedState =
            (jsonDecode(request.body) as Map<String, dynamic>)['state']
                as String;
        return jsonResponse('{"id":"r2"}', 201);
      }
      return jsonResponse('{}', 404);
    });
    final controller = AccountController(
      client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example/'),
      preferences: prefs,
    );
    await controller.init();
    expect(controller.signedIn, isFalse);
    expect(controller.client.baseUrl, 'https://pb.example');

    await controller.saveProgress('m1', 4200, durationMs: 60000, title: 'Дюна');
    await controller.toggleFavorite('fav-1');
    await controller.toggleWatchlist('later-1');
    await controller.setSetting('quality', '1080p');

    expect(await controller.login('user@example.com', 'wrong'), isFalse);
    expect(controller.message, contains('Не удалось войти'));
    expect(await controller.login('user@example.com', 'secret123'), isTrue);
    expect(controller.signedIn, isTrue);
    expect(controller.session!.email, 'user@example.com');
    expect(controller.message, 'Вход выполнен.');

    await controller.syncNow();
    expect(controller.message, contains('Синхронизация завершена'));
    expect(
      controller.snapshot.favoriteIds,
      containsAll(['fav-1', 'remote-fav']),
    );
    expect(controller.snapshot.progress['m9'], isNotNull);
    expect(controller.snapshot.watchlistIds, ['later-1']);
    expect(controller.snapshot.settings['quality'], '1080p');
    final pushed = SyncSnapshot.fromJson(
      jsonDecode(pushedState) as Map<String, dynamic>,
    );
    expect(pushed.favoriteIds, containsAll(['fav-1', 'remote-fav']));
    expect(
      requests.any((r) => r.startsWith('GET') && r.contains('omnicinema_sync')),
      isTrue,
    );
    expect(
      requests.any(
        (r) => r.startsWith('POST') && r.contains('omnicinema_sync'),
      ),
      isTrue,
    );

    // Persisted local state survives controller recreation.
    final restored = AccountController(
      client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
      preferences: prefs,
    );
    expect(restored.signedIn, isTrue);
    expect(restored.snapshot.favoriteIds, containsAll(['fav-1', 'remote-fav']));
    expect(restored.snapshot.progress['m1']!['position_ms'], 4200);

    await controller.logout();
    expect(controller.signedIn, isFalse);
    expect(controller.snapshot.favoriteIds, contains('fav-1'));
  });

  test('AccountController register creates a user and signs in; network errors are Russian', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final calls = <String>[];
    final mock = MockClient((request) async {
      calls.add('${request.method} ${request.url.path}');
      if (request.method == 'POST' &&
          request.url.path.endsWith('/users/records')) {
        return jsonResponse('{"id":"u2","email":"new@example.com"}', 201);
      }
      if (request.url.path.contains('auth-with-password')) {
        return jsonResponse(
          '{"token":"tok2","record":{"id":"u2","email":"new@example.com"}}',
        );
      }
      return jsonResponse('{}', 404);
    });
    final controller = AccountController(
      client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
      preferences: prefs,
    );
    expect(await controller.register('new@example.com', 'secret123'), isTrue);
    expect(controller.signedIn, isTrue);
    expect(controller.session!.userId, 'u2');
    expect(controller.message, 'Регистрация выполнена.');
    expect(
      calls,
      containsAll([
        'POST /api/collections/users/records',
        'POST /api/collections/users/auth-with-password',
      ]),
    );

    final offline = AccountController(
      client: PocketBaseClient(
        client: MockClient((request) async => throw Exception('offline')),
        baseUrl: 'https://pb.example',
      ),
      preferences: prefs,
    );
    expect(await offline.login('a@b.c', 'secret123'), isFalse);
    expect(offline.message, contains('Сервер аккаунтов недоступен'));
    await offline.logout();
    await offline.syncNow();
    expect(offline.message, contains('войдите'));
  });

  test('AccountController mirrors snapshot in Drift and applies remote progress to Drift history', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final db = openMemoryDatabase();
    final repo = LibraryRepository(db);
    const remoteState =
        '{"progress":{"m9":{"position_ms":12345,"duration_ms":60000,"updated_at":9000000000000,"title":"Облачный фильм"}},"favorites":{},"watchlist":{},"settings":{},"setting_times":{}}';
    final encodedState = jsonEncode(remoteState);
    final mock = MockClient((request) async {
      final path = request.url.path;
      if (path.contains('auth-with-password')) {
        return jsonResponse(
          '{"token":"tok","record":{"id":"u1","email":"user@example.com"}}',
        );
      }
      if (request.method == 'GET' && path.contains('omnicinema_sync/records')) {
        return jsonResponse('{"items":[{"id":"s1","state":$encodedState}]}');
      }
      return jsonResponse('{"id":"s1"}');
    });
    final controller = AccountController(
      client: PocketBaseClient(client: mock, baseUrl: 'http://pb.example'),
      preferences: prefs,
      library: repo,
    );
    await controller.init();
    expect(await controller.login('user@example.com', 'secret123'), isTrue);
    await controller.syncNow();
    expect(controller.message, contains('Синхронизация завершена'));
    final row = await repo.getProgress('standard', 'm9');
    expect(row, isNotNull);
    expect(row!.title, 'Облачный фильм');
    expect(row.positionMs, 12345);
    final mirror = await repo.getSetting('standard', 'sync', 'snapshot');
    expect(mirror, contains('m9'));

    // A fresh controller with empty preferences restores the snapshot from Drift.
    final prefs2 = await SharedPreferences.getInstance();
    await prefs2.clear();
    final controller2 = AccountController(
      client: PocketBaseClient(client: mock, baseUrl: 'http://pb.example'),
      preferences: prefs2,
      library: repo,
    );
    await controller2.init();
    expect(controller2.snapshot.progress.containsKey('m9'), isTrue);
    controller.dispose();
    controller2.dispose();
    await db.close();
  });
}
