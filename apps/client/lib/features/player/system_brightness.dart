import 'package:flutter/services.dart';

/// System screen brightness control for the player. When unsupported (desktop,
/// web, tests), [set] returns false and the player falls back to an in-app dim
/// overlay.
abstract class SystemBrightness {
  /// Sets brightness in 0.2..1.0; returns true when applied to the system.
  Future<bool> set(double value);

  /// Restores the system default brightness for this window.
  Future<void> reset();
}

class MethodChannelSystemBrightness implements SystemBrightness {
  const MethodChannelSystemBrightness();

  static const MethodChannel _channel = MethodChannel(
    'com.thodstein.omnicinema/display',
  );

  @override
  Future<bool> set(double value) async {
    try {
      return await _channel.invokeMethod<bool>('setBrightness', {
            'value': value.clamp(0.0, 1.0),
          }) ??
          false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<void> reset() async {
    try {
      await _channel.invokeMethod<void>('resetBrightness');
    } on MissingPluginException {
      // Not supported on this platform.
    } on PlatformException {
      // Best-effort reset.
    }
  }
}

/// No-op implementation for tests and platforms without native brightness.
class NoopSystemBrightness implements SystemBrightness {
  const NoopSystemBrightness();

  @override
  Future<bool> set(double value) async => false;

  @override
  Future<void> reset() async {}
}
