import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';
import 'package:url_launcher/url_launcher.dart';

import 'update_installer_base.dart';
import 'update_manifest.dart';

/// Builds the native installer for Android/desktop targets.
UpdateInstaller createDefaultInstaller({required String platformKey}) {
  return IoUpdateInstaller(platformKey: platformKey);
}

/// Saves the verified update and hands it to the OS: Android uses the
/// `com.thodstein.omnicinema/updater` MethodChannel (FileProvider + package
/// installer intent), desktop opens the saved archive so the user can replace
/// the portable files.
class IoUpdateInstaller implements UpdateInstaller {
  IoUpdateInstaller({required this.platformKey});

  final String platformKey;
  static const MethodChannel _updaterChannel = MethodChannel(
    'com.thodstein.omnicinema/updater',
  );

  @override
  Future<InstallResult> install(UpdateAsset asset, Uint8List? bytes) async {
    if (platformKey.startsWith('android')) {
      return _installAndroid(asset, bytes);
    }
    return _installDesktop(asset, bytes);
  }

  Future<InstallResult> _installAndroid(
    UpdateAsset asset,
    Uint8List? bytes,
  ) async {
    if (bytes == null || bytes.isEmpty) {
      throw StateError('Нет данных APK для установки');
    }
    final tempDir = await getTemporaryDirectory();
    final file = File(
      '${tempDir.path}${Platform.pathSeparator}omnicinema-update.apk',
    );
    await file.writeAsBytes(bytes, flush: true);
    try {
      await _updaterChannel.invokeMethod<void>('installApk', {
        'path': file.path,
      });
      return const InstallResult(
        installed: true,
        message:
            'Открыто системное окно установки APK. Подтвердите обновление.',
      );
    } on MissingPluginException {
      // Platform has no native installer channel: fall through to the browser link.
    } on PlatformException catch (error) {
      if (error.message == null || error.message!.isEmpty) {
        // Fall through to the browser link as well.
      } else {
        return _openDownloadLink(asset, reason: error.message!);
      }
    }
    return _openDownloadLink(
      asset,
      reason: 'установщик APK недоступен в этой сборке',
    );
  }

  Future<InstallResult> _openDownloadLink(
    UpdateAsset asset, {
    required String reason,
  }) async {
    final candidates = asset.candidateUrls(const []);
    for (final candidate in candidates) {
      final uri = Uri.tryParse(candidate);
      if (uri == null) continue;
      final opened = await launchUrl(uri, mode: LaunchMode.externalApplication);
      if (opened) {
        return InstallResult(
          installed: false,
          openedLink: true,
          message:
              'Открыта ссылка на скачивание ($reason). Установите APK вручную.',
        );
      }
    }
    throw StateError('Не удалось открыть ссылку на скачивание: $reason');
  }

  Future<InstallResult> _installDesktop(
    UpdateAsset asset,
    Uint8List? bytes,
  ) async {
    if (bytes == null || bytes.isEmpty) {
      throw StateError('Нет данных обновления для сохранения');
    }
    Directory? targetDir;
    try {
      targetDir = await getDownloadsDirectory();
    } catch (_) {
      targetDir = null;
    }
    targetDir ??= await getTemporaryDirectory();
    final fileName = asset.fileName.isNotEmpty
        ? asset.fileName
        : 'omnicinema-update.zip';
    final file = File('${targetDir.path}${Platform.pathSeparator}$fileName');
    await file.writeAsBytes(bytes, flush: true);
    var opened = false;
    try {
      opened = await launchUrl(
        Uri.file(file.path),
        mode: LaunchMode.externalApplication,
      );
    } catch (_) {
      opened = false;
    }
    return InstallResult(
      installed: true,
      message: opened
          ? 'Обновление сохранено в ${file.path} и открыто. Распакуйте архив и замените файлы приложения.'
          : 'Обновление сохранено: ${file.path}. Распакуйте архив и замените файлы приложения.',
    );
  }
}
