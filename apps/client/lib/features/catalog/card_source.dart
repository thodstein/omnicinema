import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';

/// Origin catalog/source of a [MediaCard] derived from its stable id prefix
/// (`youtube:abc`, `vkvideo:123`, `yts:1`, `tmdb:42`, ...).
///
/// Cards from aggregator/manifest providers (`yts`, `tmdb`, `kodik`, ...) have
/// no dedicated entry and return `null` so the UI shows no source badge.
@immutable
class CardSource {
  const CardSource({required this.id, required this.label, required this.icon});

  /// Lower-case id prefix before the first `:`.
  final String id;

  /// Russian display label of the source.
  final String label;

  /// Icon used by the source badge/chip.
  final IconData icon;

  static const CardSource vkVideo = CardSource(
    id: 'vkvideo',
    label: 'VK Видео',
    icon: Icons.ondemand_video,
  );
  static const CardSource okRu = CardSource(
    id: 'okru',
    label: 'OK.ru',
    icon: Icons.play_circle_outline,
  );
  static const CardSource peerTube = CardSource(
    id: 'peertube',
    label: 'PeerTube',
    icon: Icons.public,
  );
  static const CardSource ruTube = CardSource(
    id: 'rutube',
    label: 'RuTube',
    icon: Icons.live_tv_outlined,
  );
  static const CardSource youTube = CardSource(
    id: 'youtube',
    label: 'YouTube',
    icon: Icons.smart_display,
  );
  static const CardSource ivi = CardSource(
    id: 'ivi',
    label: 'IVI',
    icon: Icons.tv,
  );
  static const CardSource omdb = CardSource(
    id: 'omdb',
    label: 'OMDb',
    icon: Icons.movie_outlined,
  );
  static const CardSource poiskKino = CardSource(
    id: 'poiskkino',
    label: 'PoiskKino',
    icon: Icons.search,
  );
  static const CardSource dailyMotion = CardSource(
    id: 'dailymotion',
    label: 'Dailymotion',
    icon: Icons.video_library_outlined,
  );

  /// Registry in display order.
  static const List<CardSource> all = <CardSource>[
    vkVideo,
    okRu,
    peerTube,
    ruTube,
    youTube,
    ivi,
    omdb,
    poiskKino,
    dailyMotion,
  ];

  /// Resolves the source by the prefix of a [MediaCard.id] before `:`.
  /// Returns `null` for unknown/missing prefixes.
  static CardSource? forId(String mediaId) {
    final trimmed = mediaId.trim();
    final colon = trimmed.indexOf(':');
    if (colon <= 0) return null;
    final prefix = trimmed.substring(0, colon).trim().toLowerCase();
    for (final source in all) {
      if (source.id == prefix) return source;
    }
    return null;
  }

  /// Convenience wrapper around [forId] for [card].
  static CardSource? forCard(MediaCard card) => forId(card.id);

  /// Badge accent color derived from the active theme (never hardcoded).
  Color color(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    switch (id) {
      case 'vkvideo':
      case 'rutube':
      case 'omdb':
        return scheme.secondary;
      case 'ivi':
      case 'dailymotion':
      case 'youtube':
        return scheme.tertiary;
      case 'okru':
      case 'peertube':
      case 'poiskkino':
      default:
        return scheme.primary;
    }
  }

  @override
  int get hashCode => id.hashCode;

  @override
  bool operator ==(Object other) => other is CardSource && other.id == id;

  @override
  String toString() => 'CardSource($id, $label)';
}
