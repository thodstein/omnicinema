import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/vpn/vpn_pac_generator.dart';

String _normalize(String text) => text.replaceAll('\r\n', '\n').trimRight();

String _referencePac() {
  final file = File('test/fixtures/roadshield-v1.2.1-proxy.pac');
  return _normalize(file.readAsStringSync());
}

void main() {
  const generator = PacGenerator();

  test('default config reproduces the reference PAC code section', () {
    final reference = _referencePac();
    final generated = _normalize(
      generator.generate(const PacConfig(proxyHost: '192.168.43.1')),
    );
    final refStart = reference.indexOf('var PHONE_IP');
    final genStart = generated.indexOf('var PHONE_IP');
    expect(refStart, greaterThan(0));
    expect(genStart, greaterThan(0));
    expect(generated.substring(genStart), reference.substring(refStart));
  });

  test('default config uses loopback proxy host and default flags', () {
    final generated = generator.generate(const PacConfig());
    expect(generated, contains('var PHONE_IP = "127.0.0.1";'));
    expect(generated, contains('var PROXY_PORT = 10808;'));
    expect(generated, contains('var FULL_TUNNEL_MODE = false;'));
    expect(generated, contains('var AI_GEO_LEAK_GUARD = true;'));
    expect(generated, contains('var YOUTUBE_PROXY_ENABLED = true;'));
    expect(generated, contains('var CUSTOM_PROXY_DOMAINS = [];'));
    expect(generated, contains('var HTTP_AND_SOCKS_STRICT = "PROXY "'));
    expect(generated, contains('".ru"'));
    expect(generated, contains('".xn--p1ai"'));
    expect(generated, contains('".su"'));
    expect(generated, contains('".by"'));
    expect(generated, contains('"windowsupdate.com"'));
  });

  test('generated PAC never calls dnsResolve or leaves placeholders', () {
    for (final config in [
      const PacConfig(),
      const PacConfig(
        proxyHost: '10.20.30.40',
        proxyPort: 12080,
        fullTunnelMode: true,
        aiGeoLeakGuard: false,
        youtubeProxyEnabled: false,
        customProxyDomains: ['api.example.org'],
      ),
    ]) {
      final generated = generator.generate(config);
      expect(generated.contains('{{'), isFalse);
      expect(generated.contains('}}'), isFalse);
      expect(RegExp(r'\bdnsResolve\s*\(').hasMatch(generated), isFalse);
    }
  });

  test('custom config substitutes host, port, flags and domains', () {
    final generated = generator.generate(
      const PacConfig(
        proxyHost: '10.20.30.40',
        proxyPort: 12080,
        fullTunnelMode: true,
        aiGeoLeakGuard: true,
        youtubeProxyEnabled: false,
        customProxyDomains: [
          'API.Example.org',
          'api.example.org',
          'CDN.Example.NET',
        ],
      ),
    );
    expect(generated, contains('var PHONE_IP = "10.20.30.40";'));
    expect(generated, contains('var PROXY_PORT = 12080;'));
    expect(generated, contains('var FULL_TUNNEL_MODE = true;'));
    expect(generated, contains('var AI_GEO_LEAK_GUARD = true;'));
    expect(generated, contains('var YOUTUBE_PROXY_ENABLED = false;'));
    expect(
      generated,
      contains(
        'var CUSTOM_PROXY_DOMAINS = ["api.example.org", "cdn.example.net"];',
      ),
    );
    // Fail-closed guard branch must stay intact.
    expect(
      generated,
      contains(
        'return AI_GEO_LEAK_GUARD ? HTTP_AND_SOCKS_STRICT : HTTP_AND_SOCKS_FALLBACK;',
      ),
    );
    expect(generated, contains('function FindProxyForURL(url, host)'));
  });

  test('custom domains and proxy host are validated against injection', () {
    final badDomains = [
      'evil.com"; return "DIRECT"; //',
      'bad_domain',
      '',
      'a..b.com',
      'evil.com\nreturn "DIRECT"',
      'evil.com?x=1',
    ];
    for (final domain in badDomains) {
      expect(
        () => generator.generate(PacConfig(customProxyDomains: [domain])),
        throwsFormatException,
        reason: 'domain should be rejected: $domain',
      );
    }
    for (final host in [
      '999.1.1.1',
      '',
      'localhost',
      '10.0.0.1"; return "PROXY evil;',
      '10.0.0.1\n',
    ]) {
      expect(
        () => generator.generate(PacConfig(proxyHost: host)),
        throwsFormatException,
        reason: 'host should be rejected: $host',
      );
    }
    for (final port in [0, 70000, -1]) {
      expect(
        () => generator.generate(PacConfig(proxyPort: port)),
        throwsFormatException,
        reason: 'port should be rejected: $port',
      );
    }
  });

  test('missing template markers fail loudly', () {
    const broken = PacGenerator(template: 'function FindProxyForURL(){}');
    expect(() => broken.generate(const PacConfig()), throwsFormatException);
  });

  test('PacConfig json round-trip preserves all fields', () {
    const config = PacConfig(
      proxyHost: '10.20.30.40',
      proxyPort: 12080,
      fullTunnelMode: true,
      aiGeoLeakGuard: false,
      youtubeProxyEnabled: false,
      customProxyDomains: ['api.example.org'],
    );
    final restored = PacConfig.fromJson(config.toJson());
    expect(restored.proxyHost, '10.20.30.40');
    expect(restored.proxyPort, 12080);
    expect(restored.fullTunnelMode, isTrue);
    expect(restored.aiGeoLeakGuard, isFalse);
    expect(restored.youtubeProxyEnabled, isFalse);
    expect(restored.customProxyDomains, ['api.example.org']);
  });
}
