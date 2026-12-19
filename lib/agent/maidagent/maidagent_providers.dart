import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/servers/server_providers.dart';

import 'maidagent_models.dart';
import 'maidagent_service.dart';
import 'maidagent_status_notifier.dart';

/// The app's single agent service. It stays alive for the whole session so a
/// running structured turn keeps streaming while the user switches away from
/// its conversation tab, and so the conversation runtime keeps its loaded
/// history.
final maidAgentServiceProvider = Provider<MaidAgentService>((ref) {
  final service = MaidAgentService(
    repository: ref.watch(serverRepositoryProvider),
    registry: ref.watch(maidCafeSessionRegistryProvider),
    terminals: ref.watch(maidCafeTerminalConnectionManagerProvider),
  );
  ref.onDispose(service.dispose);
  return service;
});

/// App-wide agent status watcher, alive while any agent pane is mounted (the
/// workspace keeps tabs mounted, so it keeps watching while the user is on
/// another tab). It scans the same daemon-backed session list the workspace
/// uses. Notifies through the system-notification path only while the user has
/// left the app.
final maidAgentStatusWatcherProvider =
    Provider.autoDispose<MaidAgentStatusWatcher>((ref) {
      final service = ref.watch(maidAgentServiceProvider);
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
