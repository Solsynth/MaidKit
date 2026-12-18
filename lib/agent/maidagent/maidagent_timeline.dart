import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/markdown_content.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_files_panel.dart';
import 'maidagent_models.dart';

/// Paseo-inspired structured timeline for coding-agent turns: renders user and
/// assistant messages, collapsible thinking disclosures, expandable tool-call
/// cards with live status, todo/plan checklists, turn metrics footers and
/// inline images.
class MaidAgentTimeline extends StatefulWidget {
  const MaidAgentTimeline({
    super.key,
    required this.events,
    this.isRunning = false,
  });

  final List<MaidAgentEvent> events;
  final bool isRunning;

  @override
  State<MaidAgentTimeline> createState() => _MaidAgentTimelineState();
}

class _MaidAgentTimelineState extends State<MaidAgentTimeline> {
  final _scroll = ScrollController();

  @override
  void didUpdateWidget(covariant MaidAgentTimeline oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.events.length != oldWidget.events.length ||
        (widget.isRunning && !oldWidget.isRunning)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!_scroll.hasClients) return;
        final pos = _scroll.position;
        if (pos.maxScrollExtent - pos.pixels < 180) {
          _scroll.animateTo(
            pos.maxScrollExtent,
            duration: const Duration(milliseconds: 160),
            curve: Curves.easeOut,
          );
        }
      });
    }
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final itemCount = widget.events.length + (widget.isRunning ? 1 : 0);
    return Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820),
        child: ListView.separated(
          controller: _scroll,
          padding: const EdgeInsets.symmetric(
            horizontal: MaidKitSpace.md,
            vertical: MaidKitSpace.sm,
          ),
          itemCount: itemCount,
          separatorBuilder: (_, _) => const SizedBox(height: MaidKitSpace.sm),
          itemBuilder: (context, index) {
            if (index == widget.events.length) {
              return const Align(
                alignment: Alignment.centerLeft,
                child: _RunningTurnIndicator(),
              );
            }
            final event = widget.events[index];
            return switch (event.kind) {
              MaidAgentEventKind.thinking => Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _ThinkingDisclosure(event: event),
                ),
              ),
              MaidAgentEventKind.tool => Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _ToolCallCard(event: event),
                ),
              ),
              MaidAgentEventKind.todo => Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _TodoCard(event: event),
                ),
              ),
              MaidAgentEventKind.metrics => Align(
                alignment: Alignment.centerLeft,
                child: _TurnMetricsFooter(event: event),
              ),
              MaidAgentEventKind.error => Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _NoticeRow(event: event, isError: true),
                ),
              ),
              MaidAgentEventKind.status => Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _NoticeRow(event: event, isError: false),
                ),
              ),
              MaidAgentEventKind.message ||
              MaidAgentEventKind.image ||
              MaidAgentEventKind.terminal => _MessageCard(event: event),
            };
          },
        ),
      ),
    );
  }
}

class _MessageCard extends StatelessWidget {
  const _MessageCard({required this.event});

  final MaidAgentEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isUser = event.role == 'user';
    final color = isUser
        ? scheme.secondaryContainer
        : scheme.surfaceContainerHigh;

    return Align(
      alignment: isUser ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        constraints: const BoxConstraints(maxWidth: 760),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: color,
          borderRadius: BorderRadius.circular(MaidKitRadius.md),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (event.text.isNotEmpty)
              isUser
                  ? SelectableText(
                      event.text,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        height: 1.45,
                        color: scheme.onSecondaryContainer,
                      ),
                    )
                  : Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Flexible(
                          child: MaidKitMarkdownContent(
                            content: event.text,
                            textStyle: theme.textTheme.bodyMedium,
                          ),
                        ),
                        const SizedBox(width: MaidKitSpace.xs),
                        IconButton(
                          tooltip: 'agentHostCopyOutput'.tr(),
                          visualDensity: VisualDensity.compact,
                          padding: EdgeInsets.zero,
                          constraints: const BoxConstraints.tightFor(
                            width: 24,
                            height: 24,
                          ),
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: event.text));
                          },
                          icon: Icon(
                            Symbols.content_copy,
                            size: 13,
                            color: scheme.onSurfaceVariant.withValues(
                              alpha: 0.7,
                            ),
                          ),
                        ),
                      ],
                    ),
            if (event.images.isNotEmpty)
              Padding(
                padding: EdgeInsets.only(
                  top: event.text.isNotEmpty ? MaidKitSpace.xs : 0,
                ),
                child: Wrap(
                  spacing: MaidKitSpace.xs,
                  runSpacing: MaidKitSpace.xs,
                  children: [
                    for (final image in event.images)
                      MaidAgentImageCard(image: image, maxHeight: 200),
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _ThinkingDisclosure extends StatefulWidget {
  const _ThinkingDisclosure({required this.event});

  final MaidAgentEvent event;

  @override
  State<_ThinkingDisclosure> createState() => _ThinkingDisclosureState();
}

class _ThinkingDisclosureState extends State<_ThinkingDisclosure> {
  var _expanded = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final preview = widget.event.text.replaceAll(RegExp(r'\s+'), ' ').trim();
    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.55),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          InkWell(
            borderRadius: BorderRadius.circular(MaidKitRadius.md),
            onTap: () => setState(() => _expanded = !_expanded),
            child: Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.sm,
                vertical: 6,
              ),
              child: Row(
                children: [
                  Icon(
                    _expanded ? Symbols.expand_more : Symbols.chevron_right,
                    size: 15,
                    color: scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: 4),
                  Icon(
                    Symbols.psychology,
                    size: 14,
                    color: scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: MaidKitSpace.xs),
                  Text(
                    'agentHostThinking'.tr(),
                    style: theme.textTheme.labelSmall?.copyWith(
                      fontWeight: FontWeight.w600,
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  if (!_expanded && preview.isNotEmpty) ...[
                    const SizedBox(width: MaidKitSpace.xs),
                    Expanded(
                      child: Text(
                        preview,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant.withValues(
                            alpha: 0.75,
                          ),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          if (_expanded)
            Padding(
              padding: const EdgeInsets.fromLTRB(
                MaidKitSpace.md,
                0,
                MaidKitSpace.sm,
                MaidKitSpace.sm,
              ),
              child: SelectableText(
                widget.event.text,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                  height: 1.4,
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _ToolCallCard extends StatefulWidget {
  const _ToolCallCard({required this.event});

  final MaidAgentEvent event;

  @override
  State<_ToolCallCard> createState() => _ToolCallCardState();
}

class _ToolCallCardState extends State<_ToolCallCard> {
  var _expanded = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final status = widget.event.toolStatus ?? MaidAgentToolStatus.completed;
    final hasBody =
        (widget.event.toolInput?.isNotEmpty == true) ||
        (widget.event.toolOutput?.isNotEmpty == true) ||
        widget.event.text.isNotEmpty;
    final okColor = scheme.primary;

    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.65),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          InkWell(
            borderRadius: BorderRadius.circular(MaidKitRadius.md),
            onTap: hasBody
                ? () => setState(() => _expanded = !_expanded)
                : null,
            child: Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.sm,
                vertical: 6,
              ),
              child: Row(
                children: [
                  if (hasBody)
                    Icon(
                      _expanded ? Symbols.expand_more : Symbols.chevron_right,
                      size: 15,
                      color: scheme.onSurfaceVariant,
                    ),
                  const SizedBox(width: 4),
                  Icon(
                    _toolIcon(widget.event.toolName),
                    size: 14,
                    color: scheme.primary,
                  ),
                  const SizedBox(width: MaidKitSpace.xs),
                  Expanded(
                    child: Text(
                      widget.event.title ?? widget.event.toolName ?? 'Tool',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelMedium?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  ),
                  const SizedBox(width: MaidKitSpace.xs),
                  switch (status) {
                    MaidAgentToolStatus.running => const SizedBox(
                      width: 12,
                      height: 12,
                      child: CircularProgressIndicator(strokeWidth: 1.8),
                    ),
                    MaidAgentToolStatus.completed => Icon(
                      Symbols.check_circle,
                      size: 14,
                      color: okColor,
                    ),
                    MaidAgentToolStatus.failed => Icon(
                      Symbols.error,
                      size: 14,
                      color: scheme.error,
                    ),
                  },
                ],
              ),
            ),
          ),
          if (_expanded && hasBody)
            Padding(
              padding: const EdgeInsets.fromLTRB(
                MaidKitSpace.md,
                0,
                MaidKitSpace.sm,
                MaidKitSpace.sm,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (widget.event.toolInput?.isNotEmpty == true) ...[
                    Text(
                      'INPUT',
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                        letterSpacing: 0.8,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Container(
                      padding: const EdgeInsets.all(MaidKitSpace.xs),
                      decoration: BoxDecoration(
                        color: scheme.surfaceContainerLowest,
                        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                      ),
                      child: SelectableText(
                        widget.event.toolInput!,
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          fontSize: 11.5,
                        ),
                      ),
                    ),
                  ],
                  if (widget.event.toolOutput?.isNotEmpty == true ||
                      widget.event.text.isNotEmpty) ...[
                    const SizedBox(height: MaidKitSpace.xs),
                    Text(
                      'OUTPUT',
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                        letterSpacing: 0.8,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Container(
                      constraints: const BoxConstraints(maxHeight: 240),
                      padding: const EdgeInsets.all(MaidKitSpace.xs),
                      decoration: BoxDecoration(
                        color: scheme.surfaceContainerLowest,
                        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                      ),
                      child: SingleChildScrollView(
                        child: SelectableText(
                          widget.event.toolOutput ?? widget.event.text,
                          style: theme.textTheme.bodySmall?.copyWith(
                            fontFamily: MaidKitFonts.mono,
                            fontSize: 11.5,
                            color: status == MaidAgentToolStatus.failed
                                ? scheme.error
                                : null,
                          ),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
        ],
      ),
    );
  }
}

class _TodoCard extends StatelessWidget {
  const _TodoCard({required this.event});

  final MaidAgentEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final lines = event.text
        .split('\n')
        .where((l) => l.trim().isNotEmpty)
        .toList();
    return Container(
      padding: const EdgeInsets.all(MaidKitSpace.md),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.65),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Symbols.checklist, size: 15, color: scheme.primary),
              const SizedBox(width: MaidKitSpace.xs),
              Text(
                event.title ?? 'Plan',
                style: theme.textTheme.labelSmall?.copyWith(
                  fontWeight: FontWeight.w700,
                ),
              ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.xs),
          for (final line in lines)
            Padding(
              padding: const EdgeInsets.only(bottom: 2),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Icon(
                    line.startsWith('[x]')
                        ? Symbols.check_box
                        : Symbols.check_box_outline_blank,
                    size: 14,
                    color: line.startsWith('[x]')
                        ? scheme.primary
                        : scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: MaidKitSpace.xs),
                  Expanded(
                    child: Text(
                      line.replaceFirst(RegExp(r'^\[[ x]\]\s*'), ''),
                      style: theme.textTheme.bodySmall,
                    ),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

class _TurnMetricsFooter extends StatelessWidget {
  const _TurnMetricsFooter({required this.event});

  final MaidAgentEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final parts = <String>[];
    if (event.model != null && event.model!.isNotEmpty) {
      parts.add(event.model!);
    }
    if (event.durationMs != null) {
      parts.add('${(event.durationMs! / 1000).toStringAsFixed(1)}s');
    }
    if (event.inputTokens != null || event.outputTokens != null) {
      final inTok = _compactTokens(event.inputTokens ?? 0);
      final outTok = _compactTokens(event.outputTokens ?? 0);
      final cache = event.cachedTokens != null && event.cachedTokens! > 0
          ? ' (${_compactTokens(event.cachedTokens!)} cached)'
          : '';
      parts.add('$inTok in · $outTok out$cache');
    }
    if (event.costUsd != null && event.costUsd! > 0) {
      parts.add('\$${event.costUsd!.toStringAsFixed(4)}');
    }
    if (parts.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.xs,
        vertical: 2,
      ),
      child: Text(
        parts.join(' · '),
        style: theme.textTheme.labelSmall?.copyWith(
          fontFamily: MaidKitFonts.mono,
          color: scheme.onSurfaceVariant.withValues(alpha: 0.8),
        ),
      ),
    );
  }
}

class _NoticeRow extends StatelessWidget {
  const _NoticeRow({required this.event, required this.isError});

  final MaidAgentEvent event;
  final bool isError;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.sm,
        vertical: 6,
      ),
      decoration: BoxDecoration(
        color: isError
            ? scheme.errorContainer.withValues(alpha: 0.45)
            : scheme.surfaceContainerHigh.withValues(alpha: 0.55),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(
            isError ? Symbols.error_outline : Symbols.info,
            size: 15,
            color: isError ? scheme.error : scheme.onSurfaceVariant,
          ),
          const SizedBox(width: MaidKitSpace.xs),
          Expanded(
            child: SelectableText(
              event.text,
              style: theme.textTheme.bodySmall?.copyWith(
                color: isError ? scheme.error : scheme.onSurfaceVariant,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _RunningTurnIndicator extends StatelessWidget {
  const _RunningTurnIndicator();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.xs,
        vertical: MaidKitSpace.xs,
      ),
      child: Row(
        children: [
          const SizedBox(
            width: 13,
            height: 13,
            child: CircularProgressIndicator(strokeWidth: 1.8),
          ),
          const SizedBox(width: MaidKitSpace.xs),
          Text(
            'agentHostWorking'.tr(),
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ),
    );
  }
}

IconData _toolIcon(String? toolName) {
  final lower = (toolName ?? '').toLowerCase();
  if (lower.contains('bash') ||
      lower.contains('shell') ||
      lower.contains('command') ||
      lower.contains('exec')) {
    return Symbols.terminal;
  }
  if (lower.contains('read') || lower.contains('view')) {
    return Symbols.description;
  }
  if (lower.contains('edit') ||
      lower.contains('write') ||
      lower.contains('patch')) {
    return Symbols.edit_document;
  }
  if (lower.contains('grep') ||
      lower.contains('glob') ||
      lower.contains('search') ||
      lower.contains('find')) {
    return Symbols.search;
  }
  return Symbols.build;
}

String _compactTokens(int count) {
  if (count >= 1000000) return '${(count / 1000000).toStringAsFixed(1)}M';
  if (count >= 1000) return '${(count / 1000).toStringAsFixed(1)}k';
  return '$count';
}
