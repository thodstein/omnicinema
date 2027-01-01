import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../data/app_database.dart' show WatchProgressData;
import '../design_tokens.dart';
import '../media_widgets.dart';
import '../theme.dart';

/// Seasons selector and episode list of the media detail screen.
///
/// Адаптировано из moonfin
/// `lib/ui/screens/detail/item_detail/detail_seasons_episodes.dart`,
/// `lib/ui/screens/detail/nouveau/episodes/nouveau_episodes_section.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10): season chips + episode rows with a
/// 16:9 still, number badge, air date, overview, rating and watched/progress
/// indicator; adapted to OmniCinema's Hub models, Russian UI and D-Pad focus.
class MediaDetailEpisodesSection extends StatelessWidget {
  const MediaDetailEpisodesSection({
    super.key,
    required this.seasons,
    required this.selectedSeason,
    required this.episodes,
    required this.currentEpisode,
    required this.loadingSeasons,
    required this.loadingEpisodes,
    required this.error,
    required this.onRetry,
    required this.onSelectSeason,
    required this.onSelectEpisode,
    required this.onDownloadEpisode,
    required this.downloadsAvailable,
    required this.downloadingEpisodes,
    required this.progressByEpisode,
    this.compact = false,
    this.largeCards = false,
  });

  final List<MediaSeason> seasons;
  final int selectedSeason;
  final List<MediaEpisode> episodes;
  final int currentEpisode;
  final bool loadingSeasons;
  final bool loadingEpisodes;
  final String? error;
  final VoidCallback onRetry;
  final ValueChanged<int> onSelectSeason;
  final ValueChanged<MediaEpisode> onSelectEpisode;
  final ValueChanged<MediaEpisode> onDownloadEpisode;
  final bool downloadsAvailable;

  /// Episode keys (`s1e2`) whose offline download is being prepared now.
  final Set<String> downloadingEpisodes;

  /// Saved watch progress keyed by episode key (`s1e2`).
  final Map<String, WatchProgressData> progressByEpisode;

  final bool compact;
  final bool largeCards;

  static String episodeKey(int season, int episode) => 's${season}e$episode';

  String _seasonLabel(MediaSeason season) {
    final name = season.name.trim();
    if (name.isNotEmpty) return name;
    if (season.seasonNumber == 0) return 'Спецвыпуски';
    return 'Сезон ${season.seasonNumber}';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        if (loadingSeasons && seasons.isEmpty)
          const _SeasonChipsSkeleton()
        else if (seasons.isNotEmpty)
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              for (final season in seasons)
                ChoiceChip(
                  key: ValueKey<String>('detail-season-${season.seasonNumber}'),
                  label: Text(_seasonLabel(season)),
                  selected: season.seasonNumber == selectedSeason,
                  onSelected: (_) => onSelectSeason(season.seasonNumber),
                ),
            ],
          ),
        if (loadingSeasons && seasons.isNotEmpty)
          const Padding(
            padding: EdgeInsets.only(top: 8),
            child: LinearProgressIndicator(minHeight: 2),
          ),
        if (seasons.isNotEmpty) const SizedBox(height: 12),
        if (error != null) ...<Widget>[
          _EpisodesErrorBanner(message: error!, onRetry: onRetry),
          if (loadingEpisodes || episodes.isNotEmpty)
            const SizedBox(height: 10),
        ],
        if (loadingEpisodes)
          _EpisodesSkeleton(compact: compact)
        else if (episodes.isNotEmpty)
          for (final episode in episodes)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: _EpisodeTile(
                episode: episode,
                season: episode.seasonNumber > 0
                    ? episode.seasonNumber
                    : selectedSeason,
                isCurrent:
                    episode.episodeNumber == currentEpisode &&
                    (episode.seasonNumber > 0
                        ? episode.seasonNumber == selectedSeason
                        : true),
                progress:
                    progressByEpisode[episodeKey(
                      episode.seasonNumber > 0
                          ? episode.seasonNumber
                          : selectedSeason,
                      episode.episodeNumber,
                    )],
                downloadsAvailable: downloadsAvailable,
                downloading: downloadingEpisodes.contains(
                  episodeKey(
                    episode.seasonNumber > 0
                        ? episode.seasonNumber
                        : selectedSeason,
                    episode.episodeNumber,
                  ),
                ),
                compact: compact,
                largeCards: largeCards,
                onTap: () => onSelectEpisode(episode),
                onDownload: () => onDownloadEpisode(episode),
              ),
            ),
        if (!loadingEpisodes && episodes.isEmpty && error == null)
          Padding(
            key: const ValueKey<String>('detail-episodes-empty'),
            padding: const EdgeInsets.symmetric(vertical: 10),
            child: Row(
              children: <Widget>[
                Icon(
                  Icons.playlist_remove_rounded,
                  size: 20,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    'Серии не найдены',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }
}

class _EpisodeTile extends StatelessWidget {
  const _EpisodeTile({
    required this.episode,
    required this.season,
    required this.isCurrent,
    required this.progress,
    required this.downloadsAvailable,
    required this.downloading,
    required this.compact,
    required this.largeCards,
    required this.onTap,
    required this.onDownload,
  });

  final MediaEpisode episode;
  final int season;
  final bool isCurrent;
  final WatchProgressData? progress;
  final bool downloadsAvailable;
  final bool downloading;
  final bool compact;
  final bool largeCards;
  final VoidCallback onTap;
  final VoidCallback onDownload;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final number = episode.episodeNumber;
    final title = episode.name.trim().isEmpty
        ? 'Серия $number'
        : episode.name.trim();
    final airDate = _formatAirDate(episode.airDate);
    final runtime = episode.runtime > 0 ? '${episode.runtime} мин' : '';
    final meta = <String>[
      if (airDate.isNotEmpty) airDate,
      if (runtime.isNotEmpty) runtime,
    ].join(' • ');
    final fraction = _progressFraction(progress);
    final watched = fraction >= 0.95;
    final thumbWidth = largeCards ? 184.0 : (compact ? 96.0 : 128.0);
    final thumbHeight = thumbWidth * 9 / 16;
    return Semantics(
      button: true,
      selected: isCurrent,
      label:
          'Серия $number${episode.name.trim().isEmpty ? '' : ': ${episode.name.trim()}'}',
      child: Container(
        decoration: BoxDecoration(
          color: scheme.surfaceContainerHigh.withValues(
            alpha: isCurrent ? 0.92 : 0.55,
          ),
          borderRadius: BorderRadius.circular(OmniRadii.control),
          border: Border.all(
            color: isCurrent
                ? scheme.primary.withValues(alpha: 0.72)
                : scheme.outlineVariant.withValues(alpha: 0.45),
            width: isCurrent ? 1.4 : 1,
          ),
        ),
        child: Material(
          color: Colors.transparent,
          child: InkWell(
            key: ValueKey<String>(
              'detail-episode-$season-${episode.episodeNumber}',
            ),
            borderRadius: BorderRadius.circular(OmniRadii.control),
            onTap: onTap,
            child: Padding(
              padding: EdgeInsets.all(compact ? 8 : 10),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  SizedBox(
                    width: thumbWidth,
                    height: thumbHeight,
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(OmniRadii.chip),
                      child: Stack(
                        fit: StackFit.expand,
                        children: <Widget>[
                          _EpisodeStill(
                            url: episode.stillUrl,
                            width: thumbWidth,
                          ),
                          Positioned(
                            left: 5,
                            top: 5,
                            child: Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 6,
                                vertical: 2,
                              ),
                              decoration: BoxDecoration(
                                color: const Color(0xB305060B),
                                borderRadius: BorderRadius.circular(
                                  OmniRadii.badge,
                                ),
                                border: Border.all(
                                  color: Colors.white.withValues(alpha: 0.22),
                                ),
                              ),
                              child: Text(
                                '$number',
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w800,
                                  height: 1.1,
                                  fontFeatures: <FontFeature>[
                                    FontFeature.tabularFigures(),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          if (watched)
                            const Positioned(
                              right: 5,
                              top: 5,
                              child: Icon(
                                Icons.check_circle_rounded,
                                size: 18,
                                color: Color(0xFF4FE3D0),
                              ),
                            ),
                          if (fraction > 0 && !watched)
                            Positioned(
                              left: 0,
                              right: 0,
                              bottom: 0,
                              child: LinearProgressIndicator(
                                value: fraction.clamp(0.0, 1.0),
                                minHeight: 3,
                                backgroundColor: Colors.black45,
                                color: scheme.secondary,
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                  SizedBox(width: compact ? 10 : 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            Expanded(
                              child: Text(
                                'Серия $number',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.labelMedium?.copyWith(
                                  color: isCurrent
                                      ? scheme.primary
                                      : scheme.onSurfaceVariant,
                                  fontWeight: FontWeight.w800,
                                ),
                              ),
                            ),
                            if (episode.rating > 0) ...<Widget>[
                              const SizedBox(width: 6),
                              Icon(
                                Icons.star_rounded,
                                size: 14,
                                color: OmniTheme.paletteOf(context).ratingStar,
                              ),
                              const SizedBox(width: 2),
                              Text(
                                episode.rating.toStringAsFixed(1),
                                style: theme.textTheme.labelSmall?.copyWith(
                                  color: scheme.onSurface,
                                  fontWeight: FontWeight.w800,
                                ),
                              ),
                            ],
                          ],
                        ),
                        const SizedBox(height: 2),
                        Text(
                          title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleSmall?.copyWith(
                            fontWeight: FontWeight.w700,
                            height: 1.25,
                          ),
                        ),
                        if (meta.isNotEmpty) ...<Widget>[
                          const SizedBox(height: 2),
                          Text(
                            meta,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                        if (episode.overview.trim().isNotEmpty) ...<Widget>[
                          const SizedBox(height: 4),
                          Text(
                            episode.overview.trim(),
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                              height: 1.32,
                            ),
                          ),
                        ],
                        if (progress != null && progress!.positionMs > 0)
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text(
                              watched
                                  ? 'Просмотрено'
                                  : 'Остановились на '
                                        '${_formatPosition(progress!.positionMs)}',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: scheme.secondary,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  if (downloadsAvailable) ...<Widget>[
                    const SizedBox(width: 4),
                    IconButton(
                      key: ValueKey<String>(
                        'detail-episode-download-$season-${episode.episodeNumber}',
                      ),
                      tooltip: downloading
                          ? 'Подготовка загрузки…'
                          : 'Скачать серию',
                      onPressed: downloading ? null : onDownload,
                      icon: downloading
                          ? const SizedBox(
                              width: 18,
                              height: 18,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(
                              Icons.download_outlined,
                              size: OmniSizes.iconMd,
                            ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  static double _progressFraction(WatchProgressData? progress) {
    if (progress == null) return 0;
    final duration = progress.durationMs;
    if (duration <= 0) return 0;
    return (progress.positionMs / duration).clamp(0.0, 1.0);
  }

  static String _formatPosition(int milliseconds) {
    final totalSeconds = milliseconds ~/ 1000;
    final minutes = totalSeconds ~/ 60;
    final seconds = totalSeconds % 60;
    return '${minutes.toString().padLeft(2, '0')}:'
        '${seconds.toString().padLeft(2, '0')}';
  }

  static String _formatAirDate(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return '';
    final match = RegExp(r'^(\d{4})-(\d{2})-(\d{2})').firstMatch(trimmed);
    if (match == null) return trimmed;
    return '${match.group(3)}.${match.group(2)}.${match.group(1)}';
  }
}

class _EpisodeStill extends StatelessWidget {
  const _EpisodeStill({required this.url, required this.width});

  final String url;
  final double width;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final fallback = DecoratedBox(
      decoration: BoxDecoration(
        gradient: OmniTheme.posterPlaceholderGradient(palette),
      ),
      child: Center(
        child: Icon(
          Icons.movie_outlined,
          size: 26,
          color: palette.posterPlaceholderGlyph.withValues(alpha: 0.7),
        ),
      ),
    );
    final trimmed = url.trim();
    if (!trimmed.startsWith('http://') && !trimmed.startsWith('https://')) {
      return fallback;
    }
    return Image.network(
      trimmed,
      fit: BoxFit.cover,
      gaplessPlayback: true,
      cacheWidth: (width * MediaQuery.devicePixelRatioOf(context))
          .round()
          .clamp(64, 640),
      errorBuilder: (_, _, _) => fallback,
    );
  }
}

class _EpisodesErrorBanner extends StatelessWidget {
  const _EpisodesErrorBanner({required this.message, required this.onRetry});

  final String message;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: scheme.errorContainer.withValues(alpha: 0.65),
        borderRadius: BorderRadius.circular(OmniRadii.panel),
        border: Border.all(color: scheme.error.withValues(alpha: 0.4)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Icon(Icons.error_outline_rounded, size: 20, color: scheme.error),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  message,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onErrorContainer,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          Align(
            alignment: Alignment.centerLeft,
            child: OutlinedButton.icon(
              key: const ValueKey<String>('detail-episodes-retry'),
              onPressed: onRetry,
              icon: const Icon(Icons.refresh, size: 18),
              label: const Text('Повторить'),
            ),
          ),
        ],
      ),
    );
  }
}

class _SeasonChipsSkeleton extends StatelessWidget {
  const _SeasonChipsSkeleton();

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    return OmniShimmer(
      baseColor: palette.skeletonBase,
      highlightColor: palette.skeletonHighlight,
      child: Wrap(
        spacing: 8,
        runSpacing: 8,
        children: List<Widget>.generate(
          4,
          (index) => Container(
            width: index.isEven ? 92 : 112,
            height: 32,
            decoration: BoxDecoration(
              color: palette.skeletonBase,
              borderRadius: BorderRadius.circular(OmniRadii.pill),
            ),
          ),
        ),
      ),
    );
  }
}

class _EpisodesSkeleton extends StatelessWidget {
  const _EpisodesSkeleton({required this.compact});

  final bool compact;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    return OmniShimmer(
      baseColor: palette.skeletonBase,
      highlightColor: palette.skeletonHighlight,
      child: Column(
        children: List<Widget>.generate(
          3,
          (index) => Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Container(
              height: compact ? 76 : 92,
              decoration: BoxDecoration(
                color: palette.skeletonBase,
                borderRadius: BorderRadius.circular(OmniRadii.control),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
