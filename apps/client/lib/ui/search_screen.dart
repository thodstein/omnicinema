import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../api/hub_models.dart';
import '../api/omni_hub_client.dart' show HubApiException;
import '../core/app_config.dart';
import '../data/library_repository.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/downloads/download_manager.dart';
import '../features/downloads/smart_downloads.dart';
import '../features/localization/localization_controller.dart';
import '../features/player/player_opener.dart';
import '../features/profiles/profile_controller.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';
import 'media_detail_screen.dart';
import 'media_widgets.dart';
import 'omni_components.dart';
import 'theme.dart';
import 'tv_keyboard.dart';

// Адаптировано из donors/fladder/lib/screens/search/search_screen.dart и
// donors/streamyfin/components/search/TVSearchPage.tsx (docs/11_OPEN_SOURCE_DONORS.md §10)
/// Full-text catalog search: debounced query with Russian labels, category
/// chips, recent-search history, people results with an in-page works view
/// and deep links into the media detail route.
///
/// Works as a top-level shell tab (mobile/desktop/TV) and as a standalone
/// screen. All inputs (touch, mouse, keyboard `Ctrl/Cmd+K`, D-Pad) are
/// supported and every state (loading, empty, error + «Повторить», Hub not
/// connected) is rendered explicitly.
class SearchScreen extends StatefulWidget {
  const SearchScreen({
    super.key,
    required this.catalog,
    this.localization,
    this.library,
    this.downloads,
    this.profiles,
    this.playerOpener,
    this.smartDownloads,
    this.initialQuery = '',
    this.externalQueries,
    this.debounce = const Duration(milliseconds: 360),
    this.autofocus = false,
    this.tvHints,
  });

  final CatalogController catalog;
  final LocalizationController? localization;
  final LibraryRepository? library;
  final DownloadManager? downloads;
  final ProfileController? profiles;
  final PlayerOpener? playerOpener;
  final SmartDownloadService? smartDownloads;

  /// Query searched immediately on first build (e.g. restored search tab).
  final String initialQuery;

  /// Stream of queries coming from the shell/TV voice search; each event is
  /// applied immediately without debounce.
  final Stream<String>? externalQueries;

  /// Debounce window of live typing (default 360 ms).
  final Duration debounce;

  /// Requests keyboard focus for the search field when the screen becomes
  /// active (used by the shell when the Поиск tab is selected and by the
  /// standalone route opened from Home).
  final bool autofocus;

  /// Overrides visibility of the TV D-Pad hint below the search field
  /// (defaults to [AppConfig.isTvVariant]); injectable for tests.
  final bool? tvHints;

  @override
  State<SearchScreen> createState() => _SearchScreenState();
}

class _SearchScreenState extends State<SearchScreen> {
  static const String _hubNotConnected = 'Сначала настройте подключение к Hub';

  static const _standardCategories = <({String value, String label})>[
    (value: '', label: 'Все'),
    (value: 'movies', label: 'Фильмы'),
    (value: 'series', label: 'Сериалы'),
    (value: 'doramas', label: 'Дорамы'),
    (value: 'anime', label: 'Аниме'),
    (value: 'kids', label: 'Детям'),
    (value: 'concerts', label: 'Концерты'),
    (value: 'clips', label: 'Клипы'),
  ];

  static const _kidsCategories = <({String value, String label})>[
    (value: '', label: 'Все'),
    (value: 'movies', label: 'Мультфильмы'),
    (value: 'series', label: 'Сериалы'),
    (value: 'kids', label: 'Детям'),
  ];

  final TextEditingController _controller = TextEditingController();
  final FocusNode _focusNode = FocusNode(debugLabel: 'search-field');
  bool _tvKeyboardOpen = false;
  bool _tvHardwareTyped = false;

  /// Root focus node of the screen: never focusable itself, tracks whether
  /// any interactive element of the screen owns the focus (used to restore
  /// focus when a focused result disappears after a content change).
  final FocusNode _rootFocusNode = FocusNode(
    debugLabel: 'search-root',
    canRequestFocus: false,
    skipTraversal: true,
  );

  // Anchors of the first interactive element of each content region. D-Pad
  // DOWN from the search field resolves the real [FocusNode] under the
  // highest-priority anchor and moves focus there.
  final GlobalKey _resultsAnchor = GlobalKey(
    debugLabel: 'search-results-anchor',
  );
  final GlobalKey _peopleAnchor = GlobalKey(debugLabel: 'search-people-anchor');
  final GlobalKey _categoriesAnchor = GlobalKey(
    debugLabel: 'search-categories-anchor',
  );
  final GlobalKey _discoveryAnchor = GlobalKey(
    debugLabel: 'search-discovery-anchor',
  );
  final GlobalKey _retryAnchor = GlobalKey(debugLabel: 'search-retry-anchor');
  final GlobalKey _personBackAnchor = GlobalKey(
    debugLabel: 'search-person-back-anchor',
  );
  final GlobalKey _personWorksAnchor = GlobalKey(
    debugLabel: 'search-person-works-anchor',
  );
  final GlobalKey _personRetryAnchor = GlobalKey(
    debugLabel: 'search-person-retry-anchor',
  );

  Timer? _debounceTimer;
  StreamSubscription<String>? _externalSub;

  List<MediaPerson> _people = const [];
  List<String> _history = const [];
  String _draft = '';
  String _activeQuery = '';
  String _completedQuery = '';
  String _category = '';
  bool _peopleLoading = false;
  bool _historyLoading = false;
  int _historySeq = 0;
  int _searchSeq = 0;
  int _peopleSeq = 0;

  MediaPerson? _selectedPerson;
  PersonWorks? _personWorks;
  bool _personLoading = false;
  String? _personError;
  int _personSeq = 0;

  late String _profile;
  late bool _kids;
  late bool _connected;

  bool _computeKids() {
    final profiles = widget.profiles;
    if (profiles != null && profiles.isKids) return true;
    return widget.catalog.profileType == 'kids';
  }

  @override
  void initState() {
    super.initState();
    _profile = widget.catalog.profileType;
    _kids = _computeKids();
    _connected = widget.catalog.connected;
    widget.catalog.addListener(_onCatalogChanged);
    widget.profiles?.addListener(_onCatalogChanged);
    _bindExternal(widget.externalQueries);
    unawaited(_loadHistory());
    final initial = widget.initialQuery.trim();
    if (initial.isNotEmpty) {
      _controller.text = initial;
      _draft = initial;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        unawaited(_runSearch(initial, forceHistory: true));
      });
    }
    if (widget.autofocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _focusNode.requestFocus();
      });
    }
  }

  @override
  void didUpdateWidget(covariant SearchScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.catalog != widget.catalog) {
      oldWidget.catalog.removeListener(_onCatalogChanged);
      widget.catalog.addListener(_onCatalogChanged);
      _profile = widget.catalog.profileType;
      _kids = _computeKids();
      _connected = widget.catalog.connected;
      unawaited(_loadHistory());
    }
    if (oldWidget.profiles != widget.profiles) {
      oldWidget.profiles?.removeListener(_onCatalogChanged);
      widget.profiles?.addListener(_onCatalogChanged);
      _kids = _computeKids();
    }
    if (oldWidget.library != widget.library) {
      unawaited(_loadHistory());
    }
    if (oldWidget.externalQueries != widget.externalQueries) {
      _bindExternal(widget.externalQueries);
    }
    if (widget.autofocus && !oldWidget.autofocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _focusNode.requestFocus();
      });
    }
    if (_tvKeyboardOpen && !_tvMode) {
      _tvKeyboardOpen = false;
    }
  }

  @override
  void dispose() {
    _debounceTimer?.cancel();
    _externalSub?.cancel();
    widget.catalog.removeListener(_onCatalogChanged);
    widget.profiles?.removeListener(_onCatalogChanged);
    _controller.dispose();
    _focusNode.dispose();
    _rootFocusNode.dispose();
    super.dispose();
  }

  void _bindExternal(Stream<String>? stream) {
    _externalSub?.cancel();
    _externalSub = stream?.listen((value) {
      final query = value.trim();
      if (query.isEmpty || !mounted) return;
      _controller.text = query;
      _controller.selection = TextSelection.collapsed(offset: query.length);
      _draft = query;
      unawaited(_runSearch(query, forceHistory: true));
    });
  }

  bool get _isKids => _kids || _computeKids();

  bool get _tvMode => widget.tvHints ?? AppConfig.isTvVariant;

  List<({String value, String label})> get _categories =>
      _isKids ? _kidsCategories : _standardCategories;

  void _onCatalogChanged() {
    if (!mounted) return;
    final catalog = widget.catalog;
    final profile = catalog.profileType;
    final kids = _computeKids();
    final connected = catalog.connected;
    if (profile != _profile || kids != _kids || connected != _connected) {
      final profileChanged = profile != _profile || kids != _kids;
      _profile = profile;
      _kids = kids;
      _connected = connected;
      if (profileChanged) {
        _completedQuery = '';
        _peopleSeq++;
        _personSeq++;
        _people = const [];
        _peopleLoading = false;
        _selectedPerson = null;
        _personWorks = null;
        _personLoading = false;
        _personError = null;
        // Search history is profile-scoped: clear it immediately so the
        // previous profile's queries never flash in the Kids profile while
        // the new history request is in flight (or if it fails).
        _historySeq++;
        _history = const [];
        _historyLoading = false;
        if (_category.isNotEmpty &&
            !_categories.any((c) => c.value == _category)) {
          _category = '';
        }
        unawaited(_loadHistory());
        final active = _activeQuery.trim();
        if (active.isNotEmpty && !_kids && active.length >= 2) {
          final peopleSeq = ++_peopleSeq;
          _peopleLoading = true;
          unawaited(_loadPeople(active, peopleSeq));
        }
      }
      if (!connected) _completedQuery = '';
      setState(() {});
      return;
    }
    final active = _activeQuery.trim();
    if (active.isNotEmpty &&
        !catalog.searching &&
        catalog.searchQuery.trim() == active &&
        _completedQuery != active) {
      _completedQuery = active;
      if (!_kids && active.length >= 2 && _people.isEmpty && !_peopleLoading) {
        final peopleSeq = ++_peopleSeq;
        _peopleLoading = true;
        unawaited(_loadPeople(active, peopleSeq));
      }
      setState(() {});
    }
  }

  void _applyQuery(String raw) {
    final query = raw.trim();
    if (query.isEmpty) return;
    _controller.text = query;
    _controller.selection = TextSelection.collapsed(offset: query.length);
    _draft = query;
    unawaited(_runSearch(query, forceHistory: true));
  }

  void _onChanged(String value) {
    _debounceTimer?.cancel();
    setState(() => _draft = value);
    final query = value.trim();
    if (query.isEmpty) {
      _searchSeq++;
      _peopleSeq++;
      _personSeq++;
      _completedQuery = '';
      final needsClear =
          _activeQuery.isNotEmpty ||
          _people.isNotEmpty ||
          _peopleLoading ||
          _selectedPerson != null ||
          _personWorks != null;
      if (needsClear) {
        setState(() {
          _activeQuery = '';
          _people = const [];
          _peopleLoading = false;
          _selectedPerson = null;
          _personWorks = null;
          _personLoading = false;
          _personError = null;
        });
      }
      if (widget.catalog.searchQuery.trim().isNotEmpty) {
        widget.catalog.clearSearch();
      }
      return;
    }
    _debounceTimer = Timer(widget.debounce, () {
      if (!mounted) return;
      unawaited(_runSearch(query));
    });
  }

  void _onSubmitted(String value) {
    final query = value.trim();
    if (query.isEmpty) return;
    _controller.text = query;
    _controller.selection = TextSelection.collapsed(offset: query.length);
    _draft = query;
    unawaited(_runSearch(query, forceHistory: true));
    _hideKeyboard();
  }

  /// On Android TV the on-screen keyboard owns the D-Pad while it is visible:
  /// hide it after a submitted query so DOWN moves focus to the results and
  /// Back returns to the field instead of being consumed by the IME.
  void _hideKeyboard() {
    unawaited(SystemChannels.textInput.invokeMethod<void>('TextInput.hide'));
  }

  /// Opens the in-panel TV keyboard ([TvKeyboardPanel]). Only used in TV mode:
  /// the search field is read-only there, so the system IME is never summoned.
  void _openTvKeyboard() {
    if (!_tvMode || _tvKeyboardOpen) return;
    _hideKeyboard();
    _tvHardwareTyped = false;
    setState(() => _tvKeyboardOpen = true);
  }

  /// Closes the TV keyboard and returns focus to the search field. The typed
  /// query is always preserved.
  void _closeTvKeyboard() {
    if (!_tvKeyboardOpen) return;
    setState(() => _tvKeyboardOpen = false);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (_focusNode.context != null) _focusNode.requestFocus();
      // The PopScope canPop value was computed before focus settled on the
      // field; rebuild once so the next system BACK is intercepted (clear or
      // return to the field) instead of popping the screen on a D-Pad TV where
      // there is no IME focus event to trigger another frame.
      if (mounted) setState(() {});
    });
  }

  void _setSearchText(String next) {
    _controller.value = TextEditingValue(
      text: next,
      selection: TextSelection.collapsed(offset: next.length),
    );
    _onChanged(next);
  }

  void _appendSearchText(String text) {
    if (text.isEmpty) return;
    _setSearchText('${_controller.text}$text');
  }

  void _deleteLastSearchChar() {
    final current = _controller.text;
    if (current.isEmpty) return;
    _setSearchText(current.characters.skipLast(1).toString());
  }

  bool _isPrintableCharacter(String? char) {
    if (char == null || char.isEmpty) return false;
    for (final rune in char.runes) {
      if (rune < 0x20 || rune == 0x7F) return false;
    }
    return true;
  }

  void _onFieldTap() {
    if (!_tvMode) return;
    _openTvKeyboard();
  }

  void _onTvKeyChar(String char) {
    if (!_tvMode) return;
    _appendSearchText(char);
  }

  void _onTvKeyBackspace() {
    if (!_tvMode) return;
    _deleteLastSearchChar();
  }

  void _onTvKeyClear() {
    if (!_tvMode) return;
    _clearQuery();
  }

  void _onTvKeySubmit() {
    if (!_tvMode) return;
    _onSubmitted(_controller.text);
    _closeTvKeyboard();
  }

  void _onTvKeyClose() {
    _closeTvKeyboard();
  }

  void _clear() {
    _clearQuery();
    if (!mounted) return;
    if (_tvKeyboardOpen) {
      _closeTvKeyboard();
      return;
    }
    _focusNode.requestFocus();
  }

  void _clearQuery() {
    _debounceTimer?.cancel();
    _searchSeq++;
    _peopleSeq++;
    _personSeq++;
    _controller.clear();
    _completedQuery = '';
    _tvHardwareTyped = false;
    setState(() {
      _draft = '';
      _activeQuery = '';
      _people = const [];
      _peopleLoading = false;
      _selectedPerson = null;
      _personWorks = null;
      _personLoading = false;
      _personError = null;
    });
    if (widget.catalog.searchQuery.trim().isNotEmpty) {
      widget.catalog.clearSearch();
    }
  }

  Future<void> _runSearch(String raw, {bool forceHistory = false}) async {
    _debounceTimer?.cancel();
    // While the TV keyboard owns the focus, content recovery must not race
    // with closing the panel: closing explicitly restores focus to the field.
    final hadFocus = _rootFocusNode.hasFocus && !_tvKeyboardOpen;
    final query = raw.trim();
    final seq = ++_searchSeq;
    if (query.isEmpty) {
      _completedQuery = '';
      setState(() {
        _activeQuery = '';
        _people = const [];
        _peopleLoading = false;
        _selectedPerson = null;
        _personWorks = null;
        _personLoading = false;
        _personError = null;
      });
      if (widget.catalog.searchQuery.trim().isNotEmpty) {
        widget.catalog.clearSearch();
      }
      _recoverFocusAfterContentChange(hadFocus);
      return;
    }
    final kids = _isKids;
    final fetchPeople = !kids && query.length >= 2;
    _personSeq++;
    _completedQuery = '';
    setState(() {
      _activeQuery = query;
      _people = const [];
      _peopleLoading = fetchPeople;
      _selectedPerson = null;
      _personWorks = null;
      _personLoading = false;
      _personError = null;
    });
    _recoverFocusAfterContentChange(hadFocus);
    if (fetchPeople) {
      final peopleSeq = ++_peopleSeq;
      unawaited(_loadPeople(query, peopleSeq));
    } else {
      _peopleSeq++;
    }
    await widget.catalog.search(query);
    if (!mounted || seq != _searchSeq) return;
    final error = widget.catalog.error;
    if (error != null && error.trim().isNotEmpty) {
      setState(() => _completedQuery = query);
      _recoverFocusAfterContentChange(hadFocus);
      return;
    }
    setState(() => _completedQuery = query);
    _recoverFocusAfterContentChange(hadFocus);
    if (forceHistory || widget.catalog.searchQuery.trim() == query) {
      await _rememberSearch(query);
    }
  }

  Future<void> _loadPeople(String query, int seq) async {
    try {
      final people = await widget.catalog.searchPeople(query, limit: 10);
      if (!mounted || seq != _peopleSeq) return;
      setState(() {
        _people = _isKids ? const [] : people;
        _peopleLoading = false;
      });
    } catch (_) {
      // People search is an optional enrichment: failures must never break
      // film/series results.
      if (!mounted || seq != _peopleSeq) return;
      setState(() {
        _people = const [];
        _peopleLoading = false;
      });
    }
  }

  Future<void> _loadHistory() async {
    final seq = ++_historySeq;
    final profile = _profile;
    final library = widget.library;
    if (library == null) {
      if (mounted && _history.isNotEmpty) {
        setState(() => _history = const []);
      }
      return;
    }
    setState(() => _historyLoading = true);
    try {
      final history = await library.recentSearches(profile, limit: 8);
      if (!mounted ||
          seq != _historySeq ||
          profile != widget.catalog.profileType) {
        return;
      }
      setState(() {
        _history = history;
        _historyLoading = false;
      });
    } catch (_) {
      if (!mounted || seq != _historySeq) return;
      setState(() {
        _history = const [];
        _historyLoading = false;
      });
    }
  }

  Future<void> _rememberSearch(String query) async {
    final library = widget.library;
    if (library == null) return;
    try {
      final next = await library.recordSearch(_profile, query, limit: 8);
      if (!mounted) return;
      if (_profile != widget.catalog.profileType) return;
      setState(() => _history = next);
    } catch (_) {
      // Search history is a convenience and must never block search.
    }
  }

  Future<void> _clearHistory() async {
    final library = widget.library;
    if (library == null) return;
    try {
      await library.clearSearchHistory(_profile);
    } catch (_) {
      // Ignore local persistence failures.
    }
    if (!mounted) return;
    setState(() => _history = const []);
  }

  Future<void> _openPerson(MediaPerson person) async {
    final seq = ++_personSeq;
    final hadFocus = _rootFocusNode.hasFocus;
    setState(() {
      _selectedPerson = person;
      _personWorks = null;
      _personLoading = true;
      _personError = null;
    });
    _recoverFocusAfterContentChange(hadFocus);
    try {
      final works = await widget.catalog.loadPersonWorks(person.id, limit: 18);
      if (!mounted || seq != _personSeq) return;
      setState(() {
        _personWorks = works;
        final detailed = works.person;
        if (detailed != null &&
            (detailed.name.trim().isNotEmpty ||
                detailed.profileUrl.trim().isNotEmpty)) {
          _selectedPerson = detailed;
        }
        _personLoading = false;
      });
    } on HubApiException catch (e) {
      if (!mounted || seq != _personSeq) return;
      setState(() {
        _personLoading = false;
        _personError = e.message;
      });
    } catch (e) {
      if (!mounted || seq != _personSeq) return;
      setState(() {
        _personLoading = false;
        _personError = 'Не удалось загрузить работы персоны: $e';
      });
    }
  }

  void _closePerson() {
    _personSeq++;
    final hadFocus = _rootFocusNode.hasFocus;
    setState(() {
      _selectedPerson = null;
      _personWorks = null;
      _personLoading = false;
      _personError = null;
    });
    _recoverFocusAfterContentChange(hadFocus);
  }

  Future<void> _openCard(MediaCard card) async {
    await openMediaDetail(
      context,
      card: card,
      catalog: widget.catalog,
      library: widget.library,
      localization: widget.localization,
      downloads: widget.downloads,
      profiles: widget.profiles,
      playerOpener: widget.playerOpener,
      smartDownloads: widget.smartDownloads,
    );
  }

  void _retry() {
    final query = _activeQuery.isNotEmpty ? _activeQuery : _draft.trim();
    if (query.isEmpty) return;
    unawaited(_runSearch(query, forceHistory: true));
  }

  KeyEventResult _onRootKey(FocusNode node, KeyEvent event) {
    if (event is KeyDownEvent) {
      final key = event.logicalKey;
      if ((HardwareKeyboard.instance.isControlPressed ||
              HardwareKeyboard.instance.isMetaPressed) &&
          key == LogicalKeyboardKey.keyK) {
        _focusNode.requestFocus();
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.escape ||
          key == LogicalKeyboardKey.goBack ||
          key == LogicalKeyboardKey.browserBack) {
        return _handleBackKey();
      }
    }
    return KeyEventResult.ignored;
  }

  /// BACK/escape on TV and keyboard: from a result it returns focus to the
  /// search field, from a filled field it clears the query. When the field is
  /// already focused and empty the event is ignored so the system can close
  /// the IME or leave the screen.
  KeyEventResult _handleBackKey() {
    if (_tvKeyboardOpen) {
      _closeTvKeyboard();
      return KeyEventResult.handled;
    }
    if (!_focusNode.hasFocus) {
      _focusNode.requestFocus();
      return KeyEventResult.handled;
    }
    if (_controller.text.isNotEmpty || _draft.trim().isNotEmpty) {
      _clear();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  /// D-Pad/keyboard DOWN on the search field: moves focus to the first
  /// interactive element of the results below (result grid → people → category
  /// chips → discovery chips → retry). Returns ignored when nothing focusable
  /// exists below so the platform handles the key.
  ///
  /// In TV mode the field itself is read-only: OK/Enter opens the on-screen
  /// [TvKeyboardPanel], while a hardware keyboard (USB/BT) keeps working when
  /// the panel is closed — printable characters are appended, Backspace
  /// deletes the last character and Enter submits the query.
  KeyEventResult _onFieldKey(FocusNode node, KeyEvent event) {
    if (event is KeyDownEvent &&
        _tvMode &&
        _focusNode.hasFocus &&
        !_tvKeyboardOpen) {
      final key = event.logicalKey;
      if (key == LogicalKeyboardKey.select) {
        _openTvKeyboard();
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.enter ||
          key == LogicalKeyboardKey.numpadEnter) {
        // After typing on a hardware keyboard Enter submits the query; on an
        // untouched field Enter (like OK) opens the on-screen keyboard.
        if (_tvHardwareTyped && _controller.text.isNotEmpty) {
          _onSubmitted(_controller.text);
        } else {
          _openTvKeyboard();
        }
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.backspace) {
        _tvHardwareTyped = true;
        _deleteLastSearchChar();
        return KeyEventResult.handled;
      }
      final isNavigation =
          key == LogicalKeyboardKey.escape ||
          key == LogicalKeyboardKey.goBack ||
          key == LogicalKeyboardKey.browserBack ||
          key == LogicalKeyboardKey.arrowDown ||
          key == LogicalKeyboardKey.arrowUp ||
          key == LogicalKeyboardKey.arrowLeft ||
          key == LogicalKeyboardKey.arrowRight ||
          key == LogicalKeyboardKey.tab;
      if (!isNavigation) {
        final char = event.character;
        if (_isPrintableCharacter(char)) {
          _tvHardwareTyped = true;
          _appendSearchText(char!);
          return KeyEventResult.handled;
        }
      }
    }
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey != LogicalKeyboardKey.arrowDown) {
      return KeyEventResult.ignored;
    }
    if (!_focusNode.hasFocus) return KeyEventResult.ignored;
    if (_tvKeyboardOpen) return KeyEventResult.ignored;
    if (!_focusFirstBelow()) return KeyEventResult.ignored;
    _hideKeyboard();
    return KeyEventResult.handled;
  }

  List<GlobalKey> _downTargets() {
    if (_selectedPerson != null) {
      return <GlobalKey>[
        _personWorksAnchor,
        _personBackAnchor,
        _personRetryAnchor,
      ];
    }
    return <GlobalKey>[
      _resultsAnchor,
      _peopleAnchor,
      _categoriesAnchor,
      _discoveryAnchor,
      _retryAnchor,
    ];
  }

  bool _focusFirstBelow() {
    for (final anchor in _downTargets()) {
      final node = _firstFocusNodeIn(anchor);
      if (node == null) continue;
      FocusTraversalPolicy.defaultTraversalRequestFocusCallback(node);
      return true;
    }
    if (_focusNode.context == null) return false;
    return _focusNode.focusInDirection(TraversalDirection.down);
  }

  /// Focus node of the first focusable widget inside the subtree of [anchor].
  ///
  /// Result cards and chips own their internal [FocusNode]s (they don't accept
  /// an external one), so the node is resolved from the element tree: the
  /// first [Focus] widget (not a [FocusScope]) that can take focus.
  FocusNode? _firstFocusNodeIn(GlobalKey anchor) {
    final root = anchor.currentContext;
    if (root is! Element) return null;
    FocusNode? found;

    void inspect(Element element) {
      if (found != null) return;
      final widget = element.widget;
      if (widget is Focus && widget is! FocusScope) {
        final node = _focusNodeOfFocusElement(element);
        if (node != null &&
            node.canRequestFocus &&
            !node.skipTraversal &&
            node.context != null) {
          found = node;
        }
        if (found != null) return;
      }
      element.visitChildren(inspect);
    }

    root.visitChildren(inspect);
    return found;
  }

  /// Resolves the node owned by a [Focus] widget: the widget inserts a
  /// private inherited scope directly under itself, and `Focus.maybeOf` on its
  /// child returns the node.
  FocusNode? _focusNodeOfFocusElement(Element focusElement) {
    final scopes = <Element>[];
    focusElement.visitChildren(scopes.add);
    for (final scope in scopes) {
      final children = <Element>[];
      scope.visitChildren(children.add);
      for (final child in children) {
        final node = Focus.maybeOf(child, createDependency: false);
        if (node != null) return node;
      }
    }
    return null;
  }

  /// Restores focus after a content change that may have removed the focused
  /// widget (category filter, new query, person view). Prefers the first
  /// result, then returns focus to the search field. Does nothing when the
  /// screen didn't own the focus before the change or still owns it.
  void _recoverFocusAfterContentChange(bool hadFocus) {
    if (!hadFocus) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _rootFocusNode.hasFocus) return;
      // Recover only when the focused widget disappeared and focus fell back
      // to the enclosing scope; never steal focus from another screen.
      final primary = FocusManager.instance.primaryFocus;
      if (primary != null && primary is! FocusScopeNode) return;
      final targets = _selectedPerson != null
          ? <GlobalKey>[_personWorksAnchor, _personBackAnchor]
          : <GlobalKey>[_resultsAnchor, _peopleAnchor];
      for (final anchor in targets) {
        final node = _firstFocusNodeIn(anchor);
        if (node == null) continue;
        FocusTraversalPolicy.defaultTraversalRequestFocusCallback(node);
        return;
      }
      _focusNode.requestFocus();
    });
  }

  static String _cardMeta(MediaCard card) {
    return <String>[
      card.typeLabel,
      if (card.year > 0) '${card.year}',
    ].where((part) => part.trim().isNotEmpty).join(' • ');
  }

  static bool _matchesCategory(MediaCard card, String category) {
    if (category.isEmpty) return true;
    final type = card.mediaType.trim().toLowerCase();
    final cat = card.category.trim().toLowerCase();
    switch (category) {
      case 'movies':
        return type == 'movie' || cat == 'movies' || cat == 'movie';
      case 'series':
        return type == 'series' ||
            type == 'ai_series' ||
            cat == 'series' ||
            cat == 'ai_series';
      case 'doramas':
        return type == 'dorama' || cat == 'doramas' || cat == 'dorama';
      case 'anime':
        return type == 'anime' || cat == 'anime';
      case 'kids':
        return type == 'kids' || cat == 'kids' || cat == 'children';
      case 'concerts':
        return type == 'concert' || cat == 'concerts' || cat == 'concert';
      case 'clips':
        return type == 'clip' || cat == 'clips' || cat == 'clip';
      default:
        return type == category || cat == category;
    }
  }

  static String _departmentLabel(String raw) {
    switch (raw.trim().toLowerCase()) {
      case 'acting':
        return 'Актёр';
      case 'directing':
        return 'Режиссёр';
      case 'writing':
        return 'Сценарист';
      case 'production':
        return 'Продюсер';
      case 'sound':
        return 'Звук';
      case 'camera':
        return 'Оператор';
      case 'editing':
        return 'Монтажёр';
      case 'art':
        return 'Художник';
      case 'costume & make-up':
        return 'Костюмы и грим';
      case 'visual effects':
        return 'Визуальные эффекты';
      case 'lighting':
        return 'Свет';
      case 'crew':
        return 'Съёмочная группа';
      default:
        return raw.trim();
    }
  }

  static String _initials(String name) {
    final words = name
        .trim()
        .split(RegExp(r'\s+'))
        .where((word) => word.isNotEmpty)
        .toList();
    if (words.isEmpty) return '';
    final first = words.first.characters.first;
    final second = words.length > 1 ? words[1].characters.first : '';
    return '$first$second'.toUpperCase();
  }

  List<String> _shelfSuggestions() {
    final out = <String>[];
    for (final shelf in widget.catalog.shelves) {
      for (final card in shelf.items) {
        final title = card.title.trim();
        if (title.isEmpty) continue;
        if (out.any((item) => item.toLowerCase() == title.toLowerCase())) {
          continue;
        }
        out.add(title);
        if (out.length >= 6) return out;
      }
    }
    return out;
  }

  @override
  Widget build(BuildContext context) {
    final tvMode = _tvMode;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final extra = width > OmniTheme.contentMaxWidth
            ? (width - OmniTheme.contentMaxWidth) / 2
            : 0.0;
        final side = OmniBreakpoints.gridPadding(width) + extra;
        return PopScope(
          // Android's system BACK comes through the navigator, not as a key
          // event: intercept it while a result owns focus (go back to the
          // field) or the field has text (clear the query).
          canPop: !_shouldInterceptSystemBack,
          onPopInvokedWithResult: (didPop, _) {
            if (!didPop) _handleBackKey();
          },
          child: Focus(
            focusNode: _rootFocusNode,
            onKeyEvent: _onRootKey,
            child: FocusTraversalGroup(
              policy: ReadingOrderTraversalPolicy(),
              child: OmniAmbientBackground(
                child: AnimatedBuilder(
                  animation: widget.catalog,
                  builder: (context, _) {
                    return CustomScrollView(
                      physics: const AlwaysScrollableScrollPhysics(),
                      slivers: [
                        SliverPadding(
                          padding: EdgeInsets.fromLTRB(
                            side,
                            OmniSpacing.lg,
                            side,
                            0,
                          ),
                          sliver: SliverToBoxAdapter(
                            child: _buildTitle(context),
                          ),
                        ),
                        SliverPadding(
                          padding: EdgeInsets.fromLTRB(
                            side,
                            OmniSpacing.sm,
                            side,
                            0,
                          ),
                          sliver: SliverToBoxAdapter(
                            child: _buildSearchField(context),
                          ),
                        ),
                        if (tvMode)
                          SliverPadding(
                            padding: EdgeInsets.fromLTRB(
                              side,
                              OmniSpacing.xs,
                              side,
                              0,
                            ),
                            sliver: SliverToBoxAdapter(
                              child: _buildTvHint(context),
                            ),
                          ),
                        if (tvMode && _tvKeyboardOpen)
                          SliverPadding(
                            padding: EdgeInsets.fromLTRB(
                              side,
                              OmniSpacing.md,
                              side,
                              OmniSpacing.xl,
                            ),
                            sliver: SliverToBoxAdapter(
                              child: TvKeyboardPanel(
                                key: const ValueKey('tv-keyboard'),
                                onChar: _onTvKeyChar,
                                onBackspace: _onTvKeyBackspace,
                                onClear: _onTvKeyClear,
                                onSubmit: _onTvKeySubmit,
                                onClose: _onTvKeyClose,
                              ),
                            ),
                          )
                        else
                          ..._buildContentSlivers(context, side, width),
                      ],
                    );
                  },
                ),
              ),
            ),
          ),
        );
      },
    );
  }

  bool get _shouldInterceptSystemBack {
    if (_tvKeyboardOpen) return true;
    // A filled field always consumes BACK to clear the query, wherever focus
    // rests while the on-screen keyboard closes (the post-frame focus restore
    // must never let a stray BACK pop the screen with text still typed).
    if (_controller.text.isNotEmpty || _draft.trim().isNotEmpty) return true;
    if (!_rootFocusNode.hasFocus) return false;
    if (!_focusNode.hasFocus) return true;
    return false;
  }

  Widget _buildTitle(BuildContext context) {
    final theme = Theme.of(context);
    return Row(
      children: [
        Container(
          width: 36,
          height: 36,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(OmniRadii.chip),
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [
                theme.colorScheme.primary.withValues(alpha: 0.32),
                theme.colorScheme.tertiary.withValues(alpha: 0.22),
              ],
            ),
          ),
          child: Icon(Icons.search, size: 20, color: theme.colorScheme.primary),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Semantics(
            header: true,
            child: Text(
              'Поиск',
              style: theme.textTheme.headlineSmall?.copyWith(
                fontWeight: FontWeight.w800,
                letterSpacing: -0.4,
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildSearchField(BuildContext context) {
    final tvMode = _tvMode;
    final showClear = _draft.trim().isNotEmpty || _controller.text.isNotEmpty;
    return Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: _onFieldKey,
      child: ExcludeFocus(
        excluding: tvMode && _tvKeyboardOpen,
        child: TextField(
          key: const ValueKey('search-field'),
          controller: _controller,
          focusNode: _focusNode,
          readOnly: tvMode,
          textInputAction: TextInputAction.search,
          onChanged: _onChanged,
          onSubmitted: _onSubmitted,
          onTap: tvMode ? _onFieldTap : null,
          decoration: InputDecoration(
            hintText: 'Фильмы, сериалы, люди…',
            prefixIcon: const Icon(Icons.search),
            border: const OutlineInputBorder(),
            suffixIcon: showClear
                ? IconButton(
                    key: const ValueKey('search-clear-button'),
                    tooltip: 'Очистить',
                    icon: const Icon(Icons.close),
                    onPressed: _clear,
                  )
                : null,
          ),
        ),
      ),
    );
  }

  Widget _buildTvHint(BuildContext context) {
    final theme = Theme.of(context);
    return Text(
      'OK — клавиатура · Вниз — к результатам · Назад — очистить/к поиску',
      key: const ValueKey('search-tv-hint'),
      maxLines: 2,
      overflow: TextOverflow.ellipsis,
      style: theme.textTheme.labelSmall?.copyWith(
        color: theme.colorScheme.onSurfaceVariant,
      ),
    );
  }

  Widget _sliverBox(double side, Widget child, {double top = OmniSpacing.md}) {
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, top, side, 0),
      sliver: SliverToBoxAdapter(child: child),
    );
  }

  List<Widget> _buildContentSlivers(
    BuildContext context,
    double side,
    double width,
  ) {
    final catalog = widget.catalog;
    final kids = _isKids;
    final slivers = <Widget>[];
    final showCategories = catalog.connected && _selectedPerson == null;
    if (showCategories) {
      slivers.add(
        SliverPadding(
          padding: EdgeInsets.fromLTRB(side, OmniSpacing.sm, side, 0),
          sliver: SliverToBoxAdapter(child: _buildCategories(context, kids)),
        ),
      );
    }
    if (catalog.searching && _activeQuery.isNotEmpty) {
      slivers.add(
        const SliverPadding(
          padding: EdgeInsets.only(top: OmniSpacing.xs),
          sliver: SliverToBoxAdapter(
            child: LinearProgressIndicator(minHeight: 2),
          ),
        ),
      );
    }
    if (_selectedPerson != null) {
      slivers.addAll(_buildPersonSlivers(context, side, width));
      return slivers;
    }
    if (!catalog.connected) {
      slivers.add(
        _sliverBox(
          side,
          const OmniEmptyState(
            key: ValueKey('search-hub-disconnected'),
            icon: Icons.hub_outlined,
            title: _hubNotConnected,
            subtitle:
                'Поиск работает после подключения к Go Hub — откройте '
                '«Настройки» и укажите адрес и токен.',
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    final draftQuery = _draft.trim();
    if (draftQuery.isEmpty && _activeQuery.isEmpty) {
      slivers.addAll(_buildDiscoverySlivers(context, side, kids));
      return slivers;
    }
    final query = _activeQuery.isNotEmpty ? _activeQuery : draftQuery;
    final error = catalog.error;
    if (error != null && error.trim().isNotEmpty) {
      if (error == _hubNotConnected) {
        slivers.add(
          _sliverBox(
            side,
            const OmniEmptyState(
              key: ValueKey('search-hub-disconnected'),
              icon: Icons.hub_outlined,
              title: _hubNotConnected,
              subtitle:
                  'Поиск работает после подключения к Go Hub — откройте '
                  '«Настройки» и укажите адрес и токен.',
            ),
            top: OmniSpacing.lg,
          ),
        );
      } else {
        slivers.add(
          _sliverBox(
            side,
            Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                OmniErrorBanner(
                  key: const ValueKey('search-error-banner'),
                  title: 'Ошибка поиска',
                  message: error,
                ),
                const SizedBox(height: OmniSpacing.xs),
                Align(
                  alignment: Alignment.centerLeft,
                  child: KeyedSubtree(
                    key: _retryAnchor,
                    child: OutlinedButton.icon(
                      key: const ValueKey('search-retry-button'),
                      onPressed: _retry,
                      icon: const Icon(Icons.refresh),
                      label: const Text('Повторить'),
                    ),
                  ),
                ),
              ],
            ),
            top: OmniSpacing.md,
          ),
        );
      }
      return slivers;
    }
    final catalogQuery = catalog.searchQuery.trim();
    final completed =
        catalogQuery == query && !catalog.searching && _completedQuery == query;
    if (!completed) {
      if (!kids && _people.isNotEmpty) {
        slivers.add(
          _sliverBox(side, _buildPeopleSection(context), top: OmniSpacing.md),
        );
      }
      slivers.add(_buildSkeletonSliver(side, width));
      return slivers;
    }
    if (!kids && _people.isNotEmpty) {
      slivers.add(
        _sliverBox(side, _buildPeopleSection(context), top: OmniSpacing.md),
      );
    }
    final all = catalog.searchResults;
    if (all.isEmpty) {
      slivers.add(
        _sliverBox(
          side,
          OmniEmptyState(
            key: const ValueKey('search-empty'),
            icon: Icons.search_off,
            title: 'Ничего не найдено',
            subtitle:
                'По запросу «$query» ничего нет. Попробуйте изменить '
                'название или категорию.',
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    final filtered = _category.isEmpty
        ? all
        : all
              .where((card) => _matchesCategory(card, _category))
              .toList(growable: false);
    slivers.add(
      SliverPadding(
        padding: EdgeInsets.fromLTRB(
          side,
          OmniSpacing.md,
          side,
          OmniSpacing.sm,
        ),
        sliver: SliverToBoxAdapter(
          child: Text(
            'Результаты поиска: ${filtered.length}',
            key: const ValueKey('search-results-count'),
            style: Theme.of(context).textTheme.titleMedium
                ?.copyWith(fontWeight: FontWeight.w800),
          ),
        ),
      ),
    );
    if (filtered.isEmpty) {
      slivers.add(
        _sliverBox(
          side,
          OmniEmptyState(
            icon: Icons.filter_alt_off_outlined,
            title: 'Ничего не найдено',
            subtitle:
                'В выбранной категории нет результатов. Попробуйте другую '
                'категорию или «Все».',
            actionLabel: 'Показать все',
            onAction: () {
              final hadFocus = _rootFocusNode.hasFocus;
              setState(() => _category = '');
              _recoverFocusAfterContentChange(hadFocus);
            },
          ),
        ),
      );
      return slivers;
    }
    slivers.add(_buildResultsGrid(side, filtered));
    return slivers;
  }

  Widget _buildCategories(BuildContext context, bool kids) {
    final items = kids ? _kidsCategories : _standardCategories;
    final selected = items.any((item) => item.value == _category)
        ? _category
        : '';
    return Wrap(
      spacing: 8,
      runSpacing: 6,
      children: [
        for (var i = 0; i < items.length; i++)
          KeyedSubtree(
            key: i == 0 ? _categoriesAnchor : null,
            child: ChoiceChip(
              key: ValueKey(
                'search-category-${items[i].value.isEmpty ? 'all' : items[i].value}',
              ),
              label: Text(items[i].label),
              selected: selected == items[i].value,
              visualDensity: VisualDensity.compact,
              materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
              onSelected: (_) {
                if (_category == items[i].value) return;
                final hadFocus = _rootFocusNode.hasFocus;
                setState(() => _category = items[i].value);
                _recoverFocusAfterContentChange(hadFocus);
              },
            ),
          ),
      ],
    );
  }

  List<Widget> _buildDiscoverySlivers(
    BuildContext context,
    double side,
    bool kids,
  ) {
    final theme = Theme.of(context);
    final slivers = <Widget>[];
    if (_history.isNotEmpty) {
      slivers.add(
        SliverPadding(
          padding: EdgeInsets.fromLTRB(side, OmniSpacing.lg, side, 0),
          sliver: SliverToBoxAdapter(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'Недавние запросы',
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    TextButton(
                      key: const ValueKey('search-history-clear'),
                      onPressed: () => unawaited(_clearHistory()),
                      child: const Text('Очистить'),
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                Wrap(
                  spacing: 8,
                  runSpacing: 6,
                  children: [
                    for (var i = 0; i < _history.length; i++)
                      KeyedSubtree(
                        key: i == 0 ? _discoveryAnchor : null,
                        child: ActionChip(
                          key: ValueKey('search-history-chip-${_history[i]}'),
                          avatar: const Icon(Icons.history, size: 16),
                          label: Text(_history[i]),
                          onPressed: () => _applyQuery(_history[i]),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
        ),
      );
    } else if (_historyLoading) {
      slivers.add(
        const SliverPadding(
          padding: EdgeInsets.only(top: OmniSpacing.md),
          sliver: SliverToBoxAdapter(
            child: LinearProgressIndicator(minHeight: 2),
          ),
        ),
      );
    }
    final suggestions = _shelfSuggestions();
    slivers.add(
      SliverPadding(
        padding: EdgeInsets.fromLTRB(side, OmniSpacing.lg, side, 32),
        sliver: SliverToBoxAdapter(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              OmniGlassPanel(
                radius: OmniRadii.panel,
                padding: const EdgeInsets.all(OmniSpacing.md),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Container(
                      width: 44,
                      height: 44,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: theme.colorScheme.primary.withValues(
                          alpha: 0.18,
                        ),
                      ),
                      child: Icon(
                        Icons.search,
                        color: theme.colorScheme.primary,
                      ),
                    ),
                    const SizedBox(width: OmniSpacing.sm),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            'Начните вводить название…',
                            style: theme.textTheme.titleMedium?.copyWith(
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                          const SizedBox(height: 4),
                          Text(
                            kids
                                ? 'Ищите мультфильмы и детские сериалы — '
                                      'история запросов сохранится в профиле.'
                                : 'Фильмы, сериалы, дорамы и аниме, а также '
                                      'актёры и режиссёры. История запросов '
                                      'хранится в вашем профиле.',
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                              height: 1.4,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              if (suggestions.isNotEmpty) ...[
                const SizedBox(height: OmniSpacing.md),
                Text(
                  'Попробуйте из каталога',
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 6),
                Wrap(
                  spacing: 8,
                  runSpacing: 6,
                  children: [
                    for (var i = 0; i < suggestions.length; i++)
                      KeyedSubtree(
                        key: i == 0 && _history.isEmpty
                            ? _discoveryAnchor
                            : null,
                        child: ActionChip(
                          key: ValueKey('search-suggestion-$i'),
                          avatar: const Icon(Icons.trending_up, size: 16),
                          label: Text(suggestions[i]),
                          onPressed: () => _applyQuery(suggestions[i]),
                        ),
                      ),
                  ],
                ),
              ],
            ],
          ),
        ),
      ),
    );
    return slivers;
  }

  Widget _buildPeopleSection(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SectionHeader(
          title: 'Люди',
          subtitle: 'Актёры, режиссёры и авторы',
        ),
        const SizedBox(height: 10),
        SizedBox(
          height: 160,
          child: MediaQuery.withClampedTextScaling(
            maxScaleFactor: 1.3,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: _people.length,
              separatorBuilder: (_, _) => const SizedBox(width: 10),
              itemBuilder: (context, index) {
                final person = _people[index];
                final card = _PersonCard(
                  key: ValueKey('search-person-${person.id}'),
                  person: person,
                  onTap: () => unawaited(_openPerson(person)),
                );
                if (index == 0) {
                  return KeyedSubtree(key: _peopleAnchor, child: card);
                }
                return card;
              },
            ),
          ),
        ),
      ],
    );
  }

  List<Widget> _buildPersonSlivers(
    BuildContext context,
    double side,
    double width,
  ) {
    final person = _selectedPerson!;
    final theme = Theme.of(context);
    final slivers = <Widget>[
      SliverPadding(
        padding: EdgeInsets.fromLTRB(side, OmniSpacing.md, side, 0),
        sliver: SliverToBoxAdapter(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Align(
                alignment: Alignment.centerLeft,
                child: KeyedSubtree(
                  key: _personBackAnchor,
                  child: OutlinedButton.icon(
                    key: const ValueKey('person-works-back'),
                    onPressed: _closePerson,
                    icon: const Icon(Icons.arrow_back, size: 18),
                    label: const Text('Назад к результатам'),
                  ),
                ),
              ),
              const SizedBox(height: OmniSpacing.sm),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  _PersonAvatar(person: person, size: 72),
                  const SizedBox(width: OmniSpacing.sm),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          person.name.trim().isEmpty
                              ? 'Без имени'
                              : person.name.trim(),
                          style: theme.textTheme.titleLarge?.copyWith(
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                        if (_departmentLabel(person.knownForDepartment)
                            case final dept when dept.isNotEmpty) ...[
                          const SizedBox(height: 2),
                          Text(
                            dept,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                        if (person.knownFor.isNotEmpty) ...[
                          const SizedBox(height: 6),
                          Text(
                            'Известен по: ${person.knownFor.take(3).join(', ')}',
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    ];
    if (_personLoading) {
      slivers.add(
        const SliverPadding(
          padding: EdgeInsets.only(top: OmniSpacing.lg),
          sliver: SliverToBoxAdapter(
            child: LinearProgressIndicator(minHeight: 2),
          ),
        ),
      );
      slivers.add(_buildSkeletonSliver(side, width));
      return slivers;
    }
    if (_personError != null) {
      slivers.add(
        _sliverBox(
          side,
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              OmniErrorBanner(
                title: 'Не удалось загрузить работы',
                message: _personError!,
              ),
              const SizedBox(height: OmniSpacing.xs),
              Align(
                alignment: Alignment.centerLeft,
                child: KeyedSubtree(
                  key: _personRetryAnchor,
                  child: OutlinedButton.icon(
                    key: const ValueKey('person-works-retry'),
                    onPressed: () => unawaited(_openPerson(person)),
                    icon: const Icon(Icons.refresh),
                    label: const Text('Повторить'),
                  ),
                ),
              ),
            ],
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    final works = _personWorks?.items ?? const <MediaCard>[];
    final unique = <MediaCard>[];
    final seen = <String>{};
    for (final card in works) {
      final id = card.id.trim();
      if (id.isEmpty) continue;
      if (seen.add(id)) unique.add(card);
    }
    if (unique.isEmpty) {
      slivers.add(
        _sliverBox(
          side,
          const OmniEmptyState(
            icon: Icons.movie_filter_outlined,
            title: 'Работы не найдены',
            subtitle: 'В каталоге пока нет работ этой персоны.',
          ),
          top: OmniSpacing.lg,
        ),
      );
      return slivers;
    }
    slivers.add(
      SliverPadding(
        padding: EdgeInsets.fromLTRB(
          side,
          OmniSpacing.lg,
          side,
          OmniSpacing.sm,
        ),
        sliver: SliverToBoxAdapter(
          child: Text(
            'Работы: ${unique.length}',
            style: theme.textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w800,
            ),
          ),
        ),
      ),
    );
    slivers.add(
      SliverPadding(
        padding: EdgeInsets.fromLTRB(side, 0, side, 32),
        sliver: SliverLayoutBuilder(
          builder: (context, constraints) {
            final w = constraints.crossAxisExtent;
            final columns = OmniBreakpoints.posterColumns(width: w);
            final spacing = OmniBreakpoints.gridSpacing(w);
            final cardWidth = (w - spacing * (columns - 1)) / columns;
            final artworkHeight = cardWidth * OmniSizes.posterAspect;
            return SliverGrid(
              gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: columns,
                crossAxisSpacing: spacing,
                mainAxisSpacing: 16,
                mainAxisExtent: artworkHeight + 74,
              ),
              delegate: SliverChildBuilderDelegate((context, index) {
                final card = unique[index];
                final tile = MediaPosterCard(
                  key: ValueKey('person-work-${card.id}'),
                  card: card,
                  width: cardWidth,
                  artworkHeight: artworkHeight,
                  meta: _cardMeta(card),
                  onTap: () => unawaited(_openCard(card)),
                );
                if (index == 0) {
                  return KeyedSubtree(key: _personWorksAnchor, child: tile);
                }
                return tile;
              }, childCount: unique.length),
            );
          },
        ),
      ),
    );
    return slivers;
  }

  Widget _buildResultsGrid(double side, List<MediaCard> cards) {
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, 0, side, 32),
      sliver: SliverLayoutBuilder(
        builder: (context, constraints) {
          final w = constraints.crossAxisExtent;
          final columns = OmniBreakpoints.posterColumns(width: w);
          final spacing = OmniBreakpoints.gridSpacing(w);
          final cardWidth = (w - spacing * (columns - 1)) / columns;
          final artworkHeight = cardWidth * OmniSizes.posterAspect;
          return SliverGrid(
            gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
              crossAxisCount: columns,
              crossAxisSpacing: spacing,
              mainAxisSpacing: 16,
              mainAxisExtent: artworkHeight + 74,
            ),
            delegate: SliverChildBuilderDelegate((context, index) {
              final card = cards[index];
              final tile = MediaPosterCard(
                key: ValueKey('search-${card.id}-$index'),
                card: card,
                width: cardWidth,
                artworkHeight: artworkHeight,
                meta: _cardMeta(card),
                onTap: () => unawaited(_openCard(card)),
              );
              if (index == 0) {
                return KeyedSubtree(key: _resultsAnchor, child: tile);
              }
              return tile;
            }, childCount: cards.length),
          );
        },
      ),
    );
  }

  Widget _buildSkeletonSliver(double side, double width) {
    return SliverPadding(
      padding: EdgeInsets.fromLTRB(side, OmniSpacing.md, side, 32),
      sliver: SliverLayoutBuilder(
        builder: (context, constraints) {
          final w = constraints.crossAxisExtent;
          final columns = OmniBreakpoints.posterColumns(width: w);
          final spacing = OmniBreakpoints.gridSpacing(w);
          final cardWidth = (w - spacing * (columns - 1)) / columns;
          final artworkHeight = cardWidth * OmniSizes.posterAspect;
          return SliverGrid(
            gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
              crossAxisCount: columns,
              crossAxisSpacing: spacing,
              mainAxisSpacing: 16,
              mainAxisExtent: artworkHeight + 74,
            ),
            delegate: SliverChildBuilderDelegate(
              (context, index) => PosterCardSkeleton(
                width: cardWidth,
                artworkHeight: artworkHeight,
              ),
              childCount: columns * 2,
            ),
          );
        },
      ),
    );
  }
}

class _PersonCard extends StatefulWidget {
  const _PersonCard({super.key, required this.person, required this.onTap});

  final MediaPerson person;
  final VoidCallback onTap;

  @override
  State<_PersonCard> createState() => _PersonCardState();
}

class _PersonCardState extends State<_PersonCard> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = OmniTheme.paletteOf(context);
    final person = widget.person;
    final name = person.name.trim().isEmpty ? 'Без имени' : person.name.trim();
    final dept = _SearchScreenState._departmentLabel(person.knownForDepartment);
    return Semantics(
      button: true,
      label: dept.isEmpty ? name : '$name — $dept',
      child: SizedBox(
        width: 112,
        child: InkWell(
          borderRadius: BorderRadius.circular(OmniRadii.control),
          onTap: widget.onTap,
          onFocusChange: (value) {
            if (_focused != value) setState(() => _focused = value);
          },
          child: AnimatedContainer(
            duration: OmniMotion.fast,
            curve: OmniMotion.standard,
            padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 8),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(OmniRadii.control),
              color: _focused
                  ? theme.colorScheme.primary.withValues(alpha: 0.12)
                  : theme.colorScheme.surfaceContainerLow.withValues(
                      alpha: 0.6,
                    ),
              border: Border.all(
                color: _focused
                    ? palette.focusRing
                    : theme.colorScheme.outlineVariant.withValues(alpha: 0.5),
                width: _focused ? OmniSizes.focusRingWidthStrong : 1,
              ),
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                _PersonAvatar(person: person, size: 68),
                const SizedBox(height: 8),
                Text(
                  name,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  textAlign: TextAlign.center,
                  style: theme.textTheme.labelMedium?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                if (dept.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(
                    dept,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.center,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _PersonAvatar extends StatelessWidget {
  const _PersonAvatar({required this.person, required this.size});

  final MediaPerson person;
  final double size;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final url = person.profileUrl.trim();
    final hasUrl = url.startsWith('http://') || url.startsWith('https://');
    final initials = _SearchScreenState._initials(person.name);
    final fallback = Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [scheme.primaryContainer, scheme.surfaceContainerHigh],
        ),
      ),
      alignment: Alignment.center,
      child: initials.isEmpty
          ? Icon(
              Icons.person,
              size: size * 0.5,
              color: scheme.onPrimaryContainer,
            )
          : Text(
              initials,
              style: TextStyle(
                fontSize: size * 0.32,
                fontWeight: FontWeight.w800,
                color: scheme.onPrimaryContainer,
              ),
            ),
    );
    if (!hasUrl) return fallback;
    return ClipOval(
      child: Image.network(
        url,
        width: size,
        height: size,
        cacheWidth: (size * MediaQuery.devicePixelRatioOf(context))
            .round()
            .clamp(64, 640),
        fit: BoxFit.cover,
        errorBuilder: (_, _, _) => fallback,
      ),
    );
  }
}
