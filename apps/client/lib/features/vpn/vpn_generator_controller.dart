import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;

import 'vpn_controller.dart';
import 'vpn_generator_store.dart';
import 'vpn_pac_generator.dart';
import 'vpn_singbox_generator.dart';
import 'vpn_warp.dart';
import 'vpn_warp_probe.dart';
import 'vpn_worker.dart';

/// Controller of the VPN profile generator screen (WARP + Cloudflare Worker).
class VpnGeneratorController extends ChangeNotifier {
  VpnGeneratorController({
    VpnGeneratorStore? store,
    WarpRegistrar? registrar,
    http.Client? httpClient,
    WarpEndpointProber? endpointProber,
    Random? random,
    DateTime Function()? now,
    Future<void> Function(Duration duration)? sleep,
  }) : _store = store ?? SecureVpnGeneratorStore(),
       _httpClient = httpClient ?? http.Client(),
       _ownsHttpClient = httpClient == null,
       _random = random ?? Random.secure(),
       _endpointProber = endpointProber ?? createWarpEndpointProber() {
    _registrar =
        registrar ??
        CloudflareWarpRegistrar(
          httpClient: _httpClient,
          random: _random,
          now: now,
          sleep: sleep,
        );
  }

  final VpnGeneratorStore _store;
  final http.Client _httpClient;
  final bool _ownsHttpClient;
  final Random _random;
  final WarpEndpointProber _endpointProber;
  late final WarpRegistrar _registrar;
  bool _disposed = false;

  bool loading = false;
  bool initialized = false;
  String? initError;
  String? storageError;

  WarpConfig? warp;
  AmneziaPreset preset = const AmneziaPreset();

  String workerDomain = '';
  String workerServer = '';
  String workerUuid = '';
  String workerProxyIp = '';

  VpnRouteMode routingMode = VpnRouteMode.smart;
  bool awgEnabled = true;
  List<String> customProxyDomains = const [];
  List<String> customDirectDomains = const [];

  String pacProxyHost = '127.0.0.1';
  int pacProxyPort = 10808;
  bool pacFullTunnel = false;
  bool pacAiGeoLeakGuard = true;
  bool pacYoutubeProxyEnabled = true;

  bool warpBusy = false;
  String? warpError;
  String? warpMessage;

  bool probeBusy = false;
  WarpProbeResult? probeResult;

  bool workerCheckBusy = false;
  bool? workerCheckOk;
  String? workerCheckMessage;

  bool applyBusy = false;
  String? applyMessage;
  String? applyError;

  String? pacPreview;
  String? pacError;

  bool get hasWorkerInput =>
      workerDomain.trim().isNotEmpty ||
      workerServer.trim().isNotEmpty ||
      workerUuid.trim().isNotEmpty ||
      workerProxyIp.trim().isNotEmpty;

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  Future<void> init() async {
    if (loading) return;
    loading = true;
    initError = null;
    _notify();
    try {
      final raw = await _store.read();
      if (raw != null && raw.trim().isNotEmpty) {
        final draft = VpnGeneratorDraft.decode(raw);
        _applyDraft(draft);
      }
      initialized = true;
    } catch (_) {
      initialized = false;
      initError =
          'Не удалось загрузить черновик генератора из защищённого хранилища.';
    } finally {
      loading = false;
      _notify();
    }
  }

  /// Clears a damaged/unreadable draft and starts with empty inputs.
  Future<void> resetDraft() async {
    try {
      await _store.delete();
    } catch (_) {}
    _applyDraft(const VpnGeneratorDraft());
    initError = null;
    initialized = true;
    storageError = null;
    _notify();
  }

  void _applyDraft(VpnGeneratorDraft draft) {
    warp = draft.warp;
    preset = draft.preset;
    workerDomain = draft.workerDomain;
    workerServer = draft.workerServer;
    workerUuid = draft.workerUuid;
    workerProxyIp = draft.workerProxyIp;
    routingMode = draft.routingMode;
    awgEnabled = draft.awgEnabled;
    customProxyDomains = List<String>.unmodifiable(draft.customProxyDomains);
    customDirectDomains = List<String>.unmodifiable(draft.customDirectDomains);
    pacProxyHost = draft.pacProxyHost;
    pacProxyPort = draft.pacProxyPort;
    pacFullTunnel = draft.pacFullTunnel;
    pacAiGeoLeakGuard = draft.pacAiGeoLeakGuard;
    pacYoutubeProxyEnabled = draft.pacYoutubeProxyEnabled;
  }

  VpnGeneratorDraft _currentDraft() => VpnGeneratorDraft(
    warp: warp,
    preset: preset,
    workerDomain: workerDomain,
    workerServer: workerServer,
    workerUuid: workerUuid,
    workerProxyIp: workerProxyIp,
    routingMode: routingMode,
    awgEnabled: awgEnabled,
    customProxyDomains: customProxyDomains,
    customDirectDomains: customDirectDomains,
    pacProxyHost: pacProxyHost,
    pacProxyPort: pacProxyPort,
    pacFullTunnel: pacFullTunnel,
    pacAiGeoLeakGuard: pacAiGeoLeakGuard,
    pacYoutubeProxyEnabled: pacYoutubeProxyEnabled,
  );

  Future<void> _persistDraft() async {
    try {
      await _store.write(_currentDraft().encode());
      if (storageError != null) {
        storageError = null;
        _notify();
      }
    } catch (_) {
      if (storageError == null) {
        storageError = 'Не удалось сохранить черновик в защищённое хранилище.';
        _notify();
      }
    }
  }

  Future<void> registerWarp() async {
    if (warpBusy) return;
    warpBusy = true;
    warpError = null;
    warpMessage = null;
    _notify();
    try {
      final registration = await _registrar.register();
      final config = registration.toWarpConfig(preset: preset);
      warp = config;
      warpMessage =
          'WARP зарегистрирован: IPv4 ${config.ipv4Address}, endpoint ${config.server}:${config.serverPort}.';
      await _persistDraft();
    } on WarpRegistrationException catch (error) {
      warpError = error.message;
    } catch (_) {
      warpError = 'Не удалось зарегистрировать WARP. Проверьте подключение к сети и повторите.';
    } finally {
      warpBusy = false;
      _notify();
    }
  }

  Future<void> regeneratePreset() async {
    preset = AmneziaPreset.generate(random: _random);
    final current = warp;
    if (current != null) {
      warp = current.copyWith(preset: preset);
    }
    _notify();
    await _persistDraft();
  }

  Future<void> probeWarpEndpoint() async {
    if (probeBusy) return;
    probeBusy = true;
    probeResult = null;
    _notify();
    try {
      final host = warp?.server ?? warpDefaultEndpointHost;
      final port = warp?.serverPort ?? warpDefaultEndpointPort;
      probeResult = await _endpointProber.probe(host, port);
    } catch (_) {
      probeResult = const WarpProbeResult(
        ok: false,
        rttMs: -1,
        message: 'Не удалось проверить WARP endpoint.',
      );
    } finally {
      probeBusy = false;
      _notify();
    }
  }

  Future<void> updateWorker({
    String? domain,
    String? server,
    String? uuid,
    String? proxyIp,
  }) async {
    if (domain != null) workerDomain = domain.trim();
    if (server != null) workerServer = server.trim();
    if (uuid != null) workerUuid = uuid.trim();
    if (proxyIp != null) workerProxyIp = proxyIp.trim();
    _notify();
    await _persistDraft();
  }

  Future<void> updateRouting({
    VpnRouteMode? routingMode,
    bool? awgEnabled,
    List<String>? customProxyDomains,
    List<String>? customDirectDomains,
  }) async {
    if (routingMode != null) this.routingMode = routingMode;
    if (awgEnabled != null) this.awgEnabled = awgEnabled;
    if (customProxyDomains != null) {
      this.customProxyDomains = _normalizeTokens(customProxyDomains);
    }
    if (customDirectDomains != null) {
      this.customDirectDomains = _normalizeTokens(customDirectDomains);
    }
    _notify();
    await _persistDraft();
  }

  Future<void> updatePac({
    String? proxyHost,
    int? proxyPort,
    bool? fullTunnelMode,
    bool? aiGeoLeakGuard,
    bool? youtubeProxyEnabled,
  }) async {
    if (proxyHost != null) pacProxyHost = proxyHost.trim();
    if (proxyPort != null) pacProxyPort = proxyPort;
    if (fullTunnelMode != null) pacFullTunnel = fullTunnelMode;
    if (aiGeoLeakGuard != null) pacAiGeoLeakGuard = aiGeoLeakGuard;
    if (youtubeProxyEnabled != null) {
      pacYoutubeProxyEnabled = youtubeProxyEnabled;
    }
    _notify();
    await _persistDraft();
  }

  static List<String> _normalizeTokens(List<String> tokens) {
    final result = <String>[];
    final seen = <String>{};
    for (final token in tokens) {
      final normalized = token.trim().toLowerCase();
      if (normalized.isNotEmpty && seen.add(normalized)) {
        result.add(normalized);
      }
    }
    return List<String>.unmodifiable(result);
  }

  VpnGeneratorProfile buildProfile() {
    final worker = hasWorkerInput
        ? WorkerConfig(
            domain: workerDomain,
            server: workerServer,
            uuid: workerUuid,
            proxyIp: workerProxyIp,
          ).normalized()
        : null;
    return VpnGeneratorProfile(
      warp: warp,
      worker: worker,
      routingMode: routingMode,
      awg: awgEnabled,
      customProxyDomains: List<String>.from(customProxyDomains),
      customDirectDomains: List<String>.from(customDirectDomains),
    );
  }

  /// Generates the sing-box profile and stores it via [VpnController].
  Future<bool> generateAndApply(VpnController vpn) async {
    if (applyBusy) return false;
    applyBusy = true;
    applyMessage = null;
    applyError = null;
    _notify();
    try {
      final profile = buildProfile();
      final json = const VpnSingBoxGenerator().generate(profile);
      final applied = await vpn.saveConfigText(json, name: 'VPN-генератор');
      await _persistDraft();
      if (!applied) {
        applyError = vpn.message ?? 'Не удалось сохранить конфигурацию VPN.';
        return false;
      }
      applyMessage = vpn.capabilities.supported
          ? 'Профиль VPN сформирован и применён. Подключите VPN в настройках.'
          : 'Профиль VPN сохранён. Встроенный VPN на этой платформе недоступен — используйте PAC-скрипт или устройство с движком.';
      return true;
    } on FormatException catch (error) {
      applyError = error.message;
      return false;
    } catch (_) {
      applyError = 'Не удалось сформировать или применить профиль VPN. Повторите попытку.';
      return false;
    } finally {
      applyBusy = false;
      _notify();
    }
  }

  String buildPac() {
    final config = PacConfig(
      proxyHost: pacProxyHost,
      proxyPort: pacProxyPort,
      fullTunnelMode: pacFullTunnel,
      aiGeoLeakGuard: pacAiGeoLeakGuard,
      youtubeProxyEnabled: pacYoutubeProxyEnabled,
      customProxyDomains: List<String>.from(customProxyDomains),
    );
    return const PacGenerator().generate(config);
  }

  Future<void> refreshPac() async {
    try {
      pacPreview = buildPac();
      pacError = null;
    } on FormatException catch (error) {
      pacPreview = null;
      pacError = error.message;
    } catch (_) {
      pacPreview = null;
      pacError = 'Не удалось сформировать PAC-скрипт.';
    }
    _notify();
  }

  Future<bool> checkWorker() async {
    if (workerCheckBusy) return false;
    workerCheckBusy = true;
    workerCheckOk = null;
    workerCheckMessage = null;
    _notify();
    try {
      final domain = normalizeWorkerDomain(workerDomain);
      final uri = Uri(scheme: 'https', host: domain, path: '/');
      final response = await _httpClient
          .get(uri, headers: const {'Accept': 'text/plain'})
          .timeout(const Duration(seconds: 5));
      if (response.statusCode != 200) {
        workerCheckOk = false;
        workerCheckMessage = 'Worker ответил HTTP ${response.statusCode}.';
        return false;
      }
      final body = utf8.decode(response.bodyBytes, allowMalformed: true).trim();
      if (body != 'Service status: OK') {
        workerCheckOk = false;
        workerCheckMessage = 'Worker доступен, но не вернул «Service status: OK». Проверьте развёртывание VLESS Worker.';
        return false;
      }
      workerCheckOk = true;
      workerCheckMessage = 'Worker доступен и отвечает «Service status: OK».';
      return true;
    } on FormatException catch (error) {
      workerCheckOk = false;
      workerCheckMessage = error.message;
      return false;
    } on TimeoutException {
      workerCheckOk = false;
      workerCheckMessage = 'Worker не ответил за 5 секунд.';
      return false;
    } catch (_) {
      workerCheckOk = false;
      workerCheckMessage =
          'Не удалось подключиться к Worker. Проверьте домен и сеть.';
      return false;
    } finally {
      workerCheckBusy = false;
      _notify();
    }
  }

  @override
  void dispose() {
    _disposed = true;
    if (_ownsHttpClient) {
      _httpClient.close();
    }
    super.dispose();
  }
}
