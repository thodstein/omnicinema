import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/core/image_cache_policy.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/ui/ambient_background.dart';
import 'package:omnicinema/ui/design_tokens.dart';
import 'package:omnicinema/ui/detail/detail_backdrop.dart';
import 'package:omnicinema/ui/media_widgets.dart';
import 'package:omnicinema/ui/omni_components.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Card whose artworks fail to load in the test HTTP client: the error
/// builders exercise the poster/gradient fallbacks while the decode sizes
/// stay observable on the [Image] widgets.
const MediaCard _remoteCard = MediaCard(
  id: 'tmdb:101',
  mediaType: 'movie',
  category: 'movies',
  title: 'Удалённый тайтл',
  year: 2025,
  rating: 8.4,
  ageRating: '16+',
  genres: <String>['Фантастика'],
  overview: 'Тайтл с постерами для проверки декодирования на ТВ.',
  posterUrl: 'https://invalid.example/poster.jpg',
  backdropUrl: 'https://invalid.example/backdrop.jpg',
);

const MediaCard _posterOnlySlide = MediaCard(
  id: 'tmdb:3',
  mediaType: 'movie',
  category: 'movies',
  title: 'Только постер',
  year: 2022,
  rating: 7.8,
  ageRating: '12+',
  posterUrl: 'https://invalid.example/poster-only.jpg',
);

const MediaCard _firstSlide = MediaCard(
  id: 'tmdb:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Первый слайд',
  year: 2024,
  rating: 8.6,
  ageRating: '16+',
  genres: <String>['Фантастика', 'Боевик'],
  overview: 'Описание первого слайда.',
  posterUrl: 'https://invalid.example/poster-1.jpg',
  backdropUrl: 'https://invalid.example/backdrop-1.jpg',
);

const MediaCard _secondSlide = MediaCard(
  id: 'tmdb:2',
  mediaType: 'series',
  category: 'series',
  title: 'Второй слайд',
  year: 2023,
  rating: 7.4,
  ageRating: '12+',
  genres: <String>['Драма'],
  overview: 'Описание второго слайда.',
  posterUrl: 'https://invalid.example/poster-2.jpg',
  backdropUrl: 'https://invalid.example/backdrop-2.jpg',
);

const List<MediaCard> _slides = <MediaCard>[_firstSlide, _secondSlide];

void _setView(
  WidgetTester tester, {
  Size size = const Size(1280, 720),
  double dpr = 1.0,
}) {
  tester.view.devicePixelRatio = dpr;
  tester.view.physicalSize = size;
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
}

Future<void> _pump(
  WidgetTester tester,
  Widget home, {
  Size size = const Size(1280, 720),
  double dpr = 1.0,
}) async {
  _setView(tester, size: size, dpr: dpr);
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(body: home),
    ),
  );
}

/// True when the primary focus lives inside the widget found by [finder].
bool _focusInside(WidgetTester tester, Finder finder) {
  final focusContext = FocusManager.instance.primaryFocus?.context;
  if (focusContext == null) return false;
  final target = tester.element(finder);
  if (identical(focusContext, target)) return true;
  var inside = false;
  focusContext.visitAncestorElements((element) {
    if (identical(element, target)) {
      inside = true;
      return false;
    }
    return true;
  });
  return inside;
}

/// Returns the [ResizeImage] provider used to decode [url], if any.
ResizeImage? _resizeFor(WidgetTester tester, String url) {
  for (final image in tester.widgetList<Image>(find.byType(Image))) {
    final provider = image.image;
    if (provider is ResizeImage) {
      final inner = provider.imageProvider;
      if (inner is NetworkImage && inner.url == url) return provider;
    }
  }
  return null;
}

Widget _heroHost({
  required List<int> changes,
  required List<MediaCard> played,
  List<MediaCard>? slides,
  Duration autoAdvance = const Duration(seconds: 1),
  bool autoAdvanceEnabled = true,
  bool autofocusPrimaryAction = false,
  bool? tvOptimized,
}) {
  var index = 0;
  return StatefulBuilder(
    builder: (context, setState) {
      return SpotlightHero(
        slides: slides ?? _slides,
        index: index,
        onIndexChanged: (next) {
          changes.add(next);
          setState(() => index = next);
        },
        onPlay: (card) async => played.add(card),
        onDetails: (card) async {},
        autoAdvance: autoAdvance,
        autoAdvanceEnabled: autoAdvanceEnabled,
        autofocusPrimaryAction: autofocusPrimaryAction,
        tvOptimized: tvOptimized,
      );
    },
  );
}

void main() {
  group('OmniShimmer TV static skeleton', () {
    testWidgets('animated: false paints a static skeleton without tickers', (
      tester,
    ) async {
      await _pump(
        tester,
        const Center(
          child: SizedBox(
            width: 160,
            height: 220,
            child: OmniShimmer(
              animated: false,
              child: ColoredBox(color: Color(0xFF151A2A)),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      // The static skeleton keeps the sheen gradient, but no ticker drives it.
      expect(find.byType(ShaderMask), findsOneWidget);
      expect(tester.binding.transientCallbackCount, 0);
      expect(tester.binding.hasScheduledFrame, isFalse);
      // No pending repeat() animation: pumpAndSettle returns immediately.
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    });

    testWidgets('default OmniShimmer keeps the animated sweep off-TV', (
      tester,
    ) async {
      await _pump(
        tester,
        const Center(
          child: SizedBox(
            width: 160,
            height: 220,
            child: OmniShimmer(child: ColoredBox(color: Color(0xFF151A2A))),
          ),
        ),
      );
      // A repeating controller schedules frames forever — never settle here.
      await tester.pump(const Duration(milliseconds: 120));
      expect(find.byType(ShaderMask), findsOneWidget);
      expect(tester.binding.transientCallbackCount, 1);
      expect(tester.binding.hasScheduledFrame, isTrue);
      // Removing the skeleton disposes its ticker.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      expect(tester.binding.transientCallbackCount, 0);
    });
  });

  group('PosterArtwork decode size', () {
    testWidgets('static shimmer settles and the poster decodes at DPR width', (
      tester,
    ) async {
      await _pump(
        tester,
        const Center(
          child: PosterArtwork(
            card: _remoteCard,
            width: 140,
            height: 203,
            shimmerAnimated: false,
          ),
        ),
        // Logical viewport 360×640 at DPR 2.
        size: const Size(720, 1280),
        dpr: 2.0,
      );
      // While the network poster is in flight the static skeleton is shown
      // without any ticker.
      expect(find.byType(OmniShimmer), findsOneWidget);
      expect(tester.binding.transientCallbackCount, 0);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      // Settled poster disposes the skeleton as before.
      expect(find.byType(OmniShimmer), findsNothing);
      expect(find.byType(Image), findsOneWidget);
      final resized = _resizeFor(tester, _remoteCard.posterUrl);
      expect(resized, isNotNull);
      expect(resized!.width, 280); // 140 dp × DPR 2
      expect(resized.width, lessThanOrEqualTo(1024));
    });

    testWidgets('very large posters clamp the decode to 1024 px', (
      tester,
    ) async {
      await _pump(
        tester,
        const Center(
          child: PosterArtwork(
            card: _remoteCard,
            width: 300,
            height: 435,
            shimmerAnimated: false,
          ),
        ),
        // Logical viewport 320×640 at DPR 4.
        size: const Size(1280, 2560),
        dpr: 4.0,
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      final resized = _resizeFor(tester, _remoteCard.posterUrl);
      expect(resized, isNotNull);
      expect(resized!.width, 1024); // 300 dp × DPR 4 = 1200 → clamped
    });
  });

  group('SpotlightHero TV optimisation', () {
    testWidgets(
      'TV hero freezes Ken Burns, drops blur and never auto-advances',
      (tester) async {
        final changes = <int>[];
        final played = <MediaCard>[];
        await _pump(
          tester,
          _heroHost(
            changes: changes,
            played: played,
            tvOptimized: true,
            autoAdvance: const Duration(milliseconds: 400),
          ),
        );
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull);
        final hero = find.byType(SpotlightHero);
        expect(hero, findsOneWidget);

        // Frozen Ken Burns frame: a plain Transform.scale at 1.07, no 5 s tween.
        expect(
          find.descendant(
            of: hero,
            matching: find.byType(TweenAnimationBuilder<double>),
          ),
          findsNothing,
        );
        final kenBurns = find.byKey(
          const ValueKey<String>('spotlight-ken-burns-tmdb:1'),
        );
        expect(kenBurns, findsOneWidget);
        final transform = tester.widget<Transform>(kenBurns);
        expect(transform.transform.getMaxScaleOnAxis(), closeTo(1.07, 0.001));

        // No blur filter anywhere in the TV hero.
        expect(
          find.descendant(of: hero, matching: find.byType(ImageFiltered)),
          findsNothing,
        );

        // Backdrop and poster decode at their on-screen pixel size (DPR 1):
        // 1280 dp hero width, poster = 380 dp hero height × 0.6.
        final backdrop = _resizeFor(tester, _slides.first.backdropUrl);
        final poster = _resizeFor(tester, _slides.first.posterUrl);
        expect(backdrop, isNotNull);
        expect(poster, isNotNull);
        expect(backdrop!.width, 1280);
        expect(poster!.width, 228);

        // Static tree: nothing ticks and the dwell timer never fires.
        expect(tester.binding.transientCallbackCount, 0);
        await tester.pump(const Duration(seconds: 3));
        expect(changes, isEmpty);
        expect(tester.binding.hasScheduledFrame, isFalse);
      },
    );

    testWidgets('non-TV hero keeps Ken Burns, blur and cache-sized decodes', (
      tester,
    ) async {
      final changes = <int>[];
      await _pump(
        tester,
        _heroHost(
          changes: changes,
          played: <MediaCard>[],
          slides: const <MediaCard>[_posterOnlySlide],
          autoAdvanceEnabled: false,
          tvOptimized: false,
        ),
      );
      await tester.pump();
      final hero = find.byType(SpotlightHero);
      expect(
        find.descendant(
          of: hero,
          matching: find.byType(TweenAnimationBuilder<double>),
        ),
        findsOneWidget,
      );
      // Poster-only slide paints the blurred poster fallback off-TV.
      expect(
        find.descendant(of: hero, matching: find.byType(ImageFiltered)),
        findsOneWidget,
      );
      final resized = _resizeFor(tester, _posterOnlySlide.posterUrl);
      expect(resized, isNotNull);
      expect(resized!.width, 228);
      // Finish the 5 s Ken Burns zoom, then unmount cleanly.
      await tester.pump(const Duration(seconds: 6));
      await tester.pump();
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });

    testWidgets('tvOptimized: false keeps the auto-advance timer', (
      tester,
    ) async {
      final changes = <int>[];
      await _pump(
        tester,
        _heroHost(
          changes: changes,
          played: <MediaCard>[],
          slides: const <MediaCard>[_posterOnlySlide, _secondSlide],
          autoAdvance: const Duration(seconds: 1),
          tvOptimized: false,
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 1, milliseconds: 50));
      expect(changes, <int>[1]);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  });

  group('SpotlightHero TV focus', () {
    testWidgets(
      'autofocusPrimaryAction focuses Смотреть and keeps it on the new slide',
      (tester) async {
        final changes = <int>[];
        final played = <MediaCard>[];
        await _pump(
          tester,
          _heroHost(
            changes: changes,
            played: played,
            tvOptimized: true,
            autoAdvanceEnabled: false,
            autofocusPrimaryAction: true,
          ),
        );
        await tester.pump();
        await tester.pump();

        final firstPlay = find.byKey(
          const ValueKey<String>('spotlight-play-tmdb:1'),
        );
        expect(firstPlay, findsOneWidget);
        expect(
          _focusInside(tester, firstPlay),
          isTrue,
          reason: 'кнопка «Смотреть» получает автофокус при входе на главную',
        );

        // The focused gradient button paints the amber focus ring.
        final ringMaterial = tester.widget<Material>(
          find.descendant(of: firstPlay, matching: find.byType(Material)).first,
        );
        final ringShape = ringMaterial.shape! as OutlinedBorder;
        expect(ringShape.side.color, OmniPalette.dark.focusRing);
        expect(ringShape.side.width, OmniSizes.focusRingWidth);

        // LEFT/RIGHT switch slides and the new "Смотреть" keeps the focus.
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
        await tester.pump();
        await tester.pump();
        expect(changes, <int>[1]);
        expect(find.text('Второй слайд'), findsOneWidget);
        final secondPlay = find.byKey(
          const ValueKey<String>('spotlight-play-tmdb:2'),
        );
        expect(secondPlay, findsOneWidget);
        expect(
          _focusInside(tester, secondPlay),
          isTrue,
          reason: 'фокус остаётся на кнопке «Смотреть» нового слайда',
        );

        // OK/Enter activates the focused primary action.
        await tester.sendKeyEvent(LogicalKeyboardKey.enter);
        await tester.pump();
        expect(played, <MediaCard>[_slides[1]]);

        // Going back keeps the focus on the first slide's "Смотреть".
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
        await tester.pump();
        await tester.pump();
        expect(changes, <int>[1, 0]);
        expect(_focusInside(tester, firstPlay), isTrue);
        await tester.pumpAndSettle();
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      },
    );

    testWidgets(
      'without autofocusPrimaryAction focus falls back to the hero container',
      (tester) async {
        final changes = <int>[];
        await _pump(
          tester,
          _heroHost(
            changes: changes,
            played: <MediaCard>[],
            tvOptimized: true,
            autoAdvanceEnabled: false,
          ),
        );
        await tester.pump();
        // Nothing grabs focus automatically off-TV mode.
        expect(FocusManager.instance.primaryFocus?.context, isNotNull);
        expect(
          _focusInside(
            tester,
            find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
          ),
          isFalse,
        );
        // Tab moves into the first hero action, arrows still switch slides.
        await tester.sendKeyEvent(LogicalKeyboardKey.tab);
        await tester.pump();
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
        await tester.pump();
        await tester.pump();
        expect(changes, <int>[1]);
        // The previous behaviour keeps focus in the hero (its container node
        // or an action), not lost to the scope.
        final focusContext = FocusManager.instance.primaryFocus?.context;
        expect(focusContext, isNotNull);
        await tester.pumpAndSettle();
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      },
    );

    testWidgets('DOWN from the focused Смотреть button reaches the shelf', (
      tester,
    ) async {
      final changes = <int>[];
      await _pump(
        tester,
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            _heroHost(
              changes: changes,
              played: <MediaCard>[],
              tvOptimized: true,
              autoAdvanceEnabled: false,
              autofocusPrimaryAction: true,
            ),
            const SizedBox(height: 16),
            Center(
              child: TextButton(
                key: const ValueKey<String>('shelf-below'),
                onPressed: () {},
                child: const Text('Витрина ниже'),
              ),
            ),
          ],
        ),
      );
      await tester.pump();
      await tester.pump();
      final play = find.byKey(const ValueKey<String>('spotlight-play-tmdb:1'));
      expect(_focusInside(tester, play), isTrue);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(
        _focusInside(tester, find.byKey(const ValueKey<String>('shelf-below'))),
        isTrue,
        reason: 'DOWN с кнопки «Смотреть» уходит на витрины под hero',
      );
      expect(_focusInside(tester, play), isFalse);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  });

  group('SpotlightHero late appearance', () {
    testWidgets(
      'autofocusPrimaryAction takes focus when slides load after the first frame',
      (tester) async {
        var loaded = false;
        late StateSetter setHostState;
        await _pump(
          tester,
          StatefulBuilder(
            builder: (context, setState) {
              setHostState = setState;
              return SpotlightHero(
                slides: loaded ? _slides : const <MediaCard>[],
                index: 0,
                onIndexChanged: (_) {},
                onPlay: (_) async {},
                onDetails: (_) async {},
                autoAdvanceEnabled: false,
                autofocusPrimaryAction: true,
                tvOptimized: true,
              );
            },
          ),
        );
        await tester.pump();
        expect(
          find.byKey(const ValueKey<String>('spotlight-play-tmdb:1')),
          findsNothing,
        );
        expect(
          FocusManager.instance.primaryFocus,
          anyOf(isNull, isA<FocusScopeNode>()),
        );

        // The catalog finished loading: the hero mounts and claims TV focus.
        setHostState(() => loaded = true);
        await tester.pump();
        await tester.pump();
        final play = find.byKey(
          const ValueKey<String>('spotlight-play-tmdb:1'),
        );
        expect(play, findsOneWidget);
        expect(
          _focusInside(tester, play),
          isTrue,
          reason: 'кнопка «Смотреть» получает фокус после загрузки каталога',
        );
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      },
    );

    testWidgets('late slides do not steal focus from another focused control', (
      tester,
    ) async {
      var loaded = false;
      late StateSetter setHostState;
      await _pump(
        tester,
        StatefulBuilder(
          builder: (context, setState) {
            setHostState = setState;
            return Column(
              children: [
                FilledButton(
                  key: const ValueKey<String>('outside-button'),
                  autofocus: true,
                  onPressed: () {},
                  child: const Text('Вкладка'),
                ),
                SpotlightHero(
                  slides: loaded ? _slides : const <MediaCard>[],
                  index: 0,
                  onIndexChanged: (_) {},
                  onPlay: (_) async {},
                  onDetails: (_) async {},
                  autoAdvanceEnabled: false,
                  autofocusPrimaryAction: true,
                  tvOptimized: true,
                ),
              ],
            );
          },
        ),
      );
      await tester.pump();
      await tester.pump();
      final outside = find.byKey(const ValueKey<String>('outside-button'));
      expect(_focusInside(tester, outside), isTrue);

      setHostState(() => loaded = true);
      await tester.pump();
      await tester.pump();
      expect(
        _focusInside(tester, outside),
        isTrue,
        reason: 'фокус пользователя на другой кнопке не перехватывается',
      );
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  });

  group('Button autofocus', () {
    testWidgets('OmniPillButton autofocus receives focus and shows the ring', (
      tester,
    ) async {
      await _pump(
        tester,
        Center(
          child: OmniPillButton(
            key: const ValueKey<String>('autofocus-pill'),
            label: 'Смотреть',
            autofocus: true,
            onPressed: () {},
          ),
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.pump();
      final pill = find.byKey(const ValueKey<String>('autofocus-pill'));
      expect(_focusInside(tester, pill), isTrue);
      final material = tester.widget<Material>(
        find.descendant(of: pill, matching: find.byType(Material)).first,
      );
      final shape = material.shape! as OutlinedBorder;
      expect(shape.side.color, OmniPalette.dark.focusRing);
      expect(shape.side.width, OmniSizes.focusRingWidth);
    });

    testWidgets('OmniGlassButton autofocus receives focus', (tester) async {
      await _pump(
        tester,
        Center(
          child: OmniGlassButton(
            key: const ValueKey<String>('autofocus-glass'),
            label: 'Подробнее',
            onDark: true,
            autofocus: true,
            onPressed: () {},
          ),
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.pump();
      expect(
        _focusInside(
          tester,
          find.byKey(const ValueKey<String>('autofocus-glass')),
        ),
        isTrue,
      );
    });

    testWidgets('buttons without autofocus do not steal focus', (tester) async {
      await _pump(
        tester,
        Center(
          child: OmniPillButton(
            key: const ValueKey<String>('plain-pill'),
            label: 'Смотреть',
            onPressed: () {},
          ),
        ),
        size: const Size(800, 600),
      );
      await tester.pump();
      await tester.pump();
      expect(
        _focusInside(tester, find.byKey(const ValueKey<String>('plain-pill'))),
        isFalse,
      );
    });
  });

  group('OmniEmptyState action autofocus', () {
    testWidgets('actionAutofocus focuses Обновить and Enter triggers it', (
      tester,
    ) async {
      var refreshes = 0;
      await _pump(
        tester,
        OmniEmptyState(
          title: 'Витрины пока пусты',
          subtitle: 'Проверьте подключение к Hub и повторите обновление.',
          actionLabel: 'Обновить',
          actionAutofocus: true,
          onAction: () => refreshes++,
        ),
      );
      await tester.pump();
      final button = find.widgetWithText(OmniPillButton, 'Обновить');
      expect(button, findsOneWidget);
      expect(
        _focusInside(tester, button),
        isTrue,
        reason: 'в пустом состоянии ТВ фокус стоит на «Обновить»',
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(refreshes, 1);
    });
  });

  group('DetailBackdrop TV optimisation', () {
    testWidgets('off-TV keeps the blurred poster and cache-sized decodes', (
      tester,
    ) async {
      final controller = ScrollController();
      addTearDown(controller.dispose);
      _setView(tester, size: const Size(800, 600));
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: DetailBackdrop(
              card: _remoteCard,
              controller: controller,
              height: 360,
              overArtwork: true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      // Off-TV the poster fallback keeps its blur pass.
      expect(find.byType(ImageFiltered), findsOneWidget);
      final backdrop = _resizeFor(tester, _remoteCard.backdropUrl);
      final poster = _resizeFor(tester, _remoteCard.posterUrl);
      expect(backdrop, isNotNull);
      expect(poster, isNotNull);
      expect(backdrop!.width, 800); // 800 dp × DPR 1
      expect(poster!.width, 360); // 600 dp screen height × 0.6 × DPR 1
    });

    testWidgets('TV backdrop skips the blur and still decodes sized', (
      tester,
    ) async {
      final controller = ScrollController();
      addTearDown(controller.dispose);
      _setView(tester, size: const Size(800, 600));
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Scaffold(
            body: DetailBackdrop(
              card: _remoteCard,
              controller: controller,
              height: 360,
              overArtwork: true,
              tvOptimized: true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.byType(ImageFiltered), findsNothing);
      final backdrop = _resizeFor(tester, _remoteCard.backdropUrl);
      final poster = _resizeFor(tester, _remoteCard.posterUrl);
      expect(backdrop, isNotNull);
      expect(poster, isNotNull);
      expect(backdrop!.width, 800);
      expect(poster!.width, 360);
    });
  });

  group('TV playback/cache defaults', () {
    test('TV-дефолты low-memory и лимита постера с effective cap 96 МБ', () {
      // Test environment builds the mobile variant: the platform defaults
      // stay as before (false / 256).
      expect(SharedPlaybackPreferencesStore.defaultLowMemoryMode(), isFalse);
      expect(SharedPlaybackPreferencesStore.defaultPosterCacheLimitMb(), 256);
      expect(SharedPlaybackPreferencesStore.tvPosterCacheLimitMb, 128);

      // TV variant defaults.
      expect(
        SharedPlaybackPreferencesStore.defaultLowMemoryMode(tvVariant: true),
        isTrue,
      );
      expect(
        SharedPlaybackPreferencesStore.defaultPosterCacheLimitMb(
          tvVariant: true,
        ),
        128,
      );

      final tvDefaults = PlaybackPreferences(
        lowMemoryMode: SharedPlaybackPreferencesStore.defaultLowMemoryMode(
          tvVariant: true,
        ),
        posterCacheLimitMb:
            SharedPlaybackPreferencesStore.defaultPosterCacheLimitMb(
              tvVariant: true,
            ),
      );
      expect(lowMemoryPosterCacheCapMb, 96);
      expect(effectivePosterCacheLimitMb(tvDefaults), 96);

      final cache = ImageCache();
      expect(applyImageCachePolicyTo(cache, tvDefaults), 96);
      expect(cache.maximumSizeBytes, 96 * 1024 * 1024);
      expect(cache.maximumSize, lowMemoryImageCacheMaximumSize);
      // Mobile defaults remain unchanged.
      expect(
        effectivePosterCacheLimitMb(
          PlaybackPreferences(
            lowMemoryMode:
                SharedPlaybackPreferencesStore.defaultLowMemoryMode(),
            posterCacheLimitMb:
                SharedPlaybackPreferencesStore.defaultPosterCacheLimitMb(),
          ),
        ),
        256,
      );
    });

    test('stored user values win over platform defaults', () async {
      SharedPreferences.setMockInitialValues(<String, Object>{
        SharedPlaybackPreferencesStore.lowMemoryModeKey: false,
        SharedPlaybackPreferencesStore.posterCacheLimitMbKey: 512,
      });
      final prefs = await SharedPreferences.getInstance();
      final store = SharedPlaybackPreferencesStore(preferences: prefs);
      final loaded = await store.load();
      expect(loaded.lowMemoryMode, isFalse);
      expect(loaded.posterCacheLimitMb, 512);

      // Missing keys fall back to the platform defaults (off-TV in tests).
      SharedPreferences.setMockInitialValues(<String, Object>{});
      final emptyPrefs = await SharedPreferences.getInstance();
      final emptyStore = SharedPlaybackPreferencesStore(
        preferences: emptyPrefs,
      );
      final defaults = await emptyStore.load();
      expect(
        defaults.lowMemoryMode,
        SharedPlaybackPreferencesStore.defaultLowMemoryMode(),
      );
      expect(
        defaults.posterCacheLimitMb,
        SharedPlaybackPreferencesStore.defaultPosterCacheLimitMb(),
      );
      // The explicit constructor stays untouched.
      expect(const PlaybackPreferences().lowMemoryMode, isFalse);
      expect(const PlaybackPreferences().posterCacheLimitMb, 256);
    });
  });

  group('TV render economy (lowPower)', () {
    testWidgets('glass decoration and focus glow drop blurred shadows', (
      tester,
    ) async {
      late BuildContext context;
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: Builder(
            builder: (ctx) {
              context = ctx;
              return const SizedBox.shrink();
            },
          ),
        ),
      );
      final palette = OmniTheme.paletteOf(context);
      final full = OmniTheme.glassDecoration(context, lowPower: false);
      final economy = OmniTheme.glassDecoration(context, lowPower: true);
      expect(full.boxShadow, isNotNull);
      expect(full.boxShadow!, isNotEmpty);
      expect(economy.boxShadow, isNotNull);
      expect(economy.boxShadow!, isEmpty);
      expect(OmniTheme.focusGlow(palette, economy: false), isNotEmpty);
      expect(OmniTheme.focusGlow(palette, economy: true), isEmpty);
      expect(OmniTheme.lowPower(lowPower: true), isTrue);
      expect(OmniTheme.lowPower(lowPower: false), isFalse);
    });

    testWidgets('ambient background economy paints only the base gradient', (
      tester,
    ) async {
      await _pump(
        tester,
        const OmniAmbientBackground(lowPower: true, child: SizedBox.expand()),
      );
      int boxes() => tester
          .widgetList<DecoratedBox>(
            find.descendant(
              of: find.byType(OmniAmbientBackground),
              matching: find.byType(DecoratedBox),
            ),
          )
          .length;
      int painters() => tester
          .widgetList<CustomPaint>(
            find.descendant(
              of: find.byType(OmniAmbientBackground),
              matching: find.byType(CustomPaint),
            ),
          )
          .where((paint) => paint.painter != null)
          .length;
      expect(boxes(), 1);
      expect(painters(), 0);

      await _pump(
        tester,
        const OmniAmbientBackground(lowPower: false, child: SizedBox.expand()),
      );
      expect(boxes(), greaterThan(1));
      expect(painters(), 1);
    });

    testWidgets('OmniGlassPanel economy skips sheen painter and shadows', (
      tester,
    ) async {
      await _pump(
        tester,
        const Center(
          child: OmniGlassPanel(lowPower: true, child: Text('Панель')),
        ),
      );
      expect(find.text('Панель'), findsOneWidget);
      final panel = find.byType(OmniGlassPanel);
      expect(
        find.descendant(of: panel, matching: find.byType(CustomPaint)),
        findsNothing,
      );
      final container = tester.widget<Container>(
        find.descendant(of: panel, matching: find.byType(Container)).first,
      );
      expect((container.decoration as BoxDecoration).boxShadow, isEmpty);

      await _pump(
        tester,
        const Center(
          child: OmniGlassPanel(lowPower: false, child: Text('Панель')),
        ),
      );
      expect(
        find.descendant(of: panel, matching: find.byType(CustomPaint)),
        findsOneWidget,
      );
      final full = tester.widget<Container>(
        find.descendant(of: panel, matching: find.byType(Container)).first,
      );
      expect((full.decoration as BoxDecoration).boxShadow, isNotEmpty);
    });

    testWidgets('PosterArtwork economy drops badge shadows', (tester) async {
      List<BoxShadow> badgeShadows() => tester
          .widgetList<Container>(
            find.descendant(
              of: find.byType(PosterArtwork),
              matching: find.byType(Container),
            ),
          )
          .map((c) => (c.decoration as BoxDecoration?)?.boxShadow)
          .whereType<List<BoxShadow>>()
          .expand((s) => s)
          .toList();

      await _pump(
        tester,
        const Center(
          child: PosterArtwork(
            card: _remoteCard,
            width: 140,
            height: 203,
            lowPower: true,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(badgeShadows(), isEmpty);

      await _pump(
        tester,
        const Center(
          child: PosterArtwork(
            card: _remoteCard,
            width: 140,
            height: 203,
            lowPower: false,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(badgeShadows(), isNotEmpty);
    });
  });
}
