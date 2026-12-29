import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import 'media_widgets.dart';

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
  String _sort = 'rating';
  String _query = '';
  final _searchController = TextEditingController();

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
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

  List<MediaCard> get _filtered {
    final q = _query.trim().toLowerCase();
    final list = widget.items.where((card) {
      if (_genre.isNotEmpty && !card.genres.contains(_genre)) return false;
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
    final items = _filtered;
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.title),
        actions: [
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
        ],
      ),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
            child: TextField(
              controller: _searchController,
              onChanged: (value) => setState(() => _query = value),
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
          ),
          if (genres.isNotEmpty)
            SizedBox(
              height: 46,
              child: ListView(
                scrollDirection: Axis.horizontal,
                padding: const EdgeInsets.symmetric(horizontal: 16),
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
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
            child: Text(
              'Найдено: ${items.length} из ${widget.items.length}',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ),
          Expanded(
            child: items.isEmpty
                ? Center(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.filter_alt_off_outlined,
                          size: 48,
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                        const SizedBox(height: 9),
                        Text(
                          'Ничего не найдено по выбранным фильтрам',
                          textAlign: TextAlign.center,
                          style: theme.textTheme.titleSmall,
                        ),
                      ],
                    ),
                  )
                : LayoutBuilder(
                    builder: (context, constraints) {
                      final width = constraints.maxWidth;
                      final columns = widget.largeCards
                          ? (width < 520
                                ? 2
                                : width < 900
                                ? 3
                                : width < 1300
                                ? 4
                                : 5)
                          : (width < 520
                                ? 3
                                : width < 800
                                ? 4
                                : width < 1200
                                ? 5
                                : 7);
                      const spacing = 12.0;
                      const padding = 16.0;
                      final cardWidth =
                          (width - padding * 2 - spacing * (columns - 1)) /
                          columns;
                      final artworkHeight = cardWidth * 1.45;
                      final rowHeight = artworkHeight + 58;
                      return GridView.builder(
                        padding: const EdgeInsets.fromLTRB(
                          padding,
                          4,
                          padding,
                          28,
                        ),
                        gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                          crossAxisCount: columns,
                          crossAxisSpacing: spacing,
                          mainAxisSpacing: 14,
                          mainAxisExtent: rowHeight,
                        ),
                        itemCount: items.length,
                        itemBuilder: (context, index) {
                          final card = items[index];
                          return MediaPosterCard(
                            key: ValueKey('browse-${card.id}'),
                            card: card,
                            width: cardWidth,
                            artworkHeight: artworkHeight,
                            meta: [
                              card.typeLabel,
                              if (card.year > 0) '${card.year}',
                            ].join(' • '),
                            onTap: () => widget.onOpenCard(card),
                          );
                        },
                      );
                    },
                  ),
          ),
        ],
      ),
    );
  }
}
