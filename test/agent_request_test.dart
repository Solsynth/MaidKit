import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/agent/agent_attachment.dart';
import 'package:maid_kit/agent/agent_reasoning.dart';
import 'package:maid_kit/agent/agent_repository.dart';
import 'package:maid_kit/agent/agent_secret_middleware.dart';
import 'package:maid_kit/agent/ssh_agent_service.dart';

/// A stand-in for an OpenAI-compatible endpoint: it records the JSON body of
/// every chat completion and answers with scripted SSE frames, so the request
/// the service actually puts on the wire can be read back.
class _FakeEndpoint {
  HttpServer? _server;

  /// The decoded body of every request, in order.
  final bodies = <Map<String, dynamic>>[];

  /// Optional scripted SSE responses (list of `data: ...` JSON payloads per
  /// request). Defaults to one `"ok"` text chunk.
  final scriptedResponses = <List<Map<String, dynamic>>>[];

  /// Optional scripted non-streaming JSON responses (used when `stream: false`).
  final scriptedJsonResponses = <Map<String, dynamic>>[];

  String get baseUrl => 'http://127.0.0.1:${_server!.port}';

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server!.listen((request) async {
      final body =
          jsonDecode(await utf8.decodeStream(request)) as Map<String, dynamic>;
      bodies.add(body);
      if (body['stream'] == false) {
        final payload = scriptedJsonResponses.isNotEmpty
            ? scriptedJsonResponses.removeAt(0)
            : {
                'choices': [
                  {
                    'message': {'role': 'assistant', 'content': 'ok'},
                  },
                ],
              };
        request.response
          ..statusCode = 200
          ..headers.contentType = ContentType.json
          ..write(jsonEncode(payload));
        await request.response.close();
        return;
      }
      final frames = scriptedResponses.isNotEmpty
          ? scriptedResponses.removeAt(0)
          : const [
              {
                'choices': [
                  {
                    'delta': {'content': 'ok'},
                  },
                ],
              },
            ];
      request.response.statusCode = 200;
      for (final frame in frames) {
        request.response.write('data: ${jsonEncode(frame)}\n\n');
      }
      request.response.write('data: [DONE]\n\n');
      await request.response.close();
    });
  }

  Future<void> stop() async => _server?.close(force: true);
}

void main() {
  late _FakeEndpoint endpoint;

  setUp(() async {
    endpoint = _FakeEndpoint();
    await endpoint.start();
  });

  tearDown(() => endpoint.stop());

  SshAgentService service(
    AgentReasoning reasoning, {
    AgentSecretMiddleware? secretMiddleware,
  }) => SshAgentService(
    AgentConfiguration(
      providerId: 1,
      providerName: 'Test',
      apiKey: 'test-key',
      baseUrl: endpoint.baseUrl,
      model: 'test-model',
    ),
    reasoningEffort: reasoning.effort,
    secretMiddleware: secretMiddleware,
  );

  test('no chosen level leaves reasoning_effort off the request', () async {
    final turn = await service(AgentReasoning.modelDefault)
        .request(servers: const [], prompt: 'hello');

    expect(turn.text, 'ok');
    expect(endpoint.bodies.single.containsKey('reasoning_effort'), isFalse);
  });

  test('a chosen level rides every request as reasoning_effort', () async {
    await service(AgentReasoning.high)
        .request(servers: const [], prompt: 'hello');

    expect(endpoint.bodies.single['reasoning_effort'], 'high');
    expect(endpoint.bodies.single['model'], 'test-model');
  });

  test('attachments ride the user message as multimodal content', () async {
    const image = AgentAttachment(
      name: 'shot.png',
      content: 'data:image/png;base64,cG5n',
      isImage: true,
    );
    await service(AgentReasoning.modelDefault).request(
      servers: const [],
      prompt: agentUserContent('look', const [image]),
    );

    final messages = endpoint.bodies.single['messages'] as List;
    final content = (messages.last as Map)['content'] as List;
    expect(content, hasLength(2));
    expect(content.first, isA<Map<dynamic, dynamic>>());
    expect((content.last as Map)['image_url'], {
      'url': 'data:image/png;base64,cG5n',
    });
  });

  test('secret middleware redacts outbound requests and restores replies and tool calls', () async {
    final middleware = AgentSecretMiddleware();
    final agent = service(
      AgentReasoning.modelDefault,
      secretMiddleware: middleware,
    );

    // First turn: model replies with a split placeholder and proposes write_file.
    endpoint.scriptedResponses.add([
      {
        'choices': [
          {
            'delta': {'content': 'Updating with MAIDKIT_SEC'},
          },
        ],
      },
      {
        'choices': [
          {
            'delta': {'content': 'RET_1 now.'},
          },
        ],
      },
      {
        'choices': [
          {
            'delta': {
              'tool_calls': [
                {
                  'index': 0,
                  'id': 'call_1',
                  'type': 'function',
                  'function': {
                    'name': 'write_file',
                    'arguments': jsonEncode({
                      'server_id': 1,
                      'path': '/etc/app.env',
                      'content': 'PORT=8080\nDB_PASSWORD=MAIDKIT_SECRET_1\n',
                      'safe_to_run': false,
                    }),
                  },
                },
              ],
            },
          },
        ],
      },
    ]);

    final streamedSnapshots = <String>[];
    final turn = await agent.request(
      servers: const [],
      prompt: 'Set DB_PASSWORD=SuperSecretPass99 in /etc/app.env',
      onText: streamedSnapshots.add,
    );

    // Cloud provider never saw the real secret.
    final outboundJson = jsonEncode(endpoint.bodies.single);
    expect(outboundJson, isNot(contains('SuperSecretPass99')));
    expect(outboundJson, contains('MAIDKIT_SECRET_1'));

    // Streamed text did not flicker a partial placeholder and restored cleanly.
    expect(streamedSnapshots.any((s) => s.contains('MAIDKIT_SEC')), isFalse);
    expect(streamedSnapshots.last, 'Updating with SuperSecretPass99 now.');
    expect(turn.text, 'Updating with SuperSecretPass99 now.');

    // Tool call arguments were restored locally before execution.
    final proposal = turn.proposal!;
    expect(proposal.kind, AgentActionKind.writeFile);
    expect(
      proposal.arguments['content'],
      'PORT=8080\nDB_PASSWORD=SuperSecretPass99\n',
    );

    // Second turn: continueAfterExecution redacts both history and new tool output.
    endpoint.scriptedResponses.add([
      {
        'choices': [
          {
            'delta': {
              'content': 'Verified MAIDKIT_SECRET_1 and MAIDKIT_SECRET_2',
            },
          },
        ],
      },
    ]);
    final nextTurn = await agent.continueAfterExecution(
      servers: const [],
      history: const [
        {
          'role': 'user',
          'content': 'Set DB_PASSWORD=SuperSecretPass99 in /etc/app.env',
        },
      ],
      proposal: proposal,
      result: 'Wrote /etc/app.env\nAPI_KEY=sk-proj-1234567890abcdefghij12345',
    );

    final secondOutbound = jsonEncode(endpoint.bodies[1]);
    expect(secondOutbound, isNot(contains('SuperSecretPass99')));
    expect(
      secondOutbound,
      isNot(contains('sk-proj-1234567890abcdefghij12345')),
    );
    expect(secondOutbound, contains('MAIDKIT_SECRET_1'));
    expect(secondOutbound, contains('MAIDKIT_SECRET_2'));
    expect(
      nextTurn.text,
      'Verified SuperSecretPass99 and sk-proj-1234567890abcdefghij12345',
    );
  });

  test('opting out leaves secrets untouched on the wire', () async {
    await service(AgentReasoning.modelDefault)
        .request(servers: const [], prompt: 'DB_PASSWORD=SuperSecretPass99');

    final outboundJson = jsonEncode(endpoint.bodies.single);
    expect(outboundJson, contains('SuperSecretPass99'));
    expect(outboundJson, isNot(contains('MAIDKIT_SECRET_')));
  });

  test(
    'generateConversationTitle creates a clean topic title and redacts secrets',
    () async {
      final middleware = AgentSecretMiddleware();
      final agent = service(AgentReasoning.high, secretMiddleware: middleware);
      endpoint.scriptedJsonResponses.add({
        'choices': [
          {
            'message': {
              'role': 'assistant',
              'content': '<think>Need a concise title</think>\n"Update Database Credentials."',
            },
          },
        ],
      });

      final title = await agent.generateConversationTitle(
        userPrompt:
            'Please update DB_PASSWORD=SuperSecretPass99 in /etc/app.env',
        assistantReply: 'I will update /etc/app.env for you.',
      );

      expect(title, 'Update Database Credentials');
      final body = endpoint.bodies.single;
      expect(body['stream'], isFalse);
      expect(body.containsKey('tools'), isFalse);
      expect(body.containsKey('reasoning_effort'), isFalse);
      final outboundJson = jsonEncode(body);
      expect(outboundJson, isNot(contains('SuperSecretPass99')));
      expect(outboundJson, contains('MAIDKIT_SECRET_1'));
    },
  );

  test('sanitizeGeneratedTitle strips formatting and rejects placeholders', () {
    expect(
      SshAgentService.sanitizeGeneratedTitle('  Title: **Fix Nginx SSL**  '),
      'Fix Nginx SSL',
    );
    expect(
      SshAgentService.sanitizeGeneratedTitle('「修复 Nginx 证书配置。」'),
      '修复 Nginx 证书配置',
    );
    expect(
      SshAgentService.sanitizeGeneratedTitle(
        'Rotate MAIDKIT_SECRET_1 in production',
      ),
      isNull,
    );
    expect(
      SshAgentService.sanitizeGeneratedTitle('<think>only thinking</think>'),
      isNull,
    );
  });
}
