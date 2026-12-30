import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../features/settings/tv_preferences.dart';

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
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) {
        final prefs = controller.value;
        final minutes = <int>{
          ..._presetMinutes,
          prefs.screensaverMinutes,
        }.toList()..sort();
        return Card(
          key: const ValueKey('tv-settings-card'),
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Icon(Icons.tv_outlined, color: theme.colorScheme.primary),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(
                        'Экран и заставка',
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                Text(
                  'Заставка появляется на телевизоре при простое и '
                  'скрывается при любом нажатии.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 8),
                SwitchListTile(
                  key: const ValueKey('tv-screensaver-enabled-switch'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Заставка при простое'),
                  value: prefs.screensaverEnabled,
                  onChanged: (value) =>
                      unawaited(controller.setScreensaverEnabled(value)),
                ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'Показывать через',
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                    DropdownButton<int>(
                      key: const ValueKey('tv-screensaver-minutes-dropdown'),
                      value: prefs.screensaverMinutes,
                      onChanged: (value) {
                        if (value != null) {
                          unawaited(controller.setScreensaverMinutes(value));
                        }
                      },
                      items: [
                        for (final value in minutes)
                          DropdownMenuItem<int>(
                            value: value,
                            child: Text('$value мин'),
                          ),
                      ],
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Text(
                  'Порядок и видимость рядов главного экрана настраиваются '
                  'кнопкой «Настроить ряды» на главной.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}
