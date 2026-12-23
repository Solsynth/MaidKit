// This is a generated file - do not edit.
//
// Generated from daemon.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports
// ignore_for_file: unused_import

import 'dart:convert' as $convert;
import 'dart:core' as $core;
import 'dart:typed_data' as $typed_data;

@$core.Deprecated('Use emptyDescriptor instead')
const Empty$json = {
  '1': 'Empty',
};

/// Descriptor for `Empty`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List emptyDescriptor =
    $convert.base64Decode('CgVFbXB0eQ==');

@$core.Deprecated('Use apiRequestDescriptor instead')
const ApiRequest$json = {
  '1': 'ApiRequest',
  '2': [
    {'1': 'method', '3': 1, '4': 1, '5': 9, '10': 'method'},
    {'1': 'path', '3': 2, '4': 1, '5': 9, '10': 'path'},
    {
      '1': 'query',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.maidcafe.daemon.v1.ApiRequest.QueryEntry',
      '10': 'query'
    },
    {'1': 'body', '3': 4, '4': 1, '5': 12, '10': 'body'},
    {'1': 'content_type', '3': 5, '4': 1, '5': 9, '10': 'contentType'},
    {'1': 'invoked_by', '3': 6, '4': 1, '5': 9, '10': 'invokedBy'},
    {
      '1': 'headers',
      '3': 7,
      '4': 3,
      '5': 11,
      '6': '.maidcafe.daemon.v1.ApiRequest.HeadersEntry',
      '10': 'headers'
    },
  ],
  '3': [ApiRequest_QueryEntry$json, ApiRequest_HeadersEntry$json],
};

@$core.Deprecated('Use apiRequestDescriptor instead')
const ApiRequest_QueryEntry$json = {
  '1': 'QueryEntry',
  '2': [
    {'1': 'key', '3': 1, '4': 1, '5': 9, '10': 'key'},
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
  ],
  '7': {'7': true},
};

@$core.Deprecated('Use apiRequestDescriptor instead')
const ApiRequest_HeadersEntry$json = {
  '1': 'HeadersEntry',
  '2': [
    {'1': 'key', '3': 1, '4': 1, '5': 9, '10': 'key'},
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
  ],
  '7': {'7': true},
};

/// Descriptor for `ApiRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List apiRequestDescriptor = $convert.base64Decode(
    'CgpBcGlSZXF1ZXN0EhYKBm1ldGhvZBgBIAEoCVIGbWV0aG9kEhIKBHBhdGgYAiABKAlSBHBhdG'
    'gSPwoFcXVlcnkYAyADKAsyKS5tYWlkY2FmZS5kYWVtb24udjEuQXBpUmVxdWVzdC5RdWVyeUVu'
    'dHJ5UgVxdWVyeRISCgRib2R5GAQgASgMUgRib2R5EiEKDGNvbnRlbnRfdHlwZRgFIAEoCVILY2'
    '9udGVudFR5cGUSHQoKaW52b2tlZF9ieRgGIAEoCVIJaW52b2tlZEJ5EkUKB2hlYWRlcnMYByAD'
    'KAsyKy5tYWlkY2FmZS5kYWVtb24udjEuQXBpUmVxdWVzdC5IZWFkZXJzRW50cnlSB2hlYWRlcn'
    'MaOAoKUXVlcnlFbnRyeRIQCgNrZXkYASABKAlSA2tleRIUCgV2YWx1ZRgCIAEoCVIFdmFsdWU6'
    'AjgBGjoKDEhlYWRlcnNFbnRyeRIQCgNrZXkYASABKAlSA2tleRIUCgV2YWx1ZRgCIAEoCVIFdm'
    'FsdWU6AjgB');

@$core.Deprecated('Use apiResponseDescriptor instead')
const ApiResponse$json = {
  '1': 'ApiResponse',
  '2': [
    {'1': 'status', '3': 1, '4': 1, '5': 5, '10': 'status'},
    {'1': 'body', '3': 2, '4': 1, '5': 12, '10': 'body'},
    {
      '1': 'headers',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.maidcafe.daemon.v1.ApiResponse.HeadersEntry',
      '10': 'headers'
    },
  ],
  '3': [ApiResponse_HeadersEntry$json],
};

@$core.Deprecated('Use apiResponseDescriptor instead')
const ApiResponse_HeadersEntry$json = {
  '1': 'HeadersEntry',
  '2': [
    {'1': 'key', '3': 1, '4': 1, '5': 9, '10': 'key'},
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
  ],
  '7': {'7': true},
};

/// Descriptor for `ApiResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List apiResponseDescriptor = $convert.base64Decode(
    'CgtBcGlSZXNwb25zZRIWCgZzdGF0dXMYASABKAVSBnN0YXR1cxISCgRib2R5GAIgASgMUgRib2'
    'R5EkYKB2hlYWRlcnMYAyADKAsyLC5tYWlkY2FmZS5kYWVtb24udjEuQXBpUmVzcG9uc2UuSGVh'
    'ZGVyc0VudHJ5UgdoZWFkZXJzGjoKDEhlYWRlcnNFbnRyeRIQCgNrZXkYASABKAlSA2tleRIUCg'
    'V2YWx1ZRgCIAEoCVIFdmFsdWU6AjgB');

@$core.Deprecated('Use jsonResponseDescriptor instead')
const JsonResponse$json = {
  '1': 'JsonResponse',
  '2': [
    {'1': 'status', '3': 1, '4': 1, '5': 5, '10': 'status'},
    {'1': 'json', '3': 2, '4': 1, '5': 12, '10': 'json'},
    {
      '1': 'headers',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.maidcafe.daemon.v1.JsonResponse.HeadersEntry',
      '10': 'headers'
    },
  ],
  '3': [JsonResponse_HeadersEntry$json],
};

@$core.Deprecated('Use jsonResponseDescriptor instead')
const JsonResponse_HeadersEntry$json = {
  '1': 'HeadersEntry',
  '2': [
    {'1': 'key', '3': 1, '4': 1, '5': 9, '10': 'key'},
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
  ],
  '7': {'7': true},
};

/// Descriptor for `JsonResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List jsonResponseDescriptor = $convert.base64Decode(
    'CgxKc29uUmVzcG9uc2USFgoGc3RhdHVzGAEgASgFUgZzdGF0dXMSEgoEanNvbhgCIAEoDFIEan'
    'NvbhJHCgdoZWFkZXJzGAMgAygLMi0ubWFpZGNhZmUuZGFlbW9uLnYxLkpzb25SZXNwb25zZS5I'
    'ZWFkZXJzRW50cnlSB2hlYWRlcnMaOgoMSGVhZGVyc0VudHJ5EhAKA2tleRgBIAEoCVIDa2V5Eh'
    'QKBXZhbHVlGAIgASgJUgV2YWx1ZToCOAE=');

@$core.Deprecated('Use jsonBodyDescriptor instead')
const JsonBody$json = {
  '1': 'JsonBody',
  '2': [
    {'1': 'json', '3': 1, '4': 1, '5': 12, '10': 'json'},
  ],
};

/// Descriptor for `JsonBody`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List jsonBodyDescriptor =
    $convert.base64Decode('CghKc29uQm9keRISCgRqc29uGAEgASgMUgRqc29u');

@$core.Deprecated('Use healthResponseDescriptor instead')
const HealthResponse$json = {
  '1': 'HealthResponse',
  '2': [
    {'1': 'ok', '3': 1, '4': 1, '5': 8, '10': 'ok'},
    {'1': 'mode', '3': 2, '4': 1, '5': 9, '10': 'mode'},
    {'1': 'id', '3': 3, '4': 1, '5': 9, '10': 'id'},
    {'1': 'version', '3': 4, '4': 1, '5': 9, '10': 'version'},
    {'1': 'transport', '3': 5, '4': 1, '5': 9, '10': 'transport'},
  ],
};

/// Descriptor for `HealthResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List healthResponseDescriptor = $convert.base64Decode(
    'Cg5IZWFsdGhSZXNwb25zZRIOCgJvaxgBIAEoCFICb2sSEgoEbW9kZRgCIAEoCVIEbW9kZRIOCg'
    'JpZBgDIAEoCVICaWQSGAoHdmVyc2lvbhgEIAEoCVIHdmVyc2lvbhIcCgl0cmFuc3BvcnQYBSAB'
    'KAlSCXRyYW5zcG9ydA==');

@$core.Deprecated('Use infoRequestDescriptor instead')
const InfoRequest$json = {
  '1': 'InfoRequest',
};

/// Descriptor for `InfoRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List infoRequestDescriptor =
    $convert.base64Decode('CgtJbmZvUmVxdWVzdA==');

@$core.Deprecated('Use infoResponseDescriptor instead')
const InfoResponse$json = {
  '1': 'InfoResponse',
  '2': [
    {'1': 'json', '3': 1, '4': 1, '5': 12, '10': 'json'},
  ],
};

/// Descriptor for `InfoResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List infoResponseDescriptor =
    $convert.base64Decode('CgxJbmZvUmVzcG9uc2USEgoEanNvbhgBIAEoDFIEanNvbg==');

@$core.Deprecated('Use metricsHistoryRequestDescriptor instead')
const MetricsHistoryRequest$json = {
  '1': 'MetricsHistoryRequest',
  '2': [
    {'1': 'from', '3': 1, '4': 1, '5': 9, '10': 'from'},
    {'1': 'to', '3': 2, '4': 1, '5': 9, '10': 'to'},
    {'1': 'before', '3': 3, '4': 1, '5': 9, '10': 'before'},
    {'1': 'limit', '3': 4, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `MetricsHistoryRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List metricsHistoryRequestDescriptor = $convert.base64Decode(
    'ChVNZXRyaWNzSGlzdG9yeVJlcXVlc3QSEgoEZnJvbRgBIAEoCVIEZnJvbRIOCgJ0bxgCIAEoCV'
    'ICdG8SFgoGYmVmb3JlGAMgASgJUgZiZWZvcmUSFAoFbGltaXQYBCABKAlSBWxpbWl0');

@$core.Deprecated('Use idRequestDescriptor instead')
const IdRequest$json = {
  '1': 'IdRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
  ],
};

/// Descriptor for `IdRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List idRequestDescriptor =
    $convert.base64Decode('CglJZFJlcXVlc3QSDgoCaWQYASABKAlSAmlk');

@$core.Deprecated('Use nameRequestDescriptor instead')
const NameRequest$json = {
  '1': 'NameRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
  ],
};

/// Descriptor for `NameRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List nameRequestDescriptor =
    $convert.base64Decode('CgtOYW1lUmVxdWVzdBISCgRuYW1lGAEgASgJUgRuYW1l');

@$core.Deprecated('Use projectRequestDescriptor instead')
const ProjectRequest$json = {
  '1': 'ProjectRequest',
  '2': [
    {'1': 'project', '3': 1, '4': 1, '5': 9, '10': 'project'},
  ],
};

/// Descriptor for `ProjectRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List projectRequestDescriptor = $convert
    .base64Decode('Cg5Qcm9qZWN0UmVxdWVzdBIYCgdwcm9qZWN0GAEgASgJUgdwcm9qZWN0');

@$core.Deprecated('Use pathRequestDescriptor instead')
const PathRequest$json = {
  '1': 'PathRequest',
  '2': [
    {'1': 'path', '3': 1, '4': 1, '5': 9, '10': 'path'},
  ],
};

/// Descriptor for `PathRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List pathRequestDescriptor =
    $convert.base64Decode('CgtQYXRoUmVxdWVzdBISCgRwYXRoGAEgASgJUgRwYXRo');

@$core.Deprecated('Use limitRequestDescriptor instead')
const LimitRequest$json = {
  '1': 'LimitRequest',
  '2': [
    {'1': 'limit', '3': 1, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `LimitRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List limitRequestDescriptor =
    $convert.base64Decode('CgxMaW1pdFJlcXVlc3QSFAoFbGltaXQYASABKAlSBWxpbWl0');

@$core.Deprecated('Use containerLogsRequestDescriptor instead')
const ContainerLogsRequest$json = {
  '1': 'ContainerLogsRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'source', '3': 2, '4': 1, '5': 9, '10': 'source'},
    {'1': 'lines', '3': 3, '4': 1, '5': 9, '10': 'lines'},
  ],
};

/// Descriptor for `ContainerLogsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List containerLogsRequestDescriptor = $convert.base64Decode(
    'ChRDb250YWluZXJMb2dzUmVxdWVzdBIOCgJpZBgBIAEoCVICaWQSFgoGc291cmNlGAIgASgJUg'
    'Zzb3VyY2USFAoFbGluZXMYAyABKAlSBWxpbmVz');

@$core.Deprecated('Use processesRequestDescriptor instead')
const ProcessesRequest$json = {
  '1': 'ProcessesRequest',
  '2': [
    {'1': 'limit', '3': 1, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `ProcessesRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List processesRequestDescriptor = $convert
    .base64Decode('ChBQcm9jZXNzZXNSZXF1ZXN0EhQKBWxpbWl0GAEgASgJUgVsaW1pdA==');

@$core.Deprecated('Use watchedProcessRequestDescriptor instead')
const WatchedProcessRequest$json = {
  '1': 'WatchedProcessRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
  ],
};

/// Descriptor for `WatchedProcessRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List watchedProcessRequestDescriptor =
    $convert.base64Decode(
        'ChVXYXRjaGVkUHJvY2Vzc1JlcXVlc3QSEgoEbmFtZRgBIAEoCVIEbmFtZQ==');

@$core.Deprecated('Use processHistoryRequestDescriptor instead')
const ProcessHistoryRequest$json = {
  '1': 'ProcessHistoryRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
    {'1': 'from', '3': 2, '4': 1, '5': 9, '10': 'from'},
    {'1': 'to', '3': 3, '4': 1, '5': 9, '10': 'to'},
    {'1': 'limit', '3': 4, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `ProcessHistoryRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List processHistoryRequestDescriptor = $convert.base64Decode(
    'ChVQcm9jZXNzSGlzdG9yeVJlcXVlc3QSEgoEbmFtZRgBIAEoCVIEbmFtZRISCgRmcm9tGAIgAS'
    'gJUgRmcm9tEg4KAnRvGAMgASgJUgJ0bxIUCgVsaW1pdBgEIAEoCVIFbGltaXQ=');

@$core.Deprecated('Use notifyRequestDescriptor instead')
const NotifyRequest$json = {
  '1': 'NotifyRequest',
  '2': [
    {'1': 'kind', '3': 1, '4': 1, '5': 9, '10': 'kind'},
    {'1': 'title', '3': 2, '4': 1, '5': 9, '10': 'title'},
    {'1': 'subtitle', '3': 3, '4': 1, '5': 9, '10': 'subtitle'},
    {'1': 'body', '3': 4, '4': 1, '5': 9, '10': 'body'},
    {'1': 'metadata_json', '3': 5, '4': 1, '5': 12, '10': 'metadataJson'},
  ],
};

/// Descriptor for `NotifyRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List notifyRequestDescriptor = $convert.base64Decode(
    'Cg1Ob3RpZnlSZXF1ZXN0EhIKBGtpbmQYASABKAlSBGtpbmQSFAoFdGl0bGUYAiABKAlSBXRpdG'
    'xlEhoKCHN1YnRpdGxlGAMgASgJUghzdWJ0aXRsZRISCgRib2R5GAQgASgJUgRib2R5EiMKDW1l'
    'dGFkYXRhX2pzb24YBSABKAxSDG1ldGFkYXRhSnNvbg==');

@$core.Deprecated('Use actionRequestDescriptor instead')
const ActionRequest$json = {
  '1': 'ActionRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
    {'1': 'body', '3': 2, '4': 1, '5': 12, '10': 'body'},
    {'1': 'invoked_by', '3': 3, '4': 1, '5': 9, '10': 'invokedBy'},
    {'1': 'signature', '3': 4, '4': 1, '5': 9, '10': 'signature'},
  ],
};

/// Descriptor for `ActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List actionRequestDescriptor = $convert.base64Decode(
    'Cg1BY3Rpb25SZXF1ZXN0EhIKBG5hbWUYASABKAlSBG5hbWUSEgoEYm9keRgCIAEoDFIEYm9keR'
    'IdCgppbnZva2VkX2J5GAMgASgJUglpbnZva2VkQnkSHAoJc2lnbmF0dXJlGAQgASgJUglzaWdu'
    'YXR1cmU=');

@$core.Deprecated('Use containerActionRequestDescriptor instead')
const ContainerActionRequest$json = {
  '1': 'ContainerActionRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'action', '3': 2, '4': 1, '5': 9, '10': 'action'},
    {'1': 'json', '3': 3, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 4, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `ContainerActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List containerActionRequestDescriptor = $convert.base64Decode(
    'ChZDb250YWluZXJBY3Rpb25SZXF1ZXN0Eg4KAmlkGAEgASgJUgJpZBIWCgZhY3Rpb24YAiABKA'
    'lSBmFjdGlvbhISCgRqc29uGAMgASgMUgRqc29uEh0KCmludm9rZWRfYnkYBCABKAlSCWludm9r'
    'ZWRCeQ==');

@$core.Deprecated('Use killProcessRequestDescriptor instead')
const KillProcessRequest$json = {
  '1': 'KillProcessRequest',
  '2': [
    {'1': 'pid', '3': 1, '4': 1, '5': 5, '10': 'pid'},
    {'1': 'json', '3': 2, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 3, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `KillProcessRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List killProcessRequestDescriptor = $convert.base64Decode(
    'ChJLaWxsUHJvY2Vzc1JlcXVlc3QSEAoDcGlkGAEgASgFUgNwaWQSEgoEanNvbhgCIAEoDFIEan'
    'NvbhIdCgppbnZva2VkX2J5GAMgASgJUglpbnZva2VkQnk=');

@$core.Deprecated('Use systemdActionRequestDescriptor instead')
const SystemdActionRequest$json = {
  '1': 'SystemdActionRequest',
  '2': [
    {'1': 'unit', '3': 1, '4': 1, '5': 9, '10': 'unit'},
    {'1': 'action', '3': 2, '4': 1, '5': 9, '10': 'action'},
    {'1': 'json', '3': 3, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 4, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `SystemdActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List systemdActionRequestDescriptor = $convert.base64Decode(
    'ChRTeXN0ZW1kQWN0aW9uUmVxdWVzdBISCgR1bml0GAEgASgJUgR1bml0EhYKBmFjdGlvbhgCIA'
    'EoCVIGYWN0aW9uEhIKBGpzb24YAyABKAxSBGpzb24SHQoKaW52b2tlZF9ieRgEIAEoCVIJaW52'
    'b2tlZEJ5');

@$core.Deprecated('Use packageActionRequestDescriptor instead')
const PackageActionRequest$json = {
  '1': 'PackageActionRequest',
  '2': [
    {'1': 'action', '3': 1, '4': 1, '5': 9, '10': 'action'},
    {'1': 'json', '3': 2, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 3, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `PackageActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List packageActionRequestDescriptor = $convert.base64Decode(
    'ChRQYWNrYWdlQWN0aW9uUmVxdWVzdBIWCgZhY3Rpb24YASABKAlSBmFjdGlvbhISCgRqc29uGA'
    'IgASgMUgRqc29uEh0KCmludm9rZWRfYnkYAyABKAlSCWludm9rZWRCeQ==');

@$core.Deprecated('Use firewallActionRequestDescriptor instead')
const FirewallActionRequest$json = {
  '1': 'FirewallActionRequest',
  '2': [
    {'1': 'action', '3': 1, '4': 1, '5': 9, '10': 'action'},
    {'1': 'json', '3': 2, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 3, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `FirewallActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List firewallActionRequestDescriptor = $convert.base64Decode(
    'ChVGaXJld2FsbEFjdGlvblJlcXVlc3QSFgoGYWN0aW9uGAEgASgJUgZhY3Rpb24SEgoEanNvbh'
    'gCIAEoDFIEanNvbhIdCgppbnZva2VkX2J5GAMgASgJUglpbnZva2VkQnk=');

@$core.Deprecated('Use composeActionRequestDescriptor instead')
const ComposeActionRequest$json = {
  '1': 'ComposeActionRequest',
  '2': [
    {'1': 'project', '3': 1, '4': 1, '5': 9, '10': 'project'},
    {'1': 'action', '3': 2, '4': 1, '5': 9, '10': 'action'},
    {'1': 'json', '3': 3, '4': 1, '5': 12, '10': 'json'},
    {'1': 'invoked_by', '3': 4, '4': 1, '5': 9, '10': 'invokedBy'},
  ],
};

/// Descriptor for `ComposeActionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List composeActionRequestDescriptor = $convert.base64Decode(
    'ChRDb21wb3NlQWN0aW9uUmVxdWVzdBIYCgdwcm9qZWN0GAEgASgJUgdwcm9qZWN0EhYKBmFjdG'
    'lvbhgCIAEoCVIGYWN0aW9uEhIKBGpzb24YAyABKAxSBGpzb24SHQoKaW52b2tlZF9ieRgEIAEo'
    'CVIJaW52b2tlZEJ5');

@$core.Deprecated('Use getTaskRequestDescriptor instead')
const GetTaskRequest$json = {
  '1': 'GetTaskRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'since', '3': 2, '4': 1, '5': 9, '10': 'since'},
  ],
};

/// Descriptor for `GetTaskRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getTaskRequestDescriptor = $convert.base64Decode(
    'Cg5HZXRUYXNrUmVxdWVzdBIOCgJpZBgBIAEoCVICaWQSFAoFc2luY2UYAiABKAlSBXNpbmNl');

@$core.Deprecated('Use fileStatRequestDescriptor instead')
const FileStatRequest$json = {
  '1': 'FileStatRequest',
  '2': [
    {'1': 'path', '3': 1, '4': 1, '5': 9, '10': 'path'},
    {'1': 'follow', '3': 2, '4': 1, '5': 8, '9': 0, '10': 'follow', '17': true},
  ],
  '8': [
    {'1': '_follow'},
  ],
};

/// Descriptor for `FileStatRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List fileStatRequestDescriptor = $convert.base64Decode(
    'Cg9GaWxlU3RhdFJlcXVlc3QSEgoEcGF0aBgBIAEoCVIEcGF0aBIbCgZmb2xsb3cYAiABKAhIAF'
    'IGZm9sbG93iAEBQgkKB19mb2xsb3c=');

@$core.Deprecated('Use fileContentRequestDescriptor instead')
const FileContentRequest$json = {
  '1': 'FileContentRequest',
  '2': [
    {'1': 'path', '3': 1, '4': 1, '5': 9, '10': 'path'},
    {'1': 'offset', '3': 2, '4': 1, '5': 9, '10': 'offset'},
    {'1': 'limit', '3': 3, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `FileContentRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List fileContentRequestDescriptor = $convert.base64Decode(
    'ChJGaWxlQ29udGVudFJlcXVlc3QSEgoEcGF0aBgBIAEoCVIEcGF0aBIWCgZvZmZzZXQYAiABKA'
    'lSBm9mZnNldBIUCgVsaW1pdBgDIAEoCVIFbGltaXQ=');

@$core.Deprecated('Use fileContentResponseDescriptor instead')
const FileContentResponse$json = {
  '1': 'FileContentResponse',
  '2': [
    {'1': 'content', '3': 1, '4': 1, '5': 12, '10': 'content'},
    {'1': 'size', '3': 2, '4': 1, '5': 3, '10': 'size'},
  ],
};

/// Descriptor for `FileContentResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List fileContentResponseDescriptor = $convert.base64Decode(
    'ChNGaWxlQ29udGVudFJlc3BvbnNlEhgKB2NvbnRlbnQYASABKAxSB2NvbnRlbnQSEgoEc2l6ZR'
    'gCIAEoA1IEc2l6ZQ==');

@$core.Deprecated('Use fileWriteContentRequestDescriptor instead')
const FileWriteContentRequest$json = {
  '1': 'FileWriteContentRequest',
  '2': [
    {'1': 'path', '3': 1, '4': 1, '5': 9, '10': 'path'},
    {'1': 'content', '3': 2, '4': 1, '5': 12, '10': 'content'},
  ],
};

/// Descriptor for `FileWriteContentRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List fileWriteContentRequestDescriptor =
    $convert.base64Decode(
        'ChdGaWxlV3JpdGVDb250ZW50UmVxdWVzdBISCgRwYXRoGAEgASgJUgRwYXRoEhgKB2NvbnRlbn'
        'QYAiABKAxSB2NvbnRlbnQ=');

@$core.Deprecated('Use terminalSessionsRequestDescriptor instead')
const TerminalSessionsRequest$json = {
  '1': 'TerminalSessionsRequest',
  '2': [
    {'1': 'user', '3': 1, '4': 1, '5': 9, '10': 'user'},
  ],
};

/// Descriptor for `TerminalSessionsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List terminalSessionsRequestDescriptor =
    $convert.base64Decode(
        'ChdUZXJtaW5hbFNlc3Npb25zUmVxdWVzdBISCgR1c2VyGAEgASgJUgR1c2Vy');

@$core.Deprecated('Use killTerminalSessionRequestDescriptor instead')
const KillTerminalSessionRequest$json = {
  '1': 'KillTerminalSessionRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
    {'1': 'user', '3': 2, '4': 1, '5': 9, '10': 'user'},
  ],
};

/// Descriptor for `KillTerminalSessionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List killTerminalSessionRequestDescriptor =
    $convert.base64Decode(
        'ChpLaWxsVGVybWluYWxTZXNzaW9uUmVxdWVzdBISCgRuYW1lGAEgASgJUgRuYW1lEhIKBHVzZX'
        'IYAiABKAlSBHVzZXI=');

@$core.Deprecated('Use terminalOpenDescriptor instead')
const TerminalOpen$json = {
  '1': 'TerminalOpen',
  '2': [
    {'1': 'shell', '3': 1, '4': 1, '5': 9, '10': 'shell'},
    {'1': 'user', '3': 2, '4': 1, '5': 9, '10': 'user'},
    {'1': 'tmux', '3': 3, '4': 1, '5': 9, '10': 'tmux'},
    {'1': 'cols', '3': 4, '4': 1, '5': 5, '10': 'cols'},
    {'1': 'rows', '3': 5, '4': 1, '5': 5, '10': 'rows'},
  ],
};

/// Descriptor for `TerminalOpen`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List terminalOpenDescriptor = $convert.base64Decode(
    'CgxUZXJtaW5hbE9wZW4SFAoFc2hlbGwYASABKAlSBXNoZWxsEhIKBHVzZXIYAiABKAlSBHVzZX'
    'ISEgoEdG11eBgDIAEoCVIEdG11eBISCgRjb2xzGAQgASgFUgRjb2xzEhIKBHJvd3MYBSABKAVS'
    'BHJvd3M=');

@$core.Deprecated('Use terminalResizeDescriptor instead')
const TerminalResize$json = {
  '1': 'TerminalResize',
  '2': [
    {'1': 'cols', '3': 1, '4': 1, '5': 5, '10': 'cols'},
    {'1': 'rows', '3': 2, '4': 1, '5': 5, '10': 'rows'},
  ],
};

/// Descriptor for `TerminalResize`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List terminalResizeDescriptor = $convert.base64Decode(
    'Cg5UZXJtaW5hbFJlc2l6ZRISCgRjb2xzGAEgASgFUgRjb2xzEhIKBHJvd3MYAiABKAVSBHJvd3'
    'M=');

@$core.Deprecated('Use terminalClientMessageDescriptor instead')
const TerminalClientMessage$json = {
  '1': 'TerminalClientMessage',
  '2': [
    {
      '1': 'open',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.maidcafe.daemon.v1.TerminalOpen',
      '9': 0,
      '10': 'open'
    },
    {'1': 'input', '3': 2, '4': 1, '5': 12, '9': 0, '10': 'input'},
    {
      '1': 'resize',
      '3': 3,
      '4': 1,
      '5': 11,
      '6': '.maidcafe.daemon.v1.TerminalResize',
      '9': 0,
      '10': 'resize'
    },
  ],
  '8': [
    {'1': 'frame'},
  ],
};

/// Descriptor for `TerminalClientMessage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List terminalClientMessageDescriptor = $convert.base64Decode(
    'ChVUZXJtaW5hbENsaWVudE1lc3NhZ2USNgoEb3BlbhgBIAEoCzIgLm1haWRjYWZlLmRhZW1vbi'
    '52MS5UZXJtaW5hbE9wZW5IAFIEb3BlbhIWCgVpbnB1dBgCIAEoDEgAUgVpbnB1dBI8CgZyZXNp'
    'emUYAyABKAsyIi5tYWlkY2FmZS5kYWVtb24udjEuVGVybWluYWxSZXNpemVIAFIGcmVzaXplQg'
    'cKBWZyYW1l');

@$core.Deprecated('Use terminalServerMessageDescriptor instead')
const TerminalServerMessage$json = {
  '1': 'TerminalServerMessage',
  '2': [
    {'1': 'output', '3': 1, '4': 1, '5': 12, '9': 0, '10': 'output'},
    {'1': 'text', '3': 2, '4': 1, '5': 9, '9': 0, '10': 'text'},
  ],
  '8': [
    {'1': 'frame'},
  ],
};

/// Descriptor for `TerminalServerMessage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List terminalServerMessageDescriptor = $convert.base64Decode(
    'ChVUZXJtaW5hbFNlcnZlck1lc3NhZ2USGAoGb3V0cHV0GAEgASgMSABSBm91dHB1dBIUCgR0ZX'
    'h0GAIgASgJSABSBHRleHRCBwoFZnJhbWU=');

@$core.Deprecated('Use agentCapabilitiesRequestDescriptor instead')
const AgentCapabilitiesRequest$json = {
  '1': 'AgentCapabilitiesRequest',
  '2': [
    {'1': 'agent', '3': 1, '4': 1, '5': 9, '10': 'agent'},
    {'1': 'cwd', '3': 2, '4': 1, '5': 9, '10': 'cwd'},
    {'1': 'refresh', '3': 3, '4': 1, '5': 9, '10': 'refresh'},
  ],
};

/// Descriptor for `AgentCapabilitiesRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentCapabilitiesRequestDescriptor =
    $convert.base64Decode(
        'ChhBZ2VudENhcGFiaWxpdGllc1JlcXVlc3QSFAoFYWdlbnQYASABKAlSBWFnZW50EhAKA2N3ZB'
        'gCIAEoCVIDY3dkEhgKB3JlZnJlc2gYAyABKAlSB3JlZnJlc2g=');

@$core.Deprecated('Use agentSessionsRequestDescriptor instead')
const AgentSessionsRequest$json = {
  '1': 'AgentSessionsRequest',
  '2': [
    {'1': 'include_archived', '3': 1, '4': 1, '5': 9, '10': 'includeArchived'},
  ],
};

/// Descriptor for `AgentSessionsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentSessionsRequestDescriptor = $convert.base64Decode(
    'ChRBZ2VudFNlc3Npb25zUmVxdWVzdBIpChBpbmNsdWRlX2FyY2hpdmVkGAEgASgJUg9pbmNsdW'
    'RlQXJjaGl2ZWQ=');

@$core.Deprecated('Use agentPermissionRequestDescriptor instead')
const AgentPermissionRequest$json = {
  '1': 'AgentPermissionRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'request_id', '3': 2, '4': 1, '5': 9, '10': 'requestId'},
    {'1': 'json', '3': 3, '4': 1, '5': 12, '10': 'json'},
  ],
};

/// Descriptor for `AgentPermissionRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentPermissionRequestDescriptor =
    $convert.base64Decode(
        'ChZBZ2VudFBlcm1pc3Npb25SZXF1ZXN0Eg4KAmlkGAEgASgJUgJpZBIdCgpyZXF1ZXN0X2lkGA'
        'IgASgJUglyZXF1ZXN0SWQSEgoEanNvbhgDIAEoDFIEanNvbg==');

@$core.Deprecated('Use agentEventsRequestDescriptor instead')
const AgentEventsRequest$json = {
  '1': 'AgentEventsRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'since', '3': 2, '4': 1, '5': 9, '10': 'since'},
    {'1': 'wait', '3': 3, '4': 1, '5': 9, '10': 'wait'},
  ],
};

/// Descriptor for `AgentEventsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentEventsRequestDescriptor = $convert.base64Decode(
    'ChJBZ2VudEV2ZW50c1JlcXVlc3QSDgoCaWQYASABKAlSAmlkEhQKBXNpbmNlGAIgASgJUgVzaW'
    '5jZRISCgR3YWl0GAMgASgJUgR3YWl0');

@$core.Deprecated('Use agentEventsStreamRequestDescriptor instead')
const AgentEventsStreamRequest$json = {
  '1': 'AgentEventsStreamRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'since', '3': 2, '4': 1, '5': 9, '10': 'since'},
  ],
};

/// Descriptor for `AgentEventsStreamRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentEventsStreamRequestDescriptor =
    $convert.base64Decode(
        'ChhBZ2VudEV2ZW50c1N0cmVhbVJlcXVlc3QSDgoCaWQYASABKAlSAmlkEhQKBXNpbmNlGAIgAS'
        'gJUgVzaW5jZQ==');

@$core.Deprecated('Use agentBodyRequestDescriptor instead')
const AgentBodyRequest$json = {
  '1': 'AgentBodyRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'json', '3': 2, '4': 1, '5': 12, '10': 'json'},
  ],
};

/// Descriptor for `AgentBodyRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentBodyRequestDescriptor = $convert.base64Decode(
    'ChBBZ2VudEJvZHlSZXF1ZXN0Eg4KAmlkGAEgASgJUgJpZBISCgRqc29uGAIgASgMUgRqc29u');

@$core.Deprecated('Use agentFsListRequestDescriptor instead')
const AgentFsListRequest$json = {
  '1': 'AgentFsListRequest',
  '2': [
    {'1': 'path', '3': 1, '4': 1, '5': 9, '10': 'path'},
    {'1': 'limit', '3': 2, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `AgentFsListRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentFsListRequestDescriptor = $convert.base64Decode(
    'ChJBZ2VudEZzTGlzdFJlcXVlc3QSEgoEcGF0aBgBIAEoCVIEcGF0aBIUCgVsaW1pdBgCIAEoCV'
    'IFbGltaXQ=');

@$core.Deprecated('Use agentFsCompleteRequestDescriptor instead')
const AgentFsCompleteRequest$json = {
  '1': 'AgentFsCompleteRequest',
  '2': [
    {'1': 'cwd', '3': 1, '4': 1, '5': 9, '10': 'cwd'},
    {'1': 'path', '3': 2, '4': 1, '5': 9, '10': 'path'},
    {'1': 'limit', '3': 3, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `AgentFsCompleteRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentFsCompleteRequestDescriptor =
    $convert.base64Decode(
        'ChZBZ2VudEZzQ29tcGxldGVSZXF1ZXN0EhAKA2N3ZBgBIAEoCVIDY3dkEhIKBHBhdGgYAiABKA'
        'lSBHBhdGgSFAoFbGltaXQYAyABKAlSBWxpbWl0');

@$core.Deprecated('Use agentCompleteRequestDescriptor instead')
const AgentCompleteRequest$json = {
  '1': 'AgentCompleteRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'path', '3': 2, '4': 1, '5': 9, '10': 'path'},
    {'1': 'limit', '3': 3, '4': 1, '5': 9, '10': 'limit'},
  ],
};

/// Descriptor for `AgentCompleteRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentCompleteRequestDescriptor = $convert.base64Decode(
    'ChRBZ2VudENvbXBsZXRlUmVxdWVzdBIOCgJpZBgBIAEoCVICaWQSEgoEcGF0aBgCIAEoCVIEcG'
    'F0aBIUCgVsaW1pdBgDIAEoCVIFbGltaXQ=');

@$core.Deprecated('Use agentPreviewRequestDescriptor instead')
const AgentPreviewRequest$json = {
  '1': 'AgentPreviewRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'path', '3': 2, '4': 1, '5': 9, '10': 'path'},
  ],
};

/// Descriptor for `AgentPreviewRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentPreviewRequestDescriptor = $convert.base64Decode(
    'ChNBZ2VudFByZXZpZXdSZXF1ZXN0Eg4KAmlkGAEgASgJUgJpZBISCgRwYXRoGAIgASgJUgRwYX'
    'Ro');

@$core.Deprecated('Use agentGitDiffRequestDescriptor instead')
const AgentGitDiffRequest$json = {
  '1': 'AgentGitDiffRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'path', '3': 2, '4': 1, '5': 9, '10': 'path'},
    {'1': 'untracked', '3': 3, '4': 1, '5': 9, '10': 'untracked'},
  ],
};

/// Descriptor for `AgentGitDiffRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List agentGitDiffRequestDescriptor = $convert.base64Decode(
    'ChNBZ2VudEdpdERpZmZSZXF1ZXN0Eg4KAmlkGAEgASgJUgJpZBISCgRwYXRoGAIgASgJUgRwYX'
    'RoEhwKCXVudHJhY2tlZBgDIAEoCVIJdW50cmFja2Vk');

@$core.Deprecated('Use streamEventsRequestDescriptor instead')
const StreamEventsRequest$json = {
  '1': 'StreamEventsRequest',
  '2': [
    {'1': 'events', '3': 1, '4': 3, '5': 9, '10': 'events'},
    {'1': 'processes_limit', '3': 2, '4': 1, '5': 9, '10': 'processesLimit'},
  ],
};

/// Descriptor for `StreamEventsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List streamEventsRequestDescriptor = $convert.base64Decode(
    'ChNTdHJlYW1FdmVudHNSZXF1ZXN0EhYKBmV2ZW50cxgBIAMoCVIGZXZlbnRzEicKD3Byb2Nlc3'
    'Nlc19saW1pdBgCIAEoCVIOcHJvY2Vzc2VzTGltaXQ=');

@$core.Deprecated('Use streamEventDescriptor instead')
const StreamEvent$json = {
  '1': 'StreamEvent',
  '2': [
    {'1': 'event', '3': 1, '4': 1, '5': 9, '10': 'event'},
    {'1': 'data', '3': 2, '4': 1, '5': 12, '10': 'data'},
  ],
};

/// Descriptor for `StreamEvent`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List streamEventDescriptor = $convert.base64Decode(
    'CgtTdHJlYW1FdmVudBIUCgVldmVudBgBIAEoCVIFZXZlbnQSEgoEZGF0YRgCIAEoDFIEZGF0YQ'
    '==');
