import 'dart:convert';
import 'dart:io';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/settings/tv_preferences.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/app_shell.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/screensaver_controller.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:omnicinema/ui/tv_settings_card.dart';
import 'package:shared_preferences/shared_preferences.dart';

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

class _FakeInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    return const InstallResult(installed: true, message: 'ok');
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'ok',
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
    engineVersion: '1.15',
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

const _hubSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

Future<
  ({UpdateController updates, VpnController vpn, AccountController account})
>
_shellControllers() async {
  SharedPreferences.setMockInitialValues({});
  final prefs = await SharedPreferences.getInstance();
  final vpn = VpnController(
    platform: _FakeVpnPlatform(),
    store: _MemoryVpnStore(),
  );
  await vpn.init();
  final accountClient = MockClient((request) async {
    if (request.method == 'GET' &&
        request.url.path.contains('omnicinema_sync')) {
      return http.Response(
        '{"items":[]}',
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    return http.Response(
      '{"id":"rec1"}',
      201,
      headers: {'content-type': 'application/json; charset=utf-8'},
    );
  });
  final account = AccountController(
    client: PocketBaseClient(
      client: accountClient,
      baseUrl: 'https://pb.example',
    ),
    preferences: prefs,
  );
  await account.init();
  final service = UpdateService(
    client: MockClient(
      (request) async => http.Response(
        '{"format":1,"version":"0.2.0","build":2,"assets":{}}',
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      ),
    ),
    currentVersion: AppVersion.parse('0.1.0', build: 1),
    requireSignature: false,
    manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
    mirrorTemplates: const [],
    installer: _FakeInstaller(),
    platformKey: 'android',
  );
  return (
    updates: UpdateController(service: service),
    vpn: vpn,
    account: account,
  );
}

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('TvPreferences', () {
    test('defaults and sanitization', () {
      const defaults = TvPreferences();
      expect(defaults.screensaverEnabled, isTrue);
      expect(defaults.screensaverMinutes, 5);
      expect(defaults.rowOrder, TvPreferences.defaultRowOrder);
      expect(defaults.rowOrder.every(defaults.isRowVisible), isTrue);

      final clampedLow = const TvPreferences(screensaverMinutes: 0).sanitized();
      expect(clampedLow.screensaverMinutes, 1);
      final clampedHigh = const TvPreferences(screensaverMinutes: 999)
          .sanitized();
      expect(clampedHigh.screensaverMinutes, 60);

      final messy = TvPreferences(
        screensaverMinutes: 12,
        rowOrder: const [
          TvHomeRow.catalogShelves,
          TvHomeRow.catalogShelves,
          TvHomeRow.continueWatching,
        ],
        hiddenRows: const {TvHomeRow.watchlist},
      ).sanitized();
      expect(messy.rowOrder, [
        TvHomeRow.catalogShelves,
        TvHomeRow.continueWatching,
        TvHomeRow.favorites,
        TvHomeRow.watchlist,
      ]);
      expect(messy.isRowVisible(TvHomeRow.watchlist), isFalse);
      expect(messy.isRowVisible(TvHomeRow.favorites), isTrue);
    });

    test('row visibility, reorder and JSON roundtrip', () {
      const base = TvPreferences();
      final hidden = base.withRowVisible(TvHomeRow.favorites, false);
      expect(hidden.isRowVisible(TvHomeRow.favorites), isFalse);
      expect(
        hidden
            .withRowVisible(TvHomeRow.favorites, true)
            .isRowVisible(TvHomeRow.favorites),
        isTrue,
      );

      final movedUp = base.moveRow(TvHomeRow.favorites, -1);
      expect(movedUp.rowOrder, [
        TvHomeRow.favorites,
        TvHomeRow.continueWatching,
        TvHomeRow.watchlist,
        TvHomeRow.catalogShelves,
      ]);
      // Edge moves are no-ops.
      expect(base.moveRow(TvHomeRow.continueWatching, -1), base);
      expect(base.moveRow(TvHomeRow.catalogShelves, 1), base);

      final custom = TvPreferences(
        screensaverEnabled: false,
        screensaverMinutes: 15,
        rowOrder: movedUp.rowOrder,
        hiddenRows: const {TvHomeRow.watchlist},
      );
      final restored = TvPreferences.fromJson(
        jsonDecode(jsonEncode(custom.toJson())),
      );
      expect(restored, custom);
      // Tolerant parse of malformed input.
      expect(TvPreferences.fromJson('not-a-map'), const TvPreferences());
      final tolerant = TvPreferences.fromJson({
        'screensaver_enabled': 'yes',
        'screensaver_minutes': 'ten',
        'rows': [
          {'id': 'unknown', 'visible': true},
          {'id': 'catalogShelves', 'visible': false},
          'bad',
        ],
      });
      expect(tolerant.screensaverEnabled, isTrue);
      expect(tolerant.screensaverMinutes, 5);
      expect(tolerant.rowOrder.first, TvHomeRow.catalogShelves);
      expect(tolerant.isRowVisible(TvHomeRow.catalogShelves), isFalse);
      expect(tolerant.rowOrder, hasLength(4));
    });

    test('controller persists into memory store', () async {
      final store = MemoryTvPreferencesStore(
        const TvPreferences(screensaverMinutes: 10),
      );
      final controller = TvPreferencesController(store: store);
      await controller.init();
      expect(controller.loaded, isTrue);
      expect(controller.value.screensaverMinutes, 10);

      await controller.setScreensaverEnabled(false);
      expect(controller.value.screensaverEnabled, isFalse);
      expect(store.value.screensaverEnabled, isFalse);

      await controller.setScreensaverMinutes(200);
      expect(controller.value.screensaverMinutes, 60);
      expect(store.value.screensaverMinutes, 60);

      await controller.setRowVisible(TvHomeRow.watchlist, false);
      expect(store.value.isRowVisible(TvHomeRow.watchlist), isFalse);

      await controller.moveRow(TvHomeRow.catalogShelves, -1);
      expect(store.value.rowOrder[2], TvHomeRow.catalogShelves);

      await controller.resetRows();
      expect(controller.value.rowOrder, TvPreferences.defaultRowOrder);
      expect(controller.value.isRowVisible(TvHomeRow.watchlist), isTrue);
      expect(store.value.rowOrder, TvPreferences.defaultRowOrder);
      controller.dispose();
    });

    test(
      'SharedPreferences store persists, clamps and survives corruption',
      () async {
        SharedPreferences.setMockInitialValues({});
        final prefs = await SharedPreferences.getInstance();
        final store = SharedTvPreferencesStore(preferences: prefs);
        expect(await store.load(), const TvPreferences());

        await store.save(
          const TvPreferences(
            screensaverEnabled: false,
            screensaverMinutes: 20,
            rowOrder: [
              TvHomeRow.catalogShelves,
              TvHomeRow.watchlist,
              TvHomeRow.favorites,
              TvHomeRow.continueWatching,
            ],
            hiddenRows: {TvHomeRow.favorites},
          ),
        );
        expect(
          prefs.getBool(SharedTvPreferencesStore.screensaverEnabledKey),
          isFalse,
        );
        expect(
          prefs.getInt(SharedTvPreferencesStore.screensaverMinutesKey),
          20,
        );
        final rowsRaw = prefs.getString(SharedTvPreferencesStore.homeRowsKey)!;
        expect(jsonDecode(rowsRaw), isA<List>());

        final restored = await SharedTvPreferencesStore(preferences: prefs)
            .load();
        expect(restored.screensaverEnabled, isFalse);
        expect(restored.screensaverMinutes, 20);
        expect(restored.rowOrder.first, TvHomeRow.catalogShelves);
        expect(restored.isRowVisible(TvHomeRow.favorites), isFalse);

        // Corrupted rows JSON and out-of-range minutes fall back safely.
        await prefs.setString(SharedTvPreferencesStore.homeRowsKey, '{broken');
        await prefs.setInt(SharedTvPreferencesStore.screensaverMinutesKey, 999);
        final recovered = await store.load();
        expect(recovered.screensaverMinutes, 60);
        expect(recovered.rowOrder, TvPreferences.defaultRowOrder);
        expect(recovered.screensaverEnabled, isFalse);

        // Saving clamps invalid values.
        await store.save(const TvPreferences(screensaverMinutes: -5));
        expect(prefs.getInt(SharedTvPreferencesStore.screensaverMinutesKey), 1);
      },
    );
  });

  group('TvScreensaverController', () {
    testWidgets(
      'shows after idle timeout, hides on activity, honors suppression',
      (tester) async {
        final prefs = TvPreferencesController(
          store: MemoryTvPreferencesStore(const TvPreferences()),
        );
        await prefs.init();
        final screensaver = TvScreensaverController(
          preferences: prefs,
          timeoutOverride: const Duration(seconds: 10),
        );
        var notifications = 0;
        screensaver.addListener(() => notifications++);
        screensaver.start();
        expect(screensaver.visible, isFalse);

        await tester.pump(const Duration(seconds: 9));
        expect(screensaver.visible, isFalse);
        await tester.pump(const Duration(seconds: 2));
        expect(screensaver.visible, isTrue);
        expect(notifications, greaterThan(0));

        screensaver.registerActivity();
        expect(screensaver.visible, isFalse);

        // Suppressed (e.g. Vault): never appears.
        screensaver.setSuppressed(true);
        await tester.pump(const Duration(seconds: 12));
        expect(screensaver.visible, isFalse);

        // Unsuspending restarts the countdown from zero.
        screensaver.setSuppressed(false);
        await tester.pump(const Duration(seconds: 9));
        expect(screensaver.visible, isFalse);
        await tester.pump(const Duration(seconds: 2));
        expect(screensaver.visible, isTrue);
        screensaver.setSuppressed(true);
        expect(screensaver.visible, isFalse);

        // Disabling in preferences prevents the overlay.
        screensaver.setSuppressed(false);
        await prefs.setScreensaverEnabled(false);
        await tester.pump(const Duration(seconds: 12));
        expect(screensaver.visible, isFalse);

        screensaver.dispose();
        prefs.dispose();
      },
    );
  });

  testWidgets('AppShell shows TV screensaver after idle and hides on input', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final controllers = await _shellControllers();
    final tvPrefs = TvPreferencesController(
      store: MemoryTvPreferencesStore(
        const TvPreferences(screensaverEnabled: true, screensaverMinutes: 1),
      ),
    );
    await tvPrefs.init();
    addTearDown(tvPrefs.dispose);
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: AppShell(
          updateController: controllers.updates,
          vpnController: controllers.vpn,
          accountController: controllers.account,
          tvPreferencesController: tvPrefs,
          screensaverTimeoutOverride: const Duration(seconds: 20),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);

    // 19 seconds of inactivity: still hidden.
    await tester.pump(const Duration(seconds: 19));
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);

    // Timeout fires: overlay with clock and hint appears.
    await tester.pump(const Duration(seconds: 2));
    expect(
      find.byKey(const ValueKey('tv-screensaver-overlay')),
      findsOneWidget,
    );
    expect(find.text('Нажмите любую кнопку, чтобы продолжить'), findsOneWidget);
    expect(find.byKey(const ValueKey('tv-screensaver-clock')), findsOneWidget);

    // Pointer press dismisses and restarts the timer.
    await tester.tapAt(const Offset(400, 300));
    await tester.pump();
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);
    await tester.pump(const Duration(seconds: 15));
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);
    await tester.pump(const Duration(seconds: 6));
    expect(
      find.byKey(const ValueKey('tv-screensaver-overlay')),
      findsOneWidget,
    );

    // A key press dismisses it as well (and is consumed by the shell).
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump();
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);

    // Disabling the screensaver prevents it from reappearing.
    await tvPrefs.setScreensaverEnabled(false);
    await tester.pump(const Duration(seconds: 25));
    expect(find.byKey(const ValueKey('tv-screensaver-overlay')), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  group('TvSettingsCard', () {
    testWidgets('toggles screensaver and selects minutes', (tester) async {
      final store = MemoryTvPreferencesStore();
      final controller = TvPreferencesController(store: store);
      await controller.init();
      addTearDown(controller.dispose);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(body: TvSettingsCard(controller: controller)),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Экран и заставка'), findsOneWidget);
      expect(find.byKey(const ValueKey('tv-settings-card')), findsOneWidget);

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
    });

    testWidgets('uses shared scope controller or own memory store', (
      tester,
    ) async {
      final scopeController = TvPreferencesController(
        store: MemoryTvPreferencesStore(
          const TvPreferences(screensaverMinutes: 10),
        ),
      );
      await scopeController.init();
      addTearDown(scopeController.dispose);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: TvPreferencesScope(
            controller: scopeController,
            child: const Scaffold(body: TvSettingsCard()),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('10 мин'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('tv-screensaver-enabled-switch')),
      );
      await tester.pumpAndSettle();
      expect(scopeController.value.screensaverEnabled, isFalse);

      final store = MemoryTvPreferencesStore(
        const TvPreferences(screensaverMinutes: 30),
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(body: TvSettingsCard(store: store)),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('30 мин'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('tv-screensaver-enabled-switch')),
      );
      await tester.pumpAndSettle();
      expect(store.value.screensaverEnabled, isFalse);
    });
  });

  testWidgets('HomeScreen applies row order/visibility and reorder sheet', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1100, 1500);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    await repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:1',
      title: 'Серия для продолжения',
      mediaType: 'series',
      episodeKey: 's1e1',
      positionMs: 120000,
      durationMs: 600000,
      updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
    );
    await repo.toggleBookmark(
      profileType: 'standard',
      mediaId: 'yts:2',
      title: 'Любимый фильм',
      listType: LibraryRepository.listFavorite,
    );
    await repo.toggleBookmark(
      profileType: 'standard',
      mediaId: 'yts:3',
      title: 'На потом',
      listType: LibraryRepository.listWatchlist,
    );
    final client = MockClient((request) async {
      final path = request.url.path;
      if (path == '/api/v1/localization/config') {
        return _json({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        });
      }
      if (path == '/api/v1/catalog/home') {
        return _json({
          'shelves': [
            {
              'id': 'trending',
              'title': 'Тренды недели',
              'items': [
                {
                  'id': 'yts:20',
                  'media_type': 'movie',
                  'category': 'movies',
                  'title': 'Фильм из витрины',
                },
              ],
            },
          ],
        });
      }
      return _json({'error': 'not found'}, 404);
    });
    final hub = LocalizationController(
      api: LocalizationApi(client: client),
      store: _MemoryHubStore(_hubSettings),
    );
    await hub.init();
    final catalog = CatalogController(
      api: OmniHubClient(client: client),
      hub: hub,
    );
    await catalog.init();
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    final store = MemoryTvPreferencesStore();
    final tvPrefs = TvPreferencesController(store: store);
    await tvPrefs.init();
    addTearDown(tvPrefs.dispose);
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Scaffold(
          body: HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: hub,
            library: repo,
            tvPreferences: tvPrefs,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final continueTitle = find.text('Продолжить просмотр');
    final favoritesTitle = find.text('Избранное');
    final watchlistTitle = find.text('Смотреть позже');
    final shelvesTitle = find.text('Тренды недели');
    expect(continueTitle, findsOneWidget);
    expect(favoritesTitle, findsOneWidget);
    expect(watchlistTitle, findsOneWidget);
    expect(shelvesTitle, findsOneWidget);
    expect(
      tester.getTopLeft(continueTitle).dy,
      lessThan(tester.getTopLeft(favoritesTitle).dy),
    );
    expect(
      tester.getTopLeft(favoritesTitle).dy,
      lessThan(tester.getTopLeft(watchlistTitle).dy),
    );
    expect(
      tester.getTopLeft(watchlistTitle).dy,
      lessThan(tester.getTopLeft(shelvesTitle).dy),
    );

    // Hide favorites through the row settings sheet.
    await tester.tap(find.byKey(const ValueKey('home-customize-rows-button')));
    await tester.pumpAndSettle();
    expect(find.text('Ряды главного экрана'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('home-row-switch-favorites')));
    await tester.pumpAndSettle();
    expect(tvPrefs.value.isRowVisible(TvHomeRow.favorites), isFalse);
    expect(store.value.isRowVisible(TvHomeRow.favorites), isFalse);

    // Move catalog shelves up (D-Pad friendly buttons).
    await tester.tap(find.byKey(const ValueKey('home-row-up-catalogShelves')));
    await tester.pumpAndSettle();
    expect(tvPrefs.value.rowOrder.indexOf(TvHomeRow.catalogShelves), 2);
    await tester.tap(find.byKey(const ValueKey('home-rows-done')));
    await tester.pumpAndSettle();

    expect(find.text('Избранное'), findsNothing);
    expect(find.text('Тренды недели'), findsOneWidget);
    expect(find.text('Смотреть позже'), findsOneWidget);
    expect(
      tester.getTopLeft(find.text('Тренды недели')).dy,
      lessThan(tester.getTopLeft(find.text('Смотреть позже')).dy),
    );

    // Hiding catalog shelves removes them too; reset restores everything.
    await tester.tap(find.byKey(const ValueKey('home-customize-rows-button')));
    await tester.pumpAndSettle();
    await tester.tap(
      find.byKey(const ValueKey('home-row-switch-catalogShelves')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('home-rows-reset')));
    await tester.pumpAndSettle();
    expect(tvPrefs.value.rowOrder, TvPreferences.defaultRowOrder);
    expect(tvPrefs.value.rowOrder.every(tvPrefs.value.isRowVisible), isTrue);
    await tester.tap(find.byKey(const ValueKey('home-rows-done')));
    await tester.pumpAndSettle();
    expect(find.text('Избранное'), findsOneWidget);
    expect(find.text('Тренды недели'), findsOneWidget);
  });
}
