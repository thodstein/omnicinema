import 'tv_platform.dart';

/// Web/PWA has no Android TV launcher channels or voice search hand-off.
TvPlatform createDefaultTvPlatform() => const UnsupportedTvPlatform();
