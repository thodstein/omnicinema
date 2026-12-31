import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/core/doh_http_io.dart';

void main() {
  tearDown(() {
    configureDohForTesting();
  });

  test('parseDohJson extracts public IPv4 addresses and clamps TTL', () {
    final answer = parseDohJson(
      jsonEncode({
        'Status': 0,
        'Answer': [
          {'type': 5, 'ttl': 60, 'data': 'edge.example.'},
          {'type': 1, 'ttl': 5, 'data': '93.184.216.34'},
          {'type': 1, 'ttl': 5, 'data': '93.184.216.34'},
          {'type': 1, 'ttl': 5, 'data': '127.0.0.1'},
          {'type': 1, 'ttl': 5, 'data': '10.0.0.7'},
          {'type': 1, 'ttl': 5, 'data': '100.64.1.2'},
        ],
      }),
    );
    expect(answer.addresses.map((a) => a.address), ['93.184.216.34']);
    expect(answer.ttl, const Duration(seconds: 30));
  });

  test('LAN/local names bypass DoH', () {
    expect(isLocalDohName('my-pc.local'), isTrue);
    expect(isLocalDohName('desktop'), isTrue);
    expect(isLocalDohName('hub.lan'), isTrue);
    expect(isLocalDohName('host.docker.internal'), isTrue);
    expect(isLocalDohName('example.com'), isFalse);
  });

  test('parseDohJson rejects error status and empty answers', () {
    expect(
      () => parseDohJson(jsonEncode({'Status': 3, 'Answer': []})),
      throwsFormatException,
    );
    expect(
      () => parseDohJson(
        jsonEncode({
          'Status': 0,
          'Answer': [
            {'type': 1, 'ttl': 60, 'data': '127.0.0.1'},
          ],
        }),
      ),
      throwsFormatException,
    );
    expect(() => parseDohJson('not-json'), throwsFormatException);
  });

  test(
    'DoH connection factory resolves fake host through DoH and caches',
    () async {
      var dohRequests = 0;
      final dohServer = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      dohServer.listen((request) async {
        dohRequests++;
        expect(request.uri.queryParameters['type'], 'A');
        expect(request.uri.queryParameters['name'], 'poisoned.example');
        request.response.headers.contentType = ContentType.json;
        request.response.write(
          jsonEncode({
            'Status': 0,
            'Answer': [
              {'type': 1, 'ttl': 120, 'data': '127.0.0.1'},
            ],
          }),
        );
        await request.response.close();
      });
      final origin = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      origin.listen((request) async {
        request.response.write(
          'ok:${request.headers.host}:${request.uri.path}',
        );
        await request.response.close();
      });
      addTearDown(() async {
        await dohServer.close(force: true);
        await origin.close(force: true);
      });

      configureDohForTesting(
        endpoints: ['http://127.0.0.1:${dohServer.port}/dns-query'],
        allowPrivateAnswers: true,
      );
      final client = HttpClient()
        ..connectionFactory = createDohConnectionFactory()
        ..findProxy = ((_) => 'DIRECT');
      addTearDown(() => client.close(force: true));

      for (var i = 0; i < 2; i++) {
        final request = await client.getUrl(
          Uri.parse('http://poisoned.example:${origin.port}/ping'),
        );
        final response = await request.close();
        final body = await response.transform(utf8.decoder).join();
        expect(
          body,
          'ok:poisoned.example:/ping',
          reason: 'request $i must reach the resolved local origin',
        );
      }
      expect(dohRequests, 1, reason: 'second connection must use DNS cache');
    },
  );

  test('IP literal connections bypass DoH', () async {
    final origin = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    origin.listen((request) async {
      request.response.write('direct');
      await request.response.close();
    });
    addTearDown(() => origin.close(force: true));

    configureDohForTesting(
      endpoints: ['http://127.0.0.1:1/unreachable'],
      allowPrivateAnswers: true,
    );
    final client = HttpClient()
      ..connectionFactory = createDohConnectionFactory()
      ..findProxy = ((_) => 'DIRECT');
    addTearDown(() => client.close(force: true));
    final request = await client.getUrl(
      Uri.parse('http://127.0.0.1:${origin.port}/'),
    );
    final response = await request.close();
    expect(await response.transform(utf8.decoder).join(), 'direct');
  });

  group('runtime HTTP proxy', () {
    test('parses http://host:port and builds findProxy directives', () {
      setRuntimeHttpProxy('http://127.0.0.1:20808');
      expect(runtimeHttpProxy, 'http://127.0.0.1:20808');
      expect(
        runtimeProxyDirective(Uri.parse('https://www.youtube.com/watch?v=1')),
        'PROXY 127.0.0.1:20808',
      );
      expect(
        runtimeProxyDirective(
          Uri.parse('http://image.tmdb.org/t/p/w500/poster.jpg'),
        ),
        'PROXY 127.0.0.1:20808',
      );
      // Loopback and LAN/local targets always stay direct.
      expect(
        runtimeProxyDirective(Uri.parse('http://127.0.0.1:8090/stream')),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('http://localhost:8080/api/v1/health')),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('http://192.168.1.10:8080/')),
        'DIRECT',
      );
      expect(runtimeProxyDirective(Uri.parse('http://hub.lan/api')), 'DIRECT');
      expect(runtimeProxyDirective(Uri.parse('http://my-pc.local/')), 'DIRECT');
      expect(
        runtimeProxyDirective(Uri.parse('http://torrserver:8090/')),
        'DIRECT',
      );
      // IPv4-mapped IPv6 literals follow the embedded IPv4 rules.
      expect(runtimeProxyDirective(Uri.parse('http://[::1]:8080/')), 'DIRECT');
      expect(
        runtimeProxyDirective(
          Uri.parse('http://[::ffff:127.0.0.1]:8090/stream'),
        ),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('http://[::ffff:192.168.1.10]:8080/')),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('http://[::ffff:10.0.0.5]:8080/')),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('http://[::ffff:169.254.1.2]:8080/')),
        'DIRECT',
      );
      expect(
        runtimeProxyDirective(Uri.parse('https://[::ffff:8.8.8.8]/video')),
        'PROXY 127.0.0.1:20808',
      );
      expect(
        runtimeProxyDirective(Uri.parse('https://[::ffff:93.184.216.34]/v')),
        'PROXY 127.0.0.1:20808',
      );
      setRuntimeHttpProxy(null);
      expect(runtimeHttpProxy, isNull);
      expect(
        runtimeProxyDirective(Uri.parse('https://www.youtube.com/')),
        'DIRECT',
      );
    });

    test('rejects invalid proxy URLs and clears state', () {
      const invalid = <String>[
        '',
        '   ',
        '127.0.0.1:8080',
        'socks5://127.0.0.1:1080',
        'http://:8080',
        'http://127.0.0.1',
        'http://127.0.0.1:0',
        'http://127.0.0.1:70000',
        'http://user:pass@127.0.0.1:8080',
        'http://127.0.0.1:8080/path',
      ];
      for (final bad in invalid) {
        setRuntimeHttpProxy('http://127.0.0.1:20808');
        setRuntimeHttpProxy(bad);
        expect(runtimeHttpProxy, isNull, reason: 'must reject "$bad"');
        expect(
          runtimeProxyDirective(Uri.parse('https://www.youtube.com/')),
          'DIRECT',
          reason: 'no proxy after rejecting "$bad"',
        );
      }
    });

    test(
      'installed HttpClient routes public requests via proxy, loopback direct',
      () async {
        final proxyHits = <String>[];
        final proxy = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        proxy.listen((request) async {
          proxyHits.add(request.uri.toString());
          request.response.write('via-proxy');
          await request.response.close();
        });
        final originHits = <String>[];
        final origin = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        origin.listen((request) async {
          originHits.add(request.uri.path);
          request.response.write('direct');
          await request.response.close();
        });
        addTearDown(() async {
          setRuntimeHttpProxy(null);
          await proxy.close(force: true);
          await origin.close(force: true);
        });

        installDohHttpOverrides();
        setRuntimeHttpProxy('http://127.0.0.1:${proxy.port}');
        final client = HttpClient();
        addTearDown(() => client.close(force: true));

        final proxied = await client.getUrl(
          Uri.parse('http://public.example:${origin.port}/via'),
        );
        final proxiedResponse = await proxied.close();
        expect(
          await proxiedResponse.transform(utf8.decoder).join(),
          'via-proxy',
        );
        expect(proxyHits, hasLength(1));

        final local = await client.getUrl(
          Uri.parse('http://127.0.0.1:${origin.port}/local'),
        );
        final localResponse = await local.close();
        expect(await localResponse.transform(utf8.decoder).join(), 'direct');
        expect(originHits, ['/local']);
      },
    );
  });
}
