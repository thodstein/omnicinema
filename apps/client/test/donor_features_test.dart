import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/foundation.dart' show TargetPlatform;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/iptv/iptv_api.dart';
import 'package:omnicinema/features/iptv/iptv_controller.dart';
import 'package:omnicinema/features/iptv/iptv_prefs_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/external_player.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/ui/theme_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

Future<void> _waitFor(bool Function() condition, {int attempts = 200}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
  fail('Условие не выполнилось за отведённое время');
}

http.Response _localizationConfig() => http.Response(
  jsonEncode({
    'enabled': true,
    'target_language': 'ru',
    'default_voice': 'ru-irinia-medium',
    'voices': ['ru-irinia-medium'],
    'modes': ['subtitles', 'voice', 'both'],
  }),
  200,
  headers: _jsonHeaders(),
);

Future<LocalizationController> _hub(http.Client client) async {
  final controller = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
  );
  await controller.init();
  return controller;
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('MediaCard parses overview, genres and backdrop flag', () {
    final card = MediaCard.fromJson({
      'id': 'tmdb:1',
      'media_type': 'movie',
      'category': 'movies',
      'title': 'Дюна',
      'overview': '  Пустынная планета  ',
      'genres': ['Фантастика', ' Приключения ', ''],
      'backdrop_url': 'https://image.example/backdrop.jpg',
      'poster_url': 'https://image.example/poster.jpg',
    });
    expect(card.overview, 'Пустынная планета');
    expect(card.genres, ['Фантастика', 'Приключения']);
    expect(card.hasBackdrop, isTrue);
    expect(card.hasPoster, isTrue);
  });

  test(
    'CatalogController applies preferred studio/quality and loads similar',
    () async {
      final resolveBodies = <Map<String, dynamic>>[];
      final similarQueries = <Map<String, String>>[];
      final stopHashes = <String>[];
      final client = MockClient((request) async {
        final path = request.url.path;
        if (path == '/api/v1/localization/config') return _localizationConfig();
        if (path == '/api/v1/streams/resolve') {
          resolveBodies.add(jsonDecode(request.body) as Map<String, dynamic>);
          return http.Response(
            jsonEncode([
              {
                'source_id': 'kodik:1080',
                'provider_name': 'kodik',
                'source_type': 'hls',
                'title': 'Фильм 1080p',
                'quality': '1080p',
                'play_url': 'https://cdn.example/1080.m3u8',
              },
              {
                'source_id': 'kodik:720',
                'provider_name': 'kodik',
                'source_type': 'hls',
                'title': 'Фильм 720p',
                'quality': '720p',
                'play_url': 'https://cdn.example/720.m3u8',
              },
            ]),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/catalog/similar') {
          similarQueries.add(request.url.queryParameters);
          return http.Response(
            jsonEncode({
              'items': [
                {
                  'id': 'yts:2',
                  'media_type': 'movie',
                  'category': 'movies',
                  'title': 'Похожий фильм',
                  'overview': 'Описание',
                  'genres': ['Фантастика'],
                },
              ],
              'total': 1,
            }),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/torrents/stop') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          stopHashes.add(body['hash'].toString());
          return http.Response(
            jsonEncode({'stopped': true, 'hash': body['hash']}),
            200,
            headers: _jsonHeaders(),
          );
        }
        return http.Response(
          jsonEncode({'error': 'not found'}),
          404,
          headers: _jsonHeaders(),
        );
      });
      final hub = await _hub(client);
      final catalog = CatalogController(
        api: OmniHubClient(client: client),
        hub: hub,
        playbackPreferences: MemoryPlaybackPreferencesStore(
          const PlaybackPreferences(
            preferredStudio: 'Дубляж',
            preferredQuality: '720p',
          ),
        ),
      );
      await catalog.resolveCard(
        const MediaCard(
          id: 'yts:1',
          mediaType: 'movie',
          category: 'movies',
          title: 'Интерстеллар',
          imdbId: 'tt0816692',
          genres: ['Фантастика'],
        ),
      );
      expect(resolveBodies.single['preferred_studio'], 'Дубляж');
      expect(catalog.streams.first.quality, '720p');
      expect(catalog.streams.last.quality, '1080p');
      await _waitFor(() => catalog.related.isNotEmpty);
      expect(catalog.related.single.title, 'Похожий фильм');
      expect(similarQueries.single['exclude_id'], 'yts:1');
      expect(similarQueries.single['genre'], 'Фантастика');
      expect(similarQueries.single['profile_type'], 'standard');

      final api = OmniHubClient(client: client);
      await api.stopTorrent(
        _settings,
        hash: 'ABCDEF0123456789ABCDEF0123456789ABCDEF01',
      );
      expect(stopHashes, ['ABCDEF0123456789ABCDEF0123456789ABCDEF01']);
      expect(
        CatalogController.prioritizeStreamsByQuality(catalog.streams, '4K'),
        hasLength(2),
      );
      expect(
        CatalogController.defaultPreferredQuality(TargetPlatform.android),
        '1080p',
      );
      expect(
        CatalogController.defaultPreferredQuality(TargetPlatform.iOS),
        '1080p',
      );
      expect(
        CatalogController.defaultPreferredQuality(TargetPlatform.windows),
        '',
      );
      expect(
        CatalogController.defaultPreferredQuality(
          TargetPlatform.android,
          isWeb: true,
        ),
        '',
      );
      catalog.dispose();
      hub.dispose();
    },
  );

  test(
    'CatalogController buries torrents when TorrServer is unavailable',
    () async {
      var torrServerOk = false;
      final client = MockClient((request) async {
        final path = request.url.path;
        if (path == '/api/v1/localization/config') {
          return _localizationConfig();
        }
        if (path == '/api/v1/health') {
          return http.Response(
            jsonEncode({
              'providers': [
                {
                  'name': 'torrserver',
                  'status': torrServerOk ? 'ok' : 'degraded',
                },
              ],
            }),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/streams/resolve') {
          return http.Response(
            jsonEncode([
              {
                'source_id': 'yts:torrent',
                'provider_name': 'yts',
                'source_type': 'torrent',
                'title': 'The Matrix [1080p]',
                'quality': '1080p',
                'magnet_uri': 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                'play_url': 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                'seeders': 100,
              },
              {
                'source_id': 'alloha:online',
                'provider_name': 'alloha_adapter',
                'source_type': 'hls',
                'title': 'Матрица',
                'quality': '1080p',
                'play_url': 'https://cdn.example/master.m3u8',
                'voice_studio': 'Дубляж',
              },
            ]),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/catalog/similar') {
          return http.Response(
            '{"items":[],"total":0}',
            200,
            headers: _jsonHeaders(),
          );
        }
        return http.Response(
          jsonEncode({'error': 'not found'}),
          404,
          headers: _jsonHeaders(),
        );
      });
      final hub = await _hub(client);
      final catalog = CatalogController(
        api: OmniHubClient(client: client),
        hub: hub,
        playbackPreferences: MemoryPlaybackPreferencesStore(),
      );

      await catalog.resolveCard(
        const MediaCard(
          id: 'tmdb:603',
          mediaType: 'movie',
          category: 'movies',
          title: 'Матрица',
          originalTitle: 'The Matrix',
        ),
      );
      expect(catalog.streams.first.isTorrent, isFalse);
      expect(catalog.streams.first.providerName, 'alloha_adapter');
      expect(catalog.streams.last.isTorrent, isTrue);
      expect(
        CatalogController.prioritizeOnlineStreams(catalog.streams),
        hasLength(2),
      );

      torrServerOk = true;
      await catalog.resolveCard(
        const MediaCard(
          id: 'tmdb:603',
          mediaType: 'movie',
          category: 'movies',
          title: 'Матрица',
          originalTitle: 'The Matrix',
        ),
      );
      expect(catalog.streams.first.isTorrent, isTrue);

      catalog.dispose();
      hub.dispose();
    },
  );

  test('playback preferences and theme preference persist', () async {
    final memory = MemoryPlaybackPreferencesStore();
    expect((await memory.load()).preferredStudio, '');
    await memory.save(
      const PlaybackPreferences(
        preferredStudio: 'LostFilm',
        preferredQuality: '1080p',
        autoSkipIntro: true,
      ),
    );
    final loaded = await memory.load();
    expect(loaded.preferredStudio, 'LostFilm');
    expect(loaded.preferredQuality, '1080p');
    expect(loaded.autoSkipIntro, isTrue);

    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);
    await store.save(loaded);
    final reread = await store.load();
    expect(reread, loaded);

    final theme = ThemeController(preferences: prefs);
    await theme.init();
    expect(theme.preference, AppThemePreference.dark);
    await theme.setPreference(AppThemePreference.light);
    expect(theme.themeMode.name, 'light');
    final restored = ThemeController(preferences: prefs);
    await restored.init();
    expect(restored.preference, AppThemePreference.light);
  });

  test('IptvController keeps favorites and recent channels', () async {
    final client = MockClient((request) async {
      if (request.url.path == '/api/v1/iptv/channels') {
        return http.Response(
          jsonEncode({
            'channels': [
              {
                'id': 'ch1',
                'name': 'Первый',
                'group': 'Федеральные',
                'streams': [
                  {
                    'url': 'https://tv.example/ch1.m3u8',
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
                    'url': 'https://tv.example/ch2.m3u8',
                    'source': 'primary',
                    'priority': 1,
                  },
                ],
              },
            ],
            'total': 2,
          }),
          200,
          headers: _jsonHeaders(),
        );
      }
      if (request.url.path == '/api/v1/localization/config') {
        return _localizationConfig();
      }
      return http.Response('{}', 404);
    });
    final store = MemoryIptvPrefsStore();
    final hub1 = await _hub(client);
    final first = IptvController(
      api: IptvApi(client: client),
      hub: hub1,
      prefsStore: store,
    );
    await first.init();
    await first.toggleFavorite('ch1');
    await first.markPlayed('ch2');
    await first.markPlayed('ch1');
    expect(first.isFavorite('ch1'), isTrue);
    expect(first.recentIds, ['ch1', 'ch2']);
    first.setFavoritesOnly(true);
    expect(first.filteredChannels.map((c) => c.id), ['ch1']);

    final hub2 = await _hub(client);
    final second = IptvController(
      api: IptvApi(client: client),
      hub: hub2,
      prefsStore: store,
    );
    await second.init();
    expect(second.isFavorite('ch1'), isTrue);
    expect(second.recentChannels.map((c) => c.id), ['ch1', 'ch2']);
    first.dispose();
    second.dispose();
    hub1.dispose();
    hub2.dispose();
  });

  test('external player builds safe mpv/vlc arguments', () {
    final mpv = buildMpvArgs(
      'https://cdn.example/film.m3u8',
      title: 'Матрица\nnow',
    );
    expect(mpv.first, '--force-window=immediate');
    expect(mpv, contains('--title=Матрица now'));
    expect(mpv.last, 'https://cdn.example/film.m3u8');
    final vlc = buildVlcArgs('https://cdn.example/film.m3u8', title: 'Дюна');
    expect(vlc.first, '--no-video-title-show');
    expect(vlc.last, 'https://cdn.example/film.m3u8');
  });

  test(
    'PlayerController: sleep timer, auto-skip intro, torrent cleanup',
    () async {
      const hash = '0123456789abcdef0123456789abcdef01234567';
      final stopRequests = <String>[];
      final markerRequests = <String>[];
      final client = MockClient((request) async {
        final path = request.url.path;
        if (path == '/api/v1/localization/config') return _localizationConfig();
        if (path == '/api/v1/intro/markers') {
          markerRequests.add(request.url.query);
          return http.Response(
            jsonEncode({
              'enabled': true,
              'type': 'movie',
              'intro': [
                {'start_ms': 0, 'end_ms': 12000},
              ],
              'credits': [],
            }),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/torrents/stream') {
          return http.Response(
            jsonEncode({
              'stream_url': 'http://torrserver:8090/stream?link=$hash&index=1',
              'hash': hash,
              'title': 'Матрица',
              'file_index': 1,
              'cache_profile': {'max_ram_bytes': 536870912},
              'cache_stats': {'seeders': 12},
            }),
            200,
            headers: _jsonHeaders(),
          );
        }
        if (path == '/api/v1/torrents/stop') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          stopRequests.add(body['hash'].toString());
          return http.Response(
            jsonEncode({'stopped': true, 'hash': body['hash']}),
            200,
            headers: _jsonHeaders(),
          );
        }
        return http.Response(
          jsonEncode({'error': 'not found'}),
          404,
          headers: _jsonHeaders(),
        );
      });
      final hub = await _hub(client);
      final primary = FakeBackend();
      final voice = FakeBackend();
      final player = PlayerController(
        api: OmniHubClient(client: client),
        localizationApi: LocalizationApi(client: client),
        hub: hub,
        playbackPreferences: MemoryPlaybackPreferencesStore(
          const PlaybackPreferences(autoSkipIntro: true),
        ),
        backendFactory: () => primary,
        voiceBackendFactory: () => voice,
        statsPollInterval: const Duration(hours: 1),
      );
      addTearDown(() {
        player.dispose();
        hub.dispose();
      });
      const card = MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Матрица',
        imdbId: 'tt0133093',
      );
      await player.open(
        const PlaybackRequest(
          card: card,
          sources: [
            PlayableSource(
              sourceId: 'kodik:1',
              providerName: 'kodik',
              sourceType: 'hls',
              title: 'Матрица',
              quality: '1080p',
              playUrl: 'https://cdn.example/matrix.m3u8',
            ),
          ],
          autoLocalize: false,
        ),
      );
      expect(player.activePlaybackUrl, 'https://cdn.example/matrix.m3u8');
      await _waitFor(
        () => primary.seekPositions.contains(const Duration(seconds: 12)),
      );
      expect(markerRequests, isNotEmpty);

      player.setSleepTimer(const Duration(milliseconds: 80));
      expect(player.sleepTimerActive, isTrue);
      await _waitFor(() => primary.pauseCalls > 0);
      expect(player.sleepTimerActive, isFalse);
      expect(player.notice, contains('Таймер сна'));

      // Torrent source registers hash and releases TorrServer RAM on dispose.
      await player.open(
        const PlaybackRequest(
          card: card,
          sources: [
            PlayableSource(
              sourceId: 'yts:hash',
              providerName: 'yts',
              sourceType: 'torrent',
              title: 'Матрица 1080p',
              quality: '1080p',
              playUrl: 'magnet:?xt=urn:btih:$hash',
              magnetUri: 'magnet:?xt=urn:btih:$hash',
            ),
          ],
          autoLocalize: false,
        ),
      );
      expect(player.activeTorrentHash, hash);
      expect(
        player.activePlaybackUrl,
        'http://torrserver:8090/stream?link=$hash&index=1',
      );
      final torrentPlayer = player;
      torrentPlayer.dispose();
      await _waitFor(() => stopRequests.contains(hash));
      expect(stopRequests, contains(hash));
    },
  );
}
