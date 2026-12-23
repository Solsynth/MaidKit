import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/servers/maidcafe_grpc.dart';
import 'package:maid_kit/servers/maidcafe_session_registry.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';

/// A session stub that only tracks close() — the registry never uses the
/// transport members of a session it hands out.
class _FakeSession implements MaidCafeStreamSession {
  _FakeSession(this.id);

  final int id;
  bool closed = false;

  @override
  String get baseUrl => 'http://127.0.0.1:0';

  @override
  String? get apiSecret => null;

  @override
  String? get agentSecret => null;

  @override
  String? get filesSecret => null;

  @override
  bool get usesGrpc => false;

  @override
  Future<Map<String, dynamic>> grpcInvokeJson(
    String method,
    String path, {
    Object? body,
    Map<String, String>? headers,
    String? secret,
    bool detectMissingRoute = false,
  }) => throw UnimplementedError();

  @override
  Stream<MaidCafeGrpcEvent> grpcAgentEventsStream(String id, {int since = 0}) =>
      throw UnimplementedError();

  @override
  bool get isClosed => closed;

  @override
  String? get version => null;

  @override
  Future<Map<String, dynamic>> health() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> healthReport() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> terminalSessions() => throw UnimplementedError();

  @override
  Future<void> killTerminalSession(String name) => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> metrics() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containers() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> images() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containerInspect(String id) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containerStats(String id) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containerLogs(
    String id, {
    String source = 'captured',
    int lines = 200,
  }) => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containerUpdates() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> containerUpdateCheck(String id) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> composeStacks() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> scanComposeStacks({
    String? path,
    List<String>? roots,
    int? depth,
  }) => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> unassignComposeStack(String project) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> processes({int limit = 0}) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> systemd() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> runtimes() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> databaseMetrics() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> config() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> patchConfig(Map<String, Object?> patch) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> watchedProcesses() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> addWatchedProcess(String name) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> removeWatchedProcess(String name) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> processHistory(String name, {int limit = 500}) =>
      throw UnimplementedError();

  @override
  Future<List<Map<String, dynamic>>> metricsHistory({
    int limit = 60,
    DateTime? from,
    DateTime? to,
    DateTime? before,
  }) => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> invokeAction(
    String name, {
    Object? body,
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> runContainerAction(
    String id,
    String verb, {
    bool force = false,
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeTask> startContainerAction(
    String id,
    String verb, {
    bool force = false,
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeTask> startComposeAction(
    String project,
    String verb,
    String directory, {
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeTask> followTask(
    MaidCafeTask task, {
    void Function(String chunk)? onOutput,
    void Function(String label)? onStage,
    Duration interval = const Duration(seconds: 1),
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeTask> taskStatus(String id, {int? since}) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> tasks({int? limit}) =>
      throw UnimplementedError();

  @override
  Future<void> cancelTask(String id) => throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> killProcess(int pid, {String? invokedBy}) =>
      throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> runSystemdAction(
    String unit,
    String verb, {
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> runComposeAction(
    String project,
    String verb,
    String directory, {
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> runPackageAction(
    String verb, {
    String? name,
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<MaidCafeOpResult> runFirewallAction(
    String verb, {
    String? ruleAction,
    String? port,
    String? protocol,
    String? source,
    String? invokedBy,
  }) => throw UnimplementedError();

  @override
  Future<void> sendTestNotification() => throw UnimplementedError();
  @override
  Future<List<MaidCafeAuditEntry>> audit({int limit = 50}) =>
      throw UnimplementedError();

  @override
  Future<void> clearAudit() => throw UnimplementedError();

  @override
  Stream<MaidCafeStreamEvent> openStream({
    Set<MaidCafeStreamEventType> events = maidCafeStreamAllEvents,
    int processesLimit = 0,
  }) => throw UnimplementedError();

  // File API: the registry never exercises these, so they follow the rest of
  // the transport members and throw. Kept rather than mixed in because the
  // stub's point is to implement the whole surface explicitly.
  @override
  Future<Map<String, dynamic>> fileRoots() => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileList(String path) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileStat(String path, {bool follow = true}) =>
      throw UnimplementedError();

  @override
  Future<Uint8List> fileReadWindow(String path, {int offset = 0, int? limit}) =>
      throw UnimplementedError();

  @override
  Future<void> fileWriteRaw(String path, List<int> bytes) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileMkdir(String path, {bool parents = false}) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileDelete(
    String path, {
    bool recursive = false,
  }) => throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileMove(String from, String to) =>
      throw UnimplementedError();

  @override
  Future<Map<String, dynamic>> fileCopy(
    String from,
    String to, {
    bool overwrite = false,
  }) => throw UnimplementedError();

  @override
  Future<void> close() async => closed = true;
}

void main() {
  group('MaidCafeSessionEntry', () {
    test(
      'opens once and serves the same session to concurrent callers',
      () async {
        final entry = MaidCafeSessionEntry();
        var opens = 0;
        Future<MaidCafeStreamSession> open(int? port) async {
          opens++;
          await Future<void>.delayed(const Duration(milliseconds: 5));
          return _FakeSession(opens);
        }

        final results = await Future.wait([
          entry.resolve(open),
          entry.resolve(open),
          entry.resolve(open),
        ]);
        expect(opens, 1, reason: 'single-flight open');
        expect(results, everyElement(same(results.first)));
      },
    );

    test('returns the cached session without reopening', () async {
      final entry = MaidCafeSessionEntry();
      var opens = 0;
      final first = await entry.resolve((_) async => _FakeSession(++opens));
      final second = await entry.resolve((_) async => _FakeSession(++opens));
      expect(first, same(second));
      expect(opens, 1);
    });

    test('caches failures and only reopens when forced', () async {
      final entry = MaidCafeSessionEntry();
      var opens = 0;
      Future<MaidCafeStreamSession> open(int? port) async {
        opens++;
        if (opens == 1) throw StateError('daemon absent');
        return _FakeSession(opens);
      }

      expect(await entry.resolve(open), isNull);
      expect(await entry.resolve(open), isNull, reason: 'cached failure');
      expect(opens, 1);

      final forced = await entry.resolve(open, force: true);
      expect(forced, isNotNull);
      expect(opens, 2);
    });

    test('retries a failed open after the cooldown elapses', () async {
      final entry = MaidCafeSessionEntry(
        retryAfter: const Duration(milliseconds: 50),
      );
      var opens = 0;
      Future<MaidCafeStreamSession> open(int? port) async {
        opens++;
        if (opens == 1) throw StateError('daemon absent');
        return _FakeSession(opens);
      }

      expect(await entry.resolve(open), isNull);
      expect(await entry.resolve(open), isNull, reason: 'within cooldown');
      expect(opens, 1);

      await Future<void>.delayed(const Duration(milliseconds: 80));
      final reopened = await entry.resolve(open);
      expect(reopened, isNotNull, reason: 'cooldown elapsed');
      expect(opens, 2);
    });

    test('clearFailure clears the cached open failure', () async {
      final entry = MaidCafeSessionEntry();
      var opens = 0;
      Future<MaidCafeStreamSession> open(int? port) async {
        opens++;
        if (opens == 1) throw StateError('daemon absent');
        return _FakeSession(opens);
      }

      expect(await entry.resolve(open), isNull);
      entry.clearFailure();
      final reopened = await entry.resolve(open);
      expect(reopened, isNotNull);
      expect(opens, 2);
    });

    test(
      'resolve discards a cached session that was closed externally',
      () async {
        final entry = MaidCafeSessionEntry();
        var opens = 0;
        final dead = _FakeSession(1);
        entry.session = dead;
        await dead.close();

        final reopened = await entry.resolve((_) async => _FakeSession(2));
        expect(opens, 0);
        expect(identical(reopened, dead), isFalse);
        expect(reopened, isNotNull);
      },
    );

    test('closeSession closes the live session and reopens fresh', () async {
      final entry = MaidCafeSessionEntry();
      var opens = 0;
      final first =
          (await entry.resolve((_) async => _FakeSession(++opens)))!
              as _FakeSession;

      entry.closeSession();
      expect(first.closed, isTrue);

      final second =
          (await entry.resolve((_) async => _FakeSession(++opens)))!
              as _FakeSession;
      expect(second.id, 2);
      expect(second.closed, isFalse);
    });

    test(
      'closeSession shuts down a still-pending open (orphan guard)',
      () async {
        final entry = MaidCafeSessionEntry();
        _FakeSession? opened;
        final pending = entry.resolve((_) async {
          final session = _FakeSession(1);
          await Future<void>.delayed(const Duration(milliseconds: 10));
          opened = session;
          return session;
        });

        entry.closeSession();
        final result = await pending;
        expect(result, isNotNull);
        // The orphan-guard close races the open completion; eventually the
        // session must end up closed.
        await Future<void>.delayed(const Duration(milliseconds: 20));
        expect(opened!.closed, isTrue);
      },
    );
  });
}
