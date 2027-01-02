import 'dart:async';

import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

import '../api/hub_models.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/localization/localization_models.dart';
import '../features/player/playback_backend.dart';

/// Playable trailer of a catalog title: direct stream URL plus the headers
/// required by the source (e.g. YouTube InnerTube user agent).
class HeroTrailerData {
  const HeroTrailerData({
    required this.url,
    this.headers = const <String, String>{},
    this.title = '',
  });

  final String url;
  final Map<String, String> headers;
  final String title;
}

/// Resolves a hero trailer for [card]; returns `null` when the title has no
/// playable trailer (never throws for expected "no trailer" conditions).
typedef HeroTrailerResolver = Future<HeroTrailerData?> Function(MediaCard card);

/// Coordinates the muted, looping background trailer of the home hero.
///
/// The controller is deliberately isolated from [PlaybackBackend]: tests
/// inject a fake [resolveTrailer] and a fake [createBackend], production wires
/// the catalog resolver and `MediaKitBackend`. Every backend failure is
/// swallowed — the poster backdrop stays as the fallback without any error UI.
///
/// Lifecycle:
/// - [selectCard] resolves the new trailer after stopping and closing the
///   previous backend (slide change / catalog change).
/// - [pause]/[resume] follow the app lifecycle (and pause while a detail
///   screen is open on top of Home).
/// - [dispose] stops playback and closes the backend.
class HeroTrailerController extends ChangeNotifier {
  HeroTrailerController({
    required this.resolveTrailer,
    required this.createBackend,
  });

  final HeroTrailerResolver resolveTrailer;
  final PlaybackBackendFactory createBackend;

  PlaybackBackend? _backend;
  String? _selectedCardId;
  String? _activeCardId;
  bool _paused = false;
  bool _disposed = false;
  bool _atEnd = false;
  int _generation = 0;

  /// Card id of the trailer currently rendered above the hero backdrop, or
  /// `null` while resolving / after a failure.
  String? get activeCardId => _activeCardId;

  /// True when a ready trailer belongs to [cardId].
  bool hasActiveTrailerFor(String cardId) =>
      _backend != null && _activeCardId == cardId;

  /// Video surface of the active backend; empty while nothing is ready.
  Widget buildSurface(BuildContext context) {
    final backend = _backend;
    if (backend == null || _activeCardId == null) {
      return const SizedBox.shrink();
    }
    return backend.buildVideoSurface(context);
  }

  /// Requests the trailer for [card] (muted, autoplay, looping).
  ///
  /// Passing `null` stops and closes the current trailer. Selecting the card
  /// that is already selected is a no-op; selecting another card disposes the
  /// previous backend before resolving the new trailer.
  Future<void> selectCard(MediaCard? card) async {
    if (_disposed) return;
    final id = card?.id;
    if (id == _selectedCardId) return;
    _selectedCardId = id;
    final generation = ++_generation;
    _atEnd = false;
    final previous = _backend;
    _backend = null;
    _activeCardId = null;
    if (previous != null) {
      previous.removeListener(_onBackendChanged);
      _notify();
      try {
        await previous.close();
      } catch (_) {
        // Closing a broken backend must never surface an error.
      }
    }
    if (card == null || id == null) return;
    if (_disposed || generation != _generation) return;
    HeroTrailerData? data;
    try {
      data = await resolveTrailer(card);
    } catch (_) {
      data = null;
    }
    if (_disposed || generation != _generation) return;
    final resolved = data;
    if (resolved == null) return;
    final url = resolved.url.trim();
    if (url.isEmpty) return;
    final PlaybackBackend backend;
    try {
      backend = createBackend();
    } catch (_) {
      return;
    }
    if (_disposed || generation != _generation) {
      await _closeQuietly(backend);
      return;
    }
    _backend = backend;
    backend.addListener(_onBackendChanged);
    var failed = false;
    try {
      // Muted background preview: volume is set before opening so the first
      // frame never plays audio.
      await backend.setVolume(0);
      if (_disposed || generation != _generation) {
        failed = true;
      } else {
        await backend.open(
          url,
          headers: resolved.headers.isEmpty
              ? null
              : Map<String, String>.unmodifiable(resolved.headers),
          title: resolved.title.trim().isEmpty
              ? card.title
              : resolved.title.trim(),
          autoPlay: true,
        );
        if (_disposed || generation != _generation) {
          failed = true;
        } else if (_paused) {
          await backend.pause();
        }
      }
    } catch (_) {
      failed = true;
    }
    if (failed) {
      if (identical(_backend, backend)) {
        _backend = null;
        _activeCardId = null;
        backend.removeListener(_onBackendChanged);
      } else {
        backend.removeListener(_onBackendChanged);
      }
      await _closeQuietly(backend);
      if (!_disposed && generation == _generation) _notify();
      return;
    }
    if (_disposed || generation != _generation) {
      if (identical(_backend, backend)) {
        _backend = null;
        _activeCardId = null;
        backend.removeListener(_onBackendChanged);
      }
      await _closeQuietly(backend);
      return;
    }
    _activeCardId = id;
    _atEnd = false;
    _notify();
  }

  /// Stops the current trailer and forgets the selected card.
  Future<void> stop() async {
    if (_disposed) return;
    _selectedCardId = null;
    final generation = ++_generation;
    _atEnd = false;
    final previous = _backend;
    _backend = null;
    _activeCardId = null;
    if (previous == null) return;
    previous.removeListener(_onBackendChanged);
    _notify();
    if (generation == _generation) await _closeQuietly(previous);
  }

  /// Pauses playback without forgetting the selected card (app backgrounded or
  /// a full-screen route opened on top of Home).
  Future<void> pause() async {
    if (_disposed) return;
    _paused = true;
    final backend = _backend;
    if (backend == null) return;
    try {
      await backend.pause();
    } catch (_) {
      // Ignore: the poster stays visible if the backend is gone.
    }
  }

  /// Resumes playback after [pause] when a trailer is active.
  Future<void> resume() async {
    if (_disposed) return;
    _paused = false;
    final backend = _backend;
    if (backend == null) return;
    try {
      await backend.play();
    } catch (_) {
      // Ignore: best-effort preview.
    }
  }

  void _onBackendChanged() {
    if (_disposed) return;
    final backend = _backend;
    if (backend == null) return;
    final snapshot = backend.snapshot;
    if (snapshot.error.trim().isNotEmpty) {
      unawaited(_dropBackend(backend));
      return;
    }
    final ended =
        snapshot.completed ||
        (snapshot.duration > Duration.zero &&
            snapshot.position >= snapshot.duration);
    if (!ended) {
      _atEnd = false;
      return;
    }
    if (_atEnd) return;
    _atEnd = true;
    unawaited(_restart(backend));
  }

  Future<void> _restart(PlaybackBackend backend) async {
    try {
      if (_disposed || !identical(_backend, backend)) return;
      await backend.seek(Duration.zero);
      if (_disposed || !identical(_backend, backend)) return;
      if (_paused) return;
      await backend.play();
    } catch (_) {
      // Looping is best-effort: keep the last frame if the seek fails.
    }
  }

  Future<void> _dropBackend(PlaybackBackend backend) async {
    if (!identical(_backend, backend)) return;
    _backend = null;
    _activeCardId = null;
    _selectedCardId = null;
    _atEnd = false;
    backend.removeListener(_onBackendChanged);
    _notify();
    await _closeQuietly(backend);
  }

  Future<void> _closeQuietly(PlaybackBackend backend) async {
    try {
      await backend.close();
    } catch (_) {
      // Ignore close failures during teardown.
    }
  }

  void _notify() {
    if (_disposed) return;
    final binding = SchedulerBinding.instance;
    if (binding.schedulerPhase == SchedulerPhase.persistentCallbacks) {
      binding.addPostFrameCallback((_) {
        if (!_disposed) notifyListeners();
      });
      return;
    }
    notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _generation++;
    final backend = _backend;
    _backend = null;
    _activeCardId = null;
    _selectedCardId = null;
    if (backend != null) {
      backend.removeListener(_onBackendChanged);
      unawaited(_closeQuietly(backend));
    }
    super.dispose();
  }
}

const Set<String> _youTubeAllowedCategories = <String>{
  'movies',
  'series',
  'concerts',
  'clips',
};

final RegExp _youTubeKeyPattern = RegExp(r'^[A-Za-z0-9_-]{6,64}$');

bool _isValidYouTubeKey(String key) => _youTubeKeyPattern.hasMatch(key.trim());

/// Picks the trailer to preview from `/catalog/videos` entries: YouTube
/// entries with a valid key, preferring `type` containing `Trailer`, then
/// `Teaser`, otherwise the first suitable video.
MediaVideo? pickHeroTrailerVideo(List<MediaVideo> videos) {
  final candidates = videos
      .where((video) {
        final site = video.site.trim().toLowerCase();
        if (site != 'youtube') return false;
        return _isValidYouTubeKey(video.key);
      })
      .toList(growable: false);
  if (candidates.isEmpty) return null;
  for (final kind in const <String>['trailer', 'teaser']) {
    for (final video in candidates) {
      if (video.type.trim().toLowerCase().contains(kind)) return video;
    }
  }
  return candidates.first;
}

/// Picks the first playable non-torrent YouTube option from a resolved list.
///
/// Only options reported by the YouTube adapter (`provider_name == YouTube`
/// or `source_id` starting with `youtube:`) are accepted: other balancers may
/// search the title in parallel and return unrelated full-length streams.
StreamOption? pickHeroTrailerOption(List<StreamOption> options) {
  for (final option in options) {
    if (option.isTorrent) continue;
    final provider = option.providerName.trim().toLowerCase();
    final sourceId = option.sourceId.trim().toLowerCase();
    if (provider != 'youtube' && !sourceId.startsWith('youtube:')) continue;
    final candidates = <String>[
      option.playUrl.trim(),
      ...option.fallbackUrls.map((url) => url.trim()),
    ];
    for (final url in candidates) {
      if (url.startsWith('http://') || url.startsWith('https://')) {
        return option;
      }
    }
  }
  return null;
}

String _playableUrlOf(StreamOption option) {
  final primary = option.playUrl.trim();
  if (primary.startsWith('http://') || primary.startsWith('https://')) {
    return primary;
  }
  for (final fallback in option.fallbackUrls) {
    final url = fallback.trim();
    if (url.startsWith('http://') || url.startsWith('https://')) return url;
  }
  return '';
}

/// Production hero trailer resolver: `/catalog/videos` → trailer entry →
/// `/streams/resolve` for `youtube:<key>` → first direct YouTube URL.
///
/// Every failure (no videos, no YouTube key, resolve timeout, empty list)
/// resolves to `null` so the hero silently falls back to the poster.
Future<HeroTrailerData?> resolveCatalogHeroTrailer({
  required CatalogController catalog,
  required HubSettings settings,
  required MediaCard card,
}) async {
  if (catalog.profileType == 'kids') return null;
  if (!catalog.connected) return null;
  List<MediaVideo> videos;
  try {
    videos = await catalog.loadVideos(card);
  } catch (_) {
    return null;
  }
  final video = pickHeroTrailerVideo(videos);
  if (video == null) return null;
  final key = video.key.trim();
  final title = card.title.trim().isNotEmpty
      ? card.title.trim()
      : (video.name.trim().isNotEmpty ? video.name.trim() : 'Трейлер');
  final rawCategory = card.category.trim().toLowerCase();
  final category = _youTubeAllowedCategories.contains(rawCategory)
      ? rawCategory
      : 'movies';
  final request = ResolveRequest(
    mediaId: 'youtube:$key',
    title: title,
    category: category,
    profileType: catalog.profileType,
    sourceUrl: 'https://www.youtube.com/watch?v=$key',
    year: card.year > 0 ? card.year : 0,
  );
  List<StreamOption> options;
  try {
    options = await catalog.api.resolveStreams(settings, request);
  } catch (_) {
    return null;
  }
  final option = pickHeroTrailerOption(options);
  if (option == null) return null;
  final url = _playableUrlOf(option);
  if (url.isEmpty) return null;
  return HeroTrailerData(
    url: url,
    headers: Map<String, String>.unmodifiable(option.headers),
    title: '${card.title} — трейлер',
  );
}
