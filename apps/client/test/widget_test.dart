import 'dart:convert';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/app.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/settings/settings_screen.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _FakeInstaller implements UpdateInstaller {
  final List<String> files = [];

  @override
  Future<InstallResult> install(UpdateAsset asset, Uint8List? bytes) async {
    files.add(asset.fileName);
    return const InstallResult(
      installed: true,
      message: 'Обновление установлено (тест)',
    );
  }
}

class _FakeVpnPlatform implements VpnPlatform {
  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: false,
    platform: 'android',
    reason: 'Движок VPN ещё не подключён (фундамент готов)',
  );

  @override
  Future<VpnState> status() async => VpnState.disconnected;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {}

  @override
  Future<void> disconnect() async {}
}

String _key(int seed) => base64Encode(List<int>.filled(32, seed));

String _validConfig() =>
    '''
[Interface]
PrivateKey = ${_key(7)}
Address = 10.8.0.2/32
DNS = 1.1.1.1

[Peer]
PublicKey = ${_key(11)}
Endpoint = vpn.example.com:51820
AllowedIPs = 0.0.0.0/0
''';

Uint8List _apkBytes() =>
    Uint8List.fromList(List<int>.generate(32, (index) => index));

String _manifest(Uint8List bytes) => jsonEncode({
  'format': 1,
  'version': '0.2.0',
  'build': 2,
  'release_tag': 'auto-latest',
  'released_at': '2026-12-26T12:00:00Z',
  'notes': 'Новая версия OmniCinema',
  'assets': {
    'android': {
      'file_name': 'OmniCinema-android-universal.apk',
      'size': bytes.length,
      'sha256': sha256.convert(bytes).toString(),
      'url': 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-android-universal.apk',
      'mirrors': <String>[],
    },
  },
});

Future<
  ({UpdateController updates, VpnController vpn, _FakeInstaller installer})
>
_controllers() async {
  SharedPreferences.setMockInitialValues({});
  final prefs = await SharedPreferences.getInstance();
  final vpn = VpnController(platform: _FakeVpnPlatform(), preferences: prefs);
  await vpn.init();
  final bytes = _apkBytes();
  final installer = _FakeInstaller();
  final service = UpdateService(
    client: MockClient((request) async {
      if (request.url.host == 'github.com') {
        return http.Response.bytes(bytes, 200);
      }
      return http.Response(
        _manifest(bytes),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }),
    currentVersion: AppVersion.parse('0.1.0', build: 1),
    manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
    mirrorTemplates: const [],
    installer: installer,
    platformKey: 'android',
  );
  return (
    updates: UpdateController(service: service),
    vpn: vpn,
    installer: installer,
  );
}

Future<
  ({UpdateController updates, VpnController vpn, _FakeInstaller installer})
>
_pumpSettings(WidgetTester tester) async {
  final controllers = await _controllers();
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: SettingsScreen(
        updateController: controllers.updates,
        vpnController: controllers.vpn,
      ),
    ),
  );
  await tester.pumpAndSettle();
  return controllers;
}

void main() {
  testWidgets('explicit update button checks, shows update and downloads it', (
    tester,
  ) async {
    final controllers = await _pumpSettings(tester);

    expect(find.text('Проверить обновления'), findsOneWidget);
    expect(
      find.textContaining('Установлена версия 0.1.0 (сборка 1)'),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const Key('check-updates-button')));
    await tester.pumpAndSettle();

    expect(
      find.textContaining('Доступно обновление 0.2.0 (сборка 2)'),
      findsOneWidget,
    );
    expect(find.text('Новая версия OmniCinema'), findsOneWidget);
    expect(find.byKey(const Key('download-update-button')), findsOneWidget);

    await tester.ensureVisible(find.byKey(const Key('download-update-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('download-update-button')));
    await tester.pump();
    // The download pipeline uses real stream timeouts; let it complete outside fake async.
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 50)),
    );
    await tester.pumpAndSettle();

    expect(
      controllers.updates.phase,
      UpdatePhase.done,
      reason:
          'phase=${controllers.updates.phase} message=${controllers.updates.message}',
    );
    expect(controllers.installer.files, ['OmniCinema-android-universal.apk']);
    expect(find.text('Обновление установлено (тест)'), findsOneWidget);
  });

  testWidgets('VPN import validates config and never fakes a connection', (
    tester,
  ) async {
    await _pumpSettings(tester);

    expect(find.textContaining('Статус: Не настроено'), findsOneWidget);
    expect(find.textContaining('Движок VPN ещё не подключён'), findsOneWidget);

    await tester.tap(find.byKey(const Key('vpn-import-button')));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('vpn-config-field')),
      'не конфиг',
    );
    await tester.tap(find.byKey(const Key('vpn-config-save-button')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Некорректная конфигурация'), findsOneWidget);

    await tester.tap(find.byKey(const Key('vpn-import-button')));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('vpn-config-field')),
      _validConfig(),
    );
    await tester.tap(find.byKey(const Key('vpn-config-save-button')));
    await tester.pumpAndSettle();

    expect(find.textContaining('Профиль «WireGuard»'), findsOneWidget);
    expect(find.textContaining('vpn.example.com:51820'), findsWidgets);
    expect(find.byKey(const Key('vpn-connect-button')), findsOneWidget);

    await tester.ensureVisible(find.byKey(const Key('vpn-connect-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('vpn-connect-button')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Статус: Ошибка'), findsOneWidget);
    // The reason is shown both as platform capability info and as the result message.
    expect(
      find.text('Движок VPN ещё не подключён (фундамент готов)'),
      findsWidgets,
    );
  });

  testWidgets('AppShell switches between mobile, desktop and TV layouts', (
    tester,
  ) async {
    final controllers = await _controllers();
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    tester.view.devicePixelRatio = 1.0;

    tester.view.physicalSize = const Size(400, 800);
    await tester.pumpWidget(
      OmniCinemaApp(
        updateController: controllers.updates,
        vpnController: controllers.vpn,
        isTvOverride: false,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(NavigationBar), findsOneWidget);
    expect(find.byType(NavigationRail), findsNothing);

    tester.view.physicalSize = const Size(1280, 800);
    await tester.pumpWidget(
      OmniCinemaApp(
        updateController: controllers.updates,
        vpnController: controllers.vpn,
        isTvOverride: false,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.byType(NavigationBar), findsNothing);

    // TV variant forces the Leanback rail even on a narrow viewport.
    tester.view.physicalSize = const Size(800, 600);
    await tester.pumpWidget(
      OmniCinemaApp(
        updateController: controllers.updates,
        vpnController: controllers.vpn,
        isTvOverride: true,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.text('Главная'), findsOneWidget);
    expect(find.text('Настройки'), findsOneWidget);
  });
}
