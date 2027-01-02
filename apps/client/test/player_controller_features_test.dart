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
import 'package:omnicinema/features/player/playback_backend.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/player/subtitle_sync.dart';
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

const _directSource = PlayableSource(
  sourceId: 'kodik:1',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/matrix.m3u8',
);

const _torrentSource = PlayableSource(
  sourceId: 'yts:1:abc',
  providerName: 'yts',
  sourceType: 'torrent',
  title: 'Матрица [1080p]',
  quality: '1080p',
  playUrl: 'magnet:?xt=urn:btih:abc',
  magnetUri: 'magnet:?xt=urn:btih:abc',
  seeders: 30,
);

const _online720Source = PlayableSource(
  sourceId: 'alloha:1',
  providerName: 'alloha',
  sourceType: 'hls',
  title: 'Матрица 720p',
  quality: '720p',
  playUrl: 'https://cdn.example/online-720.m3u8',
);

const _online1080Source = PlayableSource(
  sourceId: 'kodik:2',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/online-1080.m3u8',
);

PlaybackRequest _request({
  List<PlayableSource> sources = const [_directSource],
  MediaCard card = _movieCard,
  int season = 0,
  int episode = 0,
}) {
  return PlaybackRequest(
    card: card,
    sources: sources,
    season: season,
    episode: episode,
    autoLocalize: false,
  );
}

List<SubtitleCue> _syncBaseCues() {
  return <SubtitleCue>[
    for (var i = 0; i < 16; i++)
      SubtitleCue(
        start: Duration(milliseconds: 10000 + i * 5000 + (i % 3) * 137),
        end: Duration(milliseconds: 10000 + i * 5000 + (i % 3) * 137 + 1800),
        text: 'Реплика $i',
      ),
  ];
}

class _FeatureHub {
  Map<String, dynamic> markersResponse = <String, dynamic>{
    'enabled': false,
    'intro': <dynamic>[],
    'credits': <dynamic>[],
  };
  final List<Map<String, String>> markerRequests = <Map<String, String>>[];
  int markerCalls = 0;
  int localizationJobs = 0;
  int downloadSpeedBytesPerSec = 2048000;
  String subtitleSrt =
      '1\n00:00:01,000 --> 00:00:03,500\nПривет\n\n'
      '2\n00:00:04,000 --> 00:00:06,000\nМир\n';

  http.Response _json(int status, Object body) => http.Response(
    jsonEncode(body),
    status,
    headers: {'content-type': 'application/json; charset=utf-8'},
  );

  Map<String, dynamic> _cacheStats() => <String, dynamic>{
    'stat': '3',
    'stat_string': 'Torrent in DL',
    'seeders': 12,
    'peers': 4,
    'download_speed': downloadSpeedBytesPerSec,
    'upload_speed': 1024,
    'preloaded_bytes': 52428800,
    'preload_size': 104857600,
  };

  late final MockClient client = MockClient((request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return _json(200, <String, dynamic>{
        'enabled': true,
        'target_language': 'ru',
        'default_voice': 'ru-irinia-medium',
        'voices': <String>['ru-irinia-medium'],
        'modes': <String>['subtitles', 'voice', 'both'],
      });
    }
    if (path == '/api/v1/localization/jobs' && request.method == 'POST') {
      localizationJobs++;
      return _json(200, <String, dynamic>{
        'id': 'job1',
        'status': 'done',
        'progress': 100,
        'stage': 'Готово',
        'result': <String, dynamic>{
          'mode': 'subtitles',
          'target_language': 'ru',
          'source_language': 'en',
          'cues': 2,
          'translated': true,
          'subtitle_url': '/api/v1/localization/files/job1/subs.srt',
        },
      });
    }
    if (path == '/api/v1/localization/files/job1/subs.srt') {
      return http.Response(
        subtitleSrt,
        200,
        headers: {'content-type': 'text/plain; charset=utf-8'},
      );
    }
    if (path == '/api/v1/intro/markers') {
      markerCalls++;
      markerRequests.add(request.url.queryParameters);
      return _json(200, markersResponse);
    }
    if (path == '/api/v1/torrents/stream') {
      return _json(200, <String, dynamic>{
        'stream_url': 'http://torrserver:8090/stream?link=abc&index=1&play',
        'hash': 'abc123',
        'title': 'Матрица',
        'file_index': 1,
        'cache_profile': <String, dynamic>{'device_class': 'desktop'},
        'cache_stats': _cacheStats(),
      });
    }
    if (path == '/api/v1/torrents/stats') {
      return _json(200, <String, dynamic>{
        'hash': request.url.queryParameters['hash'] ?? '',
        'cache_stats': _cacheStats(),
      });
    }
    if (path == '/api/v1/torrents/stop') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      return _json(200, <String, dynamic>{
        'stopped': true,
        'hash': body['hash'],
      });
    }
    return _json(404, <String, dynamic>{'error': 'not found: $path'});
  });
}

class _RecordingBackend extends FakeBackend {
  final List<bool> toneMappingCalls = <bool>[];
  final List<int?> secondarySubtitleCalls = <int?>[];
  final List<String?> audioDeviceCalls = <String?>[];
  final List<int> subtitleDelayCalls = <int>[];
  List<AudioDeviceOption> availableDevices = const <AudioDeviceOption>[];
  Duration? emitDurationOnOpen;

  @override
  Future<void> setToneMapping(bool enabled) async {
    toneMappingCalls.add(enabled);
  }

  @override
  Future<void> setSecondarySubtitle(int? trackId) async {
    secondarySubtitleCalls.add(trackId);
  }

  @override
  Future<void> setAudioDevice(String? deviceName) async {
    audioDeviceCalls.add(deviceName);
  }

  @override
  Future<void> setSubtitleDelay(int milliseconds) async {
    subtitleDelayCalls.add(milliseconds);
  }

  @override
  Future<List<AudioDeviceOption>> audioDevices() async => availableDevices;

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    await super.open(
      url,
      startPosition: startPosition,
      headers: headers,
      title: title,
      autoPlay: autoPlay,
    );
    final extra = emitDurationOnOpen;
    if (extra != null) emit(duration: extra);
  }
}

class _FeatureEnv {
  _FeatureEnv({
    required this.mock,
    required this.prefsStore,
    required this.backend,
    required this.hub,
    required this.controller,
  });

  final _FeatureHub mock;
  final MemoryPlaybackPreferencesStore prefsStore;
  final _RecordingBackend backend;
  final LocalizationController hub;
  final PlayerController controller;

  Future<void> dispose() async {
    controller.dispose();
    hub.dispose();
  }
}

Future<_FeatureEnv> _createEnv({
  PlaybackPreferences prefs = const PlaybackPreferences(),
  Duration speedSampleInterval = const Duration(hours: 1),
  Duration statsPollInterval = const Duration(hours: 1),
}) async {
  final mock = _FeatureHub();
  final prefsStore = MemoryPlaybackPreferencesStore(prefs);
  final hub = LocalizationController(
    api: LocalizationApi(client: mock.client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.subtitles,
      ),
    ),
  );
  await hub.init();
  final backend = _RecordingBackend();
  final controller = PlayerController(
    api: OmniHubClient(client: mock.client),
    localizationApi: LocalizationApi(client: mock.client),
    hub: hub,
    playbackPreferences: prefsStore,
    backendFactory: () => backend,
    voiceBackendFactory: FakeBackend.new,
    deviceClass: 'desktop',
    speedSampleInterval: speedSampleInterval,
    statsPollInterval: statsPollInterval,
  );
  return _FeatureEnv(
    mock: mock,
    prefsStore: prefsStore,
    backend: backend,
    hub: hub,
    controller: controller,
  );
}

Future<void> _waitFor(
  bool Function() condition, {
  int attempts = 400,
  Duration step = const Duration(milliseconds: 10),
}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await Future<void>.delayed(step);
  }
  fail('Условие не выполнилось за отведённое время');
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
  await tester.pump(const Duration(milliseconds: 20));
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

Future<void> _tearDownPlayer(WidgetTester tester, _FeatureEnv env) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump(const Duration(milliseconds: 20));
  await env.dispose();
}

void main() {
  group('engine preferences wiring', () {
    test(
      'applies HDR tone mapping, audio device and dual subtitles on open',
      () async {
        final env = await _createEnv(
          prefs: const PlaybackPreferences(
            hdrToneMapping: false,
            audioDevice: ' hdmi:1 ',
            dualSubtitlesEnabled: true,
          ),
        );
        env.backend.initialSubtitleTracks = const <MediaTrackInfo>[
          MediaTrackInfo(
            id: '1',
            kind: 'subtitle',
            title: 'English',
            language: 'eng',
          ),
          MediaTrackInfo(
            id: '2',
            kind: 'subtitle',
            title: 'Русские',
            language: 'rus',
          ),
          MediaTrackInfo(
            id: '3',
            kind: 'subtitle',
            title: 'English SDH',
            language: 'eng',
          ),
        ];
        await env.controller.open(_request());
        expect(env.backend.toneMappingCalls, isNotEmpty);
        expect(env.backend.toneMappingCalls.last, isFalse);
        expect(env.backend.audioDeviceCalls.last, 'hdmi:1');
        // Primary is auto -> prefers the Russian track as the secondary.
        expect(env.backend.secondarySubtitleCalls.last, 2);

        // Selecting the Russian track as primary switches secondary to English.
        await env.controller.selectSubtitleTrack('2');
        expect(env.backend.secondarySubtitleCalls.last, 1);

        await env.controller.applyPlaybackPreferences(
          const PlaybackPreferences(
            hdrToneMapping: true,
            dualSubtitlesEnabled: false,
            audioDevice: '',
          ),
        );
        expect(env.backend.toneMappingCalls.last, isTrue);
        expect(env.backend.audioDeviceCalls.last, isNull);
        expect(env.backend.secondarySubtitleCalls.last, isNull);
        expect(env.controller.playbackPreferences.hdrToneMapping, isTrue);
        await env.dispose();
      },
    );

    test('loadAudioDevices and selectAudioDevice persist the choice', () async {
      final env = await _createEnv();
      await env.controller.open(_request());
      expect(await env.controller.loadAudioDevices(), isEmpty);
      env.backend.availableDevices = const <AudioDeviceOption>[
        AudioDeviceOption(name: 'auto', description: 'Автовыбор'),
        AudioDeviceOption(name: 'hdmi:1', description: 'HDMI 1'),
      ];
      final devices = await env.controller.loadAudioDevices();
      expect(devices.map((device) => device.name), <String>['auto', 'hdmi:1']);

      await env.controller.selectAudioDevice('hdmi:1');
      expect(env.backend.audioDeviceCalls.last, 'hdmi:1');
      expect(env.prefsStore.value.audioDevice, 'hdmi:1');
      expect(env.controller.playbackPreferences.audioDevice, 'hdmi:1');

      await env.controller.selectAudioDevice(null);
      expect(env.backend.audioDeviceCalls.last, isNull);
      expect(env.prefsStore.value.audioDevice, isEmpty);
      await env.dispose();
    });
  });

  group('network speed monitor', () {
    test('slow torrent network suggests the best HLS source and switches '
        'preserving position', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          speedMonitorEnabled: true,
          networkSpeedThresholdKbps: 1500,
        ),
        speedSampleInterval: const Duration(milliseconds: 15),
      );
      env.mock.downloadSpeedBytesPerSec = 100000; // 800 Kbit/s
      await env.controller.open(
        _request(
          sources: const [_torrentSource, _online720Source, _online1080Source],
        ),
      );
      expect(env.controller.activeSource!.isTorrent, isTrue);
      await _waitFor(() => env.controller.slowNetworkSuggestion != null);
      final suggestion = env.controller.slowNetworkSuggestion!;
      expect(suggestion.kbps, 800);
      expect(suggestion.sourceIndexes.first, 2);
      expect(suggestion.qualityLabel, 'HLS 1080p');
      expect(env.controller.currentNetworkSpeedKbps, 800);

      env.backend.emit(
        position: const Duration(seconds: 42),
        duration: const Duration(minutes: 10),
      );
      await env.controller.switchToSuggestedOnlineSource();
      expect(env.controller.activeIndex, 2);
      expect(env.controller.activeSource!.sourceId, 'kodik:2');
      expect(
        env.backend.openedUrls.last,
        'https://cdn.example/online-1080.m3u8',
      );
      expect(env.backend.openedPositions.last, const Duration(seconds: 42));
      expect(env.controller.slowNetworkSuggestion, isNull);
      expect(env.controller.currentNetworkSpeedKbps, isNull);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(env.controller.slowNetworkSuggestion, isNull);
      expect(env.controller.activeIndex, 2);
      await env.dispose();
    });

    test('autoSwitchOnSlow switches once automatically', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          speedMonitorEnabled: true,
          autoSwitchOnSlow: true,
          networkSpeedThresholdKbps: 1500,
        ),
        speedSampleInterval: const Duration(milliseconds: 15),
        statsPollInterval: const Duration(milliseconds: 10),
      );
      env.mock.downloadSpeedBytesPerSec = 100000;
      await env.controller.open(
        _request(sources: const [_torrentSource, _online1080Source]),
      );
      await _waitFor(() => env.controller.activeIndex == 1);
      expect(env.controller.activeSource!.sourceId, 'kodik:2');
      expect(
        env.backend.openedUrls.last,
        'https://cdn.example/online-1080.m3u8',
      );
      expect(env.controller.slowNetworkSuggestion, isNull);
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(env.controller.activeIndex, 1);
      expect(env.backend.openedUrls, hasLength(2));
      await env.dispose();
    });

    test(
      'dismiss hides the suggestion and recovery re-arms the monitor',
      () async {
        final env = await _createEnv(
          prefs: const PlaybackPreferences(
            speedMonitorEnabled: true,
            networkSpeedThresholdKbps: 1500,
          ),
          speedSampleInterval: const Duration(milliseconds: 15),
          statsPollInterval: const Duration(milliseconds: 10),
        );
        env.mock.downloadSpeedBytesPerSec = 100000;
        await env.controller.open(
          _request(sources: const [_torrentSource, _online1080Source]),
        );
        await _waitFor(() => env.controller.slowNetworkSuggestion != null);
        env.controller.dismissSlowNetworkSuggestion();
        expect(env.controller.slowNetworkSuggestion, isNull);

        // 1000000 B/s = 8000 Kbit/s >= 1500 * 1.3 -> recovers.
        env.mock.downloadSpeedBytesPerSec = 1000000;
        await _waitFor(
          () => env.controller.cacheStats?.downloadSpeed == 1000000,
        );
        await Future<void>.delayed(const Duration(milliseconds: 80));
        expect(env.controller.slowNetworkSuggestion, isNull);

        // Slow again after recovery triggers a fresh suggestion.
        env.mock.downloadSpeedBytesPerSec = 100000;
        await _waitFor(
          () => env.controller.cacheStats?.downloadSpeed == 100000,
        );
        await _waitFor(() => env.controller.slowNetworkSuggestion != null);
        expect(env.controller.activeIndex, 0);
        await env.dispose();
      },
    );

    test('monitor stays idle when disabled', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(speedMonitorEnabled: false),
        speedSampleInterval: const Duration(milliseconds: 10),
      );
      env.mock.downloadSpeedBytesPerSec = 1000;
      await env.controller.open(
        _request(sources: const [_torrentSource, _online1080Source]),
      );
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(env.controller.slowNetworkSuggestion, isNull);
      expect(env.controller.currentNetworkSpeedKbps, isNull);
      await env.dispose();
    });
  });

  group('subtitle auto-sync', () {
    test('fails honestly when no subtitle data is loaded', () async {
      final env = await _createEnv();
      await env.controller.open(_request());
      expect(
        await env.controller.autoSyncSubtitles(),
        'Не удалось синхронизировать: нет данных субтитров',
      );
      expect(env.controller.syncingSubtitles, isFalse);
      await env.dispose();
    });

    test(
      'applies a positive offset from a reference track via delay',
      () async {
        final env = await _createEnv();
        await env.controller.open(_request());
        final base = _syncBaseCues();
        final refVtt = buildWebVttCues(
          transformCues(base, offsetMs: 3500, scale: 1),
        );
        final targetVtt = buildWebVttCues(base);
        await env.controller.loadSubtitleTrackData(
          refVtt,
          id: 'en',
          title: 'English',
          language: 'en',
          select: false,
        );
        await env.controller.loadSubtitleTrackData(
          targetVtt,
          id: 'ru',
          title: 'Русские',
          language: 'ru',
          select: true,
        );
        expect(env.controller.selectedSubtitleTrackId, 'ru');
        final message = await env.controller.autoSyncSubtitles();
        expect(message, 'Субтитры синхронизированы (сдвиг +3.5 с)');
        expect(env.controller.subtitleDelayMs, 3500);
        expect(env.prefsStore.value.subtitleDelayMs, 3500);
        expect(env.backend.subtitleDelayCalls.last, 3500);
        await env.dispose();
      },
    );

    test(
      'applies a negative offset from a reference track via delay',
      () async {
        final env = await _createEnv();
        await env.controller.open(_request());
        final base = _syncBaseCues();
        final refVtt = buildWebVttCues(base);
        final targetVtt = buildWebVttCues(
          transformCues(base, offsetMs: 3500, scale: 1),
        );
        await env.controller.loadSubtitleTrackData(
          refVtt,
          id: 'en',
          title: 'English',
          language: 'en',
          select: false,
        );
        await env.controller.loadSubtitleTrackData(
          targetVtt,
          id: 'ru',
          title: 'Русские',
          language: 'ru',
          select: true,
        );
        final message = await env.controller.autoSyncSubtitles();
        expect(message, 'Субтитры синхронизированы (сдвиг -3.5 с)');
        expect(env.controller.subtitleDelayMs, -3500);
        expect(env.prefsStore.value.subtitleDelayMs, -3500);
        await env.dispose();
      },
    );

    test('rewrites cues when a reference reveals a stretch', () async {
      final env = await _createEnv();
      await env.controller.open(_request());
      final base = _syncBaseCues();
      final referenceData = buildWebVttCues(
        transformCues(base, offsetMs: 500, scale: 0.96),
      );
      final targetData = buildWebVttCues(base);
      await env.controller.loadSubtitleTrackData(
        referenceData,
        id: 'en',
        title: 'English',
        language: 'en',
        select: false,
      );
      await env.controller.loadSubtitleTrackData(
        targetData,
        id: 'ru',
        title: 'Русские',
        language: 'ru',
        select: true,
      );
      final message = await env.controller.autoSyncSubtitles();
      expect(message, startsWith('Субтитры синхронизированы'));
      expect(message, contains('растяжение ×0.96'));
      expect(env.controller.subtitleDelayMs, 0);
      final rewritten = env.backend.externalSubtitles['ru'];
      expect(rewritten, isNotNull);
      expect(rewritten, isNot(targetData));
      expect(rewritten, startsWith('WEBVTT'));
      final cues = parseSubtitleCues(rewritten!);
      expect(cues, hasLength(base.length));
      expect(
        cues.first.start.inMilliseconds,
        closeTo(base.first.start.inMilliseconds * 0.96 + 500, 120),
      );
      expect(env.backend.selectedSubtitles.last, 'ru');
      await env.dispose();
    });

    test(
      'duration-based stretch is refused honestly without a reference',
      () async {
        final env = await _createEnv();
        await env.controller.open(_request());
        const cues = <SubtitleCue>[
          SubtitleCue(
            start: Duration(seconds: 1),
            end: Duration(seconds: 3),
            text: 'a',
          ),
          SubtitleCue(
            start: Duration(seconds: 95),
            end: Duration(seconds: 100),
            text: 'b',
          ),
        ];
        await env.controller.loadSubtitleTrackData(
          buildWebVttCues(cues),
          id: 'ru',
          title: 'Русские',
          language: 'ru',
          select: true,
        );
        final original = env.backend.externalSubtitles['ru'];
        env.backend.emit(duration: const Duration(seconds: 104));
        final refused = await env.controller.autoSyncSubtitles();
        expect(refused, contains('растяжение недоступно'));
        expect(env.controller.subtitleDelayMs, 0);
        expect(env.backend.externalSubtitles['ru'], original);

        env.backend.emit(duration: const Duration(seconds: 102));
        final ok = await env.controller.autoSyncSubtitles();
        expect(ok, 'Субтитры синхронизированы (сдвиг +0.0 с)');
        await env.dispose();
      },
    );

    test('RU localization subtitles are available to auto-sync', () async {
      final env = await _createEnv();
      await env.controller.open(_request());
      env.backend.emit(
        playing: true,
        position: const Duration(milliseconds: 500),
        duration: const Duration(milliseconds: 6000),
      );
      await env.controller.startLocalization(mode: LocalizationMode.subtitles);
      expect(env.controller.ruSubtitleAttached, isTrue);
      expect(env.controller.selectedSubtitleTrackId, 'ru-localization');
      final message = await env.controller.autoSyncSubtitles();
      expect(message, 'Субтитры синхронизированы (сдвиг +0.0 с)');
      await env.dispose();
    });
  });

  group('SponsorBlock / AniSkip segments', () {
    test('auto-skips configured categories once with Russian labels', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          autoSkipIntro: true,
          sponsorBlockCategories: <String>['sponsor', 'intro'],
        ),
      );
      env.mock.markersResponse = <String, dynamic>{
        'enabled': true,
        'type': 'movie',
        'intro': <dynamic>[],
        'credits': <dynamic>[],
        'segments': <dynamic>[
          <String, dynamic>{
            'start_ms': 10000,
            'end_ms': 20000,
            'category': 'sponsor',
          },
          <String, dynamic>{
            'start_ms': 30000,
            'end_ms': 35000,
            'category': 'music_offtopic',
          },
          <String, dynamic>{
            'start_ms': 40000,
            'end_ms': 45000,
            'category': 'intro',
          },
        ],
      };
      await env.controller.open(_request());
      await _waitFor(() => env.controller.markers.segments.isNotEmpty);
      expect(env.controller.markers.segments.map((s) => s.category), <String>[
        'sponsor',
        'intro',
      ]);

      env.backend.emit(position: const Duration(seconds: 12));
      await _waitFor(
        () => env.backend.seekPositions.contains(const Duration(seconds: 20)),
      );
      expect(env.controller.lastSkippedCategoryLabel, 'Спонсор');
      expect(env.controller.skippedCategoryRevision, 1);

      // Re-entering the same segment never skips twice.
      env.backend.emit(position: const Duration(seconds: 12));
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(
        env.backend.seekPositions
            .where((p) => p == const Duration(seconds: 20))
            .length,
        1,
      );

      // Category excluded by preferences is not skipped.
      env.backend.emit(position: const Duration(seconds: 32));
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(
        env.backend.seekPositions.contains(const Duration(seconds: 35)),
        isFalse,
      );
      expect(env.controller.skippedCategoryRevision, 1);

      // Another allowed category skips and reports its own label.
      env.backend.emit(position: const Duration(seconds: 41));
      await _waitFor(
        () => env.backend.seekPositions.contains(const Duration(seconds: 45)),
      );
      expect(env.controller.lastSkippedCategoryLabel, 'Интро');
      expect(env.controller.skippedCategoryRevision, 2);
      await env.dispose();
    });

    test(
      'autoSkipIntro gates skipping and applying prefs re-enables it',
      () async {
        final env = await _createEnv();
        env.mock.markersResponse = <String, dynamic>{
          'enabled': true,
          'type': 'movie',
          'intro': <dynamic>[],
          'credits': <dynamic>[],
          'segments': <dynamic>[
            <String, dynamic>{
              'start_ms': 10000,
              'end_ms': 20000,
              'category': 'sponsor',
            },
          ],
        };
        await env.controller.open(_request());
        await _waitFor(() => env.controller.markers.segments.isNotEmpty);
        env.backend.emit(position: const Duration(seconds: 12));
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect(env.backend.seekPositions, isEmpty);
        expect(env.controller.lastSkippedCategoryLabel, isEmpty);

        await env.controller.applyPlaybackPreferences(
          const PlaybackPreferences(
            autoSkipIntro: true,
            sponsorBlockCategories: <String>['sponsor'],
          ),
        );
        await _waitFor(
          () => env.backend.seekPositions.contains(const Duration(seconds: 20)),
        );
        expect(env.controller.lastSkippedCategoryLabel, 'Спонсор');
        await env.dispose();
      },
    );

    test('intro auto-skip does not double-seek for an intro segment', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          autoSkipIntro: true,
          sponsorBlockCategories: <String>['intro', 'sponsor'],
        ),
      );
      env.mock.markersResponse = <String, dynamic>{
        'enabled': true,
        'type': 'movie',
        'intro': <dynamic>[
          <String, dynamic>{'start_ms': 0, 'end_ms': 12000},
        ],
        'credits': <dynamic>[],
        'segments': <dynamic>[
          <String, dynamic>{
            'start_ms': 0,
            'end_ms': 12000,
            'category': 'intro',
          },
        ],
      };
      await env.controller.open(_request());
      await _waitFor(
        () => env.backend.seekPositions.contains(const Duration(seconds: 12)),
      );
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(
        env.backend.seekPositions
            .where((p) => p == const Duration(seconds: 12))
            .length,
        1,
      );
      expect(env.controller.lastSkippedCategoryLabel, isEmpty);
      await env.dispose();
    });

    test('markers request carries MAL id, YouTube id, episode length and '
        'categories', () async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
        ),
      );
      await env.controller.open(
        PlaybackRequest(
          card: const MediaCard(
            id: 'shikimori:16498',
            mediaType: 'anime',
            category: 'anime',
            title: 'Атака титанов',
          ),
          sources: const <PlayableSource>[_directSource],
          season: 1,
          episode: 3,
          autoLocalize: false,
        ),
      );
      await _waitFor(() => env.mock.markerCalls >= 1);
      final shikiQuery = env.mock.markerRequests.last;
      expect(shikiQuery['mal_id'], '16498');
      expect(shikiQuery['season'], '1');
      expect(shikiQuery['episode'], '3');
      expect(shikiQuery['categories'], 'sponsor,poi_highlight');
      expect(shikiQuery['imdb_id'], isNull);
      await env.dispose();

      final ytEnv = await _createEnv();
      await ytEnv.controller.open(
        const PlaybackRequest(
          card: MediaCard(
            id: 'youtube:abcdefghijk',
            mediaType: 'clip',
            category: 'clips',
            title: 'Клип',
          ),
          sources: <PlayableSource>[
            PlayableSource(
              sourceId: 'youtube:abcdefghijk:hls',
              providerName: 'youtube_adapter',
              sourceType: 'hls',
              title: 'Клип 1080p',
              quality: '1080p',
              playUrl: 'https://cdn.example/yt.m3u8',
            ),
          ],
          autoLocalize: false,
        ),
      );
      await _waitFor(() => ytEnv.mock.markerCalls >= 1);
      expect(ytEnv.mock.markerRequests.last['youtube_id'], 'abcdefghijk');
      await ytEnv.dispose();

      final durationEnv = await _createEnv();
      durationEnv.backend.emitDurationOnOpen = const Duration(minutes: 45);
      await durationEnv.controller.open(_request());
      await _waitFor(() => durationEnv.mock.markerCalls >= 1);
      expect(durationEnv.mock.markerRequests.last['episode_length'], '2700');
      await durationEnv.dispose();
    });
  });

  group('player screen integration', () {
    testWidgets('slow network banner switches to the HLS source', (
      tester,
    ) async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          speedMonitorEnabled: true,
          networkSpeedThresholdKbps: 1500,
        ),
        speedSampleInterval: const Duration(milliseconds: 20),
      );
      env.mock.downloadSpeedBytesPerSec = 100000;
      await env.controller.open(
        _request(sources: const [_torrentSource, _online1080Source]),
      );
      env.backend.emit(
        position: const Duration(seconds: 33),
        duration: const Duration(minutes: 10),
      );
      await _pumpPlayer(tester, env.controller);
      await _pumpUntil(
        tester,
        () => env.controller.slowNetworkSuggestion != null,
      );
      await tester.pump(const Duration(milliseconds: 20));
      expect(find.byKey(const ValueKey('slow-network-banner')), findsOneWidget);
      expect(find.textContaining('Сеть медленная'), findsOneWidget);
      expect(find.textContaining('HLS 1080p'), findsOneWidget);
      expect(find.byKey(const ValueKey('slow-network-switch')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('slow-network-dismiss')),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const ValueKey('slow-network-switch')));
      await tester.pump();
      await _pumpUntil(tester, () => env.controller.activeIndex == 1);
      expect(env.controller.activeSource!.sourceId, 'kodik:2');
      expect(env.backend.openedPositions.last, const Duration(seconds: 33));
      expect(env.controller.slowNetworkSuggestion, isNull);
      await tester.pump(const Duration(milliseconds: 20));
      expect(find.byKey(const ValueKey('slow-network-banner')), findsNothing);
      await _tearDownPlayer(tester, env);
    });

    testWidgets('slow network banner dismiss hides the suggestion', (
      tester,
    ) async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          speedMonitorEnabled: true,
          networkSpeedThresholdKbps: 1500,
        ),
        speedSampleInterval: const Duration(milliseconds: 20),
      );
      env.mock.downloadSpeedBytesPerSec = 100000;
      await env.controller.open(
        _request(sources: const [_torrentSource, _online1080Source]),
      );
      await _pumpPlayer(tester, env.controller);
      await _pumpUntil(
        tester,
        () => env.controller.slowNetworkSuggestion != null,
      );
      await tester.pump(const Duration(milliseconds: 20));
      await tester.tap(find.byKey(const ValueKey('slow-network-dismiss')));
      await tester.pump(const Duration(milliseconds: 20));
      expect(env.controller.slowNetworkSuggestion, isNull);
      expect(find.byKey(const ValueKey('slow-network-banner')), findsNothing);
      await _tearDownPlayer(tester, env);
    });

    testWidgets(
      'sync subtitles button calls autoSyncSubtitles and shows status',
      (tester) async {
        final env = await _createEnv();
        env.mock.subtitleSrt = '1\n00:00:01,000 --> 00:00:03,500\nПривет\n';
        await env.controller.open(_request());
        env.backend.emit(
          playing: true,
          position: const Duration(milliseconds: 500),
          duration: const Duration(milliseconds: 3500),
        );
        await env.controller.startLocalization(
          mode: LocalizationMode.subtitles,
        );
        expect(env.controller.selectedSubtitleTrackId, 'ru-localization');
        await _pumpPlayer(tester, env.controller);
        final syncButton = find.byKey(const ValueKey('player-sync-subtitles'));
        expect(syncButton, findsOneWidget);
        await tester.ensureVisible(syncButton);
        await tester.pump();
        await tester.tap(syncButton);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 100));
        expect(
          find.text('Субтитры синхронизированы (сдвиг +0.0 с)'),
          findsOneWidget,
        );
        await _tearDownPlayer(tester, env);
      },
    );

    testWidgets('skipped category shows feedback toast', (tester) async {
      final env = await _createEnv(
        prefs: const PlaybackPreferences(
          autoSkipIntro: true,
          sponsorBlockCategories: <String>['sponsor'],
        ),
      );
      env.mock.markersResponse = <String, dynamic>{
        'enabled': true,
        'type': 'movie',
        'intro': <dynamic>[],
        'credits': <dynamic>[],
        'segments': <dynamic>[
          <String, dynamic>{
            'start_ms': 10000,
            'end_ms': 20000,
            'category': 'sponsor',
          },
        ],
      };
      await env.controller.open(_request());
      await _pumpPlayer(tester, env.controller);
      await _pumpUntil(
        tester,
        () => env.controller.markers.segments.isNotEmpty,
      );
      env.backend.emit(position: const Duration(seconds: 12));
      await tester.pump(const Duration(milliseconds: 20));
      expect(find.text('Пропущено: Спонсор'), findsOneWidget);
      expect(
        env.backend.seekPositions.contains(const Duration(seconds: 20)),
        isTrue,
      );
      await _tearDownPlayer(tester, env);
    });
  });
}
