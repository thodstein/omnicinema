import 'dart:math';
import 'dart:typed_data';

import 'vpn_warp_probe_io.dart'
    if (dart.library.js_interop) 'vpn_warp_probe_web.dart'
    as impl;

/// Outcome of a single WARP UDP endpoint probe.
class WarpProbeResult {
  const WarpProbeResult({
    required this.ok,
    required this.rttMs,
    required this.message,
    this.lossPercent = 100,
  });

  final bool ok;
  final int rttMs;
  final String message;
  final int lossPercent;
}

/// Simplified WARP UDP endpoint probe (148-byte WireGuard initiation-like
/// datagram `01 00 00 00` + random tail).
abstract class WarpEndpointProber {
  Future<WarpProbeResult> probe(
    String host,
    int port, {
    Duration timeout = const Duration(seconds: 1),
  });
}

/// Creates the platform prober (real UDP socket on IO, unsupported on web).
WarpEndpointProber createWarpEndpointProber() =>
    impl.createWarpEndpointProber();

/// Builds a 148-byte probe payload with the fixed `01 00 00 00` prefix.
Uint8List buildWarpProbePayload({Random? random}) {
  final rng = random ?? Random.secure();
  final payload = Uint8List(148);
  for (var index = 0; index < payload.length; index++) {
    payload[index] = rng.nextInt(256);
  }
  payload[0] = 0x01;
  payload[1] = 0x00;
  payload[2] = 0x00;
  payload[3] = 0x00;
  return payload;
}
