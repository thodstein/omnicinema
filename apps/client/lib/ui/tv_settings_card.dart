import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../features/settings/tv_preferences.dart';
import 'ambient_background.dart';
import 'design_tokens.dart';

/// Settings card for TV/10-foot behaviour: idle screensaver toggle and delay.
///
/// Uses an explicitly injected [controller], the app-wide
/// [TvPreferencesScope] (when hosted inside the shell) or creates its own
/// SharedPreferences-backed controller. Safe to embed in the settings screen.
class TvSettingsCard extends StatefulWidget {
  const TvSettingsCard({super.key, this.controller, this.store});

  final TvPreferencesController? controller;
  final TvPreferencesStore? store;

  @override
  State<TvSettingsCard> createState() => _TvSettingsCardState();
}

class _TvSettingsCardState extends State<TvSettingsCard> {
  TvPreferencesController? _fallback;
  bool _fallbackInitialized = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (widget.controller != null) return;
    if (TvPreferencesScope.maybeOf(context) != null) return;
    if (_fallbackInitialized) return;
    _fallbackInitialized = true;
    _fallback = TvPreferencesController(
      store: widget.store ?? SharedTvPreferencesStore(),
    );
    unawaited(_fallback!.init());
  }

  @override
  void dispose() {
    if (widget.controller == null && _fallback != null) {
      _fallback!.dispose();
    }
    super.dispose();
  }

  static const List<int> _presetMinutes = <int>[1, 2, 3, 5, 10, 15, 30, 60];

  @override
  Widget build(BuildContext context) {
    final controller =
        widget.controller ?? TvPreferencesScope.maybeOf(context) ?? _fallback;
    if (controller == null) return const SizedBox.shrink();
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) {
        final prefs = controller.value;
        final minutes = <int>{
          ..._presetMinutes,
          prefs.screensaverMinutes,
        }.toList()..sort();
        return OmniGlassPanel(
          key: const ValueKey('tv-settings-card'),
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
                    child: Icon(
                      Icons.tv_outlined,
                      size: 20,
                      color: scheme.primary,
                    ),
                  ),
                  const SizedBox(width: OmniSpacing.sm),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Text(
                          'Экран и заставка',
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleMedium?.copyWith(
                            fontWeight: FontWeight.w800,
                            letterSpacing: -0.2,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          'Поведение интерфейса на телевизоре',
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Text(
                'Заставка появляется на телевизоре при простое и '
                'скрывается при любом нажатии.',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: 8),
              Material(
                color: scheme.surfaceContainerHigh.withValues(alpha: 0.30),
                elevation: 0,
                clipBehavior: Clip.antiAlias,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(OmniRadii.control + 4),
                  side: BorderSide(
                    color: scheme.outlineVariant.withValues(alpha: 0.55),
                  ),
                ),
                child: SwitchListTile(
                  key: const ValueKey('tv-screensaver-enabled-switch'),
                  contentPadding: const EdgeInsets.symmetric(horizontal: 10),
                  dense: true,
                  title: const Text('Заставка при простое'),
                  value: prefs.screensaverEnabled,
                  onChanged: (value) =>
                      unawaited(controller.setScreensaverEnabled(value)),
                ),
              ),
              const SizedBox(height: 8),
              LayoutBuilder(
                builder: (context, constraints) {
                  final stacked = constraints.maxWidth < 460;
                  final label = Text(
                    'Показывать через',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      fontWeight: FontWeight.w600,
                    ),
                  );
                  Widget dropdown({required bool expanded}) {
                    return DropdownButton<int>(
                      key: const ValueKey('tv-screensaver-minutes-dropdown'),
                      isExpanded: expanded,
                      value: prefs.screensaverMinutes,
                      underline: const SizedBox.shrink(),
                      onChanged: (value) {
                        if (value != null) {
                          unawaited(controller.setScreensaverMinutes(value));
                        }
                      },
                      items: [
                        for (final value in minutes)
                          DropdownMenuItem<int>(
                            value: value,
                            child: Text(
                              '$value мин',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                      ],
                    );
                  }

                  if (stacked) {
                    return Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [label, dropdown(expanded: true)],
                    );
                  }
                  return Row(
                    children: [
                      Expanded(child: label),
                      const SizedBox(width: 8),
                      dropdown(expanded: false),
                    ],
                  );
                },
              ),
              const SizedBox(height: 8),
              Text(
                'Порядок и видимость рядов главного экрана настраиваются '
                'кнопкой «Настроить ряды» на главной.',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}
