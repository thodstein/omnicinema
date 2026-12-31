import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/tv/tv_models.dart';
import 'package:omnicinema/features/tv/tv_platform.dart';

const MethodChannel _tvChannel = MethodChannel('com.thodstein.omnicinema/tv');

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  void mockNative(Future<Object?> Function(MethodCall call)? handler) {
    messenger.setMockMethodCallHandler(_tvChannel, handler);
  }

  tearDown(() {
    messenger.setMockMethodCallHandler(_tvChannel, null);
    _tvChannel.setMethodCallHandler(null);
  });

  const entry = TvChannelEntry(
    id: 'trending',
    name: 'В тренде',
    number: 1,
    deepLink: 'omnicinema://channel/trending',
    description: 'Популярные фильмы и сериалы',
    iconUrl: 'https://example.invalid/poster.jpg',
    color: 0xFF7C5CFF,
    group: 'discover',
  );

  test('TvChannelEntry.toMap() sends the exact wire keys', () {
    expect(entry.toMap(), <String, Object?>{
      'id': 'trending',
      'name': 'В тренде',
      'number': 1,
      'description': 'Популярные фильмы и сериалы',
      'iconUrl': 'https://example.invalid/poster.jpg',
      'deepLink': 'omnicinema://channel/trending',
      'color': 0xFF7C5CFF,
      'group': 'discover',
    });
    const minimal = TvChannelEntry(
      id: 'kids',
      name: 'Детям',
      number: 2,
      deepLink: 'omnicinema://channel/kids',
    );
    expect(minimal.toMap().keys.toList(), <String>[
      'id',
      'name',
      'number',
      'description',
      'iconUrl',
      'deepLink',
      'color',
      'group',
    ]);
    expect(minimal.toMap()['color'], isNull);
    expect(minimal.toMap()['description'], '');
    expect(minimal.isValid, isTrue);
    expect(
      const TvChannelEntry(
        id: ' ',
        name: 'Без идентификатора',
        number: 3,
        deepLink: 'omnicinema://channel/invalid',
      ).isValid,
      isFalse,
    );
    expect(
      const TvChannelEntry(
        id: 'no-link',
        name: 'Без ссылки',
        number: 4,
        deepLink: '   ',
      ).isValid,
      isFalse,
    );
  });

  test(
    'MethodChannelTvPlatform calls isTvSupported and parses result',
    () async {
      final calls = <String>[];
      mockNative((call) async {
        calls.add(call.method);
        if (call.method == 'isTvSupported') return true;
        return null;
      });
      final platform = MethodChannelTvPlatform();
      expect(await platform.isSupported(), isTrue);
      expect(calls, ['isTvSupported']);
    },
  );

  test(
    'MethodChannelTvPlatform publishes channel maps and returns count',
    () async {
      final calls = <MethodCall>[];
      mockNative((call) async {
        calls.add(call);
        if (call.method == 'publishChannels') return 2;
        return null;
      });
      final platform = MethodChannelTvPlatform();
      const invalid = TvChannelEntry(
        id: '',
        name: 'Без идентификатора',
        number: 3,
        deepLink: 'omnicinema://channel/invalid',
      );
      const second = TvChannelEntry(
        id: 'kids',
        name: 'Детям',
        number: 2,
        deepLink: 'omnicinema://channel/kids',
      );
      final published = await platform.publishChannels([
        entry,
        invalid,
        second,
      ]);
      expect(published, 2);
      expect(calls, hasLength(1));
      expect(calls.single.method, 'publishChannels');
      final args = calls.single.arguments as Map<Object?, Object?>;
      final channels = args['channels'] as List<Object?>;
      expect(channels, hasLength(2));
      expect(channels.first, entry.toMap());
      expect(channels.last, second.toMap());

      await platform.publishChannels(<TvChannelEntry>[invalid]);
      expect(calls, hasLength(2));
      final emptyArgs = calls.last.arguments as Map<Object?, Object?>;
      expect(emptyArgs['channels'], isEmpty);
    },
  );

  test(
    'MethodChannelTvPlatform clears channels and consumes pending values',
    () async {
      final methods = <String>[];
      var pendingQuery = 'матрица';
      var pendingLink = 'omnicinema://channel/trending';
      mockNative((call) async {
        methods.add(call.method);
        if (call.method == 'clearChannels') return null;
        if (call.method == 'getPendingSearchQuery') {
          final value = pendingQuery;
          pendingQuery = '';
          return value;
        }
        if (call.method == 'getPendingDeepLink') {
          final value = pendingLink;
          pendingLink = '';
          return value;
        }
        return null;
      });
      final platform = MethodChannelTvPlatform();
      await platform.clearChannels();
      expect(await platform.takePendingSearchQuery(), 'матрица');
      expect(await platform.takePendingSearchQuery(), isNull);
      expect(
        await platform.takePendingDeepLink(),
        'omnicinema://channel/trending',
      );
      expect(await platform.takePendingDeepLink(), isNull);
      expect(methods, <String>[
        'clearChannels',
        'getPendingSearchQuery',
        'getPendingSearchQuery',
        'getPendingDeepLink',
        'getPendingDeepLink',
      ]);
    },
  );

  test(
    'MethodChannelTvPlatform forwards native onSearchQuery/onDeepLink',
    () async {
      final platform = MethodChannelTvPlatform();
      final queries = <String>[];
      final links = <String>[];
      platform.setHandlers(
        onSearchQuery: (query) async => queries.add(query),
        onDeepLink: (deepLink) async => links.add(deepLink),
      );
      const codec = StandardMethodCodec();
      final queryResponse = await messenger.handlePlatformMessage(
        MethodChannelTvPlatform.channelName,
        codec.encodeMethodCall(
          const MethodCall('onSearchQuery', <String, Object?>{
            'query': ' интерстеллар ',
          }),
        ),
        null,
      );
      expect(queryResponse, isNotNull);
      expect(codec.decodeEnvelope(queryResponse!), isNull);
      await messenger.handlePlatformMessage(
        MethodChannelTvPlatform.channelName,
        codec.encodeMethodCall(
          const MethodCall('onDeepLink', <String, Object?>{
            'deepLink': 'omnicinema://channel/trending',
          }),
        ),
        null,
      );
      // Blank queries are ignored.
      await messenger.handlePlatformMessage(
        MethodChannelTvPlatform.channelName,
        codec.encodeMethodCall(
          const MethodCall('onSearchQuery', <String, Object?>{'query': '   '}),
        ),
        null,
      );
      // Unknown native callbacks are ignored.
      await messenger.handlePlatformMessage(
        MethodChannelTvPlatform.channelName,
        codec.encodeMethodCall(const MethodCall('onUnknown')),
        null,
      );
      await Future<void>.delayed(Duration.zero);
      expect(queries, <String>['интерстеллар']);
      expect(links, <String>['omnicinema://channel/trending']);
    },
  );

  test(
    'MethodChannelTvPlatform degrades gracefully without a native plugin',
    () async {
      const missing = MethodChannel('com.thodstein.omnicinema/tv_missing');
      final platform = MethodChannelTvPlatform(channel: missing);
      expect(await platform.isSupported(), isFalse);
      expect(await platform.publishChannels(<TvChannelEntry>[entry]), 0);
      await platform.clearChannels();
      expect(await platform.takePendingSearchQuery(), isNull);
      expect(await platform.takePendingDeepLink(), isNull);
    },
  );

  test('MethodChannelTvPlatform hides platform errors', () async {
    mockNative((call) async {
      throw PlatformException(code: 'DENIED', message: 'Нет разрешения');
    });
    final platform = MethodChannelTvPlatform();
    expect(await platform.isSupported(), isFalse);
    expect(await platform.publishChannels(<TvChannelEntry>[entry]), 0);
    await platform.clearChannels();
    expect(await platform.takePendingSearchQuery(), isNull);
    expect(await platform.takePendingDeepLink(), isNull);
  });

  test(
    'UnsupportedTvPlatform is a no-op and factory picks method channel on VM',
    () async {
      const unsupported = UnsupportedTvPlatform();
      final queries = <String>[];
      var deepLinks = 0;
      unsupported.setHandlers(
        onSearchQuery: (query) async => queries.add(query),
        onDeepLink: (deepLink) async => deepLinks++,
      );
      expect(await unsupported.isSupported(), isFalse);
      expect(await unsupported.publishChannels(<TvChannelEntry>[entry]), 0);
      await unsupported.clearChannels();
      expect(await unsupported.takePendingSearchQuery(), isNull);
      expect(await unsupported.takePendingDeepLink(), isNull);
      expect(queries, isEmpty);
      expect(deepLinks, 0);
      expect(createDefaultTvPlatform(), isA<MethodChannelTvPlatform>());
    },
  );
}
