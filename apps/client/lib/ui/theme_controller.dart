import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'design_tokens.dart';

/// Appearance preference: system / dark / light.
enum AppThemePreference { system, dark, light }

/// Accent palette of the visual theme. The default [violet] keeps the classic
/// "домашний кинотеатр" look; every palette carries its own coordinated
/// primary/secondary/tertiary roles and ambient backdrop in both dark and
/// light modes.
enum OmniAccentPalette { violet, amber, emerald, crimson, ocean }

/// Human-readable Russian labels and preview colors of [OmniAccentPalette].
///
/// The settings screen uses [label] for the selector and [seedColor] /
/// [previewGradient] for the palette swatches.
extension OmniAccentPaletteX on OmniAccentPalette {
  /// Russian name shown in the appearance settings.
  String get label => switch (this) {
    OmniAccentPalette.violet => 'Фиолетовый',
    OmniAccentPalette.amber => 'Янтарный',
    OmniAccentPalette.emerald => 'Изумрудный',
    OmniAccentPalette.crimson => 'Рубиновый',
    OmniAccentPalette.ocean => 'Океан',
  };

  /// Brand seed color used by [ColorScheme.fromSeed].
  Color get seedColor => switch (this) {
    OmniAccentPalette.violet => OmniAccentSeeds.violet,
    OmniAccentPalette.amber => OmniAccentSeeds.amber,
    OmniAccentPalette.emerald => OmniAccentSeeds.emerald,
    OmniAccentPalette.crimson => OmniAccentSeeds.crimson,
    OmniAccentPalette.ocean => OmniAccentSeeds.ocean,
  };

  /// Primary color tuned for dark surfaces (also used in palette swatches).
  Color get darkPrimary => switch (this) {
    OmniAccentPalette.violet => const Color(0xFF9D8CFF),
    OmniAccentPalette.amber => const Color(0xFFFFC857),
    OmniAccentPalette.emerald => const Color(0xFF6EE7B7),
    OmniAccentPalette.crimson => const Color(0xFFFF8FA3),
    OmniAccentPalette.ocean => const Color(0xFF7CC7FF),
  };

  /// Primary color tuned for light surfaces (WCAG AA on light containers).
  Color get lightPrimary => switch (this) {
    OmniAccentPalette.violet => const Color(0xFF5B43E0),
    OmniAccentPalette.amber => const Color(0xFF7A4E00),
    OmniAccentPalette.emerald => const Color(0xFF006B4F),
    OmniAccentPalette.crimson => const Color(0xFF9B1740),
    OmniAccentPalette.ocean => const Color(0xFF0B5FA5),
  };

  /// Two-stop preview gradient `[primary, tertiary]` for settings swatches.
  List<Color> get previewGradient => switch (this) {
    OmniAccentPalette.violet => const <Color>[
      Color(0xFF9D8CFF),
      Color(0xFF62E4D6),
    ],
    OmniAccentPalette.amber => const <Color>[
      Color(0xFFFFC857),
      Color(0xFF62E4D6),
    ],
    OmniAccentPalette.emerald => const <Color>[
      Color(0xFF6EE7B7),
      Color(0xFF7DD3FC),
    ],
    OmniAccentPalette.crimson => const <Color>[
      Color(0xFFFF8FA3),
      Color(0xFFFFD08A),
    ],
    OmniAccentPalette.ocean => const <Color>[
      Color(0xFF7CC7FF),
      Color(0xFF62E4D6),
    ],
  };
}

/// Persists and exposes the app theme mode and accent palette. Defaults to
/// dark ("домашний кинотеатр") + violet, and tolerates unavailable
/// SharedPreferences (tests/web).
class ThemeController extends ChangeNotifier {
  ThemeController({
    this.preferences,
    AppThemePreference initial = AppThemePreference.dark,
    OmniAccentPalette initialAccent = OmniAccentPalette.violet,
  }) : _preference = initial,
       _accent = initialAccent;

  static const String storageKey = 'ui.theme_preference';
  static const String accentStorageKey = 'ui.accent_palette';

  SharedPreferences? preferences;
  AppThemePreference _preference;
  OmniAccentPalette _accent;

  AppThemePreference get preference => _preference;

  /// Active accent palette (violet by default).
  OmniAccentPalette get accent => _accent;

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
    var changed = false;
    try {
      final raw = prefs.getString(storageKey);
      final parsed = AppThemePreference.values
          .where((e) => e.name == raw)
          .firstOrNull;
      if (parsed != null && parsed != _preference) {
        _preference = parsed;
        changed = true;
      }
    } catch (_) {
      // Keep the current preference when the stored value is unreadable.
    }
    try {
      final rawAccent = prefs.getString(accentStorageKey);
      final parsedAccent = OmniAccentPalette.values
          .where((e) => e.name == rawAccent)
          .firstOrNull;
      // Unknown or missing values fall back to the violet default.
      if (parsedAccent != null && parsedAccent != _accent) {
        _accent = parsedAccent;
        changed = true;
      }
    } catch (_) {
      // Keep the current accent when the stored value is unreadable.
    }
    if (changed) notifyListeners();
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

  /// Switches the accent palette, persists `ui.accent_palette` and notifies
  /// listeners so the MaterialApp rebuilds with the new [OmniTheme].
  Future<void> setAccent(OmniAccentPalette accent) async {
    if (_accent == accent) return;
    _accent = accent;
    notifyListeners();
    final prefs = preferences;
    if (prefs == null) return;
    try {
      await prefs.setString(accentStorageKey, accent.name);
    } catch (_) {
      // In-memory change still applies for the current session.
    }
  }
}
