import 'package:flutter/widgets.dart';

/// Target form factors from docs/04_UI_UX_AND_PROFILES.md.
enum DeviceType { mobile, desktop, tv }

/// Determines the active form factor from the available width and build
/// variant (TV builds set OMNI_VARIANT=tv).
class LayoutDetector {
  LayoutDetector._();

  static const double desktopBreakpoint = 900;

  static DeviceType detect({required Size size, bool isTv = false}) {
    if (isTv) return DeviceType.tv;
    return size.width >= desktopBreakpoint
        ? DeviceType.desktop
        : DeviceType.mobile;
  }
}
