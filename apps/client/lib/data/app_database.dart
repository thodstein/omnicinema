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

/// Favorites / bookmarks (local library) per profile.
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
  BoolColumn get degraded => boolean().withDefault(const Constant(false))();
  TextColumn get degradedReason => text().withDefault(const Constant(''))();
  IntColumn get createdAt => integer()();
  IntColumn get updatedAt => integer()();
  IntColumn get lastUsedAt => integer()();
  IntColumn get artifactVersion => integer().withDefault(const Constant(1))();

  @override
  Set<Column> get primaryKey => {cacheKey};
}

@DriftDatabase(
  tables: [
    WatchProgress,
    Bookmarks,
    AppSettings,
    DownloadTasks,
    LocalizationCache,
  ],
)
class AppDatabase extends _$AppDatabase {
  AppDatabase(super.e);

  @override
  int get schemaVersion => 2;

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
    },
    beforeOpen: (details) async {
      // Foreign keys are not used yet, but keep the pragma explicit so future
      // migrations get referential integrity from day one.
      await customStatement('PRAGMA foreign_keys = ON');
    },
  );
}
