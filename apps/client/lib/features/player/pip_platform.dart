import 'package:flutter/services.dart';

/// Platform boundary for Android Picture-in-Picture ("картинка в картинке").
abstract class PipPlatform {
  Future<bool> isSupported();

  /// Enters PiP with the given aspect ratio; returns true on success.
  Future<bool> enter({int width = 16, int height = 9});
}

class MethodChannelPipPlatform implements PipPlatform {
  const MethodChannelPipPlatform();

  static const MethodChannel _channel = MethodChannel(
    'com.thodstein.omnicinema/pip',
  );

  @override
  Future<bool> isSupported() async {
    try {
      return await _channel.invokeMethod<bool>('isSupported') ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<bool> enter({int width = 16, int height = 9}) async {
    try {
      return await _channel.invokeMethod<bool>('enter', {
            'width': width,
            'height': height,
          }) ??
          false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }
}

/// Fallback for tests/platforms without PiP support.
class UnsupportedPipPlatform implements PipPlatform {
  const UnsupportedPipPlatform();

  @override
  Future<bool> isSupported() async => false;

  @override
  Future<bool> enter({int width = 16, int height = 9}) async => false;
}
