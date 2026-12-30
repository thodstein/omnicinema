import 'package:flutter/services.dart';

/// Standard display refresh rates used for automatic frame-rate switching.
const List<double> standardRefreshRates = <double>[
  23.976,
  24,
  25,
  30,
  48,
  50,
  60,
];

/// Rounds a video frame rate to the nearest standard refresh rate.
///
/// Returns `null` when [fps] is not a valid positive frame rate.
double? nearestStandardRefreshRate(double fps) {
  if (!fps.isFinite || fps <= 0) return null;
  var best = standardRefreshRates.first;
  var bestDelta = (fps - best).abs();
  for (final rate in standardRefreshRates.skip(1)) {
    final delta = (fps - rate).abs();
    if (delta < bestDelta) {
      best = rate;
      bestDelta = delta;
    }
  }
  return best;
}

/// Platform boundary for display refresh-rate switching (AFR) on Android TV.
abstract class DisplayModeService {
  /// Requests a display mode matching [refreshRate] (Hz). Returns true when
  /// the platform applied the mode; false on unsupported platforms/errors.
  Future<bool> setPreferredDisplayMode(double refreshRate);

  /// Restores the system default display mode.
  Future<void> clearPreferredDisplayMode();
}

class MethodChannelDisplayMode implements DisplayModeService {
  const MethodChannelDisplayMode();

  static const MethodChannel channel = MethodChannel(
    'com.thodstein.omnicinema/display',
  );

  @override
  Future<bool> setPreferredDisplayMode(double refreshRate) async {
    if (!refreshRate.isFinite || refreshRate <= 0) return false;
    try {
      return await channel.invokeMethod<bool>('setPreferredDisplayMode', {
            'refreshRate': refreshRate,
          }) ??
          false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<void> clearPreferredDisplayMode() async {
    try {
      await channel.invokeMethod<void>('clearPreferredDisplayMode');
    } on MissingPluginException {
      // Not supported on this platform.
    } on PlatformException {
      // Best-effort reset.
    }
  }
}

/// No-op implementation for tests and platforms without display-mode support.
class NoopDisplayMode implements DisplayModeService {
  const NoopDisplayMode();

  @override
  Future<bool> setPreferredDisplayMode(double refreshRate) async => false;

  @override
  Future<void> clearPreferredDisplayMode() async {}
}
