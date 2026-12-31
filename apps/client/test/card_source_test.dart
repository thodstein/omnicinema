import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/features/catalog/card_source.dart';
import 'package:omnicinema/ui/catalog_browse_screen.dart';
import 'package:omnicinema/ui/media_widgets.dart';
import 'package:omnicinema/ui/theme.dart';

void main() {
  test('CardSource maps id prefixes to Russian labels', () {
    expect(CardSource.forId('vkvideo:1')?.label, 'VK Видео');
    expect(CardSource.forId('okru:2')?.label, 'OK.ru');
    expect(CardSource.forId('peertube:3')?.label, 'PeerTube');
    expect(CardSource.forId('rutube:4')?.label, 'RuTube');
    expect(CardSource.forId('youtube:abc')?.label, 'YouTube');
    expect(CardSource.forId('ivi:5')?.label, 'IVI');
    expect(CardSource.forId('omdb:tt1')?.label, 'OMDb');
    expect(CardSource.forId('poiskkino:6')?.label, 'PoiskKino');
    expect(CardSource.forId('dailymotion:x7')?.label, 'Dailymotion');

    // Unknown aggregator prefixes and malformed ids have no source.
    expect(CardSource.forId('yts:1'), isNull);
    expect(CardSource.forId('tmdb:42'), isNull);
    expect(CardSource.forId('kodik:1'), isNull);
    expect(CardSource.forId('youtube'), isNull);
    expect(CardSource.forId(':youtube'), isNull);
    expect(CardSource.forId(''), isNull);

    // Case-insensitive prefix and extra colons in the id.
    expect(CardSource.forId('YouTube:abc:def')?.id, 'youtube');
    expect(CardSource.forId(' VKVIDEO:1 ')?.id, 'vkvideo');

    expect(
      CardSource.forCard(
        const MediaCard(
          id: 'youtube:1',
          mediaType: 'clip',
          category: 'clips',
          title: 'Клип',
        ),
      ),
      CardSource.youTube,
    );
    expect(CardSource.all.map((s) => s.id).toSet(), {
      'vkvideo',
      'okru',
      'peertube',
      'rutube',
      'youtube',
      'ivi',
      'omdb',
      'poiskkino',
      'dailymotion',
    });
  });

  testWidgets('CardSource color comes from the active theme scheme', (
    tester,
  ) async {
    Color? youtubeColor;
    Color? vkColor;
    Color? primary;
    Color? secondary;
    Color? tertiary;
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: Builder(
          builder: (context) {
            final scheme = Theme.of(context).colorScheme;
            primary = scheme.primary;
            secondary = scheme.secondary;
            tertiary = scheme.tertiary;
            youtubeColor = CardSource.youTube.color(context);
            vkColor = CardSource.vkVideo.color(context);
            return const SizedBox.shrink();
          },
        ),
      ),
    );
    expect(primary, isNotNull);
    expect(tertiary, isNotNull);
    expect(youtubeColor, tertiary);
    expect(vkColor, secondary);
  });

  testWidgets('MediaPosterCard shows source badge only for known sources', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(900, 700);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: OmniTheme.dark(),
        home: const Scaffold(
          body: Row(
            children: [
              MediaPosterCard(
                card: MediaCard(
                  id: 'youtube:abc',
                  mediaType: 'clip',
                  category: 'clips',
                  title: 'Клип',
                ),
                width: 140,
                artworkHeight: 203,
              ),
              MediaPosterCard(
                card: MediaCard(
                  id: 'yts:1',
                  mediaType: 'movie',
                  category: 'movies',
                  title: 'Фильм',
                ),
                width: 140,
                artworkHeight: 203,
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.byType(CardSourceBadge), findsOneWidget);
    expect(find.text('YouTube'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('media-card-source-youtube:abc')),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('media-card-source-yts:1')), findsNothing);
  });

  testWidgets('CatalogBrowseScreen filters by source, search and resets', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(1280, 900);
    addTearDown(tester.view.reset);
    const items = <MediaCard>[
      MediaCard(
        id: 'youtube:yt1',
        mediaType: 'clip',
        category: 'clips',
        title: 'Клип YouTube',
        genres: ['Музыка'],
      ),
      MediaCard(
        id: 'rutube:rt1',
        mediaType: 'clip',
        category: 'clips',
        title: 'Клип RuTube',
        genres: ['Музыка'],
      ),
      MediaCard(
        id: 'yts:1',
        mediaType: 'movie',
        category: 'movies',
        title: 'Фильм YTS',
        genres: ['Драма'],
      ),
    ];
    Widget buildScreen(String title, List<MediaCard> cards) => MaterialApp(
      theme: OmniTheme.dark(),
      home: CatalogBrowseScreen(
        key: const ValueKey('browse-screen'),
        title: title,
        items: cards,
        onOpenCard: (_) {},
      ),
    );

    await tester.pumpWidget(buildScreen('Клипы', items));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 3 из 3'), findsOneWidget);
    expect(find.byKey(const ValueKey('browse-source-all')), findsOneWidget);
    expect(find.byKey(const ValueKey('browse-source-youtube')), findsOneWidget);
    expect(find.byKey(const ValueKey('browse-source-rutube')), findsOneWidget);
    // Unknown/aggregator prefixes produce no chip.
    expect(find.byKey(const ValueKey('browse-source-yts')), findsNothing);
    expect(find.byKey(const ValueKey('browse-source-vkvideo')), findsNothing);
    // Badges are drawn on the grid cards.
    expect(find.byType(CardSourceBadge), findsNWidgets(2));

    await tester.tap(find.byKey(const ValueKey('browse-source-youtube')));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 1 из 3'), findsOneWidget);
    expect(find.text('Клип YouTube'), findsOneWidget);
    expect(find.text('Клип RuTube'), findsNothing);
    expect(find.text('Фильм YTS'), findsNothing);
    expect(
      find.byKey(const ValueKey('catalog-active-source-chip')),
      findsOneWidget,
    );
    expect(find.text('Источник: YouTube'), findsOneWidget);

    // Search applies within the selected source filter.
    await tester.enterText(find.byType(TextField), 'rutube');
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 0 из 3'), findsOneWidget);
    expect(
      find.text('Ничего не найдено по выбранным фильтрам'),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const ValueKey('catalog-reset-filters')));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 3 из 3'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('catalog-active-source-chip')),
      findsNothing,
    );
    expect(
      tester
          .widget<ChoiceChip>(find.byKey(const ValueKey('browse-source-all')))
          .selected,
      isTrue,
    );

    // Selecting a source then switching the shelf/category resets the filter.
    await tester.tap(find.byKey(const ValueKey('browse-source-rutube')));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 1 из 3'), findsOneWidget);
    await tester.pumpWidget(buildScreen('Фильмы', items));
    await tester.pumpAndSettle();
    expect(find.text('Найдено: 3 из 3'), findsOneWidget);
    expect(
      tester
          .widget<ChoiceChip>(find.byKey(const ValueKey('browse-source-all')))
          .selected,
      isTrue,
    );
  });
}
