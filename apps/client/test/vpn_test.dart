import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:shared_preferences/shared_preferences.dart';

String testKey(int seed) => base64Encode(List<int>.filled(32, seed));

String sampleConfig({
  String endpoint = 'vpn.example.com:51820',
  String extraPeer = '',
}) {
  return '''
# OmniCinema test profile
[Interface]
PrivateKey = ${testKey(7)}
Address = 10.8.0.2/32, fd00::2/128
DNS = 1.1.1.1, 9.9.9.9
MTU = 1420

[Peer]
PublicKey = ${testKey(11)}
PresharedKey = ${testKey(13)}
Endpoint = $endpoint
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 30
$extraPeer
''';
}

class FakeVpnPlatform implements VpnPlatform {
  FakeVpnPlatform({
    this.caps = const VpnCapabilities(
      supported: true,
      engineReady: false,
      platform: 'android',
      reason: 'движок не готов',
    ),
    this.prepareResult = true,
    this.connectError,
    this.platformState = VpnState.disconnected,
  });

  final VpnCapabilities caps;
  final bool prepareResult;
  final VpnPlatformException? connectError;
  final VpnState platformState;

  int prepareCalls = 0;
  int connectCalls = 0;
  int disconnectCalls = 0;
  VpnConfig? lastConfig;

  @override
  Future<VpnCapabilities> capabilities() async => caps;

  @override
  Future<VpnState> status() async => platformState;

  @override
  Future<bool> prepare() async {
    prepareCalls++;
    return prepareResult;
  }

  @override
  Future<void> connect(VpnConfig config) async {
    connectCalls++;
    lastConfig = config;
    if (connectError != null) throw connectError!;
  }

  @override
  Future<void> disconnect() async {
    disconnectCalls++;
  }
}

Future<VpnController> makeController(
  VpnPlatform platform, [
  Map<String, Object> initial = const {},
]) async {
  SharedPreferences.setMockInitialValues(initial);
  final prefs = await SharedPreferences.getInstance();
  final controller = VpnController(platform: platform, preferences: prefs);
  await controller.init();
  return controller;
}

void main() {
  test('WireGuard parser accepts a valid config with multiple peers', () {
    final config = WireGuardConfigParser.parse(
      sampleConfig(
        extraPeer:
            '''
[Peer]
PublicKey = ${testKey(17)}
Endpoint = backup.example.org:51821
AllowedIPs = 10.0.0.0/8
''',
      ),
    );
    expect(config.addresses, ['10.8.0.2/32', 'fd00::2/128']);
    expect(config.dns, ['1.1.1.1', '9.9.9.9']);
    expect(config.mtu, 1420);
    expect(config.peers, hasLength(2));
    expect(config.peers.first.endpoint, 'vpn.example.com:51820');
    expect(config.peers.first.persistentKeepalive, 30);
    expect(config.peers.first.allowedIps, ['0.0.0.0/0', '::/0']);
    expect(config.primaryEndpoint, 'vpn.example.com:51820');
    expect(config.summary, contains('vpn.example.com:51820'));
    expect(
      config.summary,
      isNot(contains(testKey(7))),
      reason: 'private key must never leak into summary',
    );
  });

  test('WireGuard parser rejects invalid configs with Russian messages', () {
    expect(
      () => WireGuardConfigParser.parse('PrivateKey = x'),
      throwsA(isA<FormatException>()),
    );
    expect(
      () => WireGuardConfigParser.parse(
        '[Interface]\nPrivateKey = short\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = ${testKey(1)}\nEndpoint = a:1',
      ),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('PrivateKey'),
        ),
      ),
    );
    expect(
      () => WireGuardConfigParser.parse(
        '[Interface]\nPrivateKey = ${testKey(7)}\nAddress = 10.0.0.2/32',
      ),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('[Peer]'),
        ),
      ),
    );
    expect(
      () => WireGuardConfigParser.parse(sampleConfig(endpoint: 'no-port')),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('Endpoint'),
        ),
      ),
    );
    expect(
      () => WireGuardConfigParser.parse(
        '[Interface]\nPrivateKey = ${testKey(7)}\nAddress = 10.0.0.2/32\nMTU = 10\n[Peer]\nPublicKey = ${testKey(1)}\nEndpoint = a:1',
      ),
      throwsA(
        isA<FormatException>().having(
          (e) => e.message,
          'message',
          contains('MTU'),
        ),
      ),
    );
  });

  test('VpnController unsupported platform and invalid config', () async {
    final controller = await makeController(
      FakeVpnPlatform(
        caps: const VpnCapabilities.unsupported(
          platform: 'windows',
          reason: 'VPN пока не поддерживается на этой платформе',
        ),
      ),
    );
    expect(controller.state, VpnState.unsupported);
    expect(controller.config, isNull);

    expect(await controller.saveConfigText('garbage'), isFalse);
    expect(controller.message, contains('Некорректная конфигурация'));
    expect(await controller.saveConfigText(sampleConfig()), isTrue);
    expect(controller.config, isNotNull);
    expect(controller.state, VpnState.unsupported);
  });

  test(
    'VpnController reports engine not ready instead of faking a connection',
    () async {
      final platform = FakeVpnPlatform(
        caps: const VpnCapabilities(
          supported: true,
          engineReady: false,
          platform: 'android',
          reason: 'Движок VPN ещё не подключён',
        ),
      );
      final controller = await makeController(platform);
      expect(controller.state, VpnState.notConfigured);
      expect(await controller.saveConfigText(sampleConfig()), isTrue);
      expect(controller.state, VpnState.disconnected);

      await controller.connect();
      expect(controller.state, VpnState.error);
      expect(controller.message, contains('Движок VPN ещё не подключён'));
      expect(
        platform.connectCalls,
        0,
        reason: 'connect must not be called when the engine is not ready',
      );
    },
  );

  test(
    'VpnController connects when engine is ready and honours consent dialog',
    () async {
      const ready = VpnCapabilities(
        supported: true,
        engineReady: true,
        platform: 'android',
      );
      final waitingConsent = FakeVpnPlatform(caps: ready, prepareResult: false);
      final controller = await makeController(waitingConsent);
      await controller.saveConfigText(sampleConfig());
      await controller.connect();
      expect(controller.state, VpnState.disconnected);
      expect(controller.message, contains('Подтвердите системный запрос'));
      expect(waitingConsent.connectCalls, 0);
      expect(waitingConsent.prepareCalls, 1);

      final readyPlatform = FakeVpnPlatform(caps: ready);
      final connected = await makeController(readyPlatform);
      await connected.saveConfigText(sampleConfig());
      await connected.connect();
      expect(connected.state, VpnState.connected);
      expect(readyPlatform.connectCalls, 1);
      expect(
        readyPlatform.lastConfig!.primaryEndpoint,
        'vpn.example.com:51820',
      );

      await connected.disconnect();
      expect(connected.state, VpnState.disconnected);
      expect(readyPlatform.disconnectCalls, 1);
    },
  );

  test(
    'VpnController surfaces platform errors and restores saved config',
    () async {
      const ready = VpnCapabilities(
        supported: true,
        engineReady: true,
        platform: 'android',
      );
      final failing = FakeVpnPlatform(
        caps: ready,
        connectError: VpnPlatformException('TUN недоступен'),
      );
      final controller = await makeController(failing);
      await controller.saveConfigText(sampleConfig());
      await controller.connect();
      expect(controller.state, VpnState.error);
      expect(controller.message, 'TUN недоступен');

      final restored = await makeController(FakeVpnPlatform(caps: ready), {
        VpnController.configKey: sampleConfig(),
      });
      expect(restored.config, isNotNull);
      expect(restored.config!.primaryEndpoint, 'vpn.example.com:51820');
      expect(restored.state, VpnState.disconnected);
    },
  );
}
