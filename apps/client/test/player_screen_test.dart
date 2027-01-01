import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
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
import 'package:omnicinema/features/player/pip_platform.dart';
import 'package:omnicinema/features/player/playback_backend.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/player/system_brightness.dart';

import 'support/player_fakes.dart';

class FakePipPlatform implements PipPlatform {
  FakePipPlatform({this.supported = true, this.enterResult = true});

  bool supported;
  bool enterResult;
  int enterCalls = 0;

  @override
  Future<bool> isSupported() async => supported;

  @override
  Future<bool> enter({int width = 16, int height = 9}) async {
    enterCalls++;
    return enterResult;
  }
}

class FakeSystemBrightness implements SystemBrightness {
  FakeSystemBrightness({this.apply = true});

  bool apply;
  final List<double> values = [];
  int resetCalls = 0;

  @override
  Future<bool> set(double value) async {
    values.add(value);
    return apply;
  }

  @override
  Future<void> reset() async {
    resetCalls++;
  }
}

class _ScreenHub {
  int createJobCalls = 0;
  Map<String, dynamic>? markersResponse;
  late final MockClient client = MockClient((request) async {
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
    if (path == '/api/v1/localization/jobs' && request.method == 'POST') {
      createJobCalls++;
      return http.Response(
        jsonEncode({
          'id': 'job-screen',
          'status': 'done',
          'progress': 100,
          'stage': 'Готово',
          'result': {
            'mode': 'subtitles',
            'target_language': 'ru',
            'source_language': 'en',
            'cues': 1,
            'translated': true,
            'subtitle_url': '/api/v1/localization/files/job-screen/subs.ru.srt',
          },
        }),
        200,
        headers: headers,
      );
    }
    if (path == '/api/v1/intro/markers') {
      return http.Response(
        jsonEncode(
          markersResponse ?? {'enabled': false, 'intro': [], 'credits': []},
        ),
        200,
        headers: headers,
      );
    }
    if (path == '/api/v1/localization/files/job-screen/subs.ru.srt') {
      return http.Response(
        '1\n00:00:01,000 --> 00:00:02,000\nПривет\n',
        200,
        headers: {'content-type': 'text/plain; charset=utf-8'},
      );
    }
    return http.Response(
      jsonEncode({'error': 'not found'}),
      404,
      headers: headers,
    );
  });
}

Future<
  ({
    PlayerController controller,
    FakeBackend primary,
    FakeBackend voice,
    AppDatabase db,
    LibraryRepository repo,
    LocalizationController hub,
  })
>
_createController(
  _ScreenHub api, {
  MediaCard? card,
  List<PlayableSource>? sources,
  int season = 0,
  int episode = 0,
  List<MediaTrackInfo> audioTracks = const [],
  List<MediaTrackInfo> subtitleTracks = const [],
}) async {
  final db = openMemoryDatabase();
  final repo = LibraryRepository(db);
  final hub = LocalizationController(
    api: LocalizationApi(client: api.client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.subtitles,
      ),
    ),
  );
  await hub.init();
  final primary = FakeBackend()
    ..initialAudioTracks = audioTracks
    ..initialSubtitleTracks = subtitleTracks;
  final voice = FakeBackend();
  final controller = PlayerController(
    api: OmniHubClient(client: api.client),
    localizationApi: LocalizationApi(client: api.client),
    hub: hub,
    library: repo,
    backendFactory: () => primary,
    voiceBackendFactory: () => voice,
    voiceResolver: FakeVoiceResolver(),
  );
  await controller.open(
    PlaybackRequest(
      card:
          card ??
          const MediaCard(
            id: 'yts:1',
            mediaType: 'movie',
            category: 'movies',
            title: 'Матрица',
            imdbId: 'tt0133093',
          ),
      sources:
          sources ??
          const [
            PlayableSource(
              sourceId: 'kodik:1',
              providerName: 'kodik',
              sourceType: 'hls',
              title: 'Матрица 1080p',
              quality: '1080p',
              playUrl: 'https://cdn.example/matrix.m3u8',
            ),
            PlayableSource(
              sourceId: 'alloha:1',
              providerName: 'alloha',
              sourceType: 'hls',
              title: 'Матрица 720p',
              quality: '720p',
              playUrl: 'https://cdn.example/matrix-720.m3u8',
            ),
          ],
      season: season,
      episode: episode,
      autoLocalize: false,
    ),
  );
  return (
    controller: controller,
    primary: primary,
    voice: voice,
    db: db,
    repo: repo,
    hub: hub,
  );
}

Future<void> _pumpPlayer(
  WidgetTester tester,
  PlayerController controller, {
  PipPlatform? pipPlatform,
  SystemBrightness? systemBrightness,
}) async {
  tester.view.physicalSize = const Size(1280, 720);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: PlayerScreen(
        controller: controller,
        pipPlatform: pipPlatform ?? const UnsupportedPipPlatform(),
        systemBrightness: systemBrightness ?? const NoopSystemBrightness(),
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 50));
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  testWidgets('player UI controls play/pause, seek, gestures and back', (
    tester,
  ) async {
    final api = _ScreenHub();
    final h = await _createController(api);
    h.primary.emit(
      playing: true,
      position: const Duration(seconds: 30),
      duration: const Duration(seconds: 120),
    );
    await _pumpPlayer(tester, h.controller);

    expect(find.text('Матрица'), findsOneWidget);
    expect(find.text('Источники'), findsOneWidget);
    expect(find.text('Дорожки'), findsOneWidget);
    expect(find.text('RU-локализация'), findsOneWidget);
    expect(find.text('00:30'), findsOneWidget);
    expect(find.text('02:00'), findsOneWidget);

    // Pause via center control.
    await tester.tap(find.byTooltip('Пауза'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.playing, isFalse);

    // Resume.
    await tester.tap(find.byTooltip('Смотреть'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.playing, isTrue);

    // +10s button.
    await tester.tap(find.byTooltip('Вперёд на 10 секунд'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.position, const Duration(seconds: 40));

    // Double tap on the right third seeks +10s.
    await tester.tapAt(const Offset(1100, 360));
    await tester.pump(const Duration(milliseconds: 60));
    await tester.tapAt(const Offset(1100, 360));
    await tester.pump(const Duration(milliseconds: 400));
    expect(h.primary.snapshot.position, const Duration(seconds: 50));

    // Vertical swipe on the left dims the video (brightness gesture).
    await tester.dragFrom(const Offset(200, 420), const Offset(0, -180));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.textContaining('Яркость'), findsOneWidget);

    // Vertical swipe on the right raises volume.
    await h.controller.setVolume(40);
    await tester.dragFrom(const Offset(900, 420), const Offset(0, -160));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.controller.volume, greaterThan(40));
    expect(find.textContaining('Громкость'), findsOneWidget);

    // Single tap hides controls, second tap shows them again.
    await tester.tapAt(const Offset(300, 360));
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('Источники'), findsNothing);
    await tester.tapAt(const Offset(300, 360));
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('Источники'), findsOneWidget);

    // Dispose closes the backend.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    expect(h.primary.closed, isTrue);
    await h.db.close();
    h.hub.dispose();
  });

  testWidgets('source, track, speed and RU-localization sheets work', (
    tester,
  ) async {
    final api = _ScreenHub();
    final h = await _createController(
      api,
      audioTracks: const [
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
      ],
      subtitleTracks: const [
        MediaTrackInfo(
          id: '3',
          kind: 'subtitle',
          title: 'English',
          language: 'eng',
        ),
      ],
    );
    h.primary.emit(
      playing: false,
      position: const Duration(seconds: 10),
      duration: const Duration(seconds: 300),
    );
    await _pumpPlayer(tester, h.controller);

    // Sources sheet: switch to second source preserving position.
    await tester.tap(find.text('Источники'));
    await tester.pumpAndSettle();
    expect(find.text('Источники и зеркала'), findsOneWidget);
    await tester.tap(find.text('Матрица 720p'));
    await tester.pumpAndSettle();
    expect(h.primary.openedUrls.last, 'https://cdn.example/matrix-720.m3u8');
    expect(h.primary.openedPositions.last, const Duration(seconds: 10));
    expect(h.controller.activeIndex, 1);

    // Tracks sheet: select Russian audio and English subtitles.
    await tester.tap(find.text('Дорожки'));
    await tester.pumpAndSettle();
    expect(find.text('Дорожки'), findsWidgets);
    await tester.tap(find.text('Русский дубляж'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.selectedAudio, contains('2'));
    await tester.scrollUntilVisible(
      find.textContaining('English'),
      120,
      scrollable: find
          .descendant(
            of: find.byType(BottomSheet),
            matching: find.byType(Scrollable),
          )
          .last,
    );
    await tester.tap(find.textContaining('English'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.selectedSubtitles, contains('3'));
    // Close sheet.
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();

    // Speed sheet.
    await tester.tap(find.textContaining('Скорость'));
    await tester.pumpAndSettle();
    expect(find.text('Скорость воспроизведения'), findsOneWidget);
    await tester.tap(find.text('1.5×'));
    await tester.pumpAndSettle();
    expect(h.controller.playbackRate, 1.5);
    expect(h.primary.rates.last, 1.5);

    // RU localization sheet: subtitles mode attaches WebVTT.
    await tester.tap(find.text('RU-локализация'));
    await tester.pumpAndSettle();
    expect(
      find.textContaining('Если в потоке нет русской озвучки'),
      findsOneWidget,
    );
    await tester.tap(find.widgetWithText(FilledButton, 'Субтитры'));
    for (var i = 0; i < 40 && !h.controller.ruSubtitleAttached; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
    await tester.pump(const Duration(milliseconds: 50));
    expect(api.createJobCalls, 1);
    expect(h.controller.ruSubtitleAttached, isTrue);
    expect(
      h.primary.externalSubtitles['ru-localization'],
      startsWith('WEBVTT'),
    );
    expect(h.controller.localizationPhase, LocalizationPhase.ready);
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    await h.db.close();
    h.hub.dispose();
  });

  testWidgets('buffer HUD on pause, auto-next banner and fatal error retry', (
    tester,
  ) async {
    final api = _ScreenHub();
    final seriesCard = const MediaCard(
      id: 'series:1',
      mediaType: 'series',
      category: 'series',
      title: 'Тестовый сериал',
    );
    final h = await _createController(
      api,
      card: seriesCard,
      season: 1,
      episode: 1,
      sources: const [
        PlayableSource(
          sourceId: 'kodik:1',
          providerName: 'kodik',
          sourceType: 'hls',
          title: 'Серия 1',
          quality: '1080p',
          playUrl: 'https://cdn.example/s1e1.m3u8',
        ),
      ],
    );
    h.controller.cacheStats = const TorrentCacheStats(
      statString: 'Torrent in DL',
      seeders: 12,
      peers: 3,
      downloadSpeed: 2097152,
      preloadedBytes: 50 * 1024 * 1024,
      preloadSize: 100 * 1024 * 1024,
    );
    h.primary.emit(
      playing: false,
      position: const Duration(seconds: 5),
      duration: const Duration(seconds: 100),
    );
    await _pumpPlayer(tester, h.controller);

    expect(find.text('Буфер TorrServer'), findsOneWidget);
    expect(find.textContaining('Torrent in DL'), findsOneWidget);
    expect(find.textContaining('сиды 12'), findsOneWidget);
    expect(find.textContaining('50%'), findsOneWidget);

    h.primary.emit(
      playing: true,
      position: const Duration(seconds: 90),
      duration: const Duration(seconds: 100),
    );
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.textContaining('Следующая серия через'), findsOneWidget);
    await tester.tap(find.text('Отмена'));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.controller.autoNextCountdown, -1);
    expect(find.textContaining('Следующая серия через'), findsNothing);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    await h.db.close();
    h.hub.dispose();

    // Fatal error screen with retry.
    final api2 = _ScreenHub();
    final h2 = await _createController(api2);
    h2.primary.failNextOpen = true;
    await h2.controller.open(
      PlaybackRequest(
        card: const MediaCard(
          id: 'yts:bad',
          mediaType: 'movie',
          category: 'movies',
          title: 'Плохой фильм',
        ),
        sources: const [
          PlayableSource(
            sourceId: 'bad',
            providerName: 'kodik',
            sourceType: 'hls',
            title: 'Плохой источник',
            quality: '1080p',
            playUrl: 'https://bad.example/film.m3u8',
          ),
        ],
        autoLocalize: false,
      ),
    );
    await _pumpPlayer(tester, h2.controller);
    expect(
      find.textContaining('Не удалось воспроизвести ни один источник'),
      findsOneWidget,
    );
    expect(find.text('Повторить'), findsOneWidget);
    await tester.tap(find.text('Повторить'));
    await tester.pump(const Duration(milliseconds: 100));
    expect(h2.controller.fatalError, isNull);
    expect(h2.primary.openedUrls, contains('https://bad.example/film.m3u8'));

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    await h2.db.close();
    h2.hub.dispose();
  });

  testWidgets('player keyboard/D-pad: Space, Escape, arrows and volume', (
    tester,
  ) async {
    final api = _ScreenHub();
    final h = await _createController(api);
    h.primary.emit(
      playing: false,
      position: const Duration(seconds: 20),
      duration: const Duration(seconds: 120),
    );
    await _pumpPlayer(tester, h.controller);
    expect(find.text('Источники'), findsOneWidget);

    // Space toggles play/pause.
    await tester.sendKeyEvent(LogicalKeyboardKey.space);
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.playing, isTrue);

    // Escape hides the overlay (Back on a remote closes the overlay first).
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('Источники'), findsNothing);

    // Arrow keys work while controls are hidden and bring them back.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.position, const Duration(seconds: 30));
    expect(find.text('Источники'), findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('Источники'), findsNothing);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.position, const Duration(seconds: 20));

    await h.controller.setVolume(50);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump(const Duration(milliseconds: 50));
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.controller.volume, greaterThan(50));
    expect(find.textContaining('Громкость'), findsOneWidget);

    // M toggles mute.
    await tester.sendKeyEvent(LogicalKeyboardKey.keyM);
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.controller.muted, isTrue);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    await h.db.close();
    h.hub.dispose();
  });

  testWidgets('skip intro and skip credits buttons seek using Hub markers', (
    tester,
  ) async {
    final api = _ScreenHub()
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
    final h = await _createController(api);
    for (var i = 0; i < 30 && h.controller.markers.isEmpty; i++) {
      await tester.pump(const Duration(milliseconds: 10));
    }
    expect(h.controller.markers.isNotEmpty, isTrue);
    h.primary.emit(
      playing: false,
      position: const Duration(seconds: 70),
      duration: const Duration(seconds: 600),
    );
    await _pumpPlayer(tester, h.controller);
    expect(find.text('Пропустить интро'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('skip-intro-button')));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.position, const Duration(seconds: 90));
    expect(find.text('Пропустить интро'), findsNothing);

    h.primary.emit(position: const Duration(seconds: 310));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byKey(const ValueKey('skip-credits-button')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('skip-credits-button')));
    await tester.pump(const Duration(milliseconds: 50));
    expect(h.primary.snapshot.position, const Duration(seconds: 600));

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    await h.db.close();
    h.hub.dispose();
  });

  testWidgets(
    'PiP button appears on supported platforms and reports failures',
    (tester) async {
      final api = _ScreenHub();
      final h = await _createController(api);
      h.primary.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 120),
      );
      final pip = FakePipPlatform();
      await _pumpPlayer(tester, h.controller, pipPlatform: pip);
      expect(find.text('В окне'), findsOneWidget);
      await tester.tap(find.text('В окне'));
      await tester.pump(const Duration(milliseconds: 50));
      expect(pip.enterCalls, 1);
      expect(find.textContaining('Не удалось включить'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(milliseconds: 20));
      await h.db.close();
      h.hub.dispose();

      // Failure path shows a Russian snackbar.
      final api2 = _ScreenHub();
      final h2 = await _createController(api2);
      h2.primary.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 120),
      );
      final failingPip = FakePipPlatform(enterResult: false);
      await _pumpPlayer(tester, h2.controller, pipPlatform: failingPip);
      await tester.tap(find.text('В окне'));
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.textContaining('Не удалось включить'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(milliseconds: 20));
      await h2.db.close();
      h2.hub.dispose();
    },
  );

  testWidgets(
    'TV D-Pad: OK focuses play, arrows seek from root, system BACK hides controls first',
    (tester) async {
      final api = _ScreenHub();
      final h = await _createController(api);
      h.primary.emit(
        playing: true,
        position: const Duration(seconds: 30),
        duration: const Duration(seconds: 120),
      );
      await _pumpPlayer(tester, h.controller);
      expect(find.text('Источники'), findsOneWidget);
      final popScope = find.byWidgetPredicate((widget) => widget is PopScope);
      expect((tester.widget(popScope) as PopScope).canPop, isFalse);

      // Arrows on the root seek instead of jumping into the overlay.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump(const Duration(milliseconds: 50));
      expect(h.primary.snapshot.position, const Duration(seconds: 40));

      // D-Pad OK moves focus to the play/pause button; Enter pauses.
      await tester.sendKeyEvent(LogicalKeyboardKey.select);
      await tester.pump(const Duration(milliseconds: 50));
      expect(find.byTooltip('Пауза'), findsOneWidget);
      final playContext = FocusManager.instance.primaryFocus?.context;
      expect(playContext, isNotNull);
      expect(
        playContext!.findAncestorWidgetOfExactType<IconButton>(),
        isNotNull,
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump(const Duration(milliseconds: 50));
      expect(h.primary.snapshot.playing, isFalse);

      // System BACK (Android TV) hides the overlay before leaving the player.
      await tester.binding.handlePopRoute();
      await tester.pump(const Duration(milliseconds: 350));
      expect(find.text('Источники'), findsNothing);
      expect((tester.widget(popScope) as PopScope).canPop, isTrue);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(milliseconds: 20));
      await h.db.close();
      h.hub.dispose();
    },
  );

  testWidgets(
    'brightness gesture uses native system brightness when available and falls back to overlay',
    (tester) async {
      final api = _ScreenHub();
      final h = await _createController(api);
      h.primary.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 120),
      );
      final native = FakeSystemBrightness(apply: true);
      await _pumpPlayer(tester, h.controller, systemBrightness: native);
      await tester.dragFrom(const Offset(200, 300), const Offset(0, 160));
      await tester.pump(const Duration(milliseconds: 50));
      expect(native.values, isNotEmpty);
      expect(native.values.last, lessThan(1.0));
      expect(find.byKey(const ValueKey('player-dim-layer')), findsNothing);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(milliseconds: 20));
      expect(native.resetCalls, 1);
      await h.db.close();
      h.hub.dispose();

      // Desktop/web fallback: in-app dim overlay is used instead.
      final api2 = _ScreenHub();
      final h2 = await _createController(api2);
      h2.primary.emit(
        playing: true,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 120),
      );
      final fallback = FakeSystemBrightness(apply: false);
      await _pumpPlayer(tester, h2.controller, systemBrightness: fallback);
      await tester.dragFrom(const Offset(200, 300), const Offset(0, 120));
      await tester.pump(const Duration(milliseconds: 50));
      expect(fallback.values, isNotEmpty);
      expect(find.byKey(const ValueKey('player-dim-layer')), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(milliseconds: 20));
      expect(fallback.resetCalls, 0);
      await h2.db.close();
      h2.hub.dispose();
    },
  );
}
