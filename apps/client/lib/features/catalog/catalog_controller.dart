import 'dart:async';

import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../../core/app_config.dart';
import '../localization/localization_controller.dart';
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
    if (connected) {
      loadHome();
      if (searchQuery.trim().isNotEmpty) search(searchQuery);
    } else {
      _homeSeq++;
      _searchSeq++;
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
    _invalidateSimilarCache();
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
      if (seq == _homeSeq) error = e.message;
    } catch (e) {
      if (seq == _homeSeq) error = 'Не удалось загрузить каталог: $e';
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
    try {
      final results = await Future.wait<Object>([
        api.resolveStreams(_hub.settings, request),
        api.isTorrentServerAvailable(_hub.settings),
      ], eagerError: true);
      if (seq != _resolveSeq) return;
      final resolved = results[0] as List<StreamOption>;
      final torrentServerReady = results[1] as bool;
      final preferred = prefs.preferredQuality.trim().isNotEmpty
          ? prefs.preferredQuality
          : defaultPreferredQuality(defaultTargetPlatform, isWeb: kIsWeb);
      var ordered = prioritizeStreamsByQuality(resolved, preferred);
      if (!torrentServerReady) {
        ordered = prioritizeOnlineStreams(ordered);
      }
      streams = ordered;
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
  }

  void _invalidateSimilarCache() {
    _similarCache.clear();
    _similarCacheEpoch++;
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
    _resolveSeq++;
    _similarSeq++;
    selectedCard = null;
    selectedSeason = 0;
    selectedEpisode = 0;
    streams = const [];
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

  @override
  void dispose() {
    _hub.removeListener(_onHubChanged);
    super.dispose();
  }
}
