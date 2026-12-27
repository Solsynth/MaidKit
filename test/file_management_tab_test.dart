import 'dart:async';
import 'dart:typed_data';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:maid_kit/servers/file_management_state.dart';
import 'package:maid_kit/servers/file_management_tab.dart';
import 'package:maid_kit/servers/remote_file_system.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/shared/presentation/task_progress.dart';
import 'package:maid_kit/theme.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

SftpName _dir(String name, {int modifyTime = 1700000000}) => SftpName(
  filename: name,
  longname: 'drwxr-xr-x 2 root root 4096 $name',
  attr: SftpFileAttrs(
    mode: SftpFileMode.value(0x41ED), // drwxr-xr-x
    size: 4096,
    modifyTime: modifyTime,
  ),
);

SftpName _file(
  String name, {
  int size = 1024,
  int modifyTime = 1700000000,
  int mode = 0x81A4, // -rw-r--r--
}) => SftpName(
  filename: name,
  longname: '-rw-r--r-- 1 root root $size $name',
  attr: SftpFileAttrs(
    mode: SftpFileMode.value(mode),
    size: size,
    modifyTime: modifyTime,
  ),
);

class _FakeRemoteFile implements RemoteFile {
  _FakeRemoteFile(this._bytes, this._onWrite);

  final Uint8List _bytes;
  final void Function(Uint8List data) _onWrite;

  @override
  Stream<List<int>> read({
    int? length,
    int offset = 0,
    int chunkSize = 65536,
    int maxPendingRequests = 16,
    void Function(int bytesRead)? onProgress,
  }) async* {
    if (offset >= _bytes.length) return;
    final end = length == null
        ? _bytes.length
        : (offset + length).clamp(offset, _bytes.length);
    final slice = Uint8List.sublistView(_bytes, offset, end);
    onProgress?.call(slice.length);
    yield slice;
  }

  @override
  Future<Uint8List> readBytes() async => _bytes;

  @override
  Future<void> write(
    Stream<List<int>> stream, {
    int offset = 0,
    int chunkSize = 65536,
    int maxPendingRequests = 16,
    TaskControl? control,
    void Function(int written)? onProgress,
  }) async {
    final builder = BytesBuilder(copy: false);
    var written = 0;
    await for (final chunk in stream) {
      await control?.waitIfPaused();
      builder.add(chunk);
      written += chunk.length;
      onProgress?.call(written);
    }
    _onWrite(builder.takeBytes());
  }

  @override
  Future<void> writeBytes(List<int> data, {int offset = 0}) async {
    _onWrite(Uint8List.fromList(data));
  }

  @override
  Future<void> close() async {}
}

class _FakeRemoteFileClient implements RemoteFileClient {
  _FakeRemoteFileClient(this.tree, {this.error, Map<String, Uint8List>? data})
    : fileData = data ?? {};

  final Map<String, List<SftpName>> tree;
  final Map<String, Uint8List> fileData;
  final Object? error;
  final List<String> listedPaths = [];
  final List<(String, String)> renames = [];
  final List<String> createdDirs = [];
  final List<String> removedPaths = [];

  static String _parentOf(String path) {
    final idx = path.lastIndexOf('/');
    return idx <= 0 ? '/' : path.substring(0, idx);
  }

  static String _nameOf(String path) {
    final idx = path.lastIndexOf('/');
    return idx < 0 ? path : path.substring(idx + 1);
  }

  SftpName? _findEntry(String path) {
    final parent = _parentOf(path);
    final name = _nameOf(path);
    final entries = tree[parent];
    if (entries == null) return null;
    for (final entry in entries) {
      if (entry.filename == name) return entry;
    }
    return null;
  }

  @override
  Future<String> absolute(String path) async =>
      path == '.' ? '/home/dev' : path;

  @override
  Future<List<SftpName>> listdir(String path) async {
    listedPaths.add(path);
    if (error != null) throw error!;
    return List<SftpName>.from(tree[path] ?? const []);
  }

  @override
  Future<SftpFileAttrs> stat(String path, {bool followLink = true}) async {
    if (tree.containsKey(path)) {
      return SftpFileAttrs(mode: SftpFileMode.value(0x41ED), size: 4096);
    }
    final entry = _findEntry(path);
    if (entry != null) return entry.attr;
    throw Exception('No such file: $path');
  }

  @override
  Future<void> remove(String path) async {
    removedPaths.add(path);
    final parent = _parentOf(path);
    final name = _nameOf(path);
    tree[parent]?.removeWhere((e) => e.filename == name);
    fileData.remove(path);
  }

  @override
  Future<void> rmdir(String path) async {
    removedPaths.add(path);
    tree.remove(path);
    final parent = _parentOf(path);
    final name = _nameOf(path);
    tree[parent]?.removeWhere((e) => e.filename == name);
  }

  @override
  Future<void> mkdir(String path) async {
    createdDirs.add(path);
    tree.putIfAbsent(path, () => []);
    final parent = _parentOf(path);
    final name = _nameOf(path);
    tree.putIfAbsent(parent, () => []).add(_dir(name));
  }

  @override
  Future<void> rename(String oldPath, String newPath) async {
    renames.add((oldPath, newPath));
    final entry = _findEntry(oldPath);
    final oldParent = _parentOf(oldPath);
    final newParent = _parentOf(newPath);
    final oldName = _nameOf(oldPath);
    final newName = _nameOf(newPath);
    tree[oldParent]?.removeWhere((e) => e.filename == oldName);
    if (entry != null) {
      tree
          .putIfAbsent(newParent, () => [])
          .add(
            SftpName(
              filename: newName,
              longname: entry.longname,
              attr: entry.attr,
            ),
          );
    }
    final bytes = fileData.remove(oldPath);
    if (bytes != null) fileData[newPath] = bytes;
  }

  @override
  Future<RemoteFile> open(
    String path, {
    SftpFileOpenMode mode = SftpFileOpenMode.read,
  }) async {
    final existing = fileData[path] ?? Uint8List.fromList([1, 2, 3, 4]);
    return _FakeRemoteFile(existing, (written) {
      fileData[path] = written;
      final parent = _parentOf(path);
      final name = _nameOf(path);
      final list = tree.putIfAbsent(parent, () => []);
      list.removeWhere((e) => e.filename == name);
      list.add(_file(name, size: written.length));
    });
  }

  @override
  Future<void> close() async {}

  @override
  Future<void> abort() async {}
}

Future<void> _pumpFileManager(
  WidgetTester tester, {
  required _FakeRemoteFileClient client,
  String initialPath = '/home/dev',
  Size surfaceSize = const Size(1200, 720),
  VoidCallback? onUserRemoteNavigation,
}) async {
  tester.view.physicalSize = surfaceSize;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  await tester.pumpWidget(
    ProviderScope(
      overrides: [serversProvider.overrideWith((ref) => const Stream.empty())],
      child: MaterialApp(
        theme: createMaidKitTheme(Brightness.light),
        home: Scaffold(
          body: FileManagementTabView(
            tab: FileManagementTab(
              id: 'fm-1',
              serverId: 1,
              serverName: 'prod-01',
              initialPath: initialPath,
            ),
            onUserRemoteNavigation: onUserRemoteNavigation,
            fileClientFactory: (_) async => client,
          ),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    EasyLocalization.logger.enableLevels = [];
    await EasyLocalization.ensureInitialized();
  });

  testWidgets(
    'selects row immediately on pointer down without double-tap delay',
    (tester) async {
      final client = _FakeRemoteFileClient({
        '/home/dev': [_dir('app'), _file('notes.txt', size: 2048)],
      });
      await _pumpFileManager(tester, client: client);

      final rowFinder = find.text('notes.txt');
      expect(rowFinder, findsOneWidget);

      // Send a single primary mouse down and pump a single frame (0ms delay).
      final gesture = await tester.startGesture(
        tester.getCenter(rowFinder),
        kind: PointerDeviceKind.mouse,
        buttons: kPrimaryMouseButton,
      );
      await tester.pump();
      await gesture.up();
      await tester.pump();

      // Status bar reflects 1 selected item immediately without waiting 300ms.
      expect(find.textContaining('fileManagerSelectedItems'), findsOneWidget);
    },
  );

  testWidgets('double click navigates into directory immediately', (
    tester,
  ) async {
    final client = _FakeRemoteFileClient({
      '/home/dev': [_dir('projects')],
      '/home/dev/projects': [_file('main.dart', size: 512)],
    });
    await _pumpFileManager(tester, client: client);

    final folderCenter = tester.getCenter(find.text('projects'));
    final first = await tester.startGesture(
      folderCenter,
      kind: PointerDeviceKind.mouse,
      buttons: kPrimaryMouseButton,
    );
    await tester.pump();
    await first.up();
    await tester.pump(const Duration(milliseconds: 50));

    final second = await tester.startGesture(
      folderCenter,
      kind: PointerDeviceKind.mouse,
      buttons: kPrimaryMouseButton,
    );
    await tester.pump();
    await second.up();
    await tester.pumpAndSettle();

    expect(find.text('main.dart'), findsOneWidget);
    expect(client.listedPaths, contains('/home/dev/projects'));
  });

  testWidgets('breadcrumbs navigate directly to ancestor directory', (
    tester,
  ) async {
    final client = _FakeRemoteFileClient({
      '/home/dev/projects': [_file('readme.md')],
      '/home': [_dir('dev')],
    });
    await _pumpFileManager(
      tester,
      client: client,
      initialPath: '/home/dev/projects',
    );

    expect(find.text('readme.md'), findsOneWidget);
    await tester.tap(find.text('home'));
    await tester.pumpAndSettle();

    expect(client.listedPaths.last, '/home');
    expect(find.text('dev'), findsOneWidget);
  });

  testWidgets('reports user navigation and not the initial listing', (
    tester,
  ) async {
    final client = _FakeRemoteFileClient({
      '/home/dev/projects': [_file('main.dart', size: 512)],
      '/home': [_dir('dev')],
    });
    var userNavigations = 0;
    await _pumpFileManager(
      tester,
      client: client,
      initialPath: '/home/dev/projects',
      onUserRemoteNavigation: () => userNavigations++,
    );

    expect(userNavigations, 0);

    await tester.tap(find.text('home'));
    await tester.pumpAndSettle();

    expect(client.listedPaths.last, '/home');
    expect(userNavigations, 1);
  });

  testWidgets('hidden files toggle shows and hides dotfiles', (tester) async {
    final client = _FakeRemoteFileClient({
      '/home/dev': [_file('.env', size: 64), _file('visible.txt', size: 128)],
    });
    await _pumpFileManager(tester, client: client);

    expect(find.text('visible.txt'), findsOneWidget);
    expect(find.text('.env'), findsNothing);

    await tester.tap(find.byIcon(Symbols.more_vert));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(Symbols.visibility_off));
    await tester.pumpAndSettle();

    expect(find.text('.env'), findsOneWidget);
  });

  testWidgets('breadcrumb path is left-aligned and toolbar buttons match size', (
    tester,
  ) async {
    final client = _FakeRemoteFileClient({
      '/srv/solar-network': [_file('index.ts')],
    });
    await _pumpFileManager(
      tester,
      client: client,
      initialPath: '/srv/solar-network',
    );

    // Breadcrumb segments sit near the left edge of the path bar, not pushed to
    // the right.
    final rootLeft = tester.getTopLeft(find.text('/')).dx;
    final editLeft = tester.getTopLeft(find.byIcon(Symbols.edit)).dx;
    expect(rootLeft, lessThan(editLeft - 400));

    // Secondary actions live in the overflow menu, not the first-layer toolbar.
    expect(find.byIcon(Symbols.visibility_off), findsNothing);
    expect(find.byIcon(Symbols.star_border), findsNothing);
    expect(find.byIcon(Symbols.create_new_folder), findsNothing);

    // The overflow menu button matches the compact size of other toolbar icons.
    final refreshButton = find.ancestor(
      of: find.byIcon(Symbols.refresh),
      matching: find.byType(IconButton),
    );
    final moreButton = find.ancestor(
      of: find.byIcon(Symbols.more_vert),
      matching: find.byType(IconButton),
    );
    expect(tester.getSize(moreButton), equals(tester.getSize(refreshButton)));
    expect(tester.getSize(moreButton), equals(const Size(30, 30)));
  });

  testWidgets('column header sorts by size', (tester) async {
    final client = _FakeRemoteFileClient({
      '/home/dev': [
        _file('small.txt', size: 100),
        _file('large.bin', size: 9000),
      ],
    });
    await _pumpFileManager(tester, client: client);

    // Default sort is Name ascending: large.bin before small.txt.
    expect(
      tester.getTopLeft(find.text('large.bin')).dy,
      lessThan(tester.getTopLeft(find.text('small.txt')).dy),
    );

    // Click Size header -> sorts by Size descending (large.bin first),
    // click again -> Size ascending (small.txt first).
    await tester.tap(find.text('fileManagerSize'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('fileManagerSize'));
    await tester.pumpAndSettle();

    expect(
      tester.getTopLeft(find.text('small.txt')).dy,
      lessThan(tester.getTopLeft(find.text('large.bin')).dy),
    );
  });

  testWidgets('virtualizes large directories with ListView.builder', (
    tester,
  ) async {
    final manyFiles = [
      for (var i = 0; i < 500; i++)
        _file('file_${i.toString().padLeft(4, '0')}.txt', size: i * 10),
    ];
    final client = _FakeRemoteFileClient({'/home/dev': manyFiles});
    await _pumpFileManager(tester, client: client);

    expect(find.text('file_0000.txt'), findsOneWidget);
    // Row 499 must not be eagerly built off-screen.
    expect(find.text('file_0499.txt'), findsNothing);
  });

  testWidgets('renders MaidKitEmptyState for empty folder', (tester) async {
    final emptyClient = _FakeRemoteFileClient({'/home/dev': const []});
    await _pumpFileManager(tester, client: emptyClient);
    expect(find.byType(MaidKitEmptyState), findsOneWidget);
  });

  testWidgets('renders MaidKitEmptyState for error with retry action', (
    tester,
  ) async {
    final errorClient = _FakeRemoteFileClient(
      const {},
      error: Exception('permission denied'),
    );
    await _pumpFileManager(tester, client: errorClient);
    expect(find.byType(MaidKitEmptyState), findsOneWidget);
    expect(find.text('commonRetry'), findsOneWidget);
  });

  testWidgets(
    'shares copy/paste clipboard across views and reports task progress',
    (tester) async {
      tester.view.physicalSize = const Size(1400, 720);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final client = _FakeRemoteFileClient(
        {
          '/src': [_file('report.txt', size: 12)],
          '/dst': [],
        },
        data: {'/src/report.txt': Uint8List.fromList('hello world!'.codeUnits)},
      );

      final container = ProviderContainer(
        overrides: [
          serversProvider.overrideWith((ref) => const Stream.empty()),
        ],
      );
      addTearDown(container.dispose);

      final observedTaskTitles = <String>[];
      container.listen<List<AppTaskProgress>>(taskProgressProvider, (_, next) {
        for (final task in next) {
          if (!observedTaskTitles.contains(task.title)) {
            observedTaskTitles.add(task.title);
          }
        }
      });

      await tester.pumpWidget(
        UncontrolledProviderScope(
          container: container,
          child: MaterialApp(
            theme: createMaidKitTheme(Brightness.light),
            home: Scaffold(
              body: Row(
                children: [
                  Expanded(
                    child: FileManagementTabView(
                      key: const ValueKey('sidebar-view'),
                      tab: const FileManagementTab(
                        id: 'sidebar-files-1',
                        serverId: 1,
                        serverName: 'prod-01',
                        initialPath: '/src',
                      ),
                      fileClientFactory: (_) async => client,
                    ),
                  ),
                  Expanded(
                    child: FileManagementTabView(
                      key: const ValueKey('tab-view'),
                      tab: const FileManagementTab(
                        id: 'fm-tab-1',
                        serverId: 1,
                        serverName: 'prod-01',
                        initialPath: '/dst',
                      ),
                      fileClientFactory: (_) async => client,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Select report.txt in the first view and copy via Cmd+C.
      final gesture = await tester.startGesture(
        tester.getCenter(find.text('report.txt')),
        kind: PointerDeviceKind.mouse,
        buttons: kPrimaryMouseButton,
      );
      await tester.pump();
      await gesture.up();
      await tester.pump();

      await tester.sendKeyDownEvent(LogicalKeyboardKey.metaLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyC);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.metaLeft);
      await tester.pumpAndSettle();

      // Shared clipboard state is visible in both views.
      final clipboard = container.read(fileClipboardProvider);
      expect(clipboard, isNotNull);
      expect(clipboard!.mode, FileClipboardMode.copy);
      expect(clipboard.entries.single.path, '/src/report.txt');
      expect(find.text('fileManagerPaste'), findsNWidgets(2));

      // Tap Paste in the second view's status bar.
      final pasteInTab = find.descendant(
        of: find.byKey(const ValueKey('tab-view')),
        matching: find.text('fileManagerPaste'),
      );
      await tester.tap(pasteInTab);
      await tester.pump();
      await tester.pumpAndSettle();

      // Task progress was recorded and file was streamed into /dst.
      expect(observedTaskTitles, isNotEmpty);
      expect(client.fileData['/dst/report.txt'], isNotNull);
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('tab-view')),
          matching: find.text('report.txt'),
        ),
        findsOneWidget,
      );

      // Flush the 3-second completed-task removal timer.
      await tester.pump(const Duration(seconds: 4));
    },
  );

  testWidgets(
    'drag and drop works across two single-pane views and refreshes both',
    (tester) async {
      tester.view.physicalSize = const Size(1400, 720);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final client = _FakeRemoteFileClient({
        '/src': [_file('archive.tar.gz', size: 256)],
        '/dst': [_file('existing.txt', size: 10)],
      });

      final container = ProviderContainer(
        overrides: [
          serversProvider.overrideWith((ref) => const Stream.empty()),
        ],
      );
      addTearDown(container.dispose);

      await tester.pumpWidget(
        UncontrolledProviderScope(
          container: container,
          child: MaterialApp(
            theme: createMaidKitTheme(Brightness.light),
            home: Scaffold(
              body: Row(
                children: [
                  Expanded(
                    child: FileManagementTabView(
                      key: const ValueKey('left-tab'),
                      tab: const FileManagementTab(
                        id: 'fm-left',
                        serverId: 1,
                        serverName: 'prod-01',
                        initialPath: '/src',
                      ),
                      fileClientFactory: (_) async => client,
                    ),
                  ),
                  Expanded(
                    child: FileManagementTabView(
                      key: const ValueKey('right-sidebar'),
                      tab: const FileManagementTab(
                        id: 'sidebar-files-1',
                        serverId: 1,
                        serverName: 'prod-01',
                        initialPath: '/dst',
                      ),
                      fileClientFactory: (_) async => client,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Drag archive.tar.gz from left-tab onto right-sidebar.
      final start = tester.getCenter(find.text('archive.tar.gz'));
      final end = tester.getCenter(find.byKey(const ValueKey('right-sidebar')));
      final drag = await tester.startGesture(start);
      await tester.pump();
      await drag.moveTo(end);
      await tester.pump();
      await drag.up();
      await tester.pumpAndSettle();

      expect(
        client.renames,
        contains(('/src/archive.tar.gz', '/dst/archive.tar.gz')),
      );
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('left-tab')),
          matching: find.text('archive.tar.gz'),
        ),
        findsNothing,
      );
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('right-sidebar')),
          matching: find.text('archive.tar.gz'),
        ),
        findsOneWidget,
      );

      await tester.pump(const Duration(seconds: 4));
    },
  );

  testWidgets('drag and drop onto a folder row moves file into that folder', (
    tester,
  ) async {
    final client = _FakeRemoteFileClient({
      '/home/dev': [_dir('target'), _file('draft.md', size: 64)],
      '/home/dev/target': [],
    });
    await _pumpFileManager(tester, client: client);

    final start = tester.getCenter(find.text('draft.md'));
    final end = tester.getCenter(find.text('target'));
    final drag = await tester.startGesture(start);
    await tester.pump();
    await drag.moveTo(end);
    await tester.pump();
    await drag.up();
    await tester.pumpAndSettle();

    expect(
      client.renames,
      contains(('/home/dev/draft.md', '/home/dev/target/draft.md')),
    );
    expect(find.text('draft.md'), findsNothing);

    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('FileDragHoverSwitch activates after hover delay', (
    tester,
  ) async {
    var activated = false;
    const dragData = FileDragData(
      sourceServerId: 1,
      sourceServerName: 'prod-01',
      sourceDirectory: '/src',
      sourceInstanceId: 'fm-1:remote',
      entries: [
        FileClipboardEntry(
          serverId: 1,
          serverName: 'prod-01',
          path: '/src/a.txt',
          name: 'a.txt',
          isDirectory: false,
        ),
      ],
    );

    await tester.pumpWidget(
      MaterialApp(
        theme: createMaidKitTheme(Brightness.light),
        home: Scaffold(
          body: Row(
            children: [
              const Draggable<FileDragData>(
                data: dragData,
                feedback: SizedBox(width: 20, height: 20),
                child: SizedBox(width: 80, height: 40, child: Text('drag-me')),
              ),
              FileDragHoverSwitch(
                enabled: true,
                delay: const Duration(milliseconds: 200),
                onActivate: () => activated = true,
                child: const SizedBox(
                  width: 80,
                  height: 40,
                  child: Text('tab-target'),
                ),
              ),
            ],
          ),
        ),
      ),
    );

    final start = tester.getCenter(find.text('drag-me'));
    final end = tester.getCenter(find.text('tab-target'));
    final drag = await tester.startGesture(start);
    await tester.pump();
    await drag.moveTo(end);
    await tester.pump(const Duration(milliseconds: 100));
    expect(activated, isFalse);

    await tester.pump(const Duration(milliseconds: 150));
    expect(activated, isTrue);

    await drag.up();
    await tester.pumpAndSettle();
  });
}
