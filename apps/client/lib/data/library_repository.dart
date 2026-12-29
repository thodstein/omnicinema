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

  static void _assertAllowedListType(String value) {
    if (value != listFavorite && value != listWatchlist) {
      throw ArgumentError('Неизвестный список библиотеки: $value');
    }
  }

  static void _assertAllowedProfile(String profile) {
    if (profile.trim().isEmpty) {
      throw ArgumentError('Профиль не указан');
    }
    if (profile == vaultProfile) {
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
  /// ("Смотреть позже"). Moving an item to the other list keeps it once.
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
            createdAt: Value(
              existing?.createdAt ?? DateTime.now().millisecondsSinceEpoch,
            ),
          ),
        );
    return true;
  }

  Future<List<Bookmark>> listBookmarks(
    String profile, {
    int limit = 100,
    String? listType,
  }) async {
    _assertAllowedProfile(profile);
    if (listType != null) _assertAllowedListType(listType);
    final query = db.select(db.bookmarks)
      ..where(
        (t) =>
            t.profileType.equals(profile) &
            (listType == null
                ? const Constant(true)
                : t.listType.equals(listType)),
      )
      ..orderBy([(t) => OrderingTerm.desc(t.createdAt)])
      ..limit(limit);
    return query.get();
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

  Future<void> close() => db.close();
}
