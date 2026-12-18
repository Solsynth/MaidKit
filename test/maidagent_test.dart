import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:shared_preferences_platform_interface/in_memory_shared_preferences_async.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_async_platform_interface.dart';

import 'package:maid_kit/agent/maidagent/maidagent_agents.dart';
import 'package:maid_kit/agent/maidagent/maidagent_capabilities.dart';
import 'package:maid_kit/agent/maidagent/maidagent_completion.dart';
import 'package:maid_kit/agent/maidagent/maidagent_composer.dart';
import 'package:maid_kit/agent/maidagent/maidagent_conversation_store.dart';
import 'package:maid_kit/agent/maidagent/maidagent_models.dart';
import 'package:maid_kit/agent/maidagent/maidagent_local_daemon.dart';
import 'package:maid_kit/agent/maidagent/maidagent_protocol.dart';
import 'package:maid_kit/agent/maidagent/maidagent_runner.dart';
import 'package:maid_kit/agent/maidagent/maidagent_service.dart';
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
  group('agent detection', () {
    test('recognises commands, argv hints and titles', () {
      expect(
        detectMaidAgent(command: '/usr/local/bin/codex'),
        MaidAgentKind.codex,
      );
      expect(
        detectMaidAgent(args: '/opt/oh-my-pi/dist/cli.js'),
        MaidAgentKind.omp,
      );
      expect(
        detectMaidAgent(
          args: '/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js',
        ),
        MaidAgentKind.claude,
      );
      expect(detectMaidAgent(command: 'opencode'), MaidAgentKind.opencode);
      expect(
        detectMaidAgent(command: 'antigravity-cli'),
        MaidAgentKind.antigravity,
      );
      expect(detectMaidAgent(command: 'pi'), MaidAgentKind.pi);
      expect(detectMaidAgent(title: 'π Oh My Pi'), MaidAgentKind.omp);
      expect(
        detectMaidAgent(title: 'Claude Code — working'),
        MaidAgentKind.claude,
      );
      expect(detectMaidAgent(command: 'bash'), MaidAgentKind.unknown);
    });

    test('builds only managed maidagent tmux sessions and ignores unmanaged panes and processes', () {
      const paneRows =
          'maidagent-c1d2\t0\t1\t%3\tbash\t/srv/app\t1234\t1\t2\tclaude — session\n'
          'work\t0\t2\t%4\tclaude\t/srv/other\t1300\t1\t1\tClaude Code';
      const procRows =
          ' 1234 1 bash /bin/bash\n'
          ' 1250 1234 node /opt/omp/dist/cli.js\n'
          ' 2000 1 codex /usr/bin/codex --model x\n';
      final sessions = buildMaidAgentSessionsFromHost(
        tmuxOutput: paneRows,
        psOutput: procRows,
        source: MaidAgentSource.ssh,
        hostKey: 'server-7',
        hostName: 'build host',
        serverId: 7,
      );
      expect(sessions, hasLength(1));
      final tmux = sessions.single;
      expect(tmux.managed, isTrue);
      expect(tmux.kind, MaidAgentKind.omp);
      expect(tmux.cwd, '/srv/app');
      expect(tmux.tmuxPane, '%3');
      expect(tmux.serverId, 7);
      expect(tmux.isInteractive, isTrue);
    });
  });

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

  group('JSONL session logs', () {
    test('parses Claude Code messages, tools and images', () {
      final log = [
        jsonEncode({
          'type': 'user',
          'message': {
            'role': 'user',
            'content': [
              {'type': 'text', 'text': 'fix the bug'},
            ],
          },
        }),
        jsonEncode({
          'type': 'assistant',
          'message': {
            'role': 'assistant',
            'content': [
              {'type': 'text', 'text': 'reading files'},
              {
                'type': 'tool_use',
                'name': 'read_file',
                'input': {'path': 'lib/main.dart'},
              },
              {
                'type': 'image',
                'source': {
                  'type': 'base64',
                  'media_type': 'image/png',
                  'data': base64Encode(_pngBytes),
                },
              },
            ],
          },
        }),
      ].join('\n');
      final events = parseMaidAgentJsonLines(log);
      expect(events.map((e) => e.kind), [
        MaidAgentEventKind.message,
        MaidAgentEventKind.message,
        MaidAgentEventKind.tool,
        MaidAgentEventKind.image,
      ]);
      expect(events[0].role, 'user');
      expect(events[2].title, 'read_file');
      expect(events[3].images.single.bytes, _pngBytes);
    });

    test('parses Codex rollout records', () {
      final log = [
        jsonEncode({
          'type': 'response_item',
          'payload': {
            'type': 'message',
            'role': 'assistant',
            'content': [
              {'type': 'output_text', 'text': 'done'},
            ],
          },
        }),
        jsonEncode({
          'type': 'event_msg',
          'payload': {'type': 'agent_message', 'message': 'all set'},
        }),
      ].join('\n');
      final events = parseMaidAgentJsonLines(log);
      expect(events, hasLength(2));
      expect(events[0].text, 'done');
      expect(events[1].text, 'all set');
    });
  });

  test('parses daemon session JSON', () {
    final session = MaidAgentSession.fromDaemonJson(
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
    expect(session.id, 'server-3:tmux:abc');
    expect(session.remoteId, 'tmux:abc');
    expect(session.kind, MaidAgentKind.omp);
    expect(session.supportsImages, isTrue);
    expect(session.isInteractive, isTrue);
    expect(session.managed, isTrue);
  });

  test('parses local daemon session JSON without a server row', () {
    final session = MaidAgentSession.fromDaemonJson(
      {
        'id': 'local-session',
        'agent': 'antigravity',
        'title': 'Fix tests',
        'cwd': '/Users/me/app',
        'status': 'running',
        'managed': true,
      },
      hostName: 'This device',
      hostKey: 'local',
    );
    expect(session.id, 'local:local-session');
    expect(session.remoteId, 'local-session');
    expect(session.hostKey, 'local');
    expect(session.hostName, 'This device');
    expect(session.serverId, isNull);
    expect(session.kind, MaidAgentKind.antigravity);
    expect(session.source, MaidAgentSource.daemon);
    expect(session.isInteractive, isTrue);
    expect(session.isReadOnly, isFalse);
  });

  group('local MaidCafe daemon config', () {
    test('parses loopback listen, wildcard bind and secret precedence', () {
      final config = parseMaidAgentLocalDaemonConfigToml('''
[daemon]
listen = "127.0.0.1:9001"
metricsSecret = "metrics-secret"

[daemon.agent]
enabled = true
''');
      expect(config, isNotNull);
      expect(config!.url, 'http://127.0.0.1:9001');
      expect(config.secret, 'metrics-secret');

      final wildcard = parseMaidAgentLocalDaemonConfigToml('''
[daemon]
listen = "0.0.0.0:8747"
metricsSecret = "metrics-secret"

[daemon.agent]
secret = "agent-secret"
''');
      expect(wildcard!.url, 'http://127.0.0.1:8747');
      expect(wildcard.secret, 'agent-secret');
    });

    test('discovers a config file when no URL is saved', () async {
      SharedPreferencesAsyncPlatform.instance =
          InMemorySharedPreferencesAsync.empty();
      final temp = await Directory.systemTemp.createTemp(
        'maidagent_local_daemon_test',
      );
      addTearDown(() async {
        if (await temp.exists()) await temp.delete(recursive: true);
      });
      final file = File('${temp.path}/config.local.toml');
      await file.writeAsString('''
[daemon]
listen = "127.0.0.1:8747"
metricsSecret = "found-secret"
''');
      final store = MaidAgentLocalDaemonStore(
        discoverLocalConfig: true,
        configCandidates: [file.path],
      );
      final config = await store.load();
      expect(config.url, 'http://127.0.0.1:8747');
      expect(config.secret, 'found-secret');
      expect(config.sourcePath, file.path);
      expect(config.isAutoDiscovered, isTrue);
    });
  });

  test('status inference from tmux pane rows', () {
    final now = DateTime.now();
    final fresh = (now.millisecondsSinceEpoch ~/ 1000).toString();
    final stale =
        (now.subtract(const Duration(hours: 1)).millisecondsSinceEpoch ~/ 1000)
            .toString();
    final panes = parseMaidAgentTmuxPanes(
      [
        'work\t0\t1\t%1\tomp\t/srv/app\t101\t1\t2\t0\t$fresh\tOh My Pi',
        'work\t0\t2\t%2\tbash\t/srv/app\t102\t1\t2\t1\t$stale\tbash',
      ].join('\n'),
    );
    expect(panes, hasLength(2));
    expect(
      maidAgentPaneStatus(dead: false, activity: panes[0].activity, now: now),
      MaidAgentStatus.running,
    );
    expect(
      maidAgentPaneStatus(dead: true, activity: panes[1].activity, now: now),
      MaidAgentStatus.exited,
    );
    expect(
      maidAgentPaneStatus(
        dead: false,
        activity:
            now.subtract(const Duration(minutes: 5)).millisecondsSinceEpoch ~/
            1000,
        now: now,
      ),
      MaidAgentStatus.idle,
    );
    // Legacy rows (no dead/activity) stay running instead of flapping.
    expect(
      maidAgentPaneStatus(dead: false, activity: null, now: now),
      MaidAgentStatus.running,
    );
  });

  test('builds managed sessions with inferred status and ignores unmanaged panes', () {
    final now = DateTime.now();
    final stale =
        now.subtract(const Duration(minutes: 1)).millisecondsSinceEpoch ~/ 1000;
    final sessions = buildMaidAgentSessionsFromHost(
      tmuxOutput: [
        // A live managed omp pane, silent for a minute: idle.
        'maidagent-live\t0\t1\t%1\tomp\t/srv/app\t101\t1\t2\t0\t$stale\tOh My Pi',
        // A dead managed pane whose title detection lost the agent.
        'maidagent-a1b2\t0\t2\t%2\tbash\t/srv/app\t102\t1\t0\t1\t$stale\t',
        // An unmanaged pane should be ignored.
        'work\t0\t3\t%3\tomp\t/srv/app\t103\t1\t2\t0\t$stale\tOh My Pi',
      ].join('\n'),
      psOutput: '  101 1 omp omp /opt/oh-my-pi/dist/cli.js\n',
      source: MaidAgentSource.ssh,
      hostKey: 'server-7',
      hostName: 'host',
      serverId: 7,
    );
    expect(sessions, hasLength(2));
    final live = sessions.firstWhere((s) => s.pid == 101);
    expect(live.status, MaidAgentStatus.idle);
    final dead = sessions.firstWhere((s) => s.pid == 102);
    expect(dead.kind, MaidAgentKind.unknown);
    expect(dead.status, MaidAgentStatus.exited);
    expect(dead.managed, isTrue);
    // An unmanaged pane stays invisible.
    final onlyDead = buildMaidAgentSessionsFromHost(
      tmuxOutput: 'work\t0\t3\t%3\tbash\t/srv/app\t103\t1\t2\t1\t$stale\tbash',
      psOutput: '',
      source: MaidAgentSource.ssh,
      hostKey: 'server-7',
      hostName: 'host',
      serverId: 7,
    );
    expect(onlyDead, isEmpty);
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
            source: MaidAgentSource.local,
            hostKey: 'local',
            hostName: 'This device',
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

  test('parses git status porcelain and numstat with branch, ahead/behind, and renames', () {
    const porcelain = '''
## feat/agent-overhaul...origin/feat/agent-overhaul [ahead 2, behind 1]
 M lib/agent/maidagent/maidagent_view.dart
A  lib/agent/maidagent/maidagent_diff_panel.dart
R  old/path.dart -> new/path.dart
?? untracked.txt
''';
    const numstat = '''
42\t10\tlib/agent/maidagent/maidagent_view.dart
120\t0\tlib/agent/maidagent/maidagent_diff_panel.dart
''';
    final status = parseMaidAgentGitStatus(
      porcelain: porcelain,
      numstat: numstat,
      isWorktree: true,
    );
    expect(status.isGitRepo, isTrue);
    expect(status.branch, 'feat/agent-overhaul');
    expect(status.upstream, 'origin/feat/agent-overhaul');
    expect(status.ahead, 2);
    expect(status.behind, 1);
    expect(status.isWorktree, isTrue);
    expect(status.files, hasLength(4));
    expect(status.totalAdditions, 162);
    expect(status.totalDeletions, 10);

    expect(status.files[0].path, 'lib/agent/maidagent/maidagent_view.dart');
    expect(status.files[0].statusCode, 'M');
    expect(status.files[0].additions, 42);
    expect(status.files[0].deletions, 10);

    expect(status.files[1].statusCode, 'A');
    expect(status.files[1].isStaged, isTrue);

    expect(status.files[2].path, 'new/path.dart');
    expect(status.files[2].statusCode, 'R');

    expect(status.files[3].path, 'untracked.txt');
    expect(status.files[3].isUntracked, isTrue);
    expect(status.files[3].statusCode, 'U');
  });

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
    'omp/pi adapter keeps tool results on the tool card, not agent output',
    () {
      final decoder = MaidAgentProtocolDecoder(MaidAgentKind.omp);
      final timeline = <MaidAgentEvent>[];

      const lines = [
        '{"type":"tool_execution_start","toolCallId":"call_1","toolName":"read","args":{"path":"README.md"}}',
        '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Let me read it."}]}}',
        '{"type":"tool_execution_end","toolCallId":"call_1","toolName":"read","result":{"content":[{"type":"text","text":"file body"}]},"isError":false}',
        '{"type":"message_end","message":{"role":"toolResult","toolCallId":"call_1","toolName":"read","content":[{"type":"text","text":"file body"}],"isError":false}}',
        '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}',
      ];

      for (final line in lines) {
        final delta = decoder.decodeLine(line);
        MaidAgentProtocolDecoder.applyDelta(timeline, delta);
      }

      expect(timeline, hasLength(3));
      expect(timeline[0].kind, MaidAgentEventKind.tool);
      expect(timeline[0].toolOutput, 'file body');
      expect(timeline[0].toolStatus, MaidAgentToolStatus.completed);
      expect(timeline[1].kind, MaidAgentEventKind.message);
      expect(timeline[1].text, 'Let me read it.');
      expect(timeline[2].kind, MaidAgentEventKind.message);
      expect(timeline[2].text, 'Done.');
      expect(timeline.where((e) => e.text == 'file body'), isEmpty);
    },
  );

  test(
    'omp/pi toolResult message marks a failed call when isError is true',
    () {
      final decoder = MaidAgentProtocolDecoder(MaidAgentKind.pi);
      final timeline = <MaidAgentEvent>[];

      for (final line in const [
        '{"type":"tool_execution_start","toolCallId":"call_2","toolName":"bash","args":{"command":"false"}}',
        '{"type":"message_end","message":{"role":"toolResult","toolCallId":"call_2","content":[{"type":"text","text":"command failed"}],"isError":true}}',
      ]) {
        MaidAgentProtocolDecoder.applyDelta(timeline, decoder.decodeLine(line));
      }

      expect(timeline, hasLength(1));
      expect(timeline.single.kind, MaidAgentEventKind.tool);
      expect(timeline.single.toolOutput, 'command failed');
      expect(timeline.single.toolStatus, MaidAgentToolStatus.failed);
    },
  );

  test(
    'machine usage counts persist and rank the most-used machines first',
    () async {
      SharedPreferencesAsyncPlatform.instance =
          InMemorySharedPreferencesAsync.empty();
      final store = MaidAgentMachineUsageStore();
      expect(await store.load(), isEmpty);

      await store.record('server-2');
      await store.record('local');
      await store.record('server-2');

      final usage = await store.load();
      expect(usage['server-2'], 2);
      expect(usage['local'], 1);
    },
  );

  test(
    'MaidAgent conversations persist sessions and timelines to disk',
    () async {
      final temp = await Directory.systemTemp.createTemp(
        'maidagent_conversations_test',
      );
      addTearDown(() async {
        if (await temp.exists()) await temp.delete(recursive: true);
      });
      final store = MaidAgentConversationStore(directory: temp);
      final session = MaidAgentSession(
        id: 'local:structured:claude:abc',
        remoteId: 'structured:claude:abc',
        kind: MaidAgentKind.claude,
        title: 'Fix login bug',
        source: MaidAgentSource.local,
        hostKey: 'local',
        hostName: 'This device',
        cwd: '/srv/app',
        status: MaidAgentStatus.running,
        managed: true,
        updatedAt: DateTime.utc(2026, 12, 18, 10),
        backend: MaidAgentBackend.structured,
        providerSessionId: 'sess-42',
        model: 'claude-sonnet-4-6',
        reasoningEffort: 'high',
        permissionMode: MaidAgentPermissionMode.acceptEdits,
      );
      const events = [
        MaidAgentEvent(
          id: 'user-1',
          kind: MaidAgentEventKind.message,
          role: 'user',
          text: 'fix login',
        ),
        MaidAgentEvent(
          id: 'tool:call_1',
          kind: MaidAgentEventKind.tool,
          role: 'assistant',
          title: 'Read · lib/login.dart',
          toolCallId: 'call_1',
          toolName: 'read',
          toolInput: '{"path":"lib/login.dart"}',
          toolOutput: 'class Login {}',
          toolStatus: MaidAgentToolStatus.completed,
        ),
        MaidAgentEvent(
          id: 'msg-2',
          kind: MaidAgentEventKind.message,
          role: 'assistant',
          text: 'Fixed.',
        ),
      ];
      await store.save(
        MaidAgentStoredConversation(session: session, events: events),
      );

      final loaded = await store.load();
      expect(loaded, hasLength(1));
      expect(loaded.single.session.title, 'Fix login bug');
      expect(loaded.single.session.providerSessionId, 'sess-42');
      expect(loaded.single.session.reasoningEffort, 'high');
      expect(
        loaded.single.session.permissionMode,
        MaidAgentPermissionMode.acceptEdits,
      );
      expect(loaded.single.events, hasLength(3));
      expect(loaded.single.events[1].toolOutput, 'class Login {}');
      expect(loaded.single.events[1].toolStatus, MaidAgentToolStatus.completed);

      // A fresh runtime restores the conversation and normalizes stale status.
      final runtime = MaidAgentStructuredRuntime(store: store);
      addTearDown(runtime.dispose);
      await runtime.ensureLoaded();
      final restored = runtime.sessions().single;
      expect(restored.id, session.id);
      expect(restored.status, MaidAgentStatus.idle);
      expect(runtime.timelineFor(session.id), hasLength(3));

      await runtime.removeSession(session.id);
      expect(await store.load(), isEmpty);
    },
  );

  test(
    'runtime saves a newly created structured session for the next app run',
    () async {
      final temp = await Directory.systemTemp.createTemp(
        'maidagent_runtime_store_test',
      );
      addTearDown(() async {
        if (await temp.exists()) await temp.delete(recursive: true);
      });
      final store = MaidAgentConversationStore(directory: temp);
      final runtime = MaidAgentStructuredRuntime(store: store);
      final created = runtime.createSession(
        kind: MaidAgentKind.codex,
        cwd: '/srv/app',
        source: MaidAgentSource.local,
        hostKey: 'local',
        hostName: 'This device',
        title: 'Ship the fix',
        model: 'gpt-5.3-codex',
      );
      runtime.updateSessionConfig(created.id, reasoningEffort: 'high');
      await runtime.flush();
      runtime.dispose();

      final reloaded = MaidAgentStructuredRuntime(store: store);
      addTearDown(reloaded.dispose);
      await reloaded.ensureLoaded();
      final restored = reloaded.sessions().single;
      expect(restored.id, created.id);
      expect(restored.title, 'Ship the fix');
      expect(restored.model, 'gpt-5.3-codex');
      expect(restored.reasoningEffort, 'high');
      expect(restored.isStructured, isTrue);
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
      conversationId: 'local:structured:claude:abc',
      title: 'Fix login',
      isDraft: false,
      working: true,
    );
    final updated = container
        .read(terminalTabsProvider)
        .allTabs
        .whereType<MaidAgentConversationTab>()
        .single;
    expect(updated.conversationId, 'local:structured:claude:abc');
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
    expect(restoredConversation.conversationId, 'local:structured:claude:abc');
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
      expect(loaded['local'], isNull);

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

  test(
    'RPC slash-command catalog parses custom commands with hints and source',
    () {
      final command = MaidAgentSlashCommand.fromRpcJson({
        'name': 'handoff',
        'aliases': ['hand'],
        'description': 'Export a handoff brief',
        'input': {'hint': '[--local]'},
        'source': 'custom',
      });
      expect(command.name, '/handoff');
      expect(command.aliases, ['/hand']);
      expect(command.description, contains('Export a handoff brief'));
      expect(command.description, contains('[--local]'));
      expect(command.source, 'custom');
    },
  );

  test(
    'stored RPC conversation commands roundtrip and load with runtime',
    () async {
      final temp = await Directory.systemTemp.createTemp(
        'maidagent_commands_store_test',
      );
      addTearDown(() async {
        if (await temp.exists()) await temp.delete(recursive: true);
      });
      final store = MaidAgentConversationStore(directory: temp);
      final session = MaidAgentSession(
        id: 'local:structured:omp:abc',
        remoteId: 'structured:omp:abc',
        kind: MaidAgentKind.omp,
        title: 'omp chat',
        source: MaidAgentSource.local,
        hostKey: 'local',
        hostName: 'This device',
        cwd: '/tmp',
        backend: MaidAgentBackend.structured,
        managed: true,
      );
      await store.save(
        MaidAgentStoredConversation(
          session: session,
          events: const [],
          commands: const [
            MaidAgentSlashCommand(
              '/handoff',
              'Export a handoff brief',
              aliases: ['/hand'],
              source: 'custom',
            ),
          ],
        ),
      );
      final runtime = MaidAgentStructuredRuntime(store: store);
      addTearDown(runtime.dispose);
      await runtime.ensureLoaded();
      final commands = runtime.commandsFor(session.id);
      expect(commands, hasLength(1));
      expect(commands.single.name, '/handoff');
      expect(commands.single.source, 'custom');
    },
  );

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

  test('protocol decodes Claude stream-json thinking, tool_use/tool_result correlation, and metrics', () {
    final decoder = MaidAgentProtocolDecoder(MaidAgentKind.claude);
    final timeline = <MaidAgentEvent>[];

    const lines = [
      '{"type":"system","subtype":"init","session_id":"sess-42","model":"claude-sonnet-4-5","cwd":"/srv/app"}',
      '{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Inspecting pubspec"},{"type":"tool_use","id":"call_1","name":"Read","input":{"file_path":"/srv/app/pubspec.yaml"}}]}}',
      '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"call_1","content":"name: app"}]}}',
      '{"type":"assistant","message":{"content":[{"type":"text","text":"All set!"}]}}',
      '{"type":"result","session_id":"sess-42","duration_ms":2400,"total_cost_usd":0.012,"usage":{"input_tokens":1200,"output_tokens":340,"cache_read_input_tokens":600}}',
    ];

    for (final line in lines) {
      final delta = decoder.decodeLine(line);
      MaidAgentProtocolDecoder.applyDelta(timeline, delta);
    }

    expect(decoder.providerSessionId, 'sess-42');
    expect(decoder.model, 'claude-sonnet-4-5');
    expect(timeline, hasLength(4));
    expect(timeline[0].kind, MaidAgentEventKind.thinking);
    expect(timeline[0].text, 'Inspecting pubspec');
    expect(timeline[1].kind, MaidAgentEventKind.tool);
    expect(timeline[1].title, 'Read · app/pubspec.yaml');
    expect(timeline[1].toolStatus, MaidAgentToolStatus.completed);
    expect(timeline[1].toolOutput, 'name: app');
    expect(timeline[2].kind, MaidAgentEventKind.message);
    expect(timeline[2].text, 'All set!');
    expect(timeline[3].kind, MaidAgentEventKind.metrics);
    expect(timeline[3].inputTokens, 1200);
    expect(timeline[3].outputTokens, 340);
    expect(timeline[3].cachedTokens, 600);
    expect(timeline[3].costUsd, 0.012);
  });

  test('protocol decodes Codex exec --json events and updates command_execution in place', () {
    final decoder = MaidAgentProtocolDecoder(MaidAgentKind.codex);
    final timeline = <MaidAgentEvent>[];

    const lines = [
      '{"type":"thread.started","thread_id":"thr-99"}',
      '{"type":"item.started","item":{"id":"cmd1","type":"command_execution","command":"flutter test"}}',
      '{"type":"item.completed","item":{"id":"cmd1","type":"command_execution","command":"flutter test","aggregated_output":"All tests passed","exit_code":0}}',
      '{"type":"item.completed","item":{"id":"msg1","type":"agent_message","text":"Tests are green."}}',
      '{"type":"turn.completed","usage":{"input_tokens":500,"cached_input_tokens":100,"output_tokens":80}}',
    ];

    for (final line in lines) {
      final delta = decoder.decodeLine(line);
      MaidAgentProtocolDecoder.applyDelta(timeline, delta);
    }

    expect(decoder.providerSessionId, 'thr-99');
    expect(timeline, hasLength(3));
    expect(timeline[0].kind, MaidAgentEventKind.tool);
    expect(timeline[0].toolStatus, MaidAgentToolStatus.completed);
    expect(timeline[0].toolOutput, 'All tests passed');
    expect(timeline[1].kind, MaidAgentEventKind.message);
    expect(timeline[1].text, 'Tests are green.');
    expect(timeline[2].kind, MaidAgentEventKind.metrics);
    expect(timeline[2].inputTokens, 500);
  });

  test('buildStructuredTurnCommand builds resume & permission flags for Claude and Codex', () {
    final claude = buildStructuredTurnCommand(
      kind: MaidAgentKind.claude,
      binary: '/usr/local/bin/claude',
      prompt: 'fix tests',
      cwd: '/srv/app',
      providerSessionId: 'sess-1',
      model: 'claude-sonnet-4-5',
      permissionMode: MaidAgentPermissionMode.acceptEdits,
    );
    expect(
      claude.args,
      containsAll([
        '-p',
        'fix tests',
        '--output-format',
        'stream-json',
        '--resume',
        'sess-1',
        '--model',
        'claude-sonnet-4-5',
        '--permission-mode',
        'acceptEdits',
      ]),
    );

    final codexResume = buildStructuredTurnCommand(
      kind: MaidAgentKind.codex,
      binary: 'codex',
      prompt: 'continue',
      cwd: '/srv/app',
      providerSessionId: 'thr-1',
    );
    expect(codexResume.args, ['exec', 'resume', '--json', 'thr-1', 'continue']);

    expect(claudeProjectDirEncode('/Users/alice/app'), '-Users-alice-app');
  });

  test('draft conversation starts with agent and model unselected and uses /tmp scratchpad', () {
    final scratch = generateScratchpadPath();
    expect(scratch, startsWith('/tmp/maidagent-'));
    expect(scratch.length, greaterThan('/tmp/maidagent-'.length));

    final draft = MaidAgentDraft(
      id: 'draft-1',
      hostKey: 'local',
      hostName: 'This device',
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

  test('parses live capabilities for omp/pi, opencode, codex, and claude', () {
    final ompCaps = parsePiRpcCapabilities(
      kind: MaidAgentKind.omp,
      hostKey: 'local',
      binaryPath: '/opt/homebrew/bin/omp',
      stdout: [
        jsonEncode({
          'type': 'response',
          'command': 'get_available_models',
          'data': {
            'models': [
              {
                'id': 'group/primary-models',
                'name': 'Primary Models',
                'provider': 'vibesheep',
                'reasoning': true,
                'thinking': {
                  'mode': 'effort',
                  'efforts': ['minimal', 'low', 'medium', 'high', 'xhigh'],
                },
                'contextWindow': 1000000,
              },
            ],
          },
        }),
        jsonEncode({
          'type': 'response',
          'command': 'get_state',
          'data': {
            'model': {'id': 'group/primary-models', 'provider': 'vibesheep'},
            'thinkingLevel': 'high',
          },
        }),
      ].join('\n'),
    );
    expect(ompCaps.available, isTrue);
    expect(ompCaps.models, hasLength(1));
    expect(ompCaps.models.first.id, 'vibesheep/group/primary-models');
    expect(ompCaps.defaultModel, 'vibesheep/group/primary-models');
    expect(ompCaps.defaultReasoningEffort, 'high');
    expect(ompCaps.effortsForModel('vibesheep/group/primary-models'), [
      'minimal',
      'low',
      'medium',
      'high',
      'xhigh',
    ]);

    final opencodeCaps = parseOpenCodeCapabilities(
      hostKey: 'local',
      binaryPath: '/opt/homebrew/bin/opencode',
      modelsOutput: 'opencode/big-pickle\nvibesheep/group/primary-models\n',
      configJson: jsonEncode({
        'model': 'vibesheep/group/primary-models',
        'provider': {
          'vibesheep': {
            'models': {
              'group/primary-models': {
                'variants': {'low': {}, 'high': {}},
              },
            },
          },
        },
      }),
    );
    expect(opencodeCaps.models.map((m) => m.id), [
      'opencode/big-pickle',
      'vibesheep/group/primary-models',
    ]);
    expect(opencodeCaps.defaultModel, 'vibesheep/group/primary-models');
    expect(opencodeCaps.effortsForModel('vibesheep/group/primary-models'), [
      'low',
      'high',
    ]);

    final codexCaps = parseCodexCapabilities(
      hostKey: 'local',
      binaryPath: '/usr/local/bin/codex',
      configToml: 'model = "gpt-5.3-codex"\nmodel_reasoning_effort = "high"\n',
      modelsCacheJson: jsonEncode({
        'models': [
          {
            'slug': 'gpt-5.3-codex',
            'display_name': 'GPT-5.3 Codex',
            'default_reasoning_level': 'medium',
            'supported_reasoning_levels': [
              {'effort': 'low'},
              {'effort': 'medium'},
              {'effort': 'high'},
              {'effort': 'xhigh'},
            ],
          },
        ],
      }),
    );
    expect(codexCaps.defaultModel, 'gpt-5.3-codex');
    expect(codexCaps.defaultReasoningEffort, 'high');
    expect(codexCaps.effortsForModel('gpt-5.3-codex'), [
      'low',
      'medium',
      'high',
      'xhigh',
    ]);

    final claudeCaps = parseClaudeCapabilities(
      hostKey: 'local',
      binaryPath: '/usr/local/bin/claude',
      settingsJson: jsonEncode({
        'model': 'claude-opus-4-6',
        'effortLevel': 'max',
      }),
      helpOutput: '  --effort <level>  Effort level (low, medium, high, max)\n',
    );
    expect(claudeCaps.defaultModel, 'claude-opus-4-6');
    expect(claudeCaps.defaultReasoningEffort, 'max');
    expect(claudeCaps.reasoningEfforts, ['low', 'medium', 'high', 'max']);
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
    });
    expect(hud.contextUsed, 2500);
    expect(hud.contextWindow, 100000);
    expect(hud.share, closeTo(0.025, 0.0001));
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
      'cost_usd': 0.001,
      'timestamp': '2026-12-18T16:00:00Z',
    });
    expect(event.toolCallId, 'call-1');
    expect(event.toolName, 'Bash');
    expect(event.toolStatus, MaidAgentToolStatus.completed);
    expect(event.toolOutput, 'file.txt');
    expect(event.inputTokens, 10);
    expect(event.costUsd, closeTo(0.001, 0.00001));

    final page = MaidAgentEventPage(events: const [], cursor: 3, hud: hud);
    expect(page.hud?.todos, hasLength(2));
  });

  test('decodes codex todo/context HUD deltas', () {
    final decoder = MaidAgentProtocolDecoder(MaidAgentKind.codex);
    final delta = decoder.decodeLine(
      '{"type":"item.completed","item":{"id":"t1","type":"todo_list","items":[{"text":"Read","completed":true},{"text":"Edit","completed":false}]}}',
    );
    expect(delta.todos, hasLength(2));
    expect(delta.todos!.first.status, 'completed');
    expect(delta.todos!.last.status, 'pending');
    final turn = decoder.decodeLine(
      '{"type":"turn.completed","usage":{"input_tokens":1200,"output_tokens":40}}',
    );
    expect(turn.contextUsed, 1200);
    expect(turn.append.single.kind, MaidAgentEventKind.metrics);
  });

  test('passes reasoning effort flags to structured CLI invocations', () {
    final claudeCmd = buildStructuredTurnCommand(
      kind: MaidAgentKind.claude,
      binary: 'claude',
      prompt: 'hi',
      cwd: '/tmp',
      model: 'claude-opus-4-6',
      reasoningEffort: 'high',
    );
    expect(claudeCmd.args, containsAllInOrder(['--effort', 'high']));

    final codexCmd = buildStructuredTurnCommand(
      kind: MaidAgentKind.codex,
      binary: 'codex',
      prompt: 'hi',
      cwd: '/tmp',
      model: 'gpt-5.3-codex',
      reasoningEffort: 'xhigh',
    );
    expect(
      codexCmd.args,
      containsAllInOrder(['-c', 'model_reasoning_effort=xhigh']),
    );

    final opencodeCmd = buildStructuredTurnCommand(
      kind: MaidAgentKind.opencode,
      binary: 'opencode',
      prompt: 'hi',
      cwd: '/tmp',
      model: 'vibesheep/group/primary-models',
      reasoningEffort: 'high',
    );
    expect(
      opencodeCmd.args,
      containsAllInOrder(['--model', 'vibesheep/group/primary-models#high']),
    );

    final ompCmd = buildStructuredTurnCommand(
      kind: MaidAgentKind.omp,
      binary: 'omp',
      prompt: 'hi',
      cwd: '/tmp',
      model: 'vibesheep/group/primary-models',
      reasoningEffort: 'medium',
    );
    expect(ompCmd.args, containsAllInOrder(['--thinking', 'medium']));
  });

  test('parses host login shell environment between markers', () {
    const raw =
        'Welcome to SweetCompute!\n'
        '__MAIDAGENT_ENV_START__\n'
        'PATH=/home/user/.opencode/bin:/usr/local/bin:/usr/bin\n'
        'OPENAI_API_KEY=sk-test=123\n'
        '__MAIDAGENT_ENV_END__\n'
        'logout\n';
    final env = parseHostEnvOutput(raw);
    expect(env['PATH'], '/home/user/.opencode/bin:/usr/local/bin:/usr/bin');
    expect(env['OPENAI_API_KEY'], 'sk-test=123');
    expect(env.length, 2);
  });
}
