import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_program_search_sheet.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';

import 'support/player_fakes.dart';

const HubSettings _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

DateTime get _now => DateTime(2027, 1, 2, 12, 0);

class _SearchServer {
  _SearchServer({
    List<Map<String, dynamic>>? channels,
    List<Map<String, dynamic>>? items,
  }) : channels = channels ?? <Map<String, dynamic>>[],
       items = items ?? <Map<String, dynamic>>[];

  final List<Map<String, dynamic>> channels;
  List<Map<String, dynamic>> items;
  int status = 200;
  String error = '';
  bool throwNetwork = false;
  final List<Uri> searchRequests = <Uri>[];
  final List<String?> authHeaders = <String?>[];

  MockClient get client => MockClient((request) async {
    if (request.url.path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': false,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': <String>['ru-irinia-medium'],
          'modes': <String>['subtitles'],
        }),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    if (request.url.path == '/api/v1/iptv/channels') {
      return http.Response(
        jsonEncode({'channels': channels, 'total': channels.length}),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    if (request.url.path == '/api/v1/iptv/programs/search') {
      searchRequests.add(request.url);
      authHeaders.add(request.headers['Authorization']);
      if (throwNetwork) throw http.ClientException('offline');
      if (status != 200) {
        return http.Response(
          jsonEncode({'error': error}),
          status,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      return http.Response(
        jsonEncode({'items': items, 'total': items.length}),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    return http.Response('{}', 404);
  });
}

Future<IptvController> _makeController(
  _SearchServer server, {
  DateTime Function()? clock,
  HubSettings settings = _settings,
}) async {
  final client = server.client;
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(settings),
  );
  await hub.init();
  final controller = IptvController(
    api: IptvApi(client: client),
    hub: hub,
    clock: clock,
  );
  await controller.init();
  addTearDown(controller.dispose);
  addTearDown(hub.dispose);
  return controller;
}

Map<String, dynamic> _channelJson({
  String id = 'ch1',
  String name = 'Первый',
  String group = 'Федеральные',
}) {
  final start = _now.subtract(const Duration(minutes: 10));
  final stop = _now.add(const Duration(minutes: 20));
  return <String, dynamic>{
    'id': id,
    'name': name,
    'group': group,
    'streams': <Map<String, dynamic>>[
      <String, dynamic>{
        'url': 'https://tv.example/$id.m3u8',
        'source': 'primary',
        'priority': 1,
      },
    ],
    'current_program': <String, dynamic>{
      'title': 'Сейчас в эфире',
      'start': start.toIso8601String(),
      'stop': stop.toIso8601String(),
    },
  };
}

Map<String, dynamic> _hitJson({
  required String channelId,
  required String channelName,
  required String title,
  DateTime? start,
  DateTime? stop,
  String description = '',
}) {
  return <String, dynamic>{
    'channel_id': channelId,
    'channel_name': channelName,
    'title': title,
    if (description.isNotEmpty) 'description': description,
    if (start != null) 'start': start.toIso8601String(),
    if (stop != null) 'stop': stop.toIso8601String(),
  };
}

List<Map<String, dynamic>> _defaultHits() => <Map<String, dynamic>>[
  _hitJson(
    channelId: 'ch1',
    channelName: 'Первый',
    title: 'Вечерние новости',
    start: DateTime(2027, 1, 2, 19, 0),
    stop: DateTime(2027, 1, 2, 20, 0),
    description: 'Подробный обзор событий дня',
  ),
  _hitJson(
    channelId: 'missing',
    channelName: 'Неизвестный канал',
    title: 'Ночной сеанс',
    start: DateTime(2027, 1, 3, 1, 0),
    stop: DateTime(2027, 1, 3, 2, 30),
  ),
];

Future<List<PlaybackRequest>> _pumpScreen(
  WidgetTester tester, {
  required IptvController controller,
  Size size = const Size(1280, 900),
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  final played = <PlaybackRequest>[];
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: IptvScreen(
        controller: controller,
        clock: () => _now,
        onPlay: (request) async => played.add(request),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return played;
}

Future<void> _pumpDebounce(WidgetTester tester) async {
  await tester.pump(const Duration(milliseconds: 360));
  await tester.pump();
  await tester.pump();
}

Future<void> _openSearchSheet(WidgetTester tester) async {
  await tester.tap(find.byKey(const ValueKey('iptv-program-search-button')));
  await tester.pumpAndSettle();
}

void main() {
  group('formatProgramHitRange / programFromProgramHit', () {
    test('formats HH:mm–HH:mm and adds date when day differs', () {
      final now = DateTime(2027, 1, 2, 12, 0);
      expect(
        formatProgramHitRange(
          DateTime(2027, 1, 2, 19, 0),
          DateTime(2027, 1, 2, 20, 30),
          now,
        ),
        '19:00–20:30',
      );
      expect(
        formatProgramHitRange(
          DateTime(2027, 1, 3, 1, 0),
          DateTime(2027, 1, 3, 2, 30),
          now,
        ),
        '03.01 01:00–02:30',
      );
      expect(
        formatProgramHitRange(
          DateTime(2027, 1, 2, 23, 0),
          DateTime(2027, 1, 3, 0, 30),
          now,
        ),
        '23:00–03.01 00:30',
      );
      expect(formatProgramHitRange(null, null, now), '');
      expect(
        formatProgramHitRange(DateTime(2027, 1, 2, 12, 0), null, now),
        '12:00',
      );
      expect(
        formatProgramHitRange(null, DateTime(2027, 1, 4, 9, 5), now),
        '04.01 09:05',
      );
    });

    test('builds IptvProgram only for complete valid ranges', () {
      final start = DateTime(2027, 1, 2, 19, 0);
      final stop = DateTime(2027, 1, 2, 20, 0);
      final program = programFromProgramHit(
        ProgramHit(
          channelId: 'ch1',
          channelName: 'Первый',
          title: 'Вечерние новости',
          description: 'Обзор',
          start: start,
          stop: stop,
        ),
      );
      expect(program, isNotNull);
      expect(program!.title, 'Вечерние новости');
      expect(program.description, 'Обзор');
      expect(program.start, start);
      expect(program.stop, stop);

      expect(
        programFromProgramHit(
          const ProgramHit(channelId: 'ch1', title: 'Без времени'),
        ),
        isNull,
      );
      expect(
        programFromProgramHit(
          ProgramHit(
            channelId: 'ch1',
            title: 'Нулевая длительность',
            start: start,
            stop: start,
          ),
        ),
        isNull,
      );
    });
  });

  group('IptvController.searchPrograms', () {
    test('sends query/limit/auth and returns parsed hits', () async {
      final server = _SearchServer(
        channels: <Map<String, dynamic>>[_channelJson()],
        items: _defaultHits(),
      );
      final controller = await _makeController(server, clock: () => _now);

      final hits = await controller.searchPrograms('  новости ', limit: 5);
      expect(server.searchRequests, hasLength(1));
      final uri = server.searchRequests.single;
      expect(uri.path, '/api/v1/iptv/programs/search');
      expect(uri.queryParameters['q'], 'новости');
      expect(uri.queryParameters['limit'], '5');
      expect(server.authHeaders.single, 'Bearer hub-token');

      expect(hits, hasLength(2));
      expect(hits.first.channelId, 'ch1');
      expect(hits.first.channelName, 'Первый');
      expect(hits.first.title, 'Вечерние новости');
      expect(hits.first.description, 'Подробный обзор событий дня');
      expect(hits.first.start!.toLocal(), DateTime(2027, 1, 2, 19, 0));
      expect(hits.first.stop!.toLocal(), DateTime(2027, 1, 2, 20, 0));
      expect(hits.last.channelId, 'missing');
      expect(hits.last.title, 'Ночной сеанс');

      // Empty query never hits the network.
      expect(await controller.searchPrograms('   '), isEmpty);
      expect(server.searchRequests, hasLength(1));

      // Limits are clamped to 1..100 by the API client.
      await controller.searchPrograms('новости', limit: 500);
      expect(server.searchRequests.last.queryParameters['limit'], '100');
      await controller.searchPrograms('новости', limit: 0);
      expect(server.searchRequests.last.queryParameters['limit'], '1');
    });

    test('maps server and network errors to HubApiException', () async {
      final server = _SearchServer(
        channels: <Map<String, dynamic>>[_channelJson()],
        items: _defaultHits(),
      );
      final controller = await _makeController(server, clock: () => _now);

      server
        ..status = 502
        ..error = 'не удалось выполнить поиск по программам передач';
      await expectLater(
        controller.searchPrograms('новости'),
        throwsA(
          isA<HubApiException>()
              .having(
                (e) => e.message,
                'message',
                'не удалось выполнить поиск по программам передач',
              )
              .having((e) => e.statusCode, 'statusCode', 502),
        ),
      );

      server
        ..status = 200
        ..error = ''
        ..throwNetwork = true;
      await expectLater(
        controller.searchPrograms('новости'),
        throwsA(
          isA<HubApiException>().having(
            (e) => e.message,
            'message',
            'Не удалось выполнить поиск по программам',
          ),
        ),
      );
    });

    test('fails honestly when Hub connection is not configured', () async {
      final server = _SearchServer();
      final controller = await _makeController(
        server,
        clock: () => _now,
        settings: const HubSettings(
          baseUrl: 'http://hub.example:8080',
          token: '',
          mode: LocalizationMode.off,
        ),
      );
      await expectLater(
        controller.searchPrograms('новости'),
        throwsA(
          isA<HubApiException>().having(
            (e) => e.message,
            'message',
            'Сначала настройте подключение к Hub',
          ),
        ),
      );
      expect(server.searchRequests, isEmpty);
    });
  });

  group('EPG program search UI', () {
    testWidgets('debounces query, renders results and plays selected channel', (
      tester,
    ) async {
      final server = _SearchServer(
        channels: <Map<String, dynamic>>[_channelJson()],
        items: _defaultHits(),
      );
      final controller = await _makeController(server, clock: () => _now);
      final played = await _pumpScreen(tester, controller: controller);

      await _openSearchSheet(tester);
      final field = find.byKey(const ValueKey('iptv-program-search-field'));
      expect(field, findsOneWidget);
      expect(tester.widget<TextField>(field).autofocus, isTrue);
      expect(
        find.byKey(const ValueKey('iptv-program-search-hint')),
        findsOneWidget,
      );
      expect(find.text('Введите название передачи или канал'), findsOneWidget);

      await tester.enterText(field, 'нов');
      await tester.pump();
      expect(server.searchRequests, isEmpty);
      await tester.pump(const Duration(milliseconds: 100));
      expect(server.searchRequests, isEmpty);

      await tester.enterText(field, 'новости');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(server.searchRequests, isEmpty);
      await tester.pump(const Duration(milliseconds: 60));
      await tester.pump();
      await tester.pump();
      expect(server.searchRequests, hasLength(1));
      expect(server.searchRequests.single.queryParameters['q'], 'новости');

      final firstTile = find.byKey(
        const ValueKey('iptv-program-search-result-0'),
      );
      final secondTile = find.byKey(
        const ValueKey('iptv-program-search-result-1'),
      );
      expect(firstTile, findsOneWidget);
      expect(secondTile, findsOneWidget);
      expect(
        find.descendant(of: firstTile, matching: find.text('Первый')),
        findsOneWidget,
      );
      expect(
        find.descendant(of: firstTile, matching: find.text('Вечерние новости')),
        findsOneWidget,
      );
      expect(
        find.descendant(of: firstTile, matching: find.text('19:00–20:00')),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: firstTile,
          matching: find.text('Подробный обзор событий дня'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: secondTile,
          matching: find.text('Неизвестный канал'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(of: secondTile, matching: find.text('Ночной сеанс')),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: secondTile,
          matching: find.text('03.01 01:00–02:30'),
        ),
        findsOneWidget,
      );

      // Tapping a result opens the existing channel programme sheet with a
      // «Смотреть канал» action.
      await tester.tap(firstTile);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('program-play-button')), findsOneWidget);
      expect(find.text('Смотреть канал'), findsOneWidget);
      expect(find.text('Далее'), findsOneWidget);
      expect(find.text('Вечерние новости'), findsWidgets);

      await tester.tap(find.byKey(const ValueKey('program-play-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-program-search-field')),
        findsNothing,
      );
      expect(played, hasLength(1));
      expect(
        played.single.sources.first.playUrl,
        'https://tv.example/ch1.m3u8',
      );
      expect(tester.takeException(), isNull);

      // Missing channel: details sheet shows info and no play button; Back
      // closes the details sheet, then the search sheet.
      await _openSearchSheet(tester);
      await tester.enterText(
        find.byKey(const ValueKey('iptv-program-search-field')),
        'ночной',
      );
      await _pumpDebounce(tester);
      await tester.tap(
        find.byKey(const ValueKey('iptv-program-search-result-1')),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-program-search-details')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-channel-missing')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-watch-button')),
        findsNothing,
      );
      expect(find.textContaining('Канал не найден'), findsOneWidget);
      expect(find.text('03.01 01:00–02:30'), findsWidgets);
      await tester.tap(
        find.byKey(const ValueKey('iptv-program-search-details-close')),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-program-search-details')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-field')),
        findsOneWidget,
      );

      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-program-search-field')),
        findsNothing,
      );
      expect(find.text('IPTV и EPG'), findsOneWidget);
    });

    testWidgets('empty results, error state and retry work', (tester) async {
      final server = _SearchServer(
        channels: <Map<String, dynamic>>[_channelJson()],
        items: <Map<String, dynamic>>[],
      );
      final controller = await _makeController(server, clock: () => _now);
      await _pumpScreen(tester, controller: controller);
      await _openSearchSheet(tester);

      final field = find.byKey(const ValueKey('iptv-program-search-field'));
      await tester.enterText(field, 'футбол');
      await _pumpDebounce(tester);
      expect(server.searchRequests, hasLength(1));
      expect(
        find.byKey(const ValueKey('iptv-program-search-empty')),
        findsOneWidget,
      );
      expect(find.text('Программы не найдены'), findsOneWidget);

      // Server error → error state with retry.
      server
        ..status = 502
        ..error = 'не удалось выполнить поиск по программам передач';
      await tester.enterText(field, 'теннис');
      await _pumpDebounce(tester);
      expect(server.searchRequests, hasLength(2));
      expect(
        find.byKey(const ValueKey('iptv-program-search-error')),
        findsOneWidget,
      );
      expect(find.text('Не удалось выполнить поиск'), findsOneWidget);
      expect(
        find.text('не удалось выполнить поиск по программам передач'),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-retry')),
        findsOneWidget,
      );

      // Retry succeeds and renders results for the same query.
      server
        ..status = 200
        ..error = ''
        ..items = _defaultHits();
      await tester.tap(find.byKey(const ValueKey('iptv-program-search-retry')));
      await tester.pump();
      await tester.pump();
      expect(server.searchRequests, hasLength(3));
      expect(server.searchRequests.last.queryParameters['q'], 'теннис');
      expect(
        find.byKey(const ValueKey('iptv-program-search-error')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-result-0')),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    });

    testWidgets(
      'found channel with incomplete time shows info sheet and «Смотреть канал»',
      (tester) async {
        final server = _SearchServer(
          channels: <Map<String, dynamic>>[_channelJson()],
          items: <Map<String, dynamic>>[
            _hitJson(
              channelId: 'ch1',
              channelName: 'Первый',
              title: 'Программа без времени',
            ),
          ],
        );
        final controller = await _makeController(server, clock: () => _now);
        final played = await _pumpScreen(tester, controller: controller);
        await _openSearchSheet(tester);
        await tester.enterText(
          find.byKey(const ValueKey('iptv-program-search-field')),
          'программа',
        );
        await _pumpDebounce(tester);
        await tester.tap(
          find.byKey(const ValueKey('iptv-program-search-result-0')),
        );
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('iptv-program-search-details')),
          findsOneWidget,
        );
        expect(
          find.byKey(const ValueKey('iptv-program-search-channel-missing')),
          findsNothing,
        );
        final watch = find.byKey(
          const ValueKey('iptv-program-search-watch-button'),
        );
        expect(watch, findsOneWidget);
        await tester.tap(watch);
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('iptv-program-search-field')),
          findsNothing,
        );
        expect(played, hasLength(1));
        expect(
          played.single.sources.first.playUrl,
          'https://tv.example/ch1.m3u8',
        );
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets('TV 1280x720: chip opens sheet, no overflow, Back closes', (
      tester,
    ) async {
      final server = _SearchServer(
        channels: <Map<String, dynamic>>[_channelJson()],
        items: <Map<String, dynamic>>[
          _hitJson(
            channelId: 'ch1',
            channelName: 'Очень длинное название федерального канала',
            title: 'Очень длинное название передачи для проверки вёрстки на телевизоре',
            start: DateTime(2027, 1, 2, 18, 0),
            stop: DateTime(2027, 1, 2, 21, 0),
            description:
                'Длинное описание передачи, которое должно обрезаться '
                'многоточием и не вызывать переполнение на экране 1280x720.',
          ),
          _hitJson(
            channelId: 'missing',
            channelName: 'Второй канал',
            title: 'Вторая передача',
            start: DateTime(2027, 1, 3, 8, 0),
            stop: DateTime(2027, 1, 3, 9, 30),
          ),
        ],
      );
      final controller = await _makeController(server, clock: () => _now);
      await _pumpScreen(
        tester,
        controller: controller,
        size: const Size(1280, 720),
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-chip')),
        findsOneWidget,
      );
      expect(find.text('Поиск по программам'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('iptv-program-search-chip')));
      await tester.pumpAndSettle();
      final field = find.byKey(const ValueKey('iptv-program-search-field'));
      expect(field, findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.enterText(field, 'передача');
      await _pumpDebounce(tester);
      expect(
        find.byKey(const ValueKey('iptv-program-search-result-0')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('iptv-program-search-result-1')),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
      // D-Pad arrow keys do not break the sheet.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pump();
      expect(tester.takeException(), isNull);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-program-search-field')),
        findsNothing,
      );
      expect(tester.takeException(), isNull);
    });

    testWidgets(
      'narrow 360 px screen renders program search without overflow',
      (tester) async {
        final server = _SearchServer(
          channels: <Map<String, dynamic>>[_channelJson()],
          items: <Map<String, dynamic>>[
            _hitJson(
              channelId: 'ch1',
              channelName: 'Очень длинное название канала',
              title: 'Очень длинное название передачи',
              start: DateTime(2027, 1, 2, 18, 0),
              stop: DateTime(2027, 1, 2, 19, 0),
              description: 'Описание передачи для узкого экрана',
            ),
          ],
        );
        final controller = await _makeController(server, clock: () => _now);
        await _pumpScreen(
          tester,
          controller: controller,
          size: const Size(360, 640),
        );
        await _openSearchSheet(tester);
        await tester.enterText(
          find.byKey(const ValueKey('iptv-program-search-field')),
          'передача',
        );
        await _pumpDebounce(tester);
        expect(
          find.byKey(const ValueKey('iptv-program-search-result-0')),
          findsOneWidget,
        );
        expect(tester.takeException(), isNull);
        await tester.tap(
          find.byKey(const ValueKey('iptv-program-search-result-0')),
        );
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('program-play-button')),
          findsOneWidget,
        );
        expect(tester.takeException(), isNull);
      },
    );
  });
}
