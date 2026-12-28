import 'vpn_warp_probe.dart';

class WebWarpEndpointProber implements WarpEndpointProber {
  @override
  Future<WarpProbeResult> probe(
    String host,
    int port, {
    Duration timeout = const Duration(seconds: 1),
  }) async {
    return const WarpProbeResult(
      ok: false,
      rttMs: -1,
      message: 'Проверка WARP endpoint недоступна на web.',
    );
  }
}

WarpEndpointProber createWarpEndpointProber() => WebWarpEndpointProber();
