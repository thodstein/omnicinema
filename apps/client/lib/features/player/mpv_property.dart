import 'package:media_kit/media_kit.dart';

import 'mpv_property_stub.dart'
    if (dart.library.io) 'mpv_property_io.dart'
    as impl;

export 'mpv_property_target.dart' show MpvPropertyTarget;

/// Sets a raw mpv property on native platforms (no-op on web).
///
/// Used for runtime options such as `audio-spdif`, `tone-mapping` or
/// `secondary-sid` that have no dedicated media_kit API and are not available
/// on the HTML `<video>` backend.
Future<bool> setMpvProperty(Player player, String property, String value) =>
    impl.setMpvProperty(player, property, value);

/// Reads a raw mpv property on native platforms.
///
/// Returns `null` on web or when the property/player is unavailable.
Future<String?> getMpvProperty(Player player, String property) =>
    impl.getMpvProperty(player, property);
