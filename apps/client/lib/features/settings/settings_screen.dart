import 'package:material_ui/material_ui.dart';

import '../../core/app_config.dart';
import '../../core/app_version.dart';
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

/// Settings hub: explicit-button updates, built-in VPN, account/sync and app info.
class SettingsScreen extends StatelessWidget {
  const SettingsScreen({
    super.key,
    required this.updateController,
    required this.vpnController,
    required this.accountController,
    this.localizationController,
    this.profileController,
    this.kidsMode = false,
    this.vpnGeneratorControllerFactory,
  });

  final UpdateController updateController;
  final VpnController vpnController;
  final AccountController accountController;
  final LocalizationController? localizationController;
  final ProfileController? profileController;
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
            ? 'Канал «Бета»: роллинг-сборки auto-latest из main и стабильные '
                  'релизы (выбирается новейшая подписанная сборка).'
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
            'Доступно обновление ${available.version} (сборка ${available.build})',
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
    return _SectionCard(
      title: 'О приложении',
      icon: Icons.info_outline,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('Версия: $version · ${AppConfig.platformLabel}'),
          const SizedBox(height: 4),
          Text('Сборка варианта: ${AppConfig.variant}'),
          const SizedBox(height: 4),
          SelectableText('Репозиторий: ${AppConfig.repoUrl}'),
          const SizedBox(height: 4),
          SelectableText('Релизы и зеркала: ${AppConfig.releasesUrl}'),
        ],
      ),
    );
  }
}
