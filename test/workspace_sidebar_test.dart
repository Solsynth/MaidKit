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

class _FakeTerminalAdapter implements TerminalSessionAdapter {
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
  String? get currentDirectory => null;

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
    bool? transparentBackground,
    TerminalColorScheme? colorScheme,
    FocusOnKeyEventCallback? onKeyEvent,
  }) => const SizedBox(key: ValueKey('sidebar-test-terminal'));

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

TerminalTab _terminalTab(int serverId, String serverName) => TerminalTab(
  id: 'terminal-$serverId',
  serverId: serverId,
  serverName: serverName,
  terminal: _FakeTerminalAdapter(),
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
    'auto follow tracks the active terminal and keeps the last host',
    (tester) async {
      final first = _server(1, 'Alpha');
      final second = _server(2, 'Beta');
      final container = await pumpWorkspace(tester, servers: [first, second]);
      final notifier = container.read(terminalTabsProvider.notifier);
      final dashboard = _tab('dashboard', const DashboardTab());
      final alpha = _tab('alpha-tab', _terminalTab(1, 'Alpha'));
      final beta = _tab('beta-tab', _terminalTab(2, 'Beta'));
      notifier.state = TerminalTabsState(
        tabs: [dashboard, alpha, beta],
        selectedTabId: alpha.id,
      );
      await tester.pumpAndSettle();

      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Alpha'])),
        findsOneWidget,
      );
      expect(find.text('sidebarFileConnectTitle'.tr()), findsOneWidget);

      notifier.selectTab(beta.id);
      await tester.pumpAndSettle();
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Beta'])),
        findsOneWidget,
      );

      // A non-terminal tab keeps the last followed host instead of blanking.
      notifier.selectTab(dashboard.id);
      await tester.pumpAndSettle();
      expect(
        find.text('sidebarFileFollowing'.tr(args: ['Beta'])),
        findsOneWidget,
      );
    },
  );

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

    await tester.tap(find.text('sidebarFileFixed'.tr()));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<DropdownButton<int>>(find.byType(DropdownButton<int>))
          .value,
      first.id,
    );

    await tester.tap(find.byType(DropdownButton<int>));
    await tester.pumpAndSettle();
    await tester.tap(find.text(second.name).last);
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<DropdownButton<int>>(find.byType(DropdownButton<int>))
          .value,
      second.id,
    );

    // Following another terminal does not move the pinned server.
    notifier.selectTab(dashboard.id);
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<DropdownButton<int>>(find.byType(DropdownButton<int>))
          .value,
      second.id,
    );
  });

  testWidgets('the sidebar collapses, reopens, and keeps its agent chat', (
    tester,
  ) async {
    await pumpWorkspace(
      tester,
      withAgentProviders: true,
      viewSize: const Size(1024, 800),
    );

    await tester.tap(
      find.descendant(
        of: find.byType(WorkspaceSidebar),
        matching: find.byTooltip('sidebarHide'.tr()),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('sidebarFiles'.tr()), findsNothing);

    await tester.tap(find.byTooltip('sidebarShow'.tr()));
    await tester.pumpAndSettle();
    expect(find.text('sidebarFiles'.tr()), findsOneWidget);

    await tester.tap(find.text('sidebarAgent'.tr()));
    await tester.pumpAndSettle();
    expect(find.byType(AgentChatView), findsOneWidget);

    await tester.tap(
      find.descendant(
        of: find.byType(WorkspaceSidebar),
        matching: find.byTooltip('sidebarHide'.tr()),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('sidebarShow'.tr()));
    await tester.pumpAndSettle();
    expect(find.byType(AgentChatView), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
