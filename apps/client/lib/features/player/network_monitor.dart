import 'dart:math' as math;

/// Advice emitted by [NetworkSpeedMonitor] after a new throughput sample.
enum SpeedAdvice { none, slow, recovered }

/// Pure deterministic bitrate monitor for torrent playback (FR-TOR-03).
///
/// Samples are compared against [thresholdKbps] with hysteresis:
/// - [lowSamplesToTrigger] consecutive torrent samples strictly below the
///   threshold emit [SpeedAdvice.slow] once;
/// - after that, [recoverySamples] consecutive samples at or above
///   `thresholdKbps * recoveryFactor` (or a non-torrent sample) emit
///   [SpeedAdvice.recovered].
///
/// Negative samples are ignored (invalid input). Non-torrent samples reset the
/// low-sample streak and count as recovery so a direct/HLS stream never
/// triggers the slow-network suggestion.
class NetworkSpeedMonitor {
  NetworkSpeedMonitor({
    required int thresholdKbps,
    this.lowSamplesToTrigger = 2,
    double recoveryFactor = 1.3,
    this.recoverySamples = 2,
  }) : thresholdKbps = thresholdKbps < 1 ? 1 : thresholdKbps,
       recoveryFactor = recoveryFactor.isFinite && recoveryFactor > 0
           ? recoveryFactor
           : 1.3;

  /// Bitrate threshold in Kbit/s; samples strictly below it count as slow.
  final int thresholdKbps;

  /// Consecutive below-threshold torrent samples required to trigger slow.
  final int lowSamplesToTrigger;

  /// Recovery requires samples at or above `thresholdKbps * recoveryFactor`.
  final double recoveryFactor;

  /// Consecutive recovery samples required to clear the slow state.
  final int recoverySamples;

  int _belowStreak = 0;
  int _aboveStreak = 0;
  bool _slow = false;

  /// Whether the monitor currently considers the network slow.
  bool get isSlow => _slow;

  /// Current count of consecutive below-threshold samples (for diagnostics).
  int get belowStreak => _belowStreak;

  /// Current count of consecutive recovery samples (for diagnostics).
  int get aboveStreak => _aboveStreak;

  /// Minimum bitrate (Kbit/s) that counts as a recovery sample.
  double get recoveryThresholdKbps => thresholdKbps * recoveryFactor;

  /// Feeds one throughput sample in Kbit/s.
  ///
  /// [torrentActive] is `false` for non-torrent playback: it resets the slow
  /// state (emitting [SpeedAdvice.recovered] when the monitor was slow).
  SpeedAdvice addSample({required int kbps, required bool torrentActive}) {
    if (kbps < 0) return SpeedAdvice.none;
    if (!torrentActive) {
      _belowStreak = 0;
      _aboveStreak = 0;
      if (_slow) {
        _slow = false;
        return SpeedAdvice.recovered;
      }
      return SpeedAdvice.none;
    }
    if (_slow) {
      if (kbps >= recoveryThresholdKbps) {
        _aboveStreak++;
        if (_aboveStreak >= _effectiveRecoverySamples) {
          _slow = false;
          _aboveStreak = 0;
          _belowStreak = 0;
          return SpeedAdvice.recovered;
        }
      } else {
        _aboveStreak = 0;
      }
      return SpeedAdvice.none;
    }
    if (kbps < thresholdKbps) {
      _belowStreak++;
      if (_belowStreak >= _effectiveLowSamples) {
        _slow = true;
        _belowStreak = 0;
        _aboveStreak = 0;
        return SpeedAdvice.slow;
      }
    } else {
      _belowStreak = 0;
    }
    return SpeedAdvice.none;
  }

  int get _effectiveLowSamples =>
      lowSamplesToTrigger < 1 ? 1 : lowSamplesToTrigger;

  int get _effectiveRecoverySamples =>
      recoverySamples < 1 ? 1 : recoverySamples;

  /// Clears both streaks and the slow flag without emitting advice.
  void reset() {
    _belowStreak = 0;
    _aboveStreak = 0;
    _slow = false;
  }

  /// Converts a byte-per-second throughput value into Kbit/s (1 Kbit =
  /// 1000 bits). Invalid/negative/non-finite input yields 0.
  static int kbpsFromBytesPerSecond(num bytesPerSec) {
    if (!bytesPerSec.isFinite || bytesPerSec <= 0) return 0;
    final kbps = bytesPerSec * 8 / 1000;
    if (!kbps.isFinite) return 0;
    return math.max(0, kbps.round());
  }
}
