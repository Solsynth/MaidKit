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
/// Works on complete snapshots (what the daemon's tmux/pty streams send), so
/// no cross-call escape state is needed. Handles:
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
