import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/cloud_file_picker.dart';
import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/theme.dart';
import 'auth_challenge_dialog.dart';
import 'maidcafe_connectivity.dart';
import 'maidcafe_debug.dart';
import 'maidcafe_service.dart';
import 'maidcafe_stats.dart';
import 'maidcafe_stream.dart';
import 'maidcafe_terminal_connection_manager.dart';
import 'port_forwarding_models.dart';
import 'remote_file_client_resolver.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'server_repository.dart';
import 'ssh_connection_manager.dart';
import 'terminal_session_adapter.dart';
import 'terminal_tabs_provider.dart';
import 'tmux_control_client.dart';
import 'tmux_sessions.dart';
import 'tmux_sessions_sheet.dart';
import 'tmux_terminal.dart';

/// Ensures the server is connected, then opens the reusable cloud file picker.
///
/// Returns `null` if the user cancels or the connection cannot be established.
Future<List<CloudPickedPath>?> pickRemotePaths(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? title,
  String initialPath = '.',
  CloudFilePickerSelection selection = CloudFilePickerSelection.file,
  bool allowMultiple = false,
}) async {
  final manager = ref.read(connectionManagerProvider);
  if (manager.clientFor(server.id) == null && !kIsWeb) {
    final connected = await connectForStatistics(context, ref, server);
    if (!connected || !context.mounted) return null;
  }
  return showCloudFilePicker(
    context,
    // A browser has no SSH, so the picker browses through the daemon's file
    // API; a native client keeps SFTP and its connect prompt.
    files: () => resolveRemoteFileClient(
      manager: manager,
      registry: ref.read(maidCafeSessionRegistryProvider),
      server: server,
      daemonAllowed: kIsWeb,
    ),
    title: title,
    subtitle: server.name,
    initialPath: initialPath,
    selection: selection,
    allowMultiple: allowMultiple,
  );
}

/// Reads [server]'s statistics from its MaidCafe daemon once and publishes
/// them — the browser's substitute for the SSH session
/// [connectForStatistics] opens, and the same read the scheduler performs on
/// its own cadence.
///
/// The reason for a failure is named rather than left as "this build cannot
/// connect": a host with no daemon address this client can dial, one with no
/// credential stored for it, and a daemon that stayed silent are three
/// different things to fix, and only the last is about the daemon being down.
Future<bool> refreshMaidCafeStatistics(
  BuildContext context,
  WidgetRef ref,
  Server server,
) async {
  if (!ref.read(serverMetricsEnabledProvider)) {
    if (context.mounted) {
      showStyledSnackBar(
        message: 'serversMetricsDisabled'.tr(),
        title: 'serverCannotConnect'.tr(),
        icon: Symbols.visibility_off,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  }
  final collector = ref.read(maidCafeStatsCollectorProvider);
  final blocker = await collector.blockerFor(server);
  if (blocker != null) {
    if (context.mounted) {
      showStyledSnackBar(
        message: switch (blocker) {
          MaidCafeStatsBlocker.routeMissing =>
            'serversMaidCafeStatsNoRoute'.tr(),
          MaidCafeStatsBlocker.credentialMissing =>
            'serversMaidCafeStatsNoCredential'.tr(),
        },
        title: 'serverCannotConnect'.tr(),
        icon: Symbols.link_off,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  }
  final snapshot = await collector.collect(server);
  ref.read(maidCafeStatsProvider.notifier).set(server.id, snapshot);
  if (snapshot != null) return true;
  if (context.mounted) {
    showStyledSnackBar(
      message: 'serversMaidCafeStatsUnreachable'.tr(),
      title: 'serverCannotConnect'.tr(),
      icon: Symbols.link_off,
      accentColor: Theme.of(context).colorScheme.error,
    );
  }
  return false;
}

Future<bool> connectForStatistics(
  BuildContext context,
  WidgetRef ref,
  Server server,
) async {
  // Every SSH-dependent action funnels through here (server rail actions, the
  // command palette, container/project detail pages, the file manager): a
  // browser cannot open a raw socket, so report it once, in one place.
  if (kIsWeb) {
    showStyledSnackBar(
      message: 'serverTerminalUnavailableInBrowser'.tr(),
      title: 'serverCannotConnect'.tr(),
      icon: Symbols.link_off,
      accentColor: Theme.of(context).colorScheme.error,
    );
    return false;
  }
  try {
    final repository = ref.read(serverRepositoryProvider);
    final servers = await repository.all();
    if (!context.mounted) return false;
    await _ensureJumpHostsConnected(
      context,
      ref,
      server,
      servers,
      <int>{},
      approveAuth: approveAuthChallenge,
    );
    if (!context.mounted) return false;
    await _connectSingleServer(
      context,
      ref,
      server,
      approveAuth: approveAuthChallenge,
    );
  } catch (error) {
    if (context.mounted) {
      showStyledSnackBar(
        message: error.toString(),
        title: 'serverCannotConnect'.tr(),
        icon: Symbols.link_off,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  }

  return true;
}

Future<void> _ensureJumpHostsConnected(
  BuildContext context,
  WidgetRef ref,
  Server server,
  List<Server> servers,
  Set<int> visiting, {
  VoidCallback? onHostKeyPrompt,
  AuthChallengeApproval? approveAuth,
}) async {
  if (ref.read(connectionManagerProvider).clientFor(server.id) != null) {
    return;
  }
  final jumpHostServerId = server.jumpHostServerId;
  if (jumpHostServerId == null) return;
  if (!visiting.add(server.id)) {
    throw StateError('Jump-host cycle detected at ${server.name}.');
  }
  final jumpHost = servers
      .where((candidate) => candidate.id == jumpHostServerId)
      .firstOrNull;
  if (jumpHost == null) {
    throw StateError(
      'Jump host $jumpHostServerId for ${server.name} no longer exists.',
    );
  }
  if (jumpHost.connectionType != ServerConnectionType.ssh.name) {
    throw StateError('Jump host ${jumpHost.name} is not an SSH server.');
  }
  await _ensureJumpHostsConnected(
    context,
    ref,
    jumpHost,
    servers,
    visiting,
    onHostKeyPrompt: onHostKeyPrompt,
    approveAuth: approveAuth,
  );
  if (!context.mounted) throw StateError('The connection request was closed.');
  if (ref.read(connectionManagerProvider).clientFor(jumpHost.id) == null) {
    await _connectSingleServer(
      context,
      ref,
      jumpHost,
      onHostKeyPrompt: onHostKeyPrompt,
      approveAuth: approveAuth,
    );
  }
  visiting.remove(server.id);
}

Future<void> _connectSingleServer(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  VoidCallback? onHostKeyPrompt,
  AuthChallengeApproval? approveAuth,
}) async {
  HostKeyPrompt? approvedHostKey;
  final repository = ref.read(serverRepositoryProvider);
  final credential = await repository.credentialFor(server);
  final proxy = await repository.proxyFor(server);
  if (!context.mounted) throw StateError('The connection request was closed.');
  await ref
      .read(connectionManagerProvider)
      .connect(
        server,
        credential,
        (prompt) async {
          onHostKeyPrompt?.call();
          if (!context.mounted) return false;
          final approved = await _approveHostKey(context, prompt);
          if (approved) approvedHostKey = prompt;
          return approved;
        },
        knownHostKeyFingerprint: server.hostKeyFingerprint,
        proxy: proxy,
        approveAuth: approveAuth,
      );
  await repository.markConnected(server.id);
  if (approvedHostKey != null) {
    await repository.rememberHostKey(server.id, approvedHostKey!);
  }
}

Future<bool> shouldReconnectAndRetry(
  BuildContext context,
  Object error,
  Server server,
) {
  if (error is! ServerConnectionRequiredException) {
    return Future.value(false);
  }
  return showMaidKitReconnectAlert(server.name);
}

Future<bool> openTerminalSession(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? initialDirectory,
  List<String>? initialScripts,
  String? paneId,
}) async {
  // SSH needs a raw socket, which a browser cannot open. Only the MaidCafe
  // daemon transport works there, and this is the single funnel every
  // SSH/local-shell entry point goes through. A server that also carries a
  // daemon route (see ServerMaidCafeRoute) is still reachable: the daemon
  // opens one PTY per socket, so every session runs at the same time.
  if (kIsWeb) {
    final daemonRoute = await ref
        .read(serverRepositoryProvider)
        .maidCafeTerminalTargetFor(server);
    if (daemonRoute != null && context.mounted) {
      return openMaidCafeTerminalSession(context, ref, server, paneId: paneId);
    }
    if (context.mounted) {
      showStyledSnackBar(
        message: 'serverTerminalUnavailableInBrowser'.tr(),
        title: 'serverCannotOpenTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  }
  // A tmux terminal is the same transport with a session that outlives it.
  // Its own failure path reports the reason and returns false, so a host that
  // cannot serve one still gets a plain terminal below.
  //
  // Attaching is the slow half: listing the host's sessions, probing for tmux,
  // opening the control client and pulling the layout all happen before a pane
  // exists, and the tab it opens holds an empty pane until then - which reads
  // as a fresh new-tab page, not as a terminal being opened. The spinner says
  // what is actually going on, and it is released before any picker or prompt
  // so those are never hidden behind it.
  if (ref.read(tmuxEnabledProvider)) {
    final loading = showMaidKitLoadingModal(
      context,
      message: 'serverOpeningTerminal'.tr(args: [server.name]),
    );
    var opened = false;
    try {
      opened = await openTmuxTerminal(
        context,
        ref,
        server,
        paneId: paneId,
        initialDirectory: initialDirectory,
        onBeforePrompt: loading.dismiss,
      );
    } finally {
      loading.dismiss();
    }
    if (opened) return true;
    if (!context.mounted) return false;
  }
  HostKeyPrompt? approvedHostKey;
  final loading = showMaidKitLoadingModal(
    context,
    message: 'serverOpeningTerminal'.tr(args: [server.name]),
  );
  try {
    final route = await resolveTerminalRoute(
      context,
      ref,
      server,
      onBeforePrompt: loading.dismiss,
    );
    if (!context.mounted) return false;
    await ref
        .read(terminalTabsProvider.notifier)
        .open(
          server,
          route.credential,
          (prompt) async {
            // A host-key prompt must remain interactive, so release the blocking
            // loading overlay before presenting it.
            loading.dismiss();
            if (!context.mounted) return false;
            final approved = await _approveHostKey(context, prompt);
            if (approved) approvedHostKey = prompt;
            return approved;
          },
          knownHostKeyFingerprint: server.hostKeyFingerprint,
          initialDirectory: initialDirectory,
          initialScripts: initialScripts,
          paneId: paneId,
          proxy: route.proxy,
          approveAuth: (challenge) =>
              approveAuthChallenge(challenge, onBeforePrompt: loading.dismiss),
        );
    if (approvedHostKey != null) {
      await ref
          .read(serverRepositoryProvider)
          .rememberHostKey(server.id, approvedHostKey!);
    }
    return true;
  } catch (error) {
    if (context.mounted) {
      showStyledSnackBar(
        message: error.toString(),
        title: 'serverCannotOpenTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  } finally {
    loading.dismiss();
  }
}

/// The credential and proxy an SSH terminal on [server] dials with.
///
/// Shared by the plain and the tmux open paths, which differ only in what they
/// start once the transport is up. [onBeforePrompt] releases any blocking
/// overlay before an interactive host-key prompt appears.
Future<({ServerCredential credential, ServerProxy? proxy})>
resolveTerminalRoute(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  VoidCallback? onBeforePrompt,
}) async {
  final repository = ref.read(serverRepositoryProvider);
  final servers = await repository.all();
  if (!context.mounted) throw StateError('The connection request was closed.');
  await _ensureJumpHostsConnected(
    context,
    ref,
    server,
    servers,
    <int>{},
    onHostKeyPrompt: onBeforePrompt,
    approveAuth: (challenge) =>
        approveAuthChallenge(challenge, onBeforePrompt: onBeforePrompt),
  );
  if (!context.mounted) throw StateError('The connection request was closed.');
  final credential = await repository.credentialFor(server);
  final proxy = await repository.proxyFor(server);
  return (credential: credential, proxy: proxy);
}

/// The tmux session name a server's terminals attach to by default.
///
/// tmux accepts `[A-Za-z0-9_.-]` and this client bounds the name at 40 bytes,
/// so a server name is folded into that alphabet. A name that folds away
/// entirely falls back to the server id, which is always a valid body.
String defaultTmuxSessionName(Server server) {
  final folded = server.name
      .replaceAll(RegExp(r'[^A-Za-z0-9_-]'), '-')
      .replaceFirst(RegExp(r'^[^A-Za-z0-9]+'), '')
      .replaceFirst(RegExp(r'-+$'), '');
  final body = folded.length > 32 ? folded.substring(0, 32) : folded;
  return body.isEmpty ? 'maidkit-${server.id}' : 'maidkit-$body';
}

/// Picks the tmux session a new terminal opens on [server].
///
/// Returns the session name to use, or null when the user backed out. The
/// session is decided here, once, from a single listing, because every rule
/// below depends on what the host runs:
///
/// * Nothing running: a session is created under the default name, no dialog.
/// * One session or several: the picker offers each of them next to "start a
///   new terminal", so attaching is always a decision the user makes. One row
///   is a confirmation, several are a selection.
/// * A session this client already mounts as a tab is offered too. Picking it
///   switches to that tab instead of adding a second client to one session.
///
/// [onBeforePrompt] releases whatever blocking overlay the caller put up, so a
/// picker is never offered underneath one.
///
/// A listing that fails is not a reason to refuse the terminal: the bare
/// default name is used and the open proceeds as it always has.
Future<String?> _resolveTmuxSessionName(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  VoidCallback? onBeforePrompt,
}) async {
  final defaultName = defaultTmuxSessionName(server);
  final TmuxSessionListing listing;
  try {
    listing = await listTmuxSessionsFor(ref, server);
  } catch (_) {
    return defaultName;
  }
  if (!context.mounted) return null;
  if (!listing.tmuxInstalled) return defaultName;
  final openSessions = ref
      .read(terminalTabsProvider.notifier)
      .tmuxSessionNamesFor(server.id);
  final candidates = tmuxSessionCandidateNames(
    listing.sessions,
    openSessions: openSessions,
  );
  // A new terminal must not land in a session that already exists - that is
  // what the other rows attach to - and it must not join a live client either,
  // so every candidate name is taken. The name is what the picker's own
  // "start a new terminal" row prints.
  final fresh = nextTmuxSessionName(
    base: defaultName,
    existing: listing.sessions,
    inUse: {...openSessions, ...candidates},
  );
  if (candidates.isEmpty) return fresh;
  onBeforePrompt?.call();
  if (!context.mounted) return null;
  final chosen = await showTmuxAttachPicker(
    context,
    server,
    newSessionName: fresh,
    sessions: listing.sessions,
    openSessions: openSessions,
  );
  if (chosen == null) return null;
  if (chosen.isNotEmpty) return chosen;
  return fresh;
}

/// Whether a tmux terminal on [server] should attach through its MaidCafe
/// daemon rather than over SSH.
///
/// The server's own transport decides, exactly as its plain terminal does:
/// only a daemon server, a build with no raw sockets, or a caller that already
/// picked the daemon ([preferDaemon]) goes that way. Merely *having* a stored
/// daemon endpoint is not a reason: an SSH server keeps one so a browser can
/// still reach it, and dialing it from a native client would aim at the
/// loopback port its SSH forward owns, not at the daemon.
bool shouldOpenTmuxViaDaemon(
  Server server, {
  required bool preferDaemon,
  bool browserBuild = kIsWeb,
}) =>
    preferDaemon ||
    browserBuild ||
    server.connectionType == ServerConnectionType.maidcafe.name;

/// Opens [server]'s terminal as a tmux client, returning false when the host
/// cannot serve one.
///
/// Which transport carries the client is [shouldOpenTmuxViaDaemon]'s answer.
/// [preferDaemon] and [relay] let a caller that has already chosen the daemon
/// route (the context menu's *Open via MaidCafe* entries) say so.
///
/// The caller falls back to a plain terminal on false: a host without tmux, or
/// a control-mode handshake tmux refuses, must never cost the user their
/// terminal. A refusal is reported, so the fallback is not silent.
Future<bool> openTmuxTerminal(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? paneId,
  String? sessionName,
  String? initialDirectory,
  VoidCallback? onBeforePrompt,
  bool preferDaemon = false,
  bool? relay,
  String? relayDaemonId,
}) async {
  if (server.connectionType == ServerConnectionType.serial.name) return false;
  var name = sessionName ?? defaultTmuxSessionName(server);
  try {
    final viaDaemon = shouldOpenTmuxViaDaemon(
      server,
      preferDaemon: preferDaemon,
    );
    if (viaDaemon) {
      // Resolving through [resolveMaidCafeTerminal] is what opens the SSH
      // forward a loopback endpoint needs; the target alone is a dead port.
      final resolution = await resolveMaidCafeTerminal(
        ref,
        server,
        relay: relay,
        relayDaemonId: relayDaemonId,
      );
      final resolved = resolution.target;
      if (resolved == null) return false;
      if (sessionName == null) {
        if (!context.mounted) return false;
        final choice = await _resolveTmuxSessionName(
          context,
          ref,
          server,
          onBeforePrompt: onBeforePrompt,
        );
        if (!context.mounted) return false;
        if (choice == null) return false;
        name = choice;
        // Picking a session this client already shows switches to that tab:
        // a second client would share its pane size and scrollback.
        if (ref
            .read(terminalTabsProvider.notifier)
            .focusLiveTmuxSession(server.id, name)) {
          return true;
        }
      }
      final control = await ref
          .read(maidCafeTerminalConnectionManagerProvider)
          .openTmuxControl(server, resolved, sessionName: name);
      var closed = false;
      await ref
          .read(terminalTabsProvider.notifier)
          .openTmux(
            server,
            sessionName: name,
            control: control.control,
            transport: maidCafeTerminalTransport(resolved),
            closeTransport: () async {
              if (closed) return;
              closed = true;
              await control.close();
              await resolution.stop?.call();
            },
            paneId: paneId,
          );
      return true;
    }
    if (!context.mounted) return false;
    final route = await resolveTerminalRoute(
      context,
      ref,
      server,
      onBeforePrompt: onBeforePrompt,
    );
    if (!context.mounted) return false;
    final manager = ref.read(connectionManagerProvider);
    // A tmux client rides the server's SSH session, so it needs one. Opening it
    // here is the same work the plain path would do next; skipping it would
    // silently drop tmux for every server that is not connected yet.
    if (manager.clientFor(server.id) == null) {
      await _connectSingleServer(
        context,
        ref,
        server,
        onHostKeyPrompt: onBeforePrompt,
      );
      if (!context.mounted) return false;
    }
    final tmuxPath =
        manager.tmuxPaths.cached(server.id) ??
        await manager.withClient(server.id, (client) => probeTmuxPath(client));
    manager.tmuxPaths.store(server.id, tmuxPath);
    if (tmuxPath == null) return false;
    if (!context.mounted) return false;
    // The session is decided once, from what the host actually runs: a session
    // the user started is offered first, and a name that is already attached is
    // not reused (see [_resolveTmuxSessionName]).
    if (sessionName == null) {
      final choice = await _resolveTmuxSessionName(
        context,
        ref,
        server,
        onBeforePrompt: onBeforePrompt,
      );
      if (choice == null) return false;
      name = choice;
      if (ref
          .read(terminalTabsProvider.notifier)
          .focusLiveTmuxSession(server.id, name)) {
        return true;
      }
    }
    final session = await manager.openTmuxControl(
      server,
      route.credential,
      (prompt) async {
        if (!context.mounted) return false;
        return _approveHostKey(context, prompt);
      },
      knownHostKeyFingerprint: server.hostKeyFingerprint,
      proxy: route.proxy,
      tmuxPath: tmuxPath,
      sessionName: name,
      initialDirectory: initialDirectory,
      environment: decodeEnvironmentMap(server.environment),
      enableMouse: ref.read(tmuxMouseEnabledProvider),
    );
    await ref
        .read(terminalTabsProvider.notifier)
        .openTmux(
          server,
          sessionName: name,
          control: session.control,
          transport: TerminalTransport.tmux,
          closeTransport: session.close,
          // A password connection gives its tmux panes the same sudo
          // autofill a plain SSH terminal has; a key has no secret to offer.
          autoFillSecret: sudoAutofillSecretFor(
            route.credential,
            enabled: ref.read(sudoAutofillEnabledProvider),
          ),
          paneId: paneId,
        );
    return true;
  } on TmuxControlException catch (error) {
    // A tmux attempt that fails does not lose the terminal: the caller opens a
    // plain one next. Say so, and say why, instead of reporting a failure the
    // user will not actually experience.
    if (context.mounted) {
      showStyledSnackBar(
        message: 'sessionsTmuxFallback'.tr(args: [error.message]),
        title: 'serverCannotOpenTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  } on MaidCafeTerminalException catch (error) {
    if (context.mounted) {
      showStyledSnackBar(
        message: error.message,
        title: 'serverCannotOpenTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  } catch (_) {
    // Anything else is the fallback's problem to report: this attempt only has
    // to say it did not work.
    return false;
  }
}

/// Opens the terminal appropriate for [server]'s transport: serial, local
/// shell, MaidCafe daemon WebSocket, or SSH. Returns whether the terminal tab
/// was opened.
Future<bool> openTerminalFor(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? paneId,
}) {
  if (server.connectionType == ServerConnectionType.serial.name) {
    return openSerialTerminalSession(context, ref, server, paneId: paneId);
  }
  if (server.connectionType == ServerConnectionType.maidcafe.name) {
    return openMaidCafeTerminalSession(context, ref, server, paneId: paneId);
  }
  return openTerminalSession(context, ref, server, paneId: paneId);
}

/// Which transport a MaidCafe terminal should use.
enum MaidCafeTerminalRoute {
  /// Dial the daemon itself. When it only listens on the server's own loopback,
  /// an existing SSH session carries the terminal there.
  daemon,

  /// Relay the session through the MaidCafe cloud, for a daemon with no
  /// reachable inbound route.
  relay,
}

/// A resolved endpoint plus the cleanup of the temporary SSH forward that
/// carries it, when one was opened.
typedef ResolvedMaidCafeTerminal = ({
  MaidCafeTerminalTarget? target,
  Future<void> Function()? stop,
});

/// Resolves the daemon terminal endpoint for [server] on this client.
///
/// A daemon that only listens on the server's own loopback is reached through a
/// temporary SSH forward when this client already has an SSH session for the
/// server; a browser build has no SSH and dials the server host instead (see
/// [ServerMaidCafeRoute.maidCafeBrowserTerminalUrl]).
///
/// [relay] forces the cloud relay (`true`) or the daemon itself (`false`);
/// null follows the server's own setting.
///
/// [browserBuild] resolves the endpoint the way a browser would dial it — the
/// server host on the port the daemon reported, never this client's own
/// loopback — which is the route to report when asking whether a client without
/// an SSH tunnel can reach the daemon.
Future<ResolvedMaidCafeTerminal> resolveMaidCafeTerminal(
  WidgetRef ref,
  Server server, {
  bool? relay,
  bool allowForward = true,
  bool browserBuild = kIsWeb,
  String? relayDaemonId,
}) async {
  final repository = ref.read(serverRepositoryProvider);
  final target = await repository.maidCafeTerminalTargetFor(
    server,
    browserBuild: browserBuild,
    useCloudRelay: relay,
    relayDaemonId: relayDaemonId,
  );
  if (kIsWeb || relay == true || !allowForward || target?.isRelayed == true) {
    return (target: target, stop: null);
  }
  final uri = target == null ? null : Uri.tryParse(target.baseUrl);
  final loopback =
      uri != null && const {'127.0.0.1', 'localhost', '::1'}.contains(uri.host);
  // A reachable endpoint is dialed as stored. Loopback and "no endpoint at all"
  // are the two cases a forward serves, the latter with the port a client
  // learned over SSH (see ServerMaidCafeRoute).
  if (target != null && !loopback) {
    maidCafeLog(
      'daemon terminal for "${server.name}" dials ${target.baseUrl}; no port '
      'forward is opened',
    );
    return (target: target, stop: null);
  }
  final port =
      server.maidCafeTerminalPort ??
      (uri != null && uri.hasPort ? uri.port : null);
  if (port == null) return (target: target, stop: null);
  final manager = ref.read(connectionManagerProvider);
  if (manager.clientFor(server.id) == null) {
    // No SSH session to carry it; the direct dial is all that is left.
    return (target: target, stop: null);
  }
  final secret =
      target?.secret ?? await _maidCafeTerminalSecret(repository, server);
  if (secret == null || secret.isEmpty) return (target: target, stop: null);
  // The reason a forward is opened has to be visible: it is the answer to "why
  // is this host tunnelling its daemon when the endpoint is published".
  maidCafeLog(
    'forwarding the daemon port $port for "${server.name}": '
    'target=${target?.baseUrl ?? 'none'} (a loopback address or no endpoint)',
  );
  try {
    final forward = await manager.startPortForward(
      server: server,
      direction: PortForwardDirection.local,
      kind: PortForwardKind.tcp,
      bindHost: '127.0.0.1',
      bindPort: 0,
      targetHost: '127.0.0.1',
      targetPort: port,
      owner: PortForwardOwner.maidCafe,
    );
    return (
      target: MaidCafeTerminalTarget(
        baseUrl: 'http://${forward.bindHost}:${forward.bindPort}',
        secret: secret,
        // The forward changes where the socket dials, not which account the
        // session opens as.
        user: target?.user,
      ),
      stop: () => manager.stopManagedPortForward(forward.id),
    );
  } catch (_) {
    // A forward that cannot start leaves the stored endpoint in place; the
    // transport reports the real failure.
    return (target: target, stop: null);
  }
}

/// The terminal credential for [server]: the dedicated terminal secret when
/// one is stored, the daemon metrics secret otherwise — the same fallback the
/// daemon applies to `daemon.terminal.secret`.
Future<String?> _maidCafeTerminalSecret(
  ServerRepository repository,
  Server server,
) async =>
    await repository.maidCafeTerminalSecretFor(server) ??
    await repository.maidCafeMetricsSecretFor(server);

/// Asks which account a daemon terminal should open as, from the accounts the
/// daemon's own `daemon.terminal.users` allowlist names.
///
/// The daemon is the authority on what may run, so only accounts it lists are
/// offered, plus its own account — the value an empty selection means. The
/// stored account opens the sheet preselected, and a choice is written back, so
/// the next session starts there. Returns the chosen account (`''` for the
/// daemon's own account), or null when the sheet was dismissed.
Future<String?> chooseMaidCafeTerminalUser(
  BuildContext context, {
  required List<String> accounts,
  required String? current,
}) => showModalBottomSheet<String>(
  context: context,
  isScrollControlled: true,
  useSafeArea: true,
  useRootNavigator: true,
  builder: (_) =>
      _MaidCafeTerminalUserSheet(accounts: accounts, current: current),
);

/// The picker's body, holding its own selection so confirming is always one tap
/// away: a radio group reports only *changes*, which would leave the account it
/// opened on unchoosable.
class _MaidCafeTerminalUserSheet extends StatefulWidget {
  const _MaidCafeTerminalUserSheet({
    required this.accounts,
    required this.current,
  });

  final List<String> accounts;
  final String? current;

  @override
  State<_MaidCafeTerminalUserSheet> createState() =>
      _MaidCafeTerminalUserSheetState();
}

class _MaidCafeTerminalUserSheetState
    extends State<_MaidCafeTerminalUserSheet> {
  late String _selected = _initialSelection();

  String _initialSelection() {
    final current = widget.current?.trim() ?? '';
    // An account the daemon no longer lists is not a choice any more, so start
    // at the daemon's own account instead of proposing one it would refuse.
    return current.isEmpty || widget.accounts.contains(current) ? current : '';
  }

  @override
  Widget build(BuildContext context) {
    return SheetScaffold(
      titleText: 'serverMaidCafeTerminalUserPickTitle'.tr(),
      heightFactor: widget.accounts.length > 4 ? 0.7 : 0.5,
      // The account list scrolls; the actions do not, so a long allowlist can
      // never scroll the way out of the sheet.
      child: Column(
        children: [
          Expanded(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
              children: [
                RadioGroup<String>(
                  groupValue: _selected,
                  onChanged: (value) => setState(() => _selected = value ?? ''),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      RadioListTile<String>(
                        value: '',
                        title: Text(
                          'serverMaidCafeTerminalUserDaemonAccount'.tr(),
                        ),
                      ),
                      for (final account in widget.accounts)
                        RadioListTile<String>(
                          value: account,
                          title: Text(account),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
            child: Row(
              children: [
                const Spacer(),
                TextButton(
                  onPressed: () => Navigator.of(context).pop(),
                  child: const Text('commonCancel').tr(),
                ),
                const SizedBox(width: 8),
                FilledButton(
                  onPressed: () => Navigator.of(context).pop(_selected),
                  child: const Text('commonOpen').tr(),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// Opens a terminal on [server]'s MaidCafe daemon WebSocket endpoint. Returns
/// whether the terminal tab was opened.
///
/// Unlike SSH and serial terminals this needs no raw socket, so it is the only
/// transport a browser build can use. [route] picks the transport explicitly,
/// which is what the right-click actions on native offer; null follows the
/// server's configured connection type.
Future<bool> openMaidCafeTerminalSession(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? paneId,
  MaidCafeTerminalRoute? route,
}) async {
  final relay = route == MaidCafeTerminalRoute.relay;
  maidCafeLog(
    'open requested for "${server.name}": '
    'route=${route?.name ?? 'the server setting'}',
  );
  if (!context.mounted) return false;
  // The daemon's allowlist decides what a session may open as, and the row is
  // where this client keeps what the daemon declared. Asking before the spinner
  // goes up keeps the sheet reachable: the loading overlay would cover it.
  final repository = ref.read(serverRepositoryProvider);
  var row = await repository.currentServer(server);
  if (row.maidCafeTerminalUsers == null && !kIsWeb) {
    // Never read on this row: one configuration read over the SSH session, if
    // there is one, is what makes the picker appear at all. It is skipped from
    // then on, because the read stores its answer.
    await _maidCafeLearnConfig(ref, server);
    if (!context.mounted) return false;
    row = await repository.currentServer(server);
  }
  final accounts = row.maidCafeTerminalUserChoices;
  if (accounts.isNotEmpty) {
    if (!context.mounted) return false;
    final chosen = await chooseMaidCafeTerminalUser(
      context,
      accounts: accounts,
      current: row.maidCafeTerminalUser,
    );
    if (!context.mounted) return false;
    if (chosen == null) {
      maidCafeLog('no account was chosen to open "${server.name}" as');
      return false;
    }
    // A choice is remembered, so the next session starts where this one did.
    if (chosen != (row.maidCafeTerminalUser ?? '')) {
      await repository.setMaidCafeTerminalUser(server, chosen);
    }
  }
  if (!context.mounted) return false;
  // A tmux terminal on the daemon carries the session name in the handshake, so
  // it survives the socket. This entry has already chosen the daemon, so the
  // decision is only which of its two routes to dial. A refusal falls through
  // to today's plain session.
  if (ref.read(tmuxEnabledProvider)) {
    final relayIdentity = route == MaidCafeTerminalRoute.relay
        ? await maidCafeRelayIdentity(ref, server)
        : null;
    if (!context.mounted) return false;
    // The same spinner the SSH path puts up: an attach is several round trips
    // before a pane exists, and the tab it opens is an empty pane until then.
    final loading = showMaidKitLoadingModal(
      context,
      message: 'serverOpeningMaidCafeTerminal'.tr(args: [server.name]),
    );
    var opened = false;
    try {
      opened = await openTmuxTerminal(
        context,
        ref,
        server,
        paneId: paneId,
        preferDaemon: true,
        onBeforePrompt: loading.dismiss,
        relay: route == null ? null : relay,
        relayDaemonId: relayIdentity?.daemonId,
      );
    } finally {
      loading.dismiss();
    }
    if (opened) return true;
    if (!context.mounted) return false;
  }
  // The spinner goes up before anything slow. Resolving the route can open an
  // SSH session to read the daemon's configuration and start a port forward,
  // and a menu item that appears to do nothing for that long reads as broken.
  final loading = showMaidKitLoadingModal(
    context,
    message: 'serverOpeningMaidCafeTerminal'.tr(args: [server.name]),
  );
  // The forward, when one is opened, belongs to the tab once the terminal is
  // handed over; until then this call owns stopping it.
  Future<void> Function()? stop;
  var handedOff = false;
  try {
    if (!relay && await _maidCafeCredentialMissing(ref, server)) {
      // Detection stores the endpoint and the switch but leaves the credential
      // unread, and the daemon needs one: without it the route cannot even be
      // built. Reading the daemon's own configuration is what makes the direct
      // route work on a client that never filled the field in by hand.
      await _maidCafeLearnConfig(ref, server);
    }
    final resolution = await resolveMaidCafeTerminal(
      ref,
      server,
      relay: route == null ? null : relay,
      relayDaemonId: relay
          ? (await maidCafeRelayIdentity(ref, server)).daemonId
          : null,
    );
    stop = resolution.stop;
    final target = resolution.target;
    if (target == null) {
      maidCafeLog(
        'no route to "${server.name}" could be built for '
        'route=${route?.name ?? 'the server setting'}; '
        'daemonUrl=${server.maidCafeTerminalUrl} '
        'daemonId=${server.maidCafeDaemonId} '
        'port=${server.maidCafeTerminalPort}',
      );
      if (context.mounted) {
        _reportUnavailableMaidCafeRoute(context, server, route);
      }
      return false;
    }
    await ref
        .read(terminalTabsProvider.notifier)
        .openMaidCafe(
          server,
          target,
          paneId: paneId,
          // The forward, when there is one, lives exactly as long as the tab.
          onClose: resolution.stop,
        );
    handedOff = true;
    return true;
  } catch (error) {
    maidCafeLog('the terminal for "${server.name}" did not open', error: error);
    if (context.mounted) {
      showStyledSnackBar(
        // An unreachable direct route is usually a closed port or a daemon that
        // only listens on the server itself: say what to open.
        message: route == MaidCafeTerminalRoute.relay
            ? describeMaidCafeError(error)
            : [
                describeMaidCafeError(error),
                maidCafeRouteFailureSuffix(server, error),
              ].where((part) => part.isNotEmpty).join(' '),
        title: 'serverCannotOpenTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  } finally {
    loading.dismiss();
    // A route that was resolved but never handed to a tab leaves its forward
    // behind otherwise.
    if (!handedOff) await stop?.call();
  }
}

/// What to open — and rebind — on the server when its daemon cannot be reached
/// directly.
///
/// A daemon listening on loopback is unreachable from any other host whatever
/// the firewall allows, so the advice names the listen address first: opening
/// the port alone leaves exactly the same failure.
String maidCafeExposeHint(Server server) {
  final exposure = maidCafeExposure(server);
  return exposure.listensOnlyLocally
      ? 'maidCafeCheckExposeAndBindHint'.tr(args: ['${exposure.port}'])
      : 'maidCafeCheckExposeHint'.tr(
          args: ['${exposure.port}', exposure.listenHost],
        );
}

/// The one-line form of [maidCafeExposeHint], for a failure message.
String maidCafeExposePortHint(Server server) {
  final exposure = maidCafeExposure(server);
  return exposure.listensOnlyLocally
      ? 'maidCafeExposePortBindShort'.tr(args: ['${exposure.port}'])
      : 'maidCafeExposePortShort'.tr(args: ['${exposure.port}']);
}

/// What to do about a direct route that failed, or an empty string when the
/// message already says it.
///
/// A diagnosed handshake refusal means the endpoint answered, so the port is
/// open and reachable: advising the user to expose it would send them after a
/// firewall that is not in the way. Only a route that never answered is a port
/// problem, and a daemon whose terminal endpoint is off has to be switched on
/// first in any case.
String maidCafeRouteFailureSuffix(Server server, Object error) {
  final handshake = error is MaidCafeTerminalException ? error.handshake : null;
  if (handshake != null) {
    if (handshake != MaidCafeTerminalHandshakeFailure.disabled) return '';
    // The configuration this client read says the endpoint is on, yet the
    // running daemon refuses: it never applied that configuration, and a
    // rejected one leaves the daemon on its previous policy. Telling the user
    // to enable it again changes nothing, which is how this looks from outside.
    return server.maidCafeTerminalEnabled == true
        ? 'maidCafeTerminalConfigRejected'.tr()
        : 'maidCafeTerminalDisabledShort'.tr();
  }
  if (server.maidCafeTerminalEnabled == false ||
      _maidCafeErrorMentionsDisabledTerminal(error)) {
    return 'maidCafeTerminalDisabledShort'.tr();
  }
  return maidCafeExposePortHint(server);
}

/// Whether a transport failure reads as "the daemon's terminal is off".
///
/// The daemon reports that in its own words, so this stays a heuristic; it only
/// picks which advice is shown, never whether a terminal opens.
bool _maidCafeErrorMentionsDisabledTerminal(Object error) {
  final text = error is MaidCafeTerminalException
      ? '${error.message} ${error.reason ?? ''}'
      : error.toString();
  final lower = text.toLowerCase();
  return lower.contains('terminal') &&
      (lower.contains('disabl') ||
          lower.contains('not allowed') ||
          lower.contains('not enabled') ||
          lower.contains('turned off'));
}

/// Says why a MaidCafe route could not be built, per the route that was asked
/// for: a relay needs the daemon identity and a cloud session, the daemon needs
/// an endpoint.
void _reportUnavailableMaidCafeRoute(
  BuildContext context,
  Server server,
  MaidCafeTerminalRoute? route,
) {
  final message = switch (route) {
    MaidCafeTerminalRoute.relay =>
      (server.maidCafeDaemonId?.trim().isEmpty ?? true)
          ? 'serverMaidCafeDaemonIdRequired'.tr()
          : 'maidCafeSignInRequired'.tr(),
    _ => 'serverMaidCafeTerminalNotConfigured'.tr(),
  };
  showStyledSnackBar(
    message: message,
    title: 'serverCannotOpenTerminal'.tr(),
    icon: Symbols.terminal,
    accentColor: Theme.of(context).colorScheme.error,
  );
}

/// Checks whether this device can actually reach [server]'s MaidCafe daemon and
/// the cloud relay, so a firewall, an origin list, or a wrong endpoint is
/// visible before a terminal is opened.
///
/// Both routes run the same three steps a real session does: resolve the
/// endpoint, read `/health`, and complete the terminal handshake.
Future<void> checkMaidCafeConnectivity(
  BuildContext context,
  WidgetRef ref,
  Server server,
) async {
  final manager = ref.read(maidCafeTerminalConnectionManagerProvider);

  // The two reads below are the slow part — one may open an SSH session to read
  // the daemon's configuration, the other lists the cloud workspace — and they
  // are not needed until a route is actually probed. Awaiting them first left
  // the menu item doing nothing for as long as they took, with no spinner,
  // because the sheet that owns the spinner had not been shown yet. They are
  // started inside the run instead, so the sheet opens on the same frame and
  // its own progress indicator covers the wait.
  //
  // Memoized: both routes call [run] concurrently, and each of these must
  // happen once.
  Future<bool?>? terminalEnabledFuture;
  Future<({String? daemonId, String missingKey})>? relayIdentityFuture;
  Future<bool?> terminalEnabled() =>
      terminalEnabledFuture ??= _maidCafeTerminalEnabled(ref, server);
  Future<({String? daemonId, String missingKey})> relayIdentity() =>
      relayIdentityFuture ??= maidCafeRelayIdentity(ref, server);

  Future<MaidCafeConnectivityReport> run({required bool relay}) async {
    Future<void> Function()? stop;
    try {
      // Read (or refresh) the daemon's own terminal switch: it decides whether
      // an unreachable route is a config problem or a network one.
      final enabled = await terminalEnabled();
      // A daemon registered in the cloud is not "not configured": find its uuid
      // again before the relay route is called missing.
      final identity = await relayIdentity();
      return await runMaidCafeConnectivityCheck(
        MaidCafeConnectivityProbes(
          resolveTarget: ({required relay}) async {
            // A browser is the client this check exists for: it has no SSH
            // tunnel, so the direct route is dialed at the server host on the
            // port the daemon reported. Tunneling here would answer "reachable"
            // for a daemon no browser can reach, and would report a throwaway
            // loopback port the user cannot act on.
            final resolution = await resolveMaidCafeTerminal(
              ref,
              server,
              relay: relay,
              allowForward: false,
              browserBuild: true,
              relayDaemonId: relay ? identity.daemonId : null,
            );
            stop = resolution.stop;
            return resolution.target;
          },
          checkHealth: probeMaidCafeHealth,
          openTerminal: (target) async {
            final handle = await manager.openTerminal(server, target);
            await manager.closeTerminal(handle.id);
          },
        ),
        relay: relay,
        terminalEnabled: enabled,
        // Say why the relay is missing: no session, or no daemon registered
        // under this server's name.
        notConfiguredKey: relay
            ? identity.missingKey
            : 'maidCafeCheckNotConfigured',
      );
    } finally {
      await stop?.call();
    }
  }

  // Nothing has been awaited yet, so the sheet opens immediately and its own
  // progress indicator covers the reads above.
  if (!context.mounted) return;
  await showMaidCafeConnectivitySheet(
    context,
    serverName: server.name,
    run: run,
    // A direct route that never answers names the port to expose — unless the
    // terminal endpoint is switched off, which the sheet checks first.
    directUnreachableHint: maidCafeExposeHint(server),
    // The direct route is dialed the way a browser would, so the address in the
    // report is the server's, not this client's own loopback endpoint.
    directRouteNote: 'maidCafeCheckBrowserRouteNote'.tr(),
  );
}

/// The cloud daemon uuid to address the relay with, and what to say when there
/// is none.
///
/// A row that never stored the uuid — an import, a row synced from another
/// device, a daemon registered elsewhere — is not "not configured": the
/// workspace is asked for the daemon registered under this server's name, and
/// the answer is stored so the next attempt is immediate.
Future<({String? daemonId, String missingKey})> maidCafeRelayIdentity(
  WidgetRef ref,
  Server server,
) async {
  final stored = server.maidCafeDaemonId?.trim();
  final storedId = stored == null || stored.isEmpty ? null : stored;
  try {
    final workspaces = await ref.read(cloudWorkspacesProvider.future);
    if (workspaces.isEmpty) {
      // No Solarpass session on this device: address whatever the row stored and
      // let the cloud answer; the report says which step refused.
      return (daemonId: storedId, missingKey: 'maidCafeSignInRequired');
    }
    final workspaceId =
        ref.read(maidCafeWorkspaceIdProvider) ?? workspaces.first.id;
    final daemons = await ref.read(maidCafeDaemonsProvider(workspaceId).future);
    final daemon = resolveMaidCafeDaemon(
      daemons,
      server.name,
      daemonId: storedId,
    );
    if (daemon == null) {
      return (daemonId: null, missingKey: 'maidCafeCheckRelayUnregistered');
    }
    if (!daemon.enabled) {
      // The cloud refuses relay sessions for a disabled daemon; an open port or
      // a fresh ticket cannot change that.
      return (daemonId: null, missingKey: 'maidCafeCheckRelayDisabled');
    }
    if (!daemon.terminalRelayEnabled) {
      // The daemon has not opted into cloud-relayed terminals, so the cloud
      // would answer the ticket with a bare "forbidden". Say it here instead.
      return (daemonId: null, missingKey: 'maidCafeCheckRelayNotOptedIn');
    }
    // Repair the identity: a uuid the workspace no longer has — or none at all —
    // is replaced by the one it actually registered.
    if (storedId != daemon.id) {
      await ref
          .read(serverRepositoryProvider)
          .setMaidCafeDaemonId(server, daemon.id);
    }
    return (daemonId: daemon.id, missingKey: 'maidCafeCheckRelayUnregistered');
  } catch (_) {
    // Listing failed: most often no Solarpass session on this device.
    return (daemonId: storedId, missingKey: 'maidCafeSignInRequired');
  }
}

/// Whether this row has no credential for a direct daemon route.
///
/// Both credentials count: the daemon accepts its dedicated terminal secret, or
/// its metrics secret when no terminal secret is set.
Future<bool> _maidCafeCredentialMissing(WidgetRef ref, Server server) async {
  if (kIsWeb) return false;
  if (ref.read(connectionManagerProvider).clientFor(server.id) == null) {
    return false;
  }
  final secrets = ref.read(serverRepositoryProvider);
  for (final secret in [
    await secrets.maidCafeTerminalSecretFor(server),
    await secrets.maidCafeMetricsSecretFor(server),
  ]) {
    if (secret != null && secret.trim().isNotEmpty) return false;
  }
  return true;
}

/// Reads the daemon's configuration over SSH and stores what this client needs
/// from it: the terminal switch the check reports, and the metrics secret the
/// daemon accepts when this row has none (or a stale one).
///
/// The secret is read only for the row's own daemon, over its own SSH session,
/// and stored the same way an entered one is. Without it a client that never
/// filled the field is told to "check the credential" on a route that cannot
/// work, which is the state a freshly detected installation is in.
Future<bool?> _maidCafeLearnConfig(WidgetRef ref, Server server) async {
  final manager = ref.read(connectionManagerProvider);
  if (manager.clientFor(server.id) == null) {
    return server.maidCafeTerminalEnabled;
  }
  try {
    final credential = await ref
        .read(serverRepositoryProvider)
        .credentialFor(server);
    final access = await readMaidCafeConfig(
      manager: manager,
      server: server,
      sudoPassword: credential.type == CredentialType.password
          ? credential.password
          : null,
    );
    final secrets = ref.read(serverRepositoryProvider);
    await secrets.setMaidCafeTerminalEnabled(server, access.terminalEnabled);
    await secrets.setMaidCafeTerminalUsers(server, access.terminalUsers);
    final reported = access.apiSecret?.trim();
    final stored = await secrets.maidCafeMetricsSecretFor(server);
    if (reported != null && reported.isNotEmpty && reported != stored) {
      await secrets.setMaidCafeMetricsSecret(server, reported);
    }
    return access.terminalEnabled;
  } catch (_) {
    // Keep whatever was known; the check still runs.
    return server.maidCafeTerminalEnabled;
  }
}

/// Whether the daemon's terminal endpoint is enabled.
///
/// What a previous probe recorded is enough. On a native client with an SSH
/// session the daemon's configuration is read when the answer is not known — or
/// when the switch is known to be on but this row has no credential, which is
/// the one case where the session is about to fail for a reason the check can
/// fix.
Future<bool?> _maidCafeTerminalEnabled(WidgetRef ref, Server server) async {
  if (kIsWeb) return server.maidCafeTerminalEnabled;
  final manager = ref.read(connectionManagerProvider);
  if (manager.clientFor(server.id) == null) {
    return server.maidCafeTerminalEnabled;
  }
  if (server.maidCafeTerminalEnabled == true) {
    final stored = await ref
        .read(serverRepositoryProvider)
        .maidCafeMetricsSecretFor(server);
    if (stored != null && stored.isNotEmpty) {
      return server.maidCafeTerminalEnabled;
    }
  }
  return _maidCafeLearnConfig(ref, server);
}

/// Opens a terminal over [server]'s local serial port. Returns whether the
/// terminal tab was opened.
Future<bool> openSerialTerminalSession(
  BuildContext context,
  WidgetRef ref,
  Server server, {
  String? paneId,
}) async {
  if (!serialPortsSupported) {
    if (context.mounted) {
      showStyledSnackBar(
        message: 'serverSerialNotSupported'.tr(),
        title: 'serverCannotOpenSerialTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  }
  final loading = showMaidKitLoadingModal(
    context,
    message: 'serverOpeningSerialTerminal'.tr(args: [server.name]),
  );
  try {
    await ref
        .read(terminalTabsProvider.notifier)
        .openSerial(server, paneId: paneId);
    return true;
  } catch (error) {
    if (context.mounted) {
      showStyledSnackBar(
        message: error.toString(),
        title: 'serverCannotOpenSerialTerminal'.tr(),
        icon: Symbols.terminal,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
    return false;
  } finally {
    loading.dismiss();
  }
}

Future<bool> _approveHostKey(BuildContext context, HostKeyPrompt prompt) async {
  return await showMaidKitOverlayDialog<bool>(
        barrierDismissible: false,
        builder: (context, close) => ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 480),
          child: Material(
            color: Theme.of(context).colorScheme.surface,
            borderRadius: BorderRadius.circular(MaidKitRadius.md),
            child: Padding(
              padding: const EdgeInsets.all(24),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Icon(
                    Symbols.verified_user,
                    color: Theme.of(context).colorScheme.primary,
                    size: 36,
                  ),
                  const SizedBox(height: 16),
                  Text(
                    'serverVerifyHostKey'.tr(),
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                  const SizedBox(height: 8),
                  Text(
                    prompt.replacesExisting
                        ? 'serverHostKeyChanged'.tr()
                        : 'serverHostKeyNew'.tr(),
                  ),
                  const SizedBox(height: 16),
                  SelectableText('${prompt.algorithm}\n${prompt.fingerprint}'),
                  const SizedBox(height: 24),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: [
                      TextButton(
                        onPressed: () => close(false),
                        child: const Text('serverReject').tr(),
                      ),
                      const SizedBox(width: 8),
                      FilledButton(
                        onPressed: () => close(true),
                        child: const Text('serverApprove').tr(),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        ),
      ) ??
      false;
}
