import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/vpn/vpn_analysis.dart';
import 'package:omnicinema/features/vpn/vpn_desktop_core.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_singbox_generator.dart';
import 'package:omnicinema/features/vpn/vpn_warp.dart';
import 'package:omnicinema/features/vpn/vpn_worker.dart';

Map<String, dynamic> _decode(String json) =>
    jsonDecode(json) as Map<String, dynamic>;

List<Map<String, dynamic>> _maps(Object? value) => [
  for (final item in value as List) Map<String, dynamic>.from(item as Map),
];

Map<String, Map<String, dynamic>> _byTag(Object? outbounds) => {
  for (final item in _maps(outbounds)) item['tag'] as String: item,
};

WarpConfig _warp({AmneziaPreset preset = const AmneziaPreset()}) => WarpConfig(
  privateKeyBase64: base64Encode(List<int>.filled(32, 7)),
  publicKeyBase64: base64Encode(List<int>.filled(32, 8)),
  peerPublicKey: warpPeerPublicKey,
  ipv4Address: '172.16.0.2',
  ipv6Address: '2606:4700:110:8a36:df92:102a:9602:fa18',
  clientIdBase64: 'AAAABBBBCCCCDDDD',
  reserved: const [0, 0, 0],
  preset: preset,
);

WorkerConfig _worker({
  String domain = 'worker.example.com',
  String server = '',
  String uuid = '11111111-2222-4333-8444-555555555555',
  String proxyIp = '203.0.113.10',
}) =>
    WorkerConfig(domain: domain, server: server, uuid: uuid, proxyIp: proxyIp);

void main() {
  group('WorkerConfig', () {
    test('normalizes domain, server, uuid and proxy targets', () {
      final config = WorkerConfig(
        domain: '  Worker.Example.COM ',
        server: ' 104.16.1.1:443 ',
        uuid: ' 11111111-2222-4333-8444-555555555555 '.toUpperCase(),
        proxyIp: '203.0.113.55, 203.0.113.55:443, [2606:4700::1]',
      );
      final normalized = config.normalized();
      expect(normalized.domain, 'worker.example.com');
      expect(normalized.server, '104.16.1.1');
      expect(normalized.effectiveServer, '104.16.1.1');
      expect(normalized.uuid, '11111111-2222-4333-8444-555555555555');
      expect(normalized.proxyIp, '203.0.113.55:443');
      expect(normalized.backupProxyIps, ['[2606:4700::1]:443']);
      expect(
        normalized.webSocketPath,
        '/?ed=2048&proxyip=203.0.113.55:443,[2606:4700::1]:443',
      );

      final domainFallback = WorkerConfig(
        domain: 'worker.example.com',
        uuid: '11111111-2222-4333-8444-555555555555',
        proxyIp: 'proxy.example.com, 2606:4700::2, 203.0.113.56:8443',
      ).normalized();
      expect(domainFallback.server, 'worker.example.com');
      expect(domainFallback.effectiveServer, 'worker.example.com');
      expect(domainFallback.backupProxyIps, [
        '[2606:4700::2]:443',
        '203.0.113.56:8443',
      ]);
      expect(domainFallback.proxyIp, 'proxy.example.com:443');

      final ipv6Server = WorkerConfig(
        domain: 'worker.example.com',
        server: '[2606:4700::1]:443',
        uuid: '11111111-2222-4333-8444-555555555555',
      ).normalized();
      expect(ipv6Server.server, '2606:4700::1');
      expect(ipv6Server.effectiveServer, '2606:4700::1');
    });

    test('omits proxyip query when no proxy is configured', () {
      final config = WorkerConfig(
        domain: 'worker.example.com',
        uuid: '11111111-2222-4333-8444-555555555555',
      ).normalized();
      expect(config.proxyIp, '');
      expect(config.backupProxyIps, isEmpty);
      expect(config.webSocketPath, '/?ed=2048');
    });

    test('rejects invalid worker fields with Russian errors', () {
      const uuid = '11111111-2222-4333-8444-555555555555';
      expect(
        () => WorkerConfig(domain: 'bad_domain', uuid: uuid).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'https://worker.example.com',
          uuid: uuid,
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: 'not-uuid',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: 'ZZZZZZZZ-2222-4333-8444-555555555555',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          server: 'worker.example.com:8443',
          uuid: uuid,
        ).normalized(),
        throwsA(
          isA<FormatException>().having(
            (error) => error.message,
            'message',
            contains('443'),
          ),
        ),
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: uuid,
          proxyIp: '203.0.113.10?x=1',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: uuid,
          proxyIp: '203.0.113.10#fragment',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: uuid,
          proxyIp: '203.0.113.10&x',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: uuid,
          proxyIp: '203.0.113.10:99999',
        ).normalized(),
        throwsFormatException,
      );
      expect(
        () => WorkerConfig(
          domain: 'worker.example.com',
          uuid: uuid,
          proxyIp: List.generate(
            6,
            (index) => '203.0.113.${10 + index}',
          ).join(', '),
        ).normalized(),
        throwsA(
          isA<FormatException>().having(
            (error) => error.message,
            'message',
            contains('не более 5'),
          ),
        ),
      );
    });

    test('builds a valid vless share URI', () {
      final config = WorkerConfig(
        domain: 'worker.example.com',
        uuid: '11111111-2222-4333-8444-555555555555',
        proxyIp: '203.0.113.10',
      ).normalized();
      final uri = Uri.parse(config.toShareUri());
      expect(uri.scheme, 'vless');
      expect(uri.userInfo, '11111111-2222-4333-8444-555555555555');
      expect(uri.host, 'worker.example.com');
      expect(uri.port, 443);
      expect(uri.queryParameters['security'], 'tls');
      expect(uri.queryParameters['type'], 'ws');
      expect(uri.queryParameters['sni'], 'worker.example.com');
      expect(uri.queryParameters['host'], 'worker.example.com');
      expect(uri.queryParameters['path'], '/?ed=2048&proxyip=203.0.113.10:443');
      expect(uri.fragment, 'worker.example.com');
    });

    test('serializes and restores worker config', () {
      final config = _worker().normalized();
      final restored = WorkerConfig.fromJson(config.toJson());
      expect(restored.domain, config.domain);
      expect(restored.uuid, config.uuid);
      expect(restored.proxyIp, config.proxyIp);
      expect(restored.normalized().webSocketPath, config.webSocketPath);
    });
  });

  group('VpnSingBoxGenerator', () {
    const generator = VpnSingBoxGenerator();

    test('WARP-only smart profile emits current sing-box 1.15 schema', () {
      final json = generator.generate(
        VpnGeneratorProfile(warp: _warp(), awgEnabled: true),
      );
      final raw = _decode(json);
      expect(json.contains('"rule_set"'), isFalse);
      expect(json.contains('"clash_api"'), isFalse);
      expect(json.contains('"rule_set"'), isFalse);

      final inbounds = _maps(raw['inbounds']);
      expect(inbounds, hasLength(1));
      expect(inbounds.single['type'], 'tun');
      expect(inbounds.single['stack'], 'system');
      expect(inbounds.single['mtu'], 1280);
      expect(inbounds.single['auto_route'], isTrue);

      final dns = Map<String, dynamic>.from(raw['dns'] as Map);
      final dnsServers = _byTag(dns['servers']);
      expect(dnsServers.keys.toSet(), {
        'dns-proxy',
        'dns-direct',
        'dns-bootstrap',
      });
      final dnsProxy = dnsServers['dns-proxy']!;
      expect(dnsProxy['type'], 'https');
      expect(dnsProxy['server'], '1.1.1.1');
      expect(dnsProxy['path'], '/dns-query');
      expect(dnsProxy['domain_resolver'], 'dns-bootstrap');
      expect(dnsProxy['detour'], 'primary-auto-out');
      expect(dnsProxy.containsKey('address'), isFalse);
      expect(dnsServers['dns-direct']!['type'], 'udp');
      expect(dnsServers['dns-direct']!['server'], '77.88.8.8');
      expect(dnsServers['dns-bootstrap']!['type'], 'udp');
      expect(dnsServers['dns-bootstrap']!['server'], '77.88.8.8');
      expect(dns['final'], 'dns-direct');
      expect(dns['strategy'], 'prefer_ipv4');
      expect(dns.containsKey('independent_cache'), isFalse);
      final dnsRules = _maps(dns['rules']);
      expect(dnsRules, hasLength(2));
      for (final rule in dnsRules) {
        expect(rule['action'], 'route');
        expect(rule.containsKey('rule_set'), isFalse);
      }
      final directDnsRule = dnsRules.firstWhere(
        (rule) => rule['server'] == 'dns-direct',
      );
      expect(
        (directDnsRule['domain_suffix'] as List).cast<String>(),
        containsAll(['.ru', '.xn--p1ai', '.su', '.by', 'windowsupdate.com']),
      );
      final proxyDnsRule = dnsRules.firstWhere(
        (rule) => rule['server'] == 'dns-proxy',
      );
      expect(
        (proxyDnsRule['domain_suffix'] as List).cast<String>(),
        containsAll(['claude.ai', 'chatgpt.com', 'gemini.google.com', 't.me']),
      );

      final route = Map<String, dynamic>.from(raw['route'] as Map);
      expect(route['final'], 'direct-out');
      expect(route['auto_detect_interface'], isTrue);
      expect(route['default_domain_resolver'], 'dns-bootstrap');
      expect(route.containsKey('rule_set'), isFalse);
      final routeRules = _maps(route['rules']);
      expect(routeRules[0]['action'], 'sniff');
      expect(routeRules[1]['protocol'], 'dns');
      expect(routeRules[1]['action'], 'hijack-dns');
      expect(routeRules[2]['ip_is_private'], isTrue);
      expect(routeRules[2]['outbound'], 'direct-out');
      final tldRule = routeRules.firstWhere(
        (rule) =>
            rule['outbound'] == 'direct-out' &&
            rule['domain_suffix'] is List &&
            (rule['domain_suffix'] as List).contains('.ru'),
      );
      expect(
        (tldRule['domain_suffix'] as List).cast<String>(),
        containsAll(['.ru', '.xn--p1ai', '.su', '.by', 'windowsupdate.com']),
      );
      final claudeRule = routeRules.firstWhere(
        (rule) => rule['outbound'] == 'claude-out',
      );
      expect(
        (claudeRule['domain_suffix'] as List).cast<String>(),
        containsAll(VpnServiceDomains.claude),
      );
      final telegramRule = routeRules.firstWhere(
        (rule) => rule['outbound'] == 'telegram-out',
      );
      expect(telegramRule['type'], 'logical');
      expect(telegramRule['mode'], 'or');
      final telegramParts = _maps(telegramRule['rules']);
      expect(telegramParts, hasLength(2));
      for (final part in telegramParts) {
        expect(part.keys, hasLength(1));
      }
      expect(telegramParts[0]['domain_suffix'], isA<List>());
      expect(telegramParts[1]['ip_cidr'], isA<List>());
      expect(
        routeRules.where((rule) => rule['outbound'] == 'ai-general-out'),
        hasLength(2),
      );
      final youtubeRule = routeRules.firstWhere(
        (rule) => rule['outbound'] == 'youtube-out',
      );
      expect(
        (youtubeRule['domain_suffix'] as List).cast<String>(),
        containsAll(VpnServiceDomains.youtube),
      );

      final outbounds = _byTag(raw['outbounds']);
      expect(outbounds.keys.toSet(), {
        'primary-auto-out',
        'telegram-out',
        'claude-out',
        'ai-general-out',
        'youtube-out',
        'direct-out',
        'ai-leak-guard-block',
      });
      for (final outbound in outbounds.values) {
        expect(outbound['type'], isNot('wireguard'));
        expect(outbound.containsKey('rule_set'), isFalse);
      }
      final primary = outbounds['primary-auto-out']!;
      expect(primary['type'], 'urltest');
      expect(primary['outbounds'], ['warp-amnezia-out']);
      expect(primary['url'], 'https://detectportal.firefox.com/canonical.html');
      expect(primary['interval'], '3m');
      expect(primary['tolerance'], 150);
      expect(primary['interrupt_exist_connections'], isFalse);

      final telegram = outbounds['telegram-out']!;
      expect(telegram['type'], 'selector');
      expect(telegram['outbounds'], ['primary-auto-out', 'warp-amnezia-out']);
      expect(telegram['default'], 'primary-auto-out');

      final claude = outbounds['claude-out']!;
      expect(claude['type'], 'selector');
      final claudeChoices = (claude['outbounds'] as List).cast<String>();
      expect(claudeChoices, contains('ai-leak-guard-block'));
      expect(claudeChoices, isNot(contains('direct-out')));
      expect(claude['default'], 'warp-amnezia-out');

      final aiGeneral = outbounds['ai-general-out']!;
      final aiChoices = (aiGeneral['outbounds'] as List).cast<String>();
      expect(aiChoices, contains('ai-leak-guard-block'));
      expect(aiChoices, isNot(contains('direct-out')));

      final youtube = outbounds['youtube-out']!;
      expect(youtube['outbounds'], ['warp-amnezia-out', 'direct-out']);
      expect(youtube['default'], 'warp-amnezia-out');
      expect(
        (youtube['outbounds'] as List).any(
          (tag) => (tag as String).contains('worker'),
        ),
        isFalse,
      );
      expect(outbounds['direct-out']!['type'], 'direct');
      expect(outbounds['ai-leak-guard-block']!['type'], 'block');

      final endpoints = _maps(raw['endpoints']);
      expect(endpoints, hasLength(1));
      final endpoint = endpoints.single;
      expect(endpoint['type'], 'wireguard');
      expect(endpoint['tag'], 'warp-amnezia-out');
      expect(endpoint['address'], [
        '172.16.0.2/32',
        '2606:4700:110:8a36:df92:102a:9602:fa18/128',
      ]);
      expect(endpoint['private_key'], base64Encode(List<int>.filled(32, 7)));
      expect(endpoint['mtu'], 1280);
      expect(endpoint['jc'], 4);
      expect(endpoint['jmin'], 40);
      expect(endpoint['jmax'], 80);
      expect(endpoint['s1'], 0);
      expect(endpoint['s2'], 0);
      expect(endpoint['h1'], 1);
      expect(endpoint['h2'], 2);
      expect(endpoint['h3'], 3);
      expect(endpoint['h4'], 4);
      expect(endpoint.containsKey('local_address'), isFalse);
      expect(endpoint.containsKey('server'), isFalse);
      expect(endpoint.containsKey('peer_public_key'), isFalse);
      expect(endpoint.containsKey('reserved'), isFalse);
      final peers = _maps(endpoint['peers']);
      expect(peers, hasLength(1));
      final peer = peers.single;
      expect(peer['address'], warpDefaultEndpointHost);
      expect(peer['port'], warpDefaultEndpointPort);
      expect(peer['public_key'], warpPeerPublicKey);
      expect(peer['allowed_ips'], ['0.0.0.0/0', '::/0']);
      expect(peer['reserved'], [0, 0, 0]);

      final parsed = SingBoxConfigParser.parse(json);
      expect(parsed.outboundTags, contains('primary-auto-out'));
      expect(analyzeSingBoxConfig(json, platform: 'android'), isEmpty);
      final prepared = SingBoxDesktopConfig.prepare(json, port: 21000);
      expect(prepared.port, 21000);
      final preparedJson = _decode(prepared.json);
      final preparedInbounds = _maps(preparedJson['inbounds']);
      expect(preparedInbounds.any((item) => item['type'] == 'tun'), isFalse);
      expect(
        preparedInbounds.any(
          (item) =>
              item['type'] == 'mixed' &&
              item['listen'] == '127.0.0.1' &&
              item['listen_port'] == 21000,
        ),
        isTrue,
      );
      expect(
        Map<String, dynamic>.from(preparedJson['route'] as Map)['final'],
        'direct-out',
      );
    });

    test('full tunnel mode switches route final to primary-auto-out', () {
      final json = generator.generate(
        VpnGeneratorProfile(warp: _warp(), routingMode: VpnRouteMode.full),
      );
      final route = Map<String, dynamic>.from(_decode(json)['route'] as Map);
      expect(route['final'], 'primary-auto-out');
      final rules = _maps(route['rules']);
      expect(
        rules.any(
          (rule) =>
              rule['ip_is_private'] == true && rule['outbound'] == 'direct-out',
        ),
        isTrue,
      );
      expect(
        rules.any(
          (rule) =>
              rule['outbound'] == 'direct-out' &&
              rule['domain_suffix'] is List &&
              (rule['domain_suffix'] as List).contains('.ru'),
        ),
        isTrue,
      );
    });

    test('AmneziaWG fields are present only when awgEnabled is true', () {
      final withoutAwg = generator.generate(
        VpnGeneratorProfile(warp: _warp(), awgEnabled: false),
      );
      final endpoint = _maps(_decode(withoutAwg)['endpoints']).single;
      for (final key in [
        'jc',
        'jmin',
        'jmax',
        's1',
        's2',
        'h1',
        'h2',
        'h3',
        'h4',
      ]) {
        expect(endpoint.containsKey(key), isFalse, reason: key);
      }
      expect(endpoint['mtu'], 1280);
      expect(endpoint['peers'], isA<List>());
    });

    test('Worker-only profile never uses Worker for youtube and falls back to direct', () {
      final json = generator.generate(
        VpnGeneratorProfile(
          worker: _worker(
            domain: 'Worker.Example.com',
            uuid: '11111111-2222-4333-8444-555555555555'.toUpperCase(),
          ),
        ),
      );
      final raw = _decode(json);
      expect(raw.containsKey('endpoints'), isFalse);
      expect(json.contains('warp-amnezia-out'), isFalse);

      final outbounds = _byTag(raw['outbounds']);
      expect(outbounds['primary-auto-out']!['outbounds'], [
        'cf-worker-vless-out',
      ]);
      final youtube = outbounds['youtube-out']!;
      expect(youtube['outbounds'], ['direct-out']);
      expect(youtube['default'], 'direct-out');

      final claude = outbounds['claude-out']!;
      final claudeChoices = (claude['outbounds'] as List).cast<String>();
      expect(claudeChoices, contains('ai-leak-guard-block'));
      expect(claudeChoices, isNot(contains('direct-out')));
      expect(claude['default'], 'cf-worker-vless-out');

      final vless = outbounds['cf-worker-vless-out']!;
      expect(vless['type'], 'vless');
      expect(vless['server'], 'worker.example.com');
      expect(vless['server_port'], 443);
      expect(vless['uuid'], '11111111-2222-4333-8444-555555555555');
      final tls = Map<String, dynamic>.from(vless['tls'] as Map);
      expect(tls['enabled'], isTrue);
      expect(tls['server_name'], 'worker.example.com');
      final utls = Map<String, dynamic>.from(tls['utls'] as Map);
      expect(utls['enabled'], isTrue);
      expect(utls['fingerprint'], 'chrome');
      final transport = Map<String, dynamic>.from(vless['transport'] as Map);
      expect(transport['type'], 'ws');
      expect(transport['path'], '/?ed=2048&proxyip=203.0.113.10:443');
      expect(
        Map<String, dynamic>.from(transport['headers'] as Map)['Host'],
        'worker.example.com',
      );
      expect(transport['max_early_data'], 2048);
      expect(transport['early_data_header_name'], 'Sec-WebSocket-Protocol');

      expect(
        SingBoxConfigParser.parse(json).outboundTags,
        contains('claude-out'),
      );
      expect(analyzeSingBoxConfig(json, platform: 'android'), isEmpty);
      expect(
        () => SingBoxDesktopConfig.prepare(json, port: 21000),
        returnsNormally,
      );
    });

    test('both channels combine urltest, endpoints and vless outbound', () {
      final json = generator.generate(
        VpnGeneratorProfile(warp: _warp(), worker: _worker()),
      );
      final raw = _decode(json);
      final outbounds = _byTag(raw['outbounds']);
      expect(outbounds['primary-auto-out']!['outbounds'], [
        'warp-amnezia-out',
        'cf-worker-vless-out',
      ]);
      final claude = outbounds['claude-out']!;
      final claudeChoices = (claude['outbounds'] as List).cast<String>();
      expect(
        claudeChoices,
        containsAll([
          'primary-auto-out',
          'warp-amnezia-out',
          'cf-worker-vless-out',
          'ai-leak-guard-block',
        ]),
      );
      expect(claudeChoices, isNot(contains('direct-out')));
      expect(claude['default'], 'primary-auto-out');
      final youtube = outbounds['youtube-out']!;
      expect(youtube['outbounds'], ['warp-amnezia-out', 'direct-out']);
      expect(youtube['default'], 'warp-amnezia-out');
      expect(
        (youtube['outbounds'] as List).any(
          (tag) => (tag as String).contains('worker'),
        ),
        isFalse,
      );
      expect(_maps(raw['endpoints']), hasLength(1));
      expect(outbounds.containsKey('cf-worker-vless-out'), isTrue);
      expect(outbounds.containsKey('warp-amnezia-out'), isFalse);
    });

    test('custom proxy and direct domains are routed and validated', () {
      final json = generator.generate(
        VpnGeneratorProfile(
          warp: _warp(),
          customProxyDomains: const ['API.Example.org', 'api.example.org'],
          customDirectDomains: const ['gosuslugi.example'],
        ),
      );
      final route = Map<String, dynamic>.from(_decode(json)['route'] as Map);
      final rules = _maps(route['rules']);
      final proxyRule = rules.firstWhere(
        (rule) =>
            rule['outbound'] == 'primary-auto-out' &&
            rule['domain_suffix'] is List &&
            (rule['domain_suffix'] as List).contains('api.example.org'),
      );
      expect((proxyRule['domain_suffix'] as List).cast<String>(), [
        'api.example.org',
      ]);
      final directRule = rules.firstWhere(
        (rule) =>
            rule['outbound'] == 'direct-out' &&
            rule['domain_suffix'] is List &&
            (rule['domain_suffix'] as List).contains('gosuslugi.example'),
      );
      expect((directRule['domain_suffix'] as List).cast<String>(), [
        'gosuslugi.example',
      ]);
      final dns = Map<String, dynamic>.from(_decode(json)['dns'] as Map);
      final dnsRules = _maps(dns['rules']);
      expect(
        (dnsRules.firstWhere(
                  (rule) => rule['server'] == 'dns-proxy',
                )['domain_suffix']
                as List)
            .cast<String>(),
        contains('api.example.org'),
      );
      expect(
        (dnsRules.firstWhere(
                  (rule) => rule['server'] == 'dns-direct',
                )['domain_suffix']
                as List)
            .cast<String>(),
        contains('gosuslugi.example'),
      );

      expect(
        () => generator.generate(
          const VpnGeneratorProfile(
            warp: null,
            worker: WorkerConfig(
              domain: 'worker.example.com',
              uuid: '11111111-2222-4333-8444-555555555555',
            ),
            customProxyDomains: ['bad_domain'],
          ),
        ),
        throwsA(
          isA<FormatException>().having(
            (error) => error.message,
            'message',
            contains('Некорректный домен'),
          ),
        ),
      );
      expect(
        () => generator.generate(
          VpnGeneratorProfile(warp: _warp(), customDirectDomains: const ['']),
        ),
        throwsFormatException,
      );
    });

    test('throws a Russian error when no channel is configured', () {
      expect(
        () => generator.generate(const VpnGeneratorProfile()),
        throwsA(
          isA<FormatException>().having(
            (error) => error.message,
            'message',
            contains('хотя бы один канал'),
          ),
        ),
      );
    });

    test('rejects invalid worker and warp parameters', () {
      expect(
        () => generator.generate(
          const VpnGeneratorProfile(
            worker: WorkerConfig(domain: 'worker.example.com', uuid: 'bad'),
          ),
        ),
        throwsFormatException,
      );
      expect(
        () => generator.generate(
          VpnGeneratorProfile(warp: _warp(preset: const AmneziaPreset(s1: 1))),
        ),
        throwsFormatException,
      );
      expect(
        () => generator.generate(
          VpnGeneratorProfile(warp: _warp().copyWith(ipv4Address: '999.1.1.1')),
        ),
        throwsFormatException,
      );
    });
  });
}
