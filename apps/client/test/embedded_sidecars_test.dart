import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/core/embedded_sidecars.dart';
import 'package:path/path.dart' as p;

void main() {
  group('TorrServer sidecar helpers', () {
    test('respects external TORRSERVER_URL', () {
      expect(externalTorrServerUrl(const {'TORRSERVER_URL': ' '}), isNull);
      expect(externalTorrServerUrl(const {}), isNull);
      expect(
        externalTorrServerUrl(const {
          'TORRSERVER_URL': ' http://192.168.1.5:8090 ',
        }),
        'http://192.168.1.5:8090',
      );
      expect(shouldStartTorrServerSidecar(externalUrl: null), isTrue);
      expect(shouldStartTorrServerSidecar(externalUrl: ''), isTrue);
      expect(shouldStartTorrServerSidecar(externalUrl: '  '), isTrue);
      expect(
        shouldStartTorrServerSidecar(externalUrl: 'http://127.0.0.1:8090'),
        isFalse,
      );
    });

    test('binary names match official release assets per platform', () {
      expect(torrServerBinaryNames('windows'), const [
        'TorrServer-windows-amd64.exe',
        'torrserver.exe',
      ]);
      expect(torrServerBinaryNames('linux'), const [
        'TorrServer-linux-amd64',
        'TorrServer-linux-arm64',
      ]);
      expect(torrServerBinaryNames('linux', architecture: 'arm64'), const [
        'TorrServer-linux-arm64',
        'TorrServer-linux-amd64',
      ]);
      expect(torrServerBinaryNames('macos'), const [
        'TorrServer-darwin-amd64',
        'TorrServer-darwin-arm64',
      ]);
      expect(torrServerBinaryNames('macos', architecture: 'arm64'), const [
        'TorrServer-darwin-arm64',
        'TorrServer-darwin-amd64',
      ]);
      expect(torrServerBinaryNames('android'), isEmpty);
    });

    test('binary candidates prefer override, then exe dir and hub subdir', () {
      final candidates = torrServerBinaryCandidates(
        overridePath: ' /custom/torr.exe ',
        executionDir: 'app',
        platform: 'windows',
      );
      expect(candidates, [
        '/custom/torr.exe',
        p.join('app', 'TorrServer-windows-amd64.exe'),
        p.join('app', 'torrserver.exe'),
        p.join('app', 'hub', 'TorrServer-windows-amd64.exe'),
        p.join('app', 'hub', 'torrserver.exe'),
      ]);

      final withoutOverride = torrServerBinaryCandidates(
        executionDir: 'app',
        platform: 'linux',
        architecture: 'arm64',
      );
      expect(withoutOverride, [
        p.join('app', 'TorrServer-linux-arm64'),
        p.join('app', 'TorrServer-linux-amd64'),
        p.join('app', 'hub', 'TorrServer-linux-arm64'),
        p.join('app', 'hub', 'TorrServer-linux-amd64'),
      ]);
    });

    test('builds launch arguments and loopback URL', () {
      expect(torrServerArguments(port: 18099, dataDir: r'C:\data\ts'), [
        '--ip',
        '127.0.0.1',
        '--port',
        '18099',
        '--path',
        r'C:\data\ts',
      ]);
      expect(loopbackUrl(8095), 'http://127.0.0.1:8095');
      expect(sidecarEnvironment(torrServerUrl: 'http://127.0.0.1:18099'), {
        'TORRSERVER_URL': 'http://127.0.0.1:18099',
      });
      expect(sidecarEnvironment(torrServerUrl: null), isEmpty);
      expect(sidecarEnvironment(torrServerUrl: ' '), isEmpty);
      expect(
        sidecarEnvironment(
          torrServerUrl: 'http://127.0.0.1:18099',
          pocketBaseUrl: 'http://127.0.0.1:8095',
        ),
        {
          'TORRSERVER_URL': 'http://127.0.0.1:18099',
          'POCKETBASE_URL': 'http://127.0.0.1:8095',
        },
      );
      expect(sidecarEnvironment(pocketBaseUrl: ' http://127.0.0.1:8095 '), {
        'POCKETBASE_URL': 'http://127.0.0.1:8095',
      });
      expect(sidecarEnvironment(pocketBaseUrl: ' '), isEmpty);
      expect(sidecarEnvironment(pocketBaseUrl: null), isEmpty);
    });

    test('settings request and RAM hardening preserve the full object', () {
      expect(jsonEncode(torrServerSettingsRequest('get')), '{"action":"get"}');
      final source = <String, dynamic>{
        'CacheSize': 67108864,
        'EnableBonjour': true,
        'EnableLPD': true,
        'UseDisk': true,
        'TorrentsSavePath': r'C:\cache',
        'ConnectionsLimit': 25,
      };
      final hardened = hardenTorrServerSettings(source);
      expect(hardened['EnableBonjour'], isFalse);
      expect(hardened['EnableLPD'], isFalse);
      expect(hardened['UseDisk'], isFalse);
      expect(hardened['TorrentsSavePath'], '');
      expect(hardened['CacheSize'], 67108864);
      expect(hardened['ConnectionsLimit'], 25);
      expect(source['EnableBonjour'], isTrue);
      expect(source['UseDisk'], isTrue);
      expect(isHardenedTorrServerSettings(hardened), isTrue);
      expect(isHardenedTorrServerSettings(source), isFalse);
      expect(isHardenedTorrServerSettings({'EnableBonjour': false}), isFalse);

      final request = torrServerSettingsRequest('set', sets: hardened);
      expect(request['action'], 'set');
      expect(request['sets'], same(hardened));
      expect(jsonEncode(request), contains('"action":"set"'));
      expect(jsonEncode(request), contains('"TorrentsSavePath":""'));
    });
  });

  group('Desktop sidecars state file', () {
    test('serializes and parses torrserver/pocketbase pids and ports', () {
      const state = DesktopSidecarState(
        torrServer: SidecarProcessInfo(pid: 1234, port: 18099),
        pocketBase: SidecarProcessInfo(pid: 5678, port: 8095),
      );
      final encoded = encodeDesktopSidecarState(state);
      expect(encoded, {
        'torrserver': {'pid': 1234, 'port': 18099},
        'pocketbase': {'pid': 5678, 'port': 8095},
      });
      expect(parseDesktopSidecarState(jsonEncode(encoded)), state);
    });

    test('reused external PocketBase records port only', () {
      const state = DesktopSidecarState(
        pocketBase: SidecarProcessInfo(port: 8095),
      );
      final encoded = encodeDesktopSidecarState(state);
      expect(encoded, {
        'pocketbase': {'port': 8095},
      });
      expect(parseDesktopSidecarState(jsonEncode(encoded)), state);
      expect(const DesktopSidecarState().isEmpty, isTrue);
      expect(encodeDesktopSidecarState(const DesktopSidecarState()), isEmpty);
      expect(parseDesktopSidecarState('{"pocketbase":{}}').isEmpty, isTrue);
    });

    test('ignores malformed or missing state', () {
      expect(parseDesktopSidecarState(null).isEmpty, isTrue);
      expect(parseDesktopSidecarState('').isEmpty, isTrue);
      expect(parseDesktopSidecarState('not json').isEmpty, isTrue);
      expect(parseDesktopSidecarState('[]').isEmpty, isTrue);
      expect(
        parseDesktopSidecarState('{"torrserver":{"pid":"bad","port":0}}')
            .isEmpty,
        isTrue,
      );
      final parsed = parseDesktopSidecarState(
        '{"torrserver":{"pid":"42","port":8090},'
        '"pocketbase":{"port":-1}}',
      );
      expect(parsed.torrServer, const SidecarProcessInfo(pid: 42, port: 8090));
      expect(parsed.pocketBase, isNull);
    });
  });

  group('PocketBase sidecar helpers', () {
    test('only starts the local sidecar for empty or loopback URLs', () {
      expect(shouldStartPocketBaseSidecar(configuredUrl: null), isTrue);
      expect(shouldStartPocketBaseSidecar(configuredUrl: ''), isTrue);
      expect(
        shouldStartPocketBaseSidecar(configuredUrl: 'http://127.0.0.1:8095'),
        isTrue,
      );
      expect(
        shouldStartPocketBaseSidecar(configuredUrl: 'http://localhost:8095'),
        isTrue,
      );
      expect(
        shouldStartPocketBaseSidecar(configuredUrl: 'https://pb.example.org'),
        isFalse,
      );
    });

    test('runtime env overrides compile-time URL', () {
      expect(
        pocketBaseConfiguredUrl(environment: const {}, compileTimeUrl: ''),
        isNull,
      );
      expect(
        pocketBaseConfiguredUrl(
          environment: const {},
          compileTimeUrl: 'http://10.0.0.2:8095',
        ),
        'http://10.0.0.2:8095',
      );
      expect(
        pocketBaseConfiguredUrl(
          environment: const {'OMNI_POCKETBASE_URL': 'http://a:1'},
          compileTimeUrl: 'http://10.0.0.2:8095',
        ),
        'http://a:1',
      );
      expect(
        pocketBaseConfiguredUrl(
          environment: const {'POCKETBASE_URL': 'http://b:2'},
          compileTimeUrl: '',
        ),
        'http://b:2',
      );
    });

    test('picks Hub PocketBase URL: external wins, else local sidecar', () {
      expect(
        embeddedHubPocketBaseUrl(
          configuredUrl: 'https://pb.example.org',
          sidecarUrl: 'http://127.0.0.1:8095',
        ),
        'https://pb.example.org',
      );
      expect(
        embeddedHubPocketBaseUrl(
          configuredUrl: null,
          sidecarUrl: 'http://127.0.0.1:8095',
        ),
        'http://127.0.0.1:8095',
      );
      expect(
        embeddedHubPocketBaseUrl(
          configuredUrl: '  ',
          sidecarUrl: 'http://127.0.0.1:8095',
        ),
        'http://127.0.0.1:8095',
      );
      // Canonical loopback URL wins over a loopback alias when sidecar is up.
      expect(
        embeddedHubPocketBaseUrl(
          configuredUrl: 'http://localhost:8095',
          sidecarUrl: 'http://127.0.0.1:8095',
        ),
        'http://127.0.0.1:8095',
      );
      // Configured loopback survives when no sidecar URL is available.
      expect(
        embeddedHubPocketBaseUrl(
          configuredUrl: 'http://127.0.0.1:9000',
          sidecarUrl: null,
        ),
        'http://127.0.0.1:9000',
      );
      expect(
        embeddedHubPocketBaseUrl(configuredUrl: null, sidecarUrl: null),
        isNull,
      );
      expect(
        embeddedHubPocketBaseUrl(configuredUrl: ' ', sidecarUrl: ' '),
        isNull,
      );
    });

    test('binary candidates include executable and hub subfolder', () {
      expect(pocketBaseBinaryNames('windows'), ['pocketbase.exe']);
      expect(pocketBaseBinaryNames('linux'), ['pocketbase']);
      expect(
        pocketBaseBinaryCandidates(
          overridePath: '/custom/pocketbase.exe',
          executionDir: 'app',
          platform: 'windows',
        ),
        [
          '/custom/pocketbase.exe',
          p.join('app', 'pocketbase.exe'),
          p.join('app', 'hub', 'pocketbase.exe'),
        ],
      );
      expect(
        pocketBaseBinaryCandidates(executionDir: 'app', platform: 'linux'),
        [p.join('app', 'pocketbase'), p.join('app', 'hub', 'pocketbase')],
      );
    });

    test('launch arguments include optional migrations directory', () {
      expect(
        pocketBaseArguments(
          port: 8095,
          dataDir: r'C:\data\pb',
          migrationsDir: r'C:\app\pb_migrations',
        ),
        [
          'serve',
          '--http=127.0.0.1:8095',
          r'--dir=C:\data\pb',
          r'--migrationsDir=C:\app\pb_migrations',
        ],
      );
      expect(pocketBaseArguments(port: 8095, dataDir: '/data/pb'), [
        'serve',
        '--http=127.0.0.1:8095',
        '--dir=/data/pb',
      ]);
      expect(
        pocketBaseArguments(port: 8095, dataDir: '/data/pb', migrationsDir: ''),
        ['serve', '--http=127.0.0.1:8095', '--dir=/data/pb'],
      );
    });

    test('health body and port classification', () {
      expect(
        isPocketBaseHealthBody(
          '{"message":"API is healthy.","code":200,"data":{}}',
        ),
        isTrue,
      );
      expect(isPocketBaseHealthBody('{"code":200}'), isFalse);
      expect(
        isPocketBaseHealthBody('{"code":500,"message":"healthy"}'),
        isFalse,
      );
      expect(isPocketBaseHealthBody('not json'), isFalse);
      expect(isPocketBaseHealthBody(''), isFalse);
      expect(isPocketBaseHealthBody(null), isFalse);

      expect(
        classifyPocketBasePort(bindSucceeded: true),
        PocketBasePortProbe.free,
      );
      expect(
        classifyPocketBasePort(
          bindSucceeded: false,
          healthStatus: 200,
          healthBody: '{"message":"API is healthy.","code":200,"data":{}}',
        ),
        PocketBasePortProbe.existingServer,
      );
      expect(
        classifyPocketBasePort(
          bindSucceeded: false,
          healthStatus: 200,
          healthBody: '<html>other app</html>',
        ),
        PocketBasePortProbe.occupied,
      );
      expect(
        classifyPocketBasePort(bindSucceeded: false),
        PocketBasePortProbe.occupied,
      );
    });
  });
}
