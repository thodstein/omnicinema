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

/// Thrown by [WindowsInstallerRunner] when the setup executable could not be
/// started at all (no process was created), allowing the updater to fall back
/// to the portable zip flow. A process that started and exited with a non-zero
/// code is reported as an unsuccessful [InstallResult] instead.
class WindowsInstallerLaunchException implements Exception {
  WindowsInstallerLaunchException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Capability of native installers that can silently run the downloaded
/// Windows setup executable (`OmniCinemaSetup-*.exe`).
///
/// Kept as a separate interface so web/mobile installers and test doubles
/// that only implement [UpdateInstaller] stay source-compatible.
abstract class WindowsInstallerRunner {
  /// Runs the verified setup [exePath] with the Inno Setup silent flags
  /// (`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /CLOSEAPPLICATIONS /SP-`,
  /// plus `/DIR=<installDir>` when [installDir] is provided).
  ///
  /// Returns [InstallResult] with `installed: false` and a Russian message
  /// (including the exit code) when the process ran but exited non-zero.
  /// Throws [WindowsInstallerLaunchException] when the process could not be
  /// started, and [UnsupportedError] on non-Windows platforms.
  Future<InstallResult> installInstaller(String exePath, {String? installDir});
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
