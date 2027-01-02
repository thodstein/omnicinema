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

const _card = MediaCard(
  id: 'tmdb:603',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  originalTitle: 'The Matrix',
  year: 1999,
  imdbId: 'tt0133093',
  kpId: 301,
);

Map<String, String> _jsonHeaders([Map<String, String> extra = const {}]) => {
  'content-type': 'application/json; charset=utf-8',
  ...extra,
};

Map<String, dynamic> _torrentOption() => {
  'source_id': 'yts:1:abc',
  'provider_name': 'yts',
  'source_type': 'torrent',
  'title': 'Матрица [1080p]',
  'quality': '1080p',
  'size_bytes': 1500000000,
  'seeders': 42,
  'has_ru_subs': false,
  'magnet_uri': 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  'play_url': 'magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  'health_score': 90,
};

Map<String, dynamic> _rezkaOption() => {
  'source_id': 'rezka_adapter:worker:301:56:1080p',
  'provider_name': 'rezka_adapter',
  'source_type': 'hls',
  'title': 'Матрица',
  'quality': '1080p',
  'voice_studio': 'Дубляж',
  'has_ru_subs': true,
  'play_url': 'https://voidslam.org/t/1080.mp4:hls:manifest.m3u8',
  'fallback_urls': <String>['https://voidslam.org/t/1080.mp4'],
  'health_score': 20,
};

MockClient _partialMock({
  required List<int> resolveCalls,
  required List<Map<String, dynamic>> resolveBodies,
  required bool Function(int call) partialFor,
  required bool Function(int call) includeRezka,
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
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/streams/resolve') {
      resolveCalls.add(1);
      final call = resolveCalls.length;
      resolveBodies.add(jsonDecode(request.body) as Map<String, dynamic>);
      final partial = partialFor(call);
      final options = <Map<String, dynamic>>[
        _torrentOption(),
        if (includeRezka(call)) _rezkaOption(),
      ];
      return http.Response(
        jsonEncode(options),
        200,
        headers: _jsonHeaders({if (partial) 'x-omni-partial': '1'}),
      );
    }
    if (path == '/api/v1/health') {
      return http.Response(
        jsonEncode({
          'providers': [
            {'name': 'torrserver', 'status': 'ok'},
          ],
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/catalog/similar') {
      return http.Response(
        jsonEncode({'items': <Object>[]}),
        200,
        headers: _jsonHeaders(),
      );
    }
    return http.Response('{}', 200, headers: _jsonHeaders());
  });
}

Future<CatalogController> _controller(MockClient mock) async {
  final loc = LocalizationController(
    api: LocalizationApi(client: mock),
    store: _MemoryStore(_settings),
  );
  await loc.init();
  final catalog = CatalogController(
    api: OmniHubClient(client: mock),
    hub: loc,
  );
  addTearDown(() {
    catalog.dispose();
    loc.dispose();
  });
  return catalog;
}

void main() {
  test('resolveStreamsResult reads X-Omni-Partial header', () async {
    var partial = true;
    final client = OmniHubClient(
      client: MockClient((request) async {
        return http.Response(
          jsonEncode([_torrentOption()]),
          200,
          headers: _jsonHeaders({if (partial) 'x-omni-partial': '1'}),
        );
      }),
    );
    final first = await client.resolveStreamsResult(
      _settings,
      const ResolveRequest(mediaId: 'tmdb:603', title: 'Матрица'),
    );
    expect(first.partial, isTrue);
    expect(first.options, hasLength(1));

    partial = false;
    final second = await client.resolveStreamsResult(
      _settings,
      const ResolveRequest(mediaId: 'tmdb:603', title: 'Матрица'),
    );
    expect(second.partial, isFalse);
    expect(second.options, hasLength(1));

    // resolveStreams keeps returning only the options list.
    final options = await client.resolveStreams(
      _settings,
      const ResolveRequest(mediaId: 'tmdb:603', title: 'Матрица'),
    );
    expect(options, hasLength(1));
  });

  testWidgets('CatalogController tops up a partial resolve silently', (
    tester,
  ) async {
    final resolveCalls = <int>[];
    final resolveBodies = <Map<String, dynamic>>[];
    final mock = _partialMock(
      resolveCalls: resolveCalls,
      resolveBodies: resolveBodies,
      partialFor: (call) => call == 1,
      includeRezka: (call) => call > 1,
    );
    final catalog = await _controller(mock);
    await catalog.resolveCard(_card);

    expect(catalog.resolving, isFalse);
    expect(catalog.streamsPartial, isTrue);
    expect(catalog.streams, hasLength(1));
    expect(catalog.streams.first.providerName, 'yts');
    expect(resolveCalls, hasLength(1));
    expect(resolveBodies.single['kp_id'], 301);

    // The top-up request fires after the delay, does not flip `resolving`
    // and merges the warmed Rezka options in.
    await tester.pump(const Duration(milliseconds: 2600));
    await tester.pump();
    expect(resolveCalls, hasLength(2));
    expect(resolveBodies.last['kp_id'], 301);
    expect(catalog.resolving, isFalse);
    expect(catalog.streamsPartial, isFalse);
    expect(
      catalog.streams.map((option) => option.providerName),
      containsAll(<String>['yts', 'rezka_adapter']),
    );
    expect(
      catalog.streams
          .firstWhere((option) => option.providerName == 'rezka_adapter')
          .quality,
      '1080p',
    );
  });

  testWidgets('partial top-up is bounded and stops on closeCard', (
    tester,
  ) async {
    final resolveCalls = <int>[];
    final resolveBodies = <Map<String, dynamic>>[];
    final alwaysPartial = await _controller(
      _partialMock(
        resolveCalls: resolveCalls,
        resolveBodies: resolveBodies,
        partialFor: (_) => true,
        includeRezka: (_) => false,
      ),
    );
    await alwaysPartial.resolveCard(_card);
    expect(alwaysPartial.streamsPartial, isTrue);
    for (var i = 0; i < 3; i++) {
      await tester.pump(const Duration(milliseconds: 2600));
      await tester.pump();
    }
    // Initial resolve + 3 bounded top-up attempts.
    expect(resolveCalls, hasLength(4));
    expect(alwaysPartial.streamsPartial, isFalse);
    expect(alwaysPartial.streams, hasLength(1));
    await tester.pump(const Duration(seconds: 10));
    expect(resolveCalls, hasLength(4));

    // Leaving the card cancels the pending top-up timer.
    final closeCalls = <int>[];
    final closable = await _controller(
      _partialMock(
        resolveCalls: closeCalls,
        resolveBodies: <Map<String, dynamic>>[],
        partialFor: (_) => true,
        includeRezka: (_) => false,
      ),
    );
    await closable.resolveCard(_card);
    expect(closable.streamsPartial, isTrue);
    closable.closeCard();
    expect(closable.streamsPartial, isFalse);
    await tester.pump(const Duration(seconds: 10));
    expect(closeCalls, hasLength(1));
  });
}
