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
  /// Whether [UpdateService] should stream the asset into a file returned by
  /// [prepareTarget] and then call [installFile]. Web returns false and uses
  /// [installLink] instead.
  bool get downloadToFile;

  /// Returns the absolute file path where the verified artifact must be
  /// written. [build] is the manifest version code used to name the file.
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0});

  /// Hands an already downloaded and verified file to the OS.
  Future<InstallResult> installFile(UpdateAsset asset, String path);

  /// Opens the asset download link in a browser (web/PWA or fallback).
  Future<InstallResult> installLink(UpdateAsset asset);
}
