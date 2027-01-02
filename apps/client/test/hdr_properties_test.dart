import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/player/hdr_properties.dart';
import 'package:omnicinema/features/player/playback_backend.dart';

void main() {
  group('mpvToneMappingProperties', () {
    test('enabled applies HDR hint, BT.2390 tone mapping and deband', () {
      expect(mpvToneMappingProperties(true), <String, String>{
        'target-colorspace-hint': 'yes',
        'tone-mapping': 'bt.2390',
        'deband': 'yes',
      });
    });

    test('disabled restores mpv defaults', () {
      expect(mpvToneMappingProperties(false), <String, String>{
        'target-colorspace-hint': 'no',
        'tone-mapping': 'auto',
        'deband': 'no',
      });
    });
  });

  group('mpvSecondarySubtitleProperties', () {
    test('null disables the secondary subtitle track', () {
      expect(mpvSecondarySubtitleProperties(null), <String, String>{
        'secondary-sid': 'no',
      });
    });

    test('track id selects that track as secondary', () {
      expect(mpvSecondarySubtitleProperties(2), <String, String>{
        'secondary-sid': '2',
      });
      expect(mpvSecondarySubtitleProperties(17), <String, String>{
        'secondary-sid': '17',
      });
    });
  });

  group('mpvAudioDeviceProperties', () {
    test('null, empty and blank names fall back to auto', () {
      expect(mpvAudioDeviceProperties(null), <String, String>{
        'audio-device': 'auto',
      });
      expect(mpvAudioDeviceProperties(''), <String, String>{
        'audio-device': 'auto',
      });
      expect(mpvAudioDeviceProperties('   '), <String, String>{
        'audio-device': 'auto',
      });
    });

    test('explicit device name is trimmed and passed through', () {
      expect(
        mpvAudioDeviceProperties('  wasapi/{0.0.0.00000000}.{abc}  '),
        <String, String>{'audio-device': 'wasapi/{0.0.0.00000000}.{abc}'},
      );
      expect(mpvAudioDeviceProperties('alsa/plughw:1,0'), <String, String>{
        'audio-device': 'alsa/plughw:1,0',
      });
    });
  });

  group('parseMpvAudioDeviceList', () {
    test('parses name/description entries', () {
      const raw =
          '[{"name":"auto","description":"Автовыбор"},'
          '{"name":"wasapi/{dev}","description":"Динамики (Realtek)"}]';
      final devices = parseMpvAudioDeviceList(raw);
      expect(devices, hasLength(2));
      expect(devices[0].name, 'auto');
      expect(devices[0].description, 'Автовыбор');
      expect(devices[1].name, 'wasapi/{dev}');
      expect(devices[1].description, 'Динамики (Realtek)');
    });

    test('missing description defaults to an empty string', () {
      final devices = parseMpvAudioDeviceList('[{"name":"alsa/default"}]');
      expect(devices, hasLength(1));
      expect(devices.single.name, 'alsa/default');
      expect(devices.single.description, '');
    });

    test('skips nameless entries and tolerates non-map entries', () {
      final devices = parseMpvAudioDeviceList(
        '[{"name":"ok","description":"d"},{"name":"  "},"bad",42]',
      );
      expect(devices.map((d) => d.name).toList(), <String>['ok']);
    });

    test('invalid, empty and non-list input yields an empty list', () {
      expect(parseMpvAudioDeviceList(null), isEmpty);
      expect(parseMpvAudioDeviceList(''), isEmpty);
      expect(parseMpvAudioDeviceList('   '), isEmpty);
      expect(parseMpvAudioDeviceList('not json'), isEmpty);
      expect(parseMpvAudioDeviceList('{"name":"not-a-list"}'), isEmpty);
      expect(parseMpvAudioDeviceList('[]'), isEmpty);
    });
  });

  test('AudioDeviceOption keeps name and default description', () {
    const option = AudioDeviceOption(name: 'auto');
    expect(option.name, 'auto');
    expect(option.description, '');
    const withDescription = AudioDeviceOption(
      name: 'alsa/default',
      description: 'ALSA default',
    );
    expect(withDescription.description, 'ALSA default');
  });
}
