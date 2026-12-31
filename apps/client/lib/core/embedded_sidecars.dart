import 'dart:convert';

import 'package:path/path.dart' as p;

import 'embedded_hub.dart' show isLoopbackHubUrl;

/// Default loopback port of the bundled PocketBase sidecar.
const int pocketBaseDefaultPort = 8095;

/// Folder names inside the application support directory.
const String torrServerDataDirName = 'embedded_torrserver';
const String pocketBaseDataDirName = 'embedded_pocketbase';

/// Compile-time PocketBase URL (`--dart-define=OMNI_POCKETBASE_URL`).
/// Mirrors `AccountController.defaultBaseUrl`: empty means local sidecar.
const String configuredPocketBaseUrl = String.fromEnvironment(
  'OMNI_POCKETBASE_URL',
);

/// TorrServer is started only when the user did not configure an external one.
bool shouldStartTorrServerSidecar({String? externalUrl}) =>
    externalUrl == null || externalUrl.trim().isEmpty;

/// External `TORRSERVER_URL` from the parent environment, if non-empty.
String? externalTorrServerUrl(Map<String, String> environment) {
  final raw = environment['TORRSERVER_URL']?.trim() ?? '';
  return raw.isEmpty ? null : raw;
}

/// Local PocketBase sidecar is started only when the configured URL is empty
/// or points to loopback; a remote URL means the user runs their own server.
bool shouldStartPocketBaseSidecar({String? configuredUrl}) {
  final trimmed = configuredUrl?.trim() ?? '';
  return trimmed.isEmpty || isLoopbackHubUrl(trimmed);
}

/// Effective PocketBase URL configured for the app: runtime env override wins
/// over the compile-time `--dart-define`, empty means local default.
String? pocketBaseConfiguredUrl({
  required Map<String, String> environment,
  required String compileTimeUrl,
}) {
  for (final key in const ['OMNI_POCKETBASE_URL', 'POCKETBASE_URL']) {
    final raw = environment[key]?.trim() ?? '';
    if (raw.isNotEmpty) return raw;
  }
  final compile = compileTimeUrl.trim();
  return compile.isEmpty ? null : compile;
}

/// Executable names of the official TorrServer release assets.
List<String> torrServerBinaryNames(
  String platform, {
  String architecture = 'x64',
}) {
  final arm = architecture.toLowerCase() == 'arm64';
  switch (platform) {
    case 'windows':
      return const ['TorrServer-windows-amd64.exe', 'torrserver.exe'];
    case 'linux':
      return arm
          ? const ['TorrServer-linux-arm64', 'TorrServer-linux-amd64']
          : const ['TorrServer-linux-amd64', 'TorrServer-linux-arm64'];
    case 'macos':
      return arm
          ? const ['TorrServer-darwin-arm64', 'TorrServer-darwin-amd64']
          : const ['TorrServer-darwin-amd64', 'TorrServer-darwin-arm64'];
    default:
      return const [];
  }
}

/// Candidate paths: `OMNI_TORRSERVER_BIN` override first, then next to the
/// application executable and in its `hub/` subfolder.
List<String> torrServerBinaryCandidates({
  String? overridePath,
  required String executionDir,
  required String platform,
  String architecture = 'x64',
}) {
  final candidates = <String>[];
  final override = overridePath?.trim() ?? '';
  if (override.isNotEmpty) candidates.add(override);
  for (final dir in [executionDir, p.join(executionDir, 'hub')]) {
    for (final name in torrServerBinaryNames(
      platform,
      architecture: architecture,
    )) {
      candidates.add(p.join(dir, name));
    }
  }
  return candidates;
}

/// `serve --http=127.0.0.1:<port> --dir=<data> [--migrationsDir=<dir>]`.
List<String> pocketBaseArguments({
  required int port,
  required String dataDir,
  String? migrationsDir,
}) {
  final trimmedMigrations = migrationsDir?.trim() ?? '';
  return [
    'serve',
    '--http=127.0.0.1:$port',
    '--dir=$dataDir',
    if (trimmedMigrations.isNotEmpty) '--migrationsDir=$trimmedMigrations',
  ];
}

List<String> pocketBaseBinaryNames(String platform) =>
    platform == 'windows' ? const ['pocketbase.exe'] : const ['pocketbase'];

List<String> pocketBaseBinaryCandidates({
  String? overridePath,
  required String executionDir,
  required String platform,
}) {
  final candidates = <String>[];
  final override = overridePath?.trim() ?? '';
  if (override.isNotEmpty) candidates.add(override);
  for (final dir in [executionDir, p.join(executionDir, 'hub')]) {
    for (final name in pocketBaseBinaryNames(platform)) {
      candidates.add(p.join(dir, name));
    }
  }
  return candidates;
}

/// Arguments for the bundled TorrServer sidecar (RAM-only streaming).
List<String> torrServerArguments({required int port, required String dataDir}) {
  return ['--ip', '127.0.0.1', '--port', '$port', '--path', dataDir];
}

String loopbackUrl(int port) => 'http://127.0.0.1:$port';

/// Environment additions for the embedded Hub process.
Map<String, String> sidecarEnvironment({
  String? torrServerUrl,
  String? pocketBaseUrl,
}) {
  final torr = torrServerUrl?.trim() ?? '';
  final pocketBase = pocketBaseUrl?.trim() ?? '';
  return {
    if (torr.isNotEmpty) 'TORRSERVER_URL': torr,
    if (pocketBase.isNotEmpty) 'POCKETBASE_URL': pocketBase,
  };
}

/// PocketBase URL handed to the embedded Hub: an explicitly configured remote
/// server wins; when PocketBase runs locally (sidecar started or an existing
/// healthy server reused on 127.0.0.1:8095) its loopback URL is used; `null`
/// keeps the Hub default.
String? embeddedHubPocketBaseUrl({String? configuredUrl, String? sidecarUrl}) {
  final configured = configuredUrl?.trim() ?? '';
  if (configured.isNotEmpty && !isLoopbackHubUrl(configured)) {
    return configured;
  }
  final sidecar = sidecarUrl?.trim() ?? '';
  if (sidecar.isNotEmpty) return sidecar;
  return configured.isEmpty ? null : configured;
}

/// TorrServer `/settings` request body: `{"action":"get"}` or
/// `{"action":"set","sets":{...}}` (verified on MatriX.153).
Map<String, dynamic> torrServerSettingsRequest(
  String action, {
  Map<String, dynamic>? sets,
}) {
  return {'action': action, 'sets': ?sets};
}

/// Returns a copy of TorrServer settings JSON enforcing RAM-only streaming:
/// no disk cache and no LAN discovery (`EnableBonjour`/`EnableLPD` off).
///
/// TorrServer's `/settings` `set` action replaces the whole settings struct,
/// so callers must send the full object returned by `get` with these changes.
Map<String, dynamic> hardenTorrServerSettings(Map<String, dynamic> current) {
  final next = Map<String, dynamic>.of(current);
  next['EnableBonjour'] = false;
  next['EnableLPD'] = false;
  next['UseDisk'] = false;
  next['TorrentsSavePath'] = '';
  return next;
}

bool isHardenedTorrServerSettings(Map<String, dynamic> settings) {
  return settings['EnableBonjour'] == false &&
      settings['EnableLPD'] == false &&
      settings['UseDisk'] == false &&
      (settings['TorrentsSavePath'] ?? '').toString().isEmpty;
}

/// PID/port of one desktop sidecar process persisted for orphan cleanup.
class SidecarProcessInfo {
  const SidecarProcessInfo({this.pid, this.port});

  final int? pid;
  final int? port;

  bool get isEmpty =>
      (pid == null || pid! <= 0) && (port == null || port! <= 0);

  Map<String, dynamic> toJson() => {
    if (pid != null && pid! > 0) 'pid': pid,
    if (port != null && port! > 0) 'port': port,
  };

  static SidecarProcessInfo? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final parsedPid = _positiveSidecarInt(raw['pid']);
    final parsedPort = _positiveSidecarInt(raw['port']);
    if (parsedPid == null && parsedPort == null) return null;
    return SidecarProcessInfo(pid: parsedPid, port: parsedPort);
  }

  @override
  bool operator ==(Object other) =>
      other is SidecarProcessInfo && other.pid == pid && other.port == port;

  @override
  int get hashCode => Object.hash(pid, port);
}

/// State persisted to `embedded_hub/sidecars.json` so orphaned desktop
/// TorrServer/PocketBase processes from a crash can be stopped on next start.
class DesktopSidecarState {
  const DesktopSidecarState({this.torrServer, this.pocketBase});

  final SidecarProcessInfo? torrServer;
  final SidecarProcessInfo? pocketBase;

  bool get isEmpty =>
      (torrServer == null || torrServer!.isEmpty) &&
      (pocketBase == null || pocketBase!.isEmpty);

  Map<String, dynamic> toJson() => {
    if (torrServer != null && !torrServer!.isEmpty)
      'torrserver': torrServer!.toJson(),
    if (pocketBase != null && !pocketBase!.isEmpty)
      'pocketbase': pocketBase!.toJson(),
  };

  @override
  bool operator ==(Object other) =>
      other is DesktopSidecarState &&
      other.torrServer == torrServer &&
      other.pocketBase == pocketBase;

  @override
  int get hashCode => Object.hash(torrServer, pocketBase);
}

Map<String, dynamic> encodeDesktopSidecarState(DesktopSidecarState state) =>
    state.toJson();

DesktopSidecarState parseDesktopSidecarState(String? raw) {
  if (raw == null || raw.trim().isEmpty) return const DesktopSidecarState();
  try {
    final decoded = jsonDecode(raw);
    if (decoded is! Map) return const DesktopSidecarState();
    return DesktopSidecarState(
      torrServer: SidecarProcessInfo.fromJson(decoded['torrserver']),
      pocketBase: SidecarProcessInfo.fromJson(decoded['pocketbase']),
    );
  } catch (_) {
    return const DesktopSidecarState();
  }
}

int? _positiveSidecarInt(Object? raw) {
  int? value;
  if (raw is int) {
    value = raw;
  } else if (raw is num) {
    value = raw.toInt();
  } else if (raw is String) {
    value = int.tryParse(raw.trim());
  }
  if (value == null || value <= 0) return null;
  return value;
}

/// Whether a `GET /api/health` body belongs to PocketBase.
bool isPocketBaseHealthBody(String? body) {
  if (body == null || body.trim().isEmpty) return false;
  try {
    final decoded = jsonDecode(body);
    if (decoded is! Map) return false;
    final message = decoded['message']?.toString().toLowerCase() ?? '';
    return decoded['code'] == 200 && message.contains('healthy');
  } catch (_) {
    return false;
  }
}

/// Result of probing the preferred PocketBase port.
enum PocketBasePortProbe { free, existingServer, occupied }

PocketBasePortProbe classifyPocketBasePort({
  required bool bindSucceeded,
  int? healthStatus,
  String? healthBody,
}) {
  if (bindSucceeded) return PocketBasePortProbe.free;
  if (healthStatus == 200 && isPocketBaseHealthBody(healthBody)) {
    return PocketBasePortProbe.existingServer;
  }
  return PocketBasePortProbe.occupied;
}
