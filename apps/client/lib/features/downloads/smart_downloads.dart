import 'dart:convert';

import '../../api/hub_models.dart';
import '../../data/app_database.dart';
import '../../data/library_repository.dart';
import '../settings/playback_preferences.dart';
import 'download_manager.dart';

/// Resolves stream options for a series episode `(season, episode)`.
typedef SmartStreamResolver = Future<List<StreamOption>> Function(
  MediaCard card,
  int season,
  int episode,
);

/// Returns the next `(season, episode)` pair (which may cross into the next
/// season), or `null` when the series has no following episode.
typedef SmartNextEpisodeResolver =
    Future<({int season, int episode})?> Function(
      MediaCard card,
      int season,
      int episode,
    );

/// Result of a smart-download attempt (enqueue or skip with a Russian reason).
class SmartDownloadOutcome {
  const SmartDownloadOutcome({
    required this.enqueued,
    required this.skipped,
    required this.message,
    this.nextSeason,
    this.nextEpisode,
    this.taskId,
  });

  final bool enqueued;
  final bool skipped;

  /// Human-readable Russian status message for the UI.
  final String message;

  /// Season/episode of the enqueued next episode (when [enqueued]).
  final int? nextSeason;
  final int? nextEpisode;

  /// Download task ID created by [DownloadManager.enqueue].
  final String? taskId;
}

/// Automatically queues the next episode of a series after an episode
/// download completes ("Умные загрузки").
///
/// The feature is gated by [PlaybackPreferences.smartDownloadsEnabled]; the
/// chain context (series card, season, episode and consecutive auto-download
/// counter) is persisted per profile in the `smart_downloads` AppSettings
/// scope so the chain survives app restarts. The chain stops after
/// [maxAutoDownloadsPerChain] consecutive automatic downloads.
class SmartDownloadService {
  SmartDownloadService({
    required this.downloads,
    required this.library,
    required this.preferences,
    this.resolveStreams,
    this.nextEpisode,
    this.maxChain = maxAutoDownloadsPerChain,
  });

  static const String scope = 'smart_downloads';
  static const int maxAutoDownloadsPerChain = 5;
  static const int _contextVersion = 1;

  final DownloadManager downloads;
  final LibraryRepository library;
  final PlaybackPreferencesStore preferences;
  final SmartStreamResolver? resolveStreams;
  final SmartNextEpisodeResolver? nextEpisode;

  /// Maximum consecutive automatic downloads before the chain stops.
  final int maxChain;

  /// Handles a finished episode download: when smart downloads are enabled
  /// and a next episode exists, resolves streams, picks the first direct
  /// HTTP/HLS option and enqueues it.
  ///
  /// [season]/[episode] describe the completed episode; when omitted they are
  /// read from the persisted chain context (or [card] is reconstructed from
  /// it). Returns a skipped outcome with a Russian message when the feature is
  /// disabled, the task is not finished, the chain limit is reached, the next
  /// episode is already queued/active or no suitable stream exists.
  Future<SmartDownloadOutcome> onEpisodeDownloadCompleted({
    required DownloadTask task,
    MediaCard? card,
    int? season,
    int? episode,
  }) async {
    final prefs = await preferences.load();
    if (!prefs.smartDownloadsEnabled) {
      return _skipped('Умные загрузки выключены');
    }
    if (task.status != 'done') {
      return _skipped('Загрузка ещё не завершена');
    }
    final profile = task.profileType.trim().isEmpty
        ? downloads.profileType.trim()
        : task.profileType.trim();
    if (profile.isEmpty) {
      return _skipped('Профиль не указан');
    }
    final stored = await _readContext(profile, task.mediaId);
    final effectiveCard = card ?? stored?.card ?? _cardFromTask(task);
    final effectiveSeason = season ?? stored?.season;
    final effectiveEpisode = episode ?? stored?.episode;
    if (effectiveSeason == null ||
        effectiveEpisode == null ||
        effectiveSeason <= 0 ||
        effectiveEpisode <= 0) {
      return _skipped('Не удалось определить номер серии');
    }
    final chain = stored?.chain ?? 0;
    if (chain >= maxChain) {
      return _skipped('Достигнут лимит автозагрузки серий ($maxChain)');
    }
    return _enqueueNext(
      card: effectiveCard,
      season: effectiveSeason,
      episode: effectiveEpisode,
      profileType: profile,
      chain: chain,
    );
  }

  /// Explicitly enqueues the episode after `(season, episode)` ("Скачать
  /// следующую серию").
  ///
  /// Uses the persisted chain counter for [card.id] so a manual start still
  /// limits consecutive automatic downloads to [maxChain].
  Future<SmartDownloadOutcome> enqueueNextEpisode({
    required MediaCard card,
    required int season,
    required int episode,
    String? profileType,
  }) async {
    // Explicit manual action ("Скачать следующую серию"): it works even when
    // the automatic chain toggle is off. The toggle only gates the automatic
    // continuation triggered by onEpisodeDownloadCompleted.
    final profile = (profileType ?? downloads.profileType).trim();
    if (profile.isEmpty) {
      return _skipped('Профиль не указан');
    }
    if (season <= 0 || episode <= 0) {
      return _skipped('Не удалось определить номер серии');
    }
    final stored = await _readContext(profile, card.id);
    final chain = stored?.chain ?? 0;
    if (chain >= maxChain) {
      return _skipped('Достигнут лимит автозагрузки серий ($maxChain)');
    }
    return _enqueueNext(
      card: card,
      season: season,
      episode: episode,
      profileType: profile,
      chain: chain,
    );
  }

  Future<SmartDownloadOutcome> _enqueueNext({
    required MediaCard card,
    required int season,
    required int episode,
    required String profileType,
    required int chain,
  }) async {
    if (chain >= maxChain) {
      return _skipped('Достигнут лимит автозагрузки серий ($maxChain)');
    }
    int nextSeason = season;
    int next = episode + 1;
    try {
      final resolver = nextEpisode;
      if (resolver != null) {
        final resolved = await resolver(card, season, episode);
        if (resolved == null) {
          return _skipped('Следующая серия не найдена');
        }
        nextSeason = resolved.season;
        next = resolved.episode;
      }
    } catch (error) {
      return _skipped(
        'Не удалось определить следующую серию: ${_shortError(error)}',
      );
    }
    if (next <= 0 || nextSeason <= 0) {
      return _skipped('Следующая серия не найдена');
    }
    final existing = await library.listDownloads(profileType);
    final busy = existing.any(
      (task) =>
          task.mediaId == card.id &&
          (task.status == 'queued' ||
              task.status == 'active' ||
              task.status == 'paused'),
    );
    if (busy) {
      return _skipped('Следующая серия уже в очереди загрузок');
    }
    final resolver = resolveStreams;
    if (resolver == null) {
      return _skipped('Нет подходящего потока для скачивания');
    }
    List<StreamOption> options;
    try {
      options = await resolver(card, nextSeason, next);
    } catch (error) {
      return _skipped('Не удалось получить потоки: ${_shortError(error)}');
    }
    StreamOption? best;
    for (final option in options) {
      if (option.isDirectHttp) {
        best = option;
        break;
      }
    }
    if (best == null) {
      return _skipped('Нет подходящего потока для скачивания');
    }
    final title = '${card.title} — S${nextSeason}E$next';
    final enqueuedTask = await downloads.enqueue(
      mediaId: card.id,
      title: title,
      url: best.playUrl,
      posterUrl: card.posterUrl,
      sourceLabel: best.providerName,
      profileType: profileType,
    );
    if (enqueuedTask == null) {
      return _skipped(downloads.error ?? 'Не удалось добавить загрузку');
    }
    if (enqueuedTask.status == 'done') {
      return _skipped('Этот поток уже скачан');
    }
    await _writeContext(
      profileType: profileType,
      card: card,
      season: nextSeason,
      episode: next,
      chain: chain + 1,
    );
    return SmartDownloadOutcome(
      enqueued: true,
      skipped: false,
      message: 'Следующая серия добавлена в загрузки: $title',
      nextSeason: nextSeason,
      nextEpisode: next,
      taskId: enqueuedTask.id,
    );
  }

  Future<void> _writeContext({
    required String profileType,
    required MediaCard card,
    required int season,
    required int episode,
    required int chain,
  }) async {
    final payload = <String, dynamic>{
      'version': _contextVersion,
      'media_id': card.id,
      'title': card.title,
      'poster_url': card.posterUrl,
      'media_type': card.mediaType,
      'category': card.category,
      'imdb_id': card.imdbId,
      'original_title': card.originalTitle,
      'year': card.year,
      if (card.kpId != null) 'kp_id': card.kpId,
      if (card.tmdbId != null) 'tmdb_id': card.tmdbId,
      'source_url': card.sourceUrl,
      'season': season,
      'episode': episode,
      'chain': chain,
    };
    await library.setSetting(profileType, scope, card.id, jsonEncode(payload));
  }

  Future<_SmartSeriesContext?> _readContext(
    String profile,
    String mediaId,
  ) async {
    final raw = await library.getSetting(profile, scope, mediaId);
    if (raw == null || raw.trim().isEmpty) return null;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map) return null;
      final map = Map<String, dynamic>.from(decoded);
      final season = _asInt(map['season']);
      final episode = _asInt(map['episode']);
      if (season == null || episode == null || season <= 0 || episode <= 0) {
        return null;
      }
      final storedId = _asString(map['media_id']).trim();
      final card = MediaCard(
        id: storedId.isNotEmpty ? storedId : mediaId,
        mediaType: _asString(map['media_type']),
        category: _asString(map['category']),
        title: _asString(map['title']),
        tmdbId: _asInt(map['tmdb_id']),
        kpId: _asInt(map['kp_id']),
        imdbId: _asString(map['imdb_id']),
        originalTitle: _asString(map['original_title']),
        year: _asInt(map['year']) ?? 0,
        posterUrl: _asString(map['poster_url']),
        sourceUrl: _asString(map['source_url']),
      );
      final chain = _asInt(map['chain']) ?? 0;
      return _SmartSeriesContext(
        card: card,
        season: season,
        episode: episode,
        chain: chain < 0 ? 0 : chain,
      );
    } catch (_) {
      return null;
    }
  }

  static MediaCard _cardFromTask(DownloadTask task) => MediaCard(
    id: task.mediaId,
    mediaType: 'series',
    category: '',
    title: task.title,
    posterUrl: task.posterUrl,
  );

  static int? _asInt(Object? value) {
    if (value is int) return value;
    if (value is num) return value.toInt();
    if (value is String) return int.tryParse(value.trim());
    return null;
  }

  static String _asString(Object? value) =>
      value == null ? '' : value.toString();

  static String _shortError(Object error) {
    final text = error.toString().replaceAll(RegExp(r'\s+'), ' ').trim();
    if (text.length <= 160) return text;
    return '${text.substring(0, 160)}…';
  }

  static SmartDownloadOutcome _skipped(String message) =>
      SmartDownloadOutcome(enqueued: false, skipped: true, message: message);
}

class _SmartSeriesContext {
  const _SmartSeriesContext({
    required this.card,
    required this.season,
    required this.episode,
    required this.chain,
  });

  final MediaCard card;
  final int season;
  final int episode;
  final int chain;
}
