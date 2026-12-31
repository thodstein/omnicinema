import 'dart:convert';

import 'package:drift/drift.dart' show Value, driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';

const _matrix = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
  posterUrl: 'https://img.example/matrix.jpg',
  backdropUrl: 'https://img.example/matrix-bg.jpg',
  genres: ['Боевик', 'Фантастика'],
  overview: 'Хакер узнаёт правду о реальности.',
);

const _dune = MediaCard(
  id: 'tmdb:438631',
  mediaType: 'movie',
  category: 'movies',
  title: 'Дюна',
  year: 2021,
  posterUrl: 'https://img.example/dune.jpg',
);

Future<void> _expectStateError(Future<void> Function() action, String text) {
  return expectLater(
    action,
    throwsA(
      isA<StateError>().having(
        (error) => error.message.toString(),
        'message',
        contains(text),
      ),
    ),
  );
}

Future<void> _expectFormatError(
  LibraryRepository repo,
  Object? payload,
  String text,
) {
  return expectLater(
    () => repo.importLibrary(
      'standard',
      payload is String ? payload : jsonEncode(payload),
    ),
    throwsA(
      isA<FormatException>().having(
        (error) => error.message,
        'message',
        contains(text),
      ),
    ),
  );
}

Map<String, dynamic> _collectionJson({
  String id = 'col-1',
  String name = 'Классика',
  int createdAt = 100,
  int updatedAt = 200,
  List<Object?>? items,
}) => <String, dynamic>{
  'id': id,
  'name': name,
  'created_at': createdAt,
  'updated_at': updatedAt,
  'items': items ?? const <Object?>[],
};

Map<String, dynamic> _itemJson({
  String mediaId = 'yts:1',
  String title = 'Матрица',
  String mediaType = 'movie',
  String posterUrl = 'https://img.example/matrix.jpg',
  String backdropUrl = '',
  int year = 1999,
  String mediaJson = '{}',
  int addedAt = 100,
}) => <String, dynamic>{
  'media_id': mediaId,
  'title': title,
  'media_type': mediaType,
  'poster_url': posterUrl,
  'backdrop_url': backdropUrl,
  'year': year,
  'media_json': mediaJson,
  'added_at': addedAt,
};

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('schema v6', () {
    test('fresh database has schema version 6 and collection tables', () async {
      final db = openMemoryDatabase();
      addTearDown(db.close);
      expect(db.schemaVersion, 6);
      final version = await db.customSelect('PRAGMA user_version').getSingle();
      expect(version.data.values.first, 6);
      final tables = await db
          .customSelect(
            "SELECT name FROM sqlite_master WHERE type = 'table' "
            "AND name IN ('collections', 'collection_items') ORDER BY name",
          )
          .get();
      expect(tables.map((row) => row.read<String>('name')).toList(), [
        'collection_items',
        'collections',
      ]);
    });
  });

  group('collections CRUD', () {
    late AppDatabase db;
    late LibraryRepository repo;

    setUp(() {
      db = openMemoryDatabase();
      repo = LibraryRepository(db);
    });

    tearDown(() async {
      await db.close();
    });

    test('create, list, rename and delete with validation', () async {
      expect(LibraryRepository.maxCollectionsPerProfile, 100);
      expect(LibraryRepository.maxCollectionItems, 500);
      expect(LibraryRepository.maxCollectionNameLength, 60);

      final first = await repo.createCollection(
        'standard',
        '  Классика  ',
        nowMs: 1000,
      );
      expect(first.name, 'Классика');
      expect(first.createdAtMs, 1000);
      expect(first.updatedAtMs, 1000);
      expect(first.itemCount, 0);
      expect(RegExp(r'^[0-9a-f]{16}$').hasMatch(first.id), isTrue);

      final second = await repo.createCollection(
        'standard',
        'На вечер',
        nowMs: 2000,
      );
      expect(await repo.listCollections('standard'), hasLength(2));
      expect(
        (await repo.listCollections('standard')).map((c) => c.name).toList(),
        ['На вечер', 'Классика'],
      );

      // Duplicate names are rejected case-insensitively within a profile.
      await _expectStateError(
        () => repo.createCollection('standard', 'классика'),
        'уже есть',
      );
      // Same name in another profile is fine.
      final kids = await repo.createCollection('kids', 'Классика', nowMs: 3000);
      expect(kids.name, 'Классика');
      // Empty/oversized names are rejected.
      expect(
        () => repo.createCollection('standard', '   '),
        throwsArgumentError,
      );
      expect(
        () => repo.createCollection('standard', 'x' * 61),
        throwsArgumentError,
      );

      // Adding an item touches updatedAt and reorders the list.
      expect(
        await repo.addToCollection('standard', first.id, _matrix, nowMs: 3000),
        isTrue,
      );
      final afterAdd = await repo.listCollections('standard');
      expect(afterAdd.first.id, first.id);
      expect(afterAdd.first.itemCount, 1);
      expect(afterAdd.first.updatedAtMs, 3000);
      expect(afterAdd.last.id, second.id);

      // Rename: trims, rejects duplicates of other collections, allows
      // changing only the case of its own name, returns null when missing.
      expect(await repo.renameCollection('standard', 'missing', 'X'), isNull);
      await _expectStateError(
        () => repo.renameCollection('standard', first.id, 'на вечер'),
        'уже есть',
      );
      final renamed = await repo.renameCollection(
        'standard',
        first.id,
        '  КЛАССИКА  ',
        nowMs: 4000,
      );
      expect(renamed!.name, 'КЛАССИКА');
      expect(renamed.updatedAtMs, 4000);
      expect(renamed.createdAtMs, 1000);
      expect(renamed.itemCount, 1);
      expect(
        () => repo.renameCollection('standard', first.id, 'x' * 61),
        throwsArgumentError,
      );

      // Delete removes the collection and its items.
      await repo.deleteCollection('standard', first.id);
      final remaining = await repo.listCollections('standard');
      expect(remaining.map((c) => c.id).toList(), [second.id]);
      expect(await repo.listCollectionItems('standard', first.id), isEmpty);
      // Deleting a missing collection is a no-op.
      await repo.deleteCollection('standard', 'missing');
      expect(await repo.listCollections('kids'), hasLength(1));
    });

    test('add/remove items, snapshots and collectionsForMedia', () async {
      final classics = await repo.createCollection(
        'standard',
        'Классика',
        nowMs: 100,
      );
      final evening = await repo.createCollection(
        'standard',
        'На вечер',
        nowMs: 200,
      );
      final kids = await repo.createCollection('kids', 'Детям', nowMs: 300);

      // Missing collection -> false.
      expect(
        await repo.addToCollection('standard', 'missing', _matrix),
        isFalse,
      );
      expect(
        await repo.addToCollection(
          'standard',
          classics.id,
          _matrix,
          nowMs: 300,
        ),
        isTrue,
      );
      // Idempotent: existing item is kept unchanged and returns false.
      expect(
        await repo.addToCollection(
          'standard',
          classics.id,
          _matrix,
          nowMs: 400,
        ),
        isFalse,
      );
      expect(
        await repo.addToCollection('standard', classics.id, _dune, nowMs: 500),
        isTrue,
      );
      await repo.addToCollection('standard', evening.id, _matrix, nowMs: 600);
      await repo.addToCollection('kids', kids.id, _dune, nowMs: 700);

      final items = await repo.listCollectionItems('standard', classics.id);
      expect(items.map((i) => i.mediaId).toList(), [_dune.id, _matrix.id]);
      final matrixItem = items.last;
      expect(matrixItem.collectionId, classics.id);
      expect(matrixItem.title, 'Матрица');
      expect(matrixItem.mediaType, 'movie');
      expect(matrixItem.posterUrl, _matrix.posterUrl);
      expect(matrixItem.backdropUrl, _matrix.backdropUrl);
      expect(matrixItem.year, 1999);
      expect(matrixItem.addedAtMs, 300);
      expect(matrixItem.mediaJson['id'], _matrix.id);
      final restored = matrixItem.toMediaCard();
      expect(restored, isNotNull);
      expect(restored!.title, 'Матрица');
      expect(restored.imdbId, 'tt0133093');
      expect(restored.posterUrl, _matrix.posterUrl);
      expect(restored.backdropUrl, _matrix.backdropUrl);
      expect(restored.genres, ['Боевик', 'Фантастика']);
      expect(restored.overview, _matrix.overview);

      final duneItem = items.first;
      expect(duneItem.toMediaCard()!.year, 2021);

      // collectionsForMedia is profile-scoped.
      expect(await repo.collectionsForMedia('standard', _matrix.id), {
        classics.id,
        evening.id,
      });
      expect(await repo.collectionsForMedia('kids', _matrix.id), isEmpty);
      expect(await repo.collectionsForMedia('kids', _dune.id), {kids.id});

      // Adding with empty id is rejected.
      expect(
        () => repo.addToCollection(
          'standard',
          classics.id,
          const MediaCard(
            id: '   ',
            mediaType: 'movie',
            category: '',
            title: 'Без id',
          ),
        ),
        throwsArgumentError,
      );

      // Remove touches collection updatedAt and returns whether it existed.
      expect(
        await repo.removeFromCollection(
          'standard',
          classics.id,
          _dune.id,
          nowMs: 800,
        ),
        isTrue,
      );
      expect(
        await repo.removeFromCollection('standard', classics.id, _dune.id),
        isFalse,
      );
      final afterRemove = (await repo.listCollections('standard'))
          .firstWhere((c) => c.id == classics.id);
      expect(afterRemove.itemCount, 1);
      expect(afterRemove.updatedAtMs, 800);

      // A corrupt snapshot stays readable as columns but toMediaCard is null.
      await db
          .into(db.collectionItems)
          .insert(
            CollectionItemsCompanion.insert(
              key: LibraryRepository.collectionItemKey(
                'standard',
                classics.id,
                'broken:1',
              ),
              profileType: 'standard',
              collectionId: classics.id,
              mediaId: 'broken:1',
              title: 'Повреждённый',
              mediaJson: const Value('{not json'),
              addedAt: 900,
            ),
          );
      final broken = (await repo.listCollectionItems(
        'standard',
        classics.id,
      )).firstWhere((i) => i.mediaId == 'broken:1');
      expect(broken.mediaJson, isEmpty);
      expect(broken.toMediaCard(), isNull);
    });

    test('collections and items are rejected for the vault profile', () async {
      expect(
        () => repo.createCollection('vault', 'Скрытое'),
        throwsArgumentError,
      );
      expect(
        () => repo.renameCollection('vault', 'x', 'Скрытое'),
        throwsArgumentError,
      );
      expect(() => repo.deleteCollection('vault', 'x'), throwsArgumentError);
      expect(() => repo.listCollections('vault'), throwsArgumentError);
      expect(() => repo.listCollectionItems('vault', 'x'), throwsArgumentError);
      expect(
        () => repo.addToCollection('vault', 'x', _matrix),
        throwsArgumentError,
      );
      expect(
        () => repo.removeFromCollection('vault', 'x', _matrix.id),
        throwsArgumentError,
      );
      expect(
        () => repo.collectionsForMedia('vault', _matrix.id),
        throwsArgumentError,
      );
    });

    test('enforces the collections and items limits', () async {
      for (var i = 0; i < LibraryRepository.maxCollectionsPerProfile; i++) {
        await repo.createCollection(
          'standard',
          'Коллекция $i',
          nowMs: 1000 + i,
        );
      }
      await _expectStateError(
        () => repo.createCollection('standard', 'Лишняя'),
        'Достигнут лимит коллекций (100)',
      );
      // Duplicate check wins over the limit for an existing name.
      await _expectStateError(
        () => repo.createCollection('standard', 'коллекция 0'),
        'уже есть',
      );

      final collection = await repo.createCollection(
        'kids',
        'Большая',
        nowMs: 1,
      );
      for (var i = 0; i < LibraryRepository.maxCollectionItems; i++) {
        final added = await repo.addToCollection(
          'kids',
          collection.id,
          MediaCard(
            id: 'media:$i',
            mediaType: 'movie',
            category: 'movies',
            title: 'Тайтл $i',
          ),
          nowMs: 100 + i,
        );
        expect(added, isTrue);
      }
      expect(
        (await repo.listCollections('kids')).single.itemCount,
        LibraryRepository.maxCollectionItems,
      );
      await _expectStateError(
        () => repo.addToCollection(
          'kids',
          collection.id,
          const MediaCard(
            id: 'media:overflow',
            mediaType: 'movie',
            category: 'movies',
            title: 'Переполнение',
          ),
        ),
        'Достигнут лимит тайтлов в коллекции (500)',
      );
      // Existing items remain idempotent at the limit.
      expect(
        await repo.addToCollection(
          'kids',
          collection.id,
          const MediaCard(
            id: 'media:0',
            mediaType: 'movie',
            category: 'movies',
            title: 'Тайтл 0',
          ),
        ),
        isFalse,
      );
    });
  });

  group('collections export/import', () {
    late AppDatabase sourceDb;
    late LibraryRepository source;
    late AppDatabase targetDb;
    late LibraryRepository target;

    setUp(() async {
      sourceDb = openMemoryDatabase();
      source = LibraryRepository(sourceDb);
      targetDb = openMemoryDatabase();
      target = LibraryRepository(targetDb);
    });

    tearDown(() async {
      await sourceDb.close();
      await targetDb.close();
    });

    Future<void> seedSource() async {
      final classics = await source.createCollection(
        'standard',
        'Классика',
        nowMs: 1000,
      );
      final evening = await source.createCollection(
        'standard',
        'На вечер',
        nowMs: 2000,
      );
      await source.addToCollection(
        'standard',
        classics.id,
        _matrix,
        nowMs: 1100,
      );
      await source.addToCollection('standard', classics.id, _dune, nowMs: 1200);
      await source.addToCollection(
        'standard',
        evening.id,
        _matrix,
        nowMs: 2100,
      );
    }

    test(
      'export includes collections with items and round-trips on merge',
      () async {
        await seedSource();
        final raw = await source.exportLibrary('standard');
        final decoded = jsonDecode(raw) as Map<String, dynamic>;
        expect(decoded['format'], 1);
        final collections = (decoded['collections'] as List)
            .cast<Map<String, dynamic>>();
        expect(collections, hasLength(2));
        final evening = collections.firstWhere((c) => c['name'] == 'На вечер');
        expect(
          evening.keys,
          containsAll(['id', 'name', 'created_at', 'updated_at', 'items']),
        );
        final eveningItems = (evening['items'] as List)
            .cast<Map<String, dynamic>>();
        expect(eveningItems.single['media_id'], _matrix.id);
        expect(eveningItems.single['title'], 'Матрица');
        expect(eveningItems.single['poster_url'], _matrix.posterUrl);
        final classical = collections.firstWhere(
          (c) => c['name'] == 'Классика',
        );
        expect((classical['items'] as List), hasLength(2));
        final matrixJson = (classical['items'] as List)
            .cast<Map<String, dynamic>>()
            .firstWhere((i) => i['media_id'] == _matrix.id);
        expect(matrixJson['added_at'], 1100);
        expect(
          (jsonDecode(matrixJson['media_json'] as String) as Map)['title'],
          'Матрица',
        );

        final result = await target.importLibrary('standard', raw);
        expect(result.importedCollections, 2);
        expect(result.importedCollectionItems, 3);
        expect(result.skippedCollections, 0);
        expect(result.skippedCollectionItems, 0);
        expect(result.summaryRu(), contains('коллекции: 2'));

        final list = await target.listCollections('standard');
        expect(list.map((c) => c.name).toList(), ['На вечер', 'Классика']);
        expect(list.first.itemCount, 1);
        expect(list.last.itemCount, 2);
        final items = await target.listCollectionItems(
          'standard',
          list.last.id,
        );
        expect(items.map((i) => i.mediaId).toList(), [_dune.id, _matrix.id]);
        final restoredMatrix = items.last.toMediaCard();
        expect(restoredMatrix, isNotNull);
        expect(restoredMatrix!.imdbId, 'tt0133093');
        expect(restoredMatrix.genres, ['Боевик', 'Фантастика']);
        expect(items.last.posterUrl, _matrix.posterUrl);
        expect(items.last.backdropUrl, _matrix.backdropUrl);
        expect(
          await target.collectionsForMedia('standard', _matrix.id),
          list.map((c) => c.id).toSet(),
        );

        // Re-importing the same dump is idempotent.
        final again = await target.importLibrary('standard', raw);
        expect(again.importedCollections, 2);
        expect(again.importedCollectionItems, 3);
        expect(await target.listCollections('standard'), hasLength(2));
      },
    );

    test(
      'merge follows LWW by updatedAt for collections and addedAt for items',
      () async {
        await seedSource();
        final raw = await source.exportLibrary('standard');
        await target.importLibrary('standard', raw);
        final dump = jsonDecode(raw) as Map<String, dynamic>;
        final collections = (dump['collections'] as List)
            .cast<Map<String, dynamic>>();
        final classical = collections.firstWhere(
          (c) => c['name'] == 'Классика',
        );
        final evening = collections.firstWhere((c) => c['name'] == 'На вечер');
        final newerClassical = <String, dynamic>{
          ...classical,
          'name': 'Классика (обновлено)',
          'updated_at': 9000,
          'items': [
            ...(classical['items'] as List).cast<Map<String, dynamic>>().map(
              (item) => {...item, 'added_at': 500},
            ),
          ],
        };
        final olderEvening = <String, dynamic>{
          ...evening,
          'name': 'На вечер (старое)',
          'updated_at': 100,
          'items': [
            ...(evening['items'] as List).cast<Map<String, dynamic>>().map(
              (item) => {...item, 'added_at': 1},
            ),
            _itemJson(
              mediaId: 'yts:new',
              title: 'Новый тайтл',
              mediaJson: '{"id":"yts:new","title":"Новый тайтл"}',
              addedAt: 99999,
            ),
          ],
        };
        final mixed = <String, dynamic>{
          ...dump,
          'collections': [newerClassical, olderEvening],
        };
        final result = await target.importLibrary(
          'standard',
          jsonEncode(mixed),
        );
        expect(result.importedCollections, 1);
        expect(result.skippedCollections, 1);
        expect(result.importedCollectionItems, 1);
        expect(result.skippedCollectionItems, 3);

        final list = await target.listCollections('standard');
        final updatedClassical = list.firstWhere(
          (c) => c.id == classical['id'],
        );
        expect(updatedClassical.name, 'Классика (обновлено)');
        expect(updatedClassical.updatedAtMs, 9000);
        final unchangedEvening = list.firstWhere((c) => c.id == evening['id']);
        expect(unchangedEvening.name, 'На вечер');
        expect(unchangedEvening.updatedAtMs, 2100);
        expect(unchangedEvening.itemCount, 2);
        final eveningItems = await target.listCollectionItems(
          'standard',
          evening['id'] as String,
        );
        expect(eveningItems.map((i) => i.mediaId).toList(), [
          'yts:new',
          _matrix.id,
        ]);
        final newItem = eveningItems.first;
        expect(newItem.toMediaCard()!.title, 'Новый тайтл');
      },
    );

    test('replace swaps collections only when the dump includes the section', () async {
      await seedSource();
      final raw = await source.exportLibrary('standard');
      final old = await target.createCollection(
        'standard',
        'Старая коллекция',
        nowMs: 10,
      );
      await target.addToCollection('standard', old.id, _dune, nowMs: 20);
      final kids = await target.createCollection('kids', 'Детям', nowMs: 30);
      await target.addToCollection('kids', kids.id, _dune, nowMs: 40);

      final result = await target.importLibrary(
        'standard',
        raw,
        importMode: LibraryRepository.importModeReplace,
      );
      expect(result.importedCollections, 2);
      expect(result.importedCollectionItems, 3);
      final list = await target.listCollections('standard');
      expect(list.map((c) => c.name).toSet(), {'Классика', 'На вечер'});
      expect(list.any((c) => c.name == 'Старая коллекция'), isFalse);
      expect(await target.listCollectionItems('standard', old.id), isEmpty);
      // Other profiles are untouched and imported children belong to standard.
      expect((await target.listCollections('kids')).single.name, 'Детям');
      expect(await target.listCollectionItems('kids', kids.id), hasLength(1));

      // A dump without the "collections" key leaves collections intact in both
      // replace and merge modes.
      final stripped = jsonDecode(raw) as Map<String, dynamic>;
      stripped.remove('collections');
      final strippedRaw = jsonEncode(stripped);
      final replaceNoCollections = await target.importLibrary(
        'standard',
        strippedRaw,
        importMode: LibraryRepository.importModeReplace,
      );
      expect(replaceNoCollections.importedCollections, 0);
      expect(
        (await target.listCollections('standard')).map((c) => c.name).toSet(),
        {'Классика', 'На вечер'},
      );
      final mergeNoCollections = await target.importLibrary(
        'standard',
        strippedRaw,
      );
      expect(mergeNoCollections.importedCollections, 0);
      expect(await target.listCollections('standard'), hasLength(2));
    });

    test('replace without collections key keeps existing collections and kids isolation', () async {
      final existing = await target.createCollection(
        'standard',
        'Сохранить',
        nowMs: 50,
      );
      await target.addToCollection('standard', existing.id, _matrix, nowMs: 60);
      final result = await target.importLibrary(
        'standard',
        jsonEncode({
          'format': 1,
          'profile': 'standard',
          'watch_progress': <Object?>[],
          'bookmarks': <Object?>[],
          'settings': <Object?>[],
        }),
        importMode: LibraryRepository.importModeReplace,
      );
      expect(result.imported, 0);
      final list = await target.listCollections('standard');
      expect(list.single.name, 'Сохранить');
      expect(list.single.itemCount, 1);
    });

    test(
      'import validates collection shape and limits with Russian errors',
      () async {
        await _expectFormatError(target, {
          'format': 1,
          'collections': 'oops',
        }, 'Поле collections должно быть массивом');
        await _expectFormatError(target, {
          'format': 1,
          'collections': List<Object?>.generate(
            101,
            (i) => _collectionJson(id: 'c$i', name: 'Коллекция $i'),
          ),
        }, 'Слишком много коллекций');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(items: List<Object?>.filled(501, _itemJson())),
          ],
        }, 'Слишком много тайтлов в коллекции');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [_collectionJson(name: 'x' * 61)],
        }, 'слишком длинное');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [_collectionJson(name: '   ')],
        }, 'Некорректное название коллекции');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [_collectionJson(id: '')],
        }, 'Некорректный идентификатор коллекции');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            {..._collectionJson(), 'items': 'oops'},
          ],
        }, 'Поле items коллекции должно быть массивом');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(items: [_itemJson(mediaId: '')]),
          ],
        }, 'Некорректный идентификатор тайтла');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(items: [_itemJson(title: 'x' * 501)]),
          ],
        }, 'Некорректные данные тайтла');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(
              items: [_itemJson(posterUrl: 'https://e.example/${'x' * 2048}')],
            ),
          ],
        }, 'Некорректные данные тайтла');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(items: [_itemJson(mediaJson: '{broken')]),
          ],
        }, 'Некорректный снимок тайтла');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            _collectionJson(items: [_itemJson(mediaJson: '[1,2]')]),
          ],
        }, 'Некорректный снимок тайтла');
        await _expectFormatError(target, {
          'format': 1,
          'collections': [
            {
              ..._collectionJson(),
              'items': ['oops'],
            },
          ],
        }, 'Элемент коллекции должен быть объектом');
        await _expectFormatError(target, {
          'format': 1,
          'profile': 'vault',
          'collections': [_collectionJson()],
        }, 'Vault');
        // Nothing was imported by the rejected dumps.
        expect(await target.listCollections('standard'), isEmpty);
        expect(() => target.exportLibrary('vault'), throwsArgumentError);
        expect(
          () => target.importLibrary('vault', jsonEncode({'format': 1})),
          throwsArgumentError,
        );
      },
    );

    test(
      'merge respects the profile collection limit without orphans',
      () async {
        for (var i = 0; i < LibraryRepository.maxCollectionsPerProfile; i++) {
          await target.createCollection(
            'standard',
            'Коллекция $i',
            nowMs: i + 1,
          );
        }
        final full = await target.importLibrary(
          'standard',
          jsonEncode({
            'format': 1,
            'collections': [
              _collectionJson(
                id: 'new-col',
                name: 'Лишняя',
                items: [_itemJson(mediaId: 'yts:x')],
              ),
            ],
          }),
        );
        expect(full.importedCollections, 0);
        expect(full.skippedCollections, 1);
        expect(full.skippedCollectionItems, 1);
        expect(full.importedCollectionItems, 0);
        expect(
          await target.listCollectionItems('standard', 'new-col'),
          isEmpty,
        );
      },
    );

    test('merge enforces the item limit on an existing collection', () async {
      final big = await target.createCollection(
        'standard',
        'Большая',
        nowMs: 1,
      );
      for (var i = 0; i < LibraryRepository.maxCollectionItems; i++) {
        await target.addToCollection(
          'standard',
          big.id,
          MediaCard(
            id: 'k:$i',
            mediaType: 'movie',
            category: 'movies',
            title: 'Тайтл $i',
          ),
          nowMs: 100 + i,
        );
      }
      final overflow = await target.importLibrary(
        'standard',
        jsonEncode({
          'format': 1,
          'collections': [
            _collectionJson(
              id: big.id,
              name: 'Большая (обновлено)',
              updatedAt: 999999,
              items: [
                _itemJson(
                  mediaId: 'k:new',
                  title: 'Лишний тайтл',
                  addedAt: 999999,
                ),
              ],
            ),
          ],
        }),
      );
      expect(overflow.importedCollections, 1);
      expect(overflow.skippedCollections, 0);
      expect(overflow.importedCollectionItems, 0);
      expect(overflow.skippedCollectionItems, 1);
      expect(
        (await target.listCollections('standard')).single.name,
        'Большая (обновлено)',
      );
      expect(
        await target.listCollectionItems('standard', big.id),
        hasLength(LibraryRepository.maxCollectionItems),
      );
      expect(
        (await target.listCollectionItems(
          'standard',
          big.id,
        )).any((item) => item.mediaId == 'k:new'),
        isFalse,
      );
    });
  });
}
