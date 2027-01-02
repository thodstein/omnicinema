import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:omnicinema/ui/theme.dart';
import 'package:omnicinema/ui/tv_keyboard.dart';

class _KeyboardProbe {
  final List<String> chars = <String>[];
  int backspace = 0;
  int clear = 0;
  int submit = 0;
  int close = 0;

  Widget panel({Key? key = const ValueKey('tv-keyboard')}) {
    return TvKeyboardPanel(
      key: key,
      onChar: chars.add,
      onBackspace: () => backspace++,
      onClear: () => clear++,
      onSubmit: () => submit++,
      onClose: () => close++,
    );
  }
}

Future<_KeyboardProbe> _pumpPanel(WidgetTester tester) async {
  tester.view.devicePixelRatio = 1.0;
  tester.view.physicalSize = const Size(1280, 720);
  addTearDown(tester.view.reset);
  final probe = _KeyboardProbe();
  await tester.pumpWidget(
    MaterialApp(
      theme: OmniTheme.dark(),
      home: Scaffold(
        body: Padding(
          padding: const EdgeInsets.all(24),
          child: Align(alignment: Alignment.topCenter, child: probe.panel()),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return probe;
}

Finder _key(String id) => find.byKey(ValueKey('tv-key-$id'));

String? _focusedLabel() => FocusManager.instance.primaryFocus?.debugLabel;

Future<void> _tapKey(WidgetTester tester, String id) async {
  await tester.tap(_key(id));
  await tester.pump();
}

void main() {
  testWidgets('Панель рендерит RU-раскладку и клавиши вызывают колбэки', (
    tester,
  ) async {
    final probe = await _pumpPanel(tester);

    expect(find.byKey(const ValueKey('tv-keyboard')), findsOneWidget);
    for (final row in const <String>[
      'йцукенгшщзхъ',
      'фывапролджэ',
      'ячсмитьбюё',
    ]) {
      for (final char in row.characters) {
        expect(_key(char), findsOneWidget, reason: 'Нет клавиши «$char»');
      }
    }
    expect(_key('layout'), findsOneWidget);
    expect(_key('space'), findsOneWidget);
    expect(_key('backspace'), findsOneWidget);
    expect(_key('clear'), findsOneWidget);
    expect(_key('submit'), findsOneWidget);
    expect(_key('close'), findsOneWidget);
    expect(
      find.descendant(of: _key('layout'), matching: find.text('АБВ')),
      findsOneWidget,
    );

    // Клавиши достаточно крупные для 10-foot UI (не меньше 44×44).
    for (final id in const <String>['й', 'ё', 'space', 'backspace', 'submit']) {
      final size = tester.getSize(_key(id));
      expect(size.width, greaterThanOrEqualTo(44));
      expect(size.height, greaterThanOrEqualTo(44));
    }

    // Стартовый фокус — на первой букве, видимое кольцо фокуса.
    expect(_focusedLabel(), 'tv-key-й');
    final firstKey = tester.widget<InkWell>(_key('й'));
    expect(firstKey.focusNode?.hasPrimaryFocus, isTrue);
    final palette = OmniTheme.paletteOf(
      tester.element(find.byType(TvKeyboardPanel)),
    );
    final focusedBox = tester.widget<AnimatedContainer>(
      find.descendant(of: _key('й'), matching: find.byType(AnimatedContainer)),
    );
    final focusedDecoration = focusedBox.decoration! as BoxDecoration;
    expect(focusedDecoration.border!.top.color, palette.focusRing);

    await _tapKey(tester, 'й');
    await _tapKey(tester, 'а');
    await _tapKey(tester, 'space');
    expect(probe.chars, <String>['й', 'а', ' ']);

    await _tapKey(tester, 'backspace');
    await _tapKey(tester, 'clear');
    await _tapKey(tester, 'submit');
    await _tapKey(tester, 'close');
    expect(probe.backspace, 1);
    expect(probe.clear, 1);
    expect(probe.submit, 1);
    expect(probe.close, 1);
  });

  testWidgets('Переключение раскладок меняет набор клавиш', (tester) async {
    final probe = await _pumpPanel(tester);
    expect(_key('й'), findsOneWidget);
    expect(_key('q'), findsNothing);

    await _tapKey(tester, 'layout');
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: _key('layout'), matching: find.text('ABC')),
      findsOneWidget,
    );
    expect(_key('q'), findsOneWidget);
    expect(_key('w'), findsOneWidget);
    expect(_key('й'), findsNothing);
    expect(_focusedLabel(), 'tv-key-layout');

    await _tapKey(tester, 'layout');
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: _key('layout'), matching: find.text('123')),
      findsOneWidget,
    );
    expect(_key('1'), findsOneWidget);
    expect(_key('0'), findsOneWidget);
    expect(_key('.'), findsOneWidget);
    expect(_key('q'), findsNothing);
    await _tapKey(tester, '1');
    expect(probe.chars, <String>['1']);

    await _tapKey(tester, 'layout');
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: _key('layout'), matching: find.text('АБВ')),
      findsOneWidget,
    );
    expect(_key('й'), findsOneWidget);
    expect(_key('1'), findsNothing);
  });

  testWidgets('Стрелки D-Pad перемещают фокус между клавишами', (tester) async {
    final probe = await _pumpPanel(tester);
    expect(_focusedLabel(), 'tv-key-й');

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pump();
    expect(_focusedLabel(), 'tv-key-ц');

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    final downLabel = _focusedLabel();
    expect(downLabel, isNotNull);
    expect(downLabel, isNot('tv-key-ц'));
    expect(downLabel!.startsWith('tv-key-'), isTrue);
    final downChar = downLabel.substring('tv-key-'.length);
    expect('фывапролджэ'.contains(downChar), isTrue);

    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump();
    expect(probe.close, 1);
  });
}
