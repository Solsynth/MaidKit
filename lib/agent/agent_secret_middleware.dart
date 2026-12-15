import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// Persistence contract for whether outgoing agent requests redact secrets.
abstract interface class AgentSecretRedactionSettings {
  bool get enabled;

  Future<void> saveEnabled(bool value);
}

/// SharedPreferences-backed setting for agent secret redaction (enabled by
/// default so credentials in configs stay local unless the user opts out).
class AgentSecretRedactionPreferences implements AgentSecretRedactionSettings {
  AgentSecretRedactionPreferences(this._preferences, this.enabled);

  static const _enabledKey = 'agent_secret_redaction_enabled';
  final SharedPreferencesAsync _preferences;

  @override
  bool enabled;

  static Future<AgentSecretRedactionPreferences> load({
    SharedPreferencesAsync? preferences,
  }) async {
    final store = preferences ?? SharedPreferencesAsync();
    final value = await store.getBool(_enabledKey) ?? true;
    return AgentSecretRedactionPreferences(store, value);
  }

  @override
  Future<void> saveEnabled(bool value) async {
    await _preferences.setBool(_enabledKey, value);
    enabled = value;
  }
}

class InMemoryAgentSecretRedactionSettings
    implements AgentSecretRedactionSettings {
  InMemoryAgentSecretRedactionSettings({this.enabled = true});

  @override
  bool enabled;

  @override
  Future<void> saveEnabled(bool value) async => enabled = value;
}

/// Conversation-scoped middleware that replaces detected secrets with
/// deterministic placeholders before requests leave for a cloud provider, and
/// restores the original values in streamed replies, final assistant text,
/// reasoning content, and tool call arguments.
class AgentSecretMiddleware {
  static const placeholderPrefix = 'MAIDKIT_SECRET_';
  static final _placeholderPattern = RegExp(r'MAIDKIT_SECRET_(\d+)');

  /// System prompt note appended when redaction is active so the model keeps
  /// placeholders verbatim when editing files or proposing tool calls.
  static const systemPromptInstruction =
      'Sensitive values in prompts, config files, and tool outputs are '
      'replaced with placeholders such as MAIDKIT_SECRET_1 before reaching '
      'you. Keep these placeholders verbatim when editing files, writing '
      'commands, or replying; MaidKit restores the real values locally before '
      'display and execution.';

  final _secretToPlaceholder = <String, String>{};
  final _placeholderToSecret = <String, String>{};
  int _nextId = 1;

  /// Number of unique secrets currently tracked in this conversation vault.
  int get secretCount => _secretToPlaceholder.length;

  /// Clears all tracked secret mappings (called when starting or switching
  /// conversations).
  void clear() {
    _secretToPlaceholder.clear();
    _placeholderToSecret.clear();
    _nextId = 1;
  }

  /// Returns a deep-copied list of OpenAI chat messages with secrets replaced
  /// by placeholders. System messages are left untouched.
  List<Map<String, dynamic>> redactMessages(
    List<Map<String, dynamic>> messages,
  ) => [for (final message in messages) _redactMessage(message)];

  Map<String, dynamic> _redactMessage(Map<String, dynamic> message) {
    if (message['role'] == 'system') {
      return Map<String, dynamic>.from(message);
    }
    final copy = Map<String, dynamic>.from(message);
    final content = copy['content'];
    if (content is String) {
      copy['content'] = redactText(content);
    } else if (content is List) {
      copy['content'] = [for (final part in content) _redactContentPart(part)];
    }
    final reasoning = copy['reasoning_content'];
    if (reasoning is String) {
      copy['reasoning_content'] = redactText(reasoning);
    }
    final toolCalls = copy['tool_calls'];
    if (toolCalls is List) {
      copy['tool_calls'] = [
        for (final call in toolCalls) _redactToolCall(call),
      ];
    }
    return copy;
  }

  Object? _redactContentPart(Object? part) {
    if (part is! Map) return part;
    final map = Map<String, dynamic>.from(part);
    if (map['type'] == 'text' && map['text'] is String) {
      map['text'] = redactText(map['text'] as String);
    }
    return map;
  }

  Object? _redactToolCall(Object? call) {
    if (call is! Map) return call;
    final map = Map<String, dynamic>.from(call);
    final function = map['function'];
    if (function is Map) {
      final fnCopy = Map<String, dynamic>.from(function);
      final arguments = fnCopy['arguments'];
      if (arguments is String) {
        fnCopy['arguments'] = redactJsonArguments(arguments);
      }
      map['function'] = fnCopy;
    }
    return map;
  }

  /// Redacts secrets inside a JSON-encoded tool call arguments string while
  /// keeping the JSON valid (even for multiline secrets like PEM keys).
  String redactJsonArguments(String arguments) {
    if (arguments.isEmpty) return arguments;
    try {
      final decoded = jsonDecode(arguments);
      final redacted = _transformJsonValue(decoded, redactText);
      return jsonEncode(redacted);
    } catch (_) {
      return redactText(arguments);
    }
  }

  /// Restores placeholders inside a JSON-encoded tool call arguments string
  /// while properly re-escaping special characters (newlines, quotes, etc.).
  String restoreJsonArguments(String arguments) {
    if (arguments.isEmpty || _placeholderToSecret.isEmpty) return arguments;
    try {
      final decoded = jsonDecode(arguments);
      final restored = _transformJsonValue(decoded, restoreText);
      return jsonEncode(restored);
    } catch (_) {
      return restoreText(arguments);
    }
  }

  Object? _transformJsonValue(Object? value, String Function(String) fn) {
    if (value is String) return fn(value);
    if (value is List) {
      return [for (final item in value) _transformJsonValue(item, fn)];
    }
    if (value is Map) {
      return {
        for (final entry in value.entries)
          entry.key: _transformJsonValue(entry.value, fn),
      };
    }
    return value;
  }

  /// Replaces any known or newly detected secrets in [input] with placeholders.
  String redactText(String input) {
    if (input.isEmpty) return input;
    _avoidCollisionsWith(input);

    var result = _replaceKnownSecrets(input);

    // 1. Multiline PEM / PGP private key blocks.
    result = result.replaceAllMapped(_pemPrivateKeyPattern, (match) {
      return _register(match.group(0)!);
    });
    result = result.replaceAllMapped(_pgpPrivateKeyPattern, (match) {
      return _register(match.group(0)!);
    });

    // 2. Well-known API key / token formats & JWTs.
    for (final pattern in _knownTokenPatterns) {
      result = result.replaceAllMapped(pattern, (match) {
        final secret = match.group(0)!;
        if (_isPlaceholder(secret)) return secret;
        return _register(secret);
      });
    }

    // 3. Authorization headers & Bearer tokens.
    result = result.replaceAllMapped(_authHeaderPattern, (match) {
      final prefix = match.group(1)!;
      final secret = match.group(2)!;
      if (!_looksLikeSecretValue(secret)) return match.group(0)!;
      return '$prefix${_register(secret)}';
    });
    result = result.replaceAllMapped(_bearerTokenPattern, (match) {
      final prefix = match.group(1)!;
      final secret = match.group(2)!;
      if (!_looksLikeSecretValue(secret)) return match.group(0)!;
      return '$prefix${_register(secret)}';
    });

    // 4. Connection strings / URLs with embedded passwords.
    result = result.replaceAllMapped(_urlCredentialPattern, (match) {
      final prefix = match.group(1)!;
      final password = match.group(2)!;
      final suffix = match.group(3)!;
      if (!_looksLikeSecretValue(password)) return match.group(0)!;
      return '$prefix${_register(password)}$suffix';
    });

    // 5. Key-value assignments (.env, YAML, TOML, JSON, INI, shell export).
    result = result.replaceAllMapped(_keyValuePattern, (match) {
      final lead = match.group(1)!;
      final key = match.group(2)!;
      final separator = match.group(3)!;
      final doubleQuoted = match.group(4);
      final singleQuoted = match.group(5);
      final unquoted = match.group(6);

      if (_isExcludedKey(key)) return match.group(0)!;

      if (doubleQuoted != null) {
        if (!_looksLikeSecretValue(doubleQuoted)) return match.group(0)!;
        return '$lead$key$separator"${_register(doubleQuoted)}"';
      }
      if (singleQuoted != null) {
        if (!_looksLikeSecretValue(singleQuoted)) return match.group(0)!;
        return "$lead$key$separator'${_register(singleQuoted)}'";
      }
      if (unquoted != null) {
        if (!_looksLikeSecretValue(unquoted)) return match.group(0)!;
        return '$lead$key$separator${_register(unquoted)}';
      }
      return match.group(0)!;
    });

    return result;
  }

  /// Restores all placeholders in [input] back to their original secret values.
  String restoreText(String input) {
    if (input.isEmpty || _placeholderToSecret.isEmpty) return input;
    return input.replaceAllMapped(_placeholderPattern, (match) {
      final placeholder = match.group(0)!;
      return _placeholderToSecret[placeholder] ?? placeholder;
    });
  }

  /// Restores placeholders in an accumulated streaming response, holding back
  /// any trailing partial placeholder prefix (or complete placeholder at the
  /// very end that could still receive more digits) so placeholders do not
  /// flicker while tokens stream in.
  String restoreStreamingText(String accumulated) {
    if (accumulated.isEmpty || _placeholderToSecret.isEmpty) {
      return accumulated;
    }
    final safeEnd = _streamingSafeEnd(accumulated);
    if (safeEnd == 0) return '';
    return restoreText(accumulated.substring(0, safeEnd));
  }

  int _streamingSafeEnd(String text) {
    // If the buffer ends with `MAIDKIT_SECRET_\d+`, another digit could still
    // arrive (e.g. `MAIDKIT_SECRET_1` -> `MAIDKIT_SECRET_10`), so hold it back.
    final trailingComplete = _trailingPlaceholderPattern.firstMatch(text);
    if (trailingComplete != null) {
      return trailingComplete.start;
    }
    // Check if the buffer ends with a partial prefix of `MAIDKIT_SECRET_`.
    final maxCheck = text.length < placeholderPrefix.length
        ? text.length
        : placeholderPrefix.length;
    for (var len = maxCheck; len >= 1; len--) {
      final tail = text.substring(text.length - len);
      if (placeholderPrefix.startsWith(tail)) {
        return text.length - len;
      }
    }
    return text.length;
  }

  void _avoidCollisionsWith(String input) {
    for (final match in _placeholderPattern.allMatches(input)) {
      final token = match.group(0)!;
      if (_placeholderToSecret.containsKey(token)) continue;
      final number = int.tryParse(match.group(1)!);
      if (number != null && number >= _nextId) {
        _nextId = number + 1;
      }
    }
  }

  String _register(String secret) {
    final existing = _secretToPlaceholder[secret];
    if (existing != null) return existing;
    final placeholder = '$placeholderPrefix${_nextId++}';
    _secretToPlaceholder[secret] = placeholder;
    _placeholderToSecret[placeholder] = secret;
    return placeholder;
  }

  String _replaceKnownSecrets(String input) {
    if (_secretToPlaceholder.isEmpty) return input;
    final secrets = _secretToPlaceholder.keys.toList()
      ..sort((a, b) => b.length.compareTo(a.length));
    var result = input;
    for (final secret in secrets) {
      if (!result.contains(secret)) continue;
      final placeholder = _secretToPlaceholder[secret]!;
      result = result.replaceAll(secret, placeholder);
    }
    return result;
  }

  static bool _isPlaceholder(String value) =>
      _exactPlaceholderPattern.hasMatch(value);

  static bool _isExcludedKey(String rawKey) {
    final normalized = rawKey
        .replaceAll(
          RegExp(
            r'^["'
            "'"
            r']+|["'
            "'"
            r']+$',
          ),
          '',
        )
        .toLowerCase();
    return _excludedKeySuffixPattern.hasMatch(normalized);
  }

  static bool _looksLikeSecretValue(String raw) {
    final value = raw.trim();
    if (value.length < 3) return false;
    if (_isPlaceholder(value)) return false;
    // Skip environment variable references, template expressions, and obvious
    // non-secret placeholders.
    if (value.startsWith(r'$') ||
        value.startsWith('{{') ||
        value.startsWith('<%') ||
        (value.startsWith('<') && value.endsWith('>'))) {
      return false;
    }
    // Skip filesystem paths (e.g., private_key_file: /etc/ssl/server.key).
    if (_filePathPattern.hasMatch(value)) return false;
    // Skip pure numbers (e.g., token_ttl: 3600, max_password_age: 90).
    if (_pureNumberPattern.hasMatch(value)) return false;
    // Skip common non-secret keywords and masked dummy values.
    final lower = value.toLowerCase();
    if (_nonSecretLiterals.contains(lower)) return false;
    if (_repeatedMaskPattern.hasMatch(value)) return false;
    return true;
  }

  static final _exactPlaceholderPattern = RegExp(r'^MAIDKIT_SECRET_\d+$');
  static final _trailingPlaceholderPattern = RegExp(r'MAIDKIT_SECRET_\d+$');
  static final _pureNumberPattern = RegExp(r'^-?\d+(?:\.\d+)?$');
  static final _repeatedMaskPattern = RegExp(r'^[*xX•_-]{3,}$');
  static final _filePathPattern = RegExp(r'^(?:/|\./|\.\./|~/|[A-Za-z]:\\)');

  static const _nonSecretLiterals = {
    'true',
    'false',
    'null',
    'none',
    'nil',
    'undefined',
    'yes',
    'no',
    'on',
    'off',
    'enabled',
    'disabled',
    'required',
    'optional',
    'default',
    'auto',
    'string',
    'boolean',
    'number',
    'integer',
    'password',
    'secret',
    'token',
    'env',
    'file',
    'vault',
    'localhost',
    'changeme',
    'replace_me',
    'your_api_key',
    'your_secret_key',
    'your_password',
  };

  static final _pemPrivateKeyPattern = RegExp(
    r'-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]+?-----END [A-Z0-9 ]*PRIVATE KEY-----',
  );

  static final _pgpPrivateKeyPattern = RegExp(
    r'-----BEGIN PGP PRIVATE KEY BLOCK-----[\s\S]+?-----END PGP PRIVATE KEY BLOCK-----',
  );

  static final _knownTokenPatterns = <RegExp>[
    // OpenAI / Anthropic / Stripe secret keys.
    RegExp(r'\bsk-(?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{20,}\b'),
    RegExp(r'\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b'),
    RegExp(r'\bwhsec_[A-Za-z0-9]{16,}\b'),
    // GitHub tokens.
    RegExp(r'\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b'),
    RegExp(r'\bgithub_pat_[A-Za-z0-9_]{22,}\b'),
    // GitLab personal access tokens.
    RegExp(r'\bglpat-[A-Za-z0-9_-]{20,}\b'),
    // AWS access key IDs.
    RegExp(r'\b(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b'),
    // Google API keys.
    RegExp(r'\bAIza[0-9A-Za-z_-]{35}\b'),
    // Slack tokens.
    RegExp(r'\bxox[baprs]-[0-9A-Za-z-]{10,}\b'),
    // Tailscale auth/API/client keys.
    RegExp(r'\btskey-(?:auth|api|client)-[A-Za-z0-9_-]{10,}\b'),
    // npm / PyPI / HuggingFace / SendGrid / Square.
    RegExp(r'\bnpm_[A-Za-z0-9]{30,}\b'),
    RegExp(r'\bpypi-[A-Za-z0-9_-]{30,}\b'),
    RegExp(r'\bhf_[A-Za-z0-9]{20,}\b'),
    RegExp(r'\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}\b'),
    RegExp(r'\bsq0(?:atp|csp)-[A-Za-z0-9_-]{22,}\b'),
    // JWTs (header.payload.signature).
    RegExp(
      r'\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b',
    ),
  ];

  static final _authHeaderPattern = RegExp(
    r'((?:Authorization|Proxy-Authorization|X-Api-Key|X-Auth-Token)\s*[:=]\s*"?(?:(?:Bearer|Basic|Token|ApiKey)\s+)?)([^\s"'
    "'"
    r'\r\n;,]+)',
    caseSensitive: false,
  );

  static final _bearerTokenPattern = RegExp(
    r'(\bBearer\s+)([A-Za-z0-9._~+/=-]{16,})',
  );

  static final _urlCredentialPattern = RegExp(
    r'([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@"'
    "'"
    r'`]*:)([^/\s@"'
    "'"
    r'`]+)(@)',
  );

  static final _keyValuePattern = RegExp(
    r'(^|[\s,{])'
    r'((?:export\s+)?["'
    "'"
    r']?[A-Za-z0-9_.-]*(?:'
    r'password|passwd|pwd|passphrase|db[_-]?pass|'
    r'secret|api[_-]?key|access[_-]?key|private[_-]?key|signing[_-]?key|'
    r'encryption[_-]?key|master[_-]?key|auth[_-]?token|access[_-]?token|'
    r'refresh[_-]?token|id[_-]?token|client[_-]?secret|webhook[_-]?secret|'
    r'session[_-]?secret|jwt[_-]?secret|cookie[_-]?secret|token|credential'
    r')[A-Za-z0-9_.-]*["'
    "'"
    r']?)'
    r'(\s*[:=]\s*)'
    r'(?:"([^"\r\n]+)"|'
    "'"
    r"([^'\r\n]+)'"
    r'|([^\s"'
    "'"
    r'#;,}\]\r\n]+))',
    caseSensitive: false,
    multiLine: true,
  );

  static final _excludedKeySuffixPattern = RegExp(
    r'(?:^|[_.-])(?:'
    r'length|len|timeout|ttl|expiry|expires|expire|age|days|hours|minutes|'
    r'seconds|ms|count|limit|max|min|enabled|disabled|required|mode|type|'
    r'format|algo|algorithm|header|prefix|path|file|dir|url|uri|endpoint|'
    r'host|port|name|field|column|env|var|policy|strategy|provider|issuer|'
    r'audience|scope|scopes|rotation|interval|retries|retry'
    r')$',
  );
}
