import 'package:material_ui/material_ui.dart';

import 'design_tokens.dart';
import 'theme.dart';

/// Obsidian ambient backdrop of OmniCinema: a vertical deep-obsidian gradient
/// with two quiet violet/indigo light pools (top-right and bottom-left).
///
/// Static by design: the backdrop never animates, so scrolling and video
/// playback keep their frame budget on low-end TV boxes.
class OmniAmbientBackground extends StatelessWidget {
  const OmniAmbientBackground({
    super.key,
    required this.child,
    this.glowStrength = 1.0,
  });

  /// Content painted above the ambient gradient.
  final Widget child;

  /// Multiplier for the glow opacity (0 disables the glows, 1 = full).
  final double glowStrength;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final primaryGlow = _tint(palette.ambientPrimaryGlow, glowStrength);
    final secondaryGlow = _tint(palette.ambientSecondaryGlow, glowStrength);
    return DecoratedBox(
      decoration: BoxDecoration(gradient: OmniTheme.ambientGradient(palette)),
      child: Stack(
        fit: StackFit.expand,
        children: <Widget>[
          if (glowStrength > 0) ...<Widget>[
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
          ],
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

/// Frosted-glass surface used for hero bands, filter bars and floating panels.
class OmniGlassPanel extends StatelessWidget {
  const OmniGlassPanel({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(OmniSpacing.md),
    this.margin,
    this.radius = OmniRadii.panel,
    this.gradient,
    this.borderColor,
  });

  /// Content of the panel.
  final Widget child;

  /// Inner padding, 16 dp by default.
  final EdgeInsetsGeometry padding;

  /// Optional outer margin.
  final EdgeInsetsGeometry? margin;

  /// Corner radius, 20 dp by default.
  final double radius;

  /// Optional gradient painted instead of the flat glass fill.
  final Gradient? gradient;

  /// Optional border color override.
  final Color? borderColor;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: margin,
      padding: padding,
      decoration: OmniTheme.glassDecoration(
        context,
        radius: radius,
        borderColor: borderColor,
        gradient: gradient,
      ),
      child: child,
    );
  }
}
