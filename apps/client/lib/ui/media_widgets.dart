import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import 'theme.dart';

/// Poster artwork with gradient scrim, rating/age badges and optional
/// resume-progress bar. Used across home, browse, library and related rails.
class PosterArtwork extends StatelessWidget {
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
  });

  final MediaCard card;
  final double width;
  final double height;
  final double radius;
  final double? progress;
  final bool showRating;
  final bool showAgeBadge;
  final bool showScrim;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final placeholder = Container(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            theme.colorScheme.primaryContainer.withValues(alpha: 0.7),
            theme.colorScheme.surfaceContainerHighest,
          ],
        ),
      ),
      alignment: Alignment.center,
      child: Icon(
        card.mediaType == 'concert' || card.mediaType == 'clip'
            ? Icons.music_video_outlined
            : card.mediaType == 'iptv'
            ? Icons.live_tv_outlined
            : Icons.movie_outlined,
        color: theme.colorScheme.onSurfaceVariant,
        size: 34,
      ),
    );
    final image = card.hasPoster
        ? Image.network(
            card.posterUrl,
            width: width,
            height: height,
            fit: BoxFit.cover,
            errorBuilder: (_, _, _) => placeholder,
          )
        : placeholder;
    final rating = card.displayRating;
    return Semantics(
      label:
          '${card.title}${card.year > 0 ? ', ${card.year}' : ''}'
          '${rating > 0 ? ', рейтинг ${rating.toStringAsFixed(1)}' : ''}',
      image: true,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: SizedBox(
          width: width,
          height: height,
          child: Stack(
            fit: StackFit.expand,
            children: [
              image,
              if (showScrim)
                const DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      stops: [0.55, 1.0],
                      colors: OmniTheme.posterScrimColors,
                    ),
                  ),
                ),
              if (showRating && rating > 0)
                Positioned(
                  top: 6,
                  left: 6,
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 3,
                    ),
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: 0.68),
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Icon(
                          Icons.star_rounded,
                          size: 13,
                          color: OmniTheme.amber,
                        ),
                        const SizedBox(width: 2),
                        Text(
                          rating.toStringAsFixed(1),
                          style: const TextStyle(
                            color: Colors.white,
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              if (showAgeBadge && card.ageRating.trim().isNotEmpty)
                Positioned(
                  top: 6,
                  right: 6,
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 5,
                      vertical: 2,
                    ),
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: 0.58),
                      borderRadius: BorderRadius.circular(6),
                    ),
                    child: Text(
                      card.ageRating.trim(),
                      style: const TextStyle(
                        color: Colors.white70,
                        fontSize: 10,
                        fontWeight: FontWeight.w600,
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
                    borderRadius: const BorderRadius.vertical(
                      bottom: Radius.circular(OmniTheme.posterRadius),
                    ),
                    child: LinearProgressIndicator(
                      value: progress!.clamp(0.0, 1.0),
                      minHeight: 4,
                      backgroundColor: Colors.black45,
                      color: theme.colorScheme.secondary,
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

/// Vertical poster card with title and optional meta line.
class MediaPosterCard extends StatelessWidget {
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
  });

  final MediaCard card;
  final double width;
  final double? artworkHeight;
  final VoidCallback? onTap;
  final double? progress;
  final String? meta;
  final int titleMaxLines;
  final bool highlight;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final height = artworkHeight ?? width * 1.45;
    return SizedBox(
      width: width,
      child: InkWell(
        borderRadius: BorderRadius.circular(OmniTheme.posterRadius),
        onTap: onTap,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          curve: Curves.easeOut,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(OmniTheme.posterRadius),
            boxShadow: highlight
                ? [
                    BoxShadow(
                      color: theme.colorScheme.primary.withValues(alpha: 0.35),
                      blurRadius: 18,
                      offset: const Offset(0, 6),
                    ),
                  ]
                : null,
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              PosterArtwork(
                card: card,
                width: width,
                height: height,
                progress: progress,
              ),
              const SizedBox(height: 8),
              Text(
                card.title,
                maxLines: titleMaxLines,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(
                  fontWeight: FontWeight.w700,
                  height: 1.2,
                ),
              ),
              if (meta != null && meta!.trim().isNotEmpty) ...[
                const SizedBox(height: 2),
                Text(
                  meta!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

/// Section title row with an optional action button ("Все", "Открыть").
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
      crossAxisAlignment: CrossAxisAlignment.end,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                style: theme.textTheme.titleMedium?.copyWith(
                  fontWeight: FontWeight.w800,
                ),
              ),
              if (subtitle != null && subtitle!.trim().isNotEmpty)
                Text(
                  subtitle!,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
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
    final color = Theme.of(context).colorScheme.surfaceContainerHigh;
    return SizedBox(
      height: artworkHeight + 44,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        physics: const NeverScrollableScrollPhysics(),
        itemCount: count,
        separatorBuilder: (_, _) => const SizedBox(width: OmniTheme.shelfGap),
        itemBuilder: (_, index) => Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: cardWidth,
              height: artworkHeight,
              decoration: BoxDecoration(
                color: color,
                borderRadius: BorderRadius.circular(OmniTheme.posterRadius),
              ),
            ),
            const SizedBox(height: 8),
            Container(
              width: cardWidth * 0.78,
              height: 11,
              decoration: BoxDecoration(
                color: color,
                borderRadius: BorderRadius.circular(6),
              ),
            ),
            const SizedBox(height: 6),
            Container(
              width: cardWidth * 0.48,
              height: 9,
              decoration: BoxDecoration(
                color: color.withValues(alpha: 0.7),
                borderRadius: BorderRadius.circular(6),
              ),
            ),
          ],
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
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(
        color: filled
            ? fg.withValues(alpha: 0.18)
            : theme.colorScheme.surfaceContainerHigh.withValues(alpha: 0.82),
        borderRadius: BorderRadius.circular(8),
        border: filled ? Border.all(color: fg.withValues(alpha: 0.4)) : null,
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
            ),
          ),
        ],
      ),
    );
  }
}
