import 'dart:convert';

import 'package:flutter/painting.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:omnicinema/api/hub_models.dart';
import 'package:omnicinema/api/omni_hub_client.dart';
import 'package:omnicinema/core/image_cache_policy.dart';
import 'package:omnicinema/features/localization/localization_api.dart';
import 'package:omnicinema/features/localization/localization_controller.dart';
import 'package:omnicinema/features/localization/localization_models.dart';
import 'package:omnicinema/features/player/media_kit_backend.dart';
import 'package:omnicinema/features/player/player_controller.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/player_fakes.dart';

const _movieCard = MediaCard(
  id: 'yts:1',
  mediaType: 'movie',
  category: 'movies',
  title: 'Матрица',
  imdbId: 'tt0133093',
  year: 1999,
);

const _source = PlayableSource(
  sourceId: 'kodik:1',
  providerName: 'kodik',
  sourceType: 'hls',
  title: 'Матрица 1080p',
  quality: '1080p',
  playUrl: 'https://cdn.example/matrix.m3u8',
);

const _source2 = PlayableSource(
  sourceId: 'alloha:1',
  providerName: 'alloha',
  sourceType: 'hls',
  title: 'Матрица 720p',
  quality: '720p',
  playUrl: 'https://cdn.example/matrix-720.m3u8',
);

PlaybackRequest _request({
  List<PlayableSource> sources = const [_source, _source2],
  String localFilePath = '',
}) {
  return PlaybackRequest(
    card: _movieCard,
    sources: sources,
    saveHistory: false,
    autoLocalize: false,
    localFilePath: localFilePath,
  );
}

class _TrackingImageCache extends ImageCache {
  int clearCalls = 0;
  int clearLiveCalls = 0;

  @override
  void clear() {
    clearCalls++;
    super.clear();
  }

  @override
  void clearLiveImages() {
    clearLiveCalls++;
    super.clearLiveImages();
  }
}

class _DecoderRecordingBackend extends FakeBackend {
  final List<String> events = [];

  @override
  Future<void> open(
    String url, {
    Duration? startPosition,
    Map<String, String>? headers,
    String? title,
    bool autoPlay = true,
  }) async {
    events.add('open:$url');
    await super.open(
      url,
      startPosition: startPosition,
      headers: headers,
      title: title,
      autoPlay: autoPlay,
    );
  }

  @override
  Future<void> setVideoDecoderMode(VideoDecoderMode mode) async {
    events.add('decoder:${mode.value}');
    await super.setVideoDecoderMode(mode);
  }
}

MockClient _mockClient() => MockClient((request) async {
  final path = request.url.path;
  const headers = {'content-type': 'application/json; charset=utf-8'};
  if (path == '/api/v1/intro/markers') {
    return http.Response(
      jsonEncode({'enabled': false, 'intro': [], 'credits': []}),
      200,
      headers: headers,
    );
  }
  if (path == '/api/v1/health') {
    return http.Response(
      jsonEncode({
        'providers': [
          {'name': 'torrserver', 'status': 'ok'},
        ],
      }),
      200,
      headers: headers,
    );
  }
  return http.Response(
    jsonEncode({'error': 'Не найдено: $path'}),
    404,
    headers: headers,
  );
});

Future<
  ({
    PlayerController controller,
    _DecoderRecordingBackend backend,
    LocalizationController hub,
    MemoryPlaybackPreferencesStore prefs,
  })
>
_createController(PlaybackPreferences initial) async {
  final client = _mockClient();
  final hub = LocalizationController(
    api: LocalizationApi(client: client),
    store: MemoryHubSettingsStore(
      const HubSettings(
        baseUrl: 'http://hub.example:8080',
        token: 'hub-token',
        mode: LocalizationMode.off,
      ),
    ),
  );
  await hub.init();
  final backend = _DecoderRecordingBackend();
  final prefs = MemoryPlaybackPreferencesStore(initial);
  final controller = PlayerController(
    api: OmniHubClient(client: client),
    localizationApi: LocalizationApi(client: client),
    hub: hub,
    backendFactory: () => backend,
    voiceBackendFactory: FakeBackend.new,
    voiceResolver: FakeVoiceResolver(),
    playbackPreferences: prefs,
    deviceClass: 'desktop',
    startupTimeout: Duration.zero,
  );
  return (controller: controller, backend: backend, hub: hub, prefs: prefs);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('VideoDecoderMode ids, labels and unknown fallback', () {
    expect(VideoDecoderMode.auto.value, 'auto');
    expect(VideoDecoderMode.hardware.value, 'hardware');
    expect(VideoDecoderMode.software.value, 'software');
    expect(VideoDecoderMode.auto.label, 'Авто');
    expect(VideoDecoderMode.hardware.label, 'Аппаратный');
    expect(VideoDecoderMode.software.label, 'Программный');
    expect(VideoDecoderMode.parse('auto'), VideoDecoderMode.auto);
    expect(VideoDecoderMode.parse('hardware'), VideoDecoderMode.hardware);
    expect(VideoDecoderMode.parse(' SOFTWARE '), VideoDecoderMode.software);
    expect(VideoDecoderMode.parse('hardware'), VideoDecoderMode.hardware);
    expect(VideoDecoderMode.parse('unknown'), VideoDecoderMode.auto);
    expect(VideoDecoderMode.parse(''), VideoDecoderMode.auto);
    expect(VideoDecoderMode.parse(null), VideoDecoderMode.auto);
  });

  test('decoder, low-memory and poster-cache defaults, clamp and copyWith', () {
    const defaults = PlaybackPreferences();
    expect(defaults.decoderMode, VideoDecoderMode.auto);
    expect(defaults.lowMemoryMode, isFalse);
    expect(defaults.posterCacheLimitMb, 256);
    expect(PlaybackPreferences.defaultPosterCacheLimitMb, 256);
    expect(PlaybackPreferences.minPosterCacheLimitMb, 64);
    expect(PlaybackPreferences.maxPosterCacheLimitMb, 1024);

    expect(PlaybackPreferences.clampPosterCacheLimitMb(1), 64);
    expect(PlaybackPreferences.clampPosterCacheLimitMb(64), 64);
    expect(PlaybackPreferences.clampPosterCacheLimitMb(256), 256);
    expect(PlaybackPreferences.clampPosterCacheLimitMb(512), 512);
    expect(PlaybackPreferences.clampPosterCacheLimitMb(4096), 1024);

    const custom = PlaybackPreferences(
      decoderMode: VideoDecoderMode.hardware,
      lowMemoryMode: true,
      posterCacheLimitMb: 512,
    );
    expect(
      defaults.copyWith(
        decoderMode: VideoDecoderMode.hardware,
        lowMemoryMode: true,
        posterCacheLimitMb: 512,
      ),
      custom,
    );
    expect(custom, isNot(defaults));
    expect(
      custom.hashCode,
      const PlaybackPreferences(
        decoderMode: VideoDecoderMode.hardware,
        lowMemoryMode: true,
        posterCacheLimitMb: 512,
      ).hashCode,
    );
    expect(custom.copyWith(decoderMode: VideoDecoderMode.hardware), custom);
    expect(custom.copyWith(lowMemoryMode: true), custom);
    expect(custom.copyWith(posterCacheLimitMb: 512), custom);
    expect(
      defaults.copyWith(decoderMode: VideoDecoderMode.hardware),
      isNot(custom),
    );
    expect(defaults.copyWith(lowMemoryMode: true), isNot(custom));
    expect(defaults.copyWith(posterCacheLimitMb: 512), isNot(custom));
  });

  test('toJson/fromJson round-trip and backwards compatible defaults', () {
    const custom = PlaybackPreferences(
      preferredStudio: 'AniLibria',
      preferredQuality: '1080p',
      autoSkipIntro: true,
      stillWatchingEnabled: false,
      stillWatchingMinutes: 90,
      stillWatchingEpisodes: 3,
      afrEnabled: true,
      audioPassthrough: true,
      subtitleFontSize: 36,
      subtitleBackgroundOpacity: 0.4,
      videoFit: VideoFitMode.cover,
      subtitlePosition: 22,
      subtitleOutline: 2.5,
      audioDelayMs: -150,
      subtitleDelayMs: 320,
      scrobblingEnabled: false,
      smartDownloadsEnabled: true,
      miniPlayerEnabled: false,
      decoderMode: VideoDecoderMode.software,
      lowMemoryMode: true,
      posterCacheLimitMb: 512,
    );
    final json = custom.toJson();
    expect(json['decoder_mode'], 'software');
    expect(json['low_memory_mode'], isTrue);
    expect(json['poster_cache_limit_mb'], 512);
    expect(json['video_fit'], 'cover');
    expect(PlaybackPreferences.fromJson(json), custom);

    // Old payloads without the new fields keep their defaults.
    final legacy = PlaybackPreferences.fromJson(<String, dynamic>{
      'preferred_studio': 'Дубляж',
      'auto_skip_intro': true,
    });
    expect(legacy.preferredStudio, 'Дубляж');
    expect(legacy.autoSkipIntro, isTrue);
    expect(legacy.decoderMode, VideoDecoderMode.auto);
    expect(legacy.lowMemoryMode, isFalse);
    expect(legacy.posterCacheLimitMb, 256);
    expect(legacy.stillWatchingEnabled, isTrue);
    expect(legacy.stillWatchingMinutes, 120);
    expect(legacy.miniPlayerEnabled, isTrue);

    // Unknown decoder falls back to auto; corrupt fields use defaults/clamps.
    final corrupted = PlaybackPreferences.fromJson(<String, dynamic>{
      ...custom.toJson(),
      'decoder_mode': 'quantum',
      'low_memory_mode': 'yes',
      'poster_cache_limit_mb': 99999,
      'subtitle_font_size': 'bad',
      'subtitle_position': 99,
      'audio_delay_ms': '-777',
      'video_fit': 'unknown',
    });
    expect(corrupted.decoderMode, VideoDecoderMode.auto);
    expect(corrupted.lowMemoryMode, isFalse);
    expect(corrupted.posterCacheLimitMb, 1024);
    expect(
      corrupted.subtitleFontSize,
      PlaybackPreferences.defaultSubtitleFontSize,
    );
    expect(corrupted.subtitlePosition, PlaybackPreferences.maxSubtitlePosition);
    expect(corrupted.audioDelayMs, -777);
    expect(corrupted.videoFit, VideoFitMode.contain);

    // Numeric strings are parsed; non-map input yields defaults.
    final parsed = PlaybackPreferences.fromJson(<String, dynamic>{
      'poster_cache_limit_mb': '128',
      'low_memory_mode': true,
      'decoder_mode': 'hardware',
    });
    expect(parsed.posterCacheLimitMb, 128);
    expect(parsed.lowMemoryMode, isTrue);
    expect(parsed.decoderMode, VideoDecoderMode.hardware);
    expect(PlaybackPreferences.fromJson('oops'), const PlaybackPreferences());
    expect(PlaybackPreferences.fromJson(null), const PlaybackPreferences());
  });

  test('SharedPlaybackPreferencesStore round-trips the new fields', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);
    final defaults = await store.load();
    expect(defaults.decoderMode, VideoDecoderMode.auto);
    expect(defaults.lowMemoryMode, isFalse);
    expect(defaults.posterCacheLimitMb, 256);

    const custom = PlaybackPreferences(
      decoderMode: VideoDecoderMode.hardware,
      lowMemoryMode: true,
      posterCacheLimitMb: 512,
    );
    await store.save(custom);
    expect(
      SharedPlaybackPreferencesStore.decoderModeKey,
      'playback.decoder_mode',
    );
    expect(
      SharedPlaybackPreferencesStore.lowMemoryModeKey,
      'playback.low_memory_mode',
    );
    expect(
      SharedPlaybackPreferencesStore.posterCacheLimitMbKey,
      'playback.poster_cache_limit_mb',
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.decoderModeKey),
      'hardware',
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.lowMemoryModeKey),
      isTrue,
    );
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.posterCacheLimitMbKey),
      512,
    );
    expect(await store.load(), custom);

    // Out-of-range limits are clamped on save.
    await store.save(const PlaybackPreferences(posterCacheLimitMb: 99999));
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.posterCacheLimitMbKey),
      1024,
    );
    await store.save(const PlaybackPreferences(posterCacheLimitMb: 1));
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.posterCacheLimitMbKey),
      64,
    );

    // Unknown decoder, corrupt bool and numeric-string limit are sanitized.
    SharedPreferences.setMockInitialValues(<String, Object>{
      'playback.decoder_mode': 'quantum',
      'playback.low_memory_mode': 'oops',
      'playback.poster_cache_limit_mb': '512',
    });
    final prefs2 = await SharedPreferences.getInstance();
    final loaded2 = await SharedPlaybackPreferencesStore(preferences: prefs2)
        .load();
    expect(loaded2.decoderMode, VideoDecoderMode.auto);
    expect(loaded2.lowMemoryMode, isFalse);
    expect(loaded2.posterCacheLimitMb, 512);

    SharedPreferences.setMockInitialValues(<String, Object>{
      'playback.decoder_mode': 42,
      'playback.poster_cache_limit_mb': 4096,
    });
    final prefs3 = await SharedPreferences.getInstance();
    final loaded3 = await SharedPlaybackPreferencesStore(preferences: prefs3)
        .load();
    expect(loaded3.decoderMode, VideoDecoderMode.auto);
    expect(loaded3.posterCacheLimitMb, 1024);

    final memory = MemoryPlaybackPreferencesStore();
    expect((await memory.load()).decoderMode, VideoDecoderMode.auto);
    await memory.save(custom);
    expect(memory.value, custom);
  });

  test('image cache policy applies limits and low-memory cap', () {
    final cache = PaintingBinding.instance.imageCache;
    final previousBytes = cache.maximumSizeBytes;
    final previousSize = cache.maximumSize;
    addTearDown(() {
      cache.maximumSizeBytes = previousBytes;
      cache.maximumSize = previousSize;
      cache.clear();
      cache.clearLiveImages();
    });

    expect(effectivePosterCacheLimitMb(const PlaybackPreferences()), 256);
    expect(
      effectivePosterCacheLimitFor(
        lowMemoryMode: false,
        posterCacheLimitMb: 512,
      ),
      512,
    );
    expect(
      effectivePosterCacheLimitFor(
        lowMemoryMode: true,
        posterCacheLimitMb: 512,
      ),
      96,
    );
    expect(
      effectivePosterCacheLimitFor(lowMemoryMode: true, posterCacheLimitMb: 64),
      64,
    );
    expect(
      effectivePosterCacheLimitFor(
        lowMemoryMode: false,
        posterCacheLimitMb: 4096,
      ),
      1024,
    );
    expect(
      effectivePosterCacheLimitFor(
        lowMemoryMode: true,
        posterCacheLimitMb: 4096,
      ),
      96,
    );
    expect(
      effectivePosterCacheLimitMb(
        const PlaybackPreferences(lowMemoryMode: true, posterCacheLimitMb: 256),
      ),
      96,
    );

    const miB = 1024 * 1024;
    expect(
      applyImageCachePolicy(const PlaybackPreferences(posterCacheLimitMb: 512)),
      512,
    );
    expect(cache.maximumSizeBytes, 512 * miB);
    expect(cache.maximumSize, defaultImageCacheMaximumSize);
    expect(defaultImageCacheMaximumSize, 300);

    expect(
      applyImageCachePolicy(
        const PlaybackPreferences(lowMemoryMode: true, posterCacheLimitMb: 512),
      ),
      96,
    );
    expect(cache.maximumSizeBytes, 96 * miB);
    expect(cache.maximumSize, lowMemoryImageCacheMaximumSize);
    expect(lowMemoryImageCacheMaximumSize, 120);

    expect(
      applyImageCachePolicy(
        const PlaybackPreferences(lowMemoryMode: true, posterCacheLimitMb: 64),
      ),
      64,
    );
    expect(cache.maximumSizeBytes, 64 * miB);
    expect(cache.maximumSize, 120);

    expect(applyImageCachePolicy(const PlaybackPreferences()), 256);
    expect(cache.maximumSizeBytes, 256 * miB);
    expect(cache.maximumSize, 300);
  });

  test('image cache policy clears images when either budget shrinks', () {
    const miB = 1024 * 1024;
    final cache = _TrackingImageCache();
    cache.maximumSize = 300;
    cache.maximumSizeBytes = 512 * miB;

    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 512),
    );
    expect(cache.clearCalls, 0);
    expect(cache.clearLiveCalls, 0);

    // Repeated identical policy and growth do not clear.
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 512),
    );
    expect(cache.clearCalls, 0);
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 1024),
    );
    expect(cache.clearCalls, 0);
    expect(cache.maximumSizeBytes, 1024 * miB);
    expect(cache.maximumSize, 300);

    // Lowering the byte budget clears cache and live images once.
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 256),
    );
    expect(cache.clearCalls, 1);
    expect(cache.clearLiveCalls, 1);
    expect(cache.maximumSizeBytes, 256 * miB);

    // Lowering the byte budget again (256 → 96 МБ) clears once more.
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 96),
    );
    expect(cache.clearCalls, 2);
    expect(cache.maximumSizeBytes, 96 * miB);
    expect(cache.maximumSize, 300);

    // Same byte budget but fewer entries (low-memory mode) clears.
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 96, lowMemoryMode: true),
    );
    expect(cache.clearCalls, 3);
    expect(cache.clearLiveCalls, 3);
    expect(cache.maximumSize, 120);

    // Repeating the same low-memory policy again does not clear.
    applyImageCachePolicyTo(
      cache,
      const PlaybackPreferences(posterCacheLimitMb: 96, lowMemoryMode: true),
    );
    expect(cache.clearCalls, 3);
    expect(cache.clearLiveCalls, 3);
  });

  test('MediaKitBackend maps decoder modes to mpv hwdec', () {
    expect(MediaKitBackend.mpvHwdec(VideoDecoderMode.auto), 'auto-safe');
    expect(MediaKitBackend.mpvHwdec(VideoDecoderMode.hardware), 'auto');
    expect(MediaKitBackend.mpvHwdec(VideoDecoderMode.software), 'no');
  });

  test('PlayerController applies decoder mode before open and keeps it across '
      'source switches and re-opens', () async {
    final env = await _createController(
      const PlaybackPreferences(
        decoderMode: VideoDecoderMode.software,
        scrobblingEnabled: false,
      ),
    );
    await env.controller.open(_request());
    expect(env.backend.openedUrls, ['https://cdn.example/matrix.m3u8']);
    expect(env.backend.decoderModes, isNotEmpty);
    expect(env.backend.decoderModes.first, VideoDecoderMode.software);
    final firstOpen = env.backend.events.indexOf(
      'open:https://cdn.example/matrix.m3u8',
    );
    expect(firstOpen, greaterThan(0));
    expect(env.backend.events.take(firstOpen), contains('decoder:software'));
    expect(env.backend.decoderModes.last, VideoDecoderMode.software);
    expect(
      env.controller.playbackPreferences.decoderMode,
      VideoDecoderMode.software,
    );

    // Switching the source re-applies the mode before the new open.
    await env.controller.switchSource(1);
    expect(env.backend.openedUrls.last, 'https://cdn.example/matrix-720.m3u8');
    final switchOpen = env.backend.events.lastIndexOf(
      'open:https://cdn.example/matrix-720.m3u8',
    );
    expect(switchOpen, greaterThan(firstOpen));
    expect(env.backend.events[switchOpen - 1], 'decoder:software');
    expect(env.backend.decoderModes.last, VideoDecoderMode.software);

    // Re-opening media reuses the persisted mode.
    await env.controller.open(
      _request(
        sources: const [
          PlayableSource(
            sourceId: 'kodik:3',
            providerName: 'kodik',
            sourceType: 'hls',
            title: 'Другой фильм',
            quality: '1080p',
            playUrl: 'https://cdn.example/other.m3u8',
          ),
          PlayableSource(
            sourceId: 'alloha:3',
            providerName: 'alloha',
            sourceType: 'hls',
            title: 'Другой фильм 720p',
            quality: '720p',
            playUrl: 'https://cdn.example/other-720.m3u8',
          ),
        ],
      ),
    );
    final reopen = env.backend.events.lastIndexOf(
      'open:https://cdn.example/other.m3u8',
    );
    expect(reopen, greaterThan(switchOpen));
    expect(env.backend.events[reopen - 1], 'decoder:software');

    // Runtime switch persists and is used by the next source switch.
    await env.controller.setDecoderMode(VideoDecoderMode.hardware);
    expect(
      env.controller.playbackPreferences.decoderMode,
      VideoDecoderMode.hardware,
    );
    expect(env.prefs.value.decoderMode, VideoDecoderMode.hardware);
    expect(env.backend.decoderModes.last, VideoDecoderMode.hardware);
    await env.controller.switchSource(1);
    expect(env.backend.openedUrls.last, 'https://cdn.example/other-720.m3u8');
    final back = env.backend.events.lastIndexOf(
      'open:https://cdn.example/other-720.m3u8',
    );
    expect(env.backend.events[back - 1], 'decoder:hardware');
    expect(env.backend.decoderModes.last, VideoDecoderMode.hardware);

    env.controller.dispose();
    env.hub.dispose();
  });

  test(
    'PlayerController defaults to auto decoder and applies it to local files',
    () async {
      final env = await _createController(
        const PlaybackPreferences(scrobblingEnabled: false),
      );
      await env.controller.open(_request());
      expect(env.backend.decoderModes.first, VideoDecoderMode.auto);
      expect(
        env.backend.events[env.backend.events.indexOf(
              'open:https://cdn.example/matrix.m3u8',
            ) -
            1],
        'decoder:auto',
      );
      env.controller.dispose();
      env.hub.dispose();

      final local = await _createController(
        const PlaybackPreferences(
          decoderMode: VideoDecoderMode.hardware,
          scrobblingEnabled: false,
        ),
      );
      await local.controller.open(
        _request(sources: const [], localFilePath: 'C:\\Movies\\matrix.mkv'),
      );
      expect(local.backend.openedUrls, ['C:\\Movies\\matrix.mkv']);
      final openIndex = local.backend.events.indexOf(
        'open:C:\\Movies\\matrix.mkv',
      );
      expect(openIndex, greaterThan(0));
      expect(
        local.backend.events.take(openIndex),
        contains('decoder:hardware'),
      );
      expect(local.backend.decoderModes.last, VideoDecoderMode.hardware);
      expect(local.controller.fatalError, isNull);
      local.controller.dispose();
      local.hub.dispose();
    },
  );
}
