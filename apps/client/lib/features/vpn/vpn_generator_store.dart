import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'vpn_singbox_generator.dart';
import 'vpn_warp.dart';

/// Storage of the generator draft. Contains WARP private keys and Worker
/// UUIDs, so the production implementation uses the OS secure storage only
/// (never SharedPreferences/Drift/logs).
abstract class VpnGeneratorStore {
  Future<String?> read();
  Future<void> write(String value);
  Future<void> delete();
}

class SecureVpnGeneratorStore implements VpnGeneratorStore {
  SecureVpnGeneratorStore({FlutterSecureStorage? storage})
    : _storage = storage ?? const FlutterSecureStorage();

  static const String storageKey = 'vpn.generator_profile';
  final FlutterSecureStorage _storage;

  @override
  Future<String?> read() => _storage.read(key: storageKey);

  @override
  Future<void> write(String value) =>
      _storage.write(key: storageKey, value: value);

  @override
  Future<void> delete() => _storage.delete(key: storageKey);
}

class MemoryVpnGeneratorStore implements VpnGeneratorStore {
  MemoryVpnGeneratorStore([this.value]);

  String? value;

  @override
  Future<String?> read() async => value;

  @override
  Future<void> write(String value) async {
    this.value = value;
  }

  @override
  Future<void> delete() async {
    value = null;
  }
}

/// Serializable draft of all generator inputs.
class VpnGeneratorDraft {
  const VpnGeneratorDraft({
    this.warp,
    this.preset = const AmneziaPreset(),
    this.workerDomain = '',
    this.workerServer = '',
    this.workerUuid = '',
    this.workerProxyIp = '',
    this.routingMode = VpnRouteMode.smart,
    this.awgEnabled = true,
    this.customProxyDomains = const [],
    this.customDirectDomains = const [],
    this.pacProxyHost = '127.0.0.1',
    this.pacProxyPort = 10808,
    this.pacFullTunnel = false,
    this.pacAiGeoLeakGuard = true,
    this.pacYoutubeProxyEnabled = true,
  });

  static const int schemaVersion = 1;

  final WarpConfig? warp;
  final AmneziaPreset preset;
  final String workerDomain;
  final String workerServer;
  final String workerUuid;
  final String workerProxyIp;
  final VpnRouteMode routingMode;
  final bool awgEnabled;
  final List<String> customProxyDomains;
  final List<String> customDirectDomains;
  final String pacProxyHost;
  final int pacProxyPort;
  final bool pacFullTunnel;
  final bool pacAiGeoLeakGuard;
  final bool pacYoutubeProxyEnabled;

  Map<String, Object?> toJson() => <String, Object?>{
    'version': schemaVersion,
    if (warp != null) 'warp': warp!.toJson(),
    'preset': preset.toJson(),
    'worker': <String, Object?>{
      'domain': workerDomain,
      'server': workerServer,
      'uuid': workerUuid,
      'proxy_ip': workerProxyIp,
    },
    'routing': <String, Object?>{
      'mode': routingMode.apiValue,
      'awg': awgEnabled,
      'custom_proxy_domains': customProxyDomains,
      'custom_direct_domains': customDirectDomains,
    },
    'pac': <String, Object?>{
      'proxy_host': pacProxyHost,
      'proxy_port': pacProxyPort,
      'full_tunnel_mode': pacFullTunnel,
      'ai_geo_leak_guard': pacAiGeoLeakGuard,
      'youtube_proxy_enabled': pacYoutubeProxyEnabled,
      'custom_proxy_domains': customProxyDomains,
    },
  };

  String encode() => jsonEncode(toJson());

  static VpnGeneratorDraft decode(String raw) {
    final Object? decoded;
    try {
      decoded = jsonDecode(raw);
    } catch (_) {
      throw const FormatException('Черновик генератора повреждён');
    }
    if (decoded is! Map<String, dynamic>) {
      throw const FormatException('Черновик генератора повреждён');
    }
    Map<String, dynamic> mapOf(Object? value) {
      if (value is Map) return Map<String, dynamic>.from(value);
      return const <String, dynamic>{};
    }

    List<String> stringListOf(Object? value) {
      if (value is! List) return const <String>[];
      return <String>[
        for (final item in value)
          if (item is String) item,
      ];
    }

    final warpRaw = decoded['warp'];
    final presetRaw = decoded['preset'];
    final worker = mapOf(decoded['worker']);
    final routing = mapOf(decoded['routing']);
    final pac = mapOf(decoded['pac']);
    final routingCustomProxy = stringListOf(routing['custom_proxy_domains']);
    final pacCustomProxy = stringListOf(pac['custom_proxy_domains']);
    return VpnGeneratorDraft(
      warp: warpRaw is Map
          ? WarpConfig.fromJson(Map<String, dynamic>.from(warpRaw))
          : null,
      preset: presetRaw is Map
          ? AmneziaPreset.fromJson(Map<String, dynamic>.from(presetRaw))
          : const AmneziaPreset(),
      workerDomain: (worker['domain'] ?? '').toString(),
      workerServer: (worker['server'] ?? '').toString(),
      workerUuid: (worker['uuid'] ?? '').toString(),
      workerProxyIp: (worker['proxy_ip'] ?? '').toString(),
      routingMode: VpnRouteMode.fromApiValue(
        (routing['mode'] ?? '').toString(),
      ),
      awgEnabled: routing['awg'] != false,
      customProxyDomains: routingCustomProxy.isNotEmpty
          ? routingCustomProxy
          : pacCustomProxy,
      customDirectDomains: stringListOf(routing['custom_direct_domains']),
      pacProxyHost: (pac['proxy_host'] ?? '127.0.0.1').toString(),
      pacProxyPort: (pac['proxy_port'] as num?)?.toInt() ?? 10808,
      pacFullTunnel: pac['full_tunnel_mode'] == true,
      pacAiGeoLeakGuard: pac['ai_geo_leak_guard'] != false,
      pacYoutubeProxyEnabled: pac['youtube_proxy_enabled'] != false,
    );
  }
}
