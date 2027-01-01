import 'dart:async';

import 'package:material_ui/material_ui.dart';

import 'brand_mark.dart';
import 'theme.dart';

/// Full-screen TV screensaver overlay: gradient/backdrop background, logo,
/// clock and a hint that any key/click resumes. Purely presentational; the
/// idle timer and dismissal live in the shell.
class TvScreensaverOverlay extends StatefulWidget {
  const TvScreensaverOverlay({
    super.key,
    this.backdropUrl = '',
    this.clock,
    this.onDismiss,
  });

  /// Optional catalog backdrop shown dimmed behind the gradient.
  final String backdropUrl;

  /// Injectable clock for deterministic tests (defaults to [DateTime.now]).
  final DateTime Function()? clock;

  final VoidCallback? onDismiss;

  @override
  State<TvScreensaverOverlay> createState() => _TvScreensaverOverlayState();
}

class _TvScreensaverOverlayState extends State<TvScreensaverOverlay> {
  Timer? _tick;
  late DateTime _now;

  DateTime _readNow() => (widget.clock ?? DateTime.now)();

  @override
  void initState() {
    super.initState();
    _now = _readNow();
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!mounted) return;
      setState(() => _now = _readNow());
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    super.dispose();
  }

  static String _two(int value) => value.toString().padLeft(2, '0');

  String get _timeLabel => '${_two(_now.hour)}:${_two(_now.minute)}';

  String get _dateLabel => '${_two(_now.day)}.${_two(_now.month)}.${_now.year}';

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final darkPalette = OmniTheme.paletteFor(
      palette.accent,
      brightness: Brightness.dark,
    );
    final accentColor = palette.accent.darkPrimary;
    final backdrop = widget.backdropUrl.trim();
    final backdropCacheWidth =
        (MediaQuery.sizeOf(context).width *
                MediaQuery.devicePixelRatioOf(context))
            .round()
            .clamp(320, 1280);
    return Material(
      key: const ValueKey('tv-screensaver-overlay'),
      color: Colors.black,
      child: FocusScope(
        autofocus: true,
        child: Focus(
          autofocus: true,
          onKeyEvent: (_, _) {
            widget.onDismiss?.call();
            return KeyEventResult.handled;
          },
          child: Listener(
            behavior: HitTestBehavior.opaque,
            onPointerDown: (_) => widget.onDismiss?.call(),
            child: Stack(
              fit: StackFit.expand,
              children: [
                DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: [
                        darkPalette.ambientTop,
                        darkPalette.heroGradientStart,
                        darkPalette.ambientBottom,
                      ],
                    ),
                  ),
                ),
                if (backdrop.isNotEmpty)
                  Opacity(
                    opacity: 0.28,
                    child: Image.network(
                      backdrop,
                      fit: BoxFit.cover,
                      alignment: Alignment.center,
                      cacheWidth: backdropCacheWidth,
                      errorBuilder: (_, _, _) => const SizedBox.shrink(),
                    ),
                  ),
                IgnorePointer(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: RadialGradient(
                        center: const Alignment(0, -0.15),
                        radius: 0.95,
                        colors: [
                          darkPalette.ambientPrimaryGlow,
                          darkPalette.ambientPrimaryGlow.withValues(alpha: 0),
                        ],
                      ),
                    ),
                  ),
                ),
                const DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: RadialGradient(
                      center: Alignment.center,
                      radius: 1.1,
                      colors: [Color(0x22000000), Color(0xDD000000)],
                    ),
                  ),
                ),
                SafeArea(
                  child: Center(
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 32),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          OmniBrandMark(size: 88),
                          const SizedBox(height: 14),
                          Text(
                            'OmniCinema',
                            style: theme.textTheme.headlineMedium?.copyWith(
                              color: Colors.white,
                              fontWeight: FontWeight.w800,
                              letterSpacing: 1.2,
                            ),
                          ),
                          const SizedBox(height: 10),
                          Container(
                            width: 104,
                            height: 3,
                            decoration: BoxDecoration(
                              borderRadius: BorderRadius.circular(2),
                              gradient: LinearGradient(
                                colors: [
                                  accentColor.withValues(alpha: 0),
                                  accentColor,
                                  accentColor.withValues(alpha: 0),
                                ],
                              ),
                            ),
                          ),
                          const SizedBox(height: 24),
                          Text(
                            _timeLabel,
                            key: const ValueKey('tv-screensaver-clock'),
                            style: theme.textTheme.displayLarge?.copyWith(
                              color: Colors.white,
                              fontWeight: FontWeight.w300,
                              fontSize: 84,
                              height: 1.0,
                              fontFeatures: const [
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                          const SizedBox(height: 6),
                          Text(
                            _dateLabel,
                            style: theme.textTheme.titleMedium?.copyWith(
                              color: Colors.white70,
                              fontWeight: FontWeight.w500,
                            ),
                          ),
                          const SizedBox(height: 36),
                          Text(
                            'Нажмите любую кнопку, чтобы продолжить',
                            textAlign: TextAlign.center,
                            style: theme.textTheme.titleMedium?.copyWith(
                              color: Colors.white70,
                            ),
                          ),
                        ],
                      ),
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
