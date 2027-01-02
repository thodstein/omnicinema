import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/player/network_monitor.dart';

void main() {
  group('NetworkSpeedMonitor', () {
    test(
      'ignores a single dip and triggers slow after consecutive samples',
      () {
        final monitor = NetworkSpeedMonitor(thresholdKbps: 1500);
        expect(
          monitor.addSample(kbps: 2000, torrentActive: true),
          SpeedAdvice.none,
        );
        // Single dip below the threshold is ignored.
        expect(
          monitor.addSample(kbps: 1000, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(
          monitor.addSample(kbps: 1600, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(monitor.isSlow, isFalse);
        // Exactly at the threshold is not slow.
        expect(
          monitor.addSample(kbps: 1500, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(
          monitor.addSample(kbps: 1499, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(
          monitor.addSample(kbps: 900, torrentActive: true),
          SpeedAdvice.slow,
        );
        expect(monitor.isSlow, isTrue);
        // Further low samples do not re-emit slow until recovery.
        expect(
          monitor.addSample(kbps: 100, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(monitor.isSlow, isTrue);
      },
    );

    test(
      'recovers only after recoverySamples at or above threshold * factor',
      () {
        final monitor = NetworkSpeedMonitor(
          thresholdKbps: 1000,
          recoveryFactor: 1.3,
          recoverySamples: 2,
        );
        monitor.addSample(kbps: 800, torrentActive: true);
        expect(
          monitor.addSample(kbps: 700, torrentActive: true),
          SpeedAdvice.slow,
        );
        // 1299 is just below 1300 recovery threshold -> no progress.
        expect(
          monitor.addSample(kbps: 1299, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(monitor.aboveStreak, 0);
        expect(
          monitor.addSample(kbps: 1300, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(monitor.aboveStreak, 1);
        // A dip resets the recovery streak.
        expect(
          monitor.addSample(kbps: 1000, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(monitor.aboveStreak, 0);
        expect(
          monitor.addSample(kbps: 1400, torrentActive: true),
          SpeedAdvice.none,
        );
        expect(
          monitor.addSample(kbps: 2000, torrentActive: true),
          SpeedAdvice.recovered,
        );
        expect(monitor.isSlow, isFalse);
        expect(
          monitor.addSample(kbps: 2000, torrentActive: true),
          SpeedAdvice.none,
        );
      },
    );

    test('non-torrent samples reset streaks and recover a slow state', () {
      final monitor = NetworkSpeedMonitor(thresholdKbps: 1500);
      monitor.addSample(kbps: 100, torrentActive: true);
      expect(
        monitor.addSample(kbps: 100, torrentActive: true),
        SpeedAdvice.slow,
      );
      expect(
        monitor.addSample(kbps: 100, torrentActive: false),
        SpeedAdvice.recovered,
      );
      expect(monitor.isSlow, isFalse);
      // Non-torrent samples never accumulate slow streaks.
      expect(
        monitor.addSample(kbps: 100, torrentActive: false),
        SpeedAdvice.none,
      );
      expect(monitor.belowStreak, 0);
      expect(
        monitor.addSample(kbps: 100, torrentActive: true),
        SpeedAdvice.none,
      );
      expect(
        monitor.addSample(kbps: 100, torrentActive: true),
        SpeedAdvice.slow,
      );
    });

    test('negative samples are ignored and reset clears the state', () {
      final monitor = NetworkSpeedMonitor(thresholdKbps: 1500);
      expect(
        monitor.addSample(kbps: -1, torrentActive: true),
        SpeedAdvice.none,
      );
      expect(monitor.belowStreak, 0);
      monitor.addSample(kbps: 100, torrentActive: true);
      expect(monitor.belowStreak, 1);
      monitor.reset();
      expect(monitor.belowStreak, 0);
      expect(monitor.aboveStreak, 0);
      expect(monitor.isSlow, isFalse);
      // Streak starts over after reset.
      expect(
        monitor.addSample(kbps: 100, torrentActive: true),
        SpeedAdvice.none,
      );
    });

    test('custom streak thresholds are honored', () {
      final monitor = NetworkSpeedMonitor(
        thresholdKbps: 2000,
        lowSamplesToTrigger: 3,
        recoveryFactor: 1.5,
        recoverySamples: 1,
      );
      expect(
        monitor.addSample(kbps: 1000, torrentActive: true),
        SpeedAdvice.none,
      );
      expect(
        monitor.addSample(kbps: 1000, torrentActive: true),
        SpeedAdvice.none,
      );
      expect(
        monitor.addSample(kbps: 1000, torrentActive: true),
        SpeedAdvice.slow,
      );
      expect(
        monitor.addSample(kbps: 2999, torrentActive: true),
        SpeedAdvice.none,
      );
      expect(
        monitor.addSample(kbps: 3000, torrentActive: true),
        SpeedAdvice.recovered,
      );
    });

    test('kbpsFromBytesPerSecond converts and sanitizes input', () {
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(125000), 1000);
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(1000000), 8000);
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(0), 0);
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(-5), 0);
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(double.nan), 0);
      expect(NetworkSpeedMonitor.kbpsFromBytesPerSecond(double.infinity), 0);
    });
  });
}
