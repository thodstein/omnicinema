import 'dart:convert';

/// Data models for the RU-localization pipeline (subtitles + synthetic voice).
enum LocalizationMode {
  off('off', 'Выкл'),
  subtitles('subtitles', 'Субтитры'),
  voice('voice', 'Голос'),
  both('both', 'Субтитры + голос');

  const LocalizationMode(this.apiValue, this.label);

  final String apiValue;
  final String label;

  static LocalizationMode fromApi(String? value) {
    switch (value) {
      case 'subtitles':
        return LocalizationMode.subtitles;
      case 'voice':
        return LocalizationMode.voice;
      case 'both':
        return LocalizationMode.both;
      default:
        return LocalizationMode.off;
    }
  }
}

class HubSettings {
  const HubSettings({
    this.baseUrl = defaultBaseUrl,
    this.token = '',
    this.mode = LocalizationMode.off,
    this.voice = defaultVoice,
    this.speed = 1.0,
  });

  static const String defaultBaseUrl = String.fromEnvironment(
    'OMNI_HUB_URL',
    defaultValue: 'http://127.0.0.1:8080',
  );
  static const String defaultVoice = 'ru-irinia-medium';

  final String baseUrl;
  final String token;
  final LocalizationMode mode;
  final String voice;
  final double speed;

  HubSettings copyWith({
    String? baseUrl,
    String? token,
    LocalizationMode? mode,
    String? voice,
    double? speed,
  }) {
    return HubSettings(
      baseUrl: baseUrl ?? this.baseUrl,
      token: token ?? this.token,
      mode: mode ?? this.mode,
      voice: voice ?? this.voice,
      speed: speed ?? this.speed,
    );
  }

  bool get hasConnection =>
      baseUrl.trim().isNotEmpty && token.trim().isNotEmpty;
}

class SubtitleCandidate {
  const SubtitleCandidate({
    required this.id,
    required this.source,
    required this.language,
    required this.languageLabel,
    required this.downloadUrl,
    this.releaseName = '',
    this.fileName = '',
    this.encoding = '',
    this.season = 0,
    this.episode = 0,
  });

  final String id;
  final String source;
  final String language;
  final String languageLabel;
  final String downloadUrl;
  final String releaseName;
  final String fileName;
  final String encoding;
  final int season;
  final int episode;

  factory SubtitleCandidate.fromJson(Map<String, dynamic> json) {
    return SubtitleCandidate(
      id: (json['id'] ?? '').toString(),
      source: (json['source'] ?? '').toString(),
      language: (json['language'] ?? '').toString(),
      languageLabel: (json['language_label'] ?? json['language'] ?? '')
          .toString(),
      downloadUrl: (json['download_url'] ?? '').toString(),
      releaseName: (json['release_name'] ?? '').toString(),
      fileName: (json['file_name'] ?? '').toString(),
      encoding: (json['encoding'] ?? '').toString(),
      season: (json['season'] as num?)?.toInt() ?? 0,
      episode: (json['episode'] as num?)?.toInt() ?? 0,
    );
  }
}

class LocalizationJobRequest {
  const LocalizationJobRequest({
    this.imdbId = '',
    this.title = '',
    this.year,
    this.season,
    this.episode,
    this.subtitleUrl = '',
    this.subtitleText = '',
    this.subtitleFormat = '',
    this.sourceLanguage = '',
    this.targetLanguage = 'ru',
    required this.mode,
    this.voice = '',
    this.speed = 1.0,
    this.durationSeconds,
  });

  final String imdbId;
  final String title;
  final int? year;
  final int? season;
  final int? episode;
  final String subtitleUrl;
  final String subtitleText;
  final String subtitleFormat;
  final String sourceLanguage;
  final String targetLanguage;
  final LocalizationMode mode;
  final String voice;
  final double speed;
  final double? durationSeconds;

  Map<String, dynamic> toJson() {
    final map = <String, dynamic>{
      'target_language': targetLanguage,
      'mode': mode.apiValue,
      'speed': speed,
    };
    if (imdbId.trim().isNotEmpty) map['imdb_id'] = imdbId.trim();
    if (title.trim().isNotEmpty) map['title'] = title.trim();
    if (year != null && year! > 0) map['year'] = year;
    if (season != null && season! > 0) map['season'] = season;
    if (episode != null && episode! > 0) map['episode'] = episode;
    if (subtitleUrl.trim().isNotEmpty) map['subtitle_url'] = subtitleUrl.trim();
    if (subtitleText.isNotEmpty) map['subtitle_text'] = subtitleText;
    if (subtitleFormat.trim().isNotEmpty) {
      map['subtitle_format'] = subtitleFormat.trim();
    }
    if (sourceLanguage.trim().isNotEmpty) {
      map['source_language'] = sourceLanguage.trim();
    }
    if (voice.trim().isNotEmpty) map['voice'] = voice.trim();
    if (durationSeconds != null && durationSeconds! > 0) {
      map['duration_seconds'] = durationSeconds;
    }
    return map;
  }
}

class LocalizationResult {
  const LocalizationResult({
    required this.mode,
    required this.targetLanguage,
    required this.sourceLanguage,
    required this.cues,
    required this.translated,
    this.subtitleFormat = '',
    this.subtitleUrl = '',
    this.audioUrl = '',
    this.audioFormat = '',
    this.voiceManifestUrl = '',
    this.voiceManifestFormat = '',
    this.voiceCues = 0,
    this.voice = '',
    this.speed = 1.0,
    this.durationSeconds = 0,
    this.degraded = false,
    this.degradedReason = '',
  });

  final String mode;
  final String targetLanguage;
  final String sourceLanguage;
  final int cues;
  final bool translated;
  final String subtitleFormat;
  final String subtitleUrl;
  final String audioUrl;
  final String audioFormat;
  final String voiceManifestUrl;
  final String voiceManifestFormat;
  final int voiceCues;
  final String voice;
  final double speed;
  final double durationSeconds;
  final bool degraded;
  final String degradedReason;

  bool get hasSubtitle => subtitleUrl.isNotEmpty;
  bool get hasAudio => audioUrl.isNotEmpty;
  bool get hasVoiceManifest => voiceManifestUrl.trim().isNotEmpty;

  factory LocalizationResult.fromJson(Map<String, dynamic> json) {
    return LocalizationResult(
      mode: (json['mode'] ?? '').toString(),
      targetLanguage: (json['target_language'] ?? '').toString(),
      sourceLanguage: (json['source_language'] ?? '').toString(),
      cues: (json['cues'] as num?)?.toInt() ?? 0,
      translated: json['translated'] == true,
      subtitleFormat: (json['subtitle_format'] ?? '').toString(),
      subtitleUrl: (json['subtitle_url'] ?? '').toString(),
      audioUrl: (json['audio_url'] ?? '').toString(),
      audioFormat: (json['audio_format'] ?? '').toString(),
      voiceManifestUrl: (json['voice_manifest_url'] ?? '').toString(),
      voiceManifestFormat: (json['voice_manifest_format'] ?? '').toString(),
      voiceCues: (json['voice_cues'] as num?)?.toInt() ?? 0,
      voice: (json['voice'] ?? '').toString(),
      speed: (json['speed'] as num?)?.toDouble() ?? 1.0,
      durationSeconds: (json['duration_seconds'] as num?)?.toDouble() ?? 0,
      degraded: json['degraded'] == true,
      degradedReason: (json['degraded_reason'] ?? '').toString(),
    );
  }
}

class LocalizationJob {
  const LocalizationJob({
    required this.id,
    required this.status,
    required this.progress,
    required this.stage,
    this.error = '',
    this.result,
  });

  final String id;
  final String status;
  final int progress;
  final String stage;
  final String error;
  final LocalizationResult? result;

  bool get isDone => status == 'done';
  bool get isError => status == 'error';
  bool get isFinished => isDone || isError;

  factory LocalizationJob.fromJson(Map<String, dynamic> json) {
    final resultRaw = json['result'];
    return LocalizationJob(
      id: (json['id'] ?? '').toString(),
      status: (json['status'] ?? 'queued').toString(),
      progress: (json['progress'] as num?)?.toInt() ?? 0,
      stage: (json['stage'] ?? '').toString(),
      error: (json['error'] ?? '').toString(),
      result: resultRaw is Map<String, dynamic>
          ? LocalizationResult.fromJson(resultRaw)
          : null,
    );
  }
}

class LocalizationInfo {
  const LocalizationInfo({
    required this.enabled,
    required this.targetLanguage,
    required this.voices,
    required this.modes,
    this.defaultVoice = '',
    this.voiceStreaming = false,
    this.voiceManifestFormat = '',
    this.translationEngine = '',
    this.translationFallback = false,
  });

  final bool enabled;
  final String targetLanguage;
  final List<String> voices;
  final List<String> modes;
  final String defaultVoice;
  final bool voiceStreaming;
  final String voiceManifestFormat;
  final String translationEngine;
  final bool translationFallback;

  factory LocalizationInfo.fromJson(Map<String, dynamic> json) {
    return LocalizationInfo(
      enabled: json['enabled'] == true,
      targetLanguage: (json['target_language'] ?? 'ru').toString(),
      defaultVoice: (json['default_voice'] ?? '').toString(),
      voiceStreaming: json['voice_streaming'] == true,
      voiceManifestFormat: (json['voice_manifest_format'] ?? '').toString(),
      translationEngine: (json['translation_engine'] ?? '').toString(),
      translationFallback: json['translation_fallback'] == true,
      voices: ((json['voices'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(growable: false),
      modes: ((json['modes'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(growable: false),
    );
  }
}

/// One synthesized voice-over cue clip from a `voice.cues.json` manifest.
class VoiceCue {
  const VoiceCue({
    required this.index,
    required this.cueIndex,
    required this.startMs,
    required this.endMs,
    required this.startSample,
    required this.samples,
    required this.durationMs,
    required this.bytes,
    required this.trimmed,
    required this.clip,
  });

  final int index;
  final int cueIndex;
  final int startMs;
  final int endMs;
  final int startSample;
  final int samples;
  final int durationMs;
  final int bytes;
  final bool trimmed;
  final String clip;

  Duration get start => Duration(milliseconds: startMs);
  Duration get end => Duration(milliseconds: endMs);
  Duration get clipDuration => Duration(milliseconds: durationMs);

  String clipPath(String jobId) => '/api/v1/localization/files/$jobId/$clip';

  factory VoiceCue.fromJson(Map<String, dynamic> json, {int? position}) {
    final where = position == null ? 'реплика' : 'реплика[$position]';
    final index = _requireInt(json, 'index', where);
    if (index < 1) {
      throw FormatException('$where: index должен быть больше нуля');
    }
    final cueIndex = _requireInt(json, 'cue_index', where);
    if (cueIndex < 0) {
      throw FormatException('$where: cue_index не может быть отрицательным');
    }
    final clip = (json['clip'] ?? '').toString();
    if (!VoiceCueManifest.clipPattern.hasMatch(clip)) {
      throw FormatException('$where: некорректное имя клипа «$clip»');
    }
    final startMs = _requireInt(json, 'start_ms', where);
    final endMs = _requireInt(json, 'end_ms', where);
    final startSample = _requireInt(json, 'start_sample', where);
    final samples = _requireInt(json, 'samples', where);
    final durationMs = _requireInt(json, 'duration_ms', where);
    final bytes = _requireInt(json, 'bytes', where);
    if (startMs < 0 || endMs < 0) {
      throw FormatException('$where: отрицательные тайминги');
    }
    if (endMs < startMs) {
      throw FormatException('$where: end_ms меньше start_ms');
    }
    if (startSample < 0) {
      throw FormatException('$where: start_sample не может быть отрицательным');
    }
    if (samples <= 0) {
      throw FormatException('$where: samples должен быть больше нуля');
    }
    if (durationMs <= 0) {
      throw FormatException('$where: duration_ms должен быть больше нуля');
    }
    final expectedBytes = 44 + samples * 2;
    if (bytes != expectedBytes) {
      throw FormatException(
        '$where: размер клипа $bytes байт не соответствует samples=$samples '
        '(ожидалось $expectedBytes)',
      );
    }
    final trimmedRaw = json['trimmed'];
    final trimmed = trimmedRaw == true;
    return VoiceCue(
      index: index,
      cueIndex: cueIndex,
      startMs: startMs,
      endMs: endMs,
      startSample: startSample,
      samples: samples,
      durationMs: durationMs,
      bytes: bytes,
      trimmed: trimmed,
      clip: clip,
    );
  }
}

/// Parsed and validated `voice.cues.json` manifest (`oc-voice-cues-v1`).
class VoiceCueManifest {
  const VoiceCueManifest({
    this.format = formatId,
    this.version = 1,
    required this.jobId,
    this.voice = '',
    this.speed = 1.0,
    this.sampleRate = 22050,
    this.channels = 1,
    this.bitsPerSample = 16,
    this.container = 'wav',
    this.encoding = 'pcm_s16le',
    this.totalDurationMs = 0,
    this.totalSpeechMs = 0,
    this.spokenCues = 0,
    this.totalCues = 0,
    this.trimmedCues = 0,
    this.totalBytes = 0,
    this.cues = const [],
  });

  static const String formatId = 'oc-voice-cues-v1';
  static const int maxBytes = 2 * 1024 * 1024;
  static const int maxCues = 20000;
  static final RegExp clipPattern = RegExp(r'^voice\.cue\.\d{5}\.wav$');
  static final RegExp _jobIdPattern = RegExp(r'^[a-f0-9]{16}$');

  final String format;
  final int version;
  final String jobId;
  final String voice;
  final double speed;
  final int sampleRate;
  final int channels;
  final int bitsPerSample;
  final String container;
  final String encoding;
  final int totalDurationMs;
  final int totalSpeechMs;
  final int spokenCues;
  final int totalCues;
  final int trimmedCues;
  final int totalBytes;
  final List<VoiceCue> cues;

  String clipPath(String clipOrJobId, [String? clip]) {
    if (clip != null) return clipPathFor(clipOrJobId, clip);
    return clipPathFor(jobId, clipOrJobId);
  }

  static String clipPathFor(String jobId, String clip) =>
      '/api/v1/localization/files/$jobId/$clip';

  /// Finds the cue active at [position] (clip playback window).
  ///
  /// Uses binary search by [VoiceCue.startMs] and treats the active interval
  /// as `[start_ms, min(end_ms, start_ms + duration_ms))`.
  VoiceCue? activeAt(Duration position) {
    final posMs = position.inMilliseconds;
    if (posMs < 0 || cues.isEmpty) return null;
    var lo = 0;
    var hi = cues.length - 1;
    var found = -1;
    while (lo <= hi) {
      final mid = (lo + hi) >> 1;
      if (cues[mid].startMs <= posMs) {
        found = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    if (found < 0) return null;
    final cue = cues[found];
    final clipEnd = cue.startMs + cue.durationMs;
    var activeEnd = cue.endMs > cue.startMs ? cue.endMs : clipEnd;
    if (clipEnd < activeEnd) activeEnd = clipEnd;
    if (posMs >= cue.startMs && posMs < activeEnd) return cue;
    return null;
  }

  /// First cue that starts strictly after [position].
  VoiceCue? nextAt(Duration position) {
    final posMs = position.inMilliseconds;
    if (cues.isEmpty) return null;
    var lo = 0;
    var hi = cues.length;
    while (lo < hi) {
      final mid = (lo + hi) >> 1;
      if (cues[mid].startMs > posMs) {
        hi = mid;
      } else {
        lo = mid + 1;
      }
    }
    return lo < cues.length ? cues[lo] : null;
  }

  /// Parses raw JSON text enforcing the 2 MiB manifest size limit.
  static VoiceCueManifest parse(String raw) {
    final byteLength = utf8.encode(raw).length;
    if (byteLength > maxBytes) {
      throw FormatException(
        'Манифест озвучки больше допустимого размера ($maxBytes байт)',
      );
    }
    dynamic decoded;
    try {
      decoded = jsonDecode(raw);
    } catch (_) {
      throw const FormatException('Манифест озвучки повреждён');
    }
    if (decoded is! Map<String, dynamic>) {
      throw const FormatException('Некорректный формат манифеста озвучки');
    }
    return VoiceCueManifest.fromJson(decoded);
  }

  factory VoiceCueManifest.fromJson(Map<String, dynamic> json) {
    final formatValue = (json['format'] ?? '').toString();
    if (formatValue != formatId) {
      throw FormatException(
        'Неизвестный формат манифеста озвучки «$formatValue»',
      );
    }
    final version = _requireInt(json, 'version', 'манифест озвучки');
    if (version != 1) {
      throw FormatException(
        'Неподдерживаемая версия манифеста озвучки: $version',
      );
    }
    final jobId = (json['job_id'] ?? '').toString();
    if (!_jobIdPattern.hasMatch(jobId)) {
      throw const FormatException(
        'Некорректный идентификатор задания в манифесте озвучки',
      );
    }
    final sampleRate = _requireInt(json, 'sample_rate', 'манифест озвучки');
    if (sampleRate < 8000 || sampleRate > 96000) {
      throw FormatException(
        'Частота дискретизации $sampleRate вне диапазона 8000..96000',
      );
    }
    final channels = _requireInt(json, 'channels', 'манифест озвучки');
    if (channels != 1) {
      throw FormatException(
        'Поддерживается только моно-озвучка (channels=1), получено $channels',
      );
    }
    final bitsPerSample = _requireInt(
      json,
      'bits_per_sample',
      'манифест озвучки',
    );
    if (bitsPerSample != 16) {
      throw FormatException(
        'Поддерживается только 16-битная озвучка, получено $bitsPerSample',
      );
    }
    final container = (json['container'] ?? 'wav').toString();
    if (container != 'wav') {
      throw FormatException(
        'Контейнер манифеста озвучки «$container» не поддерживается',
      );
    }
    final encoding = (json['encoding'] ?? 'pcm_s16le').toString();
    if (encoding != 'pcm_s16le') {
      throw FormatException(
        'Кодировка манифеста озвучки «$encoding» не поддерживается',
      );
    }
    final speed = _optionalDouble(json['speed'], 'speed') ?? 1.0;
    if (speed <= 0) {
      throw const FormatException('Некорректная скорость в манифесте озвучки');
    }
    final rawCues = json['cues'];
    if (rawCues is! List) {
      throw const FormatException(
        'В манифесте озвучки отсутствует список реплик',
      );
    }
    if (rawCues.length > maxCues) {
      throw FormatException(
        'Слишком много реплик в манифесте озвучки: ${rawCues.length} (лимит $maxCues)',
      );
    }
    final cues = <VoiceCue>[];
    final seenClips = <String>{};
    for (var i = 0; i < rawCues.length; i++) {
      final item = rawCues[i];
      if (item is! Map<String, dynamic>) {
        throw FormatException('реплика[$i]: некорректный объект');
      }
      final cue = VoiceCue.fromJson(item, position: i);
      if (!seenClips.add(cue.clip)) {
        throw FormatException(
          'Дублирующийся клип в манифесте озвучки: ${cue.clip}',
        );
      }
      if (i > 0) {
        final prev = cues[i - 1];
        if (cue.startMs < prev.startMs) {
          throw FormatException(
            'реплика[$i]: start_ms убывает (${cue.startMs} < ${prev.startMs})',
          );
        }
        final prevClipEndMs = prev.startMs + prev.durationMs;
        if (cue.startMs < prevClipEndMs) {
          throw FormatException(
            'реплика[$i]: реплики перекрываются '
            '(${cue.startMs} < $prevClipEndMs)',
          );
        }
      }
      cues.add(cue);
    }
    return VoiceCueManifest(
      format: formatValue,
      version: version,
      jobId: jobId,
      voice: (json['voice'] ?? '').toString(),
      speed: speed,
      sampleRate: sampleRate,
      channels: channels,
      bitsPerSample: bitsPerSample,
      container: container,
      encoding: encoding,
      totalDurationMs:
          _optionalInt(json['total_duration_ms'], 'total_duration_ms') ?? 0,
      totalSpeechMs:
          _optionalInt(json['total_speech_ms'], 'total_speech_ms') ?? 0,
      spokenCues:
          _optionalInt(json['spoken_cues'], 'spoken_cues') ?? cues.length,
      totalCues: _optionalInt(json['total_cues'], 'total_cues') ?? cues.length,
      trimmedCues: _optionalInt(json['trimmed_cues'], 'trimmed_cues') ?? 0,
      totalBytes: _optionalInt(json['total_bytes'], 'total_bytes') ?? 0,
      cues: List<VoiceCue>.unmodifiable(cues),
    );
  }
}

int _requireInt(Map<String, dynamic> json, String key, String where) {
  final value = json[key];
  if (value is int) return value;
  if (value is num && value == value.roundToDouble()) return value.toInt();
  throw FormatException('$where: поле «$key» должно быть целым числом');
}

int? _optionalInt(dynamic value, String key) {
  if (value == null) return null;
  if (value is int) return value;
  if (value is num && value == value.roundToDouble()) return value.toInt();
  throw FormatException(
    'Поле «$key» в манифесте озвучки должно быть целым числом',
  );
}

double? _optionalDouble(dynamic value, String key) {
  if (value == null) return null;
  if (value is num) return value.toDouble();
  throw FormatException('Поле «$key» в манифесте озвучки должно быть числом');
}
