import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../core/app_config.dart';
import '../localization/localization_models.dart';
import 'external_player.dart';
import 'mini_player_controller.dart';
import 'pip_platform.dart';
import 'playback_backend.dart';
import 'player_controller.dart';
import 'syncplay_session.dart';
import 'system_brightness.dart';

/// Full-screen adaptive player UI (touch gestures, desktop hotkeys, D-Pad
/// overlay) wired to [PlayerController].
class PlayerScreen extends StatefulWidget {
  const PlayerScreen({
    super.key,
    required this.controller,
    this.onOpenDownloads,
    this.pipPlatform = const MethodChannelPipPlatform(),
    this.systemBrightness = const MethodChannelSystemBrightness(),
    this.externalPlayer,
    this.miniPlayer,
    this.syncPlaySessionFactory,
  });

  final PlayerController controller;
  final VoidCallback? onOpenDownloads;
  final PipPlatform pipPlatform;
  final SystemBrightness systemBrightness;

  /// Optional override for launching the current stream in mpv/VLC on Desktop.
  final ExternalPlayerLauncher? externalPlayer;

  /// When provided, the controls offer "Свернуть в мини-плеер": playback keeps
  /// running in the attached controller instead of being disposed with the
  /// screen.
  final MiniPlayerController? miniPlayer;

  /// Optional factory for tests to inject a [SyncPlaySession].
  final SyncPlaySession Function()? syncPlaySessionFactory;

  @override
  State<PlayerScreen> createState() => _PlayerScreenState();
}

class _PlayerScreenState extends State<PlayerScreen> {
  bool _controlsVisible = true;
  bool _immersive = false;
  Timer? _hideTimer;
  double _brightness = 1.0;
  Duration? _dragPosition;
  String? _feedback;
  Timer? _feedbackTimer;
  final FocusNode _rootFocus = FocusNode(debugLabel: 'player-root');
  final FocusNode _playFocus = FocusNode(debugLabel: 'player-play');
  final FocusNode _slowNetworkSwitchFocus = FocusNode(
    debugLabel: 'player-slow-network-switch',
  );
  int _seenSkippedRevision = 0;
  bool _hadSlowSuggestion = false;
  bool _wasPlaying = false;
  bool _pipSupported = false;
  bool _systemBrightnessActive = false;
  bool _controlsLocked = false;
  bool _keepControllerAlive = false;
  SyncPlaySession? _syncPlaySession;
  late final ExternalPlayerLauncher _externalPlayer;

  PlayerController get _c => widget.controller;

  bool get _isTrailer => _c.card?.id.startsWith('trailer:') == true;

  @override
  void initState() {
    super.initState();
    _keepControllerAlive = false;
    _externalPlayer = widget.externalPlayer ?? createExternalPlayerLauncher();
    _c.addListener(_onControllerChanged);
    _wasPlaying = _c.playing;
    _seenSkippedRevision = _c.skippedCategoryRevision;
    _hadSlowSuggestion = _c.slowNetworkSuggestion != null;
    if (_c.playing) _scheduleHide();
    // `autofocus` can lose the race with the route's focus scope when the
    // player is pushed on top of another screen; explicitly claim the root
    // focus after the first frame so D-Pad/OK handling always starts here.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && !_rootFocus.hasFocus) _rootFocus.requestFocus();
      if (mounted &&
          AppConfig.isTvVariant &&
          _c.slowNetworkSuggestion != null) {
        _slowNetworkSwitchFocus.requestFocus();
      }
    });
    unawaited(
      widget.pipPlatform.isSupported().then((supported) {
        if (mounted && supported) setState(() => _pipSupported = true);
      }),
    );
  }

  @override
  void dispose() {
    _c.removeListener(_onControllerChanged);
    _hideTimer?.cancel();
    _feedbackTimer?.cancel();
    final session = _syncPlaySession;
    _syncPlaySession = null;
    if (session != null) {
      unawaited(session.leave());
      session.dispose();
    }
    _rootFocus.dispose();
    _playFocus.dispose();
    _slowNetworkSwitchFocus.dispose();
    if (_immersive) {
      SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
    }
    if (_systemBrightnessActive) {
      unawaited(widget.systemBrightness.reset());
    }
    if (!_keepControllerAlive) {
      _c.dispose();
    }
    super.dispose();
  }

  void _onControllerChanged() {
    if (!mounted) return;
    final c = _c;
    if (c.skippedCategoryRevision != _seenSkippedRevision) {
      _seenSkippedRevision = c.skippedCategoryRevision;
      final label = c.lastSkippedCategoryLabel;
      if (label.isNotEmpty) {
        _showFeedback('Пропущено: $label');
      }
    }
    final hasSlowSuggestion = c.slowNetworkSuggestion != null;
    if (hasSlowSuggestion && !_hadSlowSuggestion) {
      _hadSlowSuggestion = true;
      _hideTimer?.cancel();
      if (!_controlsVisible) setState(() => _controlsVisible = true);
      if (AppConfig.isTvVariant) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && _c.slowNetworkSuggestion != null) {
            _slowNetworkSwitchFocus.requestFocus();
          }
        });
      }
    } else if (!hasSlowSuggestion && _hadSlowSuggestion) {
      _hadSlowSuggestion = false;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        final primary = FocusManager.instance.primaryFocus;
        if (primary == null || identical(primary, _slowNetworkSwitchFocus)) {
          _rootFocus.requestFocus();
        }
      });
      if (c.playing) _scheduleHide();
    }
    if (c.playing != _wasPlaying) {
      _wasPlaying = c.playing;
      if (c.playing) {
        _scheduleHide();
      } else {
        _hideTimer?.cancel();
        if (!_controlsVisible) setState(() => _controlsVisible = true);
      }
    }
    if (c.preparing ||
        c.fatalError != null ||
        c.autoNextCountdown >= 0 ||
        c.stillWatchingPromptVisible ||
        c.localizationPhase == LocalizationPhase.running ||
        hasSlowSuggestion) {
      _hideTimer?.cancel();
      if (!_controlsVisible) setState(() => _controlsVisible = true);
    }
    _syncPlaySession?.onControllerChanged();
  }

  void _scheduleHide() {
    _hideTimer?.cancel();
    _hideTimer = Timer(const Duration(seconds: 5), () {
      if (!mounted) return;
      if (_c.playing &&
          !_c.preparing &&
          _c.autoNextCountdown < 0 &&
          !_c.stillWatchingPromptVisible &&
          _c.slowNetworkSuggestion == null &&
          _c.localizationPhase != LocalizationPhase.running &&
          _dragPosition == null) {
        setState(() => _controlsVisible = false);
      }
    });
  }

  void _showControls({bool autoHide = true}) {
    _hideTimer?.cancel();
    if (!_controlsVisible && mounted) {
      setState(() => _controlsVisible = true);
    }
    if (autoHide && _c.playing) _scheduleHide();
  }

  void _hideControls() {
    _hideTimer?.cancel();
    // Controls (and their buttons) leave the tree: keep keyboard/D-Pad focus
    // on the player root so the next arrow press is a seek, not a lost focus.
    if (_controlsVisible && mounted) {
      if (!_rootFocus.hasPrimaryFocus) _rootFocus.requestFocus();
      setState(() => _controlsVisible = false);
    }
  }

  void _showFeedback(String text) {
    _feedbackTimer?.cancel();
    setState(() => _feedback = text);
    _feedbackTimer = Timer(const Duration(milliseconds: 1100), () {
      if (mounted) setState(() => _feedback = null);
    });
  }

  Future<void> _togglePlay() async {
    _showControls();
    await _c.togglePlay();
  }

  Future<void> _seekRelative(Duration delta) async {
    _showControls();
    await _c.seekBy(delta);
    final direction = delta.isNegative ? '−' : '+';
    _showFeedback('$direction${delta.inSeconds.abs()} с');
  }

  Future<void> _toggleImmersive() async {
    setState(() => _immersive = !_immersive);
    if (_immersive) {
      await SystemChrome.setEnabledSystemUIMode(SystemUiMode.immersiveSticky);
    } else {
      await SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
    }
    _showControls();
  }

  /// True when D-Pad focus actually sits on a control of the overlay (not on
  /// the player root or the enclosing focus scope).
  bool get _focusOnControls {
    if (!_controlsVisible) return false;
    final primary = FocusManager.instance.primaryFocus;
    if (primary == null ||
        identical(primary, _rootFocus) ||
        primary is FocusScopeNode) {
      return false;
    }
    return true;
  }

  KeyEventResult _handleKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    final c = _c;
    if (c.stillWatchingPromptVisible) {
      // The modal "Вы всё ещё смотрите?" overlay owns focus; global shortcuts
      // (play/seek) must not bypass it or play video underneath.
      return KeyEventResult.ignored;
    }
    if (key == LogicalKeyboardKey.space ||
        key == LogicalKeyboardKey.mediaPlayPause) {
      unawaited(_togglePlay());
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.keyF) {
      unawaited(_toggleImmersive());
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.keyM) {
      unawaited(c.toggleMute());
      _showFeedback(c.muted ? 'Без звука' : 'Звук включён');
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.keyH) {
      unawaited(_openHotkeysSheet(context));
      return KeyEventResult.handled;
    }
    final confirm =
        key == LogicalKeyboardKey.select ||
        key == LogicalKeyboardKey.enter ||
        key == LogicalKeyboardKey.gameButtonA;
    if (_controlsLocked) {
      // The lock overlay hints at the unlock button; D-Pad OK unlocks too.
      if (confirm) {
        _unlockScreen();
        return KeyEventResult.handled;
      }
    }
    if (key == LogicalKeyboardKey.escape ||
        key == LogicalKeyboardKey.goBack ||
        key == LogicalKeyboardKey.browserBack) {
      if (_controlsVisible) {
        _hideControls();
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    // While the controls are visible but focus is still on the player root
    // (right after opening, or after BACK returned focus), arrows keep their
    // TV meaning — seek and volume — and OK moves focus onto the buttons.
    final onButtons = _focusOnControls;
    final slowSuggestionVisible = c.slowNetworkSuggestion != null;
    if (!onButtons &&
        !_controlsLocked &&
        slowSuggestionVisible &&
        (key == LogicalKeyboardKey.arrowLeft ||
            key == LogicalKeyboardKey.arrowRight ||
            key == LogicalKeyboardKey.arrowUp ||
            key == LogicalKeyboardKey.arrowDown)) {
      _slowNetworkSwitchFocus.requestFocus();
      _showControls();
      return KeyEventResult.handled;
    }
    if (!onButtons && !_controlsLocked) {
      if (key == LogicalKeyboardKey.arrowLeft) {
        unawaited(_seekRelative(const Duration(seconds: -10)));
        _showControls();
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowRight) {
        unawaited(_seekRelative(const Duration(seconds: 10)));
        _showControls();
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowUp) {
        unawaited(c.setVolume(c.volume + 5));
        _showFeedback('Громкость ${c.volume.round()}%');
        _showControls();
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowDown) {
        unawaited(c.setVolume(c.volume - 5));
        _showFeedback('Громкость ${c.volume.round()}%');
        _showControls();
        return KeyEventResult.handled;
      }
    }
    if (confirm && !onButtons) {
      _showControls();
      if (slowSuggestionVisible) {
        _slowNetworkSwitchFocus.requestFocus();
      } else {
        _playFocus.requestFocus();
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _onDoubleTap(TapDownDetails details, Size size) {
    final x = details.localPosition.dx;
    if (x < size.width * 0.35) {
      unawaited(_seekRelative(const Duration(seconds: -10)));
    } else if (x > size.width * 0.65) {
      unawaited(_seekRelative(const Duration(seconds: 10)));
    } else {
      unawaited(_togglePlay());
    }
  }

  void _onVerticalDrag(DragUpdateDetails details, Size size, bool isStart) {
    if (size.height <= 0) return;
    if (isStart) {
      final next = (_brightness - details.delta.dy / (size.height * 0.7))
          .clamp(0.2, 1.0)
          .toDouble();
      setState(() => _brightness = next);
      _showFeedback('Яркость ${(next * 100).round()}%');
      unawaited(
        widget.systemBrightness.set(next).then((applied) {
          if (!mounted) return;
          if (applied != _systemBrightnessActive) {
            setState(() => _systemBrightnessActive = applied);
          }
        }),
      );
    } else {
      final next = (_c.volume - details.delta.dy / (size.height * 0.7) * 100)
          .clamp(0, 100)
          .toDouble();
      unawaited(_c.setVolume(next));
      _showFeedback('Громкость ${_c.volume.round()}%');
    }
  }

  @override
  Widget build(BuildContext context) {
    return AnnotatedRegion<SystemUiOverlayStyle>(
      value: SystemUiOverlayStyle.light.copyWith(
        statusBarColor: Colors.transparent,
        systemNavigationBarColor: Colors.black,
      ),
      child: PopScope(
        // Android TV sends the system BACK through the navigator, not as a
        // key event: with the overlay visible the first BACK hides it (focus
        // returns to the root), the second one leaves the player.
        canPop: !_controlsVisible && !_controlsLocked,
        onPopInvokedWithResult: (didPop, _) {
          if (didPop) return;
          if (_controlsVisible && !_controlsLocked) _hideControls();
        },
        child: Scaffold(
          backgroundColor: Colors.black,
          resizeToAvoidBottomInset: false,
          body: Focus(
            focusNode: _rootFocus,
            autofocus: true,
            onKeyEvent: _handleKey,
            child: AnimatedBuilder(
              animation: _c,
              builder: (context, _) => LayoutBuilder(
                builder: (context, constraints) {
                  final size = Size(
                    constraints.maxWidth,
                    constraints.maxHeight,
                  );
                  final promptVisible = _c.stillWatchingPromptVisible;
                  return Stack(
                    fit: StackFit.expand,
                    children: [
                      Positioned.fill(
                        child: IgnorePointer(
                          ignoring: promptVisible,
                          child: ExcludeFocus(
                            excluding: promptVisible,
                            child: Stack(
                              fit: StackFit.expand,
                              children: [
                                _buildVideoLayer(context, size),
                                _buildDimLayer(),
                                if (!_controlsLocked) _buildGesturesLayer(size),
                                _buildFeedbackLayer(),
                                if (!_controlsLocked &&
                                    _c.notice != null &&
                                    _c.notice!.isNotEmpty)
                                  _buildNoticeBanner(context),
                                if (!_controlsLocked &&
                                    _c.autoNextCountdown >= 0)
                                  _buildAutoNextBanner(context),
                                if (!_controlsLocked &&
                                    _c.fatalError == null &&
                                    _c.slowNetworkSuggestion != null)
                                  _buildSlowNetworkBanner(context),
                                if (!_controlsLocked &&
                                    !_isTrailer &&
                                    (_c.activeIntro != null ||
                                        _c.activeCredits != null))
                                  _buildSkipButtons(context),
                                if (!_controlsLocked &&
                                    _controlsVisible &&
                                    _c.fatalError == null)
                                  _buildControls(context),
                                if (_c.fatalError != null)
                                  _buildFatalError(context),
                                if (_controlsLocked && _c.fatalError == null)
                                  _buildLockedOverlay(context),
                              ],
                            ),
                          ),
                        ),
                      ),
                      if (promptVisible) _buildStillWatchingOverlay(context),
                    ],
                  );
                },
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildVideoLayer(BuildContext context, Size size) {
    final backend = _c.backend;
    return ColoredBox(
      color: Colors.black,
      child: Stack(
        fit: StackFit.expand,
        children: [
          if (backend != null && _c.fatalError == null)
            backend.buildVideoSurface(context),
          if (_c.preparing || (_c.backend == null && _c.fatalError == null))
            const Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  CircularProgressIndicator(),
                  SizedBox(height: 12),
                  Text(
                    'Подготовка потока…',
                    style: TextStyle(color: Colors.white70),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildDimLayer() {
    if (_systemBrightnessActive) return const SizedBox.shrink();
    final opacity = ((1 - _brightness) * 0.75).clamp(0.0, 0.75);
    if (opacity <= 0.001) return const SizedBox.shrink();
    return IgnorePointer(
      key: const ValueKey('player-dim-layer'),
      child: Container(color: Colors.black.withValues(alpha: opacity)),
    );
  }

  void _lockScreen() {
    _hideTimer?.cancel();
    setState(() => _controlsLocked = true);
  }

  void _unlockScreen() {
    setState(() {
      _controlsLocked = false;
      _controlsVisible = true;
    });
    _showControls();
  }

  Widget _buildLockedOverlay(BuildContext context) {
    return Positioned.fill(
      key: const ValueKey('player-lock-overlay'),
      child: SafeArea(
        child: Stack(
          children: [
            Positioned(
              top: 12,
              right: 12,
              child: IconButton.filledTonal(
                key: const ValueKey('player-unlock-button'),
                autofocus: true,
                tooltip: 'Разблокировать экран',
                onPressed: _unlockScreen,
                icon: const Icon(Icons.lock_open),
              ),
            ),
            const Align(
              alignment: Alignment.bottomCenter,
              child: Padding(
                padding: EdgeInsets.only(bottom: 24),
                child: Text(
                  'Экран заблокирован — нажмите на замок, чтобы разблокировать',
                  style: TextStyle(color: Colors.white70),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _launchExternalPlayer() async {
    _hideTimer?.cancel();
    final url = _c.activePlaybackUrl.trim();
    if (url.isEmpty) {
      _showSnack('Поток ещё не готов для внешнего плеера');
      return;
    }
    final result = await _externalPlayer.launch(
      url: url,
      title: _c.card?.title ?? '',
    );
    if (!mounted) return;
    _showSnack(result.message);
    _showControls();
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
      ?..removeCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _openHotkeysSheet(BuildContext context) async {
    _hideTimer?.cancel();
    const shortcuts = <(String, String)>[
      ('Пробел / медиа-клавиша', 'Пауза или воспроизведение'),
      ('← / →', 'Перемотка на 10 секунд назад / вперёд'),
      ('↑ / ↓', 'Громкость +5 % / −5 %'),
      ('M', 'Включить или выключить звук'),
      ('F', 'Полноэкранный или обычный режим'),
      ('H', 'Показать эту справку'),
      ('Esc / Назад', 'Скрыть оверлей или вернуться'),
      ('D-Pad OK', 'Выбрать элемент под фокусом'),
      ('D-Pad Back', 'Закрыть шторку или вернуться'),
    ];
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
          children: [
            Text(
              'Горячие клавиши и пульт',
              style: Theme.of(sheetContext).textTheme.titleLarge
                  ?.copyWith(fontWeight: FontWeight.w800),
            ),
            const SizedBox(height: 8),
            for (final entry in shortcuts)
              ListTile(
                dense: true,
                leading: const Icon(Icons.keyboard_outlined),
                title: Text(entry.$1),
                subtitle: Text(entry.$2),
              ),
          ],
        ),
      ),
    );
    _showControls();
  }

  Future<void> _openSleepSheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            const ListTile(
              leading: Icon(Icons.bedtime_outlined),
              title: Text('Таймер сна'),
              subtitle: Text(
                'Воспроизведение приостановится автоматически после выбранного времени.',
              ),
            ),
            for (final preset in PlayerController.sleepTimerPresets)
              ListTile(
                leading: const Icon(Icons.timer_outlined),
                title: Text('Через ${preset.inMinutes} мин'),
                trailing: _c.sleepTimerActive
                    ? const Icon(Icons.chevron_right)
                    : null,
                onTap: () {
                  Navigator.of(sheetContext).pop();
                  _c.setSleepTimer(preset);
                  _showSnack('Таймер сна: через ${preset.inMinutes} мин');
                },
              ),
            ListTile(
              leading: const Icon(Icons.last_page),
              title: const Text('До конца серии'),
              enabled: _c.duration > _c.position,
              onTap: () {
                Navigator.of(sheetContext).pop();
                _c.setSleepTimerUntilEnd();
                final left = _c.sleepTimerRemaining;
                if (left != null && left > Duration.zero) {
                  _showSnack(
                    'Таймер сна: до конца серии (${formatPlaybackTime(left)})',
                  );
                }
              },
            ),
            if (_c.sleepTimerActive)
              ListTile(
                leading: const Icon(Icons.timer_off_outlined),
                title: const Text('Отключить таймер'),
                onTap: () {
                  Navigator.of(sheetContext).pop();
                  _c.setSleepTimer(null);
                  _showSnack('Таймер сна отключён');
                },
              ),
          ],
        ),
      ),
    );
    _showControls();
  }

  Future<void> _enterPip() async {
    final ok = await widget.pipPlatform.enter();
    if (!mounted) return;
    if (!ok) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('Не удалось включить режим «картинка в картинке»'),
        ),
      );
    }
  }

  Widget _buildGesturesLayer(Size size) {
    if (_c.fatalError != null) return const SizedBox.shrink();
    return Positioned.fill(
      child: GestureDetector(
        behavior: HitTestBehavior.translucent,
        onTap: () {
          if (_controlsVisible) {
            _hideControls();
          } else {
            _showControls();
          }
        },
        onDoubleTapDown: (details) => _onDoubleTap(details, size),
        onDoubleTap: () {},
        onVerticalDragUpdate: (details) {
          final localX = details.localPosition.dx;
          _onVerticalDrag(details, size, localX < size.width / 2);
        },
        onVerticalDragEnd: (_) => _showControls(),
      ),
    );
  }

  Widget _buildFeedbackLayer() {
    final text = _feedback;
    if (text == null) return const SizedBox.shrink();
    return IgnorePointer(
      child: Center(
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: Colors.black.withValues(alpha: 0.72),
            borderRadius: BorderRadius.circular(12),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 12),
            child: Text(
              text,
              style: const TextStyle(
                color: Colors.white,
                fontSize: 18,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildNoticeBanner(BuildContext context) {
    return Positioned(
      top: 64,
      left: 16,
      right: 16,
      child: IgnorePointer(
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: Colors.black.withValues(alpha: 0.78),
            borderRadius: BorderRadius.circular(10),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
            child: Text(
              _c.notice!,
              textAlign: TextAlign.center,
              style: const TextStyle(color: Colors.white, fontSize: 13),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildAutoNextBanner(BuildContext context) {
    final countdown = _c.autoNextCountdown;
    final theme = Theme.of(context);
    return Positioned(
      left: 16,
      right: 16,
      bottom: 120,
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 520),
          child: Card(
            color: Colors.black.withValues(alpha: 0.86),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    'Следующая серия через $countdown с',
                    style: theme.textTheme.titleMedium?.copyWith(
                      color: Colors.white,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 4),
                  const Text(
                    'Выбранные аудиодорожка и субтитры сохранятся.',
                    style: TextStyle(color: Colors.white70, fontSize: 12),
                  ),
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 10,
                    runSpacing: 8,
                    alignment: WrapAlignment.center,
                    children: [
                      FilledButton.icon(
                        onPressed: () => unawaited(_c.playNextEpisode()),
                        icon: const Icon(Icons.skip_next),
                        label: const Text('Смотреть сейчас'),
                      ),
                      OutlinedButton(
                        onPressed: _c.cancelAutoNext,
                        style: OutlinedButton.styleFrom(
                          foregroundColor: Colors.white,
                          side: const BorderSide(color: Colors.white38),
                        ),
                        child: const Text('Отмена'),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildSlowNetworkBanner(BuildContext context) {
    final suggestion = _c.slowNetworkSuggestion;
    if (suggestion == null) return const SizedBox.shrink();
    final theme = Theme.of(context);
    final target = suggestion.qualityLabel;
    return Positioned(
      key: const ValueKey('slow-network-banner'),
      left: 16,
      right: 16,
      top: 104,
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 560),
          child: FocusTraversalGroup(
            child: Card(
              color: Colors.black.withValues(alpha: 0.88),
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Icon(
                          Icons.network_check,
                          color: Colors.amberAccent,
                          size: 20,
                        ),
                        const SizedBox(width: 8),
                        Flexible(
                          child: Text(
                            'Сеть медленная (≈ ${suggestion.kbps} Кбит/с) — '
                            'переключить на $target?',
                            textAlign: TextAlign.center,
                            style: theme.textTheme.titleSmall?.copyWith(
                              color: Colors.white,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    Wrap(
                      spacing: 10,
                      runSpacing: 8,
                      alignment: WrapAlignment.center,
                      children: [
                        FilledButton.icon(
                          key: const ValueKey('slow-network-switch'),
                          focusNode: _slowNetworkSwitchFocus,
                          autofocus: AppConfig.isTvVariant,
                          onPressed: () =>
                              unawaited(_c.switchToSuggestedOnlineSource()),
                          icon: const Icon(Icons.swap_horiz),
                          label: const Text('Переключить'),
                        ),
                        OutlinedButton(
                          key: const ValueKey('slow-network-dismiss'),
                          onPressed: _c.dismissSlowNetworkSuggestion,
                          style: OutlinedButton.styleFrom(
                            foregroundColor: Colors.white,
                            side: const BorderSide(color: Colors.white38),
                          ),
                          child: const Text('Оставить'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Future<void> _syncSubtitles() async {
    if (_c.syncingSubtitles) return;
    _showControls();
    final message = await _c.autoSyncSubtitles();
    if (!mounted) return;
    _showSnack(message);
  }

  Widget _buildSkipButtons(BuildContext context) {
    final buttons = <Widget>[];
    if (_c.activeIntro != null) {
      buttons.add(
        FilledButton.tonalIcon(
          key: const ValueKey('skip-intro-button'),
          onPressed: () => unawaited(_c.skipIntro()),
          icon: const Icon(Icons.skip_next),
          label: const Text('Пропустить интро'),
        ),
      );
    }
    if (_c.activeCredits != null) {
      buttons.add(
        FilledButton.tonalIcon(
          key: const ValueKey('skip-credits-button'),
          onPressed: () => unawaited(_c.skipCredits()),
          icon: const Icon(Icons.skip_next),
          label: Text(_c.canAutoNext ? 'Следующая серия' : 'Пропустить титры'),
        ),
      );
    }
    return AnimatedPositioned(
      duration: const Duration(milliseconds: 180),
      right: 16,
      bottom: _controlsVisible ? 150 : 24,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: buttons,
      ),
    );
  }

  Widget _buildStillWatchingOverlay(BuildContext context) {
    final theme = Theme.of(context);
    final pendingNext = _c.stillWatchingPendingNextEpisode;
    return Positioned.fill(
      key: const ValueKey('still-watching-overlay'),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () {},
        child: ColoredBox(
          color: Colors.black.withValues(alpha: 0.72),
          child: SafeArea(
            child: Center(
              child: FocusTraversalGroup(
                child: FocusScope(
                  autofocus: true,
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 520),
                    child: Card(
                      color: const Color(0xF2000000),
                      child: Padding(
                        padding: const EdgeInsets.all(20),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(
                              Icons.hourglass_bottom,
                              color: theme.colorScheme.primary,
                              size: 40,
                            ),
                            const SizedBox(height: 10),
                            Text(
                              'Вы всё ещё смотрите?',
                              textAlign: TextAlign.center,
                              style: theme.textTheme.titleLarge?.copyWith(
                                color: Colors.white,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                            const SizedBox(height: 8),
                            Text(
                              pendingNext
                                  ? '${_c.stillWatchingSummary} Подтвердите '
                                        'просмотр, чтобы перейти к следующей '
                                        'серии.'
                                  : '${_c.stillWatchingSummary} Воспроизведение '
                                        'поставлено на паузу.',
                              textAlign: TextAlign.center,
                              style: const TextStyle(color: Colors.white70),
                            ),
                            const SizedBox(height: 16),
                            Wrap(
                              spacing: 10,
                              runSpacing: 8,
                              alignment: WrapAlignment.center,
                              children: [
                                FilledButton.icon(
                                  key: const ValueKey(
                                    'still-watching-continue-button',
                                  ),
                                  autofocus: true,
                                  onPressed: () =>
                                      unawaited(_c.continueStillWatching()),
                                  icon: const Icon(Icons.play_arrow),
                                  label: Text(
                                    pendingNext
                                        ? 'Продолжить просмотр'
                                        : 'Продолжить',
                                  ),
                                ),
                                OutlinedButton(
                                  key: const ValueKey(
                                    'still-watching-stop-button',
                                  ),
                                  onPressed: () =>
                                      unawaited(_c.stopStillWatching()),
                                  style: OutlinedButton.styleFrom(
                                    foregroundColor: Colors.white,
                                    side: const BorderSide(
                                      color: Colors.white38,
                                    ),
                                  ),
                                  child: Text(
                                    pendingNext ? 'Остановить' : 'Завершить',
                                  ),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildFatalError(BuildContext context) {
    final theme = Theme.of(context);
    return Center(
      child: Container(
        constraints: const BoxConstraints(maxWidth: 520),
        margin: const EdgeInsets.all(24),
        padding: const EdgeInsets.all(20),
        decoration: BoxDecoration(
          color: const Color(0xE6000000),
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: Colors.white24),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(Icons.error_outline, color: Colors.redAccent, size: 42),
            const SizedBox(height: 10),
            Text(
              _c.card?.title ?? 'Ошибка воспроизведения',
              style: theme.textTheme.titleLarge?.copyWith(
                color: Colors.white,
                fontWeight: FontWeight.w700,
              ),
              textAlign: TextAlign.center,
            ),
            const SizedBox(height: 8),
            Text(
              _c.fatalError!,
              style: const TextStyle(color: Colors.white70),
              textAlign: TextAlign.center,
            ),
            const SizedBox(height: 16),
            Wrap(
              spacing: 10,
              runSpacing: 8,
              alignment: WrapAlignment.center,
              children: [
                FilledButton.icon(
                  onPressed: () => unawaited(_c.retry()),
                  icon: const Icon(Icons.refresh),
                  label: const Text('Повторить'),
                ),
                if (_c.sources.length > 1)
                  OutlinedButton.icon(
                    onPressed: () => _openSourcesSheet(context),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: Colors.white,
                      side: const BorderSide(color: Colors.white38),
                    ),
                    icon: const Icon(Icons.swap_horiz),
                    label: const Text('Другие источники'),
                  ),
                OutlinedButton(
                  onPressed: () => Navigator.of(context).maybePop(),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: Colors.white,
                    side: const BorderSide(color: Colors.white38),
                  ),
                  child: const Text('Назад'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildControls(BuildContext context) {
    final c = _c;
    final theme = Theme.of(context);
    final durationMs = c.duration.inMilliseconds;
    final positionMs = (_dragPosition ?? c.position).inMilliseconds;
    final sliderMax = durationMs > 0 ? durationMs.toDouble() : 1.0;
    final sliderValue = positionMs.clamp(0, sliderMax.toInt()).toDouble();
    final showBufferHud =
        !c.playing && c.cacheStats != null && c.cacheStats!.hasAnyData;
    final episodeLabel = c.request != null && c.request!.episode > 0
        ? 'S${c.request!.season.toString().padLeft(2, '0')}E${c.request!.episode.toString().padLeft(2, '0')}'
        : '';
    return Positioned.fill(
      child: FocusTraversalGroup(
        child: Column(
          children: [
            DecoratedBox(
              decoration: const BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [Color(0xB3000000), Color(0x00000000)],
                ),
              ),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(4, 4, 8, 20),
                child: Row(
                  children: [
                    IconButton(
                      tooltip: 'Назад',
                      color: Colors.white,
                      icon: const Icon(Icons.arrow_back),
                      onPressed: () => Navigator.of(context).maybePop(),
                    ),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            c.card?.title ?? 'Воспроизведение',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.titleMedium?.copyWith(
                              color: Colors.white,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          if (episodeLabel.isNotEmpty || c.activeSource != null)
                            Text(
                              [
                                if (episodeLabel.isNotEmpty) episodeLabel,
                                if (c.activeSource != null)
                                  c.activeSource!.label,
                              ].join(' • '),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                color: Colors.white70,
                                fontSize: 12,
                              ),
                            ),
                        ],
                      ),
                    ),
                    if (c.ruSubtitleAttached || c.ruVoiceAttached)
                      Padding(
                        padding: const EdgeInsets.only(right: 4),
                        child: Chip(
                          visualDensity: VisualDensity.compact,
                          avatar: const Icon(Icons.translate, size: 16),
                          label: Text(
                            c.ruVoiceAttached && c.ruSubtitleAttached
                                ? 'RU субтитры + голос'
                                : c.ruVoiceAttached
                                ? 'RU голос'
                                : 'RU субтитры',
                          ),
                        ),
                      ),
                    if (showBufferHud) _buildBufferHud(theme, c.cacheStats!),
                  ],
                ),
              ),
            ),
            Expanded(
              child: Center(
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    IconButton.filledTonal(
                      tooltip: 'Назад на 10 секунд',
                      iconSize: 30,
                      onPressed: () => unawaited(
                        _seekRelative(const Duration(seconds: -10)),
                      ),
                      icon: const Icon(Icons.replay_10),
                    ),
                    const SizedBox(width: 18),
                    if (c.buffering || c.preparing)
                      const SizedBox(
                        width: 64,
                        height: 64,
                        child: Padding(
                          padding: EdgeInsets.all(12),
                          child: CircularProgressIndicator(color: Colors.white),
                        ),
                      )
                    else
                      IconButton.filled(
                        focusNode: _playFocus,
                        tooltip: c.playing ? 'Пауза' : 'Смотреть',
                        iconSize: 42,
                        onPressed: () => unawaited(_togglePlay()),
                        icon: Icon(
                          c.playing
                              ? Icons.pause_rounded
                              : Icons.play_arrow_rounded,
                        ),
                      ),
                    const SizedBox(width: 18),
                    IconButton.filledTonal(
                      tooltip: 'Вперёд на 10 секунд',
                      iconSize: 30,
                      onPressed: () =>
                          unawaited(_seekRelative(const Duration(seconds: 10))),
                      icon: const Icon(Icons.forward_10),
                    ),
                  ],
                ),
              ),
            ),
            DecoratedBox(
              decoration: const BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.bottomCenter,
                  end: Alignment.topCenter,
                  colors: [Color(0xCC000000), Color(0x00000000)],
                ),
              ),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 20, 12, 8),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Row(
                      children: [
                        Text(
                          formatPlaybackTime(_dragPosition ?? c.position),
                          style: const TextStyle(
                            color: Colors.white,
                            fontFeatures: [FontFeature.tabularFigures()],
                          ),
                        ),
                        Expanded(
                          child: Slider(
                            value: sliderValue,
                            max: sliderMax,
                            onChanged: durationMs <= 0
                                ? null
                                : (value) => setState(
                                    () => _dragPosition = Duration(
                                      milliseconds: value.round(),
                                    ),
                                  ),
                            onChangeStart: (_) => _hideTimer?.cancel(),
                            onChangeEnd: (value) {
                              setState(() => _dragPosition = null);
                              unawaited(
                                c.seek(Duration(milliseconds: value.round())),
                              );
                              _scheduleHide();
                            },
                          ),
                        ),
                        Text(
                          formatPlaybackTime(c.duration),
                          style: const TextStyle(
                            color: Colors.white,
                            fontFeatures: [FontFeature.tabularFigures()],
                          ),
                        ),
                      ],
                    ),
                    SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: [
                          _controlButton(
                            icon: Icons.swap_horiz,
                            label: 'Источники',
                            onPressed: () => _openSourcesSheet(context),
                          ),
                          _controlButton(
                            icon: Icons.subtitles_outlined,
                            label: 'Дорожки',
                            onPressed: () => _openTracksSheet(context),
                          ),
                          if (!_isTrailer && c.request?.profileType != 'vault')
                            _controlButton(
                              icon: Icons.translate,
                              label: 'RU-локализация',
                              onPressed: () => _openLocalizationSheet(context),
                            ),
                          if (!_isTrailer && c.request?.profileType != 'vault')
                            _controlButton(
                              icon: Icons.content_cut,
                              label: 'Метки',
                              onPressed: () => _openSkipMarkersSheet(context),
                            ),
                          _controlButton(
                            icon: Icons.speed,
                            label: c.playbackRate == 1.0
                                ? 'Скорость 1×'
                                : 'Скорость ${c.playbackRate}×',
                            onPressed: () => _openSpeedSheet(context),
                          ),
                          _controlButton(
                            icon: c.muted
                                ? Icons.volume_off
                                : c.playing
                                ? Icons.volume_up
                                : Icons.volume_down,
                            label: '${c.volume.round()}%',
                            onPressed: () => unawaited(c.toggleMute()),
                          ),
                          if (widget.onOpenDownloads != null)
                            _controlButton(
                              icon: Icons.download_outlined,
                              label: 'Скачать',
                              onPressed: () {
                                Navigator.of(context).maybePop();
                                widget.onOpenDownloads?.call();
                              },
                            ),
                          if (_pipSupported)
                            _controlButton(
                              icon: Icons.picture_in_picture_alt,
                              label: 'В окне',
                              onPressed: () => unawaited(_enterPip()),
                            ),
                          _controlButton(
                            icon: _immersive
                                ? Icons.fullscreen_exit
                                : Icons.fullscreen,
                            label: _immersive ? 'Обычный' : 'Во весь экран',
                            onPressed: () => unawaited(_toggleImmersive()),
                          ),
                          _controlButton(
                            icon: Icons.bedtime_outlined,
                            label: c.sleepTimerActive
                                ? 'Сон ${formatPlaybackTime(c.sleepTimerRemaining!)}'
                                : 'Таймер сна',
                            onPressed: () =>
                                unawaited(_openSleepSheet(context)),
                          ),
                          _controlButton(
                            icon: Icons.lock_outline,
                            label: 'Блокировка',
                            onPressed: _lockScreen,
                          ),
                          if (_externalPlayer.supported)
                            _controlButton(
                              icon: Icons.open_in_new,
                              label: 'Внешний плеер',
                              onPressed: () =>
                                  unawaited(_launchExternalPlayer()),
                            ),
                          _controlButton(
                            icon: Icons.keyboard_outlined,
                            label: 'Клавиши',
                            onPressed: () =>
                                unawaited(_openHotkeysSheet(context)),
                          ),
                          _controlButton(
                            key: const ValueKey('player-delay-button'),
                            icon: Icons.sync,
                            label: 'Синхр.',
                            tooltip: 'Задержка звука и субтитров',
                            onPressed: () =>
                                unawaited(_openDelaySheet(context)),
                          ),
                          if (c.request?.profileType != 'vault' &&
                              c.request?.profileType != 'kids')
                            _controlButton(
                              key: const ValueKey('player-syncplay-button'),
                              icon: Icons.groups_outlined,
                              label: 'SyncPlay',
                              tooltip: 'Совместный просмотр (SyncPlay)',
                              onPressed: () =>
                                  unawaited(_openSyncPlaySheet(context)),
                            ),
                          if (widget.miniPlayer != null &&
                              c.playbackPreferences.miniPlayerEnabled &&
                              (c.request?.profileType ?? 'standard') ==
                                  'standard' &&
                              (c.activePlaybackUrl.isNotEmpty ||
                                  c.request != null))
                            _controlButton(
                              key: const ValueKey('player-minimize-button'),
                              icon: Icons.picture_in_picture_alt_outlined,
                              label: 'Свернуть',
                              tooltip: 'Свернуть в мини-плеер',
                              onPressed: _minimizeToMiniPlayer,
                            ),
                          _controlButton(
                            key: const ValueKey('player-sync-subtitles'),
                            icon: Icons.sync,
                            label: 'Синхронизировать субтитры',
                            tooltip: 'Автосинхронизация субтитров',
                            onPressed: c.syncingSubtitles
                                ? null
                                : () => unawaited(_syncSubtitles()),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _controlButton({
    Key? key,
    required IconData icon,
    required String label,
    required VoidCallback? onPressed,
    String? tooltip,
  }) {
    final button = TextButton.icon(
      key: key,
      style: TextButton.styleFrom(foregroundColor: Colors.white),
      onPressed: onPressed,
      icon: Icon(icon, size: 20),
      label: Text(label),
    );
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 2),
      child: tooltip == null
          ? button
          : Tooltip(message: tooltip, child: button),
    );
  }

  Widget _buildBufferHud(ThemeData theme, TorrentCacheStats stats) {
    final preloadSize = stats.preloadSize;
    final preloaded = stats.preloadedBytes;
    final percent = preloadSize > 0
        ? '${(stats.preloadRatio * 100).toStringAsFixed(0)}%'
        : '';
    String mb(int bytes) => '${(bytes / (1024 * 1024)).toStringAsFixed(1)} МБ';
    String speed(int bps) => '${(bps / (1024 * 1024)).toStringAsFixed(2)} МБ/с';
    final chips = <String>[
      if (stats.statString.isNotEmpty)
        stats.statString
      else if (stats.stat.isNotEmpty)
        'статус ${stats.stat}',
      if (stats.seeders > 0) 'сиды ${stats.seeders}',
      if (stats.peers > 0) 'пиры ${stats.peers}',
      if (stats.downloadSpeed > 0) '↓ ${speed(stats.downloadSpeed)}',
      if (preloadSize > 0)
        'буфер ${mb(preloaded)} / ${mb(preloadSize)}$percent'.trim(),
    ];
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: Colors.black.withValues(alpha: 0.65),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Icon(Icons.memory, size: 14, color: Colors.white70),
              const SizedBox(width: 4),
              Text(
                'Буфер TorrServer',
                style: theme.textTheme.labelSmall?.copyWith(
                  color: Colors.white,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ],
          ),
          const SizedBox(height: 2),
          Text(
            chips.isEmpty ? 'нет данных' : chips.join(' • '),
            style: const TextStyle(color: Colors.white70, fontSize: 11),
          ),
        ],
      ),
    );
  }

  Future<void> _openSourcesSheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final sources = _c.sources;
          return SafeArea(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: MediaQuery.of(context).size.height * 0.72,
              ),
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
                children: [
                  Text(
                    'Источники и зеркала',
                    style: Theme.of(context).textTheme.titleLarge
                        ?.copyWith(fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(height: 4),
                  const Text(
                    'Переключение сохраняет текущую позицию. При ошибке плеер '
                    'автоматически пробует следующий источник.',
                  ),
                  const SizedBox(height: 12),
                  if (sources.isEmpty)
                    const ListTile(
                      leading: Icon(Icons.info_outline),
                      title: Text('Источники недоступны'),
                    ),
                  for (var i = 0; i < sources.length; i++)
                    Card(
                      child: ListTile(
                        selected: i == _c.activeIndex,
                        leading: Icon(
                          i == _c.activeIndex
                              ? Icons.play_circle
                              : Icons.stream,
                        ),
                        title: Text(
                          sources[i].title.isEmpty
                              ? sources[i].sourceId
                              : sources[i].title,
                        ),
                        subtitle: Text(
                          [
                            sources[i].providerName,
                            sources[i].quality,
                            sources[i].sourceType,
                            if (sources[i].seeders != null)
                              'сиды ${sources[i].seeders}',
                            if (sources[i].hasRuSubs) 'RU субтитры',
                            if (sources[i].hasRuVoice)
                              'RU: ${sources[i].voiceStudio}',
                          ].where((e) => e.trim().isNotEmpty).join(' • '),
                        ),
                        onTap: () {
                          Navigator.of(sheetContext).pop();
                          unawaited(_c.switchSource(i));
                        },
                      ),
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
    _showControls();
  }

  Future<void> _openTracksSheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final theme = Theme.of(context);
          final c = _c;
          return SafeArea(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: MediaQuery.of(context).size.height * 0.8,
              ),
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
                children: [
                  Text(
                    'Дорожки',
                    style: theme.textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    'Аудио',
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  ListTile(
                    leading: const Icon(Icons.auto_awesome),
                    title: const Text('Авто (по умолчанию)'),
                    trailing: c.selectedAudioTrackId == 'auto'
                        ? const Icon(Icons.check_circle)
                        : null,
                    onTap: () => unawaited(c.selectAudioTrack('auto')),
                  ),
                  if (c.audioTracks.isEmpty)
                    const ListTile(
                      leading: Icon(Icons.info_outline),
                      title: Text('Встроенные аудиодорожки ещё не определены'),
                    ),
                  for (final track in c.audioTracks)
                    ListTile(
                      leading: const Icon(Icons.audiotrack),
                      title: Text(track.displayTitle),
                      trailing: c.selectedAudioTrackId == track.id
                          ? const Icon(Icons.check_circle)
                          : null,
                      onTap: () => unawaited(c.selectAudioTrack(track.id)),
                    ),
                  const Divider(),
                  Text(
                    'Субтитры',
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  ListTile(
                    leading: const Icon(Icons.subtitles_off),
                    title: const Text('Выключить'),
                    trailing: c.selectedSubtitleTrackId == 'no'
                        ? const Icon(Icons.check_circle)
                        : null,
                    onTap: () => unawaited(c.selectSubtitleTrack('no')),
                  ),
                  ListTile(
                    leading: const Icon(Icons.auto_awesome),
                    title: const Text('Авто (встроенные)'),
                    trailing: c.selectedSubtitleTrackId == 'auto'
                        ? const Icon(Icons.check_circle)
                        : null,
                    onTap: () => unawaited(c.selectSubtitleTrack('auto')),
                  ),
                  if (c.ruSubtitleAttached)
                    ListTile(
                      leading: const Icon(Icons.translate),
                      title: const Text('Русские (RU-локализация)'),
                      trailing: c.selectedSubtitleTrackId == 'ru-localization'
                          ? const Icon(Icons.check_circle)
                          : null,
                      onTap: () =>
                          unawaited(c.selectSubtitleTrack('ru-localization')),
                    ),
                  for (final track in c.subtitleTracks)
                    if (track.id != 'ru-localization')
                      ListTile(
                        leading: Icon(
                          track.isExternal ? Icons.translate : Icons.subtitles,
                        ),
                        title: Text(track.displayTitle),
                        trailing: c.selectedSubtitleTrackId == track.id
                            ? const Icon(Icons.check_circle)
                            : null,
                        onTap: () => unawaited(c.selectSubtitleTrack(track.id)),
                      ),
                  if (c.subtitleTracks.isEmpty && !c.ruSubtitleAttached)
                    const ListTile(
                      leading: Icon(Icons.info_outline),
                      title: Text('Встроенные субтитры не найдены'),
                      subtitle: Text(
                        'Можно создать русские субтитры через RU-локализацию.',
                      ),
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
    _showControls();
  }

  Future<void> _openSpeedSheet(BuildContext context) async {
    _hideTimer?.cancel();
    const speeds = [0.5, 0.75, 1.0, 1.25, 1.5, 2.0];
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            const ListTile(
              leading: Icon(Icons.speed),
              title: Text('Скорость воспроизведения'),
            ),
            for (final speed in speeds)
              ListTile(
                title: Text('${_formatRate(speed)}×'),
                trailing: _c.playbackRate == speed
                    ? const Icon(Icons.check_circle)
                    : null,
                onTap: () {
                  Navigator.of(sheetContext).pop();
                  unawaited(_c.setRate(speed));
                },
              ),
          ],
        ),
      ),
    );
    _showControls();
  }

  static String _formatRate(double rate) {
    if (rate == rate.roundToDouble()) return rate.toStringAsFixed(0);
    return rate
        .toStringAsFixed(2)
        .replaceFirst(RegExp(r'0+$'), '')
        .replaceFirst(RegExp(r'\.$'), '');
  }

  Future<void> _runSkipMarkerAction(
    Future<bool> Function() action,
    String successMessage,
  ) async {
    final ok = await action();
    if (!mounted) return;
    if (ok) {
      _showSnack(successMessage);
    } else {
      final error = _c.notice;
      _showSnack(
        error != null && error.trim().isNotEmpty
            ? error
            : 'Не удалось сохранить метки пропуска',
      );
    }
  }

  Future<void> _openSkipMarkersSheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final theme = Theme.of(context);
          final c = _c;
          final local = c.localSkipMarkers;
          String interval(Duration start, Duration? end) {
            final from = formatPlaybackTime(start);
            if (end == null) return 'с $from';
            return '$from — ${formatPlaybackTime(end)}';
          }

          return SafeArea(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: MediaQuery.of(context).size.height * 0.8,
              ),
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
                children: [
                  Text(
                    'Метки пропуска',
                    style: theme.textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 6),
                  const Text(
                    'Поставьте видео на нужный момент и отметьте начало или '
                    'конец интро либо начало титров. Локальные метки '
                    'сохраняются для этого тайтла и имеют приоритет над '
                    'маркерами Hub.',
                  ),
                  const SizedBox(height: 10),
                  Text(
                    'Текущая позиция: ${formatPlaybackTime(c.position)}',
                    key: const ValueKey('skip-markers-position'),
                    style: theme.textTheme.titleSmall?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Card(
                    margin: EdgeInsets.zero,
                    child: Padding(
                      padding: const EdgeInsets.all(12),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            local.introStart == null
                                ? 'Интро: не отмечено'
                                : 'Интро: ${interval(local.introStart!, local.introEnd)}',
                            key: const ValueKey('skip-markers-intro-summary'),
                          ),
                          const SizedBox(height: 4),
                          Text(
                            local.creditsStart == null
                                ? 'Титры: не отмечены'
                                : 'Титры: ${interval(local.creditsStart!, null)}',
                            key: const ValueKey('skip-markers-credits-summary'),
                          ),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      FilledButton.tonalIcon(
                        key: const ValueKey('skip-markers-intro-start-button'),
                        onPressed: () => unawaited(
                          _runSkipMarkerAction(
                            c.saveIntroStartHere,
                            'Начало интро отмечено',
                          ),
                        ),
                        icon: const Icon(Icons.flag_outlined),
                        label: const Text('Начало интро'),
                      ),
                      FilledButton.tonalIcon(
                        key: const ValueKey('skip-markers-intro-end-button'),
                        onPressed: () => unawaited(
                          _runSkipMarkerAction(
                            c.saveIntroEndHere,
                            'Конец интро отмечен',
                          ),
                        ),
                        icon: const Icon(Icons.outlined_flag),
                        label: const Text('Конец интро'),
                      ),
                      FilledButton.tonalIcon(
                        key: const ValueKey('skip-markers-credits-button'),
                        onPressed: () => unawaited(
                          _runSkipMarkerAction(
                            c.saveCreditsStartHere,
                            'Начало титров отмечено',
                          ),
                        ),
                        icon: const Icon(Icons.flag),
                        label: const Text('Начало титров'),
                      ),
                      OutlinedButton.icon(
                        key: const ValueKey('skip-markers-clear-button'),
                        onPressed: () => unawaited(
                          _runSkipMarkerAction(
                            c.clearLocalSkipMarkers,
                            'Локальные метки очищены',
                          ),
                        ),
                        icon: const Icon(Icons.delete_outline),
                        label: const Text('Очистить метки'),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  Text(
                    'Совет: чтобы пропускать заставку, отметьте её начало и '
                    'конец — кнопка «Пропустить интро» появится при просмотре '
                    'этого отрезка.',
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    _showControls();
  }

  void _minimizeToMiniPlayer() {
    final mini = widget.miniPlayer;
    if (mini == null) return;
    // Only the standard profile may keep a session alive over the shell:
    // Vault media (18+) and Kids sessions must not leak into the mini-player.
    if ((_c.request?.profileType ?? 'standard') != 'standard') return;
    if (!_c.playbackPreferences.miniPlayerEnabled) return;
    _hideTimer?.cancel();
    _keepControllerAlive = true;
    mini.attach(_c);
    Navigator.of(context).maybePop();
  }

  // Адаптировано из plezy/lib/widgets/video_controls/widgets/sync_offset_control.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
  static String _formatDelayValue(int milliseconds) {
    if (milliseconds == 0) return '+0 мс';
    final sign = milliseconds > 0 ? '+' : '−';
    return '$sign${milliseconds.abs()} мс';
  }

  Future<void> _openDelaySheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final theme = Theme.of(context);
          return SafeArea(
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    'Задержка звука и субтитров',
                    style: theme.textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 4),
                  const Text(
                    'Сдвигайте звук или субтитры, если они не совпадают с '
                    'видео. Шаг — 50 мс.',
                  ),
                  const SizedBox(height: 12),
                  _buildDelayRow(
                    title: 'Звук',
                    valueMs: _c.audioDelayMs,
                    keyPrefix: 'player-delay-audio',
                    onChanged: _c.setAudioDelay,
                  ),
                  const SizedBox(height: 10),
                  _buildDelayRow(
                    title: 'Субтитры',
                    valueMs: _c.subtitleDelayMs,
                    keyPrefix: 'player-delay-sub',
                    onChanged: _c.setSubtitleDelay,
                  ),
                  const SizedBox(height: 12),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: OutlinedButton.icon(
                      key: const ValueKey('player-delay-reset'),
                      onPressed: () => unawaited(_c.resetDelays()),
                      icon: const Icon(Icons.restart_alt),
                      label: const Text('Сбросить'),
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    _showControls();
  }

  Widget _buildDelayRow({
    required String title,
    required int valueMs,
    required String keyPrefix,
    required Future<void> Function(int) onChanged,
  }) {
    final compactStyle = OutlinedButton.styleFrom(
      minimumSize: const Size(64, 40),
      padding: const EdgeInsets.symmetric(horizontal: 8),
    );
    return Row(
      children: [
        SizedBox(
          width: 76,
          child: Text(
            title,
            style: const TextStyle(fontWeight: FontWeight.w600),
          ),
        ),
        Expanded(
          child: Wrap(
            alignment: WrapAlignment.end,
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: 8,
            runSpacing: 4,
            children: [
              OutlinedButton(
                key: ValueKey('$keyPrefix-minus'),
                style: compactStyle,
                onPressed: () => unawaited(onChanged(valueMs - 50)),
                child: const Text('−50 мс'),
              ),
              SizedBox(
                width: 80,
                child: Text(
                  _formatDelayValue(valueMs),
                  key: ValueKey('$keyPrefix-value'),
                  textAlign: TextAlign.center,
                  style: const TextStyle(
                    fontWeight: FontWeight.w700,
                    fontFeatures: [FontFeature.tabularFigures()],
                  ),
                ),
              ),
              OutlinedButton(
                key: ValueKey('$keyPrefix-plus'),
                style: compactStyle,
                onPressed: () => unawaited(onChanged(valueMs + 50)),
                child: const Text('+50 мс'),
              ),
            ],
          ),
        ),
      ],
    );
  }

  SyncPlaySession _ensureSyncPlaySession() {
    final existing = _syncPlaySession;
    if (existing != null) return existing;
    final factory = widget.syncPlaySessionFactory;
    final session = factory != null
        ? factory()
        : SyncPlaySession(
            api: _c.api,
            settings: () => _c.hub.settings,
            controller: () => _c,
          );
    _syncPlaySession = session;
    return session;
  }

  // Адаптировано из plezy/lib/watch_together/widgets/watch_session_sheet.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
  Future<void> _openSyncPlaySheet(BuildContext context) async {
    _hideTimer?.cancel();
    if (widget.syncPlaySessionFactory == null &&
        !_c.hub.settings.hasConnection) {
      _showSnack('Hub не настроен — совместный просмотр недоступен');
      _showControls();
      return;
    }
    final session = _ensureSyncPlaySession();
    final codeController = TextEditingController();
    Future<void> submitJoin() async {
      await session.joinRoom(codeController.text);
    }

    try {
      await showModalBottomSheet<void>(
        context: context,
        showDragHandle: true,
        isScrollControlled: true,
        builder: (sheetContext) => AnimatedBuilder(
          animation: session,
          builder: (context, _) {
            final theme = Theme.of(context);
            return SafeArea(
              child: Padding(
                padding: EdgeInsets.only(
                  bottom: MediaQuery.viewInsetsOf(context).bottom,
                ),
                child: SingleChildScrollView(
                  padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Text(
                        'Совместный просмотр',
                        style: theme.textTheme.titleLarge?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      const SizedBox(height: 4),
                      const Text(
                        'Создайте комнату или введите код, чтобы смотреть '
                        'вместе. Ведущий управляет воспроизведением, '
                        'остальные синхронизируются автоматически.',
                      ),
                      if (session.error != null) ...[
                        const SizedBox(height: 8),
                        Text(
                          session.error!,
                          key: const ValueKey('syncplay-error'),
                          style: TextStyle(color: theme.colorScheme.error),
                        ),
                      ],
                      const SizedBox(height: 12),
                      if (!session.active) ...[
                        FilledButton.icon(
                          key: const ValueKey('syncplay-create-button'),
                          onPressed: () => unawaited(session.createRoom()),
                          icon: const Icon(Icons.add),
                          label: const Text('Создать комнату'),
                        ),
                        const SizedBox(height: 12),
                        TextField(
                          key: const ValueKey('syncplay-room-field'),
                          controller: codeController,
                          textCapitalization: TextCapitalization.characters,
                          decoration: const InputDecoration(
                            labelText: 'Код комнаты',
                            hintText: 'Например, ABC123',
                            border: OutlineInputBorder(),
                          ),
                          onSubmitted: (_) => unawaited(submitJoin()),
                        ),
                        const SizedBox(height: 8),
                        FilledButton.tonalIcon(
                          key: const ValueKey('syncplay-join-button'),
                          onPressed: () => unawaited(submitJoin()),
                          icon: const Icon(Icons.login),
                          label: const Text('Присоединиться'),
                        ),
                      ] else ...[
                        Center(
                          child: Column(
                            children: [
                              Text(
                                'Код комнаты',
                                style: theme.textTheme.labelLarge?.copyWith(
                                  color: theme.colorScheme.onSurfaceVariant,
                                ),
                              ),
                              const SizedBox(height: 4),
                              SelectableText(
                                session.roomId ?? '',
                                key: const ValueKey('syncplay-room-code'),
                                style: theme.textTheme.displaySmall?.copyWith(
                                  fontWeight: FontWeight.w800,
                                  letterSpacing: 6,
                                ),
                              ),
                              const SizedBox(height: 8),
                              Text(
                                session.statusLabel,
                                style: theme.textTheme.titleMedium?.copyWith(
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                              const SizedBox(height: 4),
                              Text(
                                'Участники: ${session.members}',
                                style: theme.textTheme.bodyMedium,
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(height: 12),
                        OutlinedButton.icon(
                          key: const ValueKey('syncplay-leave-button'),
                          onPressed: () => unawaited(session.leave()),
                          icon: const Icon(Icons.logout),
                          label: const Text('Выйти'),
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            );
          },
        ),
      );
    } finally {
      codeController.dispose();
      if (!session.active && identical(_syncPlaySession, session)) {
        _syncPlaySession = null;
        session.dispose();
      }
      _showControls();
    }
  }

  Future<void> _openLocalizationSheet(BuildContext context) async {
    _hideTimer?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final theme = Theme.of(context);
          final c = _c;
          final running = c.localizationPhase == LocalizationPhase.running;
          return SafeArea(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: MediaQuery.of(context).size.height * 0.8,
              ),
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
                children: [
                  Text(
                    'RU-локализация',
                    style: theme.textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 6),
                  const Text(
                    'Если в потоке нет русской озвучки или субтитров, Hub '
                    'переведёт субтитры (Bergamot) и при необходимости озвучит '
                    'их голосом (Piper). Оригинальная дорожка приглушается.',
                  ),
                  const SizedBox(height: 12),
                  if (c.localizationPhase != LocalizationPhase.idle) ...[
                    Row(
                      children: [
                        Icon(
                          switch (c.localizationPhase) {
                            LocalizationPhase.running => Icons.hourglass_top,
                            LocalizationPhase.ready => Icons.check_circle,
                            LocalizationPhase.degraded => Icons.warning_amber,
                            LocalizationPhase.failed => Icons.error_outline,
                            LocalizationPhase.idle => Icons.translate,
                          },
                          color: c.localizationPhase == LocalizationPhase.failed
                              ? theme.colorScheme.error
                              : theme.colorScheme.primary,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            c.localizationStage.isEmpty
                                ? c.localizationPhase.name
                                : c.localizationStage,
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                      ],
                    ),
                    if (running) ...[
                      const SizedBox(height: 8),
                      LinearProgressIndicator(
                        value: c.localizationProgress > 0
                            ? c.localizationProgress / 100
                            : null,
                      ),
                      const SizedBox(height: 4),
                      Text('${c.localizationProgress}%'),
                    ],
                    if (c.localizationMessage.isNotEmpty) ...[
                      const SizedBox(height: 8),
                      Text(
                        c.localizationMessage,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: c.localizationPhase == LocalizationPhase.failed
                              ? theme.colorScheme.error
                              : theme.colorScheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                    const SizedBox(height: 12),
                  ],
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      for (final mode in const [
                        LocalizationMode.subtitles,
                        LocalizationMode.voice,
                        LocalizationMode.both,
                      ])
                        FilledButton.tonalIcon(
                          onPressed: running
                              ? null
                              : () =>
                                    unawaited(c.startLocalization(mode: mode)),
                          icon: Icon(
                            mode == LocalizationMode.subtitles
                                ? Icons.subtitles
                                : mode == LocalizationMode.voice
                                ? Icons.record_voice_over
                                : Icons.subtitles,
                          ),
                          label: Text(mode.label),
                        ),
                    ],
                  ),
                  if (running) ...[
                    const SizedBox(height: 10),
                    OutlinedButton.icon(
                      onPressed: c.cancelLocalization,
                      icon: const Icon(Icons.cancel_outlined),
                      label: const Text('Отменить задание'),
                    ),
                  ],
                  if (c.ruVoiceAttached) ...[
                    const SizedBox(height: 10),
                    OutlinedButton.icon(
                      onPressed: () => unawaited(c.disableVoiceOver()),
                      icon: const Icon(Icons.volume_off),
                      label: const Text('Выключить голосовую дорожку'),
                    ),
                  ],
                ],
              ),
            ),
          );
        },
      ),
    );
    _showControls();
  }
}
