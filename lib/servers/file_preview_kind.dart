import 'dart:io';

import 'package:easy_localization/easy_localization.dart';

/// Maximum text file size editable directly in the in-app code editor (2 MB).
const maximumEditableBytes = 2 * 1024 * 1024;

/// Maximum binary/image file size previewable directly in-app (25 MB).
const maximumPreviewBinaryBytes = 25 * 1024 * 1024;

/// Maximum bytes rendered in the read-only hex inspector for binary files.
const maximumHexPreviewBytes = 64 * 1024;

/// How [FileEditorTabView] should present a file.
enum FileViewKind {
  /// Plain text, config, or source code edited with syntax highlighting.
  code,

  /// Markdown document with Code / Split / Preview modes.
  markdown,

  /// Vector graphic with Preview / Split / Code modes.
  svg,

  /// Raster image rendered with zoom/pan and canvas background controls.
  image,

  /// Delimited tabular text (CSV / TSV) with Code / Table modes.
  csv,

  /// Non-text binary file shown with a read-only hex/ASCII inspector.
  binary,
}

const _rasterImageExtensions = <String>{
  'png',
  'jpg',
  'jpeg',
  'gif',
  'webp',
  'bmp',
  'ico',
  'wbmp',
};

const _markdownExtensions = <String>{'md', 'markdown', 'mdx'};

const _csvExtensions = <String>{'csv', 'tsv'};

const _knownBinaryExtensions = <String>{
  'pdf',
  'zip',
  'tar',
  'gz',
  'tgz',
  'bz2',
  'xz',
  '7z',
  'rar',
  'zst',
  'exe',
  'dll',
  'so',
  'dylib',
  'bin',
  'wasm',
  'o',
  'a',
  'class',
  'jar',
  'pyc',
  'pyo',
  'sqlite',
  'sqlite3',
  'db',
  'ttf',
  'otf',
  'woff',
  'woff2',
  'mp3',
  'wav',
  'ogg',
  'flac',
  'aac',
  'm4a',
  'mp4',
  'mov',
  'mkv',
  'avi',
  'webm',
  'doc',
  'docx',
  'xls',
  'xlsx',
  'ppt',
  'pptx',
};

String fileExtensionOf(String fileName) {
  final slash = fileName.lastIndexOf('/');
  final base = slash == -1 ? fileName : fileName.substring(slash + 1);
  final dot = base.lastIndexOf('.');
  if (dot <= 0 || dot == base.length - 1) return '';
  return base.substring(dot + 1).toLowerCase();
}

bool isRasterImageFileName(String fileName) =>
    _rasterImageExtensions.contains(fileExtensionOf(fileName));

bool isSvgFileName(String fileName) => fileExtensionOf(fileName) == 'svg';

bool isMarkdownFileName(String fileName) =>
    _markdownExtensions.contains(fileExtensionOf(fileName));

bool isCsvFileName(String fileName) =>
    _csvExtensions.contains(fileExtensionOf(fileName));

bool isKnownBinaryFileName(String fileName) =>
    _knownBinaryExtensions.contains(fileExtensionOf(fileName));

/// Classifies a file by its filename into a [FileViewKind].
FileViewKind classifyFileViewKind(String fileName) {
  if (isRasterImageFileName(fileName)) return FileViewKind.image;
  if (isSvgFileName(fileName)) return FileViewKind.svg;
  if (isMarkdownFileName(fileName)) return FileViewKind.markdown;
  if (isCsvFileName(fileName)) return FileViewKind.csv;
  if (isKnownBinaryFileName(fileName)) return FileViewKind.binary;
  return FileViewKind.code;
}

/// Validates file size before opening in the editor/preview tab.
void validateOpenableFileSize(
  int? size,
  String path, {
  required String fileName,
}) {
  if (size == null) return;
  final kind = classifyFileViewKind(fileName);
  final limit = switch (kind) {
    FileViewKind.image || FileViewKind.binary => maximumPreviewBinaryBytes,
    FileViewKind.code ||
    FileViewKind.markdown ||
    FileViewKind.svg ||
    FileViewKind.csv => maximumEditableBytes,
  };
  if (size > limit) {
    final limitMb = limit ~/ (1024 * 1024);
    throw FileSystemException(
      'fileEditorFileTooLarge'.tr(args: ['$limitMb']),
      path,
    );
  }
}

/// Kept for compatibility with existing call sites that validate text files.
void validateEditableText(int? size, String path) {
  if (size != null && size > maximumEditableBytes) {
    throw FileSystemException('fileManagerFileTooLarge'.tr(), path);
  }
}

/// Heuristic check for binary payloads (NUL byte or high control-byte ratio).
bool looksLikeBinaryBytes(List<int> bytes) {
  if (bytes.isEmpty) return false;
  final sampleLength = bytes.length < 8192 ? bytes.length : 8192;
  var suspicious = 0;
  for (var i = 0; i < sampleLength; i++) {
    final b = bytes[i];
    if (b == 0) return true;
    if (b < 0x09 || (b > 0x0D && b < 0x20)) {
      suspicious++;
    }
  }
  return suspicious / sampleLength > 0.1;
}

/// One navigation entry in the editor's document outline sidebar.
class DocumentOutlineItem {
  const DocumentOutlineItem({
    required this.label,
    required this.line,
    this.depth = 0,
    this.detail,
  });

  final String label;

  /// Zero-based line index.
  final int line;

  /// Nesting depth (0 = top-level).
  final int depth;

  /// Optional secondary tag (e.g. `[[array]]`, `H2`, `server`).
  final String? detail;
}

/// Extracts navigable sections/headings/keys for TOML, INI, Markdown, YAML,
/// JSON, and Nginx/Caddy configs.
List<DocumentOutlineItem> extractDocumentOutline(String text, String fileName) {
  if (text.isEmpty) return const [];
  final ext = fileExtensionOf(fileName);
  final lines = text.split('\n');

  if (ext == 'toml') return _extractTomlOutline(lines);
  if (ext == 'ini' ||
      ext == 'cfg' ||
      ext == 'service' ||
      ext == 'timer' ||
      ext == 'socket' ||
      ext == 'mount' ||
      ext == 'unit') {
    return _extractIniOutline(lines);
  }
  if (_markdownExtensions.contains(ext)) return _extractMarkdownOutline(lines);
  if (ext == 'yaml' || ext == 'yml') return _extractYamlOutline(lines);
  if (ext == 'json' || ext == 'jsonc') return _extractJsonOutline(lines);
  if (ext == 'conf' || fileName.toLowerCase().contains('nginx')) {
    return _extractConfOutline(lines);
  }
  return const [];
}

List<DocumentOutlineItem> _extractTomlOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final arrayTableRe = RegExp(r'^\s*\[\[([^\]]+)\]\]\s*(?:#.*)?$');
  final tableRe = RegExp(r'^\s*\[([^\[\]]+)\]\s*(?:#.*)?$');

  for (var i = 0; i < lines.length; i++) {
    final line = lines[i];
    final arrayMatch = arrayTableRe.firstMatch(line);
    if (arrayMatch != null) {
      final name = arrayMatch.group(1)!.trim();
      final depth = _dottedDepth(name);
      items.add(
        DocumentOutlineItem(
          label: name,
          line: i,
          depth: depth,
          detail: '[[ ]]',
        ),
      );
      continue;
    }
    final tableMatch = tableRe.firstMatch(line);
    if (tableMatch != null) {
      final name = tableMatch.group(1)!.trim();
      final depth = _dottedDepth(name);
      items.add(
        DocumentOutlineItem(label: name, line: i, depth: depth, detail: '[ ]'),
      );
    }
  }
  return items;
}

int _dottedDepth(String tableName) {
  var depth = 0;
  var inQuote = false;
  var quoteChar = '';
  for (var i = 0; i < tableName.length; i++) {
    final ch = tableName[i];
    if (inQuote) {
      if (ch == quoteChar && (i == 0 || tableName[i - 1] != r'\')) {
        inQuote = false;
      }
    } else if (ch == '"' || ch == "'") {
      inQuote = true;
      quoteChar = ch;
    } else if (ch == '.') {
      depth++;
    }
  }
  return depth.clamp(0, 4);
}

List<DocumentOutlineItem> _extractIniOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final sectionRe = RegExp(r'^\s*\[([^\]]+)\]\s*(?:[#;].*)?$');
  for (var i = 0; i < lines.length; i++) {
    final m = sectionRe.firstMatch(lines[i]);
    if (m != null) {
      items.add(DocumentOutlineItem(label: m.group(1)!.trim(), line: i));
    }
  }
  return items;
}

List<DocumentOutlineItem> _extractMarkdownOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final headingRe = RegExp(r'^(#{1,6})\s+(.+?)\s*#*$');
  var inFence = false;
  for (var i = 0; i < lines.length; i++) {
    final trimmed = lines[i].trimLeft();
    if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    final m = headingRe.firstMatch(trimmed);
    if (m != null) {
      final level = m.group(1)!.length;
      items.add(
        DocumentOutlineItem(
          label: m.group(2)!.trim(),
          line: i,
          depth: (level - 1).clamp(0, 4),
          detail: 'H$level',
        ),
      );
    }
  }
  return items;
}

List<DocumentOutlineItem> _extractYamlOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final keyRe = RegExp(r'^(  )?([A-Za-z0-9_.\-/"]+):\s*(?:[#].*)?$');
  final inlineKeyRe = RegExp(r'^([A-Za-z0-9_.\-/"]+):\s+\S');
  for (var i = 0; i < lines.length; i++) {
    final line = lines[i];
    if (line.trimLeft().startsWith('#')) continue;
    final blockMatch = keyRe.firstMatch(line);
    if (blockMatch != null) {
      final indent = blockMatch.group(1);
      final key = blockMatch.group(2)!;
      items.add(
        DocumentOutlineItem(label: key, line: i, depth: indent == null ? 0 : 1),
      );
      continue;
    }
    final inlineMatch = inlineKeyRe.firstMatch(line);
    if (inlineMatch != null) {
      items.add(DocumentOutlineItem(label: inlineMatch.group(1)!, line: i));
    }
  }
  return items;
}

List<DocumentOutlineItem> _extractJsonOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final keyRe = RegExp(r'^(\s{1,4})"([^"]+)"\s*:');
  for (var i = 0; i < lines.length; i++) {
    final m = keyRe.firstMatch(lines[i]);
    if (m != null) {
      final indent = m.group(1)!.length;
      items.add(
        DocumentOutlineItem(
          label: m.group(2)!,
          line: i,
          depth: indent > 2 ? 1 : 0,
        ),
      );
    }
  }
  return items;
}

List<DocumentOutlineItem> _extractConfOutline(List<String> lines) {
  final items = <DocumentOutlineItem>[];
  final blockRe = RegExp(
    r'^(\s*)(server|http|events|upstream|location|stream|mail)\b([^{#]*)\{',
  );
  for (var i = 0; i < lines.length; i++) {
    final m = blockRe.firstMatch(lines[i]);
    if (m != null) {
      final indent = m.group(1)!.length;
      final keyword = m.group(2)!;
      final arg = m.group(3)!.trim();
      items.add(
        DocumentOutlineItem(
          label: arg.isEmpty ? keyword : '$keyword $arg',
          line: i,
          depth: indent >= 4 ? 2 : (indent >= 2 ? 1 : 0),
        ),
      );
    }
  }
  return items;
}

/// 1-based cursor line and column.
class TextPositionInfo {
  const TextPositionInfo({required this.line, required this.column});

  final int line;
  final int column;
}

/// Computes 1-based line and column for a UTF-16 character [offset] in [text].
TextPositionInfo lineColForOffset(String text, int offset) {
  final clamped = offset.clamp(0, text.length);
  var line = 1;
  var lineStart = 0;
  for (var i = 0; i < clamped; i++) {
    if (text.codeUnitAt(i) == 0x0A) {
      line++;
      lineStart = i + 1;
    }
  }
  return TextPositionInfo(line: line, column: clamped - lineStart + 1);
}

/// Returns the character offset of the start of [zeroBasedLine] in [text].
int offsetForLine(String text, int zeroBasedLine) {
  if (zeroBasedLine <= 0 || text.isEmpty) return 0;
  var line = 0;
  for (var i = 0; i < text.length; i++) {
    if (text.codeUnitAt(i) == 0x0A) {
      line++;
      if (line == zeroBasedLine) {
        return (i + 1).clamp(0, text.length);
      }
    }
  }
  return text.length;
}

/// A match span in a text buffer.
class EditorMatchRange {
  const EditorMatchRange(this.start, this.end);

  final int start;
  final int end;
}

/// Finds all non-overlapping matches of [query] in [text].
///
/// Throws [FormatException] when [useRegex] is true and [query] is invalid.
List<EditorMatchRange> findEditorMatches(
  String text,
  String query, {
  bool caseSensitive = false,
  bool useRegex = false,
}) {
  if (query.isEmpty || text.isEmpty) return const [];
  if (useRegex) {
    final regex = RegExp(query, caseSensitive: caseSensitive, multiLine: true);
    final matches = <EditorMatchRange>[];
    for (final m in regex.allMatches(text)) {
      if (m.end > m.start) {
        matches.add(EditorMatchRange(m.start, m.end));
      }
    }
    return matches;
  }

  final haystack = caseSensitive ? text : text.toLowerCase();
  final needle = caseSensitive ? query : query.toLowerCase();
  final matches = <EditorMatchRange>[];
  var start = 0;
  while (start <= haystack.length - needle.length) {
    final idx = haystack.indexOf(needle, start);
    if (idx == -1) break;
    matches.add(EditorMatchRange(idx, idx + needle.length));
    start = idx + needle.length;
  }
  return matches;
}

/// Parses RFC-4180-style CSV or TSV into rows of cells.
List<List<String>> parseDelimitedTable(
  String text, {
  String delimiter = ',',
  int maxRows = 500,
}) {
  if (text.trim().isEmpty) return const [];
  final rows = <List<String>>[];
  var row = <String>[];
  final cell = StringBuffer();
  var inQuotes = false;
  var i = 0;

  while (i < text.length && rows.length < maxRows) {
    final ch = text[i];
    if (inQuotes) {
      if (ch == '"') {
        if (i + 1 < text.length && text[i + 1] == '"') {
          cell.write('"');
          i += 2;
        } else {
          inQuotes = false;
          i++;
        }
      } else {
        cell.write(ch);
        i++;
      }
    } else {
      if (ch == '"' && cell.isEmpty) {
        inQuotes = true;
        i++;
      } else if (ch == delimiter) {
        row.add(cell.toString());
        cell.clear();
        i++;
      } else if (ch == '\r' || ch == '\n') {
        row.add(cell.toString());
        cell.clear();
        if (row.any((c) => c.isNotEmpty) || row.length > 1) {
          rows.add(row);
        }
        row = <String>[];
        if (ch == '\r' && i + 1 < text.length && text[i + 1] == '\n') {
          i += 2;
        } else {
          i++;
        }
      } else {
        cell.write(ch);
        i++;
      }
    }
  }

  if ((cell.isNotEmpty || row.isNotEmpty) && rows.length < maxRows) {
    row.add(cell.toString());
    if (row.any((c) => c.isNotEmpty) || row.length > 1) {
      rows.add(row);
    }
  }
  return rows;
}

/// One 16-byte line of a hex + ASCII dump.
class HexDumpLine {
  const HexDumpLine({
    required this.offset,
    required this.hex,
    required this.ascii,
  });

  final String offset;
  final String hex;
  final String ascii;
}

/// Formats up to [maxBytes] of [bytes] into 16-byte hex/ASCII dump rows.
List<HexDumpLine> formatHexDump(
  List<int> bytes, {
  int maxBytes = maximumHexPreviewBytes,
}) {
  final limit = bytes.length < maxBytes ? bytes.length : maxBytes;
  final lines = <HexDumpLine>[];
  for (var offset = 0; offset < limit; offset += 16) {
    final end = (offset + 16) < limit ? offset + 16 : limit;
    final hexBuf = StringBuffer();
    final asciiBuf = StringBuffer();
    for (var i = offset; i < offset + 16; i++) {
      if (i == offset + 8) hexBuf.write(' ');
      if (i < end) {
        final b = bytes[i] & 0xFF;
        hexBuf.write(b.toRadixString(16).padLeft(2, '0'));
        hexBuf.write(' ');
        asciiBuf.write(b >= 0x20 && b <= 0x7E ? String.fromCharCode(b) : '.');
      } else {
        hexBuf.write('   ');
        asciiBuf.write(' ');
      }
    }
    lines.add(
      HexDumpLine(
        offset: offset.toRadixString(16).padLeft(8, '0'),
        hex: hexBuf.toString().trimRight(),
        ascii: asciiBuf.toString().trimRight(),
      ),
    );
  }
  return lines;
}

/// Formats a byte count cleanly for status bars and headers.
String formatFileSize(int bytes) {
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
  return '${(bytes / (1024 * 1024)).toStringAsFixed(2)} MB';
}
