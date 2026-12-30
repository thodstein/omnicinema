import 'package:media_kit/media_kit.dart';

import 'mpv_fps_value.dart';

/// Property names observed for the video frame rate, in priority order.
const List<String> mpvFpsProperties = <String>[
  'estimated-vf-fps',
  'container-fps',
];

/// Starts observing mpv frame-rate properties on native platforms.
Future<bool> observeMpvFps(
  Player player,
  void Function(String property, double fps) onFps,
) async {
  final platform = player.platform;
  if (platform is! NativePlayer) return false;
  var observedAny = false;
  for (final property in mpvFpsProperties) {
    try {
      await platform.observeProperty(property, (raw) async {
        onFps(property, parseMpvFpsValue(raw));
      });
      observedAny = true;
    } catch (_) {
      // Property may be unavailable in this mpv build — try the next one.
    }
  }
  return observedAny;
}
