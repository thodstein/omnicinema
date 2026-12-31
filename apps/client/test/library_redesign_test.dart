import 'dart:convert';

import 'package:drift/drift.dart' show Value, driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/ui/collections_screen.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/theme.dart';

const _matrix = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
  posterUrl: 'https://img.example/matrix.jpg',
  genres: ['Фантастика'],
);

const _dune = MediaCard(
  id: 'tmdb:438631',
  mediaType: 'movie',
  category: 'movies',
  title: 'Дюна',
  year: 2021,
  posterUrl: 'https://img.example/dune.jpg',
);

/// Repository that fails the first N reads to exercise error/retry states.
class _FlakyLibraryRepository extends LibraryRepository {
  _FlakyLibraryRepository(
    super.db, {
    this.failCollections = 0,
    this.failRecent = 0,
  });

  int failCollections;
  int failRecent;

  @override
  Future<List<CollectionRecord>> listCollections(String profileType) {
    if (failCollections > 0) {
      failCollections--;
      return Future<List<CollectionRecord>>.error(
        StateError('Хранилище коллекций недоступно'),
      );
    }
    return super.listCollections(profileType);
  }

  @override
  Future<List<WatchProgressData>> recentProgress(
    String profile, {
    int limit = 20,
    int minPositionMs = 1000,
  }) {
    if (failRecent > 0) {
      failRecent--;
      return Future<List<WatchProgressData>>.error(
        StateError('Хранилище недоступно'),
      );
    }
    return super.recentProgress(
      profile,
      limit: limit,
      minPositionMs: minPositionMs,
    );
  }
}

void _useSurface(WidgetTester tester, Size size) {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = size;
  addTearDown(tester.view.reset);
}

Future<void> _pumpLibrary(
  WidgetTester tester,
  LibraryRepository repo, {
  String profileType = 'standard',
  Future<void> Function(MediaCard card, int season, int episode)? onOpenCard,
  ThemeData? theme,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? OmniTheme.dark(),
      home: LibraryScreen(
        library: repo,
        profileType: profileType,
        onOpenCard: onOpenCard ?? (_, _, _) async {},
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Future<void> _pumpCollections(
  WidgetTester tester,
  LibraryRepository repo, {
  String profileType = 'standard',
  Future<void> Function(MediaCard card, int season, int episode)? onOpenCard,
  ThemeData? theme,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? OmniTheme.dark(),
      home: CollectionsScreen(
        library: repo,
        profileType: profileType,
        onOpenCard: onOpenCard ?? (_, _, _) async {},
      ),
    ),
  );
  await tester.pumpAndSettle();
}

double _titleY(WidgetTester tester, String title) =>
    tester.getTopLeft(find.text(title)).dy;

/// Taps a mode segment, scrolling the horizontally scrollable selector first
/// (segments may be off-screen on narrow layouts).
Future<void> _tapMode(WidgetTester tester, String label) async {
  final finder = find.text(label);
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  group('LibraryScreen redesign', () {
    testWidgets('shows header, summary, modes and switches tabs', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        mediaType: 'movie',
        posterUrl: 'https://img.example/matrix.jpg',
        positionMs: 300000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'tmdb:438631',
        title: 'Дюна',
        mediaType: 'series',
        episodeKey: 's1e1',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        mediaType: 'movie',
        posterUrl: 'https://img.example/matrix.jpg',
        year: 1999,
        listType: LibraryRepository.listFavorite,
      );
      await repo.setBookmarkStatus(
        'standard',
        'yts:1',
        LibraryRepository.statusWatching,
        title: 'Матрица',
        mediaType: 'movie',
        listType: LibraryRepository.listFavorite,
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:3',
        title: 'На потом',
        listType: LibraryRepository.listWatchlist,
      );
      await repo.setBookmarkStatus(
        'standard',
        'yts:3',
        LibraryRepository.statusPlanned,
        title: 'На потом',
      );

      await _pumpLibrary(tester, repo);

      // Glass header: eyebrow, title, summary with plurals.
      expect(find.text('Моя библиотека'), findsOneWidget);
      expect(find.text('БИБЛИОТЕКА'), findsOneWidget);
      expect(find.byKey(const ValueKey('library-summary')), findsOneWidget);
      expect(
        find.text('В библиотеке: 3 тайтла • 2 в процессе'),
        findsOneWidget,
      );
      // Mode selector labels with counters.
      expect(find.text('Продолжить (2)'), findsOneWidget);
      expect(find.text('История (2)'), findsOneWidget);
      expect(find.text('Избранное (1)'), findsOneWidget);
      expect(find.text('Позже (1)'), findsOneWidget);
      expect(find.text('Статусы (2)'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('library-mode-segmented')),
        findsOneWidget,
      );

      // Continue tab uses the redesigned glass rows with stable keys.
      expect(
        find.byKey(const ValueKey('library-progress-standard|yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(
          const ValueKey('library-progress-standard|tmdb:438631|s1e1'),
        ),
        findsOneWidget,
      );
      expect(find.text('Матрица'), findsOneWidget);
      expect(find.textContaining('Осталось 05:00'), findsOneWidget);
      expect(find.byTooltip('Удалить из истории'), findsNWidgets(2));

      // History tab shows "Просмотрено N%".
      await _tapMode(tester, 'История (2)');
      expect(find.textContaining('Просмотрено 50%'), findsOneWidget);
      expect(find.textContaining('Просмотрено 20%'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('library-progress-standard|yts:1')),
        findsOneWidget,
      );

      // Favorites tab keeps bookmark key, status badge and status menu.
      await _tapMode(tester, 'Избранное (1)');
      expect(
        find.byKey(const ValueKey('library-bookmark-standard|yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('library-status-badge-standard|yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('library-status-menu-standard|yts:1')),
        findsOneWidget,
      );
      expect(find.text('Смотрю'), findsOneWidget);
      expect(find.text('Матрица'), findsOneWidget);

      // Watch later tab.
      await _tapMode(tester, 'Позже (1)');
      expect(find.text('На потом'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('library-bookmark-standard|yts:3')),
        findsOneWidget,
      );

      // Statuses tab keeps filter chips with all statuses.
      await _tapMode(tester, 'Статусы (2)');
      expect(
        find.byKey(const ValueKey('library-status-filter-all')),
        findsOneWidget,
      );
      for (final status in LibraryRepository.statusValues) {
        expect(
          find.byKey(ValueKey('library-status-filter-$status')),
          findsOneWidget,
        );
      }
      expect(find.text('Все (2)'), findsOneWidget);
      expect(find.text('Матрица'), findsOneWidget);
      expect(find.text('На потом'), findsOneWidget);
    });

    testWidgets('search filters, sort reorders and empty search resets', (
      tester,
    ) async {
      _useSurface(tester, const Size(800, 1000));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Ёжик в тумане',
        mediaType: 'movie',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:2',
        title: 'Матрица',
        mediaType: 'movie',
        positionMs: 300000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(3000),
      );
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:3',
        title: 'Аватар',
        mediaType: 'movie',
        positionMs: 60000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(2000),
      );

      await _pumpLibrary(tester, repo);

      // Newest first by default.
      expect(_titleY(tester, 'Матрица'), lessThan(_titleY(tester, 'Аватар')));
      expect(
        _titleY(tester, 'Аватар'),
        lessThan(_titleY(tester, 'Ёжик в тумане')),
      );

      // Sort by title (ё → е), then back to newest.
      await tester.tap(find.byKey(const ValueKey('library-sort-menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('По названию'));
      await tester.pumpAndSettle();
      expect(
        _titleY(tester, 'Аватар'),
        lessThan(_titleY(tester, 'Ёжик в тумане')),
      );
      expect(
        _titleY(tester, 'Ёжик в тумане'),
        lessThan(_titleY(tester, 'Матрица')),
      );
      await tester.tap(find.byKey(const ValueKey('library-sort-menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Сначала новые'));
      await tester.pumpAndSettle();
      expect(_titleY(tester, 'Матрица'), lessThan(_titleY(tester, 'Аватар')));

      // Search normalizes ё → е and keeps only matching rows.
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'ежик',
      );
      await tester.pumpAndSettle();
      expect(find.text('Ёжик в тумане'), findsOneWidget);
      expect(find.text('Матрица'), findsNothing);

      // No matches: exact empty-search title + reset action.
      await tester.enterText(
        find.byKey(const ValueKey('library-search-field')),
        'нет такого',
      );
      await tester.pumpAndSettle();
      expect(find.text('Ничего не найдено по запросу'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('library-search-reset-empty')),
      );
      await tester.pumpAndSettle();
      expect(find.text('Матрица'), findsOneWidget);
      expect(
        tester
            .widget<TextField>(
              find.byKey(const ValueKey('library-search-field')),
            )
            .controller!
            .text,
        isEmpty,
      );
    });

    testWidgets('changes status via menu, removes bookmark and progress', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Серия для продолжения',
        mediaType: 'series',
        episodeKey: 's1e2',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:2',
        title: 'Любимый фильм',
        listType: LibraryRepository.listFavorite,
      );

      await _pumpLibrary(tester, repo);
      await _tapMode(tester, 'Избранное (1)');

      await tester.tap(
        find.byKey(const ValueKey('library-status-menu-standard|yts:2')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('В планах').last);
      await tester.pumpAndSettle();
      expect(
        (await repo.getBookmark('standard', 'yts:2'))!.status,
        LibraryRepository.statusPlanned,
      );
      expect(
        find.byKey(const ValueKey('library-status-badge-standard|yts:2')),
        findsOneWidget,
      );
      expect(find.text('В планах'), findsOneWidget);

      await tester.tap(find.byTooltip('Убрать из списка'));
      await tester.pumpAndSettle();
      expect(await repo.getBookmark('standard', 'yts:2'), isNull);
      expect(find.text('В избранном пока пусто'), findsOneWidget);

      // Continue tab: remove button with the exact tooltip clears progress.
      await _tapMode(tester, 'Продолжить (1)');
      expect(find.byTooltip('Удалить из истории'), findsOneWidget);
      final progressKey = LibraryRepository.progressKey(
        'standard',
        'yts:1',
        's1e2',
      );
      expect(
        find.byKey(ValueKey('library-progress-$progressKey')),
        findsOneWidget,
      );
      await tester.tap(
        find.byKey(ValueKey('library-progress-remove-$progressKey')),
      );
      await tester.pumpAndSettle();
      expect(
        await repo.getProgress('standard', 'yts:1', episodeKey: 's1e2'),
        isNull,
      );
      expect(find.text('Нет незавершённых просмотров'), findsOneWidget);
    });

    testWidgets('export/import dialogs keep keys and report collections', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        positionMs: 90000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      final collection = await repo.createCollection(
        'standard',
        'Классика',
        nowMs: 1000,
      );
      await repo.addToCollection(
        'standard',
        collection.id,
        _matrix,
        nowMs: 1100,
      );

      await _pumpLibrary(tester, repo);

      await tester.tap(find.byKey(const ValueKey('library-export-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('library-export-dialog')),
        findsOneWidget,
      );
      expect(find.text('Экспорт библиотеки'), findsOneWidget);
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('library-export-summary')))
            .data,
        contains('коллекций: 1'),
      );
      final exportedText = tester
          .widget<SelectableText>(
            find.byKey(const ValueKey('library-export-json')),
          )
          .data!;
      final decoded = jsonDecode(exportedText) as Map<String, dynamic>;
      expect(decoded['collections'], hasLength(1));
      expect(
        find.byKey(const ValueKey('library-copy-json-button')),
        findsOneWidget,
      );
      await tester.tap(find.text('Закрыть'));
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const ValueKey('library-import-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('library-import-dialog')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('library-import-mode-segmented')),
        findsOneWidget,
      );
      await tester.enterText(
        find.byKey(const ValueKey('library-import-field')),
        exportedText,
      );
      await tester.pumpAndSettle();
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('library-import-preview')))
            .data,
        contains('коллекций: 1'),
      );
      await tester.tap(find.text('Заменить'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Режим «Заменить»'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('library-import-submit')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Импорт завершён'), findsOneWidget);
      expect(await repo.listCollections('standard'), hasLength(1));
    });

    testWidgets('collections entry opens CollectionsScreen, hidden for kids', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);

      await _pumpLibrary(tester, repo);
      expect(
        find.byKey(const ValueKey('library-collections-button')),
        findsOneWidget,
      );
      expect(find.byTooltip('Коллекции'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('library-collections-button')),
      );
      await tester.pumpAndSettle();
      expect(find.byType(CollectionsScreen), findsOneWidget);
      expect(find.byKey(const ValueKey('collections-empty')), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey('collections-back-button')));
      await tester.pumpAndSettle();
      expect(find.byType(LibraryScreen), findsOneWidget);
      expect(find.text('Моя библиотека'), findsOneWidget);

      // Kids profile: collections/export/import and watch later are hidden.
      await repo.toggleBookmark(
        profileType: 'kids',
        mediaId: 'kids:1',
        title: 'Мультфильм',
        listType: LibraryRepository.listFavorite,
      );
      await _pumpLibrary(tester, repo, profileType: 'kids');
      expect(
        find.byKey(const ValueKey('library-collections-button')),
        findsNothing,
      );
      expect(find.byKey(const ValueKey('library-export-button')), findsNothing);
      expect(find.byKey(const ValueKey('library-import-button')), findsNothing);
      expect(find.textContaining('Позже ('), findsNothing);
      expect(find.text('Избранное (1)'), findsOneWidget);
      expect(find.text('Продолжить (0)'), findsOneWidget);
    });

    testWidgets('fits 320 px and resumes the saved episode', (tester) async {
      _useSurface(tester, const Size(320, 640));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Серия для продолжения',
        mediaType: 'series',
        episodeKey: 's1e2',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:2',
        title: 'Любимый фильм',
        listType: LibraryRepository.listFavorite,
      );
      await repo.toggleBookmark(
        profileType: 'standard',
        mediaId: 'yts:3',
        title: 'На потом',
        listType: LibraryRepository.listWatchlist,
      );

      MediaCard? openedCard;
      int? openedSeason;
      int? openedEpisode;
      await _pumpLibrary(
        tester,
        repo,
        onOpenCard: (card, season, episode) async {
          openedCard = card;
          openedSeason = season;
          openedEpisode = episode;
        },
      );
      expect(tester.takeException(), isNull);
      expect(find.text('Продолжить (1)'), findsOneWidget);
      expect(find.text('Серия для продолжения'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('library-progress-standard|yts:1|s1e2')),
        findsOneWidget,
      );

      await tester.tap(find.text('Серия для продолжения'));
      await tester.pumpAndSettle();
      expect(openedCard?.id, 'yts:1');
      expect(openedSeason, 1);
      expect(openedEpisode, 2);
      expect(tester.takeException(), isNull);

      await _tapMode(tester, 'Избранное (1)');
      expect(tester.takeException(), isNull);
      expect(find.text('Любимый фильм'), findsOneWidget);

      await _tapMode(tester, 'Статусы (0)');
      expect(tester.takeException(), isNull);
      expect(find.text('Статусы не заданы'), findsOneWidget);
    });

    testWidgets('shows error box and retries with a flaky repository', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = _FlakyLibraryRepository(db, failRecent: 1);
      await repo.saveProgress(
        profileType: 'standard',
        mediaId: 'yts:1',
        title: 'Матрица',
        positionMs: 120000,
        durationMs: 600000,
        updatedAt: DateTime.fromMillisecondsSinceEpoch(1000),
      );

      await _pumpLibrary(tester, repo);
      expect(
        find.byKey(const ValueKey('library-retry-button')),
        findsOneWidget,
      );
      expect(
        find.textContaining('Не удалось загрузить библиотеку'),
        findsOneWidget,
      );
      expect(find.text('Матрица'), findsNothing);

      await tester.tap(find.byKey(const ValueKey('library-retry-button')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('library-retry-button')), findsNothing);
      expect(find.text('Матрица'), findsOneWidget);
    });
  });

  group('CollectionsScreen', () {
    testWidgets('empty state, validation, creation and duplicate error', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);

      await _pumpCollections(tester, repo);
      expect(find.text('Коллекции'), findsOneWidget);
      expect(find.byKey(const ValueKey('collections-empty')), findsOneWidget);
      expect(find.text('Коллекций пока нет'), findsOneWidget);
      expect(find.text('Создать коллекцию'), findsOneWidget);

      // Open the create dialog and submit an empty name.
      await tester.tap(find.byKey(const ValueKey('collections-create-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collections-name-field')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('collections-create-submit')),
        findsOneWidget,
      );
      await tester.tap(find.byKey(const ValueKey('collections-create-submit')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('collections-error')), findsOneWidget);
      expect(
        find.text('Название коллекции не может быть пустым'),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('collections-name-field')),
        findsOneWidget,
      );

      // Valid name closes the dialog and reloads the list.
      await tester.enterText(
        find.byKey(const ValueKey('collections-name-field')),
        'Классика',
      );
      await tester.tap(find.byKey(const ValueKey('collections-create-submit')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collections-name-field')),
        findsNothing,
      );
      final records = await repo.listCollections('standard');
      expect(records, hasLength(1));
      expect(
        find.byKey(ValueKey('collection-card-${records.single.id}')),
        findsOneWidget,
      );
      expect(find.text('Классика'), findsOneWidget);
      expect(find.text('0 тайтлов'), findsOneWidget);
      expect(find.textContaining('Обновлено'), findsOneWidget);
      expect(find.byKey(const ValueKey('collections-empty')), findsNothing);
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('collections-summary')))
            .data,
        contains('Коллекций: 1'),
      );

      // Duplicate (case-insensitive) shows the Russian repository message.
      await tester.tap(find.byKey(const ValueKey('collections-create-button')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const ValueKey('collections-name-field')),
        'классика',
      );
      await tester.tap(find.byKey(const ValueKey('collections-create-submit')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('collections-error')), findsOneWidget);
      expect(find.textContaining('уже есть'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('collections-name-field')),
        findsOneWidget,
      );
      await tester.tap(find.byKey(const ValueKey('collections-cancel-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collections-name-field')),
        findsNothing,
      );
      expect(await repo.listCollections('standard'), hasLength(1));
    });

    testWidgets(
      'renames and deletes through the popup menu with confirmation',
      (tester) async {
        _useSurface(tester, const Size(900, 900));
        final db = openMemoryDatabase();
        addTearDown(db.close);
        final repo = LibraryRepository(db);
        final classic = await repo.createCollection(
          'standard',
          'Классика',
          nowMs: 1000,
        );
        final evening = await repo.createCollection(
          'standard',
          'На вечер',
          nowMs: 2000,
        );

        await _pumpCollections(tester, repo);
        expect(
          find.byKey(ValueKey('collection-card-${classic.id}')),
          findsOneWidget,
        );
        expect(
          find.byKey(ValueKey('collection-card-${evening.id}')),
          findsOneWidget,
        );

        // Rename prefilled with the current name.
        await tester.tap(find.byKey(ValueKey('collection-menu-${classic.id}')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(ValueKey('collection-rename-${classic.id}')),
          findsOneWidget,
        );
        await tester.tap(
          find.byKey(ValueKey('collection-rename-${classic.id}')),
        );
        await tester.pumpAndSettle();
        final renameField = find.byKey(
          const ValueKey('collections-rename-field'),
        );
        expect(renameField, findsOneWidget);
        expect(
          tester.widget<TextField>(renameField).controller!.text,
          'Классика',
        );
        await tester.enterText(renameField, 'Шедевры');
        await tester.tap(
          find.byKey(const ValueKey('collections-rename-submit')),
        );
        await tester.pumpAndSettle();
        expect(find.text('Шедевры'), findsOneWidget);
        expect(
          (await repo.listCollections('standard')).map((c) => c.name),
          contains('Шедевры'),
        );

        // Rename to a duplicate name keeps the dialog open with an error.
        await tester.tap(find.byKey(ValueKey('collection-menu-${evening.id}')));
        await tester.pumpAndSettle();
        await tester.tap(
          find.byKey(ValueKey('collection-rename-${evening.id}')),
        );
        await tester.pumpAndSettle();
        await tester.enterText(
          find.byKey(const ValueKey('collections-rename-field')),
          'Шедевры',
        );
        await tester.tap(
          find.byKey(const ValueKey('collections-rename-submit')),
        );
        await tester.pumpAndSettle();
        expect(find.byKey(const ValueKey('collections-error')), findsOneWidget);
        expect(find.textContaining('уже есть'), findsOneWidget);
        expect(
          find.byKey(const ValueKey('collections-rename-field')),
          findsOneWidget,
        );
        await tester.tap(
          find.byKey(const ValueKey('collections-cancel-button')),
        );
        await tester.pumpAndSettle();
        expect(
          (await repo.listCollections('standard')).map((c) => c.name),
          contains('На вечер'),
        );

        // Delete asks for confirmation; cancel keeps the collection.
        await tester.tap(find.byKey(ValueKey('collection-menu-${classic.id}')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(ValueKey('collection-delete-${classic.id}')),
          findsOneWidget,
        );
        await tester.tap(
          find.byKey(ValueKey('collection-delete-${classic.id}')),
        );
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('collection-delete-confirm')),
          findsOneWidget,
        );
        expect(find.text('Удалить коллекцию?'), findsOneWidget);
        expect(find.text('Удалить'), findsOneWidget);
        expect(find.text('Отмена'), findsOneWidget);
        await tester.tap(find.text('Отмена'));
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey('collection-delete-confirm')),
          findsNothing,
        );
        expect(find.text('Шедевры'), findsOneWidget);

        // Confirming removes the collection and its card.
        await tester.tap(find.byKey(ValueKey('collection-menu-${classic.id}')));
        await tester.pumpAndSettle();
        await tester.tap(
          find.byKey(ValueKey('collection-delete-${classic.id}')),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text('Удалить'));
        await tester.pumpAndSettle();
        expect(find.text('Шедевры'), findsNothing);
        expect(
          find.byKey(ValueKey('collection-card-${classic.id}')),
          findsNothing,
        );
        expect(await repo.listCollections('standard'), hasLength(1));
      },
    );

    testWidgets('detail shows items, opens cards, removes and falls back', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final collection = await repo.createCollection(
        'standard',
        'Классика',
        nowMs: 1000,
      );
      await repo.addToCollection(
        'standard',
        collection.id,
        _matrix,
        nowMs: 1100,
      );
      await repo.addToCollection('standard', collection.id, _dune, nowMs: 1200);
      // Corrupt snapshot: no MediaCard, but the title/poster columns remain.
      await db
          .into(db.collectionItems)
          .insert(
            CollectionItemsCompanion.insert(
              key: LibraryRepository.collectionItemKey(
                'standard',
                collection.id,
                'broken:1',
              ),
              profileType: 'standard',
              collectionId: collection.id,
              mediaId: 'broken:1',
              title: 'Повреждённый тайтл',
              mediaJson: const Value('{not json'),
              addedAt: 1300,
            ),
          );

      MediaCard? openedCard;
      int? openedSeason;
      int? openedEpisode;
      await _pumpCollections(
        tester,
        repo,
        onOpenCard: (card, season, episode) async {
          openedCard = card;
          openedSeason = season;
          openedEpisode = episode;
        },
      );
      await tester.tap(
        find.byKey(ValueKey('collection-card-${collection.id}')),
      );
      await tester.pumpAndSettle();

      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('collection-detail-title')))
            .data,
        'Классика',
      );
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('collection-detail-meta')))
            .data,
        contains('3 тайтла'),
      );
      expect(
        find.byKey(const ValueKey('collection-item-yts:1')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('collection-item-tmdb:438631')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('collection-item-broken:1')),
        findsOneWidget,
      );
      expect(find.text('Повреждённый тайтл'), findsOneWidget);
      expect(find.text('Нет данных'), findsOneWidget);

      // Tapping a playable item invokes onOpenCard with neutral season/episode.
      await tester.tap(find.byKey(const ValueKey('collection-item-yts:1')));
      await tester.pumpAndSettle();
      expect(openedCard?.id, 'yts:1');
      expect(openedSeason, 0);
      expect(openedEpisode, 0);

      // Remove items until the collection is empty.
      await tester.tap(
        find.byKey(const ValueKey('collection-item-remove-tmdb:438631')),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collection-item-tmdb:438631')),
        findsNothing,
      );
      expect(
        await repo.listCollectionItems('standard', collection.id),
        hasLength(2),
      );
      await tester.tap(
        find.byKey(const ValueKey('collection-item-remove-yts:1')),
      );
      await tester.pumpAndSettle();
      await tester.tap(
        find.byKey(const ValueKey('collection-item-remove-broken:1')),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('collection-empty')), findsOneWidget);
      expect(find.text('В коллекции пока нет тайтлов'), findsOneWidget);
      expect(find.text('Добавляйте тайтлы из карточки фильма'), findsOneWidget);
      expect(
        await repo.listCollectionItems('standard', collection.id),
        isEmpty,
      );
    });

    testWidgets('detail renames and deletes the collection', (tester) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final collection = await repo.createCollection(
        'standard',
        'Классика',
        nowMs: 1000,
      );
      await repo.addToCollection(
        'standard',
        collection.id,
        _matrix,
        nowMs: 1100,
      );

      await _pumpCollections(tester, repo);
      await tester.tap(
        find.byKey(ValueKey('collection-card-${collection.id}')),
      );
      await tester.pumpAndSettle();

      await tester.tap(
        find.byKey(const ValueKey('collection-detail-rename-button')),
      );
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const ValueKey('collections-rename-field')),
        'Избранные',
      );
      await tester.tap(find.byKey(const ValueKey('collections-rename-submit')));
      await tester.pumpAndSettle();
      expect(
        tester
            .widget<Text>(find.byKey(const ValueKey('collection-detail-title')))
            .data,
        'Избранные',
      );
      expect((await repo.listCollections('standard')).single.name, 'Избранные');

      await tester.tap(
        find.byKey(const ValueKey('collection-detail-delete-button')),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collection-delete-confirm')),
        findsOneWidget,
      );
      await tester.tap(find.text('Удалить'));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('collections-empty')), findsOneWidget);
      expect(find.text('Коллекции'), findsOneWidget);
      expect(await repo.listCollections('standard'), isEmpty);
    });

    testWidgets('works for kids profile and fits 320 px without overflow', (
      tester,
    ) async {
      _useSurface(tester, const Size(320, 640));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final collection = await repo.createCollection(
        'kids',
        'Мультфильмы',
        nowMs: 1000,
      );
      await repo.addToCollection('kids', collection.id, _matrix, nowMs: 1100);

      await _pumpCollections(tester, repo, profileType: 'kids');
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(ValueKey('collection-card-${collection.id}')),
        findsOneWidget,
      );
      expect(find.text('Мультфильмы'), findsOneWidget);
      expect(find.text('1 тайтл'), findsOneWidget);

      await tester.tap(
        find.byKey(ValueKey('collection-card-${collection.id}')),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(
        find.byKey(const ValueKey('collection-item-yts:1')),
        findsOneWidget,
      );
      expect(find.text('Матрица'), findsOneWidget);

      await tester.tap(
        find.byKey(const ValueKey('collection-detail-back-button')),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.text('Коллекции'), findsOneWidget);
    });

    testWidgets('keeps kids collections isolated from standard profile', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      await repo.createCollection('standard', 'Взрослая', nowMs: 1000);
      await repo.createCollection('kids', 'Детская', nowMs: 2000);

      await _pumpCollections(tester, repo, profileType: 'kids');
      expect(find.text('Детская'), findsOneWidget);
      expect(find.text('Взрослая'), findsNothing);
    });

    testWidgets('shows error box and retries with a flaky repository', (
      tester,
    ) async {
      _useSurface(tester, const Size(900, 900));
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = _FlakyLibraryRepository(db, failCollections: 1);
      final created = await repo.createCollection(
        'standard',
        'Классика',
        nowMs: 1000,
      );

      await _pumpCollections(tester, repo);
      expect(
        find.byKey(const ValueKey('collections-retry-button')),
        findsOneWidget,
      );
      expect(
        find.textContaining('Не удалось загрузить коллекции'),
        findsOneWidget,
      );
      expect(find.text('Классика'), findsNothing);

      await tester.tap(find.byKey(const ValueKey('collections-retry-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('collections-retry-button')),
        findsNothing,
      );
      expect(
        find.byKey(ValueKey('collection-card-${created.id}')),
        findsOneWidget,
      );
      expect(find.text('Классика'), findsOneWidget);
    });
  });
}
