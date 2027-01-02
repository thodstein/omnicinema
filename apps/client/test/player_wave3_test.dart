import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/pip_platform.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/player/syncplay_session.dart';
import 'package:omnicinema/features/player/system_brightness.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

import 'support/player_fakes.dart';

const _movieCard = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  tmdbId: 603,
  year: 1999,
);

const _seriesCard = MediaCard(
  id: 'series:1',
  mediaType: 'series',
  category: 'series',
  title: 'Тестовый сериал',
  imdbId: 'tt1234567',
);

const _source = PlayableSource(
  sourceId: 'kodik:1',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/matrix.m3u8',
);

const _source2 = PlayableSource(
  sourceId: 'alloha:1',
  providerName: 'alloha',
  sourceType: 'hls',
  title: 'Матрица 720p',
  quality: '720p',
  playUrl: 'https://cdn.example/matrix-720.m3u8',
);

class _RecordingBackend extends FakeBackend {
  final List<int> audioDelayCalls = [];
  final List<int> subtitleDelayCalls = [];
  final List<(double, double)> presentationCalls = [];

  @override
  Future<void> setAudioDelay(int milliseconds) async {
    audioDelayCalls.add(milliseconds);
  }

  @override
  Future<void> setSubtitleDelay(int milliseconds) async {
    subtitleDelayCalls.add(milliseconds);
  }

  @override
  Future<void> setSubtitlePresentation({
    double position = 10,
    double outline = 1,
  }) async {
    presentationCalls.add((position, outline));
  }
}

class _Wave3Hub {
  int scrobbleStatusCalls = 0;
  final List<Map<String, dynamic>> scrobbleBodies = [];
  int scrobblePostStatus = 200;

  final List<Map<String, dynamic>> syncplayCreate = [];
  final List<Map<String, dynamic>> syncplayJoin = [];
  final List<Map<String, dynamic>> syncplayState = [];
  final List<Map<String, dynamic>> syncplayLeave = [];
  final List<Map<String, dynamic>> syncplayDelete = [];
  int syncplayJoinStatus = 200;
  String syncRoomId = 'ABC123';
  String syncHostKey = 'secret-host-key-xyz';
  int _syncVersion = 0;

  Map<String, dynamic> _syncState({
    int positionMs = 0,
    bool isPlaying = false,
    String title = 'Матрица',
  }) {
    return <String, dynamic>{
      'media_title': title,
      'media_url': 'https://cdn.example/matrix.m3u8',
      'position_ms': positionMs,
      'is_playing': isPlaying,
      'rate': 1.0,
      'action': 'progress',
      'updated_at_ms': DateTime.now().millisecondsSinceEpoch,
    };
  }

  Map<String, dynamic> _syncRoom({
    int? version,
    int members = 0,
    Map<String, dynamic>? state,
  }) {
    final v = version ?? _syncVersion;
    return <String, dynamic>{
      'room_id': syncRoomId,
      'version': v,
      'members': members,
      'state': state ?? _syncState(),
      'updated_at': '2026-01-01T00:00:00Z',
      'expires_at': '2026-01-01T02:00:00Z',
    };
  }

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
    if (path == '/api/v1/health') {
      return _json(200, {
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      });
    }
    if (path == '/api/v1/torrents/stop') {
      return _json(200, {'stopped': true});
    }
    if (path == '/api/v1/scrobble/status' && method == 'GET') {
      scrobbleStatusCalls++;
      return _json(200, {
        'enabled': true,
        'providers': [
          {'id': 'trakt', 'configured': true},
          {'id': 'shikimori', 'configured': false},
        ],
      });
    }
    if (path == '/api/v1/scrobble' && method == 'POST') {
      final body = _body(request);
      scrobbleBodies.add(body);
      if (scrobblePostStatus != 200) {
        return _json(scrobblePostStatus, {'error': 'Скробблинг недоступен'});
      }
      return _json(200, {
        'provider': body['provider'],
        'sent': true,
        'skipped': false,
      });
    }
    if (path == '/api/v1/syncplay/rooms' && method == 'POST') {
      syncplayCreate.add(_body(request));
      _syncVersion = 0;
      return _json(200, {'room': _syncRoom(), 'host_key': syncHostKey});
    }
    final match = RegExp(
      r'^/api/v1/syncplay/rooms/([^/]+)(?:/(join|state|leave))?$',
    ).firstMatch(path);
    if (match != null) {
      final action = match.group(2);
      if (action == 'join' && method == 'POST') {
        final body = _body(request);
        syncplayJoin.add({...body, 'room_id': match.group(1)});
        if (syncplayJoinStatus != 200) {
          return _json(syncplayJoinStatus, {
            'error': 'Комната не найдена или истекла',
          });
        }
        _syncVersion = 2;
        return _json(200, {
          'member_id': 'member-1',
          'room': _syncRoom(version: 2, members: 1),
        });
      }
      if (action == 'state' && method == 'POST') {
        final body = _body(request);
        syncplayState.add(body);
        _syncVersion++;
        return _json(
          200,
          _syncRoom(
            version: _syncVersion,
            state: <String, dynamic>{
              'media_title': body['media_title'],
              'media_url': body['media_url'],
              'position_ms': body['position_ms'],
              'is_playing': body['is_playing'],
              'rate': body['rate'],
              'action': body['action'],
              'updated_at_ms': DateTime.now().millisecondsSinceEpoch,
            },
          ),
        );
      }
      if (action == 'leave' && method == 'POST') {
        syncplayLeave.add(_body(request));
        return _json(200, {'left': true});
      }
      if (action == null && method == 'GET') {
        return _json(200, _syncRoom());
      }
      if (action == null && method == 'DELETE') {
        syncplayDelete.add(_body(request));
        return _json(200, {'deleted': true});
      }
    }
    return _json(404, {'error': 'Не найдено: $path'});
  }
}

Future<
  ({
    PlayerController controller,
    _RecordingBackend backend,
    LocalizationController hub,
    MemoryPlaybackPreferencesStore prefsStore,
    _Wave3Hub mock,
  })
>
_makeController({
  _Wave3Hub? mock,
  _RecordingBackend? backend,
  PlaybackPreferences prefs = const PlaybackPreferences(
    scrobblingEnabled: false,
  ),
  ScrobbleSender? scrobbleSender,
  ScrobbleStatusProvider? scrobbleStatusProvider,
  MediaCard card = _movieCard,
  List<PlayableSource> sources = const [_source, _source2],
  String profileType = 'standard',
  int season = 0,
  int episode = 0,
  DateTime Function()? clock,
  bool open = true,
}) async {
  final hubMock = mock ?? _Wave3Hub();
  final client = MockClient(hubMock.handle);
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
  final recording = backend ?? _RecordingBackend();
  final prefsStore = MemoryPlaybackPreferencesStore(prefs);
  final controller = PlayerController(
    api: OmniHubClient(client: client),
    localizationApi: LocalizationApi(client: client),
    hub: hub,
    backendFactory: () => recording,
    voiceBackendFactory: FakeBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: prefsStore,
    deviceClass: 'desktop',
    startupTimeout: Duration.zero,
    clock: clock,
    scrobbleSender: scrobbleSender,
    scrobbleStatusProvider: scrobbleStatusProvider,
  );
  if (open) {
    await controller.open(
      PlaybackRequest(
        card: card,
        sources: sources,
        season: season,
        episode: episode,
        profileType: profileType,
        autoLocalize: false,
      ),
    );
  }
  return (
    controller: controller,
    backend: recording,
    hub: hub,
    prefsStore: prefsStore,
    mock: hubMock,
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

Future<void> _settle([Duration delay = const Duration(milliseconds: 30)]) =>
    Future<void>.delayed(delay);

Future<void> _pumpPlayer(
  WidgetTester tester,
  PlayerController controller, {
  SyncPlaySession Function()? syncPlaySessionFactory,
}) async {
  tester.view.physicalSize = const Size(1280, 720);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: PlayerScreen(
        controller: controller,
        pipPlatform: const UnsupportedPipPlatform(),
        systemBrightness: const NoopSystemBrightness(),
        syncPlaySessionFactory: syncPlaySessionFactory,
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 50));
}

Future<void> _tapKey(WidgetTester tester, Key key) async {
  final finder = find.byKey(key);
  await tester.ensureVisible(finder);
  await tester.pump();
  await tester.tap(finder);
}

Future<void> _pumpUntil(
  WidgetTester tester,
  bool Function() condition, {
  int attempts = 80,
  Duration step = const Duration(milliseconds: 20),
}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await tester.pump(step);
  }
  fail('Условие не выполнилось за отведённое время');
}

Future<void> _disposePlayer(WidgetTester tester, _Wave3Hub mock) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump(const Duration(milliseconds: 20));
  mock.syncplayLeave.clear();
  mock.syncplayDelete.clear();
}

void main() {
  test(
    'delay setters clamp, persist and push to backend; reset zeroes both',
    () async {
      final env = await _makeController();
      expect(env.backend.audioDelayCalls.last, 0);
      expect(env.backend.subtitleDelayCalls.last, 0);
      expect(env.backend.presentationCalls.last, (10.0, 1.0));

      var notifications = 0;
      env.controller.addListener(() => notifications++);

      await env.controller.setAudioDelay(150);
      expect(env.controller.audioDelayMs, 150);
      expect(env.controller.playbackPreferences.audioDelayMs, 150);
      expect(env.prefsStore.value.audioDelayMs, 150);
      expect(env.backend.audioDelayCalls.last, 150);
      expect(notifications, greaterThan(0));

      notifications = 0;
      await env.controller.setAudioDelay(99999);
      expect(env.controller.audioDelayMs, 5000);
      expect(env.prefsStore.value.audioDelayMs, 5000);
      expect(env.backend.audioDelayCalls.last, 5000);
      expect(notifications, greaterThan(0));

      await env.controller.setSubtitleDelay(-99999);
      expect(env.controller.subtitleDelayMs, -5000);
      expect(env.prefsStore.value.subtitleDelayMs, -5000);
      expect(env.backend.subtitleDelayCalls.last, -5000);

      await env.controller.setAudioDelay(-160);
      expect(env.controller.audioDelayMs, -160);
      expect(env.backend.audioDelayCalls.last, -160);

      await env.controller.resetDelays();
      expect(env.controller.audioDelayMs, 0);
      expect(env.controller.subtitleDelayMs, 0);
      expect(env.prefsStore.value.audioDelayMs, 0);
      expect(env.prefsStore.value.subtitleDelayMs, 0);
      expect(env.backend.audioDelayCalls.last, 0);
      expect(env.backend.subtitleDelayCalls.last, 0);

      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test(
    'persisted delays and subtitle presentation are applied on open (clamped)',
    () async {
      final env = await _makeController(
        prefs: const PlaybackPreferences(
          scrobblingEnabled: false,
          audioDelayMs: 250,
          subtitleDelayMs: -150,
          subtitlePosition: 25,
          subtitleOutline: 3,
        ),
      );
      expect(env.controller.audioDelayMs, 250);
      expect(env.controller.subtitleDelayMs, -150);
      expect(env.backend.audioDelayCalls.last, 250);
      expect(env.backend.subtitleDelayCalls.last, -150);
      expect(env.backend.presentationCalls.length, greaterThanOrEqualTo(2));
      expect(env.backend.presentationCalls.last, (25.0, 3.0));
      env.controller.dispose();
      env.hub.dispose();

      final clamped = await _makeController(
        prefs: const PlaybackPreferences(
          scrobblingEnabled: false,
          subtitlePosition: 99,
          subtitleOutline: 9,
        ),
      );
      expect(clamped.backend.presentationCalls.last, (50.0, 4.0));
      clamped.controller.dispose();
      clamped.hub.dispose();
    },
  );

  test(
    'scrobble start, debounced pause and stop on dispose (provider once)',
    () async {
      var now = DateTime(2026, 1, 1, 12);
      var statusCalls = 0;
      final requests = <ScrobbleRequest>[];
      final env = await _makeController(
        prefs: const PlaybackPreferences(scrobblingEnabled: true),
        clock: () => now,
        scrobbleStatusProvider: () async {
          statusCalls++;
          return const ScrobbleStatus(
            enabled: true,
            providers: [
              ScrobbleProviderStatus(id: 'trakt', configured: true),
              ScrobbleProviderStatus(id: 'shikimori', configured: true),
            ],
          );
        },
        scrobbleSender: (request) async {
          requests.add(request);
          return ScrobbleResult(provider: request.provider, sent: true);
        },
      );

      // Below the 2s threshold nothing is reported yet.
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 1),
        duration: const Duration(seconds: 120),
      );
      await _settle();
      expect(requests, isEmpty);
      expect(statusCalls, 0);

      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 5),
        duration: const Duration(seconds: 120),
      );
      await _waitFor(() => requests.length == 1);
      expect(statusCalls, 1);
      final start = requests.single;
      expect(start.provider, 'trakt');
      expect(start.action, 'start');
      expect(start.mediaType, 'movie');
      expect(start.title, 'Матрица');
      expect(start.year, 1999);
      expect(start.imdbId, 'tt0133093');
      expect(start.tmdbId, 603);
      expect(start.season, 0);
      expect(start.episode, 0);
      expect(start.progress, closeTo(4.17, 0.01));
      expect(start.duration, 120);

      // Pause is reported once; a second pause within 5s is debounced.
      await env.controller.pause();
      await _waitFor(() => requests.length == 2);
      expect(requests.last.action, 'pause');
      expect(requests.last.progress, closeTo(4.17, 0.01));

      now = now.add(const Duration(seconds: 1));
      await env.controller.play();
      await env.controller.pause();
      await _settle();
      expect(requests.length, 2);

      now = now.add(const Duration(seconds: 5));
      await env.controller.play();
      await env.controller.pause();
      await _waitFor(() => requests.length == 3);
      expect(requests.last.action, 'pause');

      // Stop on dispose uses the latest progress.
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 30),
        duration: const Duration(seconds: 120),
      );
      env.controller.dispose();
      await _waitFor(() => requests.length == 4);
      expect(requests.last.action, 'stop');
      expect(requests.last.progress, closeTo(25.0, 0.01));
      expect(requests.last.duration, 120);
      expect(statusCalls, 1);
      env.hub.dispose();
    },
  );

  test(
    'scrobble stop on completion is sent once and not repeated on dispose',
    () async {
      final requests = <ScrobbleRequest>[];
      final env = await _makeController(
        prefs: const PlaybackPreferences(scrobblingEnabled: true),
        scrobbleStatusProvider: () async => const ScrobbleStatus(
          enabled: true,
          providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
        ),
        scrobbleSender: (request) async {
          requests.add(request);
          return ScrobbleResult(provider: request.provider, sent: true);
        },
      );
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 100),
      );
      await _waitFor(() => requests.length == 1);
      expect(requests.single.action, 'start');

      env.backend.emit(
        playing: false,
        completed: true,
        position: const Duration(seconds: 95),
        duration: const Duration(seconds: 100),
      );
      await _waitFor(() => requests.length == 2);
      expect(requests.last.action, 'stop');
      expect(requests.last.progress, closeTo(95.0, 0.01));

      env.controller.dispose();
      await _settle();
      expect(requests.length, 2);
      env.hub.dispose();
    },
  );

  test('scrobble stop on source switch and opening new media', () async {
    final requests = <ScrobbleRequest>[];
    final env = await _makeController(
      prefs: const PlaybackPreferences(scrobblingEnabled: true),
      scrobbleStatusProvider: () async => const ScrobbleStatus(
        enabled: true,
        providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
      ),
      scrobbleSender: (request) async {
        requests.add(request);
        return ScrobbleResult(provider: request.provider, sent: true);
      },
    );
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );
    await _waitFor(() => requests.length == 1);
    expect(requests.single.action, 'start');

    await env.controller.switchSource(1);
    await _waitFor(
      () =>
          requests.any((request) => request.action == 'stop') &&
          requests.any(
            (request) =>
                request.action == 'start' &&
                !identical(request, requests.first),
          ),
    );
    expect(env.backend.openedUrls.last, 'https://cdn.example/matrix-720.m3u8');
    final switchStop = requests.firstWhere(
      (request) => request.action == 'stop',
    );
    expect(switchStop.progress, closeTo(25.0, 0.01));
    expect(switchStop.title, 'Матрица');
    final startCountAfterSwitch = requests
        .where((request) => request.action == 'start')
        .length;
    expect(startCountAfterSwitch, 2);
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );

    await env.controller.open(
      const PlaybackRequest(
        card: MediaCard(
          id: 'yts:2',
          mediaType: 'movie',
          category: 'movies',
          title: 'Другой фильм',
          imdbId: 'tt0000002',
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
    await _waitFor(
      () => requests.any(
        (request) => request.action == 'stop' && request.title == 'Матрица',
      ),
    );
    final openStop = requests.lastWhere(
      (request) => request.action == 'stop' && request.title == 'Матрица',
    );
    expect(openStop.progress, closeTo(25.0, 0.01));

    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 8),
      duration: const Duration(seconds: 100),
    );
    await _waitFor(
      () => requests.any(
        (request) =>
            request.action == 'start' && request.title == 'Другой фильм',
      ),
    );

    env.controller.dispose();
    await _settle();
    env.hub.dispose();
  });

  test(
    'scrobble eligibility: disabled, kids, trailer, no ids and no provider',
    () async {
      Future<({int statusCalls, List<ScrobbleRequest> requests})> probe({
        PlaybackPreferences prefs = const PlaybackPreferences(
          scrobblingEnabled: true,
        ),
        String profileType = 'standard',
        MediaCard card = _movieCard,
        ScrobbleStatus status = const ScrobbleStatus(
          enabled: true,
          providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
        ),
        bool throwStatus = false,
      }) async {
        var calls = 0;
        final sent = <ScrobbleRequest>[];
        final env = await _makeController(
          prefs: prefs,
          profileType: profileType,
          card: card,
          scrobbleStatusProvider: () async {
            calls++;
            if (throwStatus) throw StateError('status failed');
            return status;
          },
          scrobbleSender: (request) async {
            sent.add(request);
            return ScrobbleResult(provider: request.provider, sent: true);
          },
        );
        env.backend.emit(
          playing: true,
          position: const Duration(seconds: 5),
          duration: const Duration(seconds: 100),
        );
        await _settle();
        env.controller.dispose();
        await _settle();
        env.hub.dispose();
        return (statusCalls: calls, requests: sent);
      }

      var result = await probe(
        prefs: const PlaybackPreferences(scrobblingEnabled: false),
      );
      expect(result.statusCalls, 0);
      expect(result.requests, isEmpty);

      result = await probe(profileType: 'kids');
      expect(result.statusCalls, 0);
      expect(result.requests, isEmpty);

      result = await probe(
        card: const MediaCard(
          id: 'trailer:abc',
          mediaType: 'movie',
          category: 'trailers',
          title: 'Трейлер',
          imdbId: 'tt0133093',
        ),
      );
      expect(result.statusCalls, 0);
      expect(result.requests, isEmpty);

      result = await probe(
        card: const MediaCard(
          id: 'local:1',
          mediaType: 'movie',
          category: 'movies',
          title: 'Без идентификаторов',
        ),
      );
      expect(result.statusCalls, 0);
      expect(result.requests, isEmpty);

      // Shikimori metadata cards have no IMDb/TMDB id but carry
      // `shikimori:<id>` and are scrobbled as episodes via Shikimori.
      result = await probe(
        card: const MediaCard(
          id: 'shikimori:16498',
          mediaType: 'dorama',
          category: 'doramas',
          title: 'Атака титанов',
        ),
        status: const ScrobbleStatus(
          enabled: true,
          providers: [
            ScrobbleProviderStatus(id: 'trakt', configured: false),
            ScrobbleProviderStatus(id: 'shikimori', configured: true),
          ],
        ),
      );
      expect(result.statusCalls, 1);
      expect(result.requests, isNotEmpty);
      expect(result.requests.first.provider, 'shikimori');
      expect(result.requests.first.shikimoriId, 16498);
      expect(result.requests.first.mediaType, 'episode');
      expect(result.requests.first.action, 'start');

      result = await probe(
        status: const ScrobbleStatus(
          enabled: true,
          providers: [
            ScrobbleProviderStatus(id: 'trakt', configured: false),
            ScrobbleProviderStatus(id: 'shikimori', configured: false),
          ],
        ),
      );
      expect(result.statusCalls, 1);
      expect(result.requests, isEmpty);

      result = await probe(
        status: const ScrobbleStatus(
          enabled: false,
          providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
        ),
      );
      expect(result.statusCalls, 1);
      expect(result.requests, isEmpty);

      // Shikimori fallback when Trakt is not configured.
      result = await probe(
        status: const ScrobbleStatus(
          enabled: true,
          providers: [
            ScrobbleProviderStatus(id: 'trakt', configured: false),
            ScrobbleProviderStatus(id: 'shikimori', configured: true),
          ],
        ),
      );
      expect(result.statusCalls, 1);
      expect(result.requests, isNotEmpty);
      expect(result.requests.first.provider, 'shikimori');
      expect(result.requests.first.action, 'start');

      // Failing status provider is swallowed.
      result = await probe(throwStatus: true);
      expect(result.statusCalls, 1);
      expect(result.requests, isEmpty);
    },
  );

  test(
    'scrobble sender errors are swallowed and episodes use episode type',
    () async {
      var statusCalls = 0;
      final env = await _makeController(
        prefs: const PlaybackPreferences(scrobblingEnabled: true),
        card: _seriesCard,
        season: 1,
        episode: 2,
        scrobbleStatusProvider: () async {
          statusCalls++;
          return const ScrobbleStatus(
            enabled: true,
            providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
          );
        },
        scrobbleSender: (request) async => throw StateError('network down'),
      );
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 100),
      );
      await _settle();
      expect(statusCalls, 1);
      expect(env.controller.playing, isTrue);
      await env.controller.setVolume(55);
      expect(env.controller.volume, 55);
      env.controller.dispose();
      await _settle();
      env.hub.dispose();

      final requests = <ScrobbleRequest>[];
      final ep = await _makeController(
        prefs: const PlaybackPreferences(scrobblingEnabled: true),
        card: _seriesCard,
        season: 1,
        episode: 2,
        scrobbleStatusProvider: () async => const ScrobbleStatus(
          enabled: true,
          providers: [ScrobbleProviderStatus(id: 'trakt', configured: true)],
        ),
        scrobbleSender: (request) async {
          requests.add(request);
          return ScrobbleResult(provider: request.provider, sent: true);
        },
      );
      ep.backend.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 100),
      );
      await _waitFor(() => requests.length == 1);
      expect(requests.single.mediaType, 'episode');
      expect(requests.single.season, 1);
      expect(requests.single.episode, 2);
      expect(requests.single.progress, closeTo(10.0, 0.01));
      ep.controller.dispose();
      await _settle();
      ep.hub.dispose();
    },
  );

  testWidgets('player delay sheet updates values via controller', (
    tester,
  ) async {
    final env = await _makeController();
    env.backend.emit(
      playing: false,
      position: const Duration(seconds: 20),
      duration: const Duration(minutes: 10),
    );
    await _pumpPlayer(tester, env.controller);
    expect(find.byKey(const ValueKey('player-delay-button')), findsOneWidget);
    expect(find.byTooltip('Задержка звука и субтитров'), findsOneWidget);

    await _tapKey(tester, const ValueKey('player-delay-button'));
    await tester.pumpAndSettle();
    expect(find.text('Задержка звука и субтитров'), findsOneWidget);

    Text valueText(String key) =>
        tester.widget<Text>(find.byKey(ValueKey(key)));
    expect(valueText('player-delay-audio-value').data, '+0 мс');
    expect(valueText('player-delay-sub-value').data, '+0 мс');

    await tester.tap(find.byKey(const ValueKey('player-delay-audio-plus')));
    await tester.pump();
    expect(env.controller.audioDelayMs, 50);
    expect(env.backend.audioDelayCalls.last, 50);
    expect(valueText('player-delay-audio-value').data, '+50 мс');

    await tester.tap(find.byKey(const ValueKey('player-delay-audio-minus')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('player-delay-audio-minus')));
    await tester.pump();
    expect(env.controller.audioDelayMs, -50);
    expect(env.backend.audioDelayCalls.last, -50);
    expect(valueText('player-delay-audio-value').data, '−50 мс');

    await tester.tap(find.byKey(const ValueKey('player-delay-sub-minus')));
    await tester.pump();
    expect(env.controller.subtitleDelayMs, -50);
    expect(env.backend.subtitleDelayCalls.last, -50);
    expect(valueText('player-delay-sub-value').data, '−50 мс');

    await tester.tap(find.byKey(const ValueKey('player-delay-reset')));
    await tester.pump();
    expect(env.controller.audioDelayMs, 0);
    expect(env.controller.subtitleDelayMs, 0);
    expect(valueText('player-delay-audio-value').data, '+0 мс');
    expect(valueText('player-delay-sub-value').data, '+0 мс');

    await _disposePlayer(tester, env.mock);
    env.hub.dispose();
  });

  testWidgets('syncplay sheet creates a room, hides host key and leaves', (
    tester,
  ) async {
    final mock = _Wave3Hub();
    final env = await _makeController(mock: mock);
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );
    await _pumpPlayer(tester, env.controller);
    expect(
      find.byKey(const ValueKey('player-syncplay-button')),
      findsOneWidget,
    );
    expect(find.byTooltip('Совместный просмотр (SyncPlay)'), findsOneWidget);

    await _tapKey(tester, const ValueKey('player-syncplay-button'));
    await tester.pumpAndSettle();
    expect(find.text('Совместный просмотр'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('syncplay-create-button')));
    await _pumpUntil(
      tester,
      () => find
          .byKey(const ValueKey('syncplay-room-code'))
          .evaluate()
          .isNotEmpty,
    );
    final code = tester.widget<SelectableText>(
      find.byKey(const ValueKey('syncplay-room-code')),
    );
    expect(code.data, 'ABC123');
    expect(find.text('Вы ведущий'), findsOneWidget);
    expect(find.textContaining('Участники: 0'), findsOneWidget);
    expect(find.textContaining('secret-host-key'), findsNothing);
    await _pumpUntil(tester, () => mock.syncplayState.isNotEmpty);
    expect(mock.syncplayCreate.single['host_name'], '');
    expect(mock.syncplayState, isNotEmpty);
    expect(mock.syncplayState.first['host_key'], 'secret-host-key-xyz');
    expect(mock.syncplayState.first['action'], 'media');

    await tester.tap(find.byKey(const ValueKey('syncplay-leave-button')));
    await _pumpUntil(
      tester,
      () => find
          .byKey(const ValueKey('syncplay-create-button'))
          .evaluate()
          .isNotEmpty,
    );
    expect(find.text('Создать комнату'), findsOneWidget);
    expect(mock.syncplayDelete, hasLength(1));
    expect(mock.syncplayDelete.single['host_key'], 'secret-host-key-xyz');

    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
    await _disposePlayer(tester, mock);
    env.hub.dispose();
  });

  testWidgets(
    'syncplay sheet joins a room via injected session factory and handles errors',
    (tester) async {
      final mock = _Wave3Hub();
      final env = await _makeController(mock: mock);
      env.backend.emit(
        playing: true,
        position: const Duration(seconds: 30),
        duration: const Duration(seconds: 120),
      );
      var factoryCalls = 0;
      SyncPlaySession factory() {
        factoryCalls++;
        return SyncPlaySession(
          api: env.controller.api,
          settings: () => env.controller.hub.settings,
          controller: () => env.controller,
          pollInterval: const Duration(hours: 1),
          broadcastInterval: const Duration(hours: 1),
        );
      }

      await _pumpPlayer(
        tester,
        env.controller,
        syncPlaySessionFactory: factory,
      );
      await _tapKey(tester, const ValueKey('player-syncplay-button'));
      await tester.pumpAndSettle();

      // Invalid code is rejected locally with a Russian error.
      await tester.enterText(
        find.byKey(const ValueKey('syncplay-room-field')),
        'ab',
      );
      await tester.tap(find.byKey(const ValueKey('syncplay-join-button')));
      await tester.pump();
      expect(find.byKey(const ValueKey('syncplay-error')), findsOneWidget);
      expect(find.text('Неверный код комнаты'), findsOneWidget);
      expect(mock.syncplayJoin, isEmpty);

      // 404 maps to "Комната не найдена или истекла".
      mock.syncplayJoinStatus = 404;
      await tester.enterText(
        find.byKey(const ValueKey('syncplay-room-field')),
        'ZZZZZZ',
      );
      await tester.tap(find.byKey(const ValueKey('syncplay-join-button')));
      await _pumpUntil(
        tester,
        () => find.text('Комната не найдена или истекла').evaluate().isNotEmpty,
      );
      expect(mock.syncplayJoin, hasLength(1));
      expect(mock.syncplayJoin.single['room_id'], 'ZZZZZZ');

      // Successful join shows participant status and room code.
      mock.syncplayJoinStatus = 200;
      await tester.enterText(
        find.byKey(const ValueKey('syncplay-room-field')),
        'abc123',
      );
      await tester.tap(find.byKey(const ValueKey('syncplay-join-button')));
      await _pumpUntil(
        tester,
        () => find
            .byKey(const ValueKey('syncplay-room-code'))
            .evaluate()
            .isNotEmpty,
      );
      expect(factoryCalls, 1);
      expect(mock.syncplayJoin, hasLength(2));
      expect(mock.syncplayJoin.last['room_id'], 'ABC123');
      expect(find.text('Участник'), findsOneWidget);
      final code = tester.widget<SelectableText>(
        find.byKey(const ValueKey('syncplay-room-code')),
      );
      expect(code.data, 'ABC123');
      expect(find.textContaining('Участники: 1'), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey('syncplay-leave-button')));
      await _pumpUntil(
        tester,
        () => find
            .byKey(const ValueKey('syncplay-create-button'))
            .evaluate()
            .isNotEmpty,
      );
      expect(mock.syncplayLeave, hasLength(1));
      expect(mock.syncplayLeave.single['member_id'], 'member-1');

      await tester.tapAt(const Offset(10, 10));
      await tester.pumpAndSettle();
      await _disposePlayer(tester, mock);
      env.hub.dispose();
    },
  );

  testWidgets('trailer mode hides RU-localization and skip markers controls', (
    tester,
  ) async {
    final env = await _makeController(
      card: const MediaCard(
        id: 'trailer:abc',
        mediaType: 'movie',
        category: 'trailers',
        title: 'Трейлер фильма',
      ),
    );
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 60),
    );
    await _pumpPlayer(tester, env.controller);
    expect(find.text('Трейлер фильма'), findsOneWidget);
    expect(find.text('Источники'), findsOneWidget);
    expect(find.text('Дорожки'), findsOneWidget);
    expect(find.text('RU-локализация'), findsNothing);
    expect(find.text('Метки'), findsNothing);
    expect(find.byKey(const ValueKey('player-delay-button')), findsOneWidget);
    expect(
      find.byKey(const ValueKey('player-syncplay-button')),
      findsOneWidget,
    );
    await _disposePlayer(tester, env.mock);
    env.hub.dispose();
  });
}
