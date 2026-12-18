import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'maidagent_models.dart';

/// One structured agent conversation captured so it can be reopened after the
/// runtime or the app restarts.
@immutable
class MaidAgentStoredConversation {
  const MaidAgentStoredConversation({
    required this.session,
    required this.events,
    this.commands = const [],
  });

  final MaidAgentSession session;
  final List<MaidAgentEvent> events;

  /// Last published slash-command catalog, so custom commands show immediately
  /// on reopen before the RPC process publishes a fresh one.
  final List<MaidAgentSlashCommand> commands;

  Map<String, dynamic> toJson() => {
    'version': 1,
    'session': session.toJson(),
    'events': [for (final event in events) event.toJson()],
    if (commands.isNotEmpty)
      'commands': [for (final command in commands) command.toJson()],
  };

  static MaidAgentStoredConversation? fromJson(Map<String, dynamic> json) {
    final sessionMap = json['session'];
    if (sessionMap is! Map) return null;
    final session = MaidAgentSession.fromStoredJson(
      sessionMap.map((k, v) => MapEntry(k.toString(), v)),
    );
    if (session.id.isEmpty) return null;
    final events = <MaidAgentEvent>[];
    final rawEvents = json['events'];
    if (rawEvents is List) {
      for (final item in rawEvents) {
        if (item is! Map) continue;
        try {
          final event = MaidAgentEvent.fromStoredJson(
            item.map((k, v) => MapEntry(k.toString(), v)),
          );
          if (event.id.isNotEmpty) events.add(event);
        } catch (_) {
          // One malformed event must not discard the rest of the history.
        }
      }
    }
    final commands = <MaidAgentSlashCommand>[];
    final rawCommands = json['commands'];
    if (rawCommands is List) {
      for (final item in rawCommands) {
        if (item is! Map) continue;
        try {
          commands.add(
            MaidAgentSlashCommand.fromJson(
              item.map((k, v) => MapEntry(k.toString(), v)),
            ),
          );
        } catch (_) {
          // Ignore one malformed command.
        }
      }
    }
    return MaidAgentStoredConversation(
      session: session,
      events: events,
      commands: commands,
    );
  }
}

/// File-backed store for MaidAgent structured conversations.
///
/// Each conversation is one JSON file under
/// `<application support>/maidagent_conversations/`, named by its session id
/// encoded as base64url. Writes go through a temp file and rename so a crash
/// mid-write never truncates a saved conversation. A browser has no
/// filesystem, so there the JSON stays in memory for the session.
class MaidAgentConversationStore {
  MaidAgentConversationStore({Directory? directory})
    : _directoryOverride = directory;

  /// Overrides the default internal-storage location, used by tests.
  final Directory? _directoryOverride;

  static const String _folderName = 'maidagent_conversations';

  final Map<String, String> _memoryFiles = {};

  Future<Directory?> _directory() async {
    if (kIsWeb) return null;
    try {
      final base = _directoryOverride ?? await getApplicationSupportDirectory();
      final dir = Directory('${base.path}/$_folderName');
      if (!await dir.exists()) await dir.create(recursive: true);
      return dir;
    } catch (_) {
      return null;
    }
  }

  String _fileName(String sessionId) {
    final encoded = base64Url
        .encode(utf8.encode(sessionId))
        .replaceAll('=', '');
    return '$encoded.json';
  }

  Future<List<MaidAgentStoredConversation>> load() async {
    final conversations = <MaidAgentStoredConversation>[];
    if (kIsWeb) {
      for (final raw in _memoryFiles.values) {
        _appendDecoded(raw, conversations);
      }
      return conversations;
    }
    final dir = await _directory();
    if (dir == null) return conversations;
    try {
      await for (final entity in dir.list(followLinks: false)) {
        if (entity is! File || !entity.path.endsWith('.json')) continue;
        try {
          _appendDecoded(await entity.readAsString(), conversations);
        } catch (_) {
          // A corrupt or half-written file is skipped, not fatal.
        }
      }
    } catch (_) {
      // Best-effort history.
    }
    return conversations;
  }

  void _appendDecoded(String raw, List<MaidAgentStoredConversation> out) {
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map) return;
      final conversation = MaidAgentStoredConversation.fromJson(
        decoded.map((k, v) => MapEntry(k.toString(), v)),
      );
      if (conversation != null) out.add(conversation);
    } catch (_) {
      // Ignore one unreadable conversation.
    }
  }

  Future<void> save(MaidAgentStoredConversation conversation) async {
    final raw = jsonEncode(conversation.toJson());
    final sessionId = conversation.session.id;
    if (kIsWeb) {
      _memoryFiles[sessionId] = raw;
      return;
    }
    final dir = await _directory();
    if (dir == null) return;
    try {
      final file = File('${dir.path}/${_fileName(sessionId)}');
      final temp = File('${dir.path}/${_fileName(sessionId)}.tmp');
      await temp.writeAsString(raw, flush: true);
      await temp.rename(file.path);
    } catch (_) {
      // Best-effort history.
    }
  }

  Future<void> delete(String sessionId) async {
    if (kIsWeb) {
      _memoryFiles.remove(sessionId);
      return;
    }
    final dir = await _directory();
    if (dir == null) return;
    try {
      final file = File('${dir.path}/${_fileName(sessionId)}');
      if (await file.exists()) await file.delete();
    } catch (_) {
      // Best-effort history.
    }
  }
}
