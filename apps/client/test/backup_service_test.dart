import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/settings/backup_service.dart';
import 'package:omnicinema/features/settings/playback_preferences.dart';

const _customPlayback = PlaybackPreferences(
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
  realtimeSyncEnabled: false,
  killSwitchEnabled: false,
  heroTrailerEnabled: false,
  hdrToneMapping: false,
  dualSubtitlesEnabled: true,
  audioDevice: 'hdmi:1',
  speedMonitorEnabled: false,
  networkSpeedThresholdKbps: 4096,
  autoSwitchOnSlow: true,
  sponsorBlockCategories: <String>['sponsor', 'poi_highlight', 'outro'],
);

void main() {
  group('SettingsBackupService.exportJson', () {
    test('writes stable format header and omits null sections', () {
      final service = SettingsBackupService(
        clock: () => DateTime.utc(2027, 1, 2, 3, 4, 5),
      );
      final raw = service.exportJson(
        playback: _customPlayback,
        tvPreferences: null,
        translationPreferences: null,
      );
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      expect(decoded.keys.toList(), <String>[
        'format',
        'version',
        'exported_at',
        'playback',
      ]);
      expect(decoded['format'], 'omnicinema-backup');
      expect(decoded['version'], 1);
      expect(decoded['exported_at'], '2027-01-02T03:04:05.000Z');
      expect(decoded.containsKey('tv'), isFalse);
      expect(decoded.containsKey('translation'), isFalse);
      expect(decoded.containsKey('extra'), isFalse);
      // Pretty-printed for readability when pasted into a dialog.
      expect(raw, contains('\n'));
      final playback = decoded['playback'] as Map<String, dynamic>;
      expect(playback['realtime_sync_enabled'], isFalse);
      expect(playback['kill_switch_enabled'], isFalse);
      expect(playback['hero_trailer_enabled'], isFalse);
      expect(playback['hdr_tone_mapping'], isFalse);
      expect(playback['dual_subtitles_enabled'], isTrue);
      expect(playback['audio_device'], 'hdmi:1');
      expect(playback['speed_monitor_enabled'], isFalse);
      expect(playback['network_speed_threshold_kbps'], 4096);
      expect(playback['auto_switch_on_slow'], isTrue);
      expect(playback['sponsor_block_categories'], <String>[
        'sponsor',
        'poi_highlight',
        'outro',
      ]);
    });

    test('includes tv, translation and extra sections in stable order', () {
      final service = SettingsBackupService(
        clock: () => DateTime.utc(2027, 1, 2),
      );
      final raw = service.exportJson(
        playback: const PlaybackPreferences(),
        tvPreferences: <String, dynamic>{
          'version': 1,
          'screensaver_enabled': false,
          'screensaver_minutes': 15,
          'rows': <Object?>[],
        },
        translationPreferences: <String, dynamic>{'auto_translate': true},
        extra: <String, dynamic>{'theme': 'dark'},
      );
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      expect(decoded.keys.toList(), <String>[
        'format',
        'version',
        'exported_at',
        'playback',
        'tv',
        'translation',
        'extra',
      ]);
      expect(decoded['tv'], <String, dynamic>{
        'version': 1,
        'screensaver_enabled': false,
        'screensaver_minutes': 15,
        'rows': <Object?>[],
      });
      expect(decoded['translation'], <String, dynamic>{'auto_translate': true});
      expect(decoded['extra'], <String, dynamic>{'theme': 'dark'});
    });

    test('never emits secret-like keys', () {
      final service = SettingsBackupService();
      final raw = service.exportJson(
        playback: _customPlayback,
        tvPreferences: const <String, dynamic>{'version': 1},
        translationPreferences: const <String, dynamic>{
          'auto_translate': false,
        },
        extra: const <String, dynamic>{'theme': 'dark'},
      );
      final banned = RegExp(
        r'(^|_)(pin|token|vault|secret|password|cookie|auth)(_|$)',
      );
      void walk(Object? node) {
        if (node is Map) {
          for (final entry in node.entries) {
            final key = entry.key.toString().toLowerCase();
            expect(
              banned.hasMatch(key),
              isFalse,
              reason: 'backup must not contain secret-like key «$key»',
            );
            walk(entry.value);
          }
        } else if (node is List) {
          for (final item in node) {
            walk(item);
          }
        }
      }

      walk(jsonDecode(raw));
      // The output is valid UTF-8 JSON with Russian error-free header.
      expect(raw.contains('omnicinema-backup'), isTrue);
    });
  });

  group('SettingsBackupService.parse', () {
    test('round-trips playback, tv, translation and extra', () {
      final service = SettingsBackupService(
        clock: () => DateTime.utc(2027, 5, 6, 7, 8, 9),
      );
      final raw = service.exportJson(
        playback: _customPlayback,
        tvPreferences: <String, dynamic>{
          'version': 1,
          'screensaver_enabled': true,
          'screensaver_minutes': 10,
          'rows': <Object?>[
            <String, Object?>{'id': 'favorites', 'visible': false},
          ],
        },
        translationPreferences: <String, dynamic>{'auto_translate': true},
        extra: <String, dynamic>{'ui': 'aurora'},
      );
      final imported = service.parse(raw);
      expect(imported.playback, _customPlayback);
      expect(imported.tv, <String, dynamic>{
        'version': 1,
        'screensaver_enabled': true,
        'screensaver_minutes': 10,
        'rows': <Object?>[
          <String, Object?>{'id': 'favorites', 'visible': false},
        ],
      });
      expect(imported.translation, <String, dynamic>{'auto_translate': true});
      expect(imported.extra, <String, dynamic>{'ui': 'aurora'});
      expect(imported.exportedAt, '2027-05-06T07:08:09.000Z');
    });

    test('round-trips an empty SponsorBlock category list', () {
      final service = SettingsBackupService();
      const playback = PlaybackPreferences(sponsorBlockCategories: <String>[]);
      final raw = service.exportJson(
        playback: playback,
        tvPreferences: null,
        translationPreferences: null,
      );
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      expect(
        (decoded['playback']
            as Map<String, dynamic>)['sponsor_block_categories'],
        <String>[],
      );
      final imported = service.parse(raw);
      expect(imported.playback.sponsorBlockCategories, isEmpty);
      expect(imported.playback, playback);
    });

    test('rejects empty and non-JSON input with Russian messages', () {
      final service = SettingsBackupService();
      expect(
        () => service.parse('   '),
        throwsA(
          isA<BackupFormatException>().having(
            (error) => error.message,
            'message',
            contains('Пустой текст резервной копии'),
          ),
        ),
      );
      expect(
        () => service.parse('{not json'),
        throwsA(
          isA<BackupFormatException>().having(
            (error) => error.message,
            'message',
            contains('Некорректный JSON'),
          ),
        ),
      );
      expect(
        () => service.parse('[1, 2, 3]'),
        throwsA(
          isA<BackupFormatException>().having(
            (error) => error.message,
            'message',
            contains('JSON-объектом'),
          ),
        ),
      );
      expect(
        () => service.parse('"text"'),
        throwsA(isA<BackupFormatException>()),
      );
    });

    test('rejects unknown or missing format', () {
      final service = SettingsBackupService();
      expect(
        () => service.parse(
          jsonEncode(<String, dynamic>{
            'format': 'other-app',
            'version': 1,
            'playback': <String, dynamic>{},
          }),
        ),
        throwsA(
          isA<BackupFormatException>().having(
            (error) => error.message,
            'message',
            allOf(contains('Неизвестный формат'), contains('other-app')),
          ),
        ),
      );
      expect(
        () => service.parse(
          jsonEncode(<String, dynamic>{
            'version': 1,
            'playback': <String, dynamic>{},
          }),
        ),
        throwsA(
          isA<BackupFormatException>().having(
            (error) => error.message,
            'message',
            contains('не указан'),
          ),
        ),
      );
    });

    test('rejects unsupported or missing version', () {
      final service = SettingsBackupService();
      for (final version in <Object?>[2, 0, '1x', null]) {
        final payload = <String, dynamic>{
          'format': 'omnicinema-backup',
          'version': ?version,
          'playback': <String, dynamic>{},
        };
        expect(
          () => service.parse(jsonEncode(payload)),
          throwsA(
            isA<BackupFormatException>().having(
              (error) => error.message,
              'message',
              contains('Неподдерживаемая версия резервной копии'),
            ),
          ),
          reason: 'version $version must be rejected',
        );
      }
      // Numeric integral versions are accepted.
      final parsed = service.parse(
        jsonEncode(<String, dynamic>{
          'format': 'omnicinema-backup',
          'version': 1.0,
          'playback': <String, dynamic>{},
        }),
      );
      expect(parsed.playback, const PlaybackPreferences());
    });

    test(
      'requires the playback section object and validates other sections',
      () {
        final service = SettingsBackupService();
        expect(
          () => service.parse(
            jsonEncode(<String, dynamic>{
              'format': 'omnicinema-backup',
              'version': 1,
            }),
          ),
          throwsA(
            isA<BackupFormatException>().having(
              (error) => error.message,
              'message',
              contains('отсутствует раздел playback'),
            ),
          ),
        );
        expect(
          () => service.parse(
            jsonEncode(<String, dynamic>{
              'format': 'omnicinema-backup',
              'version': 1,
              'playback': <Object?>[],
            }),
          ),
          throwsA(isA<BackupFormatException>()),
        );
        expect(
          () => service.parse(
            jsonEncode(<String, dynamic>{
              'format': 'omnicinema-backup',
              'version': 1,
              'playback': <String, dynamic>{},
              'tv': 'nope',
            }),
          ),
          throwsA(
            isA<BackupFormatException>().having(
              (error) => error.message,
              'message',
              contains('«tv»'),
            ),
          ),
        );
        expect(
          () => service.parse(
            jsonEncode(<String, dynamic>{
              'format': 'omnicinema-backup',
              'version': 1,
              'playback': <String, dynamic>{},
              'translation': 5,
            }),
          ),
          throwsA(isA<BackupFormatException>()),
        );
        expect(
          () => service.parse(
            jsonEncode(<String, dynamic>{
              'format': 'omnicinema-backup',
              'version': 1,
              'playback': <String, dynamic>{},
              'extra': <Object?>[],
            }),
          ),
          throwsA(isA<BackupFormatException>()),
        );
      },
    );

    test('ignores unknown fields at every level', () {
      final service = SettingsBackupService();
      final imported = service.parse(
        jsonEncode(<String, dynamic>{
          'format': 'omnicinema-backup',
          'version': 1,
          'future_top_level': <String, dynamic>{'x': 1},
          'playback': <String, dynamic>{
            'preferred_studio': 'Дубляж',
            'future_playback_field': 42,
            'sponsor_block_categories': <String>['intro', 'unknown_cat'],
          },
          'tv': <String, dynamic>{'future_tv_field': true},
        }),
      );
      expect(imported.playback.preferredStudio, 'Дубляж');
      expect(imported.playback.sponsorBlockCategories, <String>['intro']);
      expect(imported.tv, <String, dynamic>{'future_tv_field': true});
      expect(imported.translation, isNull);
      expect(imported.extra, isNull);
      expect(imported.exportedAt, isNull);
    });

    test('clamps invalid numeric values and sanitizes categories', () {
      final service = SettingsBackupService();
      final imported = service.parse(
        jsonEncode(<String, dynamic>{
          'format': 'omnicinema-backup',
          'version': 1,
          'exported_at': ' 2027-01-02T00:00:00Z ',
          'playback': <String, dynamic>{
            'network_speed_threshold_kbps': 999999,
            'subtitle_font_size': 999,
            'audio_delay_ms': '-777',
            'audio_device': '  hdmi:0  ',
            'kill_switch_enabled': 'yes',
            'hdr_tone_mapping': false,
            'sponsor_block_categories': <Object?>[
              ' SPONSOR ',
              'bogus',
              'sponsor',
              ' Intro',
              'MUSIC_OFFTOPIC',
            ],
          },
        }),
      );
      expect(
        imported.playback.networkSpeedThresholdKbps,
        PlaybackPreferences.maxNetworkSpeedThresholdKbps,
      );
      expect(imported.playback.subtitleFontSize, 48);
      expect(imported.playback.audioDelayMs, -777);
      expect(imported.playback.audioDevice, 'hdmi:0');
      // Non-bool falls back to the default (true for kill-switch).
      expect(imported.playback.killSwitchEnabled, isTrue);
      expect(imported.playback.hdrToneMapping, isFalse);
      expect(imported.playback.sponsorBlockCategories, <String>[
        'sponsor',
        'intro',
        'music_offtopic',
      ]);
      expect(imported.exportedAt, '2027-01-02T00:00:00Z');

      final low = service.parse(
        jsonEncode(<String, dynamic>{
          'format': 'omnicinema-backup',
          'version': 1,
          'playback': <String, dynamic>{
            'network_speed_threshold_kbps': '5',
            'sponsor_block_categories': 'intro, outro, nope',
          },
        }),
      );
      expect(
        low.playback.networkSpeedThresholdKbps,
        PlaybackPreferences.minNetworkSpeedThresholdKbps,
      );
      expect(low.playback.sponsorBlockCategories, <String>['intro', 'outro']);

      // Old backups without the new fields keep their defaults.
      final legacy = service.parse(
        jsonEncode(<String, dynamic>{
          'format': 'omnicinema-backup',
          'version': 1,
          'playback': <String, dynamic>{'preferred_studio': 'LostFilm'},
        }),
      );
      expect(legacy.playback.preferredStudio, 'LostFilm');
      expect(legacy.playback.realtimeSyncEnabled, isTrue);
      expect(legacy.playback.killSwitchEnabled, isTrue);
      expect(legacy.playback.heroTrailerEnabled, isTrue);
      expect(legacy.playback.hdrToneMapping, isTrue);
      expect(legacy.playback.dualSubtitlesEnabled, isFalse);
      expect(legacy.playback.audioDevice, isEmpty);
      expect(legacy.playback.speedMonitorEnabled, isTrue);
      expect(legacy.playback.networkSpeedThresholdKbps, 1500);
      expect(legacy.playback.autoSwitchOnSlow, isFalse);
      expect(legacy.playback.sponsorBlockCategories, <String>[
        'sponsor',
        'selfpromo',
        'interaction',
        'intro',
        'outro',
      ]);
    });
  });
}
