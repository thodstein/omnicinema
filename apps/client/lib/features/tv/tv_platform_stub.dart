import 'tv_platform.dart';

/// Stub for targets without `dart:io` or web: Android TV integration is
/// unavailable, so every call is a graceful no-op.
TvPlatform createDefaultTvPlatform() => const UnsupportedTvPlatform();
