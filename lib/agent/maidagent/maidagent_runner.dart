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
    return entry.session;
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
    if (entry.activeProcess != null || entry.activeSsh != null) {
      throw StateError('A turn is already running in this session.');
    }
    // Messaging a session — created here or resumed from discovery — makes it
    // part of app history from now on.
    entry.persist = true;
    final cwd = entry.session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw StateError('Session has no working directory.');
    }

    final invocation = buildStructuredTurnCommand(
      kind: entry.session.kind,
      binary: binary,
      prompt: prompt,
      cwd: cwd,
      providerSessionId:
          entry.session.providerSessionId ?? entry.decoder.providerSessionId,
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
      if (entry.session.source == MaidAgentSource.local) {
        if (kIsWeb) {
          throw UnsupportedError(
            'Local CLI execution is unavailable in a browser build.',
          );
        }
        final proc = await Process.start(
          invocation.binary,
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
            '${pathExport}cd ${_shellQuote(cwd)} && ${_shellQuote(invocation.binary)} '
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
      if (!entry.interrupted && exitCode != 0) {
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

  void _handleLine(_StructuredSessionEntry entry, String line) {
    final delta = entry.decoder.decodeLine(line);
    if (delta.isEmpty) return;
    MaidAgentProtocolDecoder.applyDelta(entry.timeline, delta);
    if (entry.timeline.length > 400) {
      entry.timeline.removeRange(0, entry.timeline.length - 400);
    }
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
