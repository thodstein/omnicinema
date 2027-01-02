import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../../data/library_repository.dart';
import '../catalog/catalog_controller.dart';
import '../localization/localization_api.dart';
import '../localization/localization_clip_cache.dart';
import '../localization/localization_controller.dart';
import '../localization/localization_models.dart';
import '../settings/playback_preferences.dart';
import 'display_mode.dart';
import 'media_session.dart';
import 'network_monitor.dart';
import 'playback_backend.dart';
import 'subtitle_format.dart';
import 'subtitle_sync.dart';
import 'voice_clip_loader.dart';
import 'voice_cue_scheduler.dart';
import 'voice_track_resolver.dart';

/// A unified playable stream (from Hub resolve, TorrServer or IPTV mirrors).
class PlayableSource {
  const PlayableSource({
    required this.sourceId,
    required this.providerName,
    required this.sourceType,
    required this.title,
    required this.quality,
    required this.playUrl,
    this.sizeBytes = 0,
    this.seeders,
    this.voiceStudio,
    this.hasRuSubs = false,
    this.magnetUri,
    this.headers = const {},
    this.fallbackUrls = const [],
    this.healthScore = 0,
  });

  final String sourceId;
  final String providerName;
  final String sourceType;
  final String title;
  final String quality;
  final String playUrl;
  final int sizeBytes;
  final int? seeders;
  final String? voiceStudio;
  final bool hasRuSubs;
  final String? magnetUri;
  final Map<String, String> headers;

  /// Зеркала того же потока (например, CDN-зеркала Alloha «url1 or url2»).
  final List<String> fallbackUrls;
  final double healthScore;

  bool get isTorrent => sourceType == 'torrent';

  bool get hasRuVoice => voiceStudio != null && voiceStudio!.trim().isNotEmpty;

  static bool _isDirectAddress(String raw) {
    final lower = raw.trim().toLowerCase();
    return lower.startsWith('http://') ||
        lower.startsWith('https://') ||
        lower.startsWith('udp://') ||
        lower.startsWith('rtp://');
  }

  bool get isDirectHttp {
    if (isTorrent) return false;
    return _isDirectAddress(playUrl) || fallbackUrls.any(_isDirectAddress);
  }

  bool get canPlay =>
      isTorrent ? (magnetUri?.trim().isNotEmpty ?? false) : isDirectHttp;

  String get label {
    final parts = <String>[
      if (providerName.trim().isNotEmpty) providerName.trim(),
      if (quality.trim().isNotEmpty) quality.trim(),
      sourceType,
    ];
    return parts.isEmpty ? sourceId : parts.join(' • ');
  }

  factory PlayableSource.fromStreamOption(StreamOption option) {
    return PlayableSource(
      sourceId: option.sourceId,
      providerName: option.providerName,
      sourceType: option.sourceType,
      title: option.title,
      quality: option.quality,
      playUrl: option.playUrl,
      sizeBytes: option.sizeBytes,
      seeders: option.seeders,
      voiceStudio: option.voiceStudio,
      hasRuSubs: option.hasRuSubs,
      magnetUri: option.magnetUri,
      headers: option.headers,
      fallbackUrls: option.fallbackUrls,
      healthScore: option.healthScore,
    );
  }
}

/// Russian labels for SponsorBlock / AniSkip segment categories.
const Map<String, String> sponsorBlockCategoryLabels = <String, String>{
  'sponsor': 'Спонсор',
  'selfpromo': 'Самореклама',
  'interaction': 'Взаимодействие',
  'intro': 'Интро',
  'outro': 'Титры',
  'preview': 'Превью',
  'music_offtopic': 'Музыка',
  'filler': 'Заполнитель',
  'poi_highlight': 'Ключевые моменты',
};

/// Localized label for a skip-segment category; unknown categories are shown
/// as-is.
String sponsorBlockCategoryLabel(String category) {
  final normalized = category.trim().toLowerCase();
  if (normalized.isEmpty) return '';
  return sponsorBlockCategoryLabels[normalized] ?? category.trim();
}

/// Online (non-torrent) alternatives offered when the network is too slow for
/// the active torrent stream.
class SlowNetworkSuggestion {
  const SlowNetworkSuggestion({
    required this.kbps,
    required this.options,
    required this.sourceIndexes,
  });

  /// Measured throughput in Kbit/s that triggered the suggestion.
  final int kbps;

  /// Candidate online sources, best first (1080p → 720p → others).
  final List<PlayableSource> options;

  /// Indexes of [options] inside `PlayerController.sources`.
  final List<int> sourceIndexes;

  PlayableSource? get best => options.isEmpty ? null : options.first;

  /// Human-readable target label, for example `HLS 1080p`.
  String get qualityLabel {
    final raw = best?.quality.trim() ?? '';
    if (raw.isEmpty) return 'HLS';
    if (raw.toLowerCase().contains('hls')) return raw;
    return 'HLS $raw';
  }
}

class _SubtitleTrackPayload {
  const _SubtitleTrackPayload({
    required this.data,
    this.title = '',
    this.language = '',
  });

  final String data;
  final String title;
  final String language;
}

/// Everything needed to start a playback session.
class PlaybackRequest {
  const PlaybackRequest({
    required this.card,
    required this.sources,
    this.initialIndex = 0,
    this.season = 0,
    this.episode = 0,
    this.profileType = 'standard',
    this.saveHistory = true,
    this.autoLocalize = true,
    this.localFilePath = '',
  });

  final MediaCard card;
  final List<PlayableSource> sources;
  final int initialIndex;
  final int season;
  final int episode;
  final String profileType;
  final bool saveHistory;
  final bool autoLocalize;

  /// When set, plays a downloaded local file instead of Hub streams.
  final String localFilePath;

  String get episodeKey =>
      (season > 0 && episode > 0) ? 's${season}e$episode' : '';

  PlaybackRequest copyWith({
    MediaCard? card,
    List<PlayableSource>? sources,
    int? initialIndex,
    int? season,
    int? episode,
    String? localFilePath,
  }) {
    return PlaybackRequest(
      card: card ?? this.card,
      sources: sources ?? this.sources,
      initialIndex: initialIndex ?? this.initialIndex,
      season: season ?? this.season,
      episode: episode ?? this.episode,
      profileType: profileType,
      saveHistory: saveHistory,
      autoLocalize: autoLocalize,
      localFilePath: localFilePath ?? this.localFilePath,
    );
  }
}

/// Locally saved intro/credits positions for one title/episode.
@immutable
class LocalSkipMarkers {
  const LocalSkipMarkers({this.introStart, this.introEnd, this.creditsStart});

  final Duration? introStart;
  final Duration? introEnd;
  final Duration? creditsStart;

  bool get isEmpty =>
      introStart == null && introEnd == null && creditsStart == null;
  bool get isNotEmpty => !isEmpty;

  Map<String, dynamic> toJson() => <String, dynamic>{
    'intro_start_ms': introStart?.inMilliseconds,
    'intro_end_ms': introEnd?.inMilliseconds,
    'credits_start_ms': creditsStart?.inMilliseconds,
  };

  factory LocalSkipMarkers.fromJson(Map<String, dynamic> json) {
    int? millis(Object? raw) {
      if (raw is num && raw.isFinite && raw >= 0) return raw.round();
      return null;
    }

    final start = millis(json['intro_start_ms']);
    var end = millis(json['intro_end_ms']);
    if (start != null && end != null && end <= start) end = null;
    final credits = millis(json['credits_start_ms']);
    return LocalSkipMarkers(
      introStart: start == null ? null : Duration(milliseconds: start),
      introEnd: end == null ? null : Duration(milliseconds: end),
      creditsStart: credits == null ? null : Duration(milliseconds: credits),
    );
  }
}

enum LocalizationPhase { idle, running, ready, degraded, failed }

/// Sends one watch-progress report to the Hub (`POST /scrobble`).
typedef ScrobbleSender = Future<ScrobbleResult> Function(
  ScrobbleRequest request,
);

/// Fetches the configured scrobbling providers (`GET /scrobble/status`).
typedef ScrobbleStatusProvider = Future<ScrobbleStatus> Function();

/// Controller for a single playback session: source failover, queue, tracks,
/// RU-localization subtitles/voice with ducking, progress persistence and
/// smart features (auto-next, buffer HUD).
class PlayerController extends ChangeNotifier {
  PlayerController({
    required this.api,
    required this.localizationApi,
    required this.hub,
    this.library,
    PlaybackBackendFactory? backendFactory,
    PlaybackBackendFactory? voiceBackendFactory,
    this.voiceResolver,
    LocalizationClipCache? clipCache,
    PlaybackPreferencesStore? playbackPreferences,
    this.cueTickInterval = const Duration(milliseconds: 100),
    this.deviceClass,
    this.statsPollInterval = const Duration(seconds: 3),
    this.speedSampleInterval = const Duration(seconds: 5),
    this.startupTimeout = const Duration(seconds: 12),
    this.watchTickInterval = const Duration(seconds: 1),
    DateTime Function()? clock,
    DisplayModeService? displayMode,
    this.scrobbleSender,
    this.scrobbleStatusProvider,
  }) : _playbackPreferences =
           playbackPreferences ?? MemoryPlaybackPreferencesStore(),
       _clipCache = clipCache ?? MemoryLocalizationClipCache(),
       _clock = clock ?? DateTime.now,
       _displayMode = displayMode ?? const MethodChannelDisplayMode(),
       _backendFactory =
           backendFactory ??
           (() => throw StateError('Не задан движок воспроизведения')),
       _voiceBackendFactory =
           voiceBackendFactory ??
           backendFactory ??
           (() => throw StateError('Не задан голосовой движок'));

  final OmniHubClient api;
  final LocalizationApi localizationApi;
  final LocalizationController hub;
  final LibraryRepository? library;
  final PlaybackPreferencesStore _playbackPreferences;
  final LocalizationClipCache _clipCache;
  final Duration cueTickInterval;
  final Duration startupTimeout;
  final Duration watchTickInterval;
  final DateTime Function() _clock;
  final DisplayModeService _displayMode;
  final PlaybackBackendFactory _backendFactory;
  final PlaybackBackendFactory _voiceBackendFactory;
  final VoiceTrackResolver? voiceResolver;
  final String? deviceClass;
  final Duration statsPollInterval;

  /// How often the active torrent throughput is sampled for the slow-network
  /// monitor (FR-TOR-03).
  final Duration speedSampleInterval;
  final ScrobbleSender? scrobbleSender;
  final ScrobbleStatusProvider? scrobbleStatusProvider;

  PlaybackBackend? _primary;
  PlaybackBackend? _voice;
  VoiceTrackResolver? _ownedResolver;

  // Cue streaming voice-over (per-cue WAV clips from voice.cues.json).
  VoiceClipLoader? _cueLoader;
  VoiceCueScheduler? _cueScheduler;
  Timer? _cueTimer;
  int _cueVoiceGen = 0;

  PlaybackRequest? request;
  MediaCard? get card => request?.card;
  List<PlayableSource> get sources => request?.sources ?? const [];
  bool get canAutoNext =>
      request != null &&
      request!.episode > 0 &&
      const {
        'series',
        'dorama',
        'anime',
        'ai_series',
      }.contains(request!.card.mediaType);

  final MediaSessionBridge _mediaSession = MediaSessionBridge();
  bool _mediaSessionHandlerBound = false;
  bool _mediaSessionActive = false;
  String _mediaSessionTitle = '';
  String _mediaSessionArtist = '';
  Duration _mediaSessionDuration = Duration.zero;
  Duration _mediaSessionPosition = Duration.zero;
  bool _mediaSessionPlaying = false;

  int activeIndex = 0;
  PlayableSource? activeSource;
  bool preparing = false;
  String? fatalError;
  String? notice;
  bool opening = false;

  Duration position = Duration.zero;
  Duration duration = Duration.zero;
  bool playing = false;
  bool buffering = false;
  bool completed = false;
  double volume = 100;
  double playbackRate = 1.0;
  bool muted = false;
  List<MediaTrackInfo> audioTracks = const [];
  List<MediaTrackInfo> subtitleTracks = const [];
  String selectedAudioTrackId = 'auto';
  String selectedSubtitleTrackId = 'auto';

  /// Audio sync offset in milliseconds (-5000..5000); applied to the engine.
  int audioDelayMs = 0;

  /// Subtitle sync offset in milliseconds (-5000..5000); applied to the engine.
  int subtitleDelayMs = 0;

  // Scrobbling state (Trakt/Shikimori via Hub).
  Future<String?>? _scrobbleProviderFuture;
  bool _scrobbleStartRequested = false;
  bool _scrobbleStopped = false;
  DateTime? _lastScrobblePauseAt;

  TorrentCacheStats? cacheStats;
  String? activeTorrentHash;
  String _activePlaybackUrl = '';
  Timer? _statsTimer;
  bool _statsPollInFlight = false;

  // Network speed monitor (FR-TOR-03): slow-network HLS suggestion.
  Timer? _speedTimer;
  NetworkSpeedMonitor? _speedMonitor;
  int? _speedMonitorThreshold;
  bool _autoSwitchOnSlowUsed = false;

  /// Last measured torrent download speed in Kbit/s, or `null` when the
  /// monitor is not active / has no stats yet.
  int? currentNetworkSpeedKbps;

  /// Active slow-network offer shown by the player overlay, or `null`.
  SlowNetworkSuggestion? slowNetworkSuggestion;

  /// URL currently handed to the player engine (direct, TorrServer or local
  /// file) — used by the external desktop player launcher.
  String get activePlaybackUrl => _activePlaybackUrl;

  /// Loaded playback preferences (preferred studio/quality/auto-skip intro).
  PlaybackPreferences playbackPreferences = const PlaybackPreferences();

  /// Sleep timer: remaining time while active, `null` when disabled.
  Duration? sleepTimerRemaining;
  Timer? _sleepTimerExpiry;
  Timer? _sleepTimerTicker;

  static const List<Duration> sleepTimerPresets = <Duration>[
    Duration(minutes: 15),
    Duration(minutes: 30),
    Duration(minutes: 45),
    Duration(minutes: 60),
    Duration(minutes: 90),
  ];

  bool get sleepTimerActive =>
      _sleepTimerExpiry != null ||
      (sleepTimerRemaining != null && sleepTimerRemaining! > Duration.zero);

  String? _autoSkippedIntroKey;

  // SponsorBlock / AniSkip category segments already auto-skipped.
  final Set<String> _autoSkippedSegmentKeys = <String>{};

  /// Russian label of the last category segment skipped automatically
  /// (for example «Спонсор»). Empty when nothing was skipped.
  String lastSkippedCategoryLabel = '';

  /// Incremented on every automatic category skip so the UI can show a fresh
  /// toast even when the same category repeats.
  int skippedCategoryRevision = 0;

  // Skip markers (TheIntroDB via Hub + MKV chapters from the engine + local).
  SkipMarkers markers = const SkipMarkers();
  SkipMarkers _providerMarkers = const SkipMarkers();
  List<PlaybackChapter> _backendChapters = const [];
  LocalSkipMarkers localSkipMarkers = const LocalSkipMarkers();
  static const String _skipMarkersScope = 'skip_markers';
  final Map<String, LocalSkipMarkers> _memorySkipMarkers = {};

  // Smart features.
  int autoNextCountdown = -1;
  Timer? _autoNextTimer;
  bool _autoNextPrompted = false;
  bool _switchingEpisode = false;
  bool _openingNextEpisode = false;

  // "Still watching?" guard.
  Duration sessionWatchTime = Duration.zero;
  int sessionEpisodes = 0;
  bool stillWatchingPromptVisible = false;
  bool stillWatchingPendingNextEpisode = false;
  String stillWatchingReason = '';
  Timer? _watchTimer;
  DateTime? _lastWatchTick;
  static const Set<String> _episodeMediaTypes = <String>{
    'series',
    'dorama',
    'anime',
    'ai_series',
  };

  // Startup watchdog + detected video fps (for AFR).
  Timer? _startupWatchdog;
  int _startupWatchdogGen = 0;
  double videoFps = 0;
  double? _desiredAfrRate;
  double? _appliedAfrRate;
  int _afrGeneration = 0;

  // RU localization.
  LocalizationPhase localizationPhase = LocalizationPhase.idle;
  LocalizationMode localizationMode = LocalizationMode.off;
  int localizationProgress = 0;
  String localizationStage = '';
  String localizationMessage = '';
  String? localizationError;
  bool ruSubtitleAttached = false;
  bool ruVoiceAttached = false;
  bool ruSubtitleWanted = false;
  static const double duckFactor = 0.35;

  String? _ruSubtitleData;
  String _ruSubtitleTitle = 'Русские (перевод)';

  // External subtitle payloads registered with the controller (RU localization
  // and any other externally loaded track) for auto-sync.
  final Map<String, _SubtitleTrackPayload> _externalSubtitleData =
      <String, _SubtitleTrackPayload>{};

  /// True while [autoSyncSubtitles] is estimating/applying a correction.
  bool syncingSubtitles = false;

  // Engine preference hooks deduplication (dual subtitles).
  bool _secondarySubtitleApplied = false;
  int? _appliedSecondarySubtitleId;

  /// HTTP proxy currently applied to media backends (desktop VPN sidecar).
  String? _httpProxy;

  /// Current HTTP proxy URL, or `null` for direct connections.
  String? get httpProxy => _httpProxy;

  // Internal state.
  int _locGeneration = 0;
  String? _activeLocalizationCacheKey;
  bool _localizationFromCache = false;
  bool _localizationCacheRetryUsed = false;
  bool _skipLocalizationCacheOnce = false;
  String _lastCueVoiceError = '';
  int _sourceSeq = 0;
  int _openGeneration = 0;
  final Set<int> _attemptedSources = {};

  /// Index of the next mirror URL to try per source (0 = primary play_url).
  final Map<int, int> _sourceAttempts = {};
  bool _failoverInProgress = false;
  String _lastBackendError = '';
  String _lastVoiceError = '';
  Timer? _progressTimer;
  DateTime _lastProgressSave = DateTime.fromMillisecondsSinceEpoch(0);
  DateTime _lastVoiceSync = DateTime.fromMillisecondsSinceEpoch(0);
  String _savedAudioPreference = '';
  String _savedSubtitlePreference = '';
  String _preferAudioLanguage = '';
  String _preferAudioTitle = '';
  bool _audioPreferenceApplied = false;
  String? _pendingSubtitleSelect;
  bool _disposed = false;

  // ---------------------------------------------------------------- lifecycle

  PlaybackBackend _ensurePrimary() {
    if (_primary != null) return _primary!;
    final backend = _backendFactory();
    _primary = backend;
    // Apply the loaded preferences before the first open; hooks run
    // synchronously up to their first await and must never block playback.
    unawaited(_applyPlaybackAppearance(backend));
    unawaited(_applyEnginePreferences(backend));
    unawaited(_applyHttpProxyTo(backend));
    backend.addListener(_onPrimaryChanged);
    return backend;
  }

  PlaybackBackend _ensureVoice() {
    if (_voice != null) return _voice!;
    final backend = _voiceBackendFactory();
    _voice = backend;
    unawaited(_applyHttpProxyTo(backend));
    backend.addListener(_onVoiceChanged);
    return backend;
  }

  Future<void> _applyHttpProxyTo(PlaybackBackend backend) async {
    try {
      await backend.setHttpProxy(_httpProxy);
    } catch (_) {}
  }

  /// Updates the HTTP proxy for media requests and pushes it to the active
  /// backends. [proxyUrl] is `null` for direct playback (VPN disconnected or
  /// Android TUN mode).
  Future<void> setHttpProxy(String? proxyUrl) async {
    final normalized = proxyUrl?.trim() ?? '';
    final next = normalized.isEmpty ? null : normalized;
    _httpProxy = next;
    if (_disposed) return;
    final primary = _primary;
    if (primary != null) await _applyHttpProxyTo(primary);
    final voice = _voice;
    if (voice != null) await _applyHttpProxyTo(voice);
  }

  VoiceTrackResolver _ensureResolver() {
    final injected = voiceResolver;
    if (injected != null) return injected;
    return _ownedResolver ??= createDefaultVoiceTrackResolver(
      client: api.client,
    );
  }

  /// Pushes the persisted subtitle style, video fit mode, sync delays and
  /// subtitle presentation to [backend]. All hooks are invoked before the
  /// first await so callers may fire this synchronously before open; failures
  /// never block playback.
  Future<void> _applyPlaybackAppearance(PlaybackBackend backend) async {
    final prefs = playbackPreferences;
    audioDelayMs = PlaybackPreferences.clampAudioDelayMs(prefs.audioDelayMs);
    subtitleDelayMs = PlaybackPreferences.clampSubtitleDelayMs(
      prefs.subtitleDelayMs,
    );
    final subtitlePosition = PlaybackPreferences.clampSubtitlePosition(
      prefs.subtitlePosition,
    );
    final subtitleOutline = PlaybackPreferences.clampSubtitleOutline(
      prefs.subtitleOutline,
    );
    final futures = <Future<void>>[];
    Future<void>? invoke(Future<void> Function() hook) {
      try {
        final future = hook();
        futures.add(future);
        return future;
      } catch (_) {
        return null;
      }
    }

    invoke(
      () => backend.setSubtitleStyle(
        fontSize: prefs.subtitleFontSize,
        backgroundOpacity: prefs.subtitleBackgroundOpacity,
      ),
    );
    invoke(() => backend.setVideoFit(prefs.videoFit));
    invoke(() => backend.setVideoDecoderMode(prefs.decoderMode));
    invoke(() => backend.setAudioDelay(audioDelayMs));
    invoke(() => backend.setSubtitleDelay(subtitleDelayMs));
    invoke(
      () => backend.setSubtitlePresentation(
        position: subtitlePosition,
        outline: subtitleOutline,
      ),
    );
    for (final future in futures) {
      try {
        await future;
      } catch (_) {}
    }
  }

  /// Pushes engine-level preferences (HDR tone mapping, audio output device
  /// and dual subtitles) to [backend]. Failures never block playback.
  Future<void> _applyEnginePreferences(
    PlaybackBackend backend, {
    bool forceDual = false,
  }) async {
    final prefs = playbackPreferences;
    final futures = <Future<void>>[];
    void invoke(Future<void> Function() hook) {
      try {
        futures.add(hook());
      } catch (_) {
        // Engine property failures must never break playback.
      }
    }

    invoke(() => backend.setToneMapping(prefs.hdrToneMapping));
    final device = prefs.audioDevice.trim();
    invoke(() => backend.setAudioDevice(device.isEmpty ? null : device));
    futures.add(_applyDualSubtitles(backend, force: forceDual));
    for (final future in futures) {
      try {
        await future;
      } catch (_) {
        // Engine property failures must never break playback.
      }
    }
  }

  /// Applies the dual-subtitle secondary track (`secondary-sid`) or clears it.
  ///
  /// The secondary track id must be an mpv track id (integer); external
  /// tracks loaded through [PlaybackBackend.loadSubtitleData] are identified by
  /// controller keys instead of mpv ids, so they cannot be selected as the
  /// secondary track and are skipped.
  Future<void> _applyDualSubtitles(
    PlaybackBackend backend, {
    bool force = false,
  }) async {
    if (!playbackPreferences.dualSubtitlesEnabled) {
      if (force ||
          !_secondarySubtitleApplied ||
          _appliedSecondarySubtitleId != null) {
        _secondarySubtitleApplied = true;
        _appliedSecondarySubtitleId = null;
        try {
          await backend.setSecondarySubtitle(null);
        } catch (_) {}
      }
      return;
    }
    if (subtitleTracks.isEmpty && !force) return;
    final desired = _pickSecondarySubtitleTrackId();
    if (!force &&
        _secondarySubtitleApplied &&
        desired == _appliedSecondarySubtitleId) {
      return;
    }
    _secondarySubtitleApplied = true;
    _appliedSecondarySubtitleId = desired;
    try {
      await backend.setSecondarySubtitle(desired);
    } catch (_) {}
  }

  String _activePrimarySubtitleTrackId() {
    final selected = selectedSubtitleTrackId.trim();
    final lowerSelected = selected.toLowerCase();
    if (selected.isNotEmpty &&
        lowerSelected != 'auto' &&
        lowerSelected != 'no') {
      return selected;
    }
    final snapId = _primary?.snapshot.subtitleTrackId.trim() ?? '';
    final lowerSnap = snapId.toLowerCase();
    if (snapId.isNotEmpty && lowerSnap != 'auto' && lowerSnap != 'no') {
      return snapId;
    }
    return '';
  }

  static String _languageGroup(String language) {
    final lower = language.trim().toLowerCase();
    if (lower.startsWith('ru')) return 'ru';
    if (lower.startsWith('en')) return 'en';
    return lower;
  }

  /// Chooses the secondary subtitle track (mpv track id) that differs from the
  /// selected primary track, preferring Russian/English or a language
  /// different from the primary one. Returns `null` when no embedded numeric
  /// track is available.
  int? _pickSecondarySubtitleTrackId() {
    final primaryId = _activePrimarySubtitleTrackId();
    var primaryLang = '';
    if (primaryId.isNotEmpty) {
      for (final track in subtitleTracks) {
        if (track.id == primaryId) {
          primaryLang = track.language;
          break;
        }
      }
    }
    final primaryGroup = _languageGroup(primaryLang);
    final candidates = <(MediaTrackInfo, int)>[];
    for (final track in subtitleTracks) {
      if (track.kind != 'subtitle' || track.isExternal) continue;
      final id = track.id.trim();
      if (id.isEmpty || id == primaryId || id == 'auto' || id == 'no') {
        continue;
      }
      final numeric = int.tryParse(id);
      if (numeric == null) continue;
      candidates.add((track, numeric));
    }
    if (candidates.isEmpty) return null;
    int rank(MediaTrackInfo track) {
      final group = _languageGroup(track.language);
      final isRu = group == 'ru';
      final isEn = group == 'en';
      final differs =
          primaryGroup.isNotEmpty && group.isNotEmpty && group != primaryGroup;
      if (differs && (isRu || isEn)) return 0;
      if (isRu) return 1;
      if (isEn) return 2;
      return 3;
    }

    candidates.sort((a, b) {
      final byRank = rank(a.$1).compareTo(rank(b.$1));
      if (byRank != 0) return byRank;
      return a.$2.compareTo(b.$2);
    });
    return candidates.first.$2;
  }

  static bool _sameTracks(List<MediaTrackInfo> a, List<MediaTrackInfo> b) {
    if (identical(a, b)) return true;
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      final left = a[i];
      final right = b[i];
      if (left.id != right.id ||
          left.kind != right.kind ||
          left.title != right.title ||
          left.language != right.language ||
          left.isExternal != right.isExternal ||
          left.isDefault != right.isDefault) {
        return false;
      }
    }
    return true;
  }

  /// Applies updated playback preferences (for example after the settings
  /// screen saved them) to the active engine and controller state.
  Future<void> applyPlaybackPreferences(PlaybackPreferences prefs) async {
    playbackPreferences = prefs;
    if (_disposed) return;
    final backend = _primary;
    if (backend != null) {
      await _applyPlaybackAppearance(backend);
      await _applyEnginePreferences(backend, forceDual: true);
      try {
        await backend.setAudioPassthrough(prefs.audioPassthrough);
      } catch (_) {}
    }
    _rebuildMarkers();
    _maybeAutoSkipIntro();
    _updateSpeedMonitorForActiveSource();
    if (!_disposed) notifyListeners();
  }

  /// Lists audio output devices from the active engine; empty when no backend
  /// exists or the engine does not expose device enumeration.
  Future<List<AudioDeviceOption>> loadAudioDevices() async {
    final backend = _primary;
    if (backend == null) return const <AudioDeviceOption>[];
    try {
      return await backend.audioDevices();
    } catch (_) {
      return const <AudioDeviceOption>[];
    }
  }

  /// Selects the audio output device (or system default when `null`/blank),
  /// persists the choice in [PlaybackPreferences] and pushes it to the engine.
  Future<void> selectAudioDevice(String? name) async {
    final normalized = (name ?? '').trim();
    PlaybackPreferences latest;
    try {
      latest = await _playbackPreferences.load();
    } catch (_) {
      latest = playbackPreferences;
    }
    final next = latest.copyWith(audioDevice: normalized);
    playbackPreferences = next;
    try {
      await _playbackPreferences.save(next);
    } catch (_) {}
    try {
      await _primary?.setAudioDevice(normalized.isEmpty ? null : normalized);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Applies the chosen decoder mode to [backend] before a stream is opened
  /// (also re-applied on source switches and re-opens). Failures never block
  /// playback.
  Future<void> _applyDecoderModeTo(
    PlaybackBackend backend,
    VideoDecoderMode mode,
  ) async {
    try {
      await backend.setVideoDecoderMode(mode);
    } catch (_) {}
  }

  /// Currently active video surface (view layer wraps it in AspectRatio etc.).
  PlaybackBackend? get backend => _primary;

  /// Backend that can safely render video in a secondary surface (mini player):
  /// not disposed, no fatal error and ready after its first open.
  PlaybackBackend? get safeVideoBackend {
    final backend = _primary;
    if (backend == null || _disposed || fatalError != null) return null;
    if (!backend.snapshot.ready) return null;
    return backend;
  }

  void _releaseTorrent(String? hash) {
    final clean = hash?.trim() ?? '';
    if (clean.isEmpty || !hub.settings.hasConnection) return;
    unawaited(api.stopTorrent(hub.settings, hash: clean).catchError((_) {}));
  }

  void _releaseActiveTorrent() {
    final hash = activeTorrentHash;
    activeTorrentHash = null;
    _releaseTorrent(hash);
  }

  Future<void> open(PlaybackRequest next) async {
    final gen = ++_openGeneration;
    final continuingEpisode = _openingNextEpisode;
    _finishScrobbleSession();
    _resetScrobbleSessionState();
    _cancelStartupWatchdog();
    _resetStillWatchingForOpen(next, continuingEpisode: continuingEpisode);
    _releaseActiveTorrent();
    _activePlaybackUrl = '';
    _autoSkippedIntroKey = null;
    _autoSkippedSegmentKeys.clear();
    lastSkippedCategoryLabel = '';
    _stopSpeedMonitor(clearSuggestion: true);
    _autoSwitchOnSlowUsed = false;
    syncingSubtitles = false;
    _secondarySubtitleApplied = false;
    _appliedSecondarySubtitleId = null;
    await _stopVoice();
    _autoNextTimer?.cancel();
    _autoNextTimer = null;
    _autoNextPrompted = false;
    autoNextCountdown = -1;
    _locGeneration++;
    await _saveProgress(force: true);
    request = next;
    activeIndex = next.initialIndex.clamp(
      0,
      next.sources.isEmpty ? 0 : next.sources.length - 1,
    );
    activeSource = null;
    preparing = true;
    opening = true;
    fatalError = null;
    notice = null;
    position = Duration.zero;
    duration = Duration.zero;
    playing = false;
    buffering = false;
    completed = false;
    audioTracks = const [];
    subtitleTracks = const [];
    selectedAudioTrackId = 'auto';
    selectedSubtitleTrackId = 'auto';
    cacheStats = null;
    activeTorrentHash = null;
    _stopTorrentStats();
    videoFps = 0;
    markers = const SkipMarkers();
    localSkipMarkers = const LocalSkipMarkers();
    _providerMarkers = const SkipMarkers();
    _backendChapters = const [];
    _attemptedSources.clear();
    _sourceAttempts.clear();
    _failoverInProgress = false;
    _lastBackendError = '';
    _lastVoiceError = '';
    _lastCueVoiceError = '';
    _activeLocalizationCacheKey = null;
    _localizationFromCache = false;
    _localizationCacheRetryUsed = false;
    _skipLocalizationCacheOnce = false;
    _ruSubtitleData = null;
    _ruSubtitleTitle = 'Русские (перевод)';
    _externalSubtitleData.clear();
    ruSubtitleAttached = false;
    ruVoiceAttached = false;
    ruSubtitleWanted = false;
    localizationPhase = LocalizationPhase.idle;
    localizationProgress = 0;
    localizationStage = '';
    localizationMessage = '';
    localizationError = null;
    localizationMode = LocalizationMode.off;
    _audioPreferenceApplied = false;
    _pendingSubtitleSelect = null;
    _savedAudioPreference = '';
    _savedSubtitlePreference = '';
    _preferAudioLanguage = '';
    _preferAudioTitle = '';
    notifyListeners();

    // Load persisted progress and user preferences.
    var startPosition = Duration.zero;
    if (next.saveHistory && library != null) {
      try {
        final saved = await library!.getProgress(
          next.profileType,
          next.card.id,
          episodeKey: next.episodeKey,
        );
        if (gen != _openGeneration) return;
        if (saved != null) {
          if (saved.positionMs > 5000 &&
              (saved.durationMs <= 0 ||
                  saved.positionMs < saved.durationMs * 0.95)) {
            startPosition = Duration(milliseconds: saved.positionMs);
          }
          _savedAudioPreference = saved.audioTrack;
          _savedSubtitlePreference = saved.subtitleTrack;
        }
        final savedVolume = await library!.getSetting(
          next.profileType,
          'player',
          'volume',
        );
        if (gen != _openGeneration) return;
        final parsedVolume = double.tryParse(savedVolume ?? '');
        if (parsedVolume != null && parsedVolume >= 0 && parsedVolume <= 100) {
          volume = parsedVolume;
        }
        _preferAudioLanguage =
            await library!.getSetting(
              next.profileType,
              'player',
              'audio_language',
            ) ??
            '';
        _preferAudioTitle =
            await library!.getSetting(
              next.profileType,
              'player',
              'audio_title',
            ) ??
            '';
        final savedRate = await library!.getSetting(
          next.profileType,
          'player',
          'rate',
        );
        final parsedRate = double.tryParse(savedRate ?? '');
        if (parsedRate != null && parsedRate >= 0.25 && parsedRate <= 2) {
          playbackRate = parsedRate;
        }
      } catch (_) {
        // Local DB errors must not block playback.
      }
    }
    if (gen != _openGeneration) return;
    try {
      playbackPreferences = await _playbackPreferences.load();
    } catch (_) {
      playbackPreferences = const PlaybackPreferences();
    }
    if (gen != _openGeneration) return;
    final existingBackend = _primary;
    if (existingBackend != null) {
      await _applyHttpProxyTo(existingBackend);
      await _applyDecoderModeTo(
        existingBackend,
        playbackPreferences.decoderMode,
      );
      await _applyEnginePreferences(existingBackend, forceDual: true);
    }
    if (gen != _openGeneration) return;
    try {
      localSkipMarkers = await _loadLocalSkipMarkers(next);
    } catch (_) {
      localSkipMarkers = const LocalSkipMarkers();
    }
    if (gen != _openGeneration) return;
    _rebuildMarkers();

    if (next.localFilePath.trim().isNotEmpty) {
      await _startLocalFile(gen, next.localFilePath, startPosition);
    } else if (next.sources.isEmpty) {
      preparing = false;
      opening = false;
      fatalError = 'Для этого тайтла не найдено ни одного источника';
      notifyListeners();
    } else {
      await _startSource(activeIndex, startPosition: startPosition);
    }
    if (gen != _openGeneration) return;
    opening = false;
    preparing = false;
    notifyListeners();
  }

  Future<void> _startLocalFile(
    int gen,
    String path,
    Duration startPosition,
  ) async {
    _restartScrobbleForNewSource();
    final backend = _ensurePrimary();
    _activePlaybackUrl = path;
    try {
      await _applyDecoderModeTo(backend, playbackPreferences.decoderMode);
      if (gen != _openGeneration) return;
      await backend.open(
        path,
        startPosition: startPosition,
        title: request?.card.title,
      );
      if (gen != _openGeneration) return;
      await _applyPlaybackAppearance(backend);
      await _applyEnginePreferences(backend, forceDual: true);
      try {
        await backend.setAudioPassthrough(playbackPreferences.audioPassthrough);
      } catch (_) {}
      await backend.setVolume(_effectivePrimaryVolume());
      await backend.setRate(playbackRate);
      _startProgressTimer();
      notifyListeners();
    } catch (e) {
      if (gen != _openGeneration) return;
      fatalError = 'Не удалось открыть скачанный файл: $e';
    }
  }

  Future<void> _startSource(int index, {Duration? startPosition}) async {
    final req = request;
    if (req == null) return;
    _restartScrobbleForNewSource();
    if (index < 0 || index >= req.sources.length) {
      preparing = false;
      fatalError = 'Источник недоступен';
      notifyListeners();
      return;
    }
    final gen = _openGeneration;
    final seq = ++_sourceSeq;
    _cancelStartupWatchdog();
    activeIndex = index;
    activeSource = req.sources[index];
    preparing = true;
    fatalError = null;
    _lastBackendError = '';
    _autoSkippedIntroKey = null;
    _autoSkippedSegmentKeys.clear();
    _stopSpeedMonitor(clearSuggestion: true);
    final previousTorrent = activeTorrentHash;
    activeTorrentHash = null;
    _activePlaybackUrl = '';
    _releaseTorrent(previousTorrent);
    notifyListeners();

    final source = activeSource!;
    if (!source.canPlay) {
      await _failSource(
        index,
        source.isTorrent
            ? 'в источнике нет magnet-ссылки'
            : 'источник не вернул воспроизводимый URL',
      );
      return;
    }

    String url;
    String? torrentHash;
    TorrentCacheStats? stats;
    final headers = <String, String>{};
    if (source.isTorrent) {
      if (!hub.settings.hasConnection) {
        await _failSource(index, 'Hub не настроен');
        return;
      }
      try {
        final result = await api.torrentStream(
          hub.settings,
          magnetUri: source.magnetUri!.trim(),
          deviceClass: deviceClass ?? defaultDeviceClass(),
        );
        if (seq != _sourceSeq || gen != _openGeneration) return;
        url = result.streamUrl;
        torrentHash = result.hash;
        stats = result.cacheStats;
      } on HubApiException catch (e) {
        if (seq != _sourceSeq || gen != _openGeneration) return;
        await _failSource(index, e.message);
        return;
      } catch (e) {
        if (seq != _sourceSeq || gen != _openGeneration) return;
        await _failSource(index, 'TorrServer недоступен: $e');
        return;
      }
    } else {
      final urls = _candidateStreamUrls(source);
      final attempt = _sourceAttempts[index] ?? 0;
      url = attempt > 0 && attempt < urls.length ? urls[attempt] : urls[0];
      if (url.startsWith('http://') || url.startsWith('https://')) {
        headers['User-Agent'] = 'OmniCinema';
        // Some HLS CDNs (Alloha/Collaps) require Origin/Referer or a specific
        // User-Agent from the embed page; the Hub supplies them per source.
        for (final entry in source.headers.entries) {
          if (entry.value.trim().isNotEmpty) {
            headers[entry.key] = entry.value;
          }
        }
      }
    }
    if (url.trim().isEmpty) {
      await _failSource(index, 'пустой URL потока');
      return;
    }
    if (seq != _sourceSeq || gen != _openGeneration) return;

    cacheStats = stats;
    activeTorrentHash = torrentHash;
    _activePlaybackUrl = url;
    _startTorrentStats(torrentHash);
    final backend = _ensurePrimary();
    try {
      await _applyDecoderModeTo(backend, playbackPreferences.decoderMode);
      if (seq != _sourceSeq || gen != _openGeneration) return;
      await backend.open(
        url,
        startPosition: startPosition,
        headers: headers.isEmpty ? null : headers,
        title: req.card.title,
      );
    } catch (e) {
      if (seq != _sourceSeq || gen != _openGeneration) return;
      await _failSource(index, 'плеер не смог открыть поток: $e');
      return;
    }
    if (seq != _sourceSeq || gen != _openGeneration) return;
    preparing = false;
    await _applyPlaybackAppearance(backend);
    await _applyEnginePreferences(backend, forceDual: true);
    try {
      await backend.setAudioPassthrough(playbackPreferences.audioPassthrough);
      await backend.setVolume(_effectivePrimaryVolume());
      await backend.setRate(playbackRate);
    } catch (_) {}
    _armStartupWatchdog(seq, gen, index);
    // Re-attach RU subtitles after (re)open — MediaKitBackend clears external
    // tracks on open.
    if (ruSubtitleAttached && _ruSubtitleData != null) {
      _externalSubtitleData['ru-localization'] = _SubtitleTrackPayload(
        data: _ruSubtitleData!,
        title: _ruSubtitleTitle,
        language: 'ru',
      );
      try {
        await backend.loadSubtitleData(
          _ruSubtitleData!,
          id: 'ru-localization',
          title: _ruSubtitleTitle,
          language: 'ru',
          select: true,
        );
      } catch (_) {}
    } else if (_pendingSubtitleSelect != null) {
      try {
        await backend.selectSubtitleTrack(_pendingSubtitleSelect!);
      } catch (_) {}
    }
    if (_cueScheduler != null) {
      unawaited(_syncCueScheduler());
    } else {
      _syncVoicePlayback();
    }
    _startProgressTimer();
    if (req.saveHistory) {
      unawaited(_loadSkipMarkers(gen));
    }
    _updateSpeedMonitorForActiveSource();
    notifyListeners();

    if (req.autoLocalize &&
        req.saveHistory &&
        req.card.id.isNotEmpty &&
        hub.settings.hasConnection &&
        hub.settings.mode != LocalizationMode.off &&
        !source.hasRuSubs &&
        !source.hasRuVoice) {
      unawaited(startLocalization(auto: true));
    }
  }

  /// Ordered playable URLs for a direct source: primary play_url followed by
  /// its mirror fallback_urls.
  List<String> _candidateStreamUrls(PlayableSource source) {
    if (source.isTorrent) return <String>[source.playUrl];
    final urls = <String>[];
    for (final candidate in [source.playUrl, ...source.fallbackUrls]) {
      final trimmed = candidate.trim();
      final lower = trimmed.toLowerCase();
      if (trimmed.isEmpty ||
          urls.contains(trimmed) ||
          (!lower.startsWith('http://') && !lower.startsWith('https://'))) {
        continue;
      }
      urls.add(trimmed);
    }
    return urls.isEmpty ? <String>[source.playUrl] : urls;
  }

  Future<void> _failSource(int index, String reason) async {
    if (_disposed) return;
    if (_failoverInProgress) return;
    _failoverInProgress = true;
    _cancelStartupWatchdog();
    _attemptedSources.add(index);
    _stopTorrentStats();
    final current = activeSource;
    if (current != null && !current.isTorrent) {
      final urls = _candidateStreamUrls(current);
      final nextAttempt = (_sourceAttempts[index] ?? 0) + 1;
      if (nextAttempt < urls.length) {
        _sourceAttempts[index] = nextAttempt;
        notice =
            'Источник «${current.providerName}»: зеркало '
            '${nextAttempt + 1}/${urls.length} недоступно ($reason). '
            'Пробую следующее зеркало.';
        _failoverInProgress = false;
        notifyListeners();
        await _startSource(index, startPosition: position);
        return;
      }
    }
    final req = request;
    if (req != null) {
      final candidate = _pickFailoverCandidate(req, index);
      if (candidate != null) {
        final currentPosition = position;
        _sourceAttempts.remove(candidate);
        notice =
            'Источник «${req.sources[index].providerName}» недоступен ($reason). '
            'Переключаюсь на «${req.sources[candidate].providerName}».';
        _failoverInProgress = false;
        notifyListeners();
        await _startSource(candidate, startPosition: currentPosition);
        return;
      }
    }
    _failoverInProgress = false;
    preparing = false;
    playing = false;
    buffering = false;
    _activePlaybackUrl = '';
    _stopSpeedMonitor(clearSuggestion: true);
    _releaseActiveTorrent();
    final detail = reason.trim();
    fatalError =
        'Не удалось воспроизвести ни один источник'
        '${detail.isEmpty ? '' : ': $detail'}. '
        'Позиция сохранена — попробуйте другой источник или повторите позже.';
    await _saveProgress(force: true);
    if (_disposed) return;
    notifyListeners();
  }

  /// Chooses the next source for failover: first a playable direct source of a
  /// provider not yet attempted (so a dead CDN skips its remaining voices),
  /// then a fresh provider's torrent, then remaining direct/torrent sources.
  int? _pickFailoverCandidate(PlaybackRequest req, int failedIndex) {
    bool providerAttempted(String provider) {
      for (final idx in _attemptedSources) {
        if (idx >= 0 &&
            idx < req.sources.length &&
            req.sources[idx].providerName == provider) {
          return true;
        }
      }
      return false;
    }

    int? find(bool Function(PlayableSource source) accept) {
      for (var i = 1; i <= req.sources.length; i++) {
        final candidate = (failedIndex + i) % req.sources.length;
        if (_attemptedSources.contains(candidate)) continue;
        final source = req.sources[candidate];
        if (!source.canPlay) {
          _attemptedSources.add(candidate);
          continue;
        }
        if (accept(source)) return candidate;
      }
      return null;
    }

    bool fresh(PlayableSource source) =>
        !providerAttempted(source.providerName);
    return find((source) => fresh(source) && !source.isTorrent) ??
        find(fresh) ??
        find((source) => !source.isTorrent) ??
        find((_) => true);
  }

  Future<void> retry() async {
    final req = request;
    if (req == null) return;
    _attemptedSources.clear();
    _sourceAttempts.remove(activeIndex);
    fatalError = null;
    notice = null;
    if (req.localFilePath.trim().isNotEmpty) {
      preparing = true;
      notifyListeners();
      await _startLocalFile(_openGeneration, req.localFilePath, position);
      preparing = false;
      notifyListeners();
      return;
    }
    await _startSource(activeIndex, startPosition: position);
  }

  /// Switches to another stream/mirror keeping the current playback position.
  Future<void> switchSource(int index) async {
    final req = request;
    if (req == null || index < 0 || index >= req.sources.length) return;
    if (index == activeIndex && fatalError == null) return;
    final currentPosition = position;
    _attemptedSources.clear();
    _sourceAttempts.remove(index);
    fatalError = null;
    notice = null;
    await _saveProgress(force: true);
    await _startSource(index, startPosition: currentPosition);
  }

  // --------------------------------------------------------------- primary events

  void _onPrimaryChanged() {
    if (_disposed) return;
    final backend = _primary;
    if (backend == null) return;
    final snap = backend.snapshot;
    final previousSubtitleTracks = subtitleTracks;
    final previousSubtitleTrackId = selectedSubtitleTrackId;
    position = snap.position;
    duration = snap.duration;
    playing = snap.playing;
    buffering = snap.buffering;
    completed = snap.completed;
    audioTracks = snap.audioTracks;
    subtitleTracks = snap.subtitleTracks;
    selectedAudioTrackId = snap.audioTrackId;
    selectedSubtitleTrackId = snap.subtitleTrackId;
    if (!_sameTracks(previousSubtitleTracks, snap.subtitleTracks) ||
        previousSubtitleTrackId != snap.subtitleTrackId) {
      unawaited(_applyDualSubtitles(backend, force: true));
    }
    if (_hasPlaybackStarted(snap)) {
      _cancelStartupWatchdog();
    }
    if (snap.videoFps > 0) {
      if (snap.videoFps != videoFps) {
        videoFps = snap.videoFps;
        unawaited(_syncAfrRate(videoFps));
      }
    } else if (videoFps > 0 && (preparing || opening)) {
      // mpv may briefly report 0 fps during (re)open/seek; only an explicit
      // open reset clears the display mode, not a transient zero while playing.
      videoFps = 0;
    }
    if (_chaptersChanged(snap.chapters)) {
      _backendChapters = snap.chapters;
      _rebuildMarkers();
      _maybeAutoSkipIntro();
    }

    if (snap.error.isNotEmpty && snap.error != _lastBackendError) {
      _lastBackendError = snap.error;
      _cancelStartupWatchdog();
      if (!preparing) {
        unawaited(_failSource(activeIndex, snap.error));
      }
    }
    _maybeApplyPendingAudio();
    if (_cueScheduler != null) {
      unawaited(_syncCueScheduler());
    } else {
      _syncVoicePlayback();
      _syncVoicePosition();
    }
    _maybeAutoSkipIntro();
    _maybeStartAutoNext();
    _updateWatchTicker();
    if (completed) {
      _finishScrobbleSession();
    } else {
      _maybeScrobbleStart();
    }
    _syncMediaSession();
    notifyListeners();
  }

  /// Publishes the current title and transport state to the Android
  /// MediaSession (notification/lock screen/TV remote). Position updates are
  /// throttled to whole seconds to avoid flooding the platform channel.
  void _syncMediaSession() {
    if (_disposed) return;
    final req = request;
    if (req == null) return;
    if (!_mediaSessionHandlerBound) {
      _mediaSessionHandlerBound = true;
      _mediaSession.setActionHandler(_handleMediaSessionAction);
    }
    final title = req.card.title.trim().isEmpty
        ? 'OmniCinema'
        : req.card.title.trim();
    final parts = <String>[];
    if (req.season > 0 && req.episode > 0) {
      parts.add('Сезон ${req.season}, серия ${req.episode}');
    }
    final source = activeSource;
    if (source != null &&
        source.voiceStudio != null &&
        source.voiceStudio!.trim().isNotEmpty) {
      parts.add(source.voiceStudio!.trim());
    }
    final artist = parts.join(' • ');
    // Snap the position to seconds: MediaSession only needs coarse progress.
    final snapped = Duration(seconds: position.inSeconds);
    final changed =
        !_mediaSessionActive ||
        title != _mediaSessionTitle ||
        artist != _mediaSessionArtist ||
        duration != _mediaSessionDuration ||
        playing != _mediaSessionPlaying ||
        snapped != _mediaSessionPosition;
    if (!changed) return;
    _mediaSessionActive = true;
    _mediaSessionTitle = title;
    _mediaSessionArtist = artist;
    _mediaSessionDuration = duration;
    _mediaSessionPosition = snapped;
    _mediaSessionPlaying = playing;
    unawaited(
      _mediaSession.update(
        title: title,
        artist: artist,
        duration: duration > Duration.zero ? duration : null,
        position: position,
        playing: playing,
      ),
    );
  }

  void _handleMediaSessionAction(
    MediaSessionAction action,
    Duration? actionPosition,
  ) {
    if (_disposed) return;
    switch (action) {
      case MediaSessionAction.play:
        unawaited(play());
      case MediaSessionAction.pause:
        unawaited(pause());
      case MediaSessionAction.stop:
        unawaited(pause());
      case MediaSessionAction.seek:
        if (actionPosition != null) {
          unawaited(seek(actionPosition));
        }
      case MediaSessionAction.next:
      case MediaSessionAction.previous:
        // Episode navigation from the system session is not exposed by the
        // controller yet; the UI handles auto-next inside the player.
        break;
    }
  }

  void _onVoiceChanged() {
    if (_disposed) return;
    final voice = _voice;
    if (voice == null) return;
    final snap = voice.snapshot;
    if (_cueScheduler != null) {
      if (snap.error.isNotEmpty && snap.error != _lastCueVoiceError) {
        _lastCueVoiceError = snap.error;
        unawaited(_handleCueVoiceFatal(snap.error));
      }
      return;
    }
    if (snap.error.isNotEmpty && snap.error != _lastVoiceError) {
      _lastVoiceError = snap.error;
      ruVoiceAttached = false;
      localizationMessage = 'Голосовая дорожка остановлена: ${snap.error}';
      notifyListeners();
    }
  }

  void _maybeApplyPendingAudio() {
    if (_audioPreferenceApplied) return;
    if (audioTracks.isEmpty) return;
    MediaTrackInfo? match;
    // 1) Exact saved track id from local history.
    if (_savedAudioPreference.isNotEmpty) {
      for (final track in audioTracks) {
        if (track.id == _savedAudioPreference) {
          match = track;
          break;
        }
      }
    }
    // 2) Same language/title chosen in a previous episode/session.
    if (match == null &&
        (_preferAudioLanguage.isNotEmpty || _preferAudioTitle.isNotEmpty)) {
      for (final track in audioTracks) {
        final langOk =
            _preferAudioLanguage.isEmpty ||
            track.language.toLowerCase() == _preferAudioLanguage.toLowerCase();
        final titleOk =
            _preferAudioTitle.isEmpty || track.title == _preferAudioTitle;
        if (langOk && titleOk) {
          match = track;
          break;
        }
      }
    }
    _audioPreferenceApplied = true;
    if (match != null && match.id != selectedAudioTrackId) {
      _primary?.selectAudioTrack(match.id);
    }
  }

  // --------------------------------------------------------------- controls

  Future<void> play() async {
    if (stillWatchingPromptVisible) return;
    final backend = _primary;
    if (backend == null) return;
    if (completed) {
      await seek(Duration.zero);
    }
    await backend.play();
    if (_cueScheduler != null) {
      await _syncCueScheduler();
    } else {
      _syncVoicePlayback();
    }
    _syncMediaSession();
  }

  Future<void> pause() async {
    final wasPlaying = playing;
    await _primary?.pause();
    if (_cueScheduler != null) {
      await _syncCueScheduler();
    } else {
      await _voice?.pause();
    }
    _syncMediaSession();
    await _saveProgress(force: true);
    _maybeScrobblePause(wasPlaying: wasPlaying);
  }

  Future<void> togglePlay() async {
    if (stillWatchingPromptVisible) return;
    if (playing) {
      await pause();
    } else {
      await play();
    }
  }

  Future<void> seek(Duration target) async {
    if (stillWatchingPromptVisible) return;
    final backend = _primary;
    if (backend == null) return;
    var value = target;
    if (value < Duration.zero) value = Duration.zero;
    if (duration > Duration.zero && value > duration) value = duration;
    position = value;
    completed = false;
    await backend.seek(value);
    if (_cueScheduler != null) {
      await _cueScheduler!.onSeek(value);
    } else if (ruVoiceAttached && _voice != null) {
      try {
        await _voice!.seek(value);
      } catch (_) {}
    }
    _lastVoiceSync = DateTime.now();
    notifyListeners();
  }

  Future<void> seekBy(Duration delta) => seek(position + delta);

  Future<void> setVolume(double value) async {
    volume = value.clamp(0, 100);
    if (volume > 0) muted = false;
    await _applyVolumes();
    notifyListeners();
  }

  Future<void> toggleMute() async {
    muted = !muted;
    await _applyVolumes();
    notifyListeners();
  }

  double _effectivePrimaryVolume() {
    final base = muted ? 0.0 : volume;
    return base * (ruVoiceAttached ? duckFactor : 1.0);
  }

  double _effectiveVoiceVolume() => muted ? 0.0 : volume;

  Future<void> _applyVolumes() async {
    try {
      await _primary?.setVolume(_effectivePrimaryVolume());
    } catch (_) {}
    if (_cueScheduler != null) {
      try {
        await _cueScheduler!.setVolume(_effectiveVoiceVolume());
      } catch (_) {}
    } else if (_voice != null) {
      try {
        await _voice!.setVolume(_effectiveVoiceVolume());
      } catch (_) {}
    }
  }

  Future<void> setRate(double rate) async {
    playbackRate = rate.clamp(0.25, 2.0);
    try {
      await _primary?.setRate(playbackRate);
      if (_cueScheduler != null) {
        await _cueScheduler!.onRate(playbackRate);
      } else {
        await _voice?.setRate(playbackRate);
      }
    } catch (_) {}
    notifyListeners();
  }

  Future<void> selectAudioTrack(String id) async {
    _savedAudioPreference = id;
    MediaTrackInfo? info;
    for (final track in audioTracks) {
      if (track.id == id) {
        info = track;
        break;
      }
    }
    if (info != null) {
      _preferAudioLanguage = info.language;
      _preferAudioTitle = info.title;
    }
    selectedAudioTrackId = id;
    _audioPreferenceApplied = true;
    notifyListeners();
    try {
      await _primary?.selectAudioTrack(id);
      if (library != null && request != null) {
        await library!.setSetting(
          request!.profileType,
          'player',
          'audio_language',
          _preferAudioLanguage,
        );
        await library!.setSetting(
          request!.profileType,
          'player',
          'audio_title',
          _preferAudioTitle,
        );
      }
    } catch (e) {
      notice = 'Не удалось переключить аудиодорожку: $e';
      notifyListeners();
    }
    await _saveProgress(force: true);
  }

  Future<void> selectSubtitleTrack(String id) async {
    selectedSubtitleTrackId = id;
    _pendingSubtitleSelect = id == 'no' ? null : id;
    _savedSubtitlePreference = id;
    notifyListeners();
    try {
      final ruData =
          _ruSubtitleData ?? _externalSubtitleData['ru-localization']?.data;
      if (id == 'ru-localization' && ruData != null) {
        await _primary?.loadSubtitleData(
          ruData,
          id: 'ru-localization',
          title: _ruSubtitleTitle,
          language: 'ru',
          select: true,
        );
      } else {
        await _primary?.selectSubtitleTrack(id);
      }
      if (id != 'ru-localization') {
        ruSubtitleAttached = false;
      }
    } catch (e) {
      notice = 'Не удалось переключить субтитры: $e';
      notifyListeners();
    }
    if (playbackPreferences.dualSubtitlesEnabled) {
      final backend = _primary;
      if (backend != null) {
        unawaited(_applyDualSubtitles(backend, force: true));
      }
    }
    await _saveProgress(force: true);
  }

  // ------------------------------------------------------- subtitle auto-sync

  /// Registers an external subtitle payload (WebVTT/SRT/ASS) with the engine
  /// and remembers its cues so [autoSyncSubtitles] can align it against the
  /// video duration or another loaded subtitle track.
  Future<void> loadSubtitleTrackData(
    String data, {
    required String id,
    String title = '',
    String language = '',
    bool select = true,
  }) async {
    final cleanId = id.trim();
    if (cleanId.isEmpty || _disposed) return;
    final normalized = ensureWebVtt(data);
    final cleanTitle = title.trim();
    final cleanLanguage = language.trim();
    _externalSubtitleData[cleanId] = _SubtitleTrackPayload(
      data: normalized,
      title: cleanTitle,
      language: cleanLanguage,
    );
    if (cleanId == 'ru-localization') {
      _ruSubtitleData = normalized;
      if (cleanTitle.isNotEmpty) _ruSubtitleTitle = cleanTitle;
    }
    if (select) {
      selectedSubtitleTrackId = cleanId;
      _pendingSubtitleSelect = cleanId;
    }
    try {
      await _primary?.loadSubtitleData(
        normalized,
        id: cleanId,
        title: cleanTitle,
        language: cleanLanguage,
        select: select,
      );
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  String? _resolveSyncSubtitleTrackId() {
    String? pick(String raw) {
      final id = raw.trim();
      if (id.isEmpty || id == 'auto' || id == 'no') return null;
      if (!_externalSubtitleData.containsKey(id)) return null;
      return id;
    }

    final selected = pick(selectedSubtitleTrackId);
    if (selected != null) return selected;
    final pending = pick(_pendingSubtitleSelect ?? '');
    if (pending != null) return pending;
    if (ruSubtitleAttached &&
        _externalSubtitleData.containsKey('ru-localization')) {
      return 'ru-localization';
    }
    if (_externalSubtitleData.length == 1) {
      return _externalSubtitleData.keys.first;
    }
    return null;
  }

  /// Estimates and applies subtitle timeline correction for the active
  /// external subtitle track.
  ///
  /// The reference is another loaded subtitle track (preferring a different
  /// language) when available, otherwise the known video duration. Small
  /// offsets are applied through the subtitle-delay mechanism; a stretch
  /// (> 3 % scale deviation) with a reference rewrites the cues and re-registers
  /// them with the engine. Returns a ready-to-show Russian status message.
  Future<String> autoSyncSubtitles() async {
    if (_disposed) return 'Не удалось синхронизировать: плеер закрыт';
    if (syncingSubtitles) return 'Синхронизация субтитров уже выполняется';
    final activeId = _resolveSyncSubtitleTrackId();
    if (activeId == null) {
      return 'Не удалось синхронизировать: нет данных субтитров';
    }
    final activePayload = _externalSubtitleData[activeId]!;
    final cues = parseSubtitleCues(activePayload.data);
    if (cues.isEmpty) {
      return 'Не удалось синхронизировать: нет данных субтитров';
    }
    syncingSubtitles = true;
    if (!_disposed) notifyListeners();
    try {
      final activeGroup = _languageGroup(activePayload.language);
      List<SubtitleCue>? referenceCues;
      for (final entry in _externalSubtitleData.entries) {
        if (entry.key == activeId) continue;
        final parsed = parseSubtitleCues(entry.value.data);
        if (parsed.length < 2) continue;
        final differentLanguage =
            activeGroup.isNotEmpty &&
            _languageGroup(entry.value.language) != activeGroup;
        if (referenceCues == null || differentLanguage) {
          referenceCues = parsed;
        }
        if (differentLanguage) break;
      }

      final result = estimateSubtitleSync(
        cues: cues,
        reference: referenceCues,
        videoDuration: duration > Duration.zero ? duration : null,
      );
      if (result.confidence < 0.15) {
        return 'Не удалось синхронизировать: не найдено соответствие субтитров';
      }
      final scaleDeviates = (result.scale - 1.0).abs() > 0.03;
      if (scaleDeviates) {
        if (referenceCues == null) {
          await setSubtitleDelay(result.offsetMs);
          return 'Субтитры подстроены по сдвигу; растяжение недоступно '
              '(сдвиг ${formatSubtitleSyncOffset(subtitleDelayMs)})';
        }
        final transformed = transformCues(
          cues,
          offsetMs: result.offsetMs,
          scale: result.scale,
        );
        if (transformed.isEmpty) {
          return 'Не удалось синхронизировать: не удалось применить растяжение';
        }
        final newData = buildWebVttCues(transformed);
        final title = activePayload.title.isNotEmpty
            ? activePayload.title
            : (activeId == 'ru-localization' ? _ruSubtitleTitle : '');
        final language = activePayload.language.isNotEmpty
            ? activePayload.language
            : (activeId == 'ru-localization' ? 'ru' : '');
        _externalSubtitleData[activeId] = _SubtitleTrackPayload(
          data: newData,
          title: title,
          language: language,
        );
        if (activeId == 'ru-localization') {
          _ruSubtitleData = newData;
        }
        await setSubtitleDelay(0);
        final backend = _primary;
        if (backend != null) {
          try {
            await backend.loadSubtitleData(
              newData,
              id: activeId,
              title: title,
              language: language,
              select: true,
            );
          } catch (_) {
            return 'Не удалось синхронизировать: движок не принял '
                'исправленные субтитры';
          }
        }
        final offsetText = formatSubtitleSyncOffset(result.offsetMs);
        final scaleText = result.scale.toStringAsFixed(2);
        return 'Субтитры синхронизированы (сдвиг $offsetText, '
            'растяжение ×$scaleText)';
      }
      await setSubtitleDelay(result.offsetMs);
      final offsetText = formatSubtitleSyncOffset(subtitleDelayMs);
      return 'Субтитры синхронизированы (сдвиг $offsetText)';
    } finally {
      syncingSubtitles = false;
      if (!_disposed) notifyListeners();
    }
  }

  // --------------------------------------------------------------- voice sync

  void _syncVoicePlayback() {
    if (_cueScheduler != null) return;
    final voice = _voice;
    final backend = _primary;
    if (voice == null || backend == null || !ruVoiceAttached) return;
    final snap = backend.snapshot;
    if (snap.playing && !snap.buffering && !snap.completed) {
      unawaited(voice.play().catchError((_) {}));
    } else {
      unawaited(voice.pause().catchError((_) {}));
    }
  }

  void _syncVoicePosition() {
    if (_cueScheduler != null) return;
    final voice = _voice;
    final backend = _primary;
    if (voice == null || backend == null || !ruVoiceAttached) return;
    if (!playing || buffering) return;
    final now = DateTime.now();
    if (now.difference(_lastVoiceSync) < const Duration(milliseconds: 1500)) {
      return;
    }
    final voicePos = voice.snapshot.position;
    final drift = (voicePos - position).abs();
    if (drift > const Duration(milliseconds: 700)) {
      _lastVoiceSync = now;
      unawaited(voice.seek(position).catchError((_) {}));
    }
  }

  void _startTorrentStats(String? hash) {
    _statsTimer?.cancel();
    _statsTimer = null;
    if (hash == null || hash.trim().isEmpty) return;
    _statsTimer = Timer.periodic(statsPollInterval, (_) {
      unawaited(refreshTorrentStats());
    });
  }

  void _stopTorrentStats() {
    _statsTimer?.cancel();
    _statsTimer = null;
  }

  /// Polls live TorrServer cache stats for the active torrent (HUD on pause).
  Future<void> refreshTorrentStats() async {
    final hash = activeTorrentHash;
    if (hash == null ||
        hash.trim().isEmpty ||
        _statsPollInFlight ||
        _disposed ||
        !hub.settings.hasConnection) {
      return;
    }
    _statsPollInFlight = true;
    final gen = _openGeneration;
    try {
      final stats = await api.torrentStats(hub.settings, hash: hash);
      if (_disposed || gen != _openGeneration || activeTorrentHash != hash) {
        return;
      }
      cacheStats = stats;
      notifyListeners();
    } on HubApiException catch (e) {
      if (_disposed || gen != _openGeneration || activeTorrentHash != hash) {
        return;
      }
      if (e.statusCode == 404) {
        // Torrent was dropped from TorrServer: hide the HUD honestly.
        cacheStats = null;
        _stopTorrentStats();
        notifyListeners();
      }
    } catch (_) {
      // Transient network errors keep the last known stats.
    } finally {
      _statsPollInFlight = false;
    }
  }

  // ------------------------------------------------------- network monitor

  void _updateSpeedMonitorForActiveSource() {
    final source = activeSource;
    final torrentHash = activeTorrentHash?.trim() ?? '';
    final wants =
        !_disposed &&
        source != null &&
        source.isTorrent &&
        torrentHash.isNotEmpty &&
        playbackPreferences.speedMonitorEnabled;
    if (!wants) {
      _stopSpeedMonitor(clearSuggestion: true);
      return;
    }
    final threshold = PlaybackPreferences.clampNetworkSpeedThresholdKbps(
      playbackPreferences.networkSpeedThresholdKbps,
    );
    if (_speedMonitor == null || _speedMonitorThreshold != threshold) {
      _speedMonitorThreshold = threshold;
      _speedMonitor = NetworkSpeedMonitor(thresholdKbps: threshold);
    }
    _speedTimer?.cancel();
    final interval = speedSampleInterval <= Duration.zero
        ? const Duration(seconds: 5)
        : speedSampleInterval;
    _speedTimer = Timer.periodic(interval, (_) => _onSpeedSampleTick());
  }

  void _stopSpeedMonitor({required bool clearSuggestion}) {
    _speedTimer?.cancel();
    _speedTimer = null;
    _speedMonitor?.reset();
    _speedMonitor = null;
    _speedMonitorThreshold = null;
    currentNetworkSpeedKbps = null;
    if (clearSuggestion) slowNetworkSuggestion = null;
  }

  void _onSpeedSampleTick() {
    if (_disposed) return;
    final source = activeSource;
    if (source == null ||
        !source.isTorrent ||
        !playbackPreferences.speedMonitorEnabled) {
      _stopSpeedMonitor(clearSuggestion: true);
      if (!_disposed) notifyListeners();
      return;
    }
    final stats = cacheStats;
    if (stats == null) return;
    final kbps = NetworkSpeedMonitor.kbpsFromBytesPerSecond(
      stats.downloadSpeed,
    );
    currentNetworkSpeedKbps = kbps;
    unawaited(_handleSpeedSample(kbps));
  }

  Future<void> _handleSpeedSample(int kbps) async {
    final monitor = _speedMonitor;
    if (monitor == null || _disposed) return;
    final torrentActive = activeSource?.isTorrent == true;
    final advice = monitor.addSample(kbps: kbps, torrentActive: torrentActive);
    if (advice == SpeedAdvice.slow) {
      final suggestion = _buildSlowNetworkSuggestion(kbps);
      if (suggestion == null) return;
      slowNetworkSuggestion = suggestion;
      if (!_disposed) notifyListeners();
      if (playbackPreferences.autoSwitchOnSlow && !_autoSwitchOnSlowUsed) {
        _autoSwitchOnSlowUsed = true;
        await switchToSuggestedOnlineSource();
      }
    } else if (advice == SpeedAdvice.recovered) {
      if (slowNetworkSuggestion != null) {
        slowNetworkSuggestion = null;
        if (!_disposed) notifyListeners();
      }
    }
  }

  SlowNetworkSuggestion? _buildSlowNetworkSuggestion(int kbps) {
    final req = request;
    if (req == null) return null;
    final candidates = <(int, PlayableSource)>[];
    for (var i = 0; i < req.sources.length; i++) {
      final source = req.sources[i];
      if (i == activeIndex) continue;
      if (source.isTorrent || !source.canPlay) continue;
      candidates.add((i, source));
    }
    if (candidates.isEmpty) return null;
    int rank(String quality) {
      final q = quality.trim().toLowerCase();
      if (q.contains('1080')) return 0;
      if (q.contains('720')) return 1;
      if (q.contains('4k') || q.contains('2160')) return 3;
      return 2;
    }

    candidates.sort((a, b) {
      final byRank = rank(a.$2.quality).compareTo(rank(b.$2.quality));
      if (byRank != 0) return byRank;
      final byHealth = b.$2.healthScore.compareTo(a.$2.healthScore);
      if (byHealth != 0) return byHealth;
      return a.$1.compareTo(b.$1);
    });
    return SlowNetworkSuggestion(
      kbps: kbps,
      options: candidates.map((entry) => entry.$2).toList(growable: false),
      sourceIndexes: candidates
          .map((entry) => entry.$1)
          .toList(growable: false),
    );
  }

  /// Hides the current slow-network offer; the monitor keeps watching until
  /// the network recovers or the source changes.
  void dismissSlowNetworkSuggestion() {
    if (slowNetworkSuggestion == null) return;
    slowNetworkSuggestion = null;
    if (!_disposed) notifyListeners();
  }

  /// Switches to the best online (HLS) alternative from the active slow-network
  /// suggestion while preserving the playback position.
  Future<void> switchToSuggestedOnlineSource() async {
    if (_disposed) return;
    final suggestion = slowNetworkSuggestion;
    int? target;
    if (suggestion != null) {
      for (final index in suggestion.sourceIndexes) {
        if (index >= 0 && index < sources.length && index != activeIndex) {
          target = index;
          break;
        }
      }
    }
    slowNetworkSuggestion = null;
    _stopSpeedMonitor(clearSuggestion: false);
    if (!_disposed) notifyListeners();
    if (target == null) return;
    await switchSource(target);
  }

  void _startProgressTimer() {
    _progressTimer?.cancel();
    _progressTimer = Timer.periodic(const Duration(seconds: 5), (_) {
      unawaited(_saveProgress());
    });
  }

  Future<void> _saveProgress({bool force = false}) async {
    final req = request;
    final lib = library;
    if (req == null || lib == null || !req.saveHistory) return;
    if (!force &&
        DateTime.now().difference(_lastProgressSave) <
            const Duration(seconds: 3)) {
      return;
    }
    _lastProgressSave = DateTime.now();
    try {
      await lib.saveProgress(
        profileType: req.profileType,
        mediaId: req.card.id,
        title: req.card.title,
        mediaType: req.card.mediaType,
        posterUrl: req.card.posterUrl,
        category: req.card.category,
        imdbId: req.card.imdbId,
        episodeKey: req.episodeKey,
        sourceId: activeSource?.sourceId ?? '',
        audioTrack: _savedAudioPreference,
        subtitleTrack: _savedSubtitlePreference,
        positionMs: position.inMilliseconds,
        durationMs: duration.inMilliseconds,
      );
      if (force) {
        await lib.setSetting(
          req.profileType,
          'player',
          'volume',
          '${volume.round()}',
        );
        await lib.setSetting(
          req.profileType,
          'player',
          'rate',
          playbackRate.toStringAsFixed(2),
        );
      }
    } catch (_) {
      // Never crash playback because of local persistence issues.
    }
  }

  // --------------------------------------------------------------- RU localization

  Future<void> startLocalization({
    LocalizationMode? mode,
    bool auto = false,
  }) async {
    final req = request;
    if (req == null) return;
    // Vault media must never leave the isolated contour: localization asks the
    // Hub for subtitles/jobs and caches artifacts in the shared Drift DB.
    if (req.profileType == 'vault') {
      const message = 'RU-локализация недоступна для Vault';
      localizationPhase = LocalizationPhase.failed;
      localizationError = message;
      localizationMessage = message;
      notifyListeners();
      return;
    }
    final chosen = mode ?? hub.settings.mode;
    if (chosen == LocalizationMode.off) {
      localizationPhase = LocalizationPhase.idle;
      localizationMode = LocalizationMode.off;
      localizationMessage = 'RU-локализация выключена в настройках';
      localizationError = null;
      notifyListeners();
      return;
    }
    await _stopVoice();
    if (_disposed) return;
    final gen = ++_locGeneration;
    localizationMode = chosen;
    localizationPhase = LocalizationPhase.running;
    localizationProgress = 0;
    localizationStage = 'Подготовка';
    localizationMessage = '';
    localizationError = null;
    notifyListeners();

    if (!hub.settings.hasConnection) {
      _setLocalizationFailure('Hub не настроен — RU-локализация недоступна');
      return;
    }
    final settings = hub.settings;
    final card = req.card;
    final season = req.season > 0 ? req.season : 0;
    final episode = req.episode > 0 ? req.episode : 0;

    // 1) Cached artifacts from a previous job.
    final cacheKey = LibraryRepository.localizationKey(
      imdbId: card.localizationImdbId,
      title: card.title,
      mode: chosen.apiValue,
      voice: settings.voice,
      speed: settings.speed,
      season: season,
      episode: episode,
    );
    final wantVoice =
        chosen == LocalizationMode.voice || chosen == LocalizationMode.both;
    final skipCache = _skipLocalizationCacheOnce;
    _skipLocalizationCacheOnce = false;
    _activeLocalizationCacheKey = cacheKey;
    _localizationFromCache = false;
    if (library != null && !skipCache) {
      try {
        final cached = await library!.getLocalizationCache(cacheKey);
        if (gen != _locGeneration) return;
        if (cached != null &&
            (cached.subtitleUrl.isNotEmpty ||
                cached.audioUrl.isNotEmpty ||
                cached.voiceManifest.isNotEmpty)) {
          VoiceCueManifest? cachedManifest;
          if (wantVoice && cached.voiceManifest.trim().isNotEmpty) {
            try {
              final parsed = VoiceCueManifest.parse(cached.voiceManifest);
              if (parsed.cues.isNotEmpty) cachedManifest = parsed;
            } catch (_) {
              cachedManifest = null;
            }
          }
          localizationStage = 'Загрузка из кэша';
          _localizationFromCache = true;
          notifyListeners();
          final ok = await _attachLocalizationArtifacts(
            gen: gen,
            mode: chosen,
            cacheKey: cacheKey,
            subtitleUrl: cached.subtitleUrl,
            audioUrl: cached.audioUrl,
            cueManifest: cachedManifest,
            degraded: cached.degraded,
            degradedReason: cached.degradedReason,
          );
          if (gen != _locGeneration) return;
          if (ok) {
            await library!.touchLocalizationCache(cacheKey);
            if (gen != _locGeneration) return;
            _finishLocalizationAttach(
              mode: chosen,
              degraded: cached.degraded,
              degradedReason: cached.degradedReason,
            );
            return;
          }
          _localizationFromCache = false;
          await _invalidateLocalizationCache(cacheKey);
          if (gen != _locGeneration) return;
        }
      } catch (_) {
        // Cache read failure -> fresh job.
        _localizationFromCache = false;
      }
    }
    if (gen != _locGeneration) return;

    // 2) Capability check.
    LocalizationInfo? info = hub.info;
    if (info == null) {
      try {
        info = await localizationApi.fetchInfo(settings);
      } catch (_) {
        info = null;
      }
      if (gen != _locGeneration) return;
    }
    if (info != null && !info.enabled) {
      _setLocalizationFailure('RU-локализация отключена на Hub');
      return;
    }

    // 3) Create job (Hub searches subtitles itself by IMDb/title).
    localizationStage = 'Поиск субтитров';
    notifyListeners();
    LocalizationJob job;
    try {
      job = await localizationApi.createJob(
        settings,
        LocalizationJobRequest(
          imdbId: card.localizationImdbId,
          title: card.title,
          year: card.year > 0 ? card.year : null,
          season: season > 0 ? season : null,
          episode: episode > 0 ? episode : null,
          targetLanguage: info?.targetLanguage ?? 'ru',
          mode: chosen,
          voice: settings.voice,
          speed: settings.speed,
        ),
      );
    } on LocalizationApiException catch (e) {
      _setLocalizationFailure(e.message);
      return;
    } catch (e) {
      _setLocalizationFailure('Не удалось запустить RU-локализацию: $e');
      return;
    }
    if (gen != _locGeneration) return;

    // 4) Poll until finished.
    final startedAt = DateTime.now();
    var pollErrors = 0;
    while (true) {
      if (gen != _locGeneration) return;
      localizationProgress = job.progress.clamp(0, 100);
      localizationStage = job.stage.isNotEmpty ? job.stage : 'Обработка';
      notifyListeners();
      if (job.isFinished) break;
      await Future<void>.delayed(const Duration(milliseconds: 650));
      if (gen != _locGeneration) return;
      if (DateTime.now().difference(startedAt) > const Duration(minutes: 15)) {
        _setLocalizationFailure(
          'Локализация выполняется слишком долго — попробуйте позже',
        );
        return;
      }
      try {
        job = await localizationApi.getJob(settings, job.id);
        pollErrors = 0;
      } catch (_) {
        pollErrors++;
        if (pollErrors >= 20) {
          _setLocalizationFailure('Потеряна связь с Hub при ожидании задания');
          return;
        }
      }
    }
    if (gen != _locGeneration) return;
    if (job.isError) {
      _setLocalizationFailure(
        job.error.isNotEmpty ? job.error : 'Не удалось выполнить локализацию',
      );
      return;
    }
    final result = job.result;
    if (result == null) {
      _setLocalizationFailure('Hub не вернул результат локализации');
      return;
    }
    localizationStage = 'Подключение дорожек';
    notifyListeners();
    VoiceCueManifest? cueManifest;
    var cueManifestRaw = '';
    if (wantVoice && result.hasVoiceManifest) {
      try {
        cueManifestRaw = await localizationApi.fetchArtifactText(
          hub.settings,
          result.voiceManifestUrl,
          maxBytes: VoiceCueManifest.maxBytes,
        );
        if (gen != _locGeneration) return;
        final parsed = VoiceCueManifest.parse(cueManifestRaw);
        if (parsed.cues.isEmpty) {
          throw const FormatException('Манифест озвучки не содержит реплик');
        }
        cueManifest = parsed;
      } catch (_) {
        cueManifest = null;
        cueManifestRaw = '';
      }
      if (gen != _locGeneration) return;
    }
    final ok = await _attachLocalizationArtifacts(
      gen: gen,
      mode: chosen,
      cacheKey: cacheKey,
      subtitleUrl: result.hasSubtitle ? result.subtitleUrl : '',
      audioUrl: result.hasAudio ? result.audioUrl : '',
      cueManifest: cueManifest,
      degraded: result.degraded,
      degradedReason: result.degradedReason,
    );
    if (gen != _locGeneration) return;
    if (!ok) {
      final details = [
        if (result.degradedReason.isNotEmpty) result.degradedReason,
        ?localizationError,
      ].join('; ');
      _setLocalizationFailure(
        details.isEmpty ? 'Не удалось подключить субтитры/озвучку' : details,
      );
      return;
    }
    if (library != null &&
        (result.hasSubtitle || result.hasAudio || result.hasVoiceManifest)) {
      try {
        final usedCueManifest = cueManifest != null && ruVoiceAttached;
        // A fresh job invalidates clips from any previous job stored under
        // the same localization key.
        try {
          await _clipCache.clear(cacheKey);
        } catch (_) {}
        try {
          await library!.deleteLocalizationClips(cacheKey);
        } catch (_) {}
        await library!.saveLocalizationCache(
          cacheKey: cacheKey,
          imdbId: card.localizationImdbId,
          title: card.title,
          mode: chosen.apiValue,
          voice: settings.voice,
          speed: settings.speed,
          subtitleUrl: result.subtitleUrl,
          audioUrl: result.audioUrl,
          voiceManifestUrl: usedCueManifest ? result.voiceManifestUrl : '',
          voiceManifest: usedCueManifest ? cueManifestRaw : '',
          voiceFormat: usedCueManifest
              ? (result.voiceManifestFormat.isNotEmpty
                    ? result.voiceManifestFormat
                    : VoiceCueManifest.formatId)
              : '',
          voiceCues: usedCueManifest
              ? (result.voiceCues > 0
                    ? result.voiceCues
                    : cueManifest.cues.length)
              : 0,
          degraded: result.degraded,
          degradedReason: result.degradedReason,
        );
      } catch (_) {}
    }
    if (gen != _locGeneration) return;
    _finishLocalizationAttach(
      mode: chosen,
      degraded: result.degraded,
      degradedReason: result.degradedReason,
    );
  }

  /// Downloads/attaches artifacts. Returns false when nothing usable attached.
  Future<bool> _attachLocalizationArtifacts({
    required int gen,
    required LocalizationMode mode,
    required String cacheKey,
    required String subtitleUrl,
    required String audioUrl,
    VoiceCueManifest? cueManifest,
    required bool degraded,
    required String degradedReason,
  }) async {
    final wantSubtitles =
        mode == LocalizationMode.subtitles || mode == LocalizationMode.both;
    final wantVoice =
        mode == LocalizationMode.voice || mode == LocalizationMode.both;
    var subtitleOk = mode == LocalizationMode.voice;
    var voiceOk = !wantVoice;
    final failures = <String>[];

    if (wantSubtitles) {
      if (subtitleUrl.trim().isEmpty) {
        failures.add('субтитры не найдены');
      } else {
        try {
          final raw = await localizationApi.fetchArtifactText(
            hub.settings,
            subtitleUrl,
            maxBytes: 4 * 1024 * 1024,
          );
          if (gen != _locGeneration) return false;
          final vtt = ensureWebVtt(raw);
          _ruSubtitleData = vtt;
          _ruSubtitleTitle = degraded
              ? 'Субтитры (оригинал)'
              : 'Русские (перевод)';
          _externalSubtitleData['ru-localization'] = _SubtitleTrackPayload(
            data: vtt,
            title: _ruSubtitleTitle,
            language: 'ru',
          );
          ruSubtitleWanted = true;
          await _primary?.loadSubtitleData(
            vtt,
            id: 'ru-localization',
            title: _ruSubtitleTitle,
            language: 'ru',
            select: true,
          );
          ruSubtitleAttached = true;
          _savedSubtitlePreference = 'ru-localization';
          _pendingSubtitleSelect = 'ru-localization';
          selectedSubtitleTrackId = 'ru-localization';
          subtitleOk = true;
        } on LocalizationApiException catch (e) {
          failures.add('субтитры: ${e.message}');
          ruSubtitleAttached = false;
        } catch (e) {
          failures.add('субтитры: $e');
          ruSubtitleAttached = false;
        }
      }
    }
    if (gen != _locGeneration) return false;

    if (wantVoice) {
      if (cueManifest != null && cueManifest.cues.isNotEmpty) {
        try {
          await _attachCueVoice(
            gen: gen,
            cacheKey: cacheKey,
            manifest: cueManifest,
          );
          if (gen != _locGeneration) return false;
          voiceOk = ruVoiceAttached;
          if (!voiceOk) {
            failures.add('озвучка: не удалось подключить озвучку по репликам');
          }
        } catch (e) {
          failures.add('озвучка: $e');
          ruVoiceAttached = false;
        }
      } else if (audioUrl.trim().isEmpty) {
        failures.add('голосовая дорожка не сгенерирована');
      } else {
        try {
          await _stopCueVoiceInternal();
          final resolved = await _ensureResolver().resolve(
            hub.settings,
            audioUrl,
          );
          if (gen != _locGeneration) return false;
          final voice = _ensureVoice();
          _lastVoiceError = '';
          await voice.open(
            resolved.url,
            headers: resolved.headers,
            title: 'RU озвучка',
          );
          if (gen != _locGeneration) return false;
          ruVoiceAttached = true;
          await voice.setVolume(_effectiveVoiceVolume());
          await voice.setRate(playbackRate);
          await _primary?.setVolume(_effectivePrimaryVolume());
          _syncVoicePlayback();
          voiceOk = true;
        } catch (e) {
          failures.add('озвучка: $e');
          ruVoiceAttached = false;
        }
      }
    }
    if (gen != _locGeneration) return false;

    if (failures.isNotEmpty) {
      localizationError = failures.join('; ');
    }
    if (!subtitleOk && !voiceOk) return false;
    // Mode "both": subtitles attached but voice failed -> degraded.
    if (mode == LocalizationMode.both && subtitleOk && !voiceOk) {
      localizationMessage =
          'Озвучка недоступна${failures.isEmpty ? '' : ' (${failures.join('; ')})'} — показаны субтитры';
      localizationError = null;
      await _saveProgress(force: true);
      notifyListeners();
      return true;
    }
    if (mode == LocalizationMode.voice && !voiceOk) return false;
    if (mode == LocalizationMode.subtitles && !subtitleOk) return false;
    if (degraded && degradedReason.isNotEmpty) {
      localizationMessage = degradedReason;
    }
    await _saveProgress(force: true);
    notifyListeners();
    return true;
  }

  void _finishLocalizationAttach({
    required LocalizationMode mode,
    required bool degraded,
    required String degradedReason,
  }) {
    final voiceFailedInBoth = mode == LocalizationMode.both && !ruVoiceAttached;
    if (voiceFailedInBoth || (degraded && mode != LocalizationMode.voice)) {
      localizationPhase = LocalizationPhase.degraded;
      localizationProgress = 100;
      localizationStage = 'Готово с ограничениями';
      if (localizationMessage.isEmpty &&
          ruSubtitleAttached &&
          !ruVoiceAttached) {
        localizationMessage = 'Озвучка недоступна — показаны субтитры';
      }
      if (localizationMessage.isEmpty && degradedReason.isNotEmpty) {
        localizationMessage = degradedReason;
      }
    } else {
      localizationPhase = LocalizationPhase.ready;
      localizationProgress = 100;
      localizationStage = 'Готово';
      if (localizationMessage.isEmpty) {
        localizationMessage = switch (mode) {
          LocalizationMode.subtitles =>
            ruSubtitleAttached ? 'Русские субтитры подключены' : '',
          LocalizationMode.voice =>
            ruVoiceAttached ? 'Русская озвучка подключена' : '',
          LocalizationMode.both =>
            'Подключены субтитры и озвучка (оригинал приглушён)',
          LocalizationMode.off => '',
        };
      }
    }
    localizationError = null;
    notifyListeners();
  }

  void _setLocalizationFailure(String message) {
    localizationPhase = LocalizationPhase.failed;
    localizationProgress = 0;
    localizationStage = 'Ошибка';
    localizationError = message;
    localizationMessage = message;
    notifyListeners();
  }

  void cancelLocalization() {
    _locGeneration++;
    if (localizationPhase == LocalizationPhase.running) {
      localizationPhase = LocalizationPhase.idle;
      localizationStage = 'Отменено';
      localizationProgress = 0;
      notifyListeners();
    }
  }

  /// Turns off the synthetic voice-over and restores the original audio level.
  Future<void> disableVoiceOver() async {
    await _stopVoice();
    await _primary?.setVolume(_effectivePrimaryVolume());
    notifyListeners();
  }

  Future<void> _attachCueVoice({
    required int gen,
    required String cacheKey,
    required VoiceCueManifest manifest,
  }) async {
    if (gen != _locGeneration) return;
    await _stopCueVoiceInternal();
    if (gen != _locGeneration) return;
    final voice = _ensureVoice();
    final loader = VoiceClipLoader(
      cacheKey: cacheKey,
      jobId: manifest.jobId,
      api: localizationApi,
      settingsProvider: () => hub.settings,
      clipCache: _clipCache,
    );
    final callGen = ++_cueVoiceGen;
    late final VoiceCueScheduler scheduler;
    scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: loader,
      manifest: manifest,
      tickInterval: cueTickInterval,
      onFatalError: (message) {
        if (_disposed ||
            callGen != _cueVoiceGen ||
            _cueScheduler != scheduler) {
          return;
        }
        unawaited(_handleCueVoiceFatal(message));
      },
      onClipError: (cue, error) {
        if (_disposed || callGen != _cueVoiceGen) return;
      },
    );
    _cueLoader = loader;
    _cueScheduler = scheduler;
    _lastVoiceError = '';
    _lastCueVoiceError = '';
    ruVoiceAttached = true;
    try {
      await voice.setVolume(_effectiveVoiceVolume());
      await voice.setRate(playbackRate);
      await _primary?.setVolume(_effectivePrimaryVolume());
      if (gen != _locGeneration || callGen != _cueVoiceGen) {
        if (callGen == _cueVoiceGen) {
          await _stopCueVoiceInternal();
          ruVoiceAttached = false;
        }
        return;
      }
      _startCueTicker();
      unawaited(_syncCueScheduler());
    } catch (_) {
      if (callGen == _cueVoiceGen) {
        await _stopCueVoiceInternal();
        ruVoiceAttached = false;
        try {
          await _primary?.setVolume(_effectivePrimaryVolume());
        } catch (_) {}
      }
      rethrow;
    }
  }

  void _startCueTicker() {
    _cueTimer?.cancel();
    _cueTimer = Timer.periodic(cueTickInterval, (_) {
      if (_disposed || _cueScheduler == null) {
        _cueTimer?.cancel();
        _cueTimer = null;
        return;
      }
      unawaited(_syncCueScheduler());
    });
  }

  Future<void> _syncCueScheduler() async {
    final scheduler = _cueScheduler;
    final primary = _primary;
    if (_disposed || scheduler == null || primary == null) return;
    final snap = primary.snapshot;
    try {
      await scheduler.sync(
        position: snap.position,
        playing: snap.playing,
        buffering: snap.buffering,
        completed: snap.completed,
      );
    } catch (_) {
      // Scheduler errors are reported through callbacks; never crash playback.
    }
  }

  Future<void> _handleCueVoiceFatal(String message) async {
    if (_disposed) return;
    final gen = _locGeneration;
    final mode = localizationMode;
    final cacheKey = _activeLocalizationCacheKey;
    final fromCache = _localizationFromCache;
    await _stopCueVoiceInternal();
    if (_disposed || gen != _locGeneration) return;
    ruVoiceAttached = false;
    if (cacheKey != null && cacheKey.isNotEmpty) {
      await _invalidateLocalizationCache(cacheKey);
      if (_disposed || gen != _locGeneration) return;
    }
    if (fromCache &&
        !_localizationCacheRetryUsed &&
        mode != LocalizationMode.off) {
      _localizationCacheRetryUsed = true;
      _skipLocalizationCacheOnce = true;
      _localizationFromCache = false;
      unawaited(startLocalization(mode: mode));
      return;
    }
    try {
      await _primary?.setVolume(_effectivePrimaryVolume());
    } catch (_) {}
    if (mode == LocalizationMode.both && ruSubtitleAttached) {
      localizationPhase = LocalizationPhase.degraded;
      localizationProgress = 100;
      localizationStage = 'Готово с ограничениями';
      localizationError = null;
      localizationMessage = 'Озвучка недоступна — показаны субтитры';
      await _saveProgress(force: true);
      notifyListeners();
      return;
    }
    final detail = message.trim();
    _setLocalizationFailure(
      detail.isEmpty ? 'Озвучка недоступна' : 'Озвучка недоступна: $detail',
    );
  }

  Future<void> _invalidateLocalizationCache(String cacheKey) async {
    try {
      await _clipCache.clear(cacheKey);
    } catch (_) {}
    if (library != null) {
      try {
        await library!.deleteLocalizationCache(cacheKey);
      } catch (_) {}
    }
    if (_activeLocalizationCacheKey == cacheKey) {
      _activeLocalizationCacheKey = null;
    }
  }

  Future<void> _stopCueVoiceInternal() async {
    _cueVoiceGen++;
    _lastCueVoiceError = '';
    _cueTimer?.cancel();
    _cueTimer = null;
    final scheduler = _cueScheduler;
    final loader = _cueLoader;
    _cueScheduler = null;
    _cueLoader = null;
    if (scheduler != null) {
      try {
        await scheduler.dispose();
      } catch (_) {}
    }
    if (loader != null) {
      try {
        await loader.dispose();
      } catch (_) {}
    }
  }

  Future<void> _stopVoice() async {
    ruVoiceAttached = false;
    await _stopCueVoiceInternal();
    final voice = _voice;
    if (voice != null) {
      try {
        await voice.pause();
      } catch (_) {}
    }
    try {
      await _primary?.setVolume(_effectivePrimaryVolume());
    } catch (_) {}
  }

  // ---------------------------------------------------- reliability & smart

  bool _hasPlaybackStarted(PlaybackSnapshot? snap) {
    if (snap == null) return false;
    // `playing`/`duration` can be reported immediately after open() even while
    // the stream is stuck buffering (media_kit sets playing=true optimistically),
    // so only real playback progress proves that the stream started.
    return snap.position > Duration.zero;
  }

  void _cancelStartupWatchdog() {
    _startupWatchdogGen++;
    _startupWatchdog?.cancel();
    _startupWatchdog = null;
  }

  void _armStartupWatchdog(int seq, int gen, int index) {
    _cancelStartupWatchdog();
    if (_disposed || startupTimeout <= Duration.zero) return;
    if (_hasPlaybackStarted(_primary?.snapshot)) return;
    final token = _startupWatchdogGen;
    _startupWatchdog = Timer(startupTimeout, () {
      _startupWatchdog = null;
      if (_disposed || token != _startupWatchdogGen) return;
      if (seq != _sourceSeq || gen != _openGeneration) return;
      if (_hasPlaybackStarted(_primary?.snapshot)) return;
      final seconds = _formatTimeoutSeconds(startupTimeout);
      unawaited(
        _failSource(index, 'поток не начал воспроизводиться за $seconds'),
      );
    });
  }

  static String _formatTimeoutSeconds(Duration value) {
    if (value.inMilliseconds % 1000 == 0) {
      return '${value.inSeconds} с';
    }
    final seconds = (value.inMilliseconds / 1000)
        .toStringAsFixed(2)
        .replaceFirst(RegExp(r'0+$'), '')
        .replaceFirst(RegExp(r'\.$'), '');
    return '$seconds с';
  }

  bool _isEpisodeRequest(PlaybackRequest req) =>
      req.episode > 0 && _episodeMediaTypes.contains(req.card.mediaType);

  void _resetStillWatchingForOpen(
    PlaybackRequest next, {
    required bool continuingEpisode,
  }) {
    _watchTimer?.cancel();
    _watchTimer = null;
    _lastWatchTick = null;
    stillWatchingPromptVisible = false;
    stillWatchingPendingNextEpisode = false;
    stillWatchingReason = '';
    final isEpisode = _isEpisodeRequest(next);
    if (continuingEpisode) {
      if (isEpisode) sessionEpisodes += 1;
    } else {
      sessionWatchTime = Duration.zero;
      sessionEpisodes = isEpisode ? 1 : 0;
    }
    unawaited(_syncAfrRate(0));
  }

  int get _stillWatchingMinutes {
    final value = playbackPreferences.stillWatchingMinutes;
    return value > 0 ? value : 120;
  }

  int get _stillWatchingEpisodes {
    final value = playbackPreferences.stillWatchingEpisodes;
    return value > 0 ? value : 2;
  }

  bool get stillWatchingTimeExceeded =>
      sessionWatchTime >= Duration(minutes: _stillWatchingMinutes);

  bool get stillWatchingEpisodesExceeded =>
      sessionEpisodes >= _stillWatchingEpisodes;

  bool get shouldPromptStillWatching =>
      playbackPreferences.stillWatchingEnabled &&
      (stillWatchingTimeExceeded || stillWatchingEpisodesExceeded);

  String get stillWatchingSummary {
    if (stillWatchingReason == 'episodes') {
      return 'Просмотрено серий подряд: $sessionEpisodes.';
    }
    final minutes = sessionWatchTime.inMinutes;
    if (minutes <= 0) return 'Просмотр длится уже долго.';
    return 'Вы смотрите уже $minutes мин.';
  }

  bool get _shouldAccumulateWatchTime =>
      !_disposed &&
      playing &&
      !buffering &&
      !completed &&
      !preparing &&
      !opening &&
      fatalError == null &&
      !stillWatchingPromptVisible;

  /// A single tick larger than this means the app was suspended/backgrounded
  /// (timers paused) rather than actually watched; such gaps are not counted.
  static const Duration maxWatchTickDelta = Duration(minutes: 10);

  void _stopWatchTicker({bool flush = false}) {
    if (flush) _flushWatchTick();
    _watchTimer?.cancel();
    _watchTimer = null;
    _lastWatchTick = null;
  }

  void _flushWatchTick() {
    final last = _lastWatchTick;
    if (last == null) return;
    final now = _clock();
    _lastWatchTick = now;
    final delta = now.difference(last);
    if (delta > Duration.zero && delta <= maxWatchTickDelta) {
      sessionWatchTime += delta;
    }
  }

  void _updateWatchTicker() {
    if (_disposed) return;
    if (_shouldAccumulateWatchTime) {
      if (_watchTimer != null) return;
      _lastWatchTick = _clock();
      _watchTimer = Timer.periodic(watchTickInterval, (_) => _onWatchTick());
    } else {
      _stopWatchTicker(flush: true);
    }
  }

  void _onWatchTick() {
    if (_disposed) return;
    _flushWatchTick();
    _checkStillWatchingOnTick();
  }

  void _checkStillWatchingOnTick() {
    if (_disposed) return;
    if (!playbackPreferences.stillWatchingEnabled) return;
    if (stillWatchingPromptVisible) return;
    if (canAutoNext) return;
    if (!stillWatchingTimeExceeded) return;
    unawaited(
      _triggerStillWatching(pendingNextEpisode: false, reason: 'minutes'),
    );
  }

  Future<void> _triggerStillWatching({
    required bool pendingNextEpisode,
    required String reason,
  }) async {
    if (_disposed || stillWatchingPromptVisible) return;
    stillWatchingPromptVisible = true;
    stillWatchingPendingNextEpisode = pendingNextEpisode;
    stillWatchingReason = reason;
    _autoNextTimer?.cancel();
    _autoNextTimer = null;
    autoNextCountdown = -1;
    _autoNextPrompted = true;
    _stopWatchTicker(flush: true);
    notifyListeners();
    await pause();
  }

  /// Keeps watching after the "Вы всё ещё смотрите?" guard: resets session
  /// counters and resumes playback or starts the pending next episode.
  Future<void> continueStillWatching() async {
    if (_disposed || !stillWatchingPromptVisible) return;
    final pendingNext = stillWatchingPendingNextEpisode;
    stillWatchingPromptVisible = false;
    stillWatchingPendingNextEpisode = false;
    stillWatchingReason = '';
    sessionWatchTime = Duration.zero;
    sessionEpisodes = 0;
    _stopWatchTicker();
    notifyListeners();
    if (pendingNext) {
      await _playNextEpisodeInternal();
    } else {
      await play();
    }
  }

  /// Stops playback after the "Вы всё ещё смотрите?" guard.
  Future<void> stopStillWatching() async {
    if (_disposed || !stillWatchingPromptVisible) return;
    stillWatchingPromptVisible = false;
    stillWatchingPendingNextEpisode = false;
    stillWatchingReason = '';
    sessionWatchTime = Duration.zero;
    sessionEpisodes = 0;
    _stopWatchTicker();
    _autoNextTimer?.cancel();
    _autoNextTimer = null;
    _autoNextPrompted = true;
    autoNextCountdown = -1;
    await pause();
    notice = 'Просмотр остановлен';
    if (!_disposed) notifyListeners();
  }

  // ------------------------------------------------------ AFR & passthrough

  Future<void> setAfrEnabled(bool enabled) async {
    playbackPreferences = playbackPreferences.copyWith(afrEnabled: enabled);
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    await _syncAfrRate(videoFps);
    if (!_disposed) notifyListeners();
  }

  Future<void> setAudioPassthrough(bool enabled) async {
    playbackPreferences = playbackPreferences.copyWith(
      audioPassthrough: enabled,
    );
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setAudioPassthrough(enabled);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Updates subtitle font size and/or background opacity, clamps values to
  /// the supported ranges, persists them and pushes to the active backend.
  Future<void> setSubtitleStyle({
    double? fontSize,
    double? backgroundOpacity,
  }) async {
    final nextFontSize = PlaybackPreferences.clampSubtitleFontSize(
      fontSize ?? playbackPreferences.subtitleFontSize,
    );
    final nextOpacity = PlaybackPreferences.clampSubtitleBackgroundOpacity(
      backgroundOpacity ?? playbackPreferences.subtitleBackgroundOpacity,
    );
    playbackPreferences = playbackPreferences.copyWith(
      subtitleFontSize: nextFontSize,
      subtitleBackgroundOpacity: nextOpacity,
    );
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setSubtitleStyle(
        fontSize: nextFontSize,
        backgroundOpacity: nextOpacity,
      );
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Updates the video frame fit mode, persists it and pushes it to the
  /// active backend.
  Future<void> setVideoFit(VideoFitMode fit) async {
    playbackPreferences = playbackPreferences.copyWith(videoFit: fit);
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setVideoFit(fit);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Updates the video decoder mode (auto/hardware/software), persists it and
  /// pushes it to the active backend.
  Future<void> setDecoderMode(VideoDecoderMode mode) async {
    playbackPreferences = playbackPreferences.copyWith(decoderMode: mode);
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setVideoDecoderMode(mode);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  // Адаптировано из plezy/lib/widgets/video_controls/widgets/sync_offset_control.dart (docs/11_OPEN_SOURCE_DONORS.md §10)
  /// Updates the audio delay (clamped to ±5000 ms), persists it and pushes it
  /// to the active backend immediately.
  Future<void> setAudioDelay(int milliseconds) async {
    final next = PlaybackPreferences.clampAudioDelayMs(milliseconds);
    audioDelayMs = next;
    playbackPreferences = playbackPreferences.copyWith(audioDelayMs: next);
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setAudioDelay(next);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Updates the subtitle delay (clamped to ±5000 ms), persists it and pushes
  /// it to the active backend immediately.
  Future<void> setSubtitleDelay(int milliseconds) async {
    final next = PlaybackPreferences.clampSubtitleDelayMs(milliseconds);
    subtitleDelayMs = next;
    playbackPreferences = playbackPreferences.copyWith(subtitleDelayMs: next);
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setSubtitleDelay(next);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  /// Resets both audio and subtitle delays to zero.
  Future<void> resetDelays() async {
    audioDelayMs = 0;
    subtitleDelayMs = 0;
    playbackPreferences = playbackPreferences.copyWith(
      audioDelayMs: 0,
      subtitleDelayMs: 0,
    );
    try {
      await _playbackPreferences.save(playbackPreferences);
    } catch (_) {}
    try {
      await _primary?.setAudioDelay(0);
      await _primary?.setSubtitleDelay(0);
    } catch (_) {}
    if (!_disposed) notifyListeners();
  }

  Future<void> _syncAfrRate(double fps) async {
    final desired = playbackPreferences.afrEnabled
        ? nearestStandardRefreshRate(fps)
        : null;
    if (desired == _desiredAfrRate) return;
    _desiredAfrRate = desired;
    final gen = ++_afrGeneration;
    if (desired == null) {
      _appliedAfrRate = null;
      try {
        await _displayMode.clearPreferredDisplayMode();
      } catch (_) {}
      return;
    }
    var applied = false;
    try {
      applied = await _displayMode.setPreferredDisplayMode(desired);
    } catch (_) {
      applied = false;
    }
    if (_disposed || gen != _afrGeneration) return;
    if (applied) {
      _appliedAfrRate = desired;
    }
  }

  // --------------------------------------------------------------- skip markers

  String _skipMarkersStorageKey(PlaybackRequest req) =>
      '${req.profileType}|${req.card.id}|${req.episodeKey}';

  Future<LocalSkipMarkers> _loadLocalSkipMarkers(PlaybackRequest req) async {
    final key = _skipMarkersStorageKey(req);
    if (library == null) {
      return _memorySkipMarkers[key] ?? const LocalSkipMarkers();
    }
    try {
      final raw = await library!.getSetting(
        req.profileType,
        _skipMarkersScope,
        key,
      );
      if (raw == null || raw.trim().isEmpty) {
        return _memorySkipMarkers[key] ?? const LocalSkipMarkers();
      }
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        final parsed = LocalSkipMarkers.fromJson(decoded);
        _memorySkipMarkers[key] = parsed;
        return parsed;
      }
    } catch (_) {
      // Corrupt settings row -> fall back to in-memory markers.
    }
    return _memorySkipMarkers[key] ?? const LocalSkipMarkers();
  }

  Future<bool> _persistLocalSkipMarkers(
    PlaybackRequest req,
    LocalSkipMarkers next,
  ) async {
    final key = _skipMarkersStorageKey(req);
    if (next.isEmpty) {
      _memorySkipMarkers.remove(key);
    } else {
      _memorySkipMarkers[key] = next;
    }
    if (library == null) return true;
    try {
      await library!.setSetting(
        req.profileType,
        _skipMarkersScope,
        key,
        next.isEmpty ? '' : jsonEncode(next.toJson()),
      );
      return true;
    } catch (_) {
      notice = 'Не удалось сохранить метки пропуска';
      if (!_disposed) notifyListeners();
      return false;
    }
  }

  /// Saves the current playback position as the intro start marker.
  Future<bool> saveIntroStartHere() async {
    final req = request;
    if (req == null) return false;
    var end = localSkipMarkers.introEnd;
    if (end != null && end <= position) end = null;
    final next = LocalSkipMarkers(
      introStart: position,
      introEnd: end,
      creditsStart: localSkipMarkers.creditsStart,
    );
    localSkipMarkers = next;
    _rebuildMarkers();
    notifyListeners();
    return _persistLocalSkipMarkers(req, next);
  }

  /// Saves the current playback position as the intro end marker.
  Future<bool> saveIntroEndHere() async {
    final req = request;
    if (req == null) return false;
    final start = localSkipMarkers.introStart;
    if (start == null) {
      notice = 'Сначала отметьте начало интро';
      notifyListeners();
      return false;
    }
    if (position <= start) {
      notice =
          'Конец интро должен быть позже начала '
          '(${formatPlaybackTime(start)})';
      notifyListeners();
      return false;
    }
    final next = LocalSkipMarkers(
      introStart: start,
      introEnd: position,
      creditsStart: localSkipMarkers.creditsStart,
    );
    localSkipMarkers = next;
    _rebuildMarkers();
    notifyListeners();
    return _persistLocalSkipMarkers(req, next);
  }

  /// Saves the current playback position as the credits start marker.
  Future<bool> saveCreditsStartHere() async {
    final req = request;
    if (req == null) return false;
    final next = LocalSkipMarkers(
      introStart: localSkipMarkers.introStart,
      introEnd: localSkipMarkers.introEnd,
      creditsStart: position,
    );
    localSkipMarkers = next;
    _rebuildMarkers();
    notifyListeners();
    return _persistLocalSkipMarkers(req, next);
  }

  /// Removes locally saved intro/credits markers for the current episode.
  Future<bool> clearLocalSkipMarkers() async {
    final req = request;
    if (req == null) return false;
    localSkipMarkers = const LocalSkipMarkers();
    _rebuildMarkers();
    notifyListeners();
    return _persistLocalSkipMarkers(req, const LocalSkipMarkers());
  }

  Future<void> _loadSkipMarkers(int gen) async {
    final req = request;
    if (req == null || !hub.settings.hasConnection) return;
    final card = req.card;
    final imdb = card.localizationImdbId;
    final tmdb = card.tmdbId ?? 0;
    final malId = _shikimoriIdFromCard(card);
    final youtubeId = _youtubeIdForMarkers(card, activeSource);
    if (imdb.isEmpty && tmdb <= 0 && malId <= 0 && youtubeId.isEmpty) return;
    final knownDurationSeconds = duration.inSeconds;
    final episodeLength = knownDurationSeconds > 60 ? knownDurationSeconds : 0;
    try {
      final result = await api.introMarkers(
        hub.settings,
        imdbId: imdb,
        tmdbId: tmdb,
        malId: malId,
        season: req.season,
        episode: req.episode,
        episodeLength: episodeLength,
        youtubeId: youtubeId,
        categories: playbackPreferences.sponsorBlockCategories,
      );
      if (gen != _openGeneration || _disposed) return;
      _providerMarkers = result;
      _rebuildMarkers();
      _maybeAutoSkipIntro();
      notifyListeners();
    } catch (_) {
      // Marker provider is optional; playback continues without skip buttons.
    }
  }

  static final RegExp _youtubeVideoIdPattern = RegExp(r'^[A-Za-z0-9_-]{11}$');

  /// Extracts an 11-character YouTube video id when the active source (or a
  /// YouTube card) identifies one; returns `''` otherwise.
  static String _youtubeIdForMarkers(MediaCard card, PlayableSource? source) {
    String? matchCandidate(String raw) {
      var candidate = raw.trim();
      if (candidate.isEmpty) return null;
      final lower = candidate.toLowerCase();
      if (lower.startsWith('youtube:')) {
        candidate = candidate.substring('youtube:'.length);
      }
      candidate = candidate.split(RegExp(r'[:/?#&]')).first.trim();
      return _youtubeVideoIdPattern.hasMatch(candidate) ? candidate : null;
    }

    String? fromUrl(String raw) {
      final value = raw.trim();
      if (value.isEmpty) return null;
      final lower = value.toLowerCase();
      if (!lower.contains('youtube.com') && !lower.contains('youtu.be')) {
        return null;
      }
      final uri = Uri.tryParse(value);
      if (uri == null) return null;
      final queryId = (uri.queryParameters['v'] ?? '').trim();
      if (_youtubeVideoIdPattern.hasMatch(queryId)) return queryId;
      for (final segment in uri.pathSegments.reversed) {
        if (_youtubeVideoIdPattern.hasMatch(segment)) return segment;
      }
      return null;
    }

    if (source != null) {
      final provider = source.providerName.toLowerCase();
      final sourceId = source.sourceId;
      final lowerSourceId = sourceId.toLowerCase();
      if (provider.contains('youtube') || lowerSourceId.contains('youtube')) {
        final direct = matchCandidate(sourceId);
        if (direct != null) return direct;
        final fromQuery = fromUrl(source.playUrl);
        if (fromQuery != null) return fromQuery;
      }
    }
    for (final raw in <String>[card.id, card.sourceUrl]) {
      final lower = raw.trim().toLowerCase();
      if (lower.startsWith('youtube:')) {
        final direct = matchCandidate(raw);
        if (direct != null) return direct;
      }
      final fromQuery = fromUrl(raw);
      if (fromQuery != null) return fromQuery;
    }
    return '';
  }

  static final RegExp _introChapterPattern = RegExp(
    r'intro|opening|opening credits|заставк|опенинг',
    caseSensitive: false,
  );
  static final RegExp _creditsChapterPattern = RegExp(
    r'credits|outro|ending|титр|концовк|финальн',
    caseSensitive: false,
  );

  bool _chaptersChanged(List<PlaybackChapter> next) {
    if (next.length != _backendChapters.length) return true;
    for (var i = 0; i < next.length; i++) {
      if (next[i].start != _backendChapters[i].start ||
          next[i].title != _backendChapters[i].title) {
        return true;
      }
    }
    return false;
  }

  void _rebuildMarkers() {
    final intro = <SkipSegment>[];
    final credits = <SkipSegment>[];
    final localIntroStart = localSkipMarkers.introStart;
    final localIntroEnd = localSkipMarkers.introEnd;
    final localCreditsStart = localSkipMarkers.creditsStart;
    if (localIntroStart != null) {
      intro.add(SkipSegment(start: localIntroStart, end: localIntroEnd));
    }
    for (final segment in _providerMarkers.intro) {
      if (localIntroStart != null &&
          _segmentsOverlap(
            segment.start,
            segment.end,
            localIntroStart,
            localIntroEnd,
          )) {
        continue;
      }
      if (intro.any((existing) => existing.start == segment.start)) continue;
      intro.add(segment);
    }
    if (localCreditsStart != null) {
      credits.add(SkipSegment(start: localCreditsStart));
    }
    for (final segment in _providerMarkers.credits) {
      if (localCreditsStart != null &&
          _segmentsOverlap(
            segment.start,
            segment.end,
            localCreditsStart,
            null,
          )) {
        continue;
      }
      if (credits.any((existing) => existing.start == segment.start)) continue;
      credits.add(segment);
    }
    if (intro.isEmpty && _backendChapters.isNotEmpty) {
      for (var i = 0; i < _backendChapters.length; i++) {
        final chapter = _backendChapters[i];
        if (!_introChapterPattern.hasMatch(chapter.title)) continue;
        final nextStart = i + 1 < _backendChapters.length
            ? _backendChapters[i + 1].start
            : chapter.start + const Duration(seconds: 90);
        final end = nextStart > chapter.start
            ? nextStart
            : chapter.start + const Duration(seconds: 90);
        intro.add(SkipSegment(start: chapter.start, end: end));
        break;
      }
    }
    if (credits.isEmpty && _backendChapters.isNotEmpty) {
      for (var i = _backendChapters.length - 1; i >= 0; i--) {
        final chapter = _backendChapters[i];
        if (!_creditsChapterPattern.hasMatch(chapter.title)) continue;
        credits.add(SkipSegment(start: chapter.start));
        break;
      }
    }
    final segments = <SkipSegment>[];
    final allowedCategories = playbackPreferences.sponsorBlockCategories;
    if (allowedCategories.isNotEmpty) {
      final allowed = allowedCategories.toSet();
      final seen = <String>{};
      for (final segment in _providerMarkers.segments) {
        final category = segment.category.trim().toLowerCase();
        if (category.isEmpty || !allowed.contains(category)) continue;
        if (segment.end != null && segment.end! <= segment.start) continue;
        final key =
            '$category:${segment.start.inMilliseconds}:'
            '${segment.end?.inMilliseconds ?? 0}';
        if (!seen.add(key)) continue;
        segments.add(
          SkipSegment(
            start: segment.start,
            end: segment.end,
            category: category,
          ),
        );
      }
    }
    markers = SkipMarkers(
      type: _providerMarkers.type,
      intro: intro,
      credits: credits,
      segments: segments,
    );
  }

  static bool _segmentsOverlap(
    Duration aStart,
    Duration? aEnd,
    Duration bStart,
    Duration? bEnd,
  ) {
    final aStartMs = aStart.inMilliseconds;
    final bStartMs = bStart.inMilliseconds;
    final aEndMs = aEnd?.inMilliseconds;
    final bEndMs = bEnd?.inMilliseconds;
    if (aEndMs != null && aEndMs <= bStartMs) return false;
    if (bEndMs != null && bEndMs <= aStartMs) return false;
    return true;
  }

  SkipSegment? get activeIntro {
    for (final segment in markers.intro) {
      if (segment.contains(position)) return segment;
    }
    return null;
  }

  SkipSegment? get activeCredits {
    for (final segment in markers.credits) {
      if (segment.contains(position)) return segment;
    }
    return null;
  }

  String _categorySegmentKey(SkipSegment segment) =>
      '${segment.category}:${segment.start.inMilliseconds}:'
      '${segment.end?.inMilliseconds ?? 0}';

  SkipSegment? _activeAutoSkipCategorySegment() {
    if (markers.segments.isEmpty) return null;
    final allowed = playbackPreferences.sponsorBlockCategories;
    SkipSegment? match;
    for (final segment in markers.segments) {
      if (!allowed.contains(segment.category)) continue;
      if (!segment.contains(position)) continue;
      if (match == null ||
          segment.start < match.start ||
          (segment.start == match.start &&
              (segment.end ?? const Duration(days: 1)) <
                  (match.end ?? const Duration(days: 1)))) {
        match = segment;
      }
    }
    return match;
  }

  Future<void> _performCategorySegmentSkip(SkipSegment segment) async {
    final target = segment.end ?? position + const Duration(seconds: 60);
    if (target <= position) return;
    await seek(target);
  }

  void _maybeAutoSkipIntro() {
    if (_disposed || !playbackPreferences.autoSkipIntro) return;
    final intro = activeIntro;
    if (intro != null) {
      final key =
          '${intro.start.inMilliseconds}:${intro.end?.inMilliseconds ?? 0}';
      if (_autoSkippedIntroKey != key) {
        _autoSkippedIntroKey = key;
        // Mark overlapping intro-category segments so the category skip below
        // does not seek twice for the same intro.
        for (final segment in markers.segments) {
          if (segment.category == 'intro' && segment.contains(position)) {
            _autoSkippedSegmentKeys.add(_categorySegmentKey(segment));
          }
        }
        unawaited(skipIntro());
        return;
      }
    }
    final segment = _activeAutoSkipCategorySegment();
    if (segment == null) return;
    if (!_autoSkippedSegmentKeys.add(_categorySegmentKey(segment))) return;
    lastSkippedCategoryLabel = sponsorBlockCategoryLabel(segment.category);
    skippedCategoryRevision++;
    unawaited(_performCategorySegmentSkip(segment));
  }

  /// Sets (or clears with `null`) the sleep timer. On expiry playback pauses
  /// and a notice is shown; the timer is independent of the screen lifecycle.
  void setSleepTimer(Duration? duration) {
    _sleepTimerExpiry?.cancel();
    _sleepTimerTicker?.cancel();
    _sleepTimerExpiry = null;
    _sleepTimerTicker = null;
    if (duration == null || duration <= Duration.zero) {
      sleepTimerRemaining = null;
      if (!_disposed) notifyListeners();
      return;
    }
    sleepTimerRemaining = duration;
    _sleepTimerExpiry = Timer(duration, () {
      if (_disposed) return;
      _sleepTimerExpiry = null;
      _sleepTimerTicker?.cancel();
      _sleepTimerTicker = null;
      sleepTimerRemaining = Duration.zero;
      notice = 'Таймер сна: воспроизведение приостановлено';
      notifyListeners();
      unawaited(pause());
    });
    _sleepTimerTicker = Timer.periodic(const Duration(seconds: 1), (_) {
      if (_disposed) return;
      final current = sleepTimerRemaining;
      if (current == null) return;
      if (current > const Duration(seconds: 1)) {
        sleepTimerRemaining = current - const Duration(seconds: 1);
      } else {
        sleepTimerRemaining = Duration.zero;
      }
      notifyListeners();
    });
    if (!_disposed) notifyListeners();
  }

  /// Sleep timer "до конца серии": uses the remaining duration when known.
  void setSleepTimerUntilEnd() {
    final left = duration - position;
    if (left <= Duration.zero) {
      notice = 'До конца серии уже не осталось времени';
      notifyListeners();
      return;
    }
    setSleepTimer(left);
  }

  Future<void> skipIntro() async {
    final segment = activeIntro;
    if (segment == null) return;
    final target = segment.end ?? position + const Duration(seconds: 60);
    await seek(target);
  }

  Future<void> skipCredits() async {
    if (activeCredits == null) return;
    if (canAutoNext) {
      await playNextEpisode();
      return;
    }
    final end = duration > Duration.zero ? duration : position;
    await seek(end);
  }

  // --------------------------------------------------------------- auto-next

  void _maybeStartAutoNext() {
    if (!canAutoNext || _autoNextPrompted || _switchingEpisode) return;
    if (duration <= const Duration(seconds: 30)) return;
    final remaining = duration - position;
    if (remaining > const Duration(seconds: 15)) return;
    if (remaining.isNegative) return;
    _autoNextPrompted = true;
    autoNextCountdown = remaining.inSeconds.clamp(0, 15);
    _autoNextTimer?.cancel();
    _autoNextTimer = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (_disposed) {
        timer.cancel();
        return;
      }
      if (autoNextCountdown <= 0) {
        timer.cancel();
        unawaited(playNextEpisode());
        return;
      }
      autoNextCountdown--;
      if (autoNextCountdown <= 0) {
        timer.cancel();
        autoNextCountdown = 0;
        notifyListeners();
        unawaited(playNextEpisode());
        return;
      }
      notifyListeners();
    });
    notifyListeners();
  }

  void cancelAutoNext() {
    _autoNextTimer?.cancel();
    _autoNextTimer = null;
    _autoNextPrompted = true;
    autoNextCountdown = -1;
    if (stillWatchingPromptVisible) {
      stillWatchingPromptVisible = false;
      stillWatchingPendingNextEpisode = false;
      stillWatchingReason = '';
    }
    if (!_disposed) notifyListeners();
  }

  /// Switches to the next episode, or shows the "Вы всё ещё смотрите?"
  /// confirmation overlay when the session threshold has been reached.
  Future<void> playNextEpisode() async {
    final req = request;
    if (req == null || _switchingEpisode || stillWatchingPromptVisible) return;
    cancelAutoNext();
    if (shouldPromptStillWatching) {
      final reason = stillWatchingEpisodesExceeded ? 'episodes' : 'minutes';
      await _triggerStillWatching(pendingNextEpisode: true, reason: reason);
      return;
    }
    await _playNextEpisodeInternal();
  }

  Future<void> _playNextEpisodeInternal() async {
    final req = request;
    if (req == null || _switchingEpisode) return;
    if (!hub.settings.hasConnection) {
      notice = 'Hub не настроен — следующая серия недоступна';
      notifyListeners();
      return;
    }
    _switchingEpisode = true;
    notice = 'Загрузка следующей серии…';
    notifyListeners();
    try {
      final nextSeason = req.season > 0 ? req.season : 1;
      final nextEpisode = (req.episode > 0 ? req.episode : 0) + 1;
      final options = await api.resolveStreams(
        hub.settings,
        ResolveRequest(
          mediaId: req.card.id,
          title: req.card.title,
          originalTitle: req.card.originalTitle,
          imdbId: req.card.imdbId,
          category: req.card.category,
          profileType: req.profileType,
          year: req.card.year,
          season: nextSeason,
          episode: nextEpisode,
          sourceUrl: req.card.sourceUrl,
          kpId: req.card.kpId ?? 0,
        ),
      );
      if (options.isEmpty) {
        notice =
            'Серия S${nextSeason.toString().padLeft(2, '0')}E${nextEpisode.toString().padLeft(2, '0')} не найдена в источниках';
        _switchingEpisode = false;
        notifyListeners();
        return;
      }
      final orderedOptions = await _orderResolvedStreams(options);
      final savedVolume = volume;
      final savedRate = playbackRate;
      final nextRequest = req.copyWith(
        sources: orderedOptions.map(PlayableSource.fromStreamOption).toList(),
        initialIndex: 0,
        season: nextSeason,
        episode: nextEpisode,
      );
      _switchingEpisode = false;
      _openingNextEpisode = true;
      try {
        await open(nextRequest);
      } finally {
        _openingNextEpisode = false;
      }
      // Preserve user volume/rate across episodes.
      volume = savedVolume;
      playbackRate = savedRate;
      await _applyVolumes();
      await _primary?.setRate(playbackRate);
      notifyListeners();
    } on HubApiException catch (e) {
      notice = 'Не удалось загрузить следующую серию: ${e.message}';
      notifyListeners();
    } catch (e) {
      notice = 'Не удалось загрузить следующую серию: $e';
      notifyListeners();
    } finally {
      _switchingEpisode = false;
    }
  }

  /// Applies the same ordering as the card sheet (preferred/auto quality,
  /// online-first when TorrServer is unavailable) for auto-next episodes.
  Future<List<StreamOption>> _orderResolvedStreams(
    List<StreamOption> resolved,
  ) async {
    PlaybackPreferences prefs;
    try {
      prefs = await _playbackPreferences.load();
    } catch (_) {
      prefs = const PlaybackPreferences();
    }
    final preferred = prefs.preferredQuality.trim().isNotEmpty
        ? prefs.preferredQuality
        : CatalogController.defaultPreferredQuality(
            defaultTargetPlatform,
            isWeb: kIsWeb,
          );
    var ordered = CatalogController.prioritizeStreamsByQuality(
      resolved,
      preferred,
    );
    final torrentsReady = await api.isTorrentServerAvailable(hub.settings);
    if (!torrentsReady) {
      ordered = CatalogController.prioritizeOnlineStreams(ordered);
    }
    return ordered;
  }

  // --------------------------------------------------------------- scrobbling

  /// Whether the request is eligible for scrobbling: never for Kids or
  /// trailers, and only when the card has an IMDb, TMDB or Shikimori id.
  bool _scrobbleEligible(PlaybackRequest req) {
    if (req.profileType == 'kids' || req.profileType == 'vault') return false;
    final card = req.card;
    if (card.id.startsWith('trailer:') ||
        card.id.startsWith('vault:') ||
        card.category == 'vault') {
      return false;
    }
    return card.imdbId.trim().isNotEmpty ||
        (card.tmdbId ?? 0) > 0 ||
        _shikimoriIdFromCard(card) > 0;
  }

  Future<ScrobbleStatus> _defaultScrobbleStatus() async {
    if (!hub.settings.hasConnection) return const ScrobbleStatus();
    try {
      return await api.scrobbleStatus(hub.settings);
    } catch (_) {
      return const ScrobbleStatus();
    }
  }

  Future<ScrobbleResult> _defaultScrobbleSend(ScrobbleRequest request) async {
    if (!hub.settings.hasConnection) {
      return const ScrobbleResult(skipped: true, reason: 'not_configured');
    }
    try {
      return await api.scrobble(hub.settings, request);
    } catch (_) {
      return const ScrobbleResult();
    }
  }

  /// Resolves the configured scrobbling provider once per controller: prefers
  /// Trakt when configured, falls back to Shikimori, otherwise `null`.
  Future<String?> _resolveScrobbleProvider() {
    final cached = _scrobbleProviderFuture;
    if (cached != null) return cached;
    final future = _loadScrobbleProvider();
    _scrobbleProviderFuture = future;
    return future;
  }

  Future<String?> _loadScrobbleProvider() async {
    try {
      final status = await (scrobbleStatusProvider ?? _defaultScrobbleStatus)();
      if (!status.enabled) return null;
      if (status.isConfigured('trakt')) return 'trakt';
      if (status.isConfigured('shikimori')) return 'shikimori';
    } catch (_) {
      // Scrobbling must never affect playback.
    }
    return null;
  }

  double _scrobbleProgressValue(Duration current, Duration total) {
    if (total <= Duration.zero) return 0;
    final value = current.inMilliseconds / total.inMilliseconds * 100;
    if (!value.isFinite) return 0;
    return (value.clamp(0.0, 100.0) * 100).round() / 100;
  }

  /// Extracts the Shikimori anime id from cards produced by the Shikimori
  /// provider (`shikimori:<id>` media ids or source URLs).
  static int _shikimoriIdFromCard(MediaCard card) {
    for (final raw in <String>[card.id, card.sourceUrl]) {
      final value = raw.trim().toLowerCase();
      if (!value.startsWith('shikimori:')) continue;
      final tail = value.substring('shikimori:'.length).split(':').first;
      final parsed = int.tryParse(tail.split('/').first);
      if (parsed != null && parsed > 0) return parsed;
    }
    return 0;
  }

  ScrobbleRequest _buildScrobbleRequest({
    required PlaybackRequest req,
    required String provider,
    required String action,
    required Duration current,
    required Duration total,
  }) {
    final card = req.card;
    final isEpisode =
        (req.season > 0 && req.episode > 0) ||
        _episodeMediaTypes.contains(card.mediaType);
    return ScrobbleRequest(
      provider: provider,
      action: action,
      mediaType: isEpisode ? 'episode' : 'movie',
      title: card.title,
      year: card.year > 0 ? card.year : 0,
      imdbId: card.imdbId.trim(),
      tmdbId: card.tmdbId ?? 0,
      season: req.season > 0 ? req.season : 0,
      episode: req.episode > 0 ? req.episode : 0,
      progress: _scrobbleProgressValue(current, total),
      duration: total > Duration.zero ? total.inSeconds : 0,
      shikimoriId: provider == 'shikimori' ? _shikimoriIdFromCard(card) : 0,
    );
  }

  Future<void> _dispatchScrobble({
    required PlaybackRequest req,
    required String action,
    required Duration current,
    required Duration total,
  }) async {
    try {
      final provider = await _resolveScrobbleProvider();
      if (provider == null) return;
      final request = _buildScrobbleRequest(
        req: req,
        provider: provider,
        action: action,
        current: current,
        total: total,
      );
      final sender = scrobbleSender;
      if (sender != null) {
        await sender(request);
      } else {
        await _defaultScrobbleSend(request);
      }
    } catch (_) {
      // Fire-and-forget: scrobbling errors never affect playback.
    }
  }

  void _maybeScrobbleStart() {
    if (_disposed) return;
    if (_scrobbleStartRequested || _scrobbleStopped) return;
    if (!playbackPreferences.scrobblingEnabled) return;
    if (!playing || buffering || completed) return;
    if (position <= const Duration(seconds: 2)) return;
    final req = request;
    if (req == null || !_scrobbleEligible(req)) return;
    _scrobbleStartRequested = true;
    unawaited(
      _dispatchScrobble(
        req: req,
        action: 'start',
        current: position,
        total: duration,
      ),
    );
  }

  void _maybeScrobblePause({required bool wasPlaying}) {
    if (_disposed || !wasPlaying) return;
    if (!_scrobbleStartRequested || _scrobbleStopped) return;
    if (!playbackPreferences.scrobblingEnabled) return;
    final req = request;
    if (req == null || !_scrobbleEligible(req)) return;
    final now = _clock();
    final last = _lastScrobblePauseAt;
    if (last != null && now.difference(last) < const Duration(seconds: 5)) {
      return;
    }
    _lastScrobblePauseAt = now;
    unawaited(
      _dispatchScrobble(
        req: req,
        action: 'pause',
        current: position,
        total: duration,
      ),
    );
  }

  /// Sends the final `stop` report once for the active media (completion,
  /// source switch, opening another title or dispose).
  void _finishScrobbleSession() {
    if (!_scrobbleStartRequested || _scrobbleStopped) return;
    _scrobbleStopped = true;
    _scrobbleStartRequested = false;
    final req = request;
    if (req == null ||
        !playbackPreferences.scrobblingEnabled ||
        !_scrobbleEligible(req)) {
      return;
    }
    unawaited(
      _dispatchScrobble(
        req: req,
        action: 'stop',
        current: position,
        total: duration,
      ),
    );
  }

  void _resetScrobbleSessionState() {
    _scrobbleStartRequested = false;
    _scrobbleStopped = false;
    _lastScrobblePauseAt = null;
  }

  void _restartScrobbleForNewSource() {
    _finishScrobbleSession();
    _resetScrobbleSessionState();
  }

  // --------------------------------------------------------------- dispose

  @override
  void dispose() {
    if (_disposed) return;
    _finishScrobbleSession();
    if (_mediaSessionActive || _mediaSessionHandlerBound) {
      _mediaSessionActive = false;
      _mediaSessionHandlerBound = false;
      _mediaSession.setActionHandler(null);
      unawaited(_mediaSession.clear());
    }
    _disposed = true;
    _locGeneration++;
    _openGeneration++;
    _sourceSeq++;
    _cancelStartupWatchdog();
    _stopWatchTicker();
    _autoNextTimer?.cancel();
    _progressTimer?.cancel();
    _sleepTimerExpiry?.cancel();
    _sleepTimerTicker?.cancel();
    _sleepTimerExpiry = null;
    _sleepTimerTicker = null;
    sleepTimerRemaining = null;
    stillWatchingPromptVisible = false;
    stillWatchingPendingNextEpisode = false;
    stillWatchingReason = '';
    if (_appliedAfrRate != null || _desiredAfrRate != null) {
      _appliedAfrRate = null;
      _desiredAfrRate = null;
      _afrGeneration++;
      unawaited(_clearDisplayModeOnDispose());
    }
    _releaseActiveTorrent();
    _cueVoiceGen++;
    _cueTimer?.cancel();
    _cueTimer = null;
    final cueScheduler = _cueScheduler;
    final cueLoader = _cueLoader;
    _cueScheduler = null;
    _cueLoader = null;
    if (cueScheduler != null) {
      unawaited(cueScheduler.dispose());
    }
    if (cueLoader != null) {
      unawaited(cueLoader.dispose());
    }
    _stopTorrentStats();
    _stopSpeedMonitor(clearSuggestion: true);
    unawaited(_saveProgress(force: true));
    final primary = _primary;
    if (primary != null) {
      primary.removeListener(_onPrimaryChanged);
      unawaited(primary.close());
    }
    final voice = _voice;
    if (voice != null) {
      voice.removeListener(_onVoiceChanged);
      unawaited(voice.close());
    }
    final resolver = _ownedResolver;
    if (resolver != null) {
      unawaited(resolver.dispose());
    }
    super.dispose();
  }

  Future<void> _clearDisplayModeOnDispose() async {
    try {
      await _displayMode.clearPreferredDisplayMode();
    } catch (_) {
      // Closing the player must never fail because of display-mode resets.
    }
  }

  static String defaultDeviceClass() {
    if (kIsWeb) return 'desktop';
    switch (defaultTargetPlatform) {
      case TargetPlatform.android:
        return 'mobile';
      case TargetPlatform.windows:
      case TargetPlatform.linux:
      case TargetPlatform.macOS:
        return 'desktop';
      default:
        return 'desktop';
    }
  }
}
