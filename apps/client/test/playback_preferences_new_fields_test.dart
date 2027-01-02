import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('new fields have documented defaults and keep const construction', () {
    const defaults = PlaybackPreferences();
    expect(defaults.realtimeSyncEnabled, isTrue);
    expect(defaults.killSwitchEnabled, isTrue);
    expect(defaults.heroTrailerEnabled, isTrue);
    expect(defaults.hdrToneMapping, isTrue);
    expect(defaults.dualSubtitlesEnabled, isFalse);
    expect(defaults.audioDevice, '');
    expect(defaults.speedMonitorEnabled, isTrue);
    expect(defaults.networkSpeedThresholdKbps, 1500);
    expect(defaults.autoSwitchOnSlow, isFalse);
    expect(defaults.sponsorBlockCategories, <String>[
      'sponsor',
      'selfpromo',
      'interaction',
      'intro',
      'outro',
    ]);

    expect(PlaybackPreferences.defaultNetworkSpeedThresholdKbps, 1500);
    expect(PlaybackPreferences.minNetworkSpeedThresholdKbps, 256);
    expect(PlaybackPreferences.maxNetworkSpeedThresholdKbps, 20000);
    expect(PlaybackPreferences.allowedSponsorBlockCategories, <String>[
      'sponsor',
      'selfpromo',
      'interaction',
      'intro',
      'outro',
      'preview',
      'music_offtopic',
      'filler',
      'poi_highlight',
    ]);

    // Legacy call sites keep the new defaults.
    const legacy = PlaybackPreferences(preferredStudio: 'Дубляж');
    expect(legacy.realtimeSyncEnabled, isTrue);
    expect(legacy.killSwitchEnabled, isTrue);
    expect(legacy.heroTrailerEnabled, isTrue);
    expect(legacy.hdrToneMapping, isTrue);
    expect(legacy.dualSubtitlesEnabled, isFalse);
    expect(legacy.audioDevice, '');
    expect(legacy.speedMonitorEnabled, isTrue);
    expect(legacy.networkSpeedThresholdKbps, 1500);
    expect(legacy.autoSwitchOnSlow, isFalse);
    expect(legacy.sponsorBlockCategories, defaults.sponsorBlockCategories);
  });

  test('TV-aware defaults for realtime sync and hero trailer', () {
    // Test environment builds the mobile variant.
    expect(PlaybackPreferences.defaultRealtimeSyncEnabled(), isTrue);
    expect(
      PlaybackPreferences.defaultRealtimeSyncEnabled(tvVariant: false),
      isTrue,
    );
    expect(
      PlaybackPreferences.defaultRealtimeSyncEnabled(tvVariant: true),
      isFalse,
    );
    expect(PlaybackPreferences.defaultHeroTrailerEnabled(), isTrue);
    expect(
      PlaybackPreferences.defaultHeroTrailerEnabled(tvVariant: false),
      isTrue,
    );
    expect(
      PlaybackPreferences.defaultHeroTrailerEnabled(tvVariant: true),
      isFalse,
    );

    // Store-level forwarders follow the same rules.
    expect(SharedPlaybackPreferencesStore.defaultRealtimeSyncEnabled(), isTrue);
    expect(
      SharedPlaybackPreferencesStore.defaultRealtimeSyncEnabled(
        tvVariant: true,
      ),
      isFalse,
    );
    expect(SharedPlaybackPreferencesStore.defaultHeroTrailerEnabled(), isTrue);
    expect(
      SharedPlaybackPreferencesStore.defaultHeroTrailerEnabled(tvVariant: true),
      isFalse,
    );
  });

  test('clampNetworkSpeedThresholdKbps clamps into 256..20000', () {
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(0), 256);
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(-50), 256);
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(256), 256);
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(1500), 1500);
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(20000), 20000);
    expect(PlaybackPreferences.clampNetworkSpeedThresholdKbps(99999), 20000);
    expect(
      SharedPlaybackPreferencesStore.clampNetworkSpeedThresholdKbps(5),
      256,
    );
  });

  test('normalizeSponsorBlockCategories sanitizes input', () {
    expect(
      PlaybackPreferences.normalizeSponsorBlockCategories(<Object?>[
        ' SPONSOR ',
        'selfpromo',
        'unknown',
        'sponsor',
        'Intro',
        42,
        null,
        '  ',
      ]),
      <String>['sponsor', 'selfpromo', 'intro'],
    );
    expect(
      PlaybackPreferences.normalizeSponsorBlockCategories(<String>[]),
      isEmpty,
    );
    expect(
      PlaybackPreferences.normalizeSponsorBlockCategories(
        PlaybackPreferences.allowedSponsorBlockCategories.reversed,
      ).first,
      'poi_highlight',
    );
  });

  test('copyWith, equality and hashCode include the new fields', () {
    const base = PlaybackPreferences();
    const custom = PlaybackPreferences(
      realtimeSyncEnabled: false,
      killSwitchEnabled: false,
      heroTrailerEnabled: false,
      hdrToneMapping: false,
      dualSubtitlesEnabled: true,
      audioDevice: 'hdmi:1',
      speedMonitorEnabled: false,
      networkSpeedThresholdKbps: 4096,
      autoSwitchOnSlow: true,
      sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
    );
    expect(
      base.copyWith(
        realtimeSyncEnabled: false,
        killSwitchEnabled: false,
        heroTrailerEnabled: false,
        hdrToneMapping: false,
        dualSubtitlesEnabled: true,
        audioDevice: ' hdmi:1 ',
        speedMonitorEnabled: false,
        networkSpeedThresholdKbps: 4096,
        autoSwitchOnSlow: true,
        sponsorBlockCategories: <String>[' SPONSOR ', 'poi_highlight'],
      ),
      custom,
    );
    expect(
      custom.hashCode,
      const PlaybackPreferences(
        realtimeSyncEnabled: false,
        killSwitchEnabled: false,
        heroTrailerEnabled: false,
        hdrToneMapping: false,
        dualSubtitlesEnabled: true,
        audioDevice: 'hdmi:1',
        speedMonitorEnabled: false,
        networkSpeedThresholdKbps: 4096,
        autoSwitchOnSlow: true,
        sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
      ).hashCode,
    );
    expect(custom, isNot(base));
    expect(base.copyWith(realtimeSyncEnabled: false), isNot(custom));
    expect(base.copyWith(killSwitchEnabled: false), isNot(custom));
    expect(base.copyWith(heroTrailerEnabled: false), isNot(custom));
    expect(base.copyWith(hdrToneMapping: false), isNot(custom));
    expect(base.copyWith(dualSubtitlesEnabled: true), isNot(custom));
    expect(base.copyWith(audioDevice: 'hdmi:1'), isNot(custom));
    expect(base.copyWith(speedMonitorEnabled: false), isNot(custom));
    expect(base.copyWith(networkSpeedThresholdKbps: 4096), isNot(custom));
    expect(base.copyWith(autoSwitchOnSlow: true), isNot(custom));
    expect(
      base.copyWith(
        sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
      ),
      isNot(custom),
    );
    expect(custom.copyWith(realtimeSyncEnabled: false), custom);
    expect(custom.copyWith(audioDevice: 'hdmi:1'), custom);
    expect(custom.copyWith(networkSpeedThresholdKbps: 4096), custom);

    // copyWith normalizes and clamps its inputs.
    expect(
      base.copyWith(networkSpeedThresholdKbps: 99999).networkSpeedThresholdKbps,
      20000,
    );
    expect(
      base
          .copyWith(sponsorBlockCategories: <String>['OUTRO', 'bad', 'outro'])
          .sponsorBlockCategories,
      <String>['outro'],
    );

    // List contents (not identity) define equality and hashCode.
    final first = const PlaybackPreferences(
      sponsorBlockCategories: <String>['intro', 'outro'],
    );
    final second = PlaybackPreferences(
      sponsorBlockCategories: <String>['intro', 'outro'],
    );
    expect(first, second);
    expect(first.hashCode, second.hashCode);
    expect(
      first,
      isNot(
        const PlaybackPreferences(
          sponsorBlockCategories: <String>['outro', 'intro'],
        ),
      ),
    );
  });

  test('toJson/fromJson round-trips all new fields', () {
    const custom = PlaybackPreferences(
      preferredStudio: 'Дубляж',
      realtimeSyncEnabled: false,
      killSwitchEnabled: false,
      heroTrailerEnabled: false,
      hdrToneMapping: false,
      dualSubtitlesEnabled: true,
      audioDevice: 'HDMI 0',
      speedMonitorEnabled: false,
      networkSpeedThresholdKbps: 2048,
      autoSwitchOnSlow: true,
      sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
    );
    final json = custom.toJson();
    expect(json['realtime_sync_enabled'], isFalse);
    expect(json['kill_switch_enabled'], isFalse);
    expect(json['hero_trailer_enabled'], isFalse);
    expect(json['hdr_tone_mapping'], isFalse);
    expect(json['dual_subtitles_enabled'], isTrue);
    expect(json['audio_device'], 'HDMI 0');
    expect(json['speed_monitor_enabled'], isFalse);
    expect(json['network_speed_threshold_kbps'], 2048);
    expect(json['auto_switch_on_slow'], isTrue);
    expect(json['sponsor_block_categories'], <String>[
      'sponsor',
      'poi_highlight',
    ]);
    expect(PlaybackPreferences.fromJson(json), custom);

    // Missing fields keep defaults (old payloads).
    final legacy = PlaybackPreferences.fromJson(<String, dynamic>{
      'preferred_studio': 'LostFilm',
    });
    expect(legacy.preferredStudio, 'LostFilm');
    expect(legacy.realtimeSyncEnabled, isTrue);
    expect(legacy.killSwitchEnabled, isTrue);
    expect(legacy.heroTrailerEnabled, isTrue);
    expect(legacy.hdrToneMapping, isTrue);
    expect(legacy.dualSubtitlesEnabled, isFalse);
    expect(legacy.audioDevice, '');
    expect(legacy.speedMonitorEnabled, isTrue);
    expect(legacy.networkSpeedThresholdKbps, 1500);
    expect(legacy.autoSwitchOnSlow, isFalse);
    expect(legacy.sponsorBlockCategories, <String>[
      'sponsor',
      'selfpromo',
      'interaction',
      'intro',
      'outro',
    ]);
    expect(PlaybackPreferences.fromJson('oops'), const PlaybackPreferences());
    expect(PlaybackPreferences.fromJson(null), const PlaybackPreferences());
  });

  test('fromJson sanitizes corrupt and out-of-range new fields', () {
    final parsed = PlaybackPreferences.fromJson(<String, dynamic>{
      'realtime_sync_enabled': 'yes',
      'kill_switch_enabled': 'yes',
      'hero_trailer_enabled': 0,
      'hdr_tone_mapping': 'no',
      'dual_subtitles_enabled': 1,
      'audio_device': '  hdmi:1  ',
      'speed_monitor_enabled': 'x',
      'network_speed_threshold_kbps': 999999,
      'auto_switch_on_slow': 'x',
      'sponsor_block_categories': <Object?>[
        ' SPONSOR ',
        'bogus',
        'sponsor',
        'Intro',
      ],
    });
    expect(parsed.realtimeSyncEnabled, isTrue);
    expect(parsed.killSwitchEnabled, isTrue);
    expect(parsed.heroTrailerEnabled, isTrue);
    expect(parsed.hdrToneMapping, isTrue);
    expect(parsed.dualSubtitlesEnabled, isFalse);
    expect(parsed.audioDevice, 'hdmi:1');
    expect(parsed.speedMonitorEnabled, isTrue);
    expect(parsed.networkSpeedThresholdKbps, 20000);
    expect(parsed.autoSwitchOnSlow, isFalse);
    expect(parsed.sponsorBlockCategories, <String>['sponsor', 'intro']);

    final low = PlaybackPreferences.fromJson(<String, dynamic>{
      'network_speed_threshold_kbps': '5',
      'sponsor_block_categories': <String>[],
    });
    expect(low.networkSpeedThresholdKbps, 256);
    expect(low.sponsorBlockCategories, isEmpty);

    // Comma-separated strings are accepted as a tolerant fallback.
    final comma = PlaybackPreferences.fromJson(<String, dynamic>{
      'network_speed_threshold_kbps': '2048',
      'sponsor_block_categories': 'intro, OUTRO, nope',
    });
    expect(comma.networkSpeedThresholdKbps, 2048);
    expect(comma.sponsorBlockCategories, <String>['intro', 'outro']);

    // Wrong JSON types fall back to defaults, not crashes.
    final wrongTypes = PlaybackPreferences.fromJson(<String, dynamic>{
      'dual_subtitles_enabled': <String>[],
      'audio_device': 42,
      'network_speed_threshold_kbps': <String>[],
      'sponsor_block_categories': 42,
    });
    expect(wrongTypes.dualSubtitlesEnabled, isFalse);
    expect(wrongTypes.audioDevice, '');
    expect(wrongTypes.networkSpeedThresholdKbps, 1500);
    expect(
      wrongTypes.sponsorBlockCategories,
      PlaybackPreferences.defaultSponsorBlockCategories,
    );
  });

  test('SharedPlaybackPreferencesStore persists new fields and keys', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final prefs = await SharedPreferences.getInstance();
    final store = SharedPlaybackPreferencesStore(preferences: prefs);
    expect(await store.load(), const PlaybackPreferences());

    expect(
      SharedPlaybackPreferencesStore.realtimeSyncEnabledKey,
      'playback.realtime_sync_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.killSwitchEnabledKey,
      'playback.kill_switch_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.heroTrailerEnabledKey,
      'playback.hero_trailer_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.hdrToneMappingKey,
      'playback.hdr_tone_mapping',
    );
    expect(
      SharedPlaybackPreferencesStore.dualSubtitlesEnabledKey,
      'playback.dual_subtitles_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.audioDeviceKey,
      'playback.audio_device',
    );
    expect(
      SharedPlaybackPreferencesStore.speedMonitorEnabledKey,
      'playback.speed_monitor_enabled',
    );
    expect(
      SharedPlaybackPreferencesStore.networkSpeedThresholdKbpsKey,
      'playback.network_speed_threshold_kbps',
    );
    expect(
      SharedPlaybackPreferencesStore.autoSwitchOnSlowKey,
      'playback.auto_switch_on_slow',
    );
    expect(
      SharedPlaybackPreferencesStore.sponsorBlockCategoriesKey,
      'playback.sponsor_block_categories',
    );

    const custom = PlaybackPreferences(
      realtimeSyncEnabled: false,
      killSwitchEnabled: false,
      heroTrailerEnabled: false,
      hdrToneMapping: false,
      dualSubtitlesEnabled: true,
      audioDevice: 'hdmi:1',
      speedMonitorEnabled: false,
      networkSpeedThresholdKbps: 4096,
      autoSwitchOnSlow: true,
      sponsorBlockCategories: <String>['sponsor', 'poi_highlight'],
    );
    await store.save(custom);
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.realtimeSyncEnabledKey),
      isFalse,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.killSwitchEnabledKey),
      isFalse,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.heroTrailerEnabledKey),
      isFalse,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.hdrToneMappingKey),
      isFalse,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.dualSubtitlesEnabledKey),
      isTrue,
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.audioDeviceKey),
      'hdmi:1',
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.speedMonitorEnabledKey),
      isFalse,
    );
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.networkSpeedThresholdKbpsKey),
      4096,
    );
    expect(
      prefs.getBool(SharedPlaybackPreferencesStore.autoSwitchOnSlowKey),
      isTrue,
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.sponsorBlockCategoriesKey),
      'sponsor,poi_highlight',
    );
    expect(await store.load(), custom);

    // Out-of-range values are clamped on save and categories normalized.
    await store.save(
      const PlaybackPreferences(
        networkSpeedThresholdKbps: 99999,
        sponsorBlockCategories: <String>['OUTRO', 'bad', 'outro', ' intro '],
      ),
    );
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.networkSpeedThresholdKbpsKey),
      20000,
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.sponsorBlockCategoriesKey),
      'outro,intro',
    );
    await store.save(const PlaybackPreferences(networkSpeedThresholdKbps: 1));
    expect(
      prefs.getInt(SharedPlaybackPreferencesStore.networkSpeedThresholdKbpsKey),
      256,
    );

    // Empty list persists as an empty string (SponsorBlock disabled).
    await store.save(
      const PlaybackPreferences(sponsorBlockCategories: <String>[]),
    );
    expect(
      prefs.getString(SharedPlaybackPreferencesStore.sponsorBlockCategoriesKey),
      '',
    );
    final disabled = await store.load();
    expect(disabled.sponsorBlockCategories, isEmpty);
  });

  test(
    'store load sanitizes persisted values and falls back on garbage',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{
        'playback.realtime_sync_enabled': false,
        'playback.kill_switch_enabled': false,
        'playback.hero_trailer_enabled': false,
        'playback.hdr_tone_mapping': false,
        'playback.dual_subtitles_enabled': true,
        'playback.audio_device': '  usb-dac  ',
        'playback.speed_monitor_enabled': false,
        'playback.network_speed_threshold_kbps': 999999,
        'playback.auto_switch_on_slow': true,
        'playback.sponsor_block_categories': 'INTRO, nope, intro, Outro',
      });
      final prefs = await SharedPreferences.getInstance();
      final loaded = await SharedPlaybackPreferencesStore(preferences: prefs)
          .load();
      expect(loaded.realtimeSyncEnabled, isFalse);
      expect(loaded.killSwitchEnabled, isFalse);
      expect(loaded.heroTrailerEnabled, isFalse);
      expect(loaded.hdrToneMapping, isFalse);
      expect(loaded.dualSubtitlesEnabled, isTrue);
      expect(loaded.audioDevice, 'usb-dac');
      expect(loaded.speedMonitorEnabled, isFalse);
      expect(loaded.networkSpeedThresholdKbps, 20000);
      expect(loaded.autoSwitchOnSlow, isTrue);
      expect(loaded.sponsorBlockCategories, <String>['intro', 'outro']);

      // Empty stored string means an empty list, not the defaults.
      SharedPreferences.setMockInitialValues(<String, Object>{
        'playback.sponsor_block_categories': '',
      });
      final prefsEmpty = await SharedPreferences.getInstance();
      final storedEmpty = await SharedPlaybackPreferencesStore(
        preferences: prefsEmpty,
      ).load();
      expect(storedEmpty.sponsorBlockCategories, isEmpty);

      // Corrupt / wrong-type persisted values fall back to the defaults.
      SharedPreferences.setMockInitialValues(<String, Object>{
        'playback.realtime_sync_enabled': 'oops',
        'playback.kill_switch_enabled': 'oops',
        'playback.hero_trailer_enabled': 'oops',
        'playback.hdr_tone_mapping': 'oops',
        'playback.dual_subtitles_enabled': 'oops',
        'playback.audio_device': 42,
        'playback.speed_monitor_enabled': 'oops',
        'playback.network_speed_threshold_kbps': 'oops',
        'playback.auto_switch_on_slow': 'oops',
        'playback.sponsor_block_categories': 42,
      });
      final prefsCorrupt = await SharedPreferences.getInstance();
      final corrupt = await SharedPlaybackPreferencesStore(
        preferences: prefsCorrupt,
      ).load();
      expect(corrupt.realtimeSyncEnabled, isTrue);
      expect(corrupt.killSwitchEnabled, isTrue);
      expect(corrupt.heroTrailerEnabled, isTrue);
      expect(corrupt.hdrToneMapping, isTrue);
      expect(corrupt.dualSubtitlesEnabled, isFalse);
      expect(corrupt.audioDevice, '');
      expect(corrupt.speedMonitorEnabled, isTrue);
      expect(corrupt.networkSpeedThresholdKbps, 1500);
      expect(corrupt.autoSwitchOnSlow, isFalse);
      expect(
        corrupt.sponsorBlockCategories,
        PlaybackPreferences.defaultSponsorBlockCategories,
      );

      // Numeric strings are parsed and clamped.
      SharedPreferences.setMockInitialValues(<String, Object>{
        'playback.network_speed_threshold_kbps': '1024',
      });
      final prefsString = await SharedPreferences.getInstance();
      final parsed = await SharedPlaybackPreferencesStore(
        preferences: prefsString,
      ).load();
      expect(parsed.networkSpeedThresholdKbps, 1024);
    },
  );

  test('MemoryPlaybackPreferencesStore keeps new fields', () async {
    final store = MemoryPlaybackPreferencesStore();
    expect((await store.load()).realtimeSyncEnabled, isTrue);
    const value = PlaybackPreferences(
      realtimeSyncEnabled: false,
      killSwitchEnabled: false,
      heroTrailerEnabled: false,
      hdrToneMapping: false,
      dualSubtitlesEnabled: true,
      audioDevice: 'hdmi:1',
      speedMonitorEnabled: false,
      networkSpeedThresholdKbps: 2048,
      autoSwitchOnSlow: true,
      sponsorBlockCategories: <String>['intro'],
    );
    await store.save(value);
    expect(store.value, value);
    expect(await store.load(), value);
  });
}
