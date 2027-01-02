import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:media_kit/media_kit.dart';
import 'package:omnicinema/features/player/media_kit_backend.dart';
import 'package:omnicinema/features/player/media_session.dart';
import 'package:omnicinema/features/player/mpv_property.dart';

import 'support/player_fakes.dart';

const MethodChannel _mediaSessionChannel = MethodChannel(
  'com.thodstein.omnicinema/media_session',
);

class _FakeMpvPlatformPlayer extends PlatformPlayer
    implements MpvPropertyTarget {
  _FakeMpvPlatformPlayer() : super(configuration: const PlayerConfiguration());

  final Map<String, String> properties = <String, String>{};
  String audioDeviceList = '';
  bool throwOnGet = false;
  String? openedUri;
  bool openedPlay = true;

  @override
  Future<void> open(Playable playable, {bool play = true}) async {
    openedPlay = play;
    if (playable is Media) openedUri = playable.uri;
  }

  @override
  Future<void> play() async {}

  @override
  Future<void> pause() async {}

  @override
  Future<void> seek(Duration position) async {}

  @override
  Future<void> setVolume(double volume) async {}

  @override
  Future<void> setRate(double rate) async {}

  @override
  Future<void> setProperty(String property, String value) async {
    properties[property] = value;
  }

  @override
  Future<String> getProperty(String property) async {
    if (throwOnGet) throw StateError('mpv property unavailable');
    if (property == 'audio-device-list') return audioDeviceList;
    return properties[property] ?? '';
  }
}

MediaKitBackend _backendWith(_FakeMpvPlatformPlayer fake) {
  return MediaKitBackend(video: false, player: Player(platformPlayer: fake));
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  tearDown(() {
    debugDefaultTargetPlatformOverride = null;
    messenger.setMockMethodCallHandler(_mediaSessionChannel, null);
    _mediaSessionChannel.setMethodCallHandler(null);
  });

  group('MediaSessionBridge', () {
    test('is supported only on Android', () {
      for (final platform in <TargetPlatform>[
        TargetPlatform.windows,
        TargetPlatform.linux,
        TargetPlatform.macOS,
        TargetPlatform.iOS,
        TargetPlatform.fuchsia,
      ]) {
        debugDefaultTargetPlatformOverride = platform;
        expect(
          MediaSessionBridge.isSupported,
          isFalse,
          reason: '$platform must not use the Android MediaSession',
        );
      }
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      expect(MediaSessionBridge.isSupported, isTrue);
      debugDefaultTargetPlatformOverride = null;
      // flutter_test defaults defaultTargetPlatform to Android on desktop
      // hosts, so the bridge is considered supported after resetting.
    });

    test('update sends metadata and playback state args', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      final calls = <MethodCall>[];
      messenger.setMockMethodCallHandler(_mediaSessionChannel, (call) async {
        calls.add(call);
        return null;
      });
      final bridge = MediaSessionBridge();
      await bridge.update(
        title: 'Матрица',
        artist: 'Warner Bros',
        duration: const Duration(minutes: 136, seconds: 30),
        position: const Duration(minutes: 12, seconds: 5),
        playing: true,
      );
      expect(calls, hasLength(1));
      expect(calls.single.method, 'updateSession');
      final args = Map<String, Object?>.from(calls.single.arguments as Map);
      expect(args, <String, Object?>{
        'title': 'Матрица',
        'artist': 'Warner Bros',
        'durationMs': 8190000,
        'positionMs': 725000,
        'playing': true,
      });

      await bridge.update(title: 'Без длительности');
      expect(calls, hasLength(2));
      final minimal = Map<String, Object?>.from(calls.last.arguments as Map);
      expect(minimal, <String, Object?>{
        'title': 'Без длительности',
        'artist': '',
        'durationMs': null,
        'positionMs': 0,
        'playing': false,
      });
    });

    test('clear deactivates the native session', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      final calls = <MethodCall>[];
      messenger.setMockMethodCallHandler(_mediaSessionChannel, (call) async {
        calls.add(call);
        return null;
      });
      final bridge = MediaSessionBridge();
      await bridge.clear();
      expect(calls, hasLength(1));
      expect(calls.single.method, 'updateSession');
      expect(
        Map<String, Object?>.from(calls.single.arguments as Map),
        <String, Object?>{'active': false},
      );
    });

    test('incoming onMediaAction invokes the registered handler', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      final bridge = MediaSessionBridge();
      final actions = <MediaSessionAction>[];
      final positions = <Duration?>[];
      bridge.setActionHandler((action, position) {
        actions.add(action);
        positions.add(position);
      });
      const codec = StandardMethodCodec();
      Future<void> deliver(MethodCall call) async {
        await messenger.handlePlatformMessage(
          _mediaSessionChannel.name,
          codec.encodeMethodCall(call),
          null,
        );
      }

      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{'action': 'play'}),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{'action': 'pause'}),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{
          'action': 'seek',
          'positionMs': 61000,
        }),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{'action': 'stop'}),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{'action': 'next'}),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{
          'action': 'previous',
        }),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{
          'action': 'skip_next',
        }),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{
          'action': 'skip_previous',
        }),
      );
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{
          'action': 'unknown',
        }),
      );
      await deliver(const MethodCall('onSomethingElse'));
      await Future<void>.delayed(Duration.zero);

      expect(actions, <MediaSessionAction>[
        MediaSessionAction.play,
        MediaSessionAction.pause,
        MediaSessionAction.seek,
        MediaSessionAction.stop,
        MediaSessionAction.next,
        MediaSessionAction.previous,
        MediaSessionAction.next,
        MediaSessionAction.previous,
      ]);
      expect(positions, <Duration?>[
        null,
        null,
        const Duration(seconds: 61),
        null,
        null,
        null,
        null,
        null,
      ]);

      bridge.setActionHandler(null);
      await deliver(
        const MethodCall('onMediaAction', <String, Object?>{'action': 'play'}),
      );
      await Future<void>.delayed(Duration.zero);
      expect(actions, hasLength(8));
    });

    test('non-Android targets are a safe no-op', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      final calls = <MethodCall>[];
      messenger.setMockMethodCallHandler(_mediaSessionChannel, (call) async {
        calls.add(call);
        return null;
      });
      final bridge = MediaSessionBridge()
        ..setActionHandler((action, position) {
          fail('handler must not fire on non-Android');
        });
      await bridge.update(title: 'Матрица', duration: const Duration(hours: 2));
      await bridge.clear();
      await Future<void>.delayed(Duration.zero);
      expect(calls, isEmpty);
    });

    test('missing plugin and platform errors are swallowed', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      final bridge = MediaSessionBridge();
      messenger.setMockMethodCallHandler(_mediaSessionChannel, (call) async {
        throw PlatformException(code: 'ERR', message: 'boom');
      });
      await bridge.update(title: 'Матрица');
      await bridge.clear();

      messenger.setMockMethodCallHandler(_mediaSessionChannel, (call) async {
        throw MissingPluginException('нет плагина');
      });
      await bridge.update(title: 'Матрица');
      await bridge.clear();
    });
  });

  group('MediaKitBackend engine features', () {
    test(
      'applies pending HDR, dual subtitle and audio device on open',
      () async {
        final fake = _FakeMpvPlatformPlayer();
        final backend = _backendWith(fake);
        addTearDown(backend.close);

        await backend.setSecondarySubtitle(3);
        await backend.setAudioDevice(' wasapi/{0.0.0.00000000}.{device} ');
        fake.properties.clear();

        await backend.open('https://example.invalid/movie.mkv');

        expect(fake.openedUri, 'https://example.invalid/movie.mkv');
        expect(fake.openedPlay, isTrue);
        expect(fake.properties['target-colorspace-hint'], 'yes');
        expect(fake.properties['tone-mapping'], 'bt.2390');
        expect(fake.properties['deband'], 'yes');
        expect(fake.properties['secondary-sid'], '3');
        expect(
          fake.properties['audio-device'],
          'wasapi/{0.0.0.00000000}.{device}',
        );
      },
    );

    test('tone mapping defaults to enabled and toggles at runtime', () async {
      final fake = _FakeMpvPlatformPlayer();
      final backend = _backendWith(fake);
      addTearDown(backend.close);

      await backend.open('https://example.invalid/a.mkv');
      expect(fake.properties['target-colorspace-hint'], 'yes');
      expect(fake.properties['tone-mapping'], 'bt.2390');
      expect(fake.properties['deband'], 'yes');

      await backend.setToneMapping(false);
      expect(fake.properties['target-colorspace-hint'], 'no');
      expect(fake.properties['tone-mapping'], 'auto');
      expect(fake.properties['deband'], 'no');

      await backend.setToneMapping(true);
      expect(fake.properties['target-colorspace-hint'], 'yes');
      expect(fake.properties['tone-mapping'], 'bt.2390');
      expect(fake.properties['deband'], 'yes');
    });

    test('secondary subtitle and audio device update at runtime and persist across opens', () async {
      final fake = _FakeMpvPlatformPlayer();
      final backend = _backendWith(fake);
      addTearDown(backend.close);

      await backend.setSecondarySubtitle(5);
      await backend.setAudioDevice('alsa/plughw:1,0');
      expect(fake.properties['secondary-sid'], '5');
      expect(fake.properties['audio-device'], 'alsa/plughw:1,0');

      await backend.setSecondarySubtitle(null);
      expect(fake.properties['secondary-sid'], 'no');

      await backend.setAudioDevice(null);
      expect(fake.properties['audio-device'], 'auto');

      await backend.setSecondarySubtitle(9);
      await backend.setAudioDevice('wasapi/{dev}');
      fake.properties.clear();
      await backend.open('https://example.invalid/episode-2.mkv');
      expect(fake.properties['secondary-sid'], '9');
      expect(fake.properties['audio-device'], 'wasapi/{dev}');
    });

    test(
      'audioDevices parses mpv audio-device-list and degrades safely',
      () async {
        final fake = _FakeMpvPlatformPlayer();
        final backend = _backendWith(fake);
        addTearDown(backend.close);

        fake.audioDeviceList =
            '[{"name":"auto","description":"Автовыбор"},'
            '{"name":"wasapi/{x}","description":"Динамики (Realtek)"}]';
        final devices = await backend.audioDevices();
        expect(devices, hasLength(2));
        expect(devices[0].name, 'auto');
        expect(devices[0].description, 'Автовыбор');
        expect(devices[1].name, 'wasapi/{x}');
        expect(devices[1].description, 'Динамики (Realtek)');

        fake.audioDeviceList = '[]';
        expect(await backend.audioDevices(), isEmpty);

        fake.audioDeviceList = 'not json';
        expect(await backend.audioDevices(), isEmpty);

        fake.throwOnGet = true;
        expect(await backend.audioDevices(), isEmpty);
      },
    );

    test('audioDevices returns empty list after close', () async {
      final fake = _FakeMpvPlatformPlayer()
        ..audioDeviceList = '[{"name":"auto","description":"Автовыбор"}]';
      final backend = _backendWith(fake);
      await backend.close();
      expect(await backend.audioDevices(), isEmpty);
    });

    test('base PlaybackBackend defaults stay safe for legacy fakes', () async {
      final fake = FakeBackend();
      await fake.setToneMapping(true);
      await fake.setSecondarySubtitle(2);
      await fake.setAudioDevice('alsa/default');
      expect(await fake.audioDevices(), isEmpty);
    });
  });
}
