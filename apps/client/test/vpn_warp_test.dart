import 'dart:convert';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/features/vpn/vpn_warp.dart';
import 'package:omnicinema/features/vpn/vpn_warp_probe.dart';

List<int> _hex(String value) {
  final result = <int>[];
  for (var index = 0; index < value.length; index += 2) {
    result.add(int.parse(value.substring(index, index + 2), radix: 16));
  }
  return result;
}

String _toHex(List<int> bytes) =>
    bytes.map((byte) => byte.toRadixString(16).padLeft(2, '0')).join();

String? _findHeader(Map<String, String> headers, String name) {
  for (final entry in headers.entries) {
    if (entry.key.toLowerCase() == name.toLowerCase()) return entry.value;
  }
  return null;
}

Map<String, dynamic> _responseMap({
  String ipv4 = '172.16.0.2',
  String ipv6 = '2606:4700:110:8a36:df92:102a:9602:fa18',
  String peerKey = warpPeerPublicKey,
  String clientId = 'AAAABBBBCCCCDDDD',
  bool clientIdInConfig = false,
}) {
  final config = <String, dynamic>{
    'interface': <String, dynamic>{
      'addresses': <String, dynamic>{'v4': ipv4, 'v6': ipv6},
    },
    'peers': <Object?>[
      <String, dynamic>{'public_key': peerKey},
    ],
  };
  if (clientIdInConfig) {
    config['client_id'] = clientId;
  }
  return <String, dynamic>{
    'id': 'test-id',
    if (!clientIdInConfig) 'client_id': clientId,
    'config': config,
  };
}

String _responseJson({
  String ipv4 = '172.16.0.2',
  String ipv6 = '2606:4700:110:8a36:df92:102a:9602:fa18',
  String peerKey = warpPeerPublicKey,
  String clientId = 'AAAABBBBCCCCDDDD',
  bool clientIdInConfig = false,
}) => jsonEncode(
  _responseMap(
    ipv4: ipv4,
    ipv6: ipv6,
    peerKey: peerKey,
    clientId: clientId,
    clientIdInConfig: clientIdInConfig,
  ),
);

void main() {
  group('X25519', () {
    test('matches RFC 7748 section 6.1 test vector', () async {
      final alicePrivate = _hex(
        '77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a',
      );
      final alicePublic = _hex(
        '8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a',
      );
      final bobPrivate = _hex(
        '5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb',
      );
      final bobPublic = _hex(
        'de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f',
      );
      final shared = _hex(
        '4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742',
      );

      expect(
        _toHex(await WarpX25519.publicKeyFromPrivate(alicePrivate)),
        _toHex(alicePublic),
      );
      expect(
        _toHex(await WarpX25519.publicKeyFromPrivate(bobPrivate)),
        _toHex(bobPublic),
      );
      expect(
        _toHex(await WarpX25519.sharedSecret(alicePrivate, bobPublic)),
        _toHex(shared),
      );
      expect(
        _toHex(await WarpX25519.sharedSecret(bobPrivate, alicePublic)),
        _toHex(shared),
      );
    });

    test(
      'generated keys are 32 bytes, clamped and agree on shared secret',
      () async {
        final alice = await WarpX25519.generateKeyPair(random: Random(1));
        final bob = await WarpX25519.generateKeyPair(random: Random(2));
        expect(alice.privateKey, hasLength(32));
        expect(alice.publicKey, hasLength(32));
        expect(alice.privateKey[0] & 7, 0);
        expect(alice.privateKey[31] & 64, 64);
        expect(alice.privateKey[31] & 128, 0);
        expect(alice.publicKey.every((byte) => byte == 0), isFalse);
        final sharedAlice = await WarpX25519.sharedSecret(
          alice.privateKey,
          bob.publicKey,
        );
        final sharedBob = await WarpX25519.sharedSecret(
          bob.privateKey,
          alice.publicKey,
        );
        expect(_toHex(sharedAlice), _toHex(sharedBob));
        final pair = await WarpX25519.keyPairFromSeed(List<int>.filled(32, 7));
        expect(
          await WarpX25519.publicKeyFromPrivate(pair.privateKey),
          pair.publicKey,
        );
      },
    );

    test('rejects invalid key lengths', () async {
      await expectLater(
        () => WarpX25519.publicKeyFromPrivate(List<int>.filled(16, 1)),
        throwsArgumentError,
      );
      await expectLater(
        () => WarpX25519.sharedSecret(
          List<int>.filled(32, 1),
          List<int>.filled(31, 1),
        ),
        throwsArgumentError,
      );
    });
  });

  group('AmneziaPreset', () {
    test('generated presets stay within WARP ranges', () {
      final presets = [
        for (var seed = 0; seed < 100; seed++)
          AmneziaPreset.generate(random: Random(seed)),
      ];
      for (final preset in presets) {
        expect(preset.jc, inInclusiveRange(3, 6));
        expect(preset.jmin, inInclusiveRange(40, 60));
        expect(preset.jmax, inInclusiveRange(80, 120));
        expect(preset.jmin, lessThan(preset.jmax));
        expect(preset.s1, 0);
        expect(preset.s2, 0);
        expect([preset.h1, preset.h2, preset.h3, preset.h4], [1, 2, 3, 4]);
        expect(preset.validate(), isEmpty);
      }
      expect(presets.map((preset) => preset.jc).toSet().length, greaterThan(1));
    });

    test('validation rejects incompatible presets and json round-trips', () {
      expect(const AmneziaPreset(s1: 1).validate(), isNotEmpty);
      expect(const AmneziaPreset(jc: 7).validate(), isNotEmpty);
      expect(const AmneziaPreset(jmin: 60, jmax: 60).validate(), isNotEmpty);
      expect(
        () => const AmneziaPreset(h1: 4).requireValid(),
        throwsFormatException,
      );
      const preset = AmneziaPreset(jc: 5, jmin: 50, jmax: 100);
      expect(AmneziaPreset.fromJson(preset.toJson()), preset);
    });
  });

  group('CloudflareWarpRegistrar', () {
    test('parses registration response and derives reserved bytes', () {
      final registration = CloudflareWarpRegistrar.parseRegistrationResponse(
        json: _responseJson(),
        privateKeyBase64: 'test-private-key',
        publicKeyBase64: 'test-public-key',
      );
      expect(registration.privateKeyBase64, 'test-private-key');
      expect(registration.publicKeyBase64, 'test-public-key');
      expect(registration.ipv4Address, '172.16.0.2');
      expect(
        registration.ipv6Address,
        '2606:4700:110:8a36:df92:102a:9602:fa18',
      );
      expect(registration.peerPublicKey, warpPeerPublicKey);
      expect(registration.clientIdBase64, 'AAAABBBBCCCCDDDD');
      expect(registration.reserved, [0, 0, 0]);
    });

    test('reads client_id from config section', () {
      final json = _responseJson(clientIdInConfig: true, ipv6: '2606:4700::1');
      final registration = CloudflareWarpRegistrar.parseRegistrationResponse(
        json: json,
        privateKeyBase64: 'a',
        publicKeyBase64: 'b',
      );
      expect(registration.clientIdBase64, 'AAAABBBBCCCCDDDD');
      expect(registration.reserved, [0, 0, 0]);
      expect(registration.ipv6Address, '2606:4700::1');
    });

    test('reserved bytes support url-safe base64 and unsigned values', () {
      final bytes = <int>[0x00, 0xAB, 0xFF, 0x10];
      final standard = base64Encode(bytes);
      expect(CloudflareWarpRegistrar.reservedFromClientId(standard), [
        0,
        171,
        255,
      ]);
      final urlSafe = base64UrlEncode(bytes).replaceAll('=', '');
      expect(urlSafe, isNot(contains('+')));
      expect(urlSafe, isNot(contains('/')));
      expect(CloudflareWarpRegistrar.reservedFromClientId(urlSafe), [
        0,
        171,
        255,
      ]);
    });

    test('reserved bytes reject empty, short, invalid and oversized ids', () {
      for (final value in ['', '   ', 'AAA=', 'AA==', 'AQ==']) {
        expect(
          () => CloudflareWarpRegistrar.reservedFromClientId(value),
          throwsA(isA<WarpRegistrationException>()),
          reason: 'should reject "$value"',
        );
      }
      final tooLong = 'A' * 129;
      expect(
        () => CloudflareWarpRegistrar.reservedFromClientId(tooLong),
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            allOf(contains('слишком длинный'), isNot(contains(tooLong))),
          ),
        ),
      );
      const invalid = 'LEAK_MARKER_not_base64@@@';
      expect(
        () => CloudflareWarpRegistrar.reservedFromClientId(invalid),
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            allOf(contains('base64'), isNot(contains('LEAK_MARKER'))),
          ),
        ),
      );
      expect(
        () => CloudflareWarpRegistrar.parseRegistrationResponse(
          json: _responseJson(clientId: 'AAA='),
          privateKeyBase64: 'a',
          publicKeyBase64: 'b',
        ),
        throwsA(isA<WarpRegistrationException>()),
      );
    });

    test(
      'peer public key accepts flexible base64 and normalizes to 32 bytes',
      () {
        final urlSafe = warpPeerPublicKey
            .replaceAll('+', '-')
            .replaceAll('/', '_')
            .replaceAll('=', '');
        expect(urlSafe, isNot(contains('+')));
        expect(urlSafe, isNot(contains('/')));
        expect(urlSafe, isNot(contains('=')));
        final registration = CloudflareWarpRegistrar.parseRegistrationResponse(
          json: _responseJson(peerKey: urlSafe),
          privateKeyBase64: 'a',
          publicKeyBase64: 'b',
        );
        expect(registration.peerPublicKey, warpPeerPublicKey);
        expect(registration.peerPublicKey.length, 44);
      },
    );

    test(
      'rejects invalid or missing peer public key without leaking value',
      () {
        final badKeys = <String>[
          '',
          '   ',
          'LEAK_MARKER@@@',
          base64Encode(List<int>.filled(31, 0)),
          base64Encode(List<int>.filled(33, 0)),
          'A' * 65,
        ];
        for (final key in badKeys) {
          expect(
            () => CloudflareWarpRegistrar.parseRegistrationResponse(
              json: _responseJson(peerKey: key),
              privateKeyBase64: 'a',
              publicKeyBase64: 'b',
            ),
            throwsA(
              isA<WarpRegistrationException>().having(
                (e) => e.message,
                'message',
                key.trim().isEmpty || key.length > 32
                    ? isNot(contains('LEAK_MARKER'))
                    : isNot(contains(key.trim())),
              ),
            ),
          );
        }
      },
    );

    test(
      'rejects invalid IPv4 and IPv6 addresses without DNS resolution',
      () async {
        const badV4 = [
          '',
          '   ',
          '999.1.1.1',
          '172.16.0',
          '172.16.0.2/32',
          '172.16.0.256',
          'example.com',
        ];
        for (final ipv4 in badV4) {
          expect(
            () => CloudflareWarpRegistrar.parseRegistrationResponse(
              json: _responseJson(ipv4: ipv4),
              privateKeyBase64: 'a',
              publicKeyBase64: 'b',
            ),
            throwsA(
              isA<WarpRegistrationException>().having(
                (e) => e.message,
                'message',
                ipv4.trim().isEmpty
                    ? contains('IPv4')
                    : allOf(contains('IPv4'), isNot(contains(ipv4.trim()))),
              ),
            ),
          );
        }
        const badV6 = [
          '',
          '   ',
          '2606:4700:::1',
          '2606:4700:110:8a36:df92:102a:9602:fa18:1',
          '2606:4700:110:8a36:df92:102a:9602',
          '2606:4700:110:8a36:df92:102a:9602:fa18/128',
          '2606:4700:110:8a36:df92:102a:9602:zzzz',
          'example.com',
          '2606:4700::1%eth0',
          '[2606:4700::1]',
          '2606:4700:110:8a36:df92:102a:9602:192.0.2.999',
        ];
        for (final ipv6 in badV6) {
          expect(
            () => CloudflareWarpRegistrar.parseRegistrationResponse(
              json: _responseJson(ipv6: ipv6),
              privateKeyBase64: 'a',
              publicKeyBase64: 'b',
            ),
            throwsA(
              isA<WarpRegistrationException>().having(
                (e) => e.message,
                'message',
                ipv6.trim().isEmpty
                    ? contains('IPv6')
                    : allOf(contains('IPv6'), isNot(contains(ipv6.trim()))),
              ),
            ),
          );
        }
        final compressed = CloudflareWarpRegistrar.parseRegistrationResponse(
          json: _responseJson(ipv6: '2606:4700::1'),
          privateKeyBase64: 'a',
          publicKeyBase64: 'b',
        );
        expect(compressed.ipv6Address, '2606:4700::1');
        final embedded = CloudflareWarpRegistrar.parseRegistrationResponse(
          json: _responseJson(ipv6: '::ffff:192.0.2.1'),
          privateKeyBase64: 'a',
          publicKeyBase64: 'b',
        );
        expect(embedded.ipv6Address, '::ffff:192.0.2.1');
      },
    );

    test(
      'malformed registration responses fail without leaking body',
      () async {
        final malformed = <String>[
          '',
          '   ',
          '{not json',
          '{}',
          '{"config":[]}',
          '{"config":{}}',
          '{"config":{"interface":{}}}',
          jsonEncode({
            'config': {
              'interface': {'addresses': <String, dynamic>{}},
              'peers': [
                {'public_key': warpPeerPublicKey},
              ],
            },
            'client_id': 'AAAABBBBCCCCDDDD',
          }),
          jsonEncode({
            'config': {
              'interface': {
                'addresses': {'v4': '172.16.0.2', 'v6': '2606:4700::1'},
              },
              'peers': <Object?>[],
            },
            'client_id': 'AAAABBBBCCCCDDDD',
          }),
          jsonEncode({
            'config': {
              'interface': {
                'addresses': {'v4': '172.16.0.2', 'v6': '2606:4700::1'},
              },
              'peers': [
                {'public_key': warpPeerPublicKey},
              ],
            },
          }),
          jsonEncode({
            'config': {
              'interface': {
                'addresses': {'v4': 172, 'v6': '2606:4700::1'},
              },
              'peers': [
                {'public_key': warpPeerPublicKey},
              ],
            },
            'client_id': 'AAAABBBBCCCCDDDD',
          }),
        ];
        for (final payload in malformed) {
          await expectLater(
            () async {
              CloudflareWarpRegistrar.parseRegistrationResponse(
                json: payload,
                privateKeyBase64: 'a',
                publicKeyBase64: 'b',
              );
            },
            throwsA(isA<WarpRegistrationException>()),
            reason: 'should fail: $payload',
          );
        }
        await expectLater(
          () async {
            CloudflareWarpRegistrar.parseRegistrationResponse(
              json: '{broken BODY_LEAK_MARKER_42',
              privateKeyBase64: 'a',
              publicKeyBase64: 'b',
            );
          },
          throwsA(
            isA<WarpRegistrationException>().having(
              (e) => e.message,
              'message',
              allOf(contains('JSON'), isNot(contains('BODY_LEAK_MARKER_42'))),
            ),
          ),
        );
        final oversized = 'x' * (64 * 1024 + 1);
        await expectLater(
          () async {
            CloudflareWarpRegistrar.parseRegistrationResponse(
              json: oversized,
              privateKeyBase64: 'a',
              publicKeyBase64: 'b',
            );
          },
          throwsA(
            isA<WarpRegistrationException>().having(
              (e) => e.message,
              'message',
              contains('слишком большой'),
            ),
          ),
        );
      },
    );

    test(
      'sends Cloudflare Client API request and builds warp config',
      () async {
        http.Request? captured;
        final client = MockClient((request) async {
          captured = request;
          return http.Response(_responseJson(), 200);
        });
        final sleeps = <Duration>[];
        final registrar = CloudflareWarpRegistrar(
          httpClient: client,
          random: Random(1),
          now: () => DateTime.utc(2023, 11, 14, 22, 13, 20, 123),
          sleep: (duration) async => sleeps.add(duration),
        );
        final registration = await registrar.register();
        expect(sleeps, isEmpty);
        expect(captured, isNotNull);
        expect(captured!.method, 'POST');
        expect(captured!.url.toString(), warpRegistrationUrl);
        expect(
          captured!.url.toString(),
          'https://api.cloudflareclient.com/v0a5641/reg',
        );
        expect(
          _findHeader(captured!.headers, 'CF-Client-Version'),
          warpClientVersion,
        );
        expect(
          _findHeader(captured!.headers, 'CF-Client-Version'),
          'a-6.38.9-5641',
        );
        expect(
          _findHeader(captured!.headers, 'User-Agent'),
          '1.1.1.1/6.38.9-5641 (Android 16.0.0)',
        );
        expect(
          _findHeader(captured!.headers, 'content-type')?.toLowerCase(),
          contains('application/json'),
        );

        final payload = jsonDecode(captured!.body) as Map<String, dynamic>;
        expect(payload.keys.toSet(), {
          'key',
          'install_id',
          'fcm_token',
          'tos',
          'model',
          'serial_number',
          'locale',
          'os_version',
          'key_type',
          'tunnel_type',
        });
        expect(payload.values.every((value) => value is String), isTrue);
        expect(payload['install_id'], '');
        expect(payload['fcm_token'], '');
        expect(payload['tos'], '2023-11-14T22:13:20Z');
        expect(payload['model'], 'Android');
        expect(payload['serial_number'], '');
        expect(payload['locale'], 'en_US');
        expect(payload['os_version'], '16');
        expect(payload['key_type'], 'curve25519');
        expect(payload['tunnel_type'], 'wireguard');

        final keyBase64 = payload['key'] as String;
        expect(keyBase64.length, 44);
        final publicBytes = base64Decode(keyBase64);
        final privateBytes = base64Decode(registration.privateKeyBase64);
        expect(publicBytes, hasLength(32));
        expect(privateBytes, hasLength(32));
        expect(registration.publicKeyBase64, keyBase64);
        expect(privateBytes[0] & 7, 0);
        expect(privateBytes[31] & 64, 64);
        expect(privateBytes[31] & 128, 0);
        expect(
          await WarpX25519.publicKeyFromPrivate(privateBytes),
          publicBytes,
        );
        expect(registration.privateKeyBase64.length, 44);
        expect(registration.publicKeyBase64.length, 44);
        expect(registration.reserved, hasLength(3));

        final warp = registration.toWarpConfig();
        expect(warp.privateKeyBase64, registration.privateKeyBase64);
        expect(warp.ipv6Address, registration.ipv6Address);
        expect(warp.peerPublicKey, registration.peerPublicKey);
        expect(warp.reserved, [0, 0, 0]);
        expect(warp.server, warpDefaultEndpointHost);
        expect(warp.serverPort, warpDefaultEndpointPort);
        expect(warp.validate(), isEmpty);
      },
    );

    test(
      'HTTP 429 is retried twice with backoff and never leaks body',
      () async {
        var calls = 0;
        final client = MockClient((request) async {
          calls++;
          return http.Response('{"error":"BODY_LEAK_MARKER"}', 429);
        });
        final sleeps = <Duration>[];
        final registrar = CloudflareWarpRegistrar(
          httpClient: client,
          random: Random(1),
          sleep: (duration) async => sleeps.add(duration),
        );
        await expectLater(
          registrar.register,
          throwsA(
            isA<WarpRegistrationException>().having(
              (error) => error.message,
              'message',
              allOf(contains('HTTP 429'), isNot(contains('BODY_LEAK_MARKER'))),
            ),
          ),
        );
        expect(calls, 3);
        expect(sleeps, [Duration(seconds: 1), Duration(seconds: 2)]);
      },
    );

    test('HTTP 429 and 500 are retried and recover', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        if (calls == 1) return http.Response('{}', 429);
        if (calls == 2) return http.Response('{}', 500);
        return http.Response(_responseJson(), 200);
      });
      final sleeps = <Duration>[];
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async => sleeps.add(duration),
      );
      final registration = await registrar.register();
      expect(calls, 3);
      expect(sleeps, [Duration(seconds: 1), Duration(seconds: 2)]);
      expect(registration.ipv4Address, '172.16.0.2');
    });

    test('HTTP 500 is retried and bounded without leaking body', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        return http.Response('{"error":"BODY_LEAK_MARKER"}', 500);
      });
      final sleeps = <Duration>[];
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async => sleeps.add(duration),
      );
      await expectLater(
        registrar.register,
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            allOf(contains('HTTP 500'), isNot(contains('BODY_LEAK_MARKER'))),
          ),
        ),
      );
      expect(calls, 3);
      expect(sleeps, [Duration(seconds: 1), Duration(seconds: 2)]);
    });

    test('HTTP 400 is not retried and never leaks body', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        return http.Response('{"error":"BODY_LEAK_MARKER"}', 400);
      });
      final sleeps = <Duration>[];
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async => sleeps.add(duration),
      );
      await expectLater(
        registrar.register,
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            allOf(contains('HTTP 400'), isNot(contains('BODY_LEAK_MARKER'))),
          ),
        ),
      );
      expect(calls, 1);
      expect(sleeps, isEmpty);
    });

    test('network errors are retried and recover', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        if (calls < 3) {
          throw http.ClientException('connection reset NET_ERROR_MARKER');
        }
        return http.Response(_responseJson(), 200);
      });
      final sleeps = <Duration>[];
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async => sleeps.add(duration),
      );
      final registration = await registrar.register();
      expect(calls, 3);
      expect(sleeps, [Duration(seconds: 1), Duration(seconds: 2)]);
      expect(registration.ipv4Address, '172.16.0.2');
    });

    test('network errors exhaust retries with generic message', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        throw Exception('connection reset NET_ERROR_MARKER');
      });
      final sleeps = <Duration>[];
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async => sleeps.add(duration),
      );
      await expectLater(
        registrar.register,
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            allOf(
              contains('сетевая ошибка'),
              isNot(contains('NET_ERROR_MARKER')),
            ),
          ),
        ),
      );
      expect(calls, 3);
      expect(sleeps, [Duration(seconds: 1), Duration(seconds: 2)]);
    });

    test('oversized HTTP response is rejected without retry', () async {
      var calls = 0;
      final client = MockClient((request) async {
        calls++;
        return http.Response('x' * (64 * 1024 + 1), 200);
      });
      final registrar = CloudflareWarpRegistrar(
        httpClient: client,
        random: Random(1),
        sleep: (duration) async {},
      );
      await expectLater(
        registrar.register,
        throwsA(
          isA<WarpRegistrationException>().having(
            (error) => error.message,
            'message',
            contains('слишком большой'),
          ),
        ),
      );
      expect(calls, 1);
    });
  });

  group('WarpConfig', () {
    test('validates fields and serializes draft data', () async {
      final privateKey = base64Encode(List<int>.filled(32, 7));
      final publicKey = base64Encode(List<int>.filled(32, 8));
      final config = WarpConfig(
        privateKeyBase64: privateKey,
        publicKeyBase64: publicKey,
        peerPublicKey: warpPeerPublicKey,
        ipv4Address: '172.16.0.2',
        ipv6Address: '2606:4700::1',
        reserved: const [1, 2, 3],
      );
      expect(config.validate(), isEmpty);
      final restored = WarpConfig.fromJson(config.toJson());
      expect(restored.privateKeyBase64, privateKey);
      expect(restored.peerPublicKey, warpPeerPublicKey);
      expect(restored.reserved, [1, 2, 3]);
      expect(restored.preset, const AmneziaPreset());
      expect(restored.server, warpDefaultEndpointHost);
      expect(restored.serverPort, warpDefaultEndpointPort);

      expect(
        config.copyWith(ipv4Address: '999.1.1.1').validate(),
        contains('Некорректный IPv4-адрес WARP'),
      );
      expect(
        config.copyWith(reserved: const [1, 2]).validate(),
        contains('reserved должен состоять из 3 байт'),
      );
      expect(
        config.copyWith(serverPort: 0).validate(),
        contains('Некорректный порт WARP endpoint'),
      );
      expect(
        config.copyWith(preset: const AmneziaPreset(s1: 1)).validate(),
        isNotEmpty,
      );
    });
  });

  group('WARP probe payload', () {
    test('builds a 148-byte datagram with 01 00 00 00 prefix', () {
      final payload = buildWarpProbePayload(random: Random(1));
      expect(payload, hasLength(148));
      expect(payload.sublist(0, 4), [1, 0, 0, 0]);
      final other = buildWarpProbePayload(random: Random(2));
      expect(other.sublist(4), isNot(payload.sublist(4)));
    });
  });
}
