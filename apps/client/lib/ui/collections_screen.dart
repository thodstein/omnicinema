import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../core/app_config.dart';
import '../data/library_repository.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'layout_detector.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';

String _titlesWord(int count) {
  final mod10 = count % 10;
  final mod100 = count % 100;
  if (mod10 == 1 && mod100 != 11) return 'тайтл';
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
    return 'тайтла';
  }
  return 'тайтлов';
}

/// `dd.MM.yyyy` in the local timezone for cards and headers.
String _formatCollectionDate(int millis) {
  if (millis <= 0) return '—';
  final date = DateTime.fromMillisecondsSinceEpoch(millis);
  String two(int value) => value.toString().padLeft(2, '0');
  return '${two(date.day)}.${two(date.month)}.${date.year}';
}

/// Turns repository exceptions (ArgumentError/StateError/anything else) into
/// a clean Russian message without the `Bad state:` / `Invalid argument(s):`
/// prefixes.
String _collectionErrorMessage(Object error) {
  if (error is ArgumentError) {
    final message = error.message;
    if (message is String && message.trim().isNotEmpty) {
      return message.trim();
    }
  }
  if (error is StateError) {
    final message = error.message.trim();
    if (message.isNotEmpty) return message;
  }
  if (error is FormatException) {
    final message = error.message.trim();
    if (message.isNotEmpty) return message;
  }
  var text = error.toString().trim();
  for (final prefix in const <String>[
    'Bad state: ',
    'Invalid argument(s): ',
    'Exception: ',
    'FormatException: ',
  ]) {
    if (text.startsWith(prefix)) {
      text = text.substring(prefix.length).trim();
    }
  }
  return text.isEmpty ? 'Не удалось выполнить действие' : text;
}

bool _isLargeCardsLayout(BuildContext context) {
  final size = MediaQuery.sizeOf(context);
  final device = LayoutDetector.detect(size: size, isTv: AppConfig.isTvVariant);
  return device == DeviceType.tv || size.width >= 1440;
}

/// Personal collections (playlists) of the active profile: list, create,
/// rename, delete and browse the saved titles offline-first (Drift).
///
/// Adapted from the collection detail header of plezy
/// (`donors/plezy/lib/screens/collection_detail_screen.dart`) and the
/// favourites shelf of fladder
/// (`donors/fladder/lib/screens/favourites/favourites_screen.dart`)
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class CollectionsScreen extends StatefulWidget {
  const CollectionsScreen({
    super.key,
    required this.library,
    required this.profileType,
    required this.onOpenCard,
  });

  final LibraryRepository library;
  final String profileType;
  final Future<void> Function(MediaCard card, int season, int episode)
  onOpenCard;

  @override
  State<CollectionsScreen> createState() => _CollectionsScreenState();
}

class _CollectionsScreenState extends State<CollectionsScreen> {
  List<CollectionRecord> _collections = const [];
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void didUpdateWidget(covariant CollectionsScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.profileType != widget.profileType ||
        !identical(oldWidget.library, widget.library)) {
      unawaited(_load());
    }
  }

  Future<void> _load() async {
    if (mounted) setState(() => _loading = true);
    try {
      final list = await widget.library.listCollections(widget.profileType);
      if (!mounted) return;
      setState(() {
        _collections = list;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error =
            'Не удалось загрузить коллекции: ${_collectionErrorMessage(e)}';
      });
    }
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _create() async {
    final created = await showDialog<bool>(
      context: context,
      builder: (_) => _CollectionNameDialog(
        title: 'Новая коллекция',
        submitLabel: 'Создать',
        fieldKey: const ValueKey('collections-name-field'),
        submitKey: const ValueKey('collections-create-submit'),
        errorKey: const ValueKey('collections-error'),
        onSubmit: (name) async {
          await widget.library.createCollection(widget.profileType, name);
          return true;
        },
      ),
    );
    if (created == true && mounted) await _load();
  }

  Future<void> _rename(CollectionRecord record) async {
    final renamed = await showDialog<bool>(
      context: context,
      builder: (_) => _CollectionNameDialog(
        title: 'Переименовать коллекцию',
        submitLabel: 'Сохранить',
        fieldKey: const ValueKey('collections-rename-field'),
        submitKey: const ValueKey('collections-rename-submit'),
        errorKey: const ValueKey('collections-error'),
        initialName: record.name,
        onSubmit: (name) async {
          final updated = await widget.library.renameCollection(
            widget.profileType,
            record.id,
            name,
          );
          return updated != null;
        },
      ),
    );
    if (renamed == true && mounted) await _load();
  }

  Future<void> _confirmDelete(CollectionRecord record) async {
    final confirmed = await _showDeleteCollectionDialog(context, record);
    if (!confirmed || !mounted) return;
    try {
      await widget.library.deleteCollection(widget.profileType, record.id);
      if (!mounted) return;
      await _load();
    } catch (e) {
      if (mounted) {
        _showSnack(
          'Не удалось удалить коллекцию: ${_collectionErrorMessage(e)}',
        );
      }
    }
  }

  Future<void> _openDetail(CollectionRecord record) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => _CollectionDetailScreen(
          library: widget.library,
          profileType: widget.profileType,
          collection: record,
          onOpenCard: widget.onOpenCard,
        ),
      ),
    );
    if (mounted) await _load();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      backgroundColor: theme.scaffoldBackgroundColor,
      body: OmniAmbientBackground(
        child: SafeArea(
          bottom: false,
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(
                maxWidth: OmniTheme.contentMaxWidth,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  _buildHeader(context),
                  if (_error != null)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(
                        OmniSpacing.md,
                        OmniSpacing.xs,
                        OmniSpacing.md,
                        0,
                      ),
                      child: _buildErrorBox(
                        context,
                        message: _error!,
                        retryKey: const ValueKey('collections-retry-button'),
                        onRetry: () => unawaited(_load()),
                      ),
                    ),
                  Expanded(child: _buildBody(context)),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildHeader(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final totalTitles = _collections.fold<int>(
      0,
      (sum, record) => sum + record.itemCount,
    );
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        OmniSpacing.xs,
        OmniSpacing.md,
        0,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              IconButton(
                key: const ValueKey('collections-back-button'),
                tooltip: 'Назад',
                onPressed: () => Navigator.of(context).maybePop(),
                icon: const Icon(Icons.arrow_back_rounded),
              ),
              const SizedBox(width: 4),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    const OmniEyebrow(text: 'Библиотека'),
                    const SizedBox(height: 2),
                    Text(
                      'Коллекции',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleLarge?.copyWith(
                        fontWeight: FontWeight.w900,
                        letterSpacing: -0.4,
                      ),
                    ),
                  ],
                ),
              ),
              IconButton(
                key: const ValueKey('collections-refresh-button'),
                tooltip: 'Обновить',
                onPressed: _loading ? null : () => unawaited(_load()),
                icon: const Icon(Icons.refresh_rounded),
              ),
            ],
          ),
          if (!_loading && _collections.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Text(
                'Коллекций: ${_collections.length} • $totalTitles '
                '${_titlesWord(totalTitles)}',
                key: const ValueKey('collections-summary'),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          const SizedBox(height: OmniSpacing.xs),
          Wrap(
            spacing: OmniSpacing.xs,
            runSpacing: OmniSpacing.xs,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: <Widget>[
              OmniPillButton(
                key: const ValueKey('collections-create-button'),
                label: 'Новая коллекция',
                icon: Icons.add_rounded,
                compact: true,
                onPressed: () => unawaited(_create()),
              ),
            ],
          ),
          const SizedBox(height: OmniSpacing.xs),
        ],
      ),
    );
  }

  Widget _buildErrorBox(
    BuildContext context, {
    required String message,
    required Key retryKey,
    required VoidCallback onRetry,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      borderColor: scheme.error.withValues(alpha: 0.42),
      child: Row(
        children: <Widget>[
          Icon(Icons.error_outline_rounded, color: scheme.error, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              message,
              style: theme.textTheme.bodyMedium?.copyWith(
                color: scheme.onSurface,
                height: 1.35,
              ),
            ),
          ),
          const SizedBox(width: 8),
          TextButton(
            key: retryKey,
            onPressed: onRetry,
            child: const Text('Повторить'),
          ),
        ],
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    if (_loading && _collections.isEmpty) return _buildSkeleton(context);
    if (_error != null && _collections.isEmpty) {
      return const SizedBox.shrink();
    }
    if (_collections.isEmpty) return _buildEmpty(context);
    return _buildGrid(context);
  }

  Widget _buildEmpty(BuildContext context) {
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(vertical: OmniSpacing.md),
        child: KeyedSubtree(
          key: const ValueKey('collections-empty'),
          child: OmniEmptyState(
            icon: Icons.collections_bookmark_outlined,
            title: 'Коллекций пока нет',
            subtitle:
                'Создайте коллекцию, чтобы собирать фильмы и сериалы '
                'в тематические подборки.',
            actionLabel: 'Создать коллекцию',
            onAction: () => unawaited(_create()),
          ),
        ),
      ),
    );
  }

  Widget _buildSkeleton(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final textScale = MediaQuery.textScalerOf(context)
        .scale(1.0)
        .clamp(1.0, 2.6);
    final extent = 32 + 84 * textScale;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = width >= 1200 ? 3 : (width >= 720 ? 2 : 1);
        final spacing = OmniBreakpoints.gridSpacing(width);
        final padding = OmniBreakpoints.gridPadding(width);
        return GridView.builder(
          physics: const NeverScrollableScrollPhysics(),
          padding: EdgeInsets.fromLTRB(padding, 8, padding, 28),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            crossAxisSpacing: spacing,
            mainAxisSpacing: spacing,
            mainAxisExtent: extent,
          ),
          itemCount: 3,
          itemBuilder: (_, _) => OmniShimmer(
            baseColor: palette.skeletonBase,
            highlightColor: palette.skeletonHighlight,
            child: Container(
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: palette.glassFill,
                borderRadius: BorderRadius.circular(OmniRadii.panel),
              ),
              child: Row(
                children: <Widget>[
                  Container(
                    width: 48,
                    height: 48,
                    decoration: const BoxDecoration(
                      shape: BoxShape.circle,
                      color: Color(0x334D5670),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        FractionallySizedBox(
                          widthFactor: 0.72,
                          alignment: Alignment.centerLeft,
                          child: Container(
                            height: 14,
                            decoration: BoxDecoration(
                              color: palette.skeletonBase,
                              borderRadius: BorderRadius.circular(6),
                            ),
                          ),
                        ),
                        const SizedBox(height: 8),
                        FractionallySizedBox(
                          widthFactor: 0.44,
                          alignment: Alignment.centerLeft,
                          child: Container(
                            height: 11,
                            decoration: BoxDecoration(
                              color: palette.skeletonBase,
                              borderRadius: BorderRadius.circular(6),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildGrid(BuildContext context) {
    final largeCards = _isLargeCardsLayout(context);
    final textScale = MediaQuery.textScalerOf(context)
        .scale(1.0)
        .clamp(1.0, 2.6);
    final extent = 32 + (largeCards ? 88.0 : 79.0) * textScale;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = width >= 1200 ? 3 : (width >= 720 ? 2 : 1);
        final spacing = OmniBreakpoints.gridSpacing(width);
        final padding = OmniBreakpoints.gridPadding(width);
        return GridView.builder(
          padding: EdgeInsets.fromLTRB(padding, 8, padding, 28),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            crossAxisSpacing: spacing,
            mainAxisSpacing: spacing,
            mainAxisExtent: extent,
          ),
          itemCount: _collections.length,
          itemBuilder: (context, index) {
            final record = _collections[index];
            return _CollectionCard(
              key: ValueKey('collection-card-${record.id}'),
              record: record,
              largeCards: largeCards,
              onOpen: () => unawaited(_openDetail(record)),
              onRename: () => unawaited(_rename(record)),
              onDelete: () => unawaited(_confirmDelete(record)),
            );
          },
        );
      },
    );
  }
}

/// Glass card of a single collection: accent medallion, name, item count,
/// updated date and the rename/delete popup menu.
///
/// Адаптировано из donors/kazumi/lib/pages/collect/collect_library_view.dart
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class _CollectionCard extends StatelessWidget {
  const _CollectionCard({
    super.key,
    required this.record,
    required this.largeCards,
    required this.onOpen,
    required this.onRename,
    required this.onDelete,
  });

  final CollectionRecord record;
  final bool largeCards;
  final VoidCallback onOpen;
  final VoidCallback onRename;
  final VoidCallback onDelete;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final medallion = largeCards ? 56.0 : 48.0;
    return _FocusGlassCard(
      onTap: onOpen,
      radius: OmniRadii.panel,
      padding: const EdgeInsets.all(12),
      child: Row(
        children: <Widget>[
          Container(
            width: medallion,
            height: medallion,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: <Color>[
                  scheme.primary.withValues(alpha: 0.32),
                  scheme.tertiary.withValues(alpha: 0.18),
                ],
              ),
              border: Border.all(color: scheme.primary.withValues(alpha: 0.42)),
            ),
            child: Icon(
              Icons.collections_bookmark_outlined,
              color: scheme.primary,
              size: largeCards ? 28 : 24,
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(
                  record.name,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontSize: largeCards ? 16 : 14,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '${record.itemCount} ${_titlesWord(record.itemCount)}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  'Обновлено ${_formatCollectionDate(record.updatedAtMs)}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
          PopupMenuButton<String>(
            key: ValueKey('collection-menu-${record.id}'),
            tooltip: 'Действия с коллекцией',
            padding: EdgeInsets.zero,
            iconSize: 22,
            icon: Icon(Icons.more_vert_rounded, color: scheme.onSurfaceVariant),
            onSelected: (value) {
              if (value == 'rename') onRename();
              if (value == 'delete') onDelete();
            },
            itemBuilder: (menuContext) => <PopupMenuEntry<String>>[
              PopupMenuItem<String>(
                key: ValueKey('collection-rename-${record.id}'),
                value: 'rename',
                child: const Row(
                  children: <Widget>[
                    Icon(Icons.edit_outlined, size: 18),
                    SizedBox(width: 8),
                    Text('Переименовать'),
                  ],
                ),
              ),
              PopupMenuItem<String>(
                key: ValueKey('collection-delete-${record.id}'),
                value: 'delete',
                child: const Row(
                  children: <Widget>[
                    Icon(Icons.delete_outline, size: 18),
                    SizedBox(width: 8),
                    Text('Удалить'),
                  ],
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// Confirmation dialog shared by the collections list and detail screens.
Future<bool> _showDeleteCollectionDialog(
  BuildContext context,
  CollectionRecord record,
) async {
  final confirmed = await showDialog<bool>(
    context: context,
    builder: (dialogContext) => AlertDialog(
      key: const ValueKey('collection-delete-confirm'),
      title: const Text('Удалить коллекцию?'),
      content: Text(
        'Коллекция «${record.name}» и все сохранённые в ней тайтлы будут '
        'удалены. История просмотров и закладки останутся на месте.',
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(dialogContext).pop(false),
          child: const Text('Отмена'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(dialogContext).pop(true),
          child: const Text('Удалить'),
        ),
      ],
    ),
  );
  return confirmed == true;
}

/// Dialog that asks for a collection name and submits it to the repository.
///
/// Stays open on `ArgumentError`/`StateError` (empty/long/duplicate name,
/// limits) and renders the Russian repository message via [errorKey].
///
/// Адаптировано из donors/plezy/lib/widgets/collection_picker_dialog.dart
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class _CollectionNameDialog extends StatefulWidget {
  const _CollectionNameDialog({
    required this.title,
    required this.submitLabel,
    required this.fieldKey,
    required this.submitKey,
    required this.errorKey,
    required this.onSubmit,
    this.initialName = '',
  });

  final String title;
  final String submitLabel;
  final Key fieldKey;
  final Key submitKey;
  final Key errorKey;
  final String initialName;

  /// Returns `true` when the repository accepted the name; `false` when the
  /// collection disappeared (rename of a missing record).
  final Future<bool> Function(String name) onSubmit;

  @override
  State<_CollectionNameDialog> createState() => _CollectionNameDialogState();
}

class _CollectionNameDialogState extends State<_CollectionNameDialog> {
  late final TextEditingController _controller = TextEditingController(
    text: widget.initialName,
  );
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_busy) return;
    final name = _controller.text;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final accepted = await widget.onSubmit(name);
      if (!mounted) return;
      if (!accepted) {
        setState(() {
          _busy = false;
          _error = 'Коллекция не найдена';
        });
        return;
      }
      Navigator.of(context).pop(true);
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = _collectionErrorMessage(error);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AlertDialog(
      title: Text(widget.title),
      content: SizedBox(
        width: double.maxFinite,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              TextField(
                key: widget.fieldKey,
                controller: _controller,
                autofocus: true,
                enabled: !_busy,
                maxLength: LibraryRepository.maxCollectionNameLength,
                textInputAction: TextInputAction.done,
                onSubmitted: (_) => unawaited(_submit()),
                decoration: const InputDecoration(
                  labelText: 'Название коллекции',
                  border: OutlineInputBorder(),
                ),
              ),
              if (_error != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(
                  _error!,
                  key: widget.errorKey,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.error,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(
          key: const ValueKey('collections-cancel-button'),
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('Отмена'),
        ),
        FilledButton(
          key: widget.submitKey,
          onPressed: _busy ? null : () => unawaited(_submit()),
          child: _busy
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : Text(widget.submitLabel),
        ),
      ],
    );
  }
}

/// Detail view of one collection: header with name/item count/actions and the
/// grid of saved titles.
///
/// Адаптировано из donors/plezy/lib/screens/collection_detail_screen.dart
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class _CollectionDetailScreen extends StatefulWidget {
  const _CollectionDetailScreen({
    required this.library,
    required this.profileType,
    required this.collection,
    required this.onOpenCard,
  });

  final LibraryRepository library;
  final String profileType;
  final CollectionRecord collection;
  final Future<void> Function(MediaCard card, int season, int episode)
  onOpenCard;

  @override
  State<_CollectionDetailScreen> createState() =>
      _CollectionDetailScreenState();
}

class _CollectionDetailScreenState extends State<_CollectionDetailScreen> {
  late CollectionRecord _record = widget.collection;
  List<CollectionItem> _items = const [];
  bool _loading = true;
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    if (mounted) setState(() => _loading = true);
    try {
      final results = await Future.wait<Object>([
        widget.library.listCollections(widget.profileType),
        widget.library.listCollectionItems(
          widget.profileType,
          widget.collection.id,
        ),
      ]);
      if (!mounted) return;
      final collections = results[0] as List<CollectionRecord>;
      final items = results[1] as List<CollectionItem>;
      CollectionRecord? updated;
      for (final record in collections) {
        if (record.id == widget.collection.id) {
          updated = record;
          break;
        }
      }
      setState(() {
        if (updated != null) _record = updated;
        _items = items;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error =
            'Не удалось загрузить коллекцию: ${_collectionErrorMessage(e)}';
      });
    }
  }

  void _showSnack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _openItem(CollectionItem item, MediaCard card) async {
    await widget.onOpenCard(card, 0, 0);
    if (mounted) await _load();
  }

  Future<void> _removeItem(CollectionItem item) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.library.removeFromCollection(
        widget.profileType,
        widget.collection.id,
        item.mediaId,
      );
      if (!mounted) return;
      await _load();
    } catch (e) {
      if (mounted) {
        _showSnack('Не удалось убрать тайтл: ${_collectionErrorMessage(e)}');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _rename() async {
    final renamed = await showDialog<bool>(
      context: context,
      builder: (_) => _CollectionNameDialog(
        title: 'Переименовать коллекцию',
        submitLabel: 'Сохранить',
        fieldKey: const ValueKey('collections-rename-field'),
        submitKey: const ValueKey('collections-rename-submit'),
        errorKey: const ValueKey('collections-error'),
        initialName: _record.name,
        onSubmit: (name) async {
          final updated = await widget.library.renameCollection(
            widget.profileType,
            _record.id,
            name,
          );
          return updated != null;
        },
      ),
    );
    if (renamed == true && mounted) await _load();
  }

  Future<void> _delete() async {
    final confirmed = await _showDeleteCollectionDialog(context, _record);
    if (!confirmed || !mounted) return;
    try {
      await widget.library.deleteCollection(widget.profileType, _record.id);
      if (!mounted) return;
      Navigator.of(context).pop();
    } catch (e) {
      if (mounted) {
        _showSnack(
          'Не удалось удалить коллекцию: ${_collectionErrorMessage(e)}',
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      backgroundColor: theme.scaffoldBackgroundColor,
      body: OmniAmbientBackground(
        child: SafeArea(
          bottom: false,
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(
                maxWidth: OmniTheme.contentMaxWidth,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  _buildHeader(context),
                  if (_error != null)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(
                        OmniSpacing.md,
                        OmniSpacing.xs,
                        OmniSpacing.md,
                        0,
                      ),
                      child: _buildErrorBox(context),
                    ),
                  Expanded(child: _buildBody(context)),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildHeader(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final count = _loading ? _record.itemCount : _items.length;
    final meta =
        '$count ${_titlesWord(count)} • обновлено '
        '${_formatCollectionDate(_record.updatedAtMs)}';
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        OmniSpacing.md,
        OmniSpacing.xs,
        OmniSpacing.md,
        0,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              IconButton(
                key: const ValueKey('collection-detail-back-button'),
                tooltip: 'Назад',
                onPressed: () => Navigator.of(context).maybePop(),
                icon: const Icon(Icons.arrow_back_rounded),
              ),
              const SizedBox(width: 4),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    const OmniEyebrow(text: 'Коллекция'),
                    const SizedBox(height: 2),
                    Text(
                      _record.name,
                      key: const ValueKey('collection-detail-title'),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleLarge?.copyWith(
                        fontWeight: FontWeight.w900,
                        letterSpacing: -0.4,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      meta,
                      key: const ValueKey('collection-detail-meta'),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              IconButton(
                key: const ValueKey('collection-detail-refresh-button'),
                tooltip: 'Обновить',
                onPressed: _loading ? null : () => unawaited(_load()),
                icon: const Icon(Icons.refresh_rounded),
              ),
            ],
          ),
          const SizedBox(height: OmniSpacing.xs),
          Wrap(
            spacing: OmniSpacing.xs,
            runSpacing: OmniSpacing.xs,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: <Widget>[
              OmniGlassButton(
                key: const ValueKey('collection-detail-rename-button'),
                label: 'Переименовать',
                icon: Icons.edit_outlined,
                compact: true,
                onPressed: () => unawaited(_rename()),
              ),
              OmniGlassButton(
                key: const ValueKey('collection-detail-delete-button'),
                label: 'Удалить коллекцию',
                icon: Icons.delete_outline,
                compact: true,
                onPressed: () => unawaited(_delete()),
              ),
            ],
          ),
          const SizedBox(height: OmniSpacing.xs),
        ],
      ),
    );
  }

  Widget _buildErrorBox(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      borderColor: scheme.error.withValues(alpha: 0.42),
      child: Row(
        children: <Widget>[
          Icon(Icons.error_outline_rounded, color: scheme.error, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              _error!,
              style: theme.textTheme.bodyMedium?.copyWith(
                color: scheme.onSurface,
                height: 1.35,
              ),
            ),
          ),
          const SizedBox(width: 8),
          TextButton(
            key: const ValueKey('collection-detail-retry-button'),
            onPressed: () => unawaited(_load()),
            child: const Text('Повторить'),
          ),
        ],
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    if (_loading && _items.isEmpty) return _buildSkeleton(context);
    if (_error != null && _items.isEmpty) return const SizedBox.shrink();
    if (_items.isEmpty) return _buildEmpty(context);
    return _buildGrid(context);
  }

  Widget _buildEmpty(BuildContext context) {
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(vertical: OmniSpacing.md),
        child: KeyedSubtree(
          key: const ValueKey('collection-empty'),
          child: const OmniEmptyState(
            icon: Icons.collections_bookmark_outlined,
            title: 'В коллекции пока нет тайтлов',
            subtitle: 'Добавляйте тайтлы из карточки фильма',
          ),
        ),
      ),
    );
  }

  Widget _buildSkeleton(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = OmniBreakpoints.posterColumns(width: width);
        final spacing = OmniBreakpoints.gridSpacing(width);
        final padding = OmniBreakpoints.gridPadding(width);
        final cardWidth =
            (width - padding * 2 - spacing * (columns - 1)) / columns;
        final artworkHeight = cardWidth * OmniSizes.posterAspect;
        final rowHeight = artworkHeight + 64;
        return GridView.builder(
          physics: const NeverScrollableScrollPhysics(),
          padding: EdgeInsets.fromLTRB(padding, 4, padding, 28),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            crossAxisSpacing: spacing,
            mainAxisSpacing: spacing + 4,
            mainAxisExtent: rowHeight,
          ),
          itemCount: columns * 2,
          itemBuilder: (_, _) => PosterCardSkeleton(
            width: cardWidth,
            artworkHeight: artworkHeight,
          ),
        );
      },
    );
  }

  Widget _buildGrid(BuildContext context) {
    final largeCards = _isLargeCardsLayout(context);
    final textScale = MediaQuery.textScalerOf(context)
        .scale(1.0)
        .clamp(1.0, 2.6);
    final titleFont = largeCards ? 16.0 : 14.0;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = OmniBreakpoints.posterColumns(
          width: width,
          largeCards: largeCards,
        );
        final spacing = OmniBreakpoints.gridSpacing(width);
        final padding = OmniBreakpoints.gridPadding(width);
        final cardWidth =
            (width - padding * 2 - spacing * (columns - 1)) / columns;
        final artworkHeight = cardWidth * OmniSizes.posterAspect;
        // Grow cells with the system font size so a two-line title and the
        // meta line never overflow at large accessibility scales.
        final textBlock =
            8 + titleFont * 1.36 * 2 * textScale + 3 + 11 * 1.3 * textScale + 6;
        final rowHeight = artworkHeight + textBlock;
        return GridView.builder(
          padding: EdgeInsets.fromLTRB(padding, 4, padding, 28),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            crossAxisSpacing: spacing,
            mainAxisSpacing: spacing + 4,
            mainAxisExtent: rowHeight,
          ),
          itemCount: _items.length,
          itemBuilder: (context, index) {
            final item = _items[index];
            return _CollectionItemTile(
              key: ValueKey('collection-item-${item.mediaId}'),
              item: item,
              width: cardWidth,
              artworkHeight: artworkHeight,
              largeCards: largeCards,
              busy: _busy,
              onOpen: (card) => unawaited(_openItem(item, card)),
              onRemove: () => unawaited(_removeItem(item)),
            );
          },
        );
      },
    );
  }
}

/// Poster tile of a title saved in a collection. Shows a gradient placeholder
/// when the card snapshot is corrupt/missing and only opens playable cards.
class _CollectionItemTile extends StatefulWidget {
  const _CollectionItemTile({
    super.key,
    required this.item,
    required this.width,
    required this.artworkHeight,
    required this.largeCards,
    required this.busy,
    required this.onOpen,
    required this.onRemove,
  });

  final CollectionItem item;
  final double width;
  final double artworkHeight;
  final bool largeCards;
  final bool busy;
  final ValueChanged<MediaCard> onOpen;
  final VoidCallback onRemove;

  @override
  State<_CollectionItemTile> createState() => _CollectionItemTileState();
}

class _CollectionItemTileState extends State<_CollectionItemTile> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final scheme = theme.colorScheme;
    final item = widget.item;
    final card = item.toMediaCard();
    final displayCard =
        card ??
        MediaCard(
          id: item.mediaId,
          mediaType: item.mediaType,
          category: '',
          title: item.title,
          posterUrl: item.posterUrl,
          backdropUrl: item.backdropUrl,
          year: item.year,
        );
    final meta = <String>[
      if (displayCard.mediaType.isNotEmpty) displayCard.typeLabel,
      if (displayCard.year > 0) '${displayCard.year}',
    ].join(' • ');
    final radius = BorderRadius.circular(OmniTheme.posterRadius);
    return Material(
      type: MaterialType.transparency,
      child: InkWell(
        onTap: card == null ? null : () => widget.onOpen(card),
        onFocusChange: (value) {
          if (value != _focused) setState(() => _focused = value);
        },
        borderRadius: radius,
        focusColor: scheme.primary.withValues(alpha: 0.14),
        hoverColor: scheme.primary.withValues(alpha: 0.08),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            SizedBox(
              width: widget.width,
              height: widget.artworkHeight,
              child: Stack(
                children: <Widget>[
                  Positioned.fill(
                    child: Stack(
                      fit: StackFit.expand,
                      children: <Widget>[
                        PosterArtwork(
                          card: displayCard,
                          width: widget.width,
                          height: widget.artworkHeight,
                          radius: OmniTheme.posterRadius,
                          showRating: card != null,
                          showAgeBadge: false,
                        ),
                        if (card == null)
                          Positioned(
                            left: 8,
                            top: 8,
                            child: Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 8,
                                vertical: 4,
                              ),
                              decoration: BoxDecoration(
                                color: const Color(0x9905060B),
                                borderRadius: BorderRadius.circular(
                                  OmniRadii.pill,
                                ),
                                border: Border.all(
                                  color: Colors.white.withValues(alpha: 0.24),
                                ),
                              ),
                              child: const Text(
                                'Нет данных',
                                style: TextStyle(
                                  color: Colors.white,
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                          ),
                        if (_focused)
                          IgnorePointer(
                            child: DecoratedBox(
                              decoration: BoxDecoration(
                                borderRadius: radius,
                                border: Border.all(
                                  color: palette.focusRing,
                                  width: OmniSizes.focusRingWidth,
                                ),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  Positioned(
                    top: 4,
                    right: 4,
                    child: IconButton(
                      key: ValueKey('collection-item-remove-${item.mediaId}'),
                      tooltip: 'Убрать из коллекции',
                      onPressed: widget.busy ? null : widget.onRemove,
                      icon: const Icon(Icons.close_rounded, size: 18),
                      style: IconButton.styleFrom(
                        foregroundColor: Colors.white,
                        backgroundColor: const Color(0x9905060B),
                        hoverColor: Colors.white.withValues(alpha: 0.16),
                        minimumSize: const Size(44, 44),
                        padding: const EdgeInsets.all(10),
                        shape: const CircleBorder(),
                        side: BorderSide(
                          color: Colors.white.withValues(alpha: 0.24),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 8),
            Text(
              displayCard.title,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.titleSmall?.copyWith(
                fontSize: widget.largeCards ? 16 : 14,
                fontWeight: FontWeight.w700,
              ),
            ),
            if (meta.isNotEmpty) ...<Widget>[
              const SizedBox(height: 3),
              Text(
                meta,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// Translucent glass surface with hover/focus feedback and a visible D-Pad
/// focus ring around tappable cards.
class _FocusGlassCard extends StatefulWidget {
  const _FocusGlassCard({
    required this.child,
    this.onTap,
    this.padding = const EdgeInsets.all(12),
    this.radius = OmniRadii.panel,
  });

  final Widget child;
  final VoidCallback? onTap;
  final EdgeInsetsGeometry padding;
  final double radius;

  @override
  State<_FocusGlassCard> createState() => _FocusGlassCardState();
}

class _FocusGlassCardState extends State<_FocusGlassCard> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final palette = OmniTheme.paletteOf(context);
    final scheme = Theme.of(context).colorScheme;
    final radius = BorderRadius.circular(widget.radius);
    final base = OmniTheme.glassDecoration(
      context,
      radius: widget.radius,
      borderColor: _focused ? palette.focusRing : null,
    );
    final decoration = _focused
        ? base.copyWith(
            border: Border.all(
              color: palette.focusRing,
              width: OmniSizes.focusRingWidth,
            ),
            boxShadow: <BoxShadow>[
              ...OmniTheme.focusGlow(palette),
              ...?base.boxShadow,
            ],
          )
        : base;
    return AnimatedContainer(
      duration: OmniTheme.lowPower() ? Duration.zero : OmniMotion.fast,
      curve: OmniMotion.standard,
      decoration: decoration,
      child: ClipRRect(
        borderRadius: radius,
        child: Material(
          type: MaterialType.transparency,
          child: InkWell(
            onTap: widget.onTap,
            onFocusChange: (value) {
              if (value != _focused) setState(() => _focused = value);
            },
            borderRadius: radius,
            focusColor: scheme.primary.withValues(alpha: 0.12),
            hoverColor: scheme.primary.withValues(alpha: 0.08),
            child: Padding(padding: widget.padding, child: widget.child),
          ),
        ),
      ),
    );
  }
}
