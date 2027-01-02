import 'package:material_ui/material_ui.dart';

import '../core/app_config.dart';
import 'design_tokens.dart';
import 'theme_controller.dart';

export 'theme_controller.dart' show OmniAccentPalette, OmniAccentPaletteX;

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
    this.accent = OmniAccentPalette.violet,
    this.ambientTertiaryGlow = const Color(0x00000000),
    this.surfaceTint = const Color(0x00000000),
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

  /// Accent palette that produced this token set.
  final OmniAccentPalette accent;

  /// Soft third light pool (bottom-right) of the ambient backdrop.
  final Color ambientTertiaryGlow;

  /// Translucent accent wash used for dividers, borders and glass halos.
  final Color surfaceTint;

  /// Palette of the dark "OmniCinema Aurora" theme (violet accent).
  static const OmniPalette dark = OmniPalette(
    ambientTop: Color(0xFF0B0D1E),
    ambientBottom: Color(0xFF04050A),
    ambientPrimaryGlow: Color(0x4DA48BFF),
    ambientSecondaryGlow: Color(0x332F4BFF),
    glassFill: Color(0xB80E1120),
    glassBorder: Color(0x24FFFFFF),
    glassHighlight: Color(0x1AFFFFFF),
    focusRing: Color(0xFFFFD27A),
    focusGlow: Color(0x8CFFC46B),
    posterPlaceholderStart: Color(0xFF2A2360),
    posterPlaceholderEnd: Color(0xFF111524),
    posterPlaceholderGlyph: Color(0xCCE2DCFF),
    posterBorder: Color(0x24FFFFFF),
    posterSheen: Color(0x1FFFFFFF),
    badgeBackground: Color(0xB8000000),
    badgeForeground: Color(0xFFFFFFFF),
    badgeBorder: Color(0x2EFFFFFF),
    panelShadow: Color(0x8C000000),
    skeletonBase: Color(0xFF151A2A),
    skeletonHighlight: Color(0xFF242C45),
    heroGradientStart: Color(0xFF1B1550),
    heroGradientEnd: Color(0xFF0B0D16),
    ratingStar: Color(0xFFFFC46B),
    accent: OmniAccentPalette.violet,
    ambientTertiaryGlow: Color(0x2A4FE3D0),
    surfaceTint: Color(0x1FA48BFF),
  );

  /// Palette of the optional light theme (violet accent).
  static const OmniPalette light = OmniPalette(
    ambientTop: Color(0xFFF8F7FE),
    ambientBottom: Color(0xFFEDEBF8),
    ambientPrimaryGlow: Color(0x295B43E0),
    ambientSecondaryGlow: Color(0x1F6C7BFF),
    glassFill: Color(0xCCFBFAFF),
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
    heroGradientEnd: Color(0xFFFBFAFF),
    ratingStar: Color(0xFFFFB86B),
    accent: OmniAccentPalette.violet,
    ambientTertiaryGlow: Color(0x1462E4D6),
    surfaceTint: Color(0x0F5B43E0),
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
    OmniAccentPalette? accent,
    Color? ambientTertiaryGlow,
    Color? surfaceTint,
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
      accent: accent ?? this.accent,
      ambientTertiaryGlow: ambientTertiaryGlow ?? this.ambientTertiaryGlow,
      surfaceTint: surfaceTint ?? this.surfaceTint,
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
      accent: t < 0.5 ? accent : other.accent,
      ambientTertiaryGlow: Color.lerp(
        ambientTertiaryGlow,
        other.ambientTertiaryGlow,
        t,
      )!,
      surfaceTint: Color.lerp(surfaceTint, other.surfaceTint, t)!,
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
  static const Color surfaceDark = Color(0xFF0C0E18);
  static const Color scaffoldDark = Color(0xFF05060B);
  static const Color amber = Color(0xFFFFC46B);
  static const Color teal = Color(0xFF4FE3D0);

  /// Brand violet (same as [seedColor]) and deep indigo used in gradients.
  static const Color violet = seedColor;
  static const Color indigo = Color(0xFF5B6BFF);

  /// Neutral ink of the light theme and its scaffold/surface colors.
  static const Color inkLight = Color(0xFF191A22);
  static const Color scaffoldLight = Color(0xFFF5F4FB);
  static const Color surfaceLight = Color(0xFFFBFAFF);

  // Layout tokens shared by catalog/library/player widgets.
  static const double posterRadius = 16;
  static const double panelRadius = 24;
  static const double heroRadius = 30;
  static const double contentMaxWidth = 1560;
  static const double shelfGap = 16;

  // Extended layout tokens (mirrors of design_tokens.dart so existing imports
  // of theme.dart stay sufficient).
  static const double controlRadius = OmniRadii.control;
  static const double chipRadius = OmniRadii.chip;
  static const double badgeRadius = OmniRadii.badge;
  static const double sheetRadius = OmniRadii.sheet;
  static const double minTouchTarget = OmniSizes.minTouchTarget;
  static const double focusRingWidth = OmniSizes.focusRingWidth;
  static const double textButtonRadius = OmniRadii.pill;

  static const List<Color> heroScrimColors = <Color>[
    Color(0x00000000),
    Color(0x9905060B),
    Color(0xF205060B),
  ];

  static const List<Color> posterScrimColors = <Color>[
    Color(0x00000000),
    Color(0xB3000000),
    Color(0xE6000000),
  ];

  // Accent token sets. `OmniPalette.dark` / `OmniPalette.light` stay the
  // violet defaults (kept identical to the original tokens); every other
  // palette derives from them so neutrals and contrast stay consistent.
  static final OmniPalette _amberDark = OmniPalette.dark.copyWith(
    accent: OmniAccentPalette.amber,
    ambientTop: const Color(0xFF16110A),
    ambientBottom: const Color(0xFF060503),
    ambientPrimaryGlow: const Color(0x4DFFC857),
    ambientSecondaryGlow: const Color(0x332F4BFF),
    ambientTertiaryGlow: const Color(0x2A4FE3D0),
    surfaceTint: const Color(0x1FFFC857),
    glassFill: const Color(0xB816130D),
    focusRing: const Color(0xFFFFD98A),
    focusGlow: const Color(0x8CFFD98A),
    posterPlaceholderStart: const Color(0xFF3A2A0E),
    posterPlaceholderEnd: const Color(0xFF17130C),
    posterPlaceholderGlyph: const Color(0xCCFFE3B0),
    skeletonBase: const Color(0xFF211E16),
    skeletonHighlight: const Color(0xFF343021),
    heroGradientStart: const Color(0xFF3A2806),
    heroGradientEnd: const Color(0xFF100D07),
  );

  static final OmniPalette _emeraldDark = OmniPalette.dark.copyWith(
    accent: OmniAccentPalette.emerald,
    ambientTop: const Color(0xFF08201A),
    ambientBottom: const Color(0xFF030806),
    ambientPrimaryGlow: const Color(0x4D6EE7B7),
    ambientSecondaryGlow: const Color(0x33FFC978),
    ambientTertiaryGlow: const Color(0x267DD3FC),
    surfaceTint: const Color(0x1F6EE7B7),
    glassFill: const Color(0xB80C1714),
    focusRing: const Color(0xFF8FF0C7),
    focusGlow: const Color(0x8C8FF0C7),
    posterPlaceholderStart: const Color(0xFF123A2E),
    posterPlaceholderEnd: const Color(0xFF0C1A17),
    posterPlaceholderGlyph: const Color(0xCCB8FFE0),
    skeletonBase: const Color(0xFF152420),
    skeletonHighlight: const Color(0xFF243A34),
    heroGradientStart: const Color(0xFF0D3328),
    heroGradientEnd: const Color(0xFF0B1210),
  );

  static final OmniPalette _crimsonDark = OmniPalette.dark.copyWith(
    accent: OmniAccentPalette.crimson,
    ambientTop: const Color(0xFF1E0711),
    ambientBottom: const Color(0xFF090306),
    ambientPrimaryGlow: const Color(0x4DFF8FA3),
    ambientSecondaryGlow: const Color(0x33FFC46B),
    ambientTertiaryGlow: const Color(0x2AFFD08A),
    surfaceTint: const Color(0x1FFF8FA3),
    glassFill: const Color(0xB8171015),
    focusRing: const Color(0xFFFF9FB5),
    focusGlow: const Color(0x8CFF9FB5),
    posterPlaceholderStart: const Color(0xFF3E1726),
    posterPlaceholderEnd: const Color(0xFF1A1117),
    posterPlaceholderGlyph: const Color(0xCCFFD0DA),
    skeletonBase: const Color(0xFF241A20),
    skeletonHighlight: const Color(0xFF392A34),
    heroGradientStart: const Color(0xFF3E0C1E),
    heroGradientEnd: const Color(0xFF120B10),
  );

  static final OmniPalette _oceanDark = OmniPalette.dark.copyWith(
    accent: OmniAccentPalette.ocean,
    ambientTop: const Color(0xFF06172B),
    ambientBottom: const Color(0xFF03070C),
    ambientPrimaryGlow: const Color(0x4D7CC7FF),
    ambientSecondaryGlow: const Color(0x339DA8FF),
    ambientTertiaryGlow: const Color(0x2A4FE3D0),
    surfaceTint: const Color(0x1F7CC7FF),
    glassFill: const Color(0xB80C131C),
    focusRing: const Color(0xFF8CD4FF),
    focusGlow: const Color(0x8C8CD4FF),
    posterPlaceholderStart: const Color(0xFF12304E),
    posterPlaceholderEnd: const Color(0xFF0D1824),
    posterPlaceholderGlyph: const Color(0xCCCFEAFF),
    skeletonBase: const Color(0xFF152130),
    skeletonHighlight: const Color(0xFF24384D),
    heroGradientStart: const Color(0xFF0B2540),
    heroGradientEnd: const Color(0xFF0B1118),
  );

  static final OmniPalette _amberLight = OmniPalette.light.copyWith(
    accent: OmniAccentPalette.amber,
    ambientTop: const Color(0xFFFDF9F0),
    ambientBottom: const Color(0xFFF4EEE1),
    ambientPrimaryGlow: const Color(0x29F0A830),
    ambientSecondaryGlow: const Color(0x1F27549C),
    ambientTertiaryGlow: const Color(0x140D6A60),
    surfaceTint: const Color(0x147A4E00),
    glassFill: const Color(0xCCFFFDF8),
    focusRing: const Color(0xFF7A4E00),
    focusGlow: const Color(0x667A4E00),
    posterPlaceholderStart: const Color(0xFFFFE4B0),
    posterPlaceholderEnd: const Color(0xFFFFF4E0),
    posterPlaceholderGlyph: const Color(0xCC7A4E00),
    skeletonBase: const Color(0xFFF0EBE0),
    skeletonHighlight: const Color(0xFFFCF9F1),
    heroGradientStart: const Color(0xFFFFE9B8),
    heroGradientEnd: const Color(0xFFFFFDF8),
  );

  static final OmniPalette _emeraldLight = OmniPalette.light.copyWith(
    accent: OmniAccentPalette.emerald,
    ambientTop: const Color(0xFFF4FCF8),
    ambientBottom: const Color(0xFFE6F4EE),
    ambientPrimaryGlow: const Color(0x2900A878),
    ambientSecondaryGlow: const Color(0x1FCC8A2B),
    ambientTertiaryGlow: const Color(0x141C5F8F),
    surfaceTint: const Color(0x14006B4F),
    glassFill: const Color(0xCCFBFFFD),
    focusRing: const Color(0xFF006B4F),
    focusGlow: const Color(0x66006B4F),
    posterPlaceholderStart: const Color(0xFFC8F5E2),
    posterPlaceholderEnd: const Color(0xFFEDFBF5),
    posterPlaceholderGlyph: const Color(0xCC006B4F),
    skeletonBase: const Color(0xFFE0EFEA),
    skeletonHighlight: const Color(0xFFF6FCF9),
    heroGradientStart: const Color(0xFFCCF3E1),
    heroGradientEnd: const Color(0xFFF7FDF9),
  );

  static final OmniPalette _crimsonLight = OmniPalette.light.copyWith(
    accent: OmniAccentPalette.crimson,
    ambientTop: const Color(0xFFFDF5F7),
    ambientBottom: const Color(0xFFF5E8EC),
    ambientPrimaryGlow: const Color(0x29D6386B),
    ambientSecondaryGlow: const Color(0x1FE09A3A),
    ambientTertiaryGlow: const Color(0x14B98A2E),
    surfaceTint: const Color(0x149B1740),
    glassFill: const Color(0xCCFFFAFB),
    focusRing: const Color(0xFF9B1740),
    focusGlow: const Color(0x669B1740),
    posterPlaceholderStart: const Color(0xFFFFD6DF),
    posterPlaceholderEnd: const Color(0xFFFFF0F3),
    posterPlaceholderGlyph: const Color(0xCC9B1740),
    skeletonBase: const Color(0xFFF1E4E9),
    skeletonHighlight: const Color(0xFFFDF7F9),
    heroGradientStart: const Color(0xFFFFDCE5),
    heroGradientEnd: const Color(0xFFFFF9FA),
  );

  static final OmniPalette _oceanLight = OmniPalette.light.copyWith(
    accent: OmniAccentPalette.ocean,
    ambientTop: const Color(0xFFF4F9FE),
    ambientBottom: const Color(0xFFE7EFF9),
    ambientPrimaryGlow: const Color(0x290B7CD4),
    ambientSecondaryGlow: const Color(0x1F4348B5),
    ambientTertiaryGlow: const Color(0x140D6A60),
    surfaceTint: const Color(0x140B5FA5),
    glassFill: const Color(0xCCF9FCFF),
    focusRing: const Color(0xFF0B5FA5),
    focusGlow: const Color(0x660B5FA5),
    posterPlaceholderStart: const Color(0xFFCFE6FF),
    posterPlaceholderEnd: const Color(0xFFEEF6FF),
    posterPlaceholderGlyph: const Color(0xCC0B5FA5),
    skeletonBase: const Color(0xFFE2EAF4),
    skeletonHighlight: const Color(0xFFF6FAFF),
    heroGradientStart: const Color(0xFFD3E7FF),
    heroGradientEnd: const Color(0xFFF8FCFF),
  );

  /// Dark theme ("домашний кинотеатр") with the selected [accent] palette.
  /// Defaults to violet, which is identical to the original token set.
  static ThemeData dark({OmniAccentPalette accent = OmniAccentPalette.violet}) {
    return _build(
      _darkScheme(accent),
      palette: paletteFor(accent, brightness: Brightness.dark),
      scaffold: scaffoldDark,
    );
  }

  /// Optional light theme with the selected [accent] palette.
  static ThemeData light({
    OmniAccentPalette accent = OmniAccentPalette.violet,
  }) {
    return _build(
      _lightScheme(accent),
      palette: paletteFor(accent, brightness: Brightness.light),
      scaffold: scaffoldLight,
    );
  }

  /// Semantic palette tokens for [accent] in the given [brightness].
  static OmniPalette paletteFor(
    OmniAccentPalette accent, {
    required Brightness brightness,
  }) {
    if (brightness == Brightness.dark) {
      return switch (accent) {
        OmniAccentPalette.violet => OmniPalette.dark,
        OmniAccentPalette.amber => _amberDark,
        OmniAccentPalette.emerald => _emeraldDark,
        OmniAccentPalette.crimson => _crimsonDark,
        OmniAccentPalette.ocean => _oceanDark,
      };
    }
    return switch (accent) {
      OmniAccentPalette.violet => OmniPalette.light,
      OmniAccentPalette.amber => _amberLight,
      OmniAccentPalette.emerald => _emeraldLight,
      OmniAccentPalette.crimson => _crimsonLight,
      OmniAccentPalette.ocean => _oceanLight,
    };
  }

  static ColorScheme _darkScheme(OmniAccentPalette accent) {
    final spec =
        _darkAccentColors[accent] ??
        _darkAccentColors[OmniAccentPalette.violet]!;
    final base = ColorScheme.fromSeed(
      seedColor: accent.seedColor,
      brightness: Brightness.dark,
    );
    return base.copyWith(
      primary: spec.primary,
      onPrimary: spec.onPrimary,
      primaryContainer: spec.primaryContainer,
      onPrimaryContainer: spec.onPrimaryContainer,
      secondary: spec.secondary,
      onSecondary: spec.onSecondary,
      secondaryContainer: spec.secondaryContainer,
      onSecondaryContainer: spec.onSecondaryContainer,
      tertiary: spec.tertiary,
      onTertiary: spec.onTertiary,
      tertiaryContainer: spec.tertiaryContainer,
      onTertiaryContainer: spec.onTertiaryContainer,
      error: const Color(0xFFFF8A8A),
      onError: const Color(0xFF3B0000),
      errorContainer: const Color(0xFF5A1A1A),
      onErrorContainer: const Color(0xFFFFDAD6),
      surface: surfaceDark,
      onSurface: const Color(0xFFF5F6FC),
      onSurfaceVariant: const Color(0xFFBDC3D9),
      surfaceContainerLowest: const Color(0xFF0A0C15),
      surfaceContainerLow: const Color(0xFF10131F),
      surfaceContainer: const Color(0xFF161A29),
      surfaceContainerHigh: const Color(0xFF1E2336),
      surfaceContainerHighest: const Color(0xFF272E46),
      outline: const Color(0xFF4D5670),
      outlineVariant: const Color(0xFF2A3249),
      inverseSurface: const Color(0xFFE6E7F2),
      onInverseSurface: const Color(0xFF1B1D26),
      inversePrimary: spec.inversePrimary,
      shadow: Colors.black,
      scrim: Colors.black,
      surfaceTint: Colors.transparent,
    );
  }

  static ColorScheme _lightScheme(OmniAccentPalette accent) {
    final spec =
        _lightAccentColors[accent] ??
        _lightAccentColors[OmniAccentPalette.violet]!;
    final base = ColorScheme.fromSeed(
      seedColor: accent.seedColor,
      brightness: Brightness.light,
    );
    return base.copyWith(
      primary: spec.primary,
      onPrimary: spec.onPrimary,
      primaryContainer: spec.primaryContainer,
      onPrimaryContainer: spec.onPrimaryContainer,
      secondary: spec.secondary,
      onSecondary: spec.onSecondary,
      secondaryContainer: spec.secondaryContainer,
      onSecondaryContainer: spec.onSecondaryContainer,
      tertiary: spec.tertiary,
      onTertiary: spec.onTertiary,
      tertiaryContainer: spec.tertiaryContainer,
      onTertiaryContainer: spec.onTertiaryContainer,
      error: const Color(0xFFBA1A1A),
      onError: Colors.white,
      errorContainer: const Color(0xFFFFDAD6),
      onErrorContainer: const Color(0xFF410002),
      surface: surfaceLight,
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
      inversePrimary: spec.inversePrimary,
      shadow: Colors.black,
      scrim: Colors.black,
      surfaceTint: Colors.transparent,
    );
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

  /// Brand accent gradient (primary → tertiary) for hairline indicators.
  static LinearGradient accentGradient(ColorScheme scheme) {
    return LinearGradient(
      begin: Alignment.centerLeft,
      end: Alignment.centerRight,
      colors: <Color>[scheme.primary, scheme.tertiary],
    );
  }

  /// Diagonal fill of primary actions: a light sheen of the primary color.
  ///
  /// Dark themes lighten the pastel primary (dark onPrimary stays readable),
  /// light themes deepen the saturated primary (white onPrimary stays readable).
  static LinearGradient buttonGradient(ColorScheme scheme) {
    final sheen = scheme.brightness == Brightness.dark
        ? Color.lerp(scheme.primary, Colors.white, 0.18)!
        : Color.lerp(scheme.primary, Colors.black, 0.16)!;
    return LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[scheme.primary, sheen],
    );
  }

  /// Diagonal accent wash painted over the ambient backdrop for extra depth.
  static LinearGradient surfaceTintGradient(OmniPalette palette) {
    return LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[
        palette.surfaceTint,
        palette.surfaceTint.withValues(alpha: 0),
      ],
      stops: const <double>[0.0, 0.9],
    );
  }

  /// Frosted glass panel decoration used by hero bands and floating cards.
  /// Whether the economy render profile is active: the TV build skips the
  /// expensive decoration (blurred shadows, glass sheens, ambient beams) that
  /// stalls weak TV GPUs. `lowPower` exists for tests — the build variant is
  /// compile-time.
  static bool lowPower({bool? lowPower}) => lowPower ?? AppConfig.isTvVariant;

  static BoxDecoration glassDecoration(
    BuildContext context, {
    double radius = OmniRadii.panel,
    Color? borderColor,
    Gradient? gradient,
    bool? lowPower,
  }) {
    final palette = paletteOf(context);
    final economy = OmniTheme.lowPower(lowPower: lowPower);
    return BoxDecoration(
      color: gradient == null ? palette.glassFill : null,
      gradient: gradient,
      borderRadius: BorderRadius.circular(radius),
      border: Border.all(color: borderColor ?? palette.glassBorder),
      boxShadow: economy
          ? const <BoxShadow>[]
          : <BoxShadow>[
              BoxShadow(
                color: palette.panelShadow,
                blurRadius: 24,
                offset: const Offset(0, 12),
                spreadRadius: -8,
              ),
              if (palette.surfaceTint.a > 0)
                BoxShadow(
                  color: palette.surfaceTint,
                  blurRadius: 32,
                  offset: const Offset(0, 10),
                  spreadRadius: -14,
                ),
            ],
    );
  }

  /// Glow painted around focused cards for D-Pad / keyboard navigation.
  /// The economy profile returns no shadow: the focus ring border alone
  /// marks the focused card without a blurred shadow per focus change.
  static List<BoxShadow> focusGlow(
    OmniPalette palette, {
    double blurRadius = OmniSizes.focusGlowBlur,
    bool? economy,
  }) {
    if (OmniTheme.lowPower(lowPower: economy)) {
      return const <BoxShadow>[];
    }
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
        size: 64,
        height: 1.04,
        weight: FontWeight.w900,
        letterSpacing: -1.8,
      ),
      displayMedium: tune(
        text.displayMedium,
        size: 52,
        height: 1.07,
        weight: FontWeight.w900,
        letterSpacing: -1.4,
      ),
      displaySmall: tune(
        text.displaySmall,
        size: 40,
        height: 1.1,
        weight: FontWeight.w800,
        letterSpacing: -1.0,
      ),
      headlineLarge: tune(
        text.headlineLarge,
        size: 34,
        height: 1.14,
        weight: FontWeight.w900,
        letterSpacing: -0.8,
      ),
      headlineMedium: tune(
        text.headlineMedium,
        size: 29,
        height: 1.18,
        weight: FontWeight.w800,
        letterSpacing: -0.6,
      ),
      headlineSmall: tune(
        text.headlineSmall,
        size: 25,
        height: 1.22,
        weight: FontWeight.w800,
        letterSpacing: -0.5,
      ),
      titleLarge: tune(
        text.titleLarge,
        size: 22,
        height: 1.26,
        weight: FontWeight.w800,
        letterSpacing: -0.3,
      ),
      titleMedium: tune(
        text.titleMedium,
        size: 16,
        height: 1.32,
        weight: FontWeight.w700,
        letterSpacing: -0.15,
      ),
      titleSmall: tune(
        text.titleSmall,
        size: 14,
        height: 1.34,
        weight: FontWeight.w700,
      ),
      bodyLarge: tune(
        text.bodyLarge,
        size: 16,
        height: 1.55,
        weight: FontWeight.w400,
        letterSpacing: 0.1,
      ),
      bodyMedium: tune(
        text.bodyMedium,
        size: 14,
        height: 1.48,
        weight: FontWeight.w400,
        letterSpacing: 0.1,
      ),
      bodySmall: tune(
        text.bodySmall,
        size: 12,
        height: 1.32,
        weight: FontWeight.w400,
        letterSpacing: 0.15,
      ),
      labelLarge: tune(
        text.labelLarge,
        size: 14,
        height: 1.3,
        weight: FontWeight.w700,
        letterSpacing: 0.2,
        features: numeric,
      ),
      labelMedium: tune(
        text.labelMedium,
        size: 12,
        height: 1.3,
        weight: FontWeight.w600,
        letterSpacing: 0.4,
        features: numeric,
      ),
      labelSmall: tune(
        text.labelSmall,
        size: 11,
        height: 1.25,
        weight: FontWeight.w600,
        letterSpacing: 0.5,
        features: numeric,
      ),
    );
  }

  /// Uppercase-ish overline / eyebrow style (kickers above hero titles,
  /// section eyebrows and badge captions). Accent-tinted by default and
  /// AA-contrast safe on every surface container.
  static TextStyle overlineStyle(BuildContext context, {Color? color}) {
    final theme = Theme.of(context);
    return (theme.textTheme.labelSmall ?? const TextStyle()).copyWith(
      color: color ?? theme.colorScheme.primary,
      fontSize: 11,
      height: 1.2,
      fontWeight: FontWeight.w800,
      letterSpacing: 1.6,
      fontFeatures: const <FontFeature>[FontFeature.tabularFigures()],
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
    final pillShape = RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(OmniRadii.pill),
    );
    final tintedBorder = Color.alphaBlend(
      palette.surfaceTint,
      scheme.outlineVariant,
    );
    final navIndicatorShape = RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(OmniRadii.pill),
      side: BorderSide(color: scheme.primary.withValues(alpha: 0.42)),
    );
    final filledGradient = buttonGradient(scheme);
    final selectedSegmentEnd = scheme.brightness == Brightness.dark
        ? Color.lerp(scheme.primaryContainer, Colors.black, 0.10)!
        : Color.lerp(scheme.primaryContainer, Colors.white, 0.35)!;
    final outlinedIdleSide = BorderSide(
      color: Color.alphaBlend(
        scheme.primary.withValues(alpha: 0.34),
        scheme.outline,
      ),
      width: 1,
    );
    final glassFieldFill = Color.alphaBlend(
      palette.glassFill.withValues(alpha: 0.55),
      scheme.surfaceContainerHigh,
    );
    final glassButtonFill = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[
        scheme.surfaceContainerHigh.withValues(alpha: 0.72),
        scheme.surfaceContainerHigh.withValues(alpha: 0.38),
      ],
    );
    final filledGlow = <BoxShadow>[
      BoxShadow(
        color: scheme.primary.withValues(alpha: 0.34),
        blurRadius: 20,
        offset: const Offset(0, 6),
        spreadRadius: -8,
      ),
    ];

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
        color: scheme.surfaceContainer.withValues(alpha: 0.88),
        shadowColor: palette.panelShadow,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        clipBehavior: Clip.antiAlias,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(panelRadius),
          side: BorderSide(color: tintedBorder.withValues(alpha: 0.85)),
        ),
      ),
      dividerTheme: DividerThemeData(
        color: tintedBorder.withValues(alpha: 0.7),
        space: 1,
        thickness: 1,
      ),
      listTileTheme: ListTileThemeData(
        shape: controlShape,
        iconColor: scheme.onSurfaceVariant,
        textColor: scheme.onSurface,
        selectedColor: scheme.primary,
        selectedTileColor: scheme.primary.withValues(alpha: 0.12),
        titleTextStyle: text.bodyLarge?.copyWith(fontWeight: FontWeight.w600),
        subtitleTextStyle: text.bodySmall?.copyWith(
          color: scheme.onSurfaceVariant,
        ),
      ),
      chipTheme: ChipThemeData(
        color: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return states.contains(WidgetState.selected)
                ? scheme.primaryContainer.withValues(alpha: 0.5)
                : scheme.surfaceContainerHigh.withValues(alpha: 0.5);
          }
          if (states.contains(WidgetState.selected)) {
            if (states.contains(WidgetState.pressed)) {
              return Color.lerp(
                scheme.primaryContainer,
                scheme.brightness == Brightness.dark
                    ? Colors.black
                    : Colors.white,
                0.08,
              );
            }
            return scheme.primaryContainer;
          }
          if (states.contains(WidgetState.pressed)) {
            return scheme.surfaceContainerHighest;
          }
          if (states.contains(WidgetState.hovered) ||
              states.contains(WidgetState.focused)) {
            return Color.alphaBlend(
              scheme.primary.withValues(alpha: 0.08),
              scheme.surfaceContainerHigh,
            );
          }
          return scheme.surfaceContainerHigh;
        }),
        backgroundColor: scheme.surfaceContainerHigh,
        selectedColor: scheme.primaryContainer,
        secondarySelectedColor: scheme.secondaryContainer,
        disabledColor: scheme.surfaceContainerHigh.withValues(alpha: 0.5),
        checkmarkColor: scheme.onPrimaryContainer,
        deleteIconColor: scheme.onSurfaceVariant,
        side: BorderSide(color: tintedBorder.withValues(alpha: 0.9)),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.pill),
        ),
        labelStyle: text.labelMedium?.copyWith(
          fontWeight: FontWeight.w700,
          color: scheme.onSurface,
        ),
        secondaryLabelStyle: text.labelMedium?.copyWith(
          fontWeight: FontWeight.w800,
          color: scheme.onPrimaryContainer,
        ),
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
        labelPadding: const EdgeInsets.symmetric(horizontal: 8),
        elevation: 0,
        pressElevation: 0,
        showCheckmark: false,
        surfaceTintColor: Colors.transparent,
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: glassFieldFill,
        hoverColor: scheme.primary.withValues(alpha: 0.06),
        focusColor: scheme.primary.withValues(alpha: 0.04),
        hintStyle: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
        labelStyle: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
        floatingLabelStyle: text.labelLarge?.copyWith(color: scheme.primary),
        prefixIconColor: scheme.onSurfaceVariant,
        suffixIconColor: scheme.onSurfaceVariant,
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: tintedBorder),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          borderSide: BorderSide(color: tintedBorder),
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
            EdgeInsets.symmetric(horizontal: 22, vertical: 12),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(pillShape),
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
          backgroundBuilder: (context, states, child) {
            if (states.contains(WidgetState.disabled)) {
              return child ?? const SizedBox.shrink();
            }
            return Ink(
              decoration: BoxDecoration(
                gradient: filledGradient,
                borderRadius: BorderRadius.circular(OmniRadii.pill),
                boxShadow: OmniTheme.lowPower()
                    ? const <BoxShadow>[]
                    : filledGlow,
              ),
              child: child ?? const SizedBox.shrink(),
            );
          },
          overlayColor: overlay(scheme.onPrimary, <double>[0.16, 0.10, 0.22]),
          side: focusRingSide(ring: ring, idle: transparentRing),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 20, vertical: 12),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(pillShape),
          textStyle: WidgetStatePropertyAll<TextStyle?>(text.labelLarge),
          elevation: const WidgetStatePropertyAll<double>(0),
          foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
            if (states.contains(WidgetState.disabled)) {
              return scheme.onSurface.withValues(alpha: 0.42);
            }
            return scheme.primary;
          }),
          backgroundBuilder: (context, states, child) {
            if (states.contains(WidgetState.disabled)) {
              return child ?? const SizedBox.shrink();
            }
            return Ink(
              decoration: BoxDecoration(
                gradient: glassButtonFill,
                borderRadius: BorderRadius.circular(OmniRadii.pill),
              ),
              child: child ?? const SizedBox.shrink(),
            );
          },
          overlayColor: overlay(scheme.primary, <double>[0.14, 0.08, 0.18]),
          side: focusRingSide(ring: ring, idle: outlinedIdleSide),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
          padding: const WidgetStatePropertyAll<EdgeInsetsGeometry>(
            EdgeInsets.symmetric(horizontal: 16, vertical: 10),
          ),
          shape: WidgetStatePropertyAll<OutlinedBorder>(pillShape),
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
            if (states.contains(WidgetState.pressed)) {
              return scheme.surfaceContainerHighest;
            }
            if (states.contains(WidgetState.hovered)) {
              return Color.alphaBlend(
                scheme.primary.withValues(alpha: 0.08),
                scheme.surfaceContainerHigh,
              );
            }
            return scheme.surfaceContainerHigh;
          }),
          backgroundBuilder: (context, states, child) {
            if (states.contains(WidgetState.disabled) ||
                !states.contains(WidgetState.selected)) {
              return child ?? const SizedBox.shrink();
            }
            return Ink(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: <Color>[scheme.primaryContainer, selectedSegmentEnd],
                ),
              ),
              child: child ?? const SizedBox.shrink(),
            );
          },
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
        fillColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return states.contains(WidgetState.selected)
                ? scheme.onSurface.withValues(alpha: 0.38)
                : Colors.transparent;
          }
          return states.contains(WidgetState.selected)
              ? scheme.primary
              : Colors.transparent;
        }),
        checkColor: WidgetStatePropertyAll<Color>(scheme.onPrimary),
      ),
      switchTheme: SwitchThemeData(
        thumbColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return states.contains(WidgetState.selected)
                ? scheme.onSurface.withValues(alpha: 0.42)
                : scheme.onSurface.withValues(alpha: 0.30);
          }
          return states.contains(WidgetState.selected)
              ? scheme.onPrimary
              : scheme.outline;
        }),
        trackColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return states.contains(WidgetState.selected)
                ? scheme.onSurface.withValues(alpha: 0.16)
                : scheme.surfaceContainerHighest.withValues(alpha: 0.5);
          }
          return states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.surfaceContainerHighest;
        }),
        trackOutlineColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return scheme.onSurface.withValues(alpha: 0.22);
          }
          return states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.outlineVariant;
        }),
        overlayColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.pressed)) {
            return scheme.primary.withValues(alpha: 0.18);
          }
          if (states.contains(WidgetState.focused)) {
            return scheme.primary.withValues(alpha: 0.16);
          }
          if (states.contains(WidgetState.hovered)) {
            return scheme.primary.withValues(alpha: 0.08);
          }
          return null;
        }),
      ),
      radioTheme: RadioThemeData(
        fillColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return states.contains(WidgetState.selected)
                ? scheme.onSurface.withValues(alpha: 0.38)
                : scheme.onSurface.withValues(alpha: 0.30);
          }
          return states.contains(WidgetState.selected)
              ? scheme.primary
              : scheme.outline;
        }),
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
        activeTickMarkColor: scheme.onPrimary.withValues(alpha: 0.55),
        inactiveTickMarkColor: scheme.onSurfaceVariant.withValues(alpha: 0.42),
        disabledActiveTrackColor: scheme.onSurface.withValues(alpha: 0.28),
        disabledInactiveTrackColor: scheme.onSurface.withValues(alpha: 0.12),
        disabledSecondaryActiveTrackColor: scheme.onSurface.withValues(
          alpha: 0.18,
        ),
        disabledActiveTickMarkColor: scheme.onSurface.withValues(alpha: 0.20),
        disabledInactiveTickMarkColor: scheme.onSurface.withValues(alpha: 0.12),
        disabledThumbColor: scheme.onSurface.withValues(alpha: 0.34),
        valueIndicatorStrokeColor: scheme.primary,
      ),
      progressIndicatorTheme: ProgressIndicatorThemeData(
        color: scheme.primary,
        linearTrackColor: scheme.surfaceContainerHighest,
        circularTrackColor: scheme.surfaceContainerHighest,
        refreshBackgroundColor: scheme.surfaceContainerHigh,
        stopIndicatorColor: scheme.primary,
        linearMinHeight: 4,
        strokeWidth: 4,
        strokeCap: StrokeCap.round,
        borderRadius: BorderRadius.circular(OmniRadii.pill),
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
            color: Color.alphaBlend(
              scheme.primary.withValues(alpha: 0.30),
              scheme.outlineVariant,
            ).withValues(alpha: 0.75),
          ),
          boxShadow: <BoxShadow>[
            BoxShadow(
              color: Colors.black.withValues(alpha: 0.35),
              blurRadius: 14,
              offset: const Offset(0, 4),
            ),
            BoxShadow(
              color: scheme.primary.withValues(alpha: 0.18),
              blurRadius: 18,
              spreadRadius: -4,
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
              ? scheme.primary.withValues(alpha: 0.85)
              : scheme.primary.withValues(alpha: 0.45),
        ),
        trackColor: WidgetStateProperty.resolveWith<Color?>(
          (states) =>
              states.contains(WidgetState.hovered) ||
                  states.contains(WidgetState.dragged)
              ? scheme.primary.withValues(alpha: 0.06)
              : Colors.transparent,
        ),
        trackBorderColor: const WidgetStatePropertyAll<Color>(
          Colors.transparent,
        ),
        minThumbLength: 40,
        crossAxisMargin: 2,
        mainAxisMargin: 4,
      ),
      popupMenuTheme: PopupMenuThemeData(
        color: scheme.surfaceContainerHigh,
        surfaceTintColor: Colors.transparent,
        elevation: 10,
        shadowColor: palette.panelShadow,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          side: BorderSide(color: tintedBorder.withValues(alpha: 0.9)),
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
        closeIconColor: scheme.onInverseSurface.withValues(alpha: 0.8),
        elevation: 8,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.pill),
          side: BorderSide(
            color: scheme.inversePrimary.withValues(alpha: 0.45),
          ),
        ),
        insetPadding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: scheme.surfaceContainer,
        surfaceTintColor: Colors.transparent,
        elevation: 12,
        shadowColor: scheme.brightness == Brightness.dark
            ? Colors.black.withValues(alpha: 0.5)
            : Colors.black.withValues(alpha: 0.22),
        barrierColor: Colors.black.withValues(
          alpha: scheme.brightness == Brightness.dark ? 0.64 : 0.42,
        ),
        clipBehavior: Clip.antiAlias,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(OmniRadii.sheet),
          side: BorderSide(color: tintedBorder.withValues(alpha: 0.85)),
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
        shadowColor: palette.panelShadow,
        modalBarrierColor: Colors.black.withValues(alpha: 0.62),
        shape: RoundedRectangleBorder(
          borderRadius: const BorderRadius.vertical(
            top: Radius.circular(OmniRadii.sheet),
          ),
          side: BorderSide(color: tintedBorder.withValues(alpha: 0.7)),
        ),
        dragHandleColor: scheme.primary.withValues(alpha: 0.5),
        dragHandleSize: const Size(40, 4),
        clipBehavior: Clip.antiAlias,
      ),
      navigationBarTheme: NavigationBarThemeData(
        backgroundColor: scheme.surfaceContainerLow.withValues(alpha: 0.94),
        indicatorColor: scheme.primaryContainer,
        surfaceTintColor: Colors.transparent,
        shadowColor: palette.panelShadow,
        elevation: 0,
        height: 68,
        labelBehavior: NavigationDestinationLabelBehavior.alwaysShow,
        indicatorShape: navIndicatorShape,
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
                ? scheme.primary
                : scheme.onSurfaceVariant,
            fontWeight: states.contains(WidgetState.selected)
                ? FontWeight.w700
                : FontWeight.w500,
          ),
        ),
        overlayColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.pressed)) {
            return scheme.primary.withValues(alpha: 0.16);
          }
          if (states.contains(WidgetState.focused)) {
            return scheme.primary.withValues(alpha: 0.18);
          }
          if (states.contains(WidgetState.hovered)) {
            return scheme.primary.withValues(alpha: 0.08);
          }
          return null;
        }),
      ),
      navigationRailTheme: NavigationRailThemeData(
        backgroundColor: scheme.surfaceContainerLow.withValues(alpha: 0.94),
        elevation: 0,
        indicatorColor: scheme.primaryContainer,
        indicatorShape: navIndicatorShape,
        selectedIconTheme: IconThemeData(color: scheme.onPrimaryContainer),
        unselectedIconTheme: IconThemeData(color: scheme.onSurfaceVariant),
        selectedLabelTextStyle: text.labelLarge?.copyWith(
          color: scheme.primary,
          fontWeight: FontWeight.w700,
        ),
        unselectedLabelTextStyle: text.labelMedium?.copyWith(
          color: scheme.onSurfaceVariant,
        ),
      ),
    );
  }
}

/// Accent-specific color roles of a [ColorScheme]; neutrals and error colors
/// stay shared across palettes so contrast margins remain predictable.
class _AccentColors {
  const _AccentColors({
    required this.primary,
    required this.onPrimary,
    required this.primaryContainer,
    required this.onPrimaryContainer,
    required this.secondary,
    required this.onSecondary,
    required this.secondaryContainer,
    required this.onSecondaryContainer,
    required this.tertiary,
    required this.onTertiary,
    required this.tertiaryContainer,
    required this.onTertiaryContainer,
    required this.inversePrimary,
  });

  final Color primary;
  final Color onPrimary;
  final Color primaryContainer;
  final Color onPrimaryContainer;
  final Color secondary;
  final Color onSecondary;
  final Color secondaryContainer;
  final Color onSecondaryContainer;
  final Color tertiary;
  final Color onTertiary;
  final Color tertiaryContainer;
  final Color onTertiaryContainer;
  final Color inversePrimary;
}

const Map<OmniAccentPalette, _AccentColors> _darkAccentColors =
    <OmniAccentPalette, _AccentColors>{
      OmniAccentPalette.violet: _AccentColors(
        primary: Color(0xFFA48BFF),
        onPrimary: Color(0xFF140A3D),
        primaryContainer: Color(0xFF2E2170),
        onPrimaryContainer: Color(0xFFEDE9FF),
        secondary: Color(0xFFFFC46B),
        onSecondary: Color(0xFF2E1B00),
        secondaryContainer: Color(0xFF5A3A12),
        onSecondaryContainer: Color(0xFFFFE0BC),
        tertiary: Color(0xFF4FE3D0),
        onTertiary: Color(0xFF002B27),
        tertiaryContainer: Color(0xFF124A45),
        onTertiaryContainer: Color(0xFFC9FFF7),
        inversePrimary: Color(0xFF5B43E0),
      ),
      OmniAccentPalette.amber: _AccentColors(
        primary: Color(0xFFFFC857),
        onPrimary: Color(0xFF3D2600),
        primaryContainer: Color(0xFF4F3600),
        onPrimaryContainer: Color(0xFFFFE2A6),
        secondary: Color(0xFF8CB8FF),
        onSecondary: Color(0xFF092348),
        secondaryContainer: Color(0xFF1D3A66),
        onSecondaryContainer: Color(0xFFD6E4FF),
        tertiary: Color(0xFF4FE3D0),
        onTertiary: Color(0xFF002B27),
        tertiaryContainer: Color(0xFF124A45),
        onTertiaryContainer: Color(0xFFC9FFF7),
        inversePrimary: Color(0xFF7A4E00),
      ),
      OmniAccentPalette.emerald: _AccentColors(
        primary: Color(0xFF6EE7B7),
        onPrimary: Color(0xFF003826),
        primaryContainer: Color(0xFF125C44),
        onPrimaryContainer: Color(0xFFB8F5D9),
        secondary: Color(0xFFFFC978),
        onSecondary: Color(0xFF422C00),
        secondaryContainer: Color(0xFF5A4212),
        onSecondaryContainer: Color(0xFFFFE2B8),
        tertiary: Color(0xFF7DD3FC),
        onTertiary: Color(0xFF05243D),
        tertiaryContainer: Color(0xFF163B57),
        onTertiaryContainer: Color(0xFFCDEBFF),
        inversePrimary: Color(0xFF006B4F),
      ),
      OmniAccentPalette.crimson: _AccentColors(
        primary: Color(0xFFFF8FA3),
        onPrimary: Color(0xFF450014),
        primaryContainer: Color(0xFF7A1F3A),
        onPrimaryContainer: Color(0xFFFFD9E0),
        secondary: Color(0xFFFFC46B),
        onSecondary: Color(0xFF2E1B00),
        secondaryContainer: Color(0xFF5A3A12),
        onSecondaryContainer: Color(0xFFFFE0BC),
        tertiary: Color(0xFFFFD08A),
        onTertiary: Color(0xFF3F2A00),
        tertiaryContainer: Color(0xFF5A4212),
        onTertiaryContainer: Color(0xFFFFE7BE),
        inversePrimary: Color(0xFF9B1740),
      ),
      OmniAccentPalette.ocean: _AccentColors(
        primary: Color(0xFF7CC7FF),
        onPrimary: Color(0xFF002B4D),
        primaryContainer: Color(0xFF154A78),
        onPrimaryContainer: Color(0xFFCDE6FF),
        secondary: Color(0xFFA8B0FF),
        onSecondary: Color(0xFF101A5C),
        secondaryContainer: Color(0xFF2B3478),
        onSecondaryContainer: Color(0xFFE0E4FF),
        tertiary: Color(0xFF4FE3D0),
        onTertiary: Color(0xFF002B27),
        tertiaryContainer: Color(0xFF124A45),
        onTertiaryContainer: Color(0xFFC9FFF7),
        inversePrimary: Color(0xFF0B5FA5),
      ),
    };

const Map<OmniAccentPalette, _AccentColors> _lightAccentColors =
    <OmniAccentPalette, _AccentColors>{
      OmniAccentPalette.violet: _AccentColors(
        primary: Color(0xFF5B43E0),
        onPrimary: Color(0xFFFFFFFF),
        primaryContainer: Color(0xFFE4DFFF),
        onPrimaryContainer: Color(0xFF1B0F5C),
        secondary: Color(0xFF9A5B12),
        onSecondary: Color(0xFFFFFFFF),
        secondaryContainer: Color(0xFFFFE3C7),
        onSecondaryContainer: Color(0xFF3A1F00),
        tertiary: Color(0xFF0F6F66),
        onTertiary: Color(0xFFFFFFFF),
        tertiaryContainer: Color(0xFFC7F5EF),
        onTertiaryContainer: Color(0xFF00201C),
        inversePrimary: Color(0xFFA48BFF),
      ),
      OmniAccentPalette.amber: _AccentColors(
        primary: Color(0xFF7A4E00),
        onPrimary: Color(0xFFFFFFFF),
        primaryContainer: Color(0xFFFFE0A6),
        onPrimaryContainer: Color(0xFF2B1D00),
        secondary: Color(0xFF27508F),
        onSecondary: Color(0xFFFFFFFF),
        secondaryContainer: Color(0xFFD6E3FF),
        onSecondaryContainer: Color(0xFF001B3D),
        tertiary: Color(0xFF0D6A60),
        onTertiary: Color(0xFFFFFFFF),
        tertiaryContainer: Color(0xFFC7F5EF),
        onTertiaryContainer: Color(0xFF00201C),
        inversePrimary: Color(0xFFFFC857),
      ),
      OmniAccentPalette.emerald: _AccentColors(
        primary: Color(0xFF006B4F),
        onPrimary: Color(0xFFFFFFFF),
        primaryContainer: Color(0xFFB4F5D8),
        onPrimaryContainer: Color(0xFF002116),
        secondary: Color(0xFF8A5312),
        onSecondary: Color(0xFFFFFFFF),
        secondaryContainer: Color(0xFFFFE3C7),
        onSecondaryContainer: Color(0xFF3A1F00),
        tertiary: Color(0xFF1C5F8F),
        onTertiary: Color(0xFFFFFFFF),
        tertiaryContainer: Color(0xFFCBE6FF),
        onTertiaryContainer: Color(0xFF001D33),
        inversePrimary: Color(0xFF6EE7B7),
      ),
      OmniAccentPalette.crimson: _AccentColors(
        primary: Color(0xFF9B1740),
        onPrimary: Color(0xFFFFFFFF),
        primaryContainer: Color(0xFFFFD9E0),
        onPrimaryContainer: Color(0xFF3F0018),
        secondary: Color(0xFF8A5312),
        onSecondary: Color(0xFFFFFFFF),
        secondaryContainer: Color(0xFFFFE3C7),
        onSecondaryContainer: Color(0xFF3A1F00),
        tertiary: Color(0xFF7A5800),
        onTertiary: Color(0xFFFFFFFF),
        tertiaryContainer: Color(0xFFFFE08C),
        onTertiaryContainer: Color(0xFF261A00),
        inversePrimary: Color(0xFFFF8FA3),
      ),
      OmniAccentPalette.ocean: _AccentColors(
        primary: Color(0xFF0B5FA5),
        onPrimary: Color(0xFFFFFFFF),
        primaryContainer: Color(0xFFCDE5FF),
        onPrimaryContainer: Color(0xFF001D36),
        secondary: Color(0xFF3B40A8),
        onSecondary: Color(0xFFFFFFFF),
        secondaryContainer: Color(0xFFE0E0FF),
        onSecondaryContainer: Color(0xFF0E0F5C),
        tertiary: Color(0xFF0D6A60),
        onTertiary: Color(0xFFFFFFFF),
        tertiaryContainer: Color(0xFFC7F5EF),
        onTertiaryContainer: Color(0xFF00201C),
        inversePrimary: Color(0xFF7CC7FF),
      ),
    };
