import 'package:flutter/material.dart' as flutter;
import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:highlight/highlight.dart' show Node, highlight;
import 'package:markdown/markdown.dart' as md;
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import 'package:maid_kit/theme.dart';

/// Island-style Markdown renderer modeled after Solian's `MarkdownTextContent`
/// and `SolarMarkdownContent`.
///
/// Renders `MarkdownBody` non-selectably inside a single [SelectionArea] so
/// drag-selection runs smoothly across paragraphs, headings, lists, and code
/// blocks. Uses MaidKit's tonal surface ramp (`surfaceContainerLowest` code
/// wells, `surfaceContainerHigh` language bars, no borders or dividers).
class MaidKitMarkdownContent extends StatelessWidget {
  const MaidKitMarkdownContent({
    super.key,
    required this.content,
    this.selectable = true,
    this.textStyle,
    this.onLinkTap,
  });

  final String content;
  final bool selectable;
  final TextStyle? textStyle;
  final Future<void> Function(Uri uri)? onLinkTap;

  Future<void> _handleLinkTap(String? href) async {
    if (href == null || href.isEmpty) return;
    final uri = Uri.tryParse(href);
    if (uri == null) return;
    if (onLinkTap != null) {
      await onLinkTap!(uri);
      return;
    }
    if (uri.scheme == 'http' || uri.scheme == 'https') {
      await launchUrl(uri, mode: LaunchMode.externalApplication);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isDark = theme.brightness == Brightness.dark;
    final baseStyle = MarkdownStyleSheet.fromTheme(flutter.Theme.of(context));
    final bodyStyle = textStyle ?? theme.textTheme.bodyMedium;
    final inlineCodeStyle = TextStyle(
      fontFamily: MaidKitFonts.mono,
      fontSize: ((bodyStyle?.fontSize ?? 14) - 1).clamp(11.5, 15.0).toDouble(),
      color: scheme.primary,
      backgroundColor: scheme.surfaceContainerHighest.withValues(
        alpha: isDark ? 0.9 : 0.75,
      ),
    );
    final blockCodeStyle = TextStyle(
      fontFamily: MaidKitFonts.mono,
      fontSize: 13,
      height: 1.5,
      color: scheme.onSurface,
    );

    final body = MarkdownBody(
      data: content,
      selectable: false,
      softLineBreak: true,
      styleSheet: baseStyle.copyWith(
        p: bodyStyle,
        pPadding: EdgeInsets.zero,
        h1: theme.textTheme.titleLarge,
        h2: theme.textTheme.titleMedium,
        h3: theme.textTheme.titleSmall,
        h4: theme.textTheme.titleSmall,
        h1Padding: const EdgeInsets.only(top: MaidKitSpace.sm),
        h2Padding: const EdgeInsets.only(top: 6),
        h3Padding: const EdgeInsets.only(top: MaidKitSpace.xs),
        h4Padding: const EdgeInsets.only(top: MaidKitSpace.xxs),
        h5Padding: EdgeInsets.zero,
        h6Padding: EdgeInsets.zero,
        blockSpacing: MaidKitSpace.md,
        a: bodyStyle?.copyWith(
          color: scheme.primary,
          decoration: TextDecoration.underline,
          decorationColor: scheme.primary.withValues(alpha: 0.5),
        ),
        code: inlineCodeStyle,
        codeblockDecoration: BoxDecoration(
          color: scheme.surfaceContainerLowest,
          borderRadius: BorderRadius.circular(MaidKitRadius.md),
        ),
        codeblockPadding: const EdgeInsets.fromLTRB(
          MaidKitSpace.md,
          MaidKitSpace.sm,
          MaidKitSpace.md,
          MaidKitSpace.md,
        ),
        blockquote: bodyStyle?.copyWith(color: scheme.onSurfaceVariant),
        blockquotePadding: const EdgeInsets.fromLTRB(
          MaidKitSpace.md,
          MaidKitSpace.xs,
          MaidKitSpace.sm,
          MaidKitSpace.xs,
        ),
        blockquoteDecoration: BoxDecoration(
          border: Border(
            left: BorderSide(
              color: scheme.primary.withValues(alpha: 0.55),
              width: 3,
            ),
          ),
        ),
        tableBorder: TableBorder.all(
          color: scheme.outlineVariant.withValues(alpha: 0.35),
          width: 0.5,
        ),
        tableHead: theme.textTheme.labelMedium?.copyWith(
          color: scheme.onSurface,
          fontWeight: FontWeight.w600,
        ),
        tableBody: bodyStyle,
        tableCellsPadding: const EdgeInsets.symmetric(
          horizontal: MaidKitSpace.sm,
          vertical: 6,
        ),
        horizontalRuleDecoration: BoxDecoration(
          border: Border(
            bottom: BorderSide(
              color: scheme.outlineVariant.withValues(alpha: 0.35),
              width: 1,
            ),
          ),
        ),
      ),
      builders: {
        'pre': _CodeBlockMarkdownBuilder(baseCodeStyle: blockCodeStyle),
      },
      onTapLink: (_, href, _) => _handleLinkTap(href),
      checkboxBuilder: (checked) => Icon(
        checked ? Symbols.check_box_rounded : Symbols.check_box_outline_blank,
        size: 18,
        color: checked ? scheme.primary : scheme.onSurfaceVariant,
      ),
    );

    if (!selectable) return body;
    return SelectionArea(child: body);
  }
}

class _CodeBlockMarkdownBuilder extends MarkdownElementBuilder {
  _CodeBlockMarkdownBuilder({required this.baseCodeStyle});

  final TextStyle baseCodeStyle;

  @override
  bool isBlockElement() => true;

  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    md.Element element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    final children = element.children;
    if (children == null || children.isEmpty) return null;
    final first = children.first;
    if (first is! md.Element || first.tag != 'code') return null;

    var language = '';
    final className = first.attributes['class'] ?? '';
    if (className.startsWith('language-')) {
      language = className.substring('language-'.length).trim();
    }
    var code = first.textContent;
    if (code.endsWith('\n')) {
      code = code.substring(0, code.length - 1);
    }

    return _MarkdownCodeBlockView(
      code: code,
      language: language,
      baseCodeStyle: baseCodeStyle,
    );
  }
}

class _MarkdownCodeBlockView extends StatefulWidget {
  const _MarkdownCodeBlockView({
    required this.code,
    required this.language,
    required this.baseCodeStyle,
  });

  final String code;
  final String language;
  final TextStyle baseCodeStyle;

  @override
  State<_MarkdownCodeBlockView> createState() => _MarkdownCodeBlockViewState();
}

class _MarkdownCodeBlockViewState extends State<_MarkdownCodeBlockView> {
  bool _copied = false;

  Future<void> _copy() async {
    await Clipboard.setData(ClipboardData(text: widget.code));
    if (!mounted) return;
    setState(() => _copied = true);
    Future.delayed(const Duration(milliseconds: 1400), () {
      if (mounted) setState(() => _copied = false);
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final label = widget.language.isEmpty ? 'code' : widget.language;

    return Container(
      width: double.infinity,
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          DecoratedBox(
            decoration: BoxDecoration(
              color: scheme.surfaceContainerHighest.withValues(alpha: 0.7),
            ),
            child: Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.md,
                vertical: MaidKitSpace.xs,
              ),
              child: Row(
                children: [
                  Text(
                    label,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                      fontFamily: MaidKitFonts.mono,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                  const Spacer(),
                  InkWell(
                    borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                    onTap: _copy,
                    child: Padding(
                      padding: const EdgeInsets.all(MaidKitSpace.xs),
                      child: Icon(
                        _copied
                            ? Symbols.check_rounded
                            : Symbols.content_copy_rounded,
                        size: 14,
                        color: _copied
                            ? scheme.primary
                            : scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.md,
              MaidKitSpace.sm,
              MaidKitSpace.md,
              MaidKitSpace.md,
            ),
            child: Text.rich(
              _highlightCode(
                widget.code,
                language: widget.language,
                baseStyle: widget.baseCodeStyle,
                scheme: scheme,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

TextSpan _highlightCode(
  String code, {
  required String language,
  required TextStyle baseStyle,
  required ColorScheme scheme,
}) {
  if (language.isEmpty) return TextSpan(text: code, style: baseStyle);
  try {
    final result = highlight.parse(code, language: language);
    final nodes = result.nodes;
    if (nodes == null || nodes.isEmpty) {
      return TextSpan(text: code, style: baseStyle);
    }
    return TextSpan(style: baseStyle, children: _nodesToSpans(nodes, scheme));
  } catch (_) {
    return TextSpan(text: code, style: baseStyle);
  }
}

List<InlineSpan> _nodesToSpans(List<Node> nodes, ColorScheme scheme) {
  final spans = <InlineSpan>[];
  for (final node in nodes) {
    if (node.value != null) {
      spans.add(
        TextSpan(text: node.value, style: _tokenStyle(node.className, scheme)),
      );
    } else if (node.children != null) {
      spans.add(
        TextSpan(
          style: _tokenStyle(node.className, scheme),
          children: _nodesToSpans(node.children!, scheme),
        ),
      );
    }
  }
  return spans;
}

TextStyle? _tokenStyle(String? className, ColorScheme scheme) {
  if (className == null) return null;
  return switch (className) {
    'comment' || 'quote' => TextStyle(
      color: scheme.onSurfaceVariant,
      fontStyle: FontStyle.italic,
    ),
    'keyword' ||
    'selector-tag' ||
    'built_in' ||
    'type' => TextStyle(color: scheme.primary, fontWeight: FontWeight.w500),
    'string' || 'regexp' || 'meta-string' => TextStyle(color: scheme.tertiary),
    'number' || 'literal' || 'symbol' => TextStyle(color: scheme.secondary),
    'title' ||
    'section' ||
    'function' => TextStyle(color: scheme.primary, fontWeight: FontWeight.w600),
    'attr' ||
    'attribute' ||
    'variable' ||
    'template-variable' => TextStyle(color: scheme.secondary),
    'deletion' => TextStyle(color: scheme.error),
    'addition' => TextStyle(color: scheme.tertiary),
    _ => null,
  };
}
