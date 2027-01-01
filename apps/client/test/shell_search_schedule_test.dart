import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/iptv/iptv_prefs_store.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_opener.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/tv/tv_models.dart';
import 'package:omnicinema/features/tv/tv_platform.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/app_shell.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/media_detail_screen.dart';
import 'package:omnicinema/ui/schedule_screen.dart';
import 'package:omnicinema/ui/search_screen.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _hubSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

const _disconnectedSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: '',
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

class _FakeInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}'
      'omnicinema-update-${asset.fileName}';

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

class _FakeTvPlatform implements TvPlatform {
  _FakeTvPlatform({this.pendingQuery});

  String? pendingQuery;
  String? pendingDeepLink;
  bool supported = true;
  int clearCalls = 0;
  List<TvChannelEntry> published = const [];
  Future<void> Function(String query)? _onSearchQuery;
  Future<void> Function(String deepLink)? _onDeepLink;

  @override
  Future<bool> isSupported() async => supported;

  @override
  Future<int> publishChannels(List<TvChannelEntry> channels) async {
    published = channels.where((entry) => entry.isValid).toList();
    return published.length;
  }

  @override
  Future<void> clearChannels() async {
    clearCalls++;
  }

  @override
  Future<String?> takePendingSearchQuery() async {
    final value = pendingQuery;
    pendingQuery = null;
    return value;
  }

  @override
  Future<String?> takePendingDeepLink() async {
    final value = pendingDeepLink;
    pendingDeepLink = null;
    return value;
  }

  @override
  void setHandlers({
    required Future<void> Function(String query) onSearchQuery,
    required Future<void> Function(String deepLink) onDeepLink,
  }) {
    _onSearchQuery = onSearchQuery;
    _onDeepLink = onDeepLink;
  }

  Future<void> emitSearch(String query) async {
    await _onSearchQuery?.call(query);
  }

  Future<void> emitDeepLink(String deepLink) async {
    await _onDeepLink?.call(deepLink);
  }
}

http.Response _json(Object? body, {int status = 200}) => http.Response(
  jsonEncode(body),
  status,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

/// Deterministic Hub mock for catalog, search, people, schedule, IPTV and
/// scrobble endpoints.
class _HubMock {
  int searchCalls = 0;
  int peopleCalls = 0;
  int scheduleCalls = 0;
  int iptvCalls = 0;
  bool failSearch = false;
  bool failSchedule = false;
  bool emptySchedule = false;
  bool scheduleAniList = false;
  final List<String> searchQueries = [];
  final List<String> peopleQueries = [];
  final List<Map<String, dynamic>> scheduleRequests = [];

  late final MockClient client = MockClient(_handle);

  static const _matrixJson = <String, dynamic>{
    'items': [
      {
        'id': 'tmdb:603',
        'media_type': 'movie',
        'category': 'movies',
        'title': 'Матрица',
        'year': 1999,
      },
      {
        'id': 'tmdb:604',
        'media_type': 'movie',
        'category': 'movies',
        'title': 'Матрица: Перезагрузка',
        'year': 2003,
      },
      {
        'id': 'tmdb:605',
        'media_type': 'series',
        'category': 'series',
        'title': 'Матрица сериал',
        'year': 2024,
      },
    ],
    'total': 3,
  };

  static const _interstellarJson = <String, dynamic>{
    'items': [
      {
        'id': 'tmdb:157336',
        'media_type': 'movie',
        'category': 'movies',
        'title': 'Интерстеллар',
        'year': 2014,
      },
    ],
    'total': 1,
  };

  Map<String, dynamic> _scheduleJson() => {
    'from': '2027-01-01',
    'days': 7,
    'episodes': [
      if (scheduleAniList)
        {
          'show_title': 'Naruto',
          'media_id': 'anilist:20',
          'season': 0,
          'episode': 1123,
          'name': 'Эпизод 1123',
          'airdate': '2027-01-01',
          'airtime': '12:00',
          'network': 'AniList',
          'image_url': '',
          'overview': '',
        },
      {
        'show_title': 'Дом Дракона',
        'media_id': 'tvmaze:82',
        'season': 2,
        'episode': 1,
        'name': 'Сын огня',
        'airdate': '2027-01-01',
        'airtime': '21:00',
        'network': 'HBO',
        'image_url': '',
        'overview': 'Пилот второго сезона.',
      },
      {
        'show_title': 'Дом Дракона',
        'media_id': 'tvmaze:82',
        'season': 2,
        'episode': 2,
        'name': 'Принц-разбойник',
        'airdate': '2027-01-02',
        'airtime': '22:00',
        'network': 'HBO',
        'image_url': '',
        'overview': 'Вторая серия сезона.',
      },
      {
        'show_title': 'Разделение',
        'media_id': 'tvmaze:999',
        'season': 1,
        'episode': 5,
        'name': 'Свидание',
        'airdate': '2027-01-02',
        'airtime': '10:00',
        'network': 'Apple TV+',
        'image_url': '',
        'overview': 'Пятая серия первого сезона.',
      },
    ],
    'popular': [
      {
        'id': 'tmdb:1399',
        'media_type': 'series',
        'category': 'series',
        'title': 'Игра престолов',
        'year': 2011,
      },
    ],
  };

  Future<http.Response> _handle(http.Request request) async {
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
                'id': 'tmdb:603',
                'media_type': 'movie',
                'category': 'movies',
                'title': 'Матрица',
                'year': 1999,
              },
              {
                'id': 'tmdb:157336',
                'media_type': 'movie',
                'category': 'movies',
                'title': 'Интерстеллар',
                'year': 2014,
              },
            ],
          },
        ],
      });
    }
    if (path == '/api/v1/catalog/search') {
      searchCalls++;
      final query = request.url.queryParameters['q'] ?? '';
      searchQueries.add(query);
      if (failSearch) {
        return _json({'error': 'Поиск временно недоступен'}, status: 503);
      }
      if (query == 'матрица') return _json(_matrixJson);
      if (query == 'интерстеллар') return _json(_interstellarJson);
      return _json(const {'items': [], 'total': 0});
    }
    if (path == '/api/v1/catalog/people') {
      final id = request.url.queryParameters['id'];
      if (id != null) {
        return _json({
          'person': {
            'id': 525,
            'name': 'Кристофер Нолан',
            'known_for_department': 'Directing',
            'known_for': ['Интерстеллар'],
          },
          'items': [
            {
              'id': 'tmdb:157336',
              'media_type': 'movie',
              'category': 'movies',
              'title': 'Интерстеллар',
              'year': 2014,
            },
          ],
          'total': 1,
        });
      }
      peopleCalls++;
      final query = request.url.queryParameters['q'] ?? '';
      peopleQueries.add(query);
      if (query.toLowerCase().contains('нолан')) {
        return _json({
          'people': [
            {
              'id': 525,
              'name': 'Кристофер Нолан',
              'known_for_department': 'Directing',
              'profile_url': '',
              'known_for': ['Интерстеллар'],
            },
          ],
          'total': 1,
        });
      }
      return _json(const {'people': [], 'total': 0});
    }
    if (path == '/api/v1/catalog/schedule') {
      scheduleCalls++;
      final decoded = jsonDecode(request.body);
      if (decoded is Map<String, dynamic>) {
        scheduleRequests.add(decoded);
      }
      if (failSchedule) {
        return _json({'error': 'Сервис расписания недоступен'}, status: 502);
      }
      if (emptySchedule) {
        return _json(const {
          'from': '2027-01-01',
          'days': 7,
          'episodes': [],
          'popular': [],
        });
      }
      return _json(_scheduleJson());
    }
    if (path == '/api/v1/iptv/channels') {
      iptvCalls++;
      return _json({
        'channels': [
          {
            'id': 'ch1',
            'name': 'Первый канал',
            'group': 'Федеральные',
            'streams': [
              {'url': 'https://tv.example/ch1.m3u8', 'source': 'primary'},
            ],
          },
        ],
        'total': 1,
      });
    }
    if (path == '/api/v1/scrobble/status') {
      return _json({'enabled': false, 'providers': <Object>[]});
    }
    if (path == '/api/v1/health') {
      return _json({'status': 'ok', 'providers': <Object>[]});
    }
    return _json(const {});
  }
}

class _ShellFixture {
  _ShellFixture._({
    required this.mock,
    required this.db,
    required this.library,
    required this.hub,
    required this.catalog,
    required this.updates,
    required this.vpn,
    required this.account,
  });

  final _HubMock mock;
  final AppDatabase db;
  final LibraryRepository library;
  final LocalizationController hub;
  final CatalogController catalog;
  final UpdateController updates;
  final VpnController vpn;
  final AccountController account;

  static Future<_ShellFixture> create({
    HubSettings settings = _hubSettings,
    String initialProfileType = 'standard',
    _HubMock? mock,
  }) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final hubMock = mock ?? _HubMock();
    final db = openMemoryDatabase();
    final library = LibraryRepository(db);
    final hub = LocalizationController(
      api: LocalizationApi(client: hubMock.client),
      store: _MemoryHubStore(settings),
    );
    await hub.init();
    final catalog = CatalogController(
      api: OmniHubClient(client: hubMock.client),
      hub: hub,
      initialProfileType: initialProfileType,
    );
    await catalog.init();
    final vpn = VpnController(
      platform: _FakeVpnPlatform(),
      store: _MemoryVpnStore(),
    );
    await vpn.init();
    final account = AccountController(
      client: PocketBaseClient(
        client: MockClient((request) async {
          if (request.method == 'GET' &&
              request.url.path.contains('omnicinema_sync')) {
            return _json(const {'items': []});
          }
          return _json(const {'id': 'rec1'}, status: 201);
        }),
        baseUrl: 'https://pb.example',
      ),
      preferences: prefs,
    );
    await account.init();
    final service = UpdateService(
      client: MockClient(
        (request) async => _json(const {
          'format': 1,
          'version': '0.2.0',
          'build': 2,
          'assets': <String, Object>{},
        }),
      ),
      currentVersion: AppVersion.parse('0.1.0', build: 1),
      requireSignature: false,
      manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
      mirrorTemplates: const [],
      installer: _FakeInstaller(),
      platformKey: 'android',
    );
    return _ShellFixture._(
      mock: hubMock,
      db: db,
      library: library,
      hub: hub,
      catalog: catalog,
      updates: UpdateController(service: service),
      vpn: vpn,
      account: account,
    );
  }

  Future<void> dispose() async {
    catalog.dispose();
    hub.dispose();
    vpn.dispose();
    account.dispose();
    updates.dispose();
    await db.close();
  }
}

Future<({_HubMock mock, CatalogController catalog, LibraryRepository library})>
_makeCatalogFixture({
  HubSettings settings = _hubSettings,
  String initialProfileType = 'standard',
}) async {
  SharedPreferences.setMockInitialValues({});
  final mock = _HubMock();
  final db = openMemoryDatabase();
  addTearDown(db.close);
  final library = LibraryRepository(db);
  final hub = LocalizationController(
    api: LocalizationApi(client: mock.client),
    store: _MemoryHubStore(settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: mock.client),
    hub: hub,
    initialProfileType: initialProfileType,
  );
  return (mock: mock, catalog: catalog, library: library);
}

Future<void> _pumpSearch(
  WidgetTester tester, {
  required CatalogController catalog,
  required LibraryRepository library,
  Stream<String>? externalQueries,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(
        body: SearchScreen(
          catalog: catalog,
          library: library,
          externalQueries: externalQueries,
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Future<void> _unmount(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump();
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('AppShell navigation', () {
    testWidgets('mobile, desktop and TV destinations and tab switching', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final fixture = await _ShellFixture.create();
      addTearDown(fixture.dispose);

      Future<void> pumpShell({required Size size, bool? isTv}) async {
        tester.view.physicalSize = size;
        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            navigatorObservers: [omniRouteObserver],
            home: AppShell(
              updateController: fixture.updates,
              vpnController: fixture.vpn,
              accountController: fixture.account,
              localizationController: fixture.hub,
              catalogController: fixture.catalog,
              libraryRepository: fixture.library,
              isTvOverride: isTv,
              iptvPrefsStore: MemoryIptvPrefsStore(),
              tvPlatform: _FakeTvPlatform(),
            ),
          ),
        );
        await tester.pumpAndSettle();
      }

      // Mobile: bottom navigation with five destinations.
      await pumpShell(size: const Size(400, 800), isTv: false);
      expect(find.byType(NavigationBar), findsOneWidget);
      expect(find.byType(NavigationRail), findsNothing);
      final mobileBar = tester.widget<NavigationBar>(
        find.byType(NavigationBar),
      );
      final mobileLabels = mobileBar.destinations
          .cast<NavigationDestination>()
          .map((destination) => destination.label)
          .toList();
      expect(mobileLabels, [
        'Главная',
        'Поиск',
        'Библиотека',
        'IPTV',
        'Настройки',
      ]);

      // Switch to Search tab.
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationBar),
          matching: find.text('Поиск'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('search-field')), findsOneWidget);

      // Switch to Library tab (renders its own AppBar).
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationBar),
          matching: find.text('Библиотека'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Моя библиотека'), findsOneWidget);

      // Switch to IPTV tab (loads channels on first visit).
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationBar),
          matching: find.text('IPTV'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('IPTV и EPG'), findsOneWidget);
      expect(find.text('Первый канал'), findsOneWidget);
      expect(fixture.mock.iptvCalls, 1);

      // Switch to Settings tab.
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationBar),
          matching: find.text('Настройки'),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        tester.widget<NavigationBar>(find.byType(NavigationBar)).selectedIndex,
        4,
      );

      await _unmount(tester);

      // Desktop: NavigationRail only, extended at >= 1200 px.
      await pumpShell(size: const Size(1280, 800), isTv: false);
      expect(find.byType(NavigationRail), findsOneWidget);
      expect(find.byType(NavigationBar), findsNothing);
      final desktopRail = tester.widget<NavigationRail>(
        find.byType(NavigationRail),
      );
      expect(desktopRail.extended, isTrue);
      expect(desktopRail.destinations, hasLength(5));
      expect(find.text('Библиотека'), findsOneWidget);

      await tester.tap(find.text('Библиотека'));
      await tester.pumpAndSettle();
      expect(find.text('Моя библиотека'), findsOneWidget);

      await _unmount(tester);

      // TV: extended Leanback rail even on a narrow viewport.
      await pumpShell(size: const Size(800, 600), isTv: true);
      expect(find.byType(NavigationRail), findsOneWidget);
      expect(find.text('Главная'), findsOneWidget);
      expect(find.text('Настройки'), findsOneWidget);
      final tvRail = tester.widget<NavigationRail>(find.byType(NavigationRail));
      expect(tvRail.extended, isTrue);
      expect(tvRail.destinations, hasLength(5));

      await _unmount(tester);
    });

    testWidgets('Kids mode hides IPTV and restores it on exit', (tester) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(400, 800);
      addTearDown(tester.view.reset);
      final fixture = await _ShellFixture.create();
      addTearDown(fixture.dispose);
      final profiles = ProfileController(
        preferences: await SharedPreferences.getInstance(),
        secrets: MemorySecretStore(),
      );
      await profiles.init();
      expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
      expect(await profiles.enterKids(), isNull);
      await fixture.catalog.setProfile('kids');

      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          navigatorObservers: [omniRouteObserver],
          home: AppShell(
            updateController: fixture.updates,
            vpnController: fixture.vpn,
            accountController: fixture.account,
            localizationController: fixture.hub,
            catalogController: fixture.catalog,
            libraryRepository: fixture.library,
            profileController: profiles,
            isTvOverride: false,
            iptvPrefsStore: MemoryIptvPrefsStore(),
            tvPlatform: _FakeTvPlatform(),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final kidsBar = tester.widget<NavigationBar>(find.byType(NavigationBar));
      final kidsLabels = kidsBar.destinations
          .cast<NavigationDestination>()
          .map((destination) => destination.label)
          .toList();
      expect(kidsLabels, ['Главная', 'Поиск', 'Библиотека', 'Настройки']);
      expect(
        find.descendant(
          of: find.byType(NavigationBar),
          matching: find.text('IPTV'),
        ),
        findsNothing,
      );

      // Leaving Kids restores the IPTV destination.
      expect(await profiles.exitKidsWithPin('1234'), isNull);
      await tester.pumpAndSettle();
      final restoredBar = tester.widget<NavigationBar>(
        find.byType(NavigationBar),
      );
      expect(
        restoredBar.destinations.cast<NavigationDestination>().map(
          (destination) => destination.label,
        ),
        contains('IPTV'),
      );

      await _unmount(tester);
      profiles.dispose();
    });

    testWidgets('tabs mount lazily and hidden tabs have tickers disabled', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(1280, 800);
      addTearDown(tester.view.reset);
      final fixture = await _ShellFixture.create();
      addTearDown(fixture.dispose);

      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          navigatorObservers: [omniRouteObserver],
          home: AppShell(
            updateController: fixture.updates,
            vpnController: fixture.vpn,
            accountController: fixture.account,
            localizationController: fixture.hub,
            catalogController: fixture.catalog,
            libraryRepository: fixture.library,
            isTvOverride: true,
            iptvPrefsStore: MemoryIptvPrefsStore(),
            tvPlatform: _FakeTvPlatform(),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Cold start builds only Home: hidden tabs are not mounted at all, so
      // they load no data and spawn no tickers on a low-end TV box.
      expect(find.byType(SearchScreen, skipOffstage: false), findsNothing);
      expect(find.byType(LibraryScreen, skipOffstage: false), findsNothing);
      expect(find.byType(SettingsScreen, skipOffstage: false), findsNothing);

      bool tickerEnabledFor(String name) {
        final element = tester.element(
          find.byKey(ValueKey('shell-tab-$name'), skipOffstage: false),
        );
        final ticker = element.findAncestorWidgetOfExactType<TickerMode>();
        return ticker?.enabled ?? true;
      }

      // Opening Search mounts it and enables its tickers.
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationRail),
          matching: find.text('Поиск'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(SearchScreen, skipOffstage: false), findsOneWidget);
      expect(tickerEnabledFor('search'), isTrue);
      expect(tickerEnabledFor('home'), isFalse);

      // Back to Home: Search stays mounted with paused tickers.
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationRail),
          matching: find.text('Главная'),
        ),
      );
      await tester.pumpAndSettle();
      expect(tickerEnabledFor('home'), isTrue);
      expect(tickerEnabledFor('search'), isFalse);
      expect(find.byType(LibraryScreen, skipOffstage: false), findsNothing);

      // Library mounts on its first visit as well.
      await tester.tap(
        find.descendant(
          of: find.byType(NavigationRail),
          matching: find.text('Библиотека'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(LibraryScreen, skipOffstage: false), findsOneWidget);

      await _unmount(tester);
    });
  });

  group('SearchScreen', () {
    testWidgets('debounces typing and shows filtered results', (tester) async {
      final f = await _makeCatalogFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await tester.enterText(
        find.byKey(const ValueKey('search-field')),
        'матрица',
      );
      await tester.pump(const Duration(milliseconds: 100));
      expect(f.mock.searchQueries, isEmpty);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pumpAndSettle();

      expect(f.mock.searchQueries, ['матрица']);
      expect(find.text('Матрица'), findsOneWidget);
      expect(find.text('Результаты поиска: 3'), findsOneWidget);
      expect(find.byKey(const ValueKey('search-tmdb:603-0')), findsOneWidget);

      // Multiple keystrokes inside one debounce window produce one request.
      await tester.enterText(find.byKey(const ValueKey('search-field')), 'мат');
      await tester.pump(const Duration(milliseconds: 100));
      await tester.enterText(
        find.byKey(const ValueKey('search-field')),
        'матриц',
      );
      await tester.pump(const Duration(milliseconds: 100));
      await tester.enterText(
        find.byKey(const ValueKey('search-field')),
        'матрица',
      );
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();
      expect(f.mock.searchQueries, ['матрица', 'матрица']);

      // Client-side category filter.
      await tester.tap(find.byKey(const ValueKey('search-category-series')));
      await tester.pumpAndSettle();
      expect(find.text('Результаты поиска: 1'), findsOneWidget);
      expect(find.text('Матрица сериал'), findsOneWidget);
      expect(find.text('Матрица'), findsNothing);
    });

    testWidgets('people section opens the in-page works view', (tester) async {
      final f = await _makeCatalogFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await tester.enterText(
        find.byKey(const ValueKey('search-field')),
        'нолан',
      );
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();

      expect(f.mock.peopleQueries, contains('нолан'));
      expect(find.text('Люди'), findsOneWidget);
      final personCard = find.byKey(const ValueKey('search-person-525'));
      expect(personCard, findsOneWidget);

      await tester.ensureVisible(personCard);
      await tester.pumpAndSettle();
      await tester.tap(personCard);
      await tester.pumpAndSettle();

      expect(find.byKey(const ValueKey('person-works-back')), findsOneWidget);
      expect(find.text('Назад к результатам'), findsOneWidget);
      expect(find.text('Кристофер Нолан'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('person-work-tmdb:157336')),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const ValueKey('person-works-back')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('search-field')), findsOneWidget);
    });

    testWidgets('external queries apply immediately and history is recorded', (
      tester,
    ) async {
      final f = await _makeCatalogFixture();
      final external = StreamController<String>.broadcast();
      addTearDown(external.close);
      await _pumpSearch(
        tester,
        catalog: f.catalog,
        library: f.library,
        externalQueries: external.stream,
      );

      external.add('матрица');
      await tester.pump();
      await tester.pumpAndSettle();
      expect(f.mock.searchQueries, ['матрица']);
      expect(find.text('Матрица'), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey('search-clear-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('search-history-chip-матрица')),
        findsOneWidget,
      );
      expect(await f.library.recentSearches('standard'), contains('матрица'));

      await tester.tap(find.byKey(const ValueKey('search-history-clear')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('search-history-chip-матрица')),
        findsNothing,
      );
      expect(await f.library.recentSearches('standard'), isEmpty);
    });

    testWidgets('search error shows retry and recovers', (tester) async {
      final f = await _makeCatalogFixture();
      f.mock.failSearch = true;
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await tester.enterText(
        find.byKey(const ValueKey('search-field')),
        'матрица',
      );
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('search-error-banner')), findsOneWidget);
      final retry = find.byKey(const ValueKey('search-retry-button'));
      expect(retry, findsOneWidget);

      f.mock.failSearch = false;
      await tester.ensureVisible(retry);
      await tester.pumpAndSettle();
      await tester.tap(retry);
      await tester.pumpAndSettle();
      expect(find.text('Матрица'), findsOneWidget);
      expect(find.text('Результаты поиска: 3'), findsOneWidget);
    });

    testWidgets('disconnected Hub shows the connection hint', (tester) async {
      final f = await _makeCatalogFixture(settings: _disconnectedSettings);
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);
      expect(find.text('Сначала настройте подключение к Hub'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('search-hub-disconnected')),
        findsOneWidget,
      );
      expect(f.mock.searchCalls, 0);
    });
  });

  group('TV platform integration', () {
    testWidgets('pending query, live search and deep links drive the shell', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(1280, 800);
      addTearDown(tester.view.reset);
      final fixture = await _ShellFixture.create();
      addTearDown(fixture.dispose);
      final tv = _FakeTvPlatform(pendingQuery: 'интерстеллар');
      final fakeBackend = FakeBackend();
      final opener = PlayerOpener(
        catalog: fixture.catalog,
        localization: fixture.hub,
        library: fixture.library,
        controllerFactory: () => PlayerController(
          api: fixture.catalog.api,
          localizationApi: fixture.hub.api,
          hub: fixture.hub,
          library: fixture.library,
          backendFactory: () => fakeBackend,
          voiceBackendFactory: FakeBackend.new,
          playbackPreferences: MemoryPlaybackPreferencesStore(),
        ),
      );

      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          navigatorObservers: [omniRouteObserver],
          home: AppShell(
            updateController: fixture.updates,
            vpnController: fixture.vpn,
            accountController: fixture.account,
            localizationController: fixture.hub,
            catalogController: fixture.catalog,
            libraryRepository: fixture.library,
            isTvOverride: true,
            iptvPrefsStore: MemoryIptvPrefsStore(),
            tvPlatform: tv,
            playerOpener: opener,
          ),
        ),
      );
      await tester.pump();
      await tester.pumpAndSettle();

      // Pending query from the TV launcher is dispatched after first frame.
      expect(fixture.mock.searchQueries, contains('интерстеллар'));
      expect(find.byKey(const ValueKey('search-field')), findsOneWidget);
      expect(find.text('Интерстеллар'), findsOneWidget);

      // Native onSearchQuery switches to Search and runs the query.
      await tv.emitSearch('матрица');
      await tester.pumpAndSettle();
      expect(fixture.mock.searchQueries, ['интерстеллар', 'матрица']);
      expect(find.text('Матрица'), findsOneWidget);

      // Deep link `omnicinema://channel/...` opens the IPTV tab and starts the
      // requested channel in the player.
      await tv.emitDeepLink('omnicinema://channel/ch1');
      await tester.pumpAndSettle();
      expect(find.byType(PlayerScreen), findsOneWidget);
      expect(fakeBackend.openedUrls, contains('https://tv.example/ch1.m3u8'));
      Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
      await tester.pumpAndSettle();
      expect(find.text('IPTV и EPG'), findsOneWidget);
      expect(find.text('Первый канал'), findsOneWidget);

      // Deep link `omnicinema://search?q=` switches back to Search.
      await tv.emitDeepLink('omnicinema://search?q=интерстеллар');
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('search-field')), findsOneWidget);
      expect(find.text('Интерстеллар'), findsOneWidget);
      expect(fixture.mock.searchQueries.last, 'интерстеллар');

      await _unmount(tester);
    });
  });

  group('ScheduleScreen', () {
    testWidgets(
      'loads followed shows, filters episodes by day, opens details',
      (tester) async {
        final f = await _makeCatalogFixture();
        await f.library.toggleBookmark(
          profileType: 'standard',
          mediaId: 'tvmaze:82',
          title: 'Дом Дракона',
          mediaType: 'series',
          year: 2022,
        );
        await f.library.toggleBookmark(
          profileType: 'standard',
          mediaId: 'tmdb:603',
          title: 'Матрица',
          mediaType: 'movie',
          year: 1999,
        );
        await f.library.saveProgress(
          profileType: 'standard',
          mediaId: 'tvmaze:999',
          title: 'Разделение',
          mediaType: 'series',
          positionMs: 60000,
          durationMs: 300000,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
        );

        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            home: ScheduleScreen(
              catalog: f.catalog,
              library: f.library,
              clock: () => DateTime(2027, 1, 1, 12),
            ),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.text('Расписание'), findsOneWidget);
        expect(find.text('Когда выходят новые серии'), findsOneWidget);

        // Request includes followed series only (movie bookmark excluded).
        expect(f.mock.scheduleCalls, 1);
        final request = f.mock.scheduleRequests.single;
        expect(request['days'], 7);
        expect(request['profile_type'], 'standard');
        final shows = (request['shows'] as List).cast<Map<String, dynamic>>();
        expect(shows.map((show) => show['media_id']), [
          'tvmaze:82',
          'tvmaze:999',
        ]);
        expect(shows.any((show) => show['title'] == 'Матрица'), isFalse);

        // Week strip: 7 day chips starting from today.
        for (var i = 0; i < 7; i++) {
          final day = DateTime(2027, 1, 1 + i);
          final key =
              'schedule-day-${day.year.toString().padLeft(4, '0')}-'
              '${day.month.toString().padLeft(2, '0')}-'
              '${day.day.toString().padLeft(2, '0')}';
          expect(find.byKey(ValueKey(key)), findsOneWidget, reason: key);
        }

        // Today (2027-01-01): only episode 1 of Дом Дракона.
        expect(
          find.byKey(const ValueKey('schedule-episode-tvmaze:82-2-1')),
          findsOneWidget,
        );
        expect(
          find.byKey(const ValueKey('schedule-episode-tvmaze:82-2-2')),
          findsNothing,
        );
        expect(find.text('Сезон 2 • Серия 1'), findsOneWidget);
        expect(find.text('21:00 • HBO'), findsOneWidget);

        // Select 2027-01-02: two episodes, sorted by airtime.
        await tester.tap(find.byKey(const ValueKey('schedule-day-2027-01-02')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('schedule-episode-tvmaze:82-2-1')),
          findsNothing,
        );
        expect(
          find.byKey(const ValueKey('schedule-episode-tvmaze:82-2-2')),
          findsOneWidget,
        );
        expect(
          find.byKey(const ValueKey('schedule-episode-tvmaze:999-1-5')),
          findsOneWidget,
        );
        expect(find.text('Сезон 1 • Серия 5'), findsOneWidget);

        // Popular rail below the day agenda.
        await tester.drag(find.byType(CustomScrollView), const Offset(0, -400));
        await tester.pumpAndSettle();
        expect(find.text('Популярно на этой неделе'), findsOneWidget);
        expect(
          find.byKey(const ValueKey('schedule-popular-tmdb:1399')),
          findsOneWidget,
        );

        // Back to today and open the episode detail.
        await tester.drag(find.byType(CustomScrollView), const Offset(0, 400));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('schedule-day-2027-01-01')));
        await tester.pumpAndSettle();
        final episodeCard = find.byKey(
          const ValueKey('schedule-episode-tvmaze:82-2-1'),
        );
        await tester.ensureVisible(episodeCard);
        await tester.pumpAndSettle();
        await tester.tap(episodeCard);
        await tester.pumpAndSettle();

        final detail = tester.widget<MediaDetailScreen>(
          find.byType(MediaDetailScreen),
        );
        expect(detail.card.id, 'tvmaze:82');
        expect(detail.card.title, 'Дом Дракона');
        expect(detail.card.mediaType, 'series');
        expect(detail.initialSeason, 2);
        expect(detail.initialEpisode, 1);
      },
    );

    testWidgets(
      'AniList episode without season hides "Сезон 0" and duplicate name',
      (tester) async {
        final f = await _makeCatalogFixture();
        f.mock.scheduleAniList = true;
        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            home: ScheduleScreen(
              catalog: f.catalog,
              library: f.library,
              clock: () => DateTime(2027, 1, 1, 12),
            ),
          ),
        );
        await tester.pumpAndSettle();

        expect(
          find.byKey(const ValueKey('schedule-episode-anilist:20-0-1123')),
          findsOneWidget,
        );
        expect(find.text('Серия 1123'), findsOneWidget);
        expect(find.text('Сезон 0 • Серия 1123'), findsNothing);
        expect(find.text('Эпизод 1123'), findsNothing);
        expect(find.text('12:00 • AniList'), findsOneWidget);
      },
    );

    testWidgets('error state retries and empty state is explicit', (
      tester,
    ) async {
      final f = await _makeCatalogFixture();
      f.mock.failSchedule = true;
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: ScheduleScreen(
            catalog: f.catalog,
            library: f.library,
            clock: () => DateTime(2027, 1, 1, 12),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('schedule-error-banner')),
        findsOneWidget,
      );
      final retry = find.byKey(const ValueKey('schedule-retry-button'));
      expect(retry, findsOneWidget);

      f.mock.failSchedule = false;
      await tester.ensureVisible(retry);
      await tester.pumpAndSettle();
      await tester.tap(retry);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('schedule-episode-tvmaze:82-2-1')),
        findsOneWidget,
      );

      // Empty week (fresh route so it reloads).
      f.mock.emptySchedule = true;
      await _unmount(tester);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: ScheduleScreen(
            catalog: f.catalog,
            library: f.library,
            clock: () => DateTime(2027, 1, 1, 12),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('На этой неделе новых серий нет'), findsOneWidget);
      expect(find.byKey(const ValueKey('schedule-empty')), findsOneWidget);
    });

    testWidgets('kids profile and disconnected Hub states', (tester) async {
      final disconnected = await _makeCatalogFixture(
        settings: _disconnectedSettings,
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: ScheduleScreen(
            catalog: disconnected.catalog,
            library: disconnected.library,
            clock: () => DateTime(2027, 1, 1, 12),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Сначала настройте подключение к Hub'), findsOneWidget);
      expect(disconnected.mock.scheduleCalls, 0);

      await _unmount(tester);

      final kids = await _makeCatalogFixture(initialProfileType: 'kids');
      kids.mock.emptySchedule = true;
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: ScheduleScreen(
            catalog: kids.catalog,
            library: kids.library,
            clock: () => DateTime(2027, 1, 1, 12),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.text('Расписание недоступно в детском профиле'),
        findsOneWidget,
      );
      expect(kids.mock.scheduleCalls, 1);
      final request = kids.mock.scheduleRequests.single;
      expect(request['profile_type'], 'kids');
      expect(request['shows'], isEmpty);
    });
  });
}
