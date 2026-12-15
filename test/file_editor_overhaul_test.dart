import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dartssh2/dartssh2.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/external_file_sync_service.dart';
import 'package:maid_kit/servers/file_editor_tab.dart';
import 'package:maid_kit/servers/file_preview_kind.dart';
import 'package:maid_kit/servers/remote_file_system.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/structured_document.dart';
import 'package:maid_kit/shared/presentation/task_progress.dart';
import 'package:path/path.dart' as p;
import 'package:shared_preferences/shared_preferences.dart';

class _MemoryRemoteFile implements RemoteFile {
  _MemoryRemoteFile(this._store, this._path, {required this._writable});

  final Map<String, List<int>> _store;
  final String _path;
  final bool _writable;
  final List<int> _writeBuffer = [];
  var _wrote = false;

  @override
  Future<List<int>> readBytes() async =>
      List<int>.from(_store[_path] ?? const []);

  @override
  Stream<List<int>> read({
    int? length,
    int offset = 0,
    void Function(int bytesRead)? onProgress,
    int chunkSize = 64 * 1024,
    int maxPendingRequests = 4,
  }) async* {
    final data = _store[_path] ?? const [];
    yield data;
  }

  @override
  Future<void> writeBytes(List<int> data, {int offset = 0}) async {
    if (!_writable) throw StateError('Not writable');
    _wrote = true;
    if (offset == 0) {
      _writeBuffer
        ..clear()
        ..addAll(data);
    } else {
      _writeBuffer.addAll(data);
    }
  }

  @override
  Future<void> write(
    Stream<List<int>> stream, {
    int offset = 0,
    void Function(int bytesWritten)? onProgress,
    int chunkSize = kSftpWriteChunkSize,
    int maxPendingRequests = kSftpWriteMaxPendingRequests,
    TaskControl? control,
  }) async {
    var written = 0;
    await for (final chunk in stream) {
      await control?.waitIfPaused();
      await writeBytes(chunk, offset: offset + written);
      written += chunk.length;
      onProgress?.call(written);
    }
  }

  @override
  Future<void> close() async {
    if (_writable && _wrote) {
      _store[_path] = List<int>.from(_writeBuffer);
    }
  }
}

class _MemoryRemoteFileClient implements RemoteFileClient {
  _MemoryRemoteFileClient(this.files);

  final Map<String, List<int>> files;
  var writeCount = 0;

  @override
  Future<String> absolute(String path) async => path;

  @override
  Future<void> abort() async {}

  @override
  Future<void> close() async {}

  @override
  Future<List<SftpName>> listdir(String path) async => const [];

  @override
  Future<void> mkdir(String path) async {}

  @override
  Future<RemoteFile> open(
    String path, {
    SftpFileOpenMode mode = SftpFileOpenMode.read,
  }) async {
    final writable = (mode.flag & SftpFileOpenMode.write.flag) != 0;
    if (writable) writeCount++;
    return _MemoryRemoteFile(files, path, writable: writable);
  }

  @override
  Future<void> remove(String path) async => files.remove(path);

  @override
  Future<void> rename(String oldPath, String newPath) async {}

  @override
  Future<void> rmdir(String path) async {}

  @override
  Future<SftpFileAttrs> stat(String path, {bool followLink = true}) async =>
      throw UnimplementedError();
}

Server _testServer() => Server(
  id: 42,
  name: 'prod-box',
  host: '10.0.0.1',
  port: 22,
  username: 'root',
  collectStats: false,
  collectSystemInfo: false,
  connectionType: ServerConnectionType.ssh.name,
  maidCafeTerminalViaCloud: false,
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({});
  });

  group('classifyFileViewKind', () {
    test(
      'classifies raster images, SVG, Markdown, CSV/TSV, binary, and code',
      () {
        expect(classifyFileViewKind('logo.png'), FileViewKind.image);
        expect(classifyFileViewKind('photo.JPG'), FileViewKind.image);
        expect(classifyFileViewKind('anim.webp'), FileViewKind.image);
        expect(classifyFileViewKind('icon.svg'), FileViewKind.svg);
        expect(classifyFileViewKind('README.md'), FileViewKind.markdown);
        expect(classifyFileViewKind('data.csv'), FileViewKind.csv);
        expect(classifyFileViewKind('metrics.tsv'), FileViewKind.csv);
        expect(classifyFileViewKind('archive.tar.gz'), FileViewKind.binary);
        expect(classifyFileViewKind('report.pdf'), FileViewKind.binary);
        expect(classifyFileViewKind('Cargo.toml'), FileViewKind.code);
        expect(classifyFileViewKind('nginx.conf'), FileViewKind.code);
      },
    );
  });

  group('looksLikeBinaryBytes', () {
    test('detects NUL bytes and accepts plain UTF-8 text', () {
      expect(
        looksLikeBinaryBytes(utf8.encode('[server]\nhost = "0.0.0.0"\n')),
        isFalse,
      );
      expect(
        looksLikeBinaryBytes([0x89, 0x50, 0x4E, 0x47, 0x00, 0x0A]),
        isTrue,
      );
    });
  });

  group('extractDocumentOutline', () {
    test('extracts TOML tables and arrays of tables with nesting depth', () {
      const toml = '''
# Main config
[server]
host = "127.0.0.1"

[server.tls]
enabled = true

[[routes]]
path = "/api"
''';
      final outline = extractDocumentOutline(toml, 'config.toml');
      expect(outline.length, 3);
      expect(outline[0].label, 'server');
      expect(outline[0].depth, 0);
      expect(outline[0].line, 1);
      expect(outline[1].label, 'server.tls');
      expect(outline[1].depth, 1);
      expect(outline[1].line, 4);
      expect(outline[2].label, 'routes');
      expect(outline[2].detail, '[[ ]]');
      expect(outline[2].line, 7);
    });

    test('extracts Markdown headings while ignoring fenced code blocks', () {
      const md = '''
# Title
```bash
# Not a heading
```
## Section Two
''';
      final outline = extractDocumentOutline(md, 'README.md');
      expect(outline.map((e) => e.label), ['Title', 'Section Two']);
      expect(outline.map((e) => e.detail), ['H1', 'H2']);
    });
  });

  group('TOML comment-preserving formatting', () {
    test('preserves comments and normalizes headers and assignments', () {
      const raw = '''
# Top comment
[  server  ] # server section
host="0.0.0.0"
port=8080



[server.tls]
enabled=true # inline comment
''';
      final formatted = formatStructuredDocument(
        raw,
        StructuredDocumentKind.toml,
      );
      expect(formatted, contains('# Top comment'));
      expect(formatted, contains('[server] # server section'));
      expect(formatted, contains('host = "0.0.0.0"'));
      expect(formatted, contains('port = 8080'));
      expect(formatted, contains('enabled = true # inline comment'));
      expect(
        lintStructuredDocument(formatted, StructuredDocumentKind.toml),
        isEmpty,
      );
    });
  });

  group('editor helpers', () {
    test('lineColForOffset and offsetForLine round-trip', () {
      const text = 'line1\nline2\nline3';
      expect(lineColForOffset(text, 0).line, 1);
      expect(lineColForOffset(text, 0).column, 1);
      final line2Start = offsetForLine(text, 1);
      expect(text.substring(line2Start, line2Start + 5), 'line2');
      final pos = lineColForOffset(text, line2Start + 3);
      expect(pos.line, 2);
      expect(pos.column, 4);
    });

    test('findEditorMatches supports plain, case-sensitive, and regex', () {
      const text = 'Foo foo BAR foo123';
      expect(findEditorMatches(text, 'foo').length, 3);
      expect(findEditorMatches(text, 'foo', caseSensitive: true).length, 2);
      expect(findEditorMatches(text, r'foo\d+', useRegex: true).length, 1);
      expect(
        () => findEditorMatches(text, '[unclosed', useRegex: true),
        throwsFormatException,
      );
    });

    test('parseDelimitedTable parses quoted CSV fields', () {
      const csv = 'name,note\n"Alice","Hello, ""world"""\nBob,Simple\n';
      final rows = parseDelimitedTable(csv);
      expect(rows.length, 3);
      expect(rows[0], ['name', 'note']);
      expect(rows[1], ['Alice', 'Hello, "world"']);
      expect(rows[2], ['Bob', 'Simple']);
    });

    test('formatHexDump formats offset, hex, and ASCII', () {
      final dump = formatHexDump(utf8.encode('Hello!'));
      expect(dump.length, 1);
      expect(dump.first.offset, '00000000');
      expect(dump.first.hex, startsWith('48 65 6c 6c 6f 21'));
      expect(dump.first.ascii, 'Hello!');
    });

    test(
      'languageForFileName uses dedicated TOML mode and common devops modes',
      () {
        expect(languageForFileName('Cargo.toml'), same(tomlHighlightMode));
        expect(languageForFileName('Dockerfile'), isNotNull);
        expect(languageForFileName('nginx.conf'), isNotNull);
        expect(languageForFileName('main.rs'), isNotNull);
        expect(languageForFileName('server.go'), isNotNull);
      },
    );
  });

  group('ExternalFileSyncNotifier', () {
    test('downloads, watches local changes including atomic rename, syncs to remote, and cleans up', () async {
      final tempRoot = await Directory.systemTemp.createTemp(
        'maidkit_ext_sync_test_',
      );
      addTearDown(() async {
        if (await tempRoot.exists()) {
          await tempRoot.delete(recursive: true);
        }
      });

      final remoteStore = <String, List<int>>{
        '/etc/app/config.toml': utf8.encode('[app]\nport = 8080\n'),
      };
      final remoteClient = _MemoryRemoteFileClient(remoteStore);
      final launchedPaths = <String>[];

      final container = ProviderContainer(
        overrides: [
          externalFileSyncProvider.overrideWith(
            () => ExternalFileSyncNotifier(
              launcher: (localPath, {editorCommand}) async {
                launchedPaths.add(localPath);
              },
              clientOpener: (_) async => remoteClient,
              mirrorRootProvider: () async => tempRoot,
              debounceDuration: const Duration(milliseconds: 100),
            ),
          ),
        ],
      );
      addTearDown(container.dispose);

      final notifier = container.read(externalFileSyncProvider.notifier);
      final syncedCompleter = Completer<ExternalFileSyncedEvent>();
      final sub = notifier.syncedEvents.listen((event) {
        if (!syncedCompleter.isCompleted) syncedCompleter.complete(event);
      });
      addTearDown(sub.cancel);

      final server = _testServer();
      final session = await notifier.openAndWatch(
        server: server,
        remotePath: '/etc/app/config.toml',
        fileName: 'config.toml',
      );

      expect(launchedPaths, [session.localPath]);
      expect(p.basename(session.localPath), 'config.toml');
      expect(
        await File(session.localPath).readAsString(),
        '[app]\nport = 8080\n',
      );

      // Simulate an external editor atomic save (write temp + rename over target).
      final tmpSave = File('${session.localPath}.tmp');
      await tmpSave.writeAsString('[app]\nport = 9090\n', flush: true);
      await tmpSave.rename(session.localPath);

      final event = await syncedCompleter.future.timeout(
        const Duration(seconds: 5),
      );
      expect(utf8.decode(event.bytes), '[app]\nport = 9090\n');
      expect(
        utf8.decode(remoteStore['/etc/app/config.toml']!),
        '[app]\nport = 9090\n',
      );

      // In-app save updates the local mirror without echoing an extra upload.
      final writesBefore = remoteClient.writeCount;
      await notifier.syncFromInAppSave(
        serverId: server.id,
        remotePath: '/etc/app/config.toml',
        bytes: utf8.encode('[app]\nport = 7070\n'),
      );
      await Future<void>.delayed(const Duration(milliseconds: 300));
      expect(remoteClient.writeCount, writesBefore);
      expect(
        await File(session.localPath).readAsString(),
        '[app]\nport = 7070\n',
      );

      // Stopping cleans up the mirror directory.
      await notifier.stopSession(session.key);
      expect(container.read(externalFileSyncProvider), isEmpty);
      expect(await Directory(session.mirrorDirPath).exists(), isFalse);
    });
  });
}
