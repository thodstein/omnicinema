import 'package:media_kit/media_kit.dart';

/// Starts observing mpv `chapter-list` on native platforms (MKV chapters).
Future<bool> observeMpvChapters(
  Player player,
  void Function(String raw) onChapters,
) async {
  final platform = player.platform;
  if (platform is! NativePlayer) return false;
  try {
    await platform.observeProperty('chapter-list', (raw) async {
      onChapters(raw);
    });
    return true;
  } catch (_) {
    return false;
  }
}
