import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/localization/text_translation.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

const String _englishTitle = 'The Matrix Reloaded';
const String _englishOverview =
    'A computer hacker learns the true nature of his reality.';
const String _russianTitle = 'Матрица: Перезагрузка';
const String _russianOverview = 'Хакер узнаёт истинную природу реальности.';

const HubSettings _hubSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object payload, [int status = 200]) =>
    http.Response(jsonEncode(payload), status, headers: _jsonHeaders());

class _MemoryHubSettingsStore implements HubSettingsStore {
  _MemoryHubSettingsStore(this.value);

  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

class _MemoryVpnConfigStore implements VpnConfigStore {
  @override
  Future<String?> read() async => null;

  @override
  Future<void> write(String value) async {}

  @override
  Future<void> delete() async {}
}

class _OfflineVpnPlatform implements VpnPlatform {
  @override
  Future<VpnCapabilities> capabilities() async =>
      const VpnCapabilities.unsupported(reason: 'тест');

  @override
  Future<VpnState> status() async => VpnState.unsupported;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => false;

  @override
  Future<void> connect(VpnConfig config) async {}

  @override
  Future<void> disconnect() async {}
}

class _NoopInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async =>
      const InstallResult(installed: true, message: 'ok');

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async =>
      const InstallResult(installed: true, openedLink: true, message: 'ok');
}

Map<String, dynamic> _cardJson() => {
  'id': 'youtube:abc123',
  'media_type': 'movie',
  'category': 'movies',
  'title': _englishTitle,
  'year': 2003,
  'rating': 7.2,
  'overview': _englishOverview,
  'genres': ['Фантастика'],
};

MockClient _homeClient({
  required List<Map<String, dynamic>> translateRequests,
  required http.Response Function(Map<String, dynamic> body) onTranslate,
}) {
  return MockClient((request) async {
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
            'items': [_cardJson()],
          },
        ],
      });
    }
    if (path == '/api/v1/streams/resolve') {
      return _json(<Map<String, dynamic>>[]);
    }
    if (path == '/api/v1/health') {
      return _json({
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      });
    }
    if (path == '/api/v1/catalog/similar') {
      return _json({'items': <Map<String, dynamic>>[]});
    }
    if (path == '/api/v1/subtitles/translate') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      translateRequests.add(body);
      return onTranslate(body);
    }
    return _json({'error': 'not found'}, 404);
  });
}

Future<void> _pumpHome(
  WidgetTester tester, {
  required MockClient client,
  required TranslationPreferencesStore translationStore,
}) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(900, 1200);
  addTearDown(tester.view.reset);
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: _MemoryHubSettingsStore(_hubSettings),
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
          translationPreferencesStore: translationStore,
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Future<void> _openCardSheet(WidgetTester tester) async {
  await tester.scrollUntilVisible(
    find.text(_englishTitle),
    200,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.pumpAndSettle();
  await tester.tap(find.text(_englishTitle));
  await tester.pumpAndSettle();
}

Future<void> _scrollSheetTo(WidgetTester tester, Finder finder) async {
  await tester.scrollUntilVisible(
    finder,
    150,
    scrollable: find.byType(Scrollable).last,
  );
  await tester.pumpAndSettle();
}

String _sheetTitle(WidgetTester tester) =>
    tester.widget<Text>(find.byKey(const ValueKey('card-title-text'))).data!;

String _sheetOverview(WidgetTester tester) =>
    tester.widget<Text>(find.byKey(const ValueKey('card-overview-text'))).data!;

class _FailOnceTranslationStore implements TranslationPreferencesStore {
  bool _failed = false;
  TranslationPreferences value = const TranslationPreferences(
    autoTranslate: true,
  );

  @override
  Future<TranslationPreferences> load() async {
    if (!_failed) {
      _failed = true;
      throw StateError('disk');
    }
    return value;
  }

  @override
  Future<void> save(TranslationPreferences preferences) async {
    value = preferences;
  }
}

Future<void> _pumpSettingsScreen(
  WidgetTester tester,
  TranslationPreferencesStore store,
) async {
  SharedPreferences.setMockInitialValues({});
  final prefs = await SharedPreferences.getInstance();
  final vpn = VpnController(
    platform: _OfflineVpnPlatform(),
    store: _MemoryVpnConfigStore(),
  );
  await vpn.init();
  final account = AccountController(
    client: PocketBaseClient(
      client: MockClient((request) async => _json({'items': []})),
      baseUrl: 'https://pb.example',
    ),
    preferences: prefs,
  );
  await account.init();
  final updates = UpdateController(
    service: UpdateService(
      client: MockClient((request) async => _json({'error': 'нет сети'}, 404)),
      currentVersion: AppVersion.parse('0.1.0', build: 1),
      requireSignature: false,
      manifestUrls: const [],
      mirrorTemplates: const [],
      installer: _NoopInstaller(),
      platformKey: 'android',
    ),
  );
  addTearDown(() {
    vpn.dispose();
    account.dispose();
  });
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(900, 1600);
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: Scaffold(
        body: SettingsScreen(
          updateController: updates,
          vpnController: vpn,
          accountController: account,
          translationPreferencesStore: store,
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  group('needsRussianTranslation', () {
    test('detects Latin text and ignores short/Russian/mixed strings', () {
      expect(needsRussianTranslation(_englishOverview), isTrue);
      expect(needsRussianTranslation(_russianOverview), isFalse);
      expect(needsRussianTranslation('Spider-Man: No Way Home'), isTrue);
      expect(needsRussianTranslation('The Matrix 1999 — film'), isTrue);
      expect(needsRussianTranslation('The Matrix (Матрица)'), isFalse);
      expect(needsRussianTranslation('The Matrix'), isFalse);
      expect(needsRussianTranslation('Short'), isFalse);
      expect(needsRussianTranslation(''), isFalse);
      expect(needsRussianTranslation('   '), isFalse);
      expect(needsRussianTranslation('12345678901234567890'), isFalse);
      // Mostly Latin with a single Cyrillic letter still prefers translation.
      expect(needsRussianTranslation('The Matrix Reloaded к'), isTrue);
      // Numbers and punctuation do not dilute the letter ratio.
      expect(needsRussianTranslation('Interstellar — 2014: 169 min.'), isTrue);
    });
  });

  group('TranslationPreferences store', () {
    test('memory store round-trips and defaults to off', () async {
      final store = MemoryTranslationPreferencesStore();
      expect((await store.load()).autoTranslate, isFalse);
      await store.save(const TranslationPreferences(autoTranslate: true));
      expect((await store.load()).autoTranslate, isTrue);
      expect(
        const TranslationPreferences(autoTranslate: true)
            .copyWith(autoTranslate: false),
        const TranslationPreferences(),
      );
      expect(
        const TranslationPreferences().hashCode,
        const TranslationPreferences().hashCode,
      );
    });

    test('SharedPreferences store uses catalog.auto_translate key', () async {
      expect(
        SharedTranslationPreferencesStore.autoTranslateKey,
        'catalog.auto_translate',
      );
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final store = SharedTranslationPreferencesStore(preferences: prefs);
      expect((await store.load()).autoTranslate, isFalse);
      await store.save(const TranslationPreferences(autoTranslate: true));
      expect(prefs.getBool('catalog.auto_translate'), isTrue);
      final reloaded = SharedTranslationPreferencesStore(preferences: prefs);
      expect((await reloaded.load()).autoTranslate, isTrue);
      await reloaded.save(const TranslationPreferences());
      expect((await reloaded.load()).autoTranslate, isFalse);
    });
  });

  group('LocalizationApi.translateText', () {
    test('posts text format with en source for Latin text', () async {
      http.Request? captured;
      final api = LocalizationApi(
        client: MockClient((request) async {
          captured = request;
          return _json({'format': 'text', 'content': '  Привет  '});
        }),
      );
      final result = await api.translateText(
        _hubSettings,
        '  Hello world, this is long enough  ',
      );
      expect(result, 'Привет');
      expect(captured, isNotNull);
      expect(captured!.method, 'POST');
      expect(
        captured!.url.toString(),
        'http://hub.example:8080/api/v1/subtitles/translate',
      );
      expect(captured!.headers['Authorization'], 'Bearer hub-token');
      expect(captured!.headers['Content-Type'], startsWith('application/json'));
      final body = jsonDecode(captured!.body) as Map<String, dynamic>;
      expect(body['format'], 'text');
      expect(body['content'], 'Hello world, this is long enough');
      expect(body['source_language'], 'en');
      expect(body['target_language'], 'ru');
    });

    test('omits source_language for short/non-Latin text', () async {
      Map<String, dynamic>? requestBody;
      final api = LocalizationApi(
        client: MockClient((request) async {
          requestBody = jsonDecode(request.body) as Map<String, dynamic>;
          return _json({'format': 'text', 'content': 'Hello'});
        }),
      );
      await api.translateText(_hubSettings, 'Hello');
      expect(requestBody!.containsKey('source_language'), isFalse);
      expect(requestBody!['target_language'], 'ru');
    });

    test('rejects empty input without network and maps errors', () async {
      var calls = 0;
      final api = LocalizationApi(
        client: MockClient((request) async {
          calls++;
          return _json({'error': 'переводчик недоступен'}, 503);
        }),
      );
      await expectLater(
        api.translateText(_hubSettings, '   '),
        throwsA(isA<LocalizationApiException>()),
      );
      expect(calls, 0);
      await expectLater(
        api.translateText(_hubSettings, _englishOverview),
        throwsA(
          isA<LocalizationApiException>().having(
            (e) => e.message,
            'message',
            'переводчик недоступен',
          ),
        ),
      );
      expect(calls, 1);

      final emptyResponse = LocalizationApi(
        client: MockClient(
          (request) async => _json({'format': 'text', 'content': '   '}),
        ),
      );
      await expectLater(
        emptyResponse.translateText(_hubSettings, _englishOverview),
        throwsA(isA<LocalizationApiException>()),
      );

      final networkError = LocalizationApi(
        client: MockClient((request) async => throw Exception('offline')),
      );
      await expectLater(
        networkError.translateText(_hubSettings, _englishOverview),
        throwsA(
          isA<LocalizationApiException>().having(
            (e) => e.message,
            'message',
            contains('нет связи с Hub'),
          ),
        ),
      );
    });
  });

  testWidgets('SettingsScreen toggles auto-translate overview preference', (
    tester,
  ) async {
    final store = MemoryTranslationPreferencesStore();
    await _pumpSettingsScreen(tester, store);

    final toggleFinder = find.byKey(
      const ValueKey('settings-auto-translate-overview'),
    );
    await tester.scrollUntilVisible(
      toggleFinder,
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    expect(find.text('Каталог и перевод'), findsOneWidget);
    expect(
      find.text('Автоматически переводить описания иностранных источников'),
      findsOneWidget,
    );
    expect(
      find.textContaining(
        'Переводит описания и заголовки зарубежных источников через встроенный '
        'переводчик Hub. RU-локализация плеера (озвучка/субтитры) '
        'настраивается отдельно.',
      ),
      findsOneWidget,
    );
    var switchTile = tester.widget<SwitchListTile>(toggleFinder);
    expect(switchTile.value, isFalse);

    await tester.tap(toggleFinder);
    await tester.pumpAndSettle();
    switchTile = tester.widget<SwitchListTile>(toggleFinder);
    expect(switchTile.value, isTrue);
    expect(store.value.autoTranslate, isTrue);

    await tester.tap(toggleFinder);
    await tester.pumpAndSettle();
    expect(store.value.autoTranslate, isFalse);
  });

  testWidgets('SettingsScreen shows load error and retries translation prefs', (
    tester,
  ) async {
    final store = _FailOnceTranslationStore();
    await _pumpSettingsScreen(tester, store);
    final retryFinder = find.byKey(
      const ValueKey('settings-auto-translate-retry'),
    );
    await tester.scrollUntilVisible(
      retryFinder,
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    expect(
      find.text('Не удалось загрузить настройку перевода'),
      findsOneWidget,
    );
    await tester.tap(retryFinder);
    await tester.pumpAndSettle();
    final toggleFinder = find.byKey(
      const ValueKey('settings-auto-translate-overview'),
    );
    expect(toggleFinder, findsOneWidget);
    expect(tester.widget<SwitchListTile>(toggleFinder).value, isTrue);
  });

  group('Card sheet translation', () {
    testWidgets(
      'shows source line, translates title/overview on demand and toggles',
      (tester) async {
        final requests = <Map<String, dynamic>>[];
        final client = _homeClient(
          translateRequests: requests,
          onTranslate: (body) {
            final content = body['content'] as String;
            return _json({
              'format': 'text',
              'content': content == _englishTitle
                  ? _russianTitle
                  : _russianOverview,
            });
          },
        );
        await _pumpHome(
          tester,
          client: client,
          translationStore: MemoryTranslationPreferencesStore(),
        );
        await _openCardSheet(tester);

        expect(_sheetTitle(tester), _englishTitle);
        expect(
          tester
              .widget<Text>(find.byKey(const ValueKey('card-source-label')))
              .data,
          'Источник: YouTube',
        );
        expect(requests, isEmpty);
        await _scrollSheetTo(
          tester,
          find.byKey(const ValueKey('detail-translate-button')),
        );
        await tester.tap(find.byKey(const ValueKey('detail-translate-button')));
        await tester.pumpAndSettle();

        expect(requests, hasLength(2));
        expect(requests.first['content'], _englishTitle);
        expect(requests.first['format'], 'text');
        expect(requests.first['source_language'], 'en');
        expect(requests.first['target_language'], 'ru');
        expect(requests.last['content'], _englishOverview);

        // Title and overview now show translations; scroll back to the header.
        await tester.drag(find.byType(Scrollable).last, const Offset(0, 800));
        await tester.pumpAndSettle();
        expect(_sheetTitle(tester), _russianTitle);
        final toggle = find.byKey(const ValueKey('detail-translation-toggle'));
        expect(toggle, findsOneWidget);
        expect(
          find.descendant(of: toggle, matching: find.text('Оригинал')),
          findsOneWidget,
        );

        await tester.tap(toggle);
        await tester.pumpAndSettle();
        expect(_sheetTitle(tester), _englishTitle);
        expect(
          find.descendant(of: toggle, matching: find.text('Перевод')),
          findsOneWidget,
        );

        await tester.tap(toggle);
        await tester.pumpAndSettle();
        expect(_sheetTitle(tester), _russianTitle);

        await _scrollSheetTo(
          tester,
          find.byKey(const ValueKey('card-overview-text')),
        );
        expect(_sheetOverview(tester), _russianOverview);
      },
    );

    testWidgets('auto-translates when preference is enabled', (tester) async {
      final requests = <Map<String, dynamic>>[];
      final client = _homeClient(
        translateRequests: requests,
        onTranslate: (body) {
          final content = body['content'] as String;
          return _json({
            'format': 'text',
            'content': content == _englishTitle
                ? _russianTitle
                : _russianOverview,
          });
        },
      );
      await _pumpHome(
        tester,
        client: client,
        translationStore: MemoryTranslationPreferencesStore(
          const TranslationPreferences(autoTranslate: true),
        ),
      );
      await _openCardSheet(tester);
      expect(requests, hasLength(2));
      expect(_sheetTitle(tester), _russianTitle);
      expect(
        find.byKey(const ValueKey('detail-translation-toggle')),
        findsOneWidget,
      );
    });

    testWidgets('auto-translate failure stays silent and keeps original', (
      tester,
    ) async {
      final requests = <Map<String, dynamic>>[];
      final client = _homeClient(
        translateRequests: requests,
        onTranslate: (_) => _json({'error': 'переводчик недоступен'}, 503),
      );
      await _pumpHome(
        tester,
        client: client,
        translationStore: MemoryTranslationPreferencesStore(
          const TranslationPreferences(autoTranslate: true),
        ),
      );
      await _openCardSheet(tester);
      expect(requests, isNotEmpty);
      expect(_sheetTitle(tester), _englishTitle);
      expect(
        find.byKey(const ValueKey('detail-translate-error')),
        findsNothing,
      );
    });

    testWidgets('manual failure shows Russian error and retry succeeds', (
      tester,
    ) async {
      final requests = <Map<String, dynamic>>[];
      var failNext = true;
      final client = _homeClient(
        translateRequests: requests,
        onTranslate: (body) {
          if (failNext) {
            failNext = false;
            return _json({'error': 'переводчик недоступен'}, 503);
          }
          final content = body['content'] as String;
          return _json({
            'format': 'text',
            'content': content == _englishTitle
                ? _russianTitle
                : _russianOverview,
          });
        },
      );
      await _pumpHome(
        tester,
        client: client,
        translationStore: MemoryTranslationPreferencesStore(),
      );
      await _openCardSheet(tester);
      await _scrollSheetTo(
        tester,
        find.byKey(const ValueKey('detail-translate-button')),
      );
      await tester.tap(find.byKey(const ValueKey('detail-translate-button')));
      await tester.pumpAndSettle();
      expect(requests, hasLength(1));
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('detail-translate-error')))
            .data,
        'переводчик недоступен',
      );
      final retry = find.byKey(const ValueKey('detail-translate-retry'));
      expect(retry, findsOneWidget);
      await tester.tap(retry);
      await tester.pumpAndSettle();
      expect(requests.length, 3);
      await tester.drag(find.byType(Scrollable).last, const Offset(0, 800));
      await tester.pumpAndSettle();
      expect(_sheetTitle(tester), _russianTitle);
      expect(
        find.byKey(const ValueKey('detail-translate-error')),
        findsNothing,
      );
    });
  });
}
