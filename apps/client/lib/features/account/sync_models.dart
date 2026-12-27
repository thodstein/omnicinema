/// Cross-device library state synced through PocketBase with Last-Write-Wins
/// conflict resolution per item/setting.
class SyncSnapshot {
  SyncSnapshot({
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

  /// media id -> {position_ms, duration_ms, updated_at, title?}
  final Map<String, Map<String, dynamic>> progress;

  /// media id -> updated_at (ms since epoch)
  final Map<String, int> favorites;
  final Map<String, int> watchlist;
  final Map<String, String> settings;
  final Map<String, int> settingTimes;

  factory SyncSnapshot.fromJson(Map<String, dynamic> json) {
    Map<String, int> intMap(Object? raw) {
      final out = <String, int>{};
      if (raw is Map) {
        raw.forEach((key, value) {
          if (value is num) out[key.toString()] = value.toInt();
        });
      }
      return out;
    }

    final progress = <String, Map<String, dynamic>>{};
    final rawProgress = json['progress'];
    if (rawProgress is Map) {
      rawProgress.forEach((key, value) {
        if (value is Map) {
          progress[key.toString()] = value.map(
            (k, v) => MapEntry(k.toString(), v),
          );
        }
      });
    }
    final settings = <String, String>{};
    final rawSettings = json['settings'];
    if (rawSettings is Map) {
      rawSettings.forEach(
        (key, value) => settings[key.toString()] = value.toString(),
      );
    }
    return SyncSnapshot(
      progress: progress,
      favorites: intMap(json['favorites']),
      watchlist: intMap(json['watchlist']),
      settings: settings,
      settingTimes: intMap(json['setting_times']),
    );
  }

  Map<String, dynamic> toJson() => {
    'progress': progress,
    'favorites': favorites,
    'watchlist': watchlist,
    'settings': settings,
    'setting_times': settingTimes,
  };

  int get updatedAt {
    var latest = 0;
    void bump(int value) {
      if (value > latest) latest = value;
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

  List<String> get favoriteIds => _sortedIds(favorites);
  List<String> get watchlistIds => _sortedIds(watchlist);

  static List<String> _sortedIds(Map<String, int> map) {
    // Negative values are deletion tombstones (abs = time of removal).
    final ids = map.entries
        .where((entry) => entry.value > 0)
        .map((entry) => entry.key)
        .toList();
    ids.sort((a, b) => (map[b] ?? 0).compareTo(map[a] ?? 0));
    return ids;
  }

  /// Per-key last-write-wins merge; the newer timestamp wins, ties keep this value.
  SyncSnapshot merge(SyncSnapshot other) {
    final merged = SyncSnapshot(
      progress: {
        for (final entry in progress.entries)
          entry.key: Map<String, dynamic>.from(entry.value),
      },
      favorites: Map<String, int>.from(favorites),
      watchlist: Map<String, int>.from(watchlist),
      settings: Map<String, String>.from(settings),
      settingTimes: Map<String, int>.from(settingTimes),
    );
    other.progress.forEach((id, remote) {
      final local = merged.progress[id];
      if (local == null || _ts(remote) > _ts(local)) {
        merged.progress[id] = Map<String, dynamic>.from(remote);
      }
    });
    void mergeTimes(Map<String, int> target, Map<String, int> source) {
      source.forEach((key, value) {
        // Absolute value is the write time; the sign marks add (+) or delete (-).
        if (!target.containsKey(key) || value.abs() > target[key]!.abs()) {
          target[key] = value;
        }
      });
    }

    mergeTimes(merged.favorites, other.favorites);
    mergeTimes(merged.watchlist, other.watchlist);
    mergeTimes(merged.settingTimes, other.settingTimes);
    other.settings.forEach((key, value) {
      if (!merged.settings.containsKey(key) ||
          (other.settingTimes[key] ?? 0) >= (settingTimes[key] ?? 0)) {
        merged.settings[key] = value;
      }
    });
    return merged;
  }

  static int _ts(Map<String, dynamic> item) {
    final ts = item['updated_at'];
    return ts is num ? ts.toInt() : 0;
  }
}

/// Authenticated PocketBase session (token + user record id).
class AuthSession {
  const AuthSession({
    required this.token,
    required this.userId,
    required this.email,
  });

  final String token;
  final String userId;
  final String email;

  Map<String, dynamic> toJson() => {
    'token': token,
    'user_id': userId,
    'email': email,
  };

  static AuthSession? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final token = raw['token']?.toString() ?? '';
    final userId = raw['user_id']?.toString() ?? '';
    if (token.isEmpty || userId.isEmpty) return null;
    return AuthSession(
      token: token,
      userId: userId,
      email: raw['email']?.toString() ?? '',
    );
  }
}

/// User-facing synchronization error with a Russian explanation.
class SyncException implements Exception {
  SyncException(this.message);

  final String message;

  @override
  String toString() => message;
}
