import 'dart:convert';

import 'playback_backend.dart';

/// mpv properties for the HDR / tone-mapping switch.
///
/// Enabled: ask the compositor for HDR (`target-colorspace-hint`), apply the
/// BT.2390 tone-mapping curve to SDR targets and enable debanding.
/// Disabled: restore mpv defaults (`target-colorspace-hint=no`,
/// `tone-mapping=auto`, `deband=no`).
Map<String, String> mpvToneMappingProperties(bool enabled) {
  if (enabled) {
    return const <String, String>{
      'target-colorspace-hint': 'yes',
      'tone-mapping': 'bt.2390',
      'deband': 'yes',
    };
  }
  return const <String, String>{
    'target-colorspace-hint': 'no',
    'tone-mapping': 'auto',
    'deband': 'no',
  };
}

/// mpv properties for dual subtitles: `secondary-sid=<id>` or `no`.
Map<String, String> mpvSecondarySubtitleProperties(int? trackId) {
  return <String, String>{
    'secondary-sid': trackId == null ? 'no' : trackId.toString(),
  };
}

/// mpv properties for audio output device selection: `audio-device=<name>`
/// or `auto` when [deviceName] is null/blank.
Map<String, String> mpvAudioDeviceProperties(String? deviceName) {
  final normalized = deviceName?.trim() ?? '';
  return <String, String>{
    'audio-device': normalized.isEmpty ? 'auto' : normalized,
  };
}

/// Parses the mpv `audio-device-list` JSON string
/// (`[{"name": "...", "description": "..."}]`) into device options.
///
/// Malformed input, non-list values or entries without a name are ignored;
/// invalid input yields an empty list.
List<AudioDeviceOption> parseMpvAudioDeviceList(String? raw) {
  final trimmed = raw?.trim() ?? '';
  if (trimmed.isEmpty) return const <AudioDeviceOption>[];
  try {
    final decoded = jsonDecode(trimmed);
    if (decoded is! List) return const <AudioDeviceOption>[];
    final devices = <AudioDeviceOption>[];
    for (final item in decoded) {
      if (item is! Map) continue;
      final name = (item['name'] ?? '').toString().trim();
      if (name.isEmpty) continue;
      final description = (item['description'] ?? '').toString();
      devices.add(AudioDeviceOption(name: name, description: description));
    }
    return devices;
  } catch (_) {
    return const <AudioDeviceOption>[];
  }
}
