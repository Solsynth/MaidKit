import 'dart:convert';

import 'package:flutter/foundation.dart';

enum MaidAgentKind { codex, claude, antigravity, opencode, pi, omp, unknown }

enum MaidAgentStatus { running, idle, waiting, exited, unknown }

/// How the MaidCafe daemon drives a coding-agent session.
enum MaidAgentBackend {
  rpc,
  structured,
  acp,
  pty,
  tmux,
  hook,
  process,
  unknown,
}

/// Execution permission tier passed to native CLIs (modeled after Paseo's
/// provider permission/sandbox modes).
enum MaidAgentPermissionMode { standard, acceptEdits, plan, fullAccess }

enum MaidAgentToolStatus { running, completed, failed }

enum MaidAgentEventKind {
  message,
  thinking,
  tool,
  todo,
  metrics,
  terminal,
  image,
  status,
  error,
  permission,
}

/// One selectable option in an interactive agent permission request.
@immutable
class MaidAgentPermissionOption {
  const MaidAgentPermissionOption({
    required this.id,
    required this.label,
    required this.behavior,
    this.kind,
  });

  final String id;
  final String label;

  /// `allow` or `deny`.
  final String behavior;
  final String? kind;

  factory MaidAgentPermissionOption.fromJson(Map<String, dynamic> json) =>
      MaidAgentPermissionOption(
        id: json['id']?.toString() ?? '',
        label: json['label']?.toString() ?? json['id']?.toString() ?? '',
        behavior: json['behavior']?.toString() ?? 'allow',
        kind: _optionalString(json['kind']),
      );
}

/// Interactive permission approval prompt raised by a coding agent (modeled
/// after Paseo's AgentPermissionRequest).
@immutable
class MaidAgentPermissionRequest {
  const MaidAgentPermissionRequest({
    required this.id,
    required this.kind,
    required this.name,
    this.sessionId,
    this.title,
    this.description,
    this.input,
    this.detail,
    this.options = const [],
    this.createdAt,
  });

  final String id;
  final String? sessionId;
  final String kind;
  final String name;
  final String? title;
  final String? description;
  final String? input;
  final MaidAgentToolDetail? detail;
  final List<MaidAgentPermissionOption> options;
  final DateTime? createdAt;

  factory MaidAgentPermissionRequest.fromJson(Map<String, dynamic> json) {
    final rawOptions = json['options'];
    final options = <MaidAgentPermissionOption>[
      if (rawOptions is List)
        for (final item in rawOptions)
          if (item is Map)
            MaidAgentPermissionOption.fromJson(Map<String, dynamic>.from(item)),
    ];
    final rawDetail = json['detail'];
    return MaidAgentPermissionRequest(
      id: json['id']?.toString() ?? '',
      sessionId: _optionalString(json['session_id']),
      kind: json['kind']?.toString() ?? 'tool',
      name: json['name']?.toString() ?? 'tool',
      title: _optionalString(json['title']),
      description: _optionalString(json['description']),
      input: _optionalString(json['input']),
      detail: rawDetail is Map
          ? MaidAgentToolDetail.fromJson(Map<String, dynamic>.from(rawDetail))
          : null,
      options: options,
      createdAt: _parseDate(json['created_at']),
    );
  }
}

/// Normalized, typed tool-call detail modeled after Paseo's ToolCallDetail.
@immutable
class MaidAgentToolDetail {
  const MaidAgentToolDetail({
    required this.type,
    this.command,
    this.cwd,
    this.output,
    this.exitCode,
    this.filePath,
    this.oldString,
    this.newString,
    this.unifiedDiff,
    this.query,
    this.toolName,
    this.url,
    this.description,
    this.text,
  });

  final String type;
  final String? command;
  final String? cwd;
  final String? output;
  final int? exitCode;
  final String? filePath;
  final String? oldString;
  final String? newString;
  final String? unifiedDiff;
  final String? query;
  final String? toolName;
  final String? url;
  final String? description;
  final String? text;

  /// One-line summary for compact tool cards and permission banners.
  String? get summary => switch (type) {
    'shell' => command,
    'read' || 'edit' || 'write' => filePath,
    'search' => query,
    'fetch' => url,
    'sub_agent' => description,
    'plan' => text,
    _ => null,
  };

  factory MaidAgentToolDetail.fromJson(Map<String, dynamic> json) =>
      MaidAgentToolDetail(
        type: json['type']?.toString() ?? 'unknown',
        command: _optionalString(json['command']),
        cwd: _optionalString(json['cwd']),
        output: _optionalString(json['output']),
        exitCode: json['exit_code'] is num
            ? (json['exit_code'] as num).toInt()
            : null,
        filePath: _optionalString(json['file_path']),
        oldString: _optionalString(json['old_string']),
        newString: _optionalString(json['new_string']),
        unifiedDiff: _optionalString(json['unified_diff']),
        query: _optionalString(json['query']),
        toolName: _optionalString(json['tool_name']),
        url: _optionalString(json['url']),
        description: _optionalString(json['description']),
        text: _optionalString(json['text']),
      );
}

/// A coding-agent slash command shown in the composer's `/` picker.
///
/// Built-in fallbacks carry a leading `/`; live RPC catalogs are normalized to
/// the same shape, keeping aliases so typing either name matches.
@immutable
class MaidAgentSlashCommand {
  const MaidAgentSlashCommand(
    this.name,
    this.description, {
    this.aliases = const [],
    this.source,
  });

  final String name;
  final String description;
  final List<String> aliases;
  final String? source;

  factory MaidAgentSlashCommand.fromJson(Map<String, dynamic> json) {
    final rawName = json['name']?.toString() ?? '';
    final name = rawName.startsWith('/') ? rawName : '/$rawName';
    final rawAliases = json['aliases'];
    final aliases = <String>[
      for (final alias in rawAliases is List ? rawAliases : const [])
        () {
          final text = alias.toString();
          return text.startsWith('/') ? text : '/$text';
        }(),
    ];
    return MaidAgentSlashCommand(
      name,
      json['description']?.toString() ?? '',
      aliases: aliases,
      source: json['source']?.toString(),
    );
  }
}

/// One structured todo entry exposed by an agent's HUD.
@immutable
class MaidAgentTodoItem {
  const MaidAgentTodoItem({
    required this.content,
    this.status = 'pending',
    this.phase,
  });

  final String content;
  final String status;
  final String? phase;

  bool get isCompleted => status == 'completed' || status == 'done';
  bool get isInProgress => status == 'in_progress' || status == 'active';
  bool get isAbandoned =>
      status == 'abandoned' || status == 'dropped' || status == 'cancelled';

  factory MaidAgentTodoItem.fromJson(Map<String, dynamic> json) {
    final rawStatus = json['status']?.toString().trim().toLowerCase() ?? '';
    final status = switch (rawStatus) {
      'completed' || 'complete' || 'done' || 'success' => 'completed',
      'in_progress' ||
      'in-progress' ||
      'inprogress' ||
      'active' ||
      'running' => 'in_progress',
      'abandoned' ||
      'dropped' ||
      'cancelled' ||
      'canceled' ||
      'failed' => 'abandoned',
      _ => 'pending',
    };
    return MaidAgentTodoItem(
      content:
          (json['content'] ?? json['text'] ?? json['title'] ?? json['task'])
              ?.toString() ??
          '',
      status: json['completed'] == true ? 'completed' : status,
      phase: _optionalString(json['phase'] ?? json['group']),
    );
  }
}

/// At-a-glance session status: context budget, todo list, queue and token rate.
@immutable
class MaidAgentHud {
  const MaidAgentHud({
    this.contextUsed,
    this.contextWindow,
    this.contextRatio,
    this.todos = const [],
    this.queuedMessages,
    this.tokensPerSecond,
    this.cacheHitRate,
  });

  final int? contextUsed;
  final int? contextWindow;
  final double? contextRatio;
  final List<MaidAgentTodoItem> todos;
  final int? queuedMessages;
  final double? tokensPerSecond;
  final double? cacheHitRate;

  bool get hasAnything =>
      contextUsed != null ||
      contextWindow != null ||
      todos.isNotEmpty ||
      (queuedMessages ?? 0) > 0 ||
      tokensPerSecond != null ||
      cacheHitRate != null;

  double? get share {
    if (contextWindow != null && contextWindow! > 0 && contextUsed != null) {
      return contextUsed! / contextWindow!;
    }
    return contextRatio;
  }

  int get completedTodos => todos.where((item) => item.isCompleted).length;

  MaidAgentTodoItem? get activeTodo {
    for (final item in todos) {
      if (item.isInProgress) return item;
    }
    for (final item in todos) {
      if (!item.isCompleted && !item.isAbandoned) return item;
    }
    return null;
  }

  MaidAgentHud copyWith({
    int? contextUsed,
    int? contextWindow,
    double? contextRatio,
    List<MaidAgentTodoItem>? todos,
    int? queuedMessages,
    double? tokensPerSecond,
    double? cacheHitRate,
  }) => MaidAgentHud(
    contextUsed: contextUsed ?? this.contextUsed,
    contextWindow: contextWindow ?? this.contextWindow,
    contextRatio: contextRatio ?? this.contextRatio,
    todos: todos ?? this.todos,
    queuedMessages: queuedMessages ?? this.queuedMessages,
    tokensPerSecond: tokensPerSecond ?? this.tokensPerSecond,
    cacheHitRate: cacheHitRate ?? this.cacheHitRate,
  );

  factory MaidAgentHud.fromJson(Map<String, dynamic> json) {
    final rawTodos = json['todos'] ?? json['todo_phases'] ?? json['todoPhases'];
    final todos = <MaidAgentTodoItem>[];
    if (rawTodos is List) {
      for (final raw in rawTodos) {
        if (raw is! Map) continue;
        final map = Map<String, dynamic>.from(raw);
        // omp get_state exposes phases: [{name, tasks:[{content,status}]}].
        final tasks = map['tasks'];
        if (tasks is List) {
          final phase = _optionalString(map['name'] ?? map['title']);
          for (final task in tasks) {
            if (task is! Map) continue;
            final item = MaidAgentTodoItem.fromJson({
              ...Map<String, dynamic>.from(task),
              'phase': ?phase,
            });
            if (item.content.trim().isNotEmpty) todos.add(item);
          }
          continue;
        }
        final item = MaidAgentTodoItem.fromJson(map);
        if (item.content.trim().isNotEmpty) todos.add(item);
      }
    }
    final rawRatio = json['context_ratio'] ?? json['contextRatio'];
    final rawUsed = json['context_used'] ?? json['contextUsed'];
    final rawWindow = json['context_window'] ?? json['contextWindow'];
    final rawQueued = json['queued_messages'] ?? json['queuedMessages'];
    final rawTps = json['tokens_per_second'] ?? json['tokensPerSecond'];
    final rawCacheRate = json['cache_hit_rate'] ?? json['cacheHitRate'];
    return MaidAgentHud(
      contextUsed: rawUsed is num ? rawUsed.toInt() : int.tryParse('$rawUsed'),
      contextWindow: rawWindow is num
          ? rawWindow.toInt()
          : int.tryParse('$rawWindow'),
      contextRatio: rawRatio is num
          ? rawRatio.toDouble()
          : double.tryParse('$rawRatio'),
      todos: todos,
      queuedMessages: rawQueued is num
          ? rawQueued.toInt()
          : int.tryParse('$rawQueued'),
      tokensPerSecond: rawTps is num
          ? rawTps.toDouble()
          : double.tryParse('$rawTps'),
      cacheHitRate: rawCacheRate is num
          ? rawCacheRate.toDouble()
          : double.tryParse('$rawCacheRate'),
    );
  }
}

/// One coding-agent session, discovered on a saved server.
///
/// [remoteId] is the MaidCafe daemon's session id; [id] is unique across hosts
/// so the UI can select one.
@immutable
class MaidAgentSession {
  const MaidAgentSession({
    required this.id,
    required this.remoteId,
    required this.kind,
    required this.title,
    required this.hostKey,
    required this.hostName,
    required this.serverId,
    this.cwd,
    this.status = MaidAgentStatus.running,
    this.tmuxSession,
    this.tmuxPane,
    this.command,
    this.pid,
    this.attached = false,
    this.managed = false,
    this.supportsImages = false,
    this.updatedAt,
    this.cursor = 0,
    this.backend = MaidAgentBackend.unknown,
    this.providerSessionId,
    this.model,
    this.reasoningEffort,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.systemPrompt,
    this.archived = false,
    this.archivedAt,
    this.attentionReason,
    this.worktreeBranch,
    this.mainRepoRoot,
    this.ownedWorktree = false,
    this.pendingPermissions = const [],
    this.queuedPrompts = const [],
    this.hud,
  });

  final String id;
  final String remoteId;
  final MaidAgentKind kind;
  final String title;

  /// Stable host identity: `server-<id>`.
  final String hostKey;
  final String hostName;
  final String? cwd;
  final int serverId;
  final MaidAgentStatus status;
  final String? tmuxSession;
  final String? tmuxPane;
  final String? command;
  final int? pid;
  final bool attached;
  final bool managed;
  final bool supportsImages;
  final DateTime? updatedAt;
  final int cursor;
  final MaidAgentBackend backend;
  final String? providerSessionId;
  final String? model;
  final String? reasoningEffort;
  final MaidAgentPermissionMode permissionMode;
  final String? systemPrompt;
  final bool archived;
  final DateTime? archivedAt;
  final String? attentionReason;
  final String? worktreeBranch;
  final String? mainRepoRoot;
  final bool ownedWorktree;
  final List<MaidAgentPermissionRequest> pendingPermissions;
  final List<String> queuedPrompts;
  final MaidAgentHud? hud;

  /// Structured-backend sessions stream a message/tool timeline; pty and tmux
  /// sessions stream terminal snapshots.
  bool get isStructured => switch (backend) {
    MaidAgentBackend.rpc ||
    MaidAgentBackend.structured ||
    MaidAgentBackend.acp => true,
    _ => false,
  };

  /// Hook and process sessions are read-only; the daemon drives every other
  /// backend.
  bool get isInteractive => switch (backend) {
    MaidAgentBackend.rpc ||
    MaidAgentBackend.structured ||
    MaidAgentBackend.acp ||
    MaidAgentBackend.pty ||
    MaidAgentBackend.tmux => true,
    MaidAgentBackend.hook || MaidAgentBackend.process => false,
    MaidAgentBackend.unknown => tmuxPane != null,
  };

  bool get isReadOnly => !isInteractive;

  MaidAgentSession copyWith({
    String? title,
    String? cwd,
    MaidAgentStatus? status,
    bool? attached,
    bool? managed,
    int? cursor,
    DateTime? updatedAt,
    MaidAgentBackend? backend,
    String? providerSessionId,
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
    String? systemPrompt,
    bool? archived,
    DateTime? archivedAt,
    String? attentionReason,
    bool clearAttentionReason = false,
    String? worktreeBranch,
    String? mainRepoRoot,
    bool? ownedWorktree,
    List<MaidAgentPermissionRequest>? pendingPermissions,
    List<String>? queuedPrompts,
    MaidAgentHud? hud,
    bool clearHud = false,
  }) => MaidAgentSession(
    id: id,
    remoteId: remoteId,
    kind: kind,
    title: title ?? this.title,
    hostKey: hostKey,
    hostName: hostName,
    cwd: cwd ?? this.cwd,
    serverId: serverId,
    status: status ?? this.status,
    tmuxSession: tmuxSession,
    tmuxPane: tmuxPane,
    command: command,
    pid: pid,
    attached: attached ?? this.attached,
    managed: managed ?? this.managed,
    supportsImages: supportsImages,
    updatedAt: updatedAt ?? this.updatedAt,
    cursor: cursor ?? this.cursor,
    backend: backend ?? this.backend,
    providerSessionId: providerSessionId ?? this.providerSessionId,
    model: clearModel ? null : (model ?? this.model),
    reasoningEffort: clearReasoningEffort
        ? null
        : (reasoningEffort ?? this.reasoningEffort),
    permissionMode: permissionMode ?? this.permissionMode,
    systemPrompt: systemPrompt ?? this.systemPrompt,
    archived: archived ?? this.archived,
    archivedAt: archivedAt ?? this.archivedAt,
    attentionReason: clearAttentionReason
        ? null
        : (attentionReason ?? this.attentionReason),
    worktreeBranch: worktreeBranch ?? this.worktreeBranch,
    mainRepoRoot: mainRepoRoot ?? this.mainRepoRoot,
    ownedWorktree: ownedWorktree ?? this.ownedWorktree,
    pendingPermissions: pendingPermissions ?? this.pendingPermissions,
    queuedPrompts: queuedPrompts ?? this.queuedPrompts,
    hud: clearHud ? null : (hud ?? this.hud),
  );

  factory MaidAgentSession.fromDaemonJson(
    Map<String, dynamic> json, {
    required int serverId,
    required String hostName,
  }) {
    final remoteId = json['id']?.toString() ?? '';
    final hostKey = 'server-$serverId';
    final kind = switch (json['agent']?.toString().trim().toLowerCase()) {
      'codex' => MaidAgentKind.codex,
      'claude' || 'claude-code' => MaidAgentKind.claude,
      'antigravity' || 'antigravity-cli' => MaidAgentKind.antigravity,
      'opencode' => MaidAgentKind.opencode,
      'pi' => MaidAgentKind.pi,
      'omp' || 'oh-my-pi' => MaidAgentKind.omp,
      _ => MaidAgentKind.unknown,
    };
    return MaidAgentSession(
      id: '$hostKey:$remoteId',
      remoteId: remoteId,
      kind: kind,
      title: json['title']?.toString() ?? '',
      hostKey: hostKey,
      hostName: hostName,
      cwd: _optionalString(json['cwd']),
      serverId: serverId,
      status: _parseStatus(json['status']?.toString()),
      tmuxSession: _optionalString(json['tmux_session']),
      tmuxPane: _optionalString(json['tmux_pane']),
      command: _optionalString(json['command']),
      pid: json['pid'] is num ? (json['pid'] as num).toInt() : null,
      attached: json['attached'] == true,
      managed: json['managed'] == true,
      supportsImages:
          json['supports_images'] == true || kind == MaidAgentKind.omp,
      updatedAt: _parseDate(json['updated_at']),
      backend: _parseAgentBackend(json['backend'] ?? json['source']),
      model: _optionalString(json['model']),
      reasoningEffort: _optionalString(json['reasoning_effort']),
      permissionMode:
          MaidAgentPermissionMode.values.asNameMap()[json['permission_mode']] ??
          MaidAgentPermissionMode.standard,
      systemPrompt: _optionalString(json['system_prompt']),
      archived: json['archived'] == true,
      archivedAt: _parseDate(json['archived_at']),
      attentionReason: _optionalString(json['attention_reason']),
      worktreeBranch: _optionalString(json['worktree_branch']),
      mainRepoRoot: _optionalString(json['main_repo_root']),
      ownedWorktree: json['owned_worktree'] == true,
      pendingPermissions: [
        if (json['pending_permissions'] is List)
          for (final item in json['pending_permissions'] as List)
            if (item is Map)
              MaidAgentPermissionRequest.fromJson(
                Map<String, dynamic>.from(item),
              ),
      ],
      queuedPrompts: [
        if (json['queued_prompts'] is List)
          for (final item in json['queued_prompts'] as List)
            if (item.toString().trim().isNotEmpty) item.toString(),
      ],
      providerSessionId: _optionalString(json['provider_session_id']),
      hud: _optionalHud(json['hud']),
    );
  }
}

MaidAgentBackend _parseAgentBackend(Object? value) =>
    switch (value?.toString().trim().toLowerCase()) {
      'rpc' => MaidAgentBackend.rpc,
      'structured' => MaidAgentBackend.structured,
      'acp' => MaidAgentBackend.acp,
      'pty' => MaidAgentBackend.pty,
      'tmux' => MaidAgentBackend.tmux,
      'hook' => MaidAgentBackend.hook,
      'process' => MaidAgentBackend.process,
      _ => MaidAgentBackend.unknown,
    };

MaidAgentHud? _optionalHud(Object? value) {
  if (value is! Map) return null;
  final hud = MaidAgentHud.fromJson(Map<String, dynamic>.from(value));
  return hud.hasAnything ? hud : null;
}

String? _optionalString(Object? value) {
  final text = value?.toString().trim();
  return text == null || text.isEmpty ? null : text;
}

DateTime? _parseDate(Object? value) {
  if (value == null) return null;
  return DateTime.tryParse(value.toString())?.toLocal();
}

MaidAgentStatus _parseStatus(String? value) => switch (value) {
  'running' => MaidAgentStatus.running,
  'idle' => MaidAgentStatus.idle,
  'waiting' => MaidAgentStatus.waiting,
  'exited' => MaidAgentStatus.exited,
  _ => MaidAgentStatus.unknown,
};

/// Inline image carried by an agent event or extracted from terminal output.
@immutable
class MaidAgentImage {
  const MaidAgentImage({
    required this.bytes,
    required this.mimeType,
    this.name,
  });

  final Uint8List bytes;
  final String mimeType;
  final String? name;

  String get dataUrl => 'data:$mimeType;base64,${base64Encode(bytes)}';
  int get byteLength => bytes.length;

  factory MaidAgentImage.fromBase64({
    required String data,
    String? mimeType,
    String? name,
  }) {
    final bytes = base64Decode(data.replaceAll(RegExp(r'\s+'), ''));
    return MaidAgentImage(
      bytes: bytes,
      mimeType: mimeType ?? _sniffImageMime(bytes),
      name: name,
    );
  }

  factory MaidAgentImage.fromDataUrl(String url, {String? name}) {
    final comma = url.indexOf(',');
    if (!url.startsWith('data:') || comma < 0) {
      throw const FormatException('Not a data URL');
    }
    final header = url.substring(5, comma);
    final mime = header.split(';').first.trim();
    return MaidAgentImage.fromBase64(
      data: url.substring(comma + 1),
      mimeType: mime.startsWith('image/') ? mime : null,
      name: name,
    );
  }

  factory MaidAgentImage.fromJson(Map<String, dynamic> json) {
    final mime =
        _optionalString(json['mime_type']) ?? _optionalString(json['mimeType']);
    final data =
        _optionalString(json['data_base64']) ??
        _optionalString(json['data']) ??
        _optionalString(json['base64']) ??
        '';
    if (data.isEmpty) {
      final url = json['url']?.toString();
      if (url != null && url.startsWith('data:')) {
        return MaidAgentImage.fromDataUrl(
          url,
          name: _optionalString(json['name']),
        );
      }
      throw const FormatException('Image carries no data');
    }
    return MaidAgentImage.fromBase64(
      data: data,
      mimeType: mime,
      name: _optionalString(json['name']),
    );
  }

  static String sniffMime(Uint8List bytes) => _sniffImageMime(bytes);
}

String _sniffImageMime(Uint8List bytes) {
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
  return 'image/png';
}

@immutable
class MaidAgentEvent {
  const MaidAgentEvent({
    required this.id,
    required this.kind,
    this.role,
    this.text = '',
    this.title,
    this.images = const [],
    this.timestamp,
    this.streaming = false,
    this.toolCallId,
    this.toolName,
    this.toolInput,
    this.toolOutput,
    this.toolStatus,
    this.toolDetail,
    this.permission,
    this.durationMs,
    this.ttftMs,
    this.inputTokens,
    this.outputTokens,
    this.cachedTokens,
    this.cacheHitRate,
    this.costUsd,
    this.model,
  });

  final String id;
  final MaidAgentEventKind kind;
  final String? role;
  final String text;
  final String? title;
  final List<MaidAgentImage> images;
  final DateTime? timestamp;
  final bool streaming;
  final String? toolCallId;
  final String? toolName;
  final String? toolInput;
  final String? toolOutput;
  final MaidAgentToolStatus? toolStatus;
  final MaidAgentToolDetail? toolDetail;
  final MaidAgentPermissionRequest? permission;
  final int? durationMs;
  final int? ttftMs;
  final int? inputTokens;
  final int? outputTokens;
  final int? cachedTokens;
  final double? cacheHitRate;
  final double? costUsd;
  final String? model;

  bool get isTerminal => kind == MaidAgentEventKind.terminal;

  factory MaidAgentEvent.fromDaemonJson(Map<String, dynamic> json) {
    final kind = switch (json['kind']?.toString()) {
      'thinking' => MaidAgentEventKind.thinking,
      'tool' => MaidAgentEventKind.tool,
      'todo' => MaidAgentEventKind.todo,
      'metrics' => MaidAgentEventKind.metrics,
      'terminal' => MaidAgentEventKind.terminal,
      'image' => MaidAgentEventKind.image,
      'status' => MaidAgentEventKind.status,
      'error' => MaidAgentEventKind.error,
      'permission' => MaidAgentEventKind.permission,
      _ => MaidAgentEventKind.message,
    };
    final images = <MaidAgentImage>[];
    final rawImages = json['images'];
    if (rawImages is List) {
      for (final item in rawImages) {
        if (item is! Map) continue;
        try {
          images.add(MaidAgentImage.fromJson(Map<String, dynamic>.from(item)));
        } catch (_) {
          // One malformed image must not discard the rest of the event.
        }
      }
    }
    final rawToolStatus = _optionalString(
      json['tool_status'] ?? json['toolStatus'],
    )?.toLowerCase();
    return MaidAgentEvent(
      id: json['id']?.toString() ?? '',
      kind: kind,
      role: _optionalString(json['role']),
      text: json['text']?.toString() ?? '',
      title: _optionalString(json['title']),
      images: images,
      timestamp: _parseDate(json['timestamp']),
      streaming: json['streaming'] == true,
      toolCallId: _optionalString(json['tool_call_id'] ?? json['toolCallId']),
      toolName: _optionalString(json['tool_name'] ?? json['toolName']),
      toolInput: (json['tool_input'] ?? json['toolInput'])?.toString(),
      toolOutput: (json['tool_output'] ?? json['toolOutput'])?.toString(),
      toolStatus: switch (rawToolStatus) {
        'running' => MaidAgentToolStatus.running,
        'completed' => MaidAgentToolStatus.completed,
        'failed' => MaidAgentToolStatus.failed,
        _ => null,
      },
      toolDetail: json['tool_detail'] is Map
          ? MaidAgentToolDetail.fromJson(
              Map<String, dynamic>.from(json['tool_detail'] as Map),
            )
          : null,
      permission: json['permission'] is Map
          ? MaidAgentPermissionRequest.fromJson(
              Map<String, dynamic>.from(json['permission'] as Map),
            )
          : null,
      durationMs: json['duration_ms'] is num
          ? (json['duration_ms'] as num).toInt()
          : null,
      ttftMs: (json['ttft_ms'] ?? json['ttftMs']) is num
          ? ((json['ttft_ms'] ?? json['ttftMs']) as num).toInt()
          : null,
      inputTokens: json['input_tokens'] is num
          ? (json['input_tokens'] as num).toInt()
          : null,
      outputTokens: json['output_tokens'] is num
          ? (json['output_tokens'] as num).toInt()
          : null,
      cachedTokens: json['cached_tokens'] is num
          ? (json['cached_tokens'] as num).toInt()
          : null,
      cacheHitRate: (json['cache_hit_rate'] ?? json['cacheHitRate']) is num
          ? ((json['cache_hit_rate'] ?? json['cacheHitRate']) as num).toDouble()
          : null,
      costUsd: json['cost_usd'] is num
          ? (json['cost_usd'] as num).toDouble()
          : null,
      model: _optionalString(json['model']),
    );
  }
}

@immutable
class MaidAgentEventPage {
  const MaidAgentEventPage({
    required this.events,
    required this.cursor,
    this.hud,
    this.state,
    this.commands = const [],
    this.session,
  });

  final List<MaidAgentEvent> events;
  final int cursor;
  final MaidAgentHud? hud;
  final MaidAgentSession? state;
  final List<MaidAgentSlashCommand> commands;

  /// Live session snapshot carried by daemon event pages.
  final MaidAgentSession? session;
}

@immutable
class MaidAgentFileEntry {
  const MaidAgentFileEntry({
    required this.path,
    required this.name,
    required this.isDir,
  });

  final String path;
  final String name;
  final bool isDir;

  factory MaidAgentFileEntry.fromJson(Map<String, dynamic> json) =>
      MaidAgentFileEntry(
        path: json['path']?.toString() ?? '',
        name: json['name']?.toString() ?? '',
        isDir: json['is_dir'] == true,
      );
}

@immutable
class MaidAgentFilePreview {
  const MaidAgentFilePreview({
    required this.path,
    required this.name,
    required this.size,
    required this.kind,
    this.mimeType,
    this.text,
    this.bytes,
    this.truncated = false,
  });

  final String path;
  final String name;
  final int size;

  /// `text`, `image` or `binary`.
  final String kind;
  final String? mimeType;
  final String? text;
  final Uint8List? bytes;
  final bool truncated;

  bool get isText => kind == 'text';
  bool get isImage => kind == 'image' && bytes != null;

  factory MaidAgentFilePreview.fromJson(Map<String, dynamic> json) {
    final base64 = _optionalString(json['data_base64']);
    return MaidAgentFilePreview(
      path: json['path']?.toString() ?? '',
      name: json['name']?.toString() ?? '',
      size: json['size'] is num ? (json['size'] as num).toInt() : 0,
      kind: json['kind']?.toString() ?? 'binary',
      mimeType: _optionalString(json['mime_type']),
      text: json['text']?.toString(),
      bytes: base64 == null ? null : base64Decode(base64),
      truncated: json['truncated'] == true,
    );
  }
}

/// One concrete model exposed by a live coding-agent CLI on a host.
@immutable
class MaidAgentModelOption {
  const MaidAgentModelOption({
    required this.id,
    this.displayName,
    this.provider,
    this.supportsReasoning = false,
    this.reasoningEfforts = const [],
    this.defaultReasoningEffort,
    this.contextWindow,
  });

  /// Canonical model identifier passed to `--model` (e.g. `openai/gpt-5.3-codex`).
  final String id;
  final String? displayName;
  final String? provider;
  final bool supportsReasoning;
  final List<String> reasoningEfforts;
  final String? defaultReasoningEffort;
  final int? contextWindow;

  String get label {
    final name = displayName?.trim();
    if (name != null && name.isNotEmpty) return name;
    return id;
  }
}

/// Live capabilities discovered by waking/probing an agent CLI on a host.
@immutable
class MaidAgentCapabilities {
  const MaidAgentCapabilities({
    required this.kind,
    required this.hostKey,
    required this.available,
    this.binaryPath,
    this.models = const [],
    this.defaultModel,
    this.defaultReasoningEffort,
    this.reasoningEfforts = const [],
    this.error,
    required this.loadedAt,
  });

  final MaidAgentKind kind;
  final String hostKey;
  final bool available;
  final String? binaryPath;
  final List<MaidAgentModelOption> models;
  final String? defaultModel;
  final String? defaultReasoningEffort;
  final List<String> reasoningEfforts;
  final String? error;
  final DateTime loadedAt;

  /// Returns the reasoning effort levels supported by [modelId], falling back
  /// to the agent-wide list when the specific model doesn't declare its own.
  List<String> effortsForModel(String? modelId) {
    if (modelId != null && modelId.isNotEmpty) {
      for (final option in models) {
        if (option.id == modelId || option.displayName == modelId) {
          if (option.reasoningEfforts.isNotEmpty) {
            return option.reasoningEfforts;
          }
          if (!option.supportsReasoning && reasoningEfforts.isEmpty) {
            return const [];
          }
          break;
        }
      }
    }
    return reasoningEfforts;
  }

  /// Returns the default reasoning effort for [modelId], if any.
  String? defaultEffortForModel(String? modelId) {
    if (modelId != null && modelId.isNotEmpty) {
      for (final option in models) {
        if (option.id == modelId || option.displayName == modelId) {
          if (option.defaultReasoningEffort != null) {
            return option.defaultReasoningEffort;
          }
          break;
        }
      }
    }
    return defaultReasoningEffort;
  }
}

/// One discovered host's sessions and the error that kept a host out.
@immutable
class MaidAgentScanResult {
  const MaidAgentScanResult({
    required this.sessions,
    this.hostErrors = const {},
    this.enabledServerIds = const {},
  });

  final List<MaidAgentSession> sessions;
  final Map<String, String> hostErrors;

  /// Server IDs whose MaidCafe daemon answered `/api/v1/agent/health` with
  /// `daemon.agent` enabled.
  final Set<int> enabledServerIds;
}

/// One changed file in a session's working tree.
@immutable
class MaidAgentGitFile {
  const MaidAgentGitFile({
    required this.path,
    required this.indexStatus,
    required this.workTreeStatus,
    this.additions = 0,
    this.deletions = 0,
  });

  final String path;
  final String indexStatus;
  final String workTreeStatus;
  final int additions;
  final int deletions;

  bool get isUntracked => indexStatus == '?' && workTreeStatus == '?';
  bool get isStaged =>
      indexStatus != ' ' && indexStatus != '?' && indexStatus.isNotEmpty;
  bool get isUnstaged =>
      workTreeStatus != ' ' &&
      workTreeStatus != '?' &&
      workTreeStatus.isNotEmpty;

  String get statusCode {
    if (isUntracked) return 'U';
    if (indexStatus == 'R' || workTreeStatus == 'R') return 'R';
    if (indexStatus == 'A') return 'A';
    if (indexStatus == 'D' || workTreeStatus == 'D') return 'D';
    if (indexStatus == 'M' || workTreeStatus == 'M') return 'M';
    final combined = '$indexStatus$workTreeStatus'.trim();
    return combined.isEmpty ? 'M' : combined[0];
  }
}

/// Git repository summary for a coding-agent session's working directory.
@immutable
class MaidAgentGitStatus {
  const MaidAgentGitStatus({
    required this.isGitRepo,
    this.branch,
    this.upstream,
    this.ahead = 0,
    this.behind = 0,
    this.isWorktree = false,
    this.files = const [],
    this.unavailableReason,
  });

  const MaidAgentGitStatus.notRepo()
    : isGitRepo = false,
      branch = null,
      upstream = null,
      ahead = 0,
      behind = 0,
      isWorktree = false,
      files = const [],
      unavailableReason = null;

  const MaidAgentGitStatus.unavailable(String reason)
    : isGitRepo = false,
      branch = null,
      upstream = null,
      ahead = 0,
      behind = 0,
      isWorktree = false,
      files = const [],
      unavailableReason = reason;

  factory MaidAgentGitStatus.fromDaemonJson(Map<String, dynamic> json) {
    final rawFiles = json['files'];
    final files = <MaidAgentGitFile>[];
    if (rawFiles is List) {
      for (final item in rawFiles) {
        if (item is! Map) continue;
        final map = Map<String, dynamic>.from(item);
        final path = map['path']?.toString() ?? '';
        if (path.isEmpty) continue;
        files.add(
          MaidAgentGitFile(
            path: path,
            indexStatus: map['index_status']?.toString() ?? ' ',
            workTreeStatus: map['work_tree_status']?.toString() ?? ' ',
            additions: map['additions'] is num
                ? (map['additions'] as num).toInt()
                : int.tryParse('${map['additions']}') ?? 0,
            deletions: map['deletions'] is num
                ? (map['deletions'] as num).toInt()
                : int.tryParse('${map['deletions']}') ?? 0,
          ),
        );
      }
    }
    final reason = _optionalString(json['unavailable_reason']);
    return MaidAgentGitStatus(
      isGitRepo: json['is_git_repo'] == true,
      branch: _optionalString(json['branch']),
      upstream: _optionalString(json['upstream']),
      ahead: json['ahead'] is num
          ? (json['ahead'] as num).toInt()
          : int.tryParse('${json['ahead']}') ?? 0,
      behind: json['behind'] is num
          ? (json['behind'] as num).toInt()
          : int.tryParse('${json['behind']}') ?? 0,
      isWorktree: json['is_worktree'] == true,
      files: files,
      unavailableReason: reason,
    );
  }

  final bool isGitRepo;
  final String? branch;
  final String? upstream;
  final int ahead;
  final int behind;
  final bool isWorktree;
  final List<MaidAgentGitFile> files;
  final String? unavailableReason;

  bool get hasChanges => files.isNotEmpty;
  int get totalAdditions => files.fold(0, (sum, f) => sum + f.additions);
  int get totalDeletions => files.fold(0, (sum, f) => sum + f.deletions);
}
