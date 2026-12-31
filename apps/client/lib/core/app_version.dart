/// Semantic application version plus monotonic build number.
class AppVersion {
  const AppVersion({
    required this.major,
    required this.minor,
    required this.patch,
    this.build = 0,
  });

  final int major;
  final int minor;
  final int patch;
  final int build;

  /// Parses `1.2.3` or `1.2.3+45`. Missing or malformed parts become zero.
  factory AppVersion.parse(String version, {int build = 0}) {
    var name = version.trim();
    var parsedBuild = build;
    if (name.contains('+')) {
      final parts = name.split('+');
      name = parts.first;
      parsedBuild = int.tryParse(parts.last.trim()) ?? parsedBuild;
    }
    final numbers = name
        .split('.')
        .map((part) => int.tryParse(part.trim()) ?? 0)
        .toList();
    return AppVersion(
      major: numbers.isNotEmpty ? numbers[0] : 0,
      minor: numbers.length > 1 ? numbers[1] : 0,
      patch: numbers.length > 2 ? numbers[2] : 0,
      build: parsedBuild,
    );
  }

  /// Human-readable CI build sequence behind the APK versionCode.
  ///
  /// Release packages carry versionCode offsets: split APKs add `1000`
  /// (armeabi-v7a) or `2000` (arm64-v8a) and the universal update packages
  /// add `5000` so they can upgrade any split build. The published build
  /// sequence (`build-<N>`, `build_number` in the update manifest) is the
  /// remainder.
  int get displayBuild {
    if (build >= 5000) return build - 5000;
    if (build >= 2000) return build - 2000;
    if (build >= 1000) return build - 1000;
    return build;
  }

  /// Compares semantic versions first; when the version names are equal,
  /// falls back to the numeric build number (when both are known).
  ///
  /// Semantic parts come first because split Android APKs receive an ABI
  /// version-code offset (e.g. 1003 for build 3) while the universal APK used
  /// by the updater keeps the plain build number.
  ///
  /// Returns a positive number when this version is newer than [other].
  int compareNewer(AppVersion other) {
    if (major != other.major) return major - other.major;
    if (minor != other.minor) return minor - other.minor;
    if (patch != other.patch) return patch - other.patch;
    if (build > 0 && other.build > 0) return build - other.build;
    return 0;
  }

  @override
  String toString() => build > 0
      ? '$major.$minor.$patch (сборка $displayBuild)'
      : '$major.$minor.$patch';
}
