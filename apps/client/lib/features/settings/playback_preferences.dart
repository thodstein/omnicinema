import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// How the video frame is fitted into the player surface.
enum VideoFitMode {
  contain('contain', 'Вписать'),
  cover('cover', 'Заполнить'),
  fill('fill', 'Растянуть');

  const VideoFitMode(this.value, this.label);

  /// Persisted value.
  final String value;

  /// Russian UI label.
  final String label;

  /// Parses a persisted value; unknown/empty values fall back to [contain].
  static VideoFitMode parse(String? raw) {
    final normalized = (raw ?? '').trim().toLowerCase();
    for (final mode in VideoFitMode.values) {
      if (mode.value == normalized || mode.name == normalized) return mode;
    }
    return VideoFitMode.contain;
  }
}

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
    this.subtitleFontSize = defaultSubtitleFontSize,
    this.subtitleBackgroundOpacity = defaultSubtitleBackgroundOpacity,
    this.videoFit = VideoFitMode.contain,
    this.subtitlePosition = defaultSubtitlePosition,
    this.subtitleOutline = defaultSubtitleOutline,
    this.audioDelayMs = 0,
    this.subtitleDelayMs = 0,
    this.scrobblingEnabled = true,
    this.smartDownloadsEnabled = false,
    this.miniPlayerEnabled = true,
  });

  static const double defaultSubtitleFontSize = 30;
  static const double minSubtitleFontSize = 16;
  static const double maxSubtitleFontSize = 48;
  static const double defaultSubtitleBackgroundOpacity = 0.6;
  static const double minSubtitleBackgroundOpacity = 0;
  static const double maxSubtitleBackgroundOpacity = 0.9;
  static const double defaultSubtitlePosition = 10.0;
  static const double minSubtitlePosition = 0;
  static const double maxSubtitlePosition = 50;
  static const double defaultSubtitleOutline = 1.0;
  static const double minSubtitleOutline = 0;
  static const double maxSubtitleOutline = 4;
  static const int minAudioDelayMs = -5000;
  static const int maxAudioDelayMs = 5000;
  static const int minSubtitleDelayMs = -5000;
  static const int maxSubtitleDelayMs = 5000;

  /// Clamps subtitle font size into the supported 16..48 range; non-finite
  /// input falls back to the default.
  static double clampSubtitleFontSize(double value) {
    if (!value.isFinite) return defaultSubtitleFontSize;
    return value.clamp(minSubtitleFontSize, maxSubtitleFontSize).toDouble();
  }

  /// Clamps subtitle background opacity into the supported 0..0.9 range;
  /// non-finite input falls back to the default.
  static double clampSubtitleBackgroundOpacity(double value) {
    if (!value.isFinite) return defaultSubtitleBackgroundOpacity;
    return value
        .clamp(minSubtitleBackgroundOpacity, maxSubtitleBackgroundOpacity)
        .toDouble();
  }

  /// Clamps the subtitle vertical position (percent from the bottom edge)
  /// into 0..50; non-finite input falls back to the default.
  static double clampSubtitlePosition(double value) {
    if (!value.isFinite) return defaultSubtitlePosition;
    return value.clamp(minSubtitlePosition, maxSubtitlePosition).toDouble();
  }

  /// Clamps the subtitle outline thickness into 0..4; non-finite input falls
  /// back to the default.
  static double clampSubtitleOutline(double value) {
    if (!value.isFinite) return defaultSubtitleOutline;
    return value.clamp(minSubtitleOutline, maxSubtitleOutline).toDouble();
  }

  /// Clamps the audio delay into -5000..5000 ms.
  static int clampAudioDelayMs(int value) =>
      value.clamp(minAudioDelayMs, maxAudioDelayMs).toInt();

  /// Clamps the subtitle delay into -5000..5000 ms.
  static int clampSubtitleDelayMs(int value) =>
      value.clamp(minSubtitleDelayMs, maxSubtitleDelayMs).toInt();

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

  /// Subtitle font size in logical pixels (16..48, default 30).
  final double subtitleFontSize;

  /// Subtitle background opacity (0..0.9, default 0.6 = 0x99000000).
  final double subtitleBackgroundOpacity;

  /// Video frame fitting mode inside the player surface.
  final VideoFitMode videoFit;

  /// Subtitle vertical position as percent from the bottom edge (0..50,
  /// default 10).
  final double subtitlePosition;

  /// Subtitle outline thickness in logical pixels (0..4, default 1).
  final double subtitleOutline;

  /// Audio delay in milliseconds (-5000..5000, default 0).
  final int audioDelayMs;

  /// Subtitle delay in milliseconds (-5000..5000, default 0).
  final int subtitleDelayMs;

  /// Report watched titles to the account scrobbling endpoint.
  final bool scrobblingEnabled;

  /// Automatically download the next episode of a series after a finished
  /// episode download.
  final bool smartDownloadsEnabled;

  /// Show the mini player when playback continues in the background.
  final bool miniPlayerEnabled;

  PlaybackPreferences copyWith({
    String? preferredStudio,
    String? preferredQuality,
    bool? autoSkipIntro,
    bool? stillWatchingEnabled,
    int? stillWatchingMinutes,
    int? stillWatchingEpisodes,
    bool? afrEnabled,
    bool? audioPassthrough,
    double? subtitleFontSize,
    double? subtitleBackgroundOpacity,
    VideoFitMode? videoFit,
    double? subtitlePosition,
    double? subtitleOutline,
    int? audioDelayMs,
    int? subtitleDelayMs,
    bool? scrobblingEnabled,
    bool? smartDownloadsEnabled,
    bool? miniPlayerEnabled,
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
      subtitleFontSize: subtitleFontSize ?? this.subtitleFontSize,
      subtitleBackgroundOpacity:
          subtitleBackgroundOpacity ?? this.subtitleBackgroundOpacity,
      videoFit: videoFit ?? this.videoFit,
      subtitlePosition: subtitlePosition ?? this.subtitlePosition,
      subtitleOutline: subtitleOutline ?? this.subtitleOutline,
      audioDelayMs: audioDelayMs ?? this.audioDelayMs,
      subtitleDelayMs: subtitleDelayMs ?? this.subtitleDelayMs,
      scrobblingEnabled: scrobblingEnabled ?? this.scrobblingEnabled,
      smartDownloadsEnabled:
          smartDownloadsEnabled ?? this.smartDownloadsEnabled,
      miniPlayerEnabled: miniPlayerEnabled ?? this.miniPlayerEnabled,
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
      other.audioPassthrough == audioPassthrough &&
      other.subtitleFontSize == subtitleFontSize &&
      other.subtitleBackgroundOpacity == subtitleBackgroundOpacity &&
      other.videoFit == videoFit &&
      other.subtitlePosition == subtitlePosition &&
      other.subtitleOutline == subtitleOutline &&
      other.audioDelayMs == audioDelayMs &&
      other.subtitleDelayMs == subtitleDelayMs &&
      other.scrobblingEnabled == scrobblingEnabled &&
      other.smartDownloadsEnabled == smartDownloadsEnabled &&
      other.miniPlayerEnabled == miniPlayerEnabled;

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
    subtitleFontSize,
    subtitleBackgroundOpacity,
    videoFit,
    subtitlePosition,
    subtitleOutline,
    audioDelayMs,
    subtitleDelayMs,
    scrobblingEnabled,
    smartDownloadsEnabled,
    miniPlayerEnabled,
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
  static const String subtitleFontSizeKey = 'playback.subtitle_font_size';
  static const String subtitleBackgroundOpacityKey =
      'playback.subtitle_background_opacity';
  static const String videoFitKey = 'playback.video_fit';
  static const String subtitlePositionKey = 'playback.subtitle_position';
  static const String subtitleOutlineKey = 'playback.subtitle_outline';
  static const String audioDelayMsKey = 'playback.audio_delay_ms';
  static const String subtitleDelayMsKey = 'playback.subtitle_delay_ms';
  static const String scrobblingEnabledKey = 'playback.scrobbling_enabled';
  static const String smartDownloadsEnabledKey =
      'playback.smart_downloads_enabled';
  static const String miniPlayerEnabledKey = 'playback.mini_player_enabled';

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

  static double? _readDouble(SharedPreferences prefs, String key) {
    try {
      final value = prefs.get(key);
      if (value is num) return value.toDouble();
      if (value is String) return double.tryParse(value.trim());
    } catch (_) {
      // Corrupt value -> fall back to the default.
    }
    return null;
  }

  static int? _readInt(SharedPreferences prefs, String key) {
    try {
      final value = prefs.get(key);
      if (value is int) return value;
      if (value is num) return value.toInt();
      if (value is String) return int.tryParse(value.trim());
    } catch (_) {
      // Corrupt value -> fall back to the default.
    }
    return null;
  }

  static bool _readBool(SharedPreferences prefs, String key, bool fallback) {
    try {
      final value = prefs.get(key);
      if (value is bool) return value;
    } catch (_) {
      // Corrupt value -> fall back to the default.
    }
    return fallback;
  }

  @override
  Future<PlaybackPreferences> load() async {
    final prefs = await _prefs();
    if (prefs == null) return const PlaybackPreferences();
    final minutes =
        _readInt(prefs, stillWatchingMinutesKey) ?? defaultStillWatchingMinutes;
    final episodes =
        _readInt(prefs, stillWatchingEpisodesKey) ??
        defaultStillWatchingEpisodes;
    final rawFontSize = _readDouble(prefs, subtitleFontSizeKey);
    final rawOpacity = _readDouble(prefs, subtitleBackgroundOpacityKey);
    final rawPosition = _readDouble(prefs, subtitlePositionKey);
    final rawOutline = _readDouble(prefs, subtitleOutlineKey);
    final rawAudioDelay = _readInt(prefs, audioDelayMsKey);
    final rawSubtitleDelay = _readInt(prefs, subtitleDelayMsKey);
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
      subtitleFontSize: rawFontSize == null
          ? PlaybackPreferences.defaultSubtitleFontSize
          : PlaybackPreferences.clampSubtitleFontSize(rawFontSize),
      subtitleBackgroundOpacity: rawOpacity == null
          ? PlaybackPreferences.defaultSubtitleBackgroundOpacity
          : PlaybackPreferences.clampSubtitleBackgroundOpacity(rawOpacity),
      videoFit: VideoFitMode.parse(prefs.getString(videoFitKey)),
      subtitlePosition: rawPosition == null
          ? PlaybackPreferences.defaultSubtitlePosition
          : PlaybackPreferences.clampSubtitlePosition(rawPosition),
      subtitleOutline: rawOutline == null
          ? PlaybackPreferences.defaultSubtitleOutline
          : PlaybackPreferences.clampSubtitleOutline(rawOutline),
      audioDelayMs: rawAudioDelay == null
          ? 0
          : PlaybackPreferences.clampAudioDelayMs(rawAudioDelay),
      subtitleDelayMs: rawSubtitleDelay == null
          ? 0
          : PlaybackPreferences.clampSubtitleDelayMs(rawSubtitleDelay),
      scrobblingEnabled: _readBool(prefs, scrobblingEnabledKey, true),
      smartDownloadsEnabled: _readBool(prefs, smartDownloadsEnabledKey, false),
      miniPlayerEnabled: _readBool(prefs, miniPlayerEnabledKey, true),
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
    await prefs.setDouble(
      subtitleFontSizeKey,
      PlaybackPreferences.clampSubtitleFontSize(preferences.subtitleFontSize),
    );
    await prefs.setDouble(
      subtitleBackgroundOpacityKey,
      PlaybackPreferences.clampSubtitleBackgroundOpacity(
        preferences.subtitleBackgroundOpacity,
      ),
    );
    await prefs.setString(videoFitKey, preferences.videoFit.value);
    await prefs.setDouble(
      subtitlePositionKey,
      PlaybackPreferences.clampSubtitlePosition(preferences.subtitlePosition),
    );
    await prefs.setDouble(
      subtitleOutlineKey,
      PlaybackPreferences.clampSubtitleOutline(preferences.subtitleOutline),
    );
    await prefs.setInt(
      audioDelayMsKey,
      PlaybackPreferences.clampAudioDelayMs(preferences.audioDelayMs),
    );
    await prefs.setInt(
      subtitleDelayMsKey,
      PlaybackPreferences.clampSubtitleDelayMs(preferences.subtitleDelayMs),
    );
    await prefs.setBool(scrobblingEnabledKey, preferences.scrobblingEnabled);
    await prefs.setBool(
      smartDownloadsEnabledKey,
      preferences.smartDownloadsEnabled,
    );
    await prefs.setBool(miniPlayerEnabledKey, preferences.miniPlayerEnabled);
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
