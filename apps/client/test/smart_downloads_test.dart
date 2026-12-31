import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:drift/drift.dart' show Value, driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/downloads/download_manager.dart';
import 'package:omnicinema/features/downloads/download_storage.dart';
import 'package:omnicinema/features/downloads/smart_downloads.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

class _MemorySink implements DownloadSink {
  _MemorySink(this._storage, this._path);

  final _MemoryDownloadStorage _storage;
  final String _path;
  final BytesBuilder _builder = BytesBuilder(copy: false);

  @override
  void add(List<int> chunk) => _builder.add(chunk);

  @override
  Future<void> close() async {
    _storage.files[_path] = _builder.takeBytes();
  }

  @override
  Future<void> abort() async {
    _builder.clear();
  }
}

class _MemoryDownloadStorage implements DownloadStorage {
  final Map<String, List<int>> files = {};
  final List<String> createdDirectories = [];

  @override
  bool get supported => true;

  @override
  bool get allowsCustomDirectory => false;

  @override
  Future<String> defaultDirectory(String profileType) async =>
      '/mem/$profileType';

  @override
  Future<bool> fileExists(String path) async => files.containsKey(path);

  @override
  Future<int> fileLength(String path) async => files[path]?.length ?? 0;

  @override
  Future<void> deleteFile(String path) async {
    files.remove(path);
  }

  @override
  Future<void> rename(String from, String to) async {
    final data = files.remove(from);
    if (data != null) files[to] = data;
  }

  @override
  Future<void> createDirectory(String dirPath) async {
    createdDirectories.add(dirPath);
  }

  @override
  Future<DownloadSink> openWrite(String path, {bool append = false}) async {
    if (!append) files.remove(path);
    return _MemorySink(this, path);
  }
}

class _MapHttpClient extends http.BaseClient {
  _MapHttpClient(this.resources);

  final Map<String, List<int>> resources;
  final List<Uri> requested = [];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    requested.add(request.url);
    final data = resources[request.url.path];
    if (data == null) {
      return http.StreamedResponse(Stream.value(const <int>[]), 404);
    }
    return http.StreamedResponse(
      Stream.value(data),
      200,
      contentLength: data.length,
      headers: {'etag': '"v1"', 'accept-ranges': 'bytes'},
    );
  }
}

Future<void> _waitFor(bool Function() condition, {int attempts = 400}) async {
  for (var i = 0; i < attempts; i++) {
    if (condition()) return;
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
  fail('Условие не выполнено за отведённое время');
}

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  const seriesCard = MediaCard(
    id: 'tmdb:1396',
    mediaType: 'series',
    category: 'series',
    title: 'Во все тяжкие',
    imdbId: 'tt0903747',
    year: 2008,
    posterUrl: 'https://img.example/bb.jpg',
  );

  late AppDatabase db;
  late LibraryRepository library;
  late _MemoryDownloadStorage storage;
  late _MapHttpClient client;

  setUp(() {
    db = openMemoryDatabase();
    library = LibraryRepository(db);
    storage = _MemoryDownloadStorage();
    client = _MapHttpClient({
      for (var e = 1; e <= 8; e++) '/s1e$e.mp4': List<int>.filled(16, e),
      '/movie.mp4': [1, 2, 3],
      '/movie2.mp4': [4, 5, 6],
    });
  });

  tearDown(() async {
    await db.close();
  });

  Future<DownloadManager> newManager() async {
    final manager = DownloadManager(
      library: library,
      client: client,
      storage: storage,
      checkTvVariant: false,
    );
    await manager.init(profileType: 'standard');
    return manager;
  }

  List<StreamOption> hlsOptions(int season, int episode) => [
    StreamOption(
      sourceId: 'torrent:$season:$episode',
      providerName: 'rutracker',
      sourceType: 'torrent',
      title: 'Во все тяжкие S${season}E$episode',
      quality: '1080p',
      playUrl: 'magnet:?xt=urn:btih:abc',
      magnetUri: 'magnet:?xt=urn:btih:abc',
    ),
    StreamOption(
      sourceId: 'kodik:$season:$episode',
      providerName: 'kodik',
      sourceType: 'hls',
      title: 'Во все тяжкие S${season}E$episode',
      quality: '1080p',
      playUrl: 'https://cdn.example/s${season}e$episode.mp4',
    ),
  ];

  Future<DownloadTask> seedDoneTask({
    String id = 'done-seed',
    String mediaId = 'tmdb:1396',
    String title = 'Во все тяжкие — S1E1',
    String url = 'https://cdn.example/seed.mp4',
  }) async {
    await library.upsertDownload(
      DownloadTasksCompanion.insert(
        id: id,
        profileType: 'standard',
        mediaId: mediaId,
        title: title,
        posterUrl: Value(seriesCard.posterUrl),
        url: url,
        filePath: '/mem/standard/$id.mp4',
        status: const Value('done'),
        createdAt: 1,
        updatedAt: 1,
      ),
    );
    return (await library.getDownload(id))!;
  }

  MemoryPlaybackPreferencesStore enabledPrefs() =>
      MemoryPlaybackPreferencesStore(
        const PlaybackPreferences(smartDownloadsEnabled: true),
      );

  test(
    'enqueues the next episode picking the first direct HTTP option',
    () async {
      final manager = await newManager();
      addTearDown(manager.dispose);
      final service = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async =>
            hlsOptions(season, episode),
      );
      final done = await seedDoneTask();
      final outcome = await service.onEpisodeDownloadCompleted(
        task: done,
        card: seriesCard,
        season: 1,
        episode: 1,
      );
      expect(outcome.enqueued, isTrue);
      expect(outcome.skipped, isFalse);
      expect(outcome.nextSeason, 1);
      expect(outcome.nextEpisode, 2);
      expect(outcome.taskId, isNotNull);
      expect(outcome.message, contains('S1E2'));

      final next = (await library.getDownload(outcome.taskId!))!;
      expect(next.mediaId, seriesCard.id);
      expect(next.title, 'Во все тяжкие — S1E2');
      expect(next.posterUrl, seriesCard.posterUrl);
      expect(next.sourceLabel, 'kodik');
      expect(next.url, 'https://cdn.example/s1e2.mp4');
      expect(next.profileType, 'standard');

      // Chain context is persisted in AppSettings.
      final rawContext = await library.getSetting(
        'standard',
        SmartDownloadService.scope,
        seriesCard.id,
      );
      expect(rawContext, isNotNull);
      final context = jsonDecode(rawContext!) as Map<String, dynamic>;
      expect(context['media_id'], seriesCard.id);
      expect(context['title'], seriesCard.title);
      expect(context['poster_url'], seriesCard.posterUrl);
      expect(context['season'], 1);
      expect(context['episode'], 2);
      expect(context['chain'], 1);

      await manager.settle();
      final finished = (await library.getDownload(outcome.taskId!))!;
      expect(finished.status, 'done');
      expect(client.requested.map((u) => u.path), contains('/s1e2.mp4'));
      expect(storage.files.keys.any((p) => p.endsWith('.mp4')), isTrue);
    },
  );

  test('skips when smart downloads are disabled', () async {
    final manager = await newManager();
    addTearDown(manager.dispose);
    var resolverCalls = 0;
    final service = SmartDownloadService(
      downloads: manager,
      library: library,
      preferences: MemoryPlaybackPreferencesStore(),
      resolveStreams: (card, season, episode) async {
        resolverCalls++;
        return hlsOptions(season, episode);
      },
    );
    final done = await seedDoneTask();
    final outcome = await service.onEpisodeDownloadCompleted(
      task: done,
      card: seriesCard,
      season: 1,
      episode: 1,
    );
    expect(outcome.skipped, isTrue);
    expect(outcome.enqueued, isFalse);
    expect(outcome.message, 'Умные загрузки выключены');
    // The manual "Скачать следующую серию" action is not gated by the
    // automatic-chain toggle and still enqueues the next episode.
    final direct = await service.enqueueNextEpisode(
      card: seriesCard,
      season: 1,
      episode: 1,
    );
    expect(direct.enqueued, isTrue, reason: direct.message);
    expect(direct.nextEpisode, 2);
    expect(resolverCalls, 1);
    await manager.settle();
    expect(await library.listDownloads('standard'), hasLength(2));
  });

  test('skips when the task is not completed or episode is unknown', () async {
    final manager = await newManager();
    addTearDown(manager.dispose);
    final service = SmartDownloadService(
      downloads: manager,
      library: library,
      preferences: enabledPrefs(),
      resolveStreams: (card, season, episode) async =>
          hlsOptions(season, episode),
    );
    await library.upsertDownload(
      DownloadTasksCompanion.insert(
        id: 'dl-active',
        profileType: 'standard',
        mediaId: seriesCard.id,
        title: 'Во все тяжкие — S1E1',
        url: 'https://cdn.example/s1e1.mp4',
        filePath: '/mem/standard/active.mp4',
        status: const Value('active'),
        createdAt: 2,
        updatedAt: 2,
      ),
    );
    final active = (await library.getDownload('dl-active'))!;
    final notDone = await service.onEpisodeDownloadCompleted(
      task: active,
      card: seriesCard,
      season: 1,
      episode: 1,
    );
    expect(notDone.skipped, isTrue);
    expect(notDone.message, 'Загрузка ещё не завершена');

    final done = await seedDoneTask(
      id: 'done-movie',
      mediaId: 'yts:1',
      title: 'Фильм',
    );
    final unknown = await service.onEpisodeDownloadCompleted(task: done);
    expect(unknown.skipped, isTrue);
    expect(unknown.message, 'Не удалось определить номер серии');
    expect(await library.listDownloads('standard'), hasLength(2));
  });

  test('skips when a download for the series is already queued', () async {
    final manager = await newManager();
    addTearDown(manager.dispose);
    final service = SmartDownloadService(
      downloads: manager,
      library: library,
      preferences: enabledPrefs(),
      resolveStreams: (card, season, episode) async =>
          hlsOptions(season, episode),
    );
    final done = await seedDoneTask();
    await library.upsertDownload(
      DownloadTasksCompanion.insert(
        id: 'dl-busy',
        profileType: 'standard',
        mediaId: seriesCard.id,
        title: 'Во все тяжкие — S1E2',
        url: 'https://cdn.example/s1e2.mp4',
        filePath: '/mem/standard/busy.mp4',
        status: const Value('queued'),
        createdAt: 5,
        updatedAt: 5,
      ),
    );
    final outcome = await service.onEpisodeDownloadCompleted(
      task: done,
      card: seriesCard,
      season: 1,
      episode: 1,
    );
    expect(outcome.skipped, isTrue);
    expect(outcome.enqueued, isFalse);
    expect(outcome.message, contains('уже в очереди загрузок'));
    expect(await library.listDownloads('standard'), hasLength(2));
  });

  test(
    'skips on resolver errors, missing streams and missing next episode',
    () async {
      final manager = await newManager();
      addTearDown(manager.dispose);
      final done = await seedDoneTask();

      final failing = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async =>
            throw StateError('boom'),
      );
      final errorOutcome = await failing.onEpisodeDownloadCompleted(
        task: done,
        card: seriesCard,
        season: 1,
        episode: 1,
      );
      expect(errorOutcome.skipped, isTrue);
      expect(errorOutcome.message, contains('Не удалось получить потоки'));
      expect(errorOutcome.message, contains('boom'));

      final torrentOnly = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async => [
          StreamOption(
            sourceId: 'torrent:1',
            providerName: 'rutracker',
            sourceType: 'torrent',
            title: 'Торрент',
            quality: '1080p',
            playUrl: 'https://cdn.example/s1e2.mp4',
            magnetUri: 'magnet:?xt=urn:btih:abc',
          ),
        ],
      );
      final noStream = await torrentOnly.onEpisodeDownloadCompleted(
        task: done,
        card: seriesCard,
        season: 1,
        episode: 1,
      );
      expect(noStream.skipped, isTrue);
      expect(noStream.message, 'Нет подходящего потока для скачивания');

      final noResolver = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
      );
      final noResolverOutcome = await noResolver.onEpisodeDownloadCompleted(
        task: done,
        card: seriesCard,
        season: 1,
        episode: 1,
      );
      expect(noResolverOutcome.skipped, isTrue);
      expect(
        noResolverOutcome.message,
        'Нет подходящего потока для скачивания',
      );

      final noNext = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async =>
            hlsOptions(season, episode),
        nextEpisode: (card, season, episode) async => null,
      );
      final lastEpisode = await noNext.onEpisodeDownloadCompleted(
        task: done,
        card: seriesCard,
        season: 1,
        episode: 12,
      );
      expect(lastEpisode.skipped, isTrue);
      expect(lastEpisode.message, 'Следующая серия не найдена');
      expect(await library.listDownloads('standard'), hasLength(1));
    },
  );

  test('chain stops after five consecutive automatic downloads', () async {
    final manager = await newManager();
    addTearDown(manager.dispose);
    final service = SmartDownloadService(
      downloads: manager,
      library: library,
      preferences: enabledPrefs(),
      resolveStreams: (card, season, episode) async =>
          hlsOptions(season, episode),
    );
    var completed = await seedDoneTask();
    final outcomes = <SmartDownloadOutcome>[];
    var outcome = await service.onEpisodeDownloadCompleted(
      task: completed,
      card: seriesCard,
      season: 1,
      episode: 1,
    );
    outcomes.add(outcome);
    for (var i = 0; i < 4; i++) {
      expect(outcome.enqueued, isTrue, reason: 'step $i: ${outcome.message}');
      await manager.settle();
      completed = (await library.getDownload(outcome.taskId!))!;
      expect(completed.status, 'done');
      outcome = await service.onEpisodeDownloadCompleted(task: completed);
      outcomes.add(outcome);
    }
    expect(outcomes.map((o) => o.nextEpisode).toList(), [2, 3, 4, 5, 6]);
    expect(outcomes.every((o) => o.enqueued), isTrue);
    await manager.settle();
    final lastCompleted = (await library.getDownload(outcome.taskId!))!;
    final stopped = await service.onEpisodeDownloadCompleted(
      task: lastCompleted,
    );
    expect(stopped.skipped, isTrue);
    expect(stopped.enqueued, isFalse);
    expect(stopped.message, contains('Достигнут лимит автозагрузки серий (5)'));
    final downloads = await library.listDownloads('standard');
    // Seed + five automatically queued episodes.
    expect(downloads, hasLength(6));
  });

  test(
    'enqueueNextEpisode uses the stored chain counter and profile',
    () async {
      final manager = await newManager();
      addTearDown(manager.dispose);
      final service = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async =>
            hlsOptions(season, episode),
        nextEpisode: (card, season, episode) async =>
            (season: season, episode: episode + 1),
      );
      final first = await service.enqueueNextEpisode(
        card: seriesCard,
        season: 1,
        episode: 1,
      );
      expect(first.enqueued, isTrue);
      expect(first.nextEpisode, 2);
      await manager.settle();
      final stored = jsonDecode(
        (await library.getSetting(
          'standard',
          SmartDownloadService.scope,
          seriesCard.id,
        ))!,
      ) as Map<String, dynamic>;
      expect(stored['chain'], 1);
      expect(stored['episode'], 2);
      // Calling it again while the chain is under the limit advances the chain.
      final second = await service.enqueueNextEpisode(
        card: seriesCard,
        season: 1,
        episode: 2,
        profileType: 'standard',
      );
      expect(second.enqueued, isTrue);
      expect(second.nextEpisode, 3);
      final storedAgain = jsonDecode(
        (await library.getSetting(
          'standard',
          SmartDownloadService.scope,
          seriesCard.id,
        ))!,
      ) as Map<String, dynamic>;
      expect(storedAgain['chain'], 2);
      expect(storedAgain['episode'], 3);
      await manager.settle();
    },
  );

  test(
    'enqueueNextEpisode keeps the next season returned by the resolver',
    () async {
      final manager = await newManager();
      addTearDown(manager.dispose);
      int? resolvedSeason;
      int? resolvedEpisode;
      final service = SmartDownloadService(
        downloads: manager,
        library: library,
        preferences: enabledPrefs(),
        resolveStreams: (card, season, episode) async {
          resolvedSeason = season;
          resolvedEpisode = episode;
          return hlsOptions(season, episode);
        },
        nextEpisode: (card, season, episode) async =>
            (season: season + 1, episode: 1),
      );
      final outcome = await service.enqueueNextEpisode(
        card: seriesCard,
        season: 1,
        episode: 10,
      );
      expect(outcome.enqueued, isTrue, reason: outcome.message);
      expect(outcome.nextSeason, 2);
      expect(outcome.nextEpisode, 1);
      expect(resolvedSeason, 2);
      expect(resolvedEpisode, 1);
      final downloads = await library.listDownloads('standard');
      final task = downloads.single;
      expect(task.title, contains('S2E1'));
      expect(task.url, contains('s2e1'));
      final stored = jsonDecode(
        (await library.getSetting(
          'standard',
          SmartDownloadService.scope,
          seriesCard.id,
        ))!,
      ) as Map<String, dynamic>;
      expect(stored['season'], 2);
      expect(stored['episode'], 1);
      await manager.settle();
    },
  );

  test(
    'download completion listener fires once per task and isolates errors',
    () async {
      final manager = await newManager();
      addTearDown(manager.dispose);
      final received = <String>[];
      var throwingCalls = 0;

      void throwingListener(DownloadTask task) {
        throwingCalls++;
        throw StateError('listener failure');
      }

      void recordingListener(DownloadTask task) {
        received.add(task.id);
      }

      manager.addCompletionListener(throwingListener);
      manager.addCompletionListener(recordingListener);
      manager.addCompletionListener(recordingListener);

      final first = await manager.enqueue(
        mediaId: 'movie:1',
        title: 'Фильм',
        url: 'https://cdn.example/movie.mp4',
      );
      expect(first, isNotNull);
      await manager.settle();
      expect(throwingCalls, 1);
      expect(received, [first!.id]);
      expect((await library.getDownload(first.id))!.status, 'done');

      // Repeated settle / reads never notify the same task twice.
      await manager.settle();
      expect(received, [first.id]);
      expect(throwingCalls, 1);

      manager.removeCompletionListener(recordingListener);
      manager.removeCompletionListener(throwingListener);
      final second = await manager.enqueue(
        mediaId: 'movie:2',
        title: 'Фильм 2',
        url: 'https://cdn.example/movie2.mp4',
      );
      await manager.settle();
      expect(received, [first.id]);
      expect(throwingCalls, 1);
      expect((await library.getDownload(second!.id))!.status, 'done');
    },
  );

  test('completion listener drives the chain end to end', () async {
    final manager = await newManager();
    addTearDown(manager.dispose);
    final service = SmartDownloadService(
      downloads: manager,
      library: library,
      preferences: enabledPrefs(),
      resolveStreams: (card, season, episode) async =>
          hlsOptions(season, episode),
    );
    final triggered = <String>[];
    final outcomes = <SmartDownloadOutcome>[];
    manager.addCompletionListener((task) {
      triggered.add(task.id);
      if (task.mediaId == seriesCard.id && task.title.endsWith('S1E1')) {
        unawaited(
          service
              .onEpisodeDownloadCompleted(
                task: task,
                card: seriesCard,
                season: 1,
                episode: 1,
              )
              .then(outcomes.add),
        );
      }
    });
    final seed = await manager.enqueue(
      mediaId: seriesCard.id,
      title: 'Во все тяжкие — S1E1',
      url: 'https://cdn.example/s1e1.mp4',
      posterUrl: seriesCard.posterUrl,
    );
    expect(seed, isNotNull);
    await manager.settle();
    await _waitFor(() => outcomes.isNotEmpty);
    expect(triggered.first, seed!.id);
    expect(outcomes.single.enqueued, isTrue);
    expect(outcomes.single.nextEpisode, 2);
    await _waitFor(
      () => manager.tasks.any((task) => task.title.endsWith('S1E2')),
    );
    await manager.settle();
    final nextTask = manager.tasks.firstWhere(
      (task) => task.title.endsWith('S1E2'),
    );
    expect(nextTask.status, 'done');
    expect(triggered, [seed.id, nextTask.id]);
    // The listener only triggers on S1E1, so the chain stops here.
    await manager.settle();
    expect(triggered, hasLength(2));
    expect(await library.listDownloads('standard'), hasLength(2));
  });
}
