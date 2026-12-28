import 'package:media_kit/media_kit.dart';

/// HTML video does not expose MKV chapters; intro/credits markers still come
/// from the Hub provider.
Future<bool> observeMpvChapters(
  Player player,
  void Function(String raw) onChapters,
) async {
  return false;
}
