import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/servers/server_providers.dart';

import 'maidagent_service.dart';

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
