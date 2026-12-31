import 'tv_platform.dart';
import 'tv_platform_stub.dart'
    if (dart.library.io) 'tv_platform_io.dart'
    if (dart.library.js_interop) 'tv_platform_web.dart'
    as impl;

/// Default [TvPlatform]: the method channel on IO/Android, the unsupported
/// no-op implementation on Web and stub targets.
TvPlatform createDefaultTvPlatform() => impl.createDefaultTvPlatform();
