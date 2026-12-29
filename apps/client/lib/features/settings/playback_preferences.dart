import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// User playback preferences shared by catalog resolution, settings and the
/// player. Stored in SharedPreferences with safe fallbacks for tests/web.
@immutable
class PlaybackPreferences {
  const PlaybackPreferences({
    this.preferredStudio = '',
    this.preferredQuality = '',
    this.autoSkipIntro = false,
  });

  /// Preferred dubbing/fandub studio; sent to Hub as `preferred_studio`
  /// (adds Dub_Match +50 to the stream score).
  final String preferredStudio;

  /// Preferred stream quality (`4K`, `1080p`, `720p`, `SD`); matching streams
  /// are surfaced first without hiding other options.
  final String preferredQuality;

  /// Automatically skip intro markers when the player enters the segment.
  final bool autoSkipIntro;

  PlaybackPreferences copyWith({
    String? preferredStudio,
    String? preferredQuality,
    bool? autoSkipIntro,
  }) {
    return PlaybackPreferences(
      preferredStudio: preferredStudio ?? this.preferredStudio,
      preferredQuality: preferredQuality ?? this.preferredQuality,
      autoSkipIntro: autoSkipIntro ?? this.autoSkipIntro,
    );
  }

  @override
  bool operator ==(Object other) =>
      other is PlaybackPreferences &&
      other.preferredStudio == preferredStudio &&
      other.preferredQuality == preferredQuality &&
      other.autoSkipIntro == autoSkipIntro;

  @override
  int get hashCode =>
      Object.hash(preferredStudio, preferredQuality, autoSkipIntro);
}

/// Persistence contract for [PlaybackPreferences].
abstract class PlaybackPreferencesStore {
  Future<PlaybackPreferences> load();
  Future<void> save(PlaybackPreferences preferences);
}

/// SharedPreferences-backed store (errors are swallowed and treated as
/// defaults so playback/config screens never break on platform issues).
class SharedPlaybackPreferencesStore implements PlaybackPreferencesStore {
  SharedPlaybackPreferencesStore({this.preferences});

  static const String studioKey = 'playback.preferred_studio';
  static const String qualityKey = 'playback.preferred_quality';
  static const String autoSkipKey = 'playback.auto_skip_intro';

  SharedPreferences? preferences;

  Future<SharedPreferences?> _prefs() async {
    try {
      return preferences ??= await SharedPreferences.getInstance();
    } catch (_) {
      return null;
    }
  }

  @override
  Future<PlaybackPreferences> load() async {
    final prefs = await _prefs();
    if (prefs == null) return const PlaybackPreferences();
    return PlaybackPreferences(
      preferredStudio: (prefs.getString(studioKey) ?? '').trim(),
      preferredQuality: (prefs.getString(qualityKey) ?? '').trim(),
      autoSkipIntro: prefs.getBool(autoSkipKey) ?? false,
    );
  }

  @override
  Future<void> save(PlaybackPreferences preferences) async {
    final prefs = await _prefs();
    if (prefs == null) return;
    await prefs.setString(studioKey, preferences.preferredStudio.trim());
    await prefs.setString(qualityKey, preferences.preferredQuality.trim());
    await prefs.setBool(autoSkipKey, preferences.autoSkipIntro);
  }
}

/// In-memory store for tests/DI.
class MemoryPlaybackPreferencesStore implements PlaybackPreferencesStore {
  MemoryPlaybackPreferencesStore([this.value = const PlaybackPreferences()]);

  PlaybackPreferences value;

  @override
  Future<PlaybackPreferences> load() async => value;

  @override
  Future<void> save(PlaybackPreferences preferences) async {
    value = preferences;
  }
}
