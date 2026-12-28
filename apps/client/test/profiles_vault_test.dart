import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/biometric_verifier.dart';
import 'package:omnicinema/core/secret_store.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/profiles/pin_dialogs.dart';
import 'package:omnicinema/features/profiles/profile_controller.dart';
import 'package:omnicinema/features/vault/vault_api.dart';
import 'package:omnicinema/features/vault/vault_controller.dart';
import 'package:omnicinema/features/vault/vault_screen.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

class _VaultHubMock {
  String vaultValue = 'vault-secret-token';
  int catalogCalls = 0;
  int posterCalls = 0;
  String? lastQuery;
  String? lastProfileType;
  int revokedStatus = 0;
  final Uint8List posterBytes = Uint8List.fromList([
    0x89,
    0x50,
    0x4E,
    0x47,
    1,
    2,
    3,
  ]);

  late final MockClient client = MockClient((request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return http.Response(
        jsonEncode({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/catalog/home') {
      lastProfileType = request.url.queryParameters['profile_type'];
      return http.Response(
        jsonEncode({
          'shelves': [
            {
              'id': 'kids',
              'title': 'Детские мультфильмы',
              'items': [
                {
                  'id': 'kids:1',
                  'media_type': 'movie',
                  'category': 'kids',
                  'title': 'Весёлый мультфильм',
                  'year': 2020,
                  'age_rating': '0+',
                },
              ],
            },
          ],
        }),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/catalog/search') {
      lastProfileType = request.url.queryParameters['profile_type'];
      return http.Response(
        jsonEncode({'items': [], 'total': 0}),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path == '/api/v1/vault/adult/catalog') {
      catalogCalls++;
      lastQuery = request.url.queryParameters['q'];
      expect(request.headers['Authorization'], 'Bearer hub-token');
      if (revokedStatus != 0) {
        return http.Response(
          jsonEncode({'error': 'требуется действующий X-Vault-Token'}),
          revokedStatus,
          headers: _jsonHeaders(),
        );
      }
      if (request.headers['X-Vault-Token'] != vaultValue) {
        return http.Response(
          jsonEncode({'error': 'требуется действующий X-Vault-Token'}),
          403,
          headers: _jsonHeaders(),
        );
      }
      final query = (request.url.queryParameters['q'] ?? '').trim();
      final items = [
        {
          'id': 'vault:1',
          'media_type': 'adult',
          'category': 'adult',
          'title': query.isEmpty ? 'Скрытый фильм' : 'Найдено: $query',
          'provider': 'eporner',
          'poster_url': 'https://cdn.example/vault/poster1.jpg',
          'play_url': 'https://cdn.example/vault/1.mp4',
          'duration_seconds': 600,
          'seeders': 5,
        },
        {
          'id': 'vault:2',
          'media_type': 'adult',
          'category': 'adult',
          'title': 'Без потока',
          'magnet_uri':
              'magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
        },
      ];
      return http.Response(
        jsonEncode({'items': items, 'page': 1, 'total': items.length}),
        200,
        headers: _jsonHeaders(),
      );
    }
    if (path.endsWith('.jpg') || path.startsWith('/posters/')) {
      posterCalls++;
      return http.Response.bytes(
        posterBytes,
        200,
        headers: {'content-type': 'image/png'},
      );
    }
    return http.Response(
      jsonEncode({'error': 'not found: $path'}),
      404,
      headers: _jsonHeaders(),
    );
  });
}

class FakeBiometricVerifier implements BiometricVerifier {
  FakeBiometricVerifier({this.available = true, this.succeed = true});

  bool available;
  bool succeed;
  int calls = 0;
  String? lastReason;

  @override
  Future<bool> isAvailable() async => available;

  @override
  Future<bool> authenticate({required String reason}) async {
    calls++;
    lastReason = reason;
    return succeed;
  }
}

Future<ProfileController> _makeProfiles(
  SecretStore secrets, {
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

Future<LocalizationController> _makeHub(http.Client client) async {
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(_settings),
  );
  await hub.init();
  return hub;
}

class _ProfileHost extends StatefulWidget {
  const _ProfileHost({
    required this.profiles,
    required this.catalog,
    required this.hub,
    required this.vault,
    required this.library,
  });

  final ProfileController profiles;
  final CatalogController catalog;
  final LocalizationController hub;
  final VaultController vault;
  final LibraryRepository library;

  @override
  State<_ProfileHost> createState() => _ProfileHostState();
}

class _ProfileHostState extends State<_ProfileHost> {
  @override
  void initState() {
    super.initState();
    widget.profiles.addListener(_onProfile);
  }

  @override
  void dispose() {
    widget.profiles.removeListener(_onProfile);
    super.dispose();
  }

  void _onProfile() {
    if (widget.profiles.isKids) widget.vault.lock();
    if (widget.catalog.profileType != widget.profiles.activeProfile) {
      unawaited(widget.catalog.setProfile(widget.profiles.activeProfile));
    }
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: HomeScreen(
        onOpenSettings: () {},
        catalogController: widget.catalog,
        localizationController: widget.hub,
        library: widget.library,
        profiles: widget.profiles,
        vault: widget.vault,
      ),
    );
  }
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('ProfileController validates PIN, stores only salted hash and gates kids exit', () async {
    SharedPreferences.setMockInitialValues({});
    final secrets = MemorySecretStore();
    final profiles = await _makeProfiles(secrets);
    expect(profiles.isStandard, isTrue);
    expect(profiles.pinConfigured, isFalse);
    expect(await profiles.setPin(pin: '123', confirm: '123'), contains('4–6'));
    expect(
      await profiles.setPin(pin: '1234', confirm: '9999'),
      contains('не совпадают'),
    );
    expect(await profiles.enterKids(), contains('Сначала задайте PIN'));

    expect(await profiles.setPin(pin: '2468', confirm: '2468'), isNull);
    expect(profiles.pinConfigured, isTrue);
    final stored = secrets.values[ProfileController.pinSecretKey]!;
    expect(stored, isNot(contains('2468')));
    expect(stored, contains(':'));
    expect(stored.split(':').first.length, greaterThanOrEqualTo(16));
    expect(await profiles.verifyPin('2468'), isTrue);
    expect(await profiles.verifyPin('1357'), isFalse);

    // Changing PIN requires the current one.
    expect(
      await profiles.setPin(pin: '1357', confirm: '1357', currentPin: '0000'),
      contains('Текущий PIN'),
    );
    expect(
      await profiles.setPin(pin: '1357', confirm: '1357', currentPin: '2468'),
      isNull,
    );
    expect(await profiles.verifyPin('1357'), isTrue);

    expect(await profiles.enterKids(), isNull);
    expect(profiles.isKids, isTrue);
    expect(
      SharedPreferences.getInstance().then(
        (p) => p.getString(ProfileController.activeKey),
      ),
      completion('kids'),
    );
    expect(await profiles.exitKidsWithPin('0000'), contains('Неверный PIN'));
    expect(profiles.isKids, isTrue);
    expect(await profiles.exitKidsWithPin('1357'), isNull);
    expect(profiles.isStandard, isTrue);

    // Persisted kids profile restores after restart; without PIN it self-heals.
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(ProfileController.activeKey, 'kids');
    final restored = await _makeProfiles(secrets);
    expect(restored.isKids, isTrue);
    final emptySecrets = MemorySecretStore();
    final healed = await _makeProfiles(emptySecrets);
    expect(healed.isStandard, isTrue);
  });

  test(
    'biometric auth gates Kids exit and requires a configured PIN fallback',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final bio = FakeBiometricVerifier();
      final profiles = await _makeProfiles(secrets, biometrics: bio);
      // No PIN yet -> biometrics are not offered.
      expect(await profiles.isBiometricsAvailable(), isFalse);
      expect(await profiles.authenticateWithBiometrics('x'), isFalse);
      expect(bio.calls, 0);

      expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
      expect(await profiles.isBiometricsAvailable(), isTrue);
      expect(await profiles.enterKids(), isNull);
      bio.succeed = false;
      expect(await profiles.exitKidsWithBiometric(), contains('не пройдена'));
      expect(profiles.isKids, isTrue);
      expect(bio.lastReason, contains('детского'));
      bio.succeed = true;
      expect(await profiles.exitKidsWithBiometric(), isNull);
      expect(profiles.isStandard, isTrue);
      // PIN remains a working fallback after biometric failure.
      await profiles.enterKids();
      expect(await profiles.exitKidsWithPin('1234'), isNull);
      expect(profiles.isStandard, isTrue);
      // Unavailable hardware hides biometrics even with PIN.
      bio.available = false;
      expect(await profiles.isBiometricsAvailable(), isFalse);
    },
  );

  test('VaultController requires PIN + token, keeps content/poster RAM-only and clears on lock/pause', () async {
    SharedPreferences.setMockInitialValues({});
    final secrets = MemorySecretStore();
    final profiles = await _makeProfiles(secrets);
    expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
    final mock = _VaultHubMock();
    final hub = await _makeHub(mock.client);
    final db = openMemoryDatabase();
    final repo = LibraryRepository(db);
    final vault = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
    );

    expect(await vault.unlockWithPin('0000'), contains('Неверный PIN'));
    expect(vault.pinVerified, isFalse);

    expect(await vault.unlockWithPin('1234'), isNull);
    expect(vault.pinVerified, isTrue);
    expect(vault.tokenRequired, isTrue);
    expect(vault.unlocked, isFalse);

    expect(await vault.submitToken('wrong'), contains('Vault отклонил'));
    expect(vault.unlocked, isFalse);
    expect(secrets.values.containsKey(VaultController.tokenSecretKey), isFalse);

    expect(await vault.submitToken('vault-secret-token'), isNull);
    expect(vault.unlocked, isTrue);
    expect(vault.items, hasLength(2));
    expect(vault.items.first.title, 'Скрытый фильм');
    expect(
      secrets.values[VaultController.tokenSecretKey],
      'vault-secret-token',
    );
    // Poster bytes live in RAM only.
    for (var i = 0; i < 40 && vault.posterFor('vault:1') == null; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(vault.posterFor('vault:1'), mock.posterBytes);
    // No Vault traces in Drift or SharedPreferences.
    final prefs = await SharedPreferences.getInstance();
    for (final key in prefs.getKeys()) {
      expect(key.toLowerCase(), isNot(contains('vault')));
    }
    expect(await repo.listDownloads('standard'), isEmpty);
    expect(await repo.recentProgress('standard'), isEmpty);
    expect(await repo.listBookmarks('standard'), isEmpty);

    // Search hits the Hub with q and replaces RAM items.
    await vault.search('тест');
    expect(mock.lastQuery, 'тест');
    expect(vault.items.first.title, 'Найдено: тест');

    // Background pause wipes content and posters, token stays in secure storage.
    await lockVaultOnBackground(vault);
    expect(vault.unlocked, isFalse);
    expect(vault.items, isEmpty);
    expect(vault.posterFor('vault:1'), isNull);
    expect(vault.posterCount, 0);
    expect(vault.pinVerified, isFalse);
    expect(
      secrets.values[VaultController.tokenSecretKey],
      'vault-secret-token',
    );

    // Re-unlock uses the stored token without asking for it again.
    expect(await vault.unlockWithPin('1234'), isNull);
    expect(vault.unlocked, isTrue);
    expect(vault.tokenRequired, isFalse);

    // Revoked token during reload drops everything and forgets the token.
    mock.revokedStatus = 403;
    await vault.reload();
    expect(vault.unlocked, isFalse);
    expect(vault.items, isEmpty);
    expect(secrets.values.containsKey(VaultController.tokenSecretKey), isFalse);

    vault.dispose();
    hub.dispose();
    await db.close();
  });

  testWidgets(
    'VaultScreen unlocks via PIN and token, plays then wipes RAM, locks on pause',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(secrets);
      await profiles.setPin(pin: '4321', confirm: '4321');
      final mock = _VaultHubMock();
      final hub = await _makeHub(mock.client);
      final vault = VaultController(
        api: VaultApi(client: mock.client),
        hub: hub,
        secrets: secrets,
        profiles: profiles,
      );
      final played = <PlaybackRequest>[];
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: VaultScreen(
            controller: vault,
            onPlay: (request) async => played.add(request),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Подтвердите PIN'), findsOneWidget);

      await tester.enterText(
        find.byKey(const ValueKey('vault-pin-field')),
        '0000',
      );
      await tester.tap(find.text('Продолжить'));
      await tester.pumpAndSettle();
      expect(find.text('Неверный PIN'), findsOneWidget);

      await tester.enterText(
        find.byKey(const ValueKey('vault-pin-field')),
        '4321',
      );
      await tester.tap(find.text('Продолжить'));
      await tester.pumpAndSettle();
      expect(find.text('X-Vault-Token'), findsWidgets);

      await tester.enterText(
        find.byKey(const ValueKey('vault-token-field')),
        'vault-secret-token',
      );
      await tester.tap(find.text('Открыть Vault'));
      await tester.pumpAndSettle();
      expect(find.text('Скрытый фильм'), findsOneWidget);
      expect(find.text('Без потока'), findsOneWidget);
      for (var i = 0; i < 30 && vault.posterFor('vault:1') == null; i++) {
        await tester.pump(const Duration(milliseconds: 10));
      }
      expect(vault.posterFor('vault:1'), mock.posterBytes);

      // Playing wipes RAM before handing the request to the player.
      await tester.tap(find.text('Скрытый фильм'));
      await tester.pumpAndSettle();
      expect(played, hasLength(1));
      expect(played.single.saveHistory, isFalse);
      expect(
        played.single.sources.single.playUrl,
        'https://cdn.example/vault/1.mp4',
      );
      expect(vault.unlocked, isFalse);
      expect(vault.items, isEmpty);

      // Unlock again (stored token) and simulate app pause -> locks.
      await tester.enterText(
        find.byKey(const ValueKey('vault-pin-field')),
        '4321',
      );
      await tester.tap(find.text('Продолжить'));
      await tester.pumpAndSettle();
      expect(vault.unlocked, isTrue);
      expect(find.text('Скрытый фильм'), findsOneWidget);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await tester.pump();
      expect(vault.unlocked, isFalse);
      expect(vault.items, isEmpty);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      expect(find.text('Подтвердите PIN'), findsOneWidget);

      vault.dispose();
      hub.dispose();
    },
  );

  test(
    'VaultController unlocks with biometrics and keeps PIN/token fallback',
    () async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final bio = FakeBiometricVerifier();
      final profiles = await _makeProfiles(secrets, biometrics: bio);
      expect(await profiles.setPin(pin: '1234', confirm: '1234'), isNull);
      await secrets.write(VaultController.tokenSecretKey, 'vault-secret-token');
      final mock = _VaultHubMock();
      final hub = await _makeHub(mock.client);
      final vault = VaultController(
        api: VaultApi(client: mock.client),
        hub: hub,
        secrets: secrets,
        profiles: profiles,
      );
      bio.succeed = false;
      expect(await vault.unlockWithBiometrics(), contains('не пройдена'));
      expect(vault.unlocked, isFalse);
      bio.succeed = true;
      expect(await vault.unlockWithBiometrics(), isNull);
      expect(vault.unlocked, isTrue);
      expect(vault.pinVerified, isTrue);
      expect(vault.items, isNotEmpty);
      expect(bio.lastReason, contains('Vault'));

      vault.lock();
      bio.succeed = false;
      expect(await vault.unlockWithPin('1234'), isNull);
      expect(vault.unlocked, isTrue);

      // Without PIN fallback configured, biometrics are rejected.
      final noPinProfiles = await _makeProfiles(
        MemorySecretStore(),
        biometrics: FakeBiometricVerifier(),
      );
      expect(await noPinProfiles.isBiometricsAvailable(), isFalse);
      expect(await noPinProfiles.authenticateWithBiometrics('x'), isFalse);

      vault.dispose();
      hub.dispose();
      profiles.dispose();
      noPinProfiles.dispose();
    },
  );

  testWidgets('VaultScreen offers biometric unlock when available', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final secrets = MemorySecretStore();
    final bio = FakeBiometricVerifier();
    final profiles = await _makeProfiles(secrets, biometrics: bio);
    await profiles.setPin(pin: '4321', confirm: '4321');
    await secrets.write(VaultController.tokenSecretKey, 'vault-secret-token');
    final mock = _VaultHubMock();
    final hub = await _makeHub(mock.client);
    final vault = VaultController(
      api: VaultApi(client: mock.client),
      hub: hub,
      secrets: secrets,
      profiles: profiles,
    );
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: VaultScreen(controller: vault, onPlay: (_) async {}),
      ),
    );
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('vault-biometric-button')),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('vault-biometric-button')));
    await tester.pumpAndSettle();
    expect(bio.calls, 1);
    expect(vault.unlocked, isTrue);
    expect(find.text('Скрытый фильм'), findsOneWidget);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 20));
    expect(vault.unlocked, isFalse);
    vault.dispose();
    hub.dispose();
    profiles.dispose();
  });

  testWidgets('Kids exit dialog offers biometric exit with PIN fallback', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final secrets = MemorySecretStore();
    final bio = FakeBiometricVerifier();
    final profiles = await _makeProfiles(secrets, biometrics: bio);
    await profiles.setPin(pin: '1234', confirm: '1234');
    await profiles.enterKids();
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () {
                unawaited(showExitKidsDialog(context, profiles));
              },
              child: const Text('exit'),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('exit'));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('kids-exit-biometric-button')),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('kids-exit-biometric-button')));
    await tester.pumpAndSettle();
    expect(bio.calls, 1);
    expect(profiles.isStandard, isTrue);
    profiles.dispose();
  });

  testWidgets(
    'HomeScreen kids mode requires PIN to enter/exit, hides risky entries and vault gesture',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final secrets = MemorySecretStore();
      final profiles = await _makeProfiles(secrets);
      final mock = _VaultHubMock();
      final hub = await _makeHub(mock.client);
      final db = openMemoryDatabase();
      final repo = LibraryRepository(db);
      final catalog = CatalogController(
        api: OmniHubClient(client: mock.client),
        hub: hub,
      );
      await catalog.init();
      final vault = VaultController(
        api: VaultApi(client: mock.client),
        hub: hub,
        secrets: secrets,
        profiles: profiles,
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: _ProfileHost(
            profiles: profiles,
            catalog: catalog,
            hub: hub,
            vault: vault,
            library: repo,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('OmniCinema'), findsOneWidget);

      // Entering kids without a PIN first asks to create one.
      await tester.tap(find.widgetWithText(ChoiceChip, 'Детский профиль'));
      await tester.pumpAndSettle();
      expect(find.text('Задать PIN профиля'), findsOneWidget);
      await tester.enterText(
        find.widgetWithText(TextField, 'Новый PIN'),
        '5555',
      );
      await tester.enterText(
        find.widgetWithText(TextField, 'Повторите PIN'),
        '5555',
      );
      await tester.tap(find.text('Сохранить'));
      await tester.pumpAndSettle();
      expect(profiles.isKids, isTrue);
      expect(catalog.profileType, 'kids');
      expect(mock.lastProfileType, 'kids');
      expect(find.text('Детский режим'), findsOneWidget);
      expect(find.text('Весёлый мультфильм'), findsOneWidget);
      // Standard switch, RU localization, IPTV and downloads are hidden.
      expect(find.widgetWithText(ChoiceChip, 'Стандарт'), findsNothing);
      expect(find.byTooltip('RU-локализация'), findsNothing);
      expect(find.byTooltip('IPTV и EPG'), findsNothing);
      expect(find.byTooltip('Офлайн-загрузки'), findsNothing);

      // Hidden Vault gesture is disabled in kids mode.
      for (var i = 0; i < 6; i++) {
        await tester.tap(find.text('Детский режим').first);
        await tester.pump(const Duration(milliseconds: 50));
      }
      await tester.pumpAndSettle();
      expect(find.text('Vault 18+'), findsNothing);

      // Exiting requires the correct PIN.
      await tester.tap(find.byTooltip('Выйти из детского режима'));
      await tester.pumpAndSettle();
      expect(find.text('Выйти из детского профиля'), findsOneWidget);
      await tester.enterText(find.widgetWithText(TextField, 'PIN'), '0000');
      await tester.tap(find.text('Выйти'));
      await tester.pumpAndSettle();
      expect(find.text('Неверный PIN'), findsOneWidget);
      expect(profiles.isKids, isTrue);
      await tester.enterText(find.widgetWithText(TextField, 'PIN'), '5555');
      await tester.tap(find.text('Выйти'));
      await tester.pumpAndSettle();
      expect(profiles.isStandard, isTrue);
      expect(catalog.profileType, 'standard');

      // Hidden Vault gesture (5 taps on the title) works in standard profile.
      for (var i = 0; i < 5; i++) {
        await tester.tap(find.text('OmniCinema').first);
        await tester.pump(const Duration(milliseconds: 30));
      }
      await tester.pumpAndSettle();
      expect(find.text('Подтвердите PIN'), findsOneWidget);
      await tester.pageBack();
      await tester.pumpAndSettle();

      catalog.dispose();
      vault.dispose();
      hub.dispose();
      profiles.dispose();
      await db.close();
    },
  );
}
