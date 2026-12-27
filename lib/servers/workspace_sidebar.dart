import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/agent/agent_page.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'file_management_state.dart';
import 'file_management_tab.dart';
import 'server_connection_actions.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'terminal_session_adapter.dart';
import 'terminal_tabs_provider.dart';

/// Width below which the workspace hides the sidebar instead of squeezing the
/// document area into an unusable strip.
const double workspaceSidebarMinBreakpoint = 1024.0;

/// Minimum and maximum widths for the user-resizable workspace sidebar.
const double workspaceSidebarMinWidth = 260.0;
const double workspaceSidebarMaxWidth = 640.0;

/// Which tool the workspace sidebar is showing.
enum WorkspaceSidebarSection { files, agent }

/// How the file-transfer panel chooses its server.
enum FileTransferServerMode {
  /// Follow the server the active terminal is connected to.
  follow,

  /// Stay on the server the user pinned.
  fixed,
}

/// One-shot directory navigation request targeting a server's sidebar file
/// browser (e.g. from a terminal's context menu "Open File Management").
class SidebarFileNavigationRequest {
  const SidebarFileNavigationRequest({
    required this.id,
    required this.serverId,
    required this.path,
  });

  final int id;
  final int serverId;
  final String path;
}

class WorkspaceSidebarState {
  const WorkspaceSidebarState({
    this.visible = false,
    this.section = WorkspaceSidebarSection.files,
    this.transferMode = FileTransferServerMode.follow,
    this.fixedServerId,
    this.fileNavigationRequest,
    this.width,
  });

  final bool visible;
  final WorkspaceSidebarSection section;
  final FileTransferServerMode transferMode;
  final int? fixedServerId;
  final SidebarFileNavigationRequest? fileNavigationRequest;
  final double? width;

  WorkspaceSidebarState copyWith({
    bool? visible,
    WorkspaceSidebarSection? section,
    FileTransferServerMode? transferMode,
    int? fixedServerId,
    bool clearFixedServer = false,
    SidebarFileNavigationRequest? fileNavigationRequest,
    double? width,
    bool clearWidth = false,
  }) => WorkspaceSidebarState(
    visible: visible ?? this.visible,
    section: section ?? this.section,
    transferMode: transferMode ?? this.transferMode,
    fixedServerId: clearFixedServer
        ? null
        : fixedServerId ?? this.fixedServerId,
    fileNavigationRequest: fileNavigationRequest ?? this.fileNavigationRequest,
    width: clearWidth ? null : width ?? this.width,
  );
}

final workspaceSidebarProvider =
    NotifierProvider<WorkspaceSidebarNotifier, WorkspaceSidebarState>(
      WorkspaceSidebarNotifier.new,
    );

class WorkspaceSidebarNotifier extends Notifier<WorkspaceSidebarState> {
  int? _lastFollowServerId;
  int _navigationSeq = 0;

  /// The most recent terminal server the follow mode saw, kept while the
  /// selected tab is something other than a terminal.
  int? get lastFollowServerId => _lastFollowServerId;

  @override
  WorkspaceSidebarState build() {
    final tabs = ref.read(terminalTabsProvider);
    final activeTerminalServerId = ref.read(followedTerminalServerIdProvider);
    final initial =
        activeTerminalServerId ??
        tabs.tabs
            .map(terminalServerIdForWorkspaceTab)
            .whereType<int>()
            .firstOrNull;
    if (initial != null) _lastFollowServerId = initial;

    // The sidebar opens only when the user asks for it; following a terminal
    // only remembers its host for the next manual open.
    ref.listen<int?>(followedTerminalServerIdProvider, (_, next) {
      if (next != null) _lastFollowServerId = next;
    });
    return const WorkspaceSidebarState();
  }

  void setVisible(bool value) {
    if (state.visible == value) return;
    state = state.copyWith(visible: value);
  }

  void toggleVisible() => setVisible(!state.visible);

  void setSection(WorkspaceSidebarSection section) {
    if (state.section == section) return;
    state = state.copyWith(section: section);
  }

  void setTransferMode(FileTransferServerMode mode) {
    if (state.transferMode == mode) return;
    state = state.copyWith(transferMode: mode);
  }

  void setFixedServerId(int? serverId) {
    if (state.fixedServerId == serverId) return;
    state = serverId == null
        ? state.copyWith(clearFixedServer: true)
        : state.copyWith(fixedServerId: serverId);
  }

  void setWidth(double width) {
    final clamped = width.clamp(
      workspaceSidebarMinWidth,
      workspaceSidebarMaxWidth,
    );
    if (state.width == clamped) return;
    state = state.copyWith(width: clamped);
  }

  void resetWidth() {
    if (state.width == null) return;
    state = state.copyWith(clearWidth: true);
  }

  /// Opens the sidebar to the file-transfer section for [serverId], optionally
  /// navigating its file browser to [path] (such as a terminal's current
  /// working directory).
  void openFilesForServer(int serverId, {String? path}) {
    _lastFollowServerId = serverId;
    final trimmedPath = path?.trim();
    final request = (trimmedPath != null && trimmedPath.isNotEmpty)
        ? SidebarFileNavigationRequest(
            id: ++_navigationSeq,
            serverId: serverId,
            path: trimmedPath,
          )
        : state.fileNavigationRequest;
    state = state.copyWith(
      visible: true,
      section: WorkspaceSidebarSection.files,
      fixedServerId: state.transferMode == FileTransferServerMode.fixed
          ? serverId
          : state.fixedServerId,
      fileNavigationRequest: request,
    );
  }
}

/// The terminal tab a workspace tab is showing, or null for a non-terminal
/// tab. The focused pane wins; otherwise the tab's first terminal answers.
TerminalTab? terminalForWorkspaceTab(WorkspaceTab? tab) {
  if (tab == null) return null;
  final focused = tab.focusedPane?.tab;
  if (focused is TerminalTab) return focused;
  for (final content in tab.tabs) {
    if (content is TerminalTab) return content;
  }
  return null;
}

/// The server a terminal tab is showing, or null for a non-terminal tab.
int? terminalServerIdForWorkspaceTab(WorkspaceTab? tab) =>
    terminalForWorkspaceTab(tab)?.serverId;

/// The terminal server the sidebar follows in auto-follow mode.
///
/// Only the selected tab answers here; the sidebar notifier remembers the last
/// non-null value so switching to a dashboard does not lose the followed host.
final followedTerminalServerIdProvider = Provider<int?>((ref) {
  final state = ref.watch(terminalTabsProvider);
  return terminalServerIdForWorkspaceTab(state.selectedTab);
});

/// The terminal whose working directory the sidebar follows.
final _activeWorkspaceTerminalProvider = Provider<TerminalTab?>((ref) {
  final state = ref.watch(terminalTabsProvider);
  return terminalForWorkspaceTab(state.selectedTab);
});

/// The working directory of the selected tab's active terminal, updated as
/// the shell reports new OSC 7 directories.
final followedTerminalDirectoryProvider =
    NotifierProvider<FollowedTerminalDirectoryNotifier, String?>(
      FollowedTerminalDirectoryNotifier.new,
    );

class FollowedTerminalDirectoryNotifier extends Notifier<String?> {
  StreamSubscription<String?>? _subscription;

  @override
  String? build() {
    _subscription?.cancel();
    _subscription = null;
    final terminal = ref.watch(_activeWorkspaceTerminalProvider)?.terminal;
    if (terminal case final TerminalDirectoryChanges source) {
      final subscription = source.directoryChanges.listen((directory) {
        state = _normalize(directory);
      });
      _subscription = subscription;
      ref.onDispose(subscription.cancel);
    }
    return _normalize(terminal?.currentDirectory);
  }

  static String? _normalize(String? path) {
    final trimmed = path?.trim();
    return trimmed == null || trimmed.isEmpty ? null : trimmed;
  }
}

/// The workspace's persistent sidebar, shared by every tab.
///
/// File transfer and the agent chat live here instead of as split panes beside
/// a terminal: the sidebar stays put across tab switches, while the file panel
/// can follow whichever host the active terminal is connected to or stay
/// pinned to one server.
///
/// Styled as a dividerless Island card matching Solian's `AccountScreen`
/// two-pane pattern: separated from the main pane by workspace canvas space
/// and rounded top corners rather than a border rule.
class WorkspaceSidebar extends ConsumerStatefulWidget {
  const WorkspaceSidebar({super.key, required this.width});

  final double width;

  @override
  ConsumerState<WorkspaceSidebar> createState() => _WorkspaceSidebarState();
}

class _WorkspaceSidebarState extends ConsumerState<WorkspaceSidebar> {
  final _visited = <WorkspaceSidebarSection>{};

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final state = ref.watch(workspaceSidebarProvider);
    final notifier = ref.read(workspaceSidebarProvider.notifier);
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];
    final activeTerminalServerId = ref.watch(followedTerminalServerIdProvider);
    final followedId = activeTerminalServerId ?? notifier.lastFollowServerId;
    final followedDirectory = ref.watch(followedTerminalDirectoryProvider);
    _visited.add(state.section);

    final transferServerId = switch (state.transferMode) {
      FileTransferServerMode.follow => followedId,
      FileTransferServerMode.fixed => state.fixedServerId,
    };
    final transferServer = servers
        .where((server) => server.id == transferServerId)
        .firstOrNull;
    final followedServer = servers
        .where((server) => server.id == followedId)
        .firstOrNull;
    // Only drive the browser while the sidebar is actually on screen in
    // follow mode for an active terminal; opening the sidebar later catches
    // up to the latest directory.
    final followedPath =
        state.visible &&
            state.section == WorkspaceSidebarSection.files &&
            state.transferMode == FileTransferServerMode.follow &&
            activeTerminalServerId != null &&
            activeTerminalServerId == transferServer?.id
        ? followedDirectory
        : null;

    final sheetColor = scheme.surfaceContainerLow;
    return SizedBox(
      width: widget.width,
      child: Theme(
        data: theme.copyWith(
          scaffoldBackgroundColor: sheetColor,
          canvasColor: sheetColor,
          cardTheme: theme.cardTheme.copyWith(color: scheme.surfaceContainer),
        ),
        child: Card(
          elevation: 0,
          surfaceTintColor: Colors.transparent,
          color: sheetColor,
          margin: EdgeInsets.zero,
          clipBehavior: Clip.antiAlias,
          shape: const RoundedRectangleBorder(
            borderRadius: MaidKitRadius.cardRadius,
          ),
          child: Column(
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  MaidKitSpace.sm,
                  MaidKitSpace.sm,
                  MaidKitSpace.sm,
                  MaidKitSpace.xs,
                ),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: scheme.surfaceContainer,
                    borderRadius: BorderRadius.circular(MaidKitRadius.md),
                  ),
                  child: Padding(
                    padding: const EdgeInsets.all(3),
                    child: Row(
                      children: [
                        Expanded(
                          child: FileDragHoverSwitch(
                            enabled:
                                state.section != WorkspaceSidebarSection.files,
                            onActivate: () => notifier.setSection(
                              WorkspaceSidebarSection.files,
                            ),
                            child: _SidebarSectionButton(
                              icon: Symbols.folder_open,
                              label: 'sidebarFiles'.tr(),
                              selected:
                                  state.section ==
                                  WorkspaceSidebarSection.files,
                              onTap: () => notifier.setSection(
                                WorkspaceSidebarSection.files,
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 3),
                        Expanded(
                          child: _SidebarSectionButton(
                            icon: Symbols.smart_toy,
                            label: 'sidebarAgent'.tr(),
                            selected:
                                state.section == WorkspaceSidebarSection.agent,
                            onTap: () => notifier.setSection(
                              WorkspaceSidebarSection.agent,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              Expanded(
                child: Stack(
                  fit: StackFit.expand,
                  children: [
                    for (final section in WorkspaceSidebarSection.values)
                      if (_visited.contains(section))
                        Offstage(
                          offstage: state.section != section,
                          child: ExcludeFocus(
                            excluding: state.section != section,
                            child: TickerMode(
                              enabled: state.section == section,
                              child: switch (section) {
                                WorkspaceSidebarSection.files =>
                                  _SidebarFilesSection(
                                    state: state,
                                    notifier: notifier,
                                    servers: servers,
                                    followedId: followedId,
                                    followedServer: followedServer,
                                    transferServer: transferServer,
                                    followedPath: followedPath,
                                  ),
                                WorkspaceSidebarSection.agent =>
                                  const _SidebarAgentSection(),
                              },
                            ),
                          ),
                        ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _SidebarSectionButton extends StatelessWidget {
  const _SidebarSectionButton({
    required this.icon,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final foreground = selected
        ? scheme.onSecondaryContainer
        : scheme.onSurfaceVariant;
    return Tooltip(
      message: label,
      child: Material(
        color: Colors.transparent,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 180),
            curve: Curves.easeOutCubic,
            height: 32,
            alignment: Alignment.center,
            padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.sm),
            decoration: BoxDecoration(
              color: selected ? scheme.secondaryContainer : Colors.transparent,
              borderRadius: BorderRadius.circular(MaidKitRadius.sm),
            ),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(icon, size: 16, color: foreground),
                const SizedBox(width: 6),
                Flexible(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelMedium?.copyWith(
                      fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                      color: foreground,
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

class _SidebarFilesSection extends StatelessWidget {
  const _SidebarFilesSection({
    required this.state,
    required this.notifier,
    required this.servers,
    required this.followedId,
    required this.followedServer,
    required this.transferServer,
    required this.followedPath,
  });

  final WorkspaceSidebarState state;
  final WorkspaceSidebarNotifier notifier;
  final List<Server> servers;
  final int? followedId;
  final Server? followedServer;
  final Server? transferServer;
  final String? followedPath;

  @override
  Widget build(BuildContext context) {
    final server = transferServer;
    final fixedId = state.fixedServerId;
    final fixedValue = servers.any((server) => server.id == fixedId)
        ? fixedId
        : null;
    final navRequest =
        server != null && state.fileNavigationRequest?.serverId == server.id
        ? state.fileNavigationRequest
        : null;

    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(
            MaidKitSpace.sm,
            MaidKitSpace.xs,
            MaidKitSpace.sm,
            MaidKitSpace.xs,
          ),
          child: _SidebarFileTargetBar(
            mode: state.transferMode,
            servers: servers,
            followedId: followedId,
            followedServer: followedServer,
            transferServer: server,
            fixedValue: fixedValue,
            notifier: notifier,
          ),
        ),
        Expanded(
          child: server == null
              ? MaidKitEmptyState(
                  compact: true,
                  icon: Symbols.folder_open,
                  title: state.transferMode == FileTransferServerMode.follow
                      ? 'sidebarFileNoTerminalTitle'.tr()
                      : 'sidebarFileNoServerTitle'.tr(),
                  description:
                      state.transferMode == FileTransferServerMode.follow
                      ? 'sidebarFileNoTerminalHint'.tr()
                      : 'sidebarFileNoServerHint'.tr(),
                )
              : _SidebarFileBrowser(
                  key: ValueKey('sidebar-files-${server.id}'),
                  server: server,
                  requestedPath: navRequest?.path,
                  requestedPathVersion: navRequest?.id,
                  followedPath: followedPath,
                ),
        ),
      ],
    );
  }
}

sealed class _SidebarHostChoice {
  const _SidebarHostChoice();
}

final class _FollowTerminalChoice extends _SidebarHostChoice {
  const _FollowTerminalChoice();
}

final class _PinServerChoice extends _SidebarHostChoice {
  const _PinServerChoice(this.serverId);

  final int serverId;
}

/// Compact, borderless host target bar for the sidebar file browser.
///
/// Combines the current host readout, server picker menu (auto-follow or any
/// pinned server), and a one-click pin toggle into a single tonal row.
class _SidebarFileTargetBar extends StatelessWidget {
  const _SidebarFileTargetBar({
    required this.mode,
    required this.servers,
    required this.followedId,
    required this.followedServer,
    required this.transferServer,
    required this.fixedValue,
    required this.notifier,
  });

  final FileTransferServerMode mode;
  final List<Server> servers;
  final int? followedId;
  final Server? followedServer;
  final Server? transferServer;
  final int? fixedValue;
  final WorkspaceSidebarNotifier notifier;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isFollow = mode == FileTransferServerMode.follow;
    final activeServer = transferServer;
    final label = isFollow
        ? (followedServer == null
              ? 'sidebarFileNoTerminal'.tr()
              : 'sidebarFileFollowing'.tr(args: [followedServer!.name]))
        : (activeServer?.name ?? 'sidebarFileSelectServer'.tr());

    return Material(
      color: scheme.surfaceContainer,
      borderRadius: BorderRadius.circular(MaidKitRadius.md),
      clipBehavior: Clip.antiAlias,
      child: SizedBox(
        height: 34,
        child: Row(
          children: [
            Expanded(
              child: PopupMenuButton<_SidebarHostChoice>(
                tooltip: isFollow
                    ? 'sidebarFileFollow'.tr()
                    : 'sidebarFileSelectServer'.tr(),
                position: PopupMenuPosition.under,
                onSelected: (choice) {
                  switch (choice) {
                    case _FollowTerminalChoice():
                      notifier.setTransferMode(FileTransferServerMode.follow);
                    case _PinServerChoice(:final serverId):
                      notifier.setFixedServerId(serverId);
                      notifier.setTransferMode(FileTransferServerMode.fixed);
                  }
                },
                itemBuilder: (context) => [
                  PopupMenuItem<_SidebarHostChoice>(
                    value: const _FollowTerminalChoice(),
                    child: Row(
                      children: [
                        Icon(
                          Symbols.sync,
                          size: 16,
                          color: isFollow
                              ? scheme.primary
                              : scheme.onSurfaceVariant,
                        ),
                        const SizedBox(width: MaidKitSpace.sm),
                        Expanded(
                          child: Text(
                            'sidebarFileFollow'.tr(),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                        if (isFollow)
                          Icon(Symbols.check, size: 16, color: scheme.primary),
                      ],
                    ),
                  ),
                  if (servers.isNotEmpty) const PopupMenuDivider(height: 8),
                  for (final s in servers)
                    PopupMenuItem<_SidebarHostChoice>(
                      value: _PinServerChoice(s.id),
                      child: Row(
                        children: [
                          Icon(
                            Symbols.dns,
                            size: 16,
                            color: !isFollow && fixedValue == s.id
                                ? scheme.primary
                                : scheme.onSurfaceVariant,
                          ),
                          const SizedBox(width: MaidKitSpace.sm),
                          Expanded(
                            child: Text(
                              s.name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                          if (!isFollow && fixedValue == s.id)
                            Icon(
                              Symbols.check,
                              size: 16,
                              color: scheme.primary,
                            ),
                        ],
                      ),
                    ),
                ],
                child: Padding(
                  padding: const EdgeInsets.only(
                    left: MaidKitSpace.md - 2,
                    right: MaidKitSpace.xs,
                  ),
                  child: Row(
                    children: [
                      Icon(
                        isFollow ? Symbols.link : Symbols.push_pin,
                        size: 15,
                        color: activeServer == null
                            ? scheme.onSurfaceVariant
                            : scheme.primary,
                      ),
                      const SizedBox(width: 6),
                      Expanded(
                        child: Text(
                          label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelMedium?.copyWith(
                            fontWeight: FontWeight.w500,
                            color: activeServer == null
                                ? scheme.onSurfaceVariant
                                : scheme.onSurface,
                          ),
                        ),
                      ),
                      Icon(
                        Symbols.unfold_more,
                        size: 15,
                        color: scheme.onSurfaceVariant,
                      ),
                    ],
                  ),
                ),
              ),
            ),
            IconButton(
              tooltip: (isFollow ? 'sidebarFileFixed' : 'sidebarFileFollow')
                  .tr(),
              visualDensity: VisualDensity.compact,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(minWidth: 32, minHeight: 32),
              style: isFollow
                  ? null
                  : IconButton.styleFrom(
                      backgroundColor: scheme.secondaryContainer,
                      foregroundColor: scheme.onSecondaryContainer,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                      ),
                    ),
              onPressed: () {
                if (isFollow) {
                  if (fixedValue == null) {
                    notifier.setFixedServerId(
                      followedId ?? servers.firstOrNull?.id,
                    );
                  }
                  notifier.setTransferMode(FileTransferServerMode.fixed);
                } else {
                  notifier.setTransferMode(FileTransferServerMode.follow);
                }
              },
              icon: Icon(
                Symbols.push_pin,
                size: 15,
                color: isFollow
                    ? scheme.onSurfaceVariant
                    : scheme.onSecondaryContainer,
              ),
            ),
            const SizedBox(width: 2),
          ],
        ),
      ),
    );
  }
}

/// Reuses the file manager's own tab render for the sidebar, connecting the
/// host first when its transport is not up yet.
class _SidebarFileBrowser extends ConsumerStatefulWidget {
  const _SidebarFileBrowser({
    super.key,
    required this.server,
    this.requestedPath,
    this.requestedPathVersion,
    this.followedPath,
  });

  final Server server;
  final String? requestedPath;
  final int? requestedPathVersion;

  /// Working directory of the active terminal when this browser should follow
  /// it, or null when not following.
  final String? followedPath;

  @override
  ConsumerState<_SidebarFileBrowser> createState() =>
      _SidebarFileBrowserState();
}

class _SidebarFileBrowserState extends ConsumerState<_SidebarFileBrowser> {
  var _connecting = false;
  var _followOverridden = false;
  String? _activePath;
  String? _lastFollowedPath;
  var _pathVersion = 0;

  @override
  void initState() {
    super.initState();
    _activePath =
        _nonEmpty(widget.requestedPath) ?? _nonEmpty(widget.followedPath);
    _lastFollowedPath = _nonEmpty(widget.followedPath);
  }

  @override
  void didUpdateWidget(covariant _SidebarFileBrowser oldWidget) {
    super.didUpdateWidget(oldWidget);
    final requestedPath = _nonEmpty(widget.requestedPath);
    final explicitRequest =
        requestedPath != null &&
        (widget.requestedPathVersion != oldWidget.requestedPathVersion ||
            requestedPath != _nonEmpty(oldWidget.requestedPath));
    if (explicitRequest) {
      // An explicit request (such as the terminal context menu) is a fresh
      // user action, so following the terminal directory resumes from there.
      _followOverridden = false;
      _acceptPath(requestedPath);
    }
    final followedPath = _nonEmpty(widget.followedPath);
    if (followedPath != null) {
      if (!_followOverridden &&
          followedPath != _lastFollowedPath &&
          followedPath != _activePath) {
        _acceptPath(followedPath);
      }
      _lastFollowedPath = followedPath;
    }
  }

  void _acceptPath(String path) {
    _activePath = path;
    _pathVersion++;
  }

  void _handleUserRemoteNavigation() {
    _followOverridden = true;
  }

  static String? _nonEmpty(String? path) {
    final trimmed = path?.trim();
    return trimmed == null || trimmed.isEmpty ? null : trimmed;
  }

  Future<void> _connect() async {
    if (_connecting) return;
    setState(() => _connecting = true);
    await connectForStatistics(context, ref, widget.server);
    if (!mounted) return;
    setState(() => _connecting = false);
    ref.invalidate(sessionsProvider);
  }

  bool get _connected {
    if (kIsWeb) return widget.server.hasMaidCafeTerminalRoute;
    return ref.read(connectionManagerProvider).clientFor(widget.server.id) !=
        null;
  }

  @override
  Widget build(BuildContext context) {
    // The session feed is the signal that a terminal opened on the host; a
    // rebuild here re-checks the transport and mounts the browser.
    ref.watch(sessionsProvider);
    final server = widget.server;
    if (!_connected) {
      return MaidKitEmptyState(
        compact: true,
        icon: Symbols.folder_open,
        title: 'sidebarFileConnectTitle'.tr(),
        description: 'sidebarFileConnectHint'.tr(args: [server.name]),
        action: FilledButton.tonalIcon(
          onPressed: _connecting ? null : _connect,
          icon: _connecting
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Symbols.link, size: 18),
          label: Text(
            _connecting
                ? 'sidebarFileConnecting'.tr()
                : 'sidebarFileConnect'.tr(),
          ),
        ),
      );
    }
    final tab = FileManagementTab(
      id: 'sidebar-files-${server.id}',
      serverId: server.id,
      serverName: server.name,
      initialPath: _activePath,
    );
    return ClipRect(
      child: FileManagementTabView(
        key: ValueKey('sidebar-files-view-${server.id}'),
        tab: tab,
        requestedPath: _activePath,
        requestedPathVersion: _pathVersion,
        onUserRemoteNavigation: _handleUserRemoteNavigation,
      ),
    );
  }
}

/// Reuses the agent chat's own tab render inside the sidebar, presenting
/// conversation history as a bottom sheet rather than a nested sidebar.
class _SidebarAgentSection extends StatelessWidget {
  const _SidebarAgentSection();

  @override
  Widget build(BuildContext context) => const AgentPage(
    tabId: 'workspace-sidebar-agent',
    autofocus: false,
    historyAsSheet: true,
    onTitleChanged: _noopTitle,
    onWorkingChanged: _noopWorking,
  );

  static void _noopTitle(String _) {}
  static void _noopWorking(bool _) {}
}
