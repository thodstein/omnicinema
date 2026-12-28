final RegExp _ipv4Pattern = RegExp(
  r'^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$',
);

final RegExp _domainPattern = RegExp(
  r'^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$',
);

/// Strict IPv4 validation without DNS resolution.
bool isValidIpv4Address(String value) {
  if (value.isEmpty || value.length > 15) return false;
  return _ipv4Pattern.hasMatch(value);
}

/// Strict IPv6 validation (compressed and IPv4-embedded forms accepted).
bool isValidIpv6Address(String value) {
  if (value.isEmpty || value.length > 45) return false;
  if (RegExp(r'\s').hasMatch(value) ||
      value.contains('%') ||
      value.contains('/') ||
      value.contains('[') ||
      value.contains(']')) {
    return false;
  }
  int? partUnits(String part, {required bool allowIpv4}) {
    if (part.isEmpty) return null;
    if (part.contains('.')) {
      if (!allowIpv4) return null;
      return isValidIpv4Address(part) ? 2 : null;
    }
    if (part.length > 4) return null;
    if (!RegExp(r'^[0-9a-fA-F]+$').hasMatch(part)) return null;
    return 1;
  }

  final compressionIndex = value.indexOf('::');
  final hasCompression = compressionIndex >= 0;
  if (hasCompression && value.indexOf('::', compressionIndex + 1) >= 0) {
    return false;
  }
  var count = 0;
  if (hasCompression) {
    final left = value.substring(0, compressionIndex);
    final right = value.substring(compressionIndex + 2);
    final leftParts = left.isEmpty ? const <String>[] : left.split(':');
    final rightParts = right.isEmpty ? const <String>[] : right.split(':');
    for (final part in leftParts) {
      final units = partUnits(part, allowIpv4: false);
      if (units == null) return false;
      count += units;
    }
    for (var index = 0; index < rightParts.length; index++) {
      final units = partUnits(
        rightParts[index],
        allowIpv4: index == rightParts.length - 1,
      );
      if (units == null) return false;
      count += units;
    }
    if (count >= 8) return false;
  } else {
    final parts = value.split(':');
    for (var index = 0; index < parts.length; index++) {
      final units = partUnits(
        parts[index],
        allowIpv4: index == parts.length - 1,
      );
      if (units == null) return false;
      count += units;
    }
    if (count != 8) return false;
  }
  return true;
}

/// Domain name validation for lowercase DNS hostnames (without scheme/path).
bool isValidDomainName(String value) {
  if (value.isEmpty || value.length > 253) return false;
  if (!_domainPattern.hasMatch(value)) return false;
  for (final label in value.split('.')) {
    if (label.isEmpty || label.length > 63) return false;
  }
  return true;
}

/// Splits comma/whitespace-separated domain input into lowercase unique tokens.
///
/// Invalid tokens are intentionally kept so that the generator can report a
/// validation error instead of silently dropping user input.
List<String> parseDomainTokens(String raw) {
  final result = <String>[];
  final seen = <String>{};
  for (final token in raw.split(RegExp(r'[,\s]+'))) {
    final normalized = token.trim().toLowerCase();
    if (normalized.isEmpty) continue;
    if (seen.add(normalized)) result.add(normalized);
  }
  return result;
}
