import 'dart:async';
import 'dart:math' as math;

import 'package:easy_localization/easy_localization.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/island_section.dart';
import 'package:maid_kit/theme.dart';

import 'maidcafe_stats.dart';
import 'maidcafe_stream.dart';
import 'server_health_chip.dart';

/// The daemon's overview of host health, read straight from
/// `GET /api/v1/health`.
///
/// Every other surface shows only the score that rides each metric sample; this
/// card is where that number is explained — which dimensions the daemon
/// measured, against which thresholds, which ones crossed one, and which ones
/// it left out because they do not apply to the host.
class MaidCafeHealthSection extends StatefulWidget {
  const MaidCafeHealthSection({
    super.key,
    required this.session,
    this.refreshTrigger = 0,
  });

  final MaidCafeStreamSession session;

  /// Incrementing this counter asks the section to re-read `/api/v1/health`
  /// in place so updated numbers and bars animate smoothly from their previous
  /// readings.
  final int refreshTrigger;

  @override
  State<MaidCafeHealthSection> createState() => _MaidCafeHealthSectionState();
}

class _MaidCafeHealthSectionState extends State<MaidCafeHealthSection> {
  static const _animDuration = Duration(milliseconds: 420);
  static const _animCurve = Curves.easeOutCubic;

  MaidCafeHealthReport? _report;
  var _loading = true;
  String? _error;

  /// A daemon older than the health feature answers its 404 for the route
  /// itself, which says something about the daemon rather than about this
  /// read: it is not an error the user can retry away.
  var _unsupported = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void didUpdateWidget(MaidCafeHealthSection oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.session != widget.session) {
      _report = null;
      unawaited(_load());
    } else if (oldWidget.refreshTrigger != widget.refreshTrigger) {
      unawaited(_load());
    }
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
      _unsupported = false;
    });
    try {
      final response = await widget.session.healthReport();
      final report = parseMaidCafeHealthReport(response);
      if (!mounted) return;
      setState(() {
        _loading = false;
        _report = report;
        _error = report == null ? 'commonSomethingWentWrong'.tr() : null;
      });
    } on MaidCafeRouteMissingException {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _report = null;
        _unsupported = true;
      });
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _report = null;
        _error = error.toString();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final report = _report;
    final evaluatedAt = report?.evaluatedAt;
    return MaidKitTonalSurface(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.lg,
          MaidKitSpace.md,
          MaidKitSpace.sm,
          MaidKitSpace.lg,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    'detailHealth'.tr(),
                    style: theme.textTheme.titleSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
                if (evaluatedAt != null) ...[
                  Tooltip(
                    message: 'maidCafeHealthEvaluatedAt'.tr(
                      args: [
                        DateFormat('yyyy-MM-dd HH:mm:ss')
                            .format(evaluatedAt.toLocal()),
                      ],
                    ),
                    child: AnimatedSwitcher(
                      duration: const Duration(milliseconds: 220),
                      child: Text(
                        DateFormat('HH:mm:ss').format(evaluatedAt.toLocal()),
                        key: ValueKey(evaluatedAt.millisecondsSinceEpoch),
                        style: theme.textTheme.labelSmall?.copyWith(
                          color: scheme.outline,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: MaidKitSpace.xs),
                ],
                IconButton(
                  tooltip: 'commonRefresh'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: _loading ? null : _load,
                  icon: _loading && report != null
                      ? SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(
                            strokeWidth: 1.8,
                            color: scheme.primary,
                          ),
                        )
                      : const Icon(Symbols.refresh, size: 18),
                ),
              ],
            ),
            if (_loading && report == null)
              const Padding(
                padding: EdgeInsets.only(right: MaidKitSpace.sm, top: 8),
                child: LinearProgressIndicator(minHeight: 2),
              )
            else if (_unsupported)
              _note(
                scheme,
                theme,
                Symbols.help,
                'maidCafeHealthUnsupported'.tr(),
              )
            else if (_error != null)
              _note(scheme, theme, Symbols.error, _error!)
            else if (report != null)
              _reportBody(report),
          ],
        ),
      ),
    );
  }

  Widget _note(
    ColorScheme scheme,
    ThemeData theme,
    IconData icon,
    String message,
  ) => Padding(
    padding: const EdgeInsets.only(right: MaidKitSpace.sm, top: 8),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(icon, size: 18, color: scheme.onSurfaceVariant),
        const SizedBox(width: 10),
        Expanded(
          child: Text(
            message,
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ),
      ],
    ),
  );

  Widget _reportBody(MaidCafeHealthReport report) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final health = report.health;
    final issues = report.issues;
    final statusColor = serverHealthStatusColor(health.status, scheme);
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.sm),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SizedBox(height: MaidKitSpace.xs),
          Row(
            crossAxisAlignment: CrossAxisAlignment.center,
            children: [
              _AnimatedScoreRing(
                score: health.score,
                color: statusColor,
                trackColor: scheme.surfaceContainerHighest,
                duration: _animDuration,
                curve: _animCurve,
              ),
              const SizedBox(width: MaidKitSpace.lg),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.baseline,
                      textBaseline: TextBaseline.alphabetic,
                      children: [
                        AnimatedSwitcher(
                          duration: const Duration(milliseconds: 240),
                          layoutBuilder: (currentChild, previousChildren) =>
                              Stack(
                                alignment: Alignment.centerLeft,
                                children: [...previousChildren, ?currentChild],
                              ),
                          child: Text(
                            serverHealthStatusLabel(health.status),
                            key: ValueKey(health.status),
                            style: theme.textTheme.titleMedium?.copyWith(
                              color: statusColor,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        const SizedBox(width: MaidKitSpace.sm),
                        Text(
                          'maidCafeHealthOutOf'.tr(),
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: MaidKitSpace.xxs),
                    AnimatedSwitcher(
                      duration: const Duration(milliseconds: 240),
                      layoutBuilder: (currentChild, previousChildren) => Stack(
                        alignment: Alignment.centerLeft,
                        children: [...previousChildren, ?currentChild],
                      ),
                      child: Text(
                        issues.isEmpty
                            ? 'maidCafeHealthAllWithinThresholds'.tr()
                            : 'maidCafeHealthIssueCount'.tr(
                                args: ['${issues.length}'],
                              ),
                        key: ValueKey(issues.length),
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          if (report.checks.isNotEmpty) ...[
            const SizedBox(height: MaidKitSpace.lg),
            LayoutBuilder(
              builder: (context, constraints) {
                final columns = constraints.maxWidth >= 820
                    ? 3
                    : constraints.maxWidth >= 500
                    ? 2
                    : 1;
                const spacing = MaidKitSpace.sm;
                final tileWidth =
                    (constraints.maxWidth - spacing * (columns - 1)) / columns;
                return Wrap(
                  spacing: spacing,
                  runSpacing: spacing,
                  children: [
                    for (final check in report.checks)
                      SizedBox(
                        width: tileWidth,
                        child: _HealthCheckTile(
                          key: ValueKey('health-check-${check.name}'),
                          check: check,
                          label: [
                            _checkLabel(check.name),
                            if (check.detail.isNotEmpty) check.detail,
                          ].join(' · '),
                          duration: _animDuration,
                          curve: _animCurve,
                        ),
                      ),
                  ],
                );
              },
            ),
          ],
        ],
      ),
    );
  }

  /// The dimension's name in the reader's language. A dimension this build does
  /// not know — a daemon newer than the app — keeps its wire name instead of
  /// being dropped.
  String _checkLabel(String name) => switch (name) {
    'cpu' => 'maidCafeHealthCheckCpu'.tr(),
    'memory' => 'maidCafeHealthCheckMemory'.tr(),
    'swap' => 'maidCafeHealthCheckSwap'.tr(),
    'disk' => 'maidCafeHealthCheckDisk'.tr(),
    'load' => 'maidCafeHealthCheckLoad'.tr(),
    'process_memory' => 'maidCafeHealthCheckProcessMemory'.tr(),
    'webhooks' => 'maidCafeHealthCheckWebhooks'.tr(),
    _ => name,
  };
}

/// Circular 0..100 health gauge with smoothly animated sweep arc, color, and
/// rolling tabular score readout.
class _AnimatedScoreRing extends StatelessWidget {
  const _AnimatedScoreRing({
    required this.score,
    required this.color,
    required this.trackColor,
    required this.duration,
    required this.curve,
  });

  final int score;
  final Color color;
  final Color trackColor;
  final Duration duration;
  final Curve curve;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final clamped = score.clamp(0, 100).toDouble();
    return TweenAnimationBuilder<double>(
      tween: Tween<double>(begin: 0, end: clamped),
      duration: duration,
      curve: curve,
      builder: (context, animatedScore, _) {
        return TweenAnimationBuilder<Color?>(
          tween: ColorTween(end: color),
          duration: duration,
          curve: curve,
          builder: (context, animatedColor, _) {
            final resolvedColor = animatedColor ?? color;
            return SizedBox(
              width: 64,
              height: 64,
              child: CustomPaint(
                painter: _ScoreRingPainter(
                  fraction: animatedScore / 100.0,
                  color: resolvedColor,
                  trackColor: trackColor,
                ),
                child: Center(
                  child: Text(
                    '${animatedScore.round()}',
                    style: theme.textTheme.titleLarge?.copyWith(
                      color: resolvedColor,
                      fontWeight: FontWeight.w700,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ),
              ),
            );
          },
        );
      },
    );
  }
}

class _ScoreRingPainter extends CustomPainter {
  const _ScoreRingPainter({
    required this.fraction,
    required this.color,
    required this.trackColor,
  });

  final double fraction;
  final Color color;
  final Color trackColor;

  @override
  void paint(Canvas canvas, Size size) {
    const strokeWidth = 5.0;
    final center = Offset(size.width / 2, size.height / 2);
    final radius = (math.min(size.width, size.height) - strokeWidth) / 2;
    final rect = Rect.fromCircle(center: center, radius: radius);

    final trackPaint = Paint()
      ..color = trackColor
      ..style = PaintingStyle.stroke
      ..strokeWidth = strokeWidth;
    canvas.drawCircle(center, radius, trackPaint);

    final clamped = fraction.clamp(0.0, 1.0);
    if (clamped <= 0) return;

    final sweepPaint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = strokeWidth
      ..strokeCap = StrokeCap.round;
    canvas.drawArc(
      rect,
      -math.pi / 2,
      math.pi * 2 * clamped,
      false,
      sweepPaint,
    );
  }

  @override
  bool shouldRepaint(_ScoreRingPainter oldDelegate) =>
      oldDelegate.fraction != fraction ||
      oldDelegate.color != color ||
      oldDelegate.trackColor != trackColor;
}

/// Compact tonal tile for one scored health dimension, showing an animated
/// numeric reading and a threshold meter bar.
class _HealthCheckTile extends StatelessWidget {
  const _HealthCheckTile({
    super.key,
    required this.check,
    required this.label,
    required this.duration,
    required this.curve,
  });

  final MaidCafeHealthCheck check;
  final String label;
  final Duration duration;
  final Curve curve;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final skipped = check.skipped;
    final crossed = !skipped && check.status != MaidCafeHealthCheckStatus.ok;
    final statusColor = skipped
        ? scheme.onSurfaceVariant
        : _checkColor(check.status, scheme);
    final barColor = skipped
        ? scheme.outlineVariant
        : switch (check.status) {
            MaidCafeHealthCheckStatus.ok => scheme.primary,
            MaidCafeHealthCheckStatus.warning => scheme.tertiary,
            MaidCafeHealthCheckStatus.critical => scheme.error,
          };
    final note = skipped
        ? 'maidCafeHealthNotApplicable'.tr()
        : crossed
        ? 'maidCafeHealthThresholds'.tr(
            args: [
              formatMaidCafeHealthValue(check.unit, check.warn),
              formatMaidCafeHealthValue(check.unit, check.crit),
            ],
          )
        : null;

    final (fraction, warnFraction, critFraction) = _normalizedBarMetrics(check);

    return MaidKitTonalSurface(
      borderRadius: BorderRadius.circular(MaidKitRadius.md),
      padding: const EdgeInsets.symmetric(
        horizontal: MaidKitSpace.md,
        vertical: MaidKitSpace.sm + 2,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              AnimatedContainer(
                duration: duration,
                curve: curve,
                width: 6,
                height: 6,
                decoration: BoxDecoration(
                  color: statusColor,
                  shape: BoxShape.circle,
                ),
              ),
              const SizedBox(width: MaidKitSpace.sm),
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: skipped ? scheme.onSurfaceVariant : scheme.onSurface,
                  ),
                ),
              ),
              const SizedBox(width: MaidKitSpace.sm),
              if (skipped)
                Text(
                  '—',
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                )
              else
                TweenAnimationBuilder<double>(
                  tween: Tween<double>(begin: 0, end: check.value),
                  duration: duration,
                  curve: curve,
                  builder: (context, animatedValue, _) => Text(
                    formatMaidCafeHealthValue(check.unit, animatedValue),
                    style: theme.textTheme.labelMedium?.copyWith(
                      color: crossed ? statusColor : scheme.onSurface,
                      fontWeight: FontWeight.w600,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.sm),
          TweenAnimationBuilder<double>(
            tween: Tween<double>(begin: 0, end: skipped ? 0.0 : fraction),
            duration: duration,
            curve: curve,
            builder: (context, animatedFraction, _) =>
                TweenAnimationBuilder<Color?>(
                  tween: ColorTween(end: barColor),
                  duration: duration,
                  curve: curve,
                  builder: (context, animatedBarColor, _) => SizedBox(
                    height: 5,
                    child: CustomPaint(
                      painter: _HealthMeterPainter(
                        fraction: animatedFraction,
                        warnFraction: skipped ? null : warnFraction,
                        critFraction: skipped ? null : critFraction,
                        fillColor: animatedBarColor ?? barColor,
                        trackColor: scheme.surfaceContainerHighest.withValues(
                          alpha: skipped ? 0.45 : 0.9,
                        ),
                        tickColor: scheme.onSurfaceVariant.withValues(
                          alpha: 0.35,
                        ),
                      ),
                    ),
                  ),
                ),
          ),
          if (note != null) ...[
            const SizedBox(height: MaidKitSpace.xs),
            Text(
              note,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.labelSmall?.copyWith(
                color: crossed ? statusColor : scheme.onSurfaceVariant,
              ),
            ),
          ],
        ],
      ),
    );
  }

  /// Normalizes a check's reading and thresholds onto 0..1 for the meter bar.
  (double fraction, double? warn, double? crit) _normalizedBarMetrics(
    MaidCafeHealthCheck check,
  ) {
    if (check.skipped) return (0.0, null, null);
    final double scale;
    switch (check.unit) {
      case 'percent':
        scale = 100.0;
      case 'ratio':
        scale = 1.0;
      default:
        final peak = math.max(check.crit * 1.2, check.value * 1.1);
        scale = peak > 0 ? peak : 1.0;
    }
    final fraction = (check.value / scale).clamp(0.0, 1.0);
    final warn = check.warn > 0 ? (check.warn / scale).clamp(0.0, 1.0) : null;
    final crit = check.crit > 0 ? (check.crit / scale).clamp(0.0, 1.0) : null;
    return (fraction, warn, crit);
  }

  /// The color a scored dimension reads in. Unlike the headline band an `ok`
  /// dimension is deliberately quiet: only a dimension above its warning
  /// threshold is worth coloring across seven rows.
  Color _checkColor(MaidCafeHealthCheckStatus status, ColorScheme scheme) =>
      switch (status) {
        MaidCafeHealthCheckStatus.ok => scheme.onSurfaceVariant,
        MaidCafeHealthCheckStatus.warning => scheme.tertiary,
        MaidCafeHealthCheckStatus.critical => scheme.error,
      };
}

class _HealthMeterPainter extends CustomPainter {
  const _HealthMeterPainter({
    required this.fraction,
    required this.warnFraction,
    required this.critFraction,
    required this.fillColor,
    required this.trackColor,
    required this.tickColor,
  });

  final double fraction;
  final double? warnFraction;
  final double? critFraction;
  final Color fillColor;
  final Color trackColor;
  final Color tickColor;

  @override
  void paint(Canvas canvas, Size size) {
    final radius = Radius.circular(size.height / 2);
    final trackRect = RRect.fromRectAndRadius(Offset.zero & size, radius);
    canvas.drawRRect(trackRect, Paint()..color = trackColor);

    final clamped = fraction.clamp(0.0, 1.0);
    if (clamped > 0) {
      final fillWidth = math.max(size.height, size.width * clamped);
      final fillRect = RRect.fromRectAndRadius(
        Rect.fromLTWH(0, 0, math.min(size.width, fillWidth), size.height),
        radius,
      );
      canvas.drawRRect(fillRect, Paint()..color = fillColor);
    }

    final tickPaint = Paint()
      ..color = tickColor
      ..strokeWidth = 1.25;
    for (final marker in [warnFraction, critFraction]) {
      if (marker == null || marker <= 0.02 || marker >= 0.98) continue;
      final x = size.width * marker;
      canvas.drawLine(Offset(x, 0), Offset(x, size.height), tickPaint);
    }
  }

  @override
  bool shouldRepaint(_HealthMeterPainter oldDelegate) =>
      oldDelegate.fraction != fraction ||
      oldDelegate.warnFraction != warnFraction ||
      oldDelegate.critFraction != critFraction ||
      oldDelegate.fillColor != fillColor ||
      oldDelegate.trackColor != trackColor ||
      oldDelegate.tickColor != tickColor;
}
