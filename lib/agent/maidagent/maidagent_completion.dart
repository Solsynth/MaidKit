import 'package:flutter/services.dart';

/// What an autocomplete request at the caret is asking for.
class MaidAgentCompletionQuery {
  const MaidAgentCompletionQuery({
    required this.query,
    required this.hasAtPrefix,
  });

  /// The path prefix to complete inside the session's working directory.
  final String query;

  /// Whether the token began with `@` (a file mention) so accepting the
  /// suggestion keeps the `@` prefix.
  final bool hasAtPrefix;
}

/// Reads the caret token and decides whether it should open file completion.
///
/// `@` alone asks for the top-level entries, `@src/` narrows that path, and
/// relative path tokens (`lib/`, `./`, `src/main`) complete without `@`.
/// Slash commands (`/` at the start of a token) belong to the composer's own
/// command picker and are left alone here.
MaidAgentCompletionQuery? maidAgentCompletionQuery(
  String text, {
  TextSelection? selection,
}) {
  final cursor = selection != null && selection.isValid
      ? selection.baseOffset.clamp(0, text.length)
      : text.length;
  final before = text.substring(0, cursor);
  final match = RegExp(r'([^\s]*)$').firstMatch(before);
  final rawToken = match?.group(1) ?? '';
  final isMention = rawToken.startsWith('@');
  final isPathToken =
      !isMention &&
      !rawToken.startsWith('/') &&
      (rawToken.contains('/') || rawToken.startsWith('.'));
  if (!isMention && !isPathToken) return null;
  return MaidAgentCompletionQuery(
    query: isMention ? rawToken.substring(1) : rawToken,
    hasAtPrefix: isMention,
  );
}
