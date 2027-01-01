import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/theme.dart';

const _prefs = PlaybackPreferences(
  preferredStudio: 'Дубляж',
  preferredQuality: '1080p',
  autoSkipIntro: true,
  stillWatchingEnabled: false,
  stillWatchingMinutes: 90,
  stillWatchingEpisodes: 3,
  afrEnabled: true,
  audioPassthrough: true,
  subtitleFontSize: 36,
  subtitleBackgroundOpacity: 0.75,
  videoFit: VideoFitMode.cover,
  subtitlePosition: 20,
  subtitleOutline: 2,
  audioDelayMs: -150,
  subtitleDelayMs: 250,
  scrobblingEnabled: false,
  smartDownloadsEnabled: true,
  miniPlayerEnabled: false,
  decoderMode: VideoDecoderMode.hardware,
  lowMemoryMode: true,
  posterCacheLimitMb: 512,
);

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('library playback preferences export/import', () {
    late AppDatabase sourceDb;
    late LibraryRepository source;
    late AppDatabase targetDb;
    late LibraryRepository target;

    setUp(() async {
      sourceDb = openMemoryDatabase();
      source = LibraryRepository(sourceDb);
      targetDb = openMemoryDatabase();
      target = LibraryRepository(targetDb);
      await source.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
    });

    tearDown(() async {
      await sourceDb.close();
      await targetDb.close();
    });

    test(
      'exportLibrary embeds playback_preferences only when non-empty',
      () async {
        final withoutArg = await source.exportLibrary('standard');
        final decodedWithout = jsonDecode(withoutArg) as Map<String, dynamic>;
        expect(decodedWithout.containsKey('playback_preferences'), isFalse);

        final empty = await source.exportLibrary(
          'standard',
          playbackPreferences: const <String, dynamic>{},
        );
        final decodedEmpty = jsonDecode(empty) as Map<String, dynamic>;
        expect(decodedEmpty.containsKey('playback_preferences'), isFalse);

        final withPrefs = await source.exportLibrary(
          'standard',
          playbackPreferences: _prefs.toJson(),
        );
        final decoded = jsonDecode(withPrefs) as Map<String, dynamic>;
        expect(decoded['format'], 1);
        expect(
          decoded['playback_preferences'],
          equals(<String, dynamic>{..._prefs.toJson()}),
        );
        final section = decoded['playback_preferences'] as Map<String, dynamic>;
        expect(section['preferred_studio'], 'Дубляж');
        expect(section['video_fit'], 'cover');
        expect(section['decoder_mode'], 'hardware');
      },
    );

    test(
      'exportLibrary omits oversized playback_preferences without failing',
      () async {
        final raw = await source.exportLibrary(
          'standard',
          playbackPreferences: <String, dynamic>{
            'preferred_studio': 'x' * (LibraryRepository.maxExportBytes + 1024),
          },
        );
        final decoded = jsonDecode(raw) as Map<String, dynamic>;
        expect(decoded['format'], 1);
        expect(decoded.containsKey('playback_preferences'), isFalse);
        expect(decoded['watch_progress'], hasLength(1));
      },
    );

    test(
      'importLibrary returns playback_preferences and round-trips',
      () async {
        final raw = await source.exportLibrary(
          'standard',
          playbackPreferences: _prefs.toJson(),
        );
        final result = await target.importLibrary('standard', raw);
        expect(result.importedProgress, 1);
        expect(result.playbackPreferences, isNotNull);
        final restored = PlaybackPreferences.fromJson(
          result.playbackPreferences,
        );
        expect(restored, equals(_prefs));
        expect(restored.toJson(), equals(_prefs.toJson()));

        final replaced = await target.importLibrary(
          'standard',
          raw,
          importMode: LibraryRepository.importModeReplace,
        );
        expect(replaced.playbackPreferences, isNotNull);
        expect(
          PlaybackPreferences.fromJson(replaced.playbackPreferences),
          equals(_prefs),
        );
      },
    );

    test('importLibrary returns null when section is absent or null', () async {
      final absent = await target.importLibrary(
        'standard',
        jsonEncode({'format': 1, 'profile': 'standard'}),
      );
      expect(absent.playbackPreferences, isNull);

      final explicitNull = await target.importLibrary(
        'standard',
        jsonEncode({
          'format': 1,
          'profile': 'standard',
          'playback_preferences': null,
        }),
      );
      expect(explicitNull.playbackPreferences, isNull);
    });

    test(
      'importLibrary rejects malformed or oversized playback_preferences',
      () async {
        for (final bad in <Object>['строка', 42, <Object?>[]]) {
          await expectLater(
            () => target.importLibrary(
              'standard',
              jsonEncode({
                'format': 1,
                'profile': 'standard',
                'playback_preferences': bad,
              }),
            ),
            throwsA(
              isA<FormatException>().having(
                (e) => e.message,
                'message',
                'Поле playback_preferences должно быть объектом',
              ),
            ),
          );
        }

        await expectLater(
          () => target.importLibrary(
            'standard',
            jsonEncode({
              'format': 1,
              'profile': 'standard',
              'playback_preferences': <String, dynamic>{
                'preferred_studio':
                    'x' * (LibraryRepository.maxPlaybackPreferencesBytes + 1),
              },
            }),
          ),
          throwsA(
            isA<FormatException>().having(
              (e) => e.message,
              'message',
              'Секция playback_preferences слишком большая',
            ),
          ),
        );

        // Structural violation must import nothing.
        await expectLater(
          () => target.importLibrary(
            'standard',
            jsonEncode({
              'format': 1,
              'profile': 'standard',
              'watch_progress': [
                {
                  'media_id': 'yts:1',
                  'title': 'Матрица',
                  'position_ms': 5000,
                  'duration_ms': 60000,
                  'updated_at': 100,
                },
              ],
              'playback_preferences': 'oops',
            }),
          ),
          throwsA(isA<FormatException>()),
        );
        expect(await target.getProgress('standard', 'yts:1'), isNull);
      },
    );
  });

  group('LibraryScreen playback preferences', () {
    testWidgets('export embeds store prefs and import applies them', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(900, 800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final store = MemoryPlaybackPreferencesStore(_prefs);

      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            playbackPreferencesStore: store,
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Export embeds the store's playback preferences.
      await tester.tap(find.byKey(const ValueKey('library-export-button')));
      await tester.pumpAndSettle();
      expect(find.text('Экспорт библиотеки'), findsOneWidget);
      final exportedText = tester
          .widget<SelectableText>(
            find.byKey(const ValueKey('library-export-json')),
          )
          .data!;
      final decoded = jsonDecode(exportedText) as Map<String, dynamic>;
      expect(decoded['playback_preferences'], equals(_prefs.toJson()));
      await tester.tap(find.text('Закрыть'));
      await tester.pumpAndSettle();

      // Import replaces the store with the dump's playback preferences.
      const imported = PlaybackPreferences(
        preferredStudio: 'Оригинал',
        preferredQuality: '720p',
        autoSkipIntro: true,
        videoFit: VideoFitMode.fill,
        decoderMode: VideoDecoderMode.software,
        posterCacheLimitMb: 128,
      );
      final payload = jsonEncode({
        'format': 1,
        'profile': 'standard',
        'watch_progress': <Object?>[],
        'bookmarks': <Object?>[],
        'settings': <Object?>[],
        'playback_preferences': imported.toJson(),
      });
      await tester.tap(find.byKey(const ValueKey('library-import-button')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const ValueKey('library-import-field')),
        payload,
      );
      await tester.tap(find.byKey(const ValueKey('library-import-submit')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Импорт завершён'), findsOneWidget);
      expect(
        find.textContaining('Настройки воспроизведения применены.'),
        findsOneWidget,
      );
      expect(await store.load(), equals(imported));
    });
  });
}
