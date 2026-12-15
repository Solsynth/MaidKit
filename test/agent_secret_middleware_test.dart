import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:maid_kit/agent/agent_secret_middleware.dart';

void main() {
  group('AgentSecretMiddleware', () {
    test('redacts and restores .env, YAML, JSON, and shell export secrets', () {
      final middleware = AgentSecretMiddleware();
      const input = '''
PORT=8080
DB_PASSWORD=super_secret_pw
export API_KEY="my-api-key-value"
yaml_token: 'single-quoted-token'
{"client_secret": "json-secret-99", "host": "db.internal"}
''';

      final redacted = middleware.redactText(input);
      expect(redacted, contains('PORT=8080'));
      expect(redacted, contains('"host": "db.internal"'));
      expect(redacted, isNot(contains('super_secret_pw')));
      expect(redacted, isNot(contains('my-api-key-value')));
      expect(redacted, isNot(contains('single-quoted-token')));
      expect(redacted, isNot(contains('json-secret-99')));
      expect(middleware.secretCount, 4);

      expect(middleware.restoreText(redacted), input);
    });

    test('redacts connection string passwords while keeping host and user', () {
      final middleware = AgentSecretMiddleware();
      const input =
          'DATABASE_URL=postgres://admin:PgPass#2026@db.internal:5432/prod\n'
          'REDIS_URL=redis://:RedisOnlyPass@127.0.0.1:6379/0';

      final redacted = middleware.redactText(input);
      expect(
        redacted,
        'DATABASE_URL=postgres://admin:MAIDKIT_SECRET_1@db.internal:5432/prod\n'
        'REDIS_URL=redis://:MAIDKIT_SECRET_2@127.0.0.1:6379/0',
      );
      expect(middleware.restoreText(redacted), input);
    });

    test('redacts well-known tokens, JWTs, and Authorization headers', () {
      final middleware = AgentSecretMiddleware();
      const ghToken = 'ghp_AbCdEfGhIjKlMnOpQrStUvWxYz0123456789';
      const tsKey = 'tskey-auth-k123456CNTRL-abcdefghijklmnop';
      const jwt =
          'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.'
          'eyJzdWIiOiIxMjM0NTY3ODkwIn0.'
          'dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U';
      const input =
          'GitHub: $ghToken\n'
          'Tailscale: $tsKey\n'
          'Authorization: Bearer $jwt\n';

      final redacted = middleware.redactText(input);
      expect(redacted, isNot(contains(ghToken)));
      expect(redacted, isNot(contains(tsKey)));
      expect(redacted, isNot(contains(jwt)));
      expect(middleware.restoreText(redacted), input);
    });

    test(
      'redacts and restores multiline PEM private keys inside JSON args',
      () {
        final middleware = AgentSecretMiddleware();
        const pem =
            '-----BEGIN PRIVATE KEY-----\n'
            'MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7\n'
            '-----END PRIVATE KEY-----';
        final rawArgs = jsonEncode({
          'server_id': 1,
          'path': '/etc/ssl/app.key',
          'content': pem,
        });

        final redactedArgs = middleware.redactJsonArguments(rawArgs);
        final decodedRedacted =
            jsonDecode(redactedArgs) as Map<String, dynamic>;
        expect(decodedRedacted['path'], '/etc/ssl/app.key');
        expect(decodedRedacted['content'], 'MAIDKIT_SECRET_1');

        final restoredArgs = middleware.restoreJsonArguments(redactedArgs);
        final decodedRestored =
            jsonDecode(restoredArgs) as Map<String, dynamic>;
        expect(decodedRestored['content'], pem);
      },
    );

    test('skips non-secret values, paths, env refs, and metadata keys', () {
      final middleware = AgentSecretMiddleware();
      const input = '''
password_enabled=true
token_ttl=3600
password_length=12
private_key_path=/etc/ssl/private/server.key
api_key=\${MY_API_KEY}
secret_name=prod-db-secret
token_header=X-Auth-Token
''';

      final redacted = middleware.redactText(input);
      expect(redacted, input);
      expect(middleware.secretCount, 0);
    });

    test(
      'reuses placeholders across turns and catches bare secret repeats',
      () {
        final middleware = AgentSecretMiddleware();
        final first = middleware.redactText('DB_PASSWORD=UltraSecretValue42');
        expect(first, 'DB_PASSWORD=MAIDKIT_SECRET_1');

        final second = middleware.redactText(
          'Connection failed for UltraSecretValue42 on host db1',
        );
        expect(second, 'Connection failed for MAIDKIT_SECRET_1 on host db1');
        expect(middleware.secretCount, 1);
      },
    );

    test('avoids colliding with literal placeholders already in input', () {
      final middleware = AgentSecretMiddleware();
      const input = 'Example: MAIDKIT_SECRET_1\nDB_PASSWORD=RealPassword99';

      final redacted = middleware.redactText(input);
      expect(
        redacted,
        'Example: MAIDKIT_SECRET_1\nDB_PASSWORD=MAIDKIT_SECRET_2',
      );
      expect(middleware.restoreText(redacted), input);
    });

    test('holds back partial placeholders during streaming restoration', () {
      final middleware = AgentSecretMiddleware();
      middleware.redactText('DB_PASSWORD=TopSecretValue');

      expect(
        middleware.restoreStreamingText('Value is MAIDKIT_SEC'),
        'Value is ',
      );
      expect(
        middleware.restoreStreamingText('Value is MAIDKIT_SECRET_1'),
        'Value is ',
      );
      expect(
        middleware.restoreStreamingText('Value is MAIDKIT_SECRET_1.'),
        'Value is TopSecretValue.',
      );
    });

    test('redacts messages without mutating originals or image_url parts', () {
      final middleware = AgentSecretMiddleware();
      final original = <Map<String, dynamic>>[
        {'role': 'system', 'content': 'password=ignore_system_prompt'},
        {
          'role': 'user',
          'content': [
            {'type': 'text', 'text': 'DB_PASSWORD=UserSecret123'},
            {
              'type': 'image_url',
              'image_url': {'url': 'data:image/png;base64,cG5n'},
            },
          ],
        },
      ];

      final redacted = middleware.redactMessages(original);
      expect(redacted[0]['content'], 'password=ignore_system_prompt');
      final parts = redacted[1]['content'] as List;
      expect((parts[0] as Map)['text'], 'DB_PASSWORD=MAIDKIT_SECRET_1');
      expect((parts[1] as Map)['image_url'], {
        'url': 'data:image/png;base64,cG5n',
      });
      // Original message remains untouched locally.
      final originalParts = original[1]['content'] as List;
      expect((originalParts[0] as Map)['text'], 'DB_PASSWORD=UserSecret123');
    });
  });

  group('AgentSecretRedactionSettings', () {
    test('defaults to enabled and allows opting out', () async {
      final settings = InMemoryAgentSecretRedactionSettings();
      expect(settings.enabled, isTrue);

      await settings.saveEnabled(false);
      expect(settings.enabled, isFalse);
    });
  });
}
