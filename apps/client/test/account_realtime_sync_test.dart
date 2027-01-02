import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/account/sync/delta_merge.dart';
import 'package:omnicinema/features/account/sync/outbox.dart';
import 'package:omnicinema/features/account/sync/realtime_sync.dart';
import 'package:omnicinema/features/account/sync_models.dart';
import 'package:shared_preferences/shared_preferences.dart';

http.Response jsonResponse(String body, [int status = 200]) => http.Response(
  body,
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

Future<void> waitForCondition(
  FutureOr<bool> Function() condition, {
  Duration timeout = const Duration(seconds: 3),
}) async {
  final stopwatch = Stopwatch()..start();
  while (true) {
    if (await condition()) return;
    if (stopwatch.elapsed > timeout) {
      fail('Условие не выполнено за $timeout');
    }
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
}

class _RecordingClient extends http.BaseClient {
  _RecordingClient(this.handler);

  final Future<http.StreamedResponse> Function(http.BaseRequest request)
  handler;
  final List<http.BaseRequest> requests = <http.BaseRequest>[];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) {
    requests.add(request);
    return handler(request);
  }
}

void main() {
  const session = AuthSession(
    token: 'tok-123',
    userId: 'u1',
    email: 'user@example.com',
  );

  group('PocketBaseClient realtime and delta API', () {
    test('watchState parses SSE chunks, comments, multi-line and generic events', () async {
      final chunks = StreamController<List<int>>();
      var streamCancelled = false;
      chunks.onCancel = () {
        streamCancelled = true;
      };
      Future<void>? abortFuture;
      final client = _RecordingClient((request) async {
        if (request is http.AbortableRequest) {
          abortFuture = request.abortTrigger;
        }
        return http.StreamedResponse(
          chunks.stream,
          200,
          headers: const {'content-type': 'text/event-stream'},
          request: request,
        );
      });
      final pocketBase = PocketBaseClient(
        client: client,
        baseUrl: 'https://pb.example/',
      );
      final events = <Map<String, dynamic>>[];
      var openCalls = 0;
      final subscription = pocketBase
          .watchState(
            session,
            topic: PocketBaseClient.syncCollection,
            onOpen: () => openCalls++,
          )
          .listen(events.add);
      await waitForCondition(
        () => client.requests.isNotEmpty && openCalls == 1,
      );

      final request = client.requests.single;
      expect(request.method, 'GET');
      expect(
        request.url.toString(),
        'https://pb.example/api/realtime?topic=omnicinema_sync',
      );
      expect(request.headers['Authorization'], session.token);
      expect(request.headers['Accept'], 'text/event-stream');
      expect(openCalls, 1);

      void emit(String chunk) => chunks.add(utf8.encode(chunk));

      // Comment + event split across TCP chunks.
      emit(': keep-alive\n\nevent: update\ndata: {"action":"update","rec');
      emit(
        'ord":{"id":"r1","state":"{\\"progress\\":{}}","updated_at":111}}\n\n',
      );
      // Multi-line data event.
      emit(
        'data: {"action":"update",\ndata: "record":{"id":"r2","state":"{\\"favorites\\":{}}","updated_at":222}}\n\n',
      );
      // Comment line and generic map record shape.
      emit(': ping\n');
      emit('data: {"id":"r3","state":"{}"}\n\n');
      // Malformed JSON is ignored.
      emit('data: {oops\n\n');
      // CRLF framing.
      emit(
        'event: create\r\ndata: {"action":"create","record":{"id":"r4","state":"{}"}}\r\n\r\n',
      );

      await waitForCondition(() => events.length == 4);
      expect(events[0]['id'], 'r1');
      expect(events[0]['state'], '{"progress":{}}');
      expect(events[0]['updated_at'], 111);
      expect(events[1]['id'], 'r2');
      expect(events[2]['id'], 'r3');
      expect(events[3]['id'], 'r4');
      expect(openCalls, 1);

      await subscription.cancel();
      await waitForCondition(() => streamCancelled);
      expect(abortFuture, isNotNull);
      await abortFuture!.timeout(const Duration(seconds: 1));
      await chunks.close();
    });

    test(
      'watchState surfaces connection and non-200 errors as stream errors',
      () async {
        final failing = PocketBaseClient(
          client: _RecordingClient(
            (request) async =>
                throw http.ClientException('offline', request.url),
          ),
          baseUrl: 'https://pb.example',
        );
        final connectionErrors = <Object>[];
        final connectionDone = Completer<void>();
        failing
            .watchState(
              session,
              topic: PocketBaseClient.syncCollection,
              onOpen: () => fail('onOpen must not fire on connection error'),
            )
            .listen(
              (_) {},
              onError: (Object error) {
                connectionErrors.add(error);
              },
              onDone: connectionDone.complete,
            );
        await connectionDone.future.timeout(const Duration(seconds: 2));
        expect(connectionErrors.single, isA<http.ClientException>());

        final unauthorized = PocketBaseClient(
          client: MockClient(
            (request) async => jsonResponse('{"message":"Unauthorized"}', 401),
          ),
          baseUrl: 'https://pb.example',
        );
        final httpErrors = <Object>[];
        final httpDone = Completer<void>();
        unauthorized
            .watchState(
              session,
              topic: PocketBaseClient.syncCollection,
              onOpen: () {},
            )
            .listen((_) {}, onError: httpErrors.add, onDone: httpDone.complete);
        await httpDone.future.timeout(const Duration(seconds: 2));
        expect(httpErrors.single, isA<SyncException>());
        expect(
          (httpErrors.single as SyncException).message,
          contains('Unauthorized'),
        );
      },
    );

    test('fetchState, upsertState and pullChanges use the delta-friendly REST contract', () async {
      final requests = <http.Request>[];
      const remoteState =
          '{"progress":{"m1":{"position_ms":100,"updated_at":500}},"favorites":{"f1":450},"watchlist":{},"settings":{},"setting_times":{}}';
      final mock = MockClient((request) async {
        requests.add(request);
        final path = request.url.path;
        if (request.method == 'GET' &&
            path.contains('omnicinema_sync/records')) {
          final filter = request.url.queryParameters['filter'] ?? '';
          if (filter.contains('updated_at > 500')) {
            return jsonResponse(
              jsonEncode({
                'items': [
                  {
                    'id': 'r-old',
                    'state': '{"progress":{"m1":{"position_ms":200,"updated_at":600}}}',
                    'updated_at': 600,
                  },
                  {
                    'id': 'r-new',
                    'state': '{"progress":{"m1":{"position_ms":300,"updated_at":700}}}',
                    'updated_at': 700,
                  },
                ],
              }),
            );
          }
          if (filter.contains('updated_at > 9999')) {
            return jsonResponse('{"items":[]}');
          }
          return jsonResponse(
            jsonEncode({
              'items': [
                {'id': 'rec-1', 'state': remoteState, 'updated_at': 500},
              ],
            }),
          );
        }
        if (request.method == 'PATCH' &&
            path.endsWith('/omnicinema_sync/records/rec-1')) {
          return jsonResponse('{"id":"rec-1"}');
        }
        if (request.method == 'PATCH' &&
            path.endsWith('/omnicinema_sync/records/missing')) {
          return jsonResponse('{"message":"Not found"}', 404);
        }
        if (request.method == 'POST' &&
            path.endsWith('/omnicinema_sync/records')) {
          return jsonResponse('{"id":"rec-new"}', 201);
        }
        return jsonResponse('{"message":"Not found"}', 404);
      });
      final pocketBase = PocketBaseClient(
        client: mock,
        baseUrl: 'https://pb.example',
      );

      final fetched = await pocketBase.fetchState(session);
      expect(fetched, isNotNull);
      expect(fetched!.recordId, 'rec-1');
      expect(fetched.snapshot.progress['m1']!['position_ms'], 100);
      expect(fetched.updatedAt, DateTime.fromMillisecondsSinceEpoch(500));
      final fetchRequest = requests.last;
      expect(fetchRequest.headers['Authorization'], session.token);
      expect(fetchRequest.url.queryParameters['filter'], "(user='u1')");
      expect(fetchRequest.url.queryParameters['sort'], '-updated_at');
      expect(fetchRequest.url.queryParameters['perPage'], '1');

      // pullState stays compatible and returns the same snapshot.
      final pulled = await pocketBase.pullState(session);
      expect(pulled, isNotNull);
      expect(pulled!.favorites['f1'], 450);

      final snapshot = SyncSnapshot(
        progress: {
          'm2': {'position_ms': 777, 'updated_at': 900},
        },
        favorites: {'f2': -800},
      );

      // PATCH when recordId is known; body carries the LWW timestamp
      // including delete tombstones.
      final patchedId = await pocketBase.upsertState(
        session,
        snapshot,
        recordId: 'rec-1',
      );
      expect(patchedId, 'rec-1');
      final patchRequest = requests.last;
      expect(patchRequest.method, 'PATCH');
      expect(
        patchRequest.url.path,
        '/api/collections/omnicinema_sync/records/rec-1',
      );
      final patchBody = jsonDecode(patchRequest.body) as Map<String, dynamic>;
      expect(patchBody['user'], 'u1');
      expect(patchBody['updated_at'], 900);
      expect(
        SyncSnapshot.fromJson(
          jsonDecode(patchBody['state'] as String) as Map<String, dynamic>,
        ).favorites,
        {'f2': -800},
      );

      // Missing record falls back to POST; no recordId posts directly.
      final recreatedId = await pocketBase.upsertState(
        session,
        snapshot,
        recordId: 'missing',
      );
      expect(recreatedId, 'rec-new');
      final createdId = await pocketBase.upsertState(session, snapshot);
      expect(createdId, 'rec-new');
      expect(
        requests
            .where(
              (r) =>
                  r.method == 'POST' &&
                  r.url.path.endsWith('/omnicinema_sync/records'),
            )
            .length,
        2,
      );

      final changed = await pocketBase.pullChanges(
        session,
        sinceUpdatedMs: 500,
      );
      expect(changed, isNotNull);
      expect(changed!.progress['m1']!['position_ms'], 300);
      final changesRequest = requests.last;
      expect(
        changesRequest.url.queryParameters['filter'],
        "(user='u1' && updated_at > 500)",
      );
      expect(changesRequest.url.queryParameters['sort'], '-updated_at');
      expect(changesRequest.url.queryParameters['perPage'], '50');

      expect(
        await pocketBase.pullChanges(session, sinceUpdatedMs: 9999),
        isNull,
      );
    });

    test('pullChanges surfaces server errors as SyncException', () async {
      final pocketBase = PocketBaseClient(
        client: MockClient(
          (request) async => jsonResponse('{"message":"Server error"}', 500),
        ),
        baseUrl: 'https://pb.example',
      );
      await expectLater(
        pocketBase.pullChanges(session, sinceUpdatedMs: 0),
        throwsA(
          isA<SyncException>().having(
            (e) => e.message,
            'message',
            contains('Server error'),
          ),
        ),
      );
    });
  });

  group('RealtimeSyncEngine', () {
    test(
      'computes capped exponential backoff with optional jitter hook',
      () async {
        final engine = RealtimeSyncEngine(
          watch: (_) => const Stream<Map<String, dynamic>>.empty(),
          onRemoteState: (_, _) async {},
        );
        expect(
          [
            for (var attempt = 1; attempt <= 8; attempt++)
              engine.delayForAttempt(attempt),
          ],
          const [
            Duration(seconds: 1),
            Duration(seconds: 2),
            Duration(seconds: 4),
            Duration(seconds: 8),
            Duration(seconds: 16),
            Duration(seconds: 30),
            Duration(seconds: 30),
            Duration(seconds: 30),
          ],
        );
        expect(engine.delayForAttempt(0), Duration.zero);
        await engine.stop();
        engine.dispose();

        final jittered = RealtimeSyncEngine(
          watch: (_) => const Stream<Map<String, dynamic>>.empty(),
          onRemoteState: (_, _) async {},
          jitter: (base) => Duration(milliseconds: base.inMilliseconds ~/ 2),
        );
        expect(jittered.delayForAttempt(1), const Duration(milliseconds: 500));
        expect(
          jittered.delayForAttempt(7),
          const Duration(milliseconds: 15000),
        );
        await jittered.stop();
        jittered.dispose();
      },
    );

    test(
      'forwards decoded state events and ignores empty or malformed records',
      () async {
        final streamController = StreamController<Map<String, dynamic>>();
        void Function()? open;
        final received = <({SyncSnapshot snapshot, String recordId})>[];
        final gotRecord = Completer<void>();
        final engine = RealtimeSyncEngine(
          watch: (onOpen) {
            open = onOpen;
            return streamController.stream;
          },
          onRemoteState: (snapshot, recordId) async {
            received.add((snapshot: snapshot, recordId: recordId));
            if (!gotRecord.isCompleted) gotRecord.complete();
          },
        );
        await engine.start();
        expect(engine.status.value, RealtimeSyncStatus.connecting);
        expect(engine.connected, isFalse);
        open!();
        expect(engine.status.value, RealtimeSyncStatus.connected);
        expect(engine.connected, isTrue);
        expect(engine.reconnectAttempts, 0);

        streamController.add({
          'id': 'rec-1',
          'state': jsonEncode({
            'progress': {
              'm1': {'position_ms': 10, 'duration_ms': 100, 'updated_at': 500},
            },
          }),
          'updated_at': 500,
        });
        await gotRecord.future.timeout(const Duration(seconds: 2));
        expect(received.single.recordId, 'rec-1');
        expect(received.single.snapshot.progress['m1']!['position_ms'], 10);

        streamController.add({'id': 'rec-2', 'action': 'delete'});
        streamController.add({'id': 'rec-3', 'state': ''});
        streamController.add({'id': 'rec-4', 'state': 'not-json'});
        await Future<void>.delayed(const Duration(milliseconds: 30));
        expect(received.length, 1);

        await engine.stop();
        expect(engine.status.value, RealtimeSyncStatus.disabled);
        expect(engine.connected, isFalse);
        engine.dispose();
        await streamController.close();
      },
    );

    test(
      'reconnects with backoff, resets attempts on open and stops cleanly',
      () async {
        var calls = 0;
        void Function()? latestOpen;
        final openedStreams = <StreamController<Map<String, dynamic>>>[];
        final engine = RealtimeSyncEngine(
          watch: (onOpen) {
            calls++;
            if (calls <= 2) throw StateError('offline');
            latestOpen = onOpen;
            final controller = StreamController<Map<String, dynamic>>();
            openedStreams.add(controller);
            return controller.stream;
          },
          onRemoteState: (_, _) async {},
          initialBackoff: const Duration(milliseconds: 15),
          backoffFactor: 2,
          maxBackoff: const Duration(milliseconds: 40),
        );
        final statuses = <RealtimeSyncStatus>[];
        engine.status.addListener(() => statuses.add(engine.status.value));

        await engine.start();
        expect(calls, 1);
        expect(engine.status.value, RealtimeSyncStatus.reconnecting);
        expect(engine.reconnectAttempts, 1);
        expect(engine.nextDelay, const Duration(milliseconds: 15));
        expect(engine.lastError, isA<StateError>());

        await waitForCondition(() => calls >= 2);
        expect(engine.reconnectAttempts, 2);
        expect(engine.nextDelay, const Duration(milliseconds: 30));

        await waitForCondition(() => calls >= 3);
        latestOpen!();
        expect(engine.connected, isTrue);
        expect(engine.status.value, RealtimeSyncStatus.connected);
        expect(engine.reconnectAttempts, 0);
        expect(engine.nextDelay, const Duration(milliseconds: 15));
        expect(engine.lastError, isNull);
        expect(
          statuses,
          containsAll([
            RealtimeSyncStatus.connecting,
            RealtimeSyncStatus.reconnecting,
            RealtimeSyncStatus.connected,
          ]),
        );

        await engine.stop();
        expect(engine.status.value, RealtimeSyncStatus.disabled);
        final callsAfterStop = calls;
        await Future<void>.delayed(const Duration(milliseconds: 90));
        expect(calls, callsAfterStop);
        engine.dispose();
        for (final stream in openedStreams) {
          await stream.close();
        }
      },
    );

    test('stream error triggers reconnect status', () async {
      final failed = StreamController<Map<String, dynamic>>();
      void Function()? open;
      final engine = RealtimeSyncEngine(
        watch: (onOpen) {
          open = onOpen;
          return failed.stream;
        },
        onRemoteState: (_, _) async {},
        initialBackoff: const Duration(milliseconds: 50),
        maxBackoff: const Duration(milliseconds: 50),
      );
      await engine.start();
      open!();
      expect(engine.status.value, RealtimeSyncStatus.connected);
      failed.addError(SyncException('нет сети'));
      await waitForCondition(
        () => engine.status.value == RealtimeSyncStatus.reconnecting,
      );
      expect(engine.connected, isFalse);
      expect(engine.reconnectAttempts, 1);
      expect(engine.lastError, isA<SyncException>());
      await engine.stop();
      engine.dispose();
      await failed.close();
    });
  });

  group('SyncDelta LWW helpers', () {
    test(
      'toDeltaSince filters by cursor and applyDelta merges last-write-wins',
      () {
        final snapshot = SyncSnapshot(
          progress: {
            'old': {'position_ms': 1, 'updated_at': 100},
            'new': {'position_ms': 2, 'updated_at': 300},
          },
          favorites: {'fav-old': 150, 'fav-new': 350, 'fav-del': -400},
          watchlist: {'w-old': 120, 'w-new': 500},
          settings: {'theme': 'dark', 'quality': '1080p'},
          settingTimes: {'theme': 110, 'quality': 600},
        );
        expect(snapshot.updatedAt, 600);
        expect(snapshot.latestUpdatedAt, 600);

        final delta = snapshot.toDeltaSince(200);
        expect(delta.progress.keys, ['new']);
        expect(delta.favorites.keys, containsAll(['fav-new', 'fav-del']));
        expect(delta.favorites.containsKey('fav-old'), isFalse);
        expect(delta.watchlist.keys, ['w-new']);
        expect(delta.settings, {'quality': '1080p'});
        expect(delta.settingTimes, {'quality': 600});
        expect(delta.latestUpdatedAt, 600);
        expect(delta.toJson()['favorites'], {'fav-new': 350, 'fav-del': -400});

        final roundTrip = SyncDelta.fromJson(delta.toJson());
        expect(roundTrip.progress.keys, ['new']);
        expect(roundTrip.latestUpdatedAt, 600);

        final local = SyncSnapshot(
          progress: {
            'm': {'position_ms': 500, 'updated_at': 1000},
          },
          favorites: {'f': 900},
        );
        final older = SyncDelta(
          progress: {
            'm': {'position_ms': 1, 'updated_at': 900},
          },
          favorites: {'f': 800},
          watchlist: {'x': 900},
        );
        final ignored = local.applyDelta(older);
        expect(ignored.progress['m']!['position_ms'], 500);
        expect(ignored.favorites['f'], 900);
        expect(ignored.watchlist['x'], 900);

        final newer = SyncDelta(
          progress: {
            'm': {'position_ms': 777, 'updated_at': 1100},
          },
          favorites: {'f': -1200},
        );
        final applied = local.applyDelta(newer);
        expect(applied.progress['m']!['position_ms'], 777);
        expect(applied.favorites['f'], -1200);
        expect(local.progress['m']!['position_ms'], 500);
      },
    );

    test('latestUpdatedAt includes deletion tombstones and equivalentTo detects changes', () {
      final base = SyncSnapshot(
        favorites: {'a': 100, 'b': -250},
        watchlist: {'w': -400},
      );
      // updatedAt ignores negative tombstones, latestUpdatedAt accounts for them.
      expect(base.updatedAt, 100);
      expect(base.latestUpdatedAt, 400);
      final copy = SyncSnapshot(
        favorites: {'a': 100, 'b': -250},
        watchlist: {'w': -400},
      );
      expect(base.equivalentTo(copy), isTrue);
      copy.progress['m1'] = {'position_ms': 5, 'updated_at': 500};
      expect(base.equivalentTo(copy), isFalse);
      expect(copy.equivalentTo(base), isFalse);
    });
  });

  group('SyncOutbox', () {
    test('deduplicates by kind/id, bounds size and survives restart', () async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final outbox = SyncOutbox(preferences: preferences, maxEntries: 3);
      expect(outbox.pending, isEmpty);

      await outbox.add(
        id: 'state',
        kind: 'snapshot',
        updatedAt: 100,
        payload: {'v': 1},
      );
      await outbox.add(
        id: 'state',
        kind: 'snapshot',
        updatedAt: 50,
        payload: {'v': 0},
      );
      expect(outbox.pending.length, 1);
      expect(outbox.pending.single.updatedAt, 100);
      expect(outbox.pending.single.payload['v'], 1);

      await outbox.add(
        id: 'state',
        kind: 'snapshot',
        updatedAt: 200,
        payload: {'v': 2},
      );
      expect(outbox.pending.single.updatedAt, 200);
      expect(outbox.pending.single.payload['v'], 2);

      await outbox.add(
        id: 'a',
        kind: 'progress',
        updatedAt: 300,
        payload: {'p': 1},
      );
      await outbox.add(
        id: 'b',
        kind: 'progress',
        updatedAt: 150,
        payload: {'p': 2},
      );
      await outbox.add(
        id: 'c',
        kind: 'bookmark',
        updatedAt: 400,
        payload: {'b': 1},
      );
      expect(outbox.pending.map((entry) => entry.id).toList(), [
        'state',
        'a',
        'c',
      ]);

      final restored = SyncOutbox(preferences: preferences, maxEntries: 3);
      expect(restored.pending.map((entry) => entry.id).toList(), [
        'state',
        'a',
        'c',
      ]);
      expect(restored.pending.first.updatedAt, 200);
      expect(restored.pending.first.payload['v'], 2);
    });

    test(
      'drain is single-flight, keeps failed entries and acks delivered ones',
      () async {
        SharedPreferences.setMockInitialValues({});
        final preferences = await SharedPreferences.getInstance();
        final outbox = SyncOutbox(preferences: preferences);
        await outbox.add(
          id: 'one',
          kind: 'snapshot',
          updatedAt: 100,
          payload: {'v': 1},
        );
        await outbox.add(
          id: 'two',
          kind: 'snapshot',
          updatedAt: 200,
          payload: {'v': 2},
        );
        final gate = Completer<void>();
        final sent = <String>[];
        var sendCalls = 0;
        final first = outbox.drain((entry) async {
          sendCalls++;
          if (entry.id == 'one') await gate.future;
          sent.add(entry.id);
        });
        final second = outbox.drain((entry) async {
          sendCalls++;
        });
        expect(identical(first, second), isTrue);
        gate.complete();
        await Future.wait([first, second]);
        expect(sent, ['one', 'two']);
        expect(sendCalls, 2);
        expect(outbox.pending, isEmpty);
        expect(preferences.getString(SyncOutbox.storageKey), isNull);

        await outbox.add(
          id: 'three',
          kind: 'snapshot',
          updatedAt: 300,
          payload: {'v': 3},
        );
        await outbox.add(
          id: 'four',
          kind: 'snapshot',
          updatedAt: 400,
          payload: {'v': 4},
        );
        await expectLater(
          outbox.drain((entry) async {
            if (entry.id == 'three') throw SyncException('offline');
          }),
          throwsA(isA<SyncException>()),
        );
        expect(outbox.pending.map((entry) => entry.id).toList(), [
          'three',
          'four',
        ]);

        final restored = SyncOutbox(preferences: preferences);
        expect(restored.pending.map((entry) => entry.id).toList(), [
          'three',
          'four',
        ]);
        final delivered = <String>[];
        await restored.drain((entry) async {
          delivered.add(entry.id);
        });
        expect(delivered, ['three', 'four']);
        expect(restored.pending, isEmpty);

        await restored.add(id: 'x', kind: 'k', updatedAt: 1, payload: {'a': 1});
        await restored.clear();
        expect(restored.pending, isEmpty);
        expect(preferences.getString(SyncOutbox.storageKey), isNull);
      },
    );
  });

  group('AccountController realtime integration', () {
    test('login starts realtime, SSE events merge LWW into snapshot and Drift, disable/logout stop it', () async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final database = openMemoryDatabase();
      final repo = LibraryRepository(database);
      final requests = <String>[];
      final mock = MockClient((request) async {
        requests.add('${request.method} ${request.url.path}');
        final path = request.url.path;
        if (path.contains('auth-with-password')) {
          return jsonResponse(
            '{"token":"tok","record":{"id":"u1","email":"user@example.com"}}',
          );
        }
        if (request.method == 'GET' &&
            path.contains('omnicinema_sync/records')) {
          return jsonResponse('{"items":[]}');
        }
        if ((request.method == 'POST' || request.method == 'PATCH') &&
            path.contains('omnicinema_sync/records')) {
          return jsonResponse(
            '{"id":"rec-new"}',
            request.method == 'POST' ? 201 : 200,
          );
        }
        return jsonResponse('{}', 404);
      });
      final streamControllers = <StreamController<Map<String, dynamic>>>[];
      final openCallbacks = <void Function()>[];
      var cancelled = 0;
      var watchCalls = 0;
      final controller = AccountController(
        client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
        preferences: preferences,
        library: repo,
        pushDebounce: Duration.zero,
        realtimeWatch: (session, onOpen) {
          expect(session.userId, 'u1');
          watchCalls++;
          openCallbacks.add(onOpen);
          final streamController = StreamController<Map<String, dynamic>>();
          streamController.onCancel = () {
            cancelled++;
          };
          streamControllers.add(streamController);
          return streamController.stream;
        },
      );
      addTearDown(() async {
        for (final streamController in streamControllers) {
          if (!streamController.isClosed) await streamController.close();
        }
        await database.close();
      });

      await controller.init();
      expect(controller.realtimeStatus, RealtimeSyncStatus.disabled);

      var notifications = 0;
      controller.addListener(() => notifications++);

      expect(await controller.login('user@example.com', 'secret123'), isTrue);
      expect(watchCalls, 1);
      expect(controller.realtimeActive, isTrue);
      expect(controller.realtimeStatus, RealtimeSyncStatus.connecting);

      openCallbacks.single();
      expect(controller.realtimeStatus, RealtimeSyncStatus.connected);
      await waitForCondition(
        () => requests.any(
          (r) => r == 'GET /api/collections/omnicinema_sync/records',
        ),
      );

      final notificationsBeforeEvent = notifications;
      const remoteState =
          '{"progress":{"m1":{"position_ms":4200,"duration_ms":60000,"updated_at":9000000000600,"title":"Дюна"}},'
          '"favorites":{"fav-1":9000000000500},"watchlist":{"later-1":9000000000450},'
          '"settings":{"quality":"1080p"},"setting_times":{"quality":9000000000400}}';
      streamControllers.last.add({
        'id': 'rec-1',
        'state': remoteState,
        'updated_at': 9000000000600,
      });
      await waitForCondition(() async {
        final progress = await repo.getProgress('standard', 'm1');
        return progress != null &&
            progress.positionMs == 4200 &&
            progress.title == 'Дюна' &&
            await repo.isBookmarked(
              'standard',
              'fav-1',
              listType: LibraryRepository.listFavorite,
            ) &&
            await repo.isBookmarked(
              'standard',
              'later-1',
              listType: LibraryRepository.listWatchlist,
            ) &&
            await repo.getSetting('standard', 'sync', 'quality') == '1080p' &&
            (preferences.getString(AccountController.stateKey) ?? '').contains(
              '"m1"',
            );
      });
      expect(controller.snapshot.progress['m1']!['position_ms'], 4200);
      expect(controller.snapshot.favoriteIds, ['fav-1']);
      expect(controller.snapshot.watchlistIds, ['later-1']);
      expect(controller.snapshot.settings['quality'], '1080p');
      expect(notifications, greaterThan(notificationsBeforeEvent));
      expect(
        await repo.getSetting('standard', 'sync', 'snapshot'),
        contains('"m1"'),
      );

      // Older remote state must be ignored by LWW (no data change, no notify).
      final notificationsBeforeOlder = notifications;
      streamControllers.last.add({
        'id': 'rec-1',
        'state':
            '{"progress":{"m1":{"position_ms":100,"duration_ms":60000,"updated_at":9000000000000}},'
            '"favorites":{},"watchlist":{},"settings":{},"setting_times":{}}',
        'updated_at': 9000000000000,
      });
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(controller.snapshot.progress['m1']!['position_ms'], 4200);
      expect(controller.snapshot.favoriteIds, ['fav-1']);
      expect(notifications, notificationsBeforeOlder);

      // Newer remote event with favorite tombstone removes the local bookmark.
      streamControllers.last.add({
        'id': 'rec-1',
        'state':
            '{"progress":{"m1":{"position_ms":5000,"duration_ms":60000,"updated_at":9000000000700,"title":"Дюна"}},'
            '"favorites":{"fav-1":-9000000000750},"watchlist":{},"settings":{},"setting_times":{}}',
        'updated_at': 9000000000750,
      });
      await waitForCondition(() async {
        final progress = await repo.getProgress('standard', 'm1');
        return progress != null &&
            progress.positionMs == 5000 &&
            !await repo.isBookmarked('standard', 'fav-1');
      });
      expect(controller.snapshot.progress['m1']!['position_ms'], 5000);
      expect(controller.snapshot.favoriteIds, isEmpty);
      expect(await repo.getBookmark('standard', 'fav-1'), isNull);

      // Disabling stops the subscription and ignores further events.
      controller.setRealtimeEnabled(false);
      await waitForCondition(() => !controller.realtimeActive);
      expect(controller.realtimeStatus, RealtimeSyncStatus.disabled);
      expect(cancelled, 1);
      expect(streamControllers.last.hasListener, isFalse);
      expect(controller.snapshot.progress['m1']!['position_ms'], 5000);

      // Re-enabling reconnects with a fresh stream.
      controller.setRealtimeEnabled(true);
      await waitForCondition(() => controller.realtimeActive);
      expect(watchCalls, 2);
      expect(controller.realtimeStatus, RealtimeSyncStatus.connecting);
      openCallbacks.last();
      expect(controller.realtimeStatus, RealtimeSyncStatus.connected);
      streamControllers.last.add({
        'id': 'rec-2',
        'state':
            '{"progress":{"m1":{"position_ms":6500,"duration_ms":60000,"updated_at":9000000000900,"title":"Дюна"}},'
            '"favorites":{},"watchlist":{},"settings":{},"setting_times":{}}',
        'updated_at': 9000000000900,
      });
      await waitForCondition(
        () => controller.snapshot.progress['m1']!['position_ms'] == 6500,
      );

      await controller.logout();
      expect(controller.signedIn, isFalse);
      expect(controller.realtimeActive, isFalse);
      expect(controller.realtimeStatus, RealtimeSyncStatus.disabled);
      expect(cancelled, 2);
      expect(preferences.getString(AccountController.sessionKey), isNull);
      controller.dispose();
    });

    test('auto-starts realtime on init for saved session and honours realtimeEnabled', () async {
      SharedPreferences.setMockInitialValues({
        AccountController.sessionKey: jsonEncode({
          'token': 'saved-token',
          'user_id': 'u9',
          'email': 'saved@example.com',
        }),
      });
      final preferences = await SharedPreferences.getInstance();
      final mock = MockClient((request) async => jsonResponse('{}', 404));
      final streams = <StreamController<Map<String, dynamic>>>[];
      var watchCalls = 0;
      StreamController<Map<String, dynamic>> newStream() {
        final stream = StreamController<Map<String, dynamic>>();
        streams.add(stream);
        return stream;
      }

      final controller = AccountController(
        client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
        preferences: preferences,
        pushDebounce: Duration.zero,
        realtimeWatch: (session, onOpen) {
          watchCalls++;
          expect(session.token, 'saved-token');
          return newStream().stream;
        },
      );
      await controller.init();
      expect(watchCalls, 1);
      expect(controller.realtimeActive, isTrue);
      expect(controller.realtimeStatus, RealtimeSyncStatus.connecting);
      await controller.stopRealtime();
      controller.dispose();

      final disabled = AccountController(
        client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
        preferences: preferences,
        pushDebounce: Duration.zero,
        realtimeEnabled: false,
        realtimeWatch: (session, onOpen) {
          watchCalls++;
          return newStream().stream;
        },
      );
      await disabled.init();
      expect(watchCalls, 1);
      expect(disabled.realtimeActive, isFalse);
      expect(disabled.realtimeStatus, RealtimeSyncStatus.disabled);
      disabled.setRealtimeEnabled(true);
      await waitForCondition(() => disabled.realtimeActive);
      expect(watchCalls, 2);
      expect(disabled.realtimeStatus, RealtimeSyncStatus.connecting);
      await disabled.logout();
      disabled.dispose();
      for (final stream in streams) {
        await stream.close();
      }
    });

    test('failed delta pushes queue in outbox and retryOutbox delivers the merged snapshot', () async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final keepAlive = StreamController<Map<String, dynamic>>();
      addTearDown(keepAlive.close);
      var failPush = true;
      var pushAttempts = 0;
      final pushedStates = <String>[];
      final mock = MockClient((request) async {
        final path = request.url.path;
        if (path.contains('auth-with-password')) {
          return jsonResponse(
            '{"token":"tok","record":{"id":"u1","email":"u@example.com"}}',
          );
        }
        if (request.method == 'GET' &&
            path.contains('omnicinema_sync/records')) {
          return jsonResponse('{"items":[]}');
        }
        if ((request.method == 'POST' || request.method == 'PATCH') &&
            path.contains('omnicinema_sync/records')) {
          pushAttempts++;
          if (failPush) {
            return jsonResponse('{"message":"Сервер недоступен"}', 503);
          }
          pushedStates.add(
            (jsonDecode(request.body) as Map<String, dynamic>)['state']
                as String,
          );
          return jsonResponse(
            '{"id":"rec-9"}',
            request.method == 'POST' ? 201 : 200,
          );
        }
        return jsonResponse('{}', 404);
      });
      final controller = AccountController(
        client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
        preferences: preferences,
        pushDebounce: Duration.zero,
        realtimeWatch: (session, onOpen) => keepAlive.stream,
      );
      addTearDown(controller.dispose);
      await controller.init();
      expect(await controller.login('u@example.com', 'secret123'), isTrue);

      await controller.saveProgress(
        'm1',
        1234,
        durationMs: 60000,
        title: 'Начало',
      );
      await waitForCondition(() => controller.outbox.pending.isNotEmpty);
      expect(pushAttempts, 1);
      expect(
        controller.outbox.pending.single.id,
        AccountController.outboxStateId,
      );
      expect(
        controller.outbox.pending.single.kind,
        AccountController.outboxStateKind,
      );
      expect(
        controller.outbox.pending.single.updatedAt,
        controller.snapshot.progress['m1']!['updated_at'],
      );

      // A newer local change replaces the queued snapshot (LWW dedupe).
      await controller.setSetting('quality', '720p');
      await waitForCondition(() => pushAttempts >= 2);
      await waitForCondition(() => controller.outbox.pending.length == 1);
      final queued = controller.outbox.pending.single.payload;
      expect(
        (queued['settings'] as Map<String, dynamic>).containsKey('quality'),
        isTrue,
      );
      expect(
        (queued['progress'] as Map<String, dynamic>).containsKey('m1'),
        isTrue,
      );

      failPush = false;
      await controller.retryOutbox();
      await waitForCondition(() => controller.outbox.isEmpty);
      expect(pushedStates, hasLength(1));
      final sent = SyncSnapshot.fromJson(
        jsonDecode(pushedStates.single) as Map<String, dynamic>,
      );
      expect(sent.progress['m1']!['position_ms'], 1234);
      expect(sent.settings['quality'], '720p');
      expect(preferences.getString(SyncOutbox.storageKey), isNull);
      expect(pushAttempts, 3);

      await controller.logout();
    });

    test(
      'coalesces parallel schedulePush triggers into a single upsert',
      () async {
        SharedPreferences.setMockInitialValues({});
        final preferences = await SharedPreferences.getInstance();
        final keepAlive = StreamController<Map<String, dynamic>>();
        addTearDown(keepAlive.close);
        var upsertCount = 0;
        final gate = Completer<void>();
        final mock = MockClient((request) async {
          final path = request.url.path;
          if (path.contains('auth-with-password')) {
            return jsonResponse(
              '{"token":"tok","record":{"id":"u1","email":"u@example.com"}}',
            );
          }
          if (request.method == 'GET' &&
              path.contains('omnicinema_sync/records')) {
            return jsonResponse('{"items":[]}');
          }
          if ((request.method == 'POST' || request.method == 'PATCH') &&
              path.contains('omnicinema_sync/records')) {
            upsertCount++;
            await gate.future;
            return jsonResponse(
              '{"id":"rec-1"}',
              request.method == 'POST' ? 201 : 200,
            );
          }
          return jsonResponse('{}', 404);
        });
        final controller = AccountController(
          client: PocketBaseClient(client: mock, baseUrl: 'https://pb.example'),
          preferences: preferences,
          pushDebounce: const Duration(milliseconds: 15),
          realtimeWatch: (session, onOpen) => keepAlive.stream,
        );
        addTearDown(controller.dispose);
        await controller.init();
        expect(await controller.login('u@example.com', 'secret123'), isTrue);

        await controller.saveProgress('m1', 500, durationMs: 1000, title: 'Т');
        final first = controller.schedulePush();
        final second = controller.schedulePush();
        await waitForCondition(() => upsertCount == 1);
        gate.complete();
        await Future.wait([first, second]);
        await Future<void>.delayed(const Duration(milliseconds: 40));
        expect(upsertCount, 1);
        await controller.logout();
      },
    );
  });
}
