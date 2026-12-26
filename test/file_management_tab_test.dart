import 'dart:async';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:maid_kit/servers/file_management_tab.dart';
import 'package:maid_kit/servers/remote_file_system.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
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

class _FakeRemoteFileClient implements RemoteFileClient {
  _FakeRemoteFileClient(this.tree, {this.error});

  final Map<String, List<SftpName>> tree;
  final Object? error;
  final List<String> listedPaths = [];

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
  Future<SftpFileAttrs> stat(String path, {bool followLink = true}) async =>
      SftpFileAttrs();

  @override
  Future<void> remove(String path) async {}

  @override
  Future<void> rmdir(String path) async {}

  @override
  Future<void> mkdir(String path) async {}

  @override
  Future<void> rename(String oldPath, String newPath) async {}

  @override
  Future<RemoteFile> open(
    String path, {
    SftpFileOpenMode mode = SftpFileOpenMode.read,
  }) => throw UnimplementedError();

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
}
