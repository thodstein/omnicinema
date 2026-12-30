import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'iptv_models.dart';

/// Local IPTV preferences: favorite channel ids, recently watched ids and
/// EPG reminders.
class IptvPrefs {
  const IptvPrefs({
    this.favorites = const <String>{},
    this.recent = const <String>[],
    this.reminders = const <IptvReminder>[],
  });

  final Set<String> favorites;
  final List<String> recent;
  final List<IptvReminder> reminders;

  IptvPrefs copyWith({
    Set<String>? favorites,
    List<String>? recent,
    List<IptvReminder>? reminders,
  }) {
    return IptvPrefs(
      favorites: favorites ?? this.favorites,
      recent: recent ?? this.recent,
      reminders: reminders ?? this.reminders,
    );
  }
}

abstract class IptvPrefsStore {
  Future<IptvPrefs> load();
  Future<void> save(IptvPrefs prefs);
}

class SharedIptvPrefsStore implements IptvPrefsStore {
  SharedIptvPrefsStore({this.preferences});

  static const String favoritesKey = 'iptv.favorites';
  static const String recentKey = 'iptv.recent';
  static const String remindersKey = 'iptv.reminders';

  SharedPreferences? preferences;

  Future<SharedPreferences?> _prefs() async {
    try {
      return preferences ??= await SharedPreferences.getInstance();
    } catch (_) {
      return null;
    }
  }

  @override
  Future<IptvPrefs> load() async {
    final prefs = await _prefs();
    if (prefs == null) return const IptvPrefs();
    final reminders = <IptvReminder>[];
    for (final raw in prefs.getStringList(remindersKey) ?? const <String>[]) {
      try {
        final parsed = IptvReminder.tryFromJson(jsonDecode(raw));
        if (parsed != null) reminders.add(parsed);
      } catch (_) {
        // Skip corrupted reminder entries; the rest still loads.
      }
    }
    return IptvPrefs(
      favorites: (prefs.getStringList(favoritesKey) ?? const []).toSet(),
      recent: List<String>.from(prefs.getStringList(recentKey) ?? const []),
      reminders: reminders,
    );
  }

  @override
  Future<void> save(IptvPrefs prefs) async {
    final shared = await _prefs();
    if (shared == null) return;
    await shared.setStringList(favoritesKey, prefs.favorites.toList());
    await shared.setStringList(recentKey, prefs.recent);
    await shared.setStringList(remindersKey, [
      for (final reminder in prefs.reminders) jsonEncode(reminder.toJson()),
    ]);
  }
}

class MemoryIptvPrefsStore implements IptvPrefsStore {
  MemoryIptvPrefsStore({IptvPrefs initial = const IptvPrefs()})
    : value = initial;

  IptvPrefs value;

  @override
  Future<IptvPrefs> load() async => value;

  @override
  Future<void> save(IptvPrefs prefs) async {
    value = prefs;
  }
}
