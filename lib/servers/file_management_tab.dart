import 'dart:async';
import 'dart:typed_data';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:archive/archive_io.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:desktop_drop/desktop_drop.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:file_saver/file_saver.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/foundation.dart' show kIsWeb, visibleForTesting;
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:super_context_menu/super_context_menu.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/platform/platform_support.dart'
    show isDesktopPlatform, platformPathSeparator;
import 'package:maid_kit/shared/presentation/app_context_menu.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/shared/presentation/task_progress.dart';
import 'package:maid_kit/theme.dart';

import 'external_file_sync_service.dart';
import 'file_editor_tab.dart';
import 'file_management_state.dart';
import 'remote_file_client_resolver.dart';
import 'remote_file_system.dart';
import 'remote_transfer.dart';
import 'server_connection_actions.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'terminal_tabs_provider.dart';
import 'transfer_conflict_preferences.dart';
import 'upload_tree.dart';

enum _FileSide { left, remote }

enum _ArchiveFormat { zip, tarGzip }

enum _FileSortColumn { name, size, modified }

/// Fixed row height of the file lists, laid out explicitly by [_FileRow] so
/// virtualized scrolling (`itemExtent`) and keyboard navigation stay O(1).
const double _kFileRowExtent = 34.0;

/// A compact toolbar icon button for pane headers, sized for desktop pointer.
Widget _paneIconButton({
  required String tooltip,
  required IconData icon,
  required VoidCallback? onPressed,
  bool active = false,
}) => Builder(
  builder: (context) {
    final scheme = Theme.of(context).colorScheme;
    return IconButton(
      tooltip: tooltip,
      onPressed: onPressed,
      visualDensity: VisualDensity.compact,
      padding: EdgeInsets.zero,
      constraints: const BoxConstraints(minWidth: 30, minHeight: 30),
      style: IconButton.styleFrom(
        minimumSize: const Size(30, 30),
        fixedSize: const Size(30, 30),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        padding: EdgeInsets.zero,
        backgroundColor: active
            ? scheme.secondaryContainer.withValues(alpha: 0.7)
            : null,
        foregroundColor: active ? scheme.onSecondaryContainer : null,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        ),
      ),
      icon: Icon(icon, size: 17),
    );
  },
);

/// Per-conflict choice when the transfer conflict mode is [ask].
enum _TransferConflictChoice { overwrite, keepBoth, skip }

/// Conflict mode used by drag-and-drop uploads. A drop is an explicit,
/// one-off action, so it always offers the overwrite choice instead of
/// silently renaming or overwriting the way the saved transfer mode would.
const TransferConflictMode _kDropConflictMode = TransferConflictMode.ask;

class FileManagementTabView extends ConsumerStatefulWidget {
  const FileManagementTabView({
    required this.tab,
    this.requestedPath,
    this.requestedPathVersion,
    this.onUserRemoteNavigation,
    @visibleForTesting this.fileClientFactory,
    super.key,
  });

  final FileManagementTab tab;

  /// Optional external directory navigation request (e.g. when a terminal's
  /// context menu opens the workspace sidebar at its current working directory).
  final String? requestedPath;

  /// Monotonically increasing version paired with [requestedPath] so repeating
  /// a request for the same directory still navigates back to it.
  final int? requestedPathVersion;

  /// Called when the user navigates the primary remote pane themselves
  /// (opening a folder, path bar, history, favorites or keyboard open), so a
  /// host such as the workspace sidebar can stop auto-following a terminal's
  /// working directory. Programmatic [requestedPath] navigation does not call
  /// it.
  final VoidCallback? onUserRemoteNavigation;

  /// Optional test hook to supply a fake [RemoteFileClient] without an SSH
  /// socket.
  @visibleForTesting
  final Future<RemoteFileClient> Function(int serverId)? fileClientFactory;

  @override
  ConsumerState<FileManagementTabView> createState() =>
      _FileManagementTabViewState();
}

class _FileManagementTabViewState extends ConsumerState<FileManagementTabView> {
  var _remotePath = '.';
  List<String> _favoritePaths = [];
  List<SftpName> _remoteEntries = const [];
  var _loadingRemote = true;
  String? _remoteError;

  /// The app-wide task queue this tab submits transfers to.
  ///
  /// Captured in `initState` because `ref` cannot be read in `dispose`, and
  /// closing a tab always cancels the transfers it still owns. The queue
  /// outlives the tab, but the work it runs — SSH file handles, this tab's
  /// directory state — belongs to the tab.
  late final TaskProgressNotifier _tasks;

  /// Ids of the transfers this tab has queued.
  final _transferIds = <String>{};
  var _draggingFiles = false;
  _FileSide? _dropTargetSide;
  Future<RemoteFileClient>? _fileClient;
  SSHClient? _fileClientOwner;
  Future<RemoteFileClient>? _leftFileClient;
  SSHClient? _leftFileClientOwner;
  final _otherFileClients = <int, Future<RemoteFileClient>>{};
  final _otherFileClientOwners = <int, SSHClient?>{};
  int? _leftServerId;
  var _leftRemotePath = '.';
  List<SftpName> _leftRemoteEntries = const [];
  final _leftRemoteSymlinkPaths = <String>{};
  var _loadingLeftRemote = false;
  String? _leftRemoteError;
  final _remoteSymlinkPaths = <String>{};
  late final TextEditingController _leftRemotePathController;
  late final FocusNode _leftRemotePathFocusNode;
  late final TextEditingController _remotePathController;
  late final FocusNode _remotePathFocusNode;
  late final FocusNode _shortcutFocusNode;
  final ScrollController _leftRemoteListController = ScrollController();
  final ScrollController _rightRemoteListController = ScrollController();

  Set<String> _selectedLeftPaths = {};
  Set<String> _selectedRemotePaths = {};
  int? _leftAnchorIndex;
  int? _remoteAnchorIndex;
  _FileSide? _focusedSide = _FileSide.remote;

  var _showHiddenLeft = false;
  var _showHiddenRemote = false;
  var _leftSortColumn = _FileSortColumn.name;
  var _leftSortAscending = true;
  var _remoteSortColumn = _FileSortColumn.name;
  var _remoteSortAscending = true;
  var _editingLeftPath = false;
  var _editingRemotePath = false;

  // Memoized displayed lists so clicks/hovers never re-filter or re-sort.
  List<SftpName>? _cachedDisplayedLeft;
  List<SftpName>? _cachedDisplayedRemote;
  int _hiddenLeftCount = 0;
  int _hiddenRemoteCount = 0;

  /// Folder navigation history for the mouse side buttons, one stack per pane.
  final List<String> _leftBackHistory = [];
  final List<String> _leftForwardHistory = [];
  final List<String> _remoteBackHistory = [];
  final List<String> _remoteForwardHistory = [];
  var _leftCollapsed = false;
  var _remoteCollapsed = false;
  var _paneSplitRatio = 0.5;
  double? _paneDragRatio;
  var _leftSearchOpen = false;
  var _rightSearchOpen = false;
  late final TextEditingController _leftSearchController;
  late final TextEditingController _rightSearchController;
  late final FocusNode _leftSearchFocusNode;
  late final FocusNode _rightSearchFocusNode;

  /// Below this width the tab shows only the selected server.
  static const _narrowLayoutBreakpoint = 900.0;
  static const _paneDividerWidth = 1.0;
  static const _paneDividerHitTargetWidth = 32.0;
  static const _minimumPaneWidth = 280.0;
  static const _paneCollapseThreshold = 0.08;

  bool get _isNarrowLayout {
    final width = MediaQuery.sizeOf(context).width;
    return width < _narrowLayoutBreakpoint;
  }

  void _invalidateLeftDisplayCache() {
    _cachedDisplayedLeft = null;
  }

  void _invalidateRemoteDisplayCache() {
    _cachedDisplayedRemote = null;
  }

  List<SftpName> _computeDisplayedEntries({
    required List<SftpName> entries,
    required String query,
    required bool showHidden,
    required _FileSortColumn sortColumn,
    required bool ascending,
    required ValueChanged<int> onHiddenCount,
  }) {
    var hiddenCount = 0;
    final filtered = <SftpName>[];
    final includeHidden = showHidden || query.isNotEmpty;
    for (final entry in entries) {
      final isHidden = _isHiddenFileName(entry.filename);
      if (isHidden) {
        hiddenCount++;
        if (!includeHidden) continue;
      }
      if (query.isNotEmpty && !entry.filename.toLowerCase().contains(query)) {
        continue;
      }
      filtered.add(entry);
    }
    onHiddenCount(hiddenCount);

    filtered.sort((a, b) {
      final dirOrder =
          (b.attr.isDirectory ? 1 : 0) - (a.attr.isDirectory ? 1 : 0);
      if (dirOrder != 0) return dirOrder;
      int cmp;
      switch (sortColumn) {
        case _FileSortColumn.name:
          cmp = a.filename.toLowerCase().compareTo(b.filename.toLowerCase());
        case _FileSortColumn.size:
          cmp = (a.attr.size ?? -1).compareTo(b.attr.size ?? -1);
          if (cmp == 0) {
            cmp = a.filename.toLowerCase().compareTo(b.filename.toLowerCase());
          }
        case _FileSortColumn.modified:
          cmp = (a.attr.modifyTime ?? 0).compareTo(b.attr.modifyTime ?? 0);
          if (cmp == 0) {
            cmp = a.filename.toLowerCase().compareTo(b.filename.toLowerCase());
          }
      }
      return ascending ? cmp : -cmp;
    });
    return filtered;
  }

  List<SftpName> get _displayedLeftRemoteEntries =>
      _cachedDisplayedLeft ??= _computeDisplayedEntries(
        entries: _leftRemoteEntries,
        query: _leftSearchController.text.trim().toLowerCase(),
        showHidden: _showHiddenLeft,
        sortColumn: _leftSortColumn,
        ascending: _leftSortAscending,
        onHiddenCount: (count) => _hiddenLeftCount = count,
      );

  List<SftpName> get _displayedRemoteEntries =>
      _cachedDisplayedRemote ??= _computeDisplayedEntries(
        entries: _remoteEntries,
        query: _rightSearchController.text.trim().toLowerCase(),
        showHidden: _showHiddenRemote,
        sortColumn: _remoteSortColumn,
        ascending: _remoteSortAscending,
        onHiddenCount: (count) => _hiddenRemoteCount = count,
      );

  void _toggleHiddenFiles(_FileSide side) {
    setState(() {
      if (side == _FileSide.left) {
        _showHiddenLeft = !_showHiddenLeft;
        _leftAnchorIndex = null;
        _invalidateLeftDisplayCache();
      } else {
        _showHiddenRemote = !_showHiddenRemote;
        _remoteAnchorIndex = null;
        _invalidateRemoteDisplayCache();
      }
    });
  }

  void _toggleSort(_FileSide side, _FileSortColumn column) {
    setState(() {
      if (side == _FileSide.left) {
        if (_leftSortColumn == column) {
          _leftSortAscending = !_leftSortAscending;
        } else {
          _leftSortColumn = column;
          _leftSortAscending = column == _FileSortColumn.name;
        }
        _leftAnchorIndex = null;
        _invalidateLeftDisplayCache();
      } else {
        if (_remoteSortColumn == column) {
          _remoteSortAscending = !_remoteSortAscending;
        } else {
          _remoteSortColumn = column;
          _remoteSortAscending = column == _FileSortColumn.name;
        }
        _remoteAnchorIndex = null;
        _invalidateRemoteDisplayCache();
      }
    });
  }

  void _beginPathEdit(_FileSide side) {
    final isLeft = side == _FileSide.left;
    final controller = isLeft
        ? _leftRemotePathController
        : _remotePathController;
    final focusNode = isLeft ? _leftRemotePathFocusNode : _remotePathFocusNode;
    final currentPath = isLeft ? _leftRemotePath : _remotePath;
    controller.text = currentPath;
    setState(() {
      _focusedSide = side;
      if (isLeft) {
        _editingLeftPath = true;
      } else {
        _editingRemotePath = true;
      }
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      focusNode.requestFocus();
      controller.selection = TextSelection(
        baseOffset: 0,
        extentOffset: controller.text.length,
      );
    });
  }

  void _endPathEdit(_FileSide side) {
    final isLeft = side == _FileSide.left;
    final editing = isLeft ? _editingLeftPath : _editingRemotePath;
    if (!editing) return;
    setState(() {
      if (isLeft) {
        _editingLeftPath = false;
        _leftRemotePathController.text = _leftRemotePath;
      } else {
        _editingRemotePath = false;
        _remotePathController.text = _remotePath;
      }
    });
  }

  @override
  void initState() {
    super.initState();
    _tasks = ref.read(taskProgressProvider.notifier);
    // The starting path and favorite folders come from the server row, which a
    // browser reads over HTTP too.
    final server = _serverRecord();
    final requested = widget.requestedPath?.trim();
    _remotePath = (requested != null && requested.isNotEmpty)
        ? requested
        : (widget.tab.initialPath ?? server?.fileManagementInitialPath ?? '.');
    _favoritePaths = decodeStringList(server?.fileManagementFavorites);
    _leftRemotePathController = TextEditingController(text: _leftRemotePath);
    _leftRemotePathFocusNode = FocusNode()
      ..addListener(() {
        if (!_leftRemotePathFocusNode.hasFocus && _editingLeftPath && mounted) {
          _endPathEdit(_FileSide.left);
        }
      });
    _remotePathController = TextEditingController(text: _remotePath);
    _remotePathFocusNode = FocusNode()
      ..addListener(() {
        if (!_remotePathFocusNode.hasFocus && _editingRemotePath && mounted) {
          _endPathEdit(_FileSide.remote);
        }
      });
    _shortcutFocusNode = FocusNode(debugLabel: 'file-management-shortcuts');
    _leftSearchController = TextEditingController();
    _rightSearchController = TextEditingController();
    _leftSearchFocusNode = FocusNode(debugLabel: 'file-management-left-search');
    _rightSearchFocusNode = FocusNode(
      debugLabel: 'file-management-right-search',
    );
    _refreshRemote();
  }

  @override
  void didUpdateWidget(covariant FileManagementTabView oldWidget) {
    super.didUpdateWidget(oldWidget);
    final requested = widget.requestedPath?.trim();
    if (requested != null &&
        requested.isNotEmpty &&
        widget.requestedPathVersion != oldWidget.requestedPathVersion) {
      unawaited(_navigateRemote(requested));
    }
  }

  bool get _leftIsRemote => _leftServerId != null;

  /// How transfers resolve destination entries that already exist. Read at
  /// transfer time so setting changes apply to queued work immediately.
  TransferConflictMode get _conflictMode =>
      ref.read(transferConflictModeProvider);

  Future<void> _closeFileClient(Future<RemoteFileClient>? future) async {
    if (future == null) return;
    try {
      final files = await future;
      await files.close();
    } catch (_) {}
  }

  void _releaseLeftFileClient() {
    final previous = _leftFileClient;
    _leftFileClient = null;
    _leftFileClientOwner = null;
    if (previous != null) unawaited(_closeFileClient(previous));
  }

  Future<void> _closeFileSessions() async {
    final sessions = <Future<RemoteFileClient>>[];
    final main = _fileClient;
    final left = _leftFileClient;
    if (main != null) sessions.add(main);
    if (left != null) sessions.add(left);
    sessions.addAll(_otherFileClients.values);
    _fileClient = null;
    _fileClientOwner = null;
    _leftFileClient = null;
    _leftFileClientOwner = null;
    _otherFileClients.clear();
    _otherFileClientOwners.clear();
    await Future.wait(sessions.map(_closeFileClient));
  }

  Future<RemoteFileClient> _leftFiles() {
    final serverId = _leftServerId;
    if (serverId == null) {
      throw StateError('Choose a server for the left pane.');
    }
    final owner = ref.read(connectionManagerProvider).clientFor(serverId);
    final cached = _leftFileClient;
    if (cached != null && identical(_leftFileClientOwner, owner)) {
      return cached;
    }
    if (cached != null) unawaited(_closeFileClient(cached));
    final next = _openFileClient(serverId, owner);
    _leftFileClient = next;
    _leftFileClientOwner = owner;
    return next;
  }

  Future<List<SftpName>> _resolveRemoteEntries(
    RemoteFileClient files,
    String directory,
    List<SftpName> entries,
    Set<String> symlinkPaths,
  ) async {
    return Future.wait(
      entries.map((entry) async {
        if (!entry.attr.isSymbolicLink) return entry;
        final path = _joinRemotePath(directory, entry.filename);
        symlinkPaths.add(path);
        try {
          final targetAttrs = await files.stat(path);
          if (!isRemoteDirectoryEntry(entry.attr, followed: targetAttrs) &&
              !isRemoteFileEntry(entry.attr, followed: targetAttrs)) {
            return entry;
          }
          return SftpName(
            filename: entry.filename,
            longname: entry.longname,
            attr: targetAttrs,
          );
        } catch (_) {
          return entry;
        }
      }),
    );
  }

  Future<void> _refreshLeftRemote() async {
    if (!_leftIsRemote) return;
    setState(() {
      _loadingLeftRemote = true;
      _leftRemoteError = null;
    });
    try {
      final files = await _leftFiles();
      final absolutePath = await files.absolute(_leftRemotePath);
      final listedEntries = await files.listdir(absolutePath);
      listedEntries.removeWhere(
        (entry) => entry.filename == '.' || entry.filename == '..',
      );
      final symlinkPaths = <String>{};
      final entries = await _resolveRemoteEntries(
        files,
        absolutePath,
        listedEntries,
        symlinkPaths,
      );
      entries.sort((a, b) {
        final directoryOrder =
            (b.attr.isDirectory ? 1 : 0) - (a.attr.isDirectory ? 1 : 0);
        return directoryOrder != 0
            ? directoryOrder
            : a.filename.toLowerCase().compareTo(b.filename.toLowerCase());
      });
      if (mounted) {
        setState(() {
          _leftRemotePath = absolutePath;
          _leftRemoteEntries = entries;
          _invalidateLeftDisplayCache();
          _leftRemoteSymlinkPaths
            ..clear()
            ..addAll(symlinkPaths);
          _selectedLeftPaths = _selectedLeftPaths
              .where(
                (path) => entries.any(
                  (entry) =>
                      _joinRemotePath(absolutePath, entry.filename) == path,
                ),
              )
              .toSet();
        });
        if (!_leftRemotePathFocusNode.hasFocus) {
          _leftRemotePathController.text = absolutePath;
        }
      }
    } catch (error) {
      if (mounted) setState(() => _leftRemoteError = error.toString());
    } finally {
      if (mounted) setState(() => _loadingLeftRemote = false);
    }
  }

  Future<void> _chooseLeftServer() async {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final choices = servers
        .where((server) => server.id != widget.tab.serverId)
        .toList();
    final selectedServerId = await showDialog<int>(
      context: context,
      builder: (context) => SimpleDialog(
        title: Text('fileManagerUseAnotherServer'.tr()),
        children: [
          if (_leftIsRemote)
            SimpleDialogOption(
              onPressed: () => Navigator.pop(context, -1),
              child: Text('fileManagerUseOnlyThisServer'.tr()),
            ),
          for (final item in choices)
            SimpleDialogOption(
              onPressed: () => Navigator.pop(context, item.id),
              child: Text(item.name),
            ),
        ],
      ),
    );
    if (!mounted || selectedServerId == null) return;
    if (selectedServerId == -1) {
      _releaseLeftFileClient();
      setState(() {
        _leftServerId = null;
        _leftRemoteEntries = const [];
        _invalidateLeftDisplayCache();
        _leftRemoteSymlinkPaths.clear();
        _selectedLeftPaths = {};
        _leftAnchorIndex = null;
        _leftCollapsed = false;
        if (_focusedSide == _FileSide.left) _focusedSide = _FileSide.remote;
        if (_dropTargetSide == _FileSide.left) _dropTargetSide = null;
      });
      _leftBackHistory.clear();
      _leftForwardHistory.clear();
      return;
    }
    final server = servers.firstWhere((item) => item.id == selectedServerId);
    final connected = await connectForStatistics(context, ref, server);
    if (!connected || !mounted) return;
    _releaseLeftFileClient();
    _leftBackHistory.clear();
    _leftForwardHistory.clear();
    setState(() {
      _leftServerId = server.id;
      _leftRemotePath = '.';
      _leftRemotePathController.text = _leftRemotePath;
      _leftRemoteEntries = const [];
      _invalidateLeftDisplayCache();
      _leftRemoteSymlinkPaths.clear();
      _selectedLeftPaths = {};
      _leftAnchorIndex = null;
    });
    await _refreshLeftRemote();
  }

  /// Whether this tab has a transfer queued or running.
  ///
  /// A queued transfer already holds its destination directory, so renaming or
  /// creating an entry there would race it.
  bool get _busy => _transferIds.isNotEmpty;

  int _serverIdFor(_FileSide side) =>
      side == _FileSide.left ? _leftServerId! : widget.tab.serverId;

  String _serverNameFor(_FileSide side) {
    if (side == _FileSide.remote) {
      return _serverRecord()?.name ?? widget.tab.serverName;
    }
    return (ref.read(serversProvider).asData?.value ?? const <Server>[])
            .where((server) => server.id == _leftServerId)
            .firstOrNull
            ?.name ??
        'fileManagerAnotherServer'.tr();
  }

  String _directoryFor(_FileSide side) =>
      side == _FileSide.left ? _leftRemotePath : _remotePath;

  String _instanceIdFor(_FileSide side) => '${widget.tab.id}:${side.name}';

  void _notifyDirectoriesChanged(
    Iterable<({int serverId, String directory})> locations,
  ) {
    if (!mounted) return;
    ref.read(fileDirectoryChangeProvider.notifier).notifyTouched(locations);
  }

  @override
  void dispose() {
    // Read in initState: `ref` is unsafe to touch once the element is being
    // unmounted, and closing a tab always cancels its transfers.
    final tasks = _tasks;
    for (final id in _transferIds) {
      unawaited(tasks.cancel(id));
    }
    _transferIds.clear();
    unawaited(_closeFileSessions());
    _leftRemotePathController.dispose();
    _leftRemotePathFocusNode.dispose();
    _remotePathController.dispose();
    _remotePathFocusNode.dispose();
    _shortcutFocusNode.dispose();
    _leftRemoteListController.dispose();
    _rightRemoteListController.dispose();
    _leftSearchController.dispose();
    _rightSearchController.dispose();
    _leftSearchFocusNode.dispose();
    _rightSearchFocusNode.dispose();
    super.dispose();
  }

  Future<void> _refreshRemote() async {
    setState(() {
      _loadingRemote = true;
      _remoteError = null;
    });
    try {
      final files = await _files();
      final absolutePath = await files.absolute(_remotePath);
      final listedEntries = await files.listdir(absolutePath);
      listedEntries.removeWhere(
        (entry) => entry.filename == '.' || entry.filename == '..',
      );
      final symlinkPaths = <String>{};
      final entries = await _resolveRemoteEntries(
        files,
        absolutePath,
        listedEntries,
        symlinkPaths,
      );
      entries.sort((a, b) {
        final directoryOrder =
            (b.attr.isDirectory ? 1 : 0) - (a.attr.isDirectory ? 1 : 0);
        return directoryOrder != 0
            ? directoryOrder
            : a.filename.toLowerCase().compareTo(b.filename.toLowerCase());
      });
      if (mounted) {
        final paths = {
          for (final entry in entries)
            _joinRemotePath(absolutePath, entry.filename),
        };
        setState(() {
          _remotePath = absolutePath;
          _remoteEntries = entries;
          _invalidateRemoteDisplayCache();
          _remoteSymlinkPaths
            ..clear()
            ..addAll(symlinkPaths);
          _selectedRemotePaths = _selectedRemotePaths
              .where(paths.contains)
              .toSet();
        });
        if (!_remotePathFocusNode.hasFocus) {
          _remotePathController.text = absolutePath;
        }
      }
    } catch (error) {
      if (mounted) setState(() => _remoteError = error.toString());
    } finally {
      if (mounted) setState(() => _loadingRemote = false);
    }
  }

  Future<void> _openRemote(SftpName entry) async {
    if (!entry.attr.isDirectory) return;
    widget.onUserRemoteNavigation?.call();
    _pushRemoteHistory();
    setState(() {
      _remotePath = _joinRemotePath(_remotePath, entry.filename);
      _selectedRemotePaths = {};
      _remoteAnchorIndex = null;
      _focusedSide = _FileSide.remote;
    });
    await _refreshRemote();
  }

  Future<void> _userNavigateRemote(String path) {
    widget.onUserRemoteNavigation?.call();
    return _navigateRemote(path);
  }

  Future<void> _navigateRemote(String path) async {
    final destination = path.trim();
    if (destination.isEmpty) return;
    _pushRemoteHistory();
    setState(() {
      _remotePath = destination;
      _editingRemotePath = false;
      _selectedRemotePaths = {};
      _remoteAnchorIndex = null;
      _focusedSide = _FileSide.remote;
    });
    _remotePathFocusNode.unfocus();
    await _refreshRemote();
  }

  Future<void> _navigateLeftRemote(String path) async {
    final destination = path.trim();
    if (destination.isEmpty) return;
    _pushLeftHistory();
    setState(() {
      _leftRemotePath = destination;
      _editingLeftPath = false;
      _selectedLeftPaths = {};
      _leftAnchorIndex = null;
      _focusedSide = _FileSide.left;
    });
    _leftRemotePathFocusNode.unfocus();
    await _refreshLeftRemote();
  }

  Future<void> _goUpRemote() async {
    if (_remotePath == '/') return;
    widget.onUserRemoteNavigation?.call();
    final parent = _parentRemotePath(_remotePath);
    setState(() {
      _remotePath = parent;
      _selectedRemotePaths = {};
      _remoteAnchorIndex = null;
      _focusedSide = _FileSide.remote;
    });
    await _refreshRemote();
  }

  /// Records the left pane's current folder as a back-history entry before a
  /// user navigation and clears the forward stack (standard browser
  /// semantics: a fresh navigation invalidates any forward history).
  void _pushLeftHistory() {
    if (_leftBackHistory.isNotEmpty &&
        _leftBackHistory.last == _leftRemotePath) {
      return;
    }
    _leftBackHistory.add(_leftRemotePath);
    _leftForwardHistory.clear();
  }

  void _pushRemoteHistory() {
    if (_remoteBackHistory.isNotEmpty &&
        _remoteBackHistory.last == _remotePath) {
      return;
    }
    _remoteBackHistory.add(_remotePath);
    _remoteForwardHistory.clear();
  }

  void _navigateLeftHistory(String path) {
    setState(() {
      _focusedSide = _FileSide.left;
      _leftRemotePath = path;
      _selectedLeftPaths = {};
      _leftAnchorIndex = null;
    });
    unawaited(_refreshLeftRemote());
  }

  void _navigateRemoteHistory(String path) {
    widget.onUserRemoteNavigation?.call();
    setState(() {
      _focusedSide = _FileSide.remote;
      _remotePath = path;
      _selectedRemotePaths = {};
      _remoteAnchorIndex = null;
    });
    unawaited(_refreshRemote());
  }

  void _goBackInHistory(_FileSide side) {
    _requestShortcutFocus();
    if (side == _FileSide.left) {
      if (_leftBackHistory.isEmpty) return;
      final target = _leftBackHistory.removeLast();
      _leftForwardHistory.add(_leftRemotePath);
      _navigateLeftHistory(target);
    } else {
      if (_remoteBackHistory.isEmpty) return;
      final target = _remoteBackHistory.removeLast();
      _remoteForwardHistory.add(_remotePath);
      _navigateRemoteHistory(target);
    }
  }

  void _goForwardInHistory(_FileSide side) {
    _requestShortcutFocus();
    if (side == _FileSide.left) {
      if (_leftForwardHistory.isEmpty) return;
      final target = _leftForwardHistory.removeLast();
      _leftBackHistory.add(_leftRemotePath);
      _navigateLeftHistory(target);
    } else {
      if (_remoteForwardHistory.isEmpty) return;
      final target = _remoteForwardHistory.removeLast();
      _remoteBackHistory.add(_remotePath);
      _navigateRemoteHistory(target);
    }
  }

  /// Mouse side-button support (issue #93): back/forward buttons navigate
  /// the pane the pointer is over.
  void _handlePanePointerDown(PointerDownEvent event, _FileSide side) {
    if (event.buttons == kBackMouseButton) {
      _goBackInHistory(side);
    } else if (event.buttons == kForwardMouseButton) {
      _goForwardInHistory(side);
    }
  }

  Future<void> _copyRemotePath() =>
      Clipboard.setData(ClipboardData(text: _remotePath));

  Future<void> _openTerminalHere() async {
    final servers = ref.read(serversProvider).asData?.value ?? const [];
    final server = servers
        .where((item) => item.id == widget.tab.serverId)
        .firstOrNull;
    if (server == null) {
      if (!mounted) return;
      showStyledSnackBar(
        message: 'The server for this file session is no longer available.',
        title: 'Could not open terminal',
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
      return;
    }
    await openTerminalSession(
      context,
      ref,
      server,
      initialDirectory: _remotePath,
    );
  }

  bool get _isMultiModifierPressed =>
      HardwareKeyboard.instance.isMetaPressed ||
      HardwareKeyboard.instance.isControlPressed;

  bool get _isRangeModifierPressed => HardwareKeyboard.instance.isShiftPressed;

  void _requestShortcutFocus() {
    if (!_shortcutFocusNode.hasFocus) {
      _shortcutFocusNode.requestFocus();
    }
  }

  void _selectRemote(
    SftpName entry, {
    required int index,
    bool toggle = false,
    bool range = false,
  }) {
    _requestShortcutFocus();
    final path = _joinRemotePath(_remotePath, entry.filename);
    setState(() {
      _focusedSide = _FileSide.remote;
      _selectedLeftPaths = {};
      _leftAnchorIndex = null;
      if (range && _remoteAnchorIndex != null) {
        final start = math.min(_remoteAnchorIndex!, index);
        final end = math.max(_remoteAnchorIndex!, index);
        final displayed = _displayedRemoteEntries;
        _selectedRemotePaths = {
          for (var i = start; i <= end && i < displayed.length; i++)
            _joinRemotePath(_remotePath, displayed[i].filename),
        };
      } else if (toggle) {
        final next = {..._selectedRemotePaths};
        if (!next.add(path)) next.remove(path);
        _selectedRemotePaths = next;
        _remoteAnchorIndex = index;
      } else {
        _selectedRemotePaths = {path};
        _remoteAnchorIndex = index;
      }
    });
  }

  void _selectLeft(
    SftpName entry, {
    required int index,
    bool toggle = false,
    bool range = false,
  }) {
    _requestShortcutFocus();
    final path = _joinRemotePath(_leftRemotePath, entry.filename);
    setState(() {
      _focusedSide = _FileSide.left;
      _selectedRemotePaths = {};
      _remoteAnchorIndex = null;
      if (range && _leftAnchorIndex != null) {
        final start = math.min(_leftAnchorIndex!, index);
        final end = math.max(_leftAnchorIndex!, index);
        final displayed = _displayedLeftRemoteEntries;
        _selectedLeftPaths = {
          for (var i = start; i <= end && i < displayed.length; i++)
            _joinRemotePath(_leftRemotePath, displayed[i].filename),
        };
      } else if (toggle) {
        final next = {..._selectedLeftPaths};
        if (!next.add(path)) next.remove(path);
        _selectedLeftPaths = next;
        _leftAnchorIndex = index;
      } else {
        _selectedLeftPaths = {path};
        _leftAnchorIndex = index;
      }
    });
  }

  void _ensureLeftContextSelection(SftpName entry, int index) {
    final path = _joinRemotePath(_leftRemotePath, entry.filename);
    if (_selectedLeftPaths.contains(path)) {
      setState(() {
        _focusedSide = _FileSide.left;
        _selectedRemotePaths = {};
      });
      return;
    }
    _selectLeft(entry, index: index);
  }

  void _ensureRemoteContextSelection(SftpName entry, int index) {
    final path = _joinRemotePath(_remotePath, entry.filename);
    if (_selectedRemotePaths.contains(path)) {
      setState(() {
        _focusedSide = _FileSide.remote;
        _selectedLeftPaths = {};
      });
      return;
    }
    _selectRemote(entry, index: index);
  }

  void _focusSide(_FileSide side) {
    _requestShortcutFocus();
    if (_focusedSide == side) return;
    setState(() => _focusedSide = side);
  }

  void _toggleSearch(_FileSide side) {
    final isLocal = side == _FileSide.left;
    final opening = !(isLocal ? _leftSearchOpen : _rightSearchOpen);
    setState(() {
      if (isLocal) {
        _leftSearchOpen = opening;
        if (!opening) _leftSearchController.clear();
        _leftAnchorIndex = null;
        _invalidateLeftDisplayCache();
      } else {
        _rightSearchOpen = opening;
        if (!opening) _rightSearchController.clear();
        _remoteAnchorIndex = null;
        _invalidateRemoteDisplayCache();
      }
    });
    if (opening) {
      final node = isLocal ? _leftSearchFocusNode : _rightSearchFocusNode;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) node.requestFocus();
      });
    } else {
      _requestShortcutFocus();
    }
  }

  /// Opens the pane search and focuses it, ready to replace any query
  /// (used by the backslash shortcut).
  void _wakeSearch(_FileSide side) {
    final isLocal = side == _FileSide.left;
    setState(() {
      if (isLocal) {
        _leftSearchOpen = true;
        _leftAnchorIndex = null;
      } else {
        _rightSearchOpen = true;
        _remoteAnchorIndex = null;
      }
    });
    final controller = isLocal ? _leftSearchController : _rightSearchController;
    final node = isLocal ? _leftSearchFocusNode : _rightSearchFocusNode;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      node.requestFocus();
      controller.selection = TextSelection(
        baseOffset: 0,
        extentOffset: controller.text.length,
      );
    });
  }

  Widget _searchInput(_FileSide side) {
    final isLocal = side == _FileSide.left;
    final controller = isLocal ? _leftSearchController : _rightSearchController;
    final focusNode = isLocal ? _leftSearchFocusNode : _rightSearchFocusNode;
    final scheme = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.sm,
        0,
        MaidKitSpace.sm,
        MaidKitSpace.xs,
      ),
      child: Focus(
        onKeyEvent: (node, event) {
          if (event is KeyDownEvent &&
              event.logicalKey == LogicalKeyboardKey.escape) {
            _toggleSearch(side);
            return KeyEventResult.handled;
          }
          return KeyEventResult.ignored;
        },
        child: SizedBox(
          height: 30,
          child: TextField(
            controller: controller,
            focusNode: focusNode,
            style: Theme.of(context).textTheme.bodySmall,
            textInputAction: TextInputAction.search,
            onChanged: (_) => setState(() {
              if (isLocal) {
                _leftAnchorIndex = null;
                _invalidateLeftDisplayCache();
              } else {
                _remoteAnchorIndex = null;
                _invalidateRemoteDisplayCache();
              }
            }),
            decoration: InputDecoration(
              hintText: 'fileManagerSearch'.tr(),
              isDense: true,
              filled: true,
              fillColor: scheme.surfaceContainerHigh.withValues(alpha: 0.6),
              border: OutlineInputBorder(
                borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                borderSide: BorderSide.none,
              ),
              prefixIcon: const Icon(Symbols.search, size: 15),
              prefixIconConstraints: const BoxConstraints(
                minWidth: 30,
                minHeight: 30,
              ),
              suffixIcon: controller.text.isEmpty
                  ? null
                  : IconButton(
                      tooltip: 'fileManagerClearSearch'.tr(),
                      visualDensity: VisualDensity.compact,
                      padding: EdgeInsets.zero,
                      constraints: const BoxConstraints(
                        minWidth: 26,
                        minHeight: 26,
                      ),
                      icon: const Icon(Symbols.close, size: 15),
                      onPressed: () => setState(() {
                        controller.clear();
                        if (isLocal) {
                          _leftAnchorIndex = null;
                          _invalidateLeftDisplayCache();
                        } else {
                          _remoteAnchorIndex = null;
                          _invalidateRemoteDisplayCache();
                        }
                      }),
                    ),
              contentPadding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.sm,
                vertical: 6,
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _searchToggle(_FileSide side) {
    final isLocal = side == _FileSide.left;
    final open = isLocal ? _leftSearchOpen : _rightSearchOpen;
    return _paneIconButton(
      tooltip: open ? 'fileManagerCloseSearch'.tr() : 'fileManagerSearch'.tr(),
      icon: Symbols.search,
      active: open,
      onPressed: () => _toggleSearch(side),
    );
  }

  void _selectAllOnFocusedSide() {
    final side = _focusedSide;
    if (side == null) return;
    setState(() {
      if (side == _FileSide.left) {
        final displayed = _displayedLeftRemoteEntries;
        _selectedLeftPaths = {
          for (final entry in displayed)
            _joinRemotePath(_leftRemotePath, entry.filename),
        };
        _leftAnchorIndex = displayed.isEmpty ? null : 0;
        _selectedRemotePaths = {};
      } else {
        final displayed = _displayedRemoteEntries;
        _selectedRemotePaths = {
          for (final entry in displayed)
            _joinRemotePath(_remotePath, entry.filename),
        };
        _leftAnchorIndex = null;
        _selectedLeftPaths = {};
        _remoteAnchorIndex = displayed.isEmpty ? null : 0;
      }
    });
  }

  List<FileClipboardEntry> _entriesForSelection(_FileSide side) {
    if (side == _FileSide.left) {
      final serverId = _leftServerId;
      if (serverId == null) return const [];
      final serverName = _serverNameFor(_FileSide.left);
      return [
        for (final entry in _leftRemoteEntries)
          if (_selectedLeftPaths.contains(
            _joinRemotePath(_leftRemotePath, entry.filename),
          ))
            FileClipboardEntry(
              serverId: serverId,
              serverName: serverName,
              path: _joinRemotePath(_leftRemotePath, entry.filename),
              name: entry.filename,
              isDirectory: entry.attr.isDirectory,
              isSymbolicLink: _leftRemoteSymlinkPaths.contains(
                _joinRemotePath(_leftRemotePath, entry.filename),
              ),
              size: entry.attr.size,
            ),
      ];
    }
    final serverName = _serverNameFor(_FileSide.remote);
    return [
      for (final entry in _remoteEntries)
        if (_selectedRemotePaths.contains(
          _joinRemotePath(_remotePath, entry.filename),
        ))
          FileClipboardEntry(
            serverId: widget.tab.serverId,
            serverName: serverName,
            path: _joinRemotePath(_remotePath, entry.filename),
            name: entry.filename,
            isDirectory: entry.attr.isDirectory,
            isSymbolicLink: _remoteSymlinkPaths.contains(
              _joinRemotePath(_remotePath, entry.filename),
            ),
            size: entry.attr.size,
          ),
    ];
  }

  FileClipboardEntry _clipboardEntryForLeft(SftpName entry) =>
      FileClipboardEntry(
        serverId: _leftServerId!,
        serverName: _serverNameFor(_FileSide.left),
        path: _joinRemotePath(_leftRemotePath, entry.filename),
        name: entry.filename,
        isDirectory: entry.attr.isDirectory,
        isSymbolicLink: _leftRemoteSymlinkPaths.contains(
          _joinRemotePath(_leftRemotePath, entry.filename),
        ),
        size: entry.attr.size,
      );

  FileDragData _dragDataForLeft(SftpName entry) {
    final path = _joinRemotePath(_leftRemotePath, entry.filename);
    final selected = _selectedLeftPaths.contains(path)
        ? _entriesForSelection(_FileSide.left)
        : [_clipboardEntryForLeft(entry)];
    return FileDragData(
      sourceServerId: _leftServerId!,
      sourceServerName: _serverNameFor(_FileSide.left),
      sourceDirectory: _leftRemotePath,
      sourceInstanceId: _instanceIdFor(_FileSide.left),
      entries: selected,
    );
  }

  FileClipboardEntry _clipboardEntryForRemote(SftpName entry) =>
      FileClipboardEntry(
        serverId: widget.tab.serverId,
        serverName: _serverNameFor(_FileSide.remote),
        path: _joinRemotePath(_remotePath, entry.filename),
        name: entry.filename,
        isDirectory: entry.attr.isDirectory,
        isSymbolicLink: _remoteSymlinkPaths.contains(
          _joinRemotePath(_remotePath, entry.filename),
        ),
        size: entry.attr.size,
      );

  FileDragData _dragDataForRemote(SftpName entry) {
    final path = _joinRemotePath(_remotePath, entry.filename);
    final selected = _selectedRemotePaths.contains(path)
        ? _entriesForSelection(_FileSide.remote)
        : [_clipboardEntryForRemote(entry)];
    return FileDragData(
      sourceServerId: widget.tab.serverId,
      sourceServerName: _serverNameFor(_FileSide.remote),
      sourceDirectory: _remotePath,
      sourceInstanceId: _instanceIdFor(_FileSide.remote),
      entries: selected,
    );
  }

  Future<void> _renameEntry(FileClipboardEntry entry) async {
    if (_busy) return;
    final name = await _showFileNameSheet(
      context,
      title: 'fileManagerRename'.tr(),
      label: 'fileManagerName'.tr(),
      initialName: entry.name,
      actionLabel: 'fileManagerRename'.tr(),
    );
    if (name == null || name == entry.name || !mounted) return;

    final parentDir = _parentRemotePath(entry.path);
    final destination = _joinRemotePath(parentDir, name);
    _runTransfer(
      title: 'fileManagerRenaming'.tr(args: [entry.name]),
      totalBytes: null,
      pauseable: false,
      completeTitle: 'fileManagerRenamed'.tr(),
      failedTitle: 'fileManagerRenameFailed'.tr(),
      action: (controller, _) async {
        controller.throwIfCancelled();
        final files = await _filesFor(entry.serverId);
        await files.rename(entry.path, destination);
        _notifyDirectoriesChanged([
          (serverId: entry.serverId, directory: parentDir),
        ]);
      },
    );
  }

  Future<void> _createFolder(_FileSide side) async {
    if (_busy) return;
    final name = await _showFileNameSheet(
      context,
      title: 'fileManagerCreateFolder'.tr(),
      label: 'fileManagerFolderName'.tr(),
      actionLabel: 'fileManagerCreate'.tr(),
    );
    if (name == null || !mounted) return;

    final serverId = _serverIdFor(side);
    final directory = _directoryFor(side);
    _runTransfer(
      title: 'fileManagerCreating'.tr(args: [name]),
      totalBytes: null,
      pauseable: false,
      completeTitle: 'fileManagerFolderCreated'.tr(),
      failedTitle: 'fileManagerCreateFolderFailed'.tr(),
      action: (controller, _) async {
        controller.throwIfCancelled();
        final files = await _filesFor(serverId);
        await files.mkdir(_joinRemotePath(directory, name));
        _notifyDirectoriesChanged([(serverId: serverId, directory: directory)]);
      },
    );
  }

  void _setClipboard(FileClipboardMode mode) {
    final side = _focusedSide;
    if (side == null) return;
    final entries = _entriesForSelection(side);
    if (entries.isEmpty) return;
    ref.read(fileClipboardProvider.notifier).setClipboard(mode, entries);
    if (!mounted) return;
    final label = entries.length == 1
        ? entries.first.name
        : '${entries.length} items';
    showStyledSnackBar(
      message: label,
      title: mode == FileClipboardMode.copy
          ? 'fileManagerCopied'.tr()
          : 'fileManagerCut'.tr(),
      icon: mode == FileClipboardMode.copy
          ? Symbols.content_copy
          : Symbols.content_cut,
      accentColor: Theme.of(context).colorScheme.primary,
    );
  }

  bool _canAcceptDropInto(
    FileDragData data, {
    required int targetServerId,
    required String targetDirectory,
  }) {
    if (data.entries.isEmpty) return false;
    if (data.sourceServerId == targetServerId &&
        data.sourceDirectory == targetDirectory) {
      return false;
    }
    if (data.sourceServerId == targetServerId) {
      for (final entry in data.entries) {
        if (entry.isDirectory &&
            _isSameOrDescendantPath(targetDirectory, entry.path)) {
          return false;
        }
        if (_parentRemotePath(entry.path) == targetDirectory) {
          return false;
        }
      }
    }
    return true;
  }

  Future<void> _handleInternalDrop(
    FileDragData data,
    _FileSide targetSide, {
    String? targetDirectoryOverride,
  }) async {
    final targetServerId = _serverIdFor(targetSide);
    final targetDirectory =
        targetDirectoryOverride ?? _directoryFor(targetSide);
    if (!_canAcceptDropInto(
      data,
      targetServerId: targetServerId,
      targetDirectory: targetDirectory,
    )) {
      return;
    }
    setState(() {
      _focusedSide = targetSide;
      _dropTargetSide = null;
    });
    final forceCopy = HardwareKeyboard.instance.isAltPressed;
    var queuedCount = 0;
    try {
      for (final entry in data.entries) {
        if (entry.serverId == targetServerId) {
          if (forceCopy) {
            _copyOnSameServer(
              entry,
              serverId: targetServerId,
              targetDirectory: targetDirectory,
              notify: false,
            );
          } else {
            _moveOnSameServer(
              entry,
              serverId: targetServerId,
              targetDirectory: targetDirectory,
              notify: false,
            );
          }
          queuedCount++;
        } else {
          await _transferBetweenServers(
            entry,
            sourceServerId: entry.serverId,
            targetServerId: targetServerId,
            targetDirectory: targetDirectory,
            notify: false,
          );
          queuedCount++;
        }
      }
      if (mounted && queuedCount > 0) {
        showStyledSnackBar(
          message: queuedCount == 1
              ? data.entries.first.name
              : '$queuedCount items',
          title: 'fileManagerTransferQueued'.tr(),
          icon: Symbols.schedule,
          accentColor: Theme.of(context).colorScheme.primary,
        );
      }
    } catch (error) {
      if (mounted) {
        showStyledSnackBar(
          message: error.toString(),
          title: 'fileManagerDropFailed'.tr(),
          icon: Symbols.error,
          accentColor: Theme.of(context).colorScheme.error,
        );
      }
    }
  }

  Future<void> _pasteInto(_FileSide targetSide) async {
    final clipboard = ref.read(fileClipboardProvider);
    if (clipboard == null || clipboard.isEmpty || !_canPasteInto(targetSide)) {
      return;
    }
    final targetServerId = _serverIdFor(targetSide);
    final targetDirectory = _directoryFor(targetSide);
    final mode = clipboard.mode;
    final entries = List<FileClipboardEntry>.of(clipboard.entries);

    setState(() => _focusedSide = targetSide);
    if (mode == FileClipboardMode.cut) {
      ref.read(fileClipboardProvider.notifier).clear();
    }

    var queuedCount = 0;
    try {
      for (final entry in entries) {
        if (entry.serverId == targetServerId &&
            entry.isDirectory &&
            _isSameOrDescendantPath(targetDirectory, entry.path)) {
          continue;
        }
        final queued = await _pasteEntry(
          entry,
          mode,
          targetServerId: targetServerId,
          targetDirectory: targetDirectory,
        );
        if (queued) queuedCount++;
      }
      if (mounted && queuedCount > 0) {
        showStyledSnackBar(
          message: queuedCount == 1 ? entries.first.name : '$queuedCount items',
          title: 'fileManagerTransferQueued'.tr(),
          icon: Symbols.schedule,
          accentColor: Theme.of(context).colorScheme.primary,
        );
      }
    } catch (error) {
      if (mounted) {
        showStyledSnackBar(
          message: error.toString(),
          title: 'fileManagerPasteFailed'.tr(),
          icon: Symbols.error,
          accentColor: Theme.of(context).colorScheme.error,
        );
      }
    }
  }

  Future<bool> _pasteEntry(
    FileClipboardEntry entry,
    FileClipboardMode mode, {
    required int targetServerId,
    required String targetDirectory,
  }) async {
    if (entry.serverId == targetServerId) {
      if (mode == FileClipboardMode.cut) {
        if (_parentRemotePath(entry.path) == targetDirectory) return false;
        _moveOnSameServer(
          entry,
          serverId: targetServerId,
          targetDirectory: targetDirectory,
          notify: false,
        );
        return true;
      }
      _copyOnSameServer(
        entry,
        serverId: targetServerId,
        targetDirectory: targetDirectory,
        notify: false,
      );
      return true;
    }

    await _transferBetweenServers(
      entry,
      sourceServerId: entry.serverId,
      targetServerId: targetServerId,
      targetDirectory: targetDirectory,
      notify: false,
      onSuccess: mode == FileClipboardMode.cut
          ? () => _deleteRemoteEntryOnServer(entry, serverId: entry.serverId)
          : null,
    );
    return true;
  }

  bool _canPasteInto(_FileSide targetSide, [FileClipboard? clipboard]) {
    final active = clipboard ?? ref.read(fileClipboardProvider);
    return active != null && active.isNotEmpty;
  }

  Future<void> _transferBetweenServers(
    FileClipboardEntry entry, {
    required int sourceServerId,
    required int targetServerId,
    required String targetDirectory,
    bool notify = true,
    Future<void> Function()? onSuccess,
  }) async {
    if (sourceServerId == targetServerId) return;
    _runTransfer(
      title: 'fileManagerTransferring'.tr(args: [entry.name]),
      totalBytes: entry.isDirectory ? null : entry.size,
      notify: notify,
      action: (controller, reportProgress) async {
        final source = await _filesFor(sourceServerId);
        final destination = await _filesFor(targetServerId);
        final target = await _resolveRemoteDestination(
          destination,
          targetDirectory,
          entry.name,
        );
        if (target == null) throw const TaskSkipped();
        try {
          if (entry.isDirectory) {
            await _removeRemoteEntry(destination, target);
            await _streamRemoteDirectory(
              source,
              destination,
              entry.path,
              target,
              controller,
              reportProgress,
            );
          } else {
            await _streamRemoteFile(
              source,
              destination,
              entry.path,
              target,
              controller,
              reportProgress,
            );
          }
        } finally {
          if (controller.isCancelled) {
            try {
              if (entry.isDirectory) {
                await _deleteRemoteDirectory(destination, target);
              } else {
                await destination.remove(target);
              }
            } catch (_) {}
          }
        }
        _notifyDirectoriesChanged([
          (serverId: targetServerId, directory: targetDirectory),
        ]);
      },
      onSuccess: onSuccess,
    );
  }

  Future<RemoteFileClient> _filesFor(int serverId) {
    if (serverId == widget.tab.serverId) return _files();
    if (serverId == _leftServerId) return _leftFiles();

    final owner = ref.read(connectionManagerProvider).clientFor(serverId);
    final cached = _otherFileClients[serverId];
    // The SSH client doubles as the cache key: when it changes the transport
    // changed too, and a null key means the daemon is serving this server.
    if (cached != null && identical(_otherFileClientOwners[serverId], owner)) {
      return cached;
    }
    if (cached != null) unawaited(_closeFileClient(cached));
    final next = _openFileClient(serverId, owner);
    _otherFileClients[serverId] = next;
    _otherFileClientOwners[serverId] = owner;
    return next;
  }

  /// Opens the transport that can serve [serverId]'s files.
  ///
  /// [owner] is the server's live SSH client, or null when there is none — in
  /// which case a browser falls back to the MaidCafe daemon and a native
  /// client keeps asking for a connection, which is the behavior the file
  /// surfaces have always had.
  Future<RemoteFileClient> _openFileClient(
    int serverId,
    SSHClient? owner,
  ) async {
    final factory = widget.fileClientFactory;
    if (factory != null) return factory(serverId);
    if (owner == null && !kIsWeb) {
      throw const ServerConnectionRequiredException();
    }
    final server = await _serverById(serverId);
    if (server == null) throw const ServerConnectionRequiredException();
    return resolveRemoteFileClient(
      manager: ref.read(connectionManagerProvider),
      registry: ref.read(maidCafeSessionRegistryProvider),
      server: server,
      daemonAllowed: kIsWeb,
    );
  }

  /// Looks a server row up by id, for the pane that browses a server other than
  /// the tab's own.
  Future<Server?> _serverById(int serverId) async {
    final servers = await ref.read(serverRepositoryProvider).all();
    return servers.where((server) => server.id == serverId).firstOrNull;
  }

  /// Closes [file], bounded so a dead transport cannot hold the transfer open.
  Future<void> _closeRemoteFile(RemoteFile file) async {
    try {
      await file.close().timeout(const Duration(seconds: 5));
    } catch (_) {}
  }

  /// Abandons [client] and forgets every cached transport in this tab.
  ///
  /// A transport that had to be abandoned is dead for good, and the cache
  /// entries cannot be matched to it cheaply — they hold futures, and the two
  /// panes may share one client. Dropping them all costs one SFTP channel per
  /// pane, the same price the tab already pays whenever the connection owner
  /// changes, and it keeps the next transfer from being handed a corpse.
  Future<void> _abandonFiles(RemoteFileClient client) async {
    final cached = <Future<RemoteFileClient>>[
      ?_fileClient,
      ?_leftFileClient,
      ..._otherFileClients.values,
    ];
    _fileClient = null;
    _fileClientOwner = null;
    _leftFileClient = null;
    _leftFileClientOwner = null;
    _otherFileClients.clear();
    _otherFileClientOwners.clear();
    try {
      await client.abort().timeout(const Duration(seconds: 5));
    } catch (_) {}
    for (final future in cached) {
      unawaited(_closeFileClient(future));
    }
  }

  Future<void> _streamRemoteFile(
    RemoteFileClient source,
    RemoteFileClient destination,
    String sourcePath,
    String targetPath,
    TaskControl controller,
    void Function(int) reportProgress, {
    int transferredBytes = 0,
  }) async {
    final input = await source.open(sourcePath, mode: SftpFileOpenMode.read);
    try {
      final output = await destination.open(
        targetPath,
        mode:
            SftpFileOpenMode.write |
            SftpFileOpenMode.create |
            SftpFileOpenMode.truncate,
      );
      try {
        await output.write(
          streamRemoteFile(
            input,
            controller,
            abandon: () => _abandonFiles(source),
          ),
          control: controller,
          onProgress: (written) => reportProgress(transferredBytes + written),
        );
      } finally {
        await _closeRemoteFile(output);
      }
    } finally {
      await _closeRemoteFile(input);
    }
  }

  Future<int> _streamRemoteDirectory(
    RemoteFileClient source,
    RemoteFileClient destination,
    String sourcePath,
    String targetPath,
    TaskControl controller,
    void Function(int) reportProgress, {
    int transferredBytes = 0,
  }) async {
    await destination.mkdir(targetPath);
    final entries = await source.listdir(sourcePath);
    for (final entry in entries) {
      if (entry.filename == '.' || entry.filename == '..') continue;
      await controller.waitIfPaused();
      final childSource = _joinRemotePath(sourcePath, entry.filename);
      final childTarget = _joinRemotePath(targetPath, entry.filename);
      if (entry.attr.isDirectory) {
        transferredBytes = await _streamRemoteDirectory(
          source,
          destination,
          childSource,
          childTarget,
          controller,
          reportProgress,
          transferredBytes: transferredBytes,
        );
      } else if (entry.attr.isFile) {
        await _streamRemoteFile(
          source,
          destination,
          childSource,
          childTarget,
          controller,
          reportProgress,
          transferredBytes: transferredBytes,
        );
        transferredBytes += entry.attr.size ?? 0;
      }
    }
    return transferredBytes;
  }

  Future<void> _deleteRemoteEntryOnServer(
    FileClipboardEntry entry, {
    required int serverId,
  }) async {
    final files = await _filesFor(serverId);
    if (entry.isSymbolicLink) {
      await files.remove(entry.path);
    } else if (entry.isDirectory) {
      await _deleteRemoteDirectory(files, entry.path);
    } else {
      await files.remove(entry.path);
    }
    _notifyDirectoriesChanged([
      (serverId: serverId, directory: _parentRemotePath(entry.path)),
    ]);
  }

  Future<void> _extractRemoteArchive(
    FileClipboardEntry entry, {
    required int serverId,
    required String directory,
  }) async {
    if (!_isSupportedArchive(entry.name)) return;
    final command = entry.name.toLowerCase().endsWith('.zip')
        ? 'unzip -o -- ${_shellQuote(entry.name)}'
        : 'tar -xzf ${_shellQuote(entry.name)}';
    await _runRemoteUtility(
      serverId: serverId,
      directory: directory,
      title: 'fileManagerUnarchiving'.tr(args: [entry.name]),
      command: 'cd ${_shellQuote(directory)} && $command',
    );
  }

  Future<void> _archiveRemoteEntries(
    List<FileClipboardEntry> entries, {
    required int serverId,
    required String directory,
    required _ArchiveFormat format,
  }) async {
    if (entries.isEmpty) return;
    final files = await _filesFor(serverId);
    final extension = format == _ArchiveFormat.zip ? '.zip' : '.tar.gz';
    final archivePath = await _uniqueRemotePath(
      files,
      directory,
      entries.length == 1
          ? '${entries.first.name}$extension'
          : 'archive$extension',
    );
    final archiveName = archivePath.substring(archivePath.lastIndexOf('/') + 1);
    final names = entries.map((entry) => _shellQuote(entry.name)).join(' ');
    final command = format == _ArchiveFormat.zip
        ? 'zip -r -- ${_shellQuote(archiveName)} $names'
        : 'tar -czf ${_shellQuote(archiveName)} -- $names';
    await _runRemoteUtility(
      serverId: serverId,
      directory: directory,
      title: 'fileManagerArchiving'.tr(args: [archiveName]),
      command: 'cd ${_shellQuote(directory)} && $command',
    );
  }

  /// Runs a shell command on the server for the archive/unarchive actions.
  ///
  /// These are the file manager's only shell features: they need `zip`, `tar`
  /// and a working directory on the host, which the daemon's file API does not
  /// offer (it deliberately serves named operations, not a shell). A browser
  /// build therefore reports them unavailable instead of silently doing
  /// nothing, and the menu entries that call this are hidden there.
  Future<void> _runRemoteUtility({
    required int serverId,
    required String directory,
    required String title,
    required String command,
  }) async {
    if (_busy) return;
    final owner = ref.read(connectionManagerProvider).clientFor(serverId);
    if (owner == null) {
      showStyledSnackBar(
        message: 'fileManagerShellUnavailable'.tr(),
        title: 'fileManagerUtilityFailed'.tr(args: [title]),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
      return;
    }
    _runTransfer(
      title: title,
      totalBytes: null,
      pauseable: false,
      completeTitle: 'fileManagerUtilityCompleted'.tr(),
      failedTitle: 'fileManagerUtilityFailed'.tr(args: [title]),
      action: (controller, _) async {
        controller.throwIfCancelled();
        await ref.read(connectionManagerProvider).withClient(serverId, (
          client,
        ) async {
          final session = await client.execute(command);
          unawaited(
            controller.cancelled.then((_) {
              session.close();
            }),
          );
          final stdout = utf8.decoder.bind(session.stdout).join();
          final stderr = utf8.decoder.bind(session.stderr).join();
          await session.done;
          controller.throwIfCancelled();
          await stdout;
          final error = (await stderr).trim();
          if (session.exitCode != 0) {
            throw StateError(
              error.isEmpty ? 'fileManagerRemoteCommandFailed'.tr() : error,
            );
          }
        });
        _notifyDirectoriesChanged([(serverId: serverId, directory: directory)]);
      },
    );
  }

  void _moveOnSameServer(
    FileClipboardEntry entry, {
    required int serverId,
    required String targetDirectory,
    bool notify = true,
  }) {
    final sourceDir = _parentRemotePath(entry.path);
    if (sourceDir == targetDirectory) return;
    _runTransfer(
      title: 'fileManagerMoving'.tr(args: [entry.name]),
      totalBytes: null,
      pauseable: false,
      notify: notify,
      action: (controller, _) async {
        controller.throwIfCancelled();
        final files = await _filesFor(serverId);
        final destination = await _resolveRemoteDestination(
          files,
          targetDirectory,
          entry.name,
        );
        if (destination == null) throw const TaskSkipped();
        controller.throwIfCancelled();
        await _removeRemoteEntry(files, destination);
        await files.rename(entry.path, destination);
        _notifyDirectoriesChanged([
          (serverId: serverId, directory: sourceDir),
          (serverId: serverId, directory: targetDirectory),
        ]);
      },
    );
  }

  void _copyOnSameServer(
    FileClipboardEntry entry, {
    required int serverId,
    required String targetDirectory,
    bool notify = true,
  }) {
    _runTransfer(
      title: 'fileManagerCopying'.tr(args: [entry.name]),
      totalBytes: entry.isDirectory ? null : entry.size,
      pauseable: true,
      notify: notify,
      action: (controller, reportProgress) async {
        controller.throwIfCancelled();
        final files = await _filesFor(serverId);
        final destination = await _resolveRemoteDestination(
          files,
          targetDirectory,
          entry.name,
        );
        if (destination == null) throw const TaskSkipped();
        try {
          if (entry.isDirectory) {
            await _removeRemoteEntry(files, destination);
            await _streamRemoteDirectory(
              files,
              files,
              entry.path,
              destination,
              controller,
              reportProgress,
            );
          } else {
            await _streamRemoteFile(
              files,
              files,
              entry.path,
              destination,
              controller,
              reportProgress,
            );
          }
        } finally {
          if (controller.isCancelled) {
            try {
              if (entry.isDirectory) {
                await _deleteRemoteDirectory(files, destination);
              } else {
                await files.remove(destination);
              }
            } catch (_) {}
          }
        }
        _notifyDirectoriesChanged([
          (serverId: serverId, directory: targetDirectory),
        ]);
      },
    );
  }

  Future<void> _saveEntryToDevice(
    FileClipboardEntry entry, {
    bool notify = true,
    Future<void> Function()? onSuccess,
  }) async {
    // There is no local pane to download into: the entry is saved to the
    // device, which on the web hands the bytes to the browser itself.
    if (entry.isDirectory) {
      await _downloadDirectoryToDevice(
        entry.path,
        entry.name,
        notify: notify,
        onSuccess: onSuccess,
      );
    } else {
      await _downloadToDevice(
        entry.path,
        entry.name,
        notify: notify,
        onSuccess: onSuccess,
      );
    }
  }

  Future<void> _deleteSelection() async {
    final side = _focusedSide;
    if (side == null) return;
    final entries = _entriesForSelection(side);
    if (entries.isEmpty) return;
    await _deleteEntries(entries, confirm: true);
  }

  Future<void> _deleteEntries(
    List<FileClipboardEntry> entries, {
    required bool confirm,
    bool notify = true,
  }) async {
    if (entries.isEmpty) return;
    if (confirm) {
      final label = entries.length == 1
          ? entries.first.name
          : '${entries.length} items';
      final message = entries.length == 1 && entries.first.isDirectory
          ? 'This folder and its contents will be permanently removed.'
          : entries.length == 1
          ? 'This file will be permanently removed.'
          : 'Selected files and folders will be permanently removed.';
      final approved = await showMaidKitConfirmAlert(
        message,
        'Delete $label?',
        isDanger: true,
      );
      if (!approved || !mounted) return;
    }

    final title = entries.length == 1
        ? 'fileManagerDeleting'.tr(args: [entries.first.name])
        : 'fileManagerDeletingItems'.tr(args: ['${entries.length}']);

    _runTransfer(
      title: title,
      totalBytes: null,
      pauseable: true,
      notify: notify,
      completeTitle: 'fileManagerDeleted'.tr(),
      failedTitle: 'fileManagerDeleteFailed'.tr(),
      action: (controller, _) async {
        final touched = <({int serverId, String directory})>{};
        final deletedByServer = <int, Set<String>>{};
        try {
          for (final entry in entries) {
            await controller.waitIfPaused();
            final files = await _filesFor(entry.serverId);
            if (entry.isSymbolicLink) {
              await files.remove(entry.path);
            } else if (entry.isDirectory) {
              await _deleteRemoteDirectory(
                files,
                entry.path,
                controller: controller,
              );
            } else {
              await files.remove(entry.path);
            }
            touched.add((
              serverId: entry.serverId,
              directory: _parentRemotePath(entry.path),
            ));
            (deletedByServer[entry.serverId] ??= <String>{}).add(entry.path);
          }
        } finally {
          if (mounted && deletedByServer.isNotEmpty) {
            final clipboardNotifier = ref.read(fileClipboardProvider.notifier);
            for (final MapEntry(key: serverId, value: paths)
                in deletedByServer.entries) {
              clipboardNotifier.removeEntries(serverId, paths);
            }
            final deletedRemote =
                deletedByServer[widget.tab.serverId] ?? const <String>{};
            final deletedLeft = _leftServerId == null
                ? const <String>{}
                : (deletedByServer[_leftServerId!] ?? const <String>{});
            if (deletedRemote.isNotEmpty || deletedLeft.isNotEmpty) {
              setState(() {
                if (deletedRemote.isNotEmpty) {
                  _selectedRemotePaths = _selectedRemotePaths
                      .difference(deletedRemote)
                      .toSet();
                }
                if (deletedLeft.isNotEmpty) {
                  _selectedLeftPaths = _selectedLeftPaths
                      .difference(deletedLeft)
                      .toSet();
                }
              });
            }
          }
          if (touched.isNotEmpty) {
            _notifyDirectoriesChanged(touched);
          }
        }
      },
    );
  }

  Future<void> _uploadDroppedFiles(List<DropItem> items) async {
    for (final item in items) {
      // macOS hands a security-scoped bookmark alongside the path, which must
      // be held open until the last streamed read finishes — a dropped
      // folder's whole tree needs it. A browser hands over bytes and no
      // usable path.
      final bookmark = item.extraAppleBookmark;
      final hasSecurityScopedAccess =
          bookmark != null &&
          await DesktopDrop.instance.startAccessingSecurityScopedResource(
            bookmark: bookmark,
          );
      Future<void> releaseAccess() async {
        if (!hasSecurityScopedAccess) return;
        await DesktopDrop.instance.stopAccessingSecurityScopedResource(
          bookmark: bookmark,
        );
      }

      try {
        _uploadDropTree(await describeDropItem(item), onFinish: releaseAccess);
      } catch (error) {
        await releaseAccess();
        if (!mounted) return;
        showStyledSnackBar(
          message: error.toString(),
          title: 'fileManagerDropFailed'.tr(),
          icon: Symbols.error,
          accentColor: Theme.of(context).colorScheme.error,
        );
      }
    }
  }

  /// Queues [node] as one transfer task under the current remote directory.
  ///
  /// A folder is one task, not one per file: the tree is written depth-first
  /// and every file reports into the same progress, so a dropped tree shows its
  /// own size, speed and cancel control instead of flooding the queue with
  /// hundreds of entries.
  void _uploadDropTree(UploadNode node, {Future<void> Function()? onFinish}) {
    final targetDirectory = _remotePath;
    _runTransfer(
      title: 'fileManagerUploading'.tr(args: [node.name]),
      // An empty folder has nothing to measure, and a zero total would read as
      // a finished transfer.
      totalBytes: node.totalBytes > 0 ? node.totalBytes : null,
      onFinish: onFinish,
      action: (controller, reportProgress) async {
        final files = await _files();
        final target = await _resolveRemoteDestination(
          files,
          targetDirectory,
          node.name,
          conflictMode: _kDropConflictMode,
        );
        if (target == null) throw const TaskSkipped();
        var transferredBytes = 0;
        try {
          await uploadNode(
            files,
            node,
            target,
            control: controller,
            onBytes: (bytes) => reportProgress(transferredBytes += bytes),
            removeExisting: (path) => _removeRemoteEntry(files, path),
          );
        } finally {
          if (controller.isCancelled) {
            try {
              await _removeRemoteEntry(files, target);
            } catch (_) {}
          }
        }
        _notifyDirectoriesChanged([
          (serverId: widget.tab.serverId, directory: targetDirectory),
        ]);
      },
    );
  }

  Future<void> _downloadToDevice(
    String remotePath,
    String filename, {
    bool notify = true,
    Future<void> Function()? onSuccess,
  }) async {
    // A browser has no temporary directory to stage into and no path to hand a
    // save dialog: the bytes go straight to the browser's own download, which
    // is what file_saver does with `bytes` on the web. Off the web the file is
    // staged on disk so a large download never has to fit in memory.
    final staging = kIsWeb
        ? null
        : await Directory.systemTemp.createTemp('maidkit-download-');
    final temporaryFile = staging == null
        ? null
        : File('${staging.path}$platformPathSeparator$filename');
    _runTransfer(
      title: 'fileManagerDownloading'.tr(args: [filename]),
      totalBytes: null,
      notify: notify,
      action: (controller, reportProgress) async {
        final files = await _files();
        final remoteFile = await files.open(
          remotePath,
          mode: SftpFileOpenMode.read,
        );
        final buffer = kIsWeb ? BytesBuilder(copy: false) : null;
        try {
          final sink = temporaryFile?.openWrite();
          try {
            var transferredBytes = 0;
            await pumpRemoteFile(
              remoteFile,
              controller,
              abandon: () => _abandonFiles(files),
              onChunk: (chunk) async {
                await controller.waitIfPaused();
                if (buffer != null) {
                  buffer.add(chunk);
                } else {
                  sink!.add(chunk);
                }
                transferredBytes += chunk.length;
                reportProgress(transferredBytes);
                if (sink != null &&
                    transferredBytes % (1024 * 1024) < chunk.length) {
                  await sink.flush();
                }
              },
            );
          } finally {
            await sink?.close();
          }
        } finally {
          await _closeRemoteFile(remoteFile);
        }
        controller.throwIfCancelled();
        await FileSaver.instance.saveAs(
          name: filename,
          bytes: buffer?.takeBytes(),
          filePath: temporaryFile?.path,
          includeExtension: false,
          mimeType: MimeType.other,
        );
      },
      onSuccess: onSuccess,
      onFinish: () async {
        try {
          await staging?.delete(recursive: true);
        } catch (_) {}
      },
    );
  }

  Future<void> _downloadDirectoryToDevice(
    String remotePath,
    String name, {
    bool notify = true,
    Future<void> Function()? onSuccess,
  }) async {
    // A browser builds the zip in memory and hands the bytes to its own
    // download; off the web the tree is staged on disk and zipped there, so a
    // large directory is never held in memory.
    final staging = kIsWeb
        ? null
        : await Directory.systemTemp.createTemp('maidkit-download-');
    final stagedDirectory = staging == null
        ? null
        : Directory('${staging.path}$platformPathSeparator$name');
    final archiveFile = staging == null
        ? null
        : File('${staging.path}/$name.zip');
    _runTransfer(
      title: 'fileManagerDownloading'.tr(args: [name]),
      totalBytes: null,
      notify: notify,
      action: (controller, reportProgress) async {
        final files = await _files();
        if (stagedDirectory != null) {
          await _downloadRemoteDirectory(
            files,
            remotePath,
            stagedDirectory,
            controller: controller,
            reportProgress: reportProgress,
          );
          controller.throwIfCancelled();
          await ZipFileEncoder().zipDirectory(
            stagedDirectory,
            filename: archiveFile!.path,
          );
          controller.throwIfCancelled();
          await FileSaver.instance.saveAs(
            name: '$name.zip',
            filePath: archiveFile.path,
            includeExtension: false,
            mimeType: MimeType.zip,
          );
          return;
        }
        final archive = Archive();
        await _archiveRemoteDirectory(
          files,
          remotePath,
          archive,
          prefix: '',
          controller: controller,
          reportProgress: reportProgress,
        );
        controller.throwIfCancelled();
        final bytes = Uint8List.fromList(ZipEncoder().encode(archive));
        controller.throwIfCancelled();
        await FileSaver.instance.saveAs(
          name: '$name.zip',
          bytes: bytes,
          includeExtension: false,
          mimeType: MimeType.zip,
        );
      },
      onSuccess: onSuccess,
      onFinish: () async {
        try {
          await staging?.delete(recursive: true);
        } catch (_) {}
      },
    );
  }

  /// Fills [archive] with the remote tree under [remotePath], the in-memory
  /// counterpart of [_downloadRemoteDirectory] that a browser uses because it
  /// has nowhere to stage files.
  Future<void> _archiveRemoteDirectory(
    RemoteFileClient files,
    String remotePath,
    Archive archive, {
    required String prefix,
    TaskControl? controller,
    void Function(int)? reportProgress,
  }) async {
    await controller?.waitIfPaused();
    final entries = await files.listdir(remotePath);
    for (final entry in entries) {
      if (entry.filename == '.' || entry.filename == '..') continue;
      await controller?.waitIfPaused();
      final childRemote = _joinRemotePath(remotePath, entry.filename);
      final childName = prefix.isEmpty
          ? entry.filename
          : '$prefix/${entry.filename}';

      if (entry.attr.isDirectory) {
        await _archiveRemoteDirectory(
          files,
          childRemote,
          archive,
          prefix: childName,
          controller: controller,
          reportProgress: reportProgress,
        );
      } else if (entry.attr.isFile) {
        final remoteFile = await files.open(
          childRemote,
          mode: SftpFileOpenMode.read,
        );
        try {
          final bytes = await remoteFile.readBytes();
          archive.addFile(ArchiveFile(childName, bytes.length, bytes));
        } finally {
          await remoteFile.close();
        }
      }
    }
  }

  /// Downloads the remote tree under [remotePath] into a staging directory
  /// on disk, so a large directory download never has to fit in memory.
  Future<int> _downloadRemoteDirectory(
    RemoteFileClient files,
    String remotePath,
    Directory local, {
    TaskControl? controller,
    void Function(int)? reportProgress,
    int transferredBytes = 0,
  }) async {
    await controller?.waitIfPaused();
    await local.create(recursive: true);
    final entries = await files.listdir(remotePath);
    for (final entry in entries) {
      if (entry.filename == '.' || entry.filename == '..') continue;
      await controller?.waitIfPaused();
      final childRemote = _joinRemotePath(remotePath, entry.filename);
      final childLocal = local.uri.resolve(entry.filename).toFilePath();
      if (entry.attr.isDirectory) {
        transferredBytes = await _downloadRemoteDirectory(
          files,
          childRemote,
          Directory(childLocal),
          controller: controller,
          reportProgress: reportProgress,
          transferredBytes: transferredBytes,
        );
      } else if (entry.attr.isFile) {
        final remoteFile = await files.open(
          childRemote,
          mode: SftpFileOpenMode.read,
        );
        try {
          final sink = File(childLocal).openWrite();
          try {
            await pumpRemoteFile(
              remoteFile,
              controller,
              length: entry.attr.size,
              abandon: () => _abandonFiles(files),
              onChunk: (chunk) async {
                await controller?.waitIfPaused();
                sink.add(chunk);
                transferredBytes += chunk.length;
                reportProgress?.call(transferredBytes);
              },
            );
          } finally {
            await sink.close();
          }
        } finally {
          await _closeRemoteFile(remoteFile);
        }
      }
    }
    return transferredBytes;
  }

  Future<void> _deleteRemoteDirectory(
    RemoteFileClient files,
    String path, {
    TaskControl? controller,
  }) async {
    await controller?.waitIfPaused();
    final entries = await files.listdir(path);
    for (final entry in entries) {
      if (entry.filename == '.' || entry.filename == '..') continue;
      await controller?.waitIfPaused();
      final child = _joinRemotePath(path, entry.filename);
      if (entry.attr.isDirectory) {
        await _deleteRemoteDirectory(files, child, controller: controller);
      } else {
        await files.remove(child);
      }
    }
    await controller?.waitIfPaused();
    await files.rmdir(path);
  }

  /// Asks the user how to resolve a name conflict during a transfer.
  Future<_TransferConflictChoice> _askConflict(String name) async {
    final choice = await showMaidKitOverlayDialog<_TransferConflictChoice>(
      barrierDismissible: false,
      builder: (context, close) => ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: kMaidKitDialogMaxWidth),
        child: AlertDialog(
          title: Text('fileManagerOverwriteTitle'.tr()),
          content: Text('fileManagerOverwriteMessage'.tr(args: [name])),
          actions: [
            TextButton(
              onPressed: () => close(_TransferConflictChoice.skip),
              child: Text('fileManagerSkip'.tr()),
            ),
            TextButton(
              onPressed: () => close(_TransferConflictChoice.keepBoth),
              child: Text('fileManagerKeepBoth'.tr()),
            ),
            FilledButton(
              onPressed: () => close(_TransferConflictChoice.overwrite),
              child: Text('fileManagerOverwrite'.tr()),
            ),
          ],
        ),
      ),
    );
    return choice ?? _TransferConflictChoice.skip;
  }

  /// Resolves where [name] should land inside [directory] on the remote side,
  /// honoring [conflictMode] when given and the configured transfer mode
  /// otherwise.
  Future<String?> _resolveRemoteDestination(
    RemoteFileClient files,
    String directory,
    String name, {
    TransferConflictMode? conflictMode,
  }) async {
    final candidate = _joinRemotePath(directory, name);
    if (!await _remoteExists(files, candidate)) return candidate;
    switch (conflictMode ?? _conflictMode) {
      case TransferConflictMode.rename:
        return _uniqueRemotePath(files, directory, name);
      case TransferConflictMode.overwrite:
        return candidate;
      case TransferConflictMode.ask:
        switch (await _askConflict(name)) {
          case _TransferConflictChoice.overwrite:
            return candidate;
          case _TransferConflictChoice.keepBoth:
            return _uniqueRemotePath(files, directory, name);
          case _TransferConflictChoice.skip:
            return null;
        }
    }
  }

  /// Removes an existing remote entry so a move or directory transfer can
  /// replace it. No-op when nothing exists at [path].
  Future<void> _removeRemoteEntry(RemoteFileClient files, String path) async {
    try {
      final linkAttrs = await files.stat(path, followLink: false);
      if (linkAttrs.isSymbolicLink) {
        await files.remove(path);
        return;
      }
      if (linkAttrs.isDirectory) {
        await _deleteRemoteDirectory(files, path);
      } else {
        await files.remove(path);
      }
    } catch (_) {
      // Nothing to replace (or already gone); the transfer itself reports
      // real failures.
    }
  }

  Future<String> _uniqueRemotePath(
    RemoteFileClient files,
    String directory,
    String name,
  ) async {
    var candidate = _joinRemotePath(directory, name);
    if (!await _remoteExists(files, candidate)) return candidate;
    final dot = name.lastIndexOf('.');
    final hasExtension = dot > 0 && !name.startsWith('.');
    final stem = hasExtension ? name.substring(0, dot) : name;
    final extension = hasExtension ? name.substring(dot) : '';
    var index = 1;
    while (true) {
      candidate = _joinRemotePath(directory, '$stem ($index)$extension');
      if (!await _remoteExists(files, candidate)) return candidate;
      index += 1;
    }
  }

  Future<bool> _remoteExists(RemoteFileClient files, String path) async {
    try {
      await files.stat(path);
      return true;
    } catch (_) {
      return false;
    }
  }

  /// Hands a transfer to the app-wide task queue and returns immediately.
  ///
  /// The one-at-a-time drain, the 250 ms progress throttle, speed sampling and
  /// the pause/cancel control all live in [TaskProgressNotifier], so a file
  /// copy is just an [AppTaskRequest] there — the same machinery the top bar's
  /// background tasks panel renders.
  void _runTransfer({
    required String title,
    required int? totalBytes,
    required Future<void> Function(TaskControl, TaskProgressReport) action,
    bool pauseable = true,
    bool notify = true,
    String? completeTitle,
    String? failedTitle,
    Future<void> Function()? onSuccess,
    Future<void> Function()? onFinish,
  }) {
    // The queue defers its drain, so `id` is assigned before any callback can
    // read it, and the tab is marked busy before the action starts.
    late final String id;
    id = ref
        .read(taskProgressProvider.notifier)
        .run(
          AppTaskRequest(title: title, totalBytes: totalBytes, action: action),
          pauseable: pauseable,
          onSuccess: onSuccess,
          onComplete: () {
            if (notify && mounted) {
              showStyledSnackBar(
                message: title,
                title: completeTitle ?? 'fileManagerTransferComplete'.tr(),
                icon: Symbols.check_circle,
                accentColor: Theme.of(context).colorScheme.primary,
              );
            }
          },
          onError: (error) {
            if (!notify || !mounted) return;
            showStyledSnackBar(
              message: error.toString(),
              title: failedTitle ?? 'fileManagerTransferFailed'.tr(),
              icon: Symbols.error,
              accentColor: Theme.of(context).colorScheme.error,
            );
          },
          onFinish: () async {
            if (mounted) setState(() => _transferIds.remove(id));
            await onFinish?.call();
          },
        );
    // Transfers signal busy through [_transferIds] — the queue is shared, so a
    // transfer still queued behind another one must already block a rename in
    // this tab's directory.
    setState(() => _transferIds.add(id));
  }

  Future<RemoteFileClient> _files() {
    final owner = ref
        .read(connectionManagerProvider)
        .clientFor(widget.tab.serverId);
    final cached = _fileClient;
    if (cached != null && identical(_fileClientOwner, owner)) return cached;
    if (cached != null) unawaited(_closeFileClient(cached));
    final next = _openFileClient(widget.tab.serverId, owner);
    _fileClient = next;
    _fileClientOwner = owner;
    return next;
  }

  Future<void> _editLeft(SftpName entry) async {
    final server = await _serverById(_leftServerId ?? widget.tab.serverId);
    if (server == null) return;
    final path = _joinRemotePath(_leftRemotePath, entry.filename);
    try {
      validateOpenableFileSize(entry.attr.size, path, fileName: entry.filename);
    } catch (error) {
      if (!mounted) return;
      showMaidKitErrorAlert(
        error,
        title: 'fileManagerCouldNotOpen'.tr(args: [entry.filename]),
      );
      return;
    }
    ref
        .read(terminalTabsProvider.notifier)
        .openFileEditor(
          server: server,
          path: path,
          fileName: entry.filename,
          isRemote: true,
        );
  }

  Future<void> _editRemote(SftpName entry) async {
    final server = _serverForTab();
    if (server == null) return;
    final path = _joinRemotePath(_remotePath, entry.filename);
    try {
      validateOpenableFileSize(entry.attr.size, path, fileName: entry.filename);
    } catch (error) {
      if (!mounted) return;
      showMaidKitErrorAlert(
        error,
        title: 'fileManagerCouldNotOpen'.tr(args: [entry.filename]),
      );
      return;
    }
    ref
        .read(terminalTabsProvider.notifier)
        .openFileEditor(
          server: server,
          path: path,
          fileName: entry.filename,
          isRemote: true,
        );
  }

  Future<void> _openInExternalEditor(
    SftpName entry, {
    required bool isLeft,
  }) async {
    if (!isDesktopPlatform) return;
    final server = isLeft
        ? await _serverById(_leftServerId ?? widget.tab.serverId)
        : _serverForTab();
    if (server == null) return;
    final path = _joinRemotePath(
      isLeft ? _leftRemotePath : _remotePath,
      entry.filename,
    );
    try {
      ref
          .read(terminalTabsProvider.notifier)
          .openFileEditor(
            server: server,
            path: path,
            fileName: entry.filename,
            isRemote: true,
          );
      await ref
          .read(externalFileSyncProvider.notifier)
          .openAndWatch(
            server: server,
            remotePath: path,
            fileName: entry.filename,
          );
    } catch (error) {
      if (!mounted) return;
      showMaidKitErrorAlert(error, title: 'fileEditorExternalOpenFailed'.tr());
    }
  }

  String _openActionLabel(String fileName) {
    final kind = classifyFileViewKind(fileName);
    if (kind == FileViewKind.image || kind == FileViewKind.binary) {
      return 'fileManagerPreview'.tr();
    }
    return 'fileManagerEdit'.tr();
  }

  Server? _serverForTab() {
    final servers = ref.read(serversProvider).asData?.value ?? const [];
    final server = servers
        .where((item) => item.id == widget.tab.serverId)
        .firstOrNull;
    if (server == null && mounted) {
      showStyledSnackBar(
        message: 'The server for this file session is no longer available.',
        title: 'fileManagerCouldNotOpen'.tr(args: ['']),
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return server;
  }

  Menu _remoteEntryMenu(SftpName entry, int index) {
    final selected = _entriesForSelection(_FileSide.remote);
    final path = _joinRemotePath(_remotePath, entry.filename);
    final entries = selected.isEmpty
        ? [_clipboardEntryForRemote(entry)]
        : selected;
    final onlyThis = entries.length == 1 && entries.first.path == path;
    final isDirectory = entry.attr.isDirectory;
    final busy = _busy;
    final canPaste = _canPasteInto(_FileSide.remote);
    final transferLabel = entries.length == 1
        ? 'Download to local'
        : 'Download ${entries.length} items';
    return Menu(
      children: [
        if (onlyThis && isDirectory)
          MenuAction(
            title: 'fileManagerOpen'.tr(),
            callback: () => _openRemote(entry),
          ),
        if (onlyThis && entry.attr.isFile)
          MenuAction(
            title: _openActionLabel(entry.filename),
            callback: () => _editRemote(entry),
          ),
        if (onlyThis && entry.attr.isFile && isDesktopPlatform)
          MenuAction(
            title: 'fileEditorOpenExternal'.tr(),
            callback: () => _openInExternalEditor(entry, isLeft: false),
          ),
        MenuAction(
          title: transferLabel,
          callback: () async {
            _ensureRemoteContextSelection(entry, index);
            for (final item in _entriesForSelection(_FileSide.remote)) {
              await _saveEntryToDevice(item);
            }
          },
        ),
        MenuSeparator(),
        if (onlyThis &&
            !entry.attr.isDirectory &&
            _isSupportedArchive(entry.filename))
          MenuAction(
            title: 'fileManagerUnarchiveHere'.tr(),
            attributes: MenuActionAttributes(disabled: busy),
            callback: () => _extractRemoteArchive(
              entries.first,
              serverId: widget.tab.serverId,
              directory: _remotePath,
            ),
          ),
        MenuAction(
          title: 'fileManagerArchiveAsZip'.tr(),
          attributes: MenuActionAttributes(disabled: busy),
          callback: () => _archiveRemoteEntries(
            entries,
            serverId: widget.tab.serverId,
            directory: _remotePath,
            format: _ArchiveFormat.zip,
          ),
        ),
        MenuAction(
          title: 'fileManagerArchiveAsTarGz'.tr(),
          attributes: MenuActionAttributes(disabled: busy),
          callback: () => _archiveRemoteEntries(
            entries,
            serverId: widget.tab.serverId,
            directory: _remotePath,
            format: _ArchiveFormat.tarGzip,
          ),
        ),
        MenuSeparator(),
        MenuAction(
          title: 'commonCopy'.tr(),
          activator: const SingleActivator(LogicalKeyboardKey.keyC, meta: true),
          callback: () {
            _ensureRemoteContextSelection(entry, index);
            _setClipboard(FileClipboardMode.copy);
          },
        ),
        MenuAction(
          title: 'fileManagerCut'.tr(),
          activator: const SingleActivator(LogicalKeyboardKey.keyX, meta: true),
          callback: () {
            _ensureRemoteContextSelection(entry, index);
            _setClipboard(FileClipboardMode.cut);
          },
        ),
        MenuAction(
          title: 'fileManagerPaste'.tr(),
          attributes: MenuActionAttributes(disabled: !canPaste),
          activator: const SingleActivator(LogicalKeyboardKey.keyV, meta: true),
          callback: () => _pasteInto(_FileSide.remote),
        ),
        if (onlyThis)
          MenuAction(
            title: 'fileManagerRename'.tr(),
            attributes: MenuActionAttributes(disabled: busy),
            callback: () {
              _ensureRemoteContextSelection(entry, index);
              _renameEntry(_clipboardEntryForRemote(entry));
            },
          ),
        MenuSeparator(),
        MenuAction(
          title: entries.length == 1
              ? 'commonDelete'.tr()
              : 'Delete ${entries.length}',
          attributes: MenuActionAttributes(destructive: true, disabled: busy),
          activator: const SingleActivator(LogicalKeyboardKey.backspace),
          callback: () {
            _ensureRemoteContextSelection(entry, index);
            _deleteSelection();
          },
        ),
      ],
    );
  }

  Menu _leftEntryMenu(SftpName entry, int index) {
    final selected = _entriesForSelection(_FileSide.left);
    final path = _joinRemotePath(_leftRemotePath, entry.filename);
    final entries = selected.isEmpty
        ? [_clipboardEntryForLeft(entry)]
        : selected;
    final onlyThis = entries.length == 1 && entries.first.path == path;
    final busy = _busy;
    return Menu(
      children: [
        if (onlyThis && entry.attr.isDirectory)
          MenuAction(
            title: 'fileManagerOpen'.tr(),
            callback: () async {
              _ensureLeftContextSelection(entry, index);
              setState(() {
                _leftRemotePath = path;
                _selectedLeftPaths = {};
              });
              await _refreshLeftRemote();
            },
          ),
        if (onlyThis && entry.attr.isFile)
          MenuAction(
            title: _openActionLabel(entry.filename),
            callback: () => _editLeft(entry),
          ),
        if (onlyThis && entry.attr.isFile && isDesktopPlatform)
          MenuAction(
            title: 'fileEditorOpenExternal'.tr(),
            callback: () => _openInExternalEditor(entry, isLeft: true),
          ),
        MenuAction(
          title: entries.length == 1
              ? 'fileManagerTransferToServer'.tr(args: [widget.tab.serverName])
              : 'fileManagerTransferItemsToServer'.tr(
                  args: ['${entries.length}', widget.tab.serverName],
                ),
          callback: () async {
            _ensureLeftContextSelection(entry, index);
            for (final item in _entriesForSelection(_FileSide.left)) {
              await _transferBetweenServers(
                item,
                sourceServerId: _leftServerId!,
                targetServerId: widget.tab.serverId,
                targetDirectory: _remotePath,
              );
            }
          },
        ),
        MenuSeparator(),
        if (onlyThis &&
            !entry.attr.isDirectory &&
            _isSupportedArchive(entry.filename))
          MenuAction(
            title: 'fileManagerUnarchiveHere'.tr(),
            attributes: MenuActionAttributes(disabled: busy),
            callback: () => _extractRemoteArchive(
              entries.first,
              serverId: _leftServerId!,
              directory: _leftRemotePath,
            ),
          ),
        MenuAction(
          title: 'fileManagerArchiveAsZip'.tr(),
          attributes: MenuActionAttributes(disabled: busy),
          callback: () => _archiveRemoteEntries(
            entries,
            serverId: _leftServerId!,
            directory: _leftRemotePath,
            format: _ArchiveFormat.zip,
          ),
        ),
        MenuAction(
          title: 'fileManagerArchiveAsTarGz'.tr(),
          attributes: MenuActionAttributes(disabled: busy),
          callback: () => _archiveRemoteEntries(
            entries,
            serverId: _leftServerId!,
            directory: _leftRemotePath,
            format: _ArchiveFormat.tarGzip,
          ),
        ),
        MenuSeparator(),
        MenuAction(
          title: 'commonCopy'.tr(),
          activator: const SingleActivator(LogicalKeyboardKey.keyC, meta: true),
          callback: () {
            _ensureLeftContextSelection(entry, index);
            _setClipboard(FileClipboardMode.copy);
          },
        ),
        MenuAction(
          title: 'fileManagerCut'.tr(),
          activator: const SingleActivator(LogicalKeyboardKey.keyX, meta: true),
          callback: () {
            _ensureLeftContextSelection(entry, index);
            _setClipboard(FileClipboardMode.cut);
          },
        ),
        MenuAction(
          title: 'fileManagerPaste'.tr(),
          attributes: MenuActionAttributes(
            disabled: !_canPasteInto(_FileSide.left),
          ),
          activator: const SingleActivator(LogicalKeyboardKey.keyV, meta: true),
          callback: () => _pasteInto(_FileSide.left),
        ),
        if (onlyThis)
          MenuAction(
            title: 'fileManagerRename'.tr(),
            attributes: MenuActionAttributes(disabled: busy),
            callback: () {
              _ensureLeftContextSelection(entry, index);
              _renameEntry(_clipboardEntryForLeft(entry));
            },
          ),
        MenuSeparator(),
        MenuAction(
          title: entries.length == 1
              ? 'commonDelete'.tr()
              : 'Delete ${entries.length}',
          attributes: MenuActionAttributes(destructive: true, disabled: busy),
          activator: const SingleActivator(LogicalKeyboardKey.backspace),
          callback: () {
            _ensureLeftContextSelection(entry, index);
            _deleteSelection();
          },
        ),
      ],
    );
  }

  Menu _paneBackgroundMenu(_FileSide side) {
    final canPaste = _canPasteInto(side);
    final isLeft = side == _FileSide.left;
    final canGoUp = isLeft ? _leftRemotePath != '/' : _remotePath != '/';
    return Menu(
      children: [
        MenuAction(
          title: 'fileManagerCreateFolder'.tr(),
          attributes: MenuActionAttributes(disabled: _busy),
          callback: () => _createFolder(side),
        ),
        MenuAction(
          title: 'fileManagerPaste'.tr(),
          attributes: MenuActionAttributes(disabled: !canPaste),
          activator: const SingleActivator(LogicalKeyboardKey.keyV, meta: true),
          callback: () => _pasteInto(side),
        ),
        MenuSeparator(),
        MenuAction(
          title: 'fileManagerGoUp'.tr(),
          attributes: MenuActionAttributes(disabled: !canGoUp),
          callback: () {
            if (isLeft) {
              _openLeftRemotePath(_parentRemotePath(_leftRemotePath));
            } else {
              _goUpRemote();
            }
          },
        ),
        MenuAction(
          title: 'commonRefresh'.tr(),
          callback: () {
            if (isLeft) {
              unawaited(_refreshLeftRemote());
            } else {
              unawaited(_refreshRemote());
            }
          },
        ),
      ],
    );
  }

  /// True when a text field (path bar, etc.) should own typing shortcuts.
  bool get _isTextInputFocused {
    if (_leftRemotePathFocusNode.hasFocus) return true;
    if (_remotePathFocusNode.hasFocus) return true;
    final primary = FocusManager.instance.primaryFocus;
    if (primary == null || primary.context == null) return false;
    // TextField / EditableText own the primary focus while editing.
    return primary.context!.widget is EditableText ||
        primary.context!.findAncestorWidgetOfExactType<EditableText>() != null;
  }

  /// Whether the left pane is shown and can receive focus.
  ///
  /// The left pane only exists once a second server is chosen, and a narrow
  /// layout shows the right pane alone.
  bool get _canFocusLeftPane =>
      _leftIsRemote && !_isNarrowLayout && !_leftCollapsed;

  double _clampPaneSplitRatio(double ratio, double availableWidth) {
    if (availableWidth <= 0) return 0.5;
    final minimumRatio = math.min(0.5, _minimumPaneWidth / availableWidth);
    return ratio.clamp(minimumRatio, 1.0 - minimumRatio).toDouble();
  }

  void _collapseLeftPane() {
    if (_isNarrowLayout) return;
    setState(() {
      _leftCollapsed = true;
      _remoteCollapsed = false;
      _paneSplitRatio = 0.5;
      if (_focusedSide == _FileSide.left) _focusedSide = _FileSide.remote;
      if (_dropTargetSide == _FileSide.left) _dropTargetSide = null;
    });
  }

  void _collapseRemotePane() {
    if (_isNarrowLayout) return;
    setState(() {
      _leftCollapsed = false;
      _remoteCollapsed = true;
      _paneSplitRatio = 0.5;
      if (_focusedSide == _FileSide.remote) _focusedSide = _FileSide.left;
      if (_dropTargetSide == _FileSide.remote) _dropTargetSide = null;
    });
  }

  void _expandLeftPane() {
    setState(() {
      _leftCollapsed = false;
      _paneSplitRatio = 0.5;
    });
  }

  void _expandRemotePane() {
    setState(() {
      _remoteCollapsed = false;
      _paneSplitRatio = 0.5;
    });
  }

  void _startPaneResize() {
    _paneDragRatio = _paneSplitRatio;
  }

  void _resizePanes(DragUpdateDetails details, double availableWidth) {
    if (availableWidth <= 0) return;
    final next =
        (_paneDragRatio ?? _paneSplitRatio) + details.delta.dx / availableWidth;
    _paneDragRatio = next;
    if (next <= _paneCollapseThreshold) {
      _paneDragRatio = null;
      _collapseLeftPane();
      return;
    }
    if (next >= 1.0 - _paneCollapseThreshold) {
      _paneDragRatio = null;
      _collapseRemotePane();
      return;
    }
    setState(() {
      _paneSplitRatio = _clampPaneSplitRatio(next, availableWidth);
    });
  }

  void _endPaneResize() {
    _paneDragRatio = null;
  }

  int _displayedLength(_FileSide side) => side == _FileSide.left
      ? _displayedLeftRemoteEntries.length
      : _displayedRemoteEntries.length;

  bool _canGoUpForSide(_FileSide side) =>
      side == _FileSide.left ? _leftRemotePath != '/' : _remotePath != '/';

  int? _selectionIndex(_FileSide side) {
    if (side == _FileSide.left) {
      final anchor = _leftAnchorIndex;
      if (anchor != null && anchor >= 0 && anchor < _displayedLength(side)) {
        return anchor;
      }
      for (var i = 0; i < _displayedLeftRemoteEntries.length; i++) {
        final path = _joinRemotePath(
          _leftRemotePath,
          _displayedLeftRemoteEntries[i].filename,
        );
        if (_selectedLeftPaths.contains(path)) return i;
      }
      return null;
    }
    final anchor = _remoteAnchorIndex;
    if (anchor != null &&
        anchor >= 0 &&
        anchor < _displayedRemoteEntries.length) {
      return anchor;
    }
    for (var i = 0; i < _displayedRemoteEntries.length; i++) {
      final path = _joinRemotePath(
        _remotePath,
        _displayedRemoteEntries[i].filename,
      );
      if (_selectedRemotePaths.contains(path)) return i;
    }
    return null;
  }

  void _selectIndex(_FileSide side, int index, {bool range = false}) {
    final displayed = side == _FileSide.left
        ? _displayedLeftRemoteEntries
        : _displayedRemoteEntries;
    if (index < 0 || index >= displayed.length) return;
    if (side == _FileSide.left) {
      _selectLeft(displayed[index], index: index, range: range);
    } else {
      _selectRemote(displayed[index], index: index, range: range);
    }
  }

  void _moveSelectionInSide(int delta, {required bool range}) {
    _requestShortcutFocus();
    final side = _focusedSide ?? _FileSide.remote;
    final length = _displayedLength(side);
    if (length == 0) return;
    final current = _selectionIndex(side);
    if (current == null) {
      final index = delta > 0 ? 0 : length - 1;
      _selectIndex(side, index);
      _scrollToIndex(side, index);
      return;
    }
    var index = current + delta;
    if (index < 0) index = 0;
    if (index >= length) index = length - 1;
    if (!range && index == current) return;
    _selectIndex(side, index, range: range);
    _scrollToIndex(side, index);
  }

  void _selectBoundary({required bool first}) {
    _requestShortcutFocus();
    final side = _focusedSide ?? _FileSide.remote;
    final length = _displayedLength(side);
    if (length == 0) return;
    final index = first ? 0 : length - 1;
    _selectIndex(side, index);
    _scrollToIndex(side, index);
  }

  void _scrollToIndex(_FileSide side, int index) {
    final controller = side == _FileSide.left
        ? _leftRemoteListController
        : _rightRemoteListController;
    if (!controller.hasClients) return;
    final position = controller.position;
    final rowOffset = _canGoUpForSide(side) ? 1 : 0;
    final top = (index + rowOffset) * _kFileRowExtent;
    final bottom = top + _kFileRowExtent;
    final viewport = position.viewportDimension;
    if (top < position.pixels) {
      position.jumpTo(top < 0 ? 0 : top);
    } else if (bottom > position.pixels + viewport) {
      position.jumpTo((bottom - viewport).clamp(0.0, position.maxScrollExtent));
    }
  }

  void _goUpFocusedSide() {
    _requestShortcutFocus();
    if (_focusedSide == _FileSide.left) {
      if (_leftRemotePath == '/') return;
      _openLeftRemotePath(_parentRemotePath(_leftRemotePath));
      return;
    }
    unawaited(_goUpRemote());
  }

  void _openLeftRemotePath(String path) {
    _pushLeftHistory();
    setState(() {
      _leftRemotePath = path;
      _selectedLeftPaths = {};
      _leftAnchorIndex = null;
      _focusedSide = _FileSide.left;
    });
    unawaited(_refreshLeftRemote());
  }

  void _openFocusedSelection() {
    _requestShortcutFocus();
    final side = _focusedSide;
    if (side == null) return;
    final entry = _entriesForSelection(side).firstOrNull;
    if (entry == null) return;
    if (entry.isDirectory) {
      if (side == _FileSide.left) {
        _openLeftRemotePath(entry.path);
      } else {
        unawaited(_userNavigateRemote(entry.path));
      }
      return;
    }
    if (side == _FileSide.left) {
      final match = _leftRemoteEntries
          .where(
            (item) =>
                _joinRemotePath(_leftRemotePath, item.filename) == entry.path,
          )
          .firstOrNull;
      if (match != null && match.attr.isFile) unawaited(_editLeft(match));
      return;
    }
    final remoteMatch = _remoteEntries
        .where(
          (item) => _joinRemotePath(_remotePath, item.filename) == entry.path,
        )
        .firstOrNull;
    if (remoteMatch != null && remoteMatch.attr.isFile) {
      unawaited(_editRemote(remoteMatch));
    }
  }

  void _renameFocusedSelection() {
    _requestShortcutFocus();
    final side = _focusedSide;
    if (side == null) return;
    final entries = _entriesForSelection(side);
    if (entries.length != 1) return;
    unawaited(_renameEntry(entries.first));
  }

  void _refreshFocusedPane() {
    final side = _focusedSide ?? _FileSide.remote;
    if (side == _FileSide.left) {
      unawaited(_refreshLeftRemote());
    } else {
      unawaited(_refreshRemote());
    }
  }

  void _focusPathBar() {
    final focusLeft = _focusedSide == _FileSide.left && _leftIsRemote;
    _beginPathEdit(focusLeft ? _FileSide.left : _FileSide.remote);
  }

  KeyEventResult _handleKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    // Let path bar and other text fields handle select-all, delete, paste, etc.
    if (_isTextInputFocused) return KeyEventResult.ignored;

    final isMeta =
        HardwareKeyboard.instance.isMetaPressed ||
        HardwareKeyboard.instance.isControlPressed;
    final isShift = HardwareKeyboard.instance.isShiftPressed;
    final logical = event.logicalKey;

    if (isMeta) {
      if (logical == LogicalKeyboardKey.keyA) {
        _selectAllOnFocusedSide();
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyC) {
        _setClipboard(FileClipboardMode.copy);
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyX) {
        _setClipboard(FileClipboardMode.cut);
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyV) {
        final side = _focusedSide;
        if (side != null) _pasteInto(side);
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyN) {
        unawaited(_createFolder(_focusedSide ?? _FileSide.remote));
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyR) {
        _refreshFocusedPane();
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.keyL) {
        _focusPathBar();
        return KeyEventResult.handled;
      }
      if (isShift && logical == LogicalKeyboardKey.period) {
        _toggleHiddenFiles(_focusedSide ?? _FileSide.remote);
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.arrowUp) {
        _goUpFocusedSide();
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.arrowDown) {
        _openFocusedSelection();
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.arrowLeft) {
        if (_canFocusLeftPane) _focusSide(_FileSide.left);
        return KeyEventResult.handled;
      }
      if (logical == LogicalKeyboardKey.arrowRight) {
        _focusSide(_FileSide.remote);
        return KeyEventResult.handled;
      }
    }
    if (logical == LogicalKeyboardKey.arrowUp ||
        logical == LogicalKeyboardKey.arrowDown) {
      _moveSelectionInSide(
        logical == LogicalKeyboardKey.arrowDown ? 1 : -1,
        range: isShift,
      );
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.home) {
      _selectBoundary(first: true);
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.end) {
      _selectBoundary(first: false);
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.enter ||
        logical == LogicalKeyboardKey.numpadEnter) {
      _openFocusedSelection();
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.f2) {
      _renameFocusedSelection();
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.f5) {
      _refreshFocusedPane();
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.backslash) {
      _wakeSearch(_focusedSide ?? _FileSide.remote);
      return KeyEventResult.handled;
    }
    if (logical == LogicalKeyboardKey.escape) {
      if (_leftSearchOpen || _rightSearchOpen) {
        if (_leftSearchOpen) _toggleSearch(_FileSide.left);
        if (_rightSearchOpen) _toggleSearch(_FileSide.remote);
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    if (logical == LogicalKeyboardKey.backspace ||
        logical == LogicalKeyboardKey.delete) {
      _deleteSelection();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final clipboard = ref.watch(fileClipboardProvider);
    ref.listen<FileDirectoryChange?>(fileDirectoryChangeProvider, (_, next) {
      if (next == null) return;
      if (next.touches(widget.tab.serverId, _remotePath)) {
        unawaited(_refreshRemote());
      }
      final leftServerId = _leftServerId;
      if (_leftIsRemote &&
          leftServerId != null &&
          next.touches(leftServerId, _leftRemotePath)) {
        unawaited(_refreshLeftRemote());
      }
    });

    final scheme = Theme.of(context).colorScheme;
    final pathTextStyle = Theme.of(context).textTheme.bodySmall
        ?.copyWith(fontFamily: MaidKitFonts.mono, color: scheme.onSurface);
    // The left pane exists only once another server is chosen; with one server
    // this tab is a single-pane browser.
    final leftPane = _leftIsRemote
        ? _buildLeftRemotePane(pathTextStyle, clipboard)
        : null;
    final displayedRemote = _displayedRemoteEntries;
    final remoteSelectedBytes = _selectedRemotePaths.isEmpty
        ? 0
        : _remoteEntries
              .where(
                (e) => _selectedRemotePaths.contains(
                  _joinRemotePath(_remotePath, e.filename),
                ),
              )
              .fold<int>(0, (sum, e) => sum + (e.attr.size ?? 0));
    final rightQuery = _rightSearchController.text.trim();

    final remotePane = _FilePane(
      title: _serverRecord()?.name ?? widget.tab.serverName,
      showServerBadge: _leftIsRemote,
      path: _remotePath,
      pathTextStyle: pathTextStyle,
      searchInput: _rightSearchOpen ? _searchInput(_FileSide.remote) : null,
      focused: _focusedSide == _FileSide.remote,
      dropHighlighted: _dropTargetSide == _FileSide.remote,
      canGoBack: _remoteBackHistory.isNotEmpty,
      onGoBack: () => _goBackInHistory(_FileSide.remote),
      canGoForward: _remoteForwardHistory.isNotEmpty,
      onGoForward: () => _goForwardInHistory(_FileSide.remote),
      canGoUp: _remotePath != '/',
      onGoUp: _goUpRemote,
      onSwitchServer: _chooseLeftServer,
      totalItems: _remoteEntries.length,
      showHidden: _showHiddenRemote,
      hiddenCount: _showHiddenRemote || rightQuery.isNotEmpty
          ? 0
          : _hiddenRemoteCount,
      onToggleHidden: () => _toggleHiddenFiles(_FileSide.remote),
      isFavorite: _favoritePaths.contains(_remotePath),
      onToggleFavorite: () => _toggleFavoritePath(_remotePath),
      canCreateFolder: !_busy,
      onCreateFolder: () => _createFolder(_FileSide.remote),
      selectedCount: _selectedRemotePaths.length,
      selectedBytes: remoteSelectedBytes,
      searchQuery: rightQuery,
      filteredCount: displayedRemote.length,
      pathInput: _BreadcrumbPathBar(
        path: _remotePath,
        editing: _editingRemotePath,
        controller: _remotePathController,
        focusNode: _remotePathFocusNode,
        textStyle: pathTextStyle,
        onBeginEdit: () => _beginPathEdit(_FileSide.remote),
        onCancelEdit: () {
          _endPathEdit(_FileSide.remote);
          _requestShortcutFocus();
        },
        onNavigate: _userNavigateRemote,
      ),
      onCopyPath: _copyRemotePath,
      onOpenTerminal: _openTerminalHere,
      onRefresh: _refreshRemote,
      onFocus: () => _focusSide(_FileSide.remote),
      loading: _loadingRemote,
      hasEntries: _remoteEntries.isNotEmpty,
      error: _remoteError,
      clipboardHint: _clipboardHint(clipboard),
      onPasteClipboard: _canPasteInto(_FileSide.remote, clipboard)
          ? () => _pasteInto(_FileSide.remote)
          : null,
      onClearClipboard: clipboard != null && clipboard.isNotEmpty
          ? () => ref.read(fileClipboardProvider.notifier).clear()
          : null,
      aboveList: _favoritePaths.isEmpty ? null : _favoritePathsPanel(),
      backgroundMenu: () => _paneBackgroundMenu(_FileSide.remote),
      canAcceptDrop: (data) => _canAcceptDropInto(
        data,
        targetServerId: widget.tab.serverId,
        targetDirectory: _remotePath,
      ),
      onDragEntered: () => setState(() => _dropTargetSide = _FileSide.remote),
      onDragExited: () {
        if (_dropTargetSide == _FileSide.remote) {
          setState(() => _dropTargetSide = null);
        }
      },
      onAcceptDrop: (data) => _handleInternalDrop(data, _FileSide.remote),
      headerActions: [_searchToggle(_FileSide.remote)],
      onPointerDown: (event) => _handlePanePointerDown(event, _FileSide.remote),
      child: _RemoteFileList(
        entries: displayedRemote,
        symbolicLinkPaths: _remoteSymlinkPaths,
        scrollController: _rightRemoteListController,
        canGoUp: _remotePath != '/',
        onGoUp: _goUpRemote,
        loading: _loadingRemote,
        focused: _focusedSide == _FileSide.remote,
        enableDrag: true,
        sortColumn: _remoteSortColumn,
        sortAscending: _remoteSortAscending,
        onToggleSort: (col) => _toggleSort(_FileSide.remote, col),
        isSearchFiltered: rightQuery.isNotEmpty,
        onClearSearch: rightQuery.isEmpty
            ? null
            : () {
                setState(() {
                  _rightSearchController.clear();
                  _remoteAnchorIndex = null;
                  _invalidateRemoteDisplayCache();
                });
              },
        currentPath: _remotePath,
        selectedPaths: _selectedRemotePaths,
        cutPaths: _cutPathsFor(_FileSide.remote, clipboard),
        onTapEntry: (entry, index) {
          _selectRemote(
            entry,
            index: index,
            toggle: _isMultiModifierPressed,
            range: _isRangeModifierPressed,
          );
        },
        onOpen: _openRemote,
        onEdit: (entry) {
          if (entry.attr.isFile) unawaited(_editRemote(entry));
        },
        dragDataFor: _dragDataForRemote,
        canAcceptFolderDrop: (data, folderPath) => _canAcceptDropInto(
          data,
          targetServerId: widget.tab.serverId,
          targetDirectory: folderPath,
        ),
        onAcceptFolderDrop: (data, folderPath) => _handleInternalDrop(
          data,
          _FileSide.remote,
          targetDirectoryOverride: folderPath,
        ),
        onContextPrepare: _ensureRemoteContextSelection,
        menuProvider: _remoteEntryMenu,
      ),
    );
    final content = LayoutBuilder(
      builder: (context, constraints) {
        if (leftPane == null ||
            constraints.maxWidth < _narrowLayoutBreakpoint) {
          return remotePane;
        }
        final availableWidth = constraints.maxWidth - _paneDividerWidth;
        final paneRatio = _clampPaneSplitRatio(_paneSplitRatio, availableWidth);
        final baseLeftWidth = availableWidth * paneRatio;
        final baseRemoteWidth = availableWidth - baseLeftWidth;
        final showLeftTarget = !_leftCollapsed;
        final showRemoteTarget = !_remoteCollapsed;
        return TweenAnimationBuilder<double>(
          duration: const Duration(milliseconds: 280),
          curve: Curves.easeInOutCubic,
          tween: Tween<double>(end: showLeftTarget ? 1.0 : 0.0),
          builder: (context, leftFactor, _) {
            return TweenAnimationBuilder<double>(
              duration: const Duration(milliseconds: 280),
              curve: Curves.easeInOutCubic,
              tween: Tween<double>(end: showRemoteTarget ? 1.0 : 0.0),
              builder: (context, remoteFactor, _) {
                final leftWidth = showRemoteTarget
                    ? baseLeftWidth * leftFactor
                    : availableWidth - baseRemoteWidth * remoteFactor;
                final remoteWidth = availableWidth - leftWidth;
                final showLeft = leftWidth > 0.001;
                final showRemote = remoteWidth > 0.001;
                return Stack(
                  fit: StackFit.expand,
                  clipBehavior: Clip.none,
                  children: [
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (showLeft)
                          ClipRect(
                            child: SizedBox(
                              width: leftWidth,
                              child: Opacity(
                                opacity: leftFactor,
                                child: leftPane,
                              ),
                            ),
                          ),
                        const SizedBox(width: _paneDividerWidth),
                        if (showRemote)
                          ClipRect(
                            child: SizedBox(
                              width: remoteWidth,
                              child: Opacity(
                                opacity: remoteFactor,
                                child: remotePane,
                              ),
                            ),
                          ),
                      ],
                    ),
                    Positioned(
                      left:
                          leftWidth +
                          (_paneDividerWidth - _paneDividerHitTargetWidth) / 2,
                      top: 0,
                      bottom: 0,
                      width: _paneDividerHitTargetWidth,
                      child: _FilePaneDivider(
                        dividerWidth: _paneDividerHitTargetWidth,
                        leftCollapsed: !showLeft,
                        remoteCollapsed: !showRemote,
                        onExpandLeft: _expandLeftPane,
                        onExpandRemote: _expandRemotePane,
                        onDragStart: _startPaneResize,
                        onDragUpdate: (details) =>
                            _resizePanes(details, availableWidth),
                        onDragEnd: _endPaneResize,
                      ),
                    ),
                  ],
                );
              },
            );
          },
        );
      },
    );

    return Focus(
      focusNode: _shortcutFocusNode,
      autofocus: true,
      onKeyEvent: _handleKeyEvent,
      child: DropTarget(
        onDragEntered: (_) => setState(() => _draggingFiles = true),
        onDragExited: (_) => setState(() => _draggingFiles = false),
        onDragDone: (details) async {
          setState(() => _draggingFiles = false);
          await _uploadDroppedFiles(details.files);
        },
        child: Stack(
          fit: StackFit.expand,
          children: [
            content,
            if (_draggingFiles)
              IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: scheme.primary.withValues(alpha: 0.12),
                    border: Border.all(color: scheme.primary, width: 2),
                  ),
                  child: Center(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Symbols.upload_file,
                          size: 32,
                          color: scheme.primary,
                        ),
                        const SizedBox(height: 8),
                        Text(
                          'fileManagerDropToUpload'.tr(args: [_remotePath]),
                          style: Theme.of(context).textTheme.titleSmall,
                        ),
                      ],
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildLeftRemotePane(
    TextStyle? pathTextStyle,
    FileClipboard? clipboard,
  ) {
    final serverName = _serverNameFor(_FileSide.left);
    final displayedLeft = _displayedLeftRemoteEntries;
    final leftSelectedBytes = _selectedLeftPaths.isEmpty
        ? 0
        : _leftRemoteEntries
              .where(
                (e) => _selectedLeftPaths.contains(
                  _joinRemotePath(_leftRemotePath, e.filename),
                ),
              )
              .fold<int>(0, (sum, e) => sum + (e.attr.size ?? 0));
    final leftQuery = _leftSearchController.text.trim();

    return _FilePane(
      title: serverName,
      showServerBadge: true,
      path: _leftRemotePath,
      pathTextStyle: pathTextStyle,
      searchInput: _leftSearchOpen ? _searchInput(_FileSide.left) : null,
      focused: _focusedSide == _FileSide.left,
      dropHighlighted: _dropTargetSide == _FileSide.left,
      canGoBack: _leftBackHistory.isNotEmpty,
      onGoBack: () => _goBackInHistory(_FileSide.left),
      canGoForward: _leftForwardHistory.isNotEmpty,
      onGoForward: () => _goForwardInHistory(_FileSide.left),
      canGoUp: _leftRemotePath != '/',
      onGoUp: () async {
        _pushLeftHistory();
        setState(() {
          _leftRemotePath = _parentRemotePath(_leftRemotePath);
          _selectedLeftPaths = {};
          _leftAnchorIndex = null;
        });
        await _refreshLeftRemote();
      },
      onSwitchServer: _chooseLeftServer,
      totalItems: _leftRemoteEntries.length,
      showHidden: _showHiddenLeft,
      hiddenCount: _showHiddenLeft || leftQuery.isNotEmpty
          ? 0
          : _hiddenLeftCount,
      onToggleHidden: () => _toggleHiddenFiles(_FileSide.left),
      canCreateFolder: !_busy,
      onCreateFolder: () => _createFolder(_FileSide.left),
      selectedCount: _selectedLeftPaths.length,
      selectedBytes: leftSelectedBytes,
      searchQuery: leftQuery,
      filteredCount: displayedLeft.length,
      pathInput: _BreadcrumbPathBar(
        path: _leftRemotePath,
        editing: _editingLeftPath,
        controller: _leftRemotePathController,
        focusNode: _leftRemotePathFocusNode,
        textStyle: pathTextStyle,
        onBeginEdit: () => _beginPathEdit(_FileSide.left),
        onCancelEdit: () {
          _endPathEdit(_FileSide.left);
          _requestShortcutFocus();
        },
        onNavigate: _navigateLeftRemote,
      ),
      onRefresh: _refreshLeftRemote,
      onFocus: () => _focusSide(_FileSide.left),
      loading: _loadingLeftRemote,
      hasEntries: _leftRemoteEntries.isNotEmpty,
      error: _leftRemoteError,
      clipboardHint: _clipboardHint(clipboard),
      onPasteClipboard: _canPasteInto(_FileSide.left, clipboard)
          ? () => _pasteInto(_FileSide.left)
          : null,
      onClearClipboard: clipboard != null && clipboard.isNotEmpty
          ? () => ref.read(fileClipboardProvider.notifier).clear()
          : null,
      backgroundMenu: () => _paneBackgroundMenu(_FileSide.left),
      canAcceptDrop: (data) => _canAcceptDropInto(
        data,
        targetServerId: _leftServerId!,
        targetDirectory: _leftRemotePath,
      ),
      onDragEntered: () => setState(() => _dropTargetSide = _FileSide.left),
      onDragExited: () {
        if (_dropTargetSide == _FileSide.left) {
          setState(() => _dropTargetSide = null);
        }
      },
      onAcceptDrop: (data) => _handleInternalDrop(data, _FileSide.left),
      headerActions: [_searchToggle(_FileSide.left)],
      onPointerDown: (event) => _handlePanePointerDown(event, _FileSide.left),
      child: _RemoteFileList(
        entries: displayedLeft,
        symbolicLinkPaths: _leftRemoteSymlinkPaths,
        scrollController: _leftRemoteListController,
        canGoUp: _leftRemotePath != '/',
        onGoUp: () async {
          _pushLeftHistory();
          setState(() {
            _leftRemotePath = _parentRemotePath(_leftRemotePath);
            _selectedLeftPaths = {};
            _leftAnchorIndex = null;
          });
          await _refreshLeftRemote();
        },
        loading: _loadingLeftRemote,
        focused: _focusedSide == _FileSide.left,
        enableDrag: true,
        sortColumn: _leftSortColumn,
        sortAscending: _leftSortAscending,
        onToggleSort: (col) => _toggleSort(_FileSide.left, col),
        isSearchFiltered: leftQuery.isNotEmpty,
        onClearSearch: leftQuery.isEmpty
            ? null
            : () {
                setState(() {
                  _leftSearchController.clear();
                  _leftAnchorIndex = null;
                  _invalidateLeftDisplayCache();
                });
              },
        currentPath: _leftRemotePath,
        selectedPaths: _selectedLeftPaths,
        cutPaths: _cutPathsFor(_FileSide.left, clipboard),
        onTapEntry: (entry, index) => _selectLeft(
          entry,
          index: index,
          toggle: _isMultiModifierPressed,
          range: _isRangeModifierPressed,
        ),
        onOpen: (entry) async {
          if (!entry.attr.isDirectory) return;
          _pushLeftHistory();
          setState(() {
            _leftRemotePath = _joinRemotePath(_leftRemotePath, entry.filename);
            _selectedLeftPaths = {};
            _leftAnchorIndex = null;
          });
          await _refreshLeftRemote();
        },
        onEdit: (entry) {
          if (entry.attr.isFile) unawaited(_editLeft(entry));
        },
        dragDataFor: _dragDataForLeft,
        canAcceptFolderDrop: (data, folderPath) => _canAcceptDropInto(
          data,
          targetServerId: _leftServerId!,
          targetDirectory: folderPath,
        ),
        onAcceptFolderDrop: (data, folderPath) => _handleInternalDrop(
          data,
          _FileSide.left,
          targetDirectoryOverride: folderPath,
        ),
        onContextPrepare: _ensureLeftContextSelection,
        menuProvider: _leftEntryMenu,
      ),
    );
  }

  Set<String> _cutPathsFor(_FileSide side, FileClipboard? clipboard) {
    if (clipboard == null || clipboard.mode != FileClipboardMode.cut) {
      return const {};
    }
    final serverId = side == _FileSide.left
        ? _leftServerId
        : widget.tab.serverId;
    if (serverId == null) return const {};
    return clipboard.entries
        .where((entry) => entry.serverId == serverId)
        .map((entry) => entry.path)
        .toSet();
  }

  String? _clipboardHint(FileClipboard? clipboard) {
    if (clipboard == null || clipboard.isEmpty) return null;
    final count = clipboard.entries.length;
    final verb = clipboard.mode == FileClipboardMode.cut
        ? 'fileManagerCut'.tr()
        : 'fileManagerCopied'.tr();
    final source = clipboard.entries.first.serverName;
    return '$verb $count from $source · paste here';
  }

  Server? _serverRecord() {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    return servers
        .where((server) => server.id == widget.tab.serverId)
        .firstOrNull;
  }

  Future<void> _toggleFavoritePath(String path) async {
    final normalized = path.trim();
    if (normalized.isEmpty) return;
    final previous = List<String>.of(_favoritePaths);
    final next = [...previous];
    if (!next.remove(normalized)) {
      next.add(normalized);
    }
    setState(() => _favoritePaths = next);
    try {
      await ref
          .read(serverRepositoryProvider)
          .updateFileManagementFavorites(widget.tab.serverId, next);
    } catch (error) {
      if (!mounted) return;
      setState(() => _favoritePaths = previous);
      showStyledSnackBar(
        message: error.toString(),
        title: 'fileManagerFavoriteSaveFailed'.tr(),
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
  }

  Future<void> _navigateFavorite(String path) async {
    await _userNavigateRemote(path);
  }

  Widget _favoritePathsPanel() {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return SizedBox(
      height: 32,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.sm,
          0,
          MaidKitSpace.sm,
          MaidKitSpace.xs,
        ),
        itemCount: _favoritePaths.length,
        separatorBuilder: (_, _) => const SizedBox(width: MaidKitSpace.xs),
        itemBuilder: (context, index) {
          final path = _favoritePaths[index];
          final active = path == _remotePath;
          final label = path == '/'
              ? '/'
              : path.split('/').where((s) => s.isNotEmpty).lastOrNull ?? path;
          return Tooltip(
            message: path,
            child: Material(
              color: active
                  ? scheme.secondaryContainer.withValues(alpha: 0.75)
                  : scheme.surfaceContainerHigh.withValues(alpha: 0.55),
              borderRadius: BorderRadius.circular(MaidKitRadius.sm),
              child: InkWell(
                borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                onTap: () => _navigateFavorite(path),
                child: Padding(
                  padding: const EdgeInsets.only(
                    left: MaidKitSpace.sm,
                    right: MaidKitSpace.xs,
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        Symbols.star,
                        size: 13,
                        color: active
                            ? scheme.onSecondaryContainer
                            : scheme.onSurfaceVariant,
                      ),
                      const SizedBox(width: MaidKitSpace.xs),
                      ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 160),
                        child: Text(
                          label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: active
                                ? scheme.onSecondaryContainer
                                : scheme.onSurface,
                            fontWeight: active ? FontWeight.w600 : null,
                          ),
                        ),
                      ),
                      const SizedBox(width: 2),
                      InkWell(
                        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                        onTap: () => _toggleFavoritePath(path),
                        child: Padding(
                          padding: const EdgeInsets.all(2),
                          child: Icon(
                            Symbols.close,
                            size: 12,
                            color: active
                                ? scheme.onSecondaryContainer.withValues(
                                    alpha: 0.75,
                                  )
                                : scheme.onSurfaceVariant.withValues(
                                    alpha: 0.75,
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
        },
      ),
    );
  }
}

Future<String?> _showFileNameSheet(
  BuildContext context, {
  required String title,
  required String label,
  required String actionLabel,
  String initialName = '',
}) {
  return showModalBottomSheet<String>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    useRootNavigator: true,
    builder: (_) => _FileNameSheet(
      title: title,
      label: label,
      actionLabel: actionLabel,
      initialName: initialName,
    ),
  );
}

class _FileNameSheet extends StatefulWidget {
  const _FileNameSheet({
    required this.title,
    required this.label,
    required this.actionLabel,
    required this.initialName,
  });

  final String title;
  final String label;
  final String actionLabel;
  final String initialName;

  @override
  State<_FileNameSheet> createState() => _FileNameSheetState();
}

class _FileNameSheetState extends State<_FileNameSheet> {
  late final TextEditingController _name = TextEditingController(
    text: widget.initialName,
  );
  final _formKey = GlobalKey<FormState>();

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  void _submit() {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    Navigator.pop(context, _name.text.trim());
  }

  @override
  Widget build(BuildContext context) => SheetScaffold(
    titleText: widget.title,
    heightFactor: 0.36,
    child: Form(
      key: _formKey,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextFormField(
              controller: _name,
              autofocus: true,
              textInputAction: TextInputAction.done,
              onFieldSubmitted: (_) => _submit(),
              decoration: InputDecoration(labelText: widget.label),
              validator: _validateFileName,
            ),
            const Spacer(),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: Text('commonCancel'.tr()),
                ),
                const SizedBox(width: 8),
                FilledButton(
                  onPressed: _submit,
                  child: Text(widget.actionLabel),
                ),
              ],
            ),
          ],
        ),
      ),
    ),
  );
}

String? _validateFileName(String? value) {
  final name = value?.trim() ?? '';
  if (name.isEmpty) return 'fileManagerNameRequired'.tr();
  if (name == '.' || name == '..' || name.contains('/')) {
    return 'fileManagerInvalidName'.tr();
  }
  return null;
}

class _FilePaneDivider extends StatelessWidget {
  const _FilePaneDivider({
    required this.dividerWidth,
    required this.leftCollapsed,
    required this.remoteCollapsed,
    required this.onExpandLeft,
    required this.onExpandRemote,
    required this.onDragStart,
    required this.onDragUpdate,
    required this.onDragEnd,
  });

  final double dividerWidth;
  final bool leftCollapsed;
  final bool remoteCollapsed;
  final VoidCallback onExpandLeft;
  final VoidCallback onExpandRemote;
  final VoidCallback onDragStart;
  final ValueChanged<DragUpdateDetails> onDragUpdate;
  final VoidCallback onDragEnd;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return MouseRegion(
      cursor: SystemMouseCursors.resizeColumn,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onHorizontalDragStart: (_) => onDragStart(),
        onHorizontalDragUpdate: onDragUpdate,
        onHorizontalDragEnd: (_) => onDragEnd(),
        onHorizontalDragCancel: onDragEnd,
        child: Stack(
          clipBehavior: Clip.none,
          alignment: Alignment.center,
          children: [
            Positioned(
              top: 0,
              bottom: 0,
              left: (dividerWidth - 1) / 2,
              width: 1,
              child: ColoredBox(
                color: scheme.outlineVariant.withValues(alpha: 0.8),
                child: const SizedBox.expand(),
              ),
            ),
            if (leftCollapsed)
              _paneIconButton(
                tooltip: 'fileManagerShowLeftPane'.tr(),
                icon: Symbols.left_panel_open,
                onPressed: onExpandLeft,
              )
            else if (remoteCollapsed)
              _paneIconButton(
                tooltip: 'fileManagerShowRightPane'.tr(),
                icon: Symbols.right_panel_open,
                onPressed: onExpandRemote,
              ),
          ],
        ),
      ),
    );
  }
}

enum _FilePaneAction {
  createFolder,
  toggleHidden,
  toggleFavorite,
  copyPath,
  openTerminal,
  switchServer,
}

/// Interactive breadcrumb bar that switches inline to a monospace path input
/// when clicked or focused via Cmd/Ctrl+L.
class _BreadcrumbPathBar extends StatefulWidget {
  const _BreadcrumbPathBar({
    required this.path,
    required this.editing,
    required this.controller,
    required this.focusNode,
    required this.textStyle,
    required this.onBeginEdit,
    required this.onCancelEdit,
    required this.onNavigate,
  });

  final String path;
  final bool editing;
  final TextEditingController controller;
  final FocusNode focusNode;
  final TextStyle? textStyle;
  final VoidCallback onBeginEdit;
  final VoidCallback onCancelEdit;
  final Future<void> Function(String path) onNavigate;

  @override
  State<_BreadcrumbPathBar> createState() => _BreadcrumbPathBarState();
}

class _BreadcrumbPathBarState extends State<_BreadcrumbPathBar> {
  final ScrollController _scrollController = ScrollController();

  @override
  void initState() {
    super.initState();
    _scrollToEndIfOverflowing();
  }

  @override
  void didUpdateWidget(covariant _BreadcrumbPathBar oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.path != oldWidget.path ||
        (!widget.editing && oldWidget.editing)) {
      _scrollToEndIfOverflowing();
    }
  }

  void _scrollToEndIfOverflowing() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scrollController.hasClients) return;
      final maxExtent = _scrollController.position.maxScrollExtent;
      if (maxExtent > 0) {
        _scrollController.jumpTo(maxExtent);
      }
    });
  }

  @override
  void dispose() {
    _scrollController.dispose();
    super.dispose();
  }

  List<({String label, String fullPath})> _segments() {
    final trimmed = widget.path.trim();
    if (trimmed.isEmpty || trimmed == '.') {
      return [(label: trimmed.isEmpty ? '/' : trimmed, fullPath: trimmed)];
    }
    if (!trimmed.startsWith('/')) {
      return [(label: trimmed, fullPath: trimmed)];
    }
    final parts = trimmed.split('/').where((part) => part.isNotEmpty).toList();
    final result = <({String label, String fullPath})>[
      (label: '/', fullPath: '/'),
    ];
    final buffer = StringBuffer();
    for (final part in parts) {
      buffer
        ..write('/')
        ..write(part);
      result.add((label: part, fullPath: buffer.toString()));
    }
    return result;
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    if (widget.editing) {
      return Focus(
        onKeyEvent: (_, event) {
          if (event is KeyDownEvent &&
              event.logicalKey == LogicalKeyboardKey.escape) {
            widget.onCancelEdit();
            return KeyEventResult.handled;
          }
          return KeyEventResult.ignored;
        },
        child: SizedBox(
          height: 28,
          child: TextField(
            controller: widget.controller,
            focusNode: widget.focusNode,
            style: widget.textStyle,
            maxLines: 1,
            textInputAction: TextInputAction.go,
            onSubmitted: (value) => unawaited(widget.onNavigate(value)),
            decoration: InputDecoration(
              hintText: 'fileManagerRemotePath'.tr(),
              isDense: true,
              filled: true,
              fillColor: scheme.surfaceContainerHigh.withValues(alpha: 0.75),
              border: OutlineInputBorder(
                borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                borderSide: BorderSide(
                  color: scheme.primary.withValues(alpha: 0.6),
                ),
              ),
              focusedBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                borderSide: BorderSide(color: scheme.primary, width: 1.2),
              ),
              contentPadding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.sm,
                vertical: 5,
              ),
            ),
          ),
        ),
      );
    }

    final segments = _segments();
    return Container(
      height: 28,
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.5),
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Row(
        children: [
          Expanded(
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTap: widget.onBeginEdit,
              child: Align(
                alignment: Alignment.centerLeft,
                child: SingleChildScrollView(
                  controller: _scrollController,
                  scrollDirection: Axis.horizontal,
                  padding: const EdgeInsets.symmetric(
                    horizontal: MaidKitSpace.xs,
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      for (var i = 0; i < segments.length; i++) ...[
                        if (i > 0)
                          Icon(
                            Symbols.chevron_right,
                            size: 14,
                            color: scheme.onSurfaceVariant.withValues(
                              alpha: 0.5,
                            ),
                          ),
                        _BreadcrumbSegmentButton(
                          label: segments[i].label,
                          isCurrent: i == segments.length - 1,
                          textStyle: widget.textStyle,
                          onTap: i == segments.length - 1
                              ? widget.onBeginEdit
                              : () => unawaited(
                                  widget.onNavigate(segments[i].fullPath),
                                ),
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            ),
          ),
          Tooltip(
            message: 'fileManagerEditPath'.tr(),
            child: InkWell(
              borderRadius: BorderRadius.circular(MaidKitRadius.xs),
              onTap: widget.onBeginEdit,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
                child: Icon(
                  Symbols.edit,
                  size: 13,
                  color: scheme.onSurfaceVariant.withValues(alpha: 0.7),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _BreadcrumbSegmentButton extends StatefulWidget {
  const _BreadcrumbSegmentButton({
    required this.label,
    required this.isCurrent,
    required this.textStyle,
    required this.onTap,
  });

  final String label;
  final bool isCurrent;
  final TextStyle? textStyle;
  final VoidCallback onTap;

  @override
  State<_BreadcrumbSegmentButton> createState() =>
      _BreadcrumbSegmentButtonState();
}

class _BreadcrumbSegmentButtonState extends State<_BreadcrumbSegmentButton> {
  var _hovered = false;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
          decoration: BoxDecoration(
            color: _hovered
                ? scheme.onSurface.withValues(alpha: 0.08)
                : Colors.transparent,
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          ),
          child: Text(
            widget.label,
            style: widget.textStyle?.copyWith(
              color: widget.isCurrent
                  ? scheme.onSurface
                  : scheme.onSurfaceVariant,
              fontWeight: widget.isCurrent ? FontWeight.w600 : FontWeight.w400,
            ),
          ),
        ),
      ),
    );
  }
}

class _FilePane extends StatelessWidget {
  const _FilePane({
    required this.title,
    required this.path,
    required this.pathTextStyle,
    required this.focused,
    required this.dropHighlighted,
    required this.canGoUp,
    required this.onGoUp,
    required this.onRefresh,
    required this.onFocus,
    required this.loading,
    required this.error,
    required this.backgroundMenu,
    required this.canAcceptDrop,
    required this.onDragEntered,
    required this.onDragExited,
    required this.onAcceptDrop,
    required this.child,
    this.showServerBadge = false,
    this.hasEntries = false,
    this.canGoBack = false,
    this.onGoBack,
    this.canGoForward = false,
    this.onGoForward,
    this.onSwitchServer,
    this.totalItems = 0,
    this.showHidden = false,
    this.hiddenCount = 0,
    this.onToggleHidden,
    this.isFavorite = false,
    this.onToggleFavorite,
    this.canCreateFolder = true,
    this.onCreateFolder,
    this.selectedCount = 0,
    this.selectedBytes = 0,
    this.searchQuery = '',
    this.filteredCount = 0,
    this.pathInput,
    this.searchInput,
    this.onCopyPath,
    this.onOpenTerminal,
    this.aboveList,
    this.clipboardHint,
    this.onPasteClipboard,
    this.onClearClipboard,
    this.onPointerDown,
    this.headerActions = const [],
  });

  final String title;
  final bool showServerBadge;
  final String path;
  final TextStyle? pathTextStyle;
  final bool focused;
  final bool dropHighlighted;
  final bool canGoBack;
  final VoidCallback? onGoBack;
  final bool canGoForward;
  final VoidCallback? onGoForward;
  final bool canGoUp;
  final VoidCallback onGoUp;
  final VoidCallback onRefresh;
  final VoidCallback? onSwitchServer;
  final VoidCallback onFocus;
  final bool loading;
  final bool hasEntries;
  final String? error;
  final Menu Function() backgroundMenu;
  final bool Function(FileDragData data) canAcceptDrop;
  final VoidCallback onDragEntered;
  final VoidCallback onDragExited;
  final Future<void> Function(FileDragData data) onAcceptDrop;
  final Widget child;
  final int totalItems;
  final bool showHidden;
  final int hiddenCount;
  final VoidCallback? onToggleHidden;
  final bool isFavorite;
  final VoidCallback? onToggleFavorite;
  final bool canCreateFolder;
  final VoidCallback? onCreateFolder;
  final int selectedCount;
  final int selectedBytes;
  final String searchQuery;
  final int filteredCount;
  final Widget? pathInput;
  final Widget? searchInput;
  final Future<void> Function()? onCopyPath;
  final Future<void> Function()? onOpenTerminal;
  final Widget? aboveList;
  final String? clipboardHint;
  final VoidCallback? onPasteClipboard;
  final VoidCallback? onClearClipboard;
  final void Function(PointerDownEvent event)? onPointerDown;
  final List<Widget> headerActions;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;

    final String statusSummary;
    if (searchQuery.isNotEmpty) {
      statusSummary = 'fileManagerSearchMatches'.tr(
        args: ['$filteredCount', '$totalItems'],
      );
    } else if (selectedCount > 0) {
      statusSummary = 'fileManagerSelectedItems'.tr(
        args: ['$selectedCount', _formatBytes(selectedBytes)],
      );
    } else {
      statusSummary = 'fileManagerTotalItems'.tr(args: ['$totalItems']);
    }

    return Listener(
      behavior: HitTestBehavior.translucent,
      onPointerDown: (event) {
        onPointerDown?.call(event);
        if (event.buttons != kBackMouseButton &&
            event.buttons != kForwardMouseButton) {
          onFocus();
        }
      },
      child: ContextMenuWidget(
        desktopMenuWidgetBuilder: maidKitDesktopMenuWidgetBuilder,
        menuProvider: (_) => backgroundMenu(),
        child: DragTarget<FileDragData>(
          onWillAcceptWithDetails: (details) {
            if (!canAcceptDrop(details.data)) return false;
            onDragEntered();
            return true;
          },
          onLeave: (_) => onDragExited(),
          onAcceptWithDetails: (details) => onAcceptDrop(details.data),
          builder: (context, candidate, rejected) {
            final highlighted = dropHighlighted || candidate.isNotEmpty;
            return ColoredBox(
              color: highlighted
                  ? scheme.primary.withValues(alpha: 0.08)
                  : Colors.transparent,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  // Single compact toolbar row: Navigation + Breadcrumb/Path + Tools
                  Container(
                    height: 40,
                    padding: const EdgeInsets.symmetric(
                      horizontal: MaidKitSpace.sm,
                    ),
                    child: Row(
                      children: [
                        if (showServerBadge) ...[
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: MaidKitSpace.sm,
                              vertical: 3,
                            ),
                            decoration: BoxDecoration(
                              color: focused
                                  ? scheme.secondaryContainer.withValues(
                                      alpha: 0.75,
                                    )
                                  : scheme.surfaceContainerHigh.withValues(
                                      alpha: 0.6,
                                    ),
                              borderRadius: BorderRadius.circular(
                                MaidKitRadius.xs,
                              ),
                            ),
                            child: ConstrainedBox(
                              constraints: const BoxConstraints(maxWidth: 110),
                              child: Text(
                                title,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.labelSmall?.copyWith(
                                  fontWeight: FontWeight.w600,
                                  color: focused
                                      ? scheme.onSecondaryContainer
                                      : scheme.onSurfaceVariant,
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: MaidKitSpace.xs),
                        ],
                        if (onGoBack != null)
                          _paneIconButton(
                            tooltip: 'commonBack'.tr(),
                            icon: Symbols.arrow_back,
                            onPressed: canGoBack ? onGoBack : null,
                          ),
                        if (onGoForward != null)
                          _paneIconButton(
                            tooltip: 'commonForward'.tr(),
                            icon: Symbols.arrow_forward,
                            onPressed: canGoForward ? onGoForward : null,
                          ),
                        _paneIconButton(
                          tooltip: 'fileManagerGoUp'.tr(),
                          icon: Symbols.arrow_upward,
                          onPressed: canGoUp ? onGoUp : null,
                        ),
                        const SizedBox(width: MaidKitSpace.xs),
                        Expanded(
                          child:
                              pathInput ??
                              Text(
                                path,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: pathTextStyle,
                              ),
                        ),
                        const SizedBox(width: MaidKitSpace.xs),
                        ...headerActions,
                        _paneIconButton(
                          tooltip: 'commonRefresh'.tr(),
                          icon: Symbols.refresh,
                          onPressed: loading ? null : onRefresh,
                        ),
                        if (onCreateFolder != null ||
                            onToggleHidden != null ||
                            onToggleFavorite != null ||
                            onCopyPath != null ||
                            onOpenTerminal != null ||
                            onSwitchServer != null)
                          PopupMenuButton<_FilePaneAction>(
                            tooltip: 'commonMore'.tr(),
                            padding: EdgeInsets.zero,
                            iconSize: 17,
                            style: IconButton.styleFrom(
                              visualDensity: VisualDensity.compact,
                              minimumSize: const Size(30, 30),
                              fixedSize: const Size(30, 30),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                              padding: EdgeInsets.zero,
                              shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(
                                  MaidKitRadius.xs,
                                ),
                              ),
                            ),
                            icon: const Icon(Symbols.more_vert, size: 17),
                            onSelected: (action) {
                              switch (action) {
                                case _FilePaneAction.createFolder:
                                  onCreateFolder?.call();
                                case _FilePaneAction.toggleHidden:
                                  onToggleHidden?.call();
                                case _FilePaneAction.toggleFavorite:
                                  onToggleFavorite?.call();
                                case _FilePaneAction.copyPath:
                                  onCopyPath?.call();
                                case _FilePaneAction.openTerminal:
                                  onOpenTerminal?.call();
                                case _FilePaneAction.switchServer:
                                  onSwitchServer?.call();
                              }
                            },
                            itemBuilder: (context) {
                              final hasViewActions =
                                  onToggleHidden != null ||
                                  onToggleFavorite != null;
                              final hasPaneActions =
                                  onCopyPath != null ||
                                  onOpenTerminal != null ||
                                  onSwitchServer != null;
                              return [
                                if (onCreateFolder != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.createFolder,
                                    enabled: canCreateFolder,
                                    child: ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Symbols.create_new_folder,
                                        size: 18,
                                      ),
                                      title: Text(
                                        'fileManagerCreateFolder'.tr(),
                                      ),
                                    ),
                                  ),
                                if (onCreateFolder != null &&
                                    (hasViewActions || hasPaneActions))
                                  const PopupMenuDivider(height: 8),
                                if (onToggleHidden != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.toggleHidden,
                                    child: ListTile(
                                      dense: true,
                                      leading: Icon(
                                        showHidden
                                            ? Symbols.visibility
                                            : Symbols.visibility_off,
                                        size: 18,
                                      ),
                                      title: Text(
                                        showHidden
                                            ? 'fileManagerHideHidden'.tr()
                                            : 'fileManagerShowHidden'.tr(),
                                      ),
                                    ),
                                  ),
                                if (onToggleFavorite != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.toggleFavorite,
                                    child: ListTile(
                                      dense: true,
                                      leading: Icon(
                                        isFavorite
                                            ? Symbols.star
                                            : Symbols.star_border,
                                        size: 18,
                                      ),
                                      title: Text(
                                        isFavorite
                                            ? 'fileManagerRemoveFavorite'.tr()
                                            : 'fileManagerAddFavorite'.tr(),
                                      ),
                                    ),
                                  ),
                                if (hasViewActions && hasPaneActions)
                                  const PopupMenuDivider(height: 8),
                                if (onCopyPath != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.copyPath,
                                    child: ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Symbols.content_copy,
                                        size: 18,
                                      ),
                                      title: Text(
                                        'fileManagerCopyRemotePath'.tr(),
                                      ),
                                    ),
                                  ),
                                if (onOpenTerminal != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.openTerminal,
                                    child: ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Symbols.terminal,
                                        size: 18,
                                      ),
                                      title: Text(
                                        'fileManagerOpenTerminalHere'.tr(),
                                      ),
                                    ),
                                  ),
                                if (onSwitchServer != null)
                                  PopupMenuItem(
                                    value: _FilePaneAction.switchServer,
                                    child: ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Symbols.swap_horiz,
                                        size: 18,
                                      ),
                                      title: Text(
                                        'fileManagerUseAnotherServer'.tr(),
                                      ),
                                    ),
                                  ),
                              ];
                            },
                          ),
                      ],
                    ),
                  ),
                  ?searchInput,
                  ?aboveList,
                  Expanded(
                    child: Stack(
                      fit: StackFit.expand,
                      children: [
                        if (loading && !hasEntries)
                          const Center(
                            child: SizedBox(
                              width: 24,
                              height: 24,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            ),
                          )
                        else if (error != null)
                          MaidKitEmptyState(
                            compact: true,
                            icon: Symbols.error_outline,
                            iconColor: scheme.error,
                            title: 'fileManagerLoadFailed'.tr(),
                            description: error!,
                            action: FilledButton.tonal(
                              onPressed: onRefresh,
                              child: Text('commonRetry'.tr()),
                            ),
                          )
                        else
                          child,
                        if (loading && hasEntries)
                          const Positioned(
                            top: 0,
                            left: 0,
                            right: 0,
                            child: LinearProgressIndicator(minHeight: 2),
                          ),
                      ],
                    ),
                  ),
                  // Bottom status bar separated by surface tone.
                  DecoratedBox(
                    decoration: BoxDecoration(
                      color: scheme.surfaceContainer.withValues(alpha: 0.65),
                    ),
                    child: SizedBox(
                      height: 28,
                      child: Padding(
                        padding: const EdgeInsets.symmetric(
                          horizontal: MaidKitSpace.md,
                        ),
                        child: Row(
                          children: [
                            Expanded(
                              child: Row(
                                children: [
                                  Text(
                                    statusSummary,
                                    style: theme.textTheme.labelSmall?.copyWith(
                                      color: scheme.onSurfaceVariant,
                                    ),
                                  ),
                                  if (hiddenCount > 0 &&
                                      onToggleHidden != null) ...[
                                    const SizedBox(width: MaidKitSpace.xs),
                                    InkWell(
                                      borderRadius: BorderRadius.circular(
                                        MaidKitRadius.xs,
                                      ),
                                      onTap: onToggleHidden,
                                      child: Padding(
                                        padding: const EdgeInsets.symmetric(
                                          horizontal: 4,
                                          vertical: 1,
                                        ),
                                        child: Text(
                                          '· ${'fileManagerHiddenFiles'.tr(args: ['$hiddenCount'])}',
                                          style: theme.textTheme.labelSmall
                                              ?.copyWith(
                                                color: scheme.onSurfaceVariant
                                                    .withValues(alpha: 0.8),
                                              ),
                                        ),
                                      ),
                                    ),
                                  ],
                                  if (clipboardHint != null) ...[
                                    const SizedBox(width: MaidKitSpace.sm),
                                    Flexible(
                                      child: Text(
                                        '· $clipboardHint',
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: theme.textTheme.labelSmall
                                            ?.copyWith(
                                              color: scheme.primary,
                                              fontWeight: FontWeight.w500,
                                            ),
                                      ),
                                    ),
                                    if (onPasteClipboard != null) ...[
                                      const SizedBox(width: MaidKitSpace.xs),
                                      InkWell(
                                        borderRadius: BorderRadius.circular(
                                          MaidKitRadius.xs,
                                        ),
                                        onTap: onPasteClipboard,
                                        child: Padding(
                                          padding: const EdgeInsets.symmetric(
                                            horizontal: 5,
                                            vertical: 1,
                                          ),
                                          child: Text(
                                            'fileManagerPaste'.tr(),
                                            style: theme.textTheme.labelSmall
                                                ?.copyWith(
                                                  color: scheme.primary,
                                                  fontWeight: FontWeight.w600,
                                                ),
                                          ),
                                        ),
                                      ),
                                    ],
                                    if (onClearClipboard != null)
                                      InkWell(
                                        borderRadius: BorderRadius.circular(
                                          MaidKitRadius.xs,
                                        ),
                                        onTap: onClearClipboard,
                                        child: Padding(
                                          padding: const EdgeInsets.all(2),
                                          child: Icon(
                                            Symbols.close,
                                            size: 13,
                                            color: scheme.onSurfaceVariant,
                                          ),
                                        ),
                                      ),
                                  ],
                                ],
                              ),
                            ),
                            const SizedBox(width: MaidKitSpace.sm),
                            Text(
                              'SFTP · UTF-8',
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: scheme.onSurfaceVariant.withValues(
                                  alpha: 0.75,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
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

const double _kSizeColumnWidth = 82.0;
const double _kModifiedColumnWidth = 112.0;
const double _kPermissionsColumnWidth = 84.0;
const double _kShowModifiedBreakpoint = 520.0;
const double _kShowPermissionsBreakpoint = 700.0;

class _FileListHeader extends StatelessWidget {
  const _FileListHeader({
    required this.sortColumn,
    required this.sortAscending,
    required this.onToggleSort,
    required this.showModified,
    required this.showPermissions,
  });

  final _FileSortColumn sortColumn;
  final bool sortAscending;
  final ValueChanged<_FileSortColumn> onToggleSort;
  final bool showModified;
  final bool showPermissions;

  Widget _columnButton(
    BuildContext context, {
    required String label,
    required _FileSortColumn? column,
    TextAlign align = TextAlign.left,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final active = column != null && sortColumn == column;
    final content = Row(
      mainAxisSize: MainAxisSize.min,
      mainAxisAlignment: align == TextAlign.right
          ? MainAxisAlignment.end
          : MainAxisAlignment.start,
      children: [
        if (active && align == TextAlign.right) ...[
          Icon(
            sortAscending ? Symbols.arrow_upward : Symbols.arrow_downward,
            size: 13,
            color: scheme.primary,
          ),
          const SizedBox(width: 2),
        ],
        Flexible(
          child: Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: align,
            style: theme.textTheme.labelSmall?.copyWith(
              color: active ? scheme.onSurface : scheme.onSurfaceVariant,
              fontWeight: active ? FontWeight.w600 : FontWeight.w500,
            ),
          ),
        ),
        if (active && align == TextAlign.left) ...[
          const SizedBox(width: 2),
          Icon(
            sortAscending ? Symbols.arrow_upward : Symbols.arrow_downward,
            size: 13,
            color: scheme.primary,
          ),
        ],
      ],
    );
    if (column == null) return content;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () => onToggleSort(column),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: content,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainer.withValues(alpha: 0.45),
      ),
      child: SizedBox(
        height: 28,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.md),
          child: Row(
            children: [
              // Align with the 18px icon + 10px gap inside _FileRow.
              const SizedBox(width: 28),
              Expanded(
                child: _columnButton(
                  context,
                  label: 'fileManagerName'.tr(),
                  column: _FileSortColumn.name,
                ),
              ),
              const SizedBox(width: MaidKitSpace.sm),
              SizedBox(
                width: _kSizeColumnWidth,
                child: _columnButton(
                  context,
                  label: 'fileManagerSize'.tr(),
                  column: _FileSortColumn.size,
                  align: TextAlign.right,
                ),
              ),
              if (showModified) ...[
                const SizedBox(width: MaidKitSpace.md),
                SizedBox(
                  width: _kModifiedColumnWidth,
                  child: _columnButton(
                    context,
                    label: 'fileManagerModified'.tr(),
                    column: _FileSortColumn.modified,
                    align: TextAlign.right,
                  ),
                ),
              ],
              if (showPermissions) ...[
                const SizedBox(width: MaidKitSpace.md),
                SizedBox(
                  width: _kPermissionsColumnWidth,
                  child: _columnButton(
                    context,
                    label: 'fileManagerPermissions'.tr(),
                    column: null,
                    align: TextAlign.right,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _RemoteFileList extends StatelessWidget {
  const _RemoteFileList({
    required this.entries,
    required this.symbolicLinkPaths,
    required this.currentPath,
    required this.selectedPaths,
    required this.cutPaths,
    required this.onTapEntry,
    required this.onOpen,
    required this.onEdit,
    required this.dragDataFor,
    required this.canAcceptFolderDrop,
    required this.onAcceptFolderDrop,
    required this.onContextPrepare,
    required this.menuProvider,
    required this.canGoUp,
    required this.onGoUp,
    required this.loading,
    required this.focused,
    required this.enableDrag,
    required this.sortColumn,
    required this.sortAscending,
    required this.onToggleSort,
    required this.isSearchFiltered,
    this.onClearSearch,
    this.scrollController,
  });

  final List<SftpName> entries;
  final String currentPath;
  final Set<String> selectedPaths;
  final Set<String> cutPaths;
  final Set<String> symbolicLinkPaths;
  final ScrollController? scrollController;
  final bool canGoUp;
  final Future<void> Function() onGoUp;
  final bool loading;
  final bool focused;
  final bool enableDrag;
  final _FileSortColumn sortColumn;
  final bool sortAscending;
  final ValueChanged<_FileSortColumn> onToggleSort;
  final bool isSearchFiltered;
  final VoidCallback? onClearSearch;
  final void Function(SftpName entry, int index) onTapEntry;
  final ValueChanged<SftpName> onOpen;
  final ValueChanged<SftpName> onEdit;
  final FileDragData Function(SftpName entry) dragDataFor;
  final bool Function(FileDragData data, String folderPath) canAcceptFolderDrop;
  final Future<void> Function(FileDragData data, String folderPath)
  onAcceptFolderDrop;
  final void Function(SftpName entry, int index) onContextPrepare;
  final Menu Function(SftpName entry, int index) menuProvider;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final showModified = constraints.maxWidth >= _kShowModifiedBreakpoint;
        final showPermissions =
            constraints.maxWidth >= _kShowPermissionsBreakpoint;
        final isMobile = MediaQuery.sizeOf(context).width < 900;
        final allowDrag = enableDrag && !isMobile;

        final header = _FileListHeader(
          sortColumn: sortColumn,
          sortAscending: sortAscending,
          onToggleSort: onToggleSort,
          showModified: showModified,
          showPermissions: showPermissions,
        );

        if (entries.isEmpty) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              header,
              if (canGoUp)
                _ParentDirectoryRow(
                  disabled: loading,
                  onGoUp: () => unawaited(onGoUp()),
                ),
              Expanded(
                child: MaidKitEmptyState(
                  compact: true,
                  icon: isSearchFiltered
                      ? Symbols.search_off
                      : Symbols.folder_open,
                  title: isSearchFiltered
                      ? 'fileManagerNoMatches'.tr()
                      : 'fileManagerEmptyFolder'.tr(),
                  action: onClearSearch == null
                      ? null
                      : TextButton(
                          onPressed: onClearSearch,
                          child: Text('fileManagerClearSearch'.tr()),
                        ),
                ),
              ),
            ],
          );
        }

        final rowOffset = canGoUp ? 1 : 0;
        final itemCount = entries.length + rowOffset;

        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            header,
            Expanded(
              child: Scrollbar(
                controller: scrollController,
                child: ListView.builder(
                  controller: scrollController,
                  padding: const EdgeInsets.symmetric(
                    vertical: MaidKitSpace.xs,
                  ),
                  itemExtent: _kFileRowExtent,
                  itemCount: itemCount,
                  itemBuilder: (context, itemIndex) {
                    if (canGoUp && itemIndex == 0) {
                      return _ParentDirectoryRow(
                        disabled: loading,
                        onGoUp: () => unawaited(onGoUp()),
                      );
                    }
                    final index = itemIndex - rowOffset;
                    final entry = entries[index];
                    final isDirectory = entry.attr.isDirectory;
                    final path = _joinRemotePath(currentPath, entry.filename);
                    final selected = selectedPaths.contains(path);
                    final dimmed = cutPaths.contains(path);
                    final isHidden = _isHiddenFileName(entry.filename);
                    final isSymbolicLink = symbolicLinkPaths.contains(path);
                    final sizeText = isDirectory
                        ? '—'
                        : entry.attr.size == null
                        ? ''
                        : _formatBytes(entry.attr.size!);
                    final modifiedText = showModified
                        ? _formatModifiedTime(entry.attr.modifyTime)
                        : null;
                    final permissionsText = showPermissions
                        ? _formatPosixPermissions(entry.attr.mode)
                        : null;

                    Widget buildRow({bool dropHighlighted = false}) => _FileRow(
                      icon: _fileIcon(entry.filename, isDirectory: isDirectory),
                      isDirectory: isDirectory,
                      isSymbolicLink: isSymbolicLink,
                      isHidden: isHidden,
                      name: entry.filename,
                      sizeText: sizeText,
                      modifiedText: modifiedText,
                      permissionsText: permissionsText,
                      selected: selected,
                      focused: focused,
                      dimmed: dimmed,
                      dropHighlighted: dropHighlighted,
                      isMobile: isMobile,
                      onTap: () => onTapEntry(entry, index),
                      onDoubleTap: isDirectory
                          ? () => onOpen(entry)
                          : () => onEdit(entry),
                    );

                    final Widget interactiveRow = isDirectory
                        ? DragTarget<FileDragData>(
                            onWillAcceptWithDetails: (details) =>
                                canAcceptFolderDrop(details.data, path),
                            onAcceptWithDetails: (details) =>
                                onAcceptFolderDrop(details.data, path),
                            builder: (context, candidate, rejected) =>
                                buildRow(dropHighlighted: candidate.isNotEmpty),
                          )
                        : buildRow();

                    final wrapped = allowDrag
                        ? _DraggableFileRow(
                            dragData: dragDataFor(entry),
                            icon: _fileIcon(
                              entry.filename,
                              isDirectory: isDirectory,
                            ),
                            name: entry.filename,
                            child: interactiveRow,
                          )
                        : interactiveRow;

                    return ContextMenuWidget(
                      desktopMenuWidgetBuilder: maidKitDesktopMenuWidgetBuilder,
                      menuProvider: (_) {
                        onContextPrepare(entry, index);
                        return menuProvider(entry, index);
                      },
                      child: wrapped,
                    );
                  },
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}

const double _kFileDragSlop = 6.0;

class _SlopMultiDragGestureRecognizer extends MultiDragGestureRecognizer {
  _SlopMultiDragGestureRecognizer({
    super.debugOwner,
    super.allowedButtonsFilter,
  });

  @override
  MultiDragPointerState createNewPointerState(PointerDownEvent event) =>
      _SlopMultiDragPointerState(event.position, event.kind, gestureSettings);

  @override
  String get debugDescription => 'slop multidrag';
}

class _SlopMultiDragPointerState extends MultiDragPointerState {
  _SlopMultiDragPointerState(
    super.initialPosition,
    super.kind,
    super.gestureSettings,
  );

  var _movedPastSlop = false;

  @override
  void checkForResolutionAfterMove() {
    final delta = pendingDelta;
    if (delta != null && delta.distance >= _kFileDragSlop) {
      _movedPastSlop = true;
      resolve(GestureDisposition.accepted);
    }
  }

  @override
  void accepted(GestureMultiDragStartCallback starter) {
    if (_movedPastSlop) {
      starter(initialPosition);
    }
  }
}

class _SlopDraggable<T extends Object> extends Draggable<T> {
  const _SlopDraggable({
    required super.child,
    required super.feedback,
    super.data,
    super.childWhenDragging,
    super.dragAnchorStrategy,
  });

  @override
  MultiDragGestureRecognizer createRecognizer(
    GestureMultiDragStartCallback onStart,
  ) {
    return _SlopMultiDragGestureRecognizer(
      debugOwner: this,
      allowedButtonsFilter: (buttons) => buttons == kPrimaryMouseButton,
    )..onStart = onStart;
  }
}

class _DraggableFileRow extends StatelessWidget {
  const _DraggableFileRow({
    required this.dragData,
    required this.icon,
    required this.name,
    required this.child,
  });

  final FileDragData dragData;
  final IconData icon;
  final String name;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final count = dragData.entries.length;
    final feedbackLabel = count == 1 ? name : '$count items';
    return _SlopDraggable<FileDragData>(
      data: dragData,
      dragAnchorStrategy: pointerDragAnchorStrategy,
      feedback: Material(
        elevation: 4,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        color: Theme.of(context).colorScheme.surfaceContainerHigh,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 17),
              const SizedBox(width: 8),
              Text(feedbackLabel),
            ],
          ),
        ),
      ),
      childWhenDragging: Opacity(opacity: 0.35, child: child),
      child: child,
    );
  }
}

class _FileRow extends StatefulWidget {
  const _FileRow({
    required this.icon,
    required this.name,
    this.selected = false,
    this.dimmed = false,
    this.dropHighlighted = false,
    required this.onTap,
    this.isDirectory = false,
    this.isSymbolicLink = false,
    this.isHidden = false,
    this.focused = true,
    this.isMobile = false,
    this.onDoubleTap,
    this.sizeText,
    this.modifiedText,
    this.permissionsText,
  });

  final IconData icon;
  final bool isDirectory;
  final bool isSymbolicLink;
  final bool isHidden;
  final String name;
  final String? sizeText;
  final String? modifiedText;
  final String? permissionsText;
  final bool selected;
  final bool focused;
  final bool dimmed;
  final bool dropHighlighted;
  final bool isMobile;
  final VoidCallback onTap;
  final VoidCallback? onDoubleTap;

  @override
  State<_FileRow> createState() => _FileRowState();
}

class _FileRowState extends State<_FileRow> {
  var _hovered = false;
  DateTime? _lastPrimaryDown;
  Offset? _lastPrimaryPosition;

  void _handleDesktopPointerDown(PointerDownEvent event) {
    if (event.buttons != kPrimaryMouseButton) return;
    final now = DateTime.now();
    final isDoubleClick =
        widget.onDoubleTap != null &&
        _lastPrimaryDown != null &&
        _lastPrimaryPosition != null &&
        now.difference(_lastPrimaryDown!) <= kDoubleTapTimeout &&
        (event.localPosition - _lastPrimaryPosition!).distance <=
            kDoubleTapSlop;

    if (isDoubleClick) {
      _lastPrimaryDown = null;
      _lastPrimaryPosition = null;
      widget.onDoubleTap!();
      return;
    }

    _lastPrimaryDown = now;
    _lastPrimaryPosition = event.localPosition;
    widget.onTap();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;

    final Color rowColor;
    if (widget.dropHighlighted) {
      rowColor = scheme.primary.withValues(alpha: 0.14);
    } else if (widget.selected) {
      rowColor = widget.focused
          ? scheme.secondaryContainer.withValues(alpha: 0.65)
          : scheme.surfaceContainerHighest.withValues(alpha: 0.55);
    } else if (_hovered) {
      rowColor = scheme.onSurface.withValues(alpha: 0.05);
    } else {
      rowColor = Colors.transparent;
    }

    final double contentOpacity = widget.dimmed
        ? 0.4
        : widget.isHidden
        ? 0.65
        : 1.0;

    final Color iconColor;
    if (widget.selected && widget.focused) {
      iconColor = scheme.onSecondaryContainer;
    } else if (widget.isDirectory) {
      iconColor = scheme.primary;
    } else {
      iconColor = scheme.onSurfaceVariant;
    }

    final Color textColor = widget.selected && widget.focused
        ? scheme.onSecondaryContainer
        : scheme.onSurface;

    final Color metaColor = widget.selected && widget.focused
        ? scheme.onSecondaryContainer.withValues(alpha: 0.8)
        : scheme.onSurfaceVariant;

    final monoMetaStyle = theme.textTheme.labelSmall?.copyWith(
      fontFamily: MaidKitFonts.mono,
      color: metaColor,
      fontFeatures: const [FontFeature.tabularFigures()],
    );

    final rowContent = Padding(
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.xs,
        vertical: 1,
      ),
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: rowColor,
          borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          border: widget.dropHighlighted
              ? Border.all(color: scheme.primary.withValues(alpha: 0.7))
              : null,
        ),
        child: Opacity(
          opacity: contentOpacity,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.sm),
            child: Row(
              children: [
                Icon(widget.icon, size: 18, color: iconColor),
                const SizedBox(width: 10),
                Expanded(
                  child: Row(
                    children: [
                      Flexible(
                        child: Text(
                          widget.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.bodySmall?.copyWith(
                            fontSize: 13,
                            color: textColor,
                            fontWeight: widget.isDirectory
                                ? FontWeight.w500
                                : FontWeight.w400,
                          ),
                        ),
                      ),
                      if (widget.isSymbolicLink) ...[
                        const SizedBox(width: 4),
                        Icon(Symbols.link, size: 13, color: metaColor),
                      ],
                    ],
                  ),
                ),
                if (widget.sizeText != null) ...[
                  const SizedBox(width: MaidKitSpace.sm),
                  SizedBox(
                    width: _kSizeColumnWidth,
                    child: Text(
                      widget.sizeText!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      textAlign: TextAlign.right,
                      style: monoMetaStyle,
                    ),
                  ),
                ],
                if (widget.modifiedText != null) ...[
                  const SizedBox(width: MaidKitSpace.md),
                  SizedBox(
                    width: _kModifiedColumnWidth,
                    child: Text(
                      widget.modifiedText!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      textAlign: TextAlign.right,
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: metaColor,
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                  ),
                ],
                if (widget.permissionsText != null) ...[
                  const SizedBox(width: MaidKitSpace.md),
                  SizedBox(
                    width: _kPermissionsColumnWidth,
                    child: Text(
                      widget.permissionsText!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      textAlign: TextAlign.right,
                      style: monoMetaStyle,
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );

    if (widget.isMobile) {
      return GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        onDoubleTap: widget.onDoubleTap,
        child: rowContent,
      );
    }

    // Desktop: instant 0ms selection and 0ms double-click without InkWell's
    // 300ms DoubleTapGestureRecognizer arena delay.
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: _handleDesktopPointerDown,
        child: rowContent,
      ),
    );
  }
}

class _ParentDirectoryRow extends StatefulWidget {
  const _ParentDirectoryRow({required this.onGoUp, this.disabled = false});

  final VoidCallback onGoUp;
  final bool disabled;

  @override
  State<_ParentDirectoryRow> createState() => _ParentDirectoryRowState();
}

class _ParentDirectoryRowState extends State<_ParentDirectoryRow> {
  var _hovered = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Tooltip(
      message: 'fileManagerGoUp'.tr(),
      child: MouseRegion(
        cursor: widget.disabled
            ? SystemMouseCursors.basic
            : SystemMouseCursors.click,
        onEnter: (_) => setState(() => _hovered = true),
        onExit: (_) => setState(() => _hovered = false),
        child: Listener(
          behavior: HitTestBehavior.opaque,
          onPointerDown: (event) {
            if (widget.disabled || event.buttons != kPrimaryMouseButton) return;
            widget.onGoUp();
          },
          child: SizedBox(
            height: _kFileRowExtent,
            child: Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.xs,
                vertical: 1,
              ),
              child: DecoratedBox(
                decoration: BoxDecoration(
                  color: _hovered
                      ? scheme.onSurface.withValues(alpha: 0.05)
                      : Colors.transparent,
                  borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                ),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: MaidKitSpace.sm,
                  ),
                  child: Row(
                    children: [
                      Icon(
                        Symbols.drive_folder_upload,
                        size: 18,
                        color: scheme.onSurfaceVariant,
                      ),
                      const SizedBox(width: 10),
                      Text(
                        '..',
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontSize: 13,
                          color: scheme.onSurfaceVariant,
                          fontWeight: FontWeight.w500,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

const _configFileExtensions = {
  '.conf',
  '.config',
  '.env',
  '.ini',
  '.json',
  '.lock',
  '.plist',
  '.properties',
  '.toml',
  '.xml',
  '.yaml',
  '.yml',
};

const _scriptFileExtensions = {
  '.app',
  '.appimage',
  '.bat',
  '.bin',
  '.c',
  '.cc',
  '.cmd',
  '.cpp',
  '.cs',
  '.dart',
  '.exe',
  '.fish',
  '.go',
  '.h',
  '.hpp',
  '.java',
  '.js',
  '.jsx',
  '.kt',
  '.mjs',
  '.php',
  '.pl',
  '.ps1',
  '.py',
  '.rb',
  '.rs',
  '.run',
  '.sh',
  '.swift',
  '.ts',
  '.tsx',
  '.zsh',
};

const _documentFileExtensions = {
  '.csv',
  '.doc',
  '.docx',
  '.log',
  '.md',
  '.odt',
  '.pdf',
  '.rtf',
  '.tex',
  '.text',
  '.txt',
  '.xls',
  '.xlsx',
};

const _archiveFileExtensions = {
  '.7z',
  '.bz2',
  '.gz',
  '.iso',
  '.rar',
  '.tar',
  '.tgz',
  '.xz',
  '.zip',
  '.zst',
};

const _imageFileExtensions = {
  '.avif',
  '.bmp',
  '.gif',
  '.heic',
  '.jpeg',
  '.jpg',
  '.png',
  '.svg',
  '.tif',
  '.tiff',
  '.webp',
};

const _videoFileExtensions = {
  '.avi',
  '.flv',
  '.m4v',
  '.mkv',
  '.mov',
  '.mp4',
  '.mpeg',
  '.webm',
  '.wmv',
};

const _audioFileExtensions = {'.aac', '.flac', '.m4a', '.mp3', '.ogg', '.wav'};

const _databaseFileExtensions = {'.db', '.sqlite', '.sqlite3', '.sql'};

String _formatModifiedTime(int? epochSeconds) {
  if (epochSeconds == null || epochSeconds <= 0) return '—';
  final dt = DateTime.fromMillisecondsSinceEpoch(epochSeconds * 1000).toLocal();
  final now = DateTime.now();
  String two(int n) => n.toString().padLeft(2, '0');
  if (dt.year == now.year && dt.month == now.month && dt.day == now.day) {
    return '${two(dt.hour)}:${two(dt.minute)}';
  }
  if (dt.year == now.year) {
    return '${two(dt.month)}-${two(dt.day)} ${two(dt.hour)}:${two(dt.minute)}';
  }
  return '${dt.year}-${two(dt.month)}-${two(dt.day)}';
}

String _formatPosixPermissions(SftpFileMode? mode) {
  if (mode == null) return '—';
  final v = mode.value;
  final buf = StringBuffer()
    ..write((v & 0x100) != 0 ? 'r' : '-')
    ..write((v & 0x080) != 0 ? 'w' : '-')
    ..write((v & 0x040) != 0 ? 'x' : '-')
    ..write((v & 0x020) != 0 ? 'r' : '-')
    ..write((v & 0x010) != 0 ? 'w' : '-')
    ..write((v & 0x008) != 0 ? 'x' : '-')
    ..write((v & 0x004) != 0 ? 'r' : '-')
    ..write((v & 0x002) != 0 ? 'w' : '-')
    ..write((v & 0x001) != 0 ? 'x' : '-');
  return buf.toString();
}

IconData _fileIcon(String name, {required bool isDirectory}) {
  if (isDirectory) return Symbols.folder;

  final lowerName = name.toLowerCase();
  if (lowerName == 'dockerfile' ||
      lowerName == 'containerfile' ||
      lowerName == 'docker-compose.yml' ||
      lowerName == 'docker-compose.yaml' ||
      lowerName == 'compose.yml' ||
      lowerName == 'compose.yaml' ||
      lowerName.startsWith('docker-compose') ||
      lowerName.startsWith('compose.') ||
      lowerName == '.dockerignore' ||
      lowerName == 'helmfile.yaml' ||
      lowerName.endsWith('.k8s.yaml') ||
      lowerName.endsWith('.k8s.yml')) {
    return Symbols.deployed_code;
  }
  if (lowerName.endsWith('.sh') ||
      lowerName.endsWith('.bash') ||
      lowerName.endsWith('.zsh') ||
      lowerName.endsWith('.fish') ||
      lowerName.endsWith('.ps1') ||
      lowerName.endsWith('.bat') ||
      lowerName.endsWith('.cmd')) {
    return Symbols.terminal;
  }
  if (lowerName == '.gitignore' ||
      lowerName == '.gitmodules' ||
      lowerName == '.gitattributes' ||
      lowerName.startsWith('.git')) {
    return Symbols.commit;
  }
  if (lowerName.endsWith('.md') ||
      lowerName.endsWith('.markdown') ||
      lowerName == 'readme' ||
      lowerName.startsWith('readme.') ||
      lowerName == 'license' ||
      lowerName.startsWith('license.') ||
      lowerName == 'changelog' ||
      lowerName.startsWith('changelog.')) {
    return Symbols.markdown;
  }
  if (lowerName.endsWith('.pem') ||
      lowerName.endsWith('.key') ||
      lowerName.endsWith('.pub') ||
      lowerName.endsWith('.crt') ||
      lowerName.endsWith('.cer') ||
      lowerName.endsWith('.pfx') ||
      lowerName.endsWith('.p12') ||
      lowerName == 'id_rsa' ||
      lowerName == 'id_ed25519' ||
      lowerName == 'authorized_keys' ||
      lowerName == 'known_hosts') {
    return Symbols.key;
  }
  if (lowerName.endsWith('.lock') ||
      lowerName == 'package-lock.json' ||
      lowerName == 'pnpm-lock.yaml' ||
      lowerName == 'yarn.lock' ||
      lowerName == 'cargo.lock' ||
      lowerName == 'gemfile.lock' ||
      lowerName == 'composer.lock' ||
      lowerName == 'pubspec.lock') {
    return Symbols.lock;
  }
  if (lowerName.endsWith('.html') || lowerName.endsWith('.htm')) {
    return Symbols.html;
  }
  if (lowerName.endsWith('.css') ||
      lowerName.endsWith('.scss') ||
      lowerName.endsWith('.sass') ||
      lowerName.endsWith('.less')) {
    return Symbols.css;
  }
  if (lowerName.endsWith('.js') ||
      lowerName.endsWith('.mjs') ||
      lowerName.endsWith('.cjs') ||
      lowerName.endsWith('.jsx') ||
      lowerName.endsWith('.ts') ||
      lowerName.endsWith('.tsx')) {
    return Symbols.javascript;
  }
  if (lowerName.endsWith('.json') ||
      lowerName.endsWith('.json5') ||
      lowerName.endsWith('.jsonc')) {
    return Symbols.data_object;
  }
  if (_hasFileExtension(lowerName, _configFileExtensions)) {
    return Symbols.settings;
  }
  if (lowerName == 'makefile' ||
      _hasFileExtension(lowerName, _scriptFileExtensions)) {
    return Symbols.code;
  }
  if (_hasFileExtension(lowerName, _databaseFileExtensions)) {
    return Symbols.database;
  }
  if (_hasFileExtension(lowerName, _archiveFileExtensions)) {
    return Symbols.archive;
  }
  if (_hasFileExtension(lowerName, _videoFileExtensions)) {
    return Symbols.video_file;
  }
  if (_hasFileExtension(lowerName, _imageFileExtensions)) {
    return Symbols.image;
  }
  if (_hasFileExtension(lowerName, _audioFileExtensions)) {
    return Symbols.audio_file;
  }
  if (_hasFileExtension(lowerName, _documentFileExtensions)) {
    return Symbols.article;
  }
  return Symbols.description;
}

bool _hasFileExtension(String name, Set<String> extensions) =>
    extensions.any(name.endsWith);

bool _isHiddenFileName(String name) => name.startsWith('.');

String _joinRemotePath(String directory, String name) =>
    directory == '/' ? '/$name' : '$directory/$name';

String _shellQuote(String value) => "'${value.replaceAll("'", "'\\\"'\\\"'")}'";

bool _isSupportedArchive(String filename) {
  final name = filename.toLowerCase();
  return name.endsWith('.zip') ||
      name.endsWith('.tar.gz') ||
      name.endsWith('.tgz');
}

String _parentRemotePath(String path) {
  if (path == '/' || path.isEmpty) return '/';
  final normalized = path.endsWith('/')
      ? path.substring(0, path.length - 1)
      : path;
  final index = normalized.lastIndexOf('/');
  if (index <= 0) return '/';
  return normalized.substring(0, index);
}

bool _isSameOrDescendantPath(String targetDir, String entryPath) {
  final normalizedTarget = targetDir.endsWith('/') && targetDir.length > 1
      ? targetDir.substring(0, targetDir.length - 1)
      : targetDir;
  final normalizedEntry = entryPath.endsWith('/') && entryPath.length > 1
      ? entryPath.substring(0, entryPath.length - 1)
      : entryPath;
  if (normalizedTarget == normalizedEntry) return true;
  if (normalizedEntry == '/') return true;
  return normalizedTarget.startsWith('$normalizedEntry/');
}

String _formatBytes(int? bytes) {
  if (bytes == null) return 'Unknown size';
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
  return '${(bytes / 1024 / 1024).toStringAsFixed(1)} MB';
}
