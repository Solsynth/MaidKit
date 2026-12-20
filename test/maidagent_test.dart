import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:shared_preferences_platform_interface/in_memory_shared_preferences_async.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_async_platform_interface.dart';

import 'package:maid_kit/agent/maidagent/maidagent_agents.dart';
import 'package:maid_kit/agent/maidagent/maidagent_completion.dart';
import 'package:maid_kit/agent/maidagent/maidagent_composer.dart';
import 'package:maid_kit/agent/maidagent/maidagent_models.dart';
import 'package:maid_kit/agent/maidagent/maidagent_status_notifier.dart';
import 'package:maid_kit/agent/maidagent/maidagent_terminal.dart';
import 'package:maid_kit/agent/maidagent/maidagent_workspaces.dart';
import 'package:maid_kit/servers/home_mode.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/servers/workspace_snapshot.dart';

final _pngBytes = Uint8List.fromList([
  0x89,
  0x50,
  0x4E,
  0x47,
  0x0D,
  0x0A,
  0x1A,
  0x0A,
  0x00,
  0x00,
  0x00,
  0x0D,
  0x49,
  0x48,
  0x44,
  0x52,
]);

void main() {
  group('terminal parsing', () {
    test('strips ANSI and control sequences from plain text', () {
      final parsed = parseMaidAgentTerminal(
        '\x1b[32mhello\x1b[0m \x1b]0;title\x07world\r\nnext\x08',
      );
      expect(parsed.plainText, 'hello world\nnext');
      expect(parsed.displayText, contains('\x1b[32m'));
      expect(parsed.images, isEmpty);
    });

    test('extracts an iTerm2 OSC 1337 inline image', () {
      final encoded = base64Encode(_pngBytes);
      final parsed = parseMaidAgentTerminal(
        'before\n\x1b]1337;File=name=${base64Encode(utf8.encode('shot.png'))};inline=1:$encoded\x07after',
      );
      expect(parsed.images, hasLength(1));
      expect(parsed.images.single.mimeType, 'image/png');
      expect(parsed.images.single.name, 'shot.png');
      expect(parsed.images.single.bytes, _pngBytes);
      expect(parsed.plainText, contains('before'));
      expect(parsed.plainText, contains('after'));
      expect(parsed.displayText, isNot(contains('1337;File')));
    });

    test('extracts a chunked Kitty graphics image', () {
      final encoded = base64Encode(_pngBytes);
      final half = encoded.length ~/ 2;
      final chunk1 = encoded.substring(0, half);
      final chunk2 = encoded.substring(half);
      final parsed = parseMaidAgentTerminal(
        'x\x1b_Ga=T,f=100,m=1;$chunk1\x1b\\'
        '\x1b_Gm=0;$chunk2\x1b\\y',
      );
      expect(parsed.images, hasLength(1));
      expect(parsed.images.single.bytes, _pngBytes);
      expect(parsed.plainText, 'xy');
    });

    test('unwraps tmux DCS passthrough around an inline image', () {
      final encoded = base64Encode(_pngBytes);
      final inner = '\x1b]1337;File=inline=1:$encoded\x07';
      final passthrough =
          '\x1bPtmux;${inner.replaceAll('\x1b', '\x1b\x1b')}\x1b\\';
      final parsed = parseMaidAgentTerminal('a${passthrough}b');
      expect(parsed.images, hasLength(1));
      expect(parsed.plainText, 'ab');
    });
  });

  test('parses daemon session JSON and backend capabilities', () {
    final tmux = MaidAgentSession.fromDaemonJson(
      {
        'id': 'tmux:abc',
        'agent': 'omp',
        'title': 'Oh My Pi',
        'cwd': '/srv/app',
        'source': 'tmux',
        'status': 'running',
        'tmux_session': 'work',
        'tmux_pane': '%1',
        'managed': true,
        'supports_images': true,
      },
      serverId: 3,
      hostName: 'host',
    );
    expect(tmux.id, 'server-3:tmux:abc');
    expect(tmux.remoteId, 'tmux:abc');
    expect(tmux.kind, MaidAgentKind.omp);
    expect(tmux.supportsImages, isTrue);
    expect(tmux.isInteractive, isTrue);
    expect(tmux.isStructured, isFalse);
    expect(tmux.backend, MaidAgentBackend.tmux);
    expect(tmux.managed, isTrue);

    final rpc = MaidAgentSession.fromDaemonJson(
      {
        'id': 'sess-1',
        'agent': 'omp',
        'title': 'Oh My Pi',
        'cwd': '/srv/app',
        'backend': 'rpc',
        'status': 'idle',
        'model': 'vibesheep/group/primary-models',
        'reasoning_effort': 'high',
        'permission_mode': 'acceptEdits',
        'managed': true,
      },
      serverId: 3,
      hostName: 'host',
    );
    expect(rpc.id, 'server-3:sess-1');
    expect(rpc.backend, MaidAgentBackend.rpc);
    expect(rpc.isStructured, isTrue);
    expect(rpc.isInteractive, isTrue);
    expect(rpc.model, 'vibesheep/group/primary-models');
    expect(rpc.reasoningEffort, 'high');
    expect(rpc.permissionMode, MaidAgentPermissionMode.acceptEdits);

    final hook = MaidAgentSession.fromDaemonJson(
      {
        'id': 'hook:1',
        'agent': 'omp',
        'title': 'Hooked agent',
        'source': 'hook',
        'status': 'running',
        'managed': false,
      },
      serverId: 3,
      hostName: 'host',
    );
    expect(hook.backend, MaidAgentBackend.hook);
    expect(hook.isInteractive, isFalse);
    expect(hook.isReadOnly, isTrue);
  });

  test(
    'status watcher notifies on transitions only while the user is away',
    () async {
      final notifications = <MaidAgentStatusChange>[];
      MaidAgentSession session(String id, MaidAgentStatus status) =>
          MaidAgentSession(
            id: id,
            remoteId: id,
            kind: MaidAgentKind.omp,
            title: 'Oh My Pi',
            hostKey: 'server-1',
            hostName: 'host',
            serverId: 1,
            status: status,
          );
      final watcher = MaidAgentStatusWatcher(
        scan: () async => MaidAgentScanResult(
          sessions: [
            session('a', MaidAgentStatus.running),
            session('b', MaidAgentStatus.running),
            session('c', MaidAgentStatus.running),
          ],
          hostErrors: const {},
        ),
        isUserAttending: () async => false,
        notify: (change) async => notifications.add(change),
        idleCooldown: const Duration(seconds: 0),
      );
      // First scan is a baseline: no notifications.
      await watcher.diffForTest([
        session('a', MaidAgentStatus.running),
        session('b', MaidAgentStatus.running),
      ]);
      expect(notifications, isEmpty);
      // Transitions into waiting/exited/idle notify.
      await watcher.diffForTest([
        session('a', MaidAgentStatus.waiting),
        session('b', MaidAgentStatus.exited),
      ]);
      expect(notifications, hasLength(2));
      expect(notifications[0].previous, MaidAgentStatus.running);
      expect(notifications[0].current, MaidAgentStatus.waiting);
      expect(notifications[1].current, MaidAgentStatus.exited);
      // Unchanged statuses and vanished sessions stay quiet.
      await watcher.diffForTest([
        session('a', MaidAgentStatus.waiting),
        session('d', MaidAgentStatus.running),
      ]);
      expect(notifications, hasLength(2));
      // An attending user suppresses the notification (still records state).
      final attended = MaidAgentStatusWatcher(
        scan: () async =>
            MaidAgentScanResult(sessions: const [], hostErrors: const {}),
        isUserAttending: () async => true,
        notify: (change) async => notifications.add(change),
      );
      await attended.diffForTest([session('a', MaidAgentStatus.running)]);
      await attended.diffForTest([session('a', MaidAgentStatus.idle)]);
      expect(notifications, hasLength(2));
      // Idle re-notifies only after the cooldown elapses.
      await watcher.diffForTest([session('a', MaidAgentStatus.running)]);
      await watcher.diffForTest([session('a', MaidAgentStatus.idle)]);
      expect(notifications, hasLength(3));
      await watcher.diffForTest([session('a', MaidAgentStatus.running)]);
      await watcher.diffForTest([session('a', MaidAgentStatus.idle)]);
      expect(notifications, hasLength(4));
    },
  );

  test('openCodingAgents focuses the home tab in agents mode', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openCodingAgents();
    final state = container.read(terminalTabsProvider);
    expect(container.read(homeModeProvider), HomeMode.agents);
    expect(state.tabs, hasLength(1));
    expect(state.selectedTab?.tab, isA<DashboardTab>());
    expect(state.allTabs.whereType<CodingAgentsSessionTab>(), isEmpty);
    expect(container.read(dashboardFocusedProvider), isFalse);

    // Selecting the dashboard destination returns the home tab to its server view.
    notifier.openDashboard();
    expect(container.read(homeModeProvider), HomeMode.dashboard);
    expect(container.read(dashboardFocusedProvider), isTrue);
    expect(
      container.read(terminalTabsProvider).selectedTab?.tab,
      isA<DashboardTab>(),
    );
  });

  test('home mode toggles between dashboard and agents', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    expect(container.read(homeModeProvider), HomeMode.dashboard);
    container.read(homeModeProvider.notifier).toggle();
    expect(container.read(homeModeProvider), HomeMode.agents);
    container.read(homeModeProvider.notifier).toggle();
    expect(container.read(homeModeProvider), HomeMode.dashboard);
  });

  test('standalone CodingAgentsSessionTab still roundtrips in snapshot', () {
    const paneId = 'main';
    final state = TerminalTabsState(
      tabs: [
        WorkspaceTab(
          id: 'coding-agents',
          panes: {
            paneId: const TabPane(id: paneId, tab: CodingAgentsSessionTab()),
          },
          layout: SessionLayoutLeaf(paneId),
          focusedPaneId: paneId,
        ),
      ],
      selectedTabId: 'coding-agents',
    );
    final snapshot = WorkspaceSnapshot.capture(state, historyFor: (_) => '');
    final decoded = WorkspaceSnapshot.fromJson(snapshot.toJson());
    expect(decoded, isNotNull);
    final restored = resolveWorkspaceSnapshot(decoded!, const {});
    expect(
      restored.initialTabs
          .expand((t) => t.panes.values)
          .map((p) => p.tab)
          .whereType<CodingAgentsSessionTab>(),
      hasLength(1),
    );
  });

  test(
    'machine usage counts persist and rank the most-used machines first',
    () async {
      SharedPreferencesAsyncPlatform.instance =
          InMemorySharedPreferencesAsync.empty();
      final store = MaidAgentMachineUsageStore();
      expect(await store.load(), isEmpty);

      await store.record('server-2');
      await store.record('server-1');
      await store.record('server-2');

      final usage = await store.load();
      expect(usage['server-2'], 2);
      expect(usage['server-1'], 1);
    },
  );

  test('agent conversations open as workspace tabs, retarget in place and roundtrip snapshot', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    final tab = notifier.openMaidAgentConversation(
      conversationId: 'draft-1',
      title: 'New conversation',
      isDraft: true,
    );
    var state = container.read(terminalTabsProvider);
    expect(state.selectedTab?.tab, isA<MaidAgentConversationTab>());
    expect(state.allTabs.whereType<MaidAgentConversationTab>(), hasLength(1));

    // Opening the same conversation again focuses its existing tab.
    notifier.openMaidAgentConversation(
      conversationId: 'draft-1',
      title: 'New conversation',
      isDraft: true,
    );
    expect(
      container
          .read(terminalTabsProvider)
          .allTabs
          .whereType<MaidAgentConversationTab>(),
      hasLength(1),
    );

    // Sending the first message retargets the same workspace tab to the session.
    notifier.updateMaidAgentConversationTab(
      tab.id,
      conversationId: 'server-3:sess-1',
      title: 'Fix login',
      isDraft: false,
      working: true,
    );
    final updated = container
        .read(terminalTabsProvider)
        .allTabs
        .whereType<MaidAgentConversationTab>()
        .single;
    expect(updated.conversationId, 'server-3:sess-1');
    expect(updated.title, 'Fix login');
    expect(updated.isDraft, isFalse);
    expect(updated.working, isTrue);

    final snapshot = WorkspaceSnapshot.capture(
      container.read(terminalTabsProvider),
      historyFor: (_) => '',
    );
    final decoded = WorkspaceSnapshot.fromJson(snapshot.toJson());
    expect(decoded, isNotNull);
    final restored = resolveWorkspaceSnapshot(decoded!, const {});
    final restoredConversation = restored.initialTabs
        .expand((t) => t.panes.values)
        .map((p) => p.tab)
        .whereType<MaidAgentConversationTab>()
        .single;
    expect(restoredConversation.conversationId, 'server-3:sess-1');
    expect(restoredConversation.title, 'Fix login');
  });

  test('autocomplete query accepts bare @, mentions, and relative paths but not slash commands', () {
    expect(maidAgentCompletionQuery('@')?.query, '');
    expect(maidAgentCompletionQuery('fix @')?.hasAtPrefix, isTrue);
    expect(maidAgentCompletionQuery('@lib/agent/')?.query, 'lib/agent/');
    expect(maidAgentCompletionQuery('lib/ag')?.query, 'lib/ag');
    expect(maidAgentCompletionQuery('lib/ag')?.hasAtPrefix, isFalse);
    expect(maidAgentCompletionQuery('./')?.query, './');
    expect(maidAgentCompletionQuery('/'), isNull);
    expect(maidAgentCompletionQuery('/review'), isNull);
    expect(maidAgentCompletionQuery('plain words'), isNull);
    expect(
      maidAgentCompletionQuery(
        'fix @src',
        selection: const TextSelection.collapsed(offset: 5),
      )?.query,
      '',
    );
  });

  test(
    'machine agent preferences persist and order last/most-used agents first',
    () async {
      SharedPreferencesAsyncPlatform.instance =
          InMemorySharedPreferencesAsync.empty();
      final store = MaidAgentMachineAgentsStore();
      expect(await store.load(), isEmpty);

      await store.record('server-2', MaidAgentKind.claude);
      await store.record('server-2', MaidAgentKind.codex);
      await store.record('server-2', MaidAgentKind.claude);

      final loaded = await store.load();
      final preference = loaded['server-2']!;
      expect(preference.lastUsed, MaidAgentKind.claude);
      expect(preference.counts[MaidAgentKind.claude], 2);
      expect(preference.counts[MaidAgentKind.codex], 1);
      expect(loaded['server-9'], isNull);

      final catalog = [for (final def in maidAgentDefinitions) def.kind];
      expect(preference.ordered(catalog).take(2), [
        MaidAgentKind.claude,
        MaidAgentKind.codex,
      ]);
      expect(preference.usedKinds(catalog), [
        MaidAgentKind.claude,
        MaidAgentKind.codex,
      ]);
    },
  );

  test('daemon slash-command entries parse with aliases and source', () {
    final command = MaidAgentSlashCommand.fromJson({
      'name': 'handoff',
      'aliases': ['hand'],
      'description': 'Export a handoff brief · [--local]',
      'source': 'custom',
    });
    expect(command.name, '/handoff');
    expect(command.aliases, ['/hand']);
    expect(command.description, contains('Export a handoff brief'));
    expect(command.description, contains('[--local]'));
    expect(command.source, 'custom');
  });

  test('MaidAgentPromptRecall walks sent history from empty composer and yields on edit', () {
    final recall = MaidAgentPromptRecall();
    const history = ['second prompt', 'first prompt'];

    // Up from empty recalls newest prompt.
    final first = recall.handleArrow(
      isUp: true,
      text: '',
      selection: const TextSelection.collapsed(offset: 0),
      sentNewestFirst: history,
    );
    expect(first, 'second prompt');

    // Up again recalls older prompt.
    final second = recall.handleArrow(
      isUp: true,
      text: 'second prompt',
      selection: const TextSelection.collapsed(offset: 13),
      sentNewestFirst: history,
    );
    expect(second, 'first prompt');

    // Down returns to newer prompt, then back to empty.
    final back = recall.handleArrow(
      isUp: false,
      text: 'first prompt',
      selection: const TextSelection.collapsed(offset: 12),
      sentNewestFirst: history,
    );
    expect(back, 'second prompt');

    final cleared = recall.handleArrow(
      isUp: false,
      text: 'second prompt',
      selection: const TextSelection.collapsed(offset: 13),
      sentNewestFirst: history,
    );
    expect(cleared, '');

    // Once user edits recalled text, arrows yield to normal caret navigation.
    recall.handleArrow(
      isUp: true,
      text: '',
      selection: const TextSelection.collapsed(offset: 0),
      sentNewestFirst: history,
    );
    expect(
      recall.handleArrow(
        isUp: true,
        text: 'second prompt edited',
        selection: const TextSelection.collapsed(offset: 20),
        sentNewestFirst: history,
      ),
      isNull,
    );
  });

  test('draft conversation starts with agent and model unselected and uses /tmp scratchpad', () {
    final scratch = generateScratchpadPath();
    expect(scratch, startsWith('/tmp/maidagent-'));
    expect(scratch.length, greaterThan('/tmp/maidagent-'.length));

    final draft = MaidAgentDraft(
      id: 'draft-1',
      hostKey: 'server-1',
      hostName: 'build host',
      serverId: 1,
      cwd: scratch,
      isScratchpad: true,
      createdAt: DateTime(2026),
    );
    expect(draft.kind, isNull);
    expect(draft.model, isNull);
    expect(draft.isReadyToSend, isFalse);

    final withAgent = draft.copyWith(kind: MaidAgentKind.claude);
    expect(withAgent.isReadyToSend, isFalse);

    final ready = withAgent.copyWith(model: 'claude-sonnet-4-6');
    expect(ready.isReadyToSend, isTrue);

    expect(maidAgentModelPresets(MaidAgentKind.claude), contains('default'));
  });

  test('parses daemon HUD, todos and structured event fields', () {
    final hud = MaidAgentHud.fromJson({
      'context_used': 2500,
      'context_window': 100000,
      'todos': [
        {
          'name': 'Work',
          'tasks': [
            {'content': 'Read', 'status': 'completed'},
            {'content': 'Edit', 'status': 'in_progress'},
          ],
        },
      ],
      'cache_hit_rate': 0.6,
    });
    expect(hud.contextUsed, 2500);
    expect(hud.contextWindow, 100000);
    expect(hud.share, closeTo(0.025, 0.0001));
    expect(hud.cacheHitRate, closeTo(0.6, 0.0001));
    expect(hud.completedTodos, 1);
    expect(hud.todos, hasLength(2));
    expect(hud.todos.first.content, 'Read');
    expect(hud.todos.first.phase, 'Work');
    expect(hud.todos.last.isInProgress, isTrue);

    final event = MaidAgentEvent.fromDaemonJson({
      'id': 'tool:call-1',
      'kind': 'tool',
      'role': 'assistant',
      'title': 'Bash · ls',
      'tool_call_id': 'call-1',
      'tool_name': 'Bash',
      'tool_input': 'ls',
      'tool_output': 'file.txt',
      'tool_status': 'completed',
      'input_tokens': 10,
      'output_tokens': 5,
      'ttft_ms': 420,
      'cache_hit_rate': 0.6,
      'cost_usd': 0.001,
      'timestamp': '2026-12-18T16:00:00Z',
    });
    expect(event.toolCallId, 'call-1');
    expect(event.toolName, 'Bash');
    expect(event.toolStatus, MaidAgentToolStatus.completed);
    expect(event.toolOutput, 'file.txt');
    expect(event.inputTokens, 10);
    expect(event.ttftMs, 420);
    expect(event.cacheHitRate, closeTo(0.6, 0.0001));
    expect(event.costUsd, closeTo(0.001, 0.00001));

    final page = MaidAgentEventPage(events: const [], cursor: 3, hud: hud);
    expect(page.hud?.todos, hasLength(2));
  });
}
