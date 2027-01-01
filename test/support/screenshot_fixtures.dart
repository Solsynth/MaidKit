import 'package:dartssh2/dartssh2.dart';

import 'package:maid_kit/agent/conversation_store.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/crontab_models.dart';
import 'package:maid_kit/servers/firewall_models.dart';
import 'package:maid_kit/servers/maidcafe_session_registry.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';
import 'package:maid_kit/servers/remote_file_system.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';
import 'package:maid_kit/servers/systemd_models.dart';

final sampleServer = Server(
  id: 1,
  name: 'prod-01',
  host: 'prod-01.example.com',
  port: 22,
  username: 'deploy',
  collectStats: true,
  collectSystemInfo: true,
  connectionType: 'ssh',
  maidCafeTerminalViaCloud: false,
);

final sampleServers = <Server>[
  sampleServer,
  Server(
    id: 2,
    name: 'staging-01',
    host: 'staging.example.com',
    port: 22,
    username: 'deploy',
    collectStats: true,
    collectSystemInfo: true,
    connectionType: 'ssh',
    maidCafeTerminalViaCloud: false,
  ),
];

final sampleAgentProvider = AgentProvider(
  id: 1,
  name: 'Anthropic',
  encryptedApiKey: '',
  apiKeyNonce: '',
  baseUrl: 'https://api.anthropic.com',
  model: 'claude-sonnet-4.5',
  updatedAt: DateTime.utc(2026, 1, 1),
);

final sampleAgentModels = <AgentProviderModel>[
  AgentProviderModel(
    id: 1,
    providerId: 1,
    model: 'claude-sonnet-4.5',
    createdAt: DateTime.utc(2026, 1, 1),
  ),
  AgentProviderModel(
    id: 2,
    providerId: 1,
    model: 'claude-opus-4.1',
    createdAt: DateTime.utc(2026, 1, 1),
  ),
];

final sampleConversation = AgentConversation(
  id: 7,
  title: 'Investigate nginx 502 errors',
  providerId: 1,
  modelId: 1,
  createdAt: DateTime.utc(2026, 8, 12, 9, 30),
  updatedAt: DateTime.utc(2026, 8, 12, 9, 34),
  messages: const [
    AgentConversationMessage(
      role: 'user',
      text:
          'Nginx has been returning 502s on api.example.com since 09:10. '
          'Check prod-01 and tell me what is broken.',
    ),
    AgentConversationMessage(
      role: 'assistant',
      text:
          'I checked **prod-01**. `nginx.service` is running, but the upstream '
          '`api.service` is down.\n\n'
          '```\n'
          'Aug 12 09:28:14 prod-01 api[1843]: Error: listen EADDRINUSE: '
          'address already in use :::8080\n'
          "Aug 12 09:28:14 prod-01 systemd[1]: api.service: Failed with result "
          "'exit-code'.\n"
          '```\n\n'
          'A stray worker from the previous deploy still holds port **8080**.',
    ),
    AgentConversationMessage(
      role: 'user',
      text:
          'Stop the stray worker and restart api.service, then confirm the '
          'health endpoint.',
    ),
    AgentConversationMessage(
      role: 'assistant',
      text:
          'Stopping the stray worker (`kill 1721`) and restarting '
          '`api.service` succeeded.\n\n'
          '`GET https://api.example.com/health` now returns **200 OK** with '
          '`{"status":"ok"}`.',
    ),
  ],
);

/// In-memory conversation history for the agent workspace screenshot.
class ScreenshotConversationStore extends AgentConversationStore {
  ScreenshotConversationStore(this.conversations);

  final List<AgentConversation> conversations;

  @override
  Stream<List<AgentConversation>> watchConversations() =>
      Stream<List<AgentConversation>>.value(conversations);

  @override
  Future<AgentConversation?> conversation(int id) async {
    for (final conversation in conversations) {
      if (conversation.id == id) return conversation;
    }
    return null;
  }

  @override
  Future<int> saveConversation(
    AgentConversationDraft draft, {
    int? id,
  }) async => id ?? 1;

  @override
  Future<void> deleteConversation(int id) async {}
}

SftpName sftpDir(String name, {int modifyTime = 1764547200}) => SftpName(
  filename: name,
  longname: 'drwxr-xr-x 2 deploy deploy 4096 $name',
  attr: SftpFileAttrs(
    mode: SftpFileMode.value(0x41ED),
    size: 4096,
    modifyTime: modifyTime,
  ),
);

SftpName sftpFile(
  String name, {
  int size = 1024,
  int modifyTime = 1764547200,
  int mode = 0x81A4,
}) => SftpName(
  filename: name,
  longname: '-rw-r--r-- 1 deploy deploy $size $name',
  attr: SftpFileAttrs(
    mode: SftpFileMode.value(mode),
    size: size,
    modifyTime: modifyTime,
  ),
);

/// A realistic `/home/deploy` tree for [ScreenshotRemoteFileClient].
Map<String, List<SftpName>> sampleSftpTree() => {
  '/home/deploy': [
    sftpDir('projects', modifyTime: 1764547200),
    sftpDir('scripts', modifyTime: 1764540000),
    sftpDir('backups', modifyTime: 1764460800),
    sftpDir('.ssh', modifyTime: 1762000000),
    sftpFile('deploy.sh', size: 2470, modifyTime: 1764547200, mode: 0x81ED),
    sftpFile('nginx.conf', size: 1840, modifyTime: 1764543600),
    sftpFile('healthcheck.py', size: 4102, modifyTime: 1764532800),
    sftpFile('docker-compose.yml', size: 1219, modifyTime: 1764528000),
    sftpFile('README.md', size: 3276, modifyTime: 1764468000),
    sftpFile('.env', size: 164, modifyTime: 1764000000),
  ],
  '/home/deploy/projects': [
    sftpDir('api', modifyTime: 1764547200),
    sftpFile('notes.md', size: 824, modifyTime: 1764547200),
  ],
  '/home/deploy/projects/api': [
    sftpFile('main.go', size: 9640, modifyTime: 1764547200),
    sftpFile('go.mod', size: 512, modifyTime: 1764547200),
  ],
  '/home/deploy/scripts': [],
  '/home/deploy/backups': [],
  '/home/deploy/.ssh': [],
};

class ScreenshotRemoteFileClient implements RemoteFileClient {
  ScreenshotRemoteFileClient(this.tree);

  final Map<String, List<SftpName>> tree;

  @override
  Future<String> absolute(String path) async =>
      path == '.' ? '/home/deploy' : path;

  @override
  Future<List<SftpName>> listdir(String path) async =>
      List<SftpName>.of(tree[path] ?? const []);

  @override
  Future<SftpFileAttrs> stat(String path, {bool followLink = true}) async {
    if (tree.containsKey(path)) {
      return SftpFileAttrs(mode: SftpFileMode.value(0x41ED), size: 4096);
    }
    final idx = path.lastIndexOf('/');
    final parent = idx <= 0 ? '/' : path.substring(0, idx);
    final name = idx < 0 ? path : path.substring(idx + 1);
    for (final entry in tree[parent] ?? const <SftpName>[]) {
      if (entry.filename == name) return entry.attr;
    }
    throw Exception('No such file: $path');
  }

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
  }) async => throw UnimplementedError('screenshot client cannot open $path');

  @override
  Future<void> close() async {}

  @override
  Future<void> abort() async {}
}

final sampleSystemdUnits = <SystemdUnit>[
  const SystemdUnit(
    name: 'nginx.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'A high performance web server and a reverse proxy server',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'api.service',
    loadState: 'loaded',
    activeState: 'failed',
    subState: 'failed',
    description: 'Payments API (Go)',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'postgresql.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'PostgreSQL RDBMS',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'redis-server.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'Advanced key-value store',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'docker.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'Docker Application Container Engine',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'ssh.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'OpenBSD Secure Shell server',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'cron.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'Regular background program processing daemon',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'fail2ban.service',
    loadState: 'loaded',
    activeState: 'active',
    subState: 'running',
    description: 'Fail2Ban Service',
    unitFileState: 'enabled',
  ),
  const SystemdUnit(
    name: 'certbot.timer',
    loadState: 'loaded',
    activeState: 'inactive',
    subState: 'dead',
    description: 'Run certbot twice daily',
    unitFileState: 'disabled',
  ),
];

final sampleSystemdSnapshot = SystemdUnitsSnapshot(
  available: true,
  units: sampleSystemdUnits,
);

List<Map<String, Object?>> sampleSystemdUnitsJson() => [
  for (final unit in sampleSystemdUnits)
    {
      'name': unit.name,
      'load_state': unit.loadState,
      'active_state': unit.activeState,
      'sub_state': unit.subState,
      'description': unit.description,
      'unit_file_state': unit.unitFileState,
    },
];

class ScreenshotMaidCafeSession implements MaidCafeStreamSession {
  ScreenshotMaidCafeSession({List<Map<String, Object?>>? units})
    : units = units ?? sampleSystemdUnitsJson();

  final List<Map<String, Object?>> units;

  @override
  bool get isClosed => false;

  @override
  Future<Map<String, dynamic>> systemd() async => {
    'available': true,
    'units': units,
  };

  @override
  Stream<MaidCafeStreamEvent> openStream({
    Set<MaidCafeStreamEventType> events = maidCafeStreamAllEvents,
    int processesLimit = 0,
  }) => const Stream<MaidCafeStreamEvent>.empty();

  @override
  Future<void> close() async {}

  @override
  dynamic noSuchMethod(Invocation invocation) => throw UnimplementedError(
    'screenshot session reached for ${invocation.memberName}',
  );
}

class ScreenshotMaidCafeRegistry implements MaidCafeSessionRegistry {
  ScreenshotMaidCafeRegistry(this.session);

  final MaidCafeStreamSession? session;

  @override
  void retain(Server server) {}

  @override
  void release(Server server) {}

  @override
  void invalidate(Server server) {}

  @override
  void close() {}

  @override
  Future<MaidCafeStreamSession?> sessionFor(
    Server server, {
    int? port,
    bool force = false,
  }) async => session;
}

final sampleFirewallStatus = FirewallStatus(
  backend: FirewallBackend.ufw,
  active: true,
  defaultIncoming: 'deny (incoming)',
  defaultOutgoing: 'allow (outgoing)',
  rules: const [
    FirewallRule(
      id: '1',
      display: '22/tcp ALLOW IN Anywhere',
      action: FirewallAction.allow,
      port: '22',
      protocol: 'tcp',
    ),
    FirewallRule(
      id: '2',
      display: '80/tcp ALLOW IN Anywhere',
      action: FirewallAction.allow,
      port: '80',
      protocol: 'tcp',
    ),
    FirewallRule(
      id: '3',
      display: '443/tcp ALLOW IN Anywhere',
      action: FirewallAction.allow,
      port: '443',
      protocol: 'tcp',
    ),
    FirewallRule(
      id: '4',
      display: 'Nginx Full ALLOW IN Anywhere',
      action: FirewallAction.allow,
    ),
    FirewallRule(
      id: '5',
      display: '5432/tcp DENY IN 10.0.0.0/8',
      action: FirewallAction.deny,
      port: '5432',
      protocol: 'tcp',
      source: '10.0.0.0/8',
    ),
    FirewallRule(
      id: '6',
      display: 'Anywhere DENY IN 203.0.113.42',
      action: FirewallAction.deny,
      source: '203.0.113.42',
    ),
    FirewallRule(
      id: '7',
      display: '6379/tcp ALLOW IN 10.20.0.0/16',
      action: FirewallAction.allow,
      port: '6379',
      protocol: 'tcp',
      source: '10.20.0.0/16',
    ),
  ],
);

final sampleCrontab = parseCrontab('''
# Nightly database backup
0 2 * * * /usr/local/bin/backup-db.sh --env production --retain 14
# Health probe every five minutes
*/5 * * * * /usr/bin/curl -fsS https://api.example.com/health > /dev/null
# Rotate application logs on Sunday morning
30 4 * * 0 /home/deploy/scripts/rotate-logs.sh --keep 7
# Renew certificates at 03:15 on the first of each month
15 3 1 * * docker run --rm certbot/certbot renew --quiet
MAILTO=ops@example.com
''');

class ScreenshotConnectionManager extends SshConnectionManager {
  ScreenshotConnectionManager({
    this.firewallStatus,
    this.crontabDocument,
  }) : super(() => throw UnimplementedError());

  final FirewallStatus? firewallStatus;
  final CrontabDocument? crontabDocument;

  @override
  Future<FirewallStatus> getFirewallStatus(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async =>
      firewallStatus ??
      const FirewallStatus(backend: FirewallBackend.none, active: false);

  @override
  Future<CrontabDocument> listCrontab(int serverId) async =>
      crontabDocument ?? const CrontabDocument(entries: []);

  @override
  Future<SystemdUnitsSnapshot> listSystemdUnits(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async => sampleSystemdSnapshot;
}

final sampleCredentials = <SavedCredential>[
  SavedCredential(
    id: 1,
    name: 'prod-deploy key',
    credentialType: 'privateKey',
    encryptedCredential: '',
    credentialNonce: '',
    createdAt: DateTime.utc(2026, 1, 1),
    updatedAt: DateTime.utc(2026, 1, 1),
  ),
  SavedCredential(
    id: 2,
    name: 'staging password',
    credentialType: 'password',
    encryptedCredential: '',
    credentialNonce: '',
    createdAt: DateTime.utc(2026, 1, 2),
    updatedAt: DateTime.utc(2026, 1, 2),
  ),
  SavedCredential(
    id: 3,
    name: 'laptop ssh-agent',
    credentialType: 'sshAgent',
    encryptedCredential: '',
    credentialNonce: '',
    createdAt: DateTime.utc(2026, 1, 3),
    updatedAt: DateTime.utc(2026, 1, 3),
  ),
];

final sampleSnippets = <ScriptSnippet>[
  ScriptSnippet(
    id: 1,
    name: 'Restart nginx safely',
    script: 'sudo nginx -t && sudo systemctl reload nginx',
    tags: encodeStringList(['nginx', 'web']),
    excludedFromAutocomplete: false,
    dangerous: false,
    createdAt: DateTime.utc(2026, 1, 1),
    updatedAt: DateTime.utc(2026, 1, 1),
  ),
  ScriptSnippet(
    id: 2,
    name: 'Disk usage overview',
    script: 'df -h && sudo du -xh --max-depth=1 / 2>/dev/null | sort -h',
    tags: encodeStringList(['diagnostics']),
    excludedFromAutocomplete: false,
    dangerous: false,
    createdAt: DateTime.utc(2026, 1, 2),
    updatedAt: DateTime.utc(2026, 1, 2),
  ),
  ScriptSnippet(
    id: 3,
    name: 'Restart api service',
    script: 'sudo systemctl restart api.service && systemctl status api.service',
    tags: encodeStringList(['api', 'deploy']),
    excludedFromAutocomplete: true,
    dangerous: true,
    createdAt: DateTime.utc(2026, 1, 3),
    updatedAt: DateTime.utc(2026, 1, 3),
  ),
  ScriptSnippet(
    id: 4,
    name: 'Tail nginx errors',
    script: 'sudo journalctl -u nginx -n 80 --no-pager -o short-iso',
    tags: encodeStringList(['logs']),
    excludedFromAutocomplete: false,
    dangerous: false,
    createdAt: DateTime.utc(2026, 1, 4),
    updatedAt: DateTime.utc(2026, 1, 4),
  ),
];
