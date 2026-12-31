import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../features/catalog/card_source.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';

/// Adaptive poster grid for a catalog shelf ("смотреть все") with local
/// genre filtering, search and sorting. Inspired by Stremio/Jellyfin
/// discover grids; works with touch, mouse and D-Pad focus traversal.
class CatalogBrowseScreen extends StatefulWidget {
  const CatalogBrowseScreen({
    super.key,
    required this.title,
    required this.items,
    required this.onOpenCard,
    this.largeCards = false,
  });

  final String title;
  final List<MediaCard> items;
  final ValueChanged<MediaCard> onOpenCard;
  final bool largeCards;

  @override
  State<CatalogBrowseScreen> createState() => _CatalogBrowseScreenState();
}

class _CatalogBrowseScreenState extends State<CatalogBrowseScreen> {
  String _genre = '';
  String _source = '';
  String _sort = 'rating';
  String _query = '';
  final _searchController = TextEditingController();
  final math.Random _random = math.Random();

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(covariant CatalogBrowseScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    // Category/shelf change resets the source filter.
    if (oldWidget.title != widget.title) {
      _source = '';
    } else if (!identical(oldWidget.items, widget.items) &&
        _source.isNotEmpty &&
        !_sources.any((source) => source.id == _source)) {
      _source = '';
    }
  }

  bool get _hasActiveFilters =>
      _query.trim().isNotEmpty || _genre.isNotEmpty || _source.isNotEmpty;

  String get _sourceLabel {
    for (final source in CardSource.all) {
      if (source.id == _source) return source.label;
    }
    return _source;
  }

  void _resetFilters() {
    _searchController.clear();
    setState(() {
      _query = '';
      _genre = '';
      _source = '';
    });
  }

  /// Opens a random title from the currently filtered list.
  void _openRandom(List<MediaCard> items) {
    if (items.isEmpty) return;
    widget.onOpenCard(items[_random.nextInt(items.length)]);
  }

  List<String> get _genres {
    final values = <String>{};
    for (final card in widget.items) {
      for (final genre in card.genres) {
        final clean = genre.trim();
        if (clean.isNotEmpty) values.add(clean);
      }
    }
    final list = values.toList()
      ..sort((a, b) => a.toLowerCase().compareTo(b.toLowerCase()));
    return list;
  }

  /// Sources actually present in the current shelf/gallery.
  List<CardSource> get _sources {
    final present = <String>{};
    for (final card in widget.items) {
      final source = CardSource.forId(card.id);
      if (source != null) present.add(source.id);
    }
    return CardSource.all
        .where((source) => present.contains(source.id))
        .toList(growable: false);
  }

  List<MediaCard> get _filtered {
    final q = _query.trim().toLowerCase();
    final list = widget.items.where((card) {
      if (_genre.isNotEmpty && !card.genres.contains(_genre)) return false;
      if (_source.isNotEmpty) {
        final source = CardSource.forId(card.id);
        if (source == null || source.id != _source) return false;
      }
      if (q.isEmpty) return true;
      return card.title.toLowerCase().contains(q) ||
          card.originalTitle.toLowerCase().contains(q);
    }).toList();
    int compare(MediaCard a, MediaCard b) {
      switch (_sort) {
        case 'year':
          final byYear = b.year.compareTo(a.year);
          return byYear != 0 ? byYear : a.title.compareTo(b.title);
        case 'title':
          return a.title.toLowerCase().compareTo(b.title.toLowerCase());
        case 'rating':
        default:
          final byRating = b.displayRating.compareTo(a.displayRating);
          return byRating != 0
              ? byRating
              : a.title.toLowerCase().compareTo(b.title.toLowerCase());
      }
    }

    list.sort(compare);
    return list;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final genres = _genres;
    final sources = _sources;
    final items = _filtered;
    final palette = OmniTheme.paletteOf(context);
    return Scaffold(
      extendBodyBehindAppBar: true,
      backgroundColor: theme.scaffoldBackgroundColor,
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        flexibleSpace: IgnorePointer(
          child: DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: <Color>[
                  palette.ambientBottom.withValues(alpha: 0.88),
                  palette.ambientBottom.withValues(alpha: 0),
                ],
              ),
            ),
          ),
        ),
        actions: [
          if (items.isNotEmpty)
            IconButton(
              key: const ValueKey('catalog-random-button'),
              tooltip: 'Случайный тайтл',
              icon: const Icon(Icons.casino_outlined),
              onPressed: () => _openRandom(items),
            ),
          if (_hasActiveFilters)
            IconButton(
              key: const ValueKey('catalog-reset-filters'),
              tooltip: 'Сбросить фильтры',
              icon: const Icon(Icons.filter_alt_off_outlined),
              onPressed: _resetFilters,
            ),
          PopupMenuButton<String>(
            key: const ValueKey('catalog-sort-menu'),
            tooltip: 'Сортировка',
            icon: const Icon(Icons.sort),
            initialValue: _sort,
            onSelected: (value) => setState(() => _sort = value),
            itemBuilder: (_) => const [
              PopupMenuItem(value: 'rating', child: Text('По рейтингу')),
              PopupMenuItem(value: 'year', child: Text('По году')),
              PopupMenuItem(value: 'title', child: Text('По названию')),
            ],
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: FocusTraversalGroup(
        policy: ReadingOrderTraversalPolicy(),
        child: OmniAmbientBackground(
          child: SafeArea(
            bottom: false,
            child: Padding(
              padding: const EdgeInsets.only(top: kToolbarHeight),
              child: Center(
                child: ConstrainedBox(
                  constraints: const BoxConstraints(
                    maxWidth: OmniTheme.contentMaxWidth,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _buildHero(context, items),
                      _buildSearchField(context),
                      if (_hasActiveFilters) _buildActiveFilters(context),
                      if (genres.isNotEmpty) _buildGenreRail(context, genres),
                      if (sources.isNotEmpty)
                        _buildSourceRail(context, sources),
                      Expanded(
                        child: items.isEmpty
                            ? _buildEmpty(context)
                            : _buildGrid(context, items),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildHero(BuildContext context, List<MediaCard> filtered) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        OmniSpacing.sm,
        OmniSpacing.md,
        OmniSpacing.xs,
      ),
      child: OmniGlassPanel(
        radius: OmniRadii.hero,
        padding: const EdgeInsets.fromLTRB(18, 16, 18, 14),
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[palette.heroGradientStart, palette.heroGradientEnd],
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            OmniEyebrow(
              text: 'Подборка',
              icon: Icons.video_library_outlined,
              color: theme.colorScheme.secondary,
            ),
            const SizedBox(height: 8),
            Semantics(
              header: true,
              child: Text(
                widget.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.headlineSmall?.copyWith(
                  fontWeight: FontWeight.w900,
                  letterSpacing: -0.5,
                ),
              ),
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Container(
                  width: 3,
                  height: 12,
                  margin: const EdgeInsets.only(right: 8),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(OmniRadii.pill),
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: <Color>[
                        theme.colorScheme.secondary,
                        theme.colorScheme.primary,
                      ],
                    ),
                  ),
                ),
                Flexible(
                  child: Text(
                    'Найдено: ${filtered.length} из ${widget.items.length}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildSearchField(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        OmniSpacing.xs,
        OmniSpacing.md,
        OmniSpacing.xs,
      ),
      child: TextField(
        controller: _searchController,
        onChanged: (value) => setState(() => _query = value),
        textInputAction: TextInputAction.search,
        style: theme.textTheme.bodyMedium,
        decoration: InputDecoration(
          hintText: 'Фильтр по названию…',
          prefixIcon: const Icon(Icons.search),
          isDense: true,
          suffixIcon: _query.isEmpty
              ? null
              : IconButton(
                  tooltip: 'Очистить',
                  icon: const Icon(Icons.close),
                  onPressed: () {
                    _searchController.clear();
                    setState(() => _query = '');
                  },
                ),
        ),
      ),
    );
  }

  /// Compact chips of active search/genre filters with quick removal.
  Widget _buildActiveFilters(BuildContext context) {
    final query = _query.trim();
    final shownQuery = query.length > 24 ? '${query.substring(0, 24)}…' : query;
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        0,
        OmniSpacing.md,
        OmniSpacing.xs,
      ),
      child: Wrap(
        spacing: 8,
        runSpacing: 6,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          if (query.isNotEmpty)
            InputChip(
              key: const ValueKey('catalog-active-query-chip'),
              label: Text('Запрос: «$shownQuery»'),
              onDeleted: () {
                _searchController.clear();
                setState(() => _query = '');
              },
            ),
          if (_genre.isNotEmpty)
            InputChip(
              key: const ValueKey('catalog-active-genre-chip'),
              label: Text('Жанр: $_genre'),
              onDeleted: () => setState(() => _genre = ''),
            ),
          if (_source.isNotEmpty)
            InputChip(
              key: const ValueKey('catalog-active-source-chip'),
              label: Text('Источник: $_sourceLabel'),
              onDeleted: () => setState(() => _source = ''),
            ),
          ActionChip(
            key: const ValueKey('catalog-active-filters-reset'),
            avatar: const Icon(Icons.restart_alt, size: 16),
            label: const Text('Сбросить'),
            onPressed: _resetFilters,
          ),
        ],
      ),
    );
  }

  Widget _buildGenreRail(BuildContext context, List<String> genres) {
    final scale = MediaQuery.textScalerOf(context).scale(1.0).clamp(1.0, 2.0);
    return SizedBox(
      height: 52 * scale,
      child: ListView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: OmniSpacing.md),
        children: [
          Padding(
            padding: const EdgeInsets.only(right: 8),
            child: ChoiceChip(
              label: const Text('Все жанры'),
              selected: _genre.isEmpty,
              onSelected: (_) => setState(() => _genre = ''),
            ),
          ),
          for (final genre in genres)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: ChoiceChip(
                label: Text(genre),
                selected: _genre == genre,
                onSelected: (_) => setState(() => _genre = genre),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildSourceRail(BuildContext context, List<CardSource> sources) {
    final scale = MediaQuery.textScalerOf(context).scale(1.0).clamp(1.0, 2.0);
    return SizedBox(
      height: 52 * scale,
      child: ListView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: OmniSpacing.md),
        children: [
          Padding(
            padding: const EdgeInsets.only(right: 8),
            child: ChoiceChip(
              key: const ValueKey('browse-source-all'),
              label: const Text('Все источники'),
              selected: _source.isEmpty,
              onSelected: (_) => setState(() => _source = ''),
            ),
          ),
          for (final source in sources)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: ChoiceChip(
                key: ValueKey('browse-source-${source.id}'),
                avatar: Icon(
                  source.icon,
                  size: 16,
                  color: source.color(context),
                ),
                showCheckmark: false,
                label: Text(source.label),
                selected: _source == source.id,
                onSelected: (_) => setState(() => _source = source.id),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildGrid(BuildContext context, List<MediaCard> items) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = OmniBreakpoints.posterColumns(
          width: width,
          largeCards: widget.largeCards,
        );
        final spacing = OmniBreakpoints.gridSpacing(width);
        final padding = OmniBreakpoints.gridPadding(width);
        final cardWidth =
            (width - padding * 2 - spacing * (columns - 1)) / columns;
        final artworkHeight = cardWidth * OmniSizes.posterAspect;
        // Grow grid cells with the system font size so two title lines and
        // the meta line never overflow at large accessibility scales.
        final textScale = MediaQuery.textScalerOf(context)
            .scale(1.0)
            .clamp(1.0, 2.6);
        final textBlock =
            8 + 12 * 1.25 * 2 * textScale + 3 + 11 * 1.3 * textScale;
        final rowHeight = artworkHeight + textBlock + 8;
        return GridView.builder(
          padding: EdgeInsets.fromLTRB(padding, 4, padding, 28),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            crossAxisSpacing: spacing,
            mainAxisSpacing: spacing + 4,
            mainAxisExtent: rowHeight,
          ),
          itemCount: items.length,
          itemBuilder: (context, index) {
            final card = items[index];
            final steps = math.min(index, OmniMotion.entranceMaxSteps);
            final duration =
                OmniMotion.entranceBase + OmniMotion.entranceStep * steps;
            return _BrowseGridTile(
              key: ValueKey('browse-tile-${card.id}'),
              duration: duration,
              child: MediaPosterCard(
                key: ValueKey('browse-${card.id}'),
                card: card,
                width: cardWidth,
                artworkHeight: artworkHeight,
                meta: [
                  card.typeLabel,
                  if (card.year > 0) '${card.year}',
                ].join(' • '),
                onTap: () => widget.onOpenCard(card),
              ),
            );
          },
        );
      },
    );
  }

  Widget _buildEmpty(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final filteredOut = widget.items.isNotEmpty;
    final title = filteredOut
        ? 'Ничего не найдено по выбранным фильтрам'
        : 'В этой подборке пока нет тайтлов';
    final subtitle = filteredOut
        ? 'Измените запрос или сбросьте выбранные фильтры.'
        : 'Загляните позже: витрина обновляется вместе с каталогом Hub.';
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(
          OmniSpacing.xl,
          OmniSpacing.md,
          OmniSpacing.xl,
          OmniSpacing.xxl,
        ),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 84,
                height: 84,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[
                      scheme.primary.withValues(alpha: 0.24),
                      scheme.tertiary.withValues(alpha: 0.16),
                    ],
                  ),
                  border: Border.all(
                    color: scheme.primary.withValues(alpha: 0.36),
                  ),
                ),
                child: Icon(
                  Icons.filter_alt_off_outlined,
                  size: 36,
                  color: scheme.primary,
                ),
              ),
              const SizedBox(height: OmniSpacing.md),
              Text(
                title,
                textAlign: TextAlign.center,
                style: theme.textTheme.titleLarge?.copyWith(
                  fontWeight: FontWeight.w800,
                  letterSpacing: -0.3,
                ),
              ),
              const SizedBox(height: OmniSpacing.xs),
              Text(
                subtitle,
                textAlign: TextAlign.center,
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              if (_hasActiveFilters) ...[
                const SizedBox(height: OmniSpacing.lg),
                OmniPillButton(
                  key: const ValueKey('catalog-reset-filters-empty'),
                  label: 'Сбросить фильтры',
                  icon: Icons.restart_alt,
                  onPressed: _resetFilters,
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

/// Entrance transition of a catalog tile: fade + short rise once per card.
class _BrowseGridTile extends StatelessWidget {
  const _BrowseGridTile({
    super.key,
    required this.duration,
    required this.child,
  });

  final Duration duration;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return TweenAnimationBuilder<double>(
      tween: Tween<double>(begin: 0, end: 1),
      duration: duration,
      curve: OmniMotion.entrance,
      child: child,
      builder: (context, value, child) {
        return Opacity(
          opacity: value.clamp(0.0, 1.0),
          child: Transform.translate(
            offset: Offset(0, (1 - value) * 10),
            child: child,
          ),
        );
      },
    );
  }
}
