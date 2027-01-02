import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../../ui/design_tokens.dart';
import 'iptv_controller.dart';
import 'iptv_models.dart';

/// Action chosen in the EPG programme details sheet.
enum IptvProgramSheetAction { play, goLive, catchUp }

/// Bottom sheet with programme details and actions («Смотреть», «Прямой
/// эфир», «Смотреть с начала», «Напомнить»).
///
/// Adapted from `donors/plezy/lib/screens/livetv/program_details_sheet.dart`
/// and `donors/fladder/lib/screens/live_tv/live_tv_guide.dart`
/// (docs/11_OPEN_SOURCE_DONORS.md §10).
Future<IptvProgramSheetAction?> showIptvProgramSheet(
  BuildContext context, {
  required IptvController controller,
  required IptvChannel channel,
  required IptvProgram program,
  required DateTime now,
  required Future<void> Function() onToggleReminder,
  String playLabel = 'Смотреть',
}) {
  return showModalBottomSheet<IptvProgramSheetAction>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (_) => _IptvProgramSheetContent(
      controller: controller,
      channel: channel,
      program: program,
      now: now,
      onToggleReminder: onToggleReminder,
      playLabel: playLabel,
    ),
  );
}

class _IptvProgramSheetContent extends StatelessWidget {
  const _IptvProgramSheetContent({
    required this.controller,
    required this.channel,
    required this.program,
    required this.now,
    required this.onToggleReminder,
    this.playLabel = 'Смотреть',
  });

  final IptvController controller;
  final IptvChannel channel;
  final IptvProgram program;
  final DateTime now;
  final Future<void> Function() onToggleReminder;
  final String playLabel;

  static String _hm(DateTime value) =>
      '${value.hour.toString().padLeft(2, '0')}:'
      '${value.minute.toString().padLeft(2, '0')}';

  String _stateLabel() {
    if (program.isCurrent(now)) return 'Сейчас в эфире';
    if (program.isPast(now)) return 'Прошедшая передача';
    return 'Далее';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final description = program.description.trim();
    final catchupUrl = program.isPast(now)
        ? channel.catchupUrlFor(program, now: now)
        : null;
    final current = program.isCurrent(now);
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * 0.85,
        ),
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Wrap(
                spacing: 8,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    channel.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 8,
                      vertical: 3,
                    ),
                    decoration: BoxDecoration(
                      color: current
                          ? scheme.tertiaryContainer
                          : scheme.surfaceContainerHighest,
                      borderRadius: BorderRadius.circular(OmniRadii.pill),
                    ),
                    child: Text(
                      _stateLabel(),
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: current
                            ? scheme.onTertiaryContainer
                            : scheme.onSurfaceVariant,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Text(
                program.title.trim().isEmpty
                    ? 'Передача без названия'
                    : program.title,
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.titleLarge,
              ),
              const SizedBox(height: 4),
              Text(
                '${_hm(program.start)}–${_hm(program.stop)}',
                style: theme.textTheme.labelLarge?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              if (description.isNotEmpty) ...[
                const SizedBox(height: 10),
                Text(
                  description,
                  maxLines: 6,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
              const SizedBox(height: 16),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  FilledButton.icon(
                    key: const ValueKey('program-play-button'),
                    onPressed: () =>
                        Navigator.of(context).pop(IptvProgramSheetAction.play),
                    icon: const Icon(Icons.play_arrow_rounded),
                    label: Text(playLabel),
                  ),
                  OutlinedButton.icon(
                    key: const ValueKey('program-go-live-button'),
                    onPressed: () =>
                        Navigator.of(context)
                            .pop(IptvProgramSheetAction.goLive),
                    icon: const Icon(Icons.live_tv_rounded),
                    label: const Text('Прямой эфир'),
                  ),
                  if (catchupUrl != null)
                    OutlinedButton.icon(
                      key: const ValueKey('program-catchup-button'),
                      onPressed: () =>
                          Navigator.of(context)
                              .pop(IptvProgramSheetAction.catchUp),
                      icon: const Icon(Icons.history_rounded),
                      label: const Text('Смотреть с начала'),
                    ),
                  AnimatedBuilder(
                    animation: controller,
                    builder: (context, _) {
                      final hasReminder = controller.hasReminderForProgram(
                        channel,
                        program,
                      );
                      return OutlinedButton.icon(
                        key: const ValueKey('program-reminder-button'),
                        onPressed: () => unawaited(onToggleReminder()),
                        icon: Icon(
                          hasReminder
                              ? Icons.notifications_active
                              : Icons.notifications_none,
                        ),
                        label: Text(
                          hasReminder ? 'Убрать напоминание' : 'Напомнить',
                        ),
                      );
                    },
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
