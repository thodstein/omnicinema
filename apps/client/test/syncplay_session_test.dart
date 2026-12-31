import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/syncplay_session.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

import 'support/player_fakes.dart';

const _card = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
);

const _source = PlayableSource(
  sourceId: 'kodik:1',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/matrix.m3u8',
);

class _SyncPlayHub {
  final List<String> requests = [];
  final List<Map<String, dynamic>> createRequests = [];
  final List<Map<String, dynamic>> stateRequests = [];
  final List<Map<String, dynamic>> joinRequests = [];
  final List<Map<String, dynamic>> leaveBodies = [];
  final List<String> leavePaths = [];
  final List<Map<String, dynamic>> deleteBodies = [];
  final List<String> deletePaths = [];
  final List<Map<String, String>> getQueries = [];
  Map<String, dynamic>? lastDeleteBody;

  int statusForGet = 200;
  int statusForJoin = 200;
  int statusForCreate = 200;
  int statusForState = 200;
  int getCalls = 0;

  String hostKey = 'host-secret-key';

  Map<String, dynamic> room = <String, dynamic>{
    'room_id': 'ROOM01',
    'version': 0,
    'members': 0,
    'state': <String, dynamic>{
      'media_title': '',
      'media_url': '',
      'position_ms': 0,
      'is_playing': false,
      'rate': 1.0,
      'action': 'progress',
      'updated_at_ms': 0,
    },
    'updated_at': '2026-01-01T00:00:00Z',
    'expires_at': '2026-01-01T02:00:00Z',
  };

  Map<String, dynamic> get roomState =>
      Map<String, dynamic>.from(room['state'] as Map);

  http.Response _json(int status, Object body) => http.Response(
    jsonEncode(body),
    status,
    headers: {'content-type': 'application/json; charset=utf-8'},
  );

  Map<String, dynamic> _body(http.Request request) {
    if (request.body.trim().isEmpty) return <String, dynamic>{};
    final decoded = jsonDecode(request.body);
    return decoded is Map<String, dynamic> ? decoded : <String, dynamic>{};
  }

  Future<http.Response> handle(http.Request request) async {
    final path = request.url.path;
    final method = request.method;
    requests.add('$method $path');
    if (path == '/api/v1/localization/config') {
      return _json(200, {
        'enabled': true,
        'target_language': 'ru',
        'default_voice': 'ru-irinia-medium',
        'voices': ['ru-irinia-medium'],
        'modes': ['subtitles', 'voice', 'both'],
      });
    }
    if (path == '/api/v1/intro/markers') {
      return _json(200, {'enabled': false, 'intro': [], 'credits': []});
    }
    if (path == '/api/v1/syncplay/rooms' && method == 'POST') {
      final body = _body(request);
      createRequests.add(body);
      if (statusForCreate != 200) {
        return _json(statusForCreate, {'error': 'Ошибка создания комнаты'});
      }
      return _json(200, {'room': room, 'host_key': hostKey});
    }
    final match = RegExp(
      r'^/api/v1/syncplay/rooms/([^/]+)(?:/(join|state|leave))?$',
    ).firstMatch(path);
    if (match != null) {
      final roomId = Uri.decodeComponent(match.group(1)!);
      final action = match.group(2);
      if (action == 'state' && method == 'POST') {
        final body = _body(request);
        stateRequests.add(body);
        if (statusForState != 200) {
          return _json(statusForState, {'error': 'Ошибка обновления'});
        }
        final nextState = Map<String, dynamic>.from(room['state'] as Map);
        nextState['media_title'] = body['media_title'];
        nextState['media_url'] = body['media_url'];
        nextState['position_ms'] = body['position_ms'];
        nextState['is_playing'] = body['is_playing'];
        nextState['rate'] = body['rate'];
        nextState['action'] = body['action'];
        nextState['updated_at_ms'] = DateTime.now().millisecondsSinceEpoch;
        room = <String, dynamic>{
          ...room,
          'version': ((room['version'] as int?) ?? 0) + 1,
          'state': nextState,
        };
        return _json(200, room);
      }
      if (action == 'join' && method == 'POST') {
        final body = _body(request);
        joinRequests.add({...body, 'room_id': roomId});
        if (statusForJoin != 200) {
          return _json(statusForJoin, {
            'error': 'Комната не найдена или истекла',
          });
        }
        return _json(200, {'member_id': 'member-1', 'room': room});
      }
      if (action == 'leave' && method == 'POST') {
        leavePaths.add(path);
        leaveBodies.add(_body(request));
        return _json(200, {'left': true});
      }
      if (action == null && method == 'GET') {
        getCalls++;
        getQueries.add(request.url.queryParameters);
        if (statusForGet != 200) {
          return _json(statusForGet, {
            'error': 'Комната не найдена или истекла',
          });
        }
        return _json(200, room);
      }
      if (action == null && method == 'DELETE') {
        final body = _body(request);
        deletePaths.add(path);
        deleteBodies.add(body);
        lastDeleteBody = body;
        return _json(200, {'deleted': true});
      }
    }
    return _json(404, {'error': 'Не найдено: $path'});
  }
}

Map<String, dynamic> _roomWith({
  required int version,
  required int positionMs,
  required bool isPlaying,
  required int updatedAtMs,
  double rate = 1.0,
  int members = 1,
  String roomId = 'ROOM01',
}) {
  return <String, dynamic>{
    'room_id': roomId,
    'version': version,
    'members': members,
    'state': <String, dynamic>{
      'media_title': 'Матрица',
      'media_url': 'https://cdn.example/matrix.m3u8',
      'position_ms': positionMs,
      'is_playing': isPlaying,
      'rate': rate,
      'action': isPlaying ? 'play' : 'pause',
      'updated_at_ms': updatedAtMs,
    },
    'updated_at': '2026-01-01T00:00:00Z',
    'expires_at': '2026-01-01T02:00:00Z',
  };
}

Future<
  ({
    PlayerController controller,
    FakeBackend backend,
    LocalizationController hub,
  })
>
_makeController(_SyncPlayHub mock) async {
  final client = MockClient(mock.handle);
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.off,
      ),
    ),
  );
  await hub.init();
  final backend = FakeBackend();
  final controller = PlayerController(
    api: OmniHubClient(client: client),
    localizationApi: LocalizationApi(client: client),
    hub: hub,
    backendFactory: () => backend,
    voiceBackendFactory: FakeBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: MemoryPlaybackPreferencesStore(
      const PlaybackPreferences(scrobblingEnabled: false),
    ),
    deviceClass: 'desktop',
    startupTimeout: const Duration(seconds: 5),
  );
  await controller.open(
    const PlaybackRequest(card: _card, sources: [_source], autoLocalize: false),
  );
  return (controller: controller, backend: backend, hub: hub);
}

SyncPlaySession _makeSession(
  PlayerController controller, {
  Duration pollInterval = const Duration(hours: 1),
  Duration broadcastInterval = const Duration(hours: 1),
  DateTime Function()? clock,
}) {
  return SyncPlaySession(
    api: controller.api,
    settings: () => controller.hub.settings,
    controller: () => controller,
    pollInterval: pollInterval,
    broadcastInterval: broadcastInterval,
    clock: clock,
  );
}

Future<void> _waitFor(
  bool Function() condition, {
  int attempts = 400,
  Duration step = const Duration(milliseconds: 5),
}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await Future<void>.delayed(step);
  }
  fail('Условие не выполнилось за отведённое время');
}

void main() {
  test(
    'createRoom makes host, publishes media state and leave deletes room',
    () async {
      final mock = _SyncPlayHub();
      final env = await _makeController(mock);
      final session = _makeSession(env.controller);
      env.backend.emit(
        position: const Duration(seconds: 12),
        duration: const Duration(minutes: 10),
        playing: true,
      );

      final ok = await session.createRoom(hostName: 'Хост');
      expect(ok, isTrue);
      expect(session.active, isTrue);
      expect(session.isHost, isTrue);
      expect(session.roomId, 'ROOM01');
      expect(session.hostKey, 'host-secret-key');
      expect(session.statusLabel, 'Вы ведущий');
      expect(mock.createRequests.single['host_name'], 'Хост');
      expect(mock.stateRequests, isNotEmpty);
      final first = mock.stateRequests.first;
      expect(first['host_key'], 'host-secret-key');
      expect(first['action'], 'media');
      expect(first['media_title'], 'Матрица');
      expect(first['media_url'], 'https://cdn.example/matrix.m3u8');
      expect(first['position_ms'], 12000);
      expect(first['is_playing'], isTrue);
      expect(first['rate'], 1.0);

      await session.leave();
      expect(session.active, isFalse);
      expect(session.roomId, isNull);
      expect(session.hostKey, isNull);
      expect(mock.deletePaths.single, '/api/v1/syncplay/rooms/ROOM01');
      expect(mock.lastDeleteBody?['host_key'], 'host-secret-key');

      session.dispose();
      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test(
    'host onControllerChanged publishes play, pause, seek and media',
    () async {
      var now = DateTime(2026, 1, 1, 12);
      final mock = _SyncPlayHub();
      final env = await _makeController(mock);
      env.backend.emit(playing: false, position: Duration.zero);
      final session = _makeSession(env.controller, clock: () => now);
      await session.createRoom();
      mock.stateRequests.clear();
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 1),
        duration: const Duration(minutes: 10),
      );

      session.onControllerChanged();
      await _waitFor(() => mock.stateRequests.isNotEmpty);
      expect(mock.stateRequests.last['action'], 'play');

      now = now.add(const Duration(milliseconds: 500));
      env.backend.emit(playing: false, position: const Duration(seconds: 1));
      session.onControllerChanged();
      await _waitFor(() => mock.stateRequests.length >= 2);
      expect(mock.stateRequests.last['action'], 'pause');

      now = now.add(const Duration(milliseconds: 500));
      env.backend.emit(position: const Duration(seconds: 30));
      session.onControllerChanged();
      await _waitFor(() => mock.stateRequests.length >= 3);
      expect(mock.stateRequests.last['action'], 'seek');
      expect(mock.stateRequests.last['position_ms'], 30000);

      now = now.add(const Duration(milliseconds: 500));
      await env.controller.open(
        const PlaybackRequest(
          card: MediaCard(
            id: 'yts:2',
            mediaType: 'movie',
            category: 'movies',
            title: 'Другой фильм',
          ),
          sources: [
            PlayableSource(
              sourceId: 'kodik:2',
              providerName: 'kodik',
              sourceType: 'hls',
              title: 'Другой фильм',
              quality: '1080p',
              playUrl: 'https://cdn.example/other.m3u8',
            ),
          ],
          autoLocalize: false,
        ),
      );
      session.onControllerChanged();
      await _waitFor(() => mock.stateRequests.length >= 4);
      expect(mock.stateRequests.last['action'], 'media');
      expect(mock.stateRequests.last['media_title'], 'Другой фильм');
      expect(
        mock.stateRequests.last['media_url'],
        'https://cdn.example/other.m3u8',
      );

      await session.leave();
      session.dispose();
      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test('host pollOnce only refreshes members and version', () async {
    final mock = _SyncPlayHub();
    final env = await _makeController(mock);
    final session = _makeSession(env.controller);
    await session.createRoom();
    env.backend.emit(
      playing: false,
      position: const Duration(seconds: 5),
      duration: const Duration(minutes: 10),
    );
    final positionBefore = env.controller.position;
    final seeksBefore = env.backend.seekPositions.length;
    mock.room = _roomWith(
      version: 9,
      positionMs: 90000,
      isPlaying: true,
      updatedAtMs: 0,
      members: 3,
    );

    await session.pollOnce();
    expect(session.members, 3);
    expect(session.version, 9);
    expect(env.controller.position, positionBefore);
    expect(env.backend.seekPositions.length, seeksBefore);
    expect(env.controller.playing, isFalse);

    await session.leave();
    session.dispose();
    env.controller.dispose();
    env.hub.dispose();
  });

  test(
    'guest join applies remote state and poll syncs play/pause/seek/rate',
    () async {
      final mock = _SyncPlayHub();
      final env = await _makeController(mock);
      env.backend.emit(
        playing: false,
        position: Duration.zero,
        duration: const Duration(minutes: 10),
      );
      var now = DateTime(2026, 1, 1, 12);
      final session = _makeSession(env.controller, clock: () => now);
      mock.room = _roomWith(
        version: 5,
        positionMs: 10000,
        isPlaying: true,
        updatedAtMs: now.millisecondsSinceEpoch,
      );

      final joined = await session.joinRoom('room01', name: 'Гость');
      expect(joined, isTrue);
      expect(session.active, isTrue);
      expect(session.isHost, isFalse);
      expect(session.statusLabel, 'Участник');
      expect(session.roomId, 'ROOM01');
      expect(session.memberId, 'member-1');
      expect(mock.joinRequests.single['room_id'], 'ROOM01');
      expect(mock.joinRequests.single['name'], 'Гость');
      expect(env.controller.playing, isTrue);
      expect(env.backend.seekPositions, isNotEmpty);
      expect(
        (env.backend.seekPositions.last.inMilliseconds - 10000).abs() <= 1200,
        isTrue,
      );

      // Remote pause at 20 s (version changed).
      env.backend.seekPositions.clear();
      mock.room = _roomWith(
        version: 6,
        positionMs: 20000,
        isPlaying: false,
        updatedAtMs: now.millisecondsSinceEpoch,
      );
      await session.pollOnce();
      expect(env.controller.playing, isFalse);
      expect(env.backend.seekPositions, isNotEmpty);
      expect(
        env.backend.seekPositions.last,
        const Duration(milliseconds: 20000),
      );

      // Remote play + rate change at 30 s.
      env.backend.seekPositions.clear();
      mock.room = _roomWith(
        version: 7,
        positionMs: 30000,
        isPlaying: true,
        rate: 1.5,
        updatedAtMs: now.millisecondsSinceEpoch,
      );
      await session.pollOnce();
      expect(env.controller.playing, isTrue);
      expect(env.controller.playbackRate, 1.5);
      expect(env.backend.rates.last, 1.5);
      expect(
        env.backend.seekPositions.last,
        const Duration(milliseconds: 30000),
      );

      // Same version and within tolerance: no extra seek.
      env.backend.seekPositions.clear();
      await session.pollOnce();
      expect(env.backend.seekPositions, isEmpty);
      expect(mock.getQueries.last['member_id'], 'member-1');

      // Room expired on the Hub: active state clears with a Russian error.
      mock.statusForGet = 404;
      await session.pollOnce();
      expect(session.active, isFalse);
      expect(session.roomId, isNull);
      expect(session.memberId, isNull);
      expect(session.error, 'Комната не найдена или истекла');

      session.dispose();
      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test(
    'guest drift beyond tolerance triggers seek, within tolerance does not',
    () async {
      final mock = _SyncPlayHub();
      final env = await _makeController(mock);
      final now = DateTime(2026, 1, 1, 12);
      final session = _makeSession(env.controller, clock: () => now);
      mock.room = _roomWith(
        version: 3,
        positionMs: 40000,
        isPlaying: false,
        updatedAtMs: now.millisecondsSinceEpoch,
      );
      expect(await session.joinRoom('ROOM01'), isTrue);
      expect(
        env.backend.seekPositions.last,
        const Duration(milliseconds: 40000),
      );

      // Move local playback to within 1.2 s of the remote position.
      env.backend.seekPositions.clear();
      env.backend.emit(position: const Duration(milliseconds: 41000));
      await session.pollOnce();
      expect(env.backend.seekPositions, isEmpty);

      // Position drifted by 5 s -> poll seeks back.
      env.backend.emit(position: const Duration(milliseconds: 45000));
      await session.pollOnce();
      expect(env.backend.seekPositions, isNotEmpty);
      expect(
        env.backend.seekPositions.last,
        const Duration(milliseconds: 40000),
      );

      await session.leave();
      session.dispose();
      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test('joinRoom validates code and maps 404 error', () async {
    final mock = _SyncPlayHub();
    final env = await _makeController(mock);
    final session = _makeSession(env.controller);

    expect(await session.joinRoom('ab'), isFalse);
    expect(session.error, 'Неверный код комнаты');
    expect(session.active, isFalse);
    expect(mock.requests.where((entry) => entry.contains('syncplay')), isEmpty);

    mock.statusForJoin = 404;
    expect(await session.joinRoom('ABC123'), isFalse);
    expect(session.error, 'Комната не найдена или истекла');
    expect(session.active, isFalse);
    expect(mock.joinRequests, hasLength(1));

    session.dispose();
    env.controller.dispose();
    env.hub.dispose();
  });

  test('guest leave calls leave endpoint with member id', () async {
    final mock = _SyncPlayHub();
    final env = await _makeController(mock);
    final now = DateTime(2026, 1, 1, 12);
    final session = _makeSession(env.controller, clock: () => now);
    mock.room = _roomWith(
      version: 1,
      positionMs: 0,
      isPlaying: false,
      updatedAtMs: now.millisecondsSinceEpoch,
    );
    expect(await session.joinRoom('ROOM01'), isTrue);
    await session.leave();
    expect(session.active, isFalse);
    expect(mock.leavePaths.single, '/api/v1/syncplay/rooms/ROOM01/leave');
    expect(mock.leaveBodies.single['member_id'], 'member-1');
    expect(mock.deleteBodies, isEmpty);

    session.dispose();
    env.controller.dispose();
    env.hub.dispose();
  });

  test('remotePositionMs and shouldSeek compute drift with tolerance', () {
    final now = DateTime(2026, 1, 1, 12);
    final paused = SyncPlayState(
      positionMs: 5000,
      isPlaying: false,
      updatedAtMs: now.millisecondsSinceEpoch - 10000,
    );
    expect(SyncPlaySession.remotePositionMs(paused, now: now), 5000);

    final playing = SyncPlayState(
      positionMs: 10000,
      isPlaying: true,
      rate: 2.0,
      updatedAtMs: now.millisecondsSinceEpoch - 2000,
    );
    expect(SyncPlaySession.remotePositionMs(playing, now: now), 14000);
    expect(
      SyncPlaySession.remotePositionMs(playing, now: now, rttMs: 200),
      13800,
    );

    final noTimestamp = SyncPlayState(
      positionMs: 7000,
      isPlaying: true,
      rate: 1.5,
      updatedAtMs: 0,
    );
    expect(SyncPlaySession.remotePositionMs(noTimestamp, now: now), 7000);

    final futureTimestamp = SyncPlayState(
      positionMs: 1000,
      isPlaying: true,
      rate: 1.0,
      updatedAtMs: now.millisecondsSinceEpoch + 5000,
    );
    expect(SyncPlaySession.remotePositionMs(futureTimestamp, now: now), 1000);

    expect(
      SyncPlaySession.shouldSeek(localMs: 10000, targetMs: 11200),
      isFalse,
    );
    expect(SyncPlaySession.shouldSeek(localMs: 10000, targetMs: 11201), isTrue);
    expect(
      SyncPlaySession.shouldSeek(
        localMs: 10000,
        targetMs: 12000,
        toleranceMs: 2000,
      ),
      isFalse,
    );
  });

  test(
    'periodic timers poll and broadcast progress while host plays',
    () async {
      final mock = _SyncPlayHub();
      final env = await _makeController(mock);
      final session = _makeSession(
        env.controller,
        pollInterval: const Duration(milliseconds: 20),
        broadcastInterval: const Duration(milliseconds: 20),
      );
      expect(await session.createRoom(), isTrue);
      final initialUpdates = mock.stateRequests.length;
      await _waitFor(
        () =>
            mock.stateRequests.length > initialUpdates &&
            mock.stateRequests.last['action'] == 'progress',
      );
      expect(mock.getCalls, greaterThan(0));

      await session.leave();
      final updatesAfterLeave = mock.stateRequests.length;
      final getsAfterLeave = mock.getCalls;
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(mock.stateRequests.length, updatesAfterLeave);
      expect(mock.getCalls, getsAfterLeave);

      session.dispose();
      env.controller.dispose();
      env.hub.dispose();
    },
  );
}
