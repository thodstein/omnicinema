import 'dart:async';

import 'package:flutter/services.dart' show rootBundle;
import 'package:material_ui/material_ui.dart';

import '../../api/hub_models.dart';
import '../../core/app_config.dart';
import '../../core/app_version.dart';
import '../../core/image_cache_policy.dart';
import '../../ui/ambient_background.dart';
import '../../ui/brand_mark.dart';
import '../../ui/design_tokens.dart';
import '../../ui/media_widgets.dart' show SectionHeader;
import '../../ui/omni_components.dart';
import '../../ui/theme_controller.dart';
import '../../ui/tv_settings_card.dart';
import '../account/account_card.dart';
import '../account/account_controller.dart';
import '../localization/localization_controller.dart';
import '../localization/localization_models.dart';
import '../localization/localization_screen.dart';
import '../profiles/pin_dialogs.dart';
import '../profiles/profile_controller.dart';
import '../updates/update_controller.dart';
import '../updates/update_manifest.dart';
import '../vpn/vpn_controller.dart';
import '../vpn/vpn_generator_controller.dart';
import '../vpn/vpn_generator_screen.dart';
import '../vpn/vpn_models.dart';
import 'playback_preferences.dart';
import 'translation_preferences.dart';

/// Settings hub: explicit-button updates, built-in VPN, account/sync,
/// appearance, playback/subtitles, TV behaviour and app info.
///
/// Visual layout: "Aurora" obsidian ambient backdrop, a centered column
/// (max 1100 px) of glass cards grouped into titled sections, pill switches
/// and sliders, and D-Pad friendly focus order.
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
    this.scrobbleStatusLoader,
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

  /// Optional loader of the Hub scrobble provider status
  /// (`GET /api/v1/scrobble/status`). Called once from the playback card.
  ///
  /// When null the playback card shows a generic hint about the Hub
  /// environment variables instead of probing the Hub.
  final Future<ScrobbleStatus> Function()? scrobbleStatusLoader;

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
        return _SettingsScaffold(
          children: [
            const _SettingsHeader(),
            if (profileController != null)
              _SettingsSection(
                title: 'Профиль и доступ',
                subtitle: 'PIN, детский режим и защита контента',
                children: [
                  _ProfilesCard(
                    key: const ValueKey('settings-card-profiles'),
                    controller: profileController!,
                  ),
                ],
              ),
            _SettingsSection(
              title: 'Обновления',
              subtitle: 'Проверка и установка сборок только по кнопке',
              children: [
                _UpdatesCard(
                  key: const ValueKey('settings-card-updates'),
                  controller: updateController,
                ),
              ],
            ),
            _SettingsSection(
              title: 'VPN и сеть',
              subtitle: 'Встроенный движок sing-box libbox',
              children: [
                _VpnCard(
                  key: const ValueKey('settings-card-vpn'),
                  controller: vpnController,
                  generatorControllerFactory: vpnGeneratorControllerFactory,
                ),
              ],
            ),
            if (localizationController != null)
              _SettingsSection(
                title: 'Локализация',
                subtitle: 'Субтитры и голос на русском',
                children: [
                  _LocalizationCard(
                    key: const ValueKey('settings-card-localization'),
                    controller: localizationController!,
                  ),
                ],
              ),
            _SettingsSection(
              title: 'Синхронизация',
              subtitle: 'PocketBase, история и настройки между устройствами',
              children: [
                AccountCard(
                  key: const ValueKey('settings-card-account'),
                  controller: accountController,
                ),
              ],
            ),
            if (themeController != null)
              _SettingsSection(
                title: 'Оформление',
                subtitle: 'Тема интерфейса и акцентная палитра',
                children: [
                  _AppearanceCard(
                    key: const ValueKey('settings-card-appearance'),
                    controller: themeController!,
                  ),
                ],
              ),
            _SettingsSection(
              title: 'Каталог и перевод',
              subtitle: 'Автоперевод описаний иностранных источников',
              children: [
                _TranslationPreferencesCard(
                  key: const ValueKey('settings-card-translation'),
                  store: translationPreferencesStore,
                ),
              ],
            ),
            _SettingsSection(
              title: 'Воспроизведение и субтитры',
              subtitle: 'Плеер, синхронизация звука, субтитры и скробблинг',
              children: [
                _PlaybackPreferencesCard(
                  key: const ValueKey('settings-card-playback'),
                  store: playbackPreferencesStore,
                  scrobbleStatusLoader: scrobbleStatusLoader,
                ),
              ],
            ),
            const _SettingsSection(
              title: 'IPTV и ТВ',
              subtitle: 'Заставка и поведение на телевизоре',
              children: [TvSettingsCard()],
            ),
            _SettingsSection(
              title: 'О приложении',
              subtitle: 'Версия, репозиторий, компоненты и лицензии',
              children: [
                _AboutCard(
                  key: const ValueKey('settings-card-about'),
                  version: updateController.service.currentVersion,
                ),
              ],
            ),
          ],
        );
      },
    );
  }

  Widget _buildKidsSettings(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return _SettingsScaffold(
      contentMaxWidth: 720,
      paddingTop: 24,
      paddingBottom: 32,
      children: [
        const OmniEyebrow(text: 'Детский профиль', icon: Icons.child_care),
        const SizedBox(height: OmniSpacing.xs),
        Semantics(
          header: true,
          child: Text(
            'Детский режим',
            textAlign: TextAlign.center,
            style: theme.textTheme.headlineSmall?.copyWith(
              fontWeight: FontWeight.w800,
              letterSpacing: -0.4,
            ),
          ),
        ),
        const SizedBox(height: OmniSpacing.md),
        OmniGlassPanel(
          radius: OmniRadii.panel,
          padding: const EdgeInsets.all(OmniSpacing.lg),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(
                  width: 84,
                  height: 84,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: <Color>[
                        scheme.primary.withValues(alpha: 0.26),
                        scheme.tertiary.withValues(alpha: 0.16),
                      ],
                    ),
                    border: Border.all(
                      color: scheme.primary.withValues(alpha: 0.36),
                    ),
                  ),
                  child: Icon(
                    Icons.child_care_outlined,
                    size: 38,
                    color: scheme.primary,
                  ),
                ),
              ),
              const SizedBox(height: OmniSpacing.md),
              Text(
                'Включён безопасный каталог: только детские рейтинги. '
                'Настройки, VPN и обновления доступны в стандартном профиле.',
                textAlign: TextAlign.center,
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: OmniSpacing.lg),
              FilledButton.icon(
                key: const ValueKey('kids-exit-button'),
                onPressed: () =>
                    showExitKidsDialog(context, profileController!),
                icon: const Icon(Icons.lock_open),
                label: const Text('Выйти из детского режима'),
              ),
              const SizedBox(height: OmniSpacing.sm),
              OutlinedButton.icon(
                onPressed: () => showSetPinDialog(context, profileController!),
                icon: const Icon(Icons.password),
                label: const Text('Изменить PIN'),
              ),
            ],
          ),
        ),
        const SizedBox(height: OmniSpacing.lg),
        _AboutCard(version: updateController.service.currentVersion),
      ],
    );
  }
}

/// Root layout of the settings screen: obsidian ambient backdrop, a
/// transparent scaffold and a centered responsive column (max 1100 px by
/// default) with a single scrollable [ListView] for D-Pad/touch scrolling.
class _SettingsScaffold extends StatelessWidget {
  const _SettingsScaffold({
    required this.children,
    this.contentMaxWidth = 1100,
    this.paddingTop = OmniSpacing.lg,
    this.paddingBottom = 40,
  });

  final List<Widget> children;
  final double contentMaxWidth;
  final double paddingTop;
  final double paddingBottom;

  @override
  Widget build(BuildContext context) {
    return OmniAmbientBackground(
      child: Scaffold(
        backgroundColor: Colors.transparent,
        body: Center(
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: contentMaxWidth),
            child: LayoutBuilder(
              builder: (context, constraints) {
                final width = constraints.maxWidth;
                final horizontal = width < 480
                    ? OmniSpacing.md
                    : width < 840
                    ? OmniSpacing.xl
                    : OmniSpacing.xxl;
                return FocusTraversalGroup(
                  child: ListView(
                    padding: EdgeInsets.fromLTRB(
                      horizontal,
                      paddingTop,
                      horizontal,
                      paddingBottom,
                    ),
                    children: children,
                  ),
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}

class _SettingsHeader extends StatelessWidget {
  const _SettingsHeader();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: OmniSpacing.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const OmniEyebrow(text: 'Настройки', icon: Icons.tune_rounded),
          const SizedBox(height: 6),
          Semantics(
            header: true,
            child: Text(
              'Настройки',
              style: theme.textTheme.headlineMedium?.copyWith(
                fontWeight: FontWeight.w900,
                letterSpacing: -0.4,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// Grouped settings section: a [SectionHeader] (shared design-system title
/// with the accent hairline) followed by its glass cards.
class _SettingsSection extends StatelessWidget {
  const _SettingsSection({
    required this.title,
    required this.children,
    this.subtitle,
  });

  final String title;
  final String? subtitle;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: OmniSpacing.lg),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(title: title, subtitle: subtitle),
          const SizedBox(height: OmniSpacing.sm),
          for (var i = 0; i < children.length; i++) ...[
            if (i > 0) const SizedBox(height: OmniSpacing.sm),
            children[i],
          ],
        ],
      ),
    );
  }
}

/// Frosted-glass card with an accent icon medallion, title and subtitle.
/// Replaces the legacy Material [Card] across the settings screen.
class _SectionCard extends StatelessWidget {
  const _SectionCard({
    required this.title,
    required this.icon,
    required this.child,
    this.subtitle,
  });

  final String title;
  final String? subtitle;
  final IconData icon;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return OmniGlassPanel(
      radius: OmniRadii.panel,
      padding: const EdgeInsets.all(OmniSpacing.lg),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Container(
                width: 42,
                height: 42,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[
                      scheme.primary.withValues(alpha: 0.26),
                      scheme.tertiary.withValues(alpha: 0.14),
                    ],
                  ),
                  border: Border.all(
                    color: scheme.primary.withValues(alpha: 0.36),
                  ),
                ),
                child: Icon(icon, size: 20, color: scheme.primary),
              ),
              const SizedBox(width: OmniSpacing.sm),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleMedium?.copyWith(
                        fontWeight: FontWeight.w800,
                        letterSpacing: -0.2,
                      ),
                    ),
                    if (subtitle != null && subtitle!.trim().isNotEmpty) ...[
                      const SizedBox(height: 2),
                      Text(
                        subtitle!,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: OmniSpacing.sm + 2),
          child,
        ],
      ),
    );
  }
}

/// Rounded "pill" surface that groups a switch or slider row with its
/// label, giving every control a consistent tap/focus target on TV. Uses a
/// [Material] (not a colored [DecoratedBox]) so ink splashes of the enclosed
/// [ListTile] stay visible.
///
/// Адаптировано из donors/moonfin/lib/ui/screens/settings/subtitle_customization_screen.dart
/// и donors/fladder/lib/screens/settings/widgets/settings_list_group.dart
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
class _ControlShell extends StatelessWidget {
  const _ControlShell({
    required this.child,
    this.padding = const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
  });

  final Widget child;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Material(
      color: scheme.surfaceContainerHigh.withValues(alpha: 0.30),
      elevation: 0,
      clipBehavior: Clip.antiAlias,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(OmniRadii.control + 4),
        side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.55)),
      ),
      child: Padding(padding: padding, child: child),
    );
  }
}

/// Responsive "caption + dropdown" row: a compact horizontal row on wide
/// layouts and a stacked full-width control on narrow (320 px) screens.
class _SettingRow extends StatelessWidget {
  const _SettingRow({required this.label, required this.builder});

  final String label;

  /// Builds the trailing control; [expanded] is true in the stacked narrow
  /// layout, where the control should stretch to the available width.
  final Widget Function(BuildContext context, bool expanded) builder;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final text = Text(label, style: theme.textTheme.bodyMedium);
    return LayoutBuilder(
      builder: (context, constraints) {
        final stacked = constraints.maxWidth < 800;
        if (stacked) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [text, const SizedBox(height: 2), builder(context, true)],
          );
        }
        return Row(
          children: [
            Expanded(child: text),
            const SizedBox(width: 8),
            builder(context, false),
          ],
        );
      },
    );
  }
}

class _ProfilesCard extends StatelessWidget {
  const _ProfilesCard({super.key, required this.controller});

  final ProfileController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'Профили и PIN',
      subtitle: 'Защита детского профиля и Vault',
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
  const _AppearanceCard({super.key, required this.controller});

  final ThemeController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) => _SectionCard(
        title: 'Тема и акценты',
        subtitle: 'Тёмная, светлая или системная тема и цвет акцента',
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
                    avatar: Container(
                      width: 16,
                      height: 16,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: LinearGradient(
                          begin: Alignment.topLeft,
                          end: Alignment.bottomRight,
                          colors: palette.previewGradient,
                        ),
                      ),
                    ),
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
  const _TranslationPreferencesCard({super.key, required this.store});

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
      title: 'Перевод описаний',
      subtitle: 'Встроенный переводчик Hub для зарубежных источников',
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
            _ControlShell(
              child: SwitchListTile(
                key: const ValueKey('settings-auto-translate-overview'),
                contentPadding: const EdgeInsets.symmetric(horizontal: 10),
                dense: true,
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
            ),
        ],
      ),
    );
  }
}

class _PlaybackPreferencesCard extends StatefulWidget {
  const _PlaybackPreferencesCard({
    super.key,
    this.store,
    this.scrobbleStatusLoader,
  });

  final PlaybackPreferencesStore? store;
  final Future<ScrobbleStatus> Function()? scrobbleStatusLoader;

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
  double _subtitlePosition = PlaybackPreferences.defaultSubtitlePosition;
  double _subtitleOutline = PlaybackPreferences.defaultSubtitleOutline;
  int _audioDelayMs = 0;
  int _subtitleDelayMs = 0;
  bool _scrobblingEnabled = true;
  bool _smartDownloadsEnabled = false;
  bool _miniPlayerEnabled = true;
  VideoDecoderMode _decoderMode = VideoDecoderMode.auto;
  bool _lowMemoryMode = false;
  int _posterCacheLimitMb = PlaybackPreferences.defaultPosterCacheLimitMb;
  bool _loading = true;
  bool _saving = false;
  ScrobbleStatus? _scrobbleStatus;
  bool _scrobbleLoading = false;
  bool _scrobbleError = false;

  static const _qualities = <(String, String)>[
    ('', 'Авто (по рейтингу Hub)'),
    ('4K', '4K (DV / HDR / UHD)'),
    ('1080p', '1080p'),
    ('720p', '720p'),
    ('SD', 'SD'),
  ];

  static const _stillWatchingMinuteOptions = <int>[60, 90, 120, 150, 180];
  static const _stillWatchingEpisodeOptions = <int>[1, 2, 3, 4, 5];

  /// UI slider bounds for sync offsets (50 ms steps, zero included). The
  /// persisted range stays wider (±5000 ms in [PlaybackPreferences]).
  static const int _delaySliderMinMs = -2000;
  static const int _delaySliderMaxMs = 2000;
  static const int _delaySliderStepMs = 50;
  static const int _delaySliderDivisions = 80;

  /// Poster cache limits are stored in 64..1024 MiB and edited in 32 MiB steps.
  static const int _posterCacheStepMb = 32;
  static const int _posterCacheDivisions =
      (PlaybackPreferences.maxPosterCacheLimitMb -
          PlaybackPreferences.minPosterCacheLimitMb) ~/
      _posterCacheStepMb;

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
    if (widget.scrobbleStatusLoader != null) {
      _scrobbleLoading = true;
      unawaited(_loadScrobbleStatus());
    }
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
        _subtitlePosition = PlaybackPreferences.clampSubtitlePosition(
          prefs.subtitlePosition,
        );
        _subtitleOutline = PlaybackPreferences.clampSubtitleOutline(
          prefs.subtitleOutline,
        );
        _audioDelayMs = PlaybackPreferences.clampAudioDelayMs(
          prefs.audioDelayMs,
        );
        _subtitleDelayMs = PlaybackPreferences.clampSubtitleDelayMs(
          prefs.subtitleDelayMs,
        );
        _scrobblingEnabled = prefs.scrobblingEnabled;
        _smartDownloadsEnabled = prefs.smartDownloadsEnabled;
        _miniPlayerEnabled = prefs.miniPlayerEnabled;
        _decoderMode = prefs.decoderMode;
        _lowMemoryMode = prefs.lowMemoryMode;
        _posterCacheLimitMb = PlaybackPreferences.clampPosterCacheLimitMb(
          prefs.posterCacheLimitMb,
        );
        _loading = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loading = false);
    }
  }

  /// Probes the Hub scrobble provider status once when a loader was provided.
  /// Errors are surfaced as a retryable Russian message; tokens are never
  /// logged or displayed.
  Future<void> _loadScrobbleStatus() async {
    final loader = widget.scrobbleStatusLoader;
    if (loader == null) return;
    if (!_scrobbleLoading && mounted) {
      setState(() {
        _scrobbleLoading = true;
        _scrobbleError = false;
      });
    }
    try {
      final status = await loader();
      if (!mounted) return;
      setState(() {
        _scrobbleStatus = status;
        _scrobbleLoading = false;
        _scrobbleError = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _scrobbleStatus = null;
        _scrobbleLoading = false;
        _scrobbleError = true;
      });
    }
  }

  Future<void> _save() async {
    if (_saving) return;
    setState(() => _saving = true);
    var saved = true;
    final next = PlaybackPreferences(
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
      subtitlePosition: PlaybackPreferences.clampSubtitlePosition(
        _subtitlePosition,
      ),
      subtitleOutline: PlaybackPreferences.clampSubtitleOutline(
        _subtitleOutline,
      ),
      audioDelayMs: PlaybackPreferences.clampAudioDelayMs(_audioDelayMs),
      subtitleDelayMs: PlaybackPreferences.clampSubtitleDelayMs(
        _subtitleDelayMs,
      ),
      scrobblingEnabled: _scrobblingEnabled,
      smartDownloadsEnabled: _smartDownloadsEnabled,
      miniPlayerEnabled: _miniPlayerEnabled,
      decoderMode: _decoderMode,
      lowMemoryMode: _lowMemoryMode,
      posterCacheLimitMb: PlaybackPreferences.clampPosterCacheLimitMb(
        _posterCacheLimitMb,
      ),
    );
    try {
      await _store.save(next);
    } catch (_) {
      saved = false;
    }
    if (saved) {
      // Apply the low-memory / poster-cache limits immediately (Kazumi-style
      // low-memory mode) without waiting for an app restart.
      applyImageCachePolicy(next);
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

  /// Signed millisecond label used by both sync-offset sliders ("+0", "-250",
  /// "+750").
  ///
  /// Адаптировано из donors/plezy/lib/utils/formatters.dart (formatSyncOffset)
  /// (docs/11_OPEN_SOURCE_DONORS.md §10).
  static String _formatSignedMs(int ms) => ms >= 0 ? '+$ms' : '$ms';

  static int _snapDelayMs(double value) {
    final snapped = (value / _delaySliderStepMs).round() * _delaySliderStepMs;
    return snapped.clamp(_delaySliderMinMs, _delaySliderMaxMs);
  }

  static int _snapPosterCacheLimitMb(double value) {
    final stepped = (value / _posterCacheStepMb).round() * _posterCacheStepMb;
    return PlaybackPreferences.clampPosterCacheLimitMb(stepped);
  }

  /// Effective poster cache limit shown in the UI: capped at 96 MiB while the
  /// low-memory mode is enabled.
  int get _effectivePosterCacheMb => effectivePosterCacheLimitFor(
    lowMemoryMode: _lowMemoryMode,
    posterCacheLimitMb: _posterCacheLimitMb,
  );

  String _posterCacheLabel() {
    final effective = _effectivePosterCacheMb;
    if (_lowMemoryMode && effective < _posterCacheLimitMb) {
      return 'Лимит кэша постеров: $effective МБ '
          '(экономный режим, задано $_posterCacheLimitMb МБ)';
    }
    return 'Лимит кэша постеров: $effective МБ';
  }

  Widget _toggleTile({
    required Key key,
    required String title,
    required bool value,
    required ValueChanged<bool> onChanged,
    String? subtitle,
  }) {
    return Padding(
      padding: const EdgeInsets.only(top: OmniSpacing.xs),
      child: _ControlShell(
        child: SwitchListTile(
          key: key,
          contentPadding: const EdgeInsets.symmetric(horizontal: 10),
          dense: true,
          title: Text(title),
          subtitle: subtitle == null ? null : Text(subtitle),
          value: value,
          onChanged: onChanged,
        ),
      ),
    );
  }

  // Адаптировано из donors/moonfin/lib/ui/screens/settings/subtitle_customization_screen.dart (_sliderTile)
  // и donors/kazumi/lib/pages/settings/player_settings.dart (SettingsSliderTile)
  // (docs/11_OPEN_SOURCE_DONORS.md §10): подпись и слайдер в одном блоке настроек.
  Widget _sliderBlock({
    required Key key,
    required String label,
    required double value,
    required double min,
    required double max,
    required int divisions,
    required ValueChanged<double> onChanged,
    String? sliderLabel,
  }) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: theme.textTheme.bodyMedium?.copyWith(
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 2),
          Slider(
            key: key,
            min: min,
            max: max,
            divisions: divisions,
            value: value.clamp(min, max).toDouble(),
            label: sliderLabel,
            onChanged: onChanged,
          ),
        ],
      ),
    );
  }

  Widget _buildScrobbleStatus(BuildContext context, ThemeData theme) {
    final loader = widget.scrobbleStatusLoader;
    final scheme = theme.colorScheme;
    if (loader == null) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(4, 6, 4, 2),
        child: Text(
          'Настраивается в Hub (TRAKT_ACCESS_TOKEN / SHIKIMORI_TOKEN)',
          style: theme.textTheme.bodySmall?.copyWith(
            color: scheme.onSurfaceVariant,
          ),
        ),
      );
    }
    if (_scrobbleLoading) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(4, 6, 4, 2),
        child: Row(
          children: [
            const SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(
                key: ValueKey('settings-scrobble-loading'),
                strokeWidth: 2,
              ),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                'Проверка статуса скробблинга…',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          ],
        ),
      );
    }
    if (_scrobbleError) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(4, 6, 0, 2),
        child: Row(
          children: [
            Icon(Icons.error_outline_rounded, size: 18, color: scheme.error),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                'Статус скробблинга недоступен',
                key: const ValueKey('settings-scrobble-error'),
                style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
              ),
            ),
            IconButton(
              key: const ValueKey('settings-scrobble-retry'),
              tooltip: 'Повторить',
              onPressed: () => unawaited(_loadScrobbleStatus()),
              icon: const Icon(Icons.refresh_rounded, size: 20),
            ),
          ],
        ),
      );
    }
    final status = _scrobbleStatus;
    if (status == null) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 6, 4, 2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                status.enabled
                    ? Icons.cloud_done_outlined
                    : Icons.cloud_off_outlined,
                size: 18,
                color: status.enabled
                    ? scheme.primary
                    : scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  'Скробблинг Hub: ${status.enabled ? 'включён' : 'выключен'}',
                  key: const ValueKey('settings-scrobble-status'),
                  style: theme.textTheme.bodySmall?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _scrobbleChip(
                context,
                id: 'trakt',
                label: 'Trakt',
                status: status,
              ),
              _scrobbleChip(
                context,
                id: 'shikimori',
                label: 'Shikimori',
                status: status,
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _scrobbleChip(
    BuildContext context, {
    required String id,
    required String label,
    required ScrobbleStatus status,
  }) {
    final configured = status.isConfigured(id);
    final scheme = Theme.of(context).colorScheme;
    return Chip(
      key: ValueKey('settings-scrobble-$id'),
      visualDensity: VisualDensity.compact,
      avatar: Icon(
        configured
            ? Icons.check_circle_outline_rounded
            : Icons.radio_button_unchecked,
        size: 16,
        color: configured ? scheme.primary : scheme.onSurfaceVariant,
      ),
      label: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text('$label: '),
          Text(configured ? 'настроен' : 'не настроен'),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return _SectionCard(
      title: 'Воспроизведение и озвучка',
      subtitle: 'Студия, качество, AFR, субтитры, задержки и скробблинг',
      icon: Icons.tune_rounded,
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
                    color: scheme.onSurfaceVariant,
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
                _SettingRow(
                  label: 'Предпочитаемое качество',
                  builder: (context, expanded) => DropdownButton<String>(
                    key: const ValueKey('playback-quality-dropdown'),
                    isExpanded: expanded,
                    value: _quality,
                    underline: const SizedBox.shrink(),
                    items: [
                      for (final item in _qualities)
                        DropdownMenuItem(
                          value: item.$1,
                          child: Text(
                            item.$2,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                    ],
                    onChanged: (value) =>
                        setState(() => _quality = value ?? ''),
                  ),
                ),
                _toggleTile(
                  key: const ValueKey('playback-autoskip-switch'),
                  title: 'Автоматически пропускать интро',
                  subtitle: 'Скип заставки по маркерам TheIntroDB и главам MKV',
                  value: _autoSkipIntro,
                  onChanged: (value) => setState(() => _autoSkipIntro = value),
                ),
                _toggleTile(
                  key: const ValueKey('playback-still-watching-switch'),
                  title: 'Контроль «Вы всё ещё смотрите?»',
                  subtitle:
                      'Пауза и подтверждение после долгого просмотра или '
                      'нескольких серий подряд',
                  value: _stillWatchingEnabled,
                  onChanged: (value) =>
                      setState(() => _stillWatchingEnabled = value),
                ),
                if (_stillWatchingEnabled) ...[
                  const SizedBox(height: 4),
                  _SettingRow(
                    label: 'Порог по времени',
                    builder: (context, expanded) => DropdownButton<int>(
                      key: const ValueKey(
                        'playback-still-watching-minutes-dropdown',
                      ),
                      isExpanded: expanded,
                      value: _stillWatchingMinutes,
                      underline: const SizedBox.shrink(),
                      items: [
                        for (final minutes in _minuteItems())
                          DropdownMenuItem(
                            value: minutes,
                            child: Text(
                              '$minutes мин',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                      ],
                      onChanged: (value) => setState(() {
                        if (value != null) _stillWatchingMinutes = value;
                      }),
                    ),
                  ),
                  const SizedBox(height: 4),
                  _SettingRow(
                    label: 'Порог по сериям',
                    builder: (context, expanded) => DropdownButton<int>(
                      key: const ValueKey(
                        'playback-still-watching-episodes-dropdown',
                      ),
                      isExpanded: expanded,
                      value: _stillWatchingEpisodes,
                      underline: const SizedBox.shrink(),
                      items: [
                        for (final episodes in _episodeItems())
                          DropdownMenuItem(
                            value: episodes,
                            child: Text(
                              '$episodes сер.',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                      ],
                      onChanged: (value) => setState(() {
                        if (value != null) _stillWatchingEpisodes = value;
                      }),
                    ),
                  ),
                ],
                _toggleTile(
                  key: const ValueKey('playback-afr-switch'),
                  title: 'Частота экрана (AFR)',
                  subtitle:
                      'Подстраивать частоту обновления экрана под fps видео '
                      '(Android TV: 23.976 / 24 / 25 / 30 / 50 / 60 Гц, HDMI). '
                      'На остальных платформах недоступно.',
                  value: _afrEnabled,
                  onChanged: (value) => setState(() => _afrEnabled = value),
                ),
                _toggleTile(
                  key: const ValueKey('playback-audio-passthrough-switch'),
                  title: 'Пропуск звука Dolby/DTS (passthrough)',
                  subtitle:
                      'Передавать AC3 / E-AC3 / DTS / Dolby Atmos без '
                      'декодирования на ресивер или телевизор по HDMI '
                      '(Android TV). На встроенных динамиках может не работать.',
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
                const SizedBox(height: 4),
                _sliderBlock(
                  key: const ValueKey('playback-subtitle-size-slider'),
                  label: 'Размер субтитров: ${_subtitleFontSize.round()}',
                  value: _subtitleFontSize,
                  min: PlaybackPreferences.minSubtitleFontSize,
                  max: PlaybackPreferences.maxSubtitleFontSize,
                  divisions: 32,
                  sliderLabel: '${_subtitleFontSize.round()}',
                  onChanged: (value) =>
                      setState(() => _subtitleFontSize = value.roundToDouble()),
                ),
                _sliderBlock(
                  key: const ValueKey('playback-subtitle-bg-slider'),
                  label:
                      'Фон субтитров: '
                      '${(_subtitleBackgroundOpacity * 100).round()}%',
                  value: _subtitleBackgroundOpacity,
                  min: PlaybackPreferences.minSubtitleBackgroundOpacity,
                  max: PlaybackPreferences.maxSubtitleBackgroundOpacity,
                  divisions: 9,
                  sliderLabel: '${(_subtitleBackgroundOpacity * 100).round()}%',
                  onChanged: (value) => setState(
                    () => _subtitleBackgroundOpacity =
                        (value * 10).roundToDouble() / 10,
                  ),
                ),
                _sliderBlock(
                  key: const ValueKey('playback-subtitle-position-slider'),
                  label:
                      'Позиция субтитров (% от низа): '
                      '${_subtitlePosition.round()}',
                  value: _subtitlePosition,
                  min: PlaybackPreferences.minSubtitlePosition,
                  max: PlaybackPreferences.maxSubtitlePosition,
                  divisions: 50,
                  sliderLabel: '${_subtitlePosition.round()}%',
                  onChanged: (value) => setState(
                    () => _subtitlePosition =
                        PlaybackPreferences.clampSubtitlePosition(
                          value.roundToDouble(),
                        ),
                  ),
                ),
                _sliderBlock(
                  key: const ValueKey('playback-subtitle-outline-slider'),
                  label:
                      'Обводка субтитров: '
                      '${_subtitleOutline.toStringAsFixed(1)}',
                  value: _subtitleOutline,
                  min: PlaybackPreferences.minSubtitleOutline,
                  max: PlaybackPreferences.maxSubtitleOutline,
                  divisions: 8,
                  sliderLabel: _subtitleOutline.toStringAsFixed(1),
                  onChanged: (value) => setState(
                    () => _subtitleOutline =
                        PlaybackPreferences.clampSubtitleOutline(value),
                  ),
                ),
                _SettingRow(
                  label: 'Режим кадра',
                  builder: (context, expanded) => DropdownButton<VideoFitMode>(
                    key: const ValueKey('playback-video-fit-dropdown'),
                    isExpanded: expanded,
                    value: _videoFit,
                    underline: const SizedBox.shrink(),
                    items: [
                      for (final mode in VideoFitMode.values)
                        DropdownMenuItem(
                          value: mode,
                          child: Text(
                            mode.label,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                    ],
                    onChanged: (value) {
                      if (value != null) setState(() => _videoFit = value);
                    },
                  ),
                ),
                const SizedBox(height: 8),
                const Divider(),
                const SizedBox(height: 8),
                Text(
                  'Декодер и память',
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  'Аппаратный декодер использует GPU (быстрее и меньше '
                  'нагружает процессор), программный совместим со всеми '
                  'кодеками. Экономный режим ограничивает кэш постеров '
                  '96 МБ.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 8),
                _SettingRow(
                  label: 'Декодер видео',
                  builder: (context, _) => SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: SegmentedButton<VideoDecoderMode>(
                      key: const ValueKey('settings-decoder-segmented'),
                      showSelectedIcon: false,
                      segments: [
                        for (final mode in VideoDecoderMode.values)
                          ButtonSegment<VideoDecoderMode>(
                            value: mode,
                            label: Text(
                              mode.label,
                              key: ValueKey('settings-decoder-${mode.value}'),
                            ),
                          ),
                      ],
                      selected: {_decoderMode},
                      onSelectionChanged: (selection) =>
                          setState(() => _decoderMode = selection.first),
                    ),
                  ),
                ),
                _toggleTile(
                  key: const ValueKey('settings-low-memory'),
                  title: 'Экономный режим памяти',
                  subtitle:
                      'Ограничивает кэш постеров 96 МБ и уменьшает число '
                      'хранимых изображений',
                  value: _lowMemoryMode,
                  onChanged: (value) => setState(() => _lowMemoryMode = value),
                ),
                _sliderBlock(
                  key: const ValueKey('settings-poster-cache'),
                  label: _posterCacheLabel(),
                  value: _posterCacheLimitMb.toDouble(),
                  min: PlaybackPreferences.minPosterCacheLimitMb.toDouble(),
                  max: PlaybackPreferences.maxPosterCacheLimitMb.toDouble(),
                  divisions: _posterCacheDivisions,
                  sliderLabel: '$_effectivePosterCacheMb МБ',
                  onChanged: (value) => setState(
                    () => _posterCacheLimitMb = _snapPosterCacheLimitMb(value),
                  ),
                ),
                const SizedBox(height: 8),
                const Divider(),
                const SizedBox(height: 8),
                Text(
                  'Звук и задержки',
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  'Коррекция рассинхрона звука и субтитров. Шаг 50 мс, '
                  'положительное значение задерживает дорожку.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                // Адаптировано из donors/plezy/lib/widgets/video_controls/widgets/sync_offset_control.dart
                // и donors/kazumi/lib/pages/settings/player_settings.dart (docs/11_OPEN_SOURCE_DONORS.md §10):
                // слайдеры задержки звука/субтитров с шагом 50 мс и нулём.
                _sliderBlock(
                  key: const ValueKey('playback-audio-delay-slider'),
                  label: 'Задержка звука: ${_formatSignedMs(_audioDelayMs)} мс',
                  value: _audioDelayMs.toDouble(),
                  min: _delaySliderMinMs.toDouble(),
                  max: _delaySliderMaxMs.toDouble(),
                  divisions: _delaySliderDivisions,
                  sliderLabel: '${_formatSignedMs(_audioDelayMs)} мс',
                  onChanged: (value) => setState(
                    () => _audioDelayMs = PlaybackPreferences.clampAudioDelayMs(
                      _snapDelayMs(value),
                    ),
                  ),
                ),
                _sliderBlock(
                  key: const ValueKey('playback-subtitle-delay-slider'),
                  label:
                      'Задержка субтитров: '
                      '${_formatSignedMs(_subtitleDelayMs)} мс',
                  value: _subtitleDelayMs.toDouble(),
                  min: _delaySliderMinMs.toDouble(),
                  max: _delaySliderMaxMs.toDouble(),
                  divisions: _delaySliderDivisions,
                  sliderLabel: '${_formatSignedMs(_subtitleDelayMs)} мс',
                  onChanged: (value) => setState(
                    () => _subtitleDelayMs =
                        PlaybackPreferences.clampSubtitleDelayMs(
                          _snapDelayMs(value),
                        ),
                  ),
                ),
                const SizedBox(height: 8),
                const Divider(),
                const SizedBox(height: 8),
                Text(
                  'Скробблинг и дополнительные функции',
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 2),
                _ControlShell(
                  padding: const EdgeInsets.fromLTRB(6, 2, 6, 8),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      SwitchListTile(
                        key: const ValueKey('playback-scrobbling-switch'),
                        contentPadding: const EdgeInsets.symmetric(
                          horizontal: 10,
                        ),
                        dense: true,
                        title: const Text('Скробблинг (Trakt / Shikimori)'),
                        subtitle: const Text(
                          'Отправлять просмотры в Trakt и Shikimori через '
                          'настроенный аккаунт Hub',
                        ),
                        value: _scrobblingEnabled,
                        onChanged: (value) =>
                            setState(() => _scrobblingEnabled = value),
                      ),
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 10),
                        child: _buildScrobbleStatus(context, theme),
                      ),
                    ],
                  ),
                ),
                _toggleTile(
                  key: const ValueKey('playback-smart-downloads-switch'),
                  title: 'Умные загрузки: следующая серия автоматически',
                  subtitle:
                      'После завершения загрузки серии скачивать следующую '
                      '(Mobile и Desktop)',
                  value: _smartDownloadsEnabled,
                  onChanged: (value) =>
                      setState(() => _smartDownloadsEnabled = value),
                ),
                _toggleTile(
                  key: const ValueKey('playback-mini-player-switch'),
                  title: 'Мини-плеер при сворачивании',
                  subtitle:
                      'Продолжать воспроизведение в плавающем окне при '
                      'сворачивании приложения',
                  value: _miniPlayerEnabled,
                  onChanged: (value) =>
                      setState(() => _miniPlayerEnabled = value),
                ),
                const SizedBox(height: 12),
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

class _UpdatesCard extends StatelessWidget {
  const _UpdatesCard({super.key, required this.controller});

  final UpdateController controller;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final service = controller.service;
    final manifest = controller.manifest;
    final assetKey = manifest == null
        ? service.platformKey
        : service.resolveAssetKey(manifest);
    final asset = manifest?.assetFor(assetKey);
    final current = service.currentVersion;

    final children = <Widget>[
      Text(
        'Установлена версия $current · ${AppConfig.platformLabel}',
        style: theme.textTheme.bodyMedium?.copyWith(
          color: scheme.onSurfaceVariant,
        ),
      ),
      const SizedBox(height: 8),
      Text(
        'Обновление проверяется и загружается только по нажатию кнопки. Если GitHub недоступен, используются зеркала.',
        style: theme.textTheme.bodySmall?.copyWith(
          color: scheme.onSurfaceVariant,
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
          color: scheme.onSurfaceVariant,
        ),
      ),
      if (manifest?.signature != null) ...[
        const SizedBox(height: 6),
        Text(
          'Подпись манифеста проверена: Ed25519, ключ ${manifest!.signature!.keyId}'
          '${manifest.channel.isNotEmpty ? ' · канал ${manifest.channel}' : ''}.',
          style: theme.textTheme.bodySmall?.copyWith(color: scheme.primary),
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
              Icon(Icons.verified_outlined, color: scheme.primary),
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
                color: scheme.onSurfaceVariant,
              ),
            )
          else
            Text(
              'В этом обновлении нет сборки для «$assetKey».',
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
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
              Icon(Icons.check_circle_outline, color: scheme.primary),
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
            style: theme.textTheme.bodyMedium?.copyWith(color: scheme.error),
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
            color: scheme.onSurfaceVariant,
          ),
        ),
      ]);
    }

    return _SectionCard(
      title: 'Версия и обновления',
      subtitle: 'Текущая сборка, канал и установка по кнопке',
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
  const _VpnCard({
    super.key,
    required this.controller,
    this.generatorControllerFactory,
  });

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
    final scheme = theme.colorScheme;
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
      subtitle: 'Профиль sing-box и подключение движка',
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
              color: scheme.onSurfaceVariant,
            ),
          ),
          if (capabilities.reason.isNotEmpty &&
              controller.state != VpnState.connected) ...[
            const SizedBox(height: 8),
            Text(
              capabilities.reason,
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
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
                      color: scheme.tertiary,
                    ),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Text(
                        warning,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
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
                      ? scheme.primary
                      : scheme.error,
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
                    ? scheme.error
                    : scheme.onSurface,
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
      insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 24),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(OmniRadii.panel),
      ),
      title: const Text('Конфигурация sing-box (JSON)'),
      content: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 520),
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
  const _LocalizationCard({super.key, required this.controller});

  final LocalizationController controller;

  @override
  Widget build(BuildContext context) {
    final mode = controller.settings.mode;
    final modeLabel = mode == LocalizationMode.off ? 'выкл' : mode.label;
    return _SectionCard(
      title: 'RU-локализация',
      subtitle: 'Субтитры и голос на русском для фильмов без ру-локализации',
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
  const _AboutCard({super.key, required this.version});

  final AppVersion version;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return _SectionCard(
      title: 'Сборка и лицензии',
      subtitle: 'Сведения о приложении и сторонних компонентах',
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
            style: theme.textTheme.bodySmall,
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
      insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 24),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(OmniRadii.panel),
      ),
      title: const Text('Лицензии и сторонние компоненты'),
      content: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 560),
        child: SizedBox(
          width: double.infinity,
          height: 320,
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
