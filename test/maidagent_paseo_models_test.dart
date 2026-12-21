import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/agent/maidagent/maidagent_models.dart';

void main() {
  test('parses Paseo-aligned session fields and pending permissions', () {
    final session = MaidAgentSession.fromDaemonJson(
      {
        'id': 'sess-1',
        'agent': 'claude',
        'title': 'Refactor daemon',
        'cwd': '/repo/.maidagent-worktrees/feat-x',
        'status': 'waiting',
        'backend': 'acp',
        'managed': true,
        'archived': false,
        'attention_reason': 'permission',
        'worktree_branch': 'feat/x',
        'main_repo_root': '/repo',
        'owned_worktree': true,
        'queued_prompts': ['follow up 1'],
        'pending_permissions': [
          {
            'id': 'perm-1',
            'session_id': 'sess-1',
            'kind': 'tool',
            'name': 'bash',
            'title': 'Run tests',
            'detail': {'type': 'shell', 'command': 'go test ./...'},
            'options': [
              {'id': 'allow_once', 'label': 'Allow once', 'behavior': 'allow'},
              {'id': 'deny', 'label': 'Deny', 'behavior': 'deny'},
            ],
          },
        ],
      },
      serverId: 7,
      hostName: 'devbox',
    );

    expect(session.status, MaidAgentStatus.waiting);
    expect(session.attentionReason, 'permission');
    expect(session.worktreeBranch, 'feat/x');
    expect(session.mainRepoRoot, '/repo');
    expect(session.ownedWorktree, isTrue);
    expect(session.queuedPrompts, ['follow up 1']);
    expect(session.pendingPermissions, hasLength(1));
    final perm = session.pendingPermissions.first;
    expect(perm.id, 'perm-1');
    expect(perm.detail?.type, 'shell');
    expect(perm.detail?.summary, 'go test ./...');
    expect(perm.options.map((o) => o.id), ['allow_once', 'deny']);
  });

  test('parses structured ToolCallDetail and permission events', () {
    final toolEvent = MaidAgentEvent.fromDaemonJson({
      'id': 'tool:1',
      'kind': 'tool',
      'tool_name': 'Edit',
      'tool_status': 'completed',
      'tool_detail': {
        'type': 'edit',
        'file_path': 'internal/agent/session.go',
        'old_string': 'foo',
        'new_string': 'bar',
      },
    });
    expect(toolEvent.kind, MaidAgentEventKind.tool);
    expect(toolEvent.toolDetail?.type, 'edit');
    expect(toolEvent.toolDetail?.summary, 'internal/agent/session.go');

    final permEvent = MaidAgentEvent.fromDaemonJson({
      'id': 'perm:1',
      'kind': 'permission',
      'title': 'Approve shell command',
      'permission': {
        'id': 'perm-1',
        'kind': 'tool',
        'name': 'bash',
        'title': 'Approve shell command',
      },
    });
    expect(permEvent.kind, MaidAgentEventKind.permission);
    expect(permEvent.permission?.name, 'bash');
  });
}
