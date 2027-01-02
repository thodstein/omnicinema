import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'design_tokens.dart';
import 'theme.dart';

/// Layout modes of the TV on-screen keyboard.
enum TvKeyboardLayout { ru, en, symbols }

/// Ten-foot on-screen keyboard for Android TV / D-Pad driven search.
///
/// Every key is focusable, activated by OK/Enter through [InkWell] and draws a
/// visible focus ring using the OmniCinema theme tokens. The widget is purely
/// presentational: editing, debouncing and query state belong to the hosting
/// screen ([TvKeyboardPanel.onChar] and friends).
class TvKeyboardPanel extends StatefulWidget {
  const TvKeyboardPanel({
    super.key,
    required this.onChar,
    required this.onBackspace,
    required this.onClear,
    required this.onSubmit,
    required this.onClose,
    this.initialLayout = TvKeyboardLayout.ru,
    this.autofocus = true,
  });

  /// Called with a printable character (letter, digit, symbol or space).
  final ValueChanged<String> onChar;

  /// Called by «Стереть» (delete the last character).
  final VoidCallback onBackspace;

  /// Called by «Очистить» (clear the whole query).
  final VoidCallback onClear;

  /// Called by «Найти» (submit the current query).
  final VoidCallback onSubmit;

  /// Called by «Закрыть» and by the hardware BACK/Escape keys.
  final VoidCallback onClose;

  /// Initial layout; [TvKeyboardLayout.ru] by default.
  final TvKeyboardLayout initialLayout;

  /// Requests focus on the first key after the first frame.
  final bool autofocus;

  @override
  State<TvKeyboardPanel> createState() => TvKeyboardPanelState();
}

class TvKeyboardPanelState extends State<TvKeyboardPanel> {
  static const double _keyGap = 8;
  static const int _maxColumns = 12;
  static const double _minKeySize = 44;
  static const double _letterKeyHeight = 54;
  static const double _actionKeyHeight = 52;
  static const double _layoutKeyHeight = 44;

  final Map<String, FocusNode> _nodes = <String, FocusNode>{};
  late TvKeyboardLayout _layout;
  late String _focusedId;

  @override
  void initState() {
    super.initState();
    _layout = widget.initialLayout;
    _focusedId = _firstKeyId(_layout);
    if (widget.autofocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) focusCurrent();
      });
    }
  }

  @override
  void dispose() {
    for (final node in _nodes.values) {
      node.dispose();
    }
    _nodes.clear();
    super.dispose();
  }

  /// Focuses the key that owned the focus before the panel was rebuilt (or the
  /// first letter when nothing was focused yet). Safe to call after layout.
  void focusCurrent() {
    final preferred = _nodes[_focusedId];
    if (preferred != null && preferred.context != null) {
      preferred.requestFocus();
      return;
    }
    final first = _nodes[_firstKeyId(_layout)];
    if (first != null && first.context != null) {
      first.requestFocus();
    }
  }

  FocusNode _nodeFor(String id) {
    return _nodes.putIfAbsent(id, () => FocusNode(debugLabel: 'tv-key-$id'));
  }

  static List<String> _rowsFor(TvKeyboardLayout layout) {
    switch (layout) {
      case TvKeyboardLayout.ru:
        return const <String>['йцукенгшщзхъ', 'фывапролджэ', 'ячсмитьбюё'];
      case TvKeyboardLayout.en:
        return const <String>['qwertyuiop', 'asdfghjkl', 'zxcvbnm'];
      case TvKeyboardLayout.symbols:
        return const <String>['1234567890', '-.:!?@#', ',;()/"\''];
    }
  }

  static String _firstKeyId(TvKeyboardLayout layout) =>
      _rowsFor(layout).first.characters.first;

  static String _layoutLabel(TvKeyboardLayout layout) {
    switch (layout) {
      case TvKeyboardLayout.ru:
        return 'АБВ';
      case TvKeyboardLayout.en:
        return 'ABC';
      case TvKeyboardLayout.symbols:
        return '123';
    }
  }

  TvKeyboardLayout get _nextLayout {
    switch (_layout) {
      case TvKeyboardLayout.ru:
        return TvKeyboardLayout.en;
      case TvKeyboardLayout.en:
        return TvKeyboardLayout.symbols;
      case TvKeyboardLayout.symbols:
        return TvKeyboardLayout.ru;
    }
  }

  void _cycleLayout() {
    setState(() => _layout = _nextLayout);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final layoutNode = _nodes['layout'];
      if (layoutNode != null &&
          layoutNode.context != null &&
          !layoutNode.hasFocus) {
        layoutNode.requestFocus();
      }
    });
  }

  KeyEventResult _onPanelKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.escape ||
        key == LogicalKeyboardKey.goBack ||
        key == LogicalKeyboardKey.browserBack) {
      widget.onClose();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _trackFocus(String id, bool focused) {
    if (focused) _focusedId = id;
  }

  @override
  Widget build(BuildContext context) {
    final rows = _rowsFor(_layout);
    return Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: _onPanelKey,
      child: DecoratedBox(
        decoration: OmniTheme.glassDecoration(context, radius: OmniRadii.panel),
        child: Padding(
          padding: const EdgeInsets.all(OmniSpacing.md),
          child: LayoutBuilder(
            builder: (context, constraints) {
              final width = constraints.maxWidth.isFinite
                  ? constraints.maxWidth
                  : 1200.0;
              final keyWidth =
                  ((width - _keyGap * (_maxColumns - 1)) / _maxColumns).clamp(
                    _minKeySize,
                    96.0,
                  );
              return Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  _buildHeader(context),
                  const SizedBox(height: 10),
                  for (var i = 0; i < rows.length; i++) ...[
                    _buildCharRow(rows[i], keyWidth),
                    const SizedBox(height: _keyGap),
                  ],
                  _buildActionRow(context),
                ],
              );
            },
          ),
        ),
      ),
    );
  }

  Widget _buildHeader(BuildContext context) {
    final theme = Theme.of(context);
    return Row(
      children: [
        _TvKey(
          id: 'layout',
          label: _layoutLabel(_layout),
          semanticLabel: 'Сменить раскладку',
          tooltip: 'Сменить раскладку: АБВ → ABC → 123',
          onTap: _cycleLayout,
          focusNode: _nodeFor('layout'),
          onFocusChanged: (focused) => _trackFocus('layout', focused),
          width: 96,
          height: _layoutKeyHeight,
          fontSize: 18,
        ),
        const SizedBox(width: OmniSpacing.sm),
        Expanded(
          child: Text(
            'Экранная клавиатура · стрелки — выбор, OK — ввод',
            key: const ValueKey('tv-keyboard-hint'),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.labelMedium?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildCharRow(String chars, double keyWidth) {
    final children = <Widget>[];
    for (final char in chars.characters) {
      if (children.isNotEmpty) {
        children.add(const SizedBox(width: _keyGap));
      }
      children.add(
        _TvKey(
          id: char,
          label: char,
          semanticLabel: 'Символ $char',
          onTap: () => widget.onChar(char),
          focusNode: _nodeFor(char),
          onFocusChanged: (focused) => _trackFocus(char, focused),
          width: keyWidth,
          height: _letterKeyHeight,
          fontSize: 24,
        ),
      );
    }
    return Row(mainAxisAlignment: MainAxisAlignment.center, children: children);
  }

  Widget _buildActionRow(BuildContext context) {
    return Row(
      children: [
        Expanded(
          flex: 3,
          child: _TvKey(
            id: 'space',
            label: 'Пробел',
            semanticLabel: 'Пробел',
            tooltip: 'Вставить пробел',
            onTap: () => widget.onChar(' '),
            focusNode: _nodeFor('space'),
            onFocusChanged: (focused) => _trackFocus('space', focused),
            height: _actionKeyHeight,
            fontSize: 18,
          ),
        ),
        const SizedBox(width: _keyGap),
        Expanded(
          flex: 2,
          child: _TvKey(
            id: 'backspace',
            label: 'Стереть',
            semanticLabel: 'Стереть последний символ',
            tooltip: 'Стереть последний символ',
            onTap: widget.onBackspace,
            focusNode: _nodeFor('backspace'),
            onFocusChanged: (focused) => _trackFocus('backspace', focused),
            height: _actionKeyHeight,
            fontSize: 18,
          ),
        ),
        const SizedBox(width: _keyGap),
        Expanded(
          flex: 2,
          child: _TvKey(
            id: 'clear',
            label: 'Очистить',
            semanticLabel: 'Очистить поле',
            tooltip: 'Очистить поле',
            onTap: widget.onClear,
            focusNode: _nodeFor('clear'),
            onFocusChanged: (focused) => _trackFocus('clear', focused),
            height: _actionKeyHeight,
            fontSize: 18,
          ),
        ),
        const SizedBox(width: _keyGap),
        Expanded(
          flex: 2,
          child: _TvKey(
            id: 'submit',
            label: 'Найти',
            semanticLabel: 'Найти',
            tooltip: 'Найти',
            onTap: widget.onSubmit,
            focusNode: _nodeFor('submit'),
            onFocusChanged: (focused) => _trackFocus('submit', focused),
            height: _actionKeyHeight,
            fontSize: 18,
            primary: true,
          ),
        ),
        const SizedBox(width: _keyGap),
        Expanded(
          flex: 2,
          child: _TvKey(
            id: 'close',
            label: 'Закрыть',
            semanticLabel: 'Закрыть клавиатуру',
            tooltip: 'Закрыть клавиатуру',
            onTap: widget.onClose,
            focusNode: _nodeFor('close'),
            onFocusChanged: (focused) => _trackFocus('close', focused),
            height: _actionKeyHeight,
            fontSize: 18,
          ),
        ),
      ],
    );
  }
}

/// Single focusable key of [TvKeyboardPanel] with a visible D-Pad focus ring.
class _TvKey extends StatefulWidget {
  const _TvKey({
    required this.id,
    required this.label,
    required this.semanticLabel,
    required this.onTap,
    required this.focusNode,
    required this.onFocusChanged,
    this.tooltip,
    this.width,
    this.height = 54,
    this.fontSize = 24,
    this.primary = false,
  });

  final String id;
  final String label;
  final String semanticLabel;
  final String? tooltip;
  final VoidCallback onTap;
  final FocusNode focusNode;
  final ValueChanged<bool> onFocusChanged;
  final double? width;
  final double height;
  final double fontSize;
  final bool primary;

  @override
  State<_TvKey> createState() => _TvKeyState();
}

class _TvKeyState extends State<_TvKey> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final focused = _focused;
    final decoration = BoxDecoration(
      borderRadius: BorderRadius.circular(OmniRadii.chip),
      color: widget.primary
          ? null
          : (focused
                ? scheme.primary.withValues(alpha: 0.24)
                : scheme.surfaceContainerHigh.withValues(alpha: 0.42)),
      gradient: widget.primary ? OmniTheme.buttonGradient(scheme) : null,
      border: Border.all(
        color: focused
            ? palette.focusRing
            : scheme.outlineVariant.withValues(alpha: 0.4),
        width: focused ? OmniSizes.focusRingWidthStrong : 1,
      ),
      boxShadow: focused ? OmniTheme.focusGlow(palette, blurRadius: 12) : null,
    );
    final textStyle = TextStyle(
      color: widget.primary ? scheme.onPrimary : scheme.onSurface,
      fontSize: widget.fontSize,
      fontWeight: widget.primary ? FontWeight.w800 : FontWeight.w700,
      height: 1,
    );
    final keySurface = Material(
      color: Colors.transparent,
      child: InkWell(
        key: ValueKey('tv-key-${widget.id}'),
        focusNode: widget.focusNode,
        borderRadius: BorderRadius.circular(OmniRadii.chip),
        onTap: widget.onTap,
        onFocusChange: (value) {
          if (_focused != value) setState(() => _focused = value);
          widget.onFocusChanged(value);
        },
        focusColor: Colors.transparent,
        hoverColor: scheme.primary.withValues(alpha: 0.12),
        splashColor: scheme.primary.withValues(alpha: 0.18),
        child: AnimatedContainer(
          // The TV economy profile snaps focus changes instantly: the ring
          // border already marks the focused key.
          duration: OmniTheme.lowPower() ? Duration.zero : OmniMotion.fast,
          curve: OmniMotion.standard,
          width: widget.width,
          height: widget.height,
          constraints: const BoxConstraints(
            minWidth: TvKeyboardPanelState._minKeySize,
            minHeight: TvKeyboardPanelState._minKeySize,
          ),
          alignment: Alignment.center,
          padding: const EdgeInsets.symmetric(horizontal: 4),
          decoration: decoration,
          child: Text(
            widget.label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: textStyle,
          ),
        ),
      ),
    );
    final withTooltip = widget.tooltip == null
        ? keySurface
        : Tooltip(
            message: widget.tooltip!,
            excludeFromSemantics: true,
            waitDuration: const Duration(milliseconds: 500),
            child: keySurface,
          );
    return Semantics(
      button: true,
      label: widget.semanticLabel,
      child: withTooltip,
    );
  }
}
