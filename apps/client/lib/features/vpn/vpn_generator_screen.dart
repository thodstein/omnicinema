import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'vpn_controller.dart';
import 'vpn_generator_controller.dart';
import 'vpn_singbox_generator.dart';
import 'vpn_validation.dart';

/// «Генератор профилей VPN»: WARP+AmneziaWG, Cloudflare Worker VLESS,
/// routing rules and PAC preview/copy.
class VpnGeneratorScreen extends StatefulWidget {
  const VpnGeneratorScreen({
    super.key,
    required this.vpnController,
    this.controller,
    this.controllerFactory,
  });

  final VpnController vpnController;
  final VpnGeneratorController? controller;
  final VpnGeneratorController Function()? controllerFactory;

  @override
  State<VpnGeneratorScreen> createState() => _VpnGeneratorScreenState();
}

class _VpnGeneratorScreenState extends State<VpnGeneratorScreen> {
  late final VpnGeneratorController _controller;
  late final bool _ownsController;

  final _workerDomainController = TextEditingController();
  final _workerServerController = TextEditingController();
  final _workerUuidController = TextEditingController();
  final _workerProxyIpController = TextEditingController();
  final _customProxyController = TextEditingController();
  final _customDirectController = TextEditingController();

  bool _fieldsSynced = false;

  @override
  void initState() {
    super.initState();
    _controller =
        widget.controller ??
        widget.controllerFactory?.call() ??
        VpnGeneratorController();
    _ownsController = widget.controller == null;
    _controller.addListener(_onControllerChanged);
    if (!_controller.initialized && !_controller.loading) {
      unawaited(_controller.init());
    }
  }

  void _onControllerChanged() {
    if (!mounted) return;
    if (!_fieldsSynced && _controller.initialized && !_controller.loading) {
      _fieldsSynced = true;
      _syncFieldsFromController();
    }
    setState(() {});
  }

  void _syncFieldsFromController() {
    _workerDomainController.text = _controller.workerDomain;
    _workerServerController.text = _controller.workerServer;
    _workerUuidController.text = _controller.workerUuid;
    _workerProxyIpController.text = _controller.workerProxyIp;
    _customProxyController.text = _controller.customProxyDomains.join(', ');
    _customDirectController.text = _controller.customDirectDomains.join(', ');
  }

  void _clearFields() {
    _workerDomainController.clear();
    _workerServerController.clear();
    _workerUuidController.clear();
    _workerProxyIpController.clear();
    _customProxyController.clear();
    _customDirectController.clear();
    _fieldsSynced = true;
  }

  Future<void> _resetDraft() async {
    await _controller.resetDraft();
    if (!mounted) return;
    _clearFields();
    setState(() {});
  }

  Future<void> _openPacDialog() async {
    await _controller.refreshPac();
    if (!mounted) return;
    await showDialog<void>(
      context: context,
      builder: (_) => _PacDialog(controller: _controller),
    );
  }

  @override
  void dispose() {
    _controller.removeListener(_onControllerChanged);
    if (_ownsController) {
      _controller.dispose();
    }
    _workerDomainController.dispose();
    _workerServerController.dispose();
    _workerUuidController.dispose();
    _workerProxyIpController.dispose();
    _customProxyController.dispose();
    _customDirectController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Генератор профилей VPN')),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 860),
            child: _buildBody(context),
          ),
        ),
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    final theme = Theme.of(context);
    final controller = _controller;
    if (controller.loading ||
        (!controller.initialized && controller.initError == null)) {
      return const Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            CircularProgressIndicator(),
            SizedBox(height: 12),
            Text('Загрузка черновика…'),
          ],
        ),
      );
    }
    if (controller.initError != null) {
      return Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(
                Icons.error_outline,
                size: 48,
                color: theme.colorScheme.error,
              ),
              const SizedBox(height: 12),
              Text(
                controller.initError!,
                textAlign: TextAlign.center,
                key: const ValueKey('vpn-generator-load-error'),
              ),
              const SizedBox(height: 16),
              Wrap(
                alignment: WrapAlignment.center,
                spacing: 8,
                runSpacing: 8,
                children: [
                  FilledButton.icon(
                    key: const ValueKey('vpn-generator-retry-button'),
                    onPressed: () {
                      unawaited(controller.init());
                    },
                    icon: const Icon(Icons.refresh),
                    label: const Text('Повторить'),
                  ),
                  OutlinedButton.icon(
                    key: const ValueKey('vpn-generator-reset-button'),
                    onPressed: () {
                      unawaited(_resetDraft());
                    },
                    icon: const Icon(Icons.delete_sweep_outlined),
                    label: const Text('Сбросить черновик'),
                  ),
                ],
              ),
            ],
          ),
        ),
      );
    }
    return FocusTraversalGroup(
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
        children: [
          _buildWarpSection(theme),
          const SizedBox(height: 12),
          _buildWorkerSection(theme),
          const SizedBox(height: 12),
          _buildRoutingSection(theme),
          const SizedBox(height: 12),
          _buildActionsSection(theme),
        ],
      ),
    );
  }

  Widget _buildWarpSection(ThemeData theme) {
    final controller = _controller;
    final current = controller.warp;
    return _GeneratorSection(
      title: 'WARP + AmneziaWG',
      icon: Icons.vpn_lock_outlined,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (current != null) ...[
            Text(
              'IPv4: ${current.ipv4Address}',
              key: const ValueKey('vpn-warp-ipv4'),
              style: theme.textTheme.bodyMedium,
            ),
            const SizedBox(height: 4),
            Text(
              'Endpoint: ${current.server}:${current.serverPort}',
              key: const ValueKey('vpn-warp-endpoint'),
              style: theme.textTheme.bodyMedium,
            ),
            const SizedBox(height: 4),
            Text(
              'Пресет AmneziaWG: jc=${controller.preset.jc}, '
              'jmin=${controller.preset.jmin}, jmax=${controller.preset.jmax}, '
              'h1..h4=1,2,3,4',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ] else
            Text(
              'WARP ещё не зарегистрирован. Анонимная регистрация создаст '
              'ключи X25519 и адреса WARP через Cloudflare API.',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          if (controller.warpError != null) ...[
            const SizedBox(height: 8),
            Text(
              controller.warpError!,
              key: const ValueKey('vpn-warp-error'),
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
          ],
          if (controller.warpMessage != null) ...[
            const SizedBox(height: 8),
            Text(
              controller.warpMessage!,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.primary,
              ),
            ),
          ],
          if (controller.probeResult != null) ...[
            const SizedBox(height: 8),
            Text(
              controller.probeResult!.message,
              key: const ValueKey('vpn-warp-probe-result'),
              style: theme.textTheme.bodySmall?.copyWith(
                color: controller.probeResult!.ok
                    ? theme.colorScheme.primary
                    : theme.colorScheme.error,
              ),
            ),
          ],
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              FilledButton.icon(
                key: const ValueKey('vpn-warp-register-button'),
                onPressed: controller.warpBusy
                    ? null
                    : () {
                        unawaited(controller.registerWarp());
                      },
                icon: controller.warpBusy
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.cloud_download_outlined),
                label: Text(
                  controller.warpBusy
                      ? 'Регистрация…'
                      : (controller.warpError != null && current == null
                            ? 'Повторить'
                            : 'Зарегистрировать WARP'),
                ),
              ),
              OutlinedButton.icon(
                key: const ValueKey('vpn-warp-preset-button'),
                onPressed: controller.warpBusy
                    ? null
                    : () {
                        unawaited(controller.regeneratePreset());
                      },
                icon: const Icon(Icons.shuffle),
                label: const Text('Обновить пресет'),
              ),
              OutlinedButton.icon(
                key: const ValueKey('vpn-warp-probe-button'),
                onPressed: controller.probeBusy
                    ? null
                    : () {
                        unawaited(controller.probeWarpEndpoint());
                      },
                icon: controller.probeBusy
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.network_ping),
                label: Text(
                  controller.probeBusy ? 'Проверка…' : 'Проверить endpoint',
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildWorkerSection(ThemeData theme) {
    final controller = _controller;
    return _GeneratorSection(
      title: 'Cloudflare Worker (VLESS)',
      icon: Icons.cloud_outlined,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Необязательный резервный канал: VLESS over WebSocket поверх TLS. '
            'Достаточно указать домен и UUID; сервер по умолчанию совпадает '
            'с доменом.',
            style: theme.textTheme.bodySmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            key: const ValueKey('vpn-worker-domain-field'),
            controller: _workerDomainController,
            autocorrect: false,
            enableSuggestions: false,
            keyboardType: TextInputType.url,
            textInputAction: TextInputAction.next,
            decoration: const InputDecoration(
              labelText: 'Домен Worker',
              hintText: 'example.workers.dev',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(controller.updateWorker(domain: value));
            },
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('vpn-worker-server-field'),
            controller: _workerServerController,
            autocorrect: false,
            enableSuggestions: false,
            keyboardType: TextInputType.url,
            textInputAction: TextInputAction.next,
            decoration: const InputDecoration(
              labelText: 'IP или хост сервера (необязательно)',
              hintText: 'по умолчанию равен домену',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(controller.updateWorker(server: value));
            },
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('vpn-worker-uuid-field'),
            controller: _workerUuidController,
            autocorrect: false,
            enableSuggestions: false,
            textInputAction: TextInputAction.next,
            decoration: const InputDecoration(
              labelText: 'UUID VLESS',
              hintText: 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(controller.updateWorker(uuid: value));
            },
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('vpn-worker-proxyip-field'),
            controller: _workerProxyIpController,
            autocorrect: false,
            enableSuggestions: false,
            textInputAction: TextInputAction.done,
            decoration: const InputDecoration(
              labelText: 'ProxyIP (необязательно)',
              hintText: '203.0.113.10 или ip1, ip2',
              helperText: 'До 5 адресов host[:port] через запятую',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(controller.updateWorker(proxyIp: value));
            },
          ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              OutlinedButton.icon(
                key: const ValueKey('vpn-worker-check-button'),
                onPressed: controller.workerCheckBusy
                    ? null
                    : () {
                        unawaited(controller.checkWorker());
                      },
                icon: controller.workerCheckBusy
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.fact_check_outlined),
                label: Text(
                  controller.workerCheckBusy ? 'Проверка…' : 'Проверить Worker',
                ),
              ),
            ],
          ),
          if (controller.workerCheckMessage != null) ...[
            const SizedBox(height: 8),
            Text(
              controller.workerCheckMessage!,
              key: const ValueKey('vpn-worker-check-result'),
              style: theme.textTheme.bodySmall?.copyWith(
                color: controller.workerCheckOk == true
                    ? theme.colorScheme.primary
                    : theme.colorScheme.error,
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildRoutingSection(ThemeData theme) {
    final controller = _controller;
    return _GeneratorSection(
      title: 'Маршрутизация',
      icon: Icons.alt_route,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('Режим', style: theme.textTheme.titleSmall),
          const SizedBox(height: 8),
          SegmentedButton<VpnRouteMode>(
            segments: const <ButtonSegment<VpnRouteMode>>[
              ButtonSegment<VpnRouteMode>(
                value: VpnRouteMode.smart,
                label: Text('Умный', key: ValueKey('vpn-route-smart')),
              ),
              ButtonSegment<VpnRouteMode>(
                value: VpnRouteMode.full,
                label: Text('Полный туннель', key: ValueKey('vpn-route-full')),
              ),
            ],
            selected: <VpnRouteMode>{controller.routingMode},
            showSelectedIcon: false,
            onSelectionChanged: (selection) {
              if (selection.isEmpty) return;
              unawaited(controller.updateRouting(routingMode: selection.first));
            },
          ),
          const SizedBox(height: 8),
          SwitchListTile(
            key: const ValueKey('vpn-awg-switch'),
            contentPadding: EdgeInsets.zero,
            title: const Text('AmneziaWG (обфускация WARP)'),
            subtitle: Text(
              'Пресет jc=${controller.preset.jc}, '
              'jmin=${controller.preset.jmin}, jmax=${controller.preset.jmax}',
            ),
            value: controller.awgEnabled,
            onChanged: (value) {
              unawaited(controller.updateRouting(awgEnabled: value));
            },
          ),
          const SizedBox(height: 8),
          TextField(
            key: const ValueKey('vpn-custom-proxy-field'),
            controller: _customProxyController,
            autocorrect: false,
            enableSuggestions: false,
            decoration: const InputDecoration(
              labelText: 'Свои домены через VPN',
              hintText: 'example.com, cdn.example.org',
              helperText: 'Через запятую или пробел; только домены',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(
                controller.updateRouting(
                  customProxyDomains: parseDomainTokens(value),
                ),
              );
            },
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('vpn-custom-direct-field'),
            controller: _customDirectController,
            autocorrect: false,
            enableSuggestions: false,
            decoration: const InputDecoration(
              labelText: 'Свои домены напрямую',
              hintText: 'gosuslugi.ru, bank.example',
              helperText: 'Через запятую или пробел; только домены',
              border: OutlineInputBorder(),
              isDense: true,
            ),
            onChanged: (value) {
              unawaited(
                controller.updateRouting(
                  customDirectDomains: parseDomainTokens(value),
                ),
              );
            },
          ),
        ],
      ),
    );
  }

  Widget _buildActionsSection(ThemeData theme) {
    final controller = _controller;
    final vpnSupported = widget.vpnController.capabilities.supported;
    return _GeneratorSection(
      title: 'Профиль и PAC',
      icon: Icons.tune,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (!vpnSupported) ...[
            Text(
              'Встроенный VPN-движок на этой платформе недоступен. Профиль '
              'можно сохранить, а PAC-скрипт — сформировать и скопировать.',
              key: const ValueKey('vpn-generator-platform-note'),
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 10),
          ],
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              FilledButton.icon(
                key: const ValueKey('vpn-generate-apply-button'),
                onPressed: controller.applyBusy || controller.loading
                    ? null
                    : () {
                        unawaited(
                          controller.generateAndApply(widget.vpnController),
                        );
                      },
                icon: controller.applyBusy
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.playlist_add_check),
                label: Text(
                  controller.applyBusy
                      ? 'Сохранение…'
                      : 'Сформировать и применить',
                ),
              ),
              OutlinedButton.icon(
                key: const ValueKey('vpn-pac-generate-button'),
                onPressed: controller.applyBusy ? null : _openPacDialog,
                icon: const Icon(Icons.description_outlined),
                label: const Text('Сформировать PAC'),
              ),
            ],
          ),
          if (controller.applyError != null) ...[
            const SizedBox(height: 10),
            Text(
              controller.applyError!,
              key: const ValueKey('vpn-generator-apply-error'),
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
          ],
          if (controller.applyMessage != null) ...[
            const SizedBox(height: 10),
            Text(
              controller.applyMessage!,
              key: const ValueKey('vpn-generator-apply-message'),
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.primary,
              ),
            ),
          ],
          if (controller.storageError != null) ...[
            const SizedBox(height: 8),
            Text(
              controller.storageError!,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.error,
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _GeneratorSection extends StatelessWidget {
  const _GeneratorSection({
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
      margin: EdgeInsets.zero,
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

class _PacDialog extends StatefulWidget {
  const _PacDialog({required this.controller});

  final VpnGeneratorController controller;

  @override
  State<_PacDialog> createState() => _PacDialogState();
}

class _PacDialogState extends State<_PacDialog> {
  final _hostController = TextEditingController();
  final _portController = TextEditingController();
  String? _portError;

  @override
  void initState() {
    super.initState();
    _hostController.text = widget.controller.pacProxyHost;
    _portController.text = widget.controller.pacProxyPort.toString();
    widget.controller.addListener(_onControllerChanged);
  }

  void _onControllerChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    widget.controller.removeListener(_onControllerChanged);
    _hostController.dispose();
    _portController.dispose();
    super.dispose();
  }

  void _onHostChanged(String value) {
    unawaited(widget.controller.updatePac(proxyHost: value));
    unawaited(widget.controller.refreshPac());
  }

  void _onPortChanged(String value) {
    final port = int.tryParse(value.trim());
    if (port == null || port < 1 || port > 65535) {
      setState(() {
        _portError = 'Порт должен быть числом от 1 до 65535';
      });
      return;
    }
    setState(() {
      _portError = null;
    });
    unawaited(widget.controller.updatePac(proxyPort: port));
    unawaited(widget.controller.refreshPac());
  }

  Future<void> _copy() async {
    final text = widget.controller.pacPreview;
    if (text == null) return;
    await Clipboard.setData(ClipboardData(text: text));
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(
      const SnackBar(content: Text('PAC-скрипт скопирован в буфер обмена')),
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final controller = widget.controller;
    final preview = controller.pacPreview;
    return AlertDialog(
      title: const Text('PAC-скрипт'),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              TextField(
                key: const ValueKey('vpn-pac-host-field'),
                controller: _hostController,
                decoration: const InputDecoration(
                  labelText: 'Адрес прокси (IPv4)',
                  border: OutlineInputBorder(),
                  isDense: true,
                ),
                onChanged: _onHostChanged,
              ),
              const SizedBox(height: 10),
              TextField(
                key: const ValueKey('vpn-pac-port-field'),
                controller: _portController,
                keyboardType: TextInputType.number,
                decoration: InputDecoration(
                  labelText: 'Порт',
                  border: const OutlineInputBorder(),
                  isDense: true,
                  errorText: _portError,
                ),
                onChanged: _onPortChanged,
              ),
              SwitchListTile(
                key: const ValueKey('vpn-pac-full-tunnel-switch'),
                contentPadding: EdgeInsets.zero,
                title: const Text('Полный туннель'),
                value: controller.pacFullTunnel,
                onChanged: (value) {
                  unawaited(controller.updatePac(fullTunnelMode: value));
                  unawaited(controller.refreshPac());
                },
              ),
              SwitchListTile(
                key: const ValueKey('vpn-pac-ai-guard-switch'),
                contentPadding: EdgeInsets.zero,
                title: const Text('AI Geo-Leak Guard (fail-closed)'),
                value: controller.pacAiGeoLeakGuard,
                onChanged: (value) {
                  unawaited(controller.updatePac(aiGeoLeakGuard: value));
                  unawaited(controller.refreshPac());
                },
              ),
              SwitchListTile(
                key: const ValueKey('vpn-pac-youtube-switch'),
                contentPadding: EdgeInsets.zero,
                title: const Text('YouTube через прокси'),
                value: controller.pacYoutubeProxyEnabled,
                onChanged: (value) {
                  unawaited(controller.updatePac(youtubeProxyEnabled: value));
                  unawaited(controller.refreshPac());
                },
              ),
              const SizedBox(height: 8),
              Text('Предпросмотр', style: theme.textTheme.titleSmall),
              const SizedBox(height: 6),
              if (controller.pacError != null)
                Text(
                  controller.pacError!,
                  key: const ValueKey('vpn-pac-error'),
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: theme.colorScheme.error,
                  ),
                )
              else if (preview == null)
                const Text('Формирование PAC…')
              else
                Container(
                  width: double.infinity,
                  constraints: const BoxConstraints(maxHeight: 220),
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: theme.colorScheme.surfaceContainerHighest,
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: SingleChildScrollView(
                    child: Text(
                      preview,
                      key: const ValueKey('vpn-pac-preview'),
                      style: const TextStyle(
                        fontFamily: 'monospace',
                        fontSize: 11,
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Закрыть'),
        ),
        FilledButton.icon(
          key: const ValueKey('vpn-pac-copy-button'),
          onPressed: preview == null ? null : _copy,
          icon: const Icon(Icons.copy),
          label: const Text('Копировать'),
        ),
      ],
    );
  }
}
