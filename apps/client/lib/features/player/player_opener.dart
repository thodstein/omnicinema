import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../data/library_repository.dart';
import '../catalog/catalog_controller.dart';
import '../localization/localization_clip_cache.dart';
import '../localization/localization_controller.dart';
import '../settings/playback_preferences.dart';
import '../vpn/vpn_controller.dart';
import 'media_kit_backend.dart';
import 'mini_player_controller.dart';
import 'player_controller.dart';
import 'player_screen.dart';

/// Factory used by tests to inject a fake [PlayerController].
typedef PlayerControllerFactory = PlayerController Function();

/// Creates [PlayerController] instances (production: media_kit backends),
/// tracks the active ones for VPN proxy updates and opens the full-screen
/// [PlayerScreen] route.
///
/// Shared by Home, Media Detail, Search and Schedule screens so playback
/// launching behaves identically everywhere (and tests can inject
/// [controllerFactory]).
class PlayerOpener {
  PlayerOpener({
    required this.catalog,
    required this.localization,
    this.library,
    this.playbackPreferencesStore,
    this.vpnController,
    this.clipCache,
    this.controllerFactory,
    this.onMessage,
    this.miniPlayer,
  });

  final CatalogController? catalog;
  final LocalizationController? localization;
  final LibraryRepository? library;
  final PlaybackPreferencesStore? playbackPreferencesStore;
  final VpnController? vpnController;
  final LocalizationClipCache? clipCache;
  final PlayerControllerFactory? controllerFactory;

  /// Optional callback for user-facing errors (snackbars).
  final void Function(String message)? onMessage;

  /// When provided, the player screen can be minimized into the mini-player
  /// instead of disposing the controller.
  final MiniPlayerController? miniPlayer;

  /// Controllers created by this opener that have not been disposed yet.
  final Set<PlayerController> activePlayers = <PlayerController>{};

  LocalizationClipCache? _defaultClipCache;

  /// Pushes the current VPN proxy URL to every live controller.
  void applyVpnProxy(String? proxyUrl) {
    for (final player in List<PlayerController>.of(activePlayers)) {
      unawaited(player.setHttpProxy(proxyUrl));
    }
  }

  /// Creates a new controller configured with the current Hub settings,
  /// library and VPN proxy. Returns null (after reporting via [onMessage])
  /// when Hub or localization dependencies are missing.
  Future<PlayerController?> createController() async {
    final cat = catalog;
    final loc = localization;
    if (cat == null || loc == null) {
      onMessage?.call('Плеер недоступен: не настроены Hub или RU-локализация');
      return null;
    }
    final cache =
        clipCache ??
        (_defaultClipCache ??= createDefaultLocalizationClipCache(
          library: library,
        ));
    final controller =
        controllerFactory?.call() ??
        PlayerController(
          api: cat.api,
          localizationApi: loc.api,
          hub: loc,
          library: library,
          clipCache: cache,
          playbackPreferences:
              playbackPreferencesStore ?? MemoryPlaybackPreferencesStore(),
          backendFactory: () => MediaKitBackend(video: true),
          voiceBackendFactory: () => MediaKitBackend(video: false),
        );
    unawaited(controller.setHttpProxy(vpnController?.proxyUrl));
    activePlayers.add(controller);
    return controller;
  }

  /// Stops and disposes any session left in the mini-player so a new full-screen
  /// playback never overlaps with old audio.
  void _closeMiniPlayer() {
    final mini = miniPlayer;
    if (mini != null && mini.isActive) {
      mini.close();
    }
  }

  /// Opens [request] in the full-screen player. The screen owns the controller
  /// lifecycle (disk/history persistence happens on dispose).
  Future<void> open(BuildContext context, PlaybackRequest request) async {
    final navigator = Navigator.of(context);
    _closeMiniPlayer();
    final controller = await createController();
    if (controller == null) return;
    unawaited(
      controller.open(request).catchError((Object _) {
        onMessage?.call('Не удалось открыть поток');
      }),
    );
    try {
      await navigator.push(
        MaterialPageRoute<void>(
          builder: (_) =>
              PlayerScreen(controller: controller, miniPlayer: miniPlayer),
        ),
      );
    } finally {
      // Keep tracking the controller while it lives in the mini-player so VPN
      // proxy updates still reach it; it is disposed when the mini closes.
      if (!identical(miniPlayer?.controller, controller)) {
        activePlayers.remove(controller);
      }
    }
  }

  /// Plays a downloaded local file.
  Future<void> openLocalFile(
    BuildContext context, {
    required MediaCard card,
    required String filePath,
    required String profileType,
    bool saveHistory = false,
  }) async {
    final navigator = Navigator.of(context);
    _closeMiniPlayer();
    final controller = await createController();
    if (controller == null) return;
    unawaited(
      controller
          .open(
            PlaybackRequest(
              card: card,
              sources: const [],
              localFilePath: filePath,
              profileType: profileType,
              saveHistory: saveHistory,
              autoLocalize: false,
            ),
          )
          .catchError((Object _) {
            onMessage?.call('Не удалось открыть файл');
          }),
    );
    try {
      await navigator.push(
        MaterialPageRoute<void>(
          builder: (_) =>
              PlayerScreen(controller: controller, miniPlayer: miniPlayer),
        ),
      );
    } finally {
      if (!identical(miniPlayer?.controller, controller)) {
        activePlayers.remove(controller);
      }
    }
  }
}
