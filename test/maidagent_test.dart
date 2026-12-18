import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/agent/maidagent/maidagent_agents.dart';
import 'package:maid_kit/agent/maidagent/maidagent_composer.dart';
import 'package:maid_kit/agent/maidagent/maidagent_models.dart';
import 'package:maid_kit/agent/maidagent/maidagent_protocol.dart';
import 'package:maid_kit/agent/maidagent/maidagent_status_notifier.dart';
import 'package:maid_kit/agent/maidagent/maidagent_terminal.dart';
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

    test('builds sessions from tmux panes and a process tree', () {
      const paneRow =
          'work\t0\t1\t%3\tbash\t/srv/app\t1234\t1\t2\tclaude — session';
      const procRows =
          ' 1234 1 bash /bin/bash\n'
          ' 1250 1234 node /opt/omp/dist/cli.js\n'
          ' 2000 1 codex /usr/bin/codex --model x\n';
      final sessions = buildMaidAgentSessionsFromHost(
        tmuxOutput: paneRow,
        psOutput: procRows,
        source: MaidAgentSource.ssh,
        hostKey: 'server-7',
        hostName: 'build host',
        serverId: 7,
      );
      expect(sessions, hasLength(2));
      final tmux = sessions.firstWhere((s) => s.tmuxSession != null);
      expect(tmux.kind, MaidAgentKind.omp);
      expect(tmux.cwd, '/srv/app');
      expect(tmux.tmuxPane, '%3');
      expect(tmux.serverId, 7);
      expect(tmux.isInteractive, isTrue);
      final proc = sessions.firstWhere((s) => s.tmuxSession == null);
      expect(proc.kind, MaidAgentKind.codex);
      expect(proc.remoteId, 'proc:2000');
      expect(proc.isReadOnly, isTrue);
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

  test('builds sessions with inferred status and keeps dead managed panes', () {
    final now = DateTime.now();
    final stale =
        now.subtract(const Duration(minutes: 1)).millisecondsSinceEpoch ~/ 1000;
    final sessions = buildMaidAgentSessionsFromHost(
      tmuxOutput: [
        // A live omp pane, silent for a minute: idle.
        'work\t0\t1\t%1\tomp\t/srv/app\t101\t1\t2\t0\t$stale\tOh My Pi',
        // A dead managed pane whose title detection lost the agent.
        'maidagent-a1b2\t0\t2\t%2\tbash\t/srv/app\t102\t1\t0\t1\t$stale\t',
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
    // A dead unmanaged pane is not an agent and stays invisible.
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

  test('CodingAgentsSessionTab opens as its own workspace tab and roundtrips in snapshot', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(terminalTabsProvider.notifier);

    notifier.openCodingAgents();
    final state = container.read(terminalTabsProvider);
    expect(state.allTabs.whereType<CodingAgentsSessionTab>(), hasLength(1));
    expect(
      state.selectedTab?.panes.values.first.tab,
      isA<CodingAgentsSessionTab>(),
    );

    // Opening again without paneId focuses the existing tab instead of duplicating.
    notifier.openCodingAgents();
    expect(
      container
          .read(terminalTabsProvider)
          .allTabs
          .whereType<CodingAgentsSessionTab>(),
      hasLength(1),
    );

    // Snapshot capture and restore preserve the CodingAgentsSessionTab.
    final snapshot = WorkspaceSnapshot.capture(
      container.read(terminalTabsProvider),
      historyFor: (_) => '',
    );
    final json = snapshot.toJson();
    final decoded = WorkspaceSnapshot.fromJson(json);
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
}
