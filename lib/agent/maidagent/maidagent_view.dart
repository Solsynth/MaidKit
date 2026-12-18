import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/privacy_preferences.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_session_adapter.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/shared/presentation/app_scaffold.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_agents.dart';
import 'maidagent_controller.dart';
import 'maidagent_folder_picker.dart';
import 'maidagent_models.dart';
import 'maidagent_providers.dart';
import 'maidagent_ui.dart';
import 'maidagent_workspaces.dart';

enum _ConversationFilter { all, active, attention, exited }

/// The Agents home canvas: a machine quick-start ordered by use frequency and
/// a list of recent conversations. Each conversation opens as its own
/// workspace tab instead of living inside this view, so there is no page
/// header or conversation sidebar here.
class MaidAgentView extends ConsumerStatefulWidget {
  const MaidAgentView({super.key});

  @override
  ConsumerState<MaidAgentView> createState() => _MaidAgentViewState();
}

class _MaidAgentViewState extends ConsumerState<MaidAgentView> {
  var _countedVisible = false;
  var _serverSignature = '';
  final _searchController = TextEditingController();
  var _query = '';
  var _filter = _ConversationFilter.all;
  final Set<String> _pinnedIds = {};
  final Set<String> _collapsedSections = {};

  MaidAgentWorkspaceController get _controller =>
      ref.read(maidAgentWorkspaceProvider.notifier);

  @override
  void dispose() {
    _searchController.dispose();
    if (_countedVisible) {
      _controller.viewBecameHidden();
      _countedVisible = false;
    }
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final visible = TerminalViewportVisibility.of(context);
    if (visible == _countedVisible) return;
    _countedVisible = visible;
    if (visible) {
      _controller.viewBecameVisible();
    } else {
      _controller.viewBecameHidden();
    }
  }

  void _syncSignature(List<Server> servers, List<SshSessionInfo> sessions) {
    final connected = {
      for (final session in sessions)
        if (session.status == SessionStatus.connected) session.serverId,
    };
    final signature = servers
        .map(
          (s) =>
              '${s.id}:${s.hasMaidCafeTerminalRoute}:${s.connectionType}:${connected.contains(s.id)}',
        )
        .join(',');
    if (signature == _serverSignature) return;
    _serverSignature = signature;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_controller.scan(silent: true));
    });
  }

  void _openQuickChat(String hostKey) {
    final draft = _controller.createDraft(hostKey: hostKey);
    ref
        .read(terminalTabsProvider.notifier)
        .openMaidAgentConversation(
          conversationId: draft.id,
          title: 'agentHostNewConversation'.tr(),
          isDraft: true,
        );
  }

  void _openSession(MaidAgentSession session) {
    ref
        .read(terminalTabsProvider.notifier)
        .openMaidAgentConversation(
          conversationId: session.id,
          title: session.title.isEmpty
              ? 'agentHostNewConversation'.tr()
              : session.title,
          working: session.status == MaidAgentStatus.running,
        );
  }

  void _openWorkspaceDraft(MaidAgentWorkspace workspace) {
    final draft = _controller.createDraft(
      hostKey: workspace.hostKey,
      workspace: workspace,
    );
    ref
        .read(terminalTabsProvider.notifier)
        .openMaidAgentConversation(
          conversationId: draft.id,
          title: 'agentHostNewConversation'.tr(),
          isDraft: true,
        );
  }

  Future<void> _addWorkspaceForHost(
    String hostKey,
    List<Server> servers,
  ) async {
    final server = hostKey.startsWith('server-')
        ? servers.where((s) => 'server-${s.id}' == hostKey).firstOrNull
        : null;
    final picked = await showMaidAgentFolderPickerDialog(
      context,
      server: server,
    );
    if (picked == null || picked.isEmpty || !mounted) return;
    await _controller.addWorkspace(hostKey: hostKey, path: picked);
  }

  bool _matchesFilter(MaidAgentSession session) => switch (_filter) {
    _ConversationFilter.all => true,
    _ConversationFilter.active => session.status == MaidAgentStatus.running,
    _ConversationFilter.attention =>
      session.status == MaidAgentStatus.waiting ||
          session.status == MaidAgentStatus.idle,
    _ConversationFilter.exited => session.status == MaidAgentStatus.exited,
  };

  bool _sessionBelongsToWorkspace(
    MaidAgentSession session,
    MaidAgentWorkspace workspace,
  ) {
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) return false;
    final cleanCwd = cwd.endsWith('/') && cwd.length > 1
        ? cwd.substring(0, cwd.length - 1)
        : cwd;
    return cleanCwd == workspace.path ||
        cleanCwd.startsWith('${workspace.path}/') ||
        cleanCwd.startsWith('${workspace.path}-wt-');
  }

  void _togglePin(String sessionId) {
    setState(() {
      if (!_pinnedIds.add(sessionId)) _pinnedIds.remove(sessionId);
    });
  }

  void _toggleSection(String key) {
    setState(() {
      if (!_collapsedSections.add(key)) _collapsedSections.remove(key);
    });
  }

  List<_MaidAgentMachine> _buildMachines({
    required List<Server> servers,
    required List<SshSessionInfo> sshSessions,
    required List<MaidAgentSession> sessions,
    required Map<String, int> usage,
    required Map<String, MaidAgentMachineAgents> usedAgents,
    required bool hideAddresses,
  }) {
    final connectedServerIds = {
      for (final s in sshSessions)
        if (s.status == SessionStatus.connected) s.serverId,
    };
    final sessionsByHost = <String, List<MaidAgentSession>>{};
    for (final session in sessions) {
      sessionsByHost.putIfAbsent(session.hostKey, () => []).add(session);
    }
    final catalog = [for (final def in maidAgentDefinitions) def.kind];
    List<MaidAgentKind> rememberedFor(String hostKey) {
      final remembered = usedAgents[hostKey];
      if (remembered == null) return const [];
      return remembered.usedKinds(catalog);
    }

    final machines = <_MaidAgentMachine>[
      _MaidAgentMachine(
        hostKey: 'local',
        name: 'agentHostThisDevice'.tr(),
        subtitle: 'agentHostThisDeviceHint'.tr(),
        icon: Symbols.computer,
        connected: true,
        sessions: sessionsByHost['local'] ?? const [],
        useCount: usage['local'] ?? 0,
        usedAgents: rememberedFor('local'),
      ),
      for (final server in servers)
        if (server.connectionType != ServerConnectionType.serial.name)
          _MaidAgentMachine(
            hostKey: 'server-${server.id}',
            name: server.name,
            subtitle: serverAddressLabel(server, hideAddresses: hideAddresses),
            icon: Symbols.dns,
            connected:
                connectedServerIds.contains(server.id) ||
                server.hasMaidCafeTerminalRoute,
            sessions: sessionsByHost['server-${server.id}'] ?? const [],
            useCount: usage['server-${server.id}'] ?? 0,
            usedAgents: rememberedFor('server-${server.id}'),
          ),
    ];
    machines.sort((a, b) {
      final byUse = b.useCount.compareTo(a.useCount);
      if (byUse != 0) return byUse;
      final bySessions = b.sessions.length.compareTo(a.sessions.length);
      if (bySessions != 0) return bySessions;
      if (a.hostKey == 'local' && b.hostKey != 'local') return -1;
      if (b.hostKey == 'local' && a.hostKey != 'local') return 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });
    return machines;
  }

  @override
  Widget build(BuildContext context) {
    ref.watch(maidAgentStatusWatcherProvider);
    final workspace = ref.watch(maidAgentWorkspaceProvider);
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];
    final sshSessions =
        ref.watch(sessionsProvider).asData?.value ?? const <SshSessionInfo>[];
    final hideAddresses = ref.watch(hideServerAddressesProvider);
    _syncSignature(servers, sshSessions);

    final machines = _buildMachines(
      servers: servers,
      sshSessions: sshSessions,
      sessions: workspace.sessions,
      usage: workspace.machineUsage,
      usedAgents: workspace.machineAgents,
      hideAddresses: hideAddresses,
    );
    final query = _query.trim().toLowerCase();
    final filtered =
        workspace.sessions.where((session) {
          if (!_matchesFilter(session)) return false;
          if (query.isEmpty) return true;
          return session.title.toLowerCase().contains(query) ||
              (session.cwd?.toLowerCase().contains(query) ?? false) ||
              session.hostName.toLowerCase().contains(query) ||
              maidAgentDisplayName(session.kind).toLowerCase().contains(query);
        }).toList()..sort((a, b) {
          final left = a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
          final right = b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
          return right.compareTo(left);
        });
    final pinned = [
      for (final session in filtered)
        if (_pinnedIds.contains(session.id)) session,
    ];
    final unpinned = [
      for (final session in filtered)
        if (!_pinnedIds.contains(session.id)) session,
    ];
    final activeCount = workspace.sessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;
    final attentionCount = workspace.sessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    final hostOrder = <String>{
      for (final machine in machines) machine.hostKey,
      for (final session in workspace.sessions)
        if (!machines.any((m) => m.hostKey == session.hostKey)) session.hostKey,
      for (final tracked in workspace.workspaces)
        if (!machines.any((m) => m.hostKey == tracked.hostKey)) tracked.hostKey,
    }.toList();
    final unpinnedByHost = <String, List<MaidAgentSession>>{};
    for (final session in unpinned) {
      unpinnedByHost.putIfAbsent(session.hostKey, () => []).add(session);
    }
    final workspacesByHost = <String, List<MaidAgentWorkspace>>{};
    for (final tracked in workspace.workspaces) {
      workspacesByHost.putIfAbsent(tracked.hostKey, () => []).add(tracked);
    }
    final hasSessions = workspace.sessions.isNotEmpty;
    final hasWorkspaces = workspace.workspaces.isNotEmpty;

    final theme = Theme.of(context);
    final scheme = theme.colorScheme;

    return MaidKitAppScaffold(
      body: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.page,
          MaidKitSpace.md,
          MaidKitSpace.page,
          MaidKitSpace.xxxl,
        ),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 760),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Align(
                  alignment: Alignment.centerRight,
                  child: IconButton(
                    tooltip: 'agentHostRefresh'.tr(),
                    visualDensity: VisualDensity.compact,
                    onPressed: workspace.scanning
                        ? null
                        : () => unawaited(_controller.scan()),
                    icon: workspace.scanning
                        ? const SizedBox(
                            width: 16,
                            height: 16,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Symbols.refresh, size: 20),
                  ),
                ),
                if (workspace.scanError != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
                    child: Text(
                      workspace.scanError!,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.error,
                      ),
                    ),
                  ),
                Center(
                  child: Column(
                    children: [
                      Container(
                        width: 46,
                        height: 46,
                        decoration: BoxDecoration(
                          color: scheme.surfaceContainerHigh.withValues(
                            alpha: 0.7,
                          ),
                          borderRadius: BorderRadius.circular(
                            MaidKitRadius.card,
                          ),
                        ),
                        child: Icon(
                          Symbols.hub,
                          size: 23,
                          color: scheme.primary,
                        ),
                      ),
                      const SizedBox(height: MaidKitSpace.sm),
                      Text(
                        'agentHostQuickStartTitle'.tr(),
                        textAlign: TextAlign.center,
                        style: theme.textTheme.titleLarge,
                      ),
                      const SizedBox(height: MaidKitSpace.xs),
                      ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 460),
                        child: Text(
                          'agentHostQuickStartHint'.tr(),
                          textAlign: TextAlign.center,
                          style: theme.textTheme.bodyMedium?.copyWith(
                            color: scheme.onSurfaceVariant,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: MaidKitSpace.xxl),
                Padding(
                  padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
                  child: Row(
                    children: [
                      Text(
                        'agentHostMachines'.tr(),
                        style: theme.textTheme.titleSmall,
                      ),
                      const SizedBox(width: MaidKitSpace.sm),
                      Text(
                        'agentHostMachinesHint'.tr(),
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
                LayoutBuilder(
                  builder: (context, constraints) {
                    final cards = [
                      for (final machine in machines)
                        _MachineQuickCard(
                          machine: machine,
                          onTap: () => _openQuickChat(machine.hostKey),
                        ),
                    ];
                    if (constraints.maxWidth < 560) {
                      return Column(
                        children: [
                          for (final card in cards)
                            Padding(
                              padding: const EdgeInsets.only(
                                bottom: MaidKitSpace.sm,
                              ),
                              child: card,
                            ),
                        ],
                      );
                    }
                    return Wrap(
                      spacing: MaidKitSpace.md,
                      runSpacing: MaidKitSpace.md,
                      children: [
                        for (final card in cards)
                          SizedBox(
                            width: (constraints.maxWidth - MaidKitSpace.md) / 2,
                            child: card,
                          ),
                      ],
                    );
                  },
                ),
                const SizedBox(height: MaidKitSpace.xxl),
                Row(
                  children: [
                    Text(
                      'agentHostConversations'.tr(),
                      style: theme.textTheme.titleSmall,
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                    Text(
                      '${workspace.sessions.length}',
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                        fontFamily: MaidKitFonts.mono,
                      ),
                    ),
                  ],
                ),
                if (!hasSessions && !hasWorkspaces)
                  Padding(
                    padding: const EdgeInsets.only(top: MaidKitSpace.sm),
                    child: MaidKitEmptyState(
                      compact: true,
                      icon: Symbols.hub,
                      title: 'agentHostEmpty'.tr(),
                      description: 'agentHostEmptyDetail'.tr(),
                    ),
                  )
                else ...[
                  const SizedBox(height: MaidKitSpace.sm),
                  if (hasSessions) ...[
                    TextField(
                      controller: _searchController,
                      decoration: InputDecoration(
                        isDense: true,
                        hintText: 'agentHostSearch'.tr(),
                        prefixIcon: const Icon(Symbols.search, size: 18),
                        suffixIcon: _query.isEmpty
                            ? null
                            : IconButton(
                                tooltip: 'commonClearSearch'.tr(),
                                icon: const Icon(Symbols.close, size: 18),
                                onPressed: () {
                                  _searchController.clear();
                                  setState(() => _query = '');
                                },
                              ),
                      ),
                      onChanged: (value) => setState(() => _query = value),
                    ),
                    const SizedBox(height: MaidKitSpace.sm),
                    SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: [
                          _AgentFilterChip(
                            label: 'agentHostFilterAll'.tr(),
                            count: workspace.sessions.length,
                            selected: _filter == _ConversationFilter.all,
                            onTap: () => setState(
                              () => _filter = _ConversationFilter.all,
                            ),
                          ),
                          _AgentFilterChip(
                            label: 'agentHostFilterActive'.tr(),
                            count: activeCount,
                            selected: _filter == _ConversationFilter.active,
                            onTap: () => setState(
                              () => _filter = _ConversationFilter.active,
                            ),
                          ),
                          _AgentFilterChip(
                            label: 'agentHostFilterAttention'.tr(),
                            count: attentionCount,
                            tone: attentionCount > 0 ? scheme.tertiary : null,
                            selected: _filter == _ConversationFilter.attention,
                            onTap: () => setState(
                              () => _filter = _ConversationFilter.attention,
                            ),
                          ),
                          _AgentFilterChip(
                            label: 'agentHostFilterExited'.tr(),
                            selected: _filter == _ConversationFilter.exited,
                            onTap: () => setState(
                              () => _filter = _ConversationFilter.exited,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: MaidKitSpace.sm),
                  ],
                  if (hasSessions && filtered.isEmpty && !hasWorkspaces)
                    Padding(
                      padding: const EdgeInsets.symmetric(
                        vertical: MaidKitSpace.xl,
                      ),
                      child: Text(
                        'agentHostFilterEmpty'.tr(),
                        textAlign: TextAlign.center,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    )
                  else ...[
                    if (pinned.isNotEmpty) ...[
                      _ConversationSectionHeader(
                        icon: Symbols.keep,
                        label: 'agentHostPinned'.tr(),
                        count: pinned.length,
                        collapsed: _collapsedSections.contains('pinned'),
                        onToggleCollapse: () => _toggleSection('pinned'),
                      ),
                      if (!_collapsedSections.contains('pinned'))
                        for (final session in pinned)
                          _ConversationRow(
                            session: session,
                            pinned: true,
                            onTap: () => _openSession(session),
                            onTogglePin: () => _togglePin(session.id),
                          ),
                    ],
                    for (final hostKey in hostOrder)
                      if (unpinnedByHost[hostKey]?.isNotEmpty == true ||
                          workspacesByHost[hostKey]?.isNotEmpty == true)
                        _buildHostSection(
                          context,
                          hostKey: hostKey,
                          hostName:
                              machines
                                  .where((m) => m.hostKey == hostKey)
                                  .firstOrNull
                                  ?.name ??
                              unpinnedByHost[hostKey]?.firstOrNull?.hostName ??
                              hostKey,
                          hostIcon: hostKey == 'local'
                              ? Symbols.computer
                              : Symbols.dns,
                          sessions: unpinnedByHost[hostKey] ?? const [],
                          workspaces: workspacesByHost[hostKey] ?? const [],
                          servers: servers,
                        ),
                  ],
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildHostSection(
    BuildContext context, {
    required String hostKey,
    required String hostName,
    required IconData hostIcon,
    required List<MaidAgentSession> sessions,
    required List<MaidAgentWorkspace> workspaces,
    required List<Server> servers,
  }) {
    final hostCollapsed = _collapsedSections.contains('host:$hostKey');
    final sessionsByWorkspace = <String, List<MaidAgentSession>>{
      for (final ws in workspaces) ws.id: [],
    };
    final otherSessions = <MaidAgentSession>[];
    for (final session in sessions) {
      MaidAgentWorkspace? matched;
      for (final ws in workspaces) {
        if (_sessionBelongsToWorkspace(session, ws)) {
          matched = ws;
          break;
        }
      }
      if (matched != null) {
        sessionsByWorkspace[matched.id]!.add(session);
      } else {
        otherSessions.add(session);
      }
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SizedBox(height: MaidKitSpace.xs),
        _ConversationSectionHeader(
          icon: hostIcon,
          label: hostName,
          count: sessions.length,
          collapsed: hostCollapsed,
          onToggleCollapse: () => _toggleSection('host:$hostKey'),
          onAdd: () => unawaited(_addWorkspaceForHost(hostKey, servers)),
          addTooltip: 'agentHostAddFolder',
        ),
        if (!hostCollapsed) ...[
          if (workspaces.isEmpty)
            for (final session in sessions)
              _ConversationRow(
                session: session,
                pinned: _pinnedIds.contains(session.id),
                onTap: () => _openSession(session),
                onTogglePin: () => _togglePin(session.id),
              )
          else ...[
            for (final ws in workspaces) ...[
              _ConversationSectionHeader(
                icon: Symbols.folder,
                label: ws.name,
                tooltip: ws.path,
                count: sessionsByWorkspace[ws.id]!.length,
                level: 1,
                collapsed: _collapsedSections.contains('ws:${ws.id}'),
                onToggleCollapse: () => _toggleSection('ws:${ws.id}'),
                onAdd: () => _openWorkspaceDraft(ws),
                onRemove: () => unawaited(_controller.removeWorkspace(ws.id)),
              ),
              if (!_collapsedSections.contains('ws:${ws.id}'))
                for (final session in sessionsByWorkspace[ws.id]!)
                  _ConversationRow(
                    session: session,
                    pinned: _pinnedIds.contains(session.id),
                    onTap: () => _openSession(session),
                    onTogglePin: () => _togglePin(session.id),
                  ),
            ],
            if (otherSessions.isNotEmpty) ...[
              _ConversationSectionHeader(
                icon: Symbols.bolt,
                label: 'agentHostScratchpadSection'.tr(),
                count: otherSessions.length,
                level: 1,
                collapsed: _collapsedSections.contains('other:$hostKey'),
                onToggleCollapse: () => _toggleSection('other:$hostKey'),
              ),
              if (!_collapsedSections.contains('other:$hostKey'))
                for (final session in otherSessions)
                  _ConversationRow(
                    session: session,
                    pinned: _pinnedIds.contains(session.id),
                    onTap: () => _openSession(session),
                    onTogglePin: () => _togglePin(session.id),
                  ),
            ],
          ],
        ],
      ],
    );
  }
}

class _MaidAgentMachine {
  const _MaidAgentMachine({
    required this.hostKey,
    required this.name,
    required this.subtitle,
    required this.icon,
    required this.connected,
    required this.sessions,
    required this.useCount,
    required this.usedAgents,
  });

  final String hostKey;
  final String name;
  final String subtitle;
  final IconData icon;
  final bool connected;
  final List<MaidAgentSession> sessions;
  final int useCount;
  final List<MaidAgentKind> usedAgents;
}

class _MachineQuickCard extends StatelessWidget {
  const _MachineQuickCard({required this.machine, required this.onTap});

  final _MaidAgentMachine machine;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final sessions = machine.sessions;
    final running = sessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;
    final attention = sessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    final activity = sessions.isEmpty
        ? 'agentHostMachineTapHint'.tr()
        : [
            'agentHostMachineConversations'.tr(args: ['${sessions.length}']),
            if (running > 0) '${'agentHostStatusRunning'.tr()} $running',
            if (attention > 0) '${'agentHostFilterAttention'.tr()} $attention',
          ].join(' · ');
    return Card(
      margin: EdgeInsets.zero,
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.all(MaidKitSpace.md),
          child: Row(
            children: [
              Container(
                width: 38,
                height: 38,
                decoration: BoxDecoration(
                  color: scheme.surfaceContainerHigh,
                  borderRadius: BorderRadius.circular(MaidKitRadius.md),
                ),
                child: Icon(machine.icon, size: 19, color: scheme.primary),
              ),
              const SizedBox(width: MaidKitSpace.md),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            machine.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.titleSmall,
                          ),
                        ),
                        const SizedBox(width: MaidKitSpace.sm),
                        Container(
                          width: 7,
                          height: 7,
                          decoration: BoxDecoration(
                            color: machine.connected
                                ? scheme.primary
                                : scheme.outlineVariant,
                            shape: BoxShape.circle,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 2),
                    Text(
                      machine.subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                        fontFamily: MaidKitFonts.mono,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      activity,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: sessions.isEmpty
                            ? scheme.onSurfaceVariant
                            : scheme.primary,
                        fontWeight: sessions.isEmpty
                            ? FontWeight.w400
                            : FontWeight.w600,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: MaidKitSpace.sm),
              if (machine.usedAgents.isNotEmpty) ...[
                for (final kind in machine.usedAgents.take(3))
                  Padding(
                    padding: const EdgeInsets.only(left: MaidKitSpace.xs),
                    child: Tooltip(
                      message: maidAgentDisplayName(kind),
                      child: Icon(
                        maidAgentIcon(kind),
                        size: 15,
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                const SizedBox(width: MaidKitSpace.xs),
              ],
              Icon(Symbols.add, size: 18, color: scheme.primary),
            ],
          ),
        ),
      ),
    );
  }
}

class _AgentFilterChip extends StatelessWidget {
  const _AgentFilterChip({
    required this.label,
    required this.selected,
    required this.onTap,
    this.count,
    this.tone,
  });

  final String label;
  final int? count;
  final bool selected;
  final Color? tone;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.sm),
      child: FilterChip(
        visualDensity: VisualDensity.compact,
        materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
        showCheckmark: false,
        avatar: tone == null
            ? null
            : Icon(Symbols.circle, size: 8, color: tone),
        label: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(label),
            if (count != null && count! > 0) ...[
              const SizedBox(width: 6),
              Text(
                '$count',
                style: theme.textTheme.labelSmall?.copyWith(
                  color: selected
                      ? scheme.onSecondaryContainer
                      : scheme.onSurfaceVariant,
                  fontFamily: MaidKitFonts.mono,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ],
          ],
        ),
        selected: selected,
        onSelected: (_) => onTap(),
      ),
    );
  }
}

class _ConversationSectionHeader extends StatelessWidget {
  const _ConversationSectionHeader({
    required this.label,
    required this.count,
    required this.collapsed,
    required this.onToggleCollapse,
    this.icon,
    this.tooltip,
    this.level = 0,
    this.onAdd,
    this.addTooltip,
    this.onRemove,
  });

  final IconData? icon;
  final String label;
  final String? tooltip;
  final int count;
  final int level;
  final bool collapsed;
  final VoidCallback onToggleCollapse;
  final VoidCallback? onAdd;
  final String? addTooltip;
  final VoidCallback? onRemove;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final titleRow = Row(
      children: [
        Icon(
          collapsed ? Symbols.chevron_right : Symbols.expand_more,
          size: 15,
          color: scheme.onSurfaceVariant,
        ),
        if (icon != null) ...[
          Icon(icon, size: 14, color: scheme.onSurfaceVariant),
          const SizedBox(width: 4),
        ],
        Flexible(
          child: Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style:
                (level == 0
                        ? theme.textTheme.labelLarge
                        : theme.textTheme.labelMedium)
                    ?.copyWith(
                      fontWeight: FontWeight.w600,
                      color: level == 0
                          ? scheme.onSurface
                          : scheme.onSurfaceVariant,
                    ),
          ),
        ),
        if (count > 0) ...[
          const SizedBox(width: 6),
          Text(
            '$count',
            style: theme.textTheme.labelSmall?.copyWith(
              fontFamily: MaidKitFonts.mono,
              color: scheme.onSurfaceVariant.withValues(alpha: 0.75),
            ),
          ),
        ],
      ],
    );
    return Padding(
      padding: EdgeInsets.fromLTRB(
        level == 0 ? 0 : MaidKitSpace.md,
        MaidKitSpace.sm,
        0,
        2,
      ),
      child: Row(
        children: [
          Expanded(
            child: InkWell(
              borderRadius: BorderRadius.circular(MaidKitRadius.xs),
              onTap: onToggleCollapse,
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 3),
                child: tooltip != null
                    ? Tooltip(message: tooltip!, child: titleRow)
                    : titleRow,
              ),
            ),
          ),
          if (onAdd != null)
            IconButton(
              tooltip: (addTooltip != null
                  ? addTooltip!.tr()
                  : 'agentHostNew'.tr()),
              visualDensity: VisualDensity.compact,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints.tightFor(width: 28, height: 28),
              onPressed: onAdd,
              icon: Icon(Symbols.add, size: 16, color: scheme.onSurfaceVariant),
            ),
          if (onRemove != null)
            IconButton(
              tooltip: 'agentHostRemoveFolder'.tr(),
              visualDensity: VisualDensity.compact,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints.tightFor(width: 28, height: 28),
              onPressed: onRemove,
              icon: Icon(
                Symbols.close,
                size: 15,
                color: scheme.onSurfaceVariant.withValues(alpha: 0.75),
              ),
            ),
        ],
      ),
    );
  }
}

class _ConversationRow extends StatelessWidget {
  const _ConversationRow({
    required this.session,
    required this.pinned,
    required this.onTap,
    required this.onTogglePin,
  });

  final MaidAgentSession session;
  final bool pinned;
  final VoidCallback onTap;
  final VoidCallback onTogglePin;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final statusColor = maidAgentStatusColor(session.status, scheme);
    final subtitle = [
      session.hostName,
      if (session.cwd?.isNotEmpty == true)
        maidAgentShortPath(session.cwd!)
      else if (session.command?.isNotEmpty == true)
        session.command!,
    ].join(' · ');
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: Material(
        color: Colors.transparent,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        child: InkWell(
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.sm,
              MaidKitSpace.sm,
              MaidKitSpace.xs,
              MaidKitSpace.sm,
            ),
            child: Row(
              children: [
                Stack(
                  clipBehavior: Clip.none,
                  children: [
                    Icon(
                      maidAgentIcon(session.kind),
                      size: 18,
                      color: scheme.onSurfaceVariant,
                    ),
                    Positioned(
                      right: -2,
                      bottom: -2,
                      child: Container(
                        width: 7,
                        height: 7,
                        decoration: BoxDecoration(
                          color: statusColor,
                          shape: BoxShape.circle,
                          border: Border.all(
                            color: scheme.surfaceContainerLowest,
                            width: 1.5,
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(width: MaidKitSpace.md),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        session.title.isEmpty
                            ? 'agentHostNewConversation'.tr()
                            : session.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          fontWeight: pinned
                              ? FontWeight.w600
                              : FontWeight.w500,
                        ),
                      ),
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                          fontFamily: MaidKitFonts.mono,
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Text(
                  maidAgentStatusLabel(session.status),
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: statusColor,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                IconButton(
                  tooltip: (pinned ? 'agentHostUnpin' : 'agentHostPin').tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 28,
                    height: 28,
                  ),
                  onPressed: onTogglePin,
                  icon: Icon(
                    pinned ? Symbols.keep_off : Symbols.keep,
                    size: 15,
                    color: pinned
                        ? scheme.primary
                        : scheme.onSurfaceVariant.withValues(alpha: 0.6),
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
