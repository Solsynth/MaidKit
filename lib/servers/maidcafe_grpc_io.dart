import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:grpc/grpc.dart';

import '../generated/daemon.pb.dart' as pb;
import '../generated/daemon.pbgrpc.dart' as pbgrpc;
import 'maidcafe_grpc_base.dart';

/// IO implementation of the daemon's gRPC transport (HTTP/2 over TCP, h2c in
/// plaintext). It carries every HTTP-equivalent call through the daemon's
/// `Invoke` gateway and uses the native streaming RPCs for SSE feeds.
class MaidCafeGrpcIoTransport implements MaidCafeGrpcTransport {
  MaidCafeGrpcIoTransport._(this._channel, this._client);

  final ClientChannel _channel;
  final pbgrpc.DaemonServiceClient _client;

  static const _defaultTimeout = Duration(seconds: 20);

  MaidCafeGrpcException _mapGrpcError(GrpcError error) => MaidCafeGrpcException(
    error.message ?? error.toString(),
    unauthenticated: error.code == StatusCode.unauthenticated,
    unimplemented: error.code == StatusCode.unimplemented,
    unavailable: error.code == StatusCode.unavailable,
  );

  CallOptions _options(String? secret, {Duration? timeout}) {
    final trimmed = secret?.trim() ?? '';
    return CallOptions(
      metadata: trimmed.isEmpty
          ? null
          : <String, String>{'authorization': 'Bearer $trimmed'},
      timeout: timeout,
    );
  }

  @override
  Future<Map<String, dynamic>> health({String? secret}) async {
    final pb.HealthResponse response;
    try {
      response = await _client.health(
        pb.Empty(),
        options: _options(secret, timeout: const Duration(seconds: 2)),
      );
    } on GrpcError catch (error) {
      throw _mapGrpcError(error);
    }
    return <String, dynamic>{
      'ok': response.ok,
      'mode': response.mode,
      'id': response.id,
      'version': response.version,
      'transport': response.transport,
    };
  }

  @override
  Future<MaidCafeGrpcResult> invoke({
    required String method,
    required String path,
    Map<String, String>? query,
    Uint8List? body,
    String? contentType,
    String? invokedBy,
    Map<String, String>? headers,
    String? secret,
  }) async {
    final request = pb.ApiRequest(
      method: method,
      path: path,
      query: query?.entries,
      body: body,
      contentType: contentType,
      invokedBy: invokedBy,
      headers: headers?.entries,
    );
    final pb.ApiResponse response;
    try {
      response = await _client.invoke(
        request,
        options: _options(secret, timeout: _defaultTimeout),
      );
    } on GrpcError catch (error) {
      throw _mapGrpcError(error);
    }
    return MaidCafeGrpcResult(
      status: response.status,
      body: Uint8List.fromList(response.body),
      headers: Map<String, String>.from(response.headers),
    );
  }

  @override
  Stream<MaidCafeGrpcEvent> streamEvents({
    List<String>? events,
    int? processesLimit,
    String? secret,
  }) async* {
    final request = pb.StreamEventsRequest(
      events: events ?? const <String>[],
      processesLimit: processesLimit == null ? '' : '$processesLimit',
    );
    try {
      final stream = _client.streamEvents(request, options: _options(secret));
      await for (final frame in stream) {
        yield MaidCafeGrpcEvent(
          event: frame.event,
          data: Uint8List.fromList(frame.data),
        );
      }
    } on GrpcError catch (error) {
      throw _mapGrpcError(error);
    }
  }

  @override
  Stream<MaidCafeGrpcEvent> agentEventsStream({
    required String id,
    int since = 0,
    String? secret,
  }) async* {
    final request = pb.AgentEventsStreamRequest(
      id: id,
      since: since > 0 ? '$since' : '',
    );
    try {
      final stream = _client.agentEventsStream(
        request,
        options: _options(secret),
      );
      await for (final frame in stream) {
        yield MaidCafeGrpcEvent(
          event: frame.event,
          data: Uint8List.fromList(frame.data),
        );
      }
    } on GrpcError catch (error) {
      throw _mapGrpcError(error);
    }
  }

  @override
  Future<void> close() => _channel.shutdown();
}

/// Dials the daemon's gRPC listener. The channel is lazy; the caller probes
/// with [MaidCafeGrpcTransport.health] and falls back to HTTP when the daemon
/// predates the gRPC service.
Future<MaidCafeGrpcTransport?> connectMaidCafeGrpc({
  required String host,
  required int port,
  bool useTls = false,
}) async {
  if (host.trim().isEmpty || port <= 0) return null;
  final options = ChannelOptions(
    credentials: useTls
        ? const ChannelCredentials.secure()
        : const ChannelCredentials.insecure(),
    // `connectionTimeout` is how long one connection is reused before the next
    // call makes the client replace it; at a few seconds every later call sends
    // a client GOAWAY and the connection churns. Only the dial is bounded here.
    connectTimeout: const Duration(seconds: 4),
  );
  final channel = ClientChannel(host.trim(), port: port, options: options);
  return MaidCafeGrpcIoTransport._(
    channel,
    pbgrpc.DaemonServiceClient(channel),
  );
}

/// Decodes a `JsonResponse`/`ApiResponse` body as a JSON object map.
Map<String, dynamic> decodeMaidCafeGrpcJson(List<int> bytes) {
  final decoded = jsonDecode(utf8.decode(bytes));
  if (decoded is! Map) {
    throw const FormatException('MaidCafe returned an invalid response.');
  }
  return decoded.map((key, value) => MapEntry(key.toString(), value));
}
