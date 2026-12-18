import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'home_mode.dart';

/// Introduces the other home mode and asks before switching to it.
///
/// Tapping the already-selected home tab opens this instead of flipping
/// silently: each mode is a different workspace surface, so the sheet names
/// what the other one is for and only switches after the user confirms.
Future<void> showHomeModeSwitchSheet(
  BuildContext context,
  WidgetRef ref,
) async {
  final current = ref.read(homeModeProvider);
  final target = current == HomeMode.dashboard
      ? HomeMode.agents
      : HomeMode.dashboard;
  final confirmed = await showModalBottomSheet<bool>(
    context: context,
    showDragHandle: true,
    useSafeArea: true,
    builder: (_) => _HomeModeSwitchSheet(target: target),
  );
  if (confirmed == true && context.mounted) {
    ref.read(homeModeProvider.notifier).setMode(target);
  }
}

class _HomeModeSwitchSheet extends StatelessWidget {
  const _HomeModeSwitchSheet({required this.target});

  final HomeMode target;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isAgents = target == HomeMode.agents;
    final icon = isAgents ? Symbols.hub : Symbols.dashboard;
    final title =
        (isAgents ? 'homeModeSheetAgentsTitle' : 'homeModeSheetServersTitle')
            .tr();
    final description =
        (isAgents
                ? 'homeModeSheetAgentsDescription'
                : 'homeModeSheetServersDescription')
            .tr();
    final features = isAgents
        ? const [
            (Symbols.computer, 'homeModeAgentsFeatureQuick'),
            (Symbols.view_agenda, 'homeModeAgentsFeatureTimeline'),
          ]
        : const [
            (Symbols.dns, 'homeModeServersFeatureHealth'),
            (Symbols.account_tree, 'homeModeServersFeatureRuntimes'),
          ];
    final confirmLabel =
        (isAgents ? 'homeModeSwitchToAgents' : 'homeModeSwitchToDashboard')
            .tr();

    return SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.xxl,
          0,
          MaidKitSpace.xxl,
          MaidKitSpace.xxl,
        ),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 440),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Align(
                  alignment: Alignment.centerLeft,
                  child: Container(
                    width: 44,
                    height: 44,
                    decoration: BoxDecoration(
                      color: scheme.surfaceContainerHigh,
                      borderRadius: BorderRadius.circular(MaidKitRadius.md),
                    ),
                    child: Icon(icon, size: 22, color: scheme.primary),
                  ),
                ),
                const SizedBox(height: MaidKitSpace.lg),
                Text(
                  title,
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: MaidKitSpace.sm),
                Text(
                  description,
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                    height: 1.5,
                  ),
                ),
                const SizedBox(height: MaidKitSpace.lg),
                for (final (featureIcon, key) in features) ...[
                  Padding(
                    padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(featureIcon, size: 16, color: scheme.primary),
                        const SizedBox(width: MaidKitSpace.sm),
                        Expanded(
                          child: Text(
                            key.tr(),
                            style: theme.textTheme.bodyMedium,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: MaidKitSpace.md),
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  children: [
                    TextButton(
                      onPressed: () => Navigator.of(context).pop(false),
                      child: Text('commonCancel'.tr()),
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                    FilledButton.icon(
                      onPressed: () => Navigator.of(context).pop(true),
                      icon: const Icon(Symbols.arrow_forward, size: 18),
                      label: Text(confirmLabel),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
