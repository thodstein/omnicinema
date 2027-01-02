import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_models.dart';
import 'package:omnicinema/features/iptv/iptv_multiview_screen.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';

import 'support/player_fakes.dart';

const String _aceId = '0123456789abcdef0123456789abcdef01234567';
const String _aceId2 = 'abcdef0123456789abcdef0123456789abcd';

const HubSettings _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

/// Controllable fake Hub for IPTV channel list + AceStream start endpoint.
class _HubServer {
  _HubServer({
    List<Map<String, dynamic>>? channels,
    this.acePlayUrl = 'https://ace.example/live.m3u8',
    this.aceStatus = 200,
    this.aceError = '',
    this.throwOnAce = false,
  }) : channels = channels ?? <Map<String, dynamic>>[];

  final List<Map<String, dynamic>> channels;
  String acePlayUrl;
  int aceStatus;
  String aceError;
  bool throwOnAce;
  final List<Map<String, dynamic>> aceRequests = <Map<String, dynamic>>[];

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
    if (request.url.path == '/api/v1/iptv/acestream/start' &&
        request.method == 'POST') {
      expect(request.headers['Authorization'], 'Bearer hub-token');
      final decoded = jsonDecode(request.body);
      if (decoded is Map<String, dynamic>) aceRequests.add(decoded);
      if (throwOnAce) throw http.ClientException('network down');
      if (aceStatus != 200) {
        return http.Response(
          jsonEncode({'error': aceError}),
          aceStatus,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      return http.Response(
        jsonEncode({'play_url': acePlayUrl}),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    if (request.url.path == '/api/v1/iptv/programs/search') {
      return http.Response(
        jsonEncode({'items': <Object>[], 'total': 0}),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    return http.Response('{}', 404);
  });
}

Future<IptvController> _makeController(
  _HubServer server, {
  DateTime Function()? clock,
}) async {
  final client = server.client;
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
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

Map<String, dynamic> _aceOnlyChannelJson() => <String, dynamic>{
  'id': 'ace1',
  'name': 'Ace Кино',
  'group': 'Кино',
  'source': 'playlist_ace',
  'ace_stream_id': _aceId,
  'has_acestream': true,
  'streams': <Map<String, dynamic>>[
    <String, dynamic>{
      'url': 'acestream://$_aceId',
      'source': 'ace',
      'priority': 1,
    },
  ],
};

Map<String, dynamic> _mixedChannelJson() => <String, dynamic>{
  'id': 'mix1',
  'name': 'Смешанный',
  'group': 'Кино',
  'source': 'playlist_mixed',
  'ace_stream_id': _aceId,
  'has_acestream': true,
  'streams': <Map<String, dynamic>>[
    <String, dynamic>{
      'url': 'acestream://$_aceId',
      'source': 'ace',
      'priority': 1,
    },
    <String, dynamic>{
      'url': 'https://tv.example/mix1.m3u8',
      'source': 'primary',
      'priority': 2,
    },
  ],
};

Future<List<PlaybackRequest>> _pumpScreen(
  WidgetTester tester, {
  required IptvController controller,
  required DateTime now,
}) async {
  tester.view.physicalSize = const Size(1280, 900);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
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
  return played;
}

void main() {
  const now = _FixedNow();

  group('IptvChannel AceStream fields', () {
    test('parses source, ace_stream_id and has_acestream', () {
      final channel = IptvChannel.fromJson(<String, dynamic>{
        'id': 'ace1',
        'name': 'AceStream Кино',
        'group': 'Кино',
        'source': 'iptv_primary_ru',
        'ace_stream_id': _aceId,
        'has_acestream': true,
        'streams': <Map<String, dynamic>>[
          <String, dynamic>{
            'url': 'https://cdn.example/ace1.m3u8',
            'source': 'cdn',
            'priority': 1,
          },
        ],
      });
      expect(channel.source, 'iptv_primary_ru');
      expect(channel.aceStreamId, _aceId);
      expect(channel.hasAceStream, isTrue);
      expect(channel.isAceStream, isTrue);
      expect(channel.aceStreamContentId, _aceId);
      expect(channel.hasPlayableMirror, isTrue);
      expect(channel.playableMirrorCount, 1);
      expect(channel.canPlay, isTrue);

      final urlOnly = IptvChannel.fromJson(<String, dynamic>{
        'id': 'ace2',
        'name': 'AceStream URL',
        'streams': <Map<String, dynamic>>[
          <String, dynamic>{
            'url': 'acestream://$_aceId2',
            'source': 'ace',
            'priority': 1,
          },
        ],
      });
      expect(urlOnly.hasAceStream, isFalse);
      expect(urlOnly.isAceStream, isTrue);
      expect(urlOnly.aceStreamContentId, _aceId2);
      expect(urlOnly.hasPlayableMirror, isFalse);
      expect(urlOnly.playableMirrorCount, 0);
      expect(urlOnly.canPlay, isTrue);

      final queryForm = IptvChannel.fromJson(<String, dynamic>{
        'id': 'ace3',
        'name': 'AceStream Query',
        'streams': <Map<String, dynamic>>[
          <String, dynamic>{
            'url': 'acestream://?id=$_aceId2',
            'source': 'ace',
            'priority': 1,
          },
        ],
      });
      expect(queryForm.isAceStream, isTrue);
      expect(queryForm.aceStreamContentId, _aceId2);
      expect(queryForm.hasPlayableMirror, isFalse);

      final flagOnly = IptvChannel.fromJson(<String, dynamic>{
        'id': 'ace4',
        'name': 'Флаг',
        'has_acestream': true,
      });
      expect(flagOnly.hasAceStream, isTrue);
      expect(flagOnly.isAceStream, isFalse);
      expect(flagOnly.aceStreamContentId, '');
      expect(flagOnly.canPlay, isFalse);

      final plain = IptvChannel.fromJson(<String, dynamic>{
        'id': 'ch1',
        'name': 'Первый',
        'streams': <Map<String, dynamic>>[
          <String, dynamic>{
            'url': 'https://tv.example/ch1.m3u8',
            'source': 'primary',
            'priority': 1,
          },
        ],
      });
      expect(plain.source, '');
      expect(plain.aceStreamId, '');
      expect(plain.hasAceStream, isFalse);
      expect(plain.isAceStream, isFalse);
      expect(plain.aceStreamContentId, '');
      expect(plain.hasPlayableMirror, isTrue);
    });

    test(
      'buildPlaybackRequest skips acestream:// mirrors (HTTP first)',
      () async {
        final controller = await _makeController(_HubServer());
        final channel = IptvChannel(
          id: 'mix',
          name: 'Смешанный',
          aceStreamId: _aceId,
          hasAceStream: true,
          streams: const <IptvMirror>[
            IptvMirror(url: 'acestream://$_aceId', source: 'ace', priority: 1),
            IptvMirror(
              url: 'https://cdn.example/mix1.m3u8',
              source: 'cdn1',
              priority: 2,
            ),
            IptvMirror(
              url: 'https://cdn2.example/mix2.m3u8',
              source: 'cdn2',
              priority: 3,
            ),
          ],
        );
        expect(channel.hasPlayableMirror, isTrue);
        expect(channel.playableMirrorCount, 2);
        final request = controller.buildPlaybackRequest(channel);
        expect(request.sources.map((s) => s.playUrl), <String>[
          'https://cdn.example/mix1.m3u8',
          'https://cdn2.example/mix2.m3u8',
        ]);
        expect(
          request.sources.any((s) => s.playUrl.startsWith('acestream://')),
          isFalse,
        );
        expect(request.sources.first.providerName, 'cdn1');

        final aceOnly = IptvChannel(
          id: 'aceOnly',
          name: 'Только Ace',
          aceStreamId: _aceId,
          streams: const <IptvMirror>[
            IptvMirror(url: 'acestream://$_aceId', source: 'ace'),
          ],
        );
        expect(controller.buildPlaybackRequest(aceOnly).sources, isEmpty);
      },
    );
  });

  group('IptvController.startAceStream', () {
    test('returns play_url and builds hls/http playback requests', () async {
      final server = _HubServer(acePlayUrl: 'https://ace.example/live.m3u8');
      final controller = await _makeController(server);
      var notifications = 0;
      controller.addListener(() => notifications++);

      final url = await controller.startAceStream(' $_aceId ');
      expect(url, 'https://ace.example/live.m3u8');
      expect(controller.aceStreamError, isNull);
      expect(controller.aceStreamStarting, isFalse);
      expect(notifications, greaterThanOrEqualTo(2));
      expect(server.aceRequests.single, <String, dynamic>{'id': _aceId});

      final channel = IptvChannel(
        id: 'ace1',
        name: 'Ace Кино',
        logo: 'https://tv.example/ace1.png',
        aceStreamId: _aceId,
        hasAceStream: true,
      );
      final request = controller.buildAceStreamPlaybackRequest(channel, url!);
      expect(request.card.id, 'iptv:ace1');
      expect(request.card.title, 'Ace Кино');
      expect(request.card.posterUrl, 'https://tv.example/ace1.png');
      expect(request.card.mediaType, 'iptv');
      expect(request.saveHistory, isFalse);
      expect(request.autoLocalize, isFalse);
      expect(request.sources.single.playUrl, url);
      expect(request.sources.single.sourceType, 'hls');
      expect(request.sources.single.providerName, 'AceStream');
      expect(request.sources.single.sourceId, 'iptv:ace1:acestream');

      final httpRequest = controller.buildAceStreamPlaybackRequest(
        channel,
        'https://ace.example/live.mp4',
      );
      expect(httpRequest.sources.single.sourceType, 'http');

      final secondServer = _HubServer(
        acePlayUrl: 'https://ace2.example/stream.m3u8',
      );
      final secondController = await _makeController(secondServer);
      final secondChannel = IptvChannel(
        id: 'ace2',
        name: 'Ace 2',
        aceStreamId: _aceId2,
      );
      final playback = await secondController.startAceStreamPlayback(
        secondChannel,
      );
      expect(playback, isNotNull);
      expect(
        playback!.sources.single.playUrl,
        'https://ace2.example/stream.m3u8',
      );
      expect(playback.sources.single.sourceType, 'hls');
      expect(secondServer.aceRequests.single, <String, dynamic>{'id': _aceId2});
    });

    test(
      'maps 503/400 server messages and generic fallback honestly',
      () async {
        final server = _HubServer(
          aceStatus: 503,
          aceError: IptvController.aceStreamUnavailableMessage,
        );
        final controller = await _makeController(server);
        var notifications = 0;
        controller.addListener(() => notifications++);

        expect(await controller.startAceStream(_aceId), isNull);
        expect(
          controller.aceStreamError,
          'AceStream недоступен: движок не запущен или не отвечает',
        );
        expect(controller.aceStreamStarting, isFalse);
        expect(notifications, greaterThanOrEqualTo(2));

        server
          ..aceStatus = 400
          ..aceError = 'некорректный идентификатор AceStream';
        expect(await controller.startAceStream(_aceId), isNull);
        expect(
          controller.aceStreamError,
          'некорректный идентификатор AceStream',
        );

        server
          ..aceStatus = 500
          ..aceError = 'внутренняя ошибка сервера';
        expect(await controller.startAceStream(_aceId), isNull);
        expect(controller.aceStreamError, 'AceStream недоступен');

        server.throwOnAce = true;
        expect(await controller.startAceStream(_aceId), isNull);
        expect(controller.aceStreamError, 'AceStream недоступен');

        server.throwOnAce = false;
        final before = server.aceRequests.length;
        expect(await controller.startAceStream('   '), isNull);
        expect(controller.aceStreamError, 'AceStream недоступен');
        expect(server.aceRequests.length, before);

        final emptyPlayUrl = _HubServer(acePlayUrl: '   ');
        final emptyController = await _makeController(emptyPlayUrl);
        expect(await emptyController.startAceStream(_aceId), isNull);
        expect(emptyController.aceStreamError, 'AceStream недоступен');

        final disconnectedClient = MockClient(
          (_) async => http.Response('{}', 404),
        );
        final disconnectedHub = LocalizationController(
          api: LocalizationApi(client: disconnectedClient),
          store: MemoryHubSettingsStore(
            const HubSettings(baseUrl: 'http://hub.example:8080', token: ''),
          ),
        );
        await disconnectedHub.init();
        final disconnected = IptvController(
          api: IptvApi(client: disconnectedClient),
          hub: disconnectedHub,
        );
        await disconnected.init();
        expect(await disconnected.startAceStream(_aceId), isNull);
        expect(
          disconnected.aceStreamError,
          'Сначала настройте подключение к Hub',
        );
        disconnected.dispose();
        disconnectedHub.dispose();
      },
    );
  });

  group('AceStream playback flow', () {
    testWidgets('ace-only channel starts through Hub and plays returned URL', (
      tester,
    ) async {
      final server = _HubServer(
        channels: <Map<String, dynamic>>[_aceOnlyChannelJson()],
        acePlayUrl: 'https://ace.example/live.m3u8',
      );
      final controller = await _makeController(server, clock: () => now.value);
      final played = await _pumpScreen(
        tester,
        controller: controller,
        now: now.value,
      );

      expect(find.byKey(const ValueKey('iptv-acestream-ace1')), findsOneWidget);
      expect(find.text('AceStream'), findsWidgets);

      await tester.tap(find.byKey(const ValueKey('iptv-go-live-ace1')));
      await tester.pumpAndSettle();

      expect(server.aceRequests, hasLength(1));
      expect(server.aceRequests.single, <String, dynamic>{'id': _aceId});
      expect(played, hasLength(1));
      final request = played.single;
      expect(request.sources.single.playUrl, 'https://ace.example/live.m3u8');
      expect(request.sources.single.sourceType, 'hls');
      expect(request.sources.single.providerName, 'AceStream');
      expect(request.card.title, 'Ace Кино');
      expect(request.card.id, 'iptv:ace1');
      expect(controller.recentIds, contains('ace1'));
      expect(
        find.byKey(const ValueKey('acestream-unavailable-message')),
        findsNothing,
      );
      expect(tester.takeException(), isNull);
    });

    testWidgets('AceStream failure shows honest message and retry works', (
      tester,
    ) async {
      final server = _HubServer(
        channels: <Map<String, dynamic>>[_aceOnlyChannelJson()],
        aceStatus: 503,
        aceError: IptvController.aceStreamUnavailableMessage,
      );
      final controller = await _makeController(server, clock: () => now.value);
      final played = await _pumpScreen(
        tester,
        controller: controller,
        now: now.value,
      );

      await tester.tap(find.byKey(const ValueKey('iptv-go-live-ace1')));
      await tester.pumpAndSettle();

      expect(server.aceRequests, hasLength(1));
      expect(played, isEmpty);
      expect(
        find.byKey(const ValueKey('acestream-unavailable-message')),
        findsOneWidget,
      );
      expect(
        find.text('AceStream недоступен: движок не запущен или не отвечает'),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);

      // Engine becomes available — retrying the channel succeeds.
      tester
          .state<ScaffoldMessengerState>(find.byType(ScaffoldMessenger))
          .clearSnackBars();
      await tester.pumpAndSettle();
      server
        ..aceStatus = 200
        ..aceError = ''
        ..acePlayUrl = 'https://ace.example/live.mp4';
      await tester.tap(find.byKey(const ValueKey('iptv-go-live-ace1')));
      await tester.pumpAndSettle();
      expect(server.aceRequests, hasLength(2));
      expect(played, hasLength(1));
      expect(
        played.single.sources.single.playUrl,
        'https://ace.example/live.mp4',
      );
      expect(played.single.sources.single.sourceType, 'http');
    });

    testWidgets('network failure shows generic «AceStream недоступен»', (
      tester,
    ) async {
      final server = _HubServer(
        channels: <Map<String, dynamic>>[_aceOnlyChannelJson()],
        throwOnAce: true,
      );
      final controller = await _makeController(server, clock: () => now.value);
      final played = await _pumpScreen(
        tester,
        controller: controller,
        now: now.value,
      );

      await tester.tap(find.byKey(const ValueKey('iptv-go-live-ace1')));
      await tester.pumpAndSettle();
      expect(played, isEmpty);
      expect(
        find.byKey(const ValueKey('acestream-unavailable-message')),
        findsOneWidget,
      );
      expect(find.text('AceStream недоступен'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets(
      'channel with HTTP mirror prefers HTTP; AceStream chip is explicit',
      (tester) async {
        final server = _HubServer(
          channels: <Map<String, dynamic>>[_mixedChannelJson()],
          acePlayUrl: 'https://ace.example/mixed.m3u8',
        );
        final controller = await _makeController(
          server,
          clock: () => now.value,
        );
        final played = await _pumpScreen(
          tester,
          controller: controller,
          now: now.value,
        );

        await tester.tap(find.byKey(const ValueKey('iptv-go-live-mix1')));
        await tester.pumpAndSettle();
        expect(server.aceRequests, isEmpty);
        expect(played, hasLength(1));
        expect(
          played.single.sources.first.playUrl,
          'https://tv.example/mix1.m3u8',
        );

        await tester.tap(find.byKey(const ValueKey('iptv-acestream-mix1')));
        await tester.pumpAndSettle();
        expect(server.aceRequests, hasLength(1));
        expect(played, hasLength(2));
        expect(
          played.last.sources.single.playUrl,
          'https://ace.example/mixed.m3u8',
        );
        expect(played.last.sources.single.sourceType, 'hls');
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets('multiview pane starts ace-only channel through Hub', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final server = _HubServer(acePlayUrl: 'https://ace.example/pane.m3u8');
      final controller = await _makeController(server, clock: () => now.value);
      final created = <FakeBackend>[];
      final channel = IptvChannel.fromJson(_aceOnlyChannelJson());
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
            onPlay: (_) async {},
            initialChannels: <IptvChannel>[channel],
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(server.aceRequests.single, <String, dynamic>{'id': _aceId});
      expect(created, hasLength(1));
      expect(created.single.openedUrls.single, 'https://ace.example/pane.m3u8');
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      expect(created.single.closed, isTrue);
    });
  });
}

class _FixedNow {
  const _FixedNow();
  DateTime get value => DateTime(2027, 1, 2, 12, 0);
}
