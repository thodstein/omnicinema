import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/features/iptv/dvr_recorder.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_models.dart';
import 'package:omnicinema/features/iptv/iptv_multiview_screen.dart';
import 'package:omnicinema/features/iptv/iptv_prefs_store.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/tv/tv_models.dart';
import 'package:omnicinema/features/tv/tv_platform.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

String _iso(DateTime value) => value.toUtc().toIso8601String();

void _clearSnacks(WidgetTester tester) {
  tester
      .state<ScaffoldMessengerState>(find.byType(ScaffoldMessenger))
      .clearSnackBars();
}

Map<String, dynamic> _programJson(
  String title,
  DateTime start,
  DateTime stop, {
  String description = '',
}) {
  return <String, dynamic>{
    'title': title,
    'start': _iso(start),
    'stop': _iso(stop),
    if (description.isNotEmpty) 'description': description,
  };
}

Map<String, dynamic> _channelJson({
  required DateTime now,
  String id = 'ch1',
  String name = 'Первый',
  String group = 'Федеральные',
  bool catchup = true,
  String? streamUrl,
  Map<String, String>? streamHeaders,
  String currentTitle = 'Сейчас в эфире',
  String nextTitle = 'Следующая передача',
  String currentDescription = '',
  String? logo,
}) {
  final primaryUrl = streamUrl ?? 'https://tv.example/$id.m3u8';
  final currentStart = now.subtract(const Duration(minutes: 10));
  final currentStop = now.add(const Duration(minutes: 20));
  final nextStart = currentStop;
  final nextStop = now.add(const Duration(minutes: 50));
  final pastStart = currentStart.subtract(const Duration(minutes: 30));
  return <String, dynamic>{
    'id': id,
    'name': name,
    'group': group,
    'logo': ?logo,
    if (catchup)
      'catchup': <String, dynamic>{
        'enabled': true,
        'type': 'append',
        'days': 7,
        'source': 'https://arch.example/$id?start={start}&end={end}',
      },
    'streams': <Map<String, dynamic>>[
      <String, dynamic>{
        'url': 'https://backup.example/$id.m3u8',
        'source': 'backup',
        'priority': 2,
      },
      <String, dynamic>{
        'url': primaryUrl,
        'source': 'primary',
        'priority': 1,
        'headers': ?streamHeaders,
      },
    ],
    'programs': <Map<String, dynamic>>[
      _programJson('Прошедшая передача', pastStart, currentStart),
      _programJson(
        currentTitle,
        currentStart,
        currentStop,
        description: currentDescription,
      ),
      _programJson(nextTitle, nextStart, nextStop),
    ],
    'current_program': _programJson(
      currentTitle,
      currentStart,
      currentStop,
      description: currentDescription,
    ),
    'next_program': _programJson(nextTitle, nextStart, nextStop),
  };
}

MockClient _mockHub(List<Map<String, dynamic>> channels) {
  return MockClient((request) async {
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
    return http.Response('{}', 404);
  });
}

Future<IptvController> _makeController(
  List<Map<String, dynamic>> channels, {
  IptvPrefsStore? prefsStore,
  DateTime Function()? clock,
}) async {
  final client = _mockHub(channels);
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
  );
  await hub.init();
  final controller = IptvController(
    api: IptvApi(client: client),
    hub: hub,
    prefsStore: prefsStore,
    clock: clock,
  );
  await controller.init();
  addTearDown(controller.dispose);
  addTearDown(hub.dispose);
  return controller;
}

IptvChannel _channelModel(
  String id, {
  String? name,
  List<String>? urls,
  Map<String, String>? headers,
}) {
  final streamUrls = urls ?? <String>['https://tv.example/$id.m3u8'];
  return IptvChannel(
    id: id,
    name: name ?? 'Канал $id',
    group: 'Тест',
    streams: <IptvMirror>[
      for (var i = 0; i < streamUrls.length; i++)
        IptvMirror(
          url: streamUrls[i],
          source: 'mirror$i',
          priority: i + 1,
          headers: headers ?? const <String, String>{},
        ),
    ],
  );
}

class _StreamTestClient extends http.BaseClient {
  _StreamTestClient({this.statusCode = 200});

  final int statusCode;
  final List<http.BaseRequest> requests = <http.BaseRequest>[];
  final List<StreamController<List<int>>> streams =
      <StreamController<List<int>>>[];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    requests.add(request);
    if (statusCode < 200 || statusCode >= 300) {
      return http.StreamedResponse(Stream.value(const <int>[]), statusCode);
    }
    final controller = StreamController<List<int>>();
    streams.add(controller);
    return http.StreamedResponse(
      controller.stream,
      200,
      headers: {'content-type': 'video/mp2t'},
    );
  }
}

class _MemoryDvrStorage implements DvrStorage {
  final Map<String, List<int>> files = <String, List<int>>{};
  final Map<String, String> texts = <String, String>{};

  @override
  bool get supported => true;

  @override
  Future<String> defaultDirectory() async => '/mem-recordings';

  @override
  Future<void> createDirectory(String path) async {}

  @override
  Future<DvrSink> openWrite(String path) async {
    final bytes = <int>[];
    files[path] = bytes;
    return _MemoryDvrSink(bytes);
  }

  @override
  Future<bool> exists(String path) async =>
      files.containsKey(path) || texts.containsKey(path);

  @override
  Future<String?> readText(String path) async => texts[path];

  @override
  Future<void> writeText(String path, String data) async {
    texts[path] = data;
  }

  @override
  Future<void> deleteFile(String path) async {
    files.remove(path);
    texts.remove(path);
  }

  @override
  Future<List<String>> listFiles(String dirPath) async => <String>[
    ...files.keys,
    ...texts.keys,
  ];
}

class _MemoryDvrSink implements DvrSink {
  _MemoryDvrSink(this.target);

  final List<int> target;

  @override
  void add(List<int> chunk) => target.addAll(chunk);

  @override
  Future<void> close() async {}

  @override
  Future<void> abort() async {}
}

class _UnsupportedDvrStorage implements DvrStorage {
  static const String _message = 'Запись эфира доступна на Android и Desktop';

  @override
  bool get supported => false;

  @override
  Future<String> defaultDirectory() async => throw UnsupportedError(_message);

  @override
  Future<void> createDirectory(String path) async {}

  @override
  Future<DvrSink> openWrite(String path) async =>
      throw UnsupportedError(_message);

  @override
  Future<bool> exists(String path) async => false;

  @override
  Future<String?> readText(String path) async => null;

  @override
  Future<void> writeText(String path, String data) async {}

  @override
  Future<void> deleteFile(String path) async {}

  @override
  Future<List<String>> listFiles(String dirPath) async => const <String>[];
}

class _FakeTvPlatform implements TvPlatform {
  bool supported = true;
  bool failPublish = false;
  List<TvChannelEntry> published = <TvChannelEntry>[];

  @override
  Future<bool> isSupported() async => supported;

  @override
  Future<int> publishChannels(List<TvChannelEntry> channels) async {
    if (failPublish) throw StateError('native failure');
    published = List<TvChannelEntry>.of(channels);
    return channels.length;
  }

  @override
  Future<void> clearChannels() async {}

  @override
  Future<String?> takePendingSearchQuery() async => null;

  @override
  Future<String?> takePendingDeepLink() async => null;

  @override
  void setHandlers({
    required Future<void> Function(String query) onSearchQuery,
    required Future<void> Function(String deepLink) onDeepLink,
  }) {}
}

void main() {
  group('Multiview 2×2', () {
    testWidgets(
      'opens four channels, switches audible pane, closes, fullscreen and disposes',
      (tester) async {
        tester.view.physicalSize = const Size(1280, 900);
        tester.view.devicePixelRatio = 1.0;
        addTearDown(tester.view.reset);
        final controller = await _makeController(<Map<String, dynamic>>[]);
        final channels = <IptvChannel>[
          for (var i = 1; i <= 4; i++)
            _channelModel(
              'ch$i',
              name: 'Канал $i',
              urls: ['https://tv.example/ch$i.m3u8'],
            ),
        ];
        final created = <FakeBackend>[];
        final played = <PlaybackRequest>[];
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData.dark(),
            home: IptvMultiviewScreen(
              controller: controller,
              backendFactory: () {
                final backend = FakeBackend();
                created.add(backend);
                return backend;
              },
              onPlay: (request) async => played.add(request),
              initialChannels: channels,
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(created, hasLength(4));
        expect(created.map((b) => b.openedUrls.single), <String>[
          'https://tv.example/ch1.m3u8',
          'https://tv.example/ch2.m3u8',
          'https://tv.example/ch3.m3u8',
          'https://tv.example/ch4.m3u8',
        ]);
        // Only pane 0 is audible by default.
        expect(created[0].volumes.last, 100);
        expect(created[1].volumes.last, 0);
        expect(created[2].volumes.last, 0);
        expect(created[3].volumes.last, 0);

        // Tap pane 1: audio focus moves to it.
        await tester.tap(find.byKey(const ValueKey('multiview-tap-1')));
        await tester.pump();
        expect(created[1].volumes.last, 100);
        expect(created[0].volumes.last, 0);
        expect(created[2].volumes.last, 0);

        // Close pane 1: backend disposed, placeholder appears, focus moves.
        await tester.tap(find.byKey(const ValueKey('multiview-close-1')));
        await tester.pumpAndSettle();
        expect(created[1].closed, isTrue);
        expect(find.text('Выберите канал'), findsOneWidget);
        expect(created[0].volumes.last, 100);

        // Fullscreen pane 2: all backends closed and onPlay receives request.
        await tester.tap(find.byKey(const ValueKey('multiview-fullscreen-2')));
        await tester.pumpAndSettle();
        expect(played, hasLength(1));
        expect(
          played.single.sources.first.playUrl,
          'https://tv.example/ch3.m3u8',
        );
        for (final backend in created) {
          expect(backend.closed, isTrue);
        }

        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      },
    );

    testWidgets(
      'picker searches and fills panes, add button picks first empty',
      (tester) async {
        tester.view.physicalSize = const Size(1280, 900);
        tester.view.devicePixelRatio = 1.0;
        addTearDown(tester.view.reset);
        final controller = await _makeController(<Map<String, dynamic>>[]);
        controller.channels = <IptvChannel>[
          _channelModel('ch1', name: 'Первый'),
          _channelModel('ch2', name: 'Второй'),
          _channelModel('ch3', name: 'Третий'),
        ];
        final created = <FakeBackend>[];
        final played = <PlaybackRequest>[];
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData.dark(),
            home: IptvMultiviewScreen(
              controller: controller,
              backendFactory: () {
                final backend = FakeBackend();
                created.add(backend);
                return backend;
              },
              onPlay: (request) async => played.add(request),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(created, isEmpty);
        expect(find.text('Выберите канал'), findsNWidgets(4));

        await tester.tap(find.byKey(const ValueKey('multiview-pane-0')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('multiview-picker-search')),
          findsOneWidget,
        );
        await tester.enterText(
          find.byKey(const ValueKey('multiview-picker-search')),
          'Втор',
        );
        await tester.pump();
        expect(
          find.byKey(const ValueKey('multiview-pick-ch2')),
          findsOneWidget,
        );
        expect(find.byKey(const ValueKey('multiview-pick-ch1')), findsNothing);
        await tester.tap(find.byKey(const ValueKey('multiview-pick-ch2')));
        await tester.pumpAndSettle();
        expect(created, hasLength(1));
        expect(created.single.openedUrls.single, 'https://tv.example/ch2.m3u8');
        expect(created.single.volumes.last, 100);

        // Header button opens picker for the first empty pane.
        await tester.tap(find.byKey(const ValueKey('multiview-add-button')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('multiview-pick-ch3')));
        await tester.pumpAndSettle();
        expect(created, hasLength(2));
        expect(created.last.openedUrls.single, 'https://tv.example/ch3.m3u8');
        expect(created.first.volumes.last, 0);
        expect(created.last.volumes.last, 100);

        // Exit button closes the screen when pushed.
        await tester.tap(find.byKey(const ValueKey('multiview-exit-button')));
        await tester.pumpAndSettle();
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
        expect(created.every((b) => b.closed), isTrue);
      },
    );

    testWidgets('pane open error shows retry which reopens the channel', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final controller = await _makeController(<Map<String, dynamic>>[]);
      final channel = _channelModel('ch1', name: 'Первый');
      final created = <FakeBackend>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvMultiviewScreen(
            controller: controller,
            backendFactory: () {
              final backend = FakeBackend();
              if (created.isEmpty) backend.failNextOpen = true;
              created.add(backend);
              return backend;
            },
            onPlay: (_) async {},
            initialChannels: <IptvChannel>[channel],
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(created, hasLength(1));
      expect(find.byKey(const ValueKey('multiview-retry-0')), findsOneWidget);
      expect(find.text('Не удалось открыть канал'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('multiview-retry-0')));
      await tester.pumpAndSettle();
      expect(created, hasLength(2));
      expect(created.last.openedUrls.single, 'https://tv.example/ch1.m3u8');
      expect(find.byKey(const ValueKey('multiview-retry-0')), findsNothing);

      // Dispose closes the active backend.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      expect(created.last.closed, isTrue);
    });

    testWidgets('multiview renders without overflow at 320 px', (tester) async {
      tester.view.physicalSize = const Size(320, 640);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final controller = await _makeController(<Map<String, dynamic>>[]);
      final channels = <IptvChannel>[
        _channelModel('ch1', name: 'Очень длинное название канала один'),
        _channelModel('ch2', name: 'Второй канал'),
        _channelModel('ch3', name: 'Третий канал'),
        _channelModel('ch4', name: 'Четвёртый канал'),
      ];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvMultiviewScreen(
            controller: controller,
            backendFactory: FakeBackend.new,
            onPlay: (_) async {},
            initialChannels: channels,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.tap(find.byKey(const ValueKey('multiview-add-button')));
      // All panes are full → button disabled; no picker opens.
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  });

  group('DvrRecorder', () {
    late Directory tempDir;
    final fixedNow = DateTime(2026, 12, 31, 12, 0);

    setUp(() {
      tempDir = Directory.systemTemp.createTempSync('omni_dvr_');
    });

    tearDown(() async {
      for (var attempt = 0; attempt < 10; attempt++) {
        try {
          if (tempDir.existsSync()) tempDir.deleteSync(recursive: true);
          return;
        } on FileSystemException {
          // Windows may keep a just-closed file handle briefly.
          await Future<void>.delayed(const Duration(milliseconds: 50));
        }
      }
    });

    IptvChannel liveChannel({String url = 'https://tv.example/live.ts'}) {
      return IptvChannel(
        id: 'ch1',
        name: 'Первый канал',
        streams: <IptvMirror>[
          IptvMirror(
            url: url,
            source: 'primary',
            priority: 1,
            headers: const <String, String>{'Referer': 'https://tv.example/'},
          ),
        ],
        currentProgram: IptvProgram(
          title: 'Новости',
          start: fixedNow.subtract(const Duration(minutes: 5)),
          stop: fixedNow.add(const Duration(minutes: 25)),
        ),
      );
    }

    test('streams bytes to file, stops as done and persists sidecar', () async {
      final client = _StreamTestClient();
      final recorder = DvrRecorder(
        client: client,
        directoryProvider: () async => tempDir,
        clock: () => fixedNow,
      );
      final updates = <DvrRecording>[];
      final sub = recorder.updates.listen(updates.add);
      final channel = liveChannel();
      final started = await recorder.startRecording(
        channel: channel,
        duration: const Duration(minutes: 30),
      );
      expect(started.status, 'recording');
      expect(started.channelName, 'Первый канал');
      expect(started.title, contains('Новости'));
      expect(started.startedAtMs, fixedNow.millisecondsSinceEpoch);
      expect(started.durationSeconds, 1800);
      expect(started.filePath, startsWith(tempDir.path));
      expect(started.filePath, endsWith('.ts'));
      expect(client.requests.single.headers['Referer'], 'https://tv.example/');

      client.streams.single.add(<int>[1, 2, 3]);
      client.streams.single.add(<int>[4, 5]);
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(
        (await recorder.listRecordings()).single.bytes,
        greaterThanOrEqualTo(5),
      );
      await recorder.stopRecording(started.id);
      await sub.cancel();

      final list = await recorder.listRecordings();
      expect(list, hasLength(1));
      final done = list.single;
      expect(done.status, 'done');
      expect(done.bytes, 5);
      expect(done.endedAt, isNotNull);
      expect(File(done.filePath).readAsBytesSync(), <int>[1, 2, 3, 4, 5]);
      expect(File('${done.filePath}.json').existsSync(), isTrue);
      expect(updates.any((r) => r.status == 'recording'), isTrue);
      expect(updates.any((r) => r.status == 'done'), isTrue);

      // A fresh recorder loads the persisted sidecar.
      final restarted = DvrRecorder(
        client: _StreamTestClient(),
        directoryProvider: () async => tempDir,
        clock: () => fixedNow,
      );
      final persisted = await restarted.listRecordings();
      expect(persisted.single.id, done.id);
      expect(persisted.single.status, 'done');
      expect(persisted.single.bytes, 5);

      await restarted.deleteRecording(done.id);
      expect(File(done.filePath).existsSync(), isFalse);
      expect(File('${done.filePath}.json').existsSync(), isFalse);
      expect(await restarted.listRecordings(), isEmpty);
      restarted.dispose();
      recorder.dispose();
      await client.streams.single.close();
    });

    test('duration timer finalizes the recording as done', () async {
      final client = _StreamTestClient();
      final recorder = DvrRecorder(
        client: client,
        directoryProvider: () async => tempDir,
        clock: () => fixedNow,
      );
      await recorder.startRecording(
        channel: liveChannel(),
        duration: const Duration(milliseconds: 120),
      );
      client.streams.single.add(<int>[7, 8, 9]);
      await Future<void>.delayed(const Duration(milliseconds: 400));
      final done = (await recorder.listRecordings()).single;
      expect(done.status, 'done');
      expect(done.endedAt, isNotNull);
      expect(File(done.filePath).readAsBytesSync(), <int>[7, 8, 9]);
      recorder.dispose();
      await client.streams.single.close();
    });

    test(
      'HTTP failure returns a failed recording with Russian error',
      () async {
        final client = _StreamTestClient(statusCode: 503);
        final recorder = DvrRecorder(
          client: client,
          directoryProvider: () async => tempDir,
          clock: () => fixedNow,
        );
        final rec = await recorder.startRecording(
          channel: liveChannel(),
          duration: const Duration(minutes: 15),
        );
        expect(rec.status, 'failed');
        expect(rec.error, contains('503'));
        final persisted = (await recorder.listRecordings()).single;
        expect(persisted.status, 'failed');
        expect(persisted.error, contains('503'));
        recorder.dispose();
      },
    );

    test(
      'stream error fails recording; missing mirror fails honestly',
      () async {
        final client = _StreamTestClient();
        final recorder = DvrRecorder(
          client: client,
          directoryProvider: () async => tempDir,
          clock: () => fixedNow,
        );
        final started = await recorder.startRecording(
          channel: liveChannel(),
          duration: const Duration(minutes: 15),
        );
        client.streams.single.add(<int>[1, 2]);
        await Future<void>.delayed(const Duration(milliseconds: 20));
        client.streams.single.addError(const SocketException('reset'));
        await Future<void>.delayed(const Duration(milliseconds: 80));
        final failed = (await recorder.listRecordings()).single;
        expect(failed.status, 'failed');
        expect(failed.error, contains('Обрыв соединения'));
        expect(failed.id, started.id);

        final noMirror = await recorder.startRecording(
          channel: const IptvChannel(id: 'empty', name: 'Пустой'),
          duration: const Duration(minutes: 15),
        );
        expect(noMirror.status, 'failed');
        expect(noMirror.error, contains('нет воспроизводимых зеркал'));
        recorder.dispose();
        await client.streams.single.close();
      },
    );

    test(
      'unsupported storage reports false and throws Russian error',
      () async {
        final recorder = DvrRecorder(
          client: _StreamTestClient(),
          storage: _UnsupportedDvrStorage(),
        );
        expect(await recorder.supported, isFalse);
        await expectLater(
          recorder.startRecording(
            channel: liveChannel(),
            duration: const Duration(minutes: 15),
          ),
          throwsA(
            isA<UnsupportedError>().having(
              (e) => e.message,
              'message',
              'Запись эфира доступна на Android и Desktop',
            ),
          ),
        );
        expect(await recorder.listRecordings(), isEmpty);
        recorder.dispose();
      },
    );
  });

  group('IPTV screen wave 3', () {
    test('IptvMirror headers flow into playback request sources', () async {
      final controller = await _makeController(<Map<String, dynamic>>[]);
      final channel = IptvChannel.fromJson(<String, dynamic>{
        'id': 'hdr',
        'name': 'Канал с заголовками',
        'streams': <Map<String, dynamic>>[
          <String, dynamic>{
            'url': 'https://cdn.example/live.m3u8',
            'source': 'cdn',
            'priority': 1,
            'headers': <String, dynamic>{
              'Referer': 'https://tv.example/',
              'Origin': 'https://tv.example',
            },
          },
        ],
      });
      expect(channel.streams.single.headers['Referer'], 'https://tv.example/');
      final request = controller.buildPlaybackRequest(channel);
      expect(request.sources.single.headers, <String, String>{
        'Referer': 'https://tv.example/',
        'Origin': 'https://tv.example',
      });
    });

    testWidgets('program sheet offers play/go-live/catch-up/reminder actions', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final channels = <Map<String, dynamic>>[
        _channelJson(
          now: now,
          currentTitle: 'Сейчас в эфире',
          nextTitle: 'Следующая передача',
          currentDescription: 'Подробное описание текущей передачи',
        ),
      ];
      final controller = await _makeController(channels, clock: () => now);
      final played = <PlaybackRequest>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            onPlay: (request) async => played.add(request),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // List mode: go-live pill plays the live stream directly.
      await tester.tap(find.byKey(const ValueKey('iptv-go-live-ch1')));
      await tester.pumpAndSettle();
      expect(played, hasLength(1));
      expect(
        played.single.sources.first.playUrl,
        'https://tv.example/ch1.m3u8',
      );

      // EPG grid: tap current programme -> sheet with details.
      await tester.tap(find.widgetWithText(ChoiceChip, 'Сетка EPG'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Сейчас в эфире').first);
      await tester.pumpAndSettle();
      expect(find.text('Подробное описание текущей передачи'), findsOneWidget);
      expect(find.byKey(const ValueKey('program-play-button')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('program-go-live-button')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('program-catchup-button')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('program-reminder-button')),
        findsOneWidget,
      );
      expect(find.text('Напомнить'), findsOneWidget);

      // Reminder toggle inside the sheet updates controller and label.
      await tester.tap(find.byKey(const ValueKey('program-reminder-button')));
      await tester.pumpAndSettle();
      expect(controller.reminders, hasLength(1));
      expect(find.text('Убрать напоминание'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('program-reminder-button')));
      await tester.pumpAndSettle();
      expect(controller.reminders, isEmpty);
      expect(find.text('Напомнить'), findsOneWidget);

      // «Смотреть» on a live programme plays live and closes the sheet.
      await tester.tap(find.byKey(const ValueKey('program-play-button')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('program-play-button')), findsNothing);
      expect(played, hasLength(2));
      expect(played.last.sources.first.playUrl, 'https://tv.example/ch1.m3u8');

      // Future programme: state «Далее», no catch-up, «Прямой эфир» plays live.
      await tester.tap(find.text('Следующая передача').first);
      await tester.pumpAndSettle();
      expect(find.text('Далее'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('program-catchup-button')),
        findsNothing,
      );
      await tester.tap(find.byKey(const ValueKey('program-go-live-button')));
      await tester.pumpAndSettle();
      expect(played, hasLength(3));
      expect(played.last.sources.first.playUrl, 'https://tv.example/ch1.m3u8');

      // Past programme with catch-up: «Смотреть» opens the archive URL.
      await tester.tap(find.text('Прошедшая передача').first);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('program-catchup-button')),
        findsOneWidget,
      );
      await tester.tap(find.byKey(const ValueKey('program-play-button')));
      await tester.pumpAndSettle();
      expect(played, hasLength(4));
      expect(
        played.last.sources.single.playUrl,
        contains('https://arch.example/ch1?start='),
      );

      // Explicit «Смотреть с начала» button also opens catch-up.
      await tester.tap(find.text('Прошедшая передача').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('program-catchup-button')));
      await tester.pumpAndSettle();
      expect(played, hasLength(5));
      expect(
        played.last.sources.single.playUrl,
        contains('https://arch.example/ch1?start='),
      );
      expect(tester.takeException(), isNull);
    });

    testWidgets('program sheet on channel without catch-up hides archive', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now, catchup: false, id: 'ch3', name: 'Третий'),
      ], clock: () => now);
      final played = <PlaybackRequest>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            onPlay: (request) async => played.add(request),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(ChoiceChip, 'Сетка EPG'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Прошедшая передача').first);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('program-catchup-button')),
        findsNothing,
      );
      await tester.tap(find.byKey(const ValueKey('program-play-button')));
      await tester.pumpAndSettle();
      expect(played, hasLength(1));
      expect(
        played.single.sources.first.playUrl,
        'https://tv.example/ch3.m3u8',
      );
    });

    testWidgets(
      'multiview entry preloads favorites and uses injected backend',
      (tester) async {
        tester.view.physicalSize = const Size(1280, 900);
        tester.view.devicePixelRatio = 1.0;
        addTearDown(tester.view.reset);
        final now = DateTime(2026, 12, 31, 12, 0);
        final controller = await _makeController(<Map<String, dynamic>>[
          _channelJson(now: now, id: 'ch1', name: 'Первый'),
          _channelJson(now: now, id: 'ch2', name: 'Второй'),
        ], clock: () => now);
        final created = <FakeBackend>[];
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData.dark(),
            home: IptvScreen(
              controller: controller,
              clock: () => now,
              onPlay: (_) async {},
              backendFactory: () {
                final backend = FakeBackend();
                created.add(backend);
                return backend;
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('iptv-fav-ch1')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('iptv-multiview-button')));
        await tester.pumpAndSettle();
        expect(find.text('Мультиэкран 2×2'), findsOneWidget);
        expect(created, hasLength(1));
        expect(created.single.openedUrls.single, 'https://tv.example/ch1.m3u8');
        expect(find.text('Выберите канал'), findsNWidgets(3));
        await tester.tap(find.byKey(const ValueKey('multiview-exit-button')));
        await tester.pumpAndSettle();
        expect(find.text('IPTV и EPG'), findsOneWidget);
        expect(created.single.closed, isTrue);
      },
    );

    testWidgets('multiview entry with no favorites opens empty panes', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now, id: 'ch1', name: 'Первый'),
      ], clock: () => now);
      final created = <FakeBackend>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            onPlay: (_) async {},
            backendFactory: () {
              final backend = FakeBackend();
              created.add(backend);
              return backend;
            },
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('iptv-multiview-button')));
      await tester.pumpAndSettle();
      expect(created, isEmpty);
      expect(find.text('Выберите канал'), findsNWidgets(4));
      await tester.tap(find.byKey(const ValueKey('multiview-exit-button')));
      await tester.pumpAndSettle();
    });

    testWidgets('records live channel and manages recordings in the sheet', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now),
      ], clock: () => now);
      final client = _StreamTestClient();
      final storage = _MemoryDvrStorage();
      final recorder = DvrRecorder(
        client: client,
        storage: storage,
        clock: () => DateTime(2026, 12, 31, 12, 0, 5),
      );
      addTearDown(() async {
        recorder.dispose();
        for (final stream in client.streams) {
          if (!stream.isClosed) await stream.close();
        }
      });
      final opened = <(String, String)>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            dvrRecorder: recorder,
            onPlayRecording: (path, title) async => opened.add((path, title)),
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Start recording via the duration sheet.
      await tester.tap(find.byKey(const ValueKey('iptv-record-ch1')));
      await tester.pumpAndSettle();
      expect(find.text('Запись эфира'), findsOneWidget);
      for (final minutes in <int>[15, 30, 60, 120]) {
        expect(
          find.byKey(ValueKey('record-duration-$minutes')),
          findsOneWidget,
        );
      }
      await tester.tap(find.byKey(const ValueKey('record-duration-30')));
      await tester.pumpAndSettle();
      expect(
        find.textContaining('Запись начата: Первый (30 мин)'),
        findsOneWidget,
      );
      final active = (await recorder.listRecordings()).single;
      expect(active.status, 'recording');
      expect(active.durationSeconds, 1800);
      client.streams.single.add(<int>[10, 20, 30]);
      await tester.pump(const Duration(milliseconds: 20));

      // Recordings sheet lists the active recording with a stop action.
      await tester.tap(find.byKey(const ValueKey('iptv-recordings-button')));
      await tester.pumpAndSettle();
      expect(find.text('Записи эфира'), findsOneWidget);
      expect(
        find.byKey(ValueKey('recording-stop-${active.id}')),
        findsOneWidget,
      );
      await tester.tap(find.byKey(ValueKey('recording-stop-${active.id}')));
      await tester.pumpAndSettle();
      expect(find.byKey(ValueKey('recording-stop-${active.id}')), findsNothing);
      expect(
        find.byKey(ValueKey('recording-play-${active.id}')),
        findsOneWidget,
      );
      expect(find.textContaining('Готово'), findsOneWidget);

      // Play finished recording through the injected callback.
      await tester.tap(find.byKey(ValueKey('recording-play-${active.id}')));
      await tester.pumpAndSettle();
      expect(opened, hasLength(1));
      expect(opened.single.$1, active.filePath);
      expect(opened.single.$2, active.title);
      expect(storage.files[active.filePath], <int>[10, 20, 30]);

      // Delete removes the recording and shows the empty state.
      await tester.tap(find.byKey(ValueKey('recording-delete-${active.id}')));
      await tester.pumpAndSettle();
      expect(find.text('Записей пока нет'), findsOneWidget);
      expect(storage.files.containsKey(active.filePath), isFalse);
      await tester.tap(find.text('Закрыть'));
      await tester.pumpAndSettle();
    });

    testWidgets('finished recording without callback shows path snackbar', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now),
      ], clock: () => now);
      final client = _StreamTestClient();
      final recorder = DvrRecorder(
        client: client,
        storage: _MemoryDvrStorage(),
        clock: () => DateTime(2026, 12, 31, 12, 0, 5),
      );
      addTearDown(() async {
        recorder.dispose();
        for (final stream in client.streams) {
          if (!stream.isClosed) await stream.close();
        }
      });
      final channel = IptvChannel.fromJson(_channelJson(now: now));
      final started = await recorder.startRecording(
        channel: channel,
        duration: const Duration(minutes: 15),
      );
      await recorder.stopRecording(started.id);

      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            dvrRecorder: recorder,
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('iptv-recordings-button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(ValueKey('recording-play-${started.id}')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Воспроизведение недоступно'), findsOneWidget);
      expect(find.textContaining(started.filePath), findsOneWidget);
    });

    testWidgets('unsupported recording shows honest Russian snackbar', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now),
      ], clock: () => now);
      final recorder = DvrRecorder(storage: _UnsupportedDvrStorage());
      addTearDown(recorder.dispose);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            dvrRecorder: recorder,
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('iptv-record-ch1')));
      await tester.pumpAndSettle();
      expect(
        find.text('Запись эфира доступна на Android и Desktop'),
        findsOneWidget,
      );
      expect(find.byKey(const ValueKey('record-duration-15')), findsNothing);

      await tester.tap(find.byKey(const ValueKey('iptv-recordings-button')));
      await tester.pumpAndSettle();
      expect(find.text('Записей пока нет'), findsOneWidget);
    });

    testWidgets('publishes favorite channels to Android TV launcher', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(
          now: now,
          id: 'ch1',
          name: 'Первый',
          currentTitle: 'Новости',
          logo: 'https://tv.example/ch1.png',
        ),
        _channelJson(now: now, id: 'ch2', name: 'Второй'),
      ], clock: () => now);
      final platform = _FakeTvPlatform();
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            tvPlatform: platform,
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-tv-publish-button')),
        findsOneWidget,
      );
      // No favorites yet → falls back to channels, publishes both.
      await tester.tap(find.byKey(const ValueKey('iptv-tv-publish-button')));
      await tester.pumpAndSettle();
      expect(platform.published, hasLength(2));
      expect(platform.published.first.id, 'ch1');
      expect(platform.published.first.name, 'Первый');
      expect(platform.published.first.number, 1);
      expect(platform.published.first.description, 'Новости');
      expect(platform.published.first.iconUrl, 'https://tv.example/ch1.png');
      expect(platform.published.first.deepLink, 'omnicinema://channel/ch1');
      expect(platform.published.first.color, 0xFF7C5CFF);
      expect(find.text('Опубликовано каналов: 2'), findsOneWidget);

      // With favorite ch2 the published list contains only favorites.
      _clearSnacks(tester);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('iptv-fav-ch2')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('iptv-tv-publish-button')));
      await tester.pumpAndSettle();
      expect(platform.published, hasLength(1));
      expect(platform.published.single.id, 'ch2');
      expect(platform.published.single.number, 1);

      // Publish error surfaces a Russian snackbar.
      _clearSnacks(tester);
      await tester.pumpAndSettle();
      platform.failPublish = true;
      await tester.tap(find.byKey(const ValueKey('iptv-tv-publish-button')));
      await tester.pumpAndSettle();
      expect(
        find.textContaining('Не удалось опубликовать каналы'),
        findsOneWidget,
      );
    });

    testWidgets('TV publish button is hidden when platform is unsupported', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(now: now),
      ], clock: () => now);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            tvPlatform: const UnsupportedTvPlatform(),
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('iptv-tv-publish-button')),
        findsNothing,
      );
    });

    testWidgets('occupies 320 px without overflow in list and EPG grid', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(320, 640);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final now = DateTime(2026, 12, 31, 12, 0);
      final controller = await _makeController(<Map<String, dynamic>>[
        _channelJson(
          now: now,
          currentTitle: 'Очень длинная текущая передача для проверки вёрстки',
          nextTitle: 'Следующая длинная передача',
        ),
        _channelJson(
          now: now,
          id: 'ch2',
          name: 'Второй канал с длинным названием',
          group: 'Развлекательные',
        ),
      ], clock: () => now);
      final recorder = DvrRecorder(storage: _MemoryDvrStorage());
      addTearDown(recorder.dispose);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: IptvScreen(
            controller: controller,
            clock: () => now,
            dvrRecorder: recorder,
            onPlay: (_) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.tap(find.widgetWithText(ChoiceChip, 'Сетка EPG'));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.tap(find.widgetWithText(ChoiceChip, 'Список'));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    });
  });
}
