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
  final String voice;
  final double speed;
  final double durationSeconds;
  final bool degraded;
  final String degradedReason;

  bool get hasSubtitle => subtitleUrl.isNotEmpty;
  bool get hasAudio => audioUrl.isNotEmpty;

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
  });

  final bool enabled;
  final String targetLanguage;
  final List<String> voices;
  final List<String> modes;
  final String defaultVoice;

  factory LocalizationInfo.fromJson(Map<String, dynamic> json) {
    return LocalizationInfo(
      enabled: json['enabled'] == true,
      targetLanguage: (json['target_language'] ?? 'ru').toString(),
      defaultVoice: (json['default_voice'] ?? '').toString(),
      voices: ((json['voices'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(growable: false),
      modes: ((json['modes'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(growable: false),
    );
  }
}
