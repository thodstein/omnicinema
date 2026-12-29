import 'package:material_ui/material_ui.dart';

/// Visual tokens of the OmniCinema client.
///
/// Mood: "домашний кинотеатр" — dark-first obsidian background, high poster
/// contrast, calm violet accent with a warm amber secondary for metadata and
/// ratings. All screens must use Theme colorScheme instead of ad-hoc colors.
class OmniTheme {
  OmniTheme._();

  static const Color seedColor = Color(0xFF7C5CFF);
  static const Color surfaceDark = Color(0xFF10121A);
  static const Color scaffoldDark = Color(0xFF08090E);
  static const Color amber = Color(0xFFFFB86B);
  static const Color teal = Color(0xFF62E4D6);

  // Layout tokens shared by catalog/library/player widgets.
  static const double posterRadius = 14;
  static const double panelRadius = 20;
  static const double heroRadius = 26;
  static const double contentMaxWidth = 1440;
  static const double shelfGap = 14;

  static const List<Color> heroScrimColors = <Color>[
    Color(0x00000000),
    Color(0x9908090E),
    Color(0xF208090E),
  ];

  static const List<Color> posterScrimColors = <Color>[
    Color(0x00000000),
    Color(0xCC000000),
  ];

  static ThemeData dark() {
    final base = ColorScheme.fromSeed(
      seedColor: seedColor,
      brightness: Brightness.dark,
    );
    final scheme = base.copyWith(
      primary: const Color(0xFF9D8CFF),
      onPrimary: const Color(0xFF140A3D),
      primaryContainer: const Color(0xFF3B2D85),
      onPrimaryContainer: const Color(0xFFE8E2FF),
      secondary: amber,
      onSecondary: const Color(0xFF2B1700),
      secondaryContainer: const Color(0xFF4A3420),
      onSecondaryContainer: const Color(0xFFFFE2C4),
      tertiary: teal,
      onTertiary: const Color(0xFF00201C),
      tertiaryContainer: const Color(0xFF104B47),
      onTertiaryContainer: const Color(0xFFC7FFF8),
      surface: surfaceDark,
      onSurface: const Color(0xFFF1F0F7),
      onSurfaceVariant: const Color(0xFFA9ADBF),
      surfaceContainerLowest: const Color(0xFF0B0D13),
      surfaceContainerLow: const Color(0xFF12141D),
      surfaceContainer: const Color(0xFF171A25),
      surfaceContainerHigh: const Color(0xFF1E2230),
      surfaceContainerHighest: const Color(0xFF262B3B),
      outline: const Color(0xFF3D4357),
      outlineVariant: const Color(0xFF282D3D),
      error: const Color(0xFFFF8A8A),
      onError: const Color(0xFF3B0000),
      errorContainer: const Color(0xFF5A1A1A),
      onErrorContainer: const Color(0xFFFFDAD6),
    );
    return _build(scheme, scaffold: scaffoldDark);
  }

  static ThemeData light() {
    final base = ColorScheme.fromSeed(
      seedColor: seedColor,
      brightness: Brightness.light,
    );
    final scheme = base.copyWith(
      primary: const Color(0xFF5B43E0),
      onPrimary: Colors.white,
      secondary: const Color(0xFF9A5B12),
      onSecondary: Colors.white,
      tertiary: const Color(0xFF0F6F66),
      surface: const Color(0xFFF9F8FD),
      onSurface: const Color(0xFF191A22),
      onSurfaceVariant: const Color(0xFF5A5D70),
      surfaceContainerLowest: Colors.white,
      surfaceContainerLow: const Color(0xFFF3F2F9),
      surfaceContainer: const Color(0xFFECEBF4),
      surfaceContainerHigh: const Color(0xFFE5E3EF),
      surfaceContainerHighest: const Color(0xFFDDDAE9),
      outline: const Color(0xFFB5B3C4),
      outlineVariant: const Color(0xFFD5D3E1),
    );
    return _build(scheme, scaffold: const Color(0xFFF4F3FA));
  }

  static ThemeData _build(ColorScheme scheme, {required Color scaffold}) {
    final base = ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      scaffoldBackgroundColor: scaffold,
      visualDensity: VisualDensity.adaptivePlatformDensity,
    );
    final text = base.textTheme.apply(
      bodyColor: scheme.onSurface,
      displayColor: scheme.onSurface,
    );
    return base.copyWith(
      focusColor: scheme.primary.withValues(alpha: 0.38),
      hoverColor: scheme.primary.withValues(alpha: 0.12),
      highlightColor: scheme.primary.withValues(alpha: 0.16),
      splashColor: scheme.primary.withValues(alpha: 0.18),
      textTheme: text.copyWith(
        headlineMedium: text.headlineMedium?.copyWith(
          fontWeight: FontWeight.w800,
          letterSpacing: -0.6,
        ),
        headlineSmall: text.headlineSmall?.copyWith(
          fontWeight: FontWeight.w800,
          letterSpacing: -0.4,
        ),
        titleLarge: text.titleLarge?.copyWith(
          fontWeight: FontWeight.w700,
          letterSpacing: -0.2,
        ),
        titleMedium: text.titleMedium?.copyWith(fontWeight: FontWeight.w700),
        titleSmall: text.titleSmall?.copyWith(fontWeight: FontWeight.w700),
        labelLarge: text.labelLarge?.copyWith(fontWeight: FontWeight.w700),
      ),
      cardTheme: CardThemeData(
        color: scheme.surfaceContainer,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        clipBehavior: Clip.antiAlias,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(panelRadius),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.7)),
        ),
      ),
      appBarTheme: AppBarTheme(
        backgroundColor: scaffold,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        titleTextStyle: text.titleLarge?.copyWith(
          fontWeight: FontWeight.w800,
          letterSpacing: -0.2,
        ),
      ),
      chipTheme: base.chipTheme.copyWith(
        backgroundColor: scheme.surfaceContainerHigh,
        selectedColor: scheme.primaryContainer,
        secondarySelectedColor: scheme.secondaryContainer,
        side: BorderSide(color: scheme.outlineVariant),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
        labelStyle: text.labelMedium?.copyWith(fontWeight: FontWeight.w600),
        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: scheme.surfaceContainerHigh,
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: scheme.outlineVariant),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: scheme.outlineVariant),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: scheme.primary, width: 1.6),
        ),
        contentPadding: const EdgeInsets.symmetric(
          horizontal: 14,
          vertical: 12,
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          minimumSize: const Size(44, 44),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(14),
          ),
          textStyle: text.labelLarge,
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          minimumSize: const Size(44, 44),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(14),
          ),
          side: BorderSide(color: scheme.outline),
          textStyle: text.labelLarge,
        ),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: scheme.inverseSurface,
        contentTextStyle: TextStyle(color: scheme.onInverseSurface),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: scheme.surfaceContainer,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(panelRadius),
        ),
      ),
      navigationBarTheme: NavigationBarThemeData(
        backgroundColor: scheme.surfaceContainerLow,
        indicatorColor: scheme.primaryContainer,
        surfaceTintColor: Colors.transparent,
        height: 68,
        labelBehavior: NavigationDestinationLabelBehavior.alwaysShow,
      ),
      navigationRailTheme: NavigationRailThemeData(
        backgroundColor: scheme.surfaceContainerLow,
        indicatorColor: scheme.primaryContainer,
        selectedIconTheme: IconThemeData(color: scheme.onPrimaryContainer),
        selectedLabelTextStyle: text.labelLarge?.copyWith(
          color: scheme.onSurface,
        ),
      ),
      dividerTheme: DividerThemeData(
        color: scheme.outlineVariant.withValues(alpha: 0.6),
        space: 1,
      ),
      listTileTheme: ListTileThemeData(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
        iconColor: scheme.onSurfaceVariant,
      ),
    );
  }
}
