import 'package:media_kit/media_kit.dart';

/// HTML video does not expose mpv frame-rate properties; AFR falls back to 0.
Future<bool> observeMpvFps(
  Player player,
  void Function(String property, double fps) onFps,
) async {
  return false;
}
