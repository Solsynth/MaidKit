import 'package:easy_localization/easy_localization.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_agents.dart';
import 'maidagent_models.dart';
import 'maidagent_protocol.dart';

enum MaidAgentWorkspaceMode { directory, newWorktree }

/// Parameters chosen in [showMaidAgentNewSessionDialog].
class MaidAgentLaunchRequest {
  const MaidAgentLaunchRequest({
    required this.serverId,
    required this.kind,
    required this.cwd,
    this.title,
    this.worktreeBranch,
    this.initialPrompt,
    this.backend = MaidAgentBackend.structured,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.model,
  });

  /// Null means this local device.
  final int? serverId;
  final MaidAgentKind kind;
  final String cwd;
  final String? title;
  final String? worktreeBranch;
  final String? initialPrompt;
  final MaidAgentBackend backend;
  final MaidAgentPermissionMode permissionMode;
  final String? model;
}

/// Paseo-inspired dialog to start a coding-agent session on this device or a
/// remote host, optionally inside a fresh isolated Git worktree and with an
/// opening prompt.
Future<MaidAgentLaunchRequest?> showMaidAgentNewSessionDialog(
  BuildContext context, {
  required List<Server> servers,
  int? initialServerId,
  String? initialCwd,
  List<String> recentCwds = const [],
}) async {
  final hostChoices = <(int, String)>[
    (-1, 'agentHostThisDevice'.tr()),
    for (final server in servers)
      if (server.connectionType != ServerConnectionType.serial.name)
        (server.id, server.name),
  ];
  var hostId = initialServerId ?? -1;
  if (!hostChoices.any((item) => item.$1 == hostId)) {
    hostId = -1;
  }
  var kind = MaidAgentKind.codex;
  var backend = MaidAgentBackend.structured;
  var permissionMode = MaidAgentPermissionMode.standard;
  var workspaceMode = MaidAgentWorkspaceMode.directory;
  final cwd = TextEditingController(text: initialCwd ?? '');
  final branch = TextEditingController();
  final model = TextEditingController();
  final prompt = TextEditingController();
  final title = TextEditingController();
  String? validationError;

  final submitted = await showDialog<bool>(
    context: context,
    builder: (dialogContext) => StatefulBuilder(
      builder: (context, setDialogState) {
        final theme = Theme.of(context);
        final scheme = theme.colorScheme;
        return AlertDialog(
          title: Text('agentHostNew'.tr()),
          content: SizedBox(
            width: 480,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  DropdownButtonFormField<int>(
                    initialValue: hostId,
                    decoration: InputDecoration(
                      labelText: 'agentHostHost'.tr(),
                    ),
                    items: [
                      for (final (id, name) in hostChoices)
                        DropdownMenuItem(value: id, child: Text(name)),
                    ],
                    onChanged: (value) =>
                        setDialogState(() => hostId = value ?? -1),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  Text(
                    'agentHostAgent'.tr(),
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.xs),
                  Wrap(
                    spacing: MaidKitSpace.xs,
                    runSpacing: MaidKitSpace.xs,
                    children: [
                      for (final definition in maidAgentDefinitions)
                        ChoiceChip(
                          selected: kind == definition.kind,
                          showCheckmark: false,
                          avatar: Icon(
                            _providerIcon(definition.kind),
                            size: 16,
                          ),
                          label: Text(
                            definition.supportsImages
                                ? '${definition.name} · img'
                                : definition.name,
                          ),
                          onSelected: (_) => setDialogState(() {
                            kind = definition.kind;
                            if (!maidAgentSupportsStructured(kind)) {
                              backend = MaidAgentBackend.tmux;
                            }
                          }),
                        ),
                    ],
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  Text(
                    'agentHostRuntimeMode'.tr(),
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.xs),
                  SegmentedButton<MaidAgentBackend>(
                    showSelectedIcon: false,
                    style: ButtonStyle(
                      visualDensity: VisualDensity.compact,
                      textStyle: WidgetStatePropertyAll(
                        theme.textTheme.labelMedium,
                      ),
                    ),
                    segments: [
                      ButtonSegment(
                        value: MaidAgentBackend.structured,
                        enabled: maidAgentSupportsStructured(kind),
                        icon: const Icon(Symbols.view_agenda, size: 16),
                        label: Text('agentHostRuntimeStructured'.tr()),
                      ),
                      ButtonSegment(
                        value: MaidAgentBackend.tmux,
                        icon: const Icon(Symbols.terminal, size: 16),
                        label: Text('agentHostRuntimeTmux'.tr()),
                      ),
                    ],
                    selected: {backend},
                    onSelectionChanged: (selection) {
                      if (selection.isEmpty) return;
                      setDialogState(() => backend = selection.first);
                    },
                  ),
                  if (backend == MaidAgentBackend.structured) ...[
                    const SizedBox(height: MaidKitSpace.sm),
                    Row(
                      children: [
                        Expanded(
                          child:
                              DropdownButtonFormField<MaidAgentPermissionMode>(
                                initialValue: permissionMode,
                                decoration: InputDecoration(
                                  labelText: 'agentHostPermissionMode'.tr(),
                                ),
                                items: [
                                  DropdownMenuItem(
                                    value: MaidAgentPermissionMode.standard,
                                    child: Text('agentHostPermStandard'.tr()),
                                  ),
                                  DropdownMenuItem(
                                    value: MaidAgentPermissionMode.acceptEdits,
                                    child: Text(
                                      'agentHostPermAcceptEdits'.tr(),
                                    ),
                                  ),
                                  DropdownMenuItem(
                                    value: MaidAgentPermissionMode.plan,
                                    child: Text('agentHostPermPlan'.tr()),
                                  ),
                                  DropdownMenuItem(
                                    value: MaidAgentPermissionMode.fullAccess,
                                    child: Text('agentHostPermFull'.tr()),
                                  ),
                                ],
                                onChanged: (value) => setDialogState(
                                  () => permissionMode =
                                      value ?? MaidAgentPermissionMode.standard,
                                ),
                              ),
                        ),
                        const SizedBox(width: MaidKitSpace.sm),
                        Expanded(
                          child: TextField(
                            controller: model,
                            decoration: InputDecoration(
                              labelText: 'agentHostModelField'.tr(),
                              hintText: 'default',
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                  const SizedBox(height: MaidKitSpace.md),
                  TextField(
                    controller: cwd,
                    decoration: InputDecoration(
                      labelText: 'agentHostCwd'.tr(),
                      hintText: '/home/user/project',
                    ),
                    onChanged: (_) {
                      if (validationError != null) {
                        setDialogState(() => validationError = null);
                      }
                    },
                  ),
                  if (recentCwds.isNotEmpty) ...[
                    const SizedBox(height: MaidKitSpace.xs),
                    Wrap(
                      spacing: MaidKitSpace.xs,
                      runSpacing: MaidKitSpace.xs,
                      children: [
                        for (final path in recentCwds.take(5))
                          ActionChip(
                            visualDensity: VisualDensity.compact,
                            avatar: const Icon(Symbols.folder, size: 14),
                            label: Text(
                              _shortDir(path),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            tooltip: path,
                            onPressed: () => setDialogState(() {
                              cwd.text = path;
                              validationError = null;
                            }),
                          ),
                      ],
                    ),
                  ],
                  const SizedBox(height: MaidKitSpace.md),
                  Text(
                    'agentHostWorkspaceIsolation'.tr(),
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.xs),
                  SegmentedButton<MaidAgentWorkspaceMode>(
                    showSelectedIcon: false,
                    style: ButtonStyle(
                      visualDensity: VisualDensity.compact,
                      textStyle: WidgetStatePropertyAll(
                        theme.textTheme.labelMedium,
                      ),
                    ),
                    segments: [
                      ButtonSegment(
                        value: MaidAgentWorkspaceMode.directory,
                        icon: const Icon(Symbols.folder, size: 16),
                        label: Text('agentHostModeDirectory'.tr()),
                      ),
                      ButtonSegment(
                        value: MaidAgentWorkspaceMode.newWorktree,
                        icon: const Icon(Symbols.account_tree, size: 16),
                        label: Text('agentHostModeWorktree'.tr()),
                      ),
                    ],
                    selected: {workspaceMode},
                    onSelectionChanged: (selection) {
                      if (selection.isEmpty) return;
                      setDialogState(() {
                        workspaceMode = selection.first;
                        validationError = null;
                      });
                    },
                  ),
                  if (workspaceMode == MaidAgentWorkspaceMode.newWorktree) ...[
                    const SizedBox(height: MaidKitSpace.sm),
                    TextField(
                      controller: branch,
                      decoration: InputDecoration(
                        labelText: 'agentHostWorktreeBranch'.tr(),
                        hintText: 'agent/fix-issue',
                        helperText: 'agentHostWorktreeHint'.tr(),
                        helperMaxLines: 2,
                      ),
                      onChanged: (_) {
                        if (validationError != null) {
                          setDialogState(() => validationError = null);
                        }
                      },
                    ),
                  ],
                  const SizedBox(height: MaidKitSpace.md),
                  TextField(
                    controller: prompt,
                    minLines: 2,
                    maxLines: 4,
                    decoration: InputDecoration(
                      labelText: 'agentHostInitialPrompt'.tr(),
                      hintText: 'agentHostInitialPromptHint'.tr(),
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  TextField(
                    controller: title,
                    decoration: InputDecoration(
                      labelText: 'agentHostTitleField'.tr(),
                    ),
                  ),
                  if (validationError != null) ...[
                    const SizedBox(height: MaidKitSpace.sm),
                    Text(
                      validationError!,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.error,
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(false),
              child: Text('agentHostCancel'.tr()),
            ),
            FilledButton(
              onPressed: () {
                if (cwd.text.trim().isEmpty) {
                  setDialogState(
                    () => validationError = 'agentHostCwdRequired'.tr(),
                  );
                  return;
                }
                if (workspaceMode == MaidAgentWorkspaceMode.newWorktree &&
                    branch.text.trim().isEmpty) {
                  setDialogState(
                    () => validationError = 'agentHostWorktreeBranchRequired'
                        .tr(),
                  );
                  return;
                }
                Navigator.of(dialogContext).pop(true);
              },
              child: Text('agentHostStart'.tr()),
            ),
          ],
        );
      },
    ),
  );

  final request = submitted == true
      ? MaidAgentLaunchRequest(
          serverId: hostId == -1 ? null : hostId,
          kind: kind,
          cwd: cwd.text.trim(),
          title: title.text.trim().isEmpty ? null : title.text.trim(),
          worktreeBranch: workspaceMode == MaidAgentWorkspaceMode.newWorktree
              ? branch.text.trim()
              : null,
          initialPrompt: prompt.text.trim().isEmpty ? null : prompt.text.trim(),
          backend: backend,
          permissionMode: permissionMode,
          model: model.text.trim().isEmpty ? null : model.text.trim(),
        )
      : null;

  cwd.dispose();
  branch.dispose();
  model.dispose();
  prompt.dispose();
  title.dispose();
  return request;
}

IconData _providerIcon(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.codex => Symbols.terminal,
  MaidAgentKind.claude => Symbols.psychology,
  MaidAgentKind.antigravity => Symbols.rocket_launch,
  MaidAgentKind.opencode => Symbols.code,
  MaidAgentKind.pi => Symbols.calculate,
  MaidAgentKind.omp => Symbols.auto_awesome,
  MaidAgentKind.unknown => Symbols.smart_toy,
};

String _shortDir(String path) {
  final trimmed = path.endsWith('/') && path.length > 1
      ? path.substring(0, path.length - 1)
      : path;
  final slash = trimmed.lastIndexOf('/');
  return slash >= 0 ? trimmed.substring(slash + 1) : trimmed;
}
