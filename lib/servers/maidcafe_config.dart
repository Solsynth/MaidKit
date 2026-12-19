import 'package:toml/toml.dart';

import 'maidcafe_priv.dart';

/// Canonical daemon feature modules, matching the Go daemon catalog.
const maidCafeModuleNames = <String>[
  'config',
  'metrics',
  'stream',
  'containers',
  'images',
  'processes',
  'systemd',
  'runtimes',
  'database',
  'logs',
  'updates',
  'webhooks',
  'audit',
  'jobs',
  'alarms',
  'operations',
  'compose',
  'notifications',
  'terminal',
  'files',
  'agent',
  'selfUpdate',
];

/// Module descriptors used by the config editor. Names are stable wire ids;
/// labels describe the user-visible feature.
class MaidCafeModuleInfo {
  const MaidCafeModuleInfo(this.id, this.label, this.description);
  final String id;
  final String label;
  final String description;
}

const maidCafeModuleCatalog = <MaidCafeModuleInfo>[
  MaidCafeModuleInfo(
    'config',
    'Config API & hot reload',
    'Edit and reload daemon configuration through its API.',
  ),
  MaidCafeModuleInfo(
    'metrics',
    'Host metrics',
    'CPU, memory, disk and network samples plus metrics history.',
  ),
  MaidCafeModuleInfo(
    'stream',
    'Event stream',
    'Server-sent events for metrics and host collectors.',
  ),
  MaidCafeModuleInfo(
    'containers',
    'Containers',
    'Container snapshots, inspect and stats.',
  ),
  MaidCafeModuleInfo('images', 'Images', 'Container image inventory.'),
  MaidCafeModuleInfo('processes', 'Processes', 'Host process snapshots.'),
  MaidCafeModuleInfo('systemd', 'systemd', 'systemd unit inventory.'),
  MaidCafeModuleInfo(
    'runtimes',
    'Runtimes & watched processes',
    'Runtime inventory and watched-process history.',
  ),
  MaidCafeModuleInfo(
    'database',
    'Database metrics',
    'Local database health snapshots.',
  ),
  MaidCafeModuleInfo(
    'logs',
    'Container logs',
    'Container log capture, alerts and upload.',
  ),
  MaidCafeModuleInfo(
    'updates',
    'Container update checks',
    'Registry image freshness checks.',
  ),
  MaidCafeModuleInfo(
    'webhooks',
    'Webhooks & actions',
    'Configured webhook and action execution.',
  ),
  MaidCafeModuleInfo('audit', 'Audit log', 'Durable run audit log and API.'),
  MaidCafeModuleInfo(
    'jobs',
    'Scheduled jobs',
    'Cron jobs targeting actions or native operations.',
  ),
  MaidCafeModuleInfo(
    'alarms',
    'Alarms',
    'Metric and container-down threshold alerts.',
  ),
  MaidCafeModuleInfo(
    'operations',
    'Native operations',
    'Container, systemd, package, firewall and compose mutations.',
  ),
  MaidCafeModuleInfo(
    'compose',
    'Managed compose stacks',
    'Compose project registry and scan API.',
  ),
  MaidCafeModuleInfo(
    'notifications',
    'Cloud notifications',
    'Push notifications to the cloud and notification API.',
  ),
  MaidCafeModuleInfo(
    'terminal',
    'Terminal',
    'Interactive WebSocket terminal and cloud relay.',
  ),
  MaidCafeModuleInfo(
    'files',
    'File API',
    'Managed file browser and editor API.',
  ),
  MaidCafeModuleInfo(
    'agent',
    'Coding agents',
    'Coding-agent sessions, tmux discovery and file helpers.',
  ),
  MaidCafeModuleInfo(
    'selfUpdate',
    'Automatic self-update',
    'Check, verify and install newer daemon builds.',
  ),
];

String maidCafeTomlString(String value) =>
    '"${value.replaceAll(r'\', r'\\').replaceAll('"', r'\"').replaceAll('\n', r'\n').replaceAll('\r', r'\r').replaceAll('\t', r'\t')}"';

String maidCafeTomlStringList(List<String> values) =>
    '[${values.map(maidCafeTomlString).join(', ')}]';

class MaidCafeModulesSettings {
  MaidCafeModulesSettings({List<String>? enabled, List<String>? disabled})
    : enabled = [...?enabled],
      disabled = [...?disabled];

  List<String> enabled;
  List<String> disabled;

  bool get allowlistMode => enabled.isNotEmpty;

  bool allows(String module) {
    final active = enabled.isEmpty || enabled.contains(module);
    return active && !disabled.contains(module);
  }

  Set<String> get active {
    return {
      for (final module in maidCafeModuleNames)
        if (allows(module)) module,
    };
  }

  void setAllMode() {
    enabled = [];
    final activeNow = active;
    disabled = [
      for (final module in maidCafeModuleNames)
        if (!activeNow.contains(module)) module,
    ];
  }

  void setAllowlistMode() {
    if (enabled.isNotEmpty) return;
    final activeNow = active;
    disabled = [];
    enabled = [
      for (final module in maidCafeModuleNames)
        if (activeNow.contains(module)) module,
    ];
  }

  void toggle(String module, bool on) {
    if (allowlistMode) {
      final next = [...enabled];
      if (on) {
        if (!next.contains(module)) next.add(module);
      } else {
        next.remove(module);
      }
      // An empty enable list means "all", so keep at least one selected.
      if (next.isNotEmpty) enabled = next;
      return;
    }
    final next = [...disabled];
    if (on) {
      next.remove(module);
    } else if (!next.contains(module)) {
      next.add(module);
    }
    disabled = next;
  }

  MaidCafeModulesSettings clone() =>
      MaidCafeModulesSettings(enabled: enabled, disabled: disabled);
}

class MaidCafeTerminalSettings {
  MaidCafeTerminalSettings({
    this.enabled = false,
    this.secret = '',
    List<String>? shells,
    List<String>? users,
    this.cwd = '',
    List<String>? env,
    List<String>? allowedOrigins,
    this.allowRemote = false,
    this.maxSessions = 2,
    this.idleTimeout = '15m',
    this.maxLifetime = '8h',
    this.relayEnabled = false,
    List<String>? relayUsers,
    this.relayPollWait = '20s',
  }) : shells = [...?shells],
       users = [...?users],
       env = [...?env],
       allowedOrigins = [...?allowedOrigins],
       relayUsers = [...?relayUsers];

  bool enabled;
  String secret;
  List<String> shells;
  List<String> users;
  String cwd;
  List<String> env;
  List<String> allowedOrigins;
  bool allowRemote;
  int maxSessions;
  String idleTimeout;
  String maxLifetime;
  bool relayEnabled;
  List<String> relayUsers;
  String relayPollWait;

  MaidCafeTerminalSettings clone() => MaidCafeTerminalSettings(
    enabled: enabled,
    secret: secret,
    shells: shells,
    users: users,
    cwd: cwd,
    env: env,
    allowedOrigins: allowedOrigins,
    allowRemote: allowRemote,
    maxSessions: maxSessions,
    idleTimeout: idleTimeout,
    maxLifetime: maxLifetime,
    relayEnabled: relayEnabled,
    relayUsers: relayUsers,
    relayPollWait: relayPollWait,
  );
}

class MaidCafeFilesSettings {
  MaidCafeFilesSettings({
    this.enabled = false,
    this.secret = '',
    this.allowWrite = false,
    this.maxReadBytes = 8388608,
    this.maxWriteBytes = 8388608,
    this.maxListEntries = 5000,
    List<MaidCafeFileRoot>? roots,
  }) : roots = [...?roots];

  bool enabled;
  String secret;
  bool allowWrite;
  int maxReadBytes;
  int maxWriteBytes;
  int maxListEntries;
  List<MaidCafeFileRoot> roots;

  MaidCafeFilesSettings clone() => MaidCafeFilesSettings(
    enabled: enabled,
    secret: secret,
    allowWrite: allowWrite,
    maxReadBytes: maxReadBytes,
    maxWriteBytes: maxWriteBytes,
    maxListEntries: maxListEntries,
    roots: roots,
  );
}

class MaidCafeAgentSettings {
  MaidCafeAgentSettings({
    this.enabled = false,
    this.secret = '',
    this.user = '',
    this.cwd = '',
    List<String>? allowedAgents,
    this.maxSessions = 8,
    this.captureInterval = '300ms',
    this.historyDir = '/var/lib/maidcafe/agent',
  }) : allowedAgents = [...?allowedAgents];

  bool enabled;
  String secret;
  String user;
  String cwd;
  List<String> allowedAgents;
  int maxSessions;
  String captureInterval;
  String historyDir;

  MaidCafeAgentSettings clone() => MaidCafeAgentSettings(
    enabled: enabled,
    secret: secret,
    user: user,
    cwd: cwd,
    allowedAgents: allowedAgents,
    maxSessions: maxSessions,
    captureInterval: captureInterval,
    historyDir: historyDir,
  );
}

class MaidCafeComposeSettings {
  MaidCafeComposeSettings({
    this.stacksPath = '/var/lib/maidcafe/compose-stacks.json',
    List<String>? scanRoots,
    this.scanDepth = 0,
  }) : scanRoots = [...?scanRoots];

  String stacksPath;
  List<String> scanRoots;
  int scanDepth;

  MaidCafeComposeSettings clone() => MaidCafeComposeSettings(
    stacksPath: stacksPath,
    scanRoots: scanRoots,
    scanDepth: scanDepth,
  );
}

class MaidCafeAutoUpdateSettings {
  MaidCafeAutoUpdateSettings({
    this.enabled = false,
    this.channel = '',
    this.interval = '6h',
    this.distributionApi = 'https://dx.solsynth.dev/api',
    this.productId = '36221713-7909-4132-bfca-d800bd69fdc2',
    this.profile = 'maidcafe-self-update',
    this.binaryPath = '',
    this.stateFile = '',
  });

  bool enabled;
  String channel;
  String interval;
  String distributionApi;
  String productId;
  String profile;
  String binaryPath;
  String stateFile;

  MaidCafeAutoUpdateSettings clone() => MaidCafeAutoUpdateSettings(
    enabled: enabled,
    channel: channel,
    interval: interval,
    distributionApi: distributionApi,
    productId: productId,
    profile: profile,
    binaryPath: binaryPath,
    stateFile: stateFile,
  );
}

/// Full editable view of a daemon's `/etc/maidcafe/config.toml`.
///
/// Every field defaults to the daemon's own default. Parsing is deliberately
/// tolerant: a config written by a newer daemon may contain fields this build
/// does not know; those keys are never part of this model and the patch-based
/// writer leaves them untouched.
class MaidCafeDaemonConfig {
  MaidCafeDaemonConfig({
    this.id = '',
    this.version = '',
    this.transport = 'http',
    this.listenHost = '127.0.0.1',
    this.port = 8747,
    this.metricsSecret = '',
    this.cloudUrl = 'https://mk.solsynth.dev',
    this.cloudSecret = '',
    this.cloudTransport = 'auto',
    this.cloudGrpcUrl = '',
    this.cloudGrpcTls = true,
    this.cloudGrpcCaFile = '',
    this.cloudGrpcServerName = '',
    this.metricsHistoryPath = '/var/lib/maidcafe/metrics',
    this.metricsRetentionDays = 7,
    this.auditPath = '/var/lib/maidcafe/audit.jsonl',
    this.actionsDir = '/etc/maidcafe/actions',
    this.alarmsDir = '/etc/maidcafe/alarms',
    this.jobsDir = '/etc/maidcafe/jobs',
    this.logsDir = '/var/lib/maidcafe/logs',
    this.logAlertsDir = '/etc/maidcafe/log-alerts',
    this.metricsInterval = '1m',
    this.streamInterval = '1s',
    this.containersInterval = '5s',
    this.imagesInterval = '1m',
    this.processesInterval = '10s',
    this.systemdInterval = '30s',
    this.runtimesInterval = '10s',
    this.databaseMetricsInterval = '10s',
    this.logsInterval = '30s',
    this.updateCheckInterval = '6h',
    this.processesLimit = 50,
    this.watchedProcessesFile = '/var/lib/maidcafe/watched-processes.json',
    this.requestTimeout = '10s',
    this.scriptTimeout = '30s',
    this.maxBodyBytes = 65536,
    this.maxConcurrentRuns = 4,
    this.logsUploadEnabled = false,
    this.logsUploadInterval = '30s',
    this.logsUploadBatchLines = 100,
    this.logsUploadMinLevel = '',
    this.statusUploadEnabled = false,
    List<String>? runtimes,
    List<String>? watchedProcesses,
    List<String>? managedContainers,
    List<String>? managedComposes,
    MaidCafeModulesSettings? modules,
    MaidCafeTerminalSettings? terminal,
    MaidCafeFilesSettings? files,
    MaidCafeAgentSettings? agent,
    MaidCafeComposeSettings? compose,
    MaidCafeAutoUpdateSettings? autoUpdate,
    MaidCafePrivSection? priv,
  }) : runtimes = runtimes == null
           ? ['java', 'dotnet', 'python', 'node', 'deno', 'go', 'ruby', 'php']
           : [...runtimes],
       watchedProcesses = [...?watchedProcesses],
       managedContainers = [...?managedContainers],
       managedComposes = [...?managedComposes],
       modules = modules ?? MaidCafeModulesSettings(),
       terminal = terminal ?? MaidCafeTerminalSettings(),
       files = files ?? MaidCafeFilesSettings(),
       agent = agent ?? MaidCafeAgentSettings(),
       compose = compose ?? MaidCafeComposeSettings(),
       autoUpdate = autoUpdate ?? MaidCafeAutoUpdateSettings(),
       priv = priv ?? const MaidCafePrivSection();

  String id;
  String version;
  String transport;
  String listenHost;
  int port;
  String metricsSecret;
  String cloudUrl;
  String cloudSecret;
  String cloudTransport;
  String cloudGrpcUrl;
  bool cloudGrpcTls;
  String cloudGrpcCaFile;
  String cloudGrpcServerName;
  String metricsHistoryPath;
  int metricsRetentionDays;
  String auditPath;
  String actionsDir;
  String alarmsDir;
  String jobsDir;
  String logsDir;
  String logAlertsDir;
  String metricsInterval;
  String streamInterval;
  String containersInterval;
  String imagesInterval;
  String processesInterval;
  String systemdInterval;
  String runtimesInterval;
  String databaseMetricsInterval;
  String logsInterval;
  String updateCheckInterval;
  int processesLimit;
  List<String> runtimes;
  List<String> watchedProcesses;
  String watchedProcessesFile;
  String requestTimeout;
  String scriptTimeout;
  int maxBodyBytes;
  int maxConcurrentRuns;
  bool logsUploadEnabled;
  String logsUploadInterval;
  int logsUploadBatchLines;
  String logsUploadMinLevel;
  bool statusUploadEnabled;
  List<String> managedContainers;
  List<String> managedComposes;
  MaidCafeModulesSettings modules;
  MaidCafeTerminalSettings terminal;
  MaidCafeFilesSettings files;
  MaidCafeAgentSettings agent;
  MaidCafeComposeSettings compose;
  MaidCafeAutoUpdateSettings autoUpdate;
  MaidCafePrivSection priv;

  MaidCafeDaemonConfig clone() => MaidCafeDaemonConfig(
    id: id,
    version: version,
    transport: transport,
    listenHost: listenHost,
    port: port,
    metricsSecret: metricsSecret,
    cloudUrl: cloudUrl,
    cloudSecret: cloudSecret,
    cloudTransport: cloudTransport,
    cloudGrpcUrl: cloudGrpcUrl,
    cloudGrpcTls: cloudGrpcTls,
    cloudGrpcCaFile: cloudGrpcCaFile,
    cloudGrpcServerName: cloudGrpcServerName,
    metricsHistoryPath: metricsHistoryPath,
    metricsRetentionDays: metricsRetentionDays,
    auditPath: auditPath,
    actionsDir: actionsDir,
    alarmsDir: alarmsDir,
    jobsDir: jobsDir,
    logsDir: logsDir,
    logAlertsDir: logAlertsDir,
    metricsInterval: metricsInterval,
    streamInterval: streamInterval,
    containersInterval: containersInterval,
    imagesInterval: imagesInterval,
    processesInterval: processesInterval,
    systemdInterval: systemdInterval,
    runtimesInterval: runtimesInterval,
    databaseMetricsInterval: databaseMetricsInterval,
    logsInterval: logsInterval,
    updateCheckInterval: updateCheckInterval,
    processesLimit: processesLimit,
    runtimes: runtimes,
    watchedProcesses: watchedProcesses,
    watchedProcessesFile: watchedProcessesFile,
    requestTimeout: requestTimeout,
    scriptTimeout: scriptTimeout,
    maxBodyBytes: maxBodyBytes,
    maxConcurrentRuns: maxConcurrentRuns,
    logsUploadEnabled: logsUploadEnabled,
    logsUploadInterval: logsUploadInterval,
    logsUploadBatchLines: logsUploadBatchLines,
    logsUploadMinLevel: logsUploadMinLevel,
    statusUploadEnabled: statusUploadEnabled,
    managedContainers: managedContainers,
    managedComposes: managedComposes,
    modules: modules.clone(),
    terminal: terminal.clone(),
    files: files.clone(),
    agent: agent.clone(),
    compose: compose.clone(),
    autoUpdate: autoUpdate.clone(),
    priv: priv,
  );

  static MaidCafeDaemonConfig parse(String configText) {
    try {
      final root = TomlDocument.parse(configText).toMap();
      return fromMap(root);
    } catch (_) {
      return _parseLenient(configText);
    }
  }

  static MaidCafeDaemonConfig fromMap(Map<String, dynamic> root) {
    final daemon = _asMap(root['daemon']);
    final terminal = _asMap(daemon['terminal']);
    final relay = _asMap(terminal['relay']);
    final files = _asMap(daemon['files']);
    final agent = _asMap(daemon['agent']);
    final compose = _asMap(daemon['compose']);
    final autoUpdate = _asMap(daemon['autoUpdate']);
    final modules = _asMap(daemon['modules']);
    final priv = _asMap(daemon['priv']);
    final listen = _str(daemon, 'listen', '127.0.0.1:8747');
    final listenParts = _splitListen(listen);
    final roots = parseMaidCafeFileRoots(_reconstructFilesSection(files));
    return MaidCafeDaemonConfig(
      id: _str(daemon, 'id'),
      version: _str(daemon, 'version'),
      transport: _str(daemon, 'transport', 'http').toLowerCase(),
      listenHost: listenParts.$1,
      port: listenParts.$2,
      metricsSecret: _str(daemon, 'metricsSecret'),
      cloudUrl: _str(daemon, 'cloudUrl', 'https://mk.solsynth.dev'),
      cloudSecret: _str(daemon, 'cloudSecret'),
      cloudTransport: _str(daemon, 'cloudTransport', 'auto'),
      cloudGrpcUrl: _str(daemon, 'cloudGrpcUrl'),
      cloudGrpcTls: _bool(daemon, 'cloudGrpcTls', true),
      cloudGrpcCaFile: _str(daemon, 'cloudGrpcCaFile'),
      cloudGrpcServerName: _str(daemon, 'cloudGrpcServerName'),
      metricsHistoryPath: _str(
        daemon,
        'metricsHistoryPath',
        '/var/lib/maidcafe/metrics',
      ),
      metricsRetentionDays: _int(daemon, 'metricsRetentionDays', 7),
      auditPath: _str(daemon, 'auditPath', '/var/lib/maidcafe/audit.jsonl'),
      actionsDir: _str(daemon, 'actionsDir', '/etc/maidcafe/actions'),
      alarmsDir: _str(daemon, 'alarmsDir', '/etc/maidcafe/alarms'),
      jobsDir: _str(daemon, 'jobsDir', '/etc/maidcafe/jobs'),
      logsDir: _str(daemon, 'logsDir', '/var/lib/maidcafe/logs'),
      logAlertsDir: _str(daemon, 'logAlertsDir', '/etc/maidcafe/log-alerts'),
      metricsInterval: _str(daemon, 'metricsInterval', '1m'),
      streamInterval: _str(daemon, 'streamInterval', '1s'),
      containersInterval: _str(daemon, 'containersInterval', '5s'),
      imagesInterval: _str(daemon, 'imagesInterval', '1m'),
      processesInterval: _str(daemon, 'processesInterval', '10s'),
      systemdInterval: _str(daemon, 'systemdInterval', '30s'),
      runtimesInterval: _str(daemon, 'runtimesInterval', '10s'),
      databaseMetricsInterval: _str(daemon, 'databaseMetricsInterval', '10s'),
      logsInterval: _str(daemon, 'logsInterval', '30s'),
      updateCheckInterval: _str(daemon, 'updateCheckInterval', '6h'),
      processesLimit: _int(daemon, 'processesLimit', 50),
      runtimes: _stringList(daemon['runtimes']).isEmpty
          ? null
          : _stringList(daemon['runtimes']),
      watchedProcesses: _stringList(daemon['watchedProcesses']),
      watchedProcessesFile: _str(
        daemon,
        'watchedProcessesFile',
        '/var/lib/maidcafe/watched-processes.json',
      ),
      requestTimeout: _str(daemon, 'requestTimeout', '10s'),
      scriptTimeout: _str(daemon, 'scriptTimeout', '30s'),
      maxBodyBytes: _int(daemon, 'maxBodyBytes', 65536),
      maxConcurrentRuns: _int(daemon, 'maxConcurrentRuns', 4),
      logsUploadEnabled: _bool(daemon, 'logsUploadEnabled', false),
      logsUploadInterval: _str(daemon, 'logsUploadInterval', '30s'),
      logsUploadBatchLines: _int(daemon, 'logsUploadBatchLines', 100),
      logsUploadMinLevel: _str(daemon, 'logsUploadMinLevel'),
      statusUploadEnabled: _bool(daemon, 'statusUploadEnabled', false),
      managedContainers: _stringList(daemon['managedContainers']),
      managedComposes: _stringList(daemon['managedComposes']),
      modules: MaidCafeModulesSettings(
        enabled: _stringList(modules['enabled']),
        disabled: _stringList(modules['disabled']),
      ),
      terminal: MaidCafeTerminalSettings(
        enabled: _bool(terminal, 'enabled', false),
        secret: _str(terminal, 'secret'),
        shells: _stringList(terminal['shells']),
        users: _stringList(terminal['users']),
        cwd: _str(terminal, 'cwd'),
        env: _stringList(terminal['env']),
        allowedOrigins: _stringList(terminal['allowedOrigins']),
        allowRemote: _bool(terminal, 'allowRemote', false),
        maxSessions: _int(terminal, 'maxSessions', 2),
        idleTimeout: _str(terminal, 'idleTimeout', '15m'),
        maxLifetime: _str(terminal, 'maxLifetime', '8h'),
        relayEnabled: _bool(relay, 'enabled', false),
        relayUsers: _stringList(relay['users']),
        relayPollWait: _str(relay, 'pollWait', '20s'),
      ),
      files: MaidCafeFilesSettings(
        enabled: _bool(files, 'enabled', false),
        secret: _str(files, 'secret'),
        allowWrite: _bool(files, 'allowWrite', false),
        maxReadBytes: _int(files, 'maxReadBytes', 8388608),
        maxWriteBytes: _int(files, 'maxWriteBytes', 8388608),
        maxListEntries: _int(files, 'maxListEntries', 5000),
        roots: roots,
      ),
      agent: MaidCafeAgentSettings(
        enabled: _bool(agent, 'enabled', false),
        secret: _str(agent, 'secret'),
        user: _str(agent, 'user'),
        cwd: _str(agent, 'cwd'),
        allowedAgents: _stringList(agent['allowedAgents']),
        maxSessions: _int(agent, 'maxSessions', 8),
        captureInterval: _str(agent, 'captureInterval', '300ms'),
        historyDir: _str(agent, 'historyDir', '/var/lib/maidcafe/agent'),
      ),
      compose: MaidCafeComposeSettings(
        stacksPath: _str(
          compose,
          'stacksPath',
          '/var/lib/maidcafe/compose-stacks.json',
        ),
        scanRoots: _stringList(compose['scanRoots']),
        scanDepth: _int(compose, 'scanDepth', 0),
      ),
      autoUpdate: MaidCafeAutoUpdateSettings(
        enabled: _bool(autoUpdate, 'enabled', false),
        channel: _str(autoUpdate, 'channel'),
        interval: _str(autoUpdate, 'interval', '6h'),
        distributionApi: _str(
          autoUpdate,
          'distributionApi',
          'https://dx.solsynth.dev/api',
        ),
        productId: _str(
          autoUpdate,
          'productId',
          '36221713-7909-4132-bfca-d800bd69fdc2',
        ),
        profile: _str(autoUpdate, 'profile', 'maidcafe-self-update'),
        binaryPath: _str(autoUpdate, 'binaryPath'),
        stateFile: _str(autoUpdate, 'stateFile'),
      ),
      priv: MaidCafePrivSection(
        helper: _str(priv, 'helper'),
        systemd: _bool(priv, 'systemd', false),
        packages: _bool(priv, 'packages', false),
        firewall: _bool(priv, 'firewall', false),
      ),
    );
  }

  static MaidCafeDaemonConfig fromAccessValues({
    required String id,
    String? version,
    String? transport,
    String? listenHost,
    int? port,
    String? apiSecret,
    String? cloudUrl,
    String? cloudSecret,
    String? metricsInterval,
    String? logsInterval,
    String? requestTimeout,
    String? scriptTimeout,
    int? maxBodyBytes,
    int? maxConcurrentRuns,
    String? terminalSecret,
    List<String> terminalOrigins = const [],
    List<String> terminalUsers = const [],
    bool? terminalEnabled,
    bool? terminalRelayEnabled,
    List<MaidCafeFileRoot> fileRoots = const [],
    MaidCafePrivSection? priv,
  }) {
    final config = MaidCafeDaemonConfig();
    config.id = id;
    config.version = version ?? '';
    if (transport == 'http' || transport == 'stdio') {
      config.transport = transport!;
    }
    if (listenHost != null && listenHost.isNotEmpty) {
      config.listenHost = listenHost;
    }
    if (port != null) config.port = port;
    if (apiSecret != null && apiSecret.isNotEmpty) {
      config.metricsSecret = apiSecret;
    }
    if (cloudUrl != null && cloudUrl.isNotEmpty) config.cloudUrl = cloudUrl;
    if (cloudSecret != null && cloudSecret.isNotEmpty) {
      config.cloudSecret = cloudSecret;
    }
    if (metricsInterval != null && metricsInterval.isNotEmpty) {
      config.metricsInterval = metricsInterval;
    }
    if (logsInterval != null && logsInterval.isNotEmpty) {
      config.logsInterval = logsInterval;
    }
    if (requestTimeout != null && requestTimeout.isNotEmpty) {
      config.requestTimeout = requestTimeout;
    }
    if (scriptTimeout != null && scriptTimeout.isNotEmpty) {
      config.scriptTimeout = scriptTimeout;
    }
    if (maxBodyBytes != null) config.maxBodyBytes = maxBodyBytes;
    if (maxConcurrentRuns != null) {
      config.maxConcurrentRuns = maxConcurrentRuns;
    }
    config.terminal.enabled = terminalEnabled ?? false;
    config.terminal.secret = terminalSecret ?? '';
    config.terminal.allowedOrigins = [...terminalOrigins];
    config.terminal.users = [...terminalUsers];
    config.terminal.relayEnabled = terminalRelayEnabled ?? false;
    config.files.roots = [...fileRoots];
    if (priv != null) config.priv = priv;
    return config;
  }

  static MaidCafeDaemonConfig _parseLenient(String configText) {
    String? value(String key) {
      final match = RegExp(
        r'^\s*' + RegExp.escape(key) + r'\s*=\s*(?:"([^"]*)"|([^#\s]+))',
        multiLine: true,
      ).firstMatch(configText);
      final result = match?.group(1) ?? match?.group(2);
      return result == null || result.trim().isEmpty ? null : result.trim();
    }

    bool? boolValue(String key) => switch (value(key)?.toLowerCase()) {
      'true' => true,
      'false' => false,
      _ => null,
    };

    final terminal = _parseLegacyTerminalSettings(configText);
    final listen = value('listen');
    final parts = _splitListen(listen ?? '127.0.0.1:8747');
    final config = MaidCafeDaemonConfig(
      id: value('id') ?? '',
      version: value('version') ?? '',
      transport: value('transport') ?? 'http',
      listenHost: parts.$1,
      port: parts.$2,
      metricsSecret: value('metricsSecret') ?? '',
      cloudUrl: value('cloudUrl') ?? 'https://mk.solsynth.dev',
      cloudSecret: value('cloudSecret') ?? '',
      metricsInterval: value('metricsInterval') ?? '1m',
      logsInterval: value('logsInterval') ?? '30s',
      requestTimeout: value('requestTimeout') ?? '10s',
      scriptTimeout: value('scriptTimeout') ?? '30s',
      maxBodyBytes: int.tryParse(value('maxBodyBytes') ?? '') ?? 65536,
      maxConcurrentRuns: int.tryParse(value('maxConcurrentRuns') ?? '') ?? 4,
      terminal: terminal,
      files: MaidCafeFilesSettings(
        enabled: boolValue('daemon.files.enabled') ?? false,
        roots: parseMaidCafeFileRoots(configText),
      ),
      priv: parseMaidCafePrivConfig(configText) ?? const MaidCafePrivSection(),
    );
    return config;
  }
}

MaidCafeTerminalSettings _parseLegacyTerminalSettings(String configText) {
  var section = '';
  final enabled = <bool>[];
  final relayEnabled = <bool>[];
  final secret = <String>[];
  final shells = <String>[];
  final users = <String>[];
  final origins = <String>[];
  String? openKey;
  String openSection = '';
  final openValue = StringBuffer();
  void commit(String key, String section, String raw) {
    final value = _legacyUnquote(raw);
    switch (key) {
      case 'enabled':
        if (section == '[daemon.terminal]') {
          if (value == 'true') enabled.add(true);
          if (value == 'false') enabled.add(false);
        }
        if (section == '[daemon.terminal.relay]') {
          if (value == 'true') relayEnabled.add(true);
          if (value == 'false') relayEnabled.add(false);
        }
      case 'secret':
        if (section == '[daemon.terminal]') secret.add(value);
      case 'shells':
        if (section == '[daemon.terminal]') {
          shells.addAll(_legacyStringList(raw));
        }
      case 'users':
        if (section == '[daemon.terminal]') {
          users.addAll(_legacyStringList(raw));
        }
      case 'allowedorigins':
        if (section == '[daemon.terminal]') {
          origins.addAll(_legacyStringList(raw));
        }
    }
  }

  for (final line in configText.split('\n')) {
    final trimmed = line.trim();
    if (openKey != null) {
      openValue.write(' $trimmed');
      if (trimmed.contains(']')) {
        commit(openKey, openSection, openValue.toString());
        openKey = null;
        openValue.clear();
      }
      continue;
    }
    if (trimmed.isEmpty || trimmed.startsWith('#')) continue;
    if (trimmed.startsWith('[')) {
      section = trimmed;
      continue;
    }
    if (section != '[daemon.terminal]' &&
        section != '[daemon.terminal.relay]') {
      continue;
    }
    final eq = trimmed.indexOf('=');
    if (eq <= 0) continue;
    final key = trimmed.substring(0, eq).trim().toLowerCase();
    final raw = trimmed.substring(eq + 1).trim();
    if (section == '[daemon.terminal.relay]' && key != 'enabled') continue;
    final listKey =
        key == 'shells' || key == 'users' || key == 'allowedorigins';
    if (listKey && raw.startsWith('[') && !raw.contains(']')) {
      openKey = key;
      openSection = section;
      openValue
        ..clear()
        ..write(raw);
      continue;
    }
    commit(key, section, raw);
  }
  return MaidCafeTerminalSettings(
    enabled: enabled.isNotEmpty ? enabled.first : false,
    relayEnabled: relayEnabled.isNotEmpty ? relayEnabled.first : false,
    secret: secret.isNotEmpty ? secret.first : '',
    shells: shells,
    users: users,
    allowedOrigins: origins,
  );
}

String _legacyUnquote(String raw) {
  final value = raw.trim();
  if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) {
    return value.substring(1, value.length - 1);
  }
  return value.split('#').first.trim();
}

List<String> _legacyStringList(String raw) =>
    RegExp(r'"((?:[^"\\]|\\.)*)"')
        .allMatches(raw)
        .map((match) => match.group(1)!)
        .toList();

MaidCafeTerminalSettings terminalFromLegacy({
  bool? enabled,
  String? secret,
  List<String> shells = const [],
  List<String> users = const [],
  List<String> allowedOrigins = const [],
  bool? relayEnabled,
}) => MaidCafeTerminalSettings(
  enabled: enabled ?? false,
  secret: secret ?? '',
  shells: shells,
  users: users,
  allowedOrigins: allowedOrigins,
  relayEnabled: relayEnabled ?? false,
);

Map<String, dynamic> _asMap(Object? value) =>
    value is Map ? value.map((k, v) => MapEntry('$k', v)) : <String, dynamic>{};

String _str(Map<String, dynamic> map, String key, [String fallback = '']) {
  final value = map[key];
  return value == null ? fallback : '$value';
}

bool _bool(Map<String, dynamic> map, String key, [bool fallback = false]) {
  final value = map[key];
  return value is bool ? value : fallback;
}

int _int(Map<String, dynamic> map, String key, [int fallback = 0]) {
  final value = map[key];
  if (value is int) return value;
  if (value is num) return value.toInt();
  if (value is String) return int.tryParse(value.trim()) ?? fallback;
  return fallback;
}

List<String> _stringList(Object? value) => [
  if (value is List)
    for (final entry in value)
      if (entry != null) '$entry',
];

(String, int) _splitListen(String raw) {
  final trimmed = raw.trim();
  final lastColon = trimmed.lastIndexOf(':');
  if (lastColon <= 0) return ('127.0.0.1', 8747);
  final host = trimmed.substring(0, lastColon);
  final port = int.tryParse(trimmed.substring(lastColon + 1)) ?? 8747;
  return (host.isEmpty ? '127.0.0.1' : host, port);
}

String _reconstructFilesSection(Map<String, dynamic> files) {
  if (files.isEmpty) return '';
  final buffer = StringBuffer()..writeln('[daemon.files]');
  void writeValue(String key, Object? value) {
    if (value == null) return;
    buffer.writeln('$key = ${_tomlValue(value)}');
  }

  for (final entry in files.entries) {
    if (entry.key == 'roots') continue;
    writeValue(entry.key, entry.value);
  }
  final roots = files['roots'];
  if (roots is List) {
    for (final root in roots) {
      if (root is Map) {
        buffer
          ..writeln()
          ..writeln('[[daemon.files.roots]]');
        for (final entry in root.entries) {
          writeValue(entry.key, entry.value);
        }
      } else {
        // Legacy bare roots list.
        return _reconstructBareRoots(files, roots);
      }
    }
  }
  return buffer.toString();
}

String _reconstructBareRoots(Map<String, dynamic> files, List roots) {
  final values = roots.whereType<Object>().map((v) => '$v').toList();
  return '[daemon.files]\n'
      '${files['enabled'] == null ? '' : 'enabled = ${files['enabled']}\n'}'
      '${files['allowWrite'] == null ? '' : 'allowWrite = ${files['allowWrite']}\n'}'
      'roots = ${maidCafeTomlStringList(values)}\n';
}

String _tomlValue(Object? value) {
  if (value is bool) return '$value';
  if (value is num) return '$value';
  if (value is String) return maidCafeTomlString(value);
  if (value is List) {
    if (value.every((entry) => entry is String)) {
      return maidCafeTomlStringList(value.cast<String>());
    }
    return '[${value.map(_tomlValue).join(', ')}]';
  }
  if (value is Map) {
    return '{ ${value.entries.map((e) => '${e.key} = ${_tomlValue(e.value)}').join(', ')} }';
  }
  return maidCafeTomlString('$value');
}
