import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Appearance preference: system / dark / light.
enum AppThemePreference { system, dark, light }

/// Persists and exposes the app theme mode. Defaults to dark ("домашний
/// кинотеатр"), and tolerates unavailable SharedPreferences (tests/web).
class ThemeController extends ChangeNotifier {
  ThemeController({
    this.preferences,
    AppThemePreference initial = AppThemePreference.dark,
  }) : _preference = initial;

  static const String storageKey = 'ui.theme_preference';

  SharedPreferences? preferences;
  AppThemePreference _preference;

  AppThemePreference get preference => _preference;

  ThemeMode get themeMode => switch (_preference) {
    AppThemePreference.system => ThemeMode.system,
    AppThemePreference.dark => ThemeMode.dark,
    AppThemePreference.light => ThemeMode.light,
  };

  String get label => switch (_preference) {
    AppThemePreference.system => 'Как в системе',
    AppThemePreference.dark => 'Тёмная',
    AppThemePreference.light => 'Светлая',
  };

  Future<void> init() async {
    final prefs = preferences;
    if (prefs == null) return;
    try {
      final raw = prefs.getString(storageKey);
      final parsed = AppThemePreference.values
          .where((e) => e.name == raw)
          .firstOrNull;
      if (parsed != null && parsed != _preference) {
        _preference = parsed;
        notifyListeners();
      }
    } catch (_) {
      // Keep the dark default when preferences are unavailable.
    }
  }

  Future<void> setPreference(AppThemePreference preference) async {
    if (_preference == preference) return;
    _preference = preference;
    notifyListeners();
    final prefs = preferences;
    if (prefs == null) return;
    try {
      await prefs.setString(storageKey, preference.name);
    } catch (_) {
      // In-memory change still applies for the current session.
    }
  }
}
