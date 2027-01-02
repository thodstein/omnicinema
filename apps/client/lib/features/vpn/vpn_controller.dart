import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'vpn_analysis.dart';
import 'vpn_hub_probe.dart';
import 'vpn_models.dart';
import 'vpn_platform.dart';

/// Storage for the VPN profile. The profile contains keys/UUIDs, so the default
/// implementation keeps it in the OS secure storage (Android Keystore / DPAPI).
abstract class VpnConfigStore {
  Future<String?> read();
  Future<void> write(String value);
  Future<void> delete();
}

class SecureVpnConfigStore implements VpnConfigStore {
  SecureVpnConfigStore({FlutterSecureStorage? storage})
    : _storage = storage ?? const FlutterSecureStorage();

  static const String _key = 'vpn.singbox_config';
  final FlutterSecureStorage _storage;

  @override
  Future<String?> read() => _storage.read(key: _key);

  @override
  Future<void> write(String value) => _storage.write(key: _key, value: value);

  @override
  Future<void> delete() => _storage.delete(key: _key);
}

/// State holder of the built-in VPN screen.
///
/// Engine: sing-box libbox (AmneziaWG + MASQUE + XHTTP build) ported from the
/// NahemVPN (RoadShield) project and bundled into the APK, so it is updated
/// together with the application through the explicit "Проверить обновления"
/// button. Profiles are sing-box JSON configurations.
class VpnController extends ChangeNotifier {
  VpnController({required this.platform, VpnConfigStore? store, this.hubProbe})
    : store = store ?? SecureVpnConfigStore();

  static const String configKey = 'vpn.singbox_config';

  final VpnPlatform platform;
  final VpnConfigStore store;

  /// Optional Hub connectivity probe (M7.4), wired in `main.dart`.
  final HubConnectivityProbe? hubProbe;

  VpnCapabilities capabilities = const VpnCapabilities.unsupported();
  VpnState state = VpnState.notConfigured;
  VpnConfig? config;
  String? message;
  bool initialized = false;
  bool busy = false;

  /// Kill-switch setting: block traffic after an unexpected tunnel drop until
  /// the user reconnects or explicitly disconnects. Android persists it in
  /// `SharedPreferences` (`vpn_kill_switch`, default `true`); the settings
  /// layer mirrors it via `PlaybackPreferences`.
  bool killSwitchEnabled = true;

  /// True when the current platform can enforce the kill-switch (Android with
  /// the bundled engine). Desktop sidecar and web honestly report unsupported.
  bool killSwitchSupported = false;

  /// Static privacy warnings for the active profile + platform mode.
  List<String> warnings = const [];

  bool hubCheckBusy = false;
  bool? hubCheckOk;
  String? hubCheckMessage;

  StreamSubscription<VpnState>? _platformStateSub;
  bool _disposed = false;

  bool get canCheckHub => hubProbe != null;

  void _ensurePlatformSubscription() {
    if (_disposed || _platformStateSub != null) return;
    final current = platform;
    if (current is! VpnStateSource) return;
    _platformStateSub = (current as VpnStateSource).stateChanges.listen(
      _onPlatformStateChanged,
    );
  }

  void _onPlatformStateChanged(VpnState event) {
    if (_disposed) return;
    unawaited(_applyPlatformStateEvent(event));
  }

  /// Handles asynchronous platform state changes (e.g. desktop sidecar crash):
  /// re-syncs [state]/[message] from the platform and notifies listeners so
  /// `main.dart` clears the runtime HTTP proxy and active players drop it.
  Future<void> _applyPlatformStateEvent(VpnState event) async {
    if (_disposed) return;
    await _syncFromPlatform();
    if (_disposed) return;
    if (event == VpnState.error) {
      final lastError = (await platform.lastError())?.trim() ?? '';
      if (lastError.isNotEmpty) message = lastError;
    } else if (event == VpnState.blocked) {
      final lastError = (await platform.lastError())?.trim() ?? '';
      message = lastError.isEmpty ? vpnKillSwitchBlockedMessage : lastError;
    } else if (event == VpnState.disconnected) {
      message = 'VPN отключён.';
    }
    if (_disposed) return;
    notifyListeners();
  }

  /// Local HTTP proxy URL when the connected platform exposes one (desktop
  /// sing-box sidecar). Android TUN and disconnected states return `null`.
  String? get proxyUrl {
    if (state != VpnState.connected) return null;
    final current = platform;
    if (current is! VpnProxyProvider) return null;
    final url = (current as VpnProxyProvider).proxyUrl?.trim() ?? '';
    return url.isEmpty ? null : url;
  }

  Future<void> init() async {
    capabilities = await platform.capabilities();
    await _loadKillSwitch();
    final raw = await store.read();
    if (raw != null && raw.trim().isNotEmpty) {
      try {
        config = SingBoxConfigParser.parse(raw);
      } on FormatException catch (error) {
        config = null;
        message = 'Сохранённая конфигурация VPN повреждена: ${error.message}';
      }
    }
    await _syncFromPlatform();
    _ensurePlatformSubscription();
    _refreshWarnings();
    initialized = true;
    notifyListeners();
  }

  /// Reloads the kill-switch toggle from the platform (Android native prefs,
  /// desktop unsupported no-op) and notifies listeners.
  Future<void> loadKillSwitch() async {
    await _loadKillSwitch();
    if (_disposed) return;
    notifyListeners();
  }

  VpnKillSwitchPlatform? get _killSwitchPlatform {
    final current = platform;
    return current is VpnKillSwitchPlatform
        ? current as VpnKillSwitchPlatform
        : null;
  }

  Future<void> _loadKillSwitch() async {
    final killSwitch = _killSwitchPlatform;
    if (killSwitch == null) {
      killSwitchSupported = false;
      return;
    }
    try {
      final supported = await killSwitch.killSwitchSupported();
      killSwitchSupported = supported && capabilities.supported;
      killSwitchEnabled = await killSwitch.getKillSwitch();
    } on VpnPlatformException {
      killSwitchSupported = false;
    } catch (_) {
      killSwitchSupported = false;
    }
  }

  /// Updates the kill-switch setting: stored in memory and forwarded to the
  /// platform. Returns `true` when the platform can enforce it (Android);
  /// `false` for unsupported no-op platforms (desktop/web).
  Future<bool> setKillSwitch(bool enabled) async {
    killSwitchEnabled = enabled;
    final killSwitch = _killSwitchPlatform;
    if (killSwitch == null || !capabilities.supported) {
      killSwitchSupported = false;
      if (!_disposed) notifyListeners();
      return false;
    }
    try {
      final applied = await killSwitch.setKillSwitch(enabled);
      killSwitchSupported = applied;
      if (!_disposed) notifyListeners();
      return applied;
    } on VpnPlatformException catch (error) {
      killSwitchSupported = false;
      message = error.message;
      if (!_disposed) notifyListeners();
      return false;
    } catch (error) {
      killSwitchSupported = false;
      message = 'Не удалось изменить настройку kill-switch: $error';
      if (!_disposed) notifyListeners();
      return false;
    }
  }

  void _refreshWarnings() {
    final current = config;
    if (current == null) {
      warnings = const [];
      return;
    }
    warnings = analyzeSingBoxConfig(
      current.rawJson,
      platform: capabilities.platform,
    );
  }

  /// Checks that the configured Hub is reachable from the current network
  /// (after connecting VPN this validates the "VPN → домашний Hub" scenario).
  Future<void> checkHubConnectivity() async {
    final probe = hubProbe;
    if (probe == null || hubCheckBusy) return;
    hubCheckBusy = true;
    hubCheckMessage = null;
    hubCheckOk = null;
    notifyListeners();
    try {
      final result = await probe();
      hubCheckOk = result.ok;
      var text = result.message;
      if (result.isLocalNetwork && state == VpnState.connected) {
        text =
            '$text\nHub в локальной сети: убедитесь, что VPN-профиль разрешает '
            'LAN-трафик (split-tunnel/route_exclude), иначе Hub может быть '
            'недоступен через туннель.';
      }
      hubCheckMessage = text;
    } catch (error) {
      hubCheckOk = false;
      hubCheckMessage = 'Не удалось проверить связность с Hub: $error';
    } finally {
      hubCheckBusy = false;
      notifyListeners();
    }
  }

  void clearHubCheck() {
    hubCheckOk = null;
    hubCheckMessage = null;
    notifyListeners();
  }

  /// Validates and persists a sing-box JSON configuration. Returns false with
  /// [message] set when the text is invalid.
  Future<bool> saveConfigText(String text, {String name = 'sing-box'}) async {
    try {
      final parsed = SingBoxConfigParser.parse(text, name: name);
      await store.write(parsed.rawJson);
      config = parsed;
      _refreshWarnings();
      hubCheckOk = null;
      hubCheckMessage = null;
      if (state == VpnState.blocked) {
        // Keep the active kill-switch state visible: importing a profile does
        // not release the blocking interface until connect/disconnect.
        message = vpnKillSwitchBlockedMessage;
      } else {
        message = null;
        state = capabilities.supported
            ? VpnState.disconnected
            : VpnState.unsupported;
      }
      notifyListeners();
      return true;
    } on FormatException catch (error) {
      message = 'Некорректная конфигурация: ${error.message}';
      notifyListeners();
      return false;
    }
  }

  Future<void> removeConfig() async {
    await store.delete();
    config = null;
    if (state == VpnState.blocked) {
      // Removing the profile must not leave the kill-switch blocking traffic
      // without a way to reconnect: explicitly release the blocking interface.
      try {
        await platform.disconnect();
      } catch (_) {
        // The notification action «Отключить» still releases the block.
      }
    }
    message = null;
    warnings = const [];
    hubCheckOk = null;
    hubCheckMessage = null;
    state = capabilities.supported
        ? VpnState.notConfigured
        : VpnState.unsupported;
    notifyListeners();
  }

  /// Re-reads the native service state (useful while the tunnel is starting).
  Future<void> refreshStatus() async {
    await _syncFromPlatform();
    notifyListeners();
  }

  Future<void> _syncFromPlatform() async {
    if (!capabilities.supported) {
      state = VpnState.unsupported;
      return;
    }
    final platformState = await platform.status();
    if (config == null) {
      if (platformState == VpnState.blocked) {
        // Kill-switch keeps blocking traffic even if the profile was removed.
        state = VpnState.blocked;
        final lastError = (await platform.lastError())?.trim() ?? '';
        message = lastError.isEmpty ? vpnKillSwitchBlockedMessage : lastError;
        return;
      }
      state = VpnState.notConfigured;
      return;
    }
    switch (platformState) {
      case VpnState.unsupported:
        state = VpnState.disconnected;
      case VpnState.error:
        state = VpnState.error;
        message = await platform.lastError() ?? message ?? 'Ошибка VPN-движка';
      case VpnState.blocked:
        state = VpnState.blocked;
        final lastError = (await platform.lastError())?.trim() ?? '';
        message = lastError.isEmpty ? vpnKillSwitchBlockedMessage : lastError;
      case VpnState.connected:
        state = VpnState.connected;
        if (message == vpnKillSwitchBlockedMessage) message = null;
      case VpnState.connecting:
        state = VpnState.connecting;
      case VpnState.disconnected:
      case VpnState.notConfigured:
        state = VpnState.disconnected;
    }
  }

  Future<void> connect() async {
    if (busy) return;
    _ensurePlatformSubscription();
    final current = config;
    if (current == null) {
      state = VpnState.notConfigured;
      message = 'Сначала импортируйте конфигурацию sing-box (JSON).';
      notifyListeners();
      return;
    }
    if (!capabilities.supported) {
      state = VpnState.unsupported;
      message = capabilities.reason.isNotEmpty
          ? capabilities.reason
          : 'Встроенный VPN не поддерживается на этой платформе.';
      notifyListeners();
      return;
    }
    if (!capabilities.engineReady) {
      state = VpnState.error;
      message = capabilities.reason.isNotEmpty
          ? capabilities.reason
          : 'VPN-движок ещё не подключён в этой сборке.';
      notifyListeners();
      return;
    }
    busy = true;
    message = null;
    notifyListeners();
    try {
      final granted = await platform.prepare();
      if (!granted) {
        state = VpnState.disconnected;
        message = 'Подтвердите системный запрос на создание VPN-подключения и нажмите «Подключить» ещё раз.';
        return;
      }
      state = VpnState.connecting;
      notifyListeners();
      final killSwitch = _killSwitchPlatform;
      if (killSwitch != null) {
        // Make sure the native side has the current toggle before the tunnel
        // opens (VpnBridge also forwards it in the connect intent).
        await killSwitch.setKillSwitch(killSwitchEnabled);
      }
      await platform.connect(current);
      // The native service starts libbox asynchronously; poll its state briefly.
      for (var attempt = 0; attempt < 10; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        final platformState = await platform.status();
        if (platformState == VpnState.connected) {
          state = VpnState.connected;
          message = 'VPN подключён.';
          return;
        }
        if (platformState == VpnState.blocked) {
          state = VpnState.blocked;
          final lastError = (await platform.lastError())?.trim() ?? '';
          message = lastError.isEmpty ? vpnKillSwitchBlockedMessage : lastError;
          return;
        }
        if (platformState == VpnState.error) {
          state = VpnState.error;
          message = await platform.lastError() ?? 'Ошибка запуска sing-box';
          return;
        }
      }
      state = VpnState.connecting;
      message =
          'VPN запускается… Нажмите «Обновить статус» через несколько секунд.';
    } on VpnPlatformException catch (error) {
      state = VpnState.error;
      message = error.message;
    } catch (error) {
      state = VpnState.error;
      message = 'Не удалось подключить VPN: $error';
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  Future<void> disconnect() async {
    if (busy) return;
    busy = true;
    notifyListeners();
    try {
      await platform.disconnect();
      state = VpnState.disconnected;
      message = 'VPN отключён.';
    } on VpnPlatformException catch (error) {
      state = VpnState.error;
      message = error.message;
    } catch (error) {
      state = VpnState.error;
      message = 'Не удалось отключить VPN: $error';
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  /// Clears a transient message (e.g. when opening the import dialog).
  void clearMessage() {
    message = null;
    notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    final subscription = _platformStateSub;
    _platformStateSub = null;
    if (subscription != null) unawaited(subscription.cancel());
    super.dispose();
  }
}

/// Human-readable Russian labels for [VpnState].
String vpnStateLabel(VpnState state) {
  switch (state) {
    case VpnState.unsupported:
      return 'Недоступно на этой платформе';
    case VpnState.notConfigured:
      return 'Не настроено';
    case VpnState.disconnected:
      return 'Отключён';
    case VpnState.connecting:
      return 'Подключение…';
    case VpnState.connected:
      return 'Подключён';
    case VpnState.blocked:
      return 'Сеть заблокирована';
    case VpnState.error:
      return 'Ошибка';
  }
}
