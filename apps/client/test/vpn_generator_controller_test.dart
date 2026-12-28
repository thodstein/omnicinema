import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_generator_controller.dart';
import 'package:omnicinema/features/vpn/vpn_generator_store.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/features/vpn/vpn_singbox_generator.dart';
import 'package:omnicinema/features/vpn/vpn_warp.dart';
import 'package:omnicinema/features/vpn/vpn_warp_probe.dart';

const _uuid = 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee';

WarpRegistration _registration() {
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

class _FakeRegistrar implements WarpRegistrar {
  int calls = 0;
  Object? error;
  Completer<WarpRegistration>? completer;
  WarpRegistration registration = _registration();

  @override
  Future<WarpRegistration> register() async {
    calls++;
    final pending = completer;
    if (pending != null) return pending.future;
    final failure = error;
    if (failure != null) throw failure;
    return registration;
  }
}

class _FakeProber implements WarpEndpointProber {
  int calls = 0;
  String? host;
  int? port;
  Object? error;
  WarpProbeResult result = const WarpProbeResult(
    ok: true,
    rttMs: 42,
    message: 'WARP endpoint доступен',
    lossPercent: 0,
  );

  @override
  Future<WarpProbeResult> probe(
    String host,
    int port, {
    Duration timeout = const Duration(seconds: 1),
  }) async {
    calls++;
    this.host = host;
    this.port = port;
    if (error != null) throw error!;
    return result;
  }
}

class _FakeVpnPlatform implements VpnPlatform {
  _FakeVpnPlatform({
    this.caps = const VpnCapabilities(
      supported: true,
      engineReady: true,
      platform: 'android',
      engine: 'sing-box libbox',
    ),
  });

  final VpnCapabilities caps;
  VpnState state = VpnState.disconnected;
  final List<VpnConfig> connected = [];

  @override
  Future<VpnCapabilities> capabilities() async => caps;

  @override
  Future<VpnState> status() async => state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    connected.add(config);
    state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    state = VpnState.disconnected;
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

class _FlakyStore implements VpnGeneratorStore {
  bool failRead = false;
  bool failWrite = false;
  String? value;

  @override
  Future<String?> read() async {
    if (failRead) throw Exception('storage marker');
    return value;
  }

  @override
  Future<void> write(String value) async {
    if (failWrite) throw Exception('storage marker');
    this.value = value;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

Future<VpnController> _makeVpn({VpnCapabilities? caps}) async {
  final controller = VpnController(
    platform: _FakeVpnPlatform(
      caps:
          caps ??
          const VpnCapabilities(
            supported: true,
            engineReady: true,
            platform: 'android',
            engine: 'sing-box libbox',
          ),
    ),
    store: _MemoryVpnStore(),
  );
  await controller.init();
  return controller;
}

Future<VpnGeneratorController> _makeGenerator({
  VpnGeneratorStore? store,
  WarpRegistrar? registrar,
  http.Client? httpClient,
  WarpEndpointProber? endpointProber,
  Random? random,
}) async {
  final controller = VpnGeneratorController(
    store: store ?? MemoryVpnGeneratorStore(),
    registrar: registrar,
    httpClient: httpClient,
    endpointProber: endpointProber,
    random: random ?? Random(7),
  );
  await controller.init();
  return controller;
}

void main() {
  test(
    'draft persists across reload including secrets, worker, routing and PAC',
    () async {
      final store = MemoryVpnGeneratorStore();
      final registrar = _FakeRegistrar();
      final first = await _makeGenerator(store: store, registrar: registrar);
      addTearDown(first.dispose);

      expect(first.initialized, isTrue);
      expect(first.loading, isFalse);
      expect(first.initError, isNull);
      expect(first.warp, isNull);

      await first.updateWorker(
        domain: 'Worker.Example.com',
        uuid: _uuid,
        proxyIp: '203.0.113.10',
      );
      await first.updateRouting(
        routingMode: VpnRouteMode.full,
        awgEnabled: false,
        customProxyDomains: const ['API.Example.org', 'api.example.org'],
        customDirectDomains: const ['gosuslugi.ru'],
      );
      await first.updatePac(
        proxyHost: '10.20.30.40',
        proxyPort: 12080,
        fullTunnelMode: true,
        aiGeoLeakGuard: false,
        youtubeProxyEnabled: false,
      );
      await first.registerWarp();

      expect(first.warp, isNotNull);
      expect(store.value, isNotNull);
      final persisted = jsonDecode(store.value!) as Map<String, dynamic>;
      expect(persisted['warp'], isA<Map>());
      expect(
        (persisted['warp'] as Map)['private_key'],
        first.warp!.privateKeyBase64,
      );
      expect((persisted['worker'] as Map)['uuid'], _uuid);
      expect((persisted['pac'] as Map)['proxy_port'], 12080);
      expect((persisted['routing'] as Map)['mode'], 'full');

      final second = await _makeGenerator(store: store);
      addTearDown(second.dispose);
      expect(second.workerDomain, 'Worker.Example.com');
      expect(second.workerUuid, _uuid);
      expect(second.workerProxyIp, '203.0.113.10');
      expect(second.routingMode, VpnRouteMode.full);
      expect(second.awgEnabled, isFalse);
      expect(second.customProxyDomains, ['api.example.org']);
      expect(second.customDirectDomains, ['gosuslugi.ru']);
      expect(second.pacProxyHost, '10.20.30.40');
      expect(second.pacProxyPort, 12080);
      expect(second.pacFullTunnel, isTrue);
      expect(second.pacAiGeoLeakGuard, isFalse);
      expect(second.pacYoutubeProxyEnabled, isFalse);
      expect(second.warp, isNotNull);
      expect(second.warp!.privateKeyBase64, first.warp!.privateKeyBase64);
      expect(second.warp!.ipv4Address, '172.16.0.2');
    },
  );

  test(
    'registerWarp updates WARP state, persists draft and handles errors',
    () async {
      final store = MemoryVpnGeneratorStore();
      final registrar = _FakeRegistrar();
      final controller = await _makeGenerator(
        store: store,
        registrar: registrar,
      );
      addTearDown(controller.dispose);

      await controller.registerWarp();
      expect(registrar.calls, 1);
      expect(controller.warp, isNotNull);
      expect(controller.warp!.ipv4Address, '172.16.0.2');
      expect(controller.warp!.peerPublicKey, warpPeerPublicKey);
      expect(controller.warp!.preset, controller.preset);
      expect(controller.warpError, isNull);
      expect(controller.warpMessage, contains('172.16.0.2'));
      expect(controller.warpBusy, isFalse);
      expect(store.value, contains('"warp"'));

      // Busy state is exposed while the request is pending.
      registrar.completer = Completer<WarpRegistration>();
      final pending = controller.registerWarp();
      await Future<void>.delayed(Duration.zero);
      expect(controller.warpBusy, isTrue);
      registrar.completer!.complete(_registration());
      await pending;
      expect(controller.warpBusy, isFalse);
      registrar.completer = null;

      final failingRegistrar = _FakeRegistrar()
        ..error = WarpRegistrationException(
          'Не удалось зарегистрировать WARP: HTTP 429',
        );
      final failing = await _makeGenerator(registrar: failingRegistrar);
      addTearDown(failing.dispose);
      await failing.registerWarp();
      expect(failing.warp, isNull);
      expect(failing.warpError, contains('HTTP 429'));
      expect(failing.warpBusy, isFalse);

      failingRegistrar.error = Exception('raw marker');
      await failing.registerWarp();
      expect(failing.warpError, isNot(contains('raw marker')));
      expect(failing.warpError, contains('Не удалось зарегистрировать WARP'));
    },
  );

  test('regeneratePreset updates preset and registered WARP config', () async {
    final store = MemoryVpnGeneratorStore();
    final controller = await _makeGenerator(
      store: store,
      registrar: _FakeRegistrar(),
      random: Random(7),
    );
    addTearDown(controller.dispose);
    final initial = controller.preset;
    await controller.registerWarp();
    await controller.regeneratePreset();
    expect(controller.preset.validate(), isEmpty);
    expect(controller.preset.jc, inInclusiveRange(3, 6));
    expect(controller.preset.jmin, inInclusiveRange(40, 60));
    expect(controller.preset.jmax, inInclusiveRange(80, 120));
    expect(controller.preset, isNot(initial));
    expect(controller.warp!.preset, controller.preset);
    expect(store.value, contains('"preset"'));
  });

  test(
    'probeWarpEndpoint uses endpoint settings and reports failures',
    () async {
      final prober = _FakeProber();
      final controller = await _makeGenerator(
        registrar: _FakeRegistrar(),
        endpointProber: prober,
      );
      addTearDown(controller.dispose);
      await controller.registerWarp();
      await controller.probeWarpEndpoint();
      expect(prober.calls, 1);
      expect(prober.host, warpDefaultEndpointHost);
      expect(prober.port, warpDefaultEndpointPort);
      expect(controller.probeResult, isNotNull);
      expect(controller.probeResult!.ok, isTrue);
      expect(controller.probeResult!.message, contains('доступен'));
      expect(controller.probeBusy, isFalse);

      prober.error = Exception('raw probe marker');
      await controller.probeWarpEndpoint();
      expect(controller.probeResult!.ok, isFalse);
      expect(controller.probeResult!.message, isNot(contains('raw probe')));
    },
  );

  test(
    'generateAndApply requires a channel and applies Worker-only profile',
    () async {
      final vpn = await _makeVpn();
      final controller = await _makeGenerator(registrar: _FakeRegistrar());
      addTearDown(controller.dispose);

      expect(await controller.generateAndApply(vpn), isFalse);
      expect(controller.applyError, contains('хотя бы один канал'));
      expect(controller.applyMessage, isNull);
      expect(vpn.config, isNull);

      await controller.updateWorker(
        domain: 'Worker.Example.com',
        uuid: _uuid.toUpperCase(),
        proxyIp: '203.0.113.10',
      );
      expect(await controller.generateAndApply(vpn), isTrue);
      expect(controller.applyError, isNull);
      expect(controller.applyMessage, contains('Профиль VPN'));
      expect(controller.applyBusy, isFalse);
      expect(vpn.config, isNotNull);
      final raw = vpn.config!.rawJson;
      expect(raw, contains('cf-worker-vless-out'));
      expect(raw, contains('"server_name": "worker.example.com"'));
      expect(raw, contains('"uuid": "$_uuid"'));
      expect(raw, contains('/?ed=2048&proxyip=203.0.113.10:443'));
      expect(raw, isNot(contains('warp-amnezia-out')));
      expect(
        vpn.config!.outboundTags,
        containsAll(['primary-auto-out', 'youtube-out', 'direct-out']),
      );

      await controller.updateWorker(uuid: 'bad uuid');
      expect(await controller.generateAndApply(vpn), isFalse);
      expect(controller.applyError, contains('UUID Worker'));
      expect(controller.applyError, isNot(contains('bad uuid')));
    },
  );

  test(
    'generateAndApply reports honest unsupported-platform message on web',
    () async {
      final vpn = await _makeVpn(
        caps: const VpnCapabilities.unsupported(
          platform: 'web',
          reason: 'VPN недоступен',
        ),
      );
      final controller = await _makeGenerator();
      addTearDown(controller.dispose);
      await controller.updateWorker(domain: 'worker.example.com', uuid: _uuid);
      expect(await controller.generateAndApply(vpn), isTrue);
      expect(controller.applyMessage, contains('недоступен'));
      expect(vpn.config, isNotNull);
      expect(vpn.state, VpnState.unsupported);
    },
  );

  test('checkWorker probes service status and handles failures', () async {
    final requests = <http.Request>[];
    var handler = () async => http.Response('Service status: OK\n', 200);
    final client = MockClient((request) async {
      requests.add(request);
      return handler();
    });
    final controller = await _makeGenerator(httpClient: client);
    addTearDown(controller.dispose);

    await controller.updateWorker(domain: 'Worker.Example.com');
    expect(await controller.checkWorker(), isTrue);
    expect(controller.workerCheckOk, isTrue);
    expect(controller.workerCheckMessage, contains('Service status: OK'));
    expect(controller.workerCheckBusy, isFalse);
    expect(requests, hasLength(1));
    expect(requests.single.method, 'GET');
    expect(requests.single.url.toString(), 'https://worker.example.com/');

    handler = () async => http.Response('down', 503);
    expect(await controller.checkWorker(), isFalse);
    expect(controller.workerCheckOk, isFalse);
    expect(controller.workerCheckMessage, contains('HTTP 503'));

    handler = () async => http.Response('hello', 200);
    expect(await controller.checkWorker(), isFalse);
    expect(controller.workerCheckMessage, contains('Service status: OK'));

    handler = () async => throw TimeoutException('slow');
    expect(await controller.checkWorker(), isFalse);
    expect(controller.workerCheckMessage, contains('5 секунд'));

    handler = () async => throw Exception('RAW_NETWORK_MARKER');
    expect(await controller.checkWorker(), isFalse);
    expect(
      controller.workerCheckMessage,
      isNot(contains('RAW_NETWORK_MARKER')),
    );
    expect(controller.workerCheckMessage, contains('Не удалось подключиться'));

    final before = requests.length;
    await controller.updateWorker(domain: 'bad_domain');
    expect(await controller.checkWorker(), isFalse);
    expect(requests.length, before);
    expect(controller.workerCheckMessage, contains('домен'));
  });

  test('buildPac and refreshPac preview and validate PAC settings', () async {
    final controller = await _makeGenerator();
    addTearDown(controller.dispose);

    await controller.refreshPac();
    expect(controller.pacError, isNull);
    expect(controller.pacPreview, isNotNull);
    expect(controller.pacPreview!, contains('FindProxyForURL'));
    expect(controller.pacPreview!, contains('var PHONE_IP = "127.0.0.1";'));
    expect(controller.pacPreview!, isNot(contains('{{')));
    expect(controller.buildPac(), controller.pacPreview);

    await controller.updateRouting(
      customProxyDomains: const ['API.Example.org'],
    );
    await controller.refreshPac();
    expect(
      controller.pacPreview,
      contains('var CUSTOM_PROXY_DOMAINS = ["api.example.org"];'),
    );

    await controller.updatePac(proxyHost: '999.1.1.1');
    await controller.refreshPac();
    expect(controller.pacPreview, isNull);
    expect(controller.pacError, contains('IPv4'));

    await controller.updatePac(
      proxyHost: '10.20.30.40',
      proxyPort: 12080,
      fullTunnelMode: true,
      youtubeProxyEnabled: false,
    );
    await controller.refreshPac();
    expect(controller.pacError, isNull);
    expect(controller.pacPreview, contains('var PHONE_IP = "10.20.30.40";'));
    expect(controller.pacPreview, contains('var PROXY_PORT = 12080;'));
    expect(controller.pacPreview, contains('var FULL_TUNNEL_MODE = true;'));
    expect(
      controller.pacPreview,
      contains('var YOUTUBE_PROXY_ENABLED = false;'),
    );

    await controller.updateRouting(customProxyDomains: const ['bad_domain']);
    await controller.refreshPac();
    expect(controller.pacPreview, isNull);
    expect(controller.pacError, contains('домен'));
  });

  test('init error is surfaced and retry/reset work', () async {
    final store = _FlakyStore()..failRead = true;
    final controller = VpnGeneratorController(
      store: store,
      registrar: _FakeRegistrar(),
    );
    addTearDown(controller.dispose);
    await controller.init();
    expect(controller.initError, isNotNull);
    expect(controller.initError, isNot(contains('storage marker')));
    expect(controller.initialized, isFalse);
    expect(controller.loading, isFalse);

    await controller.resetDraft();
    expect(controller.initError, isNull);
    expect(controller.initialized, isTrue);

    store.failRead = false;
    store.value = const VpnGeneratorDraft(
      workerDomain: 'worker.example.com',
      workerUuid: _uuid,
    ).encode();
    await controller.init();
    expect(controller.initError, isNull);
    expect(controller.initialized, isTrue);
    expect(controller.workerDomain, 'worker.example.com');

    store.failWrite = true;
    await controller.updateWorker(domain: 'other.example.com');
    expect(controller.storageError, isNotNull);
    expect(controller.storageError, isNot(contains('storage marker')));
  });

  test('decode rejects corrupted draft json', () {
    expect(() => VpnGeneratorDraft.decode('not json'), throwsFormatException);
    expect(() => VpnGeneratorDraft.decode('[]'), throwsFormatException);
  });
}
