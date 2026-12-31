import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_prefs_store.dart';
import 'package:omnicinema/features/iptv/iptv_screen.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/ui/catalog_browse_screen.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/theme.dart';

class _MemoryStore implements HubSettingsStore {
  _MemoryStore(this.value);
  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

const _card = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Тестовый тайтл',
  year: 2021,
  rating: 7.8,
  genres: ['Фантастика', 'Комедия'],
);

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  testWidgets('CatalogBrowseScreen filters by genre and title', (tester) async {
    final items = [
      _card,
      const MediaCard(
        id: 'yts:2',
        mediaType: 'movie',
        category: 'movies',
        title: 'Космическая одиссея',
        year: 2024,
        rating: 9.1,
        genres: ['Фантастика'],
      ),
    ];
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: CatalogBrowseScreen(
          title: 'Фильмы',
          items: items,
          onOpenCard: (_) {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 2 из 2'), findsOneWidget);
    expect(find.text('Тестовый тайтл'), findsOneWidget);
    expect(find.text('Космическая одиссея'), findsOneWidget);

    await tester.tap(find.widgetWithText(ChoiceChip, 'Комедия'));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 1 из 2'), findsOneWidget);
    expect(find.text('Космическая одиссея'), findsNothing);

    await tester.enterText(find.byType(TextField), 'нет такого');
    await tester.pumpAndSettle();
    expect(
      find.text('Ничего не найдено по выбранным фильтрам'),
      findsOneWidget,
    );
  });

  testWidgets('LibraryScreen shows progress/favorites/watchlist and removes', (
    tester,
  ) async {
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    await repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:1',
      title: 'Серия для продолжения',
      mediaType: 'series',
      episodeKey: 's1e2',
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
    MediaCard? openedCard;
    int? openedSeason;
    int? openedEpisode;
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: LibraryScreen(
          library: repo,
          profileType: 'standard',
          onOpenCard: (card, season, episode) async {
            openedCard = card;
            openedSeason = season;
            openedEpisode = episode;
          },
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Продолжить (1)'), findsOneWidget);
    expect(find.text('История (1)'), findsOneWidget);
    expect(find.text('Избранное (1)'), findsOneWidget);
    expect(find.text('Позже (1)'), findsOneWidget);
    expect(find.text('Серия для продолжения'), findsOneWidget);

    await tester.tap(find.text('Серия для продолжения'));
    await tester.pumpAndSettle();
    expect(openedCard?.id, 'yts:1');
    expect(openedSeason, 1);
    expect(openedEpisode, 2);

    await tester.tap(find.text('Избранное (1)'));
    await tester.pumpAndSettle();
    expect(find.text('Любимый фильм'), findsOneWidget);
    await tester.tap(find.byTooltip('Убрать из списка'));
    await tester.pumpAndSettle();
    expect(find.text('В избранном пока пусто'), findsOneWidget);
    expect(await repo.listBookmarks('standard'), hasLength(1));

    await tester.ensureVisible(find.text('Позже (1)'));
    await tester.tap(find.text('Позже (1)'));
    await tester.pumpAndSettle();
    expect(find.text('На потом'), findsOneWidget);
    expect(
      (await repo.listBookmarks(
        'standard',
        listType: LibraryRepository.listWatchlist,
      )).single.mediaId,
      'yts:3',
    );
  });

  testWidgets('HomeScreen shows hero, recent searches and watchlist button', (
    tester,
  ) async {
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    await repo.recordSearch('standard', 'Дюна');
    final searchQueries = <String>[];
    final baseCard = {
      'id': 'yts:1',
      'media_type': 'movie',
      'category': 'movies',
      'title': 'Тестовый тайтл',
      'year': 2021,
      'rating': 7.8,
      'genres': ['Фантастика'],
      'backdrop_url': 'https://image.example/backdrop.jpg',
      'poster_url': 'https://image.example/poster.jpg',
      'overview': 'Описание тестового фильма.',
    };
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
              'items': [baseCard],
            },
          ],
        });
      }
      if (path == '/api/v1/catalog/search') {
        searchQueries.add(request.url.queryParameters['q'] ?? '');
        return _json({
          'items': [
            {
              'id': 'yts:9',
              'media_type': 'movie',
              'category': 'movies',
              'title': 'Найденный фильм',
            },
          ],
          'total': 1,
        });
      }
      if (path == '/api/v1/streams/resolve') {
        return _json([
          {
            'source_id': 'kodik:1',
            'provider_name': 'kodik',
            'source_type': 'hls',
            'title': 'Поток 1080p',
            'quality': '1080p',
            'play_url': 'https://cdn.example/film.m3u8',
          },
        ]);
      }
      return _json({'error': 'not found'}, 404);
    });
    final hub = LocalizationController(
      api: LocalizationApi(client: client),
      store: _MemoryStore(_settings),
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
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Scaffold(
          body: HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: hub,
            library: repo,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('hero-banner')), findsOneWidget);
    // The redesign shows the synopsis inside the spotlight hero on Home.
    expect(find.text('Описание тестового фильма.'), findsOneWidget);
    expect(find.text('Недавние запросы'), findsOneWidget);
    expect(find.widgetWithText(ActionChip, 'Дюна'), findsOneWidget);

    await tester.tap(find.widgetWithText(ActionChip, 'Дюна'));
    await tester.pumpAndSettle();
    expect(searchQueries, ['Дюна']);
    expect(find.text('Результаты поиска: 1'), findsOneWidget);
    expect(find.text('Найденный фильм'), findsOneWidget);
  });

  testWidgets('Card sheet adds title to watchlist', (tester) async {
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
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
                  'id': 'yts:5',
                  'media_type': 'movie',
                  'category': 'movies',
                  'title': 'Карточка для списка',
                  'overview': 'Интересное описание.',
                  'genres': ['Драма'],
                },
              ],
            },
          ],
        });
      }
      if (path == '/api/v1/streams/resolve') {
        return _json([
          {
            'source_id': 'kodik:1',
            'provider_name': 'kodik',
            'source_type': 'hls',
            'title': 'Поток',
            'quality': '1080p',
            'play_url': 'https://cdn.example/film.m3u8',
          },
        ]);
      }
      return _json({'error': 'not found'}, 404);
    });
    final hub = LocalizationController(
      api: LocalizationApi(client: client),
      store: _MemoryStore(_settings),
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
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Scaffold(
          body: HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: hub,
            library: repo,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('Карточка для списка'),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Карточка для списка'));
    await tester.pumpAndSettle();
    expect(find.text('Интересное описание.'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('card-watchlist-button')));
    await tester.pumpAndSettle();
    final watchlist = await repo.listBookmarks(
      'standard',
      listType: LibraryRepository.listWatchlist,
    );
    expect(watchlist.map((e) => e.mediaId), ['yts:5']);
    // The detail screen exposes the watchlist action in the app bar and in
    // the hero action row, so both tooltips are present.
    expect(find.byTooltip('Убрать из «Смотреть позже»'), findsWidgets);
  });

  testWidgets('IPTV screen toggles favorite and filters favorites', (
    tester,
  ) async {
    final client = MockClient((request) async {
      if (request.url.path == '/api/v1/localization/config') {
        return _json({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        });
      }
      if (request.url.path == '/api/v1/iptv/channels') {
        return _json({
          'channels': [
            {
              'id': 'ch1',
              'name': 'Первый',
              'group': 'Федеральные',
              'streams': [
                {
                  'url': 'https://tv.example/1.m3u8',
                  'source': 'primary',
                  'priority': 1,
                },
              ],
            },
            {
              'id': 'ch2',
              'name': 'Второй',
              'group': 'Развлечения',
              'streams': [
                {
                  'url': 'https://tv.example/2.m3u8',
                  'source': 'primary',
                  'priority': 1,
                },
              ],
            },
          ],
          'total': 2,
        });
      }
      return _json({'error': 'not found'}, 404);
    });
    final hub = LocalizationController(
      api: LocalizationApi(client: client),
      store: _MemoryStore(_settings),
    );
    await hub.init();
    final prefs = MemoryIptvPrefsStore();
    final controller = IptvController(
      api: IptvApi(client: client),
      hub: hub,
      prefsStore: prefs,
    );
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: IptvScreen(controller: controller, onPlay: (_) async {}),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Первый'), findsOneWidget);
    expect(find.text('Второй'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('iptv-fav-ch1')));
    await tester.pumpAndSettle();
    expect(prefs.value.favorites, contains('ch1'));
    await tester.tap(find.byKey(const ValueKey('iptv-favorites-filter')));
    await tester.pumpAndSettle();
    expect(find.text('Первый'), findsOneWidget);
    expect(find.text('Второй'), findsNothing);
    controller.dispose();
    hub.dispose();
  });
}
