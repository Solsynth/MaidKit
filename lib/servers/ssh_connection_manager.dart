import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart';
import 'package:maid_kit/containers/container_models.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/platform/network_ping.dart';
import 'activity_models.dart';
import 'crontab_models.dart';
import 'maidcafe_debug.dart';
import 'database_models.dart';
import 'firewall_models.dart';
import 'package_models.dart';
import 'port_forwarding_models.dart';
import 'runtime_metrics_collector.dart';
import 'server_metrics_collector.dart';
import 'server_models.dart';
import 'ssh_agent_client.dart';
import 'ssh_proxy_connect.dart';
import 'socks5_protocol.dart';
import 'systemd_models.dart';
import 'tailscale_ssh_socket.dart';
import 'tailscale_service.dart';
import 'terminal_session_adapter.dart';
import 'terminal_branding.dart';
import 'tmux_control_client.dart';
import 'tmux_terminal.dart';
import 'web_server_adapter.dart';
import 'web_server_adapters.dart';
import 'web_server_models.dart';

typedef HostKeyApproval = Future<bool> Function(HostKeyPrompt prompt);

/// Resolves a server-issued keyboard-interactive challenge.
///
/// Returning null aborts the challenge, which lets the client skip to the next
/// authentication method. The returned list must line up with
/// [AuthChallenge.prompts].
typedef AuthChallengeApproval =
    Future<List<String>?> Function(AuthChallenge challenge);

/// Dials and authenticates one SSH client. Tests inject a fake to observe the
/// session requests a terminal makes, in order.
typedef SshClientConnector =
    Future<SSHClient> Function(
      Server server,
      ServerCredential credential,
      HostKeyApproval approve, {
      String? knownHostKeyFingerprint,
      void Function(String? methods)? onAuthMethods,
      AuthChallengeApproval? approveAuth,
      ServerProxy? proxy,
    });

class SshConnectionManager {
  SshConnectionManager(
    this._terminalAdapterFactory, {
    bool Function()? brandingEnvironmentEnabled,
    bool Function()? sudoAutofillEnabled,
    bool Function()? metricsEnabled,
    bool Function(Server server)? daemonOwnsStats,
    ServerMetricsCollector? metricsCollector,
    this._connect,
    this.onConnected,
  }) : _brandingEnvironmentEnabled = brandingEnvironmentEnabled ?? (() => true),
       _sudoAutofillEnabled = sudoAutofillEnabled ?? (() => true),
       _metricsEnabled = metricsEnabled ?? (() => true),
       _daemonOwnsStats = daemonOwnsStats ?? _neverDaemon,
       _metricsCollector = metricsCollector ?? AutoServerMetricsCollector();

  final TerminalSessionAdapterFactory Function() _terminalAdapterFactory;

  /// Overrides dialing for tests. When null, [_createClient] dials itself.
  final SshClientConnector? _connect;
  final bool Function() _brandingEnvironmentEnabled;
  final bool Function() _sudoAutofillEnabled;

  /// The app-wide metrics switch. Off means no statistics or system
  /// information command ever runs, so a host that keeps dropping its session
  /// under metric probes stays connected.
  final bool Function() _metricsEnabled;

  /// Whether the MaidCafe daemon, rather than this session, currently supplies
  /// [server]'s statistics. Its HTTP poll costs the host no exec, so the SSH
  /// collectors stand aside instead of collecting a second copy of readings
  /// nothing reads; the daemon's own failure withdraws its snapshot, which is
  /// what hands the numbers back to the collectors.
  final bool Function(Server server) _daemonOwnsStats;

  static bool _neverDaemon(Server server) => false;

  final ServerMetricsCollector _metricsCollector;

  /// Fired after a server's SSH session becomes connected. Used to start
  /// saved port-forwarding presets that opted into auto-start. Failures are
  /// handled by the caller; the connection itself is unaffected.
  final void Function(Server server)? onConnected;

  /// These clients are used exclusively for collecting server information.
  /// Terminal shells keep their own clients so reconnecting statistics never
  /// interrupts an interactive session.
  final _sessions = <int, SSHClient>{};

  /// Immediate jump-host relationships for retained SSH sessions. Keeping
  /// these relationships lets a disconnected parent tear down its children.
  final _sessionJumpHosts = <int, int?>{};
  final _terminals = <String, _TerminalConnection>{};

  /// Non-interactive SSH commands do not source the user's shell profile.
  /// Include common Homebrew and Docker Desktop locations explicitly so
  /// user-installed tools are discoverable on macOS and Linuxbrew hosts.
  static const _remoteToolPath =
      '/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin:'
      '/Applications/Docker.app/Contents/Resources/bin';
  final _controller = StreamController<List<SshSessionInfo>>.broadcast();
  final _portForwardController =
      StreamController<List<ActivePortForward>>.broadcast();
  final _states = <int, SshSessionInfo>{};
  final _portForwards = <String, _PortForwardingConnection>{};

  /// MaidCafe-owned listeners shared by every consumer that needs the same
  /// daemon target — statistics, tabs, agents and terminals each hold a lease
  /// instead of opening their own listener, so the forwarding list shows one
  /// tunnel per target rather than one per consumer.
  final _managedForwardIds = <String, String>{};
  final _managedForwardRefs = <String, int>{};
  final _managedForwardOpens = <String, Future<ActivePortForward>>{};
  var _nextTerminalId = 0;
  var _nextPortForwardId = 0;

  Stream<List<SshSessionInfo>> get sessions => _controller.stream;
  List<SshSessionInfo> get current => _states.values.toList();
  Stream<List<ActivePortForward>> get portForwards =>
      _portForwardController.stream;

  List<ActivePortForward> get currentPortForwards =>
      _portForwards.values.map((forward) => forward.info).toList();

  final _tmuxSessions = <String, _TmuxConnection>{};

  /// Where `tmux` was found per server, so repeated opens skip the probe.
  final tmuxPaths = TmuxPathCache();

  Future<ActivePortForward> startPortForward({
    required Server server,
    required PortForwardDirection direction,
    required PortForwardKind kind,
    required String bindHost,
    required int bindPort,
    String targetHost = '',
    int targetPort = 0,
    PortForwardOwner owner = PortForwardOwner.user,
  }) async {
    final client = clientFor(server.id);
    if (client == null) throw const ServerConnectionRequiredException();
    if (kind == PortForwardKind.socks5 &&
        direction == PortForwardDirection.remote) {
      throw ArgumentError(
        'SOCKS5 forwarding is only available in the local direction.',
      );
    }
    if (owner == PortForwardOwner.maidCafe) {
      return _acquireManagedPortForward(
        server: server,
        client: client,
        direction: direction,
        kind: kind,
        bindHost: bindHost,
        bindPort: bindPort,
        targetHost: targetHost,
        targetPort: targetPort,
      );
    }
    return _openPortForward(
      server: server,
      client: client,
      direction: direction,
      kind: kind,
      bindHost: bindHost,
      bindPort: bindPort,
      targetHost: targetHost,
      targetPort: targetPort,
      owner: owner,
    );
  }

  String _managedForwardKey({
    required Server server,
    required PortForwardDirection direction,
    required PortForwardKind kind,
    required String bindHost,
    required int bindPort,
    required String targetHost,
    required int targetPort,
  }) => [
    server.id,
    direction.name,
    kind.name,
    bindHost,
    bindPort,
    targetHost,
    targetPort,
  ].join('|');

  Future<ActivePortForward> _acquireManagedPortForward({
    required Server server,
    required SSHClient client,
    required PortForwardDirection direction,
    required PortForwardKind kind,
    required String bindHost,
    required int bindPort,
    required String targetHost,
    required int targetPort,
  }) async {
    final key = _managedForwardKey(
      server: server,
      direction: direction,
      kind: kind,
      bindHost: bindHost,
      bindPort: bindPort,
      targetHost: targetHost,
      targetPort: targetPort,
    );
    while (true) {
      final existingId = _managedForwardIds[key];
      if (existingId != null) {
        final existing = _portForwards[existingId];
        if (existing != null) {
          _managedForwardRefs[existingId] =
              (_managedForwardRefs[existingId] ?? 1) + 1;
          return existing.info;
        }
      }
      final pending = _managedForwardOpens[key];
      if (pending != null) {
        try {
          await pending;
        } catch (_) {
          // The opener failed; this caller retries with its own attempt.
        }
        continue;
      }
      final completer = Completer<ActivePortForward>();
      _managedForwardOpens[key] = completer.future;
      completer.future.ignore();
      try {
        final info = await _openPortForward(
          server: server,
          client: client,
          direction: direction,
          kind: kind,
          bindHost: bindHost,
          bindPort: bindPort,
          targetHost: targetHost,
          targetPort: targetPort,
          owner: PortForwardOwner.maidCafe,
        );
        _managedForwardIds[key] = info.id;
        _managedForwardRefs[info.id] = 1;
        completer.complete(info);
        return info;
      } catch (error, stackTrace) {
        completer.completeError(error, stackTrace);
        rethrow;
      } finally {
        if (identical(_managedForwardOpens[key], completer.future)) {
          _managedForwardOpens.remove(key);
        }
      }
    }
  }

  Future<ActivePortForward> _openPortForward({
    required Server server,
    required SSHClient client,
    required PortForwardDirection direction,
    required PortForwardKind kind,
    required String bindHost,
    required int bindPort,
    required String targetHost,
    required int targetPort,
    required PortForwardOwner owner,
  }) async {
    final id = 'forward-${_nextPortForwardId++}';
    var info = ActivePortForward(
      id: id,
      serverId: server.id,
      serverName: server.name,
      direction: direction,
      kind: kind,
      bindHost: bindHost,
      bindPort: bindPort,
      targetHost: targetHost,
      targetPort: targetPort,
      owner: owner,
    );

    late final _PortForwardingConnection connection;
    if (direction == PortForwardDirection.local) {
      final listener = await ServerSocket.bind(bindHost, bindPort);
      info = info.copyWith(bindPort: listener.port);
      connection = _PortForwardingConnection.local(info, listener);
      connection.subscription = listener.listen(
        (socket) {
          unawaited(
            kind == PortForwardKind.socks5
                ? _pipeSocks5Connection(client, socket)
                : _pipeLocalConnection(client, socket, targetHost, targetPort),
          );
        },
        onError: (_, _) => unawaited(_stopPortForward(id, allowManaged: true)),
      );
    } else {
      final remote = await client.forwardRemote(host: bindHost, port: bindPort);
      if (remote == null) {
        throw StateError(
          'The SSH server refused to listen on $bindHost:$bindPort.',
        );
      }
      connection = _PortForwardingConnection.remote(info, remote);
      connection.subscription = remote.connections.listen(
        (channel) {
          unawaited(_pipeRemoteConnection(channel, targetHost, targetPort));
        },
        onError: (_, _) => unawaited(_stopPortForward(id, allowManaged: true)),
      );
    }
    _portForwards[id] = connection;
    maidCafeLog(
      'port forward $id for server ${server.id} (${info.owner.name}) '
      'started: ${info.bindHost}:${info.bindPort} → $targetHost:$targetPort',
    );
    _emitPortForwards();
    return info;
  }

  Future<void> stopPortForward(String id) => _stopPortForward(id);

  /// Releases one MaidCafe-owned consumer's lease on [id]. The listener closes
  /// only when the last consumer releases it.
  Future<void> stopManagedPortForward(String id) async {
    final refs = _managedForwardRefs[id];
    if (refs != null && refs > 1) {
      _managedForwardRefs[id] = refs - 1;
      return;
    }
    await _stopPortForward(id, allowManaged: true);
  }

  Future<void> _stopPortForward(String id, {bool allowManaged = false}) async {
    final forward = _portForwards[id];
    if (forward == null || (forward.info.isManaged && !allowManaged)) {
      return;
    }
    maidCafeLog(
      'port forward $id for server ${forward.info.serverId} '
      '(${forward.info.owner.name}) stopped',
    );
    _portForwards.remove(id);
    _managedForwardRefs.remove(id);
    _managedForwardIds.removeWhere((_, forwardId) => forwardId == id);
    await forward.close();
    _emitPortForwards();
  }

  Future<void> _pipeLocalConnection(
    SSHClient client,
    Socket socket,
    String targetHost,
    int targetPort,
  ) async {
    try {
      final channel = await client.forwardLocal(
        targetHost,
        targetPort,
        localHost: socket.remoteAddress.address,
        localPort: socket.remotePort,
      );
      // Both directions are guarded. The local end is closed by whoever
      // finishes first — a daemon terminal tab closing, a forward stopping —
      // and the peer keeps sending into a socket that is already gone. An
      // unguarded pipe raises there, and dartssh2 turns an exception raised
      // while handling a packet into a transport error: the whole SSH
      // connection would close, taking every other session on it down with the
      // forward that only this one terminal needed.
      _pipeForward(channel.stream.cast<List<int>>(), socket, socket.close);
      _pipeForward(socket.cast<List<int>>(), channel.sink, channel.sink.close);
    } catch (_) {
      await socket.close();
    }
  }

  /// Pumps [source] into [sink], closing [onDone] and swallowing either end's
  /// failure. Forwarding is best-effort by nature: the terminal stops working
  /// when its tunnel breaks, but an error here must not escape as an unhandled
  /// async error (or, worse, as a transport error on the SSH connection).
  void _pipeForward(
    Stream<List<int>> source,
    StreamSink<List<int>> sink,
    Future<void> Function() close,
  ) {
    unawaited(
      source
          .pipe(sink)
          .catchError((Object _) {})
          .whenComplete(() => unawaited(close().catchError((Object _) {}))),
    );
  }

  /// Runs a SOCKS5 server handshake on a locally accepted [socket], then
  /// tunnels the client's traffic to the destination it chose over an SSH
  /// direct-tcpip channel. DNS for domain destinations happens on the SSH
  /// server, matching plain TCP forwarding.
  Future<void> _pipeSocks5Connection(SSHClient client, Socket socket) async {
    final handshake = Socks5ServerHandshake(socket, socket);
    try {
      final destination = await handshake.negotiate();
      final channel = await client.forwardLocal(
        destination.host,
        destination.port,
        localHost: socket.remoteAddress.address,
        localPort: socket.remotePort,
      );
      handshake.startPump();
      _pipeForward(handshake.stream.cast<List<int>>(), channel.sink, () async {
        await handshake.dispose();
      });
      _pipeForward(channel.stream.cast<List<int>>(), socket, socket.close);
    } on Socks5ProtocolException {
      // The failure reply was already sent (or none applies); just close.
      await handshake.dispose();
      await socket.close();
    } catch (_) {
      // The handshake succeeded but the tunnel could not be opened.
      try {
        socket.add(const [0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0]);
      } catch (_) {}
      await handshake.dispose();
      await socket.close();
    }
  }

  Future<void> _pipeRemoteConnection(
    SSHForwardChannel channel,
    String targetHost,
    int targetPort,
  ) async {
    try {
      final socket = await Socket.connect(targetHost, targetPort);
      // Guarded for the same reason as _pipeLocalConnection: a broken forward
      // is a failed forward, never a failed SSH transport.
      _pipeForward(channel.stream.cast<List<int>>(), socket, socket.close);
      _pipeForward(socket.cast<List<int>>(), channel.sink, channel.sink.close);
    } catch (_) {
      await channel.sink.close();
    }
  }

  void _emitPortForwards() => _portForwardController.add(currentPortForwards);

  /// Returns the retained authenticated client for [serverId], if available.
  ///
  /// Feature code should reuse this client for remote operations instead of
  /// opening a second transport connection.
  SSHClient? clientFor(int serverId) {
    final client = _sessions[serverId];
    return client == null || client.isClosed ? null : client;
  }

  Future<T> withClient<T>(
    int serverId,
    Future<T> Function(SSHClient client) run,
  ) {
    final client = clientFor(serverId);
    if (client == null) throw const ServerConnectionRequiredException();
    return run(client);
  }

  Future<TerminalSessionHandle> openTerminal(
    Server server,
    ServerCredential credential,
    HostKeyApproval approve, {
    String? knownHostKeyFingerprint,
    String? initialDirectory,
    ServerProxy? proxy,
    Map<String, String>? environment,
    List<String>? initialScripts,
    String? initialOutput,
    AuthChallengeApproval? approveAuth,
  }) async {
    final client = await _createClient(
      server,
      credential,
      approve,
      knownHostKeyFingerprint: knownHostKeyFingerprint,
      approveAuth: approveAuth,
      proxy: proxy,
    );
    // The shell must be opened before the branding dialect is probed. PAM
    // prints the login banner (pam_motd and friends) only for the first
    // session on a connection, so a dialect probe issued ahead of the shell
    // silently swallows the motd, the distribution welcome, and any auto-run
    // login output (issue #105).
    //
    // Do not send the branding variable as an SSH environment request either:
    // servers commonly reject TERM_PROGRAM unless it is listed in AcceptEnv,
    // so the dialect command below sets it inside the shell instead.
    final shellEnvironment = <String, String>{...?environment};
    final shell = await _openShell(client, shellEnvironment);
    final terminal = _terminalAdapterFactory().create();
    final terminalId = 'terminal-${_nextTerminalId++}';
    // Completed on a normal shell exit or an explicit close; left open across
    // unexpected disconnects so the pane survives to reconnect.
    final doneCompleter = Completer<void>();
    final binding = TerminalSessionBinding(
      adapter: terminal,
      stdout: shell.stdout,
      stderr: shell.stderr,
      send: shell.write,
      resize: (event) => shell.resizeTerminal(
        event.columns,
        event.rows,
        event.pixelWidth,
        event.pixelHeight,
      ),
      // Password-type credentials double as the sudo autofill secret for the
      // interactive shell; key-based connections have no secret to send. The
      // toggle in Settings lets users opt out so the stored credential is
      // never written to the shell.
      autoFillSecret: sudoAutofillSecretFor(
        credential,
        enabled: _sudoAutofillEnabled(),
      ),
    );
    // Surface the sudo autofill reason to the terminal UI so it can hint
    // "press Enter to fill the saved password" at the cursor.
    terminal.bindSudoAutofill(binding.autofillReady);
    _terminals[terminalId] = _TerminalConnection(
      serverId: server.id,
      jumpHostServerId: server.jumpHostServerId,
      reconnect: _TerminalReconnect(
        server: server,
        credential: credential,
        approve: approve,
        knownHostKeyFingerprint: knownHostKeyFingerprint,
        proxy: proxy,
        approveAuth: approveAuth,
        initialDirectory: initialDirectory,
        environment: shellEnvironment,
      ),
      doneCompleter: doneCompleter,
      client: client,
      shell: shell,
      binding: binding,
    );
    // Restored sessions replay their prior scrollback into the renderer
    // before the shell's first output is delivered, so the history lands
    // above the fresh prompt deterministically. The content is drawn into
    // the terminal buffer only and never reaches the shell.
    if (initialOutput != null && initialOutput.isNotEmpty) {
      terminal.replayHistory(initialOutput);
    }
    _watchShellEnded(terminalId, client, shell);
    final brandingDialect = _brandingEnvironmentEnabled()
        ? await _detectRemoteShellDialect(client, server)
        : null;
    if (brandingDialect != null) {
      // Neofetch prioritizes SSH_CONNECTION/SSH_TTY over TERM_PROGRAM. Keep
      // this scoped to the interactive shell so it can identify MaidKit
      // instead of displaying the server's allocated /dev/pts/* path.
      shell.write(utf8.encode(terminalBrandingCommand(brandingDialect)));
    }
    final directory = initialDirectory?.trim();
    if (directory != null && directory.isNotEmpty) {
      // Move into the requested remote folder after the shell starts. Quote the
      // path so spaces and special characters remain literal.
      shell.write(utf8.encode('cd ${_shellSingleQuote(directory)}\n'));
    }
    // Configured initial snippets run once the shell is ready, after any
    // requested directory change. They are written as typed commands so the
    // user sees and can interrupt them.
    for (final script in initialScripts ?? const <String>[]) {
      if (script.trim().isEmpty) continue;
      shell.write(utf8.encode('$script\n'));
    }
    return TerminalSessionHandle(
      id: terminalId,
      adapter: terminal,
      done: doneCompleter.future,
    );
  }

  /// Opens a tmux control-mode client on [server]'s host.
  ///
  /// The shell channel runs `tmux -CC new-session -A -s <sessionName>` with an
  /// allocated pty, which control mode requires; the session is created on
  /// first use and attached to on every later open, so a terminal survives its
  /// transport. [enableMouse] applies to sessions this call creates, never to
  /// one it merely attaches to.
  Future<TmuxSshSession> openTmuxControl(
    Server server,
    ServerCredential credential,
    HostKeyApproval approve, {
    String? knownHostKeyFingerprint,
    ServerProxy? proxy,
    AuthChallengeApproval? approveAuth,
    required String tmuxPath,
    required String sessionName,
    String? initialDirectory,
    Map<String, String>? environment,
    bool enableMouse = false,
  }) async {
    final client = await _createClient(
      server,
      credential,
      approve,
      knownHostKeyFingerprint: knownHostKeyFingerprint,
      approveAuth: approveAuth,
      proxy: proxy,
    );
    final command =
        'exec ${_shellSingleQuote(tmuxPath)} -CC new-session -A '
        '-P -F ${_shellSingleQuote(TmuxControlClient.newSessionFormat)} -s '
        '${_shellSingleQuote(sessionName)}'
        '${initialDirectory == null || initialDirectory.trim().isEmpty ? '' : ' -c ${_shellSingleQuote(initialDirectory.trim())}'}\n';
    final shell = await _openShell(
      client,
      environment ?? const <String, String>{},
      initialCommand: command,
    );
    final sessionId = 'tmux-ssh-${_nextTerminalId++}';
    final doneCompleter = Completer<void>();
    final control = TmuxControlClient(
      output: shell.stdout,
      write: (bytes) => shell.write(Uint8List.fromList(bytes)),
      enableMouse: enableMouse,
      onClosed: (reason) {
        // The control client is gone. The tmux session may still be running on
        // the host — only detaching or killing ends it — so the pane is done
        // even though the session is not.
        if (!doneCompleter.isCompleted) doneCompleter.complete();
      },
    );
    _tmuxSessions[sessionId] = _TmuxConnection(
      client: client,
      shell: shell,
      control: control,
      doneCompleter: doneCompleter,
    );
    return TmuxSshSession(
      id: sessionId,
      control: control,
      done: doneCompleter.future,
      closeTransport: () => _closeTmuxSession(sessionId),
    );
  }

  Future<RemoteShellDialect> _detectRemoteShellDialect(
    SSHClient client,
    Server server,
  ) async {
    // `getent` is a plain external command, so the probe itself is valid in
    // POSIX shells and fish without relying on their assignment syntax.
    final passwd = await _probeRemoteCommand(
      client,
      'getent passwd ${_shellSingleQuote(server.username)}',
    );
    final loginShell = _loginShellFromPasswd(passwd);
    if (loginShell != null) return detectRemoteShellDialect(loginShell);

    // Some minimal images do not install getent. `$SHELL` is shared by POSIX
    // shells and fish, which covers the common fallback without assuming that
    // `export` is available.
    final shellVariable = await _probeRemoteCommand(
      client,
      r'''printf '%s' "$SHELL"''',
    );
    if (shellVariable.trim().isNotEmpty) {
      return detectRemoteShellDialect(shellVariable);
    }

    // Windows OpenSSH commonly starts cmd.exe or PowerShell without setting
    // SHELL. These probes are inert on Unix shells: their marker remains
    // literal and is discarded.
    final powershellVersion = await _probeRemoteCommand(
      client,
      r'''echo $PSVersionTable.PSVersion''',
    );
    if (RegExp(r'^\d+(?:\.\d+)+$').hasMatch(powershellVersion.trim())) {
      return RemoteShellDialect.powershell;
    }
    final comspec = await _probeRemoteCommand(client, r'''echo %COMSPEC%''');
    if (RegExp(
      r'(?:[/\\])cmd(?:\.exe)?$',
      caseSensitive: false,
    ).hasMatch(comspec.trim())) {
      return RemoteShellDialect.cmd;
    }
    return RemoteShellDialect.posix;
  }

  Future<String> _probeRemoteCommand(SSHClient client, String command) async {
    try {
      final session = await client.execute(command);
      final stdout = utf8.decoder.bind(session.stdout).join();
      final stderr = utf8.decoder.bind(session.stderr).join();
      await session.done;
      final output = await Future.wait([stdout, stderr]);
      return output.first;
    } catch (_) {
      return '';
    }
  }

  String? _loginShellFromPasswd(String output) {
    for (final line in output.split(RegExp(r'\r?\n'))) {
      final fields = line.split(':');
      if (fields.length < 7) continue;
      final shell = fields[6].trim();
      if (shell.isNotEmpty) return shell;
    }
    return null;
  }

  /// POSIX-safe single-quoted string for remote shell commands.
  static String _shellSingleQuote(String value) =>
      "'${value.replaceAll("'", "'\\''")}'";

  Future<void> closeTerminal(String terminalId) async {
    if (_tmuxSessions.containsKey(terminalId)) {
      await _closeTmuxSession(terminalId);
      return;
    }
    final terminal = _terminals.remove(terminalId);
    if (terminal == null) return;
    if (!terminal.doneCompleter.isCompleted) terminal.doneCompleter.complete();
    terminal.reconnectInput?.cancel();
    terminal.reconnectInput = null;
    // The remote shell may already have closed its channel by the time this
    // runs. Treat those close races as successful cleanup rather than letting
    // an `exit` command escape as an unhandled error.
    try {
      await terminal.shell.stdin.close();
    } catch (_) {}
    try {
      await terminal.binding.close();
    } catch (_) {}
    // `binding.close()` disposes the adapter only while the session is live.
    // A terminal retained after a disconnect closed its binding with the
    // adapter kept; release it here regardless (dispose is idempotent).
    try {
      await terminal.binding.adapter.dispose();
    } catch (_) {}
    terminal.client.close();
  }

  /// Cuts a tmux control-mode shell loose.
  ///
  /// Only the transport goes: the tmux session keeps running on the host, so a
  /// later open attaches to it again.
  Future<void> _closeTmuxSession(String sessionId) async {
    final session = _tmuxSessions.remove(sessionId);
    if (session == null) return;
    if (!session.doneCompleter.isCompleted) session.doneCompleter.complete();
    try {
      await session.control.dispose();
    } catch (_) {}
    try {
      await session.shell.stdin.close();
    } catch (_) {}
    session.client.close();
  }

  /// Opens an interactive shell on [client] with the given environment.
  ///
  /// [initialCommand] is written to the pty as its first input, before any
  /// other byte: a tmux control-mode client must start as the shell's only
  /// command, so nothing may be typed ahead of it.
  ///
  /// Closing the client on failure mirrors [openTerminal]'s original behavior:
  /// a shell request that cannot be answered must not leak the connection.
  Future<SSHSession> _openShell(
    SSHClient client,
    Map<String, String> environment, {
    String? initialCommand,
  }) async {
    final shell = await _openShellPty(client, environment);
    if (initialCommand != null) shell.write(utf8.encode(initialCommand));
    return shell;
  }

  Future<SSHSession> _openShellPty(
    SSHClient client,
    Map<String, String> environment,
  ) async {
    try {
      return await client.shell(
        pty: const SSHPtyConfig(type: 'xterm-256color', width: 120, height: 36),
        environment: environment.isEmpty ? null : environment,
      );
    } catch (_) {
      client.close();
      rethrow;
    }
  }

  /// Measures an SSH command round trip for an open terminal connection.
  ///
  /// Using the existing authenticated transport makes this work when ICMP is
  /// unavailable and avoids opening an additional socket just for the status
  /// bar.
  Future<Duration?> measureTerminalLatency(String terminalId) async {
    final terminal = _terminals[terminalId];
    if (terminal == null || terminal.client.isClosed) return null;

    final latency = await _probeLatency(terminal.client);
    return latency != null && identical(_terminals[terminalId], terminal)
        ? latency
        : null;
  }

  /// Watches one shell for its end and routes it to the normal or reconnect
  /// path.
  ///
  /// The client's transport completes with an error when the network drops out
  /// from under the shell; a clean transport close (the peer, or our own
  /// teardown after an `exit`) does not. The flag is set by the client's own
  /// close handler before [SSHSession.done] completes, so it is authoritative
  /// by the time the shell ends.
  void _watchShellEnded(String terminalId, SSHClient client, SSHSession shell) {
    var transportFailed = false;
    client.done.then<void>(
      (_) {},
      onError: (Object _, StackTrace _) => transportFailed = true,
    );
    // A remote shell ending is normal (`exit`, a logout, or a network drop).
    // Do not use `whenComplete` here: its returned future re-emits an SSH
    // channel error and, because this is fire-and-forget cleanup, would become
    // an unhandled application error.
    shell.done.then<void>(
      (_) => _handleShellEnded(terminalId, shell, unexpected: transportFailed),
      onError: (_, _) => _handleShellEnded(terminalId, shell, unexpected: true),
    );
  }

  void _handleShellEnded(
    String terminalId,
    SSHSession shell, {
    required bool unexpected,
  }) {
    final connection = _terminals[terminalId];
    if (connection == null || !identical(connection.shell, shell)) return;
    if (unexpected) {
      _markDisconnected(terminalId, connection);
    } else {
      unawaited(closeTerminal(terminalId).catchError((_) {}));
    }
  }

  /// Retains the terminal after an unexpected disconnect: keeps the adapter
  /// and its scrollback, prints the reconnect hint, and watches offline input
  /// for the `reconnect` command.
  void _markDisconnected(String terminalId, _TerminalConnection connection) {
    if (connection.disconnected) return;
    connection.disconnected = true;
    // The shell streams have already closed; release the wiring without
    // disposing the adapter so the pane keeps its scrollback while it waits.
    unawaited(
      connection.binding.close(disposeAdapter: false).catchError((_) {}),
    );
    connection.binding.adapter.write(
      utf8.encode('\r\n\r\n${'sessionsUnexpectedDisconnect'.tr()}\r\n'),
    );
    connection.reconnectInput = _armReconnectInput(terminalId, connection);
  }

  /// Listens to offline keystrokes, echoing them locally and firing
  /// [_reconnect] when the user submits the `reconnect` command.
  StreamSubscription<Uint8List> _armReconnectInput(
    String terminalId,
    _TerminalConnection connection,
  ) {
    final adapter = connection.binding.adapter;
    final line = BytesBuilder(copy: false);
    return adapter.outgoingBytes.listen((bytes) {
      if (connection.reconnecting) return;
      final echo = BytesBuilder(copy: false);
      for (final byte in bytes) {
        if (byte == 0x0d || byte == 0x0a) {
          // Normalize line endings so the offline echo reads as a newline.
          echo.add(const [0x0d, 0x0a]);
          final command = utf8
              .decode(line.takeBytes(), allowMalformed: true)
              .trim();
          if (command == 'reconnect') {
            unawaited(_reconnect(terminalId, connection));
          } else if (command.isNotEmpty) {
            adapter.write(
              utf8.encode('${'sessionsUnexpectedDisconnect'.tr()}\r\n'),
            );
          }
        } else {
          line.addByte(byte);
          echo.addByte(byte);
        }
      }
      if (echo.length > 0) adapter.write(echo.takeBytes());
    });
  }

  /// Re-dials the same host and rewires the retained adapter to a fresh shell.
  ///
  /// On success the pane stays put and the new shell picks up where the old
  /// one left off; on failure the pane stays disconnected and re-arms the
  /// `reconnect` command so the user can retry.
  Future<void> _reconnect(
    String terminalId,
    _TerminalConnection connection,
  ) async {
    if (connection.reconnecting) return;
    connection.reconnecting = true;
    connection.reconnectInput?.cancel();
    connection.reconnectInput = null;
    final adapter = connection.binding.adapter;
    adapter.write(utf8.encode('${'sessionsReconnecting'.tr()}\r\n'));
    try {
      final reconnect = connection.reconnect;
      final client = await _createClient(
        reconnect.server,
        reconnect.credential,
        reconnect.approve,
        knownHostKeyFingerprint: reconnect.knownHostKeyFingerprint,
        approveAuth: reconnect.approveAuth,
        proxy: reconnect.proxy,
      );
      // The pane may have been closed while the dial was in flight.
      if (!identical(_terminals[terminalId], connection)) {
        client.close();
        return;
      }
      final shell = await _openShell(client, reconnect.environment);
      if (!identical(_terminals[terminalId], connection)) {
        client.close();
        return;
      }
      RemoteShellDialect? brandingDialect;
      if (_brandingEnvironmentEnabled()) {
        try {
          brandingDialect = await _detectRemoteShellDialect(
            client,
            reconnect.server,
          );
        } catch (_) {
          brandingDialect = null;
        }
      }
      final binding = TerminalSessionBinding(
        adapter: adapter,
        stdout: shell.stdout,
        stderr: shell.stderr,
        send: shell.write,
        resize: (event) => shell.resizeTerminal(
          event.columns,
          event.rows,
          event.pixelWidth,
          event.pixelHeight,
        ),
        autoFillSecret: sudoAutofillSecretFor(
          reconnect.credential,
          enabled: _sudoAutofillEnabled(),
        ),
      );
      adapter.bindSudoAutofill(binding.autofillReady);
      connection.client = client;
      connection.shell = shell;
      connection.binding = binding;
      connection.disconnected = false;
      connection.reconnecting = false;
      _watchShellEnded(terminalId, client, shell);
      if (brandingDialect != null) {
        shell.write(utf8.encode(terminalBrandingCommand(brandingDialect)));
      }
      // Return to where the user was: the live OSC 7 directory when known,
      // else the directory the session originally opened in.
      final directory = adapter.currentDirectory ?? reconnect.initialDirectory;
      if (directory != null && directory.isNotEmpty) {
        shell.write(utf8.encode('cd ${_shellSingleQuote(directory)}\n'));
      }
      adapter.write(utf8.encode('${'sessionsReconnected'.tr()}\r\n'));
    } catch (error) {
      connection.reconnecting = false;
      if (!identical(_terminals[terminalId], connection)) return;
      adapter.write(
        utf8.encode(
          '\r\n${'sessionsReconnectFailed'.tr(args: [error.toString()])}\r\n',
        ),
      );
      adapter.write(utf8.encode('${'sessionsUnexpectedDisconnect'.tr()}\r\n'));
      connection.reconnectInput = _armReconnectInput(terminalId, connection);
    }
  }

  /// Whether a statistics probe over SSH would collect anything anyone reads.
  ///
  /// Three things can make it pointless: the app-wide switch is off, the row
  /// does not collect statistics, or the MaidCafe daemon currently serves them.
  /// The last one is the daemon-first rule: its HTTP poll costs the host no
  /// exec, so running the collectors too would be a second copy.
  bool collectsStatsOverSsh(Server server) =>
      _metricsEnabled() && server.collectStats && !_daemonOwnsStats(server);

  /// Refreshes a connected server's detail readings.
  ///
  /// Statistics are collected only while the daemon is not serving them; see
  /// [collectsStatsOverSsh]. System information has no daemon route, so it is
  /// read either way.
  Future<void> refreshServerInfo(Server server) async {
    final client = clientFor(server.id);
    final state = _states[server.id];
    if (client == null || client.isClosed || state == null) return;
    await _refreshNetworkLatency(server, state);
    if (!_metricsEnabled()) return;
    if (collectsStatsOverSsh(server)) {
      await _refreshStats(client, _states[server.id] ?? state);
    }
    if (server.collectSystemInfo) {
      await _refreshSystemInfo(client, _states[server.id] ?? state);
    }
  }

  /// Refreshes only the dynamic, low-cost metrics used by server lists and
  /// background connections. Detail pages call [refreshServerInfo] instead.
  Future<void> refreshBasicServerInfo(Server server) async {
    final client = clientFor(server.id);
    final state = _states[server.id];
    if (client == null || client.isClosed || state == null) return;
    await _refreshNetworkLatency(server, state);
    if (!_metricsEnabled()) return;
    if (collectsStatsOverSsh(server)) {
      await _refreshStats(client, _states[server.id] ?? state);
    }
  }

  Future<void> _refreshNetworkLatency(
    Server server,
    SshSessionInfo state,
  ) async {
    if (!_supportsDirectNetworkPing(server)) return;
    final client = _sessions[server.id];
    if (client == null || client.isClosed) return;
    final latency = await _probeNetworkLatency(server.host);
    if (latency == null || !identical(_sessions[server.id], client)) return;
    _set((_states[server.id] ?? state).copyWith(networkLatency: latency));
  }

  bool _supportsDirectNetworkPing(Server server) =>
      server.jumpHostServerId == null &&
      (server.proxyType == null ||
          server.proxyType == ServerProxyType.none.name);

  Future<Duration?> _probeNetworkLatency(String host) async {
    // A browser cannot spawn an OS ping, and the web stand-in for
    // `package:dart_ping` throws instead of probing.
    if (kIsWeb) return null;
    try {
      final event = await Ping(
        host,
        count: 1,
        timeout: 2,
      ).stream.first.timeout(const Duration(seconds: 4));
      return event is PingResponse ? event.time : null;
    } catch (_) {
      return null;
    }
  }

  /// Measures one SSH command round trip on [client], or returns `null` if
  /// the probe fails.
  Future<Duration?> _probeLatency(SSHClient client) async {
    final stopwatch = Stopwatch()..start();
    try {
      final session = await client.execute(':');
      await session.done;
      return stopwatch.elapsed;
    } catch (_) {
      return null;
    }
  }

  static const processListLimit = 250;

  Future<List<ServerProcess>> listProcesses(int serverId) async {
    return withClient(serverId, (client) async {
      // Sort once on the host so head keeps top CPU/RSS-relevant rows without
      // shipping the entire process table. Avoid polling this every few seconds
      // when the Processes tab is not visible.
      final windowsResult = await _execute(
        client,
        _windowsProcessCommand(processListLimit),
      );
      if (windowsResult.exitCode == 0 &&
          windowsResult.stdout.contains('--WINDOWS--')) {
        return windowsResult.stdout
            .split('\n')
            .where((line) => !line.startsWith('--WINDOWS--'))
            .map(_parseProcess)
            .whereType<ServerProcess>()
            .toList();
      }
      final session = await client.execute('''sh -c '
if ps -eo pid=,user=,%cpu=,%mem=,rss=,comm= --sort=-%cpu >/dev/null 2>&1; then
  ps -eo pid=,user=,%cpu=,%mem=,rss=,comm= --sort=-%cpu | head -n $processListLimit
else
  ps -Ao pid=,user=,%cpu=,%mem=,rss=,comm= -r | head -n $processListLimit
fi
' ''');
      final output = await utf8.decoder.bind(session.stdout).join();
      await session.done;
      return output
          .split('\n')
          .map(_parseProcess)
          .whereType<ServerProcess>()
          .toList();
    });
  }

  /// Collects a per-runtime snapshot (java/dotnet/python) over direct SSH,
  /// mirroring the daemon's `runtimes` payload. Returns null when the SSH
  /// ps commands fail entirely (caller falls back to the daemon channel).
  Future<RuntimeSnapshot?> refreshRuntimeMetrics(int serverId) {
    return withClient(
      serverId,
      (client) => collectRuntimeMetricsOverSsh(client),
    );
  }

  /// Sends SIGKILL to [pid] on the remote host.
  ///
  /// Tries as the SSH user first; if that fails and elevation is available
  /// (root session or sudo), retries with privileges so other users' processes
  /// can be killed from a normal admin login.
  Future<void> killProcess(
    int serverId, {
    required int pid,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    if (pid <= 1) {
      throw StateError('Refusing to send SIGKILL to pid $pid.');
    }
    await withClient(serverId, (client) async {
      final command = 'kill -s KILL -- $pid';
      var result = await _execute(client, command);
      if (result.exitCode == 0) return;

      if (!sshUserIsRoot) {
        final elevated = await _execute(
          client,
          '${_rootPrefix(false, sudoPassword)}$command',
          stdin: _rootStdin(false, sudoPassword),
        );
        if (elevated.exitCode == 0) return;
        result = elevated;
      }

      throw Exception(_commandError(result));
    });
  }

  /// Detects package tools available on the remote host and reads its pending
  /// update list with the preferred tool. No package indexes are changed.
  Future<PackageManagerStatus> getPackageManagerStatus(
    int serverId, {
    PackageManager? preferredManager,
  }) async {
    return withClient(serverId, (client) async {
      const managers = PackageManager.values;
      final detected = <PackageManager>[];
      for (final manager in managers) {
        final executable = _packageExecutable(manager);
        final result = await _execute(client, 'command -v $executable');
        if (result.exitCode == 0) detected.add(manager);
      }
      if (detected.isEmpty) {
        return const PackageManagerStatus(
          available: [],
          manager: null,
          installedPackageCount: null,
          outdatedPackages: [],
        );
      }
      final manager = detected.contains(preferredManager)
          ? preferredManager!
          : detected.first;
      final installed = await _execute(
        client,
        _installedPackageCountCommand(manager),
      );
      final updates = await _execute(client, _packageOutdatedCommand(manager));
      // Each package manager uses a non-zero exit status to describe an empty
      // update list in at least some releases, so parse stdout regardless.
      return PackageManagerStatus(
        available: detected,
        manager: manager,
        installedPackageCount: int.tryParse(installed.stdout.trim()),
        outdatedPackages: _parsePackageNames(updates.stdout),
      );
    });
  }

  Future<List<PackageSearchResult>> searchPackages(
    int serverId, {
    required PackageManager manager,
    required String query,
  }) async {
    final term = query.trim();
    if (term.isEmpty) return const [];
    if (!_safePackageName(term)) {
      throw ArgumentError.value(
        query,
        'query',
        'Use a package name or prefix.',
      );
    }
    return withClient(serverId, (client) async {
      final result = await _execute(
        client,
        _packageSearchCommand(manager, term),
      );
      if (result.exitCode != 0 && result.stdout.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      final packages = _parsePackageSearch(result.stdout);
      if (packages.isEmpty) return packages;
      final installed = await _execute(
        client,
        _packageInstallationStatusCommand(manager, packages.map((p) => p.name)),
      );
      final installedNames = _parseInstalledPackageNames(installed.stdout);
      return [
        for (final package in packages)
          PackageSearchResult(
            name: package.name,
            version: package.version,
            description: package.description,
            installed: installedNames.contains(package.name),
          ),
      ];
    });
  }

  Future<void> runPackageAction(
    int serverId, {
    required PackageManager manager,
    required PackageAction action,
    String? packageName,
    required bool sshUserIsRoot,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final name = packageName?.trim();
    if ((action == PackageAction.install || action == PackageAction.remove) &&
        (name == null || !_safePackageName(name))) {
      throw ArgumentError.value(
        packageName,
        'packageName',
        'Invalid package name.',
      );
    }
    final display = _packageActionCommand(manager, action, name);
    await withClient(serverId, (client) async {
      onOutput?.call('\$ $display\n');
      final requiresElevation = manager.requiresElevation && !sshUserIsRoot;
      final prefix = !requiresElevation
          ? ''
          : (sudoPassword == null ? 'sudo -n ' : 'sudo -S -p "" ');
      final result = await _executeStreaming(
        client,
        '$prefix$display',
        stdin: requiresElevation ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) {
        throw StateError(_commandError(result));
      }
    });
  }

  /// Runs a user-authored POSIX shell script through an existing SSH session.
  /// Output is streamed so callers can show the operation in the shared task
  /// terminal. The script is supplied on stdin, avoiding interpolation into a
  /// remote command string.
  Future<void> runScriptSnippet(
    int serverId, {
    required String script,
    void Function(String chunk)? onOutput,
    void Function(void Function())? onCancelReady,
  }) => _runScriptSnippet(
    serverId,
    command: 'sh -s',
    stdin: script,
    displayCommand: r'$ sh -s',
    onOutput: onOutput,
    onCancelReady: onCancelReady,
  );

  /// Runs a root-owned POSIX shell script through an existing SSH session.
  ///
  /// When the SSH user is not root, [sudoPassword] is sent only through the
  /// SSH channel to sudo's stdin; it is never interpolated into the command.
  Future<void> runPrivilegedScriptSnippet(
    int serverId, {
    required String script,
    required bool sshUserIsRoot,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
    void Function(void Function())? onCancelReady,
  }) {
    final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
    final stdin = sshUserIsRoot || sudoPassword == null
        ? script
        : '$sudoPassword\n$script';
    return _runScriptSnippet(
      serverId,
      command: '${prefix}sh -s',
      stdin: stdin,
      displayCommand: r'$ sudo sh -s',
      onOutput: onOutput,
      onCancelReady: onCancelReady,
    );
  }

  Future<void> _runScriptSnippet(
    int serverId, {
    required String command,
    required String stdin,
    required String displayCommand,
    void Function(String chunk)? onOutput,
    void Function(void Function())? onCancelReady,
  }) async {
    if (stdin.trim().isEmpty) {
      throw ArgumentError.value(stdin, 'script', 'The script cannot be empty.');
    }
    await withClient(serverId, (client) async {
      onOutput?.call('$displayCommand\n');
      final result = await _executeStreaming(
        client,
        command,
        stdin: stdin,
        onOutput: onOutput,
        onSession: (session) => onCancelReady?.call(() {
          session.kill(SSHSignal.TERM);
          session.close();
        }),
        // A PTY is useful for interactive CLI progress, but it can keep a
        // shell open after its script input reaches EOF. Snippets need the
        // remote exit status to complete their task deterministically.
        usePty: false,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// The account a process named [processName] runs as on the host, or null
  /// when no such process is running or the question cannot be answered.
  ///
  /// Read by the container sudo guide, whose rule has to name the account a
  /// daemon actually runs under. A standard install runs the daemon as
  /// `maidcafe` under systemd, but a daemon carrying its own stdio transport
  /// runs as the SSH user, and the daemon's own refusal can only print the
  /// example name from its documentation.
  Future<String?> processAccount(int serverId, String processName) async {
    final command = processAccountCommand(processName);
    return withClient(serverId, (client) async {
      final result = await _execute(client, command);
      if (result.exitCode != 0) return null;
      final account = result.stdout.trim();
      return account.isEmpty ? null : account;
    });
  }

  /// The shell fragment [processAccount] runs on the host: it prints the
  /// account the named process runs as, and exits 3 when there is no such
  /// process to answer for.
  ///
  /// Public because it is the part of the probe worth running on its own — a
  /// `ps` that this host's implementation does not share would otherwise only
  /// show up as a fallback to the daemon's example account.
  static String processAccountCommand(String processName) {
    if (!RegExp(r'^[A-Za-z0-9][A-Za-z0-9._-]*$').hasMatch(processName)) {
      throw ArgumentError.value(processName, 'processName', 'Invalid name.');
    }
    return '''
name=${_shellSingleQuote(processName)}
pid=\$(ps -eo pid=,comm= 2>/dev/null | awk -v n="\$name" '\$2 == n { print \$1; exit }')
[ -n "\$pid" ] || pid=\$(ps -eo pid=,args= 2>/dev/null | awk -v n="\$name" '\$0 ~ ("/" n "( |\$)") { print \$1; exit }')
[ -n "\$pid" ] || exit 3
uid=\$(ps -o uid= -p "\$pid" 2>/dev/null | tr -d '[:space:]')
[ -n "\$uid" ] || exit 3
id -nu "\$uid" 2>/dev/null || printf '%s\\n' "\$uid"
''';
  }

  /// Collects raw host counters for the Activity tab in a single SSH
  /// round-trip.
  ///
  /// Throws when the app-wide metrics switch is off, so the Activity tab
  /// never runs a host probe behind the user's back.
  Future<ActivityCounters> collectActivityCounters(int serverId) async {
    if (!_metricsEnabled()) {
      throw StateError('Host metrics are turned off.');
    }
    return withClient(serverId, (client) async {
      final result = await _execute(client, r'''
sh -c '
if [ -r /proc/stat ]; then
  echo --STAT--
  head -n 1 /proc/stat 2>/dev/null || true
  echo --LOAD--
  cat /proc/loadavg 2>/dev/null || true
  echo --CPU--
  getconf _NPROCESSORS_ONLN 2>/dev/null || nproc 2>/dev/null || echo 1
  echo --MEM--
  cat /proc/meminfo 2>/dev/null || true
  echo --DISK--
  df -Pk 2>/dev/null || true
  echo --NET--
  cat /proc/net/dev 2>/dev/null || true
  echo --UPTIME--
  cut -d. -f1 /proc/uptime 2>/dev/null || true
else
  echo --STAT--
  sysctl -n kern.cp_time 2>/dev/null || true
  echo --LOAD--
  sysctl -n vm.loadavg 2>/dev/null || true
  echo --CPU--
  sysctl -n hw.ncpu 2>/dev/null || true
  echo --MEM--
  sysctl -n hw.memsize 2>/dev/null || true
  echo --VMSTAT--
  vm_stat 2>/dev/null || true
  echo --SWAP--
  sysctl -n vm.swapusage 2>/dev/null || true
  echo --DISK--
  df -Pk 2>/dev/null || true
  echo --NET--
  netstat -ib 2>/dev/null || true
  echo --UPTIME--
  sysctl -n kern.boottime 2>/dev/null || true
fi
'
''');
      final counters = _parseActivityCounters(result.stdout);
      if (result.exitCode == 0 && _hasActivityData(counters)) {
        return counters;
      }
      final windowsResult = await _execute(client, _windowsActivityCommand());
      if (windowsResult.exitCode == 0 &&
          windowsResult.stdout.contains('--WINDOWS--')) {
        return _parseActivityCounters(windowsResult.stdout);
      }
      if (result.exitCode != 0 && result.stdout.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      return counters;
    });
  }

  bool _hasActivityData(ActivityCounters counters) =>
      counters.load1 != null ||
      counters.cpuCount != null ||
      counters.memoryTotalKb != null ||
      counters.diskTotalKb != null ||
      counters.netRxBytes != null ||
      counters.uptime != null;

  ActivityCounters _parseActivityCounters(String output) {
    String section(String name) {
      final start = output.indexOf('--$name--');
      if (start < 0) return '';
      final after = start + name.length + 4;
      final next = output.indexOf('--', after);
      return (next < 0
              ? output.substring(after)
              : output.substring(after, next))
          .trim();
    }

    final statLine = section('STAT');
    final rawStatFields = statLine.split(RegExp(r'\s+'));
    final statFields = statLine.startsWith('cpu')
        ? rawStatFields.skip(1).map(int.tryParse).whereType<int>().toList()
        : rawStatFields.map(int.tryParse).whereType<int>().toList();
    int? cpuIdle;
    int? cpuTotal;
    if (statFields.length >= 4) {
      // Linux: user nice system idle iowait irq softirq steal …
      // macOS: user nice system interrupt idle.
      final idleIndex = statLine.startsWith('cpu') ? 3 : statFields.length - 1;
      final idle =
          statFields[idleIndex] +
          (statLine.startsWith('cpu') && statFields.length > 4
              ? statFields[4]
              : 0);
      cpuIdle = idle;
      cpuTotal = statFields.fold<int>(0, (sum, value) => sum + value);
    }

    final loads = RegExp(r'[0-9]+(?:\.[0-9]+)?')
        .allMatches(section('LOAD'))
        .map((match) => double.tryParse(match.group(0)!))
        .whereType<double>()
        .toList();
    final directCpuPercent = double.tryParse(section('CPUUSAGE'));
    final memSection = section('MEM');
    int? memValue(String label) {
      final match = RegExp('$label:\\s+(\\d+)').firstMatch(memSection);
      return match == null ? null : int.tryParse(match.group(1)!);
    }

    final macTotalBytes = int.tryParse(memSection);
    int? macAvailableBytes() {
      final vmStat = section('VMSTAT');
      final pageSize = int.tryParse(
        RegExp(r'page size of (\d+) bytes').firstMatch(vmStat)?.group(1) ?? '',
      );
      if (pageSize == null) return null;
      int? pages(String label) => int.tryParse(
        RegExp('$label:\\s+(\\d+)').firstMatch(vmStat)?.group(1) ?? '',
      );
      final values = [
        pages('Pages free'),
        pages('Pages inactive'),
        pages('Pages speculative'),
      ].whereType<int>().toList();
      if (values.isEmpty) return null;
      return values.fold<int>(0, (sum, value) => sum + value) * pageSize;
    }

    int? macSwapValue(String label) {
      final match = RegExp(
        '$label\\s*=\\s*([0-9]+(?:\\.[0-9]+)?)([KMGT])',
        caseSensitive: false,
      ).firstMatch(section('SWAP'));
      if (match == null) return null;
      final amount = double.tryParse(match.group(1)!);
      if (amount == null) return null;
      final multiplier = switch (match.group(2)!.toUpperCase()) {
        'K' => 1,
        'M' => 1024,
        'G' => 1024 * 1024,
        'T' => 1024 * 1024 * 1024,
        _ => 1,
      };
      return (amount * multiplier).round();
    }

    final disks = parseDiskUsageLines(section('DISK'));
    final root = rootDiskUsage(disks);
    var netRx = 0;
    var netTx = 0;
    var hasNet = false;
    for (final line in section('NET').split('\n')) {
      final trimmed = line.trim();
      if (trimmed.contains(':')) {
        final parts = trimmed.split(':');
        if (parts.length < 2 || parts[0].trim() == 'lo') continue;
        final cols = parts[1].trim().split(RegExp(r'\s+'));
        if (cols.length < 9) continue;
        final rx = int.tryParse(cols[0]);
        final tx = int.tryParse(cols[8]);
        if (rx == null || tx == null) continue;
        netRx += rx;
        netTx += tx;
        hasNet = true;
        continue;
      }
      final fields = trimmed.split(RegExp(r'\s+'));
      if (fields.length < 10 ||
          fields[0] == 'Name' ||
          fields[0] == 'lo0' ||
          !fields[2].startsWith('<Link#')) {
        continue;
      }
      final rx = int.tryParse(fields[6]);
      final tx = int.tryParse(fields[9]);
      if (rx == null || tx == null) continue;
      netRx += rx;
      netTx += tx;
      hasNet = true;
    }
    final windowsRx = int.tryParse(
      RegExp(
            r'^RxBytes:\s*(\d+)',
            multiLine: true,
          ).firstMatch(section('NET'))?.group(1) ??
          '',
    );
    final windowsTx = int.tryParse(
      RegExp(
            r'^TxBytes:\s*(\d+)',
            multiLine: true,
          ).firstMatch(section('NET'))?.group(1) ??
          '',
    );
    if (windowsRx != null && windowsTx != null) {
      netRx = windowsRx;
      netTx = windowsTx;
      hasNet = true;
    }

    final uptimeText = section('UPTIME');
    var uptimeSeconds = int.tryParse(uptimeText);
    if (uptimeSeconds == null) {
      final boot = int.tryParse(
        RegExp(r'sec\s*=\s*(\d+)').firstMatch(uptimeText)?.group(1) ?? '',
      );
      if (boot != null) {
        uptimeSeconds = DateTime.now().millisecondsSinceEpoch ~/ 1000 - boot;
      }
    }
    return ActivityCounters(
      at: DateTime.now(),
      cpuIdle: cpuIdle,
      cpuTotal: cpuTotal,
      cpuPercent: directCpuPercent,
      load1: loads.isNotEmpty ? loads[0] : null,
      load5: loads.length > 1 ? loads[1] : null,
      load15: loads.length > 2 ? loads[2] : null,
      cpuCount: int.tryParse(section('CPU')),
      memoryTotalKb:
          memValue('MemTotal') ??
          (macTotalBytes == null ? null : macTotalBytes ~/ 1024),
      memoryAvailableKb:
          memValue('MemAvailable') ??
          (macAvailableBytes() == null ? null : macAvailableBytes()! ~/ 1024),
      swapTotalKb: memValue('SwapTotal') ?? macSwapValue('total'),
      swapFreeKb: memValue('SwapFree') ?? macSwapValue('free'),
      diskTotalKb: root?.totalKb,
      diskAvailableKb: root?.availableKb,
      disks: disks,
      netRxBytes: hasNet ? netRx : null,
      netTxBytes: hasNet ? netTx : null,
      uptime: uptimeSeconds == null || uptimeSeconds < 0
          ? null
          : Duration(seconds: uptimeSeconds),
    );
  }

  Future<List<DatabaseBackupFile>> listDatabaseBackups(
    int serverId, {
    required DatabaseEngine engine,
    required String directory,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    _requireSafeDatabaseDirectory(directory);
    final script =
        "find ${_shellSingleQuote(directory)} "
        "-maxdepth 1 -type f -printf '%f\\t%s\\t%TY-%Tm-%Td %TH:%TM\\n' "
        '2>/dev/null || true\n';
    final output = await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
    );
    return parseDatabaseBackupListing(output, directory);
  }

  /// Runs a full logical backup of [database] into [directory] and returns
  /// the saved remote path. PostgreSQL uses `pg_dump -Fc` as the postgres
  /// superuser (peer auth); MySQL/MariaDB use `mysqldump | gzip` with socket
  /// / debian.cnf authentication unless [mysqlPassword] is provided.
  Future<String> runDatabaseBackup(
    int serverId, {
    required DatabaseEngine engine,
    required String database,
    required String directory,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    String? mysqlPassword,
    void Function(String chunk)? onOutput,
  }) async {
    _requireSafeDatabaseDirectory(directory);
    _requireSafeDatabaseName(database);
    final file = _databaseBackupFileName(engine, database);
    final script = engine.isPostgres
        ? _postgresBackupScript(
            database: database,
            directory: directory,
            file: file,
          )
        : _mysqlBackupScript(
            database: database,
            directory: directory,
            file: file,
            password: mysqlPassword,
          );
    final output = await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: onOutput,
    );
    final match = RegExp(
      RegExp.escape(databaseBackupPathMarker) + r'(\S+)',
    ).firstMatch(output);
    if (match == null) {
      throw StateError('Backup finished but the saved path was not reported.');
    }
    return match.group(1)!;
  }

  /// Restores a dump file into [database]. PostgreSQL restores `pg_dump -Fc`
  /// archives with `pg_restore --clean`; MySQL/MariaDB stream a `.sql.gz`
  /// dump back through the client. Destructive on existing objects.
  Future<void> restoreDatabaseBackup(
    int serverId, {
    required DatabaseEngine engine,
    required String database,
    required String file,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    String? mysqlPassword,
    void Function(String chunk)? onOutput,
  }) async {
    _requireSafeDatabaseName(database);
    _requireSafeRemoteFile(file);
    final script = engine.isPostgres
        ? _postgresRestoreScript(database: database, file: file)
        : _mysqlRestoreScript(file: file, password: mysqlPassword);
    await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: onOutput,
    );
  }

  /// Deletes a dump file from the remote backup directory.
  Future<void> deleteDatabaseBackup(
    int serverId, {
    required String file,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    _requireSafeRemoteFile(file);
    final script = 'rm -f -- ${_shellSingleQuote(file)}\n';
    await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
    );
  }

  /// Runs a quick maintenance operation on [database].
  Future<void> runDatabaseMaintenance(
    int serverId, {
    required DatabaseEngine engine,
    required String database,
    required DatabaseMaintenanceAction action,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    String? mysqlPassword,
    void Function(String chunk)? onOutput,
  }) async {
    _requireSafeDatabaseName(database);
    final allowed = engine.isPostgres
        ? postgresMaintenanceActions
        : mysqlMaintenanceActions;
    if (!allowed.contains(action)) {
      throw ArgumentError.value(
        action,
        'action',
        '${action.label} is not supported for ${engine.label}.',
      );
    }
    final script = engine.isPostgres
        ? _postgresMaintenanceScript(database: database, action: action)
        : _mysqlMaintenanceScript(
            database: database,
            action: action,
            password: mysqlPassword,
          );
    await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: onOutput,
    );
  }

  /// Probes PostgreSQL / MySQL / MariaDB installations and pgBackRest in one
  /// privileged round-trip. The probe only reads state; it never mutates.
  Future<DatabaseInspectionResult> inspectDatabases(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final script = _databaseInspectionScript;
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = sshUserIsRoot || sudoPassword == null
          ? script
          : '$sudoPassword\n$script';
      final result = await _execute(client, '${prefix}sh -s', stdin: stdin);
      if (!result.stdout.contains(databaseInspectionBeginMarker) &&
          result.exitCode != 0) {
        throw StateError(_commandError(result));
      }
      return parseDatabaseInspectionOutput(result.stdout);
    });
  }

  /// Refreshes the pgBackRest status (version, stanzas, backup sets).
  Future<PgBackRestStatus> pgBackRestStatus(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final output = await _runPrivilegedScriptCaptured(
      serverId,
      script: _pgBackRestProbeScript,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
    );
    return parseDatabaseInspectionOutput(
      '$databaseInspectionBeginMarker\n$output$databaseInspectionEndMarker',
    ).pgBackRest;
  }

  /// Runs a pgBackRest backup for [stanza] with the given [type].
  Future<void> runPgBackRestBackup(
    int serverId, {
    required String stanza,
    required String type,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    _requireSafePgBackRestName(stanza);
    if (!const {'full', 'incr', 'diff'}.contains(type)) {
      throw ArgumentError.value(type, 'type', 'Unknown pgBackRest type.');
    }
    final script =
        '''
PBR=\$(command -v pgbackrest 2>/dev/null || true)
if [ -z "\$PBR" ]; then echo "pgbackrest not found" >&2; exit 1; fi
su -s /bin/sh postgres -c "\$PBR --stanza=${_shellSingleQuote(stanza)} --type=$type backup"
RC=\$?
if [ \$RC -ne 0 ]; then
  echo "Running as postgres failed (rc=\$RC), retrying as root"
  "\$PBR" --stanza=${_shellSingleQuote(stanza)} --type=$type backup
fi
''';
    await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: onOutput,
    );
  }

  /// Restores the latest (or [set]) pgBackRest backup for [stanza].
  ///
  /// Stops [serviceUnit] (when known), restores with `--delta`, and starts
  /// the service again. Destructive on the current cluster contents.
  Future<void> runPgBackRestRestore(
    int serverId, {
    required String stanza,
    String? set,
    String? serviceUnit,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    _requireSafePgBackRestName(stanza);
    if (set != null) _requireSafePgBackRestName(set);
    if (serviceUnit != null && !isValidSystemdUnitName(serviceUnit)) {
      throw ArgumentError.value(serviceUnit, 'serviceUnit', 'Invalid unit.');
    }
    final setArg = set == null ? '' : ' --set=${_shellSingleQuote(set)}';
    final unitArg = serviceUnit == null ? '' : _shellSingleQuote(serviceUnit);
    final script =
        '''
PBR=\$(command -v pgbackrest 2>/dev/null || true)
if [ -z "\$PBR" ]; then echo "pgbackrest not found" >&2; exit 1; fi
UNIT=$unitArg
[ -n "\$UNIT" ] && { echo "Stopping \$UNIT..."; systemctl stop "\$UNIT" 2>/dev/null || true; }
su -s /bin/sh postgres -c "\$PBR --stanza=${_shellSingleQuote(stanza)} --delta restore$setArg"
RC=\$?
if [ \$RC -ne 0 ]; then
  echo "Running as postgres failed (rc=\$RC), retrying as root"
  "\$PBR" --stanza=${_shellSingleQuote(stanza)} --delta restore$setArg
  RC=\$?
fi
if [ \$RC -ne 0 ]; then
  echo "Restore failed with exit code \$RC" >&2
  [ -n "\$UNIT" ] && { echo "Restarting \$UNIT..."; systemctl start "\$UNIT" 2>/dev/null || true; }
  exit \$RC
fi
[ -n "\$UNIT" ] && { echo "Starting \$UNIT..."; systemctl start "\$UNIT" 2>/dev/null || true; }
echo "pgBackRest restore completed."
''';
    await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: onOutput,
    );
  }

  /// One-shot engine health snapshot over SSH, used when no daemon stream is
  /// available. Mirrors the daemon's `databaseMetrics` collector so both
  /// channels produce the same shape.
  Future<DatabaseMetricsSnapshot?> refreshDatabaseMetrics(
    int serverId, {
    required DatabaseEngine engine,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final script = engine.isPostgres
        ? _postgresMetricsProbeScript
        : _mysqlMetricsProbeScript;
    final output = await _runPrivilegedScriptCaptured(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
    );
    final snapshot = parseDatabaseMetricsText(output);
    return snapshot.engines.isEmpty ? null : snapshot;
  }

  static const _postgresMetricsProbeScript = r'''
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
PSQL=""
if [ -n "$PGBIN" ] && [ -x "$PGBIN/psql" ]; then
  PSQL="$PGBIN/psql"
else
  PSQL=$(command -v psql 2>/dev/null || true)
fi
if [ -z "$PSQL" ]; then exit 1; fi
echo '--DB-PG-ROWS--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -F '|' -c 'SELECT d.datname, s.numbackends, s.xact_commit, s.xact_rollback, s.blks_read, s.blks_hit, s.deadlocks, s.temp_bytes FROM pg_catalog.pg_stat_database s JOIN pg_catalog.pg_database d ON d.oid = s.datid WHERE d.datallowconn ORDER BY d.datname'" 2>&1
else
  "$PSQL" -X -A -t -F '|' -c 'SELECT d.datname, s.numbackends, s.xact_commit, s.xact_rollback, s.blks_read, s.blks_hit, s.deadlocks, s.temp_bytes FROM pg_catalog.pg_stat_database s JOIN pg_catalog.pg_database d ON d.oid = s.datid WHERE d.datallowconn ORDER BY d.datname' 2>&1
fi
echo '--DB-PG-MAXCONN--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -c 'SHOW max_connections'" 2>&1
else
  "$PSQL" -X -A -t -c 'SHOW max_connections' 2>&1
fi
echo '--DB-PG-SHARED--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -c 'SHOW shared_buffers'" 2>&1
else
  "$PSQL" -X -A -t -c 'SHOW shared_buffers' 2>&1
fi
echo '--DB-PG-VERSION--'
if [ -n "$PGBIN" ] && [ -x "$PGBIN/postgres" ]; then
  "$PGBIN/postgres" --version
else
  "$PSQL" --version
fi
''';

  static const _mysqlMetricsProbeScript = r'''
MYSQL=$(command -v mysql 2>/dev/null || command -v mariadb 2>/dev/null || true)
if [ -z "$MYSQL" ]; then exit 1; fi
AUTH=""
if "$MYSQL" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=""
elif [ -f /etc/mysql/debian.cnf ]; then AUTH="--defaults-file=/etc/mysql/debian.cnf"
else exit 1; fi
echo '--DB-MY-STATUS--'
"$MYSQL" $AUTH -N -e "SELECT VARIABLE_NAME, VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME IN ('Threads_connected','Max_used_connections','Threads_running','Innodb_buffer_pool_pages_total','Innodb_buffer_pool_pages_data','Innodb_buffer_pool_pages_dirty','Innodb_buffer_pool_read_requests','Innodb_buffer_pool_reads','Queries','Slow_queries','Uptime','Innodb_page_size','Bytes_received','Bytes_sent')"
echo '--DB-MY-VARS--'
"$MYSQL" $AUTH -N -e "SELECT VARIABLE_NAME, VARIABLE_VALUE FROM information_schema.GLOBAL_VARIABLES WHERE VARIABLE_NAME IN ('innodb_buffer_pool_size','max_connections')"
echo '--DB-MY-VERSION--'
"$MYSQL" $AUTH -N -e "SELECT VERSION()"
''';

  Future<String> _runPrivilegedScriptCaptured(
    int serverId, {
    required String script,
    required bool sshUserIsRoot,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final buffer = StringBuffer();
    await runPrivilegedScriptSnippet(
      serverId,
      script: script,
      sshUserIsRoot: sshUserIsRoot,
      sudoPassword: sudoPassword,
      onOutput: (chunk) {
        buffer.write(chunk);
        onOutput?.call(chunk);
      },
    );
    return buffer.toString();
  }

  void _requireSafeDatabaseDirectory(String value) {
    if (!_safeRemoteDirectory(value)) {
      throw ArgumentError.value(value, 'directory', 'Invalid directory.');
    }
  }

  void _requireSafeDatabaseName(String value) {
    if (!RegExp(r'^[A-Za-z0-9_$.-]+$').hasMatch(value)) {
      throw ArgumentError.value(value, 'database', 'Invalid database name.');
    }
  }

  void _requireSafeRemoteFile(String value) {
    if (!RegExp(r'^/[A-Za-z0-9_./-]+\.[A-Za-z0-9.]+$').hasMatch(value) ||
        value.contains('..')) {
      throw ArgumentError.value(value, 'file', 'Invalid file path.');
    }
  }

  void _requireSafePgBackRestName(String value) {
    if (!RegExp(r'^[A-Za-z0-9_-]+$').hasMatch(value)) {
      throw ArgumentError.value(value, 'name', 'Invalid name.');
    }
  }

  String _databaseBackupFileName(DatabaseEngine engine, String database) {
    final now = DateTime.now();
    String two(int value) => value.toString().padLeft(2, '0');
    final stamp =
        '${now.year}${two(now.month)}${two(now.day)}-'
        '${two(now.hour)}${two(now.minute)}${two(now.second)}';
    final extension = engine.isPostgres ? '.dump' : '.sql.gz';
    return '${engine.name}-$database-$stamp$extension';
  }

  static const _pgBinDiscovery = r'''
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
if [ -z "$PGBIN" ]; then
  PGBIN=$(dirname "$(command -v pg_dump 2>/dev/null)" 2>/dev/null)
fi
''';

  static const _mysqlCliDiscovery = r'''
MYSQL=$(command -v mysql 2>/dev/null || command -v mariadb 2>/dev/null || true)
MYSQLDUMP=$(command -v mysqldump 2>/dev/null || command -v mariadb-dump 2>/dev/null || true)
MYSQLCHECK=$(command -v mysqlcheck 2>/dev/null || command -v mariadb-check 2>/dev/null || true)
''';

  /// Emits `AUTH` containing mysqldump-compatible client flags, preferring
  /// passwordless socket auth and debian.cnf. [password] (already shell
  /// quoted) installs a temporary defaults file when present.
  static const _mysqlAuthSetup = r'''
AUTH=""
CNF=""
cleanup_cnf() { [ -n "$CNF" ] && rm -f "$CNF"; }
trap cleanup_cnf EXIT
if [ -n "$PW" ]; then
  CNF=$(mktemp /tmp/maidkit-mysql.XXXXXX.cnf) || exit 1
  chmod 600 "$CNF"
  printf '[client]\nuser=root\npassword=%s\n' "$PW" > "$CNF"
  AUTH="--defaults-extra-file=$CNF"
elif [ -n "$MYSQL" ] && "$MYSQL" -N -e 'SELECT 1' >/dev/null 2>&1; then
  AUTH=""
elif [ -f /etc/mysql/debian.cnf ]; then
  AUTH="--defaults-file=/etc/mysql/debian.cnf"
else
  echo "MySQL credentials unavailable: root socket auth failed and /etc/mysql/debian.cnf is missing." >&2
  exit 1
fi
''';

  String _postgresBackupScript({
    required String database,
    required String directory,
    required String file,
  }) {
    final path = _shellSingleQuote('$directory/$file');
    return 'set -e\n'
        '$_pgBinDiscovery\n'
        'if [ -z "\$PGBIN" ]; then echo "pg_dump not found" >&2; exit 1; fi\n'
        'mkdir -p ${_shellSingleQuote(directory)}\n'
        "chown postgres:postgres ${_shellSingleQuote(directory)} 2>/dev/null || true\n"
        'su -s /bin/sh postgres -c "\$PGBIN/pg_dump -Fc --no-owner '
        '--dbname=${_shellSingleQuote(database)}" > $path\n'
        'echo \'$databaseBackupPathMarker$directory/$file\'\n';
  }

  String _mysqlBackupScript({
    required String database,
    required String directory,
    required String file,
    String? password,
  }) {
    final path = _shellSingleQuote('$directory/$file');
    return 'set -e\n'
        '$_mysqlCliDiscovery\n'
        'if [ -z "\$MYSQLDUMP" ]; then echo "mysqldump not found" >&2; exit 1; fi\n'
        'PW=${password == null ? "''" : _shellSingleQuote(password)}\n'
        '$_mysqlAuthSetup\n'
        'mkdir -p ${_shellSingleQuote(directory)}\n'
        "chown mysql:mysql ${_shellSingleQuote(directory)} 2>/dev/null || true\n"
        '"\$MYSQLDUMP" \$AUTH --single-transaction --routines --triggers '
        '--databases ${_shellSingleQuote(database)} | gzip > $path\n'
        'echo \'$databaseBackupPathMarker$directory/$file\'\n';
  }

  String _postgresRestoreScript({
    required String database,
    required String file,
  }) {
    return 'set -e\n'
        '$_pgBinDiscovery\n'
        'if [ -z "\$PGBIN" ]; then echo "psql not found" >&2; exit 1; fi\n'
        'su -s /bin/sh postgres -c "\$PGBIN/createdb -O postgres '
        '${_shellSingleQuote(database)}" 2>/dev/null || true\n'
        'su -s /bin/sh postgres -c "\$PGBIN/pg_restore --clean --if-exists '
        '--no-owner -d ${_shellSingleQuote(database)} ${_shellSingleQuote(file)}"\n';
  }

  String _mysqlRestoreScript({required String file, String? password}) {
    return 'set -e\n'
        '$_mysqlCliDiscovery\n'
        'if [ -z "\$MYSQL" ]; then echo "mysql not found" >&2; exit 1; fi\n'
        'PW=${password == null ? "''" : _shellSingleQuote(password)}\n'
        '$_mysqlAuthSetup\n'
        'gunzip -c ${_shellSingleQuote(file)} | "\$MYSQL" \$AUTH\n';
  }

  String _postgresMaintenanceScript({
    required String database,
    required DatabaseMaintenanceAction action,
  }) {
    final flags = switch (action) {
      DatabaseMaintenanceAction.vacuumAnalyze => '--analyze --verbose',
      DatabaseMaintenanceAction.analyze => '--analyze-only --verbose',
      _ => '--verbose',
    };
    return 'set -e\n'
        '$_pgBinDiscovery\n'
        'if [ -z "\$PGBIN" ]; then echo "vacuumdb not found" >&2; exit 1; fi\n'
        'su -s /bin/sh postgres -c "\$PGBIN/vacuumdb $flags '
        '--dbname=${_shellSingleQuote(database)}"\n';
  }

  String _mysqlMaintenanceScript({
    required String database,
    required DatabaseMaintenanceAction action,
    String? password,
  }) {
    final flag = switch (action) {
      DatabaseMaintenanceAction.check => '--check',
      DatabaseMaintenanceAction.analyze => '--analyze',
      DatabaseMaintenanceAction.optimize => '--optimize',
      DatabaseMaintenanceAction.repair => '--repair',
      _ => '--check',
    };
    return 'set -e\n'
        '$_mysqlCliDiscovery\n'
        'if [ -z "\$MYSQLCHECK" ]; then echo "mysqlcheck not found" >&2; exit 1; fi\n'
        'PW=${password == null ? "''" : _shellSingleQuote(password)}\n'
        '$_mysqlAuthSetup\n'
        '"\$MYSQLCHECK" \$AUTH $flag --databases ${_shellSingleQuote(database)}\n';
  }

  static const _pgBackRestProbeScript = r'''
PBR=$(command -v pgbackrest 2>/dev/null || true)
if [ -z "$PBR" ]; then
  echo 'installed: false'
else
  echo "version: $($PBR version 2>/dev/null)"
  CONF="${PGBACKREST_CONFIG:-}"
  for candidate in /etc/pgbackrest.conf /etc/pgbackrest/pgbackrest.conf; do
    if [ -z "$CONF" ] && [ -f "$candidate" ]; then CONF="$candidate"; fi
  done
  if [ -n "$CONF" ] && [ -f "$CONF" ]; then echo "config: $CONF"; fi
  echo "stanzas: $(awk -F'[][]' '/^\[[^]]+\]$/ {gsub(/ /, "", $2); if ($2 != "global") print $2}' "$CONF" 2>/dev/null | paste -sd, -)"
  PBR_ARGS=""
  [ -n "$CONF" ] && PBR_ARGS="--config=$CONF"
  JSON=""
  if id postgres >/dev/null 2>&1; then
    JSON=$(su -s /bin/sh postgres -c "$PBR $PBR_ARGS info --output=json" 2>/dev/null)
  fi
  [ -n "$JSON" ] || JSON=$("$PBR" $PBR_ARGS info --output=json 2>/dev/null)
  if [ -n "$JSON" ]; then
    echo "info-json: $(printf '%s' "$JSON" | tr -d '\n')"
  else
    echo 'error: pgbackrest info failed (no stanza configured or repository unavailable)'
  fi
fi
''';

  /// One privileged round-trip that probes PostgreSQL, MySQL, MariaDB and
  /// pgBackRest. Read-only; emits `key: value` sections delimited by markers
  /// (see [parseDatabaseInspectionOutput]).
  static const _databaseInspectionScript = r'''
echo '---MAIDKIT-DB-BEGIN---'
unit_active() {
  if [ -z "$1" ] || ! command -v systemctl >/dev/null 2>&1; then
    echo unknown; return
  fi
  case "$(systemctl is-active "$1" 2>/dev/null)" in
    active) echo true ;;
    inactive|failed|activating|deactivating) echo false ;;
    *) echo unknown ;;
  esac
}
unit_enabled() {
  if [ -z "$1" ] || ! command -v systemctl >/dev/null 2>&1; then
    echo unknown; return
  fi
  case "$(systemctl is-enabled "$1" 2>/dev/null)" in
    enabled|static|indirect|alias|generated) echo true ;;
    disabled|masked) echo false ;;
    *) echo unknown ;;
  esac
}
first_unit() {
  if command -v systemctl >/dev/null 2>&1; then
    systemctl list-unit-files --no-pager --no-legend 2>/dev/null | awk -v p="$1" '$1 ~ p {print $1; exit}'
  fi
}
process_running() {
  command -v pgrep >/dev/null 2>&1 && pgrep -x "$1" >/dev/null 2>&1 && echo true || echo unknown
}

echo '---MAIDKIT-DB-PG---'
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
PGTOOL=""
if [ -n "$PGBIN" ] && [ -x "$PGBIN/psql" ]; then
  PGTOOL="$PGBIN/psql"
else
  PGTOOL=$(command -v psql 2>/dev/null || true)
fi
if [ -n "$PGTOOL" ]; then
  PGVER=""
  if [ -n "$PGBIN" ] && [ -x "$PGBIN/postgres" ]; then
    PGVER=$("$PGBIN/postgres" --version 2>/dev/null | sed 's/^postgres (PostgreSQL) //')
  fi
  [ -z "$PGVER" ] && [ -n "$PGTOOL" ] && PGVER=$("$PGTOOL" --version 2>/dev/null | sed 's/^psql (PostgreSQL) //')
  [ -n "$PGVER" ] && echo "version: $PGVER"
  PGUNIT=$(first_unit '^postgresql\.service$')
  if [ -z "$PGUNIT" ]; then
    PGUNIT=$(first_unit '^postgresql@')
    if [ -n "$PGUNIT" ] && command -v systemctl >/dev/null 2>&1; then
      INST=$(systemctl list-units --type=service --state=active --no-legend --no-pager 2>/dev/null | awk '$1 ~ /^postgresql@/ {print $1; exit}')
      [ -n "$INST" ] && PGUNIT=$INST
    fi
  fi
  [ -z "$PGUNIT" ] && PGUNIT=$(first_unit '^postgresql-')
  [ -n "$PGUNIT" ] && echo "service: $PGUNIT"
  RUNNING=$(unit_active "$PGUNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running postgres); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$PGUNIT")"
  PORT=""
  DATADIR=""
  CONFIG=""
  if command -v pg_lsclusters >/dev/null 2>&1; then
    INFO=$(pg_lsclusters -h 2>/dev/null | head -n 1)
    if [ -n "$INFO" ]; then
      PORT=$(echo "$INFO" | awk '{print $3}')
      DATADIR=$(echo "$INFO" | awk '{print $5}')
      CONFIG=$(echo "$INFO" | awk '{print $6}')
    fi
  fi
  if [ -z "$PORT" ] && [ -n "$PGUNIT" ] && command -v systemctl >/dev/null 2>&1; then
    EXEC=$(systemctl show "$PGUNIT" -p ExecStart --no-pager 2>/dev/null | sed 's/^ExecStart=//')
    PORT=$(echo "$EXEC" | grep -oE -- '-p [0-9]+' | head -n 1 | awk '{print $2}')
    [ -z "$DATADIR" ] && DATADIR=$(echo "$EXEC" | grep -oE -- '(-D|--data-directory) [^ ]+' | awk '{print $2}')
  fi
  if [ -z "$PORT" ]; then
    PORT=$(ss -lntp 2>/dev/null | grep -i postgres | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  fi
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 5432"
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/postgresql/*/main /var/lib/pgsql/data /var/lib/postgresql/data 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  if [ -z "$CONFIG" ]; then
    CONFIG=$(ls /etc/postgresql/*/main/postgresql.conf /etc/postgresql.conf 2>/dev/null | head -n 1)
  fi
  [ -n "$CONFIG" ] && echo "config: $CONFIG"
  echo "bin: $PGBIN"
  echo "cli: $PGTOOL"
  if [ -n "$PGTOOL" ]; then
    DBS=$(su -s /bin/sh postgres -c "$PGTOOL -X -A -t -F '|' -c 'SELECT d.datname, pg_catalog.pg_get_userbyid(d.datdba), pg_catalog.pg_database_size(d.datname), pg_catalog.pg_size_pretty(pg_catalog.pg_database_size(d.datname)), pg_catalog.pg_encoding_to_char(d.encoding) FROM pg_catalog.pg_database d ORDER BY 1'" 2>&1)
    RC=$?
    if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
      echo "databases:"
      echo "$DBS" | while IFS='|' read -r name owner bytes pretty enc; do
        [ -z "$name" ] && continue
        echo "db: $name|$owner|$bytes|$pretty|$enc"
      done
      CONNS=$(su -s /bin/sh postgres -c "$PGTOOL -X -A -t -c 'SELECT count(*) FROM pg_catalog.pg_stat_activity'" 2>/dev/null)
      [ -n "$CONNS" ] && echo "connections: $(echo "$CONNS" | tr -d ' ')"
    else
      echo "error: $DBS"
    fi
  fi
fi

echo '---MAIDKIT-DB-MYSQL---'
MYSQLD=$(command -v mysqld 2>/dev/null || true)
MYSQLCLI=$(command -v mysql 2>/dev/null || true)
if [ -n "$MYSQLD" ] || [ -n "$MYSQLCLI" ]; then
  VER=""
  if [ -n "$MYSQLD" ]; then VER=$("$MYSQLD" --version 2>/dev/null); fi
  [ -z "$VER" ] && [ -n "$MYSQLCLI" ] && VER=$("$MYSQLCLI" --version 2>/dev/null)
  [ -n "$VER" ] && echo "version: $VER"
  UNIT=$(first_unit '^mysql\.service$')
  [ -z "$UNIT" ] && UNIT=$(first_unit '^mysqld\.service$')
  [ -n "$UNIT" ] && echo "service: $UNIT"
  RUNNING=$(unit_active "$UNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running mysqld); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$UNIT")"
  PORT=$(ss -lntp 2>/dev/null | grep -iE 'mysqld' | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 3306"
  SOCK=$(ss -lx 2>/dev/null | grep -iE 'mysqld' | grep -oE '/[^ ]+\.sock' | head -n 1)
  [ -z "$SOCK" ] && SOCK=$(ls /var/run/mysqld/mysqld.sock /run/mysqld/mysqld.sock /var/lib/mysql/mysql.sock 2>/dev/null | head -n 1)
  [ -n "$SOCK" ] && echo "socket: $SOCK"
  DATADIR=$(my_print_defaults mysqld 2>/dev/null | grep '^--datadir=' | tail -n 1 | cut -d= -f2-)
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/mysql 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  CONFIG=/etc/my.cnf
  [ -f /etc/mysql/my.cnf ] && CONFIG=/etc/mysql/my.cnf
  [ -f "$CONFIG" ] && echo "config: $CONFIG"
  echo "cli: $MYSQLCLI"
  if [ -n "$MYSQLCLI" ]; then
    AUTH=""
    if "$MYSQLCLI" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=plain
    elif "$MYSQLCLI" --defaults-file=/etc/mysql/debian.cnf -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=debian
    fi
    if [ -n "$AUTH" ]; then
      EXTRA=""
      [ "$AUTH" = debian ] && EXTRA="--defaults-file=/etc/mysql/debian.cnf"
      DBS=$("$MYSQLCLI" $EXTRA -N -e "SELECT s.SCHEMA_NAME, IFNULL(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0), IFNULL(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1024 / 1024, 1), 0) FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME GROUP BY s.SCHEMA_NAME ORDER BY s.SCHEMA_NAME" 2>&1)
      RC=$?
      if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
        echo "databases:"
        echo "$DBS" | while IFS='	' read -r name bytes mb; do
          [ -z "$name" ] && continue
          echo "db: $name||$bytes|${mb} MB|"
        done
        CONNS=$("$MYSQLCLI" $EXTRA -N -e "SHOW STATUS LIKE 'Threads_connected'" 2>/dev/null | awk '{print $2}')
        [ -n "$CONNS" ] && echo "connections: $CONNS"
      else
        echo "error: $DBS"
      fi
    else
      echo "error: database credentials are not available (root socket auth and /etc/mysql/debian.cnf both failed)"
    fi
  fi
fi

echo '---MAIDKIT-DB-MARIADB---'
MARIADB=$(command -v mariadbd 2>/dev/null || true)
if [ -n "$MARIADB" ]; then
  echo "version: $("$MARIADB" --version 2>/dev/null)"
  UNIT=$(first_unit '^mariadb\.service$')
  [ -z "$UNIT" ] && UNIT=$(first_unit '^mysql\.service$')
  [ -n "$UNIT" ] && echo "service: $UNIT"
  RUNNING=$(unit_active "$UNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running mariadbd); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$UNIT")"
  PORT=$(ss -lntp 2>/dev/null | grep -iE 'mariadbd' | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 3306"
  SOCK=$(ss -lx 2>/dev/null | grep -iE 'mariadb' | grep -oE '/[^ ]+\.sock' | head -n 1)
  [ -z "$SOCK" ] && SOCK=$(ls /run/mysqld/mysqld.sock /var/run/mysqld/mysqld.sock /var/lib/mysql/mysql.sock 2>/dev/null | head -n 1)
  [ -n "$SOCK" ] && echo "socket: $SOCK"
  DATADIR=$(my_print_defaults mariadbd 2>/dev/null | grep '^--datadir=' | tail -n 1 | cut -d= -f2-)
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/mysql /var/lib/mariadb 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  CONFIG=/etc/my.cnf
  [ -f /etc/mysql/my.cnf ] && CONFIG=/etc/mysql/my.cnf
  [ -f "$CONFIG" ] && echo "config: $CONFIG"
  MYSQLCLI=$(command -v mariadb 2>/dev/null || command -v mysql 2>/dev/null || true)
  echo "cli: $MYSQLCLI"
  if [ -n "$MYSQLCLI" ]; then
    AUTH=""
    if "$MYSQLCLI" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=plain
    elif "$MYSQLCLI" --defaults-file=/etc/mysql/debian.cnf -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=debian
    fi
    if [ -n "$AUTH" ]; then
      EXTRA=""
      [ "$AUTH" = debian ] && EXTRA="--defaults-file=/etc/mysql/debian.cnf"
      DBS=$("$MYSQLCLI" $EXTRA -N -e "SELECT s.SCHEMA_NAME, IFNULL(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0), IFNULL(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1024 / 1024, 1), 0) FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME GROUP BY s.SCHEMA_NAME ORDER BY s.SCHEMA_NAME" 2>&1)
      RC=$?
      if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
        echo "databases:"
        echo "$DBS" | while IFS='	' read -r name bytes mb; do
          [ -z "$name" ] && continue
          echo "db: $name||$bytes|${mb} MB|"
        done
        CONNS=$("$MYSQLCLI" $EXTRA -N -e "SHOW STATUS LIKE 'Threads_connected'" 2>/dev/null | awk '{print $2}')
        [ -n "$CONNS" ] && echo "connections: $CONNS"
      else
        echo "error: $DBS"
      fi
    else
      echo "error: database credentials are not available (root socket auth and /etc/mysql/debian.cnf both failed)"
    fi
  fi
fi

echo '---MAIDKIT-DB-PGBACKREST---'
PBR=$(command -v pgbackrest 2>/dev/null || true)
if [ -z "$PBR" ]; then
  echo 'installed: false'
else
  echo "version: $($PBR version 2>/dev/null)"
  CONF="${PGBACKREST_CONFIG:-}"
  for candidate in /etc/pgbackrest.conf /etc/pgbackrest/pgbackrest.conf; do
    if [ -z "$CONF" ] && [ -f "$candidate" ]; then CONF="$candidate"; fi
  done
  if [ -n "$CONF" ] && [ -f "$CONF" ]; then echo "config: $CONF"; fi
  echo "stanzas: $(awk -F'[][]' '/^\[[^]]+\]$/ {gsub(/ /, "", $2); if ($2 != "global") print $2}' "$CONF" 2>/dev/null | paste -sd, -)"
  PBR_ARGS=""
  [ -n "$CONF" ] && PBR_ARGS="--config=$CONF"
  JSON=""
  if id postgres >/dev/null 2>&1; then
    JSON=$(su -s /bin/sh postgres -c "$PBR $PBR_ARGS info --output=json" 2>/dev/null)
  fi
  [ -n "$JSON" ] || JSON=$("$PBR" $PBR_ARGS info --output=json 2>/dev/null)
  if [ -n "$JSON" ]; then
    echo "info-json: $(printf '%s' "$JSON" | tr -d '\n')"
  else
    echo 'error: pgbackrest info failed (no stanza configured or repository unavailable)'
  fi
fi

echo '---MAIDKIT-DB-END---'
''';

  /// Reads the current user's crontab (`crontab -l`).
  Future<CrontabDocument> listCrontab(int serverId) async {
    return withClient(serverId, (client) async {
      final result = await _execute(client, 'crontab -l');
      final combined = '${result.stderr}\n${result.stdout}'.toLowerCase();
      if (result.exitCode != 0) {
        if (combined.contains('no crontab')) {
          return const CrontabDocument(entries: [], exists: false);
        }
        throw StateError(_commandError(result));
      }
      return parseCrontab(result.stdout);
    });
  }

  /// Replaces the current user's crontab with [document].
  Future<void> installCrontab(int serverId, CrontabDocument document) async {
    await withClient(serverId, (client) async {
      final text = document.toCrontabText();
      // Empty crontab: remove it rather than installing a blank file.
      if (text.trim().isEmpty) {
        final result = await _execute(client, 'crontab -r');
        // "no crontab" is fine when removing.
        if (result.exitCode != 0) {
          final message = _commandError(result).toLowerCase();
          if (!message.contains('no crontab')) {
            throw StateError(_commandError(result));
          }
        }
        return;
      }
      final encoded = base64.encode(
        utf8.encode(text.endsWith('\n') ? text : '$text\n'),
      );
      final result = await _execute(
        client,
        "echo $encoded | base64 -d | crontab -",
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// Lists system-level systemd service units (active state + enablement).
  ///
  /// Listing is unprivileged; [sshUserIsRoot] / [sudoPassword] are accepted for
  /// API symmetry with mutating calls but are not required for the probe.
  Future<SystemdUnitsSnapshot> listSystemdUnits(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      // Unprivileged systemctl list-* works for normal SSH users. Avoid sudo
      // here so key-only sessions without passwordless sudo can still browse.
      const script =
          r'''sh -c 'if ! command -v systemctl >/dev/null 2>&1; then echo --NOSYSTEMD--; exit 0; fi; echo --UNITS--; systemctl list-units --type=service --all --no-pager --plain --no-legend 2>/dev/null || true; echo --FILES--; systemctl list-unit-files --type=service --no-pager --plain --no-legend 2>/dev/null || true' ''';
      final result = await _execute(client, script);
      if (result.exitCode != 0 &&
          !result.stdout.contains('--NOSYSTEMD--') &&
          result.stdout.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      return parseSystemdProbeOutput(result.stdout);
    });
  }

  /// Runs start/stop/restart/enable/disable for a system unit.
  Future<void> runSystemdUnitAction(
    int serverId, {
    required String unit,
    required SystemdUnitAction action,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final name = normalizeSystemdUnitName(unit);
    if (!isValidSystemdUnitName(name)) {
      throw ArgumentError.value(unit, 'unit', 'Invalid systemd unit name.');
    }
    await withClient(serverId, (client) async {
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final quoted = _shellSingleQuote(name);
      final result = await _execute(
        client,
        '${prefix}systemctl ${action.systemctlVerb} $quoted',
        stdin: stdin,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// Returns `systemctl status` text for [unit].
  Future<String> getSystemdUnitStatus(
    int serverId, {
    required String unit,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final name = normalizeSystemdUnitName(unit);
    if (!isValidSystemdUnitName(name)) {
      throw ArgumentError.value(unit, 'unit', 'Invalid systemd unit name.');
    }
    return withClient(serverId, (client) async {
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final quoted = _shellSingleQuote(name);
      // status exits non-zero for inactive/failed units; still return stdout.
      final result = await _execute(
        client,
        '${prefix}systemctl status $quoted --no-pager -l -n 30',
        stdin: stdin,
      );
      final text = result.stdout.trim().isNotEmpty
          ? result.stdout
          : result.stderr;
      if (text.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      return text;
    });
  }

  /// Returns recent journal lines for [unit] via `journalctl -u`.
  Future<String> getSystemdUnitLogs(
    int serverId, {
    required String unit,
    int lines = 200,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final name = normalizeSystemdUnitName(unit);
    if (!isValidSystemdUnitName(name)) {
      throw ArgumentError.value(unit, 'unit', 'Invalid systemd unit name.');
    }
    final n = lines.clamp(1, 2000);
    return withClient(serverId, (client) async {
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final quoted = _shellSingleQuote(name);
      final result = await _execute(
        client,
        '${prefix}journalctl -u $quoted -n $n --no-pager -o short-iso',
        stdin: stdin,
      );
      if (result.exitCode != 0 && result.stdout.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      final text = result.stdout.trim().isNotEmpty
          ? result.stdout
          : result.stderr;
      return text.trim().isEmpty ? 'No journal entries for $name.' : text;
    });
  }

  /// Detects and reads the host firewall status (UFW, firewalld, nft, iptables).
  Future<FirewallStatus> getFirewallStatus(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);

      Future<_CommandResult> run(String command) =>
          _execute(client, '$prefix$command', stdin: stdin);

      // Prefer the friendliest management CLIs first.
      final ufwPath = await _execute(client, 'command -v ufw');
      if (ufwPath.exitCode == 0 && ufwPath.stdout.trim().isNotEmpty) {
        final numbered = await run('ufw status numbered');
        final verbose = await run('ufw status verbose');
        return _parseUfwStatus(numbered, verbose: verbose);
      }

      final firewallCmd = await _execute(client, 'command -v firewall-cmd');
      if (firewallCmd.exitCode == 0 && firewallCmd.stdout.trim().isNotEmpty) {
        return _parseFirewalldStatus(
          await run('firewall-cmd --state'),
          await run('firewall-cmd --list-all'),
        );
      }

      final nft = await _execute(client, 'command -v nft');
      if (nft.exitCode == 0 && nft.stdout.trim().isNotEmpty) {
        final ruleset = await run('nft list ruleset');
        return _parseNftStatus(ruleset);
      }

      final iptables = await _execute(client, 'command -v iptables');
      if (iptables.exitCode == 0 && iptables.stdout.trim().isNotEmpty) {
        final rules = await run('iptables -L -n -v --line-numbers');
        return _parseIptablesStatus(rules);
      }

      return const FirewallStatus(
        backend: FirewallBackend.none,
        active: false,
        error:
            'No supported firewall tool was found (ufw, firewalld, nft, iptables).',
      );
    });
  }

  Future<void> setFirewallEnabled(
    int serverId, {
    required bool enabled,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    await withClient(serverId, (client) async {
      final status = await getFirewallStatus(
        serverId,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final command = switch (status.backend) {
        FirewallBackend.ufw => enabled ? 'ufw --force enable' : 'ufw disable',
        FirewallBackend.firewalld =>
          enabled ? 'systemctl start firewalld' : 'systemctl stop firewalld',
        FirewallBackend.nftables ||
        FirewallBackend.iptables ||
        FirewallBackend.none => throw StateError(
          'Enabling/disabling is only supported for UFW and firewalld.',
        ),
      };
      final result = await _execute(client, '$prefix$command', stdin: stdin);
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  Future<void> addFirewallRule(
    int serverId, {
    required FirewallRuleDraft draft,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final port = draft.port.trim();
    if (!RegExp(r'^[0-9]{1,5}(:[0-9]{1,5})?$').hasMatch(port) &&
        !RegExp(r'^[a-zA-Z0-9/_-]+$').hasMatch(port)) {
      throw ArgumentError.value(port, 'port', 'Invalid port or service name.');
    }
    final protocol = draft.protocol.trim().toLowerCase();
    if (protocol.isNotEmpty &&
        !const {'tcp', 'udp', 'any', ''}.contains(protocol)) {
      throw ArgumentError.value(protocol, 'protocol', 'Use tcp, udp, or any.');
    }
    await withClient(serverId, (client) async {
      final status = await getFirewallStatus(
        serverId,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final result = switch (status.backend) {
        FirewallBackend.ufw => await _execute(
          client,
          '$prefix${_ufwAddCommand(draft)}',
          stdin: stdin,
        ),
        FirewallBackend.firewalld => await _execute(
          client,
          '$prefix${_firewalldAddCommand(draft)}',
          stdin: stdin,
        ),
        _ => throw StateError(
          'Adding rules is only supported for UFW and firewalld.',
        ),
      };
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  Future<void> deleteFirewallRule(
    int serverId, {
    required FirewallRule rule,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    await withClient(serverId, (client) async {
      final status = await getFirewallStatus(
        serverId,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
      final stdin = _rootStdin(sshUserIsRoot, sudoPassword);
      final result = switch (status.backend) {
        FirewallBackend.ufw => await _execute(
          client,
          // Prefer numbered delete when the id is a UFW rule number.
          RegExp(r'^\d+$').hasMatch(rule.id)
              ? '${prefix}ufw --force delete ${rule.id}'
              : '${prefix}ufw delete ${_shellSingleQuote(rule.display)}',
          stdin: stdin,
        ),
        FirewallBackend.firewalld => await _execute(
          client,
          rule.id.startsWith('service:')
              ? '${prefix}sh -c "firewall-cmd --permanent --remove-service=${rule.id.substring('service:'.length)} && firewall-cmd --reload"'
              : '${prefix}sh -c "firewall-cmd --permanent --remove-port=${rule.id} && firewall-cmd --reload"',
          stdin: stdin,
        ),
        _ => throw StateError(
          'Deleting rules is only supported for UFW and firewalld.',
        ),
      };
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// Detects installed web servers (nginx, caddy, …) via registered adapters.
  Future<List<WebServerDetection>> detectWebServers(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      final detections = <WebServerDetection>[];
      for (final adapter in builtInWebServerAdapters) {
        try {
          final installed = await adapter.isInstalled(remote);
          if (!installed) {
            detections.add(
              WebServerDetection(
                adapterId: adapter.id,
                label: adapter.label,
                installed: false,
              ),
            );
            continue;
          }
          // Unprivileged probe for the picker; full site load is separate.
          final version = await remote.run(
            adapter.id == 'nginx' ? 'nginx -v 2>&1' : 'caddy version 2>&1',
          );
          final active = await remote.run(
            'systemctl is-active ${remote.quote(adapter.serviceUnit)} 2>/dev/null || true',
          );
          detections.add(
            WebServerDetection(
              adapterId: adapter.id,
              label: adapter.label,
              installed: true,
              version: _webServerVersion(version.combined),
              running: active.output.trim().toLowerCase() == 'active',
            ),
          );
        } catch (_) {
          detections.add(
            WebServerDetection(
              adapterId: adapter.id,
              label: adapter.label,
              installed: false,
            ),
          );
        }
      }
      return detections;
    });
  }

  /// Full status + site listing for one web server adapter.
  Future<WebServerStatus> getWebServerStatus(
    int serverId, {
    required String adapterId,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final adapter = webServerAdapterById(adapterId);
    if (adapter == null) {
      throw ArgumentError.value(adapterId, 'adapterId', 'Unknown web server.');
    }
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      return adapter.loadStatus(remote);
    });
  }

  /// Runs a lifecycle action and returns a structured success/failure result.
  Future<WebServerTaskResult> runWebServerAction(
    int serverId, {
    required String adapterId,
    required WebServerAction action,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final adapter = _requireWebServerAdapter(adapterId);
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
        onOutput: onOutput,
      );
      final title = '${action.englishLabel} ${adapter.label}';
      final steps = <WebServerTaskStep>[];
      try {
        // Pre-validate before reload so a bad config never replaces a live one
        // without a clear check step in the task log.
        if (action == WebServerAction.reload) {
          try {
            final output = await adapter.validateConfig(remote);
            final summary = summarizeCommandOutput(output);
            steps.add(
              WebServerTaskStep(
                id: 'validate',
                label: 'Config check',
                success: true,
                detail: summary.isEmpty
                    ? 'Configuration syntax is valid.'
                    : summary,
              ),
            );
            onOutput?.call('\n✓ Config check passed.\n');
          } catch (error) {
            final detail = summarizeCommandOutput('$error');
            steps.add(
              WebServerTaskStep(
                id: 'validate',
                label: 'Config check',
                success: false,
                detail: detail.isEmpty ? error.toString() : detail,
              ),
            );
            onOutput?.call('\n✗ Config check failed — reload aborted.\n');
            return WebServerTaskResult(
              success: false,
              title: title,
              summary: detail.isEmpty
                  ? 'Config check failed; ${adapter.label} was not reloaded.'
                  : 'Config check failed: $detail',
              steps: steps,
              detail: error.toString(),
            );
          }
        }

        await adapter.runAction(remote, action);
        steps.add(
          WebServerTaskStep(
            id: action.name,
            label: action.englishLabel,
            success: true,
            detail: '${adapter.label} ${action.systemctlVerb} completed.',
          ),
        );

        // Post-check running state for start/stop/restart/reload.
        if (action == WebServerAction.start ||
            action == WebServerAction.stop ||
            action == WebServerAction.restart ||
            action == WebServerAction.reload) {
          final active = await remote.run(
            'systemctl is-active ${remote.quote(adapter.serviceUnit)} 2>/dev/null || true',
          );
          final running = active.output.trim().toLowerCase() == 'active';
          final expectRunning = action != WebServerAction.stop;
          final ok = running == expectRunning;
          steps.add(
            WebServerTaskStep(
              id: 'verify',
              label: 'Service state',
              success: ok,
              detail: running
                  ? '${adapter.serviceUnit} is active.'
                  : '${adapter.serviceUnit} is ${active.output.trim().isEmpty ? 'inactive' : active.output.trim()}.',
            ),
          );
          if (!ok) {
            onOutput?.call('\n✗ Service state check failed.\n');
            return WebServerTaskResult(
              success: false,
              title: title,
              summary: expectRunning
                  ? '${adapter.label} did not become active after ${action.systemctlVerb}.'
                  : '${adapter.label} is still active after stop.',
              steps: steps,
              detail: active.combined,
            );
          }
          onOutput?.call(
            running ? '\n✓ Service is active.\n' : '\n✓ Service is stopped.\n',
          );
        }

        return WebServerTaskResult(
          success: true,
          title: title,
          summary: switch (action) {
            WebServerAction.start => '${adapter.label} started and is running.',
            WebServerAction.stop => '${adapter.label} stopped.',
            WebServerAction.restart =>
              '${adapter.label} restarted and is running.',
            WebServerAction.reload =>
              '${adapter.label} config reloaded successfully.',
            WebServerAction.enable => '${adapter.label} enabled on boot.',
            WebServerAction.disable => '${adapter.label} disabled on boot.',
          },
          steps: steps,
        );
      } catch (error) {
        final detail = summarizeCommandOutput('$error');
        steps.add(
          WebServerTaskStep(
            id: action.name,
            label: action.englishLabel,
            success: false,
            detail: detail.isEmpty ? error.toString() : detail,
          ),
        );
        return WebServerTaskResult(
          success: false,
          title: title,
          summary: detail.isEmpty
              ? 'Failed to ${action.systemctlVerb} ${adapter.label}.'
              : 'Failed to ${action.systemctlVerb} ${adapter.label}: $detail',
          steps: steps,
          detail: error.toString(),
        );
      }
    });
  }

  /// Validates config and returns a structured result (does not throw on fail).
  Future<WebServerTaskResult> validateWebServerConfig(
    int serverId, {
    required String adapterId,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final adapter = _requireWebServerAdapter(adapterId);
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
        onOutput: onOutput,
      );
      final title = 'Validate ${adapter.label}';
      try {
        final output = await adapter.validateConfig(remote);
        final summary = summarizeCommandOutput(output);
        onOutput?.call('\n✓ Configuration is valid.\n');
        return WebServerTaskResult(
          success: true,
          title: title,
          summary: summary.isEmpty
              ? '${adapter.label} configuration is valid.'
              : summary,
          steps: [
            WebServerTaskStep(
              id: 'validate',
              label: 'Config check',
              success: true,
              detail: summary.isEmpty
                  ? 'Configuration syntax is valid.'
                  : summary,
            ),
          ],
          detail: output,
        );
      } catch (error) {
        final detail = summarizeCommandOutput('$error');
        onOutput?.call('\n✗ Configuration check failed.\n');
        return WebServerTaskResult(
          success: false,
          title: title,
          summary: detail.isEmpty
              ? '${adapter.label} configuration is invalid.'
              : detail,
          steps: [
            WebServerTaskStep(
              id: 'validate',
              label: 'Config check',
              success: false,
              detail: detail.isEmpty ? error.toString() : detail,
            ),
          ],
          detail: error.toString(),
        );
      }
    });
  }

  Future<String> readWebServerConfig(
    int serverId, {
    required String adapterId,
    String? siteId,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final adapter = _requireWebServerAdapter(adapterId);
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      final text = await adapter.readConfig(remote, siteId: siteId);
      final bytes = utf8.encode(text);
      if (bytes.length > webServerMaxEditableBytes) {
        throw StateError(
          'Config is larger than 1 MB and cannot be opened in the editor.',
        );
      }
      return text;
    });
  }

  /// Writes config, optionally validates and reloads. Structured task result.
  Future<WebServerTaskResult> applyWebServerConfig(
    int serverId, {
    required String adapterId,
    required String content,
    required WebServerApplyMode mode,
    String? siteId,
    bool sshUserIsRoot = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final adapter = _requireWebServerAdapter(adapterId);
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
        onOutput: onOutput,
      );
      final title = switch (mode) {
        WebServerApplyMode.saveOnly => 'Save ${adapter.label} config',
        WebServerApplyMode.saveAndValidate => 'Save & check ${adapter.label}',
        WebServerApplyMode.saveValidateReload =>
          'Save, check & reload ${adapter.label}',
      };
      final steps = <WebServerTaskStep>[];

      try {
        await adapter.writeConfig(remote, content: content, siteId: siteId);
        steps.add(
          const WebServerTaskStep(
            id: 'save',
            label: 'Save',
            success: true,
            detail: 'Config written to disk.',
          ),
        );
        onOutput?.call('\n✓ Config saved.\n');
      } catch (error) {
        final detail = summarizeCommandOutput('$error');
        steps.add(
          WebServerTaskStep(
            id: 'save',
            label: 'Save',
            success: false,
            detail: detail.isEmpty ? error.toString() : detail,
          ),
        );
        return WebServerTaskResult(
          success: false,
          title: title,
          summary: detail.isEmpty
              ? 'Failed to write ${adapter.label} config.'
              : 'Failed to write config: $detail',
          steps: steps,
          detail: error.toString(),
        );
      }

      if (mode == WebServerApplyMode.saveOnly) {
        return WebServerTaskResult(
          success: true,
          title: title,
          summary: '${adapter.label} config saved.',
          steps: steps,
        );
      }

      try {
        final output = await adapter.validateConfig(remote);
        final summary = summarizeCommandOutput(output);
        steps.add(
          WebServerTaskStep(
            id: 'validate',
            label: 'Config check',
            success: true,
            detail: summary.isEmpty
                ? 'Configuration syntax is valid.'
                : summary,
          ),
        );
        onOutput?.call('\n✓ Config check passed.\n');
      } catch (error) {
        final detail = summarizeCommandOutput('$error');
        steps.add(
          WebServerTaskStep(
            id: 'validate',
            label: 'Config check',
            success: false,
            detail: detail.isEmpty ? error.toString() : detail,
          ),
        );
        onOutput?.call('\n✗ Config check failed — reload skipped.\n');
        return WebServerTaskResult(
          success: false,
          title: title,
          summary: detail.isEmpty
              ? 'Config saved but check failed. Service was not reloaded.'
              : 'Config saved but check failed: $detail',
          steps: steps,
          detail: error.toString(),
        );
      }

      if (mode == WebServerApplyMode.saveAndValidate) {
        return WebServerTaskResult(
          success: true,
          title: title,
          summary: '${adapter.label} config saved and validated.',
          steps: steps,
        );
      }

      try {
        await adapter.runAction(remote, WebServerAction.reload);
        steps.add(
          WebServerTaskStep(
            id: 'reload',
            label: 'Reload',
            success: true,
            detail: '${adapter.label} reloaded.',
          ),
        );
        final active = await remote.run(
          'systemctl is-active ${remote.quote(adapter.serviceUnit)} 2>/dev/null || true',
        );
        final running = active.output.trim().toLowerCase() == 'active';
        steps.add(
          WebServerTaskStep(
            id: 'verify',
            label: 'Service state',
            success: running,
            detail: running
                ? '${adapter.serviceUnit} is active.'
                : '${adapter.serviceUnit} is not active after reload.',
          ),
        );
        if (!running) {
          onOutput?.call('\n✗ Service is not active after reload.\n');
          return WebServerTaskResult(
            success: false,
            title: title,
            summary:
                'Config saved and valid, but ${adapter.label} is not active after reload.',
            steps: steps,
            detail: active.combined,
          );
        }
        onOutput?.call('\n✓ Config reloaded; service is active.\n');
        return WebServerTaskResult(
          success: true,
          title: title,
          summary: '${adapter.label} config saved, validated, and reloaded.',
          steps: steps,
        );
      } catch (error) {
        final detail = summarizeCommandOutput('$error');
        steps.add(
          WebServerTaskStep(
            id: 'reload',
            label: 'Reload',
            success: false,
            detail: detail.isEmpty ? error.toString() : detail,
          ),
        );
        return WebServerTaskResult(
          success: false,
          title: title,
          summary: detail.isEmpty
              ? 'Config valid but reload failed.'
              : 'Config valid but reload failed: $detail',
          steps: steps,
          detail: error.toString(),
        );
      }
    });
  }

  Future<String> getWebServerLogs(
    int serverId, {
    required String adapterId,
    int lines = 200,
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    final adapter = _requireWebServerAdapter(adapterId);
    return withClient(serverId, (client) async {
      final remote = _webServerRemote(
        client,
        sshUserIsRoot: sshUserIsRoot,
        sudoPassword: sudoPassword,
      );
      return adapter.getLogs(remote, lines: lines);
    });
  }

  WebServerAdapter _requireWebServerAdapter(String adapterId) {
    final adapter = webServerAdapterById(adapterId);
    if (adapter == null) {
      throw ArgumentError.value(adapterId, 'adapterId', 'Unknown web server.');
    }
    return adapter;
  }

  WebServerRemote _webServerRemote(
    SSHClient client, {
    required bool sshUserIsRoot,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) {
    return _SshWebServerRemote(
      execute: (command, {privileged = false, stdinPayload}) async {
        onOutput?.call('\$ $command\n');
        final _CommandResult result;
        if (!privileged) {
          result = await _execute(client, command, stdin: stdinPayload);
        } else {
          final prefix = _rootPrefix(sshUserIsRoot, sudoPassword);
          // sudo -S reads the password as the first stdin line; remaining
          // bytes are available to the command (used by tee for file writes).
          final String? stdin;
          if (sshUserIsRoot) {
            stdin = stdinPayload;
          } else if (sudoPassword == null) {
            stdin = stdinPayload;
          } else if (stdinPayload == null) {
            stdin = sudoPassword;
          } else {
            stdin = '$sudoPassword\n$stdinPayload';
          }
          result = await _execute(client, '$prefix$command', stdin: stdin);
        }
        final mapped = WebServerCommandResult(
          stdout: result.stdout,
          stderr: result.stderr,
          exitCode: result.exitCode,
        );
        final combined = mapped.combined.trim();
        if (combined.isNotEmpty) {
          onOutput?.call(combined.endsWith('\n') ? combined : '$combined\n');
        }
        if (result.exitCode != 0) {
          onOutput?.call('[exit ${result.exitCode}]\n');
        }
        return mapped;
      },
      quoteFn: _shellSingleQuote,
    );
  }

  String _rootPrefix(bool sshUserIsRoot, String? sudoPassword) {
    if (sshUserIsRoot) return '';
    return sudoPassword == null ? 'sudo -n ' : 'sudo -S -p "" ';
  }

  String? _rootStdin(bool sshUserIsRoot, String? sudoPassword) {
    if (sshUserIsRoot) return null;
    return sudoPassword;
  }

  String _ufwAddCommand(FirewallRuleDraft draft) {
    final action = switch (draft.action) {
      FirewallAction.allow => 'allow',
      FirewallAction.deny => 'deny',
      FirewallAction.reject => 'reject',
      FirewallAction.drop => 'deny',
    };
    final port = draft.port.trim();
    final protocol = draft.protocol.trim().toLowerCase();
    final target = protocol.isEmpty || protocol == 'any'
        ? port
        : '$port/$protocol';
    final from = draft.source?.trim();
    if (from != null && from.isNotEmpty) {
      return 'ufw $action from ${_shellSingleQuote(from)} to any port '
          '${protocol.isEmpty || protocol == 'any' ? port : '$port proto $protocol'}';
    }
    return 'ufw $action $target';
  }

  String _firewalldAddCommand(FirewallRuleDraft draft) {
    final port = draft.port.trim();
    final protocol = draft.protocol.trim().toLowerCase();
    final proto = protocol.isEmpty || protocol == 'any' ? 'tcp' : protocol;
    final portSpec = port.contains('/') ? port : '$port/$proto';
    // Single sudo session so both permanent write and reload succeed.
    return 'sh -c "firewall-cmd --permanent --add-port=$portSpec && firewall-cmd --reload"';
  }

  FirewallStatus _parseUfwStatus(
    _CommandResult result, {
    _CommandResult? verbose,
  }) {
    final text = result.stdout.isNotEmpty ? result.stdout : result.stderr;
    final verboseText = verbose == null
        ? text
        : (verbose.stdout.isNotEmpty ? verbose.stdout : verbose.stderr);
    if (result.exitCode != 0 && text.trim().isEmpty) {
      return FirewallStatus(
        backend: FirewallBackend.ufw,
        active: false,
        error: _commandError(result),
      );
    }
    final statusSource = verboseText.isNotEmpty ? verboseText : text;
    final lower = statusSource.toLowerCase();
    final active = lower.contains('status: active');
    String? defaultIncoming;
    String? defaultOutgoing;
    final defaultMatch = RegExp(
      r'Default:\s*(\w+)\s*\(incoming\),\s*(\w+)\s*\(outgoing\)',
      caseSensitive: false,
    ).firstMatch(statusSource);
    if (defaultMatch != null) {
      defaultIncoming = defaultMatch.group(1);
      defaultOutgoing = defaultMatch.group(2);
    }

    final rules = <FirewallRule>[];
    // Prefer numbered status if present; otherwise parse verbose rows.
    final numbered = RegExp(r'^\s*\[\s*(\d+)\s*\]\s+(.+)$', multiLine: true);
    final numberedMatches = numbered.allMatches(text).toList();
    if (numberedMatches.isNotEmpty) {
      for (final match in numberedMatches) {
        final id = match.group(1)!;
        // Strip trailing ANSI/color leftovers and "(v6)" annotations stay.
        final body = match
            .group(2)!
            .replaceAll(RegExp(r'\x1B\[[0-9;]*[A-Za-z]'), '')
            .trim();
        rules.add(
          FirewallRule(
            id: id,
            display: body,
            action: _guessFirewallAction(body),
          ),
        );
      }
    } else {
      var inRules = false;
      var index = 1;
      for (final line in statusSource.split('\n')) {
        final trimmed = line.trimRight();
        if (trimmed.toLowerCase().startsWith('to ') &&
            trimmed.toLowerCase().contains('action')) {
          inRules = true;
          continue;
        }
        if (!inRules) continue;
        if (trimmed.isEmpty || trimmed.startsWith('--')) continue;
        final fields = trimmed.split(RegExp(r'\s{2,}'));
        if (fields.isEmpty) continue;
        final display = trimmed.trim();
        rules.add(
          FirewallRule(
            id: '$index',
            display: display,
            action: _guessFirewallAction(display),
            port: fields.firstOrNull?.trim(),
          ),
        );
        index++;
      }
    }

    return FirewallStatus(
      backend: FirewallBackend.ufw,
      active: active,
      rules: rules,
      defaultIncoming: defaultIncoming,
      defaultOutgoing: defaultOutgoing,
      rawStatus: statusSource,
      error: result.exitCode != 0 && !active ? _commandError(result) : null,
    );
  }

  FirewallStatus _parseFirewalldStatus(
    _CommandResult stateResult,
    _CommandResult listResult,
  ) {
    final active =
        stateResult.stdout.trim().toLowerCase() == 'running' ||
        stateResult.stderr.trim().toLowerCase() == 'running';
    final text = listResult.stdout.isNotEmpty
        ? listResult.stdout
        : listResult.stderr;
    final rules = <FirewallRule>[];
    final zones = <String>[];
    final zoneMatch = RegExp(
      r'^(\S+)\s*\(active\)',
      multiLine: true,
    ).firstMatch(text);
    if (zoneMatch != null) zones.add(zoneMatch.group(1)!);

    final portsMatch = RegExp(
      r'ports:\s*(.*)$',
      multiLine: true,
    ).firstMatch(text);
    if (portsMatch != null) {
      for (final port in portsMatch.group(1)!.split(RegExp(r'\s+'))) {
        final value = port.trim();
        if (value.isEmpty) continue;
        rules.add(
          FirewallRule(
            id: value,
            display: 'ALLOW $value',
            action: FirewallAction.allow,
            port: value,
          ),
        );
      }
    }
    final servicesMatch = RegExp(
      r'services:\s*(.*)$',
      multiLine: true,
    ).firstMatch(text);
    if (servicesMatch != null) {
      for (final service in servicesMatch.group(1)!.split(RegExp(r'\s+'))) {
        final value = service.trim();
        if (value.isEmpty) continue;
        rules.add(
          FirewallRule(
            id: 'service:$value',
            display: 'ALLOW service $value',
            action: FirewallAction.allow,
            port: value,
          ),
        );
      }
    }

    return FirewallStatus(
      backend: FirewallBackend.firewalld,
      active: active,
      rules: rules,
      zones: zones,
      rawStatus: text,
      error: !active && stateResult.exitCode != 0
          ? _commandError(stateResult)
          : null,
    );
  }

  FirewallStatus _parseNftStatus(_CommandResult result) {
    final text = result.stdout.isNotEmpty ? result.stdout : result.stderr;
    if (result.exitCode != 0 && text.trim().isEmpty) {
      return FirewallStatus(
        backend: FirewallBackend.nftables,
        active: false,
        error: _commandError(result),
      );
    }
    final rules = <FirewallRule>[];
    var index = 1;
    for (final line in text.split('\n')) {
      final trimmed = line.trim();
      if (trimmed.isEmpty) continue;
      if (trimmed.startsWith('table ') ||
          trimmed.startsWith('chain ') ||
          trimmed == '{' ||
          trimmed == '}') {
        continue;
      }
      rules.add(
        FirewallRule(
          id: '$index',
          display: trimmed,
          action: _guessFirewallAction(trimmed),
        ),
      );
      index++;
      if (rules.length >= 200) break;
    }
    return FirewallStatus(
      backend: FirewallBackend.nftables,
      active: text.trim().isNotEmpty,
      rules: rules,
      rawStatus: text,
    );
  }

  FirewallStatus _parseIptablesStatus(_CommandResult result) {
    final text = result.stdout.isNotEmpty ? result.stdout : result.stderr;
    if (result.exitCode != 0 && text.trim().isEmpty) {
      return FirewallStatus(
        backend: FirewallBackend.iptables,
        active: false,
        error: _commandError(result),
      );
    }
    final rules = <FirewallRule>[];
    for (final line in text.split('\n')) {
      final trimmed = line.trim();
      if (trimmed.isEmpty ||
          trimmed.startsWith('Chain ') ||
          trimmed.startsWith('num ') ||
          trimmed.startsWith('target ')) {
        continue;
      }
      final match = RegExp(r'^(\d+)\s+(.+)$').firstMatch(trimmed);
      if (match == null) continue;
      rules.add(
        FirewallRule(
          id: match.group(1)!,
          display: match.group(2)!.trim(),
          action: _guessFirewallAction(match.group(2)!),
        ),
      );
      if (rules.length >= 200) break;
    }
    return FirewallStatus(
      backend: FirewallBackend.iptables,
      active: rules.isNotEmpty || text.contains('Chain'),
      rules: rules,
      rawStatus: text,
    );
  }

  FirewallAction? _guessFirewallAction(String text) {
    final lower = text.toLowerCase();
    if (lower.contains('allow') || lower.contains('accept')) {
      return FirewallAction.allow;
    }
    if (lower.contains('deny') || lower.contains('drop')) {
      return FirewallAction.deny;
    }
    if (lower.contains('reject')) return FirewallAction.reject;
    return null;
  }

  /// Lists every installed Docker and Podman environment for both the SSH user
  /// and root. Root is intentionally non-interactive: MaidKit never requests
  /// or transports a sudo password.
  Future<List<ContainerEnvironment>> listContainers(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final environments = <ContainerEnvironment>[];
      for (final runtime in ContainerRuntime.values) {
        final available = await _runtimeAvailable(client, runtime);
        if (!available) continue;
        final scopes = sshUserIsRoot
            ? const [ContainerScope.root]
            : ContainerScope.values;
        for (final scope in scopes) {
          environments.add(
            await _listContainerEnvironment(
              client,
              runtime,
              scope,
              sudoPassword: sudoPassword,
            ),
          );
        }
      }
      return _deduplicateContainerEnvironments(environments);
    });
  }

  /// A Docker compatibility shim backed by Podman reports the exact same
  /// containers through both CLIs. Keep one result per ID and scope, with the
  /// native Podman runtime taking precedence so future project actions use it.
  List<ContainerEnvironment> _deduplicateContainerEnvironments(
    List<ContainerEnvironment> environments,
  ) {
    final seenByScope = <ContainerScope, Set<String>>{
      for (final scope in ContainerScope.values) scope: <String>{},
    };
    final keptByEnvironment = <ContainerEnvironment, List<ServerContainer>>{};
    for (final environment in [
      ...environments,
    ]..sort((a, b) => b.runtime.index.compareTo(a.runtime.index))) {
      if (!environment.isAvailable) continue;
      final seen = seenByScope[environment.scope]!;
      keptByEnvironment[environment] = [
        for (final container in environment.containers)
          if (seen.add(container.id)) container,
      ];
    }
    return [
      for (final environment in environments)
        if (!keptByEnvironment.containsKey(environment) ||
            keptByEnvironment[environment]!.isNotEmpty)
          ContainerEnvironment(
            runtime: environment.runtime,
            scope: environment.scope,
            containers:
                keptByEnvironment[environment] ?? environment.containers,
            error: environment.error,
          ),
    ];
  }

  Future<void> runContainerAction(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    required ContainerAction action,

    /// When [action] is [ContainerAction.remove], forces removal of a running
    /// container (`rm -f`). Ignored for other actions.
    bool force = false,
    String? sudoPassword,
  }) async {
    if (!RegExp(r'^[A-Za-z0-9][A-Za-z0-9_.:-]*$').hasMatch(containerId)) {
      throw ArgumentError.value(
        containerId,
        'containerId',
        'Invalid container ID.',
      );
    }
    final verb = action == ContainerAction.remove
        ? 'rm ${force ? '-f ' : ''}'
        : '${action.cliVerb} ';
    await withClient(serverId, (client) async {
      final result = await _execute(
        client,
        '${_scopePrefix(scope, sudoPassword)}${runtime.name} $verb$containerId',
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      if (result.exitCode != 0) {
        throw StateError(_commandError(result));
      }
    });
  }

  /// Executes a non-interactive command inside a running container.
  ///
  /// The command is evaluated by the container's `/bin/sh`, which preserves
  /// quoted arguments and supports custom command strings from the UI.
  Future<void> runContainerCommand(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    required String command,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeContainerRef(containerId)) {
      throw ArgumentError.value(
        containerId,
        'containerId',
        'Invalid container ID.',
      );
    }
    final trimmed = command.trim();
    if (trimmed.isEmpty) {
      throw ArgumentError.value(command, 'command', 'Command is required.');
    }
    final cliCommand =
        '${runtime.name} exec ${_shellSingleQuote(containerId)} '
        'sh -c ${_shellSingleQuote(trimmed)}';
    final displayCommand =
        '${runtime.name} exec ${_shellSingleQuote(containerId)} $trimmed';
    await withClient(serverId, (client) async {
      onOutput?.call('\$ $displayCommand\n');
      final result = await _executeStreaming(
        client,
        '${_scopePrefix(scope, sudoPassword)}$cliCommand',
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  Future<bool> _runtimeAvailable(
    SSHClient client,
    ContainerRuntime runtime,
  ) async {
    final result = await _execute(client, 'command -v ${runtime.name}');
    if (result.exitCode != 0) return false;
    if (runtime != ContainerRuntime.docker) return true;
    // Distro podman shims install `docker` as a wrapper around podman; the
    // CLI exists but answers `--version` with podman's version string. Skip
    // it while the real podman is present so containers/images are not
    // listed twice.
    final version = await _execute(client, 'docker --version');
    if (!version.stdout.toLowerCase().contains('podman')) return true;
    final podman = await _execute(client, 'command -v podman');
    return podman.exitCode != 0;
  }

  Future<ContainerEnvironment> _listContainerEnvironment(
    SSHClient client,
    ContainerRuntime runtime,
    ContainerScope scope, {
    String? sudoPassword,
  }) async {
    // Podman's `ps` reporter does not implement Docker's `.Label` template
    // field. Read the portable basic fields first, then inspect labels per
    // container; both Docker and Podman expose `.Config.Labels` there.
    final script =
        '''
${runtime.name} ps -a --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}' |
while IFS="\$(printf '\t')" read -r id name image state status; do
  labels=\$(${runtime.name} inspect --format '{{with index .Config.Labels "com.docker.compose.project"}}{{.}}{{end}}\t{{with index .Config.Labels "io.podman.compose.project"}}{{.}}{{end}}' "\$id")
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "\$id" "\$name" "\$image" "\$state" "\$status" "\$labels"
done
''';
    final result = await _execute(
      client,
      _scopedShell(scope, sudoPassword, script),
      stdin: scope == ContainerScope.root ? sudoPassword : null,
    );
    if (result.exitCode != 0) {
      return ContainerEnvironment(
        runtime: runtime,
        scope: scope,
        error: _commandError(result),
      );
    }
    return ContainerEnvironment(
      runtime: runtime,
      scope: scope,
      containers: result.stdout
          .split('\n')
          .map(_parseContainer)
          .whereType<ServerContainer>()
          .toList(),
    );
  }

  Future<_CommandResult> _execute(
    SSHClient client,
    String command, {
    String? stdin,
  }) async {
    final session = await client.execute(_withRemoteToolPath(command));
    final stdout = utf8.decoder.bind(session.stdout).join();
    final stderr = utf8.decoder.bind(session.stderr).join();
    if (stdin != null) {
      session.stdin.add(Uint8List.fromList(utf8.encode('$stdin\n')));
      await session.stdin.close();
    }
    await session.done;
    return _CommandResult(
      stdout: await stdout,
      stderr: await stderr,
      exitCode: session.exitCode ?? 1,
    );
  }

  /// Streams stdout and stderr chunks while a remote command runs.
  ///
  /// When [usePty] is true (default for live task UIs), the remote process sees
  /// a terminal so tools like docker/podman emit ANSI colors and `\r` progress
  /// rewrites instead of non-interactive plain dumps.
  Future<_CommandResult> _executeStreaming(
    SSHClient client,
    String command, {
    String? stdin,
    void Function(String chunk)? onOutput,
    void Function(SSHSession session)? onSession,
    bool usePty = true,
  }) async {
    final session = await client.execute(
      _withRemoteToolPath(command),
      pty: usePty
          ? const SSHPtyConfig(type: 'xterm-256color', width: 120, height: 40)
          : null,
    );
    onSession?.call(session);
    final stdoutBuffer = StringBuffer();
    final stderrBuffer = StringBuffer();
    final stdoutDone = utf8.decoder.bind(session.stdout).listen((chunk) {
      stdoutBuffer.write(chunk);
      onOutput?.call(chunk);
    }).asFuture<void>();
    final stderrDone = utf8.decoder.bind(session.stderr).listen((chunk) {
      stderrBuffer.write(chunk);
      onOutput?.call(chunk);
    }).asFuture<void>();
    if (stdin != null) {
      session.stdin.add(Uint8List.fromList(utf8.encode('$stdin\n')));
      await session.stdin.close();
    }
    await session.done;
    await Future.wait([stdoutDone, stderrDone]);
    return _CommandResult(
      stdout: stdoutBuffer.toString(),
      stderr: stderrBuffer.toString(),
      exitCode: session.exitCode ?? 1,
    );
  }

  String _withRemoteToolPath(String command) =>
      'export PATH="$_remoteToolPath:\$PATH"; $command';

  /// Local image tags available to [runtime] under [scope], newest first.
  ///
  /// Used by autocomplete UIs; dangling / untagged images are omitted.
  Future<List<String>> listContainerImages(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final result = await _execute(
        client,
        '${_scopePrefix(scope, sudoPassword)}'
        "${runtime.name} images --format '{{.Repository}}:{{.Tag}}'",
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
      final images = <String>{};
      for (final line in result.stdout.split('\n')) {
        final image = line.trim();
        if (image.isEmpty ||
            image == '<none>:<none>' ||
            image.endsWith(':<none>')) {
          continue;
        }
        images.add(image);
      }
      return images.toList()..sort();
    });
  }

  /// Lists Docker and Podman images for the SSH user and root environments.
  Future<List<ImageEnvironment>> listImages(
    int serverId, {
    bool sshUserIsRoot = false,
    String? sudoPassword,
  }) async {
    return withClient(serverId, (client) async {
      final environments = <ImageEnvironment>[];
      for (final runtime in ContainerRuntime.values) {
        final available = await _runtimeAvailable(client, runtime);
        if (!available) continue;
        final scopes = sshUserIsRoot
            ? const [ContainerScope.root]
            : ContainerScope.values;
        for (final scope in scopes) {
          environments.add(
            await _listImageEnvironment(
              client,
              runtime,
              scope,
              sudoPassword: sudoPassword,
            ),
          );
        }
      }
      return _deduplicateImageEnvironments(environments);
    });
  }

  /// Same Docker-via-Podman shim handling as containers: prefer Podman when
  /// both CLIs report an identical image id under the same scope.
  List<ImageEnvironment> _deduplicateImageEnvironments(
    List<ImageEnvironment> environments,
  ) {
    final seenByScope = <ContainerScope, Set<String>>{
      for (final scope in ContainerScope.values) scope: <String>{},
    };
    final keptByEnvironment = <ImageEnvironment, List<ServerContainerImage>>{};
    for (final environment in [
      ...environments,
    ]..sort((a, b) => b.runtime.index.compareTo(a.runtime.index))) {
      if (!environment.isAvailable) continue;
      final seen = seenByScope[environment.scope]!;
      keptByEnvironment[environment] = [
        for (final image in environment.images)
          if (seen.add(image.id)) image,
      ];
    }
    return [
      for (final environment in environments)
        if (!keptByEnvironment.containsKey(environment) ||
            keptByEnvironment[environment]!.isNotEmpty)
          ImageEnvironment(
            runtime: environment.runtime,
            scope: environment.scope,
            images: keptByEnvironment[environment] ?? environment.images,
            error: environment.error,
          ),
    ];
  }

  Future<ImageEnvironment> _listImageEnvironment(
    SSHClient client,
    ContainerRuntime runtime,
    ContainerScope scope, {
    String? sudoPassword,
  }) async {
    final prefix = _scopePrefix(scope, sudoPassword);
    final stdin = scope == ContainerScope.root ? sudoPassword : null;
    final result = await _execute(
      client,
      '$prefix'
      "${runtime.name} images --format "
      "'{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedSince}}'",
      stdin: stdin,
    );
    if (result.exitCode != 0) {
      return ImageEnvironment(
        runtime: runtime,
        scope: scope,
        error: _commandError(result),
      );
    }
    final parsed = result.stdout
        .split('\n')
        .map(_parseImage)
        .whereType<ServerContainerImage>()
        .toList();
    final used = await _listUsedImageMarkers(
      client,
      runtime,
      scope,
      sudoPassword: sudoPassword,
    );
    return ImageEnvironment(
      runtime: runtime,
      scope: scope,
      images: [
        for (final image in parsed)
          image.copyWith(unused: !_imageIsInUse(image, used)),
      ],
    );
  }

  /// Collects image IDs and name refs attached to any container so unused
  /// labels match what `image prune -a` would reclaim.
  Future<({Set<String> ids, Set<String> refs})> _listUsedImageMarkers(
    SSHClient client,
    ContainerRuntime runtime,
    ContainerScope scope, {
    String? sudoPassword,
  }) async {
    final stdin = scope == ContainerScope.root ? sudoPassword : null;
    // Image config name from `ps` (may be short) plus canonical Image ID from
    // inspect (sha256:…) so tag rewrites and digests still match.
    final script =
        '''
ids=\$(${runtime.name} ps -aq 2>/dev/null)
if [ -n "\$ids" ]; then
  ${runtime.name} ps -a --no-trunc --format '{{.Image}}'
  ${runtime.name} inspect --format '{{.Image}}' \$ids 2>/dev/null
fi
''';
    final result = await _execute(
      client,
      _scopedShell(scope, sudoPassword, script),
      stdin: stdin,
    );
    if (result.exitCode != 0 && result.stdout.trim().isEmpty) {
      return (ids: <String>{}, refs: <String>{});
    }
    final ids = <String>{};
    final refs = <String>{};
    for (final line in result.stdout.split('\n')) {
      final raw = line.trim();
      if (raw.isEmpty) continue;
      final withoutDigest = raw.split('@').first.trim();
      if (withoutDigest.startsWith('sha256:')) {
        final full = withoutDigest.substring(7);
        ids.add(full);
        if (full.length >= 12) ids.add(full.substring(0, 12));
      } else if (RegExp(r'^[a-f0-9]{12,64}$').hasMatch(withoutDigest)) {
        ids.add(withoutDigest);
        if (withoutDigest.length >= 12) {
          ids.add(withoutDigest.substring(0, 12));
        }
      } else {
        refs.add(withoutDigest);
        final slash = withoutDigest.lastIndexOf('/');
        final name = slash >= 0
            ? withoutDigest.substring(slash + 1)
            : withoutDigest;
        refs.add(name);
        if (!name.contains(':')) {
          refs.add('$name:latest');
        }
      }
    }
    return (ids: ids, refs: refs);
  }

  bool _imageIsInUse(
    ServerContainerImage image,
    ({Set<String> ids, Set<String> refs}) used,
  ) {
    final id = image.id.trim();
    final idBare = id.startsWith('sha256:') ? id.substring(7) : id;
    if (used.ids.contains(id) ||
        used.ids.contains(idBare) ||
        (idBare.length >= 12 && used.ids.contains(idBare.substring(0, 12)))) {
      return true;
    }
    for (final usedId in used.ids) {
      if (usedId.length >= 12 &&
          idBare.length >= 12 &&
          (usedId.startsWith(idBare) || idBare.startsWith(usedId))) {
        return true;
      }
    }

    final repository = image.repository.trim();
    final tag = image.tag.trim();
    if (repository.isEmpty || repository == '<none>') return false;

    final candidates = <String>{
      image.reference,
      repository,
      if (tag.isNotEmpty && tag != '<none>') '$repository:$tag',
      if (tag.isEmpty || tag == '<none>') '$repository:latest',
    };
    // Short names: docker.io/library/nginx:latest ↔ nginx:latest ↔ nginx
    final shortRepo = repository.contains('/')
        ? repository.split('/').last
        : repository;
    candidates.add(shortRepo);
    if (tag.isNotEmpty && tag != '<none>') {
      candidates.add('$shortRepo:$tag');
    } else {
      candidates.add('$shortRepo:latest');
    }

    for (final candidate in candidates) {
      if (used.refs.contains(candidate)) return true;
      for (final ref in used.refs) {
        if (ref == candidate ||
            ref.endsWith('/$candidate') ||
            candidate.endsWith('/$ref') ||
            ref.endsWith(':$candidate') ||
            candidate.endsWith(':$ref')) {
          return true;
        }
      }
    }
    return false;
  }

  ServerContainerImage? _parseImage(String line) {
    final fields = line.split('\t');
    if (fields.length < 5 || fields[0].trim().isEmpty) return null;
    return ServerContainerImage(
      id: fields[0].trim(),
      repository: fields[1].trim(),
      tag: fields[2].trim(),
      size: fields[3].trim(),
      created: fields[4].trim(),
    );
  }

  Future<void> runImageAction(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String imageId,
    required ImageAction action,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeContainerRef(imageId)) {
      throw ArgumentError.value(imageId, 'imageId', 'Invalid image ID.');
    }
    final command = switch (action) {
      ImageAction.remove => '${runtime.name} rmi $imageId',
    };
    await withClient(serverId, (client) async {
      onOutput?.call('\$ $command\n');
      final result = await _executeStreaming(
        client,
        '${_scopePrefix(scope, sudoPassword)}$command',
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) {
        throw StateError(_commandError(result));
      }
    });
  }

  /// Runs `docker|podman image prune` with optional live [onOutput] streaming.
  ///
  /// Without [allUnused], only dangling (untagged) images are removed. With
  /// [allUnused] (`-a`), every image not used by a container is removed —
  /// matching the UI "Unused" label for tagged images.
  Future<void> pruneImages(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    bool force = true,
    bool allUnused = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    final flags = StringBuffer();
    if (allUnused) flags.write(' -a');
    if (force) flags.write(' -f');
    final displayCmd = '${runtime.name} image prune$flags';
    await withClient(serverId, (client) async {
      onOutput?.call('\$ $displayCmd\n');
      final result = await _executeStreaming(
        client,
        '${_scopePrefix(scope, sudoPassword)}$displayCmd',
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) {
        throw StateError(_commandError(result));
      }
    });
  }

  ServerContainer? _parseContainer(String line) {
    final fields = line.split('\t');
    if (fields.length != 7 || fields.take(5).any((field) => field.isEmpty)) {
      return null;
    }
    return ServerContainer(
      id: fields[0],
      name: fields[1],
      image: fields[2],
      state: fields[3],
      status: fields[4],
      composeProject: fields[5].isEmpty
          ? (fields[6].isEmpty ? null : fields[6])
          : fields[5],
    );
  }

  Future<void> deployComposeProject(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String projectName,
    required String directory,
    required String composeSource,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeProjectName(projectName) || !_safeRemoteDirectory(directory)) {
      throw ArgumentError('Project name or remote directory is invalid.');
    }
    final encoded = base64.encode(utf8.encode(composeSource));
    await withClient(serverId, (client) async {
      // Keep every part of the deployment in the same privileged shell. A
      // prefix on only `mkdir` leaves the redirected file write running as the
      // SSH user, which fails for folders such as /srv.
      final script =
          'mkdir -p $directory && '
          'printf %s $encoded | base64 -d > $directory/compose.yaml && '
          'cd $directory && COMPOSE_ANSI=always ${runtime.name} compose '
          '--ansi always -p $projectName up -d';
      final command = _scopedShell(scope, sudoPassword, script);
      onOutput?.call(
        '\$ ${runtime.name} compose -p $projectName up -d  ($directory)\n',
      );
      final result = await _executeStreaming(
        client,
        command,
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// Reads the first conventional compose file from a directory using the
  /// selected container scope. This is intentionally command based rather
  /// than SFTP so root-owned project folders can be imported as well.
  Future<(String source, String fileName)?> readComposeFile(
    int serverId, {
    required ContainerScope scope,
    required String directory,
    String? sudoPassword,
  }) async {
    if (!_safeRemoteDirectory(directory)) {
      throw ArgumentError.value(directory, 'directory', 'Invalid directory.');
    }
    const names = [
      'compose.yaml',
      'compose.yml',
      'docker-compose.yaml',
      'docker-compose.yml',
    ];
    final checks = names
        .map(
          (name) =>
              'if [ -f $directory/$name ]; then '
              'printf "%s\\n" $name; cat $directory/$name; exit 0; fi',
        )
        .join('; ');
    return withClient(serverId, (client) async {
      final result = await _execute(
        client,
        _scopedShell(scope, sudoPassword, '$checks; exit 2'),
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      if (result.exitCode == 2) return null;
      if (result.exitCode != 0) throw StateError(_commandError(result));
      final split = result.stdout.indexOf('\n');
      if (split <= 0) return null;
      return (
        result.stdout.substring(split + 1).trimRight(),
        result.stdout.substring(0, split),
      );
    });
  }

  Future<void> startRawContainer(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String image,
    required String name,
    String arguments = '',
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeProjectName(name) || image.trim().isEmpty) {
      throw ArgumentError('Container name and image are required.');
    }
    // Arguments are deliberately a terminal-like escape hatch. The image and
    // name remain validated, while advanced runtime flags stay available.
    final command =
        '${_scopePrefix(scope, sudoPassword)}${runtime.name} run -d '
        '--name $name ${arguments.isEmpty ? '' : '$arguments '}$image';
    await withClient(serverId, (client) async {
      onOutput?.call(
        '\$ ${runtime.name} run -d --name $name '
        '${arguments.isEmpty ? '' : '$arguments '}$image\n',
      );
      final result = await _executeStreaming(
        client,
        command,
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  bool _safeContainerRef(String value) =>
      RegExp(r'^[A-Za-z0-9][A-Za-z0-9_.:-]*$').hasMatch(value);

  /// Full inspect payload for one container, including fields used to rebuild
  /// a `run` command.
  Future<ContainerInspectDetail> inspectContainer(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    String? sudoPassword,
  }) async {
    if (!_safeContainerRef(containerId)) {
      throw ArgumentError.value(containerId, 'containerId', 'Invalid id.');
    }
    return withClient(serverId, (client) async {
      final result = await _execute(
        client,
        '${_scopePrefix(scope, sudoPassword)}'
        "${runtime.name} inspect --format '{{json .}}' $containerId",
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
      final raw = result.stdout.trim();
      if (raw.isEmpty) {
        throw StateError('Inspect returned no data for $containerId.');
      }
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) {
        throw StateError('Inspect payload was not a JSON object.');
      }
      return _parseContainerInspect(decoded, rawJson: raw);
    });
  }

  /// Recent container logs (`stdout`/`stderr` merged by the runtime).
  ///
  /// Docker/Podman send the container's stdout to the CLI's stdout and the
  /// container's stderr to the CLI's stderr, so both streams must be merged.
  Future<String> readContainerLogs(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    int tail = 300,
    bool timestamps = false,
    String? sudoPassword,
  }) async {
    if (!_safeContainerRef(containerId)) {
      throw ArgumentError.value(containerId, 'containerId', 'Invalid id.');
    }
    final safeTail = tail.clamp(1, 5000);
    return withClient(serverId, (client) async {
      final flags = StringBuffer('--tail $safeTail');
      if (timestamps) flags.write(' --timestamps');
      final result = await _execute(
        client,
        '${_scopePrefix(scope, sudoPassword)}'
        '${runtime.name} logs $flags $containerId',
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      final merged = _mergeContainerLogStreams(result.stdout, result.stderr);
      // Missing container / permission errors have no log body.
      if (result.exitCode != 0 && merged.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      return merged;
    });
  }

  /// Merged logs for every service in a Compose project.
  ///
  /// Uses `compose logs` so multi-service stacks keep the service-name prefix
  /// on each line. Tail applies per service (Compose CLI behavior).
  Future<String> readComposeProjectLogs(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String projectName,
    required String directory,
    int tail = 300,
    bool timestamps = false,
    String? sudoPassword,
  }) async {
    if (!_safeProjectName(projectName) || !_safeRemoteDirectory(directory)) {
      throw ArgumentError('Project name or remote directory is invalid.');
    }
    final safeTail = tail.clamp(1, 5000);
    return withClient(serverId, (client) async {
      final flags = StringBuffer('--tail $safeTail');
      if (timestamps) flags.write(' --timestamps');
      final composeCmd = '${runtime.name} compose -p $projectName logs $flags';
      final result = await _execute(
        client,
        _scopedShell(scope, sudoPassword, 'cd $directory && $composeCmd'),
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      final merged = _mergeContainerLogStreams(result.stdout, result.stderr);
      if (result.exitCode != 0 && merged.trim().isEmpty) {
        throw StateError(_commandError(result));
      }
      return merged;
    });
  }

  /// Live-follow one container's logs (`docker|podman logs -f`).
  ///
  /// Call [LogFollowHandle.cancel] when leaving the page or restarting the
  /// stream so the remote process is stopped.
  Future<LogFollowHandle> followContainerLogs(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    required void Function(String chunk) onChunk,
    int tail = 300,
    bool timestamps = false,
    String? sudoPassword,
  }) async {
    if (!_safeContainerRef(containerId)) {
      throw ArgumentError.value(containerId, 'containerId', 'Invalid id.');
    }
    final safeTail = tail.clamp(1, 5000);
    final flags = StringBuffer('--follow --tail $safeTail');
    if (timestamps) flags.write(' --timestamps');
    return _startLogFollow(
      serverId,
      command:
          '${_scopePrefix(scope, sudoPassword)}'
          '${runtime.name} logs $flags $containerId',
      stdin: scope == ContainerScope.root ? sudoPassword : null,
      onChunk: onChunk,
    );
  }

  /// Live-follow every service in a Compose project (`compose logs -f`).
  Future<LogFollowHandle> followComposeProjectLogs(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String projectName,
    required String directory,
    required void Function(String chunk) onChunk,
    int tail = 300,
    bool timestamps = false,
    String? sudoPassword,
  }) async {
    if (!_safeProjectName(projectName) || !_safeRemoteDirectory(directory)) {
      throw ArgumentError('Project name or remote directory is invalid.');
    }
    final safeTail = tail.clamp(1, 5000);
    final flags = StringBuffer('--follow --tail $safeTail');
    if (timestamps) flags.write(' --timestamps');
    final composeCmd = '${runtime.name} compose -p $projectName logs $flags';
    return _startLogFollow(
      serverId,
      command: _scopedShell(
        scope,
        sudoPassword,
        'cd $directory && $composeCmd',
      ),
      stdin: scope == ContainerScope.root ? sudoPassword : null,
      onChunk: onChunk,
    );
  }

  /// Opens a long-running log session and streams stdout/stderr as text chunks.
  Future<LogFollowHandle> _startLogFollow(
    int serverId, {
    required String command,
    String? stdin,
    required void Function(String chunk) onChunk,
  }) async {
    final client = clientFor(serverId);
    if (client == null) throw const ServerConnectionRequiredException();
    // No PTY: keep log bytes line-oriented without terminal reflow.
    final session = await client.execute(command);
    var cancelled = false;
    final stdoutSub = utf8.decoder.bind(session.stdout).listen((chunk) {
      if (chunk.isNotEmpty) onChunk(chunk);
    });
    final stderrSub = utf8.decoder.bind(session.stderr).listen((chunk) {
      if (chunk.isNotEmpty) onChunk(chunk);
    });
    if (stdin != null) {
      session.stdin.add(Uint8List.fromList(utf8.encode('$stdin\n')));
      await session.stdin.close();
    }

    final done = () async {
      try {
        await session.done;
      } finally {
        await Future.wait([stdoutSub.cancel(), stderrSub.cancel()]);
      }
    }();

    return LogFollowHandle._(
      done: done,
      cancel: () async {
        if (cancelled) return;
        cancelled = true;
        try {
          session.kill(SSHSignal.TERM);
        } catch (_) {}
        try {
          session.close();
        } catch (_) {}
        try {
          await done;
        } catch (_) {}
      },
    );
  }

  /// Joins CLI stdout and stderr without dropping either stream.
  String _mergeContainerLogStreams(String stdout, String stderr) {
    final out = stdout;
    final err = stderr;
    if (out.isEmpty) return err;
    if (err.isEmpty) return out;
    if (out.endsWith('\n') || out.endsWith('\r')) return '$out$err';
    return '$out\n$err';
  }

  Future<void> removeContainer(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String containerId,
    bool force = false,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeContainerRef(containerId)) {
      throw ArgumentError.value(containerId, 'containerId', 'Invalid id.');
    }
    final command =
        '${_scopePrefix(scope, sudoPassword)}'
        '${runtime.name} rm ${force ? '-f ' : ''}$containerId';
    await withClient(serverId, (client) async {
      onOutput?.call(
        '\$ ${runtime.name} rm ${force ? '-f ' : ''}$containerId\n',
      );
      final result = await _executeStreaming(
        client,
        command,
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  ContainerInspectDetail _parseContainerInspect(
    Map<String, dynamic> json, {
    required String rawJson,
  }) => ContainerInspectDetail.fromInspectJson(json, rawJson: rawJson);

  /// Runs a compose project action with optional live [onOutput] streaming
  /// (same pattern as [startRawContainer] / [deployComposeProject]).
  Future<void> runComposeProjectAction(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    required String projectName,
    required String directory,
    required ComposeProjectAction action,
    String? sudoPassword,
    void Function(String chunk)? onOutput,
  }) async {
    if (!_safeProjectName(projectName) || !_safeRemoteDirectory(directory)) {
      throw ArgumentError('Project name or remote directory is invalid.');
    }
    // Force ANSI + a real TTY so pull/up progress bars and colors stream live.
    final composeCmd =
        'COMPOSE_ANSI=always ${runtime.name} compose --ansi always '
        '-p $projectName ${action.composeArgs}';
    final displayCmd =
        '${runtime.name} compose -p $projectName ${action.composeArgs}';
    await withClient(serverId, (client) async {
      onOutput?.call('\$ $displayCmd  ($directory)\n');
      final result = await _executeStreaming(
        client,
        _scopedShell(scope, sudoPassword, 'cd $directory && $composeCmd'),
        stdin: scope == ContainerScope.root ? sudoPassword : null,
        onOutput: onOutput,
      );
      if (result.exitCode != 0) throw StateError(_commandError(result));
    });
  }

  /// One-shot resource sample from `docker stats` / `podman stats`.
  ///
  /// When [containerIds] is non-empty, only those containers are sampled.
  /// Stopped IDs are ignored by the runtime and simply omit a row.
  Future<List<ContainerStats>> listContainerStats(
    int serverId, {
    required ContainerRuntime runtime,
    required ContainerScope scope,
    List<String> containerIds = const [],
    String? sudoPassword,
  }) async {
    for (final id in containerIds) {
      if (!RegExp(r'^[A-Za-z0-9][A-Za-z0-9_.-]*$').hasMatch(id)) {
        throw ArgumentError.value(id, 'containerIds', 'Invalid container ID.');
      }
    }
    return withClient(serverId, (client) async {
      final targets = containerIds.isEmpty ? '' : ' ${containerIds.join(' ')}';
      // Go templates are portable across Docker and Podman for these fields.
      final script =
          '${runtime.name} stats --no-stream --format '
          "'{{.ID}}\\t{{.Name}}\\t{{.CPUPerc}}\\t{{.MemUsage}}\\t{{.MemPerc}}"
          "\\t{{.NetIO}}\\t{{.BlockIO}}\\t{{.PIDs}}'$targets";
      final result = await _execute(
        client,
        _scopedShell(scope, sudoPassword, script),
        stdin: scope == ContainerScope.root ? sudoPassword : null,
      );
      if (result.exitCode != 0) {
        // Empty set (no running containers) is not an error for the UI.
        final message = _commandError(result).toLowerCase();
        if (message.contains('no such container') ||
            message.contains('you must provide at least one') ||
            message.contains('no containers') ||
            result.stdout.trim().isEmpty) {
          return const [];
        }
        throw StateError(_commandError(result));
      }
      return result.stdout
          .split('\n')
          .map(_parseContainerStats)
          .whereType<ContainerStats>()
          .toList();
    });
  }

  ContainerStats? _parseContainerStats(String line) {
    final fields = line.split('\t');
    if (fields.length < 8) return null;
    final id = fields[0].trim();
    final name = fields[1].trim();
    if (id.isEmpty || name.isEmpty) return null;
    final memParts = _splitIoPair(fields[3]);
    final netParts = _splitIoPair(fields[5]);
    final blockParts = _splitIoPair(fields[6]);
    return ContainerStats(
      id: id,
      name: name,
      cpuPercent: _parsePercent(fields[2]),
      memUsage: fields[3].trim(),
      memPercent: _parsePercent(fields[4]),
      memUsedBytes: memParts.$1,
      memLimitBytes: memParts.$2,
      netIO: fields[5].trim(),
      netRxBytes: netParts.$1,
      netTxBytes: netParts.$2,
      blockIO: fields[6].trim(),
      blockReadBytes: blockParts.$1,
      blockWriteBytes: blockParts.$2,
      pids: int.tryParse(fields[7].trim()),
    );
  }

  double? _parsePercent(String raw) {
    final cleaned = raw.trim().replaceAll('%', '');
    if (cleaned.isEmpty || cleaned == '--') return null;
    return double.tryParse(cleaned);
  }

  /// Parses Docker/Podman pairs such as `1.2MiB / 2GiB` or `1.1kB / 2.2kB`.
  (int?, int?) _splitIoPair(String raw) {
    final parts = raw.split('/');
    if (parts.length != 2) return (null, null);
    return (_parseHumanSize(parts[0]), _parseHumanSize(parts[1]));
  }

  int? _parseHumanSize(String raw) {
    final match = RegExp(
      r'^\s*([\d.]+)\s*([A-Za-z]+)?\s*$',
    ).firstMatch(raw.trim());
    if (match == null) return null;
    final value = double.tryParse(match.group(1)!);
    if (value == null) return null;
    final unit = (match.group(2) ?? 'B').toLowerCase();
    final multiplier = switch (unit) {
      'b' => 1,
      'kb' || 'k' => 1000,
      'kib' => 1024,
      'mb' || 'm' => 1000 * 1000,
      'mib' => 1024 * 1024,
      'gb' || 'g' => 1000 * 1000 * 1000,
      'gib' => 1024 * 1024 * 1024,
      'tb' || 't' => 1000 * 1000 * 1000 * 1000,
      'tib' => 1024 * 1024 * 1024 * 1024,
      _ => 1,
    };
    return (value * multiplier).round();
  }

  bool _safeProjectName(String value) =>
      RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9_.-]*$').hasMatch(value);

  bool _safePackageName(String value) =>
      RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9+_.:@/-]*$').hasMatch(value);

  String _packageExecutable(PackageManager manager) => switch (manager) {
    PackageManager.apt => 'apt-get',
    PackageManager.dnf => 'dnf',
    PackageManager.yum => 'yum',
    PackageManager.pacman => 'pacman',
    PackageManager.zypper => 'zypper',
    PackageManager.apk => 'apk',
    PackageManager.xbps => 'xbps-install',
    PackageManager.brew => 'brew',
  };

  String _packageOutdatedCommand(PackageManager manager) => switch (manager) {
    PackageManager.apt =>
      "apt list --upgradable 2>/dev/null | sed '1d' | cut -d/ -f1",
    PackageManager.dnf =>
      'dnf -q check-update 2>/dev/null | awk \'NF >= 3 {print \$1}\'',
    PackageManager.yum =>
      'yum -q check-update 2>/dev/null | awk \'NF >= 3 {print \$1}\'',
    PackageManager.pacman => 'pacman -Qu 2>/dev/null | awk \'{print \$1}\'',
    PackageManager.zypper =>
      'zypper --non-interactive list-updates 2>/dev/null | awk \'/^v / {print \$3}\'',
    PackageManager.apk => 'apk version -l "<" 2>/dev/null | cut -d" " -f1',
    PackageManager.xbps =>
      'xbps-install -Mun 2>/dev/null | awk \'{print \$1}\'',
    PackageManager.brew => 'HOMEBREW_NO_AUTO_UPDATE=1 brew outdated --formula',
  };

  String _installedPackageCountCommand(PackageManager manager) =>
      switch (manager) {
        PackageManager.apt => r"dpkg-query -W -f='${binary:Package}\n' | wc -l",
        PackageManager.dnf ||
        PackageManager.yum ||
        PackageManager.zypper => 'rpm -qa | wc -l',
        PackageManager.pacman => 'pacman -Qq | wc -l',
        PackageManager.apk => 'apk info | wc -l',
        PackageManager.xbps => 'xbps-query -l | wc -l',
        PackageManager.brew =>
          'HOMEBREW_NO_AUTO_UPDATE=1 brew list --formula | wc -l',
      };

  String _packageInstallationStatusCommand(
    PackageManager manager,
    Iterable<String> names,
  ) {
    final packages = names
        .where(_safePackageName)
        .map(_shellSingleQuote)
        .join(' ');
    final check = switch (manager) {
      PackageManager.apt =>
        "dpkg-query -W -f='\${db:Status-Status}' \$package 2>/dev/null | grep -qx installed",
      PackageManager.dnf ||
      PackageManager.yum ||
      PackageManager.zypper => 'rpm -q \$package >/dev/null 2>&1',
      PackageManager.pacman => 'pacman -Q \$package >/dev/null 2>&1',
      PackageManager.apk => 'apk info -e \$package >/dev/null 2>&1',
      PackageManager.xbps => 'xbps-query -p pkgver \$package >/dev/null 2>&1',
      PackageManager.brew =>
        'HOMEBREW_NO_AUTO_UPDATE=1 brew list --formula "\$package" '
            '>/dev/null 2>&1',
    };
    return 'for package in $packages; do if $check; then '
        'printf "%s\\t1\\n" "\$package"; else '
        'printf "%s\\t0\\n" "\$package"; fi; done';
  }

  String _packageSearchCommand(PackageManager manager, String query) {
    final pattern = '$query*';
    return switch (manager) {
      PackageManager.apt =>
        "apt-cache search --names-only '^$query' | head -n 80",
      PackageManager.dnf => 'dnf -q search $pattern 2>/dev/null | head -n 80',
      PackageManager.yum => 'yum -q search $pattern 2>/dev/null | head -n 80',
      PackageManager.pacman => 'pacman -Ss ^$query 2>/dev/null | head -n 160',
      PackageManager.zypper =>
        'zypper --non-interactive search $pattern 2>/dev/null | head -n 80',
      PackageManager.apk => 'apk search -v $pattern 2>/dev/null | head -n 80',
      PackageManager.xbps => 'xbps-query -Rs $query 2>/dev/null | head -n 80',
      PackageManager.brew =>
        'HOMEBREW_NO_AUTO_UPDATE=1 brew search --formula '
            '${_shellSingleQuote(pattern)} | head -n 80',
    };
  }

  String _packageActionCommand(
    PackageManager manager,
    PackageAction action,
    String? packageName,
  ) {
    final name = packageName ?? '';
    return switch ((manager, action)) {
      (PackageManager.apt, PackageAction.refresh) => 'apt-get update',
      (PackageManager.apt, PackageAction.upgrade) =>
        'env DEBIAN_FRONTEND=noninteractive apt-get -y upgrade',
      (PackageManager.apt, PackageAction.install) =>
        'env DEBIAN_FRONTEND=noninteractive apt-get -y install $name',
      (PackageManager.apt, PackageAction.remove) =>
        'env DEBIAN_FRONTEND=noninteractive apt-get -y remove $name',
      (PackageManager.dnf, PackageAction.refresh) ||
      (
        PackageManager.yum,
        PackageAction.refresh,
      ) => '${_packageExecutable(manager)} makecache',
      (PackageManager.dnf, PackageAction.upgrade) ||
      (
        PackageManager.yum,
        PackageAction.upgrade,
      ) => '${_packageExecutable(manager)} -y upgrade',
      (PackageManager.dnf, PackageAction.install) ||
      (
        PackageManager.yum,
        PackageAction.install,
      ) => '${_packageExecutable(manager)} -y install $name',
      (PackageManager.dnf, PackageAction.remove) ||
      (
        PackageManager.yum,
        PackageAction.remove,
      ) => '${_packageExecutable(manager)} -y remove $name',
      (PackageManager.pacman, PackageAction.refresh) => 'pacman -Sy',
      (PackageManager.pacman, PackageAction.upgrade) =>
        'pacman --noconfirm -Syu',
      (PackageManager.pacman, PackageAction.install) =>
        'pacman --noconfirm -S $name',
      (PackageManager.pacman, PackageAction.remove) =>
        'pacman --noconfirm -R $name',
      (PackageManager.zypper, PackageAction.refresh) =>
        'zypper --non-interactive refresh',
      (PackageManager.zypper, PackageAction.upgrade) =>
        'zypper --non-interactive update',
      (PackageManager.zypper, PackageAction.install) =>
        'zypper --non-interactive install $name',
      (PackageManager.zypper, PackageAction.remove) =>
        'zypper --non-interactive remove $name',
      (PackageManager.apk, PackageAction.refresh) => 'apk update',
      (PackageManager.apk, PackageAction.upgrade) => 'apk upgrade',
      (PackageManager.apk, PackageAction.install) => 'apk add $name',
      (PackageManager.apk, PackageAction.remove) => 'apk del $name',
      (PackageManager.xbps, PackageAction.refresh) => 'xbps-install -S',
      (PackageManager.xbps, PackageAction.upgrade) => 'xbps-install -yu',
      (PackageManager.xbps, PackageAction.install) => 'xbps-install -y $name',
      (PackageManager.xbps, PackageAction.remove) => 'xbps-remove -y $name',
      (PackageManager.brew, PackageAction.refresh) => 'brew update',
      (PackageManager.brew, PackageAction.upgrade) =>
        'HOMEBREW_NO_AUTO_UPDATE=1 brew upgrade',
      (PackageManager.brew, PackageAction.install) =>
        'HOMEBREW_NO_AUTO_UPDATE=1 brew install $name',
      (PackageManager.brew, PackageAction.remove) =>
        'HOMEBREW_NO_AUTO_UPDATE=1 brew uninstall $name',
    };
  }

  List<String> _parsePackageNames(String output) => output
      .split('\n')
      .map((line) => line.trim().split(RegExp(r'\s+')).firstOrNull ?? '')
      .where((name) => _safePackageName(name))
      .toSet()
      .take(80)
      .toList();

  List<PackageSearchResult> _parsePackageSearch(String output) => output
      .split('\n')
      .map((line) => line.trim())
      .where((line) => line.isNotEmpty && !line.startsWith('Last metadata'))
      .map((line) {
        final fields = line.split(RegExp(r'\s+'));
        final name = fields.first.split('/').first;
        return PackageSearchResult(
          name: name,
          version: fields.length > 1 ? fields[1] : null,
          description: fields.length > 2 ? fields.skip(2).join(' ') : null,
        );
      })
      .where((result) => _safePackageName(result.name))
      .take(80)
      .toList();

  Set<String> _parseInstalledPackageNames(String output) => output
      .split('\n')
      .map((line) => line.split('\t'))
      .where((fields) => fields.length == 2 && fields[1].trim() == '1')
      .map((fields) => fields.first.trim())
      .where(_safePackageName)
      .toSet();

  bool _safeRemoteDirectory(String value) =>
      RegExp(r'^/[a-zA-Z0-9_./-]+$').hasMatch(value) && !value.contains('..');

  String _scopedShell(
    ContainerScope scope,
    String? sudoPassword,
    String script,
  ) {
    final encoded = base64.encode(utf8.encode(script));
    final shell = 'echo $encoded | base64 -d | sh';
    return switch (scope) {
      ContainerScope.user => shell,
      ContainerScope.root =>
        '${_scopePrefix(scope, sudoPassword)}sh -c "$shell"',
    };
  }

  String _scopePrefix(ContainerScope scope, String? sudoPassword) =>
      switch (scope) {
        ContainerScope.user => '',
        ContainerScope.root =>
          sudoPassword == null ? 'sudo -n ' : 'sudo -S -p "" ',
      };

  String _commandError(_CommandResult result) {
    final message = result.stderr.trim().isNotEmpty
        ? result.stderr.trim()
        : result.stdout.trim();
    return message.isEmpty
        ? 'The command exited with code ${result.exitCode}.'
        : message;
  }

  Future<void> _refreshStats(SSHClient client, SshSessionInfo state) async {
    try {
      final stats = await _metricsCollector.collect(client);
      if (stats != null && identical(_sessions[state.serverId], client)) {
        _set((_states[state.serverId] ?? state).copyWith(stats: stats));
      }
    } catch (_) {
      // Statistics are optional and can be unavailable on restricted hosts.
    }
  }

  Future<void> _refreshSystemInfo(
    SSHClient client,
    SshSessionInfo state,
  ) async {
    try {
      final windowsResult = await _execute(client, _windowsSystemInfoCommand());
      if (windowsResult.exitCode == 0 &&
          windowsResult.stdout.contains('--WINDOWS--')) {
        final values = windowsResult.stdout
            .split('\n')
            .where((line) => line.isNotEmpty && line != '--WINDOWS--')
            .toList();
        if (values.isNotEmpty && identical(_sessions[state.serverId], client)) {
          _set(
            (_states[state.serverId] ?? state).copyWith(
              systemInfo: ServerSystemInfo(
                distribution: values.first,
                kernel: values.length > 1 ? values[1] : null,
              ),
            ),
          );
        }
        return;
      }
      final session = await client.execute(r"""sh -c '
if command -v sw_vers >/dev/null 2>&1; then
  printf "%s %s\n" "$(sw_vers -productName)" "$(sw_vers -productVersion)"
elif [ -r /etc/os-release ]; then
  . /etc/os-release
  printf "%s\n" "$PRETTY_NAME"
else
  uname -s
fi
uname -r
'""");
      final output = await utf8.decoder.bind(session.stdout).join();
      await session.done;
      final values = output.trim().split('\n');
      if (values.isNotEmpty && identical(_sessions[state.serverId], client)) {
        _set(
          (_states[state.serverId] ?? state).copyWith(
            systemInfo: ServerSystemInfo(
              distribution: values.firstOrNull,
              kernel: values.length > 1 ? values[1] : null,
            ),
          ),
        );
      }
    } catch (_) {
      // System information is optional on restricted or non-POSIX hosts.
    }
  }

  Future<void> connect(
    Server server,
    ServerCredential credential,
    HostKeyApproval approve, {
    String? knownHostKeyFingerprint,
    ServerProxy? proxy,
    AuthChallengeApproval? approveAuth,
  }) async {
    await disconnect(server.id);
    _set(
      SshSessionInfo(
        serverId: server.id,
        serverName: server.name,
        connectedAt: DateTime.now(),
        status: SessionStatus.connecting,
      ),
    );
    String? serverAuthMethods;
    var answeredChallenge = false;
    try {
      final client = await _createClient(
        server,
        credential,
        approve,
        knownHostKeyFingerprint: knownHostKeyFingerprint,
        onAuthMethods: (methods) => serverAuthMethods = methods,
        approveAuth: approveAuth == null
            ? null
            : (challenge) async {
                final answers = await approveAuth(challenge);
                if (answers != null) answeredChallenge = true;
                return answers;
              },
        proxy: proxy,
      );
      _sessions[server.id] = client;
      _sessionJumpHosts[server.id] = server.jumpHostServerId;
      _set(_states[server.id]!.copyWith(status: SessionStatus.connected));
      onConnected?.call(server);
      // Listen before issuing probes: a transport can fail while the first
      // command is being opened, and [SSHClient.done] completes with that
      // transport error.
      unawaited(
        client.done.then<void>(
          (_) => _handleClientClosed(server, client),
          onError: (Object error, StackTrace _) {
            _handleClientClosed(server, client, error: error);
          },
        ),
      );
      unawaited(
        _refreshNetworkLatency(server, _states[server.id]!).catchError((_) {}),
      );
      unawaited(_refreshConnectionDetails(server, client));
    } catch (error) {
      final message = error is SSHAuthFailError
          ? _authFailureMessage(
              credential,
              answeredChallenge: answeredChallenge,
              serverAuthMethods: serverAuthMethods,
            )
          : error.toString();
      _set(
        _states[server.id]!.copyWith(
          status: SessionStatus.failed,
          error: message,
        ),
      );
      rethrow;
    }
  }

  void _handleClientClosed(Server server, SSHClient client, {Object? error}) {
    if (!identical(_sessions[server.id], client)) return;
    maidCafeLog(
      'SSH transport for "${server.name}" (id=${server.id}) closed'
      '${error == null ? ' by the peer' : ''}; '
      'portForwards=${_portForwards.values.where((f) => f.info.serverId == server.id).length} '
      'terminals=${_terminals.values.where((t) => t.serverId == server.id).length}',
      error: error,
    );
    _sessions.remove(server.id);
    _sessionJumpHosts.remove(server.id);
    unawaited(_closeDependentSessions(server.id));
    unawaited(_closeTerminalsForJumpHost(server.id));
    unawaited(_stopPortForwardsFor(server.id));
    final state = _states[server.id];
    if (state != null && state.status == SessionStatus.connected) {
      _set(
        state.copyWith(
          status: SessionStatus.closed,
          error: error == null ? 'SSH connection closed.' : error.toString(),
        ),
      );
    }
  }

  Future<void> _refreshConnectionDetails(
    Server server,
    SSHClient client,
  ) async {
    final state = _states[server.id];
    if (!identical(_sessions[server.id], client) || state == null) return;
    if (!_metricsEnabled()) return;
    if (collectsStatsOverSsh(server)) {
      await _refreshStats(client, state);
    }
    if (server.collectSystemInfo) {
      await _refreshSystemInfo(client, _states[server.id] ?? state);
    }
  }

  Future<void> disconnect(int serverId) async {
    maidCafeLog(
      'disconnect($serverId) requested — every session on it closes, '
      'including its port forwards and terminals',
    );
    await _closeDependentSessions(serverId);
    await _stopPortForwardsFor(serverId);
    await _closeTerminalsForJumpHost(serverId);
    final client = _sessions.remove(serverId);
    _sessionJumpHosts.remove(serverId);
    client?.close();
    final state = _states[serverId];
    if (state != null) _set(state.copyWith(status: SessionStatus.closed));
  }

  void _set(SshSessionInfo value) {
    _states[value.serverId] = value;
    _controller.add(current);
  }

  Future<void> dispose() async {
    for (final terminalId in _terminals.keys.toList()) {
      await closeTerminal(terminalId);
    }
    // A tmux client is its own shell on its own client, so the terminal loop
    // above never reaches it. Closing the manager has to take these too, or a
    // tmux client keeps a shell open on the host after the app is done with it.
    for (final sessionId in _tmuxSessions.keys.toList()) {
      await _closeTmuxSession(sessionId);
    }
    for (final serverId in _sessions.keys.toList()) {
      await disconnect(serverId);
    }
    for (final id in _portForwards.keys.toList()) {
      await _stopPortForward(id, allowManaged: true);
    }
    await _controller.close();
    await _portForwardController.close();
  }

  Future<void> _closeDependentSessions(int serverId) async {
    final dependentIds = _sessionJumpHosts.entries
        .where((entry) => entry.value == serverId)
        .map((entry) => entry.key)
        .toList();
    for (final dependentId in dependentIds) {
      await disconnect(dependentId);
    }
  }

  Future<void> _stopPortForwardsFor(int serverId) async {
    final ids = _portForwards.entries
        .where((entry) => entry.value.info.serverId == serverId)
        .map((entry) => entry.key)
        .toList();
    for (final id in ids) {
      await _stopPortForward(id, allowManaged: true);
    }
  }

  Future<void> _closeTerminalsForJumpHost(int serverId) async {
    final terminalIds = _terminals.entries
        .where((entry) => entry.value.jumpHostServerId == serverId)
        .map((entry) => entry.key)
        .toList();
    for (final terminalId in terminalIds) {
      await closeTerminal(terminalId);
    }
  }

  ServerProcess? _parseProcess(String line) {
    final fields = line.trim().split(RegExp(r'\s+'));
    if (fields.length < 6) return null;
    final pid = int.tryParse(fields[0]);
    final cpuPercent = double.tryParse(fields[2]);
    final memoryPercent = double.tryParse(fields[3]);
    final rssKb = int.tryParse(fields[4]);
    if (pid == null ||
        cpuPercent == null ||
        memoryPercent == null ||
        rssKb == null) {
      return null;
    }
    return ServerProcess(
      pid: pid,
      user: fields[1],
      cpuPercent: cpuPercent,
      memoryPercent: memoryPercent,
      rssKb: rssKb,
      command: fields.sublist(5).join(' '),
    );
  }

  Future<SSHClient> _createClient(
    Server server,
    ServerCredential credential,
    HostKeyApproval approve, {
    String? knownHostKeyFingerprint,
    void Function(String? methods)? onAuthMethods,
    AuthChallengeApproval? approveAuth,
    ServerProxy? proxy,
  }) async {
    final connect = _connect;
    if (connect != null) {
      return connect(
        server,
        credential,
        approve,
        knownHostKeyFingerprint: knownHostKeyFingerprint,
        onAuthMethods: onAuthMethods,
        approveAuth: approveAuth,
        proxy: proxy,
      );
    }
    final identities = switch (credential.type) {
      CredentialType.privateKey => SSHKeyPair.fromPem(
        credential.privateKey!,
        credential.keyPassphrase,
      ),
      CredentialType.sshAgent => [
        await SshAgentClient().identityFor(
          base64Decode(credential.agentPublicKey!),
        ),
      ],
      CredentialType.password || CredentialType.none => null,
    };
    late final SSHSocket rawSocket;
    if (server.jumpHostServerId != null) {
      rawSocket = await _socketThroughJumpHost(server);
    } else if (tailscaleSupported && isTailnetAddress(server.host)) {
      try {
        rawSocket = await TailscaleSshSocket.connect(server.host, server.port);
      } on TailscaleConnectException {
        // A tailnet IP may belong to the host's own Tailscale daemon. If the
        // embedded node is logged out or unavailable, let the OS route it.
        rawSocket = await _LowLatencySshSocket.connect(
          server.host,
          server.port,
          proxy: proxy,
        );
      }
    } else {
      rawSocket = await _LowLatencySshSocket.connect(
        server.host,
        server.port,
        proxy: proxy,
      );
    }
    final socket = _SafeSshSocket(rawSocket);
    final client = SSHClient(
      socket,
      username: server.username,
      identities: identities,
      onPasswordRequest: credential.type == CredentialType.password
          ? () => credential.password
          : null,
      // Keyboard-interactive also covers servers that never accept the
      // `password` method, and hosts that require a second factor. Enabling it
      // without an interactive approver would only re-send the stored
      // password, so the handler stays null unless one is available.
      onUserInfoRequest:
          credential.type != CredentialType.none &&
              (credential.type == CredentialType.password ||
                  approveAuth != null)
          ? (request) =>
                _answerAuthChallenge(server, credential, request, approveAuth)
          : null,
      onVerifyHostKey: (algorithm, fingerprint) {
        final presented =
            'SHA256:${base64Encode(fingerprint).replaceAll('=', '')}';
        if (knownHostKeyFingerprint == presented) return true;
        return approve(
          HostKeyPrompt(
            algorithm: algorithm,
            fingerprint: presented,
            replacesExisting: knownHostKeyFingerprint != null,
          ),
        );
      },
      printTrace: (message) {
        final match = RegExp(
          r'SSH_Message_Userauth_Failure\(methodsLeft: \[(.*?)\]',
        ).firstMatch(message ?? '');
        if (match != null) onAuthMethods?.call(match.group(1));
      },
      handshakeTimeout: const Duration(seconds: 15),
      // The auth budget covers the whole exchange, including every challenge
      // round. Interactive prompts wait on the user, so they get a generous
      // bound instead of the 15 seconds used for unattended connections.
      authTimeout: approveAuth == null
          ? const Duration(seconds: 15)
          : const Duration(minutes: 5),
      ident: "MaidKit",
    );
    await client.authenticated;
    return client;
  }

  /// Answers one keyboard-interactive challenge.
  ///
  /// Prompts recognized as the account password are filled silently, which
  /// keeps password-only keyboard-interactive hosts free of a dialog. Any
  /// other prompt — a verification code, a token, or a bastion menu — is
  /// handed to [approveAuth]. Without an approver the stored password is
  /// re-sent for every prompt, matching the behavior unattended connections
  /// had before interactive challenges were supported.
  Future<List<String>?> _answerAuthChallenge(
    Server server,
    ServerCredential credential,
    SSHUserInfoRequest request,
    AuthChallengeApproval? approveAuth,
  ) async {
    // A challenge without prompts is a server-side notice; acknowledging it
    // with an empty response is the only valid reply.
    if (request.prompts.isEmpty) return const [];

    final prompts = [for (final prompt in request.prompts) prompt.promptText];
    final detected = detectedAuthAnswers(prompts, credential.password);
    if (detected.every((answer) => answer != null)) {
      return [for (final answer in detected) answer!];
    }

    if (approveAuth == null) {
      final password = credential.password;
      if (password == null || password.isEmpty) return null;
      return List<String>.filled(request.prompts.length, password);
    }

    return approveAuth(
      AuthChallenge(
        serverName: server.name,
        name: request.name,
        instruction: request.instruction,
        prompts: [
          for (var index = 0; index < request.prompts.length; index++)
            AuthChallengePrompt(
              text: request.prompts[index].promptText,
              obscure: !request.prompts[index].echo,
              initialValue: detected[index],
            ),
        ],
      ),
    );
  }

  /// Describes an [SSHAuthFailError] with the factor that was rejected and the
  /// methods the server still advertises, when the trace captured them.
  String _authFailureMessage(
    ServerCredential credential, {
    required bool answeredChallenge,
    required String? serverAuthMethods,
  }) {
    final rejected = switch ((answeredChallenge, credential.type)) {
      (true, _) => 'The server rejected the submitted authentication response.',
      (false, CredentialType.password) =>
        'The server rejected the supplied password.',
      (false, CredentialType.privateKey) =>
        'The server rejected the supplied private key.',
      (false, CredentialType.sshAgent) =>
        'The server rejected the SSH agent key.',
      (false, CredentialType.none) =>
        'This server has no saved credential. Add one in the server settings.',
    };
    return serverAuthMethods == null || serverAuthMethods.isEmpty
        ? rejected
        : '$rejected It advertises: $serverAuthMethods.';
  }

  Future<SSHSocket> _socketThroughJumpHost(Server server) async {
    final jumpHostServerId = server.jumpHostServerId!;
    final jumpClient = clientFor(jumpHostServerId);
    if (jumpClient == null) {
      throw JumpHostConnectionRequiredException(jumpHostServerId);
    }
    return jumpClient.forwardLocal(server.host, server.port);
  }
}

/// Prevents dartssh2's asynchronous channel uploader from throwing after the
/// underlying socket has already completed. The transport closure is still
/// reported through [SSHClient.done]; closed writes are deliberately dropped.
class _SafeSshSocket implements SSHSocket {
  _SafeSshSocket(this._delegate) {
    unawaited(
      _delegate.done.then<void>(
        (_) => _closed = true,
        onError: (_, _) => _closed = true,
      ),
    );
  }

  final SSHSocket _delegate;
  var _closed = false;
  late final StreamSink<List<int>> _safeSink = _SafeSshSink(
    _delegate.sink,
    () => _closed,
    () => _closed = true,
  );

  @override
  Stream<Uint8List> get stream => _delegate.stream;
  @override
  StreamSink<List<int>> get sink => _safeSink;

  @override
  Future<void> get done => _delegate.done;

  @override
  Future<void> close() => _delegate.close();

  @override
  void destroy() => _delegate.destroy();

  @override
  Future<void> flush() => _delegate.flush();

  @override
  String toString() => _delegate.toString();
}

class _SafeSshSink implements StreamSink<List<int>> {
  _SafeSshSink(this._delegate, this._isClosed, this._markClosed);

  final StreamSink<List<int>> _delegate;
  final bool Function() _isClosed;
  final void Function() _markClosed;

  @override
  void add(List<int> data) {
    if (_isClosed()) return;
    try {
      _delegate.add(data);
    } on StateError catch (error) {
      if (!error.toString().contains('StreamSink is bound to a stream')) {
        rethrow;
      }
      _markClosed();
    }
  }

  @override
  void addError(Object error, [StackTrace? stackTrace]) {
    if (_isClosed()) return;
    _delegate.addError(error, stackTrace);
  }

  @override
  Future<void> close() => _delegate.close();

  @override
  Future<void> get done => _delegate.done;

  @override
  Future<void> addStream(Stream<List<int>> stream) =>
      _delegate.addStream(stream);
}

/// An SSH socket with Nagle's algorithm disabled.
///
/// Interactive terminals commonly send one small packet for each key press.
/// Waiting for an acknowledgement before transmitting a subsequent packet can
/// turn normal network round-trip time into very noticeable typing lag.
class _LowLatencySshSocket implements SSHSocket {
  _LowLatencySshSocket._(this._socket);

  final Socket _socket;

  static Future<SSHSocket> connect(
    String host,
    int port, {
    ServerProxy? proxy,
  }) async {
    if (proxy == null || proxy.type == ServerProxyType.none) {
      final socket = await Socket.connect(host, port);
      socket.setOption(SocketOption.tcpNoDelay, true);
      return _LowLatencySshSocket._(socket);
    }
    return connectThroughProxy(proxy, host, port);
  }

  @override
  Stream<Uint8List> get stream => _socket;

  @override
  StreamSink<List<int>> get sink => _socket;

  @override
  Future<void> get done => _socket.done;

  @override
  Future<void> close() => _socket.close();

  @override
  void destroy() => _socket.destroy();

  @override
  Future<void> flush() => _socket.flush();

  @override
  String toString() => _socket.toString();
}

class TerminalSessionHandle {
  const TerminalSessionHandle({
    required this.id,
    required this.adapter,
    required this.done,
  });

  final String id;
  final TerminalSessionAdapter adapter;
  final Future<void> done;
}

/// One live tmux control-mode shell channel.
class _TmuxConnection {
  _TmuxConnection({
    required this.client,
    required this.shell,
    required this.control,
    required this.doneCompleter,
  });

  SSHClient client;
  SSHSession shell;
  TmuxControlClient control;
  final Completer<void> doneCompleter;
}

class _TerminalConnection {
  _TerminalConnection({
    required this.serverId,
    required this.jumpHostServerId,
    required this.reconnect,
    required this.doneCompleter,
    required this.client,
    required this.shell,
    required this.binding,
  });

  final int serverId;
  final int? jumpHostServerId;

  /// Everything needed to dial the same host again after an unexpected
  /// disconnect.
  final _TerminalReconnect reconnect;

  /// Completed when the terminal is truly done — a normal shell exit at any
  /// point in its reconnect history, or an explicit close. Never completed by
  /// an unexpected disconnect, so the pane survives to reconnect.
  final Completer<void> doneCompleter;

  SSHClient client;
  SSHSession shell;
  TerminalSessionBinding binding;

  /// True while the transport dropped and the pane waits for `reconnect`.
  bool disconnected = false;

  /// True while a reconnect attempt is in flight, suppressing re-entry.
  bool reconnecting = false;

  /// Offline input watcher looking for the `reconnect` command.
  StreamSubscription<Uint8List>? reconnectInput;
}

/// The connection parameters [openTerminal] received, retained so a
/// disconnected terminal can dial the same host again without re-prompting for
/// its credential.
class _TerminalReconnect {
  const _TerminalReconnect({
    required this.server,
    required this.credential,
    required this.approve,
    required this.knownHostKeyFingerprint,
    required this.proxy,
    required this.approveAuth,
    required this.initialDirectory,
    required this.environment,
  });

  final Server server;
  final ServerCredential credential;
  final HostKeyApproval approve;
  final String? knownHostKeyFingerprint;
  final ServerProxy? proxy;
  final AuthChallengeApproval? approveAuth;
  final String? initialDirectory;
  final Map<String, String> environment;
}

/// Handle for a live `logs -f` stream. Call [cancel] to stop the remote process.
class LogFollowHandle {
  LogFollowHandle._({required this.done, required this._cancel});

  /// Completes when the remote log process exits or is cancelled.
  final Future<void> done;
  final Future<void> Function() _cancel;
  var _cancelled = false;

  bool get isCancelled => _cancelled;

  Future<void> cancel() async {
    if (_cancelled) return;
    _cancelled = true;
    await _cancel();
  }
}

class _PortForwardingConnection {
  _PortForwardingConnection.local(this.info, this.localListener)
    : remoteForward = null;

  _PortForwardingConnection.remote(this.info, this.remoteForward)
    : localListener = null;

  final ActivePortForward info;
  final ServerSocket? localListener;
  final SSHRemoteForward? remoteForward;
  StreamSubscription<Object?>? subscription;

  Future<void> close() async {
    await subscription?.cancel();
    await localListener?.close();
    remoteForward?.close();
  }
}

class _CommandResult {
  const _CommandResult({
    required this.stdout,
    required this.stderr,
    required this.exitCode,
  });

  final String stdout;
  final String stderr;
  final int exitCode;
}

/// Bridges [SshConnectionManager] command execution to [WebServerRemote].
class _SshWebServerRemote implements WebServerRemote {
  _SshWebServerRemote({required this.execute, required this.quoteFn});

  final Future<WebServerCommandResult> Function(
    String command, {
    bool privileged,
    String? stdinPayload,
  })
  execute;
  final String Function(String value) quoteFn;

  @override
  Future<WebServerCommandResult> run(
    String command, {
    bool privileged = false,
    String? stdinPayload,
  }) => execute(command, privileged: privileged, stdinPayload: stdinPayload);

  @override
  String quote(String value) => quoteFn(value);
}

String _windowsActivityCommand() => encodePowerShellCommand(r'''
$ErrorActionPreference = 'Stop'
$os = Get-CimInstance Win32_OperatingSystem
$processors = @(Get-CimInstance Win32_Processor)
$cpuCount = [int](($processors | Measure-Object NumberOfLogicalProcessors -Sum).Sum)
$loadPercent = [double](($processors | Measure-Object LoadPercentage -Average).Average)
$load = if ($cpuCount -gt 0) { $loadPercent * $cpuCount / 100 } else { 0 }
$pageFiles = @(Get-CimInstance Win32_PageFileUsage)
$swapTotalKb = [int64](($pageFiles | Measure-Object AllocatedBaseSize -Sum).Sum)
$swapUsedKb = [int64](($pageFiles | Measure-Object CurrentUsage -Sum).Sum)
$disks = @(Get-CimInstance Win32_LogicalDisk | Where-Object { $_.DriveType -eq 3 -or $_.DriveType -eq 4 })
$net = @(Get-NetAdapterStatistics -ErrorAction SilentlyContinue)
$rx = [int64](($net | Measure-Object ReceivedBytes -Sum).Sum)
$tx = [int64](($net | Measure-Object SentBytes -Sum).Sum)
Write-Output '--WINDOWS--'
Write-Output '--CPUUSAGE--'
$loadPercent
Write-Output '--LOAD--'
$load
Write-Output '--CPU--'
$cpuCount
Write-Output '--MEM--'
"MemTotal: $($os.TotalVisibleMemorySize)"
"MemAvailable: $($os.FreePhysicalMemory)"
Write-Output '--SWAP--'
"SwapTotal: $swapTotalKb"
"SwapFree: $([math]::Max(0, $swapTotalKb - $swapUsedKb))"
Write-Output '--DISK--'
foreach ($disk in $disks) {
  "Disk $($disk.DeviceID) $([int64]($disk.Size / 1KB)) $([int64]($disk.FreeSpace / 1KB)) $($disk.VolumeName)"
}
Write-Output '--NET--'
"RxBytes: $rx"
"TxBytes: $tx"
Write-Output '--UPTIME--'
[int64](([DateTime]::UtcNow - $os.LastBootUpTime.ToUniversalTime()).TotalSeconds)
''');

String _windowsProcessCommand(int limit) => encodePowerShellCommand('''
\$ErrorActionPreference = 'Stop'
\$os = Get-CimInstance Win32_OperatingSystem
\$totalMemory = [double]\$os.TotalVisibleMemorySize * 1KB
Write-Output '--WINDOWS--'
Get-Process |
  Sort-Object WorkingSet64 -Descending |
  Select-Object -First $limit |
  ForEach-Object {
    \$memoryPercent = if (\$totalMemory -gt 0) {
      100 * \$_.WorkingSet64 / \$totalMemory
    } else { 0 }
    '{0} {1} 0 {2} {3} {4}' -f \$_.Id, \$env:USERNAME,
      ([math]::Round(\$memoryPercent, 2)),
      ([int64](\$_.WorkingSet64 / 1KB)), \$_.ProcessName
  }
''');

String _windowsSystemInfoCommand() => encodePowerShellCommand(r'''
$ErrorActionPreference = 'Stop'
$os = Get-CimInstance Win32_OperatingSystem
Write-Output '--WINDOWS--'
$os.Caption
$os.Version
''');

/// The bare version out of a web server's `--version` output.
///
/// `caddy version` prints `v2.11.7 h1:yj0Y4…` — the Go module build checksum
/// is build provenance, not a version, and it has no place in a title. Nginx
/// prints `nginx version: nginx/1.24.0`.
String? _webServerVersion(String output) {
  final text = output.trim();
  if (text.isEmpty) return null;
  final match = RegExp(
    r'(?:nginx/|caddy\s+|^v?)(\d+\.\d+(?:\.\d+)?)',
  ).firstMatch(text);
  if (match != null) return match.group(1);
  return text.split(RegExp(r'\s+')).first;
}
