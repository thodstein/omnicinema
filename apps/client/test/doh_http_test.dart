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
}
