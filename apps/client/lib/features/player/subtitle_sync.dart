import 'dart:math' as math;

import 'subtitle_format.dart';

/// A timed subtitle cue (start/end plus payload text).
class SubtitleCue {
  const SubtitleCue({required this.start, required this.end, this.text = ''});

  final Duration start;
  final Duration end;
  final String text;

  @override
  String toString() =>
      'SubtitleCue(${start.inMilliseconds}..${end.inMilliseconds})';
}

/// Result of subtitle timeline estimation.
class SubtitleSyncResult {
  const SubtitleSyncResult({
    required this.offsetMs,
    required this.scale,
    required this.confidence,
  });

  /// Absolute shift in milliseconds applied after scaling:
  /// `newStart = start * scale + offsetMs` (positive = subtitles later).
  final int offsetMs;

  /// Timeline stretch factor (`1.0` = no stretch).
  final double scale;

  /// Normalized alignment confidence in `0..1`.
  final double confidence;

  @override
  String toString() =>
      'SubtitleSyncResult(offsetMs: $offsetMs, scale: $scale, '
      'confidence: $confidence)';
}

/// Formats a sync offset in milliseconds as `+3.5 с` / `-1.2 с`.
String formatSubtitleSyncOffset(int offsetMs) {
  final sign = offsetMs < 0 ? '-' : '+';
  final seconds = (offsetMs.abs() / 1000).toStringAsFixed(1);
  return '$sign$seconds с';
}

/// Parses SRT / WebVTT / ASS subtitle payloads into timed cues.
///
/// SRT and ASS are converted to WebVTT first (via [ensureWebVtt]) so one
/// parser handles every supported format. Invalid blocks and cues without text
/// are skipped.
List<SubtitleCue> parseSubtitleCues(String raw) {
  if (raw.trim().isEmpty) return const <SubtitleCue>[];
  final vtt = ensureWebVtt(raw);
  final blocks = vtt.split(RegExp(r'\n{2,}'));
  final cues = <SubtitleCue>[];
  for (final block in blocks) {
    final lines = block.split('\n');
    var timeIndex = -1;
    RegExpMatch? startMatch;
    RegExpMatch? endMatch;
    for (var i = 0; i < lines.length; i++) {
      final line = lines[i];
      final arrow = line.indexOf('-->');
      if (arrow < 0) continue;
      final left = line.substring(0, arrow);
      final right = line.substring(arrow + 3);
      final sm = _timestampPattern.firstMatch(left);
      final em = _timestampPattern.firstMatch(right);
      if (sm != null && em != null) {
        timeIndex = i;
        startMatch = sm;
        endMatch = em;
        break;
      }
    }
    if (timeIndex < 0 || startMatch == null || endMatch == null) continue;
    final start = _parseTimestampMatch(startMatch);
    final end = _parseTimestampMatch(endMatch);
    if (end <= start) continue;
    final text = lines.sublist(timeIndex + 1).join('\n').trimRight();
    if (text.trim().isEmpty) continue;
    cues.add(SubtitleCue(start: start, end: end, text: text));
  }
  return cues;
}

/// Serializes cues into a WebVTT document accepted by the playback engine.
String buildWebVttCues(List<SubtitleCue> cues) {
  final body = StringBuffer();
  for (final cue in cues) {
    final text = cue.text.trim();
    if (text.isEmpty) continue;
    if (cue.end <= cue.start) continue;
    body
      ..write(_formatVttTimestamp(cue.start))
      ..write(' --> ')
      ..write(_formatVttTimestamp(cue.end))
      ..write('\n')
      ..write(text)
      ..write('\n\n');
  }
  if (body.isEmpty) return 'WEBVTT\n';
  return 'WEBVTT\n\n$body';
}

/// Applies `newStart = start * scale + offsetMs` to every cue (same for end).
///
/// Cues that fall before zero or become non-positive after the transform are
/// dropped; the remaining cues keep their original order. Invalid scales fall
/// back to `1.0`.
List<SubtitleCue> transformCues(
  List<SubtitleCue> cues, {
  required int offsetMs,
  required double scale,
}) {
  final safeScale = scale.isFinite && scale > 0 ? scale : 1.0;
  final offsetUs = offsetMs * 1000;
  final result = <SubtitleCue>[];
  for (final cue in cues) {
    final startUs = (cue.start.inMicroseconds * safeScale).round() + offsetUs;
    final endUs = (cue.end.inMicroseconds * safeScale).round() + offsetUs;
    if (startUs < 0 || endUs <= startUs) continue;
    result.add(
      SubtitleCue(
        start: Duration(microseconds: startUs),
        end: Duration(microseconds: endUs),
        text: cue.text,
      ),
    );
  }
  return result;
}

/// Estimates the timeline correction that aligns [cues] with [reference]
/// (another subtitle track of the same video) or with [videoDuration].
///
/// Reference-based mode correlates cue-start histograms in 250 ms bins over a
/// ±60 s offset search (250 ms coarse step, then ±250 ms in 50 ms steps) and a
/// timestamp-level median refinement. The scale is derived from the span ratio
/// of the two cue sets (with a ±2 % coarse grid as fallback). Without a
/// reference, the last cue end is compared to [videoDuration]: a stretch is
/// suggested only when the deviation exceeds 3 % and stays plausible
/// (0.5..1.5×), with zero offset.
///
/// Returns `offsetMs: 0, scale: 1` with confidence 0 when there is not enough
/// data to align anything.
SubtitleSyncResult estimateSubtitleSync({
  required List<SubtitleCue> cues,
  List<SubtitleCue>? reference,
  Duration? videoDuration,
}) {
  final normalized = _normalizeCues(cues);
  if (normalized.isEmpty) {
    return const SubtitleSyncResult(offsetMs: 0, scale: 1, confidence: 0);
  }
  final ref = reference == null
      ? const <SubtitleCue>[]
      : _normalizeCues(reference);
  if (ref.isNotEmpty) {
    return _estimateAgainstReference(normalized, ref);
  }
  return _estimateFromDuration(normalized, videoDuration);
}

const int _binMs = 250;
const int _maxOffsetMs = 60000;
const int _coarseStepMs = 250;
const int _fineStepMs = 50;
const double _scaleDeviationThreshold = 0.03;

final RegExp _timestampPattern = RegExp(
  r'(?:(\d{1,3}):)?(\d{2}):(\d{2})[.,](\d{1,3})',
);

List<SubtitleCue> _normalizeCues(List<SubtitleCue> cues) {
  final valid = cues
      .where((cue) => !cue.start.isNegative && cue.end > cue.start)
      .toList();
  valid.sort((a, b) => a.start.compareTo(b.start));
  return valid;
}

Duration _parseTimestampMatch(RegExpMatch match) {
  final hours = int.tryParse(match.group(1) ?? '') ?? 0;
  final minutes = int.parse(match.group(2)!);
  final seconds = int.parse(match.group(3)!);
  final fraction = match.group(4)!;
  final millis = switch (fraction.length) {
    1 => int.parse(fraction) * 100,
    2 => int.parse(fraction) * 10,
    _ => int.parse(fraction.substring(0, 3)),
  };
  return Duration(
    hours: hours,
    minutes: minutes,
    seconds: seconds,
    milliseconds: millis,
  );
}

String _formatVttTimestamp(Duration value) {
  final ms = value.isNegative ? 0 : value.inMilliseconds;
  final hours = ms ~/ 3600000;
  final minutes = (ms ~/ 60000) % 60;
  final seconds = (ms ~/ 1000) % 60;
  final millis = ms % 1000;
  String two(int v) => v.toString().padLeft(2, '0');
  return '${two(hours)}:${two(minutes)}:${two(seconds)}.'
      '${millis.toString().padLeft(3, '0')}';
}

SubtitleSyncResult _estimateAgainstReference(
  List<SubtitleCue> cues,
  List<SubtitleCue> reference,
) {
  final refStartsMs = reference
      .map((cue) => cue.start.inMilliseconds)
      .toList(growable: false);
  final cueStartsMs = cues
      .map((cue) => cue.start.inMilliseconds.toDouble())
      .toList(growable: false);
  final anchorMs = cueStartsMs.first;
  final cueSpan =
      (cues.last.end.inMilliseconds - cues.first.start.inMilliseconds)
          .abs()
          .toDouble();
  final refSpan =
      (reference.last.end.inMilliseconds - reference.first.start.inMilliseconds)
          .abs()
          .toDouble();

  final scales = <double>[1.0];
  void addScale(double ratio) {
    if (!ratio.isFinite ||
        ratio < 0.5 ||
        ratio > 2.0 ||
        (ratio - 1.0).abs() <= 0.0005) {
      return;
    }
    if (scales.any((scale) => (scale - ratio).abs() < 0.0005)) return;
    scales.add(ratio);
  }

  if (cueSpan > 0 && refSpan > 0) addScale(refSpan / cueSpan);
  final cueStartSpan =
      cues.last.start.inMilliseconds - cueStartsMs.first.round();
  final refStartSpan = reference.last.start.inMilliseconds - refStartsMs.first;
  if (cueStartSpan > 0 && refStartSpan > 0) {
    addScale(refStartSpan / cueStartSpan);
  }
  for (final coarse in const <double>[0.98, 0.99, 1.01, 1.02]) {
    if (!scales.any((scale) => (scale - coarse).abs() < 0.0005)) {
      scales.add(coarse);
    }
  }

  double bestScore = -1.0;
  double bestScale = 1.0;
  double bestShiftMs = 0.0;

  for (final scale in scales) {
    var scaleShift = 0.0;
    var scaleScore = -1.0;
    void evaluate(double shift) {
      final score = _correlationScore(
        cueStartsMs: cueStartsMs,
        anchorMs: anchorMs,
        scale: scale,
        shiftMs: shift,
        refStartsMs: refStartsMs,
      );
      if (score > scaleScore + 1e-9 ||
          (score > scaleScore - 1e-9 && shift.abs() < scaleShift.abs())) {
        scaleScore = score;
        scaleShift = shift;
      }
    }

    for (var offset = 0; offset <= _maxOffsetMs; offset += _coarseStepMs) {
      if (offset == 0) {
        evaluate(0);
        continue;
      }
      evaluate(offset.toDouble());
      evaluate(-offset.toDouble());
    }
    final coarseShift = scaleShift;
    for (
      var delta = -_coarseStepMs;
      delta <= _coarseStepMs;
      delta += _fineStepMs
    ) {
      evaluate(coarseShift + delta.toDouble());
    }
    final refinedShift = _refineShiftWithMatches(
      cueStartsMs: cueStartsMs,
      anchorMs: anchorMs,
      scale: scale,
      shiftMs: scaleShift,
      refStartsMs: refStartsMs,
    );
    final refinedScore = _correlationScore(
      cueStartsMs: cueStartsMs,
      anchorMs: anchorMs,
      scale: scale,
      shiftMs: refinedShift,
      refStartsMs: refStartsMs,
    );
    if (refinedScore >= scaleScore - 1e-9) {
      scaleScore = refinedScore;
      scaleShift = refinedShift;
    }

    final better =
        scaleScore > bestScore + 1e-9 ||
        (scaleScore > bestScore - 1e-9 &&
            _isPreferredTie(scale, scaleShift, bestScale, bestShiftMs));
    if (better) {
      bestScore = scaleScore;
      bestScale = scale;
      bestShiftMs = scaleShift;
    }
  }

  final offsetMs = (anchorMs - anchorMs * bestScale + bestShiftMs).round();
  return SubtitleSyncResult(
    offsetMs: offsetMs,
    scale: bestScale,
    confidence: bestScore.clamp(0.0, 1.0),
  );
}

bool _isPreferredTie(
  double scale,
  double shiftMs,
  double bestScale,
  double bestShiftMs,
) {
  final scaleDist = (scale - 1.0).abs();
  final bestScaleDist = (bestScale - 1.0).abs();
  if (scaleDist < bestScaleDist - 1e-9) return true;
  if (scaleDist > bestScaleDist + 1e-9) return false;
  return shiftMs.abs() < bestShiftMs.abs();
}

/// Normalized correlation score in `0..1`: how many transformed cue starts
/// match a reference start within one 250 ms bin, counted symmetrically for
/// cues and references (`(matchedCues + matchedRefs) / (n + m)`).
///
/// A 250 ms tolerance keeps the coarse 250 ms offset grid from aliasing when
/// the true offset falls between grid points; the timestamp-level median
/// refinement then recovers the exact shift.
double _correlationScore({
  required List<double> cueStartsMs,
  required double anchorMs,
  required double scale,
  required double shiftMs,
  required List<int> refStartsMs,
}) {
  if (cueStartsMs.isEmpty || refStartsMs.isEmpty) return 0;
  const tolerance = _binMs;
  final cueCount = cueStartsMs.length;
  final refCount = refStartsMs.length;
  var matchedCues = 0;
  var refIndex = 0;
  for (final start in cueStartsMs) {
    final transformed = anchorMs + (start - anchorMs) * scale + shiftMs;
    while (refIndex < refCount &&
        refStartsMs[refIndex] < transformed - tolerance) {
      refIndex++;
    }
    if (refIndex < refCount &&
        refStartsMs[refIndex] <= transformed + tolerance) {
      matchedCues++;
    }
  }
  var matchedRefs = 0;
  var cueIndex = 0;
  for (final ref in refStartsMs) {
    while (cueIndex < cueCount) {
      final transformed =
          anchorMs + (cueStartsMs[cueIndex] - anchorMs) * scale + shiftMs;
      if (transformed < ref - tolerance) {
        cueIndex++;
        continue;
      }
      if (transformed <= ref + tolerance) matchedRefs++;
      break;
    }
  }
  return (matchedCues + matchedRefs) / (cueCount + refCount);
}

double _refineShiftWithMatches({
  required List<double> cueStartsMs,
  required double anchorMs,
  required double scale,
  required double shiftMs,
  required List<int> refStartsMs,
}) {
  final deltas = <double>[];
  for (final start in cueStartsMs) {
    final transformed = anchorMs + (start - anchorMs) * scale + shiftMs;
    final nearest = _nearestValue(refStartsMs, transformed);
    if (nearest == null) continue;
    final delta = nearest - transformed;
    if (delta.abs() <= _binMs + 50) deltas.add(delta);
  }
  if (deltas.isEmpty) return shiftMs;
  deltas.sort();
  final median = deltas[deltas.length ~/ 2];
  return shiftMs + median;
}

int? _nearestValue(List<int> sorted, double value) {
  if (sorted.isEmpty) return null;
  var low = 0;
  var high = sorted.length - 1;
  while (low < high) {
    final mid = (low + high) ~/ 2;
    if (sorted[mid] < value) {
      low = mid + 1;
    } else {
      high = mid;
    }
  }
  int? best;
  var bestDistance = double.infinity;
  for (final index in <int>[low - 1, low]) {
    if (index < 0 || index >= sorted.length) continue;
    final distance = (sorted[index] - value).abs();
    if (distance < bestDistance) {
      bestDistance = distance;
      best = sorted[index];
    }
  }
  return best;
}

SubtitleSyncResult _estimateFromDuration(
  List<SubtitleCue> cues,
  Duration? videoDuration,
) {
  if (videoDuration == null || videoDuration <= Duration.zero) {
    return const SubtitleSyncResult(offsetMs: 0, scale: 1, confidence: 0);
  }
  final lastEndMs = cues
      .map((cue) => cue.end.inMilliseconds)
      .reduce(math.max)
      .toDouble();
  if (lastEndMs <= 0) {
    return const SubtitleSyncResult(offsetMs: 0, scale: 1, confidence: 0);
  }
  final ratio = videoDuration.inMilliseconds / lastEndMs;
  if (!ratio.isFinite) {
    return const SubtitleSyncResult(offsetMs: 0, scale: 1, confidence: 0);
  }
  if ((ratio - 1.0).abs() > _scaleDeviationThreshold &&
      ratio >= 0.5 &&
      ratio <= 1.5) {
    return SubtitleSyncResult(offsetMs: 0, scale: ratio, confidence: 0.6);
  }
  return const SubtitleSyncResult(offsetMs: 0, scale: 1, confidence: 0.3);
}
