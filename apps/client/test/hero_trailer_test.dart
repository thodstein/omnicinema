import 'dart:convert';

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
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/ui/hero_trailer.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/omni_components.dart';
import 'package:omnicinema/ui/theme.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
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

Map<String, String> _jsonHeaders([Map<String, String> extra = const {}]) =>
    <String, String>{
      'content-type': 'application/json; charset=utf-8',
      ...extra,
    };

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

Map<String, dynamic> _cardJson(
  String id,
  String title, {
  String backdropUrl = 'https://cdn.example/backdrop.jpg',
  String posterUrl = 'https://cdn.example/poster.jpg',
}) => <String, dynamic>{
  'id': id,
  'media_type': 'movie',
  'category': 'movies',
  'title': title,
  'year': 2024,
  'age_rating': '12+',
  'poster_url': posterUrl,
  'backdrop_url': backdropUrl,
  'overview': 'Описание для героя.',
};

const MediaCard _card = MediaCard(
  id: 'tmdb:603',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  year: 1999,
);

MockClient _mockHub({
  required List<Map<String, dynamic>> shelves,
  List<Map<String, dynamic>> videos = const <Map<String, dynamic>>[],
  List<Map<String, dynamic>> streams = const <Map<String, dynamic>>[],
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
    if (path == '/api/v1/catalog/videos') {
      return _json({'videos': videos});
    }
    if (path == '/api/v1/streams/resolve') {
      return _json(streams);
    }
    if (path == '/api/v1/catalog/similar') {
      return _json({'items': <Object>[]});
    }
    if (path == '/api/v1/catalog/seasons') {
      return _json({'seasons': <Object>[]});
    }
    if (path == '/api/v1/health') {
      return _json({
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      });
    }
    if (path == '/api/v1/intro/markers') {
      return _json({'markers': <Object>[]});
    }
    return _json({'error': 'not found'}, 404);
  });
}

Future<(LocalizationController, CatalogController)> _makeControllers(
  http.Client client, {
  String profileType = 'standard',
}) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: _MemoryHubStore(_settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: client),
    hub: hub,
    initialProfileType: profileType,
  );
  await catalog.init();
  return (hub, catalog);
}

void _setView(WidgetTester tester) {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(1200, 1400);
  addTearDown(tester.view.reset);
}

Future<void> _pumpHome(WidgetTester tester, HomeScreen home) async {
  _setView(tester);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(body: home),
    ),
  );
}

Future<void> _unmount(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump();
}

Future<void> _pumpHero(WidgetTester tester, SpotlightHero hero) async {
  _setView(tester);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(body: hero),
    ),
  );
}

void main() {
  group('pickHeroTrailerVideo', () {
    test('prefers Trailer, then Teaser, then the first YouTube video', () {
      const videos = <MediaVideo>[
        MediaVideo(key: 'feature1234', site: 'YouTube', type: 'Featurette'),
        MediaVideo(key: 'vimeo123456', site: 'Vimeo', type: 'Trailer'),
        MediaVideo(key: 'bad key', site: 'YouTube', type: 'Trailer'),
        MediaVideo(key: 'teaser12345', site: 'YouTube', type: 'Teaser'),
        MediaVideo(
          key: 'trailer1234',
          site: 'YouTube',
          type: 'Official Trailer',
        ),
      ];
      expect(pickHeroTrailerVideo(videos)?.key, 'trailer1234');
      expect(pickHeroTrailerVideo(videos.sublist(0, 4))?.key, 'teaser12345');
      expect(
        pickHeroTrailerVideo(<MediaVideo>[videos.first])?.key,
        'feature1234',
      );
      expect(pickHeroTrailerVideo(const <MediaVideo>[]), isNull);
      expect(
        pickHeroTrailerVideo(const <MediaVideo>[
          MediaVideo(key: 'abcdefghijk', site: 'Vimeo', type: 'Trailer'),
        ]),
        isNull,
      );
    });
  });

  group('pickHeroTrailerOption', () {
    test('accepts only direct non-torrent YouTube options', () {
      const wrongProvider = StreamOption(
        sourceId: 'kodik:1',
        providerName: 'kodik',
        sourceType: 'hls',
        title: 'Матрица',
        quality: '1080p',
        playUrl: 'https://wrong.example/film.m3u8',
      );
      const torrent = StreamOption(
        sourceId: 'youtube:abcdefghijk',
        providerName: 'YouTube',
        sourceType: 'torrent',
        title: 'Трейлер',
        quality: '1080p',
        playUrl: '',
        magnetUri:
            'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      );
      const trailer = StreamOption(
        sourceId: 'youtube:abcdefghijk:hls',
        providerName: 'YouTube',
        sourceType: 'hls',
        title: 'Трейлер',
        quality: '1080p',
        playUrl: 'https://rr1.googlevideo.example/videoplayback',
        headers: {'Referer': 'https://www.youtube.com/'},
      );
      expect(
        pickHeroTrailerOption(const <StreamOption>[wrongProvider, torrent]),
        isNull,
      );
      expect(
        pickHeroTrailerOption(const <StreamOption>[
          wrongProvider,
          torrent,
          trailer,
        ])?.playUrl,
        'https://rr1.googlevideo.example/videoplayback',
      );
    });
  });

  group('resolveCatalogHeroTrailer', () {
    test(
      'requests TMDb trailer from YouTube via Hub and returns stream',
      () async {
        final resolveBodies = <Map<String, dynamic>>[];
        final videoRequested = <String>[];
        final client = _mockHub(
          shelves: const <Map<String, dynamic>>[],
          videos: const <Map<String, dynamic>>[
            {
              'key': 'featureKey1',
              'site': 'YouTube',
              'type': 'Featurette',
              'name': 'Featurette',
            },
            {
              'key': 'vimeoKey1234',
              'site': 'Vimeo',
              'type': 'Trailer',
              'name': 'Vimeo trailer',
            },
            {
              'key': 'teaserKey01',
              'site': 'YouTube',
              'type': 'Teaser',
              'name': 'Teaser',
            },
            {
              'key': 'trailerKey1',
              'site': 'YouTube',
              'type': 'Official Trailer',
              'name': 'Main trailer',
            },
          ],
          streams: const <Map<String, dynamic>>[
            {
              'source_id': 'kodik:1',
              'provider_name': 'kodik',
              'source_type': 'hls',
              'title': 'Матрица',
              'quality': '1080p',
              'play_url': 'https://wrong.example/matrix.m3u8',
            },
            {
              'source_id': 'youtube:trailerKey1:hls',
              'provider_name': 'YouTube',
              'source_type': 'hls',
              'title': 'Официальный трейлер',
              'quality': '1080p',
              'play_url':
                  'https://rr1.googlevideo.example/videoplayback?itag=140',
              'headers': {
                'Referer': 'https://www.youtube.com/',
                'User-Agent': 'visionOS',
              },
            },
          ],
          onRequest: (request) {
            if (request.url.path == '/api/v1/catalog/videos') {
              videoRequested.add(request.url.queryParameters['media_id'] ?? '');
            }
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

        final result = await resolveCatalogHeroTrailer(
          catalog: catalog,
          settings: hub.settings,
          card: _card,
        );

        expect(videoRequested, <String>['tmdb:603']);
        expect(resolveBodies, hasLength(1));
        expect(resolveBodies.single['media_id'], 'youtube:trailerKey1');
        expect(
          resolveBodies.single['source_url'],
          'https://www.youtube.com/watch?v=trailerKey1',
        );
        expect(resolveBodies.single['category'], 'movies');
        expect(resolveBodies.single['profile_type'], 'standard');
        expect(result, isNotNull);
        expect(
          result!.url,
          'https://rr1.googlevideo.example/videoplayback?itag=140',
        );
        expect(result.headers['Referer'], 'https://www.youtube.com/');
        expect(result.headers['User-Agent'], 'visionOS');
        expect(result.title, contains('трейлер'));
      },
    );

    test('returns null when no YouTube option is resolved', () async {
      final client = _mockHub(
        shelves: const <Map<String, dynamic>>[],
        videos: const <Map<String, dynamic>>[
          {
            'key': 'trailerKey1',
            'site': 'YouTube',
            'type': 'Trailer',
            'name': 'Main trailer',
          },
        ],
        streams: const <Map<String, dynamic>>[
          {
            'source_id': 'kodik:1',
            'provider_name': 'kodik',
            'source_type': 'hls',
            'title': 'Матрица',
            'quality': '1080p',
            'play_url': 'https://wrong.example/matrix.m3u8',
          },
        ],
      );
      final (hub, catalog) = await _makeControllers(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });

      final result = await resolveCatalogHeroTrailer(
        catalog: catalog,
        settings: hub.settings,
        card: _card,
      );
      expect(result, isNull);
    });

    test('never resolves trailers for the Kids profile', () async {
      final requested = <String>[];
      final client = _mockHub(
        shelves: const <Map<String, dynamic>>[],
        onRequest: (request) => requested.add(request.url.path),
      );
      final (hub, catalog) = await _makeControllers(
        client,
        profileType: 'kids',
      );
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });

      final result = await resolveCatalogHeroTrailer(
        catalog: catalog,
        settings: hub.settings,
        card: _card,
      );
      expect(result, isNull);
      expect(requested, isNot(contains('/api/v1/catalog/videos')));
      expect(requested, isNot(contains('/api/v1/streams/resolve')));
    });
  });

  group('HeroTrailerController', () {
    test('opens muted, loops on completion and closes on dispose', () async {
      final backends = <FakeBackend>[];
      final resolved = <String>[];
      final controller = HeroTrailerController(
        resolveTrailer: (card) async {
          resolved.add(card.id);
          return const HeroTrailerData(
            url: 'https://trailer.example/matrix.mp4',
            headers: {'Referer': 'https://youtube.example/'},
          );
        },
        createBackend: () {
          final backend = FakeBackend();
          backends.add(backend);
          return backend;
        },
      );

      await controller.selectCard(_card);
      expect(resolved, <String>['tmdb:603']);
      expect(backends, hasLength(1));
      final backend = backends.single;
      expect(backend.volumes, <double>[0]);
      expect(backend.openedUrls, <String>[
        'https://trailer.example/matrix.mp4',
      ]);
      expect(backend.openedHeaders.single, {
        'Referer': 'https://youtube.example/',
      });
      expect(backend.openedAutoPlay.single, isTrue);
      expect(controller.hasActiveTrailerFor('tmdb:603'), isTrue);
      expect(controller.activeCardId, 'tmdb:603');

      // Reaching the end restarts from zero and keeps playing.
      backend.emit(
        completed: true,
        position: const Duration(seconds: 120),
        duration: const Duration(seconds: 120),
      );
      await Future<void>.delayed(Duration.zero);
      expect(backend.seekPositions, <Duration>[Duration.zero]);
      expect(backend.playCalls, 1);

      // A still-completed snapshot does not trigger an endless restart loop.
      backend.emit(playing: true);
      await Future<void>.delayed(Duration.zero);
      expect(backend.seekPositions, hasLength(1));

      // A fresh completion after playback resumed restarts again.
      backend.emit(
        completed: false,
        position: const Duration(seconds: 10),
        duration: const Duration(seconds: 120),
      );
      backend.emit(
        completed: true,
        position: const Duration(seconds: 120),
        duration: const Duration(seconds: 120),
      );
      await Future<void>.delayed(Duration.zero);
      expect(backend.seekPositions, hasLength(2));
      expect(backend.playCalls, 2);

      // Selecting the same card is a no-op (no new resolve or backend).
      await controller.selectCard(_card);
      expect(resolved, hasLength(1));
      expect(backends, hasLength(1));

      // Disposing stops playback.
      controller.dispose();
      expect(backend.closed, isTrue);
    });

    test('pauses and resumes the active backend', () async {
      final backend = FakeBackend();
      final controller = HeroTrailerController(
        resolveTrailer: (_) async =>
            const HeroTrailerData(url: 'https://trailer.example/a.mp4'),
        createBackend: () => backend,
      );
      addTearDown(controller.dispose);
      await controller.selectCard(_card);
      await controller.pause();
      expect(backend.pauseCalls, 1);
      await controller.resume();
      expect(backend.playCalls, 1);
    });

    test('drops a failing backend and falls back to the poster', () async {
      final backend = FakeBackend();
      final controller = HeroTrailerController(
        resolveTrailer: (_) async =>
            const HeroTrailerData(url: 'https://trailer.example/a.mp4'),
        createBackend: () => backend,
      );
      addTearDown(controller.dispose);
      await controller.selectCard(_card);
      expect(controller.hasActiveTrailerFor('tmdb:603'), isTrue);

      backend.emit(error: 'decoder failed');
      await Future<void>.delayed(Duration.zero);
      expect(backend.closed, isTrue);
      expect(controller.activeCardId, isNull);
      expect(controller.hasActiveTrailerFor('tmdb:603'), isFalse);
    });

    test('silently ignores resolver and backend open failures', () async {
      final resolverFailure = HeroTrailerController(
        resolveTrailer: (_) async => throw StateError('hub down'),
        createBackend: FakeBackend.new,
      );
      addTearDown(resolverFailure.dispose);
      await resolverFailure.selectCard(_card);
      expect(resolverFailure.activeCardId, isNull);

      final failingBackend = FakeBackend()..failNextOpen = true;
      final openFailure = HeroTrailerController(
        resolveTrailer: (_) async =>
            const HeroTrailerData(url: 'https://trailer.example/a.mp4'),
        createBackend: () => failingBackend,
      );
      addTearDown(openFailure.dispose);
      await openFailure.selectCard(_card);
      expect(openFailure.activeCardId, isNull);
      expect(failingBackend.closed, isTrue);
    });
  });

  group('SpotlightHero trailer', () {
    testWidgets('TV profile never resolves or starts a trailer', (
      tester,
    ) async {
      final resolved = <String>[];
      var backends = 0;
      final controller = HeroTrailerController(
        resolveTrailer: (card) async {
          resolved.add(card.id);
          return const HeroTrailerData(url: 'https://trailer.example/a.mp4');
        },
        createBackend: () {
          backends++;
          return FakeBackend();
        },
      );
      addTearDown(controller.dispose);
      await _pumpHero(
        tester,
        SpotlightHero(
          slides: const <MediaCard>[
            MediaCard(
              id: 'tmdb:1',
              mediaType: 'movie',
              category: 'movies',
              title: 'Первый слайд',
              backdropUrl: 'https://invalid.example/backdrop-1.jpg',
            ),
          ],
          index: 0,
          onIndexChanged: (_) {},
          onPlay: (_) async {},
          onDetails: (_) async {},
          tvOptimized: true,
          autoAdvanceEnabled: false,
          trailer: controller,
        ),
      );
      await tester.pumpAndSettle();
      expect(resolved, isEmpty);
      expect(backends, 0);
      expect(find.byKey(const ValueKey('hero-trailer-surface')), findsNothing);
      expect(find.text('Первый слайд'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await _unmount(tester);
    });

    testWidgets('does not start when the preference is off', (tester) async {
      final requested = <String>[];
      final resolved = <String>[];
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:100', 'Главный фильм')],
          },
        ],
        onRequest: (request) => requested.add(request.url.path),
      );
      final (hub, catalog) = await _makeControllers(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      var backends = 0;
      await _pumpHome(
        tester,
        HomeScreen(
          onOpenSettings: () {},
          catalogController: catalog,
          localizationController: hub,
          playbackPreferencesStore: MemoryPlaybackPreferencesStore(
            const PlaybackPreferences(heroTrailerEnabled: false),
          ),
          heroTrailerResolver: (card) async {
            resolved.add(card.id);
            return const HeroTrailerData(
              url: 'https://trailer.example/yts-100.mp4',
            );
          },
          heroTrailerBackendFactory: () {
            backends++;
            return FakeBackend();
          },
        ),
      );
      await tester.pumpAndSettle();

      expect(find.byKey(const ValueKey('hero-banner')), findsOneWidget);
      expect(resolved, isEmpty);
      expect(backends, 0);
      expect(requested, isNot(contains('/api/v1/catalog/videos')));
      expect(find.byKey(const ValueKey('hero-trailer-surface')), findsNothing);
      await _unmount(tester);
    });

    testWidgets('TV build ignores an enabled preference and never resolves', (
      tester,
    ) async {
      final requested = <String>[];
      final resolved = <String>[];
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:100', 'Главный фильм')],
          },
        ],
        onRequest: (request) => requested.add(request.url.path),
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
          isTvOverride: true,
          heroTrailerEnabled: true,
          heroTrailerResolver: (card) async {
            resolved.add(card.id);
            return const HeroTrailerData(
              url: 'https://trailer.example/yts-100.mp4',
            );
          },
          heroTrailerBackendFactory: FakeBackend.new,
        ),
      );
      await tester.pumpAndSettle();

      expect(find.byKey(const ValueKey('hero-banner')), findsOneWidget);
      expect(resolved, isEmpty);
      expect(requested, isNot(contains('/api/v1/catalog/videos')));
      expect(find.byKey(const ValueKey('hero-trailer-surface')), findsNothing);
      await _unmount(tester);
    });

    testWidgets(
      'desktop preference on resolves the hero card and plays muted video',
      (tester) async {
        final resolved = <String>[];
        final backends = <FakeBackend>[];
        final client = _mockHub(
          shelves: [
            {
              'id': 'trending',
              'title': 'Тренды недели',
              'items': [_cardJson('yts:100', 'Главный фильм')],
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
            playbackPreferencesStore: MemoryPlaybackPreferencesStore(
              const PlaybackPreferences(heroTrailerEnabled: true),
            ),
            heroTrailerResolver: (card) async {
              resolved.add(card.id);
              return const HeroTrailerData(
                url: 'https://trailer.example/yts-100.mp4',
                headers: {'Referer': 'https://youtube.example/'},
                title: 'Трейлер',
              );
            },
            heroTrailerBackendFactory: () {
              final backend = FakeBackend();
              backends.add(backend);
              return backend;
            },
          ),
        );
        await tester.pumpAndSettle();

        expect(resolved, <String>['yts:100']);
        expect(backends, hasLength(1));
        final backend = backends.single;
        expect(backend.volumes, <double>[0]);
        expect(backend.openedUrls, <String>[
          'https://trailer.example/yts-100.mp4',
        ]);
        expect(backend.openedHeaders.single, {
          'Referer': 'https://youtube.example/',
        });
        expect(backend.openedAutoPlay.single, isTrue);
        expect(backend.snapshot.volume, 0);
        expect(
          find.descendant(
            of: find.byType(SpotlightHero),
            matching: find.byKey(const ValueKey('hero-trailer-surface')),
          ),
          findsOneWidget,
        );
        // The poster backdrop stays beneath the trailer surface.
        expect(
          find.byKey(const ValueKey('spotlight-slide-yts:100')),
          findsOneWidget,
        );
        expect(tester.takeException(), isNull);
        await _unmount(tester);
        expect(backend.closed, isTrue);
      },
    );

    testWidgets('resolver failure and empty trailer keep the poster', (
      tester,
    ) async {
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:100', 'Главный фильм')],
          },
        ],
      );
      final (hub, catalog) = await _makeControllers(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });

      Future<void> pumpWith(HeroTrailerResolver resolver) async {
        await _unmount(tester);
        await _pumpHome(
          tester,
          HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: hub,
            heroTrailerEnabled: true,
            heroTrailerResolver: resolver,
            heroTrailerBackendFactory: () {
              fail('backend must not be created without trailer data');
            },
          ),
        );
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull);
        expect(
          find.byKey(const ValueKey('hero-trailer-surface')),
          findsNothing,
        );
        expect(
          find.byKey(const ValueKey('spotlight-slide-yts:100')),
          findsOneWidget,
        );
        expect(
          find.descendant(
            of: find.byType(SpotlightHero),
            matching: find.text('Главный фильм'),
          ),
          findsOneWidget,
        );
      }

      await pumpWith((_) async => throw StateError('hub failed'));
      await pumpWith((_) async => null);
      await _unmount(tester);
    });

    testWidgets('slide change closes the old trailer and starts the new one', (
      tester,
    ) async {
      final resolved = <String>[];
      final backends = <FakeBackend>[];
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [
              _cardJson('yts:1', 'Первый фильм'),
              _cardJson('yts:2', 'Второй фильм'),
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
          heroTrailerEnabled: true,
          heroTrailerResolver: (card) async {
            resolved.add(card.id);
            return HeroTrailerData(
              url: 'https://trailer.example/${card.id}.mp4',
            );
          },
          heroTrailerBackendFactory: () {
            final backend = FakeBackend();
            backends.add(backend);
            return backend;
          },
        ),
      );
      await tester.pumpAndSettle();

      expect(resolved, <String>['yts:1']);
      expect(backends, hasLength(1));
      expect(backends.first.openedUrls, <String>[
        'https://trailer.example/yts:1.mp4',
      ]);

      await tester.tap(find.byKey(const ValueKey('spotlight-next')));
      await tester.pumpAndSettle();

      expect(resolved, <String>['yts:1', 'yts:2']);
      expect(backends, hasLength(2));
      expect(backends[0].closed, isTrue);
      expect(backends[1].closed, isFalse);
      expect(backends[1].volumes, <double>[0]);
      expect(backends[1].openedUrls, <String>[
        'https://trailer.example/yts:2.mp4',
      ]);
      expect(
        find.byKey(const ValueKey('hero-trailer-surface')),
        findsOneWidget,
      );
      await _unmount(tester);
      expect(backends[1].closed, isTrue);
    });

    testWidgets('turning the preference off on a rebuild stops the trailer', (
      tester,
    ) async {
      final store = MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(heroTrailerEnabled: true),
      );
      final backends = <FakeBackend>[];
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:100', 'Главный фильм')],
          },
        ],
      );
      final (hub, catalog) = await _makeControllers(client);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });
      _setView(tester);
      late StateSetter setHostState;
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: StatefulBuilder(
              builder: (context, setState) {
                setHostState = setState;
                return HomeScreen(
                  onOpenSettings: () {},
                  catalogController: catalog,
                  localizationController: hub,
                  playbackPreferencesStore: store,
                  heroTrailerResolver: (_) async => const HeroTrailerData(
                    url: 'https://trailer.example/yts-100.mp4',
                  ),
                  heroTrailerBackendFactory: () {
                    final backend = FakeBackend();
                    backends.add(backend);
                    return backend;
                  },
                );
              },
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(backends, hasLength(1));
      expect(
        find.byKey(const ValueKey('hero-trailer-surface')),
        findsOneWidget,
      );

      store.value = const PlaybackPreferences(heroTrailerEnabled: false);
      setHostState(() {});
      await tester.pumpAndSettle();
      expect(backends.single.closed, isTrue);
      expect(find.byKey(const ValueKey('hero-trailer-surface')), findsNothing);
      expect(
        find.byKey(const ValueKey('spotlight-slide-yts:100')),
        findsOneWidget,
      );
      await _unmount(tester);
    });

    testWidgets('app lifecycle pauses and resumes the trailer', (tester) async {
      final backend = FakeBackend();
      final client = _mockHub(
        shelves: [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [_cardJson('yts:100', 'Главный фильм')],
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
          playbackPreferencesStore: MemoryPlaybackPreferencesStore(
            const PlaybackPreferences(heroTrailerEnabled: true),
          ),
          heroTrailerResolver: (_) async =>
              const HeroTrailerData(url: 'https://trailer.example/a.mp4'),
          heroTrailerBackendFactory: () => backend,
        ),
      );
      await tester.pumpAndSettle();
      expect(backend.openedUrls, hasLength(1));

      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      await tester.pump();
      expect(backend.pauseCalls, 1);

      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      expect(backend.playCalls, 1);
      await _unmount(tester);
    });
  });
}
