import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'maidagent_models.dart';

/// A user-tracked project folder on a specific host (`local` or `server-<id>`).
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
      hostKey: json['hostKey']?.toString() ?? 'local',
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
      ].where((w) => w.id.isNotEmpty && w.path.isNotEmpty).toList();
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
    this.serverId,
    this.workspaceId,
    required this.cwd,
    this.isScratchpad = false,
    this.kind,
    this.model,
    this.reasoningEffort,
    this.backend = MaidAgentBackend.structured,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.worktreeBranch,
    required this.createdAt,
  });

  final String id;
  final String hostKey;
  final String hostName;
  final int? serverId;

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
  final MaidAgentBackend backend;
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
    MaidAgentBackend? backend,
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
    backend: backend ?? this.backend,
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
