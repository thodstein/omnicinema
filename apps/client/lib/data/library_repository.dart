import 'dart:convert';

import 'package:drift/drift.dart';

import 'app_database.dart';

/// Local-first library repository over Drift (history, bookmarks, timecodes,
/// playback preferences, offline downloads and RU-localization cache).
///
/// The hidden `vault` profile is rejected here by design: 18+ activity must
/// never reach the regular database, history or PocketBase sync.
class LibraryRepository {
  LibraryRepository(this.db);

  final AppDatabase db;

  static const String vaultProfile = 'vault';
  static const String listFavorite = 'favorite';
  static const String listWatchlist = 'watchlist';

  // Library viewing statuses.
  static const String statusNone = '';
  static const String statusWatching = 'watching';
  static const String statusPlanned = 'planned';
  static const String statusCompleted = 'completed';
  static const String statusDropped = 'dropped';
  static const List<String> statusValues = <String>[
    statusWatching,
    statusPlanned,
    statusCompleted,
    statusDropped,
  ];

  static String statusLabel(String status) => switch (status) {
    statusWatching => 'Смотрю',
    statusPlanned => 'В планах',
    statusCompleted => 'Просмотрено',
    statusDropped => 'Брошено',
    _ => '',
  };

  static void _assertAllowedStatus(String value, {bool allowEmpty = true}) {
    if (value.isEmpty && allowEmpty) return;
    if (!statusValues.contains(value)) {
      throw ArgumentError('Неизвестный статус библиотеки: $value');
    }
  }

  static void _assertAllowedListType(String value) {
    if (value != listFavorite && value != listWatchlist) {
      throw ArgumentError('Неизвестный список библиотеки: $value');
    }
  }

  static void _assertAllowedProfile(String profile) {
    if (profile.trim().isEmpty) {
      throw ArgumentError('Профиль не указан');
    }
    final normalized = profile.trim().toLowerCase();
    if (normalized == vaultProfile) {
      throw ArgumentError('Данные Vault не сохраняются в общей базе');
    }
  }

  static String progressKey(String profile, String mediaId, String episodeKey) {
    final ep = episodeKey.trim();
    return '$profile|$mediaId${ep.isEmpty ? '' : '|$ep'}';
  }

  static String bookmarkKey(String profile, String mediaId) =>
      '$profile|$mediaId';

  static String settingKey(String profile, String scope, String name) =>
      '$profile|$scope|$name';

  // ---------------------------------------------------------------- progress

  Future<WatchProgressData?> getProgress(
    String profile,
    String mediaId, {
    String episodeKey = '',
  }) async {
    _assertAllowedProfile(profile);
    final key = progressKey(profile, mediaId, episodeKey);
    return (db.select(
      db.watchProgress,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
  }

  Future<void> saveProgress({
    required String profileType,
    required String mediaId,
    required String title,
    int positionMs = 0,
    int durationMs = 0,
    String mediaType = '',
    String posterUrl = '',
    String category = '',
    String imdbId = '',
    String episodeKey = '',
    String sourceId = '',
    String audioTrack = '',
    String subtitleTrack = '',
    DateTime? updatedAt,
  }) async {
    _assertAllowedProfile(profileType);
    final key = progressKey(profileType, mediaId, episodeKey);
    final existing = await getProgress(
      profileType,
      mediaId,
      episodeKey: episodeKey,
    );
    final effectiveDuration = durationMs > 0
        ? durationMs
        : (existing?.durationMs ?? 0);
    final ts = (updatedAt ?? DateTime.now()).millisecondsSinceEpoch;
    await db
        .into(db.watchProgress)
        .insertOnConflictUpdate(
          WatchProgressCompanion(
            key: Value(key),
            profileType: Value(profileType),
            mediaId: Value(mediaId),
            episodeKey: Value(episodeKey),
            title: Value(title),
            mediaType: Value(mediaType),
            posterUrl: Value(posterUrl),
            category: Value(category),
            imdbId: Value(imdbId),
            sourceId: Value(
              sourceId.isNotEmpty ? sourceId : (existing?.sourceId ?? ''),
            ),
            audioTrack: Value(
              audioTrack.isNotEmpty ? audioTrack : (existing?.audioTrack ?? ''),
            ),
            subtitleTrack: Value(
              subtitleTrack.isNotEmpty
                  ? subtitleTrack
                  : (existing?.subtitleTrack ?? ''),
            ),
            positionMs: Value(positionMs < 0 ? 0 : positionMs),
            durationMs: Value(effectiveDuration),
            updatedAt: Value(ts),
          ),
        );
  }

  Future<void> clearProgress(
    String profile,
    String mediaId, {
    String episodeKey = '',
  }) async {
    _assertAllowedProfile(profile);
    final key = progressKey(profile, mediaId, episodeKey);
    await (db.delete(db.watchProgress)..where((t) => t.key.equals(key))).go();
  }

  Future<void> clearHistory(String profile) async {
    _assertAllowedProfile(profile);
    await (db.delete(
      db.watchProgress,
    )..where((t) => t.profileType.equals(profile))).go();
  }

  Future<List<WatchProgressData>> recentProgress(
    String profile, {
    int limit = 20,
    int minPositionMs = 1000,
  }) async {
    _assertAllowedProfile(profile);
    final query = db.select(db.watchProgress)
      ..where(
        (t) =>
            t.profileType.equals(profile) &
            t.positionMs.isBiggerOrEqualValue(minPositionMs),
      )
      ..orderBy([(t) => OrderingTerm.desc(t.updatedAt)])
      ..limit(limit);
    return query.get();
  }

  // --------------------------------------------------------------- bookmarks

  Future<Bookmark?> getBookmark(String profile, String mediaId) async {
    _assertAllowedProfile(profile);
    final key = bookmarkKey(profile, mediaId);
    return (db.select(
      db.bookmarks,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
  }

  Future<bool> isBookmarked(
    String profile,
    String mediaId, {
    String? listType,
  }) async {
    _assertAllowedProfile(profile);
    final key = bookmarkKey(profile, mediaId);
    final row = await (db.select(
      db.bookmarks,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
    if (row == null) return false;
    return listType == null || row.listType == listType;
  }

  /// Adds or removes a bookmark; returns `true` when it is now bookmarked.
  ///
  /// [listType] is [listFavorite] ("Избранное") or [listWatchlist]
  /// ("Смотреть позже"). Moving an item to the other list keeps it once and
  /// preserves the viewing status set earlier.
  Future<bool> toggleBookmark({
    required String profileType,
    required String mediaId,
    required String title,
    String mediaType = '',
    String posterUrl = '',
    String category = '',
    String imdbId = '',
    int year = 0,
    String listType = listFavorite,
  }) async {
    _assertAllowedProfile(profileType);
    _assertAllowedListType(listType);
    final key = bookmarkKey(profileType, mediaId);
    final existing = await (db.select(
      db.bookmarks,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
    if (existing != null && existing.listType == listType) {
      await (db.delete(db.bookmarks)..where((t) => t.key.equals(key))).go();
      return false;
    }
    await db
        .into(db.bookmarks)
        .insertOnConflictUpdate(
          BookmarksCompanion(
            key: Value(key),
            profileType: Value(profileType),
            mediaId: Value(mediaId),
            title: Value(title),
            mediaType: Value(mediaType),
            posterUrl: Value(posterUrl),
            category: Value(category),
            imdbId: Value(imdbId),
            year: Value(year),
            listType: Value(listType),
            status: Value(existing?.status ?? statusNone),
            createdAt: Value(
              existing?.createdAt ?? DateTime.now().millisecondsSinceEpoch,
            ),
          ),
        );
    return true;
  }

  /// Sets (or clears with `''`) the viewing status of a library item.
  ///
  /// When the title is not in the library yet and a non-empty status is
  /// requested, a bookmark row is created so the title appears in the library
  /// with its status. Such status-only rows are stored in the "watch later"
  /// ([listWatchlist]) list so favorites stay explicit; existing rows keep
  /// their current `listType` and `createdAt`.
  Future<Bookmark?> setBookmarkStatus(
    String profile,
    String mediaId,
    String status, {
    String title = '',
    String mediaType = '',
    String posterUrl = '',
    String category = '',
    String imdbId = '',
    int year = 0,
    String listType = listWatchlist,
  }) async {
    _assertAllowedProfile(profile);
    _assertAllowedStatus(status);
    _assertAllowedListType(listType);
    final id = mediaId.trim();
    if (id.isEmpty) {
      throw ArgumentError('Не указан идентификатор тайтла');
    }
    final existing = await getBookmark(profile, id);
    if (existing == null) {
      if (status == statusNone) return null;
      final cleanTitle = title.trim();
      if (cleanTitle.isEmpty) {
        throw ArgumentError('Не указано название тайтла');
      }
      final key = bookmarkKey(profile, id);
      await db
          .into(db.bookmarks)
          .insertOnConflictUpdate(
            BookmarksCompanion(
              key: Value(key),
              profileType: Value(profile),
              mediaId: Value(id),
              title: Value(cleanTitle),
              mediaType: Value(mediaType),
              posterUrl: Value(posterUrl),
              category: Value(category),
              imdbId: Value(imdbId),
              year: Value(year < 0 ? 0 : year),
              listType: Value(listType),
              status: Value(status),
              createdAt: Value(DateTime.now().millisecondsSinceEpoch),
            ),
          );
      return getBookmark(profile, id);
    }
    final key = bookmarkKey(profile, id);
    await (db.update(db.bookmarks)..where((t) => t.key.equals(key))).write(
      BookmarksCompanion(status: Value(status)),
    );
    return getBookmark(profile, id);
  }

  Future<List<Bookmark>> listBookmarks(
    String profile, {
    int limit = 100,
    String? listType,
    String? status,
    bool withStatusOnly = false,
  }) async {
    _assertAllowedProfile(profile);
    if (listType != null) _assertAllowedListType(listType);
    if (status != null) _assertAllowedStatus(status);
    final query = db.select(db.bookmarks)
      ..where((t) {
        var expr = t.profileType.equals(profile);
        if (listType != null) {
          expr = expr & t.listType.equals(listType);
        }
        if (status != null) {
          expr = expr & t.status.equals(status);
        }
        if (withStatusOnly) {
          var hasStatus = t.status.equals(statusValues.first);
          for (final value in statusValues.skip(1)) {
            hasStatus = hasStatus | t.status.equals(value);
          }
          expr = expr & hasStatus;
        }
        return expr;
      })
      ..orderBy([(t) => OrderingTerm.desc(t.createdAt)])
      ..limit(limit);
    return query.get();
  }

  /// Bookmarks carrying exactly [status] (one of [statusValues]).
  Future<List<Bookmark>> listBookmarksByStatus(
    String profile,
    String status, {
    int limit = 500,
  }) async {
    _assertAllowedProfile(profile);
    if (status.isEmpty) {
      throw ArgumentError('Статус не указан');
    }
    _assertAllowedStatus(status, allowEmpty: false);
    return listBookmarks(profile, limit: limit, status: status);
  }

  Future<void> removeBookmark(String profile, String mediaId) async {
    _assertAllowedProfile(profile);
    final key = bookmarkKey(profile, mediaId);
    await (db.delete(db.bookmarks)..where((t) => t.key.equals(key))).go();
  }

  // ----------------------------------------------------------- search history

  static const String _searchScope = 'search';
  static const String _searchNames = 'queries';

  /// Returns recent search queries (newest first) for a profile.
  Future<List<String>> recentSearches(String profile, {int limit = 10}) async {
    final raw = await getSetting(profile, _searchScope, _searchNames);
    if (raw == null || raw.trim().isEmpty) return const [];
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! List) return const [];
      final out = <String>[];
      for (final item in decoded) {
        final value = item.toString().trim();
        if (value.isEmpty) continue;
        if (out.any((e) => e.toLowerCase() == value.toLowerCase())) continue;
        out.add(value);
        if (out.length >= limit) break;
      }
      return out;
    } catch (_) {
      return const [];
    }
  }

  /// Stores a query at the top of the recent-search list (deduplicated).
  Future<List<String>> recordSearch(
    String profile,
    String query, {
    int limit = 10,
  }) async {
    final clean = query.trim();
    if (clean.isEmpty) return recentSearches(profile, limit: limit);
    final current = (await recentSearches(profile, limit: 100)).toList();
    current.removeWhere((e) => e.toLowerCase() == clean.toLowerCase());
    current.insert(0, clean);
    final trimmed = current.take(limit).toList(growable: false);
    await setSetting(profile, _searchScope, _searchNames, jsonEncode(trimmed));
    return trimmed;
  }

  Future<void> clearSearchHistory(String profile) async {
    _assertAllowedProfile(profile);
    final key = settingKey(profile, _searchScope, _searchNames);
    await (db.delete(db.appSettings)..where((t) => t.key.equals(key))).go();
  }

  // ---------------------------------------------------------------- settings

  Future<String?> getSetting(String profile, String scope, String name) async {
    _assertAllowedProfile(profile);
    final key = settingKey(profile, scope, name);
    final row = await (db.select(
      db.appSettings,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
    return row?.value;
  }

  Future<void> setSetting(
    String profile,
    String scope,
    String name,
    String value,
  ) async {
    _assertAllowedProfile(profile);
    final key = settingKey(profile, scope, name);
    await db
        .into(db.appSettings)
        .insertOnConflictUpdate(
          AppSettingsCompanion(
            key: Value(key),
            profileType: Value(profile),
            scope: Value(scope),
            name: Value(name),
            value: Value(value),
            updatedAt: Value(DateTime.now().millisecondsSinceEpoch),
          ),
        );
  }

  Future<Map<String, String>> getScopeSettings(
    String profile,
    String scope,
  ) async {
    _assertAllowedProfile(profile);
    final rows =
        await (db.select(db.appSettings)..where(
              (t) => t.profileType.equals(profile) & t.scope.equals(scope),
            ))
            .get();
    return {for (final row in rows) row.name: row.value};
  }

  // --------------------------------------------------------------- downloads

  Future<void> upsertDownload(DownloadTasksCompanion task) async {
    final profile = task.profileType.present ? task.profileType.value : '';
    _assertAllowedProfile(profile);
    await db.into(db.downloadTasks).insertOnConflictUpdate(task);
  }

  Future<DownloadTask?> getDownload(String id) async {
    return (db.select(
      db.downloadTasks,
    )..where((t) => t.id.equals(id))).getSingleOrNull();
  }

  Future<List<DownloadTask>> listDownloads(String profile) async {
    _assertAllowedProfile(profile);
    final query = db.select(db.downloadTasks)
      ..where((t) => t.profileType.equals(profile))
      ..orderBy([(t) => OrderingTerm.desc(t.createdAt)]);
    return query.get();
  }

  Future<void> updateDownloadProgress(
    String id, {
    required int downloadedBytes,
    int? totalBytes,
    String? status,
    String? error,
    String? etag,
    bool? supportsRange,
  }) async {
    await (db.update(db.downloadTasks)..where((t) => t.id.equals(id))).write(
      DownloadTasksCompanion(
        downloadedBytes: Value(downloadedBytes),
        totalBytes: totalBytes == null
            ? const Value.absent()
            : Value(totalBytes),
        status: status == null ? const Value.absent() : Value(status),
        error: error == null ? const Value.absent() : Value(error),
        etag: etag == null ? const Value.absent() : Value(etag),
        supportsRange: supportsRange == null
            ? const Value.absent()
            : Value(supportsRange),
        updatedAt: Value(DateTime.now().millisecondsSinceEpoch),
      ),
    );
  }

  Future<void> deleteDownload(String id) async {
    await (db.delete(db.downloadTasks)..where((t) => t.id.equals(id))).go();
  }

  // --------------------------------------------------- localization cache

  static String localizationKey({
    required String imdbId,
    required String title,
    required String mode,
    required String voice,
    required double speed,
    int season = 0,
    int episode = 0,
  }) {
    final id = imdbId.trim().toLowerCase().isNotEmpty
        ? imdbId.trim().toLowerCase()
        : title.trim().toLowerCase();
    return '$id|s${season}e$episode|$mode|${voice.trim().toLowerCase()}|${speed.toStringAsFixed(2)}';
  }

  Future<LocalizationCacheData?> getLocalizationCache(String cacheKey) async {
    return (db.select(
      db.localizationCache,
    )..where((t) => t.cacheKey.equals(cacheKey))).getSingleOrNull();
  }

  Future<void> saveLocalizationCache({
    required String cacheKey,
    String imdbId = '',
    String title = '',
    required String mode,
    String voice = '',
    double speed = 1.0,
    String subtitleUrl = '',
    String audioUrl = '',
    String voiceManifestUrl = '',
    String voiceManifest = '',
    String voiceFormat = '',
    int voiceCues = 0,
    bool degraded = false,
    String degradedReason = '',
  }) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    await db
        .into(db.localizationCache)
        .insertOnConflictUpdate(
          LocalizationCacheCompanion(
            cacheKey: Value(cacheKey),
            imdbId: Value(imdbId),
            title: Value(title),
            mode: Value(mode),
            voice: Value(voice),
            speed: Value(speed),
            subtitleUrl: Value(subtitleUrl),
            audioUrl: Value(audioUrl),
            voiceManifestUrl: Value(voiceManifestUrl),
            voiceManifest: Value(voiceManifest),
            voiceFormat: Value(voiceFormat),
            voiceCues: Value(voiceCues),
            degraded: Value(degraded),
            degradedReason: Value(degradedReason),
            createdAt: Value(now),
            updatedAt: Value(now),
            lastUsedAt: Value(now),
          ),
        );
  }

  Future<void> saveLocalizationClip(
    String cacheKey,
    String clipName, {
    String filePath = '',
    Uint8List? data,
    int sizeBytes = 0,
  }) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    final effectiveSize = sizeBytes > 0 ? sizeBytes : (data?.length ?? 0);
    await db
        .into(db.localizationClips)
        .insertOnConflictUpdate(
          LocalizationClipsCompanion(
            cacheKey: Value(cacheKey),
            clipName: Value(clipName),
            localPath: Value(filePath),
            data: Value(data),
            sizeBytes: Value(effectiveSize),
            updatedAt: Value(now),
          ),
        );
  }

  Future<LocalizationClip?> getLocalizationClip(
    String cacheKey,
    String clipName,
  ) {
    return (db.select(db.localizationClips)..where(
          (t) => t.cacheKey.equals(cacheKey) & t.clipName.equals(clipName),
        ))
        .getSingleOrNull();
  }

  Future<List<LocalizationClip>> listLocalizationClips(String cacheKey) {
    final query = db.select(db.localizationClips)
      ..where((t) => t.cacheKey.equals(cacheKey))
      ..orderBy([(t) => OrderingTerm.asc(t.clipName)]);
    return query.get();
  }

  Future<void> deleteLocalizationClips(String cacheKey) async {
    await (db.delete(
      db.localizationClips,
    )..where((t) => t.cacheKey.equals(cacheKey))).go();
  }

  Future<void> deleteLocalizationCache(String cacheKey) async {
    await (db.delete(
      db.localizationCache,
    )..where((t) => t.cacheKey.equals(cacheKey))).go();
    await deleteLocalizationClips(cacheKey);
  }

  Future<int> localizationClipsTotalBytes() async {
    final rows = await db
        .customSelect(
          'SELECT COALESCE(SUM(size_bytes), 0) AS total FROM localization_clips',
        )
        .get();
    if (rows.isEmpty) return 0;
    return rows.first.read<int>('total');
  }

  Future<void> pruneLocalizationClips(int maxBytes) async {
    if (maxBytes <= 0) return;
    var remaining = await localizationClipsTotalBytes();
    if (remaining <= maxBytes) return;
    final rows = await (db.select(
      db.localizationClips,
    )..orderBy([(t) => OrderingTerm.asc(t.updatedAt)])).get();
    for (final row in rows) {
      if (remaining <= maxBytes) break;
      await (db.delete(db.localizationClips)..where(
            (t) =>
                t.cacheKey.equals(row.cacheKey) &
                t.clipName.equals(row.clipName),
          ))
          .go();
      remaining -= row.sizeBytes;
    }
  }

  Future<void> touchLocalizationCache(String cacheKey) async {
    await (db.update(
      db.localizationCache,
    )..where((t) => t.cacheKey.equals(cacheKey))).write(
      LocalizationCacheCompanion(
        lastUsedAt: Value(DateTime.now().millisecondsSinceEpoch),
      ),
    );
  }

  Future<void> clearAllLocalizationClips() async {
    await db.delete(db.localizationClips).go();
  }

  Future<void> clearLocalizationCache() async {
    await db.delete(db.localizationCache).go();
    await db.delete(db.localizationClips).go();
  }

  // ------------------------------------------------------- export / import

  static const int exportFormatVersion = 1;
  static const String importModeMerge = 'merge';
  static const String importModeReplace = 'replace';
  static const int maxPortableRecords = 5000;
  static const int maxExportSettings = 500;
  static const int maxImportBytes = 8 * 1024 * 1024;

  /// Byte budget for exported JSON so any produced export always fits under
  /// [maxImportBytes] and can be imported back.
  static const int maxExportBytes = 6 * 1024 * 1024;

  /// Service/device caches that must not travel between devices:
  /// `sync` holds the PocketBase snapshot, `downloads` holds a local path.
  static const Set<String> _excludedSettingScopes = {'sync', 'downloads'};

  static const int _maxIdLength = 512;
  static const int _maxTitleLength = 500;
  static const int _maxUrlLength = 2048;
  static const int _maxShortLength = 128;
  static const int _maxSettingValueLength = 4096;

  static String _clip(String value, int maxLength) =>
      value.length <= maxLength ? value : value.substring(0, maxLength);

  /// Exports watch progress, bookmarks (with statuses) and app settings of
  /// [profile] as a versioned JSON document (`format: 1`).
  ///
  /// Vault is rejected; service caches (download tasks, RU-localization
  /// cache) and device-bound settings (`sync` snapshot, `downloads` directory)
  /// are not exported. Records are capped to [maxPortableRecords] per section
  /// and string fields are clipped to stable limits so any export produced
  /// here can be imported back.
  Future<String> exportLibrary(String profile) async {
    _assertAllowedProfile(profile);
    final progressRows =
        await (db.select(db.watchProgress)
              ..where((t) => t.profileType.equals(profile))
              ..orderBy([(t) => OrderingTerm.desc(t.updatedAt)])
              ..limit(maxPortableRecords))
            .get();
    final bookmarkRows =
        await (db.select(db.bookmarks)
              ..where((t) => t.profileType.equals(profile))
              ..orderBy([(t) => OrderingTerm.desc(t.createdAt)])
              ..limit(maxPortableRecords))
            .get();
    final allSettings =
        await (db.select(db.appSettings)
              ..where((t) => t.profileType.equals(profile))
              ..orderBy([(t) => OrderingTerm.desc(t.updatedAt)])
              ..limit(maxExportSettings * 2))
            .get();
    final settingRows = allSettings
        .where(
          (row) =>
              row.scope.trim().isNotEmpty &&
              row.name.trim().isNotEmpty &&
              !_excludedSettingScopes.contains(row.scope),
        )
        .take(maxExportSettings)
        .toList(growable: false);

    var usedBytes = 256;
    bool fits(Map<String, Object?> entry) {
      final size = utf8.encode(jsonEncode(entry)).length + 4;
      if (usedBytes + size > maxExportBytes) return false;
      usedBytes += size;
      return true;
    }

    final progressList = <Map<String, Object?>>[];
    for (final row in progressRows) {
      final entry = <String, Object?>{
        'media_id': _clip(row.mediaId, _maxIdLength),
        'episode_key': _clip(row.episodeKey, _maxShortLength),
        'title': _clip(row.title, _maxTitleLength),
        'media_type': _clip(row.mediaType, _maxShortLength),
        'poster_url': _clip(row.posterUrl, _maxUrlLength),
        'category': _clip(row.category, _maxShortLength),
        'imdb_id': _clip(row.imdbId, _maxShortLength),
        'source_id': _clip(row.sourceId, _maxIdLength),
        'audio_track': _clip(row.audioTrack, _maxShortLength),
        'subtitle_track': _clip(row.subtitleTrack, _maxShortLength),
        'position_ms': row.positionMs,
        'duration_ms': row.durationMs,
        'updated_at': row.updatedAt,
      };
      if (!fits(entry)) break;
      progressList.add(entry);
    }
    final bookmarkList = <Map<String, Object?>>[];
    for (final row in bookmarkRows) {
      final entry = <String, Object?>{
        'media_id': _clip(row.mediaId, _maxIdLength),
        'title': _clip(row.title, _maxTitleLength),
        'media_type': _clip(row.mediaType, _maxShortLength),
        'poster_url': _clip(row.posterUrl, _maxUrlLength),
        'category': _clip(row.category, _maxShortLength),
        'imdb_id': _clip(row.imdbId, _maxShortLength),
        'year': row.year,
        'list_type': row.listType,
        'status': row.status,
        'created_at': row.createdAt,
      };
      if (!fits(entry)) break;
      bookmarkList.add(entry);
    }
    final settingList = <Map<String, Object?>>[];
    for (final row in settingRows) {
      final entry = <String, Object?>{
        'scope': _clip(row.scope, _maxShortLength),
        'name': _clip(row.name, _maxShortLength),
        'value': _clip(row.value, _maxSettingValueLength),
        'updated_at': row.updatedAt,
      };
      if (!fits(entry)) break;
      settingList.add(entry);
    }

    final payload = <String, Object?>{
      'format': exportFormatVersion,
      'exported_at': DateTime.now().millisecondsSinceEpoch,
      'profile': profile,
      'watch_progress': progressList,
      'bookmarks': bookmarkList,
      'settings': settingList,
    };
    return const JsonEncoder.withIndent('  ').convert(payload);
  }

  static String? _readString(
    Map<String, dynamic> map,
    String key, {
    required int maxLength,
  }) {
    final value = map[key];
    if (value == null) return '';
    if (value is! String || value.length > maxLength) return null;
    return value;
  }

  static int? _readInt(Map<String, dynamic> map, String key, {int min = 0}) {
    final value = map[key];
    if (value == null) return 0;
    if (value is! num || value.isNaN || value.isInfinite) return null;
    final intValue = value.toInt();
    if (intValue < min) return null;
    return intValue;
  }

  static ({String key, int updatedAt, WatchProgressCompanion companion})?
  _parseProgressEntry(Object? raw, String profile) {
    if (raw is! Map<String, dynamic>) return null;
    final mediaId =
        _readString(raw, 'media_id', maxLength: _maxIdLength)?.trim() ?? '';
    if (mediaId.isEmpty) return null;
    final episodeKey = _readString(
      raw,
      'episode_key',
      maxLength: _maxShortLength,
    );
    final title = _readString(raw, 'title', maxLength: _maxTitleLength);
    final mediaType = _readString(
      raw,
      'media_type',
      maxLength: _maxShortLength,
    );
    final posterUrl = _readString(raw, 'poster_url', maxLength: _maxUrlLength);
    final category = _readString(raw, 'category', maxLength: _maxShortLength);
    final imdbId = _readString(raw, 'imdb_id', maxLength: _maxShortLength);
    final sourceId = _readString(raw, 'source_id', maxLength: _maxIdLength);
    final audioTrack = _readString(
      raw,
      'audio_track',
      maxLength: _maxShortLength,
    );
    final subtitleTrack = _readString(
      raw,
      'subtitle_track',
      maxLength: _maxShortLength,
    );
    final positionMs = _readInt(raw, 'position_ms');
    final durationMs = _readInt(raw, 'duration_ms');
    final updatedAt = _readInt(raw, 'updated_at');
    if (episodeKey == null ||
        title == null ||
        mediaType == null ||
        posterUrl == null ||
        category == null ||
        imdbId == null ||
        sourceId == null ||
        audioTrack == null ||
        subtitleTrack == null ||
        positionMs == null ||
        durationMs == null ||
        updatedAt == null) {
      return null;
    }
    final key = progressKey(profile, mediaId, episodeKey);
    return (
      key: key,
      updatedAt: updatedAt,
      companion: WatchProgressCompanion(
        key: Value(key),
        profileType: Value(profile),
        mediaId: Value(mediaId),
        episodeKey: Value(episodeKey),
        title: Value(title),
        mediaType: Value(mediaType),
        posterUrl: Value(posterUrl),
        category: Value(category),
        imdbId: Value(imdbId),
        sourceId: Value(sourceId),
        audioTrack: Value(audioTrack),
        subtitleTrack: Value(subtitleTrack),
        positionMs: Value(positionMs),
        durationMs: Value(durationMs),
        updatedAt: Value(updatedAt),
      ),
    );
  }

  static ({String key, int createdAt, BookmarksCompanion companion})?
  _parseBookmarkEntry(Object? raw, String profile) {
    if (raw is! Map<String, dynamic>) return null;
    final mediaId =
        _readString(raw, 'media_id', maxLength: _maxIdLength)?.trim() ?? '';
    if (mediaId.isEmpty) return null;
    final title = _readString(raw, 'title', maxLength: _maxTitleLength);
    final mediaType = _readString(
      raw,
      'media_type',
      maxLength: _maxShortLength,
    );
    final posterUrl = _readString(raw, 'poster_url', maxLength: _maxUrlLength);
    final category = _readString(raw, 'category', maxLength: _maxShortLength);
    final imdbId = _readString(raw, 'imdb_id', maxLength: _maxShortLength);
    final year = _readInt(raw, 'year');
    final listType = _readString(raw, 'list_type', maxLength: _maxShortLength);
    final status = _readString(raw, 'status', maxLength: _maxShortLength);
    final createdAt = _readInt(raw, 'created_at');
    if (title == null ||
        mediaType == null ||
        posterUrl == null ||
        category == null ||
        imdbId == null ||
        year == null ||
        listType == null ||
        status == null ||
        createdAt == null) {
      return null;
    }
    final effectiveList = listType.isEmpty ? listFavorite : listType;
    if (effectiveList != listFavorite && effectiveList != listWatchlist) {
      return null;
    }
    if (status.isNotEmpty && !statusValues.contains(status)) return null;
    final key = bookmarkKey(profile, mediaId);
    return (
      key: key,
      createdAt: createdAt,
      companion: BookmarksCompanion(
        key: Value(key),
        profileType: Value(profile),
        mediaId: Value(mediaId),
        title: Value(title),
        mediaType: Value(mediaType),
        posterUrl: Value(posterUrl),
        category: Value(category),
        imdbId: Value(imdbId),
        year: Value(year > 9999 ? 9999 : year),
        listType: Value(effectiveList),
        status: Value(status),
        createdAt: Value(createdAt),
      ),
    );
  }

  static ({String key, int updatedAt, AppSettingsCompanion companion})?
  _parseSettingEntry(Object? raw, String profile) {
    if (raw is! Map<String, dynamic>) return null;
    final scope = _readString(raw, 'scope', maxLength: _maxShortLength)?.trim();
    final name = _readString(raw, 'name', maxLength: _maxShortLength)?.trim();
    final value = _readString(raw, 'value', maxLength: _maxSettingValueLength);
    final updatedAt = _readInt(raw, 'updated_at');
    if (scope == null ||
        name == null ||
        value == null ||
        updatedAt == null ||
        scope.isEmpty ||
        name.isEmpty) {
      return null;
    }
    if (_excludedSettingScopes.contains(scope)) return null;
    final key = settingKey(profile, scope, name);
    return (
      key: key,
      updatedAt: updatedAt,
      companion: AppSettingsCompanion(
        key: Value(key),
        profileType: Value(profile),
        scope: Value(scope),
        name: Value(name),
        value: Value(value),
        updatedAt: Value(updatedAt),
      ),
    );
  }

  /// Imports a JSON document produced by [exportLibrary] into [profile].
  ///
  /// [importMode] is [importModeMerge] (last-write-wins by `updatedAt` for
  /// progress/settings and `createdAt` for bookmarks; older incoming rows are
  /// skipped) or [importModeReplace] (first drops the profile's progress,
  /// bookmarks and settings, then inserts the incoming rows; device caches —
  /// downloads and RU-localization cache — are kept).
  ///
  /// Throws [ArgumentError] for an invalid profile/mode and [FormatException]
  /// with a Russian message for malformed JSON, unsupported format version,
  /// oversized input or wrong top-level types. Individually malformed records
  /// are skipped and counted in [LibraryImportResult.skipped].
  Future<LibraryImportResult> importLibrary(
    String profile,
    String rawJson, {
    String importMode = importModeMerge,
  }) async {
    _assertAllowedProfile(profile);
    if (profile.trim().toLowerCase() == 'kids') {
      throw ArgumentError(
        'Импорт библиотеки недоступен в детском профиле: '
        'данные другого профиля могут содержать взрослые тайтлы',
      );
    }
    if (importMode != importModeMerge && importMode != importModeReplace) {
      throw ArgumentError('Неизвестный режим импорта: $importMode');
    }
    final raw = rawJson.trim();
    if (raw.isEmpty) {
      throw const FormatException('Пустой JSON библиотеки');
    }
    if (utf8.encode(raw).length > maxImportBytes) {
      throw FormatException(
        'JSON библиотеки слишком большой: максимум '
        '${maxImportBytes ~/ (1024 * 1024)} МБ',
      );
    }
    Object? decoded;
    try {
      decoded = jsonDecode(raw);
    } on FormatException catch (e) {
      throw FormatException('Некорректный JSON: ${e.message}');
    }
    if (decoded is! Map<String, dynamic>) {
      throw const FormatException('Ожидался JSON-объект библиотеки');
    }
    final root = decoded;
    final sourceProfile = root['profile'];
    if (sourceProfile is String && sourceProfile.trim() == vaultProfile) {
      throw const FormatException(
        'Данные Vault не экспортируются и не импортируются в общую базу',
      );
    }
    final format = root['format'];
    if (format is! int || format != exportFormatVersion) {
      throw FormatException(
        'Неподдерживаемая версия формата импорта: '
        '${format ?? 'не указана'}',
      );
    }
    List<Object?> readList(String key) {
      final value = root[key];
      if (value == null) return const [];
      if (value is! List) {
        throw FormatException('Поле $key должно быть массивом');
      }
      if (value.length > maxPortableRecords) {
        throw FormatException(
          'Слишком много записей в $key: ${value.length} '
          '(максимум $maxPortableRecords)',
        );
      }
      return value;
    }

    final progressRaw = readList('watch_progress');
    final bookmarksRaw = readList('bookmarks');
    final settingsRaw = readList('settings');

    return db.transaction(() async {
      if (importMode == importModeReplace) {
        await (db.delete(
          db.watchProgress,
        )..where((t) => t.profileType.equals(profile))).go();
        await (db.delete(
          db.bookmarks,
        )..where((t) => t.profileType.equals(profile))).go();
        // Device-bound scopes (PocketBase sync snapshot, download directory)
        // are never part of an export and must survive a replace import.
        await (db.delete(db.appSettings)..where(
              (t) =>
                  t.profileType.equals(profile) &
                  t.scope.isNotIn(_excludedSettingScopes.toList()),
            ))
            .go();
      }

      var importedProgress = 0;
      var skippedProgress = 0;
      for (final rawEntry in progressRaw) {
        final parsed = _parseProgressEntry(rawEntry, profile);
        if (parsed == null) {
          skippedProgress++;
          continue;
        }
        final existing = await (db.select(
          db.watchProgress,
        )..where((t) => t.key.equals(parsed.key))).getSingleOrNull();
        if (existing != null &&
            (existing.profileType != profile ||
                (importMode == importModeMerge &&
                    existing.updatedAt > parsed.updatedAt))) {
          skippedProgress++;
          continue;
        }
        await db
            .into(db.watchProgress)
            .insertOnConflictUpdate(parsed.companion);
        importedProgress++;
      }

      var importedBookmarks = 0;
      var skippedBookmarks = 0;
      for (final rawEntry in bookmarksRaw) {
        final parsed = _parseBookmarkEntry(rawEntry, profile);
        if (parsed == null) {
          skippedBookmarks++;
          continue;
        }
        final existing = await (db.select(
          db.bookmarks,
        )..where((t) => t.key.equals(parsed.key))).getSingleOrNull();
        if (existing != null &&
            (existing.profileType != profile ||
                (importMode == importModeMerge &&
                    existing.createdAt > parsed.createdAt))) {
          skippedBookmarks++;
          continue;
        }
        await db.into(db.bookmarks).insertOnConflictUpdate(parsed.companion);
        importedBookmarks++;
      }

      var importedSettings = 0;
      var skippedSettings = 0;
      for (final rawEntry in settingsRaw) {
        final parsed = _parseSettingEntry(rawEntry, profile);
        if (parsed == null) {
          skippedSettings++;
          continue;
        }
        final existing = await (db.select(
          db.appSettings,
        )..where((t) => t.key.equals(parsed.key))).getSingleOrNull();
        if (existing != null &&
            (existing.profileType != profile ||
                (importMode == importModeMerge &&
                    existing.updatedAt > parsed.updatedAt))) {
          skippedSettings++;
          continue;
        }
        await db.into(db.appSettings).insertOnConflictUpdate(parsed.companion);
        importedSettings++;
      }

      return LibraryImportResult(
        profile: profile,
        importMode: importMode,
        importedProgress: importedProgress,
        skippedProgress: skippedProgress,
        importedBookmarks: importedBookmarks,
        skippedBookmarks: skippedBookmarks,
        importedSettings: importedSettings,
        skippedSettings: skippedSettings,
      );
    });
  }

  Future<void> close() => db.close();
}

/// Outcome of [LibraryRepository.importLibrary].
class LibraryImportResult {
  const LibraryImportResult({
    required this.profile,
    required this.importMode,
    this.importedProgress = 0,
    this.skippedProgress = 0,
    this.importedBookmarks = 0,
    this.skippedBookmarks = 0,
    this.importedSettings = 0,
    this.skippedSettings = 0,
  });

  final String profile;
  final String importMode;
  final int importedProgress;
  final int skippedProgress;
  final int importedBookmarks;
  final int skippedBookmarks;
  final int importedSettings;
  final int skippedSettings;

  int get imported => importedProgress + importedBookmarks + importedSettings;

  int get skipped => skippedProgress + skippedBookmarks + skippedSettings;

  /// Human-readable Russian summary for UI snackbars/dialogs.
  String summaryRu() {
    final parts = <String>[
      'прогресс: $importedProgress',
      'закладки: $importedBookmarks',
      'настройки: $importedSettings',
    ];
    final skippedNote = skipped > 0 ? ' (пропущено $skipped)' : '';
    return 'Импорт завершён — ${parts.join(', ')}$skippedNote';
  }
}
