import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/features/localization/localization_models.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

http.Response _json(Object? body, {int status = 200}) => http.Response(
  jsonEncode(body),
  status,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

void main() {
  group('SkipMarkers models', () {
    test('SkipSegment parses optional category and defaults to empty', () {
      final withCategory = SkipSegment.fromJson({
        'start_ms': 1500,
        'end_ms': 4500,
        'category': ' intro ',
      });
      expect(withCategory.start, const Duration(milliseconds: 1500));
      expect(withCategory.end, const Duration(milliseconds: 4500));
      expect(withCategory.category, 'intro');

      final minimal = SkipSegment.fromJson({'start_ms': 100});
      expect(minimal.category, '');
      expect(minimal.end, isNull);
      expect(minimal.contains(const Duration(milliseconds: 100)), isTrue);
    });

    test('SkipMarkers parses intro, credits and segments and isEmpty considers all', () {
      final full = SkipMarkers.fromJson({
        'type': 'intro',
        'intro': [
          {'start_ms': 0, 'end_ms': 5000, 'category': 'intro'},
        ],
        'credits': [
          {'start_ms': 600000, 'category': 'credits'},
        ],
        'segments': [
          {'start_ms': 1000, 'end_ms': 2000, 'category': 'recap'},
          {'start_ms': 2000, 'end_ms': 3000, 'category': 'preview'},
        ],
      });
      expect(full.type, 'intro');
      expect(full.intro.single.category, 'intro');
      expect(full.credits.single.category, 'credits');
      expect(full.segments, hasLength(2));
      expect(full.segments.first.category, 'recap');
      expect(full.isEmpty, isFalse);

      final segmentsOnly = SkipMarkers.fromJson({
        'segments': [
          {'start_ms': 10, 'end_ms': 20, 'category': 'outro'},
        ],
      });
      expect(segmentsOnly.isEmpty, isFalse);
      expect(segmentsOnly.intro, isEmpty);
      expect(segmentsOnly.credits, isEmpty);

      final empty = SkipMarkers.fromJson({});
      expect(empty.isEmpty, isTrue);
      expect(empty.segments, isEmpty);
      expect(empty.type, '');
    });
  });

  group('OmniHubClient introMarkers', () {
    test('sends extended query parameters and parses segments', () async {
      Uri? capturedUri;
      final mock = MockClient((request) async {
        capturedUri = request.url;
        expect(request.headers['X-Omni-Profile'], 'kids-scope');
        return _json({
          'type': 'intro',
          'intro': [
            {'start_ms': 1000, 'end_ms': 5000, 'category': 'intro'},
          ],
          'credits': [
            {'start_ms': 1200000, 'end_ms': 1300000, 'category': 'credits'},
          ],
          'segments': [
            {'start_ms': 200, 'end_ms': 400, 'category': 'recap'},
          ],
        });
      });
      final client = OmniHubClient(client: mock)..setProfileToken('kids-scope');
      final markers = await client.introMarkers(
        _settings,
        imdbId: ' tt1234567 ',
        tmdbId: 603,
        malId: 21,
        season: 2,
        episode: 5,
        episodeLength: 1440,
        youtubeId: ' dQw4w9WgXcQ ',
        categories: ['intro', ' recap ', 'intro', ''],
      );
      expect(capturedUri, isNotNull);
      expect(capturedUri!.path, '/api/v1/intro/markers');
      expect(capturedUri!.queryParameters, {
        'imdb_id': 'tt1234567',
        'tmdb_id': '603',
        'mal_id': '21',
        'season': '2',
        'episode': '5',
        'episode_length': '1440',
        'youtube_id': 'dQw4w9WgXcQ',
        'categories': 'intro,recap',
      });
      expect(markers.intro, hasLength(1));
      expect(markers.intro.single.category, 'intro');
      expect(
        markers.credits.single.start,
        const Duration(milliseconds: 1200000),
      );
      expect(markers.segments, hasLength(1));
      expect(markers.segments.single.category, 'recap');
      expect(markers.isEmpty, isFalse);
    });

    test(
      'legacy call omits new optional parameters and honours enabled=false',
      () async {
        Uri? capturedUri;
        final mock = MockClient((request) async {
          capturedUri = request.url;
          return _json({'enabled': false, 'segments': []});
        });
        final client = OmniHubClient(client: mock);
        final markers = await client.introMarkers(
          _settings,
          imdbId: 'tt1',
          tmdbId: 10,
          season: 1,
          episode: 2,
        );
        expect(capturedUri!.queryParameters, {
          'imdb_id': 'tt1',
          'tmdb_id': '10',
          'season': '1',
          'episode': '2',
        });
        expect(markers.isEmpty, isTrue);

        // Zero/empty extended params are never sent.
        Uri? minimalUri;
        final minimal = OmniHubClient(
          client: MockClient((request) async {
            minimalUri = request.url;
            return _json({});
          }),
        );
        await minimal.introMarkers(
          _settings,
          malId: 0,
          episodeLength: 0,
          youtubeId: '  ',
          categories: [' ', ''],
        );
        expect(minimalUri!.queryParameters, isEmpty);
      },
    );

    test(
      'maps non-200 errors to HubApiException with server message',
      () async {
        final client = OmniHubClient(
          client: MockClient(
            (_) async =>
                _json({'error': 'Провайдер маркеров недоступен'}, status: 502),
          ),
        );
        await expectLater(
          client.introMarkers(_settings, imdbId: 'tt1'),
          throwsA(
            isA<HubApiException>()
                .having(
                  (e) => e.message,
                  'message',
                  'Провайдер маркеров недоступен',
                )
                .having((e) => e.statusCode, 'statusCode', 502),
          ),
        );
      },
    );
  });

  group('OmniHubClient IPTV search / AceStream', () {
    test(
      'searchPrograms queries EPG and parses items with optional fields',
      () async {
        Uri? capturedUri;
        final mock = MockClient((request) async {
          capturedUri = request.url;
          expect(request.method, 'GET');
          expect(request.headers['Authorization'], 'Bearer hub-token');
          return _json({
            'items': [
              {
                'channel_id': 'ch-1',
                'channel_name': 'Первый',
                'title': 'Новости',
                'description': 'Вечерний выпуск',
                'start': '2027-01-02T18:00:00Z',
                'stop': '2027-01-02T18:30:00Z',
              },
              {'channel_id': 42, 'title': 'Минимальная запись'},
            ],
          });
        });
        final client = OmniHubClient(client: mock);
        final hits = await client.searchPrograms(
          _settings,
          ' Новости ',
          limit: 10,
        );
        expect(capturedUri!.path, '/api/v1/iptv/programs/search');
        expect(capturedUri!.queryParameters, {'q': 'Новости', 'limit': '10'});
        expect(hits, hasLength(2));
        expect(hits.first.channelId, 'ch-1');
        expect(hits.first.channelName, 'Первый');
        expect(hits.first.title, 'Новости');
        expect(hits.first.description, 'Вечерний выпуск');
        expect(hits.first.start, DateTime.utc(2027, 1, 2, 18));
        expect(hits.first.stop, DateTime.utc(2027, 1, 2, 18, 30));
        expect(hits.last.channelId, '42');
        expect(hits.last.channelName, '');
        expect(hits.last.description, '');
        expect(hits.last.start, isNull);
        expect(hits.last.stop, isNull);
      },
    );

    test(
      'searchPrograms defaults limit to 30, clamps and maps errors',
      () async {
        Uri? capturedUri;
        final client = OmniHubClient(
          client: MockClient((request) async {
            capturedUri = request.url;
            return _json({'items': []});
          }),
        );
        expect(await client.searchPrograms(_settings, 'кино'), isEmpty);
        expect(capturedUri!.queryParameters['limit'], '30');
        expect(capturedUri!.queryParameters['q'], 'кино');
        await client.searchPrograms(_settings, 'кино', limit: 0);
        expect(capturedUri!.queryParameters['limit'], '1');
        await client.searchPrograms(_settings, 'кино', limit: 500);
        expect(capturedUri!.queryParameters['limit'], '100');

        final failing = OmniHubClient(
          client: MockClient(
            (_) async => _json({'error': 'EPG ещё не загружен'}, status: 503),
          ),
        );
        await expectLater(
          failing.searchPrograms(_settings, 'кино'),
          throwsA(
            isA<HubApiException>()
                .having((e) => e.message, 'message', 'EPG ещё не загружен')
                .having((e) => e.statusCode, 'statusCode', 503),
          ),
        );
      },
    );

    test('ProgramHit and ProfileSession parse epoch timestamps', () {
      final hit = ProgramHit.fromJson({
        'channel_id': 'ch',
        'start': 1767357600,
        'stop': 1767357600000,
      });
      expect(hit.start, DateTime.fromMillisecondsSinceEpoch(1767357600 * 1000));
      expect(hit.stop, DateTime.fromMillisecondsSinceEpoch(1767357600000));

      final session = ProfileSession.fromJson({
        'token': ' t ',
        'profile_type': ' kids ',
        'expires_at': 1767357600,
      });
      expect(session.token, 't');
      expect(session.profileType, 'kids');
      expect(
        session.expiresAt,
        DateTime.fromMillisecondsSinceEpoch(1767357600 * 1000),
      );
      expect(ProfileSession.fromJson({}).expiresAt, isNull);
    });

    test('startAceStream posts content id and returns play_url', () async {
      http.Request? captured;
      final mock = MockClient((request) async {
        captured = request;
        return _json({
          'play_url': 'http://127.0.0.1:6878/ace/getstream?id=abc123',
        });
      });
      final client = OmniHubClient(client: mock)..setProfileToken('kids-scope');
      final url = await client.startAceStream(_settings, ' acestream:abc123 ');
      expect(captured, isNotNull);
      expect(captured!.method, 'POST');
      expect(captured!.url.path, '/api/v1/iptv/acestream/start');
      expect(captured!.headers['Authorization'], 'Bearer hub-token');
      expect(captured!.headers['Content-Type'], startsWith('application/json'));
      expect(captured!.headers['X-Omni-Profile'], 'kids-scope');
      expect(jsonDecode(captured!.body), {'id': 'acestream:abc123'});
      expect(url, 'http://127.0.0.1:6878/ace/getstream?id=abc123');
    });

    test('startAceStream maps server errors and missing play_url', () async {
      final unavailable = OmniHubClient(
        client: MockClient(
          (_) async => _json({
            'error': 'AceStream недоступен: движок не запущен',
          }, status: 503),
        ),
      );
      await expectLater(
        unavailable.startAceStream(_settings, 'acestream:1'),
        throwsA(
          isA<HubApiException>()
              .having(
                (e) => e.message,
                'message',
                'AceStream недоступен: движок не запущен',
              )
              .having((e) => e.statusCode, 'statusCode', 503),
        ),
      );

      final plainError = OmniHubClient(
        client: MockClient((_) async => http.Response('boom', 500)),
      );
      await expectLater(
        plainError.startAceStream(_settings, 'acestream:1'),
        throwsA(
          isA<HubApiException>()
              .having((e) => e.message, 'message', 'AceStream недоступен')
              .having((e) => e.statusCode, 'statusCode', 500),
        ),
      );

      final emptyUrl = OmniHubClient(
        client: MockClient((_) async => _json({'play_url': '  '})),
      );
      await expectLater(
        emptyUrl.startAceStream(_settings, 'acestream:1'),
        throwsA(isA<HubApiException>()),
      );
    });
  });
}
