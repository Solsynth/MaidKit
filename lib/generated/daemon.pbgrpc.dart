// This is a generated file - do not edit.
//
// Generated from daemon.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:grpc/service_api.dart' as $grpc;
import 'package:protobuf/protobuf.dart' as $pb;

import 'daemon.pb.dart' as $0;

export 'daemon.pb.dart';

/// DaemonService is the gRPC mirror of every daemon HTTP endpoint, plus typed
/// control-plane helpers used by the mcc CLI. It is served on the daemon's
/// HTTP listener (h2c, alongside Gin) and on the local Unix socket
/// (`daemon.socket`, default /run/maidcafe/daemon.sock).
///
/// Authentication follows HTTP: the caller presents its daemon credential in
/// the `authorization: Bearer <secret>` gRPC metadata. Module-specific routes
/// accept their own module secret or the metrics secret, exactly as they do
/// over HTTP. The HTTP signature requirement is satisfied by the server for
/// authenticated gRPC mutations; webhook invocations still carry their own
/// `x-maidcafe-signature` metadata because the hook secret is the caller's.
@$pb.GrpcServiceName('maidcafe.daemon.v1.DaemonService')
class DaemonServiceClient extends $grpc.Client {
  /// The hostname for this service.
  static const $core.String defaultHost = '';

  /// OAuth scopes needed for the client.
  static const $core.List<$core.String> oauthScopes = [
    '',
  ];

  DaemonServiceClient(super.channel, {super.options, super.interceptors});

  /// ---------------------------------------------------------------------
  /// Generic gateway. Every HTTP route (including future ones) is reachable:
  /// method is GET/POST/PUT/PATCH/DELETE, path is the HTTP path, query holds
  /// decoded query parameters and body is the raw request body.
  /// ---------------------------------------------------------------------
  $grpc.ResponseFuture<$0.ApiResponse> invoke(
    $0.ApiRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$invoke, request, options: options);
  }

  /// Core control plane.
  $grpc.ResponseFuture<$0.HealthResponse> health(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$health, request, options: options);
  }

  $grpc.ResponseFuture<$0.InfoResponse> info(
    $0.InfoRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$info, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> getConfig(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$getConfig, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> patchConfig(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$patchConfig, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> notify(
    $0.NotifyRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$notify, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> testNotification(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$testNotification, request, options: options);
  }

  /// Metrics and host snapshots.
  $grpc.ResponseFuture<$0.JsonResponse> metrics(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$metrics, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> healthReport(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$healthReport, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> metricsHistory(
    $0.MetricsHistoryRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$metricsHistory, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containers(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containers, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerInspect(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerInspect, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerStats(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerStats, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerLogs(
    $0.ContainerLogsRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerLogs, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerUpdateCheck(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerUpdateCheck, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerUpdates(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerUpdates, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> images(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$images, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> processes(
    $0.ProcessesRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$processes, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> systemd(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$systemd, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> databaseMetrics(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$databaseMetrics, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> runtimes(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$runtimes, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> watchedProcesses(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$watchedProcesses, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> addWatchedProcess(
    $0.WatchedProcessRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$addWatchedProcess, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> removeWatchedProcess(
    $0.NameRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$removeWatchedProcess, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> processHistory(
    $0.ProcessHistoryRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$processHistory, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> selfUpdateStatus(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$selfUpdateStatus, request, options: options);
  }

  /// Actions, webhooks, native operations and managed tasks.
  $grpc.ResponseFuture<$0.JsonResponse> invokeAction(
    $0.ActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$invokeAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> invokeWebhook(
    $0.ActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$invokeWebhook, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> containerAction(
    $0.ContainerActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$containerAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> killProcess(
    $0.KillProcessRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$killProcess, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> systemdAction(
    $0.SystemdActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$systemdAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> packageAction(
    $0.PackageActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$packageAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> firewallAction(
    $0.FirewallActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$firewallAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> composeAction(
    $0.ComposeActionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$composeAction, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> listTasks(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$listTasks, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> getTask(
    $0.GetTaskRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$getTask, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> cancelTask(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$cancelTask, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> composeStacks(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$composeStacks, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> scanComposeStacks(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$scanComposeStacks, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> removeComposeStack(
    $0.ProjectRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$removeComposeStack, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> listAudit(
    $0.LimitRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$listAudit, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> clearAudit(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$clearAudit, request, options: options);
  }

  /// File API.
  $grpc.ResponseFuture<$0.JsonResponse> fileRoots(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileRoots, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileList(
    $0.PathRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileList, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileStat(
    $0.FileStatRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileStat, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileRead(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileRead, request, options: options);
  }

  $grpc.ResponseFuture<$0.FileContentResponse> fileContent(
    $0.FileContentRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileContent, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileWriteContent(
    $0.FileWriteContentRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileWriteContent, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileWrite(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileWrite, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileMkdir(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileMkdir, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileMove(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileMove, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileCopy(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileCopy, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> fileDelete(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$fileDelete, request, options: options);
  }

  /// Terminal API. The bidi stream replaces the `/api/v1/terminal` WebSocket;
  /// client/server frames follow the same v1 protocol (binary input/output and
  /// JSON text control frames).
  $grpc.ResponseStream<$0.TerminalServerMessage> terminal(
    $async.Stream<$0.TerminalClientMessage> request, {
    $grpc.CallOptions? options,
  }) {
    return $createStreamingCall(_$terminal, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> terminalSessions(
    $0.TerminalSessionsRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$terminalSessions, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> killTerminalSession(
    $0.KillTerminalSessionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$killTerminalSession, request, options: options);
  }

  /// Agent API (`/api/v1/agent`).
  $grpc.ResponseFuture<$0.JsonResponse> agentHealth(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentHealth, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentCapabilities(
    $0.AgentCapabilitiesRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentCapabilities, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentPermissions(
    $0.Empty request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentPermissions, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentSessions(
    $0.AgentSessionsRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentSessions, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentStart(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentStart, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentSessionGet(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentSessionGet, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentSessionDelete(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentSessionDelete, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentArchive(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentArchive, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentUnarchive(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentUnarchive, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentAck(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentAck, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentQueueClear(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentQueueClear, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentPermissionRespond(
    $0.AgentPermissionRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentPermissionRespond, request,
        options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentEvents(
    $0.AgentEventsRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentEvents, request, options: options);
  }

  $grpc.ResponseStream<$0.StreamEvent> agentEventsStream(
    $0.AgentEventsStreamRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createStreamingCall(
        _$agentEventsStream, $async.Stream.fromIterable([request]),
        options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentInput(
    $0.AgentBodyRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentInput, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentKeys(
    $0.AgentBodyRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentKeys, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentAbort(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentAbort, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentConfig(
    $0.AgentBodyRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentConfig, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentCommands(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentCommands, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentFsList(
    $0.AgentFsListRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentFsList, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentFsComplete(
    $0.AgentFsCompleteRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentFsComplete, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentComplete(
    $0.AgentCompleteRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentComplete, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentPreview(
    $0.AgentPreviewRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentPreview, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentUpload(
    $0.AgentBodyRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentUpload, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentGitStatus(
    $0.IdRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentGitStatus, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentGitDiff(
    $0.AgentGitDiffRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentGitDiff, request, options: options);
  }

  $grpc.ResponseFuture<$0.JsonResponse> agentHooks(
    $0.JsonBody request, {
    $grpc.CallOptions? options,
  }) {
    return $createUnaryCall(_$agentHooks, request, options: options);
  }

  /// Live host event stream (replacement for the `/api/v1/stream` SSE feed).
  $grpc.ResponseStream<$0.StreamEvent> streamEvents(
    $0.StreamEventsRequest request, {
    $grpc.CallOptions? options,
  }) {
    return $createStreamingCall(
        _$streamEvents, $async.Stream.fromIterable([request]),
        options: options);
  }

  // method descriptors

  static final _$invoke = $grpc.ClientMethod<$0.ApiRequest, $0.ApiResponse>(
      '/maidcafe.daemon.v1.DaemonService/Invoke',
      ($0.ApiRequest value) => value.writeToBuffer(),
      $0.ApiResponse.fromBuffer);
  static final _$health = $grpc.ClientMethod<$0.Empty, $0.HealthResponse>(
      '/maidcafe.daemon.v1.DaemonService/Health',
      ($0.Empty value) => value.writeToBuffer(),
      $0.HealthResponse.fromBuffer);
  static final _$info = $grpc.ClientMethod<$0.InfoRequest, $0.InfoResponse>(
      '/maidcafe.daemon.v1.DaemonService/Info',
      ($0.InfoRequest value) => value.writeToBuffer(),
      $0.InfoResponse.fromBuffer);
  static final _$getConfig = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/GetConfig',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$patchConfig = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/PatchConfig',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$notify = $grpc.ClientMethod<$0.NotifyRequest, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Notify',
      ($0.NotifyRequest value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$testNotification =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/TestNotification',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$metrics = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Metrics',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$healthReport = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/HealthReport',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$metricsHistory =
      $grpc.ClientMethod<$0.MetricsHistoryRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/MetricsHistory',
          ($0.MetricsHistoryRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containers = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Containers',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$containerInspect =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerInspect',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containerStats =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerStats',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containerLogs =
      $grpc.ClientMethod<$0.ContainerLogsRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerLogs',
          ($0.ContainerLogsRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containerUpdateCheck =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerUpdateCheck',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containerUpdates =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerUpdates',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$images = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Images',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$processes =
      $grpc.ClientMethod<$0.ProcessesRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/Processes',
          ($0.ProcessesRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$systemd = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Systemd',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$databaseMetrics =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/DatabaseMetrics',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$runtimes = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/Runtimes',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$watchedProcesses =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/WatchedProcesses',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$addWatchedProcess =
      $grpc.ClientMethod<$0.WatchedProcessRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AddWatchedProcess',
          ($0.WatchedProcessRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$removeWatchedProcess =
      $grpc.ClientMethod<$0.NameRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/RemoveWatchedProcess',
          ($0.NameRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$processHistory =
      $grpc.ClientMethod<$0.ProcessHistoryRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ProcessHistory',
          ($0.ProcessHistoryRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$selfUpdateStatus =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/SelfUpdateStatus',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$invokeAction =
      $grpc.ClientMethod<$0.ActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/InvokeAction',
          ($0.ActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$invokeWebhook =
      $grpc.ClientMethod<$0.ActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/InvokeWebhook',
          ($0.ActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$containerAction =
      $grpc.ClientMethod<$0.ContainerActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ContainerAction',
          ($0.ContainerActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$killProcess =
      $grpc.ClientMethod<$0.KillProcessRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/KillProcess',
          ($0.KillProcessRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$systemdAction =
      $grpc.ClientMethod<$0.SystemdActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/SystemdAction',
          ($0.SystemdActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$packageAction =
      $grpc.ClientMethod<$0.PackageActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/PackageAction',
          ($0.PackageActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$firewallAction =
      $grpc.ClientMethod<$0.FirewallActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/FirewallAction',
          ($0.FirewallActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$composeAction =
      $grpc.ClientMethod<$0.ComposeActionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ComposeAction',
          ($0.ComposeActionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$listTasks = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/ListTasks',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$getTask =
      $grpc.ClientMethod<$0.GetTaskRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/GetTask',
          ($0.GetTaskRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$cancelTask = $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/CancelTask',
      ($0.IdRequest value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$composeStacks = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/ComposeStacks',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$scanComposeStacks =
      $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ScanComposeStacks',
          ($0.JsonBody value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$removeComposeStack =
      $grpc.ClientMethod<$0.ProjectRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/RemoveComposeStack',
          ($0.ProjectRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$listAudit =
      $grpc.ClientMethod<$0.LimitRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/ListAudit',
          ($0.LimitRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$clearAudit = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/ClearAudit',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileRoots = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileRoots',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileList = $grpc.ClientMethod<$0.PathRequest, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileList',
      ($0.PathRequest value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileStat =
      $grpc.ClientMethod<$0.FileStatRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/FileStat',
          ($0.FileStatRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$fileRead = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileRead',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileContent =
      $grpc.ClientMethod<$0.FileContentRequest, $0.FileContentResponse>(
          '/maidcafe.daemon.v1.DaemonService/FileContent',
          ($0.FileContentRequest value) => value.writeToBuffer(),
          $0.FileContentResponse.fromBuffer);
  static final _$fileWriteContent =
      $grpc.ClientMethod<$0.FileWriteContentRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/FileWriteContent',
          ($0.FileWriteContentRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$fileWrite = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileWrite',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileMkdir = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileMkdir',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileMove = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileMove',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileCopy = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileCopy',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$fileDelete = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/FileDelete',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$terminal =
      $grpc.ClientMethod<$0.TerminalClientMessage, $0.TerminalServerMessage>(
          '/maidcafe.daemon.v1.DaemonService/Terminal',
          ($0.TerminalClientMessage value) => value.writeToBuffer(),
          $0.TerminalServerMessage.fromBuffer);
  static final _$terminalSessions =
      $grpc.ClientMethod<$0.TerminalSessionsRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/TerminalSessions',
          ($0.TerminalSessionsRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$killTerminalSession =
      $grpc.ClientMethod<$0.KillTerminalSessionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/KillTerminalSession',
          ($0.KillTerminalSessionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentHealth = $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/AgentHealth',
      ($0.Empty value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$agentCapabilities =
      $grpc.ClientMethod<$0.AgentCapabilitiesRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentCapabilities',
          ($0.AgentCapabilitiesRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentPermissions =
      $grpc.ClientMethod<$0.Empty, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentPermissions',
          ($0.Empty value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentSessions =
      $grpc.ClientMethod<$0.AgentSessionsRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentSessions',
          ($0.AgentSessionsRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentStart = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/AgentStart',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$agentSessionGet =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentSessionGet',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentSessionDelete =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentSessionDelete',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentArchive =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentArchive',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentUnarchive =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentUnarchive',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentAck = $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/AgentAck',
      ($0.IdRequest value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$agentQueueClear =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentQueueClear',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentPermissionRespond =
      $grpc.ClientMethod<$0.AgentPermissionRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentPermissionRespond',
          ($0.AgentPermissionRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentEvents =
      $grpc.ClientMethod<$0.AgentEventsRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentEvents',
          ($0.AgentEventsRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentEventsStream =
      $grpc.ClientMethod<$0.AgentEventsStreamRequest, $0.StreamEvent>(
          '/maidcafe.daemon.v1.DaemonService/AgentEventsStream',
          ($0.AgentEventsStreamRequest value) => value.writeToBuffer(),
          $0.StreamEvent.fromBuffer);
  static final _$agentInput =
      $grpc.ClientMethod<$0.AgentBodyRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentInput',
          ($0.AgentBodyRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentKeys =
      $grpc.ClientMethod<$0.AgentBodyRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentKeys',
          ($0.AgentBodyRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentAbort = $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/AgentAbort',
      ($0.IdRequest value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$agentConfig =
      $grpc.ClientMethod<$0.AgentBodyRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentConfig',
          ($0.AgentBodyRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentCommands =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentCommands',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentFsList =
      $grpc.ClientMethod<$0.AgentFsListRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentFsList',
          ($0.AgentFsListRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentFsComplete =
      $grpc.ClientMethod<$0.AgentFsCompleteRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentFsComplete',
          ($0.AgentFsCompleteRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentComplete =
      $grpc.ClientMethod<$0.AgentCompleteRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentComplete',
          ($0.AgentCompleteRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentPreview =
      $grpc.ClientMethod<$0.AgentPreviewRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentPreview',
          ($0.AgentPreviewRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentUpload =
      $grpc.ClientMethod<$0.AgentBodyRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentUpload',
          ($0.AgentBodyRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentGitStatus =
      $grpc.ClientMethod<$0.IdRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentGitStatus',
          ($0.IdRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentGitDiff =
      $grpc.ClientMethod<$0.AgentGitDiffRequest, $0.JsonResponse>(
          '/maidcafe.daemon.v1.DaemonService/AgentGitDiff',
          ($0.AgentGitDiffRequest value) => value.writeToBuffer(),
          $0.JsonResponse.fromBuffer);
  static final _$agentHooks = $grpc.ClientMethod<$0.JsonBody, $0.JsonResponse>(
      '/maidcafe.daemon.v1.DaemonService/AgentHooks',
      ($0.JsonBody value) => value.writeToBuffer(),
      $0.JsonResponse.fromBuffer);
  static final _$streamEvents =
      $grpc.ClientMethod<$0.StreamEventsRequest, $0.StreamEvent>(
          '/maidcafe.daemon.v1.DaemonService/StreamEvents',
          ($0.StreamEventsRequest value) => value.writeToBuffer(),
          $0.StreamEvent.fromBuffer);
}

@$pb.GrpcServiceName('maidcafe.daemon.v1.DaemonService')
abstract class DaemonServiceBase extends $grpc.Service {
  $core.String get $name => 'maidcafe.daemon.v1.DaemonService';

  DaemonServiceBase() {
    $addMethod($grpc.ServiceMethod<$0.ApiRequest, $0.ApiResponse>(
        'Invoke',
        invoke_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.ApiRequest.fromBuffer(value),
        ($0.ApiResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.HealthResponse>(
        'Health',
        health_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.HealthResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.InfoRequest, $0.InfoResponse>(
        'Info',
        info_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.InfoRequest.fromBuffer(value),
        ($0.InfoResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'GetConfig',
        getConfig_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'PatchConfig',
        patchConfig_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.NotifyRequest, $0.JsonResponse>(
        'Notify',
        notify_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.NotifyRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'TestNotification',
        testNotification_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'Metrics',
        metrics_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'HealthReport',
        healthReport_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.MetricsHistoryRequest, $0.JsonResponse>(
        'MetricsHistory',
        metricsHistory_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.MetricsHistoryRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'Containers',
        containers_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'ContainerInspect',
        containerInspect_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'ContainerStats',
        containerStats_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ContainerLogsRequest, $0.JsonResponse>(
        'ContainerLogs',
        containerLogs_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.ContainerLogsRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'ContainerUpdateCheck',
        containerUpdateCheck_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'ContainerUpdates',
        containerUpdates_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'Images',
        images_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ProcessesRequest, $0.JsonResponse>(
        'Processes',
        processes_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.ProcessesRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'Systemd',
        systemd_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'DatabaseMetrics',
        databaseMetrics_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'Runtimes',
        runtimes_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'WatchedProcesses',
        watchedProcesses_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.WatchedProcessRequest, $0.JsonResponse>(
        'AddWatchedProcess',
        addWatchedProcess_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.WatchedProcessRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.NameRequest, $0.JsonResponse>(
        'RemoveWatchedProcess',
        removeWatchedProcess_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.NameRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ProcessHistoryRequest, $0.JsonResponse>(
        'ProcessHistory',
        processHistory_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.ProcessHistoryRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'SelfUpdateStatus',
        selfUpdateStatus_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ActionRequest, $0.JsonResponse>(
        'InvokeAction',
        invokeAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.ActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ActionRequest, $0.JsonResponse>(
        'InvokeWebhook',
        invokeWebhook_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.ActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ContainerActionRequest, $0.JsonResponse>(
        'ContainerAction',
        containerAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.ContainerActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.KillProcessRequest, $0.JsonResponse>(
        'KillProcess',
        killProcess_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.KillProcessRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.SystemdActionRequest, $0.JsonResponse>(
        'SystemdAction',
        systemdAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.SystemdActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.PackageActionRequest, $0.JsonResponse>(
        'PackageAction',
        packageAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.PackageActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.FirewallActionRequest, $0.JsonResponse>(
        'FirewallAction',
        firewallAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.FirewallActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ComposeActionRequest, $0.JsonResponse>(
        'ComposeAction',
        composeAction_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.ComposeActionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'ListTasks',
        listTasks_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.GetTaskRequest, $0.JsonResponse>(
        'GetTask',
        getTask_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.GetTaskRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'CancelTask',
        cancelTask_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'ComposeStacks',
        composeStacks_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'ScanComposeStacks',
        scanComposeStacks_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.ProjectRequest, $0.JsonResponse>(
        'RemoveComposeStack',
        removeComposeStack_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.ProjectRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.LimitRequest, $0.JsonResponse>(
        'ListAudit',
        listAudit_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.LimitRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'ClearAudit',
        clearAudit_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'FileRoots',
        fileRoots_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.PathRequest, $0.JsonResponse>(
        'FileList',
        fileList_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.PathRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.FileStatRequest, $0.JsonResponse>(
        'FileStat',
        fileStat_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.FileStatRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileRead',
        fileRead_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod(
        $grpc.ServiceMethod<$0.FileContentRequest, $0.FileContentResponse>(
            'FileContent',
            fileContent_Pre,
            false,
            false,
            ($core.List<$core.int> value) =>
                $0.FileContentRequest.fromBuffer(value),
            ($0.FileContentResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.FileWriteContentRequest, $0.JsonResponse>(
        'FileWriteContent',
        fileWriteContent_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.FileWriteContentRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileWrite',
        fileWrite_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileMkdir',
        fileMkdir_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileMove',
        fileMove_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileCopy',
        fileCopy_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'FileDelete',
        fileDelete_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod(
        $grpc.ServiceMethod<$0.TerminalClientMessage, $0.TerminalServerMessage>(
            'Terminal',
            terminal,
            true,
            true,
            ($core.List<$core.int> value) =>
                $0.TerminalClientMessage.fromBuffer(value),
            ($0.TerminalServerMessage value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.TerminalSessionsRequest, $0.JsonResponse>(
        'TerminalSessions',
        terminalSessions_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.TerminalSessionsRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod(
        $grpc.ServiceMethod<$0.KillTerminalSessionRequest, $0.JsonResponse>(
            'KillTerminalSession',
            killTerminalSession_Pre,
            false,
            false,
            ($core.List<$core.int> value) =>
                $0.KillTerminalSessionRequest.fromBuffer(value),
            ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'AgentHealth',
        agentHealth_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod(
        $grpc.ServiceMethod<$0.AgentCapabilitiesRequest, $0.JsonResponse>(
            'AgentCapabilities',
            agentCapabilities_Pre,
            false,
            false,
            ($core.List<$core.int> value) =>
                $0.AgentCapabilitiesRequest.fromBuffer(value),
            ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.Empty, $0.JsonResponse>(
        'AgentPermissions',
        agentPermissions_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.Empty.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentSessionsRequest, $0.JsonResponse>(
        'AgentSessions',
        agentSessions_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentSessionsRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'AgentStart',
        agentStart_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentSessionGet',
        agentSessionGet_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentSessionDelete',
        agentSessionDelete_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentArchive',
        agentArchive_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentUnarchive',
        agentUnarchive_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentAck',
        agentAck_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentQueueClear',
        agentQueueClear_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentPermissionRequest, $0.JsonResponse>(
        'AgentPermissionRespond',
        agentPermissionRespond_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentPermissionRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentEventsRequest, $0.JsonResponse>(
        'AgentEvents',
        agentEvents_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentEventsRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentEventsStreamRequest, $0.StreamEvent>(
        'AgentEventsStream',
        agentEventsStream_Pre,
        false,
        true,
        ($core.List<$core.int> value) =>
            $0.AgentEventsStreamRequest.fromBuffer(value),
        ($0.StreamEvent value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentBodyRequest, $0.JsonResponse>(
        'AgentInput',
        agentInput_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.AgentBodyRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentBodyRequest, $0.JsonResponse>(
        'AgentKeys',
        agentKeys_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.AgentBodyRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentAbort',
        agentAbort_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentBodyRequest, $0.JsonResponse>(
        'AgentConfig',
        agentConfig_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.AgentBodyRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentCommands',
        agentCommands_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentFsListRequest, $0.JsonResponse>(
        'AgentFsList',
        agentFsList_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentFsListRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentFsCompleteRequest, $0.JsonResponse>(
        'AgentFsComplete',
        agentFsComplete_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentFsCompleteRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentCompleteRequest, $0.JsonResponse>(
        'AgentComplete',
        agentComplete_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentCompleteRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentPreviewRequest, $0.JsonResponse>(
        'AgentPreview',
        agentPreview_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentPreviewRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentBodyRequest, $0.JsonResponse>(
        'AgentUpload',
        agentUpload_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.AgentBodyRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.IdRequest, $0.JsonResponse>(
        'AgentGitStatus',
        agentGitStatus_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.IdRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.AgentGitDiffRequest, $0.JsonResponse>(
        'AgentGitDiff',
        agentGitDiff_Pre,
        false,
        false,
        ($core.List<$core.int> value) =>
            $0.AgentGitDiffRequest.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.JsonBody, $0.JsonResponse>(
        'AgentHooks',
        agentHooks_Pre,
        false,
        false,
        ($core.List<$core.int> value) => $0.JsonBody.fromBuffer(value),
        ($0.JsonResponse value) => value.writeToBuffer()));
    $addMethod($grpc.ServiceMethod<$0.StreamEventsRequest, $0.StreamEvent>(
        'StreamEvents',
        streamEvents_Pre,
        false,
        true,
        ($core.List<$core.int> value) =>
            $0.StreamEventsRequest.fromBuffer(value),
        ($0.StreamEvent value) => value.writeToBuffer()));
  }

  $async.Future<$0.ApiResponse> invoke_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.ApiRequest> $request) async {
    return invoke($call, await $request);
  }

  $async.Future<$0.ApiResponse> invoke(
      $grpc.ServiceCall call, $0.ApiRequest request);

  $async.Future<$0.HealthResponse> health_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return health($call, await $request);
  }

  $async.Future<$0.HealthResponse> health(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.InfoResponse> info_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.InfoRequest> $request) async {
    return info($call, await $request);
  }

  $async.Future<$0.InfoResponse> info(
      $grpc.ServiceCall call, $0.InfoRequest request);

  $async.Future<$0.JsonResponse> getConfig_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return getConfig($call, await $request);
  }

  $async.Future<$0.JsonResponse> getConfig(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> patchConfig_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return patchConfig($call, await $request);
  }

  $async.Future<$0.JsonResponse> patchConfig(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> notify_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.NotifyRequest> $request) async {
    return notify($call, await $request);
  }

  $async.Future<$0.JsonResponse> notify(
      $grpc.ServiceCall call, $0.NotifyRequest request);

  $async.Future<$0.JsonResponse> testNotification_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return testNotification($call, await $request);
  }

  $async.Future<$0.JsonResponse> testNotification(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> metrics_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return metrics($call, await $request);
  }

  $async.Future<$0.JsonResponse> metrics(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> healthReport_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return healthReport($call, await $request);
  }

  $async.Future<$0.JsonResponse> healthReport(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> metricsHistory_Pre($grpc.ServiceCall $call,
      $async.Future<$0.MetricsHistoryRequest> $request) async {
    return metricsHistory($call, await $request);
  }

  $async.Future<$0.JsonResponse> metricsHistory(
      $grpc.ServiceCall call, $0.MetricsHistoryRequest request);

  $async.Future<$0.JsonResponse> containers_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return containers($call, await $request);
  }

  $async.Future<$0.JsonResponse> containers(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> containerInspect_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return containerInspect($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerInspect(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> containerStats_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return containerStats($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerStats(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> containerLogs_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ContainerLogsRequest> $request) async {
    return containerLogs($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerLogs(
      $grpc.ServiceCall call, $0.ContainerLogsRequest request);

  $async.Future<$0.JsonResponse> containerUpdateCheck_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return containerUpdateCheck($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerUpdateCheck(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> containerUpdates_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return containerUpdates($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerUpdates(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> images_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return images($call, await $request);
  }

  $async.Future<$0.JsonResponse> images(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> processes_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ProcessesRequest> $request) async {
    return processes($call, await $request);
  }

  $async.Future<$0.JsonResponse> processes(
      $grpc.ServiceCall call, $0.ProcessesRequest request);

  $async.Future<$0.JsonResponse> systemd_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return systemd($call, await $request);
  }

  $async.Future<$0.JsonResponse> systemd(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> databaseMetrics_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return databaseMetrics($call, await $request);
  }

  $async.Future<$0.JsonResponse> databaseMetrics(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> runtimes_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return runtimes($call, await $request);
  }

  $async.Future<$0.JsonResponse> runtimes(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> watchedProcesses_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return watchedProcesses($call, await $request);
  }

  $async.Future<$0.JsonResponse> watchedProcesses(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> addWatchedProcess_Pre($grpc.ServiceCall $call,
      $async.Future<$0.WatchedProcessRequest> $request) async {
    return addWatchedProcess($call, await $request);
  }

  $async.Future<$0.JsonResponse> addWatchedProcess(
      $grpc.ServiceCall call, $0.WatchedProcessRequest request);

  $async.Future<$0.JsonResponse> removeWatchedProcess_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.NameRequest> $request) async {
    return removeWatchedProcess($call, await $request);
  }

  $async.Future<$0.JsonResponse> removeWatchedProcess(
      $grpc.ServiceCall call, $0.NameRequest request);

  $async.Future<$0.JsonResponse> processHistory_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ProcessHistoryRequest> $request) async {
    return processHistory($call, await $request);
  }

  $async.Future<$0.JsonResponse> processHistory(
      $grpc.ServiceCall call, $0.ProcessHistoryRequest request);

  $async.Future<$0.JsonResponse> selfUpdateStatus_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return selfUpdateStatus($call, await $request);
  }

  $async.Future<$0.JsonResponse> selfUpdateStatus(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> invokeAction_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.ActionRequest> $request) async {
    return invokeAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> invokeAction(
      $grpc.ServiceCall call, $0.ActionRequest request);

  $async.Future<$0.JsonResponse> invokeWebhook_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.ActionRequest> $request) async {
    return invokeWebhook($call, await $request);
  }

  $async.Future<$0.JsonResponse> invokeWebhook(
      $grpc.ServiceCall call, $0.ActionRequest request);

  $async.Future<$0.JsonResponse> containerAction_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ContainerActionRequest> $request) async {
    return containerAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> containerAction(
      $grpc.ServiceCall call, $0.ContainerActionRequest request);

  $async.Future<$0.JsonResponse> killProcess_Pre($grpc.ServiceCall $call,
      $async.Future<$0.KillProcessRequest> $request) async {
    return killProcess($call, await $request);
  }

  $async.Future<$0.JsonResponse> killProcess(
      $grpc.ServiceCall call, $0.KillProcessRequest request);

  $async.Future<$0.JsonResponse> systemdAction_Pre($grpc.ServiceCall $call,
      $async.Future<$0.SystemdActionRequest> $request) async {
    return systemdAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> systemdAction(
      $grpc.ServiceCall call, $0.SystemdActionRequest request);

  $async.Future<$0.JsonResponse> packageAction_Pre($grpc.ServiceCall $call,
      $async.Future<$0.PackageActionRequest> $request) async {
    return packageAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> packageAction(
      $grpc.ServiceCall call, $0.PackageActionRequest request);

  $async.Future<$0.JsonResponse> firewallAction_Pre($grpc.ServiceCall $call,
      $async.Future<$0.FirewallActionRequest> $request) async {
    return firewallAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> firewallAction(
      $grpc.ServiceCall call, $0.FirewallActionRequest request);

  $async.Future<$0.JsonResponse> composeAction_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ComposeActionRequest> $request) async {
    return composeAction($call, await $request);
  }

  $async.Future<$0.JsonResponse> composeAction(
      $grpc.ServiceCall call, $0.ComposeActionRequest request);

  $async.Future<$0.JsonResponse> listTasks_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return listTasks($call, await $request);
  }

  $async.Future<$0.JsonResponse> listTasks(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> getTask_Pre($grpc.ServiceCall $call,
      $async.Future<$0.GetTaskRequest> $request) async {
    return getTask($call, await $request);
  }

  $async.Future<$0.JsonResponse> getTask(
      $grpc.ServiceCall call, $0.GetTaskRequest request);

  $async.Future<$0.JsonResponse> cancelTask_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return cancelTask($call, await $request);
  }

  $async.Future<$0.JsonResponse> cancelTask(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> composeStacks_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return composeStacks($call, await $request);
  }

  $async.Future<$0.JsonResponse> composeStacks(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> scanComposeStacks_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return scanComposeStacks($call, await $request);
  }

  $async.Future<$0.JsonResponse> scanComposeStacks(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> removeComposeStack_Pre($grpc.ServiceCall $call,
      $async.Future<$0.ProjectRequest> $request) async {
    return removeComposeStack($call, await $request);
  }

  $async.Future<$0.JsonResponse> removeComposeStack(
      $grpc.ServiceCall call, $0.ProjectRequest request);

  $async.Future<$0.JsonResponse> listAudit_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.LimitRequest> $request) async {
    return listAudit($call, await $request);
  }

  $async.Future<$0.JsonResponse> listAudit(
      $grpc.ServiceCall call, $0.LimitRequest request);

  $async.Future<$0.JsonResponse> clearAudit_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return clearAudit($call, await $request);
  }

  $async.Future<$0.JsonResponse> clearAudit(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> fileRoots_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return fileRoots($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileRoots(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> fileList_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.PathRequest> $request) async {
    return fileList($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileList(
      $grpc.ServiceCall call, $0.PathRequest request);

  $async.Future<$0.JsonResponse> fileStat_Pre($grpc.ServiceCall $call,
      $async.Future<$0.FileStatRequest> $request) async {
    return fileStat($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileStat(
      $grpc.ServiceCall call, $0.FileStatRequest request);

  $async.Future<$0.JsonResponse> fileRead_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileRead($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileRead(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.FileContentResponse> fileContent_Pre($grpc.ServiceCall $call,
      $async.Future<$0.FileContentRequest> $request) async {
    return fileContent($call, await $request);
  }

  $async.Future<$0.FileContentResponse> fileContent(
      $grpc.ServiceCall call, $0.FileContentRequest request);

  $async.Future<$0.JsonResponse> fileWriteContent_Pre($grpc.ServiceCall $call,
      $async.Future<$0.FileWriteContentRequest> $request) async {
    return fileWriteContent($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileWriteContent(
      $grpc.ServiceCall call, $0.FileWriteContentRequest request);

  $async.Future<$0.JsonResponse> fileWrite_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileWrite($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileWrite(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> fileMkdir_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileMkdir($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileMkdir(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> fileMove_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileMove($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileMove(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> fileCopy_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileCopy($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileCopy(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> fileDelete_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return fileDelete($call, await $request);
  }

  $async.Future<$0.JsonResponse> fileDelete(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Stream<$0.TerminalServerMessage> terminal(
      $grpc.ServiceCall call, $async.Stream<$0.TerminalClientMessage> request);

  $async.Future<$0.JsonResponse> terminalSessions_Pre($grpc.ServiceCall $call,
      $async.Future<$0.TerminalSessionsRequest> $request) async {
    return terminalSessions($call, await $request);
  }

  $async.Future<$0.JsonResponse> terminalSessions(
      $grpc.ServiceCall call, $0.TerminalSessionsRequest request);

  $async.Future<$0.JsonResponse> killTerminalSession_Pre(
      $grpc.ServiceCall $call,
      $async.Future<$0.KillTerminalSessionRequest> $request) async {
    return killTerminalSession($call, await $request);
  }

  $async.Future<$0.JsonResponse> killTerminalSession(
      $grpc.ServiceCall call, $0.KillTerminalSessionRequest request);

  $async.Future<$0.JsonResponse> agentHealth_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return agentHealth($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentHealth(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> agentCapabilities_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentCapabilitiesRequest> $request) async {
    return agentCapabilities($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentCapabilities(
      $grpc.ServiceCall call, $0.AgentCapabilitiesRequest request);

  $async.Future<$0.JsonResponse> agentPermissions_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.Empty> $request) async {
    return agentPermissions($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentPermissions(
      $grpc.ServiceCall call, $0.Empty request);

  $async.Future<$0.JsonResponse> agentSessions_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentSessionsRequest> $request) async {
    return agentSessions($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentSessions(
      $grpc.ServiceCall call, $0.AgentSessionsRequest request);

  $async.Future<$0.JsonResponse> agentStart_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return agentStart($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentStart(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Future<$0.JsonResponse> agentSessionGet_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentSessionGet($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentSessionGet(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentSessionDelete_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentSessionDelete($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentSessionDelete(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentArchive_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentArchive($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentArchive(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentUnarchive_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentUnarchive($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentUnarchive(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentAck_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentAck($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentAck(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentQueueClear_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentQueueClear($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentQueueClear(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentPermissionRespond_Pre(
      $grpc.ServiceCall $call,
      $async.Future<$0.AgentPermissionRequest> $request) async {
    return agentPermissionRespond($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentPermissionRespond(
      $grpc.ServiceCall call, $0.AgentPermissionRequest request);

  $async.Future<$0.JsonResponse> agentEvents_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentEventsRequest> $request) async {
    return agentEvents($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentEvents(
      $grpc.ServiceCall call, $0.AgentEventsRequest request);

  $async.Stream<$0.StreamEvent> agentEventsStream_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentEventsStreamRequest> $request) async* {
    yield* agentEventsStream($call, await $request);
  }

  $async.Stream<$0.StreamEvent> agentEventsStream(
      $grpc.ServiceCall call, $0.AgentEventsStreamRequest request);

  $async.Future<$0.JsonResponse> agentInput_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentBodyRequest> $request) async {
    return agentInput($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentInput(
      $grpc.ServiceCall call, $0.AgentBodyRequest request);

  $async.Future<$0.JsonResponse> agentKeys_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentBodyRequest> $request) async {
    return agentKeys($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentKeys(
      $grpc.ServiceCall call, $0.AgentBodyRequest request);

  $async.Future<$0.JsonResponse> agentAbort_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentAbort($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentAbort(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentConfig_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentBodyRequest> $request) async {
    return agentConfig($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentConfig(
      $grpc.ServiceCall call, $0.AgentBodyRequest request);

  $async.Future<$0.JsonResponse> agentCommands_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentCommands($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentCommands(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentFsList_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentFsListRequest> $request) async {
    return agentFsList($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentFsList(
      $grpc.ServiceCall call, $0.AgentFsListRequest request);

  $async.Future<$0.JsonResponse> agentFsComplete_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentFsCompleteRequest> $request) async {
    return agentFsComplete($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentFsComplete(
      $grpc.ServiceCall call, $0.AgentFsCompleteRequest request);

  $async.Future<$0.JsonResponse> agentComplete_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentCompleteRequest> $request) async {
    return agentComplete($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentComplete(
      $grpc.ServiceCall call, $0.AgentCompleteRequest request);

  $async.Future<$0.JsonResponse> agentPreview_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentPreviewRequest> $request) async {
    return agentPreview($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentPreview(
      $grpc.ServiceCall call, $0.AgentPreviewRequest request);

  $async.Future<$0.JsonResponse> agentUpload_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentBodyRequest> $request) async {
    return agentUpload($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentUpload(
      $grpc.ServiceCall call, $0.AgentBodyRequest request);

  $async.Future<$0.JsonResponse> agentGitStatus_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.IdRequest> $request) async {
    return agentGitStatus($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentGitStatus(
      $grpc.ServiceCall call, $0.IdRequest request);

  $async.Future<$0.JsonResponse> agentGitDiff_Pre($grpc.ServiceCall $call,
      $async.Future<$0.AgentGitDiffRequest> $request) async {
    return agentGitDiff($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentGitDiff(
      $grpc.ServiceCall call, $0.AgentGitDiffRequest request);

  $async.Future<$0.JsonResponse> agentHooks_Pre(
      $grpc.ServiceCall $call, $async.Future<$0.JsonBody> $request) async {
    return agentHooks($call, await $request);
  }

  $async.Future<$0.JsonResponse> agentHooks(
      $grpc.ServiceCall call, $0.JsonBody request);

  $async.Stream<$0.StreamEvent> streamEvents_Pre($grpc.ServiceCall $call,
      $async.Future<$0.StreamEventsRequest> $request) async* {
    yield* streamEvents($call, await $request);
  }

  $async.Stream<$0.StreamEvent> streamEvents(
      $grpc.ServiceCall call, $0.StreamEventsRequest request);
}
