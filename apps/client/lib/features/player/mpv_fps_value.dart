/// Parses a raw mpv fps property value (`estimated-vf-fps` / `container-fps`).
///
/// Returns 0 when the value is empty, non-numeric, non-finite or non-positive.
double parseMpvFpsValue(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return 0;
  final value = double.tryParse(trimmed);
  if (value == null || !value.isFinite || value <= 0) return 0;
  return value;
}
