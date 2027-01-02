/// Models of the OmniCinema Hub API (/api/v1/*).
int? _asInt(dynamic value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  if (value is String) return int.tryParse(value.trim());
  return null;
}

double _asDouble(dynamic value) {
  if (value is num) return value.toDouble();
  if (value is String) return double.tryParse(value.trim()) ?? 0;
  return 0;
}

String _asString(dynamic value) => value == null ? '' : value.toString();

DateTime? _asDateTime(dynamic value) {
  if (value == null) return null;
  if (value is DateTime) return value;
  if (value is num) {
    final raw = value.toInt();
    if (raw <= 0) return null;
    // Epoch values above 1e12 are already milliseconds, otherwise seconds.
    return DateTime.fromMillisecondsSinceEpoch(
      raw > 1000000000000 ? raw : raw * 1000,
    );
  }
  final text = value.toString().trim();
  if (text.isEmpty) return null;
  final epoch = int.tryParse(text);
  if (epoch != null) {
    if (epoch <= 0) return null;
    return DateTime.fromMillisecondsSinceEpoch(
      epoch > 1000000000000 ? epoch : epoch * 1000,
    );
  }
  return DateTime.tryParse(text);
}

bool _asBool(dynamic value) {
  if (value is bool) return value;
  if (value is num) return value != 0;
  if (value is String) {
    final lower = value.trim().toLowerCase();
    return lower == 'true' || lower == '1' || lower == 'yes';
  }
  return false;
}

Map<String, dynamic>? _asJsonMap(dynamic value) {
  if (value is Map<String, dynamic>) return value;
  if (value is Map) {
    return value.map((key, item) => MapEntry(key.toString(), item));
  }
  return null;
}

List<Map<String, dynamic>> _asJsonMapList(dynamic value) {
  if (value is! List) return const [];
  final out = <Map<String, dynamic>>[];
  for (final item in value) {
    final map = _asJsonMap(item);
    if (map != null) out.add(map);
  }
  return out;
}

class MediaCard {
  const MediaCard({
    required this.id,
    required this.mediaType,
    required this.category,
    required this.title,
    this.tmdbId,
    this.kpId,
    this.imdbId = '',
    this.originalTitle = '',
    this.year = 0,
    this.ratingTmdb = 0,
    this.ratingKp = 0,
    this.rating = 0,
    this.ratingSource = '',
    this.posterUrl = '',
    this.backdropUrl = '',
    this.ageRating = '',
    this.sourceUrl = '',
    this.aiEngineTags = const [],
    this.overview = '',
    this.genres = const [],
  });

  final String id;
  final String mediaType;
  final String category;
  final String title;
  final int? tmdbId;
  final int? kpId;
  final String imdbId;
  final String originalTitle;
  final int year;
  final double ratingTmdb;
  final double ratingKp;
  final double rating;
  final String ratingSource;
  final String posterUrl;
  final String backdropUrl;
  final String ageRating;
  final String sourceUrl;
  final List<String> aiEngineTags;
  final String overview;
  final List<String> genres;

  bool get hasPoster =>
      posterUrl.startsWith('http://') || posterUrl.startsWith('https://');
  String get localizationImdbId =>
      RegExp(r'^tt\d{5,12}$').hasMatch(imdbId.trim().toLowerCase())
      ? imdbId.trim().toLowerCase()
      : '';

  double get displayRating {
    if (rating > 0) return rating;
    if (ratingTmdb > 0) return ratingTmdb;
    return ratingKp;
  }

  String get typeLabel {
    switch (mediaType) {
      case 'movie':
        return 'Фильм';
      case 'series':
        return 'Сериал';
      case 'dorama':
        return 'Дорама';
      case 'ai_series':
        return 'ИИ-сериал';
      case 'concert':
        return 'Концерт';
      case 'clip':
        return 'Клип';
      case 'anime':
        return 'Аниме';
      default:
        return mediaType;
    }
  }

  bool get hasBackdrop =>
      backdropUrl.startsWith('http://') || backdropUrl.startsWith('https://');

  factory MediaCard.fromJson(Map<String, dynamic> json) {
    final tags = (json['ai_engine_tags'] as List?) ?? const [];
    final rawGenres = (json['genres'] as List?) ?? const [];
    return MediaCard(
      id: _asString(json['id']),
      mediaType: _asString(json['media_type']),
      category: _asString(json['category']),
      title: _asString(json['title']),
      tmdbId: _asInt(json['tmdb_id']),
      kpId: _asInt(json['kp_id']),
      imdbId: _asString(json['imdb_id']),
      originalTitle: _asString(json['original_title']),
      year: _asInt(json['year']) ?? 0,
      ratingTmdb: _asDouble(json['rating_tmdb']),
      ratingKp: _asDouble(json['rating_kp']),
      rating: _asDouble(json['rating']),
      ratingSource: _asString(json['rating_source']),
      posterUrl: _asString(json['poster_url']),
      backdropUrl: _asString(json['backdrop_url']),
      ageRating: _asString(json['age_rating']),
      sourceUrl: _asString(json['source_url']),
      aiEngineTags: tags.map((e) => e.toString()).toList(growable: false),
      overview: _asString(json['overview']).trim(),
      genres: rawGenres
          .map((e) => e.toString().trim())
          .where((e) => e.isNotEmpty)
          .toList(growable: false),
    );
  }

  /// Inverse of [MediaCard.fromJson]; keeps the Hub API JSON key names so a
  /// `MediaCard.fromJson(card.toJson())` round-trip preserves every field.
  Map<String, dynamic> toJson() {
    return <String, dynamic>{
      'id': id,
      'media_type': mediaType,
      'category': category,
      'title': title,
      'tmdb_id': tmdbId,
      'kp_id': kpId,
      'imdb_id': imdbId,
      'original_title': originalTitle,
      'year': year,
      'rating_tmdb': ratingTmdb,
      'rating_kp': ratingKp,
      'rating': rating,
      'rating_source': ratingSource,
      'poster_url': posterUrl,
      'backdrop_url': backdropUrl,
      'overview': overview,
      'genres': List<String>.from(genres),
      'age_rating': ageRating,
      'source_url': sourceUrl,
      'ai_engine_tags': List<String>.from(aiEngineTags),
    };
  }
}

class CatalogShelf {
  const CatalogShelf({
    required this.id,
    required this.title,
    required this.items,
  });

  final String id;
  final String title;
  final List<MediaCard> items;

  factory CatalogShelf.fromJson(Map<String, dynamic> json) {
    final rawItems = (json['items'] as List?) ?? const [];
    return CatalogShelf(
      id: _asString(json['id']),
      title: _asString(json['title']),
      items: rawItems
          .whereType<Map<String, dynamic>>()
          .map(MediaCard.fromJson)
          .toList(growable: false),
    );
  }
}

class ResolveRequest {
  const ResolveRequest({
    required this.mediaId,
    required this.title,
    this.originalTitle = '',
    this.imdbId = '',
    this.category = '',
    this.preferredStudio = '',
    this.profileType = 'standard',
    this.year = 0,
    this.season = 0,
    this.episode = 0,
    this.sourceUrl = '',
    this.kpId = 0,
  });

  final String mediaId;
  final String title;
  final String originalTitle;
  final String imdbId;
  final String category;
  final String preferredStudio;
  final String profileType;
  final int year;
  final int season;
  final int episode;
  final String sourceUrl;

  /// Kinopoisk id used by direct embed paths (e.g. Collaps `/embed/kp/{id}`).
  final int kpId;

  Map<String, dynamic> toJson() {
    final map = <String, dynamic>{
      'media_id': mediaId,
      'title': title,
      'profile_type': profileType,
    };
    if (originalTitle.trim().isNotEmpty) {
      map['original_title'] = originalTitle.trim();
    }
    if (imdbId.trim().isNotEmpty) {
      map['imdb_id'] = imdbId.trim();
    }
    if (category.trim().isNotEmpty) {
      map['category'] = category.trim();
    }
    if (preferredStudio.trim().isNotEmpty) {
      map['preferred_studio'] = preferredStudio.trim();
    }
    if (year > 0) {
      map['year'] = year;
    }
    if (season > 0) {
      map['season'] = season;
    }
    if (episode > 0) {
      map['episode'] = episode;
    }
    if (sourceUrl.trim().isNotEmpty) {
      map['source_url'] = sourceUrl.trim();
    }
    if (kpId > 0) {
      map['kp_id'] = kpId;
    }
    return map;
  }
}

class StreamOption {
  const StreamOption({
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

  /// Дополнительные HTTP-заголовки, требуемые источником (Origin/Referer/UA).
  final Map<String, String> headers;

  /// Зеркала того же потока (клиент перебирает их при ошибке открытия).
  final List<String> fallbackUrls;
  final double healthScore;

  bool get isTorrent => sourceType == 'torrent';
  bool get hasRuVoice => voiceStudio != null && voiceStudio!.trim().isNotEmpty;
  bool get isDirectHttp =>
      !isTorrent &&
      (playUrl.startsWith('http://') || playUrl.startsWith('https://'));

  factory StreamOption.fromJson(Map<String, dynamic> json) {
    return StreamOption(
      sourceId: _asString(json['source_id']),
      providerName: _asString(json['provider_name']),
      sourceType: _asString(json['source_type']),
      title: _asString(json['title']),
      quality: _asString(json['quality']),
      playUrl: _asString(json['play_url']),
      sizeBytes: _asInt(json['size_bytes']) ?? 0,
      seeders: _asInt(json['seeders']),
      voiceStudio: json['voice_studio'] == null
          ? null
          : _asString(json['voice_studio']),
      hasRuSubs: json['has_ru_subs'] == true,
      magnetUri: json['magnet_uri'] == null
          ? null
          : _asString(json['magnet_uri']),
      headers: _asStringMap(json['headers']),
      fallbackUrls: _asStringList(json['fallback_urls']),
      healthScore: _asDouble(json['health_score']),
    );
  }
}

List<String> _asStringList(dynamic value) {
  if (value is! List) return const [];
  final out = <String>[];
  for (final item in value) {
    final text = item?.toString().trim() ?? '';
    if (text.isNotEmpty && !out.contains(text)) out.add(text);
  }
  return out;
}

Map<String, String> _asStringMap(dynamic value) {
  if (value is! Map) return const {};
  final result = <String, String>{};
  value.forEach((key, item) {
    final name = key.toString().trim();
    final text = item?.toString().trim() ?? '';
    if (name.isNotEmpty && text.isNotEmpty) result[name] = text;
  });
  return result;
}

class SkipSegment {
  const SkipSegment({required this.start, this.end, this.category = ''});

  final Duration start;
  final Duration? end;

  /// Marker category reported by the provider (`intro`, `credits`, `recap`,
  /// `outro`, ...). Empty when the provider does not tag segments.
  final String category;

  bool contains(Duration position) {
    if (position < start) return false;
    if (end == null) return true;
    return position < end!;
  }

  factory SkipSegment.fromJson(Map<String, dynamic> json) {
    final startMs = _asInt(json['start_ms']) ?? 0;
    final endMs = _asInt(json['end_ms']);
    return SkipSegment(
      start: Duration(milliseconds: startMs < 0 ? 0 : startMs),
      end: endMs == null || endMs <= startMs
          ? null
          : Duration(milliseconds: endMs),
      category: _asString(json['category']).trim(),
    );
  }
}

class SkipMarkers {
  const SkipMarkers({
    this.type = '',
    this.intro = const [],
    this.credits = const [],
    this.segments = const [],
  });

  final String type;
  final List<SkipSegment> intro;
  final List<SkipSegment> credits;

  /// Category-tagged markers from extended providers (recap, preview, etc.).
  final List<SkipSegment> segments;

  bool get isEmpty => intro.isEmpty && credits.isEmpty && segments.isEmpty;
  bool get isNotEmpty => !isEmpty;

  factory SkipMarkers.fromJson(Map<String, dynamic> json) {
    List<SkipSegment> parse(Object? raw) {
      if (raw is! List) return const [];
      return raw
          .whereType<Map<String, dynamic>>()
          .map(SkipSegment.fromJson)
          .toList(growable: false);
    }

    return SkipMarkers(
      type: _asString(json['type']),
      intro: parse(json['intro']),
      credits: parse(json['credits']),
      segments: parse(json['segments']),
    );
  }
}

class TorrentCacheStats {
  const TorrentCacheStats({
    this.stat = '',
    this.statString = '',
    this.seeders = 0,
    this.peers = 0,
    this.downloadSpeed = 0,
    this.uploadSpeed = 0,
    this.preloadedBytes = 0,
    this.preloadSize = 0,
  });

  final String stat;
  final String statString;
  final int seeders;
  final int peers;

  /// Bytes per second.
  final int downloadSpeed;
  final int uploadSpeed;
  final int preloadedBytes;
  final int preloadSize;

  bool get hasAnyData =>
      stat.isNotEmpty ||
      statString.isNotEmpty ||
      seeders > 0 ||
      peers > 0 ||
      downloadSpeed > 0 ||
      preloadedBytes > 0 ||
      preloadSize > 0;

  double get preloadRatio =>
      preloadSize > 0 ? (preloadedBytes / preloadSize).clamp(0, 1) : 0;

  factory TorrentCacheStats.fromJson(Map<String, dynamic> json) {
    return TorrentCacheStats(
      stat: _asString(json['stat']),
      statString: _asString(json['stat_string']),
      seeders: _asInt(json['seeders']) ?? 0,
      peers: _asInt(json['peers']) ?? 0,
      downloadSpeed: _asInt(json['download_speed']) ?? 0,
      uploadSpeed: _asInt(json['upload_speed']) ?? 0,
      preloadedBytes: _asInt(json['preloaded_bytes']) ?? 0,
      preloadSize: _asInt(json['preload_size']) ?? 0,
    );
  }
}

class TorrentStreamResult {
  const TorrentStreamResult({
    required this.streamUrl,
    this.hash = '',
    this.title = '',
    this.fileIndex = 0,
    this.cacheProfile = const {},
    this.cacheStats,
  });

  final String streamUrl;
  final String hash;
  final String title;
  final int fileIndex;
  final Map<String, dynamic> cacheProfile;
  final TorrentCacheStats? cacheStats;

  factory TorrentStreamResult.fromJson(Map<String, dynamic> json) {
    final profile = json['cache_profile'];
    final stats = json['cache_stats'];
    return TorrentStreamResult(
      streamUrl: _asString(json['stream_url']),
      hash: _asString(json['hash']),
      title: _asString(json['title']),
      fileIndex: _asInt(json['file_index']) ?? 0,
      cacheProfile: profile is Map<String, dynamic> ? profile : const {},
      cacheStats: stats is Map<String, dynamic>
          ? TorrentCacheStats.fromJson(stats)
          : null,
    );
  }
}

/// Season of a series with its episode list (`/catalog/seasons`).
class MediaSeason {
  const MediaSeason({
    required this.seasonNumber,
    this.name = '',
    this.episodeCount = 0,
    this.airDate = '',
    this.posterUrl = '',
    this.episodes = const [],
  });

  final int seasonNumber;
  final String name;
  final int episodeCount;
  final String airDate;
  final String posterUrl;
  final List<MediaEpisode> episodes;

  factory MediaSeason.fromJson(Map<String, dynamic> json) {
    return MediaSeason(
      seasonNumber: _asInt(json['season_number']) ?? 0,
      name: _asString(json['name']),
      episodeCount: _asInt(json['episode_count']) ?? 0,
      airDate: _asString(json['air_date']),
      posterUrl: _asString(json['poster_url']),
      episodes: _asJsonMapList(json['episodes'])
          .map(MediaEpisode.fromJson)
          .toList(growable: false),
    );
  }
}

/// Single episode of a [MediaSeason].
class MediaEpisode {
  const MediaEpisode({
    required this.seasonNumber,
    required this.episodeNumber,
    this.name = '',
    this.overview = '',
    this.airDate = '',
    this.stillUrl = '',
    this.runtime = 0,
    this.rating = 0,
  });

  final int seasonNumber;
  final int episodeNumber;
  final String name;
  final String overview;
  final String airDate;
  final String stillUrl;
  final int runtime;

  /// Episode rating (TMDB-like 0..10 scale), 0 when unknown.
  final double rating;

  factory MediaEpisode.fromJson(Map<String, dynamic> json) {
    return MediaEpisode(
      seasonNumber: _asInt(json['season_number']) ?? 0,
      episodeNumber: _asInt(json['episode_number']) ?? 0,
      name: _asString(json['name']),
      overview: _asString(json['overview']),
      airDate: _asString(json['air_date']),
      stillUrl: _asString(json['still_url']),
      runtime: _asInt(json['runtime']) ?? 0,
      rating: _asDouble(json['rating']),
    );
  }
}

/// Trailer/featurette/clip attached to a title (`/catalog/videos`).
class MediaVideo {
  const MediaVideo({
    required this.key,
    this.name = '',
    this.site = '',
    this.type = '',
    this.official = false,
    this.language = '',
    this.publishedAt = '',
  });

  final String key;
  final String name;
  final String site;
  final String type;
  final bool official;
  final String language;
  final String publishedAt;

  factory MediaVideo.fromJson(Map<String, dynamic> json) {
    return MediaVideo(
      key: _asString(json['key']),
      name: _asString(json['name']),
      site: _asString(json['site']),
      type: _asString(json['type']),
      official: _asBool(json['official']),
      language: _asString(json['language']),
      publishedAt: _asString(json['published_at']),
    );
  }
}

/// Person (actor/director) search result (`/catalog/people?q=`).
class MediaPerson {
  const MediaPerson({
    required this.id,
    this.name = '',
    this.profileUrl = '',
    this.knownForDepartment = '',
    this.knownFor = const [],
  });

  final int id;
  final String name;
  final String profileUrl;
  final String knownForDepartment;
  final List<String> knownFor;

  factory MediaPerson.fromJson(Map<String, dynamic> json) {
    return MediaPerson(
      id: _asInt(json['id']) ?? 0,
      name: _asString(json['name']),
      profileUrl: _asString(json['profile_url']),
      knownForDepartment: _asString(json['known_for_department']),
      knownFor: _asStringList(json['known_for']),
    );
  }
}

/// Person details together with their works (`/catalog/people?id=`).
class PersonWorks {
  const PersonWorks({this.person, this.items = const []});

  final MediaPerson? person;
  final List<MediaCard> items;

  bool get isEmpty => person == null && items.isEmpty;
  bool get isNotEmpty => !isEmpty;

  factory PersonWorks.fromJson(Map<String, dynamic> json) {
    final rawPerson = _asJsonMap(json['person']);
    return PersonWorks(
      person: rawPerson == null ? null : MediaPerson.fromJson(rawPerson),
      items: _asJsonMapList(json['items'])
          .map(MediaCard.fromJson)
          .toList(growable: false),
    );
  }
}

/// Request entry of `/catalog/schedule` (one followed show).
class ScheduleShowRequest {
  const ScheduleShowRequest({
    required this.title,
    this.year = 0,
    this.mediaId = '',
  });

  final String title;
  final int year;
  final String mediaId;

  Map<String, dynamic> toJson() {
    final map = <String, dynamic>{'title': title.trim()};
    if (year > 0) map['year'] = year;
    if (mediaId.trim().isNotEmpty) map['media_id'] = mediaId.trim();
    return map;
  }
}

/// Upcoming episode of a followed show (`/catalog/schedule`).
class ScheduleEpisode {
  const ScheduleEpisode({
    required this.showTitle,
    required this.mediaId,
    required this.season,
    required this.episode,
    this.name = '',
    this.airdate = '',
    this.airtime = '',
    this.network = '',
    this.imageUrl = '',
    this.overview = '',
  });

  final String showTitle;
  final String mediaId;
  final int season;
  final int episode;
  final String name;
  final String airdate;
  final String airtime;
  final String network;
  final String imageUrl;
  final String overview;

  factory ScheduleEpisode.fromJson(Map<String, dynamic> json) {
    return ScheduleEpisode(
      showTitle: _asString(json['show_title']),
      mediaId: _asString(json['media_id']),
      season: _asInt(json['season']) ?? 0,
      episode: _asInt(json['episode']) ?? 0,
      name: _asString(json['name']),
      airdate: _asString(json['airdate']),
      airtime: _asString(json['airtime']),
      network: _asString(json['network']),
      imageUrl: _asString(json['image_url']),
      overview: _asString(json['overview']),
    );
  }
}

/// Episode release calendar plus popular titles (`/catalog/schedule`).
class ScheduleResult {
  const ScheduleResult({
    this.from = '',
    this.days = 0,
    this.episodes = const [],
    this.popular = const [],
  });

  final String from;
  final int days;
  final List<ScheduleEpisode> episodes;
  final List<MediaCard> popular;

  bool get isEmpty => episodes.isEmpty && popular.isEmpty;
  bool get isNotEmpty => !isEmpty;

  factory ScheduleResult.fromJson(Map<String, dynamic> json) {
    return ScheduleResult(
      from: _asString(json['from']),
      days: _asInt(json['days']) ?? 0,
      episodes: _asJsonMapList(json['episodes'])
          .map(ScheduleEpisode.fromJson)
          .toList(growable: false),
      popular: _asJsonMapList(json['popular'])
          .map(MediaCard.fromJson)
          .toList(growable: false),
    );
  }
}

/// Configured state of one scrobble provider (`/scrobble/status`).
class ScrobbleProviderStatus {
  const ScrobbleProviderStatus({required this.id, this.configured = false});

  final String id;
  final bool configured;

  factory ScrobbleProviderStatus.fromJson(Map<String, dynamic> json) {
    return ScrobbleProviderStatus(
      id: _asString(json['id']),
      configured: _asBool(json['configured']),
    );
  }
}

/// Scrobble capabilities of the Hub (`/scrobble/status`).
class ScrobbleStatus {
  const ScrobbleStatus({this.enabled = false, this.providers = const []});

  final bool enabled;
  final List<ScrobbleProviderStatus> providers;

  bool isConfigured(String providerId) => providers.any(
    (provider) => provider.id == providerId.trim() && provider.configured,
  );

  factory ScrobbleStatus.fromJson(Map<String, dynamic> json) {
    return ScrobbleStatus(
      enabled: _asBool(json['enabled']),
      providers: _asJsonMapList(json['providers'])
          .map(ScrobbleProviderStatus.fromJson)
          .toList(growable: false),
    );
  }
}

/// Watch-progress report sent to `/scrobble`.
class ScrobbleRequest {
  const ScrobbleRequest({
    required this.provider,
    required this.action,
    this.mediaType = '',
    this.title = '',
    this.year = 0,
    this.imdbId = '',
    this.tmdbId = 0,
    this.season = 0,
    this.episode = 0,
    this.progress = 0,
    this.duration = 0,
    this.shikimoriId = 0,
  });

  final String provider;
  final String action;
  final String mediaType;
  final String title;
  final int year;
  final String imdbId;
  final int tmdbId;
  final int season;
  final int episode;
  final double progress;
  final int duration;
  final int shikimoriId;

  Map<String, dynamic> toJson() {
    final map = <String, dynamic>{
      'provider': provider.trim(),
      'action': action.trim(),
    };
    if (mediaType.trim().isNotEmpty) map['media_type'] = mediaType.trim();
    if (title.trim().isNotEmpty) map['title'] = title.trim();
    if (year > 0) map['year'] = year;
    if (imdbId.trim().isNotEmpty) map['imdb_id'] = imdbId.trim();
    if (tmdbId > 0) map['tmdb_id'] = tmdbId;
    if (season > 0) map['season'] = season;
    if (episode > 0) map['episode'] = episode;
    if (progress > 0) map['progress'] = progress;
    if (duration > 0) map['duration'] = duration;
    if (shikimoriId > 0) map['shikimori_id'] = shikimoriId;
    return map;
  }
}

/// Result of a `/scrobble` report.
class ScrobbleResult {
  const ScrobbleResult({
    this.provider = '',
    this.sent = false,
    this.skipped = false,
    this.reason = '',
  });

  final String provider;
  final bool sent;
  final bool skipped;
  final String reason;

  factory ScrobbleResult.fromJson(Map<String, dynamic> json) {
    return ScrobbleResult(
      provider: _asString(json['provider']),
      sent: _asBool(json['sent']),
      skipped: _asBool(json['skipped']),
      reason: _asString(json['reason']),
    );
  }
}

/// Shared playback state of a SyncPlay room.
class SyncPlayState {
  const SyncPlayState({
    this.mediaTitle = '',
    this.mediaUrl = '',
    this.positionMs = 0,
    this.isPlaying = false,
    this.rate = 1,
    this.action = 'progress',
    this.updatedAtMs = 0,
  });

  final String mediaTitle;
  final String mediaUrl;
  final int positionMs;
  final bool isPlaying;
  final double rate;
  final String action;
  final int updatedAtMs;

  Map<String, dynamic> toJson() {
    return <String, dynamic>{
      'media_title': mediaTitle,
      'media_url': mediaUrl,
      'position_ms': positionMs,
      'is_playing': isPlaying,
      'rate': rate,
      'action': action,
      'updated_at_ms': updatedAtMs,
    };
  }

  factory SyncPlayState.fromJson(Map<String, dynamic> json) {
    final rawRate = json['rate'];
    final parsedRate = rawRate == null ? 1.0 : _asDouble(rawRate);
    final action = _asString(json['action']).trim();
    return SyncPlayState(
      mediaTitle: _asString(json['media_title']),
      mediaUrl: _asString(json['media_url']),
      positionMs: _asInt(json['position_ms']) ?? 0,
      isPlaying: _asBool(json['is_playing']),
      rate: parsedRate > 0 ? parsedRate : 1.0,
      action: action.isEmpty ? 'progress' : action,
      updatedAtMs: _asInt(json['updated_at_ms']) ?? 0,
    );
  }
}

/// SyncPlay room view (`/syncplay/rooms/{id}`).
class SyncPlayRoom {
  const SyncPlayRoom({
    required this.roomId,
    this.version = 0,
    this.state = const SyncPlayState(),
    this.members = 0,
    this.updatedAt = '',
    this.expiresAt = '',
  });

  final String roomId;
  final int version;
  final SyncPlayState state;
  final int members;
  final String updatedAt;
  final String expiresAt;

  factory SyncPlayRoom.fromJson(Map<String, dynamic> json) {
    final rawState = _asJsonMap(json['state']);
    return SyncPlayRoom(
      roomId: _asString(json['room_id']),
      version: _asInt(json['version']) ?? 0,
      state: rawState == null
          ? const SyncPlayState()
          : SyncPlayState.fromJson(rawState),
      members: _asInt(json['members']) ?? 0,
      updatedAt: _asString(json['updated_at']),
      expiresAt: _asString(json['expires_at']),
    );
  }
}

/// Response of `POST /syncplay/rooms`.
class SyncPlayCreateResult {
  const SyncPlayCreateResult({required this.room, required this.hostKey});

  final SyncPlayRoom room;
  final String hostKey;

  factory SyncPlayCreateResult.fromJson(Map<String, dynamic> json) {
    final rawRoom = _asJsonMap(json['room']);
    return SyncPlayCreateResult(
      room: rawRoom == null
          ? const SyncPlayRoom(roomId: '')
          : SyncPlayRoom.fromJson(rawRoom),
      hostKey: _asString(json['host_key']),
    );
  }
}

/// Response of `POST /syncplay/rooms/{id}/join`.
class SyncPlayJoinResult {
  const SyncPlayJoinResult({required this.memberId, required this.room});

  final String memberId;
  final SyncPlayRoom room;

  factory SyncPlayJoinResult.fromJson(Map<String, dynamic> json) {
    final rawRoom = _asJsonMap(json['room']);
    return SyncPlayJoinResult(
      memberId: _asString(json['member_id']),
      room: rawRoom == null
          ? const SyncPlayRoom(roomId: '')
          : SyncPlayRoom.fromJson(rawRoom),
    );
  }
}

/// Profile scope token (`POST /api/v1/profiles/session`).
///
/// Sent as the `X-Omni-Profile` header so the Hub can enforce the active
/// profile scope (for example the Kids rating white-list) server-side.
class ProfileSession {
  const ProfileSession({
    required this.token,
    required this.profileType,
    this.expiresAt,
  });

  final String token;
  final String profileType;
  final DateTime? expiresAt;

  factory ProfileSession.fromJson(Map<String, dynamic> json) {
    return ProfileSession(
      token: _asString(json['token']).trim(),
      profileType: _asString(json['profile_type']).trim(),
      expiresAt: _asDateTime(json['expires_at']),
    );
  }
}

/// EPG search hit (`GET /api/v1/iptv/programs/search`).
class ProgramHit {
  const ProgramHit({
    required this.channelId,
    this.channelName = '',
    this.title = '',
    this.description = '',
    this.start,
    this.stop,
  });

  final String channelId;
  final String channelName;
  final String title;
  final String description;
  final DateTime? start;
  final DateTime? stop;

  factory ProgramHit.fromJson(Map<String, dynamic> json) {
    return ProgramHit(
      channelId: _asString(json['channel_id']).trim(),
      channelName: _asString(json['channel_name']),
      title: _asString(json['title']),
      description: _asString(json['description']),
      start: _asDateTime(json['start']),
      stop: _asDateTime(json['stop']),
    );
  }
}
