import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../localization/localization_controller.dart';
import '../player/player_controller.dart';
import 'iptv_api.dart';
import 'iptv_models.dart';
import 'iptv_prefs_store.dart';

/// State controller for IPTV channels, EPG grid data and playback requests.
class IptvController extends ChangeNotifier {
  IptvController({
    required this.api,
    required this.hub,
    IptvPrefsStore? prefsStore,
    DateTime Function()? clock,
  }) : prefsStore = prefsStore ?? MemoryIptvPrefsStore(),
       clock = clock ?? DateTime.now;

  final IptvApi api;
  final LocalizationController hub;
  final IptvPrefsStore prefsStore;

  /// Injectable clock for reminder cleanup/dedup logic and tests.
  final DateTime Function() clock;

  static const int maxReminders = 100;
  static const Duration reminderRetention = Duration(days: 1);

  List<IptvChannel> channels = const [];
  bool loading = false;
  bool initialized = false;
  String? error;
  String selectedGroup = '';
  String query = '';
  bool favoritesOnly = false;
  Set<String> favorites = <String>{};
  List<String> recentIds = <String>[];
  List<IptvReminder> reminders = const [];
  bool prefsLoaded = false;
  int _seq = 0;

  /// Reminders already shown as a banner in this session (RAM only, never
  /// persisted: after an app restart an actually relevant programme is
  /// announced again).
  final Set<String> _firedReminderKeys = <String>{};

  List<String> get groups {
    final values = <String>{};
    for (final channel in channels) {
      final group = channel.group.trim();
      if (group.isNotEmpty) values.add(group);
    }
    final sorted = values.toList()
      ..sort((a, b) => a.toLowerCase().compareTo(b.toLowerCase()));
    return sorted;
  }

  List<IptvChannel> get filteredChannels {
    final q = query.trim().toLowerCase();
    return channels
        .where((channel) {
          if (favoritesOnly && !favorites.contains(channel.id)) return false;
          if (selectedGroup.isNotEmpty && channel.group != selectedGroup) {
            return false;
          }
          if (q.isEmpty) return true;
          if (channel.name.toLowerCase().contains(q)) return true;
          if (channel.currentProgram?.title.toLowerCase().contains(q) ??
              false) {
            return true;
          }
          return false;
        })
        .toList(growable: false);
  }

  /// Channels with EPG data for the grid, capped to keep the layout responsive.
  List<IptvChannel> get epgChannels {
    final withEpg = filteredChannels.where((c) => c.hasEpg).toList();
    if (withEpg.length > 120) return withEpg.sublist(0, 120);
    return withEpg;
  }

  bool get epgTruncated => filteredChannels.where((c) => c.hasEpg).length > 120;

  List<IptvChannel> get recentChannels {
    final byId = <String, IptvChannel>{
      for (final channel in channels) channel.id: channel,
    };
    final out = <IptvChannel>[];
    for (final id in recentIds) {
      final channel = byId[id];
      if (channel != null) out.add(channel);
    }
    return out;
  }

  bool isFavorite(String channelId) => favorites.contains(channelId);

  Future<void>? _prefsLoadFuture;
  Future<void>? _initFuture;
  Future<void> _saveChain = Future<void>.value();

  Future<void> _loadPrefs() {
    if (prefsLoaded) return Future<void>.value();
    return _prefsLoadFuture ??= _loadPrefsInternal();
  }

  Future<void> _loadPrefsInternal() async {
    var needsPersist = false;
    try {
      final prefs = await prefsStore.load();
      favorites = Set<String>.from(prefs.favorites);
      recentIds = List<String>.from(prefs.recent);
      final now = clock();
      final normalized = _normalizeReminders(prefs.reminders, now);
      reminders = normalized;
      needsPersist = normalized.length != prefs.reminders.length;
    } catch (_) {
      // Preferences are optional; IPTV still works with empty lists.
    }
    prefsLoaded = true;
    if (needsPersist) await _savePrefs();
  }

  /// Serialises persistence snapshots so a slower older save (toggle/add/remove
  /// in quick succession) can never overwrite a newer state.
  Future<void> _savePrefs() {
    final snapshot = IptvPrefs(
      favorites: Set<String>.from(favorites),
      recent: List<String>.from(recentIds),
      reminders: List<IptvReminder>.from(reminders),
    );
    _saveChain = _saveChain.then((_) async {
      try {
        await prefsStore.save(snapshot);
      } catch (_) {
        // Ignore local persistence failures.
      }
    });
    return _saveChain;
  }

  /// Drops reminders whose programme ended more than a day ago, deduplicates
  /// by channel + start, caps to [maxReminders] (dropping the earliest ones)
  /// and sorts by start time.
  static List<IptvReminder> _normalizeReminders(
    Iterable<IptvReminder> input,
    DateTime now,
  ) {
    final cutoffMs =
        now.millisecondsSinceEpoch - reminderRetention.inMilliseconds;
    final byKey = <String, IptvReminder>{};
    for (final reminder in input) {
      if (reminder.stopEpochMs < cutoffMs) continue;
      byKey[reminder.key] = reminder;
    }
    final sorted = byKey.values.toList()
      ..sort((a, b) {
        final byStart = a.startEpochMs.compareTo(b.startEpochMs);
        if (byStart != 0) return byStart;
        return a.channelId.compareTo(b.channelId);
      });
    if (sorted.length > maxReminders) {
      return List<IptvReminder>.unmodifiable(
        sorted.sublist(sorted.length - maxReminders),
      );
    }
    return List<IptvReminder>.unmodifiable(sorted);
  }

  bool hasReminderForProgram(IptvChannel channel, IptvProgram program) =>
      hasReminderAt(channel.id, program.start.millisecondsSinceEpoch);

  bool hasReminderAt(String channelId, int startEpochMs) => reminders.any(
    (reminder) =>
        reminder.channelId == channelId &&
        reminder.startEpochMs == startEpochMs,
  );

  /// Adds (or refreshes) a reminder for [program] on [channel].
  Future<void> addReminder(IptvChannel channel, IptvProgram program) async {
    final reminder = IptvReminder.fromProgram(channel, program);
    if (reminder == null) return;
    final now = clock();
    final next = _normalizeReminders([
      ...reminders.where((item) => item.key != reminder.key),
      reminder,
    ], now);
    reminders = next;
    notifyListeners();
    await _savePrefs();
  }

  Future<void> removeReminder(String channelId, int startEpochMs) async {
    final key = '$channelId|$startEpochMs';
    final next = reminders
        .where(
          (reminder) =>
              !(reminder.channelId == channelId &&
                  reminder.startEpochMs == startEpochMs),
        )
        .toList(growable: false);
    if (next.length == reminders.length) return;
    reminders = List<IptvReminder>.unmodifiable(next);
    _firedReminderKeys.remove(key);
    notifyListeners();
    await _savePrefs();
  }

  /// Toggles the reminder for [program]; returns `true` when it is now set.
  Future<bool> toggleReminder(IptvChannel channel, IptvProgram program) async {
    final startMs = program.start.millisecondsSinceEpoch;
    if (hasReminderAt(channel.id, startMs)) {
      await removeReminder(channel.id, startMs);
      return false;
    }
    await addReminder(channel, program);
    return hasReminderAt(channel.id, startMs);
  }

  /// Reminders whose programme has not ended yet, sorted by start.
  List<IptvReminder> upcomingReminders(DateTime now) {
    final nowMs = now.millisecondsSinceEpoch;
    return reminders
        .where((reminder) => reminder.stopEpochMs > nowMs)
        .toList(growable: false)
      ..sort((a, b) => a.startEpochMs.compareTo(b.startEpochMs));
  }

  /// Reminders due at [now]: from 5 minutes before the start until the end.
  List<IptvReminder> dueReminders(DateTime now) {
    return reminders
        .where((reminder) => reminder.isDueAt(now))
        .toList(growable: false)
      ..sort((a, b) => a.startEpochMs.compareTo(b.startEpochMs));
  }

  /// Due reminders not yet announced in this session; marks them as fired.
  List<IptvReminder> takeDueReminders(DateTime now) {
    final due = dueReminders(now)
        .where((reminder) => !_firedReminderKeys.contains(reminder.key))
        .toList(growable: false);
    for (final reminder in due) {
      _firedReminderKeys.add(reminder.key);
    }
    return due;
  }

  bool isReminderFired(IptvReminder reminder) =>
      _firedReminderKeys.contains(reminder.key);

  void resetFiredReminders() {
    _firedReminderKeys.clear();
  }

  IptvChannel? channelById(String channelId) {
    for (final channel in channels) {
      if (channel.id == channelId) return channel;
    }
    return null;
  }

  Future<void> toggleFavorite(String channelId) async {
    final id = channelId.trim();
    if (id.isEmpty) return;
    if (!favorites.add(id)) favorites.remove(id);
    notifyListeners();
    await _savePrefs();
  }

  Future<void> markPlayed(String channelId) async {
    final id = channelId.trim();
    if (id.isEmpty) return;
    recentIds.remove(id);
    recentIds.insert(0, id);
    if (recentIds.length > 10) recentIds = recentIds.take(10).toList();
    notifyListeners();
    await _savePrefs();
  }

  void setFavoritesOnly(bool value) {
    if (favoritesOnly == value) return;
    favoritesOnly = value;
    notifyListeners();
  }

  Future<void> init() {
    if (_initFuture != null) return _initFuture!;
    initialized = true;
    return _initFuture = _initInternal();
  }

  Future<void> _initInternal() async {
    await _loadPrefs();
    await load();
  }

  Future<void> load() async {
    final seq = ++_seq;
    if (!hub.settings.hasConnection) {
      channels = const [];
      loading = false;
      error = 'Сначала настройте подключение к Hub';
      notifyListeners();
      return;
    }
    loading = true;
    error = null;
    notifyListeners();
    try {
      final result = await api.fetchChannels(hub.settings);
      if (seq != _seq) return;
      channels = result;
    } on IptvApiException catch (e) {
      if (seq == _seq) error = e.message;
    } catch (e) {
      if (seq == _seq) error = 'Не удалось загрузить IPTV: $e';
    } finally {
      if (seq == _seq) {
        loading = false;
        notifyListeners();
      }
    }
  }

  void setGroup(String value) {
    if (selectedGroup == value) return;
    selectedGroup = value;
    notifyListeners();
  }

  void setQuery(String value) {
    if (query == value) return;
    query = value;
    notifyListeners();
  }

  /// Builds a playback request: live playback uses all mirrors in priority
  /// order (failover), catch-up playback uses the archive template URL.
  PlaybackRequest buildPlaybackRequest(
    IptvChannel channel, {
    IptvProgram? catchupProgram,
  }) {
    final sources = <PlayableSource>[];
    String title = channel.name;
    if (catchupProgram != null) {
      final archiveUrl = channel.catchupUrlFor(catchupProgram);
      if (archiveUrl != null) {
        title = '${channel.name} — ${catchupProgram.title}';
        sources.add(
          PlayableSource(
            sourceId: 'iptv:${channel.id}:archive',
            providerName: 'Архив',
            sourceType: 'iptv',
            title: '$title (архив)',
            quality: 'IPTV',
            playUrl: archiveUrl,
          ),
        );
      }
    }
    if (sources.isEmpty) {
      for (var i = 0; i < channel.streams.length; i++) {
        final mirror = channel.streams[i];
        sources.add(
          PlayableSource(
            sourceId: 'iptv:${channel.id}:$i',
            providerName: mirror.source.trim().isEmpty
                ? 'IPTV'
                : mirror.source.trim(),
            sourceType: 'iptv',
            title: '${channel.name} (зеркало ${i + 1})',
            quality: 'IPTV',
            playUrl: mirror.url,
            headers: mirror.headers,
          ),
        );
      }
    }
    return PlaybackRequest(
      card: MediaCard(
        id: 'iptv:${channel.id}',
        mediaType: 'iptv',
        category: 'iptv',
        title: title,
        posterUrl: channel.logo,
      ),
      sources: sources,
      saveHistory: false,
      autoLocalize: false,
    );
  }
}
