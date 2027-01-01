import 'package:flutter/widgets.dart';
import 'package:omnicinema/features/localization/hub_settings_store.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/playback_backend.dart';
import 'package:omnicinema/features/player/voice_track_resolver.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

class MemoryHubSettingsStore implements HubSettingsStore {
  MemoryHubSettingsStore(this.value);
  HubSettings value;

  @override
  Future<HubSettings> load() async => value;

  @override
  Future<void> save(HubSettings settings) async {
    value = settings;
  }
}

class FakeBackend extends PlaybackBackend {
  PlaybackSnapshot _snapshot = const PlaybackSnapshot();
  final List<String> openedUrls = [];
  final List<Duration?> openedPositions = [];
  final List<Map<String, String>?> openedHeaders = [];
  final List<bool> openedAutoPlay = [];
  final List<String> selectedAudio = [];
  final List<String> selectedSubtitles = [];
  final List<VideoDecoderMode> decoderModes = [];
  final List<String?> httpProxies = [];
  final List<double> volumes = [];
  final List<double> rates = [];
  final List<Duration> seekPositions = [];
  int playCalls = 0;
  int pauseCalls = 0;
  final Map<String, String> externalSubtitles = {};
  final List<String> externalSubtitleTitles = [];
  final Set<String> failUrls = {};
  bool failNextOpen = false;
  bool closed = false;
  List<MediaTrackInfo> initialAudioTracks = const [];
  List<MediaTrackInfo> initialSubtitleTracks = const [];

  @override
  PlaybackSnapshot get snapshot => _snapshot;

  @override
  Widget buildVideoSurface(BuildContext context) => const SizedBox.shrink();

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    if (failNextOpen || failUrls.contains(url)) {
      failNextOpen = false;
      throw StateError('Не удалось открыть $url');
    }
    openedUrls.add(url);
    openedPositions.add(startPosition);
    openedHeaders.add(headers);
    openedAutoPlay.add(autoPlay);
    externalSubtitles.clear();
    externalSubtitleTitles.clear();
    _snapshot = PlaybackSnapshot(
      ready: true,
      playing: autoPlay,
      position: startPosition ?? Duration.zero,
      volume: _snapshot.volume,
      rate: _snapshot.rate,
      audioTracks: initialAudioTracks,
      subtitleTracks: initialSubtitleTracks,
    );
    notifyListeners();
  }

  void emit({
    Duration? position,
    Duration? duration,
    bool? playing,
    bool? buffering,
    bool? completed,
    double? volume,
    double? rate,
    String? error,
    List<MediaTrackInfo>? audioTracks,
    List<MediaTrackInfo>? subtitleTracks,
    String? audioTrackId,
    String? subtitleTrackId,
    List<PlaybackChapter>? chapters,
  }) {
    _snapshot = _snapshot.copyWith(
      position: position,
      duration: duration,
      playing: playing,
      buffering: buffering,
      completed: completed,
      volume: volume,
      rate: rate,
      error: error,
      audioTracks: audioTracks,
      subtitleTracks: subtitleTracks,
      audioTrackId: audioTrackId,
      subtitleTrackId: subtitleTrackId,
      chapters: chapters,
    );
    notifyListeners();
  }

  @override
  Future<void> play() async {
    playCalls++;
    emit(playing: true);
  }

  @override
  Future<void> pause() async {
    pauseCalls++;
    emit(playing: false);
  }

  @override
  Future<void> seek(Duration position) async {
    seekPositions.add(position);
    emit(position: position);
  }

  @override
  Future<void> setHttpProxy(String? proxyUrl) async {
    httpProxies.add(proxyUrl);
  }

  @override
  Future<void> setVideoDecoderMode(VideoDecoderMode mode) async {
    decoderModes.add(mode);
  }

  @override
  Future<void> setVolume(double value) async {
    volumes.add(value);
    emit(volume: value);
  }

  @override
  Future<void> setRate(double rate) async {
    rates.add(rate);
    emit(rate: rate);
  }

  @override
  Future<void> selectAudioTrack(String id) async {
    selectedAudio.add(id);
    emit(audioTrackId: id);
  }

  @override
  Future<void> selectSubtitleTrack(String id) async {
    selectedSubtitles.add(id);
    if (id == 'no' || id == 'auto') {
      emit(subtitleTrackId: id);
    } else if (id == 'ru-localization' && externalSubtitles.containsKey(id)) {
      emit(subtitleTrackId: id);
    } else {
      emit(subtitleTrackId: id);
    }
  }

  @override
  Future<void> loadSubtitleData(
    String data, {
    required String id,
    String title = '',
    String language = '',
    bool select = true,
  }) async {
    externalSubtitles[id] = data;
    externalSubtitleTitles.add(title);
    if (select) {
      selectedSubtitles.add(id);
      _snapshot = _snapshot.copyWith(
        subtitleTracks: [
          ..._snapshot.subtitleTracks.where((t) => t.id != id),
          MediaTrackInfo(
            id: id,
            kind: 'subtitle',
            title: title,
            language: language,
            isExternal: true,
          ),
        ],
        subtitleTrackId: id,
      );
      notifyListeners();
    }
  }

  @override
  Future<void> close() async {
    closed = true;
  }
}

class FakeVoiceResolver implements VoiceTrackResolver {
  final List<String> resolvedPaths = [];
  bool fail = false;

  @override
  Future<VoiceTrackSource> resolve(
    HubSettings settings,
    String artifactPath,
  ) async {
    resolvedPaths.add(artifactPath);
    if (fail) throw StateError('voice resolve failed');
    final base = normalizeHubBaseUrl(settings.baseUrl);
    return VoiceTrackSource(
      url: '$base$artifactPath',
      headers: {'Authorization': 'Bearer ${settings.token}'},
    );
  }

  @override
  Future<void> dispose() async {}
}
