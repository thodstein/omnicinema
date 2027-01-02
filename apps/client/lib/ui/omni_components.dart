import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'hero_trailer.dart';
import 'theme.dart';

/// Uppercase accent label ("ПРЕМЬЕРА", "ТРЕНДЫ НЕДЕЛИ") with a short accent
/// rule or a leading icon. Rendered with [OmniTheme.overlineStyle].
class OmniEyebrow extends StatelessWidget {
  const OmniEyebrow({super.key, required this.text, this.icon, this.color});

  /// Source text; converted to upper case for the cinematic kicker look.
  final String text;

  /// Optional leading icon instead of the accent rule.
  final IconData? icon;

  /// Optional color override (defaults to `colorScheme.primary`).
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final tint = color ?? theme.colorScheme.primary;
    final style = OmniTheme.overlineStyle(context, color: tint);
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        if (icon != null) ...<Widget>[
          Icon(icon, size: 14, color: tint),
          const SizedBox(width: 6),
        ] else ...<Widget>[
          Container(
            width: 14,
            height: 2,
            margin: const EdgeInsets.only(right: 8),
            decoration: BoxDecoration(
              color: tint,
              borderRadius: BorderRadius.circular(OmniRadii.pill),
            ),
          ),
        ],
        Flexible(
          child: Text(
            text.toUpperCase(),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: style,
          ),
        ),
      ],
    );
  }
}

/// Gradient pill primary action of the Aurora design system (primary →
/// sheen with a subtle glow). Text is constrained with an ellipsis so it
/// never overflows narrow 320 px layouts.
class OmniPillButton extends StatelessWidget {
  const OmniPillButton({
    super.key,
    required this.label,
    this.icon,
    this.onPressed,
    this.compact = false,
    this.autofocus = false,
    this.focusNode,
  });

  final String label;
  final IconData? icon;
  final VoidCallback? onPressed;

  /// Tighter horizontal padding for dense hero / card rows.
  final bool compact;

  /// Requests keyboard/D-Pad focus as soon as the button appears (TV primary
  /// actions).
  final bool autofocus;

  /// Optional external focus node (the TV hero keeps its "Смотреть" focus
  /// across slide switches).
  final FocusNode? focusNode;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return FilledButton(
      onPressed: onPressed,
      autofocus: autofocus,
      focusNode: focusNode,
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
        padding: WidgetStatePropertyAll<EdgeInsetsGeometry>(
          EdgeInsets.symmetric(
            horizontal: compact ? 14 : 20,
            vertical: compact ? 10 : 12,
          ),
        ),
        shape: const WidgetStatePropertyAll<OutlinedBorder>(StadiumBorder()),
        textStyle: WidgetStatePropertyAll<TextStyle?>(
          theme.textTheme.labelLarge,
        ),
        foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return scheme.onSurface.withValues(alpha: 0.42);
          }
          return scheme.onPrimary;
        }),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (icon != null) ...<Widget>[
            Icon(icon, size: 19),
            const SizedBox(width: 6),
          ],
          Flexible(
            child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis),
          ),
        ],
      ),
    );
  }
}

/// Translucent glass pill secondary action. Set [onDark] when the button
/// sits over artwork (hero carousels, players) so labels stay white on the
/// dark gradient scrim instead of following the light-theme ink.
class OmniGlassButton extends StatelessWidget {
  const OmniGlassButton({
    super.key,
    required this.label,
    this.icon,
    this.onPressed,
    this.onDark = false,
    this.compact = false,
    this.autofocus = false,
  });

  final String label;
  final IconData? icon;
  final VoidCallback? onPressed;

  /// Forces white-on-glass colors for buttons drawn over dark artwork.
  final bool onDark;

  /// Tighter horizontal padding for dense hero / card rows.
  final bool compact;

  /// Requests keyboard/D-Pad focus as soon as the button appears (TV primary
  /// actions).
  final bool autofocus;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final foreground = onDark ? Colors.white : scheme.primary;
    final fill = onDark
        ? Colors.white.withValues(alpha: 0.14)
        : scheme.surfaceContainerHigh.withValues(alpha: 0.62);
    final idleSide = BorderSide(
      color: onDark
          ? Colors.white.withValues(alpha: 0.34)
          : scheme.primary.withValues(alpha: 0.38),
      width: 1,
    );
    return OutlinedButton(
      onPressed: onPressed,
      autofocus: autofocus,
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll<Size>(Size(48, 44)),
        padding: WidgetStatePropertyAll<EdgeInsetsGeometry>(
          EdgeInsets.symmetric(
            horizontal: compact ? 14 : 18,
            vertical: compact ? 10 : 12,
          ),
        ),
        shape: const WidgetStatePropertyAll<OutlinedBorder>(StadiumBorder()),
        textStyle: WidgetStatePropertyAll<TextStyle?>(
          theme.textTheme.labelLarge,
        ),
        elevation: const WidgetStatePropertyAll<double>(0),
        foregroundColor: WidgetStateProperty.resolveWith<Color?>((states) {
          if (states.contains(WidgetState.disabled)) {
            return foreground.withValues(alpha: 0.42);
          }
          return foreground;
        }),
        backgroundBuilder: (context, states, child) {
          if (states.contains(WidgetState.disabled)) {
            return child ?? const SizedBox.shrink();
          }
          return Ink(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: <Color>[
                  fill,
                  fill.withValues(alpha: (fill.a * 0.55).clamp(0.0, 1.0)),
                ],
              ),
              borderRadius: BorderRadius.circular(OmniRadii.pill),
            ),
            child: child ?? const SizedBox.shrink(),
          );
        },
        overlayColor: WidgetStateProperty.resolveWith<Color?>((states) {
          final base = onDark ? Colors.white : scheme.primary;
          if (states.contains(WidgetState.pressed)) {
            return base.withValues(alpha: 0.20);
          }
          if (states.contains(WidgetState.hovered)) {
            return base.withValues(alpha: 0.10);
          }
          if (states.contains(WidgetState.focused)) {
            return base.withValues(alpha: 0.14);
          }
          return null;
        }),
        side: WidgetStateProperty.resolveWith<BorderSide>((states) {
          if (states.contains(WidgetState.focused)) {
            return BorderSide(
              color: palette.focusRing,
              width: OmniSizes.focusRingWidth,
            );
          }
          return idleSide;
        }),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (icon != null) ...<Widget>[
            Icon(icon, size: 19),
            const SizedBox(width: 6),
          ],
          Flexible(
            child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis),
          ),
        ],
      ),
    );
  }
}

/// Cinematic full-bleed spotlight carousel for the Home screen: Ken Burns
/// backdrop, dual scrims, kicker, title, meta row, synopsis, gradient
/// "Смотреть" and glass "Подробнее" actions, round bookmark, auto-advance
/// timer, animated indicators with a counter, desktop chevrons and D-Pad
/// left/right navigation.
///
/// On the TV build ([AppConfig.isTvVariant]) decorative motion is dropped
/// without changing the layout: the backdrop is static (frozen Ken Burns
/// scale, no blur filter, cache-sized decodes) and the auto-advance timer is
/// never scheduled — a low-RAM Android TV box would otherwise re-rasterise
/// the whole hero every frame while sitting on the home screen.
class SpotlightHero extends StatefulWidget {
  const SpotlightHero({
    super.key,
    required this.slides,
    required this.index,
    required this.onIndexChanged,
    required this.onPlay,
    required this.onDetails,
    this.onBookmark,
    this.isBookmarked,
    this.autoAdvance = OmniMotion.heroSlide,
    this.autoAdvanceEnabled = true,
    this.autofocusPrimaryAction = false,
    this.tvOptimized,
    this.trailer,
  });

  /// Slides to showcase; an empty list collapses to a zero-size box.
  final List<MediaCard> slides;

  /// Active slide index (clamped into range).
  final int index;

  /// Called when a timer tick, chevron, indicator or D-Pad key changes slide.
  final ValueChanged<int> onIndexChanged;

  /// Invoked by the "Смотреть" action.
  final Future<void> Function(MediaCard) onPlay;

  /// Invoked by the "Подробнее" action.
  final Future<void> Function(MediaCard) onDetails;

  /// Optional bookmark toggle; the round button is disabled when null.
  final Future<void> Function(MediaCard)? onBookmark;

  /// Whether the current card is bookmarked (renders a filled bookmark).
  final bool Function(MediaCard)? isBookmarked;

  /// Dwell time before advancing to the next slide.
  final Duration autoAdvance;

  /// When false the timer is paused (e.g. reduced motion, focusing actions).
  final bool autoAdvanceEnabled;

  /// When true the "Смотреть" primary action receives focus as soon as the
  /// hero appears and keeps focus across slide changes (TV D-Pad navigation).
  final bool autofocusPrimaryAction;

  /// Overrides the low-power TV rendering decision for tests; when null the
  /// build variant decides ([AppConfig.isTvVariant]).
  final bool? tvOptimized;

  /// Muted looping trailer preview shown above the backdrop for the active
  /// slide once the backend is ready.
  ///
  /// The TV build ([AppConfig.isTvVariant] / [OmniTheme.lowPower] / [tvOptimized])
  /// never touches this controller: the resolver is not called and the poster
  /// stays untouched so the economy profile keeps its zero-animation and
  /// zero-video-decode workload.
  final HeroTrailerController? trailer;

  @override
  State<SpotlightHero> createState() => _SpotlightHeroState();
}

class _SpotlightHeroState extends State<SpotlightHero> {
  Timer? _autoTimer;
  final FocusNode _focusNode = FocusNode(debugLabel: 'SpotlightHero');
  final FocusNode _playFocusNode = FocusNode(debugLabel: 'SpotlightHeroPlay');
  bool _restorePlayFocus = false;

  int get _count => widget.slides.length;

  int get _currentIndex =>
      widget.slides.isEmpty ? 0 : widget.index.clamp(0, _count - 1);

  /// Low-power TV rendering: static backdrop, no blur, no auto-advance.
  bool get _tvOptimized => widget.tvOptimized ?? AppConfig.isTvVariant;

  /// Hard economy gate for the hero trailer: the TV build never starts a
  /// second video decoder behind the carousel.
  bool get _trailerBlocked =>
      _tvOptimized || AppConfig.isTvVariant || OmniTheme.lowPower();

  @override
  void initState() {
    super.initState();
    _scheduleAutoAdvance();
    _scheduleInitialPlayFocus();
    _syncTrailer();
  }

  @override
  void didUpdateWidget(covariant SpotlightHero oldWidget) {
    super.didUpdateWidget(oldWidget);
    final slidesChanged = !_sameSlides(oldWidget.slides, widget.slides);
    final indexChanged = oldWidget.index != widget.index;
    final configChanged =
        oldWidget.autoAdvance != widget.autoAdvance ||
        oldWidget.autoAdvanceEnabled != widget.autoAdvanceEnabled ||
        oldWidget.tvOptimized != widget.tvOptimized ||
        oldWidget.autofocusPrimaryAction != widget.autofocusPrimaryAction;
    if (slidesChanged || indexChanged || configChanged) {
      _scheduleAutoAdvance();
    }
    if (oldWidget.trailer != widget.trailer && oldWidget.trailer != null) {
      unawaited(oldWidget.trailer!.selectCard(null));
    }
    if (slidesChanged ||
        indexChanged ||
        oldWidget.trailer != widget.trailer ||
        oldWidget.tvOptimized != widget.tvOptimized) {
      _syncTrailer();
    }
    // The hero can appear after the catalog has loaded: take the initial TV
    // focus when the first slide arrives and nothing else owns focus yet.
    if (widget.slides.isNotEmpty &&
        (oldWidget.slides.isEmpty ||
            (!oldWidget.autofocusPrimaryAction &&
                widget.autofocusPrimaryAction))) {
      _scheduleInitialPlayFocus();
    }
  }

  /// Requests focus on the primary "Смотреть" action once after the first
  /// frame, but never steals focus from an element the user already moved to
  /// (a sidebar tab, a shelf card, a dialog…).
  void _scheduleInitialPlayFocus() {
    if (!widget.autofocusPrimaryAction) return;
    WidgetsBinding.instance.addPostFrameCallback((_) => _requestPlayFocus());
  }

  void _requestPlayFocus() {
    if (!mounted || !widget.autofocusPrimaryAction || widget.slides.isEmpty) {
      return;
    }
    if (_focusNode.hasFocus || _playFocusNode.hasFocus) return;
    final primary = FocusManager.instance.primaryFocus;
    final context = primary?.context;
    // Leave focus alone only when a real interactive control owns it (a
    // button, card, field…). Scope nodes and plain scroll containers do not
    // count, so the hero can claim the initial focus after a late load.
    if (context != null && _isInteractiveFocusContext(context)) return;
    if (_playFocusNode.canRequestFocus) _playFocusNode.requestFocus();
    // On a 720p TV the header can push the hero below the fold: scroll the
    // primary action into view so the initial focus is actually visible.
    final focusContext = _playFocusNode.context;
    if (focusContext != null) {
      unawaited(
        Scrollable.ensureVisible(
          focusContext,
          alignment: 0.35,
          duration: const Duration(milliseconds: 220),
          curve: Curves.easeOut,
        ),
      );
    }
  }

  static bool _isInteractiveFocusContext(BuildContext context) {
    if (context.findAncestorWidgetOfExactType<InkWell>() != null) return true;
    if (context.findAncestorWidgetOfExactType<ButtonStyleButton>() != null) {
      return true;
    }
    if (context.findAncestorWidgetOfExactType<IconButton>() != null) {
      return true;
    }
    if (context.findAncestorWidgetOfExactType<EditableText>() != null) {
      return true;
    }
    return false;
  }

  /// Keeps the trailer controller in sync with the active slide.
  ///
  /// On the TV / low-power profile the selection is explicitly cleared and the
  /// resolver is never invoked (hard gate, even if a controller was injected).
  void _syncTrailer() {
    final trailer = widget.trailer;
    if (trailer == null) return;
    if (_trailerBlocked || widget.slides.isEmpty) {
      unawaited(trailer.selectCard(null));
      return;
    }
    unawaited(trailer.selectCard(widget.slides[_currentIndex]));
  }

  @override
  void dispose() {
    _autoTimer?.cancel();
    _autoTimer = null;
    widget.trailer?.selectCard(null);
    _focusNode.dispose();
    _playFocusNode.dispose();
    super.dispose();
  }

  static bool _sameSlides(List<MediaCard> a, List<MediaCard> b) {
    if (identical(a, b)) return true;
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (a[i].id != b[i].id) return false;
    }
    return true;
  }

  void _scheduleAutoAdvance() {
    _autoTimer?.cancel();
    _autoTimer = null;
    // TV builds never auto-advance: re-rasterising the hero on a timer keeps
    // a low-RAM Android TV box busy while the user is just looking at Home.
    if (_tvOptimized || !widget.autoAdvanceEnabled || _count <= 1) return;
    if (widget.autoAdvance <= Duration.zero) return;
    _autoTimer = Timer(widget.autoAdvance, _handleAutoAdvance);
  }

  void _handleAutoAdvance() {
    _autoTimer = null;
    if (!mounted || _tvOptimized || !widget.autoAdvanceEnabled || _count <= 1) {
      return;
    }
    final next = (_currentIndex + 1) % _count;
    _emitIndexChange(next);
    _scheduleAutoAdvance();
  }

  /// Notifies the parent and keeps D-Pad focus inside the carousel when the
  /// slide switch rebuilds the per-slide action buttons.
  ///
  /// With [SpotlightHero.autofocusPrimaryAction] the rebuilt "Смотреть" button
  /// of the new slide takes focus; otherwise focus falls back to the hero
  /// container node (keyboard/desktop behaviour).
  void _emitIndexChange(int next) {
    final hadFocus = _focusNode.hasFocus;
    final keepPlayFocus = hadFocus && widget.autofocusPrimaryAction;
    widget.onIndexChanged(next);
    if (!hadFocus) return;
    if (keepPlayFocus) _restorePlayFocus = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (_restorePlayFocus) {
        _restorePlayFocus = false;
        if (!_playFocusNode.hasFocus && _playFocusNode.canRequestFocus) {
          _playFocusNode.requestFocus();
        }
        return;
      }
      if (!_focusNode.hasFocus) {
        _focusNode.requestFocus();
      }
    });
  }

  void _goTo(int target) {
    if (_count <= 1) return;
    final normalized = ((target % _count) + _count) % _count;
    _emitIndexChange(normalized);
    _scheduleAutoAdvance();
  }

  KeyEventResult _onKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (_count <= 1) return KeyEventResult.ignored;
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      _goTo(_currentIndex - 1);
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight) {
      _goTo(_currentIndex + 1);
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  static double _heroHeight(double width) {
    if (width >= 1600) return 460;
    if (width >= 800) return 380;
    final aspectHeight = width / OmniSizes.landscapeAspect;
    return math.max(260.0, math.min(aspectHeight * 1.45, 340.0));
  }

  @override
  Widget build(BuildContext context) {
    if (widget.slides.isEmpty) return const SizedBox.shrink();
    return LayoutBuilder(
      builder: (context, constraints) {
        final viewWidth = MediaQuery.sizeOf(context).width;
        final bounded = constraints.maxWidth.isFinite;
        final width = bounded ? constraints.maxWidth : viewWidth;
        final height = _heroHeight(width);
        final card = widget.slides[_currentIndex];
        final compact = width < OmniBreakpoints.mobile;
        final showChevrons = width >= OmniBreakpoints.tablet && _count > 1;
        final bookmarked = widget.isBookmarked?.call(card) ?? false;
        final contentMaxWidth = compact ? width - 32 : 640.0;

        return Focus(
          focusNode: _focusNode,
          canRequestFocus: true,
          skipTraversal: true,
          onKeyEvent: _onKeyEvent,
          child: ClipRRect(
            borderRadius: BorderRadius.circular(OmniTheme.heroRadius),
            child: SizedBox(
              width: bounded ? double.infinity : width,
              height: height,
              child: Stack(
                fit: StackFit.expand,
                children: <Widget>[
                  AnimatedSwitcher(
                    duration: OmniMotion.slow,
                    switchInCurve: OmniMotion.standard,
                    switchOutCurve: Curves.easeIn,
                    child: KeyedSubtree(
                      key: ValueKey<String>('spotlight-slide-${card.id}'),
                      child: _KenBurnsBackdrop(
                        card: card,
                        width: width,
                        height: height,
                        tvOptimized: _tvOptimized,
                      ),
                    ),
                  ),
                  if (!_trailerBlocked && widget.trailer != null)
                    Positioned.fill(
                      child: IgnorePointer(
                        child: ListenableBuilder(
                          listenable: widget.trailer!,
                          builder: (context, _) {
                            final trailer = widget.trailer;
                            if (trailer == null ||
                                !trailer.hasActiveTrailerFor(card.id)) {
                              return const SizedBox.shrink();
                            }
                            return KeyedSubtree(
                              key: const ValueKey<String>(
                                'hero-trailer-surface',
                              ),
                              child: ClipRRect(
                                borderRadius: BorderRadius.circular(
                                  OmniTheme.heroRadius,
                                ),
                                child: _HeroTrailerFade(
                                  animate: !_tvOptimized,
                                  child: trailer.buildSurface(context),
                                ),
                              ),
                            );
                          },
                        ),
                      ),
                    ),
                  const IgnorePointer(
                    child: DecoratedBox(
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
                  ),
                  const IgnorePointer(
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: <Color>[
                            Color(0x7305060B),
                            Color(0x0005060B),
                            Color(0xEB05060B),
                          ],
                          stops: <double>[0.0, 0.36, 1.0],
                        ),
                      ),
                    ),
                  ),
                  Positioned.fill(
                    child: Padding(
                      padding: EdgeInsets.fromLTRB(
                        compact ? 16 : 28,
                        compact ? 14 : 22,
                        compact ? 16 : 28,
                        compact ? 12 : 18,
                      ),
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.end,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          ConstrainedBox(
                            constraints: BoxConstraints(
                              maxWidth: contentMaxWidth,
                            ),
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                const OmniEyebrow(
                                  text: 'Премьера',
                                  color: Color(0xFFFFC46B),
                                ),
                                SizedBox(height: compact ? 6 : 10),
                                Semantics(
                                  header: true,
                                  child: Text(
                                    card.title,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: Colors.white,
                                      fontSize: compact
                                          ? 24
                                          : (width >= 1600 ? 46 : 38),
                                      fontWeight: FontWeight.w900,
                                      height: 1.06,
                                      letterSpacing: -0.8,
                                      shadows: const <Shadow>[
                                        Shadow(
                                          color: Color(0x99000000),
                                          blurRadius: 16,
                                          offset: Offset(0, 2),
                                        ),
                                      ],
                                    ),
                                  ),
                                ),
                                const SizedBox(height: 8),
                                _SpotlightMeta(card: card, compact: compact),
                                if (card.overview
                                    .trim()
                                    .isNotEmpty) ...<Widget>[
                                  const SizedBox(height: 8),
                                  Text(
                                    card.overview.trim(),
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: Colors.white.withValues(
                                        alpha: 0.84,
                                      ),
                                      fontSize: compact ? 12.5 : 14,
                                      height: 1.4,
                                      fontWeight: FontWeight.w400,
                                    ),
                                  ),
                                ],
                                SizedBox(height: compact ? 10 : 16),
                                ConstrainedBox(
                                  constraints: const BoxConstraints(
                                    maxWidth: 420,
                                  ),
                                  child: Row(
                                    mainAxisSize: MainAxisSize.min,
                                    children: <Widget>[
                                      Flexible(
                                        child: OmniPillButton(
                                          key: ValueKey<String>(
                                            'spotlight-play-${card.id}',
                                          ),
                                          label: 'Смотреть',
                                          icon: Icons.play_arrow_rounded,
                                          compact: compact,
                                          autofocus:
                                              widget.autofocusPrimaryAction,
                                          focusNode:
                                              widget.autofocusPrimaryAction
                                              ? _playFocusNode
                                              : null,
                                          onPressed: () {
                                            widget.onPlay(card);
                                          },
                                        ),
                                      ),
                                      const SizedBox(width: 10),
                                      Flexible(
                                        child: OmniGlassButton(
                                          key: ValueKey<String>(
                                            'spotlight-details-${card.id}',
                                          ),
                                          label: 'Подробнее',
                                          icon: Icons.info_outline_rounded,
                                          onDark: true,
                                          compact: compact,
                                          onPressed: () {
                                            widget.onDetails(card);
                                          },
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ],
                            ),
                          ),
                          SizedBox(height: compact ? 8 : 12),
                          Row(
                            children: <Widget>[
                              Expanded(
                                child: ClipRect(
                                  child: SingleChildScrollView(
                                    scrollDirection: Axis.horizontal,
                                    physics:
                                        const NeverScrollableScrollPhysics(),
                                    child: Row(
                                      children: <Widget>[
                                        for (var i = 0; i < _count; i++)
                                          AnimatedContainer(
                                            key: ValueKey<String>(
                                              'spotlight-indicator-$i',
                                            ),
                                            duration: OmniMotion.medium,
                                            curve: OmniMotion.standard,
                                            width: i == _currentIndex ? 26 : 10,
                                            height: 4,
                                            margin: const EdgeInsets.only(
                                              right: 6,
                                            ),
                                            decoration: BoxDecoration(
                                              color: i == _currentIndex
                                                  ? Colors.white
                                                  : Colors.white.withValues(
                                                      alpha: 0.38,
                                                    ),
                                              borderRadius:
                                                  BorderRadius.circular(
                                                    OmniRadii.pill,
                                                  ),
                                            ),
                                          ),
                                      ],
                                    ),
                                  ),
                                ),
                              ),
                              const SizedBox(width: 10),
                              Text(
                                '${_currentIndex + 1} / $_count',
                                style: TextStyle(
                                  color: Colors.white.withValues(alpha: 0.82),
                                  fontSize: 11,
                                  fontWeight: FontWeight.w700,
                                  letterSpacing: 0.4,
                                  fontFeatures: const <FontFeature>[
                                    FontFeature.tabularFigures(),
                                  ],
                                ),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                  Positioned(
                    top: 12,
                    right: 12,
                    child: IconButton(
                      key: const ValueKey<String>('spotlight-bookmark-button'),
                      tooltip: bookmarked
                          ? 'Убрать из избранного'
                          : 'В избранное',
                      onPressed: widget.onBookmark == null
                          ? null
                          : () {
                              widget.onBookmark!(card);
                            },
                      icon: Icon(
                        bookmarked
                            ? Icons.bookmark_rounded
                            : Icons.bookmark_border_rounded,
                      ),
                      style: IconButton.styleFrom(
                        foregroundColor: Colors.white,
                        disabledForegroundColor: Colors.white38,
                        backgroundColor: const Color(0x8C05060B),
                        hoverColor: Colors.white.withValues(alpha: 0.16),
                        minimumSize: const Size(48, 48),
                        shape: const CircleBorder(),
                        side: BorderSide(
                          color: Colors.white.withValues(alpha: 0.24),
                        ),
                      ),
                    ),
                  ),
                  if (showChevrons) ...<Widget>[
                    Positioned(
                      left: 10,
                      top: 0,
                      bottom: 0,
                      child: Center(
                        child: _SpotlightChevron(
                          key: const ValueKey<String>('spotlight-prev'),
                          icon: Icons.chevron_left_rounded,
                          tooltip: 'Предыдущий слайд',
                          onTap: () => _goTo(_currentIndex - 1),
                        ),
                      ),
                    ),
                    Positioned(
                      right: 10,
                      top: 0,
                      bottom: 0,
                      child: Center(
                        child: _SpotlightChevron(
                          key: const ValueKey<String>('spotlight-next'),
                          icon: Icons.chevron_right_rounded,
                          tooltip: 'Следующий слайд',
                          onTap: () => _goTo(_currentIndex + 1),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

/// Subtle fade-in of the muted hero trailer over the poster backdrop.
class _HeroTrailerFade extends StatelessWidget {
  const _HeroTrailerFade({required this.animate, required this.child});

  final bool animate;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    if (!animate) return child;
    return TweenAnimationBuilder<double>(
      tween: Tween<double>(begin: 0, end: 1),
      duration: const Duration(milliseconds: 420),
      curve: Curves.easeOut,
      builder: (context, opacity, child) =>
          Opacity(opacity: opacity, child: child),
      child: child,
    );
  }
}

class _SpotlightChevron extends StatelessWidget {
  const _SpotlightChevron({
    super.key,
    required this.icon,
    required this.tooltip,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return IconButton(
      tooltip: tooltip,
      onPressed: onTap,
      icon: Icon(icon),
      style: IconButton.styleFrom(
        foregroundColor: Colors.white,
        backgroundColor: const Color(0x9905060B),
        hoverColor: Colors.white.withValues(alpha: 0.16),
        minimumSize: const Size(48, 48),
        shape: const CircleBorder(),
        side: BorderSide(color: Colors.white.withValues(alpha: 0.22)),
      ),
    );
  }
}

class _SpotlightMeta extends StatelessWidget {
  const _SpotlightMeta({required this.card, required this.compact});

  final MediaCard card;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final rating = card.displayRating;
    final age = card.ageRating.trim();
    final genres = card.genres.take(2).join(', ');
    final metaStyle = TextStyle(
      color: Colors.white.withValues(alpha: 0.86),
      fontSize: compact ? 12 : 13,
      fontWeight: FontWeight.w600,
      letterSpacing: 0.2,
      fontFeatures: const <FontFeature>[FontFeature.tabularFigures()],
    );
    final parts = <Widget>[];
    void addSeparator() {
      if (parts.isNotEmpty) {
        parts.add(
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 6),
            child: Text('•', style: metaStyle),
          ),
        );
      }
    }

    if (card.year > 0) {
      addSeparator();
      parts.add(Text('${card.year}', style: metaStyle));
    }
    if (age.isNotEmpty) {
      addSeparator();
      parts.add(Text(age, style: metaStyle));
    }
    if (rating > 0) {
      addSeparator();
      parts.add(
        Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            const Icon(Icons.star_rounded, size: 14, color: Color(0xFFFFC46B)),
            const SizedBox(width: 2),
            Text(rating.toStringAsFixed(1), style: metaStyle),
          ],
        ),
      );
    }
    if (genres.isNotEmpty) {
      addSeparator();
      parts.add(
        Flexible(
          child: Text(
            genres,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: metaStyle,
          ),
        ),
      );
    }
    if (parts.isEmpty) return const SizedBox.shrink();
    return Row(children: parts);
  }
}

class _KenBurnsBackdrop extends StatelessWidget {
  const _KenBurnsBackdrop({
    required this.card,
    required this.width,
    required this.height,
    required this.tvOptimized,
  });

  final MediaCard card;

  /// Hero width in logical pixels (drives the backdrop decode width).
  final double width;

  /// Hero height in logical pixels (drives the poster decode width).
  final double height;

  /// TV build: frozen Ken Burns frame instead of a 5-second zoom animation.
  final bool tvOptimized;

  @override
  Widget build(BuildContext context) {
    final artwork = _SpotlightArtwork(
      card: card,
      width: width,
      height: height,
      tvOptimized: tvOptimized,
    );
    if (tvOptimized) {
      return Transform.scale(
        key: ValueKey<String>('spotlight-ken-burns-${card.id}'),
        scale: 1.07,
        child: artwork,
      );
    }
    return TweenAnimationBuilder<double>(
      key: ValueKey<String>('spotlight-ken-burns-${card.id}'),
      tween: Tween<double>(begin: 1.0, end: 1.07),
      duration: const Duration(seconds: 5),
      curve: Curves.easeOut,
      builder: (context, scale, child) {
        return Transform.scale(scale: scale, child: child);
      },
      child: artwork,
    );
  }
}

class _SpotlightArtwork extends StatelessWidget {
  const _SpotlightArtwork({
    required this.card,
    required this.width,
    required this.height,
    required this.tvOptimized,
  });

  final MediaCard card;

  /// Hero width in logical pixels.
  final double width;

  /// Hero height in logical pixels.
  final double height;

  /// TV build: no blur filter and no extra poster upscale (plain cover).
  final bool tvOptimized;

  static bool _isRemote(String url) =>
      url.startsWith('http://') || url.startsWith('https://');

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final dpr = MediaQuery.devicePixelRatioOf(context);
    final backdropCacheWidth = (width * dpr).round().clamp(320, 1280);
    final posterCacheWidth = (height * 0.6 * dpr).round().clamp(160, 720);
    final fallback = DecoratedBox(
      decoration: BoxDecoration(
        gradient: OmniTheme.posterPlaceholderGradient(palette),
      ),
      child: Center(
        child: Icon(
          Icons.movie_filter_outlined,
          size: 78,
          color: palette.posterPlaceholderGlyph.withValues(alpha: 0.42),
        ),
      ),
    );
    final posterImage = _isRemote(card.posterUrl)
        ? Image.network(
            card.posterUrl,
            fit: BoxFit.cover,
            cacheWidth: posterCacheWidth,
            gaplessPlayback: true,
            errorBuilder: (_, _, _) => const SizedBox.shrink(),
          )
        : null;
    final poster = posterImage == null
        ? null
        : tvOptimized
        ? posterImage
        : ImageFiltered(
            imageFilter: ui.ImageFilter.blur(
              sigmaX: 24,
              sigmaY: 24,
              tileMode: ui.TileMode.decal,
            ),
            child: Transform.scale(scale: 1.22, child: posterImage),
          );
    Widget posterFallback() =>
        Stack(fit: StackFit.expand, children: <Widget>[fallback, ?poster]);

    if (_isRemote(card.backdropUrl)) {
      return Image.network(
        card.backdropUrl,
        fit: BoxFit.cover,
        cacheWidth: backdropCacheWidth,
        gaplessPlayback: true,
        errorBuilder: (_, _, _) => posterFallback(),
      );
    }
    return posterFallback();
  }
}

/// Landscape 16:9 card of the "Продолжить просмотр" rail: backdrop (with
/// poster / gradient fallbacks), gradient scrim, play glyph, title, subtitle,
/// episode label, bottom progress bar and an optional remove button.
class ContinueWatchingCard extends StatelessWidget {
  const ContinueWatchingCard({
    super.key,
    required this.title,
    this.backdropUrl = '',
    this.posterUrl = '',
    this.progress = 0,
    this.subtitle = '',
    this.episodeLabel = '',
    this.onTap,
    this.onRemove,
    this.width = 300,
    this.largeCards = false,
    this.removeKey,
  });

  final String title;
  final String backdropUrl;
  final String posterUrl;

  /// Watched fraction in `[0, 1]`.
  final double progress;

  /// Secondary line (e.g. "Осталось 34 мин").
  final String subtitle;

  /// Optional episode caption drawn above the title.
  final String episodeLabel;

  final VoidCallback? onTap;

  /// Shows the round remove button when non-null.
  final VoidCallback? onRemove;

  final double width;

  /// TV / 10-foot card mode: larger text and play glyph.
  final bool largeCards;

  /// Key assigned to the remove button (e.g. `continue-remove-<id>`).
  final Key? removeKey;

  static bool _isRemote(String url) =>
      url.startsWith('http://') || url.startsWith('https://');

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final height = width / OmniSizes.landscapeAspect;
    final radius = BorderRadius.circular(
      largeCards ? OmniRadii.panel : OmniRadii.control,
    );
    final trimmedSubtitle = subtitle.trim();
    final trimmedEpisode = episodeLabel.trim();
    final semanticsLabel = trimmedSubtitle.isEmpty
        ? title
        : '$title, $trimmedSubtitle';
    final playSize = largeCards ? 58.0 : 46.0;
    final titleSize = largeCards ? 16.0 : 14.0;

    return SizedBox(
      width: width,
      height: height,
      child: Stack(
        children: <Widget>[
          Positioned.fill(
            child: Semantics(
              label: semanticsLabel,
              button: onTap != null,
              excludeSemantics: true,
              child: ClipRRect(
                borderRadius: radius,
                child: Material(
                  color: palette.posterPlaceholderStart,
                  child: InkWell(
                    onTap: onTap,
                    child: Stack(
                      fit: StackFit.expand,
                      children: <Widget>[
                        _artwork(context, palette),
                        const DecoratedBox(
                          decoration: BoxDecoration(
                            gradient: LinearGradient(
                              begin: Alignment.topCenter,
                              end: Alignment.bottomCenter,
                              colors: <Color>[
                                Color(0x0005060B),
                                Color(0xCC05060B),
                                Color(0xF205060B),
                              ],
                              stops: <double>[0.28, 0.72, 1.0],
                            ),
                          ),
                        ),
                        Center(
                          child: Container(
                            width: playSize,
                            height: playSize,
                            decoration: BoxDecoration(
                              shape: BoxShape.circle,
                              color: const Color(0x8005060B),
                              border: Border.all(
                                color: Colors.white.withValues(alpha: 0.36),
                              ),
                              boxShadow: OmniTheme.lowPower()
                                  ? const <BoxShadow>[]
                                  : const <BoxShadow>[
                                      BoxShadow(
                                        color: Color(0x80000000),
                                        blurRadius: 12,
                                        offset: Offset(0, 4),
                                      ),
                                    ],
                            ),
                            child: Icon(
                              Icons.play_arrow_rounded,
                              color: Colors.white,
                              size: playSize * 0.58,
                            ),
                          ),
                        ),
                        Positioned(
                          left: 10,
                          right: 10,
                          bottom: 10,
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            mainAxisSize: MainAxisSize.min,
                            children: <Widget>[
                              if (trimmedEpisode.isNotEmpty)
                                Padding(
                                  padding: const EdgeInsets.only(bottom: 2),
                                  child: Text(
                                    trimmedEpisode,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      color: Color(0xFFFFC46B),
                                      fontSize: 10.5,
                                      fontWeight: FontWeight.w800,
                                      letterSpacing: 0.4,
                                      height: 1.2,
                                      fontFeatures: <FontFeature>[
                                        FontFeature.tabularFigures(),
                                      ],
                                    ),
                                  ),
                                ),
                              Text(
                                title,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: Colors.white,
                                  fontSize: titleSize,
                                  fontWeight: FontWeight.w800,
                                  height: 1.2,
                                  letterSpacing: -0.1,
                                ),
                              ),
                              if (trimmedSubtitle.isNotEmpty)
                                Padding(
                                  padding: const EdgeInsets.only(top: 2),
                                  child: Text(
                                    trimmedSubtitle,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: Colors.white.withValues(
                                        alpha: 0.78,
                                      ),
                                      fontSize: largeCards ? 12.5 : 11.5,
                                      fontWeight: FontWeight.w500,
                                      height: 1.25,
                                    ),
                                  ),
                                ),
                            ],
                          ),
                        ),
                        Positioned(
                          left: 0,
                          right: 0,
                          bottom: 0,
                          child: LinearProgressIndicator(
                            value: progress.clamp(0.0, 1.0),
                            minHeight: largeCards ? 5 : 4,
                            backgroundColor: Colors.black45,
                            color: theme.colorScheme.secondary,
                          ),
                        ),
                        Positioned.fill(
                          child: IgnorePointer(
                            child: DecoratedBox(
                              decoration: BoxDecoration(
                                borderRadius: radius,
                                border: Border.all(
                                  color: palette.posterBorder,
                                  width: 1,
                                ),
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
          if (onRemove != null)
            Positioned(
              top: 4,
              right: 4,
              child: IconButton(
                key: removeKey,
                tooltip: 'Убрать из истории',
                onPressed: onRemove,
                icon: const Icon(Icons.close_rounded, size: 18),
                style: IconButton.styleFrom(
                  foregroundColor: Colors.white,
                  backgroundColor: const Color(0x9905060B),
                  hoverColor: Colors.white.withValues(alpha: 0.16),
                  minimumSize: const Size(44, 44),
                  padding: const EdgeInsets.all(10),
                  shape: const CircleBorder(),
                  side: BorderSide(color: Colors.white.withValues(alpha: 0.24)),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _artwork(BuildContext context, OmniPalette palette) {
    // Landscape 16:9 cards: decode at the on-screen pixel width instead of
    // the full-size source artwork (TV boxes have little heap to spare).
    final cacheWidth = (width * MediaQuery.devicePixelRatioOf(context))
        .round()
        .clamp(160, 720);
    final gradient = DecoratedBox(
      decoration: BoxDecoration(
        gradient: OmniTheme.posterPlaceholderGradient(palette),
      ),
      child: Center(
        child: Icon(
          Icons.play_circle_outline_rounded,
          size: 46,
          color: palette.posterPlaceholderGlyph.withValues(alpha: 0.55),
        ),
      ),
    );
    final poster = _isRemote(posterUrl)
        ? Image.network(
            posterUrl,
            fit: BoxFit.cover,
            cacheWidth: cacheWidth,
            gaplessPlayback: true,
            errorBuilder: (_, _, _) => gradient,
          )
        : gradient;
    if (_isRemote(backdropUrl)) {
      return Image.network(
        backdropUrl,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
        gaplessPlayback: true,
        errorBuilder: (_, _, _) => poster,
      );
    }
    return poster;
  }
}

/// Friendly empty state: glass icon medallion, title, optional subtitle and
/// an optional primary action ("Повторить", "Сбросить фильтры", ...).
class OmniEmptyState extends StatelessWidget {
  const OmniEmptyState({
    super.key,
    required this.title,
    this.icon = Icons.movie_filter_outlined,
    this.subtitle,
    this.actionLabel,
    this.onAction,
    this.actionAutofocus = false,
  });

  final IconData icon;
  final String title;
  final String? subtitle;
  final String? actionLabel;
  final VoidCallback? onAction;

  /// Focuses the action button when the state appears (TV D-Pad start).
  final bool actionAutofocus;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final hasAction = actionLabel != null && onAction != null;
    return Semantics(
      container: true,
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Padding(
            padding: const EdgeInsets.all(OmniSpacing.xl),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Container(
                  width: 84,
                  height: 84,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: <Color>[
                        scheme.primary.withValues(alpha: 0.24),
                        scheme.tertiary.withValues(alpha: 0.16),
                      ],
                    ),
                    border: Border.all(
                      color: scheme.primary.withValues(alpha: 0.36),
                    ),
                  ),
                  child: Icon(icon, size: 36, color: scheme.primary),
                ),
                const SizedBox(height: OmniSpacing.md),
                Text(
                  title,
                  textAlign: TextAlign.center,
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w800,
                    letterSpacing: -0.3,
                  ),
                ),
                if (subtitle != null && subtitle!.trim().isNotEmpty) ...[
                  const SizedBox(height: OmniSpacing.xs),
                  Text(
                    subtitle!,
                    textAlign: TextAlign.center,
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
                if (hasAction) ...[
                  const SizedBox(height: OmniSpacing.lg),
                  OmniPillButton(
                    label: actionLabel!,
                    autofocus: actionAutofocus,
                    onPressed: onAction,
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Tone of [OmniBanner]: error (scheme.error accent) or info (tertiary).
enum OmniBannerTone { info, error }

/// Glass banner for inline errors and informational notices, with optional
/// title, action button and dismiss button.
class OmniBanner extends StatelessWidget {
  const OmniBanner({
    super.key,
    required this.message,
    this.title,
    this.tone = OmniBannerTone.info,
    this.icon,
    this.actionLabel,
    this.onAction,
    this.onDismiss,
    this.dismissTooltip = 'Скрыть',
  });

  final String message;
  final String? title;
  final OmniBannerTone tone;
  final IconData? icon;
  final String? actionLabel;
  final VoidCallback? onAction;
  final VoidCallback? onDismiss;
  final String dismissTooltip;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isError = tone == OmniBannerTone.error;
    final accent = isError ? scheme.error : scheme.tertiary;
    final resolvedIcon =
        icon ??
        (isError ? Icons.error_outline_rounded : Icons.info_outline_rounded);
    final hasAction = actionLabel != null && onAction != null;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      borderColor: accent.withValues(alpha: 0.42),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Padding(
            padding: const EdgeInsets.only(top: 1),
            child: Icon(resolvedIcon, color: accent, size: 20),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                if (title != null && title!.trim().isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 2),
                    child: Text(
                      title!,
                      style: theme.textTheme.titleSmall?.copyWith(
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                Text(
                  message,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onSurface,
                    height: 1.35,
                  ),
                ),
                if (hasAction) ...<Widget>[
                  const SizedBox(height: 2),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: TextButton(
                      onPressed: onAction,
                      child: Text(actionLabel!),
                    ),
                  ),
                ],
              ],
            ),
          ),
          if (onDismiss != null)
            IconButton(
              tooltip: dismissTooltip,
              onPressed: onDismiss,
              icon: const Icon(Icons.close_rounded, size: 18),
              style: IconButton.styleFrom(
                foregroundColor: scheme.onSurfaceVariant,
                minimumSize: const Size(40, 40),
                padding: const EdgeInsets.all(8),
              ),
            ),
        ],
      ),
    );
  }
}

/// Error banner with a Russian retry action ("Повторить" by default).
class OmniErrorBanner extends StatelessWidget {
  const OmniErrorBanner({
    super.key,
    required this.message,
    this.title,
    this.onRetry,
    this.retryLabel = 'Повторить',
    this.onDismiss,
  });

  final String message;
  final String? title;

  /// Shows the retry action when non-null.
  final VoidCallback? onRetry;
  final String retryLabel;
  final VoidCallback? onDismiss;

  @override
  Widget build(BuildContext context) {
    return OmniBanner(
      message: message,
      title: title,
      tone: OmniBannerTone.error,
      actionLabel: onRetry == null ? null : retryLabel,
      onAction: onRetry,
      onDismiss: onDismiss,
      dismissTooltip: 'Скрыть',
    );
  }
}
