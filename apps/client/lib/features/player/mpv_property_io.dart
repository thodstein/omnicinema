import 'package:media_kit/media_kit.dart';

import 'mpv_property_target.dart';

/// Sets an mpv runtime property on native platforms.
Future<bool> setMpvProperty(
  Player player,
  String property,
  String value,
) async {
  final platform = player.platform;
  try {
    if (platform is NativePlayer) {
      await platform.setProperty(property, value);
      return true;
    }
    if (platform is MpvPropertyTarget) {
      await (platform as MpvPropertyTarget).setProperty(property, value);
      return true;
    }
  } catch (_) {
    // Property/build may be unsupported on this platform — best-effort.
    return false;
  }
  return false;
}

/// Reads an mpv runtime property on native platforms; `null` when unavailable.
Future<String?> getMpvProperty(Player player, String property) async {
  final platform = player.platform;
  try {
    if (platform is NativePlayer) {
      return await platform.getProperty(property);
    }
    if (platform is MpvPropertyTarget) {
      return await (platform as MpvPropertyTarget).getProperty(property);
    }
  } catch (_) {
    // Property/build may be unsupported on this platform — best-effort.
    return null;
  }
  return null;
}
