import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../ambient_background.dart';
import '../design_tokens.dart';
import '../media_widgets.dart';
import '../omni_components.dart';
import '../theme.dart';

/// Stream resolution states and the compact list of resolved stream options.
///
/// Options that share provider, voice studio and title are grouped into one
/// card; qualities inside a group are switched with chips or D-Pad left/right
/// instead of rendering one full card per option.
///
/// Above the cards a horizontally scrollable filter row narrows the list:
/// «Все», «4K», «1080p», «HDR/DV», «С сидами», «RU озвучка». Only filters
/// with at least one matching option are shown; the selection lives in this
/// widget and resets to «Все» when the resolved stream list changes.
///
/// Адаптировано из moonfin
/// `lib/ui/screens/detail/item_detail/detail_action_buttons.dart` (action row
/// pattern) and `lib/ui/screens/detail/nouveau/nouveau_episodes_section.dart`
/// (loading/empty section states) (docs/11_OPEN_SOURCE_DONORS.md §10).
class MediaDetailStreamsSection extends StatefulWidget {
  const MediaDetailStreamsSection({
    super.key,
    required this.streams,
    required this.resolving,
    required this.error,
    required this.onRetry,
    required this.onPlay,
    required this.onDownload,
    required this.onCopy,
    required this.downloadsAvailable,
    this.filter = 'all',
    this.onFilterChanged,
    this.playBusy = false,
    this.compact = false,
    this.largeCards = false,
    this.topUpPending = false,
  });

  final List<StreamOption> streams;
  final bool resolving;
  final String? error;

  /// Initial / externally controlled filter id; the widget keeps local state
  /// afterwards and resets it to `all` whenever [streams] changes.
  final String filter;

  /// Optional callback notifying a controlling parent (MediaDetailScreen)
  /// about filter changes. Legacy source-type chips (`torrent`, `online`) are
  /// rendered only for such controlled callers so existing behaviour is kept.
  final ValueChanged<String>? onFilterChanged;
  final VoidCallback onRetry;
  final ValueChanged<int> onPlay;
  final ValueChanged<int> onDownload;
  final ValueChanged<int> onCopy;
  final bool downloadsAvailable;
  final bool playBusy;
  final bool compact;
  final bool largeCards;

  /// True while the controller tops up a partial resolve: the Hub hit its
  /// deadline and slow sources (Rezka's community proxy) are still warming.
  final bool topUpPending;

  /// New hero/spec filters, in display order.
  static const List<(String, String)> filterSpecs = <(String, String)>[
    ('all', 'Все'),
    ('uhd', '4K'),
    ('1080p', '1080p'),
    ('hdr', 'HDR/DV'),
    ('seeded', 'С сидами'),
    ('ru', 'RU озвучка'),
  ];

  /// Legacy source-type filters kept for the controlled filter API.
  static const List<(String, String)> legacyFilterSpecs = <(String, String)>[
    ('torrent', 'Торренты'),
    ('online', 'Онлайн'),
  ];

  static const Set<String> _knownFilters = <String>{
    'all',
    'uhd',
    '1080p',
    'hdr',
    'seeded',
    'ru',
    'torrent',
    'online',
  };

  /// Predicate of a single filter id (documented per chip):
  ///
  /// - `all` — every option;
  /// - `uhd` («4K») — quality contains `4K` (also `2160`/`UHD` aliases), so
  ///   `4K`, `4K_HDR` and `4K_DV` match;
  /// - `1080p` — quality contains `1080`;
  /// - `hdr` («HDR/DV») — quality mentions HDR (`HDR`, `HDR10`, `HDR10+`) or
  ///   Dolby Vision (`DV` token, `DoVi`, `Dolby Vision`);
  /// - `seeded` («С сидами») — online (non-torrent) options always count as
  ///   instantly available; torrents require `seeders >= 5`;
  /// - `ru` («RU озвучка») — Russian voice studio or Russian subtitles
  ///   (`hasRuVoice || hasRuSubs`);
  /// - `torrent` / `online` — legacy BitTorrent / direct HTTP-HLS filters.
  static bool matchesFilter(StreamOption option, String filter) {
    switch (filter) {
      case 'ru':
        return option.hasRuVoice || option.hasRuSubs;
      case 'torrent':
        return option.isTorrent;
      case 'online':
        return !option.isTorrent;
      case 'uhd':
        return _isUhdQuality(option.quality);
      case '1080p':
        return _is1080Quality(option.quality);
      case 'hdr':
        return _isHdrQuality(option.quality);
      case 'seeded':
        return !option.isTorrent || (option.seeders ?? 0) >= 5;
      default:
        return true;
    }
  }

  /// Indices of [streams] matching the active [filter].
  ///
  /// `all` keeps every stream; `ru` keeps streams with Russian subtitles or
  /// voice; `torrent` keeps BitTorrent options; `online` keeps direct HTTP/HLS;
  /// `uhd`/`1080p`/`hdr`/`seeded` implement the quality/HDR/seed filters.
  static List<int> visibleIndices(List<StreamOption> streams, String filter) {
    final indices = <int>[];
    for (var i = 0; i < streams.length; i++) {
      if (matchesFilter(streams[i], filter)) indices.add(i);
    }
    return indices;
  }

  static String _normalizeQuality(String quality) =>
      quality.trim().toLowerCase();

  static bool _isUhdQuality(String quality) {
    final q = _normalizeQuality(quality);
    return q.contains('4k') || q.contains('2160') || q == 'uhd';
  }

  static bool _is1080Quality(String quality) =>
      _normalizeQuality(quality).contains('1080');

  static bool _isHdrQuality(String quality) {
    final q = _normalizeQuality(quality);
    if (q.contains('hdr') || q.contains('dovi') || q.contains('dolby vision')) {
      return true;
    }
    // `DV` must be a whole token so labels like "SDV" or "AVC" don't match.
    return q
        .split(RegExp(r'[^a-z0-9+]+'))
        .where((token) => token.isNotEmpty)
        .any((token) => token == 'dv');
  }

  /// Maximum number of grouped stream cards rendered at once.
  static const int _maxGroups = 30;

  static List<_StreamGroup> _groupVisible(
    List<StreamOption> streams,
    List<int> visible,
  ) {
    final byKey = <String, _StreamGroup>{};
    final groups = <_StreamGroup>[];
    for (final index in visible) {
      final key = _streamGroupKey(streams[index]);
      final existing = byKey[key];
      if (existing != null) {
        existing.indices.add(index);
      } else {
        final group = _StreamGroup(key: key, indices: <int>[index]);
        byKey[key] = group;
        groups.add(group);
      }
    }
    return groups;
  }

  @override
  State<MediaDetailStreamsSection> createState() =>
      _MediaDetailStreamsSectionState();
}

class _MediaDetailStreamsSectionState extends State<MediaDetailStreamsSection> {
  final Map<String, FocusNode> _filterFocusNodes = <String, FocusNode>{};
  String _activeFilter = 'all';

  @override
  void initState() {
    super.initState();
    _activeFilter = _normalizeFilter(widget.filter);
  }

  @override
  void didUpdateWidget(covariant MediaDetailStreamsSection oldWidget) {
    super.didUpdateWidget(oldWidget);
    final streamsChanged = !identical(oldWidget.streams, widget.streams);
    String? next;
    if (streamsChanged) {
      // A new resolve / another card always starts from the full list.
      next = 'all';
    } else if (oldWidget.filter != widget.filter) {
      next = _normalizeFilter(widget.filter);
    }
    if (next != null && next != _activeFilter) {
      _activeFilter = next;
      if (streamsChanged && widget.filter != 'all') {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted) return;
          if (widget.filter != 'all') widget.onFilterChanged?.call('all');
        });
      }
    }
  }

  @override
  void dispose() {
    for (final node in _filterFocusNodes.values) {
      node.dispose();
    }
    super.dispose();
  }

  static String _normalizeFilter(String raw) {
    final value = raw.trim();
    return MediaDetailStreamsSection._knownFilters.contains(value)
        ? value
        : 'all';
  }

  FocusNode _filterNode(String id) => _filterFocusNodes.putIfAbsent(
    id,
    () => FocusNode(debugLabel: 'stream-filter-$id'),
  );

  bool get _legacyFiltersEnabled =>
      widget.onFilterChanged != null || widget.filter != 'all';

  List<(String, String)> _visibleFilters(List<StreamOption> streams) {
    final specs = <(String, String)>[];
    for (final spec in MediaDetailStreamsSection.filterSpecs) {
      if (spec.$1 == 'all' ||
          streams.any(
            (option) =>
                MediaDetailStreamsSection.matchesFilter(option, spec.$1),
          )) {
        specs.add(spec);
      }
    }
    if (_legacyFiltersEnabled) {
      for (final spec in MediaDetailStreamsSection.legacyFilterSpecs) {
        if (streams.any(
          (option) => MediaDetailStreamsSection.matchesFilter(option, spec.$1),
        )) {
          specs.add(spec);
        }
      }
    }
    return specs;
  }

  void _selectFilter(String id) {
    if (!MediaDetailStreamsSection._knownFilters.contains(id)) return;
    if (id == _activeFilter) return;
    setState(() => _activeFilter = id);
    widget.onFilterChanged?.call(id);
  }

  void _focusFilter(String id) {
    final node = _filterNode(id);
    if (node.canRequestFocus) node.requestFocus();
    final context = node.context;
    if (context != null) {
      unawaited(
        Scrollable.ensureVisible(
          context,
          alignment: 0.5,
          duration: const Duration(milliseconds: 120),
          curve: Curves.easeOut,
        ),
      );
    }
  }

  KeyEventResult _onFilterKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final left = event.logicalKey == LogicalKeyboardKey.arrowLeft;
    final right = event.logicalKey == LogicalKeyboardKey.arrowRight;
    if (!left && !right) return KeyEventResult.ignored;
    final specs = _visibleFilters(widget.streams);
    if (specs.length <= 1) return KeyEventResult.ignored;
    final focused = FocusManager.instance.primaryFocus;
    var current = -1;
    for (var i = 0; i < specs.length; i++) {
      if (identical(_filterNode(specs[i].$1), focused)) {
        current = i;
        break;
      }
    }
    if (current < 0) return KeyEventResult.ignored;
    final delta = right ? 1 : -1;
    final next = (current + delta + specs.length) % specs.length;
    _focusFilter(specs[next].$1);
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final section = widget;
    if (section.resolving) {
      return Padding(
        key: const ValueKey<String>('detail-streams-resolving'),
        padding: const EdgeInsets.symmetric(vertical: 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            const LinearProgressIndicator(minHeight: 3),
            const SizedBox(height: 10),
            Row(
              children: <Widget>[
                Icon(
                  Icons.radar_rounded,
                  size: 18,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    'Подбор потоков…',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              ],
            ),
          ],
        ),
      );
    }
    if (section.error != null) {
      return Padding(
        padding: const EdgeInsets.only(bottom: 4),
        child: OmniGlassPanel(
          radius: OmniRadii.panel,
          padding: const EdgeInsets.all(14),
          borderColor: scheme.error.withValues(alpha: 0.42),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Padding(
                    padding: const EdgeInsets.only(top: 1),
                    child: Icon(
                      Icons.error_outline_rounded,
                      size: 20,
                      color: scheme.error,
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      section.error!,
                      key: const ValueKey<String>('detail-streams-error'),
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: scheme.onSurface,
                        height: 1.35,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerLeft,
                child: OutlinedButton.icon(
                  key: const ValueKey<String>('detail-streams-retry-button'),
                  onPressed: section.onRetry,
                  icon: const Icon(Icons.refresh, size: 18),
                  label: const Text('Повторить'),
                ),
              ),
            ],
          ),
        ),
      );
    }
    if (section.streams.isEmpty) {
      return OmniEmptyState(
        key: const ValueKey<String>('detail-streams-empty'),
        icon: Icons.stream_outlined,
        title: 'Потоки не найдены',
        subtitle:
            'Можно сгенерировать русские субтитры или озвучку по субтитрам '
            'либо выбрать другую серию.',
      );
    }
    final streams = section.streams;
    final visible = MediaDetailStreamsSection.visibleIndices(
      streams,
      _activeFilter,
    );
    final groups = MediaDetailStreamsSection._groupVisible(
      streams,
      visible,
    ).take(MediaDetailStreamsSection._maxGroups).toList();
    final filterSpecs = streams.length > 1
        ? _visibleFilters(streams)
        : const <(String, String)>[];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        if (filterSpecs.isNotEmpty) ...<Widget>[
          Text(
            'Потоков: ${visible.length}',
            key: const ValueKey<String>('detail-streams-count'),
            style: theme.textTheme.labelMedium?.copyWith(
              color: scheme.onSurfaceVariant,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 6),
          Focus(
            canRequestFocus: false,
            skipTraversal: true,
            onKeyEvent: _onFilterKeyEvent,
            child: SingleChildScrollView(
              key: const ValueKey<String>('detail-streams-filters'),
              scrollDirection: Axis.horizontal,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  for (final entry in filterSpecs)
                    Padding(
                      padding: const EdgeInsets.only(right: 6),
                      child: ChoiceChip(
                        key: ValueKey<String>('stream-filter-${entry.$1}'),
                        focusNode: _filterNode(entry.$1),
                        label: Text(entry.$2),
                        selected: _activeFilter == entry.$1,
                        showCheckmark: false,
                        selectedColor: scheme.primary.withValues(alpha: 0.28),
                        side: BorderSide(
                          color: _activeFilter == entry.$1
                              ? scheme.primary
                              : scheme.outlineVariant.withValues(alpha: 0.55),
                        ),
                        labelStyle: theme.textTheme.labelMedium?.copyWith(
                          color: _activeFilter == entry.$1
                              ? scheme.onSurface
                              : scheme.onSurfaceVariant,
                          fontWeight: _activeFilter == entry.$1
                              ? FontWeight.w700
                              : FontWeight.w500,
                        ),
                        onSelected: (_) => _selectFilter(entry.$1),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
        ],
        if (section.topUpPending)
          Padding(
            key: const ValueKey<String>('detail-streams-topup'),
            padding: const EdgeInsets.only(bottom: 8),
            child: Row(
              children: <Widget>[
                Icon(
                  Icons.hourglass_bottom_rounded,
                  size: 14,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    'Догружаем медленные источники…',
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              ],
            ),
          ),
        if (groups.isEmpty)
          Padding(
            key: const ValueKey<String>('detail-streams-filter-empty'),
            padding: const EdgeInsets.symmetric(vertical: 10),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Icon(
                  Icons.filter_alt_off_rounded,
                  size: 28,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(height: 6),
                Text(
                  'Нет потоков под фильтр',
                  textAlign: TextAlign.center,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onSurface,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  'Выберите другой фильтр или сбросьте его на «Все».',
                  textAlign: TextAlign.center,
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                if (_activeFilter != 'all') ...<Widget>[
                  const SizedBox(height: 4),
                  TextButton(
                    key: const ValueKey<String>('stream-filter-reset'),
                    onPressed: () => _selectFilter('all'),
                    child: const Text('Показать все потоки'),
                  ),
                ],
              ],
            ),
          )
        else
          for (var i = 0; i < groups.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: KeyedSubtree(
                key: ValueKey<String>('stream-group-$i'),
                child: _StreamGroupCard(
                  key: ValueKey<String>('stream-card-${groups[i].key}'),
                  groupIndex: i,
                  streams: streams,
                  indices: groups[i].indices,
                  busy: section.resolving || section.playBusy,
                  downloadsAvailable: section.downloadsAvailable,
                  onPlay: section.onPlay,
                  onDownload: section.onDownload,
                  onCopy: section.onCopy,
                  compact: section.compact,
                  largeCards: section.largeCards,
                ),
              ),
            ),
      ],
    );
  }
}

/// Local playability check mirroring `PlayableSource.canPlay` without
/// depending on the player feature layer.
class PlayableSourceView {
  PlayableSourceView._();

  static bool _isDirectAddress(String raw) {
    final lower = raw.trim().toLowerCase();
    return lower.startsWith('http://') ||
        lower.startsWith('https://') ||
        lower.startsWith('udp://') ||
        lower.startsWith('rtp://');
  }

  static bool canPlay(StreamOption option) {
    if (option.isTorrent) {
      return option.magnetUri?.trim().isNotEmpty ?? false;
    }
    if (_isDirectAddress(option.playUrl)) return true;
    return option.fallbackUrls.any(_isDirectAddress);
  }
}

String _streamGroupKey(StreamOption option) {
  final provider = option.providerName.trim().toLowerCase();
  final voice = (option.voiceStudio ?? '').trim().toLowerCase();
  final title = option.title.trim().toLowerCase();
  return '$provider\u0000$voice\u0000$title';
}

String _normalizeQuality(String quality) => quality.trim().toLowerCase();

/// Ranks quality labels for descending sorting: 4K, 1440p, 1080p, 720p, SD.
int _qualityRank(String quality) {
  final q = _normalizeQuality(quality);
  if (q.contains('4k') || q.contains('2160') || q == 'uhd') return 5;
  if (q.contains('1440') || q.contains('2k') || q.contains('qhd')) return 4;
  if (q.contains('1080') || q == 'fhd' || q == 'fullhd' || q == 'full hd') {
    return 3;
  }
  if (q.contains('720') || q == 'hd') return 2;
  if (q.contains('480') || q.contains('360')) return 1;
  return 0;
}

String _sizeLabel(int bytes) {
  if (bytes <= 0) return '';
  const gb = 1024 * 1024 * 1024;
  const mb = 1024 * 1024;
  if (bytes >= gb) return '${(bytes / gb).toStringAsFixed(2)} ГБ';
  return '${(bytes / mb).toStringAsFixed(0)} МБ';
}

class _StreamGroup {
  _StreamGroup({required this.key, required this.indices});

  final String key;
  final List<int> indices;
}

class _QualityChoice {
  const _QualityChoice({required this.key, required this.label});

  /// Normalized quality key used for matching and selection.
  final String key;

  /// Human readable quality label shown on the chip and in its value key.
  final String label;
}

class _StreamGroupCard extends StatefulWidget {
  const _StreamGroupCard({
    super.key,
    required this.groupIndex,
    required this.streams,
    required this.indices,
    required this.busy,
    required this.downloadsAvailable,
    required this.onPlay,
    required this.onDownload,
    required this.onCopy,
    required this.compact,
    required this.largeCards,
  });

  final int groupIndex;
  final List<StreamOption> streams;

  /// Indices into [streams] that belong to this group (source order).
  final List<int> indices;
  final bool busy;
  final bool downloadsAvailable;
  final ValueChanged<int> onPlay;
  final ValueChanged<int> onDownload;
  final ValueChanged<int> onCopy;
  final bool compact;
  final bool largeCards;

  @override
  State<_StreamGroupCard> createState() => _StreamGroupCardState();
}

class _StreamGroupCardState extends State<_StreamGroupCard> {
  final FocusNode _cardFocusNode = FocusNode(debugLabel: 'stream-group-card');
  final FocusNode _playFocusNode = FocusNode(debugLabel: 'stream-group-play');
  final Map<String, FocusNode> _qualityFocusNodes = <String, FocusNode>{};
  late int _selectedIndex;

  @override
  void initState() {
    super.initState();
    _selectedIndex = widget.indices.first;
  }

  @override
  void didUpdateWidget(covariant _StreamGroupCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.streams, widget.streams) ||
        !widget.indices.contains(_selectedIndex)) {
      _selectedIndex = widget.indices.first;
    }
  }

  @override
  void dispose() {
    _cardFocusNode.dispose();
    _playFocusNode.dispose();
    for (final node in _qualityFocusNodes.values) {
      node.dispose();
    }
    super.dispose();
  }

  FocusNode _qualityNode(String key) {
    return _qualityFocusNodes.putIfAbsent(
      key,
      () => FocusNode(debugLabel: 'stream-quality-$key'),
    );
  }

  List<_QualityChoice> _qualityChoices() {
    final byKey = <String, _QualityChoice>{};
    final order = <String>[];
    for (final index in widget.indices) {
      final raw = widget.streams[index].quality.trim();
      final key = _normalizeQuality(raw);
      if (byKey.containsKey(key)) continue;
      byKey[key] = _QualityChoice(
        key: key,
        label: raw.isEmpty ? 'Без качества' : raw,
      );
      order.add(key);
    }
    final positions = <String, int>{
      for (var i = 0; i < order.length; i++) order[i]: i,
    };
    final choices = <_QualityChoice>[for (final key in order) byKey[key]!];
    choices.sort((a, b) {
      final rank = _qualityRank(b.label).compareTo(_qualityRank(a.label));
      if (rank != 0) return rank;
      return positions[a.key]!.compareTo(positions[b.key]!);
    });
    return choices;
  }

  KeyEventResult _onKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      return _cycleQuality(-1)
          ? KeyEventResult.handled
          : KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight) {
      return _cycleQuality(1) ? KeyEventResult.handled : KeyEventResult.ignored;
    }
    return KeyEventResult.ignored;
  }

  bool _cycleQuality(int delta) {
    final choices = _qualityChoices();
    if (choices.length <= 1) return false;
    final currentKey = _normalizeQuality(
      widget.streams[_selectedIndex].quality,
    );
    final currentPos = choices.indexWhere((choice) => choice.key == currentKey);
    final start = currentPos < 0 ? 0 : currentPos;
    final next = (start + delta + choices.length) % choices.length;
    _selectQuality(choices[next].key);
    return true;
  }

  void _selectQuality(String qualityKey) {
    int? target;
    for (final index in widget.indices) {
      if (_normalizeQuality(widget.streams[index].quality) == qualityKey) {
        target = index;
        break;
      }
    }
    if (target == null) return;
    _applySelection(target);
  }

  void _applySelection(int target) {
    if (target == _selectedIndex) return;
    final focusedBefore = FocusManager.instance.primaryFocus;
    final hadCardFocus = _cardFocusNode.hasFocus;
    final focusedChip =
        focusedBefore != null &&
            _qualityFocusNodes.values.any(
              (node) => identical(node, focusedBefore),
            )
        ? focusedBefore
        : null;
    setState(() => _selectedIndex = target);
    if (!hadCardFocus) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (focusedChip != null) {
        if (!focusedChip.hasFocus && focusedChip.canRequestFocus) {
          focusedChip.requestFocus();
        }
        return;
      }
      final playCanFocus = _playFocusNode.canRequestFocus;
      if (playCanFocus) {
        _playFocusNode.requestFocus();
      } else if (_cardFocusNode.canRequestFocus) {
        _cardFocusNode.requestFocus();
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final option = widget.streams[_selectedIndex];
    final provider = option.providerName.trim();
    final quality = option.quality.trim();
    final title = option.title.trim().isEmpty
        ? option.sourceId
        : option.title.trim();
    final size = _sizeLabel(option.sizeBytes);
    final copyValue = (option.magnetUri?.trim().isNotEmpty ?? false)
        ? option.magnetUri!.trim()
        : option.playUrl.trim();
    final separator = widget.compact ? ' • ' : '  •  ';
    final subtitleParts = <String>[
      if (option.sourceType.trim().isNotEmpty) option.sourceType.trim(),
      if (option.seeders != null) 'сиды ${option.seeders}',
      if (size.isNotEmpty) size,
    ];
    final choices = _qualityChoices();
    final selectedQuality = _normalizeQuality(quality);
    final canPlay = PlayableSourceView.canPlay(option);
    return Focus(
      focusNode: _cardFocusNode,
      canRequestFocus: true,
      skipTraversal: true,
      includeSemantics: false,
      onKeyEvent: _onKeyEvent,
      child: OmniGlassPanel(
        radius: OmniRadii.control,
        padding: EdgeInsets.all(
          widget.compact ? 10 : (widget.largeCards ? 16 : 12),
        ),
        borderColor: scheme.outlineVariant.withValues(alpha: 0.42),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Expanded(
                  child: Wrap(
                    spacing: 6,
                    runSpacing: 4,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: <Widget>[
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 9,
                          vertical: 4,
                        ),
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topLeft,
                            end: Alignment.bottomRight,
                            colors: <Color>[
                              scheme.primary.withValues(alpha: 0.28),
                              scheme.secondary.withValues(alpha: 0.18),
                            ],
                          ),
                          borderRadius: BorderRadius.circular(OmniRadii.pill),
                          border: Border.all(
                            color: scheme.primary.withValues(alpha: 0.48),
                          ),
                        ),
                        child: Text(
                          provider.isEmpty ? 'Источник' : provider,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onSurface,
                            fontWeight: FontWeight.w800,
                            letterSpacing: 0.2,
                          ),
                        ),
                      ),
                      if (quality.isNotEmpty)
                        MetaBadge(
                          label: quality,
                          filled: true,
                          color: scheme.secondary,
                        ),
                    ],
                  ),
                ),
                if (option.healthScore > 0)
                  Padding(
                    padding: const EdgeInsets.only(left: 6, top: 2),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Icon(
                          Icons.favorite_rounded,
                          size: 12,
                          color: palette.ratingStar,
                        ),
                        const SizedBox(width: 3),
                        Text(
                          option.healthScore.toStringAsFixed(0),
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
            if (choices.length > 1) ...<Widget>[
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 4,
                children: <Widget>[
                  for (final choice in choices)
                    ChoiceChip(
                      key: ValueKey<String>(
                        'stream-quality-${widget.groupIndex}-${choice.label}',
                      ),
                      focusNode: _qualityNode(choice.key),
                      label: Text(choice.label),
                      selected: choice.key == selectedQuality,
                      onSelected: (_) => _selectQuality(choice.key),
                    ),
                ],
              ),
            ],
            const SizedBox(height: 8),
            Text(
              title,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodyMedium?.copyWith(
                fontWeight: FontWeight.w700,
                height: 1.3,
              ),
            ),
            const SizedBox(height: 6),
            Wrap(
              spacing: 6,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                if (subtitleParts.isNotEmpty)
                  Text(
                    subtitleParts.join(separator),
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                if (option.hasRuSubs)
                  MetaBadge(
                    label: 'RU субтитры',
                    icon: Icons.subtitles_outlined,
                    color: scheme.tertiary,
                    filled: true,
                  ),
                if (option.hasRuVoice)
                  MetaBadge(
                    label: option.voiceStudio!.trim(),
                    icon: Icons.record_voice_over_outlined,
                    color: scheme.tertiary,
                    filled: true,
                  ),
              ],
            ),
            const SizedBox(height: 8),
            Wrap(
              alignment: WrapAlignment.end,
              crossAxisAlignment: WrapCrossAlignment.center,
              spacing: 4,
              runSpacing: 4,
              children: <Widget>[
                if (widget.downloadsAvailable)
                  IconButton(
                    key: ValueKey<String>('stream-download-$_selectedIndex'),
                    tooltip: 'Скачать для офлайна',
                    onPressed: canPlay && !widget.busy
                        ? () => widget.onDownload(_selectedIndex)
                        : null,
                    icon: const Icon(
                      Icons.download_outlined,
                      size: OmniSizes.iconMd,
                    ),
                  ),
                if (copyValue.isNotEmpty)
                  IconButton(
                    key: ValueKey<String>('stream-copy-$_selectedIndex'),
                    tooltip: 'Копировать ссылку',
                    onPressed: () => widget.onCopy(_selectedIndex),
                    icon: const Icon(
                      Icons.copy_outlined,
                      size: OmniSizes.iconMd,
                    ),
                  ),
                const SizedBox(width: 4),
                FilledButton.icon(
                  key: ValueKey<String>('stream-play-$_selectedIndex'),
                  focusNode: _playFocusNode,
                  onPressed: canPlay && !widget.busy
                      ? () => widget.onPlay(_selectedIndex)
                      : null,
                  icon: const Icon(Icons.play_arrow_rounded, size: 18),
                  label: Text(canPlay ? 'Смотреть' : 'Нет ссылки'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
