import 'dart:typed_data';

/// One HTTP-equivalent response returned by the daemon's gRPC gateway.
class MaidCafeGrpcResult {
  const MaidCafeGrpcResult({
    required this.status,
    required this.body,
    this.headers = const {},
  });

  final int status;
  final Uint8List body;
  final Map<String, String> headers;
}

/// One SSE-shaped frame delivered over a gRPC server stream.
class MaidCafeGrpcEvent {
  const MaidCafeGrpcEvent({required this.event, required this.data});

  final String event;
  final Uint8List data;
}

/// Transport-neutral view of the daemon's gRPC API used by MaidKit.
///
/// The concrete IO implementation talks HTTP/2 gRPC to the daemon's TCP
/// listener (h2c) or TLS endpoint; the web stub returns null so the existing
/// HTTP/SSE path stays in use on browsers.
abstract class MaidCafeGrpcTransport {
  Future<Map<String, dynamic>> health({String? secret});

  Future<MaidCafeGrpcResult> invoke({
    required String method,
    required String path,
    Map<String, String>? query,
    Uint8List? body,
    String? contentType,
    String? invokedBy,
    Map<String, String>? headers,
    String? secret,
  });

  Stream<MaidCafeGrpcEvent> streamEvents({
    List<String>? events,
    int? processesLimit,
    String? secret,
  });

  Stream<MaidCafeGrpcEvent> agentEventsStream({
    required String id,
    int since = 0,
    String? secret,
  });

  Future<void> close();
}

/// Normalized transport failure from the gRPC layer, so callers do not need
/// to import package:grpc (which is unavailable on web builds).
class MaidCafeGrpcException implements Exception {
  const MaidCafeGrpcException(
    this.message, {
    this.unauthenticated = false,
    this.unimplemented = false,
    this.unavailable = false,
  });

  final String message;
  final bool unauthenticated;
  final bool unimplemented;
  final bool unavailable;

  @override
  String toString() => 'MaidCafeGrpcException: $message';
}
