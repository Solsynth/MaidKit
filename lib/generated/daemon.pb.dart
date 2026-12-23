// This is a generated file - do not edit.
//
// Generated from daemon.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:fixnum/fixnum.dart' as $fixnum;
import 'package:protobuf/protobuf.dart' as $pb;

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

class Empty extends $pb.GeneratedMessage {
  factory Empty() => Empty._();

  Empty._();

  factory Empty.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      Empty()..mergeFromBuffer(data, registry);
  factory Empty.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      Empty()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'Empty',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: Empty.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  Empty clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  Empty copyWith(void Function(Empty) updates) =>
      super.copyWith((message) => updates(message as Empty)) as Empty;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use Empty() / Empty.new instead')
  static Empty create() => Empty._();
  static $pb.GeneratedMessage $_createMessage() => Empty._();
  @$core.override
  Empty createEmptyInstance() => Empty._();
  @$core.pragma('dart2js:noInline')
  static Empty getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<Empty>(Empty.$_createMessage);
  static Empty? _defaultInstance;
}

class ApiRequest extends $pb.GeneratedMessage {
  factory ApiRequest({
    $core.String? method,
    $core.String? path,
    $core.Iterable<$core.MapEntry<$core.String, $core.String>>? query,
    $core.List<$core.int>? body,
    $core.String? contentType,
    $core.String? invokedBy,
    $core.Iterable<$core.MapEntry<$core.String, $core.String>>? headers,
  }) {
    final result = ApiRequest._();
    if (method != null) result.method = method;
    if (path != null) result.path = path;
    if (query != null) result.query.addEntries(query);
    if (body != null) result.body = body;
    if (contentType != null) result.contentType = contentType;
    if (invokedBy != null) result.invokedBy = invokedBy;
    if (headers != null) result.headers.addEntries(headers);
    return result;
  }

  ApiRequest._();

  factory ApiRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ApiRequest()..mergeFromBuffer(data, registry);
  factory ApiRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ApiRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ApiRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ApiRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'method')
    ..aOS(2, _omitFieldNames ? '' : 'path')
    ..m<$core.String, $core.String>(3, _omitFieldNames ? '' : 'query',
        entryClassName: 'ApiRequest.QueryEntry',
        keyFieldType: $pb.PbFieldType.OS,
        valueFieldType: $pb.PbFieldType.OS,
        packageName: const $pb.PackageName('maidcafe.daemon.v1'))
    ..a<$core.List<$core.int>>(
        4, _omitFieldNames ? '' : 'body', $pb.PbFieldType.OY)
    ..aOS(5, _omitFieldNames ? '' : 'contentType')
    ..aOS(6, _omitFieldNames ? '' : 'invokedBy')
    ..m<$core.String, $core.String>(7, _omitFieldNames ? '' : 'headers',
        entryClassName: 'ApiRequest.HeadersEntry',
        keyFieldType: $pb.PbFieldType.OS,
        valueFieldType: $pb.PbFieldType.OS,
        packageName: const $pb.PackageName('maidcafe.daemon.v1'))
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ApiRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ApiRequest copyWith(void Function(ApiRequest) updates) =>
      super.copyWith((message) => updates(message as ApiRequest)) as ApiRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ApiRequest() / ApiRequest.new instead')
  static ApiRequest create() => ApiRequest._();
  static $pb.GeneratedMessage $_createMessage() => ApiRequest._();
  @$core.override
  ApiRequest createEmptyInstance() => ApiRequest._();
  @$core.pragma('dart2js:noInline')
  static ApiRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ApiRequest>(ApiRequest.$_createMessage);
  static ApiRequest? _defaultInstance;

  /// GET, POST, PUT, PATCH or DELETE.
  @$pb.TagNumber(1)
  $core.String get method => $_getSZ(0);
  @$pb.TagNumber(1)
  set method($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasMethod() => $_has(0);
  @$pb.TagNumber(1)
  void clearMethod() => $_clearField(1);

  /// HTTP path, without query parameters.
  @$pb.TagNumber(2)
  $core.String get path => $_getSZ(1);
  @$pb.TagNumber(2)
  set path($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPath() => $_has(1);
  @$pb.TagNumber(2)
  void clearPath() => $_clearField(2);

  @$pb.TagNumber(3)
  $pb.PbMap<$core.String, $core.String> get query => $_getMap(2);

  @$pb.TagNumber(4)
  $core.List<$core.int> get body => $_getN(3);
  @$pb.TagNumber(4)
  set body($core.List<$core.int> value) => $_setBytes(3, value);
  @$pb.TagNumber(4)
  $core.bool hasBody() => $_has(3);
  @$pb.TagNumber(4)
  void clearBody() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.String get contentType => $_getSZ(4);
  @$pb.TagNumber(5)
  set contentType($core.String value) => $_setString(4, value);
  @$pb.TagNumber(5)
  $core.bool hasContentType() => $_has(4);
  @$pb.TagNumber(5)
  void clearContentType() => $_clearField(5);

  /// Sets X-MaidCafe-Invoked-By for actions and native operations.
  @$pb.TagNumber(6)
  $core.String get invokedBy => $_getSZ(5);
  @$pb.TagNumber(6)
  set invokedBy($core.String value) => $_setString(5, value);
  @$pb.TagNumber(6)
  $core.bool hasInvokedBy() => $_has(5);
  @$pb.TagNumber(6)
  void clearInvokedBy() => $_clearField(6);

  /// Extra request headers (e.g. x-maidcafe-signature for webhooks).
  @$pb.TagNumber(7)
  $pb.PbMap<$core.String, $core.String> get headers => $_getMap(6);
}

class ApiResponse extends $pb.GeneratedMessage {
  factory ApiResponse({
    $core.int? status,
    $core.List<$core.int>? body,
    $core.Iterable<$core.MapEntry<$core.String, $core.String>>? headers,
  }) {
    final result = ApiResponse._();
    if (status != null) result.status = status;
    if (body != null) result.body = body;
    if (headers != null) result.headers.addEntries(headers);
    return result;
  }

  ApiResponse._();

  factory ApiResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ApiResponse()..mergeFromBuffer(data, registry);
  factory ApiResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ApiResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ApiResponse',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ApiResponse.$_createMessage)
    ..aI(1, _omitFieldNames ? '' : 'status')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'body', $pb.PbFieldType.OY)
    ..m<$core.String, $core.String>(3, _omitFieldNames ? '' : 'headers',
        entryClassName: 'ApiResponse.HeadersEntry',
        keyFieldType: $pb.PbFieldType.OS,
        valueFieldType: $pb.PbFieldType.OS,
        packageName: const $pb.PackageName('maidcafe.daemon.v1'))
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ApiResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ApiResponse copyWith(void Function(ApiResponse) updates) =>
      super.copyWith((message) => updates(message as ApiResponse))
          as ApiResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ApiResponse() / ApiResponse.new instead')
  static ApiResponse create() => ApiResponse._();
  static $pb.GeneratedMessage $_createMessage() => ApiResponse._();
  @$core.override
  ApiResponse createEmptyInstance() => ApiResponse._();
  @$core.pragma('dart2js:noInline')
  static ApiResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ApiResponse>(
          ApiResponse.$_createMessage);
  static ApiResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $core.int get status => $_getIZ(0);
  @$pb.TagNumber(1)
  set status($core.int value) => $_setSignedInt32(0, value);
  @$pb.TagNumber(1)
  $core.bool hasStatus() => $_has(0);
  @$pb.TagNumber(1)
  void clearStatus() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get body => $_getN(1);
  @$pb.TagNumber(2)
  set body($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasBody() => $_has(1);
  @$pb.TagNumber(2)
  void clearBody() => $_clearField(2);

  @$pb.TagNumber(3)
  $pb.PbMap<$core.String, $core.String> get headers => $_getMap(2);
}

class JsonResponse extends $pb.GeneratedMessage {
  factory JsonResponse({
    $core.int? status,
    $core.List<$core.int>? json,
    $core.Iterable<$core.MapEntry<$core.String, $core.String>>? headers,
  }) {
    final result = JsonResponse._();
    if (status != null) result.status = status;
    if (json != null) result.json = json;
    if (headers != null) result.headers.addEntries(headers);
    return result;
  }

  JsonResponse._();

  factory JsonResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      JsonResponse()..mergeFromBuffer(data, registry);
  factory JsonResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      JsonResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'JsonResponse',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: JsonResponse.$_createMessage)
    ..aI(1, _omitFieldNames ? '' : 'status')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..m<$core.String, $core.String>(3, _omitFieldNames ? '' : 'headers',
        entryClassName: 'JsonResponse.HeadersEntry',
        keyFieldType: $pb.PbFieldType.OS,
        valueFieldType: $pb.PbFieldType.OS,
        packageName: const $pb.PackageName('maidcafe.daemon.v1'))
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  JsonResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  JsonResponse copyWith(void Function(JsonResponse) updates) =>
      super.copyWith((message) => updates(message as JsonResponse))
          as JsonResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use JsonResponse() / JsonResponse.new instead')
  static JsonResponse create() => JsonResponse._();
  static $pb.GeneratedMessage $_createMessage() => JsonResponse._();
  @$core.override
  JsonResponse createEmptyInstance() => JsonResponse._();
  @$core.pragma('dart2js:noInline')
  static JsonResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<JsonResponse>(
          JsonResponse.$_createMessage);
  static JsonResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $core.int get status => $_getIZ(0);
  @$pb.TagNumber(1)
  set status($core.int value) => $_setSignedInt32(0, value);
  @$pb.TagNumber(1)
  $core.bool hasStatus() => $_has(0);
  @$pb.TagNumber(1)
  void clearStatus() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get json => $_getN(1);
  @$pb.TagNumber(2)
  set json($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasJson() => $_has(1);
  @$pb.TagNumber(2)
  void clearJson() => $_clearField(2);

  @$pb.TagNumber(3)
  $pb.PbMap<$core.String, $core.String> get headers => $_getMap(2);
}

class JsonBody extends $pb.GeneratedMessage {
  factory JsonBody({
    $core.List<$core.int>? json,
  }) {
    final result = JsonBody._();
    if (json != null) result.json = json;
    return result;
  }

  JsonBody._();

  factory JsonBody.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      JsonBody()..mergeFromBuffer(data, registry);
  factory JsonBody.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      JsonBody()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'JsonBody',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: JsonBody.$_createMessage)
    ..a<$core.List<$core.int>>(
        1, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  JsonBody clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  JsonBody copyWith(void Function(JsonBody) updates) =>
      super.copyWith((message) => updates(message as JsonBody)) as JsonBody;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use JsonBody() / JsonBody.new instead')
  static JsonBody create() => JsonBody._();
  static $pb.GeneratedMessage $_createMessage() => JsonBody._();
  @$core.override
  JsonBody createEmptyInstance() => JsonBody._();
  @$core.pragma('dart2js:noInline')
  static JsonBody getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<JsonBody>(JsonBody.$_createMessage);
  static JsonBody? _defaultInstance;

  @$pb.TagNumber(1)
  $core.List<$core.int> get json => $_getN(0);
  @$pb.TagNumber(1)
  set json($core.List<$core.int> value) => $_setBytes(0, value);
  @$pb.TagNumber(1)
  $core.bool hasJson() => $_has(0);
  @$pb.TagNumber(1)
  void clearJson() => $_clearField(1);
}

class HealthResponse extends $pb.GeneratedMessage {
  factory HealthResponse({
    $core.bool? ok,
    $core.String? mode,
    $core.String? id,
    $core.String? version,
    $core.String? transport,
  }) {
    final result = HealthResponse._();
    if (ok != null) result.ok = ok;
    if (mode != null) result.mode = mode;
    if (id != null) result.id = id;
    if (version != null) result.version = version;
    if (transport != null) result.transport = transport;
    return result;
  }

  HealthResponse._();

  factory HealthResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      HealthResponse()..mergeFromBuffer(data, registry);
  factory HealthResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      HealthResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'HealthResponse',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: HealthResponse.$_createMessage)
    ..aOB(1, _omitFieldNames ? '' : 'ok')
    ..aOS(2, _omitFieldNames ? '' : 'mode')
    ..aOS(3, _omitFieldNames ? '' : 'id')
    ..aOS(4, _omitFieldNames ? '' : 'version')
    ..aOS(5, _omitFieldNames ? '' : 'transport')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  HealthResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  HealthResponse copyWith(void Function(HealthResponse) updates) =>
      super.copyWith((message) => updates(message as HealthResponse))
          as HealthResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use HealthResponse() / HealthResponse.new instead')
  static HealthResponse create() => HealthResponse._();
  static $pb.GeneratedMessage $_createMessage() => HealthResponse._();
  @$core.override
  HealthResponse createEmptyInstance() => HealthResponse._();
  @$core.pragma('dart2js:noInline')
  static HealthResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<HealthResponse>(
          HealthResponse.$_createMessage);
  static HealthResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $core.bool get ok => $_getBF(0);
  @$pb.TagNumber(1)
  set ok($core.bool value) => $_setBool(0, value);
  @$pb.TagNumber(1)
  $core.bool hasOk() => $_has(0);
  @$pb.TagNumber(1)
  void clearOk() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get mode => $_getSZ(1);
  @$pb.TagNumber(2)
  set mode($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasMode() => $_has(1);
  @$pb.TagNumber(2)
  void clearMode() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get id => $_getSZ(2);
  @$pb.TagNumber(3)
  set id($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasId() => $_has(2);
  @$pb.TagNumber(3)
  void clearId() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get version => $_getSZ(3);
  @$pb.TagNumber(4)
  set version($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasVersion() => $_has(3);
  @$pb.TagNumber(4)
  void clearVersion() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.String get transport => $_getSZ(4);
  @$pb.TagNumber(5)
  set transport($core.String value) => $_setString(4, value);
  @$pb.TagNumber(5)
  $core.bool hasTransport() => $_has(4);
  @$pb.TagNumber(5)
  void clearTransport() => $_clearField(5);
}

class InfoRequest extends $pb.GeneratedMessage {
  factory InfoRequest() => InfoRequest._();

  InfoRequest._();

  factory InfoRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      InfoRequest()..mergeFromBuffer(data, registry);
  factory InfoRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      InfoRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'InfoRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: InfoRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  InfoRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  InfoRequest copyWith(void Function(InfoRequest) updates) =>
      super.copyWith((message) => updates(message as InfoRequest))
          as InfoRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use InfoRequest() / InfoRequest.new instead')
  static InfoRequest create() => InfoRequest._();
  static $pb.GeneratedMessage $_createMessage() => InfoRequest._();
  @$core.override
  InfoRequest createEmptyInstance() => InfoRequest._();
  @$core.pragma('dart2js:noInline')
  static InfoRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<InfoRequest>(
          InfoRequest.$_createMessage);
  static InfoRequest? _defaultInstance;
}

/// InfoResponse.json is the loaded-config document produced by
/// internal/daemoninfo: effective configuration, raw config and fragment
/// files, scripts, active modules and socket path. Used by mcc info and by
/// MaidKit instead of reading /etc/maidcafe/config.toml over SSH.
class InfoResponse extends $pb.GeneratedMessage {
  factory InfoResponse({
    $core.List<$core.int>? json,
  }) {
    final result = InfoResponse._();
    if (json != null) result.json = json;
    return result;
  }

  InfoResponse._();

  factory InfoResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      InfoResponse()..mergeFromBuffer(data, registry);
  factory InfoResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      InfoResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'InfoResponse',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: InfoResponse.$_createMessage)
    ..a<$core.List<$core.int>>(
        1, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  InfoResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  InfoResponse copyWith(void Function(InfoResponse) updates) =>
      super.copyWith((message) => updates(message as InfoResponse))
          as InfoResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use InfoResponse() / InfoResponse.new instead')
  static InfoResponse create() => InfoResponse._();
  static $pb.GeneratedMessage $_createMessage() => InfoResponse._();
  @$core.override
  InfoResponse createEmptyInstance() => InfoResponse._();
  @$core.pragma('dart2js:noInline')
  static InfoResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<InfoResponse>(
          InfoResponse.$_createMessage);
  static InfoResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $core.List<$core.int> get json => $_getN(0);
  @$pb.TagNumber(1)
  set json($core.List<$core.int> value) => $_setBytes(0, value);
  @$pb.TagNumber(1)
  $core.bool hasJson() => $_has(0);
  @$pb.TagNumber(1)
  void clearJson() => $_clearField(1);
}

class MetricsHistoryRequest extends $pb.GeneratedMessage {
  factory MetricsHistoryRequest({
    $core.String? from,
    $core.String? to,
    $core.String? before,
    $core.String? limit,
  }) {
    final result = MetricsHistoryRequest._();
    if (from != null) result.from = from;
    if (to != null) result.to = to;
    if (before != null) result.before = before;
    if (limit != null) result.limit = limit;
    return result;
  }

  MetricsHistoryRequest._();

  factory MetricsHistoryRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MetricsHistoryRequest()..mergeFromBuffer(data, registry);
  factory MetricsHistoryRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MetricsHistoryRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'MetricsHistoryRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: MetricsHistoryRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'from')
    ..aOS(2, _omitFieldNames ? '' : 'to')
    ..aOS(3, _omitFieldNames ? '' : 'before')
    ..aOS(4, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MetricsHistoryRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MetricsHistoryRequest copyWith(
          void Function(MetricsHistoryRequest) updates) =>
      super.copyWith((message) => updates(message as MetricsHistoryRequest))
          as MetricsHistoryRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use MetricsHistoryRequest() / MetricsHistoryRequest.new instead')
  static MetricsHistoryRequest create() => MetricsHistoryRequest._();
  static $pb.GeneratedMessage $_createMessage() => MetricsHistoryRequest._();
  @$core.override
  MetricsHistoryRequest createEmptyInstance() => MetricsHistoryRequest._();
  @$core.pragma('dart2js:noInline')
  static MetricsHistoryRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<MetricsHistoryRequest>(
          MetricsHistoryRequest.$_createMessage);
  static MetricsHistoryRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get from => $_getSZ(0);
  @$pb.TagNumber(1)
  set from($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasFrom() => $_has(0);
  @$pb.TagNumber(1)
  void clearFrom() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get to => $_getSZ(1);
  @$pb.TagNumber(2)
  set to($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasTo() => $_has(1);
  @$pb.TagNumber(2)
  void clearTo() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get before => $_getSZ(2);
  @$pb.TagNumber(3)
  set before($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasBefore() => $_has(2);
  @$pb.TagNumber(3)
  void clearBefore() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get limit => $_getSZ(3);
  @$pb.TagNumber(4)
  set limit($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasLimit() => $_has(3);
  @$pb.TagNumber(4)
  void clearLimit() => $_clearField(4);
}

class IdRequest extends $pb.GeneratedMessage {
  factory IdRequest({
    $core.String? id,
  }) {
    final result = IdRequest._();
    if (id != null) result.id = id;
    return result;
  }

  IdRequest._();

  factory IdRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      IdRequest()..mergeFromBuffer(data, registry);
  factory IdRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      IdRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'IdRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: IdRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  IdRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  IdRequest copyWith(void Function(IdRequest) updates) =>
      super.copyWith((message) => updates(message as IdRequest)) as IdRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use IdRequest() / IdRequest.new instead')
  static IdRequest create() => IdRequest._();
  static $pb.GeneratedMessage $_createMessage() => IdRequest._();
  @$core.override
  IdRequest createEmptyInstance() => IdRequest._();
  @$core.pragma('dart2js:noInline')
  static IdRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<IdRequest>(IdRequest.$_createMessage);
  static IdRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);
}

class NameRequest extends $pb.GeneratedMessage {
  factory NameRequest({
    $core.String? name,
  }) {
    final result = NameRequest._();
    if (name != null) result.name = name;
    return result;
  }

  NameRequest._();

  factory NameRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NameRequest()..mergeFromBuffer(data, registry);
  factory NameRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NameRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'NameRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: NameRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NameRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NameRequest copyWith(void Function(NameRequest) updates) =>
      super.copyWith((message) => updates(message as NameRequest))
          as NameRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use NameRequest() / NameRequest.new instead')
  static NameRequest create() => NameRequest._();
  static $pb.GeneratedMessage $_createMessage() => NameRequest._();
  @$core.override
  NameRequest createEmptyInstance() => NameRequest._();
  @$core.pragma('dart2js:noInline')
  static NameRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<NameRequest>(
          NameRequest.$_createMessage);
  static NameRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);
}

class ProjectRequest extends $pb.GeneratedMessage {
  factory ProjectRequest({
    $core.String? project,
  }) {
    final result = ProjectRequest._();
    if (project != null) result.project = project;
    return result;
  }

  ProjectRequest._();

  factory ProjectRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProjectRequest()..mergeFromBuffer(data, registry);
  factory ProjectRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProjectRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ProjectRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ProjectRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'project')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProjectRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProjectRequest copyWith(void Function(ProjectRequest) updates) =>
      super.copyWith((message) => updates(message as ProjectRequest))
          as ProjectRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ProjectRequest() / ProjectRequest.new instead')
  static ProjectRequest create() => ProjectRequest._();
  static $pb.GeneratedMessage $_createMessage() => ProjectRequest._();
  @$core.override
  ProjectRequest createEmptyInstance() => ProjectRequest._();
  @$core.pragma('dart2js:noInline')
  static ProjectRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ProjectRequest>(
          ProjectRequest.$_createMessage);
  static ProjectRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get project => $_getSZ(0);
  @$pb.TagNumber(1)
  set project($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasProject() => $_has(0);
  @$pb.TagNumber(1)
  void clearProject() => $_clearField(1);
}

class PathRequest extends $pb.GeneratedMessage {
  factory PathRequest({
    $core.String? path,
  }) {
    final result = PathRequest._();
    if (path != null) result.path = path;
    return result;
  }

  PathRequest._();

  factory PathRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      PathRequest()..mergeFromBuffer(data, registry);
  factory PathRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      PathRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'PathRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: PathRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'path')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  PathRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  PathRequest copyWith(void Function(PathRequest) updates) =>
      super.copyWith((message) => updates(message as PathRequest))
          as PathRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use PathRequest() / PathRequest.new instead')
  static PathRequest create() => PathRequest._();
  static $pb.GeneratedMessage $_createMessage() => PathRequest._();
  @$core.override
  PathRequest createEmptyInstance() => PathRequest._();
  @$core.pragma('dart2js:noInline')
  static PathRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<PathRequest>(
          PathRequest.$_createMessage);
  static PathRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get path => $_getSZ(0);
  @$pb.TagNumber(1)
  set path($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPath() => $_has(0);
  @$pb.TagNumber(1)
  void clearPath() => $_clearField(1);
}

class LimitRequest extends $pb.GeneratedMessage {
  factory LimitRequest({
    $core.String? limit,
  }) {
    final result = LimitRequest._();
    if (limit != null) result.limit = limit;
    return result;
  }

  LimitRequest._();

  factory LimitRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LimitRequest()..mergeFromBuffer(data, registry);
  factory LimitRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LimitRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'LimitRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: LimitRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LimitRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LimitRequest copyWith(void Function(LimitRequest) updates) =>
      super.copyWith((message) => updates(message as LimitRequest))
          as LimitRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use LimitRequest() / LimitRequest.new instead')
  static LimitRequest create() => LimitRequest._();
  static $pb.GeneratedMessage $_createMessage() => LimitRequest._();
  @$core.override
  LimitRequest createEmptyInstance() => LimitRequest._();
  @$core.pragma('dart2js:noInline')
  static LimitRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<LimitRequest>(
          LimitRequest.$_createMessage);
  static LimitRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get limit => $_getSZ(0);
  @$pb.TagNumber(1)
  set limit($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasLimit() => $_has(0);
  @$pb.TagNumber(1)
  void clearLimit() => $_clearField(1);
}

class ContainerLogsRequest extends $pb.GeneratedMessage {
  factory ContainerLogsRequest({
    $core.String? id,
    $core.String? source,
    $core.String? lines,
  }) {
    final result = ContainerLogsRequest._();
    if (id != null) result.id = id;
    if (source != null) result.source = source;
    if (lines != null) result.lines = lines;
    return result;
  }

  ContainerLogsRequest._();

  factory ContainerLogsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ContainerLogsRequest()..mergeFromBuffer(data, registry);
  factory ContainerLogsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ContainerLogsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ContainerLogsRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ContainerLogsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'source')
    ..aOS(3, _omitFieldNames ? '' : 'lines')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ContainerLogsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ContainerLogsRequest copyWith(void Function(ContainerLogsRequest) updates) =>
      super.copyWith((message) => updates(message as ContainerLogsRequest))
          as ContainerLogsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ContainerLogsRequest() / ContainerLogsRequest.new instead')
  static ContainerLogsRequest create() => ContainerLogsRequest._();
  static $pb.GeneratedMessage $_createMessage() => ContainerLogsRequest._();
  @$core.override
  ContainerLogsRequest createEmptyInstance() => ContainerLogsRequest._();
  @$core.pragma('dart2js:noInline')
  static ContainerLogsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ContainerLogsRequest>(
          ContainerLogsRequest.$_createMessage);
  static ContainerLogsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get source => $_getSZ(1);
  @$pb.TagNumber(2)
  set source($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSource() => $_has(1);
  @$pb.TagNumber(2)
  void clearSource() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get lines => $_getSZ(2);
  @$pb.TagNumber(3)
  set lines($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasLines() => $_has(2);
  @$pb.TagNumber(3)
  void clearLines() => $_clearField(3);
}

class ProcessesRequest extends $pb.GeneratedMessage {
  factory ProcessesRequest({
    $core.String? limit,
  }) {
    final result = ProcessesRequest._();
    if (limit != null) result.limit = limit;
    return result;
  }

  ProcessesRequest._();

  factory ProcessesRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProcessesRequest()..mergeFromBuffer(data, registry);
  factory ProcessesRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProcessesRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ProcessesRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ProcessesRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProcessesRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProcessesRequest copyWith(void Function(ProcessesRequest) updates) =>
      super.copyWith((message) => updates(message as ProcessesRequest))
          as ProcessesRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ProcessesRequest() / ProcessesRequest.new instead')
  static ProcessesRequest create() => ProcessesRequest._();
  static $pb.GeneratedMessage $_createMessage() => ProcessesRequest._();
  @$core.override
  ProcessesRequest createEmptyInstance() => ProcessesRequest._();
  @$core.pragma('dart2js:noInline')
  static ProcessesRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ProcessesRequest>(
          ProcessesRequest.$_createMessage);
  static ProcessesRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get limit => $_getSZ(0);
  @$pb.TagNumber(1)
  set limit($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasLimit() => $_has(0);
  @$pb.TagNumber(1)
  void clearLimit() => $_clearField(1);
}

class WatchedProcessRequest extends $pb.GeneratedMessage {
  factory WatchedProcessRequest({
    $core.String? name,
  }) {
    final result = WatchedProcessRequest._();
    if (name != null) result.name = name;
    return result;
  }

  WatchedProcessRequest._();

  factory WatchedProcessRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      WatchedProcessRequest()..mergeFromBuffer(data, registry);
  factory WatchedProcessRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      WatchedProcessRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'WatchedProcessRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: WatchedProcessRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  WatchedProcessRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  WatchedProcessRequest copyWith(
          void Function(WatchedProcessRequest) updates) =>
      super.copyWith((message) => updates(message as WatchedProcessRequest))
          as WatchedProcessRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use WatchedProcessRequest() / WatchedProcessRequest.new instead')
  static WatchedProcessRequest create() => WatchedProcessRequest._();
  static $pb.GeneratedMessage $_createMessage() => WatchedProcessRequest._();
  @$core.override
  WatchedProcessRequest createEmptyInstance() => WatchedProcessRequest._();
  @$core.pragma('dart2js:noInline')
  static WatchedProcessRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<WatchedProcessRequest>(
          WatchedProcessRequest.$_createMessage);
  static WatchedProcessRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);
}

class ProcessHistoryRequest extends $pb.GeneratedMessage {
  factory ProcessHistoryRequest({
    $core.String? name,
    $core.String? from,
    $core.String? to,
    $core.String? limit,
  }) {
    final result = ProcessHistoryRequest._();
    if (name != null) result.name = name;
    if (from != null) result.from = from;
    if (to != null) result.to = to;
    if (limit != null) result.limit = limit;
    return result;
  }

  ProcessHistoryRequest._();

  factory ProcessHistoryRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProcessHistoryRequest()..mergeFromBuffer(data, registry);
  factory ProcessHistoryRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ProcessHistoryRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ProcessHistoryRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ProcessHistoryRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..aOS(2, _omitFieldNames ? '' : 'from')
    ..aOS(3, _omitFieldNames ? '' : 'to')
    ..aOS(4, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProcessHistoryRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ProcessHistoryRequest copyWith(
          void Function(ProcessHistoryRequest) updates) =>
      super.copyWith((message) => updates(message as ProcessHistoryRequest))
          as ProcessHistoryRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ProcessHistoryRequest() / ProcessHistoryRequest.new instead')
  static ProcessHistoryRequest create() => ProcessHistoryRequest._();
  static $pb.GeneratedMessage $_createMessage() => ProcessHistoryRequest._();
  @$core.override
  ProcessHistoryRequest createEmptyInstance() => ProcessHistoryRequest._();
  @$core.pragma('dart2js:noInline')
  static ProcessHistoryRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ProcessHistoryRequest>(
          ProcessHistoryRequest.$_createMessage);
  static ProcessHistoryRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get from => $_getSZ(1);
  @$pb.TagNumber(2)
  set from($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasFrom() => $_has(1);
  @$pb.TagNumber(2)
  void clearFrom() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get to => $_getSZ(2);
  @$pb.TagNumber(3)
  set to($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasTo() => $_has(2);
  @$pb.TagNumber(3)
  void clearTo() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get limit => $_getSZ(3);
  @$pb.TagNumber(4)
  set limit($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasLimit() => $_has(3);
  @$pb.TagNumber(4)
  void clearLimit() => $_clearField(4);
}

class NotifyRequest extends $pb.GeneratedMessage {
  factory NotifyRequest({
    $core.String? kind,
    $core.String? title,
    $core.String? subtitle,
    $core.String? body,
    $core.List<$core.int>? metadataJson,
  }) {
    final result = NotifyRequest._();
    if (kind != null) result.kind = kind;
    if (title != null) result.title = title;
    if (subtitle != null) result.subtitle = subtitle;
    if (body != null) result.body = body;
    if (metadataJson != null) result.metadataJson = metadataJson;
    return result;
  }

  NotifyRequest._();

  factory NotifyRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NotifyRequest()..mergeFromBuffer(data, registry);
  factory NotifyRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NotifyRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'NotifyRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: NotifyRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'kind')
    ..aOS(2, _omitFieldNames ? '' : 'title')
    ..aOS(3, _omitFieldNames ? '' : 'subtitle')
    ..aOS(4, _omitFieldNames ? '' : 'body')
    ..a<$core.List<$core.int>>(
        5, _omitFieldNames ? '' : 'metadataJson', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NotifyRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NotifyRequest copyWith(void Function(NotifyRequest) updates) =>
      super.copyWith((message) => updates(message as NotifyRequest))
          as NotifyRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use NotifyRequest() / NotifyRequest.new instead')
  static NotifyRequest create() => NotifyRequest._();
  static $pb.GeneratedMessage $_createMessage() => NotifyRequest._();
  @$core.override
  NotifyRequest createEmptyInstance() => NotifyRequest._();
  @$core.pragma('dart2js:noInline')
  static NotifyRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<NotifyRequest>(
          NotifyRequest.$_createMessage);
  static NotifyRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get kind => $_getSZ(0);
  @$pb.TagNumber(1)
  set kind($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasKind() => $_has(0);
  @$pb.TagNumber(1)
  void clearKind() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get title => $_getSZ(1);
  @$pb.TagNumber(2)
  set title($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasTitle() => $_has(1);
  @$pb.TagNumber(2)
  void clearTitle() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get subtitle => $_getSZ(2);
  @$pb.TagNumber(3)
  set subtitle($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasSubtitle() => $_has(2);
  @$pb.TagNumber(3)
  void clearSubtitle() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get body => $_getSZ(3);
  @$pb.TagNumber(4)
  set body($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasBody() => $_has(3);
  @$pb.TagNumber(4)
  void clearBody() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.List<$core.int> get metadataJson => $_getN(4);
  @$pb.TagNumber(5)
  set metadataJson($core.List<$core.int> value) => $_setBytes(4, value);
  @$pb.TagNumber(5)
  $core.bool hasMetadataJson() => $_has(4);
  @$pb.TagNumber(5)
  void clearMetadataJson() => $_clearField(5);
}

class ActionRequest extends $pb.GeneratedMessage {
  factory ActionRequest({
    $core.String? name,
    $core.List<$core.int>? body,
    $core.String? invokedBy,
    $core.String? signature,
  }) {
    final result = ActionRequest._();
    if (name != null) result.name = name;
    if (body != null) result.body = body;
    if (invokedBy != null) result.invokedBy = invokedBy;
    if (signature != null) result.signature = signature;
    return result;
  }

  ActionRequest._();

  factory ActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ActionRequest()..mergeFromBuffer(data, registry);
  factory ActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'body', $pb.PbFieldType.OY)
    ..aOS(3, _omitFieldNames ? '' : 'invokedBy')
    ..aOS(4, _omitFieldNames ? '' : 'signature')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ActionRequest copyWith(void Function(ActionRequest) updates) =>
      super.copyWith((message) => updates(message as ActionRequest))
          as ActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ActionRequest() / ActionRequest.new instead')
  static ActionRequest create() => ActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => ActionRequest._();
  @$core.override
  ActionRequest createEmptyInstance() => ActionRequest._();
  @$core.pragma('dart2js:noInline')
  static ActionRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ActionRequest>(
          ActionRequest.$_createMessage);
  static ActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get body => $_getN(1);
  @$pb.TagNumber(2)
  set body($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasBody() => $_has(1);
  @$pb.TagNumber(2)
  void clearBody() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get invokedBy => $_getSZ(2);
  @$pb.TagNumber(3)
  set invokedBy($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasInvokedBy() => $_has(2);
  @$pb.TagNumber(3)
  void clearInvokedBy() => $_clearField(3);

  /// Webhook HMAC-SHA256 over body keyed by the hook's own secret. Required for
  /// InvokeWebhook (the daemon cannot sign with a secret it only knows as a
  /// verifier); ignored for the signed action routes.
  @$pb.TagNumber(4)
  $core.String get signature => $_getSZ(3);
  @$pb.TagNumber(4)
  set signature($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasSignature() => $_has(3);
  @$pb.TagNumber(4)
  void clearSignature() => $_clearField(4);
}

class ContainerActionRequest extends $pb.GeneratedMessage {
  factory ContainerActionRequest({
    $core.String? id,
    $core.String? action,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = ContainerActionRequest._();
    if (id != null) result.id = id;
    if (action != null) result.action = action;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  ContainerActionRequest._();

  factory ContainerActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ContainerActionRequest()..mergeFromBuffer(data, registry);
  factory ContainerActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ContainerActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ContainerActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ContainerActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'action')
    ..a<$core.List<$core.int>>(
        3, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(4, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ContainerActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ContainerActionRequest copyWith(
          void Function(ContainerActionRequest) updates) =>
      super.copyWith((message) => updates(message as ContainerActionRequest))
          as ContainerActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ContainerActionRequest() / ContainerActionRequest.new instead')
  static ContainerActionRequest create() => ContainerActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => ContainerActionRequest._();
  @$core.override
  ContainerActionRequest createEmptyInstance() => ContainerActionRequest._();
  @$core.pragma('dart2js:noInline')
  static ContainerActionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ContainerActionRequest>(
          ContainerActionRequest.$_createMessage);
  static ContainerActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get action => $_getSZ(1);
  @$pb.TagNumber(2)
  set action($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAction() => $_has(1);
  @$pb.TagNumber(2)
  void clearAction() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.List<$core.int> get json => $_getN(2);
  @$pb.TagNumber(3)
  set json($core.List<$core.int> value) => $_setBytes(2, value);
  @$pb.TagNumber(3)
  $core.bool hasJson() => $_has(2);
  @$pb.TagNumber(3)
  void clearJson() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get invokedBy => $_getSZ(3);
  @$pb.TagNumber(4)
  set invokedBy($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasInvokedBy() => $_has(3);
  @$pb.TagNumber(4)
  void clearInvokedBy() => $_clearField(4);
}

class KillProcessRequest extends $pb.GeneratedMessage {
  factory KillProcessRequest({
    $core.int? pid,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = KillProcessRequest._();
    if (pid != null) result.pid = pid;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  KillProcessRequest._();

  factory KillProcessRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      KillProcessRequest()..mergeFromBuffer(data, registry);
  factory KillProcessRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      KillProcessRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'KillProcessRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: KillProcessRequest.$_createMessage)
    ..aI(1, _omitFieldNames ? '' : 'pid')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(3, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  KillProcessRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  KillProcessRequest copyWith(void Function(KillProcessRequest) updates) =>
      super.copyWith((message) => updates(message as KillProcessRequest))
          as KillProcessRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use KillProcessRequest() / KillProcessRequest.new instead')
  static KillProcessRequest create() => KillProcessRequest._();
  static $pb.GeneratedMessage $_createMessage() => KillProcessRequest._();
  @$core.override
  KillProcessRequest createEmptyInstance() => KillProcessRequest._();
  @$core.pragma('dart2js:noInline')
  static KillProcessRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<KillProcessRequest>(
          KillProcessRequest.$_createMessage);
  static KillProcessRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.int get pid => $_getIZ(0);
  @$pb.TagNumber(1)
  set pid($core.int value) => $_setSignedInt32(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPid() => $_has(0);
  @$pb.TagNumber(1)
  void clearPid() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get json => $_getN(1);
  @$pb.TagNumber(2)
  set json($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasJson() => $_has(1);
  @$pb.TagNumber(2)
  void clearJson() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get invokedBy => $_getSZ(2);
  @$pb.TagNumber(3)
  set invokedBy($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasInvokedBy() => $_has(2);
  @$pb.TagNumber(3)
  void clearInvokedBy() => $_clearField(3);
}

class SystemdActionRequest extends $pb.GeneratedMessage {
  factory SystemdActionRequest({
    $core.String? unit,
    $core.String? action,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = SystemdActionRequest._();
    if (unit != null) result.unit = unit;
    if (action != null) result.action = action;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  SystemdActionRequest._();

  factory SystemdActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SystemdActionRequest()..mergeFromBuffer(data, registry);
  factory SystemdActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SystemdActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SystemdActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: SystemdActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'unit')
    ..aOS(2, _omitFieldNames ? '' : 'action')
    ..a<$core.List<$core.int>>(
        3, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(4, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SystemdActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SystemdActionRequest copyWith(void Function(SystemdActionRequest) updates) =>
      super.copyWith((message) => updates(message as SystemdActionRequest))
          as SystemdActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use SystemdActionRequest() / SystemdActionRequest.new instead')
  static SystemdActionRequest create() => SystemdActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => SystemdActionRequest._();
  @$core.override
  SystemdActionRequest createEmptyInstance() => SystemdActionRequest._();
  @$core.pragma('dart2js:noInline')
  static SystemdActionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<SystemdActionRequest>(
          SystemdActionRequest.$_createMessage);
  static SystemdActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get unit => $_getSZ(0);
  @$pb.TagNumber(1)
  set unit($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasUnit() => $_has(0);
  @$pb.TagNumber(1)
  void clearUnit() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get action => $_getSZ(1);
  @$pb.TagNumber(2)
  set action($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAction() => $_has(1);
  @$pb.TagNumber(2)
  void clearAction() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.List<$core.int> get json => $_getN(2);
  @$pb.TagNumber(3)
  set json($core.List<$core.int> value) => $_setBytes(2, value);
  @$pb.TagNumber(3)
  $core.bool hasJson() => $_has(2);
  @$pb.TagNumber(3)
  void clearJson() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get invokedBy => $_getSZ(3);
  @$pb.TagNumber(4)
  set invokedBy($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasInvokedBy() => $_has(3);
  @$pb.TagNumber(4)
  void clearInvokedBy() => $_clearField(4);
}

class PackageActionRequest extends $pb.GeneratedMessage {
  factory PackageActionRequest({
    $core.String? action,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = PackageActionRequest._();
    if (action != null) result.action = action;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  PackageActionRequest._();

  factory PackageActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      PackageActionRequest()..mergeFromBuffer(data, registry);
  factory PackageActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      PackageActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'PackageActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: PackageActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'action')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(3, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  PackageActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  PackageActionRequest copyWith(void Function(PackageActionRequest) updates) =>
      super.copyWith((message) => updates(message as PackageActionRequest))
          as PackageActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use PackageActionRequest() / PackageActionRequest.new instead')
  static PackageActionRequest create() => PackageActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => PackageActionRequest._();
  @$core.override
  PackageActionRequest createEmptyInstance() => PackageActionRequest._();
  @$core.pragma('dart2js:noInline')
  static PackageActionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<PackageActionRequest>(
          PackageActionRequest.$_createMessage);
  static PackageActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get action => $_getSZ(0);
  @$pb.TagNumber(1)
  set action($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasAction() => $_has(0);
  @$pb.TagNumber(1)
  void clearAction() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get json => $_getN(1);
  @$pb.TagNumber(2)
  set json($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasJson() => $_has(1);
  @$pb.TagNumber(2)
  void clearJson() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get invokedBy => $_getSZ(2);
  @$pb.TagNumber(3)
  set invokedBy($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasInvokedBy() => $_has(2);
  @$pb.TagNumber(3)
  void clearInvokedBy() => $_clearField(3);
}

class FirewallActionRequest extends $pb.GeneratedMessage {
  factory FirewallActionRequest({
    $core.String? action,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = FirewallActionRequest._();
    if (action != null) result.action = action;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  FirewallActionRequest._();

  factory FirewallActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FirewallActionRequest()..mergeFromBuffer(data, registry);
  factory FirewallActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FirewallActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FirewallActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: FirewallActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'action')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(3, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FirewallActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FirewallActionRequest copyWith(
          void Function(FirewallActionRequest) updates) =>
      super.copyWith((message) => updates(message as FirewallActionRequest))
          as FirewallActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use FirewallActionRequest() / FirewallActionRequest.new instead')
  static FirewallActionRequest create() => FirewallActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => FirewallActionRequest._();
  @$core.override
  FirewallActionRequest createEmptyInstance() => FirewallActionRequest._();
  @$core.pragma('dart2js:noInline')
  static FirewallActionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<FirewallActionRequest>(
          FirewallActionRequest.$_createMessage);
  static FirewallActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get action => $_getSZ(0);
  @$pb.TagNumber(1)
  set action($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasAction() => $_has(0);
  @$pb.TagNumber(1)
  void clearAction() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get json => $_getN(1);
  @$pb.TagNumber(2)
  set json($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasJson() => $_has(1);
  @$pb.TagNumber(2)
  void clearJson() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get invokedBy => $_getSZ(2);
  @$pb.TagNumber(3)
  set invokedBy($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasInvokedBy() => $_has(2);
  @$pb.TagNumber(3)
  void clearInvokedBy() => $_clearField(3);
}

class ComposeActionRequest extends $pb.GeneratedMessage {
  factory ComposeActionRequest({
    $core.String? project,
    $core.String? action,
    $core.List<$core.int>? json,
    $core.String? invokedBy,
  }) {
    final result = ComposeActionRequest._();
    if (project != null) result.project = project;
    if (action != null) result.action = action;
    if (json != null) result.json = json;
    if (invokedBy != null) result.invokedBy = invokedBy;
    return result;
  }

  ComposeActionRequest._();

  factory ComposeActionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ComposeActionRequest()..mergeFromBuffer(data, registry);
  factory ComposeActionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ComposeActionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ComposeActionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: ComposeActionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'project')
    ..aOS(2, _omitFieldNames ? '' : 'action')
    ..a<$core.List<$core.int>>(
        3, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..aOS(4, _omitFieldNames ? '' : 'invokedBy')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ComposeActionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ComposeActionRequest copyWith(void Function(ComposeActionRequest) updates) =>
      super.copyWith((message) => updates(message as ComposeActionRequest))
          as ComposeActionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ComposeActionRequest() / ComposeActionRequest.new instead')
  static ComposeActionRequest create() => ComposeActionRequest._();
  static $pb.GeneratedMessage $_createMessage() => ComposeActionRequest._();
  @$core.override
  ComposeActionRequest createEmptyInstance() => ComposeActionRequest._();
  @$core.pragma('dart2js:noInline')
  static ComposeActionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ComposeActionRequest>(
          ComposeActionRequest.$_createMessage);
  static ComposeActionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get project => $_getSZ(0);
  @$pb.TagNumber(1)
  set project($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasProject() => $_has(0);
  @$pb.TagNumber(1)
  void clearProject() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get action => $_getSZ(1);
  @$pb.TagNumber(2)
  set action($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAction() => $_has(1);
  @$pb.TagNumber(2)
  void clearAction() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.List<$core.int> get json => $_getN(2);
  @$pb.TagNumber(3)
  set json($core.List<$core.int> value) => $_setBytes(2, value);
  @$pb.TagNumber(3)
  $core.bool hasJson() => $_has(2);
  @$pb.TagNumber(3)
  void clearJson() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get invokedBy => $_getSZ(3);
  @$pb.TagNumber(4)
  set invokedBy($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasInvokedBy() => $_has(3);
  @$pb.TagNumber(4)
  void clearInvokedBy() => $_clearField(4);
}

class GetTaskRequest extends $pb.GeneratedMessage {
  factory GetTaskRequest({
    $core.String? id,
    $core.String? since,
  }) {
    final result = GetTaskRequest._();
    if (id != null) result.id = id;
    if (since != null) result.since = since;
    return result;
  }

  GetTaskRequest._();

  factory GetTaskRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetTaskRequest()..mergeFromBuffer(data, registry);
  factory GetTaskRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetTaskRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetTaskRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: GetTaskRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'since')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetTaskRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetTaskRequest copyWith(void Function(GetTaskRequest) updates) =>
      super.copyWith((message) => updates(message as GetTaskRequest))
          as GetTaskRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use GetTaskRequest() / GetTaskRequest.new instead')
  static GetTaskRequest create() => GetTaskRequest._();
  static $pb.GeneratedMessage $_createMessage() => GetTaskRequest._();
  @$core.override
  GetTaskRequest createEmptyInstance() => GetTaskRequest._();
  @$core.pragma('dart2js:noInline')
  static GetTaskRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<GetTaskRequest>(
          GetTaskRequest.$_createMessage);
  static GetTaskRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get since => $_getSZ(1);
  @$pb.TagNumber(2)
  set since($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSince() => $_has(1);
  @$pb.TagNumber(2)
  void clearSince() => $_clearField(2);
}

class FileStatRequest extends $pb.GeneratedMessage {
  factory FileStatRequest({
    $core.String? path,
    $core.bool? follow,
  }) {
    final result = FileStatRequest._();
    if (path != null) result.path = path;
    if (follow != null) result.follow = follow;
    return result;
  }

  FileStatRequest._();

  factory FileStatRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileStatRequest()..mergeFromBuffer(data, registry);
  factory FileStatRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileStatRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FileStatRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: FileStatRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'path')
    ..aOB(2, _omitFieldNames ? '' : 'follow')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileStatRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileStatRequest copyWith(void Function(FileStatRequest) updates) =>
      super.copyWith((message) => updates(message as FileStatRequest))
          as FileStatRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use FileStatRequest() / FileStatRequest.new instead')
  static FileStatRequest create() => FileStatRequest._();
  static $pb.GeneratedMessage $_createMessage() => FileStatRequest._();
  @$core.override
  FileStatRequest createEmptyInstance() => FileStatRequest._();
  @$core.pragma('dart2js:noInline')
  static FileStatRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<FileStatRequest>(
          FileStatRequest.$_createMessage);
  static FileStatRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get path => $_getSZ(0);
  @$pb.TagNumber(1)
  set path($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPath() => $_has(0);
  @$pb.TagNumber(1)
  void clearPath() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.bool get follow => $_getBF(1);
  @$pb.TagNumber(2)
  set follow($core.bool value) => $_setBool(1, value);
  @$pb.TagNumber(2)
  $core.bool hasFollow() => $_has(1);
  @$pb.TagNumber(2)
  void clearFollow() => $_clearField(2);
}

class FileContentRequest extends $pb.GeneratedMessage {
  factory FileContentRequest({
    $core.String? path,
    $core.String? offset,
    $core.String? limit,
  }) {
    final result = FileContentRequest._();
    if (path != null) result.path = path;
    if (offset != null) result.offset = offset;
    if (limit != null) result.limit = limit;
    return result;
  }

  FileContentRequest._();

  factory FileContentRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileContentRequest()..mergeFromBuffer(data, registry);
  factory FileContentRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileContentRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FileContentRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: FileContentRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'path')
    ..aOS(2, _omitFieldNames ? '' : 'offset')
    ..aOS(3, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileContentRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileContentRequest copyWith(void Function(FileContentRequest) updates) =>
      super.copyWith((message) => updates(message as FileContentRequest))
          as FileContentRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use FileContentRequest() / FileContentRequest.new instead')
  static FileContentRequest create() => FileContentRequest._();
  static $pb.GeneratedMessage $_createMessage() => FileContentRequest._();
  @$core.override
  FileContentRequest createEmptyInstance() => FileContentRequest._();
  @$core.pragma('dart2js:noInline')
  static FileContentRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<FileContentRequest>(
          FileContentRequest.$_createMessage);
  static FileContentRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get path => $_getSZ(0);
  @$pb.TagNumber(1)
  set path($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPath() => $_has(0);
  @$pb.TagNumber(1)
  void clearPath() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get offset => $_getSZ(1);
  @$pb.TagNumber(2)
  set offset($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasOffset() => $_has(1);
  @$pb.TagNumber(2)
  void clearOffset() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get limit => $_getSZ(2);
  @$pb.TagNumber(3)
  set limit($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasLimit() => $_has(2);
  @$pb.TagNumber(3)
  void clearLimit() => $_clearField(3);
}

class FileContentResponse extends $pb.GeneratedMessage {
  factory FileContentResponse({
    $core.List<$core.int>? content,
    $fixnum.Int64? size,
  }) {
    final result = FileContentResponse._();
    if (content != null) result.content = content;
    if (size != null) result.size = size;
    return result;
  }

  FileContentResponse._();

  factory FileContentResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileContentResponse()..mergeFromBuffer(data, registry);
  factory FileContentResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileContentResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FileContentResponse',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: FileContentResponse.$_createMessage)
    ..a<$core.List<$core.int>>(
        1, _omitFieldNames ? '' : 'content', $pb.PbFieldType.OY)
    ..aInt64(2, _omitFieldNames ? '' : 'size')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileContentResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileContentResponse copyWith(void Function(FileContentResponse) updates) =>
      super.copyWith((message) => updates(message as FileContentResponse))
          as FileContentResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core
      .Deprecated('Use FileContentResponse() / FileContentResponse.new instead')
  static FileContentResponse create() => FileContentResponse._();
  static $pb.GeneratedMessage $_createMessage() => FileContentResponse._();
  @$core.override
  FileContentResponse createEmptyInstance() => FileContentResponse._();
  @$core.pragma('dart2js:noInline')
  static FileContentResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<FileContentResponse>(
          FileContentResponse.$_createMessage);
  static FileContentResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $core.List<$core.int> get content => $_getN(0);
  @$pb.TagNumber(1)
  set content($core.List<$core.int> value) => $_setBytes(0, value);
  @$pb.TagNumber(1)
  $core.bool hasContent() => $_has(0);
  @$pb.TagNumber(1)
  void clearContent() => $_clearField(1);

  @$pb.TagNumber(2)
  $fixnum.Int64 get size => $_getI64(1);
  @$pb.TagNumber(2)
  set size($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSize() => $_has(1);
  @$pb.TagNumber(2)
  void clearSize() => $_clearField(2);
}

class FileWriteContentRequest extends $pb.GeneratedMessage {
  factory FileWriteContentRequest({
    $core.String? path,
    $core.List<$core.int>? content,
  }) {
    final result = FileWriteContentRequest._();
    if (path != null) result.path = path;
    if (content != null) result.content = content;
    return result;
  }

  FileWriteContentRequest._();

  factory FileWriteContentRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileWriteContentRequest()..mergeFromBuffer(data, registry);
  factory FileWriteContentRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileWriteContentRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FileWriteContentRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: FileWriteContentRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'path')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'content', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileWriteContentRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileWriteContentRequest copyWith(
          void Function(FileWriteContentRequest) updates) =>
      super.copyWith((message) => updates(message as FileWriteContentRequest))
          as FileWriteContentRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use FileWriteContentRequest() / FileWriteContentRequest.new instead')
  static FileWriteContentRequest create() => FileWriteContentRequest._();
  static $pb.GeneratedMessage $_createMessage() => FileWriteContentRequest._();
  @$core.override
  FileWriteContentRequest createEmptyInstance() => FileWriteContentRequest._();
  @$core.pragma('dart2js:noInline')
  static FileWriteContentRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<FileWriteContentRequest>(
          FileWriteContentRequest.$_createMessage);
  static FileWriteContentRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get path => $_getSZ(0);
  @$pb.TagNumber(1)
  set path($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPath() => $_has(0);
  @$pb.TagNumber(1)
  void clearPath() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get content => $_getN(1);
  @$pb.TagNumber(2)
  set content($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasContent() => $_has(1);
  @$pb.TagNumber(2)
  void clearContent() => $_clearField(2);
}

class TerminalSessionsRequest extends $pb.GeneratedMessage {
  factory TerminalSessionsRequest({
    $core.String? user,
  }) {
    final result = TerminalSessionsRequest._();
    if (user != null) result.user = user;
    return result;
  }

  TerminalSessionsRequest._();

  factory TerminalSessionsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalSessionsRequest()..mergeFromBuffer(data, registry);
  factory TerminalSessionsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalSessionsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'TerminalSessionsRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: TerminalSessionsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'user')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalSessionsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalSessionsRequest copyWith(
          void Function(TerminalSessionsRequest) updates) =>
      super.copyWith((message) => updates(message as TerminalSessionsRequest))
          as TerminalSessionsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use TerminalSessionsRequest() / TerminalSessionsRequest.new instead')
  static TerminalSessionsRequest create() => TerminalSessionsRequest._();
  static $pb.GeneratedMessage $_createMessage() => TerminalSessionsRequest._();
  @$core.override
  TerminalSessionsRequest createEmptyInstance() => TerminalSessionsRequest._();
  @$core.pragma('dart2js:noInline')
  static TerminalSessionsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<TerminalSessionsRequest>(
          TerminalSessionsRequest.$_createMessage);
  static TerminalSessionsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get user => $_getSZ(0);
  @$pb.TagNumber(1)
  set user($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasUser() => $_has(0);
  @$pb.TagNumber(1)
  void clearUser() => $_clearField(1);
}

class KillTerminalSessionRequest extends $pb.GeneratedMessage {
  factory KillTerminalSessionRequest({
    $core.String? name,
    $core.String? user,
  }) {
    final result = KillTerminalSessionRequest._();
    if (name != null) result.name = name;
    if (user != null) result.user = user;
    return result;
  }

  KillTerminalSessionRequest._();

  factory KillTerminalSessionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      KillTerminalSessionRequest()..mergeFromBuffer(data, registry);
  factory KillTerminalSessionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      KillTerminalSessionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'KillTerminalSessionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: KillTerminalSessionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..aOS(2, _omitFieldNames ? '' : 'user')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  KillTerminalSessionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  KillTerminalSessionRequest copyWith(
          void Function(KillTerminalSessionRequest) updates) =>
      super.copyWith(
              (message) => updates(message as KillTerminalSessionRequest))
          as KillTerminalSessionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use KillTerminalSessionRequest() / KillTerminalSessionRequest.new instead')
  static KillTerminalSessionRequest create() => KillTerminalSessionRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      KillTerminalSessionRequest._();
  @$core.override
  KillTerminalSessionRequest createEmptyInstance() =>
      KillTerminalSessionRequest._();
  @$core.pragma('dart2js:noInline')
  static KillTerminalSessionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<KillTerminalSessionRequest>(
          KillTerminalSessionRequest.$_createMessage);
  static KillTerminalSessionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get user => $_getSZ(1);
  @$pb.TagNumber(2)
  set user($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasUser() => $_has(1);
  @$pb.TagNumber(2)
  void clearUser() => $_clearField(2);
}

class TerminalOpen extends $pb.GeneratedMessage {
  factory TerminalOpen({
    $core.String? shell,
    $core.String? user,
    $core.String? tmux,
    $core.int? cols,
    $core.int? rows,
  }) {
    final result = TerminalOpen._();
    if (shell != null) result.shell = shell;
    if (user != null) result.user = user;
    if (tmux != null) result.tmux = tmux;
    if (cols != null) result.cols = cols;
    if (rows != null) result.rows = rows;
    return result;
  }

  TerminalOpen._();

  factory TerminalOpen.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalOpen()..mergeFromBuffer(data, registry);
  factory TerminalOpen.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalOpen()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'TerminalOpen',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: TerminalOpen.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'shell')
    ..aOS(2, _omitFieldNames ? '' : 'user')
    ..aOS(3, _omitFieldNames ? '' : 'tmux')
    ..aI(4, _omitFieldNames ? '' : 'cols')
    ..aI(5, _omitFieldNames ? '' : 'rows')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalOpen clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalOpen copyWith(void Function(TerminalOpen) updates) =>
      super.copyWith((message) => updates(message as TerminalOpen))
          as TerminalOpen;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use TerminalOpen() / TerminalOpen.new instead')
  static TerminalOpen create() => TerminalOpen._();
  static $pb.GeneratedMessage $_createMessage() => TerminalOpen._();
  @$core.override
  TerminalOpen createEmptyInstance() => TerminalOpen._();
  @$core.pragma('dart2js:noInline')
  static TerminalOpen getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<TerminalOpen>(
          TerminalOpen.$_createMessage);
  static TerminalOpen? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get shell => $_getSZ(0);
  @$pb.TagNumber(1)
  set shell($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasShell() => $_has(0);
  @$pb.TagNumber(1)
  void clearShell() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get user => $_getSZ(1);
  @$pb.TagNumber(2)
  set user($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasUser() => $_has(1);
  @$pb.TagNumber(2)
  void clearUser() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get tmux => $_getSZ(2);
  @$pb.TagNumber(3)
  set tmux($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasTmux() => $_has(2);
  @$pb.TagNumber(3)
  void clearTmux() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.int get cols => $_getIZ(3);
  @$pb.TagNumber(4)
  set cols($core.int value) => $_setSignedInt32(3, value);
  @$pb.TagNumber(4)
  $core.bool hasCols() => $_has(3);
  @$pb.TagNumber(4)
  void clearCols() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.int get rows => $_getIZ(4);
  @$pb.TagNumber(5)
  set rows($core.int value) => $_setSignedInt32(4, value);
  @$pb.TagNumber(5)
  $core.bool hasRows() => $_has(4);
  @$pb.TagNumber(5)
  void clearRows() => $_clearField(5);
}

class TerminalResize extends $pb.GeneratedMessage {
  factory TerminalResize({
    $core.int? cols,
    $core.int? rows,
  }) {
    final result = TerminalResize._();
    if (cols != null) result.cols = cols;
    if (rows != null) result.rows = rows;
    return result;
  }

  TerminalResize._();

  factory TerminalResize.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalResize()..mergeFromBuffer(data, registry);
  factory TerminalResize.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalResize()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'TerminalResize',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: TerminalResize.$_createMessage)
    ..aI(1, _omitFieldNames ? '' : 'cols')
    ..aI(2, _omitFieldNames ? '' : 'rows')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalResize clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalResize copyWith(void Function(TerminalResize) updates) =>
      super.copyWith((message) => updates(message as TerminalResize))
          as TerminalResize;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use TerminalResize() / TerminalResize.new instead')
  static TerminalResize create() => TerminalResize._();
  static $pb.GeneratedMessage $_createMessage() => TerminalResize._();
  @$core.override
  TerminalResize createEmptyInstance() => TerminalResize._();
  @$core.pragma('dart2js:noInline')
  static TerminalResize getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<TerminalResize>(
          TerminalResize.$_createMessage);
  static TerminalResize? _defaultInstance;

  @$pb.TagNumber(1)
  $core.int get cols => $_getIZ(0);
  @$pb.TagNumber(1)
  set cols($core.int value) => $_setSignedInt32(0, value);
  @$pb.TagNumber(1)
  $core.bool hasCols() => $_has(0);
  @$pb.TagNumber(1)
  void clearCols() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.int get rows => $_getIZ(1);
  @$pb.TagNumber(2)
  set rows($core.int value) => $_setSignedInt32(1, value);
  @$pb.TagNumber(2)
  $core.bool hasRows() => $_has(1);
  @$pb.TagNumber(2)
  void clearRows() => $_clearField(2);
}

enum TerminalClientMessage_Frame { open, input, resize, notSet }

class TerminalClientMessage extends $pb.GeneratedMessage {
  factory TerminalClientMessage({
    TerminalOpen? open,
    $core.List<$core.int>? input,
    TerminalResize? resize,
  }) {
    final result = TerminalClientMessage._();
    if (open != null) result.open = open;
    if (input != null) result.input = input;
    if (resize != null) result.resize = resize;
    return result;
  }

  TerminalClientMessage._();

  factory TerminalClientMessage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalClientMessage()..mergeFromBuffer(data, registry);
  factory TerminalClientMessage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalClientMessage()..mergeFromJson(json, registry);

  static const $core.Map<$core.int, TerminalClientMessage_Frame>
      _TerminalClientMessage_FrameByTag = {
    1: TerminalClientMessage_Frame.open,
    2: TerminalClientMessage_Frame.input,
    3: TerminalClientMessage_Frame.resize,
    0: TerminalClientMessage_Frame.notSet
  };
  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'TerminalClientMessage',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: TerminalClientMessage.$_createMessage)
    ..oo(0, [1, 2, 3])
    ..aOM<TerminalOpen>(1, _omitFieldNames ? '' : 'open',
        subBuilder: TerminalOpen.$_createMessage)
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'input', $pb.PbFieldType.OY)
    ..aOM<TerminalResize>(3, _omitFieldNames ? '' : 'resize',
        subBuilder: TerminalResize.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalClientMessage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalClientMessage copyWith(
          void Function(TerminalClientMessage) updates) =>
      super.copyWith((message) => updates(message as TerminalClientMessage))
          as TerminalClientMessage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use TerminalClientMessage() / TerminalClientMessage.new instead')
  static TerminalClientMessage create() => TerminalClientMessage._();
  static $pb.GeneratedMessage $_createMessage() => TerminalClientMessage._();
  @$core.override
  TerminalClientMessage createEmptyInstance() => TerminalClientMessage._();
  @$core.pragma('dart2js:noInline')
  static TerminalClientMessage getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<TerminalClientMessage>(
          TerminalClientMessage.$_createMessage);
  static TerminalClientMessage? _defaultInstance;

  @$pb.TagNumber(1)
  @$pb.TagNumber(2)
  @$pb.TagNumber(3)
  TerminalClientMessage_Frame whichFrame() =>
      _TerminalClientMessage_FrameByTag[$_whichOneof(0)]!;
  @$pb.TagNumber(1)
  @$pb.TagNumber(2)
  @$pb.TagNumber(3)
  void clearFrame() => $_clearField($_whichOneof(0));

  @$pb.TagNumber(1)
  TerminalOpen get open => $_getN(0);
  @$pb.TagNumber(1)
  set open(TerminalOpen value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasOpen() => $_has(0);
  @$pb.TagNumber(1)
  void clearOpen() => $_clearField(1);
  @$pb.TagNumber(1)
  TerminalOpen ensureOpen() => $_ensure(0);

  @$pb.TagNumber(2)
  $core.List<$core.int> get input => $_getN(1);
  @$pb.TagNumber(2)
  set input($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasInput() => $_has(1);
  @$pb.TagNumber(2)
  void clearInput() => $_clearField(2);

  @$pb.TagNumber(3)
  TerminalResize get resize => $_getN(2);
  @$pb.TagNumber(3)
  set resize(TerminalResize value) => $_setField(3, value);
  @$pb.TagNumber(3)
  $core.bool hasResize() => $_has(2);
  @$pb.TagNumber(3)
  void clearResize() => $_clearField(3);
  @$pb.TagNumber(3)
  TerminalResize ensureResize() => $_ensure(2);
}

enum TerminalServerMessage_Frame { output, text, notSet }

class TerminalServerMessage extends $pb.GeneratedMessage {
  factory TerminalServerMessage({
    $core.List<$core.int>? output,
    $core.String? text,
  }) {
    final result = TerminalServerMessage._();
    if (output != null) result.output = output;
    if (text != null) result.text = text;
    return result;
  }

  TerminalServerMessage._();

  factory TerminalServerMessage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalServerMessage()..mergeFromBuffer(data, registry);
  factory TerminalServerMessage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      TerminalServerMessage()..mergeFromJson(json, registry);

  static const $core.Map<$core.int, TerminalServerMessage_Frame>
      _TerminalServerMessage_FrameByTag = {
    1: TerminalServerMessage_Frame.output,
    2: TerminalServerMessage_Frame.text,
    0: TerminalServerMessage_Frame.notSet
  };
  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'TerminalServerMessage',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: TerminalServerMessage.$_createMessage)
    ..oo(0, [1, 2])
    ..a<$core.List<$core.int>>(
        1, _omitFieldNames ? '' : 'output', $pb.PbFieldType.OY)
    ..aOS(2, _omitFieldNames ? '' : 'text')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalServerMessage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  TerminalServerMessage copyWith(
          void Function(TerminalServerMessage) updates) =>
      super.copyWith((message) => updates(message as TerminalServerMessage))
          as TerminalServerMessage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use TerminalServerMessage() / TerminalServerMessage.new instead')
  static TerminalServerMessage create() => TerminalServerMessage._();
  static $pb.GeneratedMessage $_createMessage() => TerminalServerMessage._();
  @$core.override
  TerminalServerMessage createEmptyInstance() => TerminalServerMessage._();
  @$core.pragma('dart2js:noInline')
  static TerminalServerMessage getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<TerminalServerMessage>(
          TerminalServerMessage.$_createMessage);
  static TerminalServerMessage? _defaultInstance;

  @$pb.TagNumber(1)
  @$pb.TagNumber(2)
  TerminalServerMessage_Frame whichFrame() =>
      _TerminalServerMessage_FrameByTag[$_whichOneof(0)]!;
  @$pb.TagNumber(1)
  @$pb.TagNumber(2)
  void clearFrame() => $_clearField($_whichOneof(0));

  @$pb.TagNumber(1)
  $core.List<$core.int> get output => $_getN(0);
  @$pb.TagNumber(1)
  set output($core.List<$core.int> value) => $_setBytes(0, value);
  @$pb.TagNumber(1)
  $core.bool hasOutput() => $_has(0);
  @$pb.TagNumber(1)
  void clearOutput() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get text => $_getSZ(1);
  @$pb.TagNumber(2)
  set text($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasText() => $_has(1);
  @$pb.TagNumber(2)
  void clearText() => $_clearField(2);
}

class AgentCapabilitiesRequest extends $pb.GeneratedMessage {
  factory AgentCapabilitiesRequest({
    $core.String? agent,
    $core.String? cwd,
    $core.String? refresh,
  }) {
    final result = AgentCapabilitiesRequest._();
    if (agent != null) result.agent = agent;
    if (cwd != null) result.cwd = cwd;
    if (refresh != null) result.refresh = refresh;
    return result;
  }

  AgentCapabilitiesRequest._();

  factory AgentCapabilitiesRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentCapabilitiesRequest()..mergeFromBuffer(data, registry);
  factory AgentCapabilitiesRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentCapabilitiesRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentCapabilitiesRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentCapabilitiesRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'agent')
    ..aOS(2, _omitFieldNames ? '' : 'cwd')
    ..aOS(3, _omitFieldNames ? '' : 'refresh')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentCapabilitiesRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentCapabilitiesRequest copyWith(
          void Function(AgentCapabilitiesRequest) updates) =>
      super.copyWith((message) => updates(message as AgentCapabilitiesRequest))
          as AgentCapabilitiesRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentCapabilitiesRequest() / AgentCapabilitiesRequest.new instead')
  static AgentCapabilitiesRequest create() => AgentCapabilitiesRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentCapabilitiesRequest._();
  @$core.override
  AgentCapabilitiesRequest createEmptyInstance() =>
      AgentCapabilitiesRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentCapabilitiesRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentCapabilitiesRequest>(
          AgentCapabilitiesRequest.$_createMessage);
  static AgentCapabilitiesRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get agent => $_getSZ(0);
  @$pb.TagNumber(1)
  set agent($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasAgent() => $_has(0);
  @$pb.TagNumber(1)
  void clearAgent() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get cwd => $_getSZ(1);
  @$pb.TagNumber(2)
  set cwd($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasCwd() => $_has(1);
  @$pb.TagNumber(2)
  void clearCwd() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get refresh => $_getSZ(2);
  @$pb.TagNumber(3)
  set refresh($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasRefresh() => $_has(2);
  @$pb.TagNumber(3)
  void clearRefresh() => $_clearField(3);
}

class AgentSessionsRequest extends $pb.GeneratedMessage {
  factory AgentSessionsRequest({
    $core.String? includeArchived,
  }) {
    final result = AgentSessionsRequest._();
    if (includeArchived != null) result.includeArchived = includeArchived;
    return result;
  }

  AgentSessionsRequest._();

  factory AgentSessionsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentSessionsRequest()..mergeFromBuffer(data, registry);
  factory AgentSessionsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentSessionsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentSessionsRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentSessionsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'includeArchived')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentSessionsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentSessionsRequest copyWith(void Function(AgentSessionsRequest) updates) =>
      super.copyWith((message) => updates(message as AgentSessionsRequest))
          as AgentSessionsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentSessionsRequest() / AgentSessionsRequest.new instead')
  static AgentSessionsRequest create() => AgentSessionsRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentSessionsRequest._();
  @$core.override
  AgentSessionsRequest createEmptyInstance() => AgentSessionsRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentSessionsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentSessionsRequest>(
          AgentSessionsRequest.$_createMessage);
  static AgentSessionsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get includeArchived => $_getSZ(0);
  @$pb.TagNumber(1)
  set includeArchived($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasIncludeArchived() => $_has(0);
  @$pb.TagNumber(1)
  void clearIncludeArchived() => $_clearField(1);
}

class AgentPermissionRequest extends $pb.GeneratedMessage {
  factory AgentPermissionRequest({
    $core.String? id,
    $core.String? requestId,
    $core.List<$core.int>? json,
  }) {
    final result = AgentPermissionRequest._();
    if (id != null) result.id = id;
    if (requestId != null) result.requestId = requestId;
    if (json != null) result.json = json;
    return result;
  }

  AgentPermissionRequest._();

  factory AgentPermissionRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentPermissionRequest()..mergeFromBuffer(data, registry);
  factory AgentPermissionRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentPermissionRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentPermissionRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentPermissionRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'requestId')
    ..a<$core.List<$core.int>>(
        3, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentPermissionRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentPermissionRequest copyWith(
          void Function(AgentPermissionRequest) updates) =>
      super.copyWith((message) => updates(message as AgentPermissionRequest))
          as AgentPermissionRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentPermissionRequest() / AgentPermissionRequest.new instead')
  static AgentPermissionRequest create() => AgentPermissionRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentPermissionRequest._();
  @$core.override
  AgentPermissionRequest createEmptyInstance() => AgentPermissionRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentPermissionRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentPermissionRequest>(
          AgentPermissionRequest.$_createMessage);
  static AgentPermissionRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get requestId => $_getSZ(1);
  @$pb.TagNumber(2)
  set requestId($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasRequestId() => $_has(1);
  @$pb.TagNumber(2)
  void clearRequestId() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.List<$core.int> get json => $_getN(2);
  @$pb.TagNumber(3)
  set json($core.List<$core.int> value) => $_setBytes(2, value);
  @$pb.TagNumber(3)
  $core.bool hasJson() => $_has(2);
  @$pb.TagNumber(3)
  void clearJson() => $_clearField(3);
}

class AgentEventsRequest extends $pb.GeneratedMessage {
  factory AgentEventsRequest({
    $core.String? id,
    $core.String? since,
    $core.String? wait,
  }) {
    final result = AgentEventsRequest._();
    if (id != null) result.id = id;
    if (since != null) result.since = since;
    if (wait != null) result.wait = wait;
    return result;
  }

  AgentEventsRequest._();

  factory AgentEventsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentEventsRequest()..mergeFromBuffer(data, registry);
  factory AgentEventsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentEventsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentEventsRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentEventsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'since')
    ..aOS(3, _omitFieldNames ? '' : 'wait')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentEventsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentEventsRequest copyWith(void Function(AgentEventsRequest) updates) =>
      super.copyWith((message) => updates(message as AgentEventsRequest))
          as AgentEventsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use AgentEventsRequest() / AgentEventsRequest.new instead')
  static AgentEventsRequest create() => AgentEventsRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentEventsRequest._();
  @$core.override
  AgentEventsRequest createEmptyInstance() => AgentEventsRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentEventsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentEventsRequest>(
          AgentEventsRequest.$_createMessage);
  static AgentEventsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get since => $_getSZ(1);
  @$pb.TagNumber(2)
  set since($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSince() => $_has(1);
  @$pb.TagNumber(2)
  void clearSince() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get wait => $_getSZ(2);
  @$pb.TagNumber(3)
  set wait($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasWait() => $_has(2);
  @$pb.TagNumber(3)
  void clearWait() => $_clearField(3);
}

class AgentEventsStreamRequest extends $pb.GeneratedMessage {
  factory AgentEventsStreamRequest({
    $core.String? id,
    $core.String? since,
  }) {
    final result = AgentEventsStreamRequest._();
    if (id != null) result.id = id;
    if (since != null) result.since = since;
    return result;
  }

  AgentEventsStreamRequest._();

  factory AgentEventsStreamRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentEventsStreamRequest()..mergeFromBuffer(data, registry);
  factory AgentEventsStreamRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentEventsStreamRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentEventsStreamRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentEventsStreamRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'since')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentEventsStreamRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentEventsStreamRequest copyWith(
          void Function(AgentEventsStreamRequest) updates) =>
      super.copyWith((message) => updates(message as AgentEventsStreamRequest))
          as AgentEventsStreamRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentEventsStreamRequest() / AgentEventsStreamRequest.new instead')
  static AgentEventsStreamRequest create() => AgentEventsStreamRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentEventsStreamRequest._();
  @$core.override
  AgentEventsStreamRequest createEmptyInstance() =>
      AgentEventsStreamRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentEventsStreamRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentEventsStreamRequest>(
          AgentEventsStreamRequest.$_createMessage);
  static AgentEventsStreamRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get since => $_getSZ(1);
  @$pb.TagNumber(2)
  set since($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSince() => $_has(1);
  @$pb.TagNumber(2)
  void clearSince() => $_clearField(2);
}

class AgentBodyRequest extends $pb.GeneratedMessage {
  factory AgentBodyRequest({
    $core.String? id,
    $core.List<$core.int>? json,
  }) {
    final result = AgentBodyRequest._();
    if (id != null) result.id = id;
    if (json != null) result.json = json;
    return result;
  }

  AgentBodyRequest._();

  factory AgentBodyRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentBodyRequest()..mergeFromBuffer(data, registry);
  factory AgentBodyRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentBodyRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentBodyRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentBodyRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'json', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentBodyRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentBodyRequest copyWith(void Function(AgentBodyRequest) updates) =>
      super.copyWith((message) => updates(message as AgentBodyRequest))
          as AgentBodyRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use AgentBodyRequest() / AgentBodyRequest.new instead')
  static AgentBodyRequest create() => AgentBodyRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentBodyRequest._();
  @$core.override
  AgentBodyRequest createEmptyInstance() => AgentBodyRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentBodyRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<AgentBodyRequest>(
          AgentBodyRequest.$_createMessage);
  static AgentBodyRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get json => $_getN(1);
  @$pb.TagNumber(2)
  set json($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasJson() => $_has(1);
  @$pb.TagNumber(2)
  void clearJson() => $_clearField(2);
}

class AgentFsListRequest extends $pb.GeneratedMessage {
  factory AgentFsListRequest({
    $core.String? path,
    $core.String? limit,
  }) {
    final result = AgentFsListRequest._();
    if (path != null) result.path = path;
    if (limit != null) result.limit = limit;
    return result;
  }

  AgentFsListRequest._();

  factory AgentFsListRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentFsListRequest()..mergeFromBuffer(data, registry);
  factory AgentFsListRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentFsListRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentFsListRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentFsListRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'path')
    ..aOS(2, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentFsListRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentFsListRequest copyWith(void Function(AgentFsListRequest) updates) =>
      super.copyWith((message) => updates(message as AgentFsListRequest))
          as AgentFsListRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use AgentFsListRequest() / AgentFsListRequest.new instead')
  static AgentFsListRequest create() => AgentFsListRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentFsListRequest._();
  @$core.override
  AgentFsListRequest createEmptyInstance() => AgentFsListRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentFsListRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentFsListRequest>(
          AgentFsListRequest.$_createMessage);
  static AgentFsListRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get path => $_getSZ(0);
  @$pb.TagNumber(1)
  set path($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPath() => $_has(0);
  @$pb.TagNumber(1)
  void clearPath() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get limit => $_getSZ(1);
  @$pb.TagNumber(2)
  set limit($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasLimit() => $_has(1);
  @$pb.TagNumber(2)
  void clearLimit() => $_clearField(2);
}

class AgentFsCompleteRequest extends $pb.GeneratedMessage {
  factory AgentFsCompleteRequest({
    $core.String? cwd,
    $core.String? path,
    $core.String? limit,
  }) {
    final result = AgentFsCompleteRequest._();
    if (cwd != null) result.cwd = cwd;
    if (path != null) result.path = path;
    if (limit != null) result.limit = limit;
    return result;
  }

  AgentFsCompleteRequest._();

  factory AgentFsCompleteRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentFsCompleteRequest()..mergeFromBuffer(data, registry);
  factory AgentFsCompleteRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentFsCompleteRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentFsCompleteRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentFsCompleteRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'cwd')
    ..aOS(2, _omitFieldNames ? '' : 'path')
    ..aOS(3, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentFsCompleteRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentFsCompleteRequest copyWith(
          void Function(AgentFsCompleteRequest) updates) =>
      super.copyWith((message) => updates(message as AgentFsCompleteRequest))
          as AgentFsCompleteRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentFsCompleteRequest() / AgentFsCompleteRequest.new instead')
  static AgentFsCompleteRequest create() => AgentFsCompleteRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentFsCompleteRequest._();
  @$core.override
  AgentFsCompleteRequest createEmptyInstance() => AgentFsCompleteRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentFsCompleteRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentFsCompleteRequest>(
          AgentFsCompleteRequest.$_createMessage);
  static AgentFsCompleteRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get cwd => $_getSZ(0);
  @$pb.TagNumber(1)
  set cwd($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasCwd() => $_has(0);
  @$pb.TagNumber(1)
  void clearCwd() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get path => $_getSZ(1);
  @$pb.TagNumber(2)
  set path($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPath() => $_has(1);
  @$pb.TagNumber(2)
  void clearPath() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get limit => $_getSZ(2);
  @$pb.TagNumber(3)
  set limit($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasLimit() => $_has(2);
  @$pb.TagNumber(3)
  void clearLimit() => $_clearField(3);
}

class AgentCompleteRequest extends $pb.GeneratedMessage {
  factory AgentCompleteRequest({
    $core.String? id,
    $core.String? path,
    $core.String? limit,
  }) {
    final result = AgentCompleteRequest._();
    if (id != null) result.id = id;
    if (path != null) result.path = path;
    if (limit != null) result.limit = limit;
    return result;
  }

  AgentCompleteRequest._();

  factory AgentCompleteRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentCompleteRequest()..mergeFromBuffer(data, registry);
  factory AgentCompleteRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentCompleteRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentCompleteRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentCompleteRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'path')
    ..aOS(3, _omitFieldNames ? '' : 'limit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentCompleteRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentCompleteRequest copyWith(void Function(AgentCompleteRequest) updates) =>
      super.copyWith((message) => updates(message as AgentCompleteRequest))
          as AgentCompleteRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use AgentCompleteRequest() / AgentCompleteRequest.new instead')
  static AgentCompleteRequest create() => AgentCompleteRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentCompleteRequest._();
  @$core.override
  AgentCompleteRequest createEmptyInstance() => AgentCompleteRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentCompleteRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentCompleteRequest>(
          AgentCompleteRequest.$_createMessage);
  static AgentCompleteRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get path => $_getSZ(1);
  @$pb.TagNumber(2)
  set path($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPath() => $_has(1);
  @$pb.TagNumber(2)
  void clearPath() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get limit => $_getSZ(2);
  @$pb.TagNumber(3)
  set limit($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasLimit() => $_has(2);
  @$pb.TagNumber(3)
  void clearLimit() => $_clearField(3);
}

class AgentPreviewRequest extends $pb.GeneratedMessage {
  factory AgentPreviewRequest({
    $core.String? id,
    $core.String? path,
  }) {
    final result = AgentPreviewRequest._();
    if (id != null) result.id = id;
    if (path != null) result.path = path;
    return result;
  }

  AgentPreviewRequest._();

  factory AgentPreviewRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentPreviewRequest()..mergeFromBuffer(data, registry);
  factory AgentPreviewRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentPreviewRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentPreviewRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentPreviewRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'path')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentPreviewRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentPreviewRequest copyWith(void Function(AgentPreviewRequest) updates) =>
      super.copyWith((message) => updates(message as AgentPreviewRequest))
          as AgentPreviewRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core
      .Deprecated('Use AgentPreviewRequest() / AgentPreviewRequest.new instead')
  static AgentPreviewRequest create() => AgentPreviewRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentPreviewRequest._();
  @$core.override
  AgentPreviewRequest createEmptyInstance() => AgentPreviewRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentPreviewRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentPreviewRequest>(
          AgentPreviewRequest.$_createMessage);
  static AgentPreviewRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get path => $_getSZ(1);
  @$pb.TagNumber(2)
  set path($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPath() => $_has(1);
  @$pb.TagNumber(2)
  void clearPath() => $_clearField(2);
}

class AgentGitDiffRequest extends $pb.GeneratedMessage {
  factory AgentGitDiffRequest({
    $core.String? id,
    $core.String? path,
    $core.String? untracked,
  }) {
    final result = AgentGitDiffRequest._();
    if (id != null) result.id = id;
    if (path != null) result.path = path;
    if (untracked != null) result.untracked = untracked;
    return result;
  }

  AgentGitDiffRequest._();

  factory AgentGitDiffRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentGitDiffRequest()..mergeFromBuffer(data, registry);
  factory AgentGitDiffRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AgentGitDiffRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AgentGitDiffRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: AgentGitDiffRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'path')
    ..aOS(3, _omitFieldNames ? '' : 'untracked')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentGitDiffRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AgentGitDiffRequest copyWith(void Function(AgentGitDiffRequest) updates) =>
      super.copyWith((message) => updates(message as AgentGitDiffRequest))
          as AgentGitDiffRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core
      .Deprecated('Use AgentGitDiffRequest() / AgentGitDiffRequest.new instead')
  static AgentGitDiffRequest create() => AgentGitDiffRequest._();
  static $pb.GeneratedMessage $_createMessage() => AgentGitDiffRequest._();
  @$core.override
  AgentGitDiffRequest createEmptyInstance() => AgentGitDiffRequest._();
  @$core.pragma('dart2js:noInline')
  static AgentGitDiffRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<AgentGitDiffRequest>(
          AgentGitDiffRequest.$_createMessage);
  static AgentGitDiffRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get path => $_getSZ(1);
  @$pb.TagNumber(2)
  set path($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPath() => $_has(1);
  @$pb.TagNumber(2)
  void clearPath() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get untracked => $_getSZ(2);
  @$pb.TagNumber(3)
  set untracked($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasUntracked() => $_has(2);
  @$pb.TagNumber(3)
  void clearUntracked() => $_clearField(3);
}

class StreamEventsRequest extends $pb.GeneratedMessage {
  factory StreamEventsRequest({
    $core.Iterable<$core.String>? events,
    $core.String? processesLimit,
  }) {
    final result = StreamEventsRequest._();
    if (events != null) result.events.addAll(events);
    if (processesLimit != null) result.processesLimit = processesLimit;
    return result;
  }

  StreamEventsRequest._();

  factory StreamEventsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StreamEventsRequest()..mergeFromBuffer(data, registry);
  factory StreamEventsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StreamEventsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'StreamEventsRequest',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: StreamEventsRequest.$_createMessage)
    ..pPS(1, _omitFieldNames ? '' : 'events')
    ..aOS(2, _omitFieldNames ? '' : 'processesLimit')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StreamEventsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StreamEventsRequest copyWith(void Function(StreamEventsRequest) updates) =>
      super.copyWith((message) => updates(message as StreamEventsRequest))
          as StreamEventsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core
      .Deprecated('Use StreamEventsRequest() / StreamEventsRequest.new instead')
  static StreamEventsRequest create() => StreamEventsRequest._();
  static $pb.GeneratedMessage $_createMessage() => StreamEventsRequest._();
  @$core.override
  StreamEventsRequest createEmptyInstance() => StreamEventsRequest._();
  @$core.pragma('dart2js:noInline')
  static StreamEventsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<StreamEventsRequest>(
          StreamEventsRequest.$_createMessage);
  static StreamEventsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<$core.String> get events => $_getList(0);

  @$pb.TagNumber(2)
  $core.String get processesLimit => $_getSZ(1);
  @$pb.TagNumber(2)
  set processesLimit($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasProcessesLimit() => $_has(1);
  @$pb.TagNumber(2)
  void clearProcessesLimit() => $_clearField(2);
}

class StreamEvent extends $pb.GeneratedMessage {
  factory StreamEvent({
    $core.String? event,
    $core.List<$core.int>? data,
  }) {
    final result = StreamEvent._();
    if (event != null) result.event = event;
    if (data != null) result.data = data;
    return result;
  }

  StreamEvent._();

  factory StreamEvent.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StreamEvent()..mergeFromBuffer(data, registry);
  factory StreamEvent.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StreamEvent()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'StreamEvent',
      package:
          const $pb.PackageName(_omitMessageNames ? '' : 'maidcafe.daemon.v1'),
      createEmptyInstance: StreamEvent.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'event')
    ..a<$core.List<$core.int>>(
        2, _omitFieldNames ? '' : 'data', $pb.PbFieldType.OY)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StreamEvent clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StreamEvent copyWith(void Function(StreamEvent) updates) =>
      super.copyWith((message) => updates(message as StreamEvent))
          as StreamEvent;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use StreamEvent() / StreamEvent.new instead')
  static StreamEvent create() => StreamEvent._();
  static $pb.GeneratedMessage $_createMessage() => StreamEvent._();
  @$core.override
  StreamEvent createEmptyInstance() => StreamEvent._();
  @$core.pragma('dart2js:noInline')
  static StreamEvent getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<StreamEvent>(
          StreamEvent.$_createMessage);
  static StreamEvent? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get event => $_getSZ(0);
  @$pb.TagNumber(1)
  set event($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasEvent() => $_has(0);
  @$pb.TagNumber(1)
  void clearEvent() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.List<$core.int> get data => $_getN(1);
  @$pb.TagNumber(2)
  set data($core.List<$core.int> value) => $_setBytes(1, value);
  @$pb.TagNumber(2)
  $core.bool hasData() => $_has(1);
  @$pb.TagNumber(2)
  void clearData() => $_clearField(2);
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
