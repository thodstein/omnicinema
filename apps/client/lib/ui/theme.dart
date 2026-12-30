import 'package:material_ui/material_ui.dart';

import 'design_tokens.dart';

/// Semantic color tokens that Material's [ColorScheme] does not cover:
/// ambient background glows, glass fills, D-Pad focus rings, poster
/// placeholders, skeletons and badges.
///
/// Registered as a [ThemeExtension] by [OmniTheme.dark] / [OmniTheme.light]
/// and read through [OmniTheme.paletteOf]. Screens must use these tokens
/// instead of ad-hoc colors.
@immutable
class OmniPalette extends ThemeExtension<OmniPalette> {
  const OmniPalette({
    required this.ambientTop,
    required this.ambientBottom,
    required this.ambientPrimaryGlow,
    required this.ambientSecondaryGlow,
    required this.glassFill,
    required this.glassBorder,
    required this.glassHighlight,
    required this.focusRing,
    required this.focusGlow,
    required this.posterPlaceholderStart,
    required this.posterPlaceholderEnd,
    required this.posterPlaceholderGlyph,
    required this.posterBorder,
    required this.posterSheen,
    required this.badgeBackground,
    required this.badgeForeground,
    required this.badgeBorder,
    required this.panelShadow,
    required this.skeletonBase,
    required this.skeletonHighlight,
    required this.heroGradientStart,
    required this.heroGradientEnd,
    required this.ratingStar,
  });

  /// Top stop of the obsidian ambient background.
  final Color ambientTop;

  /// Bottom stop of the obsidian ambient background.
  final Color ambientBottom;

  /// Soft violet light pool (top-right of the ambient backdrop).
  final Color ambientPrimaryGlow;

  /// Soft blue/indigo light pool (bottom-left of the ambient backdrop).
  final Color ambientSecondaryGlow;

  /// Translucent glass fill for floating panels and hero bands.
  final Color glassFill;

  /// Hairline border of glass surfaces.
  final Color glassBorder;

  /// Inner highlight used on glass edges.
  final Color glassHighlight;

  /// D-Pad / keyboard focus ring (amber in the dark theatre, violet in light).
  final Color focusRing;

  /// Glow painted around a focused poster card.
  final Color focusGlow;

  /// Gradient start of poster placeholders.
  final Color posterPlaceholderStart;

  /// Gradient end of poster placeholders.
  final Color posterPlaceholderEnd;

  /// Tint of the initials / media icon inside poster placeholders.
  final Color posterPlaceholderGlyph;

  /// Hairline frame around posters.
  final Color posterBorder;

  /// Top sheen painted over posters.
  final Color posterSheen;

  /// Glass background of rating/age badges drawn over artwork.
  final Color badgeBackground;

  /// Foreground of rating/age badges drawn over artwork.
  final Color badgeForeground;

  /// Border of rating/age badges drawn over artwork.
  final Color badgeBorder;

  /// Shadow color used under elevated panels.
  final Color panelShadow;

  /// Base color of skeleton blocks.
  final Color skeletonBase;

  /// Highlight color of the skeleton shimmer sweep.
  final Color skeletonHighlight;

  /// Gradient start of catalog hero headers.
  final Color heroGradientStart;

  /// Gradient end of catalog hero headers.
  final Color heroGradientEnd;

  /// Color of the rating star (always warm against dark badges).
  final Color ratingStar;

  /// Palette of the dark "домашний кинотеатр" theme.
  static const OmniPalette dark = OmniPalette(
    ambientTop: Color(0xFF0E1024),
    ambientBottom: Color(0xFF05060B),
    ambientPrimaryGlow: Color(0x407C5CFF),
    ambientSecondaryGlow: Color(0x2E2F4BFF),
    glassFill: Color(0xB3121520),
    glassBorder: Color(0x1FFFFFFF),
    glassHighlight: Color(0x14FFFFFF),
    focusRing: Color(0xFFFFC17D),
    focusGlow: Color(0x8CFFB86B),
    posterPlaceholderStart: Color(0xFF2B2352),
    posterPlaceholderEnd: Color(0xFF141B2E),
    posterPlaceholderGlyph: Color(0xCCD9D4FF),
    posterBorder: Color(0x1FFFFFFF),
    posterSheen: Color(0x1AFFFFFF),
    badgeBackground: Color(0xB8000000),
    badgeForeground: Color(0xFFFFFFFF),
    badgeBorder: Color(0x26FFFFFF),
    panelShadow: Color(0x8C000000),
    skeletonBase: Color(0xFF1B2030),
    skeletonHighlight: Color(0xFF2C3348),
    heroGradientStart: Color(0xFF2B2069),
    heroGradientEnd: Color(0xFF11131D),
    ratingStar: Color(0xFFFFB86B),
  );

  /// Palette of the optional light theme.
  static const OmniPalette light = OmniPalette(
    ambientTop: Color(0xFFF8F7FE),
    ambientBottom: Color(0xFFEDEBF8),
    ambientPrimaryGlow: Color(0x295B43E0),
    ambientSecondaryGlow: Color(0x1F6C7BFF),
    glassFill: Color(0xCCFFFFFF),
    glassBorder: Color(0x14101420),
    glassHighlight: Color(0x99FFFFFF),
    focusRing: Color(0xFF5B43E0),
    focusGlow: Color(0x665B43E0),
    posterPlaceholderStart: Color(0xFFE0DAFF),
    posterPlaceholderEnd: Color(0xFFEEF1FF),
    posterPlaceholderGlyph: Color(0xCC4C36C8),
    posterBorder: Color(0x17000000),
    posterSheen: Color(0x33FFFFFF),
    badgeBackground: Color(0xB8000000),
    badgeForeground: Color(0xFFFFFFFF),
    badgeBorder: Color(0x33FFFFFF),
    panelShadow: Color(0x26000000),
    skeletonBase: Color(0xFFE6E4F2),
    skeletonHighlight: Color(0xFFF7F6FD),
    heroGradientStart: Color(0xFFE4DEFF),
    heroGradientEnd: Color(0xFFF9F8FD),
    ratingStar: Color(0xFFFFB86B),
  );

  @override
  OmniPalette copyWith({
    Color? ambientTop,
    Color? ambientBottom,
    Color? ambientPrimaryGlow,
    Color? ambientSecondaryGlow,
    Color? glassFill,
    Color? glassBorder,
    Color? glassHighlight,
    Color? focusRing,
    Color? focusGlow,
    Color? posterPlaceholderStart,
    Color? posterPlaceholderEnd,
    Color? posterPlaceholderGlyph,
    Color? posterBorder,
    Color? posterSheen,
    Color? badgeBackground,
    Color? badgeForeground,
    Color? badgeBorder,
    Color? panelShadow,
    Color? skeletonBase,
    Color? skeletonHighlight,
    Color? heroGradientStart,
    Color? heroGradientEnd,
    Color? ratingStar,
  }) {
    return OmniPalette(
      ambientTop: ambientTop ?? this.ambientTop,
      ambientBottom: ambientBottom ?? this.ambientBottom,
      ambientPrimaryGlow: ambientPrimaryGlow ?? this.ambientPrimaryGlow,
      ambientSecondaryGlow: ambientSecondaryGlow ?? this.ambientSecondaryGlow,
      glassFill: glassFill ?? this.glassFill,
      glassBorder: glassBorder ?? this.glassBorder,
      glassHighlight: glassHighlight ?? this.glassHighlight,
      focusRing: focusRing ?? this.focusRing,
      focusGlow: focusGlow ?? this.focusGlow,
      posterPlaceholderStart:
          posterPlaceholderStart ?? this.posterPlaceholderStart,
      posterPlaceholderEnd: posterPlaceholderEnd ?? this.posterPlaceholderEnd,
      posterPlaceholderGlyph:
          posterPlaceholderGlyph ?? this.posterPlaceholderGlyph,
      posterBorder: posterBorder ?? this.posterBorder,
      posterSheen: posterSheen ?? this.posterSheen,
      badgeBackground: badgeBackground ?? this.badgeBackground,
      badgeForeground: badgeForeground ?? this.badgeForeground,
      badgeBorder: badgeBorder ?? this.badgeBorder,
      panelShadow: panelShadow ?? this.panelShadow,
      skeletonBase: skeletonBase ?? this.skeletonBase,
      skeletonHighlight: skeletonHighlight ?? this.skeletonHighlight,
      heroGradientStart: heroGradientStart ?? this.heroGradientStart,
      heroGradientEnd: heroGradientEnd ?? this.heroGradientEnd,
      ratingStar: ratingStar ?? this.ratingStar,
    );
  }

  @override
  OmniPalette lerp(covariant OmniPalette? other, double t) {
    if (other == null) return this;
    return OmniPalette(
      ambientTop: Color.lerp(ambientTop, other.ambientTop, t)!,
      ambientBottom: Color.lerp(ambientBottom, other.ambientBottom, t)!,
      ambientPrimaryGlow: Color.lerp(
        ambientPrimaryGlow,
        other.ambientPrimaryGlow,
        t,
      )!,
      ambientSecondaryGlow: Color.lerp(
        ambientSecondaryGlow,
        other.ambientSecondaryGlow,
        t,
      )!,
      glassFill: Color.lerp(glassFill, other.glassFill, t)!,
      glassBorder: Color.lerp(glassBorder, other.glassBorder, t)!,
      glassHighlight: Color.lerp(glassHighlight, other.glassHighlight, t)!,
      focusRing: Color.lerp(focusRing, other.focusRing, t)!,
      focusGlow: Color.lerp(focusGlow, other.focusGlow, t)!,
      posterPlaceholderStart: Color.lerp(
        posterPlaceholderStart,
        other.posterPlaceholderStart,
        t,
      )!,
      posterPlaceholderEnd: Color.lerp(
        posterPlaceholderEnd,
        other.posterPlaceholderEnd,
        t,
      )!,
      posterPlaceholderGlyph: Color.lerp(
        posterPlaceholderGlyph,
        other.posterPlaceholderGlyph,
        t,
      )!,
      posterBorder: Color.lerp(posterBorder, other.posterBorder, t)!,
      posterSheen: Color.lerp(posterSheen, other.posterSheen, t)!,
      badgeBackground: Color.lerp(badgeBackground, other.badgeBackground, t)!,
      badgeForeground: Color.lerp(badgeForeground, other.badgeForeground, t)!,
      badgeBorder: Color.lerp(badgeBorder, other.badgeBorder, t)!,
      panelShadow: Color.lerp(panelShadow, other.panelShadow, t)!,
      skeletonBase: Color.lerp(skeletonBase, other.skeletonBase, t)!,
      skeletonHighlight: Color.lerp(
        skeletonHighlight,
        other.skeletonHighlight,
        t,
      )!,
      heroGradientStart: Color.lerp(
        heroGradientStart,
        other.heroGradientStart,
        t,
      )!,
      heroGradientEnd: Color.lerp(heroGradientEnd, other.heroGradientEnd, t)!,
      ratingStar: Color.lerp(ratingStar, other.ratingStar, t)!,
    );
  }
}

/// Visual tokens of the OmniCinema client.
///
/// Mood: "домашний кинотеатр" — dark-first obsidian background with a subtle
/// violet/indigo depth, high poster contrast, calm violet accent with a warm
/// amber secondary for ratings and a teal tertiary for status accents.
/// All screens must use `Theme.of(context)` / [OmniTheme.paletteOf] instead of
/// ad-hoc colors.
class OmniTheme {
  OmniTheme._();

  static const Color seedColor = Color(0xFF7C5CFF);
  static const Color surfaceDark = Color(0xFF10121B);
  static const Color scaffoldDark = Color(0xFF08090E);
  static const Color amber = Color(0xFFFFB86B);
  static const Color teal = Color(0xFF62E4D6);

  /// Brand violet (same as [seedColor]) and deep indigo used in gradients.
  static const Color violet = seedColor;
  static const Color indigo = Color(0xFF5B6BFF);

  /// Neutral ink of the light theme and its scaffold color.
  static const Color inkLight = Color(0xFF191A22);
  static const Color scaffoldLight = Color(0xFFF4F3FA);

  // Layout tokens shared by catalog/library/player widgets.
  static const double posterRadius = 14;
  static const double panelRadius = 20;
  static const double heroRadius = 26;
  static const double contentMaxWidth = 1440;
  static const double shelfGap = 14;

  // Extended layout tokens (mirrors of design_tokens.dart so existing imports
  // of theme.dart stay sufficient).
  static const double controlRadius = OmniRadii.control;
  static const double chipRadius = OmniRadii.chip;
  static const double badgeRadius = OmniRadii.badge;
  static const double sheetRadius = OmniRadii.sheet;
  static const double minTouchTarget = OmniSizes.minTouchTarget;
  static const double focusRingWidth = OmniSizes.focusRingWidth;
  static const double textButtonRadius = 12;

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
      error: const Color(0xFFFF8A8A),
      onError: const Color(0xFF3B0000),
      errorContainer: const Color(0xFF5A1A1A),
      onErrorContainer: const Color(0xFFFFDAD6),
      surface: surfaceDark,
      onSurface: const Color(0xFFF4F5FC),
      onSurfaceVariant: const Color(0xFFB4BAD0),
      surfaceContainerLowest: const Color(0xFF0A0C12),
      surfaceContainerLow: const Color(0xFF11131C),
      surfaceContainer: const Color(0xFF161925),
      surfaceContainerHigh: const Color(0xFF1D2231),
      surfaceContainerHighest: const Color(0xFF262D40),
      outline: const Color(0xFF4A5269),
      outlineVariant: const Color(0xFF2C3348),
      inverseSurface: const Color(0xFFE6E7F2),
      onInverseSurface: const Color(0xFF1B1D26),
      inversePrimary: const Color(0xFF5B43E0),
      shadow: Colors.black,
      scrim: Colors.black,
      surfaceTint: Colors.transparent,
    );
    return _build(scheme, palette: OmniPalette.dark, scaffold: scaffoldDark);
  }

  static ThemeData light() {
    final base = ColorScheme.fromSeed(
      seedColor: seedColor,
      brightness: Brightness.light,
    );
    final scheme = base.copyWith(
      primary: const Color(0xFF5B43E0),
      onPrimary: Colors.white,
      primaryContainer: const Color(0xFFE4DFFF),
      onPrimaryContainer: const Color(0xFF1B0F5C),
      secondary: const Color(0xFF9A5B12),
      onSecondary: Colors.white,
      secondaryContainer: const Color(0xFFFFE3C7),
      onSecondaryContainer: const Color(0xFF3A1F00),
      tertiary: const Color(0xFF0F6F66),
      onTertiary: Colors.white,
      tertiaryContainer: const Color(0xFFC7F5EF),
      onTertiaryContainer: const Color(0xFF00201C),
      error: const Color(0xFFBA1A1A),
      onError: Colors.white,
      errorContainer: const Color(0xFFFFDAD6),
      onErrorContainer: const Color(0xFF410002),
      surface: const Color(0xFFF9F8FD),
      onSurface: inkLight,
      onSurfaceVariant: const Color(0xFF52566A),
      surfaceContainerLowest: Colors.white,
      surfaceContainerLow: const Color(0xFFF3F2F9),
      surfaceContainer: const Color(0xFFECEBF4),
      surfaceContainerHigh: const Color(0xFFE5E3EF),
      surfaceContainerHighest: const Color(0xFFDDDAE9),
      outline: const Color(0xFF8A88A0),
      outlineVariant: const Color(0xFFD5D3E1),
      inverseSurface: const Color(0xFF2E303A),
      onInverseSurface: const Color(0xFFF2F1F8),
      inversePrimary: const Color(0xFF9D8CFF),
      shadow: Colors.black,
      scrim: Colors.black,
      surfaceTint: Colors.transparent,
    );
    return _build(scheme, palette: OmniPalette.light, scaffold: scaffoldLight);
  }

  /// Returns the semantic palette of the current theme.
  static OmniPalette paletteOf(BuildContext context) {
    final theme = Theme.of(context);
    return theme.extension<OmniPalette>() ??
        (theme.brightness == Brightness.dark
            ? OmniPalette.dark
            : OmniPalette.light);
  }

  /// Vertical ambient gradient of the obsidian background.
  static LinearGradient ambientGradient(OmniPalette palette) {
    return LinearGradient(
      begin: Alignment.topCenter,
      end: Alignment.bottomCenter,
      colors: <Color>[palette.ambientTop, palette.ambientBottom],
    );
  }

  /// Diagonal gradient of poster placeholders.
  static LinearGradient posterPlaceholderGradient(OmniPalette palette) {
    return LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[
        palette.posterPlaceholderStart,
        palette.posterPlaceholderEnd,
      ],
    );
  }

  /// Diagonal gradient of catalog hero headers.
  static LinearGradient heroGradient(OmniPalette palette) {
    return LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[palette.heroGradientStart, palette.heroGradientEnd],
    );
  }

  /// Brand accent gradient (violet → teal) for hairline indicators.
  static LinearGradient accentGradient(ColorScheme scheme) {
    return LinearGradient(
      begin: Alignment.centerLeft,
      end: Alignment.centerRight,
      colors: <Color>[scheme.primary, scheme.tertiary],
    );
  }

  /// Frosted glass panel decoration used by hero bands and floating cards.
  static BoxDecoration glassDecoration(
    BuildContext context, {
    double radius = OmniRadii.panel,
    Color? borderColor,
    Gradient? gradient,
  }) {
    final palette = paletteOf(context);
    return BoxDecoration(
      color: gradient == null ? palette.glassFill : null,
      gradient: gradient,
      borderRadius: BorderRadius.circular(radius),
      border: Border.all(color: borderColor ?? palette.glassBorder),
      boxShadow: <BoxShadow>[
        BoxShadow(
          color: palette.panelShadow,
          blurRadius: 24,
          offset: const Offset(0, 12),
          spreadRadius: -8,
        ),
      ],
    );
  }

  /// Glow painted around focused cards for D-Pad / keyboard navigation.
  static List<BoxShadow> focusGlow(
    OmniPalette palette, {
    double blurRadius = OmniSizes.focusGlowBlur,
  }) {
    return <BoxShadow>[
      BoxShadow(
        color: palette.focusGlow,
        blurRadius: blurRadius,
        spreadRadius: 1,
      ),
    ];
  }

  /// Vertical soft shadow under posters.
  static List<BoxShadow> posterShadow(OmniPalette palette) {
    return <BoxShadow>[
      BoxShadow(
        color: palette.panelShadow,
        blurRadius: 14,
        offset: const Offset(0, 6),
        spreadRadius: -4,
      ),
    ];
  }

  /// Resolves a visible focus ring for Material buttons: the border keeps the
  /// same width as [idle] so focusing never shifts layout, only recolors.
  static WidgetStateProperty<BorderSide> focusRingSide({
    required Color ring,
    required BorderSide idle,
    double focusedWidth = OmniSizes.focusRingWidth,
  }) {
    return WidgetStateProperty.resolveWith<BorderSide>((states) {
      if (states.contains(WidgetState.focused)) {
        return BorderSide(color: ring, width: focusedWidth);
      }
      return idle;
    });
  }

  static TextTheme _textTheme(TextTheme base, ColorScheme scheme) {
    const List<FontFeature> numeric = <FontFeature>[
      FontFeature.tabularFigures(),
    ];
    final text = base.apply(
      bodyColor: scheme.onSurface,
      displayColor: scheme.onSurface,
    );
    TextStyle? tune(
      TextStyle? style, {
      required double size,
      required double height,
      required FontWeight weight,
      double letterSpacing = 0,
      List<FontFeature>? features,
    }) {
      return style?.copyWith(
        fontSize: size,
        height: height,
        fontWeight: weight,
        letterSpacing: letterSpacing,
        fontFeatures: features,
      );
    }

    return text.copyWith(
      displayLarge: tune(
        text.displayLarge,
        size: 57,
        height: 1.12,
        weight: FontWeight.w800,
        letterSpacing: -1.0,
      ),
      displayMedium: tune(
        text.displayMedium,
        size: 45,
        height: 1.16,
        weight: FontWeight.w800,
        letterSpacing: -0.8,
      ),
      displaySmall: tune(
        text.displaySmall,
        size: 36,
        height: 1.2,
        weight: FontWeight.w800,
        letterSpacing: -0.5,
      ),
      headlineLarge: tune(
        text.headlineLarge,
        size: 32,
        height: 1.22,
        weight: FontWeight.w800,
        letterSpacing: -0.4,
      ),
      headlineMedium: tune(
        text.headlineMedium,
        size: 28,
        height: 1.25,
        weight: FontWeight.w800,
        letterSpacing: -0.5,
      ),
      headlineSmall: tune(
        text.headlineSmall,
        size: 24,
        height: 1.28,
        weight: FontWeight.w800,
        letterSpacing: -0.3,
      ),
      titleLarge: tune(
        text.titleLarge,
        size: 22,
        height: 1.28,
        weight: FontWeight.w700,
        letterSpacing: -0.2,
      ),
      titleMedium: tune(
        text.titleMedium,
        size: 16,
        height: 1.35,
        weight: FontWeight.w700,
        letterSpacing: -0.1,
      ),
      titleSmall: tune(
        text.titleSmall,
        size: 14,
        height: 1.35,
        weight: FontWeight.w700,
      ),
      bodyLarge: tune(
        text.bodyLarge,
        size: 16,
        height: 1.5,
        weight: FontWeight.w400,
      ),
      bodyMedium: tune(
        text.bodyMedium,
        size: 14,
        height: 1.45,
        weight: FontWeight.w400,
        letterSpacing: 0.05,
      ),
      bodySmall: tune(
        text.bodySmall,
        size: 12,
        height: 1.3,
        weight: FontWeight.w400,
        letterSpacing: 0.1,
      ),
      labelLarge: tune(
        text.labelLarge,
        size: 14,
        height: 1.3,
        weight: FontWeight.w700,
        letterSpacing: 0.1,
        features: numeric,
      ),
      labelMedium: tune(
        text.labelMedium,
        size: 12,
        height: 1.3,
        weight: FontWeight.w600,
        letterSpacing: 0.2,
        features: numeric,
      ),
      labelSmall: tune(
        text.labelSmall,
        size: 11,
        height: 1.25,
        weight: FontWeight.w600,
        letterSpacing: 0.3,
        features: numeric,
      ),
    );
  }

  static ThemeData _build(
    ColorScheme scheme, {
    required OmniPalette palette,
    required Color scaffold,
  }) {
    final base = ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      scaffoldBackgroundColor: scaffold,
      visualDensity: VisualDensity.adaptivePlatformDensity,
    );
    final text = _textTheme(base.textTheme, scheme);
    final ring = palette.focusRing;
    const transparentRing = BorderSide(color: Colors.transparent, width: 2);
    final controlShape = RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(OmniRadii.control),
    );
    final textButtonShape = RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(textButtonRadius),
    );

    WidgetStateProperty<Color?> overlay(Color color, List<double> alphas) {
      return WidgetStateProperty.resolveWith<Color?>((states) {
        if (states.contains(WidgetState.pressed)) {
          return color.withValues(alpha: alphas[2]);
        }
        if (states.contains(WidgetState.hovered)) {
          return color.withValues(alpha: alphas[1]);
        }
        if (states.contains(WidgetState.focused)) {
          return color.withValues(alpha: alphas[0]);
        }
        return null;
      });
    }

    return base.copyWith(
      extensions: <ThemeExtension<dynamic>>[palette],
      focusColor: palette.focusRing.withValues(alpha: 0.26),
      hoverColor: scheme.primary.withValues(alpha: 0.10),
      highlightColor: scheme.primary.withValues(alpha: 0.16),
      splashColor: scheme.primary.withValues(alpha: 0.18),
      textTheme: text,
      primaryTextTheme: text,
      appBarTheme: AppBarTheme(
        backgroundColor: scaffold,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        centerTitle: false,
        titleTextStyle: text.titleLarge?.copyWith(
          fontWeight: FontWeight.w800,
          letterSpacing: -0.2,
        ),
        iconTheme: IconThemeData(color: scheme.onSurface),
        actionsIconTheme: IconThemeData(color: scheme.onSurfaceVariant),
      ),
      cardTheme: CardThemeData(
        color: scheme.surfaceContainer,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        clipBehavior: Clip.antiAlias,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(panelRadius),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.8)),
        ),
      ),
      dividerTheme: DividerThemeData(
        color: scheme.outlineVariant.withValues(alpha: 0.7),
        space: 1,
        thickness: 1,
      ),
      listTileTheme: ListTileThemeData(
        shape: controlShape,
        iconColor: scheme.onSurfaceVariant,
        textColor: scheme.onSurface,
        selectedColor: scheme.primary,
        titleTextStyle: text.bodyLarge?.copyWith(fontWeight: FontWeight.w600),
        subtitleTextStyle: text.bodySmall?.copyWith(
          color: scheme.onSurfaceVariant,
        ),
      ),
      chipTheme: ChipThemeData(
        backgroundColor: scheme.surfaceContainerHigh,
        selectedColor: scheme.primaryContainer,
        secondarySelectedColor: scheme.secondaryContainer,
        disabledColor: scheme.surfaceContainerHigh.withValues(alpha: 0.5),
        checkmarkColor: scheme.onPrimaryContainer,
        deleteIconColor: scheme.onSurfaceVariant,
        side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.9)),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(chipRadius),
        ),
        labelStyle: text.labelMedium?.copyWith(
          fontWeight: FontWeight.w600,
          color: scheme.onSurface,
        ),
        secondaryLabelStyle: text.labelMedium?.copyWith(
          fontWeight: FontWeight.w700,
          color: scheme.onPrimaryContainer,
        ),
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        labelPadding: const EdgeInsets.symmetric(horizontal: 6),
        elevation: 0,
        pressElevation: 0,
        showCheckmark: false,
        surfaceTintColor: Colors.transparent,
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: scheme.surfaceContainerHigh,
        hintStyle: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
        labelStyle: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
        floatingLabelStyle: text.labelLarge?.copyWith(color: scheme.primary),
        prefixIconColor: scheme.onSurfaceVariant,
        suffixIconColor: scheme.onSurfaceVariant,
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: scheme.outlineVariant),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: scheme.outlineVariant),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: scheme.primary, width: 1.8),
        ),
        errorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: scheme.error, width: 1.4),
        ),
        focusedErrorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: scheme.error, width: 1.8),
        ),
        disabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(
            color: scheme.outlineVariant.withValues(alpha: 0.5),
          ),
        ),
        errorStyle: text.bodySmall?.copyWith(color: scheme.error),
        helperStyle: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant),
        contentPadding: const EdgeInsets.symmetric(
          horizontal: 14,
          vertical: 12,
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 20, vertical: 12),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(controlShape),
          textStyle: WidgetStatePropertyAll<TextStyle?>(text.labelLarge),
          elevation: const WidgetStatePropertyAll<double>(0),
          backgroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.12);
            }
            return scheme.primary;
          }),
          foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.42);
            }
            return scheme.onPrimary;
          }),
          overlayColor: overlay(scheme.onPrimary, <double>[0.16, 0.10, 0.22]),
          side: focusRingSide(ring: ring, idle: transparentRing),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 18, vertical: 12),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(controlShape),
          textStyle: WidgetStatePropertyAll<TextStyle?>(text.labelLarge),
          elevation: const WidgetStatePropertyAll<double>(0),
          foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.42);
            }
            return scheme.primary;
          }),
          overlayColor: overlay(scheme.primary, <double>[0.14, 0.08, 0.18]),
          side: focusRingSide(
            ring: ring,
            idle: BorderSide(color: scheme.outline, width: 1),
          ),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(textButtonShape),
          textStyle: WidgetStatePropertyAll<TextStyle?>(text.labelLarge),
          foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.42);
            }
            return scheme.primary;
          }),
          overlayColor: overlay(scheme.primary, <double>[0.14, 0.08, 0.18]),
          side: focusRingSide(ring: ring, idle: transparentRing),
        ),
      ),
      iconButtonTheme: IconButtonThemeData(
        style: IconButton.styleFrom(
          foregroundColor: scheme.onSurfaceVariant,
          disabledForegroundColor: scheme.onSurface.withValues(alpha: 0.34),
          hoverColor: scheme.primary.withValues(alpha: 0.10),
          focusColor: scheme.primary.withValues(alpha: 0.18),
          highlightColor: scheme.primary.withValues(alpha: 0.22),
          minimumSize: const Size(48, 48),
          shape: controlShape,
        ),
      ),
      segmentedButtonTheme: SegmentedButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(controlShape),
          textStyle: WidgetStatePropertyAll<TextStyle?>(text.labelLarge),
          foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.42);
            }
            if (states.contains(WidgetState.selected)) {
              return scheme.onPrimaryContainer;
            }
            return scheme.onSurface;
          }),
          backgroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.surfaceContainerHigh.withValues(alpha: 0.5);
            }
            if (states.contains(WidgetState.selected)) {
              return scheme.primaryContainer;
            }
            return scheme.surfaceContainerHigh;
          }),
          overlayColor: overlay(scheme.primary, <double>[0.14, 0.08, 0.18]),
          side: WidgetStateProperty.resolveWith<BorderSide>((states) {
            if (states.contains(WidgetState.focused)) {
              return BorderSide(color: ring, width: OmniSizes.focusRingWidth);
            }
            if (states.contains(WidgetState.selected)) {
              return BorderSide(color: scheme.primary.withValues(alpha: 0.65));
            }
            return BorderSide(color: scheme.outlineVariant);
          }),
        ),
      ),
      checkboxTheme: CheckboxThemeData(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(4)),
        side: BorderSide(color: scheme.outline, width: 1.6),
        fillColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.selected)
              ? scheme.primary
              : Colors.transparent,
        ),
        checkColor: WidgetStatePropertyAll<Color>(scheme.onPrimary),
      ),
      switchTheme: SwitchThemeData(
        thumbColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.selected)
              ? scheme.onPrimary
              : scheme.outline,
        ),
        trackColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.surfaceContainerHighest,
        ),
        trackOutlineColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.outlineVariant,
        ),
      ),
      radioTheme: RadioThemeData(
        fillColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.outline,
        ),
      ),
      textSelectionTheme: TextSelectionThemeData(
        cursorColor: scheme.primary,
        selectionColor: scheme.primary.withValues(alpha: 0.32),
        selectionHandleColor: scheme.primary,
      ),
      sliderTheme: SliderThemeData(
        trackHeight: 4,
        activeTrackColor: scheme.primary,
        inactiveTrackColor: scheme.surfaceContainerHighest,
        secondaryActiveTrackColor: scheme.secondary,
        thumbColor: scheme.primary,
        overlayColor: scheme.primary.withValues(alpha: 0.16),
        valueIndicatorColor: scheme.primary,
        valueIndicatorTextStyle: text.labelMedium?.copyWith(
          color: scheme.onPrimary,
        ),
        thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 8),
        overlayShape: const RoundSliderOverlayShape(overlayRadius: 20),
        disabledActiveTrackColor: scheme.onSurface.withValues(alpha: 0.28),
        disabledInactiveTrackColor: scheme.onSurface.withValues(alpha: 0.12),
        disabledThumbColor: scheme.onSurface.withValues(alpha: 0.34),
      ),
      progressIndicatorTheme: ProgressIndicatorThemeData(
        color: scheme.primary,
        linearTrackColor: scheme.surfaceContainerHighest,
        linearMinHeight: 4,
        borderRadius: const BorderRadius.all(Radius.circular(4)),
      ),
      tooltipTheme: TooltipThemeData(
        textStyle: text.labelMedium?.copyWith(color: scheme.onInverseSurface),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        margin: const EdgeInsets.all(8),
        waitDuration: const Duration(milliseconds: 450),
        showDuration: const Duration(seconds: 4),
        decoration: BoxDecoration(
          color: scheme.inverseSurface,
          borderRadius: BorderRadius.circular(OmniRadii.badge),
          border: Border.all(
            color: scheme.outlineVariant.withValues(alpha: 0.45),
          ),
          boxShadow: <BoxShadow>[
            BoxShadow(
              color: Colors.black.withValues(alpha: 0.35),
              blurRadius: 14,
              offset: const Offset(0, 4),
            ),
          ],
        ),
      ),
      scrollbarTheme: ScrollbarThemeData(
        thickness: WidgetStateProperty.resolveWith<double?>(
          (states) =>
              states.contains(WidgetState.hovered) ||
                  states.contains(WidgetState.dragged)
              ? 8
              : 6,
        ),
        radius: const Radius.circular(4),
        thumbColor: WidgetStateProperty.resolveWith<Color?>(
          (states) =>
              states.contains(WidgetState.hovered) ||
                  states.contains(WidgetState.dragged)
              ? scheme.primary.withValues(alpha: 0.75)
              : scheme.onSurfaceVariant.withValues(alpha: 0.42),
        ),
        trackColor: const WidgetStatePropertyAll<Color>(Colors.transparent),
        crossAxisMargin: 2,
        mainAxisMargin: 4,
      ),
      popupMenuTheme: PopupMenuThemeData(
        color: scheme.surfaceContainerHigh,
        surfaceTintColor: Colors.transparent,
        elevation: 10,
        shadowColor: Colors.black.withValues(alpha: 0.5),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.9)),
        ),
        textStyle: text.bodyMedium?.copyWith(color: scheme.onSurface),
        iconColor: scheme.onSurfaceVariant,
        menuPadding: const EdgeInsets.symmetric(vertical: 6),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: scheme.inverseSurface,
        contentTextStyle: text.bodyMedium?.copyWith(
          color: scheme.onInverseSurface,
        ),
        actionTextColor: scheme.inversePrimary,
        elevation: 6,
        shape: controlShape,
        insetPadding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: scheme.surfaceContainer,
        surfaceTintColor: Colors.transparent,
        elevation: 12,
        shadowColor: Colors.black.withValues(alpha: 0.45),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.sheet),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.8)),
        ),
        titleTextStyle: text.titleLarge?.copyWith(
          color: scheme.onSurface,
          fontWeight: FontWeight.w800,
          letterSpacing: -0.2,
        ),
        contentTextStyle: text.bodyMedium?.copyWith(
          color: scheme.onSurfaceVariant,
          height: 1.45,
        ),
        iconColor: scheme.secondary,
        insetPadding: const EdgeInsets.symmetric(horizontal: 20, vertical: 24),
        actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: scheme.surfaceContainerLow,
        modalBackgroundColor: scheme.surfaceContainerLow,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        modalElevation: 12,
        modalBarrierColor: Colors.black.withValues(alpha: 0.62),
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(
            top: Radius.circular(OmniRadii.sheet),
          ),
        ),
        dragHandleColor: scheme.onSurfaceVariant.withValues(alpha: 0.45),
        dragHandleSize: const Size(40, 4),
        clipBehavior: Clip.antiAlias,
      ),
      navigationBarTheme: NavigationBarThemeData(
        backgroundColor: scheme.surfaceContainerLow,
        indicatorColor: scheme.primaryContainer,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        height: 68,
        labelBehavior: NavigationDestinationLabelBehavior.alwaysShow,
        indicatorShape: controlShape,
        iconTheme: WidgetStateProperty.resolveWith<IconThemeData?>(
          (states) => IconThemeData(
            color: states.contains(WidgetState.selected)
                ? scheme.onPrimaryContainer
                : scheme.onSurfaceVariant,
            size: 24,
          ),
        ),
        labelTextStyle: WidgetStateProperty.resolveWith<TextStyle?>(
          (states) => text.labelMedium?.copyWith(
            color: states.contains(WidgetState.selected)
                ? scheme.onSurface
                : scheme.onSurfaceVariant,
            fontWeight: states.contains(WidgetState.selected)
                ? FontWeight.w700
                : FontWeight.w500,
          ),
        ),
        overlayColor: WidgetStateProperty.resolveWith<Color?>(
          (states) => states.contains(WidgetState.focused)
              ? scheme.primary.withValues(alpha: 0.18)
              : null,
        ),
      ),
      navigationRailTheme: NavigationRailThemeData(
        backgroundColor: scheme.surfaceContainerLow,
        elevation: 0,
        indicatorColor: scheme.primaryContainer,
        indicatorShape: controlShape,
        selectedIconTheme: IconThemeData(color: scheme.onPrimaryContainer),
        unselectedIconTheme: IconThemeData(color: scheme.onSurfaceVariant),
        selectedLabelTextStyle: text.labelLarge?.copyWith(
          color: scheme.onSurface,
          fontWeight: FontWeight.w700,
        ),
        unselectedLabelTextStyle: text.labelMedium?.copyWith(
          color: scheme.onSurfaceVariant,
        ),
      ),
    );
  }
}
