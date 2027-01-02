import 'dart:async';

import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../../core/app_config.dart';
import '../localization/localization_controller.dart';
import '../player/player_controller.dart';
import '../settings/playback_preferences.dart';

/// State controller for catalog browsing, search and stream resolution.
class CatalogController extends ChangeNotifier {
  CatalogController({
    required this.api,
    required LocalizationController hub,
    String initialProfileType = 'standard',
    PlaybackPreferencesStore? playbackPreferences,
  }) : _hub = hub,
       _playbackPreferences =
           playbackPreferences ?? MemoryPlaybackPreferencesStore(),
       profileType = initialProfileType == 'kids' ? 'kids' : 'standard' {
    _lastBase = hub.settings.baseUrl;
    _lastToken = hub.settings.token;
    _hub.addListener(_onHubChanged);
  }

  final OmniHubClient api;
  final LocalizationController _hub;
  final PlaybackPreferencesStore _playbackPreferences;

  String _lastBase = '';
  String _lastToken = '';

  String profileType;
  String category = '';
  List<CatalogShelf> shelves = const [];
  List<MediaCard> searchResults = const [];
  String searchQuery = '';
  bool initialized = false;
  bool loading = false;
  bool searching = false;
  String? error;

  MediaCard? selectedCard;
  int selectedSeason = 0;
  int selectedEpisode = 0;
  List<StreamOption> streams = const [];
  bool resolving = false;
  String? streamError;

  /// True when the Hub hit its 4.5 s resolve deadline and slow sources are
  /// still warming up: [streams] holds the partial list and a silent top-up
  /// request runs shortly after to merge the late options in.
  bool streamsPartial = false;

  static const int _maxStreamsTopUpAttempts = 3;
  static const Duration _streamsTopUpDelay = Duration(milliseconds: 2500);
  Timer? _streamsTopUpTimer;
  int _streamsTopUpAttempts = 0;
  String _lastPreferredQuality = '';
  bool _lastTorrentServerReady = true;

  /// Recommendations from `/catalog/similar` for the opened card.
  List<MediaCard> related = const [];
  bool relatedLoading = false;
  String? relatedError;

  bool streaming = false;
  String? activeStreamUrl;
  String? activeStreamProvider;
  String? activeStreamOptionTitle;
  bool activeStreamIsTorrent = false;

  int _homeSeq = 0;
  int _searchSeq = 0;
  int _resolveSeq = 0;
  int _similarSeq = 0;

  final Map<String, List<MediaCard>> _similarCache =
      <String, List<MediaCard>>{};
  int _similarCacheEpoch = 0;

  final Map<String, List<MediaSeason>> _seasonsCache =
      <String, List<MediaSeason>>{};
  final Map<String, List<MediaVideo>> _videosCache =
      <String, List<MediaVideo>>{};
  final Map<int, PersonWorks> _personWorksCache = <int, PersonWorks>{};
  int _extrasEpoch = 0;

  bool get connected => _hub.settings.hasConnection;

  bool get selectedNeedsLocalization {
    if (selectedCard == null) return false;
    if (resolving) return false;
    // No streams yet is also a strong signal that translation/dubbing from an
    // external subtitle source is the way to watch it in Russian.
    return !streams.any((s) => s.hasRuSubs || s.hasRuVoice);
  }

  Future<void> init() async {
    initialized = true;
    if (connected) {
      await loadHome();
    } else {
      notifyListeners();
    }
  }

  void _onHubChanged() {
    final base = _hub.settings.baseUrl;
    final token = _hub.settings.token;
    if (base == _lastBase && token == _lastToken) return;
    _lastBase = base;
    _lastToken = token;
    _invalidateSimilarCache();
    _invalidateExtrasCaches();
    if (connected) {
      loadHome();
      if (searchQuery.trim().isNotEmpty) search(searchQuery);
    } else {
      _homeSeq++;
      _searchSeq++;
      _resolveSeq++;
      _cancelStreamsTopUp();
      streamsPartial = false;
      shelves = const [];
      searchResults = const [];
      loading = false;
      searching = false;
      error = null;
      notifyListeners();
    }
  }

  Future<void> setProfile(String value) async {
    if (value == profileType) return;
    profileType = value;
    if (value == 'kids' &&
        category.isNotEmpty &&
        category != 'movies' &&
        category != 'series' &&
        category != 'kids') {
      category = '';
    }
    // Never show the previous profile's catalog entries while the new
    // profile's shelves are loading (Kids isolation is fail-closed).
    shelves = const [];
    searchResults = const [];
    streams = const [];
    related = const [];
    selectedCard = null;
    error = null;
    streamError = null;
    _invalidateSimilarCache();
    _invalidateExtrasCaches();
    notifyListeners();
    await loadHome();
    if (searchQuery.trim().isNotEmpty) {
      await search(searchQuery);
    }
  }

  Future<void> setCategory(String value) async {
    if (value == category) return;
    category = value;
    notifyListeners();
    await loadHome();
    if (searchQuery.trim().isNotEmpty) {
      await search(searchQuery);
    }
  }

  Future<void> loadHome() async {
    if (!connected) {
      shelves = const [];
      loading = false;
      error = null;
      notifyListeners();
      return;
    }
    final seq = ++_homeSeq;
    loading = true;
    error = null;
    notifyListeners();
    try {
      final result = await api.catalogHome(
        _hub.settings,
        profileType: profileType,
        category: category.isEmpty ? null : category,
      );
      if (seq != _homeSeq) return;
      shelves = result;
    } on HubApiException catch (e) {
      if (seq == _homeSeq) {
        error = e.message;
        if (profileType == 'kids') shelves = const [];
      }
    } catch (e) {
      if (seq == _homeSeq) {
        error = 'Не удалось загрузить каталог: $e';
        if (profileType == 'kids') shelves = const [];
      }
    } finally {
      if (seq == _homeSeq) {
        loading = false;
        notifyListeners();
      }
    }
  }

  Future<void> search(String rawQuery) async {
    final query = rawQuery.trim();
    searchQuery = query;
    if (query.isEmpty) {
      _searchSeq++;
      searchResults = const [];
      searching = false;
      notifyListeners();
      return;
    }
    if (!connected) {
      searchResults = const [];
      error = 'Сначала настройте подключение к Hub';
      notifyListeners();
      return;
    }
    final seq = ++_searchSeq;
    searching = true;
    error = null;
    notifyListeners();
    try {
      final result = await api.catalogSearch(
        _hub.settings,
        query,
        profileType: profileType,
        category: category.isEmpty ? null : category,
      );
      if (seq != _searchSeq) return;
      searchResults = result;
    } on HubApiException catch (e) {
      if (seq == _searchSeq) error = e.message;
    } catch (e) {
      if (seq == _searchSeq) error = 'Не удалось выполнить поиск: $e';
    } finally {
      if (seq == _searchSeq) {
        searching = false;
        notifyListeners();
      }
    }
  }

  void clearSearch() {
    searchQuery = '';
    _searchSeq++;
    searchResults = const [];
    searching = false;
    notifyListeners();
  }

  Future<void> resolveCard(
    MediaCard card, {
    int season = 0,
    int episode = 0,
  }) async {
    selectedCard = card;
    selectedSeason = season;
    selectedEpisode = episode;
    streams = const [];
    streamError = null;
    streamsPartial = false;
    _cancelStreamsTopUp();
    related = const [];
    relatedError = null;
    relatedLoading = connected;
    resolving = true;
    activeStreamUrl = null;
    activeStreamProvider = null;
    activeStreamOptionTitle = null;
    activeStreamIsTorrent = false;
    final seq = ++_resolveSeq;
    notifyListeners();
    if (!connected) {
      resolving = false;
      relatedLoading = false;
      streamError = 'Сначала настройте подключение к Hub';
      notifyListeners();
      return;
    }
    unawaited(_loadRelated(card));
    PlaybackPreferences prefs = const PlaybackPreferences();
    try {
      prefs = await _playbackPreferences.load();
    } catch (_) {
      // Preferences are optional; resolution still works with defaults.
    }
    if (seq != _resolveSeq) return;
    final request = ResolveRequest(
      mediaId: card.id,
      title: card.title,
      originalTitle: card.originalTitle,
      imdbId: card.imdbId,
      category: card.category,
      preferredStudio: prefs.preferredStudio,
      profileType: profileType,
      year: card.year,
      season: season,
      episode: episode,
      sourceUrl: card.sourceUrl,
      kpId: card.kpId ?? 0,
    );
    final preferred = prefs.preferredQuality.trim().isNotEmpty
        ? prefs.preferredQuality
        : defaultPreferredQuality(defaultTargetPlatform, isWeb: kIsWeb);
    _lastPreferredQuality = preferred;
    try {
      final results = await Future.wait<Object>([
        api.resolveStreamsResult(_hub.settings, request),
        api.isTorrentServerAvailable(_hub.settings),
      ], eagerError: true);
      if (seq != _resolveSeq) return;
      final resolved = results[0] as StreamsResolveResult;
      final torrentServerReady = results[1] as bool;
      _lastTorrentServerReady = torrentServerReady;
      var ordered = prioritizeStreamsByQuality(resolved.options, preferred);
      if (!torrentServerReady) {
        ordered = prioritizeOnlineStreams(ordered);
      }
      streams = ordered;
      streamsPartial = resolved.partial;
    } on HubApiException catch (e) {
      if (seq == _resolveSeq) streamError = e.message;
    } catch (e) {
      if (seq == _resolveSeq) streamError = 'Не удалось подобрать потоки: $e';
    } finally {
      if (seq == _resolveSeq) {
        resolving = false;
        notifyListeners();
      }
    }
    if (seq == _resolveSeq && streamsPartial && !_disposed) {
      _scheduleStreamsTopUp(seq, request);
    }
  }

  /// Schedules a silent top-up of a partial resolve: the Hub keeps slow
  /// sources (Rezka's community proxy) warming in the background, so a repeat
  /// request a few seconds later returns them merged in without blocking the
  /// first response on the 4.5 s deadline.
  void _scheduleStreamsTopUp(int seq, ResolveRequest request) {
    if (_disposed || seq != _resolveSeq) return;
    _streamsTopUpTimer?.cancel();
    if (_streamsTopUpAttempts >= _maxStreamsTopUpAttempts) {
      if (streamsPartial) {
        streamsPartial = false;
        notifyListeners();
      }
      return;
    }
    _streamsTopUpTimer = Timer(_streamsTopUpDelay, () {
      unawaited(_topUpStreams(seq, request));
    });
  }

  Future<void> _topUpStreams(int seq, ResolveRequest request) async {
    if (_disposed || seq != _resolveSeq || !connected) return;
    // The user already picked a stream (or left the detail state): no need to
    // keep polling in the background.
    if (activeStreamUrl != null || streaming || selectedCard == null) {
      streamsPartial = false;
      return;
    }
    _streamsTopUpAttempts++;
    try {
      final result = await api.resolveStreamsResult(_hub.settings, request);
      if (_disposed || seq != _resolveSeq) return;
      final partialChanged = streamsPartial != result.partial;
      streamsPartial = result.partial;
      if (result.options.isNotEmpty) {
        var ordered = prioritizeStreamsByQuality(
          result.options,
          _lastPreferredQuality,
        );
        if (!_lastTorrentServerReady) {
          ordered = prioritizeOnlineStreams(ordered);
        }
        // Only rebuild the list when the top-up actually changed it: identical
        // options must not churn the detail screen widgets.
        if (_streamsSignature(ordered) != _streamsSignature(streams)) {
          streams = ordered;
          notifyListeners();
        } else if (partialChanged) {
          notifyListeners();
        }
      } else if (partialChanged) {
        notifyListeners();
      }
    } on HubApiException {
      // The top-up is best-effort: keep the current list and retry while
      // attempts remain, without surfacing an error.
    } catch (_) {
      // Best-effort silent top-up; never surfaces as a resolve error.
    }
    if (_disposed || seq != _resolveSeq) return;
    if (streamsPartial) {
      _scheduleStreamsTopUp(seq, request);
    }
  }

  void _cancelStreamsTopUp() {
    _streamsTopUpTimer?.cancel();
    _streamsTopUpTimer = null;
    _streamsTopUpAttempts = 0;
  }

  static String _streamsSignature(List<StreamOption> options) =>
      options.map((option) => option.sourceId).join('\u0000');

  void _invalidateSimilarCache() {
    _similarCache.clear();
    _similarCacheEpoch++;
  }

  void _invalidateExtrasCaches() {
    _seasonsCache.clear();
    _videosCache.clear();
    _personWorksCache.clear();
    _extrasEpoch++;
  }

  /// Loads seasons/episodes for [card] via `/catalog/seasons`.
  ///
  /// Results are cached per `card.id|season` (kids profiles are allowed:
  /// episode metadata is safe). [force] bypasses the cache. When a request
  /// fails the previously cached value is returned if present; otherwise the
  /// error is rethrown for the screen to render an error state.
  Future<List<MediaSeason>> loadSeasons(
    MediaCard card, {
    int? season,
    bool force = false,
  }) async {
    final key = '${card.id}|${season ?? ''}';
    final cached = _seasonsCache[key];
    if (cached != null && !force) return cached;
    if (!connected) {
      if (cached != null) return cached;
      throw HubApiException(
        'Сначала настройте подключение к Hub',
        statusCode: 0,
      );
    }
    final epochAtStart = _extrasEpoch;
    try {
      final result = await api.catalogSeasons(
        _hub.settings,
        mediaId: card.id,
        season: season,
        profileType: profileType,
      );
      if (result.isNotEmpty && epochAtStart == _extrasEpoch) {
        final frozen = List<MediaSeason>.unmodifiable(result);
        _seasonsCache[key] = frozen;
        return frozen;
      }
      return result;
    } on HubApiException {
      if (cached != null) return cached;
      rethrow;
    } catch (e) {
      if (cached != null) return cached;
      throw HubApiException('Не удалось загрузить сезоны и серии: $e');
    }
  }

  /// Loads trailers/videos for [card] via `/catalog/videos`.
  ///
  /// Kids profiles fail closed and never hit the network for trailers.
  /// Results are cached per card id; [force] bypasses the cache. On error the
  /// cached value is returned if present, otherwise the error is rethrown.
  Future<List<MediaVideo>> loadVideos(
    MediaCard card, {
    bool force = false,
  }) async {
    if (profileType == 'kids') return const <MediaVideo>[];
    final cached = _videosCache[card.id];
    if (cached != null && !force) return cached;
    if (!connected) {
      if (cached != null) return cached;
      throw HubApiException(
        'Сначала настройте подключение к Hub',
        statusCode: 0,
      );
    }
    final epochAtStart = _extrasEpoch;
    try {
      final result = await api.catalogVideos(
        _hub.settings,
        mediaId: card.id,
        title: card.title.trim().isEmpty ? null : card.title.trim(),
        year: card.year > 0 ? card.year : null,
        mediaType: card.mediaType.trim().isEmpty ? null : card.mediaType.trim(),
        profileType: profileType,
      );
      if (result.isNotEmpty && epochAtStart == _extrasEpoch) {
        final frozen = List<MediaVideo>.unmodifiable(result);
        _videosCache[card.id] = frozen;
        return frozen;
      }
      return result;
    } on HubApiException {
      if (cached != null) return cached;
      rethrow;
    } catch (e) {
      if (cached != null) return cached;
      throw HubApiException('Не удалось загрузить трейлеры и видео: $e');
    }
  }

  /// Searches people by name (`/catalog/people?q=`).
  ///
  /// Kids profiles and blank queries return an empty list without network.
  /// API errors are rethrown as [HubApiException] for the screen to show.
  Future<List<MediaPerson>> searchPeople(String query, {int limit = 10}) async {
    final clean = query.trim();
    if (clean.isEmpty) return const <MediaPerson>[];
    if (profileType == 'kids') return const <MediaPerson>[];
    if (!connected) {
      throw HubApiException(
        'Сначала настройте подключение к Hub',
        statusCode: 0,
      );
    }
    try {
      return await api.searchPeople(
        _hub.settings,
        query: clean,
        limit: limit,
        profileType: profileType,
      );
    } on HubApiException {
      rethrow;
    } catch (e) {
      throw HubApiException('Не удалось найти людей по запросу: $e');
    }
  }

  /// Loads person details and works (`/catalog/people?id=`).
  ///
  /// Cached per person id; kids profiles return an empty [PersonWorks]
  /// without network.
  Future<PersonWorks> loadPersonWorks(int personId, {int limit = 18}) async {
    if (personId <= 0) return const PersonWorks();
    if (profileType == 'kids') return const PersonWorks();
    final cached = _personWorksCache[personId];
    if (cached != null) return cached;
    if (!connected) {
      throw HubApiException(
        'Сначала настройте подключение к Hub',
        statusCode: 0,
      );
    }
    final epochAtStart = _extrasEpoch;
    try {
      final result = await api.personWorks(
        _hub.settings,
        personId: personId,
        limit: limit,
        profileType: profileType,
      );
      if ((result.person != null || result.items.isNotEmpty) &&
          epochAtStart == _extrasEpoch) {
        _personWorksCache[personId] = result;
      }
      return result;
    } on HubApiException {
      rethrow;
    } catch (e) {
      throw HubApiException('Не удалось загрузить работы персоны: $e');
    }
  }

  /// Loads the episode release calendar plus popular titles
  /// (`POST /catalog/schedule`). At most 30 followed shows are sent.
  Future<ScheduleResult> loadSchedule(
    List<MediaCard> shows, {
    int days = 7,
  }) async {
    if (!connected) {
      throw HubApiException(
        'Сначала настройте подключение к Hub',
        statusCode: 0,
      );
    }
    final requests = shows
        .take(30)
        .map(
          (card) => ScheduleShowRequest(
            title: card.title.trim(),
            year: card.year,
            mediaId: card.id.trim(),
          ),
        )
        .toList(growable: false);
    try {
      return await api.catalogSchedule(
        _hub.settings,
        shows: requests,
        days: days,
        profileType: profileType,
      );
    } on HubApiException {
      rethrow;
    } catch (e) {
      throw HubApiException('Не удалось загрузить расписание: $e');
    }
  }

  /// Resolves a playable stream for [video] via `/streams/resolve`
  /// (`youtube:<key>`) and returns a trailer [PlaybackRequest].
  ///
  /// Trailers never save history and never start RU-localization. Returns
  /// `null` when the trailer cannot be resolved (kids profile, disconnected
  /// Hub, no direct HTTP/HLS option or any API error) so the UI can show
  /// «Трейлер недоступен».
  Future<PlaybackRequest?> trailerRequest(
    MediaCard card,
    MediaVideo video,
  ) async {
    if (profileType == 'kids') return null;
    final key = video.key.trim();
    if (key.isEmpty || !connected) return null;
    try {
      final options = await api.resolveStreams(
        _hub.settings,
        ResolveRequest(
          mediaId: 'youtube:$key',
          title: video.name,
          category: card.category.isEmpty ? 'movies' : card.category,
          profileType: profileType,
        ),
      );
      StreamOption? chosen;
      for (final option in options) {
        if (!option.isTorrent && option.isDirectHttp) {
          chosen = option;
          break;
        }
      }
      if (chosen == null) return null;
      final pseudoCard = MediaCard(
        id: 'trailer:$key',
        mediaType: card.mediaType,
        category: card.category,
        title: '${card.title} — трейлер',
        posterUrl: card.posterUrl,
        backdropUrl: card.backdropUrl,
        year: card.year,
      );
      return PlaybackRequest(
        card: pseudoCard,
        sources: <PlayableSource>[PlayableSource.fromStreamOption(chosen)],
        initialIndex: 0,
        season: 0,
        episode: 0,
        profileType: profileType,
        saveHistory: false,
        autoLocalize: false,
      );
    } catch (_) {
      return null;
    }
  }

  /// Recommendations for [card] used by the "Потому что вы смотрели" home
  /// shelf (based on the last continued title).
  ///
  /// Calls `/api/v1/catalog/similar` with the current profile/connection
  /// settings, the card's own category (or the active catalog category when
  /// the card has none), `exclude_id = card.id`, the card media type and its
  /// first genre. Returns an empty list on any failure or when the Hub is not
  /// connected so the home screen can hide the shelf without noise. Non-empty
  /// results are cached in memory per profile/card; the cache is reset on
  /// profile or connection changes.
  Future<List<MediaCard>> similarFor(MediaCard card, {int limit = 12}) async {
    if (!connected) return const [];
    final cardCategory = card.category.trim();
    final effectiveCategory = cardCategory.isNotEmpty
        ? cardCategory
        : category.trim();
    final key =
        '$profileType|${card.id}|${card.mediaType}|$effectiveCategory|$limit';
    final cached = _similarCache[key];
    if (cached != null) return cached;
    final profileAtStart = profileType;
    final baseAtStart = _hub.settings.baseUrl;
    final tokenAtStart = _hub.settings.token;
    final epochAtStart = _similarCacheEpoch;
    try {
      final items = await api.similar(
        _hub.settings,
        profileType: profileAtStart,
        category: effectiveCategory.isEmpty ? null : effectiveCategory,
        excludeId: card.id,
        mediaType: card.mediaType,
        genre: card.genres.isNotEmpty ? card.genres.first : '',
        limit: limit,
      );
      if (!connected ||
          profileAtStart != profileType ||
          baseAtStart != _hub.settings.baseUrl ||
          tokenAtStart != _hub.settings.token ||
          epochAtStart != _similarCacheEpoch) {
        return const [];
      }
      if (items.isEmpty) return const [];
      final result = List<MediaCard>.unmodifiable(items);
      _similarCache[key] = result;
      return result;
    } catch (_) {
      // The shelf is optional: errors must never break the home screen.
      return const [];
    }
  }

  Future<void> _loadRelated(MediaCard card) async {
    final seq = ++_similarSeq;
    relatedLoading = true;
    relatedError = null;
    try {
      final items = await api.similar(
        _hub.settings,
        profileType: profileType,
        category: card.category.isEmpty ? null : card.category,
        excludeId: card.id,
        mediaType: card.mediaType,
        genre: card.genres.isNotEmpty ? card.genres.first : '',
        limit: 12,
      );
      if (seq != _similarSeq) return;
      related = items;
    } on HubApiException catch (e) {
      if (seq == _similarSeq) relatedError = e.message;
    } catch (e) {
      if (seq == _similarSeq) relatedError = 'Не удалось загрузить похожее: $e';
    } finally {
      if (seq == _similarSeq) {
        relatedLoading = false;
        notifyListeners();
      }
    }
  }

  /// Default quality for "auto" mode: on mobile/TV start with 1080p so 4K
  /// software decoding does not stall low-end devices; 4K stays selectable
  /// further down in the source list.
  static String defaultPreferredQuality(
    TargetPlatform platform, {
    bool isWeb = false,
  }) {
    if (isWeb) return '';
    switch (platform) {
      case TargetPlatform.android:
      case TargetPlatform.iOS:
        return '1080p';
      default:
        return '';
    }
  }

  /// Moves direct HTTP/HLS/MP4 streams ahead of torrents. Used when TorrServer
  /// is unavailable (standalone embedded Hub), so the first playable option
  /// does not fail with a TorrServer error.
  static List<StreamOption> prioritizeOnlineStreams(List<StreamOption> items) {
    final online = <StreamOption>[];
    final torrents = <StreamOption>[];
    for (final item in items) {
      if (item.isTorrent) {
        torrents.add(item);
      } else {
        online.add(item);
      }
    }
    if (online.isEmpty || torrents.isEmpty) {
      return List<StreamOption>.unmodifiable(items);
    }
    return List<StreamOption>.unmodifiable([...online, ...torrents]);
  }

  /// Moves streams matching [preferredQuality] to the front, preserving the
  /// backend score order inside both groups.
  static List<StreamOption> prioritizeStreamsByQuality(
    List<StreamOption> items,
    String preferredQuality,
  ) {
    final need = preferredQuality.trim().toLowerCase();
    if (need.isEmpty) return List<StreamOption>.unmodifiable(items);
    bool matches(String quality) {
      final q = quality.trim().toLowerCase();
      if (q == need) return true;
      if (need == '4k') return q.startsWith('4k');
      return false;
    }

    final matched = <StreamOption>[];
    final rest = <StreamOption>[];
    for (final item in items) {
      if (matches(item.quality)) {
        matched.add(item);
      } else {
        rest.add(item);
      }
    }
    if (matched.isEmpty) return List<StreamOption>.unmodifiable(items);
    return List<StreamOption>.unmodifiable([...matched, ...rest]);
  }

  void closeCard() {
    if (_disposed) return;
    _resolveSeq++;
    _similarSeq++;
    _cancelStreamsTopUp();
    selectedCard = null;
    selectedSeason = 0;
    selectedEpisode = 0;
    streams = const [];
    streamsPartial = false;
    resolving = false;
    streamError = null;
    related = const [];
    relatedLoading = false;
    relatedError = null;
    activeStreamUrl = null;
    activeStreamProvider = null;
    activeStreamOptionTitle = null;
    activeStreamIsTorrent = false;
    notifyListeners();
  }

  Future<void> openStream(StreamOption option, {String? deviceClass}) async {
    streamError = null;
    if (option.isTorrent) {
      final magnet = option.magnetUri?.trim() ?? '';
      if (magnet.isEmpty) {
        streamError = 'В потоке отсутствует magnet-ссылка';
        notifyListeners();
        return;
      }
      if (!connected) {
        streamError = 'Сначала настройте подключение к Hub';
        notifyListeners();
        return;
      }
      streaming = true;
      notifyListeners();
      try {
        final result = await api.torrentStream(
          _hub.settings,
          magnetUri: magnet,
          deviceClass: deviceClass ?? defaultDeviceClass(),
        );
        activeStreamUrl = result.streamUrl;
        activeStreamProvider = option.providerName;
        activeStreamOptionTitle = option.title;
        activeStreamIsTorrent = true;
      } on HubApiException catch (e) {
        streamError = e.message;
      } catch (e) {
        streamError = 'Не удалось запустить торрент: $e';
      } finally {
        streaming = false;
        notifyListeners();
      }
      return;
    }
    if (option.isDirectHttp) {
      activeStreamUrl = option.playUrl;
      activeStreamProvider = option.providerName;
      activeStreamOptionTitle = option.title;
      activeStreamIsTorrent = false;
      streamError = null;
      notifyListeners();
      return;
    }
    streamError = 'Источник не вернул воспроизводимый URL';
    notifyListeners();
  }

  static String defaultDeviceClass() {
    if (AppConfig.isTvVariant) return 'tv';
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

  bool _disposed = false;

  @override
  void dispose() {
    _disposed = true;
    _cancelStreamsTopUp();
    _hub.removeListener(_onHubChanged);
    super.dispose();
  }
}
