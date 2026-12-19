import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/agent/agent_page.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'file_management_tab.dart';
import 'server_connection_actions.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'terminal_tabs_provider.dart';

/// Width below which the workspace hides the sidebar instead of squeezing the
/// document area into an unusable strip.
const double workspaceSidebarMinBreakpoint = 1024.0;

/// Which tool the workspace sidebar is showing.
enum WorkspaceSidebarSection { files, agent }

/// How the file-transfer panel chooses its server.
enum FileTransferServerMode {
  /// Follow the server the active terminal is connected to.
  follow,

  /// Stay on the server the user pinned.
  fixed,
}

class WorkspaceSidebarState {
  const WorkspaceSidebarState({
    this.visible = true,
    this.section = WorkspaceSidebarSection.files,
    this.transferMode = FileTransferServerMode.follow,
    this.fixedServerId,
  });

  final bool visible;
  final WorkspaceSidebarSection section;
  final FileTransferServerMode transferMode;
  final int? fixedServerId;

  WorkspaceSidebarState copyWith({
    bool? visible,
    WorkspaceSidebarSection? section,
    FileTransferServerMode? transferMode,
    int? fixedServerId,
    bool clearFixedServer = false,
  }) => WorkspaceSidebarState(
    visible: visible ?? this.visible,
    section: section ?? this.section,
    transferMode: transferMode ?? this.transferMode,
    fixedServerId: clearFixedServer
        ? null
        : fixedServerId ?? this.fixedServerId,
  );
}

final workspaceSidebarProvider =
    NotifierProvider<WorkspaceSidebarNotifier, WorkspaceSidebarState>(
      WorkspaceSidebarNotifier.new,
    );

class WorkspaceSidebarNotifier extends Notifier<WorkspaceSidebarState> {
  int? _lastFollowServerId;

  /// The most recent terminal server the follow mode saw, kept while the
  /// selected tab is something other than a terminal.
  int? get lastFollowServerId => _lastFollowServerId;

  @override
  WorkspaceSidebarState build() {
    final tabs = ref.read(terminalTabsProvider);
    final initial =
        ref.read(followedTerminalServerIdProvider) ??
        tabs.tabs
            .map(terminalServerIdForWorkspaceTab)
            .whereType<int>()
            .firstOrNull;
    if (initial != null) _lastFollowServerId = initial;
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
}

/// The server a terminal tab is showing, or null for a non-terminal tab.
int? terminalServerIdForWorkspaceTab(WorkspaceTab? tab) {
  if (tab == null) return null;
  final focused = tab.focusedPane?.tab;
  if (focused is TerminalTab) return focused.serverId;
  for (final content in tab.tabs) {
    if (content is TerminalTab) return content.serverId;
  }
  return null;
}

/// The terminal server the sidebar follows in auto-follow mode.
///
/// Only the selected tab answers here; the sidebar notifier remembers the last
/// non-null value so switching to a dashboard does not lose the followed host.
final followedTerminalServerIdProvider = Provider<int?>((ref) {
  final state = ref.watch(terminalTabsProvider);
  return terminalServerIdForWorkspaceTab(state.selectedTab);
});

/// The workspace's persistent sidebar, shared by every tab.
///
/// File transfer and the agent chat live here instead of as split panes beside
/// a terminal: the sidebar stays put across tab switches, while the file panel
/// can follow whichever host the active terminal is connected to or stay
/// pinned to one server.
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
    final followedId =
        ref.watch(followedTerminalServerIdProvider) ??
        notifier.lastFollowServerId;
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

    return Container(
      width: widget.width,
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLowest,
        border: Border(
          left: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.5)),
        ),
      ),
      child: Column(
        children: [
          SizedBox(
            height: 40,
            child: Row(
              children: [
                Expanded(
                  child: _SidebarSectionButton(
                    icon: Symbols.folder_open,
                    label: 'sidebarFiles'.tr(),
                    selected: state.section == WorkspaceSidebarSection.files,
                    onTap: () =>
                        notifier.setSection(WorkspaceSidebarSection.files),
                  ),
                ),
                Expanded(
                  child: _SidebarSectionButton(
                    icon: Symbols.smart_toy,
                    label: 'sidebarAgent'.tr(),
                    selected: state.section == WorkspaceSidebarSection.agent,
                    onTap: () =>
                        notifier.setSection(WorkspaceSidebarSection.agent),
                  ),
                ),
                IconButton(
                  tooltip: 'sidebarHide'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints(
                    minWidth: 36,
                    minHeight: 36,
                  ),
                  onPressed: () => notifier.setVisible(false),
                  icon: const Icon(Symbols.close, size: 18),
                ),
              ],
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
    return Tooltip(
      message: label,
      child: InkWell(
        onTap: onTap,
        child: Container(
          height: 40,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            border: Border(
              bottom: BorderSide(
                color: selected ? scheme.primary : Colors.transparent,
                width: 2,
              ),
            ),
          ),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(
                icon,
                size: 16,
                color: selected ? scheme.primary : scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 6),
              Flexible(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium?.copyWith(
                    fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                    color: selected
                        ? scheme.onSurface
                        : scheme.onSurfaceVariant,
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

class _SidebarFilesSection extends StatelessWidget {
  const _SidebarFilesSection({
    required this.state,
    required this.notifier,
    required this.servers,
    required this.followedId,
    required this.followedServer,
    required this.transferServer,
  });

  final WorkspaceSidebarState state;
  final WorkspaceSidebarNotifier notifier;
  final List<Server> servers;
  final int? followedId;
  final Server? followedServer;
  final Server? transferServer;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final server = transferServer;
    final fixedId = state.fixedServerId;
    final fixedValue = servers.any((server) => server.id == fixedId)
        ? fixedId
        : null;

    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(
            MaidKitSpace.sm,
            MaidKitSpace.sm,
            MaidKitSpace.sm,
            MaidKitSpace.xs,
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SegmentedButton<FileTransferServerMode>(
                segments: [
                  ButtonSegment(
                    value: FileTransferServerMode.follow,
                    icon: const Icon(Symbols.sync, size: 16),
                    label: Text('sidebarFileFollow'.tr()),
                  ),
                  ButtonSegment(
                    value: FileTransferServerMode.fixed,
                    icon: const Icon(Symbols.push_pin, size: 16),
                    label: Text('sidebarFileFixed'.tr()),
                  ),
                ],
                selected: {state.transferMode},
                showSelectedIcon: false,
                style: const ButtonStyle(
                  visualDensity: VisualDensity.compact,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                onSelectionChanged: (selection) {
                  final mode = selection.first;
                  if (mode == FileTransferServerMode.fixed &&
                      fixedValue == null) {
                    notifier.setFixedServerId(
                      followedId ?? servers.firstOrNull?.id,
                    );
                  }
                  notifier.setTransferMode(mode);
                },
              ),
              const SizedBox(height: 6),
              if (state.transferMode == FileTransferServerMode.follow)
                Row(
                  children: [
                    Icon(
                      Symbols.link,
                      size: 16,
                      color: followedServer == null
                          ? scheme.onSurfaceVariant
                          : scheme.primary,
                    ),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Text(
                        followedServer == null
                            ? 'sidebarFileNoTerminal'.tr()
                            : 'sidebarFileFollowing'.tr(
                                args: [followedServer!.name],
                              ),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: followedServer == null
                              ? scheme.onSurfaceVariant
                              : scheme.onSurface,
                        ),
                      ),
                    ),
                  ],
                )
              else
                InputDecorator(
                  decoration: const InputDecoration(
                    isDense: true,
                    contentPadding: EdgeInsets.symmetric(
                      horizontal: MaidKitSpace.sm,
                      vertical: 4,
                    ),
                  ),
                  child: DropdownButtonHideUnderline(
                    child: DropdownButton<int>(
                      isDense: true,
                      isExpanded: true,
                      value: fixedValue,
                      hint: Text('sidebarFileSelectServer'.tr()),
                      items: [
                        for (final server in servers)
                          DropdownMenuItem(
                            value: server.id,
                            child: Text(
                              server.name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                      ],
                      onChanged: (id) => notifier.setFixedServerId(id),
                    ),
                  ),
                ),
            ],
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
                ),
        ),
      ],
    );
  }
}

/// Reuses the file manager's own tab render for the sidebar, connecting the
/// host first when its transport is not up yet.
class _SidebarFileBrowser extends ConsumerStatefulWidget {
  const _SidebarFileBrowser({super.key, required this.server});

  final Server server;

  @override
  ConsumerState<_SidebarFileBrowser> createState() =>
      _SidebarFileBrowserState();
}

class _SidebarFileBrowserState extends ConsumerState<_SidebarFileBrowser> {
  var _connecting = false;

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
    );
    return ClipRect(
      child: FileManagementTabView(
        key: ValueKey('sidebar-files-view-${server.id}'),
        tab: tab,
      ),
    );
  }
}

/// Reuses the agent chat's own tab render inside the sidebar.
class _SidebarAgentSection extends StatelessWidget {
  const _SidebarAgentSection();

  @override
  Widget build(BuildContext context) => const AgentPage(
    tabId: 'workspace-sidebar-agent',
    autofocus: false,
    onTitleChanged: _noopTitle,
    onWorkingChanged: _noopWorking,
  );

  static void _noopTitle(String _) {}
  static void _noopWorking(bool _) {}
}
