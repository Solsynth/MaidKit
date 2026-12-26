import 'dart:async';
import 'dart:math' as math;

import 'package:easy_localization/easy_localization.dart';
import 'package:fl_chart/fl_chart.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/island_section.dart';
import 'package:maid_kit/theme.dart';

import 'activity_models.dart';
import 'maidcafe_stream.dart';

/// Animated recent host metrics trend chart read from
/// `GET /api/v1/metrics/history`.
///
/// Renders CPU, memory and normalized 1-minute load as toggleable series with
/// animated latest readings and smooth chart transitions on refresh. Hides
/// itself quietly when a daemon predates the history endpoint or has no
/// samples yet.
class MaidCafeMetricsHistorySection extends StatefulWidget {
  const MaidCafeMetricsHistorySection({
    super.key,
    required this.session,
    this.refreshTrigger = 0,
  });

  final MaidCafeStreamSession session;
  final int refreshTrigger;

  @override
  State<MaidCafeMetricsHistorySection> createState() =>
      _MaidCafeMetricsHistorySectionState();
}

class _MaidCafeMetricsHistorySectionState
    extends State<MaidCafeMetricsHistorySection> {
  static const _chartAnimDuration = Duration(milliseconds: 450);
  static const _chartAnimCurve = Curves.easeOutCubic;
  static const _historyLimit = 40;

  List<ActivitySample> _samples = const [];
  var _loading = true;
  var _hasLoaded = false;
  var _showCpu = true;
  var _showMemory = true;
  var _showLoad = true;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void didUpdateWidget(MaidCafeMetricsHistorySection oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.session != widget.session) {
      _samples = const [];
      _hasLoaded = false;
      unawaited(_load());
    } else if (oldWidget.refreshTrigger != widget.refreshTrigger) {
      unawaited(_load());
    }
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final rawList = await widget.session.metricsHistory(limit: _historyLimit);
      ActivityCounters? previous;
      final parsed = <ActivitySample>[];
      for (final raw in rawList) {
        final counters = parseMaidCafeMetrics(raw);
        if (counters == null) continue;
        parsed.add(counters.toSample(previous: previous));
        previous = counters;
      }
      if (!mounted) return;
      setState(() {
        _samples = List.unmodifiable(parsed);
        _loading = false;
        _hasLoaded = true;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _hasLoaded = true;
      });
    }
  }

  void _toggleSeries(bool current, ValueChanged<bool> setter) {
    final activeCount =
        (_showCpu ? 1 : 0) + (_showMemory ? 1 : 0) + (_showLoad ? 1 : 0);
    // Keep at least one series visible so the chart is never left blank.
    if (current && activeCount <= 1) return;
    setState(() => setter(!current));
  }

  @override
  Widget build(BuildContext context) {
    if (!_hasLoaded || _samples.isEmpty) {
      return const SizedBox.shrink();
    }
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final latest = _samples.last;

    final cpuSpots = <FlSpot>[];
    final memSpots = <FlSpot>[];
    final loadSpots = <FlSpot>[];
    for (var i = 0; i < _samples.length; i++) {
      final sample = _samples[i];
      final x = i.toDouble();
      if (sample.cpuPercent != null) {
        cpuSpots.add(FlSpot(x, sample.cpuPercent!.clamp(0.0, 100.0)));
      }
      if (sample.memoryPercent != null) {
        memSpots.add(FlSpot(x, sample.memoryPercent!.clamp(0.0, 100.0)));
      }
      if (sample.load1 != null) {
        final cores = (sample.cpuCount ?? 1).clamp(1, 1024);
        final loadPercent = (sample.load1! / cores * 100).clamp(0.0, 100.0);
        loadSpots.add(FlSpot(x, loadPercent));
      }
    }

    final series = <_ChartSeries>[
      if (_showCpu && cpuSpots.isNotEmpty)
        _ChartSeries(
          label: 'maidCafeHealthCheckCpu'.tr(),
          color: scheme.primary,
          spots: cpuSpots,
          valueLabel: (s) => s.cpuPercent == null
              ? '—'
              : '${s.cpuPercent!.toStringAsFixed(1)}%',
        ),
      if (_showMemory && memSpots.isNotEmpty)
        _ChartSeries(
          label: 'maidCafeHealthCheckMemory'.tr(),
          color: scheme.tertiary,
          spots: memSpots,
          valueLabel: (s) => s.memoryPercent == null
              ? '—'
              : '${s.memoryPercent!.toStringAsFixed(1)}%',
        ),
      if (_showLoad && loadSpots.isNotEmpty)
        _ChartSeries(
          label: 'maidCafeHealthCheckLoad'.tr(),
          color: scheme.secondary,
          spots: loadSpots,
          valueLabel: (s) =>
              s.load1 == null ? '—' : s.load1!.toStringAsFixed(2),
        ),
    ];

    if (series.isEmpty) return const SizedBox.shrink();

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
                    'detailActivity'.tr(),
                    style: theme.textTheme.titleSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
                IconButton(
                  tooltip: 'commonRefresh'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: _loading ? null : _load,
                  icon: _loading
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
            const SizedBox(height: MaidKitSpace.xs),
            Padding(
              padding: const EdgeInsets.only(right: MaidKitSpace.sm),
              child: Wrap(
                spacing: MaidKitSpace.sm,
                runSpacing: MaidKitSpace.xs,
                children: [
                  if (cpuSpots.isNotEmpty)
                    _MetricTogglePill(
                      label: 'maidCafeHealthCheckCpu'.tr(),
                      value: latest.cpuPercent,
                      formatter: (v) => '${v.toStringAsFixed(1)}%',
                      color: scheme.primary,
                      selected: _showCpu,
                      onTap: () => _toggleSeries(_showCpu, (v) => _showCpu = v),
                    ),
                  if (memSpots.isNotEmpty)
                    _MetricTogglePill(
                      label: 'maidCafeHealthCheckMemory'.tr(),
                      value: latest.memoryPercent,
                      formatter: (v) => '${v.toStringAsFixed(1)}%',
                      color: scheme.tertiary,
                      selected: _showMemory,
                      onTap: () =>
                          _toggleSeries(_showMemory, (v) => _showMemory = v),
                    ),
                  if (loadSpots.isNotEmpty)
                    _MetricTogglePill(
                      label: 'maidCafeHealthCheckLoad'.tr(),
                      value: latest.load1,
                      formatter: (v) => v.toStringAsFixed(2),
                      color: scheme.secondary,
                      selected: _showLoad,
                      onTap: () =>
                          _toggleSeries(_showLoad, (v) => _showLoad = v),
                    ),
                ],
              ),
            ),
            const SizedBox(height: MaidKitSpace.md),
            Padding(
              padding: const EdgeInsets.only(right: MaidKitSpace.sm),
              child: SizedBox(
                height: 152,
                child: LineChart(
                  LineChartData(
                    minX: 0,
                    maxX: math.max(_samples.length - 1, 1).toDouble(),
                    minY: 0,
                    maxY: 100,
                    gridData: FlGridData(
                      show: true,
                      drawVerticalLine: false,
                      horizontalInterval: 25,
                      getDrawingHorizontalLine: (_) => FlLine(
                        color: scheme.outlineVariant.withValues(alpha: 0.45),
                        strokeWidth: 1,
                      ),
                    ),
                    titlesData: FlTitlesData(
                      topTitles: const AxisTitles(
                        sideTitles: SideTitles(showTitles: false),
                      ),
                      rightTitles: const AxisTitles(
                        sideTitles: SideTitles(showTitles: false),
                      ),
                      bottomTitles: const AxisTitles(
                        sideTitles: SideTitles(showTitles: false),
                      ),
                      leftTitles: AxisTitles(
                        sideTitles: SideTitles(
                          showTitles: true,
                          reservedSize: 34,
                          interval: 50,
                          getTitlesWidget: (value, meta) => Text(
                            '${value.toInt()}%',
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                              fontSize: 10,
                              fontFeatures: const [
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                        ),
                      ),
                    ),
                    borderData: FlBorderData(show: false),
                    lineTouchData: LineTouchData(
                      touchTooltipData: LineTouchTooltipData(
                        getTooltipColor: (_) => scheme.inverseSurface,
                        tooltipPadding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 8,
                        ),
                        fitInsideHorizontally: true,
                        fitInsideVertically: true,
                        getTooltipItems: (touchedSpots) {
                          if (touchedSpots.isEmpty) return const [];
                          final firstIndex = touchedSpots.first.spotIndex
                              .clamp(0, _samples.length - 1)
                              .toInt();
                          final sampledAt = DateFormat('HH:mm:ss')
                              .format(_samples[firstIndex].at.toLocal());
                          final items = <LineTooltipItem?>[];
                          for (var i = 0; i < touchedSpots.length; i++) {
                            final spot = touchedSpots[i];
                            if (spot.barIndex < 0 ||
                                spot.barIndex >= series.length) {
                              items.add(null);
                              continue;
                            }
                            final sampleIndex = spot.spotIndex
                                .clamp(0, _samples.length - 1)
                                .toInt();
                            final metric = series[spot.barIndex];
                            final prefix = i == 0 ? '$sampledAt\n' : '';
                            items.add(
                              LineTooltipItem(
                                '$prefix${metric.label}: '
                                '${metric.valueLabel(_samples[sampleIndex])}',
                                TextStyle(
                                  color: scheme.onInverseSurface,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                  height: 1.35,
                                  fontFeatures: const [
                                    FontFeature.tabularFigures(),
                                  ],
                                ),
                              ),
                            );
                          }
                          return items;
                        },
                      ),
                    ),
                    lineBarsData: [
                      for (final item in series)
                        LineChartBarData(
                          spots: item.spots,
                          isCurved: true,
                          curveSmoothness: 0.22,
                          color: item.color,
                          barWidth: 2,
                          isStrokeCapRound: true,
                          dotData: FlDotData(
                            show: _samples.length == 1,
                            getDotPainter: (spot, percent, bar, index) =>
                                FlDotCirclePainter(
                                  radius: 2.5,
                                  color: item.color,
                                  strokeWidth: 0,
                                ),
                          ),
                          belowBarData: BarAreaData(
                            show: item == series.first,
                            color: item.color.withValues(alpha: 0.1),
                          ),
                        ),
                    ],
                  ),
                  duration: _chartAnimDuration,
                  curve: _chartAnimCurve,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ChartSeries {
  const _ChartSeries({
    required this.label,
    required this.color,
    required this.spots,
    required this.valueLabel,
  });

  final String label;
  final Color color;
  final List<FlSpot> spots;
  final String Function(ActivitySample) valueLabel;
}

class _MetricTogglePill extends StatelessWidget {
  const _MetricTogglePill({
    required this.label,
    required this.value,
    required this.formatter,
    required this.color,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final double? value;
  final String Function(double) formatter;
  final Color color;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bg = selected
        ? color.withValues(alpha: 0.14)
        : scheme.surfaceContainerHigh.withValues(alpha: 0.5);
    return AnimatedOpacity(
      duration: const Duration(milliseconds: 180),
      opacity: selected ? 1.0 : 0.55,
      child: Material(
        color: bg,
        borderRadius: BorderRadius.circular(MaidKitRadius.chip),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: MaidKitSpace.sm + 2,
              vertical: MaidKitSpace.xs + 1,
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Container(
                  width: 7,
                  height: 7,
                  decoration: BoxDecoration(
                    color: color,
                    shape: BoxShape.circle,
                  ),
                ),
                const SizedBox(width: MaidKitSpace.xs + 2),
                Text(
                  label,
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                if (value != null) ...[
                  const SizedBox(width: MaidKitSpace.xs + 2),
                  TweenAnimationBuilder<double>(
                    tween: Tween<double>(begin: 0, end: value!),
                    duration: const Duration(milliseconds: 380),
                    curve: Curves.easeOutCubic,
                    builder: (context, animated, _) => Text(
                      formatter(animated),
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: scheme.onSurface,
                        fontWeight: FontWeight.w600,
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
