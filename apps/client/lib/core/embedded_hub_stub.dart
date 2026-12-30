import 'embedded_hub.dart';

class _UnsupportedEmbeddedHub implements EmbeddedHubLauncher {
  _UnsupportedEmbeddedHub(this._reason);

  final String _reason;

  @override
  String? get lastError => _reason;

  @override
  Future<EmbeddedHubInfo?> start() async => null;

  @override
  Future<void> stop() async {}
}

EmbeddedHubLauncher createEmbeddedHubLauncher() => _UnsupportedEmbeddedHub(
  'Встроенный Hub недоступен в этой сборке — укажите внешний Go Hub в настройках.',
);
