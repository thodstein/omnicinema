import 'dart:convert';

import 'vpn_validation.dart';
import 'vpn_warp.dart';
import 'vpn_worker.dart';

/// Routing mode of the generated sing-box profile.
enum VpnRouteMode {
  smart('smart', 'Умный (по сервисам)'),
  full('full', 'Полный туннель');

  const VpnRouteMode(this.apiValue, this.label);

  final String apiValue;
  final String label;

  static VpnRouteMode fromApiValue(String? value) {
    return VpnRouteMode.values.firstWhere(
      (mode) => mode.apiValue == value,
      orElse: () => VpnRouteMode.smart,
    );
  }
}

/// Canonical OmniCinema/NahemVPN service domain sets for the generator/PAC.
class VpnServiceDomains {
  VpnServiceDomains._();

  static const List<String> claude = [
    'anthropic.com',
    'claude.ai',
    'claude.com',
    'servd-anthropic-website.b-cdn.net',
  ];

  static const List<String> openAi = [
    'openai.com',
    'chatgpt.com',
    'oaistatic.com',
    'oaiusercontent.com',
    'auth0.openai.com',
    'ai.com',
    'sora.com',
  ];

  static const List<String> googleAi = [
    'gemini.google.com',
    'generativelanguage.googleapis.com',
    'aistudio.google.com',
    'makersuite.google.com',
    'alkalimakersuite-pa.clients6.google.com',
    'antigravity.google',
    'labs.google',
    'deepmind.google',
    'proactivebackend-pa.googleapis.com',
    'geller-pa.googleapis.com',
    'flow.google',
    'flow.google.com',
    'flowmusic.google',
    'aisandbox-pa.googleapis.com',
    'notebooklm.google.com',
    'notebooklm.google',
    'jules.google.com',
    'studio.firebase.google.com',
    'ai.google.dev',
  ];

  static const List<String> telegram = [
    'telegram.org',
    't.me',
    'tdesktop.com',
    'telegra.ph',
    'telesco.pe',
    'telegram.me',
    'cdn-telegram.org',
  ];

  static const List<String> telegramCidrs = [
    '91.108.4.0/22',
    '91.108.8.0/22',
    '91.108.12.0/22',
    '91.108.16.0/22',
    '91.108.20.0/22',
    '91.108.56.0/22',
    '149.154.160.0/20',
    '2001:b28:f23d::/48',
    '2001:b28:f23f::/48',
    '2001:67c:4e8::/48',
  ];

  static const List<String> youtube = [
    'youtube.com',
    'youtu.be',
    'googlevideo.com',
    'ytimg.com',
    'ggpht.com',
    'youtubei.googleapis.com',
  ];

  static const List<String> directTlds = ['.ru', '.xn--p1ai', '.su', '.by'];

  /// Windows Update / connectivity endpoints always routed directly.
  static const List<String> windowsUpdateDomains = [
    'windowsupdate.com',
    'update.microsoft.com',
    'download.windowsupdate.com',
    'dl.delivery.mp.microsoft.com',
    'msftconnecttest.com',
    'msftncsi.com',
  ];

  static List<String> get serviceDomains => [
    ...claude,
    ...openAi,
    ...googleAi,
    ...telegram,
    ...youtube,
  ];
}

/// Input model of the sing-box generator (draft profile).
class VpnGeneratorProfile {
  const VpnGeneratorProfile({
    this.warp,
    this.worker,
    this.routingMode = VpnRouteMode.smart,
    bool awg = true,
    bool? awgEnabled,
    this.customProxyDomains = const [],
    this.customDirectDomains = const [],
  }) : awg = awgEnabled ?? awg;

  final WarpConfig? warp;
  final WorkerConfig? worker;
  final VpnRouteMode routingMode;

  /// Whether AmneziaWG obfuscation fields are emitted for the WARP endpoint.
  final bool awg;

  bool get awgEnabled => awg;
  final List<String> customProxyDomains;
  final List<String> customDirectDomains;

  VpnGeneratorProfile copyWith({
    WarpConfig? warp,
    WorkerConfig? worker,
    VpnRouteMode? routingMode,
    bool? awg,
    bool? awgEnabled,
    List<String>? customProxyDomains,
    List<String>? customDirectDomains,
  }) {
    return VpnGeneratorProfile(
      warp: warp ?? this.warp,
      worker: worker ?? this.worker,
      routingMode: routingMode ?? this.routingMode,
      awg: awgEnabled ?? awg ?? this.awg,
      customProxyDomains: customProxyDomains ?? this.customProxyDomains,
      customDirectDomains: customDirectDomains ?? this.customDirectDomains,
    );
  }
}

/// Deterministic sing-box 1.15 JSON generator (WARP endpoint + VLESS Worker).
class VpnSingBoxGenerator {
  const VpnSingBoxGenerator();

  Map<String, Object?> build(VpnGeneratorProfile profile) {
    final warpConfig = profile.warp;
    final workerConfig = profile.worker;
    if (warpConfig == null && workerConfig == null) {
      throw const FormatException(
        'Настройте хотя бы один канал: зарегистрируйте WARP или заполните Cloudflare Worker.',
      );
    }
    if (warpConfig != null) {
      warpConfig.requireValid();
    }
    final normalizedWorker = workerConfig?.normalized();
    final customProxy = _normalizeCustomDomains(profile.customProxyDomains);
    final customDirect = _normalizeCustomDomains(profile.customDirectDomains);

    final hasWarp = warpConfig != null;
    final hasWorker = normalizedWorker != null;
    final proxyTags = <String>[
      if (hasWarp) 'warp-amnezia-out',
      if (hasWorker) 'cf-worker-vless-out',
    ];

    final dns = _buildDns(customProxy, customDirect);
    final inbounds = _buildInbounds();
    final endpoints = _buildEndpoints(
      warpConfig: warpConfig,
      awgEnabled: profile.awg,
    );
    final outbounds = _buildOutbounds(
      warpConfig: warpConfig,
      workerConfig: normalizedWorker,
      proxyTags: proxyTags,
    );
    final route = _buildRoute(
      profile: profile,
      customProxy: customProxy,
      customDirect: customDirect,
    );

    return <String, Object?>{
      'log': <String, Object?>{'level': 'info', 'timestamp': true},
      'dns': dns,
      'inbounds': inbounds,
      'outbounds': outbounds,
      if (endpoints.isNotEmpty) 'endpoints': endpoints,
      'route': route,
    };
  }

  String generate(VpnGeneratorProfile profile) {
    return const JsonEncoder.withIndent('  ').convert(build(profile));
  }

  Map<String, Object?> _buildDns(
    List<String> customProxy,
    List<String> customDirect,
  ) {
    final directSuffixes = <String>[
      ...VpnServiceDomains.directTlds,
      ...VpnServiceDomains.windowsUpdateDomains,
      ...customDirect,
    ];
    final proxySuffixes = <String>[
      ...VpnServiceDomains.serviceDomains,
      ...customProxy,
    ];
    return <String, Object?>{
      'servers': <Object?>[
        <String, Object?>{
          'type': 'https',
          'tag': 'dns-proxy',
          'server': '1.1.1.1',
          'path': '/dns-query',
          'domain_resolver': 'dns-bootstrap',
          'detour': 'primary-auto-out',
        },
        <String, Object?>{
          'type': 'udp',
          'tag': 'dns-direct',
          'server': '77.88.8.8',
        },
        <String, Object?>{
          'type': 'udp',
          'tag': 'dns-bootstrap',
          'server': '77.88.8.8',
        },
      ],
      'rules': <Object?>[
        <String, Object?>{
          'domain_suffix': directSuffixes,
          'action': 'route',
          'server': 'dns-direct',
        },
        <String, Object?>{
          'domain_suffix': proxySuffixes,
          'action': 'route',
          'server': 'dns-proxy',
        },
      ],
      'final': 'dns-direct',
      'strategy': 'prefer_ipv4',
    };
  }

  List<Object?> _buildInbounds() {
    return <Object?>[
      <String, Object?>{
        'type': 'tun',
        'tag': 'tun-in',
        'interface_name': 'OmniCinema-TUN',
        'address': <String>['172.19.0.1/30', 'fdfe:dcba:9876::1/126'],
        'mtu': 1280,
        'auto_route': true,
        'strict_route': true,
        'stack': 'system',
      },
    ];
  }

  List<Map<String, Object?>> _buildEndpoints({
    required WarpConfig? warpConfig,
    required bool awgEnabled,
  }) {
    if (warpConfig == null) return const [];
    final preset = warpConfig.preset;
    return <Map<String, Object?>>[
      <String, Object?>{
        'type': 'wireguard',
        'tag': 'warp-amnezia-out',
        'address': <String>[
          _addressWithPrefix(warpConfig.ipv4Address, 32),
          _addressWithPrefix(warpConfig.ipv6Address, 128),
        ],
        'private_key': warpConfig.privateKeyBase64,
        'mtu': 1280,
        if (awgEnabled) ...<String, Object?>{
          'jc': preset.jc,
          'jmin': preset.jmin,
          'jmax': preset.jmax,
          's1': preset.s1,
          's2': preset.s2,
          'h1': preset.h1,
          'h2': preset.h2,
          'h3': preset.h3,
          'h4': preset.h4,
        },
        'peers': <Object?>[
          <String, Object?>{
            'address': warpConfig.server,
            'port': warpConfig.serverPort,
            'public_key': warpConfig.peerPublicKey,
            'allowed_ips': <String>['0.0.0.0/0', '::/0'],
            'reserved': List<int>.from(warpConfig.reserved),
          },
        ],
      },
    ];
  }

  List<Map<String, Object?>> _buildOutbounds({
    required WarpConfig? warpConfig,
    required WorkerConfig? workerConfig,
    required List<String> proxyTags,
  }) {
    final hasWarp = warpConfig != null;
    final hasWorker = workerConfig != null;
    final outbounds = <Map<String, Object?>>[];

    outbounds.add(<String, Object?>{
      'type': 'urltest',
      'tag': 'primary-auto-out',
      'outbounds': List<String>.from(proxyTags),
      'url': 'https://detectportal.firefox.com/canonical.html',
      'interval': '3m',
      'tolerance': 150,
      'interrupt_exist_connections': false,
    });

    outbounds.add(<String, Object?>{
      'type': 'selector',
      'tag': 'telegram-out',
      'outbounds': _distinct(<String>['primary-auto-out', ...proxyTags]),
      'default': 'primary-auto-out',
      'interrupt_exist_connections': true,
    });

    final claudeDefault = proxyTags.length >= 2
        ? 'primary-auto-out'
        : (hasWorker ? 'cf-worker-vless-out' : 'warp-amnezia-out');
    outbounds.add(<String, Object?>{
      'type': 'selector',
      'tag': 'claude-out',
      'outbounds': _distinct(<String>[
        'primary-auto-out',
        ...proxyTags,
        'ai-leak-guard-block',
      ]),
      'default': claudeDefault,
      'interrupt_exist_connections': true,
    });

    outbounds.add(<String, Object?>{
      'type': 'selector',
      'tag': 'ai-general-out',
      'outbounds': _distinct(<String>[
        'primary-auto-out',
        ...proxyTags,
        'ai-leak-guard-block',
      ]),
      'default': 'primary-auto-out',
      'interrupt_exist_connections': true,
    });

    // YouTube is never routed through Cloudflare Worker (quota/ban risk).
    outbounds.add(<String, Object?>{
      'type': 'selector',
      'tag': 'youtube-out',
      'outbounds': <String>[if (hasWarp) 'warp-amnezia-out', 'direct-out'],
      'default': hasWarp ? 'warp-amnezia-out' : 'direct-out',
      'interrupt_exist_connections': true,
    });

    if (workerConfig != null) {
      outbounds.add(<String, Object?>{
        'type': 'vless',
        'tag': 'cf-worker-vless-out',
        'server': workerConfig.effectiveServer,
        'server_port': 443,
        'uuid': workerConfig.uuid,
        'tls': <String, Object?>{
          'enabled': true,
          'server_name': workerConfig.domain,
          'utls': <String, Object?>{'enabled': true, 'fingerprint': 'chrome'},
        },
        'transport': <String, Object?>{
          'type': 'ws',
          'path': workerConfig.webSocketPath,
          'headers': <String, Object?>{'Host': workerConfig.domain},
          'max_early_data': 2048,
          'early_data_header_name': 'Sec-WebSocket-Protocol',
        },
      });
    }

    outbounds.add(const <String, Object?>{
      'type': 'direct',
      'tag': 'direct-out',
    });
    outbounds.add(const <String, Object?>{
      'type': 'block',
      'tag': 'ai-leak-guard-block',
    });
    return outbounds;
  }

  Map<String, Object?> _buildRoute({
    required VpnGeneratorProfile profile,
    required List<String> customProxy,
    required List<String> customDirect,
  }) {
    final rules = <Map<String, Object?>>[
      const {'action': 'sniff'},
      const {'protocol': 'dns', 'action': 'hijack-dns'},
      const {'ip_is_private': true, 'outbound': 'direct-out'},
      <String, Object?>{
        'domain_suffix': <String>[
          ...VpnServiceDomains.directTlds,
          ...VpnServiceDomains.windowsUpdateDomains,
        ],
        'outbound': 'direct-out',
      },
      <String, Object?>{
        'domain_suffix': VpnServiceDomains.claude,
        'outbound': 'claude-out',
      },
      <String, Object?>{
        'type': 'logical',
        'mode': 'or',
        'rules': <Object?>[
          <String, Object?>{'domain_suffix': VpnServiceDomains.telegram},
          <String, Object?>{'ip_cidr': VpnServiceDomains.telegramCidrs},
        ],
        'outbound': 'telegram-out',
      },
      <String, Object?>{
        'domain_suffix': VpnServiceDomains.openAi,
        'outbound': 'ai-general-out',
      },
      <String, Object?>{
        'domain_suffix': VpnServiceDomains.googleAi,
        'outbound': 'ai-general-out',
      },
      <String, Object?>{
        'domain_suffix': VpnServiceDomains.youtube,
        'outbound': 'youtube-out',
      },
      if (customProxy.isNotEmpty)
        <String, Object?>{
          'domain_suffix': customProxy,
          'outbound': 'primary-auto-out',
        },
      if (customDirect.isNotEmpty)
        <String, Object?>{
          'domain_suffix': customDirect,
          'outbound': 'direct-out',
        },
    ];
    return <String, Object?>{
      'auto_detect_interface': true,
      'final': profile.routingMode == VpnRouteMode.full
          ? 'primary-auto-out'
          : 'direct-out',
      'default_domain_resolver': 'dns-bootstrap',
      'rules': rules,
    };
  }

  static List<String> _normalizeCustomDomains(List<String> domains) {
    final result = <String>[];
    final seen = <String>{};
    for (final raw in domains) {
      final value = raw.trim().toLowerCase();
      if (value.isEmpty) {
        throw const FormatException(
          'Пустой домен в списке пользовательских правил.',
        );
      }
      if (!isValidDomainName(value)) {
        final flattened = value.replaceAll(RegExp(r'\s+'), ' ');
        final preview = flattened.length > 80
            ? flattened.substring(0, 80)
            : flattened;
        throw FormatException(
          'Некорректный домен в списке пользовательских правил: $preview',
        );
      }
      if (seen.add(value)) result.add(value);
    }
    return result;
  }

  static String _addressWithPrefix(String address, int prefix) {
    final trimmed = address.trim();
    final slash = trimmed.indexOf('/');
    final host = slash >= 0 ? trimmed.substring(0, slash) : trimmed;
    return '$host/$prefix';
  }

  static List<String> _distinct(List<String> values) {
    final result = <String>[];
    final seen = <String>{};
    for (final value in values) {
      if (seen.add(value)) result.add(value);
    }
    return result;
  }
}
