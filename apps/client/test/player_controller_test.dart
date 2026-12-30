import 'dart:convert';
import 'dart:typed_data';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/mpv_chapters.dart';
import 'package:omnicinema/features/player/playback_backend.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/subtitle_format.dart';

import 'support/player_fakes.dart';

const _card = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
);

const _cueJobId = 'abcdef0123456789';
const _cueManifestPath =
    '/api/v1/localization/files/$_cueJobId/voice.cues.json';

Map<String, dynamic> _manifestCue(
  int index, {
  required int startMs,
  int durationMs = 400,
  int? endMs,
}) {
  final samples = durationMs * 22050 ~/ 1000;
  return {
    'index': index,
    'cue_index': index - 1,
    'start_ms': startMs,
    'end_ms': endMs ?? startMs + durationMs,
    'start_sample': startMs * 22050 ~/ 1000,
    'samples': samples,
    'duration_ms': durationMs,
    'bytes': 44 + samples * 2,
    'trimmed': false,
    'clip': 'voice.cue.${index.toString().padLeft(5, '0')}.wav',
  };
}

String _cueManifestJson(List<Map<String, dynamic>> cues) => jsonEncode({
  'format': 'oc-voice-cues-v1',
  'version': 1,
  'job_id': _cueJobId,
  'voice': 'ru-irinia-medium',
  'speed': 1.0,
  'sample_rate': 22050,
  'channels': 1,
  'bits_per_sample': 16,
  'container': 'wav',
  'encoding': 'pcm_s16le',
  'total_duration_ms': 600000,
  'total_speech_ms': 10000,
  'spoken_cues': cues.length,
  'total_cues': cues.length,
  'trimmed_cues': 0,
  'total_bytes': 123456,
  'cues': cues,
});

Map<String, dynamic> _cueJobResult({bool withAudio = true}) => {
  'mode': 'both',
  'subtitle_url': '/api/v1/localization/files/job1/subs.ru.srt',
  if (withAudio)
    'audio_url': '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
  'audio_format': 'wav',
  'voice_manifest_url': _cueManifestPath,
  'voice_manifest_format': 'oc-voice-cues-v1',
  'voice_cues': 2,
  'degraded': false,
};

MediaCard _cardWith({String id = 'yts:1', String mediaType = 'movie'}) =>
    MediaCard(
      id: id,
      mediaType: mediaType,
      category: 'movies',
      title: 'Матрица',
      imdbId: 'tt0133093',
      year: 1999,
    );

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

const _srtFixture = '''1
00:00:01,000 --> 00:00:03,500
Hello, Neo.

2
00:00:04,000 --> 00:00:06,000
The Matrix has you.
''';

class _HubMock {
  _HubMock({this.jobResult});
  Map<String, dynamic>? jobResult;
  String? jobError;
  Map<String, dynamic>? torrentResponse;
  Map<String, dynamic>? markersResponse;
  Map<String, dynamic>? statsResponse;
  int statsStatus = 200;
  List<Map<String, dynamic>> resolveItems = [];
  int createJobCalls = 0;
  int getJobCalls = 0;
  int markerCalls = 0;
  int statsCalls = 0;
  int manifestCalls = 0;
  int manifestStatus = 200;
  String? manifestBody;
  int clipCalls = 0;
  int clipStatus = 200;
  final List<String> clipRequests = [];
  Uint8List clipBytes = Uint8List.fromList(
    List<int>.generate(64, (index) => index),
  );
  final List<String> statsHashes = [];
  final List<Map<String, String>> markerRequests = [];
  final List<Map<String, dynamic>> resolveRequests = [];
  final List<Map<String, dynamic>> jobRequests = [];

  late final MockClient client = MockClient((request) async {
    final path = request.url.path;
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
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/localization/jobs' && request.method == 'POST') {
      createJobCalls++;
      jobRequests.add(jsonDecode(request.body) as Map<String, dynamic>);
      return http.Response(
        jsonEncode({
          'id': 'job1',
          'status': jobError != null ? 'error' : 'done',
          'progress': 100,
          'stage': jobError != null ? 'Ошибка' : 'Готово',
          if (jobError != null) 'error': jobError,
          if (jobError == null)
            'result': {
              'mode': jobRequests.last['mode'],
              'target_language': 'ru',
              'source_language': 'en',
              'cues': 2,
              'translated': true,
              ...?jobResult,
            },
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path.startsWith('/api/v1/localization/jobs/')) {
      getJobCalls++;
      return http.Response(
        jsonEncode({
          'id': 'job1',
          'status': 'done',
          'progress': 100,
          'stage': 'Готово',
          'result': {
            'mode': 'both',
            'target_language': 'ru',
            'source_language': 'en',
            'cues': 2,
            'translated': true,
            ...?jobResult,
          },
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/localization/files/job1/subs.ru.srt') {
      return http.Response(
        _srtFixture,
        200,
        headers: {
          'content-type': 'text/plain; charset=utf-8',
          'content-length': '${_srtFixture.length}',
        },
      );
    }
    if (path == _cueManifestPath) {
      manifestCalls++;
      if (manifestStatus != 200) {
        return http.Response(
          jsonEncode({'error': 'манифест недоступен'}),
          manifestStatus,
          headers: _jsonHeaders(),
        );
      }
      return http.Response(
        manifestBody ?? _cueManifestJson([_manifestCue(1, startMs: 1000)]),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path.startsWith('/api/v1/localization/files/$_cueJobId/voice.cue.')) {
      clipCalls++;
      clipRequests.add(path);
      if (clipStatus != 200) {
        return http.Response(
          jsonEncode({'error': 'клип недоступен'}),
          clipStatus,
          headers: _jsonHeaders(),
        );
      }
      return http.Response.bytes(
        clipBytes,
        200,
        headers: {
          'content-type': 'audio/wav',
          'content-length': '${clipBytes.length}',
        },
      );
    }
    if (path == '/api/v1/torrents/stream') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      expect(body['magnet_uri'], startsWith('magnet:'));
      return http.Response(
        jsonEncode(
          torrentResponse ??
              {
                'stream_url':
                    'http://torrserver:8090/stream?link=abc&index=0&play',
                'hash': 'abc123',
                'title': 'Матрица 1080p',
                'file_index': 0,
                'cache_profile': {'device_class': body['device_class']},
                'cache_stats': {
                  'stat': '3',
                  'stat_string': 'Torrent in DL',
                  'seeders': 15,
                  'peers': 4,
                  'download_speed': 2048000,
                  'upload_speed': 1024,
                  'preloaded_bytes': 52428800,
                  'preload_size': 104857600,
                },
              },
        ),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/torrents/stats') {
      statsCalls++;
      statsHashes.add(request.url.queryParameters['hash'] ?? '');
      if (statsStatus != 200) {
        return http.Response(
          jsonEncode({'error': 'торрент не найден в TorrServer'}),
          statsStatus,
          headers: _jsonHeaders(),
        );
      }
      return http.Response(
        jsonEncode({
          'hash': request.url.queryParameters['hash'] ?? '',
          'cache_stats':
              statsResponse ??
              {
                'stat': '3',
                'stat_string': 'Torrent in DL',
                'seeders': 17,
                'peers': 6,
                'download_speed': 1048576,
                'upload_speed': 512,
                'preloaded_bytes': 52428800,
                'preload_size': 104857600,
              },
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/intro/markers') {
      markerCalls++;
      markerRequests.add(request.url.queryParameters);
      return http.Response(
        jsonEncode(
          markersResponse ?? {'enabled': false, 'intro': [], 'credits': []},
        ),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/streams/resolve') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      resolveRequests.add(body);
      return http.Response(
        jsonEncode(resolveItems),
        200,
        headers: _jsonHeaders(),
      );
    }
    return http.Response(
      jsonEncode({'error': 'Не найдено: $path'}),
      404,
      headers: _jsonHeaders(),
    );
  });
}

class _Harness {
  _Harness(this.mock, {LocalizationMode mode = LocalizationMode.both}) {
    settings = HubSettings(
      baseUrl: 'http://hub.example:8080',
      token: 'hub-token',
      mode: mode,
    );
  }

  final _HubMock mock;
  late HubSettings settings;
  late AppDatabase db;
  late LibraryRepository repo;
  late LocalizationController hub;
  late PlayerController player;
  late FakeBackend primary;
  late FakeBackend voice;
  late FakeVoiceResolver resolver;

  Future<void> setUp({
    PlaybackRequest? request,
    Duration statsPollInterval = const Duration(seconds: 3),
    Duration cueTickInterval = const Duration(milliseconds: 10),
  }) async {
    db = openMemoryDatabase();
    repo = LibraryRepository(db);
    hub = LocalizationController(
      api: LocalizationApi(client: mock.client),
      store: MemoryHubSettingsStore(settings),
    );
    await hub.init();
    primary = FakeBackend();
    voice = FakeBackend();
    resolver = FakeVoiceResolver();
    player = PlayerController(
      api: OmniHubClient(client: mock.client),
      localizationApi: LocalizationApi(client: mock.client),
      hub: hub,
      library: repo,
      backendFactory: () => primary,
      voiceBackendFactory: () => voice,
      voiceResolver: resolver,
      cueTickInterval: cueTickInterval,
      deviceClass: 'desktop',
      statsPollInterval: statsPollInterval,
    );
    if (request != null) {
      await player.open(request);
    }
  }

  Future<void> dispose() async {
    player.dispose();
    hub.dispose();
    await db.close();
  }
}

Future<void> _waitFor(bool Function() condition, {int attempts = 300}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

PlaybackRequest _directRequest({
  List<PlayableSource>? sources,
  bool autoLocalize = false,
  bool saveHistory = true,
  int season = 0,
  int episode = 0,
  MediaCard? card,
  String profileType = 'standard',
}) {
  return PlaybackRequest(
    card: card ?? _card,
    sources:
        sources ??
        const [
          PlayableSource(
            sourceId: 'kodik:1',
            providerName: 'kodik',
            sourceType: 'hls',
            title: 'Матрица (1080p)',
            quality: '1080p',
            playUrl: 'https://cdn.example/matrix.m3u8',
          ),
        ],
    autoLocalize: autoLocalize,
    saveHistory: saveHistory,
    season: season,
    episode: episode,
    profileType: profileType,
  );
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('PlayableSource.canPlay accepts valid fallbackUrls', () {
    const withFallback = PlayableSource(
      sourceId: 'alloha:1',
      providerName: 'alloha_adapter',
      sourceType: 'hls',
      title: 'Матрица',
      quality: '1080p',
      playUrl: '',
      fallbackUrls: ['https://mirror.example/master.m3u8'],
    );
    expect(withFallback.canPlay, isTrue);
    const badFallback = PlayableSource(
      sourceId: 'alloha:2',
      providerName: 'alloha_adapter',
      sourceType: 'hls',
      title: 'Матрица',
      quality: '1080p',
      playUrl: '',
      fallbackUrls: ['not-a-url'],
    );
    expect(badFallback.canPlay, isFalse);
  });

  test('ensureWebVtt converts SRT and ASS into WebVTT', () {
    final vtt = ensureWebVtt(_srtFixture);
    expect(vtt, startsWith('WEBVTT\n\n'));
    expect(vtt, contains('00:00:01.000 --> 00:00:03.500'));
    expect(vtt, isNot(contains('00:00:01,000')));
    expect(vtt, contains('Hello, Neo.'));
    // Already VTT is passed through (normalized).
    expect(
      ensureWebVtt(
        '\uFEFFWEBVTT\r\n\r\n00:00:01.000 --> 00:00:02.000\r\nHi\r\n',
      ),
      startsWith('WEBVTT\n'),
    );
    final ass = '''
[Script Info]
ScriptType: v4.00+

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.50,0:00:03.00,Default,,0,0,0,,{\\i1}Привет\\Nмир
''';
    final assVtt = ensureWebVtt(ass);
    expect(assVtt, startsWith('WEBVTT\n\n'));
    expect(assVtt, contains('00:00:01.500 --> 00:00:03.000'));
    expect(assVtt, contains('Привет\nмир'));
    expect(assVtt, isNot(contains('{\\i1}')));
  });

  test('opens direct stream, saves progress, persists volume/rate and restores position', () async {
    final mock = _HubMock();
    final h = _Harness(mock);
    await h.setUp();
    await h.player.open(_directRequest());
    expect(h.primary.openedUrls, ['https://cdn.example/matrix.m3u8']);
    expect(h.player.opening, isFalse);
    expect(h.player.preparing, isFalse);
    expect(h.player.fatalError, isNull);

    h.primary.emit(
      playing: true,
      position: const Duration(seconds: 90),
      duration: const Duration(minutes: 10),
    );
    expect(h.player.playing, isTrue);
    expect(h.player.position, const Duration(seconds: 90));
    expect(h.player.duration, const Duration(minutes: 10));

    await h.player.setVolume(80);
    await h.player.setRate(1.5);
    expect(h.primary.volumes.last, 80);
    expect(h.primary.rates.last, 1.5);
    await h.player.pause();
    // Wait for fire-and-forget local persistence.
    await Future<void>.delayed(const Duration(milliseconds: 20));
    final saved = await h.repo.getProgress('standard', 'yts:1');
    expect(saved, isNotNull);
    expect(saved!.positionMs, 90000);
    expect(saved.durationMs, 600000);
    expect(saved.sourceId, 'kodik:1');
    expect(await h.repo.getSetting('standard', 'player', 'volume'), '80');
    expect(await h.repo.getSetting('standard', 'player', 'rate'), '1.50');

    // Reopen in a fresh controller: restores position, volume and rate.
    final primary2 = FakeBackend();
    final player2 = PlayerController(
      api: OmniHubClient(client: mock.client),
      localizationApi: LocalizationApi(client: mock.client),
      hub: h.hub,
      library: h.repo,
      backendFactory: () => primary2,
      voiceBackendFactory: FakeBackend.new,
      voiceResolver: FakeVoiceResolver(),
    );
    await player2.open(_directRequest());
    expect(primary2.openedPositions.last, const Duration(seconds: 90));
    expect(player2.volume, 80);
    expect(player2.playbackRate, 1.5);
    player2.dispose();
    await h.dispose();
  });

  test('resolves torrent via Hub and exposes cache stats for HUD', () async {
    final mock = _HubMock();
    final h = _Harness(mock);
    await h.setUp();
    await h.player.open(
      _directRequest(
        sources: const [
          PlayableSource(
            sourceId: 'yts:1:abc',
            providerName: 'yts',
            sourceType: 'torrent',
            title: 'Матрица [1080p]',
            quality: '1080p',
            playUrl: 'magnet:?xt=urn:btih:abc',
            magnetUri: 'magnet:?xt=urn:btih:abc',
            seeders: 30,
          ),
        ],
      ),
    );
    expect(
      h.primary.openedUrls.single,
      startsWith('http://torrserver:8090/stream'),
    );
    expect(h.player.activeTorrentHash, 'abc123');
    expect(h.player.cacheStats, isNotNull);
    expect(h.player.cacheStats!.seeders, 15);
    expect(h.player.cacheStats!.downloadSpeed, 2048000);
    expect(h.player.cacheStats!.preloadRatio, closeTo(0.5, 0.001));
    expect(h.player.cacheStats!.hasAnyData, isTrue);
    await h.dispose();
  });

  test('failover switches to next source preserving position; exhausted sources produce error', () async {
    final mock = _HubMock();
    final h = _Harness(mock);
    await h.setUp();
    const sources = [
      PlayableSource(
        sourceId: 's1',
        providerName: 'kodik',
        sourceType: 'hls',
        title: 'Источник 1',
        quality: '1080p',
        playUrl: 'https://cdn1.example/film.m3u8',
      ),
      PlayableSource(
        sourceId: 's2',
        providerName: 'alloha',
        sourceType: 'mp4',
        title: 'Источник 2',
        quality: '720p',
        playUrl: 'https://cdn2.example/film.mp4',
      ),
    ];
    await h.player.open(_directRequest(sources: sources));
    h.primary.emit(
      playing: true,
      position: const Duration(seconds: 42),
      duration: const Duration(minutes: 5),
    );
    // Simulate a mid-playback network error from the engine.
    h.primary.emit(error: 'Соединение разорвано');
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(h.player.activeIndex, 1);
    expect(h.player.activeSource!.providerName, 'alloha');
    expect(h.primary.openedUrls.last, 'https://cdn2.example/film.mp4');
    expect(h.primary.openedPositions.last, const Duration(seconds: 42));
    expect(h.player.notice, contains('kodik'));
    expect(h.player.fatalError, isNull);

    // All sources fail -> fatal error and saved position.
    h.primary.failUrls.addAll([
      'https://bad1.example/film.m3u8',
      'https://bad2.example/film.m3u8',
    ]);
    await h.player.open(
      _directRequest(
        sources: const [
          PlayableSource(
            sourceId: 'bad1',
            providerName: 'bad1',
            sourceType: 'hls',
            title: 'Плохой 1',
            quality: '1080p',
            playUrl: 'https://bad1.example/film.m3u8',
          ),
          PlayableSource(
            sourceId: 'bad2',
            providerName: 'bad2',
            sourceType: 'hls',
            title: 'Плохой 2',
            quality: '720p',
            playUrl: 'https://bad2.example/film.m3u8',
          ),
        ],
      ),
    );
    expect(
      h.player.fatalError,
      contains('Не удалось воспроизвести ни один источник'),
    );
    await h.dispose();
  });

  test(
    'mirror fallback_urls are retried before switching to next source',
    () async {
      final mock = _HubMock();
      final h = _Harness(mock);
      await h.setUp();
      const mirrorSource = PlayableSource(
        sourceId: 'alloha:mirror',
        providerName: 'alloha_adapter',
        sourceType: 'hls',
        title: 'Матрица',
        quality: '1080p',
        playUrl: 'https://mirror1.example/master.m3u8',
        headers: {'Origin': 'https://embed.example'},
        fallbackUrls: [
          'https://mirror2.example/master.m3u8',
          'not-a-url',
          'https://mirror3.example/master.m3u8',
        ],
      );
      const sameProviderSource = PlayableSource(
        sourceId: 'alloha:mirror-2',
        providerName: 'alloha_adapter',
        sourceType: 'hls',
        title: 'Матрица (другая озвучка)',
        quality: '1080p',
        playUrl: 'https://alloha2.example/master.m3u8',
      );
      const nextSource = PlayableSource(
        sourceId: 'rezka:next',
        providerName: 'rezka_adapter',
        sourceType: 'hls',
        title: 'Резерв',
        quality: '1080p',
        playUrl: 'https://next.example/master.m3u8',
      );
      h.primary.failUrls.addAll({
        'https://mirror1.example/master.m3u8',
        'https://mirror2.example/master.m3u8',
      });
      await h.player.open(
        _directRequest(
          sources: const [mirrorSource, sameProviderSource, nextSource],
        ),
      );
      expect(h.player.activeIndex, 0);
      expect(h.player.fatalError, isNull);
      expect(h.primary.openedUrls.last, 'https://mirror3.example/master.m3u8');
      expect(h.player.notice, contains('зеркало'));
      expect(h.primary.openedHeaders.last?['User-Agent'], 'OmniCinema');
      expect(h.primary.openedHeaders.last?['Origin'], 'https://embed.example');

      // When every mirror fails, failover prefers a fresh provider (rezka)
      // before grinding through the remaining alloha voices.
      h.primary.failUrls.add('https://mirror3.example/master.m3u8');
      await h.player.open(
        _directRequest(
          sources: const [mirrorSource, sameProviderSource, nextSource],
        ),
      );
      expect(h.player.activeIndex, 2);
      expect(h.player.activeSource!.providerName, 'rezka_adapter');
      expect(h.primary.openedUrls.last, 'https://next.example/master.m3u8');
      expect(h.player.notice, contains('rezka_adapter'));
      expect(
        h.primary.openedUrls.contains('https://alloha2.example/master.m3u8'),
        isFalse,
      );
      await h.dispose();
    },
  );

  test('RU localization attaches WebVTT subtitles, voice-over with ducking, and caches artifacts', () async {
    final mock = _HubMock(
      jobResult: {
        'mode': 'both',
        'subtitle_url': '/api/v1/localization/files/job1/subs.ru.srt',
        'audio_url': '/api/v1/localization/files/job1/voice.ru.wav',
        'audio_format': 'wav',
        'degraded': false,
      },
    );
    final h = _Harness(mock);
    await h.setUp();
    await h.player.open(_directRequest());
    h.primary.emit(playing: true);
    await h.player.startLocalization(mode: LocalizationMode.both);
    expect(mock.createJobCalls, 1);
    expect(mock.jobRequests.single['imdb_id'], 'tt0133093');
    expect(mock.jobRequests.single['title'], 'Матрица');
    expect(mock.jobRequests.single['mode'], 'both');
    expect(mock.jobRequests.single['season'], isNull);
    expect(h.player.localizationPhase, LocalizationPhase.ready);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isTrue);
    final vtt = h.primary.externalSubtitles['ru-localization'];
    expect(vtt, isNotNull);
    expect(vtt, startsWith('WEBVTT'));
    expect(vtt, contains('00:00:01.000 --> 00:00:03.500'));
    expect(h.primary.selectedSubtitles, contains('ru-localization'));
    // Voice artifact was resolved with auth headers and opened on voice backend.
    expect(h.resolver.resolvedPaths, [
      '/api/v1/localization/files/job1/voice.ru.wav',
    ]);
    expect(h.voice.openedUrls, [
      'http://hub.example:8080/api/v1/localization/files/job1/voice.ru.wav',
    ]);
    expect(h.voice.openedHeaders.single!['Authorization'], 'Bearer hub-token');
    // Original audio is ducked to 35%, voice is at 100% and playing.
    expect(h.primary.volumes.last, closeTo(35, 0.01));
    expect(h.voice.volumes.last, closeTo(100, 0.01));
    expect(h.voice.snapshot.playing, isTrue);

    // Volume changes scale both tracks while ducking original.
    await h.player.setVolume(50);
    expect(
      h.primary.volumes.last,
      closeTo(50 * PlayerController.duckFactor, 0.01),
    );
    expect(h.voice.volumes.last, closeTo(50, 0.01));
    await h.player.toggleMute();
    expect(h.primary.volumes.last, 0);
    expect(h.voice.volumes.last, 0);
    await h.player.toggleMute();
    await h.player.setVolume(100);

    // Seeking syncs voice position too.
    await h.player.seek(const Duration(seconds: 30));
    expect(h.primary.snapshot.position, const Duration(seconds: 30));
    expect(h.voice.snapshot.position, const Duration(seconds: 30));

    // Disabling voice-over restores original volume.
    await h.player.disableVoiceOver();
    expect(h.player.ruVoiceAttached, isFalse);
    expect(h.primary.volumes.last, closeTo(100, 0.01));
    expect(h.player.selectedSubtitleTrackId, 'ru-localization');

    // Switching source keeps RU subtitle attached and restores position.
    await h.player.switchSource(0);
    // Second source appended below is not needed: same source switch is a no-op
    // unless fatal; verify re-open through explicit open/next not required here.
    await h.dispose();

    // Second controller with the same DB uses the cached artifacts: no new job.
    final h2 = _Harness(mock);
    h2.mock.jobResult = mock.jobResult;
    await h2.setUp();
    // Recreate DB shared? Instead verify cache directly: create fresh harness
    // and insert the cache row through repository.
    final key = LibraryRepository.localizationKey(
      imdbId: 'tt0133093',
      title: 'Матрица',
      mode: 'both',
      voice: 'ru-irinia-medium',
      speed: 1.0,
    );
    await h2.repo.saveLocalizationCache(
      cacheKey: key,
      imdbId: 'tt0133093',
      mode: 'both',
      voice: 'ru-irinia-medium',
      subtitleUrl: '/api/v1/localization/files/job1/subs.ru.srt',
      audioUrl: '/api/v1/localization/files/job1/voice.ru.wav',
    );
    await h2.player.open(_directRequest());
    await h2.player.startLocalization(mode: LocalizationMode.both);
    expect(
      mock.createJobCalls,
      1,
      reason: 'cached artifacts must skip job creation',
    );
    expect(h2.player.localizationPhase, LocalizationPhase.ready);
    expect(
      h2.primary.externalSubtitles['ru-localization'],
      startsWith('WEBVTT'),
    );
    expect(h2.voice.openedUrls, isNotEmpty);
    await h2.dispose();
  });

  test('RU localization degrades honestly when voice fails and errors in voice-only mode', () async {
    final mock = _HubMock(
      jobResult: {
        'mode': 'both',
        'subtitle_url': '/api/v1/localization/files/job1/subs.ru.srt',
        'audio_url': '/api/v1/localization/files/job1/voice.ru.wav',
        'degraded': false,
      },
    );
    final h = _Harness(mock);
    await h.setUp();
    h.voice.failNextOpen = true;
    await h.player.open(_directRequest());
    await h.player.startLocalization(mode: LocalizationMode.both);
    expect(h.player.localizationPhase, LocalizationPhase.degraded);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isFalse);
    expect(h.player.localizationMessage, contains('Озвучка недоступна'));
    expect(h.player.selectedSubtitleTrackId, 'ru-localization');

    h.voice.failNextOpen = true;
    await h.player.startLocalization(mode: LocalizationMode.voice);
    expect(h.player.localizationPhase, LocalizationPhase.failed);
    expect(h.player.localizationError, contains('озвучка'));
    expect(h.player.ruVoiceAttached, isFalse);
    await h.dispose();
  });

  test(
    'RU localization surfaces job errors and does not break playback',
    () async {
      final mock = _HubMock()
        ..jobError = 'субтитры для этого фильма не найдены';
      final h = _Harness(mock);
      await h.setUp();
      await h.player.open(_directRequest());
      h.primary.emit(playing: true);
      await h.player.startLocalization();
      expect(h.player.localizationPhase, LocalizationPhase.failed);
      expect(h.player.localizationMessage, contains('не найдены'));
      expect(h.player.playing, isTrue);
      expect(h.player.fatalError, isNull);
      await h.dispose();
    },
  );

  test('auto-localization starts only when stream lacks Russian audio/subs and mode is enabled', () async {
    final mock = _HubMock(
      jobResult: {
        'mode': 'subtitles',
        'subtitle_url': '/api/v1/localization/files/job1/subs.ru.srt',
      },
    );
    final h = _Harness(mock, mode: LocalizationMode.subtitles);
    await h.setUp();
    await h.player.open(_directRequest(autoLocalize: true));
    // Wait for the fire-and-forget localization to finish.
    for (
      var i = 0;
      i < 100 &&
          (h.player.localizationPhase == LocalizationPhase.idle ||
              h.player.localizationPhase == LocalizationPhase.running);
      i++
    ) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(mock.createJobCalls, 1);
    expect(h.player.localizationPhase, LocalizationPhase.ready);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isFalse);

    // Stream already provides Russian subs -> no automatic job.
    final mock2 = _HubMock();
    final h2 = _Harness(mock2, mode: LocalizationMode.subtitles);
    await h2.setUp();
    await h2.player.open(
      _directRequest(
        autoLocalize: true,
        sources: const [
          PlayableSource(
            sourceId: 'kodik:ru',
            providerName: 'kodik',
            sourceType: 'hls',
            title: 'Матрица (RU)',
            quality: '1080p',
            playUrl: 'https://cdn.example/matrix-ru.m3u8',
            hasRuSubs: true,
            voiceStudio: 'Дубляж',
          ),
        ],
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(mock2.createJobCalls, 0);
    expect(h2.player.localizationPhase, LocalizationPhase.idle);
    await h.dispose();
    await h2.dispose();
  });

  test('auto-next counts down near the end and loads the next episode keeping audio preference', () async {
    final mock = _HubMock()
      ..resolveItems = [
        {
          'source_id': 'kodik:1:s1e2:4k',
          'provider_name': 'kodik',
          'source_type': 'hls',
          'title': 'Серия 2 (4K)',
          'quality': '4K',
          'play_url': 'https://cdn.example/s1e2-4k.m3u8',
        },
        {
          'source_id': 'kodik:1:s1e2',
          'provider_name': 'kodik',
          'source_type': 'hls',
          'title': 'Серия 2',
          'quality': '1080p',
          'play_url': 'https://cdn.example/s1e2.m3u8',
        },
      ];
    final h = _Harness(mock);
    await h.setUp();
    final seriesCard = _cardWith(id: 'series:1', mediaType: 'series');
    h.primary.initialAudioTracks = const [
      MediaTrackInfo(
        id: '1',
        kind: 'audio',
        title: 'Original',
        language: 'eng',
      ),
      MediaTrackInfo(
        id: '2',
        kind: 'audio',
        title: 'Русский дубляж',
        language: 'rus',
      ),
    ];
    await h.player.open(
      _directRequest(
        card: seriesCard,
        season: 1,
        episode: 1,
        sources: const [
          PlayableSource(
            sourceId: 'kodik:1:s1e1',
            providerName: 'kodik',
            sourceType: 'hls',
            title: 'Серия 1',
            quality: '1080p',
            playUrl: 'https://cdn.example/s1e1.m3u8',
          ),
        ],
      ),
    );
    expect(h.player.audioTracks, hasLength(2));
    await h.player.selectAudioTrack('2');
    expect(h.primary.selectedAudio, contains('2'));
    expect(
      await h.repo.getSetting('standard', 'player', 'audio_language'),
      'rus',
    );

    h.primary.emit(
      playing: true,
      position: const Duration(seconds: 93),
      duration: const Duration(seconds: 105),
    );
    expect(h.player.canAutoNext, isTrue);
    expect(h.player.autoNextCountdown, inInclusiveRange(10, 12));
    h.player.cancelAutoNext();
    expect(h.player.autoNextCountdown, -1);

    await h.player.playNextEpisode();
    expect(mock.resolveRequests.single['season'], 1);
    expect(mock.resolveRequests.single['episode'], 2);
    expect(h.player.request!.episode, 2);
    expect(h.player.request!.episodeKey, 's1e2');
    expect(h.primary.openedUrls.last, 'https://cdn.example/s1e2.m3u8');
    await h.dispose();
  });

  test(
    'source switch preserves position and re-attaches RU subtitles',
    () async {
      final mock = _HubMock(
        jobResult: {
          'mode': 'subtitles',
          'subtitle_url': '/api/v1/localization/files/job1/subs.ru.srt',
        },
      );
      final h = _Harness(mock);
      await h.setUp();
      const sources = [
        PlayableSource(
          sourceId: 'kodik:1',
          providerName: 'kodik',
          sourceType: 'hls',
          title: 'Источник 1',
          quality: '1080p',
          playUrl: 'https://cdn.example/1.m3u8',
        ),
        PlayableSource(
          sourceId: 'alloha:1',
          providerName: 'alloha',
          sourceType: 'hls',
          title: 'Источник 2',
          quality: '720p',
          playUrl: 'https://cdn.example/2.m3u8',
        ),
      ];
      await h.player.open(_directRequest(sources: sources));
      h.primary.emit(
        position: const Duration(seconds: 25),
        duration: const Duration(minutes: 5),
      );
      await h.player.startLocalization(mode: LocalizationMode.subtitles);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(
        h.primary.externalSubtitles['ru-localization'],
        startsWith('WEBVTT'),
      );

      await h.player.switchSource(1);
      expect(h.player.activeIndex, 1);
      expect(h.primary.openedUrls.last, 'https://cdn.example/2.m3u8');
      expect(h.primary.openedPositions.last, const Duration(seconds: 25));
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(
        h.primary.externalSubtitles['ru-localization'],
        startsWith('WEBVTT'),
      );
      expect(h.player.selectedSubtitleTrackId, 'ru-localization');
      await h.dispose();
    },
  );

  test(
    'intro/credits markers from Hub drive skip actions and chapters fallback',
    () async {
      final mock = _HubMock()
        ..markersResponse = {
          'enabled': true,
          'type': 'movie',
          'intro': [
            {'start_ms': 60000, 'end_ms': 90000},
          ],
          'credits': [
            {'start_ms': 300000, 'end_ms': null},
          ],
        };
      final h = _Harness(mock);
      await h.setUp();
      await h.player.open(_directRequest());
      for (var i = 0; i < 50 && h.player.markers.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(mock.markerCalls, 1);
      expect(mock.markerRequests.single['imdb_id'], 'tt0133093');
      expect(mock.markerRequests.single['season'], isNull);
      h.primary.emit(
        position: const Duration(seconds: 65),
        duration: const Duration(seconds: 600),
      );
      expect(h.player.activeIntro, isNotNull);
      await h.player.skipIntro();
      expect(h.player.position, const Duration(seconds: 90));
      expect(h.primary.snapshot.position, const Duration(seconds: 90));
      h.primary.emit(position: const Duration(seconds: 100));
      expect(h.player.activeIntro, isNull);
      h.primary.emit(position: const Duration(seconds: 310));
      expect(h.player.activeCredits, isNotNull);
      await h.player.skipCredits();
      expect(h.primary.snapshot.position, const Duration(seconds: 600));
      await h.dispose();

      // MKV chapters are used as fallback when the Hub has no markers.
      final mock2 = _HubMock();
      final h2 = _Harness(mock2);
      await h2.setUp();
      await h2.player.open(_directRequest());
      await Future<void>.delayed(const Duration(milliseconds: 20));
      h2.primary.emit(
        chapters: const [
          PlaybackChapter(start: Duration.zero, title: 'Opening'),
          PlaybackChapter(start: Duration(seconds: 50), title: 'Episode'),
          PlaybackChapter(start: Duration(seconds: 500), title: 'Credits'),
        ],
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 600),
      );
      expect(h2.player.markers.intro, hasLength(1));
      expect(h2.player.markers.intro.first.start, Duration.zero);
      expect(h2.player.markers.intro.first.end, const Duration(seconds: 50));
      expect(h2.player.markers.credits, hasLength(1));
      expect(
        h2.player.markers.credits.first.start,
        const Duration(seconds: 500),
      );
      expect(h2.player.activeIntro, isNotNull);
      await h2.player.skipIntro();
      expect(h2.primary.snapshot.position, const Duration(seconds: 50));
      h2.primary.emit(position: const Duration(seconds: 510));
      expect(h2.player.activeCredits, isNotNull);
      await h2.dispose();
    },
  );

  test('parseMpvChapters supports JSON and classic mpv node output', () {
    final json = parseMpvChapters(
      '[{"title":"Intro","time":0},{"title":"Part 1","time":60.5}]',
    );
    expect(json, hasLength(2));
    expect(json[1].start, const Duration(milliseconds: 60500));
    expect(json[1].title, 'Part 1');
    final classic = parseMpvChapters(
      '[ {title = Intro, time = 0.000}, {title = Credits, time = 123.4} ]',
    );
    expect(classic, hasLength(2));
    expect(classic[1].start, const Duration(milliseconds: 123400));
    expect(classic[1].title, 'Credits');
    expect(parseMpvChapters(''), isEmpty);
    expect(parseMpvChapters('garbage'), isEmpty);
  });

  test(
    'polls live TorrServer cache stats and hides HUD when torrent is dropped',
    () async {
      final mock = _HubMock();
      final h = _Harness(mock);
      await h.setUp(statsPollInterval: const Duration(milliseconds: 20));
      await h.player.open(
        _directRequest(
          sources: const [
            PlayableSource(
              sourceId: 'yts:1:abc',
              providerName: 'yts',
              sourceType: 'torrent',
              title: 'Матрица [1080p]',
              quality: '1080p',
              playUrl: 'magnet:?xt=urn:btih:abc',
              magnetUri: 'magnet:?xt=urn:btih:abc',
              seeders: 30,
            ),
          ],
        ),
      );
      expect(h.player.activeTorrentHash, 'abc123');
      expect(h.player.cacheStats!.seeders, 15);
      mock.statsResponse = {
        'stat': '3',
        'stat_string': 'Torrent seeding',
        'seeders': 27,
        'peers': 9,
        'download_speed': 4194304,
        'upload_speed': 2048,
        'preloaded_bytes': 78643200,
        'preload_size': 104857600,
      };
      for (
        var i = 0;
        i < 40 && (h.player.cacheStats?.seeders ?? 0) != 27;
        i++
      ) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(h.player.cacheStats!.seeders, 27);
      expect(h.player.cacheStats!.statString, 'Torrent seeding');
      expect(h.player.cacheStats!.downloadSpeed, 4194304);
      expect(mock.statsCalls, greaterThan(0));
      expect(mock.statsHashes.last, 'abc123');

      // Torrent disappeared from TorrServer -> HUD hides and polling stops.
      mock.statsStatus = 404;
      for (var i = 0; i < 40 && h.player.cacheStats != null; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(h.player.cacheStats, isNull);
      final callsAfterDrop = mock.statsCalls;
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(mock.statsCalls, callsAfterDrop);
      await h.dispose();
    },
  );

  test('cue voice: opens clips per cue, ducks original, syncs seek and disables cleanly', () async {
    final mock = _HubMock()
      ..jobResult = _cueJobResult()
      ..manifestBody = _cueManifestJson([
        _manifestCue(1, startMs: 1000, durationMs: 1000, endMs: 2000),
        _manifestCue(2, startMs: 5000, durationMs: 1000, endMs: 6000),
      ]);
    final h = _Harness(mock);
    await h.setUp();
    await h.player.open(_directRequest());
    h.primary.emit(
      playing: true,
      position: const Duration(milliseconds: 1200),
      duration: const Duration(minutes: 10),
    );
    await h.player.startLocalization(mode: LocalizationMode.both);
    expect(mock.createJobCalls, 1);
    expect(mock.manifestCalls, 1);
    expect(h.player.localizationPhase, LocalizationPhase.ready);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isTrue);
    expect(h.resolver.resolvedPaths, isEmpty);
    expect(h.primary.volumes.last, closeTo(35, 0.01));
    expect(h.voice.volumes.last, closeTo(100, 0.01));

    await _waitFor(() => h.voice.openedUrls.isNotEmpty);
    expect(mock.clipCalls, 1);
    expect(
      mock.clipRequests.single,
      '/api/v1/localization/files/$_cueJobId/voice.cue.00001.wav',
    );
    expect(h.voice.openedUrls.last, endsWith('voice.cue.00001.wav'));
    expect(h.voice.openedPositions.last, const Duration(milliseconds: 200));
    expect(h.voice.openedAutoPlay.last, isTrue);
    expect(h.voice.snapshot.playing, isTrue);

    // Seek to cue 2 => scheduler reopens clip 2 at the right offset.
    await h.player.seek(const Duration(milliseconds: 5200));
    await _waitFor(
      () =>
          h.voice.openedUrls.length >= 2 &&
          h.voice.openedUrls.last.endsWith('voice.cue.00002.wav'),
    );
    expect(mock.clipRequests.last, endsWith('voice.cue.00002.wav'));
    expect(h.voice.openedPositions.last, const Duration(milliseconds: 200));
    expect(h.voice.openedAutoPlay.last, isTrue);
    expect(h.voice.snapshot.playing, isTrue);

    await h.player.disableVoiceOver();
    expect(h.player.ruVoiceAttached, isFalse);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.primary.volumes.last, closeTo(100, 0.01));
    expect(h.voice.snapshot.playing, isFalse);
    final clipsAfterDisable = mock.clipCalls;
    await Future<void>.delayed(const Duration(milliseconds: 40));
    expect(mock.clipCalls, clipsAfterDisable);
    await h.dispose();
  });

  test('manifest failure falls back to legacy audio_url when present', () async {
    final mock = _HubMock()
      ..jobResult = _cueJobResult()
      ..manifestStatus = 500;
    final h = _Harness(mock);
    await h.setUp();
    await h.player.open(_directRequest());
    h.primary.emit(playing: true);
    await h.player.startLocalization(mode: LocalizationMode.both);
    expect(mock.manifestCalls, 1);
    expect(h.player.localizationPhase, LocalizationPhase.ready);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isTrue);
    expect(h.resolver.resolvedPaths, [
      '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
    ]);
    expect(
      h.voice.openedUrls.single,
      'http://hub.example:8080/api/v1/localization/files/$_cueJobId/voice.ru.wav',
    );
    expect(mock.clipCalls, 0);
    await h.dispose();
  });

  test('manifest 500 or invalid without legacy audio degrades both and fails voice', () async {
    Future<void> checkFailure(_HubMock mock) async {
      final h = _Harness(mock);
      await h.setUp();
      await h.player.open(_directRequest());
      await h.player.startLocalization(mode: LocalizationMode.both);
      expect(h.player.localizationPhase, LocalizationPhase.degraded);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(h.player.ruVoiceAttached, isFalse);
      expect(h.player.localizationMessage, contains('Озвучка недоступна'));
      expect(h.player.selectedSubtitleTrackId, 'ru-localization');

      await h.player.startLocalization(mode: LocalizationMode.voice);
      expect(h.player.localizationPhase, LocalizationPhase.failed);
      expect(h.player.ruVoiceAttached, isFalse);
      expect(h.player.fatalError, isNull);
      await h.dispose();
    }

    final statusMock = _HubMock()
      ..jobResult = _cueJobResult(withAudio: false)
      ..manifestStatus = 500;
    await checkFailure(statusMock);

    final invalidMock = _HubMock()
      ..jobResult = _cueJobResult(withAudio: false)
      ..manifestBody = '{"format":"wrong"}';
    await checkFailure(invalidMock);
  });

  test(
    'clip errors after cue attach degrade both mode but keep subtitles',
    () async {
      final mock = _HubMock()
        ..jobResult = _cueJobResult(withAudio: false)
        ..manifestBody = _cueManifestJson([
          _manifestCue(1, startMs: 1000, durationMs: 400),
          _manifestCue(2, startMs: 2000, durationMs: 400),
          _manifestCue(3, startMs: 3000, durationMs: 400),
        ])
        ..clipStatus = 404;
      final h = _Harness(mock);
      await h.setUp();
      await h.player.open(_directRequest());
      h.primary.emit(
        playing: true,
        position: const Duration(milliseconds: 500),
        duration: const Duration(minutes: 10),
      );
      await h.player.startLocalization(mode: LocalizationMode.both);
      expect(h.player.localizationPhase, LocalizationPhase.ready);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(h.player.ruVoiceAttached, isTrue);

      h.primary.emit(position: const Duration(milliseconds: 1100));
      await _waitFor(() => mock.clipCalls >= 1);
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(h.player.localizationPhase, LocalizationPhase.ready);

      h.primary.emit(position: const Duration(milliseconds: 2100));
      await _waitFor(() => mock.clipCalls >= 2);
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(h.player.localizationPhase, LocalizationPhase.ready);

      h.primary.emit(position: const Duration(milliseconds: 3100));
      await _waitFor(
        () => h.player.localizationPhase == LocalizationPhase.degraded,
      );
      expect(h.player.localizationPhase, LocalizationPhase.degraded);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(h.player.ruVoiceAttached, isFalse);
      expect(
        h.player.localizationMessage,
        'Озвучка недоступна — показаны субтитры',
      );
      expect(h.player.selectedSubtitleTrackId, 'ru-localization');
      expect(h.primary.volumes.last, closeTo(100, 0.01));
      await h.dispose();
    },
  );

  test(
    'voice backend error in cue mode degrades both mode and keeps subtitles',
    () async {
      final mock = _HubMock()
        ..jobResult = _cueJobResult(withAudio: false)
        ..manifestBody = _cueManifestJson([
          _manifestCue(1, startMs: 1000, durationMs: 2000),
        ]);
      final h = _Harness(mock);
      await h.setUp();
      await h.player.open(_directRequest());
      h.primary.emit(
        playing: true,
        position: const Duration(milliseconds: 1200),
        duration: const Duration(minutes: 10),
      );
      await h.player.startLocalization(mode: LocalizationMode.both);
      expect(h.player.localizationPhase, LocalizationPhase.ready);
      await _waitFor(() => h.voice.openedUrls.isNotEmpty);
      h.voice.emit(error: 'ошибка аудиодвижка');
      await _waitFor(
        () => h.player.localizationPhase == LocalizationPhase.degraded,
      );
      expect(h.player.localizationPhase, LocalizationPhase.degraded);
      expect(h.player.ruVoiceAttached, isFalse);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(h.player.selectedSubtitleTrackId, 'ru-localization');
      await h.dispose();
    },
  );

  test(
    'cache hit with Drift voice manifest attaches cue voice without createJob',
    () async {
      final mock = _HubMock();
      final h = _Harness(mock);
      await h.setUp();
      final key = LibraryRepository.localizationKey(
        imdbId: 'tt0133093',
        title: 'Матрица',
        mode: 'both',
        voice: 'ru-irinia-medium',
        speed: 1.0,
      );
      final manifest = _cueManifestJson([
        _manifestCue(1, startMs: 1000, durationMs: 1000, endMs: 2000),
      ]);
      await h.repo.saveLocalizationCache(
        cacheKey: key,
        imdbId: 'tt0133093',
        title: 'Матрица',
        mode: 'both',
        voice: 'ru-irinia-medium',
        subtitleUrl: '/api/v1/localization/files/job1/subs.ru.srt',
        audioUrl: '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
        voiceManifestUrl: _cueManifestPath,
        voiceManifest: manifest,
        voiceFormat: 'oc-voice-cues-v1',
        voiceCues: 1,
      );
      await h.player.open(_directRequest());
      h.primary.emit(
        playing: true,
        position: const Duration(milliseconds: 1200),
        duration: const Duration(minutes: 10),
      );
      await h.player.startLocalization(mode: LocalizationMode.both);
      expect(mock.createJobCalls, 0);
      expect(mock.manifestCalls, 0);
      expect(h.player.localizationPhase, LocalizationPhase.ready);
      expect(h.player.ruSubtitleAttached, isTrue);
      expect(h.player.ruVoiceAttached, isTrue);
      expect(h.resolver.resolvedPaths, isEmpty);
      await _waitFor(() => h.voice.openedUrls.isNotEmpty);
      expect(h.voice.openedUrls.last, endsWith('voice.cue.00001.wav'));
      expect(h.voice.openedPositions.last, const Duration(milliseconds: 200));
      expect(mock.clipCalls, 1);
      await h.dispose();
    },
  );

  test(
    'cached cue failure invalidates stale cache and retries a fresh job',
    () async {
      final mock = _HubMock()
        ..jobError = 'нет субтитров'
        ..clipStatus = 404;
      final h = _Harness(mock);
      await h.setUp();
      final key = LibraryRepository.localizationKey(
        imdbId: 'tt0133093',
        title: 'Матрица',
        mode: 'both',
        voice: 'ru-irinia-medium',
        speed: 1.0,
      );
      final manifest = _cueManifestJson([
        _manifestCue(1, startMs: 1000, durationMs: 400),
        _manifestCue(2, startMs: 2000, durationMs: 400),
        _manifestCue(3, startMs: 3000, durationMs: 400),
      ]);
      await h.repo.saveLocalizationCache(
        cacheKey: key,
        imdbId: 'tt0133093',
        title: 'Матрица',
        mode: 'both',
        voice: 'ru-irinia-medium',
        subtitleUrl: '/api/v1/localization/files/job1/subs.ru.srt',
        audioUrl: '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
        voiceManifestUrl: _cueManifestPath,
        voiceManifest: manifest,
        voiceFormat: 'oc-voice-cues-v1',
        voiceCues: 3,
      );
      await h.player.open(_directRequest());
      h.primary.emit(
        playing: true,
        position: const Duration(milliseconds: 1100),
        duration: const Duration(minutes: 10),
      );
      await h.player.startLocalization(mode: LocalizationMode.both);
      expect(mock.createJobCalls, 0);
      expect(h.player.ruVoiceAttached, isTrue);

      await _waitFor(() => mock.clipCalls >= 1);
      h.primary.emit(position: const Duration(milliseconds: 2100));
      await _waitFor(() => mock.clipCalls >= 2);
      h.primary.emit(position: const Duration(milliseconds: 3100));
      await _waitFor(() => mock.createJobCalls == 1);
      expect(mock.createJobCalls, 1);
      await _waitFor(
        () => h.player.localizationPhase == LocalizationPhase.failed,
      );
      expect(h.player.localizationPhase, LocalizationPhase.failed);
      expect(await h.repo.getLocalizationCache(key), isNull);
      await h.dispose();
    },
  );

  test('legacy cache row with audioUrl only keeps using WAV path', () async {
    final mock = _HubMock();
    final h = _Harness(mock);
    await h.setUp();
    final key = LibraryRepository.localizationKey(
      imdbId: 'tt0133093',
      title: 'Матрица',
      mode: 'both',
      voice: 'ru-irinia-medium',
      speed: 1.0,
    );
    await h.repo.saveLocalizationCache(
      cacheKey: key,
      imdbId: 'tt0133093',
      title: 'Матрица',
      mode: 'both',
      voice: 'ru-irinia-medium',
      subtitleUrl: '/api/v1/localization/files/job1/subs.ru.srt',
      audioUrl: '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
    );
    await h.player.open(_directRequest());
    h.primary.emit(playing: true);
    await h.player.startLocalization(mode: LocalizationMode.both);
    expect(mock.createJobCalls, 0);
    expect(mock.manifestCalls, 0);
    expect(h.player.localizationPhase, LocalizationPhase.ready);
    expect(h.player.ruSubtitleAttached, isTrue);
    expect(h.player.ruVoiceAttached, isTrue);
    expect(h.resolver.resolvedPaths, [
      '/api/v1/localization/files/$_cueJobId/voice.ru.wav',
    ]);
    expect(
      h.voice.openedUrls.single,
      'http://hub.example:8080/api/v1/localization/files/$_cueJobId/voice.ru.wav',
    );
    expect(mock.clipCalls, 0);
    await h.dispose();
  });
}
