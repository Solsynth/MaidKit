import 'dart:convert';

import 'maidagent_models.dart';

const _claudeProjectDirCap = 200;

/// Exact port of Paseo's `providers/claude/project-dir.ts` encoding so MaidKit
/// resolves the same `~/.claude/projects/<encoded>` folder as Claude Code.
String claudeProjectDirEncode(String cwd) {
  final replaced = cwd.replaceAll(RegExp(r'[^a-zA-Z0-9]'), '-');
  if (replaced.length <= _claudeProjectDirCap) return replaced;
  var hash = 0;
  for (var i = 0; i < cwd.length; i++) {
    hash = ((hash << 5) - hash + cwd.codeUnitAt(i)) & 0xFFFFFFFF;
    if (hash >= 0x80000000) hash -= 0x100000000;
  }
  final suffix = hash.abs().toRadixString(36);
  return '${replaced.substring(0, _claudeProjectDirCap)}-$suffix';
}

/// Whether [kind] has a native headless JSONL streaming CLI protocol.
bool maidAgentSupportsStructured(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.claude ||
  MaidAgentKind.codex ||
  MaidAgentKind.opencode ||
  MaidAgentKind.pi ||
  MaidAgentKind.omp => true,
  MaidAgentKind.antigravity || MaidAgentKind.unknown => false,
};

/// Describes one structured CLI turn invocation.
class MaidAgentCliInvocation {
  const MaidAgentCliInvocation({required this.binary, required this.args});

  final String binary;
  final List<String> args;
}

/// Builds the native headless streaming CLI command for one turn.
MaidAgentCliInvocation buildStructuredTurnCommand({
  required MaidAgentKind kind,
  required String binary,
  required String prompt,
  required String cwd,
  String? providerSessionId,
  String? model,
  String? reasoningEffort,
  MaidAgentPermissionMode permissionMode = MaidAgentPermissionMode.standard,
}) {
  final cleanModel = model?.trim();
  final cleanEffort = reasoningEffort?.trim();
  final cleanSession = providerSessionId?.trim();
  switch (kind) {
    case MaidAgentKind.claude:
      final args = <String>[
        '-p',
        prompt,
        '--output-format',
        'stream-json',
        '--verbose',
      ];
      if (cleanSession != null && cleanSession.isNotEmpty) {
        args.addAll(['--resume', cleanSession]);
      }
      if (cleanModel != null && cleanModel.isNotEmpty) {
        args.addAll(['--model', cleanModel]);
      }
      if (cleanEffort != null && cleanEffort.isNotEmpty) {
        args.addAll(['--effort', cleanEffort]);
      }
      final modeFlag = switch (permissionMode) {
        MaidAgentPermissionMode.standard => null,
        MaidAgentPermissionMode.acceptEdits => 'acceptEdits',
        MaidAgentPermissionMode.plan => 'plan',
        MaidAgentPermissionMode.fullAccess => 'bypassPermissions',
      };
      if (modeFlag != null) {
        args.addAll(['--permission-mode', modeFlag]);
      }
      return MaidAgentCliInvocation(binary: binary, args: args);

    case MaidAgentKind.codex:
      final args = <String>['exec'];
      if (cleanSession != null && cleanSession.isNotEmpty) {
        args.addAll(['resume', '--json']);
        if (cleanModel != null && cleanModel.isNotEmpty) {
          args.addAll(['--model', cleanModel]);
        }
        if (cleanEffort != null && cleanEffort.isNotEmpty) {
          args.addAll(['-c', 'model_reasoning_effort=$cleanEffort']);
        }
        args.addAll([cleanSession, prompt]);
      } else {
        args.addAll(['--json', '--cd', cwd]);
        if (cleanModel != null && cleanModel.isNotEmpty) {
          args.addAll(['--model', cleanModel]);
        }
        if (cleanEffort != null && cleanEffort.isNotEmpty) {
          args.addAll(['-c', 'model_reasoning_effort=$cleanEffort']);
        }
        final sandbox = switch (permissionMode) {
          MaidAgentPermissionMode.standard => null,
          MaidAgentPermissionMode.acceptEdits => 'workspace-write',
          MaidAgentPermissionMode.plan => 'read-only',
          MaidAgentPermissionMode.fullAccess => 'danger-full-access',
        };
        if (sandbox != null) {
          args.addAll(['--sandbox', sandbox]);
        }
        args.add(prompt);
      }
      return MaidAgentCliInvocation(binary: binary, args: args);

    case MaidAgentKind.opencode:
      final args = <String>['run', '--format', 'json'];
      if (cleanSession != null && cleanSession.isNotEmpty) {
        args.addAll(['--session', cleanSession]);
      }
      if (cleanModel != null && cleanModel.isNotEmpty) {
        final modelWithVariant =
            (cleanEffort != null &&
                cleanEffort.isNotEmpty &&
                !cleanModel.contains('#'))
            ? '$cleanModel#$cleanEffort'
            : cleanModel;
        args.addAll(['--model', modelWithVariant]);
      }
      args.add(prompt);
      return MaidAgentCliInvocation(binary: binary, args: args);

    case MaidAgentKind.pi:
    case MaidAgentKind.omp:
      final args = <String>['--mode', 'json', '-p', prompt];
      if (cleanModel != null && cleanModel.isNotEmpty) {
        args.addAll(['--model', cleanModel]);
      }
      if (cleanEffort != null && cleanEffort.isNotEmpty) {
        args.addAll(['--thinking', cleanEffort]);
      }
      return MaidAgentCliInvocation(binary: binary, args: args);

    case MaidAgentKind.antigravity:
    case MaidAgentKind.unknown:
      throw UnsupportedError(
        'Structured streaming is not supported for ${kind.name}.',
      );
  }
}

/// Output of decoding one JSONL line from a coding-agent CLI or transcript.
class MaidAgentProtocolDelta {
  const MaidAgentProtocolDelta({
    this.append = const [],
    this.updates = const [],
    this.providerSessionId,
    this.model,
    this.cwd,
    this.title,
    this.todos,
    this.contextUsed,
  });

  /// New timeline events to append.
  final List<MaidAgentEvent> append;

  /// Updated versions of previously emitted events (matched by [MaidAgentEvent.id]).
  final List<MaidAgentEvent> updates;

  /// Discovered native provider session/thread id (for `--resume`).
  final String? providerSessionId;

  /// Discovered active model name.
  final String? model;

  /// Discovered working directory.
  final String? cwd;

  /// Auto-generated or updated conversation topic/title emitted by the agent.
  final String? title;

  /// Structured todo list update; null means unchanged, empty clears it.
  final List<MaidAgentTodoItem>? todos;

  /// Latest prompt/context token count reported by the agent.
  final int? contextUsed;

  bool get isEmpty =>
      append.isEmpty &&
      updates.isEmpty &&
      providerSessionId == null &&
      model == null &&
      cwd == null &&
      title == null &&
      todos == null &&
      contextUsed == null;
}

/// Stateful JSONL decoder for Claude Code, Codex, OpenCode, Pi and Oh My Pi.
///
/// Works identically for live streaming turns and on-disk transcript replay,
/// correlating tool calls with their results and formatting Paseo-style tool
/// titles (`Read lib/app.dart`, `Bash · flutter test`, etc.).
class MaidAgentProtocolDecoder {
  MaidAgentProtocolDecoder(this.kind);

  final MaidAgentKind kind;
  final Map<String, MaidAgentEvent> _toolsByCallId = {};
  int _seq = 0;

  String? providerSessionId;
  String? model;
  String? cwd;

  String _nextId(String prefix) => '$prefix-${++_seq}';

  /// Applies [delta] onto an existing [timeline] list in-place (appending new
  /// events and replacing matching event ids for in-place tool/stream updates).
  static void applyDelta(
    List<MaidAgentEvent> timeline,
    MaidAgentProtocolDelta delta,
  ) {
    for (final updated in delta.updates) {
      final index = timeline.indexWhere((e) => e.id == updated.id);
      if (index >= 0) {
        timeline[index] = updated;
      } else {
        timeline.add(updated);
      }
    }
    timeline.addAll(delta.append);
  }

  /// Decodes a complete JSONL transcript into a list of timeline events.
  List<MaidAgentEvent> decodeTranscript(String content) {
    final timeline = <MaidAgentEvent>[];
    for (final line in const LineSplitter().convert(content)) {
      final delta = decodeLine(line);
      if (!delta.isEmpty) applyDelta(timeline, delta);
    }
    return timeline;
  }

  /// Decodes a single JSONL line. Non-JSON lines are ignored gracefully.
  MaidAgentProtocolDelta decodeLine(String rawLine) {
    final trimmed = rawLine.trim();
    if (trimmed.isEmpty || !trimmed.startsWith('{')) {
      return const MaidAgentProtocolDelta();
    }
    final Object? decoded;
    try {
      decoded = jsonDecode(trimmed);
    } catch (_) {
      return const MaidAgentProtocolDelta();
    }
    if (decoded is! Map) return const MaidAgentProtocolDelta();
    final map = decoded.map((k, v) => MapEntry(k.toString(), v));

    return switch (kind) {
      MaidAgentKind.claude => _decodeClaude(map),
      MaidAgentKind.codex => _decodeCodex(map),
      MaidAgentKind.opencode => _decodeOpenCode(map),
      MaidAgentKind.pi || MaidAgentKind.omp => _decodePi(map),
      _ => _decodeGeneric(map),
    };
  }

  MaidAgentProtocolDelta _decodeClaude(Map<String, dynamic> map) {
    final type = map['type']?.toString();
    List<MaidAgentTodoItem>? todos;
    int? contextUsed;
    final ts = _parseTs(map['timestamp']);
    final sid = _str(map['session_id']) ?? _str(map['sessionId']);
    if (sid != null) providerSessionId = sid;
    final foundCwd = _str(map['cwd']);
    if (foundCwd != null) cwd = foundCwd;

    if (type == 'summary') {
      final summary = _str(map['summary']) ?? _str(map['title']);
      if (summary != null) {
        return MaidAgentProtocolDelta(providerSessionId: sid, title: summary);
      }
    }

    if (type == 'system') {
      final foundModel = _str(map['model']);
      if (foundModel != null) model = foundModel;
      return MaidAgentProtocolDelta(
        providerSessionId: sid,
        model: foundModel,
        cwd: foundCwd,
      );
    }

    if (type == 'assistant' || type == 'user') {
      final message = map['message'];
      if (message is! Map) {
        return MaidAgentProtocolDelta(providerSessionId: sid);
      }
      final msgMap = message.map((k, v) => MapEntry(k.toString(), v));
      final foundModel = _str(msgMap['model']);
      if (foundModel != null) model = foundModel;
      final content = msgMap['content'];
      final append = <MaidAgentEvent>[];
      final updates = <MaidAgentEvent>[];

      if (content is String && content.trim().isNotEmpty) {
        append.add(
          MaidAgentEvent(
            id: _str(map['uuid']) ?? _nextId(type!),
            kind: MaidAgentEventKind.message,
            role: type,
            text: content,
            timestamp: ts,
          ),
        );
      } else if (content is List) {
        for (final block in content) {
          if (block is! Map) continue;
          final b = block.map((k, v) => MapEntry(k.toString(), v));
          final bType = b['type']?.toString();
          if (bType == 'text') {
            final text = b['text']?.toString() ?? '';
            if (text.trim().isEmpty) continue;
            append.add(
              MaidAgentEvent(
                id: _nextId('msg'),
                kind: MaidAgentEventKind.message,
                role: type,
                text: text,
                timestamp: ts,
              ),
            );
          } else if (bType == 'thinking') {
            final thinking = b['thinking']?.toString() ?? '';
            if (thinking.trim().isEmpty) continue;
            append.add(
              MaidAgentEvent(
                id: _nextId('think'),
                kind: MaidAgentEventKind.thinking,
                role: 'assistant',
                text: thinking,
                timestamp: ts,
              ),
            );
          } else if (bType == 'tool_use') {
            final callId = _str(b['id']) ?? _nextId('call');
            final name = _str(b['name']) ?? 'tool';
            final input = b['input'];
            final event = MaidAgentEvent(
              id: 'tool:$callId',
              kind: MaidAgentEventKind.tool,
              role: 'assistant',
              title: summarizeToolCall(name, input),
              toolCallId: callId,
              toolName: name,
              toolInput: _prettyJson(input),
              toolStatus: MaidAgentToolStatus.running,
              timestamp: ts,
            );
            _toolsByCallId[callId] = event;
            append.add(event);
            todos = _todoFromToolInput(name, input) ?? todos;
          } else if (bType == 'tool_result') {
            final callId = _str(b['tool_use_id']);
            final isError = b['is_error'] == true;
            final output = _extractToolResultText(b['content']);
            final existing = callId == null ? null : _toolsByCallId[callId];
            if (existing != null) {
              final updated = existing.copyWith(
                toolOutput: output,
                toolStatus: isError
                    ? MaidAgentToolStatus.failed
                    : MaidAgentToolStatus.completed,
              );
              _toolsByCallId[callId!] = updated;
              updates.add(updated);
            } else if (output.isNotEmpty) {
              append.add(
                MaidAgentEvent(
                  id: _nextId('tool-res'),
                  kind: MaidAgentEventKind.tool,
                  role: 'tool',
                  title: isError ? 'Tool error' : 'Tool result',
                  toolOutput: output,
                  toolStatus: isError
                      ? MaidAgentToolStatus.failed
                      : MaidAgentToolStatus.completed,
                  timestamp: ts,
                ),
              );
            }
          }
        }
      }
      return MaidAgentProtocolDelta(
        append: append,
        updates: updates,
        providerSessionId: sid,
        model: foundModel,
        cwd: foundCwd,
        todos: todos,
        contextUsed: contextUsed,
      );
    }

    if (type == 'result') {
      final isError = map['is_error'] == true;
      final durationMs = _int(map['duration_ms']);
      final costUsd = _double(map['total_cost_usd']);
      final usage = map['usage'] is Map
          ? (map['usage'] as Map).map((k, v) => MapEntry(k.toString(), v))
          : const <String, dynamic>{};
      final inputTokens = _int(usage['input_tokens']);
      final outputTokens = _int(usage['output_tokens']);
      final cachedTokens =
          _int(usage['cache_read_input_tokens']) ??
          _int(usage['cache_creation_input_tokens']);
      final append = <MaidAgentEvent>[];
      if (isError) {
        final errText = _str(map['result']) ?? 'Agent turn failed.';
        append.add(
          MaidAgentEvent(
            id: _nextId('err'),
            kind: MaidAgentEventKind.error,
            text: errText,
            timestamp: ts,
          ),
        );
      }
      if (inputTokens != null) {
        var used = inputTokens;
        used += _int(usage['cache_read_input_tokens']) ?? 0;
        used += _int(usage['cache_creation_input_tokens']) ?? 0;
        contextUsed = used;
      }
      if (durationMs != null ||
          inputTokens != null ||
          outputTokens != null ||
          costUsd != null) {
        append.add(
          MaidAgentEvent(
            id: _nextId('metrics'),
            kind: MaidAgentEventKind.metrics,
            durationMs: durationMs,
            inputTokens: inputTokens,
            outputTokens: outputTokens,
            cachedTokens: cachedTokens,
            costUsd: costUsd,
            model: model,
            timestamp: ts,
          ),
        );
      }
      return MaidAgentProtocolDelta(
        append: append,
        providerSessionId: sid,
        contextUsed: contextUsed,
      );
    }

    return MaidAgentProtocolDelta(providerSessionId: sid);
  }

  MaidAgentProtocolDelta _decodeCodex(Map<String, dynamic> map) {
    final type = map['type']?.toString();
    final ts = _parseTs(map['timestamp']);
    List<MaidAgentTodoItem>? todos;
    int? contextUsed;

    // 1. Live `codex exec --json` ThreadEvent stream
    if (type == 'thread.started') {
      final tid = _str(map['thread_id']);
      if (tid != null) providerSessionId = tid;
      return MaidAgentProtocolDelta(providerSessionId: tid);
    }

    if (type == 'item.started' ||
        type == 'item.updated' ||
        type == 'item.completed') {
      final rawItem = map['item'];
      if (rawItem is! Map) return const MaidAgentProtocolDelta();
      final item = rawItem.map((k, v) => MapEntry(k.toString(), v));
      final itemType = item['type']?.toString();
      final itemId = _str(item['id']) ?? _nextId('codex');
      final isDone = type == 'item.completed';

      if (itemType == 'agent_message') {
        final text = item['text']?.toString() ?? '';
        if (text.trim().isEmpty) return const MaidAgentProtocolDelta();
        final event = MaidAgentEvent(
          id: 'codex-msg:$itemId',
          kind: MaidAgentEventKind.message,
          role: 'assistant',
          text: text,
          streaming: !isDone,
          timestamp: ts,
        );
        return type == 'item.started'
            ? MaidAgentProtocolDelta(append: [event])
            : MaidAgentProtocolDelta(updates: [event]);
      }

      if (itemType == 'reasoning') {
        final text = item['text']?.toString() ?? '';
        if (text.trim().isEmpty) return const MaidAgentProtocolDelta();
        final event = MaidAgentEvent(
          id: 'codex-think:$itemId',
          kind: MaidAgentEventKind.thinking,
          role: 'assistant',
          text: text,
          streaming: !isDone,
          timestamp: ts,
        );
        return type == 'item.started'
            ? MaidAgentProtocolDelta(append: [event])
            : MaidAgentProtocolDelta(updates: [event]);
      }

      if (itemType == 'command_execution') {
        final cmd = _str(item['command']) ?? 'command';
        final output = item['aggregated_output']?.toString() ?? '';
        final exitCode = _int(item['exit_code']);
        final status = !isDone
            ? MaidAgentToolStatus.running
            : (exitCode == null || exitCode == 0)
            ? MaidAgentToolStatus.completed
            : MaidAgentToolStatus.failed;
        final event = MaidAgentEvent(
          id: 'tool:$itemId',
          kind: MaidAgentEventKind.tool,
          role: 'assistant',
          title: 'Bash · ${_truncate(cmd, 64)}',
          toolCallId: itemId,
          toolName: 'Bash',
          toolInput: cmd,
          toolOutput: output.isEmpty ? null : output,
          toolStatus: status,
          timestamp: ts,
        );
        final existed = _toolsByCallId.containsKey(itemId);
        _toolsByCallId[itemId] = event;
        return existed
            ? MaidAgentProtocolDelta(updates: [event])
            : MaidAgentProtocolDelta(append: [event]);
      }

      if (itemType == 'file_change') {
        final changes = item['changes'];
        final summaryLines = <String>[];
        if (changes is List) {
          for (final c in changes) {
            if (c is Map) {
              final kindLabel = c['kind']?.toString() ?? 'update';
              final path = c['path']?.toString() ?? '';
              if (path.isNotEmpty) summaryLines.add('$kindLabel $path');
            }
          }
        }
        final first = summaryLines.isEmpty
            ? 'file changes'
            : summaryLines.first;
        final event = MaidAgentEvent(
          id: 'tool:$itemId',
          kind: MaidAgentEventKind.tool,
          role: 'assistant',
          title: 'Edit · ${_truncate(first, 60)}',
          toolCallId: itemId,
          toolName: 'Edit',
          toolOutput: summaryLines.join('\n'),
          toolStatus: isDone
              ? MaidAgentToolStatus.completed
              : MaidAgentToolStatus.running,
          timestamp: ts,
        );
        final existed = _toolsByCallId.containsKey(itemId);
        _toolsByCallId[itemId] = event;
        return existed
            ? MaidAgentProtocolDelta(updates: [event])
            : MaidAgentProtocolDelta(append: [event]);
      }

      if (itemType == 'mcp_tool_call') {
        final tool = _str(item['tool']) ?? 'mcp_tool';
        final server = _str(item['server']);
        final name = server == null ? tool : '$server/$tool';
        final err = item['error']?.toString();
        final event = MaidAgentEvent(
          id: 'tool:$itemId',
          kind: MaidAgentEventKind.tool,
          role: 'assistant',
          title: summarizeToolCall(name, item['arguments']),
          toolCallId: itemId,
          toolName: name,
          toolInput: _prettyJson(item['arguments']),
          toolOutput: err ?? _prettyJson(item['result']),
          toolStatus: !isDone
              ? MaidAgentToolStatus.running
              : err != null
              ? MaidAgentToolStatus.failed
              : MaidAgentToolStatus.completed,
          timestamp: ts,
        );
        final existed = _toolsByCallId.containsKey(itemId);
        _toolsByCallId[itemId] = event;
        return existed
            ? MaidAgentProtocolDelta(updates: [event])
            : MaidAgentProtocolDelta(append: [event]);
      }

      if (itemType == 'todo_list') {
        final items = item['items'];
        final lines = <String>[];
        final parsedTodos = <MaidAgentTodoItem>[];
        if (items is List) {
          for (final entry in items) {
            if (entry is Map) {
              final done = entry['completed'] == true;
              final label = entry['text']?.toString() ?? '';
              if (label.isNotEmpty) {
                lines.add('${done ? "[x]" : "[ ]"} $label');
                parsedTodos.add(
                  MaidAgentTodoItem(
                    content: label,
                    status: done ? 'completed' : 'pending',
                  ),
                );
              }
            }
          }
        }
        todos = parsedTodos;
        final event = MaidAgentEvent(
          id: 'todo:$itemId',
          kind: MaidAgentEventKind.todo,
          title: 'Plan',
          text: lines.join('\n'),
          timestamp: ts,
        );
        return type == 'item.started'
            ? MaidAgentProtocolDelta(append: [event], todos: todos)
            : MaidAgentProtocolDelta(updates: [event], todos: todos);
      }
    }

    if (type == 'turn.completed') {
      final usage = map['usage'] is Map
          ? (map['usage'] as Map).map((k, v) => MapEntry(k.toString(), v))
          : const <String, dynamic>{};
      final inputTokens = _int(usage['input_tokens']);
      final cachedTokens = _int(usage['cached_input_tokens']);
      final outputTokens = _int(usage['output_tokens']);
      if (inputTokens != null) contextUsed = inputTokens;
      if (inputTokens != null || outputTokens != null) {
        return MaidAgentProtocolDelta(
          append: [
            MaidAgentEvent(
              id: _nextId('metrics'),
              kind: MaidAgentEventKind.metrics,
              inputTokens: inputTokens,
              cachedTokens: cachedTokens,
              outputTokens: outputTokens,
              model: model,
              timestamp: ts,
            ),
          ],
          contextUsed: contextUsed,
        );
      }
      if (contextUsed != null) {
        return MaidAgentProtocolDelta(contextUsed: contextUsed);
      }
    }

    if (type == 'turn.failed' || type == 'error') {
      final message =
          _str(map['message']) ??
          (map['error'] is Map
              ? _str((map['error'] as Map)['message'])
              : null) ??
          'Codex turn failed.';
      return MaidAgentProtocolDelta(
        append: [
          MaidAgentEvent(
            id: _nextId('err'),
            kind: MaidAgentEventKind.error,
            text: message,
            timestamp: ts,
          ),
        ],
      );
    }

    // 2. Codex rollout JSONL transcript (`~/.codex/sessions/.../rollout-*.jsonl`)
    if (type == 'session_meta') {
      final payload = map['payload'];
      if (payload is Map) {
        final sid = _str(payload['id']);
        final foundCwd = _str(payload['cwd']);
        final foundTitle = _str(payload['title']) ?? _str(payload['name']);
        if (sid != null) providerSessionId = sid;
        if (foundCwd != null) cwd = foundCwd;
        return MaidAgentProtocolDelta(
          providerSessionId: sid,
          cwd: foundCwd,
          title: foundTitle,
        );
      }
    }

    if (type == 'response_item') {
      final rawPayload = map['payload'];
      if (rawPayload is! Map) return const MaidAgentProtocolDelta();
      final payload = rawPayload.map((k, v) => MapEntry(k.toString(), v));
      final pType = payload['type']?.toString();
      if (pType == 'message') {
        final role = _str(payload['role']) ?? 'assistant';
        final text = _extractCodexContent(payload['content']);
        if (text.trim().isEmpty) return const MaidAgentProtocolDelta();
        return MaidAgentProtocolDelta(
          append: [
            MaidAgentEvent(
              id: _nextId('msg'),
              kind: MaidAgentEventKind.message,
              role: role,
              text: text,
              timestamp: ts,
            ),
          ],
        );
      }
      if (pType == 'reasoning') {
        final summary = payload['summary'];
        final parts = <String>[];
        if (summary is List) {
          for (final s in summary) {
            if (s is Map && s['text'] != null) parts.add(s['text'].toString());
          }
        }
        final text = parts.join('\n').trim();
        if (text.isEmpty) return const MaidAgentProtocolDelta();
        return MaidAgentProtocolDelta(
          append: [
            MaidAgentEvent(
              id: _nextId('think'),
              kind: MaidAgentEventKind.thinking,
              role: 'assistant',
              text: text,
              timestamp: ts,
            ),
          ],
        );
      }
      if (pType == 'function_call') {
        final callId = _str(payload['call_id']) ?? _nextId('call');
        final name = _str(payload['name']) ?? 'tool';
        final rawArgs = payload['arguments']?.toString();
        Object? parsedArgs = rawArgs;
        if (rawArgs != null && rawArgs.trim().startsWith('{')) {
          try {
            parsedArgs = jsonDecode(rawArgs);
          } catch (_) {}
        }
        final event = MaidAgentEvent(
          id: 'tool:$callId',
          kind: MaidAgentEventKind.tool,
          role: 'assistant',
          title: summarizeToolCall(name, parsedArgs),
          toolCallId: callId,
          toolName: name,
          toolInput: _prettyJson(parsedArgs),
          toolStatus: MaidAgentToolStatus.running,
          timestamp: ts,
        );
        _toolsByCallId[callId] = event;
        return MaidAgentProtocolDelta(append: [event]);
      }
      if (pType == 'function_call_output') {
        final callId = _str(payload['call_id']);
        final output = payload['output']?.toString() ?? '';
        final existing = callId == null ? null : _toolsByCallId[callId];
        if (existing != null) {
          final updated = existing.copyWith(
            toolOutput: output,
            toolStatus: MaidAgentToolStatus.completed,
          );
          _toolsByCallId[callId!] = updated;
          return MaidAgentProtocolDelta(updates: [updated]);
        }
      }
    }

    return const MaidAgentProtocolDelta();
  }

  MaidAgentProtocolDelta _decodeOpenCode(Map<String, dynamic> map) {
    final type = map['type']?.toString();
    List<MaidAgentTodoItem>? todos;
    int? contextUsed;
    final sid = _str(map['sessionID']) ?? _str(map['session_id']);
    if (sid != null) providerSessionId = sid;
    final foundTitle =
        _str(map['title']) ??
        (map['info'] is Map ? _str((map['info'] as Map)['title']) : null) ??
        (map['properties'] is Map && (map['properties'] as Map)['info'] is Map
            ? _str(((map['properties'] as Map)['info'] as Map)['title'])
            : null);
    final ts = _parseTs(map['timestamp']);
    if (foundTitle != null &&
        (type == 'session.updated' ||
            type == 'session' ||
            type == 'session_info')) {
      return MaidAgentProtocolDelta(providerSessionId: sid, title: foundTitle);
    }
    final part = map['part'] is Map
        ? (map['part'] as Map).map((k, v) => MapEntry(k.toString(), v))
        : const <String, dynamic>{};

    if (type == 'text') {
      final text = _str(part['text']) ?? _str(map['text']) ?? '';
      if (text.isEmpty) return MaidAgentProtocolDelta(providerSessionId: sid);
      return MaidAgentProtocolDelta(
        providerSessionId: sid,
        append: [
          MaidAgentEvent(
            id: _str(part['id']) ?? _nextId('msg'),
            kind: MaidAgentEventKind.message,
            role: 'assistant',
            text: text,
            timestamp: ts,
          ),
        ],
      );
    }
    if (type == 'reasoning') {
      final text = _str(part['text']) ?? '';
      if (text.isEmpty) return MaidAgentProtocolDelta(providerSessionId: sid);
      return MaidAgentProtocolDelta(
        providerSessionId: sid,
        append: [
          MaidAgentEvent(
            id: _str(part['id']) ?? _nextId('think'),
            kind: MaidAgentEventKind.thinking,
            role: 'assistant',
            text: text,
            timestamp: ts,
          ),
        ],
      );
    }
    if (type == 'tool_use') {
      final callId =
          _str(part['callID']) ?? _str(part['id']) ?? _nextId('call');
      final name = _str(part['tool']) ?? 'tool';
      final state = part['state'] is Map
          ? (part['state'] as Map).map((k, v) => MapEntry(k.toString(), v))
          : const <String, dynamic>{};
      final statusStr = state['status']?.toString();
      final status = switch (statusStr) {
        'completed' => MaidAgentToolStatus.completed,
        'error' => MaidAgentToolStatus.failed,
        _ => MaidAgentToolStatus.running,
      };
      final event = MaidAgentEvent(
        id: 'tool:$callId',
        kind: MaidAgentEventKind.tool,
        role: 'assistant',
        title: summarizeToolCall(name, state['input']),
        toolCallId: callId,
        toolName: name,
        toolInput: _prettyJson(state['input']),
        toolOutput: _str(state['output']) ?? _str(state['error']),
        toolStatus: status,
        timestamp: ts,
      );
      final existed = _toolsByCallId.containsKey(callId);
      _toolsByCallId[callId] = event;
      todos = _todoFromToolInput(name, state['input']) ?? todos;
      return existed
          ? MaidAgentProtocolDelta(
              updates: [event],
              providerSessionId: sid,
              todos: todos,
            )
          : MaidAgentProtocolDelta(
              append: [event],
              providerSessionId: sid,
              todos: todos,
            );
    }
    if (type == 'step_finish') {
      final tokens = part['tokens'] is Map
          ? (part['tokens'] as Map).map((k, v) => MapEntry(k.toString(), v))
          : const <String, dynamic>{};
      final cost = _double(part['cost']);
      contextUsed = _contextUsedFromTokens(tokens);
      return MaidAgentProtocolDelta(
        providerSessionId: sid,
        contextUsed: contextUsed,
        append: [
          MaidAgentEvent(
            id: _nextId('metrics'),
            kind: MaidAgentEventKind.metrics,
            inputTokens: _int(tokens['input']),
            outputTokens: _int(tokens['output']),
            costUsd: cost,
            timestamp: ts,
          ),
        ],
      );
    }
    return _decodeGeneric(map);
  }

  MaidAgentProtocolDelta _decodePi(Map<String, dynamic> map) {
    final type = map['type']?.toString();
    final ts = _parseTs(map['timestamp']);
    List<MaidAgentTodoItem>? todos;
    int? contextUsed;
    if (type == 'session_info' ||
        type == 'session_name' ||
        type == 'title_updated') {
      final name =
          _str(map['name']) ?? _str(map['title']) ?? _str(map['sessionName']);
      if (name != null) return MaidAgentProtocolDelta(title: name);
    }
    if (type == 'message_end' || type == 'message_update') {
      final msg = map['message'];
      if (msg is Map) {
        final role = _str(msg['role']) ?? 'assistant';
        final content = msg['content'];
        // Pi / Oh My Pi emit a tool call's result as its own `toolResult`
        // message. It belongs to the tool card, not to the assistant's reply,
        // so attach it to the call (when one is open) and never render its
        // text as agent output.
        if (role == 'toolResult' || role == 'tool_result' || role == 'tool') {
          if (type == 'message_end') {
            final callId =
                _str(msg['toolCallId']) ??
                _str(msg['tool_call_id']) ??
                _str(msg['toolUseId']);
            final existing = callId == null ? null : _toolsByCallId[callId];
            if (callId != null && existing != null) {
              final resultText = _extractToolResultText(content);
              final updated = existing.copyWith(
                toolOutput: resultText.trim().isEmpty ? null : resultText,
                toolStatus: msg['isError'] == true
                    ? MaidAgentToolStatus.failed
                    : MaidAgentToolStatus.completed,
              );
              _toolsByCallId[callId] = updated;
              return MaidAgentProtocolDelta(updates: [updated]);
            }
          }
          return const MaidAgentProtocolDelta();
        }
        final append = <MaidAgentEvent>[];
        if (content is List) {
          for (final block in content) {
            if (block is! Map) continue;
            final bType = block['type']?.toString();
            if (bType == 'text') {
              final text = block['text']?.toString() ?? '';
              if (text.trim().isNotEmpty && type == 'message_end') {
                append.add(
                  MaidAgentEvent(
                    id: _nextId('msg'),
                    kind: MaidAgentEventKind.message,
                    role: role,
                    text: text,
                    timestamp: ts,
                  ),
                );
              }
            } else if (bType == 'thinking' && type == 'message_end') {
              final text = block['thinking']?.toString() ?? '';
              if (text.trim().isNotEmpty) {
                append.add(
                  MaidAgentEvent(
                    id: _nextId('think'),
                    kind: MaidAgentEventKind.thinking,
                    role: role,
                    text: text,
                    timestamp: ts,
                  ),
                );
              }
            }
          }
        }
        final usage = msg['usage'] ?? msg['tokens'];
        if (usage is Map) {
          contextUsed = _contextUsedFromTokens(
            usage.map((k, v) => MapEntry(k.toString(), v)),
          );
        }
        return MaidAgentProtocolDelta(
          append: append,
          todos: todos,
          contextUsed: contextUsed,
        );
      }
    }
    if (type == 'tool_execution_start' ||
        type == 'tool_execution_update' ||
        type == 'tool_execution_end') {
      final callId = _str(map['toolCallId']) ?? _nextId('call');
      final name = _str(map['toolName']) ?? 'tool';
      final isStart = type == 'tool_execution_start';
      final isEnd = type == 'tool_execution_end';
      final isError = map['isError'] == true;
      final existing = _toolsByCallId[callId];
      final rawOutput = isStart
          ? null
          : _extractPiToolResult(isEnd ? map['result'] : map['partialResult']);
      final event =
          (existing ??
                  MaidAgentEvent(
                    id: 'tool:$callId',
                    kind: MaidAgentEventKind.tool,
                    role: 'assistant',
                    title: summarizeToolCall(name, map['args']),
                    toolCallId: callId,
                    toolName: name,
                    toolInput: _prettyJson(map['args']),
                    timestamp: ts,
                  ))
              .copyWith(
                toolOutput: rawOutput,
                toolStatus: !isEnd
                    ? MaidAgentToolStatus.running
                    : isError
                    ? MaidAgentToolStatus.failed
                    : MaidAgentToolStatus.completed,
              );
      _toolsByCallId[callId] = event;
      if (isEnd) {
        todos = _todoFromToolResult(name, map['result']) ?? todos;
      }
      return existing != null
          ? MaidAgentProtocolDelta(updates: [event], todos: todos)
          : MaidAgentProtocolDelta(append: [event], todos: todos);
    }
    return _decodeGeneric(map);
  }

  /// Extracts readable text from a Pi/omp tool result payload, falling back to
  /// pretty-printed JSON for results that carry only structured details.
  String? _extractPiToolResult(Object? result) {
    if (result == null) return null;
    if (result is String) return result;
    if (result is Map) {
      final content = result['content'];
      if (content != null) {
        final text = _extractToolResultText(content);
        if (text.trim().isNotEmpty) return text;
      }
    }
    if (result is List) {
      final text = _extractToolResultText(result);
      if (text.trim().isNotEmpty) return text;
    }
    return _prettyJson(result);
  }

  MaidAgentProtocolDelta _decodeGeneric(Map<String, dynamic> map) {
    final text = _str(map['text']) ?? _str(map['content']);
    if (text == null) return const MaidAgentProtocolDelta();
    return MaidAgentProtocolDelta(
      append: [
        MaidAgentEvent(
          id: _nextId('msg'),
          kind: MaidAgentEventKind.message,
          role: _str(map['role']) ?? 'assistant',
          text: text,
          timestamp: _parseTs(map['timestamp']),
        ),
      ],
    );
  }
}

MaidAgentTodoItem? _todoItemFromMap(Map<String, dynamic> map) {
  final content = _str(
    map['content'] ?? map['text'] ?? map['title'] ?? map['task'],
  );
  if (content == null) return null;
  final rawStatus = (map['status']?.toString() ?? '').toLowerCase();
  final status = map['completed'] == true
      ? 'completed'
      : switch (rawStatus) {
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
    content: content,
    status: status,
    phase: _str(map['phase'] ?? map['group']),
  );
}

List<MaidAgentTodoItem>? _parseTodoItems(Object? raw) {
  if (raw is! List) return null;
  final items = <MaidAgentTodoItem>[];
  for (final entry in raw) {
    if (entry is! Map) continue;
    final map = entry.map((k, v) => MapEntry(k.toString(), v));
    final tasks = map['tasks'];
    if (tasks is List) {
      final phase = _str(map['name'] ?? map['title'] ?? map['phase']);
      for (final task in tasks) {
        if (task is! Map) continue;
        final item = _todoItemFromMap({
          ...task.map((k, v) => MapEntry(k.toString(), v)),
          'phase': ?phase,
        });
        if (item != null) items.add(item);
      }
      continue;
    }
    final item = _todoItemFromMap(map);
    if (item != null) items.add(item);
  }
  return items;
}

List<MaidAgentTodoItem>? _todoFromToolInput(String name, Object? input) {
  final lower = name.toLowerCase();
  if (!lower.contains('todo') && !lower.contains('plan')) return null;
  if (input is! Map) return null;
  for (final key in const ['todos', 'items', 'tasks', 'phases']) {
    final parsed = _parseTodoItems(input[key]);
    if (parsed != null) return parsed;
  }
  return null;
}

List<MaidAgentTodoItem>? _todoFromToolResult(String name, Object? result) {
  final lower = name.toLowerCase();
  if (!lower.contains('todo') && !lower.contains('plan')) return null;
  if (result is! Map) return null;
  final details = result['details'];
  if (details is! Map) return null;
  for (final key in const ['phases', 'todos', 'items', 'tasks']) {
    final parsed = _parseTodoItems(details[key]);
    if (parsed != null) return parsed;
  }
  return null;
}

int? _contextUsedFromTokens(Map<String, dynamic> tokens) {
  final input = _int(tokens['input'] ?? tokens['prompt_tokens']);
  var cacheRead = _int(tokens['cacheRead'] ?? tokens['cache_read']);
  var cacheWrite = _int(tokens['cacheWrite'] ?? tokens['cache_write']);
  final cache = tokens['cache'];
  if (cache is Map) {
    cacheRead ??= _int(cache['read']);
    cacheWrite ??= _int(cache['write']);
  }
  if (input == null && cacheRead == null && cacheWrite == null) {
    return _int(tokens['used'] ?? tokens['total']);
  }
  return (input ?? 0) + (cacheRead ?? 0) + (cacheWrite ?? 0);
}

/// Builds a concise Paseo-style one-line summary for a tool invocation.
String summarizeToolCall(String name, Object? input) {
  if (input is Map) {
    final m = input.map((k, v) => MapEntry(k.toString(), v));
    final path =
        _str(m['file_path']) ??
        _str(m['path']) ??
        _str(m['target_file']) ??
        _str(m['notebook_path']);
    if (path != null) return '$name · ${_shortFile(path)}';
    final command = _str(m['command']) ?? _str(m['cmd']);
    if (command != null) return '$name · ${_truncate(command, 56)}';
    final pattern = _str(m['pattern']) ?? _str(m['query']) ?? _str(m['glob']);
    if (pattern != null) return '$name · ${_truncate(pattern, 48)}';
    final url = _str(m['url']);
    if (url != null) return '$name · ${_truncate(url, 56)}';
  }
  return name;
}

String _extractToolResultText(Object? content) {
  if (content == null) return '';
  if (content is String) return content;
  if (content is List) {
    final parts = <String>[];
    for (final item in content) {
      if (item is String) {
        parts.add(item);
      } else if (item is Map && item['text'] != null) {
        parts.add(item['text'].toString());
      }
    }
    return parts.join('\n');
  }
  return _prettyJson(content) ?? '';
}

String _extractCodexContent(Object? content) {
  if (content is String) return content;
  if (content is List) {
    final parts = <String>[];
    for (final item in content) {
      if (item is Map) {
        final t = item['text']?.toString();
        if (t != null && t.isNotEmpty) parts.add(t);
      }
    }
    return parts.join('\n');
  }
  return '';
}

String? _prettyJson(Object? value) {
  if (value == null) return null;
  if (value is String) return value;
  try {
    return const JsonEncoder.withIndent('  ').convert(value);
  } catch (_) {
    return value.toString();
  }
}

String? _str(Object? v) {
  final s = v?.toString().trim();
  return s == null || s.isEmpty ? null : s;
}

int? _int(Object? v) =>
    v is num ? v.toInt() : int.tryParse(v?.toString() ?? '');

double? _double(Object? v) =>
    v is num ? v.toDouble() : double.tryParse(v?.toString() ?? '');

DateTime? _parseTs(Object? v) {
  if (v == null) return null;
  if (v is num) {
    final ms = v > 1e12 ? v.toInt() : (v * 1000).toInt();
    return DateTime.fromMillisecondsSinceEpoch(ms);
  }
  return DateTime.tryParse(v.toString())?.toLocal();
}

String _shortFile(String path) {
  final parts = path.split('/').where((p) => p.isNotEmpty).toList();
  if (parts.length <= 2) return path;
  return '${parts[parts.length - 2]}/${parts.last}';
}

String _truncate(String value, int max) {
  final singleLine = value.replaceAll(RegExp(r'\s+'), ' ').trim();
  if (singleLine.length <= max) return singleLine;
  return '${singleLine.substring(0, max - 1)}…';
}
