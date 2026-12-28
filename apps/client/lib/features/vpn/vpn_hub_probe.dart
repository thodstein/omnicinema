import 'dart:async';

import 'package:http/http.dart' as http;

import '../localization/localization_api.dart';
import '../localization/localization_models.dart';

/// Outcome of probing the configured Hub (M7.4: VPN до домашнего Hub).
class HubProbeResult {
  const HubProbeResult({
    required this.ok,
    required this.message,
    this.isLocalNetwork = false,
  });

  final bool ok;
  final String message;
  final bool isLocalNetwork;
}

typedef HubConnectivityProbe = Future<HubProbeResult> Function();

/// True for loopback/private LAN hostnames that can become unreachable when a
/// VPN routes all traffic through a remote tunnel without LAN split-tunnel.
bool isLocalNetworkHost(String host) {
  final normalized = host.trim().toLowerCase();
  if (normalized.isEmpty) return false;
  if (normalized == 'localhost' ||
      normalized == '::1' ||
      normalized == '[::1]' ||
      normalized == 'host.docker.internal' ||
      normalized.endsWith('.local') ||
      normalized.endsWith('.lan') ||
      normalized.endsWith('.home.arpa')) {
    return true;
  }
  if (normalized.startsWith('127.') || normalized.startsWith('10.')) {
    return true;
  }
  if (normalized.startsWith('192.168.') || normalized.startsWith('169.254.')) {
    return true;
  }
  if (normalized.startsWith('172.')) {
    final parts = normalized.split('.');
    if (parts.length >= 2) {
      final second = int.tryParse(parts[1]);
      if (second != null && second >= 16 && second <= 31) return true;
    }
  }
  if (normalized.startsWith('fc') || normalized.startsWith('fd')) {
    if (normalized.contains(':')) return true;
  }
  return false;
}

/// Probes `GET /api/v1/health` of the currently configured Hub. The closure
/// reads settings on every call, so changing the Hub address in settings
/// immediately affects the check.
HubConnectivityProbe createHubProbe({
  required http.Client client,
  required HubSettings Function() settings,
  Duration timeout = const Duration(seconds: 6),
}) {
  return () async {
    final current = settings();
    final base = normalizeHubBaseUrl(current.baseUrl);
    if (base.isEmpty || current.token.trim().isEmpty) {
      return const HubProbeResult(
        ok: false,
        message: 'Hub не настроен: укажите URL и токен Hub в разделе RU-локализации.',
      );
    }
    final uri = Uri.tryParse(base);
    final local = uri != null && isLocalNetworkHost(uri.host);
    try {
      final response = await client
          .get(
            Uri.parse('$base/api/v1/health'),
            headers: {
              'Authorization': 'Bearer ${current.token.trim()}',
              'Accept': 'application/json',
            },
          )
          .timeout(timeout);
      if (response.statusCode == 200) {
        return HubProbeResult(
          ok: true,
          message: 'Hub доступен по адресу $base',
          isLocalNetwork: local,
        );
      }
      return HubProbeResult(
        ok: false,
        message: 'Hub ответил HTTP ${response.statusCode} по адресу $base',
        isLocalNetwork: local,
      );
    } on TimeoutException {
      return HubProbeResult(
        ok: false,
        message: 'Hub не ответил за ${timeout.inSeconds} с по адресу $base',
        isLocalNetwork: local,
      );
    } catch (error) {
      return HubProbeResult(
        ok: false,
        message: 'Hub недоступен по адресу $base: $error',
        isLocalNetwork: local,
      );
    }
  };
}
