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

  /// Latest write timestamp across all entries, including delete tombstones
  /// (their absolute value is the removal time). Used by delta cursors and
  /// realtime push/outbox ordering.
  int get latestUpdatedAt {
    var latest = updatedAt;
    void bumpAbs(int value) {
      final abs = value < 0 ? -value : value;
      if (abs > latest) latest = abs;
    }

    favorites.values.forEach(bumpAbs);
    watchlist.values.forEach(bumpAbs);
    return latest;
  }

  /// Deep value comparison used to skip redundant persistence/notifications
  /// when an incoming remote snapshot changes nothing after the LWW merge.
  bool equivalentTo(SyncSnapshot other) {
    if (favorites.length != other.favorites.length ||
        watchlist.length != other.watchlist.length ||
        settings.length != other.settings.length ||
        settingTimes.length != other.settingTimes.length ||
        progress.length != other.progress.length) {
      return false;
    }
    for (final entry in favorites.entries) {
      if (other.favorites[entry.key] != entry.value) return false;
    }
    for (final entry in watchlist.entries) {
      if (other.watchlist[entry.key] != entry.value) return false;
    }
    for (final entry in settings.entries) {
      if (other.settings[entry.key] != entry.value) return false;
    }
    for (final entry in settingTimes.entries) {
      if (other.settingTimes[entry.key] != entry.value) return false;
    }
    for (final entry in progress.entries) {
      final otherItem = other.progress[entry.key];
      if (otherItem == null || otherItem.length != entry.value.length) {
        return false;
      }
      for (final field in entry.value.entries) {
        if (!_valueEquals(field.value, otherItem[field.key])) return false;
      }
    }
    return true;
  }

  static bool _valueEquals(Object? a, Object? b) {
    if (a == b) return true;
    if (a is num && b is num) return a == b;
    if (a is List && b is List) {
      if (a.length != b.length) return false;
      for (var i = 0; i < a.length; i++) {
        if (!_valueEquals(a[i], b[i])) return false;
      }
      return true;
    }
    if (a is Map && b is Map) {
      if (a.length != b.length) return false;
      for (final entry in a.entries) {
        if (!b.containsKey(entry.key)) return false;
        if (!_valueEquals(entry.value, b[entry.key])) return false;
      }
      return true;
    }
    return false;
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
