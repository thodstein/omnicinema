import 'dart:async';

import '../localization/localization_models.dart';
import 'playback_backend.dart';
import 'voice_clip_loader.dart';

typedef VoiceCueClipErrorCallback = void Function(VoiceCue cue, Object error);
typedef VoiceCueFatalCallback = void Function(String message);

/// Synchronizes per-cue voice-over clips with the primary timeline.
///
/// Instead of downloading one giant WAV file, the Hub exposes short WAV clips
/// indexed by `voice.cues.json`; this scheduler opens the clip for the active
/// cue, preloads the next clip shortly before its start and keeps the clip
/// aligned with the primary playback position.
class VoiceCueScheduler {
  VoiceCueScheduler({
    required PlaybackBackend voiceBackend,
    required this.loader,
    required VoiceCueManifest manifest,
    this.tickInterval = const Duration(milliseconds: 100),
    this.onFatalError,
    this.onClipError,
  }) : _voice = voiceBackend,
       _manifest = manifest {
    if (!_isManifestUsable(manifest)) {
      scheduleMicrotask(_ensureManifestValid);
    }
  }

  static const Duration driftThreshold = Duration(milliseconds: 700);
  static const Duration preloadWindow = Duration(milliseconds: 350);
  static final RegExp _jobIdPattern = RegExp(r'^[a-f0-9]{16}$');

  final Duration tickInterval;
  final VoiceCueFatalCallback? onFatalError;
  final VoiceCueClipErrorCallback? onClipError;

  final PlaybackBackend _voice;
  final VoiceClipLoader loader;
  final VoiceCueManifest _manifest;

  Timer? _timer;
  bool _attached = false;
  bool _disposed = false;
  bool _hasState = false;

  Duration _position = Duration.zero;
  bool _playing = false;
  bool _buffering = false;
  bool _completed = false;
  double _rate = 1.0;
  double _volume = 100;

  VoiceCue? _activeCue;
  VoiceCue? _preloadedCue;
  String? _openingClip;
  String? _preloadingClip;
  final Set<String> _failedClips = {};
  int _consecutiveErrors = 0;
  int _loadGeneration = 0;
  bool _voiceIntentPlaying = false;
  bool _fatalReported = false;

  bool get isDisposed => _disposed;
  bool get isAttached => _attached;
  VoiceCue? get activeCue => _activeCue;
  VoiceCue? get preloadedCue => _preloadedCue;

  bool _isManifestUsable(VoiceCueManifest manifest) {
    if (manifest.cues.isEmpty) return false;
    if (manifest.format != VoiceCueManifest.formatId) return false;
    if (manifest.version != 1) return false;
    if (!_jobIdPattern.hasMatch(manifest.jobId)) return false;
    if (manifest.sampleRate < 8000 || manifest.sampleRate > 96000) {
      return false;
    }
    if (manifest.channels != 1 || manifest.bitsPerSample != 16) {
      return false;
    }
    return true;
  }

  bool _ensureManifestValid() {
    if (_disposed) return false;
    if (!_isManifestUsable(_manifest)) {
      _reportFatal('Манифест озвучки пуст или повреждён');
      return false;
    }
    return true;
  }

  /// Starts the periodic re-sync timer used by [sync]-driven integrations.
  void attach() {
    if (_disposed) return;
    _ensureManifestValid();
    if (_fatalReported) return;
    _attached = true;
    _timer?.cancel();
    _timer = Timer.periodic(tickInterval, (_) {
      if (_disposed || !_hasState) return;
      unawaited(_process());
    });
  }

  /// Stops the periodic timer (state is preserved until [attach] again).
  void detach() {
    _attached = false;
    _timer?.cancel();
    _timer = null;
  }

  Future<void> sync({
    required Duration position,
    required bool playing,
    required bool buffering,
    required bool completed,
  }) async {
    if (_disposed) return;
    _hasState = true;
    _position = position < Duration.zero ? Duration.zero : position;
    _playing = playing;
    _buffering = buffering;
    _completed = completed;
    await _process();
  }

  Future<void> onSeek(Duration position) async {
    if (_disposed) return;
    _position = position < Duration.zero ? Duration.zero : position;
    _completed = false;
    _loadGeneration++;
    _activeCue = null;
    _preloadedCue = null;
    _openingClip = null;
    _preloadingClip = null;
    await _pauseVoice(force: true);
    if (_hasState) {
      await _process();
    }
  }

  Future<void> onRate(double rate) async {
    if (_disposed) return;
    _rate = rate.clamp(0.25, 4.0).toDouble();
    try {
      await _voice.setRate(_rate);
    } catch (_) {
      // Rate changes are best-effort.
    }
  }

  Future<void> setVolume(double volume) async {
    if (_disposed) return;
    _volume = volume.clamp(0, 100).toDouble();
    try {
      await _voice.setVolume(_volume);
    } catch (_) {
      // Volume changes are best-effort.
    }
  }

  Future<void> _process() async {
    if (_disposed) return;
    if (!_ensureManifestValid()) return;
    if (_fatalReported || !_hasState) return;
    if (!_playing || _buffering || _completed) {
      await _pauseVoice();
      return;
    }
    final active = _manifest.activeAt(_position);
    if (active != null && !_failedClips.contains(active.clip)) {
      final preloaded = _preloadedCue;
      if (preloaded != null && preloaded.clip == active.clip) {
        _preloadedCue = null;
        _activeCue = active;
        _openingClip = null;
        final offset = _offsetFor(active);
        try {
          await _voice.seek(offset);
          await _voice.setRate(_rate);
          await _voice.setVolume(_volume);
          await _voice.play();
          _voiceIntentPlaying = true;
          _consecutiveErrors = 0;
        } catch (e) {
          _reportClipError(active, e);
        }
        return;
      }
      if (_activeCue?.clip == active.clip) {
        final expected = _offsetFor(active);
        final actual = _voice.snapshot.position;
        if ((actual - expected).abs() > driftThreshold) {
          try {
            await _voice.seek(expected);
          } catch (_) {
            // Drift correction is best-effort.
          }
        }
        if (!_voice.snapshot.playing && !_disposed) {
          try {
            await _voice.play();
            _voiceIntentPlaying = true;
          } catch (_) {
            // Playback will be retried on the next tick.
          }
        }
        return;
      }
      if (_openingClip == active.clip) return;
      _preloadedCue = null;
      await _startActiveLoad(active);
      return;
    }

    // No active cue (gap between cues, or the active cue failed).
    await _pauseVoice();
    _activeCue = null;
    if (_fatalReported) return;
    final next = _manifest.nextAt(_position);
    if (next == null || _failedClips.contains(next.clip)) {
      _preloadedCue = null;
      return;
    }
    final remaining = Duration(milliseconds: next.startMs) - _position;
    if (remaining <= Duration.zero || remaining > preloadWindow) return;
    if (_preloadedCue?.clip == next.clip || _preloadingClip == next.clip) {
      return;
    }
    await _startPreload(next);
  }

  Future<void> _startActiveLoad(VoiceCue cue) async {
    _openingClip = cue.clip;
    _preloadingClip = null;
    final token = ++_loadGeneration;
    await _pauseVoice(force: true);
    String locator;
    try {
      locator = await loader.load(cue.clip);
    } catch (e) {
      if (_disposed || token != _loadGeneration) return;
      if (_openingClip == cue.clip) _openingClip = null;
      _reportClipError(cue, e);
      return;
    }
    if (_disposed || token != _loadGeneration) {
      if (_openingClip == cue.clip) _openingClip = null;
      return;
    }
    _openingClip = null;
    if (!_playing || _buffering || _completed) return;
    if (_manifest.activeAt(_position)?.clip != cue.clip) return;
    final offset = _offsetFor(cue);
    try {
      await _voice.open(
        locator,
        startPosition: offset,
        title: 'RU озвучка',
        autoPlay: true,
      );
      if (_disposed || token != _loadGeneration) return;
      await _voice.setRate(_rate);
      await _voice.setVolume(_volume);
      await _voice.play();
      _activeCue = cue;
      _preloadedCue = null;
      _voiceIntentPlaying = true;
      _consecutiveErrors = 0;
    } catch (e) {
      if (_disposed || token != _loadGeneration) return;
      _reportClipError(cue, e);
    }
  }

  Future<void> _startPreload(VoiceCue cue) async {
    _preloadingClip = cue.clip;
    final token = _loadGeneration;
    String locator;
    try {
      locator = await loader.load(cue.clip);
    } catch (e) {
      if (_disposed || token != _loadGeneration) return;
      if (_preloadingClip == cue.clip) _preloadingClip = null;
      _reportClipError(cue, e);
      return;
    }
    if (_disposed || token != _loadGeneration) {
      if (_preloadingClip == cue.clip) _preloadingClip = null;
      return;
    }
    _preloadingClip = null;
    if (!_playing || _buffering || _completed) return;
    if (_manifest.activeAt(_position) != null) return;
    if (_manifest.nextAt(_position)?.clip != cue.clip) return;
    final remaining = Duration(milliseconds: cue.startMs) - _position;
    if (remaining <= Duration.zero || remaining > preloadWindow) return;
    try {
      await _voice.open(locator, autoPlay: false);
      if (_disposed || token != _loadGeneration) return;
      await _voice.setRate(_rate);
      await _voice.setVolume(_volume);
      _preloadedCue = cue;
      _voiceIntentPlaying = false;
      _consecutiveErrors = 0;
    } catch (e) {
      if (_disposed || token != _loadGeneration) return;
      _reportClipError(cue, e);
    }
  }

  Duration _offsetFor(VoiceCue cue) {
    final deltaMs = _position.inMilliseconds - cue.startMs;
    if (deltaMs <= 0) return Duration.zero;
    final maxMs = cue.durationMs;
    if (maxMs > 0 && deltaMs >= maxMs) {
      return Duration(milliseconds: maxMs - 1);
    }
    return Duration(milliseconds: deltaMs);
  }

  Future<void> _pauseVoice({bool force = false}) async {
    if (_disposed) return;
    if (!force && !_voiceIntentPlaying && !_voice.snapshot.playing) return;
    _voiceIntentPlaying = false;
    try {
      await _voice.pause();
    } catch (_) {
      // Pausing is best-effort.
    }
  }

  void _reportClipError(VoiceCue cue, Object error) {
    _failedClips.add(cue.clip);
    if (_activeCue?.clip == cue.clip) _activeCue = null;
    if (_preloadedCue?.clip == cue.clip) _preloadedCue = null;
    if (_openingClip == cue.clip) _openingClip = null;
    if (_preloadingClip == cue.clip) _preloadingClip = null;
    _consecutiveErrors++;
    try {
      onClipError?.call(cue, error);
    } catch (_) {
      // Callback errors must not break playback.
    }
    if (_consecutiveErrors >= 3) {
      _reportFatal('Озвучка по репликам недоступна');
    }
  }

  void _reportFatal(String message) {
    if (_fatalReported || _disposed) return;
    _fatalReported = true;
    _attached = false;
    _timer?.cancel();
    _timer = null;
    unawaited(_pauseVoice(force: true));
    try {
      onFatalError?.call(message);
    } catch (_) {
      // Callback errors must not break playback.
    }
  }

  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    _attached = false;
    _timer?.cancel();
    _timer = null;
    _loadGeneration++;
    if (_voiceIntentPlaying || _voice.snapshot.playing) {
      try {
        await _voice.pause();
      } catch (_) {
        // Stopping voice on dispose is best-effort.
      }
    }
    _voiceIntentPlaying = false;
    _activeCue = null;
    _preloadedCue = null;
    _openingClip = null;
    _preloadingClip = null;
  }
}
