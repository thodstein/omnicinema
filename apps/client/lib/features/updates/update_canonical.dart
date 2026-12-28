import 'dart:convert';

/// Deterministic JSON serialization with recursively sorted object keys and no
/// whitespace. Must stay byte-identical to `canonicalJson` in
/// `scripts/generate_update_manifest.mjs` (verified by a cross-language test).
String canonicalJson(Object? value) {
  if (value == null) return 'null';
  if (value is bool) return value ? 'true' : 'false';
  if (value is int) return value.toString();
  if (value is double) {
    if (value.isFinite && value == value.roundToDouble()) {
      return value.toInt().toString();
    }
    return value.toString();
  }
  if (value is String) return jsonEncode(value);
  if (value is List) {
    return '[${value.map(canonicalJson).join(',')}]';
  }
  if (value is Map) {
    final keys = value.keys.map((key) => key.toString()).toList()..sort();
    final entries = keys.map((key) {
      final mapValue = value.containsKey(key)
          ? value[key]
          : value.entries
                .firstWhere((entry) => entry.key.toString() == key)
                .value;
      return '${jsonEncode(key)}:${canonicalJson(mapValue)}';
    });
    return '{${entries.join(',')}}';
  }
  return jsonEncode(value.toString());
}
