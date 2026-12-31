import 'package:material_ui/material_ui.dart';

/// Layout spacing scale of the OmniCinema design system (logical pixels).
///
/// Every surface snaps to this 4-point rhythm so shelves, cards and panels
/// keep a predictable cinematic density across Mobile, Desktop and TV.
class OmniSpacing {
  OmniSpacing._();

  static const double xxs = 4;
  static const double xs = 8;
  static const double sm = 12;
  static const double md = 16;
  static const double lg = 20;
  static const double xl = 24;
  static const double xxl = 32;
  static const double xxxl = 48;
}

/// Corner radii of the design system ("OmniCinema Aurora").
///
/// Posters use a slightly tighter radius than panels; sheets and heroes are
/// softer so the content reads as "film frames inside a dark room".
class OmniRadii {
  OmniRadii._();

  static const double badge = 9;
  static const double chip = 12;
  static const double control = 16;
  static const double panel = 24;
  static const double sheet = 28;
  static const double hero = 30;
  static const double pill = 999;
}

/// Seed colors of the accent palettes (`OmniAccentPalette`).
///
/// Each seed feeds [ColorScheme.fromSeed] and identifies the palette in the
/// settings swatches. Keep in sync with the concrete dark/light schemes in
/// `theme.dart`.
class OmniAccentSeeds {
  OmniAccentSeeds._();

  /// Default violet brand seed ("домашний кинотеатр").
  static const Color violet = Color(0xFF7C5CFF);

  /// Warm gold/amber seed.
  static const Color amber = Color(0xFFFFC857);

  /// Mint/emerald seed.
  static const Color emerald = Color(0xFF3DDC97);

  /// Ruby/rose seed.
  static const Color crimson = Color(0xFFFF5C7A);

  /// Sky blue/ocean seed.
  static const Color ocean = Color(0xFF38B6FF);
}

/// Motion tokens: short, quiet transitions that never fight the video.
class OmniMotion {
  OmniMotion._();

  static const Duration instant = Duration(milliseconds: 90);
  static const Duration fast = Duration(milliseconds: 140);
  static const Duration medium = Duration(milliseconds: 220);
  static const Duration slow = Duration(milliseconds: 320);
  static const Duration shimmer = Duration(milliseconds: 1600);
  static const Duration entranceBase = Duration(milliseconds: 200);
  static const Duration entranceStep = Duration(milliseconds: 26);
  static const int entranceMaxSteps = 6;

  /// Dwell time of a spotlight hero slide before it auto-advances.
  static const Duration heroSlide = Duration(milliseconds: 7000);

  static const Curve standard = Curves.easeOutCubic;
  static const Curve emphasized = Curves.easeOutQuint;
  static const Curve entrance = Curves.easeOut;
}

/// Control metrics: touch/D-Pad targets, focus rings and poster geometry.
class OmniSizes {
  OmniSizes._();

  static const double minTouchTarget = 48;
  static const double minTouchTargetCompact = 44;
  static const double focusRingWidth = 2;
  static const double focusRingWidthStrong = 2.5;
  static const double focusGlowBlur = 18;
  static const double posterAspect = 1.45;

  /// 16:9 frame ratio of landscape cards and hero artwork.
  static const double landscapeAspect = 16 / 9;

  /// Minimum height of the [SpotlightHero] carousel on mobile.
  static const double spotlightMinHeight = 320;
  static const double shelfRailExtra = 82;
  static const double ambientGlowRadius = 1.3;

  static const double iconXs = 14;
  static const double iconSm = 18;
  static const double iconMd = 22;
  static const double iconLg = 28;
}

/// Responsive breakpoints of the catalog surfaces.
///
/// Mobile keeps 2–3 poster columns, tablets 4–5, desktop 6–7, and TV builds
/// ([largeCards]) trade columns for 10-foot readable artwork.
class OmniBreakpoints {
  OmniBreakpoints._();

  static const double compact = 420;
  static const double mobile = 640;
  static const double tablet = 960;
  static const double desktop = 1280;
  static const double wide = 1680;

  /// Column count of the poster grid for a given content [width].
  static int posterColumns({required double width, bool largeCards = false}) {
    if (largeCards) {
      if (width < 520) return 2;
      if (width < 840) return 3;
      if (width < 1200) return 4;
      if (width < 1600) return 5;
      return 6;
    }
    if (width < compact) return 2;
    if (width < mobile) return 3;
    if (width < tablet) return 4;
    if (width < desktop) return 5;
    if (width < wide) return 6;
    return 7;
  }

  /// Horizontal/vertical gap between posters in the catalog grid.
  static double gridSpacing(double width) =>
      width < mobile ? 10 : OmniSpacing.sm + 2;

  /// Outer horizontal padding of the catalog grid.
  static double gridPadding(double width) {
    if (width < mobile) return OmniSpacing.md;
    if (width < desktop) return OmniSpacing.lg;
    return OmniSpacing.xl;
  }
}
