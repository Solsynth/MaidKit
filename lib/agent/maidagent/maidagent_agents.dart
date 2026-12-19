import 'maidagent_models.dart';

/// One coding-agent CLI the MaidCafe daemon's agent module knows how to drive.
class MaidAgentDefinition {
  const MaidAgentDefinition({
    required this.kind,
    required this.id,
    required this.name,
  });

  final MaidAgentKind kind;
  final String id;
  final String name;
}

const maidAgentDefinitions = [
  MaidAgentDefinition(kind: MaidAgentKind.codex, id: 'codex', name: 'Codex'),
  MaidAgentDefinition(
    kind: MaidAgentKind.claude,
    id: 'claude',
    name: 'Claude Code',
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.antigravity,
    id: 'antigravity',
    name: 'Antigravity',
  ),
  MaidAgentDefinition(
    kind: MaidAgentKind.opencode,
    id: 'opencode',
    name: 'OpenCode',
  ),
  MaidAgentDefinition(kind: MaidAgentKind.pi, id: 'pi', name: 'Pi'),
  MaidAgentDefinition(kind: MaidAgentKind.omp, id: 'omp', name: 'Oh My Pi'),
];

const _unknownDefinition = MaidAgentDefinition(
  kind: MaidAgentKind.unknown,
  id: 'unknown',
  name: 'Agent',
);

MaidAgentDefinition maidAgentDefinition(MaidAgentKind kind) {
  for (final definition in maidAgentDefinitions) {
    if (definition.kind == kind) return definition;
  }
  return _unknownDefinition;
}

String maidAgentId(MaidAgentKind kind) => maidAgentDefinition(kind).id;

String maidAgentDisplayName(MaidAgentKind kind) =>
    maidAgentDefinition(kind).name;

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
