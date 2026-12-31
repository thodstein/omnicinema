import 'package:drift/drift.dart';

part 'app_database.g.dart';

/// Watch progress per media item (and episode) for a profile.
///
/// Vault items are never stored here: the repository rejects the `vault`
/// profile so 18+ history cannot leak into the regular database, sync or UI.
class WatchProgress extends Table {
  TextColumn get key => text()();
  TextColumn get profileType => text()();
  TextColumn get mediaId => text()();
  TextColumn get episodeKey => text().withDefault(const Constant(''))();
  TextColumn get title => text()();
  TextColumn get mediaType => text().withDefault(const Constant(''))();
  TextColumn get posterUrl => text().withDefault(const Constant(''))();
  TextColumn get category => text().withDefault(const Constant(''))();
  TextColumn get imdbId => text().withDefault(const Constant(''))();
  TextColumn get sourceId => text().withDefault(const Constant(''))();
  TextColumn get audioTrack => text().withDefault(const Constant(''))();
  TextColumn get subtitleTrack => text().withDefault(const Constant(''))();
  IntColumn get positionMs => integer().withDefault(const Constant(0))();
  IntColumn get durationMs => integer().withDefault(const Constant(0))();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {key};
}

/// Favorites / watchlist (local library) per profile.
///
/// `listType` distinguishes favorites (`favorite`) from "watch later"
/// (`watchlist`). Existing rows default to favorites (migration v4).
///
/// `status` is the optional viewing status of a library item:
/// `''` (not set), `watching`, `planned`, `completed` or `dropped`
/// (migration v5).
class Bookmarks extends Table {
  TextColumn get key => text()();
  TextColumn get profileType => text()();
  TextColumn get mediaId => text()();
  TextColumn get title => text()();
  TextColumn get mediaType => text().withDefault(const Constant(''))();
  TextColumn get posterUrl => text().withDefault(const Constant(''))();
  TextColumn get category => text().withDefault(const Constant(''))();
  TextColumn get imdbId => text().withDefault(const Constant(''))();
  IntColumn get year => integer().withDefault(const Constant(0))();
  TextColumn get listType => text().withDefault(const Constant('favorite'))();
  TextColumn get status => text().withDefault(const Constant(''))();
  IntColumn get createdAt => integer()();

  @override
  Set<Column> get primaryKey => {key};
}

/// Key/value preferences scoped to profile + section (player, downloads...).
class AppSettings extends Table {
  TextColumn get key => text()();
  TextColumn get profileType => text()();
  TextColumn get scope => text()();
  TextColumn get name => text()();
  TextColumn get value => text()();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {key};
}

/// Persistent metadata for offline downloads (resumable across restarts).
class DownloadTasks extends Table {
  TextColumn get id => text()();
  TextColumn get profileType => text()();
  TextColumn get mediaId => text()();
  TextColumn get title => text()();
  TextColumn get posterUrl => text().withDefault(const Constant(''))();
  TextColumn get sourceLabel => text().withDefault(const Constant(''))();
  TextColumn get url => text()();
  TextColumn get filePath => text()();
  TextColumn get status => text().withDefault(const Constant('queued'))();
  TextColumn get error => text().withDefault(const Constant(''))();
  IntColumn get totalBytes => integer().withDefault(const Constant(0))();
  IntColumn get downloadedBytes => integer().withDefault(const Constant(0))();
  TextColumn get etag => text().withDefault(const Constant(''))();
  BoolColumn get supportsRange =>
      boolean().withDefault(const Constant(false))();
  IntColumn get createdAt => integer()();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {id};
}

/// Cache of finished RU-localization jobs (subtitle/voice artifact URLs).
class LocalizationCache extends Table {
  TextColumn get cacheKey => text()();
  TextColumn get imdbId => text().withDefault(const Constant(''))();
  TextColumn get title => text().withDefault(const Constant(''))();
  TextColumn get mode => text()();
  TextColumn get voice => text().withDefault(const Constant(''))();
  RealColumn get speed => real().withDefault(const Constant(1))();
  TextColumn get subtitleUrl => text().withDefault(const Constant(''))();
  TextColumn get audioUrl => text().withDefault(const Constant(''))();
  TextColumn get voiceManifestUrl => text().withDefault(const Constant(''))();
  TextColumn get voiceManifest => text().withDefault(const Constant(''))();
  TextColumn get voiceFormat => text().withDefault(const Constant(''))();
  IntColumn get voiceCues => integer().withDefault(const Constant(0))();
  BoolColumn get degraded => boolean().withDefault(const Constant(false))();
  TextColumn get degradedReason => text().withDefault(const Constant(''))();
  IntColumn get createdAt => integer()();
  IntColumn get updatedAt => integer()();
  IntColumn get lastUsedAt => integer()();
  IntColumn get artifactVersion => integer().withDefault(const Constant(1))();

  @override
  Set<Column> get primaryKey => {cacheKey};
}

/// Cached voice-over cue clips (`voice.cue.NNNNN.wav`) per localization job.
///
/// On Mobile/Desktop the clip bytes live in files (localPath); on Web the
/// bytes are stored in [data] (Drift/IndexedDB) because browsers do not expose
/// a persistent file-system cache.
class LocalizationClips extends Table {
  TextColumn get cacheKey => text()();
  TextColumn get clipName => text()();
  TextColumn get localPath => text().withDefault(const Constant(''))();
  BlobColumn get data => blob().nullable()();
  IntColumn get sizeBytes => integer().withDefault(const Constant(0))();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {cacheKey, clipName};
}

/// User-named collections (playlists) per profile (migration v6).
///
/// `key` is `'$profileType|$id'`; `id` is a random 16-char hex token.
@DataClassName('CollectionRow')
class Collections extends Table {
  TextColumn get key => text()();
  TextColumn get profileType => text()();
  TextColumn get id => text()();
  TextColumn get name => text()();
  IntColumn get createdAt => integer()();
  IntColumn get updatedAt => integer()();

  @override
  Set<Column> get primaryKey => {key};
}

/// Titles saved inside a collection with an offline JSON snapshot of the
/// [MediaCard] fields (migration v6).
///
/// `key` is `'$profileType|$collectionId|$mediaId'`.
@DataClassName('CollectionItemRow')
class CollectionItems extends Table {
  TextColumn get key => text()();
  TextColumn get profileType => text()();
  TextColumn get collectionId => text()();
  TextColumn get mediaId => text()();
  TextColumn get title => text()();
  TextColumn get mediaType => text().withDefault(const Constant(''))();
  TextColumn get posterUrl => text().withDefault(const Constant(''))();
  TextColumn get backdropUrl => text().withDefault(const Constant(''))();
  IntColumn get year => integer().withDefault(const Constant(0))();
  TextColumn get mediaJson => text().withDefault(const Constant('{}'))();
  IntColumn get addedAt => integer()();

  @override
  Set<Column> get primaryKey => {key};
}

@DriftDatabase(
  tables: [
    WatchProgress,
    Bookmarks,
    AppSettings,
    DownloadTasks,
    LocalizationCache,
    LocalizationClips,
    Collections,
    CollectionItems,
  ],
)
class AppDatabase extends _$AppDatabase {
  AppDatabase(super.e);

  @override
  int get schemaVersion => 6;

  @override
  MigrationStrategy get migration => MigrationStrategy(
    onCreate: (m) async {
      await m.createAll();
    },
    onUpgrade: (m, from, to) async {
      // v2: remember the audio/subtitle tracks chosen by the user so a
      // restored session keeps their dubbing/subtitles preferences.
      if (from < 2) {
        await m.addColumn(watchProgress, watchProgress.audioTrack);
        await m.addColumn(watchProgress, watchProgress.subtitleTrack);
      }
      // v3: cue voice-over manifests and cached cue clips.
      if (from < 3) {
        await m.addColumn(
          localizationCache,
          localizationCache.voiceManifestUrl,
        );
        await m.addColumn(localizationCache, localizationCache.voiceManifest);
        await m.addColumn(localizationCache, localizationCache.voiceFormat);
        await m.addColumn(localizationCache, localizationCache.voiceCues);
        await m.createTable(localizationClips);
      }
      // v4: favorites and "watch later" share the bookmarks table; legacy
      // rows become favorites.
      if (from < 4) {
        await m.addColumn(bookmarks, bookmarks.listType);
      }
      // v5: optional viewing status (watching/planned/completed/dropped).
      if (from < 5) {
        await m.addColumn(bookmarks, bookmarks.status);
      }
      // v6: user collections (playlists) with offline media snapshots.
      if (from < 6) {
        await m.createTable(collections);
        await m.createTable(collectionItems);
      }
    },
    beforeOpen: (details) async {
      // Foreign keys are not used yet, but keep the pragma explicit so future
      // migrations get referential integrity from day one.
      await customStatement('PRAGMA foreign_keys = ON');
    },
  );
}
