import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/biometric_verifier.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

class _FakeBiometrics implements BiometricVerifier {
  int calls = 0;

  @override
  Future<bool> isAvailable() async => true;

  @override
  Future<bool> authenticate({required String reason}) async {
    calls++;
    return true;
  }
}

Future<ProfileController> _makeProfiles(
  MemorySecretStore secrets, {
  BiometricVerifier? biometrics,
}) async {
  final profiles = ProfileController(
    preferences: await SharedPreferences.getInstance(),
    secrets: secrets,
    biometrics: biometrics,
  );
  await profiles.init();
  return profiles;
}

void main() {
  test(
    'ensureHubScopeToken caches per active profile and invalidates on switches',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(
        secrets,
        biometrics: _FakeBiometrics(),
      );
      expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);

      final issued = <String>[];
      Future<ProfileSession> issue(String profileType) async {
        issued.add(profileType);
        return ProfileSession(
          token: 'tok-$profileType-${issued.length}',
          profileType: profileType,
          expiresAt: DateTime.utc(2027, 1, 2, 12),
        );
      }

      final first = await profiles.ensureHubScopeToken(issue: issue);
      expect(first, 'tok-standard-1');
      expect(issued, ['standard']);
      expect(profiles.hubScopeToken, first);
      // Cached for the same active profile.
      expect(await profiles.ensureHubScopeToken(issue: issue), first);
      expect(issued, ['standard']);

      // Entering Kids invalidates the cache and requests a kids token.
      expect(await profiles.enterKids(), isNull);
      expect(profiles.hubScopeToken, isNull);
      final kids = await profiles.ensureHubScopeToken(issue: issue);
      expect(kids, 'tok-kids-2');
      expect(issued, ['standard', 'kids']);
      expect(await profiles.ensureHubScopeToken(issue: issue), kids);
      expect(issued, ['standard', 'kids']);

      // Exiting with PIN invalidates the kids token.
      expect(await profiles.exitKidsWithPin('1234'), isNull);
      expect(profiles.hubScopeToken, isNull);
      final standardAgain = await profiles.ensureHubScopeToken(issue: issue);
      expect(standardAgain, 'tok-standard-3');
      expect(issued.last, 'standard');

      // Exiting with biometrics also invalidates the cache.
      expect(await profiles.enterKids(), isNull);
      await profiles.ensureHubScopeToken(issue: issue);
      expect(await profiles.exitKidsWithBiometric(), isNull);
      expect(profiles.hubScopeToken, isNull);
      expect(
        await profiles.ensureHubScopeToken(issue: issue),
        'tok-standard-5',
      );
      expect(issued.last, 'standard');

      // Explicit clear forces a fresh Hub session.
      profiles.clearHubScopeToken();
      expect(profiles.hubScopeToken, isNull);
      expect(
        await profiles.ensureHubScopeToken(issue: issue),
        'tok-standard-6',
      );

      // lock() also drops the cached scope token.
      profiles.lock();
      expect(profiles.hubScopeToken, isNull);
      profiles.dispose();
    },
  );

  test(
    'ensureHubScopeToken returns null on failures and retries next time',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(secrets);

      var fail = true;
      var calls = 0;
      Future<ProfileSession> issue(String profileType) async {
        calls++;
        if (fail) throw StateError('Hub недоступен');
        return ProfileSession(token: 'tok-$calls', profileType: profileType);
      }

      expect(await profiles.ensureHubScopeToken(issue: issue), isNull);
      expect(profiles.hubScopeToken, isNull);
      expect(calls, 1);

      fail = false;
      expect(await profiles.ensureHubScopeToken(issue: issue), 'tok-2');
      expect(profiles.hubScopeToken, 'tok-2');
      expect(calls, 2);

      // Empty tokens are rejected and never cached.
      profiles.clearHubScopeToken();
      Future<ProfileSession> emptyIssue(String profileType) async {
        calls++;
        return ProfileSession(token: '   ', profileType: profileType);
      }

      expect(await profiles.ensureHubScopeToken(issue: emptyIssue), isNull);
      expect(profiles.hubScopeToken, isNull);
      expect(calls, 3);
      profiles.dispose();
    },
  );

  test(
    'ensureHubScopeToken drops tokens issued for a previous profile',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(secrets);
      expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);

      final standardGate = Completer<ProfileSession>();
      final issued = <String>[];
      Future<ProfileSession> issue(String profileType) {
        issued.add(profileType);
        if (profileType == ProfileController.standardProfile) {
          return standardGate.future;
        }
        return Future.value(
          ProfileSession(token: 'tok-kids', profileType: profileType),
        );
      }

      final pending = profiles.ensureHubScopeToken(issue: issue);
      expect(issued, ['standard']);
      expect(await profiles.enterKids(), isNull);
      standardGate.complete(
        const ProfileSession(token: 'tok-stale', profileType: 'standard'),
      );
      expect(await pending, isNull);
      expect(profiles.hubScopeToken, isNull);

      // The next request uses the active kids profile.
      expect(await profiles.ensureHubScopeToken(issue: issue), 'tok-kids');
      expect(issued, ['standard', 'kids']);
      profiles.dispose();
    },
  );

  group('OmniHubClient profile scope', () {
    test('setProfileToken adds and removes X-Omni-Profile header', () async {
      final seenProfileHeaders = <String?>[];
      final mock = MockClient((request) async {
        expect(request.headers['Authorization'], 'Bearer hub-token');
        seenProfileHeaders.add(request.headers['X-Omni-Profile']);
        return http.Response(
          jsonEncode({'shelves': []}),
          200,
          headers: _jsonHeaders(),
        );
      });
      final client = OmniHubClient(client: mock);

      await client.catalogHome(_settings);
      expect(seenProfileHeaders, [null]);

      client.setProfileToken('scope-token-1');
      expect(client.profileToken, 'scope-token-1');
      await client.catalogHome(_settings, profileType: 'kids');
      expect(seenProfileHeaders.last, 'scope-token-1');

      client.setProfileToken('  scope-token-2  ');
      await client.catalogHome(_settings);
      expect(seenProfileHeaders.last, 'scope-token-2');

      client.setProfileToken('   ');
      expect(client.profileToken, isNull);
      await client.catalogHome(_settings);
      expect(seenProfileHeaders.last, isNull);

      client.setProfileToken('scope-token-3');
      client.setProfileToken(null);
      await client.catalogHome(_settings);
      expect(seenProfileHeaders.last, isNull);
    });

    test(
      'createProfileSession posts profile_type and parses session',
      () async {
        http.Request? captured;
        final mock = MockClient((request) async {
          captured = request;
          return http.Response(
            jsonEncode({
              'token': 'sess-kids-token',
              'profile_type': 'kids',
              'expires_at': '2027-01-02T12:30:00Z',
            }),
            200,
            headers: _jsonHeaders(),
          );
        });
        final client = OmniHubClient(client: mock);

        final session = await client.createProfileSession(_settings, ' kids ');
        expect(captured, isNotNull);
        expect(captured!.method, 'POST');
        expect(captured!.url.path, '/api/v1/profiles/session');
        expect(captured!.headers['Authorization'], 'Bearer hub-token');
        expect(
          captured!.headers['Content-Type'],
          startsWith('application/json'),
        );
        expect(jsonDecode(captured!.body), {'profile_type': 'kids'});
        expect(session.token, 'sess-kids-token');
        expect(session.profileType, 'kids');
        expect(session.expiresAt, DateTime.utc(2027, 1, 2, 12, 30));

        // Missing expires_at is accepted.
        final noExpiry = MockClient(
          (_) async => http.Response(
            jsonEncode({'token': 'sess-standard', 'profile_type': 'standard'}),
            200,
            headers: _jsonHeaders(),
          ),
        );
        final parsed = await OmniHubClient(client: noExpiry)
            .createProfileSession(_settings, 'standard');
        expect(parsed.token, 'sess-standard');
        expect(parsed.expiresAt, isNull);
      },
    );

    test(
      'createProfileSession maps server errors and malformed payloads',
      () async {
        final failing = OmniHubClient(
          client: MockClient(
            (_) async => http.Response(
              jsonEncode({'error': 'Профиль недоступен'}),
              403,
              headers: _jsonHeaders(),
            ),
          ),
        );
        await expectLater(
          failing.createProfileSession(_settings, 'kids'),
          throwsA(
            isA<HubApiException>()
                .having((e) => e.message, 'message', 'Профиль недоступен')
                .having((e) => e.statusCode, 'statusCode', 403),
          ),
        );

        final emptyToken = OmniHubClient(
          client: MockClient(
            (_) async => http.Response(
              jsonEncode({'token': '  ', 'profile_type': 'kids'}),
              200,
              headers: _jsonHeaders(),
            ),
          ),
        );
        await expectLater(
          emptyToken.createProfileSession(_settings, 'kids'),
          throwsA(isA<HubApiException>()),
        );

        final notJson = OmniHubClient(
          client: MockClient((_) async => http.Response('oops', 200)),
        );
        await expectLater(
          notJson.createProfileSession(_settings, 'kids'),
          throwsA(isA<HubApiException>()),
        );
      },
    );
  });
}
