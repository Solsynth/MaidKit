import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/maidcafe_session_registry.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_repository.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';

import 'maidagent_agents.dart';
import 'maidagent_capabilities.dart';
import 'maidagent_daemon.dart';
import 'maidagent_local_daemon.dart';
import 'maidagent_models.dart';
import 'maidagent_protocol.dart';
import 'maidagent_runner.dart';

/// Raised when a host has no route this build can use for an agent operation.
class MaidAgentUnavailableException implements Exception {
  const MaidAgentUnavailableException(this.message);
  final String message;

  @override
  String toString() => message;
}

const _psMarker = '__MAIDAGENT_PS__';

const _allowedKeys = {
  'Enter',
  'Escape',
  'Tab',
  'BTab',
  'Space',
  'BSpace',
  'C-c',
  'C-d',
  'C-z',
  'C-l',
  'C-a',
  'C-e',
  'C-u',
  'Up',
  'Down',
  'Left',
  'Right',
  'PageUp',
  'PageDown',
  'Home',
  'End',
};

const _envStartMarker = '__MAIDAGENT_ENV_START__';
const _envEndMarker = '__MAIDAGENT_ENV_END__';

/// Shell command that dumps the user's real configured login/interactive shell
/// environment between markers so banners or MOTD output are ignored.
const _readHostEnvShellCommand =
    '_sh="\${SHELL:-/bin/sh}"; '
    '_dump=\'printf "$_envStartMarker\\n"; env; printf "$_envEndMarker\\n"\'; '
    '_out=\$("\$_sh" -ilc "\$_dump" </dev/null 2>/dev/null || true); '
    'case "\$_out" in *"$_envStartMarker"*) printf "%s\\n" "\$_out" ;; '
    '*) "\$_sh" -lc "\$_dump" </dev/null 2>/dev/null || '
    '{ printf "$_envStartMarker\\n"; env; printf "$_envEndMarker\\n"; } ;; esac';

/// Parses `KEY=VALUE` lines between [_envStartMarker] and [_envEndMarker].
Map<String, String> parseHostEnvOutput(String stdout) {
  final startIdx = stdout.lastIndexOf(_envStartMarker);
  if (startIdx < 0) return const {};
  final bodyStart = startIdx + _envStartMarker.length;
  final endIdx = stdout.indexOf(_envEndMarker, bodyStart);
  final body = endIdx < 0
      ? stdout.substring(bodyStart)
      : stdout.substring(bodyStart, endIdx);
  final env = <String, String>{};
  for (final line in const LineSplitter().convert(body)) {
    final eq = line.indexOf('=');
    if (eq <= 0) continue;
    final key = line.substring(0, eq).trim();
    if (key.isEmpty || key.contains(' ')) continue;
    env[key] = line.substring(eq + 1);
  }
  return env;
}

String _exportPathPrefix(Map<String, String> hostEnv) {
  final path = hostEnv['PATH'];
  if (path == null || path.isEmpty) return '';
  return 'export PATH=${_shellQuote(path)}; ';
}

String _shellQuote(String value) => "'${value.replaceAll("'", "'\"'\"'")}'";

String _randomToken() {
  final random = Random.secure();
  return List.generate(
    4,
    (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ).join();
}

/// Discovers coding-agent sessions and drives them across this device, SSH and
/// the MaidCafe daemon's `maidagent` module.
class MaidAgentService {
  MaidAgentService({
    required this.manager,
    required this.repository,
    required this.registry,
    MaidAgentLocalDaemonStore? localDaemonStore,
  }) : localDaemonStore = localDaemonStore ?? MaidAgentLocalDaemonStore();

  final SshConnectionManager manager;
  final ServerRepository repository;
  final MaidCafeSessionRegistry registry;
  final MaidAgentLocalDaemonStore localDaemonStore;

  final Map<int, Server> _retained = {};
  final Map<int, (MaidCafeStreamSession, MaidAgentDaemonClient)> _clients = {};
  MaidAgentLocalDaemonConfig? _localDaemonConfig;
  MaidCafeStreamSession? _localDaemonSession;
  MaidAgentDaemonClient? _localDaemonClient;
  String? _localDaemonClientKey;
  String? _lastLocalDaemonError;
  final Map<String, MaidAgentCapabilities> _capabilitiesCache = {};
  final Map<String, Future<MaidAgentCapabilities>> _inFlightProbes = {};
  final Map<String, Map<String, String>> _hostEnvCache = {};
  final MaidAgentStructuredRuntime structuredRuntime =
      MaidAgentStructuredRuntime();

  /// Loads the local MaidCafe daemon settings, auto-discovering a local
  /// MaidCafe config file when the user has not saved one in Settings.
  Future<MaidAgentLocalDaemonConfig> loadLocalDaemonConfig({
    bool refresh = false,
  }) async {
    if (!refresh && _localDaemonConfig != null) return _localDaemonConfig!;
    final config = await localDaemonStore.load();
    _localDaemonConfig = config;
    return config;
  }

  /// Saves local daemon settings and drops any cached session/probes so the
  /// next operation uses the new endpoint and credential immediately.
  Future<MaidAgentLocalDaemonConfig> saveLocalDaemonConfig({
    required String url,
    String? secret,
  }) async {
    final normalizedUrl = normalizeMaidAgentLocalDaemonUrl(url);
    final cleanedSecret = secret?.trim();
    final next = MaidAgentLocalDaemonConfig(
      url: normalizedUrl,
      secret: cleanedSecret == null || cleanedSecret.isEmpty
          ? null
          : cleanedSecret,
    );
    await localDaemonStore.save(next);
    _localDaemonConfig = next;
    _resetLocalDaemonConnection();
    return next;
  }

  void _resetLocalDaemonConnection() {
    _closeLocalDaemon();
    _lastLocalDaemonError = null;
    _capabilitiesCache.removeWhere((key, _) => key.startsWith('local:'));
    _inFlightProbes.removeWhere((key, _) => key.startsWith('local:'));
  }

  void _closeLocalDaemon() {
    _localDaemonClient = null;
    _localDaemonClientKey = null;
    final session = _localDaemonSession;
    _localDaemonSession = null;
    if (session != null && !session.isClosed) {
      unawaited(session.close());
    }
  }

  Future<MaidAgentDaemonClient?> _ensureLocalDaemonClient() async {
    final config = await loadLocalDaemonConfig();
    if (config.url.trim().isEmpty) return null;
    final key = '${config.url}|${config.secret ?? ''}';
    final cached = _localDaemonClient;
    final cachedSession = _localDaemonSession;
    if (cached != null &&
        _localDaemonClientKey == key &&
        cachedSession != null &&
        !cachedSession.isClosed) {
      return cached;
    }
    _closeLocalDaemon();
    MaidCafeStreamSession? session;
    try {
      session = await MaidCafeStreamSession.openAt(
        manager: manager,
        baseUrl: config.url,
        apiSecret: config.hasSecret ? config.secret!.trim() : null,
      );
      final client = MaidAgentDaemonClient(session);
      try {
        final enabled = await client.probe();
        if (!enabled) {
          _lastLocalDaemonError =
              'The local MaidCafe agent module is disabled.';
          await session.close();
          return null;
        }
      } on MaidCafeUnauthorizedException {
        _lastLocalDaemonError =
            'The local MaidCafe daemon rejected the API secret.';
        await session.close();
        return null;
      }
      _localDaemonSession = session;
      _localDaemonClient = client;
      _localDaemonClientKey = key;
      _lastLocalDaemonError = null;
      return client;
    } catch (error) {
      _lastLocalDaemonError = '$error';
      if (session != null && !session.isClosed) {
        await session.close();
      }
      return null;
    }
  }

  /// Probes a local daemon configuration from the Settings page. When [save]
  /// is true the validated endpoint and secret are persisted first.
  Future<MaidAgentLocalDaemonTestResult> testLocalDaemon({
    String? url,
    String? secret,
    bool save = false,
  }) async {
    MaidAgentLocalDaemonConfig config;
    try {
      if (save) {
        config = await saveLocalDaemonConfig(
          url: url ?? (await loadLocalDaemonConfig()).url,
          secret: secret ?? (await loadLocalDaemonConfig()).secret,
        );
      } else {
        final current = await loadLocalDaemonConfig();
        config = MaidAgentLocalDaemonConfig(
          url: normalizeMaidAgentLocalDaemonUrl(url ?? current.url),
          secret: (secret ?? current.secret)?.trim().isEmpty == true
              ? null
              : (secret ?? current.secret)?.trim(),
        );
      }
    } catch (error) {
      return MaidAgentLocalDaemonTestResult(connected: false, error: '$error');
    }
    MaidCafeStreamSession? session;
    try {
      session = await MaidCafeStreamSession.openAt(
        manager: manager,
        baseUrl: config.url,
        apiSecret: config.hasSecret ? config.secret!.trim() : null,
      );
      final client = MaidAgentDaemonClient(session);
      try {
        final raw = await client.healthDetails();
        return MaidAgentLocalDaemonTestResult(
          connected: true,
          agentEnabled: raw['ok'] == true,
          version: raw['version']?.toString(),
        );
      } on MaidCafeUnauthorizedException {
        return const MaidAgentLocalDaemonTestResult(
          connected: true,
          error: 'The daemon rejected the API secret.',
        );
      } on MaidCafeRouteMissingException {
        return const MaidAgentLocalDaemonTestResult(
          connected: true,
          error: 'This daemon does not expose the agent module.',
        );
      } on StateError catch (error) {
        return MaidAgentLocalDaemonTestResult(
          connected: true,
          error: error.message,
        );
      }
    } catch (error) {
      return MaidAgentLocalDaemonTestResult(connected: false, error: '$error');
    } finally {
      if (session != null && !session.isClosed) await session.close();
    }
  }

  /// Client for a daemon-backed session, whether it lives on a server row or
  /// on the local MaidCafe daemon.
  Future<MaidAgentDaemonClient> _requireSessionDaemon(
    MaidAgentSession session,
  ) async {
    if (session.serverId == null) {
      final client = await _ensureLocalDaemonClient();
      if (client == null) {
        throw MaidAgentUnavailableException(
          _lastLocalDaemonError ?? 'The local MaidCafe daemon is unavailable. Configure it in Settings → Agent.',
        );
      }
      return client;
    }
    final server = await _serverFor(session);
    final client = await _daemonClientFor(server);
    if (client == null) {
      throw const MaidAgentUnavailableException('Daemon route unavailable.');
    }
    return client;
  }

  /// Reads and caches the host's real configured shell environment (PATH,
  /// toolchain shims, API keys, etc.) from the user's login/interactive shell.
  Future<Map<String, String>> _resolveHostEnv({
    required String hostKey,
    SSHClient? ssh,
    bool forceRefresh = false,
  }) async {
    if (!forceRefresh) {
      final cached = _hostEnvCache[hostKey];
      if (cached != null) return cached;
    }
    try {
      String stdout;
      if (ssh == null) {
        if (kIsWeb) return const {};
        final res = await _runLocalWithStdin('sh', [
          '-c',
          _readHostEnvShellCommand,
        ], timeout: const Duration(seconds: 6));
        stdout = res.$1;
      } else {
        final res = await _runSsh(
          ssh,
          _readHostEnvShellCommand,
          timeout: const Duration(seconds: 6),
        );
        stdout = res.stdout;
      }
      final parsed = parseHostEnvOutput(stdout);
      if (parsed.isNotEmpty) {
        _hostEnvCache[hostKey] = parsed;
        return parsed;
      }
    } catch (_) {
      // Fall back to current process env locally or empty remotely.
    }
    final fallback = ssh == null && !kIsWeb
        ? Map<String, String>.from(Platform.environment)
        : const <String, String>{};
    if (fallback.isNotEmpty) _hostEnvCache[hostKey] = fallback;
    return fallback;
  }

  Stream<String> get structuredChanges => structuredRuntime.changes;

  List<MaidAgentEvent> structuredTimeline(MaidAgentSession session) =>
      structuredRuntime.timelineFor(session.id);

  /// Queries native agent metadata (e.g. `opencode session list --format json`)
  /// after a turn completes to adopt the agent's auto-generated topic title.
  Future<void> _syncNativeSessionTitle({
    required String sessionId,
    required MaidAgentKind kind,
    required String binary,
    required Map<String, String> hostEnv,
    SSHClient? ssh,
  }) async {
    if (kind != MaidAgentKind.opencode) return;
    final current = structuredRuntime.sessionById(sessionId);
    final providerId = current?.providerSessionId;
    if (current == null || providerId == null || providerId.isEmpty) return;
    try {
      final cmd =
          '${_shellQuote(binary)} session list --format json 2>/dev/null';
      String stdout;
      if (ssh == null) {
        if (kIsWeb) return;
        final res = await _runLocalWithStdin(
          'sh',
          ['-c', cmd],
          environment: hostEnv,
          timeout: const Duration(seconds: 6),
        );
        stdout = res.$1;
      } else {
        final res = await _runSsh(
          ssh,
          '${_exportPathPrefix(hostEnv)}$cmd',
          timeout: const Duration(seconds: 6),
        );
        stdout = res.stdout;
      }
      final decoded = jsonDecode(stdout.trim());
      if (decoded is! List) return;
      for (final item in decoded) {
        if (item is! Map) continue;
        final id = item['id']?.toString();
        if (id != providerId) continue;
        final title = item['title']?.toString().trim();
        if (title != null &&
            title.isNotEmpty &&
            !title.startsWith('New session -') &&
            title != current.title) {
          structuredRuntime.updateSessionConfig(sessionId, title: title);
        }
        return;
      }
    } catch (_) {
      // Best-effort topic sync.
    }
  }

  /// Updates model, reasoning effort, title or permission mode on a live
  /// session. Daemon sessions PATCH the daemon; local/SSH structured sessions
  /// update the in-process runtime.
  Future<MaidAgentSession?> updateSessionConfig(
    MaidAgentSession session, {
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
    String? title,
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      return client.updateConfig(
        session.remoteId,
        serverId: session.serverId,
        hostName: session.hostName,
        hostKey: session.hostKey,
        model: model,
        clearModel: clearModel,
        reasoningEffort: reasoningEffort,
        clearReasoningEffort: clearReasoningEffort,
        permissionMode: permissionMode,
        title: title,
      );
    }
    if (session.isStructured) {
      return structuredRuntime.updateSessionConfig(
        session.id,
        model: model,
        clearModel: clearModel,
        reasoningEffort: reasoningEffort,
        clearReasoningEffort: clearReasoningEffort,
        permissionMode: permissionMode,
        title: title,
      );
    }
    return null;
  }

  /// Backwards-compatible wrapper for older call sites.
  MaidAgentSession? updateStructuredSessionConfig(
    String sessionId, {
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
  }) => structuredRuntime.updateSessionConfig(
    sessionId,
    model: model,
    clearModel: clearModel,
    reasoningEffort: reasoningEffort,
    clearReasoningEffort: clearReasoningEffort,
    permissionMode: permissionMode,
  );

  /// Returns cached live capabilities for [(hostKey, kind)] if already probed.
  MaidAgentCapabilities? cachedCapabilities(
    String hostKey,
    MaidAgentKind kind,
  ) => _capabilitiesCache['$hostKey:${kind.name}'];

  /// Wakes/launches the target coding-agent CLI on the selected host (local or
  /// SSH) to read its actual available models, default model, and supported
  /// reasoning efforts. Deduplicates concurrent probes and caches results.
  Future<MaidAgentCapabilities> wakeAndProbeCapabilities({
    required int? serverId,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    final hostKey = serverId == null ? 'local' : 'server-$serverId';
    final cacheKey = '$hostKey:${kind.name}';
    if (!forceRefresh) {
      final cached = _capabilitiesCache[cacheKey];
      if (cached != null &&
          DateTime.now().difference(cached.loadedAt) <
              const Duration(minutes: 5)) {
        return cached;
      }
      final existing = _inFlightProbes[cacheKey];
      if (existing != null) return existing;
    }

    final future = _probeCapabilitiesImpl(
      serverId: serverId,
      hostKey: hostKey,
      kind: kind,
      cwd: cwd,
      forceRefresh: forceRefresh,
    );
    _inFlightProbes[cacheKey] = future;
    try {
      final result = await future;
      _capabilitiesCache[cacheKey] = result;
      return result;
    } finally {
      if (identical(_inFlightProbes[cacheKey], future)) {
        _inFlightProbes.remove(cacheKey);
      }
    }
  }

  Future<MaidAgentCapabilities> _probeCapabilitiesImpl({
    required int? serverId,
    required String hostKey,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    final definition = maidAgentDefinition(kind);
    if (serverId != null) {
      final server = await repository.serverById(serverId);
      if (server != null) {
        final client = await _daemonClientFor(server);
        if (client != null) {
          try {
            if (await client.probe()) {
              final raw = await client.capabilities(
                kind: kind,
                cwd: cwd,
                refresh: forceRefresh,
              );
              if (raw != null) {
                return _parseDaemonCapabilities(
                  raw,
                  kind: kind,
                  hostKey: hostKey,
                );
              }
            }
          } catch (_) {
            // Fall through to the direct host probe.
          }
        }
      }
    }
    if (serverId == null) {
      final localClient = await _ensureLocalDaemonClient();
      if (localClient != null) {
        try {
          final raw = await localClient.capabilities(
            kind: kind,
            cwd: cwd,
            refresh: forceRefresh,
          );
          if (raw != null) {
            return _parseDaemonCapabilities(raw, kind: kind, hostKey: hostKey);
          }
        } catch (_) {
          // Fall through to the direct host probe.
        }
      }
    }
    if (serverId == null && kIsWeb) {
      return MaidAgentCapabilities(
        kind: kind,
        hostKey: hostKey,
        available: false,
        error: 'Local agent processes are unavailable in a browser build.',
        loadedAt: DateTime.now(),
      );
    }

    SSHClient? ssh;
    if (serverId != null) {
      ssh = manager.clientFor(serverId);
      if (ssh == null) {
        return MaidAgentCapabilities(
          kind: kind,
          hostKey: hostKey,
          available: false,
          error: 'Connect over SSH to wake ${definition.name} on this host.',
          loadedAt: DateTime.now(),
        );
      }
    }

    final hostEnv = await _resolveHostEnv(hostKey: hostKey, ssh: ssh);
    String binary;
    try {
      binary = ssh == null
          ? await _resolveBinaryLocal(definition, hostEnv: hostEnv)
          : await _resolveBinarySsh(
              ssh,
              definition,
              hostKey: hostKey,
              hostEnv: hostEnv,
            );
    } catch (error) {
      return MaidAgentCapabilities(
        kind: kind,
        hostKey: hostKey,
        available: false,
        error: '$error',
        loadedAt: DateTime.now(),
      );
    }

    Future<String> runCommand(
      String shellCmd, {
      String? stdin,
      Duration timeout = const Duration(seconds: 12),
    }) async {
      if (ssh == null) {
        final res = await _runLocalWithStdin(
          'sh',
          ['-c', shellCmd],
          stdin: stdin,
          workingDirectory: (cwd != null && cwd.startsWith('/')) ? cwd : null,
          environment: hostEnv,
          timeout: timeout,
        );
        return res.$1;
      }
      final pathPrefix = _exportPathPrefix(hostEnv);
      final cwdPrefix = (cwd != null && cwd.startsWith('/'))
          ? 'cd ${_shellQuote(cwd)} 2>/dev/null || true; '
          : '';
      final res = await _runSsh(
        ssh,
        '$pathPrefix$cwdPrefix$shellCmd',
        stdin: stdin,
        timeout: timeout,
      );
      return res.stdout;
    }

    try {
      switch (kind) {
        case MaidAgentKind.pi:
        case MaidAgentKind.omp:
          final rpcInput =
              '{"type":"get_available_models"}\n{"type":"get_state"}\n';
          final out = await runCommand(
            '${_shellQuote(binary)} --mode rpc 2>/dev/null',
            stdin: rpcInput,
            timeout: const Duration(seconds: 12),
          );
          return parsePiRpcCapabilities(
            kind: kind,
            hostKey: hostKey,
            binaryPath: binary,
            stdout: out,
          );

        case MaidAgentKind.opencode:
          final modelsOut = await runCommand(
            '${_shellQuote(binary)} models 2>/dev/null',
            timeout: const Duration(seconds: 12),
          );
          final configOut = await runCommand(
            'cat "\$HOME/.config/opencode/opencode.json" 2>/dev/null || true',
            timeout: const Duration(seconds: 4),
          );
          return parseOpenCodeCapabilities(
            hostKey: hostKey,
            binaryPath: binary,
            modelsOutput: modelsOut,
            configJson: configOut,
          );

        case MaidAgentKind.codex:
          final cacheOut = await runCommand(
            'cat "\$HOME/.codex/models_cache.json" 2>/dev/null || true',
            timeout: const Duration(seconds: 5),
          );
          final configOut = await runCommand(
            'cat "\$HOME/.codex/config.toml" 2>/dev/null || true',
            timeout: const Duration(seconds: 5),
          );
          return parseCodexCapabilities(
            hostKey: hostKey,
            binaryPath: binary,
            modelsCacheJson: cacheOut,
            configToml: configOut,
          );

        case MaidAgentKind.claude:
          final settingsOut = await runCommand(
            'cat "\$HOME/.claude/settings.json" 2>/dev/null || true',
            timeout: const Duration(seconds: 5),
          );
          final helpOut = await runCommand(
            '${_shellQuote(binary)} --help 2>&1 || true',
            timeout: const Duration(seconds: 8),
          );
          return parseClaudeCapabilities(
            hostKey: hostKey,
            binaryPath: binary,
            settingsJson: settingsOut,
            helpOutput: helpOut,
          );

        case MaidAgentKind.antigravity:
        case MaidAgentKind.unknown:
          return MaidAgentCapabilities(
            kind: kind,
            hostKey: hostKey,
            available: true,
            binaryPath: binary,
            loadedAt: DateTime.now(),
          );
      }
    } catch (error) {
      return MaidAgentCapabilities(
        kind: kind,
        hostKey: hostKey,
        available: true,
        binaryPath: binary,
        error: '$error',
        loadedAt: DateTime.now(),
      );
    }
  }

  MaidAgentCapabilities _parseDaemonCapabilities(
    Map<String, dynamic> raw, {
    required MaidAgentKind kind,
    required String hostKey,
  }) {
    final models = <MaidAgentModelOption>[];
    final rawModels = raw['models'];
    if (rawModels is List) {
      for (final item in rawModels) {
        if (item is! Map) continue;
        final m = item.map((k, v) => MapEntry(k.toString(), v));
        final id = m['id']?.toString().trim() ?? '';
        if (id.isEmpty) continue;
        final efforts = <String>[
          for (final e
              in m['reasoning_efforts'] is List
                  ? m['reasoning_efforts'] as List
                  : const [])
            if (e.toString().trim().isNotEmpty) e.toString().trim(),
        ];
        models.add(
          MaidAgentModelOption(
            id: id,
            displayName: m['display_name']?.toString(),
            provider: m['provider']?.toString(),
            supportsReasoning:
                m['supports_reasoning'] == true || efforts.isNotEmpty,
            reasoningEfforts: efforts,
            defaultReasoningEffort: m['default_reasoning_effort']?.toString(),
            contextWindow: m['context_window'] is num
                ? (m['context_window'] as num).toInt()
                : null,
          ),
        );
      }
    }
    final rawEfforts = raw['reasoning_efforts'];
    final globalEfforts = <String>[
      for (final e in rawEfforts is List ? rawEfforts : const [])
        if (e.toString().trim().isNotEmpty) e.toString().trim(),
    ];
    return MaidAgentCapabilities(
      kind: kind,
      hostKey: hostKey,
      available: raw['available'] == true,
      binaryPath: raw['binary_path']?.toString(),
      models: models,
      defaultModel: raw['default_model']?.toString(),
      defaultReasoningEffort: raw['default_reasoning_effort']?.toString(),
      reasoningEfforts: globalEfforts,
      error: raw['error']?.toString(),
      loadedAt: DateTime.now(),
    );
  }

  /// Loads on-disk JSONL transcript history for a discovered structured session
  /// (Claude Code `~/.claude/projects/` or Codex `~/.codex/sessions/`).
  Future<List<MaidAgentEvent>> loadStructuredTranscript(
    MaidAgentSession session,
  ) async {
    if (!session.isStructured) return const [];
    if (structuredRuntime.isTranscriptLoaded(session.id)) {
      return structuredRuntime.timelineFor(session.id);
    }
    final path = session.transcriptPath;
    if (path == null || path.isEmpty) {
      structuredRuntime.markTranscriptLoaded(session.id, const []);
      return structuredRuntime.timelineFor(session.id);
    }
    String raw = '';
    if (session.source == MaidAgentSource.local) {
      if (!kIsWeb) {
        final file = File(path);
        if (await file.exists()) {
          final length = await file.length();
          const maxBytes = 512 * 1024;
          if (length <= maxBytes) {
            raw = await file.readAsString();
          } else {
            final raf = await file.open();
            try {
              await raf.setPosition(length - maxBytes);
              final bytes = await raf.read(maxBytes);
              raw = utf8.decode(bytes, allowMalformed: true);
            } finally {
              await raf.close();
            }
          }
        }
      }
    } else if (session.serverId != null) {
      final ssh = manager.clientFor(session.serverId!);
      if (ssh != null) {
        final result = await _runSsh(
          ssh,
          'tail -c 524288 ${_shellQuote(path)} 2>/dev/null',
        );
        if (result.exitCode == 0) raw = result.stdout;
      }
    }
    final decoder = MaidAgentProtocolDecoder(session.kind);
    final events = decoder.decodeTranscript(raw);
    structuredRuntime.markTranscriptLoaded(session.id, events);
    return structuredRuntime.timelineFor(session.id);
  }

  void retainServers(List<Server> servers) {
    final wanted = <int, Server>{
      for (final server in servers)
        if (server.connectionType != ServerConnectionType.serial.name)
          server.id: server,
    };
    for (final id in _retained.keys.toList()) {
      if (wanted.containsKey(id)) continue;
      final old = _retained.remove(id);
      _clients.remove(id)?.$2.close();
      if (old != null) registry.release(old);
    }
    for (final server in servers) {
      if (server.connectionType == ServerConnectionType.serial.name) continue;
      final existing = _retained[server.id];
      if (existing == null) {
        _retained[server.id] = server;
        registry.retain(server);
      } else {
        _retained[server.id] = server;
      }
    }
  }

  void dispose() {
    structuredRuntime.dispose();
    _closeLocalDaemon();
    for (final entry in _clients.values) {
      entry.$2.close();
    }
    for (final server in _retained.values) {
      registry.release(server);
    }
    _retained.clear();
    _clients.clear();
  }

  Future<MaidAgentDaemonClient?> _daemonClientFor(Server server) async {
    if (!server.hasMaidCafeTerminalRoute) return null;
    final session = await registry.sessionFor(server);
    if (session == null) return null;
    final cached = _clients[server.id];
    if (cached != null && identical(cached.$1, session)) return cached.$2;
    cached?.$2.close();
    final client = MaidAgentDaemonClient(session);
    _clients[server.id] = (session, client);
    return client;
  }

  /// Scans this device and every server that has a live route.
  Future<MaidAgentScanResult> scan(List<Server> servers) async {
    await structuredRuntime.ensureLoaded();
    retainServers(servers);
    final sessions = <MaidAgentSession>[];
    final errors = <String, String>{};

    if (!kIsWeb) {
      var localHandled = false;
      final localClient = await _ensureLocalDaemonClient();
      if (localClient != null) {
        try {
          final daemonSessions = await localClient.sessions(
            serverId: null,
            hostName: 'This device',
            hostKey: 'local',
          );
          sessions.addAll(daemonSessions.where((s) => s.managed));
          localHandled = true;
        } catch (error) {
          _closeLocalDaemon();
          _lastLocalDaemonError = '$error';
        }
      }
      if (!localHandled) {
        try {
          sessions.addAll(await _scanLocal());
        } catch (error) {
          errors['This device'] = '$error';
        }
        try {
          for (final discovered in await _discoverLocalStructuredHistory()) {
            structuredRuntime.registerDiscoveredSession(discovered);
          }
        } catch (_) {
          // History discovery is best-effort.
        }
      }
    }

    for (final server in servers) {
      if (server.connectionType == ServerConnectionType.serial.name) continue;
      var handled = false;
      var daemonDisabled = false;
      final client = await _daemonClientFor(server);
      if (client != null) {
        try {
          if (await client.probe()) {
            final daemonSessions = await client.sessions(
              serverId: server.id,
              hostName: server.name,
            );
            sessions.addAll(daemonSessions.where((s) => s.managed));
            handled = true;
          } else {
            daemonDisabled = true;
          }
        } catch (error) {
          // Fall through to SSH; the daemon may be older, disabled, or down.
          if (manager.clientFor(server.id) == null) {
            errors[server.name] = '$error';
          }
        }
      }
      if (!handled && daemonDisabled && manager.clientFor(server.id) == null) {
        errors[server.name] = 'agentHostDaemonDisabled'.tr();
      }
      if (handled) continue;
      final ssh = manager.clientFor(server.id);
      if (ssh != null) {
        try {
          sessions.addAll(await _scanOverSsh(server, ssh));
        } catch (error) {
          errors[server.name] = '$error';
        }
      }
    }

    final seenIds = <String>{for (final s in sessions) s.id};
    for (final structured in structuredRuntime.sessions()) {
      if (seenIds.add(structured.id)) {
        sessions.add(structured);
      }
    }

    sessions.sort((a, b) {
      final left = a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final right = b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
      final byTime = right.compareTo(left);
      return byTime != 0 ? byTime : a.title.compareTo(b.title);
    });
    return MaidAgentScanResult(sessions: sessions, hostErrors: errors);
  }

  /// Discovers recent resumable Claude Code (`~/.claude/projects/*/*.jsonl`)
  /// and Codex (`~/.codex/sessions/*/*/*/rollout-*.jsonl`) sessions on this
  /// device, similar to Paseo's session history discovery.
  Future<List<MaidAgentSession>> _discoverLocalStructuredHistory() async {
    final home =
        Platform.environment['HOME'] ?? Platform.environment['USERPROFILE'];
    if (home == null || home.isEmpty) return const [];
    final candidates = <(DateTime, MaidAgentKind, File)>[];

    // 1. Claude Code transcripts
    final claudeProjects = Directory('$home/.claude/projects');
    if (await claudeProjects.exists()) {
      await for (final projectDir in claudeProjects.list(followLinks: false)) {
        if (projectDir is! Directory) continue;
        await for (final entity in projectDir.list(followLinks: false)) {
          if (entity is! File || !entity.path.endsWith('.jsonl')) continue;
          final name = entity.path.split('/').last;
          if (name.startsWith('agent-')) continue; // skip subagent sidechains
          final stat = await entity.stat();
          candidates.add((stat.modified, MaidAgentKind.claude, entity));
        }
      }
    }

    // 2. Codex rollouts
    final codexSessions = Directory('$home/.codex/sessions');
    if (await codexSessions.exists()) {
      await for (final entity in codexSessions.list(
        recursive: true,
        followLinks: false,
      )) {
        if (entity is! File || !entity.path.endsWith('.jsonl')) continue;
        final name = entity.path.split('/').last;
        if (!name.startsWith('rollout-')) continue;
        final stat = await entity.stat();
        candidates.add((stat.modified, MaidAgentKind.codex, entity));
      }
    }

    candidates.sort((a, b) => b.$1.compareTo(a.$1));
    final results = <MaidAgentSession>[];
    for (final (modified, kind, file) in candidates.take(12)) {
      final meta = await _readTranscriptHeader(kind, file);
      if (meta == null) continue;
      final sessionId = meta.$1;
      final cwd = meta.$2;
      final title = meta.$3;
      final remoteId = 'history:${kind.name}:$sessionId';
      results.add(
        MaidAgentSession(
          id: 'local:$remoteId',
          remoteId: remoteId,
          kind: kind,
          title: title,
          source: MaidAgentSource.local,
          hostKey: 'local',
          hostName: 'This device',
          cwd: cwd,
          status: MaidAgentStatus.idle,
          managed: false,
          supportsImages: maidAgentSupportsImages(kind),
          updatedAt: modified,
          backend: MaidAgentBackend.structured,
          providerSessionId: sessionId,
          transcriptPath: file.path,
        ),
      );
    }
    return results;
  }

  /// Reads the first few KB of a JSONL transcript to extract
  /// `(providerSessionId, cwd, title)`.
  Future<(String, String?, String)?> _readTranscriptHeader(
    MaidAgentKind kind,
    File file,
  ) async {
    try {
      final head = await _readHead(file, 16 * 1024);
      final text = utf8.decode(head, allowMalformed: true);
      final fileBase = file.path.split('/').last.replaceAll('.jsonl', '');
      String? sessionId;
      String? cwd;
      String? firstUserPrompt;
      for (final line in const LineSplitter().convert(text)) {
        final trimmed = line.trim();
        if (!trimmed.startsWith('{')) continue;
        final Object? decoded;
        try {
          decoded = jsonDecode(trimmed);
        } catch (_) {
          continue;
        }
        if (decoded is! Map) continue;
        if (kind == MaidAgentKind.claude) {
          sessionId ??= decoded['sessionId']?.toString();
          cwd ??= decoded['cwd']?.toString();
          if (firstUserPrompt == null && decoded['type'] == 'user') {
            final msg = decoded['message'];
            if (msg is Map) {
              final content = msg['content'];
              if (content is String && content.trim().isNotEmpty) {
                firstUserPrompt = content.trim();
              } else if (content is List) {
                for (final b in content) {
                  if (b is Map &&
                      b['type'] == 'text' &&
                      b['text'] != null &&
                      b['text'].toString().trim().isNotEmpty) {
                    firstUserPrompt = b['text'].toString().trim();
                    break;
                  }
                }
              }
            }
          }
        } else if (kind == MaidAgentKind.codex) {
          if (decoded['type'] == 'session_meta' && decoded['payload'] is Map) {
            final p = decoded['payload'] as Map;
            sessionId ??= p['id']?.toString();
            cwd ??= p['cwd']?.toString();
          }
          if (firstUserPrompt == null &&
              decoded['type'] == 'response_item' &&
              decoded['payload'] is Map) {
            final p = decoded['payload'] as Map;
            if (p['type'] == 'message' && p['role'] == 'user') {
              final content = p['content'];
              if (content is List) {
                for (final b in content) {
                  if (b is Map &&
                      b['text'] != null &&
                      b['text'].toString().trim().isNotEmpty) {
                    firstUserPrompt = b['text'].toString().trim();
                    break;
                  }
                }
              }
            }
          }
        }
        if (sessionId != null && cwd != null && firstUserPrompt != null) break;
      }
      final resolvedId = sessionId?.isNotEmpty == true ? sessionId! : fileBase;
      final dirName = cwd != null && cwd.isNotEmpty
          ? cwd.split('/').where((p) => p.isNotEmpty).lastOrNull ?? ''
          : '';
      final rawTitle = firstUserPrompt != null
          ? firstUserPrompt.replaceAll(RegExp(r'\s+'), ' ')
          : (dirName.isNotEmpty
                ? '${maidAgentDisplayName(kind)} · $dirName'
                : maidAgentDisplayName(kind));
      final title = rawTitle.length > 52
          ? '${rawTitle.substring(0, 51)}…'
          : rawTitle;
      return (resolvedId, cwd, title);
    } catch (_) {
      return null;
    }
  }

  Future<List<MaidAgentSession>> _scanLocal() async {
    final results = await Future.wait([
      _runLocal('tmux', ['list-panes', '-a', '-F', maidAgentTmuxPaneFormat]),
      _runLocal('ps', ['-axo', 'pid=,ppid=,comm=,args=']),
    ]);
    var tmuxOut = results[0].$1;
    // An older tmux rejects the extended format outright; retry the legacy
    // one so discovery survives, just without status inference.
    if (results[0].$2 != 0 && tmuxOut.trim().isEmpty) {
      tmuxOut = (await _runLocal('tmux', [
        'list-panes',
        '-a',
        '-F',
        maidAgentTmuxPaneLegacyFormat,
      ])).$1;
    }
    final psOut = results[1].$1;
    return buildMaidAgentSessionsFromHost(
      tmuxOutput: tmuxOut,
      psOutput: psOut,
      source: MaidAgentSource.local,
      hostKey: 'local',
      hostName: 'This device',
    );
  }

  Future<List<MaidAgentSession>> _scanOverSsh(
    Server server,
    SSHClient client,
  ) async {
    final format = maidAgentTmuxPaneFormat.replaceAll("'", "'\\''");
    final legacyFormat = maidAgentTmuxPaneLegacyFormat.replaceAll("'", "'\\''");
    final script =
        'if command -v tmux >/dev/null 2>&1; then '
        "tmux list-panes -a -F '$format' 2>/dev/null "
        "|| tmux list-panes -a -F '$legacyFormat' 2>/dev/null || true; fi; "
        'echo $_psMarker; '
        'ps -axo pid=,ppid=,comm=,args= 2>/dev/null || true';
    final result = await _runSsh(client, script);
    final output = result.stdout;
    final marker = output.indexOf(_psMarker);
    final tmuxOut = marker < 0 ? output : output.substring(0, marker);
    final psOut = marker < 0
        ? ''
        : output.substring(marker + _psMarker.length).trimLeft();
    return buildMaidAgentSessionsFromHost(
      tmuxOutput: tmuxOut,
      psOutput: psOut,
      source: MaidAgentSource.ssh,
      hostKey: 'server-${server.id}',
      hostName: server.name,
      serverId: server.id,
    );
  }

  Future<MaidAgentEventPage> daemonEvents(
    MaidAgentSession session, {
    int since = 0,
    Duration wait = Duration.zero,
  }) async {
    final client = await _requireSessionDaemon(session);
    return client.events(session.remoteId, since: since, wait: wait);
  }

  /// Opens the SSE event stream for a daemon-backed session, falling back to
  /// the long-poll endpoint on daemons that predate `/stream`.
  Stream<MaidAgentEventPage> daemonEventsStream(
    MaidAgentSession session, {
    int since = 0,
  }) async* {
    final client = await _requireSessionDaemon(session);
    var cursor = since;
    try {
      await for (final page in client.eventsStream(
        session.remoteId,
        since: cursor,
      )) {
        cursor = page.cursor;
        yield page;
      }
    } on MaidCafeRouteMissingException {
      while (true) {
        final page = await client.events(
          session.remoteId,
          since: cursor,
          wait: const Duration(seconds: 8),
        );
        cursor = page.cursor;
        yield page;
      }
    }
  }

  /// Captures the raw terminal snapshot for an SSH or local tmux session.
  Future<String?> captureTerminal(MaidAgentSession session) async {
    final pane = session.tmuxPane;
    if (pane == null || pane.isEmpty) return null;
    final command =
        'tmux capture-pane -p -e -J -S -400 -t ${_shellQuote(pane)} 2>/dev/null';
    switch (session.source) {
      case MaidAgentSource.daemon:
        return null;
      case MaidAgentSource.local:
        final result = await _runLocal('sh', ['-c', command]);
        return result.$1;
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException(
            'Connect to this server to read its agent session.',
          );
        }
        return (await _runSsh(client, command)).stdout;
    }
  }

  Future<void> sendInput(
    MaidAgentSession session,
    String text, {
    bool submit = true,
    String? mode,
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      await client.sendInput(
        session.remoteId,
        text,
        submit: submit,
        mode: mode,
      );
      return;
    }
    if (session.isStructured) {
      final definition = maidAgentDefinition(session.kind);
      if (session.source == MaidAgentSource.local) {
        final hostEnv = await _resolveHostEnv(hostKey: 'local');
        final binary = await _resolveBinaryLocal(definition, hostEnv: hostEnv);
        unawaited(
          structuredRuntime
              .runTurn(
                session: session,
                prompt: text,
                binary: binary,
                environment: hostEnv,
              )
              .then(
                (_) => _syncNativeSessionTitle(
                  sessionId: session.id,
                  kind: session.kind,
                  binary: binary,
                  hostEnv: hostEnv,
                ),
              ),
        );
        return;
      }
      final serverId = session.serverId;
      final ssh = serverId == null ? null : manager.clientFor(serverId);
      if (ssh == null) {
        throw const MaidAgentUnavailableException(
          'Connect over SSH to message this structured agent session.',
        );
      }
      final hostEnv = await _resolveHostEnv(hostKey: session.hostKey, ssh: ssh);
      final binary = await _resolveBinarySsh(
        ssh,
        definition,
        hostKey: session.hostKey,
        hostEnv: hostEnv,
      );
      unawaited(
        structuredRuntime
            .runTurn(
              session: session,
              prompt: text,
              binary: binary,
              sshClient: ssh,
              environment: hostEnv,
            )
            .then(
              (_) => _syncNativeSessionTitle(
                sessionId: session.id,
                kind: session.kind,
                binary: binary,
                hostEnv: hostEnv,
                ssh: ssh,
              ),
            ),
      );
      return;
    }
    final pane = session.tmuxPane;
    if (pane == null) {
      throw const MaidAgentUnavailableException(
        'This session is not attached to a tmux pane, so it cannot receive input.',
      );
    }
    final buffer = 'maidagent-${_randomToken()}';
    if (text.isNotEmpty) {
      await _runTmuxWithStdin(session, [
        'load-buffer',
        '-b',
        buffer,
        '-',
      ], text);
      await _runTmux(session, ['paste-buffer', '-b', buffer, '-t', pane, '-d']);
    }
    if (submit) {
      await _runTmux(session, ['send-keys', '-t', pane, 'Enter']);
    }
  }

  /// Whether [session] runs on a persistent RPC process that can accept
  /// mid-turn steering.
  bool supportsSteering(MaidAgentSession session) {
    if (session.source == MaidAgentSource.daemon) {
      return session.kind == MaidAgentKind.pi ||
          session.kind == MaidAgentKind.omp;
    }
    return session.isStructured && maidAgentSupportsPersistentRpc(session.kind);
  }

  /// Injects a steering message into the active turn of a persistent RPC
  /// session (omp/pi), either on the daemon or the local/SSH runtime.
  Future<void> steer(MaidAgentSession session, String text) async {
    if (!supportsSteering(session)) {
      throw const MaidAgentUnavailableException(
        'This agent cannot be steered while it is running.',
      );
    }
    if (session.source == MaidAgentSource.daemon) {
      await sendInput(session, text, mode: 'steer');
      return;
    }
    await structuredRuntime.steer(session.id, text);
  }

  Future<void> sendKeys(MaidAgentSession session, List<String> keys) async {
    if (keys.isEmpty) return;
    if (session.isStructured) {
      if (keys.contains('C-c') || keys.contains('Escape')) {
        await structuredRuntime.interrupt(session.id);
      }
      return;
    }
    for (final key in keys) {
      if (!_allowedKeys.contains(key)) {
        throw ArgumentError('Key "$key" is not allowed.');
      }
    }
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      await client.sendKeys(session.remoteId, keys);
      return;
    }
    final pane = session.tmuxPane;
    if (pane == null) {
      throw const MaidAgentUnavailableException('Session is not interactive.');
    }
    await _runTmux(session, ['send-keys', '-t', pane, ...keys]);
  }

  Future<MaidAgentSession?> start({
    required int? serverId,
    required MaidAgentKind kind,
    required String cwd,
    String? title,
    String? worktreeBranch,
    MaidAgentBackend backend = MaidAgentBackend.structured,
    String? model,
    String? reasoningEffort,
    MaidAgentPermissionMode permissionMode = MaidAgentPermissionMode.standard,
    bool createDirectoryIfMissing = false,
  }) async {
    var effectiveCwd = cwd.trim();
    final effectiveModel =
        (model == null || model.trim().isEmpty || model.trim() == 'default')
        ? null
        : model.trim();
    final effectiveEffort =
        (reasoningEffort == null || reasoningEffort.trim().isEmpty)
        ? null
        : reasoningEffort.trim();
    if (createDirectoryIfMissing && effectiveCwd.startsWith('/')) {
      await _ensureDirectory(serverId: serverId, path: effectiveCwd);
    }
    final branch = worktreeBranch?.trim();
    if (branch != null && branch.isNotEmpty) {
      effectiveCwd = await createWorktree(
        serverId: serverId,
        repoPath: effectiveCwd,
        branchName: branch,
      );
    }
    final definition = maidAgentDefinition(kind);
    if (serverId == null) {
      final localClient = await _ensureLocalDaemonClient();
      if (localClient != null) {
        return localClient.start(
          kind: kind,
          cwd: effectiveCwd,
          serverId: null,
          hostName: 'This device',
          hostKey: 'local',
          title: title,
          backend: backend == MaidAgentBackend.tmux ? 'tmux' : null,
          model: effectiveModel,
          reasoningEffort: effectiveEffort,
          permissionMode: permissionMode.name,
        );
      }
    }
    if (serverId != null) {
      final server = await repository.serverById(serverId);
      if (server == null) {
        throw const MaidAgentUnavailableException(
          'The server no longer exists.',
        );
      }
      final client = await _daemonClientFor(server);
      if (client != null) {
        try {
          if (await client.probe()) {
            return await client.start(
              kind: kind,
              cwd: effectiveCwd,
              serverId: server.id,
              hostName: server.name,
              title: title,
              backend: backend == MaidAgentBackend.tmux ? 'tmux' : null,
              model: effectiveModel,
              reasoningEffort: effectiveEffort,
              permissionMode: permissionMode.name,
            );
          }
        } catch (_) {
          // Fall through to SSH structured/tmux fallback.
        }
      }
    }
    final useStructured =
        backend == MaidAgentBackend.structured &&
        maidAgentSupportsStructured(kind);

    if (useStructured) {
      if (!effectiveCwd.startsWith('/')) {
        throw ArgumentError('Working directory must be an absolute path.');
      }
      if (serverId == null) {
        if (kIsWeb) {
          throw const MaidAgentUnavailableException(
            'Local agent processes are unavailable in a browser build.',
          );
        }
        final check = await _runLocal('sh', [
          '-c',
          'test -d ${_shellQuote(effectiveCwd)}',
        ]);
        if (check.$2 != 0) {
          throw StateError('Working directory "$effectiveCwd" does not exist.');
        }
        await _resolveBinaryLocal(definition);
        return structuredRuntime.createSession(
          kind: kind,
          cwd: effectiveCwd,
          source: MaidAgentSource.local,
          hostKey: 'local',
          hostName: 'This device',
          title: title,
          model: effectiveModel,
          reasoningEffort: effectiveEffort,
          permissionMode: permissionMode,
        );
      }
      final server = await repository.serverById(serverId);
      if (server == null) {
        throw const MaidAgentUnavailableException(
          'The server no longer exists.',
        );
      }
      final ssh = manager.clientFor(server.id);
      if (ssh == null) {
        throw const MaidAgentUnavailableException(
          'Connect over SSH to run a structured coding agent on this host.',
        );
      }
      final check = await _runSsh(ssh, 'test -d ${_shellQuote(effectiveCwd)}');
      if (check.exitCode != 0) {
        throw StateError('Working directory "$effectiveCwd" does not exist.');
      }
      await _resolveBinarySsh(ssh, definition, hostKey: 'server-${server.id}');
      return structuredRuntime.createSession(
        kind: kind,
        cwd: effectiveCwd,
        source: MaidAgentSource.ssh,
        hostKey: 'server-${server.id}',
        hostName: server.name,
        serverId: server.id,
        title: title,
        model: effectiveModel,
        reasoningEffort: effectiveEffort,
        permissionMode: permissionMode,
      );
    }

    if (serverId != null) {
      final server = await repository.serverById(serverId);
      if (server == null) {
        throw const MaidAgentUnavailableException(
          'The server no longer exists.',
        );
      }
      final ssh = manager.clientFor(server.id);
      if (ssh == null) {
        throw const MaidAgentUnavailableException(
          'Connect to this server or enable the MaidCafe agent module.',
        );
      }
      await _startTmuxOverSsh(ssh, definition, effectiveCwd);
      return null;
    }
    if (kIsWeb) {
      throw const MaidAgentUnavailableException(
        'Local agent processes are unavailable in a browser build.',
      );
    }
    await _startTmuxLocal(definition, effectiveCwd);
    return null;
  }

  Future<void> _ensureDirectory({
    required int? serverId,
    required String path,
  }) async {
    if (serverId == null) {
      if (kIsWeb) return;
      await Directory(path).create(recursive: true);
      return;
    }
    final ssh = manager.clientFor(serverId);
    if (ssh == null) {
      throw const MaidAgentUnavailableException(
        'Connect over SSH to create the scratchpad directory on this host.',
      );
    }
    final result = await _runSsh(ssh, 'mkdir -p ${_shellQuote(path)}');
    if (result.exitCode != 0) {
      throw StateError(
        result.stderr.trim().isEmpty
            ? 'Could not create directory "$path".'
            : result.stderr.trim(),
      );
    }
  }

  Future<String> _resolveBinaryLocal(
    MaidAgentDefinition definition, {
    Map<String, String>? hostEnv,
  }) async {
    final env = hostEnv ?? await _resolveHostEnv(hostKey: 'local');
    for (final candidate in definition.binaries) {
      final result = await _runLocal('sh', [
        '-c',
        'command -v ${_shellQuote(candidate)}',
      ], environment: env);
      final path = result.$1.trim();
      if (result.$2 == 0 && path.isNotEmpty) return path;
    }
    throw StateError(
      'None of ${definition.binaries.join(', ')} is installed on this device.',
    );
  }

  Future<String> _resolveBinarySsh(
    SSHClient client,
    MaidAgentDefinition definition, {
    String? hostKey,
    Map<String, String>? hostEnv,
  }) async {
    final env =
        hostEnv ??
        await _resolveHostEnv(hostKey: hostKey ?? 'ssh-default', ssh: client);
    final pathPrefix = _exportPathPrefix(env);
    for (final candidate in definition.binaries) {
      final result = await _runSsh(
        client,
        '${pathPrefix}command -v ${_shellQuote(candidate)}',
      );
      final path = result.stdout.trim();
      if (result.exitCode == 0 && path.isNotEmpty) return path;
    }
    throw StateError(
      'None of ${definition.binaries.join(', ')} is installed on this host.',
    );
  }

  /// Creates an isolated Git worktree for a coding agent (Paseo-style
  /// parallel-task isolation) and returns its absolute path.
  Future<String> createWorktree({
    required int? serverId,
    required String repoPath,
    required String branchName,
    String? worktreePath,
  }) async {
    final cleanRepo = repoPath.trim();
    if (!cleanRepo.startsWith('/')) {
      throw ArgumentError('Repository path must be an absolute path.');
    }
    final cleanBranch = branchName.trim();
    if (cleanBranch.isEmpty ||
        cleanBranch.contains(RegExp(r'\s')) ||
        cleanBranch.contains('..')) {
      throw ArgumentError('Invalid git branch name.');
    }
    final slug = cleanBranch
        .replaceAll(RegExp(r'[^A-Za-z0-9._-]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    final trimmedRepo = cleanRepo.endsWith('/') && cleanRepo.length > 1
        ? cleanRepo.substring(0, cleanRepo.length - 1)
        : cleanRepo;
    final slash = trimmedRepo.lastIndexOf('/');
    final parent = slash > 0 ? trimmedRepo.substring(0, slash) : '/';
    final repoName = slash >= 0
        ? trimmedRepo.substring(slash + 1)
        : trimmedRepo;
    final target = worktreePath?.trim().isNotEmpty == true
        ? worktreePath!.trim()
        : '$parent/$repoName-wt-${slug.isEmpty ? _randomToken() : slug}';

    final cmd =
        'git -C ${_shellQuote(trimmedRepo)} worktree add -b ${_shellQuote(cleanBranch)} ${_shellQuote(target)} '
        '|| git -C ${_shellQuote(trimmedRepo)} worktree add ${_shellQuote(target)} ${_shellQuote(cleanBranch)}';
    if (serverId == null) {
      if (kIsWeb) {
        throw const MaidAgentUnavailableException(
          'Local git worktrees are unavailable in a browser build.',
        );
      }
      final result = await _runLocal('sh', ['-c', cmd]);
      if (result.$2 != 0) {
        final msg = result.$3.trim().isEmpty
            ? 'Could not create git worktree.'
            : result.$3.trim();
        throw StateError(msg);
      }
      return target;
    }
    final ssh = manager.clientFor(serverId);
    if (ssh == null) {
      throw const MaidAgentUnavailableException(
        'Connect over SSH to create a git worktree on this host.',
      );
    }
    final result = await _runSsh(ssh, cmd);
    if (result.exitCode != 0) {
      final msg = result.stderr.trim().isEmpty
          ? 'Could not create git worktree.'
          : result.stderr.trim();
      throw StateError(msg);
    }
    return target;
  }

  /// Reads the Git repository status (branch, ahead/behind, worktree flag,
  /// changed files with +/- counts) for [session]'s working directory.
  Future<MaidAgentGitStatus> gitStatus(MaidAgentSession session) async {
    if (session.source == MaidAgentSource.daemon) {
      try {
        final client = await _requireSessionDaemon(session);
        return await client.gitStatus(session.remoteId);
      } catch (error) {
        return MaidAgentGitStatus.unavailable('$error');
      }
    }
    final cwd = session.cwd?.trim();
    if (cwd == null || cwd.isEmpty) {
      return const MaidAgentGitStatus.notRepo();
    }
    const separator = '---MAIDAGENT-GIT-SEP---';
    final script =
        'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
        'git rev-parse --is-inside-work-tree 2>/dev/null || exit 3; '
        'printf "\\n$separator\\n"; '
        'git rev-parse --git-dir --git-common-dir 2>/dev/null; '
        'printf "\\n$separator\\n"; '
        'git status --porcelain=v1 -b 2>/dev/null; '
        'printf "\\n$separator\\n"; '
        '(git diff --numstat HEAD 2>/dev/null || git diff --numstat 2>/dev/null)';

    final (stdout, exitCode) = await _runSessionShell(session, script);
    if (exitCode == -1) {
      return const MaidAgentGitStatus.unavailable(
        'Connect over SSH to inspect git changes on this host.',
      );
    }
    if (exitCode != 0) {
      return const MaidAgentGitStatus.notRepo();
    }
    final parts = stdout.split(separator);
    if (parts.length < 4) return const MaidAgentGitStatus.notRepo();
    if (parts[0].trim() != 'true') return const MaidAgentGitStatus.notRepo();
    final dirLines = const LineSplitter()
        .convert(parts[1].trim())
        .where((l) => l.isNotEmpty)
        .toList();
    final isWorktree =
        dirLines.length >= 2 && dirLines[0].trim() != dirLines[1].trim();
    return parseMaidAgentGitStatus(
      porcelain: parts[2].trimLeft(),
      numstat: parts[3].trimLeft(),
      isWorktree: isWorktree,
    );
  }

  /// Reads the unified diff for [session]'s working directory (or one [path]).
  Future<String> gitDiff(
    MaidAgentSession session, {
    String? path,
    bool untracked = false,
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      try {
        final client = await _requireSessionDaemon(session);
        return await client.gitDiff(
          session.remoteId,
          path: path,
          untracked: untracked,
        );
      } catch (_) {
        return '';
      }
    }
    final cwd = session.cwd?.trim();
    if (cwd == null || cwd.isEmpty) return '';
    final cleanPath = path == null ? null : _safeRelative(path);
    final String script;
    if (untracked && cleanPath != null) {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          'git diff --no-index -- /dev/null ${_shellQuote(cleanPath)} 2>/dev/null '
          '| head -c 262144; true';
    } else if (cleanPath != null) {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          '(git diff HEAD -- ${_shellQuote(cleanPath)} 2>/dev/null '
          '|| git diff -- ${_shellQuote(cleanPath)} 2>/dev/null) '
          '| head -c 524288';
    } else {
      script =
          'cd ${_shellQuote(cwd)} 2>/dev/null || exit 2; '
          '(git diff HEAD 2>/dev/null || git diff 2>/dev/null) '
          '| head -c 524288';
    }
    final (stdout, exitCode) = await _runSessionShell(session, script);
    if (exitCode == -1) return '';
    return stdout;
  }

  /// Runs a read-only shell command for [session] over local `sh` or SSH.
  /// Returns `('', -1)` when no shell transport is available (e.g. daemon-only
  /// without an active SSH connection, or local on web).
  Future<(String, int)> _runSessionShell(
    MaidAgentSession session,
    String script,
  ) async {
    if (session.source == MaidAgentSource.local) {
      if (kIsWeb) return ('', -1);
      final result = await _runLocal('sh', ['-c', script]);
      return (result.$1, result.$2);
    }
    final serverId = session.serverId;
    if (serverId == null) return ('', -1);
    final ssh = manager.clientFor(serverId);
    if (ssh == null) return ('', -1);
    final result = await _runSsh(ssh, script);
    return (result.stdout, result.exitCode);
  }

  Future<void> _startTmuxLocal(
    MaidAgentDefinition definition,
    String cwd,
  ) async {
    if (!cwd.startsWith('/')) {
      throw ArgumentError('Working directory must be an absolute path.');
    }
    final check = await _runLocal('sh', ['-c', 'test -d ${_shellQuote(cwd)}']);
    if (check.$2 != 0) {
      throw StateError('Working directory "$cwd" does not exist.');
    }
    String? binary;
    for (final candidate in definition.binaries) {
      final result = await _runLocal('sh', [
        '-c',
        'command -v ${_shellQuote(candidate)}',
      ]);
      final path = result.$1.trim();
      if (result.$2 == 0 && path.isNotEmpty) {
        binary = path;
        break;
      }
    }
    if (binary == null) {
      throw StateError(
        'None of ${definition.binaries.join(', ')} is installed on this device.',
      );
    }
    final name = 'maidagent-${definition.id}-${_randomToken()}';
    final result = await _runLocal('tmux', [
      'new-session',
      '-d',
      '-s',
      name,
      '-c',
      cwd,
      '-e',
      'MAIDAGENT=1',
      _shellQuote(binary),
    ]);
    if (result.$2 != 0) {
      throw StateError(
        result.$3.trim().isEmpty
            ? 'Could not start ${definition.name}.'
            : result.$3.trim(),
      );
    }
  }

  Future<void> _startTmuxOverSsh(
    SSHClient client,
    MaidAgentDefinition definition,
    String cwd,
  ) async {
    if (!cwd.startsWith('/')) {
      throw ArgumentError('Working directory must be an absolute path.');
    }
    final check = await _runSsh(client, 'test -d ${_shellQuote(cwd)}');
    if (check.exitCode != 0) {
      throw StateError('Working directory "$cwd" does not exist.');
    }
    String? binary;
    for (final candidate in definition.binaries) {
      final result = await _runSsh(
        client,
        'command -v ${_shellQuote(candidate)}',
      );
      final path = result.stdout.trim();
      if (result.exitCode == 0 && path.isNotEmpty) {
        binary = path;
        break;
      }
    }
    if (binary == null) {
      throw StateError(
        'None of ${definition.binaries.join(', ')} is installed on this host.',
      );
    }
    final name = 'maidagent-${definition.id}-${_randomToken()}';
    final command =
        'tmux new-session -d -s ${_shellQuote(name)} -c ${_shellQuote(cwd)} '
        '-e MAIDAGENT=1 ${_shellQuote(binary)}';
    final result = await _runSsh(client, command);
    if (result.exitCode != 0) {
      final message = result.stderr.trim().isEmpty
          ? 'Could not start ${definition.name}.'
          : result.stderr.trim();
      throw StateError(message);
    }
  }

  Future<void> delete(MaidAgentSession session) async {
    if (session.isStructured) {
      await structuredRuntime.removeSession(session.id);
      return;
    }
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      await client.delete(session.remoteId);
      return;
    }
    final tmux = session.tmuxSession;
    if (!session.managed || tmux == null) {
      throw const MaidAgentUnavailableException(
        'Only agent sessions started by maidagent can be closed.',
      );
    }
    switch (session.source) {
      case MaidAgentSource.local:
        final result = await _runLocal('tmux', [
          'kill-session',
          '-t',
          '=$tmux',
        ]);
        if (result.$2 != 0) {
          throw StateError(result.$3.trim());
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux kill-session -t ${_shellQuote('=$tmux')}',
        );
        if (result.exitCode != 0) {
          throw StateError(result.stderr.trim());
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<List<MaidAgentFileEntry>> complete(
    MaidAgentSession session,
    String prefix, {
    int limit = 50,
  }) => completePath(
    source: session.source,
    cwd: session.cwd,
    serverId: session.serverId,
    remoteId: session.remoteId,
    prefix: prefix,
    limit: limit,
  );

  /// Lists one directory of a session's working tree for the Files panel.
  /// The prefix gets a trailing slash so the daemon lists the directory's
  /// contents instead of filtering its parent by a name prefix.
  Future<List<MaidAgentFileEntry>> listFiles(
    MaidAgentSession session,
    String dir, {
    int limit = 200,
  }) {
    final clean = dir.trim().replaceAll(RegExp(r'^/+|/+$'), '');
    final prefix = clean.isEmpty ? '' : '$clean/';
    return complete(session, prefix, limit: limit);
  }

  /// Lists one directory for the local folder picker through the local daemon
  /// when it is reachable, falling back to direct local I/O otherwise.
  Future<List<MaidAgentFileEntry>> listLocalDirectory(
    String path, {
    int limit = 200,
  }) async {
    final client = await _ensureLocalDaemonClient();
    if (client != null) {
      try {
        return await client.listDirectory(path, limit: limit);
      } catch (_) {
        // Fall through to local I/O.
      }
    }
    if (kIsWeb) {
      throw const MaidAgentUnavailableException(
        'Local directories are unavailable in a browser build.',
      );
    }
    final directory = Directory(path);
    if (!await directory.exists()) {
      throw StateError('Directory "$path" does not exist.');
    }
    final entries = <MaidAgentFileEntry>[];
    await for (final entity in directory.list(followLinks: false)) {
      final name = entity.path.split(Platform.pathSeparator).last;
      if (name.isEmpty) continue;
      var isDir = entity is Directory;
      if (!isDir && entity is Link) {
        try {
          isDir =
              (await FileStat.stat(entity.path)).type ==
              FileSystemEntityType.directory;
        } catch (_) {}
      }
      entries.add(
        MaidAgentFileEntry(path: entity.path, name: name, isDir: isDir),
      );
      if (entries.length >= limit) break;
    }
    entries.sort((a, b) {
      if (a.isDir != b.isDir) return a.isDir ? -1 : 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });
    return entries;
  }

  /// Path completion for a working directory, independent of a live session so
  /// drafts can complete files before their first message launches the agent.
  Future<List<MaidAgentFileEntry>> completePath({
    required MaidAgentSource source,
    String? cwd,
    int? serverId,
    String? remoteId,
    required String prefix,
    int limit = 50,
  }) async {
    if (source == MaidAgentSource.daemon) {
      final MaidAgentDaemonClient? client;
      if (serverId == null) {
        client = await _ensureLocalDaemonClient();
      } else {
        final server = await repository.serverById(serverId);
        client = server == null ? null : await _daemonClientFor(server);
      }
      if (client == null || remoteId == null) {
        throw MaidAgentUnavailableException(
          _lastLocalDaemonError ?? 'Daemon route unavailable.',
        );
      }
      return client.complete(remoteId, prefix, limit: limit);
    }
    if (cwd == null || cwd.isEmpty) return const [];
    if (source == MaidAgentSource.local && cwd.startsWith('/')) {
      final daemon = await _ensureLocalDaemonClient();
      if (daemon != null) {
        try {
          return await daemon.completePath(
            cwd: cwd,
            prefix: prefix,
            limit: limit,
          );
        } catch (_) {
          // Fall through to local shell completion (e.g. scratchpad not yet
          // created or an older daemon without the fs routes).
        }
      }
    }
    final script = _completeScript(cwd, prefix);
    final String output;
    if (source == MaidAgentSource.local) {
      output = (await _runLocal('sh', ['-c', script])).$1;
    } else {
      final server = serverId == null
          ? null
          : await repository.serverById(serverId);
      if (server == null) {
        throw const MaidAgentUnavailableException('Server is not connected.');
      }
      final client = manager.clientFor(server.id);
      if (client == null) {
        throw const MaidAgentUnavailableException('Server is not connected.');
      }
      output = (await _runSsh(client, script)).stdout;
    }
    final entries = <MaidAgentFileEntry>[];
    for (final line in const LineSplitter().convert(output)) {
      final tab = line.indexOf('\t');
      if (tab < 0) continue;
      final type = line.substring(0, tab);
      final path = line.substring(tab + 1);
      if (path.isEmpty) continue;
      final slash = path.lastIndexOf('/');
      entries.add(
        MaidAgentFileEntry(
          path: path,
          name: slash < 0 ? path : path.substring(slash + 1),
          isDir: type == 'd',
        ),
      );
      if (entries.length >= limit) break;
    }
    entries.sort((a, b) {
      if (a.isDir != b.isDir) return a.isDir ? -1 : 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });
    return entries;
  }

  String _completeScript(String cwd, String query) {
    var cleaned = query.trim();
    if (cleaned.startsWith('./')) cleaned = cleaned.substring(2);
    String dir;
    String base;
    if (cleaned.isEmpty || cleaned.endsWith('/')) {
      dir = cleaned.endsWith('/')
          ? cleaned.substring(0, cleaned.length - 1)
          : '';
      base = '';
    } else {
      final slash = cleaned.lastIndexOf('/');
      dir = slash < 0 ? '' : cleaned.substring(0, slash);
      base = slash < 0 ? cleaned : cleaned.substring(slash + 1);
    }
    if (dir.startsWith('/') || dir.split('/').contains('..')) {
      throw ArgumentError('Path must stay inside the session directory.');
    }
    final dirArg = dir.isEmpty ? '.' : dir;
    return 'cd ${_shellQuote(cwd)} || exit 1\n'
        'd=${_shellQuote(dirArg)}\n'
        'for f in "\$d"/${_shellQuote(base)}* "\$d"/${_shellQuote(base)}.*; do\n'
        '  [ -e "\$f" ] || continue\n'
        '  name="\${f#./}"\n'
        '  [ "\$name" = "." ] && continue\n'
        '  [ "\$name" = ".." ] && continue\n'
        '  if [ -d "\$f" ]; then printf \'d\\t%s\\n\' "\$name"; '
        'else printf \'f\\t%s\\n\' "\$name"; fi\n'
        'done';
  }

  Future<MaidAgentFilePreview> preview(
    MaidAgentSession session,
    String path,
  ) async {
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      return client.preview(session.remoteId, path);
    }
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw const MaidAgentUnavailableException(
        'Session has no working directory.',
      );
    }
    final safe = _safeRelative(path);
    const maxPreview = 2 << 20;
    if (session.source == MaidAgentSource.local) {
      final file = File('$cwd/$safe');
      if (!await file.exists()) {
        throw StateError('File not found: $path');
      }
      final stat = await file.stat();
      if (stat.type == FileSystemEntityType.directory) {
        throw StateError('Path is a directory.');
      }
      final bytes = await _readHead(file, maxPreview);
      return await _buildPreview(
        path: safe,
        name: safe.split('/').last,
        size: stat.size,
        bytes: bytes,
        truncated: stat.size > bytes.length,
      );
    }
    final server = await _serverFor(session);
    final client = manager.clientFor(server.id);
    if (client == null) {
      throw const MaidAgentUnavailableException('Server is not connected.');
    }
    final sftp = await client.sftp();
    try {
      final remote = '$cwd/$safe';
      final stat = await sftp.stat(remote);
      if (stat.isDirectory) {
        throw StateError('Path is a directory.');
      }
      final file = await sftp.open(remote, mode: SftpFileOpenMode.read);
      Uint8List bytes;
      try {
        if ((stat.size ?? 0) <= maxPreview) {
          bytes = Uint8List.fromList(await file.readBytes());
        } else {
          final builder = BytesBuilder(copy: false);
          await for (final chunk in file.read(length: maxPreview)) {
            builder.add(chunk);
            if (builder.length >= maxPreview) break;
          }
          bytes = builder.takeBytes();
        }
      } finally {
        await file.close();
      }
      return await _buildPreview(
        path: safe,
        name: safe.split('/').last,
        size: stat.size ?? bytes.length,
        bytes: bytes,
        truncated: (stat.size ?? 0) > bytes.length,
      );
    } finally {
      await sftp.close();
    }
  }

  Future<MaidAgentFilePreview> _buildPreview({
    required String path,
    required String name,
    required int size,
    required Uint8List bytes,
    required bool truncated,
  }) async {
    final mime = _imageMimeFor(name, bytes);
    if (mime != null) {
      return MaidAgentFilePreview(
        path: path,
        name: name,
        size: size,
        kind: 'image',
        mimeType: mime,
        bytes: bytes,
        truncated: truncated,
      );
    }
    final looksText = !bytes.contains(0) && _isUtf8(bytes);
    if (looksText) {
      return MaidAgentFilePreview(
        path: path,
        name: name,
        size: size,
        kind: 'text',
        text: utf8.decode(bytes, allowMalformed: true),
        truncated: truncated,
      );
    }
    return MaidAgentFilePreview(
      path: path,
      name: name,
      size: size,
      kind: 'binary',
      truncated: truncated,
    );
  }

  Future<String> upload(
    MaidAgentSession session,
    String name,
    Uint8List bytes, {
    String dir = '',
  }) async {
    if (session.source == MaidAgentSource.daemon) {
      final client = await _requireSessionDaemon(session);
      return client.upload(session.remoteId, name, bytes, dir: dir);
    }
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) {
      throw const MaidAgentUnavailableException(
        'Session has no working directory.',
      );
    }
    final cleanName = _plainName(name);
    final safeDir = dir.isEmpty ? '' : _safeRelative(dir);
    if (session.source == MaidAgentSource.local) {
      final directory = Directory(safeDir.isEmpty ? cwd : '$cwd/$safeDir');
      if (!await directory.exists()) {
        throw StateError('Upload directory does not exist.');
      }
      final dest = await _uniqueLocalFile(directory.path, cleanName);
      await File(dest).writeAsBytes(bytes, flush: true);
      final prefix = cwd.endsWith('/') ? cwd : '$cwd/';
      return dest.startsWith(prefix)
          ? dest.substring(prefix.length).replaceAll(r'\', '/')
          : dest;
    }
    final server = await _serverFor(session);
    final client = manager.clientFor(server.id);
    if (client == null) {
      throw const MaidAgentUnavailableException('Server is not connected.');
    }
    final sftp = await client.sftp();
    try {
      final directory = safeDir.isEmpty ? cwd : '$cwd/$safeDir';
      final dest = await _uniqueRemotePath(sftp, directory, cleanName);
      final file = await sftp.open(
        dest,
        mode:
            SftpFileOpenMode.write |
            SftpFileOpenMode.create |
            SftpFileOpenMode.truncate,
      );
      try {
        await file.writeBytes(bytes);
      } finally {
        await file.close();
      }
      final prefix = cwd.endsWith('/') ? cwd : '$cwd/';
      return dest.startsWith(prefix) ? dest.substring(prefix.length) : dest;
    } finally {
      await sftp.close();
    }
  }

  Future<void> _runTmux(MaidAgentSession session, List<String> args) async {
    switch (session.source) {
      case MaidAgentSource.local:
        final result = await _runLocal('tmux', args);
        if (result.$2 != 0) {
          throw StateError(
            result.$3.trim().isEmpty ? 'tmux failed.' : result.$3.trim(),
          );
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux ${args.map(_shellQuote).join(' ')}',
        );
        if (result.exitCode != 0) {
          throw StateError(
            result.stderr.trim().isEmpty
                ? 'tmux failed.'
                : result.stderr.trim(),
          );
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<void> _runTmuxWithStdin(
    MaidAgentSession session,
    List<String> args,
    String stdin,
  ) async {
    switch (session.source) {
      case MaidAgentSource.local:
        final process = await Process.start('tmux', args);
        final stdoutFuture = process.stdout.drain<void>();
        process.stdin.add(utf8.encode(stdin));
        await process.stdin.close();
        final stderr = await utf8.decoder.bind(process.stderr).join();
        final code = await process.exitCode;
        await stdoutFuture;
        if (code != 0) {
          throw StateError(
            stderr.trim().isEmpty ? 'tmux failed.' : stderr.trim(),
          );
        }
      case MaidAgentSource.ssh:
        final server = await _serverFor(session);
        final client = manager.clientFor(server.id);
        if (client == null) {
          throw const MaidAgentUnavailableException('Server is not connected.');
        }
        final result = await _runSsh(
          client,
          'tmux ${args.map(_shellQuote).join(' ')}',
          stdin: stdin,
        );
        if (result.exitCode != 0) {
          throw StateError(
            result.stderr.trim().isEmpty
                ? 'tmux failed.'
                : result.stderr.trim(),
          );
        }
      case MaidAgentSource.daemon:
        break;
    }
  }

  Future<Server> _serverFor(MaidAgentSession session) async {
    final id = session.serverId;
    if (id == null) {
      throw const MaidAgentUnavailableException(
        'This session is on the local device, not a server.',
      );
    }
    final server = await repository.serverById(id);
    if (server == null) {
      throw const MaidAgentUnavailableException('The server no longer exists.');
    }
    return server;
  }
}

Future<(String, int, String)> _runLocal(
  String executable,
  List<String> args, {
  Map<String, String>? environment,
}) async {
  try {
    final result = await Process.run(
      executable,
      args,
      environment: environment,
      stdoutEncoding: utf8,
      stderrEncoding: utf8,
    );
    return (
      result.stdout?.toString() ?? '',
      result.exitCode,
      result.stderr?.toString() ?? '',
    );
  } on ProcessException catch (error) {
    return ('', 127, error.message);
  }
}

Future<(String, int, String)> _runLocalWithStdin(
  String executable,
  List<String> args, {
  String? stdin,
  String? workingDirectory,
  Map<String, String>? environment,
  Duration timeout = const Duration(seconds: 12),
}) async {
  Process? process;
  try {
    process = await Process.start(
      executable,
      args,
      workingDirectory: workingDirectory,
      environment: environment,
    );
    if (stdin != null) {
      process.stdin.write(stdin);
    }
    await process.stdin.close();
    final stdoutFuture = process.stdout.transform(utf8.decoder).join();
    final stderrFuture = process.stderr.transform(utf8.decoder).join();
    final exitCode = await process.exitCode.timeout(
      timeout,
      onTimeout: () {
        process?.kill(ProcessSignal.sigterm);
        return -1;
      },
    );
    return (
      await stdoutFuture.timeout(
        const Duration(seconds: 2),
        onTimeout: () => '',
      ),
      exitCode,
      await stderrFuture.timeout(
        const Duration(seconds: 2),
        onTimeout: () => '',
      ),
    );
  } on ProcessException catch (error) {
    return ('', 127, error.message);
  }
}

class _SshResult {
  const _SshResult(this.stdout, this.stderr, this.exitCode);
  final String stdout;
  final String stderr;
  final int exitCode;
}

Future<_SshResult> _runSsh(
  SSHClient client,
  String command, {
  String? stdin,
  Duration? timeout,
}) async {
  final session = await client.execute(command);
  if (stdin != null) {
    session.stdin.add(Uint8List.fromList(utf8.encode(stdin)));
  }
  await session.stdin.close();
  final stdoutFuture = utf8.decoder.bind(session.stdout).join();
  final stderrFuture = utf8.decoder.bind(session.stderr).join();
  if (timeout != null) {
    await session.done.timeout(
      timeout,
      onTimeout: () {
        try {
          session.close();
        } catch (_) {}
      },
    );
    return _SshResult(
      await stdoutFuture.timeout(
        const Duration(seconds: 2),
        onTimeout: () => '',
      ),
      await stderrFuture.timeout(
        const Duration(seconds: 2),
        onTimeout: () => '',
      ),
      session.exitCode ?? 0,
    );
  }
  await session.done;
  return _SshResult(
    await stdoutFuture,
    await stderrFuture,
    session.exitCode ?? 0,
  );
}

String _safeRelative(String path) {
  var cleaned = path.trim().replaceAll(r'\', '/');
  while (cleaned.startsWith('./')) {
    cleaned = cleaned.substring(2);
  }
  if (cleaned.startsWith('/') || cleaned.split('/').contains('..')) {
    throw ArgumentError('Path must stay inside the session directory.');
  }
  return cleaned;
}

String _plainName(String name) {
  final trimmed = name.trim();
  if (trimmed.isEmpty || trimmed.contains('/') || trimmed.contains(r'\')) {
    throw ArgumentError('A plain file name is required.');
  }
  return trimmed;
}

bool _isUtf8(Uint8List bytes) {
  try {
    utf8.decode(bytes);
    return true;
  } on FormatException {
    return false;
  }
}

String? _imageMimeFor(String name, Uint8List bytes) {
  if (bytes.length >= 8 &&
      bytes[0] == 0x89 &&
      bytes[1] == 0x50 &&
      bytes[2] == 0x4E &&
      bytes[3] == 0x47) {
    return 'image/png';
  }
  if (bytes.length >= 3 &&
      bytes[0] == 0xFF &&
      bytes[1] == 0xD8 &&
      bytes[2] == 0xFF) {
    return 'image/jpeg';
  }
  if (bytes.length >= 6 &&
      bytes[0] == 0x47 &&
      bytes[1] == 0x49 &&
      bytes[2] == 0x46) {
    return 'image/gif';
  }
  if (bytes.length >= 12 &&
      String.fromCharCodes(bytes.sublist(0, 4)) == 'RIFF' &&
      String.fromCharCodes(bytes.sublist(8, 12)) == 'WEBP') {
    return 'image/webp';
  }
  final lower = name.toLowerCase();
  if (lower.endsWith('.png')) return 'image/png';
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
  if (lower.endsWith('.gif')) return 'image/gif';
  if (lower.endsWith('.webp')) return 'image/webp';
  return null;
}

Future<Uint8List> _readHead(File file, int limit) async {
  final handle = await file.open();
  try {
    final bytes = await handle.read(limit);
    return Uint8List.fromList(bytes);
  } finally {
    await handle.close();
  }
}

Future<String> _uniqueLocalFile(String directory, String name) async {
  final dot = name.lastIndexOf('.');
  final stem = dot > 0 ? name.substring(0, dot) : name;
  final ext = dot > 0 ? name.substring(dot) : '';
  for (var i = 0; i < 100; i++) {
    final candidate = i == 0 ? name : '$stem-$i$ext';
    final path = '$directory/$candidate';
    if (!await File(path).exists()) return path;
  }
  return '$directory/$stem-${_randomToken()}$ext';
}

Future<String> _uniqueRemotePath(
  SftpClient sftp,
  String directory,
  String name,
) async {
  final dot = name.lastIndexOf('.');
  final stem = dot > 0 ? name.substring(0, dot) : name;
  final ext = dot > 0 ? name.substring(dot) : '';
  for (var i = 0; i < 100; i++) {
    final candidate = i == 0 ? name : '$stem-$i$ext';
    final path = '$directory/$candidate';
    try {
      await sftp.stat(path);
    } catch (_) {
      return path;
    }
  }
  return '$directory/$stem-${_randomToken()}$ext';
}
