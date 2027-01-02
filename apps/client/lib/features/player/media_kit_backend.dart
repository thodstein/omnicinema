import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';

import '../settings/playback_preferences.dart';
import 'hdr_properties.dart';
import 'mpv_chapters.dart';
import 'mpv_chapters_observer.dart';
import 'media_proxy_policy.dart';
import 'mpv_fps.dart';
import 'mpv_property.dart';
import 'playback_backend.dart';

/// Real playback engine backed by media_kit (libmpv on native, `<video>` on web).
class MediaKitBackend extends PlaybackBackend {
  /// [player] is an optional pre-built media_kit player used by tests (a
  /// platform double without libmpv); production callers omit it.
  MediaKitBackend({bool video = true, Player? player})
    : _videoEnabled = video,
      _player =
          player ??
          Player(
            configuration: const PlayerConfiguration(title: 'OmniCinema'),
          ) {
    if (_videoEnabled) {
      _videoController = VideoController(_player);
    }
    _bind();
  }

  final bool _videoEnabled;
  final Player _player;
  VideoController? _videoController;

  PlaybackSnapshot _snapshot = const PlaybackSnapshot();
  final List<StreamSubscription<dynamic>> _subscriptions = [];
  final Map<String, _ExternalSubtitle> _externalSubtitles = {};
  String? _selectedSubtitleId;
  bool _closed = false;
  bool _chaptersObserving = false;
  bool _fpsObserving = false;
  double _estimatedFps = 0;
  double _containerFps = 0;
  bool _audioPassthrough = false;
  String? _httpProxy;
  String? _currentUrl;
  final MpvHttpProxyTracker _httpProxyTracker = MpvHttpProxyTracker();
  double _subtitleFontSize = PlaybackPreferences.defaultSubtitleFontSize;
  double _subtitleBackgroundOpacity =
      PlaybackPreferences.defaultSubtitleBackgroundOpacity;
  VideoFitMode _videoFit = VideoFitMode.contain;
  int _audioDelayMs = 0;
  int _subtitleDelayMs = 0;
  double _subtitlePosition = PlaybackPreferences.defaultSubtitlePosition;
  double _subtitleOutline = PlaybackPreferences.defaultSubtitleOutline;
  VideoDecoderMode _decoderMode = VideoDecoderMode.auto;
  bool _toneMappingEnabled = true;
  int? _secondarySubtitleId;
  String? _audioDevice;

  /// mpv `hwdec` value for [mode].
  ///
  /// Адаптировано из donors/Nova / TVBoxOSC / Kazumi (выбор декодера) —
  /// реализация на Dart с нуля (docs/11_OPEN_SOURCE_DONORS.md §6).
  static String mpvHwdec(VideoDecoderMode mode) {
    switch (mode) {
      case VideoDecoderMode.auto:
        return 'auto-safe';
      case VideoDecoderMode.hardware:
        return 'auto';
      case VideoDecoderMode.software:
        return 'no';
    }
  }

  @override
  PlaybackSnapshot get snapshot => _snapshot;

  void _bind() {
    final stream = _player.stream;
    _subscriptions.addAll([
      stream.position.listen((value) => _update(position: value)),
      stream.duration.listen((value) => _update(duration: value)),
      stream.playing.listen((value) => _update(playing: value)),
      stream.buffering.listen((value) => _update(buffering: value)),
      stream.completed.listen((value) => _update(completed: value)),
      stream.volume.listen((value) => _update(volume: value)),
      stream.rate.listen((value) => _update(rate: value)),
      stream.tracks.listen((_) => _emit()),
      stream.track.listen((_) => _emit()),
      stream.error.listen((message) {
        if (_closed) return;
        _snapshot = _snapshot.copyWith(error: message);
        notifyListeners();
      }),
    ]);
  }

  void _update({
    Duration? position,
    Duration? duration,
    bool? playing,
    bool? buffering,
    bool? completed,
    double? volume,
    double? rate,
  }) {
    if (_closed) return;
    _snapshot = _snapshot.copyWith(
      position: position,
      duration: duration,
      playing: playing,
      buffering: buffering,
      completed: completed,
      volume: volume,
      rate: rate,
    );
    notifyListeners();
  }

  void _emit() {
    if (_closed) return;
    final state = _player.state;
    final audio = state.tracks.audio
        .where((t) => t.id != 'auto' && t.id != 'no')
        .map(
          (t) => MediaTrackInfo(
            id: t.id,
            kind: 'audio',
            title: t.title ?? '',
            language: t.language ?? '',
            isDefault: t.isDefault ?? false,
          ),
        )
        .toList(growable: false);
    final externalTitles = _externalSubtitles.values
        .map((e) => e.title)
        .where((t) => t.isNotEmpty)
        .toSet();
    final embeddedSubtitles = state.tracks.subtitle
        .where(
          (t) =>
              t.id != 'auto' &&
              t.id != 'no' &&
              !(t.title != null && externalTitles.contains(t.title)),
        )
        .map(
          (t) => MediaTrackInfo(
            id: t.id,
            kind: 'subtitle',
            title: t.title ?? '',
            language: t.language ?? '',
            isDefault: t.isDefault ?? false,
          ),
        )
        .toList();
    final external = _externalSubtitles.entries
        .map(
          (e) => MediaTrackInfo(
            id: e.key,
            kind: 'subtitle',
            title: e.value.title,
            language: e.value.language,
            isExternal: true,
          ),
        )
        .toList(growable: false);
    var subtitleTrackId = _selectedSubtitleId ?? state.track.subtitle.id;
    if (subtitleTrackId == 'auto' && external.isNotEmpty) {
      // keep auto until the user selects a track explicitly
    }
    final currentAudio = state.track.audio.id;
    _snapshot = _snapshot.copyWith(
      ready: true,
      audioTracks: audio,
      subtitleTracks: [...embeddedSubtitles, ...external],
      audioTrackId: currentAudio,
      subtitleTrackId: subtitleTrackId,
      position: state.position,
      duration: state.duration,
      playing: state.playing,
      buffering: state.buffering,
      completed: state.completed,
      volume: state.volume,
      rate: state.rate,
    );
    notifyListeners();
  }

  @override
  Widget buildVideoSurface(BuildContext context) {
    final controller = _videoController;
    if (controller == null) return const SizedBox.shrink();
    final fit = switch (_videoFit) {
      VideoFitMode.contain => BoxFit.contain,
      VideoFitMode.cover => BoxFit.cover,
      VideoFitMode.fill => BoxFit.fill,
    };
    final subtitleBackground = _subtitleBackgroundOpacity <= 0
        ? Colors.transparent
        : Colors.black.withValues(alpha: _subtitleBackgroundOpacity);
    final outline = _subtitleOutline;
    final shadows = outline <= 0
        ? null
        : <Shadow>[
            for (final offset in const <Offset>[
              Offset(-1, -1),
              Offset(0, -1),
              Offset(1, -1),
              Offset(-1, 0),
              Offset(1, 0),
              Offset(-1, 1),
              Offset(0, 1),
              Offset(1, 1),
            ])
              Shadow(
                offset: Offset(offset.dx * outline, offset.dy * outline),
                color: Colors.black,
              ),
          ];
    // The HTML <video> path (web) renders subtitles with this configuration;
    // on native libmpv renders ASS/WebVTT itself and receives `sub-pos` /
    // `sub-outline-size` through mpv properties instead.
    return LayoutBuilder(
      builder: (context, constraints) {
        final height =
            constraints.maxHeight.isFinite && constraints.maxHeight > 0
            ? constraints.maxHeight
            : MediaQuery.maybeSizeOf(context)?.height ?? 0;
        final bottomPadding =
            height *
                (PlaybackPreferences.clampSubtitlePosition(_subtitlePosition) /
                    100) +
            16;
        return Video(
          controller: controller,
          controls: NoVideoControls,
          fit: fit,
          fill: Colors.black,
          wakelock: true,
          subtitleViewConfiguration: SubtitleViewConfiguration(
            style: TextStyle(
              height: 1.35,
              fontSize: _subtitleFontSize,
              color: Colors.white,
              fontWeight: FontWeight.w600,
              backgroundColor: subtitleBackground,
              shadows: shadows,
            ),
            padding: EdgeInsets.fromLTRB(24, 0, 24, bottomPadding),
          ),
        );
      },
    );
  }

  @override
  Future<void> setSubtitleStyle({
    required double fontSize,
    required double backgroundOpacity,
  }) async {
    _subtitleFontSize = PlaybackPreferences.clampSubtitleFontSize(fontSize);
    _subtitleBackgroundOpacity =
        PlaybackPreferences.clampSubtitleBackgroundOpacity(backgroundOpacity);
    if (!_closed) notifyListeners();
  }

  @override
  Future<void> setVideoFit(VideoFitMode fit) async {
    _videoFit = fit;
    if (!_closed) notifyListeners();
  }

  @override
  Future<void> setAudioDelay(int milliseconds) async {
    _audioDelayMs = PlaybackPreferences.clampAudioDelayMs(milliseconds);
    await _applyAudioDelayProperty();
    if (!_closed) notifyListeners();
  }

  @override
  Future<void> setSubtitleDelay(int milliseconds) async {
    _subtitleDelayMs = PlaybackPreferences.clampSubtitleDelayMs(milliseconds);
    await _applySubtitleDelayProperty();
    if (!_closed) notifyListeners();
  }

  @override
  Future<void> setSubtitlePresentation({
    double position = 10,
    double outline = 1,
  }) async {
    _subtitlePosition = PlaybackPreferences.clampSubtitlePosition(position);
    _subtitleOutline = PlaybackPreferences.clampSubtitleOutline(outline);
    await _applySubtitleLayoutProperties();
    if (!_closed) notifyListeners();
  }

  @override
  Future<void> setVideoDecoderMode(VideoDecoderMode mode) async {
    _decoderMode = mode;
    await _applyVideoDecoderMode();
    if (!_closed) notifyListeners();
  }

  /// Sets mpv `hwdec` before every open so source switches and re-opens keep
  /// the chosen decoder mode. No-op on web (`<video>`) and audio-only backends.
  Future<void> _applyVideoDecoderMode() async {
    if (!_videoEnabled || _closed) return;
    await setMpvProperty(_player, 'hwdec', mpvHwdec(_decoderMode));
  }

  // Адаптировано из plezy/lib/services/player_sync_offsets.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
  /// Formats a millisecond offset as mpv seconds (`-0.15`, `0.5`, `0`).
  static String formatMpvSeconds(int milliseconds) {
    var raw = (milliseconds / 1000.0).toStringAsFixed(3);
    raw = raw.replaceFirst(RegExp(r'0+$'), '');
    if (raw.endsWith('.')) raw = raw.substring(0, raw.length - 1);
    if (raw.isEmpty || raw == '-0') return '0';
    return raw;
  }

  /// `sub-pos` is measured from the top of the frame (0..100), while the
  /// stored preference is the distance from the bottom edge (0..50%).
  static double mpvSubPosition(double positionFromBottom) =>
      100 - PlaybackPreferences.clampSubtitlePosition(positionFromBottom);

  Future<void> _applyAudioDelayProperty() async {
    if (!_videoEnabled || _closed) return;
    await setMpvProperty(
      _player,
      'audio-delay',
      formatMpvSeconds(_audioDelayMs),
    );
  }

  Future<void> _applySubtitleDelayProperty() async {
    if (!_videoEnabled || _closed) return;
    await setMpvProperty(
      _player,
      'sub-delay',
      formatMpvSeconds(_subtitleDelayMs),
    );
  }

  Future<void> _applySubtitleLayoutProperties() async {
    if (!_videoEnabled || _closed) return;
    await setMpvProperty(
      _player,
      'sub-pos',
      mpvSubPosition(_subtitlePosition).toString(),
    );
    await setMpvProperty(
      _player,
      'sub-outline-size',
      _subtitleOutline.toStringAsFixed(2),
    );
  }

  Future<void> _applyStoredMpvProperties() async {
    if (!_videoEnabled || _closed) return;
    await _applyAudioDelayProperty();
    await _applySubtitleDelayProperty();
    await _applySubtitleLayoutProperties();
    await _applyToneMapping();
  }

  @override
  Future<void> setToneMapping(bool enabled) async {
    _toneMappingEnabled = enabled;
    await _applyToneMapping();
  }

  /// Applies the HDR tone-mapping / deband defaults from
  /// [mpvToneMappingProperties] (no-op on web/without mpv properties).
  Future<void> _applyToneMapping() async {
    if (_closed) return;
    final properties = mpvToneMappingProperties(_toneMappingEnabled);
    for (final entry in properties.entries) {
      await setMpvProperty(_player, entry.key, entry.value);
    }
  }

  @override
  Future<void> setSecondarySubtitle(int? trackId) async {
    _secondarySubtitleId = trackId;
    await _applySecondarySubtitle();
  }

  /// Applies `secondary-sid` from [mpvSecondarySubtitleProperties].
  Future<void> _applySecondarySubtitle() async {
    if (_closed) return;
    final properties = mpvSecondarySubtitleProperties(_secondarySubtitleId);
    for (final entry in properties.entries) {
      await setMpvProperty(_player, entry.key, entry.value);
    }
  }

  @override
  Future<void> setAudioDevice(String? deviceName) async {
    _audioDevice = deviceName;
    await _applyAudioDevice();
  }

  /// Applies `audio-device` from [mpvAudioDeviceProperties].
  Future<void> _applyAudioDevice() async {
    if (_closed) return;
    final properties = mpvAudioDeviceProperties(_audioDevice);
    for (final entry in properties.entries) {
      await setMpvProperty(_player, entry.key, entry.value);
    }
  }

  @override
  Future<List<AudioDeviceOption>> audioDevices() async {
    if (_closed) return const <AudioDeviceOption>[];
    final raw = await getMpvProperty(_player, 'audio-device-list');
    return parseMpvAudioDeviceList(raw);
  }

  @override
  Future<void> setHttpProxy(String? proxyUrl) async {
    final normalized = proxyUrl?.trim() ?? '';
    _httpProxy = normalized.isEmpty ? null : normalized;
    if (_closed) return;
    await _applyHttpProxyForUrl(_currentUrl);
  }

  /// Applies mpv's global `http-proxy` only for external http(s) streams.
  /// Local/LAN URLs (TorrServer `127.0.0.1`, embedded Hub, ...) always reset
  /// the property to `''`. Skips the mpv call when the effective value did
  /// not change.
  Future<void> _applyHttpProxyForUrl(String? url) async {
    if (!_videoEnabled || _closed) return;
    final next = _httpProxyTracker.update(url: url, proxy: _httpProxy);
    if (next == null) return;
    await setMpvProperty(_player, 'http-proxy', next);
  }

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    _currentUrl = url;
    _externalSubtitles.clear();
    _selectedSubtitleId = null;
    _estimatedFps = 0;
    _containerFps = 0;
    _snapshot = _snapshot.copyWith(
      error: '',
      completed: false,
      ready: false,
      playing: false,
      buffering: false,
      position: Duration.zero,
      duration: Duration.zero,
      audioTracks: const [],
      subtitleTracks: const [],
      audioTrackId: 'auto',
      subtitleTrackId: 'auto',
      chapters: const [],
      videoFps: 0,
    );
    notifyListeners();
    if (_audioPassthrough) {
      await _applyAudioPassthrough();
    }
    await _applyHttpProxyForUrl(url);
    await _applyVideoDecoderMode();
    await _applyToneMapping();
    await _applyAudioDevice();
    final media = Media(
      url,
      httpHeaders: headers,
      start: startPosition != null && startPosition > Duration.zero
          ? startPosition
          : null,
    );
    await _player.open(media, play: autoPlay);
    // Re-apply user sync offsets, subtitle layout, HDR settings and the
    // pending secondary subtitle track: mpv keeps runtime properties across
    // items in most builds, but a fresh backend/open must always start with
    // the values persisted in playback preferences.
    await _applyStoredMpvProperties();
    await _applySecondarySubtitle();
    _emit();
    unawaited(_observeChapters());
    unawaited(_observeFps());
  }

  Future<void> _observeChapters() async {
    if (_chaptersObserving) return;
    _chaptersObserving = await observeMpvChapters(_player, (raw) {
      if (_closed) return;
      _snapshot = _snapshot.copyWith(chapters: parseMpvChapters(raw));
      notifyListeners();
    });
  }

  Future<void> _observeFps() async {
    if (_fpsObserving) return;
    _fpsObserving = await observeMpvFps(_player, (property, fps) {
      if (_closed) return;
      if (property == 'estimated-vf-fps') {
        _estimatedFps = fps;
      } else if (property == 'container-fps') {
        _containerFps = fps;
      }
      final effective = _estimatedFps > 0 ? _estimatedFps : _containerFps;
      if (effective == _snapshot.videoFps) return;
      _snapshot = _snapshot.copyWith(videoFps: effective);
      notifyListeners();
    });
  }

  @override
  Future<void> setAudioPassthrough(bool enabled) async {
    _audioPassthrough = enabled;
    await _applyAudioPassthrough();
  }

  Future<void> _applyAudioPassthrough() async {
    if (!_videoEnabled) return;
    await setMpvProperty(
      _player,
      'audio-spdif',
      _audioPassthrough ? 'ac3,eac3,dts,dts-hd,truehd' : '',
    );
  }

  @override
  Future<void> play() => _player.play();

  @override
  Future<void> pause() => _player.pause();

  @override
  Future<void> seek(Duration position) => _player.seek(position);

  @override
  Future<void> setVolume(double volume) =>
      _player.setVolume(volume.clamp(0, 100));

  @override
  Future<void> setRate(double rate) => _player.setRate(rate.clamp(0.25, 4));

  @override
  Future<void> selectAudioTrack(String id) async {
    if (id == 'auto') {
      await _player.setAudioTrack(AudioTrack.auto());
    } else if (id == 'no') {
      await _player.setAudioTrack(AudioTrack.no());
    } else {
      final tracks = _player.state.tracks.audio;
      final track = tracks.firstWhere(
        (t) => t.id == id,
        orElse: () => AudioTrack(id, null, null),
      );
      await _player.setAudioTrack(track);
    }
  }

  @override
  Future<void> selectSubtitleTrack(String id) async {
    _selectedSubtitleId = id;
    if (id == 'no') {
      await _player.setSubtitleTrack(SubtitleTrack.no());
    } else if (id == 'auto') {
      await _player.setSubtitleTrack(SubtitleTrack.auto());
    } else {
      final external = _externalSubtitles[id];
      if (external != null) {
        await _player.setSubtitleTrack(
          SubtitleTrack.data(
            external.data,
            title: external.title,
            language: external.language,
          ),
        );
      } else {
        final tracks = _player.state.tracks.subtitle;
        final track = tracks.firstWhere(
          (t) => t.id == id,
          orElse: () => SubtitleTrack(id, null, null),
        );
        await _player.setSubtitleTrack(track);
      }
    }
    _emit();
  }

  @override
  Future<void> loadSubtitleData(
    String data, {
    required String id,
    String title = '',
    String language = '',
    bool select = true,
  }) async {
    _externalSubtitles[id] = _ExternalSubtitle(
      data: data,
      title: title.isEmpty ? id : title,
      language: language,
    );
    if (select) {
      await selectSubtitleTrack(id);
    } else {
      _emit();
    }
  }

  @override
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    for (final sub in _subscriptions) {
      await sub.cancel();
    }
    _subscriptions.clear();
    await _player.dispose();
    super.dispose();
  }
}

class _ExternalSubtitle {
  const _ExternalSubtitle({
    required this.data,
    required this.title,
    required this.language,
  });

  final String data;
  final String title;
  final String language;
}
