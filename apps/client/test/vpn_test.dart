import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';

const sampleConfig = '''
{
  "log": {"level": "warn"},
  "inbounds": [
    {"type": "tun", "tag": "tun-in", "address": ["172.19.0.1/30"], "auto_route": true}
  ],
  "outbounds": [
    {"type": "direct", "tag": "direct"},
    {"type": "vless", "tag": "proxy", "server": "vpn.example.com", "server_port": 443, "uuid": "secret-uuid-value"}
  ],
  "route": {"final": "proxy"}
}
''';

const readyCaps = VpnCapabilities(
  supported: true,
  engineReady: true,
  platform: 'android',
  engine: 'sing-box libbox (NahemVPN / RoadShield build)',
  engineVersion: 'sing-box 1.15.0-alpha.13 + AmneziaWG',
);

class FakeVpnPlatform implements VpnPlatform {
  FakeVpnPlatform({
    this.caps = readyCaps,
    this.prepareResult = true,
    this.connectError,
    this.statusAfterConnect = VpnState.connected,
    this.statusValue = VpnState.disconnected,
    this.nativeError = 'Ошибка движка',
  });

  final VpnCapabilities caps;
  final bool prepareResult;
  final VpnPlatformException? connectError;
  final VpnState statusAfterConnect;
  VpnState statusValue;
  final String nativeError;

  int prepareCalls = 0;
  int connectCalls = 0;
  int disconnectCalls = 0;
  VpnConfig? lastConfig;

  @override
  Future<VpnCapabilities> capabilities() async => caps;

  @override
  Future<VpnState> status() async => statusValue;

  @override
  Future<String?> lastError() async =>
      statusValue == VpnState.error ? nativeError : null;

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
    statusValue = statusAfterConnect;
  }

  @override
  Future<void> disconnect() async {
    disconnectCalls++;
    statusValue = VpnState.disconnected;
  }
}

class MemoryVpnConfigStore implements VpnConfigStore {
  MemoryVpnConfigStore([this.value]);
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

Future<VpnController> makeController(
  VpnPlatform platform, [
  String? initial,
]) async {
  final controller = VpnController(
    platform: platform,
    store: MemoryVpnConfigStore(initial),
  );
  await controller.init();
  return controller;
}

void main() {
  test('SingBoxConfigParser accepts a valid sing-box profile', () {
    final config = SingBoxConfigParser.parse(sampleConfig);
    expect(config.outboundTags, ['direct', 'proxy']);
    expect(config.summary, contains('proxy'));
    expect(config.summary, isNot(contains('secret-uuid-value')));
    expect(config.rawJson, contains('"outbounds"'));
  });

  test(
    'SingBoxConfigParser rejects invalid profiles with Russian messages',
    () {
      expect(
        () => SingBoxConfigParser.parse('   '),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Пустая'),
          ),
        ),
      );
      expect(
        () => SingBoxConfigParser.parse('не json'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('JSON'),
          ),
        ),
      );
      expect(
        () => SingBoxConfigParser.parse('[1,2,3]'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('объектом'),
          ),
        ),
      );
      expect(
        () => SingBoxConfigParser.parse('{"inbounds":[]}'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('outbounds'),
          ),
        ),
      );
      expect(
        () => SingBoxConfigParser.parse('{"outbounds":[]}'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('outbounds'),
          ),
        ),
      );
      expect(
        () => SingBoxConfigParser.parse(
          '{"outbounds":[{"type":"direct"}],"inbounds":"bad"}',
        ),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('inbounds'),
          ),
        ),
      );
    },
  );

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
    expect(await controller.saveConfigText(sampleConfig), isTrue);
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
      expect(await controller.saveConfigText(sampleConfig), isTrue);
      expect(controller.state, VpnState.disconnected);

      await controller.connect();
      expect(controller.state, VpnState.error);
      expect(controller.message, contains('Движок VPN ещё не подключён'));
      expect(platform.connectCalls, 0);
    },
  );

  test(
    'VpnController connects the bundled sing-box engine when ready',
    () async {
      final waitingConsent = FakeVpnPlatform(prepareResult: false);
      final controller = await makeController(waitingConsent);
      await controller.saveConfigText(sampleConfig);
      await controller.connect();
      expect(controller.state, VpnState.disconnected);
      expect(controller.message, contains('Подтвердите системный запрос'));
      expect(waitingConsent.connectCalls, 0);
      expect(waitingConsent.prepareCalls, 1);

      final readyPlatform = FakeVpnPlatform();
      final connected = await makeController(readyPlatform);
      await connected.saveConfigText(sampleConfig);
      await connected.connect();
      expect(connected.state, VpnState.connected);
      expect(readyPlatform.connectCalls, 1);
      expect(readyPlatform.lastConfig!.rawJson, contains('"outbounds"'));

      await connected.disconnect();
      expect(connected.state, VpnState.disconnected);
      expect(readyPlatform.disconnectCalls, 1);
    },
  );

  test('VpnController surfaces platform and native engine errors', () async {
    final failing = FakeVpnPlatform(
      connectError: VpnPlatformException('VpnService занят'),
    );
    final controller = await makeController(failing);
    await controller.saveConfigText(sampleConfig);
    await controller.connect();
    expect(controller.state, VpnState.error);
    expect(controller.message, 'VpnService занят');

    final nativeFailure = FakeVpnPlatform(
      statusAfterConnect: VpnState.error,
      nativeError: 'sing-box: invalid config',
    );
    final engine = await makeController(nativeFailure);
    await engine.saveConfigText(sampleConfig);
    await engine.connect();
    expect(engine.state, VpnState.error);
    expect(engine.message, 'sing-box: invalid config');

    final restored = await makeController(FakeVpnPlatform(), sampleConfig);
    expect(restored.config, isNotNull);
    expect(restored.config!.outboundTags, contains('proxy'));
    expect(restored.state, VpnState.disconnected);
  });

  test('VpnController stays connecting and can refresh status', () async {
    final platform = FakeVpnPlatform(statusAfterConnect: VpnState.connecting);
    final controller = await makeController(platform);
    await controller.saveConfigText(sampleConfig);
    await controller.connect();
    expect(controller.state, VpnState.connecting);
    expect(controller.message, contains('Обновить статус'));

    platform.statusValue = VpnState.connected;
    await controller.refreshStatus();
    expect(controller.state, VpnState.connected);
  });
}
