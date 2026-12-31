import 'dart:math' as math;

import 'package:flutter/gestures.dart' show PointerDeviceKind;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/ui/ambient_background.dart';
import 'package:omnicinema/ui/catalog_browse_screen.dart';
import 'package:omnicinema/ui/design_tokens.dart';
import 'package:omnicinema/ui/media_widgets.dart';
import 'package:omnicinema/ui/theme.dart';

const List<MediaCard> _cards = <MediaCard>[
  MediaCard(
    id: 'yts:1',
    mediaType: 'movie',
    category: 'movies',
    title: 'Альфа',
    year: 2020,
    rating: 9.0,
    ageRating: '16+',
    genres: <String>['Фантастика', 'Комедия'],
  ),
  MediaCard(
    id: 'yts:2',
    mediaType: 'series',
    category: 'series',
    title: 'Бета',
    year: 2024,
    rating: 7.0,
    ageRating: '18+',
    genres: <String>['Драма'],
  ),
  MediaCard(
    id: 'yts:3',
    mediaType: 'movie',
    category: 'movies',
    title: 'Гамма',
    year: 2022,
    rating: 8.0,
    ageRating: '12+',
    genres: <String>['Фантастика'],
  ),
  MediaCard(
    id: 'yts:4',
    mediaType: 'concert',
    category: 'concerts',
    title: 'Дельта',
    year: 2018,
    genres: <String>['Комедия'],
  ),
];

double _linear(double channel) {
  return channel <= 0.04045
      ? channel / 12.92
      : math.pow((channel + 0.055) / 1.055, 2.4).toDouble();
}

/// WCAG 2.x relative luminance of an opaque color.
double _luminance(Color color) {
  return 0.2126 * _linear(color.r) +
      0.7152 * _linear(color.g) +
      0.0722 * _linear(color.b);
}

/// WCAG 2.x contrast ratio between two opaque colors.
double _contrast(Color a, Color b) {
  final la = _luminance(a);
  final lb = _luminance(b);
  final hi = math.max(la, lb);
  final lo = math.min(la, lb);
  return (hi + 0.05) / (lo + 0.05);
}

void _expectContrast(Color fg, Color bg, double min, String label) {
  final ratio = _contrast(fg, bg);
  expect(
    ratio,
    greaterThanOrEqualTo(min),
    reason: '$label: contrast ${ratio.toStringAsFixed(2)} < $min',
  );
}

Future<void> _pumpScreen(
  WidgetTester tester, {
  required Widget home,
  required ThemeData theme,
  required Size size,
  bool settle = true,
}) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = size;
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
  await tester.pumpWidget(MaterialApp(theme: theme, home: home));
  if (settle) {
    await tester.pumpAndSettle();
  } else {
    await tester.pump();
  }
}

void main() {
  group('OmniTheme tokens', () {
    test('dark and light themes meet WCAG AA contrast for core pairs', () {
      for (final (name, theme) in <(String, ThemeData)>[
        ('dark', OmniTheme.dark()),
        ('light', OmniTheme.light()),
      ]) {
        final scheme = theme.colorScheme;
        final surfaces = <String, Color>{
          'surface': scheme.surface,
          'surfaceContainerLowest': scheme.surfaceContainerLowest,
          'surfaceContainerLow': scheme.surfaceContainerLow,
          'surfaceContainer': scheme.surfaceContainer,
          'surfaceContainerHigh': scheme.surfaceContainerHigh,
          'surfaceContainerHighest': scheme.surfaceContainerHighest,
        };
        for (final entry in surfaces.entries) {
          _expectContrast(
            scheme.onSurface,
            entry.value,
            4.5,
            '$name onSurface/${entry.key}',
          );
          _expectContrast(
            scheme.onSurfaceVariant,
            entry.value,
            4.5,
            '$name onSurfaceVariant/${entry.key}',
          );
          _expectContrast(
            scheme.primary,
            entry.value,
            4.5,
            '$name primary/${entry.key}',
          );
          _expectContrast(
            scheme.error,
            entry.value,
            4.5,
            '$name error/${entry.key}',
          );
        }
        _expectContrast(
          scheme.onPrimary,
          scheme.primary,
          4.5,
          '$name onPrimary/primary',
        );
        _expectContrast(
          scheme.onPrimaryContainer,
          scheme.primaryContainer,
          4.5,
          '$name onPrimaryContainer/primaryContainer',
        );
        _expectContrast(
          scheme.onSecondary,
          scheme.secondary,
          4.5,
          '$name onSecondary/secondary',
        );
        _expectContrast(
          scheme.onSecondaryContainer,
          scheme.secondaryContainer,
          4.5,
          '$name onSecondaryContainer/secondaryContainer',
        );
        _expectContrast(
          scheme.onTertiary,
          scheme.tertiary,
          4.5,
          '$name onTertiary/tertiary',
        );
        _expectContrast(
          scheme.onTertiaryContainer,
          scheme.tertiaryContainer,
          4.5,
          '$name onTertiaryContainer/tertiaryContainer',
        );
        _expectContrast(
          scheme.onError,
          scheme.error,
          4.5,
          '$name onError/error',
        );
        _expectContrast(
          scheme.onErrorContainer,
          scheme.errorContainer,
          4.5,
          '$name onErrorContainer/errorContainer',
        );
        _expectContrast(
          scheme.onInverseSurface,
          scheme.inverseSurface,
          4.5,
          '$name onInverseSurface/inverseSurface',
        );
        _expectContrast(
          scheme.inversePrimary,
          scheme.inverseSurface,
          4.5,
          '$name inversePrimary/inverseSurface',
        );

        final palette = theme.extension<OmniPalette>()!;
        // Non-text focus indicators need at least 3:1 against adjacent areas.
        for (final entry in <String, Color>{
          'surfaceContainerLow': scheme.surfaceContainerLow,
          'surfaceContainer': scheme.surfaceContainer,
          'surfaceContainerHigh': scheme.surfaceContainerHigh,
        }.entries) {
          _expectContrast(
            palette.focusRing,
            entry.value,
            3.0,
            '$name focusRing/${entry.key}',
          );
        }
        // Catalog hero text sits on the hero gradient in both themes.
        for (final stop in <Color>[
          palette.heroGradientStart,
          palette.heroGradientEnd,
        ]) {
          _expectContrast(
            scheme.onSurface,
            stop,
            4.5,
            '$name onSurface/heroGradient',
          );
          _expectContrast(
            scheme.onSurfaceVariant,
            stop,
            4.5,
            '$name onSurfaceVariant/heroGradient',
          );
        }
        // Artwork badges are dark glass over unknown posters: verify the worst
        // case (white poster showing through the translucent badge).
        final badgeOverWhite = Color.alphaBlend(
          palette.badgeBackground,
          Colors.white,
        );
        _expectContrast(
          palette.badgeForeground,
          badgeOverWhite,
          4.5,
          '$name badgeForeground/badgeBackground over white',
        );
        _expectContrast(
          palette.ratingStar,
          badgeOverWhite,
          3.0,
          '$name ratingStar/badgeBackground over white',
        );
      }
    });

    test(
      'theme exposes palette extension, typography scale and components',
      () {
        for (final (name, theme, palette) in <(String, ThemeData, OmniPalette)>[
          ('dark', OmniTheme.dark(), OmniPalette.dark),
          ('light', OmniTheme.light(), OmniPalette.light),
        ]) {
          expect(theme.extension<OmniPalette>(), same(palette), reason: name);
          expect(
            theme.colorScheme.brightness,
            name == 'dark' ? Brightness.dark : Brightness.light,
          );

          final text = theme.textTheme;
          void expectScale(List<TextStyle?> group, String label) {
            final sizes = group
                .map((style) => style!.fontSize)
                .toList(growable: false);
            for (var i = 0; i < sizes.length; i++) {
              expect(sizes[i], isNotNull, reason: '$name $label[$i] fontSize');
            }
            for (var i = 1; i < sizes.length; i++) {
              expect(
                sizes[i]!,
                lessThanOrEqualTo(sizes[i - 1]!),
                reason: '$name $label scale must be descending',
              );
            }
            for (final style in group) {
              expect(style!.height, isNotNull, reason: '$name $label height');
              expect(style.color, theme.colorScheme.onSurface, reason: name);
            }
          }

          expectScale(<TextStyle?>[
            text.displayLarge,
            text.displayMedium,
            text.displaySmall,
          ], 'display');
          expectScale(<TextStyle?>[
            text.headlineLarge,
            text.headlineMedium,
            text.headlineSmall,
          ], 'headline');
          expectScale(<TextStyle?>[
            text.titleLarge,
            text.titleMedium,
            text.titleSmall,
          ], 'title');
          expectScale(<TextStyle?>[
            text.bodyLarge,
            text.bodyMedium,
            text.bodySmall,
          ], 'body');
          expectScale(<TextStyle?>[
            text.labelLarge,
            text.labelMedium,
            text.labelSmall,
          ], 'label');
          for (final label in <TextStyle?>[
            text.labelLarge,
            text.labelMedium,
            text.labelSmall,
          ]) {
            expect(
              label!.fontFeatures?.any((f) => f.feature == 'tnum'),
              isTrue,
              reason: '$name labels use tabular figures',
            );
          }
          // Cinema-forward display/headline scale: heavy weights and tight
          // tracking on the biggest sizes.
          for (final style in <TextStyle?>[
            text.displayLarge,
            text.displayMedium,
            text.displaySmall,
          ]) {
            expect(
              style!.fontWeight!.value,
              greaterThanOrEqualTo(FontWeight.w800.value),
              reason: '$name display weight',
            );
            expect(
              style.letterSpacing!,
              lessThanOrEqualTo(-0.5),
              reason: '$name display tracking',
            );
          }
          for (final style in <TextStyle?>[
            text.headlineLarge,
            text.headlineMedium,
            text.headlineSmall,
          ]) {
            expect(
              style!.fontWeight!.value,
              greaterThanOrEqualTo(FontWeight.w800.value),
              reason: '$name headline weight',
            );
            expect(
              style.letterSpacing!,
              lessThanOrEqualTo(-0.2),
              reason: '$name headline tracking',
            );
          }

          // Pill primary/secondary buttons, pill chips, pill navigation
          // indicator and pill snackbar.
          RoundedRectangleBorder borderShape(ShapeBorder? shape) =>
              shape! as RoundedRectangleBorder;
          for (final shape in <ShapeBorder?>[
            theme.filledButtonTheme.style!.shape!.resolve(<WidgetState>{}),
            theme.outlinedButtonTheme.style!.shape!.resolve(<WidgetState>{}),
            theme.textButtonTheme.style!.shape!.resolve(<WidgetState>{}),
            theme.chipTheme.shape,
            theme.snackBarTheme.shape,
            theme.navigationBarTheme.indicatorShape,
          ]) {
            final rounded = borderShape(shape);
            expect(
              rounded.borderRadius,
              BorderRadius.circular(OmniRadii.pill),
              reason: '$name pill shape',
            );
          }
          // Glass card uses a translucent surface fill and 1 px border.
          final cardColor = theme.cardTheme.color!;
          expect(cardColor.a, lessThan(1.0), reason: '$name glass card');
          final glassCardShape =
              theme.cardTheme.shape! as RoundedRectangleBorder;
          expect(
            glassCardShape.side.width,
            greaterThanOrEqualTo(1),
            reason: '$name card border',
          );

          // Buttons: >= 44 dp targets and a focus ring recolored on focus.
          for (final style in <ButtonStyle?>[
            theme.filledButtonTheme.style,
            theme.outlinedButtonTheme.style,
            theme.textButtonTheme.style,
            theme.segmentedButtonTheme.style,
          ]) {
            expect(style, isNotNull, reason: name);
            expect(
              style!.minimumSize!.resolve(<WidgetState>{})!.height,
              greaterThanOrEqualTo(44),
              reason: '$name button minimum height',
            );
            final idle = style.side!.resolve(<WidgetState>{})!;
            final focused = style.side!.resolve(<WidgetState>{
              WidgetState.focused,
            })!;
            expect(focused.color, palette.focusRing, reason: name);
            expect(focused.width, greaterThanOrEqualTo(2), reason: name);
            expect(idle.width, greaterThanOrEqualTo(1), reason: name);
          }
          // Filled and text buttons keep a constant border width so focusing
          // never shifts their content.
          for (final style in <ButtonStyle?>[
            theme.filledButtonTheme.style,
            theme.textButtonTheme.style,
          ]) {
            expect(
              style!.side!.resolve(<WidgetState>{})!.width,
              style.side!.resolve(<WidgetState>{WidgetState.focused})!.width,
              reason: '$name focus ring is layout-neutral',
            );
          }
          expect(
            theme.iconButtonTheme.style!.minimumSize!.resolve(<WidgetState>{}),
            const Size(48, 48),
            reason: name,
          );

          final cardShape = theme.cardTheme.shape! as RoundedRectangleBorder;
          expect(
            cardShape.borderRadius,
            BorderRadius.circular(OmniTheme.panelRadius),
            reason: name,
          );
          final dialogShape =
              theme.dialogTheme.shape! as RoundedRectangleBorder;
          expect(
            dialogShape.borderRadius,
            BorderRadius.circular(OmniRadii.sheet),
            reason: name,
          );
          final sheetShape =
              theme.bottomSheetTheme.shape! as RoundedRectangleBorder;
          expect(
            sheetShape.borderRadius,
            const BorderRadius.vertical(top: Radius.circular(OmniRadii.sheet)),
            reason: name,
          );
          expect(theme.navigationBarTheme.height, 68, reason: name);
          expect(theme.navigationBarTheme.backgroundColor, isNotNull);
          expect(theme.navigationRailTheme.indicatorColor, isNotNull);
          expect(theme.snackBarTheme.behavior, SnackBarBehavior.floating);
          expect(
            theme.snackBarTheme.backgroundColor,
            theme.colorScheme.inverseSurface,
          );
          expect(theme.tooltipTheme.decoration, isA<BoxDecoration>());
          expect(theme.sliderTheme.activeTrackColor, theme.colorScheme.primary);
          expect(theme.sliderTheme.thumbColor, theme.colorScheme.primary);
          expect(theme.progressIndicatorTheme.color, theme.colorScheme.primary);
          expect(theme.inputDecorationTheme.filled, isTrue);
          final focusBorder =
              theme.inputDecorationTheme.focusedBorder! as OutlineInputBorder;
          expect(focusBorder.borderSide.color, theme.colorScheme.primary);
          expect(
            theme.popupMenuTheme.color,
            theme.colorScheme.surfaceContainerHigh,
          );
          expect(theme.dividerTheme.thickness, 1);
          expect(
            theme.scrollbarTheme.thumbColor!.resolve(<WidgetState>{}),
            isNotNull,
            reason: name,
          );
        }
      },
    );

    test('design tokens keep the 4-point rhythm and responsive rules', () {
      expect(OmniSpacing.xxs, lessThan(OmniSpacing.xs));
      expect(OmniSpacing.xs, lessThan(OmniSpacing.sm));
      expect(OmniSpacing.sm, lessThan(OmniSpacing.md));
      expect(OmniSpacing.md, lessThan(OmniSpacing.lg));
      expect(OmniSpacing.lg, lessThan(OmniSpacing.xl));
      expect(OmniSpacing.xl, lessThan(OmniSpacing.xxl));
      expect(OmniSpacing.xxl, lessThan(OmniSpacing.xxxl));
      expect(OmniSpacing.md % 4, 0);
      expect(OmniSizes.minTouchTarget, greaterThanOrEqualTo(44));
      expect(OmniMotion.fast, lessThan(OmniMotion.medium));
      expect(OmniMotion.heroSlide, const Duration(milliseconds: 7000));
      expect(OmniSizes.landscapeAspect, closeTo(16 / 9, 0.0001));
      expect(OmniSizes.spotlightMinHeight, 320);
      expect(OmniRadii.badge, 9);
      expect(OmniRadii.chip, 12);
      expect(OmniRadii.control, 16);
      expect(OmniRadii.panel, 24);
      expect(OmniRadii.sheet, 28);
      expect(OmniRadii.hero, 30);
      expect(OmniRadii.pill, 999);
      expect(OmniTheme.posterRadius, 16);
      expect(OmniTheme.panelRadius, 24);
      expect(OmniTheme.heroRadius, 30);
      expect(OmniTheme.contentMaxWidth, 1560);
      expect(OmniTheme.shelfGap, 16);

      // Mobile 2–3, tablet 4–5, desktop 6–7 columns; TV trades columns for
      // larger cards.
      expect(OmniBreakpoints.posterColumns(width: 320), 2);
      expect(OmniBreakpoints.posterColumns(width: 480), 3);
      expect(OmniBreakpoints.posterColumns(width: 800), 4);
      expect(OmniBreakpoints.posterColumns(width: 1100), 5);
      expect(OmniBreakpoints.posterColumns(width: 1400), 6);
      expect(OmniBreakpoints.posterColumns(width: 1700), 7);
      expect(OmniBreakpoints.posterColumns(width: 420), 3);
      expect(OmniBreakpoints.posterColumns(width: 1440, largeCards: true), 5);
      expect(
        OmniBreakpoints.posterColumns(width: 1440, largeCards: true),
        lessThan(OmniBreakpoints.posterColumns(width: 1440)),
      );
    });

    testWidgets('OmniTheme helpers build gradients and glass decoration', (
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
      expect(OmniTheme.paletteOf(context), same(OmniPalette.dark));
      final ambient = OmniTheme.ambientGradient(OmniPalette.dark);
      expect(ambient.colors, <Color>[
        OmniPalette.dark.ambientTop,
        OmniPalette.dark.ambientBottom,
      ]);
      final glass = OmniTheme.glassDecoration(context, radius: OmniRadii.hero);
      expect(glass.color, OmniPalette.dark.glassFill);
      expect(glass.gradient, isNull);
      expect(glass.borderRadius, BorderRadius.circular(OmniRadii.hero));
      expect(glass.border, isNotNull);
      expect(glass.boxShadow, isNotEmpty);
      final gradientGlass = OmniTheme.glassDecoration(
        context,
        gradient: OmniTheme.heroGradient(OmniPalette.dark),
      );
      expect(gradientGlass.color, isNull);
      expect(gradientGlass.gradient, isNotNull);
      expect(
        OmniTheme.focusGlow(OmniPalette.dark).first.color,
        OmniPalette.dark.focusGlow,
      );
      expect(
        OmniTheme.posterShadow(OmniPalette.dark).first.color,
        OmniPalette.dark.panelShadow,
      );
      final scheme = Theme.of(context).colorScheme;
      expect(OmniTheme.accentGradient(scheme).colors, <Color>[
        scheme.primary,
        scheme.tertiary,
      ]);
      expect(
        OmniTheme.posterPlaceholderGradient(OmniPalette.dark).colors,
        <Color>[
          OmniPalette.dark.posterPlaceholderStart,
          OmniPalette.dark.posterPlaceholderEnd,
        ],
      );
      final overline = OmniTheme.overlineStyle(context);
      expect(overline.fontWeight, FontWeight.w800);
      expect(overline.letterSpacing, greaterThanOrEqualTo(1.2));
      expect(overline.color, scheme.primary);
      expect(overline.fontFeatures?.any((f) => f.feature == 'tnum'), isTrue);
    });
  });

  group('Media widgets', () {
    testWidgets(
      'PosterArtwork renders placeholder, badges, progress and semantics',
      (tester) async {
        final semantics = tester.ensureSemantics();
        const card = MediaCard(
          id: 'yts:42',
          mediaType: 'movie',
          category: 'movies',
          title: 'Тестовый тайтл',
          year: 2024,
          rating: 8.6,
          ageRating: '16+',
        );
        await _pumpScreen(
          tester,
          theme: OmniTheme.dark(),
          size: const Size(360, 640),
          home: const Scaffold(
            body: Center(
              child: PosterArtwork(
                card: card,
                width: 150,
                height: 218,
                progress: 0.4,
              ),
            ),
          ),
        );
        expect(tester.takeException(), isNull);
        // Layered placeholder: title initials and the media glyph.
        expect(find.text('ТТ'), findsOneWidget);
        expect(find.byIcon(Icons.movie_outlined), findsOneWidget);
        // Rating and age badges.
        expect(find.text('8.6'), findsOneWidget);
        expect(find.text('16+'), findsOneWidget);
        // Resume progress bar.
        final progress = tester.widget<LinearProgressIndicator>(
          find.byType(LinearProgressIndicator),
        );
        expect(progress.value, closeTo(0.4, 0.0001));
        // Single composed semantics node for screen readers.
        expect(
          find.bySemanticsLabel('Тестовый тайтл, 2024, рейтинг 8.6'),
          findsOneWidget,
        );
        semantics.dispose();
      },
    );

    testWidgets('PosterArtwork shows the error placeholder when poster fails', (
      tester,
    ) async {
      const card = MediaCard(
        id: 'yts:43',
        mediaType: 'series',
        category: 'series',
        title: 'Сетевой постер',
        year: 2021,
        posterUrl: 'https://image.example/poster.jpg',
      );
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(360, 640);
      addTearDown(tester.view.resetDevicePixelRatio);
      addTearDown(tester.view.resetPhysicalSize);
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: const Scaffold(
            body: Center(
              child: PosterArtwork(card: card, width: 140, height: 203),
            ),
          ),
        ),
      );
      // While the network poster is in flight the shimmer skeleton is shown.
      expect(find.byType(OmniShimmer), findsOneWidget);
      await tester.pumpAndSettle();
      // The test HTTP client rejects network images, so the error builder
      // replaces the missing artwork with the muted fallback placeholder and
      // disposes the loading shimmer.
      expect(tester.takeException(), isNull);
      expect(find.byType(OmniShimmer), findsNothing);
      expect(find.byType(Image), findsOneWidget);
      expect(find.byIcon(Icons.hide_image_outlined), findsOneWidget);
      expect(find.byIcon(Icons.movie_outlined), findsNothing);
      expect(find.text('СП'), findsOneWidget);
    });

    testWidgets('MediaPosterCard lifts on hover and shows a D-Pad focus ring', (
      tester,
    ) async {
      const card = MediaCard(
        id: 'yts:7',
        mediaType: 'movie',
        category: 'movies',
        title: 'Карточка фокуса',
        year: 2023,
        rating: 8.1,
        ageRating: '12+',
      );
      var taps = 0;
      await _pumpScreen(
        tester,
        theme: OmniTheme.dark(),
        size: const Size(800, 600),
        home: Scaffold(
          body: Center(
            child: MediaPosterCard(
              card: card,
              width: 150,
              artworkHeight: 218,
              meta: 'Фильм • 2023',
              onTap: () => taps++,
            ),
          ),
        ),
      );
      expect(tester.takeException(), isNull);
      final ring = find.byKey(const ValueKey('media-card-ring-yts:7'));
      expect(ring, findsOneWidget);
      BoxDecoration ringDecoration() =>
          tester.widget<AnimatedContainer>(ring).decoration! as BoxDecoration;
      BorderSide ringSide() => (ringDecoration().border! as Border).top;

      expect(ringSide().color, Colors.transparent);
      expect(ringDecoration().boxShadow, isNull);

      // Mouse hover lifts the card and adds a violet-tinted glow.
      final gesture = await tester.createGesture(kind: PointerDeviceKind.mouse);
      await gesture.addPointer(location: Offset.zero);
      addTearDown(gesture.removePointer);
      await gesture.moveTo(tester.getCenter(find.byType(MediaPosterCard)));
      await tester.pumpAndSettle();
      expect(ringSide().color.a, greaterThan(0));
      expect(ringDecoration().boxShadow, isNotNull);
      final hoveredScale = tester.widget<AnimatedScale>(
        find.byType(AnimatedScale),
      );
      expect(hoveredScale.scale, greaterThan(1.0));

      await gesture.moveTo(const Offset(1, 1));
      await tester.pumpAndSettle();
      expect(ringSide().color, Colors.transparent);

      // Keyboard / D-Pad focus paints the amber ring and glow.
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pumpAndSettle();
      expect(ringSide().color, OmniPalette.dark.focusRing);
      expect(ringSide().width, OmniSizes.focusRingWidthStrong);
      expect(
        ringDecoration().boxShadow!.first.color,
        OmniPalette.dark.focusGlow,
      );
      expect(
        tester.widget<AnimatedScale>(find.byType(AnimatedScale)).scale,
        greaterThan(1.0),
      );
      // Activate/OK opens the card.
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(taps, 1);
    });

    testWidgets('media widgets render in both themes at mobile and TV widths', (
      tester,
    ) async {
      const card = MediaCard(
        id: 'yts:9',
        mediaType: 'movie',
        category: 'movies',
        title: 'Очень длинное название фильма, которое должно аккуратно обрезаться',
        year: 2024,
        rating: 8.8,
        ageRating: '16+',
        genres: <String>['Фантастика'],
      );
      for (final (name, theme) in <(String, ThemeData)>[
        ('dark', OmniTheme.dark()),
        ('light', OmniTheme.light()),
      ]) {
        for (final size in <Size>[
          const Size(320, 640),
          const Size(1280, 800),
          const Size(1920, 1080),
        ]) {
          await _pumpScreen(
            tester,
            theme: theme,
            size: size,
            home: Scaffold(
              body: SingleChildScrollView(
                padding: const EdgeInsets.all(12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    SectionHeader(
                      title: 'Тренды недели $name',
                      subtitle: '12 тайтлов',
                      actionLabel: 'Все',
                      onAction: () {},
                    ),
                    const SizedBox(height: 12),
                    Wrap(
                      spacing: 12,
                      runSpacing: 12,
                      children: <Widget>[
                        MediaPosterCard(
                          card: card,
                          width: 140,
                          artworkHeight: 203,
                          progress: 0.35,
                          meta: 'Фильм • 2024',
                          onTap: () {},
                        ),
                        const PosterArtwork(
                          card: card,
                          width: 140,
                          height: 203,
                        ),
                        const MetaBadge(
                          label: 'Фантастика',
                          icon: Icons.local_movies_outlined,
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          );
          expect(
            tester.takeException(),
            isNull,
            reason: 'overflow in $name at ${size.width.toInt()} px',
          );
        }
      }
    });

    testWidgets('SectionHeader exposes header semantics and fires its action', (
      tester,
    ) async {
      final semantics = tester.ensureSemantics();
      var actions = 0;
      await _pumpScreen(
        tester,
        theme: OmniTheme.dark(),
        size: const Size(400, 200),
        home: Scaffold(
          body: Padding(
            padding: const EdgeInsets.all(12),
            child: SectionHeader(
              title: 'Новые релизы',
              subtitle: '8 тайтлов',
              actionLabel: 'Открыть',
              onAction: () => actions++,
            ),
          ),
        ),
      );
      expect(find.text('Новые релизы'), findsOneWidget);
      expect(find.text('8 тайтлов'), findsOneWidget);
      final headerNode = tester.getSemantics(
        find
            .descendant(
              of: find.byType(SectionHeader),
              matching: find.byType(Semantics),
            )
            .first,
      );
      expect(headerNode.flagsCollection.isHeader, isTrue);
      final button = find.widgetWithText(TextButton, 'Открыть');
      expect(tester.getSize(button).height, greaterThanOrEqualTo(44));
      await tester.tap(button);
      await tester.pumpAndSettle();
      expect(actions, 1);
      semantics.dispose();
    });

    testWidgets('skeleton widgets render shimmer blocks and animate', (
      tester,
    ) async {
      await _pumpScreen(
        tester,
        theme: OmniTheme.dark(),
        size: const Size(800, 600),
        settle: false,
        home: const Scaffold(
          body: Padding(
            padding: EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                ShelfSkeleton(count: 3, cardWidth: 120, artworkHeight: 174),
                SizedBox(height: 16),
                PosterCardSkeleton(width: 120, artworkHeight: 174),
              ],
            ),
          ),
        ),
      );
      await tester.pump(const Duration(milliseconds: 100));
      expect(tester.takeException(), isNull);
      expect(find.byType(PosterCardSkeleton), findsNWidgets(4));
      expect(find.byType(OmniShimmer), findsNWidgets(4));
      expect(find.byType(ShaderMask), findsNWidgets(4));
      expect(
        tester.binding.hasScheduledFrame,
        isTrue,
        reason: 'the shimmer keeps ticking while skeletons are visible',
      );
      // Removing the skeletons disposes their tickers.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      expect(tester.takeException(), isNull);
    });
  });

  group('CatalogBrowseScreen', () {
    testWidgets('adapts poster columns to mobile, tablet, desktop and TV', (
      tester,
    ) async {
      for (final (size, largeCards, expected) in <(Size, bool, int)>[
        (const Size(320, 640), false, 2),
        (const Size(480, 800), false, 3),
        (const Size(800, 900), false, 4),
        (const Size(1100, 800), false, 5),
        (const Size(1366, 768), false, 6),
        (const Size(1920, 1080), false, 6),
        (const Size(1920, 1080), true, 5),
        (const Size(800, 900), true, 3),
      ]) {
        await _pumpScreen(
          tester,
          theme: OmniTheme.dark(),
          size: size,
          home: CatalogBrowseScreen(
            title: 'Фильмы',
            items: _cards,
            onOpenCard: (_) {},
            largeCards: largeCards,
          ),
        );
        expect(
          tester.takeException(),
          isNull,
          reason: 'overflow at ${size.width.toInt()}x${size.height.toInt()}',
        );
        final grid = tester.widget<GridView>(find.byType(GridView));
        final delegate =
            grid.gridDelegate as SliverGridDelegateWithFixedCrossAxisCount;
        expect(
          delegate.crossAxisCount,
          expected,
          reason:
              'columns at ${size.width.toInt()} px (largeCards=$largeCards)',
        );
        expect(find.byType(OmniAmbientBackground), findsOneWidget);
        expect(find.text('Найдено: 4 из 4'), findsOneWidget);
        expect(find.byKey(const ValueKey('browse-yts:1')), findsOneWidget);
      }
    });

    testWidgets('sorts, filters, resets and opens cards', (tester) async {
      final opened = <String>[];
      await _pumpScreen(
        tester,
        theme: OmniTheme.dark(),
        size: const Size(1280, 800),
        home: CatalogBrowseScreen(
          title: 'Подборка',
          items: _cards,
          onOpenCard: (card) => opened.add(card.id),
        ),
      );
      List<String> order() => tester
          .widgetList<MediaPosterCard>(find.byType(MediaPosterCard))
          .map((widget) => widget.card.id)
          .toList(growable: false);

      expect(find.text('Подборка'), findsOneWidget);
      expect(find.text('Найдено: 4 из 4'), findsOneWidget);
      expect(order(), <String>['yts:1', 'yts:3', 'yts:2', 'yts:4']);

      await tester.tap(find.byKey(const ValueKey('browse-yts:1')));
      await tester.pumpAndSettle();
      expect(opened, <String>['yts:1']);

      // Sort by year (newest first).
      await tester.tap(find.byKey(const ValueKey('catalog-sort-menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('По году'));
      await tester.pumpAndSettle();
      expect(order(), <String>['yts:2', 'yts:3', 'yts:1', 'yts:4']);

      // Sort by title (alphabetical).
      await tester.tap(find.byKey(const ValueKey('catalog-sort-menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('По названию'));
      await tester.pumpAndSettle();
      expect(order(), <String>['yts:1', 'yts:2', 'yts:3', 'yts:4']);

      // Genre filter keeps the counter and reveals the reset action.
      await tester.tap(find.widgetWithText(ChoiceChip, 'Комедия'));
      await tester.pumpAndSettle();
      expect(find.text('Найдено: 2 из 4'), findsOneWidget);
      expect(order(), <String>['yts:1', 'yts:4']);
      final resetAction = find.byKey(const ValueKey('catalog-reset-filters'));
      expect(resetAction, findsOneWidget);
      await tester.tap(resetAction);
      await tester.pumpAndSettle();
      expect(find.text('Найдено: 4 из 4'), findsOneWidget);
      expect(resetAction, findsNothing);

      // Query with no matches shows the empty state and its reset button.
      await tester.enterText(find.byType(TextField), 'нет такого');
      await tester.pumpAndSettle();
      expect(
        find.text('Ничего не найдено по выбранным фильтрам'),
        findsOneWidget,
      );
      final emptyReset = find.byKey(
        const ValueKey('catalog-reset-filters-empty'),
      );
      expect(emptyReset, findsOneWidget);
      await tester.tap(emptyReset);
      await tester.pumpAndSettle();
      expect(find.text('Найдено: 4 из 4'), findsOneWidget);
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        isEmpty,
      );
    });

    testWidgets('grid is reachable with keyboard/D-Pad and activates cards', (
      tester,
    ) async {
      final opened = <String>[];
      await _pumpScreen(
        tester,
        theme: OmniTheme.dark(),
        size: const Size(1280, 800),
        home: CatalogBrowseScreen(
          title: 'Подборка',
          items: _cards,
          onOpenCard: (card) => opened.add(card.id),
        ),
      );
      MediaPosterCard? focusedCard() {
        final focusContext = FocusManager.instance.primaryFocus?.context;
        if (focusContext == null) return null;
        return focusContext.findAncestorWidgetOfExactType<MediaPosterCard>();
      }

      var steps = 0;
      while (focusedCard() == null && steps < 20) {
        await tester.sendKeyEvent(LogicalKeyboardKey.tab);
        await tester.pump(const Duration(milliseconds: 20));
        await tester.pump(const Duration(milliseconds: 20));
        steps++;
      }
      final first = focusedCard();
      expect(first, isNotNull, reason: 'Tab traversal must reach poster cards');
      final ring = tester.widget<AnimatedContainer>(
        find.byKey(ValueKey('media-card-ring-${first!.card.id}')),
      );
      final border = (ring.decoration! as BoxDecoration).border! as Border;
      expect(border.top.color, OmniPalette.dark.focusRing);

      // Arrow keys move focus between tiles like D-Pad directions.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump(const Duration(milliseconds: 50));
      await tester.pump(const Duration(milliseconds: 50));
      final second = focusedCard();
      expect(second, isNotNull);
      expect(second!.card.id, isNot(first.card.id));

      // OK/Enter opens the focused card.
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(opened, <String>[second.card.id]);
    });

    testWidgets('fits a 320 px mobile viewport in the light theme', (
      tester,
    ) async {
      await _pumpScreen(
        tester,
        theme: OmniTheme.light(),
        size: const Size(320, 640),
        home: CatalogBrowseScreen(
          title: 'Детские мультфильмы и сборники',
          items: _cards,
          onOpenCard: (_) {},
        ),
      );
      expect(tester.takeException(), isNull);
      expect(find.text('Найдено: 4 из 4'), findsOneWidget);
      // Filter chips keep a comfortable touch target.
      final chip = find.widgetWithText(ChoiceChip, 'Все жанры');
      expect(tester.getSize(chip).height, greaterThanOrEqualTo(44));
    });
  });
}
