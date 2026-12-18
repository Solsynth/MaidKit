import 'dart:io';

import 'package:desktop_drop/desktop_drop.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidagent_draft_view.dart';
import 'maidagent_models.dart';

/// Walks prompts previously sent to a session from an empty composer, modeled
/// after Paseo's `ComposerRecall`: ArrowUp/ArrowDown cycles while the text is
/// unedited, and the first edit hands arrows back to the caret.
class MaidAgentPromptRecall {
  int? _index;
  String? _recalledText;

  bool isShowing(String text) => _recalledText != null && _recalledText == text;

  void reset() {
    _index = null;
    _recalledText = null;
  }

  /// Returns the next text to display, or null if recall should not intercept.
  /// [sentNewestFirst] is ordered newest-first.
  String? handleArrow({
    required bool isUp,
    required String text,
    required TextSelection selection,
    required List<String> sentNewestFirst,
  }) {
    if (!selection.isCollapsed) return null;
    final caret = selection.baseOffset.clamp(0, text.length);
    final showing = isShowing(text);
    if (!showing) {
      reset();
      if (!isUp || text.isNotEmpty) return null;
      return _show(sentNewestFirst, 0);
    }
    if (isUp) {
      if (text.substring(0, caret).contains('\n')) return null;
      return _show(sentNewestFirst, _index! + 1);
    }
    if (text.substring(caret).contains('\n')) return null;
    if (_index == 0) {
      reset();
      return '';
    }
    return _show(sentNewestFirst, _index! - 1);
  }

  String? _show(List<String> messages, int index) {
    if (index < 0 || index >= messages.length) return null;
    _index = index;
    _recalledText = messages[index];
    return _recalledText;
  }
}

/// Built-in fallback slash commands shown when the agent has not published a
/// live command catalog yet.
const maidAgentSlashCommands = [
  MaidAgentSlashCommand('/review', 'Review current changes and flag issues'),
  MaidAgentSlashCommand('/diff', 'Inspect or summarize the working diff'),
  MaidAgentSlashCommand('/compact', 'Compact conversation context'),
  MaidAgentSlashCommand('/clear', 'Clear the current conversation'),
  MaidAgentSlashCommand('/status', 'Show agent session and workspace status'),
  MaidAgentSlashCommand('/model', 'Switch or inspect active model'),
  MaidAgentSlashCommand('/cost', 'Show token usage and session cost'),
  MaidAgentSlashCommand('/undo', 'Undo the last agent edit'),
  MaidAgentSlashCommand('/help', 'Show CLI help and available commands'),
];

/// A follow-up prompt queued while the agent is busy (Paseo queue track).
@immutable
class MaidAgentQueuedPrompt {
  const MaidAgentQueuedPrompt({required this.id, required this.text});

  final String id;
  final String text;
}

class MaidAgentComposer extends StatefulWidget {
  const MaidAgentComposer({
    super.key,
    required this.controller,
    required this.focusNode,
    required this.enabled,
    required this.sending,
    required this.suggestions,
    required this.suggestionIndex,
    required this.onChanged,
    required this.onSend,
    required this.onKey,
    required this.onUploadFile,
    required this.onPasteFile,
    required this.onAcceptSuggestion,
    required this.onDismissSuggestions,
    required this.onMoveSuggestion,
    required this.attachments,
    required this.onPreviewAttachment,
    required this.onRemoveAttachment,
    this.sessionStatus = MaidAgentStatus.unknown,
    this.onQuickSend,
    this.onQueuePrompt,
    this.queuedPrompts = const [],
    this.onSendQueuedNow,
    this.onEditQueued,
    this.onCancelQueued,
    this.sentHistory = const [],
    this.diffAdditions = 0,
    this.diffDeletions = 0,
    this.hasDiffChanges = false,
    this.onOpenChanges,
    this.agentKind,
    this.isStructured = false,
    this.model,
    this.reasoningEffort,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.capabilities,
    this.probingCapabilities = false,
    this.onRefreshCapabilities,
    this.onModelChanged,
    this.onReasoningEffortChanged,
    this.onPermissionModeChanged,
    this.commands,
    this.onSteerPrompt,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final bool enabled;
  final bool sending;
  final List<MaidAgentFileEntry> suggestions;
  final int suggestionIndex;
  final ValueChanged<String> onChanged;
  final VoidCallback onSend;
  final ValueChanged<String> onKey;
  final void Function(String name, Uint8List bytes) onUploadFile;
  final void Function(String text) onPasteFile;
  final ValueChanged<MaidAgentFileEntry> onAcceptSuggestion;
  final VoidCallback onDismissSuggestions;
  final ValueChanged<int> onMoveSuggestion;
  final List<(String, String)> attachments;
  final ValueChanged<String> onPreviewAttachment;
  final ValueChanged<String> onRemoveAttachment;
  final MaidAgentStatus sessionStatus;
  final ValueChanged<String>? onQuickSend;
  final ValueChanged<String>? onQueuePrompt;
  final List<MaidAgentQueuedPrompt> queuedPrompts;
  final ValueChanged<String>? onSendQueuedNow;
  final ValueChanged<String>? onEditQueued;
  final ValueChanged<String>? onCancelQueued;
  final List<String> sentHistory;
  final int diffAdditions;
  final int diffDeletions;
  final bool hasDiffChanges;
  final VoidCallback? onOpenChanges;
  final MaidAgentKind? agentKind;
  final bool isStructured;
  final String? model;
  final String? reasoningEffort;
  final MaidAgentPermissionMode permissionMode;
  final MaidAgentCapabilities? capabilities;
  final bool probingCapabilities;
  final VoidCallback? onRefreshCapabilities;
  final ValueChanged<String?>? onModelChanged;
  final ValueChanged<String?>? onReasoningEffortChanged;
  final ValueChanged<MaidAgentPermissionMode>? onPermissionModeChanged;

  /// Live slash-command catalog from the running agent (omp/pi RPC). Null or
  /// empty falls back to the built-in list.
  final List<MaidAgentSlashCommand>? commands;

  /// Sends a mid-turn steering message to a live RPC agent. When present, the
  /// send button steers while a turn is running while Alt+Enter still queues.
  final ValueChanged<String>? onSteerPrompt;

  @override
  State<MaidAgentComposer> createState() => _MaidAgentComposerState();
}

class _MaidAgentComposerState extends State<MaidAgentComposer> {
  final _recall = MaidAgentPromptRecall();
  var _dragging = false;
  var _commandIndex = 0;

  List<MaidAgentSlashCommand> get _matchingCommands {
    final text = widget.controller.text;
    if (!text.startsWith('/') || text.contains(' ') || text.contains('\n')) {
      return const [];
    }
    final q = text.toLowerCase();
    final catalog = (widget.commands == null || widget.commands!.isEmpty)
        ? maidAgentSlashCommands
        : widget.commands!;
    return [
      for (final cmd in catalog)
        if (cmd.name.startsWith(q) ||
            cmd.aliases.any((alias) => alias.startsWith(q)))
          cmd,
    ];
  }

  Future<void> _pickFiles() async {
    final files = await FilePicker.pickFiles();
    if (files.isEmpty) return;
    for (final file in files) {
      final bytes = await file.readAsBytes();
      if (bytes.length > 8 * 1024 * 1024) continue;
      widget.onUploadFile(file.name, bytes);
    }
  }

  bool get _isRunning => widget.sessionStatus == MaidAgentStatus.running;

  void _queueCurrent() {
    final text = widget.controller.text.trim();
    if (text.isEmpty || widget.onQueuePrompt == null) return;
    widget.controller.clear();
    _recall.reset();
    widget.onChanged('');
    widget.onQueuePrompt!(text);
  }

  /// Sends the draft, steers a live RPC turn, or queues while busy.
  void _submit() {
    final text = widget.controller.text.trim();
    if (text.isEmpty) return;
    if (_isRunning) {
      if (widget.onSteerPrompt != null) {
        widget.controller.clear();
        _recall.reset();
        widget.onChanged('');
        widget.onSteerPrompt!(text);
        return;
      }
      if (widget.onQueuePrompt != null) {
        _queueCurrent();
        return;
      }
    }
    _recall.reset();
    widget.onSend();
  }

  void _acceptSlashCommand(MaidAgentSlashCommand cmd) {
    final next = '${cmd.name} ';
    widget.controller.value = TextEditingValue(
      text: next,
      selection: TextSelection.collapsed(offset: next.length),
    );
    widget.onChanged(next);
    setState(() => _commandIndex = 0);
    widget.focusNode.requestFocus();
  }

  KeyEventResult _handleKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    // Let the IME finish composing before Enter or Tab acts on the field.
    if (widget.controller.value.composing.isValid) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    final shift = HardwareKeyboard.instance.isShiftPressed;
    final alt = HardwareKeyboard.instance.isAltPressed;
    final ctrl =
        HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;

    // 1. Slash command picker takes precedence when active at line start.
    final commands = _matchingCommands;
    if (commands.isNotEmpty && widget.suggestions.isEmpty) {
      if (key == LogicalKeyboardKey.arrowDown) {
        setState(() => _commandIndex = (_commandIndex + 1) % commands.length);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowUp) {
        setState(
          () => _commandIndex =
              (_commandIndex - 1 + commands.length) % commands.length,
        );
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.tab ||
          (key == LogicalKeyboardKey.enter && !shift)) {
        final chosen = commands[_commandIndex.clamp(0, commands.length - 1)];
        _acceptSlashCommand(chosen);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.escape) {
        widget.controller.clear();
        widget.onChanged('');
        return KeyEventResult.handled;
      }
    }

    // 2. File path completion (`@` or `/`).
    if (widget.suggestions.isNotEmpty) {
      if (key == LogicalKeyboardKey.arrowDown) {
        widget.onMoveSuggestion(1);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowUp) {
        widget.onMoveSuggestion(-1);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.tab ||
          (key == LogicalKeyboardKey.enter && !shift)) {
        widget.onAcceptSuggestion(
          widget.suggestions[widget.suggestionIndex.clamp(
            0,
            widget.suggestions.length - 1,
          )],
        );
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.escape) {
        widget.onDismissSuggestions();
        return KeyEventResult.handled;
      }
    }

    // 3. Shell-style prompt history recall (Paseo `ComposerRecall`).
    if (!shift &&
        !alt &&
        !ctrl &&
        (key == LogicalKeyboardKey.arrowUp ||
            key == LogicalKeyboardKey.arrowDown)) {
      final recalled = _recall.handleArrow(
        isUp: key == LogicalKeyboardKey.arrowUp,
        text: widget.controller.text,
        selection: widget.controller.selection,
        sentNewestFirst: widget.sentHistory,
      );
      if (recalled != null) {
        widget.controller.value = TextEditingValue(
          text: recalled,
          selection: TextSelection.collapsed(offset: recalled.length),
        );
        widget.onChanged(recalled);
        return KeyEventResult.handled;
      }
    }

    // 4. Enter submits (or Alt+Enter queues when agent is running).
    if (key == LogicalKeyboardKey.enter && !shift) {
      if (alt &&
          _isRunning &&
          widget.onQueuePrompt != null &&
          widget.controller.text.trim().isNotEmpty) {
        _queueCurrent();
        return KeyEventResult.handled;
      }
      _submit();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _openModelPicker() async {
    final kind = widget.agentKind;
    if (kind == null) return;
    final picked = await showMaidAgentModelPickerSheet(
      context,
      kind: kind,
      currentModel: widget.model ?? 'default',
      capabilities: widget.capabilities,
      probing: widget.probingCapabilities,
      onRefresh: widget.onRefreshCapabilities ?? () {},
    );
    if (picked == null || !mounted) return;
    widget.onModelChanged?.call(picked == 'default' ? null : picked);
  }

  String _shortModelLabel() {
    final active = widget.model;
    if (widget.probingCapabilities && active == null) {
      return 'agentHostLoadingModels'.tr();
    }
    final raw = (active == null || active.isEmpty)
        ? (widget.capabilities?.defaultModel ?? 'default')
        : active;
    final caps = widget.capabilities;
    if (caps != null) {
      for (final m in caps.models) {
        if (m.id == raw && m.displayName != null && m.displayName!.isNotEmpty) {
          return m.displayName!;
        }
      }
    }
    final slash = raw.lastIndexOf('/');
    return slash >= 0 && slash < raw.length - 1
        ? raw.substring(slash + 1)
        : raw;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final suggestions = widget.suggestions;
    final commands = suggestions.isEmpty
        ? _matchingCommands
        : const <MaidAgentSlashCommand>[];
    final isRunning = _isRunning;
    final caps = widget.capabilities;
    final efforts = caps?.effortsForModel(widget.model) ?? const <String>[];
    final showStructuredControls =
        widget.enabled && widget.isStructured && widget.agentKind != null;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final slotDuration = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 200);

    return DropTarget(
      onDragEntered: (_) => setState(() => _dragging = true),
      onDragExited: (_) => setState(() => _dragging = false),
      onDragDone: (details) async {
        setState(() => _dragging = false);
        for (final item in details.files) {
          final bytes = !kIsWeb && item.path.isNotEmpty
              ? await File(item.path).readAsBytes()
              : await item.readAsBytes();
          if (bytes.length <= 8 * 1024 * 1024) {
            widget.onUploadFile(item.name, bytes);
          }
        }
      },
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 140),
        color: _dragging
            ? scheme.primaryContainer.withValues(alpha: 0.25)
            : Colors.transparent,
        padding: const EdgeInsets.symmetric(
          horizontal: MaidKitSpace.sm,
          vertical: 6,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _AnimatedSlot(
              duration: slotDuration,
              visible: widget.queuedPrompts.isNotEmpty,
              child: _buildQueueTrack(context),
            ),
            _AnimatedSlot(
              duration: slotDuration,
              visible: commands.isNotEmpty,
              child: _buildSlashMenu(context, commands),
            ),
            _AnimatedSlot(
              duration: slotDuration,
              visible: suggestions.isNotEmpty,
              child: _buildSuggestionsMenu(context, suggestions),
            ),
            _AnimatedSlot(
              duration: slotDuration,
              visible: widget.attachments.isNotEmpty,
              child: _buildAttachmentStrip(context),
            ),
            Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                IconButton(
                  tooltip: 'agentHostUpload'.tr(),
                  onPressed: widget.enabled ? _pickFiles : null,
                  iconSize: 22,
                  icon: const Icon(Symbols.attach_file, fill: 1),
                ),
                Expanded(
                  child: Focus(
                    onKeyEvent: _handleKey,
                    child: TextField(
                      controller: widget.controller,
                      focusNode: widget.focusNode,
                      enabled: widget.enabled,
                      minLines: 1,
                      maxLines: 5,
                      keyboardType: TextInputType.multiline,
                      textInputAction: TextInputAction.newline,
                      style: theme.textTheme.bodyMedium,
                      onChanged: (value) {
                        setState(() => _commandIndex = 0);
                        widget.onChanged(value);
                      },
                      onTapOutside: (_) =>
                          FocusManager.instance.primaryFocus?.unfocus(),
                      decoration: InputDecoration(
                        hintText: 'agentHostInputHint'.tr(),
                        hintMaxLines: 1,
                        hintStyle: theme.textTheme.bodyMedium?.copyWith(
                          color: scheme.onSurfaceVariant.withValues(
                            alpha: 0.75,
                          ),
                        ),
                        // The dock owns the surface; every state of the field
                        // has to drop the theme's fill and outline, not just
                        // the resting border.
                        filled: false,
                        border: InputBorder.none,
                        enabledBorder: InputBorder.none,
                        focusedBorder: InputBorder.none,
                        disabledBorder: InputBorder.none,
                        errorBorder: InputBorder.none,
                        focusedErrorBorder: InputBorder.none,
                        isDense: true,
                        contentPadding: const EdgeInsets.symmetric(
                          horizontal: 8,
                          vertical: 12,
                        ),
                      ),
                    ),
                  ),
                ),
                AnimatedSize(
                  duration: reduceMotion
                      ? Duration.zero
                      : const Duration(milliseconds: 180),
                  curve: Curves.easeOutCubic,
                  alignment: Alignment.centerRight,
                  child: isRunning
                      ? IconButton(
                          key: const ValueKey('composer-stop-btn'),
                          tooltip: 'agentHostInterrupt'.tr(),
                          onPressed: widget.enabled
                              ? () => widget.onKey('C-c')
                              : null,
                          iconSize: 24,
                          icon: const Icon(Symbols.stop, fill: 1),
                        )
                      : const SizedBox.shrink(),
                ),
                ValueListenableBuilder<TextEditingValue>(
                  valueListenable: widget.controller,
                  builder: (context, value, _) {
                    final hasInput = value.text.trim().isNotEmpty;
                    final canSend =
                        widget.enabled && !widget.sending && hasInput;
                    return IconButton.filled(
                      key: const ValueKey('composer-send-btn'),
                      tooltip: isRunning
                          ? (widget.onSteerPrompt != null
                                ? 'agentHostSteer'.tr()
                                : 'agentHostQueueTooltip'.tr())
                          : 'agentHostSend'.tr(),
                      onPressed: canSend ? _submit : null,
                      iconSize: 22,
                      style: IconButton.styleFrom(
                        minimumSize: const Size(44, 44),
                        padding: const EdgeInsets.all(10),
                      ),
                      icon: AnimatedSwitcher(
                        duration: reduceMotion
                            ? Duration.zero
                            : const Duration(milliseconds: 160),
                        transitionBuilder: (child, animation) =>
                            ScaleTransition(
                              scale: animation,
                              child: FadeTransition(
                                opacity: animation,
                                child: child,
                              ),
                            ),
                        child: widget.sending
                            ? const SizedBox(
                                key: ValueKey('composer-sending'),
                                width: 18,
                                height: 18,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                ),
                              )
                            : Icon(
                                isRunning && widget.onSteerPrompt == null
                                    ? Symbols.schedule
                                    : Symbols.send,
                                key: ValueKey(
                                  isRunning && widget.onSteerPrompt == null
                                      ? 'composer-schedule'
                                      : 'composer-send',
                                ),
                                fill: 1,
                              ),
                      ),
                    );
                  },
                ),
              ],
            ),
            const SizedBox(height: 6),
            Row(
              children: [
                const SizedBox(width: 4),
                Expanded(
                  child: SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: Row(
                      children: [
                        if (showStructuredControls) ...[
                          _ComposerPillButton(
                            icon: Symbols.neurology,
                            label: _shortModelLabel(),
                            tooltip: 'agentHostSelectModel'.tr(),
                            loading:
                                widget.probingCapabilities &&
                                widget.model == null,
                            onTap: _openModelPicker,
                          ),
                          const SizedBox(width: 8),
                        ],
                        if (showStructuredControls && efforts.isNotEmpty) ...[
                          _EffortPill(
                            efforts: efforts,
                            selected: widget.reasoningEffort,
                            onChanged: (effort) =>
                                widget.onReasoningEffortChanged?.call(effort),
                          ),
                          const SizedBox(width: 8),
                        ],
                        if (showStructuredControls) ...[
                          _PermissionPill(
                            mode: widget.permissionMode,
                            onChanged: widget.onPermissionModeChanged,
                          ),
                          const SizedBox(width: 8),
                        ],
                      ],
                    ),
                  ),
                ),
                if (widget.enabled &&
                    widget.sessionStatus == MaidAgentStatus.waiting) ...[
                  const SizedBox(width: 8),
                  _KeyButton(
                    label: 'agentHostQuickApprove'.tr(),
                    accent: true,
                    onTap: () => widget.onQuickSend?.call('y'),
                  ),
                  _KeyButton(
                    label: 'agentHostQuickDeny'.tr(),
                    onTap: () => widget.onQuickSend?.call('n'),
                  ),
                ],
                if (widget.sessionStatus != MaidAgentStatus.unknown) ...[
                  const SizedBox(width: 8),
                  _ComposerStatusLabel(status: widget.sessionStatus),
                ],
                AnimatedSize(
                  duration: slotDuration,
                  curve: Curves.easeOutCubic,
                  child: widget.hasDiffChanges && widget.onOpenChanges != null
                      ? _ComposerDiffStatPill(
                          additions: widget.diffAdditions,
                          deletions: widget.diffDeletions,
                          onTap: widget.onOpenChanges!,
                        )
                      : const SizedBox.shrink(),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildAttachmentStrip(BuildContext context) {
    return SizedBox(
      height: 60,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: EdgeInsets.zero,
        itemCount: widget.attachments.length,
        separatorBuilder: (_, _) => const SizedBox(width: 8),
        itemBuilder: (context, index) {
          final (name, path) = widget.attachments[index];
          return _MaidAgentAttachmentTile(
            name: name,
            path: path,
            onPreview: () => widget.onPreviewAttachment(path),
            onRemove: () => widget.onRemoveAttachment(path),
          );
        },
      ),
    );
  }

  Widget _buildSuggestionsMenu(
    BuildContext context,
    List<MaidAgentFileEntry> suggestions,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Material(
      color: scheme.surfaceContainerHighest,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      clipBehavior: Clip.antiAlias,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxHeight: 240),
        child: ListView.builder(
          shrinkWrap: true,
          padding: const EdgeInsets.symmetric(vertical: 4),
          itemCount: suggestions.length,
          itemBuilder: (context, index) {
            final entry = suggestions[index];
            final selected = index == widget.suggestionIndex;
            return _MenuRow(
              selected: selected,
              leading: Icon(
                entry.isDir ? Symbols.folder : Symbols.description,
                size: 18,
                fill: 1,
                color: selected ? scheme.primary : scheme.onSurfaceVariant,
              ),
              title: Text(
                entry.path,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodyMedium,
              ),
              onTap: () => widget.onAcceptSuggestion(entry),
            );
          },
        ),
      ),
    );
  }

  Widget _buildSlashMenu(
    BuildContext context,
    List<MaidAgentSlashCommand> commands,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Material(
      color: scheme.surfaceContainerHighest,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      clipBehavior: Clip.antiAlias,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxHeight: 220),
        child: ListView.builder(
          shrinkWrap: true,
          padding: const EdgeInsets.symmetric(vertical: 4),
          itemCount: commands.length,
          itemBuilder: (context, index) {
            final cmd = commands[index];
            final selected =
                index == _commandIndex.clamp(0, commands.length - 1);
            return _MenuRow(
              selected: selected,
              leading: SizedBox(
                width: 118,
                child: Text(
                  cmd.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    fontFamily: MaidKitFonts.mono,
                    fontWeight: FontWeight.w600,
                    color: scheme.primary,
                  ),
                ),
              ),
              title: Text(
                cmd.description,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              onTap: () => _acceptSlashCommand(cmd),
            );
          },
        ),
      ),
    );
  }

  Widget _buildQueueTrack(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Material(
      color: scheme.surfaceContainerHighest,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      clipBehavior: Clip.antiAlias,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxHeight: 196),
        child: ListView.builder(
          shrinkWrap: true,
          padding: const EdgeInsets.all(4),
          itemCount: widget.queuedPrompts.length,
          itemBuilder: (context, index) {
            final item = widget.queuedPrompts[index];
            final next = index == 0;
            return Padding(
              padding: const EdgeInsets.symmetric(vertical: 2),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(
                    width: 26,
                    child: Padding(
                      padding: const EdgeInsets.only(top: 8, right: 4),
                      child: Text(
                        '${index + 1}',
                        textAlign: TextAlign.right,
                        style: theme.textTheme.labelSmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          fontSize: 11,
                          color: next
                              ? scheme.primary
                              : scheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      child: Text(
                        item.text,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                  ),
                  if (widget.onSendQueuedNow != null)
                    IconButton(
                      tooltip: 'agentHostQueueSendNow'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: () => widget.onSendQueuedNow!(item.id),
                      icon: const Icon(Symbols.arrow_upward, fill: 1),
                    ),
                  if (widget.onEditQueued != null)
                    IconButton(
                      tooltip: 'agentHostQueueEdit'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: () => widget.onEditQueued!(item.id),
                      icon: const Icon(Symbols.edit, fill: 1),
                    ),
                  if (widget.onCancelQueued != null)
                    IconButton(
                      tooltip: 'agentHostRemove'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: () => widget.onCancelQueued!(item.id),
                      icon: const Icon(Symbols.close, fill: 1),
                    ),
                ],
              ),
            );
          },
        ),
      ),
    );
  }
}

/// A stackable strip above the field (queue, menus, attachments, key deck) that
/// grows and shrinks with an entrance instead of popping in a single frame.
class _AnimatedSlot extends StatelessWidget {
  const _AnimatedSlot({
    required this.duration,
    required this.visible,
    required this.child,
  });

  final Duration duration;
  final bool visible;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return AnimatedSize(
      duration: duration,
      curve: Curves.easeOutCubic,
      alignment: Alignment.topCenter,
      child: visible
          ? Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: TweenAnimationBuilder<double>(
                tween: Tween<double>(begin: 0, end: 1),
                duration: duration,
                curve: Curves.easeOut,
                builder: (context, progress, child) => Opacity(
                  opacity: progress,
                  child: Transform.translate(
                    offset: Offset(0, 4 * (1 - progress)),
                    child: child,
                  ),
                ),
                child: child,
              ),
            )
          : const SizedBox(width: double.infinity),
    );
  }
}

/// One row in a composer menu: the lit row wears a tint and a 2px rule, moved
/// smoothly as the keyboard highlight walks the list.
class _MenuRow extends StatelessWidget {
  const _MenuRow({
    required this.selected,
    required this.leading,
    required this.title,
    required this.onTap,
  });

  final bool selected;
  final Widget leading;
  final Widget title;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final duration = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 120);
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        onTap: onTap,
        child: AnimatedContainer(
          duration: duration,
          curve: Curves.easeOut,
          padding: const EdgeInsets.fromLTRB(6, 8, 10, 8),
          decoration: BoxDecoration(
            color: selected
                ? scheme.primaryContainer.withValues(alpha: 0.35)
                : Colors.transparent,
            borderRadius: BorderRadius.circular(MaidKitRadius.sm),
          ),
          child: Row(
            children: [
              AnimatedContainer(
                duration: duration,
                curve: Curves.easeOut,
                width: 2,
                height: selected ? 20 : 0,
                decoration: BoxDecoration(
                  color: selected ? scheme.primary : Colors.transparent,
                  borderRadius: BorderRadius.circular(1),
                ),
              ),
              const SizedBox(width: 8),
              leading,
              const SizedBox(width: 10),
              Expanded(
                child: DefaultTextStyle.merge(
                  style: theme.textTheme.bodyMedium?.copyWith(
                    fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
                  ),
                  child: title,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MaidAgentAttachmentTile extends StatelessWidget {
  const _MaidAgentAttachmentTile({
    required this.name,
    required this.path,
    required this.onPreview,
    required this.onRemove,
  });

  final String name;
  final String path;
  final VoidCallback onPreview;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Tooltip(
      message: path,
      child: SizedBox(
        width: 190,
        height: 60,
        child: Stack(
          children: [
            Positioned.fill(
              child: Material(
                color: scheme.surfaceContainerHighest,
                borderRadius: BorderRadius.circular(MaidKitRadius.md),
                clipBehavior: Clip.antiAlias,
                child: InkWell(
                  onTap: onPreview,
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(10, 6, 22, 6),
                    child: Row(
                      children: [
                        Icon(
                          Symbols.description,
                          size: 20,
                          fill: 1,
                          color: scheme.onSurfaceVariant,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.labelMedium,
                              ),
                              Text(
                                path,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.labelSmall?.copyWith(
                                  fontFamily: MaidKitFonts.mono,
                                  fontSize: 11,
                                  color: scheme.onSurfaceVariant,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
            Positioned(
              top: 0,
              right: 0,
              child: IconButton(
                tooltip: 'agentHostRemove'.tr(),
                iconSize: 12,
                visualDensity: VisualDensity.compact,
                style: IconButton.styleFrom(
                  backgroundColor: scheme.surfaceContainerHighest,
                  minimumSize: const Size(22, 22),
                  padding: EdgeInsets.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                onPressed: onRemove,
                icon: const Icon(Symbols.close, fill: 1, size: 14),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ComposerDiffStatPill extends StatelessWidget {
  const _ComposerDiffStatPill({
    required this.additions,
    required this.deletions,
    required this.onTap,
  });

  final int additions;
  final int deletions;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final addedColor = scheme.primary;
    return Padding(
      padding: const EdgeInsets.only(left: MaidKitSpace.xs),
      child: Tooltip(
        message: 'agentHostTabChanges'.tr(),
        child: InkWell(
          borderRadius: BorderRadius.circular(MaidKitRadius.pill),
          onTap: onTap,
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: scheme.surface,
              borderRadius: BorderRadius.circular(MaidKitRadius.pill),
            ),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(
                    Symbols.difference,
                    size: 15,
                    fill: 1,
                    color: scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: 5),
                  Text(
                    '+$additions',
                    style: theme.textTheme.labelSmall?.copyWith(
                      fontSize: 12,
                      fontFamily: MaidKitFonts.mono,
                      color: addedColor,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  const SizedBox(width: 4),
                  Text(
                    '-$deletions',
                    style: theme.textTheme.labelSmall?.copyWith(
                      fontSize: 12,
                      fontFamily: MaidKitFonts.mono,
                      color: scheme.error,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _KeyButton extends StatelessWidget {
  const _KeyButton({
    required this.label,
    required this.onTap,
    this.accent = false,
  });

  final String label;
  final VoidCallback onTap;
  final bool accent;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.xs),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.pill),
        onTap: onTap,
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: accent ? scheme.primaryContainer : scheme.surface,
            borderRadius: BorderRadius.circular(MaidKitRadius.pill),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
            child: Text(
              label,
              style: theme.textTheme.labelSmall?.copyWith(
                fontSize: 12,
                fontFamily: MaidKitFonts.mono,
                color: accent
                    ? scheme.onPrimaryContainer
                    : scheme.onSurfaceVariant,
                fontWeight: accent ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _ComposerStatusLabel extends StatelessWidget {
  const _ComposerStatusLabel({required this.status});

  final MaidAgentStatus status;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final color = _composerStatusColor(status, scheme);
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        AnimatedContainer(
          duration: reduceMotion
              ? Duration.zero
              : const Duration(milliseconds: 160),
          width: 7,
          height: 7,
          decoration: BoxDecoration(color: color, shape: BoxShape.circle),
        ),
        const SizedBox(width: 6),
        AnimatedSwitcher(
          duration: reduceMotion
              ? Duration.zero
              : const Duration(milliseconds: 160),
          child: Text(
            _composerStatusLabel(status),
            key: ValueKey(status),
            style: theme.textTheme.labelSmall?.copyWith(
              fontSize: 12,
              fontWeight: FontWeight.w600,
              color: color,
            ),
          ),
        ),
      ],
    );
  }
}

/// The quiet pill surface the composer's footer controls share with the
/// assistant composer's reasoning pill.
class _ComposerPillSurface extends StatelessWidget {
  const _ComposerPillSurface({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surface,
        borderRadius: BorderRadius.circular(MaidKitRadius.pill),
      ),
      child: Padding(padding: const EdgeInsets.all(3), child: child),
    );
  }
}

class _ComposerPillButton extends StatelessWidget {
  const _ComposerPillButton({
    required this.icon,
    required this.label,
    required this.tooltip,
    required this.onTap,
    this.loading = false,
  });

  final IconData icon;
  final String label;
  final String tooltip;
  final VoidCallback? onTap;
  final bool loading;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final motion = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 160);
    return Tooltip(
      message: tooltip,
      child: _ComposerPillSurface(
        child: InkWell(
          borderRadius: BorderRadius.circular(MaidKitRadius.pill),
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(10, 6, 12, 6),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                AnimatedSwitcher(
                  duration: motion,
                  transitionBuilder: (child, animation) =>
                      ScaleTransition(scale: animation, child: child),
                  child: loading
                      ? const SizedBox(
                          key: ValueKey('composer-pill-loading'),
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 1.8),
                        )
                      : Icon(
                          icon,
                          key: const ValueKey('composer-pill-icon'),
                          size: 16,
                          fill: 1,
                          color: scheme.onSurfaceVariant,
                        ),
                ),
                const SizedBox(width: 6),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 200),
                  child: AnimatedSwitcher(
                    duration: motion,
                    child: Text(
                      label,
                      key: ValueKey(label),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontSize: 12,
                        fontWeight: FontWeight.w500,
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _EffortPill extends StatelessWidget {
  const _EffortPill({
    required this.efforts,
    required this.selected,
    required this.onChanged,
  });

  final List<String> efforts;
  final String? selected;
  final ValueChanged<String?> onChanged;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final active = selected != null && efforts.contains(selected)
        ? selected
        : null;
    return Tooltip(
      message: active == null
          ? '${'agentHostReasoningEffort'.tr()}: '
                '${'agentHostEffortDefault'.tr()}'
          : '${'agentHostReasoningEffort'.tr()}: $active\n'
                '${'agentReasoningResetHint'.tr()}',
      child: _ComposerPillSurface(
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.only(left: 6, right: 5),
              child: Icon(
                Symbols.psychology,
                size: 16,
                fill: 1,
                color: scheme.onSurfaceVariant,
              ),
            ),
            for (final effort in efforts)
              _EffortChip(
                label: effort,
                selected: effort == active,
                onTap: () => onChanged(effort == active ? null : effort),
              ),
            const SizedBox(width: 5),
          ],
        ),
      ),
    );
  }
}

class _EffortChip extends StatelessWidget {
  const _EffortChip({
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    return Semantics(
      selected: selected,
      button: true,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(MaidKitRadius.pill),
        child: AnimatedContainer(
          duration: reduceMotion
              ? Duration.zero
              : const Duration(milliseconds: 160),
          curve: Curves.easeOut,
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
          decoration: BoxDecoration(
            color: selected ? scheme.primaryContainer : Colors.transparent,
            borderRadius: BorderRadius.circular(MaidKitRadius.pill),
          ),
          child: Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              fontSize: 12,
              fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
              color: selected
                  ? scheme.onPrimaryContainer
                  : scheme.onSurfaceVariant,
            ),
          ),
        ),
      ),
    );
  }
}

class _PermissionPill extends StatelessWidget {
  const _PermissionPill({required this.mode, required this.onChanged});

  final MaidAgentPermissionMode mode;
  final ValueChanged<MaidAgentPermissionMode>? onChanged;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final motion = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 160);
    return PopupMenuButton<MaidAgentPermissionMode>(
      tooltip: 'agentHostPermissionMode'.tr(),
      position: PopupMenuPosition.under,
      onSelected: onChanged,
      itemBuilder: (context) => [
        for (final option in MaidAgentPermissionMode.values)
          PopupMenuItem<MaidAgentPermissionMode>(
            value: option,
            child: Row(
              children: [
                Icon(
                  Symbols.shield,
                  size: 17,
                  fill: mode == option ? 1 : 0,
                  color: mode == option ? scheme.primary : null,
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Expanded(child: Text(_permLabel(option))),
                if (mode == option)
                  Icon(Symbols.check, size: 17, fill: 1, color: scheme.primary),
              ],
            ),
          ),
      ],
      child: _ComposerPillSurface(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(10, 6, 8, 6),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(
                Symbols.shield,
                size: 16,
                fill: 1,
                color: scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 6),
              AnimatedSwitcher(
                duration: motion,
                child: Text(
                  _permLabel(mode),
                  key: ValueKey(mode),
                  style: theme.textTheme.labelSmall?.copyWith(
                    fontSize: 12,
                    fontWeight: FontWeight.w500,
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
              const SizedBox(width: 2),
              Icon(
                Symbols.expand_more,
                size: 16,
                fill: 1,
                color: scheme.onSurfaceVariant,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

Color _composerStatusColor(MaidAgentStatus status, ColorScheme scheme) =>
    switch (status) {
      MaidAgentStatus.running => scheme.primary,
      MaidAgentStatus.waiting => scheme.tertiary,
      MaidAgentStatus.idle => scheme.tertiary.withValues(alpha: 0.7),
      MaidAgentStatus.exited => scheme.outline,
      MaidAgentStatus.unknown => scheme.outlineVariant,
    };

String _composerStatusLabel(MaidAgentStatus status) => switch (status) {
  MaidAgentStatus.running => 'agentHostStatusRunning'.tr(),
  MaidAgentStatus.waiting => 'agentHostStatusWaiting'.tr(),
  MaidAgentStatus.idle => 'agentHostStatusIdle'.tr(),
  MaidAgentStatus.exited => 'agentHostStatusExited'.tr(),
  MaidAgentStatus.unknown => 'agentHostStatusUnknown'.tr(),
};

String _permLabel(MaidAgentPermissionMode mode) => switch (mode) {
  MaidAgentPermissionMode.standard => 'agentHostPermStandard'.tr(),
  MaidAgentPermissionMode.acceptEdits => 'agentHostPermAcceptEdits'.tr(),
  MaidAgentPermissionMode.plan => 'agentHostPermPlan'.tr(),
  MaidAgentPermissionMode.fullAccess => 'agentHostPermFull'.tr(),
};
