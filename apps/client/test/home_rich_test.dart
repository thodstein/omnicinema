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
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/ui/catalog_browse_screen.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/media_widgets.dart';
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

const _unconfiguredSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: '',
  mode: LocalizationMode.off,
);

Map<String, String> _jsonHeaders() => {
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
  List<String> genres = const [],
  String overview = '',
  double rating = 7.5,
}) => {
  'id': id,
  'media_type': mediaType,
  'category': category,
  'title': title,
  'year': year,
  'rating': rating,
  'genres': genres,
  'overview': overview,
};

http.Response? _localizationConfigResponse(http.Request request) {
  if (request.url.path != '/api/v1/localization/config') return null;
  return _json({
    'enabled': true,
    'target_language': 'ru',
    'default_voice': 'ru-irinia-medium',
    'voices': ['ru-irinia-medium'],
    'modes': ['subtitles', 'voice', 'both'],
  });
}

Future<(LocalizationController, CatalogController)> _makeCatalog(
  http.Client client, {
  HubSettings settings = _settings,
}) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: _MemoryStore(settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: client),
    hub: hub,
  );
  await catalog.init();
  return (hub, catalog);
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('CatalogController.similarFor', () {
    testWidgets(
      'sends profile/category/media/exclude/genre params, caches and fails soft',
      (tester) async {
        final similarRequests = <Uri>[];
        var failSimilar = false;
        var emptySimilar = false;
        final client = MockClient((request) async {
          final config = _localizationConfigResponse(request);
          if (config != null) return config;
          final path = request.url.path;
          if (path == '/api/v1/catalog/home') {
            return _json({
              'shelves': [
                {
                  'id': 'trending',
                  'title': 'Тренды недели',
                  'items': [_cardJson('yts:1', 'Матрица')],
                },
              ],
            });
          }
          if (path == '/api/v1/catalog/similar') {
            similarRequests.add(request.url);
            if (failSimilar) {
              return _json({'error': 'Каталог временно недоступен'}, 503);
            }
            if (emptySimilar) {
              return _json({'items': []});
            }
            final profile = request.url.queryParameters['profile_type'];
            if (profile == 'kids') {
              return _json({
                'items': [_cardJson('kids:7', 'Весёлый мультфильм')],
              });
            }
            return _json({
              'items': [
                _cardJson('yts:2', 'Похожий боевик', genres: ['Фантастика']),
                _cardJson('yts:3', 'Похожая драма'),
              ],
            });
          }
          return _json({'error': 'not found'}, 404);
        });
        final (hub, catalog) = await _makeCatalog(client);
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });

        const seed = MediaCard(
          id: 'yts:1',
          mediaType: 'movie',
          category: 'movies',
          title: 'Матрица',
          genres: ['Фантастика', 'Боевик'],
        );
        final items = await catalog.similarFor(seed, limit: 8);
        expect(items.map((e) => e.title).toList(), [
          'Похожий боевик',
          'Похожая драма',
        ]);
        expect(similarRequests, hasLength(1));
        final params = similarRequests.single.queryParameters;
        expect(params['profile_type'], 'standard');
        expect(params['exclude_id'], 'yts:1');
        expect(params['media_type'], 'movie');
        expect(params['category'], 'movies');
        expect(params['genre'], 'Фантастика');
        expect(params['limit'], '8');

        // Cached by profile + card + limit.
        final cached = await catalog.similarFor(seed, limit: 8);
        expect(cached, hasLength(2));
        expect(similarRequests, hasLength(1));

        // A different limit is a distinct cache key.
        await catalog.similarFor(seed, limit: 5);
        expect(similarRequests, hasLength(2));
        expect(similarRequests.last.queryParameters['limit'], '5');

        // Errors and empty responses produce an empty list, not an exception.
        failSimilar = true;
        final failed = await catalog.similarFor(
          const MediaCard(
            id: 'yts:9',
            mediaType: 'movie',
            category: 'movies',
            title: 'Ошибка',
          ),
        );
        expect(failed, isEmpty);
        emptySimilar = true;
        failSimilar = false;
        final empty = await catalog.similarFor(
          const MediaCard(
            id: 'yts:10',
            mediaType: 'movie',
            category: 'movies',
            title: 'Пусто',
          ),
        );
        expect(empty, isEmpty);

        // Profile switch invalidates the cache and requests the kids profile.
        await catalog.setProfile('kids');
        emptySimilar = false;
        final kids = await catalog.similarFor(seed, limit: 8);
        expect(kids.single.title, 'Весёлый мультфильм');
        expect(similarRequests.last.queryParameters['profile_type'], 'kids');
        expect(similarRequests.last.queryParameters['exclude_id'], 'yts:1');

        // Back to standard: cache was cleared, so a new request is issued.
        final countBefore = similarRequests.length;
        await catalog.setProfile('standard');
        final standardAgain = await catalog.similarFor(seed, limit: 8);
        expect(standardAgain, hasLength(2));
        expect(similarRequests.length, countBefore + 1);
        expect(
          similarRequests.last.queryParameters['profile_type'],
          'standard',
        );
      },
    );

    testWidgets(
      'returns empty list without requests when Hub is not connected',
      (tester) async {
        var requests = 0;
        final client = MockClient((request) async {
          requests++;
          final config = _localizationConfigResponse(request);
          if (config != null) return config;
          return _json({'error': 'not found'}, 404);
        });
        final (hub, catalog) = await _makeCatalog(
          client,
          settings: _unconfiguredSettings,
        );
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });
        expect(catalog.connected, isFalse);
        final requestsBefore = requests;
        final items = await catalog.similarFor(
          const MediaCard(
            id: 'yts:1',
            mediaType: 'movie',
            category: 'movies',
            title: 'Матрица',
          ),
        );
        expect(items, isEmpty);
        expect(requests, requestsBefore);
      },
    );
  });

  group('HomeScreen "Потому что вы смотрели"', () {
    testWidgets(
      'shows similar shelf after continue watching and opens cards/browse',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(1200, 1600);
        addTearDown(tester.view.reset);
        final db = openMemoryDatabase();
        addTearDown(db.close);
        final repo = LibraryRepository(db);
        await repo.saveProgress(
          profileType: 'standard',
          mediaId: 'yts:1',
          title: 'Матрица',
          mediaType: 'movie',
          category: 'movies',
          episodeKey: 's1e2',
          positionMs: 120000,
          durationMs: 600000,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(5000),
        );
        final similarRequests = <Uri>[];
        final client = MockClient((request) async {
          final config = _localizationConfigResponse(request);
          if (config != null) return config;
          final path = request.url.path;
          if (path == '/api/v1/catalog/home') {
            return _json({
              'shelves': [
                {
                  'id': 'trending',
                  'title': 'Тренды недели',
                  'items': [_cardJson('yts:100', 'Главный фильм')],
                },
              ],
            });
          }
          if (path == '/api/v1/catalog/similar') {
            similarRequests.add(request.url);
            return _json({
              'items': [
                _cardJson(
                  'yts:200',
                  'Похожий боевик',
                  overview: 'Описание похожего боевика.',
                ),
                _cardJson('yts:201', 'Похожая драма'),
                // Duplicates of the seed/continue row must be dropped.
                _cardJson('yts:1', 'Матрица'),
                _cardJson('yts:202', 'Третий похожий'),
                _cardJson('yts:203', 'Четвёртый похожий'),
                _cardJson('yts:204', 'Пятый похожий'),
                _cardJson('yts:205', 'Шестой похожий'),
              ],
            });
          }
          if (path == '/api/v1/streams/resolve') {
            return _json([]);
          }
          return _json({'error': 'not found'}, 404);
        });
        final (hub, catalog) = await _makeCatalog(client);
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
                clock: () => DateTime(2026, 1, 1, 9),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.text('Доброе утро!'), findsOneWidget);
        expect(find.text('В каталоге: 1 тайтл'), findsOneWidget);
        expect(find.text('Потому что вы смотрели'), findsOneWidget);
        final header = tester.widget<SectionHeader>(
          find.byKey(const ValueKey('because-you-watched-header')),
        );
        expect(header.subtitle, 'Матрица');

        // Request uses the seed card properties.
        expect(similarRequests, hasLength(1));
        final params = similarRequests.single.queryParameters;
        expect(params['profile_type'], 'standard');
        expect(params['exclude_id'], 'yts:1');
        expect(params['media_type'], 'movie');
        expect(params['category'], 'movies');
        expect(params['limit'], '12');

        // Deduplicated against the continue watching row.
        expect(find.byKey(const ValueKey('because-yts:1')), findsNothing);
        expect(find.byKey(const ValueKey('because-yts:200')), findsOneWidget);
        expect(find.byKey(const ValueKey('because-yts:205')), findsOneWidget);
        expect(find.text('Похожий боевик'), findsOneWidget);

        // The shelf follows the continue watching block.
        final continueY = tester
            .getTopLeft(find.text('Продолжить просмотр'))
            .dy;
        final similarY = tester
            .getTopLeft(find.text('Потому что вы смотрели'))
            .dy;
        final shelvesY = tester.getTopLeft(find.text('Тренды недели')).dy;
        expect(continueY, lessThan(similarY));
        expect(similarY, lessThan(shelvesY));

        // Opening a similar card shows the full-screen detail view.
        await tester.tap(find.byKey(const ValueKey('because-yts:200')));
        await tester.pumpAndSettle();
        expect(find.text('Описание похожего боевика.'), findsOneWidget);
        await tester.tap(find.byKey(const ValueKey('detail-back-button')));
        await tester.pumpAndSettle();

        // "Все" opens the browse grid with the similar items.
        await tester.tap(find.widgetWithText(TextButton, 'Все'));
        await tester.pumpAndSettle();
        expect(find.byType(CatalogBrowseScreen), findsOneWidget);
        expect(find.text('Потому что вы смотрели'), findsOneWidget);
        expect(find.text('Найдено: 6 из 6'), findsOneWidget);
      },
    );

    testWidgets('hides shelf on empty response or error without noise', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(1200, 1400);
      addTearDown(tester.view.reset);
      for (final scenario in <(String, http.Response Function())>[
        ('empty', () => _json({'items': []})),
        ('error', () => _json({'error': 'сбой'}, 500)),
      ]) {
        final db = openMemoryDatabase();
        addTearDown(db.close);
        final repo = LibraryRepository(db);
        await repo.saveProgress(
          profileType: 'standard',
          mediaId: 'yts:1',
          title: 'Матрица',
          mediaType: 'movie',
          category: 'movies',
          positionMs: 120000,
          durationMs: 600000,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(5000),
        );
        final client = MockClient((request) async {
          final config = _localizationConfigResponse(request);
          if (config != null) return config;
          final path = request.url.path;
          if (path == '/api/v1/catalog/home') {
            return _json({
              'shelves': [
                {
                  'id': 'trending',
                  'title': 'Тренды недели',
                  'items': [_cardJson('yts:100', 'Главный фильм')],
                },
              ],
            });
          }
          if (path == '/api/v1/catalog/similar') {
            return scenario.$2();
          }
          return _json({'error': 'not found'}, 404);
        });
        final (hub, catalog) = await _makeCatalog(client);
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
        expect(
          tester.takeException(),
          isNull,
          reason: 'scenario ${scenario.$1} must not break home',
        );
        expect(find.text('Продолжить просмотр'), findsOneWidget);
        expect(find.text('Тренды недели'), findsOneWidget);
        expect(
          find.text('Потому что вы смотрели'),
          findsNothing,
          reason: 'shelf must be hidden for ${scenario.$1}',
        );
      }
    });

    testWidgets('is not requested in kids profile and clears on switch', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(1200, 1400);
      addTearDown(tester.view.reset);
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        mediaType: 'movie',
        category: 'movies',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(5000),
      );
      await repo.saveProgress(
        profileType: 'kids',
        mediaId: 'kids:1',
        title: 'Весёлый мультфильм',
        mediaType: 'movie',
        category: 'kids',
        positionMs: 60000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(6000),
      );
      final similarRequests = <Uri>[];
      final client = MockClient((request) async {
        final config = _localizationConfigResponse(request);
        if (config != null) return config;
        final path = request.url.path;
        if (path == '/api/v1/catalog/home') {
          final profile = request.url.queryParameters['profile_type'];
          return _json({
            'shelves': [
              {
                'id': 'trending',
                'title': profile == 'kids'
                    ? 'Детские мультфильмы'
                    : 'Тренды недели',
                'items': [
                  _cardJson(
                    profile == 'kids' ? 'kids:9' : 'yts:100',
                    profile == 'kids' ? 'Мультфильм' : 'Главный фильм',
                  ),
                ],
              },
            ],
          });
        }
        if (path == '/api/v1/catalog/similar') {
          similarRequests.add(request.url);
          return _json({
            'items': [_cardJson('yts:200', 'Похожий боевик')],
          });
        }
        return _json({'error': 'not found'}, 404);
      });
      final (hub, catalog) = await _makeCatalog(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      await catalog.setProfile('kids');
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
      expect(find.text('Продолжить просмотр'), findsOneWidget);
      expect(find.text('Весёлый мультфильм'), findsWidgets);
      expect(find.text('Потому что вы смотрели'), findsNothing);
      expect(similarRequests, isEmpty);

      // Switching back to standard loads the shelf; switching to kids clears
      // the shelf row and stops further similar requests.
      await catalog.setProfile('standard');
      await tester.pumpAndSettle();
      expect(find.text('Потому что вы смотрели'), findsOneWidget);
      expect(similarRequests, hasLength(1));
      expect(
        similarRequests.single.queryParameters['profile_type'],
        'standard',
      );

      await catalog.setProfile('kids');
      await tester.pumpAndSettle();
      expect(find.text('Потому что вы смотрели'), findsNothing);
      expect(similarRequests, hasLength(1));
    });
  });

  group('MediaPosterCard rank badge', () {
    testWidgets('renders rank 1..10 with semantics and ignores other values', (
      tester,
    ) async {
      final semantics = tester.ensureSemantics();
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(320, 640);
      addTearDown(tester.view.reset);
      const rankedFirst = MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Первый в топе',
        year: 2024,
        rating: 8.4,
        ageRating: '16+',
      );
      const rankedTenth = MediaCard(
        id: 'yts:2',
        mediaType: 'movie',
        category: 'movies',
        title: 'Десятый в топе',
        year: 2023,
        rating: 7.9,
      );
      const unranked = MediaCard(
        id: 'yts:3',
        mediaType: 'movie',
        category: 'movies',
        title: 'Одиннадцатый без номера',
        year: 2022,
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: SingleChildScrollView(
              padding: const EdgeInsets.all(12),
              child: Wrap(
                spacing: 10,
                runSpacing: 10,
                children: const [
                  MediaPosterCard(
                    card: rankedFirst,
                    width: 138,
                    artworkHeight: 200,
                    rank: 1,
                    meta: 'Фильм • 2024',
                  ),
                  MediaPosterCard(
                    card: rankedTenth,
                    width: 138,
                    artworkHeight: 200,
                    rank: 10,
                    meta: 'Фильм • 2023',
                  ),
                  MediaPosterCard(
                    card: unranked,
                    width: 138,
                    artworkHeight: 200,
                    rank: 11,
                    meta: 'Фильм • 2022',
                  ),
                  MediaPosterCard(
                    card: unranked,
                    width: 138,
                    artworkHeight: 200,
                    meta: 'Фильм • 2022',
                  ),
                ],
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:2')),
        findsOneWidget,
      );
      expect(find.byKey(const ValueKey('media-card-rank-yts:3')), findsNothing);
      expect(find.text('1'), findsOneWidget);
      expect(find.text('10'), findsOneWidget);
      expect(find.bySemanticsLabel(RegExp(r'^Место 1$')), findsOneWidget);
      expect(find.bySemanticsLabel(RegExp(r'^Место 10$')), findsOneWidget);
      expect(find.bySemanticsLabel(RegExp(r'Место 11')), findsNothing);
      semantics.dispose();
    });

    testWidgets('renders in the light theme at 320 px without overflow', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(320, 640);
      addTearDown(tester.view.reset);
      const card = MediaCard(
        id: 'yts:5',
        mediaType: 'movie',
        category: 'movies',
        title: 'Очень длинное название фильма для проверки вёрстки на 320px',
        year: 2024,
        rating: 9.9,
        ageRating: '18+',
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.light(),
          home: const Scaffold(
            body: SingleChildScrollView(
              padding: EdgeInsets.all(12),
              child: MediaPosterCard(
                card: card,
                width: 138,
                artworkHeight: 200,
                rank: 3,
                progress: 0.4,
                meta: 'Фильм • 2024',
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:5')),
        findsOneWidget,
      );
      expect(find.text('3'), findsOneWidget);
    });
  });

  group('HomeScreen Top-10 shelf', () {
    MockClient rankedHub(List<Map<String, dynamic>> shelves) {
      return MockClient((request) async {
        final config = _localizationConfigResponse(request);
        if (config != null) return config;
        if (request.url.path == '/api/v1/catalog/home') {
          return _json({'shelves': shelves});
        }
        return _json({'error': 'not found'}, 404);
      });
    }

    List<Map<String, dynamic>> twelveCards(String prefix) => [
      for (var i = 1; i <= 12; i++) _cardJson('$prefix:$i', 'Фильм $i'),
    ];

    testWidgets('ranks trending shelf first 10 cards only', (tester) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(2400, 1400);
      addTearDown(tester.view.reset);
      final client = rankedHub([
        {'id': 'fresh', 'title': 'Новинки', 'items': twelveCards('fresh')},
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': twelveCards('yts'),
        },
      ]);
      final (hub, catalog) = await _makeCatalog(client);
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
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      MediaPosterCard cardAt(String shelfId, int index, String id) =>
          tester.widget<MediaPosterCard>(
            find.byKey(
              ValueKey('shelf-$shelfId-$index-$id'),
              skipOffstage: false,
            ),
          );
      expect(cardAt('trending', 0, 'yts:1').rank, 1);
      expect(cardAt('trending', 9, 'yts:10').rank, 10);
      expect(cardAt('trending', 10, 'yts:11').rank, isNull);
      expect(cardAt('trending', 11, 'yts:12').rank, isNull);
      // Non-trending shelf gets no rank numbers.
      expect(cardAt('fresh', 0, 'fresh:1').rank, isNull);
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:10')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('media-card-rank-yts:11')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('media-card-rank-fresh:1')),
        findsNothing,
      );
      expect(find.text('Топ-10 • 12 тайтлов'), findsOneWidget);
    });

    testWidgets('falls back to the first shelf when trending is absent', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(2400, 1400);
      addTearDown(tester.view.reset);
      final client = rankedHub([
        {'id': 'fresh', 'title': 'Новинки', 'items': twelveCards('fresh')},
      ]);
      final (hub, catalog) = await _makeCatalog(client);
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
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      MediaPosterCard cardAt(int index, String id) =>
          tester.widget<MediaPosterCard>(
            find.byKey(ValueKey('shelf-fresh-$index-$id'), skipOffstage: false),
          );
      expect(cardAt(0, 'fresh:1').rank, 1);
      expect(cardAt(9, 'fresh:10').rank, 10);
      expect(cardAt(10, 'fresh:11').rank, isNull);
    });

    testWidgets('home screen fits 320 px with ranking, greeting and shelf', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(320, 640);
      addTearDown(tester.view.reset);
      final client = rankedHub([
        {
          'id': 'trending',
          'title': 'Тренды недели',
          'items': twelveCards('yts'),
        },
      ]);
      final (hub, catalog) = await _makeCatalog(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.light(),
          home: Scaffold(
            body: HomeScreen(
              onOpenSettings: () {},
              catalogController: catalog,
              localizationController: hub,
              clock: () => DateTime(2026, 1, 1, 22),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.text('Добрый вечер!'), findsOneWidget);
      expect(find.textContaining('В каталоге: 12 тайтлов'), findsOneWidget);
    });
  });

  group('HomeScreen greeting', () {
    testWidgets('follows the time of day', (tester) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(800, 1000);
      addTearDown(tester.view.reset);
      final client = MockClient((request) async {
        final config = _localizationConfigResponse(request);
        if (config != null) return config;
        if (request.url.path == '/api/v1/catalog/home') {
          return _json({
            'shelves': [
              {
                'id': 'trending',
                'title': 'Тренды недели',
                'items': [_cardJson('yts:1', 'Фильм')],
              },
            ],
          });
        }
        return _json({'error': 'not found'}, 404);
      });
      final (hub, catalog) = await _makeCatalog(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      for (final (hour, greeting) in <(int, String)>[
        (8, 'Доброе утро!'),
        (14, 'Добрый день!'),
        (20, 'Добрый вечер!'),
        (2, 'Доброй ночи!'),
      ]) {
        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            home: Scaffold(
              body: HomeScreen(
                onOpenSettings: () {},
                catalogController: catalog,
                localizationController: hub,
                clock: () => DateTime(2026, 1, 1, hour),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(
          find.text(greeting),
          findsOneWidget,
          reason: 'greeting at $hour:00',
        );
      }
    });
  });

  group('CatalogBrowseScreen random title and active filters', () {
    const items = <MediaCard>[
      MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Тестовый тайтл',
        year: 2021,
        rating: 7.8,
        genres: ['Фантастика', 'Комедия'],
      ),
      MediaCard(
        id: 'yts:2',
        mediaType: 'movie',
        category: 'movies',
        title: 'Космическая одиссея',
        year: 2024,
        rating: 9.1,
        genres: ['Фантастика'],
      ),
      MediaCard(
        id: 'yts:3',
        mediaType: 'movie',
        category: 'movies',
        title: 'Тихий вечер',
        year: 2019,
        rating: 6.5,
        genres: ['Драма'],
      ),
      MediaCard(
        id: 'yts:4',
        mediaType: 'movie',
        category: 'movies',
        title: 'Весёлый побег',
        year: 2022,
        rating: 7.1,
        genres: ['Комедия'],
      ),
    ];

    testWidgets(
      'opens a random title from the filtered list and resets chips',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(1280, 800);
        addTearDown(tester.view.reset);
        final opened = <String>[];
        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            home: CatalogBrowseScreen(
              title: 'Подборка',
              items: items,
              onOpenCard: (card) => opened.add(card.id),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(ChoiceChip, 'Комедия'));
        await tester.pumpAndSettle();
        expect(find.text('Найдено: 2 из 4'), findsOneWidget);
        expect(
          find.byKey(const ValueKey('catalog-active-genre-chip')),
          findsOneWidget,
        );
        await tester.tap(find.byKey(const ValueKey('catalog-random-button')));
        await tester.pumpAndSettle();
        expect(opened, hasLength(1));
        expect(opened.single, anyOf('yts:1', 'yts:4'));

        // Query narrows the list to a single title → random is deterministic.
        await tester.enterText(find.byType(TextField), 'космическая');
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('catalog-active-query-chip')),
          findsOneWidget,
        );
        expect(find.text('Найдено: 0 из 4'), findsOneWidget);
        await tester.tap(find.byKey(const ValueKey('catalog-reset-filters')));
        await tester.pumpAndSettle();
        expect(find.text('Найдено: 4 из 4'), findsOneWidget);
        expect(
          find.byKey(const ValueKey('catalog-active-genre-chip')),
          findsNothing,
        );
        expect(
          find.byKey(const ValueKey('catalog-active-query-chip')),
          findsNothing,
        );

        await tester.enterText(find.byType(TextField), 'космическая');
        await tester.pumpAndSettle();
        expect(find.text('Найдено: 1 из 4'), findsOneWidget);
        await tester.tap(find.byKey(const ValueKey('catalog-random-button')));
        await tester.pumpAndSettle();
        expect(opened, hasLength(2));
        expect(opened.last, 'yts:2');
      },
    );

    testWidgets('fits 320 px with active filter chips', (tester) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(320, 640);
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.light(),
          home: CatalogBrowseScreen(
            title: 'Подборка',
            items: items,
            onOpenCard: (_) {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(ChoiceChip, 'Драма'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byType(TextField),
        'очень длинный поисковый запрос для проверки вёрстки',
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(const ValueKey('catalog-active-query-chip')),
        findsOneWidget,
      );
    });
  });

  group('LibraryScreen search, sort and summary', () {
    Future<LibraryRepository> seedLibrary() async {
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Ёжик в тумане',
        mediaType: 'movie',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:2',
        title: 'Матрица',
        mediaType: 'movie',
        positionMs: 300000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(3000),
      );
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:3',
        title: 'Аватар',
        mediaType: 'movie',
        positionMs: 60000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:4',
        title: 'Апельсин',
        listType: LibraryRepository.listFavorite,
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:5',
        title: 'Яблоко',
        listType: LibraryRepository.listFavorite,
      );
      return repo;
    }

    testWidgets('filters by title (ё→е), resets, sorts and shows summary', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(800, 1000);
      addTearDown(tester.view.reset);
      final repo = await seedLibrary();
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Summary: 5 unique titles, 3 of them in progress.
      expect(find.byKey(const ValueKey('library-summary')), findsOneWidget);
      expect(
        find.text('В библиотеке: 5 тайтлов • 3 в процессе'),
        findsOneWidget,
      );

      double titleY(String title) => tester.getTopLeft(find.text(title)).dy;
      // Default sort: newest first (updatedAt desc).
      expect(titleY('Матрица'), lessThan(titleY('Аватар')));
      expect(titleY('Аватар'), lessThan(titleY('Ёжик в тумане')));

      // Sort by title (ё is compared as е): Аватар → Ёжик → Матрица.
      await tester.tap(find.byKey(const ValueKey('library-sort-menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('По названию'));
      await tester.pumpAndSettle();
      expect(titleY('Аватар'), lessThan(titleY('Ёжик в тумане')));
      expect(titleY('Ёжик в тумане'), lessThan(titleY('Матрица')));

      // Search normalizes ё → е and filters the current tab only.
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'ежик',
      );
      await tester.pumpAndSettle();
      expect(find.text('Ёжик в тумане'), findsOneWidget);
      expect(find.text('Аватар'), findsNothing);
      expect(find.text('Матрица'), findsNothing);

      // Empty search state with a reset action.
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'нет такого',
      );
      await tester.pumpAndSettle();
      expect(find.text('Ничего не найдено по запросу'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('library-search-reset-empty')),
      );
      await tester.pumpAndSettle();
      expect(find.text('Матрица'), findsOneWidget);
      expect(
        tester
            .widget<TextField>(
              find.byKey(const ValueKey('library-search-field')),
            )
            .controller!
            .text,
        isEmpty,
      );

      // Sorting persists across tabs: favorites sorted by title too.
      await tester.ensureVisible(find.text('Избранное (2)'));
      await tester.tap(find.text('Избранное (2)'));
      await tester.pumpAndSettle();
      expect(find.text('Апельсин'), findsOneWidget);
      expect(find.text('Яблоко'), findsOneWidget);
      expect(titleY('Апельсин'), lessThan(titleY('Яблоко')));

      // Search applies to the favorites tab; suffix clears the query.
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'ябл',
      );
      await tester.pumpAndSettle();
      expect(find.text('Яблоко'), findsOneWidget);
      expect(find.text('Апельсин'), findsNothing);
      await tester.tap(find.byKey(const ValueKey('library-search-clear')));
      await tester.pumpAndSettle();
      expect(find.text('Апельсин'), findsOneWidget);

      // Back to continue watching: title sort is still active.
      await tester.ensureVisible(find.text('Продолжить (3)'));
      await tester.tap(find.text('Продолжить (3)'));
      await tester.pumpAndSettle();
      expect(titleY('Аватар'), lessThan(titleY('Ёжик в тумане')));
    });

    testWidgets(
      'statuses tab filters by query and keeps status chips working',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(800, 1000);
        addTearDown(tester.view.reset);
        final db = openMemoryDatabase();
        addTearDown(db.close);
        final repo = LibraryRepository(db);
        await repo.setBookmarkStatus(
          'standard',
          'yts:1',
          LibraryRepository.statusWatching,
          title: 'Смотрю сейчас',
          listType: LibraryRepository.listFavorite,
        );
        await repo.setBookmarkStatus(
          'standard',
          'yts:2',
          LibraryRepository.statusPlanned,
          title: 'В планах тайтл',
        );
        await tester.pumpWidget(
          MaterialApp(
            theme: OmniTheme.dark(),
            home: LibraryScreen(
              library: repo,
              profileType: 'standard',
              onOpenCard: (_, _, _) async {},
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.ensureVisible(find.text('Статусы (2)'));
        await tester.tap(find.text('Статусы (2)'));
        await tester.pumpAndSettle();
        expect(find.text('Смотрю сейчас'), findsOneWidget);
        expect(find.text('В планах тайтл'), findsOneWidget);

        await tester.enterText(
          find.byKey(const ValueKey('library-search-field')),
          'планах',
        );
        await tester.pumpAndSettle();
        expect(find.text('В планах тайтл'), findsOneWidget);
        expect(find.text('Смотрю сейчас'), findsNothing);
        expect(find.text('Все (1)'), findsOneWidget);
        await tester.tap(find.byKey(const ValueKey('library-search-clear')));
        await tester.pumpAndSettle();
        expect(find.text('Все (2)'), findsOneWidget);
      },
    );

    testWidgets('fits a 320 px viewport with search and summary', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(320, 640);
      addTearDown(tester.view.reset);
      final repo = await seedLibrary();
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.light(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'очень длинный поисковый запрос',
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.text('Ничего не найдено по запросу'), findsOneWidget);
    });
  });
}
