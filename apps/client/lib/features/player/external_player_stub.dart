import 'external_player.dart';

class _UnsupportedExternalPlayer implements ExternalPlayerLauncher {
  const _UnsupportedExternalPlayer();

  @override
  bool get supported => false;

  @override
  Future<ExternalPlayerResult> launch({
    required String url,
    String title = '',
  }) async {
    return const ExternalPlayerResult(
      launched: false,
      message: 'Внешний плеер доступен только на компьютере (mpv/VLC)',
    );
  }
}

ExternalPlayerLauncher createExternalPlayerLauncher() =>
    const _UnsupportedExternalPlayer();
