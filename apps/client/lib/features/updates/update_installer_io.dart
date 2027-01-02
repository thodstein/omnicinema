import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';
import 'package:url_launcher/url_launcher.dart';

import 'update_installer_base.dart';
import 'update_manifest.dart';

/// Starts the generated PowerShell apply script detached from the app.
typedef UpdateApplyScriptStarter = Future<void> Function(String scriptPath);

/// Starts a Windows setup executable with [args] and resolves with its exit
/// code. Injected by tests so no real installer process is spawned.
typedef WindowsInstallerStarter = Future<int> Function(
  String exePath,
  List<String> args,
);

/// Silent flags passed to the Inno Setup installer (`OmniCinemaSetup-*.exe`).
const List<String> windowsInstallerSilentFlags = <String>[
  '/VERYSILENT',
  '/SUPPRESSMSGBOXES',
  '/NORESTART',
  '/CLOSEAPPLICATIONS',
  '/SP-',
];

/// Builds the argument list for the Windows setup executable: the silent
/// Inno Setup flags plus `/DIR=<installDir>` when an explicit target directory
/// is provided ([installDir] may contain spaces; Inno Setup accepts it as a
/// single argument).
List<String> windowsInstallerArgs({String? installDir}) {
  final args = List<String>.of(windowsInstallerSilentFlags);
  final dir = installDir?.trim() ?? '';
  if (dir.isNotEmpty) {
    args.add('/DIR=$dir');
  }
  return args;
}

/// Builds the native installer for Android/desktop targets.
UpdateInstaller createDefaultInstaller({required String platformKey}) {
  return IoUpdateInstaller(platformKey: platformKey);
}

/// Generates the PowerShell script that waits for the app to exit, unpacks
/// the downloaded Windows zip over the install directory and restarts the app.
String buildWindowsApplyScript({
  required String zipPath,
  required String installDir,
  required String logPath,
}) {
  String psQuote(String value) => "'${value.replaceAll("'", "''")}'";
  const template = r'''
$ErrorActionPreference = 'Stop'
$logPath = __LOG__
$zipPath = __ZIP__
$installDir = __INSTALL__
$staging = Join-Path $env:TEMP 'omnicinema-update-staging'

function Write-UpdateLog([string]$message) {
  try {
    $line = "{0} {1}" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $message
    Add-Content -LiteralPath $logPath -Value $line -Encoding UTF8 -ErrorAction SilentlyContinue
  } catch {
  }
}

try {
  Write-UpdateLog 'Начало установки обновления OmniCinema'
  # Wait for the app (and its embedded hub sidecar) to exit and release locks.
  Get-Process -Name 'omnicinema' -ErrorAction SilentlyContinue | ForEach-Object { $_.WaitForExit(30000) | Out-Null }
  Get-Process -Name 'omnicinema-hub' -ErrorAction SilentlyContinue | ForEach-Object { $_.WaitForExit(30000) | Out-Null }
  if (Test-Path -LiteralPath $staging) {
    Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
  }
  New-Item -ItemType Directory -Force -Path $staging | Out-Null
  Expand-Archive -LiteralPath $zipPath -DestinationPath $staging -Force
  Get-ChildItem -LiteralPath $staging -Recurse -File | ForEach-Object {
    $relative = $_.FullName.Substring($staging.Length).TrimStart('\')
    $destination = Join-Path $installDir $relative
    $parent = Split-Path -Parent $destination
    if (-not (Test-Path -LiteralPath $parent)) {
      New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    Copy-Item -LiteralPath $_.FullName -Destination $destination -Force
  }
  Write-UpdateLog 'Обновление установлено, приложение перезапущено'
} catch {
  Write-UpdateLog ("Ошибка установки обновления: " + $_.Exception.Message)
} finally {
  Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
  $exePath = Join-Path $installDir 'omnicinema.exe'
  if (Test-Path -LiteralPath $exePath) {
    Start-Process -FilePath $exePath -WorkingDirectory $installDir
  } else {
    Write-UpdateLog "Исполняемый файл не найден: $exePath"
  }
  Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
}
''';
  return template
      .replaceAll('__LOG__', psQuote(logPath))
      .replaceAll('__ZIP__', psQuote(zipPath))
      .replaceAll('__INSTALL__', psQuote(installDir));
}

/// Installs updates using the native Android updater MethodChannel, the
/// Windows self-update installer (`OmniCinemaSetup-*.exe`) or PowerShell apply
/// script, or opening the saved archive on Linux/macOS.
class IoUpdateInstaller implements UpdateInstaller, WindowsInstallerRunner {
  IoUpdateInstaller({
    required this.platformKey,
    Future<Directory> Function()? temporaryDirectoryProvider,
    Future<Directory?> Function()? downloadsDirectoryProvider,
    Future<void> Function()? onExit,
    UpdateApplyScriptStarter? startApplyScript,
    WindowsInstallerStarter? startInstaller,
  }) : _temporaryDirectory =
           temporaryDirectoryProvider ?? getTemporaryDirectory,
       _downloadsDirectory =
           downloadsDirectoryProvider ?? _defaultDownloadsDirectory,
       _onExit = onExit ?? _defaultExit,
       _startApplyScript = startApplyScript ?? _startDetachedPowerShell,
       _startInstaller = startInstaller ?? _startWindowsSetup;

  final String platformKey;
  final Future<Directory> Function() _temporaryDirectory;
  final Future<Directory?> Function() _downloadsDirectory;
  final Future<void> Function() _onExit;
  final UpdateApplyScriptStarter _startApplyScript;
  final WindowsInstallerStarter _startInstaller;

  static const MethodChannel _updaterChannel = MethodChannel(
    'com.thodstein.omnicinema/updater',
  );

  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async {
    final sep = Platform.pathSeparator;
    if (platformKey.startsWith('android')) {
      // Root of cacheDir: FileProvider exposes it via <cache-path path="."/>.
      final dir = await _temporaryDirectory();
      return '${dir.path}${sep}omnicinema-update.apk';
    }
    if (platformKey == 'windows') {
      final dir = await _temporaryDirectory();
      final suffix = build > 0 ? '-$build' : '';
      if (asset.fileName.toLowerCase().endsWith('.exe')) {
        return '${dir.path}${sep}omnicinema-setup$suffix.exe';
      }
      return '${dir.path}${sep}omnicinema-update$suffix.zip';
    }
    Directory? downloads;
    try {
      downloads = await _downloadsDirectory();
    } catch (_) {
      downloads = null;
    }
    final dir = downloads ?? await _temporaryDirectory();
    final fallbackName = build > 0
        ? 'omnicinema-update-$build.zip'
        : 'omnicinema-update.zip';
    final fileName = asset.fileName.isNotEmpty ? asset.fileName : fallbackName;
    return '${dir.path}$sep$fileName';
  }

  @override
  Future<InstallResult> installInstaller(
    String exePath, {
    String? installDir,
  }) async {
    if (platformKey != 'windows') {
      throw UnsupportedError(
        'Установщик обновления доступен только для Windows (платформа '
        '«$platformKey»).',
      );
    }
    final installerFile = File(exePath);
    if (!await installerFile.exists() || await installerFile.length() == 0) {
      return const InstallResult(
        installed: false,
        message: 'Файл установщика не найден или повреждён. Скачайте обновление ещё раз.',
      );
    }
    final args = windowsInstallerArgs(installDir: installDir);
    final int exitCode;
    try {
      exitCode = await _startInstaller(exePath, args);
    } catch (_) {
      throw WindowsInstallerLaunchException(
        'Не удалось запустить установщик обновления. Скачанный установщик '
        'сохранён: $exePath. Запустите его вручную.',
      );
    }
    if (exitCode != 0) {
      return InstallResult(
        installed: false,
        message:
            'Установщик обновления завершился с ошибкой (код выхода $exitCode). '
            'Скачанный установщик сохранён: $exePath.',
      );
    }
    return const InstallResult(
      installed: true,
      message:
          'Обновление установлено. Если приложение не перезапустилось '
          'автоматически, запустите его заново.',
    );
  }

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    if (platformKey.startsWith('android')) {
      return _installAndroid(asset, path);
    }
    if (platformKey == 'windows') {
      return _installWindows(path);
    }
    return _installDesktopFile(path);
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    final candidates = asset.candidateUrls(const []);
    for (final candidate in candidates) {
      final uri = Uri.tryParse(candidate);
      if (uri == null) continue;
      var opened = false;
      try {
        opened = await launchUrl(uri, mode: LaunchMode.externalApplication);
      } catch (_) {
        opened = false;
      }
      if (opened) {
        return InstallResult(
          installed: false,
          openedLink: true,
          message: platformKey.startsWith('android')
              ? 'Открыта ссылка на скачивание. Установите APK вручную.'
              : 'Открыта ссылка на скачивание обновления.',
        );
      }
    }
    return const InstallResult(
      installed: false,
      openedLink: false,
      message: 'Не удалось открыть ссылку на скачивание. Откройте раздел «Releases» репозитория вручную.',
    );
  }

  Future<InstallResult> _installAndroid(UpdateAsset asset, String path) async {
    final file = File(path);
    if (!await file.exists() || await file.length() == 0) {
      return const InstallResult(
        installed: false,
        message: 'Файл обновления не найден или повреждён. Скачайте обновление ещё раз.',
      );
    }
    try {
      await _updaterChannel.invokeMethod<void>('installApk', {'path': path});
      return const InstallResult(
        installed: true,
        message:
            'Открыто системное окно установки APK. Подтвердите обновление.',
      );
    } on MissingPluginException {
      // No native updater channel in this build: fall back to the download link.
      return installLink(asset);
    } on PlatformException catch (error) {
      return InstallResult(
        installed: false,
        message: _androidPlatformMessage(error),
      );
    }
  }

  String _androidPlatformMessage(PlatformException error) {
    final message = error.message?.trim();
    if (message != null && message.isNotEmpty) return message;
    switch (error.code) {
      case 'INSTALL_PERMISSION_REQUIRED':
        return 'Разрешите установку обновлений из OmniCinema и повторите попытку.';
      case 'NO_FILE':
        return 'Файл обновления не найден. Скачайте обновление ещё раз.';
      case 'INSTALL_FAILED':
        return 'Не удалось запустить установщик APK. Попробуйте ещё раз.';
      default:
        return 'Не удалось установить обновление (${error.code}). Попробуйте ещё раз.';
    }
  }

  Future<InstallResult> _installWindows(String path) async {
    final zipFile = File(path);
    if (!await zipFile.exists() || await zipFile.length() == 0) {
      return const InstallResult(
        installed: false,
        message: 'Файл обновления не найден или повреждён. Скачайте обновление ещё раз.',
      );
    }
    final directory = zipFile.parent.path;
    final sep = Platform.pathSeparator;
    final scriptPath = '$directory${sep}apply-update.ps1';
    final logPath = '$directory${sep}update.log';
    final installDir = File(Platform.resolvedExecutable).parent.path;
    final script = buildWindowsApplyScript(
      zipPath: path,
      installDir: installDir,
      logPath: logPath,
    );
    try {
      // Windows PowerShell 5.1 needs a UTF-8 BOM to read non-ASCII paths.
      await File(scriptPath)
          .writeAsBytes(utf8.encode('\uFEFF$script'), flush: true);
      await _startApplyScript(scriptPath);
    } catch (_) {
      return InstallResult(
        installed: false,
        message:
            'Не удалось запустить установщик обновления. Скачанный архив сохранён: $path. '
            'Распакуйте его вручную в каталог приложения.',
      );
    }
    _scheduleExit();
    return const InstallResult(
      installed: true,
      message: 'Обновление загружено. Приложение перезапустится автоматически…',
    );
  }

  void _scheduleExit() {
    unawaited(
      _onExit().then<void>(
        (_) {},
        onError: (Object _) {
          // Failing to exit automatically is non-fatal: the user can close the app.
        },
      ),
    );
  }

  Future<InstallResult> _installDesktopFile(String path) async {
    final file = File(path);
    if (!await file.exists() || await file.length() == 0) {
      return const InstallResult(
        installed: false,
        message: 'Файл обновления не найден или повреждён. Скачайте обновление ещё раз.',
      );
    }
    var opened = false;
    try {
      opened = await launchUrl(
        Uri.file(path),
        mode: LaunchMode.externalApplication,
      );
    } catch (_) {
      opened = false;
    }
    return InstallResult(
      installed: true,
      message: opened
          ? 'Обновление сохранено в $path и открыто. Распакуйте архив и замените файлы приложения.'
          : 'Обновление сохранено: $path. Распакуйте архив и замените файлы приложения.',
    );
  }

  static Future<void> _defaultExit() async {
    await Future<void>.delayed(const Duration(milliseconds: 800));
    exit(0);
  }

  static Future<int> _startWindowsSetup(
    String exePath,
    List<String> args,
  ) async {
    if (!Platform.isWindows) {
      throw UnsupportedError(
        'Установщик Windows запускается только на Windows.',
      );
    }
    final process = await Process.start(exePath, args);
    return process.exitCode;
  }

  static Future<void> _startDetachedPowerShell(String scriptPath) async {
    await Process.start('powershell.exe', [
      '-NoProfile',
      '-ExecutionPolicy',
      'Bypass',
      '-File',
      scriptPath,
    ], mode: ProcessStartMode.detached);
  }

  static Future<Directory?> _defaultDownloadsDirectory() async {
    try {
      return await getDownloadsDirectory();
    } catch (_) {
      return null;
    }
  }
}
