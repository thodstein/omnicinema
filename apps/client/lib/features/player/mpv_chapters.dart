import 'dart:convert';

import 'playback_backend.dart';

/// Parses an mpv `chapter-list` property string into chapters.
///
/// Supports both JSON (modern mpv) and the classic mpv node string form
/// (`[{title=Intro, time=0.000}, ...]`). Invalid/empty input yields `[]`.
List<PlaybackChapter> parseMpvChapters(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return const [];
  if (trimmed.startsWith('[')) {
    try {
      final decoded = jsonDecode(trimmed);
      if (decoded is List) {
        final chapters = <PlaybackChapter>[];
        for (final item in decoded) {
          if (item is! Map) continue;
          final time = item['time'];
          if (time is! num || time < 0) continue;
          chapters.add(
            PlaybackChapter(
              start: Duration(milliseconds: (time * 1000).round()),
              title: (item['title'] ?? '').toString(),
            ),
          );
        }
        chapters.sort((a, b) => a.start.compareTo(b.start));
        return chapters;
      }
    } catch (_) {
      // Fall through to the classic mpv node parser.
    }
  }
  final chapters = <PlaybackChapter>[];
  final blockPattern = RegExp(r'\{([^{}]*)\}');
  final timePattern = RegExp(r'time\s*=\s*([0-9]+(?:\.[0-9]+)?)');
  final titlePattern = RegExp(r'title\s*=\s*([^,}]*)');
  for (final match in blockPattern.allMatches(trimmed)) {
    final body = match.group(1) ?? '';
    final timeMatch = timePattern.firstMatch(body);
    final time = double.tryParse(timeMatch?.group(1) ?? '');
    if (time == null || time < 0) continue;
    final title = (titlePattern.firstMatch(body)?.group(1) ?? '').trim();
    chapters.add(
      PlaybackChapter(
        start: Duration(milliseconds: (time * 1000).round()),
        title: title,
      ),
    );
  }
  chapters.sort((a, b) => a.start.compareTo(b.start));
  return chapters;
}
