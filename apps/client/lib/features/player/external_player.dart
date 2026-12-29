import 'external_player_stub.dart'
    if (dart.library.io) 'external_player_io.dart'
    as impl;

/// Result of handing a stream over to an external desktop player.
class ExternalPlayerResult {
  const ExternalPlayerResult({
    required this.launched,
    required this.message,
    this.player = '',
  });

  final bool launched;
  final String message;
  final String player;
}

/// Abstraction over launching mpv/VLC on Desktop (Web/Mobile: unsupported).
abstract class ExternalPlayerLauncher {
  bool get supported;

  Future<ExternalPlayerResult> launch({required String url, String title = ''});
}

/// Builds the mpv command line arguments for [url].
List<String> buildMpvArgs(String url, {String title = ''}) {
  final cleanTitle = title.trim().replaceAll(RegExp(r'[\r\n]+'), ' ');
  return <String>[
    '--force-window=immediate',
    '--keep-open=yes',
    if (cleanTitle.isNotEmpty) '--title=$cleanTitle',
    url.trim(),
  ];
}

/// Builds the VLC command line arguments for [url].
List<String> buildVlcArgs(String url, {String title = ''}) {
  final cleanTitle = title.trim().replaceAll(RegExp(r'[\r\n]+'), ' ');
  return <String>[
    '--no-video-title-show',
    '--play-and-pause',
    if (cleanTitle.isNotEmpty) '--meta-title=$cleanTitle',
    url.trim(),
  ];
}

ExternalPlayerLauncher createExternalPlayerLauncher() =>
    impl.createExternalPlayerLauncher();
