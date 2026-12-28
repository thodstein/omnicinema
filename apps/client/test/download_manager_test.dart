import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:omnicinema/data/app_database.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/downloads/download_manager.dart';
import 'package:omnicinema/features/downloads/download_storage.dart';
import 'package:omnicinema/features/downloads/hls_playlist.dart';

class FsTestStorage implements DownloadStorage {
  FsTestStorage(this.root, {this.supported = true});

  final Directory root;
  @override
  final bool supported;

  @override
  bool get allowsCustomDirectory => supported;

  @override
  Future<String> defaultDirectory(String profileType) async {
    final dir = Directory('${root.path}/$profileType');
    await dir.create(recursive: true);
    return dir.path;
  }

  @override
  Future<bool> fileExists(String path) => File(path).exists();

  @override
  Future<int> fileLength(String path) async {
    final file = File(path);
    return await file.exists() ? file.length() : 0;
  }

  @override
  Future<void> deleteFile(String path) async {
    final file = File(path);
    if (await file.exists()) await file.delete();
  }

  @override
  Future<void> rename(String from, String to) async {
    await File(from).rename(to);
  }

  @override
  Future<void> createDirectory(String dirPath) =>
      Directory(dirPath).create(recursive: true);

  @override
  Future<DownloadSink> openWrite(String path, {bool append = false}) async {
    final sink = File(path)
        .openWrite(mode: append ? FileMode.append : FileMode.write);
    return _FsSink(sink);
  }
}

class _FsSink implements DownloadSink {
  _FsSink(this.sink);
  final IOSink sink;

  @override
  void add(List<int> chunk) => sink.add(chunk);

  @override
  Future<void> close() async {
    await sink.flush();
    await sink.close();
  }

  @override
  Future<void> abort() async {
    try {
      await sink.close();
    } catch (_) {}
  }
}

/// Serves in-memory resources with optional Range support and failure modes.
class RangeTestClient extends http.BaseClient {
  RangeTestClient(this.resources, {this.range = true});

  final Map<String, List<int>> resources;
  bool range;
  int statusOverride = 0;
  final List<http.BaseRequest> requests = [];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    requests.add(request);
    final path = request.url.path;
    final data = resources[path];
    if (data == null) {
      return http.StreamedResponse(Stream.value(const []), 404);
    }
    if (statusOverride != 0) {
      return http.StreamedResponse(Stream.value(const []), statusOverride);
    }
    final rangeHeader = request.headers['Range'];
    if (range && rangeHeader != null) {
      final start = int.parse(
        RegExp(r'bytes=(\d+)-').firstMatch(rangeHeader)!.group(1)!,
      );
      final slice = data.sublist(start);
      return http.StreamedResponse(
        Stream.fromIterable(_chunks(slice)),
        206,
        contentLength: slice.length,
        headers: {
          'content-range': 'bytes $start-${data.length - 1}/${data.length}',
          'accept-ranges': 'bytes',
          'etag': '"v1"',
        },
      );
    }
    return http.StreamedResponse(
      Stream.fromIterable(_chunks(data)),
      200,
      contentLength: data.length,
      headers: {if (range) 'accept-ranges': 'bytes', 'etag': '"v1"'},
    );
  }

  static Iterable<List<int>> _chunks(List<int> data) sync* {
    const size = 1024;
    for (var i = 0; i < data.length; i += size) {
      yield data.sublist(i, i + size > data.length ? data.length : i + size);
    }
  }
}

/// Streams a controllable first chunk and then finishes on [finish].
class PausableClient extends http.BaseClient {
  PausableClient(this.totalBytes);
  final List<int> totalBytes;
  final Completer<void> release = Completer<void>();
  List<int>? firstChunk;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    if (request.headers.containsKey('Range')) {
      final start = int.parse(
        RegExp(r'bytes=(\d+)-')
            .firstMatch(request.headers['Range']!)!
            .group(1)!,
      );
      final slice = totalBytes.sublist(start);
      return http.StreamedResponse(
        Stream.fromIterable([slice]),
        206,
        contentLength: slice.length,
        headers: {
          'content-range':
              'bytes $start-${totalBytes.length - 1}/${totalBytes.length}',
          'accept-ranges': 'bytes',
        },
      );
    }
    final controller = StreamController<List<int>>();
    firstChunk = totalBytes.sublist(0, totalBytes.length ~/ 2);
    controller.add(firstChunk!);
    unawaited(
      release.future.then((_) async {
        if (!controller.isClosed) {
          controller.add(totalBytes.sublist(firstChunk!.length));
          await controller.close();
        }
      }),
    );
    return http.StreamedResponse(
      controller.stream,
      200,
      contentLength: totalBytes.length,
      headers: {'accept-ranges': 'bytes'},
    );
  }
}

List<int> _pattern(int length) => List.generate(length, (i) => i % 251);

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  late Directory tempDir;
  late AppDatabase db;
  late LibraryRepository repo;

  setUp(() async {
    tempDir = await Directory.systemTemp.createTemp('omnicinema_dl_');
    db = openMemoryDatabase();
    repo = LibraryRepository(db);
  });

  tearDown(() async {
    await db.close();
    if (await tempDir.exists()) await tempDir.delete(recursive: true);
  });

  test('downloads direct file, persists to DB and reports done', () async {
    final data = _pattern(5000);
    final client = RangeTestClient({'/movie.mp4': data});
    final storage = FsTestStorage(tempDir);
    final manager = DownloadManager(
      library: repo,
      client: client,
      storage: storage,
      checkTvVariant: false,
    );
    await manager.init(profileType: 'standard');
    expect(manager.supported, isTrue);
    final task = await manager.enqueue(
      mediaId: 'yts:1',
      title: 'Матрица',
      url: 'https://cdn.example/movie.mp4',
      sourceLabel: 'yts 1080p',
    );
    expect(task, isNotNull);
    await manager.settle();
    final done = await manager.settle().then((_) => repo.getDownload(task!.id));
    expect(done, isNotNull);
    expect(done!.status, 'done');
    expect(done.totalBytes, data.length);
    expect(done.downloadedBytes, data.length);
    expect(await File(done.filePath).readAsBytes(), data);
    expect(manager.tasks.single.status, 'done');
    // Duplicate enqueue is deduplicated.
    final dup = await manager.enqueue(
      mediaId: 'yts:1',
      title: 'Матрица',
      url: 'https://cdn.example/movie.mp4',
    );
    expect(dup!.id, task!.id);
    expect(client.requests, hasLength(1));
    await manager.settle();
    manager.dispose();
  });

  test(
    'network error keeps partial file; resume uses Range and finishes',
    () async {
      final data = _pattern(4096);
      final failClient = RangeTestClient({'/movie.mp4': data})..range = true;
      // Simulate a stream that emits part of the data then fails once.
      final flaky = _FlakyClient(data);
      final storage = FsTestStorage(tempDir);
      final manager = DownloadManager(
        library: repo,
        client: flaky,
        storage: storage,
        checkTvVariant: false,
      );
      await manager.init();
      final task = await manager.enqueue(
        mediaId: 'm1',
        title: 'Фильм',
        url: 'https://cdn.example/movie.mp4',
      );
      await manager.settle();
      final failed = await repo.getDownload(task!.id);
      expect(failed!.status, 'error');
      expect(failed.downloadedBytes, greaterThan(0));
      expect(failed.error, contains('Обрыв соединения'));
      expect(await File('${failed.filePath}.part').exists(), isTrue);
      // Resume: the second request must ask for the remaining bytes.
      flaky.failFirst = false;
      await manager.resume(task.id);
      await manager.settle();
      final done = await repo.getDownload(task.id);
      expect(done!.status, 'done');
      expect(done.downloadedBytes, data.length);
      expect(await File(done.filePath).readAsBytes(), data);
      expect(flaky.requests.last.headers['Range'], startsWith('bytes='));
      expect(flaky.requests.last.headers['If-Range'], '"v1"');
      expect(failClient.requests, isEmpty);
      manager.dispose();
    },
  );

  test('pause mid-download and resume after app restart', () async {
    final data = _pattern(2048);
    final client = PausableClient(data);
    final storage = FsTestStorage(tempDir);
    final manager = DownloadManager(
      library: repo,
      client: client,
      storage: storage,
      checkTvVariant: false,
    );
    await manager.init();
    final task = await manager.enqueue(
      mediaId: 'm2',
      title: 'Пауза',
      url: 'https://cdn.example/movie.mp4',
    );
    // Wait for the first chunk to be written.
    for (
      var i = 0;
      i < 100 &&
          (manager.tasks.isEmpty || manager.tasks.single.downloadedBytes == 0);
      i++
    ) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    await manager.pause(task!.id);
    client.release.complete();
    await manager.settle();
    final paused = await repo.getDownload(task.id);
    expect(paused!.status, 'paused');
    expect(paused.downloadedBytes, client.firstChunk!.length);
    manager.dispose();

    // Simulate app restart: a task persisted as active becomes paused.
    await repo.updateDownloadProgress(
      task.id,
      downloadedBytes: paused.downloadedBytes,
      status: 'active',
    );
    final newClient = RangeTestClient({'/movie.mp4': data});
    final restarted = DownloadManager(
      library: repo,
      client: newClient,
      storage: storage,
      checkTvVariant: false,
    );
    await restarted.init();
    expect(restarted.tasks.single.status, 'paused');
    await restarted.resume(task.id);
    await restarted.settle();
    final done = await repo.getDownload(task.id);
    expect(done!.status, 'done');
    expect(await File(done.filePath).readAsBytes(), data);
    expect(newClient.requests.single.headers['Range'], startsWith('bytes='));
    restarted.dispose();
  });

  test(
    'downloads HLS stream by concatenating highest-bandwidth variant segments',
    () async {
      final master = '''
#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=800000
low/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2400000
high/index.m3u8
''';
      final media = '''
#EXTM3U
#EXT-X-TARGETDURATION:4
#EXTINF:4.0,
seg1.ts
#EXTINF:4.0,
seg2.ts
#EXT-X-ENDLIST
''';
      final client = RangeTestClient({
        '/hls/master.m3u8': utf8.encode(master),
        '/hls/low/index.m3u8': utf8.encode(media),
        '/hls/high/index.m3u8': utf8.encode(media),
        '/hls/high/seg1.ts': [1, 2, 3, 4],
        '/hls/high/seg2.ts': [5, 6, 7],
      });
      final storage = FsTestStorage(tempDir);
      final manager = DownloadManager(
        library: repo,
        client: client,
        storage: storage,
        checkTvVariant: false,
      );
      await manager.init();
      final task = await manager.enqueue(
        mediaId: 'hls1',
        title: 'HLS фильм',
        url: 'https://cdn.example/hls/master.m3u8',
      );
      await manager.settle();
      final done = await repo.getDownload(task!.id);
      expect(done!.status, 'done');
      expect(done.filePath, endsWith('.ts'));
      expect(await File(done.filePath).readAsBytes(), [1, 2, 3, 4, 5, 6, 7]);
      expect(
        client.requests.map((r) => r.url.path),
        containsAllInOrder([
          '/hls/master.m3u8',
          '/hls/high/index.m3u8',
          '/hls/high/seg1.ts',
          '/hls/high/seg2.ts',
        ]),
      );
      // SAMPLE-AES (DRM) is still rejected with an honest message.
      final encClient = RangeTestClient({
        '/enc/index.m3u8': utf8.encode(
          '#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI="key.bin"\n#EXTINF:4,\nseg.ts\n',
        ),
        '/enc/seg.ts': [1, 2, 3],
      });
      final manager2 = DownloadManager(
        library: repo,
        client: encClient,
        storage: storage,
        checkTvVariant: false,
      );
      await manager2.init();
      final encTask = await manager2.enqueue(
        mediaId: 'enc1',
        title: 'Шифр',
        url: 'https://cdn.example/enc/index.m3u8',
      );
      await manager2.settle();
      final failed = await repo.getDownload(encTask!.id);
      expect(failed!.status, 'error');
      expect(failed.error, contains('не поддерживается'));
      expect(failed.error, contains('SAMPLE-AES'));
      manager.dispose();
      manager2.dispose();
    },
  );

  test('parseHlsMediaPlaylist handles AES-128 keys, explicit/derived IV and EXT-X-MAP', () {
    final playlist = parseHlsMediaPlaylist(
      '#EXTM3U\n'
      '#EXT-X-MEDIA-SEQUENCE:5\n'
      '#EXT-X-MAP:URI="init.mp4"\n'
      '#EXT-X-KEY:METHOD=AES-128,URI="keys/k1.bin",IV=0x0f0e0d0c0b0a09080706050403020100\n'
      '#EXTINF:4,\nseg0.m4s\n'
      '#EXT-X-KEY:METHOD=AES-128,URI="https://keys.example/k2.bin"\n'
      '#EXTINF:4,\nseg1.m4s\n'
      '#EXT-X-KEY:METHOD=NONE\n'
      '#EXTINF:4,\nseg2.m4s\n',
      Uri.parse('https://cdn.example/hls/index.m3u8'),
    );
    expect(playlist.initUri.toString(), 'https://cdn.example/hls/init.mp4');
    expect(playlist.segments, hasLength(3));
    expect(playlist.isEncrypted, isTrue);
    expect(playlist.segments[0].sequence, 5);
    expect(
      playlist.segments[0].uri.toString(),
      'https://cdn.example/hls/seg0.m4s',
    );
    expect(
      playlist.segments[0].key!.uri.toString(),
      'https://cdn.example/hls/keys/k1.bin',
    );
    expect(playlist.segments[0].key!.iv, [
      0x0f,
      0x0e,
      0x0d,
      0x0c,
      0x0b,
      0x0a,
      0x09,
      0x08,
      0x07,
      0x06,
      0x05,
      0x04,
      0x03,
      0x02,
      0x01,
      0x00,
    ]);
    expect(playlist.segments[1].sequence, 6);
    expect(
      playlist.segments[1].key!.uri.toString(),
      'https://keys.example/k2.bin',
    );
    expect(playlist.segments[1].key!.iv, isNull);
    expect(playlist.segments[2].key, isNull);
    expect(parseHlsIv('0x01'), [
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      1,
    ]);
    expect(hlsSequenceIv(7), [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 7]);
    expect(
      () => parseHlsMediaPlaylist(
        '#EXTM3U\n#EXT-X-BYTERANGE:100@0\nseg.ts\n',
        Uri.parse('https://cdn.example/a.m3u8'),
      ),
      throwsFormatException,
    );
    expect(
      () => parseHlsMediaPlaylist(
        '#EXTM3U\n#EXT-X-KEY:METHOD=AES-128\nseg.ts\n',
        Uri.parse('https://cdn.example/a.m3u8'),
      ),
      throwsFormatException,
    );
  });

  test(
    'downloads AES-128 encrypted HLS with explicit and sequence-derived IV',
    () async {
      List<int> hex(String value) => [
        for (var i = 0; i < value.length; i += 2)
          int.parse(value.substring(i, i + 2), radix: 16),
      ];
      const keyHex = '00112233445566778899aabbccddeeff';
      const p0Hex = '471234567890abcdef0123456789abcd4711111111111111';
      const c0Hex =
          '4fd2b59993c95dc7e13320ac5014bcaebe1ee108dbeda4196255a0fd8824963a';
      const p1Hex = '47fedcba0987654321ffeeddccbbaa99';
      const c1Hex =
          'ac02e36950f61ec415eddc44cf299dcea48f6495a8321f8f7b3dd3611bce23d8';
      final playlist =
          '#EXTM3U\n'
          '#EXT-X-MEDIA-SEQUENCE:6\n'
          '#EXT-X-KEY:METHOD=AES-128,URI="key.bin",IV=0x0f0e0d0c0b0a09080706050403020100\n'
          '#EXTINF:4,\nseg0.ts\n'
          '#EXT-X-KEY:METHOD=AES-128,URI="key.bin"\n'
          '#EXTINF:4,\nseg1.ts\n'
          '#EXT-X-ENDLIST\n';
      final client = RangeTestClient({
        '/aes/index.m3u8': utf8.encode(playlist),
        '/aes/key.bin': hex(keyHex),
        '/aes/seg0.ts': hex(c0Hex),
        '/aes/seg1.ts': hex(c1Hex),
      });
      final storage = FsTestStorage(tempDir);
      final manager = DownloadManager(
        library: repo,
        client: client,
        storage: storage,
        checkTvVariant: false,
      );
      await manager.init();
      final task = await manager.enqueue(
        mediaId: 'aes1',
        title: 'AES HLS',
        url: 'https://cdn.example/aes/index.m3u8',
      );
      await manager.settle();
      final done = await repo.getDownload(task!.id);
      expect(done!.status, 'done');
      expect(done.filePath, endsWith('.ts'));
      expect(await File(done.filePath).readAsBytes(), [
        ...hex(p0Hex),
        ...hex(p1Hex),
      ]);
      // The key is fetched once and reused for both segments.
      expect(
        client.requests.where((r) => r.url.path == '/aes/key.bin').length,
        1,
      );
      // A truncated/wrong key produces a clear Russian error, not a crash.
      final badClient = RangeTestClient({
        '/bad/index.m3u8': utf8.encode(
          '#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI="key.bin"\n#EXTINF:4,\nseg.ts\n',
        ),
        '/bad/key.bin': [1, 2, 3],
        '/bad/seg.ts': hex(c0Hex),
      });
      final manager2 = DownloadManager(
        library: repo,
        client: badClient,
        storage: storage,
        checkTvVariant: false,
      );
      await manager2.init();
      final badTask = await manager2.enqueue(
        mediaId: 'aes2',
        title: 'AES bad key',
        url: 'https://cdn.example/bad/index.m3u8',
      );
      await manager2.settle();
      final failed = await repo.getDownload(badTask!.id);
      expect(failed!.status, 'error');
      expect(failed.error, contains('должен быть 16 байт'));
      manager.dispose();
      manager2.dispose();
    },
  );

  test('unsupported storage (Web/TV) reports honest error and TV check disables manager', () async {
    final storage = FsTestStorage(tempDir, supported: false);
    final manager = DownloadManager(
      library: repo,
      client: RangeTestClient({}),
      storage: storage,
      checkTvVariant: false,
    );
    await manager.init();
    expect(manager.supported, isFalse);
    final task = await manager.enqueue(
      mediaId: 'x',
      title: 'X',
      url: 'https://cdn.example/x.mp4',
    );
    expect(task, isNull);
    expect(manager.error, contains('недоступны'));
    expect(await repo.listDownloads('standard'), isEmpty);
    manager.dispose();

    final customDir = '${tempDir.path}/custom';
    final storage2 = FsTestStorage(tempDir);
    final manager2 = DownloadManager(
      library: repo,
      client: RangeTestClient({}),
      storage: storage2,
      checkTvVariant: false,
    );
    await manager2.init();
    expect(await manager2.setCustomDirectory(customDir), isTrue);
    expect(await manager2.customDirectory(), customDir);
    expect(await Directory(customDir).exists(), isTrue);
    await manager2.remove('missing');
    manager2.dispose();
  });

  test('custom directory is used for new downloads and tasks are isolated per profile', () async {
    final data = _pattern(300);
    final custom = Directory('${tempDir.path}/my-movies');
    final client = RangeTestClient({'/a.mp4': data});
    final storage = FsTestStorage(tempDir);
    final manager = DownloadManager(
      library: repo,
      client: client,
      storage: storage,
      checkTvVariant: false,
    );
    await manager.init(profileType: 'standard');
    await manager.setCustomDirectory(custom.path);
    final task = await manager.enqueue(
      mediaId: 'a',
      title: 'А',
      url: 'https://cdn.example/a.mp4',
    );
    await manager.settle();
    final done = await repo.getDownload(task!.id);
    expect(done!.filePath, startsWith(custom.path));
    expect(await repo.listDownloads('kids'), isEmpty);
    await manager.setProfile('kids');
    expect(manager.tasks, isEmpty);
    manager.dispose();
  });
}

/// Fails after the first chunk once, supports Range on retry.
class _FlakyClient extends http.BaseClient {
  _FlakyClient(this.data);
  final List<int> data;
  bool failFirst = true;
  final List<http.BaseRequest> requests = [];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    requests.add(request);
    final range = request.headers['Range'];
    if (range != null) {
      final start = int.parse(
        RegExp(r'bytes=(\d+)-').firstMatch(range)!.group(1)!,
      );
      final slice = data.sublist(start);
      return http.StreamedResponse(
        Stream.fromIterable([slice]),
        206,
        contentLength: slice.length,
        headers: {
          'content-range': 'bytes $start-${data.length - 1}/${data.length}',
          'accept-ranges': 'bytes',
          'etag': '"v1"',
        },
      );
    }
    if (failFirst) {
      failFirst = false;
      final controller = StreamController<List<int>>();
      controller.add(data.sublist(0, 1000));
      Future<void>.delayed(const Duration(milliseconds: 10), () {
        controller.addError(const SocketException('Connection reset by peer'));
        controller.close();
      });
      return http.StreamedResponse(
        controller.stream,
        200,
        contentLength: data.length,
        headers: {'accept-ranges': 'bytes', 'etag': '"v1"'},
      );
    }
    return http.StreamedResponse(
      Stream.fromIterable([data]),
      200,
      contentLength: data.length,
      headers: {'accept-ranges': 'bytes', 'etag': '"v1"'},
    );
  }
}
