import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_models.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

String _iso(DateTime value) => value.toUtc().toIso8601String();

Map<String, dynamic> _channelFixture(
  DateTime now, {
  String id = 'ch1',
  String name = 'Первый',
  String group = 'Федеральные',
  bool catchup = true,
  bool withEpg = true,
  List<Map<String, dynamic>>? streams,
}) {
  final pastStart = now.subtract(const Duration(minutes: 25));
  final pastEnd = now.subtract(const Duration(minutes: 5));
  final currentStart = now.subtract(const Duration(minutes: 5));
  final currentEnd = now.add(const Duration(minutes: 25));
  final nextStart = currentEnd;
  final nextEnd = now.add(const Duration(minutes: 55));
  return {
    'id': id,
    'name': name,
    'group': group,
    'epg_id': 'epg.$id',
    if (catchup)
      'catchup': {
        'enabled': true,
        'type': 'append',
        'days': 7,
        'source': 'https://arch.example/$id?start={start}&end={end}',
      },
    'streams':
        streams ??
        [
          {
            'url': 'https://mirror2.example/$id.m3u8',
            'source': 'backup',
            'priority': 2,
          },
          {
            'url': 'https://mirror1.example/$id.m3u8',
            'source': 'primary',
            'priority': 1,
          },
        ],
    if (withEpg) ...{
      'programs': [
        {
          'title': 'Архивная передача',
          'start': _iso(pastStart),
          'stop': _iso(pastEnd),
        },
        {
          'title': 'Сейчас в эфире',
          'start': _iso(currentStart),
          'stop': _iso(currentEnd),
        },
        {
          'title': 'Следующая передача',
          'start': _iso(nextStart),
          'stop': _iso(nextEnd),
        },
      ],
      'current_program': {
        'title': 'Сейчас в эфире',
        'start': _iso(currentStart),
        'stop': _iso(currentEnd),
      },
      'next_program': {
        'title': 'Следующая передача',
        'start': _iso(nextStart),
        'stop': _iso(nextEnd),
      },
    },
  };
}

MockClient _mockHub(List<Map<String, dynamic>> channels, {int status = 200}) {
  return MockClient((request) async {
    if (request.url.path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        }),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    if (request.url.path == '/api/v1/iptv/channels') {
      expect(request.headers['Authorization'], 'Bearer hub-token');
      if (status != 200) {
        return http.Response(
          jsonEncode({'error': 'не удалось загрузить IPTV-плейлисты'}),
          status,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      return http.Response(
        jsonEncode({'channels': channels, 'total': channels.length}),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    return http.Response('{}', 404);
  });
}

Future<LocalizationController> _makeHub(http.Client client) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
  );
  await hub.init();
  return hub;
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('IptvChannel parses mirrors/EPG/catchup and builds catchup URLs', () {
    final now = DateTime(2026, 12, 27, 12, 0);
    final channel = IptvChannel.fromJson(_channelFixture(now, catchup: true));
    expect(channel.name, 'Первый');
    expect(channel.streams.map((m) => m.url), [
      'https://mirror1.example/ch1.m3u8',
      'https://mirror2.example/ch1.m3u8',
    ]);
    expect(channel.programs, hasLength(3));
    expect(channel.currentProgram!.title, 'Сейчас в эфире');
    expect(channel.nextProgram!.title, 'Следующая передача');
    expect(channel.hasCatchup, isTrue);
    final past = channel.programs.first;
    expect(past.isCurrent(now), isFalse);
    expect(past.isPast(now), isTrue);
    final url = channel.catchupUrlFor(past, now: now);
    expect(url, isNotNull);
    expect(
      url,
      'https://arch.example/ch1?start=${past.start.millisecondsSinceEpoch ~/ 1000}'
      '&end=${past.stop.millisecondsSinceEpoch ~/ 1000}',
    );
    // Current/future programmes cannot be requested as archive.
    expect(channel.catchupUrlFor(channel.currentProgram!, now: now), isNull);
    // Older than the archive window.
    final old = IptvProgram(
      title: 'Старое',
      start: now.subtract(const Duration(days: 10)),
      stop: now.subtract(const Duration(days: 10, hours: -1)),
    );
    expect(channel.catchupUrlFor(old, now: now), isNull);
    // Channel without catchup or template placeholders.
    final noCatchup = IptvChannel.fromJson(
      _channelFixture(now, catchup: false),
    );
    expect(noCatchup.catchupUrlFor(past, now: now), isNull);
    final noPlaceholder = IptvChannel(
      id: 'x',
      name: 'X',
      catchup: const IptvCatchup(
        enabled: true,
        days: 7,
        source: 'https://arch.example/fixed',
      ),
    );
    expect(
      noPlaceholder.catchupUrlFor(
        IptvProgram(
          title: 'P',
          start: now.subtract(const Duration(hours: 2)),
          stop: now.subtract(const Duration(hours: 1)),
        ),
        now: now,
      ),
      isNull,
    );
    const utcTemplate = IptvChannel(
      id: 'utc',
      name: 'UTC',
      catchup: IptvCatchup(
        enabled: true,
        days: 3,
        source: 'https://arch.example/utc?start=\${start}&end=\${end}',
      ),
    );
    final utcUrl = utcTemplate.catchupUrlFor(
      IptvProgram(
        title: 'P',
        start: now.subtract(const Duration(hours: 2)),
        stop: now.subtract(const Duration(hours: 1)),
      ),
      now: now,
    );
    expect(
      utcUrl,
      contains(
        'start=${now.subtract(const Duration(hours: 2)).millisecondsSinceEpoch ~/ 1000}',
      ),
    );
    expect(
      utcUrl,
      contains(
        '&end=${now.subtract(const Duration(hours: 1)).millisecondsSinceEpoch ~/ 1000}',
      ),
    );
  });

  test('IptvController loads channels, filters groups/query, builds failover requests', () async {
    final now = DateTime.now();
    final channels = [
      _channelFixture(now),
      _channelFixture(
        now,
        id: 'ch2',
        name: 'Кино HD',
        group: 'Кино',
        catchup: false,
        withEpg: false,
        streams: [
          {
            'url': 'https://only.example/ch2.m3u8',
            'source': 'only',
            'priority': 1,
          },
        ],
      ),
    ];
    final client = _mockHub(channels);
    final hub = await _makeHub(client);
    final api = IptvApi(client: client);
    final controller = IptvController(api: api, hub: hub);
    await controller.init();
    expect(controller.channels, hasLength(2));
    expect(controller.groups, ['Кино', 'Федеральные']);
    expect(controller.filteredChannels, hasLength(2));
    controller.setGroup('Кино');
    expect(controller.filteredChannels.single.name, 'Кино HD');
    controller.setGroup('');
    controller.setQuery('сейчас');
    expect(controller.filteredChannels.single.name, 'Первый');
    controller.setQuery('');
    expect(controller.epgChannels.single.name, 'Первый');

    final firstChannel = controller.channels.firstWhere((c) => c.id == 'ch1');
    final live = controller.buildPlaybackRequest(firstChannel);
    expect(live.card.mediaType, 'iptv');
    expect(live.saveHistory, isFalse);
    expect(live.sources.map((s) => s.playUrl), [
      'https://mirror1.example/ch1.m3u8',
      'https://mirror2.example/ch1.m3u8',
    ]);

    final ch2 = controller.channels.firstWhere((c) => c.id == 'ch2');
    final live2 = controller.buildPlaybackRequest(ch2);
    expect(live2.sources.single.playUrl, 'https://only.example/ch2.m3u8');
    expect(live2.sources.single.providerName, 'only');

    final first = controller.channels.first;
    final archive = controller.buildPlaybackRequest(
      first,
      catchupProgram: first.programs.first,
    );
    expect(archive.sources, hasLength(1));
    expect(
      archive.sources.single.playUrl,
      contains('https://arch.example/ch1?start='),
    );
    expect(archive.sources.single.providerName, 'Архив');
    expect(archive.card.title, contains('Архивная передача'));
    controller.dispose();
    hub.dispose();
  });

  test('IptvController surfaces Hub errors and parses error message', () async {
    final client = _mockHub([], status: 502);
    final hub = await _makeHub(client);
    final controller = IptvController(
      api: IptvApi(client: client),
      hub: hub,
    );
    await controller.init();
    expect(controller.channels, isEmpty);
    expect(controller.error, 'не удалось загрузить IPTV-плейлисты');
    controller.dispose();
    hub.dispose();
  });

  testWidgets('IptvScreen renders list, EPG grid, catch-up tap and errors', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final now = DateTime.now();
    final channels = [
      _channelFixture(now),
      _channelFixture(
        now,
        id: 'ch3',
        name: 'Третий',
        group: 'Кино',
        catchup: false,
      ),
    ];
    final client = _mockHub(channels);
    final hub = await _makeHub(client);
    final controller = IptvController(
      api: IptvApi(client: client),
      hub: hub,
    );
    final played = <PlaybackRequest>[];
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: IptvScreen(
          controller: controller,
          onPlay: (request) async {
            played.add(request);
          },
        ),
      ),
    );
    await tester.pumpAndSettle();

    // List mode.
    expect(find.text('Первый'), findsOneWidget);
    expect(find.text('Третий'), findsOneWidget);
    expect(find.textContaining('Сейчас: Сейчас в эфире'), findsWidgets);
    expect(find.textContaining('Архив 7 дн.'), findsOneWidget);
    expect(find.textContaining('Зеркал: 2'), findsWidgets);

    await tester.tap(find.text('Первый'));
    await tester.pumpAndSettle();
    expect(played, hasLength(1));
    expect(played.single.sources.map((s) => s.playUrl), [
      'https://mirror1.example/ch1.m3u8',
      'https://mirror2.example/ch1.m3u8',
    ]);

    // Group filter.
    await tester.tap(find.widgetWithText(ChoiceChip, 'Кино'));
    await tester.pumpAndSettle();
    expect(find.text('Первый'), findsNothing);
    expect(find.text('Третий'), findsOneWidget);
    await tester.tap(find.widgetWithText(ChoiceChip, 'Все группы'));
    await tester.pumpAndSettle();

    // EPG grid mode.
    await tester.tap(find.widgetWithText(ChoiceChip, 'Сетка EPG'));
    await tester.pumpAndSettle();
    expect(find.text('Сейчас в эфире'), findsWidgets);
    expect(find.text('Архивная передача'), findsWidgets);
    expect(find.text('Следующая передача'), findsWidgets);

    // Tap current programme -> programme sheet -> «Смотреть» -> live playback.
    await tester.tap(find.text('Сейчас в эфире').last);
    await tester.pumpAndSettle();
    expect(find.text('Сейчас в эфире'), findsWidgets);
    await tester.tap(find.byKey(const ValueKey('program-play-button')));
    await tester.pumpAndSettle();
    expect(played, hasLength(2));
    expect(played.last.sources, hasLength(2));

    // Tap past programme with catchup -> sheet -> «Смотреть» -> archive URL.
    await tester.tap(find.text('Архивная передача').first);
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('program-catchup-button')),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('program-play-button')));
    await tester.pumpAndSettle();
    expect(played, hasLength(3));
    expect(
      played.last.sources.single.playUrl,
      contains('https://arch.example/ch1?start='),
    );

    // Second channel has no catchup: no archive action, «Смотреть» plays live.
    await tester.tap(find.widgetWithText(ChoiceChip, 'Кино'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Архивная передача').first);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('program-catchup-button')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('program-play-button')));
    await tester.pumpAndSettle();
    expect(played, hasLength(4));
    expect(
      played.last.sources.first.playUrl,
      'https://mirror1.example/ch3.m3u8',
    );
    controller.dispose();
    hub.dispose();
  });

  testWidgets('IptvScreen shows error with retry', (tester) async {
    final client = _mockHub([], status: 502);
    final hub = await _makeHub(client);
    final controller = IptvController(
      api: IptvApi(client: client),
      hub: hub,
    );
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: IptvScreen(controller: controller, onPlay: (_) async {}),
      ),
    );
    await tester.pumpAndSettle();
    expect(
      find.textContaining('не удалось загрузить IPTV-плейлисты'),
      findsWidgets,
    );
    expect(find.text('Повторить'), findsWidgets);
    controller.dispose();
    hub.dispose();
  });
}
