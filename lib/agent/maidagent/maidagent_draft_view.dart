import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidagent_agents.dart';
import 'maidagent_models.dart';
import 'maidagent_protocol.dart';
import 'maidagent_workspaces.dart';

/// Quiet, composer-first setup surface for an unrecorded draft conversation.
///
/// The prompt composer is the focal point; workspace, agent, live-probed
/// models, reasoning effort, and permission/runtime controls sit in compact,
/// uniform inline selectors with zero chip clutter.
class MaidAgentDraftView extends StatefulWidget {
  const MaidAgentDraftView({
    super.key,
    required this.draft,
    required this.hostWorkspaces,
    required this.narrow,
    required this.launching,
    required this.capabilities,
    required this.probingCapabilities,
    required this.onRefreshCapabilities,
    required this.onBack,
    required this.onDiscard,
    required this.onChanged,
    required this.onAddWorkspace,
    required this.onSubmit,
  });

  final MaidAgentDraft draft;
  final List<MaidAgentWorkspace> hostWorkspaces;
  final bool narrow;
  final bool launching;
  final MaidAgentCapabilities? capabilities;
  final bool probingCapabilities;
  final VoidCallback onRefreshCapabilities;
  final VoidCallback onBack;
  final VoidCallback onDiscard;
  final ValueChanged<MaidAgentDraft> onChanged;
  final VoidCallback onAddWorkspace;
  final ValueChanged<String> onSubmit;

  @override
  State<MaidAgentDraftView> createState() => _MaidAgentDraftViewState();
}

class _MaidAgentDraftViewState extends State<MaidAgentDraftView> {
  final _input = TextEditingController();
  final _inputFocus = FocusNode(debugLabel: 'MaidAgent draft input');
  final _branch = TextEditingController();
  var _useWorktree = false;
  var _composerFocused = false;

  @override
  void initState() {
    super.initState();
    _syncControllersFromDraft();
    _inputFocus.addListener(_onFocusChanged);
  }

  @override
  void didUpdateWidget(covariant MaidAgentDraftView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.draft.id != widget.draft.id) {
      _input.clear();
      _syncControllersFromDraft();
    }
  }

  void _onFocusChanged() {
    if (!mounted) return;
    setState(() => _composerFocused = _inputFocus.hasFocus);
  }

  void _syncControllersFromDraft() {
    _branch.text = widget.draft.worktreeBranch ?? '';
    _useWorktree = _branch.text.isNotEmpty;
  }

  @override
  void dispose() {
    _inputFocus.removeListener(_onFocusChanged);
    _input.dispose();
    _inputFocus.dispose();
    _branch.dispose();
    super.dispose();
  }

  bool get _canSend =>
      !widget.launching &&
      widget.draft.isReadyToSend &&
      _input.text.trim().isNotEmpty &&
      (!_useWorktree || _branch.text.trim().isNotEmpty);

  void _submit() {
    if (!_canSend) return;
    widget.onSubmit(_input.text.trim());
  }

  KeyEventResult _handleKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (_input.value.composing.isValid) return KeyEventResult.ignored;
    final shift = HardwareKeyboard.instance.isShiftPressed;
    if (event.logicalKey == LogicalKeyboardKey.enter && !shift) {
      _submit();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _openModelPicker() async {
    final kind = widget.draft.kind;
    if (kind == null) return;
    final picked = await showMaidAgentModelPickerDialog(
      context,
      kind: kind,
      currentModel: widget.draft.model,
      capabilities: widget.capabilities,
      probing: widget.probingCapabilities,
      onRefresh: widget.onRefreshCapabilities,
    );
    if (picked == null || !mounted) return;
    final caps = widget.capabilities;
    final efforts = caps?.effortsForModel(picked) ?? const <String>[];
    final currentEffort = widget.draft.reasoningEffort;
    final nextEffort =
        (currentEffort != null && efforts.contains(currentEffort))
        ? currentEffort
        : caps?.defaultEffortForModel(picked);
    widget.onChanged(
      widget.draft.copyWith(
        model: picked,
        reasoningEffort: nextEffort,
        clearReasoningEffort: nextEffort == null,
      ),
    );
  }

  String _workspaceLabel(MaidAgentDraft draft) {
    if (draft.isScratchpad) return 'agentHostScratchpadTmp'.tr();
    for (final ws in widget.hostWorkspaces) {
      if (ws.id == draft.workspaceId) return ws.name;
    }
    final parts = draft.cwd.split('/').where((p) => p.isNotEmpty).toList();
    return parts.isEmpty ? draft.cwd : parts.last;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final draft = widget.draft;
    final selectedKind = draft.kind;
    final caps = widget.capabilities;
    final efforts = selectedKind == null
        ? const <String>[]
        : (caps?.effortsForModel(draft.model) ?? const <String>[]);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        // Top chrome bar: workspace selector + worktree toggle + discard
        Padding(
          padding: const EdgeInsets.symmetric(
            horizontal: MaidKitSpace.md,
            vertical: MaidKitSpace.sm,
          ),
          child: Row(
            children: [
              if (widget.narrow) ...[
                IconButton(
                  tooltip: 'agentHostBack'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: widget.onBack,
                  icon: const Icon(Symbols.arrow_back, size: 18),
                ),
                const SizedBox(width: MaidKitSpace.xs),
              ],
              _buildWorkspaceMenu(context, draft),
              if (!draft.isScratchpad) ...[
                const SizedBox(width: MaidKitSpace.xs),
                _ToolbarPillButton(
                  icon: Symbols.account_tree,
                  label: 'agentHostModeWorktree'.tr(),
                  active: _useWorktree,
                  onTap: () {
                    final next = !_useWorktree;
                    setState(() => _useWorktree = next);
                    if (!next) {
                      _branch.clear();
                      widget.onChanged(
                        draft.copyWith(clearWorktreeBranch: true),
                      );
                    }
                  },
                ),
              ],
              const Spacer(),
              Text(
                draft.hostName,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(width: MaidKitSpace.xs),
              IconButton(
                tooltip: 'agentHostDiscardDraft'.tr(),
                visualDensity: VisualDensity.compact,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints.tightFor(
                  width: 28,
                  height: 28,
                ),
                onPressed: widget.launching ? null : widget.onDiscard,
                icon: Icon(
                  Symbols.close,
                  size: 16,
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ],
          ),
        ),

        // Main centered composer-first canvas
        Expanded(
          child: LayoutBuilder(
            builder: (context, constraints) => SingleChildScrollView(
              padding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.lg,
                vertical: MaidKitSpace.lg,
              ),
              child: ConstrainedBox(
                constraints: BoxConstraints(
                  minHeight: (constraints.maxHeight - MaidKitSpace.lg * 2)
                      .clamp(0.0, double.infinity),
                ),
                child: Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 700),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        // Quiet title & cwd
                        Row(
                          children: [
                            Container(
                              width: 32,
                              height: 32,
                              decoration: BoxDecoration(
                                color: scheme.surfaceContainerHigh,
                                borderRadius: BorderRadius.circular(
                                  MaidKitRadius.sm,
                                ),
                              ),
                              child: Icon(
                                selectedKind == null
                                    ? Symbols.terminal
                                    : _providerIcon(selectedKind),
                                size: 17,
                                color: selectedKind == null
                                    ? scheme.onSurfaceVariant
                                    : scheme.primary,
                              ),
                            ),
                            const SizedBox(width: MaidKitSpace.sm),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    selectedKind == null
                                        ? 'agentHostNewConversation'.tr()
                                        : maidAgentDisplayName(selectedKind),
                                    style: theme.textTheme.titleMedium
                                        ?.copyWith(fontWeight: FontWeight.w600),
                                  ),
                                  Text(
                                    draft.cwd,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.bodySmall?.copyWith(
                                      fontFamily: MaidKitFonts.mono,
                                      color: scheme.onSurfaceVariant,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            if (selectedKind != null)
                              IconButton(
                                tooltip: 'agentHostRefreshModels'.tr(),
                                visualDensity: VisualDensity.compact,
                                onPressed: widget.probingCapabilities
                                    ? null
                                    : widget.onRefreshCapabilities,
                                icon: widget.probingCapabilities
                                    ? const SizedBox(
                                        width: 14,
                                        height: 14,
                                        child: CircularProgressIndicator(
                                          strokeWidth: 1.8,
                                        ),
                                      )
                                    : Icon(
                                        Symbols.refresh,
                                        size: 16,
                                        color: scheme.onSurfaceVariant,
                                      ),
                              ),
                          ],
                        ),

                        if (_useWorktree && !draft.isScratchpad) ...[
                          const SizedBox(height: MaidKitSpace.md),
                          TextField(
                            controller: _branch,
                            decoration: InputDecoration(
                              isDense: true,
                              prefixIcon: const Icon(
                                Symbols.account_tree,
                                size: 16,
                              ),
                              hintText: 'agent/branch-name',
                              filled: true,
                              fillColor: scheme.surfaceContainerHigh,
                              contentPadding: const EdgeInsets.symmetric(
                                horizontal: MaidKitSpace.sm,
                                vertical: MaidKitSpace.sm,
                              ),
                              border: OutlineInputBorder(
                                borderRadius: BorderRadius.circular(
                                  MaidKitRadius.sm,
                                ),
                                borderSide: BorderSide.none,
                              ),
                              enabledBorder: OutlineInputBorder(
                                borderRadius: BorderRadius.circular(
                                  MaidKitRadius.sm,
                                ),
                                borderSide: BorderSide.none,
                              ),
                            ),
                            onChanged: (value) {
                              final trimmed = value.trim();
                              widget.onChanged(
                                draft.copyWith(
                                  worktreeBranch: trimmed.isEmpty
                                      ? null
                                      : trimmed,
                                  clearWorktreeBranch: trimmed.isEmpty,
                                ),
                              );
                            },
                          ),
                        ],

                        const SizedBox(height: MaidKitSpace.md),

                        // Unified tonal composer card (borderless unless focused)
                        AnimatedContainer(
                          duration: const Duration(milliseconds: 120),
                          decoration: BoxDecoration(
                            color: scheme.surfaceContainerHigh,
                            borderRadius: BorderRadius.circular(
                              MaidKitRadius.sm,
                            ),
                            border: _composerFocused
                                ? Border.all(
                                    color: scheme.primary.withValues(
                                      alpha: 0.6,
                                    ),
                                  )
                                : null,
                          ),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: [
                              Focus(
                                onKeyEvent: _handleKey,
                                child: TextField(
                                  controller: _input,
                                  focusNode: _inputFocus,
                                  enabled: !widget.launching,
                                  minLines: 3,
                                  maxLines: 8,
                                  keyboardType: TextInputType.multiline,
                                  textInputAction: TextInputAction.newline,
                                  style: theme.textTheme.bodyMedium,
                                  decoration: InputDecoration(
                                    hintText: draft.isReadyToSend
                                        ? 'agentHostInputHint'.tr()
                                        : 'agentHostSelectBothHint'.tr(),
                                    hintStyle: theme.textTheme.bodyMedium
                                        ?.copyWith(
                                          color: scheme.onSurfaceVariant
                                              .withValues(alpha: 0.75),
                                        ),
                                    contentPadding: const EdgeInsets.fromLTRB(
                                      MaidKitSpace.md,
                                      MaidKitSpace.md,
                                      MaidKitSpace.md,
                                      MaidKitSpace.sm,
                                    ),
                                    border: InputBorder.none,
                                    enabledBorder: InputBorder.none,
                                    focusedBorder: InputBorder.none,
                                    filled: false,
                                  ),
                                  onChanged: (_) => setState(() {}),
                                ),
                              ),
                              Padding(
                                padding: const EdgeInsets.fromLTRB(
                                  MaidKitSpace.sm,
                                  MaidKitSpace.xs,
                                  MaidKitSpace.sm,
                                  MaidKitSpace.xs,
                                ),
                                child: Row(
                                  crossAxisAlignment: CrossAxisAlignment.center,
                                  children: [
                                    Expanded(
                                      child: Wrap(
                                        spacing: MaidKitSpace.xs,
                                        runSpacing: MaidKitSpace.xs,
                                        crossAxisAlignment:
                                            WrapCrossAlignment.center,
                                        children: [
                                          _buildAgentMenu(context, draft),
                                          if (selectedKind != null)
                                            _buildModelButton(
                                              context,
                                              draft,
                                              caps,
                                            ),
                                          if (selectedKind != null &&
                                              efforts.isNotEmpty)
                                            _buildEffortMenu(
                                              context,
                                              draft,
                                              efforts,
                                            ),
                                          if (selectedKind != null)
                                            _buildRuntimePermissionMenu(
                                              context,
                                              draft,
                                              selectedKind,
                                            ),
                                        ],
                                      ),
                                    ),
                                    const SizedBox(width: MaidKitSpace.xs),
                                    IconButton.filled(
                                      tooltip: 'agentHostSend'.tr(),
                                      visualDensity: VisualDensity.compact,
                                      onPressed: _canSend ? _submit : null,
                                      icon: widget.launching
                                          ? const SizedBox(
                                              width: 15,
                                              height: 15,
                                              child: CircularProgressIndicator(
                                                strokeWidth: 2,
                                              ),
                                            )
                                          : const Icon(
                                              Symbols.arrow_upward,
                                              size: 17,
                                            ),
                                    ),
                                  ],
                                ),
                              ),
                            ],
                          ),
                        ),

                        // Live probe feedback (only when waking or unavailable)
                        if (selectedKind != null &&
                            (widget.probingCapabilities ||
                                (caps != null &&
                                    (!caps.available ||
                                        caps.error != null)))) ...[
                          const SizedBox(height: MaidKitSpace.sm),
                          Row(
                            children: [
                              if (widget.probingCapabilities) ...[
                                const SizedBox(
                                  width: 12,
                                  height: 12,
                                  child: CircularProgressIndicator(
                                    strokeWidth: 1.6,
                                  ),
                                ),
                                const SizedBox(width: MaidKitSpace.xs),
                                Text(
                                  'agentHostWakingAgent'.tr(
                                    args: [maidAgentDisplayName(selectedKind)],
                                  ),
                                  style: theme.textTheme.bodySmall?.copyWith(
                                    color: scheme.onSurfaceVariant,
                                  ),
                                ),
                              ] else if (caps?.error != null) ...[
                                Icon(
                                  Symbols.warning_amber,
                                  size: 14,
                                  color: scheme.error,
                                ),
                                const SizedBox(width: MaidKitSpace.xs),
                                Expanded(
                                  child: Text(
                                    caps!.error!,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.bodySmall?.copyWith(
                                      color: scheme.error,
                                    ),
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ],
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildWorkspaceMenu(BuildContext context, MaidAgentDraft draft) {
    final scheme = Theme.of(context).colorScheme;
    return PopupMenuButton<String>(
      tooltip: 'agentHostWorkspaceFolder'.tr(),
      position: PopupMenuPosition.under,
      onSelected: (value) {
        if (value == '_add') {
          widget.onAddWorkspace();
          return;
        }
        if (value == '_scratchpad') {
          setState(() => _useWorktree = false);
          _branch.clear();
          widget.onChanged(
            draft.copyWith(
              clearWorkspaceId: true,
              cwd: draft.isScratchpad ? draft.cwd : generateScratchpadPath(),
              isScratchpad: true,
              clearWorktreeBranch: true,
            ),
          );
          return;
        }
        for (final ws in widget.hostWorkspaces) {
          if (ws.id == value) {
            widget.onChanged(
              draft.copyWith(
                workspaceId: ws.id,
                cwd: ws.path,
                isScratchpad: false,
              ),
            );
            return;
          }
        }
      },
      itemBuilder: (context) => [
        PopupMenuItem<String>(
          value: '_scratchpad',
          child: Row(
            children: [
              Icon(
                Symbols.bolt,
                size: 16,
                color: draft.isScratchpad ? scheme.primary : null,
              ),
              const SizedBox(width: MaidKitSpace.sm),
              Expanded(child: Text('agentHostScratchpadTmp'.tr())),
              if (draft.isScratchpad)
                Icon(Symbols.check, size: 15, color: scheme.primary),
            ],
          ),
        ),
        if (widget.hostWorkspaces.isNotEmpty) const PopupMenuDivider(),
        for (final ws in widget.hostWorkspaces)
          PopupMenuItem<String>(
            value: ws.id,
            child: Row(
              children: [
                Icon(
                  Symbols.folder,
                  size: 16,
                  color: !draft.isScratchpad && draft.workspaceId == ws.id
                      ? scheme.primary
                      : null,
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        ws.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                      Text(
                        ws.path,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: Theme.of(context).textTheme.labelSmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
                if (!draft.isScratchpad && draft.workspaceId == ws.id)
                  Icon(Symbols.check, size: 15, color: scheme.primary),
              ],
            ),
          ),
        const PopupMenuDivider(),
        PopupMenuItem<String>(
          value: '_add',
          child: Row(
            children: [
              const Icon(Symbols.create_new_folder, size: 16),
              const SizedBox(width: MaidKitSpace.sm),
              Text('agentHostAddFolder'.tr()),
            ],
          ),
        ),
      ],
      child: _ToolbarPillButton(
        icon: draft.isScratchpad ? Symbols.bolt : Symbols.folder,
        label: _workspaceLabel(draft),
        hasDropdown: true,
      ),
    );
  }

  Widget _buildAgentMenu(BuildContext context, MaidAgentDraft draft) {
    final scheme = Theme.of(context).colorScheme;
    final selected = draft.kind;
    return PopupMenuButton<MaidAgentKind>(
      tooltip: 'agentHostSelectAgent'.tr(),
      position: PopupMenuPosition.under,
      onSelected: (kind) {
        final nextBackend = maidAgentSupportsStructured(kind)
            ? draft.backend
            : MaidAgentBackend.tmux;
        widget.onChanged(
          draft.copyWith(
            kind: kind,
            clearModel: true,
            clearReasoningEffort: true,
            backend: nextBackend,
          ),
        );
      },
      itemBuilder: (context) => [
        for (final def in maidAgentDefinitions)
          PopupMenuItem<MaidAgentKind>(
            value: def.kind,
            child: Row(
              children: [
                Icon(
                  _providerIcon(def.kind),
                  size: 16,
                  color: selected == def.kind ? scheme.primary : null,
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Expanded(child: Text(def.name)),
                if (selected == def.kind)
                  Icon(Symbols.check, size: 15, color: scheme.primary),
              ],
            ),
          ),
      ],
      child: _ToolbarPillButton(
        icon: selected == null ? Symbols.smart_toy : _providerIcon(selected),
        label: selected == null
            ? 'agentHostSelectAgent'.tr()
            : maidAgentDisplayName(selected),
        highlighted: selected == null,
        hasDropdown: true,
      ),
    );
  }

  Widget _buildModelButton(
    BuildContext context,
    MaidAgentDraft draft,
    MaidAgentCapabilities? caps,
  ) {
    final model = draft.model;
    final label = widget.probingCapabilities && model == null
        ? 'agentHostLoadingModels'.tr()
        : (model == null || model.isEmpty)
        ? 'agentHostSelectModel'.tr()
        : _shortModelLabel(model, caps);

    return _ToolbarPillButton(
      icon: Symbols.neurology,
      label: label,
      loading: widget.probingCapabilities && model == null,
      highlighted: model == null && !widget.probingCapabilities,
      hasDropdown: true,
      onTap: _openModelPicker,
    );
  }

  Widget _buildEffortMenu(
    BuildContext context,
    MaidAgentDraft draft,
    List<String> efforts,
  ) {
    final scheme = Theme.of(context).colorScheme;
    final current = draft.reasoningEffort;
    return PopupMenuButton<String>(
      tooltip: 'agentHostReasoningEffort'.tr(),
      position: PopupMenuPosition.under,
      onSelected: (value) {
        if (value == '_default') {
          widget.onChanged(draft.copyWith(clearReasoningEffort: true));
        } else {
          widget.onChanged(draft.copyWith(reasoningEffort: value));
        }
      },
      itemBuilder: (context) => [
        PopupMenuItem<String>(
          value: '_default',
          child: Row(
            children: [
              Expanded(child: Text('agentHostEffortDefault'.tr())),
              if (current == null)
                Icon(Symbols.check, size: 15, color: scheme.primary),
            ],
          ),
        ),
        const PopupMenuDivider(),
        for (final effort in efforts)
          PopupMenuItem<String>(
            value: effort,
            child: Row(
              children: [
                Expanded(child: Text(effort)),
                if (current == effort)
                  Icon(Symbols.check, size: 15, color: scheme.primary),
              ],
            ),
          ),
      ],
      child: _ToolbarPillButton(
        icon: Symbols.tune,
        label: current ?? 'agentHostReasoningEffort'.tr(),
        hasDropdown: true,
      ),
    );
  }

  Widget _buildRuntimePermissionMenu(
    BuildContext context,
    MaidAgentDraft draft,
    MaidAgentKind kind,
  ) {
    final scheme = Theme.of(context).colorScheme;
    final supportsStructured = maidAgentSupportsStructured(kind);
    final isTmux = draft.backend == MaidAgentBackend.tmux;
    final label = isTmux
        ? 'agentHostRuntimeTmux'.tr()
        : _permissionLabel(draft.permissionMode);

    return PopupMenuButton<String>(
      tooltip: 'agentHostPermissionMode'.tr(),
      position: PopupMenuPosition.under,
      onSelected: (value) {
        if (value == 'backend:tmux') {
          widget.onChanged(draft.copyWith(backend: MaidAgentBackend.tmux));
          return;
        }
        if (value == 'backend:structured') {
          widget.onChanged(
            draft.copyWith(backend: MaidAgentBackend.structured),
          );
          return;
        }
        final mode = switch (value) {
          'perm:standard' => MaidAgentPermissionMode.standard,
          'perm:acceptEdits' => MaidAgentPermissionMode.acceptEdits,
          'perm:plan' => MaidAgentPermissionMode.plan,
          'perm:fullAccess' => MaidAgentPermissionMode.fullAccess,
          _ => null,
        };
        if (mode != null) {
          widget.onChanged(
            draft.copyWith(
              backend: MaidAgentBackend.structured,
              permissionMode: mode,
            ),
          );
        }
      },
      itemBuilder: (context) => [
        if (supportsStructured) ...[
          for (final mode in MaidAgentPermissionMode.values)
            PopupMenuItem<String>(
              value: 'perm:${mode.name}',
              child: Row(
                children: [
                  Icon(
                    _permissionIcon(mode),
                    size: 15,
                    color: !isTmux && draft.permissionMode == mode
                        ? scheme.primary
                        : null,
                  ),
                  const SizedBox(width: MaidKitSpace.sm),
                  Expanded(child: Text(_permissionLabel(mode))),
                  if (!isTmux && draft.permissionMode == mode)
                    Icon(Symbols.check, size: 15, color: scheme.primary),
                ],
              ),
            ),
          const PopupMenuDivider(),
        ],
        PopupMenuItem<String>(
          value: 'backend:tmux',
          child: Row(
            children: [
              Icon(
                Symbols.terminal,
                size: 15,
                color: isTmux ? scheme.primary : null,
              ),
              const SizedBox(width: MaidKitSpace.sm),
              Expanded(child: Text('agentHostRuntimeTmux'.tr())),
              if (isTmux) Icon(Symbols.check, size: 15, color: scheme.primary),
            ],
          ),
        ),
      ],
      child: _ToolbarPillButton(
        icon: isTmux ? Symbols.terminal : _permissionIcon(draft.permissionMode),
        label: label,
        hasDropdown: true,
      ),
    );
  }
}

/// Searchable model picker dialog backed by the agent's live probed catalog.
Future<String?> showMaidAgentModelPickerDialog(
  BuildContext context, {
  required MaidAgentKind kind,
  required String? currentModel,
  required MaidAgentCapabilities? capabilities,
  required bool probing,
  required VoidCallback onRefresh,
}) => showDialog<String>(
  context: context,
  builder: (dialogContext) => _MaidAgentModelPickerDialog(
    kind: kind,
    currentModel: currentModel,
    capabilities: capabilities,
    probing: probing,
    onRefresh: onRefresh,
  ),
);

class _MaidAgentModelPickerDialog extends StatefulWidget {
  const _MaidAgentModelPickerDialog({
    required this.kind,
    required this.currentModel,
    required this.capabilities,
    required this.probing,
    required this.onRefresh,
  });

  final MaidAgentKind kind;
  final String? currentModel;
  final MaidAgentCapabilities? capabilities;
  final bool probing;
  final VoidCallback onRefresh;

  @override
  State<_MaidAgentModelPickerDialog> createState() =>
      _MaidAgentModelPickerDialogState();
}

class _MaidAgentModelPickerDialogState
    extends State<_MaidAgentModelPickerDialog> {
  final _search = TextEditingController();
  String _query = '';

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final caps = widget.capabilities;
    final allModels = caps?.models ?? const <MaidAgentModelOption>[];
    final q = _query.trim().toLowerCase();
    final filtered = [
      for (final m in allModels)
        if (q.isEmpty ||
            m.id.toLowerCase().contains(q) ||
            (m.displayName?.toLowerCase().contains(q) ?? false) ||
            (m.provider?.toLowerCase().contains(q) ?? false))
          m,
    ];
    final canUseCustom =
        q.isNotEmpty && !allModels.any((m) => m.id.toLowerCase() == q);

    return AlertDialog(
      titlePadding: const EdgeInsets.fromLTRB(20, 16, 12, 8),
      contentPadding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
      title: Row(
        children: [
          Icon(_providerIcon(widget.kind), size: 18, color: scheme.primary),
          const SizedBox(width: MaidKitSpace.xs),
          Expanded(
            child: Text(
              '${maidAgentDisplayName(widget.kind)} · ${'agentHostSelectModel'.tr()}',
              style: theme.textTheme.titleMedium,
            ),
          ),
          IconButton(
            tooltip: 'agentHostRefreshModels'.tr(),
            visualDensity: VisualDensity.compact,
            onPressed: widget.probing
                ? null
                : () {
                    widget.onRefresh();
                    Navigator.of(context).pop();
                  },
            icon: const Icon(Symbols.refresh, size: 18),
          ),
        ],
      ),
      content: SizedBox(
        width: 460,
        height: 380,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextField(
              controller: _search,
              autofocus: true,
              decoration: InputDecoration(
                isDense: true,
                prefixIcon: const Icon(Symbols.search, size: 17),
                hintText: 'agentHostSearchOrCustomModel'.tr(),
                contentPadding: const EdgeInsets.symmetric(
                  horizontal: MaidKitSpace.sm,
                  vertical: MaidKitSpace.sm,
                ),
              ),
              onChanged: (value) => setState(() => _query = value),
              onSubmitted: (value) {
                final trimmed = value.trim();
                if (trimmed.isNotEmpty) {
                  Navigator.of(context).pop(trimmed);
                }
              },
            ),
            const SizedBox(height: MaidKitSpace.sm),
            Expanded(
              child: widget.probing && allModels.isEmpty
                  ? Center(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          const SizedBox(
                            width: 20,
                            height: 20,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          ),
                          const SizedBox(height: MaidKitSpace.sm),
                          Text(
                            'agentHostWakingAgent'.tr(
                              args: [maidAgentDisplayName(widget.kind)],
                            ),
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ),
                    )
                  : ListView(
                      padding: EdgeInsets.zero,
                      children: [
                        _ModelRow(
                          title: 'default',
                          subtitle: caps?.defaultModel != null
                              ? '${'agentHostCliDefault'.tr()} (${caps!.defaultModel})'
                              : 'agentHostCliDefault'.tr(),
                          selected: widget.currentModel == 'default',
                          onTap: () => Navigator.of(context).pop('default'),
                        ),
                        if (canUseCustom)
                          _ModelRow(
                            title: _query.trim(),
                            subtitle: 'agentHostUseCustomModel'.tr(),
                            selected: widget.currentModel == _query.trim(),
                            onTap: () =>
                                Navigator.of(context).pop(_query.trim()),
                          ),
                        if (filtered.isEmpty && !canUseCustom)
                          Padding(
                            padding: const EdgeInsets.symmetric(
                              vertical: MaidKitSpace.lg,
                            ),
                            child: Text(
                              caps?.error ?? 'agentHostNoModelsDiscovered'.tr(),
                              textAlign: TextAlign.center,
                              style: theme.textTheme.bodySmall?.copyWith(
                                color: scheme.onSurfaceVariant,
                              ),
                            ),
                          ),
                        for (final model in filtered)
                          _ModelRow(
                            title: model.label,
                            subtitle: model.label == model.id
                                ? (model.provider ?? '')
                                : model.id,
                            efforts: model.reasoningEfforts,
                            selected: widget.currentModel == model.id,
                            onTap: () => Navigator.of(context).pop(model.id),
                          ),
                      ],
                    ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text('agentHostClose'.tr()),
        ),
      ],
    );
  }
}

class _ModelRow extends StatelessWidget {
  const _ModelRow({
    required this.title,
    required this.subtitle,
    required this.selected,
    required this.onTap,
    this.efforts = const [],
  });

  final String title;
  final String subtitle;
  final bool selected;
  final VoidCallback onTap;
  final List<String> efforts;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Material(
      color: selected
          ? scheme.primaryContainer.withValues(alpha: 0.4)
          : Colors.transparent,
      borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(
            horizontal: MaidKitSpace.sm,
            vertical: MaidKitSpace.xs + 2,
          ),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        fontWeight: selected ? FontWeight.w600 : null,
                      ),
                    ),
                    if (subtitle.isNotEmpty)
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.labelSmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                  ],
                ),
              ),
              if (efforts.isNotEmpty) ...[
                const SizedBox(width: MaidKitSpace.xs),
                Icon(
                  Symbols.tune,
                  size: 13,
                  color: scheme.onSurfaceVariant.withValues(alpha: 0.8),
                ),
              ],
              if (selected) ...[
                const SizedBox(width: MaidKitSpace.xs),
                Icon(Symbols.check, size: 15, color: scheme.primary),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

/// Compact, uniform inline selector button used across the draft toolbar.
class _ToolbarPillButton extends StatelessWidget {
  const _ToolbarPillButton({
    required this.icon,
    required this.label,
    this.onTap,
    this.active = false,
    this.highlighted = false,
    this.loading = false,
    this.hasDropdown = false,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;
  final bool active;
  final bool highlighted;
  final bool loading;
  final bool hasDropdown;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bg = active
        ? scheme.primaryContainer.withValues(alpha: 0.55)
        : highlighted
        ? scheme.primary.withValues(alpha: 0.12)
        : scheme.surfaceContainerHighest.withValues(alpha: 0.55);
    final fg = active || highlighted
        ? scheme.primary
        : scheme.onSurface.withValues(alpha: 0.9);

    final content = Container(
      height: 28,
      padding: const EdgeInsets.symmetric(horizontal: 8),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (loading)
            const SizedBox(
              width: 12,
              height: 12,
              child: CircularProgressIndicator(strokeWidth: 1.6),
            )
          else
            Icon(icon, size: 14, color: fg),
          const SizedBox(width: 5),
          ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 180),
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.labelMedium?.copyWith(
                color: fg,
                fontWeight: active || highlighted ? FontWeight.w600 : null,
              ),
            ),
          ),
          if (hasDropdown) ...[
            const SizedBox(width: 2),
            Icon(
              Symbols.keyboard_arrow_down,
              size: 14,
              color: fg.withValues(alpha: 0.75),
            ),
          ],
        ],
      ),
    );

    if (onTap == null) return content;
    return InkWell(
      borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      onTap: onTap,
      child: content,
    );
  }
}

String _shortModelLabel(String model, MaidAgentCapabilities? caps) {
  if (caps != null) {
    for (final m in caps.models) {
      if (m.id == model && m.displayName != null && m.displayName!.isNotEmpty) {
        return m.displayName!;
      }
    }
  }
  final slash = model.lastIndexOf('/');
  return slash >= 0 && slash < model.length - 1
      ? model.substring(slash + 1)
      : model;
}

String _permissionLabel(MaidAgentPermissionMode mode) => switch (mode) {
  MaidAgentPermissionMode.standard => 'agentHostPermStandard'.tr(),
  MaidAgentPermissionMode.acceptEdits => 'agentHostPermAcceptEdits'.tr(),
  MaidAgentPermissionMode.plan => 'agentHostPermPlan'.tr(),
  MaidAgentPermissionMode.fullAccess => 'agentHostPermFull'.tr(),
};

IconData _permissionIcon(MaidAgentPermissionMode mode) => switch (mode) {
  MaidAgentPermissionMode.standard => Symbols.shield,
  MaidAgentPermissionMode.acceptEdits => Symbols.edit_note,
  MaidAgentPermissionMode.plan => Symbols.assignment,
  MaidAgentPermissionMode.fullAccess => Symbols.bolt,
};

IconData _providerIcon(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.codex => Symbols.terminal,
  MaidAgentKind.claude => Symbols.psychology,
  MaidAgentKind.antigravity => Symbols.rocket_launch,
  MaidAgentKind.opencode => Symbols.code,
  MaidAgentKind.pi => Symbols.calculate,
  MaidAgentKind.omp => Symbols.auto_awesome,
  MaidAgentKind.unknown => Symbols.smart_toy,
};
