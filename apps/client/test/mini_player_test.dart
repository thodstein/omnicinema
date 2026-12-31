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
import 'package:omnicinema/features/player/mini_player_controller.dart';
import 'package:omnicinema/features/player/mini_player_overlay.dart';
import 'package:omnicinema/features/player/pip_platform.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/player/system_brightness.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

import 'support/player_fakes.dart';

const _card = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
);

const _source = PlayableSource(
  sourceId: 'kodik:1',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/matrix.m3u8',
);

MockClient _mockClient() => MockClient((request) async {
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
  if (path == '/api/v1/intro/markers') {
    return http.Response(
      jsonEncode({'enabled': false, 'intro': [], 'credits': []}),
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

Future<
  ({
    PlayerController controller,
    FakeBackend backend,
    LocalizationController hub,
  })
>
_createPlayer({bool open = true}) async {
  final client = _mockClient();
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.off,
      ),
    ),
  );
  await hub.init();
  final backend = FakeBackend();
  final controller = PlayerController(
    api: OmniHubClient(client: client),
    localizationApi: LocalizationApi(client: client),
    hub: hub,
    backendFactory: () => backend,
    voiceBackendFactory: FakeBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: MemoryPlaybackPreferencesStore(
      const PlaybackPreferences(scrobblingEnabled: false),
    ),
    deviceClass: 'desktop',
  );
  if (open) {
    await controller.open(
      const PlaybackRequest(
        card: _card,
        sources: [_source],
        autoLocalize: false,
      ),
    );
  }
  return (controller: controller, backend: backend, hub: hub);
}

void main() {
  test(
    'MiniPlayerController attaches, replaces, detaches, closes and disposes',
    () async {
      final p1 = await _createPlayer();
      final p2 = await _createPlayer();
      final p3 = await _createPlayer();
      final mini = MiniPlayerController();

      expect(mini.isActive, isFalse);
      expect(mini.controller, isNull);

      mini.attach(p1.controller);
      expect(mini.isActive, isTrue);
      expect(identical(mini.controller, p1.controller), isTrue);
      expect(p1.backend.closed, isFalse);

      // Replacing the controller disposes the previous session.
      mini.attach(p2.controller);
      expect(identical(mini.controller, p2.controller), isTrue);
      expect(p1.backend.closed, isTrue);

      // Attaching the same controller again is a no-op.
      mini.attach(p2.controller);
      expect(p2.backend.closed, isFalse);

      final detached = mini.detach();
      expect(identical(detached, p2.controller), isTrue);
      expect(mini.controller, isNull);
      expect(p2.backend.closed, isFalse);

      mini.attach(p2.controller);
      mini.close();
      expect(mini.controller, isNull);
      expect(p2.backend.closed, isTrue);

      mini.attach(p3.controller);
      mini.dispose();
      expect(mini.controller, isNull);
      expect(p3.backend.closed, isTrue);

      p1.hub.dispose();
      p2.hub.dispose();
      p3.hub.dispose();
    },
  );

  testWidgets('MiniPlayerOverlay renders controls, progress and expand/close', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 720);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final env = await _createPlayer();
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );
    final mini = MiniPlayerController();
    var expandCalls = 0;
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: Scaffold(
          body: MiniPlayerOverlay(
            controller: mini,
            onExpand: () => expandCalls++,
          ),
        ),
      ),
    );
    // No controller attached -> renders nothing.
    expect(find.byKey(const ValueKey('mini-player-overlay')), findsNothing);

    mini.attach(env.controller);
    await tester.pump();
    expect(find.byKey(const ValueKey('mini-player-overlay')), findsOneWidget);
    expect(find.byKey(const ValueKey('mini-player-title')), findsOneWidget);
    expect(find.text('Матрица'), findsOneWidget);
    expect(find.byTooltip('Пауза'), findsOneWidget);
    expect(find.byTooltip('Развернуть'), findsOneWidget);
    expect(find.byTooltip('Закрыть мини-плеер'), findsOneWidget);
    expect(find.byKey(const ValueKey('mini-player-progress')), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('mini-player-toggle')));
    await tester.pump();
    expect(env.backend.snapshot.playing, isFalse);
    expect(find.byTooltip('Смотреть'), findsOneWidget);
    expect(expandCalls, 0);

    await tester.tap(find.byKey(const ValueKey('mini-player-expand')));
    await tester.pump();
    expect(expandCalls, 1);

    // Tapping the video area of the card expands as well.
    final cardCenter = tester.getCenter(
      find.byKey(const ValueKey('mini-player-overlay')),
    );
    await tester.tapAt(cardCenter);
    await tester.pump();
    expect(expandCalls, 2);

    await tester.tap(find.byKey(const ValueKey('mini-player-close')));
    await tester.pump();
    expect(mini.controller, isNull);
    expect(env.backend.closed, isTrue);
    expect(find.byKey(const ValueKey('mini-player-overlay')), findsNothing);

    mini.dispose();
    env.hub.dispose();
  });

  testWidgets('MiniPlayerOverlay falls back to poster/gradient before ready', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final env = await _createPlayer(open: false);
    final mini = MiniPlayerController();
    mini.attach(env.controller);
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: Scaffold(
          body: MiniPlayerOverlay(controller: mini, onExpand: () {}),
        ),
      ),
    );
    await tester.pump();
    expect(tester.takeException(), isNull);
    expect(find.byKey(const ValueKey('mini-player-overlay')), findsOneWidget);
    expect(find.byIcon(Icons.movie_outlined), findsOneWidget);
    final title = tester.widget<Text>(
      find.byKey(const ValueKey('mini-player-title')),
    );
    expect(title.data, isEmpty);
    mini.close();
    mini.dispose();
    env.hub.dispose();
  });

  testWidgets('PlayerScreen minimize attaches controller and skips dispose', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 720);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final env = await _createPlayer();
    env.backend.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );
    final mini = MiniPlayerController();
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: PlayerScreen(
          controller: env.controller,
          miniPlayer: mini,
          pipPlatform: const UnsupportedPipPlatform(),
          systemBrightness: const NoopSystemBrightness(),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 50));

    final minimizeButton = find.byKey(const ValueKey('player-minimize-button'));
    expect(minimizeButton, findsOneWidget);
    expect(find.byTooltip('Свернуть в мини-плеер'), findsOneWidget);
    await tester.ensureVisible(minimizeButton);
    await tester.pump();

    await tester.tap(minimizeButton);
    await tester.pump();
    expect(identical(mini.controller, env.controller), isTrue);
    expect(env.backend.closed, isFalse);

    // Disposing the full-screen route keeps the minimized controller alive.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    expect(env.backend.closed, isFalse);
    expect(identical(mini.controller, env.controller), isTrue);

    // Closing the mini-player disposes the controller and backend.
    mini.close();
    await tester.pump();
    expect(mini.controller, isNull);
    expect(env.backend.closed, isTrue);
    mini.dispose();
    env.hub.dispose();
  });

  testWidgets('PlayerScreen without miniPlayer has no minimize and disposes', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 720);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final env = await _createPlayer();
    env.backend.emit(
      playing: false,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 120),
    );
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: PlayerScreen(
          controller: env.controller,
          pipPlatform: const UnsupportedPipPlatform(),
          systemBrightness: const NoopSystemBrightness(),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byKey(const ValueKey('player-minimize-button')), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    expect(env.backend.closed, isTrue);
    env.hub.dispose();
  });
}
