/// Models for the Hub IPTV endpoint (`GET /api/v1/iptv/channels`).
class IptvCatchup {
  const IptvCatchup({
    this.enabled = false,
    this.type = '',
    this.days = 0,
    this.source = '',
    this.timeshiftHours = 0,
  });

  final bool enabled;
  final String type;
  final int days;
  final String source;
  final int timeshiftHours;

  factory IptvCatchup.fromJson(Map<String, dynamic> json) {
    return IptvCatchup(
      enabled: json['enabled'] == true,
      type: (json['type'] ?? '').toString(),
      days: (json['days'] as num?)?.toInt() ?? 0,
      source: (json['source'] ?? '').toString(),
      timeshiftHours: (json['timeshift_hours'] as num?)?.toInt() ?? 0,
    );
  }
}

class IptvMirror {
  const IptvMirror({
    required this.url,
    this.source = '',
    this.priority = 0,
    this.headers = const {},
  });

  final String url;
  final String source;
  final int priority;

  /// Optional HTTP headers required by the mirror CDN (Origin/Referer/etc.).
  final Map<String, String> headers;

  factory IptvMirror.fromJson(Map<String, dynamic> json) {
    final rawHeaders = json['headers'];
    final headers = <String, String>{};
    if (rawHeaders is Map) {
      for (final entry in rawHeaders.entries) {
        final key = entry.key.toString().trim();
        final value = entry.value?.toString() ?? '';
        if (key.isNotEmpty) headers[key] = value;
      }
    }
    return IptvMirror(
      url: (json['url'] ?? '').toString(),
      source: (json['source'] ?? '').toString(),
      priority: (json['priority'] as num?)?.toInt() ?? 0,
      headers: headers,
    );
  }
}

class IptvProgram {
  const IptvProgram({
    required this.title,
    required this.start,
    required this.stop,
    this.description = '',
  });

  final String title;
  final String description;
  final DateTime start;
  final DateTime stop;

  bool isCurrent(DateTime now) => !now.isBefore(start) && now.isBefore(stop);

  bool isPast(DateTime now) => !stop.isAfter(now);

  static IptvProgram? tryParseMap(Map<String, dynamic> json) {
    final start = DateTime.tryParse((json['start'] ?? '').toString());
    final stop = DateTime.tryParse((json['stop'] ?? '').toString());
    if (start == null || stop == null || !stop.isAfter(start)) return null;
    return IptvProgram(
      title: (json['title'] ?? '').toString(),
      description: (json['description'] ?? '').toString(),
      start: start.toLocal(),
      stop: stop.toLocal(),
    );
  }
}

/// Saved EPG reminder for a programme on a channel.
class IptvReminder {
  const IptvReminder({
    required this.channelId,
    required this.channelName,
    required this.programTitle,
    required this.startEpochMs,
    required this.stopEpochMs,
  });

  /// Window before the programme starts during which the reminder fires.
  static const int dueWindowMs = 5 * 60 * 1000;

  final String channelId;
  final String channelName;
  final String programTitle;
  final int startEpochMs;
  final int stopEpochMs;

  DateTime get start => DateTime.fromMillisecondsSinceEpoch(startEpochMs);
  DateTime get stop => DateTime.fromMillisecondsSinceEpoch(stopEpochMs);

  /// Stable dedup key: one reminder per channel + programme start.
  String get key => '$channelId|$startEpochMs';

  /// Due from 5 minutes before the start until the programme ends.
  bool isDueAt(DateTime now) {
    final nowMs = now.millisecondsSinceEpoch;
    return nowMs >= startEpochMs - dueWindowMs && nowMs < stopEpochMs;
  }

  /// True while the programme has not ended yet.
  bool isUpcomingAt(DateTime now) => stopEpochMs > now.millisecondsSinceEpoch;

  bool get isLiveAtNow => isDueAt(DateTime.now());

  static IptvReminder? fromProgram(IptvChannel channel, IptvProgram program) {
    final channelId = channel.id.trim();
    final startMs = program.start.millisecondsSinceEpoch;
    final stopMs = program.stop.millisecondsSinceEpoch;
    if (channelId.isEmpty || stopMs <= startMs) return null;
    return IptvReminder(
      channelId: channelId,
      channelName: channel.name.trim(),
      programTitle: program.title.trim(),
      startEpochMs: startMs,
      stopEpochMs: stopMs,
    );
  }

  Map<String, Object?> toJson() => <String, Object?>{
    'channel_id': channelId,
    'channel_name': channelName,
    'program_title': programTitle,
    'start_ms': startEpochMs,
    'stop_ms': stopEpochMs,
  };

  static IptvReminder? tryFromJson(Object? raw) {
    if (raw is! Map<String, dynamic>) return null;
    final channelId = (raw['channel_id'] ?? '').toString().trim();
    final start = raw['start_ms'];
    final stop = raw['stop_ms'];
    if (channelId.isEmpty || start is! int || stop is! int) return null;
    if (start <= 0 || stop <= start) return null;
    return IptvReminder(
      channelId: channelId,
      channelName: (raw['channel_name'] ?? '').toString(),
      programTitle: (raw['program_title'] ?? '').toString(),
      startEpochMs: start,
      stopEpochMs: stop,
    );
  }

  @override
  bool operator ==(Object other) =>
      other is IptvReminder &&
      other.channelId == channelId &&
      other.channelName == channelName &&
      other.programTitle == programTitle &&
      other.startEpochMs == startEpochMs &&
      other.stopEpochMs == stopEpochMs;

  @override
  int get hashCode => Object.hash(
    channelId,
    channelName,
    programTitle,
    startEpochMs,
    stopEpochMs,
  );
}

class IptvChannel {
  const IptvChannel({
    required this.id,
    required this.name,
    this.group = '',
    this.logo = '',
    this.epgId = '',
    this.catchup,
    this.streams = const [],
    this.programs = const [],
    this.currentProgram,
    this.nextProgram,
  });

  final String id;
  final String name;
  final String group;
  final String logo;
  final String epgId;
  final IptvCatchup? catchup;
  final List<IptvMirror> streams;
  final List<IptvProgram> programs;
  final IptvProgram? currentProgram;
  final IptvProgram? nextProgram;

  bool get hasEpg =>
      programs.isNotEmpty || currentProgram != null || nextProgram != null;

  bool get hasCatchup => catchup?.enabled == true;

  bool get hasPlayableMirror => streams.any((s) => _isPlayableUrl(s.url));

  static bool _isPlayableUrl(String url) {
    final lower = url.trim().toLowerCase();
    return lower.startsWith('http://') ||
        lower.startsWith('https://') ||
        lower.startsWith('udp://') ||
        lower.startsWith('rtp://');
  }

  /// Builds a catch-up URL from the playlist `catchup-source` template
  /// (`{start}`/`{end}`/`{utc}`/`${start}`/`${end}` placeholders) when the
  /// programme already ended and fits into the advertised archive window.
  String? catchupUrlFor(IptvProgram program, {DateTime? now}) {
    final info = catchup;
    if (info == null || !info.enabled) return null;
    final template = info.source.trim();
    if (template.isEmpty) return null;
    final current = now ?? DateTime.now();
    if (!program.stop.isBefore(current)) return null;
    final windowDays = info.days > 0 ? info.days : 7;
    if (current.difference(program.stop) > Duration(days: windowDays)) {
      return null;
    }
    final startSec = program.start.millisecondsSinceEpoch ~/ 1000;
    final endSec = program.stop.millisecondsSinceEpoch ~/ 1000;
    var result = template
        .replaceAll(r'${start}', '$startSec')
        .replaceAll('{start}', '$startSec')
        .replaceAll('{utc}', '$startSec')
        .replaceAll(r'${end}', '$endSec')
        .replaceAll('{end}', '$endSec');
    if (result == template) return null;
    if (!_isPlayableUrl(result)) return null;
    return result;
  }

  factory IptvChannel.fromJson(Map<String, dynamic> json) {
    final streamsRaw = (json['streams'] as List?) ?? const [];
    final streams = streamsRaw
        .whereType<Map<String, dynamic>>()
        .map(IptvMirror.fromJson)
        .where((m) => m.url.trim().isNotEmpty)
        .toList();
    streams.sort((a, b) => a.priority.compareTo(b.priority));
    final programsRaw = (json['programs'] as List?) ?? const [];
    final programs = <IptvProgram>[];
    for (final raw in programsRaw.whereType<Map<String, dynamic>>()) {
      final p = IptvProgram.tryParseMap(raw);
      if (p != null) programs.add(p);
    }
    programs.sort((a, b) => a.start.compareTo(b.start));
    IptvProgram? parseProgram(Object? raw) {
      if (raw is Map<String, dynamic>) {
        return IptvProgram.tryParseMap(raw);
      }
      return null;
    }

    final catchupRaw = json['catchup'];
    return IptvChannel(
      id: (json['id'] ?? '').toString(),
      name: (json['name'] ?? '').toString(),
      group: (json['group'] ?? '').toString(),
      logo: (json['logo'] ?? '').toString(),
      epgId: (json['epg_id'] ?? '').toString(),
      catchup: catchupRaw is Map<String, dynamic>
          ? IptvCatchup.fromJson(catchupRaw)
          : null,
      streams: streams,
      programs: programs,
      currentProgram: parseProgram(json['current_program']),
      nextProgram: parseProgram(json['next_program']),
    );
  }
}
