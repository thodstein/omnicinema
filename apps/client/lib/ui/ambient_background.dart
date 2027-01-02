import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import 'design_tokens.dart';
import 'theme.dart';

/// Obsidian ambient backdrop of OmniCinema ("Aurora"): a vertical
/// deep-obsidian gradient with cinematic aurora light beams, three quiet
/// accent light pools (primary top-right, secondary bottom-left, tertiary
/// bottom-right), a diagonal accent wash, a faint line hatch and a soft
/// vignette. Colors follow the active accent palette and theme brightness.
///
/// Static by design: the backdrop never animates, so scrolling and video
/// playback keep their frame budget on low-end TV boxes.
class OmniAmbientBackground extends StatelessWidget {
  const OmniAmbientBackground({
    super.key,
    required this.child,
    this.glowStrength = 1.0,
    this.lowPower,
  });

  /// Content painted above the ambient gradient.
  final Widget child;

  /// Multiplier for the glow opacity (0 disables the glows, 1 = full).
  final double glowStrength;

  /// Economy profile override; defaults to [AppConfig.isTvVariant]. On the
  /// economy profile only the base gradient is painted: the aurora beams,
  /// light pools, diagonal wash and hatch are full-screen shader layers that
  /// cost the weak TV GPU every frame.
  final bool? lowPower;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final strength = OmniTheme.lowPower(lowPower: lowPower)
        ? 0.0
        : glowStrength.clamp(0.0, 2.0);
    final primaryGlow = _tint(palette.ambientPrimaryGlow, strength);
    final secondaryGlow = _tint(palette.ambientSecondaryGlow, strength);
    final tertiaryGlow = _tint(palette.ambientTertiaryGlow, strength);
    final wash = _tint(palette.surfaceTint, strength);
    final vignette = _tint(palette.panelShadow, strength * 0.55);
    return DecoratedBox(
      decoration: BoxDecoration(gradient: OmniTheme.ambientGradient(palette)),
      child: Stack(
        fit: StackFit.expand,
        children: <Widget>[
          if (strength > 0)
            IgnorePointer(
              child: CustomPaint(
                painter: _AuroraBeamsPainter(
                  palette: palette,
                  strength: strength,
                ),
              ),
            ),
          if (strength > 0 && wash.a > 0)
            IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[wash, wash.withValues(alpha: 0)],
                    stops: const <double>[0.0, 0.9],
                  ),
                ),
              ),
            ),
          if (strength > 0) ...<Widget>[
            IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: const Alignment(0.95, -1.05),
                    radius: OmniSizes.ambientGlowRadius,
                    colors: <Color>[
                      primaryGlow,
                      primaryGlow.withValues(alpha: 0),
                    ],
                  ),
                ),
              ),
            ),
            IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: const Alignment(-0.95, 0.9),
                    radius: OmniSizes.ambientGlowRadius * 0.9,
                    colors: <Color>[
                      secondaryGlow,
                      secondaryGlow.withValues(alpha: 0),
                    ],
                  ),
                ),
              ),
            ),
            if (tertiaryGlow.a > 0)
              IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: RadialGradient(
                      center: const Alignment(1.05, 0.95),
                      radius: OmniSizes.ambientGlowRadius * 0.75,
                      colors: <Color>[
                        tertiaryGlow,
                        tertiaryGlow.withValues(alpha: 0),
                      ],
                    ),
                  ),
                ),
              ),
          ],
          if (strength > 0 && vignette.a > 0)
            IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: <Color>[vignette.withValues(alpha: 0), vignette],
                    stops: const <double>[0.55, 1.0],
                  ),
                ),
              ),
            ),
          child,
        ],
      ),
    );
  }

  static Color _tint(Color color, double strength) {
    final alpha = (color.a * strength).clamp(0.0, 1.0);
    return color.withValues(alpha: alpha);
  }
}

/// Cheap, static aurora beams painted over the ambient base gradient:
/// layered diagonal linear gradients, a top glass sheen and a faint diagonal
/// line hatch (no animated grain, no runtime allocations per frame).
class _AuroraBeamsPainter extends CustomPainter {
  const _AuroraBeamsPainter({required this.palette, required this.strength});

  final OmniPalette palette;
  final double strength;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final w = size.width;
    final h = size.height;
    canvas.save();
    canvas.clipRect(Offset.zero & size);

    // Primary beam sweeping from the top-right corner.
    _beam(
      canvas,
      center: Offset(w * 0.78, -h * 0.12),
      width: w * 0.46,
      height: h * 1.7,
      angle: -0.42,
      color: palette.ambientPrimaryGlow,
      intensity: 0.95,
    );
    // Secondary counter-beam from the bottom-left.
    _beam(
      canvas,
      center: Offset(w * 0.14, h * 0.98),
      width: w * 0.5,
      height: h * 1.55,
      angle: -0.52,
      color: palette.ambientSecondaryGlow,
      intensity: 0.85,
    );
    // Tertiary accent beam grazing the bottom-right edge.
    if (palette.ambientTertiaryGlow.a > 0) {
      _beam(
        canvas,
        center: Offset(w * 1.02, h * 0.56),
        width: w * 0.3,
        height: h * 1.25,
        angle: 0.3,
        color: palette.ambientTertiaryGlow,
        intensity: 0.75,
      );
    }

    // Top glass sheen that lifts the header area off the obsidian base.
    final sheenAlpha = (palette.glassHighlight.a * strength * 0.55).clamp(
      0.0,
      1.0,
    );
    if (sheenAlpha > 0) {
      final sheenRect = Rect.fromLTWH(0, 0, w, h * 0.36);
      final sheen = LinearGradient(
        begin: Alignment.topCenter,
        end: Alignment.bottomCenter,
        colors: <Color>[
          palette.glassHighlight.withValues(alpha: sheenAlpha),
          palette.glassHighlight.withValues(alpha: 0),
        ],
      ).createShader(sheenRect);
      canvas.drawRect(sheenRect, Paint()..shader = sheen);
    }

    // Faint diagonal line hatch: deterministic, cheap, no bitmaps.
    final hatchAlpha = (palette.glassHighlight.a * strength * 0.28).clamp(
      0.0,
      1.0,
    );
    if (hatchAlpha > 0) {
      final hatch = Paint()
        ..color = palette.glassHighlight.withValues(alpha: hatchAlpha)
        ..strokeWidth = 1;
      final step = math.max(30.0, w / 34);
      for (double x = -h; x < w + h * 0.4; x += step) {
        canvas.drawLine(Offset(x, h), Offset(x + h * 0.38, 0), hatch);
      }
    }

    canvas.restore();
  }

  void _beam(
    Canvas canvas, {
    required Offset center,
    required double width,
    required double height,
    required double angle,
    required Color color,
    required double intensity,
  }) {
    final alpha = (color.a * strength * intensity).clamp(0.0, 1.0);
    if (alpha <= 0 || width <= 0 || height <= 0) return;
    final tint = color.withValues(alpha: alpha);
    final rect = Rect.fromCenter(center: center, width: width, height: height);
    final shader = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[
        tint,
        tint.withValues(alpha: alpha * 0.4),
        tint.withValues(alpha: 0),
      ],
      stops: const <double>[0.0, 0.42, 1.0],
    ).createShader(rect);
    canvas.save();
    canvas.translate(center.dx, center.dy);
    canvas.rotate(angle);
    canvas.translate(-center.dx, -center.dy);
    canvas.drawRect(rect, Paint()..shader = shader);
    canvas.restore();
  }

  @override
  bool shouldRepaint(covariant _AuroraBeamsPainter oldDelegate) {
    return oldDelegate.palette != palette || oldDelegate.strength != strength;
  }
}

/// Frosted-glass surface used for hero bands, filter bars and floating panels:
/// translucent glass fill, 1 px gradient highlight border, top inner sheen,
/// soft shadow and a radius parameter.
class OmniGlassPanel extends StatelessWidget {
  const OmniGlassPanel({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(OmniSpacing.md),
    this.margin,
    this.radius = OmniRadii.panel,
    this.gradient,
    this.borderColor,
    this.lowPower,
  });

  /// Content of the panel.
  final Widget child;

  /// Inner padding, 16 dp by default.
  final EdgeInsetsGeometry padding;

  /// Optional outer margin.
  final EdgeInsetsGeometry? margin;

  /// Corner radius, 24 dp by default.
  final double radius;

  /// Optional gradient painted instead of the flat glass fill.
  final Gradient? gradient;

  /// Optional border color override (disables the gradient highlight border).
  final Color? borderColor;

  /// Economy profile override (defaults to [AppConfig.isTvVariant]): a flat
  /// fill + border without the glass sheen gradient, the highlight-border
  /// painter and the blurred panel shadows.
  final bool? lowPower;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final economy = OmniTheme.lowPower(lowPower: lowPower);
    if (economy) {
      return Container(
        margin: margin,
        padding: padding,
        decoration: OmniTheme.glassDecoration(
          context,
          radius: radius,
          borderColor: borderColor,
          gradient: gradient,
          lowPower: true,
        ),
        child: child,
      );
    }
    final highlight = palette.glassHighlight;
    final sheenAlpha = (highlight.a * 0.55).clamp(0.0, 1.0);
    return Container(
      margin: margin,
      decoration: OmniTheme.glassDecoration(
        context,
        radius: radius,
        borderColor: borderColor ?? Colors.transparent,
        gradient: gradient,
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: CustomPaint(
          foregroundPainter: borderColor == null
              ? _GlassHighlightBorderPainter(radius: radius, palette: palette)
              : null,
          child: DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: <Color>[
                  highlight.withValues(alpha: sheenAlpha),
                  highlight.withValues(alpha: 0),
                ],
                stops: const <double>[0.0, 0.42],
              ),
            ),
            child: Padding(padding: padding, child: child),
          ),
        ),
      ),
    );
  }
}

/// Paints the 1 px gradient highlight border of [OmniGlassPanel].
class _GlassHighlightBorderPainter extends CustomPainter {
  const _GlassHighlightBorderPainter({
    required this.radius,
    required this.palette,
  });

  final double radius;
  final OmniPalette palette;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final rect = Offset.zero & size;
    final rrect = RRect.fromRectAndRadius(
      rect.deflate(0.5),
      Radius.circular(radius),
    );
    final accentEdge = Color.alphaBlend(
      palette.surfaceTint,
      palette.glassBorder,
    );
    final shader = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[palette.glassHighlight, palette.glassBorder, accentEdge],
      stops: const <double>[0.0, 0.5, 1.0],
    ).createShader(rect);
    canvas.drawRRect(
      rrect,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1
        ..shader = shader,
    );
  }

  @override
  bool shouldRepaint(covariant _GlassHighlightBorderPainter oldDelegate) {
    return oldDelegate.radius != radius || oldDelegate.palette != palette;
  }
}
