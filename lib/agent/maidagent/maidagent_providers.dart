import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/servers/server_providers.dart';

import 'maidagent_models.dart';
import 'maidagent_service.dart';
import 'maidagent_status_notifier.dart';

/// One agent service per mounted agent view. The service retains the daemon
/// sessions it scans so repeated refreshes reuse one forward, and releases
/// them when the view goes away.
final maidAgentServiceProvider = Provider.autoDispose<MaidAgentService>((ref) {
  final service = MaidAgentService(
    manager: ref.watch(connectionManagerProvider),
    repository: ref.watch(serverRepositoryProvider),
    registry: ref.watch(maidCafeSessionRegistryProvider),
  );
  ref.onDispose(service.dispose);
  return service;
});

/// App-wide agent status watcher, alive while any agent pane is mounted (the
/// workspace keeps tabs mounted, so it keeps watching while the user is on
/// another tab). Reuses the scan fallback chain — local, daemon snapshots and
/// only already-connected SSH hosts — so it opens no new connections. Notifies
/// through the system-notification path only while the user has left the app.
final maidAgentStatusWatcherProvider =
    Provider.autoDispose<MaidAgentStatusWatcher>((ref) {
      final service = MaidAgentService(
        manager: ref.watch(connectionManagerProvider),
        repository: ref.watch(serverRepositoryProvider),
        registry: ref.watch(maidCafeSessionRegistryProvider),
      );
      ref.onDispose(service.dispose);
      final watcher = MaidAgentStatusWatcher(
        scan: () async {
          final servers = ref.read(serversProvider).asData?.value;
          if (servers == null || servers.isEmpty) {
            return const MaidAgentScanResult(sessions: [], hostErrors: {});
          }
          return service.scan(servers);
        },
      );
      ref.onDispose(watcher.stop);
      watcher.start();
      return watcher;
    });
