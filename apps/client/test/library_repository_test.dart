import 'dart:io';

import 'package:drift/drift.dart' hide isNull, isNotNull;
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:sqlite3/sqlite3.dart' as sqlite;

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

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
    'watch progress upserts, keeps duration/tracks and lists recent',
    () async {
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        mediaType: 'movie',
        posterUrl: 'https://example/poster.jpg',
        imdbId: 'tt0133093',
        category: 'movies',
        positionMs: 120000,
        durationMs: 8100000,
        sourceId: 'yts:1:abc',
        audioTrack: 'ru-dub',
        subtitleTrack: 'ru-forced',
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      var entry = await repo.getProgress('standard', 'yts:1');
      expect(entry, isNotNull);
      expect(entry!.positionMs, 120000);
      expect(entry.durationMs, 8100000);
      expect(entry.audioTrack, 'ru-dub');
      expect(entry.subtitleTrack, 'ru-forced');
      expect(entry.sourceId, 'yts:1:abc');

      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        positionMs: 240000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
      );
      entry = await repo.getProgress('standard', 'yts:1');
      expect(entry!.positionMs, 240000);
      expect(entry.durationMs, 8100000);
      expect(entry.audioTrack, 'ru-dub');

      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:2',
        title: 'Короткий клип',
        positionMs: 500,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(3000),
      );
      final recent = await repo.recentProgress('standard');
      expect(recent.map((e) => e.mediaId), ['yts:1']);

      await repo.clearHistory('standard');
      expect(await repo.recentProgress('standard'), isEmpty);
    },
  );

  test('bookmarks toggle and settings are isolated per profile', () async {
    expect(await repo.isBookmarked('standard', 'yts:1'), isFalse);
    expect(
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        imdbId: 'tt0133093',
      ),
      isTrue,
    );
    expect(await repo.isBookmarked('standard', 'yts:1'), isTrue);
    expect(await repo.isBookmarked('kids', 'yts:1'), isFalse);
    final list = await repo.listBookmarks('standard');
    expect(list.single.title, 'Матрица');
    expect(list.single.imdbId, 'tt0133093');
    expect(
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
      ),
      isFalse,
    );
    expect(await repo.listBookmarks('standard'), isEmpty);

    await repo.setSetting('standard', 'player', 'volume', '80');
    await repo.setSetting('kids', 'player', 'volume', '20');
    expect(await repo.getSetting('standard', 'player', 'volume'), '80');
    expect(await repo.getSetting('kids', 'player', 'volume'), '20');
    expect(await repo.getSetting('standard', 'player', 'missing'), isNull);
  });

  test('downloads and localization cache persist', () async {
    await repo.upsertDownload(
      DownloadTasksCompanion.insert(
        id: 'dl-1',
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        url: 'https://cdn.example/film.mp4',
        filePath: '/tmp/film.mp4',
        createdAt: 1000,
        updatedAt: 1000,
      ),
    );
    await repo.updateDownloadProgress(
      'dl-1',
      downloadedBytes: 2048,
      totalBytes: 4096,
      status: 'active',
      etag: 'abc',
      supportsRange: true,
    );
    final task = await repo.getDownload('dl-1');
    expect(task, isNotNull);
    expect(task!.downloadedBytes, 2048);
    expect(task.totalBytes, 4096);
    expect(task.status, 'active');
    expect(task.supportsRange, isTrue);
    expect((await repo.listDownloads('standard')).single.id, 'dl-1');
    await repo.deleteDownload('dl-1');
    expect(await repo.getDownload('dl-1'), isNull);

    final key = LibraryRepository.localizationKey(
      imdbId: 'tt0133093',
      title: 'Матрица',
      mode: 'both',
      voice: 'ru-irinia-medium',
      speed: 1.0,
    );
    await repo.saveLocalizationCache(
      cacheKey: key,
      imdbId: 'tt0133093',
      mode: 'both',
      voice: 'ru-irinia-medium',
      subtitleUrl: '/api/v1/localization/files/j1/subs.ru.vtt',
      audioUrl: '/api/v1/localization/files/j1/voice.ru.wav',
    );
    final cached = await repo.getLocalizationCache(key);
    expect(cached, isNotNull);
    expect(cached!.subtitleUrl, endsWith('subs.ru.vtt'));
    expect(cached.audioUrl, endsWith('voice.ru.wav'));
    await repo.touchLocalizationCache(key);
    await repo.clearLocalizationCache();
    expect(await repo.getLocalizationCache(key), isNull);
  });

  test('vault profile is rejected for regular library storage', () async {
    expect(() => repo.getProgress('vault', 'vault:1'), throwsArgumentError);
    expect(
      () => repo.saveProgress(
        profileType: 'vault',
        mediaId: 'vault:1',
        title: 'Скрытый контент',
      ),
      throwsArgumentError,
    );
    expect(
      () => repo.toggleBookmark(
        profileType: 'vault',
        mediaId: 'vault:1',
        title: 'Скрытый контент',
      ),
      throwsArgumentError,
    );
    expect(
      () => repo.upsertDownload(
        DownloadTasksCompanion.insert(
          id: 'x',
          profileType: 'vault',
          mediaId: 'vault:1',
          title: 'Скрытый контент',
          url: 'https://example/x.mp4',
          filePath: '/tmp/x.mp4',
          createdAt: 0,
          updatedAt: 0,
        ),
      ),
      throwsArgumentError,
    );
  });

  test('schema v1 upgrades to v2 and keeps existing progress rows', () async {
    final dir = await Directory.systemTemp.createTemp('omnicinema_drift_');
    addTearDown(() => dir.delete(recursive: true));
    final file = File('${dir.path}/legacy.sqlite');
    final legacy = sqlite.sqlite3.open(file.path);
    legacy.execute('''
      CREATE TABLE watch_progress (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        episode_key TEXT NOT NULL DEFAULT '',
        title TEXT NOT NULL,
        media_type TEXT NOT NULL DEFAULT '',
        poster_url TEXT NOT NULL DEFAULT '',
        category TEXT NOT NULL DEFAULT '',
        imdb_id TEXT NOT NULL DEFAULT '',
        source_id TEXT NOT NULL DEFAULT '',
        position_ms INTEGER NOT NULL DEFAULT 0,
        duration_ms INTEGER NOT NULL DEFAULT 0,
        updated_at INTEGER NOT NULL
      );
      INSERT INTO watch_progress (key, profile_type, media_id, title, position_ms, updated_at)
      VALUES ('standard|yts:1', 'standard', 'yts:1', 'Старый фильм', 90000, 1234);
      PRAGMA user_version = 1;
    ''');
    legacy.close();

    final upgraded = AppDatabase(NativeDatabase(file));
    addTearDown(upgraded.close);
    final row = await LibraryRepository(upgraded)
        .getProgress('standard', 'yts:1');
    expect(row, isNotNull);
    expect(row!.title, 'Старый фильм');
    expect(row.positionMs, 90000);
    expect(row.audioTrack, '');
    expect(row.subtitleTrack, '');
    final version = await upgraded
        .customSelect('PRAGMA user_version')
        .getSingle();
    expect(version.data.values.first, 2);
  });
}
