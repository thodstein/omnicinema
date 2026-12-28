import '../../data/library_repository.dart';
import 'localization_clip_cache_contract.dart';
import 'localization_clip_cache_io.dart'
    if (dart.library.js_interop) 'localization_clip_cache_web.dart'
    as impl;

export 'localization_clip_cache_contract.dart';

/// Creates the platform-specific cue clip cache:
/// files on Mobile/Desktop, Drift/IndexedDB blobs on Web.
LocalizationClipCache createDefaultLocalizationClipCache({
  LibraryRepository? library,
}) => impl.createDefaultLocalizationClipCache(library: library);
