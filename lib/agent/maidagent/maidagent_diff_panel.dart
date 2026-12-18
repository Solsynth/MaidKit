import 'dart:async';
import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_models.dart';
import 'maidagent_service.dart';

/// Paseo-inspired Git Changes & Diff inspector for a coding-agent session.
///
/// Lists staged, unstaged and untracked files in the session's working
/// directory alongside a syntax-tinted unified diff, with quick actions to
/// mention a file (`@path`) or ask the agent to review the diff.
class MaidAgentDiffPanel extends StatefulWidget {
  const MaidAgentDiffPanel({
    super.key,
    required this.session,
    required this.service,
    this.initialStatus,
    this.onStatusLoaded,
    this.onMentionPath,
    this.onAskReview,
  });

  final MaidAgentSession session;
  final MaidAgentService service;
  final MaidAgentGitStatus? initialStatus;
  final ValueChanged<MaidAgentGitStatus>? onStatusLoaded;
  final ValueChanged<String>? onMentionPath;
  final ValueChanged<String?>? onAskReview;

  @override
  State<MaidAgentDiffPanel> createState() => _MaidAgentDiffPanelState();
}

class _MaidAgentDiffPanelState extends State<MaidAgentDiffPanel> {
  MaidAgentGitStatus? _status;
  String? _selectedPath;
  bool _selectedUntracked = false;
  String _diffText = '';
  bool _loadingStatus = false;
  bool _loadingDiff = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _status = widget.initialStatus;
    unawaited(_refresh());
  }

  @override
  void didUpdateWidget(covariant MaidAgentDiffPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.session.id != widget.session.id ||
        oldWidget.session.cwd != widget.session.cwd) {
      _status = widget.initialStatus;
      _selectedPath = null;
      _selectedUntracked = false;
      _diffText = '';
      unawaited(_refresh());
    }
  }

  Future<void> _refresh() async {
    if (_loadingStatus) return;
    setState(() {
      _loadingStatus = true;
      _error = null;
    });
    try {
      final status = await widget.service.gitStatus(widget.session);
      if (!mounted) return;
      widget.onStatusLoaded?.call(status);
      String? nextPath = _selectedPath;
      bool nextUntracked = _selectedUntracked;
      if (status.files.isEmpty) {
        nextPath = null;
        nextUntracked = false;
      } else if (nextPath == null ||
          !status.files.any((file) => file.path == nextPath)) {
        nextPath = status.files.first.path;
        nextUntracked = status.files.first.isUntracked;
      } else {
        final match = status.files.firstWhere((f) => f.path == nextPath);
        nextUntracked = match.isUntracked;
      }
      setState(() {
        _status = status;
        _selectedPath = nextPath;
        _selectedUntracked = nextUntracked;
        _loadingStatus = false;
      });
      if (nextPath != null) {
        await _loadDiff(nextPath, untracked: nextUntracked);
      } else {
        if (mounted) setState(() => _diffText = '');
      }
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _loadingStatus = false;
        _error = '$error';
      });
    }
  }

  Future<void> _loadDiff(String path, {required bool untracked}) async {
    setState(() {
      _selectedPath = path;
      _selectedUntracked = untracked;
      _loadingDiff = true;
    });
    try {
      final diff = await widget.service.gitDiff(
        widget.session,
        path: path,
        untracked: untracked,
      );
      if (!mounted || _selectedPath != path) return;
      setState(() {
        _diffText = diff;
        _loadingDiff = false;
      });
    } catch (error) {
      if (!mounted || _selectedPath != path) return;
      setState(() {
        _diffText = '';
        _loadingDiff = false;
        _error = '$error';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final status = _status;

    if (_loadingStatus && status == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (status == null || !status.isGitRepo) {
      return MaidKitEmptyState(
        compact: true,
        icon: Symbols.difference,
        title: status?.unavailableReason != null
            ? 'agentHostChangesUnavailable'.tr()
            : 'agentHostChangesNotRepo'.tr(),
        description:
            status?.unavailableReason ?? 'agentHostChangesNotRepoHint'.tr(),
        action: FilledButton.tonalIcon(
          onPressed: _refresh,
          icon: const Icon(Symbols.refresh, size: 16),
          label: Text('agentHostRefresh'.tr()),
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _buildSummaryBar(context, status),
        if (_error != null)
          Padding(
            padding: const EdgeInsets.only(bottom: MaidKitSpace.xs),
            child: Text(
              _error!,
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
            ),
          ),
        Expanded(
          child: !status.hasChanges
              ? MaidKitEmptyState(
                  compact: true,
                  icon: Symbols.check_circle,
                  title: 'agentHostChangesClean'.tr(),
                  description: 'agentHostChangesCleanHint'.tr(),
                )
              : LayoutBuilder(
                  builder: (context, constraints) {
                    final narrow = constraints.maxWidth < 560;
                    final fileList = _buildFileList(context, status.files);
                    final diffView = _buildDiffView(context);
                    if (narrow) {
                      return Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          SizedBox(height: 150, child: fileList),
                          const SizedBox(height: MaidKitSpace.sm),
                          Expanded(child: diffView),
                        ],
                      );
                    }
                    return Row(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        SizedBox(width: 240, child: fileList),
                        const SizedBox(width: MaidKitSpace.sm),
                        Expanded(child: diffView),
                      ],
                    );
                  },
                ),
        ),
      ],
    );
  }

  Widget _buildSummaryBar(BuildContext context, MaidAgentGitStatus status) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final addedColor = _addedColor(theme);
    final removedColor = scheme.error;
    return Padding(
      padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
      child: Row(
        children: [
          Icon(Symbols.account_tree, size: 16, color: scheme.primary),
          const SizedBox(width: MaidKitSpace.xs),
          Flexible(
            child: Text(
              status.branch ?? 'HEAD',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.labelLarge?.copyWith(
                fontFamily: MaidKitFonts.mono,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          if (status.isWorktree) ...[
            const SizedBox(width: MaidKitSpace.xs),
            _InlineBadge(
              label: 'agentHostWorktreeBadge'.tr(),
              color: scheme.secondaryContainer,
              foreground: scheme.onSecondaryContainer,
            ),
          ],
          if (status.ahead > 0 || status.behind > 0) ...[
            const SizedBox(width: MaidKitSpace.xs),
            Text(
              [
                if (status.ahead > 0) '↑${status.ahead}',
                if (status.behind > 0) '↓${status.behind}',
              ].join(' '),
              style: theme.textTheme.labelSmall?.copyWith(
                fontFamily: MaidKitFonts.mono,
                color: scheme.onSurfaceVariant,
              ),
            ),
          ],
          if (status.hasChanges) ...[
            const SizedBox(width: MaidKitSpace.md),
            Text(
              '${status.files.length}',
              style: theme.textTheme.labelSmall?.copyWith(
                fontFamily: MaidKitFonts.mono,
                color: scheme.onSurfaceVariant,
              ),
            ),
            if (status.totalAdditions > 0) ...[
              const SizedBox(width: MaidKitSpace.xs),
              Text(
                '+${status.totalAdditions}',
                style: theme.textTheme.labelSmall?.copyWith(
                  fontFamily: MaidKitFonts.mono,
                  color: addedColor,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
            if (status.totalDeletions > 0) ...[
              const SizedBox(width: MaidKitSpace.xxs),
              Text(
                '-${status.totalDeletions}',
                style: theme.textTheme.labelSmall?.copyWith(
                  fontFamily: MaidKitFonts.mono,
                  color: removedColor,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
          ],
          const Spacer(),
          if (status.hasChanges && widget.onAskReview != null)
            TextButton.icon(
              style: TextButton.styleFrom(
                visualDensity: VisualDensity.compact,
                padding: const EdgeInsets.symmetric(
                  horizontal: MaidKitSpace.sm,
                  vertical: 4,
                ),
              ),
              onPressed: () => widget.onAskReview?.call(_selectedPath),
              icon: const Icon(Symbols.rate_review, size: 15),
              label: Text('agentHostAskReview'.tr()),
            ),
          IconButton(
            tooltip: 'agentHostRefresh'.tr(),
            visualDensity: VisualDensity.compact,
            onPressed: _loadingStatus ? null : () => unawaited(_refresh()),
            icon: _loadingStatus
                ? const SizedBox(
                    width: 14,
                    height: 14,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Symbols.refresh, size: 16),
          ),
        ],
      ),
    );
  }

  Widget _buildFileList(BuildContext context, List<MaidAgentGitFile> files) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final addedColor = _addedColor(theme);
    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainer,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: ListView.builder(
        padding: const EdgeInsets.all(MaidKitSpace.xs),
        itemCount: files.length,
        itemBuilder: (context, index) {
          final file = files[index];
          final selected = file.path == _selectedPath;
          final slash = file.path.lastIndexOf('/');
          final name = slash >= 0 ? file.path.substring(slash + 1) : file.path;
          final dir = slash >= 0 ? file.path.substring(0, slash) : '';
          final badgeColor = switch (file.statusCode) {
            'A' || 'U' => addedColor,
            'D' => scheme.error,
            'R' => scheme.tertiary,
            _ => scheme.primary,
          };
          return Material(
            color: selected
                ? scheme.primaryContainer.withValues(alpha: 0.45)
                : Colors.transparent,
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
            child: InkWell(
              borderRadius: BorderRadius.circular(MaidKitRadius.xs),
              onTap: () =>
                  unawaited(_loadDiff(file.path, untracked: file.isUntracked)),
              child: Padding(
                padding: const EdgeInsets.symmetric(
                  horizontal: MaidKitSpace.sm,
                  vertical: 6,
                ),
                child: Row(
                  children: [
                    SizedBox(
                      width: 16,
                      child: Text(
                        file.statusCode,
                        style: theme.textTheme.labelSmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          fontWeight: FontWeight.w700,
                          color: badgeColor,
                        ),
                      ),
                    ),
                    const SizedBox(width: MaidKitSpace.xs),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodySmall?.copyWith(
                              fontWeight: selected
                                  ? FontWeight.w600
                                  : FontWeight.w500,
                            ),
                          ),
                          if (dir.isNotEmpty)
                            Text(
                              dir,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: scheme.onSurfaceVariant,
                                fontFamily: MaidKitFonts.mono,
                              ),
                            ),
                        ],
                      ),
                    ),
                    if (file.additions > 0 || file.deletions > 0) ...[
                      const SizedBox(width: MaidKitSpace.xs),
                      Text(
                        [
                          if (file.additions > 0) '+${file.additions}',
                          if (file.deletions > 0) '-${file.deletions}',
                        ].join(' '),
                        style: theme.textTheme.labelSmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                    if (widget.onMentionPath != null)
                      IconButton(
                        tooltip: 'agentHostMentionFile'.tr(),
                        visualDensity: VisualDensity.compact,
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints.tightFor(
                          width: 24,
                          height: 24,
                        ),
                        onPressed: () =>
                            widget.onMentionPath?.call('@${file.path}'),
                        icon: Icon(
                          Symbols.alternate_email,
                          size: 14,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  Widget _buildDiffView(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final addedColor = _addedColor(theme);
    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainer,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (_selectedPath != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(
                MaidKitSpace.md,
                MaidKitSpace.xs,
                MaidKitSpace.xs,
                MaidKitSpace.xs,
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      _selectedPath!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelMedium?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                  if (_diffText.isNotEmpty)
                    IconButton(
                      tooltip: 'agentHostCopyDiff'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: () {
                        Clipboard.setData(ClipboardData(text: _diffText));
                      },
                      icon: const Icon(Symbols.content_copy, size: 15),
                    ),
                ],
              ),
            ),
          Expanded(
            child: _loadingDiff
                ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
                : _diffText.trim().isEmpty
                ? MaidKitEmptyState(
                    compact: true,
                    icon: Symbols.difference,
                    title: 'agentHostDiffEmpty'.tr(),
                  )
                : _UnifiedDiffLines(
                    diff: _diffText,
                    addedColor: addedColor,
                    removedColor: scheme.error,
                  ),
          ),
        ],
      ),
    );
  }
}

class _UnifiedDiffLines extends StatelessWidget {
  const _UnifiedDiffLines({
    required this.diff,
    required this.addedColor,
    required this.removedColor,
  });

  final String diff;
  final Color addedColor;
  final Color removedColor;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final lines = const LineSplitter().convert(diff);
    final baseStyle = theme.textTheme.bodySmall?.copyWith(
      fontFamily: MaidKitFonts.mono,
      height: 1.45,
      fontSize: 12,
    );
    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.sm,
        0,
        MaidKitSpace.sm,
        MaidKitSpace.md,
      ),
      itemCount: lines.length,
      itemBuilder: (context, index) {
        final line = lines[index];
        Color? bg;
        Color? fg;
        if (line.startsWith('@@')) {
          bg = scheme.surfaceContainerHigh;
          fg = scheme.primary;
        } else if (line.startsWith('+++') ||
            line.startsWith('---') ||
            line.startsWith('diff --git') ||
            line.startsWith('index ')) {
          fg = scheme.onSurfaceVariant;
        } else if (line.startsWith('+')) {
          bg = addedColor.withValues(alpha: 0.12);
          fg = addedColor;
        } else if (line.startsWith('-')) {
          bg = removedColor.withValues(alpha: 0.12);
          fg = removedColor;
        }
        return Container(
          color: bg,
          padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.xs),
          child: SelectableText(
            line.isEmpty ? ' ' : line,
            style: baseStyle?.copyWith(color: fg),
          ),
        );
      },
    );
  }
}

class _InlineBadge extends StatelessWidget {
  const _InlineBadge({
    required this.label,
    required this.color,
    required this.foreground,
  });

  final String label;
  final Color color;
  final Color foreground;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: color,
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      ),
      child: Text(
        label,
        style: Theme.of(context).textTheme.labelSmall
            ?.copyWith(color: foreground, fontWeight: FontWeight.w600),
      ),
    );
  }
}

Color _addedColor(ThemeData theme) => theme.brightness == Brightness.dark
    ? const Color(0xFF81C784)
    : const Color(0xFF2E7D32);
