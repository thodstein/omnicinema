import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../api/omni_hub_client.dart' show HubApiException;
import '../core/app_config.dart';
import '../data/app_database.dart' show Bookmark, WatchProgressData;
import '../data/library_repository.dart';
import '../features/catalog/card_source.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/smart_downloads.dart';
import '../features/localization/localization_api.dart';
import '../features/localization/localization_controller.dart';
import '../features/localization/localization_screen.dart';
import '../features/localization/text_translation.dart';
import '../features/player/playback_backend.dart' show formatPlaybackTime;
import '../features/player/player_controller.dart';
import '../features/player/player_opener.dart';
import '../features/profiles/profile_controller.dart';
import '../features/settings/translation_preferences.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'detail/detail_backdrop.dart';
import 'detail/detail_collection_sheet.dart';
import 'detail/detail_episodes_section.dart';
import 'detail/detail_streams_section.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';

const Set<String> _seriesTypes = <String>{
  'series',
  'dorama',
  'anime',
  'ai_series',
};

/// Opens the redesigned media detail screen for [card].
///
/// Все зависимости опциональны, кроме [catalog]: без библиотеки экран
/// работает без избранного/статусов, без локализации — без перевода и
/// RU-локализации, без загрузок — без офлайн-действий.
Future<void> openMediaDetail(
  BuildContext context, {
  required MediaCard card,
  required CatalogController catalog,
  LibraryRepository? library,
  LocalizationController? localization,
  DownloadManager? downloads,
  ProfileController? profiles,
  PlayerOpener? playerOpener,
  SmartDownloadService? smartDownloads,
  TranslationPreferencesStore? translationPreferences,
  int season = 0,
  int episode = 0,
}) => Navigator.of(context).push(
  MaterialPageRoute<void>(
    builder: (_) => MediaDetailScreen(
      card: card,
      catalog: catalog,
      library: library,
      localization: localization,
      downloads: downloads,
      profiles: profiles,
      playerOpener: playerOpener,
      smartDownloads: smartDownloads,
      translationPreferences: translationPreferences,
      initialSeason: season,
      initialEpisode: episode,
    ),
  ),
);

/// Full-screen media detail page: parallax backdrop hero, overview with
/// expand/translation, action row, seasons/episodes, streams with filters,
/// collections picker, RU-localization entry point and related titles.
///
/// Адаптировано из moonfin `lib/ui/screens/detail/item_detail_screen.dart`,
/// `lib/ui/screens/detail/nouveau/hero/nouveau_hero.dart`,
/// `lib/ui/screens/detail/item_detail/detail_action_buttons.dart`; fladder
/// `lib/screens/details_screens/movie_detail_screen.dart`,
/// `lib/screens/details_screens/series_detail_screen.dart`; kazumi
/// `lib/pages/info/info_page.dart`; plezy
/// `lib/screens/media_detail_screen.dart`; stremio-web
/// `src/components/ContinueWatchingItem` (progress fraction)
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class MediaDetailScreen extends StatefulWidget {
  const MediaDetailScreen({
    super.key,
    required this.card,
    required this.catalog,
    this.library,
    this.localization,
    this.downloads,
    this.profiles,
    this.playerOpener,
    this.smartDownloads,
    this.translationPreferences,
    this.initialSeason = 0,
    this.initialEpisode = 0,
  });

  final MediaCard card;
  final CatalogController catalog;
  final LibraryRepository? library;
  final LocalizationController? localization;
  final DownloadManager? downloads;
  final ProfileController? profiles;
  final PlayerOpener? playerOpener;
  final SmartDownloadService? smartDownloads;
  final TranslationPreferencesStore? translationPreferences;
  final int initialSeason;
  final int initialEpisode;

  @override
  State<MediaDetailScreen> createState() => _MediaDetailScreenState();
}

class _MediaDetailScreenState extends State<MediaDetailScreen> {
  final ScrollController _scroll = ScrollController();
  final GlobalKey _heroContentKey = GlobalKey(
    debugLabel: 'detail-hero-content',
  );
  bool _scrolled = false;
  double _heroContentHeight = 0;

  // Effective season/episode (0/0 for movies).
  int _season = 0;
  int _episode = 0;

  // Library state.
  bool _bookmarked = false;
  bool _inWatchlist = false;
  bool _bookmarkBusy = false;
  String _status = LibraryRepository.statusNone;
  int _progressPositionMs = 0;
  int _librarySeq = 0;

  // Translation state (catalog text translation via Hub).
  bool _translating = false;
  String? _translationError;
  String? _translatedTitle;
  String? _translatedOverview;
  bool _showTranslation = false;
  bool _translationRequested = false;
  TranslationPreferencesStore? _fallbackTranslationPrefs;

  // Overview expansion.
  bool _overviewExpanded = false;

  // Streams/related state comes from CatalogController; these track actions.
  String _streamFilter = 'all';
  PlayerOpener? _ownedOpener;
  Future<void>? _resolveFuture;
  int _resolveGen = 0;
  bool _playBusy = false;
  bool _downloadBusy = false;

  // Seasons/episodes.
  List<MediaSeason> _seasons = const <MediaSeason>[];
  List<MediaEpisode> _episodes = const <MediaEpisode>[];
  Map<String, WatchProgressData> _episodeProgress =
      const <String, WatchProgressData>{};
  bool _loadingSeasons = false;
  bool _loadingEpisodes = false;
  String? _episodesError;
  int _seasonLoadSeq = 0;
  Set<String> _downloadingEpisodes = <String>{};
  bool _nextDownloadBusy = false;

  // Trailers/videos.
  List<MediaVideo> _videos = const <MediaVideo>[];
  bool _videosLoading = false;
  bool _videosError = false;

  bool get _isSeries => _seriesTypes.contains(widget.card.mediaType);

  bool get _kidsMode =>
      (widget.profiles?.isKids ?? false) ||
      widget.catalog.profileType == 'kids';

  bool get _ownsSelection => widget.catalog.selectedCard?.id == widget.card.id;

  bool get _canTranslate =>
      widget.localization != null &&
      (needsRussianTranslation(widget.card.title) ||
          needsRussianTranslation(widget.card.overview));

  String get _currentEpisodeKey =>
      (_isSeries && _season > 0 && _episode > 0) ? 's${_season}e$_episode' : '';

  TranslationPreferencesStore get _translationPrefs =>
      widget.translationPreferences ??
      (_fallbackTranslationPrefs ??= MemoryTranslationPreferencesStore());

  PlayerOpener get _opener =>
      widget.playerOpener ??
      (_ownedOpener ??= PlayerOpener(
        catalog: widget.catalog,
        localization: widget.localization,
        library: widget.library,
        onMessage: _showSnack,
      ));

  @override
  void initState() {
    super.initState();
    final isSeries = _seriesTypes.contains(widget.card.mediaType);
    if (isSeries) {
      _season = widget.initialSeason > 0 ? widget.initialSeason : 1;
      _episode = widget.initialEpisode > 0 ? widget.initialEpisode : 1;
    }
    _scroll.addListener(_onScroll);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _measureHeroContent();
      // Resolve after the first frame: the catalog notifies its listeners and
      // mutating it during build (e.g. when pushed on top of another catalog
      // screen) would mark ancestors dirty mid-build.
      unawaited(_resolveCard());
    });
    unawaited(_loadLibraryState());
    unawaited(_initTranslation());
    if (isSeries) {
      unawaited(_loadSeasonsList());
      unawaited(_loadEpisodesFor(_season));
    }
    if (!_kidsMode && widget.catalog.connected) {
      unawaited(_loadVideos());
    }
  }

  @override
  void dispose() {
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    final catalog = widget.catalog;
    if (catalog.selectedCard?.id == widget.card.id) {
      catalog.closeCard();
    }
    super.dispose();
  }

  void _onScroll() {
    final scrolled = _scroll.hasClients && _scroll.offset > 28;
    if (scrolled != _scrolled) {
      setState(() => _scrolled = scrolled);
    }
  }

  void _measureHeroContent() {
    if (!mounted) return;
    final render = _heroContentKey.currentContext?.findRenderObject();
    if (render is! RenderBox || !render.hasSize) return;
    final height = render.size.height;
    if ((height - _heroContentHeight).abs() > 0.5) {
      setState(() => _heroContentHeight = height);
    }
  }

  bool _onHeroSizeChanged(SizeChangedLayoutNotification notification) {
    WidgetsBinding.instance.addPostFrameCallback((_) => _measureHeroContent());
    return true;
  }

  // ------------------------------------------------------------- resolution

  Future<void> _resolveCard() async {
    final gen = ++_resolveGen;
    final future = widget.catalog.resolveCard(
      widget.card,
      season: _season,
      episode: _episode,
    );
    _resolveFuture = future;
    try {
      await future;
    } catch (_) {
      // resolveCard maps failures into streamError.
    } finally {
      if (gen == _resolveGen) {
        _resolveFuture = null;
        if (mounted) setState(() {});
      }
    }
    if (mounted && gen == _resolveGen) {
      unawaited(_refreshCurrentProgress());
    }
  }

  String _hubErrorText(Object error, String fallback) {
    if (error is HubApiException) return error.message;
    return fallback;
  }

  // ------------------------------------------------------------ library state

  Future<void> _loadLibraryState() async {
    final library = widget.library;
    final profile = widget.catalog.profileType;
    final seq = ++_librarySeq;
    if (library == null) {
      if (mounted) {
        setState(() {
          _bookmarked = false;
          _inWatchlist = false;
          _status = LibraryRepository.statusNone;
          _progressPositionMs = 0;
        });
      }
      return;
    }
    try {
      final results = await Future.wait<Object?>(<Future<Object?>>[
        library.isBookmarked(
          profile,
          widget.card.id,
          listType: LibraryRepository.listFavorite,
        ),
        library.isBookmarked(
          profile,
          widget.card.id,
          listType: LibraryRepository.listWatchlist,
        ),
        library.getBookmark(profile, widget.card.id),
        library.getProgress(
          profile,
          widget.card.id,
          episodeKey: _currentEpisodeKey,
        ),
      ]);
      if (!mounted || seq != _librarySeq) return;
      setState(() {
        _bookmarked = results[0] == true;
        _inWatchlist = results[1] == true;
        _status =
            (results[2] as Bookmark?)?.status ?? LibraryRepository.statusNone;
        _progressPositionMs =
            (results[3] as WatchProgressData?)?.positionMs ?? 0;
      });
    } catch (_) {
      // Local storage errors never block the card.
    }
  }

  Future<void> _refreshCurrentProgress() async {
    final library = widget.library;
    if (library == null) return;
    final seq = _librarySeq;
    try {
      final progress = await library.getProgress(
        widget.catalog.profileType,
        widget.card.id,
        episodeKey: _currentEpisodeKey,
      );
      if (!mounted || seq != _librarySeq) return;
      setState(() => _progressPositionMs = progress?.positionMs ?? 0);
    } catch (_) {
      // Ignore local storage errors.
    }
  }

  Future<void> _reloadAfterPlayer() async {
    await _loadLibraryState();
    if (!mounted) return;
    if (_isSeries && _episodes.isNotEmpty) {
      await _reloadEpisodeProgress(_episodes);
    }
  }

  Future<void> _reloadEpisodeProgress(List<MediaEpisode> episodes) async {
    final library = widget.library;
    if (library == null) {
      if (mounted) {
        setState(() => _episodeProgress = const <String, WatchProgressData>{});
      }
      return;
    }
    final profile = widget.catalog.profileType;
    final fallbackSeason = _season;
    final entries = await Future.wait<MapEntry<String, WatchProgressData?>>(
      episodes.map((episode) async {
        final season = episode.seasonNumber > 0
            ? episode.seasonNumber
            : fallbackSeason;
        final key = MediaDetailEpisodesSection.episodeKey(
          season,
          episode.episodeNumber,
        );
        try {
          final progress = await library.getProgress(
            profile,
            widget.card.id,
            episodeKey: key,
          );
          return MapEntry<String, WatchProgressData?>(key, progress);
        } catch (_) {
          return MapEntry<String, WatchProgressData?>(key, null);
        }
      }),
    );
    if (!mounted) return;
    setState(() {
      _episodeProgress = <String, WatchProgressData>{
        for (final entry in entries)
          if (entry.value != null) entry.key: entry.value!,
      };
    });
  }

  Future<void> _toggleBookmark(
    MediaCard card, {
    String listType = LibraryRepository.listFavorite,
  }) async {
    final library = widget.library;
    if (library == null || _bookmarkBusy) return;
    setState(() => _bookmarkBusy = true);
    final isFavorite = listType == LibraryRepository.listFavorite;
    final profile = widget.catalog.profileType;
    try {
      final added = await library.toggleBookmark(
        profileType: profile,
        mediaId: card.id,
        title: card.title,
        mediaType: card.mediaType,
        posterUrl: card.posterUrl,
        category: card.category,
        imdbId: card.imdbId,
        year: card.year,
        listType: listType,
      );
      if (!mounted) return;
      setState(() {
        if (isFavorite) {
          _bookmarked = added;
          if (added) _inWatchlist = false;
        } else {
          _inWatchlist = added;
          if (added) _bookmarked = false;
        }
      });
      final addedText = isFavorite
          ? 'Добавлено в избранное'
          : 'Добавлено в «Смотреть позже»';
      final removedText = isFavorite
          ? 'Удалено из избранного'
          : 'Удалено из «Смотреть позже»';
      _showSnack(added ? addedText : removedText);
    } catch (e) {
      _showSnack('Не удалось изменить список: $e');
    } finally {
      if (mounted) setState(() => _bookmarkBusy = false);
    }
  }

  Future<void> _setStatus(MediaCard card, String status) async {
    final library = widget.library;
    if (library == null || _bookmarkBusy) return;
    final profile = widget.catalog.profileType;
    final next = _status == status ? LibraryRepository.statusNone : status;
    setState(() => _bookmarkBusy = true);
    try {
      await library.setBookmarkStatus(
        profile,
        card.id,
        next,
        title: card.title,
        mediaType: card.mediaType,
        posterUrl: card.posterUrl,
        category: card.category,
        imdbId: card.imdbId,
        year: card.year,
      );
      if (!mounted) return;
      final bookmark = await library.getBookmark(profile, card.id);
      if (!mounted) return;
      setState(() {
        _status = bookmark?.status ?? next;
        if (bookmark != null) {
          _bookmarked = bookmark.listType == LibraryRepository.listFavorite;
          _inWatchlist = bookmark.listType == LibraryRepository.listWatchlist;
        }
      });
      final label = next == LibraryRepository.statusNone
          ? 'Статус сброшен'
          : 'Статус: ${LibraryRepository.statusLabel(next)}';
      _showSnack(label);
    } catch (e) {
      _showSnack('Не удалось изменить статус: $e');
    } finally {
      if (mounted) setState(() => _bookmarkBusy = false);
    }
  }

  // ------------------------------------------------------------ translation

  Future<void> _initTranslation() async {
    final loc = widget.localization;
    if (loc == null) return;
    if (!needsRussianTranslation(widget.card.title) &&
        !needsRussianTranslation(widget.card.overview)) {
      return;
    }
    TranslationPreferences prefs;
    try {
      prefs = await _translationPrefs.load();
    } catch (_) {
      return;
    }
    if (!mounted || !prefs.autoTranslate) return;
    if (!loc.settings.hasConnection) return;
    unawaited(_translate(auto: true));
  }

  Future<void> _translate({required bool auto}) async {
    if (_translating || _translationRequested) return;
    final loc = widget.localization;
    if (loc == null) return;
    final title = widget.card.title.trim();
    final overview = widget.card.overview.trim();
    final needTitle = needsRussianTranslation(title);
    final needOverview = needsRussianTranslation(overview);
    if (!needTitle && !needOverview) return;
    if (!loc.settings.hasConnection) {
      if (auto) return;
      setState(() {
        _translationError =
            'Не удалось перевести: не настроено подключение к Hub';
      });
      return;
    }
    _translationRequested = true;
    setState(() {
      _translating = true;
      _translationError = null;
    });
    String? translatedTitle;
    String? translatedOverview;
    try {
      final settings = loc.settings;
      if (needTitle) {
        translatedTitle = (await loc.api.translateText(settings, title)).trim();
      }
      if (needOverview) {
        translatedOverview = (await loc.api.translateText(
          settings,
          overview,
        )).trim();
      }
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = null;
        if (translatedTitle != null && translatedTitle.isNotEmpty) {
          _translatedTitle = translatedTitle;
        }
        if (translatedOverview != null && translatedOverview.isNotEmpty) {
          _translatedOverview = translatedOverview;
        }
        _showTranslation =
            _translatedTitle != null || _translatedOverview != null;
      });
    } on LocalizationApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = auto
            ? null
            : (error.message.trim().isEmpty
                  ? 'Не удалось перевести текст'
                  : error.message);
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _translating = false;
        _translationError = auto ? null : 'Не удалось перевести текст';
      });
    } finally {
      _translationRequested = false;
    }
  }

  // -------------------------------------------------------------- seasons

  Future<void> _loadSeasonsList() async {
    if (_loadingSeasons) return;
    setState(() {
      _loadingSeasons = true;
      _episodesError = null;
    });
    try {
      final list = await widget.catalog.loadSeasons(widget.card);
      if (!mounted) return;
      setState(() {
        _seasons = list;
        _loadingSeasons = false;
      });
      if (list.isNotEmpty && !list.any((s) => s.seasonNumber == _season)) {
        final first = list.first.seasonNumber;
        if (first > 0 && first != _season) {
          await _selectSeason(first);
        }
      }
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadingSeasons = false;
        _episodesError = _hubErrorText(
          e,
          'Не удалось загрузить сезоны и серии',
        );
      });
    }
  }

  Future<void> _loadEpisodesFor(int season) async {
    final seq = ++_seasonLoadSeq;
    setState(() {
      _loadingEpisodes = true;
      _episodesError = null;
    });
    try {
      final list = await widget.catalog.loadSeasons(
        widget.card,
        season: season,
      );
      if (!mounted || seq != _seasonLoadSeq) return;
      MediaSeason? match;
      for (final item in list) {
        if (item.seasonNumber == season) {
          match = item;
          break;
        }
      }
      final episodes = match?.episodes ?? const <MediaEpisode>[];
      setState(() {
        _loadingEpisodes = false;
        _episodes = episodes;
        if (_seasons.isEmpty && list.isNotEmpty) {
          _seasons = list;
        }
      });
      unawaited(_reloadEpisodeProgress(episodes));
    } catch (e) {
      if (!mounted || seq != _seasonLoadSeq) return;
      setState(() {
        _loadingEpisodes = false;
        _episodesError = _hubErrorText(e, 'Не удалось загрузить серии');
      });
    }
  }

  void _retryEpisodes() {
    setState(() => _episodesError = null);
    unawaited(_loadSeasonsList());
    unawaited(_loadEpisodesFor(_season));
  }

  Future<void> _selectSeason(int season) async {
    if (season <= 0) return;
    setState(() {
      _season = season;
      _episode = 1;
      _episodes = const <MediaEpisode>[];
      _episodesError = null;
    });
    await _loadEpisodesFor(season);
    if (!mounted) return;
    if (_episodes.isNotEmpty &&
        !_episodes.any((e) => e.episodeNumber == _episode)) {
      setState(() => _episode = _episodes.first.episodeNumber);
    }
    await _resolveCard();
    if (mounted) await _loadLibraryState();
  }

  Future<void> _selectEpisode(MediaEpisode episode) async {
    final season = episode.seasonNumber > 0 ? episode.seasonNumber : _season;
    final number = episode.episodeNumber;
    if (number <= 0) return;
    final changed = season != _season || number != _episode;
    if (season != _season) {
      setState(() {
        _season = season;
        _episode = number;
        _episodes = const <MediaEpisode>[];
        _episodesError = null;
      });
      await _loadEpisodesFor(season);
      if (!mounted) return;
    } else if (number != _episode) {
      setState(() => _episode = number);
    }
    if (changed || !_ownsSelection) {
      await _resolveCard();
    } else if (mounted) {
      await _refreshCurrentProgress();
    }
    if (mounted) await _loadLibraryState();
  }

  Future<void> _downloadNextEpisode() async {
    final smart = widget.smartDownloads;
    if (smart == null || _nextDownloadBusy) return;
    setState(() => _nextDownloadBusy = true);
    try {
      final outcome = await smart.enqueueNextEpisode(
        card: widget.card,
        season: _season,
        episode: _episode,
        profileType: widget.catalog.profileType,
      );
      if (mounted) _showSnack(outcome.message);
    } catch (e) {
      if (mounted) _showSnack('Не удалось запустить загрузку: $e');
    } finally {
      if (mounted) setState(() => _nextDownloadBusy = false);
    }
  }

  // ---------------------------------------------------------------- trailers

  Future<void> _loadVideos({bool force = false}) async {
    if (_kidsMode || _videosLoading) return;
    setState(() {
      _videosLoading = true;
      _videosError = false;
    });
    try {
      final list = await widget.catalog.loadVideos(widget.card, force: force);
      if (!mounted) return;
      setState(() {
        _videos = list;
        _videosLoading = false;
        _videosError = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _videosLoading = false;
        _videosError = true;
      });
    }
  }

  Future<void> _openTrailerPicker() async {
    if (_videos.isEmpty) return;
    if (_videos.length == 1) {
      await _playVideo(_videos.first);
      return;
    }
    final videos = List<MediaVideo>.of(_videos);
    final selected = await showModalBottomSheet<MediaVideo>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) {
        final theme = Theme.of(sheetContext);
        return SafeArea(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 0, 20, 8),
                child: Text(
                  'Трейлеры и видео',
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 360),
                child: ListView(
                  shrinkWrap: true,
                  padding: const EdgeInsets.only(bottom: 12),
                  children: <Widget>[
                    for (var i = 0; i < videos.length; i++)
                      _TrailerTile(
                        key: ValueKey<String>('detail-trailer-option-$i'),
                        video: videos[i],
                        index: i,
                        onTap: () => Navigator.of(sheetContext).pop(videos[i]),
                      ),
                  ],
                ),
              ),
            ],
          ),
        );
      },
    );
    if (selected != null && mounted) {
      await _playVideo(selected);
    }
  }

  Future<void> _playVideo(MediaVideo video) async {
    final request = await widget.catalog.trailerRequest(widget.card, video);
    if (!mounted) return;
    if (request == null) {
      _showSnack('Трейлер недоступен');
      return;
    }
    await _openPlayer(request);
  }

  // ---------------------------------------------------------------- playback

  PlaybackRequest _playbackRequest({
    required List<PlayableSource> sources,
    int initialIndex = 0,
  }) {
    final isEpisode = _isSeries && _season > 0 && _episode > 0;
    return PlaybackRequest(
      card: widget.card,
      sources: sources,
      initialIndex: initialIndex,
      season: isEpisode ? _season : 0,
      episode: isEpisode ? _episode : 0,
      profileType: widget.catalog.profileType,
    );
  }

  Future<void> _openPlayer(PlaybackRequest request) async {
    final opener = _opener;
    await opener.open(context, request);
    if (!mounted) return;
    await _reloadAfterPlayer();
  }

  Future<void> _playPrimary() async {
    if (_playBusy) return;
    setState(() => _playBusy = true);
    try {
      final catalog = widget.catalog;
      if (!_ownsSelection) {
        await _resolveCard();
      } else if (catalog.resolving) {
        final pending = _resolveFuture;
        if (pending != null) {
          await pending;
        } else {
          _showSnack('Потоки ещё подбираются…');
          return;
        }
      }
      if (!mounted) return;
      if (!_ownsSelection) {
        await _resolveCard();
        if (!mounted) return;
      }
      final streams = widget.catalog.streams;
      if (streams.isEmpty) {
        _showSnack(widget.catalog.streamError ?? 'Потоки не найдены');
        return;
      }
      final sources = streams
          .map(PlayableSource.fromStreamOption)
          .toList(growable: false);
      var index = sources.indexWhere((source) => source.canPlay);
      if (index < 0) index = 0;
      await _openPlayer(
        _playbackRequest(sources: sources, initialIndex: index),
      );
    } finally {
      if (mounted) setState(() => _playBusy = false);
    }
  }

  Future<void> _playStream(int index) async {
    final streams = _ownsSelection
        ? widget.catalog.streams
        : const <StreamOption>[];
    if (index < 0 || index >= streams.length) return;
    final sources = streams
        .map(PlayableSource.fromStreamOption)
        .toList(growable: false);
    if (!sources[index].canPlay) {
      _showSnack('Источник не вернул воспроизводимый URL');
      return;
    }
    await _openPlayer(_playbackRequest(sources: sources, initialIndex: index));
  }

  // --------------------------------------------------------------- downloads

  String? _episodeLabel([int? season, int? episode]) {
    if (!_isSeries) return null;
    final s = season ?? _season;
    final e = episode ?? _episode;
    if (s <= 0 || e <= 0) return null;
    return 'S${s}E$e';
  }

  int _bestDownloadIndex(List<StreamOption> streams) {
    for (var i = 0; i < streams.length; i++) {
      if (streams[i].isDirectHttp) return i;
    }
    for (var i = 0; i < streams.length; i++) {
      final option = streams[i];
      if (option.isTorrent && (option.magnetUri?.trim().isNotEmpty ?? false)) {
        return i;
      }
    }
    return -1;
  }

  Future<void> _downloadStream(
    MediaCard card,
    StreamOption option, {
    String? episodeLabel,
  }) async {
    final manager = widget.downloads;
    if (manager == null || !manager.supported) {
      _showSnack('Офлайн-загрузки недоступны на этом устройстве');
      return;
    }
    final catalog = widget.catalog;
    final loc = widget.localization;
    String? url;
    if (option.isTorrent) {
      final magnet = option.magnetUri?.trim() ?? '';
      if (magnet.isEmpty) {
        _showSnack('В потоке отсутствует magnet-ссылка');
        return;
      }
      if (loc == null) {
        _showSnack(
          'Не удалось подготовить загрузку: не настроено подключение к Hub',
        );
        return;
      }
      _showSnack('Получение ссылки TorrServer для скачивания…');
      try {
        final resolved = await catalog.api.torrentStream(
          loc.settings,
          magnetUri: magnet,
          deviceClass: PlayerController.defaultDeviceClass(),
        );
        url = resolved.streamUrl;
      } on HubApiException catch (e) {
        _showSnack('Не удалось подготовить загрузку: ${e.message}');
        return;
      } catch (e) {
        _showSnack('Не удалось подготовить загрузку: $e');
        return;
      }
    } else if (option.isDirectHttp) {
      url = option.playUrl;
    } else {
      _showSnack('Источник не вернул ссылку для скачивания');
      return;
    }
    if (url.trim().isEmpty) {
      _showSnack('Источник не вернул ссылку для скачивания');
      return;
    }
    final quality = option.quality.trim();
    final label = episodeLabel?.trim() ?? '';
    final baseTitle = label.isNotEmpty ? '${card.title} — $label' : card.title;
    final title = quality.isNotEmpty ? '$baseTitle ($quality)' : baseTitle;
    try {
      final task = await manager.enqueue(
        mediaId: card.id,
        title: title,
        url: url,
        posterUrl: card.posterUrl,
        sourceLabel: <String>[
          option.providerName.trim(),
          quality,
        ].where((e) => e.isNotEmpty).join(' '),
        profileType: catalog.profileType,
      );
      if (task != null) {
        _showSnack(manager.message ?? 'Загрузка добавлена в очередь');
      } else {
        _showSnack(manager.error ?? 'Не удалось добавить загрузку');
      }
    } catch (e) {
      _showSnack('Не удалось добавить загрузку: $e');
    }
  }

  Future<void> _downloadFirstStream() async {
    if (_downloadBusy) return;
    final streams = _ownsSelection
        ? widget.catalog.streams
        : const <StreamOption>[];
    if (streams.isEmpty) {
      _showSnack('Потоки не найдены');
      return;
    }
    final index = _bestDownloadIndex(streams);
    if (index < 0) {
      _showSnack('Источник не вернул ссылку для скачивания');
      return;
    }
    setState(() => _downloadBusy = true);
    try {
      await _downloadStream(
        widget.card,
        streams[index],
        episodeLabel: _episodeLabel(),
      );
    } finally {
      if (mounted) setState(() => _downloadBusy = false);
    }
  }

  Future<void> _downloadEpisode(MediaEpisode episode) async {
    final manager = widget.downloads;
    if (manager == null || !manager.supported) {
      _showSnack('Офлайн-загрузки недоступны на этом устройстве');
      return;
    }
    final season = episode.seasonNumber > 0 ? episode.seasonNumber : _season;
    final number = episode.episodeNumber;
    if (number <= 0) return;
    final key = MediaDetailEpisodesSection.episodeKey(season, number);
    if (_downloadingEpisodes.contains(key)) return;
    setState(() {
      _downloadingEpisodes = <String>{..._downloadingEpisodes, key};
    });
    try {
      if (season != _season || number != _episode) {
        setState(() {
          _season = season;
          _episode = number;
        });
      }
      await _resolveCard();
      if (!mounted) return;
      final streams = _ownsSelection
          ? widget.catalog.streams
          : const <StreamOption>[];
      if (streams.isEmpty) {
        _showSnack(widget.catalog.streamError ?? 'Потоки не найдены');
        return;
      }
      final index = _bestDownloadIndex(streams);
      if (index < 0) {
        _showSnack('Источник не вернул ссылку для скачивания');
        return;
      }
      await _downloadStream(
        widget.card,
        streams[index],
        episodeLabel: 'S${season}E$number',
      );
      if (mounted) await _loadLibraryState();
    } finally {
      if (mounted) {
        setState(() {
          _downloadingEpisodes = <String>{..._downloadingEpisodes}..remove(key);
        });
      }
    }
  }

  Future<void> _copyStream(int index) async {
    final streams = _ownsSelection
        ? widget.catalog.streams
        : const <StreamOption>[];
    if (index < 0 || index >= streams.length) return;
    final option = streams[index];
    final value = (option.magnetUri?.trim().isNotEmpty ?? false)
        ? option.magnetUri!.trim()
        : option.playUrl.trim();
    if (value.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: value));
    if (!mounted) return;
    _showSnack('Ссылка на поток скопирована');
  }

  // ------------------------------------------------------------ navigation

  Future<void> _openCollectionPicker() async {
    final library = widget.library;
    if (library == null) return;
    await showMediaDetailCollectionPicker(
      context,
      library: library,
      profileType: widget.catalog.profileType,
      card: widget.card,
    );
  }

  Future<void> _openLocalization() async {
    final loc = widget.localization;
    if (loc == null) return;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => LocalizationScreen(
          controller: loc,
          initialImdbId: widget.card.localizationImdbId,
          initialTitle: widget.card.title,
          initialYear: widget.card.year > 0 ? '${widget.card.year}' : '',
        ),
      ),
    );
  }

  Future<void> _openRelated(MediaCard next) async {
    await openMediaDetail(
      context,
      card: next,
      catalog: widget.catalog,
      library: widget.library,
      localization: widget.localization,
      downloads: widget.downloads,
      profiles: widget.profiles,
      playerOpener: widget.playerOpener,
      smartDownloads: widget.smartDownloads,
      translationPreferences: widget.translationPreferences,
    );
    if (!mounted) return;
    await _resolveCard();
    if (!mounted) return;
    await _reloadAfterPlayer();
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  // ---------------------------------------------------------------- build

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final size = MediaQuery.sizeOf(context);
    final width = size.width;
    final isTv = AppConfig.isTvVariant;
    final largeCards = isTv;
    final compact = width < OmniBreakpoints.compact;
    final overArtwork = widget.card.hasBackdrop || widget.card.hasPoster;
    final appBarExtent = kToolbarHeight + MediaQuery.paddingOf(context).top;
    final double heroMinHeight;
    if (isTv) {
      heroMinHeight = math.max(520.0, size.height * 0.60);
    } else if (width >= 900) {
      heroMinHeight = math.max(420.0, size.height * 0.58);
    } else {
      heroMinHeight = math.max(260.0, size.height * 0.56);
    }
    final heroHeight = _heroContentHeight > 0
        ? _heroContentHeight
        : heroMinHeight;
    final backdropHeight = appBarExtent + heroHeight;
    return Scaffold(
      backgroundColor: theme.scaffoldBackgroundColor,
      extendBodyBehindAppBar: true,
      body: OmniAmbientBackground(
        child: Stack(
          fit: StackFit.expand,
          children: <Widget>[
            Positioned(
              top: 0,
              left: 0,
              right: 0,
              height: backdropHeight,
              child: DetailBackdrop(
                card: widget.card,
                controller: _scroll,
                height: backdropHeight,
                overArtwork: overArtwork,
              ),
            ),
            FocusTraversalGroup(
              policy: ReadingOrderTraversalPolicy(),
              child: AnimatedBuilder(
                animation: widget.catalog,
                builder: (context, _) => CustomScrollView(
                  controller: _scroll,
                  physics: const AlwaysScrollableScrollPhysics(),
                  slivers: <Widget>[
                    _buildAppBar(
                      context,
                      overArtwork: overArtwork,
                      largeCards: largeCards,
                    ),
                    SliverToBoxAdapter(
                      child:
                          NotificationListener<SizeChangedLayoutNotification>(
                            onNotification: _onHeroSizeChanged,
                            child: SizeChangedLayoutNotifier(
                              child: KeyedSubtree(
                                key: _heroContentKey,
                                child: ConstrainedBox(
                                  constraints: BoxConstraints(
                                    minHeight: heroMinHeight,
                                  ),
                                  child: Align(
                                    alignment: Alignment.bottomCenter,
                                    child: ConstrainedBox(
                                      constraints: const BoxConstraints(
                                        maxWidth: OmniTheme.contentMaxWidth,
                                      ),
                                      child: SizedBox(
                                        width: double.infinity,
                                        child: _buildHeroContent(
                                          context,
                                          width: width,
                                          isTv: isTv,
                                          compact: compact,
                                          overArtwork: overArtwork,
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          ),
                    ),
                    ..._buildBodySlivers(
                      context,
                      width: width,
                      compact: compact,
                      largeCards: largeCards,
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildAppBar(
    BuildContext context, {
    required bool overArtwork,
    required bool largeCards,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final useDark = overArtwork && !_scrolled;
    final glass = Color.alphaBlend(
      palette.glassFill.withValues(alpha: 0.96),
      scheme.surface,
    );
    return SliverAppBar(
      pinned: true,
      automaticallyImplyLeading: false,
      backgroundColor: _scrolled ? glass : Colors.transparent,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      scrolledUnderElevation: 0,
      shape: _scrolled
          ? Border(bottom: BorderSide(color: palette.glassBorder))
          : null,
      leading: Padding(
        padding: const EdgeInsets.only(left: 6),
        child: _AppBarIconButton(
          key: const ValueKey<String>('detail-back-button'),
          tooltip: 'Назад',
          icon: Icons.arrow_back_rounded,
          onDark: useDark,
          onPressed: () => Navigator.of(context).maybePop(),
        ),
      ),
      title: _scrolled
          ? Text(
              widget.card.title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.titleMedium?.copyWith(
                fontWeight: FontWeight.w800,
              ),
            )
          : null,
      actions: <Widget>[
        if (widget.library != null) ...<Widget>[
          _AppBarIconButton(
            key: const ValueKey<String>('detail-appbar-bookmark'),
            tooltip: _bookmarked
                ? 'Удалить из избранного'
                : 'Добавить в избранное',
            icon: _bookmarked
                ? Icons.bookmark_rounded
                : Icons.bookmark_border_rounded,
            active: _bookmarked,
            onDark: useDark,
            onPressed: _bookmarkBusy
                ? null
                : () => unawaited(_toggleBookmark(widget.card)),
          ),
          _AppBarIconButton(
            key: const ValueKey<String>('detail-appbar-watchlist'),
            tooltip: _inWatchlist
                ? 'Убрать из «Смотреть позже»'
                : 'Смотреть позже',
            icon: _inWatchlist
                ? Icons.watch_later_rounded
                : Icons.watch_later_outlined,
            active: _inWatchlist,
            onDark: useDark,
            onPressed: _bookmarkBusy
                ? null
                : () => unawaited(
                    _toggleBookmark(
                      widget.card,
                      listType: LibraryRepository.listWatchlist,
                    ),
                  ),
          ),
          PopupMenuButton<String>(
            key: const ValueKey<String>('detail-appbar-status'),
            tooltip: 'Статус просмотра',
            enabled: !_bookmarkBusy,
            initialValue: _status,
            onSelected: (value) => unawaited(_setStatus(widget.card, value)),
            iconColor: useDark ? Colors.white : scheme.onSurfaceVariant,
            style: IconButton.styleFrom(
              backgroundColor: useDark
                  ? const Color(0x5905060B)
                  : Colors.transparent,
              shape: const CircleBorder(),
              minimumSize: const Size(
                OmniSizes.minTouchTarget,
                OmniSizes.minTouchTarget,
              ),
            ),
            icon: const Icon(Icons.flag_outlined),
            itemBuilder: (context) => <PopupMenuEntry<String>>[
              for (final status in LibraryRepository.statusValues)
                PopupMenuItem<String>(
                  key: ValueKey<String>('detail-status-menu-$status'),
                  value: status,
                  child: Row(
                    children: <Widget>[
                      SizedBox(
                        width: 18,
                        child: _status == status
                            ? const Icon(Icons.check_rounded, size: 16)
                            : null,
                      ),
                      const SizedBox(width: 6),
                      Flexible(
                        child: Text(
                          LibraryRepository.statusLabel(status),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
          _AppBarIconButton(
            key: const ValueKey<String>('detail-appbar-collection'),
            tooltip: 'Добавить в коллекцию',
            icon: Icons.playlist_add_rounded,
            onDark: useDark,
            onPressed: () => unawaited(_openCollectionPicker()),
          ),
        ],
        const SizedBox(width: 6),
      ],
    );
  }

  Widget _buildHeroContent(
    BuildContext context, {
    required double width,
    required bool isTv,
    required bool compact,
    required bool overArtwork,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final card = widget.card;
    final titleColor = overArtwork ? Colors.white : scheme.onSurface;
    final secondary = overArtwork
        ? Colors.white.withValues(alpha: 0.84)
        : scheme.onSurfaceVariant;
    final pad = width < 600 ? 16.0 : (width < 1200 ? 24.0 : 32.0);
    final info = _buildHeroInfo(
      context,
      width: width,
      isTv: isTv,
      compact: compact,
      overArtwork: overArtwork,
      titleColor: titleColor,
      secondary: secondary,
    );
    final Widget body;
    if (width < 720) {
      body = info;
    } else {
      final posterWidth = isTv ? 200.0 : (width >= 1200 ? 176.0 : 144.0);
      final posterHeight = posterWidth * OmniSizes.posterAspect;
      body = Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          SizedBox(
            width: posterWidth,
            height: posterHeight,
            child: PosterArtwork(
              card: card,
              width: posterWidth,
              height: posterHeight,
              radius: OmniRadii.panel,
            ),
          ),
          SizedBox(width: isTv ? 28 : 22),
          Expanded(child: info),
        ],
      );
    }
    return Padding(padding: EdgeInsets.fromLTRB(pad, 10, pad, 24), child: body);
  }

  Widget _buildHeroInfo(
    BuildContext context, {
    required double width,
    required bool isTv,
    required bool compact,
    required bool overArtwork,
    required Color titleColor,
    required Color secondary,
  }) {
    final theme = Theme.of(context);
    final card = widget.card;
    final cardSource = CardSource.forId(card.id);
    final originalOverview = card.overview.trim();
    final shownOverview = _showTranslation && _translatedOverview != null
        ? _translatedOverview!
        : originalOverview;
    final hasTranslation =
        _translatedTitle != null || _translatedOverview != null;
    final shownTitle = _showTranslation && _translatedTitle != null
        ? _translatedTitle!
        : card.title;
    final titleSize = isTv
        ? 46.0
        : (width >= 900 ? 38.0 : (compact ? 26.0 : 30.0));
    final overviewColor = overArtwork
        ? Colors.white.withValues(alpha: 0.9)
        : theme.colorScheme.onSurfaceVariant;
    final overviewStyle = (theme.textTheme.bodyMedium ?? const TextStyle())
        .copyWith(color: overviewColor, height: 1.45);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        Semantics(
          header: true,
          child: Text(
            shownTitle,
            key: const ValueKey<String>('card-title-text'),
            maxLines: 3,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: titleColor,
              fontSize: titleSize,
              height: 1.08,
              fontWeight: FontWeight.w900,
              letterSpacing: -0.6,
              shadows: overArtwork
                  ? const <Shadow>[
                      Shadow(
                        color: Color(0x99000000),
                        blurRadius: 14,
                        offset: Offset(0, 2),
                      ),
                    ]
                  : null,
            ),
          ),
        ),
        if (card.originalTitle.trim().isNotEmpty &&
            card.originalTitle.trim() != card.title)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              card.originalTitle.trim(),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodyMedium?.copyWith(
                color: secondary,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
        if (hasTranslation)
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: TextButton.icon(
              key: const ValueKey<String>('detail-translation-toggle'),
              onPressed: () =>
                  setState(() => _showTranslation = !_showTranslation),
              style: TextButton.styleFrom(
                foregroundColor: overArtwork
                    ? Colors.white
                    : theme.colorScheme.primary,
              ),
              icon: const Icon(Icons.translate, size: 16),
              label: Text(_showTranslation ? 'Оригинал' : 'Перевод'),
            ),
          ),
        const SizedBox(height: 10),
        _buildMetaRow(context, overArtwork: overArtwork),
        if (card.genres.isNotEmpty) ...<Widget>[
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              for (final genre in card.genres.take(5)) MetaBadge(label: genre),
            ],
          ),
        ],
        if (card.aiEngineTags.isNotEmpty && !_kidsMode) ...<Widget>[
          const SizedBox(height: 6),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              for (final tag in card.aiEngineTags.take(4))
                MetaBadge(label: tag, icon: Icons.auto_awesome_outlined),
            ],
          ),
        ],
        if (cardSource != null) ...<Widget>[
          const SizedBox(height: 10),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Icon(
                cardSource.icon,
                size: 16,
                color: overArtwork ? Colors.white : cardSource.color(context),
              ),
              const SizedBox(width: 6),
              Flexible(
                child: Text(
                  'Источник: ${cardSource.label}',
                  key: const ValueKey<String>('card-source-label'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: overArtwork ? Colors.white : secondary,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
            ],
          ),
        ],
        if (shownOverview.isNotEmpty) ...<Widget>[
          const SizedBox(height: 10),
          _buildOverview(
            context,
            shownOverview,
            style: overviewStyle,
            overArtwork: overArtwork,
            lineCount: width >= 720 ? 4 : 3,
          ),
        ],
        if (_canTranslate) ...<Widget>[
          const SizedBox(height: 6),
          _buildTranslationControls(context, overArtwork: overArtwork),
        ],
        if (_progressPositionMs > 5000) ...<Widget>[
          const SizedBox(height: 10),
          _buildResumeHint(context, overArtwork: overArtwork),
        ],
        const SizedBox(height: 14),
        _buildActionRow(context, overArtwork: overArtwork, isTv: isTv),
      ],
    );
  }

  Widget _buildMetaRow(BuildContext context, {required bool overArtwork}) {
    final card = widget.card;
    final scheme = Theme.of(context).colorScheme;
    final badges = <Widget>[
      MetaBadge(
        label: card.typeLabel,
        filled: true,
        color: overArtwork ? Colors.white : scheme.primary,
      ),
      if (card.year > 0) MetaBadge(label: '${card.year}'),
      if (card.ageRating.trim().isNotEmpty)
        MetaBadge(label: card.ageRating.trim()),
      if (card.ratingTmdb > 0)
        MetaBadge(label: '★ TMDB ${card.ratingTmdb.toStringAsFixed(1)}'),
      if (card.ratingKp > 0)
        MetaBadge(label: '★ KP ${card.ratingKp.toStringAsFixed(1)}'),
      if (card.ratingTmdb <= 0 && card.ratingKp <= 0 && card.displayRating > 0)
        MetaBadge(label: '★ ${card.displayRating.toStringAsFixed(1)}'),
    ];
    return Wrap(spacing: 8, runSpacing: 6, children: badges);
  }

  Widget _buildOverview(
    BuildContext context,
    String text, {
    required TextStyle style,
    required bool overArtwork,
    required int lineCount,
  }) {
    final theme = Theme.of(context);
    return LayoutBuilder(
      builder: (context, constraints) {
        final maxWidth = constraints.maxWidth.isFinite
            ? constraints.maxWidth
            : 360.0;
        final painter = TextPainter(
          text: TextSpan(text: text, style: style),
          maxLines: lineCount,
          textDirection: Directionality.of(context),
          textScaler: MediaQuery.textScalerOf(context),
        )..layout(maxWidth: maxWidth);
        final exceeds = painter.didExceedMaxLines;
        final showToggle = exceeds || _overviewExpanded;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Text(
              text,
              key: const ValueKey<String>('card-overview-text'),
              maxLines: _overviewExpanded ? null : lineCount,
              overflow: _overviewExpanded
                  ? TextOverflow.visible
                  : TextOverflow.ellipsis,
              style: style,
            ),
            if (showToggle)
              TextButton(
                key: const ValueKey<String>('detail-overview-toggle'),
                onPressed: () =>
                    setState(() => _overviewExpanded = !_overviewExpanded),
                style: TextButton.styleFrom(
                  foregroundColor: overArtwork
                      ? Colors.white
                      : theme.colorScheme.primary,
                ),
                child: Text(
                  _overviewExpanded ? 'Свернуть' : 'Читать полностью',
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _buildTranslationControls(
    BuildContext context, {
    required bool overArtwork,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final hasTranslation =
        _translatedTitle != null || _translatedOverview != null;
    if (_translating) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          const LinearProgressIndicator(
            key: ValueKey<String>('detail-translate-progress'),
            minHeight: 2,
          ),
          const SizedBox(height: 6),
          Text(
            'Перевод описания…',
            style: theme.textTheme.bodySmall?.copyWith(
              color: overArtwork
                  ? Colors.white.withValues(alpha: 0.84)
                  : scheme.onSurfaceVariant,
            ),
          ),
        ],
      );
    }
    if (_translationError != null) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Text(
            _translationError!,
            key: const ValueKey<String>('detail-translate-error'),
            style: theme.textTheme.bodySmall?.copyWith(
              color: overArtwork ? const Color(0xFFFFB4AB) : scheme.error,
            ),
          ),
          const SizedBox(height: 4),
          OutlinedButton.icon(
            key: const ValueKey<String>('detail-translate-retry'),
            onPressed: () => unawaited(_translate(auto: false)),
            icon: const Icon(Icons.refresh, size: 18),
            label: const Text('Повторить'),
          ),
        ],
      );
    }
    if (!hasTranslation) {
      return _FlexLabelButton(
        key: const ValueKey<String>('detail-translate-button'),
        label: 'Перевести на русский',
        icon: Icons.translate,
        onPressed: () => unawaited(_translate(auto: false)),
      );
    }
    return const SizedBox.shrink();
  }

  Widget _buildResumeHint(BuildContext context, {required bool overArtwork}) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final foreground = overArtwork ? Colors.white : scheme.onSecondaryContainer;
    return Container(
      key: const ValueKey<String>('detail-resume-hint'),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      decoration: BoxDecoration(
        color: overArtwork
            ? Colors.white.withValues(alpha: 0.16)
            : scheme.secondaryContainer.withValues(alpha: 0.7),
        borderRadius: BorderRadius.circular(OmniRadii.pill),
        border: overArtwork
            ? Border.all(color: Colors.white.withValues(alpha: 0.26))
            : null,
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Icon(Icons.play_circle_outline_rounded, size: 18, color: foreground),
          const SizedBox(width: 6),
          Flexible(
            child: Text(
              'Вы остановились на '
              '${formatPlaybackTime(Duration(milliseconds: _progressPositionMs))}',
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.labelMedium?.copyWith(
                color: foreground,
                fontWeight: FontWeight.w700,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildActionRow(
    BuildContext context, {
    required bool overArtwork,
    required bool isTv,
  }) {
    final catalog = widget.catalog;
    final owns = _ownsSelection;
    final streams = owns ? catalog.streams : const <StreamOption>[];
    final resolving = owns ? catalog.resolving : true;
    final hasStreams = streams.isNotEmpty;
    final downloadsSupported = widget.downloads?.supported ?? false;
    final showTrailer = !_kidsMode && _videos.isNotEmpty;
    return Wrap(
      spacing: isTv ? 12 : 8,
      runSpacing: isTv ? 12 : 8,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: <Widget>[
        OmniPillButton(
          key: const ValueKey<String>('detail-play-button'),
          label: 'Смотреть',
          icon: Icons.play_arrow_rounded,
          // On TV the primary action owns the initial focus of the detail page.
          autofocus: isTv,
          onPressed: _playBusy ? null : () => unawaited(_playPrimary()),
        ),
        if (!_kidsMode) ...<Widget>[
          if (_videosLoading)
            const _TrailerLoadingChip(
              key: ValueKey<String>('detail-trailer-loading'),
            )
          else if (showTrailer)
            OmniGlassButton(
              key: const ValueKey<String>('detail-trailer-button'),
              label: _videos.length > 1
                  ? 'Трейлеры (${_videos.length})'
                  : 'Трейлер',
              icon: Icons.smart_display_outlined,
              onDark: overArtwork,
              onPressed: () => unawaited(_openTrailerPicker()),
            )
          else if (_videosError)
            OmniGlassButton(
              key: const ValueKey<String>('detail-trailer-retry'),
              label: 'Трейлеры недоступны',
              icon: Icons.refresh_rounded,
              onDark: overArtwork,
              onPressed: () => unawaited(_loadVideos(force: true)),
            ),
        ],
        if (widget.library != null) ...<Widget>[
          _RoundActionButton(
            key: const ValueKey<String>('card-bookmark-button'),
            tooltip: _bookmarked
                ? 'Удалить из избранного'
                : 'Добавить в избранное',
            icon: _bookmarked
                ? Icons.bookmark_rounded
                : Icons.bookmark_border_rounded,
            active: _bookmarked,
            onDark: overArtwork,
            onPressed: _bookmarkBusy
                ? null
                : () => unawaited(_toggleBookmark(widget.card)),
          ),
          _RoundActionButton(
            key: const ValueKey<String>('card-watchlist-button'),
            tooltip: _inWatchlist
                ? 'Убрать из «Смотреть позже»'
                : 'Смотреть позже',
            icon: _inWatchlist
                ? Icons.watch_later_rounded
                : Icons.watch_later_outlined,
            active: _inWatchlist,
            onDark: overArtwork,
            onPressed: _bookmarkBusy
                ? null
                : () => unawaited(
                    _toggleBookmark(
                      widget.card,
                      listType: LibraryRepository.listWatchlist,
                    ),
                  ),
          ),
          _RoundActionButton(
            key: const ValueKey<String>('detail-collection-button'),
            tooltip: 'Добавить в коллекцию',
            icon: Icons.playlist_add_rounded,
            onDark: overArtwork,
            onPressed: () => unawaited(_openCollectionPicker()),
          ),
        ],
        if (downloadsSupported && hasStreams)
          _RoundActionButton(
            key: const ValueKey<String>('detail-download-button'),
            tooltip: 'Скачать',
            icon: Icons.download_outlined,
            onDark: overArtwork,
            busy: _downloadBusy,
            onPressed: _downloadBusy || resolving
                ? null
                : () => unawaited(_downloadFirstStream()),
          ),
      ],
    );
  }

  List<Widget> _buildBodySlivers(
    BuildContext context, {
    required double width,
    required bool compact,
    required bool largeCards,
  }) {
    final pad = width < 600 ? 16.0 : (width < 1200 ? 24.0 : 32.0);
    final catalog = widget.catalog;
    final owns = _ownsSelection;
    final children = <Widget>[];
    if (widget.library != null) {
      children.add(_buildLibraryPanel(context));
      children.add(const SizedBox(height: 18));
    }
    if (_isSeries) {
      children.add(
        SectionHeader(
          title: 'Сезоны и серии',
          subtitle: 'Сезон $_season • серия $_episode',
        ),
      );
      children.add(const SizedBox(height: 10));
      children.add(
        MediaDetailEpisodesSection(
          seasons: _seasons,
          selectedSeason: _season,
          episodes: _episodes,
          currentEpisode: _episode,
          loadingSeasons: _loadingSeasons,
          loadingEpisodes: _loadingEpisodes,
          error: _episodesError,
          onRetry: _retryEpisodes,
          onSelectSeason: (season) => unawaited(_selectSeason(season)),
          onSelectEpisode: (episode) => unawaited(_selectEpisode(episode)),
          onDownloadEpisode: (episode) => unawaited(_downloadEpisode(episode)),
          downloadsAvailable: widget.downloads?.supported ?? false,
          downloadingEpisodes: _downloadingEpisodes,
          progressByEpisode: _episodeProgress,
          compact: compact,
          largeCards: largeCards,
        ),
      );
      if (widget.smartDownloads != null) {
        children.add(const SizedBox(height: 6));
        children.add(
          SizedBox(
            width: double.infinity,
            child: OutlinedButton(
              key: const ValueKey<String>('detail-download-next-button'),
              onPressed: _nextDownloadBusy
                  ? null
                  : () => unawaited(_downloadNextEpisode()),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  const Icon(Icons.download_for_offline_outlined, size: 18),
                  const SizedBox(width: 6),
                  Flexible(
                    child: Text(
                      'Скачать следующую серию',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      }
      children.add(const SizedBox(height: 22));
    }
    if (widget.localization != null && !_kidsMode) {
      children.add(_buildRuPanel(context));
      children.add(const SizedBox(height: 18));
    }
    children.add(const SectionHeader(title: 'Потоки'));
    children.add(const SizedBox(height: 10));
    children.add(
      MediaDetailStreamsSection(
        streams: owns ? catalog.streams : const <StreamOption>[],
        resolving: owns ? catalog.resolving : true,
        error: owns ? catalog.streamError : null,
        topUpPending: owns ? catalog.streamsPartial : false,
        filter: _streamFilter,
        onFilterChanged: (value) => setState(() => _streamFilter = value),
        onRetry: () => unawaited(_resolveCard()),
        onPlay: (index) => unawaited(_playStream(index)),
        onDownload: (index) {
          final streams = owns ? catalog.streams : const <StreamOption>[];
          if (index < 0 || index >= streams.length) return;
          unawaited(
            _downloadStream(
              widget.card,
              streams[index],
              episodeLabel: _episodeLabel(),
            ),
          );
        },
        onCopy: (index) => unawaited(_copyStream(index)),
        downloadsAvailable: widget.downloads?.supported ?? false,
        playBusy: _playBusy,
        compact: compact,
        largeCards: largeCards,
      ),
    );
    final related = owns ? catalog.related : const <MediaCard>[];
    final relatedLoading = owns ? catalog.relatedLoading : false;
    if (relatedLoading || related.isNotEmpty) {
      final artworkHeight = largeCards ? 210.0 : 172.0;
      children.add(const SizedBox(height: 24));
      children.add(const SectionHeader(title: 'Похожее'));
      children.add(const SizedBox(height: 10));
      if (relatedLoading && related.isEmpty) {
        children.add(
          ShelfSkeleton(
            count: 4,
            cardWidth: largeCards ? 150 : 122,
            artworkHeight: artworkHeight,
          ),
        );
      } else {
        children.add(
          SizedBox(
            height: artworkHeight + 68,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: related.length,
              separatorBuilder: (_, _) => const SizedBox(width: 12),
              itemBuilder: (context, index) {
                final item = related[index];
                return MediaPosterCard(
                  key: ValueKey<String>('related-${item.id}'),
                  card: item,
                  width: largeCards ? 150 : 122,
                  artworkHeight: artworkHeight,
                  meta: <String>[
                    item.typeLabel,
                    if (item.year > 0) '${item.year}',
                  ].join(' • '),
                  onTap: () => unawaited(_openRelated(item)),
                );
              },
            ),
          ),
        );
      }
    }
    children.add(const SizedBox(height: 32));
    return <Widget>[
      SliverPadding(
        padding: EdgeInsets.fromLTRB(pad, 0, pad, 8),
        sliver: SliverToBoxAdapter(
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1180),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: children,
              ),
            ),
          ),
        ),
      ),
    ];
  }

  Widget _buildLibraryPanel(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(
                Icons.flag_outlined,
                size: 18,
                color: scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  'В библиотеке: '
                  '${_status.isEmpty ? 'без статуса' : LibraryRepository.statusLabel(_status)}',
                  key: const ValueKey<String>('card-status-label'),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelLarge?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              for (final status in LibraryRepository.statusValues)
                ChoiceChip(
                  key: ValueKey<String>('card-status-$status'),
                  label: Text(LibraryRepository.statusLabel(status)),
                  selected: _status == status,
                  onSelected: _bookmarkBusy
                      ? null
                      : (_) => unawaited(_setStatus(widget.card, status)),
                ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildRuPanel(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final catalog = widget.catalog;
    final showHint =
        _ownsSelection &&
        !catalog.resolving &&
        catalog.selectedNeedsLocalization;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (showHint)
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Icon(
                    Icons.info_outline_rounded,
                    size: 18,
                    color: scheme.error,
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Русская озвучка или субтитры не найдены в потоках — '
                      'включите RU-локализацию.',
                      key: const ValueKey<String>('detail-ru-hint'),
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.error,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          SizedBox(
            width: double.infinity,
            child: FilledButton.tonal(
              key: const ValueKey<String>('detail-ru-localization-button'),
              onPressed: () => unawaited(_openLocalization()),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  const Icon(Icons.translate, size: 18),
                  const SizedBox(width: 6),
                  Flexible(
                    child: Text(
                      'RU-локализация (субтитры / голос)',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _AppBarIconButton extends StatelessWidget {
  const _AppBarIconButton({
    super.key,
    required this.icon,
    required this.tooltip,
    required this.onPressed,
    this.onDark = false,
    this.active = false,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback? onPressed;
  final bool onDark;
  final bool active;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final fg = onDark
        ? Colors.white
        : (active ? scheme.primary : scheme.onSurfaceVariant);
    final bg = onDark
        ? (active
              ? Colors.white.withValues(alpha: 0.26)
              : const Color(0x5905060B))
        : (active
              ? scheme.primary.withValues(alpha: 0.16)
              : Colors.transparent);
    return IconButton(
      tooltip: tooltip,
      onPressed: onPressed,
      icon: Icon(icon),
      style: IconButton.styleFrom(
        foregroundColor: fg,
        disabledForegroundColor: fg.withValues(alpha: 0.4),
        backgroundColor: bg,
        minimumSize: const Size(
          OmniSizes.minTouchTarget,
          OmniSizes.minTouchTarget,
        ),
        shape: const CircleBorder(),
      ),
    );
  }
}

class _RoundActionButton extends StatelessWidget {
  const _RoundActionButton({
    super.key,
    required this.icon,
    required this.tooltip,
    required this.onPressed,
    this.onDark = false,
    this.active = false,
    this.busy = false,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback? onPressed;
  final bool onDark;
  final bool active;
  final bool busy;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final fg = onDark
        ? Colors.white
        : (active ? scheme.primary : scheme.onSurfaceVariant);
    final bg = onDark
        ? (active
              ? Colors.white.withValues(alpha: 0.26)
              : const Color(0x6605060B))
        : (active
              ? scheme.primary.withValues(alpha: 0.18)
              : scheme.surfaceContainerHigh.withValues(alpha: 0.72));
    return IconButton(
      tooltip: tooltip,
      onPressed: onPressed,
      icon: busy
          ? SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(strokeWidth: 2, color: fg),
            )
          : Icon(icon),
      style: IconButton.styleFrom(
        foregroundColor: fg,
        disabledForegroundColor: fg.withValues(alpha: 0.4),
        backgroundColor: bg,
        minimumSize: const Size(
          OmniSizes.minTouchTarget,
          OmniSizes.minTouchTarget,
        ),
        shape: const CircleBorder(),
        side: BorderSide(
          color: onDark
              ? Colors.white.withValues(alpha: 0.3)
              : (active
                    ? scheme.primary.withValues(alpha: 0.6)
                    : palette.glassBorder),
        ),
      ),
    );
  }
}

class _TrailerLoadingChip extends StatelessWidget {
  const _TrailerLoadingChip({super.key});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.72),
        borderRadius: BorderRadius.circular(OmniRadii.pill),
        border: Border.all(color: scheme.outlineVariant),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          const SizedBox(
            width: 14,
            height: 14,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
          const SizedBox(width: 8),
          Text(
            'Трейлеры…',
            style: theme.textTheme.labelLarge,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }
}

class _FlexLabelButton extends StatelessWidget {
  const _FlexLabelButton({
    super.key,
    required this.label,
    required this.icon,
    required this.onPressed,
  });

  final String label;
  final IconData icon;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    return OutlinedButton(
      onPressed: onPressed,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Icon(icon, size: 18),
          const SizedBox(width: 6),
          Flexible(
            child: Text(label, maxLines: 2, overflow: TextOverflow.ellipsis),
          ),
        ],
      ),
    );
  }
}

class _TrailerTile extends StatelessWidget {
  const _TrailerTile({
    super.key,
    required this.video,
    required this.index,
    required this.onTap,
  });

  final MediaVideo video;
  final int index;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final name = video.name.trim().isEmpty
        ? 'Видео ${index + 1}'
        : video.name.trim();
    final subtitle = <String>[
      if (video.type.trim().isNotEmpty) video.type.trim(),
      if (video.site.trim().isNotEmpty) video.site.trim(),
    ].join(' • ');
    return ListTile(
      leading: const Icon(Icons.play_circle_outline_rounded),
      title: Text(
        name,
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: theme.textTheme.bodyLarge?.copyWith(fontWeight: FontWeight.w600),
      ),
      subtitle: subtitle.isEmpty
          ? null
          : Text(subtitle, maxLines: 1, overflow: TextOverflow.ellipsis),
      onTap: onTap,
    );
  }
}
