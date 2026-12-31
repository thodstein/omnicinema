import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/app.dart';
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
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _FakeInstaller implements UpdateInstaller {
  final List<String> files = [];
  Directory? _tempDir;

  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async {
    final dir = _tempDir ??= Directory.systemTemp.createTempSync(
      'omnicinema-widget-update-',
    );
    return '${dir.path}${Platform.pathSeparator}${asset.fileName}';
  }

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    files.add(asset.fileName);
    return const InstallResult(
      installed: true,
      message: 'Обновление установлено (тест)',
    );
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    files.add(asset.fileName);
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'Обновление установлено (тест)',
    );
  }

  void dispose() {
    final dir = _tempDir;
    _tempDir = null;
    if (dir != null && dir.existsSync()) {
      dir.deleteSync(recursive: true);
    }
  }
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

class _FakeVpnPlatform implements VpnPlatform {
  VpnState _state = VpnState.disconnected;

  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox (NahemVPN / RoadShield build)',
    engineVersion: 'sing-box 1.15.0-alpha.13 + AmneziaWG',
  );

  @override
  Future<VpnState> status() async => _state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    _state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    _state = VpnState.disconnected;
  }
}

String _validConfig() => jsonEncode({
  'inbounds': [
    {'type': 'tun', 'tag': 'tun-in', 'auto_route': true},
  ],
  'outbounds': [
    {'type': 'direct', 'tag': 'direct'},
    {
      'type': 'vless',
      'tag': 'proxy',
      'server': 'vpn.example.com',
      'server_port': 443,
    },
  ],
});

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
  ({
    UpdateController updates,
    VpnController vpn,
    AccountController account,
    _FakeInstaller installer,
  })
>
_controllers() async {
  SharedPreferences.setMockInitialValues({});
  final prefs = await SharedPreferences.getInstance();
  final vpn = VpnController(
    platform: _FakeVpnPlatform(),
    store: _MemoryVpnStore(),
  );
  await vpn.init();
  final accountClient = MockClient((request) async {
    final path = request.url.path;
    if (path.contains('auth-with-password')) {
      return http.Response(
        '{"token":"pb-token","record":{"id":"u1","email":"user@example.com"}}',
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    if (request.method == 'GET' && path.contains('omnicinema_sync')) {
      return http.Response(
        '{"items":[]}',
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }
    return http.Response(
      '{"id":"rec1"}',
      201,
      headers: {'content-type': 'application/json; charset=utf-8'},
    );
  });
  final account = AccountController(
    client: PocketBaseClient(
      client: accountClient,
      baseUrl: 'https://pb.example',
    ),
    preferences: prefs,
  );
  await account.init();
  final bytes = Uint8List.fromList(List<int>.generate(32, (index) => index));
  final installer = _FakeInstaller();
  addTearDown(installer.dispose);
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
    requireSignature: false,
    manifestUrls: const ['https://mirror.example/omnicinema_update.json'],
    mirrorTemplates: const [],
    installer: installer,
    platformKey: 'android',
  );
  return (
    updates: UpdateController(service: service),
    vpn: vpn,
    account: account,
    installer: installer,
  );
}

Future<
  ({
    UpdateController updates,
    VpnController vpn,
    AccountController account,
    _FakeInstaller installer,
  })
>
_pumpSettings(WidgetTester tester) async {
  final controllers = await _controllers();
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: SettingsScreen(
        updateController: controllers.updates,
        vpnController: controllers.vpn,
        accountController: controllers.account,
        translationPreferencesStore: MemoryTranslationPreferencesStore(),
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
    // The download pipeline streams to a file with real IO; alternate real
    // async turns with pumps so each file operation completes.
    for (var i = 0; i < 100; i++) {
      if (controllers.updates.phase != UpdatePhase.downloading) break;
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 10)),
      );
      await tester.pump();
    }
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

  testWidgets(
    'VPN screen imports sing-box JSON and connects the bundled engine',
    (tester) async {
      final controllers = await _pumpSettings(tester);

      expect(find.textContaining('Статус: Не настроено'), findsOneWidget);
      expect(
        find.textContaining('sing-box libbox (NahemVPN / RoadShield build)'),
        findsOneWidget,
      );

      await tester.ensureVisible(find.byKey(const Key('vpn-import-button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('vpn-import-button')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('vpn-config-field')),
        'не конфиг',
      );
      await tester.tap(find.byKey(const Key('vpn-config-save-button')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Некорректная конфигурация'), findsOneWidget);

      await tester.ensureVisible(find.byKey(const Key('vpn-import-button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('vpn-import-button')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('vpn-config-field')),
        _validConfig(),
      );
      await tester.tap(find.byKey(const Key('vpn-config-save-button')));
      await tester.pumpAndSettle();

      expect(find.textContaining('Профиль «sing-box»'), findsOneWidget);
      expect(find.textContaining('outbounds: direct, proxy'), findsOneWidget);
      expect(find.byKey(const Key('vpn-connect-button')), findsOneWidget);

      await tester.ensureVisible(find.byKey(const Key('vpn-connect-button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('vpn-connect-button')));
      await tester.pump();
      // VpnController polls the native service state every 300 ms.
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();

      expect(controllers.vpn.state, VpnState.connected);
      expect(find.textContaining('Статус: Подключён'), findsOneWidget);
      expect(find.text('VPN подключён.'), findsOneWidget);
      expect(find.byKey(const Key('vpn-disconnect-button')), findsOneWidget);

      await tester.ensureVisible(
        find.byKey(const Key('vpn-disconnect-button')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('vpn-disconnect-button')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Статус: Отключён'), findsOneWidget);
    },
  );

  testWidgets('account card logs in and syncs library across devices', (
    tester,
  ) async {
    final controllers = await _pumpSettings(tester);
    await tester.dragUntilVisible(
      find.byKey(const Key('account-server-save-button')),
      find.byType(ListView),
      const Offset(0, -200),
    );
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('account-server-field')),
      'https://sync.example.org:8095/',
    );
    await tester.tap(find.byKey(const Key('account-server-save-button')));
    await tester.pumpAndSettle();
    expect(controllers.account.baseUrl, 'https://sync.example.org:8095');
    expect(find.textContaining('Адрес сервера сохранён'), findsOneWidget);

    await tester.dragUntilVisible(
      find.byKey(const Key('account-login-button')),
      find.byType(ListView),
      const Offset(0, -300),
    );
    await tester.pumpAndSettle();

    expect(find.text('Вход не выполнен'), findsOneWidget);
    await tester.enterText(
      find.byKey(const Key('account-email-field')),
      'user@example.com',
    );
    await tester.enterText(
      find.byKey(const Key('account-password-field')),
      'secret123',
    );
    await tester.ensureVisible(find.byKey(const Key('account-login-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('account-login-button')));
    await tester.pumpAndSettle();

    expect(controllers.account.signedIn, isTrue);
    expect(
      find.textContaining('Вход выполнен: user@example.com'),
      findsOneWidget,
    );
    expect(find.byKey(const Key('account-sync-button')), findsOneWidget);

    await tester.ensureVisible(find.byKey(const Key('account-sync-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('account-sync-button')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Синхронизация завершена'), findsOneWidget);

    await tester.ensureVisible(find.byKey(const Key('account-logout-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('account-logout-button')));
    await tester.pumpAndSettle();
    expect(find.text('Вход не выполнен'), findsOneWidget);
  });

  testWidgets('about card lists bundled sidecars and their licenses', (
    tester,
  ) async {
    await _pumpSettings(tester);
    final notice = find.byKey(const ValueKey('about-third-party-sidecars'));
    await tester.dragUntilVisible(
      notice,
      find.byType(ListView),
      const Offset(0, -400),
    );
    await tester.pumpAndSettle();
    expect(notice, findsOneWidget);
    final text = tester.widget<SelectableText>(notice).data ?? '';
    expect(text, contains('TorrServer MatriX.153 (GPL-3.0)'));
    expect(text, contains('https://github.com/YouROK/TorrServer'));
    expect(text, contains('PocketBase v0.40.6'));
    expect(text, contains('https://github.com/pocketbase/pocketbase'));

    final licensesButton = find.byKey(const ValueKey('about-licenses-button'));
    await tester.dragUntilVisible(
      licensesButton,
      find.byType(ListView),
      const Offset(0, -200),
    );
    await tester.pumpAndSettle();
    await tester.tap(licensesButton);
    await tester.pumpAndSettle();
    expect(find.text('Лицензии и сторонние компоненты'), findsOneWidget);
    final scroll = find.byKey(const ValueKey('licenses-scroll'));
    expect(scroll, findsOneWidget);
    final body = tester
        .widget<SelectableText>(
          find.descendant(of: scroll, matching: find.byType(SelectableText)),
        )
        .data;
    expect(body, contains('TorrServer'));
    await tester.tap(find.byKey(const ValueKey('licenses-close-button')));
    await tester.pumpAndSettle();
    expect(find.text('Лицензии и сторонние компоненты'), findsNothing);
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
        accountController: controllers.account,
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
        accountController: controllers.account,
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
        accountController: controllers.account,
        isTvOverride: true,
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.text('Главная'), findsOneWidget);
    expect(find.text('Настройки'), findsOneWidget);
  });
}
