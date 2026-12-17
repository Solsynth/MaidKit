import 'dart:io';

import 'package:desktop_drop/desktop_drop.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidagent_models.dart';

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

  @override
  State<MaidAgentComposer> createState() => _MaidAgentComposerState();
}

class _MaidAgentComposerState extends State<MaidAgentComposer> {
  var _dragging = false;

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
    if (key == LogicalKeyboardKey.enter && !shift) {
      widget.onSend();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final suggestions = widget.suggestions;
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
        duration: const Duration(milliseconds: 120),
        decoration: BoxDecoration(
          color: _dragging
              ? scheme.primaryContainer.withValues(alpha: 0.45)
              : Colors.transparent,
          borderRadius: BorderRadius.circular(MaidKitRadius.md),
          border: _dragging ? Border.all(color: scheme.primary) : null,
        ),
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.sm,
          MaidKitSpace.xs,
          MaidKitSpace.sm,
          MaidKitSpace.sm,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (widget.attachments.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: MaidKitSpace.xs),
                child: Wrap(
                  spacing: MaidKitSpace.xs,
                  runSpacing: MaidKitSpace.xs,
                  children: [
                    for (final (name, path) in widget.attachments)
                      InputChip(
                        visualDensity: VisualDensity.compact,
                        avatar: const Icon(Symbols.description, size: 16),
                        label: Text(
                          name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        onPressed: () => widget.onPreviewAttachment(path),
                        onDeleted: () => widget.onRemoveAttachment(path),
                      ),
                  ],
                ),
              ),
            if (suggestions.isNotEmpty)
              Container(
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
                      selectedTileColor: scheme.primaryContainer.withValues(
                        alpha: 0.4,
                      ),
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
              ),
            Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                IconButton(
                  tooltip: 'agentHostUpload'.tr(),
                  onPressed: widget.enabled ? _pickFiles : null,
                  icon: const Icon(Symbols.attach_file, size: 20),
                ),
                IconButton(
                  tooltip: 'agentHostPasteFile'.tr(),
                  onPressed: widget.enabled ? _pasteFile : null,
                  icon: const Icon(Symbols.content_paste_go, size: 20),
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
                      decoration: InputDecoration(
                        isDense: true,
                        hintText: 'agentHostInputHint'.tr(),
                        filled: true,
                        fillColor: scheme.surfaceContainerHigh.withValues(
                          alpha: 0.7,
                        ),
                        contentPadding: const EdgeInsets.symmetric(
                          horizontal: MaidKitSpace.md,
                          vertical: MaidKitSpace.sm,
                        ),
                        border: const OutlineInputBorder(
                          borderRadius: MaidKitRadius.inputRadius,
                          borderSide: BorderSide.none,
                        ),
                        enabledBorder: const OutlineInputBorder(
                          borderRadius: MaidKitRadius.inputRadius,
                          borderSide: BorderSide.none,
                        ),
                        focusedBorder: const OutlineInputBorder(
                          borderRadius: MaidKitRadius.inputRadius,
                          borderSide: BorderSide.none,
                        ),
                      ),
                      onChanged: widget.onChanged,
                    ),
                  ),
                ),
                const SizedBox(width: MaidKitSpace.xs),
                IconButton.filled(
                  tooltip: 'agentHostSend'.tr(),
                  onPressed:
                      widget.enabled &&
                          !widget.sending &&
                          widget.controller.text.trim().isNotEmpty
                      ? widget.onSend
                      : null,
                  icon: widget.sending
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Symbols.send, size: 18),
                ),
              ],
            ),
            const SizedBox(height: MaidKitSpace.xs),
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
        ),
      ),
    );
  }
}

class _KeyButton extends StatelessWidget {
  const _KeyButton({required this.label, required this.onTap});
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.xs),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: theme.colorScheme.surfaceContainerHigh,
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          ),
          child: Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              fontFamily: MaidKitFonts.mono,
            ),
          ),
        ),
      ),
    );
  }
}
