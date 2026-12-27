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

  factory MediaCard.fromJson(Map<String, dynamic> json) {
    final tags = (json['ai_engine_tags'] as List?) ?? const [];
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
    );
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
      healthScore: _asDouble(json['health_score']),
    );
  }
}

class TorrentStreamResult {
  const TorrentStreamResult({
    required this.streamUrl,
    this.hash = '',
    this.cacheProfile = const {},
  });

  final String streamUrl;
  final String hash;
  final Map<String, dynamic> cacheProfile;

  factory TorrentStreamResult.fromJson(Map<String, dynamic> json) {
    final profile = json['cache_profile'];
    return TorrentStreamResult(
      streamUrl: _asString(json['stream_url']),
      hash: _asString(json['hash']),
      cacheProfile: profile is Map<String, dynamic> ? profile : const {},
    );
  }
}
