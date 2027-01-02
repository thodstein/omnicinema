import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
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
import 'package:omnicinema/ui/theme.dart';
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

/// Playback store that fails a configurable number of loads, then succeeds.
class _FlakyPlaybackStore implements PlaybackPreferencesStore {
  _FlakyPlaybackStore(this.value, {this.failLoads = 0, this.failSaves = 0});

  PlaybackPreferences value;
  int failLoads;
  int failSaves;
  int loadCalls = 0;
  int saveCalls = 0;

  @override
  Future<PlaybackPreferences> load() async {
    loadCalls++;
    if (failLoads > 0) {
      failLoads--;
      throw StateError('storage unavailable');
    }
    return value;
  }

  @override
  Future<void> save(PlaybackPreferences preferences) async {
    saveCalls++;
    if (failSaves > 0) {
      failSaves--;
      throw StateError('storage unavailable');
    }
    value = preferences;
  }
}

class _Deps {
  _Deps({required this.updates, required this.vpn, required this.account});

  final UpdateController updates;
  final VpnController vpn;
  final AccountController account;

  void dispose() {
    vpn.dispose();
    account.dispose();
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
        (request) async => http.Response(
          '{"items":[]}',
          200,
          headers: const <String, String>{
            'content-type': 'application/json; charset=utf-8',
          },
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
          headers: const <String, String>{
            'content-type': 'application/json; charset=utf-8',
          },
        ),
      ),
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
  return _Deps(updates: updates, vpn: vpn, account: account);
}

Future<void> _pumpSettings(
  WidgetTester tester, {
  required _Deps deps,
  required PlaybackPreferencesStore playbackStore,
  TranslationPreferencesStore? translationStore,
  TvPreferencesController? tvController,
  Size size = const Size(1100, 1400),
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  final screen = SettingsScreen(
    updateController: deps.updates,
    vpnController: deps.vpn,
    accountController: deps.account,
    playbackPreferencesStore: playbackStore,
    translationPreferencesStore:
        translationStore ?? MemoryTranslationPreferencesStore(),
  );
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: tvController == null
          ? screen
          : TvPreferencesScope(controller: tvController, child: screen),
    ),
  );
  await tester.pumpAndSettle();
}

Finder get _listScrollable => find.byType(Scrollable).first;

Future<void> _scrollTo(WidgetTester tester, Finder finder) async {
  if (finder.evaluate().isEmpty) {
    final scrollable = _listScrollable;
    final position = tester.state<ScrollableState>(scrollable).position;
    // The list is lazily built: scan downward from the top first, then
    // upward from the bottom for targets located above the viewport.
    position.jumpTo(position.minScrollExtent);
    await tester.pump();
    try {
      await tester.scrollUntilVisible(
        finder,
        400,
        scrollable: scrollable,
        maxScrolls: 80,
      );
    } on StateError {
      position.jumpTo(position.maxScrollExtent);
      await tester.pump();
      await tester.scrollUntilVisible(
        finder,
        -400,
        scrollable: scrollable,
        maxScrolls: 80,
      );
    }
  }
  await tester.pumpAndSettle();
}

Future<void> _tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('renders sync and VPN toggle cards and persists immediately', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = MemoryPlaybackPreferencesStore();
    await _pumpSettings(tester, deps: deps, playbackStore: store);

    final realtimeSwitch = find.byKey(
      const ValueKey('settings-realtime-sync-switch'),
    );
    await _scrollTo(tester, realtimeSwitch);
    expect(
      find.byKey(const ValueKey('settings-card-realtime-sync')),
      findsOneWidget,
    );
    expect(find.text('Синхронизация в реальном времени'), findsOneWidget);
    expect(
      find.text('Обновления с сервера приходят сразу (PocketBase SSE)'),
      findsOneWidget,
    );
    expect(tester.widget<SwitchListTile>(realtimeSwitch).value, isTrue);
    await _tapVisible(tester, realtimeSwitch);
    expect(tester.widget<SwitchListTile>(realtimeSwitch).value, isFalse);
    expect(store.value.realtimeSyncEnabled, isFalse);
    // Unrelated fields stay untouched.
    expect(store.value.killSwitchEnabled, isTrue);
    expect(store.value.heroTrailerEnabled, isTrue);

    final killSwitch = find.byKey(
      const ValueKey('settings-kill-switch-switch'),
    );
    await _scrollTo(tester, killSwitch);
    expect(
      find.byKey(const ValueKey('settings-card-kill-switch')),
      findsOneWidget,
    );
    expect(find.text('Kill-switch VPN'), findsOneWidget);
    expect(
      find.text('Блокировать сеть при обрыве VPN (Android)'),
      findsOneWidget,
    );
    expect(tester.widget<SwitchListTile>(killSwitch).value, isTrue);
    await _tapVisible(tester, killSwitch);
    expect(tester.widget<SwitchListTile>(killSwitch).value, isFalse);
    expect(store.value.killSwitchEnabled, isFalse);
    // The previously toggled realtime flag is preserved.
    expect(store.value.realtimeSyncEnabled, isFalse);
  });

  testWidgets('toggle card shows load error and recovers on retry', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = _FlakyPlaybackStore(
      const PlaybackPreferences(realtimeSyncEnabled: false),
      failLoads: 100,
    );
    await _pumpSettings(tester, deps: deps, playbackStore: store);

    final retry = find.byKey(const ValueKey('settings-realtime-sync-retry'));
    await _scrollTo(tester, retry);
    expect(
      find.byKey(const ValueKey('settings-realtime-sync-load-error')),
      findsOneWidget,
    );
    expect(
      find.descendant(
        of: find.byKey(const ValueKey('settings-card-realtime-sync')),
        matching: find.text('Не удалось загрузить настройку'),
      ),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('settings-realtime-sync-switch')),
      findsNothing,
    );
    store.failLoads = 0;
    final callsBeforeRetry = store.loadCalls;
    await _tapVisible(tester, retry);
    final realtimeSwitch = find.byKey(
      const ValueKey('settings-realtime-sync-switch'),
    );
    expect(realtimeSwitch, findsOneWidget);
    expect(tester.widget<SwitchListTile>(realtimeSwitch).value, isFalse);
    expect(store.loadCalls, greaterThan(callsBeforeRetry));
  });

  testWidgets('toggle card reverts and reports a save failure', (tester) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = _FlakyPlaybackStore(
      const PlaybackPreferences(killSwitchEnabled: true),
      failSaves: 1,
    );
    await _pumpSettings(tester, deps: deps, playbackStore: store);

    final killSwitch = find.byKey(
      const ValueKey('settings-kill-switch-switch'),
    );
    await _scrollTo(tester, killSwitch);
    expect(tester.widget<SwitchListTile>(killSwitch).value, isTrue);
    await _tapVisible(tester, killSwitch);
    expect(store.saveCalls, 1);
    expect(store.value.killSwitchEnabled, isTrue);
    // The switch reverted to the persisted value with a Russian snackbar.
    expect(tester.widget<SwitchListTile>(killSwitch).value, isTrue);
    expect(find.text('Не удалось сохранить настройку'), findsOneWidget);
  });

  testWidgets('playback card shows all new controls with defaults', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = MemoryPlaybackPreferencesStore();
    await _pumpSettings(tester, deps: deps, playbackStore: store);

    await _scrollTo(
      tester,
      find.byKey(const ValueKey('settings-card-playback')),
    );

    Future<void> expectSwitch(String key, bool expected) async {
      final finder = find.byKey(ValueKey(key));
      await _scrollTo(tester, finder);
      expect(
        tester.widget<SwitchListTile>(finder).value,
        expected,
        reason: key,
      );
    }

    await expectSwitch('playback-hero-trailer-switch', true);
    expect(find.text('Фон-трейлер на главной'), findsOneWidget);
    await expectSwitch('playback-hdr-tonemapping-switch', true);
    expect(find.text('HDR/тонемаппинг'), findsOneWidget);
    await expectSwitch('playback-dual-subtitles-switch', false);
    expect(find.text('Вторые субтитры (dual subs)'), findsOneWidget);

    final audioButton = find.byKey(
      const ValueKey('playback-audio-device-button'),
    );
    await _scrollTo(tester, audioButton);
    expect(find.text('Аудио-устройство'), findsOneWidget);
    expect(
      tester
          .widget<Text>(
            find.byKey(const ValueKey('playback-audio-device-value')),
          )
          .data,
      'Системное по умолчанию',
    );

    await expectSwitch('playback-speed-monitor-switch', true);
    expect(find.text('Мониторинг скорости сети'), findsOneWidget);

    final threshold = find.byKey(
      const ValueKey('playback-network-speed-threshold-slider'),
    );
    await _scrollTo(tester, threshold);
    final slider = tester.widget<Slider>(threshold);
    expect(slider.min, 256);
    expect(slider.max, 20000);
    expect(slider.value, 1500);
    expect(slider.divisions, 309);
    expect(find.text('Порог скорости: 1500 Кбит/с'), findsOneWidget);

    await expectSwitch('playback-auto-switch-slow-switch', false);
    expect(
      find.text('Автопереключение на HLS при медленной сети'),
      findsOneWidget,
    );

    // SponsorBlock: all 9 allowed categories with Russian labels.
    const labels = <String, String>{
      'sponsor': 'Спонсор',
      'selfpromo': 'Самореклама',
      'interaction': 'Взаимодействие',
      'intro': 'Интро',
      'outro': 'Титры',
      'preview': 'Превью',
      'music_offtopic': 'Музыка',
      'filler': 'Заполнитель',
      'poi_highlight': 'Ключевые моменты',
    };
    await _scrollTo(
      tester,
      find.byKey(const ValueKey('playback-sponsorblock-poi_highlight')),
    );
    expect(find.textContaining('SponsorBlock'), findsWidgets);
    for (final entry in labels.entries) {
      final chip = find.byKey(ValueKey('playback-sponsorblock-${entry.key}'));
      expect(chip, findsOneWidget, reason: entry.key);
      expect(
        tester.widget<FilterChip>(chip).selected,
        !{
          'preview',
          'music_offtopic',
          'filler',
          'poi_highlight',
        }.contains(entry.key),
      );
      expect(
        find.descendant(of: chip, matching: find.text(entry.value)),
        findsOneWidget,
      );
    }
    expect(
      find.byKey(const ValueKey('playback-sponsorblock-empty')),
      findsNothing,
    );
  });

  testWidgets(
    'playback card saves new fields: toggles, threshold, audio device, '
    'SponsorBlock (and keeps external toggles)',
    (tester) async {
      final deps = await _createDeps();
      addTearDown(deps.dispose);
      final store = MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(
          realtimeSyncEnabled: false,
          killSwitchEnabled: false,
        ),
      );
      await _pumpSettings(tester, deps: deps, playbackStore: store);

      await _scrollTo(
        tester,
        find.byKey(const ValueKey('settings-card-playback')),
      );

      for (final key in <String>[
        'playback-hero-trailer-switch',
        'playback-hdr-tonemapping-switch',
        'playback-dual-subtitles-switch',
        'playback-speed-monitor-switch',
        'playback-auto-switch-slow-switch',
      ]) {
        await _tapVisible(tester, find.byKey(ValueKey(key)));
      }

      final threshold = find.byKey(
        const ValueKey('playback-network-speed-threshold-slider'),
      );
      await _scrollTo(tester, threshold);
      tester.widget<Slider>(threshold).onChanged!(1900);
      await tester.pumpAndSettle();
      expect(find.text('Порог скорости: 1920 Кбит/с'), findsOneWidget);
      tester.widget<Slider>(threshold).onChanged!(99999);
      await tester.pumpAndSettle();
      expect(find.text('Порог скорости: 20000 Кбит/с'), findsOneWidget);
      tester.widget<Slider>(threshold).onChanged!(1);
      await tester.pumpAndSettle();
      expect(find.text('Порог скорости: 256 Кбит/с'), findsOneWidget);
      tester.widget<Slider>(threshold).onChanged!(4096);
      await tester.pumpAndSettle();
      expect(find.text('Порог скорости: 4096 Кбит/с'), findsOneWidget);

      // Audio device dialog: choose a value, then reset to system default.
      final audioButton = find.byKey(
        const ValueKey('playback-audio-device-button'),
      );
      await _scrollTo(tester, audioButton);
      await _tapVisible(tester, audioButton);
      expect(find.text('Аудио-устройство'), findsWidgets);
      await tester.enterText(
        find.byKey(const ValueKey('playback-audio-device-field')),
        '  hdmi:1  ',
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-audio-device-save')),
      );
      expect(
        tester
            .widget<Text>(
              find.byKey(const ValueKey('playback-audio-device-value')),
            )
            .data,
        'hdmi:1',
      );

      await _tapVisible(tester, audioButton);
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-audio-device-reset')),
      );
      expect(
        tester
            .widget<Text>(
              find.byKey(const ValueKey('playback-audio-device-value')),
            )
            .data,
        'Системное по умолчанию',
      );

      await _tapVisible(tester, audioButton);
      await tester.enterText(
        find.byKey(const ValueKey('playback-audio-device-field')),
        'usb-dac',
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-audio-device-save')),
      );
      expect(
        tester
            .widget<Text>(
              find.byKey(const ValueKey('playback-audio-device-value')),
            )
            .data,
        'usb-dac',
      );

      // SponsorBlock chips: select preview + music_offtopic, deselect sponsor.
      final previewChip = find.byKey(
        const ValueKey('playback-sponsorblock-preview'),
      );
      await _scrollTo(tester, previewChip);
      await _tapVisible(tester, previewChip);
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-sponsorblock-music_offtopic')),
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-sponsorblock-sponsor')),
      );
      expect(tester.widget<FilterChip>(previewChip).selected, isTrue);

      await _scrollTo(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      expect(find.text('Настройки воспроизведения сохранены'), findsOneWidget);
      final saved = store.value;
      expect(saved.heroTrailerEnabled, isFalse);
      expect(saved.hdrToneMapping, isFalse);
      expect(saved.dualSubtitlesEnabled, isTrue);
      expect(saved.audioDevice, 'usb-dac');
      expect(saved.speedMonitorEnabled, isFalse);
      expect(saved.networkSpeedThresholdKbps, 4096);
      expect(saved.autoSwitchOnSlow, isTrue);
      expect(saved.sponsorBlockCategories, <String>[
        'selfpromo',
        'interaction',
        'intro',
        'outro',
        'preview',
        'music_offtopic',
      ]);
      // Fields owned by the sync/VPN cards survive the playback save.
      expect(saved.realtimeSyncEnabled, isFalse);
      expect(saved.killSwitchEnabled, isFalse);

      // Deselecting every category shows the disabled hint and saves empty.
      for (final category in <String>[
        'selfpromo',
        'interaction',
        'intro',
        'outro',
        'preview',
        'music_offtopic',
      ]) {
        final chip = find.byKey(ValueKey('playback-sponsorblock-$category'));
        await _scrollTo(tester, chip);
        await _tapVisible(tester, chip);
      }
      expect(
        find.byKey(const ValueKey('playback-sponsorblock-empty')),
        findsOneWidget,
      );
      expect(
        find.text('SponsorBlock выключен: ни одна категория не выбрана'),
        findsOneWidget,
      );
      await _scrollTo(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      await _tapVisible(
        tester,
        find.byKey(const ValueKey('playback-save-button')),
      );
      expect(store.value.sponsorBlockCategories, isEmpty);
      expect(store.value.realtimeSyncEnabled, isFalse);
    },
  );

  testWidgets('backup card exports JSON, validates import and reloads UI', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final copied = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, (call) async {
          if (call.method == 'Clipboard.setData') {
            final args = (call.arguments as Map).cast<String, Object?>();
            copied.add(args['text'] as String);
          }
          return null;
        });
    addTearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(SystemChannels.platform, null);
    });

    final playbackStore = MemoryPlaybackPreferencesStore(
      const PlaybackPreferences(
        preferredStudio: 'Дубляж',
        realtimeSyncEnabled: false,
        sponsorBlockCategories: <String>['intro', 'outro'],
        networkSpeedThresholdKbps: 1500,
      ),
    );
    final translationStore = MemoryTranslationPreferencesStore(
      const TranslationPreferences(autoTranslate: true),
    );
    final tvStore = MemoryTvPreferencesStore(
      const TvPreferences(
        screensaverEnabled: false,
        screensaverMinutes: 15,
        hiddenRows: <TvHomeRow>{TvHomeRow.favorites},
      ),
    );
    final tvController = TvPreferencesController(store: tvStore);
    await tvController.init();
    addTearDown(tvController.dispose);

    await _pumpSettings(
      tester,
      deps: deps,
      playbackStore: playbackStore,
      translationStore: translationStore,
      tvController: tvController,
      size: const Size(1100, 1600),
    );

    final exportButton = find.byKey(
      const ValueKey('settings-backup-export-button'),
    );
    await _scrollTo(tester, exportButton);
    expect(find.text('Резервная копия настроек и профилей'), findsOneWidget);
    await _tapVisible(tester, exportButton);

    expect(find.text('Резервная копия настроек'), findsOneWidget);
    expect(find.text('JSON скопирован в буфер обмена'), findsOneWidget);
    final jsonText = tester
        .widget<SelectableText>(
          find.byKey(const ValueKey('settings-backup-export-json')),
        )
        .data!;
    final decoded = jsonDecode(jsonText) as Map<String, dynamic>;
    expect(decoded['format'], 'omnicinema-backup');
    expect(decoded['version'], 1);
    expect(
      (decoded['playback'] as Map<String, dynamic>)['preferred_studio'],
      'Дубляж',
    );
    expect(
      (decoded['playback'] as Map<String, dynamic>)['realtime_sync_enabled'],
      isFalse,
    );
    expect(
      (decoded['playback'] as Map<String, dynamic>)['sponsor_block_categories'],
      <String>['intro', 'outro'],
    );
    expect(decoded['translation'], <String, dynamic>{'auto_translate': true});
    final tvSection = decoded['tv'] as Map<String, dynamic>;
    expect(tvSection['screensaver_enabled'], isFalse);
    expect(tvSection['screensaver_minutes'], 15);
    expect(copied, <String>[jsonText]);
    expect(jsonText.contains('PIN'), isFalse);

    await _tapVisible(
      tester,
      find.byKey(const ValueKey('settings-backup-close-button')),
    );
    expect(find.text('Резервная копия настроек'), findsNothing);

    // Import: invalid format stays in the dialog with a Russian error.
    final importButton = find.byKey(
      const ValueKey('settings-backup-import-button'),
    );
    await _scrollTo(tester, importButton);
    await _tapVisible(tester, importButton);
    expect(find.text('Импорт из JSON'), findsOneWidget);
    final importField = find.byKey(
      const ValueKey('settings-backup-import-field'),
    );
    await tester.enterText(
      importField,
      '{"format":"other","version":1,"playback":{}}',
    );
    await _tapVisible(
      tester,
      find.byKey(const ValueKey('settings-backup-import-confirm')),
    );
    expect(
      find.byKey(const ValueKey('settings-backup-import-error')),
      findsOneWidget,
    );
    expect(find.textContaining('Неизвестный формат'), findsOneWidget);
    expect(find.text('Импорт из JSON'), findsOneWidget);

    await tester.enterText(importField, '{broken');
    await _tapVisible(
      tester,
      find.byKey(const ValueKey('settings-backup-import-confirm')),
    );
    expect(find.textContaining('Некорректный JSON'), findsOneWidget);

    // Valid backup replaces playback, translation and TV preferences.
    final importedTv = const TvPreferences(
      screensaverEnabled: true,
      screensaverMinutes: 30,
      rowOrder: <TvHomeRow>[
        TvHomeRow.favorites,
        TvHomeRow.continueWatching,
        TvHomeRow.watchlist,
        TvHomeRow.catalogShelves,
      ],
      hiddenRows: <TvHomeRow>{TvHomeRow.watchlist},
    );
    final backup = <String, dynamic>{
      'format': 'omnicinema-backup',
      'version': 1,
      'exported_at': '2027-01-02T00:00:00.000Z',
      'playback': <String, dynamic>{
        'preferred_studio': 'AniLibria',
        'realtime_sync_enabled': true,
        'hero_trailer_enabled': false,
        'audio_device': ' hdmi-2 ',
        'network_speed_threshold_kbps': 2048,
        'sponsor_block_categories': <String>['preview'],
      },
      'translation': <String, dynamic>{'auto_translate': false},
      'tv': importedTv.toJson(),
    };
    await tester.enterText(importField, jsonEncode(backup));
    await _tapVisible(
      tester,
      find.byKey(const ValueKey('settings-backup-import-confirm')),
    );
    expect(
      find.text('Настройки импортированы из резервной копии'),
      findsOneWidget,
    );

    final expected = PlaybackPreferences.fromJson(
      backup['playback'] as Map<String, dynamic>,
    );
    expect(playbackStore.value, expected);
    expect(playbackStore.value.preferredStudio, 'AniLibria');
    expect(playbackStore.value.realtimeSyncEnabled, isTrue);
    expect(playbackStore.value.heroTrailerEnabled, isFalse);
    expect(playbackStore.value.audioDevice, 'hdmi-2');
    expect(playbackStore.value.networkSpeedThresholdKbps, 2048);
    expect(playbackStore.value.sponsorBlockCategories, <String>['preview']);
    expect(translationStore.value.autoTranslate, isFalse);
    expect(tvController.value.screensaverEnabled, isTrue);
    expect(tvController.value.screensaverMinutes, 30);
    expect(tvController.value.rowOrder, <TvHomeRow>[
      TvHomeRow.favorites,
      TvHomeRow.continueWatching,
      TvHomeRow.watchlist,
      TvHomeRow.catalogShelves,
    ]);
    expect(tvController.value.isRowVisible(TvHomeRow.watchlist), isFalse);
    expect(tvController.value.isRowVisible(TvHomeRow.favorites), isTrue);

    // The UI reloaded from the store after the import.
    final realtimeSwitch = find.byKey(
      const ValueKey('settings-realtime-sync-switch'),
    );
    await _scrollTo(tester, realtimeSwitch);
    expect(tester.widget<SwitchListTile>(realtimeSwitch).value, isTrue);

    final threshold = find.byKey(
      const ValueKey('playback-network-speed-threshold-slider'),
    );
    await _scrollTo(tester, threshold);
    expect(find.text('Порог скорости: 2048 Кбит/с'), findsOneWidget);
    expect(
      tester
          .widget<Text>(
            find.byKey(const ValueKey('playback-audio-device-value')),
          )
          .data,
      'hdmi-2',
    );
    expect(
      tester
          .widget<SwitchListTile>(
            find.byKey(const ValueKey('playback-hero-trailer-switch')),
          )
          .value,
      isFalse,
    );
    final previewChip = find.byKey(
      const ValueKey('playback-sponsorblock-preview'),
    );
    await _scrollTo(tester, previewChip);
    expect(tester.widget<FilterChip>(previewChip).selected, isTrue);
    expect(
      tester
          .widget<FilterChip>(
            find.byKey(const ValueKey('playback-sponsorblock-sponsor')),
          )
          .selected,
      isFalse,
    );
    expect(
      find.byKey(const ValueKey('playback-sponsorblock-empty')),
      findsNothing,
    );
  });

  testWidgets('backup export error shows retry and recovers', (tester) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async => null,
    );
    addTearDown(
      () => messenger.setMockMethodCallHandler(SystemChannels.platform, null),
    );
    final store = _FlakyPlaybackStore(
      const PlaybackPreferences(preferredStudio: 'Дубляж'),
    );
    await _pumpSettings(tester, deps: deps, playbackStore: store);

    final exportButton = find.byKey(
      const ValueKey('settings-backup-export-button'),
    );
    await _scrollTo(tester, exportButton);
    await tester.ensureVisible(exportButton);
    await tester.pumpAndSettle();
    store.failLoads = 1;
    await tester.tap(exportButton);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('settings-backup-error')), findsOneWidget);
    expect(find.text('Не удалось экспортировать настройки'), findsOneWidget);
    final retry = find.byKey(const ValueKey('settings-backup-retry'));
    expect(retry, findsOneWidget);
    await _tapVisible(tester, retry);
    expect(find.text('Резервная копия настроек'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('settings-backup-export-json')),
      findsOneWidget,
    );
    await _tapVisible(
      tester,
      find.byKey(const ValueKey('settings-backup-close-button')),
    );
    expect(find.byKey(const ValueKey('settings-backup-error')), findsNothing);
  });

  testWidgets('new settings lay out without overflow at 1280x720 TV', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = MemoryPlaybackPreferencesStore();
    await _pumpSettings(
      tester,
      deps: deps,
      playbackStore: store,
      size: const Size(1280, 720),
    );
    expect(tester.takeException(), isNull);

    final keys = <String>[
      'settings-card-kill-switch',
      'settings-card-realtime-sync',
      'settings-card-backup',
      'settings-card-playback',
      'playback-hero-trailer-switch',
      'playback-audio-device-button',
      'playback-speed-monitor-switch',
      'playback-network-speed-threshold-slider',
      'playback-auto-switch-slow-switch',
      'playback-sponsorblock-sponsor',
      'playback-sponsorblock-poi_highlight',
      'playback-save-button',
      'about-licenses-button',
    ];
    for (final key in keys) {
      await _scrollTo(tester, find.byKey(ValueKey(key)));
      expect(tester.takeException(), isNull, reason: key);
    }
  });

  testWidgets('new settings lay out without overflow at 320 px', (
    tester,
  ) async {
    final deps = await _createDeps();
    addTearDown(deps.dispose);
    final store = MemoryPlaybackPreferencesStore();
    await _pumpSettings(
      tester,
      deps: deps,
      playbackStore: store,
      size: const Size(320, 900),
    );
    expect(tester.takeException(), isNull);

    for (final key in <String>[
      'settings-card-kill-switch',
      'settings-card-realtime-sync',
      'settings-backup-import-button',
      'playback-hdr-tonemapping-switch',
      'playback-audio-device-button',
      'playback-network-speed-threshold-slider',
      'playback-sponsorblock-poi_highlight',
      'playback-save-button',
    ]) {
      await _scrollTo(tester, find.byKey(ValueKey(key)));
      expect(tester.takeException(), isNull, reason: key);
    }
  });
}
