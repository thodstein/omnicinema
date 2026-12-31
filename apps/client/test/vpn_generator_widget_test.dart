import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/settings/translation_preferences.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_generator_controller.dart';
import 'package:omnicinema/features/vpn/vpn_generator_screen.dart';
import 'package:omnicinema/features/vpn/vpn_generator_store.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/features/vpn/vpn_warp.dart';
import 'package:omnicinema/features/vpn/vpn_warp_probe.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _uuid = 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee';

class _FakeInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    return const InstallResult(
      installed: true,
      message: 'Обновление установлено (тест)',
    );
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'Обновление установлено (тест)',
    );
  }
}

class _MemoryVpnStore implements VpnConfigStore {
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

class _FakeVpnPlatform implements VpnPlatform {
  VpnState state = VpnState.disconnected;

  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox',
  );

  @override
  Future<VpnState> status() async => state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    state = VpnState.disconnected;
  }
}

class _FakeRegistrar implements WarpRegistrar {
  int calls = 0;

  @override
  Future<WarpRegistration> register() async {
    calls++;
    return WarpRegistration(
      privateKeyBase64: base64Encode(List<int>.filled(32, 5)),
      publicKeyBase64: base64Encode(List<int>.filled(32, 6)),
      peerPublicKey: warpPeerPublicKey,
      ipv4Address: '172.16.0.2',
      ipv6Address: '2606:4700:110:8a36:df92:102a:9602:fa18',
      clientIdBase64: 'AAAABBBBCCCCDDDD',
      reserved: const [0, 0, 0],
    );
  }
}

class _FakeProber implements WarpEndpointProber {
  @override
  Future<WarpProbeResult> probe(
    String host,
    int port, {
    Duration timeout = const Duration(seconds: 1),
  }) async {
    return const WarpProbeResult(
      ok: true,
      rttMs: 25,
      message: 'WARP endpoint доступен',
      lossPercent: 0,
    );
  }
}

class _FlakyStore implements VpnGeneratorStore {
  bool failRead = true;
  String? value;

  @override
  Future<String?> read() async {
    if (failRead) throw Exception('storage marker');
    return value;
  }

  @override
  Future<void> write(String value) async {
    this.value = value;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

Future<VpnController> _makeVpn() async {
  final controller = VpnController(
    platform: _FakeVpnPlatform(),
    store: _MemoryVpnStore(),
  );
  await controller.init();
  return controller;
}

Future<VpnGeneratorController> _makeGenerator({
  VpnGeneratorStore? store,
  WarpRegistrar? registrar,
  http.Client? httpClient,
}) async {
  final controller = VpnGeneratorController(
    store: store ?? MemoryVpnGeneratorStore(),
    registrar: registrar ?? _FakeRegistrar(),
    httpClient:
        httpClient ??
        MockClient((request) async => http.Response('Service status: OK', 200)),
    endpointProber: _FakeProber(),
    random: Random(7),
  );
  await controller.init();
  return controller;
}

Widget _wrap(Widget child) => MaterialApp(theme: OmniTheme.dark(), home: child);

Future<void> _pumpGenerator(
  WidgetTester tester, {
  required VpnController vpn,
  required VpnGeneratorController generator,
}) async {
  await tester.pumpWidget(
    _wrap(VpnGeneratorScreen(vpnController: vpn, controller: generator)),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('settings screen opens VPN generator via factory', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final updateService = UpdateService(
      client: MockClient((request) async => http.Response('{}', 404)),
      currentVersion: AppVersion.parse('0.1.0', build: 1),
      requireSignature: false,
      manifestUrls: const [],
      mirrorTemplates: const [],
      installer: _FakeInstaller(),
      platformKey: 'android',
    );
    final updateController = UpdateController(service: updateService);
    final accountController = AccountController(
      client: PocketBaseClient(
        client: MockClient((request) async => http.Response('{}', 200)),
        baseUrl: 'https://pb.example',
      ),
      preferences: prefs,
    );
    await accountController.init();
    final generatorStore = MemoryVpnGeneratorStore();
    var factoryCalls = 0;
    final registrar = _FakeRegistrar();
    await tester.pumpWidget(
      _wrap(
        SettingsScreen(
          updateController: updateController,
          vpnController: vpn,
          accountController: accountController,
          translationPreferencesStore: MemoryTranslationPreferencesStore(),
          vpnGeneratorControllerFactory: () {
            factoryCalls++;
            return VpnGeneratorController(
              store: generatorStore,
              registrar: registrar,
              httpClient: MockClient(
                (request) async => http.Response('Service status: OK', 200),
              ),
              endpointProber: _FakeProber(),
              random: Random(7),
            );
          },
        ),
      ),
    );
    await tester.pumpAndSettle();

    final button = find.byKey(const Key('vpn-generator-button'));
    await tester.ensureVisible(button);
    await tester.pumpAndSettle();
    expect(find.text('Собрать профиль (WARP / Worker)'), findsOneWidget);
    await tester.tap(button);
    await tester.pumpAndSettle();

    expect(factoryCalls, 1);
    expect(find.text('Генератор профилей VPN'), findsOneWidget);
    expect(find.byKey(const Key('vpn-warp-register-button')), findsOneWidget);
    expect(find.text('Зарегистрировать WARP'), findsOneWidget);
    expect(registrar.calls, 0);
  });

  testWidgets('WARP registration shows IPv4 and endpoint', (tester) async {
    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final registrar = _FakeRegistrar();
    final generator = await _makeGenerator(registrar: registrar);
    addTearDown(generator.dispose);
    await _pumpGenerator(tester, vpn: vpn, generator: generator);

    await tester.tap(find.byKey(const Key('vpn-warp-register-button')));
    await tester.pumpAndSettle();

    expect(registrar.calls, 1);
    expect(generator.warp, isNotNull);
    expect(find.byKey(const Key('vpn-warp-ipv4')), findsOneWidget);
    expect(find.text('IPv4: 172.16.0.2'), findsOneWidget);
    expect(find.byKey(const Key('vpn-warp-endpoint')), findsOneWidget);
    expect(find.text('Endpoint: 162.159.192.1:2408'), findsOneWidget);
  });

  testWidgets('Worker-only profile generates and applies to VPN controller', (
    tester,
  ) async {
    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final generator = await _makeGenerator();
    addTearDown(generator.dispose);
    await _pumpGenerator(tester, vpn: vpn, generator: generator);

    await tester.enterText(
      find.byKey(const Key('vpn-worker-domain-field')),
      'Worker.Example.com',
    );
    await tester.enterText(
      find.byKey(const Key('vpn-worker-uuid-field')),
      _uuid.toUpperCase(),
    );
    await tester.enterText(
      find.byKey(const Key('vpn-worker-proxyip-field')),
      '203.0.113.10',
    );
    await tester.pumpAndSettle();

    final applyButton = find.byKey(const Key('vpn-generate-apply-button'));
    await tester.dragUntilVisible(
      applyButton,
      find.byType(ListView),
      const Offset(0, -250),
    );
    await tester.pumpAndSettle();
    await tester.tap(applyButton);
    await tester.pumpAndSettle();

    expect(vpn.config, isNotNull);
    final raw = vpn.config!.rawJson;
    expect(raw, contains('cf-worker-vless-out'));
    expect(raw, contains('"server_name": "worker.example.com"'));
    expect(raw, contains('"uuid": "$_uuid"'));
    expect(raw, contains('/?ed=2048&proxyip=203.0.113.10:443'));
    expect(raw, isNot(contains('warp-amnezia-out')));
    expect(
      find.byKey(const Key('vpn-generator-apply-message')),
      findsOneWidget,
    );
    expect(
      find.textContaining('Профиль VPN сформирован и применён'),
      findsOneWidget,
    );
    expect(find.byKey(const Key('vpn-generator-apply-error')), findsNothing);
  });

  testWidgets('generate without channels shows Russian error', (tester) async {
    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final generator = await _makeGenerator();
    addTearDown(generator.dispose);
    await _pumpGenerator(tester, vpn: vpn, generator: generator);

    final applyButton = find.byKey(const Key('vpn-generate-apply-button'));
    await tester.dragUntilVisible(
      applyButton,
      find.byType(ListView),
      const Offset(0, -250),
    );
    await tester.pumpAndSettle();
    await tester.tap(applyButton);
    await tester.pumpAndSettle();

    expect(vpn.config, isNull);
    expect(find.byKey(const Key('vpn-generator-apply-error')), findsOneWidget);
    expect(find.textContaining('хотя бы один канал'), findsOneWidget);
  });

  testWidgets('PAC preview is generated, edited and copied to clipboard', (
    tester,
  ) async {
    final clipboardCalls = <MethodCall>[];
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async {
        if (call.method == 'Clipboard.setData') {
          clipboardCalls.add(call);
        }
        return null;
      },
    );
    addTearDown(() {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      );
    });

    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final generator = await _makeGenerator();
    addTearDown(generator.dispose);
    await _pumpGenerator(tester, vpn: vpn, generator: generator);

    final pacButton = find.byKey(const Key('vpn-pac-generate-button'));
    await tester.dragUntilVisible(
      pacButton,
      find.byType(ListView),
      const Offset(0, -250),
    );
    await tester.pumpAndSettle();
    await tester.tap(pacButton);
    await tester.pumpAndSettle();

    expect(find.text('PAC-скрипт'), findsOneWidget);
    final previewFinder = find.byKey(const Key('vpn-pac-preview'));
    expect(previewFinder, findsOneWidget);
    final previewText = tester.widget<Text>(previewFinder).data!;
    expect(previewText, contains('FindProxyForURL'));
    expect(previewText, contains('var PHONE_IP = "127.0.0.1";'));
    expect(previewText, isNot(contains('{{')));

    await tester.enterText(
      find.byKey(const Key('vpn-pac-host-field')),
      '10.20.30.40',
    );
    await tester.pumpAndSettle();
    final updatedPreview = tester
        .widget<Text>(find.byKey(const Key('vpn-pac-preview')))
        .data!;
    expect(updatedPreview, contains('var PHONE_IP = "10.20.30.40";'));

    await tester.tap(find.byKey(const Key('vpn-pac-copy-button')));
    await tester.pumpAndSettle();

    expect(clipboardCalls, hasLength(1));
    final args = clipboardCalls.single.arguments as Map;
    final copied = args['text'] as String;
    expect(copied, contains('FindProxyForURL'));
    expect(copied, contains('var PHONE_IP = "10.20.30.40";'));
    expect(copied, isNot(contains('{{')));
    expect(find.textContaining('скопирован'), findsOneWidget);
  });

  testWidgets('loading error shows retry and recovers', (tester) async {
    final vpn = await _makeVpn();
    addTearDown(vpn.dispose);
    final store = _FlakyStore();
    final generator = VpnGeneratorController(
      store: store,
      registrar: _FakeRegistrar(),
      httpClient: MockClient(
        (request) async => http.Response('Service status: OK', 200),
      ),
      endpointProber: _FakeProber(),
    );
    addTearDown(generator.dispose);
    await tester.pumpWidget(
      _wrap(VpnGeneratorScreen(vpnController: vpn, controller: generator)),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('vpn-generator-load-error')), findsOneWidget);
    expect(
      find.textContaining('Не удалось загрузить черновик'),
      findsOneWidget,
    );

    store.failRead = false;
    await tester.tap(find.byKey(const Key('vpn-generator-retry-button')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('vpn-generator-load-error')), findsNothing);
    expect(find.byKey(const Key('vpn-warp-register-button')), findsOneWidget);
  });
}
