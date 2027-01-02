import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/ui/detail/detail_streams_section.dart';
import 'package:omnicinema/ui/theme.dart';

StreamOption _option({
  required String sourceId,
  String provider = 'kodik',
  String sourceType = 'hls',
  String title = 'Поток',
  String quality = '1080p',
  String playUrl = '',
  String? magnet,
  int? seeders,
  String? voiceStudio,
  bool hasRuSubs = false,
  int sizeBytes = 0,
  double healthScore = 0,
}) {
  final torrent = sourceType == 'torrent';
  return StreamOption(
    sourceId: sourceId,
    providerName: provider,
    sourceType: sourceType,
    title: title,
    quality: quality,
    playUrl: playUrl.isEmpty && !torrent
        ? 'https://cdn.example/$sourceId.m3u8'
        : playUrl,
    magnetUri: magnet,
    seeders: seeders,
    voiceStudio: voiceStudio,
    hasRuSubs: hasRuSubs,
    sizeBytes: sizeBytes,
    healthScore: healthScore,
  );
}

Finder _key(String value) => find.byKey(ValueKey<String>(value));

Future<void> _pumpSection(
  WidgetTester tester, {
  required List<StreamOption> streams,
  String filter = 'all',
  String? error,
  bool resolving = false,
  bool playBusy = false,
  bool downloadsAvailable = false,
  bool compact = false,
  bool largeCards = false,
  ValueChanged<int>? onPlay,
  ValueChanged<int>? onDownload,
  ValueChanged<int>? onCopy,
  ValueChanged<String>? onFilterChanged,
  VoidCallback? onRetry,
}) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(1280, 1400);
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(
        body: SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: MediaDetailStreamsSection(
            streams: streams,
            resolving: resolving,
            error: error,
            filter: filter,
            onFilterChanged: onFilterChanged ?? (_) {},
            onRetry: onRetry ?? () {},
            onPlay: onPlay ?? (_) {},
            onDownload: onDownload ?? (_) {},
            onCopy: onCopy ?? (_) {},
            downloadsAvailable: downloadsAvailable,
            playBusy: playBusy,
            compact: compact,
            largeCards: largeCards,
          ),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets(
    'groups six options from two providers into two cards with quality chips',
    (tester) async {
      final streams = <StreamOption>[
        _option(
          sourceId: 'kodik:1080',
          provider: 'kodik',
          voiceStudio: 'Дубляж',
          title: 'Фильм',
          quality: '1080p',
          sourceType: 'hls',
          sizeBytes: 2147483648,
          hasRuSubs: true,
          healthScore: 9.4,
        ),
        _option(
          sourceId: 'kodik:720',
          provider: 'kodik',
          voiceStudio: 'Дубляж',
          title: 'Фильм',
          quality: '720p',
          sourceType: 'mp4',
          sizeBytes: 734003200,
        ),
        _option(
          sourceId: 'kodik:4k',
          provider: 'kodik',
          voiceStudio: 'Дубляж',
          title: 'Фильм',
          quality: '4K',
          sourceType: 'hls',
          sizeBytes: 4294967296,
          hasRuSubs: true,
        ),
        _option(
          sourceId: 'yts:1080',
          provider: 'yts',
          title: 'Торрент',
          quality: '1080p',
          sourceType: 'torrent',
          magnet: 'magnet:?xt=urn:btih:${'a' * 40}',
          seeders: 42,
          sizeBytes: 2147483648,
        ),
        _option(
          sourceId: 'yts:720',
          provider: 'yts',
          title: 'Торрент',
          quality: '720p',
          sourceType: 'torrent',
          magnet: 'magnet:?xt=urn:btih:${'b' * 40}',
          seeders: 12,
          sizeBytes: 1073741824,
        ),
        _option(
          sourceId: 'yts:sd',
          provider: 'yts',
          title: 'Торрент',
          quality: 'SD',
          sourceType: 'torrent',
          magnet: 'magnet:?xt=urn:btih:${'c' * 40}',
          seeders: 3,
        ),
      ];

      await _pumpSection(tester, streams: streams, downloadsAvailable: true);

      expect(_key('stream-group-0'), findsOneWidget);
      expect(_key('stream-group-1'), findsOneWidget);
      expect(_key('stream-group-2'), findsNothing);
      expect(find.text('Фильм'), findsOneWidget);
      expect(find.text('Торрент'), findsOneWidget);

      // Qualities are deduplicated and sorted descending inside each group.
      for (final key in <String>[
        'stream-quality-0-4K',
        'stream-quality-0-1080p',
        'stream-quality-0-720p',
        'stream-quality-1-1080p',
        'stream-quality-1-720p',
        'stream-quality-1-SD',
      ]) {
        expect(_key(key), findsOneWidget, reason: 'missing chip $key');
      }
      double chipLeft(String key) => tester.getTopLeft(_key(key)).dx;
      expect(
        chipLeft('stream-quality-0-4K'),
        lessThan(chipLeft('stream-quality-0-1080p')),
      );
      expect(
        chipLeft('stream-quality-0-1080p'),
        lessThan(chipLeft('stream-quality-0-720p')),
      );
      expect(
        chipLeft('stream-quality-1-1080p'),
        lessThan(chipLeft('stream-quality-1-720p')),
      );
      expect(
        chipLeft('stream-quality-1-720p'),
        lessThan(chipLeft('stream-quality-1-SD')),
      );

      // Default variant is the first option of each group in source order.
      expect(_key('stream-play-0'), findsOneWidget);
      expect(_key('stream-play-1'), findsNothing);
      expect(_key('stream-play-2'), findsNothing);
      expect(_key('stream-play-3'), findsOneWidget);
      expect(_key('stream-play-4'), findsNothing);
      expect(_key('stream-play-5'), findsNothing);
      expect(_key('stream-download-0'), findsOneWidget);
      expect(_key('stream-copy-0'), findsOneWidget);
      expect(find.text('hls  •  2.00 ГБ'), findsOneWidget);
      expect(find.text('RU субтитры'), findsOneWidget);
      expect(find.text('Дубляж'), findsOneWidget);
      expect(find.text('torrent  •  сиды 42  •  2.00 ГБ'), findsOneWidget);
      expect(
        tester.widget<ChoiceChip>(_key('stream-quality-0-1080p')).selected,
        isTrue,
      );

      // Switching the chip switches the active variant and its metadata.
      await tester.tap(_key('stream-quality-0-720p'));
      await tester.pumpAndSettle();
      expect(_key('stream-play-0'), findsNothing);
      expect(_key('stream-play-1'), findsOneWidget);
      expect(_key('stream-download-1'), findsOneWidget);
      expect(_key('stream-copy-1'), findsOneWidget);
      expect(find.text('hls  •  2.00 ГБ'), findsNothing);
      expect(find.text('mp4  •  700 МБ'), findsOneWidget);
      expect(find.text('RU субтитры'), findsNothing);
      expect(
        tester.widget<ChoiceChip>(_key('stream-quality-0-720p')).selected,
        isTrue,
      );
      expect(
        tester.widget<ChoiceChip>(_key('stream-quality-0-1080p')).selected,
        isFalse,
      );

      await tester.tap(_key('stream-quality-1-SD'));
      await tester.pumpAndSettle();
      expect(_key('stream-play-3'), findsNothing);
      expect(_key('stream-play-5'), findsOneWidget);
      expect(find.text('torrent  •  сиды 3'), findsOneWidget);
    },
  );

  testWidgets(
    'D-Pad left/right cycles quality inside a group and keeps focus',
    (tester) async {
      final streams = <StreamOption>[
        _option(sourceId: 'k:720', title: 'Фильм', quality: '720p'),
        _option(sourceId: 'k:1080', title: 'Фильм', quality: '1080p'),
        _option(sourceId: 'k:4k', title: 'Фильм', quality: '4K'),
      ];
      await _pumpSection(tester, streams: streams, onPlay: (_) {});

      final playNode = tester
          .widget<FilledButton>(_key('stream-play-0'))
          .focusNode!;
      playNode.requestFocus();
      await tester.pump();
      expect(playNode.hasFocus, isTrue);

      // Default is 720p (last in descending order); left goes to 1080p.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pump();
      await tester.pump();
      expect(_key('stream-play-1'), findsOneWidget);
      expect(_key('stream-play-0'), findsNothing);
      expect(
        tester.widget<FilledButton>(_key('stream-play-1')).focusNode!.hasFocus,
        isTrue,
      );

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pump();
      await tester.pump();
      expect(_key('stream-play-2'), findsOneWidget);
      expect(
        tester.widget<FilledButton>(_key('stream-play-2')).focusNode!.hasFocus,
        isTrue,
      );

      // Left wraps around to 720p; right cycles back to 4K and then 1080p.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pump();
      await tester.pump();
      expect(_key('stream-play-0'), findsOneWidget);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      await tester.pump();
      expect(_key('stream-play-2'), findsOneWidget);
      expect(
        tester.widget<FilledButton>(_key('stream-play-2')).focusNode!.hasFocus,
        isTrue,
      );

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      await tester.pump();
      expect(_key('stream-play-1'), findsOneWidget);
      expect(
        tester.widget<FilledButton>(_key('stream-play-1')).focusNode!.hasFocus,
        isTrue,
      );
    },
  );

  testWidgets('duplicate qualities in a group collapse into one chip', (
    tester,
  ) async {
    final streams = <StreamOption>[
      _option(
        sourceId: 'k:1080:a',
        title: 'Фильм',
        quality: '1080p',
        playUrl: 'https://cdn.example/a.m3u8',
      ),
      _option(
        sourceId: 'k:1080:b',
        title: 'Фильм',
        quality: '1080p',
        playUrl: 'https://cdn.example/b.m3u8',
      ),
      _option(
        sourceId: 'k:720',
        title: 'Фильм',
        quality: '720p',
        playUrl: 'https://cdn.example/c.m3u8',
      ),
    ];
    await _pumpSection(tester, streams: streams);

    final card = _key('stream-group-0');
    expect(card, findsOneWidget);
    expect(_key('stream-group-1'), findsNothing);
    expect(
      find.descendant(of: card, matching: find.byType(ChoiceChip)),
      findsNWidgets(2),
    );
    expect(_key('stream-quality-0-1080p'), findsOneWidget);
    expect(_key('stream-quality-0-720p'), findsOneWidget);
    expect(_key('stream-play-0'), findsOneWidget);
    expect(_key('stream-play-1'), findsNothing);

    await tester.tap(_key('stream-quality-0-720p'));
    await tester.pumpAndSettle();
    expect(_key('stream-play-2'), findsOneWidget);

    // Selecting 1080p again picks the first variant with that quality.
    await tester.tap(_key('stream-quality-0-1080p'));
    await tester.pumpAndSettle();
    expect(_key('stream-play-0'), findsOneWidget);
    expect(_key('stream-play-1'), findsNothing);
  });

  testWidgets('play, download and copy use the selected variant index', (
    tester,
  ) async {
    final played = <int>[];
    final downloaded = <int>[];
    final copied = <int>[];
    final streams = <StreamOption>[
      _option(
        sourceId: 'k:1080',
        title: 'Фильм',
        quality: '1080p',
        playUrl: 'https://cdn.example/1080.m3u8',
      ),
      _option(
        sourceId: 'k:720',
        title: 'Фильм',
        quality: '720p',
        playUrl: 'https://cdn.example/720.mp4',
      ),
    ];
    await _pumpSection(
      tester,
      streams: streams,
      downloadsAvailable: true,
      onPlay: played.add,
      onDownload: downloaded.add,
      onCopy: copied.add,
    );

    await tester.tap(_key('stream-play-0'));
    await tester.tap(_key('stream-download-0'));
    await tester.tap(_key('stream-copy-0'));
    await tester.pump();
    expect(played, <int>[0]);
    expect(downloaded, <int>[0]);
    expect(copied, <int>[0]);

    await tester.tap(_key('stream-quality-0-720p'));
    await tester.pumpAndSettle();
    await tester.tap(_key('stream-play-1'));
    await tester.tap(_key('stream-download-1'));
    await tester.tap(_key('stream-copy-1'));
    await tester.pump();
    expect(played, <int>[0, 1]);
    expect(downloaded, <int>[0, 1]);
    expect(copied, <int>[0, 1]);
  });

  testWidgets('single-variant group keeps the familiar card without chips', (
    tester,
  ) async {
    final streams = <StreamOption>[
      _option(
        sourceId: 'kodik:1',
        title: 'Поток 1080p',
        quality: '1080p',
        hasRuSubs: true,
      ),
    ];
    await _pumpSection(tester, streams: streams);

    expect(_key('stream-group-0'), findsOneWidget);
    expect(find.byType(ChoiceChip), findsNothing);
    expect(find.text('Поток 1080p'), findsOneWidget);
    expect(_key('stream-play-0'), findsOneWidget);
    expect(_key('stream-copy-0'), findsOneWidget);
  });

  testWidgets('filter without matching streams shows the filter-empty state', (
    tester,
  ) async {
    final streams = <StreamOption>[
      _option(
        sourceId: 'k:1',
        provider: 'kodik',
        title: 'Поток 1',
        quality: '1080p',
      ),
      _option(
        sourceId: 'k:2',
        provider: 'ivi',
        title: 'Поток 2',
        quality: '720p',
      ),
    ];
    await _pumpSection(tester, streams: streams, filter: 'ru');

    expect(_key('detail-streams-filter-empty'), findsOneWidget);
    expect(_key('stream-group-0'), findsNothing);
    expect(_key('stream-play-0'), findsNothing);
  });
}
