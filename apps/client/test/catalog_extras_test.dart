import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';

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

http.Response _json(Object? body, {int status = 200}) => http.Response(
  jsonEncode(body),
  status,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

http.Response _localizationConfig() => _json({
  'enabled': true,
  'target_language': 'ru',
  'default_voice': 'ru-irinia-medium',
  'voices': ['ru-irinia-medium'],
  'modes': ['subtitles', 'voice', 'both'],
  'max_cues': 3000,
  'max_subtitle_bytes': 1048576,
});

Map<String, dynamic> _cardJson(String id, String title) => {
  'id': id,
  'media_type': 'movie',
  'category': 'movies',
  'title': title,
  'year': 1999,
};

Map<String, dynamic> _roomJson({
  String roomId = 'ABC123',
  int version = 0,
  int members = 1,
  String mediaTitle = 'Фильм',
  String mediaUrl = 'https://cdn.example/film.m3u8',
  int positionMs = 0,
  bool isPlaying = false,
  num rate = 1,
  String action = 'progress',
  int updatedAtMs = 0,
}) => {
  'room_id': roomId,
  'version': version,
  'state': {
    'media_title': mediaTitle,
    'media_url': mediaUrl,
    'position_ms': positionMs,
    'is_playing': isPlaying,
    'rate': rate,
    'action': action,
    'updated_at_ms': updatedAtMs,
  },
  'members': members,
  'updated_at': '2027-01-01T00:00:00Z',
  'expires_at': '2027-01-01T06:00:00Z',
};

Future<(LocalizationController, CatalogController)> _makeControllers(
  http.Client client, {
  HubSettings settings = _settings,
  String initialProfileType = 'standard',
}) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: _MemoryStore(settings),
  );
  await hub.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: client),
    hub: hub,
    initialProfileType: initialProfileType,
  );
  return (hub, catalog);
}

void main() {
  group('Hub extras models', () {
    test('MediaCard.toJson round-trips all fields', () {
      const card = MediaCard(
        id: 'tmdb:94997',
        mediaType: 'series',
        category: 'series',
        title: 'Дом Дракона',
        tmdbId: 94997,
        kpId: 123456,
        imdbId: 'tt11198330',
        originalTitle: 'House of the Dragon',
        year: 2022,
        ratingTmdb: 8.4,
        ratingKp: 8.1,
        rating: 8.3,
        ratingSource: 'tmdb',
        posterUrl: 'https://image.example/poster.jpg',
        backdropUrl: 'https://image.example/backdrop.jpg',
        ageRating: '18+',
        sourceUrl: 'https://example.test/source',
        aiEngineTags: ['ai', 'synthetic'],
        overview: 'Описание сериала',
        genres: ['Фэнтези', 'Драма'],
      );
      final json = card.toJson();
      expect(json.keys.toSet(), {
        'id',
        'media_type',
        'category',
        'title',
        'tmdb_id',
        'kp_id',
        'imdb_id',
        'original_title',
        'year',
        'rating_tmdb',
        'rating_kp',
        'rating',
        'rating_source',
        'poster_url',
        'backdrop_url',
        'overview',
        'genres',
        'age_rating',
        'source_url',
        'ai_engine_tags',
      });
      expect(json['id'], 'tmdb:94997');
      expect(json['media_type'], 'series');
      expect(json['tmdb_id'], 94997);
      expect(json['kp_id'], 123456);
      expect(json['ai_engine_tags'], ['ai', 'synthetic']);

      final decoded = MediaCard.fromJson(
        jsonDecode(jsonEncode(json)) as Map<String, dynamic>,
      );
      expect(decoded.id, card.id);
      expect(decoded.mediaType, card.mediaType);
      expect(decoded.category, card.category);
      expect(decoded.title, card.title);
      expect(decoded.tmdbId, card.tmdbId);
      expect(decoded.kpId, card.kpId);
      expect(decoded.imdbId, card.imdbId);
      expect(decoded.originalTitle, card.originalTitle);
      expect(decoded.year, card.year);
      expect(decoded.ratingTmdb, card.ratingTmdb);
      expect(decoded.ratingKp, card.ratingKp);
      expect(decoded.rating, card.rating);
      expect(decoded.ratingSource, card.ratingSource);
      expect(decoded.posterUrl, card.posterUrl);
      expect(decoded.backdropUrl, card.backdropUrl);
      expect(decoded.overview, card.overview);
      expect(decoded.genres, card.genres);
      expect(decoded.ageRating, card.ageRating);
      expect(decoded.sourceUrl, card.sourceUrl);
      expect(decoded.aiEngineTags, card.aiEngineTags);

      const minimal = MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Фильм',
      );
      final minimalDecoded = MediaCard.fromJson(
        jsonDecode(jsonEncode(minimal.toJson())) as Map<String, dynamic>,
      );
      expect(minimalDecoded.tmdbId, isNull);
      expect(minimalDecoded.kpId, isNull);
      expect(minimalDecoded.genres, isEmpty);
      expect(minimalDecoded.aiEngineTags, isEmpty);
      expect(minimalDecoded.imdbId, '');
    });

    test('MediaSeason/MediaEpisode tolerate nulls and numeric strings', () {
      final season = MediaSeason.fromJson({
        'season_number': '2',
        'name': null,
        'episode_count': 8.0,
        'air_date': null,
        'poster_url': 'https://image.example/s2.jpg',
        'episodes': [
          {
            'season_number': '2',
            'episode_number': 1.0,
            'name': 'Эпизод',
            'overview': null,
            'air_date': '2024-01-01',
            'still_url': null,
            'runtime': '62',
            'rating': '8.1',
          },
          {'episode_number': 2},
          'bad-entry',
          null,
        ],
      });
      expect(season.seasonNumber, 2);
      expect(season.name, '');
      expect(season.episodeCount, 8);
      expect(season.airDate, '');
      expect(season.posterUrl, 'https://image.example/s2.jpg');
      expect(season.episodes, hasLength(2));
      final first = season.episodes.first;
      expect(first.seasonNumber, 2);
      expect(first.episodeNumber, 1);
      expect(first.name, 'Эпизод');
      expect(first.overview, '');
      expect(first.airDate, '2024-01-01');
      expect(first.stillUrl, '');
      expect(first.runtime, 62);
      expect(first.rating, 8.1);
      final second = season.episodes.last;
      expect(second.seasonNumber, 0);
      expect(second.episodeNumber, 2);
      expect(second.name, '');
      expect(second.runtime, 0);
      expect(second.rating, 0);

      final empty = MediaSeason.fromJson({});
      expect(empty.seasonNumber, 0);
      expect(empty.episodeCount, 0);
      expect(empty.episodes, isEmpty);
      expect(() => MediaSeason.fromJson({'episodes': 'oops'}), returnsNormally);
    });

    test('MediaVideo/MediaPerson/PersonWorks tolerate missing fields', () {
      final video = MediaVideo.fromJson({
        'key': 'abc',
        'name': 'Трейлер',
        'site': 'YouTube',
        'type': 'Trailer',
        'official': 'true',
        'language': 'ru',
        'published_at': null,
      });
      expect(video.key, 'abc');
      expect(video.name, 'Трейлер');
      expect(video.site, 'YouTube');
      expect(video.type, 'Trailer');
      expect(video.official, isTrue);
      expect(video.language, 'ru');
      expect(video.publishedAt, '');

      final emptyVideo = MediaVideo.fromJson({});
      expect(emptyVideo.key, '');
      expect(emptyVideo.official, isFalse);

      final person = MediaPerson.fromJson({
        'id': '525',
        'name': 'Кристофер Нолан',
        'profile_url': null,
        'known_for_department': 'Directing',
        'known_for': ['Интерстеллар', null, '', 42],
      });
      expect(person.id, 525);
      expect(person.name, 'Кристофер Нолан');
      expect(person.profileUrl, '');
      expect(person.knownForDepartment, 'Directing');
      expect(person.knownFor, ['Интерстеллар', '42']);

      final emptyPerson = MediaPerson.fromJson({});
      expect(emptyPerson.id, 0);
      expect(emptyPerson.knownFor, isEmpty);

      final works = PersonWorks.fromJson({
        'person': {
          'id': 525,
          'name': 'Кристофер Нолан',
          'known_for_department': 'Directing',
        },
        'items': [_cardJson('tmdb:1', 'Интерстеллар')],
        'total': 1,
      });
      expect(works.person?.id, 525);
      expect(works.items.single.title, 'Интерстеллар');
      expect(works.isNotEmpty, isTrue);

      final noPerson = PersonWorks.fromJson({'person': null, 'items': null});
      expect(noPerson.person, isNull);
      expect(noPerson.items, isEmpty);
      expect(noPerson.isEmpty, isTrue);
    });

    test('schedule models serialize requests and parse responses', () {
      final request = const ScheduleShowRequest(
        title: ' Дом Дракона ',
        year: 2022,
        mediaId: ' tmdb:94997 ',
      ).toJson();
      expect(request, {
        'title': 'Дом Дракона',
        'year': 2022,
        'media_id': 'tmdb:94997',
      });

      final minimal = const ScheduleShowRequest(title: 'Шоу').toJson();
      expect(minimal, {'title': 'Шоу'});
      expect(minimal.containsKey('year'), isFalse);
      expect(minimal.containsKey('media_id'), isFalse);

      final result = ScheduleResult.fromJson({
        'from': '2027-01-01',
        'days': 7,
        'episodes': [
          {
            'show_title': 'Дом Дракона',
            'media_id': 'tvmaze:123',
            'season': 1.0,
            'episode': '2',
            'name': 'Эпизод',
            'airdate': '2027-01-03',
            'airtime': '21:00',
            'network': 'HBO',
            'image_url': null,
            'overview': 'Описание',
          },
        ],
        'popular': [_cardJson('tmdb:1', 'Популярный фильм')],
      });
      expect(result.from, '2027-01-01');
      expect(result.days, 7);
      expect(result.episodes.single.showTitle, 'Дом Дракона');
      expect(result.episodes.single.mediaId, 'tvmaze:123');
      expect(result.episodes.single.season, 1);
      expect(result.episodes.single.episode, 2);
      expect(result.episodes.single.name, 'Эпизод');
      expect(result.episodes.single.airdate, '2027-01-03');
      expect(result.episodes.single.airtime, '21:00');
      expect(result.episodes.single.network, 'HBO');
      expect(result.episodes.single.imageUrl, '');
      expect(result.episodes.single.overview, 'Описание');
      expect(result.popular.single.id, 'tmdb:1');
      expect(result.isNotEmpty, isTrue);

      final empty = ScheduleResult.fromJson({});
      expect(empty.from, '');
      expect(empty.days, 0);
      expect(empty.episodes, isEmpty);
      expect(empty.popular, isEmpty);
      expect(empty.isEmpty, isTrue);
    });

    test('scrobble models parse status and omit empty request fields', () {
      final status = ScrobbleStatus.fromJson({
        'enabled': true,
        'providers': [
          {'id': 'trakt', 'configured': true},
          {'id': 'shikimori', 'configured': false},
          'ignored',
        ],
      });
      expect(status.enabled, isTrue);
      expect(status.providers, hasLength(2));
      expect(status.isConfigured('trakt'), isTrue);
      expect(status.isConfigured('shikimori'), isFalse);
      expect(status.isConfigured('unknown'), isFalse);

      final emptyStatus = ScrobbleStatus.fromJson({});
      expect(emptyStatus.enabled, isFalse);
      expect(emptyStatus.providers, isEmpty);

      final full = const ScrobbleRequest(
        provider: 'trakt',
        action: 'stop',
        mediaType: 'series',
        title: 'Дом Дракона',
        year: 2022,
        imdbId: 'tt11198330',
        tmdbId: 94997,
        season: 1,
        episode: 2,
        progress: 42.5,
        duration: 3600,
        shikimoriId: 777,
      ).toJson();
      expect(full, {
        'provider': 'trakt',
        'action': 'stop',
        'media_type': 'series',
        'title': 'Дом Дракона',
        'year': 2022,
        'imdb_id': 'tt11198330',
        'tmdb_id': 94997,
        'season': 1,
        'episode': 2,
        'progress': 42.5,
        'duration': 3600,
        'shikimori_id': 777,
      });

      final minimal = const ScrobbleRequest(
        provider: 'trakt',
        action: 'start',
      ).toJson();
      expect(minimal, {'provider': 'trakt', 'action': 'start'});

      final result = ScrobbleResult.fromJson({
        'provider': 'trakt',
        'sent': true,
        'skipped': false,
        'reason': '',
      });
      expect(result.provider, 'trakt');
      expect(result.sent, isTrue);
      expect(result.skipped, isFalse);
      expect(result.reason, '');

      final skipped = ScrobbleResult.fromJson({
        'provider': 'shikimori',
        'sent': false,
        'skipped': true,
        'reason': 'не настроен',
      });
      expect(skipped.sent, isFalse);
      expect(skipped.skipped, isTrue);
      expect(skipped.reason, 'не настроен');

      final emptyResult = ScrobbleResult.fromJson({});
      expect(emptyResult.provider, '');
      expect(emptyResult.sent, isFalse);
      expect(emptyResult.skipped, isFalse);
    });

    test('SyncPlay models parse rooms, state and capture results', () {
      final state = SyncPlayState.fromJson({
        'media_title': 'Фильм',
        'media_url': 'https://cdn.example/film.m3u8',
        'position_ms': 123.0,
        'is_playing': true,
        'rate': 1.5,
        'action': 'seek',
        'updated_at_ms': '1700',
      });
      expect(state.mediaTitle, 'Фильм');
      expect(state.mediaUrl, 'https://cdn.example/film.m3u8');
      expect(state.positionMs, 123);
      expect(state.isPlaying, isTrue);
      expect(state.rate, 1.5);
      expect(state.action, 'seek');
      expect(state.updatedAtMs, 1700);
      expect(state.toJson(), {
        'media_title': 'Фильм',
        'media_url': 'https://cdn.example/film.m3u8',
        'position_ms': 123,
        'is_playing': true,
        'rate': 1.5,
        'action': 'seek',
        'updated_at_ms': 1700,
      });

      final defaults = SyncPlayState.fromJson({});
      expect(defaults.mediaTitle, '');
      expect(defaults.mediaUrl, '');
      expect(defaults.positionMs, 0);
      expect(defaults.isPlaying, isFalse);
      expect(defaults.rate, 1);
      expect(defaults.action, 'progress');
      expect(defaults.updatedAtMs, 0);

      final room = SyncPlayRoom.fromJson(
        _roomJson(
          version: 3,
          members: 2,
          mediaTitle: 'Фильм',
          mediaUrl: 'https://cdn.example/film.m3u8',
          positionMs: 500,
          isPlaying: true,
          rate: 1,
          action: 'play',
          updatedAtMs: 1234,
        ),
      );
      expect(room.roomId, 'ABC123');
      expect(room.version, 3);
      expect(room.members, 2);
      expect(room.state.mediaTitle, 'Фильм');
      expect(room.state.mediaUrl, 'https://cdn.example/film.m3u8');
      expect(room.state.positionMs, 500);
      expect(room.state.isPlaying, isTrue);
      expect(room.state.rate, 1);
      expect(room.state.action, 'play');
      expect(room.state.updatedAtMs, 1234);
      expect(room.updatedAt, '2027-01-01T00:00:00Z');
      expect(room.expiresAt, '2027-01-01T06:00:00Z');

      final emptyRoom = SyncPlayRoom.fromJson({'room_id': 'X', 'state': null});
      expect(emptyRoom.roomId, 'X');
      expect(emptyRoom.version, 0);
      expect(emptyRoom.members, 0);
      expect(emptyRoom.state.rate, 1);
      expect(emptyRoom.state.action, 'progress');

      final created = SyncPlayCreateResult.fromJson({
        'room': _roomJson(),
        'host_key': 'deadbeef',
      });
      expect(created.room.roomId, 'ABC123');
      expect(created.hostKey, 'deadbeef');

      final joined = SyncPlayJoinResult.fromJson({
        'member_id': 'cafebabe',
        'room': _roomJson(members: 2),
      });
      expect(joined.memberId, 'cafebabe');
      expect(joined.room.members, 2);
    });
  });

  group('OmniHubClient extras', () {
    test('catalogSeasons/catalogVideos send query and parse results', () async {
      final requests = <http.Request>[];
      final mock = MockClient((request) async {
        requests.add(request);
        if (request.url.path == '/api/v1/catalog/seasons') {
          return _json({
            'media_id': request.url.queryParameters['media_id'],
            'source': 'tmdb',
            'seasons': [
              {
                'season_number': 1,
                'name': 'Сезон 1',
                'episode_count': 10,
                'air_date': '2022-08-21',
                'poster_url': 'https://image.example/s1.jpg',
                'episodes': [
                  {
                    'season_number': 1,
                    'episode_number': 1,
                    'name': 'Наследник',
                    'overview': 'Пилот',
                    'air_date': '2022-08-21',
                    'still_url': 'https://image.example/e1.jpg',
                    'runtime': 62,
                    'rating': 8.1,
                  },
                ],
              },
            ],
          });
        }
        if (request.url.path == '/api/v1/catalog/videos') {
          return _json({
            'media_id': request.url.queryParameters['media_id'],
            'videos': [
              {
                'key': 'abc',
                'name': 'Трейлер',
                'site': 'YouTube',
                'type': 'Trailer',
                'official': true,
                'language': 'ru',
                'published_at': '2022-05-05T00:00:00Z',
              },
            ],
          });
        }
        return _json({'error': 'нет маршрута'}, status: 404);
      });
      final client = OmniHubClient(client: mock);

      final seasons = await client.catalogSeasons(
        _settings,
        mediaId: 'tmdb:94997',
        season: 1,
        profileType: 'kids',
      );
      final seasonRequest = requests.single;
      expect(seasonRequest.method, 'GET');
      expect(seasonRequest.url.path, '/api/v1/catalog/seasons');
      expect(seasonRequest.url.queryParameters, {
        'media_id': 'tmdb:94997',
        'season': '1',
        'profile_type': 'kids',
      });
      expect(seasonRequest.headers['authorization'], 'Bearer hub-token');
      expect(seasonRequest.headers['accept'], 'application/json');
      expect(seasons.single.seasonNumber, 1);
      expect(seasons.single.name, 'Сезон 1');
      expect(seasons.single.episodeCount, 10);
      expect(seasons.single.episodes.single.name, 'Наследник');
      expect(seasons.single.episodes.single.runtime, 62);
      expect(seasons.single.episodes.single.rating, 8.1);

      await client.catalogSeasons(_settings, mediaId: 'tmdb:94997');
      expect(requests.last.url.queryParameters, {
        'media_id': 'tmdb:94997',
        'profile_type': 'standard',
      });
      expect(requests.last.url.queryParameters.containsKey('season'), isFalse);

      final videos = await client.catalogVideos(
        _settings,
        mediaId: 'tmdb:94997',
        title: ' Дом Дракона ',
        year: 2022,
        mediaType: 'series',
        profileType: 'standard',
      );
      final videoRequest = requests.last;
      expect(videoRequest.url.path, '/api/v1/catalog/videos');
      expect(videoRequest.url.queryParameters, {
        'media_id': 'tmdb:94997',
        'profile_type': 'standard',
        'title': 'Дом Дракона',
        'year': '2022',
        'media_type': 'series',
      });
      expect(videos.single.key, 'abc');
      expect(videos.single.name, 'Трейлер');
      expect(videos.single.site, 'YouTube');
      expect(videos.single.type, 'Trailer');
      expect(videos.single.official, isTrue);
      expect(videos.single.language, 'ru');
      expect(videos.single.publishedAt, '2022-05-05T00:00:00Z');

      await client.catalogVideos(_settings, mediaId: 'tmdb:94997');
      expect(requests.last.url.queryParameters, {
        'media_id': 'tmdb:94997',
        'profile_type': 'standard',
      });
    });

    test('searchPeople/personWorks send query and parse results', () async {
      final requests = <http.Request>[];
      final mock = MockClient((request) async {
        requests.add(request);
        if (request.url.path != '/api/v1/catalog/people') {
          return _json({'error': 'нет маршрута'}, status: 404);
        }
        if (request.url.queryParameters.containsKey('id')) {
          return _json({
            'person': {
              'id': 525,
              'name': 'Кристофер Нолан',
              'profile_url': 'https://image.example/nolan.jpg',
              'known_for_department': 'Directing',
              'known_for': ['Интерстеллар'],
            },
            'items': [_cardJson('tmdb:1', 'Интерстеллар')],
            'total': 1,
          });
        }
        return _json({
          'people': [
            {
              'id': 525,
              'name': 'Кристофер Нолан',
              'profile_url': 'https://image.example/nolan.jpg',
              'known_for_department': 'Directing',
              'known_for': ['Интерстеллар', 'Начало'],
            },
          ],
          'total': 1,
        });
      });
      final client = OmniHubClient(client: mock);

      final people = await client.searchPeople(
        _settings,
        query: '  Нолан ',
        limit: 50,
        profileType: 'standard',
      );
      final peopleRequest = requests.last;
      expect(peopleRequest.method, 'GET');
      expect(peopleRequest.url.path, '/api/v1/catalog/people');
      expect(peopleRequest.url.queryParameters, {
        'q': 'Нолан',
        'limit': '20',
        'profile_type': 'standard',
      });
      expect(people.single.id, 525);
      expect(people.single.name, 'Кристофер Нолан');
      expect(people.single.profileUrl, 'https://image.example/nolan.jpg');
      expect(people.single.knownForDepartment, 'Directing');
      expect(people.single.knownFor, ['Интерстеллар', 'Начало']);

      await client.searchPeople(_settings, query: 'Нолан', limit: 0);
      expect(requests.last.url.queryParameters['limit'], '1');

      final works = await client.personWorks(
        _settings,
        personId: 525,
        limit: 40,
        profileType: 'standard',
      );
      final worksRequest = requests.last;
      expect(worksRequest.url.path, '/api/v1/catalog/people');
      expect(worksRequest.url.queryParameters, {
        'id': '525',
        'limit': '30',
        'profile_type': 'standard',
      });
      expect(works.person?.name, 'Кристофер Нолан');
      expect(works.items.single.id, 'tmdb:1');
    });

    test('catalogSchedule posts shows and parses episodes/popular', () async {
      late http.Request sent;
      final mock = MockClient((request) async {
        sent = request;
        if (request.url.path != '/api/v1/catalog/schedule') {
          return _json({'error': 'нет маршрута'}, status: 404);
        }
        return _json({
          'from': '2027-01-01',
          'days': 14,
          'episodes': [
            {
              'show_title': 'Дом Дракона',
              'media_id': 'tvmaze:123',
              'season': 2,
              'episode': 3,
              'name': 'Эпизод',
              'airdate': '2027-01-03',
              'airtime': '21:00',
              'network': 'HBO',
              'image_url': 'https://image.example/ep.jpg',
              'overview': 'Описание',
            },
          ],
          'popular': [_cardJson('tmdb:1', 'Популярный фильм')],
        });
      });
      final client = OmniHubClient(client: mock);

      final result = await client.catalogSchedule(
        _settings,
        shows: const [
          ScheduleShowRequest(
            title: 'Дом Дракона',
            year: 2022,
            mediaId: 'tmdb:94997',
          ),
          ScheduleShowRequest(title: 'Без года'),
        ],
        days: 14,
        profileType: 'kids',
      );
      expect(sent.method, 'POST');
      expect(sent.url.path, '/api/v1/catalog/schedule');
      expect(sent.headers['authorization'], 'Bearer hub-token');
      expect(sent.headers['content-type'], contains('application/json'));
      expect(jsonDecode(sent.body), {
        'shows': [
          {'title': 'Дом Дракона', 'year': 2022, 'media_id': 'tmdb:94997'},
          {'title': 'Без года'},
        ],
        'days': 14,
        'profile_type': 'kids',
      });
      expect(result.from, '2027-01-01');
      expect(result.days, 14);
      expect(result.episodes.single.showTitle, 'Дом Дракона');
      expect(result.episodes.single.season, 2);
      expect(result.episodes.single.episode, 3);
      expect(result.popular.single.title, 'Популярный фильм');
    });

    test('scrobble status is fetched and report body is sent', () async {
      final requests = <http.Request>[];
      final mock = MockClient((request) async {
        requests.add(request);
        if (request.url.path == '/api/v1/scrobble/status') {
          return _json({
            'enabled': true,
            'providers': [
              {'id': 'trakt', 'configured': true},
              {'id': 'shikimori', 'configured': false},
            ],
          });
        }
        if (request.url.path == '/api/v1/scrobble') {
          return _json({
            'provider': 'trakt',
            'sent': true,
            'skipped': false,
            'reason': '',
          });
        }
        return _json({'error': 'нет маршрута'}, status: 404);
      });
      final client = OmniHubClient(client: mock);

      final status = await client.scrobbleStatus(_settings);
      expect(requests.last.method, 'GET');
      expect(requests.last.url.path, '/api/v1/scrobble/status');
      expect(requests.last.headers['authorization'], 'Bearer hub-token');
      expect(status.enabled, isTrue);
      expect(status.providers, hasLength(2));
      expect(status.isConfigured('trakt'), isTrue);

      final result = await client.scrobble(
        _settings,
        const ScrobbleRequest(
          provider: 'trakt',
          action: 'stop',
          mediaType: 'movie',
          title: 'Матрица',
          year: 1999,
          imdbId: 'tt0133093',
          tmdbId: 603,
          progress: 93.5,
          duration: 136,
        ),
      );
      final post = requests.last;
      expect(post.method, 'POST');
      expect(post.url.path, '/api/v1/scrobble');
      expect(post.headers['content-type'], contains('application/json'));
      expect(jsonDecode(post.body), {
        'provider': 'trakt',
        'action': 'stop',
        'media_type': 'movie',
        'title': 'Матрица',
        'year': 1999,
        'imdb_id': 'tt0133093',
        'tmdb_id': 603,
        'progress': 93.5,
        'duration': 136,
      });
      expect(result.provider, 'trakt');
      expect(result.sent, isTrue);
      expect(result.skipped, isFalse);
    });

    test('SyncPlay client methods send bodies and parse room views', () async {
      final requests = <http.Request>[];
      final mock = MockClient((request) async {
        requests.add(request);
        final path = request.url.path;
        if (path == '/api/v1/syncplay/rooms' && request.method == 'POST') {
          return _json({'room': _roomJson(), 'host_key': 'host-key-1'});
        }
        if (path == '/api/v1/syncplay/rooms/ABC123/join') {
          return _json({
            'member_id': 'member-1',
            'room': _roomJson(members: 2),
          });
        }
        if (path == '/api/v1/syncplay/rooms/ABC123' &&
            request.method == 'GET') {
          return _json(
            _roomJson(
              version: 4,
              members: 2,
              mediaTitle: 'Матрица',
              mediaUrl: 'https://cdn.example/matrix.m3u8',
              positionMs: 42000,
              isPlaying: true,
              rate: 1.25,
              action: 'play',
              updatedAtMs: 1700000000000,
            ),
          );
        }
        if (path == '/api/v1/syncplay/rooms/ABC123/state') {
          return _json(
            _roomJson(
              version: 5,
              members: 2,
              mediaTitle: 'Матрица',
              mediaUrl: 'https://cdn.example/matrix.m3u8',
              positionMs: 50000,
              isPlaying: false,
              rate: 1,
              action: 'pause',
              updatedAtMs: 1700000001000,
            ),
          );
        }
        if (path == '/api/v1/syncplay/rooms/ABC123/leave') {
          return _json({'left': true});
        }
        if (path == '/api/v1/syncplay/rooms/ABC123' &&
            request.method == 'DELETE') {
          return _json({'deleted': true});
        }
        return _json({'error': 'нет маршрута'}, status: 404);
      });
      final client = OmniHubClient(client: mock);

      final created = await client.createSyncPlayRoom(
        _settings,
        hostName: ' Хост ',
      );
      final createRequest = requests.last;
      expect(createRequest.method, 'POST');
      expect(createRequest.url.path, '/api/v1/syncplay/rooms');
      expect(
        createRequest.headers['content-type'],
        contains('application/json'),
      );
      expect(jsonDecode(createRequest.body), {'host_name': 'Хост'});
      expect(created.room.roomId, 'ABC123');
      expect(created.hostKey, 'host-key-1');

      final joined = await client.joinSyncPlayRoom(
        _settings,
        roomId: 'ABC123',
        name: ' Гость ',
      );
      final joinRequest = requests.last;
      expect(joinRequest.method, 'POST');
      expect(joinRequest.url.path, '/api/v1/syncplay/rooms/ABC123/join');
      expect(jsonDecode(joinRequest.body), {'name': 'Гость'});
      expect(joined.memberId, 'member-1');
      expect(joined.room.members, 2);

      final room = await client.getSyncPlayRoom(
        _settings,
        roomId: 'ABC123',
        memberId: 'member-1',
      );
      final getRequest = requests.last;
      expect(getRequest.method, 'GET');
      expect(getRequest.url.path, '/api/v1/syncplay/rooms/ABC123');
      expect(getRequest.url.queryParameters, {'member_id': 'member-1'});
      expect(room.roomId, 'ABC123');
      expect(room.version, 4);
      expect(room.members, 2);
      expect(room.state.mediaTitle, 'Матрица');
      expect(room.state.mediaUrl, 'https://cdn.example/matrix.m3u8');
      expect(room.state.positionMs, 42000);
      expect(room.state.isPlaying, isTrue);
      expect(room.state.rate, 1.25);
      expect(room.state.action, 'play');
      expect(room.state.updatedAtMs, 1700000000000);
      expect(room.updatedAt, '2027-01-01T00:00:00Z');
      expect(room.expiresAt, '2027-01-01T06:00:00Z');

      await client.getSyncPlayRoom(_settings, roomId: 'ABC123');
      expect(requests.last.url.queryParameters, isEmpty);

      final updated = await client.updateSyncPlayState(
        _settings,
        roomId: 'ABC123',
        hostKey: 'host-key-1',
        state: const SyncPlayState(
          mediaTitle: 'Матрица',
          mediaUrl: 'https://cdn.example/matrix.m3u8',
          positionMs: 50000,
          isPlaying: false,
          rate: 1,
          action: 'pause',
          updatedAtMs: 123,
        ),
      );
      final stateRequest = requests.last;
      expect(stateRequest.method, 'POST');
      expect(stateRequest.url.path, '/api/v1/syncplay/rooms/ABC123/state');
      expect(jsonDecode(stateRequest.body), {
        'host_key': 'host-key-1',
        'media_title': 'Матрица',
        'media_url': 'https://cdn.example/matrix.m3u8',
        'position_ms': 50000,
        'is_playing': false,
        'rate': 1.0,
        'action': 'pause',
      });
      expect(updated.version, 5);
      expect(updated.state.positionMs, 50000);
      expect(updated.state.isPlaying, isFalse);

      final left = await client.leaveSyncPlayRoom(
        _settings,
        roomId: 'ABC123',
        memberId: 'member-1',
      );
      final leaveRequest = requests.last;
      expect(leaveRequest.method, 'POST');
      expect(leaveRequest.url.path, '/api/v1/syncplay/rooms/ABC123/leave');
      expect(jsonDecode(leaveRequest.body), {'member_id': 'member-1'});
      expect(left, isTrue);

      final deleted = await client.deleteSyncPlayRoom(
        _settings,
        roomId: 'ABC123',
        hostKey: 'host-key-1',
      );
      final deleteRequest = requests.last;
      expect(deleteRequest.method, 'DELETE');
      expect(deleteRequest.url.path, '/api/v1/syncplay/rooms/ABC123');
      expect(
        deleteRequest.headers['content-type'],
        contains('application/json'),
      );
      expect(jsonDecode(deleteRequest.body), {'host_key': 'host-key-1'});
      expect(deleted, isTrue);
    });

    test('client maps HTTP errors to HubApiException messages', () async {
      final errorClient = OmniHubClient(
        client: MockClient(
          (request) async => _json({'error': 'Сезоны недоступны'}, status: 503),
        ),
      );
      await expectLater(
        () => errorClient.catalogSeasons(_settings, mediaId: 'tmdb:1'),
        throwsA(
          isA<HubApiException>()
              .having((e) => e.message, 'message', 'Сезоны недоступны')
              .having((e) => e.statusCode, 'statusCode', 503),
        ),
      );

      final fallbackClient = OmniHubClient(
        client: MockClient((request) async => http.Response('oops', 500)),
      );
      await expectLater(
        () => fallbackClient.catalogVideos(_settings, mediaId: 'tmdb:1'),
        throwsA(
          isA<HubApiException>().having(
            (e) => e.message,
            'message',
            'Не удалось загрузить трейлеры и видео',
          ),
        ),
      );
    });
  });

  group('CatalogController extras', () {
    test(
      'loadSeasons caches, supports force and returns cache on error',
      () async {
        var seasonRequests = 0;
        var failSeasons = false;
        final mock = MockClient((request) async {
          final path = request.url.path;
          if (path == '/api/v1/localization/config') {
            return _localizationConfig();
          }
          if (path == '/api/v1/catalog/home') {
            return _json({'shelves': []});
          }
          if (path == '/api/v1/catalog/seasons') {
            seasonRequests++;
            if (failSeasons) {
              return _json({'error': 'Сезоны недоступны'}, status: 500);
            }
            return _json({
              'media_id': request.url.queryParameters['media_id'],
              'source': 'tmdb',
              'seasons': [
                {
                  'season_number': 1,
                  'name': 'Сезон 1',
                  'episode_count': 10,
                  'episodes': [
                    {
                      'season_number': 1,
                      'episode_number': 1,
                      'name': 'Пилот',
                      'runtime': 62,
                      'rating': 8.1,
                    },
                  ],
                },
              ],
            });
          }
          return _json({'error': 'нет маршрута'}, status: 404);
        });
        final (hub, catalog) = await _makeControllers(mock);
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });
        const card = MediaCard(
          id: 'tmdb:94997',
          mediaType: 'series',
          category: 'series',
          title: 'Дом Дракона',
        );

        final first = await catalog.loadSeasons(card, season: 1);
        expect(seasonRequests, 1);
        expect(first.single.name, 'Сезон 1');
        expect(first.single.episodes.single.name, 'Пилот');

        final second = await catalog.loadSeasons(card, season: 1);
        expect(seasonRequests, 1);
        expect(second, same(first));

        await catalog.loadSeasons(card);
        expect(seasonRequests, 2);

        failSeasons = true;
        final fallback = await catalog.loadSeasons(
          card,
          season: 1,
          force: true,
        );
        expect(seasonRequests, 3);
        expect(fallback, same(first));

        const otherCard = MediaCard(
          id: 'tmdb:1',
          mediaType: 'series',
          category: 'series',
          title: 'Другой сериал',
        );
        await expectLater(
          () => catalog.loadSeasons(otherCard, season: 1),
          throwsA(
            isA<HubApiException>().having(
              (e) => e.message,
              'message',
              'Сезоны недоступны',
            ),
          ),
        );
        expect(seasonRequests, 4);

        failSeasons = false;
        await catalog.setProfile('kids');
        final kidsSeasons = await catalog.loadSeasons(card, season: 1);
        expect(seasonRequests, 5);
        expect(kidsSeasons.single.name, 'Сезон 1');
      },
    );

    test(
      'loadVideos caches, returns cache on error and resets on hub change',
      () async {
        var videoRequests = 0;
        var failVideos = false;
        final requests = <http.Request>[];
        final mock = MockClient((request) async {
          requests.add(request);
          final path = request.url.path;
          if (path == '/api/v1/localization/config') {
            return _localizationConfig();
          }
          if (path == '/api/v1/catalog/home') {
            return _json({'shelves': []});
          }
          if (path == '/api/v1/catalog/videos') {
            videoRequests++;
            if (failVideos) {
              return _json({'error': 'Трейлеры недоступны'}, status: 500);
            }
            return _json({
              'media_id': request.url.queryParameters['media_id'],
              'videos': [
                {
                  'key': 'abc',
                  'name': 'Трейлер',
                  'site': 'YouTube',
                  'type': 'Trailer',
                  'official': true,
                  'language': 'ru',
                },
              ],
            });
          }
          return _json({'error': 'нет маршрута'}, status: 404);
        });
        final (hub, catalog) = await _makeControllers(mock);
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });
        const card = MediaCard(
          id: 'tmdb:94997',
          mediaType: 'series',
          category: 'series',
          title: 'Дом Дракона',
          year: 2022,
        );

        final first = await catalog.loadVideos(card);
        expect(videoRequests, 1);
        final videoRequest = requests.last;
        expect(videoRequest.url.path, '/api/v1/catalog/videos');
        expect(videoRequest.url.queryParameters, {
          'media_id': 'tmdb:94997',
          'profile_type': 'standard',
          'title': 'Дом Дракона',
          'year': '2022',
          'media_type': 'series',
        });
        expect(first.single.key, 'abc');

        final second = await catalog.loadVideos(card);
        expect(videoRequests, 1);
        expect(second, same(first));

        failVideos = true;
        final fallback = await catalog.loadVideos(card, force: true);
        expect(videoRequests, 2);
        expect(fallback, same(first));

        const otherCard = MediaCard(
          id: 'tmdb:2',
          mediaType: 'movie',
          category: 'movies',
          title: 'Другой фильм',
        );
        await expectLater(
          () => catalog.loadVideos(otherCard),
          throwsA(
            isA<HubApiException>().having(
              (e) => e.message,
              'message',
              'Трейлеры недоступны',
            ),
          ),
        );
        expect(videoRequests, 3);

        failVideos = false;
        hub.settings = _settings.copyWith(token: 'new-token');
        hub.notifyListeners();
        await Future<void>.delayed(Duration.zero);
        final refreshed = await catalog.loadVideos(card);
        expect(videoRequests, 4);
        final refreshedRequest = requests
            .where((r) => r.url.path == '/api/v1/catalog/videos')
            .last;
        expect(refreshedRequest.headers['authorization'], 'Bearer new-token');
        expect(refreshed.single.name, 'Трейлер');
      },
    );

    test(
      'searchPeople and loadPersonWorks validate, cache and skip kids',
      () async {
        var peopleRequests = 0;
        var failPeople = false;
        final requests = <http.Request>[];
        final mock = MockClient((request) async {
          requests.add(request);
          final path = request.url.path;
          if (path == '/api/v1/localization/config') {
            return _localizationConfig();
          }
          if (path == '/api/v1/catalog/home') {
            return _json({'shelves': []});
          }
          if (path == '/api/v1/catalog/people') {
            peopleRequests++;
            if (failPeople) {
              return _json({'error': 'Поиск людей недоступен'}, status: 500);
            }
            if (request.url.queryParameters.containsKey('id')) {
              return _json({
                'person': {
                  'id': 525,
                  'name': 'Кристофер Нолан',
                  'known_for_department': 'Directing',
                },
                'items': [_cardJson('tmdb:1', 'Интерстеллар')],
                'total': 1,
              });
            }
            return _json({
              'people': [
                {
                  'id': 525,
                  'name': 'Кристофер Нолан',
                  'known_for': ['Интерстеллар'],
                },
              ],
              'total': 1,
            });
          }
          return _json({'error': 'нет маршрута'}, status: 404);
        });
        final (hub, catalog) = await _makeControllers(mock);
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });

        expect(await catalog.searchPeople('   '), isEmpty);
        expect(peopleRequests, 0);

        final people = await catalog.searchPeople('  Нолан ', limit: 5);
        expect(peopleRequests, 1);
        expect(requests.last.url.queryParameters, {
          'q': 'Нолан',
          'limit': '5',
          'profile_type': 'standard',
        });
        expect(people.single.name, 'Кристофер Нолан');

        final works = await catalog.loadPersonWorks(525, limit: 6);
        expect(peopleRequests, 2);
        expect(requests.last.url.queryParameters, {
          'id': '525',
          'limit': '6',
          'profile_type': 'standard',
        });
        expect(works.person?.name, 'Кристофер Нолан');
        expect(works.items.single.title, 'Интерстеллар');

        final cached = await catalog.loadPersonWorks(525);
        expect(peopleRequests, 2);
        expect(cached, same(works));

        failPeople = true;
        await expectLater(
          () => catalog.searchPeople('Нолан'),
          throwsA(
            isA<HubApiException>().having(
              (e) => e.message,
              'message',
              'Поиск людей недоступен',
            ),
          ),
        );
        expect(peopleRequests, 3);

        await catalog.setProfile('kids');
        failPeople = false;
        expect(await catalog.searchPeople('Нолан'), isEmpty);
        final kidsWorks = await catalog.loadPersonWorks(525);
        expect(kidsWorks.isEmpty, isTrue);
        expect(peopleRequests, 3);
      },
    );

    test('loadSchedule maps up to 30 shows and requires connection', () async {
      final scheduleBodies = <Map<String, dynamic>>[];
      var failSchedule = false;
      final mock = MockClient((request) async {
        final path = request.url.path;
        if (path == '/api/v1/localization/config') {
          return _localizationConfig();
        }
        if (path == '/api/v1/catalog/home') {
          return _json({'shelves': []});
        }
        if (path == '/api/v1/catalog/schedule') {
          if (failSchedule) {
            return _json({'error': 'Расписание недоступно'}, status: 500);
          }
          scheduleBodies.add(jsonDecode(request.body) as Map<String, dynamic>);
          return _json({
            'from': '2027-01-01',
            'days': 14,
            'episodes': [
              {
                'show_title': 'Шоу 1',
                'media_id': 'tvmaze:1',
                'season': 1,
                'episode': 2,
                'name': 'Эпизод',
                'airdate': '2027-01-03',
                'airtime': '21:00',
                'network': 'HBO',
              },
            ],
            'popular': [_cardJson('tmdb:1', 'Популярный фильм')],
          });
        }
        return _json({'error': 'нет маршрута'}, status: 404);
      });
      final (hub, catalog) = await _makeControllers(mock);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });

      final shows = List<MediaCard>.generate(
        32,
        (index) => MediaCard(
          id: 'tmdb:${index + 1}',
          mediaType: 'series',
          category: 'series',
          title: ' Шоу ${index + 1} ',
          year: 2000 + index + 1,
        ),
      );
      final result = await catalog.loadSchedule(shows, days: 14);
      expect(scheduleBodies, hasLength(1));
      final body = scheduleBodies.single;
      expect(body['days'], 14);
      expect(body['profile_type'], 'standard');
      final sentShows = body['shows'] as List;
      expect(sentShows, hasLength(30));
      expect(sentShows.first, {
        'title': 'Шоу 1',
        'year': 2001,
        'media_id': 'tmdb:1',
      });
      expect(sentShows.last, {
        'title': 'Шоу 30',
        'year': 2030,
        'media_id': 'tmdb:30',
      });
      expect(result.from, '2027-01-01');
      expect(result.episodes.single.name, 'Эпизод');
      expect(result.popular.single.title, 'Популярный фильм');

      failSchedule = true;
      await expectLater(
        () => catalog.loadSchedule(shows),
        throwsA(
          isA<HubApiException>().having(
            (e) => e.message,
            'message',
            'Расписание недоступно',
          ),
        ),
      );

      const unconfigured = HubSettings(baseUrl: 'http://hub.example:8080');
      final (offlineHub, offlineCatalog) = await _makeControllers(
        MockClient(
          (request) async =>
              _json({'error': 'не должно вызываться'}, status: 500),
        ),
        settings: unconfigured,
      );
      addTearDown(() {
        offlineCatalog.dispose();
        offlineHub.dispose();
      });
      await expectLater(
        () => offlineCatalog.loadSchedule(shows),
        throwsA(
          isA<HubApiException>()
              .having((e) => e.statusCode, 'statusCode', 0)
              .having(
                (e) => e.message,
                'message',
                'Сначала настройте подключение к Hub',
              ),
        ),
      );
      await expectLater(
        () => offlineCatalog.loadSeasons(shows.first),
        throwsA(
          isA<HubApiException>().having(
            (e) => e.message,
            'message',
            'Сначала настройте подключение к Hub',
          ),
        ),
      );
    });

    test('trailerRequest builds non-history playback request and fails soft', () async {
      var resolveMode = 'ok';
      final resolveBodies = <Map<String, dynamic>>[];
      final mock = MockClient((request) async {
        final path = request.url.path;
        if (path == '/api/v1/localization/config') {
          return _localizationConfig();
        }
        if (path == '/api/v1/catalog/home') {
          return _json({'shelves': []});
        }
        if (path == '/api/v1/streams/resolve') {
          resolveBodies.add(jsonDecode(request.body) as Map<String, dynamic>);
          if (resolveMode == 'error') {
            return _json({'error': 'Источники недоступны'}, status: 503);
          }
          if (resolveMode == 'empty') return _json([]);
          final torrent = {
            'source_id': 'yts:trailer',
            'provider_name': 'yts',
            'source_type': 'torrent',
            'title': 'Торрент',
            'quality': '1080p',
            'play_url':
                'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            'magnet_uri':
                'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          };
          if (resolveMode == 'torrentOnly') return _json([torrent]);
          return _json([
            torrent,
            {
              'source_id': 'youtube:abc',
              'provider_name': 'youtube',
              'source_type': 'mp4',
              'title': 'Трейлер 1080p',
              'quality': '1080p',
              'play_url': 'https://cdn.example/trailer.mp4',
              'headers': {'Referer': 'https://www.youtube.com/'},
              'health_score': 77,
            },
          ]);
        }
        return _json({'error': 'нет маршрута'}, status: 404);
      });
      final (hub, catalog) = await _makeControllers(mock);
      addTearDown(() {
        catalog.dispose();
        hub.dispose();
      });

      const card = MediaCard(
        id: 'tmdb:94997',
        mediaType: 'series',
        category: 'series',
        title: 'Дом Дракона',
        posterUrl: 'https://image.example/poster.jpg',
        backdropUrl: 'https://image.example/backdrop.jpg',
        year: 2022,
      );
      const video = MediaVideo(
        key: 'abc',
        name: 'Официальный трейлер',
        site: 'YouTube',
        type: 'Trailer',
      );

      final request = await catalog.trailerRequest(card, video);
      expect(request, isNotNull);
      expect(resolveBodies, hasLength(1));
      expect(resolveBodies.single, {
        'media_id': 'youtube:abc',
        'title': 'Официальный трейлер',
        'profile_type': 'standard',
        'category': 'series',
      });
      expect(request!.card.id, 'trailer:abc');
      expect(request.card.title, 'Дом Дракона — трейлер');
      expect(request.card.mediaType, 'series');
      expect(request.card.category, 'series');
      expect(request.card.posterUrl, 'https://image.example/poster.jpg');
      expect(request.card.backdropUrl, 'https://image.example/backdrop.jpg');
      expect(request.card.year, 2022);
      expect(request.sources, hasLength(1));
      final source = request.sources.single;
      expect(source.sourceId, 'youtube:abc');
      expect(source.providerName, 'youtube');
      expect(source.sourceType, 'mp4');
      expect(source.playUrl, 'https://cdn.example/trailer.mp4');
      expect(source.headers, {'Referer': 'https://www.youtube.com/'});
      expect(source.healthScore, 77);
      expect(source.isTorrent, isFalse);
      expect(request.initialIndex, 0);
      expect(request.season, 0);
      expect(request.episode, 0);
      expect(request.profileType, 'standard');
      expect(request.saveHistory, isFalse);
      expect(request.autoLocalize, isFalse);

      const cardWithoutCategory = MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: '',
        title: 'Фильм',
      );
      final fallbackRequest = await catalog.trailerRequest(
        cardWithoutCategory,
        video,
      );
      expect(fallbackRequest, isNotNull);
      expect(resolveBodies.last['category'], 'movies');

      resolveMode = 'empty';
      expect(await catalog.trailerRequest(card, video), isNull);
      resolveMode = 'torrentOnly';
      expect(await catalog.trailerRequest(card, video), isNull);
      resolveMode = 'error';
      expect(await catalog.trailerRequest(card, video), isNull);
      expect(
        await catalog.trailerRequest(card, const MediaVideo(key: '  ')),
        isNull,
      );

      final requestsBeforeKids = resolveBodies.length;
      await catalog.setProfile('kids');
      expect(await catalog.trailerRequest(card, video), isNull);
      expect(resolveBodies.length, requestsBeforeKids);
    });

    test(
      'kids profile skips trailers, people and person works over network',
      () async {
        var networkRequests = 0;
        final mock = MockClient((request) async {
          final path = request.url.path;
          if (path == '/api/v1/localization/config') {
            return _localizationConfig();
          }
          if (path == '/api/v1/catalog/home') {
            return _json({'shelves': []});
          }
          networkRequests++;
          return _json({'error': 'не должно вызываться'}, status: 500);
        });
        final (hub, catalog) = await _makeControllers(
          mock,
          initialProfileType: 'kids',
        );
        addTearDown(() {
          catalog.dispose();
          hub.dispose();
        });
        const card = MediaCard(
          id: 'tmdb:1',
          mediaType: 'movie',
          category: 'movies',
          title: 'Детский фильм',
        );
        const video = MediaVideo(key: 'abc', name: 'Трейлер');

        expect(await catalog.loadVideos(card), isEmpty);
        expect(await catalog.searchPeople('Нолан'), isEmpty);
        final works = await catalog.loadPersonWorks(525);
        expect(works.isEmpty, isTrue);
        expect(await catalog.trailerRequest(card, video), isNull);
        expect(networkRequests, 0);
      },
    );
  });
}
