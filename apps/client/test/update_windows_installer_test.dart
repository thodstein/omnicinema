import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';

const String _installerName = 'OmniCinemaSetup-0.4.4.exe';
const String _zipName = 'OmniCinema-windows-x64.zip';
const String _installerUrl =
    'https://github.com/thodstein/omnicinema/releases/download/build-5/$_installerName';
const String _zipUrl =
    'https://github.com/thodstein/omnicinema/releases/download/build-5/$_zipName';

final Uint8List _installerBytes = Uint8List.fromList(
  List<int>.generate(512, (index) => (index * 7) % 251),
);
final Uint8List _zipBytes = Uint8List.fromList(
  List<int>.generate(256, (index) => (index * 3) % 199),
);

Map<String, dynamic> _assetJson({
  required String fileName,
  required List<int> bytes,
  required String url,
  List<String> mirrors = const [],
}) {
  return {
    'file_name': fileName,
    'size': bytes.length,
    'sha256': sha256.convert(bytes).toString(),
    'url': url,
    'mirrors': mirrors,
  };
}

Map<String, dynamic> _windowsManifest({
  bool includeInstaller = true,
  bool includeZip = true,
  List<int>? installerBytes,
  String? installerSha256Override,
}) {
  final installer = installerBytes ?? _installerBytes;
  final assets = <String, dynamic>{};
  if (includeInstaller) {
    final json = _assetJson(
      fileName: _installerName,
      bytes: installer,
      url: _installerUrl,
      mirrors: const ['https://mirror.example/$_installerName'],
    );
    if (installerSha256Override != null) {
      json['sha256'] = installerSha256Override;
    }
    assets[UpdateManifest.windowsInstallerKey] = json;
  }
  if (includeZip) {
    assets['windows'] = _assetJson(
      fileName: _zipName,
      bytes: _zipBytes,
      url: _zipUrl,
    );
  }
  return {
    'format': 1,
    'version': '0.4.4',
    'build': 6005,
    'build_number': 5,
    'channel': 'beta',
    'release_tag': 'build-5',
    'released_at': '2026-01-02T00:00:00Z',
    'notes': 'Тестовое обновление с установщиком',
    'assets': assets,
  };
}

/// Minimal installer that only implements [UpdateInstaller] (no Windows
/// setup runner) to verify the graceful fallback to the portable zip flow.
class _PlainInstaller implements UpdateInstaller {
  _PlainInstaller(this.workDir);

  final Directory workDir;
  final List<String> installedFiles = [];
  final List<String> installedPaths = [];
  final List<UpdateAsset> linkedAssets = [];

  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async {
    return '${workDir.path}${Platform.pathSeparator}${asset.fileName}';
  }

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    installedFiles.add(asset.fileName);
    installedPaths.add(path);
    return const InstallResult(installed: true, message: 'Установлено (тест)');
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    linkedAssets.add(asset);
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'Открыта ссылка',
    );
  }
}

/// Runner that reports a platform without setup support.
class _UnsupportedRunnerInstaller extends _PlainInstaller
    implements WindowsInstallerRunner {
  _UnsupportedRunnerInstaller(super.workDir);

  int installerCalls = 0;

  @override
  Future<InstallResult> installInstaller(
    String exePath, {
    String? installDir,
  }) async {
    installerCalls++;
    throw UnsupportedError('Установщик недоступен (тест)');
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final tempDirs = <Directory>[];

  Directory makeTempDir() {
    final dir = Directory.systemTemp.createTempSync(
      'omnicinema-win-installer-test-',
    );
    tempDirs.add(dir);
    return dir;
  }

  tearDown(() {
    for (final dir in tempDirs) {
      if (dir.existsSync()) dir.deleteSync(recursive: true);
    }
    tempDirs.clear();
  });

  UpdateService serviceFor({
    required http.Client client,
    required UpdateInstaller installer,
    String platformKey = 'windows',
    String version = '0.4.3',
    int build = 6004,
  }) {
    return UpdateService(
      client: client,
      currentVersion: AppVersion.parse(version, build: build),
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      mirrorTemplates: const [],
      installer: installer,
      platformKey: platformKey,
    );
  }

  http.Client streamingClient(
    List<String> requested, {
    Map<String, List<int>>? bodies,
  }) {
    return MockClient.streaming((request, bodyStream) async {
      final url = request.url.toString();
      requested.add(url);
      final bytes = bodies?[url] ?? _installerBytes;
      return http.StreamedResponse(
        Stream.value(bytes),
        200,
        contentLength: bytes.length,
      );
    });
  }

  group('UpdateManifest windows_installer parsing and selection', () {
    test('parses the windows_installer asset alongside the windows zip', () {
      final manifest = UpdateManifest.fromJson(_windowsManifest());

      final installer = manifest.assetFor(UpdateManifest.windowsInstallerKey);
      expect(installer, isNotNull);
      expect(installer!.fileName, _installerName);
      expect(installer.size, _installerBytes.length);
      expect(installer.sha256, sha256.convert(_installerBytes).toString());
      expect(installer.url, _installerUrl);
      expect(installer.mirrors, ['https://mirror.example/$_installerName']);
      expect(manifest.windowsInstaller, same(installer));

      final zip = manifest.assetFor('windows');
      expect(zip, isNotNull);
      expect(zip!.fileName, _zipName);
      expect(zip.sha256, sha256.convert(_zipBytes).toString());

      final withoutInstaller = UpdateManifest.fromJson(
        _windowsManifest(includeInstaller: false),
      );
      expect(withoutInstaller.windowsInstaller, isNull);
      expect(withoutInstaller.assetFor('windows'), isNotNull);
    });

    test('Windows target prefers windows_installer and falls back to zip', () {
      final withInstaller = UpdateManifest.fromJson(_windowsManifest());
      final service = serviceFor(
        client: MockClient((request) async => http.Response('{}', 200)),
        installer: _PlainInstaller(makeTempDir()),
      );
      expect(service.resolveAssetKey(withInstaller), 'windows_installer');
      expect(service.assetFor(withInstaller)!.fileName, _installerName);

      final withoutInstaller = UpdateManifest.fromJson(
        _windowsManifest(includeInstaller: false),
      );
      expect(service.resolveAssetKey(withoutInstaller), 'windows');
      expect(service.assetFor(withoutInstaller)!.fileName, _zipName);

      final installerOnly = UpdateManifest.fromJson(
        _windowsManifest(includeZip: false),
      );
      expect(service.resolveAssetKey(installerOnly), 'windows_installer');
    });

    test('non-Windows platforms never select windows_installer', () {
      final manifest = UpdateManifest.fromJson({
        ..._windowsManifest(),
        'assets': {
          ...(_windowsManifest()['assets'] as Map<String, dynamic>),
          'android': _assetJson(
            fileName: 'OmniCinema-android-universal.apk',
            bytes: _zipBytes,
            url: 'https://github.com/thodstein/omnicinema/releases/download/build-5/OmniCinema-android-universal.apk',
          ),
        },
      });
      final temp = makeTempDir();
      for (final entry in const [
        ('android', 'android'),
        ('linux', 'linux'),
        ('web', 'web'),
      ]) {
        final service = serviceFor(
          client: MockClient((request) async => http.Response('{}', 200)),
          installer: _PlainInstaller(temp),
          platformKey: entry.$1,
        );
        expect(service.resolveAssetKey(manifest), entry.$2, reason: entry.$1);
      }
      final android = serviceFor(
        client: MockClient((request) async => http.Response('{}', 200)),
        installer: _PlainInstaller(temp),
        platformKey: 'android',
      );
      expect(android.assetFor(manifest)!.fileName, endsWith('.apk'));
    });
  });

  group('UpdateService Windows installer flow', () {
    test('downloads and verifies the installer, then runs it silently without the zip script', () async {
      final temp = makeTempDir();
      final requested = <String>[];
      var starterCalls = 0;
      String? spawnedExe;
      List<String>? spawnedArgs;
      List<int>? bytesAtSpawn;
      final installer = IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        startInstaller: (exePath, args) async {
          starterCalls++;
          spawnedExe = exePath;
          spawnedArgs = args;
          bytesAtSpawn = File(exePath).readAsBytesSync();
          return 0;
        },
        startApplyScript: (scriptPath) async {
          fail('Скрипт apply-update.ps1 не должен запускаться при установщике');
        },
      );
      final service = serviceFor(
        client: streamingClient(requested),
        installer: installer,
      );
      final manifest = UpdateManifest.fromJson(_windowsManifest());
      final progress = <double>[];

      final outcome = await service.downloadAndInstall(
        manifest,
        onProgress: (received, total) {
          if (total != null && total > 0) progress.add(received / total);
        },
      );

      expect(outcome.asset.fileName, _installerName);
      expect(outcome.sourceUrl, _installerUrl);
      expect(outcome.usedMirror, isFalse);
      expect(outcome.install.installed, isTrue);
      expect(outcome.install.message, contains('Обновление установлено'));
      expect(requested, [_installerUrl]);
      expect(starterCalls, 1);
      expect(
        spawnedExe,
        '${temp.path}${Platform.pathSeparator}omnicinema-setup-6005.exe',
      );
      expect(spawnedArgs, [
        '/VERYSILENT',
        '/SUPPRESSMSGBOXES',
        '/NORESTART',
        '/CLOSEAPPLICATIONS',
        '/SP-',
      ]);
      expect(bytesAtSpawn, _installerBytes);
      expect(progress, isNotEmpty);
      expect(progress.last, 1.0);
      expect(File('$spawnedExe.part').existsSync(), isFalse);
      expect(
        File('${temp.path}${Platform.pathSeparator}apply-update.ps1')
            .existsSync(),
        isFalse,
      );
    });

    test('installer SHA-256 mismatch never executes the setup and falls back to the mirror', () async {
      final temp = makeTempDir();
      final requested = <String>[];
      final corrupt = Uint8List.fromList(
        List<int>.filled(_installerBytes.length, 0),
      );
      var starterCalls = 0;
      final installer = IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        startInstaller: (exePath, args) async {
          starterCalls++;
          return 0;
        },
      );
      final mirrorUrl = 'https://mirror.example/$_installerName';
      final client = MockClient.streaming((request, bodyStream) async {
        final url = request.url.toString();
        requested.add(url);
        final bytes = url == _installerUrl ? corrupt : _installerBytes;
        return http.StreamedResponse(
          Stream.value(bytes),
          200,
          contentLength: bytes.length,
        );
      });
      final service = serviceFor(client: client, installer: installer);
      final manifest = UpdateManifest.fromJson(_windowsManifest());

      final outcome = await service.downloadAndInstall(manifest);

      expect(starterCalls, 1);
      expect(requested, [_installerUrl, mirrorUrl]);
      expect(outcome.usedMirror, isTrue);
      expect(outcome.sourceUrl, mirrorUrl);
      expect(outcome.asset.fileName, _installerName);
      expect(outcome.install.installed, isTrue);
      expect(
        File('${temp.path}${Platform.pathSeparator}omnicinema-setup-6005.exe')
            .readAsBytesSync(),
        _installerBytes,
      );
    });

    test('installer checksum failure on every source reports the existing Russian error and does not spawn', () async {
      final temp = makeTempDir();
      var starterCalls = 0;
      final installer = IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        startInstaller: (exePath, args) async {
          starterCalls++;
          return 0;
        },
      );
      final requested = <String>[];
      final service = serviceFor(
        client: streamingClient(
          requested,
          bodies: {
            _installerUrl: List<int>.filled(_installerBytes.length, 1),
            'https://mirror.example/$_installerName': List<int>.filled(
              _installerBytes.length,
              2,
            ),
          },
        ),
        installer: installer,
      );
      final manifest = UpdateManifest.fromJson(_windowsManifest());

      await expectLater(
        service.downloadAndInstall(manifest),
        throwsA(
          isA<UpdateException>().having(
            (error) => error.message,
            'message',
            allOf(
              contains('Не удалось скачать обновление'),
              contains('контрольная сумма SHA-256 не совпала'),
            ),
          ),
        ),
      );
      expect(starterCalls, 0);
      expect(
        temp.listSync().where((entity) => entity.path.endsWith('.exe')),
        isEmpty,
      );
      expect(
        temp.listSync().where((entity) => entity.path.endsWith('.part')),
        isEmpty,
      );
    });

    test('non-zero installer exit code surfaces an error with the exit code and does not use the zip fallback', () async {
      final temp = makeTempDir();
      final requested = <String>[];
      var applyScriptCalls = 0;
      final installer = IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        startInstaller: (exePath, args) async => 5,
        startApplyScript: (scriptPath) async {
          applyScriptCalls++;
        },
        onExit: () async {},
      );
      final service = serviceFor(
        client: streamingClient(
          requested,
          bodies: {_installerUrl: _installerBytes, _zipUrl: _zipBytes},
        ),
        installer: installer,
      );
      final manifest = UpdateManifest.fromJson(_windowsManifest());

      await expectLater(
        service.downloadAndInstall(manifest),
        throwsA(
          isA<UpdateException>().having(
            (error) => error.message,
            'message',
            allOf(
              contains('Установщик обновления завершился с ошибкой'),
              contains('код выхода 5'),
              contains('omnicinema-setup-6005.exe'),
            ),
          ),
        ),
      );
      expect(requested, [_installerUrl]);
      expect(applyScriptCalls, 0);
    });

    test(
      'setup spawn failure falls back to the portable zip and apply-update.ps1',
      () async {
        final temp = makeTempDir();
        final requested = <String>[];
        var starterCalls = 0;
        String? startedScript;
        var exitCalls = 0;
        final installer = IoUpdateInstaller(
          platformKey: 'windows',
          temporaryDirectoryProvider: () async => temp,
          startInstaller: (exePath, args) async {
            starterCalls++;
            throw ProcessException(exePath, args, 'не запускается', 193);
          },
          startApplyScript: (scriptPath) async {
            startedScript = scriptPath;
          },
          onExit: () async {
            exitCalls++;
          },
        );
        final service = serviceFor(
          client: streamingClient(
            requested,
            bodies: {_installerUrl: _installerBytes, _zipUrl: _zipBytes},
          ),
          installer: installer,
        );
        final manifest = UpdateManifest.fromJson(_windowsManifest());

        final outcome = await service.downloadAndInstall(manifest);

        expect(starterCalls, 1);
        expect(requested, [_installerUrl, _zipUrl]);
        expect(outcome.asset.fileName, _zipName);
        expect(outcome.sourceUrl, _zipUrl);
        expect(outcome.install.installed, isTrue);
        expect(outcome.install.message, contains('перезапустится'));
        expect(
          startedScript,
          '${temp.path}${Platform.pathSeparator}apply-update.ps1',
        );
        final script = utf8.decode(
          File(startedScript!).readAsBytesSync().sublist(3),
        );
        expect(script, contains('Expand-Archive'));
        expect(script, contains('omnicinema-update-6005.zip'));
        await Future<void>.delayed(Duration.zero);
        expect(exitCalls, 1);
      },
    );

    test(
      'installer absent downloads the portable zip and runs apply-update.ps1',
      () async {
        final temp = makeTempDir();
        final requested = <String>[];
        var starterCalls = 0;
        String? startedScript;
        var exitCalls = 0;
        final installer = IoUpdateInstaller(
          platformKey: 'windows',
          temporaryDirectoryProvider: () async => temp,
          startInstaller: (exePath, args) async {
            starterCalls++;
            return 0;
          },
          startApplyScript: (scriptPath) async {
            startedScript = scriptPath;
          },
          onExit: () async {
            exitCalls++;
          },
        );
        final service = serviceFor(
          client: streamingClient(requested, bodies: {_zipUrl: _zipBytes}),
          installer: installer,
        );
        final manifest = UpdateManifest.fromJson(
          _windowsManifest(includeInstaller: false),
        );

        final outcome = await service.downloadAndInstall(manifest);

        expect(starterCalls, 0);
        expect(requested, [_zipUrl]);
        expect(outcome.asset.fileName, _zipName);
        expect(outcome.install.installed, isTrue);
        expect(outcome.install.message, contains('перезапустится'));
        expect(startedScript, isNotNull);
        expect(File(startedScript!).existsSync(), isTrue);
        await Future<void>.delayed(Duration.zero);
        expect(exitCalls, 1);
      },
    );

    test(
      'installer without a setup runner falls back to the portable zip asset',
      () async {
        final temp = makeTempDir();
        final requested = <String>[];
        final installer = _PlainInstaller(temp);
        final service = serviceFor(
          client: streamingClient(requested, bodies: {_zipUrl: _zipBytes}),
          installer: installer,
        );
        final manifest = UpdateManifest.fromJson(_windowsManifest());

        final outcome = await service.downloadAndInstall(manifest);

        expect(requested, [_zipUrl]);
        expect(outcome.asset.fileName, _zipName);
        expect(installer.installedFiles, [_zipName]);
        expect(installer.linkedAssets, isEmpty);
      },
    );

    test(
      'UnsupportedError from the setup runner falls back to the zip asset',
      () async {
        final temp = makeTempDir();
        final requested = <String>[];
        final installer = _UnsupportedRunnerInstaller(temp);
        final service = serviceFor(
          client: streamingClient(requested, bodies: {_zipUrl: _zipBytes}),
          installer: installer,
        );
        final manifest = UpdateManifest.fromJson(_windowsManifest());

        final outcome = await service.downloadAndInstall(manifest);

        expect(installer.installerCalls, 1);
        expect(requested, [_installerUrl, _zipUrl]);
        expect(outcome.asset.fileName, _zipName);
        expect(installer.installedFiles, [_zipName]);
      },
    );

    test(
      'setup launch failure without a zip asset surfaces the launch error',
      () async {
        final temp = makeTempDir();
        final requested = <String>[];
        final installer = IoUpdateInstaller(
          platformKey: 'windows',
          temporaryDirectoryProvider: () async => temp,
          startInstaller: (exePath, args) async {
            throw ProcessException(exePath, args, 'нет доступа', 5);
          },
        );
        final service = serviceFor(
          client: streamingClient(requested),
          installer: installer,
        );
        final manifest = UpdateManifest.fromJson(
          _windowsManifest(includeZip: false),
        );

        await expectLater(
          service.downloadAndInstall(manifest),
          throwsA(
            isA<UpdateException>().having(
              (error) => error.message,
              'message',
              allOf(
                contains('Не удалось запустить установщик обновления'),
                contains('вручную'),
              ),
            ),
          ),
        );
        expect(requested, [_installerUrl]);
      },
    );
  });

  group('windowsInstallerArgs', () {
    test('builds the silent Inno Setup flags', () {
      expect(windowsInstallerArgs(), [
        '/VERYSILENT',
        '/SUPPRESSMSGBOXES',
        '/NORESTART',
        '/CLOSEAPPLICATIONS',
        '/SP-',
      ]);
      expect(windowsInstallerArgs(installDir: '   '), [
        '/VERYSILENT',
        '/SUPPRESSMSGBOXES',
        '/NORESTART',
        '/CLOSEAPPLICATIONS',
        '/SP-',
      ]);
      expect(windowsInstallerArgs(installDir: r'C:\Games\Omni Cinema'), [
        '/VERYSILENT',
        '/SUPPRESSMSGBOXES',
        '/NORESTART',
        '/CLOSEAPPLICATIONS',
        '/SP-',
        r'/DIR=C:\Games\Omni Cinema',
      ]);
      expect(
        windowsInstallerArgs(installDir: '  D:\\Apps\\Omni  ').last,
        r'/DIR=D:\Apps\Omni',
      );
    });
  });

  group('IoUpdateInstaller Windows setup', () {
    IoUpdateInstaller windowsInstaller({
      required Directory temp,
      required WindowsInstallerStarter startInstaller,
    }) {
      return IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        startInstaller: startInstaller,
      );
    }

    File makeExe(Directory temp) {
      final exe = File('${temp.path}${Platform.pathSeparator}$_installerName')
        ..writeAsBytesSync(_installerBytes, flush: true);
      return exe;
    }

    test(
      'prepareTarget puts the installer exe into temp with build suffix',
      () async {
        final temp = makeTempDir();
        final installer = IoUpdateInstaller(
          platformKey: 'windows',
          temporaryDirectoryProvider: () async => temp,
        );
        const exeAsset = UpdateAsset(
          fileName: _installerName,
          size: 4,
          sha256: '',
          url: _installerUrl,
          mirrors: [],
        );
        expect(
          await installer.prepareTarget(exeAsset, build: 6005),
          '${temp.path}${Platform.pathSeparator}omnicinema-setup-6005.exe',
        );
        expect(
          await installer.prepareTarget(exeAsset),
          '${temp.path}${Platform.pathSeparator}omnicinema-setup.exe',
        );
        const zipAsset = UpdateAsset(
          fileName: _zipName,
          size: 4,
          sha256: '',
          url: _zipUrl,
          mirrors: [],
        );
        expect(
          await installer.prepareTarget(zipAsset, build: 6005),
          '${temp.path}${Platform.pathSeparator}omnicinema-update-6005.zip',
        );
      },
    );

    test(
      'installInstaller runs the setup with silent flags and waits for exit 0',
      () async {
        final temp = makeTempDir();
        final exe = makeExe(temp);
        final calls = <(String, List<String>)>[];
        final installer = windowsInstaller(
          temp: temp,
          startInstaller: (exePath, args) async {
            calls.add((exePath, List<String>.of(args)));
            return 0;
          },
        );

        final result = await installer.installInstaller(exe.path);

        expect(result.installed, isTrue);
        expect(result.openedLink, isFalse);
        expect(result.message, contains('Обновление установлено'));
        expect(calls, hasLength(1));
        expect(calls.single.$1, exe.path);
        expect(calls.single.$2, [
          '/VERYSILENT',
          '/SUPPRESSMSGBOXES',
          '/NORESTART',
          '/CLOSEAPPLICATIONS',
          '/SP-',
        ]);
      },
    );

    test('installInstaller passes /DIR when installDir is provided', () async {
      final temp = makeTempDir();
      final exe = makeExe(temp);
      List<String>? args;
      final installer = windowsInstaller(
        temp: temp,
        startInstaller: (exePath, value) async {
          args = value;
          return 0;
        },
      );

      final result = await installer.installInstaller(
        exe.path,
        installDir: r'D:\OmniCinema App',
      );

      expect(result.installed, isTrue);
      expect(args, contains(r'/DIR=D:\OmniCinema App'));
      expect(args!.first, '/VERYSILENT');
    });

    test(
      'installInstaller reports non-zero exit code with the saved path',
      () async {
        final temp = makeTempDir();
        final exe = makeExe(temp);
        final installer = windowsInstaller(
          temp: temp,
          startInstaller: (exePath, args) async => 3010,
        );

        final result = await installer.installInstaller(exe.path);

        expect(result.installed, isFalse);
        expect(result.openedLink, isFalse);
        expect(result.message, contains('код выхода 3010'));
        expect(result.message, contains(exe.path));
      },
    );

    test('installInstaller wraps spawn failures into WindowsInstallerLaunchException', () async {
      final temp = makeTempDir();
      final exe = makeExe(temp);
      final installer = windowsInstaller(
        temp: temp,
        startInstaller: (exePath, args) async {
          throw ProcessException(exePath, args, 'отказано в доступе', 5);
        },
      );

      await expectLater(
        installer.installInstaller(exe.path),
        throwsA(
          isA<WindowsInstallerLaunchException>().having(
            (error) => error.message,
            'message',
            allOf(
              contains('Не удалось запустить установщик обновления'),
              contains(exe.path),
            ),
          ),
        ),
      );
    });

    test(
      'installInstaller rejects a missing or empty installer without spawning',
      () async {
        final temp = makeTempDir();
        var calls = 0;
        final installer = windowsInstaller(
          temp: temp,
          startInstaller: (exePath, args) async {
            calls++;
            return 0;
          },
        );

        final missing = await installer.installInstaller(
          '${temp.path}${Platform.pathSeparator}missing-setup.exe',
        );
        expect(missing.installed, isFalse);
        expect(missing.message, contains('Файл установщика не найден'));

        final empty = File('${temp.path}${Platform.pathSeparator}empty.exe')
          ..writeAsBytesSync(const [], flush: true);
        final emptyResult = await installer.installInstaller(empty.path);
        expect(emptyResult.installed, isFalse);
        expect(emptyResult.message, contains('Файл установщика не найден'));
        expect(calls, 0);
      },
    );

    test(
      'installInstaller throws UnsupportedError for non-Windows platforms',
      () async {
        final temp = makeTempDir();
        final exe = makeExe(temp);
        var calls = 0;
        final installer = IoUpdateInstaller(
          platformKey: 'linux',
          temporaryDirectoryProvider: () async => temp,
          startInstaller: (exePath, args) async {
            calls++;
            return 0;
          },
        );

        await expectLater(
          installer.installInstaller(exe.path),
          throwsA(isA<UnsupportedError>()),
        );
        expect(calls, 0);
      },
    );
  });
}
