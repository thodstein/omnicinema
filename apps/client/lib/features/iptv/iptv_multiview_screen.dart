import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../ui/design_tokens.dart';
import '../../ui/theme.dart';
import '../player/playback_backend.dart';
import '../player/player_controller.dart';
import 'iptv_controller.dart';
import 'iptv_models.dart';

/// IPTV Multiview 2×2: up to four live channels at once with one audible pane.
///
/// Adapted from `donors/debrify/lib/features/iptv_multiview/presentation/`
/// and `donors/tiwee/lib/presentation/screens/multi_screen/`
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class IptvMultiviewScreen extends StatefulWidget {
  const IptvMultiviewScreen({
    super.key,
    required this.controller,
    required this.backendFactory,
    required this.onPlay,
    this.initialChannels,
    this.maxPanes = 4,
  });

  final IptvController controller;
  final PlaybackBackendFactory backendFactory;
  final Future<void> Function(PlaybackRequest request) onPlay;

  /// Channels preloaded into panes (favorites are passed by the IPTV screen).
  final List<IptvChannel>? initialChannels;

  /// Number of panes in the grid (default 4, clamped to 1..4).
  final int maxPanes;

  @override
  State<IptvMultiviewScreen> createState() => _IptvMultiviewScreenState();
}

class _MultiviewPane {
  IptvChannel? channel;
  PlaybackBackend? backend;
  bool loading = false;
  String? error;
  int generation = 0;
}

class _IptvMultiviewScreenState extends State<IptvMultiviewScreen> {
  late final List<_MultiviewPane> _panes;
  int _activeIndex = 0;
  bool _busy = false;

  int get _paneCount =>
      widget.maxPanes < 1 ? 1 : (widget.maxPanes > 4 ? 4 : widget.maxPanes);

  @override
  void initState() {
    super.initState();
    _panes = List<_MultiviewPane>.generate(
      _paneCount,
      (_) => _MultiviewPane(),
      growable: false,
    );
    final initial = widget.initialChannels ?? const <IptvChannel>[];
    var assigned = 0;
    for (final channel in initial) {
      if (assigned >= _panes.length) break;
      _panes[assigned].channel = channel;
      assigned++;
    }
    final firstWithChannel = _panes.indexWhere((p) => p.channel != null);
    _activeIndex = firstWithChannel >= 0 ? firstWithChannel : 0;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      for (var i = 0; i < _panes.length; i++) {
        if (_panes[i].channel != null) {
          unawaited(_openPane(i));
        }
      }
    });
  }

  @override
  void dispose() {
    for (final pane in _panes) {
      pane.generation++;
      final backend = pane.backend;
      pane.backend = null;
      if (backend != null) {
        unawaited(_safeClose(backend));
      }
    }
    super.dispose();
  }

  Future<void> _safeClose(PlaybackBackend backend) async {
    try {
      await backend.close();
    } catch (_) {
      // Closing a failed player is best-effort.
    }
  }

  Future<void> _disposeBackend(_MultiviewPane pane) async {
    final backend = pane.backend;
    pane.backend = null;
    if (backend == null) return;
    await _safeClose(backend);
  }

  Future<void> _disposeAllBackends() async {
    for (final pane in _panes) {
      pane.generation++;
      pane.loading = false;
      await _disposeBackend(pane);
    }
  }

  String _paneError(Object error) {
    if (error is StateError &&
        error.message == 'У канала нет воспроизводимых зеркал') {
      return error.message;
    }
    return 'Не удалось открыть канал';
  }

  Future<void> _openPane(int index) async {
    if (!mounted) return;
    final pane = _panes[index];
    final channel = pane.channel;
    if (channel == null) return;
    final generation = ++pane.generation;
    await _disposeBackend(pane);
    if (!mounted || generation != pane.generation) return;

    pane.loading = true;
    pane.error = null;
    if (mounted) setState(() {});

    String url;
    Map<String, String> headers = const <String, String>{};
    try {
      PlaybackRequest? request;
      if (channel.hasPlayableMirror) {
        request = widget.controller.buildPlaybackRequest(channel);
      } else if (channel.isAceStream) {
        request = await widget.controller.startAceStreamPlayback(channel);
        if (!mounted || generation != pane.generation) return;
        if (request == null) {
          pane.loading = false;
          pane.error =
              widget.controller.aceStreamError ??
              IptvController.aceStreamFallbackMessage;
          if (mounted) setState(() {});
          return;
        }
      } else {
        throw StateError('У канала нет воспроизводимых зеркал');
      }
      if (request.sources.isEmpty) {
        throw StateError('У канала нет воспроизводимых зеркал');
      }
      final source = request.sources.first;
      url = source.playUrl;
      headers = source.headers;
    } catch (error) {
      pane.loading = false;
      pane.error = _paneError(error);
      if (mounted) setState(() {});
      return;
    }

    PlaybackBackend backend;
    try {
      backend = widget.backendFactory();
    } catch (_) {
      pane.loading = false;
      pane.error = 'Не удалось создать плеер';
      if (mounted) setState(() {});
      return;
    }
    pane.backend = backend;
    pane.loading = true;
    pane.error = null;
    if (mounted) setState(() {});

    try {
      await backend.open(
        url,
        headers: headers.isEmpty ? null : headers,
        title: channel.name,
      );
      if (!mounted || generation != pane.generation) {
        await _safeClose(backend);
        return;
      }
      pane.loading = false;
      if (mounted) setState(() {});
      await _applyVolumes();
    } catch (error) {
      if (generation != pane.generation) {
        await _safeClose(backend);
        return;
      }
      pane.loading = false;
      pane.error = _paneError(error);
      pane.backend = null;
      await _safeClose(backend);
      if (mounted) setState(() {});
    }
  }

  Future<void> _applyVolumes() async {
    for (var i = 0; i < _panes.length; i++) {
      final backend = _panes[i].backend;
      if (backend == null) continue;
      try {
        await backend.setVolume(i == _activeIndex ? 100 : 0);
      } catch (_) {
        // Volume is best-effort when a pane failed to open.
      }
    }
  }

  Future<void> _setActive(int index) async {
    if (index < 0 || index >= _panes.length) return;
    if (_panes[index].channel == null) return;
    if (_activeIndex != index) {
      setState(() => _activeIndex = index);
    }
    await _applyVolumes();
  }

  Future<void> _pickChannel(int index) async {
    final channel = await showModalBottomSheet<IptvChannel>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (_) => _MultiviewChannelPicker(controller: widget.controller),
    );
    if (channel == null || !mounted) return;
    await _assignChannel(index, channel);
  }

  Future<void> _assignChannel(int index, IptvChannel channel) async {
    final pane = _panes[index];
    pane.generation++;
    await _disposeBackend(pane);
    if (!mounted) return;
    setState(() {
      pane.channel = channel;
      pane.loading = true;
      pane.error = null;
      _activeIndex = index;
    });
    await _openPane(index);
  }

  Future<void> _closePane(int index) async {
    final pane = _panes[index];
    pane.generation++;
    await _disposeBackend(pane);
    if (!mounted) return;
    setState(() {
      pane.channel = null;
      pane.loading = false;
      pane.error = null;
      if (_activeIndex == index || _panes[_activeIndex].channel == null) {
        final next = _panes.indexWhere((p) => p.channel != null);
        if (next >= 0) _activeIndex = next;
      }
    });
    await _applyVolumes();
  }

  Future<void> _openFullscreen(int index) async {
    if (_busy) return;
    final channel = _panes[index].channel;
    if (channel == null) return;
    PlaybackRequest? request;
    if (channel.hasPlayableMirror) {
      request = widget.controller.buildPlaybackRequest(channel);
    } else if (channel.isAceStream) {
      _busy = true;
      request = await widget.controller.startAceStreamPlayback(channel);
      if (!mounted) {
        _busy = false;
        return;
      }
      if (request == null) {
        _busy = false;
        _snack(
          widget.controller.aceStreamError ??
              IptvController.aceStreamFallbackMessage,
        );
        return;
      }
    }
    if (request == null || request.sources.isEmpty) {
      _snack('У канала нет воспроизводимых зеркал');
      return;
    }
    _busy = true;
    await _disposeAllBackends();
    if (!mounted) {
      _busy = false;
      return;
    }
    unawaited(widget.controller.markPlayed(channel.id));
    final navigator = Navigator.of(context);
    if (navigator.canPop()) navigator.pop();
    _busy = false;
    await widget.onPlay(request);
  }

  int get _firstEmptyIndex => _panes.indexWhere((p) => p.channel == null);

  void _snack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final count = _panes.where((p) => p.channel != null).length;
    final emptyIndex = _firstEmptyIndex;
    return Scaffold(
      body: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(12, 8, 12, 0),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Icon(
                        Icons.grid_view_rounded,
                        size: 22,
                        color: scheme.primary,
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          'Мультиэкран 2×2',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleLarge,
                        ),
                      ),
                      const SizedBox(width: 8),
                      Text(
                        'Каналов: $count из ${_panes.length}',
                        style: theme.textTheme.labelMedium?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      FilledButton.tonalIcon(
                        key: const ValueKey('multiview-add-button'),
                        onPressed: emptyIndex < 0
                            ? null
                            : () => unawaited(_pickChannel(emptyIndex)),
                        icon: const Icon(Icons.add_rounded, size: 18),
                        label: const Text('Добавить канал'),
                      ),
                      OutlinedButton(
                        key: const ValueKey('multiview-exit-button'),
                        onPressed: () => Navigator.of(context).maybePop(),
                        child: const Text('Закрыть'),
                      ),
                    ],
                  ),
                ],
              ),
            ),
            const SizedBox(height: 8),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.all(8),
                child: _buildGrid(context),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildGrid(BuildContext context) {
    final rows = (_panes.length / 2).ceil();
    return Column(
      children: [
        for (var row = 0; row < rows; row++)
          Expanded(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (var col = 0; col < 2; col++)
                  Expanded(
                    child: Padding(
                      padding: const EdgeInsets.all(4),
                      child: (row * 2 + col) < _panes.length
                          ? _buildPane(context, row * 2 + col)
                          : const SizedBox.shrink(),
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }

  Widget _buildPane(BuildContext context, int index) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final palette = OmniTheme.paletteOf(context);
    final pane = _panes[index];
    final active = _activeIndex == index;
    final channel = pane.channel;
    final backend = pane.backend;

    Widget content;
    if (channel == null) {
      content = InkWell(
        key: ValueKey('multiview-pane-$index'),
        onTap: () => unawaited(_pickChannel(index)),
        child: Center(
          child: Padding(
            padding: const EdgeInsets.all(8),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(
                  Icons.add_circle_outline_rounded,
                  size: 32,
                  color: scheme.primary,
                ),
                const SizedBox(height: 6),
                Text(
                  'Выберите канал',
                  textAlign: TextAlign.center,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
        ),
      );
    } else {
      content = Stack(
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            child: ColoredBox(
              color: Colors.black,
              child: backend == null
                  ? const SizedBox.shrink()
                  : IgnorePointer(child: backend.buildVideoSurface(context)),
            ),
          ),
          Positioned.fill(
            child: Material(
              color: Colors.transparent,
              child: InkWell(
                key: ValueKey('multiview-tap-$index'),
                onTap: () => unawaited(_setActive(index)),
                splashColor: Colors.transparent,
                highlightColor: Colors.transparent,
              ),
            ),
          ),
          if (pane.loading)
            const Center(
              child: SizedBox(
                width: 28,
                height: 28,
                child: CircularProgressIndicator(strokeWidth: 2.5),
              ),
            ),
          if (pane.error != null && !pane.loading)
            Positioned.fill(
              child: Material(
                color: Colors.black.withValues(alpha: 0.72),
                child: Center(
                  child: SingleChildScrollView(
                    padding: const EdgeInsets.all(8),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.error_outline_rounded,
                          color: scheme.error,
                          size: 26,
                        ),
                        const SizedBox(height: 4),
                        Text(
                          pane.error!,
                          textAlign: TextAlign.center,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: Colors.white,
                          ),
                        ),
                        const SizedBox(height: 8),
                        FilledButton(
                          key: ValueKey('multiview-retry-$index'),
                          style: FilledButton.styleFrom(
                            minimumSize: const Size(48, 34),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 12,
                              vertical: 6,
                            ),
                            textStyle: theme.textTheme.labelSmall,
                          ),
                          onPressed: () => unawaited(_openPane(index)),
                          child: const Text('Повторить'),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          Positioned(
            left: 2,
            right: 2,
            top: 2,
            child: Row(
              children: [
                if (active)
                  Padding(
                    padding: const EdgeInsets.only(left: 4, right: 2),
                    child: Icon(
                      Icons.volume_up_rounded,
                      size: 14,
                      color: scheme.tertiary,
                    ),
                  ),
                Expanded(
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 4),
                    child: Text(
                      channel.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: Colors.white,
                        fontWeight: FontWeight.w700,
                        shadows: const <Shadow>[
                          Shadow(color: Colors.black87, blurRadius: 4),
                        ],
                      ),
                    ),
                  ),
                ),
                _paneButton(
                  key: ValueKey('multiview-fullscreen-$index'),
                  icon: Icons.fullscreen_rounded,
                  tooltip: 'На весь экран',
                  onPressed: () => unawaited(_openFullscreen(index)),
                ),
                _paneButton(
                  key: ValueKey('multiview-close-$index'),
                  icon: Icons.close_rounded,
                  tooltip: 'Закрыть канал',
                  onPressed: () => unawaited(_closePane(index)),
                ),
              ],
            ),
          ),
        ],
      );
    }

    return AnimatedContainer(
      duration: OmniMotion.fast,
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(OmniRadii.control),
        border: Border.all(
          color: channel == null
              ? palette.glassBorder
              : (active ? scheme.primary : palette.glassBorder),
          width: active && channel != null ? 2.5 : 1,
        ),
        boxShadow: active && channel != null
            ? OmniTheme.focusGlow(palette, blurRadius: 12)
            : null,
      ),
      clipBehavior: Clip.antiAlias,
      child: content,
    );
  }

  Widget _paneButton({
    required Key key,
    required IconData icon,
    required String tooltip,
    required VoidCallback onPressed,
  }) {
    return IconButton(
      key: key,
      tooltip: tooltip,
      onPressed: onPressed,
      icon: Icon(icon, size: 18),
      style: IconButton.styleFrom(
        foregroundColor: Colors.white,
        backgroundColor: Colors.black.withValues(alpha: 0.45),
        hoverColor: Colors.white.withValues(alpha: 0.18),
        minimumSize: const Size(34, 34),
        padding: EdgeInsets.zero,
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        visualDensity: VisualDensity.compact,
      ),
    );
  }
}

class _MultiviewChannelPicker extends StatefulWidget {
  const _MultiviewChannelPicker({required this.controller});

  final IptvController controller;

  @override
  State<_MultiviewChannelPicker> createState() =>
      _MultiviewChannelPickerState();
}

class _MultiviewChannelPickerState extends State<_MultiviewChannelPicker> {
  final TextEditingController _search = TextEditingController();
  String _query = '';

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final query = _query.trim().toLowerCase();
    final channels = widget.controller.channels
        .where((channel) {
          if (query.isEmpty) return true;
          if (channel.name.toLowerCase().contains(query)) return true;
          if (channel.group.toLowerCase().contains(query)) return true;
          final current = channel.currentProgram;
          if (current != null && current.title.toLowerCase().contains(query)) {
            return true;
          }
          return false;
        })
        .toList(growable: false);
    final screenHeight = MediaQuery.sizeOf(context).height;
    final insets = MediaQuery.viewInsetsOf(context).bottom;
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(bottom: insets),
        child: SizedBox(
          height: screenHeight * 0.72,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('Выберите канал', style: theme.textTheme.titleLarge),
                    const SizedBox(height: 8),
                    TextField(
                      key: const ValueKey('multiview-picker-search'),
                      controller: _search,
                      onChanged: (value) => setState(() => _query = value),
                      decoration: const InputDecoration(
                        hintText: 'Поиск канала…',
                        prefixIcon: Icon(Icons.search),
                        isDense: true,
                      ),
                    ),
                  ],
                ),
              ),
              Expanded(
                child: channels.isEmpty
                    ? Center(
                        child: Text(
                          'Каналы не найдены',
                          style: theme.textTheme.bodyMedium,
                        ),
                      )
                    : ListView.builder(
                        padding: const EdgeInsets.fromLTRB(8, 0, 8, 16),
                        itemCount: channels.length,
                        itemBuilder: (context, index) {
                          final channel = channels[index];
                          final subtitle =
                              channel.currentProgram?.title ?? channel.group;
                          return ListTile(
                            key: ValueKey('multiview-pick-${channel.id}'),
                            leading: const Icon(Icons.live_tv_rounded),
                            title: Text(
                              channel.name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: subtitle.trim().isEmpty
                                ? null
                                : Text(
                                    subtitle,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                            onTap: () => Navigator.of(context).pop(channel),
                          );
                        },
                      ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
