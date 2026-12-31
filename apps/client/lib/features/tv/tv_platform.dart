import 'dart:async';

import 'package:flutter/services.dart';

import 'tv_models.dart';

export 'tv_platform_factory.dart' show createDefaultTvPlatform;

/// Platform boundary of the Android TV integration (home-screen launcher
/// channels, voice/global search and `omnicinema://` deep links).
///
/// Android implements it natively in `TvBridge` / `TvChannelsPublisher` on
/// channel `com.thodstein.omnicinema/tv`. Every other target uses
/// [UnsupportedTvPlatform] and reports unsupported.
abstract class TvPlatform {
  /// Whether the device is an Android TV / Leanback device able to publish
  /// launcher channels.
  Future<bool> isSupported();

  /// Replaces this app's launcher channels with [channels] and returns the
  /// number of channels actually created (`0` when unsupported or rejected).
  Future<int> publishChannels(List<TvChannelEntry> channels);

  /// Removes every launcher channel published by this app.
  Future<void> clearChannels();

  /// Returns the pending voice/global search query once and clears it.
  Future<String?> takePendingSearchQuery();

  /// Returns the pending `omnicinema://` deep link once and clears it.
  Future<String?> takePendingDeepLink();

  /// Registers handlers invoked when the native side forwards a search query
  /// (`android.intent.action.SEARCH`, `MEDIA_PLAY_FROM_SEARCH`,
  /// `VIDEO_PLAY_FROM_SEARCH`) or a deep link while the app is running.
  void setHandlers({
    required Future<void> Function(String query) onSearchQuery,
    required Future<void> Function(String deepLink) onDeepLink,
  });
}

/// No-op platform used on Web and non-Android targets.
class UnsupportedTvPlatform implements TvPlatform {
  const UnsupportedTvPlatform();

  @override
  Future<bool> isSupported() async => false;

  @override
  Future<int> publishChannels(List<TvChannelEntry> channels) async => 0;

  @override
  Future<void> clearChannels() async {}

  @override
  Future<String?> takePendingSearchQuery() async => null;

  @override
  Future<String?> takePendingDeepLink() async => null;

  @override
  void setHandlers({
    required Future<void> Function(String query) onSearchQuery,
    required Future<void> Function(String deepLink) onDeepLink,
  }) {}
}

/// MethodChannel-backed implementation of [TvPlatform].
///
/// The Dart handler is only registered once [setHandlers] is called, so the
/// native bridge keeps search queries and deep links pending (and available via
/// [takePendingSearchQuery] / [takePendingDeepLink]) until Flutter is ready.
class MethodChannelTvPlatform implements TvPlatform {
  MethodChannelTvPlatform({MethodChannel? channel})
    : _channel = channel ?? const MethodChannel(channelName);

  /// Name of the native channel (`TvBridge.CHANNEL` on Android).
  static const String channelName = 'com.thodstein.omnicinema/tv';

  final MethodChannel _channel;
  Future<void> Function(String query)? _onSearchQuery;
  Future<void> Function(String deepLink)? _onDeepLink;

  @override
  void setHandlers({
    required Future<void> Function(String query) onSearchQuery,
    required Future<void> Function(String deepLink) onDeepLink,
  }) {
    _onSearchQuery = onSearchQuery;
    _onDeepLink = onDeepLink;
    _channel.setMethodCallHandler(_handleNativeCall);
  }

  Future<Object?> _handleNativeCall(MethodCall call) async {
    if (call.method == 'onSearchQuery') {
      final query = _extractString(call.arguments, 'query');
      final handler = _onSearchQuery;
      if (query != null && handler != null) await handler(query);
    } else if (call.method == 'onDeepLink') {
      final deepLink = _extractString(call.arguments, 'deepLink');
      final handler = _onDeepLink;
      if (deepLink != null && handler != null) await handler(deepLink);
    }
    return null;
  }

  static String? _extractString(Object? arguments, String key) {
    String? value;
    if (arguments is String) {
      value = arguments;
    } else if (arguments is Map) {
      final raw = arguments[key];
      if (raw is String) value = raw;
    }
    final trimmed = value?.trim();
    return (trimmed == null || trimmed.isEmpty) ? null : trimmed;
  }

  @override
  Future<bool> isSupported() async {
    try {
      return await _channel.invokeMethod<bool>('isTvSupported') ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<int> publishChannels(List<TvChannelEntry> channels) async {
    final payload = channels
        .where((channel) => channel.isValid)
        .map((channel) => channel.toMap())
        .toList(growable: false);
    try {
      return await _channel.invokeMethod<int>(
            'publishChannels',
            <String, Object?>{'channels': payload},
          ) ??
          0;
    } on MissingPluginException {
      return 0;
    } on PlatformException {
      return 0;
    }
  }

  @override
  Future<void> clearChannels() async {
    try {
      await _channel.invokeMethod<void>('clearChannels');
    } on MissingPluginException {
      // The native TV bridge is not available on this platform.
    } on PlatformException {
      // Clearing launcher channels is best-effort when the provider rejects.
    }
  }

  @override
  Future<String?> takePendingSearchQuery() =>
      _takePendingString('getPendingSearchQuery');

  @override
  Future<String?> takePendingDeepLink() =>
      _takePendingString('getPendingDeepLink');

  Future<String?> _takePendingString(String method) async {
    try {
      final raw = await _channel.invokeMethod<String>(method);
      final trimmed = raw?.trim();
      return (trimmed == null || trimmed.isEmpty) ? null : trimmed;
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }
}
