import 'package:media_kit/media_kit.dart';

/// Web/HTML backend has no libmpv properties.
Future<bool> setMpvProperty(
  Player player,
  String property,
  String value,
) async => false;
