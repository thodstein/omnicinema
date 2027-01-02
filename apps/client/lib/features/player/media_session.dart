import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// Transport action delivered by the Android `MediaSession` (notification,
/// lock screen, Bluetooth headset or TV remote).
enum MediaSessionAction { play, pause, seek, stop, next, previous }

/// Bridge to the Android `MediaSession` (metadata, playback state and remote
/// transport controls) on channel `com.thodstein.omnicinema/media_session`.
///
/// On web and non-Android targets every method is a safe no-op, so callers do
/// not have to branch on the platform.
class MediaSessionBridge {
  static const MethodChannel _channel = MethodChannel(
    'com.thodstein.omnicinema/media_session',
  );

  void Function(MediaSessionAction action, Duration? position)? _handler;

  /// Whether the native media session bridge is active on this target.
  static bool get isSupported =>
      !kIsWeb && defaultTargetPlatform == TargetPlatform.android;

  /// Publishes the current media metadata and playback state to the system
  /// media session (notification/lock screen/TV remote). Best-effort: missing
  /// plugins and platform errors are ignored.
  Future<void> update({
    required String title,
    String artist = '',
    Duration? duration,
    Duration position = Duration.zero,
    bool playing = false,
  }) async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<void>('updateSession', <String, Object?>{
        'title': title,
        'artist': artist,
        'durationMs': duration?.inMilliseconds,
        'positionMs': position.inMilliseconds,
        'playing': playing,
      });
    } on MissingPluginException {
      // Native media session is not available in this build/host.
    } on PlatformException {
      // Media session updates must never interrupt playback.
    } catch (_) {
      // No Flutter binding (pure controller unit tests): best-effort no-op.
    }
  }

  /// Deactivates the system media session and clears metadata/controls.
  Future<void> clear() async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<void>('updateSession', <String, Object?>{
        'active': false,
      });
    } on MissingPluginException {
      // Native media session is not available in this build/host.
    } on PlatformException {
      // Clearing the media session is best-effort.
    } catch (_) {
      // No Flutter binding (pure controller unit tests): best-effort no-op.
    }
  }

  /// Registers (or clears, when `null`) the handler for transport actions
  /// coming from the platform media session.
  void setActionHandler(
    void Function(MediaSessionAction action, Duration? position)? handler,
  ) {
    _handler = handler;
    if (!isSupported) return;
    try {
      _channel.setMethodCallHandler(handler == null ? null : _handleNativeCall);
    } catch (_) {
      // No Flutter binding (pure controller unit tests): the system media
      // session is best-effort and must never break controller lifecycle.
    }
  }

  Future<Object?> _handleNativeCall(MethodCall call) async {
    if (call.method != 'onMediaAction') return null;
    final args = call.arguments;
    String? rawAction;
    Object? rawPosition;
    if (args is Map) {
      rawAction = args['action']?.toString();
      rawPosition = args['positionMs'];
    } else if (args is String) {
      rawAction = args;
    }
    final action = _parseAction(rawAction);
    if (action == null) return null;
    Duration? position;
    if (rawPosition is num) {
      position = Duration(milliseconds: rawPosition.round());
    }
    _handler?.call(action, position);
    return null;
  }

  static MediaSessionAction? _parseAction(String? raw) {
    switch (raw?.trim().toLowerCase()) {
      case 'play':
        return MediaSessionAction.play;
      case 'pause':
        return MediaSessionAction.pause;
      case 'seek':
        return MediaSessionAction.seek;
      case 'stop':
        return MediaSessionAction.stop;
      case 'next':
      case 'skip_next':
        return MediaSessionAction.next;
      case 'previous':
      case 'skip_previous':
        return MediaSessionAction.previous;
      default:
        return null;
    }
  }
}
