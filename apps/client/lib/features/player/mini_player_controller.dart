import 'package:flutter/foundation.dart';

import 'player_controller.dart';

/// Owns the single playback session that continues in the in-app mini-player
/// after the full-screen player is minimized.
///
/// The full-screen `PlayerScreen` attaches its controller here instead of
/// disposing it when the user minimizes playback; the mini-player overlay
/// shown by `AppShell` keeps rendering the same [PlayerController] (and its
/// backend video surface). Closing the mini-player disposes the controller and
/// releases TorrServer RAM.
class MiniPlayerController extends ChangeNotifier {
  PlayerController? _controller;

  /// The controller currently shown in the mini-player, or null when hidden.
  PlayerController? get controller => _controller;

  bool get isActive => _controller != null;

  /// Shows [controller] in the mini-player. A previously attached controller
  /// (if different) is disposed so no playback session leaks.
  void attach(PlayerController controller) {
    if (identical(_controller, controller)) return;
    final previous = _controller;
    _controller = controller;
    if (previous != null) {
      previous.dispose();
    }
    notifyListeners();
  }

  /// Removes and returns the active controller without disposing it (used
  /// when expanding the mini-player back to full screen).
  PlayerController? detach() {
    final current = _controller;
    if (current == null) return null;
    _controller = null;
    notifyListeners();
    return current;
  }

  /// Stops playback and disposes the attached controller.
  void close() {
    final current = _controller;
    if (current == null) return;
    _controller = null;
    current.dispose();
    notifyListeners();
  }

  @override
  void dispose() {
    final current = _controller;
    _controller = null;
    current?.dispose();
    super.dispose();
  }
}
