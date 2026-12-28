import 'package:media_kit/media_kit.dart';

import 'mpv_chapters_io.dart'
    if (dart.library.js_interop) 'mpv_chapters_web.dart'
    as impl;

Future<bool> observeMpvChapters(
  Player player,
  void Function(String raw) onChapters,
) => impl.observeMpvChapters(player, onChapters);
