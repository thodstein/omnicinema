import 'package:flutter/foundation.dart';

import '../../api/hub_models.dart';
import '../localization/localization_controller.dart';
import '../player/player_controller.dart';
import 'iptv_api.dart';
import 'iptv_models.dart';

/// State controller for IPTV channels, EPG grid data and playback requests.
class IptvController extends ChangeNotifier {
  IptvController({required this.api, required this.hub});

  final IptvApi api;
  final LocalizationController hub;

  List<IptvChannel> channels = const [];
  bool loading = false;
  bool initialized = false;
  String? error;
  String selectedGroup = '';
  String query = '';
  int _seq = 0;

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

  Future<void> init() async {
    if (initialized) return;
    initialized = true;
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
