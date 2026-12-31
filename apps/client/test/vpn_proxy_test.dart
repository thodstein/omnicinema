import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/doh_http_io.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/theme.dart';

import 'support/player_fakes.dart';

const String _configJson =
    '{"outbounds":[{"type":"direct","tag":"direct"},'
    '{"type":"vless","tag":"proxy","server":"vpn.example"}]}';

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

class _MemoryVpnConfigStore implements VpnConfigStore {
  _MemoryVpnConfigStore([this.value]);

  String? value;

  @override
  Future<String?> read() async => value;

  @override
  Future<void> write(String value) async {
    this.value = value;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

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

class _ProxyVpnPlatform implements VpnPlatform, VpnProxyProvider {
  _ProxyVpnPlatform({
    VpnState initialState = VpnState.disconnected,
    String? initialProxy,
  }) : current = initialState,
       proxy = initialProxy;

  VpnState current;
  String? proxy;

  static const _caps = VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'windows',
    engine: 'sing-box (sidecar) + системный прокси',
  );

  @override
  Future<VpnCapabilities> capabilities() async => _caps;

  @override
  Future<VpnState> status() async => current;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    current = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    current = VpnState.disconnected;
    proxy = null;
  }

  @override
  String? get proxyUrl => current == VpnState.connected ? proxy : null;
}

class _EventVpnPlatform extends _ProxyVpnPlatform implements VpnStateSource {
  _EventVpnPlatform({super.initialState, super.initialProxy});

  final StreamController<VpnState> _events =
      StreamController<VpnState>.broadcast();

  @override
  Stream<VpnState> get stateChanges => _events.stream;

  @override
  Future<String?> lastError() async => current == VpnState.error
      ? 'sing-box неожиданно завершился (код 9)'
      : null;

  void simulateCrash() {
    current = VpnState.error;
    proxy = null;
    _events.add(VpnState.error);
  }

  Future<void> closeEvents() => _events.close();
}

class _PlainVpnPlatform implements VpnPlatform {
  VpnState current = VpnState.connected;

  static const _caps = VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox',
  );

  @override
  Future<VpnCapabilities> capabilities() async => _caps;

  @override
  Future<VpnState> status() async => current;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    current = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    current = VpnState.disconnected;
  }
}

MockClient _proxyHomeClient() {
  return MockClient((request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return _json({
        'enabled': false,
        'target_language': 'ru',
        'voices': <String>[],
        'modes': <String>[],
      });
    }
    if (path == '/api/v1/catalog/home') {
      return _json({
        'shelves': [
          {
            'id': 'trending',
            'title': 'Тренды недели',
            'items': [
              {
                'id': 'youtube:vpn1',
                'media_type': 'movie',
                'category': 'movies',
                'title': 'Поток с VPN',
                'year': 2024,
              },
            ],
          },
        ],
      });
    }
    if (path == '/api/v1/streams/resolve') {
      return _json([
        {
          'source_id': 'youtube:vpn1:stream',
          'provider_name': 'youtube',
          'source_type': 'hls',
          'title': 'Поток 1080p',
          'quality': '1080p',
          'play_url': 'https://cdn.example/vpn-video.m3u8',
        },
      ]);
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
    if (path == '/api/v1/intro/markers') {
      return _json({'type': '', 'intro': [], 'credits': []});
    }
    return _json({'error': 'not found'}, 404);
  });
}

void main() {
  group('VpnController.proxyUrl', () {
    test('exposes proxy only when connected platform provides one', () async {
      final platform = _ProxyVpnPlatform(
        initialState: VpnState.connected,
        initialProxy: 'http://127.0.0.1:23456',
      );
      final controller = VpnController(
        platform: platform,
        store: _MemoryVpnConfigStore(_configJson),
      );
      var notifications = 0;
      controller.addListener(() => notifications++);
      await controller.init();
      expect(controller.state, VpnState.connected);
      expect(controller.proxyUrl, 'http://127.0.0.1:23456');
      expect(notifications, greaterThanOrEqualTo(1));

      await controller.disconnect();
      expect(controller.state, VpnState.disconnected);
      expect(controller.proxyUrl, isNull);
      expect(notifications, greaterThanOrEqualTo(2));
      controller.dispose();
    });

    test('returns null for platforms without proxy provider', () async {
      final platform = _PlainVpnPlatform();
      final controller = VpnController(
        platform: platform,
        store: _MemoryVpnConfigStore(_configJson),
      );
      await controller.init();
      expect(controller.state, VpnState.connected);
      expect(controller.proxyUrl, isNull);
      controller.dispose();
    });

    test('returns null when connected state has empty proxy', () async {
      final platform = _ProxyVpnPlatform(
        initialState: VpnState.connected,
        initialProxy: '   ',
      );
      final controller = VpnController(
        platform: platform,
        store: _MemoryVpnConfigStore(_configJson),
      );
      await controller.init();
      expect(controller.proxyUrl, isNull);
      // Even if the platform reports a proxy while disconnected it is ignored.
      platform.current = VpnState.disconnected;
      platform.proxy = 'http://127.0.0.1:9999';
      await controller.init();
      expect(controller.proxyUrl, isNull);
      controller.dispose();
    });

    test('returns null without VPN config even if proxy is reported', () async {
      final platform = _ProxyVpnPlatform(
        initialState: VpnState.connected,
        initialProxy: 'http://127.0.0.1:1234',
      );
      final controller = VpnController(
        platform: platform,
        store: _MemoryVpnConfigStore(),
      );
      await controller.init();
      expect(controller.state, VpnState.notConfigured);
      expect(controller.proxyUrl, isNull);
      controller.dispose();
    });

    test(
      'platform crash event clears state/proxy and notifies listeners',
      () async {
        final platform = _EventVpnPlatform(
          initialState: VpnState.connected,
          initialProxy: 'http://127.0.0.1:23456',
        );
        final controller = VpnController(
          platform: platform,
          store: _MemoryVpnConfigStore(_configJson),
        );
        addTearDown(() => setRuntimeHttpProxy(null));
        var notifications = 0;
        String? observedProxy = 'sentinel';
        controller.addListener(() {
          notifications++;
          observedProxy = controller.proxyUrl;
          // Mirrors main.dart wiring.
          setRuntimeHttpProxy(controller.proxyUrl);
        });
        await controller.init();
        expect(controller.state, VpnState.connected);
        expect(controller.proxyUrl, 'http://127.0.0.1:23456');
        expect(runtimeHttpProxy, 'http://127.0.0.1:23456');
        final before = notifications;

        platform.simulateCrash();
        for (var i = 0; i < 20 && controller.state != VpnState.error; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
        expect(controller.state, VpnState.error);
        expect(controller.proxyUrl, isNull);
        expect(runtimeHttpProxy, isNull);
        expect(controller.message, contains('неожиданно завершился'));
        expect(notifications, greaterThan(before));
        expect(observedProxy, isNull);
        await platform.closeEvents();
        controller.dispose();
      },
    );
  });

  test(
    'PlayerController pushes HTTP proxy at backend creation and on update',
    () async {
      final primary = FakeBackend();
      final voice = FakeBackend();
      final client = MockClient((request) async {
        if (request.url.path == '/api/v1/localization/config') {
          return _json({
            'enabled': false,
            'target_language': 'ru',
            'voices': <String>[],
            'modes': <String>[],
          });
        }
        return _json({'error': 'not found'}, 404);
      });
      final hub = LocalizationController(
        api: LocalizationApi(client: client),
        store: _MemoryHubSettingsStore(_hubSettings),
      );
      await hub.init();
      final controller = PlayerController(
        api: OmniHubClient(client: client),
        localizationApi: LocalizationApi(client: client),
        hub: hub,
        backendFactory: () => primary,
        voiceBackendFactory: () => voice,
        playbackPreferences: MemoryPlaybackPreferencesStore(),
      );
      addTearDown(() {
        controller.dispose();
        hub.dispose();
      });

      expect(controller.httpProxy, isNull);
      await controller.setHttpProxy('http://127.0.0.1:23456');
      expect(controller.httpProxy, 'http://127.0.0.1:23456');
      expect(primary.httpProxies, isEmpty, reason: 'backend created on open');

      const card = MediaCard(
        id: 'youtube:vpn1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Поток с VPN',
      );
      await controller.open(
        const PlaybackRequest(
          card: card,
          sources: [
            PlayableSource(
              sourceId: 'youtube:vpn1:stream',
              providerName: 'youtube',
              sourceType: 'hls',
              title: 'Поток 1080p',
              quality: '1080p',
              playUrl: 'https://cdn.example/vpn-video.m3u8',
            ),
          ],
          saveHistory: false,
          autoLocalize: false,
        ),
      );
      expect(primary.httpProxies, isNotEmpty);
      expect(primary.httpProxies.first, 'http://127.0.0.1:23456');
      expect(primary.openedUrls, ['https://cdn.example/vpn-video.m3u8']);

      await controller.setHttpProxy('http://127.0.0.1:34567');
      expect(controller.httpProxy, 'http://127.0.0.1:34567');
      expect(primary.httpProxies.last, 'http://127.0.0.1:34567');

      await controller.setHttpProxy(null);
      expect(controller.httpProxy, isNull);
      expect(primary.httpProxies.last, isNull);

      // Whitespace-only is treated as no proxy.
      await controller.setHttpProxy('   ');
      expect(controller.httpProxy, isNull);
    },
  );

  testWidgets(
    'HomeScreen propagates explicit VPN proxy to new and active players',
    (tester) async {
      final client = _proxyHomeClient();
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
      final platform = _EventVpnPlatform(
        initialState: VpnState.connected,
        initialProxy: 'http://127.0.0.1:23456',
      );
      final vpn = VpnController(
        platform: platform,
        store: _MemoryVpnConfigStore(_configJson),
      );
      await vpn.init();
      expect(vpn.proxyUrl, 'http://127.0.0.1:23456');
      final primary = FakeBackend();
      PlayerController? built;
      addTearDown(() {
        vpn.dispose();
        catalog.dispose();
        hub.dispose();
      });

      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(900, 1200);
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: HomeScreen(
              onOpenSettings: () {},
              catalogController: catalog,
              localizationController: hub,
              vpnController: vpn,
              translationPreferencesStore: MemoryTranslationPreferencesStore(),
              playbackPreferencesStore: MemoryPlaybackPreferencesStore(),
              playerControllerBuilder: () {
                final controller = PlayerController(
                  api: OmniHubClient(client: client),
                  localizationApi: LocalizationApi(client: client),
                  hub: hub,
                  backendFactory: () => primary,
                  voiceBackendFactory: FakeBackend.new,
                  playbackPreferences: MemoryPlaybackPreferencesStore(),
                );
                built = controller;
                return controller;
              },
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.scrollUntilVisible(
        find.text('Поток с VPN'),
        200,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Поток с VPN'));
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('stream-play-0')),
        200,
        scrollable: find.byType(Scrollable).last,
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('stream-play-0')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));

      expect(built, isNotNull);
      expect(built!.httpProxy, 'http://127.0.0.1:23456');
      expect(primary.httpProxies, contains('http://127.0.0.1:23456'));

      // VPN disconnect clears the proxy on the active player.
      await vpn.disconnect();
      await tester.pump();
      expect(vpn.proxyUrl, isNull);
      expect(built!.httpProxy, isNull);
      expect(primary.httpProxies.last, isNull);

      // Reconnect pushes the new sidecar port.
      platform.current = VpnState.connected;
      platform.proxy = 'http://127.0.0.1:34567';
      await vpn.refreshStatus();
      await tester.pump();
      expect(vpn.proxyUrl, 'http://127.0.0.1:34567');
      expect(built!.httpProxy, 'http://127.0.0.1:34567');
      expect(primary.httpProxies.last, 'http://127.0.0.1:34567');

      // Simulated sidecar crash must clear the proxy on the active player too.
      platform.simulateCrash();
      for (var i = 0; i < 20 && vpn.state != VpnState.error; i++) {
        await tester.pump(const Duration(milliseconds: 10));
      }
      expect(vpn.state, VpnState.error);
      expect(vpn.proxyUrl, isNull);
      expect(built!.httpProxy, isNull);
      expect(primary.httpProxies.last, isNull);
      await platform.closeEvents();

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );
}
