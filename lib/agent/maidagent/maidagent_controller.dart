import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_providers.dart';

import 'maidagent_agents.dart';
import 'maidagent_models.dart';
import 'maidagent_providers.dart';
import 'maidagent_service.dart';
import 'maidagent_workspaces.dart';

@immutable
class MaidAgentWorkspaceState {
  const MaidAgentWorkspaceState({
    this.workspaces = const [],
    this.drafts = const [],
    this.sessions = const [],
    this.hostErrors = const {},
    this.enabledServerIds = const {},
    this.scanning = false,
    this.scanError,
    this.machineUsage = const {},
    this.machineAgents = const {},
    this.capabilities = const {},
    this.probing = const {},
    this.sessionCommands = const {},
  });

  final List<MaidAgentWorkspace> workspaces;
  final List<MaidAgentDraft> drafts;
  final List<MaidAgentSession> sessions;
  final Map<String, String> hostErrors;
  final Set<int> enabledServerIds;
  final bool scanning;
  final String? scanError;
  final Map<String, int> machineUsage;
  final Map<String, MaidAgentMachineAgents> machineAgents;
  final Map<String, MaidAgentCapabilities> capabilities;
  final Set<String> probing;

  /// Live slash-command catalogs published by omp/pi RPC sessions.
  final Map<String, List<MaidAgentSlashCommand>> sessionCommands;

  List<MaidAgentSlashCommand> commandsFor(String sessionId) =>
      sessionCommands[sessionId] ?? const [];

  List<MaidAgentKind> orderedAgentKindsForHost(String hostKey) {
    final catalog = [for (final def in maidAgentDefinitions) def.kind];
    final remembered = machineAgents[hostKey];
    if (remembered == null) {
      return [
        for (final kind in catalog)
          if (kind != MaidAgentKind.unknown) kind,
      ];
    }
    return remembered.ordered(catalog);
  }

  List<MaidAgentKind> usedAgentKindsForHost(String hostKey) {
    final catalog = [for (final def in maidAgentDefinitions) def.kind];
    final remembered = machineAgents[hostKey];
    if (remembered == null) return const [];
    return remembered.usedKinds(catalog);
  }

  MaidAgentDraft? draftById(String id) {
    for (final draft in drafts) {
      if (draft.id == id) return draft;
    }
    return null;
  }

  MaidAgentSession? sessionById(String id) {
    for (final session in sessions) {
      if (session.id == id) return session;
    }
    return null;
  }

  MaidAgentCapabilities? capabilitiesFor(String hostKey, MaidAgentKind kind) =>
      capabilities['$hostKey:${kind.name}'];

  bool probingCapabilities(String hostKey, MaidAgentKind kind) =>
      probing.contains('$hostKey:${kind.name}');

  MaidAgentWorkspaceState copyWith({
    List<MaidAgentWorkspace>? workspaces,
    List<MaidAgentDraft>? drafts,
    List<MaidAgentSession>? sessions,
    Map<String, String>? hostErrors,
    Set<int>? enabledServerIds,
    bool? scanning,
    String? scanError,
    bool clearScanError = false,
    Map<String, int>? machineUsage,
    Map<String, MaidAgentMachineAgents>? machineAgents,
    Map<String, MaidAgentCapabilities>? capabilities,
    Set<String>? probing,
    Map<String, List<MaidAgentSlashCommand>>? sessionCommands,
  }) => MaidAgentWorkspaceState(
    workspaces: workspaces ?? this.workspaces,
    drafts: drafts ?? this.drafts,
    sessions: sessions ?? this.sessions,
    hostErrors: hostErrors ?? this.hostErrors,
    enabledServerIds: enabledServerIds ?? this.enabledServerIds,
    scanning: scanning ?? this.scanning,
    scanError: clearScanError ? null : (scanError ?? this.scanError),
    machineUsage: machineUsage ?? this.machineUsage,
    machineAgents: machineAgents ?? this.machineAgents,
    capabilities: capabilities ?? this.capabilities,
    probing: probing ?? this.probing,
    sessionCommands: sessionCommands ?? this.sessionCommands,
  );
}

/// App-wide state for MaidAgent: scanned sessions, tracked workspaces, open
/// drafts, machine usage and probed capabilities. One provider serves both the
/// Agents home canvas and every open conversation tab, so a turn keeps
/// streaming and updating its tab even when the user switches tabs.
class MaidAgentWorkspaceController extends Notifier<MaidAgentWorkspaceState> {
  final _workspaceStore = MaidAgentWorkspaceStore();
  final _machineUsageStore = MaidAgentMachineUsageStore();
  final _machineAgentsStore = MaidAgentMachineAgentsStore();

  Timer? _scanTimer;
  var _scanning = false;
  var _pendingForceScan = false;
  var _draftSeq = 0;
  var _visibleViews = 0;
  var _started = false;

  MaidAgentService get service => ref.read(maidAgentServiceProvider);

  @override
  MaidAgentWorkspaceState build() {
    ref.onDispose(() {
      _scanTimer?.cancel();
    });
    _start();
    return const MaidAgentWorkspaceState();
  }

  void _start() {
    if (_started) return;
    _started = true;
    unawaited(_loadWorkspaces());
    unawaited(_loadMachineUsage());
    unawaited(_loadMachineAgents());
    _scanTimer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (_visibleViews > 0 && !_scanning) unawaited(scan(silent: true));
    });
    Future<void>.microtask(() {
      if (!_scanning) unawaited(scan());
    });
  }

  void viewBecameVisible() {
    _visibleViews++;
    if (_visibleViews == 1 && !_scanning) unawaited(scan(silent: true));
  }

  void viewBecameHidden() {
    if (_visibleViews > 0) _visibleViews--;
  }

  Future<void> _loadWorkspaces() async {
    final loaded = await _workspaceStore.load();
    state = state.copyWith(workspaces: loaded);
  }

  Future<void> _loadMachineUsage() async {
    final usage = await _machineUsageStore.load();
    state = state.copyWith(machineUsage: usage);
  }

  Future<void> _loadMachineAgents() async {
    final agents = await _machineAgentsStore.load();
    state = state.copyWith(machineAgents: agents);
  }

  Future<void> recordMachineAgentUse(String hostKey, MaidAgentKind kind) async {
    final agents = await _machineAgentsStore.record(hostKey, kind);
    state = state.copyWith(machineAgents: agents);
  }

  Future<void> addWorkspace({
    required String hostKey,
    required String path,
  }) async {
    final next = await _workspaceStore.add(hostKey: hostKey, path: path);
    state = state.copyWith(workspaces: next);
  }

  Future<void> removeWorkspace(String id) async {
    final next = await _workspaceStore.remove(id);
    state = state.copyWith(workspaces: next);
  }

  Future<void> recordMachineUse(String hostKey) async {
    final usage = await _machineUsageStore.record(hostKey);
    state = state.copyWith(machineUsage: usage);
  }

  /// Publishes the live slash-command catalog an event page carried.
  void setSessionCommands(
    String sessionId,
    List<MaidAgentSlashCommand> commands,
  ) {
    final current =
        state.sessionCommands[sessionId] ?? const <MaidAgentSlashCommand>[];
    if (_sameCommands(current, commands)) return;
    final next = {...state.sessionCommands};
    if (commands.isEmpty) {
      next.remove(sessionId);
    } else {
      next[sessionId] = List.unmodifiable(commands);
    }
    state = state.copyWith(sessionCommands: next);
  }

  bool _sameCommands(
    List<MaidAgentSlashCommand> left,
    List<MaidAgentSlashCommand> right,
  ) {
    if (left.length != right.length) return false;
    for (var i = 0; i < left.length; i++) {
      final a = left[i];
      final b = right[i];
      if (a.name != b.name ||
          a.description != b.description ||
          a.source != b.source ||
          a.aliases.length != b.aliases.length) {
        return false;
      }
      for (var j = 0; j < a.aliases.length; j++) {
        if (a.aliases[j] != b.aliases[j]) return false;
      }
    }
    return true;
  }

  Future<void> scan({bool silent = false, bool force = false}) async {
    if (_scanning) {
      if (force) _pendingForceScan = true;
      return;
    }
    _scanning = true;
    if (!silent) {
      state = state.copyWith(scanning: true, clearScanError: true);
    }
    try {
      final servers =
          ref.read(serversProvider).asData?.value ?? const <Server>[];
      final result = await service.scan(servers, force: force);
      final liveIds = {for (final session in result.sessions) session.id};
      final commands = {...state.sessionCommands}
        ..removeWhere((id, _) => !liveIds.contains(id));
      state = state.copyWith(
        sessions: result.sessions,
        hostErrors: result.hostErrors,
        enabledServerIds: result.enabledServerIds,
        scanning: false,
        clearScanError: true,
        sessionCommands: commands,
      );
    } catch (error) {
      state = state.copyWith(scanning: false, scanError: '$error');
    } finally {
      _scanning = false;
      if (_pendingForceScan) {
        _pendingForceScan = false;
        unawaited(scan(silent: true, force: true));
      }
    }
  }

  Server? _serverForHostKey(String hostKey, List<Server> servers) {
    if (!hostKey.startsWith('server-')) return null;
    final id = int.tryParse(hostKey.substring('server-'.length));
    if (id == null) return null;
    return servers.where((s) => s.id == id).firstOrNull;
  }

  String hostDisplayName(String hostKey) {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    return _serverForHostKey(hostKey, servers)?.name ?? hostKey;
  }

  /// Creates an unrecorded draft conversation on [hostKey] (or in [workspace]).
  /// Returns null when the host is no longer a saved server. The caller opens
  /// it as a conversation tab.
  MaidAgentDraft? createDraft({
    required String hostKey,
    MaidAgentWorkspace? workspace,
  }) {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final server = _serverForHostKey(hostKey, servers);
    if (server == null) return null;
    final key = 'server-${server.id}';
    final targetWorkspace = workspace != null && workspace.hostKey == key
        ? workspace
        : null;
    final rememberedKind = state.machineAgents[key]?.lastUsed;
    final draft = MaidAgentDraft(
      id: 'draft-${++_draftSeq}-${DateTime.now().microsecondsSinceEpoch}',
      hostKey: key,
      hostName: server.name,
      serverId: server.id,
      workspaceId: targetWorkspace?.id,
      cwd: targetWorkspace?.path ?? generateScratchpadPath(),
      isScratchpad: targetWorkspace == null,
      kind: rememberedKind,
      createdAt: DateTime.now(),
    );
    state = state.copyWith(drafts: [draft, ...state.drafts]);
    unawaited(recordMachineUse(key));
    if (rememberedKind != null) {
      unawaited(
        wakeCapabilities(
          hostKey: key,
          serverId: server.id,
          kind: rememberedKind,
          cwd: draft.cwd,
        ),
      );
    }
    return draft;
  }

  void discardDraft(String draftId) {
    if (!state.drafts.any((d) => d.id == draftId)) return;
    state = state.copyWith(
      drafts: state.drafts.where((d) => d.id != draftId).toList(),
    );
  }

  void updateDraft(MaidAgentDraft updated) {
    final index = state.drafts.indexWhere((d) => d.id == updated.id);
    if (index < 0) return;
    final previousKind = state.drafts[index].kind;
    state = state.copyWith(
      drafts: [
        for (final draft in state.drafts)
          if (draft.id == updated.id) updated else draft,
      ],
    );
    if (updated.kind != null && updated.kind != previousKind) {
      unawaited(
        wakeCapabilities(
          hostKey: updated.hostKey,
          serverId: updated.serverId,
          kind: updated.kind!,
          cwd: updated.cwd,
        ),
      );
    }
  }

  MaidAgentCapabilities? capabilitiesFor(String hostKey, MaidAgentKind kind) =>
      state.capabilitiesFor(hostKey, kind) ??
      service.cachedCapabilities(hostKey, kind);

  bool probingCapabilities(String hostKey, MaidAgentKind kind) =>
      state.probing.contains('$hostKey:${kind.name}');

  Future<void> wakeCapabilities({
    required String hostKey,
    required int serverId,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    if (kind == MaidAgentKind.unknown) return;
    final key = '$hostKey:${kind.name}';
    if (!forceRefresh && state.probing.contains(key)) return;
    final cached = service.cachedCapabilities(hostKey, kind);
    if (!forceRefresh &&
        cached != null &&
        DateTime.now().difference(cached.loadedAt) <
            const Duration(minutes: 5)) {
      if (state.capabilities[key] != cached) {
        state = state.copyWith(
          capabilities: {...state.capabilities, key: cached},
        );
      }
      _applyDefaultCapabilitiesToDrafts(hostKey, kind, cached);
      return;
    }
    state = state.copyWith(probing: {...state.probing, key});
    try {
      final caps = await service.wakeAndProbeCapabilities(
        serverId: serverId,
        kind: kind,
        cwd: cwd,
        forceRefresh: forceRefresh,
      );
      state = state.copyWith(
        capabilities: {...state.capabilities, key: caps},
        probing: {...state.probing}..remove(key),
      );
      _applyDefaultCapabilitiesToDrafts(hostKey, kind, caps);
    } catch (_) {
      state = state.copyWith(probing: {...state.probing}..remove(key));
    }
  }

  void _applyDefaultCapabilitiesToDrafts(
    String hostKey,
    MaidAgentKind kind,
    MaidAgentCapabilities caps,
  ) {
    var changed = false;
    final next = [
      for (final draft in state.drafts)
        if (draft.hostKey == hostKey &&
            draft.kind == kind &&
            (draft.model == null || draft.model!.trim().isEmpty))
          () {
            final defaultModel =
                caps.defaultModel ??
                (caps.models.isNotEmpty
                    ? caps.models.first.id
                    : (caps.available ? 'default' : null));
            if (defaultModel == null) return draft;
            changed = true;
            return draft.copyWith(
              model: defaultModel,
              reasoningEffort:
                  draft.reasoningEffort ??
                  caps.defaultEffortForModel(defaultModel),
            );
          }()
        else
          draft,
    ];
    if (changed) state = state.copyWith(drafts: next);
  }

  /// Starts a draft through the daemon and returns the resulting session,
  /// removing the draft from state.
  Future<MaidAgentSession> launchDraft(
    MaidAgentDraft draft, {
    required String title,
  }) async {
    final kind = draft.kind;
    if (kind == null) throw StateError('Select an agent first.');
    final created = await service.start(
      serverId: draft.serverId,
      kind: kind,
      cwd: draft.cwd,
      title: title,
      worktreeBranch: draft.worktreeBranch,
      useTmux: draft.useTmux,
      permissionMode: draft.permissionMode,
      model: draft.model,
      reasoningEffort: draft.reasoningEffort,
      createDirectoryIfMissing: draft.isScratchpad,
    );
    _removeDraft(draft.id);
    _mergeSession(created);
    unawaited(recordMachineAgentUse(draft.hostKey, kind));
    return created;
  }

  void _removeDraft(String draftId) {
    state = state.copyWith(
      drafts: state.drafts.where((d) => d.id != draftId).toList(),
    );
  }

  void _mergeSession(MaidAgentSession session) {
    if (state.sessions.any((s) => s.id == session.id)) return;
    state = state.copyWith(sessions: [session, ...state.sessions]);
  }

  Future<void> updateSessionConfig(
    MaidAgentSession session, {
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
    String? title,
  }) async {
    final updated = await service.updateSessionConfig(
      session,
      model: model,
      clearModel: clearModel,
      reasoningEffort: reasoningEffort,
      clearReasoningEffort: clearReasoningEffort,
      permissionMode: permissionMode,
      title: title,
    );
    if (updated != null) refreshSession(updated);
  }

  Future<void> sendInput(MaidAgentSession session, String text) =>
      service.sendInput(session, text);

  Future<void> steer(MaidAgentSession session, String text) =>
      service.steer(session, text);

  Future<void> sendKeys(MaidAgentSession session, List<String> keys) =>
      service.sendKeys(session, keys);

  Future<void> abortSession(MaidAgentSession session) => service.abort(session);

  Future<void> archiveSession(MaidAgentSession session) async {
    await service.archive(session);
    state = state.copyWith(
      sessions: state.sessions.where((s) => s.id != session.id).toList(),
    );
  }

  Future<void> ackAttention(MaidAgentSession session) async {
    final updated = await service.ackAttention(session);
    if (updated != null) refreshSession(updated);
  }

  Future<void> respondPermission(
    MaidAgentSession session,
    String requestId, {
    required String behavior,
    String? optionId,
    String? message,
  }) async {
    final updated = await service.respondPermission(
      session,
      requestId,
      behavior: behavior,
      optionId: optionId,
      message: message,
    );
    if (updated != null) refreshSession(updated);
  }

  Future<void> deleteSession(MaidAgentSession session) async {
    await service.delete(session);
    state = state.copyWith(
      sessions: state.sessions.where((s) => s.id != session.id).toList(),
    );
  }

  void refreshSession(MaidAgentSession session) {
    // Merge a fresh session copy (e.g. after a config change) into state.
    state = state.copyWith(
      sessions: [
        for (final existing in state.sessions)
          if (existing.id == session.id) session else existing,
      ],
    );
  }

  /// Merges one live snapshot from a daemon event page or a direct session
  /// fetch, so restored conversations pick up their agent, model and working
  /// directory from MaidCafe without waiting for the next scan.
  void upsertSession(MaidAgentSession session) {
    final index = state.sessions.indexWhere((s) => s.id == session.id);
    if (index < 0) {
      state = state.copyWith(sessions: [session, ...state.sessions]);
      return;
    }
    if (_sameSession(state.sessions[index], session)) return;
    state = state.copyWith(
      sessions: [
        for (final existing in state.sessions)
          if (existing.id == session.id) session else existing,
      ],
    );
  }

  bool _sameSession(MaidAgentSession left, MaidAgentSession right) =>
      left.title == right.title &&
      left.kind == right.kind &&
      left.cwd == right.cwd &&
      left.status == right.status &&
      left.backend == right.backend &&
      left.model == right.model &&
      left.reasoningEffort == right.reasoningEffort &&
      left.permissionMode == right.permissionMode &&
      left.providerSessionId == right.providerSessionId &&
      left.tmuxSession == right.tmuxSession &&
      left.tmuxPane == right.tmuxPane &&
      left.command == right.command &&
      left.updatedAt == right.updatedAt &&
      left.managed == right.managed &&
      left.hud?.cacheHitRate == right.hud?.cacheHitRate &&
      left.hud?.contextUsed == right.hud?.contextUsed &&
      left.hud?.contextWindow == right.hud?.contextWindow &&
      left.hud?.queuedMessages == right.hud?.queuedMessages &&
      left.hud?.tokensPerSecond == right.hud?.tokensPerSecond &&
      left.hud?.todos.length == right.hud?.todos.length;

  /// Fetches one session snapshot directly from MaidCafe when a restored
  /// conversation tab is not present in the scanned session list.
  Future<MaidAgentSession?> loadSession(String sessionId) async {
    final existing = state.sessionById(sessionId);
    if (existing != null) return existing;
    if (!sessionId.startsWith('server-')) return null;
    final colon = sessionId.indexOf(':', 'server-'.length);
    if (colon <= 0) return null;
    final serverId = int.tryParse(sessionId.substring('server-'.length, colon));
    if (serverId == null) return null;
    final remoteId = sessionId.substring(colon + 1);
    if (remoteId.isEmpty) return null;
    try {
      final servers = await ref.read(serversProvider.future);
      final server = _serverForHostKey('server-$serverId', servers);
      if (server == null) return null;
      final fetched = await service.fetchSession(
        serverId: server.id,
        hostName: server.name,
        remoteId: remoteId,
      );
      upsertSession(fetched);
      return fetched;
    } catch (_) {
      return null;
    }
  }
}

final maidAgentWorkspaceProvider =
    NotifierProvider<MaidAgentWorkspaceController, MaidAgentWorkspaceState>(
      MaidAgentWorkspaceController.new,
    );
