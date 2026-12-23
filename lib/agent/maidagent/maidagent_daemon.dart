import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';

import 'package:maid_kit/servers/maidcafe_grpc.dart';
import 'package:maid_kit/servers/maidcafe_stream.dart';
import 'package:maid_kit/shared/services/user_agent.dart';

import 'maidagent_agents.dart';
import 'maidagent_models.dart';

bool _acceptHttpStatus(int? status) =>
    status != null && status >= 200 && status < 400;

bool _isMissingRoute(DioException error) {
  if (error.response?.statusCode != 404) return false;
  final data = error.response?.data;
  return !(data is Map && data['error'] != null);
}

/// Client for the MaidCafe daemon's `maidagent` module (`/api/v1/agent`).
///
/// Rides the shared [MaidCafeStreamSession]'s resolved route and credential
/// (including its SSH forward) without opening a second connection. Requests
/// are JSON over that route; long-polls stay under the session's timeout.
class MaidAgentDaemonClient {
  MaidAgentDaemonClient(MaidCafeStreamSession session)
    : _session = session,
      _dio = maidKitDio(
        Dio(
          BaseOptions(
            baseUrl: session.baseUrl,
            headers: session.agentSecret == null
                ? null
                : {'Authorization': 'Bearer ${session.agentSecret}'},
            validateStatus: _acceptHttpStatus,
            connectTimeout: const Duration(seconds: 3),
            sendTimeout: const Duration(seconds: 10),
            receiveTimeout: const Duration(seconds: 10),
          ),
        ),
      );

  final MaidCafeStreamSession _session;
  final Dio _dio;

  void close() => _dio.close(force: true);

  String _sessionPath(String id, [String suffix = '']) =>
      '/api/v1/agent/sessions/${Uri.encodeComponent(id)}$suffix';

  Map<String, dynamic> _responseMap(Response<Object?> response) {
    final status = response.statusCode ?? 500;
    final data = response.data;
    if (status == 401) {
      throw const MaidCafeUnauthorizedException();
    }
    if (status >= 400) {
      final message = data is Map ? data['error']?.toString() : null;
      throw StateError(message ?? 'MaidCafe HTTP request failed ($status).');
    }
    if (data is! Map) {
      throw StateError('MaidCafe returned an invalid response.');
    }
    return data.map((key, value) => MapEntry(key.toString(), value));
  }

  Future<Map<String, dynamic>> _get(String path) async {
    if (_session.usesGrpc) {
      return _session.grpcInvokeJson(
        'GET',
        path,
        secret: _session.agentSecret,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.get<Object?>(path);
      return _responseMap(response);
    } on DioException catch (error) {
      if (_isMissingRoute(error)) throw MaidCafeRouteMissingException(path);
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  Future<Map<String, dynamic>> _post(String path, {Object? body}) async {
    if (_session.usesGrpc) {
      return _session.grpcInvokeJson(
        'POST',
        path,
        body: body,
        secret: _session.agentSecret,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.post<Object?>(
        path,
        data: body,
        options: Options(contentType: Headers.jsonContentType),
      );
      return _responseMap(response);
    } on DioException catch (error) {
      if (_isMissingRoute(error)) throw MaidCafeRouteMissingException(path);
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  Future<Map<String, dynamic>> _patch(String path, {Object? body}) async {
    if (_session.usesGrpc) {
      return _session.grpcInvokeJson(
        'PATCH',
        path,
        body: body,
        secret: _session.agentSecret,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.patch<Object?>(
        path,
        data: body,
        options: Options(contentType: Headers.jsonContentType),
      );
      return _responseMap(response);
    } on DioException catch (error) {
      if (_isMissingRoute(error)) throw MaidCafeRouteMissingException(path);
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  Future<Map<String, dynamic>> _delete(String path) async {
    if (_session.usesGrpc) {
      return _session.grpcInvokeJson(
        'DELETE',
        path,
        secret: _session.agentSecret,
        detectMissingRoute: true,
      );
    }
    try {
      final response = await _dio.delete<Object?>(path);
      return _responseMap(response);
    } on DioException catch (error) {
      if (_isMissingRoute(error)) throw MaidCafeRouteMissingException(path);
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
  }

  String _dioError(DioException error) {
    final data = error.response?.data;
    if (data is Map && data['error'] != null) return data['error'].toString();
    return error.message ?? 'MaidCafe HTTP request failed.';
  }

  /// Whether this daemon has the module enabled. A daemon that predates the
  /// module answers 404; one that disabled it answers 403 with a named error.
  Future<bool> probe() async {
    try {
      final result = await _get('/api/v1/agent/health');
      return result['ok'] == true;
    } on MaidCafeRouteMissingException {
      return false;
    } on StateError catch (error) {
      final message = error.message.toLowerCase();
      if (message.contains('agent module disabled') ||
          message.contains('not found')) {
        return false;
      }
      rethrow;
    }
  }

  /// Returns the authenticated agent-module health payload. Throws
  /// [MaidCafeUnauthorizedException] on a rejected credential and
  /// [MaidCafeRouteMissingException] on a daemon without this module.
  Future<Map<String, dynamic>> healthDetails() => _get('/api/v1/agent/health');

  Future<List<MaidAgentSession>> sessions({
    required int serverId,
    required String hostName,
    bool includeArchived = false,
  }) async {
    final path = includeArchived
        ? '/api/v1/agent/sessions?include_archived=true'
        : '/api/v1/agent/sessions';
    final payload = await _get(path);
    return parseMaidAgentDaemonSessions(
      payload,
      serverId: serverId,
      hostName: hostName,
    );
  }

  /// Reads one session snapshot, including historic conversations restored
  /// from the daemon's history directory.
  Future<MaidAgentSession> session(
    String id, {
    required int serverId,
    required String hostName,
  }) async {
    final payload = await _get(_sessionPath(id));
    final raw = payload['session'];
    if (raw is! Map) {
      throw StateError('The daemon did not return the session.');
    }
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<MaidAgentEventPage> events(
    String id, {
    int since = 0,
    Duration wait = Duration.zero,
    int? serverId,
    String? hostName,
  }) async {
    // The Dio client's receive timeout is 10s, so cap the long-poll under it.
    final effectiveWait = wait > const Duration(seconds: 8)
        ? const Duration(seconds: 8)
        : wait;
    final query = <String, String>{
      if (since > 0) 'since': '$since',
      if (effectiveWait > Duration.zero) 'wait': '${effectiveWait.inSeconds}s',
    };
    final path = _sessionPath(id, '/events');
    final uri = query.isEmpty
        ? path
        : '$path?${Uri(queryParameters: query).query}';
    final payload = await _get(uri);
    return _parseEventPage(
      payload,
      since: since,
      serverId: serverId,
      hostName: hostName,
    );
  }

  /// Opens the daemon's Server-Sent Events stream for one session. Each
  /// `events` frame is a page with the same shape as [events]. The stream ends
  /// when the session closes or the connection drops.
  Stream<MaidAgentEventPage> eventsStream(
    String id, {
    int since = 0,
    int? serverId,
    String? hostName,
  }) async* {
    if (_session.usesGrpc) {
      final streamPath = _sessionPath(
        id,
        '/stream${since > 0 ? '?since=$since' : ''}',
      );
      try {
        await for (final frame in _session.grpcAgentEventsStream(
          id,
          since: since,
        )) {
          if (frame.event == 'hello' || frame.data.isEmpty) continue;
          Object? decoded;
          try {
            decoded = jsonDecode(utf8.decode(frame.data, allowMalformed: true));
          } catch (_) {
            continue;
          }
          if (decoded is! Map) continue;
          final payload = Map<String, dynamic>.from(decoded);
          if (frame.event == 'events') {
            yield _parseEventPage(
              payload,
              since: since,
              serverId: serverId,
              hostName: hostName,
            );
          } else if (frame.event == 'error') {
            throw StateError(
              payload['error']?.toString() ?? 'The agent event stream failed.',
            );
          }
        }
      } on MaidCafeGrpcException catch (error) {
        if (error.unauthenticated) {
          throw const MaidCafeUnauthorizedException();
        }
        if (error.unimplemented) {
          throw MaidCafeRouteMissingException(streamPath);
        }
        throw StateError(error.message);
      }
      return;
    }
    final query = since > 0
        ? '?${Uri(queryParameters: {'since': '$since'}).query}'
        : '';
    final path = _sessionPath(id, '/stream$query');
    Response<ResponseBody> response;
    try {
      response = await _dio.get<ResponseBody>(
        path,
        options: Options(
          responseType: ResponseType.stream,
          receiveTimeout: const Duration(minutes: 5),
          headers: const {'Accept': 'text/event-stream'},
        ),
      );
    } on DioException catch (error) {
      if (_isMissingRoute(error)) throw MaidCafeRouteMissingException(path);
      if (error.response?.statusCode == 401) {
        throw const MaidCafeUnauthorizedException();
      }
      throw StateError(_dioError(error));
    }
    final body = response.data;
    if (body == null) return;
    String? eventName;
    final data = StringBuffer();
    await for (final line in const LineSplitter().bind(
      utf8.decoder.bind(body.stream),
    )) {
      if (line.isEmpty) {
        final name = eventName?.trim();
        final payload = data.toString();
        eventName = null;
        data.clear();
        if (name == 'events' && payload.trim().isNotEmpty) {
          try {
            final decoded = jsonDecode(payload);
            if (decoded is Map) {
              yield _parseEventPage(
                Map<String, dynamic>.from(decoded),
                since: since,
                serverId: serverId,
                hostName: hostName,
              );
            }
          } catch (_) {
            // Skip one malformed frame; a later frame may be valid.
          }
        } else if (name == 'error') {
          String? message;
          try {
            final decoded = jsonDecode(payload);
            if (decoded is Map) message = decoded['error']?.toString();
          } catch (_) {}
          throw StateError(message ?? 'The agent event stream failed.');
        }
        continue;
      }
      if (line.startsWith(':')) continue;
      if (line.startsWith('event:')) {
        eventName = line.substring('event:'.length).trim();
      } else if (line.startsWith('data:')) {
        var value = line.substring('data:'.length);
        if (value.startsWith(' ')) value = value.substring(1);
        data.writeln(value);
      }
    }
  }

  MaidAgentEventPage _parseEventPage(
    Map<String, dynamic> payload, {
    required int since,
    int? serverId,
    String? hostName,
  }) {
    final rawEvents = payload['events'];
    final events = <MaidAgentEvent>[];
    if (rawEvents is List) {
      for (final item in rawEvents) {
        if (item is Map) {
          events.add(
            MaidAgentEvent.fromDaemonJson(Map<String, dynamic>.from(item)),
          );
        }
      }
    }
    final cursor = payload['cursor'];
    final rawState = payload['state'];
    MaidAgentHud? hud;
    MaidAgentSession? sessionState;
    if (rawState is Map) {
      final stateMap = Map<String, dynamic>.from(rawState);
      if (stateMap['hud'] is Map) {
        final parsed = MaidAgentHud.fromJson(
          Map<String, dynamic>.from(stateMap['hud'] as Map),
        );
        if (parsed.hasAnything) hud = parsed;
      }
      if (serverId != null && hostName != null && stateMap['id'] != null) {
        sessionState = MaidAgentSession.fromDaemonJson(
          stateMap,
          serverId: serverId,
          hostName: hostName,
        );
      }
    }
    MaidAgentSession? session;
    if (serverId != null && hostName != null && rawState is Map) {
      try {
        session = MaidAgentSession.fromDaemonJson(
          Map<String, dynamic>.from(rawState),
          serverId: serverId,
          hostName: hostName,
        );
      } catch (_) {
        session = null;
      }
    }
    final rawCommands =
        payload['commands'] ?? (rawState is Map ? rawState['commands'] : null);
    final commands = <MaidAgentSlashCommand>[];
    if (rawCommands is List) {
      for (final item in rawCommands) {
        if (item is! Map) continue;
        commands.add(
          MaidAgentSlashCommand.fromJson(Map<String, dynamic>.from(item)),
        );
      }
    }
    return MaidAgentEventPage(
      events: events,
      cursor: cursor is num ? cursor.toInt() : since,
      hud: hud,
      state: sessionState,
      commands: commands,
      session: session,
    );
  }

  Future<void> sendInput(
    String id,
    String text, {
    bool submit = true,
    String? mode,
  }) async {
    await _post(
      _sessionPath(id, '/input'),
      body: {'text': text, 'submit': submit, 'mode': ?mode},
    );
  }

  Future<void> sendKeys(String id, List<String> keys) async {
    await _post(_sessionPath(id, '/keys'), body: {'keys': keys});
  }

  Future<void> abort(String id) async {
    await _post(_sessionPath(id, '/abort'));
  }

  Future<MaidAgentSession?> archive(
    String id, {
    required int serverId,
    required String hostName,
  }) async {
    final payload = await _post(_sessionPath(id, '/archive'));
    final raw = payload['session'];
    if (raw is! Map) return null;
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<MaidAgentSession?> unarchive(
    String id, {
    required int serverId,
    required String hostName,
  }) async {
    final payload = await _post(_sessionPath(id, '/unarchive'));
    final raw = payload['session'];
    if (raw is! Map) return null;
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<MaidAgentSession?> ackAttention(
    String id, {
    required int serverId,
    required String hostName,
  }) async {
    final payload = await _post(_sessionPath(id, '/ack'));
    final raw = payload['session'];
    if (raw is! Map) return null;
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<void> clearQueue(String id) async {
    await _delete(_sessionPath(id, '/queue'));
  }

  Future<List<MaidAgentPermissionRequest>> pendingPermissions() async {
    final payload = await _get('/api/v1/agent/permissions');
    final raw = payload['permissions'];
    if (raw is! List) return const [];
    return [
      for (final item in raw)
        if (item is Map)
          MaidAgentPermissionRequest.fromJson(Map<String, dynamic>.from(item)),
    ];
  }

  Future<MaidAgentSession?> respondPermission(
    String sessionId,
    String requestId, {
    required String behavior,
    required int serverId,
    required String hostName,
    String? optionId,
    String? message,
  }) async {
    final payload = await _post(
      _sessionPath(sessionId, '/permissions/${Uri.encodeComponent(requestId)}'),
      body: {
        'behavior': behavior,
        if (optionId != null && optionId.trim().isNotEmpty)
          'option_id': optionId.trim(),
        if (message != null && message.trim().isNotEmpty)
          'message': message.trim(),
      },
    );
    final raw = payload['session'];
    if (raw is! Map) return null;
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<MaidAgentSession> start({
    required MaidAgentKind kind,
    required String cwd,
    required int serverId,
    required String hostName,
    String? title,
    String? backend,
    bool createDirectoryIfMissing = false,
    bool createWorktree = false,
    String? worktreeBranch,
    String? worktreeBase,
    String? systemPrompt,
    String? model,
    String? reasoningEffort,
    String? permissionMode,
  }) async {
    final payload = await _post(
      '/api/v1/agent/sessions',
      body: {
        'agent': maidAgentId(kind),
        'cwd': cwd,
        if (title != null && title.trim().isNotEmpty) 'title': title.trim(),
        if (backend != null && backend.trim().isNotEmpty) 'backend': backend,
        if (createDirectoryIfMissing) 'create_directory_if_missing': true,
        if (createWorktree) 'create_worktree': true,
        if (worktreeBranch != null && worktreeBranch.trim().isNotEmpty)
          'worktree_branch': worktreeBranch.trim(),
        if (worktreeBase != null && worktreeBase.trim().isNotEmpty)
          'worktree_base': worktreeBase.trim(),
        if (systemPrompt != null && systemPrompt.trim().isNotEmpty)
          'system_prompt': systemPrompt.trim(),
        if (model != null &&
            model.trim().isNotEmpty &&
            model.trim() != 'default')
          'model': model.trim(),
        if (reasoningEffort != null && reasoningEffort.trim().isNotEmpty)
          'reasoning_effort': reasoningEffort.trim(),
        if (permissionMode != null && permissionMode.trim().isNotEmpty)
          'permission_mode': permissionMode.trim(),
      },
    );
    final raw = payload['session'];
    if (raw is! Map) {
      throw StateError('The daemon did not return the started session.');
    }
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<MaidAgentSession> updateConfig(
    String id, {
    required int serverId,
    required String hostName,
    String? model,
    bool clearModel = false,
    String? reasoningEffort,
    bool clearReasoningEffort = false,
    MaidAgentPermissionMode? permissionMode,
    String? title,
  }) async {
    final payload = await _patch(
      _sessionPath(id, '/config'),
      body: {
        'title': ?title,
        if (clearModel) 'clear_model': true,
        if (model != null && model.trim().isNotEmpty) 'model': model.trim(),
        if (clearReasoningEffort) 'clear_reasoning_effort': true,
        if (reasoningEffort != null && reasoningEffort.trim().isNotEmpty)
          'reasoning_effort': reasoningEffort.trim(),
        if (permissionMode != null) 'permission_mode': permissionMode.name,
      },
    );
    final raw = payload['session'];
    if (raw is! Map) {
      throw StateError('The daemon did not return the updated session.');
    }
    return MaidAgentSession.fromDaemonJson(
      Map<String, dynamic>.from(raw),
      serverId: serverId,
      hostName: hostName,
    );
  }

  Future<Map<String, dynamic>?> capabilities({
    required MaidAgentKind kind,
    String? cwd,
    bool refresh = false,
  }) async {
    final query = Uri(
      queryParameters: {
        'agent': maidAgentId(kind),
        if (cwd != null && cwd.trim().isNotEmpty) 'cwd': cwd.trim(),
        if (refresh) 'refresh': '1',
      },
    ).query;
    final payload = await _get('/api/v1/agent/capabilities?$query');
    final raw = payload['capabilities'];
    if (raw is List && raw.isNotEmpty && raw.first is Map) {
      return Map<String, dynamic>.from(raw.first as Map);
    }
    return null;
  }

  Future<void> delete(String id) async {
    await _delete(_sessionPath(id));
  }

  Future<MaidAgentGitStatus> gitStatus(String id) async {
    final payload = await _get(_sessionPath(id, '/git/status'));
    final raw = payload['status'];
    if (raw is! Map) {
      throw StateError('The daemon did not return git status.');
    }
    return MaidAgentGitStatus.fromDaemonJson(Map<String, dynamic>.from(raw));
  }

  Future<String> gitDiff(
    String id, {
    String? path,
    bool untracked = false,
  }) async {
    final params = <String, String>{
      if (path != null && path.trim().isNotEmpty) 'path': path.trim(),
      if (untracked) 'untracked': 'true',
    };
    final suffix = params.isEmpty
        ? '/git/diff'
        : '/git/diff?${Uri(queryParameters: params).query}';
    final payload = await _get(_sessionPath(id, suffix));
    return payload['diff']?.toString() ?? '';
  }

  Future<List<MaidAgentFileEntry>> complete(
    String id,
    String prefix, {
    int limit = 50,
  }) async {
    final query = Uri(queryParameters: {'path': prefix, 'limit': '$limit'})
        .query;
    final payload = await _get(_sessionPath(id, '/complete?$query'));
    return _fileEntries(payload);
  }

  /// Lists one absolute directory for the workspace/folder picker.
  Future<List<MaidAgentFileEntry>> listDirectory(
    String path, {
    int limit = 200,
  }) async {
    final query = Uri(queryParameters: {'path': path, 'limit': '$limit'}).query;
    final payload = await _get('/api/v1/agent/fs/list?$query');
    return _fileEntries(payload);
  }

  /// Completes a path prefix against an absolute working directory before a
  /// session exists (draft composer `@` references).
  Future<List<MaidAgentFileEntry>> completePath({
    required String cwd,
    required String prefix,
    int limit = 50,
  }) async {
    final query = Uri(
      queryParameters: {'cwd': cwd, 'path': prefix, 'limit': '$limit'},
    ).query;
    final payload = await _get('/api/v1/agent/fs/complete?$query');
    return _fileEntries(payload);
  }

  List<MaidAgentFileEntry> _fileEntries(Map<String, dynamic> payload) {
    final raw = payload['entries'];
    if (raw is! List) return const [];
    return [
      for (final item in raw)
        if (item is Map)
          MaidAgentFileEntry.fromJson(Map<String, dynamic>.from(item)),
    ];
  }

  Future<MaidAgentFilePreview> preview(String id, String path) async {
    final query = Uri(queryParameters: {'path': path}).query;
    final payload = await _get(_sessionPath(id, '/preview?$query'));
    final raw = payload['file'];
    if (raw is! Map) {
      throw StateError('The daemon did not return a file preview.');
    }
    return MaidAgentFilePreview.fromJson(Map<String, dynamic>.from(raw));
  }

  Future<String> upload(
    String id,
    String name,
    Uint8List bytes, {
    String dir = '',
    bool temp = false,
  }) async {
    final payload = await _post(
      _sessionPath(id, '/files'),
      body: {
        'name': name,
        'dir': dir,
        if (temp) 'temp': true,
        'content_base64': base64Encode(bytes),
      },
    );
    return payload['path']?.toString() ?? name;
  }
}
