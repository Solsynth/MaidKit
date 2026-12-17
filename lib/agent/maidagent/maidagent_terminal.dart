import 'dart:convert';
import 'dart:typed_data';

import 'maidagent_models.dart';

/// Result of parsing one terminal snapshot or chunk.
class MaidAgentTerminalParse {
  const MaidAgentTerminalParse({
    required this.displayText,
    required this.plainText,
    required this.images,
  });

  /// ANSI-preserved text with inline image protocols stripped, for MaidTerm.
  final String displayText;

  /// Escape-free text for summaries, previews and structured consumers.
  final String plainText;

  /// Inline images extracted from the output (iTerm2 OSC 1337 and Kitty APC).
  final List<MaidAgentImage> images;

  bool get isEmpty => plainText.trim().isEmpty && images.isEmpty;
}

/// Parses a terminal snapshot or output chunk.
///
/// Works on complete snapshots (what the daemon and SSH scanners send), so no
/// cross-call escape state is needed. Handles:
/// * CSI/OSC/DCS/APC sequences (stripped from plain text, kept where useful)
/// * iTerm2 inline images (`OSC 1337;File=…`)
/// * Kitty graphics protocol images (`APC G…`), including chunked transfer
/// * tmux DCS passthrough wrapping either of the above
MaidAgentTerminalParse parseMaidAgentTerminal(String input) {
  final display = StringBuffer();
  final plain = StringBuffer();
  final images = <MaidAgentImage>[];
  final seen = <String>{};

  void addImage(MaidAgentImage image) {
    if (image.bytes.isEmpty) return;
    final key = '${image.bytes.length}:${base64Encode(image.bytes)}';
    if (!seen.add(key)) return;
    if (images.length >= 24) return;
    images.add(image);
  }

  var kittyChunks = StringBuffer();
  var kittyControl = '';
  var i = 0;
  final length = input.length;

  while (i < length) {
    final code = input.codeUnitAt(i);
    if (code == 0x1b) {
      if (i + 1 >= length) {
        i++;
        continue;
      }
      final next = input[i + 1];
      if (next == '[') {
        final end = _csiEnd(input, i + 2);
        display.write(input.substring(i, end));
        i = end;
        continue;
      }
      if (next == ']') {
        final result = _readTerminated(input, i + 2);
        final payload = result.payload;
        if (payload.startsWith('1337;File=')) {
          final image = _parseItermImage(payload.substring(10));
          if (image != null) addImage(image);
        } else {
          display.write(input.substring(i, result.end));
        }
        i = result.end;
        continue;
      }
      if (next == '_') {
        final result = _readTerminated(input, i + 2);
        final payload = result.payload;
        if (payload.startsWith('G')) {
          final parsed = _parseKittyChunk(payload.substring(1), kittyControl);
          if (parsed.data.isNotEmpty) kittyChunks.write(parsed.data);
          if (parsed.control.isNotEmpty) kittyControl = parsed.control;
          if (!parsed.more) {
            final bytes = _tryBase64(kittyChunks.toString());
            final control = kittyControl;
            kittyChunks = StringBuffer();
            kittyControl = '';
            if (bytes != null &&
                bytes.isNotEmpty &&
                _kittyFormatRenderable(control, bytes)) {
              addImage(
                MaidAgentImage(
                  bytes: bytes,
                  mimeType: MaidAgentImage.sniffMime(bytes),
                ),
              );
            }
          }
        }
        i = result.end;
        continue;
      }
      if (next == 'P') {
        final result = _readTerminated(input, i + 2);
        final payload = result.payload;
        if (payload.startsWith('tmux;')) {
          final inner = payload.substring(5).replaceAll('\x1b\x1b', '\x1b');
          final nested = parseMaidAgentTerminal(inner);
          display.write(nested.displayText);
          plain.write(nested.plainText);
          for (final image in nested.images) {
            addImage(image);
          }
        }
        i = result.end;
        continue;
      }
      if (next == '\\') {
        i += 2;
        continue;
      }
      // Character-set designation and other two-byte escapes.
      if (i + 2 <= length) {
        display.write(input.substring(i, i + 2));
      }
      i += 2;
      continue;
    }
    if (code == 0x0d) {
      if (i + 1 < length && input.codeUnitAt(i + 1) == 0x0a) {
        i++;
        continue;
      }
      display.writeCharCode(code);
      i++;
      continue;
    }
    if (code == 0x08 || code == 0x07 || code == 0x7f) {
      i++;
      continue;
    }
    if (code < 0x20 && code != 0x0a && code != 0x09) {
      i++;
      continue;
    }
    display.writeCharCode(code);
    plain.writeCharCode(code);
    i++;
  }

  return MaidAgentTerminalParse(
    displayText: display.toString(),
    plainText: plain.toString(),
    images: images,
  );
}

int _csiEnd(String input, int start) {
  var i = start;
  while (i < input.length) {
    final code = input.codeUnitAt(i);
    if (code >= 0x40 && code <= 0x7e) return i + 1;
    i++;
  }
  return input.length;
}

class _Terminated {
  const _Terminated(this.payload, this.end);
  final String payload;
  final int end;
}

_Terminated _readTerminated(String input, int start) {
  var i = start;
  while (i < input.length) {
    final code = input.codeUnitAt(i);
    if (code == 0x07) {
      return _Terminated(input.substring(start, i), i + 1);
    }
    if (code == 0x1b && i + 1 < input.length && input[i + 1] == '\\') {
      return _Terminated(input.substring(start, i), i + 2);
    }
    i++;
  }
  return _Terminated(input.substring(start), input.length);
}

Uint8List? _tryBase64(String data) {
  final clean = data.replaceAll(RegExp(r'\s+'), '');
  if (clean.isEmpty) return null;
  try {
    return base64Decode(clean);
  } on FormatException {
    try {
      final padded = clean.padRight((clean.length + 3) ~/ 4 * 4, '=');
      return base64Url.decode(padded);
    } on FormatException {
      return null;
    }
  }
}

String? _mimeForName(String? name) {
  final lower = name?.toLowerCase() ?? '';
  if (lower.endsWith('.png')) return 'image/png';
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
  if (lower.endsWith('.gif')) return 'image/gif';
  if (lower.endsWith('.webp')) return 'image/webp';
  if (lower.endsWith('.bmp')) return 'image/bmp';
  return null;
}

MaidAgentImage? _parseItermImage(String body) {
  final colon = body.indexOf(':');
  if (colon < 0) return null;
  final argsPart = body.substring(0, colon);
  final dataPart = body.substring(colon + 1);
  String? name;
  for (final arg in argsPart.split(';')) {
    final eq = arg.indexOf('=');
    if (eq <= 0) continue;
    final key = arg.substring(0, eq).trim();
    final value = arg.substring(eq + 1).trim();
    if (key == 'name' && value.isNotEmpty) {
      final decoded = _tryBase64(value);
      if (decoded != null && decoded.isNotEmpty) {
        final text = utf8.decode(decoded, allowMalformed: true);
        name = text.runes.every((rune) => rune >= 0x20 && rune != 0x7f)
            ? text
            : value;
      } else {
        name = value;
      }
    }
  }
  final bytes = _tryBase64(dataPart);
  if (bytes == null || bytes.isEmpty) return null;
  return MaidAgentImage(
    bytes: bytes,
    mimeType: _mimeForName(name) ?? MaidAgentImage.sniffMime(bytes),
    name: name,
  );
}

class _KittyChunk {
  const _KittyChunk({
    required this.control,
    required this.data,
    required this.more,
  });
  final String control;
  final String data;
  final bool more;
}

_KittyChunk _parseKittyChunk(String body, String previousControl) {
  final semicolon = body.indexOf(';');
  final controlPart = semicolon < 0 ? body : body.substring(0, semicolon);
  final data = semicolon < 0 ? '' : body.substring(semicolon + 1);
  var more = false;
  final keys = <String, String>{};
  for (final pair in controlPart.split(',')) {
    final eq = pair.indexOf('=');
    if (eq <= 0) continue;
    final key = pair.substring(0, eq);
    final value = pair.substring(eq + 1);
    keys[key] = value;
    if (key == 'm') more = value == '1';
  }
  final control = controlPart.isEmpty ? previousControl : controlPart;
  return _KittyChunk(control: control, data: data, more: more);
}

bool _kittyFormatRenderable(String control, Uint8List bytes) {
  final keys = <String, String>{};
  for (final pair in control.split(',')) {
    final eq = pair.indexOf('=');
    if (eq > 0) keys[pair.substring(0, eq)] = pair.substring(eq + 1);
  }
  final format = keys['f'];
  final transmission = keys['t'];
  if (transmission != null && transmission != 'd') return false;
  if (format == null || format == '100') return true;
  // Raw RGB/RGBA payloads are not renderable as-is; PNG/JPEG magic is.
  return bytes.length >= 8 &&
      bytes[0] == 0x89 &&
      bytes[1] == 0x50 &&
      bytes[2] == 0x4e &&
      bytes[3] == 0x47;
}

/// Parses JSON Lines session logs from Claude Code, Codex, Pi and compatible
/// agents into the module's event shape. Lines that are not JSON objects are
/// ignored; callers parse terminal snapshots separately.
List<MaidAgentEvent> parseMaidAgentJsonLines(String text) {
  final events = <MaidAgentEvent>[];
  var index = 0;
  for (final line in const LineSplitter().convert(text)) {
    final trimmed = line.trim();
    if (trimmed.isEmpty || !trimmed.startsWith('{')) continue;
    Object? decoded;
    try {
      decoded = jsonDecode(trimmed);
    } catch (_) {
      continue;
    }
    if (decoded is! Map) continue;
    final map = Map<String, dynamic>.from(decoded);
    final parsed = _eventsFromJsonObject(map, index);
    events.addAll(parsed);
    index += parsed.isEmpty ? 1 : parsed.length;
  }
  return events;
}

List<MaidAgentEvent> _eventsFromJsonObject(
  Map<String, dynamic> map,
  int index,
) {
  final timestamp = DateTime.tryParse(
    (map['timestamp'] ?? map['ts'] ?? '').toString(),
  )?.toLocal();
  final out = <MaidAgentEvent>[];
  String id(int n) => 'jsonl-$index-$n';

  void addMessage({
    required String role,
    String? text,
    List<MaidAgentImage> images = const [],
  }) {
    if ((text ?? '').trim().isEmpty && images.isEmpty) return;
    out.add(
      MaidAgentEvent(
        id: id(out.length),
        kind: images.isNotEmpty && (text ?? '').trim().isEmpty
            ? MaidAgentEventKind.image
            : MaidAgentEventKind.message,
        role: role,
        text: text ?? '',
        images: images,
        timestamp: timestamp,
      ),
    );
  }

  void addTool({required String name, String? detail, bool result = false}) {
    out.add(
      MaidAgentEvent(
        id: id(out.length),
        kind: MaidAgentEventKind.tool,
        role: result ? 'tool' : 'assistant',
        title: result ? '$name result' : name,
        text: detail ?? '',
        timestamp: timestamp,
      ),
    );
  }

  void addContentBlocks(Object? content, {String? role}) {
    if (content is String) {
      addMessage(role: role ?? 'assistant', text: content);
      return;
    }
    if (content is! List) return;
    for (final block in content) {
      if (block is String) {
        addMessage(role: role ?? 'assistant', text: block);
        continue;
      }
      if (block is! Map) continue;
      final type = block['type']?.toString();
      switch (type) {
        case 'text':
        case 'input_text':
        case 'output_text':
          addMessage(
            role: role ?? 'assistant',
            text: block['text']?.toString() ?? '',
          );
        case 'tool_use':
        case 'function_call':
          addTool(
            name: block['name']?.toString() ?? 'tool',
            detail: block['input'] != null
                ? jsonEncode(block['input'])
                : (block['arguments']?.toString() ?? ''),
          );
        case 'tool_result':
        case 'function_call_output':
          final result = block['content'] ?? block['output'];
          addTool(
            name: block['name']?.toString() ?? 'tool',
            detail: result is String ? result : jsonEncode(result),
            result: true,
          );
        case 'image':
          final image = _imageFromBlock(block);
          if (image != null) {
            addMessage(role: role ?? 'assistant', images: [image]);
          }
        case 'image_url':
          final url =
              (block['image_url'] is Map
                      ? (block['image_url'] as Map)['url']
                      : block['image_url'])
                  ?.toString();
          if (url != null && url.startsWith('data:')) {
            try {
              addMessage(
                role: role ?? 'assistant',
                images: [MaidAgentImage.fromDataUrl(url)],
              );
            } catch (_) {}
          }
        case 'thinking':
        case 'reasoning':
          // Reasoning is not part of the timeline.
          break;
      }
    }
  }

  final type = map['type']?.toString();
  // Claude Code session logs: {type: assistant|user|system, message: {...}}
  if ((type == 'assistant' || type == 'user') && map['message'] is Map) {
    final message = Map<String, dynamic>.from(map['message'] as Map);
    final role = message['role']?.toString() ?? type!;
    addContentBlocks(message['content'], role: role);
    return out;
  }
  // Codex rollout logs: {type: response_item|event_msg, payload: {...}}
  if (map['payload'] is Map) {
    final payload = Map<String, dynamic>.from(map['payload'] as Map);
    final payloadType = payload['type']?.toString();
    switch (payloadType) {
      case 'message':
        addContentBlocks(payload['content'], role: payload['role']?.toString());
      case 'function_call':
        addTool(
          name: payload['name']?.toString() ?? 'tool',
          detail: payload['arguments']?.toString() ?? '',
        );
      case 'function_call_output':
        addTool(
          name: payload['name']?.toString() ?? 'tool',
          detail: payload['output']?.toString() ?? '',
          result: true,
        );
      case 'agent_message':
      case 'user_message':
        addMessage(
          role: payloadType == 'user_message' ? 'user' : 'assistant',
          text:
              payload['message']?.toString() ??
              payload['text']?.toString() ??
              '',
        );
      case 'reasoning':
        break;
    }
    return out;
  }
  // Codex app-server notifications: {type: item.completed, item: {...}}
  if (map['item'] is Map) {
    final item = Map<String, dynamic>.from(map['item'] as Map);
    final itemType = item['type']?.toString();
    switch (itemType) {
      case 'agent_message':
      case 'message':
        addMessage(
          role: item['role']?.toString() ?? 'assistant',
          text: item['text']?.toString() ?? '',
        );
      case 'command_execution':
        addTool(
          name: 'command',
          detail: item['command']?.toString() ?? '',
          result: item['status'] == 'completed',
        );
      case 'file_change':
        addTool(name: 'file change', detail: jsonEncode(item['changes']));
      default:
        final content = item['content'];
        if (content != null) addContentBlocks(content, role: 'assistant');
    }
    return out;
  }
  // Generic OpenAI-style message.
  if (map['role'] != null && map['content'] != null) {
    addContentBlocks(map['content'], role: map['role'].toString());
    return out;
  }
  if (map['text'] is String) {
    addMessage(
      role: map['role']?.toString() ?? 'assistant',
      text: map['text'] as String,
    );
  }
  return out;
}

MaidAgentImage? _imageFromBlock(Map block) {
  try {
    final source = block['source'];
    if (source is Map) {
      final data = source['data']?.toString();
      if (data != null && data.isNotEmpty) {
        return MaidAgentImage.fromBase64(
          data: data,
          mimeType: source['media_type']?.toString(),
        );
      }
    }
    final data = block['data'] ?? block['data_base64'];
    if (data is String && data.isNotEmpty) {
      return MaidAgentImage.fromBase64(
        data: data,
        mimeType: (block['mime_type'] ?? block['media_type'])?.toString(),
        name: block['name']?.toString(),
      );
    }
  } catch (_) {
    return null;
  }
  return null;
}
