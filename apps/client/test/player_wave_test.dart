import 'dart:convert';
import 'dart:io';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/display_mode.dart';
import 'package:omnicinema/features/player/mpv_fps.dart';
import 'package:omnicinema/features/player/pip_platform.dart';
import 'package:omnicinema/features/player/playback_backend.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/player/system_brightness.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _movieCard = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
);

const _seriesCard = MediaCard(
  id: 'series:1',
  mediaType: 'series',
  category: 'series',
  title: 'Тестовый сериал',
  imdbId: 'tt1234567',
);

PlayableSource _source(
  String id,
  String url, {
  String provider = 'kodik',
  String title = 'Поток',
  String quality = '1080p',
}) {
  return PlayableSource(
    sourceId: id,
    providerName: provider,
    sourceType: 'hls',
    title: title,
    quality: quality,
    playUrl: url,
  );
}

PlaybackRequest _request({
  MediaCard card = _movieCard,
  List<PlayableSource>? sources,
  int season = 0,
  int episode = 0,
  bool autoLocalize = false,
  String localFilePath = '',
}) {
  return PlaybackRequest(
    card: card,
    sources: sources ?? [_source('kodik:1', 'https://cdn.example/matrix.m3u8')],
    season: season,
    episode: episode,
    autoLocalize: autoLocalize,
    localFilePath: localFilePath,
  );
}

Map<String, dynamic> _resolveSourceJson(int episode) => {
  'source_id': 'kodik:s1e$episode',
  'provider_name': 'kodik',
  'source_type': 'hls',
  'title': 'Серия $episode',
  'quality': '1080p',
  'play_url': 'https://cdn.example/s1e$episode.m3u8',
};

class _Clock {
  DateTime value = DateTime(2026, 1, 1, 12);
  DateTime call() => value;
  void advance(Duration delta) => value = value.add(delta);
}

class _WaveHub {
  Map<String, dynamic>? markersResponse;
  List<Map<String, dynamic>> Function(Map<String, dynamic> body)?
  resolveHandler;
  List<Map<String, dynamic>> resolveItems = const [];
  final List<Map<String, dynamic>> resolveRequests = [];
  int markerCalls = 0;

  late final MockClient client = MockClient((request) async {
    final path = request.url.path;
    final headers = {'content-type': 'application/json; charset=utf-8'};
    if (path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        }),
        200,
        headers: headers,
      );
    }
    if (path == '/api/v1/health') {
      return http.Response(
        jsonEncode({
          'providers': [
            {'name': 'torrserver', 'status': 'ok'},
          ],
        }),
        200,
        headers: headers,
      );
    }
    if (path == '/api/v1/intro/markers') {
      markerCalls++;
      return http.Response(
        jsonEncode(
          markersResponse ?? {'enabled': false, 'intro': [], 'credits': []},
        ),
        200,
        headers: headers,
      );
    }
    if (path == '/api/v1/streams/resolve') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      resolveRequests.add(body);
      final items = resolveHandler?.call(body) ?? resolveItems;
      return http.Response(jsonEncode(items), 200, headers: headers);
    }
    if (path == '/api/v1/torrents/stop') {
      return http.Response(
        jsonEncode({'stopped': true}),
        200,
        headers: headers,
      );
    }
    return http.Response(
      jsonEncode({'error': 'Не найдено: $path'}),
      404,
      headers: headers,
    );
  });
}

class _WaveBackend extends PlaybackBackend {
  PlaybackSnapshot _snapshot = const PlaybackSnapshot();
  final List<String> openedUrls = [];
  final List<Duration?> openedPositions = [];
  final List<bool> passthroughCalls = [];
  final List<double> volumes = [];
  final List<double> rates = [];
  final List<String> selectedAudio = [];
  final List<String> selectedSubtitles = [];
  final List<Duration> seekPositions = [];
  final Map<String, String> externalSubtitles = {};
  final Set<String> hangUrls = {};
  final Set<String> failUrls = {};
  int playCalls = 0;
  int pauseCalls = 0;
  bool closed = false;

  @override
  PlaybackSnapshot get snapshot => _snapshot;

  @override
  Widget buildVideoSurface(BuildContext context) => const SizedBox.shrink();

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    if (failUrls.contains(url)) {
      throw StateError('Не удалось открыть $url');
    }
    openedUrls.add(url);
    openedPositions.add(startPosition);
    if (hangUrls.contains(url)) {
      _snapshot = PlaybackSnapshot(
        ready: false,
        position: Duration.zero,
        volume: _snapshot.volume,
        rate: _snapshot.rate,
      );
      notifyListeners();
      return;
    }
    _snapshot = PlaybackSnapshot(
      ready: true,
      playing: autoPlay,
      position: startPosition ?? Duration.zero,
      volume: _snapshot.volume,
      rate: _snapshot.rate,
    );
    notifyListeners();
  }

  void emit({
    Duration? position,
    Duration? duration,
    bool? playing,
    bool? buffering,
    bool? completed,
    double? volume,
    double? rate,
    double? videoFps,
    String? error,
    List<PlaybackChapter>? chapters,
  }) {
    _snapshot = _snapshot.copyWith(
      position: position,
      duration: duration,
      playing: playing,
      buffering: buffering,
      completed: completed,
      volume: volume,
      rate: rate,
      videoFps: videoFps,
      error: error,
      chapters: chapters,
    );
    notifyListeners();
  }

  @override
  Future<void> play() async {
    playCalls++;
    emit(playing: true);
  }

  @override
  Future<void> pause() async {
    pauseCalls++;
    emit(playing: false);
  }

  @override
  Future<void> seek(Duration position) async {
    seekPositions.add(position);
    emit(position: position);
  }

  @override
  Future<void> setVolume(double volume) async {
    volumes.add(volume);
    emit(volume: volume);
  }

  @override
  Future<void> setRate(double rate) async {
    rates.add(rate);
    emit(rate: rate);
  }

  @override
  Future<void> selectAudioTrack(String id) async {
    selectedAudio.add(id);
  }

  @override
  Future<void> selectSubtitleTrack(String id) async {
    selectedSubtitles.add(id);
  }

  @override
  Future<void> loadSubtitleData(
    String data, {
    required String id,
    String title = '',
    String language = '',
    bool select = true,
  }) async {
    externalSubtitles[id] = data;
    if (select) selectedSubtitles.add(id);
  }

  @override
  Future<void> setAudioPassthrough(bool enabled) async {
    passthroughCalls.add(enabled);
  }

  @override
  Future<void> close() async {
    closed = true;
  }
}

class _RecordingDisplayMode implements DisplayModeService {
  final List<double> setCalls = [];
  int clearCalls = 0;
  bool result = true;

  @override
  Future<bool> setPreferredDisplayMode(double refreshRate) async {
    setCalls.add(refreshRate);
    return result;
  }

  @override
  Future<void> clearPreferredDisplayMode() async {
    clearCalls++;
  }
}

class _WaveEnv {
  _WaveEnv({
    required this.mock,
    required this.hub,
    required this.backend,
    required this.display,
    required this.clock,
    required this.prefsStore,
    required this.controller,
    required this.db,
    required this.repo,
  });

  final _WaveHub mock;
  final LocalizationController hub;
  final _WaveBackend backend;
  final _RecordingDisplayMode display;

  _WaveBackend get primary => backend;
  final _Clock clock;
  final MemoryPlaybackPreferencesStore prefsStore;
  final PlayerController controller;
  final AppDatabase? db;
  final LibraryRepository? repo;

  Future<void> dispose() async {
    controller.dispose();
    hub.dispose();
    final database = db;
    if (database != null) {
      await database.close();
    }
  }
}

Future<_WaveEnv> _setUpEnv({
  _WaveHub? hub,
  PlaybackPreferences preferences = const PlaybackPreferences(),
  bool withLibrary = true,
  LibraryRepository? repo,
  Duration startupTimeout = const Duration(seconds: 12),
  Duration watchTickInterval = const Duration(seconds: 1),
  _Clock? clock,
}) async {
  final mock = hub ?? _WaveHub();
  AppDatabase? db;
  var library = repo;
  if (library == null && withLibrary) {
    db = openMemoryDatabase();
    library = LibraryRepository(db);
  }
  final locHub = LocalizationController(
    api: LocalizationApi(client: mock.client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.off,
      ),
    ),
  );
  await locHub.init();
  final backend = _WaveBackend();
  final display = _RecordingDisplayMode();
  final effectiveClock = clock ?? _Clock();
  final prefsStore = MemoryPlaybackPreferencesStore(preferences);
  final controller = PlayerController(
    api: OmniHubClient(client: mock.client),
    localizationApi: LocalizationApi(client: mock.client),
    hub: locHub,
    library: library,
    backendFactory: () => backend,
    voiceBackendFactory: _WaveBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: prefsStore,
    startupTimeout: startupTimeout,
    watchTickInterval: watchTickInterval,
    clock: effectiveClock.call,
    displayMode: display,
  );
  return _WaveEnv(
    mock: mock,
    hub: locHub,
    backend: backend,
    display: display,
    clock: effectiveClock,
    prefsStore: prefsStore,
    controller: controller,
    db: db,
    repo: library,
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
}

Future<void> _pumpUntil(
  WidgetTester tester,
  bool Function() condition, {
  int attempts = 60,
  Duration step = const Duration(milliseconds: 20),
}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await tester.pump(step);
  }
}

Future<void> _pumpPlayer(
  WidgetTester tester,
  PlayerController controller,
) async {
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
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 50));
}

Future<void> _tearDownPlayer(WidgetTester tester, _WaveEnv env) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump(const Duration(milliseconds: 20));
  await env.dispose();
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test(
    'PlaybackPreferences defaults and persistence include new fields',
    () async {
      const defaults = PlaybackPreferences();
      expect(defaults.stillWatchingEnabled, isTrue);
      expect(defaults.stillWatchingMinutes, 120);
      expect(defaults.stillWatchingEpisodes, 2);
      expect(defaults.afrEnabled, isFalse);
      expect(defaults.audioPassthrough, isFalse);

      // Backwards-compatible constructor keeps defaults for old call sites.
      const legacy = PlaybackPreferences(
        preferredStudio: 'Дубляж',
        autoSkipIntro: true,
      );
      expect(legacy.stillWatchingEnabled, isTrue);
      expect(legacy.stillWatchingMinutes, 120);
      expect(legacy.stillWatchingEpisodes, 2);
      expect(legacy.afrEnabled, isFalse);
      expect(legacy.audioPassthrough, isFalse);

      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final store = SharedPlaybackPreferencesStore(preferences: prefs);
      expect(await store.load(), const PlaybackPreferences());

      const custom = PlaybackPreferences(
        preferredStudio: 'AniLibria',
        preferredQuality: '1080p',
        autoSkipIntro: true,
        stillWatchingEnabled: false,
        stillWatchingMinutes: 90,
        stillWatchingEpisodes: 3,
        afrEnabled: true,
        audioPassthrough: true,
      );
      await store.save(custom);
      expect(await store.load(), custom);

      final memory = MemoryPlaybackPreferencesStore();
      await memory.save(custom);
      expect(await memory.load(), custom);
    },
  );

  test('nearestStandardRefreshRate maps fps to standard refresh rates', () {
    expect(nearestStandardRefreshRate(23.976), 23.976);
    expect(nearestStandardRefreshRate(24), 24);
    expect(nearestStandardRefreshRate(25), 25);
    expect(nearestStandardRefreshRate(29.97), 30);
    expect(nearestStandardRefreshRate(30), 30);
    expect(nearestStandardRefreshRate(47.9), 48);
    expect(nearestStandardRefreshRate(50), 50);
    expect(nearestStandardRefreshRate(59.94), 60);
    expect(nearestStandardRefreshRate(60), 60);
    expect(nearestStandardRefreshRate(0), isNull);
    expect(nearestStandardRefreshRate(-24), isNull);
    expect(nearestStandardRefreshRate(double.nan), isNull);
    expect(nearestStandardRefreshRate(double.infinity), isNull);
  });

  test('parseMpvFpsValue parses mpv fps property strings safely', () {
    expect(parseMpvFpsValue('23.976'), closeTo(23.976, 1e-9));
    expect(parseMpvFpsValue(' 60.000\n'), 60);
    expect(parseMpvFpsValue(''), 0);
    expect(parseMpvFpsValue('garbage'), 0);
    expect(parseMpvFpsValue('-24'), 0);
    expect(parseMpvFpsValue('0'), 0);
    expect(parseMpvFpsValue('nan'), 0);
  });

  test('PlaybackSnapshot carries videoFps through copyWith', () {
    const snap = PlaybackSnapshot();
    expect(snap.videoFps, 0);
    final withFps = snap.copyWith(videoFps: 23.976, playing: true);
    expect(withFps.videoFps, 23.976);
    expect(withFps.playing, isTrue);
    expect(
      withFps.copyWith(position: const Duration(seconds: 5)).videoFps,
      23.976,
    );
  });

  testWidgets(
    'MethodChannelDisplayMode forwards refresh rate and handles errors',
    (tester) async {
      const channel = MethodChannel('com.thodstein.omnicinema/display');
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      final calls = <MethodCall>[];
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      await tester.runAsync(() async {
        messenger.setMockMethodCallHandler(channel, (call) async {
          calls.add(call);
          if (call.method == 'setPreferredDisplayMode') return true;
          return null;
        });
        const service = MethodChannelDisplayMode();
        expect(await service.setPreferredDisplayMode(23.976), isTrue);
        expect(calls.last.method, 'setPreferredDisplayMode');
        expect((calls.last.arguments as Map)['refreshRate'], 23.976);
        await service.clearPreferredDisplayMode();
        expect(calls.last.method, 'clearPreferredDisplayMode');
        expect(await service.setPreferredDisplayMode(0), isFalse);
        expect(await service.setPreferredDisplayMode(double.nan), isFalse);

        messenger.setMockMethodCallHandler(channel, (call) async {
          throw PlatformException(code: 'ERR', message: 'boom');
        });
        expect(await service.setPreferredDisplayMode(24), isFalse);
        await service.clearPreferredDisplayMode();

        messenger.setMockMethodCallHandler(channel, (call) async {
          throw MissingPluginException('нет плагина');
        });
        expect(await service.setPreferredDisplayMode(24), isFalse);
        await service.clearPreferredDisplayMode();

        const noop = NoopDisplayMode();
        expect(await noop.setPreferredDisplayMode(24), isFalse);
        await noop.clearPreferredDisplayMode();
      });
    },
  );

  test(
    'local skip markers save, merge with provider markers and clear',
    () async {
      final hubMock = _WaveHub()
        ..markersResponse = {
          'enabled': true,
          'type': 'movie',
          'intro': [
            {'start_ms': 60000, 'end_ms': 90000},
            {'start_ms': 120000, 'end_ms': 130000},
          ],
          'credits': [
            {'start_ms': 300000, 'end_ms': null},
          ],
        };
      final env = await _setUpEnv(hub: hubMock);
      final req = _request();
      await env.controller.open(req);
      await _waitFor(() => env.controller.markers.intro.length == 2);
      expect(env.controller.markers.intro, hasLength(2));
      expect(env.controller.markers.credits, hasLength(1));
      expect(hubMock.markerCalls, 1);

      env.primary.emit(position: const Duration(seconds: 5));
      expect(await env.controller.saveIntroEndHere(), isFalse);
      expect(env.controller.notice, contains('Сначала отметьте начало интро'));

      env.primary.emit(position: const Duration(seconds: 65));
      expect(await env.controller.saveIntroStartHere(), isTrue);
      env.primary.emit(position: const Duration(seconds: 80));
      expect(await env.controller.saveIntroEndHere(), isTrue);
      env.primary.emit(position: const Duration(seconds: 290));
      expect(await env.controller.saveCreditsStartHere(), isTrue);

      expect(
        env.controller.localSkipMarkers.introStart,
        const Duration(seconds: 65),
      );
      expect(
        env.controller.localSkipMarkers.introEnd,
        const Duration(seconds: 80),
      );
      expect(
        env.controller.localSkipMarkers.creditsStart,
        const Duration(seconds: 290),
      );

      // Local intro replaces the overlapping provider segment, keeps disjoint.
      expect(env.controller.markers.intro, hasLength(2));
      expect(
        env.controller.markers.intro.first.start,
        const Duration(seconds: 65),
      );
      expect(
        env.controller.markers.intro.first.end,
        const Duration(seconds: 80),
      );
      expect(
        env.controller.markers.intro.last.start,
        const Duration(seconds: 120),
      );
      // Local credits override provider credits.
      expect(env.controller.markers.credits, hasLength(1));
      expect(
        env.controller.markers.credits.single.start,
        const Duration(seconds: 290),
      );

      env.primary.emit(position: const Duration(seconds: 70));
      expect(env.controller.activeIntro, isNotNull);
      expect(env.controller.activeCredits, isNull);
      env.primary.emit(position: const Duration(seconds: 295));
      expect(env.controller.activeCredits, isNotNull);

      final repo = env.repo!;
      final stored = await repo.getSetting(
        'standard',
        'skip_markers',
        'standard|yts:1|',
      );
      expect(stored, isNotNull);
      final decoded = jsonDecode(stored!) as Map<String, dynamic>;
      expect(decoded['intro_start_ms'], 65000);
      expect(decoded['intro_end_ms'], 80000);
      expect(decoded['credits_start_ms'], 290000);

      // Reload in a fresh controller with the same repository.
      final env2 = await _setUpEnv(hub: _WaveHub(), repo: repo);
      await env2.controller.open(req);
      expect(
        env2.controller.localSkipMarkers.introStart,
        const Duration(seconds: 65),
      );
      expect(
        env2.controller.markers.intro.first.start,
        const Duration(seconds: 65),
      );
      env2.primary.emit(position: const Duration(seconds: 70));
      expect(env2.controller.activeIntro, isNotNull);
      await env2.dispose();

      // Clear removes local markers and restores provider markers.
      expect(await env.controller.clearLocalSkipMarkers(), isTrue);
      expect(env.controller.localSkipMarkers.isEmpty, isTrue);
      expect(
        env.controller.markers.intro.any(
          (s) => s.start == const Duration(seconds: 60),
        ),
        isTrue,
      );
      expect(
        env.controller.markers.credits.single.start,
        const Duration(seconds: 300),
      );
      final cleared = await repo.getSetting(
        'standard',
        'skip_markers',
        'standard|yts:1|',
      );
      expect(cleared ?? '', isEmpty);
      await env.dispose();
    },
  );

  test('local skip markers work in memory when library is null', () async {
    final env = await _setUpEnv(withLibrary: false, hub: _WaveHub());
    final req = _request();
    await env.controller.open(req);
    env.primary.emit(position: const Duration(seconds: 12));
    expect(await env.controller.saveIntroStartHere(), isTrue);
    env.primary.emit(position: const Duration(seconds: 20));
    expect(await env.controller.saveIntroEndHere(), isTrue);
    expect(
      env.controller.markers.intro.single.start,
      const Duration(seconds: 12),
    );

    // Re-open the same request in the same session: in-memory markers survive.
    await env.controller.open(req);
    expect(
      env.controller.localSkipMarkers.introStart,
      const Duration(seconds: 12),
    );
    expect(
      env.controller.localSkipMarkers.introEnd,
      const Duration(seconds: 20),
    );
    expect(env.controller.markers.intro, hasLength(1));
    await env.dispose();
  });

  test('still watching pauses before auto-next after episode threshold and continues pending episode', () async {
    final mock = _WaveHub()
      ..resolveHandler = (body) {
        final episode = (body['episode'] as num?)?.toInt() ?? 2;
        return [_resolveSourceJson(episode)];
      };
    final env = await _setUpEnv(
      hub: mock,
      preferences: const PlaybackPreferences(
        stillWatchingEnabled: true,
        stillWatchingMinutes: 120,
        stillWatchingEpisodes: 2,
      ),
    );
    await env.controller.open(
      _request(
        card: _seriesCard,
        season: 1,
        episode: 1,
        sources: [_source('kodik:s1e1', 'https://cdn.example/s1e1.m3u8')],
      ),
    );
    expect(env.controller.sessionEpisodes, 1);
    env.primary.emit(
      playing: true,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 100),
    );

    await env.controller.playNextEpisode();
    expect(env.controller.request!.episode, 2);
    expect(env.controller.sessionEpisodes, 2);
    expect(env.primary.openedUrls.last, 'https://cdn.example/s1e2.m3u8');
    expect(env.controller.stillWatchingPromptVisible, isFalse);

    env.primary.emit(
      playing: true,
      position: const Duration(seconds: 95),
      duration: const Duration(seconds: 100),
    );
    await env.controller.playNextEpisode();
    expect(env.controller.stillWatchingPromptVisible, isTrue);
    expect(env.controller.stillWatchingPendingNextEpisode, isTrue);
    expect(env.controller.request!.episode, 2);
    expect(mock.resolveRequests, hasLength(1));
    expect(env.primary.snapshot.playing, isFalse);
    expect(env.controller.autoNextCountdown, -1);
    expect(env.controller.stillWatchingSummary, contains('2'));

    await env.controller.continueStillWatching();
    await _waitFor(() => env.controller.request!.episode == 3);
    expect(env.controller.stillWatchingPromptVisible, isFalse);
    expect(env.controller.stillWatchingPendingNextEpisode, isFalse);
    expect(env.controller.request!.episode, 3);
    expect(env.primary.openedUrls.last, 'https://cdn.example/s1e3.m3u8');
    expect(env.controller.sessionEpisodes, 1);
    expect(mock.resolveRequests, hasLength(2));
    expect(mock.resolveRequests.last['episode'], 3);
    await env.dispose();
  });

  test(
    'still watching time threshold for series applies before auto-next',
    () async {
      final clock = _Clock();
      final mock = _WaveHub()
        ..resolveHandler = (body) {
          final episode = (body['episode'] as num?)?.toInt() ?? 2;
          return [_resolveSourceJson(episode)];
        };
      final env = await _setUpEnv(
        hub: mock,
        preferences: const PlaybackPreferences(
          stillWatchingEnabled: true,
          stillWatchingMinutes: 1,
          stillWatchingEpisodes: 5,
        ),
        watchTickInterval: const Duration(milliseconds: 5),
        clock: clock,
      );
      await env.controller.open(
        _request(
          card: _seriesCard,
          season: 1,
          episode: 1,
          sources: [_source('kodik:s1e1', 'https://cdn.example/s1e1.m3u8')],
        ),
      );
      env.primary.emit(
        playing: true,
        position: const Duration(seconds: 1),
        duration: const Duration(seconds: 600),
      );
      clock.advance(const Duration(seconds: 65));
      await _waitFor(() => env.controller.stillWatchingTimeExceeded);
      expect(env.controller.stillWatchingTimeExceeded, isTrue);
      // Mid-episode series playback is not interrupted by the time threshold.
      await Future<void>.delayed(const Duration(milliseconds: 25));
      expect(env.controller.stillWatchingPromptVisible, isFalse);

      await env.controller.playNextEpisode();
      expect(env.controller.stillWatchingPromptVisible, isTrue);
      expect(env.controller.stillWatchingReason, 'minutes');
      expect(env.controller.request!.episode, 1);
      expect(env.controller.stillWatchingSummary, contains('мин'));

      await env.controller.continueStillWatching();
      await _waitFor(() => env.controller.request!.episode == 2);
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.sessionEpisodes, 1);
      expect(env.controller.sessionWatchTime, Duration.zero);
      await env.dispose();
    },
  );

  test(
    'still watching movie timer pauses and supports continue and finish',
    () async {
      final clock = _Clock();
      final env = await _setUpEnv(
        preferences: const PlaybackPreferences(
          stillWatchingEnabled: true,
          stillWatchingMinutes: 1,
        ),
        watchTickInterval: const Duration(milliseconds: 5),
        clock: clock,
      );
      await env.controller.open(_request());
      env.primary.emit(
        playing: true,
        position: const Duration(seconds: 5),
        duration: const Duration(minutes: 10),
      );
      clock.advance(const Duration(seconds: 61));
      await _waitFor(() => env.controller.stillWatchingPromptVisible);
      expect(env.controller.stillWatchingPromptVisible, isTrue);
      expect(env.controller.stillWatchingPendingNextEpisode, isFalse);
      expect(env.controller.stillWatchingReason, 'minutes');
      expect(env.primary.snapshot.playing, isFalse);
      expect(env.controller.stillWatchingSummary, contains('1 мин'));

      await env.controller.continueStillWatching();
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.sessionWatchTime, Duration.zero);
      expect(env.primary.snapshot.playing, isTrue);
      clock.advance(const Duration(seconds: 30));
      await Future<void>.delayed(const Duration(milliseconds: 25));
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.stillWatchingTimeExceeded, isFalse);

      clock.advance(const Duration(seconds: 40));
      await _waitFor(() => env.controller.stillWatchingPromptVisible);
      expect(env.controller.stillWatchingPromptVisible, isTrue);
      await env.controller.stopStillWatching();
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.stillWatchingPendingNextEpisode, isFalse);
      expect(env.controller.notice, contains('остановлен'));
      expect(env.primary.snapshot.playing, isFalse);
      await env.dispose();
    },
  );

  test('still watching disabled keeps previous auto-next behaviour', () async {
    final clock = _Clock();
    final mock = _WaveHub()
      ..resolveHandler = (body) {
        final episode = (body['episode'] as num?)?.toInt() ?? 2;
        return [_resolveSourceJson(episode)];
      };
    final env = await _setUpEnv(
      hub: mock,
      preferences: const PlaybackPreferences(
        stillWatchingEnabled: false,
        stillWatchingMinutes: 1,
        stillWatchingEpisodes: 1,
      ),
      watchTickInterval: const Duration(milliseconds: 5),
      clock: clock,
    );
    await env.controller.open(
      _request(
        card: _seriesCard,
        season: 1,
        episode: 1,
        sources: [_source('kodik:s1e1', 'https://cdn.example/s1e1.m3u8')],
      ),
    );
    env.primary.emit(
      playing: true,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 600),
    );
    clock.advance(const Duration(seconds: 120));
    await Future<void>.delayed(const Duration(milliseconds: 25));
    expect(env.controller.stillWatchingPromptVisible, isFalse);
    await env.controller.playNextEpisode();
    expect(env.controller.stillWatchingPromptVisible, isFalse);
    expect(env.controller.request!.episode, 2);
    await env.dispose();
  });

  test('cancelAutoNext and open reset still watching prompt state', () async {
    final mock = _WaveHub()
      ..resolveHandler = (body) {
        final episode = (body['episode'] as num?)?.toInt() ?? 2;
        return [_resolveSourceJson(episode)];
      };
    final env = await _setUpEnv(
      hub: mock,
      preferences: const PlaybackPreferences(stillWatchingEpisodes: 1),
    );
    await env.controller.open(
      _request(
        card: _seriesCard,
        season: 1,
        episode: 1,
        sources: [_source('kodik:s1e1', 'https://cdn.example/s1e1.m3u8')],
      ),
    );
    env.primary.emit(
      playing: true,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 100),
    );
    await env.controller.playNextEpisode();
    expect(env.controller.stillWatchingPromptVisible, isTrue);
    env.controller.cancelAutoNext();
    expect(env.controller.stillWatchingPromptVisible, isFalse);
    expect(env.controller.stillWatchingPendingNextEpisode, isFalse);

    await env.controller.playNextEpisode();
    expect(env.controller.stillWatchingPromptVisible, isTrue);
    await env.controller.open(_request(card: _movieCard));
    expect(env.controller.stillWatchingPromptVisible, isFalse);
    expect(env.controller.stillWatchingPendingNextEpisode, isFalse);
    expect(env.controller.sessionEpisodes, 0);
    await env.dispose();
  });

  test('startup watchdog fails over when a stream never starts', () async {
    final env = await _setUpEnv(
      startupTimeout: const Duration(milliseconds: 40),
    );
    const hangUrl = 'https://cdn1.example/hang.m3u8';
    const goodUrl = 'https://cdn2.example/good.m3u8';
    env.primary.hangUrls.add(hangUrl);
    await env.controller.open(
      _request(
        sources: [
          _source('s1', hangUrl, provider: 'kodik', title: 'Зависший'),
          _source(
            's2',
            goodUrl,
            provider: 'alloha',
            title: 'Рабочий',
            quality: '720p',
          ),
        ],
      ),
    );
    expect(env.controller.activeIndex, 0);
    expect(env.controller.fatalError, isNull);
    await _waitFor(
      () => env.controller.activeIndex == 1,
      attempts: 120,
      step: const Duration(milliseconds: 10),
    );
    expect(env.controller.activeIndex, 1);
    expect(env.primary.openedUrls, [hangUrl, goodUrl]);
    expect(env.controller.notice, contains('не начал воспроизводиться'));
    expect(env.controller.notice, contains('kodik'));
    expect(env.controller.fatalError, isNull);
    expect(env.controller.preparing, isFalse);

    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(env.controller.activeIndex, 1);
    expect(env.primary.openedUrls, [hangUrl, goodUrl]);
    await env.dispose();
  });

  test('startup watchdog does not fire when playback starts', () async {
    final env = await _setUpEnv(
      startupTimeout: const Duration(milliseconds: 30),
    );
    await env.controller.open(
      _request(
        sources: [
          _source('s1', 'https://cdn1.example/ok.m3u8'),
          _source('s2', 'https://cdn2.example/backup.m3u8'),
        ],
      ),
    );
    expect(env.controller.activeIndex, 0);
    // media_kit reports playing=true optimistically after open; only real
    // position progress must disarm the startup watchdog.
    env.primary.emit(position: const Duration(seconds: 1));
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(env.controller.activeIndex, 0);
    expect(env.controller.fatalError, isNull);
    expect(env.primary.openedUrls, hasLength(1));
    await env.dispose();
  });

  test(
    'startup watchdog fires when playing=true but position never advances',
    () async {
      final env = await _setUpEnv(
        startupTimeout: const Duration(milliseconds: 30),
      );
      await env.controller.open(
        _request(
          sources: [
            _source('s1', 'https://cdn1.example/stuck.m3u8'),
            _source('s2', 'https://cdn2.example/ok.m3u8', provider: 'alloha'),
          ],
        ),
      );
      expect(env.controller.activeIndex, 0);
      expect(env.primary.snapshot.playing, isTrue);
      await _waitFor(
        () => env.controller.activeIndex == 1,
        attempts: 120,
        step: const Duration(milliseconds: 10),
      );
      expect(env.controller.activeIndex, 1);
      expect(env.controller.notice, contains('не начал воспроизводиться'));
      await env.dispose();
    },
  );

  test('startup watchdog cancels on progress and error', () async {
    final env = await _setUpEnv(
      startupTimeout: const Duration(milliseconds: 40),
    );
    const lateUrl = 'https://cdn1.example/late.m3u8';
    env.primary.hangUrls.add(lateUrl);
    await env.controller.open(_request(sources: [_source('s1', lateUrl)]));
    env.primary.emit(
      duration: const Duration(seconds: 120),
      position: const Duration(seconds: 1),
    );
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(env.controller.activeIndex, 0);
    expect(env.controller.fatalError, isNull);

    // Error cancels the timer and triggers failover once.
    const errUrl = 'https://cdn1.example/err.m3u8';
    const backupUrl = 'https://cdn2.example/backup.m3u8';
    env.primary.hangUrls.add(errUrl);
    await env.controller.open(
      _request(
        sources: [
          _source('e1', errUrl),
          _source('e2', backupUrl, provider: 'alloha'),
        ],
      ),
    );
    env.primary.emit(error: 'Соединение разорвано');
    await _waitFor(() => env.controller.activeIndex == 1);
    expect(env.primary.openedUrls.last, backupUrl);
    // The backup stream actually starts producing playback progress.
    env.primary.emit(position: const Duration(seconds: 1));
    final openedAfterFailover = env.primary.openedUrls.length;
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(env.primary.openedUrls.length, openedAfterFailover);
    expect(env.controller.fatalError, isNull);
    await env.dispose();
  });

  test(
    'still watching ignores background timer gaps longer than 10 minutes',
    () async {
      final clock = _Clock();
      final env = await _setUpEnv(
        preferences: const PlaybackPreferences(
          stillWatchingEnabled: true,
          stillWatchingMinutes: 1,
          stillWatchingEpisodes: 5,
        ),
        watchTickInterval: const Duration(milliseconds: 5),
        clock: clock,
      );
      await env.controller.open(_request());
      env.primary.emit(
        playing: true,
        position: const Duration(seconds: 1),
        duration: const Duration(minutes: 10),
      );
      await _waitFor(() => env.controller.playing);
      // Simulate the OS suspending timers in background for two hours.
      clock.advance(const Duration(hours: 2));
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(env.controller.sessionWatchTime, Duration.zero);
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      await env.dispose();
    },
  );

  test('startup watchdog is skipped for local files', () async {
    final env = await _setUpEnv(
      startupTimeout: const Duration(milliseconds: 30),
    );
    env.primary.hangUrls.add('/tmp/movie.mkv');
    await env.controller.open(
      _request(sources: const [], localFilePath: '/tmp/movie.mkv'),
    );
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(env.controller.fatalError, isNull);
    expect(env.primary.openedUrls, ['/tmp/movie.mkv']);
    await env.dispose();
  });

  test(
    'audio passthrough preference is applied on open and at runtime',
    () async {
      final env = await _setUpEnv(
        preferences: const PlaybackPreferences(audioPassthrough: true),
      );
      await env.controller.open(_request());
      expect(env.primary.passthroughCalls, isNotEmpty);
      expect(env.primary.passthroughCalls.last, isTrue);
      expect(env.controller.playbackPreferences.audioPassthrough, isTrue);

      await env.controller.setAudioPassthrough(false);
      expect(env.primary.passthroughCalls.last, isFalse);
      expect(env.controller.playbackPreferences.audioPassthrough, isFalse);
      expect((await env.prefsStore.load()).audioPassthrough, isFalse);

      env.primary.passthroughCalls.clear();
      await env.controller.open(_request());
      expect(env.primary.passthroughCalls.last, isFalse);
      await env.dispose();
    },
  );

  test(
    'AFR applies nearest display mode, clears on disable and dispose',
    () async {
      final env = await _setUpEnv(
        preferences: const PlaybackPreferences(afrEnabled: true),
      );
      await env.controller.open(_request());
      env.primary.emit(
        playing: true,
        videoFps: 23.976,
        position: const Duration(seconds: 1),
        duration: const Duration(minutes: 10),
      );
      await _waitFor(() => env.display.setCalls.isNotEmpty);
      expect(env.controller.videoFps, closeTo(23.976, 1e-9));
      expect(env.display.setCalls, [23.976]);

      env.primary.emit(videoFps: 29.97);
      await _waitFor(() => env.display.setCalls.length >= 2);
      expect(env.display.setCalls, [23.976, 30]);

      await env.controller.setAfrEnabled(false);
      expect(env.controller.playbackPreferences.afrEnabled, isFalse);
      expect(env.display.clearCalls, greaterThanOrEqualTo(1));
      final setsAfterDisable = env.display.setCalls.length;
      env.primary.emit(videoFps: 50);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(env.display.setCalls.length, setsAfterDisable);
      expect((await env.prefsStore.load()).afrEnabled, isFalse);

      await env.controller.setAfrEnabled(true);
      await _waitFor(() => env.display.setCalls.length > setsAfterDisable);
      expect(env.display.setCalls.last, 50);

      final clearsBeforeDispose = env.display.clearCalls;
      await env.dispose();
      expect(env.display.clearCalls, greaterThan(clearsBeforeDispose));
    },
  );

  testWidgets(
    'PlayerScreen shows still watching overlay and continue opens next episode',
    (tester) async {
      final mock = _WaveHub()
        ..resolveHandler = (body) {
          final episode = (body['episode'] as num?)?.toInt() ?? 2;
          return [_resolveSourceJson(episode)];
        };
      final env = await _setUpEnv(
        hub: mock,
        preferences: const PlaybackPreferences(stillWatchingEpisodes: 2),
      );
      await env.controller.open(
        _request(
          card: _seriesCard,
          season: 1,
          episode: 1,
          sources: [_source('kodik:s1e1', 'https://cdn.example/s1e1.m3u8')],
        ),
      );
      env.primary.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 100),
      );
      await _pumpPlayer(tester, env.controller);

      await env.controller.playNextEpisode();
      await tester.pump(const Duration(milliseconds: 30));
      expect(env.controller.request!.episode, 2);
      expect(
        find.byKey(const ValueKey('still-watching-overlay')),
        findsNothing,
      );

      await env.controller.playNextEpisode();
      await tester.pump(const Duration(milliseconds: 30));
      expect(env.controller.stillWatchingPromptVisible, isTrue);
      expect(
        find.byKey(const ValueKey('still-watching-overlay')),
        findsOneWidget,
      );
      expect(find.text('Вы всё ещё смотрите?'), findsOneWidget);
      expect(find.text('Продолжить просмотр'), findsOneWidget);
      expect(find.text('Остановить'), findsOneWidget);

      await tester.tap(
        find.byKey(const ValueKey('still-watching-continue-button')),
      );
      await _pumpUntil(tester, () => env.controller.request!.episode == 3);
      await tester.pump(const Duration(milliseconds: 20));
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.request!.episode, 3);
      expect(env.primary.openedUrls.last, 'https://cdn.example/s1e3.m3u8');
      expect(
        find.byKey(const ValueKey('still-watching-overlay')),
        findsNothing,
      );
      await _tearDownPlayer(tester, env);
    },
  );

  testWidgets(
    'PlayerScreen movie still watching overlay offers finish and stops playback',
    (tester) async {
      final clock = _Clock();
      final env = await _setUpEnv(
        preferences: const PlaybackPreferences(stillWatchingMinutes: 1),
        watchTickInterval: const Duration(milliseconds: 5),
        clock: clock,
      );
      await env.controller.open(_request());
      env.primary.emit(
        playing: true,
        position: const Duration(seconds: 5),
        duration: const Duration(minutes: 10),
      );
      await _pumpPlayer(tester, env.controller);
      clock.advance(const Duration(seconds: 61));
      await _pumpUntil(tester, () => env.controller.stillWatchingPromptVisible);
      expect(env.controller.stillWatchingPromptVisible, isTrue);
      expect(find.text('Вы всё ещё смотрите?'), findsOneWidget);
      expect(find.text('Продолжить'), findsOneWidget);
      expect(find.text('Завершить'), findsOneWidget);

      await tester.tap(
        find.byKey(const ValueKey('still-watching-stop-button')),
      );
      await tester.pump(const Duration(milliseconds: 30));
      expect(env.controller.stillWatchingPromptVisible, isFalse);
      expect(env.controller.notice, contains('остановлен'));
      expect(env.primary.snapshot.playing, isFalse);
      expect(
        find.byKey(const ValueKey('still-watching-overlay')),
        findsNothing,
      );
      await _tearDownPlayer(tester, env);
    },
  );

  testWidgets('skip markers sheet saves, updates skip buttons and clears', (
    tester,
  ) async {
    final env = await _setUpEnv();
    await env.controller.open(_request());
    env.primary.emit(
      playing: false,
      position: const Duration(seconds: 12),
      duration: const Duration(minutes: 10),
    );
    await _pumpPlayer(tester, env.controller);
    expect(find.text('Метки'), findsOneWidget);

    await tester.tap(find.text('Метки'));
    await tester.pumpAndSettle();
    expect(find.text('Метки пропуска'), findsOneWidget);
    expect(find.textContaining('Текущая позиция: 00:12'), findsOneWidget);
    expect(find.text('Интро: не отмечено'), findsOneWidget);
    expect(find.text('Титры: не отмечены'), findsOneWidget);

    await tester.tap(
      find.byKey(const ValueKey('skip-markers-intro-start-button')),
    );
    await tester.pump(const Duration(milliseconds: 20));
    expect(find.text('Начало интро отмечено'), findsOneWidget);
    expect(find.textContaining('Интро: с 00:12'), findsOneWidget);

    env.primary.emit(position: const Duration(seconds: 25));
    await tester.pump(const Duration(milliseconds: 20));
    await tester.tap(
      find.byKey(const ValueKey('skip-markers-intro-end-button')),
    );
    await tester.pump(const Duration(milliseconds: 20));
    expect(find.text('Конец интро отмечен'), findsOneWidget);
    expect(find.textContaining('00:12 — 00:25'), findsOneWidget);

    // Close sheet; inside [12s, 25s) the skip-intro button is visible.
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
    env.primary.emit(position: const Duration(seconds: 15));
    await tester.pump(const Duration(milliseconds: 20));
    expect(find.byKey(const ValueKey('skip-intro-button')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('skip-intro-button')));
    await tester.pump(const Duration(milliseconds: 20));
    expect(env.primary.seekPositions.last, const Duration(seconds: 25));

    // Let the SnackBar expire so it no longer covers the controls row.
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    // Reopen sheet and clear local markers.
    await tester.tap(find.text('Метки'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('skip-markers-clear-button')));
    await tester.pump(const Duration(milliseconds: 20));
    expect(find.text('Локальные метки очищены'), findsOneWidget);
    expect(env.controller.localSkipMarkers.isEmpty, isTrue);
    expect(find.text('Интро: не отмечено'), findsOneWidget);
    expect(find.text('Титры: не отмечены'), findsOneWidget);
    await _tearDownPlayer(tester, env);
  });

  testWidgets(
    'settings screen persists still watching, AFR and passthrough preferences',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final vpn = VpnController(
        platform: _FakeVpnPlatform(),
        store: _MemoryVpnStore(),
      );
      await vpn.init();
      final account = AccountController(
        client: PocketBaseClient(
          client: MockClient(
            (request) async => http.Response(
              '{"items":[]}',
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            ),
          ),
          baseUrl: 'https://pb.example',
        ),
        preferences: prefs,
      );
      await account.init();
      final updates = UpdateController(
        service: UpdateService(
          client: MockClient(
            (request) async => http.Response(
              '{"error":"нет сети"}',
              404,
              headers: {'content-type': 'application/json; charset=utf-8'},
            ),
          ),
          currentVersion: AppVersion.parse('0.1.0', build: 1),
          requireSignature: false,
          manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
          mirrorTemplates: const [],
          installer: _NoopInstaller(),
          platformKey: 'android',
        ),
      );
      final store = MemoryPlaybackPreferencesStore();
      tester.view.physicalSize = const Size(900, 1400);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: Scaffold(
            body: SettingsScreen(
              updateController: updates,
              vpnController: vpn,
              accountController: account,
              playbackPreferencesStore: store,
              translationPreferencesStore: MemoryTranslationPreferencesStore(),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final scrollable = find.byType(Scrollable).first;
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-still-watching-switch')),
        250,
        scrollable: scrollable,
      );
      await tester.pumpAndSettle();
      expect(find.text('Контроль «Вы всё ещё смотрите?»'), findsOneWidget);
      final stillSwitch = tester.widget<SwitchListTile>(
        find.byKey(const ValueKey('playback-still-watching-switch')),
      );
      expect(stillSwitch.value, isTrue);

      await tester.tap(
        find.byKey(const ValueKey('playback-still-watching-minutes-dropdown')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('90 мин').last);
      await tester.pumpAndSettle();
      await tester.tap(
        find.byKey(const ValueKey('playback-still-watching-episodes-dropdown')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('3 сер.').last);
      await tester.pumpAndSettle();

      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-afr-switch')),
        150,
        scrollable: scrollable,
      );
      await tester.pumpAndSettle();
      expect(find.text('Частота экрана (AFR)'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('playback-afr-switch')));
      await tester.pumpAndSettle();

      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-audio-passthrough-switch')),
        150,
        scrollable: scrollable,
      );
      await tester.pumpAndSettle();
      expect(
        find.text('Пропуск звука Dolby/DTS (passthrough)'),
        findsOneWidget,
      );
      await tester.tap(
        find.byKey(const ValueKey('playback-audio-passthrough-switch')),
      );
      await tester.pumpAndSettle();

      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-save-button')),
        150,
        scrollable: scrollable,
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('playback-save-button')));
      await tester.pumpAndSettle();
      expect(store.value.stillWatchingEnabled, isTrue);
      expect(store.value.stillWatchingMinutes, 90);
      expect(store.value.stillWatchingEpisodes, 3);
      expect(store.value.afrEnabled, isTrue);
      expect(store.value.audioPassthrough, isTrue);
      expect(find.text('Настройки воспроизведения сохранены'), findsOneWidget);
    },
  );
}

class _NoopInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    return const InstallResult(installed: true, message: 'Готово');
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'Готово',
    );
  }
}

class _MemoryVpnStore implements VpnConfigStore {
  String? value;

  @override
  Future<String?> read() async => value;

  @override
  Future<void> write(String v) async {
    value = v;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

class _FakeVpnPlatform implements VpnPlatform {
  VpnState _state = VpnState.disconnected;

  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox',
  );

  @override
  Future<VpnState> status() async => _state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    _state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    _state = VpnState.disconnected;
  }
}
