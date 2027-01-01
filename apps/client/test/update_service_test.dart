import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/updates/update_canonical.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_installer_web.dart'
    as web_installer;
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';

class FakeInstaller implements UpdateInstaller {
  FakeInstaller({
    this.message = 'Установлено (тест)',
    this.downloadToFile = true,
  });

  final String message;
  @override
  final bool downloadToFile;
  final List<String> installedFiles = [];
  final List<String> installedPaths = [];
  final List<int> installedSizes = [];
  final List<int> preparedBuilds = [];
  final List<bool> partExistedAtPrepare = [];
  final List<UpdateAsset> linkedAssets = [];
  Directory? _dir;

  Directory get _workDir =>
      _dir ??= Directory.systemTemp.createTempSync('omnicinema-update-test-');

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async {
    preparedBuilds.add(build);
    final name = asset.fileName.isNotEmpty ? asset.fileName : 'update.bin';
    final target = '${_workDir.path}${Platform.pathSeparator}$name';
    partExistedAtPrepare.add(File('$target.part').existsSync());
    return target;
  }

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    installedFiles.add(asset.fileName);
    installedPaths.add(path);
    final file = File(path);
    installedSizes.add(file.existsSync() ? file.lengthSync() : 0);
    return InstallResult(installed: true, message: message);
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    linkedAssets.add(asset);
    return InstallResult(installed: true, openedLink: true, message: message);
  }

  List<FileSystemEntity> get workDirEntries {
    final dir = _dir;
    if (dir == null || !dir.existsSync()) return const [];
    return dir.listSync();
  }

  void dispose() {
    final dir = _dir;
    _dir = null;
    if (dir != null && dir.existsSync()) {
      dir.deleteSync(recursive: true);
    }
  }
}

String manifestJson({
  String version = '0.2.0',
  int build = 2,
  int? buildNumber,
  required List<int> apkBytes,
  String? sha256Override,
  String releaseUrl = 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-android-universal.apk',
}) {
  final digest = sha256Override ?? sha256.convert(apkBytes).toString();
  return jsonEncode({
    'format': 1,
    'version': version,
    'build': build,
    'build_number': ?buildNumber,
    'release_tag': 'auto-latest',
    'released_at': '2026-12-26T12:00:00Z',
    'notes': 'Тестовое обновление',
    'assets': {
      'android': {
        'file_name': 'OmniCinema-android-universal.apk',
        'size': apkBytes.length,
        'sha256': digest,
        'url': releaseUrl,
        'mirrors': ['https://mirror.example/OmniCinema-android-universal.apk'],
      },
      'windows': {
        'file_name': 'OmniCinema-windows-x64.zip',
        'size': 1,
        'sha256': 'abc',
        'url': 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-windows-x64.zip',
        'mirrors': <String>[],
      },
    },
  });
}

const MethodChannel _updaterChannel = MethodChannel(
  'com.thodstein.omnicinema/updater',
);
const MethodChannel _urlLauncherChannel = MethodChannel(
  'plugins.flutter.io/url_launcher',
);

void _mockUpdater(Future<Object?> Function(MethodCall call) handler) {
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      .setMockMethodCallHandler(_updaterChannel, handler);
}

void _mockUrlLauncher(Future<Object?> Function(MethodCall call) handler) {
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      .setMockMethodCallHandler(_urlLauncherChannel, handler);
}

void _resetMethodChannels() {
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  messenger.setMockMethodCallHandler(_updaterChannel, null);
  messenger.setMockMethodCallHandler(_urlLauncherChannel, null);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final apkBytes = Uint8List.fromList(List<int>.generate(64, (index) => index));
  final current = AppVersion.parse('0.1.0', build: 1);

  tearDown(_resetMethodChannels);

  test('AppVersion compares build numbers and semantic versions', () {
    expect(
      AppVersion.parse('0.2.0', build: 2).compareNewer(current),
      greaterThan(0),
    );
    expect(AppVersion.parse('0.1.0', build: 1).compareNewer(current), 0);
    expect(AppVersion.parse('0.1.0', build: 0).compareNewer(current), 0);
    expect(AppVersion.parse('0.0.9').compareNewer(current), lessThan(0));
    // Split APKs get an ABI version-code offset (e.g. 1003): a newer semantic
    // version still wins, while the same version compares by build number.
    final splitArmv7 = AppVersion.parse('0.1.0', build: 1003);
    expect(
      AppVersion.parse('0.2.0', build: 4).compareNewer(splitArmv7),
      greaterThan(0),
    );
    expect(
      AppVersion.parse('0.1.0', build: 1004).compareNewer(splitArmv7),
      greaterThan(0),
    );
    expect(AppVersion.parse('0.1.0', build: 1003).compareNewer(splitArmv7), 0);
    expect(
      AppVersion.parse('1.0.0').compareNewer(AppVersion.parse('0.9.9')),
      greaterThan(0),
    );
    expect(AppVersion.parse('1.2.3+45').build, 45);
    // Published build sequence is derived from the APK versionCode offsets:
    // +5000 universal update packages, +2000 arm64 split, +1000 armv7 split.
    expect(AppVersion.parse('0.2.0', build: 66).displayBuild, 66);
    expect(AppVersion.parse('0.2.0', build: 1066).displayBuild, 66);
    expect(AppVersion.parse('0.2.0', build: 2066).displayBuild, 66);
    expect(AppVersion.parse('0.2.0', build: 5066).displayBuild, 66);
    expect(
      AppVersion.parse('0.1.0', build: 2065).toString(),
      '0.1.0 (сборка 65)',
    );
    expect(
      AppVersion.parse('0.2.0', build: 5066).toString(),
      '0.2.0 (сборка 66)',
    );
    expect(AppVersion.parse('0.2.0').toString(), '0.2.0');
  });

  test(
    'UpdateManifest parses build_number and compares by version + build',
    () {
      final withSeq = UpdateManifest.fromJson(
        jsonDecode(
          manifestJson(build: 5066, buildNumber: 66, apkBytes: apkBytes),
        ) as Map<String, dynamic>,
      );
      expect(withSeq.build, 5066);
      expect(withSeq.buildNumber, 66);
      expect(withSeq.displayBuild, 66);
      expect(withSeq.appVersion.build, 5066);
      // Split APK arm64 build-65 carries versionCode 2065; the universal APK
      // with versionCode 5066 must be treated as an update.
      expect(
        withSeq.isNewerThan(AppVersion.parse('0.1.0', build: 2065)),
        isTrue,
      );
      expect(
        withSeq.isNewerThan(AppVersion.parse('0.2.0', build: 5066)),
        isFalse,
      );

      // Legacy manifests without build_number fall back to build.
      final legacy = UpdateManifest.fromJson(
        jsonDecode(manifestJson(build: 5066, apkBytes: apkBytes))
            as Map<String, dynamic>,
      );
      expect(legacy.buildNumber, 5066);
      expect(legacy.displayBuild, 5066);

      // Explicit zero also falls back to build.
      final zero = UpdateManifest.fromJson({
        ...jsonDecode(manifestJson(build: 5066, apkBytes: apkBytes))
            as Map<String, dynamic>,
        'build_number': 0,
      });
      expect(zero.buildNumber, 5066);
      expect(zero.displayBuild, 5066);
    },
  );

  test('checkForUpdates treats universal build 5066 as newer than split 2065 and up to date for 5066', () async {
    final body = manifestJson(
      version: '0.2.0',
      build: 5066,
      buildNumber: 66,
      apkBytes: apkBytes,
    );
    UpdateService serviceFor(int build) => UpdateService(
      client: MockClient(
        (request) async => http.Response(
          body,
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
      currentVersion: AppVersion.parse('0.2.0', build: build),
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      installer: FakeInstaller(),
      platformKey: 'android',
    );

    final split = await serviceFor(2065).checkForUpdates();
    expect(split.ok, isTrue);
    expect(split.updateAvailable, isTrue);
    expect(split.manifest!.displayBuild, 66);

    final universal = await serviceFor(5066).checkForUpdates();
    expect(universal.ok, isTrue);
    expect(universal.updateAvailable, isFalse);

    // Version name still wins when the installed build is ahead.
    final newerVersion = UpdateService(
      client: MockClient(
        (request) async => http.Response(
          manifestJson(version: '0.3.0', build: 5067, apkBytes: apkBytes),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
      currentVersion: AppVersion.parse('0.2.0', build: 5066),
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      installer: FakeInstaller(),
      platformKey: 'android',
    );
    final upgraded = await newerVersion.checkForUpdates();
    expect(upgraded.ok, isTrue);
    expect(upgraded.updateAvailable, isTrue);
  });

  group('installed split builds and update assets', () {
    Map<String, dynamic> fullManifest({
      String version = '0.4.1',
      int build = 5069,
      int? buildNumber = 69,
    }) {
      final map = jsonDecode(
        manifestJson(
          version: version,
          build: build,
          buildNumber: buildNumber,
          apkBytes: apkBytes,
        ),
      ) as Map<String, dynamic>;
      final assets = map['assets'] as Map<String, dynamic>;
      Map<String, dynamic> asset(String fileName) => {
        'file_name': fileName,
        'size': apkBytes.length,
        'sha256': sha256.convert(apkBytes).toString(),
        'url':
            'https://github.com/thodstein/omnicinema/releases/download/build-69/$fileName',
        'mirrors': <String>[],
      };
      assets['android_arm64'] = asset('OmniCinema-android-arm64-v8a.apk');
      assets['android_armv7'] = asset('OmniCinema-android-armeabi-v7a.apk');
      assets['android_tv'] = asset('OmniCinema-android-tv.apk');
      assets['android_tv_armv7'] = asset(
        'OmniCinema-android-tv-armeabi-v7a.apk',
      );
      return map;
    }

    UpdateService serviceFor({
      required String platformKey,
      required AppVersion currentVersion,
      http.Client? client,
      UpdateInstaller? installer,
    }) {
      return UpdateService(
        client:
            client ?? MockClient((request) async => http.Response('{}', 200)),
        currentVersion: currentVersion,
        requireSignature: false,
        manifestUrls: const ['https://a.example/update.json'],
        installer: installer ?? FakeInstaller(),
        platformKey: platformKey,
      );
    }

    test('TV split build 1069 is up to date with manifest 0.4.1 (build 5069, seq 69)', () {
      final manifest = UpdateManifest.fromJson(fullManifest());
      expect(manifest.comparableBuild, 69);
      expect(
        manifest.isNewerThan(AppVersion.parse('0.4.1', build: 1069)),
        isFalse,
      );
      expect(
        manifest.isNewerThan(AppVersion.parse('0.4.1', build: 2069)),
        isFalse,
      );
      expect(
        manifest.isNewerThan(AppVersion.parse('0.4.1', build: 5069)),
        isFalse,
      );
      expect(
        manifest.isNewerThan(AppVersion.parse('0.4.1', build: 68)),
        isTrue,
      );

      final next = UpdateManifest.fromJson(
        fullManifest(build: 5070, buildNumber: 70),
      );
      expect(next.comparableBuild, 70);
      expect(next.isNewerThan(AppVersion.parse('0.4.1', build: 1069)), isTrue);
      expect(next.isNewerThan(AppVersion.parse('0.4.1', build: 2069)), isTrue);
      expect(next.isNewerThan(AppVersion.parse('0.4.1', build: 5069)), isTrue);

      // A newer semantic version wins even when the build offsets differ.
      final versionBump = UpdateManifest.fromJson(
        fullManifest(version: '0.5.0', build: 5070, buildNumber: 70),
      );
      expect(
        versionBump.isNewerThan(AppVersion.parse('0.4.1', build: 5069)),
        isTrue,
      );
    });

    test('legacy manifest without build_number strips the universal offset for comparison', () {
      final legacy = UpdateManifest.fromJson(
        jsonDecode(manifestJson(build: 5066, apkBytes: apkBytes))
            as Map<String, dynamic>,
      );
      expect(legacy.comparableBuild, 66);
      // The UI fallback for legacy manifests stays unchanged.
      expect(legacy.displayBuild, 5066);
      expect(
        legacy.isNewerThan(AppVersion.parse('0.2.0', build: 2065)),
        isTrue,
      );
      expect(
        legacy.isNewerThan(AppVersion.parse('0.2.0', build: 5066)),
        isFalse,
      );
      expect(
        legacy.isNewerThan(AppVersion.parse('0.2.0', build: 1066)),
        isFalse,
      );
    });

    test('checkForUpdates treats an installed split build as up to date with the same release', () async {
      final body = jsonEncode(fullManifest());
      final client = MockClient(
        (request) async => http.Response(
          body,
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      );

      for (final build in [69, 1069, 2069, 5069]) {
        final result = await serviceFor(
          platformKey: 'android',
          currentVersion: AppVersion.parse('0.4.1', build: build),
          client: client,
        ).checkForUpdates();
        expect(result.ok, isTrue);
        expect(result.updateAvailable, isFalse, reason: 'build $build');
      }

      final outdated = await serviceFor(
        platformKey: 'android_tv',
        currentVersion: AppVersion.parse('0.4.1', build: 1068),
        client: client,
      ).checkForUpdates();
      expect(outdated.ok, isTrue);
      expect(outdated.updateAvailable, isTrue);
    });

    test(
      'resolveAssetKey picks the split asset matching the installed build',
      () {
        final manifest = UpdateManifest.fromJson(fullManifest());
        String keyFor(String platformKey, int build) => serviceFor(
          platformKey: platformKey,
          currentVersion: AppVersion.parse('0.4.1', build: build),
        ).resolveAssetKey(manifest);

        expect(keyFor('android_tv', 1069), 'android_tv_armv7');
        expect(keyFor('android_tv', 5069), 'android_tv');
        expect(keyFor('android_tv', 2069), 'android_tv');
        expect(keyFor('android_tv', 69), 'android_tv');
        expect(keyFor('android', 1069), 'android_armv7');
        expect(keyFor('android', 2069), 'android_arm64');
        expect(keyFor('android', 5069), 'android');
        expect(keyFor('android', 69), 'android');
        expect(keyFor('windows', 5069), 'windows');
      },
    );

    test(
      'resolveAssetKey falls back to the base asset when no split asset exists',
      () {
        final manifest = UpdateManifest.fromJson(
          jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
        );
        final tv = serviceFor(
          platformKey: 'android_tv',
          currentVersion: AppVersion.parse('0.2.0', build: 1069),
        );
        expect(tv.resolveAssetKey(manifest), 'android_tv');
        final mobile = serviceFor(
          platformKey: 'android',
          currentVersion: AppVersion.parse('0.2.0', build: 1069),
        );
        expect(mobile.resolveAssetKey(manifest), 'android');
        expect(
          mobile.assetFor(manifest)!.fileName,
          'OmniCinema-android-universal.apk',
        );
      },
    );

    test('downloadAndInstall picks the compact TV split APK for an installed TV split build', () async {
      final requested = <String>[];
      final client = MockClient.streaming((request, bodyStream) async {
        requested.add(request.url.toString());
        return http.StreamedResponse(
          Stream.value(apkBytes),
          200,
          contentLength: apkBytes.length,
        );
      });
      final installer = FakeInstaller();
      addTearDown(installer.dispose);
      final service = serviceFor(
        platformKey: 'android_tv',
        currentVersion: AppVersion.parse('0.4.1', build: 1069),
        client: client,
        installer: installer,
      );
      final manifest = UpdateManifest.fromJson(fullManifest());

      final outcome = await service.downloadAndInstall(manifest);

      expect(outcome.asset.fileName, 'OmniCinema-android-tv-armeabi-v7a.apk');
      expect(
        requested.single,
        endsWith('/OmniCinema-android-tv-armeabi-v7a.apk'),
      );
      expect(installer.installedFiles, [
        'OmniCinema-android-tv-armeabi-v7a.apk',
      ]);
    });

    test('downloadAndInstall stays on the universal asset for universal and mobile split builds', () async {
      final manifest = UpdateManifest.fromJson(fullManifest());
      for (final entry in const [
        ('android_tv', 5069, 'OmniCinema-android-tv.apk'),
        ('android', 5069, 'OmniCinema-android-universal.apk'),
        ('android', 1069, 'OmniCinema-android-armeabi-v7a.apk'),
        ('android', 2069, 'OmniCinema-android-arm64-v8a.apk'),
      ]) {
        final requested = <String>[];
        final client = MockClient.streaming((request, bodyStream) async {
          requested.add(request.url.toString());
          return http.StreamedResponse(
            Stream.value(apkBytes),
            200,
            contentLength: apkBytes.length,
          );
        });
        final installer = FakeInstaller();
        addTearDown(installer.dispose);
        final service = serviceFor(
          platformKey: entry.$1,
          currentVersion: AppVersion.parse('0.4.1', build: entry.$2),
          client: client,
          installer: installer,
        );

        final outcome = await service.downloadAndInstall(manifest);

        expect(
          outcome.asset.fileName,
          entry.$3,
          reason: '${entry.$1}/${entry.$2}',
        );
        expect(requested.single, endsWith('/${entry.$3}'));
        expect(installer.installedFiles, [entry.$3]);
      }
    });
  });

  test('checkForUpdates falls back to the next mirror source', () async {
    final requested = <String>[];
    final client = MockClient((request) async {
      requested.add(request.url.toString());
      if (request.url.host == 'cdn.jsdelivr.net') {
        return http.Response('bad gateway', 502);
      }
      return http.Response(
        manifestJson(apkBytes: apkBytes),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    });
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const [
        'https://cdn.jsdelivr.net/gh/thodstein/omnicinema@updates/omnicinema_update.json',
        'https://raw.githubusercontent.com/thodstein/omnicinema/updates/omnicinema_update.json',
      ],
      mirrorTemplates: const ['https://gh-proxy.example/{url}'],
      installer: FakeInstaller(),
      platformKey: 'android',
    );

    final result = await service.checkForUpdates();
    expect(result.ok, isTrue);
    expect(result.updateAvailable, isTrue);
    expect(result.manifest!.version, '0.2.0');
    expect(result.sourceUrl, contains('raw.githubusercontent.com'));
    expect(result.error, isNull);
    expect(requested, hasLength(2));
  });

  test('checkForUpdates returns partial success when one source hangs (4s per-source timeout)', () async {
    expect(UpdateService.manifestSourceTimeout, const Duration(seconds: 4));
    final requested = <String>[];
    final client = MockClient((request) async {
      requested.add(request.url.toString());
      if (request.url.host == 'slow.example') {
        return Completer<http.Response>().future;
      }
      return http.Response(
        manifestJson(apkBytes: apkBytes),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    });
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const [
        'https://slow.example/update.json',
        'https://fast.example/update.json',
      ],
      installer: FakeInstaller(),
      platformKey: 'android',
      timeout: const Duration(milliseconds: 150),
    );

    final watch = Stopwatch()..start();
    final result = await service.checkForUpdates();
    watch.stop();
    expect(result.ok, isTrue);
    expect(result.sourceUrl, contains('fast.example'));
    expect(result.error, isNull);
    expect(requested, hasLength(2));
    expect(watch.elapsed, lessThan(const Duration(seconds: 2)));
  });

  test('checkForUpdates reports up-to-date and total failure', () async {
    final upToDate = UpdateService(
      client: MockClient(
        (request) async => http.Response(
          manifestJson(version: '0.1.0', build: 1, apkBytes: apkBytes),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      installer: FakeInstaller(),
      platformKey: 'android',
    );
    final result = await upToDate.checkForUpdates();
    expect(result.ok, isTrue);
    expect(result.updateAvailable, isFalse);

    final failing = UpdateService(
      client: MockClient((request) async => http.Response('nope', 500)),
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const [
        'https://a.example/update.json',
        'https://b.example/update.json',
      ],
      installer: FakeInstaller(),
      platformKey: 'android',
    );
    final failed = await failing.checkForUpdates();
    expect(failed.ok, isFalse);
    expect(failed.error, contains('Не удалось проверить обновления'));
    expect(failed.error, contains('a.example'));
    expect(failed.error, contains('b.example'));
  });

  test(
    'checkForUpdates picks the newest manifest when a CDN mirror is stale',
    () async {
      final client = MockClient((request) async {
        final stale = request.url.host == 'cdn.jsdelivr.net';
        return http.Response(
          stale
              ? manifestJson(version: '0.1.0', build: 1, apkBytes: apkBytes)
              : manifestJson(version: '0.2.0', build: 2, apkBytes: apkBytes),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      });
      final service = UpdateService(
        client: client,
        currentVersion: current,
        requireSignature: false,
        manifestUrls: const [
          'https://cdn.jsdelivr.net/gh/thodstein/omnicinema@updates/omnicinema_update.json',
          'https://raw.githubusercontent.com/thodstein/omnicinema/updates/omnicinema_update.json',
        ],
        installer: FakeInstaller(),
        platformKey: 'android',
      );
      final result = await service.checkForUpdates();
      expect(result.ok, isTrue);
      expect(result.updateAvailable, isTrue);
      expect(result.manifest!.build, 2);
      expect(result.sourceUrl, contains('raw.githubusercontent.com'));
    },
  );

  test(
    'downloadAndInstall verifies SHA-256 and falls back to a mirror',
    () async {
      final requested = <String>[];
      final client = MockClient.streaming((request, bodyStream) async {
        requested.add(request.url.toString());
        if (request.url.host == 'github.com') {
          return http.StreamedResponse(
            Stream.value(utf8.encode('proxy error')),
            502,
            contentLength: 11,
          );
        }
        return http.StreamedResponse(
          Stream.value(apkBytes),
          200,
          contentLength: apkBytes.length,
        );
      });
      final installer = FakeInstaller();
      addTearDown(installer.dispose);
      final service = UpdateService(
        client: client,
        currentVersion: current,
        requireSignature: false,
        manifestUrls: const ['https://a.example/update.json'],
        mirrorTemplates: const ['https://gh-proxy.example/{url}'],
        installer: installer,
        platformKey: 'android',
      );
      final manifest = UpdateManifest.fromJson(
        jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
      );

      final progress = <double>[];
      final outcome = await service.downloadAndInstall(
        manifest,
        onProgress: (received, total) {
          if (total != null) progress.add(received / total);
        },
      );

      expect(outcome.usedMirror, isTrue);
      expect(
        outcome.sourceUrl,
        'https://mirror.example/OmniCinema-android-universal.apk',
      );
      expect(installer.installedFiles, ['OmniCinema-android-universal.apk']);
      expect(installer.installedSizes, [apkBytes.length]);
      final saved = File(installer.installedPaths.single);
      expect(saved.existsSync(), isTrue);
      expect(saved.readAsBytesSync(), apkBytes);
      expect(File('${saved.path}.part').existsSync(), isFalse);
      expect(installer.workDirEntries, hasLength(1));
      expect(progress, isNotEmpty);
      expect(requested.first, startsWith('https://github.com/'));
      expect(
        requested,
        contains('https://mirror.example/OmniCinema-android-universal.apk'),
      );
    },
  );

  test('downloadAndInstall streams chunks into a file, reports progress and verifies SHA-256', () async {
    final payload = List<int>.generate(4096, (index) => index % 251);
    final payloadBytes = Uint8List.fromList(payload);
    final chunks = <List<int>>[
      payload.sublist(0, 1024),
      payload.sublist(1024, 2048),
      payload.sublist(2048, 3072),
      payload.sublist(3072, 4096),
    ];
    final manifest = UpdateManifest.fromJson(
      jsonDecode(
        manifestJson(build: 5066, buildNumber: 66, apkBytes: payloadBytes),
      ) as Map<String, dynamic>,
    );
    final client = MockClient.streaming((request, bodyStream) async {
      return http.StreamedResponse(
        Stream<List<int>>.fromIterable(chunks),
        200,
        contentLength: payload.length,
      );
    });
    final installer = FakeInstaller();
    addTearDown(installer.dispose);
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      mirrorTemplates: const [],
      installer: installer,
      platformKey: 'android',
    );
    final received = <int>[];
    final ratios = <double>[];
    final outcome = await service.downloadAndInstall(
      manifest,
      onProgress: (bytes, total) {
        received.add(bytes);
        expect(total, payload.length);
        if (total != null) ratios.add(bytes / total);
      },
    );

    expect(outcome.install.installed, isTrue);
    expect(outcome.usedMirror, isFalse);
    expect(installer.preparedBuilds, [5066]);
    expect(installer.installedFiles, ['OmniCinema-android-universal.apk']);
    final path = installer.installedPaths.single;
    final saved = File(path);
    expect(saved.existsSync(), isTrue);
    expect(saved.readAsBytesSync(), payloadBytes);
    expect(File('$path.part').existsSync(), isFalse);
    expect(installer.installedSizes, [payload.length]);
    expect(received, [1024, 2048, 3072, 4096]);
    expect(ratios.last, 1.0);
    expect(installer.workDirEntries, hasLength(1));
  });

  test('downloadAndInstall deletes .part on SHA-256 mismatch and downloads from the next mirror', () async {
    final corrupt = List<int>.filled(apkBytes.length, 0);
    final requested = <String>[];
    final client = MockClient.streaming((request, bodyStream) async {
      requested.add(request.url.toString());
      if (request.url.host == 'github.com') {
        return http.StreamedResponse(
          Stream.value(corrupt),
          200,
          contentLength: corrupt.length,
        );
      }
      return http.StreamedResponse(
        Stream.value(apkBytes),
        200,
        contentLength: apkBytes.length,
      );
    });
    final installer = FakeInstaller();
    addTearDown(installer.dispose);
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      mirrorTemplates: const [],
      installer: installer,
      platformKey: 'android',
    );
    final manifest = UpdateManifest.fromJson(
      jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
    );

    final outcome = await service.downloadAndInstall(manifest);

    expect(outcome.usedMirror, isTrue);
    expect(
      outcome.sourceUrl,
      'https://mirror.example/OmniCinema-android-universal.apk',
    );
    expect(requested, hasLength(2));
    expect(requested.first, startsWith('https://github.com/'));
    // The corrupt attempt must clean up its .part file before the mirror
    // attempt starts.
    expect(installer.preparedBuilds, [2, 2]);
    expect(installer.partExistedAtPrepare, [false, false]);
    final saved = File(installer.installedPaths.single);
    expect(saved.readAsBytesSync(), apkBytes);
    expect(File('${saved.path}.part').existsSync(), isFalse);
    expect(installer.installedFiles, ['OmniCinema-android-universal.apk']);
  });

  test('downloadAndInstall rejects truncated streams, deletes .part and reports size mismatch', () async {
    final short = Uint8List.fromList(apkBytes.sublist(0, apkBytes.length - 4));
    final client = MockClient.streaming((request, bodyStream) async {
      return http.StreamedResponse(
        Stream.value(short),
        200,
        contentLength: short.length,
      );
    });
    final installer = FakeInstaller();
    addTearDown(installer.dispose);
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      mirrorTemplates: const [],
      installer: installer,
      platformKey: 'android',
    );
    final manifest = UpdateManifest.fromJson(
      jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
    );

    await expectLater(
      service.downloadAndInstall(manifest),
      throwsA(
        isA<UpdateException>().having(
          (error) => error.message,
          'message',
          allOf(contains('Не удалось скачать обновление'), contains('размер')),
        ),
      ),
    );
    expect(installer.installedFiles, isEmpty);
    expect(installer.installedPaths, isEmpty);
    expect(installer.workDirEntries, isEmpty);
  });

  test('downloadAndInstall treats a stalled chunk stream as timeout and switches to the mirror', () async {
    final stall = StreamController<List<int>>();
    addTearDown(stall.close);
    final client = MockClient.streaming((request, bodyStream) async {
      if (request.url.host == 'github.com') {
        stall.add(apkBytes.sublist(0, 8));
        return http.StreamedResponse(
          stall.stream,
          200,
          contentLength: apkBytes.length,
        );
      }
      return http.StreamedResponse(
        Stream.value(apkBytes),
        200,
        contentLength: apkBytes.length,
      );
    });
    final installer = FakeInstaller();
    addTearDown(installer.dispose);
    final service = UpdateService(
      client: client,
      currentVersion: current,
      requireSignature: false,
      manifestUrls: const ['https://a.example/update.json'],
      mirrorTemplates: const [],
      installer: installer,
      platformKey: 'android',
      streamIdleTimeout: const Duration(milliseconds: 100),
    );
    final manifest = UpdateManifest.fromJson(
      jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
    );

    final outcome = await service.downloadAndInstall(manifest);

    expect(outcome.usedMirror, isTrue);
    expect(
      outcome.sourceUrl,
      'https://mirror.example/OmniCinema-android-universal.apk',
    );
    expect(installer.partExistedAtPrepare, [false, false]);
    final saved = File(installer.installedPaths.single);
    expect(saved.readAsBytesSync(), apkBytes);
    expect(File('${saved.path}.part').existsSync(), isFalse);
  });

  test(
    'downloadAndInstall rejects corrupted mirrors and reports checksum errors',
    () async {
      final client = MockClient((request) async {
        if (request.url.host == 'mirror.example') {
          return http.Response.bytes(List<int>.filled(apkBytes.length, 0), 200);
        }
        return http.Response('down', 503);
      });
      final installer = FakeInstaller();
      addTearDown(installer.dispose);
      final service = UpdateService(
        client: client,
        currentVersion: current,
        requireSignature: false,
        mirrorTemplates: const ['https://gh-proxy.example/{url}'],
        installer: installer,
        platformKey: 'android',
      );
      final manifest = UpdateManifest.fromJson(
        jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
      );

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
      expect(installer.installedFiles, isEmpty);
      expect(installer.installedPaths, isEmpty);
      expect(installer.workDirEntries, isEmpty);
    },
  );

  test(
    'downloadAndInstall on web opens the link without downloading a file',
    () async {
      final manifestMap =
          jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>;
      (manifestMap['assets'] as Map<String, dynamic>)['web'] = {
        'file_name': 'OmniCinema-web-pwa.zip',
        'size': apkBytes.length,
        'sha256': sha256.convert(apkBytes).toString(),
        'url': 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-web-pwa.zip',
        'mirrors': <String>[],
      };
      final manifest = UpdateManifest.fromJson(manifestMap);
      final installer = FakeInstaller(downloadToFile: false);
      final service = UpdateService(
        client: MockClient((request) async {
          fail('HTTP-клиент не должен использоваться для web-загрузки');
        }),
        currentVersion: current,
        requireSignature: false,
        manifestUrls: const ['https://a.example/update.json'],
        installer: installer,
        platformKey: 'web',
      );

      final outcome = await service.downloadAndInstall(manifest);

      expect(outcome.install.openedLink, isTrue);
      expect(outcome.install.installed, isTrue);
      expect(outcome.usedMirror, isFalse);
      expect(
        outcome.sourceUrl,
        'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-web-pwa.zip',
      );
      expect(installer.linkedAssets.single.fileName, 'OmniCinema-web-pwa.zip');
      expect(installer.installedFiles, isEmpty);
      expect(installer.preparedBuilds, isEmpty);
    },
  );

  test('downloadAndInstall fails when the platform asset is missing', () async {
    final service = UpdateService(
      client: MockClient((request) async => http.Response('{}', 200)),
      currentVersion: current,
      requireSignature: false,
      installer: FakeInstaller(),
      platformKey: 'linux',
    );
    final manifest = UpdateManifest.fromJson(
      jsonDecode(manifestJson(apkBytes: apkBytes)) as Map<String, dynamic>,
    );
    await expectLater(
      service.downloadAndInstall(manifest),
      throwsA(
        isA<UpdateException>().having(
          (error) => error.message,
          'message',
          contains('нет сборки'),
        ),
      ),
    );
  });

  test('UpdateAsset builds candidate URLs from primary, manifest mirrors and templates', () {
    final asset = UpdateAsset.fromJson({
      'file_name': 'a.apk',
      'size': 10,
      'sha256': 'aa',
      'url': 'https://github.com/x/y/releases/download/auto-latest/a.apk',
      'mirrors': ['https://m1.example/a.apk'],
    });
    final candidates = asset.candidateUrls(const [
      'https://m2.example/{url}',
      'https://m1.example/a.apk',
    ]);
    expect(candidates, [
      'https://github.com/x/y/releases/download/auto-latest/a.apk',
      'https://m1.example/a.apk',
      'https://m2.example/https://github.com/x/y/releases/download/auto-latest/a.apk',
    ]);
  });

  group('manifest signature and channels', () {
    final testSeed = base64Decode(
      '803EjVC+MMzSITciSjtGsfgjHCxLJ9u8E6XMhRNXW9M=',
    );
    final testPublic = base64Decode(
      'VNVDt1tl07GigRTrrzZxxwE6xt0+11zs+b7VLEuUhZQ=',
    );
    const testKeyId = 'test-key';
    final testKeyPair = SimpleKeyPairData(
      testSeed,
      publicKey: SimplePublicKey(testPublic, type: KeyPairType.ed25519),
      type: KeyPairType.ed25519,
    );
    final keys = {testKeyId: base64Encode(testPublic)};

    Future<String> signedManifestJson({
      String version = '0.2.0',
      int build = 2,
      String channel = 'beta',
      String keyId = testKeyId,
      String? tamperNotes,
      Map<String, dynamic>? extra,
    }) async {
      final payload = jsonDecode(
        manifestJson(
          version: version,
          build: build,
          apkBytes: apkBytes,
          sha256Override: null,
        ),
      ) as Map<String, dynamic>;
      payload['channel'] = channel;
      if (extra != null) payload.addAll(extra);
      final payloadJson = canonicalJson(payload);
      final signature = await Ed25519().sign(
        utf8.encode(payloadJson),
        keyPair: testKeyPair,
      );
      final signed = Map<String, dynamic>.from(payload)
        ..['signature'] = {
          'algorithm': 'ed25519',
          'key_id': keyId,
          'value': base64Encode(signature.bytes),
        };
      if (tamperNotes != null) signed['notes'] = tamperNotes;
      return jsonEncode(signed);
    }

    test(
      'canonicalJson matches Node canonical vector (sorted keys, UTF-8)',
      () {
        final vector = {
          'format': 1,
          'version': '0.2.0',
          'build': 2,
          'channel': 'beta',
          'release_tag': 'auto-latest',
          'released_at': '2026-12-28T00:00:00Z',
          'notes': 'Тест «подпись»',
          'assets': {
            'android': {
              'file_name': 'a.apk',
              'size': 3,
              'sha256': 'abc',
              'url': 'https://example/a.apk',
              'mirrors': <String>[],
            },
          },
        };
        expect(
          canonicalJson(vector),
          '{"assets":{"android":{"file_name":"a.apk","mirrors":[],"sha256":"abc","size":3,"url":"https://example/a.apk"}},"build":2,"channel":"beta","format":1,"notes":"Тест «подпись»","release_tag":"auto-latest","released_at":"2026-12-28T00:00:00Z","version":"0.2.0"}',
        );
      },
    );

    test('UpdateService verifies Ed25519 signatures and rejects tampered/unsigned manifests', () async {
      final good = await signedManifestJson();
      final client = MockClient(
        (request) async => http.Response(
          good,
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      );
      final service = UpdateService(
        client: client,
        currentVersion: current,
        manifestUrls: const ['https://a.example/update.json'],
        installer: FakeInstaller(),
        platformKey: 'android',
        verificationKeys: keys,
        requireSignature: true,
      );
      final ok = await service.checkForUpdates();
      expect(ok.ok, isTrue);
      expect(ok.manifest!.signature!.keyId, testKeyId);
      expect(ok.manifest!.channel, 'beta');
      expect(ok.manifest!.signingPayload, contains('"channel":"beta"'));

      // A signed manifest carrying build_number verifies because the field is
      // part of the canonical signing payload.
      final signedWithSeq = await signedManifestJson(
        build: 5066,
        extra: {'build_number': 66},
      );
      final seqService = UpdateService(
        client: MockClient(
          (request) async => http.Response(
            signedWithSeq,
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          ),
        ),
        currentVersion: current,
        manifestUrls: const ['https://a.example/update.json'],
        installer: FakeInstaller(),
        platformKey: 'android',
        verificationKeys: keys,
        requireSignature: true,
      );
      final seqResult = await seqService.checkForUpdates();
      expect(seqResult.ok, isTrue);
      expect(seqResult.manifest!.build, 5066);
      expect(seqResult.manifest!.buildNumber, 66);
      expect(seqResult.manifest!.displayBuild, 66);
      expect(seqResult.manifest!.signingPayload, contains('"build_number":66'));

      Future<UpdateCheckResult> checkWith(String body) {
        final svc = UpdateService(
          client: MockClient(
            (request) async => http.Response(
              body,
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            ),
          ),
          currentVersion: current,
          manifestUrls: const ['https://a.example/update.json'],
          installer: FakeInstaller(),
          platformKey: 'android',
          verificationKeys: keys,
          requireSignature: true,
        );
        return svc.checkForUpdates();
      }

      final tampered = await checkWith(
        await signedManifestJson(tamperNotes: 'Подменённые заметки'),
      );
      expect(tampered.ok, isFalse);
      expect(
        tampered.error,
        contains('подпись манифеста обновления недействительна'),
      );

      final unknownKey = await checkWith(
        await signedManifestJson(keyId: 'other'),
      );
      expect(unknownKey.ok, isFalse);
      expect(unknownKey.error, contains('неизвестный ключ подписи'));

      final unsignedResult = await checkWith(manifestJson(apkBytes: apkBytes));
      expect(unsignedResult.ok, isFalse);
      expect(unsignedResult.error, contains('не подписан'));

      // Legacy/unsigned path is allowed only when signature is not required.
      final legacy = UpdateService(
        client: MockClient(
          (request) async => http.Response(
            manifestJson(apkBytes: apkBytes),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          ),
        ),
        currentVersion: current,
        manifestUrls: const ['https://a.example/update.json'],
        installer: FakeInstaller(),
        platformKey: 'android',
        verificationKeys: keys,
        requireSignature: false,
      );
      expect((await legacy.checkForUpdates()).ok, isTrue);
    });

    test('UpdateService filters manifests by update channel', () async {
      final stableBody = await signedManifestJson(
        version: '0.2.0',
        build: 2,
        channel: 'stable',
      );
      final betaBody = await signedManifestJson(
        version: '0.3.0',
        build: 3,
        channel: 'beta',
      );
      final service = UpdateService(
        client: MockClient((request) async {
          if (request.url.host == 'stable.example') {
            return http.Response(
              stableBody,
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            );
          }
          return http.Response(
            betaBody,
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }),
        currentVersion: current,
        manifestUrls: const [
          'https://stable.example/update.json',
          'https://beta.example/update.json',
        ],
        installer: FakeInstaller(),
        platformKey: 'android',
        verificationKeys: keys,
        requireSignature: true,
      );
      final stable = await service.checkForUpdates(
        channel: UpdateChannel.stable,
      );
      expect(stable.ok, isTrue);
      expect(stable.manifest!.version, '0.2.0');
      expect(stable.manifest!.channel, 'stable');

      final beta = await service.checkForUpdates(channel: UpdateChannel.beta);
      expect(beta.ok, isTrue);
      expect(beta.manifest!.version, '0.3.0');

      // Stable channel with only beta manifests reports a clear message.
      final betaOnly = UpdateService(
        client: MockClient(
          (request) async => http.Response(
            betaBody,
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          ),
        ),
        currentVersion: current,
        manifestUrls: const ['https://beta.example/update.json'],
        installer: FakeInstaller(),
        platformKey: 'android',
        verificationKeys: keys,
        requireSignature: true,
      );
      final none = await betaOnly.checkForUpdates(
        channel: UpdateChannel.stable,
      );
      expect(none.ok, isFalse);
      expect(none.error, contains('канале «Стабильные релизы»'));
    });

    test(
      'UpdateController persists channel and checks the selected channel',
      () async {
        final store = MemoryUpdateChannelStore()..value = UpdateChannel.stable;
        final stableBody = await signedManifestJson(
          version: '0.2.0',
          build: 2,
          channel: 'stable',
        );
        final service = UpdateService(
          client: MockClient(
            (request) async => http.Response(
              stableBody,
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            ),
          ),
          currentVersion: current,
          manifestUrls: const ['https://a.example/update.json'],
          installer: FakeInstaller(),
          platformKey: 'android',
          verificationKeys: keys,
          requireSignature: true,
        );
        final controller = UpdateController(
          service: service,
          channelStore: store,
        );
        await controller.init();
        expect(controller.channel, UpdateChannel.stable);
        await controller.checkForUpdates();
        expect(controller.phase, UpdatePhase.available);
        expect(controller.manifest!.channel, 'stable');
        await controller.setChannel(UpdateChannel.beta);
        expect(controller.channel, UpdateChannel.beta);
        expect(store.value, UpdateChannel.beta);
        expect(controller.phase, UpdatePhase.idle);
        expect(controller.manifest, isNull);
        controller.dispose();
      },
    );
  });

  group('IoUpdateInstaller', () {
    final tempDirs = <Directory>[];

    Directory makeTempDir() {
      final dir = Directory.systemTemp.createTempSync(
        'omnicinema-installer-test-',
      );
      tempDirs.add(dir);
      return dir;
    }

    File makeApk() {
      final dir = makeTempDir();
      final file = File(
        '${dir.path}${Platform.pathSeparator}omnicinema-update.apk',
      );
      file.writeAsBytesSync([1, 2, 3, 4], flush: true);
      return file;
    }

    tearDown(() {
      for (final dir in tempDirs) {
        if (dir.existsSync()) dir.deleteSync(recursive: true);
      }
      tempDirs.clear();
    });

    const asset = UpdateAsset(
      fileName: 'OmniCinema-android-universal.apk',
      size: 4,
      sha256: '',
      url: 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-android-universal.apk',
      mirrors: [],
    );

    test('prepareTarget puts APK in cache root and ZIP in temp with build suffix', () async {
      final temp = makeTempDir();
      final downloads = makeTempDir();
      final android = IoUpdateInstaller(
        platformKey: 'android',
        temporaryDirectoryProvider: () async => temp,
        downloadsDirectoryProvider: () async => downloads,
      );
      expect(android.downloadToFile, isTrue);
      expect(
        await android.prepareTarget(asset, build: 5066),
        '${temp.path}${Platform.pathSeparator}omnicinema-update.apk',
      );

      final tv = IoUpdateInstaller(
        platformKey: 'android_tv',
        temporaryDirectoryProvider: () async => temp,
        downloadsDirectoryProvider: () async => downloads,
      );
      expect(
        await tv.prepareTarget(asset, build: 5066),
        '${temp.path}${Platform.pathSeparator}omnicinema-update.apk',
      );

      final windows = IoUpdateInstaller(
        platformKey: 'windows',
        temporaryDirectoryProvider: () async => temp,
        downloadsDirectoryProvider: () async => downloads,
      );
      expect(
        await windows.prepareTarget(asset, build: 5066),
        '${temp.path}${Platform.pathSeparator}omnicinema-update-5066.zip',
      );

      final linux = IoUpdateInstaller(
        platformKey: 'linux',
        temporaryDirectoryProvider: () async => temp,
        downloadsDirectoryProvider: () async => downloads,
      );
      expect(
        await linux.prepareTarget(asset, build: 5066),
        '${downloads.path}${Platform.pathSeparator}OmniCinema-android-universal.apk',
      );
    });

    test('Android success invokes native installApk channel', () async {
      final apk = makeApk();
      final calls = <MethodCall>[];
      _mockUpdater((call) async {
        calls.add(call);
        return true;
      });
      var launchCalls = 0;
      _mockUrlLauncher((call) async {
        launchCalls++;
        return true;
      });
      final installer = IoUpdateInstaller(platformKey: 'android');

      final result = await installer.installFile(asset, apk.path);

      expect(result.installed, isTrue);
      expect(result.openedLink, isFalse);
      expect(result.message, contains('системное окно установки APK'));
      expect(calls, hasLength(1));
      expect(calls.single.method, 'installApk');
      expect((calls.single.arguments as Map)['path'], apk.path);
      expect(launchCalls, 0);
    });

    for (final entry in const {
      'INSTALL_PERMISSION_REQUIRED': 'Разрешите установку обновлений',
      'NO_FILE': 'Файл обновления не найден',
      'INSTALL_FAILED': 'Не удалось запустить установщик',
    }.entries) {
      test(
        'Android ${entry.key} returns a Russian message without opening a browser',
        () async {
          final apk = makeApk();
          _mockUpdater((call) async {
            throw PlatformException(code: entry.key);
          });
          var launchCalls = 0;
          _mockUrlLauncher((call) async {
            launchCalls++;
            return true;
          });
          final installer = IoUpdateInstaller(platformKey: 'android');

          final result = await installer.installFile(asset, apk.path);

          expect(result.installed, isFalse);
          expect(result.openedLink, isFalse);
          expect(result.message, contains(entry.value));
          expect(launchCalls, 0);
        },
      );
    }

    test(
      'Android INSTALL_PERMISSION_REQUIRED forwards native message',
      () async {
        final apk = makeApk();
        _mockUpdater((call) async {
          throw PlatformException(
            code: 'INSTALL_PERMISSION_REQUIRED',
            message: 'Разрешите установку обновлений из OmniCinema в открывшихся настройках и повторите попытку.',
          );
        });
        var launchCalls = 0;
        _mockUrlLauncher((call) async {
          launchCalls++;
          return true;
        });
        final installer = IoUpdateInstaller(platformKey: 'android');

        final result = await installer.installFile(asset, apk.path);

        expect(result.installed, isFalse);
        expect(result.openedLink, isFalse);
        expect(result.message, contains('в открывшихся настройках'));
        expect(launchCalls, 0);
      },
    );

    test(
      'Android missing file returns a message without invoking the channel',
      () async {
        final dir = makeTempDir();
        var updaterCalls = 0;
        _mockUpdater((call) async {
          updaterCalls++;
          return true;
        });
        final installer = IoUpdateInstaller(platformKey: 'android');
        final result = await installer.installFile(
          asset,
          '${dir.path}${Platform.pathSeparator}missing.apk',
        );
        expect(result.installed, isFalse);
        expect(result.openedLink, isFalse);
        expect(result.message, contains('Файл обновления не найден'));
        expect(updaterCalls, 0);
      },
    );

    test('Android MissingPluginException falls back to installLink', () async {
      final apk = makeApk();
      final launched = <String>[];
      _mockUrlLauncher((call) async {
        if (call.method == 'launch') {
          launched.add((call.arguments as Map)['url'] as String);
          return true;
        }
        return false;
      });
      final installer = IoUpdateInstaller(platformKey: 'android');

      final result = await installer.installFile(asset, apk.path);

      expect(result.installed, isFalse);
      expect(result.openedLink, isTrue);
      expect(result.message, contains('Открыта ссылка на скачивание'));
      expect(launched, [asset.url]);
    });

    test(
      'Linux installFile opens the saved archive from the new file flow',
      () async {
        final dir = makeTempDir();
        final archive = File(
          '${dir.path}${Platform.pathSeparator}OmniCinema-linux-x64.tar.gz',
        )..writeAsBytesSync([1, 2, 3]);
        final launched = <String>[];
        _mockUrlLauncher((call) async {
          if (call.method == 'launch') {
            launched.add((call.arguments as Map)['url'] as String);
            return true;
          }
          return false;
        });
        final installer = IoUpdateInstaller(platformKey: 'linux');

        final result = await installer.installFile(asset, archive.path);

        expect(result.installed, isTrue);
        expect(result.message, contains('Обновление сохранено'));
        expect(result.message, contains('и открыто'));
        expect(launched, hasLength(1));
        expect(launched.single, startsWith('file://'));
      },
    );

    test('buildWindowsApplyScript waits for exit, unpacks zip and restarts omnicinema.exe', () {
      final script = buildWindowsApplyScript(
        zipPath:
            r"C:\Users\O'Brien\AppData\Local\Temp\omnicinema-update-5066.zip",
        installDir: r"C:\Apps\O'Brien\OmniCinema",
        logPath: r"C:\Users\O'Brien\AppData\Local\Temp\update.log",
      );
      expect(script, contains("Get-Process -Name 'omnicinema'"));
      expect(script, contains('WaitForExit(30000)'));
      expect(
        script,
        contains("Join-Path \$env:TEMP 'omnicinema-update-staging'"),
      );
      expect(
        script,
        contains(
          r"$zipPath = 'C:\Users\O''Brien\AppData\Local\Temp\omnicinema-update-5066.zip'",
        ),
      );
      expect(
        script,
        contains(
          r'Expand-Archive -LiteralPath $zipPath -DestinationPath $staging -Force',
        ),
      );
      expect(script, contains(r"'C:\Apps\O''Brien\OmniCinema'"));
      expect(
        script,
        contains(r"'C:\Users\O''Brien\AppData\Local\Temp\update.log'"),
      );
      expect(script, contains("Join-Path \$installDir 'omnicinema.exe'"));
      expect(
        script,
        contains(
          'Start-Process -FilePath \$exePath -WorkingDirectory \$installDir',
        ),
      );
      expect(
        script,
        contains(
          'Copy-Item -LiteralPath \$_.FullName -Destination \$destination -Force',
        ),
      );
      // Script only uses PowerShell; make sure no forbidden runtime leaked in.
      final forbiddenRuntime = String.fromCharCodes(const [
        112,
        121,
        116,
        104,
        111,
        110,
      ]);
      expect(script.toLowerCase(), isNot(contains(forbiddenRuntime)));
      expect(script.toLowerCase(), isNot(contains('omnimusic')));
      expect(script.toLowerCase(), isNot(contains('marker')));
      expect(script.toLowerCase(), isNot(contains('placeholder')));
    });

    test('Windows installFile writes a BOM script, starts it, schedules exit and reports restart', () async {
      final dir = makeTempDir();
      final zip = File(
        '${dir.path}${Platform.pathSeparator}omnicinema-update-5066.zip',
      )..writeAsBytesSync([0x50, 0x4b, 3, 4]);
      String? startedScript;
      var exitCalls = 0;
      final installer = IoUpdateInstaller(
        platformKey: 'windows',
        onExit: () async {
          exitCalls++;
        },
        startApplyScript: (scriptPath) async {
          startedScript = scriptPath;
        },
      );

      final result = await installer.installFile(asset, zip.path);

      expect(result.installed, isTrue);
      expect(result.openedLink, isFalse);
      expect(result.message, contains('перезапустится'));
      expect(
        startedScript,
        '${dir.path}${Platform.pathSeparator}apply-update.ps1',
      );
      final scriptFile = File(startedScript!);
      expect(scriptFile.existsSync(), isTrue);
      final bytes = scriptFile.readAsBytesSync();
      // UTF-8 BOM so Windows PowerShell 5.1 reads non-ASCII paths correctly.
      expect(bytes.sublist(0, 3), [0xEF, 0xBB, 0xBF]);
      final script = utf8.decode(bytes.sublist(3));
      expect(script, contains('WaitForExit'));
      expect(script, contains('Expand-Archive'));
      expect(script, contains("Get-Process -Name 'omnicinema'"));
      expect(script, contains("Join-Path \$installDir 'omnicinema.exe'"));
      expect(script, contains('omnicinema-update-5066.zip'));
      final installDir = File(Platform.resolvedExecutable).parent.path;
      expect(script, contains(installDir.replaceAll("'", "''")));
      final forbiddenRuntime = String.fromCharCodes(const [
        112,
        121,
        116,
        104,
        111,
        110,
      ]);
      expect(script.toLowerCase(), isNot(contains(forbiddenRuntime)));
      await Future<void>.delayed(Duration.zero);
      expect(exitCalls, 1);
    });

    test(
      'Windows installFile failure returns an error with the saved zip path',
      () async {
        final dir = makeTempDir();
        final zip = File(
          '${dir.path}${Platform.pathSeparator}omnicinema-update-5066.zip',
        )..writeAsBytesSync([0x50, 0x4b, 3, 4]);
        var exitCalls = 0;
        final installer = IoUpdateInstaller(
          platformKey: 'windows',
          onExit: () async {
            exitCalls++;
          },
          startApplyScript: (scriptPath) async {
            throw ProcessException('powershell.exe', const [], 'не найден', 2);
          },
        );

        final result = await installer.installFile(asset, zip.path);

        expect(result.installed, isFalse);
        expect(result.openedLink, isFalse);
        expect(result.message, contains('Не удалось запустить установщик'));
        expect(result.message, contains(zip.path));
        expect(result.message, contains('вручную'));
        await Future<void>.delayed(Duration.zero);
        expect(exitCalls, 0);
      },
    );

    test('web installer opens the link and never downloads files', () async {
      final installer = web_installer.WebUpdateInstaller();
      expect(installer.downloadToFile, isFalse);
      final launched = <String>[];
      _mockUrlLauncher((call) async {
        if (call.method == 'launch') {
          launched.add((call.arguments as Map)['url'] as String);
          return true;
        }
        return false;
      });

      final result = await installer.installLink(asset);

      expect(result.installed, isTrue);
      expect(result.openedLink, isTrue);
      expect(result.message, contains('Открыта страница загрузки'));
      expect(launched, [asset.url]);
      await expectLater(
        installer.prepareTarget(asset),
        throwsA(isA<UnsupportedError>()),
      );
      await expectLater(
        installer.installFile(asset, 'ignored'),
        throwsA(isA<UnsupportedError>()),
      );
    });
  });
}
