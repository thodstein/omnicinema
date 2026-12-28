import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'vpn_models.dart';

/// Error returned by the platform VPN channel.
class VpnPlatformException implements Exception {
  VpnPlatformException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Platform boundary of the built-in VPN.
///
/// Android implements it in `OmniVpnService` (sing-box libbox engine ported
/// from NahemVPN) + `VpnBridge` on channel `com.thodstein.omnicinema/vpn`.
/// Windows/Linux use the desktop sidecar implementation in
/// `desktop/vpn_desktop_core.dart`; web honestly reports `unsupported`.
abstract class VpnPlatform {
  Future<VpnCapabilities> capabilities();
  Future<VpnState> status();
  Future<String?> lastError();

  /// Asks the OS for VPN consent. Returns true when already granted.
  Future<bool> prepare();
  Future<void> connect(VpnConfig config);
  Future<void> disconnect();
}

/// MethodChannel-backed implementation used on all Flutter targets.
class MethodChannelVpnPlatform implements VpnPlatform {
  MethodChannelVpnPlatform({MethodChannel? channel})
    : _channel = channel ?? const MethodChannel('com.thodstein.omnicinema/vpn');

  final MethodChannel _channel;

  @override
  Future<VpnCapabilities> capabilities() async {
    try {
      final raw = await _channel.invokeMethod<Map<Object?, Object?>>(
        'capabilities',
      );
      if (raw == null) {
        return const VpnCapabilities.unsupported(
          reason: 'Платформа не вернула возможности VPN',
        );
      }
      return VpnCapabilities.fromMap(raw);
    } on MissingPluginException {
      return VpnCapabilities.unsupported(
        platform: _platformName,
        reason:
            'Встроенный VPN пока не поддерживается на этой платформе ($_platformName)',
      );
    } on PlatformException catch (error) {
      return VpnCapabilities.unsupported(
        platform: _platformName,
        reason: error.message ?? 'Ошибка инициализации VPN на платформе',
      );
    }
  }

  @override
  Future<VpnState> status() async {
    try {
      final raw = await _channel.invokeMethod<String>('status');
      return parseVpnState(raw);
    } on MissingPluginException {
      return VpnState.unsupported;
    } on PlatformException {
      return VpnState.unsupported;
    }
  }

  @override
  Future<String?> lastError() async {
    try {
      return await _channel.invokeMethod<String>('lastError');
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<bool> prepare() async {
    try {
      return await _channel.invokeMethod<bool>('prepare') ?? false;
    } on MissingPluginException {
      throw VpnPlatformException(
        'Встроенный VPN не поддерживается на этой платформе',
      );
    } on PlatformException catch (error) {
      throw VpnPlatformException(
        error.message ?? 'Не удалось запросить разрешение VPN',
      );
    }
  }

  @override
  Future<void> connect(VpnConfig config) async {
    try {
      await _channel.invokeMethod<void>('connect', <String, Object>{
        'name': config.name,
        'config': config.rawJson,
      });
    } on MissingPluginException {
      throw VpnPlatformException(
        'Встроенный VPN не поддерживается на этой платформе',
      );
    } on PlatformException catch (error) {
      throw VpnPlatformException(error.message ?? 'Не удалось подключить VPN');
    }
  }

  @override
  Future<void> disconnect() async {
    try {
      await _channel.invokeMethod<void>('disconnect');
    } on MissingPluginException {
      throw VpnPlatformException(
        'Встроенный VPN не поддерживается на этой платформе',
      );
    } on PlatformException catch (error) {
      throw VpnPlatformException(error.message ?? 'Не удалось отключить VPN');
    }
  }

  String get _platformName {
    if (kIsWeb) return 'web';
    return defaultTargetPlatform.name;
  }

  static VpnState parseVpnState(String? raw) {
    switch (raw) {
      case 'connected':
        return VpnState.connected;
      case 'connecting':
        return VpnState.connecting;
      case 'disconnected':
        return VpnState.disconnected;
      case 'error':
        return VpnState.error;
      default:
        return VpnState.unsupported;
    }
  }
}
