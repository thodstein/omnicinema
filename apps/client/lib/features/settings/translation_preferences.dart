import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Catalog text-translation preferences. Stored separately from playback/RU
/// localization (dubbing/subtitles), defaults to off so translation is always
/// opt-in.
@immutable
class TranslationPreferences {
  const TranslationPreferences({this.autoTranslate = false});

  /// Automatically translate foreign descriptions/titles when a card opens.
  final bool autoTranslate;

  TranslationPreferences copyWith({bool? autoTranslate}) {
    return TranslationPreferences(
      autoTranslate: autoTranslate ?? this.autoTranslate,
    );
  }

  @override
  bool operator ==(Object other) =>
      other is TranslationPreferences && other.autoTranslate == autoTranslate;

  @override
  int get hashCode => autoTranslate.hashCode;
}

/// Persistence contract for [TranslationPreferences].
abstract class TranslationPreferencesStore {
  Future<TranslationPreferences> load();
  Future<void> save(TranslationPreferences preferences);
}

/// SharedPreferences-backed store; platform errors degrade to defaults.
class SharedTranslationPreferencesStore implements TranslationPreferencesStore {
  SharedTranslationPreferencesStore({this.preferences});

  /// Persisted flag key.
  static const String autoTranslateKey = 'catalog.auto_translate';

  SharedPreferences? preferences;

  Future<SharedPreferences?> _prefs() async {
    try {
      return preferences ??= await SharedPreferences.getInstance();
    } catch (_) {
      return null;
    }
  }

  @override
  Future<TranslationPreferences> load() async {
    final prefs = await _prefs();
    if (prefs == null) return const TranslationPreferences();
    try {
      return TranslationPreferences(
        autoTranslate: prefs.getBool(autoTranslateKey) ?? false,
      );
    } catch (_) {
      return const TranslationPreferences();
    }
  }

  @override
  Future<void> save(TranslationPreferences preferences) async {
    final prefs = await _prefs();
    if (prefs == null) return;
    await prefs.setBool(autoTranslateKey, preferences.autoTranslate);
  }
}

/// In-memory store for tests/DI.
class MemoryTranslationPreferencesStore implements TranslationPreferencesStore {
  MemoryTranslationPreferencesStore([
    this.value = const TranslationPreferences(),
  ]);

  TranslationPreferences value;

  @override
  Future<TranslationPreferences> load() async => value;

  @override
  Future<void> save(TranslationPreferences preferences) async {
    value = preferences;
  }
}
