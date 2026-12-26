import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:http/http.dart' as http;
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/services/user_agent.dart';
import 'package:maid_kit/servers/port_forwarding_models.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';

import 'maidcafe_config.dart';
import 'maidcafe_install.dart';
import 'maidcafe_priv.dart';
import 'maidcafe_debug.dart';
import 'maidcafe_grpc.dart';
import 'maidcafe_service.dart';
import 'server_models.dart';

const maidCafeDefaultPort = 8747;

/// Raised when the daemon rejects the metrics secret (HTTP 401).
class MaidCafeUnauthorizedException implements Exception {
  const MaidCafeUnauthorizedException();

  @override
  String toString() =>
      'MaidCafe daemon rejected the API secret (401 Unauthorized).';
}

/// Raised when the daemon answers a body-less 404 for a path this build calls:
/// it predates that endpoint.
///
/// Distinct from a failed operation because the two call for opposite
/// reactions — a caller may fall back to SSH for a route the daemon does not
/// have, but must never re-run a mutating operation that already executed and
/// failed. A 404 that carries the daemon's JSON error body is the daemon's own
/// handler answering (a missing file, an unknown name), not a missing route.
class MaidCafeRouteMissingException implements Exception {
  const MaidCafeRouteMissingException(this.path);

  /// The request path the daemon did not have.
  final String path;

  @override
  String toString() => 'MaidCafe has no endpoint for $path.';
}

/// Whether [error] is the body-less 404 a daemon that lacks the route returns.
bool _isMaidCafeMissingRoute(DioException error) {
  if (error.response?.statusCode != 404) return false;
  final data = error.response?.data;
  return !(data is Map && data['error'] != null);
}

/// Event types the daemon may broadcast on `/api/v1/stream`.
///
/// `hello` is always the first frame, regardless of the requested whitelist.
enum MaidCafeStreamEventType {
  hello,
  metric,
  containers,
  images,
  processes,
  systemd,
  runtimes,
  databaseMetrics,
  logs,
}

/// All streamable event types; the default whitelist for [MaidCafeStreamSession.openStream].
const Set<MaidCafeStreamEventType> maidCafeStreamAllEvents = {
  MaidCafeStreamEventType.hello,
  MaidCafeStreamEventType.metric,
  MaidCafeStreamEventType.containers,
  MaidCafeStreamEventType.images,
  MaidCafeStreamEventType.processes,
  MaidCafeStreamEventType.systemd,
  MaidCafeStreamEventType.runtimes,
  MaidCafeStreamEventType.databaseMetrics,
  MaidCafeStreamEventType.logs,
};

/// One decoded SSE frame from the daemon stream.
class MaidCafeStreamEvent {
  const MaidCafeStreamEvent({required this.type, required this.data});

  final MaidCafeStreamEventType type;

  /// Decoded JSON payload; already normalized to string keys.
  final Map<String, dynamic> data;
}

/// Result of a native operation executed by the daemon (container lifecycle,
/// process kill, systemd, compose). Mirrors the daemon's executionResponse:
/// bounded stdout/stderr plus the exit code.
class MaidCafeOpResult {
  const MaidCafeOpResult({
    required this.ok,
    required this.exitCode,
    this.stdout = '',
    this.stderr = '',
  });

  factory MaidCafeOpResult.parse(Map<String, dynamic> json) {
    return MaidCafeOpResult(
      ok: json['ok'] == true,
      exitCode: _parseExitCode(json['exit_code']),
      stdout: json['stdout']?.toString() ?? '',
      stderr: json['stderr']?.toString() ?? '',
    );
  }

  final bool ok;
  final int exitCode;
  final String stdout;
  final String stderr;

  /// Throws [StateError] with the daemon's stderr when the op failed, so
  /// callers surface the same shape as SSH failures.
  void ensureSuccess([String? context]) {
    if (ok) return;
    final detail = stderr.trim().isNotEmpty
        ? stderr.trim()
        : 'The operation failed with exit code $exitCode.';
    throw StateError(context == null ? detail : '$context: $detail');
  }
}

/// One step of the plan a daemon task is following.
///
/// A stage is what an operator reads progress from: it says which step the
/// operation is on now, and which ones it has not reached.
class MaidCafeTaskStage {
  const MaidCafeTaskStage({required this.label, required this.status});

  factory MaidCafeTaskStage.parse(Map<String, dynamic> json) =>
      MaidCafeTaskStage(
        label: json['label']?.toString() ?? '',
        status: json['status']?.toString() ?? '',
      );

  /// The step's own term for itself: `pull`, `recreate`.
  final String label;

  /// `pending`, `running`, `succeeded` or `failed`.
  final String status;

  bool get isPending => status == 'pending';
  bool get isRunning => status == 'running';
}

/// A daemon operation this client can follow: what a pull, a recreate or an
/// update runs as, in place of a request the daemon would have to hold open.
///
/// The daemon answers those routes with `202` and a task, because they take
/// minutes and no client waits that long — this client's own read timeout is
/// ten seconds of silence. Following one costs a small poll per second, and it
/// can be left alone: the run belongs to the daemon, so navigating away no
/// longer abandons an update halfway. The operations that do finish inside
/// their request still come back as a task here — one that is already done and
/// has no id, because there is nothing left to ask about.
class MaidCafeTask {
  const MaidCafeTask({
    required this.id,
    required this.name,
    required this.displayName,
    required this.target,
    required this.status,
    required this.stages,
    required this.ok,
    required this.exitCode,
    required this.stdout,
    required this.stderr,
    required this.error,
    required this.outputBytes,
    required this.output,
    required this.outputFrom,
    required this.outputTruncated,
  });

  /// Reads the daemon's answer to a native operation: a task to follow, or a
  /// result that finished inside the request.
  factory MaidCafeTask.parse(Map<String, dynamic> json) {
    final raw = json['task'];
    if (raw is! Map) return MaidCafeTask._finished(json);
    final task = Map<String, dynamic>.from(raw);
    final stages = task['stages'];
    return MaidCafeTask(
      id: task['id']?.toString() ?? '',
      name: task['name']?.toString() ?? '',
      displayName: task['display_name']?.toString() ?? '',
      target: task['target']?.toString() ?? '',
      status: task['status']?.toString() ?? '',
      stages: [
        if (stages is List)
          for (final stage in stages)
            if (stage is Map)
              MaidCafeTaskStage.parse(Map<String, dynamic>.from(stage)),
      ],
      ok: task['ok'] == true,
      exitCode: _parseExitCode(task['exit_code']),
      stdout: task['stdout']?.toString() ?? '',
      stderr: task['stderr']?.toString() ?? '',
      error: task['error']?.toString() ?? '',
      outputBytes: task['output_bytes'] is num
          ? (task['output_bytes'] as num).toInt()
          : 0,
      output: json['output']?.toString() ?? '',
      outputFrom: json['output_from'] is num
          ? (json['output_from'] as num).toInt()
          : 0,
      outputTruncated: json['output_truncated'] == true,
    );
  }

  factory MaidCafeTask._finished(Map<String, dynamic> json) {
    final result = MaidCafeOpResult.parse(json);
    return MaidCafeTask(
      id: '',
      name: json['name']?.toString() ?? '',
      displayName: '',
      target: '',
      status: result.ok ? 'succeeded' : 'failed',
      stages: const [],
      ok: result.ok,
      exitCode: result.exitCode,
      stdout: result.stdout,
      stderr: result.stderr,
      error: '',
      outputBytes: 0,
      output: '',
      outputFrom: 0,
      outputTruncated: false,
    );
  }

  final String id;
  final String name;
  final String displayName;
  final String target;

  /// `running`, `succeeded`, `failed` or `canceled`.
  final String status;

  /// The plan the run is following, in order.
  final List<MaidCafeTaskStage> stages;
  final bool ok;
  final int exitCode;
  final String stdout;
  final String stderr;

  /// Why a run did not succeed, in the daemon's own words: a timeout, a
  /// cancelled run, or the command's failure.
  final String error;

  /// Everything the run has written, which is the offset to ask from next.
  final int outputBytes;

  /// The output this read carried — only the bytes the caller had not read
  /// yet, so a follower appends it.
  final String output;
  final int outputFrom;

  /// Whether the bytes before [output] are gone: the daemon keeps a tail of a
  /// run's output, so a client that fell behind replaces what it holds.
  final bool outputTruncated;

  bool get isRunning => status == 'running';
  bool get isCancelled => status == 'canceled';

  /// The step the run is on now, when it is following a plan.
  MaidCafeTaskStage? get currentStage {
    for (final stage in stages) {
      if (stage.isRunning) return stage;
    }
    return null;
  }

  /// The outcome in the shape every daemon operation reports, so a caller that
  /// only wants success or failure reads a followed task like any other
  /// result. A task that failed without a command writing anything — a
  /// timeout, a cancellation — reports the reason in place of stderr.
  MaidCafeOpResult get result => MaidCafeOpResult(
    ok: ok,
    exitCode: exitCode,
    stdout: stdout,
    stderr: stderr.trim().isNotEmpty ? stderr : error,
  );
}

int _parseExitCode(Object? raw) => raw is int
    ? raw
    : raw is num
    ? raw.toInt()
    : -1;

/// Parses raw SSE bytes into typed events.
///
/// Standard SSE framing: `event:`/`data:` lines terminated by a blank line;
/// comment lines starting with `:` are ignored. Frames with an unknown event
/// name, missing data, or malformed JSON are skipped so one bad frame never
/// kills the stream.
Stream<MaidCafeStreamEvent> parseMaidCafeSseFrames(
  Stream<List<int>> bytes,
) async* {
  final lines = const LineSplitter().bind(utf8.decoder.bind(bytes));
  String? eventName;
  final data = StringBuffer();
  await for (final line in lines) {
    if (line.isEmpty) {
      final event = _dispatchSseFrame(eventName, data.toString());
      eventName = null;
      data.clear();
      if (event != null) yield event;
    } else if (line.startsWith(':')) {
      // Comment (also used for heartbeats): ignore.
    } else if (line.startsWith('event:')) {
      eventName = line.substring('event:'.length).trim();
    } else if (line.startsWith('data:')) {
      var value = line.substring('data:'.length);
      // Per the SSE spec a single leading space after "data:" is stripped.
      if (value.startsWith(' ')) value = value.substring(1);
      data.writeln(value);
    }
    // Other SSE fields (id:, retry:) are not part of the contract; ignored.
  }
}

MaidCafeStreamEvent? _streamEventFromPayload(
  String? eventName,
  Object? decoded,
) {
  final name = eventName?.trim();
  if (name == null || name.isEmpty) return null;
  final type = switch (name) {
    'hello' => MaidCafeStreamEventType.hello,
    'metric' => MaidCafeStreamEventType.metric,
    'containers' => MaidCafeStreamEventType.containers,
    'images' => MaidCafeStreamEventType.images,
    'processes' => MaidCafeStreamEventType.processes,
    'systemd' => MaidCafeStreamEventType.systemd,
    'runtimes' => MaidCafeStreamEventType.runtimes,
    'databaseMetrics' => MaidCafeStreamEventType.databaseMetrics,
    'logs' => MaidCafeStreamEventType.logs,
    _ => null,
  };
  if (type == null || decoded is! Map) return null;
  return MaidCafeStreamEvent(
    type: type,
    data: decoded.map((key, value) => MapEntry(key.toString(), value)),
  );
}

MaidCafeStreamEvent? _dispatchSseFrame(String? eventName, String data) {
  if (data.trim().isEmpty) return null;
  try {
    return _streamEventFromPayload(eventName, jsonDecode(data));
  } on FormatException {
    return null;
  }
}

/// One execution audit record from the daemon. [name] is the API slug;
/// [displayName] is the configured human-readable label, when present.
class MaidCafeAuditEntry {
  const MaidCafeAuditEntry({
    required this.timestamp,
    required this.name,
    required this.source,
    required this.ok,
    required this.exitCode,
    required this.durationMs,
    this.displayName,
    this.error,
    this.stdout = '',
    this.stderr = '',
    this.invokedBy,
  });

  final DateTime timestamp;
  final String name;
  final String? displayName;
  final String source;
  final bool ok;
  final int exitCode;
  final int durationMs;
  final String? error;

  /// Full captured run output, bounded by the daemon's per-run buffer.
  final String stdout;
  final String stderr;

  /// Who asked for the run: a Solarpass handle, a labeled credential, or
  /// null when the transport carries no identity.
  final String? invokedBy;

  /// Label to show in the UI: the display name when set, else the slug.
  String get label => displayName?.isNotEmpty ?? false ? displayName! : name;

  factory MaidCafeAuditEntry.fromJson(Map<String, dynamic> json) {
    final timestamp = DateTime.tryParse(json['timestamp']?.toString() ?? '');
    return MaidCafeAuditEntry(
      timestamp: timestamp?.toLocal() ?? DateTime.fromMillisecondsSinceEpoch(0),
      name: json['name']?.toString() ?? '',
      displayName: json['display_name']?.toString(),
      source: json['source']?.toString() ?? '',
      ok: json['ok'] == true,
      exitCode: (json['exit_code'] as num?)?.toInt() ?? 0,
      durationMs: (json['duration_ms'] as num?)?.toInt() ?? 0,
      error: json['error']?.toString(),
      stdout: json['stdout']?.toString() ?? '',
      stderr: json['stderr']?.toString() ?? '',
      invokedBy: json['invoked_by']?.toString(),
    );
  }
}

class MaidCafeDaemonAccess {
  const MaidCafeDaemonAccess({
    required this.port,
    required this.apiSecret,
    this.id,
    this.version,
    this.transport,
    this.listenHost,
    this.cloudUrl,
    this.cloudSecret,
    this.terminalEnabled,
    this.terminalRelayEnabled,
    this.terminalSecret,
    this.terminalAllowedOrigins = const [],
    this.terminalUsers = const [],
    this.metricsInterval,
    this.logsInterval,
    this.requestTimeout,
    this.scriptTimeout,
    this.slowOpTimeout,
    this.maxBodyBytes,
    this.maxConcurrentRuns,
    this.actions = const [],
    this.alarms = const [],
    this.fileRoots = const [],
    this.priv,
    this.configText = '',
    this.daemonConfig,
  });
  final int? port;
  final String? apiSecret;
  final String? id;
  final String? version;
  final String? transport;
  final String? listenHost;
  final String? cloudUrl;
  final String? cloudSecret;

  /// Whether the daemon's terminal endpoint is enabled, read from the
  /// configuration. Null when the configuration does not say — the install
  /// script does not write that section, so it is the daemon's own default.
  final bool? terminalEnabled;

  /// `daemon.terminal.relay.enabled`: whether the daemon serves sessions the
  /// cloud hands over. The cloud's own daemon record has to opt in as well.
  final bool? terminalRelayEnabled;

  /// `daemon.terminal.secret`, when the configuration sets one.
  final String? terminalSecret;

  /// `daemon.terminal.allowedOrigins`: the browser origins the daemon accepts
  /// a terminal handshake from.
  final List<String> terminalAllowedOrigins;

  /// `daemon.terminal.users`: the accounts a terminal session may open as.
  /// Empty means the allowlist names none — the daemon's own account is the
  /// only account a session can be.
  final List<String> terminalUsers;
  final String? metricsInterval;
  final String? logsInterval;
  final String? requestTimeout;
  final String? scriptTimeout;
  final String? slowOpTimeout;
  final int? maxBodyBytes;
  final int? maxConcurrentRuns;
  final List<MaidCafeActionDefinition> actions;

  /// Alarm thresholds declared in the daemon's `alarmsDir` fragments. Alarms
  /// are evaluated daemon-side; this list is what the config editor edits.
  final List<MaidCafeAlarmDefinition> alarms;

  /// `daemon.files.roots`: the directories the daemon's file API serves, with
  /// their privilege policy. Empty when the daemon serves no files at all.
  final List<MaidCafeFileRoot> fileRoots;

  /// `daemon.priv`: where the privileged helper lives and which operation
  /// families the daemon routes through it. Null when the configuration has no
  /// such table — which is not the same as one with every switch off.
  final MaidCafePrivSection? priv;

  /// The raw `/etc/maidcafe/config.toml` text, for patch-based updates that
  /// preserve everything the model does not parse.
  final String configText;

  /// Parsed full daemon configuration for the structured editor. Unknown keys
  /// stay in [configText] and are preserved by patch-based saves.
  final MaidCafeDaemonConfig? daemonConfig;
}

/// Reads the daemon's HTTP endpoint, API secret, and action scripts over SSH.
///
/// The daemon config is root-only (`0640 root:maidcafe`), so a plain read is
/// tried first and elevated reads fall back to [sudoPassword] when the SSH
/// user cannot open it. The `[daemon]` section (including `[[daemon.actions]]`
/// blocks) is extracted with awk, then every deployed action script is
/// appended after a marker. Script bodies are hex-encoded (`od -tx1`) so
/// arbitrary content — including a trailing newline — round-trips verbatim
/// and can never be confused with the file separators.
const _maidCafeConfigReadBody = r'''awk '
  /^\[daemon\]/{section="daemon"; next}
  /^\[\[/{if (section=="daemon" && $0=="[[daemon.actions]]") {section="actions"; next}}
  /^\[/{section=""; next}
  section!=""{print}
' /etc/maidcafe/config.toml 2>/dev/null || true
printf '\n###MAIDKIT-FULL-CONFIG###\n'
od -An -tx1 -v < /etc/maidcafe/config.toml 2>/dev/null | tr -d ' \n'
printf '\n'
printf '###MAIDKIT-ACTION-CONFIGS###\n'
ls /etc/maidcafe/actions/*.toml 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done
printf '###MAIDKIT-ALARM-CONFIGS###\n'
ls /etc/maidcafe/alarms/*.toml 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done
printf '###MAIDKIT-ACTION-SCRIPTS###\n'
ls /etc/maidcafe/actions/*.sh 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done''';

const _maidCafeFullConfigMarker = '###MAIDKIT-FULL-CONFIG###';
const _maidCafeActionConfigsMarker = '###MAIDKIT-ACTION-CONFIGS###';
const _maidCafeAlarmConfigsMarker = '###MAIDKIT-ALARM-CONFIGS###';
const _maidCafeActionScriptsMarker = '###MAIDKIT-ACTION-SCRIPTS###';

/// Splits the combined read-back payload into the `[daemon]` config section,
/// the raw full config text, the per-action `.toml` fragments and the
/// deployed action-script blob.
(
  String config,
  String fullConfig,
  Map<String, String> actionConfigs,
  Map<String, String> alarmConfigs,
  String scripts,
)
_splitMaidCafeConfigPayload(String output) {
  final fullIndex = output.indexOf(_maidCafeFullConfigMarker);
  final configsIndex = output.indexOf(_maidCafeActionConfigsMarker);
  final alarmsIndex = output.indexOf(_maidCafeAlarmConfigsMarker);
  final scriptsIndex = output.indexOf(_maidCafeActionScriptsMarker);
  String section(int markerIndex, String marker, int end) {
    if (markerIndex == -1 || end == -1 || end <= markerIndex) return '';
    return output.substring(markerIndex + marker.length + 1, end);
  }

  return (
    fullIndex == -1 ? output : output.substring(0, fullIndex),
    _hexDecode(section(fullIndex, _maidCafeFullConfigMarker, configsIndex)),
    parseMaidCafeConfigFiles(
      section(configsIndex, _maidCafeActionConfigsMarker, alarmsIndex),
      '.toml',
    ),
    parseMaidCafeConfigFiles(
      section(alarmsIndex, _maidCafeAlarmConfigsMarker, scriptsIndex),
      '.toml',
    ),
    scriptsIndex == -1
        ? ''
        : output.substring(
            scriptsIndex + _maidCafeActionScriptsMarker.length + 1,
          ),
  );
}

/// Decodes `###FILE:<name><ext>###` + hex pairs from a marker blob.
Map<String, String> parseMaidCafeConfigFiles(String blob, String extension) {
  final result = <String, String>{};
  final pattern = RegExp(
    '###FILE:([A-Za-z0-9._-]+\\$extension)###\\n([0-9a-fA-F]*)\\n',
  );
  for (final match in pattern.allMatches(blob)) {
    final fileName = match.group(1)!;
    final hex = match.group(2)!;
    if (hex.isEmpty) continue;
    result[fileName.substring(0, fileName.length - extension.length)] =
        _hexDecode(hex);
  }
  return result;
}

String _hexDecode(String hex) {
  final bytes = <int>[];
  for (var i = 0; i + 1 < hex.length; i += 2) {
    bytes.add(int.parse(hex.substring(i, i + 2), radix: 16));
  }
  return utf8.decode(bytes, allowMalformed: true);
}

/// Decodes deployed action scripts from the marker-delimited read-back blob:
/// `###FILE:<name>.sh###` followed by the body hex-encoded with `od -tx1`.
///
/// Keys are action names (file name without `.sh`); bodies are returned
/// verbatim, including any trailing newline. Public so round-trip parsing can
/// be unit-tested.
Map<String, String> parseMaidCafeActionScripts(String blob) =>
    parseMaidCafeConfigFiles(blob, '.sh');

/// Wraps a multi-line [body] for elevation as a single `sh -c` argument.
String _elevatedMaidCafeRead(String prefix, String body) =>
    "$prefix sh -c '${body.replaceAll("'", r"'\''")}'";

// The modern read path: the `mcc` CLI prints the daemon's loaded
// configuration as JSON (effective config plus the raw config file, fragments
// and deployed scripts), so MaidKit no longer parses `/etc/maidcafe/config.toml`
// itself. Older hosts without mcc keep the historical shell read as a fallback.
const _maidCafeMccInfoCommand =
    'if [ -x /usr/local/bin/mcc ]; then /usr/local/bin/mcc info --json; '
    'elif command -v mcc >/dev/null 2>&1; then mcc info --json; '
    'else exit 127; fi';

/// Parses one `mcc info --json` document into the same parts the legacy shell
/// read produced. Returns null when [output] is not a valid mcc document (for
/// example the binary is missing on an older host) so the caller can fall
/// back to the shell read.
({
  String config,
  String fullConfig,
  Map<String, String> actionConfigs,
  Map<String, String> alarmConfigs,
  Map<String, String> scripts,
})?
parseMaidCafeMccInfo(String output) {
  final start = output.indexOf('{');
  final end = output.lastIndexOf('}');
  if (start < 0 || end <= start) return null;
  Object? decoded;
  try {
    decoded = jsonDecode(output.substring(start, end + 1));
  } catch (_) {
    return null;
  }
  if (decoded is! Map) return null;
  if (decoded['ok'] != true) return null;
  if (!decoded.containsKey('configText') ||
      !decoded.containsKey('daemonSection')) {
    return null;
  }
  Map<String, String> stringMap(Object? raw) {
    if (raw is! Map) return <String, String>{};
    return {
      for (final entry in raw.entries)
        if (entry.value != null) entry.key.toString(): entry.value.toString(),
    };
  }

  return (
    config: decoded['daemonSection']?.toString() ?? '',
    fullConfig: decoded['configText']?.toString() ?? '',
    actionConfigs: stringMap(decoded['actionConfigs']),
    alarmConfigs: stringMap(decoded['alarmConfigs']),
    scripts: stringMap(decoded['scripts']),
  );
}

MaidCafeDaemonAccess _maidCafeAccessFromParts({
  required Server server,
  required String config,
  required String fullConfig,
  required Map<String, String> actionConfigs,
  required Map<String, String> alarmConfigs,
  required Map<String, String> scripts,
}) {
  // Fragments are the current source of truth; legacy inline [[daemon.actions]]
  // blocks (pre-fragment installs) are kept for migration and overridden by
  // name when a fragment exists.
  final inline = {
    for (final action in parseMaidCafeActionDefinitions(config))
      action.name: action,
  };
  final actions = <MaidCafeActionDefinition>[
    for (final entry in actionConfigs.entries)
      _mergeAction(
        parseMaidCafeActionFragment(entry.value),
        entry.key,
        scripts,
      ),
    for (final entry in inline.entries)
      if (!actionConfigs.containsKey(entry.key))
        _mergeAction(entry.value, entry.key, scripts),
  ];
  final listen = _configValue(config, 'listen');
  final listenUri = listen == null ? null : Uri.tryParse('http://$listen');
  final terminal = parseMaidCafeTerminalConfig(fullConfig);
  // What the daemon's own configuration says. When the app's connection is
  // refused with "the terminal is off" while the editor shows it on, this line
  // and the daemon's log are the two halves of the answer.
  maidCafeLog(
    'read the daemon configuration for "${server.name}": '
    'transport=${_configValue(config, "transport")} '
    'listen=${_configValue(config, "listen")}, '
    'terminal.enabled=${terminal.enabled}, '
    'terminal.relay.enabled=${terminal.relayEnabled}, '
    'terminal.shells=${terminal.shells}, '
    'terminal.allowedOrigins=${terminal.allowedOrigins}, '
    'terminal.users=${terminal.users}, '
    'terminal.secret=${maidCafeDescribeCredential(terminal.secret)}, '
    'metricsSecret=${maidCafeDescribeCredential(_configValue(config, "metricsSecret"))}',
  );
  return MaidCafeDaemonAccess(
    port:
        listenUri?.port != null &&
            listenUri!.port >= maidCafeMinimumPort &&
            listenUri.port <= 65535
        ? listenUri.port
        : null,
    apiSecret: _configValue(config, 'metricsSecret'),
    id: _configValue(config, 'id'),
    version: _configValue(config, 'version'),
    transport: _configValue(config, 'transport'),
    listenHost: listenUri?.host,
    cloudUrl: _configValue(config, 'cloudUrl'),
    cloudSecret: _configValue(config, 'cloudSecret'),
    metricsInterval: _configValue(config, 'metricsInterval'),
    logsInterval: _configValue(config, 'logsInterval'),
    requestTimeout: _configValue(config, 'requestTimeout'),
    scriptTimeout: _configValue(config, 'scriptTimeout'),
    slowOpTimeout: _configValue(config, 'slowOpTimeout'),
    maxBodyBytes: int.tryParse(_configValue(config, 'maxBodyBytes') ?? ''),
    maxConcurrentRuns: int.tryParse(
      _configValue(config, 'maxConcurrentRuns') ?? '',
    ),
    configText: fullConfig,
    terminalEnabled: terminal.enabled,
    terminalRelayEnabled: terminal.relayEnabled,
    terminalSecret: terminal.secret,
    terminalAllowedOrigins: terminal.allowedOrigins,
    terminalUsers: terminal.users,
    actions: actions,
    alarms: [
      for (final fragment in alarmConfigs.values)
        parseMaidCafeAlarmFragment(fragment),
    ],
    fileRoots: parseMaidCafeFileRoots(fullConfig),
    priv: parseMaidCafePrivConfig(fullConfig),
    daemonConfig: MaidCafeDaemonConfig.parse(fullConfig),
  );
}

Future<MaidCafeDaemonAccess> readMaidCafeConfig({
  required SshConnectionManager manager,
  required Server server,
  String? sudoPassword,
}) => manager.withClient(server.id, (client) async {
  Future<String> read(String command, {String? stdin}) async {
    final session = await client.execute(command);
    final stdout = utf8.decoder.bind(session.stdout).join();
    if (stdin != null) {
      session.stdin.add(utf8.encode('$stdin\n'));
      await session.stdin.close();
    }
    try {
      await session.done.timeout(const Duration(seconds: 8));
    } finally {
      session.close();
    }
    return stdout;
  }

  // Prefer the CLI's loaded-config JSON. The daemon serves its live state when
  // running; mcc falls back to loading the config file when it is stopped.
  Future<MaidCafeDaemonAccess?> viaMcc() async {
    var info = parseMaidCafeMccInfo(await read(_maidCafeMccInfoCommand));
    if (info == null && server.username != 'root') {
      final passwordless = _elevatedMaidCafeRead(
        'sudo -n',
        _maidCafeMccInfoCommand,
      );
      info = parseMaidCafeMccInfo(await read(passwordless));
      final password = sudoPassword?.trim() ?? '';
      if (info == null && password.isNotEmpty) {
        final elevated = _elevatedMaidCafeRead(
          'sudo -S -p ""',
          _maidCafeMccInfoCommand,
        );
        info = parseMaidCafeMccInfo(await read(elevated, stdin: password));
      }
    }
    if (info == null) return null;
    return _maidCafeAccessFromParts(
      server: server,
      config: info.config,
      fullConfig: info.fullConfig,
      actionConfigs: info.actionConfigs,
      alarmConfigs: info.alarmConfigs,
      scripts: info.scripts,
    );
  }

  final fromMcc = await viaMcc();
  if (fromMcc != null) return fromMcc;

  final plainRead = _maidCafeConfigReadBody;
  final passwordlessRead = _elevatedMaidCafeRead('sudo -n', plainRead);
  final passwordRead = _elevatedMaidCafeRead('sudo -S -p ""', plainRead);

  var output = await read(plainRead);
  if (server.username != 'root') {
    // The scripts section always prints its marker even when the config is
    // unreadable, so the elevation gate must test the config section alone,
    // not the combined payload.
    var configSection = _splitMaidCafeConfigPayload(output).$1;
    if (configSection.trim().isEmpty) {
      output = await read(passwordlessRead);
      configSection = _splitMaidCafeConfigPayload(output).$1;
    }
    final password = sudoPassword?.trim() ?? '';
    if (configSection.trim().isEmpty && password.isNotEmpty) {
      output = await read(passwordRead, stdin: password);
    }
  }
  final (config, fullConfig, actionConfigs, alarmConfigs, scriptsBlob) =
      _splitMaidCafeConfigPayload(output);
  final scripts = parseMaidCafeActionScripts(scriptsBlob);
  return _maidCafeAccessFromParts(
    server: server,
    config: config,
    fullConfig: fullConfig,
    actionConfigs: actionConfigs,
    alarmConfigs: alarmConfigs,
    scripts: scripts,
  );
});

/// Merges a parsed action (fragment or legacy inline block) with its deployed
/// script body.
MaidCafeActionDefinition _mergeAction(
  MaidCafeActionDefinition action,
  String name,
  Map<String, String> scripts,
) => scripts[name] == null ? action : action.copyWith(script: scripts[name]);

Future<int?> readMaidCafeListenPort({
  required SshConnectionManager manager,
  required Server server,
  String? sudoPassword,
}) async => (await readMaidCafeConfig(
  manager: manager,
  server: server,
  sudoPassword: sudoPassword,
)).port;

String? _configValue(String config, String key) {
  final pattern =
      r'''^\s*''' +
      RegExp.escape(key) +
      r'''\s*=\s*(?:"([^"]*)"|([^#\s]+))\s*$''';
  final match = RegExp(pattern, multiLine: true).firstMatch(config);
  final value = match?.group(1) ?? match?.group(2);
  return value?.trim().isEmpty ?? true ? null : value!.trim();
}

/// The daemon's terminal endpoint settings, as its configuration declares them.
///
/// Every field stays null (or empty) when the configuration does not say, so a
/// caller can tell "switched off" from "never configured".
class MaidCafeTerminalConfig {
  const MaidCafeTerminalConfig({
    this.enabled,
    this.secret,
    this.allowedOrigins = const [],
    this.relayEnabled,
    this.shells = const [],
    this.users = const [],
  });

  /// `daemon.terminal.enabled`.
  final bool? enabled;

  /// `daemon.terminal.relay.enabled`: whether this host serves sessions the
  /// cloud hands over. Independent of [enabled] — a relayed session rides the
  /// daemon's outbound socket, so the direct endpoint may stay off.
  final bool? relayEnabled;

  /// `daemon.terminal.secret`; the daemon falls back to its metrics secret.
  final String? secret;

  /// `daemon.terminal.shells`: the absolute shell paths a session may request.
  /// The daemon refuses a configuration that enables the terminal — directly or
  /// through the relay — while this list is empty.
  final List<String> shells;

  /// `daemon.terminal.allowedOrigins`: the browser origins the daemon accepts
  /// a terminal handshake from.
  final List<String> allowedOrigins;

  /// `daemon.terminal.users`: the accounts a session may request as its run-as
  /// user. Empty means the allowlist names none, so every session opens as the
  /// daemon's own account. The daemon has the last word either way.
  final List<String> users;
}

/// Reads the `daemon.terminal` section from a daemon configuration.
///
/// The daemon accepts those settings both as keys inside `[daemon.terminal]`
/// and as dotted keys (`daemon.terminal.enabled`), and the origin, shell and
/// user lists may be written across several lines, so all of those are
/// understood. Public so the parse can be unit-tested without a live daemon.
MaidCafeTerminalConfig parseMaidCafeTerminalConfig(String configText) {
  bool? enabled;
  bool? relayEnabled;
  String? secret;
  final origins = <String>[];
  final shells = <String>[];
  final users = <String>[];
  var section = '';
  String? openListKey;
  final openList = StringBuffer();

  void commit(String key, String raw) {
    switch (key) {
      case 'enabled':
      case 'enable':
        enabled ??= _parseTomlBool(raw);
      case 'secret':
        final value = _unquoteTomlValue(raw);
        if (value.isNotEmpty) secret ??= value;
      case 'allowedorigins':
      case 'allowed_origins':
      case 'origins':
        if (origins.isEmpty) origins.addAll(_parseTomlStringList(raw));
      case 'shells':
        if (shells.isEmpty) shells.addAll(_parseTomlStringList(raw));
      case 'users':
        if (users.isEmpty) users.addAll(_parseTomlStringList(raw));
    }
  }

  for (final line in const LineSplitter().convert(configText)) {
    final trimmed = line.trim();
    if (openListKey != null) {
      openList.write(' $trimmed');
      if (trimmed.contains(']')) {
        commit(openListKey, openList.toString());
        openListKey = null;
        openList.clear();
      }
      continue;
    }
    if (trimmed.isEmpty || trimmed.startsWith('#')) continue;
    if (trimmed.startsWith('[')) {
      section = trimmed;
      continue;
    }
    final separator = trimmed.indexOf('=');
    if (separator <= 0) continue;
    var key = trimmed.substring(0, separator).trim().toLowerCase();
    final inTerminal = section == '[daemon.terminal]';
    final inRelay = section == '[daemon.terminal.relay]';
    if (!inTerminal && !inRelay) {
      // Outside those tables only an explicitly qualified key counts.
      final prefix = const [
        'daemon.terminal.',
        'terminal.',
      ].where(key.startsWith).firstOrNull;
      if (prefix == null) continue;
      key = key.substring(prefix.length);
    }
    final value = trimmed.substring(separator + 1).trim();
    // The relay switch, however it is spelled: its own table, a relay.* key in
    // the terminal table, or a fully dotted key.
    if ((inRelay && (key == 'enabled' || key == 'enable')) ||
        key == 'relay.enabled' ||
        key == 'relay.enable') {
      relayEnabled ??= _parseTomlBool(value);
      continue;
    }
    // Anything else in the relay table (users, pollWait) is not parsed.
    if (inRelay) continue;
    if ((key == 'allowedorigins' ||
            key == 'allowed_origins' ||
            key == 'origins' ||
            key == 'shells' ||
            key == 'users') &&
        value.startsWith('[') &&
        !value.contains(']')) {
      openListKey = key;
      openList
        ..clear()
        ..write(value);
      continue;
    }
    commit(key, value);
  }
  return MaidCafeTerminalConfig(
    enabled: enabled,
    relayEnabled: relayEnabled,
    secret: secret,
    shells: shells,
    users: users,
    allowedOrigins: origins,
  );
}

/// Reads `daemon.terminal.enabled` from a daemon configuration, or null when
/// the configuration does not say.
bool? parseMaidCafeTerminalEnabled(String configText) =>
    parseMaidCafeTerminalConfig(configText).enabled;

bool? _parseTomlBool(String raw) =>
    switch (_unquoteTomlValue(raw).toLowerCase()) {
      'true' => true,
      'false' => false,
      _ => null,
    };

/// The value of a TOML scalar, unquoted and without a trailing comment.
String _unquoteTomlValue(String raw) {
  final trimmed = raw.trim();
  if (trimmed.length >= 2 && trimmed.startsWith('"') && trimmed.endsWith('"')) {
    return trimmed.substring(1, trimmed.length - 1);
  }
  return trimmed.split('#').first.trim();
}

/// The quoted items of a TOML string array.
List<String> _parseTomlStringList(String raw) =>
    RegExp(r'"((?:[^"\\]|\\.)*)"')
        .allMatches(raw)
        .map((match) => match.group(1)!)
        .toList();

bool _configBool(String config, String key, {bool fallback = false}) =>
    switch (_configValue(config, key)?.toLowerCase()) {
      'true' => true,
      'false' => false,
      _ => fallback,
    };

/// Parses `[[daemon.actions]]` blocks from the `[daemon]` config section
/// read back over SSH. Public so round-trip parsing can be unit-tested.
///
/// The daemon script bodies are not embedded here; callers merge them from
/// [parseMaidCafeActionScripts]. `env` arrays may span lines (hand-edited
/// configs); [parseMaidCafeTomlStringArray] handles basic strings with the
/// common escapes.
List<MaidCafeActionDefinition> parseMaidCafeActionDefinitions(String config) {
  final blocks = RegExp(
    r'\[\[daemon\.actions\]\](.*?)(?=\n\[\[daemon\.actions\]\]|$)',
    dotAll: true,
  ).allMatches(config);
  return [
    for (final block in blocks)
      if (_configValue(block.group(1)!, 'name') != null &&
          _configValue(block.group(1)!, 'command') != null)
        _actionFromBlock(block.group(1)!),
  ];
}

/// Parses one flat `<slug>.toml` action fragment (the same shape as an entry
/// of `[[daemon.actions]]` without the table header).
MaidCafeActionDefinition parseMaidCafeActionFragment(String fragment) =>
    _actionFromBlock(fragment);

/// Parses one flat `<kind>.toml` alarm fragment (the same shape as an entry
/// of `[[daemon.alarms]]` without the table header). Public so round-trip
/// parsing can be unit-tested.
MaidCafeAlarmDefinition parseMaidCafeAlarmFragment(String fragment) =>
    MaidCafeAlarmDefinition(
      kind: _configValue(fragment, 'kind') ?? '',
      threshold:
          double.tryParse(_configValue(fragment, 'threshold') ?? '') ?? 0,
      target: _configValue(fragment, 'target') ?? '',
      enabled: _configBool(fragment, 'enabled', fallback: true),
      cooldownSeconds:
          int.tryParse(_configValue(fragment, 'cooldownSeconds') ?? '') ?? 300,
    );

MaidCafeActionDefinition _actionFromBlock(String block) =>
    MaidCafeActionDefinition(
      name: _configValue(block, 'name')!,
      script: '',
      enabled: _configBool(block, 'enabled', fallback: true),
      notifyOnSuccess: _configBool(block, 'notifyOnSuccess'),
      notifyOnFailure: _configBool(block, 'notifyOnFailure'),
      displayName: _configValue(block, 'displayName'),
      workingDirectory: _configValue(block, 'cwd'),
      user: _configValue(block, 'user'),
      scriptTimeout: _configValue(block, 'timeout'),
      environment: {
        for (final entry in _configList(block, 'env'))
          if (entry.contains('='))
            entry.substring(0, entry.indexOf('=')): entry.substring(
              entry.indexOf('=') + 1,
            ),
      },
    );

List<String> _configList(String config, String key) {
  final match = RegExp(
    r'''^\s*''' + RegExp.escape(key) + r'''\s*=\s*\[(.*?)\]''',
    multiLine: true,
    dotAll: true,
  ).firstMatch(config);
  if (match == null) return const [];
  return parseMaidCafeTomlStringArray(match.group(1)!);
}

/// Parses a TOML array of basic strings (single- or multi-line) into its
/// values, honoring `\"`, `\\`, `\n`, `\t` and `\r` escapes. Values are
/// trimmed; empty entries are dropped.
List<String> parseMaidCafeTomlStringArray(String raw) {
  final result = <String>[];
  final buffer = StringBuffer();
  var inString = false;
  var escaped = false;
  for (final rune in raw.runes) {
    final char = String.fromCharCode(rune);
    if (escaped) {
      buffer.write(switch (char) {
        'n' => '\n',
        't' => '\t',
        'r' => '\r',
        '"' => '"',
        r'\' => r'\',
        _ => char,
      });
      escaped = false;
      continue;
    }
    if (char == r'\') {
      escaped = true;
      continue;
    }
    if (char == '"') {
      inString = !inString;
      continue;
    }
    if (inString) {
      buffer.write(char);
      continue;
    }
    if (char == ',') {
      result.add(buffer.toString().trim());
      buffer.clear();
    }
  }
  if (buffer.isNotEmpty) result.add(buffer.toString().trim());
  return result.where((value) => value.isNotEmpty).toList();
}

/// HTTP client for the systemd-managed MaidCafe daemon.
///
/// The daemon's plaintext HTTP endpoint is never contacted directly: every
/// session goes through a short-lived SSH local TCP forward so requests only
/// travel inside the encrypted SSH channel (or a Tailscale / MaidKit cloud
/// relay path set up by the caller).
bool _acceptHttpStatus(int? status) =>
    status != null && status >= 200 && status < 400;

/// The body of a `/api/v1/packages/<verb>` request.
///
/// `install` and `remove` name a package; `refresh` and `upgrade` do not, and
/// the daemon refuses a body that names one anyway — so the name is only ever
/// sent for the two verbs that take it, and an empty name is left out rather
/// than sent as an empty string. A name that is not sent is the daemon's own
/// 400 to raise, not this builder's to guess around.
Map<String, dynamic> maidCafePackageActionBody(String verb, {String? name}) {
  if (verb != 'install' && verb != 'remove') return const {};
  final trimmed = name?.trim() ?? '';
  return trimmed.isEmpty ? const {} : {'name': trimmed};
}

/// The body of a `/api/v1/firewall/<verb>` request.
///
/// `enable` and `disable` take no rule at all. The rest take the rule's port,
/// protocol and source, each omitted when empty (empty means "any" to the
/// daemon); `delete` additionally names the action the deleted rule had, since
/// a firewall identifies a rule by its full text. Empty fields are omitted
/// rather than sent blank, so the daemon's grammar sees only what was meant.
Map<String, dynamic> maidCafeFirewallActionBody(
  String verb, {
  String? ruleAction,
  String? port,
  String? protocol,
  String? source,
}) {
  if (verb == 'enable' || verb == 'disable') return const {};
  String? clean(String? value) {
    final trimmed = value?.trim() ?? '';
    return trimmed.isEmpty ? null : trimmed;
  }

  return {
    'port': ?clean(port),
    'protocol': ?clean(protocol),
    'source': ?clean(source),
    if (verb == 'delete') 'rule_action': ?clean(ruleAction),
  };
}

/// How a daemon session talked to the daemon: the API it settled on (gRPC
/// when the probe succeeded, the HTTP API otherwise) and whether an SSH port
/// forward carried it.
enum MaidCafeTransport { https, httpsOverSsh, grpc, grpcOverSsh }

class MaidCafeStreamSession {
  MaidCafeStreamSession._(
    this._manager,
    this._forward,
    this._dio,
    this._apiSecret,
    this._baseUrl, {
    String? terminalSecret,
    String? agentSecret,
    String? filesSecret,
  }) : _terminalSecret = _nonEmptySecret(terminalSecret),
       _agentSecret = _nonEmptySecret(agentSecret),
       _filesSecret = _nonEmptySecret(filesSecret);

  static const _remoteHost = '127.0.0.1';

  static String? _nonEmptySecret(String? value) {
    final trimmed = value?.trim();
    return trimmed == null || trimmed.isEmpty ? null : trimmed;
  }

  final SshConnectionManager _manager;
  final ActivePortForward? _forward;
  final Dio _dio;
  final String? _apiSecret;
  final String? _terminalSecret;
  final String? _agentSecret;
  final String? _filesSecret;
  final String _baseUrl;
  var _closed = false;
  String? _version;
  MaidCafeGrpcTransport? _grpc;
  var _grpcProbed = false;
  http.Client? _streamClient;
  final Set<StreamSubscription<Object?>> _activeStreamSubscriptions = {};
  final Set<StreamController<MaidCafeStreamEvent>> _streamControllers = {};

  String? get apiSecret => _apiSecret;

  /// Whether this session negotiated the daemon's gRPC API and is sending
  /// HTTP-equivalent calls over it instead of the JSON HTTP path.
  bool get usesGrpc => _grpc != null;

  /// Bearer secret for `/api/v1/agent/*`: matches the daemon's own precedence
  /// (`[daemon.agent] secret`, then `[daemon.terminal] secret`, then
  /// `metricsSecret`).
  String? get agentSecret => _agentSecret ?? _terminalSecret ?? _apiSecret;

  /// Bearer/HMAC secret for `/api/v1/files/*`: prefers `[daemon.files] secret`
  /// when configured on the daemon, falling back to [apiSecret].
  String? get filesSecret => _filesSecret ?? _apiSecret;

  /// The address this session speaks to: the stored endpoint, or the local
  /// port an SSH forward bound. Recorded so a read can name the route that
  /// answered it.
  String get baseUrl => _baseUrl;

  /// Whether [close] has been called; a closed session cannot be reused.
  bool get isClosed => _closed;

  /// Opens a session straight at [baseUrl], with no SSH and no port forward.
  ///
  /// This is the route an override endpoint serves: a daemon published through
  /// an HTTPS reverse proxy is reachable on its own, so a client that cannot
  /// open an SSH channel — a browser build, above all — still gets the daemon's
  /// metrics, log stream and config API. The caller owns the health check, so a
  /// wrong address surfaces as a failed open rather than a silent session.
  static Future<MaidCafeStreamSession> openAt({
    required SshConnectionManager manager,
    required String baseUrl,
    String? apiSecret,
    String? terminalSecret,
    String? agentSecret,
    String? filesSecret,
  }) async {
    final connection = MaidCafeStreamSession._(
      manager,
      null,
      _newDio(baseUrl, apiSecret),
      apiSecret,
      baseUrl,
      terminalSecret: terminalSecret,
      agentSecret: agentSecret,
      filesSecret: filesSecret,
    );
    try {
      await connection.health();
      return connection;
    } catch (_) {
      await connection.close();
      rethrow;
    }
  }

  /// Opens a session through a local SSH forward to [port] on the server's own
  /// loopback, with no config read and no endpoint override attempt.
  ///
  /// [open] decides which route to take, and deciding costs an SSH command to
  /// read the daemon's configuration. A caller that already knows the port and
  /// the credential — the statistics collector, which read them once — pays
  /// nothing for that decision here.
  static Future<MaidCafeStreamSession> openThroughForward({
    required SshConnectionManager manager,
    required Server server,
    required int port,
    String? apiSecret,
    String? terminalSecret,
    String? agentSecret,
    String? filesSecret,
  }) => _openWithSecret(
    manager,
    server,
    port,
    apiSecret,
    terminalSecret: terminalSecret,
    agentSecret: agentSecret,
    filesSecret: filesSecret,
  );

  static Future<MaidCafeStreamSession> open({
    required SshConnectionManager manager,
    required Server server,
    int? port,
    String? apiSecret,
    String? sudoPassword,
  }) async {
    // A directly dialable endpoint is tried first: it is the address the user
    // chose for this server (or the loopback daemon of a maidcafe row), and it
    // is the only route that works without SSH.
    final override = server.maidCafeDirectEndpoint;
    // Every fact the decision is made from, on one line: "an SSH forward was
    // opened although the daemon is published" is only answerable with these.
    maidCafeLog(
      'routing daemon data for "${server.name}": '
      'stored=${server.maidCafeTerminalUrl ?? 'none'} '
      'browserView=${server.maidCafeBrowserTerminalUrl ?? 'none'} '
      'override=${override ?? 'none'} '
      'ssh=${manager.clientFor(server.id) == null ? 'none' : 'available'}',
    );
    Object? overrideError;
    if (override != null) {
      String? overrideTerminalSecret;
      String? overrideAgentSecret;
      String? overrideFilesSecret;
      if (manager.clientFor(server.id) != null) {
        try {
          final access = await readMaidCafeConfig(
            manager: manager,
            server: server,
            sudoPassword: sudoPassword,
          );
          overrideTerminalSecret = _nonEmptySecret(access.terminalSecret);
          overrideAgentSecret = _nonEmptySecret(
            access.daemonConfig?.agent.secret,
          );
          overrideFilesSecret = _nonEmptySecret(
            access.daemonConfig?.files.secret,
          );
        } catch (_) {
          // Best-effort: direct endpoint still works with apiSecret when
          // module-specific secrets are unset or SSH config read fails.
        }
      }
      try {
        final session = await openAt(
          manager: manager,
          baseUrl: override,
          apiSecret: apiSecret,
          terminalSecret: overrideTerminalSecret,
          agentSecret: overrideAgentSecret,
          filesSecret: overrideFilesSecret,
        );
        maidCafeLog(
          'dialed $override for "${server.name}"; no port forward was opened',
        );
        return session;
      } catch (error) {
        overrideError = error;
        // A silent fallback hides the reason a configured HTTPS endpoint is
        // not the route that was taken (an untrusted certificate, a wrong
        // address, a proxy that does not answer).
        maidCafeLog(
          'the endpoint $override did not answer for "${server.name}"; '
          'falling back to the SSH forward',
          error: error,
        );
      }
    }
    if (manager.clientFor(server.id) == null) {
      // No SSH session to fall back on, so the override was the only route.
      if (overrideError != null) {
        Error.throwWithStackTrace(overrideError, StackTrace.current);
      }
      throw StateError(
        'This server has no reachable MaidCafe endpoint and no SSH session to '
        'forward through.',
      );
    }
    maidCafeLog(
      'no direct daemon address for "${server.name}"; opening an SSH port '
      'forward instead',
    );
    final access = await readMaidCafeConfig(
      manager: manager,
      server: server,
      sudoPassword: sudoPassword,
    );
    final resolvedPort = port ?? access.port ?? maidCafeDefaultPort;
    final primarySecret = apiSecret ?? access.apiSecret;
    final configSecret = access.apiSecret;
    final terminalSecret = _nonEmptySecret(access.terminalSecret);
    final agentSecret = _nonEmptySecret(access.daemonConfig?.agent.secret);
    final filesSecret = _nonEmptySecret(access.daemonConfig?.files.secret);
    try {
      return await _openWithSecret(
        manager,
        server,
        resolvedPort,
        primarySecret,
        terminalSecret: terminalSecret,
        agentSecret: agentSecret,
        filesSecret: filesSecret,
      );
    } on MaidCafeUnauthorizedException {
      if (configSecret == null || configSecret == primarySecret) {
        rethrow;
      }
      // The stored secret is stale; the daemon accepts the one from its own
      // config file, so retry with that. The caller persists the winner.
      return await _openWithSecret(
        manager,
        server,
        resolvedPort,
        configSecret,
        terminalSecret: terminalSecret,
        agentSecret: agentSecret,
        filesSecret: filesSecret,
      );
    }
  }

  static Future<MaidCafeStreamSession> _openWithSecret(
    SshConnectionManager manager,
    Server server,
    int resolvedPort,
    String? resolvedSecret, {
    String? terminalSecret,
    String? agentSecret,
    String? filesSecret,
  }) async {
    Object? lastError;
    for (var attempt = 0; attempt < 3; attempt++) {
      ActivePortForward? forward;
      MaidCafeStreamSession? connection;
      try {
        forward = await manager.startPortForward(
          server: server,
          direction: PortForwardDirection.local,
          kind: PortForwardKind.tcp,
          bindHost: '127.0.0.1',
          bindPort: 0,
          targetHost: _remoteHost,
          targetPort: resolvedPort,
          owner: PortForwardOwner.maidCafe,
        );
        final forwardUrl = 'http://${forward.bindHost}:${forward.bindPort}';
        connection = MaidCafeStreamSession._(
          manager,
          forward,
          _newDio(forwardUrl, resolvedSecret),
          resolvedSecret,
          forwardUrl,
          terminalSecret: terminalSecret,
          agentSecret: agentSecret,
          filesSecret: filesSecret,
        );
        await connection.health();
        return connection;
      } catch (error) {
        lastError = error;
        if (connection != null) {
          await connection.close();
        } else if (forward != null) {
          await manager.stopManagedPortForward(forward.id);
        }
        if (attempt < 2) {
          await Future<void>.delayed(
            Duration(milliseconds: 250 * (attempt + 1)),
          );
        }
      }
    }
    Error.throwWithStackTrace(
      lastError ?? StateError('MaidCafe connection failed.'),
      StackTrace.current,
    );
  }

  static Dio _newDio(String baseUrl, String? apiSecret) => maidKitDio(
    Dio(
      BaseOptions(
        baseUrl: baseUrl,
        headers: apiSecret == null
            ? null
            : <String, String>{'Authorization': 'Bearer $apiSecret'},
        validateStatus: _acceptHttpStatus,
        connectTimeout: const Duration(seconds: 3),
        sendTimeout: const Duration(seconds: 10),
        receiveTimeout: const Duration(seconds: 10),
      ),
    ),
  );

  String? get version => _version;

  /// Parses the daemon's unauthenticated `/health` probe, which reports the
  /// version it runs. Distinct from [healthReport], the authenticated overview
  /// of how the host is doing.
  Future<Map<String, dynamic>> health() async {
    _throwIfClosed();
    if (!_grpcProbed) {
      _grpcProbed = true;
      final uri = Uri.tryParse(_baseUrl);
      if (uri != null && uri.host.isNotEmpty) {
        final port = uri.hasPort
            ? uri.port
            : (uri.scheme == 'https' ? 443 : 80);
        final transport = await connectMaidCafeGrpc(
          host: uri.host,
          port: port,
          useTls: uri.scheme == 'https',
        );
        if (transport != null) {
          try {
            final result = await transport.health(secret: _apiSecret);
            _grpc = transport;
            final value = result['version']?.toString().trim();
            _version = value == null || value.isEmpty ? null : value;
            maidCafeLog('daemon at $_baseUrl speaks gRPC; preferring gRPC');
            return result;
          } on MaidCafeGrpcException catch (error) {
            maidCafeLog(
              'daemon at $_baseUrl has no usable gRPC endpoint '
              '(${error.message}); using HTTP',
            );
            await transport.close();
          } catch (error) {
            maidCafeLog(
              'daemon at $_baseUrl gRPC probe failed; using HTTP',
              error: error,
            );
            await transport.close();
          }
        }
      }
    }
    if (_grpc != null) {
      try {
        final result = await _grpc!.health(secret: _apiSecret);
        final value = result['version']?.toString().trim();
        _version = value == null || value.isEmpty ? null : value;
        return result;
      } on MaidCafeGrpcException {
        // Fall through to HTTP for this probe; later calls keep their path.
      }
    }
    final result = await _healthHttp();
    final value = result['version']?.toString().trim();
    _version = value == null || value.isEmpty ? null : value;
    return result;
  }

  Future<Map<String, dynamic>> _healthHttp() async {
    try {
      final response = await _dio.get<Object?>('/health');
      return _responseMap(response);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  /// The daemon's overview of host health: its weighted score over CPU,
  /// memory, swap, disk, load, process memory and webhook failures, with every
  /// dimension's value, thresholds and severity. Parse it with
  /// `parseMaidCafeHealthReport`.
  ///
  /// A daemon older than the health feature answers with no such route, which
  /// arrives as [MaidCafeRouteMissingException] rather than a failed read.
  Future<Map<String, dynamic>> healthReport() => _get('/api/v1/health');

  /// The host's background tmux sessions, for a terminal that detached from
  /// one. A daemon older than the route answers
  /// [MaidCafeRouteMissingException].
  Future<Map<String, dynamic>> terminalSessions() =>
      _get('/api/v1/terminal/sessions');

  /// Ends the tmux session [name] on the host, every process in it.
  Future<void> killTerminalSession(String name) async {
    final path = '/api/v1/terminal/sessions/${Uri.encodeComponent(name)}';
    _throwIfClosed();
    try {
      final response = await _dio.delete<Object?>(path);
      final status = response.statusCode ?? 500;
      if (status >= 400) {
        final data = response.data;
        final message = data is Map ? data['error']?.toString() : null;
        throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
      }
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (_isMaidCafeMissingRoute(error)) {
        throw MaidCafeRouteMissingException(path);
      }
      throw StateError(_dioError(error));
    }
  }

  Future<Map<String, dynamic>> metrics() => _get('/api/v1/metrics');

  /// One-shot container list from the daemon (same payload as the `containers`
  /// SSE event). Use for first paint; the stream keeps it fresh afterwards.
  Future<Map<String, dynamic>> containers() => _get('/api/v1/containers');

  /// One-shot image list from the daemon (same payload as the `images`
  /// SSE event).
  Future<Map<String, dynamic>> images() => _get('/api/v1/images');

  /// One container's inspect payload: what it was created from — image,
  /// command, environment, mounts, ports, networks, labels, restart policy.
  ///
  /// The daemon resolves [id] the same way its list names a container (exact
  /// id, exact name, or id prefix) and answers with the runtime's own object
  /// under `inspect`. Parse it with `ContainerInspectDetail.fromInspectJson`.
  ///
  /// A daemon older than the detail reads answers with no such route, which
  /// arrives as [MaidCafeRouteMissingException]; an unknown container is a
  /// `StateError` carrying the daemon's "no such container".
  Future<Map<String, dynamic>> containerInspect(String id) =>
      _get('/api/v1/containers/${Uri.encodeComponent(id)}/inspect');

  /// One container's current resource usage, normalized across runtimes.
  /// Parse it with `ContainerStats.fromDaemonJson`.
  Future<Map<String, dynamic>> containerStats(String id) =>
      _get('/api/v1/containers/${Uri.encodeComponent(id)}/stats');

  /// One container's log tail.
  ///
  /// [source] is `captured` (the daemon's own disk-backed tail, which survives
  /// a container restart) or `runtime` (the runtime's answer, which also
  /// covers a container the daemon never tailed). [lines] is bounded by the
  /// daemon's ring; it answers 400 outside that range.
  Future<Map<String, dynamic>> containerLogs(
    String id, {
    String source = 'captured',
    int lines = 200,
  }) => _get(
    Uri(
      path: '/api/v1/containers/${Uri.encodeComponent(id)}/logs',
      queryParameters: {'source': source, 'lines': '$lines'},
    ).toString(),
  );

  /// Every update status the daemon holds, plus the cadence it refreshes them
  /// on. This reads the daemon's cache and never touches a registry, so it is
  /// cheap enough to paint badges from. Parse it with
  /// `parseContainerUpdates`.
  Future<Map<String, dynamic>> containerUpdates() => _get('/api/v1/updates');

  /// One container's update status, checked now when the daemon holds no
  /// recent answer. The daemon floors the refresh, so asking repeatedly cannot
  /// turn this into registry load. The status is nested under `container`.
  Future<Map<String, dynamic>> containerUpdateCheck(String id) =>
      _get('/api/v1/containers/${Uri.encodeComponent(id)}/update-check');

  /// One-shot top-processes snapshot (same payload as the `processes` event).
  ///
  /// [limit] caps the returned rows; `0` requests the complete process table.
  /// Daemons without the `limit` parameter ignore it and return their own
  /// configured cap.
  Future<Map<String, dynamic>> processes({int limit = 0}) => _get(
    Uri(
      path: '/api/v1/processes',
      queryParameters: {'limit': '$limit'},
    ).toString(),
  );

  /// One-shot systemd unit snapshot (same payload as the `systemd` event).
  Future<Map<String, dynamic>> systemd() => _get('/api/v1/systemd');

  /// One-shot runtime snapshot (same payload as the `runtimes` event).
  Future<Map<String, dynamic>> runtimes() => _get('/api/v1/runtimes');

  /// One-shot database health snapshot (same payload as the
  /// `databaseMetrics` event).
  Future<Map<String, dynamic>> databaseMetrics() =>
      _get('/api/v1/database-metrics');

  /// The daemon-side watched-process list.
  Future<Map<String, dynamic>> watchedProcesses() =>
      _get('/api/v1/watched-processes');

  /// Registers a watched process name on the daemon (persisted host-side).
  Future<Map<String, dynamic>> addWatchedProcess(String name) =>
      _post('/api/v1/watched-processes', body: {'name': name});

  /// Removes a watched process name from the daemon.
  Future<Map<String, dynamic>> removeWatchedProcess(String name) =>
      _delete('/api/v1/watched-processes/$name');

  /// Recorded usage samples for a watched process (daemon-side history).
  Future<Map<String, dynamic>> processHistory(String name, {int limit = 500}) =>
      _get('/api/v1/process-history?name=$name&limit=$limit');

  /// The daemon's redacted configuration (GET /api/v1/config). Restart-
  /// required settings are read-only here and secrets are redacted.
  Future<Map<String, dynamic>> config() => _get('/api/v1/config');

  /// Patches a whitelisted subset of `[daemon]` keys into the daemon's
  /// config file (persisted host-side) and hot-reloads — no restart needed.
  /// Covers e.g. `statusUploadEnabled`, `managedContainers`,
  /// `managedComposes`, `logsUploadEnabled` and the collection intervals.
  Future<Map<String, dynamic>> patchConfig(Map<String, Object?> patch) =>
      _patchSigned('/api/v1/config', body: patch);

  Future<List<Map<String, dynamic>>> metricsHistory({
    int limit = 60,
    DateTime? from,
    DateTime? to,
    DateTime? before,
  }) async {
    final query = <String, String>{'limit': '$limit'};
    if (from != null) query['from'] = from.toUtc().toIso8601String();
    if (to != null) query['to'] = to.toUtc().toIso8601String();
    if (before != null) {
      query['before'] = before.toUtc().toIso8601String();
    }
    final result = await _get(
      Uri(path: '/api/v1/metrics/history', queryParameters: query).toString(),
    );
    final metrics = result['metrics'];
    if (metrics is! List) {
      throw StateError('MaidCafe returned an invalid metrics history.');
    }
    return [
      for (final item in metrics)
        if (item is Map)
          item.map((key, value) => MapEntry(key.toString(), value)),
    ];
  }

  /// Recent execution audit entries, newest first, from the daemon's durable
  /// audit log.
  Future<List<MaidCafeAuditEntry>> audit({int limit = 50}) async {
    final result = await _get('/api/v1/audit?limit=$limit');
    final entries = result['entries'];
    if (entries is! List) {
      throw StateError('MaidCafe returned an invalid audit log.');
    }
    return [
      for (final item in entries)
        if (item is Map)
          MaidCafeAuditEntry.fromJson(
            item.map((key, value) => MapEntry(key.toString(), value)),
          ),
    ];
  }

  /// Wipes the daemon's audit log (active and rotated files).
  Future<void> clearAudit() async {
    await _delete('/api/v1/audit');
  }

  // File API. These are what make file management work without SSH: the
  // daemon serves the same operations over HTTP, confined to the roots its
  // operator declared in `daemon.files.roots`. A mutation carries the body
  // signature the daemon requires, so a credential observed in transit cannot
  // be replayed against a body it was never signed for.
  //
  // `MaidCafeRemoteFileClient` wraps this surface into the shape the file
  // manager, the editor and the file picker expect.

  Map<String, String>? _filesAuthHeaders() {
    final secret = filesSecret;
    if (secret == null || secret == _apiSecret) return null;
    return <String, String>{'Authorization': 'Bearer $secret'};
  }

  /// The file roots this daemon serves, with their privilege policy.
  Future<Map<String, dynamic>> fileRoots() =>
      _get('/api/v1/files/roots', headers: _filesAuthHeaders());

  /// Lists one directory.
  Future<Map<String, dynamic>> fileList(String path) => _get(
    _filePath('/api/v1/files/list', {'path': path}),
    headers: _filesAuthHeaders(),
  );

  /// Reads one path's attributes. [follow] resolves a symbolic link to its
  /// target; without it the link itself is described.
  Future<Map<String, dynamic>> fileStat(String path, {bool follow = true}) =>
      _get(
        _filePath('/api/v1/files/stat', {
          'path': path,
          'follow': follow ? 'true' : 'false',
        }),
        headers: _filesAuthHeaders(),
      );

  /// Reads one window of a file as raw bytes.
  Future<Uint8List> fileReadWindow(
    String path, {
    int offset = 0,
    int? limit,
  }) async {
    _throwIfClosed();
    if (_grpc != null) {
      final target = _filePath('/api/v1/files/content', {
        'path': path,
        'offset': '$offset',
        if (limit != null && limit > 0) 'limit': '$limit',
      });
      final result = await _grpcInvokeResult(
        'GET',
        target,
        headers: _filesAuthHeaders(),
      );
      final status = result.status;
      if (status == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (status >= 400) {
        final decoded = _decodeGrpcJson(result);
        throw StateError(
          decoded?['error']?.toString() ??
              'MaidCafe HTTP request failed ($status).',
        );
      }
      return result.body;
    }
    try {
      final response = await _dio.get<List<int>>(
        _filePath('/api/v1/files/content', {
          'path': path,
          'offset': '$offset',
          if (limit != null && limit > 0) 'limit': '$limit',
        }),
        options: Options(
          responseType: ResponseType.bytes,
          headers: _filesAuthHeaders(),
        ),
      );
      final data = response.data;
      return data == null ? Uint8List(0) : Uint8List.fromList(data);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  /// Replaces a file's contents with [bytes].
  ///
  /// The raw-content route takes the credential from the header only, so no
  /// body signature is needed: the route has no JSON to bind, and the daemon
  /// accepts the Bearer credential alone for it.
  Future<void> fileWriteRaw(String path, List<int> bytes) async {
    _throwIfClosed();
    if (_grpc != null) {
      final result = await _grpcInvokeResult(
        'PUT',
        _filePath('/api/v1/files/content', {'path': path}),
        rawBody: bytes is Uint8List ? bytes : Uint8List.fromList(bytes),
        contentType: 'application/octet-stream',
        headers: _filesAuthHeaders(),
      );
      final status = result.status;
      if (status == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (status >= 400) {
        final decoded = _decodeGrpcJson(result);
        throw StateError(
          decoded?['error']?.toString() ??
              'MaidCafe HTTP request failed ($status).',
        );
      }
      return;
    }
    try {
      await _dio.put<void>(
        _filePath('/api/v1/files/content', {'path': path}),
        data: bytes is Uint8List ? bytes : Uint8List.fromList(bytes),
        options: Options(
          contentType: 'application/octet-stream',
          headers: _filesAuthHeaders(),
        ),
      );
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  /// Creates one directory.
  Future<Map<String, dynamic>> fileMkdir(String path, {bool parents = false}) =>
      _postSigned(
        '/api/v1/files/mkdir',
        body: {'path': path, 'parents': parents},
        secret: filesSecret,
      );

  /// Deletes one path, or the tree beneath it when [recursive] is set.
  ///
  /// A daemon refuses a recursive delete inside a privileged root and answers
  /// `501`; that refusal travels back as the error message.
  Future<Map<String, dynamic>> fileDelete(
    String path, {
    bool recursive = false,
  }) => _postSigned(
    '/api/v1/files/delete',
    body: {'path': path, 'recursive': recursive},
    secret: filesSecret,
  );

  /// Renames a path within one root.
  Future<Map<String, dynamic>> fileMove(String from, String to) => _postSigned(
    '/api/v1/files/move',
    body: {'from': from, 'to': to},
    secret: filesSecret,
  );

  /// Copies a file or a whole tree within one root.
  Future<Map<String, dynamic>> fileCopy(
    String from,
    String to, {
    bool overwrite = false,
  }) => _postSigned(
    '/api/v1/files/copy',
    body: {'from': from, 'to': to, 'overwrite': overwrite},
    secret: filesSecret,
  );

  /// Builds a file-API request path with its query.
  static String _filePath(String path, Map<String, String> query) =>
      Uri(path: path, queryParameters: query).toString();

  /// Opens a realtime stream over the session's route.
  ///
  /// Returns a single-subscription stream of decoded frames. The request
  /// header phase is guarded by a 10s timeout; after that, connection errors
  /// and non-200 responses surface through the stream's `onError` (HTTP 401
  /// becomes [MaidCafeUnauthorizedException]). The stream ends when the
  /// session is closed.
  ///
  /// An accepted stream that later ends, or whose body breaks, means the
  /// daemon restarted or the transport died. The session retires itself in
  /// that case so the registry opens a fresh one and consumers re-subscribe
  /// instead of staying latched to a dead stream.
  ///
  /// [processesLimit] caps how many processes `processes` frames carry for
  /// this subscription; `0` requests the complete process table. Daemons
  /// without the parameter ignore it and push their configured cap.
  Stream<MaidCafeStreamEvent> openStream({
    Set<MaidCafeStreamEventType> events = maidCafeStreamAllEvents,
    int processesLimit = 0,
  }) {
    _throwIfClosed();
    if (_grpc != null) {
      return _openGrpcStream(events, processesLimit);
    }
    // The stream rides the same address as every request: the local port an
    // SSH forward bound, or the published endpoint the user configured.
    // `hello` is always sent first regardless of the filter and is not part
    // of the daemon whitelist; omitting the param entirely means "all".
    final requested = events
        .where((event) => event != MaidCafeStreamEventType.hello)
        .toList();
    final baseUrl = _baseUrl.replaceFirst(RegExp(r'/+$'), '');
    final streamUrl = '$baseUrl/api/v1/stream';
    final uri = requested.isEmpty
        ? Uri.parse(streamUrl)
        : Uri.parse(streamUrl).replace(
            queryParameters: <String, String>{
              'events': requested.map((event) => event.name).join(','),
              'processesLimit': '$processesLimit',
            },
          );
    final request = http.Request('GET', uri);
    final secret = _apiSecret;
    if (secret != null) request.headers['Authorization'] = 'Bearer $secret';
    request.headers['Accept'] = 'text/event-stream';

    final controller = StreamController<MaidCafeStreamEvent>();
    _streamControllers.add(controller);
    StreamSubscription<MaidCafeStreamEvent>? frameSubscription;
    var cancelled = false;

    void finishStream() {
      _streamControllers.remove(controller);
      if (!controller.isClosed) controller.close();
    }

    Future<void> connect() async {
      request.headers.addAll(await maidKitUserAgentHeader());
      try {
        final client = _streamClient ??= http.Client();
        // Guard only the header phase: an SSE body never completes.
        final response = await client
            .send(request)
            .timeout(const Duration(seconds: 10));
        if (response.statusCode != 200) {
          // Drain the (small) error body so the connection can be reused.
          unawaited(response.stream.drain<void>().catchError((_) {}));
          throw response.statusCode == 401
              ? const MaidCafeUnauthorizedException()
              : StateError(
                  'MaidCafe stream request failed '
                  '(${response.statusCode}).',
                );
        }
        frameSubscription = parseMaidCafeSseFrames(response.stream).listen(
          controller.add,
          onError: (Object error, StackTrace stackTrace) {
            // Closing the shared HTTP client while a response is mid-read
            // surfaces ClientException on the socket stream. During teardown
            // (session close or consumer cancel) that is expected, not an
            // error: swallow it so it never escapes as an unhandled error.
            if (cancelled) return;
            if (!_closed) unawaited(close());
            if (!controller.isClosed) controller.addError(error, stackTrace);
            finishStream();
          },
          onDone: () {
            // A 200 SSE response that ends was cut by the daemon restarting
            // or the transport dying; retire the session so the registry
            // dials a fresh one and consumers re-subscribe.
            if (!cancelled && !_closed) unawaited(close());
            finishStream();
          },
        );
        if (cancelled) {
          unawaited(frameSubscription!.cancel());
        } else {
          _activeStreamSubscriptions.add(frameSubscription!);
        }
      } catch (error, stackTrace) {
        if (!controller.isClosed) {
          controller.addError(error, stackTrace);
        }
        finishStream();
        // A status or auth refusal says nothing about the transport; anything
        // else (the socket or forward died while connecting) retires the
        // session so the next attempt gets a fresh route.
        if (!cancelled &&
            error is! StateError &&
            error is! MaidCafeUnauthorizedException) {
          unawaited(close());
        }
      }
    }

    controller.onCancel = () {
      cancelled = true;
      _streamControllers.remove(controller);
      final subscription = frameSubscription;
      if (subscription != null) {
        _activeStreamSubscriptions.remove(subscription);
        unawaited(subscription.cancel());
      }
    };

    unawaited(connect());
    return controller.stream;
  }

  Stream<MaidCafeStreamEvent> _openGrpcStream(
    Set<MaidCafeStreamEventType> events,
    int processesLimit,
  ) {
    final grpc = _grpc;
    if (grpc == null) {
      throw StateError('MaidCafe gRPC transport is not active.');
    }
    final requested = events
        .where((event) => event != MaidCafeStreamEventType.hello)
        .map((event) => event.name)
        .toList();
    final controller = StreamController<MaidCafeStreamEvent>();
    _streamControllers.add(controller);
    var cancelled = false;

    void finishStream() {
      _streamControllers.remove(controller);
      if (!controller.isClosed) controller.close();
    }

    final subscription = grpc
        .streamEvents(
          events: requested,
          processesLimit: processesLimit,
          secret: _apiSecret,
        )
        .listen(
          (frame) {
            final name = frame.event.trim();
            if (name.isEmpty || frame.data.isEmpty) return;
            try {
              final decoded = jsonDecode(utf8.decode(frame.data));
              final event = _streamEventFromPayload(name, decoded);
              if (event != null && !controller.isClosed) controller.add(event);
            } catch (_) {
              // One malformed frame never kills the stream.
            }
          },
          onError: (Object error, StackTrace stackTrace) {
            if (cancelled) return;
            final mapped = error is MaidCafeGrpcException
                ? (error.unauthenticated
                      ? const MaidCafeUnauthorizedException()
                      : StateError(error.message))
                : error;
            if (!controller.isClosed) {
              controller.addError(mapped, stackTrace);
            }
            finishStream();
            // Credential and missing-route answers come from a live daemon;
            // everything else is the connection dying, so retire the session
            // and let the registry open a fresh one next time.
            if (!_closed &&
                !(error is MaidCafeGrpcException &&
                    (error.unauthenticated || error.unimplemented))) {
              unawaited(close());
            }
          },
          onDone: () {
            // A server-streaming RPC ends only when the daemon closed it
            // (restart, transport loss) or the channel shut down.
            if (!cancelled && !_closed) unawaited(close());
            finishStream();
          },
        );
    _activeStreamSubscriptions.add(subscription);

    controller.onCancel = () {
      cancelled = true;
      _streamControllers.remove(controller);
      _activeStreamSubscriptions.remove(subscription);
      unawaited(subscription.cancel());
    };

    return controller.stream;
  }

  Future<Map<String, dynamic>> invokeAction(
    String name, {
    Object? body,
    String? invokedBy,
  }) {
    return _postSigned(
      '/api/v1/actions/${Uri.encodeComponent(name)}',
      body: body,
      invokedBy: invokedBy,
    );
  }

  /// Runs one native container operation on the daemon. [verb] is the wire
  /// verb (`start`, `stop`, `restart`, `pause`, `unpause`, `kill`, `remove`,
  /// `pull`, `update`); [force] maps to `rm -f` for remove. The daemon resolves
  /// the runtime and elevates through `sudo -n` when needed.
  ///
  /// `pull` fetches the image the container was created from without touching
  /// what is running. `update` pulls and then recreates the container, and only
  /// handles compose-managed containers: the daemon refuses any other with a
  /// `400` naming the reason, because neither runtime can replay a plain
  /// container's configuration faithfully.
  Future<MaidCafeOpResult> runContainerAction(
    String id,
    String verb, {
    bool force = false,
    String? invokedBy,
  }) async {
    final task = await startContainerAction(
      id,
      verb,
      force: force,
      invokedBy: invokedBy,
    );
    return (await followTask(task)).result;
  }

  /// Starts one native container operation and returns the task it runs as.
  ///
  /// `pull` and `update` take minutes, so the daemon answers with a task
  /// instead of holding the request; everything else finishes inside it and
  /// comes back as a task that is already done. Use [followTask] to watch one,
  /// or [runContainerAction] to wait for the outcome.
  Future<MaidCafeTask> startContainerAction(
    String id,
    String verb, {
    bool force = false,
    String? invokedBy,
  }) async {
    final result = await _postSigned(
      '/api/v1/containers/${Uri.encodeComponent(id)}/$verb',
      body: {'force': force},
      invokedBy: invokedBy,
    );
    return MaidCafeTask.parse(result);
  }

  /// Sends SIGKILL to [pid] on the daemon host. The daemon refuses pids <= 1.
  Future<MaidCafeOpResult> killProcess(int pid, {String? invokedBy}) async {
    final result = await _postSigned(
      '/api/v1/processes/$pid/kill',
      body: const {},
      invokedBy: invokedBy,
    );
    return MaidCafeOpResult.parse(result);
  }

  /// Runs one native systemd unit action on the daemon. [verb] is the wire
  /// verb (`start`, `stop`, `restart`, `reload`, `enable`, `disable`); the
  /// daemon normalizes bare names to `.service` units.
  Future<MaidCafeOpResult> runSystemdAction(
    String unit,
    String verb, {
    String? invokedBy,
  }) async {
    final result = await _postSigned(
      '/api/v1/systemd/${Uri.encodeComponent(unit)}/$verb',
      body: const {},
      invokedBy: invokedBy,
    );
    return MaidCafeOpResult.parse(result);
  }

  /// Runs one compose action on the daemon. [verb] is the wire verb (`up`,
  /// `stop`, `restart`, `pull`, `recreate`, `update`), where `update` is the
  /// stack upgrade: pull every service's image, then recreate on it.
  ///
  /// [directory] is the project's directory on the host. Send one when the
  /// caller knows it (a linked project, a path the operator chose); send none
  /// — or an empty string — and the daemon runs the project where its managed
  /// stack registry says it lives, refusing a project it does not manage.
  /// A directory sent here is validated strictly, because it comes from
  /// outside the host.
  Future<MaidCafeOpResult> runComposeAction(
    String project,
    String verb,
    String directory, {
    String? invokedBy,
  }) async {
    final task = await startComposeAction(
      project,
      verb,
      directory,
      invokedBy: invokedBy,
    );
    return (await followTask(task)).result;
  }

  /// Starts one compose action and returns the task it runs as. `pull`,
  /// `recreate` and `update` pull images and answer with a task; the rest come
  /// back as a task that has already finished.
  Future<MaidCafeTask> startComposeAction(
    String project,
    String verb,
    String directory, {
    String? invokedBy,
  }) async {
    final result = await _postSigned(
      '/api/v1/compose/${Uri.encodeComponent(project)}/$verb',
      body: {'directory': directory},
      invokedBy: invokedBy,
    );
    return MaidCafeTask.parse(result);
  }

  /// One read of a task, carrying the output written since [since] — or the
  /// daemon's retained tail when [since] is omitted.
  Future<MaidCafeTask> taskStatus(String id, {int? since}) {
    final query = since == null ? '' : '?since=$since';
    return _get('/api/v1/tasks/${Uri.encodeComponent(id)}$query')
        .then(MaidCafeTask.parse);
  }

  /// The daemon's recent tasks, newest first: how a client that lost a task's
  /// id finds a run again.
  Future<Map<String, dynamic>> tasks({int? limit}) =>
      _get(limit == null ? '/api/v1/tasks' : '/api/v1/tasks?limit=$limit');

  /// Stops a running task, leaving the run where it is. The daemon stops the
  /// command it is on: a compose recreate interrupted this way keeps what it
  /// had already recreated, which is the honest outcome of stopping it.
  Future<void> cancelTask(String id) async {
    await _postSigned(
      '/api/v1/tasks/${Uri.encodeComponent(id)}/cancel',
      body: const {},
    );
  }

  /// Follows a task until it stops, reporting what the caller should show.
  ///
  /// [onOutput] receives the run's own output as it arrives, in order and
  /// exactly once per byte. [onStage] fires with each stage label — the
  /// compact progress a list can show — when the run moves to its next step.
  /// A task that already finished (no id) is returned as it is: there is
  /// nothing to follow.
  Future<MaidCafeTask> followTask(
    MaidCafeTask task, {
    void Function(String chunk)? onOutput,
    void Function(String label)? onStage,
    Duration interval = const Duration(seconds: 1),
  }) async {
    if (task.id.isEmpty) return task;
    var current = task;
    var since = 0;
    String? stage;
    while (current.isRunning) {
      final next = current.currentStage?.label;
      if (next != null && next.isNotEmpty && next != stage) {
        stage = next;
        onStage?.call(next);
      }
      await Future<void>.delayed(interval);
      current = await taskStatus(current.id, since: since);
      if (current.output.isNotEmpty) {
        if (current.outputTruncated) {
          // The daemon retains a tail: a follower that fell behind says so
          // rather than pretending the gap was never there.
          onOutput?.call('\n[earlier output dropped by the daemon]\n');
        }
        onOutput?.call(current.output);
      }
      since = current.outputBytes;
    }
    return current;
  }

  /// The compose projects this daemon manages: what a scan assigned to it,
  /// with the containers it currently sees for each. Parse with
  /// [parseComposeStacks].
  Future<Map<String, dynamic>> composeStacks() =>
      _get('/api/v1/compose/stacks');

  /// Runs a compose scan and assigns what it finds.
  ///
  /// [path] is one starting point, [roots] several — sending both is refused,
  /// because the two answer different questions. Sending neither scans the
  /// daemon's configured roots. [depth] overrides the configured scan depth;
  /// the daemon clamps it. The request is signed: it decides which directories
  /// the daemon will run compose commands in.
  Future<Map<String, dynamic>> scanComposeStacks({
    String? path,
    List<String>? roots,
    int? depth,
  }) {
    return _postSigned(
      '/api/v1/compose/stacks/scan',
      body: {
        if (path != null && path.trim().isNotEmpty) 'path': path.trim(),
        if (roots != null && roots.isNotEmpty)
          'roots': [for (final root in roots) root.trim()],
        if (depth != null && depth > 0) 'depth': depth,
      },
    );
  }

  /// Unassigns one managed stack. The containers and files on the host are
  /// left exactly as they are.
  Future<Map<String, dynamic>> unassignComposeStack(String project) =>
      _delete('/api/v1/compose/stacks/${Uri.encodeComponent(project)}');

  /// Runs one native package operation through the daemon's helper routing.
  /// [verb] is the wire verb (`refresh`, `upgrade`, `install`, `remove`);
  /// [name] is the package for `install`/`remove` and is left out for the
  /// other two. The manager is the helper's own grant to choose, so no caller
  /// can point the root invocation at a different one.
  Future<MaidCafeOpResult> runPackageAction(
    String verb, {
    String? name,
    String? invokedBy,
  }) async {
    final result = await _postSigned(
      '/api/v1/packages/$verb',
      body: maidCafePackageActionBody(verb, name: name),
      invokedBy: invokedBy,
    );
    return MaidCafeOpResult.parse(result);
  }

  /// Runs one native firewall operation through the daemon's helper routing.
  /// [verb] is the wire verb (`enable`, `disable`, `allow`, `deny`, `delete`);
  /// [port], [protocol] and [source] describe the rule (empty means "any"),
  /// and [ruleAction] is required only for `delete`, because a firewall
  /// identifies a rule by its full text and a delete has to name the action it
  /// deletes.
  Future<MaidCafeOpResult> runFirewallAction(
    String verb, {
    String? ruleAction,
    String? port,
    String? protocol,
    String? source,
    String? invokedBy,
  }) async {
    final result = await _postSigned(
      '/api/v1/firewall/$verb',
      body: maidCafeFirewallActionBody(
        verb,
        ruleAction: ruleAction,
        port: port,
        protocol: protocol,
        source: source,
      ),
      invokedBy: invokedBy,
    );
    return MaidCafeOpResult.parse(result);
  }

  /// POSTs [path] with a body signature like [invokeAction], returning the
  /// decoded JSON response.
  Future<Map<String, dynamic>> _postSigned(
    String path, {
    Object? body,
    String? invokedBy,
    String? secret,
  }) async {
    final payload = body == null ? '' : jsonEncode(body);
    final effectiveSecret = secret ?? _apiSecret;
    if (_grpc != null) {
      return _grpcInvokeJson(
        'POST',
        path,
        body: payload,
        headers: {
          if (effectiveSecret != null && effectiveSecret != _apiSecret)
            'Authorization': 'Bearer $effectiveSecret',
          'X-MaidCafe-Invoked-By': ?invokedBy,
        },
        detectMissingRoute: true,
      );
    }
    final signature = effectiveSecret == null
        ? null
        : await maidCafeHmacSignature(effectiveSecret, utf8.encode(payload));
    return _post(
      path,
      body: payload,
      headers: {
        if (effectiveSecret != null && effectiveSecret != _apiSecret)
          'Authorization': 'Bearer $effectiveSecret',
        'X-MaidCafe-Signature': ?signature,
        'X-MaidCafe-Invoked-By': ?invokedBy,
      },
    );
  }

  /// Pushes a test notification through the cloud to Ring/Metoer, verifying
  /// the whole daemon -> cloud -> notification-feed pipeline on demand.
  ///
  /// The notification endpoint is asynchronous and may acknowledge the
  /// request with 201, 202, or 204 without a JSON body.
  Future<void> sendTestNotification() =>
      _postWithoutResponse('/api/v1/notifications/test');

  Future<void> _postWithoutResponse(String path) async {
    _throwIfClosed();
    if (_grpc != null) {
      final result = await _grpcInvokeResult('POST', path);
      final decoded = _decodeGrpcJson(result);
      final status = result.status;
      if (status == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (status < 200 || status >= 400) {
        final message = decoded?['error']?.toString();
        throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
      }
      return;
    }
    try {
      final response = await _dio.post<Object?>(
        path,
        options: Options(contentType: Headers.jsonContentType),
      );
      final status = response.statusCode ?? 500;
      if (status < 200 || status >= 400) {
        final data = response.data;
        final message = data is Map ? data['error']?.toString() : null;
        throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
      }
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (_isMaidCafeMissingRoute(error)) {
        throw MaidCafeRouteMissingException(path);
      }
      throw StateError(_dioError(error));
    }
  }

  /// Sends one HTTP-equivalent call through the daemon's gRPC gateway.
  ///
  /// [path] may carry a query string; [body] may be a pre-encoded JSON string
  /// (the signed helpers build one), another JSON-encodable value, or null.
  /// [rawBody] is used for byte payloads such as the raw file route.
  Future<MaidCafeGrpcResult> _grpcInvokeResult(
    String method,
    String path, {
    Object? body,
    Uint8List? rawBody,
    String? contentType,
    Map<String, String>? headers,
    String? secret,
  }) async {
    final grpc = _grpc;
    if (grpc == null) {
      throw StateError('gRPC transport is not active for this session.');
    }
    var rawPath = path;
    Map<String, String>? query;
    final queryIndex = path.indexOf('?');
    if (queryIndex >= 0) {
      rawPath = path.substring(0, queryIndex);
      final rawQuery = path.substring(queryIndex + 1);
      if (rawQuery.isNotEmpty) {
        query = Uri.splitQueryString(rawQuery);
      }
    }
    var effectiveSecret = secret ?? _apiSecret;
    var effectiveContentType = contentType;
    final cleanHeaders = <String, String>{};
    headers?.forEach((key, value) {
      final lower = key.toLowerCase();
      if (lower == 'authorization') {
        if (value.length > 7 &&
            value.substring(0, 7).toLowerCase() == 'bearer ') {
          final token = value.substring(7).trim();
          if (token.isNotEmpty) effectiveSecret = token;
        }
        return;
      }
      if (lower == 'content-type') {
        effectiveContentType ??= value;
        return;
      }
      // The daemon signs gRPC bodies itself (the bearer authenticates the
      // frame); a client-side HMAC keyed by a module secret would not match.
      if (lower == 'x-maidcafe-signature') return;
      cleanHeaders[key] = value;
    });
    Uint8List? bodyBytes;
    if (rawBody != null) {
      bodyBytes = rawBody;
      effectiveContentType ??= 'application/octet-stream';
    } else if (body != null) {
      if (body is String) {
        bodyBytes = Uint8List.fromList(utf8.encode(body));
      } else if (body is List<int>) {
        bodyBytes = Uint8List.fromList(body);
      } else {
        bodyBytes = Uint8List.fromList(utf8.encode(jsonEncode(body)));
      }
      effectiveContentType ??= 'application/json';
    }
    MaidCafeGrpcResult result;
    try {
      result = await grpc.invoke(
        method: method,
        path: rawPath,
        query: query == null || query.isEmpty ? null : query,
        body: bodyBytes,
        contentType: effectiveContentType,
        headers: cleanHeaders.isEmpty ? null : cleanHeaders,
        secret: effectiveSecret,
      );
    } on MaidCafeGrpcException catch (error) {
      if (error.unauthenticated) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(error.message);
    }
    return result;
  }

  Map<String, dynamic>? _decodeGrpcJson(MaidCafeGrpcResult result) {
    if (result.body.isEmpty) return null;
    try {
      final decoded = jsonDecode(utf8.decode(result.body));
      if (decoded is Map) {
        return decoded.map((key, value) => MapEntry(key.toString(), value));
      }
    } catch (_) {}
    return null;
  }

  Future<Map<String, dynamic>> _grpcInvokeJson(
    String method,
    String path, {
    Object? body,
    Uint8List? rawBody,
    String? contentType,
    Map<String, String>? headers,
    String? secret,
    bool detectMissingRoute = false,
  }) async {
    final result = await _grpcInvokeResult(
      method,
      path,
      body: body,
      rawBody: rawBody,
      contentType: contentType,
      headers: headers,
      secret: secret,
    );
    final decoded = _decodeGrpcJson(result);
    final status = result.status;
    if (status == 401) {
      throw const MaidCafeUnauthorizedException();
    }
    if (status == 404 &&
        detectMissingRoute &&
        (decoded == null || decoded['error'] == null)) {
      throw MaidCafeRouteMissingException(path);
    }
    if (status >= 400) {
      final message = decoded?['error']?.toString();
      throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
    }
    if (decoded == null) {
      throw StateError('MaidCafe returned an invalid response.');
    }
    return decoded;
  }

  /// Invokes one HTTP-equivalent route over gRPC. Used by other daemon clients
  /// (the agent client) that ride this session's negotiated transport.
  Future<Map<String, dynamic>> grpcInvokeJson(
    String method,
    String path, {
    Object? body,
    Map<String, String>? headers,
    String? secret,
    bool detectMissingRoute = false,
  }) {
    _throwIfClosed();
    if (_grpc == null) {
      throw StateError('gRPC transport is not active for this session.');
    }
    return _grpcInvokeJson(
      method,
      path,
      body: body,
      headers: headers,
      secret: secret,
      detectMissingRoute: detectMissingRoute,
    );
  }

  /// Streams agent session events over the daemon's gRPC stream when active.
  Stream<MaidCafeGrpcEvent> grpcAgentEventsStream(String id, {int since = 0}) {
    _throwIfClosed();
    final grpc = _grpc;
    if (grpc == null) {
      throw StateError('gRPC transport is not active for this session.');
    }
    return grpc.agentEventsStream(id: id, since: since, secret: agentSecret);
  }

  Future<Map<String, dynamic>> _get(
    String path, {
    Map<String, String>? headers,
  }) async {
    _throwIfClosed();
    if (_grpc != null) {
      return _grpcInvokeJson(
        'GET',
        path,
        headers: headers,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.get<Object?>(
        path,
        options: headers == null ? null : Options(headers: headers),
      );
      return _responseMap(response);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (_isMaidCafeMissingRoute(error)) {
        throw MaidCafeRouteMissingException(path);
      }
      throw StateError(_dioError(error));
    }
  }

  Future<Map<String, dynamic>> _post(
    String path, {
    Object? body,
    Map<String, String>? headers,
  }) async {
    _throwIfClosed();
    if (_grpc != null) {
      return _grpcInvokeJson(
        'POST',
        path,
        body: body,
        headers: headers,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.post<Object?>(
        path,
        data: body,
        options: Options(
          headers: headers,
          contentType: Headers.jsonContentType,
        ),
      );
      return _responseMap(response);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      if (_isMaidCafeMissingRoute(error)) {
        throw MaidCafeRouteMissingException(path);
      }
      throw StateError(_dioError(error));
    }
  }

  /// PATCH mirrors [_post] for endpoints registered with PATCH only (the
  /// config API); Gin answers a wrong-method request with 404.
  Future<Map<String, dynamic>> _patch(
    String path, {
    Object? body,
    Map<String, String>? headers,
  }) async {
    _throwIfClosed();
    if (_grpc != null) {
      return _grpcInvokeJson('PATCH', path, body: body, headers: headers);
    }
    try {
      final response = await _dio.patch<Object?>(
        path,
        data: body,
        options: Options(
          headers: headers,
          contentType: Headers.jsonContentType,
        ),
      );
      return _responseMap(response);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  /// Signed PATCH — same HMAC-over-body scheme as [_postSigned].
  Future<Map<String, dynamic>> _patchSigned(String path, {Object? body}) async {
    final payload = body == null ? '' : jsonEncode(body);
    if (_grpc != null) {
      return _grpcInvokeJson('PATCH', path, body: payload);
    }
    final secret = _apiSecret;
    final signature = secret == null
        ? null
        : await maidCafeHmacSignature(secret, utf8.encode(payload));
    return _patch(
      path,
      body: payload,
      headers: {'X-MaidCafe-Signature': ?signature},
    );
  }

  Future<Map<String, dynamic>> _delete(String path) async {
    _throwIfClosed();
    if (_grpc != null) {
      return _grpcInvokeJson('DELETE', path);
    }
    try {
      final response = await _dio.delete<Object?>(path);
      return _responseMap(response);
    } on DioException catch (error) {
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  Map<String, dynamic> _responseMap(Response<Object?> response) {
    final status = response.statusCode ?? 500;
    final data = response.data;
    if (status >= 400) {
      final message = data is Map ? data['error']?.toString() : null;
      throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
    }
    if (data is! Map) {
      throw StateError('MaidCafe returned an invalid response.');
    }
    return data.map((key, value) => MapEntry(key.toString(), value));
  }

  String _dioError(DioException error) {
    final data = error.response?.data;
    if (data is Map && data['error'] != null) {
      return data['error'].toString();
    }
    return error.message ?? 'MaidCafe HTTP request failed.';
  }

  void _throwIfClosed() {
    if (_closed) throw StateError('MaidCafe session is closed.');
  }

  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    final subscriptions = _activeStreamSubscriptions.toList();
    _activeStreamSubscriptions.clear();
    for (final subscription in subscriptions) {
      await subscription.cancel();
    }
    final controllers = _streamControllers.toList();
    _streamControllers.clear();
    for (final controller in controllers) {
      if (!controller.isClosed) unawaited(controller.close());
    }
    final streamClient = _streamClient;
    _streamClient = null;
    if (streamClient != null) {
      // Let the cancelled SSE subscriptions detach from their sockets before
      // the shared client destroys them; the swallow above covers any error
      // that still lands mid-read.
      await Future<void>.delayed(Duration.zero);
      streamClient.close();
    }
    _dio.close(force: true);
    final grpc = _grpc;
    _grpc = null;
    if (grpc != null) {
      await grpc.close();
    }
    final forward = _forward;
    if (forward != null) {
      await _manager.stopManagedPortForward(forward.id);
    }
  }
}
