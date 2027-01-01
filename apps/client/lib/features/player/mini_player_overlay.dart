import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../ui/ambient_background.dart';
import '../../ui/design_tokens.dart';
import 'mini_player_controller.dart';
import 'playback_backend.dart';
import 'player_controller.dart';

/// Compact "mini player" card shown above the app shell while playback
/// continues in the background after the full-screen player was minimized.
///
/// Renders the live video surface of the attached [PlayerController] (or a
/// poster/gradient fallback while it opens or buffers), title, play/pause,
/// progress and expand/close actions. Renders nothing when no controller is
/// attached.
// Адаптировано из fladder/lib/screens/video_player/components/video_player_subtitle_offset_indicator.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
class MiniPlayerOverlay extends StatelessWidget {
  const MiniPlayerOverlay({
    super.key,
    required this.controller,
    required this.onExpand,
    this.onClose,
  });

  final MiniPlayerController controller;

  /// Called when the user taps the card or the expand button.
  final VoidCallback onExpand;

  /// Optional close hook; the attached player controller is still disposed.
  final VoidCallback? onClose;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: controller,
      builder: (context, _) {
        final player = controller.controller;
        if (player == null) return const SizedBox.shrink();
        return ListenableBuilder(
          listenable: player,
          builder: (context, _) => _buildCard(context, player),
        );
      },
    );
  }

  Widget _buildCard(BuildContext context, PlayerController player) {
    final theme = Theme.of(context);
    final screenWidth = MediaQuery.maybeSizeOf(context)?.width ?? 800;
    final compact = screenWidth < OmniBreakpoints.mobile;
    final card = Semantics(
      container: true,
      label: 'Мини-плеер',
      child: GestureDetector(
        behavior: HitTestBehavior.translucent,
        onTap: onExpand,
        child: OmniGlassPanel(
          key: const ValueKey('mini-player-overlay'),
          radius: OmniRadii.control,
          padding: EdgeInsets.zero,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              _buildVideoArea(context, player),
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 8, 6, 0),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        player.card?.title ?? '',
                        key: const ValueKey('mini-player-title'),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    IconButton(
                      key: const ValueKey('mini-player-toggle'),
                      tooltip: player.playing ? 'Пауза' : 'Смотреть',
                      onPressed: () => unawaited(player.togglePlay()),
                      icon: Icon(
                        player.playing
                            ? Icons.pause_rounded
                            : Icons.play_arrow_rounded,
                      ),
                    ),
                  ],
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 0, 12, 10),
                child: Row(
                  children: [
                    Text(
                      formatPlaybackTime(player.position),
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                    Expanded(
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 8),
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(2),
                          child: LinearProgressIndicator(
                            key: const ValueKey('mini-player-progress'),
                            value: _progressValue(player),
                            minHeight: 4,
                            backgroundColor: theme.colorScheme.onSurface
                                .withValues(alpha: 0.16),
                          ),
                        ),
                      ),
                    ),
                    Text(
                      formatPlaybackTime(player.duration),
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
    return SafeArea(
      top: false,
      child: Align(
        alignment: Alignment.bottomRight,
        child: Padding(
          padding: EdgeInsets.all(compact ? 8 : 16),
          child: SizedBox(width: compact ? double.infinity : 320, child: card),
        ),
      ),
    );
  }

  Widget _buildVideoArea(BuildContext context, PlayerController player) {
    return Stack(
      children: [
        AspectRatio(
          aspectRatio: 16 / 9,
          child: ClipRRect(
            borderRadius: const BorderRadius.vertical(
              top: Radius.circular(OmniRadii.control),
            ),
            child: ColoredBox(
              color: Colors.black,
              child: _buildSurface(context, player),
            ),
          ),
        ),
        Positioned(
          top: 2,
          right: 2,
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              IconButton(
                key: const ValueKey('mini-player-expand'),
                tooltip: 'Развернуть',
                onPressed: onExpand,
                icon: const Icon(Icons.open_in_full, size: 18),
                color: Colors.white,
                style: IconButton.styleFrom(backgroundColor: Colors.black45),
              ),
              IconButton(
                key: const ValueKey('mini-player-close'),
                tooltip: 'Закрыть мини-плеер',
                onPressed: () {
                  onClose?.call();
                  controller.close();
                },
                icon: const Icon(Icons.close, size: 18),
                color: Colors.white,
                style: IconButton.styleFrom(backgroundColor: Colors.black45),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildSurface(BuildContext context, PlayerController player) {
    final backend = player.safeVideoBackend;
    if (backend != null && !player.buffering && !player.preparing) {
      return backend.buildVideoSurface(context);
    }
    return _buildFallback(context, player);
  }

  Widget _buildFallback(BuildContext context, PlayerController player) {
    final theme = Theme.of(context);
    final card = player.card;
    final gradient = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: [
        theme.colorScheme.primary.withValues(alpha: 0.35),
        theme.colorScheme.surfaceContainerHighest.withValues(alpha: 0.9),
      ],
    );
    return Stack(
      fit: StackFit.expand,
      children: [
        DecoratedBox(decoration: BoxDecoration(gradient: gradient)),
        if (card != null && card.hasPoster)
          Image.network(
            card.posterUrl,
            fit: BoxFit.cover,
            cacheWidth: (320 * MediaQuery.devicePixelRatioOf(context))
                .round()
                .clamp(320, 1280),
            errorBuilder: (_, _, _) => const SizedBox.shrink(),
          ),
        Center(
          child: Icon(
            Icons.movie_outlined,
            size: 36,
            color: theme.colorScheme.onSurface.withValues(alpha: 0.72),
          ),
        ),
      ],
    );
  }

  double? _progressValue(PlayerController player) {
    final total = player.duration.inMilliseconds;
    if (total <= 0) return 0;
    final position = player.position.inMilliseconds;
    return (position / total).clamp(0.0, 1.0);
  }
}
