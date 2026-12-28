import 'dart:io';

import 'vpn_desktop_core.dart';
import 'vpn_desktop_io.dart';
import 'vpn_platform.dart';

/// Default VPN platform for IO targets: Android/iOS use the native method
/// channel (sing-box libbox on Android), Windows/Linux use the sing-box
/// sidecar + system proxy.
VpnPlatform createDefaultVpnPlatform() {
  if (Platform.isWindows || Platform.isLinux) {
    final isWindows = Platform.isWindows;
    return DesktopSingBoxVpnPlatform(
      launcher: IoVpnProcessLauncher(),
      proxy: isWindows
          ? WindowsSystemProxyController()
          : LinuxGsettingsProxyController(),
      stateStore: IoDesktopVpnStateStore(),
      platformName: isWindows ? 'windows' : 'linux',
      binaryOverride: Platform.environment['OMNI_SINGBOX_BIN'] ?? '',
    );
  }
  return MethodChannelVpnPlatform();
}
