import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_models.dart';
import 'package:omnicinema/features/iptv/iptv_prefs_store.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

class _MemoryHubStore implements HubSettingsStore {
  _MemoryHubStore(this.value);
  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

String _iso(DateTime value) => value.toUtc().toIso8601String();

Map<String, dynamic> _channelJson({
  required DateTime base,
  required String id,
  required String name,
  String group = 'Федеральные',
  String currentTitle = 'Сейчас в эфире',
  String nextTitle = 'Следующая передача',
  String streamUrl = 'https://tv.example/ch1.m3u8',
}) {
  final currentStart = base.subtract(const Duration(minutes: 10));
  final currentStop = base.add(const Duration(minutes: 10));
  final nextStart = currentStop;
  final nextStop = base.add(const Duration(minutes: 40));
  return {
    'id': id,
    'name': name,
    'group': group,
    'streams': [
      {'url': streamUrl, 'source': 'primary', 'priority': 1},
    ],
    'programs': [
      {
        'title': 'Прошедшая передача',
        'start': _iso(currentStart.subtract(const Duration(minutes: 30))),
        'stop': _iso(currentStart),
      },
      {
        'title': currentTitle,
        'start': _iso(currentStart),
        'stop': _iso(currentStop),
      },
      {'title': nextTitle, 'start': _iso(nextStart), 'stop': _iso(nextStop)},
    ],
    'current_program': {
      'title': currentTitle,
      'start': _iso(currentStart),
      'stop': _iso(currentStop),
    },
    'next_program': {
      'title': nextTitle,
      'start': _iso(nextStart),
      'stop': _iso(nextStop),
    },
  };
}

MockClient _mockHub(List<Map<String, dynamic>> channels) {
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
    store: _MemoryHubStore(_settings),
  );
  await hub.init();
  return hub;
}

Future<IptvController> _makeController(
  List<Map<String, dynamic>> channels, {
  IptvPrefsStore? prefsStore,
  DateTime Function()? clock,
}) async {
  final client = _mockHub(channels);
  final hub = await _makeHub(client);
  final controller = IptvController(
    api: IptvApi(client: client),
    hub: hub,
    prefsStore: prefsStore,
    clock: clock,
  );
  await controller.init();
  return controller;
}

IptvProgram _program(
  String title, {
  required DateTime start,
  Duration length = const Duration(minutes: 30),
}) {
  return IptvProgram(title: title, start: start, stop: start.add(length));
}

void main() {
  group('IptvReminder model', () {
    test('serializes and computes due/upcoming windows', () {
      final start = DateTime(2026, 12, 31, 12, 10);
      final stop = DateTime(2026, 12, 31, 13, 0);
      final reminder = IptvReminder(
        channelId: 'ch1',
        channelName: 'Первый',
        programTitle: 'Новости',
        startEpochMs: start.millisecondsSinceEpoch,
        stopEpochMs: stop.millisecondsSinceEpoch,
      );
      expect(reminder.key, 'ch1|${start.millisecondsSinceEpoch}');
      final restored = IptvReminder.tryFromJson(
        jsonDecode(jsonEncode(reminder.toJson())),
      );
      expect(restored, reminder);

      expect(
        reminder.isDueAt(
          start.subtract(const Duration(minutes: 5, seconds: 1)),
        ),
        isFalse,
      );
      expect(
        reminder.isDueAt(start.subtract(const Duration(minutes: 5))),
        isTrue,
      );
      expect(reminder.isDueAt(start), isTrue);
      expect(
        reminder.isDueAt(stop.subtract(const Duration(seconds: 1))),
        isTrue,
      );
      expect(reminder.isDueAt(stop), isFalse);
      expect(reminder.isUpcomingAt(start), isTrue);
      expect(reminder.isUpcomingAt(stop), isFalse);

      expect(IptvReminder.tryFromJson('oops'), isNull);
      expect(
        IptvReminder.tryFromJson({
          'channel_id': '',
          'start_ms': 10,
          'stop_ms': 20,
        }),
        isNull,
      );
      expect(
        IptvReminder.tryFromJson({
          'channel_id': 'ch1',
          'start_ms': 20,
          'stop_ms': 10,
        }),
        isNull,
      );

      final channel = IptvChannel(id: 'ch1', name: 'Первый');
      final fromProgram = IptvReminder.fromProgram(
        channel,
        IptvProgram(title: 'Новости', start: start, stop: stop),
      );
      expect(fromProgram, reminder);
      expect(
        IptvReminder.fromProgram(
          const IptvChannel(id: ' ', name: 'Без id'),
          IptvProgram(title: 'X', start: start, stop: stop),
        ),
        isNull,
      );
    });
  });

  group('Iptv reminders persistence and controller', () {
    test(
      'SharedIptvPrefsStore persists favorites, recent and reminders',
      () async {
        SharedPreferences.setMockInitialValues({});
        final prefs = await SharedPreferences.getInstance();
        final store = SharedIptvPrefsStore(preferences: prefs);
        final empty = await store.load();
        expect(empty.favorites, isEmpty);
        expect(empty.recent, isEmpty);
        expect(empty.reminders, isEmpty);

        final reminder = IptvReminder(
          channelId: 'ch1',
          channelName: 'Первый',
          programTitle: 'Фильм',
          startEpochMs: 1000000,
          stopEpochMs: 2000000,
        );
        await store.save(
          IptvPrefs(
            favorites: {'ch1', 'ch2'},
            recent: ['ch2'],
            reminders: [reminder],
          ),
        );
        final loaded = await SharedIptvPrefsStore(preferences: prefs).load();
        expect(loaded.favorites, {'ch1', 'ch2'});
        expect(loaded.recent, ['ch2']);
        expect(loaded.reminders.single, reminder);

        // Corrupted entries are skipped without losing valid ones.
        await prefs.setStringList(SharedIptvPrefsStore.remindersKey, [
          'not-json',
          jsonEncode({'channel_id': 'bad'}),
          jsonEncode(reminder.toJson()),
        ]);
        final tolerant = await store.load();
        expect(tolerant.reminders.single, reminder);
        expect(tolerant.favorites, {'ch1', 'ch2'});
      },
    );

    test(
      'controller deduplicates, prunes old reminders and caps at 100',
      () async {
        final now = DateTime(2026, 12, 31, 12, 0);
        final store = MemoryIptvPrefsStore(
          initial: IptvPrefs(
            reminders: [
              IptvReminder(
                channelId: 'old',
                channelName: 'Старый',
                programTitle: 'Давно прошло',
                startEpochMs: now
                    .subtract(const Duration(days: 2, hours: 1))
                    .millisecondsSinceEpoch,
                stopEpochMs: now
                    .subtract(const Duration(days: 2))
                    .millisecondsSinceEpoch,
              ),
              IptvReminder(
                channelId: 'ch1',
                channelName: 'Первый',
                programTitle: 'Скоро',
                startEpochMs: now
                    .add(const Duration(minutes: 10))
                    .millisecondsSinceEpoch,
                stopEpochMs: now
                    .add(const Duration(minutes: 40))
                    .millisecondsSinceEpoch,
              ),
              IptvReminder(
                channelId: 'ch1',
                channelName: 'Первый',
                programTitle: 'Скоро (дубль)',
                startEpochMs: now
                    .add(const Duration(minutes: 10))
                    .millisecondsSinceEpoch,
                stopEpochMs: now
                    .add(const Duration(minutes: 40))
                    .millisecondsSinceEpoch,
              ),
            ],
          ),
        );
        final controller = await _makeController(
          [],
          prefsStore: store,
          clock: () => now,
        );
        expect(controller.reminders, hasLength(1));
        expect(controller.reminders.single.channelId, 'ch1');
        expect(store.value.reminders, hasLength(1));

        final base = now.add(const Duration(hours: 1));
        final channel = IptvChannel(id: 'chx', name: 'Канал X');
        final program = _program('Передача', start: base);
        await controller.addReminder(channel, program);
        await controller.addReminder(channel, program);
        expect(
          controller.reminders.where((r) => r.channelId == 'chx'),
          hasLength(1),
        );
        expect(controller.hasReminderForProgram(channel, program), isTrue);
        expect(store.value.reminders.any((r) => r.channelId == 'chx'), isTrue);

        expect(await controller.toggleReminder(channel, program), isFalse);
        expect(controller.hasReminderForProgram(channel, program), isFalse);
        expect(await controller.toggleReminder(channel, program), isTrue);
        expect(controller.hasReminderForProgram(channel, program), isTrue);

        // Adding beyond the cap keeps the latest reminders.
        final start = now.add(const Duration(hours: 5));
        for (var i = 0; i < IptvController.maxReminders + 5; i++) {
          await controller.addReminder(
            IptvChannel(id: 'bulk$i', name: 'Канал $i'),
            _program('Передача $i', start: start.add(Duration(minutes: i))),
          );
        }
        expect(controller.reminders, hasLength(IptvController.maxReminders));
        expect(
          controller.reminders.first.startEpochMs,
          start.add(const Duration(minutes: 5)).millisecondsSinceEpoch,
        );
        expect(
          controller.reminders.last.startEpochMs,
          start
              .add(Duration(minutes: IptvController.maxReminders + 4))
              .millisecondsSinceEpoch,
        );
        controller.dispose();
      },
    );

    test('due/upcoming/fired lifecycle across sessions', () async {
      final store = MemoryIptvPrefsStore();
      final now = DateTime(2026, 12, 31, 12, 0);
      final start = now.add(const Duration(minutes: 10));
      final programA = _program('Скоро', start: start);
      final programB = _program(
        'Сейчас',
        start: now.subtract(const Duration(minutes: 15)),
      );
      final channel = IptvChannel(id: 'ch1', name: 'Первый');
      final controller = await _makeController(
        [],
        prefsStore: store,
        clock: () => now,
      );
      await controller.addReminder(channel, programA);
      await controller.addReminder(channel, programB);

      // 21 minutes ago: B has not entered its 5-minute window yet.
      final beforeWindow = now.subtract(const Duration(minutes: 21));
      expect(controller.dueReminders(beforeWindow), isEmpty);
      expect(controller.upcomingReminders(beforeWindow), hasLength(2));
      expect(
        controller.upcomingReminders(beforeWindow).first.programTitle,
        'Сейчас',
      );

      final dueNow = now.add(const Duration(minutes: 7));
      final due = controller.dueReminders(dueNow);
      // Program B (live) and program A (within 5 min of start) are due.
      expect(due.map((r) => r.programTitle), ['Сейчас', 'Скоро']);

      final firstTake = controller.takeDueReminders(dueNow);
      expect(firstTake, hasLength(2));
      expect(controller.takeDueReminders(dueNow), isEmpty);
      expect(controller.isReminderFired(firstTake.first), isTrue);

      // A new controller (app restart) announces still relevant reminders again.
      final restarted = await _makeController(
        [],
        prefsStore: store,
        clock: () => now,
      );
      final again = restarted.takeDueReminders(dueNow);
      expect(again, hasLength(2));

      // Removing and re-adding a reminder resets its fired flag.
      await controller.removeReminder(
        'ch1',
        programA.start.millisecondsSinceEpoch,
      );
      expect(controller.hasReminderForProgram(channel, programA), isFalse);
      await controller.addReminder(channel, programA);
      expect(controller.takeDueReminders(dueNow), hasLength(1));
      // Ended programs disappear from upcoming.
      expect(
        controller.upcomingReminders(start.add(const Duration(hours: 2))),
        isEmpty,
      );
      controller.dispose();
      restarted.dispose();
    });
  });

  testWidgets(
    'IptvScreen adds reminders, shows list/banner and plays on action',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final base = DateTime(2026, 12, 31, 12, 0);
      var now = base;
      final channels = [
        _channelJson(
          base: base,
          id: 'ch1',
          name: 'Первый',
          nextTitle: 'Следующая передача',
          streamUrl: 'https://tv.example/ch1.m3u8',
        ),
        _channelJson(
          base: base,
          id: 'ch2',
          name: 'Второй',
          group: 'Кино',
          currentTitle: 'Киножурнал',
          nextTitle: 'Вечерние новости',
          streamUrl: 'https://tv.example/ch2.m3u8',
        ),
      ];
      final client = _mockHub(channels);
      final hub = await _makeHub(client);
      final prefs = MemoryIptvPrefsStore();
      final controller = IptvController(
        api: IptvApi(client: client),
        hub: hub,
        prefsStore: prefs,
        clock: () => now,
      );
      final played = <PlaybackRequest>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            onPlay: (request) async {
              played.add(request);
            },
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Первый'), findsOneWidget);
      expect(find.text('Напоминания (0)'), findsOneWidget);

      void clearSnacks() {
        tester
            .state<ScaffoldMessengerState>(find.byType(ScaffoldMessenger))
            .clearSnackBars();
      }

      Future<void> pumpUntilText(String text, {int maxSteps = 16}) async {
        final finder = find.text(text);
        for (var i = 0; i < maxSteps; i++) {
          if (finder.evaluate().isNotEmpty) return;
          await tester.pump(const Duration(seconds: 5));
          await tester.pump();
        }
      }

      Future<void> expectNoTextWhilePumping(String text) async {
        for (var i = 0; i < 8; i++) {
          await tester.pump(const Duration(seconds: 5));
          await tester.pump();
          expect(find.text(text), findsNothing);
        }
      }

      final nextStart = base.add(const Duration(minutes: 10));
      final ch1NextKey = nextStart.millisecondsSinceEpoch;
      await tester.tap(find.byKey(ValueKey('iptv-remind-ch1-$ch1NextKey')));
      await tester.pump();
      expect(controller.reminders, hasLength(1));
      expect(controller.reminders.single.programTitle, 'Следующая передача');
      expect(prefs.value.reminders, hasLength(1));
      expect(find.textContaining('Напоминание установлено'), findsWidgets);
      expect(find.text('Напоминания (1)'), findsOneWidget);

      // Reminder sheet lists and removes the reminder.
      await tester.tap(find.byKey(const ValueKey('iptv-reminders-chip')));
      await tester.pumpAndSettle();
      expect(find.text('Напоминания (1)'), findsWidgets);
      expect(find.text('Следующая передача'), findsWidgets);
      expect(find.textContaining('Первый • 12:10–12:40'), findsOneWidget);
      await tester.tap(
        find.byKey(ValueKey('iptv-reminder-remove-ch1|$ch1NextKey')),
      );
      await tester.pumpAndSettle();
      expect(controller.reminders, isEmpty);
      expect(find.text('Напоминаний нет'), findsOneWidget);
      await tester.tap(find.text('Закрыть'));
      await tester.pumpAndSettle();
      clearSnacks();
      await tester.pumpAndSettle();

      // EPG grid bell adds the reminder back.
      await tester.tap(find.widgetWithText(ChoiceChip, 'Сетка EPG'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(ValueKey('iptv-epg-remind-ch1-$ch1NextKey')));
      await tester.pump();
      expect(controller.reminders, hasLength(1));
      clearSnacks();
      await tester.pumpAndSettle();

      // Not due yet at 12:00.
      await expectNoTextWhilePumping(
        'Через 5 минут: Следующая передача на Первый',
      );

      // At 12:05 the 5-minute reminder fires (SnackBar with "Смотреть").
      now = base.add(const Duration(minutes: 5));
      await pumpUntilText('Через 5 минут: Следующая передача на Первый');
      await tester.pumpAndSettle();
      expect(
        find.text('Через 5 минут: Следующая передача на Первый'),
        findsOneWidget,
      );
      expect(find.text('Смотреть'), findsOneWidget);
      await tester.tap(find.text('Смотреть'));
      await tester.pumpAndSettle();
      expect(played, hasLength(1));
      expect(
        played.single.sources.single.playUrl,
        'https://tv.example/ch1.m3u8',
      );

      // The same reminder is not announced twice in this session.
      clearSnacks();
      await tester.pumpAndSettle();
      await expectNoTextWhilePumping(
        'Через 5 минут: Следующая передача на Первый',
      );

      // At 12:11 a live reminder for ch2 reports "Сейчас в эфире".
      now = base.add(const Duration(minutes: 11));
      await tester.tap(find.widgetWithText(ChoiceChip, 'Список'));
      await tester.pumpAndSettle();
      final ch2NextKey = nextStart.millisecondsSinceEpoch;
      await tester.tap(find.byKey(ValueKey('iptv-remind-ch2-$ch2NextKey')));
      await tester.pump();
      expect(controller.reminders, hasLength(2));
      expect(
        controller.reminders.any((reminder) => reminder.channelId == 'ch2'),
        isTrue,
      );
      clearSnacks();
      await tester.pumpAndSettle();
      await pumpUntilText('Сейчас в эфире: Вечерние новости на Второй');
      expect(
        find.text('Сейчас в эфире: Вечерние новости на Второй'),
        findsOneWidget,
      );
      clearSnacks();
      await tester.pumpAndSettle();
      await expectNoTextWhilePumping(
        'Сейчас в эфире: Вечерние новости на Второй',
      );

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      controller.dispose();
      hub.dispose();
    },
  );
}
