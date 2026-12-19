import 'dart:async';
import 'dart:math' as math;

import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/deploy_terminal.dart';
import 'package:maid_kit/shared/presentation/task_progress.dart';
import 'package:maid_kit/shared/presentation/top_bar_popover.dart';
import 'package:maid_kit/theme.dart';

final backgroundTasksActiveCountProvider = Provider<int>((ref) {
  final transfers = ref.watch(taskProgressProvider);
  final deploys = ref.watch(deploySessionsProvider);
  return transfers.where((task) => task.isActive).length +
      deploys.where((session) => session.isRunning).length;
});

/// The workspace's background work control.
///
/// It replaces the floating task pill and only exists while work is running:
/// the glyph is a live progress ring with the active count beside it, and
/// tapping it unfolds the ledger of everything working in the background.
/// When nothing is active the slot collapses out of the top bar entirely.
class BackgroundTasksButton extends ConsumerWidget {
  const BackgroundTasksButton({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final transfers = ref.watch(taskProgressProvider);
    final deploys = ref.watch(deploySessionsProvider);
    final activeCount = ref.watch(backgroundTasksActiveCountProvider);
    final progress = _aggregateProgress(transfers, deploys);
    final reduceMotion = MediaQuery.disableAnimationsOf(context);

    ref.listen<int>(backgroundTasksActiveCountProvider, (previous, next) {
      if (next == 0) {
        ref
            .read(activeTopBarMenuProvider.notifier)
            .close(TopBarMenu.backgroundTasks);
      }
    });

    return AnimatedSize(
      duration: reduceMotion
          ? Duration.zero
          : const Duration(milliseconds: 180),
      curve: Curves.easeOutCubic,
      alignment: Alignment.center,
      child: activeCount == 0
          ? const SizedBox(width: 0, height: 40)
          : SizedBox(
              width: 40,
              height: 40,
              child: TopBarPopover(
                menu: TopBarMenu.backgroundTasks,
                maxHeightFactor: 0.64,
                buttonBuilder: (context, open, toggle) {
                  final scheme = Theme.of(context).colorScheme;
                  return IconButton(
                    tooltip: 'taskProgressActiveTooltip'.tr(
                      args: ['$activeCount'],
                    ),
                    visualDensity: VisualDensity.compact,
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(
                      minWidth: 40,
                      minHeight: 40,
                    ),
                    onPressed: toggle,
                    icon: _ActiveTaskGlyph(
                      count: activeCount,
                      progress: progress,
                      color: scheme.primary,
                      track: scheme.surfaceContainerHighest,
                      iconColor: scheme.onSurface,
                    ),
                  );
                },
                panelBuilder: (context, close) =>
                    BackgroundTasksPanel(onClose: close),
              ),
            ),
    );
  }
}

/// Sums the known progress of everything active; any active task without a
/// proportion makes the ring indeterminate instead of inventing a number.
double? _aggregateProgress(
  List<AppTaskProgress> transfers,
  List<DeploySession> deploys,
) {
  final activeTransfers = transfers.where((task) => task.isActive);
  final activeDeploys = deploys.where((session) => session.isRunning);
  if (activeTransfers.isEmpty && activeDeploys.isEmpty) return null;
  final values = <double>[];
  for (final task in activeTransfers) {
    final progress = task.progress;
    if (progress == null) return null;
    values.add(progress);
  }
  for (final session in activeDeploys) {
    final progress = session.progress;
    if (progress == null) return null;
    values.add(progress.clamp(0.0, 1.0));
  }
  if (values.isEmpty) return null;
  return values.reduce((a, b) => a + b) / values.length;
}

/// The active button glyph: a 24px progress ring around the task glyph, with
/// the active count as a badge once there is more than one thing running.
class _ActiveTaskGlyph extends StatelessWidget {
  const _ActiveTaskGlyph({
    required this.count,
    required this.progress,
    required this.color,
    required this.track,
    required this.iconColor,
  });

  final int count;
  final double? progress;
  final Color color;
  final Color track;
  final Color iconColor;

  @override
  Widget build(BuildContext context) {
    final progress = this.progress;
    final ring = progress == null
        ? CircularProgressIndicator(
            strokeWidth: 2,
            color: color,
            backgroundColor: track,
          )
        : TweenAnimationBuilder<double>(
            tween: Tween<double>(end: progress),
            duration: const Duration(milliseconds: 260),
            curve: Curves.easeOutCubic,
            builder: (context, value, _) => CircularProgressIndicator(
              value: value,
              strokeWidth: 2,
              strokeCap: StrokeCap.round,
              color: color,
              backgroundColor: track,
            ),
          );

    return Badge(
      isLabelVisible: count > 1,
      label: Text('$count'),
      backgroundColor: color,
      textColor: Theme.of(context).colorScheme.onPrimary,
      child: SizedBox(
        width: 24,
        height: 24,
        child: Stack(
          alignment: Alignment.center,
          children: [
            SizedBox.expand(child: ring),
            Icon(Symbols.bolt, size: 13, color: iconColor),
          ],
        ),
      ),
    );
  }
}

/// The unfolded ledger of background work: file transfers first, then the
/// script and deploy sessions running in task terminals.
class BackgroundTasksPanel extends ConsumerWidget {
  const BackgroundTasksPanel({super.key, required this.onClose});

  final VoidCallback onClose;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final transfers = ref.watch(taskProgressProvider);
    final deploys = ref.watch(deploySessionsProvider);
    final runningDeploys = deploys
        .where((session) => session.isRunning)
        .toList(growable: false);
    final activeCount =
        transfers.where((task) => task.isActive).length + runningDeploys.length;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    if (transfers.isEmpty && runningDeploys.isEmpty) {
      return const SizedBox.shrink();
    }

    return AnimatedSize(
      duration: reduceMotion
          ? Duration.zero
          : const Duration(milliseconds: 220),
      curve: Curves.easeOutCubic,
      alignment: Alignment.topCenter,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(14, 12, 14, 8),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    'taskProgressButton'.tr(),
                    style: theme.textTheme.titleSmall?.copyWith(
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                if (activeCount > 0)
                  Text(
                    'taskProgressActiveCount'.tr(args: ['$activeCount']),
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.primary,
                      fontWeight: FontWeight.w600,
                      fontFamily: MaidKitFonts.mono,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
              ],
            ),
          ),
          Flexible(
            child: SingleChildScrollView(
              padding: const EdgeInsets.only(bottom: 8),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (transfers.isNotEmpty) ...[
                    _TaskSectionHeader(
                      label: 'taskProgressTransfers'.tr(),
                      count: transfers.length,
                    ),
                    for (var index = 0; index < transfers.length; index++)
                      _TaskEntryReveal(
                        key: ValueKey('transfer-${transfers[index].id}'),
                        index: index,
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(10, 0, 10, 8),
                          child: TaskProgressListTile(task: transfers[index]),
                        ),
                      ),
                  ],
                  if (runningDeploys.isNotEmpty) ...[
                    _TaskSectionHeader(
                      label: 'taskProgressScripts'.tr(),
                      count: runningDeploys.length,
                    ),
                    for (var index = 0; index < runningDeploys.length; index++)
                      _TaskEntryReveal(
                        key: ValueKey('deploy-${runningDeploys[index].id}'),
                        index: transfers.length + index,
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(10, 0, 10, 8),
                          child: _DeployTaskTile(
                            session: runningDeploys[index],
                            onOpenLog: () {
                              onClose();
                              showDeployTerminal(ref, runningDeploys[index].id);
                            },
                            onTerminate: () => unawaited(
                              ref
                                  .read(deploySessionsProvider.notifier)
                                  .terminate(runningDeploys[index].id),
                            ),
                          ),
                        ),
                      ),
                  ],
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _TaskSectionHeader extends StatelessWidget {
  const _TaskSectionHeader({required this.label, required this.count});

  final String label;
  final int count;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 6, 16, 8),
      child: Row(
        children: [
          Text(
            label,
            style: theme.textTheme.labelMedium?.copyWith(
              color: scheme.onSurfaceVariant,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(width: 6),
          Text(
            '$count',
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant.withValues(alpha: 0.8),
              fontFamily: MaidKitFonts.mono,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }
}

/// Fades and slides a ledger row in when it first appears, staggered by its
/// position so a batch of new tasks reads as one arrival instead of a snap.
class _TaskEntryReveal extends StatefulWidget {
  const _TaskEntryReveal({super.key, required this.index, required this.child});

  final int index;
  final Widget child;

  @override
  State<_TaskEntryReveal> createState() => _TaskEntryRevealState();
}

class _TaskEntryRevealState extends State<_TaskEntryReveal>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 220),
  );
  late final CurvedAnimation _curve = CurvedAnimation(
    parent: _controller,
    curve: Curves.easeOutCubic,
  );
  Timer? _delay;
  var _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_started) return;
    _started = true;
    if (MediaQuery.disableAnimationsOf(context)) {
      _controller.value = 1;
      return;
    }
    final delay = Duration(milliseconds: math.min(widget.index, 5) * 35);
    _delay = Timer(delay, () {
      if (mounted) _controller.forward();
    });
  }

  @override
  void dispose() {
    _delay?.cancel();
    _controller.dispose();
    _curve.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return FadeTransition(
      opacity: _curve,
      child: SlideTransition(
        position: Tween<Offset>(
          begin: const Offset(0, -0.08),
          end: Offset.zero,
        ).animate(_curve),
        child: widget.child,
      ),
    );
  }
}

/// One running script or deploy in the ledger. Tapping the row opens its task
/// terminal; a row that can be cancelled carries its terminate control.
class _DeployTaskTile extends StatelessWidget {
  const _DeployTaskTile({
    required this.session,
    required this.onOpenLog,
    required this.onTerminate,
  });

  final DeploySession session;
  final VoidCallback onOpenLog;
  final VoidCallback onTerminate;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final color = scheme.primary;
    final status = 'taskProgressStatusRunning'.tr();
    final subtitle = session.subtitle.trim();
    final details = subtitle.isEmpty ? status : '$status · $subtitle';
    final progress = session.progress?.clamp(0.0, 1.0).toDouble();
    final progressDetail = session.progressDetail?.trim();
    final detailLine = progressDetail == null || progressDetail.isEmpty
        ? details
        : '$details · $progressDetail';

    return Tooltip(
      message: 'taskProgressOpenLog'.tr(),
      waitDuration: const Duration(milliseconds: 600),
      child: Material(
        color: scheme.surfaceContainerLow,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(MaidKitRadius.md),
          side: BorderSide(color: scheme.outlineVariant.withValues(alpha: 0.5)),
        ),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onOpenLog,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(12, 10, 6, 10),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    _DeployStatusGlyph(progress: progress, color: color),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            session.title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodyMedium?.copyWith(
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            detailLine,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (progress != null) ...[
                      const SizedBox(width: 8),
                      Text(
                        '${(progress * 100).round()}%',
                        style: theme.textTheme.labelMedium?.copyWith(
                          color: color,
                          fontWeight: FontWeight.w700,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                    ],
                    if (session.canTerminate)
                      IconButton(
                        visualDensity: VisualDensity.compact,
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints.tightFor(
                          width: 30,
                          height: 30,
                        ),
                        tooltip: 'deployTerminate'.tr(),
                        onPressed: onTerminate,
                        icon: Icon(
                          Symbols.stop_circle,
                          size: 18,
                          color: scheme.onSurfaceVariant,
                        ),
                      )
                    else
                      const SizedBox(width: 6),
                  ],
                ),
                const SizedBox(height: 8),
                ClipRRect(
                  borderRadius: BorderRadius.circular(MaidKitRadius.xs),
                  child: LinearProgressIndicator(
                    value: progress,
                    minHeight: 3,
                    color: color,
                    backgroundColor: scheme.surfaceContainerHighest,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Progress ring for a running script/deploy, with the terminal glyph in the
/// hole.
class _DeployStatusGlyph extends StatelessWidget {
  const _DeployStatusGlyph({required this.progress, required this.color});

  final double? progress;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final progress = this.progress;
    final ring = progress == null
        ? CircularProgressIndicator(
            strokeWidth: 3,
            color: color,
            backgroundColor: Theme.of(context)
                .colorScheme
                .surfaceContainerHighest,
          )
        : TweenAnimationBuilder<double>(
            tween: Tween<double>(end: progress),
            duration: const Duration(milliseconds: 260),
            curve: Curves.easeOutCubic,
            builder: (context, value, _) => CircularProgressIndicator(
              value: value,
              strokeWidth: 3,
              strokeCap: StrokeCap.round,
              color: color,
            ),
          );

    return SizedBox(
      width: 34,
      height: 34,
      child: Stack(
        alignment: Alignment.center,
        children: [
          SizedBox.expand(child: ring),
          Icon(Symbols.terminal, size: 16, color: color),
        ],
      ),
    );
  }
}
