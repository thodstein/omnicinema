import 'dart:convert';

import 'package:drift/drift.dart' hide isNotNull, isNull;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/ui/home_screen.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/theme.dart';

class _MemoryStore implements HubSettingsStore {
  _MemoryStore(this.value);
  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

const _settings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

Map<String, String> _jsonHeaders() => {
  'content-type': 'application/json; charset=utf-8',
};

http.Response _json(Object value, [int status = 200]) =>
    http.Response(jsonEncode(value), status, headers: _jsonHeaders());

Future<void> _seedStandard(LibraryRepository repo) async {
  await repo.saveProgress(
    profileType: 'standard',
    mediaId: 'yts:1',
    title: 'Матрица',
    mediaType: 'movie',
    posterUrl: 'https://img.example/matrix.jpg',
    category: 'movies',
    imdbId: 'tt0133093',
    sourceId: 'yts:1:abc',
    audioTrack: 'ru-dub',
    subtitleTrack: 'ru-forced',
    positionMs: 120000,
    durationMs: 8100000,
    updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
  );
  await repo.saveProgress(
    profileType: 'standard',
    mediaId: 'yts:2',
    episodeKey: 's1e2',
    title: 'Сериал',
    mediaType: 'series',
    positionMs: 30000,
    durationMs: 600000,
    updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
  );
  await repo.toggleBookmark(
    profileType: 'standard',
    mediaId: 'yts:1',
    title: 'Матрица',
    mediaType: 'movie',
    posterUrl: 'https://img.example/matrix.jpg',
    category: 'movies',
    imdbId: 'tt0133093',
    year: 1999,
    listType: LibraryRepository.listFavorite,
  );
  await repo.setBookmarkStatus('standard', 'yts:1', 'completed');
  await repo.toggleBookmark(
    profileType: 'standard',
    mediaId: 'yts:3',
    title: 'На потом',
    listType: LibraryRepository.listWatchlist,
  );
  await repo.setBookmarkStatus('standard', 'yts:3', 'planned');
  await repo.setSetting('standard', 'player', 'volume', '80');
  await repo.recordSearch('standard', 'Дюна');
  // Device/service settings must not travel.
  await repo.setSetting('standard', 'sync', 'snapshot', '{"secret":true}');
  await repo.setSetting('standard', 'downloads', 'directory', '/tmp/downloads');
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('library statuses', () {
    late AppDatabase db;
    late LibraryRepository repo;

    setUp(() {
      db = openMemoryDatabase();
      repo = LibraryRepository(db);
    });

    tearDown(() async {
      await db.close();
    });

    test(
      'setBookmarkStatus creates and updates statuses per profile',
      () async {
        expect(await repo.setBookmarkStatus('standard', 'yts:10', ''), isNull);
        final created = await repo.setBookmarkStatus(
          'standard',
          'yts:10',
          LibraryRepository.statusWatching,
          title: 'Новый тайтл',
          mediaType: 'series',
          posterUrl: 'https://img.example/10.jpg',
          category: 'series',
          imdbId: 'tt10',
          year: 2024,
        );
        expect(created, isNotNull);
        expect(created!.status, LibraryRepository.statusWatching);
        expect(created.listType, LibraryRepository.listWatchlist);
        expect(created.title, 'Новый тайтл');
        expect(
          (await repo.listBookmarksByStatus(
            'standard',
            'watching',
          )).single.mediaId,
          'yts:10',
        );
        expect(
          await repo.listBookmarksByStatus('standard', 'planned'),
          isEmpty,
        );
        expect(
          (await repo.listBookmarks(
            'standard',
            withStatusOnly: true,
          )).single.mediaId,
          'yts:10',
        );
        expect(
          await repo.isBookmarked(
            'standard',
            'yts:10',
            listType: LibraryRepository.listWatchlist,
          ),
          isTrue,
        );

        // Updating status keeps the row, list type and metadata.
        final updated = await repo.setBookmarkStatus(
          'standard',
          'yts:10',
          LibraryRepository.statusCompleted,
        );
        expect(updated!.status, LibraryRepository.statusCompleted);
        expect(updated.listType, LibraryRepository.listWatchlist);
        expect(updated.title, 'Новый тайтл');
        expect(
          await repo.listBookmarksByStatus('standard', 'watching'),
          isEmpty,
        );
        expect(
          (await repo.listBookmarksByStatus(
            'standard',
            'completed',
          )).single.mediaId,
          'yts:10',
        );

        // Clearing keeps the bookmark without a status.
        final cleared = await repo.setBookmarkStatus('standard', 'yts:10', '');
        expect(cleared!.status, '');
        expect(
          await repo.listBookmarks('standard', withStatusOnly: true),
          isEmpty,
        );
        expect(await repo.listBookmarks('standard'), hasLength(1));
      },
    );

    test('toggleBookmark keeps status when editing list type', () async {
      await repo.setBookmarkStatus(
        'standard',
        'yts:1',
        LibraryRepository.statusWatching,
        title: 'Матрица',
        listType: LibraryRepository.listFavorite,
      );
      expect(
        (await repo.getBookmark('standard', 'yts:1'))!.listType,
        LibraryRepository.listFavorite,
      );
      // Move to watch later keeping status.
      expect(
        await repo.toggleBookmark(
          profileType: 'standard',
          mediaId: 'yts:1',
          title: 'Матрица',
          listType: LibraryRepository.listWatchlist,
        ),
        isTrue,
      );
      final moved = await repo.getBookmark('standard', 'yts:1');
      expect(moved!.listType, LibraryRepository.listWatchlist);
      expect(moved.status, LibraryRepository.statusWatching);
      // Remove from library drops the row (and its status).
      expect(
        await repo.toggleBookmark(
          profileType: 'standard',
          mediaId: 'yts:1',
          title: 'Матрица',
          listType: LibraryRepository.listWatchlist,
        ),
        isFalse,
      );
      expect(await repo.getBookmark('standard', 'yts:1'), isNull);
    });

    test(
      'statuses are validated, profile-scoped and vault-protected',
      () async {
        await repo.setBookmarkStatus(
          'standard',
          'yts:1',
          'watching',
          title: 'Матрица',
        );
        expect(await repo.getBookmark('kids', 'yts:1'), isNull);
        expect(await repo.listBookmarksByStatus('kids', 'watching'), isEmpty);
        await repo.setBookmarkStatus(
          'kids',
          'yts:1',
          'planned',
          title: 'Матрица',
        );
        expect(
          (await repo.listBookmarksByStatus(
            'standard',
            'watching',
          )).single.mediaId,
          'yts:1',
        );
        expect(
          (await repo.listBookmarksByStatus('kids', 'planned')).single.mediaId,
          'yts:1',
        );

        expect(
          () => repo.setBookmarkStatus('standard', 'yts:1', 'unknown'),
          throwsArgumentError,
        );
        expect(
          () => repo.setBookmarkStatus('', 'yts:1', 'watching'),
          throwsArgumentError,
        );
        expect(
          () => repo.setBookmarkStatus(
            'vault',
            'vault:1',
            'watching',
            title: 'Скрытый',
          ),
          throwsArgumentError,
        );
        expect(
          () => repo.setBookmarkStatus(
            'standard',
            'yts:missing',
            'watching',
            title: '   ',
          ),
          throwsArgumentError,
        );
        expect(
          () => repo.listBookmarksByStatus('vault', 'watching'),
          throwsArgumentError,
        );
        expect(
          () => repo.listBookmarksByStatus('standard', 'nope'),
          throwsArgumentError,
        );
        expect(
          () => repo.listBookmarksByStatus('standard', ''),
          throwsArgumentError,
        );
        expect(() => repo.getBookmark('vault', 'vault:1'), throwsArgumentError);
        expect(
          () => repo.listBookmarks('standard', status: 'nope'),
          throwsArgumentError,
        );
      },
    );
  });

  group('library export/import', () {
    late AppDatabase sourceDb;
    late LibraryRepository source;
    late AppDatabase targetDb;
    late LibraryRepository target;

    setUp(() async {
      sourceDb = openMemoryDatabase();
      source = LibraryRepository(sourceDb);
      targetDb = openMemoryDatabase();
      target = LibraryRepository(targetDb);
      await _seedStandard(source);
      await source.saveProgress(
        profileType: 'kids',
        mediaId: 'kids:1',
        title: 'Мультфильм',
        positionMs: 5000,
        durationMs: 60000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(3000),
      );
    });

    tearDown(() async {
      await sourceDb.close();
      await targetDb.close();
    });

    test(
      'export format includes version/profile and excludes caches',
      () async {
        final raw = await source.exportLibrary('standard');
        final decoded = jsonDecode(raw) as Map<String, dynamic>;
        expect(decoded['format'], 1);
        expect(decoded['profile'], 'standard');
        expect(decoded['watch_progress'], hasLength(2));
        expect(decoded['bookmarks'], hasLength(2));
        final bookmarks = decoded['bookmarks'] as List;
        expect(bookmarks.map((b) => (b as Map)['status']).toSet(), {
          'completed',
          'planned',
        });
        final settings = decoded['settings'] as List;
        final scopes = settings.map((s) => (s as Map)['scope']).toSet();
        expect(scopes, contains('player'));
        expect(scopes, contains('search'));
        expect(scopes, isNot(contains('sync')));
        expect(scopes, isNot(contains('downloads')));
        expect(raw, isNot(contains('Мультфильм')));
        expect(() => source.exportLibrary('vault'), throwsArgumentError);
        expect(() => source.exportLibrary(''), throwsArgumentError);
      },
    );

    test(
      'roundtrip export -> import restores progress/bookmarks/settings',
      () async {
        final raw = await source.exportLibrary('standard');
        final result = await target.importLibrary('standard', raw);
        expect(result.importedProgress, 2);
        expect(result.importedBookmarks, 2);
        expect(result.importedSettings, 2);
        expect(result.skipped, 0);
        expect(result.imported, 6);
        expect(result.summaryRu(), contains('Импорт завершён'));

        final progress = await target.getProgress('standard', 'yts:1');
        expect(progress, isNotNull);
        expect(progress!.title, 'Матрица');
        expect(progress.positionMs, 120000);
        expect(progress.durationMs, 8100000);
        expect(progress.audioTrack, 'ru-dub');
        expect(progress.sourceId, 'yts:1:abc');
        expect(
          (await target.getProgress(
            'standard',
            'yts:2',
            episodeKey: 's1e2',
          ))!.positionMs,
          30000,
        );

        final favorite = (await target.listBookmarksByStatus(
          'standard',
          'completed',
        )).single;
        expect(favorite.mediaId, 'yts:1');
        expect(favorite.listType, LibraryRepository.listFavorite);
        expect(favorite.year, 1999);
        expect(favorite.imdbId, 'tt0133093');
        final watchlist = (await target.listBookmarksByStatus(
          'standard',
          'planned',
        )).single;
        expect(watchlist.mediaId, 'yts:3');
        expect(watchlist.listType, LibraryRepository.listWatchlist);

        expect(await target.getSetting('standard', 'player', 'volume'), '80');
        expect(await target.recentSearches('standard'), ['Дюна']);
        expect(await target.getSetting('standard', 'sync', 'snapshot'), isNull);
        // Kids data was not exported into the standard profile.
        expect(await target.getProgress('kids', 'kids:1'), isNull);
        expect(await target.getProgress('standard', 'kids:1'), isNull);

        // Idempotent repeat.
        final again = await target.importLibrary('standard', raw);
        expect(again.imported, 6);
        expect(await target.listBookmarks('standard'), hasLength(2));
      },
    );

    test('merge mode follows LWW by updatedAt/createdAt', () async {
      await target.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица (новее)',
        positionMs: 500000,
        durationMs: 8100000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(5000),
      );
      await target.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица (новее)',
        listType: LibraryRepository.listFavorite,
      );
      final raw = await source.exportLibrary('standard');
      final result = await target.importLibrary('standard', raw);
      // Older progress/bookmark skipped, new watchlist bookmark imported.
      expect(result.skippedProgress, 1);
      expect(result.importedProgress, 1);
      expect(result.skippedBookmarks, 1);
      expect(result.importedBookmarks, 1);
      expect(result.skippedSettings, 0);
      final progress = await target.getProgress('standard', 'yts:1');
      expect(progress!.title, 'Матрица (новее)');
      expect(progress.positionMs, 500000);
      final bookmark = await target.getBookmark('standard', 'yts:1');
      expect(bookmark!.title, 'Матрица (новее)');
      expect(bookmark.status, '');

      // A newer incoming progress overwrites.
      final newer = jsonDecode(raw) as Map<String, dynamic>;
      final entries = newer['watch_progress'] as List;
      final newestEntry = entries.cast<Map<String, dynamic>>().firstWhere(
        (entry) => entry['media_id'] == 'yts:1',
      );
      newestEntry['updated_at'] = 9000;
      newestEntry['position_ms'] = 900000;
      final newerResult = await target.importLibrary(
        'standard',
        jsonEncode(newer),
      );
      expect(newerResult.importedProgress, 2);
      expect(
        (await target.getProgress('standard', 'yts:1'))!.positionMs,
        900000,
      );
    });

    test(
      'replace mode swaps profile data and keeps other profiles/caches',
      () async {
        await target.saveProgress(
          profileType: 'standard',
          mediaId: 'old:1',
          title: 'Старое',
          positionMs: 10000,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(100),
        );
        await target.toggleBookmark(
          profileType: 'standard',
          mediaId: 'old:1',
          title: 'Старая закладка',
        );
        await target.setSetting('standard', 'player', 'volume', '10');
        await target.setSetting(
          'standard',
          'sync',
          'snapshot',
          '{"device":"keep"}',
        );
        await target.setSetting(
          'standard',
          'downloads',
          'directory',
          '/tmp/keep-downloads',
        );
        await target.saveProgress(
          profileType: 'kids',
          mediaId: 'kids:keep',
          title: 'Детский',
          positionMs: 20000,
          updatedAt: DateTime.fromMillisecondsSinceEpoch(100),
        );
        await target.upsertDownload(
          DownloadTasksCompanion.insert(
            id: 'dl-keep',
            profileType: 'standard',
            mediaId: 'yts:1',
            title: 'Загрузка',
            url: 'https://cdn.example/film.mp4',
            filePath: '/tmp/film.mp4',
            createdAt: 1,
            updatedAt: 1,
          ),
        );
        final raw = await source.exportLibrary('standard');
        final result = await target.importLibrary(
          'standard',
          raw,
          importMode: LibraryRepository.importModeReplace,
        );
        expect(result.imported, 6);
        expect(await target.getProgress('standard', 'old:1'), isNull);
        expect(await target.getBookmark('standard', 'old:1'), isNull);
        expect(
          (await target.getProgress('standard', 'yts:1'))!.title,
          'Матрица',
        );
        expect(await target.getSetting('standard', 'player', 'volume'), '80');
        expect(
          await target.getSetting('standard', 'sync', 'snapshot'),
          '{"device":"keep"}',
        );
        expect(
          await target.getSetting('standard', 'downloads', 'directory'),
          '/tmp/keep-downloads',
        );
        expect(
          (await target.getProgress('kids', 'kids:keep'))!.title,
          'Детский',
        );
        expect(await target.getDownload('dl-keep'), isNotNull);
      },
    );

    test('import validates input and reports Russian errors', () async {
      expect(() => target.importLibrary('vault', '{}'), throwsArgumentError);
      expect(
        () => target.importLibrary('standard', '{}', importMode: 'other'),
        throwsArgumentError,
      );
      await expectLater(
        () => target.importLibrary('standard', '   '),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Пустой JSON'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary('standard', '{не json'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Некорректный JSON'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary('standard', '[]'),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Ожидался JSON-объект'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary(
          'standard',
          jsonEncode({'format': 2, 'profile': 'standard'}),
        ),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Неподдерживаемая версия'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary(
          'standard',
          jsonEncode({'format': 1, 'profile': 'vault'}),
        ),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Vault'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary(
          'standard',
          jsonEncode({'format': 1, 'watch_progress': 'oops'}),
        ),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('watch_progress'),
          ),
        ),
      );
      await expectLater(
        () => target.importLibrary(
          'standard',
          jsonEncode({
            'format': 1,
            'bookmarks': List<Object?>.filled(5001, <String, Object?>{}),
          }),
        ),
        throwsA(
          isA<FormatException>().having(
            (e) => e.message,
            'message',
            contains('Слишком много записей'),
          ),
        ),
      );

      // Individually malformed records are skipped and counted.
      final mixed = jsonEncode({
        'format': 1,
        'profile': 'standard',
        'watch_progress': [
          {
            'media_id': 'yts:ok',
            'title': 'Хорошая запись',
            'position_ms': 1500,
            'duration_ms': 60000,
            'updated_at': 100,
          },
          {'media_id': '', 'title': 'Без id'},
          {'media_id': 'yts:bad', 'position_ms': 'not-a-number'},
          'not-a-map',
        ],
        'bookmarks': [
          {
            'media_id': 'yts:b1',
            'title': 'Закладка',
            'list_type': 'favorite',
            'status': 'watching',
            'created_at': 100,
          },
          {
            'media_id': 'yts:b2',
            'title': 'Плохой статус',
            'status': 'invalid',
            'created_at': 100,
          },
          {
            'media_id': 'yts:b3',
            'title': 'Плохой список',
            'list_type': 'other',
            'created_at': 100,
          },
        ],
        'settings': [
          {'scope': 'player', 'name': 'volume', 'value': '55', 'updated_at': 5},
          {'scope': 'sync', 'name': 'snapshot', 'value': '{}', 'updated_at': 5},
          {'scope': '', 'name': 'x', 'value': '1', 'updated_at': 5},
        ],
      });
      final result = await target.importLibrary('standard', mixed);
      expect(result.importedProgress, 1);
      expect(result.skippedProgress, 3);
      expect(result.importedBookmarks, 1);
      expect(result.skippedBookmarks, 2);
      expect(result.importedSettings, 1);
      expect(result.skippedSettings, 2);
      expect(
        (await target.getProgress('standard', 'yts:ok'))!.positionMs,
        1500,
      );
      expect(
        (await target.getBookmark('standard', 'yts:b1'))!.status,
        'watching',
      );
      expect(await target.getSetting('standard', 'player', 'volume'), '55');
      expect(await target.getSetting('standard', 'sync', 'snapshot'), isNull);

      // Fields over the size limits are rejected (record skipped, not stored).
      final tooLong = await target.importLibrary(
        'standard',
        jsonEncode({
          'format': 1,
          'watch_progress': [
            {'media_id': 'yts:long', 'title': 'x' * 501, 'updated_at': 1},
          ],
        }),
      );
      expect(tooLong.importedProgress, 0);
      expect(tooLong.skippedProgress, 1);
      expect(await target.getProgress('standard', 'yts:long'), isNull);
    });

    test(
      'import into kids profile is rejected (fail-closed isolation)',
      () async {
        final raw = await source.exportLibrary('standard');
        await expectLater(
          () => target.importLibrary('kids', raw),
          throwsA(
            isA<ArgumentError>().having(
              (e) => e.message,
              'message',
              contains('детском профиле'),
            ),
          ),
        );
        expect(await target.listBookmarks('standard'), isEmpty);
        expect(await target.listBookmarks('kids'), isEmpty);
        expect(await target.getProgress('standard', 'yts:1'), isNull);
        expect(await target.getProgress('kids', 'yts:1'), isNull);
      },
    );
  });

  group('LibraryScreen UI', () {
    testWidgets('shows statuses tab, badges and changes status via menu', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(900, 800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.setBookmarkStatus(
        'standard',
        'yts:1',
        'watching',
        title: 'Смотрю сейчас',
        listType: LibraryRepository.listFavorite,
      );
      await repo.setBookmarkStatus(
        'standard',
        'yts:2',
        'planned',
        title: 'В планах тайтл',
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:3',
        title: 'Без статуса',
        listType: LibraryRepository.listFavorite,
      );
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Статусы (2)'), findsOneWidget);

      await tester.ensureVisible(find.text('Избранное (2)'));
      await tester.tap(find.text('Избранное (2)'));
      await tester.pumpAndSettle();
      expect(find.text('Смотрю сейчас'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('library-status-badge-standard|yts:1')),
        findsOneWidget,
      );
      expect(find.text('Смотрю'), findsOneWidget);

      await tester.ensureVisible(find.text('Статусы (2)'));
      await tester.tap(find.text('Статусы (2)'));
      await tester.pumpAndSettle();
      expect(find.text('Смотрю сейчас'), findsOneWidget);
      expect(find.text('В планах тайтл'), findsOneWidget);
      expect(find.text('Без статуса'), findsNothing);

      // Filter by planned.
      await tester.tap(
        find.byKey(const ValueKey('library-status-filter-planned')),
      );
      await tester.pumpAndSettle();
      expect(find.text('В планах тайтл'), findsOneWidget);
      expect(find.text('Смотрю сейчас'), findsNothing);
      await tester.tap(find.byKey(const ValueKey('library-status-filter-all')));
      await tester.pumpAndSettle();

      // Change "Смотрю сейчас" to completed through the status menu.
      await tester.tap(
        find.byKey(const ValueKey('library-status-menu-standard|yts:1')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Просмотрено').last);
      await tester.pumpAndSettle();
      expect(
        (await repo.getBookmark('standard', 'yts:1'))!.status,
        'completed',
      );
      expect(find.text('Просмотрено'), findsWidgets);
      expect(find.text('Статусы (2)'), findsOneWidget);

      // Clear status via menu.
      await tester.tap(
        find.byKey(const ValueKey('library-status-menu-standard|yts:2')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Убрать статус').last);
      await tester.pumpAndSettle();
      expect((await repo.getBookmark('standard', 'yts:2'))!.status, '');
      expect(find.text('Статусы (1)'), findsOneWidget);
    });

    testWidgets('exports JSON to clipboard and imports with replace mode', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(900, 800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        positionMs: 90000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.setBookmarkStatus(
        'standard',
        'yts:1',
        'planned',
        title: 'Матрица',
        listType: LibraryRepository.listFavorite,
      );

      final clipboard = <String>[];
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (call) async {
          if (call.method == 'Clipboard.setData') {
            final args = call.arguments as Map<dynamic, dynamic>;
            clipboard.add(args['text'] as String);
          }
          return null;
        },
      );
      addTearDown(
        () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          SystemChannels.platform,
          null,
        ),
      );

      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Export dialog + copy to clipboard.
      await tester.tap(find.byKey(const ValueKey('library-export-button')));
      await tester.pumpAndSettle();
      expect(find.text('Экспорт библиотеки'), findsOneWidget);
      final exportedText = tester
          .widget<SelectableText>(
            find.byKey(const ValueKey('library-export-json')),
          )
          .data!;
      final decoded = jsonDecode(exportedText) as Map<String, dynamic>;
      expect(decoded['format'], 1);
      expect(decoded['profile'], 'standard');
      await tester.tap(find.byKey(const ValueKey('library-copy-json-button')));
      await tester.pumpAndSettle();
      expect(clipboard.single, exportedText);
      expect(find.text('JSON скопирован в буфер обмена'), findsOneWidget);
      await tester.tap(find.text('Закрыть'));
      await tester.pumpAndSettle();

      // Wipe local data to verify replace import restores everything.
      await repo.clearHistory('standard');
      await repo.removeBookmark('standard', 'yts:1');
      await tester.tap(find.byTooltip('Обновить'));
      await tester.pumpAndSettle();
      expect(find.text('Нет незавершённых просмотров'), findsOneWidget);

      // Import dialog: invalid JSON shows a Russian error.
      await tester.tap(find.byKey(const ValueKey('library-import-button')));
      await tester.pumpAndSettle();
      expect(find.text('Импорт библиотеки'), findsOneWidget);
      await tester.enterText(
        find.byKey(const ValueKey('library-import-field')),
        'не json',
      );
      await tester.tap(find.byKey(const ValueKey('library-import-submit')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Некорректный JSON'), findsOneWidget);

      // Replace import succeeds and refreshes the lists.
      await tester.enterText(
        find.byKey(const ValueKey('library-import-field')),
        exportedText,
      );
      await tester.tap(find.text('Заменить'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Режим «Заменить»'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('library-import-submit')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Импорт завершён'), findsOneWidget);
      expect(find.text('Продолжить (1)'), findsOneWidget);
      expect(find.text('Избранное (1)'), findsOneWidget);
      expect(find.text('Матрица'), findsOneWidget);
      expect((await repo.getBookmark('standard', 'yts:1'))!.status, 'planned');
    });
  });

  testWidgets('CardSheet sets a status on a non-bookmarked title', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(900, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final db = openMemoryDatabase();
    addTearDown(db.close);
    final repo = LibraryRepository(db);
    final client = MockClient((request) async {
      final path = request.url.path;
      if (path == '/api/v1/localization/config') {
        return _json({
          'enabled': true,
          'target_language': 'ru',
          'default_voice': 'ru-irinia-medium',
          'voices': ['ru-irinia-medium'],
          'modes': ['subtitles', 'voice', 'both'],
        });
      }
      if (path == '/api/v1/catalog/home') {
        return _json({
          'shelves': [
            {
              'id': 'trending',
              'title': 'Тренды недели',
              'items': [
                {
                  'id': 'yts:5',
                  'media_type': 'movie',
                  'category': 'movies',
                  'title': 'Карточка со статусом',
                  'overview': 'Описание.',
                  'genres': ['Драма'],
                },
              ],
            },
          ],
        });
      }
      if (path == '/api/v1/streams/resolve') {
        return _json([
          {
            'source_id': 'kodik:1',
            'provider_name': 'kodik',
            'source_type': 'hls',
            'title': 'Поток',
            'quality': '1080p',
            'play_url': 'https://cdn.example/film.m3u8',
          },
        ]);
      }
      if (path == '/api/v1/catalog/similar') {
        return _json({'items': []});
      }
      return _json({'error': 'not found'}, 404);
    });
    final hub = LocalizationController(
      api: LocalizationApi(client: client),
      store: _MemoryStore(_settings),
    );
    await hub.init();
    final catalog = CatalogController(
      api: OmniHubClient(client: client),
      hub: hub,
    );
    await catalog.init();
    addTearDown(() {
      catalog.dispose();
      hub.dispose();
    });
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Scaffold(
          body: HomeScreen(
            onOpenSettings: () {},
            catalogController: catalog,
            localizationController: hub,
            library: repo,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('Карточка со статусом'),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Карточка со статусом'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('card-status-label')), findsOneWidget);
    expect(find.text('В библиотеке: без статуса'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('card-status-watching')));
    await tester.pumpAndSettle();
    expect(find.text('В библиотеке: Смотрю'), findsOneWidget);
    final bookmark = await repo.getBookmark('standard', 'yts:5');
    expect(bookmark, isNotNull);
    expect(bookmark!.status, 'watching');
    expect(bookmark.listType, LibraryRepository.listWatchlist);
    expect(bookmark.title, 'Карточка со статусом');

    // Tapping the selected chip again clears the status.
    await tester.tap(find.byKey(const ValueKey('card-status-watching')));
    await tester.pumpAndSettle();
    expect(find.text('В библиотеке: без статуса'), findsOneWidget);
    expect((await repo.getBookmark('standard', 'yts:5'))!.status, '');
  });
}
