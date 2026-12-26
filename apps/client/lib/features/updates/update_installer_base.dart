import 'dart:typed_data';

import 'update_manifest.dart';

/// Outcome of handing a downloaded update to the platform.
class InstallResult {
  const InstallResult({
    required this.message,
    required this.installed,
    this.openedLink = false,
  });

  final String message;

  /// True when the OS installer / archive was opened or the file was saved.
  final bool installed;

  /// True when the flow ended with opening a download link in the browser.
  final bool openedLink;
}

/// Platform-specific hand-off of a downloaded update (or download link on web).
abstract class UpdateInstaller {
  Future<InstallResult> install(UpdateAsset asset, Uint8List? bytes);
}
