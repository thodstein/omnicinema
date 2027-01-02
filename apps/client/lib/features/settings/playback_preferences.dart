import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../core/app_config.dart';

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

/// Video decoding mode passed to the playback engine (`hwdec` in mpv).
enum VideoDecoderMode {
  auto('auto', 'Авто'),
  hardware('hardware', 'Аппаратный'),
  software('software', 'Программный');

  const VideoDecoderMode(this.value, this.label);

  /// Persisted value.
  final String value;

  /// Russian UI label.
  final String label;

  /// Parses a persisted value; unknown/empty values fall back to [auto].
  static VideoDecoderMode parse(String? raw) {
    final normalized = (raw ?? '').trim().toLowerCase();
    for (final mode in VideoDecoderMode.values) {
      if (mode.value == normalized || mode.name == normalized) return mode;
    }
    return VideoDecoderMode.auto;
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
    this.decoderMode = VideoDecoderMode.auto,
    this.lowMemoryMode = false,
    this.posterCacheLimitMb = defaultPosterCacheLimitMb,
    this.realtimeSyncEnabled = true,
    this.killSwitchEnabled = true,
    this.heroTrailerEnabled = true,
    this.hdrToneMapping = true,
    this.dualSubtitlesEnabled = false,
    this.audioDevice = '',
    this.speedMonitorEnabled = true,
    this.networkSpeedThresholdKbps = defaultNetworkSpeedThresholdKbps,
    this.autoSwitchOnSlow = false,
    this.sponsorBlockCategories = defaultSponsorBlockCategories,
  });

  static const int defaultPosterCacheLimitMb = 256;
  static const int minPosterCacheLimitMb = 64;
  static const int maxPosterCacheLimitMb = 1024;

  static const int defaultNetworkSpeedThresholdKbps = 1500;
  static const int minNetworkSpeedThresholdKbps = 256;
  static const int maxNetworkSpeedThresholdKbps = 20000;

  /// Allowed SponsorBlock segment categories accepted by the player.
  static const List<String> allowedSponsorBlockCategories = <String>[
    'sponsor',
    'selfpromo',
    'interaction',
    'intro',
    'outro',
    'preview',
    'music_offtopic',
    'filler',
    'poi_highlight',
  ];

  /// Categories skipped by default (the classic SponsorBlock set).
  static const List<String> defaultSponsorBlockCategories = <String>[
    'sponsor',
    'selfpromo',
    'interaction',
    'intro',
    'outro',
  ];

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

  /// Clamps the poster image cache limit into 64..1024 MiB.
  static int clampPosterCacheLimitMb(int value) =>
      value.clamp(minPosterCacheLimitMb, maxPosterCacheLimitMb).toInt();

  /// Clamps the slow-network threshold into 256..20000 Kbit/s.
  static int clampNetworkSpeedThresholdKbps(int value) => value
      .clamp(minNetworkSpeedThresholdKbps, maxNetworkSpeedThresholdKbps)
      .toInt();

  /// Default realtime (PocketBase SSE) sync when the preference was never
  /// stored: on for Mobile/Desktop, off for the TV variant
  /// ([AppConfig.isTvVariant]).
  static bool defaultRealtimeSyncEnabled({bool? tvVariant}) =>
      !(tvVariant ?? AppConfig.isTvVariant);

  /// Default hero background trailer: on for Mobile/Desktop, off for the TV
  /// variant (weak TV boxes stay on the static hero).
  static bool defaultHeroTrailerEnabled({bool? tvVariant}) =>
      !(tvVariant ?? AppConfig.isTvVariant);

  /// Normalizes SponsorBlock categories: lowercase, trimmed, unknown values
  /// dropped, duplicates removed, original order kept. An empty list is valid
  /// and means SponsorBlock is disabled.
  static List<String> normalizeSponsorBlockCategories(Iterable<Object?> raw) {
    final result = <String>[];
    for (final item in raw) {
      if (item is! String) continue;
      final normalized = item.trim().toLowerCase();
      if (normalized.isEmpty) continue;
      if (!allowedSponsorBlockCategories.contains(normalized)) continue;
      if (result.contains(normalized)) continue;
      result.add(normalized);
    }
    return List<String>.unmodifiable(result);
  }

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

  /// Video decoder preference (`hwdec` on mpv: auto-safe/auto/no).
  final VideoDecoderMode decoderMode;

  /// Low-memory mode: caps the poster cache (96 MiB) and the image cache entry
  /// count.
  final bool lowMemoryMode;

  /// Poster image cache limit in MiB (64..1024, default 256); clamped further
  /// to 96 MiB while [lowMemoryMode] is on.
  final int posterCacheLimitMb;

  /// Receive account/settings updates from PocketBase in real time (SSE)
  /// instead of polling or manual refresh.
  final bool realtimeSyncEnabled;

  /// Block network traffic when the VPN tunnel drops (Android kill-switch).
  final bool killSwitchEnabled;

  /// Show a muted background trailer on the home hero (off on weak TV boxes).
  final bool heroTrailerEnabled;

  /// Apply HDR tone mapping for SDR displays.
  final bool hdrToneMapping;

  /// Render two subtitle tracks at once (dual subtitles).
  final bool dualSubtitlesEnabled;

  /// Preferred audio output device id/name (`''` = system default).
  final String audioDevice;

  /// Show the network speed HUD and watch the stream bitrate.
  final bool speedMonitorEnabled;

  /// Bitrate threshold in Kbit/s below which the stream counts as slow
  /// (256..20000, default 1500).
  final int networkSpeedThresholdKbps;

  /// Switch to an HLS balancer automatically when the network is slow.
  final bool autoSwitchOnSlow;

  /// SponsorBlock segment categories to skip. Empty list = disabled.
  final List<String> sponsorBlockCategories;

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
    VideoDecoderMode? decoderMode,
    bool? lowMemoryMode,
    int? posterCacheLimitMb,
    bool? realtimeSyncEnabled,
    bool? killSwitchEnabled,
    bool? heroTrailerEnabled,
    bool? hdrToneMapping,
    bool? dualSubtitlesEnabled,
    String? audioDevice,
    bool? speedMonitorEnabled,
    int? networkSpeedThresholdKbps,
    bool? autoSwitchOnSlow,
    List<String>? sponsorBlockCategories,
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
      decoderMode: decoderMode ?? this.decoderMode,
      lowMemoryMode: lowMemoryMode ?? this.lowMemoryMode,
      posterCacheLimitMb: posterCacheLimitMb ?? this.posterCacheLimitMb,
      realtimeSyncEnabled: realtimeSyncEnabled ?? this.realtimeSyncEnabled,
      killSwitchEnabled: killSwitchEnabled ?? this.killSwitchEnabled,
      heroTrailerEnabled: heroTrailerEnabled ?? this.heroTrailerEnabled,
      hdrToneMapping: hdrToneMapping ?? this.hdrToneMapping,
      dualSubtitlesEnabled: dualSubtitlesEnabled ?? this.dualSubtitlesEnabled,
      audioDevice: (audioDevice ?? this.audioDevice).trim(),
      speedMonitorEnabled: speedMonitorEnabled ?? this.speedMonitorEnabled,
      networkSpeedThresholdKbps: clampNetworkSpeedThresholdKbps(
        networkSpeedThresholdKbps ?? this.networkSpeedThresholdKbps,
      ),
      autoSwitchOnSlow: autoSwitchOnSlow ?? this.autoSwitchOnSlow,
      sponsorBlockCategories: normalizeSponsorBlockCategories(
        sponsorBlockCategories ?? this.sponsorBlockCategories,
      ),
    );
  }

  /// Serializes all playback preferences (used for sync/backup payloads).
  Map<String, dynamic> toJson() => <String, dynamic>{
    'preferred_studio': preferredStudio,
    'preferred_quality': preferredQuality,
    'auto_skip_intro': autoSkipIntro,
    'still_watching_enabled': stillWatchingEnabled,
    'still_watching_minutes': stillWatchingMinutes,
    'still_watching_episodes': stillWatchingEpisodes,
    'afr_enabled': afrEnabled,
    'audio_passthrough': audioPassthrough,
    'subtitle_font_size': subtitleFontSize,
    'subtitle_background_opacity': subtitleBackgroundOpacity,
    'video_fit': videoFit.value,
    'subtitle_position': subtitlePosition,
    'subtitle_outline': subtitleOutline,
    'audio_delay_ms': audioDelayMs,
    'subtitle_delay_ms': subtitleDelayMs,
    'scrobbling_enabled': scrobblingEnabled,
    'smart_downloads_enabled': smartDownloadsEnabled,
    'mini_player_enabled': miniPlayerEnabled,
    'decoder_mode': decoderMode.value,
    'low_memory_mode': lowMemoryMode,
    'poster_cache_limit_mb': posterCacheLimitMb,
    'realtime_sync_enabled': realtimeSyncEnabled,
    'kill_switch_enabled': killSwitchEnabled,
    'hero_trailer_enabled': heroTrailerEnabled,
    'hdr_tone_mapping': hdrToneMapping,
    'dual_subtitles_enabled': dualSubtitlesEnabled,
    'audio_device': audioDevice.trim(),
    'speed_monitor_enabled': speedMonitorEnabled,
    'network_speed_threshold_kbps': networkSpeedThresholdKbps,
    'auto_switch_on_slow': autoSwitchOnSlow,
    'sponsor_block_categories': normalizeSponsorBlockCategories(
      sponsorBlockCategories,
    ),
  };

  static bool _jsonBool(Object? raw, bool fallback) =>
      raw is bool ? raw : fallback;

  static int? _jsonInt(Object? raw) {
    if (raw is int) return raw;
    if (raw is num) return raw.toInt();
    if (raw is String) return int.tryParse(raw.trim());
    return null;
  }

  static double? _jsonDouble(Object? raw) {
    if (raw is num && raw.isFinite) return raw.toDouble();
    if (raw is String) {
      final parsed = double.tryParse(raw.trim());
      if (parsed != null && parsed.isFinite) return parsed;
    }
    return null;
  }

  static String _jsonString(Object? raw) => raw is String ? raw.trim() : '';

  /// Restores preferences from [toJson] output. Missing fields keep their
  /// defaults (backwards compatible with older payloads), unknown decoder
  /// values fall back to [VideoDecoderMode.auto], and out-of-range values are
  /// clamped.
  factory PlaybackPreferences.fromJson(Object? raw) {
    if (raw is! Map) return const PlaybackPreferences();
    final minutes =
        _jsonInt(raw['still_watching_minutes']) ??
        SharedPlaybackPreferencesStore.defaultStillWatchingMinutes;
    final episodes =
        _jsonInt(raw['still_watching_episodes']) ??
        SharedPlaybackPreferencesStore.defaultStillWatchingEpisodes;
    final rawFontSize = _jsonDouble(raw['subtitle_font_size']);
    final rawOpacity = _jsonDouble(raw['subtitle_background_opacity']);
    final rawPosition = _jsonDouble(raw['subtitle_position']);
    final rawOutline = _jsonDouble(raw['subtitle_outline']);
    final rawAudioDelay = _jsonInt(raw['audio_delay_ms']);
    final rawSubtitleDelay = _jsonInt(raw['subtitle_delay_ms']);
    final rawPosterLimit = _jsonInt(raw['poster_cache_limit_mb']);
    final rawSpeedThreshold = _jsonInt(raw['network_speed_threshold_kbps']);
    final rawSponsorCategories = raw['sponsor_block_categories'];
    final sponsorCategories = rawSponsorCategories is List
        ? normalizeSponsorBlockCategories(rawSponsorCategories)
        : rawSponsorCategories is String
        ? normalizeSponsorBlockCategories(rawSponsorCategories.split(','))
        : defaultSponsorBlockCategories;
    return PlaybackPreferences(
      preferredStudio: _jsonString(raw['preferred_studio']),
      preferredQuality: _jsonString(raw['preferred_quality']),
      autoSkipIntro: _jsonBool(raw['auto_skip_intro'], false),
      stillWatchingEnabled: _jsonBool(raw['still_watching_enabled'], true),
      stillWatchingMinutes: minutes > 0
          ? minutes
          : SharedPlaybackPreferencesStore.defaultStillWatchingMinutes,
      stillWatchingEpisodes: episodes > 0
          ? episodes
          : SharedPlaybackPreferencesStore.defaultStillWatchingEpisodes,
      afrEnabled: _jsonBool(raw['afr_enabled'], false),
      audioPassthrough: _jsonBool(raw['audio_passthrough'], false),
      subtitleFontSize: rawFontSize == null
          ? defaultSubtitleFontSize
          : clampSubtitleFontSize(rawFontSize),
      subtitleBackgroundOpacity: rawOpacity == null
          ? defaultSubtitleBackgroundOpacity
          : clampSubtitleBackgroundOpacity(rawOpacity),
      videoFit: VideoFitMode.parse(_jsonString(raw['video_fit'])),
      subtitlePosition: rawPosition == null
          ? defaultSubtitlePosition
          : clampSubtitlePosition(rawPosition),
      subtitleOutline: rawOutline == null
          ? defaultSubtitleOutline
          : clampSubtitleOutline(rawOutline),
      audioDelayMs: rawAudioDelay == null
          ? 0
          : clampAudioDelayMs(rawAudioDelay),
      subtitleDelayMs: rawSubtitleDelay == null
          ? 0
          : clampSubtitleDelayMs(rawSubtitleDelay),
      scrobblingEnabled: _jsonBool(raw['scrobbling_enabled'], true),
      smartDownloadsEnabled: _jsonBool(raw['smart_downloads_enabled'], false),
      miniPlayerEnabled: _jsonBool(raw['mini_player_enabled'], true),
      decoderMode: VideoDecoderMode.parse(_jsonString(raw['decoder_mode'])),
      lowMemoryMode: _jsonBool(raw['low_memory_mode'], false),
      posterCacheLimitMb: rawPosterLimit == null
          ? defaultPosterCacheLimitMb
          : clampPosterCacheLimitMb(rawPosterLimit),
      realtimeSyncEnabled: _jsonBool(
        raw['realtime_sync_enabled'],
        defaultRealtimeSyncEnabled(),
      ),
      killSwitchEnabled: _jsonBool(raw['kill_switch_enabled'], true),
      heroTrailerEnabled: _jsonBool(
        raw['hero_trailer_enabled'],
        defaultHeroTrailerEnabled(),
      ),
      hdrToneMapping: _jsonBool(raw['hdr_tone_mapping'], true),
      dualSubtitlesEnabled: _jsonBool(raw['dual_subtitles_enabled'], false),
      audioDevice: _jsonString(raw['audio_device']),
      speedMonitorEnabled: _jsonBool(raw['speed_monitor_enabled'], true),
      networkSpeedThresholdKbps: rawSpeedThreshold == null
          ? defaultNetworkSpeedThresholdKbps
          : clampNetworkSpeedThresholdKbps(rawSpeedThreshold),
      autoSwitchOnSlow: _jsonBool(raw['auto_switch_on_slow'], false),
      sponsorBlockCategories: sponsorCategories,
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
      other.miniPlayerEnabled == miniPlayerEnabled &&
      other.decoderMode == decoderMode &&
      other.lowMemoryMode == lowMemoryMode &&
      other.posterCacheLimitMb == posterCacheLimitMb &&
      other.realtimeSyncEnabled == realtimeSyncEnabled &&
      other.killSwitchEnabled == killSwitchEnabled &&
      other.heroTrailerEnabled == heroTrailerEnabled &&
      other.hdrToneMapping == hdrToneMapping &&
      other.dualSubtitlesEnabled == dualSubtitlesEnabled &&
      other.audioDevice == audioDevice &&
      other.speedMonitorEnabled == speedMonitorEnabled &&
      other.networkSpeedThresholdKbps == networkSpeedThresholdKbps &&
      other.autoSwitchOnSlow == autoSwitchOnSlow &&
      listEquals(other.sponsorBlockCategories, sponsorBlockCategories);

  @override
  int get hashCode => Object.hashAll(<Object?>[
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
    decoderMode,
    lowMemoryMode,
    posterCacheLimitMb,
    realtimeSyncEnabled,
    killSwitchEnabled,
    heroTrailerEnabled,
    hdrToneMapping,
    dualSubtitlesEnabled,
    audioDevice,
    speedMonitorEnabled,
    networkSpeedThresholdKbps,
    autoSwitchOnSlow,
    Object.hashAll(sponsorBlockCategories),
  ]);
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
  static const String decoderModeKey = 'playback.decoder_mode';
  static const String lowMemoryModeKey = 'playback.low_memory_mode';
  static const String posterCacheLimitMbKey = 'playback.poster_cache_limit_mb';
  static const String realtimeSyncEnabledKey = 'playback.realtime_sync_enabled';
  static const String killSwitchEnabledKey = 'playback.kill_switch_enabled';
  static const String heroTrailerEnabledKey = 'playback.hero_trailer_enabled';
  static const String hdrToneMappingKey = 'playback.hdr_tone_mapping';
  static const String dualSubtitlesEnabledKey =
      'playback.dual_subtitles_enabled';
  static const String audioDeviceKey = 'playback.audio_device';
  static const String speedMonitorEnabledKey = 'playback.speed_monitor_enabled';
  static const String networkSpeedThresholdKbpsKey =
      'playback.network_speed_threshold_kbps';
  static const String autoSwitchOnSlowKey = 'playback.auto_switch_on_slow';
  static const String sponsorBlockCategoriesKey =
      'playback.sponsor_block_categories';

  static const int defaultStillWatchingMinutes = 120;
  static const int defaultStillWatchingEpisodes = 2;

  /// Poster cache limit (MiB) used by the TV build before the user stores
  /// their own value: low-RAM Android TV boxes keep far fewer decoded posters.
  static const int tvPosterCacheLimitMb = 128;

  /// Default low-memory mode for the current build when
  /// `playback.low_memory_mode` was never stored: on for the TV variant
  /// ([AppConfig.isTvVariant]), off elsewhere.
  static bool defaultLowMemoryMode({bool? tvVariant}) =>
      tvVariant ?? AppConfig.isTvVariant;

  /// Default poster cache limit (MiB) for the current build when
  /// `playback.poster_cache_limit_mb` was never stored: [tvPosterCacheLimitMb]
  /// on the TV variant, [PlaybackPreferences.defaultPosterCacheLimitMb]
  /// elsewhere. Combined with [defaultLowMemoryMode] the effective TV budget
  /// is capped to 96 MiB by `effectivePosterCacheLimitMb`.
  static int defaultPosterCacheLimitMb({bool? tvVariant}) =>
      (tvVariant ?? AppConfig.isTvVariant)
      ? tvPosterCacheLimitMb
      : PlaybackPreferences.defaultPosterCacheLimitMb;

  /// Convenience forwarder of [PlaybackPreferences.defaultRealtimeSyncEnabled].
  static bool defaultRealtimeSyncEnabled({bool? tvVariant}) =>
      PlaybackPreferences.defaultRealtimeSyncEnabled(tvVariant: tvVariant);

  /// Convenience forwarder of [PlaybackPreferences.defaultHeroTrailerEnabled].
  static bool defaultHeroTrailerEnabled({bool? tvVariant}) =>
      PlaybackPreferences.defaultHeroTrailerEnabled(tvVariant: tvVariant);

  /// Convenience forwarder of
  /// [PlaybackPreferences.clampNetworkSpeedThresholdKbps].
  static int clampNetworkSpeedThresholdKbps(int value) =>
      PlaybackPreferences.clampNetworkSpeedThresholdKbps(value);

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

  static String? _readString(SharedPreferences prefs, String key) {
    try {
      final value = prefs.get(key);
      if (value is String) return value;
    } catch (_) {
      // Corrupt value -> fall back to the default.
    }
    return null;
  }

  @override
  Future<PlaybackPreferences> load() async {
    final prefs = await _prefs();
    if (prefs == null) {
      // Without persisted storage the platform defaults apply (TV builds start
      // in low-memory mode with the tighter poster cache).
      return PlaybackPreferences(
        lowMemoryMode: defaultLowMemoryMode(),
        posterCacheLimitMb: defaultPosterCacheLimitMb(),
        realtimeSyncEnabled: defaultRealtimeSyncEnabled(),
        heroTrailerEnabled: defaultHeroTrailerEnabled(),
      );
    }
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
    final rawPosterLimit = _readInt(prefs, posterCacheLimitMbKey);
    final rawSpeedThreshold = _readInt(prefs, networkSpeedThresholdKbpsKey);
    final rawAudioDevice = _readString(prefs, audioDeviceKey);
    final rawSponsorCategories = _readString(prefs, sponsorBlockCategoriesKey);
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
      decoderMode: VideoDecoderMode.parse(_readString(prefs, decoderModeKey)),
      // Stored user values always win; the TV low-memory defaults only fill
      // in for keys the user never saved.
      lowMemoryMode: _readBool(prefs, lowMemoryModeKey, defaultLowMemoryMode()),
      posterCacheLimitMb: rawPosterLimit == null
          ? defaultPosterCacheLimitMb()
          : PlaybackPreferences.clampPosterCacheLimitMb(rawPosterLimit),
      realtimeSyncEnabled: _readBool(
        prefs,
        realtimeSyncEnabledKey,
        defaultRealtimeSyncEnabled(),
      ),
      killSwitchEnabled: _readBool(prefs, killSwitchEnabledKey, true),
      heroTrailerEnabled: _readBool(
        prefs,
        heroTrailerEnabledKey,
        defaultHeroTrailerEnabled(),
      ),
      hdrToneMapping: _readBool(prefs, hdrToneMappingKey, true),
      dualSubtitlesEnabled: _readBool(prefs, dualSubtitlesEnabledKey, false),
      audioDevice: (rawAudioDevice ?? '').trim(),
      speedMonitorEnabled: _readBool(prefs, speedMonitorEnabledKey, true),
      networkSpeedThresholdKbps: rawSpeedThreshold == null
          ? PlaybackPreferences.defaultNetworkSpeedThresholdKbps
          : PlaybackPreferences.clampNetworkSpeedThresholdKbps(
              rawSpeedThreshold,
            ),
      autoSwitchOnSlow: _readBool(prefs, autoSwitchOnSlowKey, false),
      sponsorBlockCategories: rawSponsorCategories == null
          ? PlaybackPreferences.defaultSponsorBlockCategories
          : PlaybackPreferences.normalizeSponsorBlockCategories(
              rawSponsorCategories.split(','),
            ),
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
    await prefs.setString(decoderModeKey, preferences.decoderMode.value);
    await prefs.setBool(lowMemoryModeKey, preferences.lowMemoryMode);
    await prefs.setInt(
      posterCacheLimitMbKey,
      PlaybackPreferences.clampPosterCacheLimitMb(
        preferences.posterCacheLimitMb,
      ),
    );
    await prefs.setBool(
      realtimeSyncEnabledKey,
      preferences.realtimeSyncEnabled,
    );
    await prefs.setBool(killSwitchEnabledKey, preferences.killSwitchEnabled);
    await prefs.setBool(heroTrailerEnabledKey, preferences.heroTrailerEnabled);
    await prefs.setBool(hdrToneMappingKey, preferences.hdrToneMapping);
    await prefs.setBool(
      dualSubtitlesEnabledKey,
      preferences.dualSubtitlesEnabled,
    );
    await prefs.setString(audioDeviceKey, preferences.audioDevice.trim());
    await prefs.setBool(
      speedMonitorEnabledKey,
      preferences.speedMonitorEnabled,
    );
    await prefs.setInt(
      networkSpeedThresholdKbpsKey,
      PlaybackPreferences.clampNetworkSpeedThresholdKbps(
        preferences.networkSpeedThresholdKbps,
      ),
    );
    await prefs.setBool(autoSwitchOnSlowKey, preferences.autoSwitchOnSlow);
    await prefs.setString(
      sponsorBlockCategoriesKey,
      PlaybackPreferences.normalizeSponsorBlockCategories(
        preferences.sponsorBlockCategories,
      ).join(','),
    );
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
