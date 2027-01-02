import '../sync_models.dart';

/// Incremental state fragment: only the entries changed after a cursor.
///
/// Each entry carries its own write timestamp (`updated_at` for progress,
/// signed timestamps for favorites/watchlist, `setting_times` for settings),
/// so applying a delta is a Last-Write-Wins merge identical to a full
/// snapshot merge.
class SyncDelta {
  SyncDelta({
    Map<String, Map<String, dynamic>>? progress,
    Map<String, int>? favorites,
    Map<String, int>? watchlist,
    Map<String, String>? settings,
    Map<String, int>? settingTimes,
  }) : progress = progress ?? <String, Map<String, dynamic>>{},
       favorites = favorites ?? <String, int>{},
       watchlist = watchlist ?? <String, int>{},
       settings = settings ?? <String, String>{},
       settingTimes = settingTimes ?? <String, int>{};

  final Map<String, Map<String, dynamic>> progress;
  final Map<String, int> favorites;
  final Map<String, int> watchlist;
  final Map<String, String> settings;
  final Map<String, int> settingTimes;

  bool get isEmpty =>
      progress.isEmpty &&
      favorites.isEmpty &&
      watchlist.isEmpty &&
      settings.isEmpty;

  /// Latest timestamp carried by this delta (absolute values for tombstones).
  int get latestUpdatedAt {
    var latest = 0;
    void bump(int value) {
      final abs = value < 0 ? -value : value;
      if (abs > latest) latest = abs;
    }

    for (final item in progress.values) {
      final ts = item['updated_at'];
      if (ts is num) bump(ts.toInt());
    }
    favorites.values.forEach(bump);
    watchlist.values.forEach(bump);
    settingTimes.values.forEach(bump);
    return latest;
  }

  /// Materializes the delta as a snapshot suitable for [SyncSnapshot.merge].
  SyncSnapshot toSnapshot() => SyncSnapshot(
    progress: {
      for (final entry in progress.entries)
        entry.key: Map<String, dynamic>.from(entry.value),
    },
    favorites: Map<String, int>.from(favorites),
    watchlist: Map<String, int>.from(watchlist),
    settings: Map<String, String>.from(settings),
    settingTimes: Map<String, int>.from(settingTimes),
  );

  Map<String, dynamic> toJson() => {
    'progress': progress,
    'favorites': favorites,
    'watchlist': watchlist,
    'settings': settings,
    'setting_times': settingTimes,
  };

  factory SyncDelta.fromJson(Map<String, dynamic> json) {
    final snapshot = SyncSnapshot.fromJson(json);
    return SyncDelta(
      progress: snapshot.progress,
      favorites: snapshot.favorites,
      watchlist: snapshot.watchlist,
      settings: snapshot.settings,
      settingTimes: snapshot.settingTimes,
    );
  }
}

/// Delta helpers over [SyncSnapshot].
extension SyncDeltaOps on SyncSnapshot {
  /// Returns only entries whose write timestamp is strictly newer than
  /// [cursorMs] (delete tombstones use the absolute timestamp).
  SyncDelta toDeltaSince(int cursorMs) {
    final deltaProgress = <String, Map<String, dynamic>>{};
    progress.forEach((id, item) {
      final ts = item['updated_at'];
      if (ts is num && ts.toInt() > cursorMs) {
        deltaProgress[id] = Map<String, dynamic>.from(item);
      }
    });
    final deltaFavorites = <String, int>{};
    favorites.forEach((id, value) {
      final abs = value < 0 ? -value : value;
      if (abs > cursorMs) deltaFavorites[id] = value;
    });
    final deltaWatchlist = <String, int>{};
    watchlist.forEach((id, value) {
      final abs = value < 0 ? -value : value;
      if (abs > cursorMs) deltaWatchlist[id] = value;
    });
    final deltaSettings = <String, String>{};
    final deltaSettingTimes = <String, int>{};
    settings.forEach((key, value) {
      final ts = settingTimes[key] ?? 0;
      if (ts > cursorMs) {
        deltaSettings[key] = value;
        deltaSettingTimes[key] = ts;
      }
    });
    return SyncDelta(
      progress: deltaProgress,
      favorites: deltaFavorites,
      watchlist: deltaWatchlist,
      settings: deltaSettings,
      settingTimes: deltaSettingTimes,
    );
  }

  /// Applies [delta] with per-entry LWW; returns a new snapshot, leaving this
  /// instance unchanged.
  SyncSnapshot applyDelta(SyncDelta delta) => merge(delta.toSnapshot());
}
