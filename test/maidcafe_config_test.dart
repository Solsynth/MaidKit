import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/servers/maidcafe_config.dart';
import 'package:maid_kit/servers/maidcafe_install.dart';
import 'package:maid_kit/servers/maidcafe_priv.dart';

void main() {
  group('MaidCafeDaemonConfig.parse', () {
    test('reads modules and all nested daemon settings', () {
      final config = MaidCafeDaemonConfig.parse('''
[daemon]
id = "host-1"
transport = "http"
listen = "0.0.0.0:9000"
metricsSecret = "metrics"
cloudUrl = "https://cloud.example"
cloudSecret = "cloud"
cloudTransport = "grpc"
cloudGrpcUrl = "grpc.example:443"
cloudGrpcTls = false
metricsInterval = "2m"
logsInterval = "45s"
logsUploadEnabled = true
logsUploadInterval = "1m"
logsUploadBatchLines = 250
logsUploadMinLevel = "warn"
statusUploadEnabled = true
managedContainers = ["web"]
managedComposes = ["app"]
runtimes = ["go", "node"]
watchedProcesses = ["nginx"]
processesLimit = 80
slowOpTimeout = "45m"
maxBodyBytes = 131072
maxConcurrentRuns = 8

[daemon.modules]
enabled = ["metrics", "agent"]
disabled = ["stream"]

[daemon.terminal]
enabled = true
secret = "term"
shells = ["/bin/zsh"]
users = ["deploy"]
cwd = "/srv/app"
env = ["LANG=C.UTF-8"]
allowedOrigins = ["https://app.example"]
allowRemote = true
maxSessions = 4
idleTimeout = "20m"
maxLifetime = "10h"

[daemon.terminal.relay]
enabled = true
users = ["you@solsynth.dev"]
pollWait = "10s"

[daemon.files]
enabled = true
secret = "files"
allowWrite = true
maxReadBytes = 4096
maxWriteBytes = 8192
maxListEntries = 100

[[daemon.files.roots]]
path = "/srv/app"

[daemon.agent]
enabled = true
secret = "agent"
user = "deploy"
cwd = "/srv/agents"
allowedAgents = ["codex", "omp"]
maxSessions = 3
captureInterval = "500ms"
historyDir = "/var/lib/agents"

[daemon.compose]
stacksPath = "/var/lib/stacks.json"
scanRoots = ["/srv"]
scanDepth = 2

[daemon.autoUpdate]
enabled = true
channel = "rolling"
interval = "3h"
distributionApi = "https://dx.example/api"
productId = "product-1"
profile = "self-update"
binaryPath = "/var/lib/maidcafe/bin/maidcafe-daemon"
stateFile = "/var/lib/maidcafe/self-update.json"

[daemon.priv]
helper = "/usr/local/libexec/maidkit-priv"
systemd = true
packages = false
firewall = true
''');
      expect(config.id, 'host-1');
      expect(config.listenHost, '0.0.0.0');
      expect(config.port, 9000);
      expect(config.cloudTransport, 'grpc');
      expect(config.cloudGrpcTls, isFalse);
      expect(config.logsUploadBatchLines, 250);
      expect(config.logsUploadMinLevel, 'warn');
      expect(config.managedContainers, ['web']);
      expect(config.runtimes, ['go', 'node']);
      expect(config.processesLimit, 80);
      expect(config.slowOpTimeout, '45m');
      expect(config.maxConcurrentRuns, 8);
      expect(config.modules.enabled, ['metrics', 'agent']);
      expect(config.modules.disabled, ['stream']);
      expect(config.modules.allows('metrics'), isTrue);
      expect(config.modules.allows('agent'), isTrue);
      expect(config.modules.allows('terminal'), isFalse);
      expect(config.terminal.enabled, isTrue);
      expect(config.terminal.secret, 'term');
      expect(config.terminal.shells, ['/bin/zsh']);
      expect(config.terminal.users, ['deploy']);
      expect(config.terminal.cwd, '/srv/app');
      expect(config.terminal.env, ['LANG=C.UTF-8']);
      expect(config.terminal.allowedOrigins, ['https://app.example']);
      expect(config.terminal.allowRemote, isTrue);
      expect(config.terminal.maxSessions, 4);
      expect(config.terminal.idleTimeout, '20m');
      expect(config.terminal.maxLifetime, '10h');
      expect(config.terminal.relayEnabled, isTrue);
      expect(config.terminal.relayUsers, ['you@solsynth.dev']);
      expect(config.terminal.relayPollWait, '10s');
      expect(config.files.enabled, isTrue);
      expect(config.files.secret, 'files');
      expect(config.files.maxReadBytes, 4096);
      expect(config.files.roots.single.path, '/srv/app');
      expect(config.agent.enabled, isTrue);
      expect(config.agent.secret, 'agent');
      expect(config.compose.scanRoots, ['/srv']);
      expect(config.compose.scanDepth, 2);
      expect(config.autoUpdate.enabled, isTrue);
      expect(config.autoUpdate.channel, 'rolling');
      expect(config.autoUpdate.productId, 'product-1');
      expect(config.priv.helper, '/usr/local/libexec/maidkit-priv');
      expect(config.priv.systemd, isTrue);
      expect(config.priv.firewall, isTrue);
    });

    test('missing values use daemon defaults', () {
      final config = MaidCafeDaemonConfig.parse('[daemon]\nid = "host-1"\n');
      expect(config.transport, 'http');
      expect(config.listenHost, '127.0.0.1');
      expect(config.port, 8747);
      expect(config.slowOpTimeout, '30m');
      expect(config.runtimes, contains('java'));
      expect(config.terminal.enabled, isFalse);
      expect(config.files.roots, isEmpty);
      expect(config.modules.active.length, maidCafeModuleNames.length);
    });
  });

  group('module gate editing', () {
    test('all-mode edits disabled and allowlist-mode edits enabled', () {
      final modules = MaidCafeModulesSettings();
      modules.toggle('terminal', false);
      expect(modules.enabled, isEmpty);
      expect(modules.disabled, ['terminal']);
      expect(modules.allows('terminal'), isFalse);
      expect(modules.allows('metrics'), isTrue);

      modules.toggle('terminal', true);
      expect(modules.disabled, isEmpty);

      modules.setAllowlistMode();
      expect(modules.enabled.length, maidCafeModuleNames.length);
      modules.toggle('metrics', false);
      expect(modules.enabled, isNot(contains('metrics')));
      modules.toggle('agent', false);
      expect(modules.allows('agent'), isFalse);
      // The allowlist never becomes empty, because an empty list means "all".
      modules.enabled = ['agent'];
      modules.toggle('agent', false);
      expect(modules.enabled, ['agent']);
    });
  });

  group('patchMaidCafeConfigFromModel', () {
    const current = '''
# operator comment
[daemon]
id = "host-1"
metricsSecret = "secret"
futureDaemonKey = "keep-me"

[daemon.modules]
enabled = []
disabled = []

[daemon.terminal]
enabled = false
futureTerminalKey = "keep-terminal"

[daemon.files]
enabled = true
secret = "file-secret"
maxReadBytes = 2048
futureFilesKey = 7

[[daemon.files.roots]]
path = "/srv/old"

[daemon.agent]
enabled = false
user = "deploy"
futureAgentKey = "keep-agent"

[daemon.futureSection]
value = "keep-section"
''';

    test('updates modeled fields and preserves every unknown key', () {
      final model = MaidCafeDaemonConfig.parse(current);
      model.id = 'host-updated';
      model.metricsInterval = '5m';
      model.modules
        ..enabled = ['metrics', 'agent']
        ..disabled = ['terminal'];
      model.terminal.enabled = true;
      model.terminal.allowedOrigins = ['https://app.example'];
      model.files.allowWrite = false;
      model.files.maxReadBytes = 4096;
      model.files.maxListEntries = 123;
      model.agent
        ..enabled = true
        ..secret = 'bridge-secret';
      model.autoUpdate.enabled = true;
      model.compose.scanRoots = ['/srv'];
      model.priv = const MaidCafePrivSection(systemd: true);
      model.files.roots = const [MaidCafeFileRoot(path: '/srv/app')];

      final patched = patchMaidCafeConfigFromModel(
        currentConfig: current,
        config: model,
      );
      expect(patched, contains('id = "host-updated"'));
      expect(patched, contains('metricsInterval = "5m"'));
      expect(patched, contains('futureDaemonKey = "keep-me"'));
      expect(patched, contains('futureTerminalKey = "keep-terminal"'));
      expect(patched, contains('futureFilesKey = 7'));
      expect(patched, contains('futureAgentKey = "keep-agent"'));
      expect(patched, contains('[daemon.futureSection]'));
      expect(patched, contains('value = "keep-section"'));
      expect(patched, contains('# operator comment'));
      // Modeled keys are updated without erasing operator-owned files keys.
      expect(patched, contains('maxReadBytes = 4096'));
      expect(patched, contains('maxListEntries = 123'));
      expect(patched, contains('secret = "file-secret"'));
      expect(patched, contains('allowWrite = false'));
      expect(patched, contains('path = "/srv/app"'));
      expect(patched, isNot(contains('/srv/old')));
      expect(patched, contains('enabled = true'));
      expect(patched, contains('secret = "bridge-secret"'));
      // Removed built-in harness keys survive untouched as unmodeled lines.
      expect(patched, contains('user = "deploy"'));
      expect(patched, isNot(contains('maxSessions = 4')));
      expect(patched, contains('[daemon.autoUpdate]'));
      expect(patched, contains('scanRoots = ["/srv"]'));
      expect(patched, contains('systemd = true'));
      // And the result parses back as a valid full config.
      final reparsed = MaidCafeDaemonConfig.parse(patched);
      expect(reparsed.id, 'host-updated');
      expect(reparsed.slowOpTimeout, '30m');
      expect(reparsed.modules.enabled, ['metrics', 'agent']);
      expect(reparsed.files.maxReadBytes, 4096);
      expect(reparsed.agent.enabled, isTrue);
      expect(reparsed.agent.secret, 'bridge-secret');
    });

    test('files section preserves unknown keys when roots are cleared', () {
      final patched = patchMaidCafeFilesConfigText(current, const []);
      expect(patched, isNot(contains('/srv/old')));
      expect(patched, contains('secret = "file-secret"'));
      expect(patched, contains('maxReadBytes = 2048'));
      expect(patched, contains('futureFilesKey = 7'));
      expect(patched, contains('futureAgentKey = "keep-agent"'));
    });
  });

  group('model config script', () {
    test('writes modeled config and preserves unknown daemon sections', () {
      const existing = '''
[daemon]
id = "host-1"
futureKey = "keep"

[daemon.future]
enabled = true
''';
      final model = MaidCafeDaemonConfig.parse(existing)
        ..id = 'host-2'
        ..modules.enabled = ['metrics']
        ..agent.enabled = true;
      final script = buildMaidCafeConfigFromModelScript(
        currentConfig: existing,
        config: model,
      );
      final match = RegExp(r"printf '%s' '([^']+)' \| base64 -d")
          .firstMatch(script);
      expect(match, isNotNull);
      final written = utf8.decode(base64Decode(match!.group(1)!));
      expect(written, contains('id = "host-2"'));
      expect(written, contains('futureKey = "keep"'));
      expect(written, contains('[daemon.future]'));
      expect(written, contains('[daemon.modules]'));
      expect(written, contains('enabled = ["metrics"]'));
      expect(written, contains('[daemon.agent]'));
      expect(script, contains('systemctl restart maidcafe-daemon'));
    });
  });

  group('raw config script', () {
    test('writes the exact edited TOML and can restart the service', () {
      const content = '[daemon]\nid = "host-1"\n# comment\n';
      final script = buildMaidCafeRawConfigScript(
        content: content,
        restart: true,
      );
      final match = RegExp(r"printf '%s' '([^']+)' \| base64 -d")
          .firstMatch(script);
      expect(match, isNotNull);
      expect(utf8.decode(base64Decode(match!.group(1)!)), content);
      expect(script, contains('systemctl reload maidcafe-daemon'));
      expect(script, contains('/etc/maidcafe/config.toml'));
    });
  });
}
