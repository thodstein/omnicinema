/// Raw mpv property adapter implemented by non-`NativePlayer` platform
/// objects (for example lightweight test doubles without libmpv).
///
/// `NativePlayer` already exposes `setProperty`/`getProperty`; this interface
/// lets the property helpers accept an alternative implementation without
/// importing `media_kit` here.
abstract class MpvPropertyTarget {
  Future<void> setProperty(String property, String value);

  Future<String> getProperty(String property);
}
