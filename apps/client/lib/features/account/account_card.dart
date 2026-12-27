import 'package:material_ui/material_ui.dart';

import 'account_controller.dart';

/// Settings card for the lightweight PocketBase account and cross-device sync.
class AccountCard extends StatefulWidget {
  const AccountCard({super.key, required this.controller});

  final AccountController controller;

  @override
  State<AccountCard> createState() => _AccountCardState();
}

class _AccountCardState extends State<AccountCard> {
  final TextEditingController _emailController = TextEditingController();
  final TextEditingController _passwordController = TextEditingController();

  @override
  void dispose() {
    _emailController.dispose();
    _passwordController.dispose();
    super.dispose();
  }

  Future<void> _run(
    Future<bool> Function(String email, String password) action,
  ) async {
    final email = _emailController.text.trim();
    final password = _passwordController.text;
    if (email.isEmpty || password.length < 6) {
      widget.controller.setMessage(
        'Укажите email и пароль (не короче 6 символов).',
      );
      return;
    }
    await action(email, password);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final controller = widget.controller;
    final session = controller.session;
    final snapshot = controller.snapshot;

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(
                  Icons.cloud_sync_outlined,
                  color: theme.colorScheme.primary,
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Text(
                    'Аккаунт и синхронизация',
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Text(
              controller.signedIn
                  ? 'Вход выполнен: ${session!.email}'
                  : 'Вход не выполнен',
              style: theme.textTheme.titleSmall?.copyWith(
                fontWeight: FontWeight.w700,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              'Лёгкий аккаунт PocketBase синхронизирует историю просмотров, избранное, список «что посмотреть», '
              'прогресс/таймкоды и настройки между устройствами (LWW). Данные Vault не синхронизируются.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            Text(
              'Избранное: ${snapshot.favoriteIds.length} · Что посмотреть: ${snapshot.watchlistIds.length} · '
              'Прогресс: ${snapshot.progress.length}',
              style: theme.textTheme.bodySmall,
            ),
            const SizedBox(height: 4),
            Text(
              'Сервер: ${controller.baseUrl}',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            if (!controller.signedIn) ...[
              const SizedBox(height: 12),
              TextField(
                key: const Key('account-email-field'),
                controller: _emailController,
                keyboardType: TextInputType.emailAddress,
                decoration: const InputDecoration(
                  labelText: 'Email',
                  border: OutlineInputBorder(),
                ),
              ),
              const SizedBox(height: 8),
              TextField(
                key: const Key('account-password-field'),
                controller: _passwordController,
                obscureText: true,
                decoration: const InputDecoration(
                  labelText: 'Пароль',
                  border: OutlineInputBorder(),
                ),
              ),
            ],
            const SizedBox(height: 12),
            Wrap(
              spacing: 12,
              runSpacing: 8,
              children: [
                if (!controller.signedIn) ...[
                  FilledButton.icon(
                    key: const Key('account-login-button'),
                    onPressed: controller.busy
                        ? null
                        : () => _run(controller.login),
                    icon: const Icon(Icons.login),
                    label: const Text('Войти'),
                  ),
                  OutlinedButton.icon(
                    key: const Key('account-register-button'),
                    onPressed: controller.busy
                        ? null
                        : () => _run(controller.register),
                    icon: const Icon(Icons.person_add_alt),
                    label: const Text('Регистрация'),
                  ),
                ] else ...[
                  FilledButton.icon(
                    key: const Key('account-sync-button'),
                    onPressed: controller.busy ? null : controller.syncNow,
                    icon: const Icon(Icons.sync),
                    label: const Text('Синхронизировать'),
                  ),
                  TextButton.icon(
                    key: const Key('account-logout-button'),
                    onPressed: controller.busy ? null : controller.logout,
                    icon: const Icon(Icons.logout),
                    label: const Text('Выйти'),
                  ),
                ],
              ],
            ),
            if (controller.message != null) ...[
              const SizedBox(height: 12),
              Text(controller.message!, style: theme.textTheme.bodyMedium),
            ],
          ],
        ),
      ),
    );
  }
}
