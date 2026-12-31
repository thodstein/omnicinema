import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/features/player/media_proxy_policy.dart';

void main() {
  group('isLoopbackOrLocalMediaUrl', () {
    test('detects loopback, private, link-local and local hosts', () {
      const local = <String>[
        'http://127.0.0.1:8090/stream?link=abc&index=0&play',
        'http://127.10.20.30/',
        'http://localhost:8080/api/v1/health',
        'http://[::1]:8080/',
        'http://10.0.0.5/video.m3u8',
        'http://172.16.0.1/',
        'http://172.31.255.254/',
        'http://192.168.1.10:8090/stream',
        'http://169.254.10.20/',
        'http://[fc00::1]/',
        'http://[fd12:3456:789a::1]/',
        'http://torrserver:8090/stream',
        'http://hub/',
        'http://my-pc.local/',
        'http://hub.lan/',
        'http://nas.internal/',
        'http://app.localhost/',
        'http://printer.home.arpa/',
        'https://[::ffff:192.168.1.5]/',
        'HTTPS://LOCALHOST:8080/video',
        'http://localhost./',
      ];
      for (final url in local) {
        expect(isLoopbackOrLocalMediaUrl(url), isTrue, reason: url);
      }
    });

    test('keeps public media hosts external', () {
      const external = <String>[
        'https://rr1---sn-4g5e6nsl.googlevideo.com/videoplayback?expire=1',
        'https://cdnnvk.vkuser.net/video.m3u8',
        'https://okcdn.ru/video.m3u8',
        'https://cdn.example.com/stream.m3u8',
        'http://example.com/',
        'https://8.8.8.8/video',
        'https://[2606:4700:4700::1111]/',
        'http://172.32.0.1/',
        'http://192.169.1.1/',
        'http://10.1.2.3.example.com/',
      ];
      for (final url in external) {
        expect(isLoopbackOrLocalMediaUrl(url), isFalse, reason: url);
      }
    });

    test('returns false for invalid and relative URLs', () {
      const invalid = <String>[
        '',
        '   ',
        '/stream?link=1',
        'stream.m3u8',
        'not a url',
        'magnet:?xt=urn:btih:abcdef',
        'file:///C:/video.mp4',
      ];
      for (final url in invalid) {
        expect(isLoopbackOrLocalMediaUrl(url), isFalse, reason: url);
      }
    });
  });

  group('effectiveMpvHttpProxy', () {
    const proxy = 'http://127.0.0.1:20808';

    test('uses proxy for public http(s) and empty for local/LAN', () {
      expect(
        effectiveMpvHttpProxy(
          url: 'https://rr1---sn-4g5e6nsl.googlevideo.com/videoplayback',
          proxy: proxy,
        ),
        proxy,
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'https://cdnnvk.vkuser.net/video.m3u8',
          proxy: proxy,
        ),
        proxy,
      );
      expect(
        effectiveMpvHttpProxy(url: 'https://okcdn.ru/video.m3u8', proxy: proxy),
        proxy,
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'http://cdn.example.com/video.mp4',
          proxy: proxy,
        ),
        proxy,
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'http://127.0.0.1:8090/stream?link=abc',
          proxy: proxy,
        ),
        '',
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'http://localhost:8080/api/v1/health',
          proxy: proxy,
        ),
        '',
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'http://192.168.1.10:8090/stream',
          proxy: proxy,
        ),
        '',
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'http://torrserver:8090/stream',
          proxy: proxy,
        ),
        '',
      );
    });

    test('stays direct without proxy or for invalid/non-http URLs', () {
      expect(
        effectiveMpvHttpProxy(
          url: 'https://youtube.com/watch?v=1',
          proxy: null,
        ),
        '',
      );
      expect(
        effectiveMpvHttpProxy(url: 'https://youtube.com/watch?v=1', proxy: ' '),
        '',
      );
      expect(effectiveMpvHttpProxy(url: '', proxy: proxy), '');
      expect(effectiveMpvHttpProxy(url: '/stream?link=1', proxy: proxy), '');
      expect(effectiveMpvHttpProxy(url: 'not a url', proxy: proxy), '');
      expect(
        effectiveMpvHttpProxy(url: 'file:///C:/video.mp4', proxy: proxy),
        '',
      );
      expect(
        effectiveMpvHttpProxy(url: 'rtp://239.1.1.1:1234', proxy: proxy),
        '',
      );
      expect(
        effectiveMpvHttpProxy(
          url: 'https://youtube.com/watch?v=1',
          proxy: ' $proxy ',
        ),
        proxy,
      );
    });
  });

  group('MpvHttpProxyTracker', () {
    const proxyA = 'http://127.0.0.1:20808';
    const proxyB = 'http://127.0.0.1:30808';
    const external = 'https://rr1---sn-4g5e6nsl.googlevideo.com/videoplayback';
    const local = 'http://127.0.0.1:8090/stream?link=abc';

    test('deduplicates mpv updates and resets proxy for local streams', () {
      final tracker = MpvHttpProxyTracker();
      expect(tracker.applied, isNull);
      // Local stream first: proxy stays direct.
      expect(tracker.update(url: local, proxy: proxyA), '');
      expect(tracker.applied, '');
      // Same local stream and VPN port change do not touch mpv.
      expect(tracker.update(url: local, proxy: proxyA), isNull);
      expect(tracker.update(url: local, proxy: proxyB), isNull);

      // External stream: proxy applied, repeats are skipped.
      expect(tracker.update(url: external, proxy: proxyB), proxyB);
      expect(tracker.applied, proxyB);
      expect(tracker.update(url: external, proxy: proxyB), isNull);
      // VPN proxy changes while external stream is playing.
      expect(tracker.update(url: external, proxy: proxyA), proxyA);

      // VPN disconnect clears the proxy for the external stream.
      expect(tracker.update(url: external, proxy: null), '');
      // Reconnect pushes the proxy again.
      expect(tracker.update(url: external, proxy: proxyA), proxyA);
      // Switching to a local TorrServer stream resets to direct before open.
      expect(tracker.update(url: local, proxy: proxyA), '');
      expect(tracker.applied, '');
      // Opening external again with VPN off keeps direct, no mpv call.
      expect(tracker.update(url: external, proxy: null), isNull);
    });

    test('first external open applies proxy without prior local call', () {
      const proxy = 'http://127.0.0.1:20808';
      final tracker = MpvHttpProxyTracker();
      // Proxy set before any URL (controller creation) applies direct once.
      expect(tracker.update(url: null, proxy: proxy), '');
      expect(
        tracker.update(
          url: 'https://rr1---sn-4g5e6nsl.googlevideo.com/videoplayback',
          proxy: proxy,
        ),
        proxy,
      );
    });

    test('invalid/relative URLs and scheme changes stay direct', () {
      const proxy = 'http://127.0.0.1:20808';
      final tracker = MpvHttpProxyTracker();
      expect(tracker.update(url: '/relative', proxy: proxy), '');
      expect(
        tracker.update(url: 'magnet:?xt=urn:btih:abc', proxy: proxy),
        isNull,
      );
      expect(tracker.update(url: external, proxy: proxy), proxy);
      expect(tracker.update(url: 'file:///C:/video.mp4', proxy: proxy), '');
      expect(tracker.update(url: local, proxy: proxy), isNull);
    });
  });
}
