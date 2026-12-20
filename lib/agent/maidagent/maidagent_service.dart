import 'dart:async';
import 'dart:math';
import 'dart:typed_data';

import 'package:easy_localization/easy_localization.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/maidcafe_session_registry.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';
import 'package:maid_kit/servers/maidcafe_terminal_connection_manager.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_repository.dart';

import '../agent_host_executor.dart' show runDaemonShellScript;
import 'maidagent_agents.dart';
import 'maidagent_daemon.dart';
import 'maidagent_models.dart';

/// Raised when a host has no route this build can use for an agent operation.
class MaidAgentUnavailableException implements Exception {
  const MaidAgentUnavailableException(this.message);
  final String message;

  @override
  String toString() => message;
}

const _allowedKeys = {
  'Enter',
  'Escape',
  'Tab',
  'BTab',
  'Space',
  'BSpace',
  'C-c',
  'C-d',
  'C-z',
  'C-l',
  'C-a',
  'C-e',
  'C-u',
  'Up',
  'Down',
  'Left',
  'Right',
  'PageUp',
  'PageDown',
  'Home',
  'End',
};

String _shellQuote(String value) => "'${value.replaceAll("'", "'\"'\"'")}'";

String _randomToken() {
  final random = Random.secure();
  return List.generate(
    4,
    (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ).join();
}

/// Discovers coding-agent sessions and drives them on saved servers through
/// the server's MaidCafe daemon `maidagent` module.
class MaidAgentService {
  MaidAgentService({
    required this.repository,
    required this.registry,
    required this.terminals,
  });

  final ServerRepository repository;
  final MaidCafeSessionRegistry registry;
  final MaidCafeTerminalConnectionManager terminals;

  final Map<int, Server> _retained = {};
  final Map<int, (MaidCafeStreamSession, MaidAgentDaemonClient)> _clients = {};
  final Map<String, MaidAgentCapabilities> _capabilitiesCache = {};
  final Map<String, Future<MaidAgentCapabilities>> _inFlightProbes = {};

  /// Client for a daemon-backed session on its server.
  Future<MaidAgentDaemonClient> _requireSessionDaemon(
    MaidAgentSession session,
  ) async {
    final server = await _serverFor(session);
    final client = await _daemonClientFor(server);
    if (client == null) {
      throw MaidAgentUnavailableException('agentHostDaemonDisabled'.tr());
    }
    return client;
  }

  /// Returns cached live capabilities for [(hostKey, kind)] if already probed.
  MaidAgentCapabilities? cachedCapabilities(
    String hostKey,
    MaidAgentKind kind,
  ) => _capabilitiesCache['$hostKey:${kind.name}'];

  /// Queries the daemon module for the target coding-agent CLI's available
  /// models, default model, and supported reasoning efforts. Deduplicates
  /// concurrent probes and caches results.
  Future<MaidAgentCapabilities> wakeAndProbeCapabilities({
    required int serverId,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    final hostKey = 'server-$serverId';
    final cacheKey = '$hostKey:${kind.name}';
    if (!forceRefresh) {
      final cached = _capabilitiesCache[cacheKey];
      if (cached != null &&
          DateTime.now().difference(cached.loadedAt) <
              const Duration(minutes: 5)) {
        return cached;
      }
      final existing = _inFlightProbes[cacheKey];
      if (existing != null) return existing;
    }

    final future = _probeCapabilitiesImpl(
      serverId: serverId,
      hostKey: hostKey,
      kind: kind,
      cwd: cwd,
      forceRefresh: forceRefresh,
    );
    _inFlightProbes[cacheKey] = future;
    try {
      final result = await future;
      _capabilitiesCache[cacheKey] = result;
      return result;
    } finally {
      if (identical(_inFlightProbes[cacheKey], future)) {
        _inFlightProbes.remove(cacheKey);
      }
    }
  }

  Future<MaidAgentCapabilities> _probeCapabilitiesImpl({
    required int serverId,
    required String hostKey,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    MaidAgentCapabilities unavailable(String error) => MaidAgentCapabilities(
      kind: kind,
      hostKey: hostKey,
      available: false,
      error: error,
      loadedAt: DateTime.now(),
    );

    final server = await repository.serverById(serverId);
    final client = server == null ? null : await _daemonClientFor(server);
    if (client == null) return unavailable('agentHostDaemonDisabled'.tr());
    try {
      if (!await client.probe()) {
        return unavailable('agentHostDaemonDisabled'.tr());
      }
      final raw = await client.capabilities(
        kind: kind,
        cwd: cwd,
        refresh: forceRefresh,
      );
      if (raw == null) {
        return unavailable(
          'The MaidCafe daemon returned no capabilities for '
          '${maidAgentDefinition(kind).name}.',
        );
      }
      return _parseDaemonCapabilities(raw, kind: kind, hostKey: hostKey);
    } catch (error) {
      return unavailable('$error');
    }
  }

  MaidAgentCapabilities _parseDaemonCapabilities(
    Map<String, dynamic> raw, {
    required MaidAgentKind kind,
    required String hostKey,
  }) {
    final models = <MaidAgentModelOption>[];
    final rawModels = raw['models'];
    if (rawModels is List) {
      for (final item in rawModels) {
        if (item is! Map) continue;
        final m = item.map((k, v) => MapEntry(k.toString(), v));
        final id = m['id']?.toString().trim() ?? '';
        if (id.isEmpty) continue;
        final efforts = <String>[
          for (final e
              in m['reasoning_efforts'] is List
                  ? m['reasoning_efforts'] as List
                  : const [])
            if (e.toString().trim().isNotEmpty) e.toString().trim(),
        ];
        models.add(
          MaidAgentModelOption(
            id: id,
            displayName: m['display_name']?.toString(),
            provider: m['provider']?.toString(),
            supportsReasoning:
                m['supports_reasoning'] == true || efforts.isNotEmpty,
            reasoningEfforts: efforts,
            defaultReasoningEffort: m['default_reasoning_effort']?.toString(),
            contextWindow: m['context_window'] is num
                ? (m['context_window'] as num).toInt()
                : null,
          ),
        );
      }
    }
    final rawEfforts = raw['reasoning_efforts'];
    final globalEfforts = <String>[
      for (final e in rawEfforts is List ? rawEfforts : const [])
        if (e.toString().trim().isNotEmpty) e.toString().trim(),
    ];
    return MaidAgentCapabilities(
      kind: kind,
      hostKey: hostKey,
      available: raw['available'] == true,
      binaryPath: raw['binary_path']?.toString(),
      models: models,
      defaultModel: raw['default_model']?.toString(),
      defaultReasoningEffort: raw['default_reasoning_effort']?.toString(),
      reasoningEfforts: globalEfforts,
      error: raw['error']?.toString(),
      loadedAt: DateTime.now(),
    );
  }

  void retainServers(List<Server> servers) {
    final wanted = <int, Server>{
      for (final server in servers)
        if (server.connectionType != ServerConnectionType.serial.name)
          server.id: server,
    };
    for (final id in _retained.keys.toList()) {
      if (wanted.containsKey(id)) continue;
      final old = _retained.remove(id);
      _clients.remove(id)?.$2.close();
      if (old != null) registry.release(old);
    }
    for (final server in servers) {
      if (server.connectionType == ServerConnectionType.serial.name) continue;
      final existing = _retained[server.id];
      if (existing == null) {
        _retained[server.id] = server;
        registry.retain(server);
      } else {
        _retained[server.id] = server;
      }
    }
  }

  void dispose() {
    for (final entry in _clients.values) {
      entry.$2.close();
    }
    for (final server in _retained.values) {
      registry.release(server);
    }
    _retained.clear();
    _clients.clear();
  }

  Future<MaidAgentDaemonClient?> _daemonClientFor(
    Server server, {
    bool force = false,
  }) async {
    if (!server.hasMaidCafeTerminalRoute) return null;
    if (!_retained.containsKey(server.id)) {
      _retained[server.id] = server;
      registry.retain(server);
    }
    final session = await registry.sessionFor(server, force: force);
    if (session == null) return null;
    final cached = _clients[server.id];
    if (cached != null && identical(cached.$1, session)) return cached.$2;
    cached?.$2.close();
    final client = MaidAgentDaemonClient(session);
    _clients[server.id] = (session, client);
    return client;
  }

  /// Scans every server through its MaidCafe daemon route.
  Future<MaidAgentScanResult> scan(
    List<Server> servers, {
    bool force = false,
  }) async {
    retainServers(servers);
    final sessions = <MaidAgentSession>[];
    final errors = <String, String>{};
    final enabledServerIds = <int>{};

    for (final server in servers) {
      if (server.connectionType == ServerConnectionType.serial.name) continue;
      if (!server.hasMaidCafeTerminalRoute) continue;
      final client = await _daemonClientFor(server, force: force);
      if (client == null) continue;
      try {
        if (!await client.probe()) {
          continue;
        }
        enabledServerIds.add(server.id);
        final daemonSessions = await client.sessions(
          serverId: server.id,
          hostName: server.name,
        );
        sessions.addAll(daemonSessions.where((s) => s.managed));
      } catch (error) {
        errors[server.name] = '$error';
      }
    }

    sessions.sort((a, b) {
      final left = a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final right = b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final byTime = right.compareTo(left);
      return byTime != 0 ? byTime : a.title.compareTo(b.title);
    });
    return MaidAgentScanResult(
      sessions: sessions,
      hostErrors: errors,
      enabledServerIds: enabledServerIds,
    );
  }

  /// Opens the SSE event stream for a daemon-backed session, falling back to
  /// the long-poll endpoint on daemons that predate `/stream`.
  Stream<MaidAgentEventPage> daemonEventsStream(
    MaidAgentSession session, {
    int since = 0,
  }) async* {
    final client = await _requireSessionDaemon(session);
    var cursor = since;
    try {
      await for (final page in client.eventsStream(
        session.remoteId,
        since: cursor,
        serverId: session.serverId,
        hostName: session.hostName,
      )) {
        cursor = page.cursor;
        yield page;
      }
    } on MaidCafeRouteMissingException {
      while (true) {
        final page = await client.events(
          session.remoteId,
          since: cursor,
          wait: const Duration(seconds: 8),
          serverId: session.serverId,
          hostName: session.hostName,
        );
        cursor = page.cursor;
        yield page;
      }
    }
  }

  /// Loads one session snapshot from MaidCafe, filtered through the daemon
  /// route of its saved server. Used when a restored conversation tab is not in
  /// the scanned session list yet (or was dropped from it).
  Future<MaidAgentSession> fetchSession({
    required int serverId,
    required String hostName,
    required String remoteId,
  }) async {
    final server = await repository.serverById(serverId);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    final client = await _daemonClientFor(server);
    if (client == null || !await client.probe()) {
      throw MaidAgentUnavailableException('agentHostDaemonDisabled'.tr());
    }
    return client.session(remoteId, serverId: server.id, hostName: server.name);
  }

  /// Updates model, reasoning effort, title or permission mode on [session]
  /// through the daemon.
  Future<MaidAgentSession?> updateSessionConfig(
    MaidAgentSession session, {
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
    String? title,
  }) async {
    final client = await _requireSessionDaemon(session);
    return client.updateConfig(
      session.remoteId,
      serverId: session.serverId,
      hostName: session.hostName,
      model: model,
      clearModel: clearModel,
      reasoningEffort: reasoningEffort,
      clearReasoningEffort: clearReasoningEffort,
      permissionMode: permissionMode,
      title: title,
    );
  }

  Future<void> sendInput(
    MaidAgentSession session,
    String text, {
    bool submit = true,
    String? mode,
  }) async {
    final client = await _requireSessionDaemon(session);
    await client.sendInput(session.remoteId, text, submit: submit, mode: mode);
  }

  /// Whether [session] runs on a persistent RPC process that can accept
  /// mid-turn steering.
  bool supportsSteering(MaidAgentSession session) =>
      session.backend == MaidAgentBackend.rpc;

  /// Injects a steering message into the active turn of a persistent RPC
  /// session.
  Future<void> steer(MaidAgentSession session, String text) async {
    if (!supportsSteering(session)) {
      throw const MaidAgentUnavailableException(
        'This agent cannot be steered while it is running.',
      );
    }
    await sendInput(session, text, mode: 'steer');
  }

  Future<void> sendKeys(MaidAgentSession session, List<String> keys) async {
    if (keys.isEmpty) return;
    for (final key in keys) {
      if (!_allowedKeys.contains(key)) {
        throw ArgumentError('Key "$key" is not allowed.');
      }
    }
    final client = await _requireSessionDaemon(session);
    await client.sendKeys(session.remoteId, keys);
  }

  Future<MaidAgentSession> start({
    required int serverId,
    required MaidAgentKind kind,
    required String cwd,
    String? title,
    String? worktreeBranch,
    bool useTmux = false,
    String? model,
    String? reasoningEffort,
    MaidAgentPermissionMode permissionMode = MaidAgentPermissionMode.standard,
    bool createDirectoryIfMissing = false,
  }) async {
    var effectiveCwd = cwd.trim();
    final effectiveModel =
        (model == null || model.trim().isEmpty || model.trim() == 'default')
        ? null
        : model.trim();
    final effectiveEffort =
        (reasoningEffort == null || reasoningEffort.trim().isEmpty)
        ? null
        : reasoningEffort.trim();
    final branch = worktreeBranch?.trim();
    if (branch != null && branch.isNotEmpty) {
      effectiveCwd = await _createWorktree(
        serverId: serverId,
        repoPath: effectiveCwd,
        branchName: branch,
      );
    }
    final server = await repository.serverById(serverId);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    final client = await _daemonClientFor(server);
    if (client == null || !await client.probe()) {
      throw MaidAgentUnavailableException('agentHostDaemonDisabled'.tr());
    }
    return client.start(
      kind: kind,
      cwd: effectiveCwd,
      serverId: server.id,
      hostName: server.name,
      title: title,
      backend: useTmux ? 'tmux' : null,
      createDirectoryIfMissing: createDirectoryIfMissing,
      model: effectiveModel,
      reasoningEffort: effectiveEffort,
      permissionMode: permissionMode.name,
    );
  }

  /// Creates an isolated Git worktree for a coding agent (Paseo-style
  /// parallel-task isolation) and returns its absolute path.
  ///
  /// The daemon exposes no exec request, so the script runs in a daemon
  /// terminal session; [runDaemonShellScript] wraps the output and status.
  Future<String> _createWorktree({
    required int serverId,
    required String repoPath,
    required String branchName,
  }) async {
    final cleanRepo = repoPath.trim();
    if (!cleanRepo.startsWith('/')) {
      throw ArgumentError('Repository path must be an absolute path.');
    }
    final cleanBranch = branchName.trim();
    if (cleanBranch.isEmpty ||
        cleanBranch.contains(RegExp(r'\s')) ||
        cleanBranch.contains('..')) {
      throw ArgumentError('Invalid git branch name.');
    }
    final slug = cleanBranch
        .replaceAll(RegExp(r'[^A-Za-z0-9._-]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    final trimmedRepo = cleanRepo.endsWith('/') && cleanRepo.length > 1
        ? cleanRepo.substring(0, cleanRepo.length - 1)
        : cleanRepo;
    final slash = trimmedRepo.lastIndexOf('/');
    final parent = slash > 0 ? trimmedRepo.substring(0, slash) : '/';
    final repoName = slash >= 0
        ? trimmedRepo.substring(slash + 1)
        : trimmedRepo;
    final target =
        '$parent/$repoName-wt-${slug.isEmpty ? _randomToken() : slug}';

    final server = await repository.serverById(serverId);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    final route = await repository.maidCafeTerminalTargetFor(server);
    if (route == null) {
      throw MaidAgentUnavailableException('agentHostDaemonDisabled'.tr());
    }
    final script =
        'git -C ${_shellQuote(trimmedRepo)} worktree add -b ${_shellQuote(cleanBranch)} ${_shellQuote(target)} '
        '|| git -C ${_shellQuote(trimmedRepo)} worktree add ${_shellQuote(target)} ${_shellQuote(cleanBranch)}';
    final result = await runDaemonShellScript(
      server: server,
      target: route,
      terminals: terminals,
      script: script,
    );
    if ((result.exitCode ?? 0) != 0) {
      final message = result.output.trim();
      throw StateError(
        message.isEmpty ? 'Could not create git worktree.' : message,
      );
    }
    return target;
  }

  /// Reads the Git repository status (branch, ahead/behind, worktree flag,
  /// changed files with +/- counts) for [session]'s working directory.
  Future<MaidAgentGitStatus> gitStatus(MaidAgentSession session) async {
    try {
      final client = await _requireSessionDaemon(session);
      return await client.gitStatus(session.remoteId);
    } catch (error) {
      return MaidAgentGitStatus.unavailable('$error');
    }
  }

  /// Reads the unified diff for [session]'s working directory (or one [path]).
  Future<String> gitDiff(
    MaidAgentSession session, {
    String? path,
    bool untracked = false,
  }) async {
    try {
      final client = await _requireSessionDaemon(session);
      return await client.gitDiff(
        session.remoteId,
        path: path,
        untracked: untracked,
      );
    } catch (_) {
      return '';
    }
  }

  Future<void> delete(MaidAgentSession session) async {
    final client = await _requireSessionDaemon(session);
    await client.delete(session.remoteId);
  }

  Future<List<MaidAgentFileEntry>> complete(
    MaidAgentSession session,
    String prefix, {
    int limit = 50,
  }) async {
    final client = await _requireSessionDaemon(session);
    return client.complete(session.remoteId, prefix, limit: limit);
  }

  /// Lists one directory of a session's working tree for the Files panel.
  /// The prefix gets a trailing slash so the daemon lists the directory's
  /// contents instead of filtering its parent by a name prefix.
  Future<List<MaidAgentFileEntry>> listFiles(
    MaidAgentSession session,
    String dir, {
    int limit = 200,
  }) {
    final clean = dir.trim().replaceAll(RegExp(r'^/+|/+$'), '');
    final prefix = clean.isEmpty ? '' : '$clean/';
    return complete(session, prefix, limit: limit);
  }

  /// Path completion for a draft conversation on [server] before its first
  /// session exists, through the daemon's fs API.
  Future<List<MaidAgentFileEntry>> completeDraftPath({
    required Server server,
    required String cwd,
    required String prefix,
    int limit = 50,
  }) async {
    final client = await _daemonClientFor(server);
    if (client == null) {
      throw MaidAgentUnavailableException('agentHostDaemonDisabled'.tr());
    }
    return client.completePath(cwd: cwd, prefix: prefix, limit: limit);
  }

  Future<MaidAgentFilePreview> preview(
    MaidAgentSession session,
    String path,
  ) async {
    final client = await _requireSessionDaemon(session);
    return client.preview(session.remoteId, path);
  }

  Future<String> upload(
    MaidAgentSession session,
    String name,
    Uint8List bytes, {
    String dir = '',
    bool temp = false,
  }) async {
    final client = await _requireSessionDaemon(session);
    return client.upload(session.remoteId, name, bytes, dir: dir, temp: temp);
  }

  Future<Server> _serverFor(MaidAgentSession session) async {
    final server = await repository.serverById(session.serverId);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    return server;
  }
}
