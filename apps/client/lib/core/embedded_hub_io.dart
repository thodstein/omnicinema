import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/services.dart'
    show MethodChannel, PlatformException, rootBundle;
import 'package:http/http.dart' as http;
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'embedded_hub.dart';

const String _androidHubChannel = 'com.thodstein.omnicinema/embedded_hub';
const String _manifestAsset = 'assets/hub/sources.manifest.json';

EmbeddedHubLauncher createEmbeddedHubLauncher() {
  if (kIsWeb) {
    return _UnsupportedEmbeddedHub(
      'Встроенный Hub недоступен в веб-версии — укажите внешний Go Hub в настройках.',
    );
  }
  if (Platform.isAndroid) return _AndroidEmbeddedHub();
  if (Platform.isWindows || Platform.isLinux || Platform.isMacOS) {
    return _DesktopEmbeddedHub();
  }
  return _UnsupportedEmbeddedHub(
    'Встроенный Hub недоступен на этой платформе — укажите внешний Go Hub.',
  );
}

class _UnsupportedEmbeddedHub implements EmbeddedHubLauncher {
  _UnsupportedEmbeddedHub(this._reason);

  final String _reason;

  @override
  String? get lastError => _reason;

  @override
  Future<EmbeddedHubInfo?> start() async => null;

  @override
  Future<void> stop() async {}
}

class _HubPaths {
  const _HubPaths({
    required this.dir,
    required this.manifest,
    required this.cachePath,
    required this.localizationDir,
  });

  final Directory dir;
  final File manifest;
  final String cachePath;
  final String localizationDir;
}

Future<_HubPaths> _prepareHubPaths() async {
  final support = await getApplicationSupportDirectory();
  final dir = Directory(p.join(support.path, 'embedded_hub'));
  await dir.create(recursive: true);
  final manifest = File(p.join(dir.path, 'sources.manifest.json'));
  final manifestJson = await rootBundle.loadString(_manifestAsset);
  await manifest.writeAsString(manifestJson, flush: true);
  final localization = Directory(p.join(dir.path, 'localization'));
  await localization.create(recursive: true);
  return _HubPaths(
    dir: dir,
    manifest: manifest,
    cachePath: p.join(dir.path, 'cache.db'),
    localizationDir: localization.path,
  );
}

String _newLocalToken() {
  final random = Random.secure();
  final buffer = StringBuffer();
  for (var i = 0; i < 32; i++) {
    buffer.write(random.nextInt(256).toRadixString(16).padLeft(2, '0'));
  }
  return buffer.toString();
}

Future<bool> _waitForHubHealth(
  String baseUrl,
  String token, {
  required Future<bool> Function() alive,
  int attempts = 120,
}) async {
  final client = http.Client();
  try {
    for (var i = 0; i < attempts; i++) {
      if (!await alive()) return false;
      try {
        final response = await client
            .get(
              Uri.parse('$baseUrl/api/v1/health'),
              headers: {'Authorization': 'Bearer $token'},
            )
            .timeout(const Duration(seconds: 2));
        if (response.statusCode == 200) return true;
      } catch (_) {
        // Hub is still starting.
      }
      await Future<void>.delayed(const Duration(milliseconds: 250));
    }
    return false;
  } finally {
    client.close();
  }
}

class _AndroidEmbeddedHub implements EmbeddedHubLauncher {
  static const MethodChannel _channel = MethodChannel(_androidHubChannel);

  String? _lastError;

  @override
  String? get lastError => _lastError;

  @override
  Future<EmbeddedHubInfo?> start() async {
    try {
      await stop();
      final paths = await _prepareHubPaths();
      final token = _newLocalToken();
      final response = await _channel.invokeMapMethod<String, dynamic>(
        'start',
        {
          'token': token,
          'manifestPath': paths.manifest.path,
          'cachePath': paths.cachePath,
          'localizationDir': paths.localizationDir,
          'env': embeddedProviderEnvironment(),
        },
      );
      final port = response?['port'];
      if (port is! int || port <= 0) {
        throw StateError('встроенный Hub не вернул порт');
      }
      final baseUrl = 'http://127.0.0.1:$port';
      final healthy = await _waitForHubHealth(
        baseUrl,
        token,
        alive: () async {
          try {
            return await _channel.invokeMethod<bool>('status') ?? false;
          } catch (_) {
            return false;
          }
        },
      );
      if (!healthy) {
        await stop();
        _lastError = 'Встроенный Hub не запустился на этом устройстве';
        return null;
      }
      _lastError = null;
      return EmbeddedHubInfo(baseUrl: baseUrl, token: token);
    } on PlatformException catch (error) {
      _lastError = error.message ?? 'Не удалось запустить встроенный Hub';
      return null;
    } catch (error) {
      _lastError = 'Не удалось запустить встроенный Hub: $error';
      return null;
    }
  }

  @override
  Future<void> stop() async {
    try {
      await _channel.invokeMethod<void>('stop');
    } catch (_) {
      // Native bridge may be unavailable during shutdown/tests.
    }
  }
}

class _DesktopEmbeddedHub implements EmbeddedHubLauncher {
  Process? _process;
  StreamSubscription<String>? _stdoutSub;
  StreamSubscription<String>? _stderrSub;
  IOSink? _logSink;
  bool _exited = false;
  String? _lastError;

  @override
  String? get lastError => _lastError;

  Future<File?> _findBinary() async {
    final name = Platform.isWindows ? 'omnicinema-hub.exe' : 'omnicinema-hub';
    final candidates = <File>[];
    final override = Platform.environment['OMNI_EMBEDDED_HUB_BIN'];
    if (override != null && override.trim().isNotEmpty) {
      candidates.add(File(override.trim()));
    }
    final executionDir = File(Platform.resolvedExecutable).parent;
    candidates.add(File(p.join(executionDir.path, name)));
    candidates.add(File(p.join(executionDir.path, 'hub', name)));
    for (final candidate in candidates) {
      if (await candidate.exists()) return candidate;
    }
    return null;
  }

  Future<int> _pickLoopbackPort() async {
    final socket = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    final port = socket.port;
    await socket.close();
    return port;
  }

  Future<void> _closeLog() async {
    await _stdoutSub?.cancel();
    await _stderrSub?.cancel();
    _stdoutSub = null;
    _stderrSub = null;
    final sink = _logSink;
    _logSink = null;
    if (sink != null) {
      try {
        await sink.flush();
        await sink.close();
      } catch (_) {}
    }
  }

  @override
  Future<EmbeddedHubInfo?> start() async {
    await stop();
    _lastError = null;
    final binary = await _findBinary();
    if (binary == null) {
      _lastError = Platform.isWindows
          ? 'Рядом с приложением не найден встроенный движок omnicinema-hub.exe'
          : 'Рядом с приложением не найден встроенный движок omnicinema-hub';
      return null;
    }
    try {
      final paths = await _prepareHubPaths();
      final port = await _pickLoopbackPort();
      final token = _newLocalToken();
      final env = <String, String>{
        ...embeddedProviderEnvironment(),
        'HUB_PORT': '$port',
        'HUB_BIND_HOST': '127.0.0.1',
        'HUB_API_TOKEN': token,
        'MANIFEST_PATH': paths.manifest.path,
        'CACHE_DB_PATH': paths.cachePath,
        'LOCALIZATION_DIR': paths.localizationDir,
        'OMNICINEMA_EMBEDDED': '1',
      };
      final logFile = File(p.join(paths.dir.path, 'hub.log'));
      _logSink = logFile.openWrite(mode: FileMode.writeOnly);
      final process = await Process.start(
        binary.path,
        const <String>[],
        workingDirectory: paths.dir.path,
        environment: env,
        includeParentEnvironment: true,
      );
      _process = process;
      _exited = false;
      _stdoutSub = process.stdout
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _logSink?.write(chunk), onError: (_) {});
      _stderrSub = process.stderr
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _logSink?.write(chunk), onError: (_) {});
      unawaited(
        process.exitCode.then((code) {
          _exited = true;
          if (identical(_process, process)) {
            _process = null;
          }
        }),
      );
      final baseUrl = 'http://127.0.0.1:$port';
      final healthy = await _waitForHubHealth(
        baseUrl,
        token,
        alive: () async => identical(_process, process) && !_exited,
      );
      if (!healthy) {
        await _stopProcess(process);
        _lastError = 'Встроенный Hub не запустился (см. hub.log)';
        await _closeLog();
        return null;
      }
      return EmbeddedHubInfo(baseUrl: baseUrl, token: token);
    } catch (error) {
      await stop();
      _lastError = 'Не удалось запустить встроенный Hub: $error';
      return null;
    }
  }

  Future<void> _stopProcess(Process process) async {
    try {
      await process.stdin.close();
    } catch (_) {}
    try {
      await process.exitCode.timeout(const Duration(seconds: 3));
    } catch (_) {
      process.kill(ProcessSignal.sigterm);
      try {
        await process.exitCode.timeout(const Duration(seconds: 2));
      } catch (_) {
        process.kill(ProcessSignal.sigkill);
      }
    }
  }

  @override
  Future<void> stop() async {
    final process = _process;
    _process = null;
    if (process != null) {
      await _stopProcess(process);
    }
    await _closeLog();
  }
}
