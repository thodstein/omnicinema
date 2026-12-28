import 'dart:convert';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:cryptography/cryptography.dart';
import 'package:omnicinema/features/updates/update_canonical.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';

class FakeInstaller implements UpdateInstaller {
  FakeInstaller({this.message = 'Установлено (тест)'});

  final String message;
  final List<String> installedFiles = [];
  final List<int> installedSizes = [];

  @override
  Future<InstallResult> install(UpdateAsset asset, Uint8List? bytes) async {
    installedFiles.add(asset.fileName);
    installedSizes.add(bytes?.length ?? 0);
    return InstallResult(installed: true, message: message);
  }
}

String manifestJson({
  String version = '0.2.0',
  int build = 2,
  required List<int> apkBytes,
  String? sha256Override,
  String releaseUrl = 'https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-android-universal.apk',
}) {
  final digest = sha256Override ?? sha256.convert(apkBytes).toString();
  return jsonEncode({
    'format': 1,
    'version': version,
    'build': build,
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

void main() {
  final apkBytes = Uint8List.fromList(List<int>.generate(64, (index) => index));
  final current = AppVersion.parse('0.1.0', build: 1);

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
    expect(requested, hasLength(2));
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
      expect(progress, isNotEmpty);
      expect(requested.first, startsWith('https://github.com/'));
      expect(
        requested,
        contains('https://mirror.example/OmniCinema-android-universal.apk'),
      );
    },
  );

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
            contains('Не удалось скачать обновление'),
          ),
        ),
      );
      expect(installer.installedFiles, isEmpty);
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
}
