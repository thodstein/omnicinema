import 'dart:convert';
import 'dart:math';

import 'package:drift/drift.dart';

import '../api/hub_models.dart';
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

  // Collections (playlists) limits and validation.
  static const int maxCollectionsPerProfile = 100;
  static const int maxCollectionItems = 500;
  static const int maxCollectionNameLength = 60;

  static final Random _collectionRandom = Random.secure();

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

  static String collectionKey(String profile, String id) => '$profile|$id';

  static String collectionItemKey(
    String profile,
    String collectionId,
    String mediaId,
  ) => '$profile|$collectionId|$mediaId';

  /// Serializes a [MediaCard] into the JSON snapshot stored with collection
  /// items (wire-compatible with [MediaCard.fromJson]).
  static Map<String, dynamic> mediaCardToJson(MediaCard card) => {
    'id': card.id,
    'media_type': card.mediaType,
    'category': card.category,
    'title': card.title,
    if (card.tmdbId != null) 'tmdb_id': card.tmdbId,
    if (card.kpId != null) 'kp_id': card.kpId,
    'imdb_id': card.imdbId,
    'original_title': card.originalTitle,
    'year': card.year,
    'rating_tmdb': card.ratingTmdb,
    'rating_kp': card.ratingKp,
    'rating': card.rating,
    'rating_source': card.ratingSource,
    'poster_url': card.posterUrl,
    'backdrop_url': card.backdropUrl,
    'age_rating': card.ageRating,
    'source_url': card.sourceUrl,
    'ai_engine_tags': card.aiEngineTags,
    'overview': card.overview,
    'genres': card.genres,
  };

  static String _generateCollectionId() {
    final buffer = StringBuffer();
    for (var i = 0; i < 8; i++) {
      buffer.write(
        _collectionRandom.nextInt(256).toRadixString(16).padLeft(2, '0'),
      );
    }
    return buffer.toString();
  }

  static String _validateCollectionName(String name) {
    final trimmed = name.trim();
    if (trimmed.isEmpty) {
      throw ArgumentError('Название коллекции не может быть пустым');
    }
    if (trimmed.length > maxCollectionNameLength) {
      throw ArgumentError(
        'Название коллекции слишком длинное (максимум '
        '$maxCollectionNameLength символов)',
      );
    }
    return trimmed;
  }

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

  // ------------------------------------------------------------- collections

  Future<int> _collectionItemCount(String profile, String collectionId) async {
    final rows = await db
        .customSelect(
          'SELECT COUNT(*) AS total FROM collection_items '
          'WHERE profile_type = ? AND collection_id = ?',
          variables: [
            Variable.withString(profile),
            Variable.withString(collectionId),
          ],
        )
        .get();
    if (rows.isEmpty) return 0;
    return rows.first.read<int>('total');
  }

  Future<Map<String, int>> _collectionItemCounts(String profile) async {
    final rows = await db
        .customSelect(
          'SELECT collection_id, COUNT(*) AS total FROM collection_items '
          'WHERE profile_type = ? GROUP BY collection_id',
          variables: [Variable.withString(profile)],
        )
        .get();
    return {
      for (final row in rows)
        row.read<String>('collection_id'): row.read<int>('total'),
    };
  }

  static CollectionRecord _toCollectionRecord(
    CollectionRow row,
    int itemCount,
  ) => CollectionRecord(
    id: row.id,
    name: row.name,
    createdAtMs: row.createdAt,
    updatedAtMs: row.updatedAt,
    itemCount: itemCount,
  );

  static Map<String, dynamic> _decodeMediaJson(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return const {};
    try {
      final decoded = jsonDecode(trimmed);
      if (decoded is Map<String, dynamic>) return decoded;
      if (decoded is Map) return Map<String, dynamic>.from(decoded);
    } catch (_) {
      // Corrupt snapshot -> empty map; the item still renders from columns.
    }
    return const {};
  }

  static CollectionItem _toCollectionItem(CollectionItemRow row) =>
      CollectionItem(
        collectionId: row.collectionId,
        mediaId: row.mediaId,
        title: row.title,
        mediaType: row.mediaType,
        posterUrl: row.posterUrl,
        backdropUrl: row.backdropUrl,
        year: row.year,
        addedAtMs: row.addedAt,
        mediaJson: _decodeMediaJson(row.mediaJson),
      );

  static String _encodeMediaSnapshot(MediaCard card) {
    var map = mediaCardToJson(card);
    var encoded = jsonEncode(map);
    if (encoded.length <= _maxMediaJsonLength) return encoded;
    map = {...map, 'overview': ''};
    encoded = jsonEncode(map);
    if (encoded.length <= _maxMediaJsonLength) return encoded;
    map = {
      ...map,
      'genres': const <String>[],
      'ai_engine_tags': const <String>[],
    };
    encoded = jsonEncode(map);
    if (encoded.length <= _maxMediaJsonLength) return encoded;
    return jsonEncode({
      'id': card.id,
      'media_type': card.mediaType,
      'category': card.category,
      'title': _clip(card.title, _maxTitleLength),
      'poster_url': _clip(card.posterUrl, _maxUrlLength),
      'backdrop_url': _clip(card.backdropUrl, _maxUrlLength),
      'year': card.year,
      'imdb_id': _clip(card.imdbId, _maxShortLength),
    });
  }

  /// Creates a named collection (playlist) for [profileType].
  ///
  /// Names are trimmed, must be 1..[maxCollectionNameLength] characters and
  /// stay unique per profile (case-insensitive). Throws [ArgumentError] for an
  /// invalid name/profile and [StateError] for a duplicate name or when the
  /// profile already has [maxCollectionsPerProfile] collections.
  Future<CollectionRecord> createCollection(
    String profileType,
    String name, {
    int? nowMs,
  }) async {
    _assertAllowedProfile(profileType);
    final cleanName = _validateCollectionName(name);
    final rows = await (db.select(
      db.collections,
    )..where((t) => t.profileType.equals(profileType))).get();
    final lowered = cleanName.toLowerCase();
    if (rows.any((row) => row.name.trim().toLowerCase() == lowered)) {
      throw StateError('Коллекция с таким названием уже есть');
    }
    if (rows.length >= maxCollectionsPerProfile) {
      throw StateError('Достигнут лимит коллекций ($maxCollectionsPerProfile)');
    }
    var id = _generateCollectionId();
    var attempts = 0;
    while (attempts < 8) {
      final clash = await (db.select(
        db.collections,
      )..where((t) => t.id.equals(id))).getSingleOrNull();
      if (clash == null) break;
      id = _generateCollectionId();
      attempts++;
    }
    final timestamp = nowMs ?? DateTime.now().millisecondsSinceEpoch;
    await db
        .into(db.collections)
        .insert(
          CollectionsCompanion.insert(
            key: collectionKey(profileType, id),
            profileType: profileType,
            id: id,
            name: cleanName,
            createdAt: timestamp,
            updatedAt: timestamp,
          ),
        );
    return CollectionRecord(
      id: id,
      name: cleanName,
      createdAtMs: timestamp,
      updatedAtMs: timestamp,
      itemCount: 0,
    );
  }

  /// Renames a collection; returns `null` when the collection is missing.
  ///
  /// Applies the same name validation and duplicate check as
  /// [createCollection] (a collection may keep/change the case of its own
  /// name). Refreshes `updatedAt`.
  Future<CollectionRecord?> renameCollection(
    String profileType,
    String id,
    String name, {
    int? nowMs,
  }) async {
    _assertAllowedProfile(profileType);
    final cleanName = _validateCollectionName(name);
    final key = collectionKey(profileType, id);
    final existing = await (db.select(
      db.collections,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
    if (existing == null) return null;
    final siblings = await (db.select(
      db.collections,
    )..where((t) => t.profileType.equals(profileType))).get();
    final lowered = cleanName.toLowerCase();
    if (siblings.any(
      (row) => row.id != id && row.name.trim().toLowerCase() == lowered,
    )) {
      throw StateError('Коллекция с таким названием уже есть');
    }
    final timestamp = nowMs ?? DateTime.now().millisecondsSinceEpoch;
    await (db.update(db.collections)..where((t) => t.key.equals(key))).write(
      CollectionsCompanion(name: Value(cleanName), updatedAt: Value(timestamp)),
    );
    final count = await _collectionItemCount(profileType, id);
    return CollectionRecord(
      id: id,
      name: cleanName,
      createdAtMs: existing.createdAt,
      updatedAtMs: timestamp,
      itemCount: count,
    );
  }

  /// Deletes a collection and all of its items (transactional).
  Future<void> deleteCollection(String profileType, String id) async {
    _assertAllowedProfile(profileType);
    await db.transaction(() async {
      await (db.delete(db.collectionItems)..where(
            (t) =>
                t.profileType.equals(profileType) & t.collectionId.equals(id),
          ))
          .go();
      await (db.delete(
        db.collections,
      )..where((t) => t.key.equals(collectionKey(profileType, id)))).go();
    });
  }

  /// Lists the profile's collections newest-updated first with item counts.
  Future<List<CollectionRecord>> listCollections(String profileType) async {
    _assertAllowedProfile(profileType);
    final rows =
        await (db.select(db.collections)
              ..where((t) => t.profileType.equals(profileType))
              ..orderBy([
                (t) => OrderingTerm.desc(t.updatedAt),
                (t) => OrderingTerm.desc(t.createdAt),
                (t) => OrderingTerm.asc(t.id),
              ]))
            .get();
    if (rows.isEmpty) return const [];
    final counts = await _collectionItemCounts(profileType);
    return [
      for (final row in rows) _toCollectionRecord(row, counts[row.id] ?? 0),
    ];
  }

  /// Lists titles of a collection, newest-added first.
  Future<List<CollectionItem>> listCollectionItems(
    String profileType,
    String collectionId,
  ) async {
    _assertAllowedProfile(profileType);
    final rows =
        await (db.select(db.collectionItems)
              ..where(
                (t) =>
                    t.profileType.equals(profileType) &
                    t.collectionId.equals(collectionId),
              )
              ..orderBy([
                (t) => OrderingTerm.desc(t.addedAt),
                (t) => OrderingTerm.asc(t.mediaId),
              ]))
            .get();
    return rows.map(_toCollectionItem).toList(growable: false);
  }

  /// Adds [card] to a collection (idempotent).
  ///
  /// Returns `false` when the collection does not exist or the title is
  /// already saved (existing snapshot and `addedAt` are kept). Throws
  /// [StateError] when the collection already has [maxCollectionItems] items.
  Future<bool> addToCollection(
    String profileType,
    String collectionId,
    MediaCard card, {
    int? nowMs,
  }) async {
    _assertAllowedProfile(profileType);
    final collectionKeyValue = collectionKey(profileType, collectionId);
    final collection = await (db.select(
      db.collections,
    )..where((t) => t.key.equals(collectionKeyValue))).getSingleOrNull();
    if (collection == null) return false;
    final mediaId = card.id.trim();
    if (mediaId.isEmpty) {
      throw ArgumentError('Не указан идентификатор тайтла');
    }
    final key = collectionItemKey(profileType, collectionId, mediaId);
    final existing = await (db.select(
      db.collectionItems,
    )..where((t) => t.key.equals(key))).getSingleOrNull();
    if (existing != null) return false;
    final count = await _collectionItemCount(profileType, collectionId);
    if (count >= maxCollectionItems) {
      throw StateError(
        'Достигнут лимит тайтлов в коллекции ($maxCollectionItems)',
      );
    }
    final timestamp = nowMs ?? DateTime.now().millisecondsSinceEpoch;
    final snapshot = _encodeMediaSnapshot(card);
    await db.transaction(() async {
      await db
          .into(db.collectionItems)
          .insert(
            CollectionItemsCompanion.insert(
              key: key,
              profileType: profileType,
              collectionId: collectionId,
              mediaId: mediaId,
              title: card.title,
              mediaType: Value(card.mediaType),
              posterUrl: Value(card.posterUrl),
              backdropUrl: Value(card.backdropUrl),
              year: Value(card.year < 0 ? 0 : card.year),
              mediaJson: Value(snapshot),
              addedAt: timestamp,
            ),
          );
      await (db.update(db.collections)
            ..where((t) => t.key.equals(collectionKeyValue)))
          .write(CollectionsCompanion(updatedAt: Value(timestamp)));
    });
    return true;
  }

  /// Removes a title from a collection; returns `true` when it was present.
  Future<bool> removeFromCollection(
    String profileType,
    String collectionId,
    String mediaId, {
    int? nowMs,
  }) async {
    _assertAllowedProfile(profileType);
    final key = collectionItemKey(profileType, collectionId, mediaId.trim());
    final removed = await db.transaction(() async {
      final count = await (db.delete(
        db.collectionItems,
      )..where((t) => t.key.equals(key))).go();
      if (count > 0) {
        final timestamp = nowMs ?? DateTime.now().millisecondsSinceEpoch;
        await (db.update(db.collections)..where(
              (t) => t.key.equals(collectionKey(profileType, collectionId)),
            ))
            .write(CollectionsCompanion(updatedAt: Value(timestamp)));
      }
      return count;
    });
    return removed > 0;
  }

  /// IDs of collections of [profileType] that contain [mediaId].
  Future<Set<String>> collectionsForMedia(
    String profileType,
    String mediaId,
  ) async {
    _assertAllowedProfile(profileType);
    final rows =
        await (db.select(db.collectionItems)..where(
              (t) =>
                  t.profileType.equals(profileType) &
                  t.mediaId.equals(mediaId.trim()),
            ))
            .get();
    return {for (final row in rows) row.collectionId};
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
  static const int maxPlaybackPreferencesBytes = 32768;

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
  static const int _maxMediaJsonLength = 4096;

  static String _clip(String value, int maxLength) =>
      value.length <= maxLength ? value : value.substring(0, maxLength);

  /// Exports watch progress, bookmarks (with statuses), app settings and
  /// collections (name + items with offline media snapshots) of [profile] as a
  /// versioned JSON document (`format: 1`).
  ///
  /// When [playbackPreferences] is a non-empty map (see
  /// `PlaybackPreferences.toJson`), it is embedded as the optional
  /// `playback_preferences` section unless that would exceed
  /// [maxExportBytes]; an oversized section is omitted without failing the
  /// export. Without the argument the section is absent (backwards
  /// compatible payloads).
  ///
  /// Vault is rejected; service caches (download tasks, RU-localization
  /// cache) and device-bound settings (`sync` snapshot, `downloads` directory)
  /// are not exported. Records are capped to [maxPortableRecords] per section,
  /// collections to [maxCollectionsPerProfile] with [maxCollectionItems] items
  /// each, and string fields are clipped to stable limits so any export
  /// produced here can be imported back.
  Future<String> exportLibrary(
    String profile, {
    Map<String, dynamic>? playbackPreferences,
  }) async {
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
    final collectionRows =
        await (db.select(db.collections)
              ..where((t) => t.profileType.equals(profile))
              ..orderBy([
                (t) => OrderingTerm.desc(t.updatedAt),
                (t) => OrderingTerm.asc(t.id),
              ])
              ..limit(maxCollectionsPerProfile))
            .get();
    final collectionList = <Map<String, Object?>>[];
    for (final collection in collectionRows) {
      final itemRows =
          await (db.select(db.collectionItems)
                ..where(
                  (t) =>
                      t.profileType.equals(profile) &
                      t.collectionId.equals(collection.id),
                )
                ..orderBy([
                  (t) => OrderingTerm.desc(t.addedAt),
                  (t) => OrderingTerm.asc(t.mediaId),
                ])
                ..limit(maxCollectionItems))
              .get();
      final items = <Map<String, Object?>>[];
      for (final row in itemRows) {
        items.add({
          'media_id': _clip(row.mediaId, _maxIdLength),
          'title': _clip(row.title, _maxTitleLength),
          'media_type': _clip(row.mediaType, _maxShortLength),
          'poster_url': _clip(row.posterUrl, _maxUrlLength),
          'backdrop_url': _clip(row.backdropUrl, _maxUrlLength),
          'year': row.year,
          'media_json': row.mediaJson.length <= _maxMediaJsonLength
              ? row.mediaJson
              : '{}',
          'added_at': row.addedAt,
        });
      }
      final entry = <String, Object?>{
        'id': _clip(collection.id, _maxIdLength),
        'name': _clip(collection.name, maxCollectionNameLength),
        'created_at': collection.createdAt,
        'updated_at': collection.updatedAt,
        'items': items,
      };
      if (!fits(entry)) break;
      collectionList.add(entry);
    }

    Map<String, dynamic>? exportedPlaybackPreferences;
    if (playbackPreferences != null && playbackPreferences.isNotEmpty) {
      final entry = <String, Object?>{
        'playback_preferences': playbackPreferences,
      };
      if (fits(entry)) {
        exportedPlaybackPreferences = playbackPreferences;
      }
    }

    final payload = <String, Object?>{
      'format': exportFormatVersion,
      'exported_at': DateTime.now().millisecondsSinceEpoch,
      'profile': profile,
      'watch_progress': progressList,
      'bookmarks': bookmarkList,
      'settings': settingList,
      'collections': collectionList,
      'playback_preferences': ?exportedPlaybackPreferences,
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

  static List<_ImportCollection>? _parseCollectionsPayload(
    Map<String, dynamic> root,
  ) {
    if (!root.containsKey('collections') || root['collections'] == null) {
      return null;
    }
    final value = root['collections'];
    if (value is! List) {
      throw const FormatException('Поле collections должно быть массивом');
    }
    if (value.length > maxCollectionsPerProfile) {
      throw FormatException(
        'Слишком много коллекций: ${value.length} '
        '(максимум $maxCollectionsPerProfile)',
      );
    }
    final result = <_ImportCollection>[];
    for (final rawCollection in value) {
      if (rawCollection is! Map) {
        throw const FormatException('Элемент collections должен быть объектом');
      }
      final map = Map<String, dynamic>.from(rawCollection);
      final id = map['id'];
      if (id is! String || id.trim().isEmpty || id.length > _maxIdLength) {
        throw const FormatException('Некорректный идентификатор коллекции');
      }
      final rawName = map['name'];
      if (rawName is! String || rawName.trim().isEmpty) {
        throw const FormatException('Некорректное название коллекции');
      }
      final name = rawName.trim();
      if (name.length > maxCollectionNameLength) {
        throw FormatException(
          'Название коллекции слишком длинное (максимум '
          '$maxCollectionNameLength символов)',
        );
      }
      final createdAt = _readInt(map, 'created_at');
      final updatedAt = _readInt(map, 'updated_at');
      if (createdAt == null || updatedAt == null) {
        throw const FormatException('Некорректные метки времени коллекции');
      }
      final rawItems = map['items'];
      final items = <_ImportCollectionItem>[];
      if (rawItems != null) {
        if (rawItems is! List) {
          throw const FormatException(
            'Поле items коллекции должно быть массивом',
          );
        }
        if (rawItems.length > maxCollectionItems) {
          throw FormatException(
            'Слишком много тайтлов в коллекции: ${rawItems.length} '
            '(максимум $maxCollectionItems)',
          );
        }
        for (final rawItem in rawItems) {
          if (rawItem is! Map) {
            throw const FormatException(
              'Элемент коллекции должен быть объектом',
            );
          }
          final itemMap = Map<String, dynamic>.from(rawItem);
          final mediaId = _readString(
            itemMap,
            'media_id',
            maxLength: _maxIdLength,
          );
          if (mediaId == null || mediaId.trim().isEmpty) {
            throw const FormatException(
              'Некорректный идентификатор тайтла в коллекции',
            );
          }
          final title = _readString(
            itemMap,
            'title',
            maxLength: _maxTitleLength,
          );
          final mediaType = _readString(
            itemMap,
            'media_type',
            maxLength: _maxShortLength,
          );
          final posterUrl = _readString(
            itemMap,
            'poster_url',
            maxLength: _maxUrlLength,
          );
          final backdropUrl = _readString(
            itemMap,
            'backdrop_url',
            maxLength: _maxUrlLength,
          );
          final mediaJson = _readString(
            itemMap,
            'media_json',
            maxLength: _maxMediaJsonLength,
          );
          final year = _readInt(itemMap, 'year');
          final addedAt = _readInt(itemMap, 'added_at');
          if (title == null ||
              mediaType == null ||
              posterUrl == null ||
              backdropUrl == null ||
              mediaJson == null ||
              year == null ||
              addedAt == null) {
            throw const FormatException(
              'Некорректные данные тайтла в коллекции',
            );
          }
          var validJson = true;
          if (mediaJson.trim().isNotEmpty) {
            try {
              validJson = jsonDecode(mediaJson) is Map;
            } catch (_) {
              validJson = false;
            }
          }
          if (!validJson) {
            throw const FormatException(
              'Некорректный снимок тайтла в коллекции',
            );
          }
          items.add(
            _ImportCollectionItem(
              mediaId: mediaId.trim(),
              title: title,
              mediaType: mediaType,
              posterUrl: posterUrl,
              backdropUrl: backdropUrl,
              year: year > 9999 ? 9999 : year,
              mediaJson: mediaJson.trim().isEmpty ? '{}' : mediaJson,
              addedAt: addedAt,
            ),
          );
        }
      }
      result.add(
        _ImportCollection(
          id: id.trim(),
          name: name,
          createdAt: createdAt,
          updatedAt: updatedAt,
          items: items,
        ),
      );
    }
    return result;
  }

  /// Imports a JSON document produced by [exportLibrary] into [profile].
  ///
  /// [importMode] is [importModeMerge] (last-write-wins by `updatedAt` for
  /// progress/settings/collections, `createdAt` for bookmarks and `addedAt`
  /// for collection items; older incoming rows are skipped) or
  /// [importModeReplace] (first drops the profile's progress, bookmarks,
  /// collection items, collections and non-device settings, then inserts the
  /// incoming rows; device caches — downloads and RU-localization cache — are
  /// kept).
  ///
  /// The `collections` section is optional in a dump: when the key is absent
  /// (older exports) existing collections are left untouched in both modes;
  /// when present, `replace` swaps the profile's collections/items and `merge`
  /// merges them LWW. Structural violations inside `collections` (too many
  /// collections/items, invalid name or oversized fields) throw
  /// [FormatException] with a Russian message and import nothing.
  ///
  /// The optional `playback_preferences` section is validated (must be a JSON
  /// object no larger than [maxPlaybackPreferencesBytes] bytes) and returned
  /// in [LibraryImportResult.playbackPreferences] for the caller to apply; it
  /// is never written to the Drift database. Invalid or oversized sections
  /// throw [FormatException] and import nothing.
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
    final parsedCollections = _parseCollectionsPayload(root);
    final parsedPlaybackPreferences = _parsePlaybackPreferencesPayload(root);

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
        // Collections are only replaced when the dump contains the section;
        // dumps without it leave existing collections intact.
        if (parsedCollections != null) {
          await (db.delete(
            db.collectionItems,
          )..where((t) => t.profileType.equals(profile))).go();
          await (db.delete(
            db.collections,
          )..where((t) => t.profileType.equals(profile))).go();
        }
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

      var importedCollections = 0;
      var skippedCollections = 0;
      var importedCollectionItems = 0;
      var skippedCollectionItems = 0;
      if (parsedCollections != null) {
        for (final incoming in parsedCollections) {
          final key = collectionKey(profile, incoming.id);
          final existingCollection = await (db.select(
            db.collections,
          )..where((t) => t.key.equals(key))).getSingleOrNull();
          var acceptCollection = true;
          if (existingCollection != null) {
            if (existingCollection.profileType != profile ||
                (importMode == importModeMerge &&
                    existingCollection.updatedAt > incoming.updatedAt)) {
              acceptCollection = false;
              skippedCollections++;
            }
          } else {
            final profileCollections = await (db.select(
              db.collections,
            )..where((t) => t.profileType.equals(profile))).get();
            if (profileCollections.length >= maxCollectionsPerProfile) {
              acceptCollection = false;
              skippedCollections++;
            }
          }
          if (acceptCollection) {
            await db
                .into(db.collections)
                .insertOnConflictUpdate(
                  CollectionsCompanion(
                    key: Value(key),
                    profileType: Value(profile),
                    id: Value(incoming.id),
                    name: Value(incoming.name),
                    createdAt: Value(
                      existingCollection?.createdAt ?? incoming.createdAt,
                    ),
                    updatedAt: Value(incoming.updatedAt),
                  ),
                );
            importedCollections++;
          }
          final collectionExists =
              acceptCollection ||
              existingCollection != null ||
              (await (db.select(
                    db.collections,
                  )..where((t) => t.key.equals(key))).getSingleOrNull()) !=
                  null;
          if (!collectionExists) {
            // The collection itself was rejected (e.g. profile limit) and
            // does not exist — never leave orphaned items behind.
            skippedCollectionItems += incoming.items.length;
            continue;
          }
          for (final item in incoming.items) {
            final itemKey = collectionItemKey(
              profile,
              incoming.id,
              item.mediaId,
            );
            final existingItem = await (db.select(
              db.collectionItems,
            )..where((t) => t.key.equals(itemKey))).getSingleOrNull();
            if (existingItem != null) {
              if (existingItem.profileType != profile ||
                  (importMode == importModeMerge &&
                      existingItem.addedAt > item.addedAt)) {
                skippedCollectionItems++;
                continue;
              }
            } else {
              final count = await _collectionItemCount(profile, incoming.id);
              if (count >= maxCollectionItems) {
                skippedCollectionItems++;
                continue;
              }
            }
            await db
                .into(db.collectionItems)
                .insertOnConflictUpdate(
                  CollectionItemsCompanion(
                    key: Value(itemKey),
                    profileType: Value(profile),
                    collectionId: Value(incoming.id),
                    mediaId: Value(item.mediaId),
                    title: Value(item.title),
                    mediaType: Value(item.mediaType),
                    posterUrl: Value(item.posterUrl),
                    backdropUrl: Value(item.backdropUrl),
                    year: Value(item.year),
                    mediaJson: Value(item.mediaJson),
                    addedAt: Value(item.addedAt),
                  ),
                );
            importedCollectionItems++;
          }
        }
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
        importedCollections: importedCollections,
        skippedCollections: skippedCollections,
        importedCollectionItems: importedCollectionItems,
        skippedCollectionItems: skippedCollectionItems,
        playbackPreferences: parsedPlaybackPreferences,
      );
    });
  }

  static Map<String, dynamic>? _parsePlaybackPreferencesPayload(
    Map<String, dynamic> root,
  ) {
    final raw = root['playback_preferences'];
    if (raw == null) return null;
    if (raw is! Map<String, dynamic>) {
      throw const FormatException(
        'Поле playback_preferences должно быть объектом',
      );
    }
    if (utf8.encode(jsonEncode(raw)).length > maxPlaybackPreferencesBytes) {
      throw const FormatException(
        'Секция playback_preferences слишком большая',
      );
    }
    return raw;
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
    this.importedCollections = 0,
    this.skippedCollections = 0,
    this.importedCollectionItems = 0,
    this.skippedCollectionItems = 0,
    this.playbackPreferences,
  });

  final String profile;
  final String importMode;
  final int importedProgress;
  final int skippedProgress;
  final int importedBookmarks;
  final int skippedBookmarks;
  final int importedSettings;
  final int skippedSettings;
  final int importedCollections;
  final int skippedCollections;
  final int importedCollectionItems;
  final int skippedCollectionItems;

  /// Raw `playback_preferences` section from a dump (`null` when the dump has
  /// none). The repository does not persist it: the UI applies it to the
  /// playback preferences store after a successful import.
  final Map<String, dynamic>? playbackPreferences;

  int get imported =>
      importedProgress +
      importedBookmarks +
      importedSettings +
      importedCollections +
      importedCollectionItems;

  int get skipped =>
      skippedProgress +
      skippedBookmarks +
      skippedSettings +
      skippedCollections +
      skippedCollectionItems;

  /// Human-readable Russian summary for UI snackbars/dialogs.
  String summaryRu() {
    final parts = <String>[
      'прогресс: $importedProgress',
      'закладки: $importedBookmarks',
      'настройки: $importedSettings',
      'коллекции: $importedCollections',
    ];
    final skippedNote = skipped > 0 ? ' (пропущено $skipped)' : '';
    return 'Импорт завершён — ${parts.join(', ')}$skippedNote';
  }
}

/// A user collection (playlist) summary with its item count.
class CollectionRecord {
  const CollectionRecord({
    required this.id,
    required this.name,
    required this.createdAtMs,
    required this.updatedAtMs,
    required this.itemCount,
  });

  final String id;
  final String name;
  final int createdAtMs;
  final int updatedAtMs;
  final int itemCount;
}

/// A title saved in a collection with an offline snapshot of its card.
class CollectionItem {
  const CollectionItem({
    required this.collectionId,
    required this.mediaId,
    required this.title,
    required this.mediaType,
    required this.posterUrl,
    required this.backdropUrl,
    required this.year,
    required this.addedAtMs,
    required this.mediaJson,
  });

  final String collectionId;
  final String mediaId;
  final String title;
  final String mediaType;
  final String posterUrl;
  final String backdropUrl;
  final int year;
  final int addedAtMs;
  final Map<String, dynamic> mediaJson;

  /// Parses the stored JSON snapshot back into a [MediaCard]; returns `null`
  /// when the snapshot is missing or corrupt.
  MediaCard? toMediaCard() {
    if (mediaJson.isEmpty) return null;
    try {
      final card = MediaCard.fromJson(mediaJson);
      if (card.id.trim().isEmpty) return null;
      return card;
    } catch (_) {
      return null;
    }
  }
}

class _ImportCollection {
  const _ImportCollection({
    required this.id,
    required this.name,
    required this.createdAt,
    required this.updatedAt,
    required this.items,
  });

  final String id;
  final String name;
  final int createdAt;
  final int updatedAt;
  final List<_ImportCollectionItem> items;
}

class _ImportCollectionItem {
  const _ImportCollectionItem({
    required this.mediaId,
    required this.title,
    required this.mediaType,
    required this.posterUrl,
    required this.backdropUrl,
    required this.year,
    required this.mediaJson,
    required this.addedAt,
  });

  final String mediaId;
  final String title;
  final String mediaType;
  final String posterUrl;
  final String backdropUrl;
  final int year;
  final String mediaJson;
  final int addedAt;
}
