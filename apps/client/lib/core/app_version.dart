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

  /// Compares numeric build numbers when both are known, otherwise semantic parts.
  ///
  /// Returns a positive number when this version is newer than [other].
  int compareNewer(AppVersion other) {
    if (build > 0 && other.build > 0 && build != other.build) {
      return build - other.build;
    }
    if (major != other.major) return major - other.major;
    if (minor != other.minor) return minor - other.minor;
    return patch - other.patch;
  }

  @override
  String toString() => build > 0
      ? '$major.$minor.$patch (сборка $build)'
      : '$major.$minor.$patch';
}
