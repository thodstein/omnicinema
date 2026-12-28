import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/data/app_database_opener.dart';
import 'package:omnicinema/data/library_repository.dart';
import 'package:omnicinema/features/localization/localization_clip_cache.dart';
import 'package:omnicinema/features/localization/localization_clip_cache_io.dart';
import 'package:omnicinema/features/localization/localization_clip_cache_web.dart';

void main() {
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;

  test('MemoryLocalizationClipCache put/get/clear/clearAll and LRU', () async {
    final cache = MemoryLocalizationClipCache();
    final first = Uint8List.fromList([1, 2, 3]);
    final second = Uint8List.fromList([4, 5, 6]);
    await cache.put('key-a', 'voice.cue.00001.wav', first);
    await cache.put('key-a', 'voice.cue.00002.wav', second);
    await cache.put('key-b', 'voice.cue.00001.wav', second);

    expect((await cache.get('key-a', 'voice.cue.00001.wav'))?.bytes, first);
    expect((await cache.get('key-b', 'voice.cue.00001.wav'))?.bytes, second);
    expect(await cache.get('key-missing', 'voice.cue.00001.wav'), isNull);

    await cache.clear('key-a');
    expect(await cache.get('key-a', 'voice.cue.00001.wav'), isNull);
    expect(await cache.get('key-a', 'voice.cue.00002.wav'), isNull);
    expect((await cache.get('key-b', 'voice.cue.00001.wav'))?.bytes, second);

    await cache.clearAll();
    expect(await cache.get('key-b', 'voice.cue.00001.wav'), isNull);

    final limited = MemoryLocalizationClipCache(maxBytes: 6);
    await limited.put('k', 'voice.cue.00001.wav', Uint8List(3));
    await limited.put('k', 'voice.cue.00002.wav', Uint8List(3));
    await limited.put('k', 'voice.cue.00003.wav', Uint8List(3));
    expect(await limited.get('k', 'voice.cue.00001.wav'), isNull);
    expect(await limited.get('k', 'voice.cue.00002.wav'), isNotNull);
    expect(await limited.get('k', 'voice.cue.00003.wav'), isNotNull);
  });

  test('IoLocalizationClipCache stores hashed files and clears them', () async {
    final tempDir = await Directory.systemTemp.createTemp('omnicinema_clips_');
    addTearDown(() async {
      if (await tempDir.exists()) {
        await tempDir.delete(recursive: true);
      }
    });
    final cache = IoLocalizationClipCache(
      rootDirectory: () => tempDir,
      maxTotalBytes: 1024 * 1024,
    );
    final bytes = Uint8List.fromList(utf8.encode('RIFF....WAVEdata'));
    final cached = await cache.put(
      'standard|matrix|both',
      'voice.cue.00001.wav',
      bytes,
    );
    expect(cached.filePath, isNotNull);
    final file = File(cached.filePath!);
    expect(await file.exists(), isTrue);
    expect(cached.filePath, contains('voice.cue.00001.wav'));
    expect(cached.filePath, isNot(contains('standard|matrix')));
    expect(cached.filePath!.startsWith(tempDir.path), isTrue);

    final got = await cache.get('standard|matrix|both', 'voice.cue.00001.wav');
    expect(got, isNotNull);
    expect(got!.filePath, cached.filePath);
    expect(got.sizeBytes, bytes.length);
    expect(await file.readAsBytes(), bytes);

    await cache.put('other-key', 'voice.cue.00002.wav', bytes);
    await cache.clear('standard|matrix|both');
    expect(
      await cache.get('standard|matrix|both', 'voice.cue.00001.wav'),
      isNull,
    );
    expect(
      (await cache.get('other-key', 'voice.cue.00002.wav'))?.filePath,
      isNotNull,
    );

    await cache.clearAll();
    expect(await tempDir.exists(), isFalse);

    await expectLater(
      cache.put('key', '../evil.wav', bytes),
      throwsArgumentError,
    );
    await expectLater(cache.get('key', 'voice.cue.1.wav'), throwsArgumentError);
  });

  test(
    'IoLocalizationClipCache prunes oldest clips when limit is exceeded',
    () async {
      final tempDir = await Directory.systemTemp.createTemp(
        'omnicinema_prune_',
      );
      addTearDown(() async {
        if (await tempDir.exists()) {
          await tempDir.delete(recursive: true);
        }
      });
      final cache = IoLocalizationClipCache(
        rootDirectory: () => tempDir,
        maxTotalBytes: 60,
      );
      final bytes = Uint8List(30);
      final first = await cache.put('key', 'voice.cue.00001.wav', bytes);
      await Future<void>.delayed(const Duration(milliseconds: 15));
      final second = await cache.put('key', 'voice.cue.00002.wav', bytes);
      await Future<void>.delayed(const Duration(milliseconds: 15));
      final third = await cache.put('key', 'voice.cue.00003.wav', bytes);
      final files = [first, second, third].map((c) => File(c.filePath!));
      var existing = 0;
      var total = 0;
      for (final file in files) {
        if (await file.exists()) {
          existing++;
          total += await file.length();
        }
      }
      expect(total, lessThanOrEqualTo(60));
      expect(existing, lessThanOrEqualTo(2));
      expect(await files.first.exists(), isFalse);
    },
  );

  test(
    'WebLocalizationClipCache prunes Drift rows and deleteLocalizationCache',
    () async {
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final cache = WebLocalizationClipCache(repo, maxTotalBytes: 6);
      final bytes = Uint8List.fromList([1, 2, 3]);
      await cache.put('key-a', 'voice.cue.00001.wav', bytes);
      await Future<void>.delayed(const Duration(milliseconds: 5));
      await cache.put('key-a', 'voice.cue.00002.wav', bytes);
      await Future<void>.delayed(const Duration(milliseconds: 5));
      await cache.put('key-a', 'voice.cue.00003.wav', bytes);
      expect(await repo.localizationClipsTotalBytes(), lessThanOrEqualTo(6));
      expect((await repo.listLocalizationClips('key-a')).length, 2);

      await repo.saveLocalizationCache(
        cacheKey: 'key-a',
        mode: 'both',
        voiceManifestUrl: '/api/v1/localization/files/job/voice.cues.json',
      );
      await repo.deleteLocalizationCache('key-a');
      expect(await repo.getLocalizationCache('key-a'), isNull);
      expect(await repo.listLocalizationClips('key-a'), isEmpty);
    },
  );

  test(
    'Drift clip rows are saved, listed, deleted and cleared with cache',
    () async {
      final db = openMemoryDatabase();
      addTearDown(db.close);
      final repo = LibraryRepository(db);
      final clipBytes = Uint8List.fromList([9, 8, 7, 6]);

      await repo.saveLocalizationClip(
        'key-1',
        'voice.cue.00001.wav',
        filePath: '/tmp/voice.cue.00001.wav',
        sizeBytes: 1024,
      );
      await repo.saveLocalizationClip(
        'key-1',
        'voice.cue.00002.wav',
        data: clipBytes,
        sizeBytes: clipBytes.length,
      );
      await repo.saveLocalizationClip(
        'key-2',
        'voice.cue.00001.wav',
        data: clipBytes,
      );

      final first = await repo.getLocalizationClip(
        'key-1',
        'voice.cue.00001.wav',
      );
      expect(first, isNotNull);
      expect(first!.localPath, '/tmp/voice.cue.00001.wav');
      expect(first.sizeBytes, 1024);
      expect(first.data, isNull);
      final second = await repo.getLocalizationClip(
        'key-1',
        'voice.cue.00002.wav',
      );
      expect(second?.data, clipBytes);
      expect(second?.sizeBytes, clipBytes.length);

      final list = await repo.listLocalizationClips('key-1');
      expect(list.map((e) => e.clipName), [
        'voice.cue.00001.wav',
        'voice.cue.00002.wav',
      ]);

      await repo.deleteLocalizationClips('key-1');
      expect(await repo.listLocalizationClips('key-1'), isEmpty);
      expect((await repo.listLocalizationClips('key-2')).length, 1);

      await repo.saveLocalizationCache(
        cacheKey: 'key-1',
        mode: 'both',
        voiceManifestUrl:
            '/api/v1/localization/files/abcdef0123456789/voice.cues.json',
        voiceManifest: '{"format":"oc-voice-cues-v1"}',
        voiceFormat: 'oc-voice-cues-v1',
        voiceCues: 3,
      );
      await repo.clearLocalizationCache();
      expect(await repo.getLocalizationCache('key-1'), isNull);
      expect(await repo.listLocalizationClips('key-1'), isEmpty);
      expect(await repo.listLocalizationClips('key-2'), isEmpty);
    },
  );
}
