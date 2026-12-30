import 'package:media_kit/media_kit.dart';

import 'mpv_fps_io.dart'
    if (dart.library.js_interop) 'mpv_fps_web.dart'
    as impl;

export 'mpv_fps_value.dart' show parseMpvFpsValue;

/// Observes mpv video frame-rate properties (`estimated-vf-fps` and
/// `container-fps`) on native platforms.
///
/// Each property is observed at most once; unsupported properties are skipped
/// without failing the other one. Returns true when at least one property was
/// observed. On web returns false (HTML video has no mpv properties).
Future<bool> observeMpvFps(
  Player player,
  void Function(String property, double fps) onFps,
) => impl.observeMpvFps(player, onFps);
