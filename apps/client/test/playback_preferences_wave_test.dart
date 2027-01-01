import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('new playback preference fields default and clamps behave', () {
    const defaults = PlaybackPreferences();
    expect(defaults.subtitlePosition, 10.0);
    expect(defaults.subtitleOutline, 1.0);
    expect(defaults.audioDelayMs, 0);
    expect(defaults.subtitleDelayMs, 0);
    expect(defaults.scrobblingEnabled, isTrue);
    expect(defaults.smartDownloadsEnabled, isFalse);
    expect(defaults.miniPlayerEnabled, isTrue);
    expect(defaults.decoderMode, VideoDecoderMode.auto);
    expect(defaults.lowMemoryMode, isFalse);
    expect(defaults.posterCacheLimitMb, 256);

    // Legacy call sites keep the defaults.
    const legacy = PlaybackPreferences(
      preferredStudio: 'Дубляж',
      autoSkipIntro: true,
    );
    expect(legacy.subtitlePosition, 10.0);
    expect(legacy.subtitleOutline, 1.0);
    expect(legacy.audioDelayMs, 0);
    expect(legacy.subtitleDelayMs, 0);
    expect(legacy.scrobblingEnabled, isTrue);
    expect(legacy.smartDownloadsEnabled, isFalse);
    expect(legacy.miniPlayerEnabled, isTrue);
    expect(legacy.decoderMode, VideoDecoderMode.auto);
    expect(legacy.lowMemoryMode, isFalse);
    expect(legacy.posterCacheLimitMb, 256);

    expect(PlaybackPreferences.defaultSubtitlePosition, 10.0);
    expect(PlaybackPreferences.defaultSubtitleOutline, 1.0);
    expect(PlaybackPreferences.clampSubtitlePosition(-5), 0);
    expect(PlaybackPreferences.clampSubtitlePosition(99), 50);
    expect(PlaybackPreferences.clampSubtitlePosition(12.5), 12.5);
    expect(PlaybackPreferences.clampSubtitlePosition(double.nan), 10.0);
    expect(PlaybackPreferences.clampSubtitlePosition(double.infinity), 10.0);
    expect(PlaybackPreferences.clampSubtitleOutline(-1), 0);
    expect(PlaybackPreferences.clampSubtitleOutline(9), 4);
    expect(PlaybackPreferences.clampSubtitleOutline(2.5), 2.5);
    expect(PlaybackPreferences.clampSubtitleOutline(double.nan), 1.0);
    expect(PlaybackPreferences.clampSubtitleOutline(double.infinity), 1.0);
    expect(PlaybackPreferences.clampAudioDelayMs(-99999), -5000);
    expect(PlaybackPreferences.clampAudioDelayMs(99999), 5000);
    expect(PlaybackPreferences.clampAudioDelayMs(-250), -250);
    expect(PlaybackPreferences.clampSubtitleDelayMs(-99999), -5000);
    expect(PlaybackPreferences.clampSubtitleDelayMs(99999), 5000);
    expect(PlaybackPreferences.clampSubtitleDelayMs(750), 750);
  });

  test('copyWith, equality and hashCode include the new fields', () {
    const base = PlaybackPreferences();
    const custom = PlaybackPreferences(
      subtitlePosition: 25,
      subtitleOutline: 2.5,
      audioDelayMs: 300,
      subtitleDelayMs: -200,
      scrobblingEnabled: false,
      smartDownloadsEnabled: true,
      miniPlayerEnabled: false,
    );
    expect(
      base.copyWith(
        subtitlePosition: 25,
        subtitleOutline: 2.5,
        audioDelayMs: 300,
        subtitleDelayMs: -200,
        scrobblingEnabled: false,
        smartDownloadsEnabled: true,
        miniPlayerEnabled: false,
      ),
      custom,
    );
    expect(
      custom.hashCode,
      const PlaybackPreferences(
        subtitlePosition: 25,
        subtitleOutline: 2.5,
        audioDelayMs: 300,
        subtitleDelayMs: -200,
        scrobblingEnabled: false,
        smartDownloadsEnabled: true,
        miniPlayerEnabled: false,
      ).hashCode,
    );
    expect(custom, isNot(base));
    expect(base.copyWith(subtitlePosition: 25), isNot(custom));
    expect(base.copyWith(subtitleOutline: 2.5), isNot(custom));
    expect(base.copyWith(audioDelayMs: 300), isNot(custom));
    expect(base.copyWith(subtitleDelayMs: -200), isNot(custom));
    expect(base.copyWith(scrobblingEnabled: false), isNot(custom));
    expect(base.copyWith(smartDownloadsEnabled: true), isNot(custom));
    expect(base.copyWith(miniPlayerEnabled: false), isNot(custom));
    expect(custom.copyWith(subtitlePosition: 25), custom);
    expect(custom.copyWith(smartDownloadsEnabled: true), custom);
  });

  test('SharedPlaybackPreferencesStore round-trips the new fields', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);
    expect(await store.load(), const PlaybackPreferences());

    const custom = PlaybackPreferences(
      subtitlePosition: 22.5,
      subtitleOutline: 2.0,
      audioDelayMs: -350,
      subtitleDelayMs: 420,
      scrobblingEnabled: false,
      smartDownloadsEnabled: true,
      miniPlayerEnabled: false,
    );
    await store.save(custom);
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitlePositionKey),
      22.5,
    );
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitleOutlineKey),
      2.0,
    );
    expect(prefs.getInt(SharedPlaybackPreferencesStore.audioDelayMsKey), -350);
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.subtitleDelayMsKey),
      420,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.scrobblingEnabledKey),
      isFalse,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.smartDownloadsEnabledKey),
      isTrue,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.miniPlayerEnabledKey),
      isFalse,
    );
    expect(await store.load(), custom);

    // Keys use the documented `playback.*` names.
    expect(
      SharedPlaybackPreferencesStore.subtitlePositionKey,
      'playback.subtitle_position',
    );
    expect(
      SharedPlaybackPreferencesStore.subtitleOutlineKey,
      'playback.subtitle_outline',
    );
    expect(
      SharedPlaybackPreferencesStore.audioDelayMsKey,
      'playback.audio_delay_ms',
    );
    expect(
      SharedPlaybackPreferencesStore.subtitleDelayMsKey,
      'playback.subtitle_delay_ms',
    );
    expect(
      SharedPlaybackPreferencesStore.scrobblingEnabledKey,
      'playback.scrobbling_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.smartDownloadsEnabledKey,
      'playback.smart_downloads_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.miniPlayerEnabledKey,
      'playback.mini_player_enabled',
    );
  });

  test('out-of-range and corrupt persisted values are sanitized', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);

    await store.save(
      const PlaybackPreferences(
        subtitlePosition: 99,
        subtitleOutline: -2,
        audioDelayMs: 99999,
        subtitleDelayMs: -99999,
      ),
    );
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitlePositionKey),
      50,
    );
    expect(
      prefs.getDouble(SharedPlaybackPreferencesStore.subtitleOutlineKey),
      0,
    );
    expect(prefs.getInt(SharedPlaybackPreferencesStore.audioDelayMsKey), 5000);
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.subtitleDelayMsKey),
      -5000,
    );
    final clamped = await store.load();
    expect(clamped.subtitlePosition, 50);
    expect(clamped.subtitleOutline, 0);
    expect(clamped.audioDelayMs, 5000);
    expect(clamped.subtitleDelayMs, -5000);

    // Garbage stored values fall back to the defaults without throwing.
    await prefs.setString(
      SharedPlaybackPreferencesStore.subtitlePositionKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.subtitleOutlineKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.audioDelayMsKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.subtitleDelayMsKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.scrobblingEnabledKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.smartDownloadsEnabledKey,
      'oops',
    );
    await prefs.setString(
      SharedPlaybackPreferencesStore.miniPlayerEnabledKey,
      'oops',
    );
    final fallback = await store.load();
    expect(fallback.subtitlePosition, 10.0);
    expect(fallback.subtitleOutline, 1.0);
    expect(fallback.audioDelayMs, 0);
    expect(fallback.subtitleDelayMs, 0);
    expect(fallback.scrobblingEnabled, isTrue);
    expect(fallback.smartDownloadsEnabled, isFalse);
    expect(fallback.miniPlayerEnabled, isTrue);

    // Numeric strings and out-of-range raw numbers are parsed and clamped.
    SharedPreferences.setMockInitialValues({
      'playback.subtitle_position': '75',
      'playback.subtitle_outline': 8.0,
      'playback.audio_delay_ms': '-123',
      'playback.subtitle_delay_ms': '777',
      'playback.scrobbling_enabled': false,
      'playback.smart_downloads_enabled': true,
      'playback.mini_player_enabled': false,
    });
    final prefs2 = await SharedPreferences.getInstance();
    final store2 = SharedPlaybackPreferencesStore(preferences: prefs2);
    final loaded = await store2.load();
    expect(loaded.subtitlePosition, 50);
    expect(loaded.subtitleOutline, 4);
    expect(loaded.audioDelayMs, -123);
    expect(loaded.subtitleDelayMs, 777);
    expect(loaded.scrobblingEnabled, isFalse);
    expect(loaded.smartDownloadsEnabled, isTrue);
    expect(loaded.miniPlayerEnabled, isFalse);
  });

  test('MemoryPlaybackPreferencesStore keeps the new fields', () async {
    final store = MemoryPlaybackPreferencesStore();
    expect((await store.load()).smartDownloadsEnabled, isFalse);
    const value = PlaybackPreferences(
      subtitlePosition: 33,
      subtitleOutline: 3.5,
      audioDelayMs: 250,
      subtitleDelayMs: -250,
      scrobblingEnabled: false,
      smartDownloadsEnabled: true,
      miniPlayerEnabled: false,
    );
    await store.save(value);
    expect(store.value, value);
    expect(await store.load(), value);
  });
}
