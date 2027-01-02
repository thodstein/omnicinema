import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_desktop_core.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';

const String _sampleConfig = '''
{
  "inbounds": [
    {"type": "tun", "tag": "tun-in", "address": ["172.19.0.1/30"], "auto_route": true}
  ],
  "outbounds": [
    {"type": "vless", "tag": "proxy", "server": "vpn.example.com", "server_port": 443, "uuid": "secret"}
  ],
  "route": {"final": "proxy"}
}
''';

const VpnCapabilities _readyAndroidCaps = VpnCapabilities(
  supported: true,
  engineReady: true,
  platform: 'android',
  engine: 'sing-box libbox (NahemVPN / RoadShield build)',
  engineVersion: 'sing-box 1.15.0-alpha.13 + AmneziaWG',
);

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

/// Fake platform implementing the optional kill-switch capability, the
/// asynchronous state source and the proxy-less Android shape.
class _FakeKillSwitchPlatform
    implements VpnPlatform, VpnKillSwitchPlatform, VpnStateSource {
  _FakeKillSwitchPlatform({this.killSwitch = true});

  VpnCapabilities caps = _readyAndroidCaps;
  bool killSwitch;
  bool supported = true;
  VpnState statusValue = VpnState.disconnected;
  VpnState statusAfterConnect = VpnState.connected;
  String? nativeError;
  final List<String> calls = [];
  final List<bool> killSwitchValues = [];
  final StreamController<VpnState> _events =
      StreamController<VpnState>.broadcast();

  @override
  Stream<VpnState> get stateChanges => _events.stream;

  Future<void> emit(VpnState state, {String? error}) {
    statusValue = state;
    nativeError = error;
    _events.add(state);
    return Future<void>.value();
  }

  Future<void> close() => _events.close();

  @override
  Future<VpnCapabilities> capabilities() async => caps;

  @override
  Future<VpnState> status() async => statusValue;

  @override
  Future<String?> lastError() async => nativeError;

  @override
  Future<bool> prepare() async {
    calls.add('prepare');
    return true;
  }

  @override
  Future<void> connect(VpnConfig config) async {
    calls.add('connect');
    statusValue = statusAfterConnect;
  }

  @override
  Future<void> disconnect() async {
    calls.add('disconnect');
    statusValue = VpnState.disconnected;
  }

  @override
  Future<bool> killSwitchSupported() async {
    calls.add('killSwitchSupported');
    return supported;
  }

  @override
  Future<bool> getKillSwitch() async {
    calls.add('getKillSwitch');
    return killSwitch;
  }

  @override
  Future<bool> setKillSwitch(bool enabled) async {
    calls.add('setKillSwitch:$enabled');
    killSwitchValues.add(enabled);
    if (!supported) return false;
    killSwitch = enabled;
    return true;
  }
}

/// Platform without the optional kill-switch capability (existing fakes).
class _PlainVpnPlatform implements VpnPlatform {
  VpnState statusValue = VpnState.disconnected;
  int connectCalls = 0;

  @override
  Future<VpnCapabilities> capabilities() async => _readyAndroidCaps;

  @override
  Future<VpnState> status() async => statusValue;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    connectCalls++;
    statusValue = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    statusValue = VpnState.disconnected;
  }
}

Future<VpnController> _controller(
  VpnPlatform platform, {
  String? config = _sampleConfig,
}) async {
  final controller = VpnController(
    platform: platform,
    store: _MemoryVpnConfigStore(config),
  );
  await controller.init();
  return controller;
}

class _ChannelMock {
  _ChannelMock._(this.channel);

  static int _counter = 0;
  final MethodChannel channel;
  final List<MethodCall> calls = [];

  static _ChannelMock install(
    Future<Object?> Function(MethodCall call) handler,
  ) {
    final name = 'test/omnicinema-vpn-kill-switch-${_counter++}';
    final channel = MethodChannel(name);
    final mock = _ChannelMock._(channel);
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (call) async {
      mock.calls.add(call);
      return handler(call);
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    return mock;
  }

  List<String> get methods => calls.map((c) => c.method).toList();

  MethodCall? lastOf(String method) {
    for (final call in calls.reversed) {
      if (call.method == method) return call;
    }
    return null;
  }
}

class _DesktopLauncher implements VpnProcessLauncher {
  @override
  Future<bool> isPidAlive(int pid) async => false;

  @override
  void killPid(int pid) {}

  @override
  Future<String?> findExecutable(String name) async => '/usr/bin/sing-box';

  @override
  Future<CommandResult> run(String executable, List<String> args) async =>
      const CommandResult(0, 'sing-box version 1.12.0', '');

  @override
  Future<VpnProcessHandle> start(
    String executable,
    List<String> args, {
    String? workingDirectory,
  }) async {
    throw StateError('sidecar start is not expected in this test');
  }

  @override
  Future<int> allocateFreePort() async => 23456;
}

class _DesktopProxy implements SystemProxyController {
  @override
  Future<String?> checkSupported() async => null;

  @override
  Future<SystemProxySnapshot> snapshot() async => <String, dynamic>{};

  @override
  Future<void> apply(String host, int port) async {}

  @override
  Future<void> restore(SystemProxySnapshot snapshot) async {}
}

class _DesktopStateStore implements DesktopVpnStateStore {
  @override
  Future<String?> read() async => null;

  @override
  Future<void> write(String value) async {}

  @override
  Future<void> delete() async {}

  @override
  Future<String> writeConfig(String id, String content) async => '/tmp/$id';

  @override
  Future<void> deleteConfig(String path) async {}
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('VpnState.blocked parsing', () {
    test('parseVpnState maps native blocked and keeps old states', () {
      expect(
        MethodChannelVpnPlatform.parseVpnState('blocked'),
        VpnState.blocked,
      );
      expect(
        MethodChannelVpnPlatform.parseVpnState('connected'),
        VpnState.connected,
      );
      expect(
        MethodChannelVpnPlatform.parseVpnState('connecting'),
        VpnState.connecting,
      );
      expect(
        MethodChannelVpnPlatform.parseVpnState('disconnected'),
        VpnState.disconnected,
      );
      expect(MethodChannelVpnPlatform.parseVpnState('error'), VpnState.error);
      expect(
        MethodChannelVpnPlatform.parseVpnState('something-else'),
        VpnState.unsupported,
      );
    });

    test('Russian labels and message describe the blocked state', () {
      expect(vpnStateLabel(VpnState.blocked), 'Сеть заблокирована');
      expect(
        vpnKillSwitchBlockedMessage,
        'VPN отключён — сеть заблокирована до переподключения',
      );
    });
  });

  group('MethodChannelVpnPlatform kill-switch bridge', () {
    test('reads blocked status and last error from the channel', () async {
      final mock = _ChannelMock.install((call) async {
        switch (call.method) {
          case 'status':
            return 'blocked';
          case 'lastError':
            return vpnKillSwitchBlockedMessage;
          default:
            return null;
        }
      });
      final platform = MethodChannelVpnPlatform(channel: mock.channel);
      expect(await platform.status(), VpnState.blocked);
      expect(await platform.lastError(), vpnKillSwitchBlockedMessage);
    });

    test(
      'forwards setKillSwitch with enabled argument and reads it back',
      () async {
        var stored = true;
        final mock = _ChannelMock.install((call) async {
          switch (call.method) {
            case 'getKillSwitch':
              return stored;
            case 'setKillSwitch':
              final args = call.arguments as Map<Object?, Object?>;
              stored = args['enabled'] == true;
              // Android returns whether the device can enforce the toggle.
              return true;
            default:
              return null;
          }
        });
        final platform = MethodChannelVpnPlatform(channel: mock.channel);
        expect(await platform.getKillSwitch(), isTrue);
        expect(await platform.setKillSwitch(false), isTrue);
        final call = mock.lastOf('setKillSwitch')!;
        expect(call.arguments, <String, Object>{'enabled': false});
        expect(stored, isFalse);
        expect(await platform.getKillSwitch(), isFalse);
      },
    );

    test('killSwitchSupported requires supported and engineReady', () async {
      final unsupported = _ChannelMock.install(
        (call) async => call.method == 'capabilities'
            ? <String, Object>{
                'supported': false,
                'engineReady': false,
                'platform': 'android',
                'reason': 'Встроенный VPN требует Android 10+ (API 29)',
              }
            : null,
      );
      final platform = MethodChannelVpnPlatform(channel: unsupported.channel);
      expect(await platform.killSwitchSupported(), isFalse);

      final ready = _ChannelMock.install(
        (call) async => call.method == 'capabilities'
            ? <String, Object>{
                'supported': true,
                'engineReady': true,
                'platform': 'android',
                'engine': 'sing-box libbox',
                'reason': '',
              }
            : null,
      );
      final readyPlatform = MethodChannelVpnPlatform(channel: ready.channel);
      expect(await readyPlatform.killSwitchSupported(), isTrue);
    });

    test('VpnController forwards the toggle before connect over the channel and surfaces blocked', () async {
      var nativeStatus = 'disconnected';
      var connected = false;
      final mock = _ChannelMock.install((call) async {
        switch (call.method) {
          case 'capabilities':
            return <String, Object>{
              'supported': true,
              'engineReady': true,
              'platform': 'android',
              'engine': 'sing-box libbox',
              'reason': '',
            };
          case 'status':
            return nativeStatus;
          case 'lastError':
            return nativeStatus == 'blocked'
                ? vpnKillSwitchBlockedMessage
                : null;
          case 'prepare':
            return true;
          case 'getKillSwitch':
            return true;
          case 'setKillSwitch':
            return true;
          case 'connect':
            connected = true;
            nativeStatus = 'connected';
            return null;
          case 'disconnect':
            connected = false;
            nativeStatus = 'disconnected';
            return null;
          default:
            return null;
        }
      });
      final controller = VpnController(
        platform: MethodChannelVpnPlatform(channel: mock.channel),
        store: _MemoryVpnConfigStore(_sampleConfig),
      );
      await controller.init();
      expect(controller.killSwitchSupported, isTrue);
      expect(controller.killSwitchEnabled, isTrue);

      await controller.connect();
      expect(connected, isTrue);
      expect(controller.state, VpnState.connected);
      final methods = mock.methods;
      expect(methods, contains('setKillSwitch'));
      final toggleIndex = methods.indexOf('setKillSwitch');
      final connectIndex = methods.indexOf('connect');
      expect(toggleIndex, lessThan(connectIndex));
      expect(mock.calls[toggleIndex].arguments, <String, Object>{
        'enabled': true,
      });

      expect(await controller.setKillSwitch(false), isTrue);
      expect(controller.killSwitchEnabled, isFalse);
      expect(mock.calls.last.arguments, <String, Object>{'enabled': false});

      // Native kill-switch engages after a tunnel drop: state comes from the channel.
      nativeStatus = 'blocked';
      await controller.refreshStatus();
      expect(controller.state, VpnState.blocked);
      expect(controller.message, vpnKillSwitchBlockedMessage);
      expect(vpnStateLabel(controller.state), 'Сеть заблокирована');

      await controller.disconnect();
      expect(controller.state, VpnState.disconnected);
      expect(controller.message, 'VPN отключён.');
      expect(connected, isFalse);
      controller.dispose();
    });
  });

  group('VpnController kill-switch with fake platform', () {
    test('defaults to enabled and loads the persisted value on init', () async {
      final disabled = _FakeKillSwitchPlatform(killSwitch: false);
      final controller = VpnController(
        platform: disabled,
        store: _MemoryVpnConfigStore(_sampleConfig),
      );
      expect(controller.killSwitchEnabled, isTrue);
      await controller.init();
      expect(controller.killSwitchSupported, isTrue);
      expect(controller.killSwitchEnabled, isFalse);
      expect(disabled.calls, contains('killSwitchSupported'));
      expect(disabled.calls, contains('getKillSwitch'));
      controller.dispose();

      final enabled = _FakeKillSwitchPlatform();
      final restored = await _controller(enabled);
      expect(restored.killSwitchEnabled, isTrue);
      expect(restored.killSwitchSupported, isTrue);
      restored.dispose();
    });

    test('setKillSwitch forwards to the platform and updates memory', () async {
      final platform = _FakeKillSwitchPlatform();
      final controller = await _controller(platform);
      expect(await controller.setKillSwitch(false), isTrue);
      expect(controller.killSwitchEnabled, isFalse);
      expect(platform.killSwitch, isFalse);
      expect(controller.killSwitchSupported, isTrue);

      expect(await controller.setKillSwitch(true), isTrue);
      expect(controller.killSwitchEnabled, isTrue);
      expect(platform.killSwitchValues, [false, true]);

      // Reloading from platform reflects the native value.
      platform.killSwitch = false;
      await controller.loadKillSwitch();
      expect(controller.killSwitchEnabled, isFalse);
      controller.dispose();
    });

    test(
      'connect forwards the current kill-switch before opening the tunnel',
      () async {
        final platform = _FakeKillSwitchPlatform();
        final controller = await _controller(platform);
        await controller.setKillSwitch(false);
        platform.calls.clear();

        await controller.connect();
        expect(controller.state, VpnState.connected);
        final prepare = platform.calls.indexOf('prepare');
        final toggle = platform.calls.indexOf('setKillSwitch:false');
        final connect = platform.calls.indexOf('connect');
        expect(prepare, greaterThanOrEqualTo(0));
        expect(toggle, greaterThan(prepare));
        expect(connect, greaterThan(toggle));
        controller.dispose();
      },
    );

    test(
      'connect surfaces blocked when native engages the kill-switch',
      () async {
        final platform = _FakeKillSwitchPlatform()
          ..statusAfterConnect = VpnState.blocked
          ..nativeError = vpnKillSwitchBlockedMessage;
        final controller = await _controller(platform);
        await controller.connect();
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);
        expect(vpnStateLabel(controller.state), 'Сеть заблокирована');
        controller.dispose();
      },
    );

    test(
      'blocked falls back to the Russian message when lastError is empty',
      () async {
        final platform = _FakeKillSwitchPlatform()
          ..statusAfterConnect = VpnState.blocked;
        final controller = await _controller(platform);
        await controller.connect();
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);
        controller.dispose();
      },
    );

    test(
      'refreshStatus shows blocked, reconnect and disconnect recover',
      () async {
        final platform = _FakeKillSwitchPlatform()
          ..statusValue = VpnState.connected;
        final controller = await _controller(platform);
        expect(controller.state, VpnState.connected);
        platform.calls.clear();

        platform.statusValue = VpnState.blocked;
        platform.nativeError = vpnKillSwitchBlockedMessage;
        await controller.refreshStatus();
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);

        // Reconnect replaces the blocking interface with the tunnel.
        platform.statusAfterConnect = VpnState.connected;
        platform.nativeError = null;
        await controller.connect();
        expect(controller.state, VpnState.connected);
        expect(controller.message, 'VPN подключён.');
        final toggle = platform.calls.indexOf('setKillSwitch:true');
        final connect = platform.calls.indexOf('connect');
        expect(toggle, greaterThanOrEqualTo(0));
        expect(connect, greaterThan(toggle));

        // Explicit disconnect clears the block.
        platform.statusValue = VpnState.blocked;
        platform.nativeError = vpnKillSwitchBlockedMessage;
        await controller.refreshStatus();
        expect(controller.state, VpnState.blocked);
        await controller.disconnect();
        expect(controller.state, VpnState.disconnected);
        expect(controller.message, 'VPN отключён.');
        expect(platform.calls, contains('disconnect'));
        controller.dispose();
      },
    );

    test(
      'blocked state is kept when importing a profile and released on removal',
      () async {
        final platform = _FakeKillSwitchPlatform()
          ..statusValue = VpnState.blocked
          ..nativeError = vpnKillSwitchBlockedMessage;
        final controller = await _controller(platform);
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);

        expect(await controller.saveConfigText(_sampleConfig), isTrue);
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);

        await controller.removeConfig();
        expect(controller.state, VpnState.notConfigured);
        expect(platform.calls, contains('disconnect'));
        controller.dispose();
      },
    );

    test(
      'asynchronous platform blocked event updates state and message',
      () async {
        final platform = _FakeKillSwitchPlatform()
          ..statusValue = VpnState.connected;
        final controller = await _controller(platform);
        expect(controller.state, VpnState.connected);

        await platform.emit(
          VpnState.blocked,
          error: vpnKillSwitchBlockedMessage,
        );
        for (var i = 0; i < 20 && controller.state != VpnState.blocked; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }
        expect(controller.state, VpnState.blocked);
        expect(controller.message, vpnKillSwitchBlockedMessage);
        await platform.close();
        controller.dispose();
      },
    );

    test('platform without kill-switch capability is a safe no-op', () async {
      final platform = _PlainVpnPlatform();
      final controller = await _controller(platform);
      expect(controller.killSwitchSupported, isFalse);
      expect(controller.killSwitchEnabled, isTrue);
      expect(await controller.setKillSwitch(false), isFalse);
      expect(controller.killSwitchEnabled, isFalse);
      expect(controller.killSwitchSupported, isFalse);
      platform.statusValue = VpnState.disconnected;
      await controller.connect();
      expect(platform.connectCalls, 1);
      expect(controller.state, VpnState.connected);
      controller.dispose();
    });
  });

  group('Desktop sidecar kill-switch (honest unsupported)', () {
    test(
      'desktop platform reports unsupported and no-ops setKillSwitch',
      () async {
        final platform = DesktopSingBoxVpnPlatform(
          launcher: _DesktopLauncher(),
          proxy: _DesktopProxy(),
          stateStore: _DesktopStateStore(),
          platformName: 'windows',
        );
        expect(await platform.killSwitchSupported(), isFalse);
        expect(await platform.getKillSwitch(), isFalse);
        expect(await platform.setKillSwitch(true), isFalse);
        expect(await platform.setKillSwitch(false), isFalse);
        expect(await platform.getKillSwitch(), isFalse);
      },
    );

    test(
      'controller reports unsupported for desktop and keeps working',
      () async {
        final platform = DesktopSingBoxVpnPlatform(
          launcher: _DesktopLauncher(),
          proxy: _DesktopProxy(),
          stateStore: _DesktopStateStore(),
          platformName: 'linux',
        );
        final controller = VpnController(
          platform: platform,
          store: _MemoryVpnConfigStore(_sampleConfig),
        );
        await controller.init();
        expect(controller.capabilities.supported, isTrue);
        expect(controller.killSwitchSupported, isFalse);
        expect(controller.killSwitchEnabled, isFalse);
        expect(await controller.setKillSwitch(true), isFalse);
        expect(controller.killSwitchSupported, isFalse);
        // The requested value is kept in memory for the settings layer.
        expect(controller.killSwitchEnabled, isTrue);
        expect(await platform.getKillSwitch(), isFalse);
        controller.dispose();
      },
    );
  });
}
