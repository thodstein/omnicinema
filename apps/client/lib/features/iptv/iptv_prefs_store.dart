import 'package:shared_preferences/shared_preferences.dart';

/// Local IPTV preferences: favorite channel ids and recently watched ids.
class IptvPrefs {
  const IptvPrefs({
    this.favorites = const <String>{},
    this.recent = const <String>[],
  });

  final Set<String> favorites;
  final List<String> recent;
}

abstract class IptvPrefsStore {
  Future<IptvPrefs> load();
  Future<void> save(IptvPrefs prefs);
}

class SharedIptvPrefsStore implements IptvPrefsStore {
  SharedIptvPrefsStore({this.preferences});

  static const String favoritesKey = 'iptv.favorites';
  static const String recentKey = 'iptv.recent';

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
    return IptvPrefs(
      favorites: (prefs.getStringList(favoritesKey) ?? const []).toSet(),
      recent: List<String>.from(prefs.getStringList(recentKey) ?? const []),
    );
  }

  @override
  Future<void> save(IptvPrefs prefs) async {
    final shared = await _prefs();
    if (shared == null) return;
    await shared.setStringList(favoritesKey, prefs.favorites.toList());
    await shared.setStringList(recentKey, prefs.recent);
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
