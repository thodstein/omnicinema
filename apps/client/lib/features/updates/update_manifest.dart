import '../../core/app_version.dart';

/// One downloadable artifact described by [UpdateManifest].
class UpdateAsset {
  const UpdateAsset({
    required this.fileName,
    required this.size,
    required this.sha256,
    required this.url,
    this.mirrors = const [],
  });

  final String fileName;
  final int size;
  final String sha256;
  final String url;
  final List<String> mirrors;

  factory UpdateAsset.fromJson(Map<String, dynamic> json) {
    return UpdateAsset(
      fileName: (json['file_name'] ?? '').toString(),
      size: (json['size'] as num?)?.toInt() ?? 0,
      sha256: (json['sha256'] ?? '').toString().toLowerCase(),
      url: (json['url'] ?? '').toString(),
      mirrors: (json['mirrors'] as List<dynamic>? ?? const [])
          .map((item) => item.toString())
          .where((item) => item.isNotEmpty)
          .toList(growable: false),
    );
  }

  /// Candidate download URLs in priority order: primary GitHub URL first,
  /// then mirrors from the manifest, then mirrors derived from [templates].
  List<String> candidateUrls(List<String> templates) {
    final result = <String>[];
    void add(String value) {
      final trimmed = value.trim();
      if (trimmed.isNotEmpty && !result.contains(trimmed)) result.add(trimmed);
    }

    add(url);
    mirrors.forEach(add);
    if (url.isNotEmpty) {
      for (final template in templates) {
        add(template.replaceAll('{url}', url));
      }
    }
    return result;
  }

  String get sizeLabel {
    if (size <= 0) return '';
    if (size < 1024) return '$size Б';
    if (size < 1024 * 1024) return '${(size / 1024).toStringAsFixed(1)} КБ';
    return '${(size / (1024 * 1024)).toStringAsFixed(1)} МБ';
  }
}

/// Parsed omnicinema_update.json published by CI on the `updates` branch and
/// in GitHub Releases.
class UpdateManifest {
  const UpdateManifest({
    required this.format,
    required this.version,
    required this.build,
    required this.releaseTag,
    required this.releasedAt,
    required this.notes,
    required this.assets,
  });

  final int format;
  final String version;
  final int build;
  final String releaseTag;
  final String releasedAt;
  final String notes;
  final Map<String, UpdateAsset> assets;

  factory UpdateManifest.fromJson(Map<String, dynamic> json) {
    final rawAssets = json['assets'];
    final assets = <String, UpdateAsset>{};
    if (rawAssets is Map<String, dynamic>) {
      for (final entry in rawAssets.entries) {
        if (entry.value is Map<String, dynamic>) {
          assets[entry.key] = UpdateAsset.fromJson(
            entry.value as Map<String, dynamic>,
          );
        }
      }
    }
    return UpdateManifest(
      format: (json['format'] as num?)?.toInt() ?? 1,
      version: (json['version'] ?? '').toString(),
      build: (json['build'] as num?)?.toInt() ?? 0,
      releaseTag: (json['release_tag'] ?? '').toString(),
      releasedAt: (json['released_at'] ?? '').toString(),
      notes: (json['notes'] ?? '').toString(),
      assets: assets,
    );
  }

  UpdateAsset? assetFor(String platformKey) => assets[platformKey];

  AppVersion get appVersion => AppVersion.parse(version, build: build);

  bool isNewerThan(AppVersion current) => appVersion.compareNewer(current) > 0;
}

/// Result of checking all manifest sources.
class UpdateCheckResult {
  const UpdateCheckResult({
    this.manifest,
    this.sourceUrl = '',
    this.updateAvailable = false,
    this.error,
  });

  final UpdateManifest? manifest;
  final String sourceUrl;
  final bool updateAvailable;
  final String? error;

  bool get ok => manifest != null;
}
