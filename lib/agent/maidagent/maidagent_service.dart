import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/maidcafe_session_registry.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_repository.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';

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

const _psMarker = '__MAIDAGENT_PS__';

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

/// Discovers coding-agent sessions and drives them across this device, SSH and
/// the MaidCafe daemon's `maidagent` module.
class MaidAgentService {
  MaidAgentService({
    required this.manager,
    required this.repository,
    required this.registry,
  });

  final SshConnectionManager manager;
  final ServerRepository repository;
  final MaidCafeSessionRegistry registry;

  final Map<int, Server> _retained = {};
  final Map<int, (MaidCafeStreamSession, MaidAgentDaemonClient)> _clients = {};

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

  Future<MaidAgentDaemonClient?> _daemonClientFor(Server server) async {
    if (!server.hasMaidCafeTerminalRoute) return null;
    final session = await registry.sessionFor(server);
    if (session == null) return null;
    final cached = _clients[server.id];
    if (cached != null && identical(cached.$1, session)) return cached.$2;
    cached?.$2.close();
    final client = MaidAgentDaemonClient(session);
    _clients[server.id] = (session, client);
    return client;
  }

  /// Scans this device and every server that has a live route.
  Future<MaidAgentScanResult> scan(List<Server> servers) async {
    retainServers(servers);
    final sessions = <MaidAgentSession>[];
    final errors = <String, String>{};

    if (!kIsWeb) {
      try {
        sessions.addAll(await _scanLocal());
      } catch (error) {
        errors['This device'] = '$error';
      }
    }

    for (final server in servers) {
      if (server.connectionType == ServerConnectionType.serial.name) continue;
      var handled = false;
      var daemonDisabled = false;
      final client = await _daemonClientFor(server);
      if (client != null) {
        try {
          if (await client.probe()) {
            sessions.addAll(
              await client.sessions(serverId: server.id, hostName: server.name),
            );
            handled = true;
          } else {
            daemonDisabled = true;
          }
        } catch (error) {
          // Fall through to SSH; the daemon may be older, disabled, or down.
          if (manager.clientFor(server.id) == null) {
            errors[server.name] = '$error';
          }
        }
      }
      if (!handled && daemonDisabled && manager.clientFor(server.id) == null) {
        errors[server.name] = 'agentHostDaemonDisabled'.tr();
      }
      if (handled) continue;
      final ssh = manager.clientFor(server.id);
      if (ssh != null) {
        try {
          sessions.addAll(await _scanOverSsh(server, ssh));
        } catch (error) {
          errors[server.name] = '$error';
        }
      }
    }

    sessions.sort((a, b) {
      final left = a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final right = b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final byTime = right.compareTo(left);
      return byTime != 0 ? byTime : a.title.compareTo(b.title);
    });
    return MaidAgentScanResult(sessions: sessions, hostErrors: errors);
  }

  Future<List<MaidAgentSession>> _scanLocal() async {
    final results = await Future.wait([
      _runLocal('tmux', ['list-panes', '-a', '-F', maidAgentTmuxPaneFormat]),
      _runLocal('ps', ['-axo', 'pid=,ppid=,comm=,args=']),
    ]);
    var tmuxOut = results[0].$1;
    // An older tmux rejects the extended format outright; retry the legacy
    // one so discovery survives, just without status inference.
    if (results[0].$2 != 0 && tmuxOut.trim().isEmpty) {
      tmuxOut = (await _runLocal('tmux', [
        'list-panes',
        '-a',
        '-F',
        maidAgentTmuxPaneLegacyFormat,
      ])).$1;
    }
    final psOut = results[1].$1;
    return buildMaidAgentSessionsFromHost(
      tmuxOutput: tmuxOut,
      psOutput: psOut,
      source: MaidAgentSource.local,
      hostKey: 'local',
      hostName: 'This device',
    );
  }

  Future<List<MaidAgentSession>> _scanOverSsh(
    Server server,
    SSHClient client,
  ) async {
    final format = maidAgentTmuxPaneFormat.replaceAll("'", "'\\''");
    final legacyFormat = maidAgentTmuxPaneLegacyFormat.replaceAll("'", "'\\''");
    final script =
        'if command -v tmux >/dev/null 2>&1; then '
        "tmux list-panes -a -F '$format' 2>/dev/null "
        "|| tmux list-panes -a -F '$legacyFormat' 2>/dev/null || true; fi; "
        'echo $_psMarker; '
        'ps -axo pid=,ppid=,comm=,args= 2>/dev/null || true';
    final result = await _runSsh(client, script);
    final output = result.stdout;
    final marker = output.indexOf(_psMarker);
    final tmuxOut = marker < 0 ? output : output.substring(0, marker);
    final psOut = marker < 0
        ? ''
        : output.substring(marker + _psMarker.length).trimLeft();
    return buildMaidAgentSessionsFromHost(
      tmuxOutput: tmuxOut,
      psOutput: psOut,
      source: MaidAgentSource.ssh,
      hostKey: 'server-${server.id}',
      hostName: server.name,
      serverId: server.id,
    );
  }

  Future<MaidAgentEventPage> daemonEvents(
    MaidAgentSession session, {
    int since = 0,
    Duration wait = Duration.zero,
  }) async {
    final server = await _serverFor(session);
    final client = await _daemonClientFor(server);
    if (client == null) {
      throw const MaidAgentUnavailableException(
        'This host has no reachable MaidCafe daemon.',
      );
    }
    return client.events(session.remoteId, since: since, wait: wait);
  }

  /// Captures the raw terminal snapshot for an SSH or local tmux session.
  Future<String?> captureTerminal(MaidAgentSession session) async {
    final pane = session.tmuxPane;
    if (pane == null || pane.isEmpty) return null;
    final command =
        'tmux capture-pane -p -e -J -S -400 -t ${_shellQuote(pane)} 2>/dev/null';
    switch (session.source) {
      case MaidAgentSource.daemon:
        return null;
      case MaidAgentSource.local:
        final result = await _runLocal('sh', ['-c', command]);
        return result.$1;
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException(
            'Connect to this server to read its agent session.',
          );
        }
        return (await _runSsh(client, command)).stdout;
    }
  }

  Future<void> sendInput(
    MaidAgentSession session,
    String text, {
    bool submit = true,
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      await client.sendInput(session.remoteId, text, submit: submit);
      return;
    }
    final pane = session.tmuxPane;
    if (pane == null) {
      throw const MaidAgentUnavailableException(
        'This session is not attached to a tmux pane, so it cannot receive input.',
      );
    }
    final buffer = 'maidagent-${_randomToken()}';
    if (text.isNotEmpty) {
      await _runTmuxWithStdin(session, [
        'load-buffer',
        '-b',
        buffer,
        '-',
      ], text);
      await _runTmux(session, ['paste-buffer', '-b', buffer, '-t', pane, '-d']);
    }
    if (submit) {
      await _runTmux(session, ['send-keys', '-t', pane, 'Enter']);
    }
  }

  Future<void> sendKeys(MaidAgentSession session, List<String> keys) async {
    if (keys.isEmpty) return;
    for (final key in keys) {
      if (!_allowedKeys.contains(key)) {
        throw ArgumentError('Key "$key" is not allowed.');
      }
    }
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      await client.sendKeys(session.remoteId, keys);
      return;
    }
    final pane = session.tmuxPane;
    if (pane == null) {
      throw const MaidAgentUnavailableException('Session is not interactive.');
    }
    await _runTmux(session, ['send-keys', '-t', pane, ...keys]);
  }

  Future<String> start({
    required int? serverId,
    required MaidAgentKind kind,
    required String cwd,
    String? title,
    String? worktreeBranch,
  }) async {
    var effectiveCwd = cwd.trim();
    final branch = worktreeBranch?.trim();
    if (branch != null && branch.isNotEmpty) {
      effectiveCwd = await createWorktree(
        serverId: serverId,
        repoPath: effectiveCwd,
        branchName: branch,
      );
    }
    final definition = maidAgentDefinition(kind);
    if (serverId != null) {
      final server = await repository.serverById(serverId);
      if (server == null) {
        throw const MaidAgentUnavailableException(
          'The server no longer exists.',
        );
      }
      final client = await _daemonClientFor(server);
      if (client != null) {
        try {
          if (await client.probe()) {
            await client.start(
              kind: kind,
              cwd: effectiveCwd,
              serverId: server.id,
              hostName: server.name,
              title: title,
            );
            return effectiveCwd;
          }
        } catch (_) {
          // Fall through to SSH.
        }
      }
      final ssh = manager.clientFor(server.id);
      if (ssh == null) {
        throw const MaidAgentUnavailableException(
          'Connect to this server or enable the MaidCafe agent module.',
        );
      }
      await _startTmuxOverSsh(ssh, definition, effectiveCwd);
      return effectiveCwd;
    }
    if (kIsWeb) {
      throw const MaidAgentUnavailableException(
        'Local agent processes are unavailable in a browser build.',
      );
    }
    await _startTmuxLocal(definition, effectiveCwd);
    return effectiveCwd;
  }

  /// Creates an isolated Git worktree for a coding agent (Paseo-style
  /// parallel-task isolation) and returns its absolute path.
  Future<String> createWorktree({
    required int? serverId,
    required String repoPath,
    required String branchName,
    String? worktreePath,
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
    final target = worktreePath?.trim().isNotEmpty == true
        ? worktreePath!.trim()
        : '$parent/$repoName-wt-${slug.isEmpty ? _randomToken() : slug}';

    final cmd =
        'git -C ${_shellQuote(trimmedRepo)} worktree add -b ${_shellQuote(cleanBranch)} ${_shellQuote(target)} '
        '|| git -C ${_shellQuote(trimmedRepo)} worktree add ${_shellQuote(target)} ${_shellQuote(cleanBranch)}';
    if (serverId == null) {
      if (kIsWeb) {
        throw const MaidAgentUnavailableException(
          'Local git worktrees are unavailable in a browser build.',
        );
      }
      final result = await _runLocal('sh', ['-c', cmd]);
      if (result.$2 != 0) {
        final msg = result.$3.trim().isEmpty
            ? 'Could not create git worktree.'
            : result.$3.trim();
        throw StateError(msg);
      }
      return target;
    }
    final ssh = manager.clientFor(serverId);
    if (ssh == null) {
      throw const MaidAgentUnavailableException(
        'Connect over SSH to create a git worktree on this host.',
      );
    }
    final result = await _runSsh(ssh, cmd);
    if (result.exitCode != 0) {
      final msg = result.stderr.trim().isEmpty
          ? 'Could not create git worktree.'
          : result.stderr.trim();
      throw StateError(msg);
    }
    return target;
  }

  /// Reads the Git repository status (branch, ahead/behind, worktree flag,
  /// changed files with +/- counts) for [session]'s working directory.
  Future<MaidAgentGitStatus> gitStatus(MaidAgentSession session) async {
    final cwd = session.cwd?.trim();
    if (cwd == null || cwd.isEmpty) {
      return const MaidAgentGitStatus.notRepo();
    }
    const separator = '---MAIDAGENT-GIT-SEP---';
    final script =
        'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
        'git rev-parse --is-inside-work-tree 2>/dev/null || exit 3; '
        'printf "\\n$separator\\n"; '
        'git rev-parse --git-dir --git-common-dir 2>/dev/null; '
        'printf "\\n$separator\\n"; '
        'git status --porcelain=v1 -b 2>/dev/null; '
        'printf "\\n$separator\\n"; '
        '(git diff --numstat HEAD 2>/dev/null || git diff --numstat 2>/dev/null)';

    final (stdout, exitCode) = await _runSessionShell(session, script);
    if (exitCode == -1) {
      return const MaidAgentGitStatus.unavailable(
        'Connect over SSH to inspect git changes on this host.',
      );
    }
    if (exitCode != 0) {
      return const MaidAgentGitStatus.notRepo();
    }
    final parts = stdout.split(separator);
    if (parts.length < 4) return const MaidAgentGitStatus.notRepo();
    if (parts[0].trim() != 'true') return const MaidAgentGitStatus.notRepo();
    final dirLines = const LineSplitter()
        .convert(parts[1].trim())
        .where((l) => l.isNotEmpty)
        .toList();
    final isWorktree =
        dirLines.length >= 2 && dirLines[0].trim() != dirLines[1].trim();
    return parseMaidAgentGitStatus(
      porcelain: parts[2].trimLeft(),
      numstat: parts[3].trimLeft(),
      isWorktree: isWorktree,
    );
  }

  /// Reads the unified diff for [session]'s working directory (or one [path]).
  Future<String> gitDiff(
    MaidAgentSession session, {
    String? path,
    bool untracked = false,
  }) async {
    final cwd = session.cwd?.trim();
    if (cwd == null || cwd.isEmpty) return '';
    final cleanPath = path == null ? null : _safeRelative(path);
    final String script;
    if (untracked && cleanPath != null) {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          'git diff --no-index -- /dev/null ${_shellQuote(cleanPath)} 2>/dev/null '
          '| head -c 262144; true';
    } else if (cleanPath != null) {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          '(git diff HEAD -- ${_shellQuote(cleanPath)} 2>/dev/null '
          '|| git diff -- ${_shellQuote(cleanPath)} 2>/dev/null) '
          '| head -c 524288';
    } else {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          '(git diff HEAD 2>/dev/null || git diff 2>/dev/null) '
          '| head -c 524288';
    }
    final (stdout, exitCode) = await _runSessionShell(session, script);
    if (exitCode == -1) return '';
    return stdout;
  }

  /// Runs a read-only shell command for [session] over local `sh` or SSH.
  /// Returns `('', -1)` when no shell transport is available (e.g. daemon-only
  /// without an active SSH connection, or local on web).
  Future<(String, int)> _runSessionShell(
    MaidAgentSession session,
    String script,
  ) async {
    if (session.source == MaidAgentSource.local) {
      if (kIsWeb) return ('', -1);
      final result = await _runLocal('sh', ['-c', script]);
      return (result.$1, result.$2);
    }
    final serverId = session.serverId;
    if (serverId == null) return ('', -1);
    final ssh = manager.clientFor(serverId);
    if (ssh == null) return ('', -1);
    final result = await _runSsh(ssh, script);
    return (result.stdout, result.exitCode);
  }

  Future<void> _startTmuxLocal(
    MaidAgentDefinition definition,
    String cwd,
  ) async {
    if (!cwd.startsWith('/')) {
      throw ArgumentError('Working directory must be an absolute path.');
    }
    final check = await _runLocal('sh', ['-c', 'test -d ${_shellQuote(cwd)}']);
    if (check.$2 != 0) {
      throw StateError('Working directory "$cwd" does not exist.');
    }
    String? binary;
    for (final candidate in definition.binaries) {
      final result = await _runLocal('sh', [
        '-c',
        'command -v ${_shellQuote(candidate)}',
      ]);
      final path = result.$1.trim();
      if (result.$2 == 0 && path.isNotEmpty) {
        binary = path;
        break;
      }
    }
    if (binary == null) {
      throw StateError(
        'None of ${definition.binaries.join(', ')} is installed on this device.',
      );
    }
    final name = 'maidagent-${definition.id}-${_randomToken()}';
    final result = await _runLocal('tmux', [
      'new-session',
      '-d',
      '-s',
      name,
      '-c',
      cwd,
      '-e',
      'MAIDAGENT=1',
      _shellQuote(binary),
    ]);
    if (result.$2 != 0) {
      throw StateError(
        result.$3.trim().isEmpty
            ? 'Could not start ${definition.name}.'
            : result.$3.trim(),
      );
    }
  }

  Future<void> _startTmuxOverSsh(
    SSHClient client,
    MaidAgentDefinition definition,
    String cwd,
  ) async {
    if (!cwd.startsWith('/')) {
      throw ArgumentError('Working directory must be an absolute path.');
    }
    final check = await _runSsh(client, 'test -d ${_shellQuote(cwd)}');
    if (check.exitCode != 0) {
      throw StateError('Working directory "$cwd" does not exist.');
    }
    String? binary;
    for (final candidate in definition.binaries) {
      final result = await _runSsh(
        client,
        'command -v ${_shellQuote(candidate)}',
      );
      final path = result.stdout.trim();
      if (result.exitCode == 0 && path.isNotEmpty) {
        binary = path;
        break;
      }
    }
    if (binary == null) {
      throw StateError(
        'None of ${definition.binaries.join(', ')} is installed on this host.',
      );
    }
    final name = 'maidagent-${definition.id}-${_randomToken()}';
    final command =
        'tmux new-session -d -s ${_shellQuote(name)} -c ${_shellQuote(cwd)} '
        '-e MAIDAGENT=1 ${_shellQuote(binary)}';
    final result = await _runSsh(client, command);
    if (result.exitCode != 0) {
      final message = result.stderr.trim().isEmpty
          ? 'Could not start ${definition.name}.'
          : result.stderr.trim();
      throw StateError(message);
    }
  }

  Future<void> delete(MaidAgentSession session) async {
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      await client.delete(session.remoteId);
      return;
    }
    final tmux = session.tmuxSession;
    if (!session.managed || tmux == null) {
      throw const MaidAgentUnavailableException(
        'Only agent sessions started by maidagent can be closed.',
      );
    }
    switch (session.source) {
      case MaidAgentSource.local:
        final result = await _runLocal('tmux', [
          'kill-session',
          '-t',
          '=$tmux',
        ]);
        if (result.$2 != 0) {
          throw StateError(result.$3.trim());
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux kill-session -t ${_shellQuote('=$tmux')}',
        );
        if (result.exitCode != 0) {
          throw StateError(result.stderr.trim());
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<List<MaidAgentFileEntry>> complete(
    MaidAgentSession session,
    String prefix,
  ) async {
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      return client.complete(session.remoteId, prefix);
    }
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) return const [];
    final script = _completeScript(cwd, prefix);
    final String output;
    if (session.source == MaidAgentSource.local) {
      output = (await _runLocal('sh', ['-c', script])).$1;
    } else {
      final server = await _serverFor(session);
      final client = manager.clientFor(server.id);
      if (client == null) {
        throw const MaidAgentUnavailableException('Server is not connected.');
      }
      output = (await _runSsh(client, script)).stdout;
    }
    final entries = <MaidAgentFileEntry>[];
    for (final line in const LineSplitter().convert(output)) {
      final tab = line.indexOf('\t');
      if (tab < 0) continue;
      final type = line.substring(0, tab);
      final path = line.substring(tab + 1);
      if (path.isEmpty) continue;
      final slash = path.lastIndexOf('/');
      entries.add(
        MaidAgentFileEntry(
          path: path,
          name: slash < 0 ? path : path.substring(slash + 1),
          isDir: type == 'd',
        ),
      );
      if (entries.length >= 50) break;
    }
    entries.sort((a, b) {
      if (a.isDir != b.isDir) return a.isDir ? -1 : 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });
    return entries;
  }

  String _completeScript(String cwd, String query) {
    var cleaned = query.trim();
    if (cleaned.startsWith('./')) cleaned = cleaned.substring(2);
    String dir;
    String base;
    if (cleaned.isEmpty || cleaned.endsWith('/')) {
      dir = cleaned.endsWith('/')
          ? cleaned.substring(0, cleaned.length - 1)
          : '';
      base = '';
    } else {
      final slash = cleaned.lastIndexOf('/');
      dir = slash < 0 ? '' : cleaned.substring(0, slash);
      base = slash < 0 ? cleaned : cleaned.substring(slash + 1);
    }
    if (dir.startsWith('/') || dir.split('/').contains('..')) {
      throw ArgumentError('Path must stay inside the session directory.');
    }
    final dirArg = dir.isEmpty ? '.' : dir;
    return 'cd ${_shellQuote(cwd)} || exit 1\n'
        'd=${_shellQuote(dirArg)}\n'
        'for f in "\$d"/${_shellQuote(base)}* "\$d"/${_shellQuote(base)}.*; do\n'
        '  [ -e "\$f" ] || continue\n'
        '  name="\${f#./}"\n'
        '  [ "\$name" = "." ] && continue\n'
        '  [ "\$name" = ".." ] && continue\n'
        '  if [ -d "\$f" ]; then printf \'d\\t%s\\n\' "\$name"; '
        'else printf \'f\\t%s\\n\' "\$name"; fi\n'
        'done';
  }

  Future<MaidAgentFilePreview> preview(
    MaidAgentSession session,
    String path,
  ) async {
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      return client.preview(session.remoteId, path);
    }
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw const MaidAgentUnavailableException(
        'Session has no working directory.',
      );
    }
    final safe = _safeRelative(path);
    const maxPreview = 2 << 20;
    if (session.source == MaidAgentSource.local) {
      final file = File('$cwd/$safe');
      if (!await file.exists()) {
        throw StateError('File not found: $path');
      }
      final stat = await file.stat();
      if (stat.type == FileSystemEntityType.directory) {
        throw StateError('Path is a directory.');
      }
      final bytes = await _readHead(file, maxPreview);
      return await _buildPreview(
        path: safe,
        name: safe.split('/').last,
        size: stat.size,
        bytes: bytes,
        truncated: stat.size > bytes.length,
      );
    }
    final server = await _serverFor(session);
    final client = manager.clientFor(server.id);
    if (client == null) {
      throw const MaidAgentUnavailableException('Server is not connected.');
    }
    final sftp = await client.sftp();
    try {
      final remote = '$cwd/$safe';
      final stat = await sftp.stat(remote);
      if (stat.isDirectory) {
        throw StateError('Path is a directory.');
      }
      final file = await sftp.open(remote, mode: SftpFileOpenMode.read);
      Uint8List bytes;
      try {
        if ((stat.size ?? 0) <= maxPreview) {
          bytes = Uint8List.fromList(await file.readBytes());
        } else {
          final builder = BytesBuilder(copy: false);
          await for (final chunk in file.read(length: maxPreview)) {
            builder.add(chunk);
            if (builder.length >= maxPreview) break;
          }
          bytes = builder.takeBytes();
        }
      } finally {
        await file.close();
      }
      return await _buildPreview(
        path: safe,
        name: safe.split('/').last,
        size: stat.size ?? bytes.length,
        bytes: bytes,
        truncated: (stat.size ?? 0) > bytes.length,
      );
    } finally {
      await sftp.close();
    }
  }

  Future<MaidAgentFilePreview> _buildPreview({
    required String path,
    required String name,
    required int size,
    required Uint8List bytes,
    required bool truncated,
  }) async {
    final mime = _imageMimeFor(name, bytes);
    if (mime != null) {
      return MaidAgentFilePreview(
        path: path,
        name: name,
        size: size,
        kind: 'image',
        mimeType: mime,
        bytes: bytes,
        truncated: truncated,
      );
    }
    final looksText = !bytes.contains(0) && _isUtf8(bytes);
    if (looksText) {
      return MaidAgentFilePreview(
        path: path,
        name: name,
        size: size,
        kind: 'text',
        text: utf8.decode(bytes, allowMalformed: true),
        truncated: truncated,
      );
    }
    return MaidAgentFilePreview(
      path: path,
      name: name,
      size: size,
      kind: 'binary',
      truncated: truncated,
    );
  }

  Future<String> upload(
    MaidAgentSession session,
    String name,
    Uint8List bytes, {
    String dir = '',
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      final server = await _serverFor(session);
      final client = await _daemonClientFor(server);
      if (client == null) {
        throw const MaidAgentUnavailableException('Daemon route unavailable.');
      }
      return client.upload(session.remoteId, name, bytes, dir: dir);
    }
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw const MaidAgentUnavailableException(
        'Session has no working directory.',
      );
    }
    final cleanName = _plainName(name);
    final safeDir = dir.isEmpty ? '' : _safeRelative(dir);
    if (session.source == MaidAgentSource.local) {
      final directory = Directory(safeDir.isEmpty ? cwd : '$cwd/$safeDir');
      if (!await directory.exists()) {
        throw StateError('Upload directory does not exist.');
      }
      final dest = await _uniqueLocalFile(directory.path, cleanName);
      await File(dest).writeAsBytes(bytes, flush: true);
      final prefix = cwd.endsWith('/') ? cwd : '$cwd/';
      return dest.startsWith(prefix)
          ? dest.substring(prefix.length).replaceAll(r'\', '/')
          : dest;
    }
    final server = await _serverFor(session);
    final client = manager.clientFor(server.id);
    if (client == null) {
      throw const MaidAgentUnavailableException('Server is not connected.');
    }
    final sftp = await client.sftp();
    try {
      final directory = safeDir.isEmpty ? cwd : '$cwd/$safeDir';
      final dest = await _uniqueRemotePath(sftp, directory, cleanName);
      final file = await sftp.open(
        dest,
        mode:
            SftpFileOpenMode.write |
            SftpFileOpenMode.create |
            SftpFileOpenMode.truncate,
      );
      try {
        await file.writeBytes(bytes);
      } finally {
        await file.close();
      }
      final prefix = cwd.endsWith('/') ? cwd : '$cwd/';
      return dest.startsWith(prefix) ? dest.substring(prefix.length) : dest;
    } finally {
      await sftp.close();
    }
  }

  Future<void> _runTmux(MaidAgentSession session, List<String> args) async {
    switch (session.source) {
      case MaidAgentSource.local:
        final result = await _runLocal('tmux', args);
        if (result.$2 != 0) {
          throw StateError(
            result.$3.trim().isEmpty ? 'tmux failed.' : result.$3.trim(),
          );
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux ${args.map(_shellQuote).join(' ')}',
        );
        if (result.exitCode != 0) {
          throw StateError(
            result.stderr.trim().isEmpty
                ? 'tmux failed.'
                : result.stderr.trim(),
          );
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<void> _runTmuxWithStdin(
    MaidAgentSession session,
    List<String> args,
    String stdin,
  ) async {
    switch (session.source) {
      case MaidAgentSource.local:
        final process = await Process.start('tmux', args);
        final stdoutFuture = process.stdout.drain<void>();
        process.stdin.add(utf8.encode(stdin));
        await process.stdin.close();
        final stderr = await utf8.decoder.bind(process.stderr).join();
        final code = await process.exitCode;
        await stdoutFuture;
        if (code != 0) {
          throw StateError(
            stderr.trim().isEmpty ? 'tmux failed.' : stderr.trim(),
          );
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux ${args.map(_shellQuote).join(' ')}',
          stdin: stdin,
        );
        if (result.exitCode != 0) {
          throw StateError(
            result.stderr.trim().isEmpty
                ? 'tmux failed.'
                : result.stderr.trim(),
          );
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<Server> _serverFor(MaidAgentSession session) async {
    final id = session.serverId;
    if (id == null) {
      throw const MaidAgentUnavailableException(
        'This session is on the local device, not a server.',
      );
    }
    final server = await repository.serverById(id);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    return server;
  }
}

Future<(String, int, String)> _runLocal(
  String executable,
  List<String> args,
) async {
  try {
    final result = await Process.run(
      executable,
      args,
      stdoutEncoding: utf8,
      stderrEncoding: utf8,
    );
    return (
      result.stdout?.toString() ?? '',
      result.exitCode,
      result.stderr?.toString() ?? '',
    );
  } on ProcessException catch (error) {
    return ('', 127, error.message);
  }
}

class _SshResult {
  const _SshResult(this.stdout, this.stderr, this.exitCode);
  final String stdout;
  final String stderr;
  final int exitCode;
}

Future<_SshResult> _runSsh(
  SSHClient client,
  String command, {
  String? stdin,
}) async {
  final session = await client.execute(command);
  if (stdin != null) {
    session.stdin.add(Uint8List.fromList(utf8.encode(stdin)));
  }
  await session.stdin.close();
  final stdoutFuture = utf8.decoder.bind(session.stdout).join();
  final stderrFuture = utf8.decoder.bind(session.stderr).join();
  await session.done;
  return _SshResult(
    await stdoutFuture,
    await stderrFuture,
    session.exitCode ?? 0,
  );
}

String _safeRelative(String path) {
  var cleaned = path.trim().replaceAll(r'\', '/');
  while (cleaned.startsWith('./')) {
    cleaned = cleaned.substring(2);
  }
  if (cleaned.startsWith('/') || cleaned.split('/').contains('..')) {
    throw ArgumentError('Path must stay inside the session directory.');
  }
  return cleaned;
}

String _plainName(String name) {
  final trimmed = name.trim();
  if (trimmed.isEmpty || trimmed.contains('/') || trimmed.contains(r'\')) {
    throw ArgumentError('A plain file name is required.');
  }
  return trimmed;
}

bool _isUtf8(Uint8List bytes) {
  try {
    utf8.decode(bytes);
    return true;
  } on FormatException {
    return false;
  }
}

String? _imageMimeFor(String name, Uint8List bytes) {
  if (bytes.length >= 8 &&
      bytes[0] == 0x89 &&
      bytes[1] == 0x50 &&
      bytes[2] == 0x4E &&
      bytes[3] == 0x47) {
    return 'image/png';
  }
  if (bytes.length >= 3 &&
      bytes[0] == 0xFF &&
      bytes[1] == 0xD8 &&
      bytes[2] == 0xFF) {
    return 'image/jpeg';
  }
  if (bytes.length >= 6 &&
      bytes[0] == 0x47 &&
      bytes[1] == 0x49 &&
      bytes[2] == 0x46) {
    return 'image/gif';
  }
  if (bytes.length >= 12 &&
      String.fromCharCodes(bytes.sublist(0, 4)) == 'RIFF' &&
      String.fromCharCodes(bytes.sublist(8, 12)) == 'WEBP') {
    return 'image/webp';
  }
  final lower = name.toLowerCase();
  if (lower.endsWith('.png')) return 'image/png';
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
  if (lower.endsWith('.gif')) return 'image/gif';
  if (lower.endsWith('.webp')) return 'image/webp';
  return null;
}

Future<Uint8List> _readHead(File file, int limit) async {
  final handle = await file.open();
  try {
    final bytes = await handle.read(limit);
    return Uint8List.fromList(bytes);
  } finally {
    await handle.close();
  }
}

Future<String> _uniqueLocalFile(String directory, String name) async {
  final dot = name.lastIndexOf('.');
  final stem = dot > 0 ? name.substring(0, dot) : name;
  final ext = dot > 0 ? name.substring(dot) : '';
  for (var i = 0; i < 100; i++) {
    final candidate = i == 0 ? name : '$stem-$i$ext';
    final path = '$directory/$candidate';
    if (!await File(path).exists()) return path;
  }
  return '$directory/$stem-${_randomToken()}$ext';
}

Future<String> _uniqueRemotePath(
  SftpClient sftp,
  String directory,
  String name,
) async {
  final dot = name.lastIndexOf('.');
  final stem = dot > 0 ? name.substring(0, dot) : name;
  final ext = dot > 0 ? name.substring(dot) : '';
  for (var i = 0; i < 100; i++) {
    final candidate = i == 0 ? name : '$stem-$i$ext';
    final path = '$directory/$candidate';
    try {
      await sftp.stat(path);
    } catch (_) {
      return path;
    }
  }
  return '$directory/$stem-${_randomToken()}$ext';
}
