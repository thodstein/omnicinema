import 'dart:async';

import 'package:flutter/services.dart' show rootBundle;
import 'package:material_ui/material_ui.dart';

import '../../core/app_config.dart';
import '../../core/app_version.dart';
import '../../ui/brand_mark.dart';
import '../../ui/theme_controller.dart';
import '../../ui/tv_settings_card.dart';
import '../account/account_card.dart';
import '../account/account_controller.dart';
import '../localization/localization_controller.dart';
import '../localization/localization_models.dart';
import '../localization/localization_screen.dart';
import '../profiles/pin_dialogs.dart';
import '../profiles/profile_controller.dart';
import 'playback_preferences.dart';
import 'translation_preferences.dart';
import '../updates/update_controller.dart';
import '../updates/update_manifest.dart';
import '../vpn/vpn_controller.dart';
import '../vpn/vpn_generator_controller.dart';
import '../vpn/vpn_generator_screen.dart';
import '../vpn/vpn_models.dart';

/// Settings hub: explicit-button updates, built-in VPN, account/sync and app info.
class SettingsScreen extends StatelessWidget {
  const SettingsScreen({
    super.key,
    required this.updateController,
    required this.vpnController,
    required this.accountController,
    this.localizationController,
    this.profileController,
    this.themeController,
    this.playbackPreferencesStore,
    required this.translationPreferencesStore,
    this.kidsMode = false,
    this.vpnGeneratorControllerFactory,
  });

  final UpdateController updateController;
  final VpnController vpnController;
  final AccountController accountController;
  final LocalizationController? localizationController;
  final ProfileController? profileController;
  final ThemeController? themeController;
  final PlaybackPreferencesStore? playbackPreferencesStore;
  final TranslationPreferencesStore translationPreferencesStore;
  final bool kidsMode;

  /// Optional factory for tests/DI of the VPN profile generator screen.
  final VpnGeneratorController Function()? vpnGeneratorControllerFactory;

  @override
  Widget build(BuildContext context) {
    if (kidsMode && profileController != null) {
      return _buildKidsSettings(context);
    }
    return AnimatedBuilder(
      animation: Listenable.merge([
        updateController,
        vpnController,
        accountController,
        ?localizationController,
        ?profileController,
      ]),
      builder: (context, _) {
        return ListView(
          padding: const EdgeInsets.fromLTRB(20, 20, 20, 32),
          children: [
            Text(
              'Настройки',
              style: Theme.of(context).textTheme.headlineSmall
                  ?.copyWith(fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 16),
            if (profileController != null) ...[
              _ProfilesCard(controller: profileController!),
              const SizedBox(height: 16),
            ],
            _UpdatesCard(controller: updateController),
            const SizedBox(height: 16),
            _VpnCard(
              controller: vpnController,
              generatorControllerFactory: vpnGeneratorControllerFactory,
            ),
            const SizedBox(height: 16),
            if (localizationController != null) ...[
              _LocalizationCard(controller: localizationController!),
              const SizedBox(height: 16),
            ],
            AccountCard(controller: accountController),
            const SizedBox(height: 16),
            if (themeController != null) ...[
              _AppearanceCard(controller: themeController!),
              const SizedBox(height: 16),
            ],
            _TranslationPreferencesCard(store: translationPreferencesStore),
            const SizedBox(height: 16),
            _PlaybackPreferencesCard(store: playbackPreferencesStore),
            const SizedBox(height: 16),
            const TvSettingsCard(),
            const SizedBox(height: 16),
            _AboutCard(version: updateController.service.currentVersion),
          ],
        );
      },
    );
  }

  Widget _buildKidsSettings(BuildContext context) {
    final theme = Theme.of(context);
    return ListView(
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 32),
      children: [
        Icon(
          Icons.child_care_outlined,
          size: 56,
          color: theme.colorScheme.primary,
        ),
        const SizedBox(height: 10),
        Text(
          'Детский режим',
          textAlign: TextAlign.center,
          style: theme.textTheme.headlineSmall?.copyWith(
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 6),
        Text(
          'Включён безопасный каталог: только детские рейтинги. '
          'Настройки, VPN и обновления доступны в стандартном профиле.',
          textAlign: TextAlign.center,
          style: theme.textTheme.bodyMedium?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: 20),
        FilledButton.icon(
          key: const ValueKey('kids-exit-button'),
          onPressed: () => showExitKidsDialog(context, profileController!),
          icon: const Icon(Icons.lock_open),
          label: const Text('Выйти из детского режима'),
        ),
        const SizedBox(height: 12),
        OutlinedButton.icon(
          onPressed: () => showSetPinDialog(context, profileController!),
          icon: const Icon(Icons.password),
          label: const Text('Изменить PIN'),
        ),
        const SizedBox(height: 24),
        _AboutCard(version: updateController.service.currentVersion),
      ],
    );
  }
}

class _ProfilesCard extends StatelessWidget {
  const _ProfilesCard({required this.controller});

  final ProfileController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'Профили и PIN',
      icon: Icons.family_restroom_outlined,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            controller.pinConfigured
                ? 'PIN задан — детский профиль закрыт от выхода без PIN, '
                      'Vault доступен по PIN.'
                : 'PIN не задан. Он нужен для детского профиля и Vault.',
            style: theme.textTheme.bodySmall,
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              FilledButton.tonalIcon(
                onPressed: () => showSetPinDialog(context, controller),
                icon: const Icon(Icons.password),
                label: Text(
                  controller.pinConfigured ? 'Изменить PIN' : 'Задать PIN',
                ),
              ),
              OutlinedButton.icon(
                onPressed: () async {
                  if (!controller.pinConfigured) {
                    final saved = await showSetPinDialog(context, controller);
                    if (!saved) return;
                  }
                  final error = await controller.enterKids();
                  if (error != null && context.mounted) {
                    ScaffoldMessenger.of(context)
                        .showSnackBar(SnackBar(content: Text(error)));
                  }
                },
                icon: const Icon(Icons.child_care),
                label: const Text('Детский профиль'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _AppearanceCard extends StatelessWidget {
  const _AppearanceCard({required this.controller});

  final ThemeController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) => _SectionCard(
        title: 'Оформление',
        icon: Icons.palette_outlined,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              'Тема интерфейса: «Тёмная» подходит для просмотра в затемнённой '
              'комнате, «Светлая» — для дневного использования.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 10),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: SegmentedButton<AppThemePreference>(
                key: const ValueKey('appearance-theme-segmented'),
                showSelectedIcon: false,
                segments: const [
                  ButtonSegment(
                    value: AppThemePreference.system,
                    label: Text('Системная'),
                    icon: Icon(Icons.brightness_auto),
                  ),
                  ButtonSegment(
                    value: AppThemePreference.dark,
                    label: Text('Тёмная'),
                    icon: Icon(Icons.dark_mode_outlined),
                  ),
                  ButtonSegment(
                    value: AppThemePreference.light,
                    label: Text('Светлая'),
                    icon: Icon(Icons.light_mode_outlined),
                  ),
                ],
                selected: {controller.preference},
                onSelectionChanged: (selection) {
                  unawaited(controller.setPreference(selection.first));
                },
              ),
            ),
            const SizedBox(height: 16),
            Text(
              'Акцентная палитра',
              style: theme.textTheme.titleSmall?.copyWith(
                fontWeight: FontWeight.w700,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              'Цвет кнопок, фокуса и активных элементов интерфейса.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final palette in OmniAccentPalette.values)
                  ChoiceChip(
                    key: ValueKey('appearance-accent-${palette.name}'),
                    label: Text(palette.label),
                    selected: controller.accent == palette,
                    onSelected: (_) => unawaited(controller.setAccent(palette)),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

/// Catalog text-translation toggle ("Каталог и перевод"). Independent of the
/// player RU-localization (dubbing/subtitles) settings.
class _TranslationPreferencesCard extends StatefulWidget {
  const _TranslationPreferencesCard({required this.store});

  final TranslationPreferencesStore store;

  @override
  State<_TranslationPreferencesCard> createState() =>
      _TranslationPreferencesCardState();
}

class _TranslationPreferencesCardState
    extends State<_TranslationPreferencesCard> {
  bool _autoTranslate = false;
  bool _loading = true;
  bool _saving = false;
  bool _loadFailed = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _loadFailed = false;
    });
    try {
      final prefs = await widget.store.load();
      if (!mounted) return;
      setState(() {
        _autoTranslate = prefs.autoTranslate;
        _loading = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _loadFailed = true;
      });
    }
  }

  Future<void> _setAutoTranslate(bool value) async {
    if (_saving) return;
    setState(() {
      _autoTranslate = value;
      _saving = true;
    });
    var saved = true;
    try {
      await widget.store.save(TranslationPreferences(autoTranslate: value));
    } catch (_) {
      saved = false;
    }
    if (!mounted) return;
    setState(() {
      _saving = false;
      if (!saved) _autoTranslate = !value;
    });
    if (!saved) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('Не удалось сохранить настройку перевода'),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'Каталог и перевод',
      icon: Icons.language_outlined,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (_loading)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 8),
              child: LinearProgressIndicator(
                key: ValueKey('settings-auto-translate-loading'),
              ),
            )
          else if (_loadFailed) ...[
            Text(
              'Не удалось загрузить настройку перевода',
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
            const SizedBox(height: 8),
            OutlinedButton.icon(
              key: const ValueKey('settings-auto-translate-retry'),
              onPressed: () => unawaited(_load()),
              icon: const Icon(Icons.refresh),
              label: const Text('Повторить'),
            ),
          ] else
            SwitchListTile(
              key: const ValueKey('settings-auto-translate-overview'),
              contentPadding: EdgeInsets.zero,
              title: const Text(
                'Автоматически переводить описания иностранных источников',
              ),
              subtitle: const Text(
                'Переводит описания и заголовки зарубежных источников через '
                'встроенный переводчик Hub. RU-локализация плеера '
                '(озвучка/субтитры) настраивается отдельно.',
              ),
              secondary: _saving
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : null,
              value: _autoTranslate,
              onChanged: _saving
                  ? null
                  : (value) => unawaited(_setAutoTranslate(value)),
            ),
        ],
      ),
    );
  }
}

class _PlaybackPreferencesCard extends StatefulWidget {
  const _PlaybackPreferencesCard({this.store});

  final PlaybackPreferencesStore? store;

  @override
  State<_PlaybackPreferencesCard> createState() =>
      _PlaybackPreferencesCardState();
}

class _PlaybackPreferencesCardState extends State<_PlaybackPreferencesCard> {
  late final PlaybackPreferencesStore _store;
  final TextEditingController _studioController = TextEditingController();
  String _quality = '';
  bool _autoSkipIntro = false;
  bool _stillWatchingEnabled = true;
  int _stillWatchingMinutes = 120;
  int _stillWatchingEpisodes = 2;
  bool _afrEnabled = false;
  bool _audioPassthrough = false;
  double _subtitleFontSize = PlaybackPreferences.defaultSubtitleFontSize;
  double _subtitleBackgroundOpacity =
      PlaybackPreferences.defaultSubtitleBackgroundOpacity;
  VideoFitMode _videoFit = VideoFitMode.contain;
  bool _loading = true;
  bool _saving = false;

  static const _qualities = <(String, String)>[
    ('', 'Авто (по рейтингу Hub)'),
    ('4K', '4K (DV / HDR / UHD)'),
    ('1080p', '1080p'),
    ('720p', '720p'),
    ('SD', 'SD'),
  ];

  static const _stillWatchingMinuteOptions = <int>[60, 90, 120, 150, 180];
  static const _stillWatchingEpisodeOptions = <int>[1, 2, 3, 4, 5];

  List<int> _minuteItems() {
    final items = [..._stillWatchingMinuteOptions];
    if (!items.contains(_stillWatchingMinutes)) {
      items.add(_stillWatchingMinutes);
      items.sort();
    }
    return items;
  }

  List<int> _episodeItems() {
    final items = [..._stillWatchingEpisodeOptions];
    if (!items.contains(_stillWatchingEpisodes)) {
      items.add(_stillWatchingEpisodes);
      items.sort();
    }
    return items;
  }

  @override
  void initState() {
    super.initState();
    _store = widget.store ?? MemoryPlaybackPreferencesStore();
    unawaited(_load());
  }

  @override
  void dispose() {
    _studioController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final prefs = await _store.load();
      if (!mounted) return;
      setState(() {
        _studioController.text = prefs.preferredStudio;
        _quality = _qualities.any((e) => e.$1 == prefs.preferredQuality)
            ? prefs.preferredQuality
            : '';
        _autoSkipIntro = prefs.autoSkipIntro;
        _stillWatchingEnabled = prefs.stillWatchingEnabled;
        _stillWatchingMinutes = prefs.stillWatchingMinutes > 0
            ? prefs.stillWatchingMinutes
            : 120;
        _stillWatchingEpisodes = prefs.stillWatchingEpisodes > 0
            ? prefs.stillWatchingEpisodes
            : 2;
        _afrEnabled = prefs.afrEnabled;
        _audioPassthrough = prefs.audioPassthrough;
        _subtitleFontSize = PlaybackPreferences.clampSubtitleFontSize(
          prefs.subtitleFontSize,
        );
        _subtitleBackgroundOpacity =
            PlaybackPreferences.clampSubtitleBackgroundOpacity(
              prefs.subtitleBackgroundOpacity,
            );
        _videoFit = prefs.videoFit;
        _loading = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _save() async {
    if (_saving) return;
    setState(() => _saving = true);
    var saved = true;
    try {
      await _store.save(
        PlaybackPreferences(
          preferredStudio: _studioController.text.trim(),
          preferredQuality: _quality,
          autoSkipIntro: _autoSkipIntro,
          stillWatchingEnabled: _stillWatchingEnabled,
          stillWatchingMinutes: _stillWatchingMinutes,
          stillWatchingEpisodes: _stillWatchingEpisodes,
          afrEnabled: _afrEnabled,
          audioPassthrough: _audioPassthrough,
          subtitleFontSize: PlaybackPreferences.clampSubtitleFontSize(
            _subtitleFontSize,
          ),
          subtitleBackgroundOpacity:
              PlaybackPreferences.clampSubtitleBackgroundOpacity(
                _subtitleBackgroundOpacity,
              ),
          videoFit: _videoFit,
        ),
      );
    } catch (_) {
      saved = false;
    }
    if (!mounted) return;
    setState(() => _saving = false);
    ScaffoldMessenger.maybeOf(context)?.showSnackBar(
      SnackBar(
        content: Text(
          saved
              ? 'Настройки воспроизведения сохранены'
              : 'Не удалось сохранить настройки воспроизведения',
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'Воспроизведение и озвучка',
      icon: Icons.tune,
      child: _loading
          ? const LinearProgressIndicator()
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Любимая студия озвучки передаётся Hub при подборе потоков '
                  'и получает приоритет в скоринге (+50). Качество сортирует '
                  'найденные источники, не скрывая остальные.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  key: const ValueKey('playback-studio-field'),
                  controller: _studioController,
                  maxLength: 120,
                  decoration: const InputDecoration(
                    labelText: 'Любимая студия озвучки / фандаба',
                    hintText: 'Например: Дубляж, AniLibria, LostFilm',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'Предпочитаемое качество',
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                    DropdownButton<String>(
                      key: const ValueKey('playback-quality-dropdown'),
                      value: _quality,
                      underline: const SizedBox.shrink(),
                      items: [
                        for (final item in _qualities)
                          DropdownMenuItem(
                            value: item.$1,
                            child: Text(item.$2),
                          ),
                      ],
                      onChanged: (value) =>
                          setState(() => _quality = value ?? ''),
                    ),
                  ],
                ),
                SwitchListTile(
                  key: const ValueKey('playback-autoskip-switch'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Автоматически пропускать интро'),
                  subtitle: const Text(
                    'Скип заставки по маркерам TheIntroDB и главам MKV',
                  ),
                  value: _autoSkipIntro,
                  onChanged: (value) => setState(() => _autoSkipIntro = value),
                ),
                SwitchListTile(
                  key: const ValueKey('playback-still-watching-switch'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Контроль «Вы всё ещё смотрите?»'),
                  subtitle: const Text(
                    'Пауза и подтверждение после долгого просмотра или '
                    'нескольких серий подряд',
                  ),
                  value: _stillWatchingEnabled,
                  onChanged: (value) =>
                      setState(() => _stillWatchingEnabled = value),
                ),
                if (_stillWatchingEnabled) ...[
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          'Порог по времени',
                          style: theme.textTheme.bodyMedium,
                        ),
                      ),
                      DropdownButton<int>(
                        key: const ValueKey(
                          'playback-still-watching-minutes-dropdown',
                        ),
                        value: _stillWatchingMinutes,
                        underline: const SizedBox.shrink(),
                        items: [
                          for (final minutes in _minuteItems())
                            DropdownMenuItem(
                              value: minutes,
                              child: Text('$minutes мин'),
                            ),
                        ],
                        onChanged: (value) => setState(() {
                          if (value != null) _stillWatchingMinutes = value;
                        }),
                      ),
                    ],
                  ),
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          'Порог по сериям',
                          style: theme.textTheme.bodyMedium,
                        ),
                      ),
                      DropdownButton<int>(
                        key: const ValueKey(
                          'playback-still-watching-episodes-dropdown',
                        ),
                        value: _stillWatchingEpisodes,
                        underline: const SizedBox.shrink(),
                        items: [
                          for (final episodes in _episodeItems())
                            DropdownMenuItem(
                              value: episodes,
                              child: Text('$episodes сер.'),
                            ),
                        ],
                        onChanged: (value) => setState(() {
                          if (value != null) _stillWatchingEpisodes = value;
                        }),
                      ),
                    ],
                  ),
                ],
                SwitchListTile(
                  key: const ValueKey('playback-afr-switch'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Частота экрана (AFR)'),
                  subtitle: const Text(
                    'Подстраивать частоту обновления экрана под fps видео '
                    '(Android TV: 23.976 / 24 / 25 / 30 / 50 / 60 Гц, HDMI). '
                    'На остальных платформах недоступно.',
                  ),
                  value: _afrEnabled,
                  onChanged: (value) => setState(() => _afrEnabled = value),
                ),
                SwitchListTile(
                  key: const ValueKey('playback-audio-passthrough-switch'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Пропуск звука Dolby/DTS (passthrough)'),
                  subtitle: const Text(
                    'Передавать AC3 / E-AC3 / DTS / Dolby Atmos без '
                    'декодирования на ресивер или телевизор по HDMI '
                    '(Android TV). На встроенных динамиках может не работать.',
                  ),
                  value: _audioPassthrough,
                  onChanged: (value) =>
                      setState(() => _audioPassthrough = value),
                ),
                const SizedBox(height: 8),
                const Divider(),
                const SizedBox(height: 8),
                Text(
                  'Субтитры и кадр',
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  'Размер субтитров: ${_subtitleFontSize.round()}',
                  style: theme.textTheme.bodyMedium,
                ),
                Slider(
                  key: const ValueKey('playback-subtitle-size-slider'),
                  min: PlaybackPreferences.minSubtitleFontSize,
                  max: PlaybackPreferences.maxSubtitleFontSize,
                  divisions: 32,
                  value: _subtitleFontSize
                      .clamp(
                        PlaybackPreferences.minSubtitleFontSize,
                        PlaybackPreferences.maxSubtitleFontSize,
                      )
                      .toDouble(),
                  label: '${_subtitleFontSize.round()}',
                  onChanged: (value) =>
                      setState(() => _subtitleFontSize = value.roundToDouble()),
                ),
                const SizedBox(height: 4),
                Text(
                  'Фон субтитров: ${(_subtitleBackgroundOpacity * 100).round()}%',
                  style: theme.textTheme.bodyMedium,
                ),
                Slider(
                  key: const ValueKey('playback-subtitle-bg-slider'),
                  min: PlaybackPreferences.minSubtitleBackgroundOpacity,
                  max: PlaybackPreferences.maxSubtitleBackgroundOpacity,
                  divisions: 9,
                  value: _subtitleBackgroundOpacity
                      .clamp(
                        PlaybackPreferences.minSubtitleBackgroundOpacity,
                        PlaybackPreferences.maxSubtitleBackgroundOpacity,
                      )
                      .toDouble(),
                  label: '${(_subtitleBackgroundOpacity * 100).round()}%',
                  onChanged: (value) => setState(
                    () => _subtitleBackgroundOpacity =
                        (value * 10).roundToDouble() / 10,
                  ),
                ),
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'Режим кадра',
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                    DropdownButton<VideoFitMode>(
                      key: const ValueKey('playback-video-fit-dropdown'),
                      value: _videoFit,
                      underline: const SizedBox.shrink(),
                      items: [
                        for (final mode in VideoFitMode.values)
                          DropdownMenuItem(
                            value: mode,
                            child: Text(mode.label),
                          ),
                      ],
                      onChanged: (value) {
                        if (value != null) setState(() => _videoFit = value);
                      },
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                Align(
                  alignment: Alignment.centerRight,
                  child: FilledButton.icon(
                    key: const ValueKey('playback-save-button'),
                    onPressed: _saving ? null : () => unawaited(_save()),
                    icon: _saving
                        ? const SizedBox(
                            width: 16,
                            height: 16,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.save_outlined),
                    label: const Text('Сохранить'),
                  ),
                ),
              ],
            ),
    );
  }
}

class _SectionCard extends StatelessWidget {
  const _SectionCard({
    required this.title,
    required this.icon,
    required this.child,
  });

  final String title;
  final IconData icon;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(icon, color: theme.colorScheme.primary),
                const SizedBox(width: 12),
                Expanded(
                  child: Text(
                    title,
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            child,
          ],
        ),
      ),
    );
  }
}

class _UpdatesCard extends StatelessWidget {
  const _UpdatesCard({required this.controller});

  final UpdateController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final service = controller.service;
    final manifest = controller.manifest;
    final asset = manifest?.assetFor(service.platformKey);
    final current = service.currentVersion;

    final children = <Widget>[
      Text(
        'Установлена версия $current · ${AppConfig.platformLabel}',
        style: theme.textTheme.bodyMedium?.copyWith(
          color: theme.colorScheme.onSurfaceVariant,
        ),
      ),
      const SizedBox(height: 8),
      Text(
        'Обновление проверяется и загружается только по нажатию кнопки. Если GitHub недоступен, используются зеркала.',
        style: theme.textTheme.bodySmall?.copyWith(
          color: theme.colorScheme.onSurfaceVariant,
        ),
      ),
      const SizedBox(height: 10),
      Wrap(
        spacing: 8,
        runSpacing: 6,
        children: [
          for (final option in UpdateChannel.values)
            ChoiceChip(
              key: ValueKey('update-channel-${option.apiValue}'),
              label: Text(option.label),
              selected: controller.channel == option,
              onSelected: controller.busy
                  ? null
                  : (_) => controller.setChannel(option),
            ),
        ],
      ),
      const SizedBox(height: 6),
      Text(
        controller.channel == UpdateChannel.beta
            ? 'Канал «Бета»: новые релизы сборок main (build-N, зеркало '
                  'auto-latest) и стабильные релизы (выбирается новейшая '
                  'подписанная сборка).'
            : 'Канал «Стабильные»: только подписанные релизы с тегами v*.',
        style: theme.textTheme.bodySmall?.copyWith(
          color: theme.colorScheme.onSurfaceVariant,
        ),
      ),
      if (manifest?.signature != null) ...[
        const SizedBox(height: 6),
        Text(
          'Подпись манифеста проверена: Ed25519, ключ ${manifest!.signature!.keyId}'
          '${manifest.channel.isNotEmpty ? ' · канал ${manifest.channel}' : ''}.',
          style: theme.textTheme.bodySmall?.copyWith(
            color: theme.colorScheme.primary,
          ),
        ),
      ],
      const SizedBox(height: 16),
    ];

    switch (controller.phase) {
      case UpdatePhase.idle:
        children.add(
          _primaryButton(
            key: const Key('check-updates-button'),
            onPressed: controller.checkForUpdates,
            icon: Icons.system_update_alt,
            label: 'Проверить обновления',
          ),
        );
      case UpdatePhase.checking:
        children.addAll(const [
          LinearProgressIndicator(),
          SizedBox(height: 8),
          Text('Проверка обновлений…'),
        ]);
      case UpdatePhase.upToDate:
        children.addAll([
          Row(
            children: [
              Icon(Icons.verified_outlined, color: theme.colorScheme.primary),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  controller.message ?? 'Установлена последняя версия.',
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          _primaryButton(
            key: const Key('check-updates-button'),
            onPressed: controller.checkForUpdates,
            icon: Icons.refresh,
            label: 'Проверить снова',
          ),
        ]);
      case UpdatePhase.available:
        final available = manifest!;
        children.addAll([
          Text(
            'Доступно обновление ${available.version} (сборка ${available.displayBuild})',
            style: theme.textTheme.titleSmall?.copyWith(
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 4),
          if (available.notes.isNotEmpty) Text(available.notes),
          const SizedBox(height: 4),
          if (asset != null)
            Text(
              'Файл: ${asset.fileName}${asset.sizeLabel.isEmpty ? '' : ' · ${asset.sizeLabel}'}',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            )
          else
            Text(
              'В этом обновлении нет сборки для «${service.platformKey}».',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
          const SizedBox(height: 12),
          _primaryButton(
            key: const Key('download-update-button'),
            onPressed: asset == null ? null : controller.downloadAndInstall,
            icon: Icons.download,
            label: 'Скачать и установить',
          ),
        ]);
      case UpdatePhase.downloading:
        children.addAll([
          LinearProgressIndicator(value: controller.progress),
          const SizedBox(height: 8),
          Text(
            controller.progress == null
                ? 'Загрузка обновления…'
                : 'Загрузка обновления… ${(controller.progress! * 100).round()}%',
          ),
        ]);
      case UpdatePhase.done:
        children.addAll([
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(
                Icons.check_circle_outline,
                color: theme.colorScheme.primary,
              ),
              const SizedBox(width: 8),
              Expanded(child: Text(controller.message ?? 'Готово.')),
            ],
          ),
          const SizedBox(height: 12),
          _primaryButton(
            key: const Key('check-updates-button'),
            onPressed: controller.reset,
            icon: Icons.refresh,
            label: 'Проверить снова',
          ),
        ]);
      case UpdatePhase.error:
        children.addAll([
          Text(
            controller.message ?? 'Не удалось проверить обновления.',
            style: theme.textTheme.bodyMedium?.copyWith(
              color: theme.colorScheme.error,
            ),
          ),
          const SizedBox(height: 12),
          _primaryButton(
            key: const Key('check-updates-button'),
            onPressed: controller.checkForUpdates,
            icon: Icons.refresh,
            label: 'Повторить',
          ),
        ]);
    }

    if (controller.phase == UpdatePhase.available &&
        controller.manifestSource != null) {
      children.addAll([
        const SizedBox(height: 12),
        Text(
          'Источник: ${controller.manifestSource}',
          style: theme.textTheme.bodySmall?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
      ]);
    }

    return _SectionCard(
      title: 'Обновления',
      icon: Icons.system_update_alt,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: children,
      ),
    );
  }

  Widget _primaryButton({
    required Key key,
    required VoidCallback? onPressed,
    required IconData icon,
    required String label,
  }) {
    return FilledButton.icon(
      key: key,
      onPressed: onPressed,
      icon: Icon(icon),
      label: Text(label),
    );
  }
}

class _VpnCard extends StatelessWidget {
  const _VpnCard({required this.controller, this.generatorControllerFactory});

  final VpnController controller;
  final VpnGeneratorController Function()? generatorControllerFactory;

  Future<void> _openGenerator(BuildContext context) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => VpnGeneratorScreen(
          vpnController: controller,
          controllerFactory: generatorControllerFactory,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final config = controller.config;
    final capabilities = controller.capabilities;
    final statusText = 'Статус: ${vpnStateLabel(controller.state)}';
    final isDesktop =
        capabilities.platform == 'windows' || capabilities.platform == 'linux';
    final engineDescription = isDesktop
        ? 'Режим sidecar: sing-box запускается отдельным процессом, трафик '
              'системы направляется через локальный прокси 127.0.0.1. Профиль — '
              'конфигурация sing-box (JSON).'
        : 'Профиль — конфигурация sing-box (JSON). Движок входит в APK и '
              'обновляется вместе с приложением кнопкой «Проверить обновления».';

    return _SectionCard(
      title: 'Встроенный VPN',
      icon: Icons.vpn_lock_outlined,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            statusText,
            style: theme.textTheme.titleSmall?.copyWith(
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            'Движок: ${capabilities.engine.isNotEmpty ? capabilities.engine : 'sing-box libbox (NahemVPN build)'}'
            '${capabilities.engineVersion.isNotEmpty ? ' · ${capabilities.engineVersion}' : ''}. '
            '$engineDescription',
            style: theme.textTheme.bodySmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
          if (capabilities.reason.isNotEmpty &&
              controller.state != VpnState.connected) ...[
            const SizedBox(height: 8),
            Text(
              capabilities.reason,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
          ],
          if (controller.warnings.isNotEmpty) ...[
            const SizedBox(height: 8),
            for (final warning in controller.warnings)
              Padding(
                padding: const EdgeInsets.only(bottom: 4),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(
                      Icons.warning_amber_outlined,
                      size: 16,
                      color: theme.colorScheme.tertiary,
                    ),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Text(
                        warning,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
          ],
          const SizedBox(height: 12),
          if (config != null) ...[
            Text(config.summary, style: theme.textTheme.bodyMedium),
            const SizedBox(height: 12),
          ],
          Wrap(
            spacing: 12,
            runSpacing: 8,
            children: [
              OutlinedButton.icon(
                key: const Key('vpn-import-button'),
                onPressed: controller.busy
                    ? null
                    : () => _importConfig(context),
                icon: const Icon(Icons.upload_file_outlined),
                label: Text(
                  config == null
                      ? 'Импортировать конфигурацию'
                      : 'Заменить конфигурацию',
                ),
              ),
              OutlinedButton.icon(
                key: const Key('vpn-generator-button'),
                onPressed: controller.busy
                    ? null
                    : () => _openGenerator(context),
                icon: const Icon(Icons.auto_fix_high_outlined),
                label: const Text('Собрать профиль (WARP / Worker)'),
              ),
              if (config != null && controller.state == VpnState.connecting)
                OutlinedButton.icon(
                  key: const Key('vpn-refresh-button'),
                  onPressed: controller.busy ? null : controller.refreshStatus,
                  icon: const Icon(Icons.refresh),
                  label: const Text('Обновить статус'),
                ),
              if (config != null && controller.state != VpnState.connected)
                FilledButton.icon(
                  key: const Key('vpn-connect-button'),
                  onPressed: controller.busy ? null : controller.connect,
                  icon: const Icon(Icons.lock_outline),
                  label: const Text('Подключить'),
                ),
              if (config != null && controller.state == VpnState.connected)
                FilledButton.tonalIcon(
                  key: const Key('vpn-disconnect-button'),
                  onPressed: controller.busy ? null : controller.disconnect,
                  icon: const Icon(Icons.lock_open_outlined),
                  label: const Text('Отключить'),
                ),
              if (config != null)
                TextButton.icon(
                  key: const Key('vpn-remove-button'),
                  onPressed: controller.busy ? null : controller.removeConfig,
                  icon: const Icon(Icons.delete_outline),
                  label: const Text('Удалить конфигурацию'),
                ),
              if (controller.canCheckHub)
                OutlinedButton.icon(
                  key: const Key('vpn-check-hub-button'),
                  onPressed: controller.hubCheckBusy
                      ? null
                      : controller.checkHubConnectivity,
                  icon: controller.hubCheckBusy
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.lan_outlined),
                  label: const Text('Проверить связность с Hub'),
                ),
            ],
          ),
          if (controller.hubCheckMessage != null) ...[
            const SizedBox(height: 8),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(
                  controller.hubCheckOk == true
                      ? Icons.check_circle_outline
                      : Icons.error_outline,
                  size: 18,
                  color: controller.hubCheckOk == true
                      ? theme.colorScheme.primary
                      : theme.colorScheme.error,
                ),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    controller.hubCheckMessage!,
                    style: theme.textTheme.bodySmall,
                  ),
                ),
              ],
            ),
          ],
          if (controller.message != null) ...[
            const SizedBox(height: 12),
            Text(
              controller.message!,
              style: theme.textTheme.bodyMedium?.copyWith(
                color: controller.state == VpnState.error
                    ? theme.colorScheme.error
                    : theme.colorScheme.onSurface,
              ),
            ),
          ],
        ],
      ),
    );
  }

  Future<void> _importConfig(BuildContext context) async {
    controller.clearMessage();
    final text = await showDialog<String>(
      context: context,
      builder: (dialogContext) => const _VpnImportDialog(),
    );
    if (text == null || !context.mounted) return;
    await controller.saveConfigText(text);
  }
}

class _VpnImportDialog extends StatefulWidget {
  const _VpnImportDialog();

  @override
  State<_VpnImportDialog> createState() => _VpnImportDialogState();
}

class _VpnImportDialogState extends State<_VpnImportDialog> {
  final TextEditingController _textController = TextEditingController();

  @override
  void dispose() {
    _textController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Конфигурация sing-box (JSON)'),
      content: SizedBox(
        width: 520,
        child: TextField(
          key: const Key('vpn-config-field'),
          controller: _textController,
          minLines: 6,
          maxLines: 12,
          style: const TextStyle(fontFamily: 'monospace', fontSize: 13),
          decoration: const InputDecoration(
            border: OutlineInputBorder(),
            hintText: '{\n  "outbounds": [\n    {"type": "vless", "tag": "proxy", "server": "…", "server_port": 443, "uuid": "…"}\n  ]\n}',
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Отмена'),
        ),
        FilledButton(
          key: const Key('vpn-config-save-button'),
          onPressed: () {
            final text = _textController.text.trim();
            if (text.isEmpty) return;
            Navigator.of(context).pop(text);
          },
          child: const Text('Сохранить'),
        ),
      ],
    );
  }
}

class _LocalizationCard extends StatelessWidget {
  const _LocalizationCard({required this.controller});

  final LocalizationController controller;

  @override
  Widget build(BuildContext context) {
    final mode = controller.settings.mode;
    final modeLabel = mode == LocalizationMode.off ? 'выкл' : mode.label;
    return _SectionCard(
      title: 'RU-локализация',
      icon: Icons.translate,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            'Субтитры и голос на русском для фильмов без ру-локализации: '
            'поиск субтитров OpenSubtitles, офлайн-перевод Bergamot и синтез голоса Piper.',
          ),
          const SizedBox(height: 8),
          Text(
            'Режим: $modeLabel · Голос: ${controller.settings.voice}',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 12),
          FilledButton.tonalIcon(
            onPressed: () {
              Navigator.of(context).push(
                MaterialPageRoute<void>(
                  builder: (_) => LocalizationScreen(controller: controller),
                ),
              );
            },
            icon: const Icon(Icons.open_in_new),
            label: const Text('Открыть RU-локализацию'),
          ),
        ],
      ),
    );
  }
}

class _AboutCard extends StatelessWidget {
  const _AboutCard({required this.version});

  final AppVersion version;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'О приложении',
      icon: Icons.info_outline,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const OmniBrandMark(size: 52),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'OmniCinema',
                      style: theme.textTheme.titleLarge?.copyWith(
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    Text(
                      'Личный кинотеатр: фильмы, сериалы, ТВ и радио',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text('Версия: $version · ${AppConfig.platformLabel}'),
          const SizedBox(height: 4),
          Text('Сборка варианта: ${AppConfig.variant}'),
          const SizedBox(height: 4),
          SelectableText('Репозиторий: ${AppConfig.repoUrl}'),
          const SizedBox(height: 4),
          SelectableText('Релизы и зеркала: ${AppConfig.releasesUrl}'),
          const SizedBox(height: 4),
          SelectableText(
            'Встроенные компоненты: TorrServer MatriX.153 (GPL-3.0) — '
            'https://github.com/YouROK/TorrServer; PocketBase v0.40.6 '
            '(MIT) — https://github.com/pocketbase/pocketbase',
            key: const ValueKey('about-third-party-sidecars'),
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 10),
          Align(
            alignment: Alignment.centerLeft,
            child: OutlinedButton.icon(
              key: const ValueKey('about-licenses-button'),
              onPressed: () => showDialog<void>(
                context: context,
                builder: (_) => const _LicensesDialog(),
              ),
              icon: const Icon(Icons.description_outlined),
              label: const Text('Лицензии'),
            ),
          ),
        ],
      ),
    );
  }
}

class _LicensesDialog extends StatefulWidget {
  const _LicensesDialog();

  @override
  State<_LicensesDialog> createState() => _LicensesDialogState();
}

class _LicensesDialogState extends State<_LicensesDialog> {
  static const String _assetPath = 'assets/licenses/THIRD_PARTY_NOTICES.md';

  late Future<String> _future;

  @override
  void initState() {
    super.initState();
    _future = _load();
  }

  Future<String> _load() => rootBundle.loadString(_assetPath);

  void _retry() {
    setState(() {
      _future = _load();
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AlertDialog(
      title: const Text('Лицензии и сторонние компоненты'),
      content: SizedBox(
        width: 560,
        height: 340,
        child: FutureBuilder<String>(
          future: _future,
          builder: (context, snapshot) {
            if (snapshot.connectionState != ConnectionState.done) {
              return const Center(
                child: CircularProgressIndicator(
                  key: ValueKey('licenses-loading'),
                ),
              );
            }
            if (snapshot.hasError) {
              return Center(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const Icon(Icons.error_outline, size: 32),
                    const SizedBox(height: 8),
                    const Text(
                      'Не удалось загрузить текст лицензий',
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 12),
                    OutlinedButton.icon(
                      key: const ValueKey('licenses-retry-button'),
                      onPressed: _retry,
                      icon: const Icon(Icons.refresh),
                      label: const Text('Повторить'),
                    ),
                  ],
                ),
              );
            }
            final text = snapshot.data?.trim() ?? '';
            if (text.isEmpty) {
              return const Center(child: Text('Файл лицензий пуст'));
            }
            return SingleChildScrollView(
              key: const ValueKey('licenses-scroll'),
              child: SelectableText(text, style: theme.textTheme.bodySmall),
            );
          },
        ),
      ),
      actions: [
        TextButton(
          key: const ValueKey('licenses-close-button'),
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Закрыть'),
        ),
      ],
    );
  }
}
