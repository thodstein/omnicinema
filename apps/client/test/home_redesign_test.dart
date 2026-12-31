import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:omnicinema/features/settings/tv_preferences.dart';
import 'package:omnicinema/features/vault/vault_api.dart';
import 'package:omnicinema/features/vault/vault_controller.dart';
import 'package:omnicinema/features/vault/vault_screen.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/media_detail_screen.dart';
import 'package:omnicinema/ui/omni_components.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

const _unconfiguredSettings = HubSettings(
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

Map<String, String> _jsonHeaders() => <String, String>{
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

Map<String, dynamic> _cardJson(
  String id,
  String title, {
  String mediaType = 'movie',
  String category = 'movies',
  int year = 2024,
  double rating = 7.9,
  String ageRating = '12+',
  String posterUrl = '',
  String backdropUrl = '',
  List<String> genres = const <String>[],
  String overview = '',
}) => <String, dynamic>{
  'id': id,
  'media_type': mediaType,
  'category': category,
  'title': title,
  'year': year,
  'rating': rating,
  'age_rating': ageRating,
  'poster_url': posterUrl,
  'backdrop_url': backdropUrl,
  'genres': genres,
  'overview': overview,
};

MockClient _mockHub({
  required List<Map<String, dynamic>> shelves,
  List<Map<String, dynamic>> similar = const <Map<String, dynamic>>[],
  void Function(http.Request request)? onRequest,
}) {
  return MockClient((request) async {
    onRequest?.call(request);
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
      return _json({'shelves': shelves});
    }
    if (path == '/api/v1/catalog/similar') {
      return _json({'items': similar});
    }
    if (path == '/api/v1/streams/resolve') {
      return _json(<Map<String, dynamic>>[]);
    }
    if (path == '/api/v1/health') {
      return _json({
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      });
    }
    if (path == '/api/v1/catalog/seasons') {
      return _json({'seasons': <Map<String, dynamic>>[]});
    }
    if (path == '/api/v1/catalog/videos') {
      return _json({'videos': <Map<String, dynamic>>[]});
    }
    if (path == '/api/v1/intro/markers') {
      return _json({'markers': <Map<String, dynamic>>[]});
    }
    return _json({'error': 'not found'}, 404);
  });
}

Future<(LocalizationController, CatalogController)> _makeControllers(
  http.Client client, {
  HubSettings settings = _settings,
}) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: _MemoryHubStore(settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: client),
    hub: hub,
  );
  await catalog.init();
  return (hub, catalog);
}

Future<void> _pumpHome(
  WidgetTester tester,
  HomeScreen home, {
  Size size = const Size(1200, 1400),
}) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = size;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(body: home),
    ),
  );
}

/// Unmounts the home tree so pending hero timers/animations are cancelled
/// before the test ends.
Future<void> _unmount(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump();
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  testWidgets('shows time-of-day greeting and catalog stats', (tester) async {
    final client = _mockHub(
      shelves: [
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': [
            _cardJson('yts:1', 'Фильм один'),
            _cardJson('yts:2', 'Фильм два'),
          ],
        },
        {
          'id': 'fresh',
          'title': 'Новинки',
          'items': [_cardJson('yts:3', 'Фильм три')],
        },
      ],
    );
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    final expectations = <(int, String)>[
      (9, 'Доброе утро!'),
      (14, 'Добрый день!'),
      (20, 'Добрый вечер!'),
      (2, 'Доброй ночи!'),
    ];
    for (final entry in expectations) {
      await _pumpHome(
        tester,
        HomeScreen(
          onOpenSettings: () {},
          catalogController: catalog,
          localizationController: hub,
          clock: () => DateTime(2026, 1, 1, entry.$1),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('home-greeting')), findsOneWidget);
      expect(find.text(entry.$2), findsOneWidget);
      expect(find.byKey(const ValueKey('home-catalog-stats')), findsOneWidget);
      expect(find.text('В каталоге: 3 тайтла • 2 витрины'), findsOneWidget);
    }
  });

  testWidgets('SpotlightHero renders and hero play opens MediaDetailScreen', (
    tester,
  ) async {
    final client = _mockHub(
      shelves: [
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': [
            _cardJson(
              'yts:100',
              'Главный фильм',
              backdropUrl: 'https://cdn.example/backdrop.jpg',
              posterUrl: 'https://cdn.example/poster.jpg',
              overview: 'Краткое описание главного фильма.',
              genres: ['Фантастика'],
            ),
          ],
        },
      ],
    );
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('hero-banner')), findsOneWidget);
    expect(find.byType(SpotlightHero), findsOneWidget);
    final playButton = find.byKey(
      const ValueKey<String>('spotlight-play-yts:100'),
    );
    expect(playButton, findsOneWidget);

    await tester.tap(playButton);
    await tester.pumpAndSettle();
    expect(find.byType(MediaDetailScreen), findsOneWidget);
    expect(catalog.selectedCard?.id, 'yts:100');
    await _unmount(tester);
  });

  testWidgets('search pill invokes onOpenSearch callback', (tester) async {
    final client = _mockHub(shelves: const []);
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    var opened = 0;
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        onOpenSearch: ([String? query]) => opened++,
        catalogController: catalog,
        localizationController: hub,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Поиск…'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('home-search-button')));
    await tester.pump();
    expect(opened, 1);
    await _unmount(tester);
  });

  testWidgets('schedule button invokes onOpenSchedule callback', (
    tester,
  ) async {
    final client = _mockHub(shelves: const []);
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    var opened = 0;
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        onOpenSchedule: () => opened++,
        catalogController: catalog,
        localizationController: hub,
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('home-schedule-button')));
    await tester.pump();
    expect(opened, 1);
    await _unmount(tester);
  });

  testWidgets(
    'continue watching shows ContinueWatchingCard with progress and opens '
    'detail with parsed season/episode',
    (tester) async {
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Серия для продолжения',
        mediaType: 'series',
        category: 'series',
        episodeKey: 's1e2',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(5000),
      );
      final entries = await repo.recentProgress('standard');
      expect(entries, hasLength(1));
      final entryKey = entries.single.key;

      final resolveBodies = <Map<String, dynamic>>[];
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:9', 'Другой фильм')],
          },
        ],
        onRequest: (request) {
          if (request.url.path == '/api/v1/streams/resolve' &&
              request.method == 'POST') {
            final decoded = jsonDecode(request.body);
            if (decoded is Map<String, dynamic>) resolveBodies.add(decoded);
          }
        },
      );
      final (hub, catalog) = await _makeControllers(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      await _pumpHome(
        tester,
        HomeScreen(
          onOpenSettings: () {},
          catalogController: catalog,
          localizationController: hub,
          library: repo,
        ),
      );
      await tester.pumpAndSettle();

      final cardFinder = find.byType(ContinueWatchingCard);
      expect(cardFinder, findsOneWidget);
      final card = tester.widget<ContinueWatchingCard>(cardFinder);
      expect(card.title, 'Серия для продолжения');
      expect(card.progress, closeTo(0.2, 0.001));
      expect(card.episodeLabel, 'S1 E2');
      expect(card.subtitle, 'осталось 08:00');
      expect(find.byKey(ValueKey('continue-$entryKey')), findsOneWidget);
      expect(find.text('S1 E2'), findsOneWidget);
      expect(find.text('осталось 08:00'), findsOneWidget);

      await tester.tap(cardFinder);
      await tester.pumpAndSettle();
      expect(find.byType(MediaDetailScreen), findsOneWidget);
      final detail = tester.widget<MediaDetailScreen>(
        find.byType(MediaDetailScreen),
      );
      expect(detail.card.id, 'yts:1');
      expect(detail.initialSeason, 1);
      expect(detail.initialEpisode, 2);
      expect(catalog.selectedCard?.id, 'yts:1');
      expect(resolveBodies, isNotEmpty);
      expect(resolveBodies.first['season'], 1);
      expect(resolveBodies.first['episode'], 2);

      Navigator.of(tester.element(find.byType(MediaDetailScreen))).pop();
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(ValueKey('continue-remove-$entryKey')));
      await tester.pumpAndSettle();
      expect(await repo.recentProgress('standard'), isEmpty);
      expect(find.byType(ContinueWatchingCard), findsNothing);
      await _unmount(tester);
    },
  );

  testWidgets('rows order/visibility come from TvPreferences', (tester) async {
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    await repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:1',
      title: 'Серия из истории',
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
    final favorites = await repo.listBookmarks(
      'standard',
      listType: LibraryRepository.listFavorite,
    );
    final favoriteKey = favorites.single.key;
    final client = _mockHub(
      shelves: [
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': [_cardJson('yts:9', 'Фильм из витрины')],
        },
      ],
    );
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    final tvPrefs = TvPreferencesController(
      store: MemoryTvPreferencesStore(
        const TvPreferences(
          rowOrder: <TvHomeRow>[
            TvHomeRow.favorites,
            TvHomeRow.catalogShelves,
            TvHomeRow.continueWatching,
            TvHomeRow.watchlist,
          ],
          hiddenRows: <TvHomeRow>{TvHomeRow.continueWatching},
        ),
      ),
    );
    await tvPrefs.init();
    addTearDown(tvPrefs.dispose);
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
        library: repo,
        tvPreferences: tvPrefs,
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('Продолжить просмотр'), findsNothing);
    expect(find.byType(ContinueWatchingCard), findsNothing);
    expect(find.text('Избранное'), findsOneWidget);
    expect(find.byKey(ValueKey('favorite-$favoriteKey')), findsOneWidget);
    expect(find.text('Тренды недели'), findsOneWidget);
    final favoritesY = tester.getTopLeft(find.text('Избранное')).dy;
    final shelvesY = tester.getTopLeft(find.text('Тренды недели')).dy;
    expect(favoritesY, lessThan(shelvesY));
    await _unmount(tester);
  });

  testWidgets('hidden vault gesture (5 taps on title) pushes VaultScreen', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final prefs = await SharedPreferences.getInstance();
    final secrets = MemorySecretStore();
    final profiles = ProfileController(preferences: prefs, secrets: secrets);
    await profiles.init();
    final client = _mockHub(shelves: const []);
    final (hub, catalog) = await _makeControllers(client);
    final vault = VaultController(
      api: VaultApi(client: client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
    );
    final db = openMemoryDatabase();
    addTearDown(() async {
      catalog.dispose();
      hub.dispose();
      vault.dispose();
      profiles.dispose();
      await db.close();
    });
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
        library: LibraryRepository(db),
        profiles: profiles,
        vault: vault,
      ),
    );
    await tester.pumpAndSettle();

    for (var i = 0; i < 4; i++) {
      await tester.tap(find.text('OmniCinema').first);
      await tester.pump(const Duration(milliseconds: 30));
    }
    await tester.pumpAndSettle();
    expect(find.byType(VaultScreen), findsNothing);

    await tester.tap(find.text('OmniCinema').first);
    await tester.pumpAndSettle();
    expect(find.byType(VaultScreen), findsOneWidget);
    expect(find.text('Подтвердите PIN'), findsOneWidget);
    await _unmount(tester);
  });

  testWidgets('kids profile hides hero and quick IPTV actions', (tester) async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final prefs = await SharedPreferences.getInstance();
    final secrets = MemorySecretStore();
    final profiles = ProfileController(preferences: prefs, secrets: secrets);
    await profiles.init();
    expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
    expect(await profiles.enterKids(), isNull);
    final client = _mockHub(
      shelves: [
        {
          'id': 'kids',
          'title': 'Детские мультфильмы',
          'items': [
            _cardJson(
              'kids:1',
              'Весёлый мультфильм',
              mediaType: 'movie',
              category: 'kids',
              ageRating: '0+',
              posterUrl: 'https://cdn.example/kids-poster.jpg',
              backdropUrl: 'https://cdn.example/kids-backdrop.jpg',
            ),
          ],
        },
      ],
    );
    final (hub, catalog) = await _makeControllers(client);
    await catalog.setProfile('kids');
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
      profiles.dispose();
    });
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
        profiles: profiles,
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('Детский режим'), findsOneWidget);
    expect(find.byType(SpotlightHero), findsNothing);
    expect(find.byKey(const ValueKey('hero-banner')), findsNothing);
    expect(find.byTooltip('IPTV и EPG'), findsNothing);
    expect(find.byTooltip('RU-локализация'), findsNothing);
    expect(find.byTooltip('Офлайн-загрузки'), findsNothing);
    expect(find.widgetWithText(ChoiceChip, 'Стандарт'), findsNothing);
    expect(find.widgetWithText(ChoiceChip, 'Мультфильмы'), findsOneWidget);
    expect(find.byTooltip('Выйти из детского режима'), findsOneWidget);
    await _unmount(tester);
  });

  testWidgets('unconfigured Hub shows connect card', (tester) async {
    final client = _mockHub(shelves: const []);
    final (hub, catalog) = await _makeControllers(
      client,
      settings: _unconfiguredSettings,
    );
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    expect(catalog.connected, isFalse);
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Подключите Go Hub'), findsOneWidget);
    expect(find.text('Настроить Hub'), findsOneWidget);
    expect(find.byKey(const ValueKey('hero-banner')), findsNothing);
    await _unmount(tester);
  });

  testWidgets('home fits 320 px without overflow', (tester) async {
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    await repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:1',
      title: 'Серия',
      mediaType: 'series',
      episodeKey: 's1e2',
      positionMs: 60000,
      durationMs: 600000,
      updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
    );
    await repo.toggleBookmark(
      profileType: 'standard',
      mediaId: 'yts:2',
      title: 'Любимый фильм',
      listType: LibraryRepository.listFavorite,
    );
    final client = _mockHub(
      shelves: [
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': [
            _cardJson(
              'yts:100',
              'Фильм для проверки',
              backdropUrl: 'https://cdn.example/backdrop.jpg',
              posterUrl: 'https://cdn.example/poster.jpg',
              overview: 'Короткое описание фильма для проверки узкого экрана.',
              genres: ['Фантастика'],
            ),
            _cardJson('yts:101', 'Второй фильм'),
            _cardJson('yts:102', 'Третий фильм'),
            _cardJson('yts:103', 'Четвёртый фильм'),
            _cardJson('yts:104', 'Пятый фильм'),
          ],
        },
      ],
    );
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        catalogController: catalog,
        localizationController: hub,
        library: repo,
        clock: () => DateTime(2026, 1, 1, 9),
      ),
      size: const Size(320, 640),
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.byKey(const ValueKey('hero-banner')), findsOneWidget);
    expect(
      find.byKey(const ValueKey<String>('spotlight-play-yts:100')),
      findsOneWidget,
    );
    expect(find.text('Доброе утро!'), findsOneWidget);
    await tester.scrollUntilVisible(
      find.byType(ContinueWatchingCard),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.byType(ContinueWatchingCard), findsOneWidget);
    await _unmount(tester);
  });

  testWidgets('Ctrl+K triggers search callback', (tester) async {
    final client = _mockHub(shelves: const []);
    final (hub, catalog) = await _makeControllers(client);
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    var opened = 0;
    await _pumpHome(
      tester,
      HomeScreen(
        onOpenSettings: () {},
        onOpenSearch: ([String? query]) => opened++,
        catalogController: catalog,
        localizationController: hub,
      ),
    );
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pump(const Duration(milliseconds: 50));
    expect(opened, 1);
    await _unmount(tester);
  });
}
