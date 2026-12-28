import 'vpn_pac_template.dart';
import 'vpn_validation.dart';

/// Input configuration of the dynamic PAC generator.
class PacConfig {
  const PacConfig({
    this.proxyHost = '127.0.0.1',
    this.proxyPort = 10808,
    this.fullTunnelMode = false,
    this.aiGeoLeakGuard = true,
    this.youtubeProxyEnabled = true,
    this.customProxyDomains = const [],
  });

  final String proxyHost;
  final int proxyPort;
  final bool fullTunnelMode;
  final bool aiGeoLeakGuard;
  final bool youtubeProxyEnabled;
  final List<String> customProxyDomains;

  PacConfig copyWith({
    String? proxyHost,
    int? proxyPort,
    bool? fullTunnelMode,
    bool? aiGeoLeakGuard,
    bool? youtubeProxyEnabled,
    List<String>? customProxyDomains,
  }) {
    return PacConfig(
      proxyHost: proxyHost ?? this.proxyHost,
      proxyPort: proxyPort ?? this.proxyPort,
      fullTunnelMode: fullTunnelMode ?? this.fullTunnelMode,
      aiGeoLeakGuard: aiGeoLeakGuard ?? this.aiGeoLeakGuard,
      youtubeProxyEnabled: youtubeProxyEnabled ?? this.youtubeProxyEnabled,
      customProxyDomains: customProxyDomains ?? this.customProxyDomains,
    );
  }

  List<String> validate() {
    final problems = <String>[];
    if (!isValidIpv4Address(proxyHost)) {
      problems.add('Адрес прокси должен быть корректным IPv4-адресом');
    }
    if (proxyPort < 1 || proxyPort > 65535) {
      problems.add('Порт прокси должен быть в диапазоне 1..65535');
    }
    for (final domain in customProxyDomains) {
      final normalized = domain.trim().toLowerCase();
      if (normalized.isEmpty || !isValidDomainName(normalized)) {
        problems.add('Некорректный пользовательский домен PAC');
        break;
      }
    }
    return problems;
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'proxy_host': proxyHost,
    'proxy_port': proxyPort,
    'full_tunnel_mode': fullTunnelMode,
    'ai_geo_leak_guard': aiGeoLeakGuard,
    'youtube_proxy_enabled': youtubeProxyEnabled,
    'custom_proxy_domains': customProxyDomains,
  };

  factory PacConfig.fromJson(Map<String, dynamic> json) {
    final rawDomains = json['custom_proxy_domains'];
    final domains = <String>[];
    if (rawDomains is List) {
      for (final item in rawDomains) {
        if (item is String) domains.add(item);
      }
    }
    return PacConfig(
      proxyHost: (json['proxy_host'] ?? '127.0.0.1').toString(),
      proxyPort: (json['proxy_port'] as num?)?.toInt() ?? 10808,
      fullTunnelMode: json['full_tunnel_mode'] == true,
      aiGeoLeakGuard: json['ai_geo_leak_guard'] != false,
      youtubeProxyEnabled: json['youtube_proxy_enabled'] != false,
      customProxyDomains: domains,
    );
  }
}

/// Generates the dynamic PAC script from the bundled reference template.
///
/// The output never calls `dnsResolve` and keeps AI/Telegram fail-closed when
/// [PacConfig.aiGeoLeakGuard] is enabled.
class PacGenerator {
  const PacGenerator({this.template = vpnPacTemplate});

  final String template;

  String generate(PacConfig config) {
    final problems = config.validate();
    if (problems.isNotEmpty) {
      throw FormatException(
        'Некорректные параметры PAC: ${problems.join('; ')}',
      );
    }
    final normalizedDomains = _normalizeDomains(config.customProxyDomains);
    final domainsList = normalizedDomains
        .map((domain) => '"${_escapeJsString(domain)}"')
        .join(', ');

    var output = template;
    output = _replaceRequired(
      output,
      'var PHONE_IP = "{{PHONE_IP}}";',
      'var PHONE_IP = "${_escapeJsString(config.proxyHost)}";',
    );
    output = _replaceRequired(
      output,
      'var PROXY_PORT = {{PROXY_PORT}};',
      'var PROXY_PORT = ${config.proxyPort};',
    );
    output = _replaceRequired(
      output,
      'var FULL_TUNNEL_MODE = {{FULL_TUNNEL_MODE}};',
      'var FULL_TUNNEL_MODE = ${config.fullTunnelMode};',
    );
    output = _replaceRequired(
      output,
      'var AI_GEO_LEAK_GUARD = {{AI_GEO_LEAK_GUARD}};',
      'var AI_GEO_LEAK_GUARD = ${config.aiGeoLeakGuard};',
    );
    output = _replaceRequired(
      output,
      'var YOUTUBE_PROXY_ENABLED = {{YOUTUBE_PROXY_ENABLED}};',
      'var YOUTUBE_PROXY_ENABLED = ${config.youtubeProxyEnabled};',
    );
    output = _replaceRequired(
      output,
      'var CUSTOM_PROXY_DOMAINS = [];',
      'var CUSTOM_PROXY_DOMAINS = [$domainsList];',
    );
    if (output.contains('{{')) {
      throw const FormatException('Шаблон PAC содержит нераскрытые маркеры');
    }
    return output;
  }

  static List<String> _normalizeDomains(List<String> domains) {
    final result = <String>[];
    final seen = <String>{};
    for (final domain in domains) {
      final normalized = domain.trim().toLowerCase();
      if (seen.add(normalized)) result.add(normalized);
    }
    return result;
  }

  static String _replaceRequired(
    String source,
    String marker,
    String replacement,
  ) {
    if (!source.contains(marker)) {
      throw FormatException('Шаблон PAC повреждён: отсутствует маркер $marker');
    }
    return source.replaceFirst(marker, replacement);
  }

  static String _escapeJsString(String value) {
    return value
        .replaceAll('\\', '\\\\')
        .replaceAll('"', '\\"')
        .replaceAll('\r', '')
        .replaceAll('\n', '');
  }
}
