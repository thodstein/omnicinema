import 'tv_platform.dart';

/// Default TV platform for IO targets: Android talks to the native bridge via
/// the `com.thodstein.omnicinema/tv` method channel; platforms without a
/// native handler (Windows/Linux/macOS) answer gracefully as unsupported.
TvPlatform createDefaultTvPlatform() => MethodChannelTvPlatform();
