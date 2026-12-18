import 'package:easy_localization/easy_localization.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidagent_models.dart';

IconData maidAgentIcon(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.codex => Symbols.terminal,
  MaidAgentKind.claude => Symbols.psychology,
  MaidAgentKind.antigravity => Symbols.rocket_launch,
  MaidAgentKind.opencode => Symbols.code,
  MaidAgentKind.pi => Symbols.calculate,
  MaidAgentKind.omp => Symbols.auto_awesome,
  MaidAgentKind.unknown => Symbols.smart_toy,
};

Color maidAgentStatusColor(MaidAgentStatus status, ColorScheme scheme) =>
    switch (status) {
      MaidAgentStatus.running => scheme.primary,
      MaidAgentStatus.waiting => scheme.tertiary,
      MaidAgentStatus.idle => scheme.tertiary.withValues(alpha: 0.7),
      MaidAgentStatus.exited => scheme.outline,
      MaidAgentStatus.unknown => scheme.outlineVariant,
    };

String maidAgentStatusLabel(MaidAgentStatus status) => switch (status) {
  MaidAgentStatus.running => 'agentHostStatusRunning'.tr(),
  MaidAgentStatus.waiting => 'agentHostStatusWaiting'.tr(),
  MaidAgentStatus.idle => 'agentHostStatusIdle'.tr(),
  MaidAgentStatus.exited => 'agentHostStatusExited'.tr(),
  MaidAgentStatus.unknown => 'agentHostStatusUnknown'.tr(),
};

String maidAgentShortPath(String path) {
  final trimmed = path.endsWith('/') && path.length > 1
      ? path.substring(0, path.length - 1)
      : path;
  final parts = trimmed.split('/').where((p) => p.isNotEmpty).toList();
  if (parts.length <= 2) return trimmed;
  return '…/${parts[parts.length - 2]}/${parts.last}';
}

/// A compact status badge for a conversation header.
class MaidAgentStatusBadge extends StatelessWidget {
  const MaidAgentStatusBadge({super.key, required this.status});

  final MaidAgentStatus status;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final color = maidAgentStatusColor(status, scheme);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(MaidKitRadius.chip),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 6),
          Text(
            maidAgentStatusLabel(status),
            style: theme.textTheme.labelSmall?.copyWith(
              color: color,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
      ),
    );
  }
}
