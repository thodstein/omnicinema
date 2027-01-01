import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/settings/tv_preferences.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/ambient_background.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:omnicinema/ui/theme_controller.dart';
import 'package:omnicinema/ui/tv_settings_card.dart';
import 'package:shared_preferences/shared_preferences.dart';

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
  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox',
  );

  @override
  Future<VpnState> status() async => VpnState.disconnected;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {}

  @override
  Future<void> disconnect() async {}
}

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

Map<String, String> _jsonHeaders() => const <String, String>{
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

class _FailOnceTranslationStore implements TranslationPreferencesStore {
  bool _failed = false;
  TranslationPreferences value = const TranslationPreferences(
    autoTranslate: true,
  );

  @override
  Future<TranslationPreferences> load() async {
    if (!_failed) {
      _failed = true;
      throw StateError('storage unavailable');
    }
    return value;
  }

  @override
  Future<void> save(TranslationPreferences preferences) async {
    value = preferences;
  }
}

class _Deps {
  _Deps({
    required this.updates,
    required this.vpn,
    required this.account,
    required this.hub,
    required this.profile,
    required this.themeController,
  });

  final UpdateController updates;
  final VpnController vpn;
  final AccountController account;
  final LocalizationController hub;
  final ProfileController profile;
  final ThemeController themeController;

  void dispose() {
    vpn.dispose();
    account.dispose();
    hub.dispose();
    profile.dispose();
    themeController.dispose();
  }
}

Future<_Deps> _createDeps() async {
  SharedPreferences.setMockInitialValues(<String, Object>{});
  final prefs = await SharedPreferences.getInstance();
  final vpn = VpnController(
    platform: _FakeVpnPlatform(),
    store: _MemoryVpnStore(),
  );
  await vpn.init();
  final account = AccountController(
    client: PocketBaseClient(
      client: MockClient(
        (request) async => _json(const <String, Object>{'items': <Object>[]}),
      ),
      baseUrl: 'https://pb.example',
    ),
    preferences: prefs,
  );
  await account.init();
  final updates = UpdateController(
    service: UpdateService(
      client: MockClient((request) async => _json({'error': 'нет сети'}, 404)),
      currentVersion: AppVersion.parse('0.1.0', build: 1),
      requireSignature: false,
      manifestUrls: const <String>[
        'https://mirror.example/omnicinema_update.json',
      ],
      mirrorTemplates: const <String>[],
      installer: _NoopInstaller(),
      platformKey: 'android',
    ),
  );
  final hub = LocalizationController(
    api: LocalizationApi(
      client: MockClient((request) async => _json({'error': 'нет сети'}, 404)),
    ),
    store: _MemoryHubStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.off,
      ),
    ),
  );
  await hub.init();
  final profile = ProfileController(
    preferences: prefs,
    secrets: MemorySecretStore(),
  );
  await profile.init();
  final themeController = ThemeController(preferences: prefs);
  await themeController.init();
  return _Deps(
    updates: updates,
    vpn: vpn,
    account: account,
    hub: hub,
    profile: profile,
    themeController: themeController,
  );
}

Future<void> _pumpSettings(
  WidgetTester tester, {
  required _Deps deps,
  PlaybackPreferencesStore? playbackStore,
  TranslationPreferencesStore? translationStore,
  Future<ScrobbleStatus> Function()? scrobbleStatusLoader,
  bool kidsMode = false,
  ThemeData? theme,
  Size size = const Size(1100, 1400),
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? OmniTheme.dark(),
      home: SettingsScreen(
        updateController: deps.updates,
        vpnController: deps.vpn,
        accountController: deps.account,
        localizationController: deps.hub,
        profileController: deps.profile,
        themeController: deps.themeController,
        playbackPreferencesStore:
            playbackStore ?? MemoryPlaybackPreferencesStore(),
        translationPreferencesStore:
            translationStore ?? MemoryTranslationPreferencesStore(),
        scrobbleStatusLoader: scrobbleStatusLoader,
        kidsMode: kidsMode,
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Finder get _listScrollable => find.byType(Scrollable).first;

/// Scrolls the settings list until the playback card is built (its whole
/// subtree is then in the tree, so individual controls can be addressed).
Future<void> _revealPlayback(WidgetTester tester) async {
  await tester.scrollUntilVisible(
    find.byKey(const ValueKey('settings-card-playback')),
    300,
    scrollable: _listScrollable,
  );
  await tester.pumpAndSettle();
}

Future<void> _tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('renders Aurora layout, sections and all settings cards', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    // Tall viewport so every lazily-built ListView child is mounted.
    await _pumpSettings(tester, deps: deps, size: const Size(1400, 6200));

    expect(find.byType(OmniAmbientBackground), findsOneWidget);
    expect(find.byType(Scaffold), findsOneWidget);
    // Centered content column capped at 1100 px on a wide viewport.
    final listSize = tester.getSize(find.byType(ListView));
    expect(listSize.width, lessThanOrEqualTo(1100));
    expect(listSize.width, 1100);
    expect(find.text('Настройки'), findsOneWidget);
    expect(find.text('НАСТРОЙКИ'), findsOneWidget);

    const sections = <String>[
      'Профиль и доступ',
      'Обновления',
      'VPN и сеть',
      'Локализация',
      'Синхронизация',
      'Оформление',
      'Каталог и перевод',
      'Воспроизведение и субтитры',
      'IPTV и ТВ',
      'О приложении',
    ];
    for (final title in sections) {
      expect(
        find.text(title),
        findsOneWidget,
        reason: 'section «$title» must be rendered once',
      );
    }

    // Existing keys and cards are preserved.
    expect(
      find.byKey(const ValueKey('settings-card-playback')),
      findsOneWidget,
    );
    expect(find.byKey(const Key('check-updates-button')), findsOneWidget);
    expect(find.byKey(const Key('vpn-import-button')), findsOneWidget);
    expect(find.byKey(const Key('account-server-field')), findsOneWidget);
    expect(find.byKey(const ValueKey('tv-settings-card')), findsOneWidget);
    expect(
      find.byKey(const ValueKey('about-third-party-sidecars')),
      findsOneWidget,
    );
    expect(find.text('Экран и заставка'), findsOneWidget);
    expect(find.text('Акцентная палитра'), findsOneWidget);
    expect(find.text('Проверить обновления'), findsOneWidget);
  });

  testWidgets(
    'playback card loads, edits and persists the new playback preferences',
    (tester) async {
      final deps = await _createDeps();
      addTearDown(deps.dispose);
      final store = MemoryPlaybackPreferencesStore();
      await _pumpSettings(tester, deps: deps, playbackStore: store);
      await _revealPlayback(tester);

      // Position slider: 0..50 percent from bottom, integer steps.
      final positionSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-position-slider')),
      );
      expect(positionSlider.min, 0);
      expect(positionSlider.max, 50);
      expect(positionSlider.value, 10);
      expect(find.text('Позиция субтитров (% от низа): 10'), findsOneWidget);
      positionSlider.onChanged!(25);
      await tester.pumpAndSettle();
      expect(find.text('Позиция субтитров (% от низа): 25'), findsOneWidget);

      // Outline slider: 0..4 in 0.5 steps.
      final outlineSlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-outline-slider')),
      );
      expect(outlineSlider.min, 0);
      expect(outlineSlider.max, 4);
      expect(outlineSlider.divisions, 8);
      expect(outlineSlider.value, 1.0);
      expect(find.text('Обводка субтитров: 1.0'), findsOneWidget);
      outlineSlider.onChanged!(2.5);
      await tester.pumpAndSettle();
      expect(find.text('Обводка субтитров: 2.5'), findsOneWidget);

      // Audio delay: -2000..2000 in 50 ms steps, zero allowed.
      final audioDelaySlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-audio-delay-slider')),
      );
      expect(audioDelaySlider.min, -2000);
      expect(audioDelaySlider.max, 2000);
      expect(audioDelaySlider.divisions, 80);
      expect(audioDelaySlider.value, 0);
      expect(find.text('Задержка звука: +0 мс'), findsOneWidget);
      audioDelaySlider.onChanged!(500);
      await tester.pumpAndSettle();
      expect(find.text('Задержка звука: +500 мс'), findsOneWidget);
      // Values between 50 ms grid points are snapped to 50 ms.
      tester
          .widget<Slider>(
            find.byKey(const ValueKey('playback-audio-delay-slider')),
          )
          .onChanged!(124);
      await tester.pumpAndSettle();
      expect(find.text('Задержка звука: +100 мс'), findsOneWidget);
      tester
          .widget<Slider>(
            find.byKey(const ValueKey('playback-audio-delay-slider')),
          )
          .onChanged!(500);
      await tester.pumpAndSettle();

      // Subtitle delay: same range and signed label.
      final subtitleDelaySlider = tester.widget<Slider>(
        find.byKey(const ValueKey('playback-subtitle-delay-slider')),
      );
      expect(subtitleDelaySlider.min, -2000);
      expect(subtitleDelaySlider.max, 2000);
      expect(subtitleDelaySlider.divisions, 80);
      expect(find.text('Задержка субтитров: +0 мс'), findsOneWidget);
      subtitleDelaySlider.onChanged!(-250);
      await tester.pumpAndSettle();
      expect(find.text('Задержка субтитров: -250 мс'), findsOneWidget);

      // Scrobbling / smart downloads / mini player switches.
      expect(find.text('Скробблинг (Trakt / Shikimori)'), findsOneWidget);
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-scrobbling-switch')),
            )
            .value,
        isTrue,
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-scrobbling-switch')),
      );
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-scrobbling-switch')),
            )
            .value,
        isFalse,
      );

      expect(
        find.text('Умные загрузки: следующая серия автоматически'),
        findsOneWidget,
      );
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-smart-downloads-switch')),
            )
            .value,
        isFalse,
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-smart-downloads-switch')),
      );
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-smart-downloads-switch')),
            )
            .value,
        isTrue,
      );

      expect(find.text('Мини-плеер при сворачивании'), findsOneWidget);
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-mini-player-switch')),
            )
            .value,
        isTrue,
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-mini-player-switch')),
      );
      expect(
        tester
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('playback-mini-player-switch')),
            )
            .value,
        isFalse,
      );

      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      expect(find.text('Настройки воспроизведения сохранены'), findsOneWidget);
      expect(store.value.subtitlePosition, 25);
      expect(store.value.subtitleOutline, 2.5);
      expect(store.value.audioDelayMs, 500);
      expect(store.value.subtitleDelayMs, -250);
      expect(store.value.scrobblingEnabled, isFalse);
      expect(store.value.smartDownloadsEnabled, isTrue);
      expect(store.value.miniPlayerEnabled, isFalse);
      // Unrelated preferences keep their defaults.
      expect(store.value.stillWatchingEnabled, isTrue);
      expect(store.value.subtitleFontSize, 30);
      expect(store.value.videoFit, VideoFitMode.contain);
    },
  );

  testWidgets('playback card loads and clamps persisted new fields', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    const stored = PlaybackPreferences(
      subtitlePosition: 99,
      subtitleOutline: -2,
      audioDelayMs: 99999,
      subtitleDelayMs: -99999,
      scrobblingEnabled: false,
      smartDownloadsEnabled: true,
      miniPlayerEnabled: false,
    );
    final store = MemoryPlaybackPreferencesStore(stored);
    await _pumpSettings(tester, deps: deps, playbackStore: store);
    await _revealPlayback(tester);

    expect(find.text('Позиция субтитров (% от низа): 50'), findsOneWidget);
    expect(find.text('Обводка субтитров: 0.0'), findsOneWidget);
    expect(find.text('Задержка звука: +5000 мс'), findsOneWidget);
    expect(find.text('Задержка субтитров: -5000 мс'), findsOneWidget);
    final audioDelaySlider = tester.widget<Slider>(
      find.byKey(const ValueKey('playback-audio-delay-slider')),
    );
    expect(audioDelaySlider.value, 2000);
    final subtitleDelaySlider = tester.widget<Slider>(
      find.byKey(const ValueKey('playback-subtitle-delay-slider')),
    );
    expect(subtitleDelaySlider.value, -2000);
    expect(
      tester
          .widget<SwitchListTile>(
            find.byKey(const ValueKey('playback-scrobbling-switch')),
          )
          .value,
      isFalse,
    );
    expect(
      tester
          .widget<SwitchListTile>(
            find.byKey(const ValueKey('playback-smart-downloads-switch')),
          )
          .value,
      isTrue,
    );
    expect(
      tester
          .widget<SwitchListTile>(
            find.byKey(const ValueKey('playback-mini-player-switch')),
          )
          .value,
      isFalse,
    );
  });

  testWidgets(
    'playback card edits decoder, low-memory mode and poster cache limit',
    (tester) async {
      final deps = await _createDeps();
      addTearDown(deps.dispose);
      final cache = PaintingBinding.instance.imageCache;
      final previousBytes = cache.maximumSizeBytes;
      final previousSize = cache.maximumSize;
      addTearDown(() {
        cache.maximumSizeBytes = previousBytes;
        cache.maximumSize = previousSize;
        cache.clear();
        cache.clearLiveImages();
      });
      final store = MemoryPlaybackPreferencesStore();
      await _pumpSettings(tester, deps: deps, playbackStore: store);
      await _revealPlayback(tester);

      final lowMemory = find.byKey(const ValueKey('settings-low-memory'));
      await tester.ensureVisible(lowMemory);
      await tester.pumpAndSettle();
      expect(tester.widget<SwitchListTile>(lowMemory).value, isFalse);
      expect(find.text('Экономный режим памяти'), findsOneWidget);
      expect(
        find.text(
          'Ограничивает кэш постеров 96 МБ и уменьшает число хранимых '
          'изображений',
        ),
        findsOneWidget,
      );

      // Poster cache slider: 64..1024 MiB in 32 MiB steps, default 256.
      final posterSliderFinder = find.byKey(
        const ValueKey('settings-poster-cache'),
      );
      await tester.ensureVisible(posterSliderFinder);
      await tester.pumpAndSettle();
      final posterSlider = tester.widget<Slider>(posterSliderFinder);
      expect(posterSlider.min, 64);
      expect(posterSlider.max, 1024);
      expect(posterSlider.divisions, 30);
      expect(posterSlider.value, 256);
      expect(find.text('Лимит кэша постеров: 256 МБ'), findsOneWidget);

      // Decoder segmented control: Авто / Аппаратный / Программный.
      final decoder = find.byKey(const ValueKey('settings-decoder-segmented'));
      await tester.ensureVisible(decoder);
      await tester.pumpAndSettle();
      expect(find.text('Декодер видео'), findsOneWidget);
      expect(
        tester.widget<SegmentedButton<VideoDecoderMode>>(decoder).selected,
        {VideoDecoderMode.auto},
      );
      expect(find.text('Авто'), findsWidgets);
      expect(
        find.byKey(const ValueKey('settings-decoder-auto')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('settings-decoder-hardware')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('settings-decoder-software')),
        findsOneWidget,
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('settings-decoder-hardware')),
      );
      expect(
        tester.widget<SegmentedButton<VideoDecoderMode>>(decoder).selected,
        {VideoDecoderMode.hardware},
      );

      // Slider values snap to the 32 MiB grid (500 -> 512).
      tester.widget<Slider>(posterSliderFinder).onChanged!(500);
      await tester.pumpAndSettle();
      expect(find.text('Лимит кэша постеров: 512 МБ'), findsOneWidget);

      // Enabling low-memory caps the effective limit at 96 MiB in the label.
      await _tapVisible(tester, lowMemory);
      await tester.pumpAndSettle();
      expect(tester.widget<SwitchListTile>(lowMemory).value, isTrue);
      expect(
        find.text(
          'Лимит кэша постеров: 96 МБ (экономный режим, задано 512 МБ)',
        ),
        findsOneWidget,
      );

      // Save persists to the memory store and applies the image cache policy.
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      expect(find.text('Настройки воспроизведения сохранены'), findsOneWidget);
      expect(store.value.decoderMode, VideoDecoderMode.hardware);
      expect(store.value.lowMemoryMode, isTrue);
      expect(store.value.posterCacheLimitMb, 512);
      expect(cache.maximumSizeBytes, 96 * 1024 * 1024);
      expect(cache.maximumSize, 120);

      // Turning low-memory off restores the full 512 MiB budget on save.
      await _tapVisible(tester, lowMemory);
      await tester.pumpAndSettle();
      expect(find.text('Лимит кэша постеров: 512 МБ'), findsOneWidget);
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      expect(store.value.lowMemoryMode, isFalse);
      expect(store.value.decoderMode, VideoDecoderMode.hardware);
      expect(store.value.posterCacheLimitMb, 512);
      expect(cache.maximumSizeBytes, 512 * 1024 * 1024);
      expect(cache.maximumSize, 300);
    },
  );

  testWidgets('scrobbling shows generic Hub hint without a loader', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    await _pumpSettings(tester, deps: deps);
    await _revealPlayback(tester);

    expect(
      find.text('Настраивается в Hub (TRAKT_ACCESS_TOKEN / SHIKIMORI_TOKEN)'),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('settings-scrobble-status')),
      findsNothing,
    );
    expect(find.byKey(const ValueKey('settings-scrobble-error')), findsNothing);
    expect(find.byKey(const ValueKey('settings-scrobble-trakt')), findsNothing);
  });

  testWidgets('scrobbling loader renders provider chips and summary', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    var calls = 0;
    Future<ScrobbleStatus> loader() async {
      calls++;
      return const ScrobbleStatus(
        enabled: true,
        providers: <ScrobbleProviderStatus>[
          ScrobbleProviderStatus(id: 'trakt', configured: true),
          ScrobbleProviderStatus(id: 'shikimori', configured: false),
        ],
      );
    }

    await _pumpSettings(tester, deps: deps, scrobbleStatusLoader: loader);
    await _revealPlayback(tester);

    expect(calls, 1);
    expect(
      find.byKey(const ValueKey('settings-scrobble-status')),
      findsOneWidget,
    );
    expect(find.text('Скробблинг Hub: включён'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('settings-scrobble-trakt')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('settings-scrobble-shikimori')),
      findsOneWidget,
    );
    expect(find.text('настроен'), findsOneWidget);
    expect(find.text('не настроен'), findsOneWidget);
    expect(find.text('Trakt: '), findsOneWidget);
    expect(find.text('Shikimori: '), findsOneWidget);
    expect(
      find.text('Настраивается в Hub (TRAKT_ACCESS_TOKEN / SHIKIMORI_TOKEN)'),
      findsNothing,
    );
  });

  testWidgets('scrobbling loader error shows retry and recovers', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    var calls = 0;
    Future<ScrobbleStatus> loader() async {
      calls++;
      if (calls == 1) throw StateError('hub down');
      return const ScrobbleStatus(
        enabled: false,
        providers: <ScrobbleProviderStatus>[
          ScrobbleProviderStatus(id: 'trakt', configured: false),
          ScrobbleProviderStatus(id: 'shikimori', configured: true),
        ],
      );
    }

    await _pumpSettings(tester, deps: deps, scrobbleStatusLoader: loader);
    await _revealPlayback(tester);

    expect(calls, 1);
    expect(
      find.byKey(const ValueKey('settings-scrobble-error')),
      findsOneWidget,
    );
    expect(find.text('Статус скробблинга недоступен'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('settings-scrobble-status')),
      findsNothing,
    );
    final retry = find.byKey(const ValueKey('settings-scrobble-retry'));
    expect(retry, findsOneWidget);
    await _tapVisible(tester, retry);

    expect(calls, 2);
    expect(find.byKey(const ValueKey('settings-scrobble-error')), findsNothing);
    expect(
      find.byKey(const ValueKey('settings-scrobble-status')),
      findsOneWidget,
    );
    expect(find.text('Скробблинг Hub: выключен'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('settings-scrobble-trakt')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('settings-scrobble-shikimori')),
      findsOneWidget,
    );
    expect(find.text('настроен'), findsOneWidget);
    expect(find.text('не настроен'), findsOneWidget);
  });

  testWidgets('appearance card switches theme and accent palette', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    await _pumpSettings(tester, deps: deps);
    await tester.scrollUntilVisible(
      find.byKey(const ValueKey('appearance-theme-segmented')),
      250,
      scrollable: _listScrollable,
    );
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('appearance-theme-segmented')),
      findsOneWidget,
    );
    expect(find.text('Тема и акценты'), findsOneWidget);

    final target = OmniAccentPalette.values.firstWhere(
      (palette) => palette != deps.themeController.accent,
    );
    final targetKey = ValueKey('appearance-accent-${target.name}');
    await _tapVisible(tester, find.byKey(targetKey));
    expect(deps.themeController.accent, target);
    expect(tester.widget<ChoiceChip>(find.byKey(targetKey)).selected, isTrue);

    final segmented = find.byKey(const ValueKey('appearance-theme-segmented'));
    await tester.ensureVisible(segmented);
    await tester.pumpAndSettle();
    await tester.tap(
      find.descendant(of: segmented, matching: find.text('Светлая')),
    );
    await tester.pumpAndSettle();
    expect(deps.themeController.preference, AppThemePreference.light);
  });

  testWidgets('kids layout shows safe mode actions and About card', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    await _pumpSettings(
      tester,
      deps: deps,
      kidsMode: true,
      size: const Size(400, 900),
    );

    expect(find.text('Детский режим'), findsOneWidget);
    expect(find.textContaining('Включён безопасный каталог'), findsOneWidget);
    expect(find.byKey(const ValueKey('kids-exit-button')), findsOneWidget);
    expect(find.text('Выйти из детского режима'), findsOneWidget);
    expect(find.text('Изменить PIN'), findsOneWidget);
    // Standard settings sections are not rendered in Kids mode.
    expect(find.text('Настройки'), findsNothing);
    expect(find.byKey(const Key('vpn-import-button')), findsNothing);
    expect(find.byKey(const ValueKey('settings-card-playback')), findsNothing);
    expect(find.byKey(const ValueKey('about-licenses-button')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('renders without overflow at 320 px in dark and light themes', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    for (final theme in <ThemeData>[OmniTheme.dark(), OmniTheme.light()]) {
      final store = MemoryPlaybackPreferencesStore();
      await _pumpSettings(
        tester,
        deps: deps,
        theme: theme,
        playbackStore: store,
        size: const Size(320, 900),
      );
      expect(tester.takeException(), isNull);
      expect(find.text('Настройки'), findsOneWidget);

      // Walk through the whole list (cards mount lazily) and verify every
      // section lays out without RenderFlex overflow at 320 px.
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('settings-card-playback')),
        300,
        scrollable: _listScrollable,
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await _revealPlayback(tester);
      expect(
        find.byKey(const ValueKey('playback-audio-delay-slider')),
        findsOneWidget,
      );
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('about-licenses-button')),
        300,
        scrollable: _listScrollable,
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(const ValueKey('about-third-party-sidecars')),
        findsOneWidget,
      );

      // Reset between the two theme passes.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    }
  });

  testWidgets('translation card keeps auto-translate toggle and retry', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = MemoryTranslationPreferencesStore();
    await _pumpSettings(tester, deps: deps, translationStore: store);

    final toggle = find.byKey(
      const ValueKey('settings-auto-translate-overview'),
    );
    await tester.scrollUntilVisible(toggle, 250, scrollable: _listScrollable);
    await tester.pumpAndSettle();
    expect(find.text('Каталог и перевод'), findsOneWidget);
    expect(find.text('Перевод описаний'), findsOneWidget);
    expect(tester.widget<SwitchListTile>(toggle).value, isFalse);
    await _tapVisible(tester, toggle);
    expect(store.value.autoTranslate, isTrue);
    expect(tester.widget<SwitchListTile>(toggle).value, isTrue);

    // Load failure shows a Russian error and the retry restores the switch.
    final failing = _FailOnceTranslationStore();
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpAndSettle();
    await _pumpSettings(tester, deps: deps, translationStore: failing);
    final retry = find.byKey(const ValueKey('settings-auto-translate-retry'));
    await tester.scrollUntilVisible(retry, 250, scrollable: _listScrollable);
    await tester.pumpAndSettle();
    expect(
      find.text('Не удалось загрузить настройку перевода'),
      findsOneWidget,
    );
    await _tapVisible(tester, retry);
    expect(
      find.byKey(const ValueKey('settings-auto-translate-retry')),
      findsNothing,
    );
    final loadedToggle = find.byKey(
      const ValueKey('settings-auto-translate-overview'),
    );
    expect(tester.widget<SwitchListTile>(loadedToggle).value, isTrue);
  });

  testWidgets('TvSettingsCard keeps keys, switch and minutes dropdown', (
    tester,
  ) async {
    final store = MemoryTvPreferencesStore();
    final controller = TvPreferencesController(store: store);
    await controller.init();
    addTearDown(controller.dispose);
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(700, 800);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Scaffold(body: TvSettingsCard(controller: controller)),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Экран и заставка'), findsOneWidget);
    expect(find.byKey(const ValueKey('tv-settings-card')), findsOneWidget);
    expect(
      find.textContaining('Заставка появляется на телевизоре при простое'),
      findsOneWidget,
    );
    await tester.tap(
      find.byKey(const ValueKey('tv-screensaver-minutes-dropdown')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('15 мин').last);
    await tester.pumpAndSettle();
    expect(controller.value.screensaverMinutes, 15);
    expect(store.value.screensaverMinutes, 15);
    await tester.tap(
      find.byKey(const ValueKey('tv-screensaver-enabled-switch')),
    );
    await tester.pumpAndSettle();
    expect(controller.value.screensaverEnabled, isFalse);
    expect(store.value.screensaverEnabled, isFalse);
    expect(tester.takeException(), isNull);
  });
}
