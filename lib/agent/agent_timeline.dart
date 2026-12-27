import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/markdown_content.dart';
import 'package:maid_kit/theme.dart';

enum AgentTimelineToolStatus { running, completed, failed }

enum AgentTimelineEventKind {
  message,
  thinking,
  tool,
  todo,
  metrics,
  terminal,
  image,
  status,
  error,
  permission,
}

@immutable
class AgentTimelineEvent {
  const AgentTimelineEvent({
    required this.id,
    required this.kind,
    this.role,
    this.text = '',
    this.title,
    this.timestamp,
    this.streaming = false,
    this.toolCallId,
    this.toolName,
    this.toolInput,
    this.toolOutput,
    this.toolStatus,
    this.durationMs,
    this.ttftMs,
    this.inputTokens,
    this.outputTokens,
    this.cachedTokens,
    this.cacheHitRate,
    this.costUsd,
    this.model,
  });

  final String id;
  final AgentTimelineEventKind kind;
  final String? role;
  final String text;
  final String? title;
  final DateTime? timestamp;
  final bool streaming;
  final String? toolCallId;
  final String? toolName;
  final String? toolInput;
  final String? toolOutput;
  final AgentTimelineToolStatus? toolStatus;
  final int? durationMs;
  final int? ttftMs;
  final int? inputTokens;
  final int? outputTokens;
  final int? cachedTokens;
  final double? cacheHitRate;
  final double? costUsd;
  final String? model;
}

/// Structured timeline for assistant turns.
///
/// Messages keep their full bubble, while the work between them — thinking,
/// tool calls, edits, reads, searches, commands and plans — folds into one
/// quiet, animated activity row. Every group and every step starts collapsed;
/// its summary names what ran and its spinner or status icon shows where it
/// is now.
class AgentTimeline extends StatefulWidget {
  const AgentTimeline({
    super.key,
    required this.events,
    this.isRunning = false,
    this.runningLabel,
    this.controller,
    this.autoScroll = true,
    this.trailing = const [],
    this.eventOverrideBuilder,
    this.messageHeaderBuilder,
    this.toolAccessoryBuilder,
  });

  final List<AgentTimelineEvent> events;
  final bool isRunning;

  /// Text shown beside the running spinner.
  final String? runningLabel;

  /// Optional external scroll controller. When supplied the timeline does not
  /// own or dispose it.
  final ScrollController? controller;

  /// Whether the timeline scrolls itself to the newest entry. Pages that
  /// already drive their own scroll pinning can turn this off.
  final bool autoScroll;

  /// Extra docked rows rendered after the event stream — a proposal card, a
  /// custom control — with the same entrance animation as timeline blocks.
  final List<Widget> trailing;

  /// Replaces one event's block with a custom widget, e.g. an interactive live
  /// tool card. An overridden event also breaks an activity group so it stays
  /// visible where it sits in the stream.
  final Widget? Function(BuildContext context, AgentTimelineEvent event)?
  eventOverrideBuilder;

  /// Header widget shown above a message's text inside its bubble, e.g. the
  /// attachment chips carried by a sent user turn.
  final Widget? Function(BuildContext context, AgentTimelineEvent event)?
  messageHeaderBuilder;

  /// Optional accessory shown beside a tool row's title, e.g. an auto-approved
  /// badge.
  final Widget? Function(BuildContext context, AgentTimelineEvent event)?
  toolAccessoryBuilder;

  @override
  State<AgentTimeline> createState() => _AgentTimelineState();
}

class _AgentTimelineState extends State<AgentTimeline> {
  static const _edgeFadeExtent = 28.0;

  final _internalScroll = ScrollController();
  double _topFade = 0;
  double _bottomFade = 0;

  ScrollController get _scroll => widget.controller ?? _internalScroll;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScrollChanged);
    WidgetsBinding.instance.addPostFrameCallback((_) => _syncEdgeFades());
  }

  @override
  void didUpdateWidget(covariant AgentTimeline oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.controller != widget.controller) {
      (oldWidget.controller ?? _internalScroll).removeListener(
        _onScrollChanged,
      );
      _scroll.addListener(_onScrollChanged);
    }
    WidgetsBinding.instance.addPostFrameCallback((_) => _syncEdgeFades());
    if (!widget.autoScroll) return;
    if (widget.events.length != oldWidget.events.length ||
        (widget.isRunning && !oldWidget.isRunning)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !_scroll.hasClients) return;
        final pos = _scroll.position;
        if (pos.maxScrollExtent - pos.pixels < 180) {
          _scroll.animateTo(
            pos.maxScrollExtent,
            duration: const Duration(milliseconds: 220),
            curve: Curves.easeOutCubic,
          );
        }
      });
    }
  }

  void _onScrollChanged() => _syncEdgeFades();

  void _syncEdgeFades([ScrollMetrics? metrics]) {
    if (!mounted) return;
    final pos = metrics ?? (_scroll.hasClients ? _scroll.position : null);
    if (pos == null) return;
    final nextTop = (pos.pixels / _edgeFadeExtent).clamp(0.0, 1.0);
    final nextBottom = ((pos.maxScrollExtent - pos.pixels) / _edgeFadeExtent)
        .clamp(0.0, 1.0);
    if ((nextTop - _topFade).abs() < 0.02 &&
        (nextBottom - _bottomFade).abs() < 0.02) {
      return;
    }
    setState(() {
      _topFade = nextTop;
      _bottomFade = nextBottom;
    });
  }

  @override
  void dispose() {
    _scroll.removeListener(_onScrollChanged);
    _internalScroll.dispose();
    super.dispose();
  }

  List<_TimelineBlock> _buildBlocks(BuildContext context) {
    final blocks = <_TimelineBlock>[];
    final activity = <AgentTimelineEvent>[];
    var lastAssistantIndex = -1;
    void flushActivity() {
      if (activity.isEmpty) return;
      blocks.add(_TimelineBlock.activity(List.of(activity)));
      activity.clear();
    }

    for (final event in widget.events) {
      final override = widget.eventOverrideBuilder?.call(context, event);
      if (event.kind == AgentTimelineEventKind.metrics && override == null) {
        flushActivity();
        if (lastAssistantIndex >= 0) {
          blocks[lastAssistantIndex].metrics.add(event);
        } else {
          blocks.add(_TimelineBlock.event(event));
        }
        continue;
      }
      if (_isActivity(event.kind) && override == null) {
        activity.add(event);
      } else {
        flushActivity();
        if (event.kind == AgentTimelineEventKind.message &&
            event.role == 'user') {
          lastAssistantIndex = -1;
        }
        blocks.add(_TimelineBlock.event(event, override: override));
        if (event.kind == AgentTimelineEventKind.message &&
            event.role != 'user' &&
            override == null) {
          lastAssistantIndex = blocks.length - 1;
        }
      }
    }
    flushActivity();
    return blocks;
  }

  @override
  Widget build(BuildContext context) {
    final blocks = _buildBlocks(context);
    final itemCount =
        blocks.length + widget.trailing.length + (widget.isRunning ? 1 : 0);
    final list = Center(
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
            if (index < blocks.length) {
              final block = blocks[index];
              final event = block.event;
              if (event != null) {
                Widget content = block.override != null
                    ? Align(
                        alignment: Alignment.centerLeft,
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 760),
                          child: block.override,
                        ),
                      )
                    : switch (event.kind) {
                        AgentTimelineEventKind.metrics => Align(
                          alignment: Alignment.centerLeft,
                          child: _TurnMetricsFooter(event: event),
                        ),
                        AgentTimelineEventKind.error => Align(
                          alignment: Alignment.centerLeft,
                          child: ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 760),
                            child: _NoticeRow(event: event),
                          ),
                        ),
                        AgentTimelineEventKind.message ||
                        AgentTimelineEventKind.image ||
                        AgentTimelineEventKind.terminal => _MessageCard(
                          event: event,
                          header: widget.messageHeaderBuilder?.call(
                            context,
                            event,
                          ),
                        ),
                        _ => const SizedBox.shrink(),
                      };
                if (block.metrics.isNotEmpty) {
                  content = Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      content,
                      for (final metric in block.metrics)
                        _TurnMetricsFooter(event: metric),
                    ],
                  );
                }
                return _Reveal(
                  key: ValueKey('event:${event.id}'),
                  child: content,
                );
              }
              return Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _Reveal(
                    key: ValueKey('block:${block.id}'),
                    child: _ActivityGroup(
                      events: block.events,
                      isRunning: widget.isRunning,
                      toolAccessoryBuilder: widget.toolAccessoryBuilder,
                    ),
                  ),
                ),
              );
            }
            if (index < blocks.length + widget.trailing.length) {
              final trailingIndex = index - blocks.length;
              final trailingWidget = widget.trailing[trailingIndex];
              return Align(
                alignment: Alignment.centerLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 760),
                  child: _Reveal(
                    key: ValueKey(
                      'trailing:${trailingWidget.key ?? trailingIndex}',
                    ),
                    child: trailingWidget,
                  ),
                ),
              );
            }
            return Align(
              alignment: Alignment.centerLeft,
              child: _Reveal(
                key: ValueKey('timeline-running'),
                child: _RunningTurnIndicator(label: widget.runningLabel),
              ),
            );
          },
        ),
      ),
    );

    // Keep the ShaderMask in the tree even at zero fade: swapping it for the
    // bare list disposes the ListView subtree (and every expanded disclosure
    // state) whenever expanding a row changes the scroll extent and toggles
    // the edge fade.
    return NotificationListener<ScrollMetricsNotification>(
      onNotification: (notification) {
        _syncEdgeFades(notification.metrics);
        return false;
      },
      child: ShaderMask(
        blendMode: BlendMode.dstIn,
        shaderCallback: (bounds) {
          final h = bounds.height;
          final fadeFraction = h > 0
              ? (_edgeFadeExtent / h).clamp(0.0, 0.2)
              : 0.0;
          return LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [
              Colors.white.withValues(alpha: 1.0 - _topFade),
              Colors.white,
              Colors.white,
              Colors.white.withValues(alpha: 1.0 - _bottomFade),
            ],
            stops: [0.0, fadeFraction, 1.0 - fadeFraction, 1.0],
          ).createShader(bounds);
        },
        child: list,
      ),
    );
  }
}

class _TimelineBlock {
  _TimelineBlock.event(this.event, {this.override}) : events = const [];
  _TimelineBlock.activity(this.events) : event = null, override = null;

  final AgentTimelineEvent? event;
  final List<AgentTimelineEvent> events;
  final Widget? override;
  final List<AgentTimelineEvent> metrics = [];

  String get id => event?.id ?? 'activity:${events.first.id}';
}

bool _isActivity(AgentTimelineEventKind kind) => switch (kind) {
  AgentTimelineEventKind.thinking ||
  AgentTimelineEventKind.tool ||
  AgentTimelineEventKind.todo ||
  AgentTimelineEventKind.status ||
  AgentTimelineEventKind.permission => true,
  AgentTimelineEventKind.message ||
  AgentTimelineEventKind.metrics ||
  AgentTimelineEventKind.terminal ||
  AgentTimelineEventKind.image ||
  AgentTimelineEventKind.error => false,
};

enum _ToolCategory { read, edit, search, command, tool }

_ToolCategory _toolCategory(AgentTimelineEvent event) {
  final name = (event.toolName ?? '').toLowerCase();
  final title = (event.title ?? '').toLowerCase();
  final raw = '$name $title';
  bool has(List<String> needles) => needles.any(raw.contains);
  if (has([
    'patch',
    'edit',
    'write',
    'replace',
    'create',
    'delete',
    'remove',
    'rename',
    'move',
  ])) {
    return _ToolCategory.edit;
  }
  if (has(['read', 'view', 'open', 'cat', 'file_read'])) {
    return _ToolCategory.read;
  }
  if (has(['grep', 'glob', 'search', 'find', 'list'])) {
    return _ToolCategory.search;
  }
  if (has(['bash', 'shell', 'command', 'exec', 'terminal'])) {
    return _ToolCategory.command;
  }
  return _ToolCategory.tool;
}

IconData _categoryIcon(_ToolCategory category) => switch (category) {
  _ToolCategory.read => Symbols.description,
  _ToolCategory.edit => Symbols.edit_document,
  _ToolCategory.search => Symbols.search,
  _ToolCategory.command => Symbols.terminal,
  _ToolCategory.tool => Symbols.build,
};

/// One folded run of work between messages: thinking, tools, edits, reads,
/// searches, commands, plans and status lines.
class _ActivityGroup extends StatefulWidget {
  const _ActivityGroup({
    required this.events,
    required this.isRunning,
    this.toolAccessoryBuilder,
  });

  final List<AgentTimelineEvent> events;
  final bool isRunning;
  final Widget? Function(BuildContext context, AgentTimelineEvent event)?
  toolAccessoryBuilder;

  @override
  State<_ActivityGroup> createState() => _ActivityGroupState();
}

class _ActivityGroupState extends State<_ActivityGroup> {
  var _expanded = false;

  bool get _running => widget.events.any(
    (event) =>
        (event.kind == AgentTimelineEventKind.tool &&
            (event.toolStatus == null ||
                event.toolStatus == AgentTimelineToolStatus.running)) ||
        event.streaming,
  );

  bool get _failed {
    final tools = widget.events
        .where((event) => event.kind == AgentTimelineEventKind.tool)
        .toList();
    // A single failing tool is already marked on its own row; repeating the
    // error icon on the group summary would be noise.
    return tools.length > 1 &&
        tools.any(
          (event) => event.toolStatus == AgentTimelineToolStatus.failed,
        );
  }

  String _summary() {
    final tools = widget.events
        .where((event) => event.kind == AgentTimelineEventKind.tool)
        .toList();
    final counts = <_ToolCategory, int>{};
    for (final event in tools) {
      final category = _toolCategory(event);
      counts[category] = (counts[category] ?? 0) + 1;
    }
    final parts = <String>[];
    void addCount(_ToolCategory category, String one, String many) {
      final count = counts[category] ?? 0;
      if (count == 0) return;
      parts.add('$count ${(count == 1 ? one : many).tr()}');
    }

    addCount(
      _ToolCategory.edit,
      'agentHostTimelineEdit',
      'agentHostTimelineEdits',
    );
    addCount(
      _ToolCategory.read,
      'agentHostTimelineRead',
      'agentHostTimelineReads',
    );
    addCount(
      _ToolCategory.search,
      'agentHostTimelineSearch',
      'agentHostTimelineSearches',
    );
    addCount(
      _ToolCategory.command,
      'agentHostTimelineCommand',
      'agentHostTimelineCommands',
    );
    addCount(
      _ToolCategory.tool,
      'agentHostTimelineTool',
      'agentHostTimelineTools',
    );
    if (widget.events.any((e) => e.kind == AgentTimelineEventKind.thinking)) {
      parts.add('agentHostThinking'.tr());
    }
    if (widget.events.any((e) => e.kind == AgentTimelineEventKind.todo)) {
      parts.add('agentHostTimelinePlan'.tr());
    }
    if (parts.isEmpty) {
      final status = widget.events
          .where((e) => e.kind == AgentTimelineEventKind.status)
          .lastOrNull;
      final text = status?.text.trim() ?? '';
      if (text.isNotEmpty) return text;
      return _running ? 'agentHostWorking'.tr() : 'agentHostThinking'.tr();
    }
    return parts.join(' · ');
  }

  String _preview() {
    for (final event in widget.events.reversed) {
      final text = switch (event.kind) {
        AgentTimelineEventKind.tool =>
          (event.title ?? event.toolName ?? '').trim(),
        AgentTimelineEventKind.thinking =>
          event.text.replaceAll(RegExp(r'\s+'), ' ').trim(),
        AgentTimelineEventKind.status => event.text.trim(),
        AgentTimelineEventKind.todo => event.title?.trim() ?? '',
        _ => '',
      };
      if (text.isNotEmpty) return text;
    }
    return '';
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final summary = _summary();
    final preview = _preview();
    final iconColor = _failed
        ? scheme.error
        : _running
        ? scheme.primary
        : scheme.onSurfaceVariant;
    final rows = widget.events;
    final tools = rows
        .where((event) => event.kind == AgentTimelineEventKind.tool)
        .toList();
    final singleTool = tools.length == 1 ? tools.first : null;
    final singleEvent = rows.length == 1 ? rows.first : null;
    final idleIcon = singleTool != null
        ? _categoryIcon(_toolCategory(singleTool))
        : singleEvent == null
        ? null
        : switch (singleEvent.kind) {
            AgentTimelineEventKind.thinking => Symbols.psychology,
            AgentTimelineEventKind.todo => Symbols.checklist,
            AgentTimelineEventKind.status => Symbols.info,
            _ => null,
          };
    final idleColor = idleIcon == null ? iconColor : scheme.onSurfaceVariant;

    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.45),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Semantics(
            button: true,
            expanded: _expanded,
            child: InkWell(
              borderRadius: BorderRadius.circular(MaidKitRadius.md),
              onTap: () => setState(() => _expanded = !_expanded),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(
                  MaidKitSpace.sm,
                  7,
                  MaidKitSpace.sm,
                  7,
                ),
                child: Row(
                  children: [
                    _StatusMark(
                      running: _running,
                      failed: _failed,
                      color: iconColor,
                      idleIcon: idleIcon,
                      idleColor: idleColor,
                    ),
                    const SizedBox(width: MaidKitSpace.sm),
                    Expanded(
                      child: AnimatedSwitcher(
                        duration: const Duration(milliseconds: 180),
                        child: Text.rich(
                          TextSpan(
                            children: [
                              TextSpan(
                                text: summary,
                                style: theme.textTheme.labelMedium?.copyWith(
                                  fontWeight: FontWeight.w600,
                                  color: scheme.onSurface,
                                ),
                              ),
                              if (preview.isNotEmpty && !_expanded)
                                TextSpan(
                                  text: '  $preview',
                                  style: theme.textTheme.bodySmall?.copyWith(
                                    color: scheme.onSurfaceVariant.withValues(
                                      alpha: 0.8,
                                    ),
                                  ),
                                ),
                            ],
                          ),
                          key: ValueKey('$summary|$preview|$_expanded'),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ),
                    const SizedBox(width: MaidKitSpace.xs),
                    _Chevron(expanded: _expanded),
                  ],
                ),
              ),
            ),
          ),
          _Collapsible(
            expanded: _expanded,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(
                MaidKitSpace.xs,
                0,
                MaidKitSpace.xs,
                MaidKitSpace.xs,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Divider(
                    height: 1,
                    thickness: 1,
                    color: scheme.outlineVariant.withValues(alpha: 0.35),
                  ),
                  const SizedBox(height: 4),
                  for (final event in rows)
                    _Reveal(
                      key: ValueKey('activity-row:${event.id}'),
                      child: _ActivityRow(
                        key: ValueKey('activity:${event.id}'),
                        event: event,
                        toolAccessoryBuilder: widget.toolAccessoryBuilder,
                      ),
                    ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// The compact status icon that fronts the group: spinner while working, error
/// when something failed, check when the run is settled.
class _StatusMark extends StatelessWidget {
  const _StatusMark({
    required this.running,
    required this.failed,
    required this.color,
    this.idleIcon,
    this.idleColor,
  });

  final bool running;
  final bool failed;
  final Color color;
  final IconData? idleIcon;
  final Color? idleColor;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final motion = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 180);
    return SizedBox(
      width: 18,
      height: 18,
      child: AnimatedSwitcher(
        duration: motion,
        transitionBuilder: (child, animation) =>
            ScaleTransition(scale: animation, child: child),
        child: running
            ? SizedBox(
                key: const ValueKey('status-running'),
                width: 14,
                height: 14,
                child: CircularProgressIndicator(
                  strokeWidth: 1.9,
                  color: color,
                ),
              )
            : Icon(
                failed ? Symbols.error : (idleIcon ?? Symbols.check_circle),
                key: ValueKey(
                  failed
                      ? 'status-failed'
                      : idleIcon != null
                      ? 'status-idle'
                      : 'status-done',
                ),
                size: 17,
                fill: 1,
                color: failed ? scheme.error : (idleColor ?? color),
              ),
      ),
    );
  }
}

class _Chevron extends StatelessWidget {
  const _Chevron({required this.expanded});

  final bool expanded;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    return AnimatedRotation(
      turns: expanded ? 0.25 : 0,
      duration: reduceMotion
          ? Duration.zero
          : const Duration(milliseconds: 200),
      curve: Curves.easeOutCubic,
      child: Icon(
        Symbols.chevron_right,
        size: 17,
        color: scheme.onSurfaceVariant,
      ),
    );
  }
}

/// One step inside an activity group: a single compact row with a category
/// icon, a spinner or result mark and an animated detail drawer.
class _ActivityRow extends StatefulWidget {
  const _ActivityRow({
    super.key,
    required this.event,
    this.toolAccessoryBuilder,
  });

  final AgentTimelineEvent event;
  final Widget? Function(BuildContext context, AgentTimelineEvent event)?
  toolAccessoryBuilder;

  @override
  State<_ActivityRow> createState() => _ActivityRowState();
}

class _ActivityRowState extends State<_ActivityRow> {
  var _expanded = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final event = widget.event;
    final hasDetail = _hasDetail(event);
    final toolCategory = event.kind == AgentTimelineEventKind.tool
        ? _toolCategory(event)
        : null;
    final title = _rowTitle(event);
    final preview = _rowPreview(event);
    final failed =
        event.kind == AgentTimelineEventKind.tool &&
        event.toolStatus == AgentTimelineToolStatus.failed;
    final running =
        event.kind == AgentTimelineEventKind.tool &&
        (event.toolStatus == null ||
            event.toolStatus == AgentTimelineToolStatus.running);
    final icon = switch (event.kind) {
      AgentTimelineEventKind.thinking => Symbols.psychology,
      AgentTimelineEventKind.todo => Symbols.checklist,
      AgentTimelineEventKind.status => Symbols.info,
      AgentTimelineEventKind.permission => Symbols.shield_question,
      AgentTimelineEventKind.tool => _categoryIcon(
        toolCategory ?? _ToolCategory.tool,
      ),
      _ => Symbols.build,
    };
    final iconColor = failed
        ? scheme.error
        : event.kind == AgentTimelineEventKind.thinking ||
              event.kind == AgentTimelineEventKind.status
        ? scheme.onSurfaceVariant
        : scheme.primary;
    final accessory = event.kind == AgentTimelineEventKind.tool
        ? widget.toolAccessoryBuilder?.call(context, event)
        : null;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Semantics(
          button: hasDetail,
          expanded: hasDetail ? _expanded : null,
          child: InkWell(
            borderRadius: BorderRadius.circular(MaidKitRadius.sm),
            onTap: hasDetail
                ? () => setState(() => _expanded = !_expanded)
                : null,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
              child: Row(
                children: [
                  Icon(icon, size: 16, fill: 1, color: iconColor),
                  const SizedBox(width: MaidKitSpace.sm),
                  Expanded(
                    child: Text.rich(
                      TextSpan(
                        children: [
                          TextSpan(
                            text: title,
                            style: theme.textTheme.labelMedium?.copyWith(
                              fontFamily:
                                  event.kind == AgentTimelineEventKind.tool ||
                                      event.kind ==
                                          AgentTimelineEventKind.thinking
                                  ? MaidKitFonts.mono
                                  : null,
                              fontWeight: FontWeight.w500,
                              color: failed ? scheme.error : null,
                            ),
                          ),
                          if (preview.isNotEmpty)
                            TextSpan(
                              text: '  $preview',
                              style: theme.textTheme.bodySmall?.copyWith(
                                color: scheme.onSurfaceVariant.withValues(
                                  alpha: 0.78,
                                ),
                              ),
                            ),
                        ],
                      ),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                  if (accessory != null) ...[
                    const SizedBox(width: MaidKitSpace.xs),
                    accessory,
                  ],
                  if (event.kind == AgentTimelineEventKind.tool) ...[
                    const SizedBox(width: MaidKitSpace.xs),
                    _RowStatus(
                      running: running,
                      failed: failed,
                      color: failed ? scheme.error : scheme.primary,
                    ),
                  ],
                  if (hasDetail) ...[
                    const SizedBox(width: 2),
                    _Chevron(expanded: _expanded),
                  ],
                ],
              ),
            ),
          ),
        ),
        _Collapsible(
          expanded: hasDetail && _expanded,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.lg + 4,
              0,
              MaidKitSpace.sm,
              MaidKitSpace.sm,
            ),
            child: _ActivityDetail(event: event),
          ),
        ),
      ],
    );
  }
}

class _RowStatus extends StatelessWidget {
  const _RowStatus({
    required this.running,
    required this.failed,
    required this.color,
  });

  final bool running;
  final bool failed;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final motion = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 160);
    return SizedBox(
      width: 16,
      height: 16,
      child: AnimatedSwitcher(
        duration: motion,
        transitionBuilder: (child, animation) =>
            ScaleTransition(scale: animation, child: child),
        child: running
            ? SizedBox(
                key: const ValueKey('row-running'),
                width: 13,
                height: 13,
                child: CircularProgressIndicator(
                  strokeWidth: 1.8,
                  color: color,
                ),
              )
            : Icon(
                failed ? Symbols.error : Symbols.check_circle,
                key: ValueKey(failed ? 'row-failed' : 'row-done'),
                size: 15,
                fill: 1,
                color: failed ? scheme.error : color.withValues(alpha: 0.85),
              ),
      ),
    );
  }
}

String _rowTitle(AgentTimelineEvent event) {
  switch (event.kind) {
    case AgentTimelineEventKind.thinking:
      return 'agentHostThinking'.tr();
    case AgentTimelineEventKind.todo:
      return event.title ?? 'agentHostTimelinePlan'.tr();
    case AgentTimelineEventKind.status:
      return event.text;
    case AgentTimelineEventKind.permission:
      return event.title ?? event.toolName ?? 'Permission';
    case AgentTimelineEventKind.tool:
      return event.title ?? event.toolName ?? 'Tool';
    default:
      return event.title ?? '';
  }
}

String _rowPreview(AgentTimelineEvent event) {
  switch (event.kind) {
    case AgentTimelineEventKind.thinking:
      return event.text.replaceAll(RegExp(r'\s+'), ' ').trim();
    case AgentTimelineEventKind.todo:
      final lines = event.text
          .split('\n')
          .where((line) => line.trim().isNotEmpty)
          .toList();
      if (lines.isEmpty) return '';
      final done = lines.where((line) => line.startsWith('[x]')).length;
      return '$done/${lines.length}';
    case AgentTimelineEventKind.status:
      return '';
    case AgentTimelineEventKind.permission:
      return event.text.trim();
    case AgentTimelineEventKind.tool:
      final output = event.toolOutput?.trim() ?? '';
      if (failedStatus(event) && output.isNotEmpty) {
        return output.split('\n').first;
      }
      return '';
    default:
      return '';
  }
}

bool failedStatus(AgentTimelineEvent event) =>
    event.kind == AgentTimelineEventKind.tool &&
    event.toolStatus == AgentTimelineToolStatus.failed;

bool _hasDetail(AgentTimelineEvent event) => switch (event.kind) {
  AgentTimelineEventKind.thinking => event.text.trim().isNotEmpty,
  AgentTimelineEventKind.tool =>
    (event.toolInput?.isNotEmpty == true) ||
        (event.toolOutput?.isNotEmpty == true) ||
        event.text.isNotEmpty,
  AgentTimelineEventKind.todo => event.text.trim().isNotEmpty,
  AgentTimelineEventKind.status => false,
  _ => false,
};

class _ActivityDetail extends StatelessWidget {
  const _ActivityDetail({required this.event});

  final AgentTimelineEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    switch (event.kind) {
      case AgentTimelineEventKind.thinking:
        return SelectableText(
          event.text,
          style: theme.textTheme.bodySmall?.copyWith(
            color: scheme.onSurfaceVariant,
            height: 1.4,
          ),
        );
      case AgentTimelineEventKind.todo:
        final lines = event.text
            .split('\n')
            .where((line) => line.trim().isNotEmpty)
            .toList();
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            for (final line in lines)
              Padding(
                padding: const EdgeInsets.only(bottom: 3),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(
                      line.startsWith('[x]')
                          ? Symbols.check_box
                          : Symbols.check_box_outline_blank,
                      size: 15,
                      fill: 1,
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
        );
      case AgentTimelineEventKind.tool:
        final input = event.toolInput?.trim() ?? '';
        final output = (event.toolOutput ?? event.text).trim();
        final failed = failedStatus(event);
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (input.isNotEmpty) ...[
              _DetailLabel(label: 'agentHostTimelineInput'.tr()),
              const SizedBox(height: 3),
              _CodeBlock(text: input),
            ],
            if (output.isNotEmpty) ...[
              if (input.isNotEmpty) const SizedBox(height: MaidKitSpace.xs),
              _DetailLabel(label: 'agentHostTimelineOutput'.tr()),
              const SizedBox(height: 3),
              _CodeBlock(text: output, error: failed),
            ],
          ],
        );
      default:
        return const SizedBox.shrink();
    }
  }
}

class _DetailLabel extends StatelessWidget {
  const _DetailLabel({required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Text(
      label.toUpperCase(),
      style: theme.textTheme.labelSmall?.copyWith(
        color: theme.colorScheme.onSurfaceVariant,
        letterSpacing: 0.8,
        fontSize: 10,
      ),
    );
  }
}

class _CodeBlock extends StatelessWidget {
  const _CodeBlock({required this.text, this.error = false});

  final String text;
  final bool error;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      constraints: const BoxConstraints(maxHeight: 240),
      padding: const EdgeInsets.all(MaidKitSpace.xs + 2),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: SingleChildScrollView(
        child: SelectableText(
          text,
          style: theme.textTheme.bodySmall?.copyWith(
            fontFamily: MaidKitFonts.mono,
            fontSize: 11.5,
            color: error ? scheme.error : null,
          ),
        ),
      ),
    );
  }
}

/// Reveals a newly added timeline block or step with a short rise and fade.
class _Reveal extends StatefulWidget {
  const _Reveal({super.key, required this.child});

  final Widget child;

  @override
  State<_Reveal> createState() => _RevealState();
}

class _RevealState extends State<_Reveal> with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 260),
  );
  late final Animation<double> _curve = CurvedAnimation(
    parent: _controller,
    curve: Curves.easeOutCubic,
  );
  late final Animation<Offset> _slide = Tween<Offset>(
    begin: const Offset(0, 0.04),
    end: Offset.zero,
  ).animate(_curve);

  bool _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_started) return;
    _started = true;
    if (MediaQuery.disableAnimationsOf(context)) {
      _controller.value = 1;
    } else {
      _controller.forward();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return FadeTransition(
      opacity: _curve,
      child: SlideTransition(position: _slide, child: widget.child),
    );
  }
}

/// Size + fade drawer shared by every disclosure in the timeline.
class _Collapsible extends StatelessWidget {
  const _Collapsible({required this.expanded, required this.child});

  final bool expanded;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    return AnimatedSize(
      duration: reduceMotion
          ? Duration.zero
          : const Duration(milliseconds: 220),
      curve: Curves.easeOutCubic,
      alignment: Alignment.topCenter,
      child: expanded
          ? child
          : const SizedBox(width: double.infinity, height: 0),
    );
  }
}

class _MessageCard extends StatelessWidget {
  const _MessageCard({required this.event, this.header});

  final AgentTimelineEvent event;
  final Widget? header;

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
            if (header != null) ...[
              header!,
              if (event.text.isNotEmpty) const SizedBox(height: 6),
            ],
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
                            width: 26,
                            height: 26,
                          ),
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: event.text));
                          },
                          icon: Icon(
                            Symbols.content_copy,
                            size: 15,
                            fill: 1,
                            color: scheme.onSurfaceVariant.withValues(
                              alpha: 0.75,
                            ),
                          ),
                        ),
                      ],
                    ),
          ],
        ),
      ),
    );
  }
}

class _TurnMetricsFooter extends StatelessWidget {
  const _TurnMetricsFooter({required this.event});

  final AgentTimelineEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final parts = <String>[];
    if (event.model != null && event.model!.isNotEmpty) {
      parts.add(event.model!);
    }
    if (event.durationMs != null) {
      parts.add(_formatDurationMs(event.durationMs!));
    }
    if (event.ttftMs != null) {
      parts.add('TTFT ${_formatDurationMs(event.ttftMs!)}');
    }
    final cacheRate = _cacheHitRate(event);
    if (event.inputTokens != null || event.outputTokens != null) {
      final inTok = _compactTokens(event.inputTokens ?? 0);
      final outTok = _compactTokens(event.outputTokens ?? 0);
      final cached = event.cachedTokens != null && event.cachedTokens! > 0
          ? ' (${_compactTokens(event.cachedTokens!)} cached'
                '${cacheRate != null ? ' ${(cacheRate * 100).round()}%' : ''})'
          : '';
      parts.add('$inTok in · $outTok out$cached');
    } else if (cacheRate != null) {
      parts.add('${(cacheRate * 100).round()}% cache');
    }
    if (event.outputTokens != null &&
        event.outputTokens! > 0 &&
        event.durationMs != null &&
        event.durationMs! > (event.ttftMs ?? 0)) {
      final genMs = event.durationMs! - (event.ttftMs ?? 0);
      if (genMs > 0) {
        parts.add('${(event.outputTokens! / (genMs / 1000)).round()} tok/s');
      }
    }
    if (event.costUsd != null && event.costUsd! > 0) {
      parts.add('\$${event.costUsd!.toStringAsFixed(4)}');
    }
    if (parts.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.xs,
        3,
        MaidKitSpace.xs,
        2,
      ),
      child: Text(
        parts.join(' · '),
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: theme.textTheme.labelSmall?.copyWith(
          fontFamily: MaidKitFonts.mono,
          color: scheme.onSurfaceVariant.withValues(alpha: 0.8),
        ),
      ),
    );
  }
}

double? _cacheHitRate(AgentTimelineEvent event) {
  final explicit = event.cacheHitRate;
  if (explicit != null) return explicit.clamp(0.0, 1.0);
  final cached = event.cachedTokens;
  final input = event.inputTokens;
  if (cached == null || cached <= 0) return null;
  final total = (input ?? 0) + cached;
  if (total <= 0) return null;
  return (cached / total).clamp(0.0, 1.0);
}

String _formatDurationMs(int ms) {
  if (ms < 1000) return '${ms}ms';
  if (ms < 10000) return '${(ms / 1000).toStringAsFixed(2)}s';
  return '${(ms / 1000).toStringAsFixed(1)}s';
}

class _NoticeRow extends StatelessWidget {
  const _NoticeRow({required this.event});

  final AgentTimelineEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.sm,
        vertical: 7,
      ),
      decoration: BoxDecoration(
        color: scheme.errorContainer.withValues(alpha: 0.45),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(Symbols.error_outline, size: 16, fill: 1, color: scheme.error),
          const SizedBox(width: MaidKitSpace.xs),
          Expanded(
            child: SelectableText(
              event.text,
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
            ),
          ),
        ],
      ),
    );
  }
}

class _RunningTurnIndicator extends StatelessWidget {
  const _RunningTurnIndicator({this.label});

  final String? label;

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
            width: 14,
            height: 14,
            child: CircularProgressIndicator(strokeWidth: 1.9),
          ),
          const SizedBox(width: MaidKitSpace.sm),
          Text(
            label ?? 'agentHostWorking'.tr(),
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ),
    );
  }
}

String _compactTokens(int count) {
  if (count >= 1000000) return '${(count / 1000000).toStringAsFixed(1)}M';
  if (count >= 1000) return '${(count / 1000).toStringAsFixed(1)}k';
  return '$count';
}
