import 'embedded_hub_stub.dart'
    if (dart.library.io) 'embedded_hub_io.dart'
    as impl;

/// Connection info of the full Go Hub started inside the app.
class EmbeddedHubInfo {
  const EmbeddedHubInfo({required this.baseUrl, required this.token});

  final String baseUrl;
  final String token;
}

/// Launcher contract for the embedded Go Hub (full desktop Hub binary on
/// Windows/Linux/macOS, full cross-compiled Hub process on Android).
abstract class EmbeddedHubLauncher {
  Future<EmbeddedHubInfo?> start();

  Future<void> stop();

  /// Human-readable reason of the last failed start (Russian UI).
  String? get lastError;
}

EmbeddedHubLauncher createEmbeddedHubLauncher() =>
    impl.createEmbeddedHubLauncher();

/// Loopback URLs belong to the embedded/previous local Hub and are safe to
/// replace with a freshly started embedded instance.
bool isLoopbackHubUrl(String raw) {
  final uri = Uri.tryParse(raw.trim());
  if (uri == null || uri.host.isEmpty) return false;
  final host = uri.host.toLowerCase();
  return host == '127.0.0.1' || host == 'localhost' || host == '::1';
}

/// Whether the app should start its own Hub instead of using a saved external
/// server: first run (no token) or a stale loopback address from a previous
/// embedded launch.
bool shouldAutoStartEmbeddedHub({
  required bool hasConnection,
  required String baseUrl,
}) {
  return !hasConnection || isLoopbackHubUrl(baseUrl);
}

const String _embeddedTmdbApiKey = String.fromEnvironment('OMNI_TMDB_API_KEY');
const String _embeddedKodikToken = String.fromEnvironment('OMNI_KODIK_TOKEN');
const String _embeddedCollapsToken = String.fromEnvironment(
  'OMNI_COLLAPS_TOKEN',
);
const String _embeddedAllohaToken = String.fromEnvironment('OMNI_ALLOHA_TOKEN');
const String _embeddedAllohaTokenFallbacks = String.fromEnvironment(
  'OMNI_ALLOHA_TOKEN_FALLBACKS',
);
const String _embeddedAllohaPublicIp = String.fromEnvironment(
  'OMNI_ALLOHA_PUBLIC_IP',
);
const String _embeddedVaultToken = String.fromEnvironment('OMNI_VAULT_TOKEN');
const String _embeddedKpApiKey = String.fromEnvironment('OMNI_KP_API_KEY');
const String _embeddedTraktClientId = String.fromEnvironment(
  'OMNI_TRAKT_CLIENT_ID',
);
const String _embeddedAllohaSecretToken = String.fromEnvironment(
  'OMNI_ALLOHA_SECRET_TOKEN',
);
const String _embeddedRezkaCookie = String.fromEnvironment('OMNI_REZKA_COOKIE');
const String _embeddedRezkaLogin = String.fromEnvironment('OMNI_REZKA_LOGIN');
const String _embeddedRezkaPassword = String.fromEnvironment(
  'OMNI_REZKA_PASSWORD',
);
const String _embeddedHdvbToken = String.fromEnvironment('OMNI_HDVB_TOKEN');
const String _embeddedOmdBKey = String.fromEnvironment('OMNI_OMDB_API_KEY');
const String _embeddedOmdBFallbacks = String.fromEnvironment(
  'OMNI_OMDB_API_KEY_FALLBACKS',
);
const String _embeddedPoiskKinoKey = String.fromEnvironment(
  'OMNI_POISKKINO_API_KEY',
);
const String _embeddedPoiskKinoFallbacks = String.fromEnvironment(
  'OMNI_POISKKINO_API_KEY_FALLBACKS',
);
const String _embeddedFilmixUser = String.fromEnvironment('OMNI_FILMIX_USER');
const String _embeddedFilmixPass = String.fromEnvironment('OMNI_FILMIX_PASS');
const String _embeddedTraktAccessToken = String.fromEnvironment(
  'OMNI_TRAKT_ACCESS_TOKEN',
);
const String _embeddedShikimoriToken = String.fromEnvironment(
  'OMNI_SHIKIMORI_TOKEN',
);
const String _embeddedShikimoriRefreshToken = String.fromEnvironment(
  'OMNI_SHIKIMORI_REFRESH_TOKEN',
);
const String _embeddedShikimoriClientId = String.fromEnvironment(
  'OMNI_SHIKIMORI_CLIENT_ID',
);
const String _embeddedShikimoriClientSecret = String.fromEnvironment(
  'OMNI_SHIKIMORI_CLIENT_SECRET',
);
const String _embeddedParserProxy = String.fromEnvironment(
  'OMNI_EMBEDDED_PARSER_PROXY_URL',
);

/// Environment passed to the embedded Hub process: provider credentials are
/// injected at build time from CI secrets (`--dart-define`), never committed.
/// Empty values are omitted so the Hub falls back to its key-free sources.
Map<String, String> embeddedProviderEnvironment() {
  final env = <String, String>{};
  void add(String key, String value) {
    final trimmed = value.trim();
    if (trimmed.isNotEmpty) env[key] = trimmed;
  }

  add('TMDB_API_KEY', _embeddedTmdbApiKey);
  add('KODIK_TOKEN', _embeddedKodikToken);
  add('COLLAPS_TOKEN', _embeddedCollapsToken);
  add('ALLOHA_TOKEN', _embeddedAllohaToken);
  add('ALLOHA_TOKEN_FALLBACKS', _embeddedAllohaTokenFallbacks);
  add('ALLOHA_SECRET_TOKEN', _embeddedAllohaSecretToken);
  add('ALLOHA_PUBLIC_IP', _embeddedAllohaPublicIp);
  add('KP_API_KEY', _embeddedKpApiKey);
  add('TRAKT_CLIENT_ID', _embeddedTraktClientId);
  add('TRAKT_ACCESS_TOKEN', _embeddedTraktAccessToken);
  add('SHIKIMORI_TOKEN', _embeddedShikimoriToken);
  add('SHIKIMORI_REFRESH_TOKEN', _embeddedShikimoriRefreshToken);
  add('SHIKIMORI_CLIENT_ID', _embeddedShikimoriClientId);
  add('SHIKIMORI_CLIENT_SECRET', _embeddedShikimoriClientSecret);
  add('REZKA_COOKIE', _embeddedRezkaCookie);
  add('REZKA_LOGIN', _embeddedRezkaLogin);
  add('REZKA_PASSWORD', _embeddedRezkaPassword);
  add('HDVB_TOKEN', _embeddedHdvbToken);
  add('OMDB_API_KEY', _embeddedOmdBKey);
  add('OMDB_API_KEY_FALLBACKS', _embeddedOmdBFallbacks);
  add('POISKKINO_API_KEY', _embeddedPoiskKinoKey);
  add('POISKKINO_API_KEY_FALLBACKS', _embeddedPoiskKinoFallbacks);
  add('FILMIX_USER', _embeddedFilmixUser);
  add('FILMIX_PASS', _embeddedFilmixPass);
  add('VAULT_TOKEN', _embeddedVaultToken);
  add('PARSER_PROXY_URL', _embeddedParserProxy);
  return env;
}
