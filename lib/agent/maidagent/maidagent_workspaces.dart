import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'maidagent_models.dart';

/// A user-tracked project folder on a saved server (`server-<id>`).
@immutable
class MaidAgentWorkspace {
  const MaidAgentWorkspace({
    required this.id,
    required this.hostKey,
    required this.path,
    required this.name,
  });

  final String id;
  final String hostKey;
  final String path;
  final String name;

  Map<String, dynamic> toJson() => {
    'id': id,
    'hostKey': hostKey,
    'path': path,
    'name': name,
  };

  factory MaidAgentWorkspace.fromJson(Map<String, dynamic> json) {
    final path = json['path']?.toString() ?? '';
    return MaidAgentWorkspace(
      id: json['id']?.toString() ?? '',
      hostKey: json['hostKey']?.toString() ?? '',
      path: path,
      name: json['name']?.toString() ?? _folderBasename(path),
    );
  }
}

/// Persists tracked workspace folders per host in `SharedPreferencesAsync`.
class MaidAgentWorkspaceStore {
  MaidAgentWorkspaceStore({SharedPreferencesAsync? preferences})
    : _preferences = preferences ?? SharedPreferencesAsync();

  static const _storageKey = 'maidagent_tracked_workspaces_v1';

  final SharedPreferencesAsync _preferences;

  Future<List<MaidAgentWorkspace>> load() async {
    final raw = await _preferences.getString(_storageKey);
    if (raw == null || raw.isEmpty) return const [];
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! List) return const [];
      return [
            for (final item in decoded)
              if (item is Map)
                MaidAgentWorkspace.fromJson(
                  item.map((k, v) => MapEntry(k.toString(), v)),
                ),
          ]
          .where(
            (w) => w.id.isNotEmpty && w.path.isNotEmpty && w.hostKey != 'local',
          )
          .toList();
    } catch (_) {
      return const [];
    }
  }

  Future<List<MaidAgentWorkspace>> add({
    required String hostKey,
    required String path,
    String? name,
  }) async {
    final normalized = _normalizePath(path);
    final current = await load();
    if (current.any((w) => w.hostKey == hostKey && w.path == normalized)) {
      return current;
    }
    final next = [
      ...current,
      MaidAgentWorkspace(
        id: 'ws-${DateTime.now().microsecondsSinceEpoch}',
        hostKey: hostKey,
        path: normalized,
        name: (name != null && name.trim().isNotEmpty)
            ? name.trim()
            : _folderBasename(normalized),
      ),
    ];
    await _save(next);
    return next;
  }

  Future<List<MaidAgentWorkspace>> remove(String id) async {
    final current = await load();
    final next = current.where((w) => w.id != id).toList();
    await _save(next);
    return next;
  }

  Future<void> _save(List<MaidAgentWorkspace> workspaces) async {
    await _preferences.setString(
      _storageKey,
      jsonEncode([for (final w in workspaces) w.toJson()]),
    );
  }
}

/// Persists how often each machine has been started from, so the quick-start
/// list leads with the machines the user actually works on.
class MaidAgentMachineUsageStore {
  MaidAgentMachineUsageStore({SharedPreferencesAsync? preferences})
    : _preferences = preferences ?? SharedPreferencesAsync();

  static const _storageKey = 'maidagent_machine_usage_v1';

  final SharedPreferencesAsync _preferences;

  Future<Map<String, int>> load() async {
    final raw = await _preferences.getString(_storageKey);
    if (raw == null || raw.isEmpty) return const {};
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map) return const {};
      final usage = <String, int>{};
      for (final entry in decoded.entries) {
        final key = entry.key.toString();
        final value = entry.value;
        final count = value is int ? value : int.tryParse('$value');
        if (key.isNotEmpty && count != null && count > 0) {
          usage[key] = count;
        }
      }
      return usage;
    } catch (_) {
      return const {};
    }
  }

  Future<Map<String, int>> record(String hostKey) async {
    final current = Map<String, int>.from(await load());
    current[hostKey] = (current[hostKey] ?? 0) + 1;
    await _preferences.setString(_storageKey, jsonEncode(current));
    return current;
  }
}

/// Remembers which coding agents have been used on one machine.
@immutable
class MaidAgentMachineAgents {
  const MaidAgentMachineAgents({this.lastUsed, this.counts = const {}});

  /// The most recently launched agent on this machine.
  final MaidAgentKind? lastUsed;

  /// Launch counts per agent kind on this machine.
  final Map<MaidAgentKind, int> counts;

  /// Agents that have actually been used here, most recent first.
  List<MaidAgentKind> usedKinds(List<MaidAgentKind> catalog) {
    final sorted = ordered(catalog);
    return [
      for (final kind in sorted)
        if ((counts[kind] ?? 0) > 0 || kind == lastUsed) kind,
    ];
  }

  /// Every known agent in the machine's remembered order: last used first,
  /// then by launch count, then the catalog's own order.
  List<MaidAgentKind> ordered(List<MaidAgentKind> catalog) {
    final indexByName = <MaidAgentKind, int>{
      for (var i = 0; i < catalog.length; i++) catalog[i]: i,
    };
    final kinds = [
      for (final kind in catalog)
        if (kind != MaidAgentKind.unknown) kind,
    ];
    kinds.sort((a, b) {
      if (a == lastUsed && b != lastUsed) return -1;
      if (b == lastUsed && a != lastUsed) return 1;
      final byCount = (counts[b] ?? 0).compareTo(counts[a] ?? 0);
      if (byCount != 0) return byCount;
      return (indexByName[a] ?? 999).compareTo(indexByName[b] ?? 999);
    });
    return kinds;
  }
}

/// Persists used agents per machine in `SharedPreferencesAsync`.
class MaidAgentMachineAgentsStore {
  MaidAgentMachineAgentsStore({SharedPreferencesAsync? preferences})
    : _preferences = preferences ?? SharedPreferencesAsync();

  static const _storageKey = 'maidagent_machine_agents_v1';

  final SharedPreferencesAsync _preferences;

  Future<Map<String, MaidAgentMachineAgents>> load() async {
    final raw = await _preferences.getString(_storageKey);
    if (raw == null || raw.isEmpty) return const {};
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map) return const {};
      final result = <String, MaidAgentMachineAgents>{};
      for (final entry in decoded.entries) {
        final hostKey = entry.key.toString();
        final value = entry.value;
        if (hostKey.isEmpty || value is! Map) continue;
        final lastUsed = MaidAgentKind.values
            .asNameMap()[value['last']?.toString()];
        final counts = <MaidAgentKind, int>{};
        final rawCounts = value['counts'];
        if (rawCounts is Map) {
          for (final countEntry in rawCounts.entries) {
            final kind = MaidAgentKind.values
                .asNameMap()[countEntry.key.toString()];
            final rawCount = countEntry.value;
            final count = rawCount is int
                ? rawCount
                : int.tryParse('$rawCount');
            if (kind != null && count != null && count > 0) {
              counts[kind] = count;
            }
          }
        }
        if (lastUsed != null || counts.isNotEmpty) {
          result[hostKey] = MaidAgentMachineAgents(
            lastUsed: lastUsed,
            counts: counts,
          );
        }
      }
      return result;
    } catch (_) {
      return const {};
    }
  }

  Future<Map<String, MaidAgentMachineAgents>> record(
    String hostKey,
    MaidAgentKind kind,
  ) async {
    if (kind == MaidAgentKind.unknown) return load();
    final current = Map<String, MaidAgentMachineAgents>.from(await load());
    final previous = current[hostKey] ?? const MaidAgentMachineAgents();
    final counts = Map<MaidAgentKind, int>.from(previous.counts);
    counts[kind] = (counts[kind] ?? 0) + 1;
    current[hostKey] = MaidAgentMachineAgents(lastUsed: kind, counts: counts);
    await _preferences.setString(
      _storageKey,
      jsonEncode({
        for (final entry in current.entries)
          entry.key: {
            if (entry.value.lastUsed != null)
              'last': entry.value.lastUsed!.name,
            'counts': {
              for (final count in entry.value.counts.entries)
                count.key.name: count.value,
            },
          },
      }),
    );
    return current;
  }
}

/// An unrecorded draft conversation created when the user clicks "New".
///
/// Sits in the sidebar with agent and model initially unselected (`null`).
/// Once the user selects an agent + model and sends the first message, it is
/// promoted into an official recorded [MaidAgentSession].
@immutable
class MaidAgentDraft {
  const MaidAgentDraft({
    required this.id,
    required this.hostKey,
    required this.hostName,
    required this.serverId,
    this.workspaceId,
    required this.cwd,
    this.isScratchpad = false,
    this.kind,
    this.model,
    this.reasoningEffort,
    this.useTmux = false,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.worktreeBranch,
    required this.createdAt,
  });

  final String id;
  final String hostKey;
  final String hostName;
  final int serverId;

  /// Null when opened as a quick `/tmp/{random}` scratchpad conversation.
  final String? workspaceId;
  final String cwd;
  final bool isScratchpad;

  /// Unselected (`null`) until the user explicitly chooses an agent.
  final MaidAgentKind? kind;

  /// Unselected (`null`) until the user explicitly chooses a model.
  final String? model;

  /// Optional reasoning/thinking effort level supported by the selected model.
  final String? reasoningEffort;

  /// Run the agent in a tmux terminal on the daemon instead of its default
  /// structured backend.
  final bool useTmux;
  final MaidAgentPermissionMode permissionMode;
  final String? worktreeBranch;
  final DateTime createdAt;

  bool get isReadyToSend =>
      kind != null && model != null && model!.trim().isNotEmpty;

  MaidAgentDraft copyWith({
    String? workspaceId,
    bool clearWorkspaceId = false,
    String? cwd,
    bool? isScratchpad,
    MaidAgentKind? kind,
    bool clearKind = false,
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    bool? useTmux,
    MaidAgentPermissionMode? permissionMode,
    String? worktreeBranch,
    bool clearWorktreeBranch = false,
  }) => MaidAgentDraft(
    id: id,
    hostKey: hostKey,
    hostName: hostName,
    serverId: serverId,
    workspaceId: clearWorkspaceId ? null : (workspaceId ?? this.workspaceId),
    cwd: cwd ?? this.cwd,
    isScratchpad: isScratchpad ?? this.isScratchpad,
    kind: clearKind ? null : (kind ?? this.kind),
    model: clearModel ? null : (model ?? this.model),
    reasoningEffort: clearReasoningEffort
        ? null
        : (reasoningEffort ?? this.reasoningEffort),
    useTmux: useTmux ?? this.useTmux,
    permissionMode: permissionMode ?? this.permissionMode,
    worktreeBranch: clearWorktreeBranch
        ? null
        : (worktreeBranch ?? this.worktreeBranch),
    createdAt: createdAt,
  );
}

/// Generates a random `/tmp/maidagent-<token>` scratchpad directory path.
String generateScratchpadPath([Random? random]) {
  final rng = random ?? Random.secure();
  const alphabet = 'abcdefghijklmnopqrstuvwxyz0123456789';
  final token = List.generate(
    8,
    (_) => alphabet[rng.nextInt(alphabet.length)],
  ).join();
  return '/tmp/maidagent-$token';
}

/// Curated model choices per coding-agent CLI (plus `'default'` for CLI's own
/// configured default).
List<String> maidAgentModelPresets(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.claude => const [
    'default',
    'claude-sonnet-4-6',
    'claude-opus-4-6',
    'claude-haiku-4-5',
  ],
  MaidAgentKind.codex => const [
    'default',
    'gpt-5.3-codex',
    'gpt-5.2-codex',
    'o3',
  ],
  MaidAgentKind.opencode => const [
    'default',
    'anthropic/claude-sonnet-4-6',
    'openai/gpt-5.3-codex',
    'google/gemini-2.5-pro',
  ],
  MaidAgentKind.pi || MaidAgentKind.omp => const [
    'default',
    'claude-sonnet-4-6',
    'gpt-5.3-codex',
    'gemini-2.5-pro',
  ],
  MaidAgentKind.antigravity || MaidAgentKind.unknown => const ['default'],
};

String _normalizePath(String raw) {
  final trimmed = raw.trim();
  if (trimmed.length > 1 && trimmed.endsWith('/')) {
    return trimmed.substring(0, trimmed.length - 1);
  }
  return trimmed;
}

String _folderBasename(String path) {
  final normalized = _normalizePath(path);
  final slash = normalized.lastIndexOf('/');
  return slash >= 0 ? normalized.substring(slash + 1) : normalized;
}
