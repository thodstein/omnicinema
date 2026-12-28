import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'vpn_desktop_core.dart';
import 'vpn_platform.dart';

class IoVpnProcess implements VpnProcessHandle {
  IoVpnProcess(this._process) {
    _process.stderr
        .transform(utf8.decoder)
        .listen(_stderr.write, onError: (_) {});
    _process.stdout.drain<void>();
  }

  final Process _process;
  final StringBuffer _stderr = StringBuffer();

  @override
  int get pid => _process.pid;

  @override
  Future<int> get exitCode => _process.exitCode;

  @override
  Future<String> readStderr() async => _stderr.toString();

  @override
  void kill() {
    try {
      _process.kill(ProcessSignal.sigterm);
    } catch (_) {}
  }
}

class IoVpnProcessLauncher implements VpnProcessLauncher {
  IoVpnProcessLauncher({Map<String, String>? environment})
    : _env = environment ?? Platform.environment;

  final Map<String, String> _env;

  @override
  Future<bool> isPidAlive(int pid) async {
    if (pid <= 0) return false;
    if (Platform.isLinux) {
      return Directory('/proc/$pid').exists();
    }
    if (Platform.isMacOS) {
      final result = await Process.run('ps', ['-p', '$pid']);
      return result.exitCode == 0;
    }
    try {
      final result = await Process.run('tasklist', [
        '/FI',
        'PID eq $pid',
        '/NH',
        '/FO',
        'CSV',
      ], runInShell: false).timeout(const Duration(seconds: 4));
      final output = '${result.stdout}';
      return result.exitCode == 0 && output.contains('"$pid"');
    } catch (_) {
      return false;
    }
  }

  @override
  void killPid(int pid) {
    if (pid <= 0) return;
    try {
      Process.killPid(pid, ProcessSignal.sigterm);
    } catch (_) {}
    if (Platform.isWindows) {
      unawaited(
        Process.run('taskkill', [
          '/PID',
          '$pid',
          '/T',
          '/F',
        ], runInShell: false).then<void>((_) {}, onError: (Object _) {}),
      );
    } else {
      Future<void>.delayed(const Duration(milliseconds: 400), () {
        try {
          Process.killPid(pid, ProcessSignal.sigkill);
        } catch (_) {}
      });
    }
  }

  @override
  Future<String?> findExecutable(String name) async {
    final override = (_env['OMNI_SINGBOX_BIN'] ?? '').trim();
    if (override.isNotEmpty) {
      return File(override).existsSync() ? override : null;
    }
    final resolvedDir = p.dirname(Platform.resolvedExecutable);
    final localCandidates = <String>[
      p.join(resolvedDir, name),
      p.join(resolvedDir, 'data', 'flutter_assets', name),
    ];
    for (final candidate in localCandidates) {
      if (File(candidate).existsSync()) return candidate;
    }
    try {
      final lookup = Platform.isWindows
          ? await Process.run('where', [name], runInShell: false)
          : await Process.run('which', [name], runInShell: false);
      if (lookup.exitCode == 0) {
        for (final line in '${lookup.stdout}'.split(RegExp(r'\r?\n'))) {
          final candidate = line.trim();
          if (candidate.isNotEmpty && File(candidate).existsSync()) {
            return candidate;
          }
        }
      }
    } catch (_) {}
    return null;
  }

  @override
  Future<CommandResult> run(String executable, List<String> args) async {
    try {
      final result = await Process.run(
        executable,
        args,
        runInShell: false,
        stdoutEncoding: utf8,
        stderrEncoding: utf8,
      ).timeout(const Duration(seconds: 6));
      return CommandResult(
        result.exitCode,
        '${result.stdout ?? ''}',
        '${result.stderr ?? ''}',
      );
    } catch (error) {
      return CommandResult(-1, '', '$error');
    }
  }

  @override
  Future<VpnProcessHandle> start(
    String executable,
    List<String> args, {
    String? workingDirectory,
  }) async {
    final process = await Process.start(
      executable,
      args,
      workingDirectory: workingDirectory,
      runInShell: false,
    );
    return IoVpnProcess(process);
  }

  @override
  Future<int> allocateFreePort() async {
    final socket = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    final port = socket.port;
    await socket.close();
    return port;
  }
}

class IoDesktopVpnStateStore implements DesktopVpnStateStore {
  IoDesktopVpnStateStore({Future<Directory> Function()? directoryProvider})
    : _directoryProvider = directoryProvider ?? getApplicationSupportDirectory;

  final Future<Directory> Function() _directoryProvider;

  Future<Directory> _dir() async {
    final base = await _directoryProvider();
    final dir = Directory(p.join(base.path, 'vpn'));
    if (!await dir.exists()) await dir.create(recursive: true);
    return dir;
  }

  Future<File> _stateFile() async {
    final dir = await _dir();
    return File(p.join(dir.path, 'state.json'));
  }

  @override
  Future<String?> read() async {
    final file = await _stateFile();
    if (!await file.exists()) return null;
    return file.readAsString();
  }

  @override
  Future<void> write(String value) async {
    final file = await _stateFile();
    await file.writeAsString(value, flush: true);
    if (!Platform.isWindows) {
      try {
        await Process.run('chmod', ['600', file.path]);
      } catch (_) {}
    }
  }

  @override
  Future<void> delete() async {
    final file = await _stateFile();
    if (await file.exists()) await file.delete();
  }

  @override
  Future<String> writeConfig(String id, String content) async {
    final dir = await _dir();
    final safeId = id.replaceAll(RegExp(r'[^A-Za-z0-9_-]'), '_');
    final file = File(p.join(dir.path, '$safeId.json'));
    await file.writeAsString(content, flush: true);
    if (!Platform.isWindows) {
      try {
        await Process.run('chmod', ['600', file.path]);
      } catch (_) {}
    }
    return file.path;
  }

  @override
  Future<void> deleteConfig(String path) async {
    final file = File(path);
    if (await file.exists()) await file.delete();
  }
}

class WindowsSystemProxyController implements SystemProxyController {
  static const String _regPath =
      r'HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings';
  static const List<String> _values = [
    'ProxyEnable',
    'ProxyServer',
    'ProxyOverride',
    'AutoConfigURL',
  ];

  Future<CommandResult> _reg(List<String> args) async {
    try {
      final result = await Process.run(
        'reg',
        args,
        runInShell: false,
        stdoutEncoding: utf8,
        stderrEncoding: utf8,
      ).timeout(const Duration(seconds: 6));
      return CommandResult(
        result.exitCode,
        '${result.stdout ?? ''}',
        '${result.stderr ?? ''}',
      );
    } catch (error) {
      return CommandResult(-1, '', '$error');
    }
  }

  Future<String?> _query(String name) async {
    final result = await _reg(['query', _regPath, '/v', name]);
    if (!result.ok) return null;
    for (final line in result.stdout.split(RegExp(r'\r?\n'))) {
      final match = RegExp(r'REG_\w+\s+(.*)$').firstMatch(line.trim());
      if (match != null) return match.group(1)?.trim();
    }
    return null;
  }

  Future<void> _setString(String name, String value) async {
    final result = await _reg([
      'add',
      _regPath,
      '/v',
      name,
      '/t',
      'REG_SZ',
      '/d',
      value,
      '/f',
    ]);
    if (!result.ok) {
      throw VpnPlatformException('Не удалось изменить системный прокси: $name');
    }
  }

  Future<void> _setDword(String name, int value) async {
    final result = await _reg([
      'add',
      _regPath,
      '/v',
      name,
      '/t',
      'REG_DWORD',
      '/d',
      '$value',
      '/f',
    ]);
    if (!result.ok) {
      throw VpnPlatformException('Не удалось изменить системный прокси: $name');
    }
  }

  Future<void> _delete(String name) async {
    await _reg(['delete', _regPath, '/v', name, '/f']);
  }

  @override
  Future<String?> checkSupported() async => null;

  @override
  Future<SystemProxySnapshot> snapshot() async {
    final map = <String, dynamic>{};
    for (final name in _values) {
      map[name] = await _query(name);
    }
    map['_supported'] = true;
    return map;
  }

  @override
  Future<void> apply(String host, int port) async {
    // PAC takes precedence over the manual proxy on Windows; remove it while
    // the sidecar is active and restore it from the snapshot on disconnect.
    await _delete('AutoConfigURL');
    final server = 'http=$host:$port;https=$host:$port;socks=$host:$port';
    await _setString('ProxyServer', server);
    await _setString('ProxyOverride', '<local>');
    await _setDword('ProxyEnable', 1);
    await _refreshWinInet();
  }

  @override
  Future<void> restore(SystemProxySnapshot snapshot) async {
    if (snapshot['_supported'] != true) return;
    for (final name in _values) {
      final value = snapshot[name];
      if (value == null) {
        await _delete(name);
      } else if (name == 'ProxyEnable') {
        final text = value.toString().toLowerCase();
        final enabled =
            text.contains('0x1') || text == '1' || text.endsWith(' 1');
        await _setDword(name, enabled ? 1 : 0);
      } else {
        await _setString(name, value.toString());
      }
    }
    await _refreshWinInet();
  }

  Future<void> _refreshWinInet() async {
    const script =
        "Add-Type -Namespace OmniWin -Name Inet -MemberDefinition "
        "'[DllImport(\"wininet.dll\", SetLastError = true)] public static extern bool InternetSetOption(IntPtr hInternet, int dwOption, IntPtr lpBuffer, int dwBufferLength);'; "
        '[OmniWin.Inet]::InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0) | Out-Null; '
        '[OmniWin.Inet]::InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0) | Out-Null';
    try {
      await Process.run('powershell', [
        '-NoProfile',
        '-NonInteractive',
        '-ExecutionPolicy',
        'Bypass',
        '-Command',
        script,
      ], runInShell: false).timeout(const Duration(seconds: 12));
    } catch (_) {
      // Registry changes still apply to newly started WinINET apps.
    }
  }
}

class LinuxGsettingsProxyController implements SystemProxyController {
  Future<CommandResult> _run(List<String> args) async {
    try {
      final result = await Process.run(
        'gsettings',
        args,
        runInShell: false,
        stdoutEncoding: utf8,
        stderrEncoding: utf8,
      ).timeout(const Duration(seconds: 6));
      return CommandResult(
        result.exitCode,
        '${result.stdout ?? ''}',
        '${result.stderr ?? ''}',
      );
    } catch (error) {
      return CommandResult(-1, '', '$error');
    }
  }

  Future<String?> _get(String schema, String key) async {
    final result = await _run(['get', schema, key]);
    if (!result.ok) return null;
    return result.stdout.trim();
  }

  Future<void> _set(String schema, String key, String value) async {
    final result = await _run(['set', schema, key, value]);
    if (!result.ok) {
      throw VpnPlatformException(
        'Не удалось изменить системный прокси Linux ($key): '
        '${result.stderr.trim()}',
      );
    }
  }

  @override
  Future<String?> checkSupported() async {
    final result = await _run(['get', 'org.gnome.system.proxy', 'mode']);
    if (!result.ok) {
      return 'Системный прокси Linux недоступен: не найден gsettings или схема '
          'org.gnome.system.proxy. Установите GNOME/совместимую среду или '
          'настройте прокси вручную на 127.0.0.1.';
    }
    return null;
  }

  @override
  Future<SystemProxySnapshot> snapshot() async {
    const entries = <String, List<String>>{
      'mode': ['org.gnome.system.proxy', 'mode'],
      'http_host': ['org.gnome.system.proxy.http', 'host'],
      'http_port': ['org.gnome.system.proxy.http', 'port'],
      'https_host': ['org.gnome.system.proxy.https', 'host'],
      'https_port': ['org.gnome.system.proxy.https', 'port'],
      'socks_host': ['org.gnome.system.proxy.socks', 'host'],
      'socks_port': ['org.gnome.system.proxy.socks', 'port'],
    };
    final map = <String, dynamic>{};
    for (final entry in entries.entries) {
      map[entry.key] = await _get(entry.value[0], entry.value[1]);
    }
    map['_supported'] = true;
    return map;
  }

  @override
  Future<void> apply(String host, int port) async {
    await _set('org.gnome.system.proxy', 'mode', 'manual');
    await _set('org.gnome.system.proxy.http', 'host', host);
    await _set('org.gnome.system.proxy.http', 'port', '$port');
    await _set('org.gnome.system.proxy.https', 'host', host);
    await _set('org.gnome.system.proxy.https', 'port', '$port');
    await _set('org.gnome.system.proxy.socks', 'host', host);
    await _set('org.gnome.system.proxy.socks', 'port', '$port');
  }

  @override
  Future<void> restore(SystemProxySnapshot snapshot) async {
    if (snapshot['_supported'] != true) return;
    const entries = <String, List<String>>{
      'mode': ['org.gnome.system.proxy', 'mode'],
      'http_host': ['org.gnome.system.proxy.http', 'host'],
      'http_port': ['org.gnome.system.proxy.http', 'port'],
      'https_host': ['org.gnome.system.proxy.https', 'host'],
      'https_port': ['org.gnome.system.proxy.https', 'port'],
      'socks_host': ['org.gnome.system.proxy.socks', 'host'],
      'socks_port': ['org.gnome.system.proxy.socks', 'port'],
    };
    for (final entry in entries.entries) {
      final raw = snapshot[entry.key];
      if (raw == null) continue;
      await _set(entry.value[0], entry.value[1], raw.toString());
    }
  }
}
