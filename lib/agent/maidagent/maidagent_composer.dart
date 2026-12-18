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

/// Built-in coding-agent slash command shown in the composer's `/` picker.
class MaidAgentSlashCommand {
  const MaidAgentSlashCommand(this.name, this.description);

  final String name;
  final String description;
}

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

  @override
  State<MaidAgentComposer> createState() => _MaidAgentComposerState();
}

class _MaidAgentComposerState extends State<MaidAgentComposer> {
  final _recall = MaidAgentPromptRecall();
  var _dragging = false;
  var _expanded = false;
  var _showKeys = false;
  var _focused = false;
  var _commandIndex = 0;

  @override
  void initState() {
    super.initState();
    widget.focusNode.addListener(_onFocusChange);
    _focused = widget.focusNode.hasFocus;
  }

  @override
  void didUpdateWidget(covariant MaidAgentComposer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.focusNode != widget.focusNode) {
      oldWidget.focusNode.removeListener(_onFocusChange);
      widget.focusNode.addListener(_onFocusChange);
      _focused = widget.focusNode.hasFocus;
    }
  }

  @override
  void dispose() {
    widget.focusNode.removeListener(_onFocusChange);
    super.dispose();
  }

  void _onFocusChange() {
    if (!mounted) return;
    setState(() => _focused = widget.focusNode.hasFocus);
  }

  List<MaidAgentSlashCommand> get _matchingCommands {
    final text = widget.controller.text;
    if (!text.startsWith('/') || text.contains(' ') || text.contains('\n')) {
      return const [];
    }
    final q = text.toLowerCase();
    return [
      for (final cmd in maidAgentSlashCommands)
        if (cmd.name.startsWith(q)) cmd,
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

  Future<void> _pasteFile() async {
    final data = await Clipboard.getData(Clipboard.kTextPlain);
    final text = data?.text;
    if (text == null || text.isEmpty) return;
    widget.onPasteFile(text);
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
          widget.sessionStatus == MaidAgentStatus.running &&
          widget.onQueuePrompt != null &&
          widget.controller.text.trim().isNotEmpty) {
        final text = widget.controller.text.trim();
        widget.controller.clear();
        _recall.reset();
        widget.onChanged('');
        widget.onQueuePrompt!(text);
        return KeyEventResult.handled;
      }
      _recall.reset();
      widget.onSend();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _openModelPicker() async {
    final kind = widget.agentKind;
    if (kind == null) return;
    final picked = await showMaidAgentModelPickerDialog(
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
    final isRunning = widget.sessionStatus == MaidAgentStatus.running;
    final hasInput = widget.controller.text.trim().isNotEmpty;
    final caps = widget.capabilities;
    final efforts = caps?.effortsForModel(widget.model) ?? const <String>[];
    final showStructuredControls =
        widget.enabled && widget.isStructured && widget.agentKind != null;
    final showStatusStrip =
        !_expanded &&
        (showStructuredControls ||
            widget.probingCapabilities ||
            widget.sessionStatus != MaidAgentStatus.unknown ||
            widget.hasDiffChanges);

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
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.sm,
          MaidKitSpace.xs,
          MaidKitSpace.sm,
          MaidKitSpace.sm,
        ),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 760),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (widget.queuedPrompts.isNotEmpty) _buildQueueTrack(context),
                if (commands.isNotEmpty) _buildSlashMenu(context, commands),
                if (suggestions.isNotEmpty)
                  _buildSuggestionsMenu(context, suggestions),
                AnimatedContainer(
                  duration: const Duration(milliseconds: 140),
                  decoration: BoxDecoration(
                    color: _dragging
                        ? scheme.primaryContainer.withValues(alpha: 0.35)
                        : scheme.surfaceContainerHigh,
                    borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                    border: _dragging || _focused
                        ? Border.all(
                            color: scheme.primary.withValues(alpha: 0.6),
                          )
                        : null,
                  ),
                  padding: const EdgeInsets.symmetric(
                    vertical: 4,
                    horizontal: 6,
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      // 1. Compact status, model & reasoning effort strip inside composer
                      AnimatedSwitcher(
                        duration: const Duration(milliseconds: 180),
                        switchInCurve: Curves.easeOutCubic,
                        switchOutCurve: Curves.easeInCubic,
                        transitionBuilder: (child, animation) => SizeTransition(
                          sizeFactor: animation,
                          alignment: Alignment.topCenter,
                          child: FadeTransition(
                            opacity: animation,
                            child: child,
                          ),
                        ),
                        child: showStatusStrip
                            ? _buildCompactStatusStrip(
                                context,
                                showStructuredControls: showStructuredControls,
                                efforts: efforts,
                              )
                            : const SizedBox.shrink(
                                key: ValueKey('composer-status-none'),
                              ),
                      ),

                      // 2. Pending attachments inside composer
                      if (widget.attachments.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.fromLTRB(
                            MaidKitSpace.xs,
                            MaidKitSpace.xs,
                            MaidKitSpace.xs,
                            MaidKitSpace.xs,
                          ),
                          child: Wrap(
                            spacing: MaidKitSpace.xs,
                            runSpacing: MaidKitSpace.xs,
                            children: [
                              for (final (name, path) in widget.attachments)
                                InputChip(
                                  visualDensity: VisualDensity.compact,
                                  avatar: const Icon(
                                    Symbols.description,
                                    size: 15,
                                  ),
                                  label: Text(
                                    name,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                  onPressed: () =>
                                      widget.onPreviewAttachment(path),
                                  onDeleted: () =>
                                      widget.onRemoveAttachment(path),
                                ),
                            ],
                          ),
                        ),

                      // 3. Main input row: + toggle | borderless TextField | queue/stop/send
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.end,
                        children: [
                          IconButton(
                            tooltip: _expanded
                                ? 'agentHostClose'.tr()
                                : 'agentHostComposerMore'.tr(),
                            visualDensity: VisualDensity.compact,
                            onPressed: widget.enabled
                                ? () => setState(() => _expanded = !_expanded)
                                : null,
                            icon: AnimatedSwitcher(
                              duration: const Duration(milliseconds: 180),
                              transitionBuilder: (child, animation) =>
                                  FadeTransition(
                                    opacity: animation,
                                    child: child,
                                  ),
                              child: _expanded
                                  ? const Icon(
                                      Symbols.close,
                                      key: ValueKey('composer-close'),
                                      size: 19,
                                    )
                                  : const Icon(
                                      Symbols.add,
                                      key: ValueKey('composer-add'),
                                      size: 19,
                                    ),
                            ),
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
                                decoration: InputDecoration(
                                  isDense: true,
                                  hintText: 'agentHostInputHint'.tr(),
                                  hintStyle: theme.textTheme.bodyMedium
                                      ?.copyWith(
                                        color: scheme.onSurfaceVariant
                                            .withValues(alpha: 0.75),
                                      ),
                                  filled: false,
                                  contentPadding: const EdgeInsets.symmetric(
                                    horizontal: MaidKitSpace.xs,
                                    vertical: 10,
                                  ),
                                  border: InputBorder.none,
                                  enabledBorder: InputBorder.none,
                                  focusedBorder: InputBorder.none,
                                ),
                                onChanged: (value) {
                                  setState(() => _commandIndex = 0);
                                  widget.onChanged(value);
                                },
                              ),
                            ),
                          ),
                          if (widget.enabled &&
                              isRunning &&
                              hasInput &&
                              widget.onQueuePrompt != null)
                            IconButton(
                              tooltip: 'agentHostQueueTooltip'.tr(),
                              visualDensity: VisualDensity.compact,
                              color: scheme.primary,
                              onPressed: () {
                                final text = widget.controller.text.trim();
                                if (text.isEmpty) return;
                                widget.controller.clear();
                                _recall.reset();
                                widget.onChanged('');
                                widget.onQueuePrompt!(text);
                              },
                              icon: const Icon(Symbols.playlist_add, size: 19),
                            ),
                          AnimatedSwitcher(
                            duration: const Duration(milliseconds: 160),
                            transitionBuilder: (child, animation) =>
                                ScaleTransition(scale: animation, child: child),
                            child: widget.enabled && isRunning && !hasInput
                                ? IconButton(
                                    key: const ValueKey('composer-stop-btn'),
                                    tooltip: 'agentHostInterrupt'.tr(),
                                    visualDensity: VisualDensity.compact,
                                    color: scheme.error,
                                    onPressed: () => widget.onKey('C-c'),
                                    icon: const Icon(
                                      Symbols.stop_circle_rounded,
                                      size: 20,
                                    ),
                                  )
                                : IconButton(
                                    key: const ValueKey('composer-send-btn'),
                                    tooltip: 'agentHostSend'.tr(),
                                    visualDensity: VisualDensity.compact,
                                    color: scheme.primary,
                                    onPressed:
                                        widget.enabled &&
                                            !widget.sending &&
                                            hasInput
                                        ? () {
                                            _recall.reset();
                                            widget.onSend();
                                          }
                                        : null,
                                    icon: widget.sending
                                        ? const SizedBox(
                                            width: 16,
                                            height: 16,
                                            child: CircularProgressIndicator(
                                              strokeWidth: 2,
                                            ),
                                          )
                                        : const Icon(
                                            Symbols.send_rounded,
                                            size: 19,
                                          ),
                                  ),
                          ),
                        ],
                      ),

                      // 4. Expandable drawer inside composer (actions + live model/effort/permission)
                      AnimatedSwitcher(
                        duration: const Duration(milliseconds: 200),
                        switchInCurve: Curves.easeOutCubic,
                        switchOutCurve: Curves.easeInCubic,
                        transitionBuilder: (child, animation) =>
                            SlideTransition(
                              position: Tween<Offset>(
                                begin: const Offset(0, 0.08),
                                end: Offset.zero,
                              ).animate(animation),
                              child: FadeTransition(
                                opacity: animation,
                                child: SizeTransition(
                                  sizeFactor: animation,
                                  alignment: Alignment.topCenter,
                                  child: child,
                                ),
                              ),
                            ),
                        child: _expanded && widget.enabled
                            ? _buildExpandedDrawer(
                                context,
                                showStructuredControls: showStructuredControls,
                                efforts: efforts,
                              )
                            : const SizedBox.shrink(
                                key: ValueKey('composer-collapsed'),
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
    );
  }

  Widget _buildSuggestionsMenu(
    BuildContext context,
    List<MaidAgentFileEntry> suggestions,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      margin: const EdgeInsets.only(bottom: MaidKitSpace.xs),
      constraints: const BoxConstraints(maxHeight: 220),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: ListView.builder(
        shrinkWrap: true,
        padding: const EdgeInsets.symmetric(vertical: 4),
        itemCount: suggestions.length,
        itemBuilder: (context, index) {
          final entry = suggestions[index];
          final selected = index == widget.suggestionIndex;
          return ListTile(
            dense: true,
            visualDensity: VisualDensity.compact,
            selected: selected,
            selectedTileColor: scheme.primaryContainer.withValues(alpha: 0.4),
            leading: Icon(
              entry.isDir ? Symbols.folder : Symbols.description,
              size: 16,
            ),
            title: Text(
              entry.path,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodySmall,
            ),
            onTap: () => widget.onAcceptSuggestion(entry),
          );
        },
      ),
    );
  }

  Widget _buildCompactStatusStrip(
    BuildContext context, {
    required bool showStructuredControls,
    required List<String> efforts,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final statusColor = _composerStatusColor(widget.sessionStatus, scheme);

    return Padding(
      key: ValueKey(
        'status-${widget.sessionStatus.name}-${widget.model}-${widget.reasoningEffort}-${widget.probingCapabilities}-${widget.hasDiffChanges}',
      ),
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.sm,
        MaidKitSpace.xs,
        MaidKitSpace.sm,
        2,
      ),
      child: Row(
        children: [
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  // Live status / waking indicator
                  if (widget.probingCapabilities) ...[
                    const SizedBox(
                      width: 10,
                      height: 10,
                      child: CircularProgressIndicator(strokeWidth: 1.5),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      'agentHostLoadingModels'.tr(),
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontSize: 11,
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                  ] else if (widget.sessionStatus !=
                      MaidAgentStatus.unknown) ...[
                    Container(
                      width: 6,
                      height: 6,
                      decoration: BoxDecoration(
                        color: statusColor,
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      _composerStatusLabel(widget.sessionStatus),
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                        color: statusColor,
                      ),
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                  ],

                  // Model pill (click to switch model)
                  if (showStructuredControls) ...[
                    _InlineStatusPill(
                      icon: Symbols.neurology,
                      label: _shortModelLabel(),
                      onTap: _openModelPicker,
                    ),
                    const SizedBox(width: MaidKitSpace.xs),
                  ],

                  // Reasoning effort pill (click to open drawer)
                  if (showStructuredControls && efforts.isNotEmpty) ...[
                    _InlineStatusPill(
                      icon: Symbols.psychology_rounded,
                      label:
                          widget.reasoningEffort ??
                          'agentHostEffortDefault'.tr(),
                      tinted: widget.reasoningEffort != null,
                      onTap: () => setState(() => _expanded = true),
                    ),
                    const SizedBox(width: MaidKitSpace.xs),
                  ],

                  // Non-standard permission badge
                  if (showStructuredControls &&
                      widget.permissionMode !=
                          MaidAgentPermissionMode.standard) ...[
                    _InlineStatusPill(
                      icon: Symbols.shield,
                      label: _permLabel(widget.permissionMode),
                      onTap: () => setState(() => _expanded = true),
                    ),
                    const SizedBox(width: MaidKitSpace.xs),
                  ],

                  // Quick approve / deny when agent is waiting for input
                  if (widget.enabled &&
                      widget.sessionStatus == MaidAgentStatus.waiting) ...[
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
                ],
              ),
            ),
          ),
          if (widget.hasDiffChanges && widget.onOpenChanges != null)
            _ComposerDiffStatPill(
              additions: widget.diffAdditions,
              deletions: widget.diffDeletions,
              onTap: widget.onOpenChanges!,
            ),
        ],
      ),
    );
  }

  Widget _buildExpandedDrawer(
    BuildContext context, {
    required bool showStructuredControls,
    required List<String> efforts,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      key: const ValueKey('composer-expanded'),
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.xs,
        MaidKitSpace.xs,
        MaidKitSpace.xs,
        MaidKitSpace.xs,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          const SizedBox(height: MaidKitSpace.xs),

          // Action tiles row (Solian Thoughts style)
          Row(
            children: [
              Expanded(
                child: _ComposerActionTile(
                  icon: Symbols.attach_file,
                  label: 'agentHostUpload'.tr(),
                  onTap: () {
                    setState(() => _expanded = false);
                    _pickFiles();
                  },
                ),
              ),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: _ComposerActionTile(
                  icon: Symbols.content_paste_go,
                  label: 'agentHostPasteFile'.tr(),
                  onTap: () {
                    setState(() => _expanded = false);
                    _pasteFile();
                  },
                ),
              ),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: _ComposerActionTile(
                  icon: Symbols.keyboard,
                  label: 'agentHostKeyDeck'.tr(),
                  active: _showKeys,
                  onTap: () => setState(() => _showKeys = !_showKeys),
                ),
              ),
            ],
          ),

          if (showStructuredControls) ...[
            const SizedBox(height: MaidKitSpace.sm),
            // Model selector + refresh row
            Row(
              children: [
                Expanded(
                  child: _ComposerActionTile(
                    icon: Symbols.neurology,
                    label:
                        '${'agentHostSelectModel'.tr()}: ${_shortModelLabel()}',
                    onTap: _openModelPicker,
                  ),
                ),
                const SizedBox(width: MaidKitSpace.xs),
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
                          child: CircularProgressIndicator(strokeWidth: 1.6),
                        )
                      : const Icon(Symbols.refresh, size: 17),
                ),
              ],
            ),

            // Live reasoning effort control (actual probed efforts)
            if (efforts.isNotEmpty) ...[
              const SizedBox(height: MaidKitSpace.sm),
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    Icon(
                      Symbols.psychology_rounded,
                      size: 14,
                      color: scheme.onSurfaceVariant,
                    ),
                    const SizedBox(width: 6),
                    Text(
                      'agentHostReasoningEffort'.tr(),
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                    _DrawerOptionPill(
                      label: 'agentHostEffortDefault'.tr(),
                      selected: widget.reasoningEffort == null,
                      onTap: () => widget.onReasoningEffortChanged?.call(null),
                    ),
                    for (final effort in efforts)
                      _DrawerOptionPill(
                        label: effort,
                        selected: widget.reasoningEffort == effort,
                        onTap: () =>
                            widget.onReasoningEffortChanged?.call(effort),
                      ),
                  ],
                ),
              ),
            ],

            // Permission mode control
            const SizedBox(height: MaidKitSpace.xs),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  Icon(
                    Symbols.shield,
                    size: 14,
                    color: scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: 6),
                  Text(
                    'agentHostPermissionMode'.tr(),
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(width: MaidKitSpace.sm),
                  for (final mode in MaidAgentPermissionMode.values)
                    _DrawerOptionPill(
                      label: _permLabel(mode),
                      selected: widget.permissionMode == mode,
                      onTap: () => widget.onPermissionModeChanged?.call(mode),
                    ),
                ],
              ),
            ),
          ],

          if (_showKeys) ...[
            const SizedBox(height: MaidKitSpace.sm),
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  _KeyButton(label: 'Esc', onTap: () => widget.onKey('Escape')),
                  _KeyButton(label: 'Tab', onTap: () => widget.onKey('Tab')),
                  _KeyButton(label: '⇧Tab', onTap: () => widget.onKey('BTab')),
                  _KeyButton(label: '↑', onTap: () => widget.onKey('Up')),
                  _KeyButton(label: '↓', onTap: () => widget.onKey('Down')),
                  _KeyButton(label: '←', onTap: () => widget.onKey('Left')),
                  _KeyButton(label: '→', onTap: () => widget.onKey('Right')),
                  _KeyButton(label: '^C', onTap: () => widget.onKey('C-c')),
                  _KeyButton(label: '^D', onTap: () => widget.onKey('C-d')),
                  _KeyButton(label: '⏎', onTap: () => widget.onKey('Enter')),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildSlashMenu(
    BuildContext context,
    List<MaidAgentSlashCommand> commands,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      margin: const EdgeInsets.only(bottom: MaidKitSpace.xs),
      constraints: const BoxConstraints(maxHeight: 200),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: ListView.builder(
        shrinkWrap: true,
        padding: const EdgeInsets.symmetric(vertical: 4),
        itemCount: commands.length,
        itemBuilder: (context, index) {
          final cmd = commands[index];
          final selected = index == _commandIndex.clamp(0, commands.length - 1);
          return ListTile(
            dense: true,
            visualDensity: VisualDensity.compact,
            selected: selected,
            selectedTileColor: scheme.primaryContainer.withValues(alpha: 0.4),
            leading: Text(
              cmd.name,
              style: theme.textTheme.labelMedium?.copyWith(
                fontFamily: MaidKitFonts.mono,
                fontWeight: FontWeight.w600,
                color: scheme.primary,
              ),
            ),
            title: Text(
              cmd.description,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            onTap: () => _acceptSlashCommand(cmd),
          );
        },
      ),
    );
  }

  Widget _buildQueueTrack(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      margin: const EdgeInsets.only(bottom: MaidKitSpace.xs),
      constraints: const BoxConstraints(maxHeight: 140),
      decoration: BoxDecoration(
        color: scheme.surfaceContainer,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: ListView.separated(
        shrinkWrap: true,
        padding: const EdgeInsets.symmetric(
          horizontal: MaidKitSpace.sm,
          vertical: MaidKitSpace.xs,
        ),
        itemCount: widget.queuedPrompts.length,
        separatorBuilder: (_, _) => const SizedBox(height: 2),
        itemBuilder: (context, index) {
          final item = widget.queuedPrompts[index];
          return Row(
            children: [
              Icon(
                Symbols.schedule_send,
                size: 14,
                color: scheme.onSurfaceVariant,
              ),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: Text(
                  item.text,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall,
                ),
              ),
              if (widget.onSendQueuedNow != null)
                IconButton(
                  tooltip: 'agentHostQueueSendNow'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 24,
                    height: 24,
                  ),
                  onPressed: () => widget.onSendQueuedNow!(item.id),
                  icon: const Icon(Symbols.arrow_upward, size: 14),
                ),
              if (widget.onEditQueued != null)
                IconButton(
                  tooltip: 'agentHostQueueEdit'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 24,
                    height: 24,
                  ),
                  onPressed: () => widget.onEditQueued!(item.id),
                  icon: const Icon(Symbols.edit, size: 14),
                ),
              if (widget.onCancelQueued != null)
                IconButton(
                  tooltip: 'agentHostRemove'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 24,
                    height: 24,
                  ),
                  onPressed: () => widget.onCancelQueued!(item.id),
                  icon: const Icon(Symbols.close, size: 14),
                ),
            ],
          );
        },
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
    final addedColor = theme.brightness == Brightness.dark
        ? const Color(0xFF81C784)
        : const Color(0xFF2E7D32);
    return Padding(
      padding: const EdgeInsets.only(left: MaidKitSpace.xs),
      child: Tooltip(
        message: 'agentHostTabChanges'.tr(),
        child: InkWell(
          borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          onTap: onTap,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
            decoration: BoxDecoration(
              color: scheme.surfaceContainerHigh,
              borderRadius: BorderRadius.circular(MaidKitRadius.xs),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(
                  Symbols.difference,
                  size: 13,
                  color: scheme.onSurfaceVariant,
                ),
                const SizedBox(width: 4),
                Text(
                  '+$additions',
                  style: theme.textTheme.labelSmall?.copyWith(
                    fontFamily: MaidKitFonts.mono,
                    color: addedColor,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(width: 3),
                Text(
                  '-$deletions',
                  style: theme.textTheme.labelSmall?.copyWith(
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
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: accent
                ? scheme.primaryContainer
                : scheme.surfaceContainerHighest.withValues(alpha: 0.6),
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          ),
          child: Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              fontFamily: MaidKitFonts.mono,
              color: accent ? scheme.onPrimaryContainer : null,
              fontWeight: accent ? FontWeight.w600 : null,
            ),
          ),
        ),
      ),
    );
  }
}

class _InlineStatusPill extends StatelessWidget {
  const _InlineStatusPill({
    required this.icon,
    required this.label,
    required this.onTap,
    this.tinted = false,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool tinted;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bg = tinted
        ? scheme.primaryContainer.withValues(alpha: 0.65)
        : scheme.surfaceContainerHighest.withValues(alpha: 0.65);
    final fg = tinted ? scheme.onPrimaryContainer : scheme.onSurfaceVariant;
    return InkWell(
      borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
        decoration: BoxDecoration(
          color: bg,
          borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 12, color: fg),
            const SizedBox(width: 4),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 160),
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.labelSmall?.copyWith(
                  fontSize: 11,
                  fontWeight: tinted ? FontWeight.w600 : FontWeight.w500,
                  color: fg,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ComposerActionTile extends StatelessWidget {
  const _ComposerActionTile({
    required this.icon,
    required this.label,
    required this.onTap,
    this.active = false,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;
  final bool active;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bg = active
        ? scheme.primaryContainer.withValues(alpha: 0.5)
        : scheme.surfaceContainerHighest.withValues(alpha: 0.5);
    final fg = active ? scheme.primary : scheme.onSurface;
    return Material(
      color: bg,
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
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(icon, size: 15, color: fg),
              const SizedBox(width: 6),
              Flexible(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: fg,
                    fontWeight: active ? FontWeight.w600 : null,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _DrawerOptionPill extends StatelessWidget {
  const _DrawerOptionPill({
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
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.xs),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: selected
                ? scheme.primaryContainer.withValues(alpha: 0.7)
                : scheme.surfaceContainerHighest.withValues(alpha: 0.5),
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          ),
          child: Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              fontWeight: selected ? FontWeight.w600 : null,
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

Color _composerStatusColor(MaidAgentStatus status, ColorScheme scheme) =>
    switch (status) {
      MaidAgentStatus.running => scheme.primary,
      MaidAgentStatus.waiting => const Color(0xFFE6A23C),
      MaidAgentStatus.idle => scheme.tertiary,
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
