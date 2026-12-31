import 'dart:io';
import 'dart:math' as math;

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/app.dart';
import 'package:omnicinema/core/app_version.dart';
import 'package:omnicinema/features/account/account_controller.dart';
import 'package:omnicinema/features/account/pocketbase_client.dart';
import 'package:omnicinema/features/updates/update_controller.dart';
import 'package:omnicinema/features/updates/update_installer.dart';
import 'package:omnicinema/features/updates/update_manifest.dart';
import 'package:omnicinema/features/updates/update_service.dart';
import 'package:omnicinema/features/vpn/vpn_controller.dart';
import 'package:omnicinema/features/vpn/vpn_models.dart';
import 'package:omnicinema/features/vpn/vpn_platform.dart';
import 'package:omnicinema/ui/ambient_background.dart';
import 'package:omnicinema/ui/design_tokens.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:omnicinema/ui/theme_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

const List<OmniAccentPalette> _palettes = <OmniAccentPalette>[
  OmniAccentPalette.violet,
  OmniAccentPalette.amber,
  OmniAccentPalette.emerald,
  OmniAccentPalette.crimson,
  OmniAccentPalette.ocean,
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

void main() {
  group('OmniAccentPalette catalog', () {
    test('exposes five Russian-labelled palettes with unique seeds', () {
      expect(_palettes, hasLength(5));
      expect(OmniAccentPalette.values, _palettes);

      const expectedLabels = <OmniAccentPalette, String>{
        OmniAccentPalette.violet: 'Фиолетовый',
        OmniAccentPalette.amber: 'Янтарный',
        OmniAccentPalette.emerald: 'Изумрудный',
        OmniAccentPalette.crimson: 'Рубиновый',
        OmniAccentPalette.ocean: 'Океан',
      };
      expect(expectedLabels.keys.toSet(), _palettes.toSet());
      for (final palette in _palettes) {
        expect(palette.label, expectedLabels[palette]);
        expect(palette.label, isNotEmpty);
        expect(palette.previewGradient, hasLength(2));
        expect(palette.previewGradient.first, palette.darkPrimary);
      }
      expect(
        _palettes.map((p) => p.label).toSet(),
        hasLength(_palettes.length),
        reason: 'labels must be distinct',
      );
      expect(
        _palettes.map((p) => p.seedColor).toSet(),
        hasLength(_palettes.length),
        reason: 'seed colors must be distinct',
      );
      expect(
        _palettes.map((p) => p.darkPrimary).toSet(),
        hasLength(_palettes.length),
        reason: 'dark primaries must be distinct',
      );
      expect(
        _palettes.map((p) => p.lightPrimary).toSet(),
        hasLength(_palettes.length),
        reason: 'light primaries must be distinct',
      );
      // Seeds stay aligned with design tokens.
      expect(OmniAccentPalette.violet.seedColor, OmniAccentSeeds.violet);
      expect(OmniAccentPalette.violet.seedColor, OmniTheme.seedColor);
      expect(OmniAccentPalette.amber.seedColor, OmniAccentSeeds.amber);
      expect(OmniAccentPalette.emerald.seedColor, OmniAccentSeeds.emerald);
      expect(OmniAccentPalette.crimson.seedColor, OmniAccentSeeds.crimson);
      expect(OmniAccentPalette.ocean.seedColor, OmniAccentSeeds.ocean);
    });

    test('default violet exposes the Aurora colors and tokens', () {
      final dark = OmniTheme.dark();
      final light = OmniTheme.light();
      final violetDark = OmniTheme.dark(accent: OmniAccentPalette.violet);
      final violetLight = OmniTheme.light(accent: OmniAccentPalette.violet);

      expect(dark.colorScheme.primary, const Color(0xFFA48BFF));
      expect(dark.colorScheme.onPrimary, const Color(0xFF140A3D));
      expect(dark.colorScheme.primaryContainer, const Color(0xFF2E2170));
      expect(dark.colorScheme.secondary, const Color(0xFFFFC46B));
      expect(dark.colorScheme.tertiary, const Color(0xFF4FE3D0));
      expect(dark.colorScheme.surface, const Color(0xFF0C0E18));
      expect(dark.colorScheme.onSurface, const Color(0xFFF5F6FC));
      expect(dark.colorScheme.onSurfaceVariant, const Color(0xFFBDC3D9));
      expect(dark.colorScheme.inversePrimary, const Color(0xFF5B43E0));
      expect(dark.colorScheme.surfaceContainerLowest, const Color(0xFF0A0C15));
      expect(dark.colorScheme.surfaceContainerLow, const Color(0xFF10131F));
      expect(dark.colorScheme.surfaceContainer, const Color(0xFF161A29));
      expect(dark.colorScheme.surfaceContainerHigh, const Color(0xFF1E2336));
      expect(dark.colorScheme.surfaceContainerHighest, const Color(0xFF272E46));
      expect(dark.colorScheme.outline, const Color(0xFF4D5670));
      expect(dark.colorScheme.outlineVariant, const Color(0xFF2A3249));

      expect(light.colorScheme.primary, const Color(0xFF5B43E0));
      expect(light.colorScheme.onPrimary, Colors.white);
      expect(light.colorScheme.primaryContainer, const Color(0xFFE4DFFF));
      expect(light.colorScheme.secondary, const Color(0xFF9A5B12));
      expect(light.colorScheme.tertiary, const Color(0xFF0F6F66));
      expect(light.colorScheme.surface, const Color(0xFFFBFAFF));
      expect(light.colorScheme.onSurface, const Color(0xFF191A22));
      expect(light.colorScheme.inversePrimary, const Color(0xFFA48BFF));
      expect(OmniTheme.scaffoldDark, const Color(0xFF05060B));
      expect(OmniTheme.scaffoldLight, const Color(0xFFF5F4FB));

      expect(OmniTheme.seedColor, const Color(0xFF7C5CFF));
      expect(OmniTheme.surfaceDark, const Color(0xFF0C0E18));
      expect(OmniTheme.surfaceLight, const Color(0xFFFBFAFF));
      expect(OmniTheme.amber, const Color(0xFFFFC46B));
      expect(OmniTheme.teal, const Color(0xFF4FE3D0));
      expect(OmniTheme.violet, OmniTheme.seedColor);
      expect(OmniTheme.indigo, const Color(0xFF5B6BFF));
      expect(OmniTheme.inkLight, const Color(0xFF191A22));
      expect(OmniTheme.posterRadius, 16);
      expect(OmniTheme.panelRadius, 24);
      expect(OmniTheme.heroRadius, 30);
      expect(OmniTheme.contentMaxWidth, 1560);
      expect(OmniTheme.shelfGap, 16);

      // The default theme extends the exact const violet palettes.
      expect(dark.extension<OmniPalette>(), same(OmniPalette.dark));
      expect(light.extension<OmniPalette>(), same(OmniPalette.light));
      expect(violetDark.extension<OmniPalette>(), same(OmniPalette.dark));
      expect(violetLight.extension<OmniPalette>(), same(OmniPalette.light));
      expect(OmniPalette.dark.accent, OmniAccentPalette.violet);
      expect(OmniPalette.light.accent, OmniAccentPalette.violet);
      expect(OmniPalette.dark.focusRing, const Color(0xFFFFD27A));
      expect(OmniPalette.dark.focusGlow, const Color(0x8CFFC46B));
      expect(OmniPalette.light.focusRing, const Color(0xFF5B43E0));
      expect(OmniPalette.dark.heroGradientStart, const Color(0xFF1B1550));
      expect(OmniPalette.light.heroGradientStart, const Color(0xFFE4DEFF));
      expect(OmniPalette.dark.ambientTop, const Color(0xFF0B0D1E));
      expect(OmniPalette.dark.ambientBottom, const Color(0xFF04050A));
      expect(OmniPalette.light.ambientTop, const Color(0xFFF8F7FE));
      expect(OmniPalette.light.ambientBottom, const Color(0xFFEDEBF8));
      expect(OmniPalette.dark.glassFill, const Color(0xB80E1120));
      expect(OmniPalette.dark.ratingStar, const Color(0xFFFFC46B));
      expect(violetDark.colorScheme.primary, dark.colorScheme.primary);
      expect(violetLight.colorScheme.primary, light.colorScheme.primary);
    });

    test('paletteFor returns the matching accent and brightness tokens', () {
      for (final accent in _palettes) {
        final darkPalette = OmniTheme.paletteFor(
          accent,
          brightness: Brightness.dark,
        );
        final lightPalette = OmniTheme.paletteFor(
          accent,
          brightness: Brightness.light,
        );
        expect(darkPalette.accent, accent);
        expect(lightPalette.accent, accent);
        expect(
          OmniTheme.dark(accent: accent).extension<OmniPalette>(),
          same(darkPalette),
        );
        expect(
          OmniTheme.light(accent: accent).extension<OmniPalette>(),
          same(lightPalette),
        );
        expect(darkPalette.ambientPrimaryGlow.a, greaterThan(0));
        expect(lightPalette.ambientPrimaryGlow.a, greaterThan(0));
        expect(darkPalette.surfaceTint.a, greaterThan(0));
        expect(lightPalette.surfaceTint.a, greaterThan(0));
      }
      // Non-violet palettes are distinct from the defaults in both modes.
      for (final accent in _palettes.where(
        (p) => p != OmniAccentPalette.violet,
      )) {
        final darkPalette = OmniTheme.paletteFor(
          accent,
          brightness: Brightness.dark,
        );
        final lightPalette = OmniTheme.paletteFor(
          accent,
          brightness: Brightness.light,
        );
        expect(darkPalette, isNot(same(OmniPalette.dark)));
        expect(lightPalette, isNot(same(OmniPalette.light)));
        expect(
          darkPalette.heroGradientStart,
          isNot(OmniPalette.dark.heroGradientStart),
        );
        expect(
          lightPalette.heroGradientStart,
          isNot(OmniPalette.light.heroGradientStart),
        );
      }
    });

    test(
      'OmniPalette copyWith and lerp carry accent metadata and new tokens',
      () {
        final amber = OmniPalette.dark.copyWith(
          accent: OmniAccentPalette.amber,
          ambientTertiaryGlow: const Color(0x26FFC857),
          surfaceTint: const Color(0x1FFFC857),
        );
        expect(amber.accent, OmniAccentPalette.amber);
        expect(amber.ambientTertiaryGlow, const Color(0x26FFC857));
        expect(amber.surfaceTint, const Color(0x1FFFC857));
        // Unrelated tokens are preserved by copyWith.
        expect(amber.focusRing, OmniPalette.dark.focusRing);
        expect(amber.ratingStar, OmniPalette.dark.ratingStar);

        final early = OmniPalette.dark.lerp(amber, 0.25);
        expect(early.accent, OmniAccentPalette.violet);
        expect(
          early.ambientTertiaryGlow,
          isNot(OmniPalette.dark.ambientTertiaryGlow),
        );
        final mid = OmniPalette.dark.lerp(amber, 0.5);
        expect(mid.accent, OmniAccentPalette.amber);
        final late = OmniPalette.dark.lerp(amber, 0.8);
        expect(late.accent, OmniAccentPalette.amber);
        expect(OmniPalette.dark.lerp(null, 0.5), same(OmniPalette.dark));
      },
    );
  });

  group('Accent palettes accessibility (WCAG AA)', () {
    test('all accents pass AA contrast in dark and light themes', () {
      for (final accent in _palettes) {
        for (final (modeName, theme) in <(String, ThemeData)>[
          ('dark', OmniTheme.dark(accent: accent)),
          ('light', OmniTheme.light(accent: accent)),
        ]) {
          final name = '${accent.name}/$modeName';
          final scheme = theme.colorScheme;
          final palette = theme.extension<OmniPalette>()!;
          expect(palette.accent, accent, reason: name);
          expect(
            scheme.brightness,
            modeName == 'dark' ? Brightness.dark : Brightness.light,
            reason: name,
          );

          // Component themes stay wired to the accent roles.
          expect(
            theme.radioTheme.fillColor!.resolve(<WidgetState>{
              WidgetState.selected,
            }),
            scheme.primary,
            reason: name,
          );
          expect(
            theme.switchTheme.trackColor!.resolve(<WidgetState>{
              WidgetState.selected,
            }),
            scheme.primary,
            reason: name,
          );
          expect(
            theme.sliderTheme.activeTrackColor,
            scheme.primary,
            reason: name,
          );
          expect(
            theme.progressIndicatorTheme.color,
            scheme.primary,
            reason: name,
          );
          expect(
            theme.navigationRailTheme.selectedLabelTextStyle?.color,
            scheme.primary,
            reason: name,
          );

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

          // Primary action gradient keeps onPrimary readable on both stops.
          final gradient = OmniTheme.buttonGradient(scheme);
          expect(gradient.colors, hasLength(2), reason: name);
          expect(gradient.colors.first, scheme.primary, reason: name);
          for (final stop in gradient.colors) {
            _expectContrast(
              scheme.onPrimary,
              stop,
              4.5,
              '$name onPrimary/buttonGradient',
            );
          }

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
          // Hero text sits on the hero gradient in both themes.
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

          // Artwork badges are dark glass over unknown posters: worst case is
          // a white poster showing through the translucent badge.
          final badgeOverWhite = Color.alphaBlend(
            palette.badgeBackground,
            Colors.white,
          );
          expect(
            palette.badgeBackground.a,
            closeTo(0.72, 0.01),
            reason: '$name badgeBackground stays 72% black',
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
      }
    });

    test('primary accents are unique across dark and light schemes', () {
      for (final builder in <ThemeData Function(OmniAccentPalette)>[
        (accent) => OmniTheme.dark(accent: accent),
        (accent) => OmniTheme.light(accent: accent),
      ]) {
        final primaries = _palettes
            .map((accent) => builder(accent).colorScheme.primary)
            .toList(growable: false);
        expect(primaries.toSet(), hasLength(_palettes.length));
      }
    });
  });

  group('ThemeController accent persistence', () {
    test('persists, restores and notifies on accent changes', () async {
      SharedPreferences.setMockInitialValues(<String, Object>{});
      final prefs = await SharedPreferences.getInstance();
      final controller = ThemeController(preferences: prefs);
      addTearDown(controller.dispose);
      await controller.init();
      expect(controller.accent, OmniAccentPalette.violet);

      var notifications = 0;
      controller.addListener(() => notifications++);
      await controller.setAccent(OmniAccentPalette.crimson);
      expect(controller.accent, OmniAccentPalette.crimson);
      expect(notifications, 1);
      expect(
        prefs.getString(ThemeController.accentStorageKey),
        OmniAccentPalette.crimson.name,
      );
      // Setting the same accent is a no-op.
      await controller.setAccent(OmniAccentPalette.crimson);
      expect(notifications, 1);

      final restored = ThemeController(preferences: prefs);
      addTearDown(restored.dispose);
      await restored.init();
      expect(restored.accent, OmniAccentPalette.crimson);

      // Theme mode persistence continues to work alongside the accent.
      await controller.setPreference(AppThemePreference.light);
      final restoredMode = ThemeController(preferences: prefs);
      addTearDown(restoredMode.dispose);
      await restoredMode.init();
      expect(restoredMode.preference, AppThemePreference.light);
      expect(restoredMode.accent, OmniAccentPalette.crimson);
      expect(restoredMode.themeMode, ThemeMode.light);
    });

    test(
      'loads a stored accent and falls back to violet on unknown data',
      () async {
        SharedPreferences.setMockInitialValues(<String, Object>{
          ThemeController.accentStorageKey: 'ocean',
        });
        final prefs = await SharedPreferences.getInstance();
        final loaded = ThemeController(preferences: prefs);
        addTearDown(loaded.dispose);
        await loaded.init();
        expect(loaded.accent, OmniAccentPalette.ocean);

        SharedPreferences.setMockInitialValues(<String, Object>{
          ThemeController.accentStorageKey: 'neon',
        });
        final unknownPrefs = await SharedPreferences.getInstance();
        final fallback = ThemeController(preferences: unknownPrefs);
        addTearDown(fallback.dispose);
        await fallback.init();
        expect(fallback.accent, OmniAccentPalette.violet);

        // Unreadable value type must not break theme loading.
        SharedPreferences.setMockInitialValues(<String, Object>{
          ThemeController.accentStorageKey: 42,
        });
        final corruptPrefs = await SharedPreferences.getInstance();
        final corrupt = ThemeController(preferences: corruptPrefs);
        addTearDown(corrupt.dispose);
        await corrupt.init();
        expect(corrupt.accent, OmniAccentPalette.violet);
      },
    );

    test(
      'works in memory without preferences and honors initial values',
      () async {
        final controller = ThemeController(
          initial: AppThemePreference.light,
          initialAccent: OmniAccentPalette.amber,
        );
        addTearDown(controller.dispose);
        expect(controller.preference, AppThemePreference.light);
        expect(controller.accent, OmniAccentPalette.amber);
        await controller.init();
        expect(controller.accent, OmniAccentPalette.amber);

        var notified = 0;
        controller.addListener(() => notified++);
        await controller.setAccent(OmniAccentPalette.emerald);
        expect(controller.accent, OmniAccentPalette.emerald);
        expect(notified, 1);
      },
    );
  });

  group('Theme integration', () {
    testWidgets(
      'ThemeController drives MaterialApp accents in dark and light',
      (tester) async {
        final controller = ThemeController();
        addTearDown(controller.dispose);
        late ColorScheme seenScheme;
        late OmniPalette seenPalette;
        late Brightness seenBrightness;

        await tester.pumpWidget(
          AnimatedBuilder(
            animation: controller,
            builder: (context, _) => MaterialApp(
              theme: OmniTheme.light(accent: controller.accent),
              darkTheme: OmniTheme.dark(accent: controller.accent),
              themeMode: controller.themeMode,
              home: Builder(
                builder: (context) {
                  seenScheme = Theme.of(context).colorScheme;
                  seenPalette = OmniTheme.paletteOf(context);
                  seenBrightness = Theme.of(context).brightness;
                  return const Scaffold(body: SizedBox.shrink());
                },
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(seenBrightness, Brightness.dark);
        expect(seenScheme.primary, const Color(0xFFA48BFF));
        expect(seenPalette.accent, OmniAccentPalette.violet);

        await controller.setAccent(OmniAccentPalette.emerald);
        await tester.pumpAndSettle();
        expect(seenBrightness, Brightness.dark);
        expect(seenScheme.primary, const Color(0xFF6EE7B7));
        expect(seenPalette.accent, OmniAccentPalette.emerald);
        expect(seenPalette.focusRing, const Color(0xFF8FF0C7));

        await controller.setPreference(AppThemePreference.light);
        await tester.pumpAndSettle();
        expect(seenBrightness, Brightness.light);
        expect(seenScheme.primary, const Color(0xFF006B4F));
        expect(seenPalette.accent, OmniAccentPalette.emerald);

        await controller.setAccent(OmniAccentPalette.amber);
        await tester.pumpAndSettle();
        expect(seenScheme.primary, const Color(0xFF7A4E00));
        expect(seenPalette.accent, OmniAccentPalette.amber);
      },
    );

    testWidgets('ambient background reacts to the accent palette', (
      tester,
    ) async {
      for (final accent in _palettes) {
        for (final theme in <ThemeData>[
          OmniTheme.dark(accent: accent),
          OmniTheme.light(accent: accent),
        ]) {
          await tester.pumpWidget(
            MaterialApp(
              theme: theme,
              home: const OmniAmbientBackground(
                child: Scaffold(
                  backgroundColor: Colors.transparent,
                  body: SizedBox.expand(),
                ),
              ),
            ),
          );
          await tester.pump();
          expect(tester.takeException(), isNull, reason: accent.name);
          expect(find.byType(OmniAmbientBackground), findsOneWidget);
        }
      }
      // glowStrength 0 still renders the base gradient.
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(accent: OmniAccentPalette.ocean),
          home: const OmniAmbientBackground(
            glowStrength: 0,
            child: SizedBox.expand(),
          ),
        ),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
    });

    testWidgets('all accent themes render core Material components', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 1.0;
      tester.view.physicalSize = const Size(800, 1600);
      addTearDown(tester.view.resetDevicePixelRatio);
      addTearDown(tester.view.resetPhysicalSize);

      for (final accent in _palettes) {
        for (final (modeName, theme) in <(String, ThemeData)>[
          ('dark', OmniTheme.dark(accent: accent)),
          ('light', OmniTheme.light(accent: accent)),
        ]) {
          await tester.pumpWidget(
            MaterialApp(
              theme: theme,
              home: Scaffold(
                body: SingleChildScrollView(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Card(
                        child: Padding(
                          padding: const EdgeInsets.all(12),
                          child: Text('Карточка ${accent.label} $modeName'),
                        ),
                      ),
                      const SizedBox(height: 8),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          FilledButton(
                            onPressed: () {},
                            child: const Text('Смотреть'),
                          ),
                          OutlinedButton(
                            onPressed: () {},
                            child: const Text('Трейлер'),
                          ),
                          TextButton(
                            onPressed: () {},
                            child: const Text('Подробнее'),
                          ),
                          IconButton(
                            onPressed: () {},
                            icon: const Icon(Icons.favorite_border),
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: [
                          ChoiceChip(
                            label: const Text('Все'),
                            selected: true,
                            onSelected: (_) {},
                          ),
                          FilterChip(
                            label: const Text('1080p'),
                            selected: false,
                            onSelected: (_) {},
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      const SizedBox(
                        width: 320,
                        child: TextField(
                          decoration: InputDecoration(
                            labelText: 'Поиск',
                            hintText: 'Название',
                          ),
                        ),
                      ),
                      const SizedBox(
                        width: 320,
                        child: Slider(value: 0.4, onChanged: null),
                      ),
                      Wrap(
                        spacing: 12,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          const Switch(value: true, onChanged: null),
                          const Checkbox(value: true, onChanged: null),
                          SegmentedButton<int>(
                            segments: const <ButtonSegment<int>>[
                              ButtonSegment<int>(
                                value: 1,
                                label: Text('Серии'),
                              ),
                              ButtonSegment<int>(
                                value: 2,
                                label: Text('Фильмы'),
                              ),
                            ],
                            selected: const <int>{1},
                            onSelectionChanged: (_) {},
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      const SizedBox(
                        width: 320,
                        child: LinearProgressIndicator(value: 0.4),
                      ),
                      const SizedBox(height: 12),
                      Tooltip(
                        message: 'Подсказка',
                        child: OutlinedButton(
                          onPressed: () {},
                          child: const Text('Наведите'),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          );
          await tester.pump(const Duration(milliseconds: 200));
          expect(
            tester.takeException(),
            isNull,
            reason: '${accent.name}/$modeName render',
          );
        }
      }
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });

    testWidgets('OmniCinemaApp passes ThemeController accent to its themes', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues(<String, Object>{});
      final prefs = await SharedPreferences.getInstance();
      final vpn = VpnController(
        platform: _FakeVpnPlatform(),
        store: _MemoryVpnStore(),
      );
      await vpn.init();
      final account = AccountController(
        client: PocketBaseClient(
          client: MockClient(
            (_) async => http.Response(
              '{"items":[]}',
              200,
              headers: <String, String>{
                'content-type': 'application/json; charset=utf-8',
              },
            ),
          ),
          baseUrl: 'https://pb.example',
        ),
        preferences: prefs,
      );
      await account.init();
      final service = UpdateService(
        client: MockClient((_) async => http.Response('{}', 404)),
        currentVersion: AppVersion.parse('0.1.0', build: 1),
        requireSignature: false,
        manifestUrls: const <String>[],
        mirrorTemplates: const <String>[],
        installer: _FakeInstaller(),
        platformKey: 'android',
      );
      final updates = UpdateController(service: service);
      final theme = ThemeController();
      addTearDown(theme.dispose);
      addTearDown(vpn.dispose);
      addTearDown(account.dispose);

      await tester.pumpWidget(
        OmniCinemaApp(
          updateController: updates,
          vpnController: vpn,
          accountController: account,
          themeController: theme,
          isTvOverride: true,
        ),
      );
      await tester.pumpAndSettle();

      MaterialApp app() => tester.widget<MaterialApp>(find.byType(MaterialApp));
      expect(app().themeMode, ThemeMode.dark);
      expect(app().theme!.colorScheme.primary, const Color(0xFF5B43E0));
      expect(app().darkTheme!.colorScheme.primary, const Color(0xFFA48BFF));
      expect(
        app().darkTheme!.extension<OmniPalette>()!.accent,
        OmniAccentPalette.violet,
      );

      await theme.setAccent(OmniAccentPalette.ocean);
      await tester.pumpAndSettle();
      expect(app().theme!.colorScheme.primary, const Color(0xFF0B5FA5));
      expect(app().darkTheme!.colorScheme.primary, const Color(0xFF7CC7FF));
      expect(
        app().darkTheme!.extension<OmniPalette>()!.accent,
        OmniAccentPalette.ocean,
      );
      expect(
        OmniTheme.paletteOf(tester.element(find.byType(Scaffold).first)).accent,
        OmniAccentPalette.ocean,
      );

      await theme.setPreference(AppThemePreference.light);
      await tester.pumpAndSettle();
      expect(app().themeMode, ThemeMode.light);
    });
  });
}

class _FakeInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => true;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async =>
      '${Directory.systemTemp.path}${Platform.pathSeparator}omnicinema-update-${asset.fileName}';

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    return const InstallResult(installed: true, message: 'тест');
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    return const InstallResult(
      installed: true,
      openedLink: true,
      message: 'тест',
    );
  }
}

class _MemoryVpnStore implements VpnConfigStore {
  String? _value;

  @override
  Future<String?> read() async => _value;

  @override
  Future<void> write(String value) async {
    _value = value;
  }

  @override
  Future<void> delete() async {
    _value = null;
  }
}

class _FakeVpnPlatform implements VpnPlatform {
  VpnState _state = VpnState.disconnected;

  @override
  Future<VpnCapabilities> capabilities() async => const VpnCapabilities(
    supported: true,
    engineReady: true,
    platform: 'android',
    engine: 'sing-box libbox (тест)',
    engineVersion: 'тест',
  );

  @override
  Future<VpnState> status() async => _state;

  @override
  Future<String?> lastError() async => null;

  @override
  Future<bool> prepare() async => true;

  @override
  Future<void> connect(VpnConfig config) async {
    _state = VpnState.connected;
  }

  @override
  Future<void> disconnect() async {
    _state = VpnState.disconnected;
  }
}
