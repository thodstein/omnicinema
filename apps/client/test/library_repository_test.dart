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
      voiceManifestUrl: '/api/v1/localization/files/j1/voice.cues.json',
      voiceManifest: '{"format":"oc-voice-cues-v1"}',
      voiceFormat: 'oc-voice-cues-v1',
      voiceCues: 3,
    );
    final cached = await repo.getLocalizationCache(key);
    expect(cached, isNotNull);
    expect(cached!.subtitleUrl, endsWith('subs.ru.vtt'));
    expect(cached.audioUrl, endsWith('voice.ru.wav'));
    expect(cached.voiceManifestUrl, endsWith('voice.cues.json'));
    expect(cached.voiceManifest, contains('oc-voice-cues-v1'));
    expect(cached.voiceFormat, 'oc-voice-cues-v1');
    expect(cached.voiceCues, 3);
    await repo.touchLocalizationCache(key);

    await repo.saveLocalizationClip(
      key,
      'voice.cue.00001.wav',
      filePath: '/tmp/voice.cue.00001.wav',
      sizeBytes: 2048,
    );
    await repo.saveLocalizationClip(
      key,
      'voice.cue.00002.wav',
      data: Uint8List.fromList([1, 2, 3]),
      sizeBytes: 3,
    );
    expect(
      await repo.getLocalizationClip(key, 'voice.cue.00001.wav'),
      isNotNull,
    );
    expect((await repo.listLocalizationClips(key)), hasLength(2));
    await repo.deleteLocalizationClips(key);
    expect(await repo.listLocalizationClips(key), isEmpty);

    await repo.saveLocalizationClip(
      key,
      'voice.cue.00003.wav',
      data: Uint8List.fromList([4, 5]),
    );
    await repo.clearLocalizationCache();
    expect(await repo.getLocalizationCache(key), isNull);
    expect(await repo.listLocalizationClips(key), isEmpty);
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

  test('schema v1 upgrades to v6 and keeps existing rows', () async {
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
      CREATE TABLE bookmarks (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        media_type TEXT NOT NULL DEFAULT '',
        poster_url TEXT NOT NULL DEFAULT '',
        category TEXT NOT NULL DEFAULT '',
        imdb_id TEXT NOT NULL DEFAULT '',
        year INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL
      );
      CREATE TABLE app_settings (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        scope TEXT NOT NULL,
        name TEXT NOT NULL,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE download_tasks (
        id TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        poster_url TEXT NOT NULL DEFAULT '',
        source_label TEXT NOT NULL DEFAULT '',
        url TEXT NOT NULL,
        file_path TEXT NOT NULL,
        status TEXT NOT NULL DEFAULT 'queued',
        error TEXT NOT NULL DEFAULT '',
        total_bytes INTEGER NOT NULL DEFAULT 0,
        downloaded_bytes INTEGER NOT NULL DEFAULT 0,
        etag TEXT NOT NULL DEFAULT '',
        supports_range INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE localization_cache (
        cache_key TEXT NOT NULL PRIMARY KEY,
        imdb_id TEXT NOT NULL DEFAULT '',
        title TEXT NOT NULL DEFAULT '',
        mode TEXT NOT NULL,
        voice TEXT NOT NULL DEFAULT '',
        speed REAL NOT NULL DEFAULT 1,
        subtitle_url TEXT NOT NULL DEFAULT '',
        audio_url TEXT NOT NULL DEFAULT '',
        degraded INTEGER NOT NULL DEFAULT 0,
        degraded_reason TEXT NOT NULL DEFAULT '',
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        last_used_at INTEGER NOT NULL,
        artifact_version INTEGER NOT NULL DEFAULT 1
      );
      INSERT INTO watch_progress (key, profile_type, media_id, title, position_ms, updated_at)
      VALUES ('standard|yts:1', 'standard', 'yts:1', 'Старый фильм', 90000, 1234);
      INSERT INTO bookmarks (key, profile_type, media_id, title, year, created_at)
      VALUES ('standard|yts:old', 'standard', 'yts:old', 'Старая закладка', 1999, 111);
      INSERT INTO localization_cache (cache_key, mode, subtitle_url, created_at, updated_at, last_used_at)
      VALUES ('legacy-key', 'both', '/legacy/subs.vtt', 1, 2, 3);
      PRAGMA user_version = 1;
    ''');
    legacy.close();

    final upgraded = AppDatabase(NativeDatabase(file));
    addTearDown(upgraded.close);
    final repo = LibraryRepository(upgraded);
    final row = await repo.getProgress('standard', 'yts:1');
    expect(row, isNotNull);
    expect(row!.title, 'Старый фильм');
    expect(row.positionMs, 90000);
    expect(row.audioTrack, '');
    expect(row.subtitleTrack, '');
    final cached = await repo.getLocalizationCache('legacy-key');
    expect(cached, isNotNull);
    expect(cached!.subtitleUrl, '/legacy/subs.vtt');
    expect(cached.voiceManifestUrl, '');
    expect(cached.voiceFormat, '');
    expect(cached.voiceCues, 0);
    await repo.saveLocalizationClip(
      'legacy-key',
      'voice.cue.00001.wav',
      data: Uint8List.fromList([1, 2, 3]),
    );
    expect(
      await repo.getLocalizationClip('legacy-key', 'voice.cue.00001.wav'),
      isNotNull,
    );
    final legacyBookmark = await repo.listBookmarks(
      'standard',
      listType: LibraryRepository.listFavorite,
    );
    expect(legacyBookmark.single.title, 'Старая закладка');
    expect(legacyBookmark.single.listType, 'favorite');
    expect(legacyBookmark.single.status, '');
    final version = await upgraded
        .customSelect('PRAGMA user_version')
        .getSingle();
    expect(version.data.values.first, 6);
    final collection = await repo.createCollection('standard', 'Классика');
    expect(collection.name, 'Классика');
    expect(await repo.listCollections('standard'), hasLength(1));
  });

  test(
    'schema v2 upgrades to v6 adding voice manifest columns, clips and status',
    () async {
      final dir = await Directory.systemTemp.createTemp('omnicinema_drift_');
      addTearDown(() => dir.delete(recursive: true));
      final file = File('${dir.path}/v2.sqlite');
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
        audio_track TEXT NOT NULL DEFAULT '',
        subtitle_track TEXT NOT NULL DEFAULT '',
        position_ms INTEGER NOT NULL DEFAULT 0,
        duration_ms INTEGER NOT NULL DEFAULT 0,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE bookmarks (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        media_type TEXT NOT NULL DEFAULT '',
        poster_url TEXT NOT NULL DEFAULT '',
        category TEXT NOT NULL DEFAULT '',
        imdb_id TEXT NOT NULL DEFAULT '',
        year INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL
      );
      CREATE TABLE app_settings (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        scope TEXT NOT NULL,
        name TEXT NOT NULL,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE download_tasks (
        id TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        poster_url TEXT NOT NULL DEFAULT '',
        source_label TEXT NOT NULL DEFAULT '',
        url TEXT NOT NULL,
        file_path TEXT NOT NULL,
        status TEXT NOT NULL DEFAULT 'queued',
        error TEXT NOT NULL DEFAULT '',
        total_bytes INTEGER NOT NULL DEFAULT 0,
        downloaded_bytes INTEGER NOT NULL DEFAULT 0,
        etag TEXT NOT NULL DEFAULT '',
        supports_range INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE localization_cache (
        cache_key TEXT NOT NULL PRIMARY KEY,
        imdb_id TEXT NOT NULL DEFAULT '',
        title TEXT NOT NULL DEFAULT '',
        mode TEXT NOT NULL,
        voice TEXT NOT NULL DEFAULT '',
        speed REAL NOT NULL DEFAULT 1,
        subtitle_url TEXT NOT NULL DEFAULT '',
        audio_url TEXT NOT NULL DEFAULT '',
        degraded INTEGER NOT NULL DEFAULT 0,
        degraded_reason TEXT NOT NULL DEFAULT '',
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        last_used_at INTEGER NOT NULL,
        artifact_version INTEGER NOT NULL DEFAULT 1
      );
      INSERT INTO watch_progress (key, profile_type, media_id, title, audio_track, subtitle_track, position_ms, updated_at)
      VALUES ('standard|yts:2', 'standard', 'yts:2', 'Фильм v2', 'ru-dub', 'ru-forced', 42000, 1234);
      INSERT INTO localization_cache (cache_key, mode, subtitle_url, audio_url, created_at, updated_at, last_used_at)
      VALUES ('v2-key', 'both', '/v2/subs.vtt', '/v2/voice.wav', 1, 2, 3);
      PRAGMA user_version = 2;
    ''');
      legacy.close();

      final upgraded = AppDatabase(NativeDatabase(file));
      addTearDown(upgraded.close);
      final repo = LibraryRepository(upgraded);
      final row = await repo.getProgress('standard', 'yts:2');
      expect(row, isNotNull);
      expect(row!.title, 'Фильм v2');
      expect(row.audioTrack, 'ru-dub');
      expect(row.subtitleTrack, 'ru-forced');
      expect(row.positionMs, 42000);
      final cached = await repo.getLocalizationCache('v2-key');
      expect(cached, isNotNull);
      expect(cached!.audioUrl, '/v2/voice.wav');
      expect(cached.voiceManifestUrl, '');
      expect(cached.voiceManifest, '');
      expect(cached.voiceFormat, '');
      expect(cached.voiceCues, 0);
      await repo.saveLocalizationClip(
        'v2-key',
        'voice.cue.00001.wav',
        data: Uint8List.fromList([7, 8]),
      );
      expect(
        (await repo.getLocalizationClip('v2-key', 'voice.cue.00001.wav'))?.data,
        [7, 8],
      );
      final version = await upgraded
          .customSelect('PRAGMA user_version')
          .getSingle();
      expect(version.data.values.first, 6);
      expect(
        await repo.createCollection('standard', 'После миграции'),
        isNotNull,
      );
    },
  );

  test(
    'schema v4 upgrades to v6 adding bookmark status and collections',
    () async {
      final dir = await Directory.systemTemp.createTemp('omnicinema_drift_');
      addTearDown(() => dir.delete(recursive: true));
      final file = File('${dir.path}/v4.sqlite');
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
        audio_track TEXT NOT NULL DEFAULT '',
        subtitle_track TEXT NOT NULL DEFAULT '',
        position_ms INTEGER NOT NULL DEFAULT 0,
        duration_ms INTEGER NOT NULL DEFAULT 0,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE bookmarks (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        media_type TEXT NOT NULL DEFAULT '',
        poster_url TEXT NOT NULL DEFAULT '',
        category TEXT NOT NULL DEFAULT '',
        imdb_id TEXT NOT NULL DEFAULT '',
        year INTEGER NOT NULL DEFAULT 0,
        list_type TEXT NOT NULL DEFAULT 'favorite',
        created_at INTEGER NOT NULL
      );
      CREATE TABLE app_settings (
        key TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        scope TEXT NOT NULL,
        name TEXT NOT NULL,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE download_tasks (
        id TEXT NOT NULL PRIMARY KEY,
        profile_type TEXT NOT NULL,
        media_id TEXT NOT NULL,
        title TEXT NOT NULL,
        poster_url TEXT NOT NULL DEFAULT '',
        source_label TEXT NOT NULL DEFAULT '',
        url TEXT NOT NULL,
        file_path TEXT NOT NULL,
        status TEXT NOT NULL DEFAULT 'queued',
        error TEXT NOT NULL DEFAULT '',
        total_bytes INTEGER NOT NULL DEFAULT 0,
        downloaded_bytes INTEGER NOT NULL DEFAULT 0,
        etag TEXT NOT NULL DEFAULT '',
        supports_range INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE localization_cache (
        cache_key TEXT NOT NULL PRIMARY KEY,
        imdb_id TEXT NOT NULL DEFAULT '',
        title TEXT NOT NULL DEFAULT '',
        mode TEXT NOT NULL,
        voice TEXT NOT NULL DEFAULT '',
        speed REAL NOT NULL DEFAULT 1,
        subtitle_url TEXT NOT NULL DEFAULT '',
        audio_url TEXT NOT NULL DEFAULT '',
        voice_manifest_url TEXT NOT NULL DEFAULT '',
        voice_manifest TEXT NOT NULL DEFAULT '',
        voice_format TEXT NOT NULL DEFAULT '',
        voice_cues INTEGER NOT NULL DEFAULT 0,
        degraded INTEGER NOT NULL DEFAULT 0,
        degraded_reason TEXT NOT NULL DEFAULT '',
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        last_used_at INTEGER NOT NULL,
        artifact_version INTEGER NOT NULL DEFAULT 1
      );
      CREATE TABLE localization_clips (
        cache_key TEXT NOT NULL,
        clip_name TEXT NOT NULL,
        local_path TEXT NOT NULL DEFAULT '',
        data BLOB NULL,
        size_bytes INTEGER NOT NULL DEFAULT 0,
        updated_at INTEGER NOT NULL,
        PRIMARY KEY (cache_key, clip_name)
      );
      INSERT INTO bookmarks (key, profile_type, media_id, title, list_type, created_at)
      VALUES ('standard|yts:v4', 'standard', 'yts:v4', 'Закладка v4', 'watchlist', 555);
      PRAGMA user_version = 4;
    ''');
      legacy.close();

      final upgraded = AppDatabase(NativeDatabase(file));
      addTearDown(upgraded.close);
      final repo = LibraryRepository(upgraded);
      final bookmark = await repo.getBookmark('standard', 'yts:v4');
      expect(bookmark, isNotNull);
      expect(bookmark!.title, 'Закладка v4');
      expect(bookmark.listType, LibraryRepository.listWatchlist);
      expect(bookmark.status, '');
      await repo.setBookmarkStatus('standard', 'yts:v4', 'watching');
      expect(
        (await repo.getBookmark('standard', 'yts:v4'))!.status,
        'watching',
      );
      expect(
        (await repo.getBookmark('standard', 'yts:v4'))!.listType,
        'watchlist',
      );
      final version = await upgraded
          .customSelect('PRAGMA user_version')
          .getSingle();
      expect(version.data.values.first, 6);
      final created = await repo.createCollection('standard', 'v6 коллекция');
      expect(created.name, 'v6 коллекция');
    },
  );

  test('watchlist, favorites and search history are profile-scoped', () async {
    expect(
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        listType: LibraryRepository.listFavorite,
      ),
      isTrue,
    );
    expect(
      await repo.isBookmarked(
        'standard',
        'yts:1',
        listType: LibraryRepository.listFavorite,
      ),
      isTrue,
    );
    expect(
      await repo.isBookmarked(
        'standard',
        'yts:1',
        listType: LibraryRepository.listWatchlist,
      ),
      isFalse,
    );
    // Moving to "watch later" keeps a single row with the new list type.
    expect(
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        listType: LibraryRepository.listWatchlist,
      ),
      isTrue,
    );
    expect(
      await repo.listBookmarks(
        'standard',
        listType: LibraryRepository.listFavorite,
      ),
      isEmpty,
    );
    expect(
      (await repo.listBookmarks(
        'standard',
        listType: LibraryRepository.listWatchlist,
      )).single.mediaId,
      'yts:1',
    );
    expect(await repo.isBookmarked('kids', 'yts:1'), isFalse);
    expect(
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        listType: LibraryRepository.listWatchlist,
      ),
      isFalse,
    );
    await repo.removeBookmark('standard', 'yts:1');
    expect(await repo.listBookmarks('standard'), isEmpty);

    await repo.recordSearch('standard', 'Матрица');
    await repo.recordSearch('standard', 'Дюна');
    await repo.recordSearch('standard', 'матрица');
    expect(await repo.recentSearches('standard'), ['матрица', 'Дюна']);
    expect(await repo.recentSearches('kids'), isEmpty);
    await repo.clearSearchHistory('standard');
    expect(await repo.recentSearches('standard'), isEmpty);
    expect(
      () => repo.listBookmarks('vault', listType: 'favorite'),
      throwsArgumentError,
    );
  });
}
