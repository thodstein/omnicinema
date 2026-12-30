import 'package:media_kit/media_kit.dart';

import 'mpv_property_stub.dart'
    if (dart.library.io) 'mpv_property_io.dart'
    as impl;

/// Sets a raw mpv property on native platforms (no-op on web).
///
/// Used for runtime options such as `audio-spdif` that have no dedicated
/// media_kit API and are not available on the HTML `<video>` backend.
Future<bool> setMpvProperty(Player player, String property, String value) =>
    impl.setMpvProperty(player, property, value);
