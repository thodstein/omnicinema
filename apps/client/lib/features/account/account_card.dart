import 'package:material_ui/material_ui.dart';

import '../../ui/ambient_background.dart';
import '../../ui/design_tokens.dart';
import 'account_controller.dart';
import 'sync/realtime_sync.dart';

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
  late final TextEditingController _serverController = TextEditingController(
    text: widget.controller.baseUrl,
  );

  @override
  void dispose() {
    _emailController.dispose();
    _passwordController.dispose();
    _serverController.dispose();
    super.dispose();
  }

  Future<void> _saveServerUrl() async {
    final value = _serverController.text.trim();
    if (!value.startsWith('http://') && !value.startsWith('https://')) {
      widget.controller.setMessage(
        'Адрес сервера должен начинаться с http:// или https://',
      );
      return;
    }
    await widget.controller.setBaseUrl(value);
    widget.controller.setMessage(
      'Адрес сервера сохранён: ${widget.controller.baseUrl}',
    );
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

  String _realtimeStatusLabel(AccountController controller) {
    if (!controller.realtimeEnabled) {
      return 'Синхронизация в реальном времени: выкл';
    }
    return switch (controller.realtimeStatus) {
      RealtimeSyncStatus.connecting =>
        'Синхронизация в реальном времени: подключение…',
      RealtimeSyncStatus.connected =>
        'Синхронизация в реальном времени: подключено',
      RealtimeSyncStatus.reconnecting =>
        'Синхронизация в реальном времени: переподключение…',
      RealtimeSyncStatus.disabled => 'Синхронизация в реальном времени: выкл',
    };
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final controller = widget.controller;
    final session = controller.session;
    final snapshot = controller.snapshot;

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
                child: Icon(
                  Icons.cloud_sync_outlined,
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
                      'Аккаунт и синхронизация',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleMedium?.copyWith(
                        fontWeight: FontWeight.w800,
                        letterSpacing: -0.2,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      'PocketBase и перенос истории между устройствами',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: OmniSpacing.sm + 2),
          Row(
            children: [
              Icon(
                controller.signedIn
                    ? Icons.verified_user_outlined
                    : Icons.person_outline,
                size: 20,
                color: controller.signedIn
                    ? scheme.primary
                    : scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  controller.signedIn
                      ? 'Вход выполнен: ${session!.email}'
                      : 'Вход не выполнен',
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          Text(
            'Лёгкий аккаунт PocketBase синхронизирует историю просмотров, избранное, список «что посмотреть», '
            'прогресс/таймкоды и настройки между устройствами (LWW). Данные Vault не синхронизируются.',
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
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
              color: scheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 2),
          Text(
            _realtimeStatusLabel(controller),
            key: const Key('account-realtime-status'),
            style: theme.textTheme.bodySmall?.copyWith(
              color: controller.realtimeStatus == RealtimeSyncStatus.connected
                  ? scheme.primary
                  : scheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 8),
          LayoutBuilder(
            builder: (context, constraints) {
              final field = TextField(
                key: const Key('account-server-field'),
                controller: _serverController,
                decoration: const InputDecoration(
                  labelText: 'Адрес PocketBase',
                  hintText: 'http://192.168.1.10:8095',
                  border: OutlineInputBorder(),
                  isDense: true,
                ),
              );
              final saveButton = OutlinedButton(
                key: const Key('account-server-save-button'),
                onPressed: controller.busy ? null : _saveServerUrl,
                child: const Text('Сохранить адрес'),
              );
              if (constraints.maxWidth < 420) {
                return Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    field,
                    const SizedBox(height: 8),
                    Align(alignment: Alignment.centerLeft, child: saveButton),
                  ],
                );
              }
              return Row(
                children: [
                  Expanded(child: field),
                  const SizedBox(width: 8),
                  saveButton,
                ],
              );
            },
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
    );
  }
}
