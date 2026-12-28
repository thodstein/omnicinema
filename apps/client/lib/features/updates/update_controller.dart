import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'update_manifest.dart';
import 'update_service.dart';

/// Persists the selected update channel (beta/stable).
abstract class UpdateChannelStore {
  Future<UpdateChannel> read();
  Future<void> write(UpdateChannel channel);
}

class SharedPreferencesUpdateChannelStore implements UpdateChannelStore {
  SharedPreferencesUpdateChannelStore({required this.preferences});

  static const String key = 'updates.channel';
  final SharedPreferences preferences;

  @override
  Future<UpdateChannel> read() async =>
      UpdateChannel.fromApi(preferences.getString(key));

  @override
  Future<void> write(UpdateChannel channel) async {
    await preferences.setString(key, channel.apiValue);
  }
}

class MemoryUpdateChannelStore implements UpdateChannelStore {
  UpdateChannel value = UpdateChannel.beta;

  @override
  Future<UpdateChannel> read() async => value;

  @override
  Future<void> write(UpdateChannel channel) async {
    value = channel;
  }
}

/// Phases of the explicit-button update flow.
enum UpdatePhase {
  idle,
  checking,
  upToDate,
  available,
  downloading,
  done,
  error,
}

/// UI state holder for the "Проверить обновления" button.
class UpdateController extends ChangeNotifier {
  UpdateController({required this.service, this.channelStore});

  final UpdateService service;
  final UpdateChannelStore? channelStore;

  UpdateChannel channel = UpdateChannel.beta;
  UpdatePhase phase = UpdatePhase.idle;
  UpdateManifest? manifest;
  String? manifestSource;
  String? message;
  double? progress;
  DownloadOutcome? outcome;

  bool get busy =>
      phase == UpdatePhase.checking || phase == UpdatePhase.downloading;

  Future<void> init() async {
    final store = channelStore;
    if (store != null) {
      try {
        channel = await store.read();
      } catch (_) {
        channel = UpdateChannel.beta;
      }
    }
    notifyListeners();
  }

  Future<void> setChannel(UpdateChannel value) async {
    if (value == channel || busy) return;
    channel = value;
    final store = channelStore;
    if (store != null) {
      try {
        await store.write(value);
      } catch (_) {}
    }
    reset();
  }

  Future<void> checkForUpdates() async {
    if (busy) return;
    phase = UpdatePhase.checking;
    message = null;
    outcome = null;
    progress = null;
    notifyListeners();
    try {
      final result = await service.checkForUpdates(channel: channel);
      if (!result.ok) {
        phase = UpdatePhase.error;
        message = result.error ?? 'Не удалось проверить обновления.';
      } else {
        manifest = result.manifest;
        manifestSource = result.sourceUrl;
        if (result.updateAvailable) {
          phase = UpdatePhase.available;
        } else {
          phase = UpdatePhase.upToDate;
          message = 'Установлена последняя версия.';
        }
      }
    } catch (error) {
      phase = UpdatePhase.error;
      message = 'Ошибка проверки обновлений: $error';
    }
    notifyListeners();
  }

  Future<void> downloadAndInstall() async {
    final current = manifest;
    if (current == null || busy) return;
    phase = UpdatePhase.downloading;
    message = null;
    progress = 0;
    notifyListeners();
    try {
      outcome = await service.downloadAndInstall(
        current,
        onProgress: (received, total) {
          if (total != null && total > 0) {
            progress = (received / total).clamp(0.0, 1.0);
            notifyListeners();
          }
        },
      );
      phase = UpdatePhase.done;
      message = outcome!.install.message;
    } catch (error) {
      phase = UpdatePhase.error;
      message = error is UpdateException
          ? error.message
          : 'Ошибка загрузки обновления: $error';
    }
    notifyListeners();
  }

  void reset() {
    phase = UpdatePhase.idle;
    manifest = null;
    manifestSource = null;
    message = null;
    progress = null;
    outcome = null;
    notifyListeners();
  }
}
