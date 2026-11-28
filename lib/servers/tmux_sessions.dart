import 'dart:convert';

import 'package:dartssh2/dartssh2.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:maid_kit/data/local/app_database.dart';

import 'maidcafe_stream.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'terminal_tabs_provider.dart';

/// One tmux session running on a host, detached from any MaidKit pane.
class TmuxSessionInfo {
  const TmuxSessionInfo({
    required this.name,
    required this.windows,
    required this.createdAt,
    required this.attached,
  });

  final String name;
  final int windows;
  final DateTime createdAt;

  /// How many clients are attached right now. Zero means background.
  final int attached;
}

/// The result of listing a host's tmux sessions.
///
/// [tmuxInstalled] is false when the host has no tmux at all, which the sheet
/// reports instead of an error: it is a normal state, not a failure.
typedef TmuxSessionListing = ({
  List<TmuxSessionInfo> sessions,
  bool tmuxInstalled,
});

/// The sessions a picker offers, given the host's listing.
///
/// Every session the host reports is offered, MaidKit's own included: opening
/// a terminal on a host that already runs one is a choice - attach to it, or
/// start another - and the only way to offer that choice is to list it.
///
/// [openSessions] names sessions this client already mounts as tabs. One that
/// the listing has not caught up with is offered too, so opening another
/// terminal while a tmux tab is on screen still asks instead of silently
/// joining that session.
List<String> tmuxSessionCandidateNames(
  List<TmuxSessionInfo> sessions, {
  Set<String> openSessions = const <String>{},
}) {
  final listed = {for (final session in sessions) session.name};
  return [
    for (final session in sessions) session.name,
    for (final name in openSessions)
      if (!listed.contains(name)) name,
  ];
}

/// The session name a *new* terminal should use, given what the host runs.
///
/// A detached session is resumed under its own name: that is the whole point of
/// tmux surviving the tab. An **attached** one is already on someone's screen,
/// so `new-session -A` would silently drop the new terminal into that live
/// session - both views then fight over one pane size and one scrollback -
/// which is not what "open another terminal" means. A free numbered name is
/// minted instead.
///
/// [inUse] names sessions that are taken even when tmux reports them
/// detached: a tab still showing one whose channel dropped, or a session the
/// user just declined to attach so a fresh terminal must not land in it.
///
/// [base] is returned untouched when it is not in use, so the common case never
/// renames anything.
String nextTmuxSessionName({
  required String base,
  required List<TmuxSessionInfo> existing,
  Set<String> inUse = const <String>{},
}) {
  final byName = {for (final session in existing) session.name: session};
  final current = byName[base];
  if (current == null || (current.attached == 0 && !inUse.contains(base))) {
    return base;
  }
  for (var suffix = 2; ; suffix++) {
    final candidate = '$base-$suffix';
    if (!byName.containsKey(candidate) && !inUse.contains(candidate)) {
      return candidate;
    }
  }
}

/// Lists the tmux sessions [server]'s host has running.
///
/// A row with a resolvable daemon route asks the daemon over its HTTP API; any
/// other non-serial row asks over SSH. A serial row has no tmux at all, so it
/// reports the empty listing.
Future<TmuxSessionListing> listTmuxSessionsFor(
  WidgetRef ref,
  Server server,
) async {
  if (server.connectionType == ServerConnectionType.serial.name) {
    return (sessions: const <TmuxSessionInfo>[], tmuxInstalled: false);
  }
  final repository = ref.read(serverRepositoryProvider);
  final target = await repository.maidCafeTerminalTargetFor(server);
  if (target != null) {
    final session = await _openDaemonSession(ref, server);
    try {
      final payload = await session.terminalSessions();
      return _parseDaemonListing(payload);
    } finally {
      await session.close();
    }
  }
  final manager = ref.read(connectionManagerProvider);
  final sessions = await manager.withClient(server.id, readTmuxSessionsOverSsh);
  return (sessions: sessions, tmuxInstalled: true);
}

/// Reads the host's tmux sessions over [client].
///
/// Kept separate from the route decision so the one thing that can silently
/// produce an empty listing is testable on its own: `stdout` is a byte stream,
/// and joining it without decoding yields `[99, 97, ...]`, which parses no rows
/// at all and reads as "this host has no sessions".
Future<List<TmuxSessionInfo>> readTmuxSessionsOverSsh(SSHClient client) async {
  final session = await client.execute(
    "tmux list-sessions -F "
    "'#{session_name}\t#{session_windows}\t#{session_created}\t#{session_attached}'",
  );
  final stdout = await utf8.decoder.bind(session.stdout).join();
  await session.done;
  return parseTmuxSessionRows(stdout);
}

/// Attaches [name] on [server]'s host as a terminal tab.
///
/// Context-free on purpose: the sheet that calls it has already resolved the
/// route, so an attach only has to open the transport and mount the tab. A
/// refusal is thrown for the sheet to report where the user is looking.
Future<void> attachTmuxSession(WidgetRef ref, Server server, String name) => ref
    .read(terminalTabsProvider.notifier)
    .openTmuxSession(server, sessionName: name);

/// Ends [name] on [server]'s host, every process in it.
Future<void> killTmuxSession(WidgetRef ref, Server server, String name) async {
  final repository = ref.read(serverRepositoryProvider);
  final target = await repository.maidCafeTerminalTargetFor(server);
  if (target != null) {
    final session = await _openDaemonSession(ref, server);
    try {
      await session.killTerminalSession(name);
    } finally {
      await session.close();
    }
    return;
  }
  final manager = ref.read(connectionManagerProvider);
  await manager.withClient(server.id, (client) async {
    final session = await client.execute(
      "tmux kill-session -t ${_shellQuote(name)}",
    );
    await session.done;
  });
}

/// Parses the daemon's `/api/v1/terminal/sessions` payload.
TmuxSessionListing _parseDaemonListing(Map<String, dynamic> payload) {
  final installed = payload['tmux'] == true;
  final rows = payload['sessions'];
  if (rows is! List) {
    return (sessions: const <TmuxSessionInfo>[], tmuxInstalled: installed);
  }
  final sessions = <TmuxSessionInfo>[];
  for (final row in rows) {
    if (row is! Map) continue;
    final name = row['name'];
    if (name is! String || name.isEmpty) continue;
    final created = row['created'];
    sessions.add(
      TmuxSessionInfo(
        name: name,
        windows: (row['windows'] as num?)?.toInt() ?? 0,
        createdAt: created is num
            ? DateTime.fromMillisecondsSinceEpoch(
                created.toInt() * 1000,
                isUtc: true,
              )
            : DateTime.now(),
        attached: (row['attached'] as num?)?.toInt() ?? 0,
      ),
    );
  }
  return (sessions: sessions, tmuxInstalled: installed);
}

/// Parses `session_name<TAB>windows<TAB>created<TAB>attached` rows, the format
/// both transports ask tmux for. A row that does not parse is skipped rather
/// than failing the listing.
List<TmuxSessionInfo> parseTmuxSessionRows(String output) {
  final sessions = <TmuxSessionInfo>[];
  for (final line in output.split(RegExp(r'\r?\n'))) {
    if (line.trim().isEmpty) continue;
    final fields = line.split('\t');
    if (fields.length < 4) continue;
    final windows = int.tryParse(fields[1].trim());
    final created = int.tryParse(fields[2].trim());
    final attached = int.tryParse(fields[3].trim());
    if (windows == null || created == null || attached == null) continue;
    sessions.add(
      TmuxSessionInfo(
        name: fields[0].trim(),
        windows: windows,
        createdAt: DateTime.fromMillisecondsSinceEpoch(
          created * 1000,
          isUtc: true,
        ),
        attached: attached,
      ),
    );
  }
  return sessions;
}

Future<MaidCafeStreamSession> _openDaemonSession(
  WidgetRef ref,
  Server server,
) async {
  final repository = ref.read(serverRepositoryProvider);
  final credential = await repository.credentialFor(server);
  final apiSecret = await repository.maidCafeMetricsSecretFor(server);
  return MaidCafeStreamSession.open(
    manager: ref.read(connectionManagerProvider),
    server: server,
    apiSecret: apiSecret,
    sudoPassword: credential.type == CredentialType.password
        ? credential.password
        : null,
  );
}

String _shellQuote(String value) => "'${value.replaceAll("'", "'\\''")}'";
