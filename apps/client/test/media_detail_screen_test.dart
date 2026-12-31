import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/downloads/download_manager.dart';
import 'package:omnicinema/features/downloads/download_storage.dart';
import 'package:omnicinema/features/downloads/smart_downloads.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/player/player_opener.dart';
import 'package:omnicinema/features/player/player_screen.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/ui/media_detail_screen.dart';
import 'package:omnicinema/ui/theme.dart';

import 'support/player_fakes.dart';

const HubSettings _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

http.Response _json(Object? body, {int status = 200}) => http.Response(
  jsonEncode(body),
  status,
  headers: const <String, String>{
    'content-type': 'application/json; charset=utf-8',
  },
);

Map<String, dynamic> _streamJson({
  required String id,
  String provider = 'kodik',
  String sourceType = 'hls',
  String title = 'Поток 1080p',
  String quality = '1080p',
  String? playUrl,
  String? magnet,
  int? seeders,
  String? voiceStudio,
  bool hasRuSubs = false,
  int sizeBytes = 0,
}) {
  final isTorrent = sourceType == 'torrent';
  return <String, dynamic>{
    'source_id': id,
    'provider_name': provider,
    'source_type': sourceType,
    'title': title,
    'quality': quality,
    'play_url':
        playUrl ??
        (isTorrent ? (magnet ?? '') : 'https://cdn.example/film.m3u8'),
    if (sizeBytes > 0) 'size_bytes': sizeBytes,
    'seeders': ?seeders,
    'voice_studio': ?voiceStudio,
    'has_ru_subs': hasRuSubs,
    'magnet_uri': ?magnet,
  };
}

Map<String, dynamic> _episodeJson(
  int season,
  int number, {
  String? name,
  String overview = '',
  String airDate = '',
  int runtime = 0,
  double rating = 0,
}) {
  return <String, dynamic>{
    'season_number': season,
    'episode_number': number,
    'name': name ?? 'Серия $number',
    'overview': overview,
    'air_date': airDate,
    'runtime': runtime,
    'rating': rating,
  };
}

Map<String, dynamic> _cardJson(
  String id,
  String title, {
  String type = 'movie',
  String category = 'movies',
  int year = 2024,
}) {
  return <String, dynamic>{
    'id': id,
    'media_type': type,
    'category': category,
    'title': title,
    'year': year,
  };
}

class _HubMock {
  _HubMock({List<Map<String, dynamic>>? streams})
    : streams = streams ?? <Map<String, dynamic>>[_streamJson(id: 'kodik:1')];

  List<Map<String, dynamic>> streams;
  List<Map<String, dynamic>> Function(Map<String, dynamic> body)?
  resolveBuilder;
  bool failResolve = false;
  String resolveError = 'Источники недоступны';
  final List<Map<String, dynamic>> resolveBodies = <Map<String, dynamic>>[];
  int resolveCalls = 0;

  List<Map<String, dynamic>> seasons = const <Map<String, dynamic>>[];
  Map<int, List<Map<String, dynamic>>> episodesBySeason =
      const <int, List<Map<String, dynamic>>>{};
  bool failSeasons = false;
  final List<String?> seasonRequests = <String?>[];

  List<Map<String, dynamic>> videos = const <Map<String, dynamic>>[];
  int videoRequests = 0;

  List<Map<String, dynamic>> similar = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> Function(String excludeId)? similarBuilder;

  final List<Map<String, dynamic>> translateRequests = <Map<String, dynamic>>[];
  String Function(String content)? translateHandler;
  bool failTranslateOnce = false;

  late final http.Client client = MockClient(_handle);

  Future<http.Response> _handle(http.Request request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return _json(<String, dynamic>{
        'enabled': true,
        'target_language': 'ru',
        'default_voice': 'ru-irinia-medium',
        'voices': <String>['ru-irinia-medium'],
        'modes': <String>['subtitles', 'voice', 'both'],
        'max_cues': 3000,
        'max_subtitle_bytes': 1048576,
      });
    }
    if (path == '/api/v1/health') {
      return _json(<String, dynamic>{
        'providers': <Map<String, dynamic>>[
          <String, dynamic>{'name': 'torrserver', 'status': 'ok'},
        ],
      });
    }
    if (path == '/api/v1/streams/resolve') {
      resolveCalls++;
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      resolveBodies.add(body);
      if (failResolve) {
        return _json(<String, dynamic>{'error': resolveError}, status: 503);
      }
      final builder = resolveBuilder;
      if (builder != null) return _json(builder(body));
      return _json(streams);
    }
    if (path == '/api/v1/catalog/seasons') {
      final seasonParam = request.url.queryParameters['season'];
      seasonRequests.add(seasonParam);
      if (failSeasons) {
        return _json(<String, dynamic>{
          'error': 'Сезоны недоступны',
        }, status: 503);
      }
      final mediaId = request.url.queryParameters['media_id'] ?? '';
      if (seasonParam == null) {
        return _json(<String, dynamic>{
          'media_id': mediaId,
          'source': 'tmdb',
          'seasons': seasons,
        });
      }
      final number = int.tryParse(seasonParam) ?? 0;
      final episodes =
          episodesBySeason[number] ?? const <Map<String, dynamic>>[];
      return _json(<String, dynamic>{
        'media_id': mediaId,
        'source': 'tmdb',
        'seasons': <Map<String, dynamic>>[
          <String, dynamic>{
            'season_number': number,
            'name': 'Сезон $number',
            'episode_count': episodes.length,
            'episodes': episodes,
          },
        ],
      });
    }
    if (path == '/api/v1/catalog/videos') {
      videoRequests++;
      return _json(<String, dynamic>{
        'media_id': request.url.queryParameters['media_id'] ?? '',
        'videos': videos,
      });
    }
    if (path == '/api/v1/catalog/similar') {
      final exclude = request.url.queryParameters['exclude_id'] ?? '';
      final builder = similarBuilder;
      return _json(<String, dynamic>{
        'items': builder != null ? builder(exclude) : similar,
      });
    }
    if (path == '/api/v1/subtitles/translate') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      translateRequests.add(body);
      if (failTranslateOnce) {
        failTranslateOnce = false;
        return _json(<String, dynamic>{
          'error': 'переводчик недоступен',
        }, status: 503);
      }
      final content = body['content'] as String? ?? '';
      final handler = translateHandler;
      return _json(<String, dynamic>{
        'format': 'text',
        'content': handler != null ? handler(content) : content,
      });
    }
    if (path == '/api/v1/intro/markers') {
      return _json(<String, dynamic>{
        'enabled': false,
        'intro': <Object?>[],
        'credits': <Object?>[],
      });
    }
    if (path == '/api/v1/torrents/stop') {
      return _json(<String, dynamic>{'stopped': true});
    }
    return _json(<String, dynamic>{'error': 'нет маршрута'}, status: 404);
  }
}

class _Env {
  _Env({
    required this.db,
    required this.repo,
    required this.hub,
    required this.catalog,
    required this.mock,
  });

  final AppDatabase db;
  final LibraryRepository repo;
  final LocalizationController hub;
  final CatalogController catalog;
  final _HubMock mock;
}

Future<_Env> _createEnv({
  _HubMock? mock,
  String profileType = 'standard',
}) async {
  final server = mock ?? _HubMock();
  final db = openMemoryDatabase();
  final repo = LibraryRepository(db);
  final hub = LocalizationController(
    api: LocalizationApi(client: server.client),
    store: MemoryHubSettingsStore(_settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: server.client),
    hub: hub,
    initialProfileType: profileType,
  );
  return _Env(db: db, repo: repo, hub: hub, catalog: catalog, mock: server);
}

void _cleanup(WidgetTester tester, _Env env, {DownloadManager? downloads}) {
  addTearDown(env.db.close);
  if (downloads != null) addTearDown(downloads.dispose);
  addTearDown(() {
    env.catalog.dispose();
    env.hub.dispose();
  });
  addTearDown(() async {
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });
}

Finder _key(String value) => find.byKey(ValueKey<String>(value));

Future<void> _reveal(WidgetTester tester, Finder finder) async {
  await Scrollable.ensureVisible(tester.element(finder), alignment: 0.3);
  await tester.pumpAndSettle();
}

/// Lets the current SnackBar dismiss so the next one is shown immediately.
Future<void> _dismissSnackBars(WidgetTester tester) async {
  await tester.pump(const Duration(seconds: 5));
  await tester.pumpAndSettle();
}

Future<void> _pumpDetail(
  WidgetTester tester,
  _Env env, {
  required MediaCard card,
  PlayerOpener? playerOpener,
  DownloadManager? downloads,
  bool useLocalization = true,
  SmartDownloadService? smartDownloads,
  TranslationPreferencesStore? translationPreferences,
  int season = 0,
  int episode = 0,
  Size size = const Size(1280, 900),
  ThemeData? theme,
}) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = size;
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? OmniTheme.dark(),
      home: MediaDetailScreen(
        card: card,
        catalog: env.catalog,
        library: env.repo,
        localization: useLocalization ? env.hub : null,
        downloads: downloads,
        playerOpener: playerOpener,
        smartDownloads: smartDownloads,
        translationPreferences: translationPreferences,
        initialSeason: season,
        initialEpisode: episode,
      ),
    ),
  );
  await tester.pumpAndSettle();
}

PlayerOpener _fakePlayerOpener(
  _Env env,
  List<FakeBackend> backends,
  List<PlayerController?> controllers,
) {
  return PlayerOpener(
    catalog: env.catalog,
    localization: env.hub,
    library: env.repo,
    onMessage: (_) {},
    controllerFactory: () {
      final backend = FakeBackend();
      backends.add(backend);
      final controller = PlayerController(
        api: OmniHubClient(client: env.mock.client),
        localizationApi: LocalizationApi(client: env.mock.client),
        hub: env.hub,
        library: env.repo,
        playbackPreferences: MemoryPlaybackPreferencesStore(),
        backendFactory: () => backend,
        voiceBackendFactory: () => FakeBackend(),
      );
      controllers.add(controller);
      return controller;
    },
  );
}

class _MemoryDownloadStorage implements DownloadStorage {
  final Map<String, List<int>> files = <String, List<int>>{};

  @override
  bool get supported => true;

  @override
  bool get allowsCustomDirectory => false;

  @override
  Future<String> defaultDirectory(String profileType) async =>
      '/memory/$profileType';

  @override
  Future<bool> fileExists(String path) async => files.containsKey(path);

  @override
  Future<int> fileLength(String path) async => files[path]?.length ?? 0;

  @override
  Future<void> deleteFile(String path) async {
    files.remove(path);
  }

  @override
  Future<void> rename(String from, String to) async {
    final data = files.remove(from);
    if (data != null) files[to] = data;
  }

  @override
  Future<void> createDirectory(String dirPath) async {}

  @override
  Future<DownloadSink> openWrite(String path, {bool append = false}) async {
    if (!append) files[path] = <int>[];
    files.putIfAbsent(path, () => <int>[]);
    return _MemoryDownloadSink(this, path);
  }
}

class _MemoryDownloadSink implements DownloadSink {
  _MemoryDownloadSink(this.storage, this.path);

  final _MemoryDownloadStorage storage;
  final String path;
  bool _closed = false;

  @override
  void add(List<int> chunk) {
    if (_closed) return;
    storage.files[path]?.addAll(chunk);
  }

  @override
  Future<void> close() async {
    _closed = true;
  }

  @override
  Future<void> abort() async {
    _closed = true;
    storage.files.remove(path);
  }
}

DownloadManager _memoryDownloads(_Env env, _MemoryDownloadStorage storage) {
  final fileClient = MockClient((request) async {
    return http.Response.bytes(
      List<int>.filled(32, 7),
      200,
      headers: const <String, String>{
        'content-length': '32',
        'accept-ranges': 'bytes',
      },
    );
  });
  return DownloadManager(
    library: env.repo,
    client: fileClient,
    storage: storage,
    checkTvVariant: false,
  );
}

Future<void> _pumpAsync(WidgetTester tester, {int times = 4}) async {
  for (var i = 0; i < times; i++) {
    await tester.pump(const Duration(milliseconds: 50));
  }
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  testWidgets('renders title, meta, genres, overview and source label', (
    tester,
  ) async {
    final env = await _createEnv();
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'youtube:abc123',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
      originalTitle: 'The Matrix',
      year: 1999,
      ratingTmdb: 8.7,
      ratingKp: 8.5,
      ageRating: '16+',
      genres: <String>['Фантастика', 'Боевик'],
      overview: 'Хакер узнаёт правду о реальности и выбирает между мирами.',
    );
    await _pumpDetail(tester, env, card: card);

    expect(tester.widget<Text>(_key('card-title-text')).data, 'Матрица');
    expect(
      tester.widget<Text>(_key('card-overview-text')).data,
      contains('Хакер узнаёт правду'),
    );
    expect(find.text('The Matrix'), findsOneWidget);
    expect(find.text('Фантастика'), findsOneWidget);
    expect(find.text('Боевик'), findsOneWidget);
    expect(find.text('1999'), findsOneWidget);
    expect(find.text('16+'), findsWidgets);
    expect(find.text('★ TMDB 8.7'), findsOneWidget);
    expect(find.text('★ KP 8.5'), findsOneWidget);
    expect(find.text('Фильм'), findsOneWidget);
    expect(
      tester.widget<Text>(_key('card-source-label')).data,
      'Источник: YouTube',
    );
    expect(_key('detail-play-button'), findsOneWidget);
    expect(find.text('Поток 1080p'), findsOneWidget);
    expect(_key('detail-overview-toggle'), findsNothing);
    expect(_key('detail-ru-localization-button'), findsOneWidget);
    // The resolved stream has neither RU voice nor RU subtitles.
    expect(_key('detail-ru-hint'), findsOneWidget);

    final body = env.mock.resolveBodies.first;
    expect(body['media_id'], 'youtube:abc123');
    expect(body['profile_type'], 'standard');
    expect(body.containsKey('season'), isFalse);
    expect(body.containsKey('episode'), isFalse);
  });

  testWidgets('long overview expands and collapses via toggle', (tester) async {
    final env = await _createEnv();
    _cleanup(tester, env);
    final longOverview = List<String>.filled(
      24,
      'Длинное описание фильма с подробностями сюжета и персонажей.',
    ).join(' ');
    final card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
      overview: longOverview,
    );
    await _pumpDetail(tester, env, card: card);

    final toggle = _key('detail-overview-toggle');
    expect(toggle, findsOneWidget);
    expect(
      find.descendant(of: toggle, matching: find.text('Читать полностью')),
      findsOneWidget,
    );
    expect(tester.widget<Text>(_key('card-overview-text')).maxLines, 4);

    await _reveal(tester, toggle);
    await tester.tap(toggle);
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: toggle, matching: find.text('Свернуть')),
      findsOneWidget,
    );
    expect(tester.widget<Text>(_key('card-overview-text')).maxLines, isNull);

    await tester.tap(toggle);
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: toggle, matching: find.text('Читать полностью')),
      findsOneWidget,
    );
    expect(tester.widget<Text>(_key('card-overview-text')).maxLines, 4);
  });

  testWidgets('loads seasons and resolves selected season/episode', (
    tester,
  ) async {
    final mock = _HubMock()
      ..seasons = <Map<String, dynamic>>[
        <String, dynamic>{
          'season_number': 1,
          'name': 'Сезон 1',
          'episode_count': 2,
          'episodes': <Object?>[],
        },
        <String, dynamic>{
          'season_number': 2,
          'name': 'Сезон 2',
          'episode_count': 3,
          'episodes': <Object?>[],
        },
        <String, dynamic>{
          'season_number': 3,
          'name': 'Сезон 3',
          'episode_count': 0,
          'episodes': <Object?>[],
        },
      ]
      ..episodesBySeason = <int, List<Map<String, dynamic>>>{
        1: <Map<String, dynamic>>[
          _episodeJson(1, 1, name: 'Пилот', airDate: '2022-08-21'),
          _episodeJson(1, 2, name: 'Второй'),
        ],
        2: <Map<String, dynamic>>[
          _episodeJson(2, 1, name: 'Новая эра'),
          _episodeJson(2, 2, name: 'Перелом', rating: 8.4),
          _episodeJson(2, 3, name: 'Финал', overview: 'Решающая серия.'),
        ],
        3: <Map<String, dynamic>>[],
      };
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:94997',
      mediaType: 'series',
      category: 'series',
      title: 'Дом Дракона',
      year: 2022,
    );
    await _pumpDetail(tester, env, card: card, season: 2, episode: 3);

    expect(env.mock.resolveBodies.first['season'], 2);
    expect(env.mock.resolveBodies.first['episode'], 3);
    expect(_key('detail-season-1'), findsOneWidget);
    expect(_key('detail-season-2'), findsOneWidget);
    expect(_key('detail-season-3'), findsOneWidget);
    expect(_key('detail-episode-2-1'), findsOneWidget);
    expect(_key('detail-episode-2-2'), findsOneWidget);
    expect(_key('detail-episode-2-3'), findsOneWidget);
    expect(_key('detail-episode-1-1'), findsNothing);
    expect(env.mock.seasonRequests, contains(null));
    expect(env.mock.seasonRequests, contains('2'));

    await _reveal(tester, _key('detail-episode-2-1'));
    await tester.tap(_key('detail-episode-2-1'));
    await tester.pumpAndSettle();
    expect(env.mock.resolveBodies.last['season'], 2);
    expect(env.mock.resolveBodies.last['episode'], 1);
    expect(env.catalog.selectedSeason, 2);
    expect(env.catalog.selectedEpisode, 1);

    await _reveal(tester, _key('detail-season-1'));
    await tester.tap(_key('detail-season-1'));
    await tester.pumpAndSettle();
    expect(_key('detail-episode-1-1'), findsOneWidget);
    expect(_key('detail-episode-1-2'), findsOneWidget);
    expect(_key('detail-episode-2-1'), findsNothing);
    expect(env.mock.resolveBodies.last['season'], 1);
    expect(env.mock.resolveBodies.last['episode'], 1);

    await _reveal(tester, _key('detail-episode-1-2'));
    await tester.tap(_key('detail-episode-1-2'));
    await tester.pumpAndSettle();
    expect(env.mock.resolveBodies.last['season'], 1);
    expect(env.mock.resolveBodies.last['episode'], 2);
    expect(env.catalog.selectedEpisode, 2);

    await _reveal(tester, _key('detail-season-3'));
    await tester.tap(_key('detail-season-3'));
    await tester.pumpAndSettle();
    expect(find.text('Серии не найдены'), findsOneWidget);
    expect(env.mock.resolveBodies.last['season'], 3);
    expect(env.mock.resolveBodies.last['episode'], 1);
  });

  testWidgets('episodes error shows retry and recovers', (tester) async {
    final mock = _HubMock()
      ..failSeasons = true
      ..seasons = <Map<String, dynamic>>[
        <String, dynamic>{
          'season_number': 1,
          'name': 'Сезон 1',
          'episode_count': 1,
          'episodes': <Object?>[],
        },
      ]
      ..episodesBySeason = <int, List<Map<String, dynamic>>>{
        1: <Map<String, dynamic>>[_episodeJson(1, 1, name: 'Пилот')],
      };
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:94997',
      mediaType: 'series',
      category: 'series',
      title: 'Дом Дракона',
    );
    await _pumpDetail(tester, env, card: card);

    expect(_key('detail-episodes-retry'), findsOneWidget);
    expect(find.textContaining('Сезоны недоступны'), findsWidgets);

    env.mock.failSeasons = false;
    await _reveal(tester, _key('detail-episodes-retry'));
    await tester.tap(_key('detail-episodes-retry'));
    await tester.pumpAndSettle();
    expect(_key('detail-episodes-retry'), findsNothing);
    expect(_key('detail-season-1'), findsOneWidget);
    expect(_key('detail-episode-1-1'), findsOneWidget);
  });

  testWidgets('stream filters narrow torrent, online and RU options', (
    tester,
  ) async {
    final mock = _HubMock(
      streams: <Map<String, dynamic>>[
        _streamJson(
          id: 'kodik:1',
          provider: 'kodik',
          sourceType: 'hls',
          title: 'Поток 1080p RU',
          quality: '1080p',
          playUrl: 'https://cdn.example/film.m3u8',
          hasRuSubs: true,
        ),
        _streamJson(
          id: 'yts:1',
          provider: 'yts',
          sourceType: 'torrent',
          title: 'Торрент 720p',
          quality: '720p',
          magnet:
              'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          seeders: 42,
        ),
        _streamJson(
          id: 'ivi:1',
          provider: 'ivi',
          sourceType: 'mp4',
          title: 'Онлайн 720p',
          quality: '720p',
          playUrl: 'https://cdn.example/ivi720.mp4',
        ),
      ],
    );
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
    );
    await _pumpDetail(tester, env, card: card);

    expect(find.text('Поток 1080p RU'), findsOneWidget);
    expect(find.text('Торрент 720p'), findsOneWidget);
    expect(find.text('Онлайн 720p'), findsOneWidget);
    expect(_key('stream-play-0'), findsOneWidget);
    expect(_key('stream-play-1'), findsOneWidget);
    expect(_key('stream-play-2'), findsOneWidget);

    await _reveal(tester, _key('stream-filter-torrent'));
    await tester.tap(_key('stream-filter-torrent'));
    await tester.pumpAndSettle();
    expect(find.text('Поток 1080p RU'), findsNothing);
    expect(find.text('Торрент 720p'), findsOneWidget);
    expect(find.text('Онлайн 720p'), findsNothing);
    expect(_key('stream-play-1'), findsOneWidget);
    expect(_key('stream-play-0'), findsNothing);
    expect(_key('stream-play-2'), findsNothing);

    await tester.tap(_key('stream-filter-online'));
    await tester.pumpAndSettle();
    expect(find.text('Поток 1080p RU'), findsOneWidget);
    expect(find.text('Торрент 720p'), findsNothing);
    expect(find.text('Онлайн 720p'), findsOneWidget);
    expect(_key('stream-play-0'), findsOneWidget);
    expect(_key('stream-play-2'), findsOneWidget);
    expect(_key('stream-play-1'), findsNothing);

    await tester.tap(_key('stream-filter-ru'));
    await tester.pumpAndSettle();
    expect(find.text('Поток 1080p RU'), findsOneWidget);
    expect(find.text('Онлайн 720p'), findsNothing);
    expect(_key('stream-play-0'), findsOneWidget);

    await tester.tap(_key('stream-filter-all'));
    await tester.pumpAndSettle();
    expect(find.text('Поток 1080p RU'), findsOneWidget);
    expect(find.text('Торрент 720p'), findsOneWidget);
    expect(find.text('Онлайн 720p'), findsOneWidget);
  });

  testWidgets('play opens the fake player and returns to the detail screen', (
    tester,
  ) async {
    final mock = _HubMock(
      streams: <Map<String, dynamic>>[
        _streamJson(
          id: 'kodik:1',
          title: 'Поток 1080p',
          playUrl: 'https://cdn.example/film.m3u8',
          hasRuSubs: true,
        ),
      ],
    );
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    final backends = <FakeBackend>[];
    final controllers = <PlayerController?>[];
    final opener = _fakePlayerOpener(env, backends, controllers);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
    );
    await _pumpDetail(tester, env, card: card, playerOpener: opener);

    await _reveal(tester, _key('detail-play-button'));
    await tester.tap(_key('detail-play-button'));
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsOneWidget);
    expect(backends, hasLength(1));
    expect(backends.first.openedUrls, <String>[
      'https://cdn.example/film.m3u8',
    ]);
    final request = controllers.first!.request!;
    expect(request.initialIndex, 0);
    expect(request.sources, hasLength(1));
    expect(request.season, 0);
    expect(request.episode, 0);
    expect(request.profileType, 'standard');

    Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsNothing);
    expect(_key('card-title-text'), findsOneWidget);
    expect(backends.first.closed, isTrue);

    await _reveal(tester, _key('stream-play-0'));
    await tester.tap(_key('stream-play-0'));
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsOneWidget);
    expect(backends, hasLength(2));
    expect(backends.last.openedUrls, <String>['https://cdn.example/film.m3u8']);
    Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsNothing);
  });

  testWidgets('resume hint shows saved progress and play restores position', (
    tester,
  ) async {
    final mock = _HubMock(
      streams: <Map<String, dynamic>>[
        _streamJson(
          id: 'kodik:1',
          title: 'Поток 1080p',
          playUrl: 'https://cdn.example/film.m3u8',
          hasRuSubs: true,
        ),
      ],
    );
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    await env.repo.saveProgress(
      profileType: 'standard',
      mediaId: 'yts:1',
      title: 'Матрица',
      mediaType: 'movie',
      positionMs: 120000,
      durationMs: 600000,
    );
    final backends = <FakeBackend>[];
    final controllers = <PlayerController?>[];
    final opener = _fakePlayerOpener(env, backends, controllers);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
    );
    await _pumpDetail(tester, env, card: card, playerOpener: opener);

    expect(_key('detail-resume-hint'), findsOneWidget);
    expect(find.text('Вы остановились на 02:00'), findsOneWidget);

    await _reveal(tester, _key('detail-play-button'));
    await tester.tap(_key('detail-play-button'));
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsOneWidget);
    expect(backends.single.openedPositions.single, const Duration(minutes: 2));
    Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsNothing);
  });

  testWidgets('bookmark, watchlist and status toggles persist in library', (
    tester,
  ) async {
    final env = await _createEnv();
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
      year: 1999,
    );
    await _pumpDetail(tester, env, card: card);

    expect(_key('detail-appbar-bookmark'), findsOneWidget);
    expect(_key('detail-appbar-watchlist'), findsOneWidget);
    expect(_key('detail-appbar-status'), findsOneWidget);

    await _reveal(tester, _key('card-bookmark-button'));
    await tester.tap(_key('card-bookmark-button'));
    await tester.pumpAndSettle();
    expect(
      await env.repo.isBookmarked(
        'standard',
        'yts:1',
        listType: LibraryRepository.listFavorite,
      ),
      isTrue,
    );
    expect(find.text('Добавлено в избранное'), findsOneWidget);
    await _dismissSnackBars(tester);

    await tester.tap(_key('card-bookmark-button'));
    await tester.pumpAndSettle();
    expect(
      await env.repo.isBookmarked(
        'standard',
        'yts:1',
        listType: LibraryRepository.listFavorite,
      ),
      isFalse,
    );
    expect(find.text('Удалено из избранного'), findsOneWidget);
    await _dismissSnackBars(tester);

    await _reveal(tester, _key('card-watchlist-button'));
    await tester.tap(_key('card-watchlist-button'));
    await tester.pumpAndSettle();
    final watchlist = await env.repo.listBookmarks(
      'standard',
      listType: LibraryRepository.listWatchlist,
    );
    expect(watchlist.map((bookmark) => bookmark.mediaId), <String>['yts:1']);
    expect(find.text('Добавлено в «Смотреть позже»'), findsOneWidget);
    await _dismissSnackBars(tester);

    await _reveal(tester, _key('card-status-watching'));
    await tester.tap(_key('card-status-watching'));
    await tester.pumpAndSettle();
    var bookmark = await env.repo.getBookmark('standard', 'yts:1');
    expect(bookmark?.status, LibraryRepository.statusWatching);
    expect(
      tester.widget<Text>(_key('card-status-label')).data,
      contains('Смотрю'),
    );

    await tester.tap(_key('card-status-planned'));
    await tester.pumpAndSettle();
    bookmark = await env.repo.getBookmark('standard', 'yts:1');
    expect(bookmark?.status, LibraryRepository.statusPlanned);
    expect(
      tester.widget<Text>(_key('card-status-label')).data,
      contains('В планах'),
    );

    await tester.tap(_key('card-status-planned'));
    await tester.pumpAndSettle();
    bookmark = await env.repo.getBookmark('standard', 'yts:1');
    expect(bookmark?.status, LibraryRepository.statusNone);
    expect(
      tester.widget<Text>(_key('card-status-label')).data,
      contains('без статуса'),
    );
  });

  testWidgets('collection picker creates collection and toggles membership', (
    tester,
  ) async {
    final env = await _createEnv();
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
      year: 1999,
    );
    await _pumpDetail(tester, env, card: card);

    await _reveal(tester, _key('detail-collection-button'));
    await tester.tap(_key('detail-collection-button'));
    await tester.pumpAndSettle();
    expect(_key('collection-create-inline-field'), findsOneWidget);
    expect(_key('collection-picker-empty'), findsOneWidget);

    // Empty name is rejected with a Russian validation message.
    await tester.tap(_key('collection-create-inline-submit'));
    await tester.pumpAndSettle();
    expect(find.text('Введите название коллекции'), findsOneWidget);
    expect(await env.repo.listCollections('standard'), isEmpty);

    await tester.enterText(
      _key('collection-create-inline-field'),
      'На выходные',
    );
    await tester.tap(_key('collection-create-inline-submit'));
    await tester.pumpAndSettle();
    final collections = await env.repo.listCollections('standard');
    expect(collections, hasLength(1));
    expect(collections.single.name, 'На выходные');
    final collectionId = collections.single.id;
    expect(await env.repo.collectionsForMedia('standard', 'yts:1'), <String>{
      collectionId,
    });
    expect(_key('collection-pick-$collectionId'), findsOneWidget);
    expect(
      tester
          .widget<CheckboxListTile>(_key('collection-pick-$collectionId'))
          .value,
      isTrue,
    );
    expect(find.text('На выходные'), findsOneWidget);

    await tester.tap(_key('collection-pick-$collectionId'));
    await tester.pumpAndSettle();
    expect(await env.repo.collectionsForMedia('standard', 'yts:1'), isEmpty);
    expect(
      tester
          .widget<CheckboxListTile>(_key('collection-pick-$collectionId'))
          .value,
      isFalse,
    );

    await tester.tap(_key('collection-pick-$collectionId'));
    await tester.pumpAndSettle();
    expect(await env.repo.collectionsForMedia('standard', 'yts:1'), <String>{
      collectionId,
    });
  });

  testWidgets(
    'download action enqueues offline task and stream download works',
    (tester) async {
      final mock = _HubMock(
        streams: <Map<String, dynamic>>[
          _streamJson(
            id: 'kodik:1',
            provider: 'kodik',
            sourceType: 'mp4',
            title: 'Поток 1080p',
            quality: '1080p',
            playUrl: 'https://cdn.example/film.mp4',
          ),
        ],
      );
      final env = await _createEnv(mock: mock);
      final storage = _MemoryDownloadStorage();
      final downloads = _memoryDownloads(env, storage);
      await downloads.init();
      _cleanup(tester, env, downloads: downloads);
      const card = MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Матрица',
      );
      await _pumpDetail(tester, env, card: card, downloads: downloads);

      await _reveal(tester, _key('detail-download-button'));
      await tester.tap(_key('detail-download-button'));
      await tester.pumpAndSettle();
      await _pumpAsync(tester);
      final tasks = await env.repo.listDownloads('standard');
      expect(tasks, hasLength(1));
      expect(tasks.single.url, 'https://cdn.example/film.mp4');
      expect(tasks.single.title, 'Матрица (1080p)');
      expect(tasks.single.sourceLabel, 'kodik 1080p');
      expect(tasks.single.mediaId, 'yts:1');
      expect(tasks.single.status, anyOf('queued', 'active', 'done'));
      await _dismissSnackBars(tester);

      // Per-stream download reuses the existing task instead of duplicating it.
      await _reveal(tester, _key('stream-download-0'));
      await tester.tap(_key('stream-download-0'));
      await tester.pumpAndSettle();
      await _pumpAsync(tester);
      expect(await env.repo.listDownloads('standard'), hasLength(1));
      expect(find.text('Этот поток уже есть в загрузках'), findsOneWidget);
    },
  );

  testWidgets('episode download resolves the episode and enqueues it', (
    tester,
  ) async {
    final mock = _HubMock()
      ..seasons = <Map<String, dynamic>>[
        <String, dynamic>{
          'season_number': 1,
          'name': 'Сезон 1',
          'episode_count': 2,
          'episodes': <Object?>[],
        },
      ]
      ..episodesBySeason = <int, List<Map<String, dynamic>>>{
        1: <Map<String, dynamic>>[
          _episodeJson(1, 1, name: 'Пилот'),
          _episodeJson(1, 2, name: 'Второй'),
        ],
      }
      ..resolveBuilder = (body) {
        final episode = body['episode'] ?? 1;
        return <Map<String, dynamic>>[
          _streamJson(
            id: 'kodik:ep$episode',
            provider: 'kodik',
            sourceType: 'mp4',
            title: 'Серия $episode',
            quality: '1080p',
            playUrl: 'https://cdn.example/ep$episode.mp4',
          ),
        ];
      };
    final env = await _createEnv(mock: mock);
    final storage = _MemoryDownloadStorage();
    final downloads = _memoryDownloads(env, storage);
    await downloads.init();
    _cleanup(tester, env, downloads: downloads);
    const card = MediaCard(
      id: 'tmdb:94997',
      mediaType: 'series',
      category: 'series',
      title: 'Дом Дракона',
    );
    await _pumpDetail(tester, env, card: card, downloads: downloads);

    await _reveal(tester, _key('detail-episode-download-1-2'));
    await tester.tap(_key('detail-episode-download-1-2'));
    await tester.pumpAndSettle();
    await _pumpAsync(tester);
    expect(env.mock.resolveBodies.last['season'], 1);
    expect(env.mock.resolveBodies.last['episode'], 2);
    expect(env.catalog.selectedEpisode, 2);
    final tasks = await env.repo.listDownloads('standard');
    expect(tasks, hasLength(1));
    expect(tasks.single.url, 'https://cdn.example/ep2.mp4');
    expect(tasks.single.title, 'Дом Дракона — S1E2 (1080p)');
  });

  testWidgets(
    'trailer button lists multiple trailers and plays the chosen one',
    (tester) async {
      final mock =
          _HubMock(
              streams: <Map<String, dynamic>>[
                _streamJson(
                  id: 'kodik:1',
                  sourceType: 'mp4',
                  title: 'Основной поток',
                  playUrl: 'https://cdn.example/film.mp4',
                ),
              ],
            )
            ..videos = <Map<String, dynamic>>[
              <String, dynamic>{
                'key': 'trail1',
                'name': 'Трейлер 1',
                'site': 'YouTube',
                'type': 'Trailer',
              },
              <String, dynamic>{
                'key': 'trail2',
                'name': 'Трейлер 2',
                'site': 'YouTube',
                'type': 'Teaser',
              },
            ]
            ..resolveBuilder = (body) {
              if (body['media_id'] == 'youtube:trail2') {
                return <Map<String, dynamic>>[
                  _streamJson(
                    id: 'youtube:trail2',
                    provider: 'youtube',
                    sourceType: 'mp4',
                    title: 'Трейлер 2',
                    playUrl: 'https://cdn.example/trailer2.mp4',
                  ),
                ];
              }
              return <Map<String, dynamic>>[
                _streamJson(
                  id: 'kodik:1',
                  sourceType: 'mp4',
                  title: 'Основной поток',
                  playUrl: 'https://cdn.example/film.mp4',
                ),
              ];
            };
      final env = await _createEnv(mock: mock);
      _cleanup(tester, env);
      final backends = <FakeBackend>[];
      final controllers = <PlayerController?>[];
      final opener = _fakePlayerOpener(env, backends, controllers);
      const card = MediaCard(
        id: 'tmdb:603',
        mediaType: 'movie',
        category: 'movies',
        title: 'Матрица',
      );
      await _pumpDetail(tester, env, card: card, playerOpener: opener);

      expect(env.mock.videoRequests, 1);
      expect(_key('detail-trailer-button'), findsOneWidget);
      expect(
        find.descendant(
          of: _key('detail-trailer-button'),
          matching: find.text('Трейлеры (2)'),
        ),
        findsOneWidget,
      );

      await _reveal(tester, _key('detail-trailer-button'));
      await tester.tap(_key('detail-trailer-button'));
      await tester.pumpAndSettle();
      expect(_key('detail-trailer-option-0'), findsOneWidget);
      expect(_key('detail-trailer-option-1'), findsOneWidget);
      await tester.tap(_key('detail-trailer-option-1'));
      await tester.pumpAndSettle();

      expect(find.byType(PlayerScreen), findsOneWidget);
      expect(
        env.mock.resolveBodies.where(
          (body) => body['media_id'] == 'youtube:trail2',
        ),
        hasLength(1),
      );
      expect(backends.single.openedUrls, <String>[
        'https://cdn.example/trailer2.mp4',
      ]);
      final request = controllers.single!.request!;
      expect(request.saveHistory, isFalse);
      expect(request.autoLocalize, isFalse);

      Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
      await tester.pumpAndSettle();
      expect(find.byType(PlayerScreen), findsNothing);
    },
  );

  testWidgets('single trailer plays directly from the trailer button', (
    tester,
  ) async {
    final mock = _HubMock()
      ..videos = <Map<String, dynamic>>[
        <String, dynamic>{
          'key': 'trail1',
          'name': 'Официальный трейлер',
          'site': 'YouTube',
          'type': 'Trailer',
        },
      ]
      ..resolveBuilder = (body) {
        if (body['media_id'] == 'youtube:trail1') {
          return <Map<String, dynamic>>[
            _streamJson(
              id: 'youtube:trail1',
              provider: 'youtube',
              sourceType: 'mp4',
              title: 'Трейлер',
              playUrl: 'https://cdn.example/trailer1.mp4',
            ),
          ];
        }
        return <Map<String, dynamic>>[_streamJson(id: 'kodik:1')];
      };
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    final backends = <FakeBackend>[];
    final controllers = <PlayerController?>[];
    final opener = _fakePlayerOpener(env, backends, controllers);
    const card = MediaCard(
      id: 'tmdb:603',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
    );
    await _pumpDetail(tester, env, card: card, playerOpener: opener);

    expect(_key('detail-trailer-button'), findsOneWidget);
    expect(
      find.descendant(
        of: _key('detail-trailer-button'),
        matching: find.text('Трейлер'),
      ),
      findsOneWidget,
    );
    await _reveal(tester, _key('detail-trailer-button'));
    await tester.tap(_key('detail-trailer-button'));
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsOneWidget);
    expect(backends.single.openedUrls, <String>[
      'https://cdn.example/trailer1.mp4',
    ]);
    expect(
      env.mock.resolveBodies.where(
        (body) => body['media_id'] == 'youtube:trail1',
      ),
      hasLength(1),
    );
    Navigator.of(tester.element(find.byType(PlayerScreen))).pop();
    await tester.pumpAndSettle();
    expect(find.byType(PlayerScreen), findsNothing);
  });

  testWidgets('kids profile hides trailer and RU localization without calls', (
    tester,
  ) async {
    final mock = _HubMock()
      ..videos = <Map<String, dynamic>>[
        <String, dynamic>{
          'key': 'trail1',
          'name': 'Трейлер',
          'site': 'YouTube',
          'type': 'Trailer',
        },
      ];
    final env = await _createEnv(mock: mock, profileType: 'kids');
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:603',
      mediaType: 'movie',
      category: 'kids',
      title: 'Мультфильм',
      ageRating: '6+',
    );
    await _pumpDetail(tester, env, card: card);

    expect(env.mock.videoRequests, 0);
    expect(_key('detail-trailer-button'), findsNothing);
    expect(_key('detail-trailer-loading'), findsNothing);
    expect(_key('detail-ru-localization-button'), findsNothing);
    expect(_key('detail-ru-hint'), findsNothing);
    expect(_key('detail-play-button'), findsOneWidget);
    expect(env.mock.resolveBodies.first['profile_type'], 'kids');
    expect(env.mock.streams, isNotEmpty);
  });

  testWidgets('stream error shows retry and recovers after re-resolve', (
    tester,
  ) async {
    final mock = _HubMock()..failResolve = true;
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
    );
    await _pumpDetail(tester, env, card: card);

    expect(_key('detail-streams-error'), findsOneWidget);
    expect(
      tester.widget<Text>(_key('detail-streams-error')).data,
      'Источники недоступны',
    );
    expect(_key('detail-streams-retry-button'), findsOneWidget);
    expect(_key('stream-play-0'), findsNothing);
    expect(env.mock.resolveCalls, 1);

    mock.failResolve = false;
    await _reveal(tester, _key('detail-streams-retry-button'));
    await tester.tap(_key('detail-streams-retry-button'));
    await tester.pumpAndSettle();
    expect(env.mock.resolveCalls, 2);
    expect(_key('detail-streams-error'), findsNothing);
    expect(_key('stream-play-0'), findsOneWidget);
    expect(find.text('Поток 1080p'), findsOneWidget);
  });

  testWidgets('related title opens its detail and restores the parent on pop', (
    tester,
  ) async {
    final mock = _HubMock()
      ..similarBuilder = (excludeId) {
        if (excludeId == 'yts:1') {
          return <Map<String, dynamic>>[_cardJson('yts:2', 'Второй фильм')];
        }
        return const <Map<String, dynamic>>[];
      }
      ..resolveBuilder = (body) {
        if (body['media_id'] == 'yts:2') {
          return <Map<String, dynamic>>[
            _streamJson(
              id: 'kodik:2',
              title: 'Второй поток',
              playUrl: 'https://cdn.example/film2.mp4',
            ),
          ];
        }
        return <Map<String, dynamic>>[
          _streamJson(
            id: 'kodik:1',
            title: 'Первый поток',
            playUrl: 'https://cdn.example/film1.mp4',
          ),
        ];
      };
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Первый фильм',
    );
    await _pumpDetail(tester, env, card: card);

    expect(_key('related-yts:2'), findsOneWidget);
    expect(find.text('Первый поток'), findsOneWidget);

    await _reveal(tester, _key('related-yts:2'));
    await tester.tap(_key('related-yts:2'));
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(_key('card-title-text')).data, 'Второй фильм');
    expect(env.mock.resolveBodies.last['media_id'], 'yts:2');
    expect(find.text('Второй поток'), findsOneWidget);

    await tester.tap(_key('detail-back-button'));
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(_key('card-title-text')).data, 'Первый фильм');
    expect(env.mock.resolveBodies.last['media_id'], 'yts:1');
    expect(find.text('Первый поток'), findsOneWidget);
  });

  testWidgets('smart downloads button enqueues the next episode', (
    tester,
  ) async {
    final mock = _HubMock()
      ..seasons = <Map<String, dynamic>>[
        <String, dynamic>{
          'season_number': 1,
          'name': 'Сезон 1',
          'episode_count': 2,
          'episodes': <Object?>[],
        },
      ]
      ..episodesBySeason = <int, List<Map<String, dynamic>>>{
        1: <Map<String, dynamic>>[
          _episodeJson(1, 1, name: 'Пилот'),
          _episodeJson(1, 2, name: 'Второй'),
        ],
      };
    final env = await _createEnv(mock: mock);
    final storage = _MemoryDownloadStorage();
    final downloads = _memoryDownloads(env, storage);
    await downloads.init();
    _cleanup(tester, env, downloads: downloads);
    final smart = SmartDownloadService(
      downloads: downloads,
      library: env.repo,
      preferences: MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(smartDownloadsEnabled: true),
      ),
      resolveStreams: (card, season, episode) async => <StreamOption>[
        const StreamOption(
          sourceId: 'next:1',
          providerName: 'kodik',
          sourceType: 'mp4',
          title: 'Следующая серия',
          quality: '1080p',
          playUrl: 'https://cdn.example/next.mp4',
        ),
      ],
      nextEpisode: (card, season, episode) async =>
          (season: season, episode: episode + 1),
    );
    const card = MediaCard(
      id: 'tmdb:94997',
      mediaType: 'series',
      category: 'series',
      title: 'Дом Дракона',
    );
    await _pumpDetail(
      tester,
      env,
      card: card,
      downloads: downloads,
      smartDownloads: smart,
    );

    expect(_key('detail-download-next-button'), findsOneWidget);
    await _reveal(tester, _key('detail-download-next-button'));
    await tester.tap(_key('detail-download-next-button'));
    await tester.pumpAndSettle();
    await _pumpAsync(tester);
    final tasks = await env.repo.listDownloads('standard');
    expect(tasks, hasLength(1));
    expect(tasks.single.url, 'https://cdn.example/next.mp4');
    expect(tasks.single.title, 'Дом Дракона — S1E2');
    expect(
      find.textContaining('Следующая серия добавлена в загрузки'),
      findsOneWidget,
    );
  });

  testWidgets('translation button translates title/overview and toggles', (
    tester,
  ) async {
    const englishTitle = 'The Matrix Resurrections';
    const englishOverview =
        'A hacker discovers the truth about reality and chooses between worlds.';
    const russianTitle = 'Матрица: Воскрешение';
    const russianOverview =
        'Хакер узнаёт правду о реальности и выбирает между мирами.';
    final mock = _HubMock()
      ..translateHandler = (content) =>
          content == englishTitle ? russianTitle : russianOverview;
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:603',
      mediaType: 'movie',
      category: 'movies',
      title: englishTitle,
      overview: englishOverview,
    );
    await _pumpDetail(
      tester,
      env,
      card: card,
      translationPreferences: MemoryTranslationPreferencesStore(),
    );

    expect(env.mock.translateRequests, isEmpty);
    expect(tester.widget<Text>(_key('card-title-text')).data, englishTitle);
    expect(_key('detail-translate-button'), findsOneWidget);
    expect(_key('detail-translation-toggle'), findsNothing);

    await _reveal(tester, _key('detail-translate-button'));
    await tester.tap(_key('detail-translate-button'));
    await tester.pumpAndSettle();
    expect(env.mock.translateRequests, hasLength(2));
    expect(env.mock.translateRequests.first['content'], englishTitle);
    expect(env.mock.translateRequests.first['format'], 'text');
    expect(env.mock.translateRequests.first['source_language'], 'en');
    expect(env.mock.translateRequests.first['target_language'], 'ru');
    expect(env.mock.translateRequests.last['content'], englishOverview);
    expect(tester.widget<Text>(_key('card-title-text')).data, russianTitle);
    expect(
      tester.widget<Text>(_key('card-overview-text')).data,
      russianOverview,
    );
    expect(_key('detail-translate-button'), findsNothing);
    final toggle = _key('detail-translation-toggle');
    expect(toggle, findsOneWidget);
    expect(
      find.descendant(of: toggle, matching: find.text('Оригинал')),
      findsOneWidget,
    );

    await _reveal(tester, toggle);
    await tester.tap(toggle);
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(_key('card-title-text')).data, englishTitle);
    expect(
      find.descendant(of: toggle, matching: find.text('Перевод')),
      findsOneWidget,
    );

    await tester.tap(toggle);
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(_key('card-title-text')).data, russianTitle);
  });

  testWidgets('manual translation failure shows error and retry succeeds', (
    tester,
  ) async {
    const englishTitle = 'The Matrix Resurrections';
    const englishOverview =
        'A hacker discovers the truth about reality and chooses between worlds.';
    final mock = _HubMock()
      ..failTranslateOnce = true
      ..translateHandler = (content) =>
          content == englishTitle ? 'Матрица: Воскрешение' : 'Перевод описания';
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:603',
      mediaType: 'movie',
      category: 'movies',
      title: englishTitle,
      overview: englishOverview,
    );
    await _pumpDetail(
      tester,
      env,
      card: card,
      translationPreferences: MemoryTranslationPreferencesStore(),
    );

    await _reveal(tester, _key('detail-translate-button'));
    await tester.tap(_key('detail-translate-button'));
    await tester.pumpAndSettle();
    expect(env.mock.translateRequests, hasLength(1));
    expect(
      tester.widget<Text>(_key('detail-translate-error')).data,
      'переводчик недоступен',
    );
    expect(_key('detail-translate-retry'), findsOneWidget);
    expect(tester.widget<Text>(_key('card-title-text')).data, englishTitle);

    await _reveal(tester, _key('detail-translate-retry'));
    await tester.tap(_key('detail-translate-retry'));
    await tester.pumpAndSettle();
    expect(env.mock.translateRequests, hasLength(3));
    expect(_key('detail-translate-error'), findsNothing);
    expect(
      tester.widget<Text>(_key('card-title-text')).data,
      'Матрица: Воскрешение',
    );
    expect(
      tester.widget<Text>(_key('card-overview-text')).data,
      'Перевод описания',
    );
  });

  testWidgets('auto-translate preference translates on open', (tester) async {
    const englishTitle = 'The Matrix Resurrections';
    const englishOverview =
        'A hacker discovers the truth about reality and chooses between worlds.';
    final mock = _HubMock()
      ..translateHandler = (content) =>
          content == englishTitle ? 'Матрица: Воскрешение' : 'Перевод описания';
    final env = await _createEnv(mock: mock);
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'tmdb:603',
      mediaType: 'movie',
      category: 'movies',
      title: englishTitle,
      overview: englishOverview,
    );
    await _pumpDetail(
      tester,
      env,
      card: card,
      translationPreferences: MemoryTranslationPreferencesStore(
        const TranslationPreferences(autoTranslate: true),
      ),
    );

    expect(env.mock.translateRequests, hasLength(2));
    expect(
      tester.widget<Text>(_key('card-title-text')).data,
      'Матрица: Воскрешение',
    );
    expect(_key('detail-translation-toggle'), findsOneWidget);
    expect(_key('detail-translate-button'), findsNothing);
  });

  testWidgets('320px layout renders all sections without overflow', (
    tester,
  ) async {
    final mock =
        _HubMock(
            streams: <Map<String, dynamic>>[
              _streamJson(id: 'kodik:1', title: 'Поток 1080p', hasRuSubs: true),
              _streamJson(
                id: 'yts:1',
                provider: 'yts',
                sourceType: 'torrent',
                title: 'Торрент 720p',
                quality: '720p',
                magnet: 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                seeders: 12,
              ),
            ],
          )
          ..seasons = <Map<String, dynamic>>[
            <String, dynamic>{
              'season_number': 1,
              'name': 'Сезон 1',
              'episode_count': 2,
              'episodes': <Object?>[],
            },
          ]
          ..episodesBySeason = <int, List<Map<String, dynamic>>>{
            1: <Map<String, dynamic>>[
              _episodeJson(
                1,
                1,
                name:
                    'Очень длинное название первой серии для проверки переноса',
                overview:
                    'Подробное описание серии, которое занимает несколько строк '
                    'на узком экране смартфона.',
                airDate: '2022-08-21',
                runtime: 58,
                rating: 8.1,
              ),
              _episodeJson(1, 2, name: 'Вторая серия'),
            ],
          }
          ..videos = <Map<String, dynamic>>[
            <String, dynamic>{
              'key': 'trail1',
              'name': 'Трейлер',
              'site': 'YouTube',
              'type': 'Trailer',
            },
          ];
    final env = await _createEnv(mock: mock);
    final storage = _MemoryDownloadStorage();
    final downloads = _memoryDownloads(env, storage);
    await downloads.init();
    _cleanup(tester, env, downloads: downloads);
    const card = MediaCard(
      id: 'tmdb:94997',
      mediaType: 'series',
      category: 'series',
      title:
          'Очень длинное название сериала, которое должно переноситься на '
          'несколько строк без переполнения',
      originalTitle:
          'A Very Long Original Title That Must Wrap Without Overflow Issues',
      year: 2022,
      ratingTmdb: 8.4,
      ratingKp: 8.1,
      ageRating: '18+',
      genres: <String>['Фэнтези', 'Драма', 'Приключения', 'Мистика', 'Триллер'],
      overview:
          'Длинное описание сериала для проверки узкого экрана 320 пикселей: '
          'текст должен переноситься по строкам и корректно сворачиваться в '
          'несколько строк без переполнения по горизонтали и вертикали. '
          'Дополнительные подробности сюжета и персонажей.',
      aiEngineTags: <String>['ai', 'synthetic'],
    );
    await _pumpDetail(
      tester,
      env,
      card: card,
      downloads: downloads,
      size: const Size(320, 700),
    );
    expect(tester.takeException(), isNull);
    expect(_key('card-title-text'), findsOneWidget);
    expect(_key('detail-play-button'), findsOneWidget);

    for (final key in <String>[
      'detail-play-button',
      'detail-trailer-button',
      'card-bookmark-button',
      'card-watchlist-button',
      'detail-collection-button',
      'detail-download-button',
      'detail-season-1',
      'detail-episode-1-1',
      'detail-episode-download-1-2',
      'detail-ru-localization-button',
      'stream-filter-all',
      'stream-play-0',
    ]) {
      await _reveal(tester, _key(key));
      expect(tester.takeException(), isNull, reason: 'overflow at $key');
    }

    final overviewToggle = _key('detail-overview-toggle');
    if (overviewToggle.evaluate().isNotEmpty) {
      await _reveal(tester, overviewToggle);
      await tester.tap(overviewToggle);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }

    await tester.drag(find.byType(CustomScrollView), const Offset(0, -1600));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('light theme renders the detail screen', (tester) async {
    final env = await _createEnv();
    _cleanup(tester, env);
    const card = MediaCard(
      id: 'yts:1',
      mediaType: 'movie',
      category: 'movies',
      title: 'Матрица',
      year: 1999,
      genres: <String>['Фантастика'],
      overview: 'Хакер узнаёт правду о реальности.',
    );
    await _pumpDetail(tester, env, card: card, theme: OmniTheme.light());
    expect(tester.takeException(), isNull);
    expect(tester.widget<Text>(_key('card-title-text')).data, 'Матрица');
    expect(_key('detail-play-button'), findsOneWidget);
  });
}
