import 'dart:convert';

import 'package:flutter/foundation.dart';

enum MaidAgentKind { codex, claude, antigravity, opencode, pi, omp, unknown }

enum MaidAgentSource { local, ssh, daemon }

enum MaidAgentStatus { running, idle, waiting, exited, unknown }

/// How MaidKit drives or observes a session.
enum MaidAgentBackend { structured, tmux, daemon, process }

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

  Map<String, Object?> toJson() => {
    'name': name,
    'description': description,
    if (aliases.isNotEmpty) 'aliases': aliases,
    if (source != null) 'source': source,
  };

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

  /// Parses one entry of an omp/pi RPC `available_commands_update` catalog.
  factory MaidAgentSlashCommand.fromRpcJson(Map<String, dynamic> json) {
    final rawName = json['name']?.toString() ?? '';
    if (rawName.isEmpty) return const MaidAgentSlashCommand('/unknown', '');
    final input = json['input'];
    final hint = input is Map ? input['hint']?.toString() : null;
    final description = [
      json['description']?.toString().trim() ?? '',
      if (hint != null && hint.trim().isNotEmpty) hint.trim(),
    ].where((part) => part.isNotEmpty).join(' · ');
    return MaidAgentSlashCommand.fromJson({
      ...json,
      'name': rawName,
      'description': description,
    });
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

  Map<String, Object?> toJson() => {
    'content': content,
    'status': status,
    if (phase != null && phase!.isNotEmpty) 'phase': phase,
  };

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
  });

  final int? contextUsed;
  final int? contextWindow;
  final double? contextRatio;
  final List<MaidAgentTodoItem> todos;
  final int? queuedMessages;
  final double? tokensPerSecond;

  bool get hasAnything =>
      contextUsed != null ||
      contextWindow != null ||
      todos.isNotEmpty ||
      (queuedMessages ?? 0) > 0 ||
      tokensPerSecond != null;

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
  }) => MaidAgentHud(
    contextUsed: contextUsed ?? this.contextUsed,
    contextWindow: contextWindow ?? this.contextWindow,
    contextRatio: contextRatio ?? this.contextRatio,
    todos: todos ?? this.todos,
    queuedMessages: queuedMessages ?? this.queuedMessages,
    tokensPerSecond: tokensPerSecond ?? this.tokensPerSecond,
  );

  Map<String, Object?> toJson() => {
    if (contextUsed != null) 'context_used': contextUsed,
    if (contextWindow != null) 'context_window': contextWindow,
    if (contextRatio != null) 'context_ratio': contextRatio,
    if (todos.isNotEmpty) 'todos': [for (final todo in todos) todo.toJson()],
    if (queuedMessages != null) 'queued_messages': queuedMessages,
    if (tokensPerSecond != null) 'tokens_per_second': tokensPerSecond,
  };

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
    );
  }
}

/// One coding-agent session, wherever it was discovered.
///
/// [remoteId] is the identifier the transport understands (the daemon's
/// session id, or the `tmux:<base64>` / `proc:<pid>` id built over SSH or on
/// this machine); [id] is unique across hosts so the UI can select one.
@immutable
class MaidAgentSession {
  const MaidAgentSession({
    required this.id,
    required this.remoteId,
    required this.kind,
    required this.title,
    required this.source,
    required this.hostKey,
    required this.hostName,
    this.cwd,
    this.serverId,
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
    this.backend,
    this.providerSessionId,
    this.model,
    this.reasoningEffort,
    this.permissionMode = MaidAgentPermissionMode.standard,
    this.transcriptPath,
    this.hud,
  });

  final String id;
  final String remoteId;
  final MaidAgentKind kind;
  final String title;
  final MaidAgentSource source;

  /// Stable host identity: `local` or `server-<id>`.
  final String hostKey;
  final String hostName;
  final String? cwd;
  final int? serverId;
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
  final MaidAgentBackend? backend;
  final String? providerSessionId;
  final String? model;
  final String? reasoningEffort;
  final MaidAgentPermissionMode permissionMode;
  final String? transcriptPath;
  final MaidAgentHud? hud;

  MaidAgentBackend get effectiveBackend {
    if (backend != null) return backend!;
    if (source == MaidAgentSource.daemon) return MaidAgentBackend.daemon;
    if (tmuxSession != null && tmuxSession!.isNotEmpty) {
      return MaidAgentBackend.tmux;
    }
    return MaidAgentBackend.process;
  }

  bool get isStructured => effectiveBackend == MaidAgentBackend.structured;

  bool get isInteractive =>
      source == MaidAgentSource.daemon ||
      isStructured ||
      (tmuxSession != null && tmuxSession!.isNotEmpty && tmuxPane != null);
  bool get isReadOnly => !isInteractive && source != MaidAgentSource.daemon;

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
    String? transcriptPath,
    MaidAgentHud? hud,
    bool clearHud = false,
  }) => MaidAgentSession(
    id: id,
    remoteId: remoteId,
    kind: kind,
    title: title ?? this.title,
    source: source,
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
    transcriptPath: transcriptPath ?? this.transcriptPath,
    hud: clearHud ? null : (hud ?? this.hud),
  );

  Map<String, Object?> toJson() => {
    'id': id,
    'remoteId': remoteId,
    'kind': kind.name,
    'title': title,
    'source': source.name,
    'hostKey': hostKey,
    'hostName': hostName,
    if (cwd != null) 'cwd': cwd,
    if (serverId != null) 'serverId': serverId,
    'status': status.name,
    if (tmuxSession != null) 'tmuxSession': tmuxSession,
    if (tmuxPane != null) 'tmuxPane': tmuxPane,
    if (command != null) 'command': command,
    if (pid != null) 'pid': pid,
    if (attached) 'attached': attached,
    if (managed) 'managed': managed,
    if (supportsImages) 'supportsImages': supportsImages,
    if (updatedAt != null) 'updatedAt': updatedAt!.toIso8601String(),
    if (cursor != 0) 'cursor': cursor,
    if (backend != null) 'backend': backend!.name,
    if (providerSessionId != null) 'providerSessionId': providerSessionId,
    if (model != null) 'model': model,
    if (reasoningEffort != null) 'reasoningEffort': reasoningEffort,
    'permissionMode': permissionMode.name,
    if (transcriptPath != null) 'transcriptPath': transcriptPath,
    if (hud != null && hud!.hasAnything) 'hud': hud!.toJson(),
  };

  /// Restores a session saved by the app's own conversation store.
  factory MaidAgentSession.fromStoredJson(Map<String, dynamic> json) {
    final kind =
        MaidAgentKind.values.asNameMap()[json['kind']] ?? MaidAgentKind.unknown;
    final source =
        MaidAgentSource.values.asNameMap()[json['source']] ??
        MaidAgentSource.local;
    final status =
        MaidAgentStatus.values.asNameMap()[json['status']] ??
        MaidAgentStatus.idle;
    final backend = MaidAgentBackend.values.asNameMap()[json['backend']];
    final permissionMode =
        MaidAgentPermissionMode.values.asNameMap()[json['permissionMode']] ??
        MaidAgentPermissionMode.standard;
    return MaidAgentSession(
      id: json['id']?.toString() ?? '',
      remoteId: json['remoteId']?.toString() ?? '',
      kind: kind,
      title: json['title']?.toString() ?? '',
      source: source,
      hostKey: json['hostKey']?.toString() ?? 'local',
      hostName: json['hostName']?.toString() ?? '',
      cwd: _optionalString(json['cwd']),
      serverId: json['serverId'] is num
          ? (json['serverId'] as num).toInt()
          : null,
      status: status,
      tmuxSession: _optionalString(json['tmuxSession']),
      tmuxPane: _optionalString(json['tmuxPane']),
      command: _optionalString(json['command']),
      pid: json['pid'] is num ? (json['pid'] as num).toInt() : null,
      attached: json['attached'] == true,
      managed: json['managed'] == true,
      supportsImages: json['supportsImages'] == true,
      updatedAt: _parseDate(json['updatedAt']),
      cursor: json['cursor'] is num ? (json['cursor'] as num).toInt() : 0,
      backend: backend,
      providerSessionId: _optionalString(json['providerSessionId']),
      model: _optionalString(json['model']),
      reasoningEffort: _optionalString(json['reasoningEffort']),
      permissionMode: permissionMode,
      transcriptPath: _optionalString(json['transcriptPath']),
      hud: _optionalHud(json['hud']),
    );
  }

  factory MaidAgentSession.fromDaemonJson(
    Map<String, dynamic> json, {
    int? serverId,
    required String hostName,
    String? hostKey,
  }) {
    final remoteId = json['id']?.toString() ?? '';
    final resolvedHostKey =
        hostKey ?? (serverId == null ? 'local' : 'server-$serverId');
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
      id: '$resolvedHostKey:$remoteId',
      remoteId: remoteId,
      kind: kind,
      title: json['title']?.toString() ?? '',
      source: MaidAgentSource.daemon,
      hostKey: resolvedHostKey,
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
      model: _optionalString(json['model']),
      reasoningEffort: _optionalString(json['reasoning_effort']),
      providerSessionId: _optionalString(json['provider_session_id']),
      hud: _optionalHud(json['hud']),
    );
  }
}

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
    this.durationMs,
    this.inputTokens,
    this.outputTokens,
    this.cachedTokens,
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
  final int? durationMs;
  final int? inputTokens;
  final int? outputTokens;
  final int? cachedTokens;
  final double? costUsd;
  final String? model;

  bool get isTerminal => kind == MaidAgentEventKind.terminal;

  MaidAgentEvent copyWith({
    String? text,
    String? title,
    List<MaidAgentImage>? images,
    bool? streaming,
    String? toolInput,
    String? toolOutput,
    MaidAgentToolStatus? toolStatus,
    int? durationMs,
    int? inputTokens,
    int? outputTokens,
    int? cachedTokens,
    double? costUsd,
    String? model,
  }) => MaidAgentEvent(
    id: id,
    kind: kind,
    role: role,
    text: text ?? this.text,
    title: title ?? this.title,
    images: images ?? this.images,
    timestamp: timestamp,
    streaming: streaming ?? this.streaming,
    toolCallId: toolCallId,
    toolName: toolName,
    toolInput: toolInput ?? this.toolInput,
    toolOutput: toolOutput ?? this.toolOutput,
    toolStatus: toolStatus ?? this.toolStatus,
    durationMs: durationMs ?? this.durationMs,
    inputTokens: inputTokens ?? this.inputTokens,
    outputTokens: outputTokens ?? this.outputTokens,
    cachedTokens: cachedTokens ?? this.cachedTokens,
    costUsd: costUsd ?? this.costUsd,
    model: model ?? this.model,
  );

  Map<String, Object?> toJson() => {
    'id': id,
    'kind': kind.name,
    if (role != null) 'role': role,
    'text': text,
    if (title != null) 'title': title,
    if (images.isNotEmpty)
      'images': [
        for (final image in images)
          {
            'dataUrl': image.dataUrl,
            if (image.name != null) 'name': image.name,
          },
      ],
    if (timestamp != null) 'timestamp': timestamp!.toIso8601String(),
    if (streaming) 'streaming': true,
    if (toolCallId != null) 'toolCallId': toolCallId,
    if (toolName != null) 'toolName': toolName,
    if (toolInput != null) 'toolInput': toolInput,
    if (toolOutput != null) 'toolOutput': toolOutput,
    if (toolStatus != null) 'toolStatus': toolStatus!.name,
    if (durationMs != null) 'durationMs': durationMs,
    if (inputTokens != null) 'inputTokens': inputTokens,
    if (outputTokens != null) 'outputTokens': outputTokens,
    if (cachedTokens != null) 'cachedTokens': cachedTokens,
    if (costUsd != null) 'costUsd': costUsd,
    if (model != null) 'model': model,
  };

  /// Restores an event saved by the app's own conversation store.
  factory MaidAgentEvent.fromStoredJson(Map<String, dynamic> json) {
    final kind =
        MaidAgentEventKind.values.asNameMap()[json['kind']] ??
        MaidAgentEventKind.message;
    final images = <MaidAgentImage>[];
    final rawImages = json['images'];
    if (rawImages is List) {
      for (final item in rawImages) {
        if (item is! Map) continue;
        try {
          final dataUrl = item['dataUrl']?.toString() ?? '';
          images.add(
            MaidAgentImage.fromDataUrl(
              dataUrl,
              name: _optionalString(item['name']),
            ),
          );
        } catch (_) {
          // One malformed image must not discard the rest of the event.
        }
      }
    }
    return MaidAgentEvent(
      id: json['id']?.toString() ?? '',
      kind: kind,
      role: _optionalString(json['role']),
      text: json['text']?.toString() ?? '',
      title: _optionalString(json['title']),
      images: images,
      timestamp: _parseDate(json['timestamp']),
      streaming: json['streaming'] == true,
      toolCallId: _optionalString(json['toolCallId']),
      toolName: _optionalString(json['toolName']),
      toolInput: json['toolInput']?.toString(),
      toolOutput: json['toolOutput']?.toString(),
      toolStatus: MaidAgentToolStatus.values.asNameMap()[json['toolStatus']],
      durationMs: json['durationMs'] is num
          ? (json['durationMs'] as num).toInt()
          : null,
      inputTokens: json['inputTokens'] is num
          ? (json['inputTokens'] as num).toInt()
          : null,
      outputTokens: json['outputTokens'] is num
          ? (json['outputTokens'] as num).toInt()
          : null,
      cachedTokens: json['cachedTokens'] is num
          ? (json['cachedTokens'] as num).toInt()
          : null,
      costUsd: json['costUsd'] is num
          ? (json['costUsd'] as num).toDouble()
          : null,
      model: _optionalString(json['model']),
    );
  }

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
      durationMs: json['duration_ms'] is num
          ? (json['duration_ms'] as num).toInt()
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
  });

  final List<MaidAgentEvent> events;
  final int cursor;
  final MaidAgentHud? hud;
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
  });

  final List<MaidAgentSession> sessions;
  final Map<String, String> hostErrors;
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

/// Parses `git status --porcelain=v1 -b` plus `git diff --numstat` output.
MaidAgentGitStatus parseMaidAgentGitStatus({
  required String porcelain,
  String numstat = '',
  bool isWorktree = false,
}) {
  final stats = <String, (int, int)>{};
  for (final rawLine in const LineSplitter().convert(numstat)) {
    final parts = rawLine.split('\t');
    if (parts.length < 3) continue;
    final added = int.tryParse(parts[0]) ?? 0;
    final deleted = int.tryParse(parts[1]) ?? 0;
    final filePath = parts.sublist(2).join('\t').trim();
    if (filePath.isEmpty) continue;
    final prev = stats[filePath];
    stats[filePath] = prev == null
        ? (added, deleted)
        : (prev.$1 + added, prev.$2 + deleted);
  }

  String? branch;
  String? upstream;
  var ahead = 0;
  var behind = 0;
  final files = <MaidAgentGitFile>[];

  for (final rawLine in const LineSplitter().convert(porcelain)) {
    if (rawLine.isEmpty) continue;
    if (rawLine.startsWith('## ')) {
      final header = rawLine.substring(3).trim();
      final bracketIdx = header.indexOf(' [');
      final branchPart = bracketIdx >= 0
          ? header.substring(0, bracketIdx)
          : header;
      final trackPart = bracketIdx >= 0 ? header.substring(bracketIdx + 2) : '';
      if (branchPart.startsWith('No commits yet on ')) {
        branch = branchPart.substring('No commits yet on '.length).trim();
      } else if (branchPart.startsWith('HEAD (')) {
        branch = 'HEAD';
      } else {
        final dots = branchPart.indexOf('...');
        if (dots >= 0) {
          branch = branchPart.substring(0, dots).trim();
          upstream = branchPart.substring(dots + 3).trim();
        } else {
          branch = branchPart.trim();
        }
      }
      final aheadMatch = RegExp(r'ahead (\d+)').firstMatch(trackPart);
      final behindMatch = RegExp(r'behind (\d+)').firstMatch(trackPart);
      if (aheadMatch != null) ahead = int.tryParse(aheadMatch.group(1)!) ?? 0;
      if (behindMatch != null) {
        behind = int.tryParse(behindMatch.group(1)!) ?? 0;
      }
      continue;
    }
    if (rawLine.length < 4) continue;
    final indexStatus = rawLine[0];
    final workTreeStatus = rawLine[1];
    var path = rawLine.substring(3).trim();
    // Handle renames: `old -> new`
    final arrow = path.indexOf(' -> ');
    if (arrow >= 0) {
      path = path.substring(arrow + 4).trim();
    }
    if (path.startsWith('"') && path.endsWith('"') && path.length >= 2) {
      path = path.substring(1, path.length - 1);
    }
    if (path.isEmpty) continue;
    final counts = stats[path];
    files.add(
      MaidAgentGitFile(
        path: path,
        indexStatus: indexStatus,
        workTreeStatus: workTreeStatus,
        additions: counts?.$1 ?? 0,
        deletions: counts?.$2 ?? 0,
      ),
    );
  }

  return MaidAgentGitStatus(
    isGitRepo: true,
    branch: branch,
    upstream: upstream,
    ahead: ahead,
    behind: behind,
    isWorktree: isWorktree,
    files: files,
  );
}
