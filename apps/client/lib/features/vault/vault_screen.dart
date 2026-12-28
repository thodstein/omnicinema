import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../player/player_controller.dart';
import 'vault_controller.dart';
import 'vault_models.dart';

/// Hidden 18+ Vault UI: PIN → X-Vault-Token → RAM-only catalog.
///
/// Locked on app background/pause, on route close and before playback; no
/// content or poster bytes are persisted anywhere.
class VaultScreen extends StatefulWidget {
  const VaultScreen({
    super.key,
    required this.controller,
    required this.onPlay,
  });

  final VaultController controller;
  final Future<void> Function(PlaybackRequest request) onPlay;

  @override
  State<VaultScreen> createState() => _VaultScreenState();
}

class _VaultScreenState extends State<VaultScreen> with WidgetsBindingObserver {
  final _pinController = TextEditingController();
  final _tokenController = TextEditingController();
  final _searchController = TextEditingController();
  Timer? _searchDebounce;
  bool _submitting = false;
  bool _biometricAvailable = false;

  VaultController get _c => widget.controller;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(
      _c.profiles.isBiometricsAvailable().then((available) {
        if (mounted && available) {
          setState(() => _biometricAvailable = true);
        }
      }),
    );
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _searchDebounce?.cancel();
    // Lock and wipe RAM before disposing the text controllers.
    _lockAndPurge(clearFields: false);
    _pinController.dispose();
    _tokenController.dispose();
    _searchController.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) return;
    _lockAndPurge();
  }

  void _lockAndPurge({bool clearFields = true}) {
    if (clearFields) {
      _pinController.clear();
      _tokenController.clear();
      _searchController.clear();
    }
    _searchDebounce?.cancel();
    _c.lock();
    // Drop decoded posters from Flutter's in-memory image cache as well.
    PaintingBinding.instance.imageCache.clear();
    PaintingBinding.instance.imageCache.clearLiveImages();
  }

  Future<void> _submitPin() async {
    if (_submitting) return;
    setState(() => _submitting = true);
    final error = await _c.unlockWithPin(_pinController.text);
    if (!mounted) return;
    setState(() => _submitting = false);
    if (error == null) {
      _pinController.clear();
      if (_c.pinVerified && _c.tokenRequired) {
        // Token form is shown by the AnimatedBuilder.
      }
    }
  }

  Future<void> _submitBiometric() async {
    if (_submitting) return;
    setState(() => _submitting = true);
    await _c.unlockWithBiometrics();
    if (!mounted) return;
    setState(() => _submitting = false);
  }

  Future<void> _submitToken() async {
    if (_submitting) return;
    setState(() => _submitting = true);
    await _c.submitToken(_tokenController.text);
    if (!mounted) return;
    setState(() => _submitting = false);
    if (_c.unlocked) _tokenController.clear();
  }

  void _onSearchChanged(String value) {
    _searchDebounce?.cancel();
    _searchDebounce = Timer(const Duration(milliseconds: 600), () {
      unawaited(_c.search(value));
    });
  }

  PlaybackRequest? _buildRequest(VaultItem item) {
    final sources = <PlayableSource>[];
    if (item.hasDirectPlay) {
      sources.add(
        PlayableSource(
          sourceId: 'vault:${item.id}',
          providerName: item.provider.isNotEmpty ? item.provider : 'Vault',
          sourceType: 'vault',
          title: item.title,
          quality: 'Vault',
          playUrl: item.playUrl,
        ),
      );
    }
    if (item.hasMagnet) {
      sources.add(
        PlayableSource(
          sourceId: 'vault:${item.id}:magnet',
          providerName: item.provider.isNotEmpty ? item.provider : 'Vault',
          sourceType: 'torrent',
          title: item.title,
          quality: 'Vault',
          playUrl: item.magnetUri,
          magnetUri: item.magnetUri,
          seeders: item.seeders,
        ),
      );
    }
    if (sources.isEmpty) return null;
    return PlaybackRequest(
      card: MediaCard(
        id: 'vault:${item.id}',
        mediaType: item.mediaType.isEmpty ? 'adult' : item.mediaType,
        category: 'vault',
        title: item.title,
      ),
      sources: sources,
      profileType: 'vault',
      saveHistory: false,
      autoLocalize: false,
    );
  }

  Future<void> _play(VaultItem item) async {
    final request = _buildRequest(item);
    if (request == null) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('У элемента Vault нет воспроизводимого потока'),
        ),
      );
      return;
    }
    // Minimize exposure: wipe Vault RAM state before handing off to the player.
    _lockAndPurge();
    await widget.onPlay(request);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      backgroundColor: const Color(0xFF07070A),
      appBar: AppBar(
        backgroundColor: const Color(0xFF0B0B10),
        title: const Text('Vault 18+'),
        actions: [
          if (_c.unlocked)
            IconButton(
              tooltip: 'Закрыть Vault и очистить память',
              onPressed: () {
                _lockAndPurge();
                Navigator.of(context).maybePop();
              },
              icon: const Icon(Icons.lock),
            ),
        ],
      ),
      body: AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          if (!_c.unlocked) return _buildLocked(context, theme);
          return _buildCatalog(context, theme);
        },
      ),
    );
  }

  Widget _buildLocked(BuildContext context, ThemeData theme) {
    final tokenStep = _c.pinVerified && _c.tokenRequired;
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 460),
          child: Card(
            color: const Color(0xFF12121A),
            child: Padding(
              padding: const EdgeInsets.all(22),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Icon(
                    tokenStep ? Icons.vpn_key_outlined : Icons.lock_outline,
                    size: 42,
                    color: theme.colorScheme.tertiary,
                  ),
                  const SizedBox(height: 10),
                  Text(
                    tokenStep ? 'X-Vault-Token' : 'Подтвердите PIN',
                    textAlign: TextAlign.center,
                    style: theme.textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    tokenStep
                        ? 'Введите токен Vault, настроенный на Hub (VAULT_TOKEN). '
                              'Он сохранится в защищённом хранилище устройства.'
                        : 'Скрытый контур 18+. Введите PIN профиля. Содержимое '
                              'и постеры хранятся только в оперативной памяти.',
                    textAlign: TextAlign.center,
                    style: theme.textTheme.bodySmall,
                  ),
                  const SizedBox(height: 16),
                  if (!tokenStep) ...[
                    TextField(
                      key: const ValueKey('vault-pin-field'),
                      controller: _pinController,
                      obscureText: true,
                      keyboardType: TextInputType.number,
                      maxLength: 6,
                      autofocus: true,
                      enabled: !_submitting,
                      onSubmitted: (_) => unawaited(_submitPin()),
                      decoration: const InputDecoration(
                        labelText: 'PIN',
                        border: OutlineInputBorder(),
                      ),
                    ),
                    const SizedBox(height: 8),
                    FilledButton(
                      onPressed: _submitting
                          ? null
                          : () => unawaited(_submitPin()),
                      child: const Text('Продолжить'),
                    ),
                    if (_biometricAvailable) ...[
                      const SizedBox(height: 8),
                      OutlinedButton.icon(
                        key: const ValueKey('vault-biometric-button'),
                        onPressed: _submitting
                            ? null
                            : () => unawaited(_submitBiometric()),
                        icon: const Icon(Icons.fingerprint),
                        label: const Text('Открыть по биометрии'),
                      ),
                    ],
                  ] else ...[
                    TextField(
                      key: const ValueKey('vault-token-field'),
                      controller: _tokenController,
                      obscureText: true,
                      autofocus: true,
                      enabled: !_submitting,
                      onSubmitted: (_) => unawaited(_submitToken()),
                      decoration: const InputDecoration(
                        labelText: 'X-Vault-Token',
                        border: OutlineInputBorder(),
                      ),
                    ),
                    const SizedBox(height: 8),
                    FilledButton(
                      onPressed: _submitting
                          ? null
                          : () => unawaited(_submitToken()),
                      child: const Text('Открыть Vault'),
                    ),
                    TextButton(
                      onPressed: _submitting
                          ? null
                          : () {
                              _lockAndPurge();
                              setState(() {});
                            },
                      child: const Text('Назад'),
                    ),
                  ],
                  if (_c.loading) ...[
                    const SizedBox(height: 12),
                    const LinearProgressIndicator(),
                  ],
                  if (_c.error != null) ...[
                    const SizedBox(height: 12),
                    Text(
                      _c.error!,
                      textAlign: TextAlign.center,
                      style: TextStyle(color: theme.colorScheme.error),
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildCatalog(BuildContext context, ThemeData theme) {
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 8),
          child: TextField(
            controller: _searchController,
            onChanged: _onSearchChanged,
            onSubmitted: (value) {
              _searchDebounce?.cancel();
              unawaited(_c.search(value));
            },
            decoration: InputDecoration(
              hintText: 'Поиск по Vault…',
              prefixIcon: const Icon(Icons.search),
              border: const OutlineInputBorder(),
              isDense: true,
              suffixIcon: _c.loading
                  ? const Padding(
                      padding: EdgeInsets.all(12),
                      child: SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      ),
                    )
                  : null,
            ),
          ),
        ),
        if (_c.error != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    _c.error!,
                    style: TextStyle(color: theme.colorScheme.error),
                  ),
                ),
                TextButton(
                  onPressed: () => unawaited(_c.reload()),
                  child: const Text('Повторить'),
                ),
              ],
            ),
          ),
        Expanded(
          child: _c.items.isEmpty && _c.loading
              ? const Center(child: CircularProgressIndicator())
              : _c.items.isEmpty
              ? Center(
                  child: Text(
                    _c.query.trim().isEmpty
                        ? 'Vault-каталог пуст'
                        : 'По запросу ничего не найдено',
                    style: theme.textTheme.bodyMedium,
                  ),
                )
              : LayoutBuilder(
                  builder: (context, constraints) {
                    final columns = (constraints.maxWidth / 190).floor().clamp(
                      2,
                      6,
                    );
                    return GridView.builder(
                      padding: const EdgeInsets.fromLTRB(12, 4, 12, 24),
                      gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                        crossAxisCount: columns,
                        childAspectRatio: 0.62,
                        mainAxisSpacing: 10,
                        crossAxisSpacing: 10,
                      ),
                      itemCount: _c.items.length,
                      itemBuilder: (context, index) =>
                          _buildItemCard(context, theme, _c.items[index]),
                    );
                  },
                ),
        ),
      ],
    );
  }

  Widget _buildItemCard(BuildContext context, ThemeData theme, VaultItem item) {
    final bytes = _c.posterFor(item.id);
    final meta = <String>[
      if (item.provider.trim().isNotEmpty) item.provider.trim(),
      if (item.durationSeconds > 0)
        '${(item.durationSeconds / 60).floor()}:${(item.durationSeconds % 60).toString().padLeft(2, '0')}',
      if (item.seeders > 0) 'сиды ${item.seeders}',
    ].join(' • ');
    return Card(
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: item.playable ? () => unawaited(_play(item)) : null,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Expanded(
              child: bytes != null
                  ? Image.memory(
                      bytes,
                      fit: BoxFit.cover,
                      gaplessPlayback: true,
                      errorBuilder: (_, _, _) => _posterPlaceholder(theme),
                    )
                  : _posterPlaceholder(theme),
            ),
            Padding(
              padding: const EdgeInsets.all(8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    item.title.isEmpty ? item.id : item.title,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodySmall?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    item.playable ? meta : 'Нет потока',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _posterPlaceholder(ThemeData theme) {
    return Container(
      color: const Color(0xFF1B1B26),
      alignment: Alignment.center,
      child: Icon(
        Icons.visibility_off_outlined,
        color: theme.colorScheme.onSurfaceVariant,
      ),
    );
  }
}
