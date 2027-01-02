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
  );
}

Finder _key(String value) => find.byKey(ValueKey<String>(value));

void _setView(WidgetTester tester) {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(1280, 1800);
  addTearDown(tester.view.reset);
}

Future<void> _pumpSection(
  WidgetTester tester, {
  required List<StreamOption> streams,
  String filter = 'all',
  bool legacy = false,
  ValueChanged<String>? onFilterChanged,
}) async {
  _setView(tester);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(
        body: SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: MediaDetailStreamsSection(
            streams: streams,
            resolving: false,
            error: null,
            filter: filter,
            onFilterChanged: legacy ? (onFilterChanged ?? (_) {}) : null,
            onRetry: () {},
            onPlay: (_) {},
            onDownload: (_) {},
            onCopy: (_) {},
            downloadsAvailable: false,
          ),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  group('stream filter chips visibility', () {
    testWidgets('row is hidden for a single stream', (tester) async {
      await _pumpSection(
        tester,
        streams: <StreamOption>[
          _option(sourceId: 'k:1', title: 'Единственный', quality: '1080p'),
        ],
      );
      expect(_key('detail-streams-filters'), findsNothing);
      expect(_key('detail-streams-count'), findsNothing);
      expect(_key('stream-filter-all'), findsNothing);
      expect(_key('stream-group-0'), findsOneWidget);
    });

    testWidgets('only chips with at least one matching option are shown', (
      tester,
    ) async {
      final streams = <StreamOption>[
        _option(
          sourceId: 'kodik:1080',
          provider: 'kodik',
          title: 'Фильм',
          quality: '1080p',
          voiceStudio: 'Дубляж',
        ),
        _option(
          sourceId: 'ivi:720',
          provider: 'ivi',
          sourceType: 'mp4',
          title: 'Онлайн',
          quality: '720p',
        ),
      ];
      await _pumpSection(tester, streams: streams);

      expect(_key('detail-streams-filters'), findsOneWidget);
      expect(find.text('Потоков: 2'), findsOneWidget);
      for (final id in <String>['all', '1080p', 'seeded', 'ru']) {
        expect(
          _key('stream-filter-$id'),
          findsOneWidget,
          reason: 'missing chip $id',
        );
      }
      for (final id in <String>['uhd', 'hdr', 'torrent', 'online']) {
        expect(
          _key('stream-filter-$id'),
          findsNothing,
          reason: 'unexpected chip $id',
        );
      }
      expect(find.text('Все'), findsOneWidget);
      expect(find.text('1080p'), findsWidgets);
      expect(find.text('С сидами'), findsOneWidget);
      expect(find.text('RU озвучка'), findsOneWidget);

      // Selected chip uses the theme accent.
      final theme = Theme.of(tester.element(_key('stream-filter-all')));
      final allChip = tester.widget<ChoiceChip>(_key('stream-filter-all'));
      expect(allChip.selected, isTrue);
      expect(allChip.selectedColor, isNotNull);
      expect(allChip.selectedColor!.a, greaterThan(0));
      expect(find.text('Все'), findsOneWidget);
      expect(theme.colorScheme.primary, isNot(equals(Colors.transparent)));
    });

    testWidgets('all six scenario chips appear with matching streams', (
      tester,
    ) async {
      final streams = <StreamOption>[
        _option(
          sourceId: 'k:4k',
          provider: 'kodik',
          title: 'Фильм 4K',
          quality: '4K_HDR',
          voiceStudio: 'Дубляж',
        ),
        _option(
          sourceId: 'yts:1',
          provider: 'yts',
          sourceType: 'torrent',
          title: 'Торрент',
          quality: '4K_DV',
          magnet: 'magnet:?xt=urn:btih:${'a' * 40}',
          seeders: 20,
        ),
        _option(sourceId: 'k:1080', title: 'Фильм 1080p', quality: '1080p'),
      ];
      await _pumpSection(tester, streams: streams);
      for (final id in <String>['all', 'uhd', '1080p', 'hdr', 'seeded', 'ru']) {
        expect(_key('stream-filter-$id'), findsOneWidget, reason: id);
      }
      // Legacy source-type chips stay off when the section owns its state.
      expect(_key('stream-filter-torrent'), findsNothing);
      expect(_key('stream-filter-online'), findsNothing);
    });
  });

  group('stream filter predicates', () {
    List<StreamOption> richStreams() => <StreamOption>[
      _option(
        sourceId: 'kodik:1080',
        provider: 'kodik',
        title: 'Фильм',
        quality: '1080p',
        voiceStudio: 'Дубляж',
      ),
      _option(
        sourceId: 'kodik:720',
        provider: 'kodik',
        title: 'Фильм',
        quality: '720p',
        voiceStudio: 'Дубляж',
      ),
      _option(
        sourceId: 'yts:4k-hdr',
        provider: 'yts',
        sourceType: 'torrent',
        title: 'Торрент',
        quality: '4K_HDR',
        magnet: 'magnet:?xt=urn:btih:${'a' * 40}',
        seeders: 42,
      ),
      _option(
        sourceId: 'yts:1080',
        provider: 'yts',
        sourceType: 'torrent',
        title: 'Торрент',
        quality: '1080p',
        magnet: 'magnet:?xt=urn:btih:${'b' * 40}',
        seeders: 3,
      ),
      _option(
        sourceId: 'ivi:1080',
        provider: 'ivi',
        sourceType: 'mp4',
        title: 'Онлайн',
        quality: '1080p',
      ),
      _option(
        sourceId: 'kodik:4k-dv',
        provider: 'kodik',
        title: 'Фильм 2',
        quality: '4K_DV',
      ),
    ];

    testWidgets('4K, 1080p, HDR/DV, seeded and RU filters narrow the groups', (
      tester,
    ) async {
      await _pumpSection(tester, streams: richStreams());

      expect(find.text('Потоков: 6'), findsOneWidget);
      expect(_key('stream-group-0'), findsOneWidget);
      expect(_key('stream-group-3'), findsOneWidget);
      expect(_key('stream-group-4'), findsNothing);
      expect(_key('stream-play-0'), findsOneWidget);
      expect(_key('stream-play-2'), findsOneWidget);
      expect(_key('stream-play-4'), findsOneWidget);
      expect(_key('stream-play-5'), findsOneWidget);

      // «4K»: 4K, 4K_HDR and 4K_DV options (original indices 2 and 5).
      await tester.tap(_key('stream-filter-uhd'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 2'), findsOneWidget);
      expect(
        tester.widget<ChoiceChip>(_key('stream-filter-uhd')).selected,
        isTrue,
      );
      expect(
        tester.widget<ChoiceChip>(_key('stream-filter-all')).selected,
        isFalse,
      );
      expect(_key('stream-group-0'), findsOneWidget);
      expect(_key('stream-group-1'), findsOneWidget);
      expect(_key('stream-group-2'), findsNothing);
      expect(_key('stream-play-2'), findsOneWidget);
      expect(_key('stream-play-5'), findsOneWidget);
      expect(_key('stream-play-0'), findsNothing);

      // «1080p» keeps 1080p options only (original 0, 3, 4).
      await tester.tap(_key('stream-filter-1080p'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 3'), findsOneWidget);
      expect(_key('stream-play-0'), findsOneWidget);
      expect(_key('stream-play-3'), findsOneWidget);
      expect(_key('stream-play-4'), findsOneWidget);
      expect(_key('stream-play-2'), findsNothing);
      // The kodik group lost its 720p variant: no quality chips left.
      expect(_key('stream-quality-0-1080p'), findsNothing);

      // «HDR/DV» matches HDR labels and DV tokens.
      await tester.tap(_key('stream-filter-hdr'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 2'), findsOneWidget);
      expect(_key('stream-play-2'), findsOneWidget);
      expect(_key('stream-play-5'), findsOneWidget);
      expect(_key('stream-play-0'), findsNothing);

      // «С сидами»: online always counts, torrents need >= 5 seeders.
      await tester.tap(_key('stream-filter-seeded'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 5'), findsOneWidget);
      expect(_key('stream-play-3'), findsNothing);
      expect(_key('stream-play-0'), findsOneWidget);
      expect(_key('stream-play-1'), findsNothing);
      expect(_key('stream-play-2'), findsOneWidget);
      // Group 0 keeps its two variants and quality chips with original keys.
      expect(_key('stream-quality-0-1080p'), findsOneWidget);
      expect(_key('stream-quality-0-720p'), findsOneWidget);
      expect(_key('stream-play-0'), findsOneWidget);
      await tester.tap(_key('stream-quality-0-720p'));
      await tester.pumpAndSettle();
      expect(_key('stream-play-1'), findsOneWidget);
      expect(_key('stream-play-0'), findsNothing);

      // «RU озвучка»: voice studio or RU subtitles. The group card survived
      // the previous filter, so its chosen 720p variant stays selected.
      await tester.tap(_key('stream-filter-ru'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 2'), findsOneWidget);
      expect(_key('stream-group-0'), findsOneWidget);
      expect(_key('stream-group-1'), findsNothing);
      expect(_key('stream-play-1'), findsOneWidget);
      expect(_key('stream-play-0'), findsNothing);
      expect(_key('stream-play-5'), findsNothing);

      // «Все» restores the full list.
      await tester.tap(_key('stream-filter-all'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 6'), findsOneWidget);
      expect(_key('stream-group-3'), findsOneWidget);
    });

    testWidgets('empty filtered result shows the local empty state and reset', (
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
      // External `ru` filter with no RU streams -> empty state.
      await _pumpSection(tester, streams: streams, filter: 'ru');
      expect(_key('detail-streams-filter-empty'), findsOneWidget);
      expect(find.text('Нет потоков под фильтр'), findsOneWidget);
      expect(
        find.text('Выберите другой фильтр или сбросьте его на «Все».'),
        findsOneWidget,
      );
      expect(_key('stream-group-0'), findsNothing);
      expect(find.text('Потоков: 0'), findsOneWidget);

      await tester.tap(_key('stream-filter-reset'));
      await tester.pumpAndSettle();
      expect(_key('detail-streams-filter-empty'), findsNothing);
      expect(_key('stream-group-0'), findsOneWidget);
      expect(find.text('Потоков: 2'), findsOneWidget);
    });

    testWidgets('selection resets to «Все» when the stream list changes', (
      tester,
    ) async {
      _setView(tester);
      var streams = richStreams();
      late StateSetter setHostState;
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: SingleChildScrollView(
              padding: const EdgeInsets.all(16),
              child: StatefulBuilder(
                builder: (context, setState) {
                  setHostState = setState;
                  return MediaDetailStreamsSection(
                    streams: streams,
                    resolving: false,
                    error: null,
                    onRetry: () {},
                    onPlay: (_) {},
                    onDownload: (_) {},
                    onCopy: (_) {},
                    downloadsAvailable: false,
                  );
                },
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(_key('stream-filter-uhd'));
      await tester.pumpAndSettle();
      expect(find.text('Потоков: 2'), findsOneWidget);

      setHostState(() {
        streams = <StreamOption>[
          _option(
            sourceId: 'new:720',
            provider: 'ivi',
            title: 'Новый поток',
            quality: '720p',
          ),
          _option(
            sourceId: 'new:1080',
            provider: 'ivi',
            title: 'Новый поток 1080',
            quality: '1080p',
          ),
        ];
      });
      await tester.pumpAndSettle();

      expect(find.text('Потоков: 2'), findsOneWidget);
      expect(_key('stream-filter-all'), findsOneWidget);
      expect(
        tester.widget<ChoiceChip>(_key('stream-filter-all')).selected,
        isTrue,
      );
      expect(_key('stream-filter-uhd'), findsNothing);
      expect(_key('stream-play-0'), findsOneWidget);
      expect(find.text('Новый поток'), findsOneWidget);
    });

    testWidgets(
      'legacy controlled filter callbacks keep torrent/online chips',
      (tester) async {
        final calls = <String>[];
        final streams = <StreamOption>[
          _option(sourceId: 'k:1080', provider: 'kodik', title: 'Онлайн'),
          _option(
            sourceId: 'yts:1',
            provider: 'yts',
            sourceType: 'torrent',
            title: 'Торрент',
            magnet: 'magnet:?xt=urn:btih:${'a' * 40}',
            seeders: 42,
          ),
        ];
        await _pumpSection(
          tester,
          streams: streams,
          legacy: true,
          onFilterChanged: calls.add,
        );
        expect(_key('stream-filter-torrent'), findsOneWidget);
        expect(_key('stream-filter-online'), findsOneWidget);

        await tester.tap(_key('stream-filter-torrent'));
        await tester.pumpAndSettle();
        expect(calls, <String>['torrent']);
        expect(_key('stream-play-1'), findsOneWidget);
        expect(_key('stream-play-0'), findsNothing);
        expect(find.text('Потоков: 1'), findsOneWidget);

        await tester.tap(_key('stream-filter-online'));
        await tester.pumpAndSettle();
        expect(calls, <String>['torrent', 'online']);
        expect(_key('stream-play-0'), findsOneWidget);
        expect(_key('stream-play-1'), findsNothing);
      },
    );
  });

  group('stream filter D-Pad navigation', () {
    testWidgets('left/right moves focus between chips and OK selects', (
      tester,
    ) async {
      final streams = <StreamOption>[
        _option(
          sourceId: 'kodik:4k',
          provider: 'kodik',
          title: 'Фильм 4K',
          quality: '4K_HDR',
          voiceStudio: 'Дубляж',
        ),
        _option(
          sourceId: 'kodik:1080',
          provider: 'kodik',
          title: 'Фильм 1080p',
          quality: '1080p',
        ),
        _option(
          sourceId: 'yts:1',
          provider: 'yts',
          sourceType: 'torrent',
          title: 'Торрент',
          quality: '4K',
          magnet: 'magnet:?xt=urn:btih:${'a' * 40}',
          seeders: 9,
        ),
      ];
      await _pumpSection(tester, streams: streams);

      final ids = <String>['all', 'uhd', '1080p', 'hdr', 'seeded', 'ru'];
      // The row is horizontal: chips go left to right.
      for (var i = 1; i < ids.length; i++) {
        expect(
          tester.getTopLeft(_key('stream-filter-${ids[i]}')).dx,
          greaterThan(
            tester.getTopLeft(_key('stream-filter-${ids[i - 1]}')).dx,
          ),
        );
      }

      FocusNode node(String id) =>
          tester.widget<ChoiceChip>(_key('stream-filter-$id')).focusNode!;
      node('all').requestFocus();
      await tester.pump();
      expect(node('all').hasFocus, isTrue);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      expect(node('uhd').hasFocus, isTrue);
      expect(node('all').hasFocus, isFalse);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      expect(node('1080p').hasFocus, isTrue);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pump();
      expect(node('uhd').hasFocus, isTrue);

      // OK/Enter activates the focused chip.
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(
        tester.widget<ChoiceChip>(_key('stream-filter-uhd')).selected,
        isTrue,
      );
      expect(find.text('Потоков: 2'), findsOneWidget);
      expect(node('uhd').hasFocus, isTrue);
    });
  });
}
