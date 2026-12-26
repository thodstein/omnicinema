import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:http/http.dart' as http;

import '../../core/app_config.dart';
import '../../core/app_version.dart';
import 'update_installer.dart';
import 'update_manifest.dart';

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
    this.timeout = const Duration(seconds: 15),
  }) : _manifestUrls = manifestUrls ?? AppConfig.manifestUrls,
       _mirrorTemplates = mirrorTemplates ?? AppConfig.mirrorTemplates,
       _platformKey = platformKey ?? AppConfig.platformAssetKey,
       _installer =
           installer ??
           createDefaultInstaller(
             platformKey: platformKey ?? AppConfig.platformAssetKey,
           );

  final http.Client client;
  final AppVersion currentVersion;
  final Duration timeout;
  final List<String> _manifestUrls;
  final List<String> _mirrorTemplates;
  final String _platformKey;
  final UpdateInstaller _installer;

  String get platformKey => _platformKey;

  /// Fetches the update manifest from all sources in parallel and picks the
  /// newest valid manifest. Querying every source protects against a stale CDN
  /// cache (jsDelivr may keep serving the previous build for a while) and
  /// against blocked individual mirrors: as long as any source answers, the
  /// check succeeds.
  Future<UpdateCheckResult> checkForUpdates() async {
    if (_manifestUrls.isEmpty) {
      return const UpdateCheckResult(
        error: 'Не настроены источники манифеста обновлений.',
      );
    }
    final results = await Future.wait(
      _manifestUrls.map((source) => _fetchManifest(source)),
    );
    final errors = <String>[];
    ({UpdateManifest manifest, String source})? best;
    for (final result in results) {
      final manifest = result.manifest;
      if (manifest == null) {
        errors.add(result.error ?? 'неизвестная ошибка');
        continue;
      }
      if (best == null ||
          manifest.appVersion.compareNewer(best.manifest.appVersion) > 0) {
        best = (manifest: manifest, source: result.source);
      }
    }
    if (best == null) {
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
      final manifestTimeout = timeout < const Duration(seconds: 8)
          ? timeout
          : const Duration(seconds: 8);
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
    final asset = manifest.assetFor(_platformKey);
    if (asset == null) {
      throw UpdateException(
        'В обновлении ${manifest.version} нет сборки для «$_platformKey».',
      );
    }
    if (_platformKey == 'web') {
      final install = await _installer.install(asset, null);
      return DownloadOutcome(
        asset: asset,
        sourceUrl: asset.url,
        usedMirror: false,
        install: install,
      );
    }

    final candidates = asset.candidateUrls(_mirrorTemplates);
    final errors = <String>[];
    for (final candidate in candidates) {
      try {
        final outcome = await _downloadFrom(candidate, asset, onProgress);
        return outcome;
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

  Future<DownloadOutcome> _downloadFrom(
    String url,
    UpdateAsset asset,
    DownloadProgressCallback? onProgress,
  ) async {
    final uri = Uri.parse(url);
    final request = http.Request('GET', uri);
    final streamed = await client.send(request).timeout(timeout);
    if (streamed.statusCode != 200) {
      await streamed.stream.drain<void>();
      throw UpdateException('HTTP ${streamed.statusCode}');
    }
    final total = streamed.contentLength;
    final builder = BytesBuilder(copy: false);
    var received = 0;
    await for (final chunk in streamed.stream.timeout(timeout)) {
      builder.add(chunk);
      received += chunk.length;
      onProgress?.call(received, total);
    }
    final bytes = builder.takeBytes();
    if (bytes.isEmpty) {
      throw UpdateException('пустой ответ');
    }
    if (asset.size > 0 && bytes.length != asset.size) {
      throw UpdateException(
        'размер ${bytes.length} не совпадает с ожидаемым ${asset.size}',
      );
    }
    if (asset.sha256.isNotEmpty) {
      final actual = sha256.convert(bytes).toString();
      if (actual != asset.sha256) {
        throw UpdateException('контрольная сумма SHA-256 не совпала');
      }
    }
    final install = await _installer.install(asset, Uint8List.fromList(bytes));
    return DownloadOutcome(
      asset: asset,
      sourceUrl: url,
      usedMirror: asset.url.isNotEmpty && url != asset.url,
      install: install,
    );
  }
}
