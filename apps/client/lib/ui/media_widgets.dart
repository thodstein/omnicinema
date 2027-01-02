import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import '../features/catalog/card_source.dart';
import 'design_tokens.dart';
import 'theme.dart';

/// Poster artwork with a layered gradient placeholder, shimmer skeleton while
/// the network poster loads, fade-in image, rating/age badges, optional
/// resume-progress bar and a subtle glass frame. Used across home, browse,
/// library and related rails.
class PosterArtwork extends StatefulWidget {
  const PosterArtwork({
    super.key,
    required this.card,
    required this.width,
    required this.height,
    this.radius = OmniTheme.posterRadius,
    this.progress,
    this.showRating = true,
    this.showAgeBadge = true,
    this.showScrim = true,
    this.shimmerAnimated,
    this.lowPower,
  });

  final MediaCard card;
  final double width;
  final double height;
  final double radius;
  final double? progress;
  final bool showRating;
  final bool showAgeBadge;
  final bool showScrim;

  /// Overrides the loading shimmer sweep; defaults to the platform decision
  /// (`!AppConfig.isTvVariant`), which keeps the TV build static.
  final bool? shimmerAnimated;

  /// Economy profile override (defaults to [AppConfig.isTvVariant]) — drops
  /// the blurred badge shadows on the artwork.
  final bool? lowPower;

  @override
  State<PosterArtwork> createState() => _PosterArtworkState();
}

class _PosterArtworkState extends State<PosterArtwork> {
  bool _imageSettled = false;

  @override
  void didUpdateWidget(covariant PosterArtwork oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.card.posterUrl != widget.card.posterUrl) {
      _imageSettled = false;
    }
  }

  /// Drops the loading shimmer once the poster frame arrived or failed.
  /// Called from [Image.frameBuilder]/[Image.errorBuilder] during build, so
  /// the state update is deferred to the end of the frame.
  void _markSettled() {
    if (_imageSettled) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _imageSettled) return;
      setState(() => _imageSettled = true);
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final economy = OmniTheme.lowPower(lowPower: widget.lowPower);
    final card = widget.card;
    final width = widget.width;
    final height = widget.height;
    final radius = widget.radius;
    final progress = widget.progress;
    final showRating = widget.showRating;
    final showAgeBadge = widget.showAgeBadge;
    final showScrim = widget.showScrim;
    final rating = card.displayRating;
    final borderRadius = BorderRadius.circular(radius);
    final hasPoster = card.hasPoster;
    final showLoading = hasPoster && !_imageSettled;
    final image = hasPoster
        ? Image.network(
            card.posterUrl,
            width: width,
            height: height,
            cacheWidth: (width * MediaQuery.devicePixelRatioOf(context))
                .round()
                .clamp(64, 1024),
            fit: BoxFit.cover,
            gaplessPlayback: true,
            frameBuilder: (context, child, frame, wasSynchronouslyLoaded) {
              if (frame != null || wasSynchronouslyLoaded) _markSettled();
              if (wasSynchronouslyLoaded ||
                  OmniTheme.lowPower(lowPower: widget.lowPower)) {
                return child;
              }
              return AnimatedOpacity(
                opacity: frame == null ? 0 : 1,
                duration: OmniMotion.medium,
                curve: OmniMotion.standard,
                child: child,
              );
            },
            errorBuilder: (_, _, _) {
              _markSettled();
              return _PosterPlaceholder(
                card: card,
                palette: palette,
                width: width,
                height: height,
                failed: true,
              );
            },
          )
        : null;
    final ageLabel = card.ageRating.trim();
    return Semantics(
      label:
          '${card.title}${card.year > 0 ? ', ${card.year}' : ''}'
          '${rating > 0 ? ', рейтинг ${rating.toStringAsFixed(1)}' : ''}',
      image: true,
      excludeSemantics: true,
      child: ClipRRect(
        borderRadius: borderRadius,
        child: SizedBox(
          width: width,
          height: height,
          child: Stack(
            fit: StackFit.expand,
            children: [
              if (showLoading)
                OmniShimmer(
                  baseColor: palette.skeletonBase,
                  highlightColor: palette.skeletonHighlight,
                  animated: widget.shimmerAnimated,
                  child: _PosterPlaceholder(
                    card: card,
                    palette: palette,
                    width: width,
                    height: height,
                  ),
                )
              else if (hasPoster)
                DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: OmniTheme.posterPlaceholderGradient(palette),
                  ),
                )
              else
                _PosterPlaceholder(
                  card: card,
                  palette: palette,
                  width: width,
                  height: height,
                ),
              ?image,
              if (showScrim)
                const DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      stops: [0.45, 0.78, 1.0],
                      colors: OmniTheme.posterScrimColors,
                    ),
                  ),
                ),
              if (showRating && rating > 0)
                Positioned(
                  top: 7,
                  left: 7,
                  child: _ArtworkBadge(
                    palette: palette,
                    economy: economy,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 8,
                      vertical: 4,
                    ),
                    radius: OmniRadii.pill,
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.star_rounded,
                          size: 13,
                          color: palette.ratingStar,
                        ),
                        const SizedBox(width: 3),
                        Text(
                          rating.toStringAsFixed(1),
                          style: TextStyle(
                            color: palette.badgeForeground,
                            fontSize: 11,
                            fontWeight: FontWeight.w800,
                            height: 1.0,
                            letterSpacing: 0.1,
                            fontFeatures: const [FontFeature.tabularFigures()],
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              if (showAgeBadge && ageLabel.isNotEmpty)
                Positioned(
                  top: 7,
                  right: 7,
                  child: _ArtworkBadge(
                    palette: palette,
                    economy: economy,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 3,
                    ),
                    radius: OmniRadii.badge,
                    child: Text(
                      ageLabel,
                      style: TextStyle(
                        color: palette.badgeForeground.withValues(alpha: 0.9),
                        fontSize: 10,
                        fontWeight: FontWeight.w800,
                        height: 1.0,
                        letterSpacing: 0.3,
                      ),
                    ),
                  ),
                ),
              if (progress != null)
                Positioned(
                  left: 0,
                  right: 0,
                  bottom: 0,
                  child: ClipRRect(
                    borderRadius: BorderRadius.vertical(
                      bottom: Radius.circular(radius),
                    ),
                    child: LinearProgressIndicator(
                      value: progress.clamp(0.0, 1.0),
                      minHeight: 4,
                      backgroundColor: Colors.black45,
                      color: theme.colorScheme.secondary,
                    ),
                  ),
                ),
              // Glass frame and top sheen painted over the artwork.
              Positioned.fill(
                child: IgnorePointer(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      borderRadius: borderRadius,
                      border: Border.all(color: palette.posterBorder, width: 1),
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        stops: const [0.0, 0.38],
                        colors: [
                          palette.posterSheen,
                          palette.posterSheen.withValues(alpha: 0),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Layered gradient placeholder with media glyph and title initials.
class _PosterPlaceholder extends StatelessWidget {
  const _PosterPlaceholder({
    required this.card,
    required this.palette,
    required this.width,
    required this.height,
    this.failed = false,
  });

  final MediaCard card;
  final OmniPalette palette;
  final double width;
  final double height;
  final bool failed;

  @override
  Widget build(BuildContext context) {
    final glyph = palette.posterPlaceholderGlyph;
    final initials = _posterInitials(card.title);
    final shortest = math.min(width, height);
    final icon = failed
        ? Icons.hide_image_outlined
        : _mediaTypeIcon(card.mediaType);
    return ExcludeSemantics(
      child: DecoratedBox(
        decoration: BoxDecoration(
          gradient: OmniTheme.posterPlaceholderGradient(palette),
        ),
        child: Stack(
          fit: StackFit.expand,
          children: [
            DecoratedBox(
              decoration: BoxDecoration(
                gradient: RadialGradient(
                  center: const Alignment(-0.7, -0.85),
                  radius: 1.15,
                  colors: [
                    glyph.withValues(alpha: 0.20),
                    glyph.withValues(alpha: 0),
                  ],
                ),
              ),
            ),
            Center(
              child: Padding(
                padding: EdgeInsets.all(shortest * 0.12),
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        icon,
                        color: glyph,
                        size: math.max(14, math.min(width * 0.30, 40)),
                      ),
                      if (initials.isNotEmpty) ...[
                        SizedBox(height: shortest * 0.06),
                        Text(
                          initials,
                          style: TextStyle(
                            color: glyph,
                            fontSize: math.max(11, math.min(width * 0.26, 44)),
                            fontWeight: FontWeight.w800,
                            letterSpacing: 1.0,
                            height: 1.0,
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Small translucent badge drawn over artwork (rating, age rating).
class _ArtworkBadge extends StatelessWidget {
  const _ArtworkBadge({
    required this.palette,
    required this.padding,
    required this.radius,
    required this.child,
    this.economy = false,
  });

  final OmniPalette palette;
  final EdgeInsetsGeometry padding;
  final double radius;
  final Widget child;
  final bool economy;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: padding,
      decoration: BoxDecoration(
        color: palette.badgeBackground,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(color: palette.badgeBorder, width: 0.8),
        boxShadow: economy
            ? const <BoxShadow>[]
            : <BoxShadow>[
                BoxShadow(
                  color: palette.panelShadow.withValues(alpha: 0.45),
                  blurRadius: 8,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: child,
    );
  }
}

IconData _mediaTypeIcon(String mediaType) {
  switch (mediaType) {
    case 'concert':
    case 'clip':
      return Icons.music_video_outlined;
    case 'iptv':
      return Icons.live_tv_outlined;
    default:
      return Icons.movie_outlined;
  }
}

bool _isTitleGlyph(int rune) {
  if (rune >= 0x30 && rune <= 0x39) return true;
  if (rune >= 0x41 && rune <= 0x5A) return true;
  if (rune >= 0x61 && rune <= 0x7A) return true;
  // Cyrillic block (А-я, Ё, ё).
  if (rune >= 0x0400 && rune <= 0x04FF) return true;
  return false;
}

/// Up to two title initials shown inside poster placeholders
/// ("Тестовый тайтл" → "ТТ", "Матрица" → "М").
String _posterInitials(String title) {
  final words = title
      .trim()
      .split(RegExp(r'\s+'))
      .where((word) => word.isNotEmpty)
      .toList(growable: false);
  if (words.isEmpty) return '';
  String firstGlyph(String word) {
    for (final rune in word.runes) {
      if (_isTitleGlyph(rune)) {
        return String.fromCharCode(rune).toUpperCase();
      }
    }
    return '';
  }

  final first = firstGlyph(words.first);
  if (first.isEmpty) return '';
  if (words.length == 1) return first;
  final second = firstGlyph(words[1]);
  return second.isEmpty ? first : '$first$second';
}

/// Vertical poster card with title, optional meta line, hover/focus
/// animation and a visible D-Pad focus ring for TV/keyboard navigation.
///
/// When [rank] is set to 1..10, a prominent "Топ-10" number badge is drawn
/// over the artwork (with semantics "Место N"); other values are ignored.
class MediaPosterCard extends StatefulWidget {
  const MediaPosterCard({
    super.key,
    required this.card,
    required this.width,
    this.artworkHeight,
    this.onTap,
    this.progress,
    this.meta,
    this.titleMaxLines = 2,
    this.highlight = false,
    this.rank,
    this.lowPower,
  });

  final MediaCard card;
  final double width;
  final double? artworkHeight;
  final VoidCallback? onTap;
  final double? progress;
  final String? meta;
  final int titleMaxLines;
  final bool highlight;

  /// Optional chart position (1..10) rendered as an expressive rank badge.
  final int? rank;

  /// Economy profile override (defaults to [AppConfig.isTvVariant]): the
  /// focus/highlight glow shadows and badge shadows are dropped; the ring
  /// border still marks focus.
  final bool? lowPower;

  @override
  State<MediaPosterCard> createState() => _MediaPosterCardState();
}

class _MediaPosterCardState extends State<MediaPosterCard> {
  bool _hovered = false;
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final height = widget.artworkHeight ?? widget.width * 1.45;
    final rank = widget.rank;
    final showRank = rank != null && rank >= 1 && rank <= 10;
    final source = CardSource.forId(widget.card.id);
    final economy = OmniTheme.lowPower(lowPower: widget.lowPower);
    final hoveredInteractive = _hovered && widget.onTap != null;
    final ringColor = _focused
        ? palette.focusRing
        : hoveredInteractive
        ? theme.colorScheme.primary.withValues(alpha: 0.62)
        : Colors.transparent;
    final List<BoxShadow>? displayGlow;
    if (economy) {
      displayGlow = null;
    } else if (_focused) {
      displayGlow = OmniTheme.focusGlow(palette);
    } else if (hoveredInteractive || widget.highlight) {
      displayGlow = <BoxShadow>[
        BoxShadow(
          color: theme.colorScheme.primary.withValues(
            alpha: widget.highlight ? 0.42 : 0.30,
          ),
          blurRadius: 22,
          offset: const Offset(0, 8),
          spreadRadius: -4,
        ),
      ];
    } else {
      displayGlow = null;
    }
    final scale = _focused ? 1.045 : (hoveredInteractive ? 1.025 : 1.0);
    // On the TV economy profile the scale snaps instead of animating: a
    // per-frame scale of a poster card (image + ring + badges) is the most
    // visible D-Pad navigation cost on weak TV GPUs, while the ring border
    // still marks focus. Off-TV the smooth AnimatedScale stays.
    final content = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Stack(
          clipBehavior: Clip.none,
          children: [
            RepaintBoundary(
              child: PosterArtwork(
                card: widget.card,
                width: widget.width,
                height: height,
                progress: widget.progress,
                lowPower: widget.lowPower,
              ),
            ),
            Positioned.fill(
              child: IgnorePointer(
                child: AnimatedContainer(
                  key: ValueKey('media-card-ring-${widget.card.id}'),
                  duration: economy ? Duration.zero : OmniMotion.fast,
                  curve: OmniMotion.standard,
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(OmniTheme.posterRadius),
                    border: Border.all(
                      color: ringColor,
                      width: _focused
                          ? OmniSizes.focusRingWidthStrong
                          : OmniSizes.focusRingWidth,
                    ),
                    boxShadow: displayGlow,
                  ),
                ),
              ),
            ),
            if (showRank)
              Positioned(
                left: 0,
                bottom: 0,
                child: _RankBadge(
                  key: ValueKey('media-card-rank-${widget.card.id}'),
                  rank: rank,
                  economy: economy,
                ),
              ),
            if (source != null)
              Positioned(
                right: 6,
                bottom: 6,
                child: IgnorePointer(
                  child: CardSourceBadge(
                    key: ValueKey('media-card-source-${widget.card.id}'),
                    source: source,
                    lowPower: widget.lowPower,
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 10),
        Text(
          widget.card.title,
          maxLines: widget.titleMaxLines,
          overflow: TextOverflow.ellipsis,
          style: theme.textTheme.bodySmall?.copyWith(
            fontWeight: FontWeight.w700,
            letterSpacing: -0.1,
            height: 1.28,
          ),
        ),
        if (widget.meta != null && widget.meta!.trim().isNotEmpty) ...[
          const SizedBox(height: 3),
          Text(
            widget.meta!,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.labelSmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
              height: 1.3,
            ),
          ),
        ],
      ],
    );
    return SizedBox(
      width: widget.width,
      child: InkWell(
        borderRadius: BorderRadius.circular(OmniTheme.posterRadius + 2),
        onTap: widget.onTap,
        onHover: (value) {
          if (_hovered != value) setState(() => _hovered = value);
        },
        onFocusChange: (value) {
          if (_focused != value) setState(() => _focused = value);
        },
        child: economy
            ? Transform.scale(
                scale: scale,
                alignment: Alignment.center,
                child: content,
              )
            : AnimatedScale(
                scale: scale,
                duration: OmniMotion.fast,
                curve: OmniMotion.emphasized,
                alignment: Alignment.center,
                child: content,
              ),
      ),
    );
  }
}

/// Expressive chart-position badge ("1".."10") drawn over poster artwork.
///
/// Uses a high-contrast dark violet gradient with a warm amber numeral so it
/// reads on both light and dark themes and over any poster art. The badge is
/// positioned inside the artwork stack and does not change card geometry.
class _RankBadge extends StatelessWidget {
  const _RankBadge({super.key, required this.rank, this.economy = false});

  final int rank;
  final bool economy;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final scheme = Theme.of(context).colorScheme;
    final base = Color.lerp(scheme.primaryContainer, Colors.black, 0.38)!;
    final deep = Color.lerp(scheme.surfaceContainerLowest, Colors.black, 0.3)!;
    return Semantics(
      label: 'Место $rank',
      container: true,
      child: ExcludeSemantics(
        child: MediaQuery.withClampedTextScaling(
          maxScaleFactor: 1.3,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3),
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: <Color>[base, deep],
              ),
              borderRadius: BorderRadius.only(
                topRight: const Radius.circular(OmniRadii.badge),
                bottomLeft: Radius.circular(OmniTheme.posterRadius),
              ),
              border: Border.all(
                color: palette.focusRing.withValues(alpha: 0.6),
                width: 1,
              ),
              boxShadow: economy
                  ? const <BoxShadow>[]
                  : <BoxShadow>[
                      BoxShadow(
                        color: palette.panelShadow.withValues(alpha: 0.6),
                        blurRadius: 10,
                        offset: const Offset(0, 3),
                      ),
                    ],
            ),
            child: Text(
              '$rank',
              style: TextStyle(
                color: palette.ratingStar,
                fontSize: 22,
                fontWeight: FontWeight.w900,
                height: 1.0,
                letterSpacing: -0.5,
                fontFeatures: const [FontFeature.tabularFigures()],
                shadows: economy
                    ? null
                    : const <Shadow>[
                        Shadow(color: Color(0xCC000000), blurRadius: 4),
                      ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Section title row with an accent hairline and an optional action button
/// ("Все", "Открыть").
class SectionHeader extends StatelessWidget {
  const SectionHeader({
    super.key,
    required this.title,
    this.subtitle,
    this.actionLabel,
    this.onAction,
    this.trailing,
  });

  final String title;
  final String? subtitle;
  final String? actionLabel;
  final VoidCallback? onAction;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        Container(
          width: 4,
          height: 22,
          margin: const EdgeInsets.only(right: 12),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(OmniRadii.pill),
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [theme.colorScheme.secondary, theme.colorScheme.primary],
            ),
            boxShadow: OmniTheme.lowPower()
                ? const <BoxShadow>[]
                : <BoxShadow>[
                    BoxShadow(
                      color: theme.colorScheme.primary.withValues(alpha: 0.32),
                      blurRadius: 10,
                      spreadRadius: -2,
                    ),
                  ],
          ),
        ),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Semantics(
                header: true,
                child: Text(
                  title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleMedium?.copyWith(
                    fontWeight: FontWeight.w800,
                    letterSpacing: -0.25,
                  ),
                ),
              ),
              if (subtitle != null && subtitle!.trim().isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 3),
                  child: Text(
                    subtitle!,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                      letterSpacing: 0.1,
                    ),
                  ),
                ),
            ],
          ),
        ),
        ?trailing,
        if (onAction != null && actionLabel != null)
          TextButton(onPressed: onAction, child: Text(actionLabel!)),
      ],
    );
  }
}

/// Static loading skeleton for a horizontal shelf rail.
class ShelfSkeleton extends StatelessWidget {
  const ShelfSkeleton({
    super.key,
    this.count = 6,
    this.cardWidth = 140,
    this.artworkHeight = 203,
  });

  final int count;
  final double cardWidth;
  final double artworkHeight;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: artworkHeight + 44,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        physics: const NeverScrollableScrollPhysics(),
        itemCount: count,
        separatorBuilder: (_, _) => const SizedBox(width: OmniTheme.shelfGap),
        itemBuilder: (_, index) =>
            PosterCardSkeleton(width: cardWidth, artworkHeight: artworkHeight),
      ),
    );
  }
}

/// Shimmering placeholder of a single poster card (artwork + two text lines).
class PosterCardSkeleton extends StatelessWidget {
  const PosterCardSkeleton({
    super.key,
    required this.width,
    required this.artworkHeight,
    this.radius = OmniTheme.posterRadius,
  });

  final double width;
  final double artworkHeight;
  final double radius;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final base = palette.skeletonBase;
    return SizedBox(
      width: width,
      child: OmniShimmer(
        baseColor: base,
        highlightColor: palette.skeletonHighlight,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: width,
              height: artworkHeight,
              decoration: BoxDecoration(
                color: base,
                borderRadius: BorderRadius.circular(radius),
              ),
            ),
            const SizedBox(height: 8),
            Container(
              width: width * 0.78,
              height: 11,
              decoration: BoxDecoration(
                color: base,
                borderRadius: BorderRadius.circular(6),
              ),
            ),
            const SizedBox(height: 6),
            Container(
              width: width * 0.48,
              height: 9,
              decoration: BoxDecoration(
                color: base,
                borderRadius: BorderRadius.circular(6),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Sweeping highlight used by skeleton blocks. Runs only while mounted on
/// loading surfaces, so settled content never keeps a ticker alive.
///
/// On the TV build (`AppConfig.isTvVariant`) the sweep is frozen into a static
/// skeleton: a repeating [AnimationController] plus a per-frame [ShaderMask]
/// is far too heavy for low-RAM TV boxes, while loading posters are already
/// represented by the same base/highlight palette.
class OmniShimmer extends StatelessWidget {
  const OmniShimmer({
    super.key,
    required this.child,
    this.baseColor,
    this.highlightColor,
    this.duration = OmniMotion.shimmer,
    this.animated,
  });

  final Widget child;
  final Color? baseColor;
  final Color? highlightColor;
  final Duration duration;

  /// Whether the highlight sweeps across the skeleton. Defaults to
  /// `!AppConfig.isTvVariant` (static on TV); [duration] is ignored while
  /// static.
  final bool? animated;

  bool get _animated => animated ?? !AppConfig.isTvVariant;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final base = baseColor ?? palette.skeletonBase;
    final highlight = highlightColor ?? palette.skeletonHighlight;
    if (!_animated) {
      return _StaticShimmer(
        baseColor: base,
        highlightColor: highlight,
        child: child,
      );
    }
    return _AnimatedShimmer(
      baseColor: base,
      highlightColor: highlight,
      duration: duration,
      child: child,
    );
  }
}

/// Animated shimmer sweep: creates its ticker only when mounted.
class _AnimatedShimmer extends StatefulWidget {
  const _AnimatedShimmer({
    required this.child,
    required this.baseColor,
    required this.highlightColor,
    required this.duration,
  });

  final Widget child;
  final Color baseColor;
  final Color highlightColor;
  final Duration duration;

  @override
  State<_AnimatedShimmer> createState() => _AnimatedShimmerState();
}

class _AnimatedShimmerState extends State<_AnimatedShimmer>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller;

  @override
  void initState() {
    super.initState();
    _controller = AnimationController(vsync: this, duration: widget.duration)
      ..repeat();
  }

  @override
  void didUpdateWidget(covariant _AnimatedShimmer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.duration != widget.duration) {
      _controller.duration = widget.duration;
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final base = widget.baseColor;
    final highlight = widget.highlightColor;
    return AnimatedBuilder(
      animation: _controller,
      child: widget.child,
      builder: (context, child) {
        final shift = _controller.value * 3.0 - 1.5;
        return ShaderMask(
          blendMode: BlendMode.srcATop,
          shaderCallback: (bounds) {
            return LinearGradient(
              begin: Alignment(shift - 0.9, 0),
              end: Alignment(shift + 0.9, 0),
              colors: [base, highlight, base],
              stops: const [0.15, 0.5, 0.85],
            ).createShader(bounds);
          },
          child: child,
        );
      },
    );
  }
}

/// Frozen variant of [OmniShimmer] used on the TV build: paints a single
/// static base → highlight → base sheen over [child] without any ticker.
class _StaticShimmer extends StatelessWidget {
  const _StaticShimmer({
    required this.child,
    required this.baseColor,
    required this.highlightColor,
  });

  final Widget child;
  final Color baseColor;
  final Color highlightColor;

  @override
  Widget build(BuildContext context) {
    return ShaderMask(
      blendMode: BlendMode.srcATop,
      shaderCallback: (bounds) {
        return LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [baseColor, highlightColor, baseColor],
          stops: const [0.15, 0.5, 0.85],
        ).createShader(bounds);
      },
      child: child,
    );
  }
}

/// Compact translucent source badge drawn over card artwork (YouTube, VK
/// Видео, RuTube, ...). Uses theme colors only; hidden for cards without a
/// known source (`yts`, `tmdb`, ...). Never intercepts taps/focus.
class CardSourceBadge extends StatelessWidget {
  const CardSourceBadge({super.key, required this.source, this.lowPower});

  final CardSource source;

  /// Economy profile override; defaults to [AppConfig.isTvVariant].
  final bool? lowPower;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final accent = source.color(context);
    return Semantics(
      label: 'Источник: ${source.label}',
      container: true,
      child: ExcludeSemantics(
        child: MediaQuery.withClampedTextScaling(
          maxScaleFactor: 1.3,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
            decoration: BoxDecoration(
              color: theme.colorScheme.surfaceContainerHighest.withValues(
                alpha: 0.90,
              ),
              borderRadius: BorderRadius.circular(OmniRadii.pill),
              border: Border.all(
                color: accent.withValues(alpha: 0.62),
                width: 0.9,
              ),
              boxShadow: OmniTheme.lowPower(lowPower: lowPower)
                  ? const <BoxShadow>[]
                  : <BoxShadow>[
                      BoxShadow(
                        color: OmniTheme.paletteOf(context).panelShadow
                            .withValues(alpha: 0.4),
                        blurRadius: 6,
                        offset: const Offset(0, 2),
                      ),
                    ],
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(source.icon, size: 12, color: accent),
                const SizedBox(width: 3),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 96),
                  child: Text(
                    source.label,
                    maxLines: 1,
                    softWrap: false,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: theme.colorScheme.onSurface,
                      fontSize: 10,
                      fontWeight: FontWeight.w800,
                      height: 1.0,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Small meta badge used in details/hero headers.
class MetaBadge extends StatelessWidget {
  const MetaBadge({
    super.key,
    required this.label,
    this.icon,
    this.color,
    this.filled = false,
  });

  final String label;
  final IconData? icon;
  final Color? color;
  final bool filled;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final fg = color ?? theme.colorScheme.onSurfaceVariant;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: filled
            ? fg.withValues(alpha: 0.18)
            : theme.colorScheme.surfaceContainerHigh.withValues(alpha: 0.82),
        borderRadius: BorderRadius.circular(OmniRadii.pill),
        border: Border.all(
          color: filled
              ? fg.withValues(alpha: 0.42)
              : theme.colorScheme.outlineVariant.withValues(alpha: 0.65),
          width: 0.9,
        ),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[
            Icon(icon, size: 13, color: fg),
            const SizedBox(width: 4),
          ],
          Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              color: filled ? fg : theme.colorScheme.onSurface,
              fontWeight: FontWeight.w700,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }
}
