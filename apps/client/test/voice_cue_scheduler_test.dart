import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_clip_cache.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/voice_clip_loader.dart';
import 'package:omnicinema/features/player/voice_cue_scheduler.dart';

import 'support/player_fakes.dart';

const _jobId = 'abcdef0123456789';

class _FakeClipLoader extends VoiceClipLoader {
  _FakeClipLoader()
    : super(
        cacheKey: 'cache-key',
        jobId: _jobId,
        api: LocalizationApi(
          client: MockClient((_) async => http.Response('', 404)),
        ),
        settingsProvider: () => const HubSettings(),
        clipCache: MemoryLocalizationClipCache(),
      );

  final List<String> requested = [];
  final Map<String, Object> failures = {};

  @override
  Future<String> load(String clipName) async {
    requested.add(clipName);
    final failure = failures[clipName];
    if (failure != null) throw failure;
    return 'clip://$clipName';
  }

  @override
  Future<void> prefetch(String clipName) async {
    try {
      await load(clipName);
    } catch (_) {
      // prefetch never throws
    }
  }
}

VoiceCue _cue(
  int index, {
  required int startMs,
  required int durationMs,
  int? endMs,
}) {
  const samples = 1000;
  final clip = 'voice.cue.${index.toString().padLeft(5, '0')}.wav';
  return VoiceCue(
    index: index,
    cueIndex: index - 1,
    startMs: startMs,
    endMs: endMs ?? startMs + durationMs,
    startSample: 0,
    samples: samples,
    durationMs: durationMs,
    bytes: 44 + samples * 2,
    trimmed: false,
    clip: clip,
  );
}

VoiceCueManifest _manifest(List<VoiceCue> cues) =>
    VoiceCueManifest(jobId: _jobId, cues: cues);

void main() {
  test('opens active cue clip with autoPlay and applies rate/volume', () async {
    final voice = FakeBackend();
    final loader = _FakeClipLoader();
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: loader,
      manifest: _manifest([
        _cue(1, startMs: 1000, durationMs: 1000),
        _cue(2, startMs: 3000, durationMs: 1000),
      ]),
    );

    await scheduler.sync(
      position: const Duration(milliseconds: 1100),
      playing: true,
      buffering: false,
      completed: false,
    );

    expect(loader.requested, ['voice.cue.00001.wav']);
    expect(voice.openedUrls, ['clip://voice.cue.00001.wav']);
    expect(voice.openedAutoPlay, [true]);
    expect(voice.openedPositions.single, const Duration(milliseconds: 100));
    expect(voice.snapshot.playing, isTrue);
    expect(voice.rates.last, 1.0);
    expect(voice.volumes.last, 100);
    expect(voice.playCalls, greaterThan(0));
    expect(scheduler.activeCue?.clip, 'voice.cue.00001.wav');
  });

  test('pauses between cues and on paused/buffering/completed', () async {
    final voice = FakeBackend();
    final loader = _FakeClipLoader();
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: loader,
      manifest: _manifest([
        _cue(1, startMs: 1000, durationMs: 1000),
        _cue(2, startMs: 3000, durationMs: 1000),
      ]),
    );
    await scheduler.sync(
      position: const Duration(milliseconds: 1000),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.snapshot.playing, isTrue);

    // Gap between cues => pause.
    await scheduler.sync(
      position: const Duration(milliseconds: 2500),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.snapshot.playing, isFalse);
    expect(voice.pauseCalls, greaterThan(0));
    expect(scheduler.activeCue, isNull);

    // Resume into cue 1 again => opens/plays again.
    await scheduler.sync(
      position: const Duration(milliseconds: 1500),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.snapshot.playing, isTrue);

    // Buffering pauses.
    final playsBefore = voice.playCalls;
    await scheduler.sync(
      position: const Duration(milliseconds: 1500),
      playing: true,
      buffering: true,
      completed: false,
    );
    expect(voice.snapshot.playing, isFalse);
    expect(voice.playCalls, playsBefore);

    // Paused primary pauses and does not open clips.
    final opensBefore = voice.openedUrls.length;
    await scheduler.sync(
      position: const Duration(milliseconds: 3000),
      playing: false,
      buffering: false,
      completed: false,
    );
    expect(voice.openedUrls.length, opensBefore);
    expect(voice.snapshot.playing, isFalse);

    // Completed primary never starts next cues.
    await scheduler.sync(
      position: const Duration(milliseconds: 3000),
      playing: true,
      buffering: false,
      completed: true,
    );
    expect(voice.openedUrls.length, opensBefore);
    expect(voice.snapshot.playing, isFalse);
  });

  test(
    'preloads next clip <=350ms ahead and resumes without re-open',
    () async {
      final voice = FakeBackend();
      final loader = _FakeClipLoader();
      final scheduler = VoiceCueScheduler(
        voiceBackend: voice,
        loader: loader,
        manifest: _manifest([
          _cue(1, startMs: 1000, durationMs: 1000),
          _cue(2, startMs: 2300, durationMs: 1000),
        ]),
      );
      await scheduler.sync(
        position: const Duration(milliseconds: 1000),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(voice.openedUrls, ['clip://voice.cue.00001.wav']);

      // Gap starts at 2000, next cue at 2300 => 250ms ahead (<=350) => preload.
      await scheduler.sync(
        position: const Duration(milliseconds: 2050),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(voice.snapshot.playing, isFalse);
      expect(voice.openedUrls, [
        'clip://voice.cue.00001.wav',
        'clip://voice.cue.00002.wav',
      ]);
      expect(voice.openedAutoPlay, [true, false]);
      expect(scheduler.preloadedCue?.clip, 'voice.cue.00002.wav');
      expect(
        loader.requested.where((c) => c == 'voice.cue.00002.wav').length,
        1,
      );

      // Repeated sync does not re-open or re-download the preloaded clip.
      await scheduler.sync(
        position: const Duration(milliseconds: 2100),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(voice.openedUrls.length, 2);
      expect(
        loader.requested.where((c) => c == 'voice.cue.00002.wav').length,
        1,
      );

      // Entering cue 2 seeks to the offset and plays without another open.
      await scheduler.sync(
        position: const Duration(milliseconds: 2320),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(voice.openedUrls.length, 2);
      expect(voice.seekPositions.last, const Duration(milliseconds: 20));
      expect(voice.snapshot.playing, isTrue);
      expect(scheduler.preloadedCue, isNull);
      expect(scheduler.activeCue?.clip, 'voice.cue.00002.wav');
    },
  );

  test(
    'seek inside cue reopens with offset; seek between cues pauses',
    () async {
      final voice = FakeBackend();
      final loader = _FakeClipLoader();
      final scheduler = VoiceCueScheduler(
        voiceBackend: voice,
        loader: loader,
        manifest: _manifest([
          _cue(1, startMs: 1000, durationMs: 1000),
          _cue(2, startMs: 3000, durationMs: 1000),
        ]),
      );
      await scheduler.sync(
        position: const Duration(milliseconds: 1000),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(voice.openedPositions.single, Duration.zero);

      await scheduler.onSeek(const Duration(milliseconds: 1500));
      expect(voice.openedUrls.length, 2);
      expect(voice.openedPositions.last, const Duration(milliseconds: 500));
      expect(voice.openedAutoPlay.last, isTrue);
      expect(voice.snapshot.playing, isTrue);

      await scheduler.onSeek(const Duration(milliseconds: 2500));
      expect(voice.openedUrls.length, 2);
      expect(voice.snapshot.playing, isFalse);
      expect(scheduler.activeCue, isNull);
    },
  );

  test('corrects drift >700ms and ignores small drift', () async {
    final voice = FakeBackend();
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: _FakeClipLoader(),
      manifest: _manifest([_cue(1, startMs: 1000, durationMs: 2000)]),
    );
    await scheduler.sync(
      position: const Duration(milliseconds: 1000),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.seekPositions, isEmpty);

    // Primary at 1100 => expected voice offset 100ms, actual 900ms => drift 800.
    voice.emit(position: const Duration(milliseconds: 900));
    await scheduler.sync(
      position: const Duration(milliseconds: 1100),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.seekPositions.last, const Duration(milliseconds: 100));

    final seeksAfterCorrection = voice.seekPositions.length;
    voice.emit(position: const Duration(milliseconds: 150));
    await scheduler.sync(
      position: const Duration(milliseconds: 1200),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.seekPositions.length, seeksAfterCorrection);
  });

  test('applies rate and volume changes to the voice backend', () async {
    final voice = FakeBackend();
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: _FakeClipLoader(),
      manifest: _manifest([_cue(1, startMs: 1000, durationMs: 1000)]),
    );
    await scheduler.onRate(1.5);
    await scheduler.setVolume(40);
    expect(voice.rates.last, 1.5);
    expect(voice.volumes.last, 40);

    await scheduler.sync(
      position: const Duration(milliseconds: 1000),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.rates.last, 1.5);
    expect(voice.volumes.last, 40);
  });

  test(
    'skips failed clips and reports fatal after 3 consecutive errors',
    () async {
      final voice = FakeBackend();
      final loader = _FakeClipLoader();
      loader.failures.addAll({
        'voice.cue.00001.wav': StateError('404'),
        'voice.cue.00002.wav': StateError('404'),
        'voice.cue.00003.wav': StateError('404'),
      });
      final clipErrors = <String>[];
      final fatal = <String>[];
      final scheduler = VoiceCueScheduler(
        voiceBackend: voice,
        loader: loader,
        manifest: _manifest([
          _cue(1, startMs: 0, durationMs: 400),
          _cue(2, startMs: 600, durationMs: 400),
          _cue(3, startMs: 1200, durationMs: 400),
        ]),
        onClipError: (cue, error) => clipErrors.add(cue.clip),
        onFatalError: (message) => fatal.add(message),
      );

      await scheduler.sync(
        position: const Duration(milliseconds: 100),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(clipErrors, ['voice.cue.00001.wav']);
      expect(fatal, isEmpty);

      // Failed cue is not retried on subsequent sync.
      await scheduler.sync(
        position: const Duration(milliseconds: 100),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(
        loader.requested.where((c) => c == 'voice.cue.00001.wav').length,
        1,
      );
      expect(clipErrors, hasLength(1));

      await scheduler.sync(
        position: const Duration(milliseconds: 700),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(clipErrors, hasLength(2));
      expect(fatal, isEmpty);

      await scheduler.sync(
        position: const Duration(milliseconds: 1300),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(clipErrors, hasLength(3));
      expect(fatal, hasLength(1));
      expect(fatal.single, contains('Озвучка'));

      // After fatal state no more loads are attempted.
      final requestedAfterFatal = loader.requested.length;
      await scheduler.sync(
        position: const Duration(milliseconds: 1300),
        playing: true,
        buffering: false,
        completed: false,
      );
      expect(loader.requested.length, requestedAfterFatal);
    },
  );

  test('empty or invalid manifest reports fatal error', () async {
    final voice = FakeBackend();
    final fatal = <String>[];
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: _FakeClipLoader(),
      manifest: _manifest(const []),
      onFatalError: (message) => fatal.add(message),
    );
    await scheduler.sync(
      position: Duration.zero,
      playing: true,
      buffering: false,
      completed: false,
    );
    await Future<void>.delayed(Duration.zero);
    expect(fatal, hasLength(1));
    expect(fatal.single, contains('Манифест'));
    expect(voice.openedUrls, isEmpty);
  });

  test('dispose stops timers and voice, ignores further syncs', () async {
    final voice = FakeBackend();
    final loader = _FakeClipLoader();
    final scheduler = VoiceCueScheduler(
      voiceBackend: voice,
      loader: loader,
      manifest: _manifest([_cue(1, startMs: 1000, durationMs: 1000)]),
      tickInterval: const Duration(milliseconds: 5),
    );
    scheduler.attach();
    expect(scheduler.isAttached, isTrue);
    scheduler.detach();
    expect(scheduler.isAttached, isFalse);

    await scheduler.sync(
      position: const Duration(milliseconds: 1000),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.snapshot.playing, isTrue);

    await scheduler.dispose();
    expect(scheduler.isDisposed, isTrue);
    expect(voice.snapshot.playing, isFalse);

    final opens = voice.openedUrls.length;
    await scheduler.sync(
      position: const Duration(milliseconds: 1000),
      playing: true,
      buffering: false,
      completed: false,
    );
    expect(voice.openedUrls.length, opens);
  });
}
