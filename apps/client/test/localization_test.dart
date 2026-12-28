import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/localization/localization_screen.dart';

class _MemoryStore implements HubSettingsStore {
  HubSettings value;
  _MemoryStore([this.value = const HubSettings()]);

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

Map<String, String> _jsonHeaders(http.Request request) => {
  'content-type': 'application/json; charset=utf-8',
};

Map<String, dynamic> _cueJson({
  int index = 1,
  int cueIndex = 0,
  int startMs = 1500,
  int? endMs,
  int startSample = 33075,
  int samples = 37000,
  int durationMs = 1678,
  int? bytes,
  bool trimmed = false,
  String? clip,
}) => {
  'index': index,
  'cue_index': cueIndex,
  'start_ms': startMs,
  'end_ms': endMs ?? startMs + durationMs,
  'start_sample': startSample,
  'samples': samples,
  'duration_ms': durationMs,
  'bytes': bytes ?? (44 + samples * 2),
  'trimmed': trimmed,
  'clip': clip ?? 'voice.cue.${index.toString().padLeft(5, '0')}.wav',
};

Map<String, dynamic> _manifestJson({List<Map<String, dynamic>>? cues}) => {
  'format': 'oc-voice-cues-v1',
  'version': 1,
  'job_id': 'abcdef0123456789',
  'voice': 'ru-irinia-medium',
  'speed': 1.0,
  'sample_rate': 22050,
  'channels': 1,
  'bits_per_sample': 16,
  'container': 'wav',
  'encoding': 'pcm_s16le',
  'total_duration_ms': 5400000,
  'total_speech_ms': 1234567,
  'spoken_cues': 2,
  'total_cues': 2,
  'trimmed_cues': 0,
  'total_bytes': 123456,
  'cues': cues ?? [_cueJson()],
};

void main() {
  const base = 'http://hub.example:8080';
  const connected = HubSettings(
    baseUrl: base,
    token: 'hub-token',
    mode: LocalizationMode.both,
    voice: 'ru-irinia-medium',
    speed: 1.2,
  );

  test('normalizeHubBaseUrl validates and strips api suffix', () {
    expect(
      normalizeHubBaseUrl('http://127.0.0.1:8080/'),
      'http://127.0.0.1:8080',
    );
    expect(
      normalizeHubBaseUrl('http://127.0.0.1:8080/api/v1/'),
      'http://127.0.0.1:8080',
    );
    expect(normalizeHubBaseUrl('ftp://bad'), '');
    expect(normalizeHubBaseUrl(''), '');
  });

  testWidgets('controller loads info, searches and saves settings', (
    tester,
  ) async {
    final store = _MemoryStore(connected);
    final api = LocalizationApi(
      client: MockClient((request) async {
        expect(request.headers['Authorization'], 'Bearer hub-token');
        if (request.url.path == '/api/v1/localization/config') {
          return http.Response(
            jsonEncode({
              'enabled': true,
              'target_language': 'ru',
              'default_voice': 'ru-irinia-medium',
              'voices': ['ru-irinia-medium'],
              'modes': ['subtitles', 'voice', 'both'],
              'max_cues': 3000,
              'max_subtitle_bytes': 1048576,
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        if (request.url.path == '/api/v1/subtitles/search') {
          expect(request.url.queryParameters['imdb_id'], 'tt0133093');
          return http.Response(
            jsonEncode({
              'items': [
                {
                  'id': 'opensubtitles_v3:1',
                  'source': 'opensubtitles_v3',
                  'language': 'ru',
                  'language_label': 'Русский',
                  'download_url': 'https://subs.example/ru.srt',
                  'release_name': 'Matrix RUS',
                  'file_name': 'matrix.ru.srt',
                  'encoding': 'UTF-8',
                },
                {
                  'id': 'opensubtitles_v3:2',
                  'source': 'opensubtitles_v3',
                  'language': 'en',
                  'language_label': 'Английский',
                  'download_url': 'https://subs.example/en.srt',
                  'release_name': 'Matrix ENG',
                },
              ],
              'total': 2,
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        return http.Response(
          '{"error":"not found"}',
          404,
          headers: _jsonHeaders(request),
        );
      }),
    );
    final controller = LocalizationController(api: api, store: store);
    await controller.init();
    expect(controller.initialized, isTrue);
    expect(controller.info?.enabled, isTrue);
    expect(controller.settings.baseUrl, base);

    await controller.searchSubtitles(imdbId: 'tt0133093', title: 'Matrix');
    expect(controller.candidates, hasLength(2));
    expect(controller.selectedCandidate?.language, 'ru');
    expect(controller.error, isNull);

    // Validation: empty URL/token rejected.
    expect(
      await controller.saveSettings(
        const HubSettings(baseUrl: 'bad', token: ''),
      ),
      isFalse,
    );
    expect(controller.error, isNotNull);

    expect(
      await controller.saveSettings(
        controller.settings.copyWith(
          mode: LocalizationMode.subtitles,
          speed: 1.5,
        ),
      ),
      isTrue,
    );
    expect(store.value.mode, LocalizationMode.subtitles);
    expect(controller.settings.speed, 1.5);
    controller.dispose();
  });

  testWidgets('controller runs async localization job and loads preview', (
    tester,
  ) async {
    var polls = 0;
    final store = _MemoryStore(connected);
    final api = LocalizationApi(
      client: MockClient((request) async {
        if (request.url.path == '/api/v1/localization/config') {
          return http.Response(
            jsonEncode({
              'enabled': true,
              'target_language': 'ru',
              'voices': ['ru-irinia-medium'],
              'modes': ['subtitles', 'voice', 'both'],
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        if (request.url.path == '/api/v1/localization/jobs' &&
            request.method == 'POST') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          expect(body['mode'], 'both');
          expect(body['voice'], 'ru-irinia-medium');
          expect(body['speed'], 1.2);
          return http.Response(
            jsonEncode({
              'id': 'abcdef0123456789',
              'status': 'queued',
              'progress': 0,
              'stage': 'В очереди',
            }),
            202,
            headers: _jsonHeaders(request),
          );
        }
        if (request.url.path == '/api/v1/localization/jobs/abcdef0123456789') {
          polls++;
          if (polls < 2) {
            return http.Response(
              jsonEncode({
                'id': 'abcdef0123456789',
                'status': 'synthesizing',
                'progress': 70,
                'stage': 'Синтез голоса',
              }),
              200,
              headers: _jsonHeaders(request),
            );
          }
          return http.Response(
            jsonEncode({
              'id': 'abcdef0123456789',
              'status': 'done',
              'progress': 100,
              'stage': 'Готово',
              'result': {
                'mode': 'both',
                'target_language': 'ru',
                'source_language': 'en',
                'cues': 2,
                'translated': true,
                'subtitle_format': 'vtt',
                'subtitle_url':
                    '/api/v1/localization/files/abcdef0123456789/subs.ru.vtt',
                'audio_url':
                    '/api/v1/localization/files/abcdef0123456789/voice.ru.wav',
                'audio_format': 'wav',
                'voice': 'ru-irinia-medium',
                'speed': 1.2,
                'duration_seconds': 5.5,
              },
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        if (request.url.path ==
            '/api/v1/localization/files/abcdef0123456789/subs.ru.vtt') {
          return http.Response.bytes(
            utf8.encode(
              'WEBVTT\n\n1\n00:00:01.000 --> 00:00:03.000\nПривет, мир\n',
            ),
            200,
            headers: {'content-type': 'text/vtt; charset=utf-8'},
          );
        }
        return http.Response('{"error":"not found"}', 404);
      }),
    );
    final controller = LocalizationController(api: api, store: store);
    await controller.init();
    await controller.startJob(imdbId: 'tt0133093', title: 'Matrix');
    expect(controller.job?.id, 'abcdef0123456789');
    expect(controller.jobBusy, isTrue);

    await tester.pump(const Duration(milliseconds: 700));
    await tester.pump(const Duration(milliseconds: 700));
    await tester.pump(const Duration(milliseconds: 700));
    for (var i = 0; i < 20 && controller.subtitlePreview == null; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(controller.job?.isDone, isTrue);
    expect(controller.jobBusy, isFalse);
    expect(controller.job?.result?.audioUrl, contains('voice.ru.wav'));
    expect(controller.subtitlePreview, contains('Привет, мир'));
    expect(controller.error, isNull);
    controller.dispose();
  });

  testWidgets('LocalizationScreen renders sections and search results', (
    tester,
  ) async {
    final store = _MemoryStore(connected);
    final api = LocalizationApi(
      client: MockClient((request) async {
        if (request.url.path == '/api/v1/localization/config') {
          return http.Response(
            jsonEncode({
              'enabled': true,
              'target_language': 'ru',
              'voices': ['ru-irinia-medium'],
              'modes': ['subtitles', 'voice', 'both'],
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        if (request.url.path == '/api/v1/subtitles/search') {
          return http.Response(
            jsonEncode({
              'items': [
                {
                  'id': 'p:1',
                  'source': 'opensubtitles_v3',
                  'language': 'ru',
                  'language_label': 'Русский',
                  'download_url': 'https://subs.example/ru.srt',
                  'release_name': 'Matrix RUS',
                },
              ],
              'total': 1,
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        return http.Response(
          '{"error":"not found"}',
          404,
          headers: _jsonHeaders(request),
        );
      }),
    );
    final controller = LocalizationController(api: api, store: store);
    await controller.init();
    await tester.pumpWidget(
      MaterialApp(home: LocalizationScreen(controller: controller)),
    );
    await tester.pumpAndSettle();
    expect(find.text('RU-локализация'), findsOneWidget);
    expect(find.text('Подключение к Go Hub'), findsOneWidget);
    expect(find.text('Поиск субтитров'), findsOneWidget);

    await tester.ensureVisible(
      find.widgetWithText(OutlinedButton, 'Найти субтитры'),
    );
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, 'Название фильма/сериала'),
      'Matrix',
    );
    await tester.ensureVisible(
      find.widgetWithText(OutlinedButton, 'Найти субтитры'),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(OutlinedButton, 'Найти субтитры'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Matrix RUS'), findsOneWidget);

    await tester.scrollUntilVisible(
      find.text('Режим локализации'),
      400,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    expect(find.text('Режим локализации'), findsOneWidget);
    expect(find.text('Субтитры + голос'), findsOneWidget);
    controller.dispose();
  });

  test('parses new LocalizationResult and LocalizationInfo fields', () {
    final result = LocalizationResult.fromJson({
      'mode': 'both',
      'target_language': 'ru',
      'source_language': 'en',
      'cues': 5,
      'translated': true,
      'subtitle_url': '/api/v1/localization/files/abcdef0123456789/subs.ru.vtt',
      'audio_url': '/api/v1/localization/files/abcdef0123456789/voice.ru.wav',
      'voice_manifest_url':
          '/api/v1/localization/files/abcdef0123456789/voice.cues.json',
      'voice_manifest_format': 'oc-voice-cues-v1',
      'voice_cues': 4,
    });
    expect(result.hasVoiceManifest, isTrue);
    expect(result.voiceManifestUrl, endsWith('voice.cues.json'));
    expect(result.voiceManifestFormat, 'oc-voice-cues-v1');
    expect(result.voiceCues, 4);
    expect(result.hasAudio, isTrue);

    final legacy = LocalizationResult.fromJson({
      'mode': 'voice',
      'audio_url': '/api/v1/localization/files/abcdef0123456789/voice.ru.wav',
    });
    expect(legacy.hasVoiceManifest, isFalse);
    expect(legacy.voiceCues, 0);

    final info = LocalizationInfo.fromJson({
      'enabled': true,
      'target_language': 'ru',
      'voices': ['ru-irinia-medium'],
      'modes': ['subtitles', 'voice', 'both'],
      'voice_streaming': true,
      'voice_manifest_format': 'oc-voice-cues-v1',
      'translation_engine': 'bergamot',
      'translation_fallback': true,
    });
    expect(info.voiceStreaming, isTrue);
    expect(info.voiceManifestFormat, 'oc-voice-cues-v1');
    expect(info.translationEngine, 'bergamot');
    expect(info.translationFallback, isTrue);
  });

  test('VoiceCueManifest parses cues, activeAt/nextAt and clip paths', () {
    final manifest = VoiceCueManifest.parse(
      jsonEncode(
        _manifestJson(
          cues: [
            _cueJson(index: 1, startMs: 1000, endMs: 2000, durationMs: 1000),
            _cueJson(index: 2, startMs: 3000, endMs: 4000, durationMs: 1000),
          ],
        ),
      ),
    );
    expect(manifest.jobId, 'abcdef0123456789');
    expect(manifest.sampleRate, 22050);
    expect(manifest.channels, 1);
    expect(manifest.cues, hasLength(2));
    expect(manifest.cues.first.clip, 'voice.cue.00001.wav');
    expect(
      manifest.clipPath('voice.cue.00001.wav'),
      '/api/v1/localization/files/abcdef0123456789/voice.cue.00001.wav',
    );
    expect(
      manifest.cues.first.clipPath('abcdef0123456789'),
      '/api/v1/localization/files/abcdef0123456789/voice.cue.00001.wav',
    );
    expect(
      VoiceCueManifest.clipPathFor('abcdef0123456789', 'voice.cue.00002.wav'),
      '/api/v1/localization/files/abcdef0123456789/voice.cue.00002.wav',
    );

    expect(manifest.activeAt(const Duration(milliseconds: 999)), isNull);
    expect(manifest.activeAt(const Duration(milliseconds: 1000))?.index, 1);
    expect(manifest.activeAt(const Duration(milliseconds: 1999))?.index, 1);
    expect(manifest.activeAt(const Duration(milliseconds: 2000)), isNull);
    expect(manifest.activeAt(const Duration(milliseconds: 2999)), isNull);
    expect(manifest.activeAt(const Duration(milliseconds: 3000))?.index, 2);
    expect(manifest.activeAt(const Duration(milliseconds: 4000)), isNull);

    expect(manifest.nextAt(const Duration(milliseconds: 500))?.index, 1);
    expect(manifest.nextAt(const Duration(milliseconds: 1000))?.index, 2);
    expect(manifest.nextAt(const Duration(milliseconds: 2500))?.index, 2);
    expect(manifest.nextAt(const Duration(milliseconds: 4000)), isNull);

    // Clip playback window ends after durationMs even if end_ms is later.
    final shortClip = VoiceCueManifest.parse(
      jsonEncode(
        _manifestJson(
          cues: [
            _cueJson(index: 1, startMs: 1000, endMs: 3000, durationMs: 500),
          ],
        ),
      ),
    );
    expect(shortClip.activeAt(const Duration(milliseconds: 1400))?.index, 1);
    expect(shortClip.activeAt(const Duration(milliseconds: 1500)), isNull);
  });

  test('VoiceCueManifest rejects malformed manifests with Russian errors', () {
    void expectInvalid(Map<String, dynamic> json, [String? substring]) {
      expect(
        () => VoiceCueManifest.fromJson(json),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            substring == null ? isNotEmpty : contains(substring),
          ),
        ),
      );
    }

    expectInvalid({..._manifestJson(), 'format': 'other'}, 'формат');
    expectInvalid({..._manifestJson(), 'version': 2}, 'версия');
    expectInvalid({..._manifestJson(), 'job_id': 'not-a-job'}, 'идентификатор');
    expectInvalid({..._manifestJson(), 'sample_rate': 4000}, 'диапазона');
    expectInvalid({..._manifestJson(), 'channels': 2}, 'моно');
    expectInvalid({..._manifestJson(), 'bits_per_sample': 8}, '16-бит');
    expectInvalid(
      _manifestJson(cues: [_cueJson(clip: '../evil.wav')]),
      'имя клипа',
    );
    expectInvalid(
      _manifestJson(
        cues: [
          _cueJson(index: 1),
          _cueJson(index: 2, startMs: 5000, clip: 'voice.cue.00001.wav'),
        ],
      ),
      'Дублирующийся',
    );
    expectInvalid(
      _manifestJson(cues: [_cueJson(index: 1, samples: 0, bytes: 44)]),
      'samples',
    );
    expectInvalid(_manifestJson(cues: [_cueJson(bytes: 100)]), 'размер клипа');
    expectInvalid(
      _manifestJson(cues: [_cueJson(index: 1, durationMs: 0)]),
      'duration_ms',
    );
    expectInvalid(
      _manifestJson(
        cues: [
          _cueJson(index: 1, startMs: 2000, endMs: 3000),
          _cueJson(index: 2, startMs: 1500, endMs: 2500),
        ],
      ),
      'убывает',
    );
    expectInvalid(
      _manifestJson(
        cues: [
          _cueJson(index: 1, startMs: 1000, endMs: 3000, durationMs: 1500),
          _cueJson(index: 2, startMs: 2000, endMs: 4000, durationMs: 1000),
        ],
      ),
      'перекрываются',
    );

    // Overlapping source subtitle lines are valid when the actual clips do not
    // overlap (backend trims clips to the next cue).
    final overlappingSource = VoiceCueManifest.parse(
      jsonEncode(
        _manifestJson(
          cues: [
            _cueJson(index: 1, startMs: 1000, endMs: 4000, durationMs: 800),
            _cueJson(index: 2, startMs: 2000, endMs: 5000, durationMs: 900),
          ],
        ),
      ),
    );
    expect(overlappingSource.cues, hasLength(2));
    expect(
      overlappingSource.activeAt(const Duration(milliseconds: 2500))?.index,
      2,
    );

    // Cue limit 20000 enforced before iterating items.
    final tooMany = Map<String, dynamic>.from(_manifestJson());
    tooMany['cues'] = List<Map<String, dynamic>>.filled(
      VoiceCueManifest.maxCues + 1,
      const {},
    );
    expectInvalid(tooMany, 'Слишком много реплик');

    expect(
      () => VoiceCueManifest.parse('not json'),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('повреждён'),
        ),
      ),
    );
    expect(
      () => VoiceCueManifest.parse(' ' * (VoiceCueManifest.maxBytes + 1)),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('размера'),
        ),
      ),
    );
  });

  test('fetchArtifactBytes sends Bearer and enforces size limits', () async {
    const settings = HubSettings(
      baseUrl: 'http://hub.example:8080',
      token: 'hub-token',
    );
    final seen = <String>[];
    final api = LocalizationApi(
      client: MockClient((request) async {
        seen.add('${request.method} ${request.url.path}');
        expect(request.headers['Authorization'], 'Bearer hub-token');
        if (request.url.path.endsWith('ok.wav')) {
          final bytes = Uint8List.fromList([1, 2, 3, 4]);
          return http.Response.bytes(
            bytes,
            200,
            headers: {'content-length': '${bytes.length}'},
          );
        }
        if (request.url.path.endsWith('big.wav')) {
          return http.Response.bytes(
            Uint8List(100),
            200,
            headers: {'content-length': '100'},
          );
        }
        if (request.url.path.endsWith('declared.wav')) {
          return http.Response.bytes(
            Uint8List(4),
            200,
            headers: {'content-length': '100'},
          );
        }
        if (request.url.path.endsWith('missing.wav')) {
          return http.Response(
            jsonEncode({'error': 'Файл не найден'}),
            404,
            headers: _jsonHeaders(request),
          );
        }
        return http.Response('{"error":"not found"}', 404);
      }),
    );

    final ok = await api.fetchArtifactBytes(
      settings,
      '/api/v1/localization/files/abcdef0123456789/ok.wav',
    );
    expect(ok, [1, 2, 3, 4]);
    expect(seen.single, startsWith('GET /api/v1/localization/files/'));

    await expectLater(
      api.fetchArtifactBytes(
        settings,
        '/api/v1/localization/files/abcdef0123456789/big.wav',
        maxBytes: 32,
      ),
      throwsA(
        isA<LocalizationApiException>().having(
          (e) => e.message,
          'message',
          contains('размер'),
        ),
      ),
    );
    await expectLater(
      api.fetchArtifactBytes(
        settings,
        '/api/v1/localization/files/abcdef0123456789/declared.wav',
        maxBytes: 32,
      ),
      throwsA(
        isA<LocalizationApiException>().having(
          (e) => e.message,
          'message',
          contains('размер'),
        ),
      ),
    );
    await expectLater(
      api.fetchArtifactBytes(
        settings,
        '/api/v1/localization/files/abcdef0123456789/missing.wav',
      ),
      throwsA(
        isA<LocalizationApiException>()
            .having((e) => e.statusCode, 'statusCode', 404)
            .having((e) => e.message, 'message', 'Файл не найден'),
      ),
    );
  });

  testWidgets('LocalizationScreen result shows cue voice manifest and engine', (
    tester,
  ) async {
    final store = _MemoryStore(connected);
    final api = LocalizationApi(
      client: MockClient((request) async {
        if (request.url.path == '/api/v1/localization/config') {
          return http.Response(
            jsonEncode({
              'enabled': true,
              'target_language': 'ru',
              'voices': ['ru-irinia-medium'],
              'modes': ['subtitles', 'voice', 'both'],
              'translation_engine': 'bergamot',
            }),
            200,
            headers: _jsonHeaders(request),
          );
        }
        return http.Response('{"error":"not found"}', 404);
      }),
    );
    final controller = LocalizationController(api: api, store: store);
    await controller.init();
    controller.job = const LocalizationJob(
      id: 'abcdef0123456789',
      status: 'done',
      progress: 100,
      stage: 'Готово',
      result: LocalizationResult(
        mode: 'both',
        targetLanguage: 'ru',
        sourceLanguage: 'en',
        cues: 5,
        translated: true,
        subtitleUrl: '/api/v1/localization/files/abcdef0123456789/subs.ru.vtt',
        audioUrl: '/api/v1/localization/files/abcdef0123456789/voice.ru.wav',
        voiceManifestUrl:
            '/api/v1/localization/files/abcdef0123456789/voice.cues.json',
        voiceManifestFormat: 'oc-voice-cues-v1',
        voiceCues: 4,
      ),
    );
    await tester.pumpWidget(
      MaterialApp(home: LocalizationScreen(controller: controller)),
    );
    await tester.pumpAndSettle();
    final scrollable = find.byType(Scrollable).first;
    await tester.scrollUntilVisible(
      find.textContaining('Озвучка: по репликам'),
      500,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    expect(find.text('Озвучка: по репликам (4 клипов)'), findsOneWidget);
    expect(find.textContaining('voice.cues.json'), findsOneWidget);
    expect(find.text('Копировать ссылку манифеста'), findsOneWidget);
    expect(find.textContaining('WAV (совместимость)'), findsOneWidget);
    expect(find.textContaining('Переводчик: bergamot'), findsOneWidget);
    controller.dispose();
  });
}
