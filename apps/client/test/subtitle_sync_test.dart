import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/player/subtitle_sync.dart';

List<SubtitleCue> _baseCues({int count = 20}) {
  return <SubtitleCue>[
    for (var i = 0; i < count; i++)
      SubtitleCue(
        start: Duration(milliseconds: 10000 + i * 5000 + (i % 3) * 137),
        end: Duration(milliseconds: 10000 + i * 5000 + (i % 3) * 137 + 1800),
        text: 'Реплика $i',
      ),
  ];
}

String _vttFromCues(List<SubtitleCue> cues) => buildWebVttCues(cues);

void main() {
  group('parseSubtitleCues', () {
    test('parses SRT blocks with text and timestamps', () {
      const srt = '''1
00:00:01,000 --> 00:00:03,500
Привет, Нео.

2
00:00:04,000 --> 00:00:06,000
Матрица ждёт.
''';
      final cues = parseSubtitleCues(srt);
      expect(cues, hasLength(2));
      expect(cues[0].start, const Duration(seconds: 1));
      expect(cues[0].end, const Duration(milliseconds: 3500));
      expect(cues[0].text, 'Привет, Нео.');
      expect(cues[1].start, const Duration(seconds: 4));
      expect(cues[1].end, const Duration(seconds: 6));
      expect(cues[1].text, 'Матрица ждёт.');
    });

    test('parses WebVTT and round-trips through buildWebVttCues', () {
      final original = _baseCues(count: 3);
      final vtt = _vttFromCues(original);
      expect(vtt, startsWith('WEBVTT'));
      final parsed = parseSubtitleCues(vtt);
      expect(parsed, hasLength(3));
      for (var i = 0; i < 3; i++) {
        expect(parsed[i].start, original[i].start);
        expect(parsed[i].end, original[i].end);
        expect(parsed[i].text, original[i].text);
      }
    });

    test('empty and malformed input yields no cues', () {
      expect(parseSubtitleCues(''), isEmpty);
      expect(parseSubtitleCues('   \n '), isEmpty);
      expect(parseSubtitleCues('WEBVTT\n\nnot a cue'), isEmpty);
      expect(
        parseSubtitleCues(
          '1\n00:00:05,000 --> 00:00:02,000\nНазад во времени\n',
        ),
        isEmpty,
      );
    });
  });

  group('transformCues', () {
    test('applies offset and scale preserving order and text', () {
      final cues = _baseCues(count: 3);
      final shifted = transformCues(cues, offsetMs: 3500, scale: 1.0);
      expect(shifted, hasLength(3));
      expect(
        shifted.first.start,
        cues.first.start + const Duration(milliseconds: 3500),
      );
      expect(shifted.first.text, cues.first.text);
      expect(
        shifted.last.start,
        cues.last.start + const Duration(milliseconds: 3500),
      );

      final scaled = transformCues(
        const <SubtitleCue>[
          SubtitleCue(
            start: Duration(seconds: 10),
            end: Duration(seconds: 12),
            text: 'a',
          ),
        ],
        offsetMs: 500,
        scale: 0.5,
      );
      expect(scaled.single.start, const Duration(milliseconds: 5500));
      expect(scaled.single.end, const Duration(milliseconds: 6500));
    });

    test(
      'drops cues shifted before zero and invalid scales fall back to 1',
      () {
        const cues = <SubtitleCue>[
          SubtitleCue(
            start: Duration(seconds: 1),
            end: Duration(seconds: 2),
            text: 'early',
          ),
          SubtitleCue(
            start: Duration(seconds: 10),
            end: Duration(seconds: 12),
            text: 'late',
          ),
        ];
        final dropped = transformCues(cues, offsetMs: -1500, scale: 1.0);
        expect(dropped, hasLength(1));
        expect(dropped.single.text, 'late');
        final fallback = transformCues(cues, offsetMs: 0, scale: 0);
        expect(fallback, hasLength(2));
        expect(fallback.first.start, const Duration(seconds: 1));
      },
    );
  });

  group('estimateSubtitleSync', () {
    test('empty cues produce neutral result with zero confidence', () {
      final result = estimateSubtitleSync(
        cues: const <SubtitleCue>[],
        reference: _baseCues(),
      );
      expect(result.offsetMs, 0);
      expect(result.scale, 1.0);
      expect(result.confidence, 0);
    });

    test(
      'identity alignment yields zero offset, scale 1 and high confidence',
      () {
        final cues = _baseCues();
        final result = estimateSubtitleSync(cues: cues, reference: _baseCues());
        expect(result.offsetMs, closeTo(0, 30));
        expect(result.scale, closeTo(1.0, 0.001));
        expect(result.confidence, greaterThan(0.9));
      },
    );

    test('recovers constant +3500ms shift in both directions', () {
      final base = _baseCues();
      // Reference is 3.5s later than cues -> cues must be delayed +3500ms.
      final laterReference = transformCues(base, offsetMs: 3500, scale: 1);
      final positive = estimateSubtitleSync(
        cues: base,
        reference: laterReference,
      );
      expect(positive.offsetMs, closeTo(3500, 30));
      expect(positive.scale, closeTo(1.0, 0.001));
      expect(positive.confidence, greaterThan(0.9));

      // Cues are 3.5s later than the reference -> shift -3500ms.
      final laterCues = transformCues(base, offsetMs: 3500, scale: 1);
      final negative = estimateSubtitleSync(cues: laterCues, reference: base);
      expect(negative.offsetMs, closeTo(-3500, 30));
      expect(negative.scale, closeTo(1.0, 0.001));
    });

    test('recovers -1200ms shift', () {
      final base = _baseCues();
      final earlierReference = transformCues(base, offsetMs: -1200, scale: 1);
      final result = estimateSubtitleSync(
        cues: base,
        reference: earlierReference,
      );
      expect(result.offsetMs, closeTo(-1200, 30));
      expect(result.scale, closeTo(1.0, 0.001));
      expect(result.confidence, greaterThan(0.9));
    });

    test('recovers stretched 0.96x timeline with offset', () {
      final base = _baseCues();
      final ref = transformCues(base, offsetMs: 500, scale: 0.96);
      final result = estimateSubtitleSync(cues: base, reference: ref);
      expect(result.scale, closeTo(0.96, 0.005));
      expect(result.offsetMs, closeTo(500, 100));
      expect(result.confidence, greaterThan(0.8));
    });

    test('recovers stretched 1.04x timeline with negative offset', () {
      final base = _baseCues();
      final ref = transformCues(base, offsetMs: -800, scale: 1.04);
      final result = estimateSubtitleSync(cues: base, reference: ref);
      expect(result.scale, closeTo(1.04, 0.005));
      expect(result.offsetMs, closeTo(-800, 100));
      expect(result.confidence, greaterThan(0.8));
    });

    test('partial overlap aligns matching cues with reduced confidence', () {
      final base = _baseCues();
      final partial = base.sublist(10);
      final result = estimateSubtitleSync(cues: base, reference: partial);
      expect(result.offsetMs, closeTo(0, 30));
      expect(result.scale, closeTo(1.0, 0.005));
      expect(result.confidence, inInclusiveRange(0.3, 0.8));
    });

    test('non-overlapping timelines report low confidence', () {
      final base = _baseCues(count: 4);
      final far = <SubtitleCue>[
        for (final cue in base)
          SubtitleCue(
            start: cue.start + const Duration(hours: 1),
            end: cue.end + const Duration(hours: 1),
            text: cue.text,
          ),
      ];
      final result = estimateSubtitleSync(cues: base, reference: far);
      expect(result.confidence, lessThan(0.2));
      expect(result.scale.isFinite, isTrue);
      expect(result.offsetMs.abs(), lessThanOrEqualTo(60050));
    });

    test('without reference uses video duration within 3% tolerance', () {
      const cues = <SubtitleCue>[
        SubtitleCue(
          start: Duration(seconds: 1),
          end: Duration(seconds: 3),
          text: 'a',
        ),
        SubtitleCue(
          start: Duration(seconds: 95),
          end: Duration(seconds: 100),
          text: 'b',
        ),
      ];
      final within = estimateSubtitleSync(
        cues: cues,
        videoDuration: const Duration(seconds: 102),
      );
      expect(within.scale, 1.0);
      expect(within.offsetMs, 0);
      expect(within.confidence, greaterThan(0));

      final stretched = estimateSubtitleSync(
        cues: cues,
        videoDuration: const Duration(seconds: 104),
      );
      expect(stretched.scale, closeTo(1.04, 0.001));
      expect(stretched.offsetMs, 0);

      // Absurd ratio (subtitle covers only a tiny fragment) is not applied.
      final absurd = estimateSubtitleSync(
        cues: cues,
        videoDuration: const Duration(minutes: 30),
      );
      expect(absurd.scale, 1.0);
      expect(absurd.offsetMs, 0);

      final unknown = estimateSubtitleSync(cues: cues);
      expect(unknown.scale, 1.0);
      expect(unknown.confidence, 0);
    });
  });

  test('formatSubtitleSyncOffset formats signed seconds', () {
    expect(formatSubtitleSyncOffset(3500), '+3.5 с');
    expect(formatSubtitleSyncOffset(-1200), '-1.2 с');
    expect(formatSubtitleSyncOffset(0), '+0.0 с');
  });
}
