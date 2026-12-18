import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:window_manager/window_manager.dart';

import 'package:maid_kit/servers/maidcafe_push.dart';

import 'maidagent_agents.dart';
import 'maidagent_models.dart';

/// One detected status transition.
class MaidAgentStatusChange {
  const MaidAgentStatusChange({
    required this.session,
    required this.previous,
    required this.current,
  });

  final MaidAgentSession session;
  final MaidAgentStatus previous;
  final MaidAgentStatus current;
}

/// Watches every agent session the scanner can see and raises a system
/// notification when a session's status changes while the user has left the
/// app (window unfocused on desktop, backgrounded elsewhere — the same
/// "attending" rule the terminal adapters use).
///
/// Statuses worth leaving the work for: `waiting` (a structured adapter said
/// the agent needs input), `idle` (the pane went silent — for TUI agents
/// this is the "needs you" signal), and `exited` (the pane or process died).
/// `idle` transitions happen at every turn boundary, so it is rate-limited
/// per session by [idleCooldown].
class MaidAgentStatusWatcher {
  MaidAgentStatusWatcher({
    required this.scan,
    Future<bool> Function()? isUserAttending,
    Future<void> Function(MaidAgentStatusChange change)? notify,
    this.interval = const Duration(seconds: 20),
    this.idleCooldown = const Duration(minutes: 2),
  }) : _attending = isUserAttending ?? defaultIsUserAttending,
       _notify = notify ?? defaultNotify;

  final Future<MaidAgentScanResult> Function() scan;
  final Future<bool> Function() _attending;
  final Future<void> Function(MaidAgentStatusChange change) _notify;
  final Duration interval;
  final Duration idleCooldown;

  Timer? _timer;
  bool _scanning = false;
  bool _started = false;
  final Map<String, MaidAgentStatus> _lastStatus = {};
  final Map<String, DateTime> _lastNotified = {};

  /// Window focus on desktop, lifecycle state elsewhere. A missing window
  /// manager (tests) counts as attended so a surface that cannot see the
  /// app never notifies.
  static Future<bool> defaultIsUserAttending() async {
    if (!kIsWeb &&
        (defaultTargetPlatform == TargetPlatform.macOS ||
            defaultTargetPlatform == TargetPlatform.windows ||
            defaultTargetPlatform == TargetPlatform.linux)) {
      try {
        return await windowManager.isFocused();
      } catch (_) {
        return true;
      }
    }
    return WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  }

  /// The system-notification surface the terminal adapters already use.
  static Future<void> defaultNotify(MaidAgentStatusChange change) async {
    final agent = maidAgentDefinition(change.session.kind).name;
    final title = switch (change.current) {
      MaidAgentStatus.waiting => 'agentHostNotifyWaiting'.tr(
        namedArgs: {'agent': agent},
      ),
      MaidAgentStatus.exited => 'agentHostNotifyExited'.tr(
        namedArgs: {'agent': agent},
      ),
      _ => 'agentHostNotifyIdle'.tr(namedArgs: {'agent': agent}),
    };
    final body = '${change.session.title} · ${change.session.hostName}'.trim();
    try {
      await showSystemNotification(
        title: title,
        body: body,
        channelId: 'maidagent_status',
        channelName: 'Coding agents',
        channelDescription: 'Coding agent status changes',
      );
    } catch (_) {
      // No notification plugin (tests, web): drop quietly.
    }
  }

  void start() {
    if (_started) return;
    _started = true;
    // First tick after one interval: the servers stream may not have emitted
    // yet, and a baseline scan must not fire notifications anyway.
    _timer = Timer.periodic(interval, (_) => _tick());
  }

  void stop() {
    _timer?.cancel();
    _timer = null;
    _started = false;
  }

  Future<void> _tick() async {
    if (_scanning) return;
    _scanning = true;
    try {
      final result = await scan();
      await _diff(result.sessions);
    } catch (_) {
      // A scan failure must not kill the watcher; the next tick retries.
    } finally {
      _scanning = false;
    }
  }

  Future<void> _diff(List<MaidAgentSession> sessions) async {
    final notifications = <MaidAgentStatusChange>[];
    final seen = <String>{};
    for (final session in sessions) {
      seen.add(session.id);
      final previous = _lastStatus[session.id];
      _lastStatus[session.id] = session.status;
      // The first sighting is a baseline, never a transition.
      if (previous == null || previous == session.status) continue;
      final notable = switch (session.status) {
        MaidAgentStatus.waiting => true,
        MaidAgentStatus.exited => true,
        MaidAgentStatus.idle => true,
        _ => false,
      };
      if (!notable) continue;
      if (session.status == MaidAgentStatus.idle) {
        final lastAt = _lastNotified[session.id];
        if (lastAt != null &&
            DateTime.now().difference(lastAt) < idleCooldown) {
          continue;
        }
      }
      notifications.add(
        MaidAgentStatusChange(
          session: session,
          previous: previous,
          current: session.status,
        ),
      );
    }
    // Sessions that vanished keep their last known status so a restart of
    // the same tmux pane re-notifies instead of being treated as a baseline.
    _lastStatus.removeWhere((id, _) => !seen.contains(id));

    if (notifications.isEmpty) return;
    if (await _attending()) return;
    for (final change in notifications) {
      _lastNotified[change.session.id] = DateTime.now();
      await _notify(change);
    }
  }

  /// Test seam over [_diff]: drive status transitions without a timer.
  @visibleForTesting
  Future<void> diffForTest(List<MaidAgentSession> sessions) => _diff(sessions);
}
