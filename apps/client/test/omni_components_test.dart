import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/ui/ambient_background.dart';
import 'package:omnicinema/ui/design_tokens.dart';
import 'package:omnicinema/ui/omni_components.dart';
import 'package:omnicinema/ui/theme.dart';

const List<MediaCard> _slides = <MediaCard>[
  MediaCard(
    id: 'tmdb:1',
    mediaType: 'movie',
    category: 'movies',
    title: 'Первый слайд',
    year: 2024,
    rating: 8.6,
    ageRating: '16+',
    genres: <String>['Фантастика', 'Боевик'],
    overview:
        'Краткое описание первого слайда для проверки двухстрочной вёрстки '
        'и читаемости текста на тёмном скриме.',
  ),
  MediaCard(
    id: 'tmdb:2',
    mediaType: 'series',
    category: 'series',
    title: 'Второй слайд',
    year: 2023,
    rating: 7.4,
    ageRating: '12+',
    genres: <String>['Драма'],
    overview: 'Описание второго слайда.',
  ),
  MediaCard(
    id: 'tmdb:3',
    mediaType: 'movie',
    category: 'movies',
    title: 'Третий слайд',
    year: 2022,
    rating: 9.1,
    ageRating: '18+',
    genres: <String>['Триллер'],
    overview: 'Описание третьего слайда.',
  ),
];

void _setSize(WidgetTester tester, Size size) {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = size;
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
}

Future<void> _pumpHome(
  WidgetTester tester,
  Widget home, {
  ThemeData? theme,
  Size size = const Size(1280, 800),
}) async {
  _setSize(tester, size);
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? OmniTheme.dark(),
      home: Scaffold(body: home),
    ),
  );
}

Widget _heroHost({
  required List<MediaCard> slides,
  required List<MediaCard> played,
  required List<MediaCard> detailed,
  List<MediaCard>? bookmarked,
  bool Function(MediaCard)? isBookmarked,
  Duration autoAdvance = OmniMotion.heroSlide,
  bool autoAdvanceEnabled = true,
  List<int>? changes,
}) {
  var index = 0;
  return StatefulBuilder(
    builder: (context, setState) {
      return SpotlightHero(
        slides: slides,
        index: index,
        onIndexChanged: (next) {
          changes?.add(next);
          setState(() => index = next);
        },
        onPlay: (card) async => played.add(card),
        onDetails: (card) async => detailed.add(card),
        onBookmark: bookmarked == null
            ? null
            : (card) async => bookmarked.add(card),
        isBookmarked: isBookmarked,
        autoAdvance: autoAdvance,
        autoAdvanceEnabled: autoAdvanceEnabled,
      );
    },
  );
}

void main() {
  group('SpotlightHero', () {
    testWidgets('renders slide content, meta, counter and fires callbacks', (
      tester,
    ) async {
      final semantics = tester.ensureSemantics();
      final played = <MediaCard>[];
      final detailed = <MediaCard>[];
      final bookmarked = <MediaCard>[];
      final changes = <int>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          bookmarked: bookmarked,
          isBookmarked: (card) => card.id == 'tmdb:1',
          autoAdvanceEnabled: false,
          changes: changes,
        ),
      );
      await tester.pump();

      // Desktop width renders the 380 dp hero.
      expect(tester.getSize(find.byType(SpotlightHero)).height, 380);
      final playNode = tester.getSemantics(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
      );
      expect(playNode.label, contains('Смотреть'));
      expect(playNode.flagsCollection.isButton, isTrue);
      final detailsNode = tester.getSemantics(
        find.byKey(const ValueKey<String>('spotlight-details-tmdb:1')),
      );
      expect(detailsNode.label, contains('Подробнее'));
      expect(detailsNode.flagsCollection.isButton, isTrue);
      expect(find.text('Первый слайд'), findsOneWidget);
      expect(find.text('ПРЕМЬЕРА'), findsOneWidget);
      expect(find.text('2024'), findsOneWidget);
      expect(find.text('16+'), findsOneWidget);
      expect(find.text('8.6'), findsOneWidget);
      expect(find.text('Фантастика, Боевик'), findsOneWidget);
      expect(
        find.textContaining('Краткое описание первого слайда'),
        findsOneWidget,
      );
      expect(find.text('1 / 3'), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-details-tmdb:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-bookmark-button')),
        findsOneWidget,
      );
      // Bookmarked state renders the filled icon and the removal tooltip.
      expect(find.byIcon(Icons.bookmark_rounded), findsOneWidget);
      expect(find.byTooltip('Убрать из избранного'), findsOneWidget);
      // Desktop width shows both edge chevrons.
      expect(
        find.byKey(const ValueKey<String>('spotlight-prev')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-next')),
        findsOneWidget,
      );

      await tester.tap(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
      );
      await tester.pump();
      expect(played, <MediaCard>[_slides[0]]);

      await tester.tap(
        find.byKey(const ValueKey<String>('spotlight-details-tmdb:1')),
      );
      await tester.pump();
      expect(detailed, <MediaCard>[_slides[0]]);

      await tester.tap(
        find.byKey(const ValueKey<String>('spotlight-bookmark-button')),
      );
      await tester.pump();
      expect(bookmarked, <MediaCard>[_slides[0]]);

      // Chevrons switch slides and wrap around.
      await tester.tap(find.byKey(const ValueKey<String>('spotlight-next')));
      await tester.pumpAndSettle();
      expect(changes, <int>[1]);
      expect(find.text('Второй слайд'), findsOneWidget);
      expect(find.text('2 / 3'), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey<String>('spotlight-prev')));
      await tester.pumpAndSettle();
      expect(changes, <int>[1, 0]);
      expect(find.text('Первый слайд'), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey<String>('spotlight-prev')));
      await tester.pumpAndSettle();
      expect(changes, <int>[1, 0, 2]);
      expect(find.text('Третий слайд'), findsOneWidget);
      expect(find.text('3 / 3'), findsOneWidget);
      semantics.dispose();
    });

    testWidgets('fits a 320 px mobile viewport without overflow', (
      tester,
    ) async {
      final played = <MediaCard>[];
      final detailed = <MediaCard>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          autoAdvanceEnabled: false,
        ),
        size: const Size(320, 640),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(find.text('Первый слайд'), findsOneWidget);
      expect(find.text('ПРЕМЬЕРА'), findsOneWidget);
      expect(find.text('8.6'), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-details-tmdb:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-bookmark-button')),
        findsOneWidget,
      );
      // Edge chevrons are desktop-only.
      expect(
        find.byKey(const ValueKey<String>('spotlight-prev')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey<String>('spotlight-next')),
        findsNothing,
      );
      final size = tester.getSize(find.byType(SpotlightHero));
      expect(size.width, 320);
      expect(size.height, greaterThanOrEqualTo(260));
      // Compact buttons still meet the touch target height.
      final playSize = tester.getSize(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
      );
      expect(playSize.height, greaterThanOrEqualTo(44));
    });

    testWidgets('auto-advances on a timer and pauses when disabled', (
      tester,
    ) async {
      final played = <MediaCard>[];
      final detailed = <MediaCard>[];
      final changes = <int>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          autoAdvance: const Duration(seconds: 3),
          changes: changes,
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      expect(changes, isEmpty);
      await tester.pump(const Duration(seconds: 2));
      expect(changes, isEmpty);
      await tester.pump(const Duration(seconds: 1, milliseconds: 50));
      expect(changes, <int>[1]);
      await tester.pump(const Duration(seconds: 3, milliseconds: 50));
      expect(changes, <int>[1, 2]);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();

      // Disabled auto-advance never fires.
      final pausedChanges = <int>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          autoAdvance: const Duration(seconds: 2),
          autoAdvanceEnabled: false,
          changes: pausedChanges,
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 10));
      expect(pausedChanges, isEmpty);
    });

    testWidgets('manual page change resets the auto-advance timer', (
      tester,
    ) async {
      final played = <MediaCard>[];
      final detailed = <MediaCard>[];
      final changes = <int>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          autoAdvance: const Duration(seconds: 4),
          changes: changes,
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));
      expect(changes, isEmpty);
      // Manual navigation via the D-Pad/bound widget callback path resets
      // the dwell timer: no auto-advance at t=3s.
      await tester.tap(
        find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
      );
      await tester.pump();
      expect(played, <MediaCard>[_slides[0]]);
      final hero = tester.widget<SpotlightHero>(find.byType(SpotlightHero));
      hero.onIndexChanged(1);
      await tester.pump();
      expect(changes, <int>[1]);
      await tester.pump(const Duration(seconds: 3));
      expect(changes, <int>[1]);
      await tester.pump(const Duration(seconds: 1, milliseconds: 200));
      expect(changes, <int>[1, 2]);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });

    testWidgets('arrow keys switch slides when focus is inside the hero', (
      tester,
    ) async {
      final played = <MediaCard>[];
      final detailed = <MediaCard>[];
      final changes = <int>[];
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: played,
          detailed: detailed,
          autoAdvanceEnabled: false,
          changes: changes,
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump();
      expect(FocusManager.instance.primaryFocus, isNotNull);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pumpAndSettle();
      expect(changes, <int>[1]);
      expect(find.text('Второй слайд'), findsOneWidget);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pumpAndSettle();
      expect(changes, <int>[1, 0]);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pumpAndSettle();
      expect(changes, <int>[1, 0, 2]);
      expect(find.text('Третий слайд'), findsOneWidget);
    });

    testWidgets(
      'handles broken image URLs with poster and gradient fallbacks',
      (tester) async {
        const broken = <MediaCard>[
          MediaCard(
            id: 'broken:1',
            mediaType: 'movie',
            category: 'movies',
            title: 'Битый бэкдроп',
            year: 2024,
            backdropUrl: 'https://invalid.example/backdrop.jpg',
            posterUrl: 'https://invalid.example/poster.jpg',
          ),
          MediaCard(
            id: 'broken:2',
            mediaType: 'movie',
            category: 'movies',
            title: 'Битый постер',
            year: 2023,
            posterUrl: 'https://invalid.example/poster.jpg',
          ),
          MediaCard(
            id: 'broken:3',
            mediaType: 'movie',
            category: 'movies',
            title: 'Без картинок',
            year: 2022,
          ),
        ];
        final played = <MediaCard>[];
        final detailed = <MediaCard>[];
        for (final (themeName, theme) in <(String, ThemeData)>[
          ('dark', OmniTheme.dark()),
          ('light', OmniTheme.light()),
        ]) {
          for (var i = 0; i < broken.length; i++) {
            await _pumpHome(
              tester,
              SpotlightHero(
                slides: <MediaCard>[broken[i]],
                index: 0,
                onIndexChanged: (_) {},
                onPlay: (card) async => played.add(card),
                onDetails: (card) async => detailed.add(card),
                autoAdvanceEnabled: false,
              ),
              theme: theme,
              size: const Size(800, 600),
            );
            await tester.pumpAndSettle();
            expect(
              tester.takeException(),
              isNull,
              reason: '$themeName/${broken[i].id}',
            );
            expect(find.text(broken[i].title), findsOneWidget);
          }
        }
      },
    );

    testWidgets('uses the tall TV height on wide screens', (tester) async {
      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: <MediaCard>[],
          detailed: <MediaCard>[],
          autoAdvanceEnabled: false,
        ),
        size: const Size(1600, 900),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(tester.getSize(find.byType(SpotlightHero)).height, 460);
    });

    testWidgets('empty slide list collapses and bookmark is optional', (
      tester,
    ) async {
      await _pumpHome(
        tester,
        SpotlightHero(
          slides: const <MediaCard>[],
          index: 0,
          onIndexChanged: (_) {},
          onPlay: (_) async {},
          onDetails: (_) async {},
          autoAdvanceEnabled: false,
        ),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(find.text('Первый слайд'), findsNothing);

      await _pumpHome(
        tester,
        _heroHost(
          slides: _slides,
          played: <MediaCard>[],
          detailed: <MediaCard>[],
          autoAdvanceEnabled: false,
        ),
      );
      await tester.pump();
      final bookmark = tester.widget<IconButton>(
        find.byKey(const ValueKey<String>('spotlight-bookmark-button')),
      );
      expect(bookmark.onPressed, isNull);
      expect(find.byIcon(Icons.bookmark_border_rounded), findsOneWidget);
      expect(find.byTooltip('В избранное'), findsOneWidget);
    });
  });

  group('ContinueWatchingCard', () {
    testWidgets('renders progress, captions, semantics and handles taps', (
      tester,
    ) async {
      final semantics = tester.ensureSemantics();
      var taps = 0;
      var removes = 0;
      await _pumpHome(
        tester,
        Center(
          child: ContinueWatchingCard(
            title: 'Название',
            subtitle: 'Осталось 34 мин',
            episodeLabel: 'Сезон 1 • Серия 2',
            progress: 0.4,
            onTap: () => taps++,
            onRemove: () => removes++,
            removeKey: const ValueKey<String>('continue-remove-1'),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('Название'), findsOneWidget);
      expect(find.text('Осталось 34 мин'), findsOneWidget);
      expect(find.text('Сезон 1 • Серия 2'), findsOneWidget);
      expect(find.byIcon(Icons.play_arrow_rounded), findsOneWidget);
      final progress = tester.widget<LinearProgressIndicator>(
        find.byType(LinearProgressIndicator),
      );
      expect(progress.value, closeTo(0.4, 0.0001));
      expect(
        find.bySemanticsLabel('Название, Осталось 34 мин'),
        findsOneWidget,
      );
      final size = tester.getSize(find.byType(ContinueWatchingCard));
      expect(size.width, 300);
      expect(size.height, closeTo(300 / OmniSizes.landscapeAspect, 0.01));

      await tester.tap(find.text('Название'));
      await tester.pump();
      expect(taps, 1);

      expect(find.byTooltip('Убрать из истории'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey<String>('continue-remove-1')));
      await tester.pump();
      expect(removes, 1);
      expect(taps, 1, reason: 'remove must not trigger the card tap');
      semantics.dispose();
    });

    testWidgets('falls back from broken backdrop to poster and gradient', (
      tester,
    ) async {
      var taps = 0;
      await _pumpHome(
        tester,
        Center(
          child: ContinueWatchingCard(
            title: 'Битые картинки',
            backdropUrl: 'https://invalid.example/backdrop.jpg',
            posterUrl: 'https://invalid.example/poster.jpg',
            onTap: () => taps++,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.text('Битые картинки'), findsOneWidget);
      expect(find.byType(Image), findsWidgets);
      // No remove button unless onRemove is provided.
      expect(find.byTooltip('Убрать из истории'), findsNothing);

      await _pumpHome(
        tester,
        const Center(
          child: ContinueWatchingCard(title: 'Только градиент', width: 240),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.byType(Image), findsNothing);
      expect(find.text('Только градиент'), findsOneWidget);
      final size = tester.getSize(find.byType(ContinueWatchingCard));
      expect(size.width, 240);
      expect(size.height, closeTo(240 / OmniSizes.landscapeAspect, 0.01));
    });

    testWidgets('large TV cards render in the light theme without overflow', (
      tester,
    ) async {
      await _pumpHome(
        tester,
        Center(
          child: ContinueWatchingCard(
            title: 'Очень длинное название фильма для телевизора',
            subtitle: 'Осталось 12 мин',
            episodeLabel: 'Фильм',
            progress: 0.75,
            width: 320,
            largeCards: true,
            onTap: () {},
            onRemove: () {},
          ),
        ),
        theme: OmniTheme.light(),
        size: const Size(320, 640),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(find.text('Осталось 12 мин'), findsOneWidget);
    });
  });

  group('OmniEmptyState, banners, buttons and eyebrow', () {
    testWidgets('OmniEmptyState renders icon, copy and action', (tester) async {
      var actions = 0;
      await _pumpHome(
        tester,
        Center(
          child: OmniEmptyState(
            icon: Icons.search_off_rounded,
            title: 'Ничего не найдено',
            subtitle: 'Попробуйте изменить запрос',
            actionLabel: 'Сбросить',
            onAction: () => actions++,
          ),
        ),
        size: const Size(400, 600),
      );
      await tester.pump();
      expect(find.byIcon(Icons.search_off_rounded), findsOneWidget);
      expect(find.text('Ничего не найдено'), findsOneWidget);
      expect(find.text('Попробуйте изменить запрос'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, 'Сбросить'));
      await tester.pump();
      expect(actions, 1);

      await _pumpHome(
        tester,
        const Center(child: OmniEmptyState(title: 'Пусто')),
        size: const Size(400, 600),
      );
      await tester.pump();
      expect(find.text('Пусто'), findsOneWidget);
      expect(find.byType(FilledButton), findsNothing);
    });

    testWidgets('OmniErrorBanner and OmniBanner show actions and dismiss', (
      tester,
    ) async {
      var retries = 0;
      var dismissals = 0;
      await _pumpHome(
        tester,
        Column(
          children: <Widget>[
            OmniErrorBanner(
              title: 'Ошибка сети',
              message: 'Не удалось загрузить каталог',
              onRetry: () => retries++,
              onDismiss: () => dismissals++,
            ),
          ],
        ),
        size: const Size(500, 600),
      );
      await tester.pump();
      expect(find.text('Ошибка сети'), findsOneWidget);
      expect(find.text('Не удалось загрузить каталог'), findsOneWidget);
      expect(find.byIcon(Icons.error_outline_rounded), findsOneWidget);
      await tester.tap(find.widgetWithText(TextButton, 'Повторить'));
      await tester.pump();
      expect(retries, 1);
      await tester.tap(find.byTooltip('Скрыть'));
      await tester.pump();
      expect(dismissals, 1);

      var infoActions = 0;
      await _pumpHome(
        tester,
        OmniBanner(
          title: 'Обновление',
          message: 'Доступна новая версия',
          actionLabel: 'Открыть',
          onAction: () => infoActions++,
        ),
        size: const Size(500, 600),
      );
      await tester.pump();
      expect(find.text('Обновление'), findsOneWidget);
      expect(find.byIcon(Icons.info_outline_rounded), findsOneWidget);
      await tester.tap(find.widgetWithText(TextButton, 'Открыть'));
      await tester.pump();
      expect(infoActions, 1);

      await _pumpHome(
        tester,
        const OmniErrorBanner(message: 'Без действия'),
        size: const Size(500, 600),
      );
      await tester.pump();
      expect(find.text('Без действия'), findsOneWidget);
      expect(find.byType(TextButton), findsNothing);
    });

    testWidgets('OmniEyebrow, OmniPillButton and OmniGlassButton', (
      tester,
    ) async {
      var pillTaps = 0;
      var glassTaps = 0;
      await _pumpHome(
        tester,
        Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: <Widget>[
            const OmniEyebrow(text: 'Премьера'),
            const SizedBox(height: 8),
            const OmniEyebrow(text: 'Тренды', icon: Icons.trending_up_rounded),
            const SizedBox(height: 16),
            OmniPillButton(
              label: 'Смотреть',
              icon: Icons.play_arrow_rounded,
              onPressed: () => pillTaps++,
            ),
            const SizedBox(height: 12),
            OmniGlassButton(
              label: 'Подробнее',
              onDark: true,
              onPressed: () => glassTaps++,
            ),
          ],
        ),
        size: const Size(400, 600),
      );
      await tester.pump();
      expect(find.text('ПРЕМЬЕРА'), findsOneWidget);
      expect(find.text('ТРЕНДЫ'), findsOneWidget);
      expect(find.byIcon(Icons.trending_up_rounded), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, 'Смотреть'));
      await tester.pump();
      expect(pillTaps, 1);
      await tester.tap(find.widgetWithText(OutlinedButton, 'Подробнее'));
      await tester.pump();
      expect(glassTaps, 1);
    });
  });

  group('Aurora backdrop and glass panel', () {
    testWidgets('ambient background and glass panel render all accents', (
      tester,
    ) async {
      for (final accent in OmniAccentPalette.values) {
        for (final theme in <ThemeData>[
          OmniTheme.dark(accent: accent),
          OmniTheme.light(accent: accent),
        ]) {
          await _pumpHome(
            tester,
            OmniAmbientBackground(
              child: OmniGlassPanel(
                radius: OmniRadii.panel,
                child: Text('Стекло ${accent.name}'),
              ),
            ),
            theme: theme,
            size: const Size(500, 400),
          );
          await tester.pump();
          expect(tester.takeException(), isNull, reason: accent.name);
          expect(find.byType(OmniGlassPanel), findsOneWidget);
          expect(find.text('Стекло ${accent.name}'), findsOneWidget);
        }
      }
      // glowStrength 0 still renders the base gradient and children.
      await _pumpHome(
        tester,
        const OmniAmbientBackground(
          glowStrength: 0,
          child: OmniGlassPanel(
            borderColor: Color(0x33FFFFFF),
            child: Text('Без свечения'),
          ),
        ),
        size: const Size(500, 400),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(find.text('Без свечения'), findsOneWidget);
    });
  });
}
