import 'vpn_platform.dart';
import 'vpn_platform_io.dart'
    if (dart.library.js_interop) 'vpn_platform_web.dart'
    as impl;

VpnPlatform createDefaultVpnPlatform() => impl.createDefaultVpnPlatform();
