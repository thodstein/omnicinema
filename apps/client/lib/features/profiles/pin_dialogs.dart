import 'dart:async';

import 'package:material_ui/material_ui.dart';

import 'profile_controller.dart';

/// Dialog to set or change the profile PIN. Returns true when saved.
Future<bool> showSetPinDialog(
  BuildContext context,
  ProfileController controller,
) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (_) => _SetPinDialog(controller: controller),
  );
  return result ?? false;
}

/// Prompts for the PIN and exits the Kids profile.
Future<bool> showExitKidsDialog(
  BuildContext context,
  ProfileController controller,
) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (_) => _ExitKidsDialog(controller: controller),
  );
  return result ?? false;
}

class _SetPinDialog extends StatefulWidget {
  const _SetPinDialog({required this.controller});

  final ProfileController controller;

  @override
  State<_SetPinDialog> createState() => _SetPinDialogState();
}

class _SetPinDialogState extends State<_SetPinDialog> {
  final _currentController = TextEditingController();
  final _pinController = TextEditingController();
  final _confirmController = TextEditingController();
  String? _validationError;
  bool _busy = false;

  @override
  void dispose() {
    _currentController.dispose();
    _pinController.dispose();
    _confirmController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _validationError = null;
    });
    final error = await widget.controller.setPin(
      pin: _pinController.text.trim(),
      confirm: _confirmController.text.trim(),
      currentPin: _currentController.text.trim(),
    );
    if (!mounted) return;
    if (error != null) {
      setState(() {
        _busy = false;
        _validationError = error;
      });
      return;
    }
    Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    final configured = widget.controller.pinConfigured;
    return AlertDialog(
      title: Text(configured ? 'Изменить PIN' : 'Задать PIN профиля'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              'PIN из 4–6 цифр защищает выход из детского профиля и '
              'доступ к Vault. Хранится только в защищённом хранилище '
              'устройства в виде хеша.',
            ),
            const SizedBox(height: 12),
            if (configured) ...[
              TextField(
                controller: _currentController,
                obscureText: true,
                keyboardType: TextInputType.number,
                maxLength: 6,
                decoration: const InputDecoration(
                  labelText: 'Текущий PIN',
                  border: OutlineInputBorder(),
                ),
              ),
              const SizedBox(height: 8),
            ],
            TextField(
              controller: _pinController,
              obscureText: true,
              keyboardType: TextInputType.number,
              maxLength: 6,
              autofocus: true,
              decoration: const InputDecoration(
                labelText: 'Новый PIN',
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _confirmController,
              obscureText: true,
              keyboardType: TextInputType.number,
              maxLength: 6,
              onSubmitted: (_) => _submit(),
              decoration: const InputDecoration(
                labelText: 'Повторите PIN',
                border: OutlineInputBorder(),
              ),
            ),
            if (_validationError != null) ...[
              const SizedBox(height: 8),
              Text(
                _validationError!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ],
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(),
          child: const Text('Отмена'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: const Text('Сохранить'),
        ),
      ],
    );
  }
}

class _ExitKidsDialog extends StatefulWidget {
  const _ExitKidsDialog({required this.controller});

  final ProfileController controller;

  @override
  State<_ExitKidsDialog> createState() => _ExitKidsDialogState();
}

class _ExitKidsDialogState extends State<_ExitKidsDialog> {
  final _pinController = TextEditingController();
  String? _validationError;
  bool _busy = false;
  bool _biometricAvailable = false;

  @override
  void initState() {
    super.initState();
    unawaited(
      widget.controller.isBiometricsAvailable().then((available) {
        if (mounted && available) {
          setState(() => _biometricAvailable = true);
        }
      }),
    );
  }

  @override
  void dispose() {
    _pinController.dispose();
    super.dispose();
  }

  Future<void> _submitBiometric() async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _validationError = null;
    });
    final error = await widget.controller.exitKidsWithBiometric();
    if (!mounted) return;
    if (error != null) {
      setState(() {
        _busy = false;
        _validationError = error;
      });
      return;
    }
    Navigator.of(context).pop(true);
  }

  Future<void> _submit() async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _validationError = null;
    });
    final error = await widget.controller.exitKidsWithPin(
      _pinController.text.trim(),
    );
    if (!mounted) return;
    if (error != null) {
      setState(() {
        _busy = false;
        _validationError = error;
      });
      return;
    }
    Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Выйти из детского профиля'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Text('Введите PIN, чтобы вернуться в стандартный профиль.'),
          const SizedBox(height: 12),
          TextField(
            controller: _pinController,
            obscureText: true,
            keyboardType: TextInputType.number,
            maxLength: 6,
            autofocus: true,
            onSubmitted: (_) => _submit(),
            decoration: const InputDecoration(
              labelText: 'PIN',
              border: OutlineInputBorder(),
            ),
          ),
          if (_biometricAvailable) ...[
            const SizedBox(height: 12),
            OutlinedButton.icon(
              key: const ValueKey('kids-exit-biometric-button'),
              onPressed: _busy ? null : _submitBiometric,
              icon: const Icon(Icons.fingerprint),
              label: const Text('Выйти по биометрии'),
            ),
          ],
          if (_validationError != null) ...[
            const SizedBox(height: 8),
            Text(
              _validationError!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ],
        ],
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(),
          child: const Text('Отмена'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: const Text('Выйти'),
        ),
      ],
    );
  }
}
