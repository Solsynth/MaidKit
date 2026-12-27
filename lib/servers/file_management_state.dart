import 'dart:async';

import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

enum FileClipboardMode { copy, cut }

class FileClipboardEntry {
  const FileClipboardEntry({
    required this.serverId,
    required this.serverName,
    required this.path,
    required this.name,
    required this.isDirectory,
    this.isSymbolicLink = false,
    this.size,
  });

  final int serverId;
  final String serverName;
  final String path;
  final String name;
  final bool isDirectory;
  final bool isSymbolicLink;
  final int? size;
}

class FileClipboard {
  const FileClipboard({required this.mode, required this.entries});

  final FileClipboardMode mode;
  final List<FileClipboardEntry> entries;

  bool get isEmpty => entries.isEmpty;
  bool get isNotEmpty => entries.isNotEmpty;
}

/// Shared file clipboard across all file management tabs, split panes, and the
/// workspace sidebar.
final fileClipboardProvider =
    NotifierProvider<FileClipboardNotifier, FileClipboard?>(
      FileClipboardNotifier.new,
    );

class FileClipboardNotifier extends Notifier<FileClipboard?> {
  @override
  FileClipboard? build() => null;

  void setClipboard(FileClipboardMode mode, List<FileClipboardEntry> entries) {
    if (entries.isEmpty) return;
    state = FileClipboard(mode: mode, entries: List.unmodifiable(entries));
  }

  void clear() {
    state = null;
  }

  void removeEntries(int serverId, Set<String> paths) {
    final current = state;
    if (current == null || paths.isEmpty) return;
    final remaining = current.entries
        .where(
          (entry) => entry.serverId != serverId || !paths.contains(entry.path),
        )
        .toList(growable: false);
    if (remaining.length == current.entries.length) return;
    state = remaining.isEmpty
        ? null
        : FileClipboard(mode: current.mode, entries: remaining);
  }
}

/// Payload carried when dragging one or more remote file entries across panes,
/// tabs, folders, or the workspace sidebar.
class FileDragData {
  const FileDragData({
    required this.sourceServerId,
    required this.sourceServerName,
    required this.sourceDirectory,
    required this.sourceInstanceId,
    required this.entries,
  });

  final int sourceServerId;
  final String sourceServerName;
  final String sourceDirectory;
  final String sourceInstanceId;
  final List<FileClipboardEntry> entries;
}

/// Broadcast whenever a file operation mutates one or more remote directories
/// so any mounted file browser (tab, split pane, or sidebar) viewing a touched
/// directory refreshes automatically.
class FileDirectoryChange {
  const FileDirectoryChange({required this.version, required this.touched});

  final int version;
  final Set<({int serverId, String directory})> touched;

  bool touches(int serverId, String directory) =>
      touched.contains((serverId: serverId, directory: directory));
}

final fileDirectoryChangeProvider =
    NotifierProvider<FileDirectoryChangeNotifier, FileDirectoryChange?>(
      FileDirectoryChangeNotifier.new,
    );

class FileDirectoryChangeNotifier extends Notifier<FileDirectoryChange?> {
  var _version = 0;

  @override
  FileDirectoryChange? build() => null;

  void notifyTouched(Iterable<({int serverId, String directory})> locations) {
    final set = locations.toSet();
    if (set.isEmpty) return;
    state = FileDirectoryChange(version: ++_version, touched: set);
  }
}

/// Spring-loaded hover target for [FileDragData]: hovering a dragged file over
/// an inactive workspace tab or collapsed sidebar toggle activates it after a
/// short delay so the user can drop into it without letting go of the drag.
class FileDragHoverSwitch extends StatefulWidget {
  const FileDragHoverSwitch({
    super.key,
    required this.enabled,
    required this.onActivate,
    required this.child,
    this.delay = const Duration(milliseconds: 350),
    this.borderRadius,
  });

  final bool enabled;
  final VoidCallback onActivate;
  final Widget child;
  final Duration delay;
  final BorderRadius? borderRadius;

  @override
  State<FileDragHoverSwitch> createState() => _FileDragHoverSwitchState();
}

class _FileDragHoverSwitchState extends State<FileDragHoverSwitch> {
  Timer? _hoverTimer;

  void _startHover() {
    if (!widget.enabled) return;
    _hoverTimer ??= Timer(widget.delay, () {
      _hoverTimer = null;
      if (mounted && widget.enabled) {
        widget.onActivate();
      }
    });
  }

  void _cancelHover() {
    _hoverTimer?.cancel();
    _hoverTimer = null;
  }

  @override
  void didUpdateWidget(covariant FileDragHoverSwitch oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.enabled) {
      _cancelHover();
    }
  }

  @override
  void dispose() {
    _cancelHover();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DragTarget<FileDragData>(
      onWillAcceptWithDetails: (_) {
        if (!widget.enabled) return false;
        _startHover();
        return true;
      },
      onLeave: (_) => _cancelHover(),
      onAcceptWithDetails: (_) {
        _cancelHover();
        if (widget.enabled) widget.onActivate();
      },
      builder: (context, candidate, rejected) {
        if (candidate.isEmpty) return widget.child;
        return DecoratedBox(
          decoration: BoxDecoration(
            color: scheme.primary.withValues(alpha: 0.14),
            borderRadius:
                widget.borderRadius ?? BorderRadius.circular(MaidKitRadius.sm),
          ),
          child: widget.child,
        );
      },
    );
  }
}
