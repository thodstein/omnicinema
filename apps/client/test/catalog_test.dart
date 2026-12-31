import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/media_detail_screen.dart';
import 'package:omnicinema/ui/search_screen.dart';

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
  mode: LocalizationMode.both,
);

Map<String, String> _jsonHeaders(http.Request request) => {
  'content-type': 'application/json; charset=utf-8',
};

Map<String, dynamic> _cardJson(String id, String title) => {
  'id': id,
  'media_type': 'movie',
  'category': 'movies',
  'title': title,
  'year': 1999,
  'imdb_id': 'tt0133093',
  'rating': 8.7,
  'rating_source': 'yts',
  'age_rating': 'PG',
};

MockClient _mockHub({
  List<String>? homeCategories,
  List<String>? searchQueries,
  Map<String, dynamic>? torrentResponse,
  List<Map<String, dynamic>>? resolveRequests,
}) {
  return MockClient((request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
          'max_cues': 3000,
          'max_subtitle_bytes': 1048576,
        }),
        200,
        headers: _jsonHeaders(request),
      );
    }
    if (path == '/api/v1/catalog/home') {
      final category = request.url.queryParameters['category'];
      homeCategories?.add(category ?? '');
      expect(request.url.queryParameters['profile_type'], isNotNull);
      return http.Response(
        jsonEncode({
          'shelves': [
            {
              'id': category ?? 'trending',
              'title': 'Тренды недели',
              'items': [_cardJson('yts:1', 'Тестовый фильм')],
            },
          ],
        }),
        200,
        headers: _jsonHeaders(request),
      );
    }
    if (path == '/api/v1/catalog/search') {
      searchQueries?.add(request.url.queryParameters['q'] ?? '');
      return http.Response(
        jsonEncode({
          'items': [_cardJson('yts:2', 'Найденный фильм')],
          'total': 1,
        }),
        200,
        headers: _jsonHeaders(request),
      );
    }
    if (path == '/api/v1/streams/resolve') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      expect(body['title'], isNotNull);
      resolveRequests?.add(body);
      final hasRu = (body['media_id'] ?? '') == 'yts:ru';
      return http.Response(
        jsonEncode([
          {
            'source_id': 'yts:1:abc',
            'provider_name': 'yts',
            'source_type': 'torrent',
            'title': 'Фильм [1080p]',
            'quality': '1080p',
            'size_bytes': 1500000000,
            'seeders': 42,
            'has_ru_subs': hasRu,
            'magnet_uri':
                'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            'play_url':
                'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            'health_score': 90,
          },
          if (hasRu)
            {
              'source_id': 'kodik:1',
              'provider_name': 'kodik',
              'source_type': 'hls',
              'title': 'Фильм (Дубляж)',
              'quality': '1080p',
              'voice_studio': 'Дубляж',
              'has_ru_subs': true,
              'play_url': 'https://cdn.example/film.m3u8',
              'health_score': 25,
            },
        ]),
        200,
        headers: _jsonHeaders(request),
      );
    }
    if (path == '/api/v1/torrents/stream') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      expect(body['magnet_uri'], contains('magnet:'));
      expect(body['device_class'], isIn(['mobile', 'desktop', 'tv']));
      return http.Response(
        jsonEncode(
          torrentResponse ??
              {
                'stream_url':
                    'http://torrserver:8090/stream?link=abc&index=0&play',
                'hash': 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                'cache_profile': {'device_class': body['device_class']},
              },
        ),
        200,
        headers: _jsonHeaders(request),
      );
    }
    if (path == '/api/v1/catalog/home') {
      return http.Response(
        '{"shelves":[]}',
        200,
        headers: _jsonHeaders(request),
      );
    }
    return http.Response(
      jsonEncode({'error': 'Тестовая ошибка Hub'}),
      500,
      headers: _jsonHeaders(request),
    );
  });
}

void main() {
  testWidgets('OmniHubClient parses catalog, streams and torrents', (
    tester,
  ) async {
    final client = OmniHubClient(client: _mockHub());
    final shelves = await client.catalogHome(
      _settings,
      profileType: 'kids',
      category: 'movies',
    );
    expect(shelves, hasLength(1));
    expect(shelves.first.title, 'Тренды недели');
    final card = shelves.first.items.first;
    expect(card.id, 'yts:1');
    expect(card.imdbId, 'tt0133093');
    expect(card.displayRating, 8.7);
    expect(card.typeLabel, 'Фильм');
    expect(card.localizationImdbId, 'tt0133093');

    final results = await client.catalogSearch(
      _settings,
      'matrix',
      profileType: 'standard',
    );
    expect(results.single.title, 'Найденный фильм');

    final streams = await client.resolveStreams(
      _settings,
      const ResolveRequest(
        mediaId: 'yts:1',
        title: 'Тестовый фильм',
        category: 'movies',
      ),
    );
    expect(streams, hasLength(1));
    expect(streams.first.isTorrent, isTrue);
    expect(streams.first.seeders, 42);
    expect(streams.first.hasRuSubs, isFalse);
    expect(streams.first.magnetUri, startsWith('magnet:?'));

    final torrent = await client.torrentStream(
      _settings,
      magnetUri: 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      deviceClass: 'mobile',
    );
    expect(torrent.streamUrl, startsWith('http://torrserver:8090/stream'));

    expect(
      () => client.catalogHome(
        const HubSettings(baseUrl: 'http://hub.example:8080', token: 'bad'),
      ),
      returnsNormally,
    );
    // 500 with JSON error maps to a user-readable message.
    final errorClient = OmniHubClient(
      client: MockClient(
        (request) async => http.Response(
          jsonEncode({'error': 'Каталог временно недоступен'}),
          502,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
    );
    await expectLater(
      () => errorClient.catalogHome(_settings),
      throwsA(
        isA<HubApiException>().having(
          (e) => e.message,
          'message',
          'Каталог временно недоступен',
        ),
      ),
    );
  });

  test('ResolveRequest serializes kp_id only when positive', () {
    final withKp = const ResolveRequest(
      mediaId: 'collaps:kp-301',
      title: 'Фильм',
      kpId: 301,
    ).toJson();
    expect(withKp['kp_id'], 301);
    expect(withKp['media_id'], 'collaps:kp-301');

    final defaults = const ResolveRequest(
      mediaId: 'yts:1',
      title: 'Фильм',
    ).toJson();
    expect(defaults.containsKey('kp_id'), isFalse);
    expect(const ResolveRequest(mediaId: 'yts:1', title: 'Фильм').kpId, 0);

    final zero = const ResolveRequest(
      mediaId: 'yts:1',
      title: 'Фильм',
      kpId: 0,
    ).toJson();
    expect(zero.containsKey('kp_id'), isFalse);
  });

  testWidgets('CatalogController passes card kp_id to streams resolve', (
    tester,
  ) async {
    final resolveRequests = <Map<String, dynamic>>[];
    final mock = _mockHub(resolveRequests: resolveRequests);
    final loc = LocalizationController(
      api: LocalizationApi(client: mock),
      store: _MemoryStore(_settings),
    );
    await loc.init();
    final catalog = CatalogController(
      api: OmniHubClient(client: mock),
      hub: loc,
    );
    await catalog.init();

    const withKp = MediaCard(
      id: 'collaps:kp-301',
      mediaType: 'movie',
      category: 'movies',
      title: 'Фильм с Кинопоиском',
      kpId: 301,
    );
    await catalog.resolveCard(withKp);
    expect(resolveRequests, hasLength(1));
    expect(resolveRequests.single['media_id'], 'collaps:kp-301');
    expect(resolveRequests.single['kp_id'], 301);

    const withoutKp = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Фильм без Кинопоиска',
    );
    await catalog.resolveCard(withoutKp);
    expect(resolveRequests, hasLength(2));
    expect(resolveRequests.last.containsKey('kp_id'), isFalse);

    catalog.dispose();
    loc.dispose();
  });

  testWidgets(
    'CatalogController loads shelves, searches, resolves and opens streams',
    (tester) async {
      final homeCategories = <String>[];
      final searchQueries = <String>[];
      final mock = _mockHub(
        homeCategories: homeCategories,
        searchQueries: searchQueries,
      );
      final loc = LocalizationController(
        api: LocalizationApi(client: mock),
        store: _MemoryStore(_settings),
      );
      await loc.init();
      final catalog = CatalogController(
        api: OmniHubClient(client: mock),
        hub: loc,
      );
      await catalog.init();
      expect(catalog.connected, isTrue);
      expect(catalog.shelves, hasLength(1));

      await catalog.setCategory('movies');
      expect(homeCategories.last, 'movies');
      await catalog.setProfile('kids');
      expect(homeCategories.last, 'movies');

      await catalog.search('matrix');
      expect(searchQueries.last, 'matrix');
      expect(catalog.searchResults.single.title, 'Найденный фильм');
      catalog.clearSearch();
      expect(catalog.searchQuery, isEmpty);

      final card = catalog.shelves.first.items.first;
      await catalog.resolveCard(card);
      expect(catalog.resolving, isFalse);
      expect(catalog.streams, hasLength(1));
      expect(catalog.selectedNeedsLocalization, isTrue);

      final ruCard = const MediaCard(
        id: 'yts:ru',
        mediaType: 'movie',
        category: 'movies',
        title: 'RU фильм',
      );
      catalog.selectedCard = ruCard;
      await catalog.resolveCard(ruCard);
      expect(catalog.streams, hasLength(2));
      expect(catalog.selectedNeedsLocalization, isFalse);

      await catalog.openStream(catalog.streams.last);
      expect(catalog.activeStreamUrl, 'https://cdn.example/film.m3u8');
      expect(catalog.activeStreamIsTorrent, isFalse);

      await catalog.openStream(catalog.streams.first, deviceClass: 'tv');
      expect(
        catalog.activeStreamUrl,
        startsWith('http://torrserver:8090/stream'),
      );
      expect(catalog.activeStreamIsTorrent, isTrue);
      expect(catalog.streamError, isNull);

      catalog.closeCard();
      expect(catalog.selectedCard, isNull);
      expect(catalog.activeStreamUrl, isNull);
      catalog.dispose();
      loc.dispose();
    },
  );

  testWidgets(
    'HomeScreen shows catalog shelves, card sheet and configures Hub',
    (tester) async {
      final mock = _mockHub();
      final loc = LocalizationController(
        api: LocalizationApi(client: mock),
        store: _MemoryStore(_settings),
      );
      await loc.init();
      final catalog = CatalogController(
        api: OmniHubClient(client: mock),
        hub: loc,
      );
      await catalog.init();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HomeScreen(
              onOpenSettings: () {},
              catalogController: catalog,
              localizationController: loc,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Тренды недели'), findsOneWidget);
      expect(find.text('Тестовый фильм'), findsOneWidget);
      expect(find.text('Стандарт'), findsOneWidget);
      expect(find.text('Детям'), findsWidgets);

      await tester.scrollUntilVisible(
        find.text('Тестовый фильм'),
        200,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Тестовый фильм'));
      await tester.pumpAndSettle();
      expect(find.byType(MediaDetailScreen), findsOneWidget);
      final detailScrollable = find
          .descendant(
            of: find.byType(MediaDetailScreen),
            matching: find.byType(Scrollable),
          )
          .first;
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('detail-ru-localization-button')),
        200,
        scrollable: detailScrollable,
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('detail-ru-localization-button')),
        findsOneWidget,
      );
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('stream-play-0')),
        200,
        scrollable: detailScrollable,
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('stream-play-0')), findsOneWidget);
      catalog.dispose();
      loc.dispose();
    },
  );

  testWidgets('HomeScreen shows onboarding when Hub is not configured', (
    tester,
  ) async {
    const unconfigured = HubSettings(
      baseUrl: 'http://hub.example:8080',
      token: '',
    );
    final mock = _mockHub();
    final loc = LocalizationController(
      api: LocalizationApi(client: mock),
      store: _MemoryStore(unconfigured),
    );
    await loc.init();
    final catalog = CatalogController(
      api: OmniHubClient(client: mock),
      hub: loc,
    );
    await catalog.init();
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: loc,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Подключите Go Hub'), findsOneWidget);
    expect(find.text('Настроить Hub'), findsOneWidget);
    catalog.dispose();
    loc.dispose();
  });

  testWidgets(
    'HomeScreen Ctrl+K focuses search and Tab traversal reaches controls',
    (tester) async {
      final mock = _mockHub();
      final loc = LocalizationController(
        api: LocalizationApi(client: mock),
        store: _MemoryStore(_settings),
      );
      await loc.init();
      final catalog = CatalogController(
        api: OmniHubClient(client: mock),
        hub: loc,
      );
      await catalog.init();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HomeScreen(
              onOpenSettings: () {},
              catalogController: catalog,
              localizationController: loc,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(SearchScreen), findsNothing);

      // Desktop hotkey Ctrl+K opens the search screen with a focused field.
      await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      await tester.pumpAndSettle();
      expect(find.byType(SearchScreen), findsOneWidget);
      final searchField = find.byKey(const ValueKey('search-field'));
      expect(searchField, findsOneWidget);
      expect(
        tester
            .widget<EditableText>(
              find.descendant(
                of: searchField,
                matching: find.byType(EditableText),
              ),
            )
            .focusNode
            .hasFocus,
        isTrue,
      );

      // Keyboard/D-Pad traversal moves focus through interactive controls.
      final initialFocus = FocusManager.instance.primaryFocus;
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump(const Duration(milliseconds: 50));
      expect(FocusManager.instance.primaryFocus, isNot(same(initialFocus)));
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump(const Duration(milliseconds: 50));
      expect(FocusManager.instance.primaryFocus, isNotNull);

      catalog.dispose();
      loc.dispose();
    },
  );
}
