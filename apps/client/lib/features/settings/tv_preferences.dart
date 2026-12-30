import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Configurable rows of the home screen (used on TV/desktop and mobile).
enum TvHomeRow {
  continueWatching('continueWatching', 'Продолжить просмотр'),
  favorites('favorites', 'Избранное'),
  watchlist('watchlist', 'Смотреть позже'),
  catalogShelves('catalogShelves', 'Витрины каталога');

  const TvHomeRow(this.id, this.label);

  final String id;
  final String label;

  static TvHomeRow? fromId(String id) {
    for (final row in values) {
      if (row.id == id) return row;
    }
    return null;
  }
}

/// TV/10-foot preferences: idle screensaver and home row visibility/order.
///
/// Persisted as three stable keys in SharedPreferences:
/// * `tv.screensaver_enabled` — bool (default `true`);
/// * `tv.screensaver_minutes` — int 1..60 (default `5`);
/// * `tv.home_rows` — JSON array `[{"id":"continueWatching","visible":true},…]`.
@immutable
class TvPreferences {
  const TvPreferences({
    this.screensaverEnabled = true,
    this.screensaverMinutes = defaultScreensaverMinutes,
    this.rowOrder = defaultRowOrder,
    this.hiddenRows = const <TvHomeRow>{},
  });

  static const int minScreensaverMinutes = 1;
  static const int maxScreensaverMinutes = 60;
  static const int defaultScreensaverMinutes = 5;
  static const List<TvHomeRow> defaultRowOrder = <TvHomeRow>[
    TvHomeRow.continueWatching,
    TvHomeRow.favorites,
    TvHomeRow.watchlist,
    TvHomeRow.catalogShelves,
  ];

  final bool screensaverEnabled;
  final int screensaverMinutes;

  /// Full ordering of all [TvHomeRow] values (normalized to contain each once).
  final List<TvHomeRow> rowOrder;
  final Set<TvHomeRow> hiddenRows;

  bool isRowVisible(TvHomeRow row) => !hiddenRows.contains(row);

  /// Clamps minutes and normalizes row order (no duplicates, all rows present).
  TvPreferences sanitized() {
    final minutes = screensaverMinutes.clamp(
      minScreensaverMinutes,
      maxScreensaverMinutes,
    );
    final order = <TvHomeRow>[];
    for (final row in rowOrder) {
      if (!order.contains(row)) order.add(row);
    }
    for (final row in defaultRowOrder) {
      if (!order.contains(row)) order.add(row);
    }
    final hidden = hiddenRows.where(order.contains).toSet();
    return TvPreferences(
      screensaverEnabled: screensaverEnabled,
      screensaverMinutes: minutes,
      rowOrder: List<TvHomeRow>.unmodifiable(order),
      hiddenRows: Set<TvHomeRow>.unmodifiable(hidden),
    );
  }

  TvPreferences copyWith({
    bool? screensaverEnabled,
    int? screensaverMinutes,
    List<TvHomeRow>? rowOrder,
    Set<TvHomeRow>? hiddenRows,
  }) {
    return TvPreferences(
      screensaverEnabled: screensaverEnabled ?? this.screensaverEnabled,
      screensaverMinutes: (screensaverMinutes ?? this.screensaverMinutes).clamp(
        minScreensaverMinutes,
        maxScreensaverMinutes,
      ),
      rowOrder: List<TvHomeRow>.unmodifiable(rowOrder ?? this.rowOrder),
      hiddenRows: Set<TvHomeRow>.unmodifiable(hiddenRows ?? this.hiddenRows),
    ).sanitized();
  }

  TvPreferences withRowVisible(TvHomeRow row, bool visible) {
    final hidden = Set<TvHomeRow>.from(hiddenRows);
    if (visible) {
      hidden.remove(row);
    } else {
      hidden.add(row);
    }
    return copyWith(hiddenRows: hidden);
  }

  /// Moves [row] by [delta] positions (-1 up, +1 down); no-op at the edges.
  TvPreferences moveRow(TvHomeRow row, int delta) {
    final order = List<TvHomeRow>.from(rowOrder);
    final index = order.indexOf(row);
    if (index < 0 || delta == 0) return this;
    final target = (index + delta).clamp(0, order.length - 1);
    if (target == index) return this;
    order.removeAt(index);
    order.insert(target, row);
    return copyWith(rowOrder: order);
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'version': 1,
    'screensaver_enabled': screensaverEnabled,
    'screensaver_minutes': screensaverMinutes,
    'rows': [
      for (final row in rowOrder)
        <String, Object?>{'id': row.id, 'visible': isRowVisible(row)},
    ],
  };

  /// Tolerant parser used for persisted JSON; unknown/malformed parts fall
  /// back to defaults and the result is always [sanitized].
  static TvPreferences fromJson(Object? raw) {
    if (raw is! Map<String, dynamic>) return const TvPreferences();
    final enabledRaw = raw['screensaver_enabled'];
    final minutesRaw = raw['screensaver_minutes'];
    final order = <TvHomeRow>[];
    final hidden = <TvHomeRow>{};
    final rowsRaw = raw['rows'];
    if (rowsRaw is List) {
      for (final entry in rowsRaw) {
        if (entry is! Map<String, dynamic>) continue;
        final id = entry['id'];
        if (id is! String) continue;
        final row = TvHomeRow.fromId(id);
        if (row == null || order.contains(row)) continue;
        order.add(row);
        if (entry['visible'] == false) hidden.add(row);
      }
    }
    return TvPreferences(
      screensaverEnabled: enabledRaw is bool ? enabledRaw : true,
      screensaverMinutes: minutesRaw is num
          ? minutesRaw.toInt()
          : defaultScreensaverMinutes,
      rowOrder: order,
      hiddenRows: hidden,
    ).sanitized();
  }

  @override
  bool operator ==(Object other) =>
      other is TvPreferences &&
      other.screensaverEnabled == screensaverEnabled &&
      other.screensaverMinutes == screensaverMinutes &&
      listEquals(other.rowOrder, rowOrder) &&
      setEquals(other.hiddenRows, hiddenRows);

  @override
  int get hashCode => Object.hash(
    screensaverEnabled,
    screensaverMinutes,
    Object.hashAll(rowOrder),
    Object.hashAllUnordered(hiddenRows),
  );
}

/// Persistence contract for [TvPreferences].
abstract class TvPreferencesStore {
  Future<TvPreferences> load();
  Future<void> save(TvPreferences preferences);
}

/// SharedPreferences-backed store. All platform errors are swallowed and
/// treated as defaults so TV settings never break the app.
class SharedTvPreferencesStore implements TvPreferencesStore {
  SharedTvPreferencesStore({this.preferences});

  static const String screensaverEnabledKey = 'tv.screensaver_enabled';
  static const String screensaverMinutesKey = 'tv.screensaver_minutes';
  static const String homeRowsKey = 'tv.home_rows';

  SharedPreferences? preferences;

  Future<SharedPreferences?> _prefs() async {
    try {
      return preferences ??= await SharedPreferences.getInstance();
    } catch (_) {
      return null;
    }
  }

  @override
  Future<TvPreferences> load() async {
    try {
      final prefs = await _prefs();
      if (prefs == null) return const TvPreferences();
      final enabled = prefs.getBool(screensaverEnabledKey) ?? true;
      final minutes =
          prefs.getInt(screensaverMinutesKey) ??
          TvPreferences.defaultScreensaverMinutes;
      List<TvHomeRow> order = TvPreferences.defaultRowOrder;
      Set<TvHomeRow> hidden = <TvHomeRow>{};
      final rowsRaw = prefs.getString(homeRowsKey);
      if (rowsRaw != null && rowsRaw.trim().isNotEmpty) {
        try {
          final decoded = jsonDecode(rowsRaw);
          final parsed = TvPreferences.fromJson(<String, dynamic>{
            'rows': decoded,
          });
          order = parsed.rowOrder;
          hidden = parsed.hiddenRows;
        } catch (_) {
          // Corrupted rows JSON falls back to the default order.
        }
      }
      return TvPreferences(
        screensaverEnabled: enabled,
        screensaverMinutes: minutes,
        rowOrder: order,
        hiddenRows: hidden,
      ).sanitized();
    } catch (_) {
      return const TvPreferences();
    }
  }

  @override
  Future<void> save(TvPreferences preferences) async {
    try {
      final prefs = await _prefs();
      if (prefs == null) return;
      final clean = preferences.sanitized();
      await prefs.setBool(screensaverEnabledKey, clean.screensaverEnabled);
      await prefs.setInt(screensaverMinutesKey, clean.screensaverMinutes);
      await prefs.setString(homeRowsKey, jsonEncode(clean.toJson()['rows']));
    } catch (_) {
      // In-memory state remains valid even if persistence fails.
    }
  }
}

/// In-memory store for tests and DI.
class MemoryTvPreferencesStore implements TvPreferencesStore {
  MemoryTvPreferencesStore([this.value = const TvPreferences()]);

  TvPreferences value;

  @override
  Future<TvPreferences> load() async => value;

  @override
  Future<void> save(TvPreferences preferences) async {
    value = preferences;
  }
}

/// Shared TV preferences state with immediate persistence.
class TvPreferencesController extends ChangeNotifier {
  TvPreferencesController({TvPreferencesStore? store})
    : store = store ?? SharedTvPreferencesStore();

  final TvPreferencesStore store;

  TvPreferences _value = const TvPreferences();
  bool _loaded = false;
  bool _disposed = false;
  Future<void> _saveChain = Future<void>.value();

  TvPreferences get value => _value;
  bool get loaded => _loaded;

  Future<void> init() async {
    if (_loaded) return;
    try {
      _value = (await store.load()).sanitized();
    } catch (_) {
      _value = const TvPreferences();
    }
    _loaded = true;
    _notify();
  }

  Future<void> setScreensaverEnabled(bool enabled) async {
    if (_value.screensaverEnabled == enabled) return;
    _value = _value.copyWith(screensaverEnabled: enabled);
    _notify();
    await _persist();
  }

  Future<void> setScreensaverMinutes(int minutes) async {
    final clamped = minutes.clamp(
      TvPreferences.minScreensaverMinutes,
      TvPreferences.maxScreensaverMinutes,
    );
    if (_value.screensaverMinutes == clamped) return;
    _value = _value.copyWith(screensaverMinutes: clamped);
    _notify();
    await _persist();
  }

  Future<void> setRowVisible(TvHomeRow row, bool visible) async {
    if (_value.isRowVisible(row) == visible) return;
    _value = _value.withRowVisible(row, visible);
    _notify();
    await _persist();
  }

  Future<void> moveRow(TvHomeRow row, int delta) async {
    final next = _value.moveRow(row, delta);
    if (next == _value) return;
    _value = next;
    _notify();
    await _persist();
  }

  Future<void> resetRows() async {
    _value = _value.copyWith(
      rowOrder: TvPreferences.defaultRowOrder,
      hiddenRows: const <TvHomeRow>{},
    );
    _notify();
    await _persist();
  }

  Future<void> _persist() {
    final snapshot = _value;
    _saveChain = _saveChain.then((_) async {
      try {
        await store.save(snapshot);
      } catch (_) {
        // Keep the in-memory value; persistence is best-effort.
      }
    });
    return _saveChain;
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}

/// Exposes the app-wide [TvPreferencesController] to descendants so that
/// settings widgets can share the same state without extra wiring.
class TvPreferencesScope extends InheritedNotifier<TvPreferencesController> {
  const TvPreferencesScope({
    super.key,
    required TvPreferencesController controller,
    required super.child,
  }) : super(notifier: controller);

  static TvPreferencesController? maybeOf(BuildContext context) => context
      .dependOnInheritedWidgetOfExactType<TvPreferencesScope>()
      ?.notifier;
}
