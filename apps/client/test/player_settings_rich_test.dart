import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/theme_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _movieCard = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
);

PlaybackRequest _request({
  String url = 'https://cdn.example/matrix.m3u8',
  String localFilePath = '',
}) {
  return PlaybackRequest(
    card: _movieCard,
    sources: localFilePath.isNotEmpty
        ? const []
        : [
            PlayableSource(
              sourceId: 'kodik:1',
              providerName: 'kodik',
              sourceType: 'hls',
              title: 'Матрица',
              quality: '1080p',
              playUrl: url,
            ),
          ],
    saveHistory: false,
    autoLocalize: false,
    localFilePath: localFilePath,
  );
}

MockClient _mockClient() => MockClient((request) async {
  final path = request.url.path;
  final headers = {'content-type': 'application/json; charset=utf-8'};
  if (path == '/api/v1/intro/markers') {
    return http.Response(
      jsonEncode({'enabled': false, 'intro': [], 'credits': []}),
      200,
      headers: headers,
    );
  }
  if (path == '/api/v1/health') {
    return http.Response(
      jsonEncode({
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      }),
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

class _RecordingBackend extends FakeBackend {
  final List<(double, double)> subtitleStyleCalls = [];
  final List<VideoFitMode> videoFitCalls = [];
  final List<String> events = [];

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    events.add('open:$url');
    return super.open(
      url,
      startPosition: startPosition,
      headers: headers,
      title: title,
      autoPlay: autoPlay,
    );
  }

  @override
  Future<void> setSubtitleStyle({
    required double fontSize,
    required double backgroundOpacity,
  }) async {
    subtitleStyleCalls.add((fontSize, backgroundOpacity));
    events.add('subtitle:$fontSize:$backgroundOpacity');
  }

  @override
  Future<void> setVideoFit(VideoFitMode fit) async {
    videoFitCalls.add(fit);
    events.add('fit:${fit.value}');
  }
}

Future<
  ({
    PlayerController controller,
    _RecordingBackend backend,
    LocalizationController hub,
    MemoryPlaybackPreferencesStore prefs,
    MockClient client,
  })
>
_createController(PlaybackPreferences initialPreferences) async {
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
  final backend = _RecordingBackend();
  final prefs = MemoryPlaybackPreferencesStore(initialPreferences);
  final controller = PlayerController(
    api: OmniHubClient(client: client),
    localizationApi: LocalizationApi(client: client),
    hub: hub,
    backendFactory: () => backend,
    voiceBackendFactory: FakeBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: prefs,
    deviceClass: 'desktop',
    startupTimeout: Duration.zero,
  );
  return (
    controller: controller,
    backend: backend,
    hub: hub,
    prefs: prefs,
    client: client,
  );
}

class _NoopInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    return const InstallResult(installed: true, message: 'Готово');
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'Готово',
    );
  }
}

class _MemoryVpnStore implements VpnConfigStore {
  String? value;

  @override
  Future<String?> read() async => value;

  @override
  Future<void> write(String v) async {
    value = v;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

class _FakeVpnPlatform implements VpnPlatform {
  VpnState _state = VpnState.disconnected;

  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox',
  );

  @override
  Future<VpnState> status() async => _state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    _state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    _state = VpnState.disconnected;
  }
}

Future<
  ({UpdateController updates, VpnController vpn, AccountController account})
>
_createSettingsDeps(SharedPreferences prefs) async {
  final vpn = VpnController(
    platform: _FakeVpnPlatform(),
    store: _MemoryVpnStore(),
  );
  await vpn.init();
  final account = AccountController(
    client: PocketBaseClient(
      client: MockClient(
        (request) async => http.Response(
          '{"items":[]}',
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
      baseUrl: 'https://pb.example',
    ),
    preferences: prefs,
  );
  await account.init();
  final updates = UpdateController(
    service: UpdateService(
      client: MockClient(
        (request) async => http.Response(
          '{"error":"нет сети"}',
          404,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
      currentVersion: AppVersion.parse('0.1.0', build: 1),
      requireSignature: false,
      manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
      mirrorTemplates: const [],
      installer: _NoopInstaller(),
      platformKey: 'android',
    ),
  );
  return (updates: updates, vpn: vpn, account: account);
}

Future<void> _pumpSettings(
  WidgetTester tester, {
  required UpdateController updates,
  required VpnController vpn,
  required AccountController account,
  required PlaybackPreferencesStore store,
  ThemeController? themeController,
}) async {
  tester.view.physicalSize = const Size(1000, 1400);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: Scaffold(
        body: SettingsScreen(
          updateController: updates,
          vpnController: vpn,
          accountController: account,
          playbackPreferencesStore: store,
          translationPreferencesStore: MemoryTranslationPreferencesStore(),
          themeController: themeController,
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  test('PlaybackPreferences subtitle style and video fit defaults, clamp and persist', () async {
    const defaults = PlaybackPreferences();
    expect(defaults.subtitleFontSize, 30);
    expect(defaults.subtitleBackgroundOpacity, 0.6);
    expect(defaults.videoFit, VideoFitMode.contain);

    expect(VideoFitMode.contain.value, 'contain');
    expect(VideoFitMode.cover.label, 'Заполнить');
    expect(VideoFitMode.fill.label, 'Растянуть');
    expect(VideoFitMode.parse('cover'), VideoFitMode.cover);
    expect(VideoFitMode.parse(' FILL '), VideoFitMode.fill);
    expect(VideoFitMode.parse('unknown'), VideoFitMode.contain);
    expect(VideoFitMode.parse(null), VideoFitMode.contain);

    expect(PlaybackPreferences.clampSubtitleFontSize(5), 16);
    expect(PlaybackPreferences.clampSubtitleFontSize(99), 48);
    expect(PlaybackPreferences.clampSubtitleFontSize(double.nan), 30);
    expect(PlaybackPreferences.clampSubtitleBackgroundOpacity(-1), 0);
    expect(PlaybackPreferences.clampSubtitleBackgroundOpacity(2), 0.9);
    expect(
      PlaybackPreferences.clampSubtitleBackgroundOpacity(double.infinity),
      0.6,
    );

    // Old call sites keep the defaults for the new fields.
    const legacy = PlaybackPreferences(
      preferredStudio: 'Дубляж',
      autoSkipIntro: true,
    );
    expect(legacy.subtitleFontSize, 30);
    expect(legacy.subtitleBackgroundOpacity, 0.6);
    expect(legacy.videoFit, VideoFitMode.contain);

    const custom = PlaybackPreferences(
      subtitleFontSize: 42,
      subtitleBackgroundOpacity: 0.3,
      videoFit: VideoFitMode.cover,
    );
    expect(
      defaults.copyWith(
        subtitleFontSize: 42,
        subtitleBackgroundOpacity: 0.3,
        videoFit: VideoFitMode.cover,
      ),
      custom,
    );
    expect(
      custom.hashCode,
      const PlaybackPreferences(
        subtitleFontSize: 42,
        subtitleBackgroundOpacity: 0.3,
        videoFit: VideoFitMode.cover,
      ).hashCode,
    );
    expect(custom, isNot(defaults));
    expect(
      custom.copyWith(videoFit: VideoFitMode.fill).videoFit,
      VideoFitMode.fill,
    );
    expect(custom.copyWith(subtitleFontSize: 42), custom);
    expect(custom.copyWith(subtitleBackgroundOpacity: 0.3), custom);

    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);
    expect(await store.load(), const PlaybackPreferences());

    await store.save(custom);
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitleFontSizeKey),
      42,
    );
    expect(
      prefs.getDouble(
        SharedPlaybackPreferencesStore.subtitleBackgroundOpacityKey,
      ),
      0.3,
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.videoFitKey),
      'cover',
    );
    expect(await store.load(), custom);

    // Out-of-range values are clamped on save and on load.
    await store.save(
      const PlaybackPreferences(
        subtitleFontSize: 99,
        subtitleBackgroundOpacity: 5,
        videoFit: VideoFitMode.fill,
      ),
    );
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitleFontSizeKey),
      48,
    );
    expect(
      prefs.getDouble(
        SharedPlaybackPreferencesStore.subtitleBackgroundOpacityKey,
      ),
      0.9,
    );
    final reloadedHigh = await store.load();
    expect(reloadedHigh.subtitleFontSize, 48);
    expect(reloadedHigh.subtitleBackgroundOpacity, 0.9);
    expect(reloadedHigh.videoFit, VideoFitMode.fill);

    await store.save(
      const PlaybackPreferences(
        subtitleFontSize: 1,
        subtitleBackgroundOpacity: -3,
      ),
    );
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitleFontSizeKey),
      16,
    );
    expect(
      prefs.getDouble(
        SharedPlaybackPreferencesStore.subtitleBackgroundOpacityKey,
      ),
      0,
    );
    final reloadedLow = await store.load();
    expect(reloadedLow.subtitleFontSize, 16);
    expect(reloadedLow.subtitleBackgroundOpacity, 0);
    expect(reloadedLow.videoFit, VideoFitMode.contain);

    // Persisted bad values are sanitized on load without throwing.
    await prefs.setString(
      SharedPlaybackPreferencesStore.subtitleFontSizeKey,
      'garbage',
    );
    await prefs.setDouble(
      SharedPlaybackPreferencesStore.subtitleBackgroundOpacityKey,
      5,
    );
    final sanitized = await store.load();
    expect(sanitized.subtitleFontSize, 30);
    expect(sanitized.subtitleBackgroundOpacity, 0.9);

    final memory = MemoryPlaybackPreferencesStore();
    await memory.save(custom);
    expect(await memory.load(), custom);
  });

  test(
    'PlayerController applies persisted subtitle style and video fit on open',
    () async {
      final env = await _createController(
        const PlaybackPreferences(
          subtitleFontSize: 40,
          subtitleBackgroundOpacity: 0.3,
          videoFit: VideoFitMode.cover,
        ),
      );
      await env.controller.open(_request());

      expect(env.backend.openedUrls, ['https://cdn.example/matrix.m3u8']);
      expect(env.backend.subtitleStyleCalls, isNotEmpty);
      expect(env.backend.subtitleStyleCalls.last, (40.0, 0.3));
      expect(env.backend.videoFitCalls.last, VideoFitMode.cover);
      // Settings are pushed before open and re-applied after open.
      final openIndex = env.backend.events.indexOf(
        'open:https://cdn.example/matrix.m3u8',
      );
      expect(openIndex, greaterThan(0));
      expect(
        env.backend.events.take(openIndex),
        containsAll(<String>['subtitle:40.0:0.3', 'fit:cover']),
      );
      expect(env.backend.events.last, 'fit:cover');
      expect(env.controller.playbackPreferences.subtitleFontSize, 40);
      expect(env.controller.playbackPreferences.subtitleBackgroundOpacity, 0.3);
      expect(env.controller.playbackPreferences.videoFit, VideoFitMode.cover);

      env.controller.dispose();
      env.hub.dispose();
    },
  );

  test('PlayerController applies persisted subtitle style and video fit to local files', () async {
    final env = await _createController(
      const PlaybackPreferences(
        subtitleFontSize: 20,
        subtitleBackgroundOpacity: 0.9,
        videoFit: VideoFitMode.fill,
      ),
    );
    await env.controller.open(
      _request(localFilePath: 'C:\\Movies\\matrix.mkv'),
    );

    expect(env.backend.openedUrls, ['C:\\Movies\\matrix.mkv']);
    expect(env.backend.subtitleStyleCalls.last, (20.0, 0.9));
    expect(env.backend.videoFitCalls.last, VideoFitMode.fill);
    expect(env.controller.fatalError, isNull);

    env.controller.dispose();
    env.hub.dispose();
  });

  test(
    'PlayerController runtime setters clamp, persist and push to the backend',
    () async {
      final env = await _createController(const PlaybackPreferences());
      await env.controller.open(_request());
      expect(env.backend.subtitleStyleCalls.last, (30.0, 0.6));
      expect(env.backend.videoFitCalls.last, VideoFitMode.contain);

      var notifications = 0;
      env.controller.addListener(() => notifications++);

      await env.controller.setSubtitleStyle(
        fontSize: 100,
        backgroundOpacity: -1,
      );
      expect(env.controller.playbackPreferences.subtitleFontSize, 48);
      expect(env.controller.playbackPreferences.subtitleBackgroundOpacity, 0);
      expect(env.prefs.value.subtitleFontSize, 48);
      expect(env.prefs.value.subtitleBackgroundOpacity, 0);
      expect(env.backend.subtitleStyleCalls.last, (48.0, 0.0));
      expect(notifications, greaterThan(0));

      notifications = 0;
      await env.controller.setSubtitleStyle(fontSize: 4, backgroundOpacity: 2);
      expect(env.controller.playbackPreferences.subtitleFontSize, 16);
      expect(env.controller.playbackPreferences.subtitleBackgroundOpacity, 0.9);
      expect(env.backend.subtitleStyleCalls.last, (16.0, 0.9));

      await env.controller.setSubtitleStyle(fontSize: 24);
      expect(env.controller.playbackPreferences.subtitleFontSize, 24);
      expect(env.controller.playbackPreferences.subtitleBackgroundOpacity, 0.9);
      expect(env.prefs.value.subtitleFontSize, 24);
      expect(env.backend.subtitleStyleCalls.last, (24.0, 0.9));

      await env.controller.setVideoFit(VideoFitMode.fill);
      expect(env.controller.playbackPreferences.videoFit, VideoFitMode.fill);
      expect(env.prefs.value.videoFit, VideoFitMode.fill);
      expect(env.backend.videoFitCalls.last, VideoFitMode.fill);

      // A subsequent open keeps the runtime-updated values.
      await env.controller.open(_request());
      expect(env.backend.subtitleStyleCalls.last, (24.0, 0.9));
      expect(env.backend.videoFitCalls.last, VideoFitMode.fill);

      env.controller.dispose();
      env.hub.dispose();
    },
  );

  testWidgets('settings playback card edits subtitle style and video fit', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final deps = await _createSettingsDeps(prefs);
    final store = MemoryPlaybackPreferencesStore();
    await _pumpSettings(
      tester,
      updates: deps.updates,
      vpn: deps.vpn,
      account: deps.account,
      store: store,
    );

    final scrollable = find.byType(Scrollable).first;
    final sizeSliderFinder = find.byKey(
      const ValueKey('playback-subtitle-size-slider'),
    );
    await tester.scrollUntilVisible(
      sizeSliderFinder,
      250,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    expect(find.text('Субтитры и кадр'), findsOneWidget);
    expect(find.text('Размер субтитров: 30'), findsOneWidget);
    expect(find.text('Фон субтитров: 60%'), findsOneWidget);

    final sizeSlider = tester.widget<Slider>(sizeSliderFinder);
    expect(sizeSlider.min, 16);
    expect(sizeSlider.max, 48);
    expect(sizeSlider.divisions, 32);
    expect(sizeSlider.value, 30);
    sizeSlider.onChanged!(42);
    await tester.pumpAndSettle();
    expect(find.text('Размер субтитров: 42'), findsOneWidget);

    final bgSliderFinder = find.byKey(
      const ValueKey('playback-subtitle-bg-slider'),
    );
    await tester.scrollUntilVisible(
      bgSliderFinder,
      150,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    final bgSlider = tester.widget<Slider>(bgSliderFinder);
    expect(bgSlider.min, 0);
    expect(bgSlider.max, 0.9);
    expect(bgSlider.divisions, 9);
    expect(bgSlider.value, closeTo(0.6, 1e-9));
    bgSlider.onChanged!(0.3);
    await tester.pumpAndSettle();
    expect(find.text('Фон субтитров: 30%'), findsOneWidget);

    final fitFinder = find.byKey(const ValueKey('playback-video-fit-dropdown'));
    await tester.scrollUntilVisible(fitFinder, 150, scrollable: scrollable);
    await tester.pumpAndSettle();
    await tester.tap(fitFinder);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Заполнить').last);
    await tester.pumpAndSettle();
    final dropdown = tester.widget<DropdownButton<VideoFitMode>>(fitFinder);
    expect(dropdown.value, VideoFitMode.cover);

    await tester.scrollUntilVisible(
      find.byKey(const ValueKey('playback-save-button')),
      150,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('playback-save-button')));
    await tester.pumpAndSettle();
    expect(store.value.subtitleFontSize, 42);
    expect(store.value.subtitleBackgroundOpacity, 0.3);
    expect(store.value.videoFit, VideoFitMode.cover);
  });

  testWidgets(
    'settings playback card loads persisted subtitle style and clamps values',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final deps = await _createSettingsDeps(prefs);
      final store = MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(
          subtitleFontSize: 46,
          subtitleBackgroundOpacity: 0.1,
          videoFit: VideoFitMode.fill,
        ),
      );
      await _pumpSettings(
        tester,
        updates: deps.updates,
        vpn: deps.vpn,
        account: deps.account,
        store: store,
      );

      final scrollable = find.byType(Scrollable).first;
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-subtitle-size-slider')),
        250,
        scrollable: scrollable,
      );
      await tester.pumpAndSettle();
      expect(find.text('Размер субтитров: 46'), findsOneWidget);
      expect(find.text('Фон субтитров: 10%'), findsOneWidget);
      final sizeSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-size-slider')),
      );
      expect(sizeSlider.value, 46);
      final bgSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-bg-slider')),
      );
      expect(bgSlider.value, closeTo(0.1, 1e-9));
      final fitFinder = find.byKey(
        const ValueKey('playback-video-fit-dropdown'),
      );
      await tester.scrollUntilVisible(fitFinder, 150, scrollable: scrollable);
      await tester.pumpAndSettle();
      final dropdown = tester.widget<DropdownButton<VideoFitMode>>(fitFinder);
      expect(dropdown.value, VideoFitMode.fill);

      // A memory store with out-of-range values is clamped defensively.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
      final clampedStore = MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(
          subtitleFontSize: 99,
          subtitleBackgroundOpacity: 5,
          videoFit: VideoFitMode.cover,
        ),
      );
      await _pumpSettings(
        tester,
        updates: deps.updates,
        vpn: deps.vpn,
        account: deps.account,
        store: clampedStore,
      );
      final scrollable2 = find.byType(Scrollable).first;
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('playback-subtitle-size-slider')),
        250,
        scrollable: scrollable2,
      );
      await tester.pumpAndSettle();
      expect(find.text('Размер субтитров: 48'), findsOneWidget);
      expect(find.text('Фон субтитров: 90%'), findsOneWidget);
      final clampedSizeSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-size-slider')),
      );
      expect(clampedSizeSlider.value, 48);
      final clampedBgSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-bg-slider')),
      );
      expect(clampedBgSlider.value, closeTo(0.9, 1e-9));
    },
  );

  testWidgets('settings appearance card switches accent palette', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final deps = await _createSettingsDeps(prefs);
    final themeController = ThemeController(preferences: prefs);
    await themeController.init();
    await _pumpSettings(
      tester,
      updates: deps.updates,
      vpn: deps.vpn,
      account: deps.account,
      store: MemoryPlaybackPreferencesStore(),
      themeController: themeController,
    );

    final scrollable = find.byType(Scrollable).first;
    final target = OmniAccentPalette.values.firstWhere(
      (palette) => palette != themeController.accent,
    );
    final targetKey = ValueKey('appearance-accent-${target.name}');
    await tester.scrollUntilVisible(
      find.byKey(targetKey),
      250,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    expect(find.text('Акцентная палитра'), findsOneWidget);
    for (final palette in OmniAccentPalette.values) {
      final key = ValueKey('appearance-accent-${palette.name}');
      expect(find.byKey(key), findsOneWidget);
      final chip = tester.widget<ChoiceChip>(find.byKey(key));
      expect(chip.selected, palette == themeController.accent);
    }

    await tester.tap(find.byKey(targetKey));
    await tester.pumpAndSettle();
    expect(themeController.accent, target);
    await tester.scrollUntilVisible(
      find.byKey(targetKey),
      100,
      scrollable: scrollable,
    );
    await tester.pumpAndSettle();
    final selectedChip = tester.widget<ChoiceChip>(find.byKey(targetKey));
    expect(selectedChip.selected, isTrue);
  });
}
