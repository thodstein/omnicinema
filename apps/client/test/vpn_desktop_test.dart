import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/vpn/vpn_analysis.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_desktop_core.dart';
import 'package:omnicinema/features/vpn/vpn_hub_probe.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';

class FakeProcess implements VpnProcessHandle {
  FakeProcess({this.pid = 1001, this.stderrText = ''});

  @override
  final int pid;
  final Completer<int> _exit = Completer<int>();
  String stderrText;
  bool killed = false;

  void finish(int code) {
    if (!_exit.isCompleted) _exit.complete(code);
  }

  @override
  Future<int> get exitCode => _exit.future;

  @override
  Future<String> readStderr() async => stderrText;

  @override
  void kill() {
    killed = true;
    finish(-15);
  }
}

class FakeLauncher implements VpnProcessLauncher {
  String? binary = '/usr/bin/sing-box';
  int freePort = 23456;
  String versionOutput = 'sing-box version 1.12.0\nEnvironment: go1.24';
  bool earlyExit = false;
  int earlyExitCode = 1;
  String earlyStderr = 'invalid config';
  final List<List<String>> started = [];
  final List<String> kills = [];
  final Set<int> alivePids = {};
  final List<FakeProcess> processes = [];

  @override
  Future<bool> isPidAlive(int pid) async => alivePids.contains(pid);

  @override
  void killPid(int pid) {
    kills.add('pid:$pid');
    alivePids.remove(pid);
  }

  @override
  Future<String?> findExecutable(String name) async => binary;

  @override
  Future<CommandResult> run(String executable, List<String> args) async {
    if (args.isNotEmpty && args.first == 'version') {
      return CommandResult(0, versionOutput, '');
    }
    return const CommandResult(0, '', '');
  }

  @override
  Future<VpnProcessHandle> start(
    String executable,
    List<String> args, {
    String? workingDirectory,
  }) async {
    started.add([executable, ...args]);
    final process = FakeProcess(
      pid: 1000 + processes.length,
      stderrText: earlyStderr,
    );
    if (earlyExit) {
      process.finish(earlyExitCode);
    }
    processes.add(process);
    return process;
  }

  @override
  Future<int> allocateFreePort() async => freePort;
}

class FakeProxyController implements SystemProxyController {
  String? unsupportedReason;
  bool failApply = false;
  Map<String, dynamic> snapshotValue = {
    '_supported': true,
    'mode': "'none'",
    'ProxyEnable': '0x0',
    'ProxyServer': null,
  };
  final List<(String, int)> applied = [];
  final List<Map<String, dynamic>> restored = [];
  int snapshotCalls = 0;

  @override
  Future<String?> checkSupported() async => unsupportedReason;

  @override
  Future<Map<String, dynamic>> snapshot() async {
    snapshotCalls++;
    return Map<String, dynamic>.from(snapshotValue);
  }

  @override
  Future<void> apply(String host, int port) async {
    if (failApply) {
      throw VpnPlatformException('Не удалось включить системный прокси: тест');
    }
    applied.add((host, port));
  }

  @override
  Future<void> restore(Map<String, dynamic> snapshot) async {
    restored.add(Map<String, dynamic>.from(snapshot));
  }
}

class MemoryVpnStateStore implements DesktopVpnStateStore {
  String? state;
  final Map<String, String> configs = {};
  final List<String> deletedConfigs = [];
  int counter = 0;

  @override
  Future<String?> read() async => state;

  @override
  Future<void> write(String value) async {
    state = value;
  }

  @override
  Future<void> delete() async {
    state = null;
  }

  @override
  Future<String> writeConfig(String id, String content) async {
    final path = '/vpn-state/${id}_${counter++}.json';
    configs[path] = content;
    return path;
  }

  @override
  Future<void> deleteConfig(String path) async {
    deletedConfigs.add(path);
    configs.remove(path);
  }
}

class FakeVpnPlatform implements VpnPlatform {
  FakeVpnPlatform({
    this.caps = const VpnCapabilities(
      supported: true,
      engineReady: true,
      platform: 'android',
      engine: 'sing-box libbox',
    ),
    this.initialState = VpnState.disconnected,
  });

  VpnCapabilities caps;
  VpnState initialState;
  VpnState current = VpnState.disconnected;
  String? connectError;
  final List<VpnConfig> connected = [];

  @override
  Future<VpnCapabilities> capabilities() async => caps;

  @override
  Future<VpnState> status() async => current;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    if (connectError != null) throw VpnPlatformException(connectError!);
    connected.add(config);
    current = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    current = VpnState.disconnected;
  }
}

VpnConfig _config(String json) => SingBoxConfigParser.parse(json);

void main() {
  test('SingBoxDesktopConfig strips tun, adds loopback mixed inbound and route.final', () {
    final raw = jsonEncode({
      'inbounds': [
        {
          'type': 'tun',
          'tag': 'tun-in',
          'address': ['172.19.0.1/30'],
        },
      ],
      'outbounds': [
        {'type': 'direct', 'tag': 'direct'},
        {'type': 'vless', 'tag': 'proxy', 'server': 'vpn.example'},
      ],
      'route': {
        'rules': [
          {'ip_is_private': true, 'outbound': 'direct'},
        ],
      },
    });
    final result = SingBoxDesktopConfig.prepare(raw, port: 21000);
    expect(result.port, 21000);
    final decoded = jsonDecode(result.json) as Map<String, dynamic>;
    final inbounds = (decoded['inbounds'] as List).cast<Map<String, dynamic>>();
    expect(inbounds.any((i) => i['type'] == 'tun'), isFalse);
    final mixed = inbounds.singleWhere((i) => i['type'] == 'mixed');
    expect(mixed['listen'], '127.0.0.1');
    expect(mixed['listen_port'], 21000);
    expect(decoded['route']['final'], 'proxy');
    expect((decoded['route']['rules'] as List), hasLength(1));

    // Existing loopback mixed inbound is reused; public listeners are dropped.
    final existing = jsonEncode({
      'inbounds': [
        {'type': 'mixed', 'listen': '127.0.0.1', 'listen_port': 10808},
        {'type': 'http', 'listen': '0.0.0.0', 'listen_port': 8888},
      ],
      'outbounds': [
        {'type': 'socks', 'tag': 'main', 'server': 'vpn.example'},
      ],
      'route': {'final': 'direct'},
    });
    final reused = SingBoxDesktopConfig.prepare(existing, port: 21000);
    expect(reused.port, 10808);
    final reusedJson = jsonDecode(reused.json) as Map<String, dynamic>;
    final reusedInbounds = (reusedJson['inbounds'] as List)
        .cast<Map<String, dynamic>>();
    expect(reusedInbounds.any((i) => i['type'] == 'mixed'), isTrue);
    expect(reusedInbounds.any((i) => i['listen'] == '0.0.0.0'), isFalse);
    expect(reusedJson['route']['final'], 'direct');

    expect(
      () => SingBoxDesktopConfig.prepare('not json', port: 1),
      throwsFormatException,
    );
    expect(
      () => SingBoxDesktopConfig.prepare('{"outbounds":[]}', port: 1),
      throwsFormatException,
    );
  });

  test('analyzeSingBoxConfig warns about DNS leaks and desktop proxy mode', () {
    final noDns = jsonEncode({
      'outbounds': [
        {'type': 'vless', 'tag': 'proxy'},
      ],
    });
    final w1 = analyzeSingBoxConfig(noDns, platform: 'android');
    expect(w1, hasLength(1));
    expect(w1.single, contains('DNS не настроен'));

    final plainDns = jsonEncode({
      'dns': {
        'servers': [
          {'address': '8.8.8.8'},
          {'address': 'udp://1.1.1.1'},
        ],
      },
      'outbounds': [
        {'type': 'vless', 'tag': 'proxy'},
      ],
    });
    final w2 = analyzeSingBoxConfig(plainDns, platform: 'windows');
    expect(w2, hasLength(2));
    expect(w2.any((w) => w.contains('DNS без шифрования')), isTrue);
    expect(w2.any((w) => w.contains('8.8.8.8')), isTrue);
    expect(w2.any((w) => w.contains('системный прокси')), isTrue);

    final secureDns = jsonEncode({
      'dns': {
        'servers': [
          {'address': 'tls://1.1.1.1', 'tag': 'cf'},
          {'type': 'https', 'server': 'dns.google', 'tag': 'google'},
          {'address': 'fakeip', 'tag': 'fake'},
          {'address': 'local', 'tag': 'local'},
        ],
      },
      'outbounds': [
        {'type': 'vless', 'tag': 'proxy'},
      ],
    });
    expect(analyzeSingBoxConfig(secureDns, platform: 'android'), isEmpty);
    expect(analyzeSingBoxConfig('broken', platform: 'linux'), isEmpty);
  });

  test('DesktopSingBoxVpnPlatform connects sidecar, applies/restores system proxy and recovers', () async {
    final launcher = FakeLauncher();
    final proxy = FakeProxyController();
    final store = MemoryVpnStateStore();
    final platform = DesktopSingBoxVpnPlatform(
      launcher: launcher,
      proxy: proxy,
      stateStore: store,
      platformName: 'linux',
      startupDelay: const Duration(milliseconds: 5),
    );
    final caps = await platform.capabilities();
    expect(caps.supported, isTrue);
    expect(caps.engineReady, isTrue);
    expect(caps.platform, 'linux');
    expect(caps.engine, contains('sidecar'));
    expect(caps.engineVersion, 'sing-box version 1.12.0');
    expect(await platform.prepare(), isTrue);
    expect(await platform.status(), VpnState.disconnected);
    expect(platform.proxyUrl, isNull);

    final config = _config(
      jsonEncode({
        'inbounds': [
          {'type': 'tun', 'tag': 'tun-in'},
        ],
        'outbounds': [
          {'type': 'vless', 'tag': 'proxy', 'server': 'vpn.example'},
        ],
      }),
    );
    await platform.connect(config);
    expect(await platform.status(), VpnState.connected);
    expect(await platform.lastError(), isNull);
    expect(platform.proxyUrl, 'http://127.0.0.1:23456');
    expect(launcher.started, hasLength(1));
    expect(launcher.started.single.sublist(0, 3), [
      '/usr/bin/sing-box',
      'run',
      '-c',
    ]);
    final configPath = launcher.started.single[3];
    final written =
        jsonDecode(store.configs[configPath]!) as Map<String, dynamic>;
    final inbound = (written['inbounds'] as List)
        .cast<Map<String, dynamic>>()
        .single;
    expect(inbound['type'], 'mixed');
    expect(inbound['listen'], '127.0.0.1');
    expect(inbound['listen_port'], 23456);
    expect(proxy.applied, [('127.0.0.1', 23456)]);
    expect(store.state, isNotNull);
    final saved = jsonDecode(store.state!) as Map<String, dynamic>;
    expect(saved['pid'], 1000);
    expect(saved['configPath'], configPath);
    expect(saved['proxy']['ProxyEnable'], '0x0');

    await platform.disconnect();
    expect(platform.proxyUrl, isNull);
    expect(launcher.processes.single.killed, isTrue);
    expect(proxy.restored, hasLength(1));
    expect(proxy.restored.single['ProxyEnable'], '0x0');
    expect(store.configs, isEmpty);
    expect(store.deletedConfigs, contains(configPath));
    expect(store.state, isNull);
    expect(await platform.status(), VpnState.disconnected);

    // Unexpected sidecar exit restores proxy and reports error.
    await platform.connect(config);
    final process = launcher.processes.last;
    process.finish(9);
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(await platform.status(), VpnState.error);
    expect(await platform.lastError(), contains('неожиданно завершился'));
    expect(platform.proxyUrl, isNull);
    expect(proxy.restored, hasLength(2));
    expect(store.configs, isEmpty);
    expect(store.state, isNull);
  });

  test('DesktopSingBoxVpnPlatform handles missing engine, apply failure and early exit cleanly', () async {
    final launcher = FakeLauncher()..binary = null;
    final proxy = FakeProxyController();
    final store = MemoryVpnStateStore();
    final missing = DesktopSingBoxVpnPlatform(
      launcher: launcher,
      proxy: proxy,
      stateStore: store,
      platformName: 'windows',
    );
    final caps = await missing.capabilities();
    expect(caps.supported, isFalse);
    expect(caps.engineReady, isFalse);
    expect(caps.reason, contains('Не найден sing-box.exe'));
    await expectLater(
      () => missing.connect(
        _config('{"outbounds":[{"type":"vless","tag":"proxy"}]}'),
      ),
      throwsA(isA<VpnPlatformException>()),
    );

    // Linux without gsettings is honestly unsupported.
    final proxyUnsupported = FakeProxyController()
      ..unsupportedReason = 'Системный прокси Linux недоступен: нет gsettings';
    final linux = DesktopSingBoxVpnPlatform(
      launcher: FakeLauncher(),
      proxy: proxyUnsupported,
      stateStore: MemoryVpnStateStore(),
      platformName: 'linux',
    );
    final linuxCaps = await linux.capabilities();
    expect(linuxCaps.supported, isFalse);
    expect(linuxCaps.reason, contains('gsettings'));

    // Proxy apply failure kills the process and restores/cleans files.
    final launcher2 = FakeLauncher();
    final proxy2 = FakeProxyController()..failApply = true;
    final store2 = MemoryVpnStateStore();
    final failing = DesktopSingBoxVpnPlatform(
      launcher: launcher2,
      proxy: proxy2,
      stateStore: store2,
      platformName: 'linux',
      startupDelay: const Duration(milliseconds: 5),
    );
    await failing.capabilities();
    await expectLater(
      () => failing.connect(
        _config('{"outbounds":[{"type":"vless","tag":"proxy"}]}'),
      ),
      throwsA(
        isA<VpnPlatformException>().having(
          (e) => e.message,
          'message',
          contains('Не удалось включить системный прокси'),
        ),
      ),
    );
    expect(launcher2.processes.single.killed, isTrue);
    expect(store2.configs, isEmpty);
    expect(store2.state, isNull);
    expect(proxy2.restored, hasLength(1));
    expect(await failing.status(), VpnState.error);
    expect(failing.proxyUrl, isNull);

    // Immediate sidecar exit produces stderr details and cleans up.
    final launcher3 = FakeLauncher()
      ..earlyExit = true
      ..earlyExitCode = 1
      ..earlyStderr = 'FATAL bad config line';
    final proxy3 = FakeProxyController();
    final store3 = MemoryVpnStateStore();
    final early = DesktopSingBoxVpnPlatform(
      launcher: launcher3,
      proxy: proxy3,
      stateStore: store3,
      platformName: 'linux',
      startupDelay: const Duration(milliseconds: 5),
    );
    await early.capabilities();
    await expectLater(
      () => early.connect(
        _config('{"outbounds":[{"type":"vless","tag":"proxy"}]}'),
      ),
      throwsA(
        isA<VpnPlatformException>().having(
          (e) => e.message,
          'message',
          allOf(contains('код 1'), contains('bad config')),
        ),
      ),
    );
    expect(proxy3.applied, isEmpty);
    expect(store3.configs, isEmpty);
    expect(store3.state, isNull);
  });

  test('DesktopSingBoxVpnPlatform recovers stale state on startup', () async {
    final launcher = FakeLauncher()..alivePids.add(4242);
    final proxy = FakeProxyController();
    final store = MemoryVpnStateStore();
    store.state = jsonEncode({
      'pid': 4242,
      'proxy': {
        '_supported': true,
        'ProxyEnable': '0x1',
        'ProxyServer': '127.0.0.1:19999',
      },
      'configPath': '/vpn-state/vpn-old.json',
    });
    store.configs['/vpn-state/vpn-old.json'] = '{"secret":"stale"}';
    final platform = DesktopSingBoxVpnPlatform(
      launcher: launcher,
      proxy: proxy,
      stateStore: store,
      platformName: 'windows',
    );
    final caps = await platform.capabilities();
    expect(caps.supported, isTrue);
    expect(launcher.kills, contains('pid:4242'));
    expect(proxy.restored, hasLength(1));
    expect(proxy.restored.single['ProxyServer'], '127.0.0.1:19999');
    expect(store.configs, isEmpty);
    expect(store.deletedConfigs, contains('/vpn-state/vpn-old.json'));
    expect(store.state, isNull);
    expect(await platform.status(), VpnState.disconnected);
    expect(platform.proxyUrl, isNull);
  });

  test('VpnController reports DNS warnings and Hub connectivity (with LAN hint when connected)', () async {
    final platform = FakeVpnPlatform(
      caps: const VpnCapabilities(
        supported: true,
        engineReady: true,
        platform: 'windows',
        engine: 'sing-box (sidecar) + системный прокси',
      ),
    );
    final store = _MemoryVpnStore();
    var probeResult = const HubProbeResult(
      ok: true,
      message: 'Hub доступен по адресу http://192.168.1.10:8080',
      isLocalNetwork: true,
    );
    var probeCalls = 0;
    final controller = VpnController(
      platform: platform,
      store: store,
      hubProbe: () async {
        probeCalls++;
        return probeResult;
      },
    );
    await controller.init();
    expect(controller.canCheckHub, isTrue);
    expect(controller.warnings, isEmpty);

    final saved = await controller.saveConfigText(
      jsonEncode({
        'dns': {
          'servers': [
            {'address': '8.8.8.8'},
          ],
        },
        'outbounds': [
          {'type': 'vless', 'tag': 'proxy'},
        ],
      }),
    );
    expect(saved, isTrue);
    expect(controller.warnings, hasLength(2));
    expect(
      controller.warnings.any((w) => w.contains('DNS без шифрования')),
      isTrue,
    );
    expect(
      controller.warnings.any((w) => w.contains('системный прокси')),
      isTrue,
    );

    await controller.checkHubConnectivity();
    expect(probeCalls, 1);
    expect(controller.hubCheckOk, isTrue);
    expect(controller.hubCheckMessage, contains('Hub доступен'));
    expect(controller.hubCheckMessage, isNot(contains('локальной сети')));

    await controller.connect();
    expect(controller.state, VpnState.connected);
    await controller.checkHubConnectivity();
    expect(controller.hubCheckMessage, contains('Hub в локальной сети'));

    probeResult = const HubProbeResult(
      ok: false,
      message: 'Hub недоступен по адресу http://hub.example:8080',
    );
    await controller.checkHubConnectivity();
    expect(controller.hubCheckOk, isFalse);
    expect(controller.hubCheckMessage, contains('недоступен'));

    await controller.removeConfig();
    expect(controller.warnings, isEmpty);
    expect(controller.hubCheckMessage, isNull);
    controller.dispose();
  });

  test(
    'VpnController clears proxy and notifies when sing-box crashes',
    () async {
      final launcher = FakeLauncher();
      final proxy = FakeProxyController();
      final store = MemoryVpnStateStore();
      final platform = DesktopSingBoxVpnPlatform(
        launcher: launcher,
        proxy: proxy,
        stateStore: store,
        platformName: 'linux',
        startupDelay: const Duration(milliseconds: 5),
      );
      final controller = VpnController(
        platform: platform,
        store: _MemoryVpnStore(),
      );
      var notifications = 0;
      final observedProxies = <String?>[];
      controller.addListener(() {
        notifications++;
        observedProxies.add(controller.proxyUrl);
      });
      await controller.init();
      expect(
        await controller.saveConfigText(
          jsonEncode({
            'outbounds': [
              {'type': 'vless', 'tag': 'proxy', 'server': 'vpn.example'},
            ],
          }),
        ),
        isTrue,
      );
      await controller.connect();
      expect(controller.state, VpnState.connected);
      expect(controller.proxyUrl, 'http://127.0.0.1:23456');
      final beforeCrash = notifications;

      launcher.processes.last.finish(9);
      for (var i = 0; i < 60 && controller.state != VpnState.error; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(controller.state, VpnState.error);
      expect(controller.proxyUrl, isNull);
      expect(platform.proxyUrl, isNull);
      expect(controller.message, contains('неожиданно завершился'));
      expect(notifications, greaterThan(beforeCrash));
      expect(observedProxies.last, isNull);
      controller.dispose();
    },
  );

  test(
    'Hub probe checks /api/v1/health and detects local network hosts',
    () async {
      expect(isLocalNetworkHost('localhost'), isTrue);
      expect(isLocalNetworkHost('127.0.0.1'), isTrue);
      expect(isLocalNetworkHost('192.168.1.50'), isTrue);
      expect(isLocalNetworkHost('10.0.0.5'), isTrue);
      expect(isLocalNetworkHost('172.20.1.2'), isTrue);
      expect(isLocalNetworkHost('172.32.1.2'), isFalse);
      expect(isLocalNetworkHost('hub.example.com'), isFalse);

      Uri? requested;
      final client = MockClient((request) async {
        requested = request.url;
        expect(request.headers['Authorization'], 'Bearer hub-token');
        return http.Response('{"status":"ok"}', 200);
      });
      final probe = createHubProbe(
        client: client,
        settings: () => const HubSettings(
          baseUrl: 'http://192.168.1.10:8080/api/v1',
          token: 'hub-token',
        ),
      );
      final ok = await probe();
      expect(ok.ok, isTrue);
      expect(ok.isLocalNetwork, isTrue);
      expect(requested.toString(), 'http://192.168.1.10:8080/api/v1/health');

      final unauthorized = createHubProbe(
        client: MockClient((request) async => http.Response('no', 401)),
        settings: () => const HubSettings(
          baseUrl: 'http://hub.example:8080',
          token: 'hub-token',
        ),
      );
      final failed = await unauthorized();
      expect(failed.ok, isFalse);
      expect(failed.message, contains('HTTP 401'));
      expect(failed.isLocalNetwork, isFalse);

      final unconfigured = createHubProbe(
        client: client,
        settings: () => const HubSettings(token: ''),
      );
      final noToken = await unconfigured();
      expect(noToken.ok, isFalse);
      expect(noToken.message, contains('Hub не настроен'));
    },
  );

  test('analyzeSingBoxConfig understands typed DNS 1.15 and hijack-dns', () {
    String configWithDns({
      required List<Map<String, dynamic>> servers,
      required bool hijack,
    }) {
      return jsonEncode({
        'dns': {'servers': servers},
        'outbounds': [
          {'type': 'vless', 'tag': 'proxy'},
        ],
        'route': {
          'rules': [
            if (hijack) {'protocol': 'dns', 'action': 'hijack-dns'},
          ],
        },
      });
    }

    final typed = <Map<String, dynamic>>[
      {
        'type': 'https',
        'tag': 'dns-proxy',
        'server': '1.1.1.1',
        'path': '/dns-query',
      },
      {'type': 'udp', 'tag': 'dns-direct', 'server': '77.88.8.8'},
      {'type': 'udp', 'tag': 'dns-bootstrap', 'server': '77.88.8.8'},
    ];
    expect(
      analyzeSingBoxConfig(
        configWithDns(servers: typed, hijack: true),
        platform: 'android',
      ),
      isEmpty,
    );
    // Without hijack-dns typed UDP resolvers are still plain DNS.
    final noHijack = analyzeSingBoxConfig(
      configWithDns(servers: typed, hijack: false),
      platform: 'android',
    );
    expect(noHijack, hasLength(1));
    expect(noHijack.single, contains('DNS без шифрования'));
    expect(noHijack.single, contains('77.88.8.8'));
    // A custom plain UDP server with hijack-dns still warns unless it is a
    // trusted generated bootstrap/direct resolver.
    final customUdp = analyzeSingBoxConfig(
      configWithDns(
        servers: [
          {'type': 'udp', 'tag': 'dns-direct', 'server': '9.9.9.9'},
        ],
        hijack: true,
      ),
      platform: 'android',
    );
    expect(customUdp.single, contains('DNS без шифрования'));
    expect(customUdp.single, contains('9.9.9.9'));
    // Legacy plain address still warns even with hijack-dns.
    final legacy = analyzeSingBoxConfig(
      configWithDns(
        servers: [
          {'address': '8.8.8.8'},
        ],
        hijack: true,
      ),
      platform: 'android',
    );
    expect(legacy.single, contains('DNS без шифрования'));
    // Typed tcp/udp warn without hijack; encrypted/local/rcode types do not.
    final tcp = analyzeSingBoxConfig(
      configWithDns(
        servers: [
          {'type': 'tcp', 'tag': 'tcp', 'server': '9.9.9.9'},
        ],
        hijack: false,
      ),
      platform: 'android',
    );
    expect(tcp.single, contains('DNS без шифрования'));
    final encrypted = analyzeSingBoxConfig(
      configWithDns(
        servers: [
          {'type': 'tls', 'tag': 'tls', 'server': '1.1.1.1'},
          {'type': 'quic', 'tag': 'quic', 'server': 'dns.adguard-dns.com'},
          {'type': 'rcode', 'tag': 'rcode'},
          {'type': 'local', 'tag': 'local'},
        ],
        hijack: false,
      ),
      platform: 'android',
    );
    expect(encrypted, isEmpty);
    final windows = analyzeSingBoxConfig(
      configWithDns(servers: typed, hijack: true),
      platform: 'windows',
    );
    expect(windows, hasLength(1));
    expect(windows.single, contains('системный прокси'));
  });
}

class _MemoryVpnStore implements VpnConfigStore {
  String? value;

  @override
  Future<String?> read() async => value;

  @override
  Future<void> write(String v) async {
    value = v;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}
