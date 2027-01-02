import 'dart:convert';

import 'package:flutter/foundation.dart';

import 'playback_preferences.dart';

/// Error thrown when a settings backup text cannot be parsed or validated.
///
/// [message] is a user-facing Russian explanation shown in the import dialog.
class BackupFormatException implements Exception {
  const BackupFormatException(this.message);

  /// User-facing Russian error description.
  final String message;

  @override
  String toString() => 'BackupFormatException: $message';
}

/// Validated result of [SettingsBackupService.parse].
@immutable
class SettingsBackupImport {
  const SettingsBackupImport({
    required this.playback,
    this.tv,
    this.translation,
    this.extra,
    this.exportedAt,
  });

  /// Playback preferences restored from the `playback` section (clamped and
  /// normalized by [PlaybackPreferences.fromJson]).
  final PlaybackPreferences playback;

  /// Raw `tv` section (`TvPreferences.toJson()` shape) or null when absent.
  final Map<String, dynamic>? tv;

  /// Raw `translation` section or null when absent.
  final Map<String, dynamic>? translation;

  /// Optional caller-defined extra section (never contains secrets).
  final Map<String, dynamic>? extra;

  /// ISO-8601 export timestamp when present.
  final String? exportedAt;
}

/// Pure-Dart export/import of user settings and profile preferences.
///
/// The backup intentionally contains only non-secret preferences: playback,
/// TV, translation and optional caller-supplied [extra] sections. It never
/// includes PINs, Vault tokens (`X-Vault-Token`), PocketBase credentials,
/// cookies or secrets — those live in secure storage (and Vault data lives in
/// a separate database with RAM-only imagery) and must not be exported.
///
/// Wire format (version 1):
/// ```json
/// {
///   "format": "omnicinema-backup",
///   "version": 1,
///   "exported_at": "2027-01-02T12:00:00.000Z",
///   "playback": { ... },
///   "tv": { ... },
///   "translation": { ... },
///   "extra": { ... }
/// }
/// ```
class SettingsBackupService {
  SettingsBackupService({DateTime Function()? clock})
    : _clock = clock ?? DateTime.now;

  /// Value of the `format` field identifying OmniCinema settings backups.
  static const String formatId = 'omnicinema-backup';

  /// Current backup schema version accepted by [parse].
  static const int formatVersion = 1;

  final DateTime Function() _clock;

  static const JsonEncoder _encoder = JsonEncoder.withIndent('  ');

  /// Serializes preferences to a stable, human-readable JSON document.
  ///
  /// `null` sections are omitted so the output stays minimal. Playback
  /// preferences are normalized through [PlaybackPreferences.toJson].
  String exportJson({
    required PlaybackPreferences playback,
    required Map<String, dynamic>? tvPreferences,
    required Map<String, dynamic>? translationPreferences,
    Map<String, dynamic>? extra,
  }) {
    final payload = <String, dynamic>{
      'format': formatId,
      'version': formatVersion,
      'exported_at': _clock().toUtc().toIso8601String(),
      'playback': playback.toJson(),
      'tv': ?tvPreferences,
      'translation': ?translationPreferences,
      'extra': ?extra,
    };
    return _encoder.convert(payload);
  }

  /// Parses and validates [raw] backup JSON.
  ///
  /// Throws [BackupFormatException] with a Russian message when the text is
  /// empty, is not valid JSON, has an unknown `format` or unsupported
  /// `version`, or is missing the `playback` section. Unknown fields are
  /// ignored; missing playback fields keep their defaults and out-of-range
  /// values are clamped by [PlaybackPreferences.fromJson].
  SettingsBackupImport parse(String raw) {
    final text = raw.trim();
    if (text.isEmpty) {
      throw const BackupFormatException('Пустой текст резервной копии');
    }
    Object? decoded;
    try {
      decoded = jsonDecode(text);
    } on FormatException catch (error) {
      throw BackupFormatException(
        'Некорректный JSON резервной копии: ${error.message}',
      );
    }
    if (decoded is! Map<String, dynamic>) {
      throw const BackupFormatException(
        'Резервная копия должна быть JSON-объектом',
      );
    }
    final format = decoded['format'];
    if (format != formatId) {
      final shown = format is String && format.trim().isNotEmpty
          ? format.trim()
          : 'не указан';
      throw BackupFormatException(
        'Неизвестный формат резервной копии: ожидается «$formatId», '
        'указано «$shown»',
      );
    }
    final versionRaw = decoded['version'];
    final version = versionRaw is int
        ? versionRaw
        : versionRaw is num && versionRaw == versionRaw.roundToDouble()
        ? versionRaw.toInt()
        : null;
    if (version != formatVersion) {
      final shown = versionRaw == null ? 'не указана' : '$versionRaw';
      throw BackupFormatException(
        'Неподдерживаемая версия резервной копии: $shown '
        '(поддерживается версия $formatVersion)',
      );
    }
    final playbackRaw = decoded['playback'];
    if (playbackRaw is! Map) {
      throw const BackupFormatException(
        'В резервной копии отсутствует раздел playback',
      );
    }
    final tv = _optionalSection(decoded, 'tv');
    final translation = _optionalSection(decoded, 'translation');
    final extra = _optionalSection(decoded, 'extra');
    final exportedAtRaw = decoded['exported_at'];
    final exportedAt =
        exportedAtRaw is String && exportedAtRaw.trim().isNotEmpty
        ? exportedAtRaw.trim()
        : null;
    return SettingsBackupImport(
      playback: PlaybackPreferences.fromJson(playbackRaw),
      tv: tv,
      translation: translation,
      extra: extra,
      exportedAt: exportedAt,
    );
  }

  static Map<String, dynamic>? _optionalSection(
    Map<String, dynamic> source,
    String key,
  ) {
    final raw = source[key];
    if (raw == null) return null;
    if (raw is! Map) {
      throw BackupFormatException(
        'Раздел «$key» резервной копии должен быть JSON-объектом',
      );
    }
    return Map<String, dynamic>.from(raw);
  }
}
