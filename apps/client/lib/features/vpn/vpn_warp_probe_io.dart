import 'dart:async';
import 'dart:io';

import 'vpn_warp_probe.dart';

class IoWarpEndpointProber implements WarpEndpointProber {
  @override
  Future<WarpProbeResult> probe(
    String host,
    int port, {
    Duration timeout = const Duration(seconds: 1),
  }) async {
    RawDatagramSocket? socket;
    StreamSubscription<RawSocketEvent>? subscription;
    try {
      socket = await RawDatagramSocket.bind(InternetAddress.anyIPv4, 0);
      final completer = Completer<int>();
      final stopwatch = Stopwatch()..start();
      subscription = socket.listen((event) {
        if (event == RawSocketEvent.read && !completer.isCompleted) {
          final datagram = socket?.receive();
          if (datagram != null) {
            completer.complete(stopwatch.elapsedMilliseconds);
          }
        }
      });
      final payload = buildWarpProbePayload();
      final resolved = InternetAddress.tryParse(host);
      final target =
          resolved ??
          await InternetAddress.lookup(host)
              .then((list) => list.first)
              .timeout(timeout);
      final remaining = timeout - stopwatch.elapsed;
      if (remaining <= Duration.zero) {
        throw TimeoutException('DNS lookup timeout', timeout);
      }
      final sent = socket.send(payload, target, port);
      if (sent <= 0) {
        return WarpProbeResult(
          ok: false,
          rttMs: -1,
          message:
              'Не удалось отправить UDP-запрос на WARP endpoint $host:$port.',
        );
      }
      final rtt = await completer.future.timeout(remaining);
      return WarpProbeResult(
        ok: true,
        rttMs: rtt,
        lossPercent: 0,
        message: 'WARP endpoint $host:$port доступен, задержка $rtt мс.',
      );
    } on TimeoutException {
      return WarpProbeResult(
        ok: false,
        rttMs: -1,
        message:
            'WARP endpoint $host:$port не ответил за ${timeout.inMilliseconds} мс.',
      );
    } catch (_) {
      return WarpProbeResult(
        ok: false,
        rttMs: -1,
        message: 'Не удалось проверить WARP endpoint $host:$port.',
      );
    } finally {
      await subscription?.cancel();
      socket?.close();
    }
  }
}

WarpEndpointProber createWarpEndpointProber() => IoWarpEndpointProber();
