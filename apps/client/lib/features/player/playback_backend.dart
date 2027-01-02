import 'package:flutter/widgets.dart';

import '../settings/playback_preferences.dart';

/// A selectable audio or subtitle track exposed by a playback backend.
class MediaTrackInfo {
  const MediaTrackInfo({
    required this.id,
    required this.kind,
    this.title = '',
    this.language = '',
    this.isExternal = false,
    this.isDefault = false,
  });

  final String id;

  /// `audio` or `subtitle`.
  final String kind;
  final String title;
  final String language;
  final bool isExternal;
  final bool isDefault;

  String get displayTitle {
    final label = title.trim().isNotEmpty ? title.trim() : id;
    if (language.trim().isEmpty) return label;
    final lang = languageLabel(language);
    if (label.toLowerCase().contains(lang.toLowerCase())) return label;
    return '$label ($lang)';
  }

  static String languageLabel(String code) {
    switch (code.trim().toLowerCase()) {
      case 'rus':
      case 'ru':
        return 'русский';
      case 'eng':
      case 'en':
        return 'английский';
      case 'ukr':
      case 'uk':
        return 'украинский';
      case 'jpn':
      case 'ja':
        return 'японский';
      case 'kor':
      case 'ko':
        return 'корейский';
      case 'chi':
      case 'zho':
      case 'zh':
        return 'китайский';
      case 'spa':
      case 'es':
        return 'испанский';
      case 'fre':
      case 'fra':
      case 'fr':
        return 'французский';
      case 'ger':
      case 'deu':
      case 'de':
        return 'немецкий';
      default:
        return code.trim();
    }
  }
}

/// A chapter marker from the media container (MKV chapters).
class PlaybackChapter {
  const PlaybackChapter({required this.start, this.title = ''});

  final Duration start;
  final String title;
}

/// Audio output device exposed by a playback backend (mpv
/// `audio-device-list` entry).
class AudioDeviceOption {
  const AudioDeviceOption({required this.name, this.description = ''});

  /// Backend-specific device identifier passed to
  /// [PlaybackBackend.setAudioDevice] (mpv `audio-device` value).
  final String name;

  /// Human-readable device description.
  final String description;
}

/// Immutable snapshot of a playback engine state.
class PlaybackSnapshot {
  const PlaybackSnapshot({
    this.playing = false,
    this.buffering = false,
    this.completed = false,
    this.position = Duration.zero,
    this.duration = Duration.zero,
    this.volume = 100,
    this.rate = 1,
    this.audioTracks = const [],
    this.subtitleTracks = const [],
    this.audioTrackId = 'auto',
    this.subtitleTrackId = 'auto',
    this.chapters = const [],
    this.error = '',
    this.ready = false,
    this.videoFps = 0,
  });

  final bool playing;
  final bool buffering;
  final bool completed;
  final Duration position;
  final Duration duration;

  /// Volume 0..100.
  final double volume;
  final double rate;
  final List<MediaTrackInfo> audioTracks;
  final List<MediaTrackInfo> subtitleTracks;
  final String audioTrackId;
  final String subtitleTrackId;
  final List<PlaybackChapter> chapters;
  final String error;
  final bool ready;

  /// Detected video frame rate (fps); 0 when unknown/unavailable.
  final double videoFps;

  PlaybackSnapshot copyWith({
    bool? playing,
    bool? buffering,
    bool? completed,
    Duration? position,
    Duration? duration,
    double? volume,
    double? rate,
    List<MediaTrackInfo>? audioTracks,
    List<MediaTrackInfo>? subtitleTracks,
    String? audioTrackId,
    String? subtitleTrackId,
    List<PlaybackChapter>? chapters,
    String? error,
    bool? ready,
    double? videoFps,
  }) {
    return PlaybackSnapshot(
      playing: playing ?? this.playing,
      buffering: buffering ?? this.buffering,
      completed: completed ?? this.completed,
      position: position ?? this.position,
      duration: duration ?? this.duration,
      volume: volume ?? this.volume,
      rate: rate ?? this.rate,
      audioTracks: audioTracks ?? this.audioTracks,
      subtitleTracks: subtitleTracks ?? this.subtitleTracks,
      audioTrackId: audioTrackId ?? this.audioTrackId,
      subtitleTrackId: subtitleTrackId ?? this.subtitleTrackId,
      chapters: chapters ?? this.chapters,
      error: error ?? this.error,
      ready: ready ?? this.ready,
      videoFps: videoFps ?? this.videoFps,
    );
  }
}

/// Platform-independent playback engine contract.
///
/// The app uses `MediaKitBackend` (libmpv/HTML video); tests inject a fake
/// implementation so controller logic (failover, RU tracks, ducking, progress)
/// is verified without native libraries.
abstract class PlaybackBackend extends ChangeNotifier {
  PlaybackSnapshot get snapshot;

  /// Visual surface for video playback (audio-only backends return an empty box).
  Widget buildVideoSurface(BuildContext context);

  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  });

  Future<void> play();
  Future<void> pause();
  Future<void> seek(Duration position);
  Future<void> setVolume(double volume);
  Future<void> setRate(double rate);
  Future<void> selectAudioTrack(String id);
  Future<void> selectSubtitleTrack(String id);

  /// Registers an in-memory subtitle track and selects it when [select] is true.
  Future<void> loadSubtitleData(
    String data, {
    required String id,
    String title = '',
    String language = '',
    bool select = true,
  });

  /// Enables/disables compressed audio passthrough (Dolby/DTS bitstream).
  /// Backends without support keep the default no-op behavior.
  Future<void> setAudioPassthrough(bool enabled) async {}

  /// Updates subtitle rendering style: font size in logical pixels (16..48)
  /// and background opacity (0..0.9). Backends without support keep the
  /// default no-op behavior.
  Future<void> setSubtitleStyle({
    required double fontSize,
    required double backgroundOpacity,
  }) async {}

  /// Changes how video frames are fitted into the surface. Backends without
  /// support keep the default no-op behavior.
  Future<void> setVideoFit(VideoFitMode fit) async {}

  /// Shifts the audio track by [milliseconds] (negative = audio earlier,
  /// positive = audio later). Backends without support keep the default
  /// no-op behavior.
  Future<void> setAudioDelay(int milliseconds) async {}

  /// Shifts subtitles by [milliseconds] (negative = subtitles earlier,
  /// positive = subtitles later). Backends without support keep the default
  /// no-op behavior.
  Future<void> setSubtitleDelay(int milliseconds) async {}

  /// Updates subtitle vertical position ([position] = percent from the bottom
  /// edge, 0..50) and outline thickness ([outline], 0..4). Backends without
  /// support keep the default no-op behavior.
  Future<void> setSubtitlePresentation({
    double position = 10,
    double outline = 1,
  }) async {}

  /// Selects how video frames are decoded (`hwdec` on mpv): automatic,
  /// hardware or software. Backends without support keep the default no-op
  /// behavior.
  Future<void> setVideoDecoderMode(VideoDecoderMode mode) async {}

  /// Routes media HTTP(S) requests through [proxyUrl] (desktop VPN sidecar
  /// `http://127.0.0.1:<port>`), or clears the proxy when `null`. Backends
  /// without support keep the default no-op behavior.
  Future<void> setHttpProxy(String? proxyUrl) async {}

  /// Enables/disables HDR tone mapping, the HDR colorspace hint and debanding
  /// (`tone-mapping`, `target-colorspace-hint`, `deband` in mpv). Backends
  /// without support keep the default no-op behavior.
  Future<void> setToneMapping(bool enabled) async {}

  /// Selects the secondary (dual) subtitle track by mpv track [trackId], or
  /// disables it when `null` (`secondary-sid`). Backends without support keep
  /// the default no-op behavior.
  Future<void> setSecondarySubtitle(int? trackId) async {}

  /// Routes audio output to the device named [deviceName] (`auto` when `null`
  /// or blank, mpv `audio-device`). Backends without support keep the default
  /// no-op behavior.
  Future<void> setAudioDevice(String? deviceName) async {}

  /// Lists available audio output devices. Backends without support return an
  /// empty list.
  Future<List<AudioDeviceOption>> audioDevices() async =>
      const <AudioDeviceOption>[];

  Future<void> close();
}

typedef PlaybackBackendFactory = PlaybackBackend Function();

/// Human-readable time `mm:ss` / `h:mm:ss` used by player controls.
String formatPlaybackTime(Duration value) {
  if (value.isNegative) value = Duration.zero;
  final hours = value.inHours;
  final minutes = value.inMinutes.remainder(60);
  final seconds = value.inSeconds.remainder(60);
  String two(int n) => n.toString().padLeft(2, '0');
  if (hours > 0) return '$hours:${two(minutes)}:${two(seconds)}';
  return '${two(minutes)}:${two(seconds)}';
}
