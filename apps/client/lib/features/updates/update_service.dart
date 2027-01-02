import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import '../../core/app_config.dart';
import '../../core/app_version.dart';
import 'update_file_writer.dart';
import 'update_installer.dart';
import 'update_manifest.dart';
import 'update_signature.dart';

/// User-facing update failure with a Russian explanation.
class UpdateException implements Exception {
  UpdateException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Result of a successful download + platform hand-off.
class DownloadOutcome {
  const DownloadOutcome({
    required this.asset,
    required this.sourceUrl,
    required this.usedMirror,
    required this.install,
  });

  final UpdateAsset asset;
  final String sourceUrl;
  final bool usedMirror;
  final InstallResult install;
}

typedef DownloadProgressCallback = void Function(int received, int? total);

/// Explicit-button updater: checks omnicinema_update.json across mirror
/// sources, downloads the asset for the current platform with mirror fallback
/// and SHA-256 verification, then hands it to the platform installer.
class UpdateService {
  UpdateService({
    required this.client,
    required this.currentVersion,
    List<String>? manifestUrls,
    List<String>? mirrorTemplates,
    UpdateInstaller? installer,
    String? platformKey,
    Map<String, String>? verificationKeys,
    bool? requireSignature,
    UpdateSignatureVerifier? signatureVerifier,
    this.timeout = const Duration(seconds: 15),
    this.streamIdleTimeout = const Duration(seconds: 30),
  }) : _manifestUrls = manifestUrls ?? AppConfig.manifestUrls,
       _mirrorTemplates = mirrorTemplates ?? AppConfig.mirrorTemplates,
       _platformKey = platformKey ?? AppConfig.platformAssetKey,
       _installer =
           installer ??
           createDefaultInstaller(
             platformKey: platformKey ?? AppConfig.platformAssetKey,
           ),
       _requireSignature =
           requireSignature ?? AppConfig.updateSignatureRequired,
       _verifier =
           signatureVerifier ??
           UpdateSignatureVerifier(
             publicKeys: verificationKeys ?? AppConfig.updateSigningPublicKeys,
           );

  /// Per-source timeout for fetching the update manifest, so one blocked CDN
  /// mirror (e.g. jsDelivr from Russia) cannot hold the whole check for long.
  static const Duration manifestSourceTimeout = Duration(seconds: 4);

  final http.Client client;
  final AppVersion currentVersion;
  final Duration timeout;

  /// Maximum pause between two response chunks while downloading an asset.
  final Duration streamIdleTimeout;

  final List<String> _manifestUrls;
  final List<String> _mirrorTemplates;
  final String _platformKey;
  final UpdateInstaller _installer;
  final bool _requireSignature;
  final UpdateSignatureVerifier _verifier;

  String get platformKey => _platformKey;

  /// Manifest asset key that can upgrade the currently installed build
  /// without a version-code downgrade.
  ///
  /// Android split APKs carry ABI version-code offsets: `+1000` for
  /// armeabi-v7a and `+2000` for arm64-v8a, while universal packages use
  /// `+5000`. An installed split build must be updated with the matching split
  /// asset (for TV that is the ~93 MB armeabi-v7a APK instead of the ~286 MB
  /// universal one, which does not fit low-storage Android 9 TVs), and an
  /// installed universal build with the universal asset — otherwise Android
  /// rejects the APK as a downgrade. Falls back to the base platform key when
  /// the manifest has no matching split asset.
  String resolveAssetKey(UpdateManifest manifest) {
    final installed = currentVersion.build;
    final candidates = <String>[_platformKey];
    if (_platformKey == 'android_tv') {
      if (installed >= 1000 && installed < 2000) {
        candidates.insert(0, 'android_tv_armv7');
      }
    } else if (_platformKey == 'android') {
      if (installed >= 2000 && installed < 5000) {
        candidates.insert(0, 'android_arm64');
      } else if (installed >= 1000 && installed < 2000) {
        candidates.insert(0, 'android_armv7');
      }
    } else if (_platformKey == 'windows') {
      // Prefer the Inno Setup installer when the release publishes it; the
      // portable zip (`windows`) stays the fallback for older releases and
      // for the PowerShell apply flow.
      candidates.insert(0, UpdateManifest.windowsInstallerKey);
    }
    for (final key in candidates) {
      if (manifest.assetFor(key) != null) return key;
    }
    return _platformKey;
  }

  /// Update asset selected for the current platform and installed build.
  UpdateAsset? assetFor(UpdateManifest manifest) =>
      manifest.assetFor(resolveAssetKey(manifest));

  static bool _channelAllowed(UpdateManifest manifest, UpdateChannel channel) {
    final value = manifest.channel.trim().toLowerCase();
    // Legacy manifest published before channels.
    if (value.isEmpty) return true;
    if (channel == UpdateChannel.stable) return value == 'stable';
    return value == 'beta' || value == 'stable';
  }

  /// Fetches the update manifest from all sources in parallel, verifies the
  /// Ed25519 signature, filters by [channel] and picks the newest valid
  /// manifest. Querying every source protects against a stale CDN cache and
  /// against blocked individual mirrors.
  Future<UpdateCheckResult> checkForUpdates({
    UpdateChannel channel = UpdateChannel.beta,
  }) async {
    if (_manifestUrls.isEmpty) {
      return const UpdateCheckResult(
        error: 'Не настроены источники манифеста обновлений.',
      );
    }
    final results = await Future.wait(
      _manifestUrls.map((source) => _fetchManifest(source)),
    );
    final errors = <String>[];
    var channelFiltered = 0;
    ({UpdateManifest manifest, String source})? best;
    for (final result in results) {
      final manifest = result.manifest;
      if (manifest == null) {
        errors.add(result.error ?? 'неизвестная ошибка');
        continue;
      }
      if (!_channelAllowed(manifest, channel)) {
        channelFiltered++;
        continue;
      }
      if (best == null ||
          manifest.appVersion.compareNewer(best.manifest.appVersion) > 0) {
        best = (manifest: manifest, source: result.source);
      }
    }
    if (best == null) {
      if (channelFiltered > 0 && errors.isEmpty) {
        return UpdateCheckResult(
          sourceUrl: '',
          error:
              'В канале «${channel.label}» пока нет доступных сборок. '
              'Попробуйте позже или переключите канал обновлений.',
        );
      }
      return UpdateCheckResult(
        sourceUrl: '',
        error:
            'Не удалось проверить обновления. Проверьте подключение к интернету или попробуйте позже.\n${errors.join('\n')}',
      );
    }
    return UpdateCheckResult(
      manifest: best.manifest,
      sourceUrl: best.source,
      updateAvailable: best.manifest.isNewerThan(currentVersion),
    );
  }

  Future<({UpdateManifest? manifest, String source, String? error})>
  _fetchManifest(String source) async {
    try {
      final uri = Uri.tryParse(source);
      if (uri == null) {
        return (
          manifest: null,
          source: source,
          error: 'некорректный URL манифеста: $source',
        );
      }
      // Per-source timeout is shorter than the download timeout so one blocked
      // mirror cannot hold the whole check for long.
      final manifestTimeout = timeout < manifestSourceTimeout
          ? timeout
          : manifestSourceTimeout;
      final response = await client.get(uri).timeout(manifestTimeout);
      if (response.statusCode != 200) {
        return (
          manifest: null,
          source: source,
          error: '$source: HTTP ${response.statusCode}',
        );
      }
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is! Map<String, dynamic>) {
        return (
          manifest: null,
          source: source,
          error: '$source: неожиданный формат манифеста',
        );
      }
      final manifest = UpdateManifest.fromJson(decoded);
      if (manifest.version.isEmpty) {
        return (
          manifest: null,
          source: source,
          error: '$source: в манифесте нет версии',
        );
      }
      final signatureError = await _verifier.verify(
        manifest: manifest,
        requireSignature: _requireSignature,
      );
      if (signatureError != null) {
        return (
          manifest: null,
          source: source,
          error: '$source: $signatureError',
        );
      }
      return (manifest: manifest, source: source, error: null);
    } on TimeoutException {
      return (manifest: null, source: source, error: '$source: таймаут');
    } catch (error) {
      return (manifest: null, source: source, error: '$source: $error');
    }
  }

  /// Downloads and verifies the asset for the current platform, trying the
  /// primary GitHub URL and every mirror until one succeeds.
  Future<DownloadOutcome> downloadAndInstall(
    UpdateManifest manifest, {
    DownloadProgressCallback? onProgress,
  }) async {
    final assetKey = resolveAssetKey(manifest);
    final asset = manifest.assetFor(assetKey);
    if (asset == null) {
      throw UpdateException(
        'В обновлении ${manifest.version} нет сборки для «$assetKey».',
      );
    }
    if (!_installer.downloadToFile || _platformKey == 'web') {
      final install = await _installer.installLink(asset);
      return DownloadOutcome(
        asset: asset,
        sourceUrl: asset.url,
        usedMirror: false,
        install: install,
      );
    }

    if (_platformKey == 'windows' &&
        assetKey == UpdateManifest.windowsInstallerKey) {
      final zipAsset = manifest.assetFor('windows');
      final runner = _installer is WindowsInstallerRunner
          ? _installer as WindowsInstallerRunner
          : null;
      if (runner == null) {
        // No native setup capability: keep updating through the portable zip.
        if (zipAsset == null) {
          throw UpdateException(
            'В обновлении ${manifest.version} нет сборки для «windows», '
            'а запуск установщика недоступен.',
          );
        }
        return _downloadAndInstallAsset(manifest, zipAsset, onProgress);
      }
      // The installer is downloaded and SHA-256 verified before execution; a
      // download/checksum failure throws and never starts the setup.
      final downloaded = await _downloadWithMirrors(
        asset,
        manifest.build,
        onProgress,
      );
      try {
        final install = await runner.installInstaller(downloaded.path);
        if (!install.installed) {
          throw UpdateException(install.message);
        }
        return DownloadOutcome(
          asset: asset,
          sourceUrl: downloaded.url,
          usedMirror: asset.url.isNotEmpty && downloaded.url != asset.url,
          install: install,
        );
      } on WindowsInstallerLaunchException catch (error) {
        // The setup process could not be created at all: fall back to the
        // portable zip flow when it is available, otherwise surface the error.
        if (zipAsset == null) {
          throw UpdateException(error.message);
        }
        return _downloadAndInstallAsset(manifest, zipAsset, onProgress);
      } on UnsupportedError {
        if (zipAsset == null) {
          throw UpdateException(
            'Установщик обновления недоступен, а портативной сборки «windows» '
            'нет в обновлении ${manifest.version}.',
          );
        }
        return _downloadAndInstallAsset(manifest, zipAsset, onProgress);
      }
    }
    return _downloadAndInstallAsset(manifest, asset, onProgress);
  }

  Future<DownloadOutcome> _downloadAndInstallAsset(
    UpdateManifest manifest,
    UpdateAsset asset,
    DownloadProgressCallback? onProgress,
  ) async {
    final downloaded = await _downloadWithMirrors(
      asset,
      manifest.build,
      onProgress,
    );
    final install = await _installer.installFile(asset, downloaded.path);
    return DownloadOutcome(
      asset: asset,
      sourceUrl: downloaded.url,
      usedMirror: asset.url.isNotEmpty && downloaded.url != asset.url,
      install: install,
    );
  }

  Future<({String url, String path})> _downloadWithMirrors(
    UpdateAsset asset,
    int build,
    DownloadProgressCallback? onProgress,
  ) async {
    final candidates = asset.candidateUrls(_mirrorTemplates);
    final errors = <String>[];
    for (final candidate in candidates) {
      try {
        final path = await _downloadFrom(candidate, asset, build, onProgress);
        return (url: candidate, path: path);
      } on TimeoutException {
        errors.add('$candidate: таймаут');
      } catch (error) {
        errors.add('$candidate: $error');
      }
    }
    throw UpdateException(
      'Не удалось скачать обновление ни с одного источника.\n${errors.join('\n')}',
    );
  }

  Future<String> _downloadFrom(
    String url,
    UpdateAsset asset,
    int build,
    DownloadProgressCallback? onProgress,
  ) async {
    final uri = Uri.tryParse(url);
    if (uri == null) {
      throw UpdateException('некорректный URL');
    }
    final request = http.Request('GET', uri);
    final streamed = await client.send(request).timeout(timeout);
    if (streamed.statusCode != 200) {
      await streamed.stream.drain<void>();
      throw UpdateException('HTTP ${streamed.statusCode}');
    }
    final targetPath = await _installer.prepareTarget(asset, build: build);
    final partPath = '$targetPath.part';
    try {
      final written = await writeUpdateStreamToFile(
        path: partPath,
        stream: streamed.stream,
        idleTimeout: streamIdleTimeout,
        totalHint: streamed.contentLength,
        onProgress: onProgress,
      );
      if (written.size == 0) {
        throw UpdateException('пустой ответ');
      }
      if (asset.size > 0 && written.size != asset.size) {
        throw UpdateException(
          'размер ${written.size} не совпадает с ожидаемым ${asset.size}',
        );
      }
      if (asset.sha256.isNotEmpty &&
          written.sha256.toLowerCase() != asset.sha256.toLowerCase()) {
        throw UpdateException('контрольная сумма SHA-256 не совпала');
      }
      await promoteUpdateFile(partPath, targetPath);
    } catch (_) {
      await deleteUpdateFileIfExists(partPath);
      rethrow;
    }
    return targetPath;
  }
}
