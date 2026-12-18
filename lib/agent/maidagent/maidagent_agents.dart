import 'dart:convert';

import 'maidagent_models.dart';

/// One coding-agent CLI the module knows how to recognise.
class MaidAgentDefinition {
  const MaidAgentDefinition({
    required this.kind,
    required this.id,
    required this.name,
    required this.binaries,
    this.argHints = const [],
    this.supportsImages = false,
  });

  final MaidAgentKind kind;
  final String id;
  final String name;
  final List<String> binaries;
  final List<String> argHints;
  final bool supportsImages;
}

const maidAgentDefinitions = [
  MaidAgentDefinition(
    kind: MaidAgentKind.codex,
    id: 'codex',
    name: 'Codex',
    binaries: ['codex'],
    argHints: ['@openai/codex'],
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.claude,
    id: 'claude',
    name: 'Claude Code',
    binaries: ['claude', 'claude-code'],
    argHints: ['claude-code', '@anthropic-ai/claude'],
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.antigravity,
    id: 'antigravity',
    name: 'Antigravity',
    binaries: ['antigravity', 'antigravity-cli'],
    argHints: ['antigravity'],
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.opencode,
    id: 'opencode',
    name: 'OpenCode',
    binaries: ['opencode'],
    argHints: ['opencode-ai', 'opencode'],
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.pi,
    id: 'pi',
    name: 'Pi',
    binaries: ['pi', 'pi-coding-agent'],
    argHints: ['pi-coding-agent', '@mariozechner/pi'],
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.omp,
    id: 'omp',
    name: 'Oh My Pi',
    binaries: ['omp', 'oh-my-pi'],
    argHints: ['oh-my-pi', '@oh-my-pi', '/omp/'],
    supportsImages: true,
  ),
];

const _unknownDefinition = MaidAgentDefinition(
  kind: MaidAgentKind.unknown,
  id: 'unknown',
  name: 'Agent',
  binaries: [],
);

MaidAgentDefinition maidAgentDefinition(MaidAgentKind kind) {
  for (final definition in maidAgentDefinitions) {
    if (definition.kind == kind) return definition;
  }
  return _unknownDefinition;
}

MaidAgentKind maidAgentKindFromId(String id) {
  final normalised = id.trim().toLowerCase();
  for (final definition in maidAgentDefinitions) {
    if (definition.id == normalised) return definition.kind;
  }
  return MaidAgentKind.unknown;
}

String maidAgentId(MaidAgentKind kind) => maidAgentDefinition(kind).id;

String maidAgentDisplayName(MaidAgentKind kind) =>
    maidAgentDefinition(kind).name;

bool maidAgentSupportsImages(MaidAgentKind kind) =>
    maidAgentDefinition(kind).supportsImages;

String _normaliseToken(String raw) {
  var token = raw.trim().replaceAll(RegExp(r'''^["']+|["']+$'''), '');
  if (token.isEmpty) return '';
  final space = token.indexOf(RegExp(r'\s'));
  if (space >= 0) token = token.substring(0, space);
  token = token.split('/').last.split(r'\').last.toLowerCase();
  if (token.endsWith('.exe')) token = token.substring(0, token.length - 4);
  return token;
}

/// Detects an agent from an executable name, an argv string or a pane title.
MaidAgentKind detectMaidAgent({String? command, String? args, String? title}) {
  final name = _normaliseToken(command ?? '');
  if (name.isNotEmpty) {
    for (final definition in maidAgentDefinitions) {
      if (definition.binaries.contains(name)) return definition.kind;
    }
  }
  final lowerArgs = (args ?? '').toLowerCase();
  if (lowerArgs.isNotEmpty) {
    for (final definition in maidAgentDefinitions) {
      for (final hint in definition.argHints) {
        if (hint.isNotEmpty && lowerArgs.contains(hint.toLowerCase())) {
          return definition.kind;
        }
      }
    }
  }
  final text = (title ?? '').trim();
  if (text.isNotEmpty) {
    // Oh My Pi before Pi: an omp title often mentions pi too.
    const order = [
      MaidAgentKind.omp,
      MaidAgentKind.claude,
      MaidAgentKind.codex,
      MaidAgentKind.antigravity,
      MaidAgentKind.opencode,
      MaidAgentKind.pi,
    ];
    for (final kind in order) {
      final definition = maidAgentDefinition(kind);
      final patterns = <RegExp>[
        RegExp('\\b${RegExp.escape(definition.id)}\\b', caseSensitive: false),
        RegExp('\\b${RegExp.escape(definition.name)}\\b', caseSensitive: false),
        for (final binary in definition.binaries)
          RegExp('\\b${RegExp.escape(binary)}\\b', caseSensitive: false),
      ];
      if (patterns.any((pattern) => pattern.hasMatch(text))) return kind;
    }
  }
  return MaidAgentKind.unknown;
}

/// One row of `ps -axo pid=,ppid=,comm=,args=`.
class MaidAgentProcessRow {
  const MaidAgentProcessRow({
    required this.pid,
    required this.ppid,
    required this.comm,
    required this.args,
  });

  final int pid;
  final int ppid;
  final String comm;
  final String args;
}

final _psRow = RegExp(r'^\s*(\d+)\s+(\d+)\s+(\S+)\s*(.*)$');

List<MaidAgentProcessRow> parseMaidAgentProcessRows(String output) {
  final rows = <MaidAgentProcessRow>[];
  for (final line in const LineSplitter().convert(output)) {
    final match = _psRow.firstMatch(line);
    if (match == null) continue;
    final pid = int.tryParse(match.group(1)!);
    final ppid = int.tryParse(match.group(2)!);
    if (pid == null || ppid == null) continue;
    rows.add(
      MaidAgentProcessRow(
        pid: pid,
        ppid: ppid,
        comm: match.group(3)!,
        args: match.group(4) ?? '',
      ),
    );
  }
  return rows;
}

/// One row of the tmux `list-panes` format the daemon and this client share.
class MaidAgentTmuxPane {
  const MaidAgentTmuxPane({
    required this.session,
    required this.window,
    required this.paneIndex,
    required this.paneId,
    required this.currentCommand,
    required this.path,
    required this.pid,
    required this.active,
    required this.attached,
    required this.title,
    this.dead = false,
    this.activity,
  });

  final String session;
  final int window;
  final int paneIndex;
  final String paneId;
  final String currentCommand;
  final String path;
  final int pid;
  final bool active;
  final int attached;
  final String title;

  /// `pane_dead`: the pane's command has exited.
  final bool dead;

  /// `session_activity`: last-output unix time; null on the legacy format.
  final int? activity;
}

/// The exact format string both the daemon and the SSH/local scanner pass to
/// `tmux list-panes -a -F`.
const maidAgentTmuxPaneFormat =
    '#{session_name}\t#{window_index}\t#{pane_index}\t#{pane_id}\t'
    '#{pane_current_command}\t#{pane_current_path}\t#{pane_pid}\t'
    '#{pane_active}\t#{session_attached}\t#{pane_dead}\t'
    '#{session_activity}\t#{pane_title}';

/// The row format before `pane_dead`/`session_activity` existed. An older
/// tmux that rejects an unknown format variable falls back to it, losing
/// status inference but not discovery.
const maidAgentTmuxPaneLegacyFormat =
    '#{session_name}\t#{window_index}\t#{pane_index}\t#{pane_id}\t'
    '#{pane_current_command}\t#{pane_current_path}\t#{pane_pid}\t'
    '#{pane_active}\t#{session_attached}\t#{pane_title}';

List<MaidAgentTmuxPane> parseMaidAgentTmuxPanes(String output) {
  final panes = <MaidAgentTmuxPane>[];
  for (final line in const LineSplitter().convert(output)) {
    if (line.trim().isEmpty) continue;
    final fields = line.split('\t');
    if (fields.length < 10) continue;
    final window = int.tryParse(fields[1]);
    final paneIndex = int.tryParse(fields[2]);
    final pid = int.tryParse(fields[6]);
    final attached = int.tryParse(fields[8]);
    if (window == null ||
        paneIndex == null ||
        pid == null ||
        attached == null) {
      continue;
    }
    var dead = false;
    int? activity;
    var title = fields.sublist(9).join('\t');
    if (fields.length >= 12) {
      dead = fields[9] == '1';
      activity = int.tryParse(fields[10]);
      title = fields.sublist(11).join('\t');
    }
    panes.add(
      MaidAgentTmuxPane(
        session: fields[0],
        window: window,
        paneIndex: paneIndex,
        paneId: fields[3],
        currentCommand: fields[4],
        path: fields[5],
        pid: pid,
        active: fields[7] == '1',
        attached: attached,
        dead: dead,
        activity: activity,
        title: title,
      ),
    );
  }
  return panes;
}

/// How long a tmux session may stay silent before its agent counts as idle.
/// Mirrors the daemon's `agentIdleAfter`.
const maidAgentIdleAfter = Duration(seconds: 10);

/// Infers a tmux session's status from its pane row: a dead pane has exited,
/// a session silent past [maidAgentIdleAfter] is idle, anything else is
/// running. No activity timestamp (legacy tmux) stays running.
MaidAgentStatus maidAgentPaneStatus({
  required bool dead,
  required int? activity,
  required DateTime now,
}) {
  if (dead) return MaidAgentStatus.exited;
  final last = activity;
  if (last != null && last > 0) {
    final delta = now.difference(
      DateTime.fromMillisecondsSinceEpoch(last * 1000),
    );
    if (delta > maidAgentIdleAfter) return MaidAgentStatus.idle;
  }
  return MaidAgentStatus.running;
}

List<MaidAgentProcessRow> _descendants(
  List<MaidAgentProcessRow> rows,
  int rootPid,
) {
  final children = <int, List<MaidAgentProcessRow>>{};
  for (final row in rows) {
    children.putIfAbsent(row.ppid, () => []).add(row);
  }
  final out = <MaidAgentProcessRow>[];
  final queue = <int>[rootPid];
  final seen = <int>{rootPid};
  while (queue.isNotEmpty) {
    final pid = queue.removeAt(0);
    for (final child in children[pid] ?? const <MaidAgentProcessRow>[]) {
      if (!seen.add(child.pid)) continue;
      out.add(child);
      queue.add(child.pid);
    }
  }
  return out;
}

MaidAgentKind _detectProc(MaidAgentProcessRow row) {
  final byComm = detectMaidAgent(command: row.comm);
  if (byComm != MaidAgentKind.unknown) return byComm;
  return detectMaidAgent(args: row.args);
}

MaidAgentKind _detectPane(
  MaidAgentTmuxPane pane,
  List<MaidAgentProcessRow> rows,
) {
  final byCommand = detectMaidAgent(command: pane.currentCommand);
  if (byCommand != MaidAgentKind.unknown) return byCommand;
  for (final proc in _descendants(rows, pane.pid)) {
    final kind = _detectProc(proc);
    if (kind != MaidAgentKind.unknown) return kind;
  }
  return detectMaidAgent(title: pane.title);
}

String maidAgentTmuxId(String session, String paneId) {
  final encoded = base64Url
      .encode(utf8.encode('$session\u0000$paneId'))
      .replaceAll('=', '');
  return 'tmux:$encoded';
}

/// Builds the session list for one host from a tmux pane listing and a
/// process table. Used by the SSH and local scanners; the daemon has its own
/// copy in Go, and both emit the same shape.
List<MaidAgentSession> buildMaidAgentSessionsFromHost({
  required String tmuxOutput,
  required String psOutput,
  required MaidAgentSource source,
  required String hostKey,
  required String hostName,
  int? serverId,
}) {
  final panes = parseMaidAgentTmuxPanes(tmuxOutput);
  final processes = parseMaidAgentProcessRows(psOutput);
  final now = DateTime.now();
  final sessions = <MaidAgentSession>[];
  final covered = <int>{};

  for (final pane in panes) {
    covered.add(pane.pid);
    for (final proc in _descendants(processes, pane.pid)) {
      covered.add(proc.pid);
    }
    var kind = _detectPane(pane, processes);
    // A dead pane loses its process tree, and tmux may reset its title, so
    // detection can fail exactly when the agent exited. Keep only managed
    // sessions visible in that case — we started them, so we know they were
    // agents — instead of listing every dead shell in tmux.
    if (kind == MaidAgentKind.unknown && pane.dead) {
      if (!pane.session.startsWith('maidagent-')) continue;
    } else if (kind == MaidAgentKind.unknown) {
      continue;
    }
    final definition = maidAgentDefinition(kind);
    final remoteId = maidAgentTmuxId(pane.session, pane.paneId);
    final title = pane.title.trim().isEmpty
        ? (kind == MaidAgentKind.unknown
              ? pane.session
              : '${definition.name} · ${pane.session}')
        : pane.title.trim();
    sessions.add(
      MaidAgentSession(
        id: '$hostKey:$remoteId',
        remoteId: remoteId,
        kind: kind,
        title: title,
        source: source,
        hostKey: hostKey,
        hostName: hostName,
        cwd: pane.path.isEmpty ? null : pane.path,
        serverId: serverId,
        tmuxSession: pane.session,
        tmuxPane: pane.paneId,
        command: pane.currentCommand,
        pid: pane.pid,
        attached: pane.attached > 0,
        managed: pane.session.startsWith('maidagent-'),
        supportsImages: definition.supportsImages,
        updatedAt: now,
        status: maidAgentPaneStatus(
          dead: pane.dead,
          activity: pane.activity,
          now: now,
        ),
      ),
    );
  }

  // Agents running outside tmux: listed read-only so they are still visible.
  final byPid = {for (final row in processes) row.pid: row};
  for (final proc in processes) {
    if (covered.contains(proc.pid)) continue;
    final kind = _detectProc(proc);
    if (kind == MaidAgentKind.unknown) continue;
    final parent = byPid[proc.ppid];
    if (parent != null && _detectProc(parent) == kind) continue;
    final definition = maidAgentDefinition(kind);
    final remoteId = 'proc:${proc.pid}';
    sessions.add(
      MaidAgentSession(
        id: '$hostKey:$remoteId',
        remoteId: remoteId,
        kind: kind,
        title: '${definition.name} (pid ${proc.pid})',
        source: source,
        hostKey: hostKey,
        hostName: hostName,
        serverId: serverId,
        command: proc.args.isEmpty ? proc.comm : '${proc.comm} ${proc.args}',
        pid: proc.pid,
        supportsImages: definition.supportsImages,
        updatedAt: now,
      ),
    );
  }
  return sessions;
}

/// Parses a daemon session list payload into client sessions.
List<MaidAgentSession> parseMaidAgentDaemonSessions(
  Map<String, dynamic> payload, {
  required int serverId,
  required String hostName,
}) {
  final raw = payload['sessions'];
  if (raw is! List) return const [];
  return [
    for (final item in raw)
      if (item is Map)
        MaidAgentSession.fromDaemonJson(
          Map<String, dynamic>.from(item),
          serverId: serverId,
          hostName: hostName,
        ),
  ];
}
