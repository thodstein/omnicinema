import 'dart:async';
import 'dart:convert';

import 'vpn_analysis.dart';
import 'vpn_models.dart';
import 'vpn_platform.dart';

/// Result of an external command run by the desktop VPN layer.
class CommandResult {
  const CommandResult(this.exitCode, this.stdout, this.stderr);

  final int exitCode;
  final String stdout;
  final String stderr;

  bool get ok => exitCode == 0;
}

/// Handle of a spawned sidecar process.
abstract class VpnProcessHandle {
  int get pid;
  Future<int> get exitCode;
  Future<String> readStderr();
  void kill();
}

/// OS boundary used by [DesktopSingBoxVpnPlatform] (real IO in
/// `vpn_desktop_io.dart`, fakes in tests).
abstract class VpnProcessLauncher {
  Future<bool> isPidAlive(int pid);
  void killPid(int pid);
  Future<String?> findExecutable(String name);
  Future<CommandResult> run(String executable, List<String> args);
  Future<VpnProcessHandle> start(
    String executable,
    List<String> args, {
    String? workingDirectory,
  });
  Future<int> allocateFreePort();
}

/// Persists the running sidecar state (pid + proxy backup) so a crash or
/// abrupt exit can be recovered on the next launch.
abstract class DesktopVpnStateStore {
  Future<String?> read();
  Future<void> write(String value);
  Future<void> delete();

  /// Stores the generated sidecar config and returns its absolute path.
  Future<String> writeConfig(String id, String content);
  Future<void> deleteConfig(String path);
}

/// Snapshot of the previous system proxy configuration.
typedef SystemProxySnapshot = Map<String, dynamic>;

/// OS system proxy control (Windows WinINET registry / Linux GNOME gsettings).
abstract class SystemProxyController {
  /// Returns null when supported, otherwise a user-facing Russian reason.
  Future<String?> checkSupported();
  Future<SystemProxySnapshot> snapshot();
  Future<void> apply(String host, int port);
  Future<void> restore(SystemProxySnapshot snapshot);
}

/// Prepared sidecar configuration: sing-box JSON with a loopback proxy inbound.
class DesktopConfigResult {
  const DesktopConfigResult({required this.json, required this.port});

  final String json;
  final int port;
}

/// Rewrites a sing-box profile for the desktop sidecar:
/// * removes `tun`/non-loops inbound restrictions (unprivileged process);
/// * keeps an existing loopback mixed/http/socks inbound or adds
///   `mixed` on `127.0.0.1:<port>`;
/// * ensures `route.final` points to a proxy-like outbound.
class SingBoxDesktopConfig {
  SingBoxDesktopConfig._();

  static const int defaultPort = 20808;

  static DesktopConfigResult prepare(String rawJson, {required int port}) {
    final Object? decoded;
    try {
      decoded = jsonDecode(rawJson);
    } on FormatException {
      throw const FormatException('Конфигурация не является валидным JSON');
    }
    if (decoded is! Map<String, dynamic>) {
      throw const FormatException(
        'Корень конфигурации должен быть JSON-объектом',
      );
    }
    final outbounds = decoded['outbounds'];
    if (outbounds is! List || outbounds.isEmpty) {
      throw const FormatException(
        'В конфигурации нет непустого массива «outbounds»',
      );
    }
    final rawInbounds = decoded['inbounds'];
    final inbounds = <Map<String, dynamic>>[];
    if (rawInbounds is List) {
      for (final item in rawInbounds) {
        if (item is Map) {
          inbounds.add(Map<String, dynamic>.from(item));
        }
      }
    }
    int? existingPort;
    final cleaned = <Map<String, dynamic>>[];
    for (final inbound in inbounds) {
      final type = (inbound['type'] ?? '').toString().trim().toLowerCase();
      if (const {'tun', 'wireguard', 'redirect', 'tproxy'}.contains(type)) {
        continue;
      }
      final listen = (inbound['listen'] ?? '').toString().trim().toLowerCase();
      final inboundPort =
          (inbound['listen_port'] as num?)?.toInt() ??
          int.tryParse('${inbound['listen_port'] ?? ''}') ??
          0;
      final loopback =
          listen.isEmpty ||
          listen == '127.0.0.1' ||
          listen == 'localhost' ||
          listen == '::1';
      if (const {'mixed', 'http', 'socks'}.contains(type)) {
        if (loopback && inboundPort > 0 && existingPort == null) {
          existingPort = inboundPort;
          inbound['listen'] = '127.0.0.1';
          cleaned.add(inbound);
          continue;
        }
        // Drop extra public/non-loopback proxy listeners to avoid exposing
        // a proxy without authentication to the network.
        if (!loopback) continue;
      }
      cleaned.add(inbound);
    }
    final listenPort = existingPort ?? port;
    if (existingPort == null) {
      cleaned.add({
        'type': 'mixed',
        'tag': 'omni-mixed-in',
        'listen': '127.0.0.1',
        'listen_port': listenPort,
      });
    }
    decoded['inbounds'] = cleaned;

    final routeRaw = decoded['route'];
    final route = routeRaw is Map
        ? Map<String, dynamic>.from(routeRaw)
        : <String, dynamic>{};
    final hasFinal = (route['final'] ?? '').toString().trim().isNotEmpty;
    if (!hasFinal) {
      String? chosen;
      for (final outbound in outbounds) {
        if (outbound is! Map) continue;
        final tag = (outbound['tag'] ?? '').toString().trim();
        final type = (outbound['type'] ?? '').toString().trim().toLowerCase();
        if (tag.isEmpty) continue;
        if (const {'direct', 'block', 'dns'}.contains(type)) continue;
        if (tag.toLowerCase().contains('proxy') ||
            tag.toLowerCase().contains('vpn') ||
            tag.toLowerCase().contains('select') ||
            tag.toLowerCase().contains('auto')) {
          chosen = tag;
          break;
        }
        chosen ??= tag;
      }
      if (chosen == null) {
        for (final outbound in outbounds) {
          if (outbound is Map) {
            final tag = (outbound['tag'] ?? '').toString().trim();
            if (tag.isNotEmpty) {
              chosen = tag;
              break;
            }
          }
        }
      }
      if (chosen != null) route['final'] = chosen;
    }
    if (route.isNotEmpty) decoded['route'] = route;
    return DesktopConfigResult(json: jsonEncode(decoded), port: listenPort);
  }
}

/// Desktop VPN implementation: starts a `sing-box` sidecar with a loopback
/// mixed inbound and routes the OS through it via the system proxy.
///
/// * No admin rights / TUN required.
/// * State is persisted so a crash restarts cleanly (stale process killed,
///   proxy settings restored, temp config deleted).
/// * Any failure cleans up proxy/config/process (the saved system proxy
///   snapshot is restored on connect failure, sidecar crash, disconnect and
///   stale-state recovery), so OS proxy settings never point at a dead port.
/// * Kill-switch is honestly unsupported: blocking packets at the OS level
///   requires a network filter driver (Windows Filtering Platform callout /
///   Linux nftables + redirect) that is out of scope for the unprivileged
///   sidecar. [setKillSwitch] is a no-op returning `false`.
class DesktopSingBoxVpnPlatform
    implements
        VpnPlatform,
        VpnProxyProvider,
        VpnStateSource,
        VpnKillSwitchPlatform {
  DesktopSingBoxVpnPlatform({
    required this.launcher,
    required this.proxy,
    required this.stateStore,
    required this.platformName,
    this.binaryOverride = '',
    this.startupDelay = const Duration(milliseconds: 600),
  });

  final VpnProcessLauncher launcher;
  final SystemProxyController proxy;
  final DesktopVpnStateStore stateStore;

  /// `windows` or `linux`.
  final String platformName;
  final String binaryOverride;
  final Duration startupDelay;

  VpnCapabilities? _capabilities;
  VpnState _state = VpnState.unsupported;
  String? _lastError;
  VpnProcessHandle? _process;
  SystemProxySnapshot? _proxySnapshot;
  String? _configPath;
  String? _binaryPath;
  bool _recovered = false;
  int? _proxyPort;
  final StreamController<VpnState> _stateChanges =
      StreamController<VpnState>.broadcast();

  /// Broadcast state changes emitted on sidecar crash/recovery errors.
  @override
  Stream<VpnState> get stateChanges => _stateChanges.stream;

  void _emitStateChange() {
    if (!_stateChanges.isClosed) _stateChanges.add(_state);
  }

  /// Local mixed-inbound proxy URL while the sidecar is connected; `null`
  /// otherwise (never returns a stale port after disconnect/crash).
  @override
  String? get proxyUrl {
    final port = _proxyPort;
    if (_state != VpnState.connected || port == null || port <= 0) return null;
    return 'http://127.0.0.1:$port';
  }

  @override
  Future<VpnCapabilities> capabilities() async {
    await _recoverIfNeeded();
    final cached = _capabilities;
    if (cached != null) return cached;
    final binaryName = platformName == 'windows' ? 'sing-box.exe' : 'sing-box';
    String? binary = binaryOverride.trim().isEmpty
        ? null
        : binaryOverride.trim();
    binary ??= await launcher.findExecutable(binaryName);
    if (binary == null || binary.trim().isEmpty) {
      _capabilities = VpnCapabilities.unsupported(
        platform: platformName,
        engine: 'sing-box (sidecar)',
        reason:
            'Не найден $binaryName: установите sing-box, добавьте его в PATH '
            'или задайте переменную окружения OMNI_SINGBOX_BIN.',
      );
      _state = VpnState.unsupported;
      return _capabilities!;
    }
    final proxyUnsupported = await proxy.checkSupported();
    if (proxyUnsupported != null) {
      _capabilities = VpnCapabilities(
        supported: false,
        engineReady: false,
        platform: platformName,
        engine: 'sing-box (sidecar) + системный прокси',
        reason: proxyUnsupported,
      );
      _state = VpnState.unsupported;
      return _capabilities!;
    }
    _binaryPath = binary;
    var version = '';
    try {
      final result = await launcher.run(binary, ['version']);
      if (result.ok && result.stdout.trim().isNotEmpty) {
        version = result.stdout.trim().split('\n').first.trim();
        if (version.length > 120) version = version.substring(0, 120);
      }
    } catch (_) {}
    _capabilities = VpnCapabilities(
      supported: true,
      engineReady: true,
      platform: platformName,
      engine: 'sing-box (sidecar) + системный прокси',
      engineVersion: version,
      reason: '',
    );
    if (_state == VpnState.unsupported) _state = VpnState.disconnected;
    return _capabilities!;
  }

  @override
  Future<bool> prepare() async => true;

  // --- kill-switch (honest unsupported) ------------------------------------------------------
  //
  // Clearing the system proxy (see connect/_watchProcess/disconnect/
  // _recoverIfNeeded) makes applications fall back to a direct connection
  // rather than a dead proxy; a real fail-closed kill-switch would need an OS
  // packet filter driver and is therefore reported as unsupported instead of
  // pretending to block traffic.

  @override
  Future<bool> killSwitchSupported() async => false;

  @override
  Future<bool> getKillSwitch() async => false;

  @override
  Future<bool> setKillSwitch(bool enabled) async => false;

  @override
  Future<VpnState> status() async {
    await _recoverIfNeeded();
    return _state;
  }

  @override
  Future<String?> lastError() async => _lastError;

  @override
  Future<void> connect(VpnConfig config) async {
    await _recoverIfNeeded();
    final caps = await capabilities();
    if (!caps.supported || !caps.engineReady) {
      _lastError = caps.reason.isNotEmpty
          ? caps.reason
          : 'VPN-движок недоступен';
      _state = VpnState.error;
      throw VpnPlatformException(_lastError!);
    }
    if (_state == VpnState.connected || _process != null) {
      await disconnect();
    }
    final binary = _binaryPath;
    if (binary == null) {
      _lastError = 'Не найден sing-box';
      _state = VpnState.error;
      throw VpnPlatformException(_lastError!);
    }
    final port = await launcher.allocateFreePort();
    final DesktopConfigResult prepared;
    try {
      prepared = SingBoxDesktopConfig.prepare(config.rawJson, port: port);
    } on FormatException catch (error) {
      _lastError = 'Профиль не подходит для режима sidecar: ${error.message}';
      _state = VpnState.error;
      throw VpnPlatformException(_lastError!);
    }

    _state = VpnState.connecting;
    _lastError = null;
    _proxyPort = null;
    final id = 'vpn-${DateTime.now().microsecondsSinceEpoch}';
    String? configPath;
    VpnProcessHandle? process;
    SystemProxySnapshot? snapshot;
    var proxyApplied = false;
    try {
      configPath = await stateStore.writeConfig(id, prepared.json);
      snapshot = await proxy.snapshot();
      process = await launcher.start(binary, ['run', '-c', configPath]);
      // Catch immediate startup failures (bad config, missing permissions...).
      final earlyExit = await Future.any<Object?>([
        process.exitCode,
        Future<Object?>.delayed(startupDelay),
      ]);
      if (earlyExit is int) {
        final stderrText = await process.readStderr();
        throw VpnPlatformException(
          'sing-box завершился при запуске (код $earlyExit)'
          '${stderrText.trim().isEmpty ? '' : ': ${_tail(stderrText)}'}',
        );
      }
      proxyApplied = true;
      await proxy.apply('127.0.0.1', prepared.port);
      await stateStore.write(
        jsonEncode({
          'pid': process.pid,
          'proxy': snapshot,
          'configPath': configPath,
          'port': prepared.port,
          'startedAt': DateTime.now().toUtc().toIso8601String(),
        }),
      );
      _process = process;
      _proxySnapshot = snapshot;
      _configPath = configPath;
      _proxyPort = prepared.port;
      _state = VpnState.connected;
      _lastError = null;
      unawaited(_watchProcess(process));
    } catch (error) {
      _proxyPort = null;
      try {
        process?.kill();
      } catch (_) {}
      if (proxyApplied && snapshot != null) {
        try {
          await proxy.restore(snapshot);
        } catch (_) {}
      }
      if (configPath != null) {
        try {
          await stateStore.deleteConfig(configPath);
        } catch (_) {}
      }
      try {
        await stateStore.delete();
      } catch (_) {}
      _state = VpnState.error;
      _lastError = error is VpnPlatformException
          ? error.message
          : 'Не удалось запустить VPN: $error';
      _emitStateChange();
      if (error is VpnPlatformException) rethrow;
      throw VpnPlatformException(_lastError!);
    }
  }

  Future<void> _watchProcess(VpnProcessHandle process) async {
    final code = await process.exitCode;
    if (!identical(_process, process)) return;
    _process = null;
    _proxyPort = null;
    _state = VpnState.error;
    _lastError = 'sing-box неожиданно завершился (код $code)';
    final snapshot = _proxySnapshot;
    final configPath = _configPath;
    _proxySnapshot = null;
    _configPath = null;
    if (snapshot != null) {
      try {
        await proxy.restore(snapshot);
      } catch (_) {}
    }
    if (configPath != null) {
      try {
        await stateStore.deleteConfig(configPath);
      } catch (_) {}
    }
    try {
      await stateStore.delete();
    } catch (_) {}
    // Notify the controller after cleanup so listeners drop the dead proxy.
    _emitStateChange();
  }

  @override
  Future<void> disconnect() async {
    final process = _process;
    final snapshot = _proxySnapshot;
    final configPath = _configPath;
    _process = null;
    _proxySnapshot = null;
    _configPath = null;
    _proxyPort = null;
    if (process != null) {
      try {
        process.kill();
      } catch (_) {}
    }
    if (process != null || snapshot != null || configPath != null) {
      if (snapshot != null) {
        try {
          await proxy.restore(snapshot);
        } catch (error) {
          _lastError = 'Не удалось восстановить системный прокси: $error';
        }
      }
      if (configPath != null) {
        try {
          await stateStore.deleteConfig(configPath);
        } catch (_) {}
      }
      try {
        await stateStore.delete();
      } catch (_) {}
    }
    // Also clean a stale state left by a previous crash if any.
    await _recoverIfNeeded();
    _state = _lastError == null ? VpnState.disconnected : VpnState.error;
  }

  Future<void> _recoverIfNeeded() async {
    if (_recovered) return;
    _recovered = true;
    // Recovery never resumes a live sidecar: drop any stale proxy port.
    _proxyPort = null;
    final raw = await stateStore.read();
    if (raw == null || raw.trim().isEmpty) return;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) {
        await stateStore.delete();
        return;
      }
      final pid = (decoded['pid'] as num?)?.toInt();
      if (pid != null && pid > 0) {
        final alive = await launcher.isPidAlive(pid);
        if (alive) launcher.killPid(pid);
      }
      final proxyRaw = decoded['proxy'];
      if (proxyRaw is Map) {
        await proxy.restore(Map<String, dynamic>.from(proxyRaw));
      }
      final configPath = (decoded['configPath'] ?? '').toString();
      if (configPath.isNotEmpty) {
        await stateStore.deleteConfig(configPath);
      }
      await stateStore.delete();
      if (_state == VpnState.unsupported) {
        _state = VpnState.disconnected;
        _emitStateChange();
      }
    } catch (error) {
      _lastError =
          'Не удалось восстановить системный прокси после прошлого запуска: $error';
      _state = VpnState.error;
      _emitStateChange();
    }
  }

  static String _tail(String text) {
    final flattened = text.replaceAll(RegExp(r'\s+'), ' ').trim();
    if (flattened.length <= 300) return flattened;
    return '…${flattened.substring(flattened.length - 300)}';
  }
}

/// Helper used by tests/UI to describe the sidecar profile warnings.
List<String> analyzeDesktopConfig(String rawJson, String platformName) =>
    analyzeSingBoxConfig(rawJson, platform: platformName);
