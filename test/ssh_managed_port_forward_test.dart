import 'package:dartssh2/dartssh2.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/port_forwarding_models.dart';
import 'package:maid_kit/servers/ssh_connection_manager.dart';

class _Manager extends SshConnectionManager {
  _Manager() : super(() => throw UnimplementedError());

  @override
  SSHClient? clientFor(int serverId) => _FakeClient();
}

class _FakeClient implements SSHClient {
  @override
  dynamic noSuchMethod(Invocation invocation) =>
      throw StateError('no SSH command runs in this test');
}

const _server = Server(
  id: 1,
  name: 'build host',
  host: 'build.example',
  port: 22,
  username: 'builder',
  collectStats: true,
  collectSystemInfo: false,
  connectionType: 'ssh',
  maidCafeTerminalViaCloud: false,
);

Future<ActivePortForward> _forward(
  SshConnectionManager manager, {
  PortForwardOwner owner = PortForwardOwner.maidCafe,
}) => manager.startPortForward(
  server: _server,
  direction: PortForwardDirection.local,
  kind: PortForwardKind.tcp,
  bindHost: '127.0.0.1',
  bindPort: 0,
  targetHost: '127.0.0.1',
  targetPort: 8747,
  owner: owner,
);

void main() {
  test('managed consumers share one listener per daemon target', () async {
    final manager = _Manager();
    addTearDown(manager.dispose);

    final opened = await Future.wait([_forward(manager), _forward(manager)]);

    expect(opened[1].id, opened[0].id);
    expect(manager.currentPortForwards, hasLength(1));

    await manager.stopManagedPortForward(opened[0].id);
    expect(
      manager.currentPortForwards,
      hasLength(1),
      reason: 'one consumer releasing leaves the tunnel for the other',
    );

    await manager.stopManagedPortForward(opened[1].id);
    expect(manager.currentPortForwards, isEmpty);
  });

  test('user forwards remain independent', () async {
    final manager = _Manager();
    addTearDown(manager.dispose);

    final first = await _forward(manager, owner: PortForwardOwner.user);
    final second = await _forward(manager, owner: PortForwardOwner.user);

    expect(second.id, isNot(first.id));
    expect(manager.currentPortForwards, hasLength(2));
  });

  test('disconnect closes a shared listener regardless of leases', () async {
    final manager = _Manager();
    addTearDown(manager.dispose);

    final first = await _forward(manager);
    final second = await _forward(manager);
    expect(second.id, first.id);

    await manager.disconnect(_server.id);
    expect(manager.currentPortForwards, isEmpty);
  });
}
