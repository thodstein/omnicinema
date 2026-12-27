import 'dart:convert';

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
}
