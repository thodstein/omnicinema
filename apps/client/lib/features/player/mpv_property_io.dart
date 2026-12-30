import 'package:media_kit/media_kit.dart';

/// Sets an mpv runtime property on native platforms.
Future<bool> setMpvProperty(
  Player player,
  String property,
  String value,
) async {
  final platform = player.platform;
  if (platform is! NativePlayer) return false;
  try {
    await platform.setProperty(property, value);
    return true;
  } catch (_) {
    // Property/build may be unsupported on this platform — best-effort.
    return false;
  }
}
