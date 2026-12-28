import 'vpn_platform.dart';

/// Web/PWA has no native VPN tunnel; the platform channel reports unsupported.
VpnPlatform createDefaultVpnPlatform() => MethodChannelVpnPlatform();
