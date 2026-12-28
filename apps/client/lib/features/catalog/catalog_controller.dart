import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../../api/omni_hub_client.dart';
import '../../core/app_config.dart';
import '../localization/localization_controller.dart';

/// State controller for catalog browsing, search and stream resolution.
class CatalogController extends ChangeNotifier {
  CatalogController({
    required this.api,
    required LocalizationController hub,
    String initialProfileType = 'standard',
  }) : _hub = hub,
       profileType = initialProfileType == 'kids' ? 'kids' : 'standard' {
    _lastBase = hub.settings.baseUrl;
    _lastToken = hub.settings.token;
    _hub.addListener(_onHubChanged);
  }

  final OmniHubClient api;
  final LocalizationController _hub;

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

  bool streaming = false;
  String? activeStreamUrl;
  String? activeStreamProvider;
  String? activeStreamOptionTitle;
  bool activeStreamIsTorrent = false;

  int _homeSeq = 0;
  int _searchSeq = 0;
  int _resolveSeq = 0;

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
    resolving = true;
    activeStreamUrl = null;
    activeStreamProvider = null;
    activeStreamOptionTitle = null;
    activeStreamIsTorrent = false;
    final seq = ++_resolveSeq;
    notifyListeners();
    if (!connected) {
      resolving = false;
      streamError = 'Сначала настройте подключение к Hub';
      notifyListeners();
      return;
    }
    final request = ResolveRequest(
      mediaId: card.id,
      title: card.title,
      originalTitle: card.originalTitle,
      imdbId: card.imdbId,
      category: card.category,
      profileType: profileType,
      year: card.year,
      season: season,
      episode: episode,
      sourceUrl: card.sourceUrl,
    );
    try {
      final result = await api.resolveStreams(_hub.settings, request);
      if (seq != _resolveSeq) return;
      streams = result;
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

  void closeCard() {
    _resolveSeq++;
    selectedCard = null;
    selectedSeason = 0;
    selectedEpisode = 0;
    streams = const [];
    resolving = false;
    streamError = null;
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
