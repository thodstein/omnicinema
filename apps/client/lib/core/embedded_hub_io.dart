import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/services.dart'
    show MethodChannel, PlatformException, rootBundle;
import 'package:http/http.dart' as http;
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'embedded_hub.dart';
import 'embedded_sidecars.dart';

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
    required this.support,
    required this.dir,
    required this.manifest,
    required this.cachePath,
    required this.localizationDir,
  });

  final Directory support;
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
    support: support,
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

  Process? _torrServerProcess;
  StreamSubscription<String>? _torrServerOutSub;
  StreamSubscription<String>? _torrServerErrSub;
  IOSink? _torrServerLogSink;
  int? _torrServerPort;
  bool _torrServerExited = false;

  Process? _pocketBaseProcess;
  StreamSubscription<String>? _pocketBaseOutSub;
  StreamSubscription<String>? _pocketBaseErrSub;
  IOSink? _pocketBaseLogSink;
  bool _pocketBaseExited = false;

  String? _lastError;
  Directory? _stateDir;

  @override
  String? get lastError => _lastError;

  Future<void> _deleteSidecarsState() async {
    try {
      final dir =
          _stateDir ??
          Directory(
            p.join(
              (await getApplicationSupportDirectory()).path,
              'embedded_hub',
            ),
          );
      final file = File(p.join(dir.path, 'sidecars.json'));
      if (await file.exists()) await file.delete();
    } catch (_) {
      // State cleanup is best-effort.
    }
  }

  Future<void> _writeSidecarsState({
    int? torrServerPid,
    int? torrServerPort,
    int? pocketBasePid,
    int? pocketBasePort,
  }) async {
    final dir = _stateDir;
    if (dir == null) return;
    final state = DesktopSidecarState(
      torrServer: (torrServerPid != null || torrServerPort != null)
          ? SidecarProcessInfo(pid: torrServerPid, port: torrServerPort)
          : null,
      pocketBase: (pocketBasePid != null || pocketBasePort != null)
          ? SidecarProcessInfo(pid: pocketBasePid, port: pocketBasePort)
          : null,
    );
    if (state.isEmpty) {
      await _deleteSidecarsState();
      return;
    }
    try {
      final file = File(p.join(dir.path, 'sidecars.json'));
      await file.writeAsString(
        jsonEncode(encodeDesktopSidecarState(state)),
        flush: true,
      );
    } catch (_) {
      // Persistence is best-effort; startup still works without it.
    }
  }

  Future<DesktopSidecarState?> _readStaleSidecarsState() async {
    if (_process != null ||
        _torrServerProcess != null ||
        _pocketBaseProcess != null) {
      return null;
    }
    try {
      final dir =
          _stateDir ??
          Directory(
            p.join(
              (await getApplicationSupportDirectory()).path,
              'embedded_hub',
            ),
          );
      final file = File(p.join(dir.path, 'sidecars.json'));
      if (!await file.exists()) return null;
      final state = parseDesktopSidecarState(await file.readAsString());
      return state.isEmpty ? null : state;
    } catch (_) {
      return null;
    }
  }

  Future<void> _cleanupStaleSidecars(DesktopSidecarState state) async {
    if (state.isEmpty) return;
    final torrServer = state.torrServer;
    if (torrServer != null && !torrServer.isEmpty) {
      final port = torrServer.port;
      if (port != null && port > 0) {
        final client = http.Client();
        try {
          await client
              .get(Uri.parse('${loopbackUrl(port)}/shutdown'))
              .timeout(const Duration(milliseconds: 500));
        } catch (_) {
          // Stale TorrServer may already be gone.
        } finally {
          client.close();
        }
      }
      final pid = torrServer.pid;
      if (pid != null && pid > 0) {
        try {
          Process.killPid(pid, ProcessSignal.sigterm);
        } catch (_) {}
      }
    }
    final pocketBasePid = state.pocketBase?.pid;
    if (pocketBasePid != null && pocketBasePid > 0) {
      try {
        Process.killPid(pocketBasePid, ProcessSignal.sigterm);
      } catch (_) {}
    }
    await _deleteSidecarsState();
  }

  String get _platformKey {
    if (Platform.isWindows) return 'windows';
    if (Platform.isLinux) return 'linux';
    return 'macos';
  }

  String get _architecture {
    final version = Platform.version.toLowerCase();
    if (version.contains('arm64') || version.contains('aarch64')) {
      return 'arm64';
    }
    return 'x64';
  }

  Directory get _executionDir => File(Platform.resolvedExecutable).parent;

  Future<File?> _firstExistingFile(List<String> paths) async {
    for (final path in paths) {
      final file = File(path);
      if (await file.exists()) return file;
    }
    return null;
  }

  Future<File?> _findBinary() async {
    final name = Platform.isWindows ? 'omnicinema-hub.exe' : 'omnicinema-hub';
    final candidates = <File>[];
    final override = Platform.environment['OMNI_EMBEDDED_HUB_BIN'];
    if (override != null && override.trim().isNotEmpty) {
      candidates.add(File(override.trim()));
    }
    final executionDir = _executionDir.path;
    candidates.add(File(p.join(executionDir, name)));
    candidates.add(File(p.join(executionDir, 'hub', name)));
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

  Future<void> _appendSidecarLog(Directory hubDir, String message) async {
    try {
      final file = File(p.join(hubDir.path, 'sidecar.log'));
      await file.writeAsString(
        '${DateTime.now().toIso8601String()} $message\n',
        mode: FileMode.append,
        flush: true,
      );
    } catch (_) {
      // Logging is best-effort: sidecar issues must never break startup.
    }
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

  Future<void> _closeTorrServerLog() async {
    await _torrServerOutSub?.cancel();
    await _torrServerErrSub?.cancel();
    _torrServerOutSub = null;
    _torrServerErrSub = null;
    final sink = _torrServerLogSink;
    _torrServerLogSink = null;
    if (sink != null) {
      try {
        await sink.flush();
        await sink.close();
      } catch (_) {}
    }
  }

  Future<void> _closePocketBaseLog() async {
    await _pocketBaseOutSub?.cancel();
    await _pocketBaseErrSub?.cancel();
    _pocketBaseOutSub = null;
    _pocketBaseErrSub = null;
    final sink = _pocketBaseLogSink;
    _pocketBaseLogSink = null;
    if (sink != null) {
      try {
        await sink.flush();
        await sink.close();
      } catch (_) {}
    }
  }

  Future<({Process process, int port})?> _startTorrServer({
    required Directory supportDir,
    required Directory hubDir,
  }) async {
    if (!shouldStartTorrServerSidecar(
      externalUrl: externalTorrServerUrl(Platform.environment),
    )) {
      await _appendSidecarLog(
        hubDir,
        'TorrServer: используется внешний TORRSERVER_URL из окружения',
      );
      return null;
    }
    final binary = await _firstExistingFile(
      torrServerBinaryCandidates(
        overridePath: Platform.environment['OMNI_TORRSERVER_BIN'],
        executionDir: _executionDir.path,
        platform: _platformKey,
        architecture: _architecture,
      ),
    );
    if (binary == null) {
      await _appendSidecarLog(
        hubDir,
        'TorrServer: бинарник не найден — торрент-стриминг будет недоступен',
      );
      return null;
    }
    final dataDir = Directory(p.join(supportDir.path, torrServerDataDirName));
    await dataDir.create(recursive: true);
    final tsPort = await _pickLoopbackPort();
    final logFile = File(p.join(hubDir.path, 'torrserver.log'));
    IOSink? sink;
    try {
      sink = logFile.openWrite(mode: FileMode.writeOnly);
      final process = await Process.start(
        binary.path,
        torrServerArguments(port: tsPort, dataDir: dataDir.path),
        workingDirectory: dataDir.path,
        includeParentEnvironment: true,
      );
      _torrServerProcess = process;
      _torrServerPort = tsPort;
      _torrServerExited = false;
      _torrServerLogSink = sink;
      _torrServerOutSub = process.stdout
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _torrServerLogSink?.write(chunk), onError: (_) {});
      _torrServerErrSub = process.stderr
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _torrServerLogSink?.write(chunk), onError: (_) {});
      unawaited(
        process.exitCode.then((code) {
          _torrServerExited = true;
          if (identical(_torrServerProcess, process)) {
            _torrServerProcess = null;
            _torrServerPort = null;
          }
        }),
      );
      await _appendSidecarLog(
        hubDir,
        'TorrServer: запущен ${binary.path} на 127.0.0.1:$tsPort',
      );
      unawaited(_awaitTorrServerReady(process, tsPort, hubDir));
      return (process: process, port: tsPort);
    } catch (error) {
      await _appendSidecarLog(
        hubDir,
        'TorrServer: не удалось запустить — $error',
      );
      if (sink != null) {
        try {
          await sink.close();
        } catch (_) {}
      }
      return null;
    }
  }

  Future<void> _awaitTorrServerReady(
    Process process,
    int port,
    Directory hubDir,
  ) async {
    final client = http.Client();
    final baseUrl = loopbackUrl(port);
    try {
      final deadline = DateTime.now().add(const Duration(seconds: 20));
      var ready = false;
      while (DateTime.now().isBefore(deadline)) {
        if (!identical(_torrServerProcess, process) || _torrServerExited) {
          return;
        }
        try {
          final response = await client
              .get(Uri.parse('$baseUrl/echo'))
              .timeout(const Duration(seconds: 1));
          if (response.statusCode == 200 && response.body.trim().isNotEmpty) {
            ready = true;
            break;
          }
        } catch (_) {
          // TorrServer is still starting.
        }
        await Future<void>.delayed(const Duration(milliseconds: 250));
      }
      if (!ready) {
        await _appendSidecarLog(
          hubDir,
          'TorrServer: не ответил на /echo за 20 с',
        );
        return;
      }
      if (!identical(_torrServerProcess, process) || _torrServerExited) {
        return;
      }
      await _hardenTorrServerSettings(client, baseUrl, hubDir, process);
    } finally {
      client.close();
    }
  }

  Future<void> _hardenTorrServerSettings(
    http.Client client,
    String baseUrl,
    Directory hubDir,
    Process process,
  ) async {
    const headers = {'Content-Type': 'application/json'};
    final settingsUri = Uri.parse('$baseUrl/settings');
    try {
      final getResponse = await client
          .post(
            settingsUri,
            headers: headers,
            body: jsonEncode(torrServerSettingsRequest('get')),
          )
          .timeout(const Duration(seconds: 3));
      if (getResponse.statusCode != 200) {
        await _appendSidecarLog(
          hubDir,
          'TorrServer: /settings get вернул HTTP ${getResponse.statusCode}',
        );
        return;
      }
      final decoded = jsonDecode(utf8.decode(getResponse.bodyBytes));
      if (decoded is! Map<String, dynamic>) {
        await _appendSidecarLog(
          hubDir,
          'TorrServer: /settings get вернул неожиданный ответ',
        );
        return;
      }
      if (isHardenedTorrServerSettings(decoded)) {
        await _appendSidecarLog(
          hubDir,
          'TorrServer: RAM-настройки уже применены',
        );
        return;
      }
      if (!identical(_torrServerProcess, process) || _torrServerExited) {
        return;
      }
      final hardened = hardenTorrServerSettings(decoded);
      final setResponse = await client
          .post(
            settingsUri,
            headers: headers,
            body: jsonEncode(torrServerSettingsRequest('set', sets: hardened)),
          )
          .timeout(const Duration(seconds: 15));
      if (setResponse.statusCode != 200) {
        await _appendSidecarLog(
          hubDir,
          'TorrServer: /settings set вернул HTTP ${setResponse.statusCode}',
        );
        return;
      }
      final verifyResponse = await client
          .post(
            settingsUri,
            headers: headers,
            body: jsonEncode(torrServerSettingsRequest('get')),
          )
          .timeout(const Duration(seconds: 3));
      if (verifyResponse.statusCode == 200) {
        final verified = jsonDecode(utf8.decode(verifyResponse.bodyBytes));
        if (verified is Map<String, dynamic> &&
            isHardenedTorrServerSettings(verified)) {
          await _appendSidecarLog(
            hubDir,
            'TorrServer: RAM-режим подтверждён (UseDisk=false, '
            'TorrentsSavePath="", Bonjour/LPD выключены)',
          );
          return;
        }
      }
      await _appendSidecarLog(
        hubDir,
        'TorrServer: настройки RAM-режима не подтверждены',
      );
    } catch (error) {
      await _appendSidecarLog(
        hubDir,
        'TorrServer: не удалось применить настройки — $error',
      );
    }
  }

  Future<PocketBasePortProbe> _probePocketBasePort(int port) async {
    var bindSucceeded = false;
    try {
      final socket = await ServerSocket.bind(
        InternetAddress.loopbackIPv4,
        port,
      );
      bindSucceeded = true;
      await socket.close();
    } catch (_) {
      bindSucceeded = false;
    }
    if (bindSucceeded) return classifyPocketBasePort(bindSucceeded: true);
    final client = http.Client();
    int? status;
    String? body;
    try {
      final response = await client
          .get(Uri.parse('${loopbackUrl(port)}/api/health'))
          .timeout(const Duration(milliseconds: 1500));
      status = response.statusCode;
      body = utf8.decode(response.bodyBytes);
    } catch (_) {
      // Port is occupied by a non-HTTP service.
    } finally {
      client.close();
    }
    return classifyPocketBasePort(
      bindSucceeded: false,
      healthStatus: status,
      healthBody: body,
    );
  }

  /// Starts (or reuses) the local PocketBase sidecar and returns its loopback
  /// URL for the Hub env (`null` when no local server is available).
  Future<String?> _startPocketBase({
    required Directory supportDir,
    required Directory hubDir,
    required Directory hubBinaryDir,
  }) async {
    final configured = pocketBaseConfiguredUrl(
      environment: Platform.environment,
      compileTimeUrl: configuredPocketBaseUrl,
    );
    if (!shouldStartPocketBaseSidecar(configuredUrl: configured)) {
      await _appendSidecarLog(
        hubDir,
        'PocketBase: используется внешний сервер $configured',
      );
      return null;
    }
    final binary = await _firstExistingFile(
      pocketBaseBinaryCandidates(
        overridePath: Platform.environment['OMNI_POCKETBASE_BIN'],
        executionDir: _executionDir.path,
        platform: _platformKey,
      ),
    );
    if (binary == null) {
      await _appendSidecarLog(
        hubDir,
        'PocketBase: бинарник не найден — аккаунты и синхронизация недоступны',
      );
      return null;
    }
    final probe = await _probePocketBasePort(pocketBaseDefaultPort);
    if (probe == PocketBasePortProbe.existingServer) {
      await _appendSidecarLog(
        hubDir,
        'PocketBase: переиспользуем уже запущенный сервер на '
        '127.0.0.1:$pocketBaseDefaultPort',
      );
      return loopbackUrl(pocketBaseDefaultPort);
    }
    if (probe == PocketBasePortProbe.occupied) {
      await _appendSidecarLog(
        hubDir,
        'PocketBase: порт $pocketBaseDefaultPort занят другим приложением — '
        'встроенный сервер не запущен',
      );
      return null;
    }
    final dataDir = Directory(p.join(supportDir.path, pocketBaseDataDirName));
    await dataDir.create(recursive: true);
    final migrationsDir = Directory(p.join(hubBinaryDir.path, 'pb_migrations'));
    final hasMigrations = await migrationsDir.exists();
    final logFile = File(p.join(hubDir.path, 'pocketbase.log'));
    IOSink? sink;
    try {
      sink = logFile.openWrite(mode: FileMode.writeOnly);
      final process = await Process.start(
        binary.path,
        pocketBaseArguments(
          port: pocketBaseDefaultPort,
          dataDir: dataDir.path,
          migrationsDir: hasMigrations ? migrationsDir.path : null,
        ),
        workingDirectory: dataDir.path,
        includeParentEnvironment: true,
      );
      _pocketBaseProcess = process;
      _pocketBaseExited = false;
      _pocketBaseLogSink = sink;
      _pocketBaseOutSub = process.stdout
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _pocketBaseLogSink?.write(chunk), onError: (_) {});
      _pocketBaseErrSub = process.stderr
          .transform(const SystemEncoding().decoder)
          .listen((chunk) => _pocketBaseLogSink?.write(chunk), onError: (_) {});
      unawaited(
        process.exitCode.then((code) {
          _pocketBaseExited = true;
          if (identical(_pocketBaseProcess, process)) {
            _pocketBaseProcess = null;
          }
        }),
      );
      await _appendSidecarLog(
        hubDir,
        'PocketBase: запущен ${binary.path} на 127.0.0.1:$pocketBaseDefaultPort '
        '${hasMigrations ? '(миграции: ${migrationsDir.path})' : '(без миграций)'}',
      );
      unawaited(_awaitPocketBaseReady(process, hubDir));
      return loopbackUrl(pocketBaseDefaultPort);
    } catch (error) {
      await _appendSidecarLog(
        hubDir,
        'PocketBase: не удалось запустить — $error',
      );
      if (sink != null) {
        try {
          await sink.close();
        } catch (_) {}
      }
      return null;
    }
  }

  Future<void> _awaitPocketBaseReady(Process process, Directory hubDir) async {
    final client = http.Client();
    final healthUri = Uri.parse(
      '${loopbackUrl(pocketBaseDefaultPort)}/api/health',
    );
    try {
      final deadline = DateTime.now().add(const Duration(seconds: 35));
      while (DateTime.now().isBefore(deadline)) {
        if (!identical(_pocketBaseProcess, process) || _pocketBaseExited) {
          return;
        }
        try {
          final response = await client
              .get(healthUri)
              .timeout(const Duration(seconds: 1));
          if (response.statusCode == 200) {
            await _appendSidecarLog(
              hubDir,
              'PocketBase: сервер готов (127.0.0.1:$pocketBaseDefaultPort)',
            );
            return;
          }
        } catch (_) {
          // PocketBase is still starting.
        }
        await Future<void>.delayed(const Duration(milliseconds: 300));
      }
      await _appendSidecarLog(
        hubDir,
        'PocketBase: не ответил на /api/health за 35 с',
      );
    } finally {
      client.close();
    }
  }

  @override
  Future<EmbeddedHubInfo?> start() async {
    final staleState = await _readStaleSidecarsState();
    await stop();
    if (staleState != null) {
      await _cleanupStaleSidecars(staleState);
    }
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
      _stateDir = paths.dir;
      final port = await _pickLoopbackPort();
      final token = _newLocalToken();
      final torrServer = await _startTorrServer(
        supportDir: paths.support,
        hubDir: paths.dir,
      );
      final torrServerUrl = torrServer == null
          ? null
          : loopbackUrl(torrServer.port);
      final pocketBaseSidecarUrl = await _startPocketBase(
        supportDir: paths.support,
        hubDir: paths.dir,
        hubBinaryDir: binary.parent,
      );
      final configuredPocketBase = pocketBaseConfiguredUrl(
        environment: Platform.environment,
        compileTimeUrl: configuredPocketBaseUrl,
      );
      final pocketBaseUrl = embeddedHubPocketBaseUrl(
        configuredUrl: configuredPocketBase,
        sidecarUrl: pocketBaseSidecarUrl,
      );
      await _writeSidecarsState(
        torrServerPid: torrServer?.process.pid,
        torrServerPort: torrServer?.port,
        pocketBasePid: _pocketBaseProcess?.pid,
        pocketBasePort: pocketBaseSidecarUrl == null
            ? null
            : pocketBaseDefaultPort,
      );
      final env = <String, String>{
        ...embeddedProviderEnvironment(),
        ...sidecarEnvironment(
          torrServerUrl: torrServerUrl,
          pocketBaseUrl: pocketBaseUrl,
        ),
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
        _lastError = 'Встроенный Hub не запустился (см. hub.log)';
        await stop();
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

  Future<void> _stopTorrServer() async {
    final process = _torrServerProcess;
    final port = _torrServerPort;
    _torrServerProcess = null;
    _torrServerPort = null;
    if (process != null) {
      if (port != null) {
        final client = http.Client();
        try {
          await client
              .get(Uri.parse('${loopbackUrl(port)}/shutdown'))
              .timeout(const Duration(seconds: 1));
        } catch (_) {
          // TorrServer may be already stopped or not responding.
        } finally {
          client.close();
        }
      }
      try {
        await process.exitCode.timeout(const Duration(seconds: 2));
      } catch (_) {
        process.kill();
        try {
          await process.exitCode.timeout(const Duration(seconds: 2));
        } catch (_) {
          process.kill(ProcessSignal.sigkill);
        }
      }
    }
    await _closeTorrServerLog();
  }

  Future<void> _stopPocketBase() async {
    final process = _pocketBaseProcess;
    _pocketBaseProcess = null;
    if (process != null) {
      try {
        process.kill();
        await process.exitCode.timeout(const Duration(seconds: 2));
      } catch (_) {
        process.kill(ProcessSignal.sigkill);
      }
    }
    await _closePocketBaseLog();
  }

  @override
  Future<void> stop() async {
    final process = _process;
    _process = null;
    if (process != null) {
      await _stopProcess(process);
    }
    await _closeLog();
    await _stopTorrServer();
    await _stopPocketBase();
    await _deleteSidecarsState();
  }
}
