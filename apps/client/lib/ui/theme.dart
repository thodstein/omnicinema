import 'package:material_ui/material_ui.dart';

/// Visual tokens of the OmniCinema client.
///
/// Mood: "домашний кинотеатр" — dark-first, high poster contrast, calm violet
/// accent. All screens must use Theme colorScheme instead of ad-hoc colors.
class OmniTheme {
  OmniTheme._();

  static const Color seedColor = Color(0xFF7C5CFF);
  static const Color surfaceDark = Color(0xFF0E1016);
  static const Color scaffoldDark = Color(0xFF090B10);

  static ThemeData dark() {
    final scheme = ColorScheme.fromSeed(
      seedColor: seedColor,
      brightness: Brightness.dark,
    ).copyWith(surface: surfaceDark);
    return ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      scaffoldBackgroundColor: scaffoldDark,
      visualDensity: VisualDensity.adaptivePlatformDensity,
      focusColor: scheme.primary.withValues(alpha: 0.38),
      hoverColor: scheme.primary.withValues(alpha: 0.14),
      highlightColor: scheme.primary.withValues(alpha: 0.18),
      splashColor: scheme.primary.withValues(alpha: 0.20),
    );
  }

  static ThemeData light() {
    final scheme = ColorScheme.fromSeed(seedColor: seedColor);
    return ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      visualDensity: VisualDensity.adaptivePlatformDensity,
      focusColor: scheme.primary.withValues(alpha: 0.30),
      hoverColor: scheme.primary.withValues(alpha: 0.10),
    );
  }
}
