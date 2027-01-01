import 'dart:math' as math;

import 'package:flutter/painting.dart';

import '../features/settings/playback_preferences.dart';

/// Hard poster cache cap (MiB) applied while low-memory mode is on.
///
/// Адаптировано из donors/kazumi (low-memory mode) — идея, реализация на Dart
/// с нуля (docs/11_OPEN_SOURCE_DONORS.md §6).
const int lowMemoryPosterCacheCapMb = 96;

/// Image cache entry limit in normal mode.
const int defaultImageCacheMaximumSize = 300;

/// Image cache entry limit while low-memory mode is on.
const int lowMemoryImageCacheMaximumSize = 120;

/// Effective poster cache limit in MiB for [preferences]: the stored limit
/// clamped to 64..1024, additionally capped at [lowMemoryPosterCacheCapMb]
/// while low-memory mode is on.
int effectivePosterCacheLimitMb(PlaybackPreferences preferences) =>
    effectivePosterCacheLimitFor(
      lowMemoryMode: preferences.lowMemoryMode,
      posterCacheLimitMb: preferences.posterCacheLimitMb,
    );

/// Same as [effectivePosterCacheLimitMb] for callers holding individual
/// control values (e.g. the settings screen while editing before save).
int effectivePosterCacheLimitFor({
  required bool lowMemoryMode,
  required int posterCacheLimitMb,
}) {
  final clamped = PlaybackPreferences.clampPosterCacheLimitMb(
    posterCacheLimitMb,
  );
  if (!lowMemoryMode) return clamped;
  return math.min(clamped, lowMemoryPosterCacheCapMb);
}

/// Applies [preferences] to the global Flutter image cache
/// ([PaintingBinding.imageCache]) and returns the effective limit in MiB.
int applyImageCachePolicy(PlaybackPreferences preferences) =>
    applyImageCachePolicyTo(PaintingBinding.instance.imageCache, preferences);

/// Testable core of [applyImageCachePolicy]: sets `maximumSizeBytes`
/// (MiB → bytes) and `maximumSize` (entry count) on [cache]. When the policy
/// shrinks either budget (for example switching to low-memory mode), the
/// cached and live images are cleared immediately to free memory.
int applyImageCachePolicyTo(ImageCache cache, PlaybackPreferences preferences) {
  final effectiveMb = effectivePosterCacheLimitMb(preferences);
  final bytes = effectiveMb * 1024 * 1024;
  final maxEntries = preferences.lowMemoryMode
      ? lowMemoryImageCacheMaximumSize
      : defaultImageCacheMaximumSize;
  final shrinking =
      bytes < cache.maximumSizeBytes || maxEntries < cache.maximumSize;
  cache.maximumSizeBytes = bytes;
  cache.maximumSize = maxEntries;
  if (shrinking) {
    cache.clear();
    cache.clearLiveImages();
  }
  return effectiveMb;
}
