/// Converts SRT/ASS subtitle payloads into WebVTT so the same subtitle data
/// renders in libmpv (native), the HTML `<track>` element (web) and tests.
///
/// WebVTT is already returned unchanged (BOM/CRLF normalized).
String ensureWebVtt(String raw) {
  final normalized = raw
      .replaceFirst('\uFEFF', '')
      .replaceAll('\r\n', '\n')
      .replaceAll('\r', '\n');
  final trimmed = normalized.trimLeft();
  if (trimmed.toUpperCase().startsWith('WEBVTT')) {
    return '${trimmed.trimRight()}\n';
  }
  if (RegExp(
    r'^\s*\[Script Info\]|^\s*\[Events\]',
    multiLine: true,
  ).hasMatch(trimmed)) {
    final cues = _convertAss(trimmed);
    if (cues.isNotEmpty) return cues;
  }
  return _convertSrt(trimmed);
}

String _convertSrt(String input) {
  final blocks = input.split(RegExp(r'\n{2,}'));
  final cues = <String>[];
  final timestamp = RegExp(
    r'(\d{1,2}:\d{2}:\d{2}[,.]\d{1,3}|\d{1,2}:\d{2}[,.]\d{1,3})\s*-->\s*'
    r'(\d{1,2}:\d{2}:\d{2}[,.]\d{1,3}|\d{1,2}:\d{2}[,.]\d{1,3})',
  );
  for (final block in blocks) {
    final lines = block.split('\n');
    var timeIndex = -1;
    RegExpMatch? match;
    for (var i = 0; i < lines.length; i++) {
      final m = timestamp.firstMatch(lines[i]);
      if (m != null) {
        timeIndex = i;
        match = m;
        break;
      }
    }
    if (match == null || timeIndex < 0) continue;
    final start = _srtTimeToVtt(match.group(1)!);
    final end = _srtTimeToVtt(match.group(2)!);
    final textLines = lines.sublist(timeIndex + 1).join('\n').trimRight();
    if (textLines.trim().isEmpty) continue;
    cues.add('$start --> $end\n$textLines');
  }
  final body = cues.join('\n\n');
  return body.isEmpty ? 'WEBVTT\n' : 'WEBVTT\n\n$body\n';
}

String _srtTimeToVtt(String value) {
  var text = value.replaceAll(',', '.');
  final dot = text.indexOf('.');
  if (dot >= 0) {
    final fraction = text.substring(dot + 1);
    if (fraction.length == 1) {
      text = '${text.substring(0, dot)}.${fraction}00';
    } else if (fraction.length == 2) {
      text = '${text.substring(0, dot)}.${fraction}0';
    }
  }
  final parts = text.split(':');
  if (parts.length == 2) {
    return '00:${parts[0].padLeft(2, '0')}:${parts[1]}';
  }
  return '${parts[0].padLeft(2, '0')}:${parts[1]}:${parts[2]}';
}

String _convertAss(String input) {
  final lines = input.split('\n');
  var inEvents = false;
  var fields = <String>[];
  final cues = <String>[];
  for (final rawLine in lines) {
    final line = rawLine.trim();
    if (line.startsWith('[')) {
      inEvents = line.toLowerCase() == '[events]';
      continue;
    }
    if (!inEvents) continue;
    if (line.toLowerCase().startsWith('format:')) {
      fields = line
          .substring('format:'.length)
          .split(',')
          .map((e) => e.trim().toLowerCase())
          .toList();
      continue;
    }
    if (!line.toLowerCase().startsWith('dialogue:')) continue;
    final payload = line.substring('dialogue:'.length).trimLeft();
    final parts = fields.isEmpty
        ? _splitAssDefault(payload)
        : _splitAssWithFormat(payload, fields.length);
    if (parts == null) continue;
    final effectiveFields = fields.isEmpty
        ? const [
            'layer',
            'start',
            'end',
            'style',
            'name',
            'marginl',
            'marginr',
            'marginv',
            'effect',
            'text',
          ]
        : fields;
    final startIndex = effectiveFields.indexOf('start');
    final endIndex = effectiveFields.indexOf('end');
    final textIndex = effectiveFields.indexOf('text');
    if (startIndex < 0 ||
        endIndex < 0 ||
        textIndex < 0 ||
        parts.length <= textIndex) {
      continue;
    }
    final start = _assTime(parts[startIndex]);
    final end = _assTime(parts[endIndex]);
    if (start.isEmpty || end.isEmpty) continue;
    var text = parts[textIndex];
    text = text
        .replaceAll(RegExp(r'\{[^}]*\}'), '')
        .replaceAll(r'\N', '\n')
        .replaceAll(r'\n', '\n')
        .replaceAll(r'\h', ' ')
        .trim();
    if (text.isEmpty) continue;
    cues.add('$start --> $end\n$text');
  }
  final body = cues.join('\n\n');
  return body.isEmpty ? 'WEBVTT\n' : 'WEBVTT\n\n$body\n';
}

List<String>? _splitAssDefault(String payload) {
  final parts = payload.split(',');
  if (parts.length < 10) return null;
  return [
    ...parts.sublist(0, 9).map((e) => e.trim()),
    parts.sublist(9).join(','),
  ];
}

List<String>? _splitAssWithFormat(String payload, int count) {
  if (count <= 0) return null;
  final parts = payload.split(',');
  if (parts.length < count) return null;
  return [
    ...parts.sublist(0, count - 1).map((e) => e.trim()),
    parts.sublist(count - 1).join(','),
  ];
}

String _assTime(String raw) {
  final value = raw.trim();
  final match = RegExp(r'^(\d):(\d{2}):(\d{2})\.(\d{1,2})$').firstMatch(value);
  if (match == null) return '';
  final hours = match.group(1)!.padLeft(2, '0');
  final minutes = match.group(2)!;
  final seconds = match.group(3)!;
  final centis = match.group(4)!.padRight(2, '0');
  final millis = (int.parse(centis) * 10).toString().padLeft(3, '0');
  return '$hours:$minutes:$seconds.$millis';
}
