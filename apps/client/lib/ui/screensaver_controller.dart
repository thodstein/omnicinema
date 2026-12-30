import 'dart:async';

import 'package:flutter/foundation.dart';

import '../features/settings/tv_preferences.dart';

/// Idle screensaver state machine for the TV/10-foot shell.
///
/// A single one-shot timer restarts on every pointer-down/key-down. When it
/// fires and the screensaver is enabled, [visible] becomes `true`; the next
/// user input hides the overlay and restarts the timer. Hover/pointer-move
/// events are intentionally ignored. The controller can be suspended while
/// Vault is open ([setSuppressed]).
class TvScreensaverController extends ChangeNotifier {
  TvScreensaverController({
    required this.preferences,
    this.timeoutOverride,
    this.canShow,
  }) {
    preferences.addListener(_onPreferencesChanged);
  }

  final TvPreferencesController preferences;

  /// Test/embedded override for the idle timeout (defaults to
  /// [TvPreferences.screensaverMinutes] minutes).
  final Duration? timeoutOverride;

  /// Optional predicate (e.g. the shell route is current). When it returns
  /// false the screensaver never appears, so a timer that elapsed behind a
  /// pushed player/library route does not surface after returning.
  final bool Function()? canShow;

  bool _visible = false;
  bool _started = false;
  bool _suppressed = false;
  bool _disposed = false;
  Timer? _timer;

  bool get visible => _visible;

  Duration get effectiveTimeout =>
      timeoutOverride ??
      Duration(minutes: preferences.value.screensaverMinutes);

  bool get _canShow =>
      _started &&
      !_suppressed &&
      preferences.value.screensaverEnabled &&
      !_disposed &&
      (canShow?.call() ?? true);

  /// Starts the idle countdown.
  void start() {
    _started = true;
    _restartTimer();
  }

  /// Stops the countdown (no timer stays pending).
  void stop() {
    _started = false;
    _timer?.cancel();
    _timer = null;
  }

  /// Registers real user input (pointer down or key down).
  void registerActivity() {
    if (_visible) {
      _visible = false;
      _notify();
    }
    _restartTimer();
  }

  /// Suppresses the screensaver while an exclusive screen (Vault) is active.
  void setSuppressed(bool value) {
    if (_suppressed == value) return;
    _suppressed = value;
    if (_suppressed && _visible) {
      _visible = false;
      _notify();
    }
    _restartTimer();
  }

  void _onPreferencesChanged() {
    if (_visible && !_canShow) {
      _visible = false;
      _notify();
    }
    _restartTimer();
  }

  void _restartTimer() {
    _timer?.cancel();
    _timer = null;
    if (!_canShow || _visible) return;
    _timer = Timer(effectiveTimeout, _onTimeout);
  }

  void _onTimeout() {
    _timer = null;
    if (!_canShow) {
      _restartTimer();
      return;
    }
    _visible = true;
    _notify();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _timer?.cancel();
    _timer = null;
    preferences.removeListener(_onPreferencesChanged);
    super.dispose();
  }
}
