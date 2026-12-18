import 'package:easy_localization/easy_localization.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import '../token_counter.dart';
import 'maidagent_models.dart';

/// Quiet status strip above the composer: context budget, live todo progress,
/// queued prompts and token rate.
class MaidAgentHudBar extends StatelessWidget {
  const MaidAgentHudBar({super.key, required this.hud});

  final MaidAgentHud hud;

  @override
  Widget build(BuildContext context) {
    if (!hud.hasAnything) return const SizedBox.shrink();
    final scheme = Theme.of(context).colorScheme;
    final chips = <Widget>[];
    final used = hud.contextUsed;
    final window = hud.contextWindow;
    final share = hud.share;
    if (used != null || window != null) {
      final usedText = AgentTokenCounter.format(used ?? 0);
      final windowText = window != null
          ? AgentTokenCounter.format(window)
          : null;
      final shareText = share != null
          ? AgentTokenCounter.formatPercent(share)
          : null;
      final label = windowText == null
          ? 'agentContextShort'.tr(args: [usedText])
          : '${'agentContextShort'.tr(args: [usedText])} / $windowText'
                '${shareText != null ? ' · $shareText' : ''}';
      final tooltip = windowText != null && used != null && shareText != null
          ? 'agentContextTooltipWindow'.tr(
              args: [usedText, windowText, shareText],
            )
          : 'agentContextTooltipUsed'.tr(args: [usedText]);
      chips.add(
        Tooltip(
          message: tooltip,
          child: _HudChip(
            icon: Symbols.data_usage,
            label: label,
            foreground: share != null && share >= 0.85
                ? scheme.error
                : share != null && share >= 0.7
                ? scheme.tertiary
                : null,
          ),
        ),
      );
    }
    if (hud.todos.isNotEmpty) {
      final done = hud.completedTodos;
      final total = hud.todos.length;
      chips.add(
        Tooltip(
          message: hud.activeTodo?.content ?? 'agentHostTimelinePlan'.tr(),
          child: _HudChip(
            icon: Symbols.checklist,
            label: '${'agentHostTimelinePlan'.tr()} $done/$total',
            onTap: () => _showTodos(context),
          ),
        ),
      );
    }
    if ((hud.queuedMessages ?? 0) > 0) {
      chips.add(_HudChip(icon: Symbols.queue, label: '${hud.queuedMessages}'));
    }
    if (hud.tokensPerSecond != null && hud.tokensPerSecond! > 0) {
      chips.add(
        _HudChip(
          icon: Symbols.speed,
          label: '${hud.tokensPerSecond!.toStringAsFixed(0)} tok/s',
        ),
      );
    }
    return Wrap(spacing: MaidKitSpace.xs, runSpacing: 4, children: chips);
  }

  void _showTodos(BuildContext context) {
    showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) {
        final theme = Theme.of(sheetContext);
        final scheme = theme.colorScheme;
        return SafeArea(
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.of(sheetContext).size.height * 0.7,
            ),
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.fromLTRB(
                MaidKitSpace.lg,
                0,
                MaidKitSpace.lg,
                MaidKitSpace.lg,
              ),
              children: [
                Text(
                  'agentHostTimelinePlan'.tr(),
                  style: theme.textTheme.titleMedium?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: MaidKitSpace.sm),
                for (final item in hud.todos)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 4),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(
                          item.isCompleted
                              ? Symbols.check_box
                              : item.isInProgress
                              ? Symbols.indeterminate_check_box
                              : item.isAbandoned
                              ? Symbols.disabled_by_default
                              : Symbols.check_box_outline_blank,
                          size: 18,
                          fill: item.isCompleted || item.isInProgress ? 1 : 0,
                          color: item.isCompleted
                              ? scheme.primary
                              : item.isInProgress
                              ? scheme.tertiary
                              : scheme.onSurfaceVariant,
                        ),
                        const SizedBox(width: MaidKitSpace.sm),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              if (item.phase != null &&
                                  item.phase!.trim().isNotEmpty)
                                Text(
                                  item.phase!,
                                  style: theme.textTheme.labelSmall?.copyWith(
                                    color: scheme.onSurfaceVariant,
                                    letterSpacing: 0.4,
                                  ),
                                ),
                              Text(
                                item.content,
                                style: theme.textTheme.bodyMedium?.copyWith(
                                  decoration: item.isCompleted
                                      ? TextDecoration.lineThrough
                                      : null,
                                  color: item.isCompleted || item.isAbandoned
                                      ? scheme.onSurfaceVariant
                                      : scheme.onSurface,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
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

class _HudChip extends StatelessWidget {
  const _HudChip({
    required this.icon,
    required this.label,
    this.onTap,
    this.foreground,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;
  final Color? foreground;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final color = foreground ?? scheme.onSurfaceVariant;
    final content = Container(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        border: Border.all(
          color: scheme.outlineVariant.withValues(alpha: 0.35),
        ),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 14, color: color),
          const SizedBox(width: 4),
          Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              color: color,
              fontFamily: MaidKitFonts.mono,
            ),
          ),
        ],
      ),
    );
    if (onTap == null) return content;
    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        onTap: onTap,
        child: content,
      ),
    );
  }
}
