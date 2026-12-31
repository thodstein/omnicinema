import 'dart:ui' as ui;

import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../theme.dart';

/// Full-bleed parallax backdrop of the media detail hero.
///
/// Адаптировано из moonfin `lib/ui/screens/detail/detail_backdrop.dart`,
/// `lib/ui/screens/detail/nouveau/nouveau_portrait_layout.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10): wide backdrop artwork with a blurred
/// poster / gradient fallback and readability scrims, extended here with a
/// scroll-driven parallax shift and fade-out.
///
/// The layer paints behind the whole [CustomScrollView], so the transparent
/// app bar and the hero content stay readable over the artwork while the image
/// itself moves slower than the scrolled content (`offset * 0.35`).
class DetailBackdrop extends StatelessWidget {
  const DetailBackdrop({
    super.key,
    required this.card,
    required this.controller,
    required this.height,
    required this.overArtwork,
  });

  final MediaCard card;
  final ScrollController controller;

  /// Height of the backdrop layer (app bar extent + hero content height).
  final double height;

  /// True when the card has real artwork so dark scrims and white ink apply.
  final bool overArtwork;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final safeHeight = height <= 0 ? 320.0 : height;
    final range = safeHeight * 0.35;
    final fadeColor = palette.ambientBottom;
    return IgnorePointer(
      child: SizedBox(
        height: safeHeight,
        child: ClipRect(
          child: AnimatedBuilder(
            animation: controller,
            builder: (context, child) {
              final rawOffset = controller.hasClients ? controller.offset : 0.0;
              final offset = rawOffset < 0 ? 0.0 : rawOffset;
              final shift = (offset * 0.35).clamp(0.0, range);
              final fadeStart = safeHeight * 0.35;
              final fadeSpan = safeHeight * 0.65;
              final progress = ((offset - fadeStart) / fadeSpan).clamp(
                0.0,
                1.0,
              );
              return Opacity(
                opacity: 1 - progress,
                child: Transform.translate(
                  offset: Offset(0, -shift),
                  child: child,
                ),
              );
            },
            child: SizedBox(
              height: safeHeight + range,
              width: double.infinity,
              child: Stack(
                fit: StackFit.expand,
                children: <Widget>[
                  _BackdropArtwork(card: card),
                  if (overArtwork) ...<Widget>[
                    const DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.centerLeft,
                          end: Alignment.centerRight,
                          colors: <Color>[
                            Color(0xF205060B),
                            Color(0x9905060B),
                            Color(0x0005060B),
                          ],
                          stops: <double>[0.0, 0.46, 0.92],
                        ),
                      ),
                    ),
                    const DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: <Color>[
                            Color(0x8C05060B),
                            Color(0x0005060B),
                            Color(0x9905060B),
                            Color(0xF205060B),
                          ],
                          stops: <double>[0.0, 0.34, 0.78, 1.0],
                        ),
                      ),
                    ),
                  ] else
                    DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: <Color>[
                            palette.heroGradientStart,
                            palette.heroGradientEnd,
                            fadeColor,
                          ],
                          stops: const <double>[0.0, 0.55, 1.0],
                        ),
                      ),
                    ),
                  // Blends the bottom edge of the layer into the ambient page
                  // background so the hero dissolves into the sections below.
                  DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: <Color>[
                          fadeColor.withValues(alpha: 0),
                          fadeColor,
                        ],
                        stops: const <double>[0.84, 1.0],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Wide backdrop artwork with a blurred poster fallback and a layered
/// gradient placeholder for titles without any artwork.
class _BackdropArtwork extends StatelessWidget {
  const _BackdropArtwork({required this.card});

  final MediaCard card;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final gradient = DecoratedBox(
      decoration: BoxDecoration(
        gradient: OmniTheme.posterPlaceholderGradient(palette),
      ),
      child: Center(
        child: Icon(
          Icons.movie_filter_outlined,
          size: 84,
          color: palette.posterPlaceholderGlyph.withValues(alpha: 0.4),
        ),
      ),
    );
    final blurredPoster = card.hasPoster
        ? ImageFiltered(
            imageFilter: ui.ImageFilter.blur(
              sigmaX: 26,
              sigmaY: 26,
              tileMode: ui.TileMode.decal,
            ),
            child: Transform.scale(
              scale: 1.22,
              child: Image.network(
                card.posterUrl,
                fit: BoxFit.cover,
                gaplessPlayback: true,
                errorBuilder: (_, _, _) =>
                    ColoredBox(color: palette.posterPlaceholderEnd),
              ),
            ),
          )
        : null;
    Widget posterFallback() => Stack(
      fit: StackFit.expand,
      children: <Widget>[gradient, ?blurredPoster],
    );
    if (card.hasBackdrop) {
      return Image.network(
        card.backdropUrl,
        fit: BoxFit.cover,
        gaplessPlayback: true,
        errorBuilder: (_, _, _) => posterFallback(),
      );
    }
    return posterFallback();
  }
}
