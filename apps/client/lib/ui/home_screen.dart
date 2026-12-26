import 'package:material_ui/material_ui.dart';

import '../core/app_config.dart';

/// M0 home scaffold: shows the content categories from the specification and
/// honest status of the client foundation. Catalog shelves, search and the
/// player replace the status block in M4–M5.
class HomeScreen extends StatelessWidget {
  const HomeScreen({super.key, required this.onOpenSettings});

  final VoidCallback onOpenSettings;

  static const _categories = <(String, IconData)>[
    ('Фильмы и сериалы', Icons.local_movies_outlined),
    ('Дорамы', Icons.translate_outlined),
    ('ИИ-сериалы', Icons.auto_awesome_outlined),
    ('Детское', Icons.child_care_outlined),
    ('IPTV', Icons.live_tv_outlined),
  ];

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return ListView(
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 32),
      children: [
        Text(
          'OmniCinema',
          style: theme.textTheme.headlineMedium?.copyWith(
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 8),
        Text(
          'Личный кроссплатформенный кинотеатр: один профиль для телефона, компьютера и телевизора.',
          style: theme.textTheme.bodyLarge?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: 24),
        Wrap(
          spacing: 12,
          runSpacing: 12,
          children: [
            for (final category in _categories)
              Chip(
                avatar: Icon(category.$2, size: 18),
                label: Text(category.$1),
              ),
          ],
        ),
        const SizedBox(height: 24),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Icon(Icons.info_outline, color: theme.colorScheme.primary),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Text(
                        'Каркас приложения готов (M0)',
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                Text(
                  'Каталог, поиск и витрины подключаются к Go Hub на этапах M1–M4, плеер и офлайн-загрузки — на M5. '
                  'В настройках уже доступны обновления по кнопке и основа встроенного VPN.',
                  style: theme.textTheme.bodyMedium,
                ),
                const SizedBox(height: 16),
                FilledButton.tonalIcon(
                  onPressed: onOpenSettings,
                  icon: const Icon(Icons.settings_outlined),
                  label: const Text('Открыть настройки'),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Card(
          child: ListTile(
            leading: const Icon(Icons.hub_outlined),
            title: const Text('Сервер Go Hub'),
            subtitle: Text('Репозиторий проекта: ${AppConfig.repoUrl}'),
          ),
        ),
      ],
    );
  }
}
