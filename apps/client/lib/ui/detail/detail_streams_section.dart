import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../ambient_background.dart';
import '../design_tokens.dart';
import '../media_widgets.dart';
import '../omni_components.dart';
import '../theme.dart';

/// Stream resolution states and the list of resolved stream options.
///
/// Адаптировано из moonfin
/// `lib/ui/screens/detail/item_detail/detail_action_buttons.dart` (action row
/// pattern) and `lib/ui/screens/detail/nouveau/nouveau_episodes_section.dart`
/// (loading/empty section states) (docs/11_OPEN_SOURCE_DONORS.md §10).
class MediaDetailStreamsSection extends StatelessWidget {
  const MediaDetailStreamsSection({
    super.key,
    required this.streams,
    required this.resolving,
    required this.error,
    required this.filter,
    required this.onFilterChanged,
    required this.onRetry,
    required this.onPlay,
    required this.onDownload,
    required this.onCopy,
    required this.downloadsAvailable,
    this.playBusy = false,
    this.compact = false,
    this.largeCards = false,
  });

  final List<StreamOption> streams;
  final bool resolving;
  final String? error;
  final String filter;
  final ValueChanged<String> onFilterChanged;
  final VoidCallback onRetry;
  final ValueChanged<int> onPlay;
  final ValueChanged<int> onDownload;
  final ValueChanged<int> onCopy;
  final bool downloadsAvailable;
  final bool playBusy;
  final bool compact;
  final bool largeCards;

  /// Indices of [streams] matching the active [filter].
  ///
  /// `all` keeps every stream; `ru` keeps streams with Russian subtitles or
  /// voice; `torrent` keeps BitTorrent options; `online` keeps direct HTTP/HLS.
  static List<int> visibleIndices(List<StreamOption> streams, String filter) {
    final indices = <int>[];
    for (var i = 0; i < streams.length; i++) {
      final option = streams[i];
      final matches = switch (filter) {
        'ru' => option.hasRuSubs || option.hasRuVoice,
        'torrent' => option.isTorrent,
        'online' => !option.isTorrent,
        _ => true,
      };
      if (matches) indices.add(i);
    }
    return indices;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    if (resolving) {
      return Padding(
        key: const ValueKey<String>('detail-streams-resolving'),
        padding: const EdgeInsets.symmetric(vertical: 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            const LinearProgressIndicator(minHeight: 3),
            const SizedBox(height: 10),
            Row(
              children: <Widget>[
                Icon(
                  Icons.radar_rounded,
                  size: 18,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    'Подбор потоков…',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              ],
            ),
          ],
        ),
      );
    }
    if (error != null) {
      return Padding(
        padding: const EdgeInsets.only(bottom: 4),
        child: OmniGlassPanel(
          radius: OmniRadii.panel,
          padding: const EdgeInsets.all(14),
          borderColor: scheme.error.withValues(alpha: 0.42),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Padding(
                    padding: const EdgeInsets.only(top: 1),
                    child: Icon(
                      Icons.error_outline_rounded,
                      size: 20,
                      color: scheme.error,
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      error!,
                      key: const ValueKey<String>('detail-streams-error'),
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: scheme.onSurface,
                        height: 1.35,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerLeft,
                child: OutlinedButton.icon(
                  key: const ValueKey<String>('detail-streams-retry-button'),
                  onPressed: onRetry,
                  icon: const Icon(Icons.refresh, size: 18),
                  label: const Text('Повторить'),
                ),
              ),
            ],
          ),
        ),
      );
    }
    if (streams.isEmpty) {
      return OmniEmptyState(
        key: const ValueKey<String>('detail-streams-empty'),
        icon: Icons.stream_outlined,
        title: 'Потоки не найдены',
        subtitle:
            'Можно сгенерировать русские субтитры или озвучку по субтитрам '
            'либо выбрать другую серию.',
      );
    }
    final visible = visibleIndices(streams, filter).take(30).toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        if (streams.length > 1) ...<Widget>[
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              for (final entry in const <(String, String)>[
                ('all', 'Все'),
                ('ru', 'С RU'),
                ('torrent', 'Торренты'),
                ('online', 'Онлайн'),
              ])
                ChoiceChip(
                  key: ValueKey<String>('stream-filter-${entry.$1}'),
                  label: Text(entry.$2),
                  selected: filter == entry.$1,
                  onSelected: (_) => onFilterChanged(entry.$1),
                ),
            ],
          ),
          const SizedBox(height: 10),
        ],
        if (visible.isEmpty)
          Padding(
            key: const ValueKey<String>('detail-streams-filter-empty'),
            padding: const EdgeInsets.symmetric(vertical: 8),
            child: Text(
              'Нет потоков по выбранному фильтру',
              style: theme.textTheme.bodyMedium?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          )
        else
          for (final index in visible)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: _StreamCard(
                index: index,
                option: streams[index],
                canPlay: PlayableSourceView.canPlay(streams[index]),
                busy: resolving || playBusy,
                downloadsAvailable: downloadsAvailable,
                onPlay: () => onPlay(index),
                onDownload: () => onDownload(index),
                onCopy: () => onCopy(index),
                compact: compact,
                largeCards: largeCards,
              ),
            ),
      ],
    );
  }
}

/// Local playability check mirroring `PlayableSource.canPlay` without
/// depending on the player feature layer.
class PlayableSourceView {
  PlayableSourceView._();

  static bool _isDirectAddress(String raw) {
    final lower = raw.trim().toLowerCase();
    return lower.startsWith('http://') ||
        lower.startsWith('https://') ||
        lower.startsWith('udp://') ||
        lower.startsWith('rtp://');
  }

  static bool canPlay(StreamOption option) {
    if (option.isTorrent) {
      return option.magnetUri?.trim().isNotEmpty ?? false;
    }
    if (_isDirectAddress(option.playUrl)) return true;
    return option.fallbackUrls.any(_isDirectAddress);
  }
}

class _StreamCard extends StatelessWidget {
  const _StreamCard({
    required this.index,
    required this.option,
    required this.canPlay,
    required this.busy,
    required this.downloadsAvailable,
    required this.onPlay,
    required this.onDownload,
    required this.onCopy,
    required this.compact,
    required this.largeCards,
  });

  final int index;
  final StreamOption option;
  final bool canPlay;
  final bool busy;
  final bool downloadsAvailable;
  final VoidCallback onPlay;
  final VoidCallback onDownload;
  final VoidCallback onCopy;
  final bool compact;
  final bool largeCards;

  static String _sizeLabel(int bytes) {
    if (bytes <= 0) return '';
    const gb = 1024 * 1024 * 1024;
    const mb = 1024 * 1024;
    if (bytes >= gb) return '${(bytes / gb).toStringAsFixed(2)} ГБ';
    return '${(bytes / mb).toStringAsFixed(0)} МБ';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final provider = option.providerName.trim();
    final quality = option.quality.trim();
    final title = option.title.trim().isEmpty
        ? option.sourceId
        : option.title.trim();
    final size = _sizeLabel(option.sizeBytes);
    final copyValue = (option.magnetUri?.trim().isNotEmpty ?? false)
        ? option.magnetUri!.trim()
        : option.playUrl.trim();
    final separator = compact ? ' • ' : '  •  ';
    final subtitleParts = <String>[
      if (option.sourceType.trim().isNotEmpty) option.sourceType.trim(),
      if (option.seeders != null) 'сиды ${option.seeders}',
      if (size.isNotEmpty) size,
    ];
    return OmniGlassPanel(
      radius: OmniRadii.control,
      padding: EdgeInsets.all(compact ? 10 : (largeCards ? 16 : 12)),
      borderColor: scheme.outlineVariant.withValues(alpha: 0.42),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Expanded(
                child: Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: <Widget>[
                    Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 9,
                        vertical: 4,
                      ),
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topLeft,
                          end: Alignment.bottomRight,
                          colors: <Color>[
                            scheme.primary.withValues(alpha: 0.28),
                            scheme.secondary.withValues(alpha: 0.18),
                          ],
                        ),
                        borderRadius: BorderRadius.circular(OmniRadii.pill),
                        border: Border.all(
                          color: scheme.primary.withValues(alpha: 0.48),
                        ),
                      ),
                      child: Text(
                        provider.isEmpty ? 'Источник' : provider,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.labelSmall?.copyWith(
                          color: scheme.onSurface,
                          fontWeight: FontWeight.w800,
                          letterSpacing: 0.2,
                        ),
                      ),
                    ),
                    if (quality.isNotEmpty)
                      MetaBadge(
                        label: quality,
                        filled: true,
                        color: scheme.secondary,
                      ),
                  ],
                ),
              ),
              if (option.healthScore > 0)
                Padding(
                  padding: const EdgeInsets.only(left: 6, top: 2),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(
                        Icons.favorite_rounded,
                        size: 12,
                        color: palette.ratingStar,
                      ),
                      const SizedBox(width: 3),
                      Text(
                        option.healthScore.toStringAsFixed(0),
                        style: theme.textTheme.labelSmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            title,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.bodyMedium?.copyWith(
              fontWeight: FontWeight.w700,
              height: 1.3,
            ),
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 6,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: <Widget>[
              if (subtitleParts.isNotEmpty)
                Text(
                  subtitleParts.join(separator),
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              if (option.hasRuSubs)
                MetaBadge(
                  label: 'RU субтитры',
                  icon: Icons.subtitles_outlined,
                  color: scheme.tertiary,
                  filled: true,
                ),
              if (option.hasRuVoice)
                MetaBadge(
                  label: option.voiceStudio!.trim(),
                  icon: Icons.record_voice_over_outlined,
                  color: scheme.tertiary,
                  filled: true,
                ),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            alignment: WrapAlignment.end,
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: 4,
            runSpacing: 4,
            children: <Widget>[
              if (downloadsAvailable)
                IconButton(
                  key: ValueKey<String>('stream-download-$index'),
                  tooltip: 'Скачать для офлайна',
                  onPressed: canPlay && !busy ? onDownload : null,
                  icon: const Icon(
                    Icons.download_outlined,
                    size: OmniSizes.iconMd,
                  ),
                ),
              if (copyValue.isNotEmpty)
                IconButton(
                  key: ValueKey<String>('stream-copy-$index'),
                  tooltip: 'Копировать ссылку',
                  onPressed: onCopy,
                  icon: const Icon(Icons.copy_outlined, size: OmniSizes.iconMd),
                ),
              const SizedBox(width: 4),
              FilledButton.icon(
                key: ValueKey<String>('stream-play-$index'),
                onPressed: canPlay && !busy ? onPlay : null,
                icon: const Icon(Icons.play_arrow_rounded, size: 18),
                label: Text(canPlay ? 'Смотреть' : 'Нет ссылки'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
