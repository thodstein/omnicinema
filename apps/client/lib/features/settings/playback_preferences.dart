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
    this.stillWatchingEnabled = true,
    this.stillWatchingMinutes = 120,
    this.stillWatchingEpisodes = 2,
    this.afrEnabled = false,
    this.audioPassthrough = false,
  });

  /// Preferred dubbing/fandub studio; sent to Hub as `preferred_studio`
  /// (adds Dub_Match +50 to the stream score).
  final String preferredStudio;

  /// Preferred stream quality (`4K`, `1080p`, `720p`, `SD`); matching streams
  /// are surfaced first without hiding other options.
  final String preferredQuality;

  /// Automatically skip intro markers when the player enters the segment.
  final bool autoSkipIntro;

  /// Ask "Вы всё ещё смотрите?" after a long watch session or a run of
  /// episodes (pauses playback instead of switching automatically).
  final bool stillWatchingEnabled;

  /// Continuous watch-time threshold in minutes for the "still watching" check.
  final int stillWatchingMinutes;

  /// Consecutive episode threshold for the "still watching" check (series).
  final int stillWatchingEpisodes;

  /// Automatic frame-rate switching: match the display refresh rate to the
  /// video fps on Android TV.
  final bool afrEnabled;

  /// Bitstream Dolby/DTS audio (AC3/E-AC3/DTS/TrueHD) to an HDMI receiver.
  final bool audioPassthrough;

  PlaybackPreferences copyWith({
    String? preferredStudio,
    String? preferredQuality,
    bool? autoSkipIntro,
    bool? stillWatchingEnabled,
    int? stillWatchingMinutes,
    int? stillWatchingEpisodes,
    bool? afrEnabled,
    bool? audioPassthrough,
  }) {
    return PlaybackPreferences(
      preferredStudio: preferredStudio ?? this.preferredStudio,
      preferredQuality: preferredQuality ?? this.preferredQuality,
      autoSkipIntro: autoSkipIntro ?? this.autoSkipIntro,
      stillWatchingEnabled: stillWatchingEnabled ?? this.stillWatchingEnabled,
      stillWatchingMinutes: stillWatchingMinutes ?? this.stillWatchingMinutes,
      stillWatchingEpisodes:
          stillWatchingEpisodes ?? this.stillWatchingEpisodes,
      afrEnabled: afrEnabled ?? this.afrEnabled,
      audioPassthrough: audioPassthrough ?? this.audioPassthrough,
    );
  }

  @override
  bool operator ==(Object other) =>
      other is PlaybackPreferences &&
      other.preferredStudio == preferredStudio &&
      other.preferredQuality == preferredQuality &&
      other.autoSkipIntro == autoSkipIntro &&
      other.stillWatchingEnabled == stillWatchingEnabled &&
      other.stillWatchingMinutes == stillWatchingMinutes &&
      other.stillWatchingEpisodes == stillWatchingEpisodes &&
      other.afrEnabled == afrEnabled &&
      other.audioPassthrough == audioPassthrough;

  @override
  int get hashCode => Object.hash(
    preferredStudio,
    preferredQuality,
    autoSkipIntro,
    stillWatchingEnabled,
    stillWatchingMinutes,
    stillWatchingEpisodes,
    afrEnabled,
    audioPassthrough,
  );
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
  static const String stillWatchingEnabledKey =
      'playback.still_watching_enabled';
  static const String stillWatchingMinutesKey =
      'playback.still_watching_minutes';
  static const String stillWatchingEpisodesKey =
      'playback.still_watching_episodes';
  static const String afrEnabledKey = 'playback.afr_enabled';
  static const String audioPassthroughKey = 'playback.audio_passthrough';

  static const int defaultStillWatchingMinutes = 120;
  static const int defaultStillWatchingEpisodes = 2;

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
    final minutes =
        prefs.getInt(stillWatchingMinutesKey) ?? defaultStillWatchingMinutes;
    final episodes =
        prefs.getInt(stillWatchingEpisodesKey) ?? defaultStillWatchingEpisodes;
    return PlaybackPreferences(
      preferredStudio: (prefs.getString(studioKey) ?? '').trim(),
      preferredQuality: (prefs.getString(qualityKey) ?? '').trim(),
      autoSkipIntro: prefs.getBool(autoSkipKey) ?? false,
      stillWatchingEnabled: prefs.getBool(stillWatchingEnabledKey) ?? true,
      stillWatchingMinutes: minutes > 0 ? minutes : defaultStillWatchingMinutes,
      stillWatchingEpisodes: episodes > 0
          ? episodes
          : defaultStillWatchingEpisodes,
      afrEnabled: prefs.getBool(afrEnabledKey) ?? false,
      audioPassthrough: prefs.getBool(audioPassthroughKey) ?? false,
    );
  }

  @override
  Future<void> save(PlaybackPreferences preferences) async {
    final prefs = await _prefs();
    if (prefs == null) return;
    await prefs.setString(studioKey, preferences.preferredStudio.trim());
    await prefs.setString(qualityKey, preferences.preferredQuality.trim());
    await prefs.setBool(autoSkipKey, preferences.autoSkipIntro);
    await prefs.setBool(
      stillWatchingEnabledKey,
      preferences.stillWatchingEnabled,
    );
    await prefs.setInt(
      stillWatchingMinutesKey,
      preferences.stillWatchingMinutes > 0
          ? preferences.stillWatchingMinutes
          : defaultStillWatchingMinutes,
    );
    await prefs.setInt(
      stillWatchingEpisodesKey,
      preferences.stillWatchingEpisodes > 0
          ? preferences.stillWatchingEpisodes
          : defaultStillWatchingEpisodes,
    );
    await prefs.setBool(afrEnabledKey, preferences.afrEnabled);
    await prefs.setBool(audioPassthroughKey, preferences.audioPassthrough);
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
