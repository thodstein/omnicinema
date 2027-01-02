import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_signature.dart';

const String _installerName = 'OmniCinemaSetup-0.4.4.exe';
const String _zipName = 'OmniCinema-windows-x64.zip';
const String _version = '0.4.4';
const String _tag = 'build-5';

final List<int> _zipBytes = List<int>.generate(
  128,
  (index) => (index * 3) % 251,
);
final List<int> _installerBytes = List<int>.generate(
  384,
  (index) => (index * 5 + 1) % 253,
);

String _sha256(List<int> bytes) => sha256.convert(bytes).toString();

String _findRepoRoot() {
  var dir = Directory.current.absolute;
  while (true) {
    final candidate = File(
      '${dir.path}${Platform.pathSeparator}scripts'
      '${Platform.pathSeparator}generate_update_manifest.mjs',
    );
    if (candidate.existsSync()) return dir.path;
    final parent = dir.parent;
    if (parent.path == dir.path) {
      throw StateError(
        'Не найден scripts/generate_update_manifest.mjs от ${Directory.current.path}',
      );
    }
    dir = parent;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final repoRoot = _findRepoRoot();
  final scriptPath =
      '$repoRoot${Platform.pathSeparator}scripts${Platform.pathSeparator}generate_update_manifest.mjs';

  final tempDirs = <Directory>[];

  Directory makeDist() {
    final dir = Directory.systemTemp.createTempSync(
      'omnicinema-manifest-test-',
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

  void writeFile(Directory dist, String name, List<int> bytes) {
    File('${dist.path}${Platform.pathSeparator}$name').writeAsBytesSync(bytes);
  }

  Future<ProcessResult> runGenerator(
    Directory dist, {
    List<String> extraArgs = const [],
    Map<String, String>? environment,
  }) {
    return Process.run(
      'node',
      [
        scriptPath,
        '--dist',
        dist.path,
        '--version',
        _version,
        '--build',
        '6005',
        '--build-seq',
        '5',
        '--tag',
        _tag,
        '--repo',
        'thodstein/omnicinema',
        '--released-at',
        '2026-01-02T00:00:00Z',
        ...extraArgs,
      ],
      workingDirectory: repoRoot,
      environment: environment,
      stdoutEncoding: utf8,
      stderrEncoding: utf8,
    );
  }

  Future<({String pem, String publicKey})> generateEd25519Key() async {
    const script = r'''
const { generateKeyPairSync } = require("node:crypto");
const { publicKey, privateKey } = generateKeyPairSync("ed25519");
const pem = privateKey.export({ type: "pkcs8", format: "pem" });
const der = publicKey.export({ type: "spki", format: "der" });
console.log(JSON.stringify({ pem, publicKey: der.subarray(der.length - 32).toString("base64") }));
''';
    final result = await Process.run(
      'node',
      ['-e', script],
      stdoutEncoding: utf8,
      stderrEncoding: utf8,
    );
    expect(result.exitCode, 0, reason: '${result.stderr}');
    final decoded =
        jsonDecode((result.stdout as String).trim()) as Map<String, dynamic>;
    return (
      pem: decoded['pem'] as String,
      publicKey: decoded['publicKey'] as String,
    );
  }

  Map<String, dynamic> readManifest(Directory dist) {
    final file = File(
      '${dist.path}${Platform.pathSeparator}omnicinema_update.json',
    );
    expect(file.existsSync(), isTrue);
    return jsonDecode(file.readAsStringSync()) as Map<String, dynamic>;
  }

  test('manifest omits windows_installer when no setup exe is present and stays valid', () async {
    final dist = makeDist();
    writeFile(dist, _zipName, _zipBytes);

    final result = await runGenerator(
      dist,
      extraArgs: const ['--allow-unsigned'],
      environment: const {'UPDATE_SIGNING_PRIVATE_KEY': ''},
    );

    expect(result.exitCode, 0, reason: '${result.stderr}');
    final manifest = readManifest(dist);
    final assets = manifest['assets'] as Map<String, dynamic>;
    expect(assets.keys, contains('windows'));
    expect(assets.keys, isNot(contains('windows_installer')));
    final zip = assets['windows'] as Map<String, dynamic>;
    expect(zip['file_name'], _zipName);
    expect(zip['size'], _zipBytes.length);
    expect(zip['sha256'], _sha256(_zipBytes));
    expect(manifest['signature'], isNull);

    final sums = File('${dist.path}${Platform.pathSeparator}SHA256SUMS.txt')
        .readAsStringSync();
    expect(sums, contains('${_sha256(_zipBytes)}  $_zipName'));
    expect(sums, isNot(contains('OmniCinemaSetup-')));

    final parsed = UpdateManifest.fromJson(manifest);
    expect(parsed.windowsInstaller, isNull);
    expect(parsed.assetFor('windows')!.fileName, _zipName);
    expect(parsed.assetFor('windows')!.sha256, _sha256(_zipBytes));
  });

  test('manifest adds windows_installer with sha256/size/url/mirrors and keeps the windows zip', () async {
    final dist = makeDist();
    writeFile(dist, _zipName, _zipBytes);
    writeFile(dist, _installerName, _installerBytes);

    final result = await runGenerator(
      dist,
      extraArgs: const [
        '--allow-unsigned',
        '--mirrors',
        'https://mirror.example/{url},https://mirror2.example/{url}',
      ],
      environment: const {'UPDATE_SIGNING_PRIVATE_KEY': ''},
    );

    expect(result.exitCode, 0, reason: '${result.stderr}');
    final manifest = readManifest(dist);
    final assets = manifest['assets'] as Map<String, dynamic>;
    expect(assets.keys.toList()..sort(), ['windows', 'windows_installer']);

    final zip = assets['windows'] as Map<String, dynamic>;
    expect(zip['file_name'], _zipName);
    expect(zip['sha256'], _sha256(_zipBytes));
    expect(zip['size'], _zipBytes.length);

    final installer = assets['windows_installer'] as Map<String, dynamic>;
    final expectedUrl =
        'https://github.com/thodstein/omnicinema/releases/download/$_tag/$_installerName';
    expect(installer['file_name'], _installerName);
    expect(installer['size'], _installerBytes.length);
    expect(installer['sha256'], _sha256(_installerBytes));
    expect(installer['url'], expectedUrl);
    expect(installer['mirrors'], [
      'https://mirror.example/$expectedUrl',
      'https://mirror2.example/$expectedUrl',
    ]);

    final sums = File('${dist.path}${Platform.pathSeparator}SHA256SUMS.txt')
        .readAsStringSync();
    expect(sums, contains('${_sha256(_installerBytes)}  $_installerName'));
    expect(sums, contains('${_sha256(_zipBytes)}  $_zipName'));

    final parsed = UpdateManifest.fromJson(manifest);
    final parsedInstaller = parsed.windowsInstaller;
    expect(parsedInstaller, isNotNull);
    expect(parsedInstaller!.fileName, _installerName);
    expect(parsedInstaller.sha256, _sha256(_installerBytes));
    expect(parsedInstaller.size, _installerBytes.length);
    expect(parsedInstaller.mirrors, hasLength(2));
  });

  test('manifest prefers the setup exe matching the manifest version and ignores non-matching files', () async {
    final dist = makeDist();
    final olderBytes = List<int>.generate(64, (index) => index);
    writeFile(dist, _zipName, _zipBytes);
    writeFile(dist, 'OmniCinemaSetup-0.3.0.exe', olderBytes);
    writeFile(dist, _installerName, _installerBytes);
    writeFile(dist, 'OmniCinemaSetup-0.5.0.exe.tmp', olderBytes);
    writeFile(dist, 'OtherSetup-0.4.4.exe', olderBytes);

    final result = await runGenerator(
      dist,
      extraArgs: const ['--allow-unsigned'],
      environment: const {'UPDATE_SIGNING_PRIVATE_KEY': ''},
    );

    expect(result.exitCode, 0, reason: '${result.stderr}');
    final manifest = readManifest(dist);
    final assets = manifest['assets'] as Map<String, dynamic>;
    expect(assets.keys, isNot(contains('other')));
    final installer = assets['windows_installer'] as Map<String, dynamic>;
    expect(installer['file_name'], _installerName);
    expect(installer['sha256'], _sha256(_installerBytes));
    expect(installer['size'], _installerBytes.length);
  });

  test('signed manifest with windows_installer verifies with Ed25519 and rejects tampering', () async {
    final dist = makeDist();
    writeFile(dist, _zipName, _zipBytes);
    writeFile(dist, _installerName, _installerBytes);
    final key = await generateEd25519Key();

    final result = await runGenerator(
      dist,
      extraArgs: const ['--key-id', 'test-key'],
      environment: {'UPDATE_SIGNING_PRIVATE_KEY': key.pem},
    );

    expect(result.exitCode, 0, reason: '${result.stderr}');
    final decoded = readManifest(dist);
    final signature = decoded['signature'] as Map<String, dynamic>;
    expect(signature['algorithm'], 'ed25519');
    expect(signature['key_id'], 'test-key');
    expect(signature['value'], isA<String>());
    expect((signature['value'] as String).isNotEmpty, isTrue);

    final manifest = UpdateManifest.fromJson(decoded);
    expect(manifest.windowsInstaller, isNotNull);
    expect(manifest.windowsInstaller!.fileName, _installerName);
    expect(manifest.signingPayload, contains('"windows_installer"'));

    final verifier = UpdateSignatureVerifier(
      publicKeys: {'test-key': key.publicKey},
    );
    expect(
      await verifier.verify(manifest: manifest, requireSignature: true),
      isNull,
    );

    // Changing the installer checksum after signing must invalidate it.
    final tamperedMap = jsonDecode(jsonEncode(decoded)) as Map<String, dynamic>;
    final tamperedAssets = tamperedMap['assets'] as Map<String, dynamic>;
    final tamperedInstaller =
        tamperedAssets['windows_installer'] as Map<String, dynamic>;
    tamperedInstaller['sha256'] = '0' * 64;
    final tampered = UpdateManifest.fromJson(tamperedMap);
    expect(
      await verifier.verify(manifest: tampered, requireSignature: true),
      contains('подпись манифеста обновления недействительна'),
    );
  });

  test(
    'manifest script requires a signing key unless --allow-unsigned is passed',
    () async {
      final dist = makeDist();
      writeFile(dist, _zipName, _zipBytes);
      writeFile(dist, _installerName, _installerBytes);

      final result = await runGenerator(
        dist,
        environment: const {'UPDATE_SIGNING_PRIVATE_KEY': ''},
      );

      expect(result.exitCode, 3);
      expect(result.stderr, contains('нужен приватный ключ Ed25519'));
      expect(
        File('${dist.path}${Platform.pathSeparator}omnicinema_update.json')
            .existsSync(),
        isFalse,
      );
    },
  );
}
