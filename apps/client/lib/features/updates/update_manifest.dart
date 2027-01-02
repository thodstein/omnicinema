import '../../core/app_version.dart';
import 'update_canonical.dart';

/// Update channel: `beta` receives main build releases (`build-<N>`,
/// rolling alias `auto-latest`), `stable` receives tagged releases only.
enum UpdateChannel {
  beta('beta', 'Бета (сборки main)'),
  stable('stable', 'Стабильные релизы');

  const UpdateChannel(this.apiValue, this.label);

  final String apiValue;
  final String label;

  static UpdateChannel fromApi(String? value) {
    return value == 'stable' ? UpdateChannel.stable : UpdateChannel.beta;
  }
}

/// Ed25519 signature attached to omnicinema_update.json.
class UpdateSignature {
  const UpdateSignature({
    required this.algorithm,
    required this.keyId,
    required this.value,
  });

  final String algorithm;
  final String keyId;
  final String value;

  factory UpdateSignature.fromJson(Map<String, dynamic> json) {
    return UpdateSignature(
      algorithm: (json['algorithm'] ?? '').toString(),
      keyId: (json['key_id'] ?? '').toString(),
      value: (json['value'] ?? '').toString(),
    );
  }
}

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
  /// Manifest asset key of the optional Windows Inno Setup installer
  /// (`OmniCinemaSetup-<version>.exe`); `windows` stays the portable zip.
  static const String windowsInstallerKey = 'windows_installer';

  const UpdateManifest({
    required this.format,
    required this.version,
    required this.build,
    this.buildNumber = 0,
    required this.releaseTag,
    required this.releasedAt,
    required this.notes,
    required this.assets,
    this.channel = '',
    this.signature,
    this.signingPayload = '',
  });

  final int format;
  final String version;

  /// Platform version code used for update comparison (Android versionCode,
  /// Windows build number). Universal/TV APKs compensate the split-APK ABI
  /// offsets so this value is always comparable with the installed version.
  final int build;

  /// Human-readable build sequence number (`build_number` in the manifest).
  /// Falls back to [build] for legacy manifests without the field.
  final int buildNumber;

  /// Build number shown in the UI.
  int get displayBuild => buildNumber > 0 ? buildNumber : build;

  /// Build number normalized for comparison with an installed version.
  ///
  /// [build] carries the universal update offset (`+5000`) so the universal
  /// APK outranks older split installs, while [buildNumber] is the plain CI
  /// build sequence. Legacy manifests without `build_number` keep the offset
  /// in [build], so it is stripped the same way [AppVersion.displayBuild]
  /// strips ABI offsets from installed split builds.
  int get comparableBuild {
    if (buildNumber > 0 && buildNumber != build) return buildNumber;
    return appVersion.displayBuild;
  }

  final String releaseTag;
  final String releasedAt;
  final String notes;
  final Map<String, UpdateAsset> assets;

  /// `beta` / `stable`; empty for legacy manifests published before channels.
  final String channel;
  final UpdateSignature? signature;

  /// Canonical JSON of the manifest without `signature` — the exact bytes
  /// covered by the Ed25519 signature.
  final String signingPayload;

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
    final rawSignature = json['signature'];
    final payloadMap = Map<String, dynamic>.from(json)..remove('signature');
    final build = (json['build'] as num?)?.toInt() ?? 0;
    final parsedBuildNumber = (json['build_number'] as num?)?.toInt() ?? 0;
    return UpdateManifest(
      format: (json['format'] as num?)?.toInt() ?? 1,
      version: (json['version'] ?? '').toString(),
      build: build,
      buildNumber: parsedBuildNumber > 0 ? parsedBuildNumber : build,
      releaseTag: (json['release_tag'] ?? '').toString(),
      releasedAt: (json['released_at'] ?? '').toString(),
      notes: (json['notes'] ?? '').toString(),
      assets: assets,
      channel: (json['channel'] ?? '').toString().toLowerCase(),
      signature: rawSignature is Map<String, dynamic>
          ? UpdateSignature.fromJson(rawSignature)
          : null,
      signingPayload: canonicalJson(payloadMap),
    );
  }

  UpdateAsset? assetFor(String platformKey) => assets[platformKey];

  /// Windows setup installer asset when the release publishes one.
  UpdateAsset? get windowsInstaller => assets[windowsInstallerKey];

  AppVersion get appVersion => AppVersion.parse(version, build: build);

  /// Whether this manifest describes a build newer than [current].
  ///
  /// Compares semantic versions first and then normalized build numbers, so an
  /// installed split APK (`+1000`/`+2000` ABI offsets) is not reported as
  /// outdated against the manifest universal build (`+5000`) of the same
  /// release.
  bool isNewerThan(AppVersion current) {
    final manifestVersion = AppVersion(
      major: appVersion.major,
      minor: appVersion.minor,
      patch: appVersion.patch,
      build: comparableBuild,
    );
    final installed = AppVersion(
      major: current.major,
      minor: current.minor,
      patch: current.patch,
      build: current.displayBuild,
    );
    return manifestVersion.compareNewer(installed) > 0;
  }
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
