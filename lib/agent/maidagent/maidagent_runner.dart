import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:dartssh2/dartssh2.dart';
import 'package:flutter/foundation.dart';

import 'maidagent_agents.dart';
import 'maidagent_conversation_store.dart';
import 'maidagent_models.dart';
import 'maidagent_protocol.dart';

/// Whether [kind] exposes a persistent JSON-RPC mode we keep alive per session.
bool maidAgentSupportsPersistentRpc(MaidAgentKind kind) =>
    kind == MaidAgentKind.pi || kind == MaidAgentKind.omp;

class _StructuredSessionEntry {
  _StructuredSessionEntry(this.session)
    : decoder = MaidAgentProtocolDecoder(session.kind);

  MaidAgentSession session;
  final MaidAgentProtocolDecoder decoder;
  final List<MaidAgentEvent> timeline = [];
  bool transcriptLoaded = false;

  /// Whether this conversation belongs in app history. Sessions started or
  /// resumed in MaidAgent are stored; read-only discoveries from native CLI
  /// history are not copied until the user actually messages them.
  bool persist = false;
  Process? activeProcess;
  SSHSession? activeSsh;
  bool interrupted = false;

  /// Slash commands published by a live RPC session (omp/pi).
  List<MaidAgentSlashCommand> commands = const [];

  /// The long-lived RPC process for omp/pi conversations, kept across turns.
  _RpcConnection? rpc;
}

class _RpcConnection {
  _RpcConnection({required this.writeRaw, required this.closeHandle});

  final Future<void> Function(String line) writeRaw;
  final Future<void> Function() closeHandle;
  final Completer<void> ready = Completer<void>();
  int _seq = 0;
  String? activePromptId;
  Completer<void>? turnCompleter;
  String? lastStderr;
  bool closed = false;

  bool get isReady => ready.isCompleted && !closed;

  String nextId(String prefix) => '$prefix-${++_seq}';

  Future<void> send(Map<String, Object?> command) async {
    if (closed) throw StateError('Agent process is not running.');
    await writeRaw(jsonEncode(command));
  }
}

/// Manages structured native CLI coding-agent sessions (local `Process.start`
/// and remote `SSHClient.execute`), streaming JSONL events into a unified
/// Paseo-style timeline and preserving native session ids for `--resume`.
///
/// Conversations created or resumed here are saved to [MaidAgentConversationStore]
/// and loaded back by [ensureLoaded], so they survive the runtime or the app
/// restarting.
class MaidAgentStructuredRuntime {
  MaidAgentStructuredRuntime({MaidAgentConversationStore? store})
    : store = store ?? MaidAgentConversationStore();

  final MaidAgentConversationStore store;
  final Map<String, _StructuredSessionEntry> _entries = {};
  final StreamController<String> _changes =
      StreamController<String>.broadcast();
  final Map<String, Timer> _persistTimers = {};
  final Map<String, Future<void>> _writes = {};
  Future<void>? _loadFuture;
  bool _loaded = false;
  int _msgSeq = 0;

  /// Emits the `session.id` whenever a structured session's timeline or status
  /// changes.
  Stream<String> get changes => _changes.stream;

  void _emit(String sessionId) {
    if (!_changes.isClosed) _changes.add(sessionId);
  }

  /// Loads conversations saved by a previous runtime. Safe to call repeatedly;
  /// the first caller awaits the read, later callers reuse it.
  Future<void> ensureLoaded() {
    if (_loaded) return Future<void>.value();
    return _loadFuture ??= _loadPersisted();
  }

  Future<void> _loadPersisted() async {
    try {
      final stored = await store.load();
      for (final conversation in stored) {
        final session = conversation.session;
        if (_entries.containsKey(session.id)) continue;
        // A saved "running" turn was interrupted by the app going away; show
        // it as idle instead of spinning forever.
        final restored = session.status == MaidAgentStatus.running
            ? session.copyWith(status: MaidAgentStatus.idle)
            : session;
        final entry = _StructuredSessionEntry(restored)
          ..persist = true
          ..transcriptLoaded = true;
        entry.timeline.addAll(conversation.events);
        entry.commands = List.unmodifiable(conversation.commands);
        if (restored.providerSessionId != null &&
            restored.providerSessionId!.isNotEmpty) {
          entry.decoder.providerSessionId = restored.providerSessionId;
        }
        _entries[restored.id] = entry;
      }
    } catch (_) {
      // History is best-effort; a failed read must not break agent discovery.
    } finally {
      _loaded = true;
    }
  }

  void _persistEntrySoon(String sessionId) {
    final entry = _entries[sessionId];
    if (entry == null || !entry.persist) return;
    _persistTimers.remove(sessionId)?.cancel();
    _persistTimers[sessionId] = Timer(const Duration(milliseconds: 300), () {
      _persistTimers.remove(sessionId);
      unawaited(_persistEntryNow(sessionId));
    });
  }

  Future<void> _persistEntryNow(String sessionId) {
    final entry = _entries[sessionId];
    if (entry == null || !entry.persist) return Future<void>.value();
    final snapshot = MaidAgentStoredConversation(
      session: entry.session,
      events: List<MaidAgentEvent>.unmodifiable(entry.timeline),
      commands: List<MaidAgentSlashCommand>.unmodifiable(entry.commands),
    );
    final previous = _writes[sessionId] ?? Future<void>.value();
    final next = previous.then((_) async {
      try {
        await store.save(snapshot);
      } catch (_) {
        // Persisting is best-effort.
      }
    });
    _writes[sessionId] = next;
    return next;
  }

  List<MaidAgentSession> sessions() => [
    for (final entry in _entries.values) entry.session,
  ];

  MaidAgentSession? sessionById(String sessionId) =>
      _entries[sessionId]?.session;

  List<MaidAgentEvent> timelineFor(String sessionId) {
    final entry = _entries[sessionId];
    if (entry == null) return const [];
    return List.unmodifiable(entry.timeline);
  }

  /// Slash commands last published by the agent for [sessionId].
  List<MaidAgentSlashCommand> commandsFor(String sessionId) =>
      _entries[sessionId]?.commands ?? const [];

  bool isTranscriptLoaded(String sessionId) =>
      _entries[sessionId]?.transcriptLoaded ?? false;

  void markTranscriptLoaded(String sessionId, List<MaidAgentEvent> events) {
    final entry = _entries[sessionId];
    if (entry == null) return;
    entry.transcriptLoaded = true;
    if (entry.timeline.isEmpty && events.isNotEmpty) {
      entry.timeline.addAll(events);
      _emit(sessionId);
    }
  }

  /// Creates and registers a new managed structured session.
  MaidAgentSession createSession({
    required MaidAgentKind kind,
    required String cwd,
    required MaidAgentSource source,
    required String hostKey,
    required String hostName,
    int? serverId,
    String? title,
    String? model,
    String? reasoningEffort,
    MaidAgentPermissionMode permissionMode = MaidAgentPermissionMode.standard,
  }) {
    final token = _randomToken();
    final remoteId = 'structured:${kind.name}:$token';
    final id = '$hostKey:$remoteId';
    final definition = maidAgentDefinition(kind);
    final dirName = _dirBasename(cwd);
    final resolvedTitle = (title != null && title.trim().isNotEmpty)
        ? title.trim()
        : (dirName.isNotEmpty
              ? '${definition.name} · $dirName'
              : definition.name);
    final session = MaidAgentSession(
      id: id,
      remoteId: remoteId,
      kind: kind,
      title: resolvedTitle,
      source: source,
      hostKey: hostKey,
      hostName: hostName,
      cwd: cwd,
      serverId: serverId,
      status: MaidAgentStatus.idle,
      managed: true,
      supportsImages: definition.supportsImages,
      updatedAt: DateTime.now(),
      backend: MaidAgentBackend.structured,
      model: model?.trim().isEmpty == true ? null : model?.trim(),
      reasoningEffort: reasoningEffort?.trim().isEmpty == true
          ? null
          : reasoningEffort?.trim(),
      permissionMode: permissionMode,
    );
    final entry = _StructuredSessionEntry(session)
      ..transcriptLoaded = true
      ..persist = true;
    _entries[id] = entry;
    unawaited(_persistEntryNow(id));
    _emit(id);
    return session;
  }

  /// Updates runtime settings (model, reasoning effort, permission mode, title)
  /// for a structured session so subsequent turns use the new values.
  MaidAgentSession? updateSessionConfig(
    String sessionId, {
    String? title,
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
  }) {
    final entry = _entries[sessionId];
    if (entry == null) return null;
    final modelChanged = model != null || clearModel;
    final effortChanged = reasoningEffort != null || clearReasoningEffort;
    entry.session = entry.session.copyWith(
      title: title,
      model: model,
      clearModel: clearModel,
      reasoningEffort: reasoningEffort,
      clearReasoningEffort: clearReasoningEffort,
      permissionMode: permissionMode,
    );
    _emit(sessionId);
    unawaited(_persistEntryNow(sessionId));
    final rpc = entry.rpc;
    if (rpc != null && rpc.isReady) {
      unawaited(
        _applyRpcConfig(
          entry,
          rpc,
          modelChanged: modelChanged,
          effortChanged: effortChanged,
        ),
      );
    }
    return entry.session;
  }

  Future<void> _applyRpcConfig(
    _StructuredSessionEntry entry,
    _RpcConnection rpc, {
    required bool modelChanged,
    required bool effortChanged,
  }) async {
    if (modelChanged) {
      final model = entry.session.model;
      if (model != null && model.contains('/')) {
        final slash = model.indexOf('/');
        final provider = model.substring(0, slash);
        final modelId = model.substring(slash + 1);
        if (provider.isNotEmpty && modelId.isNotEmpty) {
          await _sendRpcQuiet(rpc, {
            'type': 'set_model',
            'id': rpc.nextId('model'),
            'provider': provider,
            'modelId': modelId,
          });
        }
      }
    }
    if (effortChanged) {
      await _sendRpcQuiet(rpc, {
        'type': 'set_thinking_level',
        'id': rpc.nextId('thinking'),
        'level': entry.session.reasoningEffort ?? 'auto',
      });
    }
  }

  Future<void> _sendRpcQuiet(
    _RpcConnection rpc,
    Map<String, Object?> command,
  ) async {
    try {
      await rpc.send(command);
    } catch (_) {
      // The process may be closing; the next send restarts it.
    }
  }

  /// Registers a resumable session discovered from on-disk CLI history
  /// (`~/.claude/projects/` or `~/.codex/sessions/`) without clobbering any
  /// live in-memory session state.
  MaidAgentSession registerDiscoveredSession(MaidAgentSession discovered) {
    final existing = _entries[discovered.id];
    if (existing != null) {
      return existing.session;
    }
    // A saved MaidAgent conversation and a native transcript of the same
    // provider session are the same chat; keep the saved one and skip the
    // history discovery copy so the list has no duplicates.
    final providerId = discovered.providerSessionId;
    if (providerId != null && providerId.isNotEmpty) {
      for (final entry in _entries.values) {
        if (entry.session.providerSessionId == providerId &&
            entry.session.hostKey == discovered.hostKey) {
          return entry.session;
        }
      }
    }
    final entry = _StructuredSessionEntry(discovered);
    if (discovered.providerSessionId != null) {
      entry.decoder.providerSessionId = discovered.providerSessionId;
    }
    _entries[discovered.id] = entry;
    return discovered;
  }

  /// Executes one structured turn for [session] with [prompt], streaming live
  /// JSONL events into the session's timeline.
  Future<void> runTurn({
    required MaidAgentSession session,
    required String prompt,
    required String binary,
    SSHClient? sshClient,
    Map<String, String>? environment,
  }) async {
    final entry =
        _entries[session.id] ??
        (_entries[session.id] = _StructuredSessionEntry(session));
    final useRpc = maidAgentSupportsPersistentRpc(entry.session.kind);
    if (useRpc) {
      if (entry.rpc?.activePromptId != null) {
        throw StateError('A turn is already running in this session.');
      }
    } else if (entry.activeProcess != null || entry.activeSsh != null) {
      throw StateError('A turn is already running in this session.');
    }
    // Messaging a session — created here or resumed from discovery — makes it
    // part of app history from now on.
    entry.persist = true;
    final cwd = entry.session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw StateError('Session has no working directory.');
    }

    final invocation = useRpc
        ? null
        : buildStructuredTurnCommand(
            kind: entry.session.kind,
            binary: binary,
            prompt: prompt,
            cwd: cwd,
            providerSessionId:
                entry.session.providerSessionId ??
                entry.decoder.providerSessionId,
            model: entry.session.model,
            reasoningEffort: entry.session.reasoningEffort,
            permissionMode: entry.session.permissionMode,
          );

    entry.interrupted = false;
    entry.timeline.add(
      MaidAgentEvent(
        id: 'user-${++_msgSeq}',
        kind: MaidAgentEventKind.message,
        role: 'user',
        text: prompt,
        timestamp: DateTime.now(),
      ),
    );
    entry.session = entry.session.copyWith(
      status: MaidAgentStatus.running,
      updatedAt: DateTime.now(),
    );
    _emit(session.id);
    unawaited(_persistEntryNow(session.id));

    final stderrBuf = StringBuffer();
    var exitCode = 0;

    try {
      if (useRpc) {
        final rpc = await _ensureRpc(
          entry,
          binary: binary,
          sshClient: sshClient,
          environment: environment,
        );
        if (rpc.activePromptId != null) {
          throw StateError('A turn is already running in this session.');
        }
        final promptId = rpc.nextId('prompt');
        final completion = Completer<void>();
        rpc.activePromptId = promptId;
        rpc.turnCompleter = completion;
        await rpc.send({'type': 'prompt', 'message': prompt, 'id': promptId});
        await completion.future;
      } else if (entry.session.source == MaidAgentSource.local) {
        if (kIsWeb) {
          throw UnsupportedError(
            'Local CLI execution is unavailable in a browser build.',
          );
        }
        final proc = await Process.start(
          invocation!.binary,
          invocation.args,
          workingDirectory: cwd,
          environment: environment,
        );
        entry.activeProcess = proc;
        final stdoutDone = proc.stdout
            .transform(utf8.decoder)
            .transform(const LineSplitter())
            .forEach((line) => _handleLine(entry, line));
        final stderrDone = proc.stderr
            .transform(utf8.decoder)
            .forEach(stderrBuf.write);
        await Future.wait([stdoutDone, stderrDone]);
        exitCode = await proc.exitCode;
      } else {
        if (sshClient == null) {
          throw StateError('SSH connection is not active for this host.');
        }
        final remotePath = environment?['PATH'];
        final pathExport = (remotePath != null && remotePath.isNotEmpty)
            ? 'export PATH=${_shellQuote(remotePath)}; '
            : '';
        final cmd =
            '${pathExport}cd ${_shellQuote(cwd)} && ${_shellQuote(invocation!.binary)} '
            '${invocation.args.map(_shellQuote).join(' ')}';
        final ssh = await sshClient.execute(cmd);
        entry.activeSsh = ssh;
        await ssh.stdin.close();
        final stdoutDone = utf8.decoder
            .bind(ssh.stdout)
            .transform(const LineSplitter())
            .forEach((line) => _handleLine(entry, line));
        final stderrDone = utf8.decoder
            .bind(ssh.stderr)
            .forEach(stderrBuf.write);
        await Future.wait([stdoutDone, stderrDone]);
        await ssh.done;
        exitCode = ssh.exitCode ?? 0;
      }
    } catch (error) {
      if (!entry.interrupted) {
        entry.timeline.add(
          MaidAgentEvent(
            id: 'err-${++_msgSeq}',
            kind: MaidAgentEventKind.error,
            text: '$error',
            timestamp: DateTime.now(),
          ),
        );
      }
    } finally {
      entry.activeProcess = null;
      entry.activeSsh = null;
      final rpc = entry.rpc;
      if (useRpc && rpc != null) {
        rpc.activePromptId = null;
        rpc.turnCompleter = null;
      }
      if (!useRpc && !entry.interrupted && exitCode != 0) {
        final errText = stderrBuf.toString().trim();
        if (errText.isNotEmpty) {
          entry.timeline.add(
            MaidAgentEvent(
              id: 'err-${++_msgSeq}',
              kind: MaidAgentEventKind.error,
              text: errText,
              timestamp: DateTime.now(),
            ),
          );
        }
      }
      entry.session = entry.session.copyWith(
        status: MaidAgentStatus.idle,
        updatedAt: DateTime.now(),
      );
      _emit(session.id);
      unawaited(_persistEntryNow(session.id));
    }
  }

  Future<_RpcConnection> _ensureRpc(
    _StructuredSessionEntry entry, {
    required String binary,
    SSHClient? sshClient,
    Map<String, String>? environment,
  }) async {
    final existing = entry.rpc;
    if (existing != null && !existing.closed) {
      if (!existing.ready.isCompleted) {
        await existing.ready.future.timeout(const Duration(seconds: 20));
      }
      return existing;
    }
    final cwd = entry.session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw StateError('Session has no working directory.');
    }
    final args = _buildRpcArgs(entry.session);
    late final _RpcConnection rpc;
    if (entry.session.source == MaidAgentSource.local) {
      if (kIsWeb) {
        throw UnsupportedError(
          'Local CLI execution is unavailable in a browser build.',
        );
      }
      final proc = await Process.start(
        binary,
        args,
        workingDirectory: cwd,
        environment: environment,
      );
      rpc = _RpcConnection(
        writeRaw: (line) async {
          proc.stdin.writeln(line);
          await proc.stdin.flush();
        },
        closeHandle: () async {
          try {
            await proc.stdin.close();
          } catch (_) {}
          proc.kill(ProcessSignal.sigterm);
        },
      );
      entry.rpc = rpc;
      unawaited(
        proc.stderr.transform(utf8.decoder).forEach((text) {
          rpc.lastStderr = '${rpc.lastStderr ?? ''}$text';
        }),
      );
      unawaited(
        proc.stdout
            .transform(utf8.decoder)
            .transform(const LineSplitter())
            .forEach((line) => _handleRpcLine(entry, rpc, line)),
      );
      unawaited(proc.exitCode.then((code) => _handleRpcExit(entry, rpc, code)));
    } else {
      if (sshClient == null) {
        throw StateError('SSH connection is not active for this host.');
      }
      final remotePath = environment?['PATH'];
      final pathExport = (remotePath != null && remotePath.isNotEmpty)
          ? 'export PATH=${_shellQuote(remotePath)}; '
          : '';
      final cmd =
          '${pathExport}cd ${_shellQuote(cwd)} && ${_shellQuote(binary)} '
          '${args.map(_shellQuote).join(' ')}';
      final ssh = await sshClient.execute(cmd);
      rpc = _RpcConnection(
        writeRaw: (line) async {
          ssh.stdin.add(utf8.encode('$line\n'));
        },
        closeHandle: () async {
          try {
            await ssh.stdin.close();
          } catch (_) {}
          try {
            ssh.close();
          } catch (_) {}
        },
      );
      entry.rpc = rpc;
      unawaited(
        utf8.decoder.bind(ssh.stderr).forEach((text) {
          rpc.lastStderr = '${rpc.lastStderr ?? ''}$text';
        }),
      );
      unawaited(
        utf8.decoder
            .bind(ssh.stdout)
            .transform(const LineSplitter())
            .forEach((line) => _handleRpcLine(entry, rpc, line)),
      );
      unawaited(ssh.done.then((_) => _handleRpcExit(entry, rpc, ssh.exitCode)));
    }
    try {
      await rpc.ready.future.timeout(const Duration(seconds: 20));
    } catch (error) {
      rpc.closed = true;
      if (identical(entry.rpc, rpc)) entry.rpc = null;
      try {
        await rpc.closeHandle();
      } catch (_) {}
      final stderr = rpc.lastStderr?.trim() ?? '';
      throw StateError(
        stderr.isNotEmpty
            ? 'Failed to start agent RPC: $stderr'
            : 'Failed to start agent RPC: $error',
      );
    }
    await _sendRpcQuiet(rpc, {'type': 'get_state', 'id': rpc.nextId('state')});
    await _sendRpcQuiet(rpc, {
      'type': 'get_available_commands',
      'id': rpc.nextId('commands'),
    });
    return rpc;
  }

  List<String> _buildRpcArgs(MaidAgentSession session) {
    final args = <String>['--mode', 'rpc'];
    final resume = session.providerSessionId;
    if (resume != null && resume.isNotEmpty) {
      args.add('--resume=$resume');
    }
    if (session.model != null && session.model!.isNotEmpty) {
      args.addAll(['--model', session.model!]);
    }
    if (session.reasoningEffort != null &&
        session.reasoningEffort!.isNotEmpty) {
      args.addAll(['--thinking', session.reasoningEffort!]);
    }
    return args;
  }

  void _handleRpcExit(
    _StructuredSessionEntry entry,
    _RpcConnection rpc,
    int? code,
  ) {
    final wasClosed = rpc.closed;
    rpc.closed = true;
    if (identical(entry.rpc, rpc)) entry.rpc = null;
    final stderr = rpc.lastStderr?.trim() ?? '';
    final reason =
        'Agent process exited${code != null ? ' (code $code)' : ''}'
        '${stderr.isNotEmpty ? ': $stderr' : ''}';
    if (!wasClosed && !rpc.ready.isCompleted) {
      rpc.ready.completeError(StateError(reason));
    }
    final completer = rpc.turnCompleter;
    if (completer != null && !completer.isCompleted) {
      if (!entry.interrupted) {
        entry.timeline.add(
          MaidAgentEvent(
            id: 'err-${++_msgSeq}',
            kind: MaidAgentEventKind.error,
            text: reason,
            timestamp: DateTime.now(),
          ),
        );
        _emit(entry.session.id);
        unawaited(_persistEntryNow(entry.session.id));
      }
      completer.complete();
    }
  }

  String? _rpcModelId(Object? raw) {
    if (raw is String) return raw.isEmpty ? null : raw;
    if (raw is! Map) return null;
    final id = raw['id']?.toString();
    final provider = raw['provider']?.toString();
    if (id == null || id.isEmpty) return null;
    if (provider != null &&
        provider.isNotEmpty &&
        !id.startsWith('$provider/')) {
      return '$provider/$id';
    }
    return id;
  }

  void _setRpcCommands(_StructuredSessionEntry entry, Object? raw) {
    if (raw is! List) return;
    final commands = <MaidAgentSlashCommand>[];
    final seen = <String>{};
    for (final item in raw) {
      if (item is! Map) continue;
      final command = MaidAgentSlashCommand.fromRpcJson(
        item.map((k, v) => MapEntry(k.toString(), v)),
      );
      if (command.name == '/unknown' || !seen.add(command.name)) continue;
      commands.add(command);
    }
    entry.commands = List.unmodifiable(commands);
    _emit(entry.session.id);
    _persistEntrySoon(entry.session.id);
  }

  void _handleRpcResponse(
    _StructuredSessionEntry entry,
    _RpcConnection rpc,
    Map<String, dynamic> map,
  ) {
    final command = map['command']?.toString();
    final success = map['success'] == true;
    final data = map['data'];
    if (!success) {
      if (command == 'prompt') {
        final err = map['error']?.toString() ?? 'Prompt rejected by agent.';
        entry.timeline.add(
          MaidAgentEvent(
            id: 'err-${++_msgSeq}',
            kind: MaidAgentEventKind.error,
            text: err,
            timestamp: DateTime.now(),
          ),
        );
        _emit(entry.session.id);
        final completer = rpc.turnCompleter;
        if (completer != null && !completer.isCompleted) completer.complete();
      }
      return;
    }
    if (command == 'get_state' && data is Map) {
      final state = data.map((k, v) => MapEntry(k.toString(), v));
      final sessionId = state['sessionId']?.toString();
      final model = _rpcModelId(state['model']);
      final level =
          state['configuredThinkingLevel']?.toString() ??
          state['thinkingLevel']?.toString();
      final sessionName = state['sessionName']?.toString().trim();
      final stateHud = _hudFromRpcState(state);
      final updated = entry.session.copyWith(
        providerSessionId: sessionId != null && sessionId.isNotEmpty
            ? sessionId
            : entry.session.providerSessionId,
        model: entry.session.model ?? model,
        reasoningEffort:
            entry.session.reasoningEffort ??
            (level != null && level.isNotEmpty ? level : null),
        title: sessionName != null && sessionName.isNotEmpty
            ? sessionName
            : entry.session.title,
        hud: stateHud == null
            ? entry.session.hud
            : _mergeHud(entry.session.hud, stateHud),
        updatedAt: DateTime.now(),
      );
      entry.session = updated;
      if (sessionId != null && sessionId.isNotEmpty) {
        entry.decoder.providerSessionId = sessionId;
      }
      _emit(entry.session.id);
      unawaited(_persistEntryNow(entry.session.id));
      return;
    }
    if (command == 'get_available_commands' && data is Map) {
      _setRpcCommands(entry, data['commands']);
      return;
    }
    if (command == 'prompt') {
      final ack = data is Map ? data : const {};
      if (ack['agentInvoked'] == false) {
        final completer = rpc.turnCompleter;
        if (completer != null && !completer.isCompleted) completer.complete();
      }
    }
  }

  void _handleRpcPromptResult(
    _StructuredSessionEntry entry,
    _RpcConnection rpc,
    Map<String, dynamic> map,
  ) {
    final status = map['status']?.toString();
    if (status == 'error') {
      final err = map['error'];
      String text = 'Agent turn failed.';
      if (err is Map) {
        text = err['message']?.toString() ?? err['code']?.toString() ?? text;
      } else if (err != null) {
        text = '$err';
      }
      final detail = map['errorMessage']?.toString();
      entry.timeline.add(
        MaidAgentEvent(
          id: 'err-${++_msgSeq}',
          kind: MaidAgentEventKind.error,
          text: detail != null && detail.isNotEmpty ? detail : text,
          timestamp: DateTime.now(),
        ),
      );
      _emit(entry.session.id);
    }
    final completer = rpc.turnCompleter;
    if (completer != null && !completer.isCompleted) completer.complete();
    unawaited(
      _sendRpcQuiet(rpc, {'type': 'get_state', 'id': rpc.nextId('state')}),
    );
  }

  void _handleRpcLine(
    _StructuredSessionEntry entry,
    _RpcConnection rpc,
    String line,
  ) {
    final trimmed = line.trim();
    if (trimmed.isEmpty || !trimmed.startsWith('{')) return;
    final Object? decoded;
    try {
      decoded = jsonDecode(trimmed);
    } catch (_) {
      return;
    }
    if (decoded is! Map) return;
    final map = decoded.map((k, v) => MapEntry(k.toString(), v));
    final type = map['type']?.toString();
    switch (type) {
      case 'ready':
        if (!rpc.ready.isCompleted && !rpc.closed) rpc.ready.complete();
        return;
      case 'response':
        _handleRpcResponse(entry, rpc, map);
        return;
      case 'prompt_result':
        _handleRpcPromptResult(entry, rpc, map);
        return;
      case 'session_settled':
        final completer = rpc.turnCompleter;
        if (completer != null && !completer.isCompleted) completer.complete();
        unawaited(
          _sendRpcQuiet(rpc, {'type': 'get_state', 'id': rpc.nextId('state')}),
        );
        return;
      case 'agent_end':
      case 'turn_end':
        unawaited(
          _sendRpcQuiet(rpc, {'type': 'get_state', 'id': rpc.nextId('state')}),
        );
        return;
      case 'queue_update':
        final steering = map['steering'] is List
            ? (map['steering'] as List).length
            : 0;
        final followUp = map['followUp'] is List
            ? (map['followUp'] as List).length
            : 0;
        entry.session = entry.session.copyWith(
          hud: _mergeHud(
            entry.session.hud,
            MaidAgentHud(queuedMessages: steering + followUp),
          ),
        );
        _emit(entry.session.id);
        _persistEntrySoon(entry.session.id);
        return;
      case 'config_update':
        final model = _rpcModelId(map['model']);
        final level = map['thinkingLevel']?.toString();
        if (model != null || level != null) {
          entry.session = entry.session.copyWith(
            model: model ?? entry.session.model,
            reasoningEffort: level ?? entry.session.reasoningEffort,
          );
          _emit(entry.session.id);
          _persistEntrySoon(entry.session.id);
        }
        return;
      case 'available_commands_update':
        _setRpcCommands(entry, map['commands']);
        return;
      case 'session_info_update':
        final title = map['title']?.toString().trim();
        if (title != null && title.isNotEmpty && title != entry.session.title) {
          entry.session = entry.session.copyWith(
            title: title,
            updatedAt: DateTime.now(),
          );
          _emit(entry.session.id);
          unawaited(_persistEntryNow(entry.session.id));
        }
        return;
      case 'thinking_level_changed':
        final level =
            map['level']?.toString() ?? map['thinkingLevel']?.toString();
        if (level != null &&
            level.isNotEmpty &&
            level != entry.session.reasoningEffort) {
          entry.session = entry.session.copyWith(reasoningEffort: level);
          _emit(entry.session.id);
          _persistEntrySoon(entry.session.id);
        }
        return;
      case 'model_changed':
        final model = _rpcModelId(map['model']) ?? _rpcModelId(map);
        if (model != null && model != entry.session.model) {
          entry.session = entry.session.copyWith(model: model);
          _emit(entry.session.id);
          _persistEntrySoon(entry.session.id);
        }
        return;
      case 'message_end':
      case 'tool_execution_start':
      case 'tool_execution_update':
      case 'tool_execution_end':
        final delta = entry.decoder.decodeLine(line);
        if (delta.isEmpty) return;
        final filtered = MaidAgentProtocolDelta(
          append: [
            for (final event in delta.append)
              if (!(event.kind == MaidAgentEventKind.message &&
                  event.role == 'user'))
                event,
          ],
          updates: delta.updates,
          providerSessionId: delta.providerSessionId,
          model: delta.model,
          cwd: delta.cwd,
          title: delta.title,
          todos: delta.todos,
          contextUsed: delta.contextUsed,
        );
        MaidAgentProtocolDecoder.applyDelta(entry.timeline, filtered);
        if (entry.timeline.length > 400) {
          entry.timeline.removeRange(0, entry.timeline.length - 400);
        }
        _applyDeltaHud(entry, filtered);
        entry.session = entry.session.copyWith(
          title: (delta.title != null && delta.title!.trim().isNotEmpty)
              ? delta.title!.trim()
              : entry.session.title,
          providerSessionId:
              delta.providerSessionId ?? entry.session.providerSessionId,
          model: delta.model ?? entry.session.model,
          updatedAt: DateTime.now(),
        );
        _emit(entry.session.id);
        _persistEntrySoon(entry.session.id);
        if (type == 'tool_execution_end' &&
            (map['toolName']?.toString().toLowerCase().contains('todo') ??
                false)) {
          unawaited(
            _sendRpcQuiet(rpc, {
              'type': 'get_state',
              'id': rpc.nextId('state'),
            }),
          );
        }
        return;
      default:
        return;
    }
  }

  /// Injects a steering message into the active RPC turn.
  Future<void> steer(String sessionId, String prompt) async {
    final entry = _entries[sessionId];
    final rpc = entry?.rpc;
    if (entry == null ||
        rpc == null ||
        rpc.closed ||
        rpc.activePromptId == null) {
      throw StateError('No active live turn to steer.');
    }
    entry.timeline.add(
      MaidAgentEvent(
        id: 'user-${++_msgSeq}',
        kind: MaidAgentEventKind.message,
        role: 'user',
        text: prompt,
        timestamp: DateTime.now(),
      ),
    );
    _emit(sessionId);
    unawaited(_persistEntryNow(sessionId));
    await rpc.send({'type': 'steer', 'message': prompt});
  }

  void _handleLine(_StructuredSessionEntry entry, String line) {
    final delta = entry.decoder.decodeLine(line);
    if (delta.isEmpty) return;
    MaidAgentProtocolDecoder.applyDelta(entry.timeline, delta);
    if (entry.timeline.length > 400) {
      entry.timeline.removeRange(0, entry.timeline.length - 400);
    }
    _applyDeltaHud(entry, delta);
    entry.session = entry.session.copyWith(
      title: (delta.title != null && delta.title!.trim().isNotEmpty)
          ? delta.title!.trim()
          : entry.session.title,
      providerSessionId:
          delta.providerSessionId ?? entry.session.providerSessionId,
      model: delta.model ?? entry.session.model,
      updatedAt: DateTime.now(),
    );
    _emit(entry.session.id);
    _persistEntrySoon(entry.session.id);
  }

  /// Interrupts an in-flight turn (`SIGINT` on local process, close on SSH).
  Future<void> interrupt(String sessionId) async {
    final entry = _entries[sessionId];
    if (entry == null) return;
    final rpc = entry.rpc;
    if (rpc != null) {
      if (!rpc.closed) {
        entry.interrupted = true;
        if (rpc.activePromptId != null) {
          entry.timeline.add(
            MaidAgentEvent(
              id: 'status-${++_msgSeq}',
              kind: MaidAgentEventKind.status,
              text: 'Interrupted by user.',
              timestamp: DateTime.now(),
            ),
          );
          _emit(sessionId);
          unawaited(_persistEntryNow(sessionId));
          await _sendRpcQuiet(rpc, {
            'type': 'abort',
            'id': rpc.nextId('abort'),
          });
        }
      }
      return;
    }
    entry.interrupted = true;
    final proc = entry.activeProcess;
    if (proc != null) {
      proc.kill(ProcessSignal.sigint);
      Future<void>.delayed(const Duration(seconds: 2), () {
        if (entry.activeProcess == proc) {
          proc.kill(ProcessSignal.sigkill);
        }
      });
    }
    final ssh = entry.activeSsh;
    if (ssh != null) {
      try {
        ssh.close();
      } catch (_) {}
    }
    entry.timeline.add(
      MaidAgentEvent(
        id: 'status-${++_msgSeq}',
        kind: MaidAgentEventKind.status,
        text: 'Interrupted by user.',
        timestamp: DateTime.now(),
      ),
    );
    entry.session = entry.session.copyWith(
      status: MaidAgentStatus.idle,
      updatedAt: DateTime.now(),
    );
    _emit(sessionId);
    unawaited(_persistEntryNow(sessionId));
  }

  Future<void> removeSession(String sessionId) async {
    await interrupt(sessionId);
    final entry = _entries[sessionId];
    final rpc = entry?.rpc;
    if (rpc != null) {
      rpc.closed = true;
      final completer = rpc.turnCompleter;
      if (completer != null && !completer.isCompleted) completer.complete();
      try {
        await rpc.closeHandle();
      } catch (_) {}
    }
    _persistTimers.remove(sessionId)?.cancel();
    _entries.remove(sessionId);
    final pending = _writes.remove(sessionId);
    if (pending != null) await pending;
    await store.delete(sessionId);
    _emit(sessionId);
  }

  /// Waits for every pending conversation write to land, so callers that need
  /// history on disk before leaving (tests, lifecycle hooks) can await it.
  Future<void> flush() async {
    for (final timer in _persistTimers.values) {
      timer.cancel();
    }
    _persistTimers.clear();
    for (final id in _entries.keys.toList()) {
      await _persistEntryNow(id);
    }
    await Future.wait(_writes.values.toList());
  }

  void dispose() {
    for (final timer in _persistTimers.values) {
      timer.cancel();
    }
    _persistTimers.clear();
    for (final entry in _entries.values) {
      entry.interrupted = true;
      final rpc = entry.rpc;
      if (rpc != null) {
        rpc.closed = true;
        final completer = rpc.turnCompleter;
        if (completer != null && !completer.isCompleted) completer.complete();
        unawaited(rpc.closeHandle().catchError((_) {}));
      }
      entry.activeProcess?.kill(ProcessSignal.sigterm);
      try {
        entry.activeSsh?.close();
      } catch (_) {}
    }
    for (final id in _entries.keys.toList()) {
      unawaited(_persistEntryNow(id));
    }
    _entries.clear();
    _changes.close();
  }
}

String _shellQuote(String value) => "'${value.replaceAll("'", "'\\''")}'";

void _applyDeltaHud(
  _StructuredSessionEntry entry,
  MaidAgentProtocolDelta delta,
) {
  if (delta.todos == null && delta.contextUsed == null) return;
  final previous = entry.session.hud;
  final next = MaidAgentHud(
    contextUsed: delta.contextUsed ?? previous?.contextUsed,
    contextWindow: previous?.contextWindow,
    contextRatio: previous?.contextRatio,
    todos: delta.todos ?? previous?.todos ?? const [],
    queuedMessages: previous?.queuedMessages,
    tokensPerSecond: previous?.tokensPerSecond,
  );
  entry.session = entry.session.copyWith(hud: next);
}

MaidAgentHud? _hudFromRpcState(Map<String, dynamic> state) {
  final normalized = <String, dynamic>{};
  final contextUsage = state['contextUsage'];
  if (contextUsage is Map) {
    normalized['context_used'] =
        contextUsage['tokens'] ??
        contextUsage['used'] ??
        contextUsage['contextTokens'];
    normalized['context_window'] =
        contextUsage['contextWindow'] ??
        contextUsage['window'] ??
        contextUsage['size'];
  } else if (contextUsage is num) {
    normalized['context_used'] = contextUsage;
  }
  final model = state['model'];
  if (model is Map && normalized['context_window'] == null) {
    normalized['context_window'] = model['contextWindow'];
  }
  final todoPhases = state['todoPhases'];
  if (todoPhases is List) normalized['todos'] = todoPhases;
  if (state['queuedMessageCount'] != null) {
    normalized['queued_messages'] = state['queuedMessageCount'];
  }
  if (state['tokensPerSecond'] != null) {
    normalized['tokens_per_second'] = state['tokensPerSecond'];
  }
  final hud = MaidAgentHud.fromJson(normalized);
  return hud.hasAnything ? hud : null;
}

MaidAgentHud _mergeHud(MaidAgentHud? previous, MaidAgentHud update) {
  return MaidAgentHud(
    contextUsed: update.contextUsed ?? previous?.contextUsed,
    contextWindow: update.contextWindow ?? previous?.contextWindow,
    contextRatio: update.contextRatio ?? previous?.contextRatio,
    todos: update.todos.isNotEmpty
        ? update.todos
        : (previous?.todos ?? const []),
    queuedMessages: update.queuedMessages ?? previous?.queuedMessages,
    tokensPerSecond: update.tokensPerSecond ?? previous?.tokensPerSecond,
  );
}

String _dirBasename(String path) {
  final trimmed = path.endsWith('/') && path.length > 1
      ? path.substring(0, path.length - 1)
      : path;
  final slash = trimmed.lastIndexOf('/');
  return slash >= 0 ? trimmed.substring(slash + 1) : trimmed;
}

String _randomToken() {
  final random = Random();
  const alphabet = 'abcdefghijklmnopqrstuvwxyz0123456789';
  return List.generate(
    6,
    (_) => alphabet[random.nextInt(alphabet.length)],
  ).join();
}
