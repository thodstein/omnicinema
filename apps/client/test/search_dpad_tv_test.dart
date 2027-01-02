import 'dart:async';
import 'dart:convert';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/catalog/catalog_controller.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/ui/library_screen.dart';
import 'package:omnicinema/ui/search_screen.dart';
import 'package:omnicinema/ui/theme.dart';

const _hubSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: 'hub-token',
  mode: LocalizationMode.off,
);

const _disconnectedSettings = HubSettings(
  baseUrl: 'http://hub.example:8080',
  token: '',
  mode: LocalizationMode.off,
);

class _MemoryHubStore implements HubSettingsStore {
  _MemoryHubStore(this.value);
  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

http.Response _json(Object? body, {int status = 200}) => http.Response(
  jsonEncode(body),
  status,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

/// Deterministic Hub mock for the search screen: catalog, people and
/// localization endpoints only.
class _SearchHubMock {
  int searchCalls = 0;
  final List<String> searchQueries = [];

  late final MockClient client = MockClient(_handle);

  static const _matrixJson = <String, dynamic>{
    'items': [
      {
        'id': 'tmdb:603',
        'media_type': 'movie',
        'category': 'movies',
        'title': 'Матрица',
        'year': 1999,
      },
      {
        'id': 'tmdb:604',
        'media_type': 'movie',
        'category': 'movies',
        'title': 'Матрица: Перезагрузка',
        'year': 2003,
      },
    ],
    'total': 2,
  };

  Future<http.Response> _handle(http.Request request) async {
    final path = request.url.path;
    if (path == '/api/v1/localization/config') {
      return _json(const {
        'enabled': false,
        'target_language': 'ru',
        'default_voice': 'ru-irinia-medium',
        'voices': ['ru-irinia-medium'],
        'modes': ['subtitles', 'voice', 'both'],
      });
    }
    if (path == '/api/v1/catalog/home') {
      return _json(const {'shelves': <Object>[]});
    }
    if (path == '/api/v1/catalog/search') {
      searchCalls++;
      final query = request.url.queryParameters['q'] ?? '';
      searchQueries.add(query);
      if (query == 'матрица') return _json(_matrixJson);
      return _json(const {'items': <Object>[], 'total': 0});
    }
    if (path == '/api/v1/catalog/people') {
      final id = request.url.queryParameters['id'];
      if (id != null) {
        return _json(const {
          'person': {
            'id': 525,
            'name': 'Кристофер Нолан',
            'known_for_department': 'Directing',
            'known_for': ['Интерстеллар'],
          },
          'items': <Object>[],
          'total': 0,
        });
      }
      final query = request.url.queryParameters['q'] ?? '';
      if (query.toLowerCase().contains('нолан')) {
        return _json(const {
          'people': [
            {
              'id': 525,
              'name': 'Кристофер Нолан',
              'known_for_department': 'Directing',
              'profile_url': 'https://img.example/nolan.jpg',
              'known_for': ['Интерстеллар'],
            },
          ],
          'total': 1,
        });
      }
      return _json(const {'people': <Object>[], 'total': 0});
    }
    if (path == '/api/v1/health') {
      return _json(const {'status': 'ok', 'providers': <Object>[]});
    }
    return _json(const {});
  }
}

Future<
  ({_SearchHubMock mock, CatalogController catalog, LibraryRepository library})
>
_makeSearchFixture({HubSettings settings = _hubSettings}) async {
  final mock = _SearchHubMock();
  final db = openMemoryDatabase();
  addTearDown(db.close);
  final library = LibraryRepository(db);
  final hub = LocalizationController(
    api: LocalizationApi(client: mock.client),
    store: _MemoryHubStore(settings),
  );
  await hub.init();
  addTearDown(hub.dispose);
  final catalog = CatalogController(
    api: OmniHubClient(client: mock.client),
    hub: hub,
  );
  await catalog.init();
  addTearDown(catalog.dispose);
  return (mock: mock, catalog: catalog, library: library);
}

void _useTvSurface(WidgetTester tester) {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(1280, 720);
  addTearDown(tester.view.reset);
}

Future<void> _pumpSearch(
  WidgetTester tester, {
  required CatalogController catalog,
  required LibraryRepository library,
  bool? tvHints,
  Stream<String>? externalQueries,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(
        body: SearchScreen(
          catalog: catalog,
          library: library,
          tvHints: tvHints,
          externalQueries: externalQueries,
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Finder get _searchField => find.byKey(const ValueKey('search-field'));

FocusNode _fieldFocusNode(WidgetTester tester) {
  final field = tester.widget<TextField>(_searchField);
  return field.focusNode!;
}

String _fieldText(WidgetTester tester) =>
    tester.widget<TextField>(_searchField).controller!.text;

bool _isDescendantOf(Element? element, Element ancestor) {
  if (element == null) return false;
  if (element == ancestor) return true;
  var found = false;
  element.visitAncestorElements((parent) {
    if (parent == ancestor) {
      found = true;
      return false;
    }
    return true;
  });
  return found;
}

void _expectFocusInside(WidgetTester tester, Finder target) {
  final primary = FocusManager.instance.primaryFocus;
  expect(primary, isNotNull);
  final targetElement = tester.element(target);
  expect(
    _isDescendantOf(primary!.context as Element?, targetElement),
    isTrue,
    reason:
        'Фокус должен находиться внутри ${target.describeMatch(Plurality.one)}',
  );
}

Future<void> _typeAndSearch(WidgetTester tester, String query) async {
  await tester.enterText(_searchField, query);
  await tester.pump(const Duration(milliseconds: 400));
  await tester.pumpAndSettle();
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  testWidgets('ArrowDown переводит фокус с поля на первый результат', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(tester, catalog: f.catalog, library: f.library);

    await _typeAndSearch(tester, 'матрица');
    expect(find.text('Результаты поиска: 2'), findsOneWidget);
    final firstCard = find.byKey(const ValueKey('search-tmdb:603-0'));
    expect(firstCard, findsOneWidget);

    final fieldNode = _fieldFocusNode(tester);
    expect(fieldNode.hasFocus, isTrue);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();

    expect(fieldNode.hasFocus, isFalse);
    _expectFocusInside(tester, firstCard);

    // Повторное нажатие DOWN на карточке не падает и не возвращает фокус
    // на поле ввода.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    expect(tester.takeException(), isNull);
    expect(fieldNode.hasFocus, isFalse);
  });

  testWidgets(
    'ArrowDown переводит фокус на карточку «Люди», если фильмов нет',
    (tester) async {
      _useTvSurface(tester);
      final f = await _makeSearchFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await _typeAndSearch(tester, 'нолан');
      expect(find.text('Люди'), findsOneWidget);
      final person = find.byKey(const ValueKey('search-person-525'));
      expect(person, findsOneWidget);

      await tester.showKeyboard(_searchField);
      await tester.pump();
      final fieldNode = _fieldFocusNode(tester);
      expect(fieldNode.hasFocus, isTrue);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();

      expect(fieldNode.hasFocus, isFalse);
      _expectFocusInside(tester, person);
    },
  );

  testWidgets(
    'ArrowDown при пустом запросе уходит на чипы, без контента — нет',
    (tester) async {
      _useTvSurface(tester);
      final f = await _makeSearchFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      // Пустой запрос: ниже поля есть чипы категорий и подсказки.
      await tester.showKeyboard(_searchField);
      await tester.pump();
      final fieldNode = _fieldFocusNode(tester);
      expect(fieldNode.hasFocus, isTrue);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      _expectFocusInside(
        tester,
        find.byKey(const ValueKey('search-category-all')),
      );

      // Запрос без результатов: фокус тоже уходит на чипы, без исключений.
      await tester.tap(_searchField);
      await tester.pump();
      await _typeAndSearch(tester, 'абракадабра');
      expect(find.byKey(const ValueKey('search-empty')), findsOneWidget);
      expect(fieldNode.hasFocus, isTrue);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      _expectFocusInside(
        tester,
        find.byKey(const ValueKey('search-category-all')),
      );

      // Hub не подключён: ниже поля нет ни одного интерактивного элемента —
      // DOWN не перехватывается, фокус остаётся на поле.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      final disconnected = await _makeSearchFixture(
        settings: _disconnectedSettings,
      );
      await _pumpSearch(
        tester,
        catalog: disconnected.catalog,
        library: disconnected.library,
      );
      expect(
        find.byKey(const ValueKey('search-hub-disconnected')),
        findsOneWidget,
      );
      await tester.showKeyboard(_searchField);
      await tester.pump();
      final disconnectedFieldNode = _fieldFocusNode(tester);
      expect(disconnectedFieldNode.hasFocus, isTrue);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(disconnectedFieldNode.hasFocus, isTrue);
    },
  );

  testWidgets('Escape и goBack возвращают фокус к поиску и очищают поле', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(tester, catalog: f.catalog, library: f.library);

    await _typeAndSearch(tester, 'матрица');
    final fieldNode = _fieldFocusNode(tester);
    final card = find.byKey(const ValueKey('search-tmdb:603-0'));
    expect(card, findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(fieldNode.hasFocus, isFalse);
    _expectFocusInside(tester, card);

    // Первый BACK на результате: фокус возвращается на поле, текст сохранён.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(fieldNode.hasFocus, isTrue);
    expect(_fieldText(tester), 'матрица');
    expect(card, findsOneWidget);

    // goBack с пульта ТВ на результате: тот же возврат к полю. В тестовом
    // симуляторе у goBack нет собственной физической клавиши, поэтому
    // передаём физическую клавишу Escape (как это делает Android TV).
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(fieldNode.hasFocus, isFalse);
    await tester.sendKeyEvent(
      LogicalKeyboardKey.goBack,
      physicalKey: PhysicalKeyboardKey.escape,
    );
    await tester.pumpAndSettle();
    expect(fieldNode.hasFocus, isTrue);
    expect(_fieldText(tester), 'матрица');

    // BACK на заполненном поле: поле очищается, фокус остаётся на нём.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(_fieldText(tester), isEmpty);
    expect(fieldNode.hasFocus, isTrue);
    expect(card, findsNothing);

    // BACK на пустом поле: событие не перехватывается.
    final primaryBefore = FocusManager.instance.primaryFocus;
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump();
    expect(FocusManager.instance.primaryFocus, same(primaryBefore));
    expect(fieldNode.hasFocus, isTrue);
  });

  testWidgets(
    'Системный BACK (PopScope): с результата — к полю, с текстом — очистка',
    (tester) async {
      _useTvSurface(tester);
      final f = await _makeSearchFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await _typeAndSearch(tester, 'матрица');
      final fieldNode = _fieldFocusNode(tester);
      final card = find.byKey(const ValueKey('search-tmdb:603-0'));
      expect(card, findsOneWidget);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(fieldNode.hasFocus, isFalse);
      _expectFocusInside(tester, card);

      // System BACK on a result: focus returns to the field, text kept.
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(fieldNode.hasFocus, isTrue);
      expect(_fieldText(tester), 'матрица');

      // System BACK on a filled field clears the query.
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(_fieldText(tester), isEmpty);
      expect(fieldNode.hasFocus, isTrue);
      expect(card, findsNothing);
    },
  );

  testWidgets('Фокус не теряется при смене категории и новом запросе', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    final external = StreamController<String>.broadcast();
    addTearDown(external.close);
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      externalQueries: external.stream,
    );

    await _typeAndSearch(tester, 'матрица');
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    final card = find.byKey(const ValueKey('search-tmdb:603-0'));
    _expectFocusInside(tester, card);

    // Категория «Сериалы» убирает сфокусированную карточку-фильм из сетки:
    // фокус не теряется и возвращается на поле поиска.
    final seriesChip = find.byKey(const ValueKey('search-category-series'));
    await tester.ensureVisible(seriesChip);
    await tester.pumpAndSettle();
    await tester.tap(seriesChip);
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(card, findsNothing);
    final fieldNode = _fieldFocusNode(tester);
    expect(fieldNode.hasFocus, isTrue);

    // Возвращаем категорию «Все» и переводим фокус на результат.
    await tester.tap(find.byKey(const ValueKey('search-category-all')));
    await tester.pumpAndSettle();
    await tester.showKeyboard(_searchField);
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    _expectFocusInside(tester, find.byKey(const ValueKey('search-tmdb:603-0')));

    // Внешний запрос (голосовой поиск ТВ) заменяет результаты: фокус с
    // исчезнувшей карточки возвращается на поле или первый результат.
    external.add('нолан');
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.text('Люди'), findsOneWidget);
    final primary = FocusManager.instance.primaryFocus;
    expect(primary, isNotNull);
    expect(primary, isNot(isA<FocusScopeNode>()));
    expect(
      _isDescendantOf(
        primary!.context as Element?,
        tester.element(find.byType(SearchScreen)),
      ),
      isTrue,
    );
  });

  testWidgets('Кнопка очистки оставляет фокус на поле поиска', (tester) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(tester, catalog: f.catalog, library: f.library);

    await _typeAndSearch(tester, 'матрица');
    final clearButton = find.byKey(const ValueKey('search-clear-button'));
    expect(clearButton, findsOneWidget);

    await tester.tap(clearButton);
    await tester.pumpAndSettle();

    final fieldNode = _fieldFocusNode(tester);
    expect(_fieldText(tester), isEmpty);
    expect(fieldNode.hasFocus, isTrue);
    expect(find.byKey(const ValueKey('search-tmdb:603-0')), findsNothing);
  });

  testWidgets('ТВ-подсказка показывается только в ТВ-режиме', (tester) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(tester, catalog: f.catalog, library: f.library);
    expect(find.byKey(const ValueKey('search-tv-hint')), findsNothing);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );
    expect(find.byKey(const ValueKey('search-tv-hint')), findsOneWidget);
    expect(
      find.text(
        'OK — клавиатура · Вниз — к результатам · Назад — очистить/к поиску',
      ),
      findsOneWidget,
    );
  });

  Future<void> openTvKeyboard(WidgetTester tester) async {
    _fieldFocusNode(tester).requestFocus();
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);
    _expectFocusInside(tester, find.byKey(const ValueKey('tv-keyboard')));
  }

  Future<void> tapTvKeys(WidgetTester tester, String text) async {
    for (final char in text.characters) {
      final key = find.byKey(ValueKey('tv-key-$char'));
      expect(key, findsOneWidget, reason: 'На клавиатуре нет клавиши «$char»');
      await tester.tap(key);
      await tester.pump();
    }
  }

  testWidgets('OK/Enter на поле открывает ТВ-клавиатуру без системного IME', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );

    final field = tester.widget<TextField>(_searchField);
    expect(field.readOnly, isTrue);
    tester.testTextInput.log.clear();

    // Тап (OK) по полю открывает панель, системная клавиатура не вызывается.
    await tester.tap(_searchField);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);
    _expectFocusInside(tester, find.byKey(const ValueKey('tv-keyboard')));
    expect(
      tester.testTextInput.log.where((call) => call.method == 'TextInput.show'),
      isEmpty,
    );
    expect(tester.testTextInput.isVisible, isFalse);

    // Escape закрывает панель и возвращает фокус на поле.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(_fieldFocusNode(tester).hasFocus, isTrue);

    // Enter на сфокусированном поле тоже открывает панель без IME.
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);
    _expectFocusInside(tester, find.byKey(const ValueKey('tv-keyboard')));
    expect(
      tester.testTextInput.log.where((call) => call.method == 'TextInput.show'),
      isEmpty,
    );
    expect(tester.testTextInput.isVisible, isFalse);
  });

  testWidgets('Клавиши ТВ-панели печатают запрос и запускают поиск', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );
    await openTvKeyboard(tester);

    await tapTvKeys(tester, 'матр');
    expect(_fieldText(tester), 'матр');

    await tester.tap(find.byKey(const ValueKey('tv-key-backspace')));
    await tester.pump();
    expect(_fieldText(tester), 'мат');

    await tester.tap(find.byKey(const ValueKey('tv-key-clear')));
    await tester.pump();
    expect(_fieldText(tester), isEmpty);
    // Панель остаётся открытой после «Очистить».
    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);

    await tapTvKeys(tester, 'матрица');
    expect(_fieldText(tester), 'матрица');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(f.mock.searchQueries, contains('матрица'));
  });

  testWidgets('«Найти» скрывает панель и показывает результаты', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );
    await openTvKeyboard(tester);

    await tapTvKeys(tester, 'матрица');
    await tester.tap(find.byKey(const ValueKey('tv-key-submit')));
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(f.mock.searchQueries, contains('матрица'));
    expect(find.text('Результаты поиска: 2'), findsOneWidget);
    expect(find.byKey(const ValueKey('search-tmdb:603-0')), findsOneWidget);
    expect(
      _fieldFocusNode(tester).hasFocus,
      isTrue,
      reason:
          'Фокус должен вернуться на поле, сейчас: '
          '${FocusManager.instance.primaryFocus?.debugLabel}',
    );
  });

  testWidgets('Back закрывает панель, сохраняя запрос; системный BACK тоже', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );
    await openTvKeyboard(tester);
    await tapTvKeys(tester, 'мат');
    expect(_fieldText(tester), 'мат');

    // Escape/Back при открытой панели закрывает её, не очищая запрос.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(_fieldText(tester), 'мат');
    expect(_fieldFocusNode(tester).hasFocus, isTrue);

    // Системный BACK (PopScope) при открытой панели тоже закрывает панель,
    // а не очищает запрос.
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(_fieldText(tester), 'мат');
    expect(_fieldFocusNode(tester).hasFocus, isTrue);

    // Следующий системный BACK уже на заполненном поле очищает запрос.
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(_fieldText(tester), isEmpty);
    expect(_fieldFocusNode(tester).hasFocus, isTrue);
  });

  testWidgets(
    'BACK сразу после закрытия клавиатуры очищает запрос, не выходя с экрана',
    (tester) async {
      _useTvSurface(tester);
      final f = await _makeSearchFixture();
      await _pumpSearch(
        tester,
        catalog: f.catalog,
        library: f.library,
        tvHints: true,
      );
      await openTvKeyboard(tester);
      await tapTvKeys(tester, 'мат');
      expect(_fieldText(tester), 'мат');

      // Системный BACK закрывает панель; без «лишних» кадров (как на ТВ, где
      // после снятия панели нет IME-события) следующий BACK обязан очистить
      // заполненное поле, а не всплыть с экрана поиска.
      await tester.binding.handlePopRoute();
      await tester.pump();
      expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
      expect(_fieldText(tester), 'мат');

      await tester.binding.handlePopRoute();
      await tester.pump();
      expect(find.byType(SearchScreen), findsOneWidget);
      expect(_fieldText(tester), isEmpty);
      expect(_fieldFocusNode(tester).hasFocus, isTrue);
    },
  );

  testWidgets('Кнопка очистки поля в ТВ-режиме очищает и возвращает фокус', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );
    await openTvKeyboard(tester);
    await tapTvKeys(tester, 'мат');

    final clearButton = find.byKey(const ValueKey('search-clear-button'));
    expect(clearButton, findsOneWidget);
    await tester.tap(clearButton);
    await tester.pumpAndSettle();

    expect(_fieldText(tester), isEmpty);
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(_fieldFocusNode(tester).hasFocus, isTrue);
  });

  testWidgets('Аппаратная клавиатура в ТВ-режиме печатает, стирает и ищет', (
    tester,
  ) async {
    _useTvSurface(tester);
    final f = await _makeSearchFixture();
    await _pumpSearch(
      tester,
      catalog: f.catalog,
      library: f.library,
      tvHints: true,
    );

    final fieldNode = _fieldFocusNode(tester);
    fieldNode.requestFocus();
    await tester.pump();
    expect(fieldNode.hasFocus, isTrue);

    Future<void> typeKey(LogicalKeyboardKey key, String char) async {
      await tester.sendKeyEvent(key, character: char);
      await tester.pump();
    }

    await typeKey(LogicalKeyboardKey.keyM, 'м');
    await typeKey(LogicalKeyboardKey.keyA, 'а');
    await typeKey(LogicalKeyboardKey.keyT, 'т');
    await typeKey(LogicalKeyboardKey.keyR, 'р');
    await typeKey(LogicalKeyboardKey.keyI, 'и');
    await typeKey(LogicalKeyboardKey.keyC, 'ц');
    await typeKey(LogicalKeyboardKey.keyA, 'а');
    expect(_fieldText(tester), 'матрица');
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);

    // Backspace удаляет последний символ.
    await tester.sendKeyEvent(LogicalKeyboardKey.backspace);
    await tester.pump();
    expect(_fieldText(tester), 'матриц');
    await typeKey(LogicalKeyboardKey.keyA, 'а');
    expect(_fieldText(tester), 'матрица');

    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(f.mock.searchQueries, contains('матрица'));

    // Enter с аппаратной клавиатуры отправляет запрос и не открывает панель.
    final callsBefore = f.mock.searchCalls;
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('tv-keyboard')), findsNothing);
    expect(f.mock.searchCalls, greaterThan(callsBefore));

    // ArrowDown по-прежнему переводит фокус на первый результат.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(fieldNode.hasFocus, isFalse);
    _expectFocusInside(tester, find.byKey(const ValueKey('search-tmdb:603-0')));
  });

  group('cacheWidth', () {
    testWidgets('миниатюра прогресса LibraryScreen декодируется с cacheWidth', (
      tester,
    ) async {
      tester.view.devicePixelRatio = 2.0;
      tester.view.physicalSize = const Size(1800, 1800);
      addTearDown(tester.view.reset);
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
      await tester.pumpWidget(
        MaterialApp(
          theme: OmniTheme.dark(),
          home: LibraryScreen(
            library: repo,
            profileType: 'standard',
            onOpenCard: (_, _, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      final resized = tester
          .widgetList<Image>(find.byType(Image))
          .map((image) => image.image)
          .whereType<ResizeImage>()
          .toList();
      expect(resized, isNotEmpty);
      // Миниатюра 136 dp при DPR 2 → 272 px (clamp 64..640).
      expect(resized.any((image) => image.width == 272), isTrue);
      for (final image in resized) {
        expect(image.width, isNotNull);
        expect(image.width!, inInclusiveRange(64, 640));
      }
    });

    testWidgets('аватар персоны в SearchScreen декодируется с cacheWidth', (
      tester,
    ) async {
      _useTvSurface(tester);
      final f = await _makeSearchFixture();
      await _pumpSearch(tester, catalog: f.catalog, library: f.library);

      await _typeAndSearch(tester, 'нолан');
      expect(find.byKey(const ValueKey('search-person-525')), findsOneWidget);

      final resized = tester
          .widgetList<Image>(find.byType(Image))
          .map((image) => image.image)
          .whereType<ResizeImage>()
          .toList();
      expect(resized, isNotEmpty);
      // Аватар 68 dp при DPR 1 → 68 px (clamp 64..640).
      expect(resized.any((image) => image.width == 68), isTrue);
      for (final image in resized) {
        expect(image.width, isNotNull);
        expect(image.width!, inInclusiveRange(64, 640));
      }
    });
  });
}
