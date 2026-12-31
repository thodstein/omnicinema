import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../data/library_repository.dart';
import '../design_tokens.dart';

/// Opens the collection picker sheet for [card]: toggles membership in the
/// profile's collections and creates a new collection inline.
Future<void> showMediaDetailCollectionPicker(
  BuildContext context, {
  required LibraryRepository library,
  required String profileType,
  required MediaCard card,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (_) => MediaDetailCollectionPicker(
      library: library,
      profileType: profileType,
      card: card,
    ),
  );
}

/// Bottom sheet listing the profile's collections with checkboxes to add or
/// remove [card], plus an inline "new collection" field.
///
/// Адаптировано из moonfin
/// `lib/ui/screens/detail/nouveau/collection/nouveau_collection_section.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10) — collection picker with inline create
/// action adapted to the OmniCinema library repository.
class MediaDetailCollectionPicker extends StatefulWidget {
  const MediaDetailCollectionPicker({
    super.key,
    required this.library,
    required this.profileType,
    required this.card,
  });

  final LibraryRepository library;
  final String profileType;
  final MediaCard card;

  @override
  State<MediaDetailCollectionPicker> createState() =>
      _MediaDetailCollectionPickerState();
}

class _MediaDetailCollectionPickerState
    extends State<MediaDetailCollectionPicker> {
  final TextEditingController _nameController = TextEditingController();
  List<CollectionRecord> _collections = const <CollectionRecord>[];
  Set<String> _memberOf = <String>{};
  final Set<String> _busyIds = <String>{};
  bool _loading = true;
  bool _creating = false;
  String? _loadError;
  String? _createError;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    _nameController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _loadError = null;
    });
    try {
      final results = await Future.wait<Object>(<Future<Object>>[
        widget.library.listCollections(widget.profileType),
        widget.library.collectionsForMedia(widget.profileType, widget.card.id),
      ]);
      if (!mounted) return;
      setState(() {
        _collections = results[0] as List<CollectionRecord>;
        _memberOf = Set<String>.from(results[1] as Set<String>);
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadError = 'Не удалось загрузить коллекции: ${_errorMessage(e)}';
        _loading = false;
      });
    }
  }

  static String _errorMessage(Object error) {
    if (error is StateError) return error.message.toString();
    if (error is ArgumentError) {
      final message = error.message;
      return message == null || message.toString().trim().isEmpty
          ? 'Некорректное значение'
          : message.toString();
    }
    return error.toString();
  }

  static String _itemCountLabel(int count) {
    final mod10 = count % 10;
    final mod100 = count % 100;
    final word = (mod10 == 1 && mod100 != 11)
        ? 'тайтл'
        : ((mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14))
              ? 'тайтла'
              : 'тайтлов');
    return '$count $word';
  }

  void _snack(String text) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(text)));
  }

  CollectionRecord _withCount(CollectionRecord record, int count) {
    return CollectionRecord(
      id: record.id,
      name: record.name,
      createdAtMs: record.createdAtMs,
      updatedAtMs: record.updatedAtMs,
      itemCount: count < 0 ? 0 : count,
    );
  }

  Future<void> _toggleCollection(CollectionRecord collection) async {
    if (_busyIds.contains(collection.id)) return;
    final isMember = _memberOf.contains(collection.id);
    setState(() => _busyIds.add(collection.id));
    try {
      if (isMember) {
        final removed = await widget.library.removeFromCollection(
          widget.profileType,
          collection.id,
          widget.card.id,
        );
        if (!mounted) return;
        if (removed) {
          setState(() {
            _memberOf = <String>{..._memberOf}..remove(collection.id);
            _collections = <CollectionRecord>[
              for (final record in _collections)
                if (record.id == collection.id)
                  _withCount(record, record.itemCount - 1)
                else
                  record,
            ];
          });
        }
        _snack(
          removed
              ? 'Удалено из коллекции «${collection.name}»'
              : 'Тайтла уже нет в этой коллекции',
        );
      } else {
        final added = await widget.library.addToCollection(
          widget.profileType,
          collection.id,
          widget.card,
        );
        if (!mounted) return;
        if (added) {
          setState(() {
            _memberOf = <String>{..._memberOf, collection.id};
            _collections = <CollectionRecord>[
              for (final record in _collections)
                if (record.id == collection.id)
                  _withCount(record, record.itemCount + 1)
                else
                  record,
            ];
          });
        }
        _snack(
          added
              ? 'Добавлено в коллекцию «${collection.name}»'
              : 'Тайтл уже в этой коллекции',
        );
      }
    } on StateError catch (e) {
      _snack(_errorMessage(e));
    } on ArgumentError catch (e) {
      _snack(_errorMessage(e));
    } catch (e) {
      _snack('Не удалось изменить коллекцию: $e');
    } finally {
      if (mounted) setState(() => _busyIds.remove(collection.id));
    }
  }

  Future<void> _createCollection() async {
    if (_creating) return;
    final name = _nameController.text.trim();
    if (name.isEmpty) {
      setState(() => _createError = 'Введите название коллекции');
      return;
    }
    if (name.length > LibraryRepository.maxCollectionNameLength) {
      setState(() {
        _createError =
            'Название коллекции слишком длинное (максимум '
            '${LibraryRepository.maxCollectionNameLength} символов)';
      });
      return;
    }
    setState(() {
      _creating = true;
      _createError = null;
    });
    try {
      final created = await widget.library.createCollection(
        widget.profileType,
        name,
      );
      var added = false;
      try {
        added = await widget.library.addToCollection(
          widget.profileType,
          created.id,
          widget.card,
        );
      } catch (_) {
        added = false;
      }
      if (!mounted) return;
      setState(() {
        _collections = <CollectionRecord>[
          _withCount(created, added ? 1 : 0),
          ..._collections,
        ];
        if (added) _memberOf = <String>{..._memberOf, created.id};
        _nameController.clear();
        _creating = false;
      });
      _snack(
        added
            ? 'Коллекция «${created.name}» создана — тайтл добавлен'
            : 'Коллекция «${created.name}» создана',
      );
    } on StateError catch (e) {
      if (mounted) {
        setState(() {
          _creating = false;
          _createError = _errorMessage(e);
        });
      }
    } on ArgumentError catch (e) {
      if (mounted) {
        setState(() {
          _creating = false;
          _createError = _errorMessage(e);
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _creating = false;
          _createError = 'Не удалось создать коллекцию: $e';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(
                    Icons.playlist_add_rounded,
                    color: scheme.primary,
                    size: OmniSizes.iconMd,
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      'В коллекцию',
                      style: theme.textTheme.titleLarge?.copyWith(
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                ],
              ),
              Padding(
                padding: const EdgeInsets.only(top: 2, bottom: 10),
                child: Text(
                  widget.card.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
              if (_loading)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 20),
                  child: Row(
                    children: <Widget>[
                      const SizedBox(
                        width: 18,
                        height: 18,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      ),
                      const SizedBox(width: 10),
                      Text(
                        'Загрузка коллекций…',
                        style: theme.textTheme.bodyMedium?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                )
              else if (_loadError != null)
                Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Text(
                      _loadError!,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: scheme.error,
                      ),
                    ),
                    const SizedBox(height: 8),
                    OutlinedButton.icon(
                      key: const ValueKey<String>('collection-picker-retry'),
                      onPressed: () => unawaited(_load()),
                      icon: const Icon(Icons.refresh, size: 18),
                      label: const Text('Повторить'),
                    ),
                  ],
                )
              else if (_collections.isEmpty)
                Container(
                  key: const ValueKey<String>('collection-picker-empty'),
                  padding: const EdgeInsets.all(14),
                  decoration: BoxDecoration(
                    color: scheme.surfaceContainerHigh.withValues(alpha: 0.55),
                    borderRadius: BorderRadius.circular(OmniRadii.control),
                  ),
                  child: Text(
                    'Коллекций пока нет — создайте первую ниже.',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                )
              else
                ConstrainedBox(
                  constraints: const BoxConstraints(maxHeight: 260),
                  child: ListView(
                    shrinkWrap: true,
                    children: <Widget>[
                      for (final collection in _collections)
                        CheckboxListTile(
                          key: ValueKey<String>(
                            'collection-pick-${collection.id}',
                          ),
                          value: _memberOf.contains(collection.id),
                          onChanged: _busyIds.contains(collection.id)
                              ? null
                              : (_) => unawaited(_toggleCollection(collection)),
                          contentPadding: EdgeInsets.zero,
                          controlAffinity: ListTileControlAffinity.leading,
                          title: Text(
                            collection.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          subtitle: Text(
                            _itemCountLabel(collection.itemCount),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                    ],
                  ),
                ),
              const SizedBox(height: 12),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      key: const ValueKey<String>(
                        'collection-create-inline-field',
                      ),
                      controller: _nameController,
                      textInputAction: TextInputAction.done,
                      onSubmitted: (_) => unawaited(_createCollection()),
                      maxLength: LibraryRepository.maxCollectionNameLength,
                      buildCounter: (
                        context, {
                        required currentLength,
                        required isFocused,
                        maxLength,
                      }) => null,
                      inputFormatters: <TextInputFormatter>[
                        LengthLimitingTextInputFormatter(
                          LibraryRepository.maxCollectionNameLength,
                        ),
                      ],
                      decoration: InputDecoration(
                        labelText: 'Новая коллекция',
                        hintText: 'Например, «На выходные»',
                        isDense: true,
                        errorText: _createError,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: FilledButton(
                      key: const ValueKey<String>(
                        'collection-create-inline-submit',
                      ),
                      onPressed: _creating
                          ? null
                          : () => unawaited(_createCollection()),
                      child: _creating
                          ? const SizedBox(
                              width: 18,
                              height: 18,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Text('Создать'),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
