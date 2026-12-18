import 'dart:async';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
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

  StreamSubscription<String>? _structuredSub;
  Timer? _scanTimer;
  var _scanning = false;
  var _draftSeq = 0;
  var _visibleViews = 0;
  var _started = false;

  MaidAgentService get service => ref.read(maidAgentServiceProvider);

  @override
  MaidAgentWorkspaceState build() {
    ref.onDispose(() {
      _structuredSub?.cancel();
      _scanTimer?.cancel();
    });
    _start();
    return const MaidAgentWorkspaceState();
  }

  void _start() {
    if (_started) return;
    _started = true;
    _structuredSub = service.structuredChanges.listen(_onStructuredChange);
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

  void _onStructuredChange(String sessionId) {
    final updated = service.structuredRuntime.sessionById(sessionId);
    final sessions = [...state.sessions];
    final index = sessions.indexWhere((s) => s.id == sessionId);
    if (updated == null) {
      sessions.removeWhere((s) => s.id == sessionId);
    } else if (index >= 0) {
      sessions[index] = updated;
    } else {
      sessions.insert(0, updated);
    }
    final commands = service.structuredRuntime.commandsFor(sessionId);
    final nextCommands = {...state.sessionCommands};
    if (commands.isEmpty) {
      nextCommands.remove(sessionId);
    } else {
      nextCommands[sessionId] = commands;
    }
    state = state.copyWith(sessions: sessions, sessionCommands: nextCommands);
  }

  Future<void> scan({bool silent = false}) async {
    if (_scanning) return;
    _scanning = true;
    if (!silent) {
      state = state.copyWith(scanning: true, clearScanError: true);
    }
    try {
      final servers =
          ref.read(serversProvider).asData?.value ?? const <Server>[];
      final result = await service.scan(servers);
      final runtime = service.structuredRuntime;
      final commands = <String, List<MaidAgentSlashCommand>>{
        for (final session in result.sessions)
          if (runtime.commandsFor(session.id).isNotEmpty)
            session.id: runtime.commandsFor(session.id),
      };
      state = state.copyWith(
        sessions: result.sessions,
        hostErrors: result.hostErrors,
        scanning: false,
        clearScanError: true,
        sessionCommands: commands,
      );
    } catch (error) {
      state = state.copyWith(scanning: false, scanError: '$error');
    } finally {
      _scanning = false;
    }
  }

  Server? _serverForHostKey(String hostKey, List<Server> servers) {
    if (!hostKey.startsWith('server-')) return null;
    final id = int.tryParse(hostKey.substring('server-'.length));
    if (id == null) return null;
    return servers.where((s) => s.id == id).firstOrNull;
  }

  String hostDisplayName(String hostKey) {
    if (hostKey == 'local') return 'agentHostThisDevice'.tr();
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    return _serverForHostKey(hostKey, servers)?.name ?? hostKey;
  }

  /// Creates an unrecorded draft conversation on [hostKey] (or in [workspace]).
  /// The caller opens it as a conversation tab.
  MaidAgentDraft createDraft({String? hostKey, MaidAgentWorkspace? workspace}) {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final key = hostKey ?? workspace?.hostKey ?? 'local';
    final server = _serverForHostKey(key, servers);
    final hostName = key == 'local'
        ? 'agentHostThisDevice'.tr()
        : (server?.name ?? key);
    final targetWorkspace = workspace != null && workspace.hostKey == key
        ? workspace
        : null;
    final rememberedKind = state.machineAgents[key]?.lastUsed;
    final draft = MaidAgentDraft(
      id: 'draft-${++_draftSeq}-${DateTime.now().microsecondsSinceEpoch}',
      hostKey: key,
      hostName: hostName,
      serverId: server?.id,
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
          serverId: server?.id,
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
    required int? serverId,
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

  /// Starts a draft and returns the resulting session, removing the draft from
  /// state. Handles both structured sessions and the tmux start fallback.
  Future<MaidAgentSession?> launchDraft(
    MaidAgentDraft draft, {
    required String title,
  }) async {
    final kind = draft.kind;
    if (kind == null) return null;
    final created = await service.start(
      serverId: draft.serverId,
      kind: kind,
      cwd: draft.cwd,
      title: title,
      worktreeBranch: draft.worktreeBranch,
      backend: draft.backend,
      permissionMode: draft.permissionMode,
      model: draft.model,
      reasoningEffort: draft.reasoningEffort,
      createDirectoryIfMissing: draft.isScratchpad,
    );
    if (created != null) {
      _removeDraft(draft.id);
      _mergeSession(created);
      unawaited(recordMachineAgentUse(draft.hostKey, kind));
      return created;
    }
    // A tmux session starts detached, so the fresh pane only appears in the
    // next scan. Scan a few times so a slow CLI still lands in its own tab.
    MaidAgentSession? matched;
    for (var attempt = 0; attempt < 6; attempt++) {
      await scan();
      matched = await _matchLaunchedDraft(draft, kind);
      if (matched != null) break;
      if (attempt < 5) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
      }
    }
    if (matched == null) {
      throw StateError('agentHostSessionNotFound'.tr());
    }
    _removeDraft(draft.id);
    unawaited(recordMachineAgentUse(draft.hostKey, kind));
    return matched;
  }

  void _removeDraft(String draftId) {
    state = state.copyWith(
      drafts: state.drafts.where((d) => d.id != draftId).toList(),
    );
  }

  Future<MaidAgentSession?> _matchLaunchedDraft(
    MaidAgentDraft draft,
    MaidAgentKind kind,
  ) async {
    for (final session in state.sessions) {
      if (session.kind != kind ||
          !session.managed ||
          session.hostKey != draft.hostKey) {
        continue;
      }
      if (await _sameDraftDirectory(draft, session)) return session;
    }
    return null;
  }

  Future<bool> _sameDraftDirectory(
    MaidAgentDraft draft,
    MaidAgentSession session,
  ) async {
    final sessionCwd = session.cwd;
    if (sessionCwd == null || sessionCwd.isEmpty) return true;
    if (draft.cwd == sessionCwd) return true;
    // On macOS tmux canonicalises `/tmp` to `/private/tmp`, so the pane path
    // no longer looks like the scratchpad path the draft was created with.
    final left = await _canonicalDirectory(draft.cwd);
    final right = await _canonicalDirectory(sessionCwd);
    return left == right;
  }

  Future<String> _canonicalDirectory(String path) async {
    var normalized = path.trim();
    while (normalized.length > 1 && normalized.endsWith('/')) {
      normalized = normalized.substring(0, normalized.length - 1);
    }
    if (normalized == '/private/tmp' ||
        normalized.startsWith('/private/tmp/')) {
      normalized = normalized.substring('/private'.length);
    } else if (normalized == '/private/var' ||
        normalized.startsWith('/private/var/')) {
      normalized = normalized.substring('/private'.length);
    }
    if (!kIsWeb && normalized.startsWith('/')) {
      try {
        return await Directory(normalized).resolveSymbolicLinks();
      } catch (_) {}
    }
    return normalized;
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
}

final maidAgentWorkspaceProvider =
    NotifierProvider<MaidAgentWorkspaceController, MaidAgentWorkspaceState>(
      MaidAgentWorkspaceController.new,
    );
