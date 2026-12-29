import 'dart:io';

import 'external_player.dart';

class _IoExternalPlayerLauncher implements ExternalPlayerLauncher {
  const _IoExternalPlayerLauncher();

  @override
  bool get supported =>
      Platform.isWindows || Platform.isLinux || Platform.isMacOS;

  @override
  Future<ExternalPlayerResult> launch({
    required String url,
    String title = '',
  }) async {
    final target = url.trim();
    if (!supported) {
      return const ExternalPlayerResult(
        launched: false,
        message: 'Внешний плеер доступен только на компьютере (mpv/VLC)',
      );
    }
    if (!(target.startsWith('http://') ||
        target.startsWith('https://') ||
        target.startsWith('udp://') ||
        target.startsWith('rtp://') ||
        target.startsWith('rtsp://'))) {
      return const ExternalPlayerResult(
        launched: false,
        message: 'Поток ещё не готов для внешнего плеера',
      );
    }
    final attempts = <(String, List<String>)>[
      ('mpv', buildMpvArgs(target, title: title)),
      ('vlc', buildVlcArgs(target, title: title)),
    ];
    final errors = <String>[];
    for (final (executable, args) in attempts) {
      try {
        await Process.start(executable, args, mode: ProcessStartMode.detached);
        return ExternalPlayerResult(
          launched: true,
          player: executable,
          message: 'Открыто во внешнем плеере $executable',
        );
      } on ProcessException catch (e) {
        errors.add('$executable: ${e.message}');
      } catch (e) {
        errors.add('$executable: $e');
      }
    }
    return ExternalPlayerResult(
      launched: false,
      message:
          'Не найден mpv или VLC. Установите mpv/VLC или добавьте его в PATH '
          '(${errors.join('; ')})',
    );
  }
}

ExternalPlayerLauncher createExternalPlayerLauncher() =>
    const _IoExternalPlayerLauncher();
