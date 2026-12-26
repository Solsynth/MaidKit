import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
// ignore: implementation_imports
import 'package:easy_localization/src/localization.dart' as ez;
// ignore: implementation_imports
import 'package:easy_localization/src/translations.dart' as ez_tr;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:maid_kit/agent/agent_chat_view.dart';
import 'package:maid_kit/agent/agent_selection.dart';
import 'package:maid_kit/agent/conversation_store.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';
import 'package:maid_kit/servers/tabs_screen.dart';
import 'package:maid_kit/servers/terminal_color_scheme.dart';
import 'package:maid_kit/servers/terminal_session_adapter.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/servers/workspace_sidebar.dart';
import 'package:maid_kit/snippets/snippet_repository.dart';
import 'package:maid_kit/theme.dart';

class _StubConnectionManager extends SshConnectionManager {
  _StubConnectionManager() : super(() => throw UnimplementedError());
}

class _FakeTerminalAdapter
    implements TerminalSessionAdapter, TerminalDirectoryChanges {
  _FakeTerminalAdapter({this.cwd});

  String? cwd;
  VoidCallback? lastOpenFileManagement;
  final _directoryChanges = StreamController<String?>.broadcast();

  @override
  Stream<String?> get directoryChanges => _directoryChanges.stream;

  void setCwd(String? directory) {
    cwd = directory;
    _directoryChanges.add(directory);
  }

  @override
  Stream<Uint8List> get outgoingBytes => const Stream.empty();

  @override
  Stream<TerminalResize> get resizeEvents => const Stream.empty();

  @override
  Stream<bool> get taskRunning => const Stream.empty();

  @override
  Stream<TerminalTaskActivity> get taskActivity => const Stream.empty();

  @override
  bool get isTaskRunning => false;

  @override
  TerminalTaskActivity get currentTaskActivity =>
      const TerminalTaskActivity(running: false);

  @override
  String? get currentDirectory => cwd;

  @override
  int get bufferRows => 0;

  @override
  String? dumpHistory({int maxLines = 4000}) => null;

  @override
  void replayHistory(String text) {}

  @override
  SudoPromptReason? get sudoAutofillReady => null;

  @override
  void bindSudoAutofill(Stream<SudoPromptReason?> reasons) {}

  @override
  void write(Uint8List bytes) {}

  @override
  void sendInput(String text) {}

  @override
  void showKeyboard() {}

  @override
  void unfocus() {}

  @override
  Rect? get cursorGlobalRect => null;

  @override
  Widget buildView({
    bool autofocus = false,
    bool readOnly = false,
    bool showCursor = true,
    VoidCallback? onOpenFileManagement,
    bool? transparentBackground,
    TerminalColorScheme? colorScheme,
    FocusOnKeyEventCallback? onKeyEvent,
  }) {
    lastOpenFileManagement = onOpenFileManagement;
    return const SizedBox(key: ValueKey('sidebar-test-terminal'));
  }

  @override
  int find(String query, {bool caseSensitive = false}) => 0;

  @override
  void findJump(int index) {}

  @override
  void findClear() {}

  @override
  Future<void> dispose() async {}
}

class _StubSelectionNotifier extends AgentSelectionNotifier {
  @override
  Future<AgentSelectionSettings> build() async =>
      InMemoryAgentSelectionSettings();
}

Server _server(int id, String name) => Server(
  id: id,
  name: name,
  host: 'host-$id.example',
  port: 22,
  username: 'root',
  collectStats: false,
  collectSystemInfo: false,
  connectionType: 'ssh',
  maidCafeTerminalViaCloud: false,
);

TerminalTab _terminalTab(
  int serverId,
  String serverName, {
  _FakeTerminalAdapter? adapter,
}) => TerminalTab(
  id: 'terminal-$serverId',
  serverId: serverId,
  serverName: serverName,
  terminal: adapter ?? _FakeTerminalAdapter(),
  transport: TerminalTransport.ssh,
);

WorkspaceTab _tab(String id, SessionTab content) => WorkspaceTab(
  id: id,
  panes: {id: TabPane(id: id, tab: content)},
  layout: SessionLayoutLeaf(id),
  focusedPaneId: id,
);

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
    const channel = MethodChannel('plugins.flutter.io/path_provider');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async {
          return Directory.systemTemp.path;
        });
    final enMap = jsonDecode(
      File('assets/translations/en-US.json').readAsStringSync(),
    ) as Map<String, dynamic>;
    ez.Localization.load(
      const Locale('en', 'US'),
      translations: ez_tr.Translations(enMap),
      ignorePluralRules: false,
    );
  });

  Future<ProviderContainer> pumpWorkspace(
    WidgetTester tester, {
    List<Server> servers = const <Server>[],
    bool withAgentProviders = false,
    Size viewSize = const Size(1200, 800),
  }) async {
    tester.view.physicalSize = viewSize;
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      EasyLocalization(
        supportedLocales: const [Locale('en', 'US')],
        path: 'assets/translations',
        fallbackLocale: const Locale('en', 'US'),
        child: ProviderScope(
          overrides: [
            serversProvider.overrideWith((ref) => Stream.value(servers)),
            savedCredentialsProvider.overrideWith(
              (ref) => Stream.value(<SavedCredential>[]),
            ),
            scriptSnippetsProvider.overrideWith(
              (ref) => Stream.value(<ScriptSnippet>[]),
            ),
            biometricUnlockEnabledProvider.overrideWith(
              (ref) => Future.value(false),
            ),
            connectionManagerProvider.overrideWithValue(
              _StubConnectionManager(),
            ),
            cloudUserProvider.overrideWith((ref) async => null),
            if (withAgentProviders) ...[
              mcpServersProvider.overrideWith(
                (ref) => Stream.value(const <McpServer>[]),
              ),
              agentProvidersProvider.overrideWith(
                (ref) => Stream.value(const <AgentProvider>[]),
              ),
              agentProviderModelsProvider.overrideWith(
                (ref, providerId) => Stream.value(const <AgentProviderModel>[]),
              ),
              agentConversationsProvider.overrideWith(
                (ref) => Stream.value(const <AgentConversation>[]),
              ),
              agentSelectionProvider.overrideWith(
                () => _StubSelectionNotifier(),
              ),
            ],
          ],
          child: MaterialApp(
            theme: createMaidKitTheme(Brightness.light),
            home: const Scaffold(body: SessionsWorkspace()),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    return ProviderScope.containerOf(
      tester.element(find.byType(SessionsWorkspace)),
    );
  }

  testWidgets(
    'starts collapsed, stays collapsed for terminals, and follows the active host when opened',
    (tester) async {
      final first = _server(1, 'Alpha');
      final second = _server(2, 'Beta');
      final container = await pumpWorkspace(tester, servers: [first, second]);

      // Starts collapsed when no terminal is active.
      expect(container.read(workspaceSidebarProvider).visible, isFalse);
      expect(find.text('sidebarFiles'.tr()), findsNothing);

      final notifier = container.read(terminalTabsProvider.notifier);
      final dashboard = _tab('dashboard', const DashboardTab());
      final alpha = _tab('alpha-tab', _terminalTab(1, 'Alpha'));
      final beta = _tab('beta-tab', _terminalTab(2, 'Beta'));
      notifier.state = TerminalTabsState(
        tabs: [dashboard, alpha, beta],
        selectedTabId: alpha.id,
      );
      await tester.pumpAndSettle();

      // A terminal becoming active does not expand the sidebar on its own.
      expect(container.read(workspaceSidebarProvider).visible, isFalse);
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Alpha'])),
        findsNothing,
      );

      // Requesting it opens on the active terminal's host.
      await tester.tap(find.byTooltip('sidebarShow'.tr()));
      await tester.pumpAndSettle();
      expect(container.read(workspaceSidebarProvider).visible, isTrue);
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Alpha'])),
        findsOneWidget,
      );
      expect(find.text('sidebarFileConnectTitle'.tr()), findsOneWidget);

      // No close button inside the sidebar — universal toggle lives in tab bar.
      expect(
        find.descendant(
          of: find.byType(WorkspaceSidebar),
          matching: find.byTooltip('sidebarHide'.tr()),
        ),
        findsNothing,
      );

      notifier.selectTab(beta.id);
      await tester.pumpAndSettle();
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Beta'])),
        findsOneWidget,
      );

      // A manually opened sidebar stays open on non-terminal tabs and keeps
      // remembering the last followed host.
      notifier.selectTab(dashboard.id);
      await tester.pumpAndSettle();
      expect(container.read(workspaceSidebarProvider).visible, isTrue);
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Beta'])),
        findsOneWidget,
      );

      await tester.tap(find.byTooltip('sidebarHide'.tr()));
      await tester.pumpAndSettle();
      expect(container.read(workspaceSidebarProvider).visible, isFalse);
    },
  );

  testWidgets('follows the active terminal working directory', (tester) async {
    final server = _server(1, 'Alpha');
    final adapter = _FakeTerminalAdapter(cwd: '/srv/app');
    final container = await pumpWorkspace(tester, servers: [server]);
    final notifier = container.read(terminalTabsProvider.notifier);
    final dashboard = _tab('dashboard', const DashboardTab());
    final alpha = _tab('alpha-tab', _terminalTab(1, 'Alpha', adapter: adapter));
    notifier.state = TerminalTabsState(
      tabs: [dashboard, alpha],
      selectedTabId: alpha.id,
    );
    await tester.pump();
    expect(container.read(followedTerminalDirectoryProvider), '/srv/app');

    adapter.setCwd('/srv/app/lib');
    await tester.pump();
    expect(container.read(followedTerminalDirectoryProvider), '/srv/app/lib');

    notifier.selectTab(dashboard.id);
    await tester.pump();
    expect(container.read(followedTerminalDirectoryProvider), isNull);
  });

  testWidgets('fixed mode pins a server independent of the terminal', (
    tester,
  ) async {
    final first = _server(1, 'Alpha');
    final second = _server(2, 'Beta');
    final container = await pumpWorkspace(tester, servers: [first, second]);
    final notifier = container.read(terminalTabsProvider.notifier);
    final dashboard = _tab('dashboard', const DashboardTab());
    final alpha = _tab('alpha-tab', _terminalTab(1, 'Alpha'));
    notifier.state = TerminalTabsState(
      tabs: [dashboard, alpha],
      selectedTabId: alpha.id,
    );
    await tester.pumpAndSettle();
    expect(container.read(workspaceSidebarProvider).visible, isFalse);
    await tester.tap(find.byTooltip('sidebarShow'.tr()));
    await tester.pumpAndSettle();

    // Pin the currently followed server via the compact pin toggle.
    await tester.tap(find.byTooltip('sidebarFileFixed'.tr()));
    await tester.pumpAndSettle();
    expect(
      container.read(workspaceSidebarProvider).transferMode,
      FileTransferServerMode.fixed,
    );
    expect(container.read(workspaceSidebarProvider).fixedServerId, first.id);
    expect(
      find.descendant(
        of: find.byType(WorkspaceSidebar),
        matching: find.text(first.name),
      ),
      findsOneWidget,
    );

    // Switch pinned server via the host picker menu.
    await tester.tap(
      find.descendant(
        of: find.byType(WorkspaceSidebar),
        matching: find.text(first.name),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text(second.name).last);
    await tester.pumpAndSettle();
    expect(container.read(workspaceSidebarProvider).fixedServerId, second.id);

    // Pinned mode keeps the sidebar open and pinned on non-terminal tabs.
    notifier.selectTab(dashboard.id);
    await tester.pumpAndSettle();
    expect(container.read(workspaceSidebarProvider).visible, isTrue);
    expect(container.read(workspaceSidebarProvider).fixedServerId, second.id);
    expect(
      find.descendant(
        of: find.byType(WorkspaceSidebar),
        matching: find.text(second.name),
      ),
      findsOneWidget,
    );
  });

  testWidgets(
    'animates open/close via tab bar toggle, keeps agent chat, and opens history as a sheet',
    (tester) async {
      await pumpWorkspace(
        tester,
        withAgentProviders: true,
        viewSize: const Size(1024, 800),
      );

      // Starts closed on dashboard.
      expect(find.text('sidebarFiles'.tr()), findsNothing);

      // Tap tabbar toggle and verify mid-flight animation width is between 0 and full.
      await tester.tap(find.byTooltip('sidebarShow'.tr()));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      final sidebarBox = find.ancestor(
        of: find.byType(WorkspaceSidebar),
        matching: find.byType(ClipRect),
      );
      final midWidth = tester.getSize(sidebarBox.first).width;
      expect(midWidth, greaterThan(0));
      expect(midWidth, lessThan(320));

      await tester.pumpAndSettle();
      expect(find.text('sidebarFiles'.tr()), findsOneWidget);

      await tester.tap(find.text('sidebarAgent'.tr()));
      await tester.pumpAndSettle();
      expect(find.byType(AgentChatView), findsOneWidget);

      // History button opens a bottom sheet instead of a nested sidebar.
      await tester.tap(find.byTooltip('agentConversations'.tr()));
      await tester.pumpAndSettle();
      expect(find.text('agentChats'.tr()), findsOneWidget);
      Navigator.of(tester.element(find.text('agentChats'.tr()))).pop();
      await tester.pumpAndSettle();

      // Collapse and reopen via tabbar button; AgentChatView stays preserved.
      await tester.tap(find.byTooltip('sidebarHide'.tr()));
      await tester.pumpAndSettle();
      expect(find.text('sidebarFiles'.tr()), findsNothing);

      await tester.tap(find.byTooltip('sidebarShow'.tr()));
      await tester.pumpAndSettle();
      expect(find.byType(AgentChatView), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'terminal right-click open file management opens the sidebar at terminal cwd',
    (tester) async {
      final server = _server(1, 'Alpha');
      final adapter = _FakeTerminalAdapter(cwd: '/var/log/app');
      final container = await pumpWorkspace(tester, servers: [server]);
      final notifier = container.read(terminalTabsProvider.notifier);
      final dashboard = _tab('dashboard', const DashboardTab());
      final alpha = _tab(
        'alpha-tab',
        _terminalTab(1, 'Alpha', adapter: adapter),
      );
      notifier.state = TerminalTabsState(
        tabs: [dashboard, alpha],
        selectedTabId: alpha.id,
      );
      await tester.pumpAndSettle();

      // The sidebar stays closed for terminals until it is requested.
      expect(container.read(workspaceSidebarProvider).visible, isFalse);

      // Invoke the terminal context menu action.
      expect(adapter.lastOpenFileManagement, isNotNull);
      adapter.lastOpenFileManagement!();
      await tester.pumpAndSettle();

      final sidebarState = container.read(workspaceSidebarProvider);
      expect(sidebarState.visible, isTrue);
      expect(sidebarState.section, WorkspaceSidebarSection.files);
      expect(sidebarState.fileNavigationRequest?.serverId, server.id);
      expect(sidebarState.fileNavigationRequest?.path, '/var/log/app');
    },
  );
}
