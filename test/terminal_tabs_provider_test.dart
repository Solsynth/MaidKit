import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/terminal_session_adapter.dart';
import 'package:maid_kit/servers/terminal_color_scheme.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';

void main() {
  test('a MaidCafe terminal reports the transport it actually uses', () {
    // The status bar names the connection, so the relay — which rides the cloud
    // and needs no reachable daemon — cannot read as a direct connection.
    expect(
      maidCafeTerminalTransport(
        const MaidCafeTerminalTarget(
          baseUrl: 'http://127.0.0.1:8747',
          secret: 'secret',
        ),
      ),
      TerminalTransport.maidCafeDirect,
    );
    expect(
      maidCafeTerminalTransport(
        const MaidCafeTerminalTarget(
          baseUrl: 'https://mkc.solsynth.dev',
          secret: '',
          relayDaemonId: 'daemon-1',
        ),
      ),
      TerminalTransport.maidCafeRelay,
    );
  });

  test('every transport names itself for the tooltip', () {
    for (final transport in TerminalTransport.values) {
      expect(transport.labelKey, startsWith('terminalTransport'));
    }
    // Distinct keys, so no two transports read the same in the tooltip.
    expect(
      TerminalTransport.values.map((t) => t.labelKey).toSet().length,
      TerminalTransport.values.length,
    );
  });

  test('executes a saved snippet in the requested terminal', () {
    final adapter = _RecordingTerminalAdapter();
    final container = ProviderContainer();
    addTearDown(container.dispose);

    final notifier = container.read(terminalTabsProvider.notifier);
    final tab = TerminalTab(
      id: 'terminal-1',
      serverId: 1,
      serverName: 'Test server',
      terminal: adapter,
      transport: TerminalTransport.ssh,
    );
    notifier.state = TerminalTabsState(
      tabs: [
        WorkspaceTab(
          id: tab.id,
          panes: {'pane-1': TabPane(id: 'pane-1', tab: tab)},
          layout: const SessionLayoutLeaf('pane-1'),
          focusedPaneId: 'pane-1',
        ),
      ],
      selectedTabId: tab.id,
    );

    final now = DateTime.utc(2026, 1, 1);
    notifier.executeSnippet(
      'terminal-1',
      ScriptSnippet(
        id: 1,
        name: 'Deploy',
        script: '  echo start\n./deploy.sh\n\n',
        excludedFromAutocomplete: false,
        dangerous: false,
        createdAt: now,
        updatedAt: now,
      ),
    );

    expect(adapter.inputs, ["eval '  echo start\n./deploy.sh'\n"]);
  });

  test('a split adds an empty pane to the tab instead of a second tab', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openFileManagement(const _ServerStub());
    notifier.splitSelectedTab(SessionSplitAxis.horizontal);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(2), reason: 'dashboard + the file manager');
    final split = state.tabs.last;
    expect(split.hasSplits, isTrue);
    expect(split.panes, hasLength(2));
    expect(split.layout.paneIds, containsAll(split.panes.keys));
    // Nothing is cloned: the new pane is the launcher's, waiting for a choice.
    expect(split.panes[split.focusedPaneId]!.isEmpty, isTrue);
    expect(split.tabs, hasLength(1));
    expect(state.selectedTabId, split.id);
  });

  test('the dashboard tab never splits', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.splitSelectedTab(SessionSplitAxis.horizontal);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(1));
    expect(state.tabs.single.hasSplits, isFalse);
    expect(state.tabs.single.focusedPane!.isEmpty, isFalse);
  });

  test('a pick mounts in the pane that asked, not in a new tab', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openFileManagement(const _ServerStub());
    notifier.splitSelectedTab(SessionSplitAxis.vertical);
    final split = container.read(terminalTabsProvider).tabs.last;
    final paneId = split.focusedPaneId;

    notifier.openServerDetails(const _ServerStub(), paneId: paneId);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(2), reason: 'no third tab is created');
    final mounted = state.tabs.last;
    expect(mounted.focusedPaneId, paneId);
    // The pane gets an instance with an id of its own, so the same page can
    // also stand in another pane under a different identity.
    expect(mounted.panes[paneId]!.tab, isA<ServerDetailTab>());
    expect(mounted.panes[paneId]!.tab!.id, isNot('server-1'));
    expect(mounted.tabs, hasLength(2));
  });

  test('closing a pane keeps the tab and its other viewport', () async {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openFileManagement(const _ServerStub());
    notifier.splitSelectedTab(SessionSplitAxis.vertical);
    final split = container.read(terminalTabsProvider).tabs.last;
    final kept = split.panes.entries
        .firstWhere((entry) => entry.key != split.focusedPaneId)
        .value;

    await notifier.closePaneInTab(split.id, split.focusedPaneId);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(2));
    final remaining = state.tabs.last;
    expect(remaining.hasSplits, isFalse);
    expect(remaining.panes.values.single.tab!.id, kept.tab!.id);
    expect(state.selectedTabId, remaining.id);
  });

  test('closing a split tab closes every pane it owns', () async {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openFileManagement(const _ServerStub());
    notifier.splitSelectedTab(SessionSplitAxis.horizontal);
    final split = container.read(terminalTabsProvider).tabs.last;

    await notifier.closeTab(split.id);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(1));
    expect(state.tabs.single.tab, isA<DashboardTab>());
    expect(state.selectedTabId, 'dashboard');
  });

  test('a file manager never mounts into a terminal tab pane', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);
    final terminal = TerminalTab(
      id: 'terminal-1',
      serverId: 1,
      serverName: 'Server 1',
      terminal: _RecordingTerminalAdapter(),
      transport: TerminalTransport.ssh,
    );
    final base = WorkspaceTab(
      id: terminal.id,
      panes: {'pane-1': TabPane(id: 'pane-1', tab: terminal)},
      layout: const SessionLayoutLeaf('pane-1'),
      focusedPaneId: 'pane-1',
    );
    notifier.state = TerminalTabsState(tabs: [base], selectedTabId: base.id);
    notifier.splitSelectedTab(SessionSplitAxis.horizontal);
    final emptyPaneId = container
        .read(terminalTabsProvider)
        .tabs
        .single
        .focusedPaneId;

    notifier.openFileManagement(const _ServerStub(), paneId: emptyPaneId);

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(2));
    expect(state.tabs.first.panes[emptyPaneId]!.isEmpty, isTrue);
    expect(state.tabs.last.focusedPane!.tab, isA<FileManagementTab>());
    expect(state.selectedTabId, state.tabs.last.id);
  });

  test('the dashboard opens file management as a regular tab', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openFileManagement(const _ServerStub());

    final state = container.read(terminalTabsProvider);
    expect(state.tabs, hasLength(2));
    final opened = state.tabs.last;
    expect(opened.hasSplits, isFalse);
    expect(opened.focusedPane!.tab, isA<FileManagementTab>());
  });
}

class _ServerStub extends Server {
  const _ServerStub()
    : super(
        id: 1,
        name: 'Server 1',
        host: '10.0.0.1',
        port: 22,
        username: 'root',
        collectStats: false,
        collectSystemInfo: false,
        connectionType: 'ssh',
        maidCafeTerminalViaCloud: false,
      );
}

class _RecordingTerminalAdapter implements TerminalSessionAdapter {
  final inputs = <String>[];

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
  void sendInput(String text) => inputs.add(text);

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
  }) => const SizedBox.shrink();

  @override
  int find(String query, {bool caseSensitive = false}) => 0;

  @override
  void findJump(int index) {}

  @override
  void findClear() {}

  @override
  Future<void> dispose() async {}
}
