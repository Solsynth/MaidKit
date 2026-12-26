import 'dart:async';
import 'dart:math' as math;

import 'package:fl_chart/fl_chart.dart';
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:easy_localization/easy_localization.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'activity_models.dart';
import 'server_providers.dart';
import 'maidcafe_stream.dart';
import 'maidcafe_session_registry.dart';
import 'tab_visibility.dart';

enum _ActivityMetricSource { ssh, maidCafe }

/// Live host performance graphs (btop-inspired) for a single connected server.
class ActivityTab extends ConsumerStatefulWidget {
  const ActivityTab({
    super.key,
    required this.server,
    required this.connected,
    required this.connectionError,
    required this.onConnect,
    required this.refreshInterval,
  });

  final Server server;
  final bool connected;
  final String? connectionError;
  final Future<void> Function() onConnect;
  final Duration refreshInterval;

  @override
  ConsumerState<ActivityTab> createState() => _ActivityTabState();
}

class _ActivityTabState extends ConsumerState<ActivityTab>
    with TabVisibilityAware<ActivityTab> {
  static const _historyLimit = 60;

  late final MaidCafeSessionRegistry _sessionRegistry;

  final List<ActivitySample> _history = [];
  ActivityCounters? _previous;
  Timer? _timer;
  var _loading = false;
  var _hasSample = false;
  MaidCafeStreamSession? _maidCafeStream;
  var _maidCafeHistoryLoaded = false;
  StreamSubscription<MaidCafeStreamEvent>? _metricSubscription;
  var _sseActive = false;
  var _sseAttempted = false;

  /// Last `metric` event timestamp and the daemon's announced cadence, used
  /// to detect a stream that stays connected but stops delivering data.
  DateTime _lastMetricEvent = DateTime.fromMillisecondsSinceEpoch(0);
  int _metricSseIntervalSeconds = 1;
  _ActivityMetricSource? _source;
  String? _error;

  @override
  void initState() {
    super.initState();
    _sessionRegistry = ref.read(maidCafeSessionRegistryProvider);
    _sessionRegistry.retain(widget.server);
    final metricsEnabled = ref.read(serverMetricsEnabledProvider);
    if (widget.connected && metricsEnabled) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _poll());
    }
    _startTimer();
    // Turning metrics back on re-arms polling immediately; turning them off
    // stops it and drops the charts, so no sample outlives the switch.
    ref.listenManual<bool>(serverMetricsEnabledProvider, (_, enabled) {
      if (!enabled) {
        _timer?.cancel();
        _timer = null;
        _closeMaidCafeSse();
        if (mounted) {
          setState(() {
            _history.clear();
            _previous = null;
            _hasSample = false;
            _source = null;
            _error = null;
          });
        }
        return;
      }
      _startTimer();
      if (widget.connected) _poll();
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    _closeMaidCafeSse();
    _sessionRegistry.release(widget.server);
    super.dispose();
  }

  @override
  void didUpdateWidget(ActivityTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    final serverChanged = oldWidget.server.id != widget.server.id;
    if (serverChanged) {
      _closeMaidCafeSse();
      _sessionRegistry.release(oldWidget.server);
      _sessionRegistry.retain(widget.server);
      _maidCafeStream = null;
      _sseAttempted = false;
      _maidCafeHistoryLoaded = false;
      _source = null;
    } else if (!widget.connected && oldWidget.connected) {
      _closeMaidCafeSse();
      _sessionRegistry.invalidate(widget.server);
      _maidCafeStream = null;
      _sseAttempted = false;
      _maidCafeHistoryLoaded = false;
      _source = null;
    }
    if (widget.connected && (!oldWidget.connected || serverChanged)) {
      _history.clear();
      _previous = null;
      _hasSample = false;
      _error = null;
      _poll();
    }
    if (oldWidget.refreshInterval != widget.refreshInterval) {
      _startTimer();
    }
  }

  void _startTimer() {
    _timer?.cancel();
    _timer = null;
    // The app-wide switch stops the timer outright: no probe runs while
    // metrics are off, and turning them back on re-arms polling at once.
    if (!ref.read(serverMetricsEnabledProvider)) return;
    _timer = Timer.periodic(widget.refreshInterval, (_) => _poll());
  }

  @override
  void onTabVisibilityChanged(bool visible) {
    // The chart was frozen while the tab was hidden; poll at once instead
    // of waiting out the whole interval.
    if (visible) _poll();
  }

  Future<void> _poll() async {
    if (!mounted ||
        !widget.connected ||
        _loading ||
        !tabVisible ||
        !ref.read(serverMetricsEnabledProvider)) {
      return;
    }
    try {
      if (_sseActive) {
        final silence = DateTime.now().difference(_lastMetricEvent);
        final timeoutSeconds = _metricSseIntervalSeconds * 3 >= 10
            ? _metricSseIntervalSeconds * 3
            : 10;
        if (silence > Duration(seconds: timeoutSeconds)) {
          // The stream stays connected (heartbeats) but stopped delivering
          // metrics — the daemon collector may be disabled or failing. Fall
          // back to HTTP polling instead of freezing the charts.
          _sseAttempted = true;
          _closeMaidCafeSse();
        } else {
          return; // Per-second data flows from the stream.
        }
      }
      // The daemon owns the readings whenever it answers: its stream costs
      // the host no exec, so SSH commands are the fallback route for a host
      // whose daemon is not there — not the other way round.
      ActivityCounters? counters;
      var source = _ActivityMetricSource.maidCafe;
      final maidCafe = await _ensureMaidCafeStream();
      if (maidCafe != null) {
        if (_metricSubscription == null && !_sseAttempted) {
          // One attempt per tick until it fails once; a failed stream is not
          // retried automatically (only manual refresh or a fresh session).
          _startMaidCafeSse(maidCafe);
        }
        if (_sseActive) return;
        try {
          if (!_maidCafeHistoryLoaded) {
            await _loadMaidCafeHistory(maidCafe);
          }
          counters =
              parseMaidCafeMetrics(await maidCafe.metrics()) ??
              (throw StateError('MaidCafe metrics response was empty.'));
        } catch (_) {
          _closeMaidCafeStream();
        }
      }
      if (counters == null) {
        source = _ActivityMetricSource.ssh;
        counters = await _collectSshCounters();
      }
      final sourceChanged = _source != null && _source != source;
      final sample = counters.toSample(
        previous: sourceChanged ? null : _previous,
      );
      _previous = counters;
      if (!mounted) return;
      setState(() {
        _source = source;
        _hasSample = true;
        _error = null;
        if (sourceChanged) _history.clear();
        _history.add(sample);
        while (_history.length > _historyLimit) {
          _history.removeAt(0);
        }
      });
    } catch (error) {
      if (mounted && !_hasSample) {
        setState(() => _error = error.toString());
      }
    } finally {
      _loading = false;
    }
  }

  /// Opens the `metric` SSE subscription once the session is established.
  ///
  /// Failures are swallowed here: the caller falls back to HTTP polling and
  /// retries on a later tick.
  void _startMaidCafeSse(MaidCafeStreamSession session) {
    try {
      final events = session.openStream(
        events: const {MaidCafeStreamEventType.metric},
      );
      final subscription = events.listen(
        _onMaidCafeMetricEvent,
        onError: (Object error, StackTrace stackTrace) {
          _handleMaidCafeSseFailure();
        },
        onDone: _handleMaidCafeSseFailure,
      );
      _metricSubscription = subscription;
    } catch (_) {
      _handleMaidCafeSseFailure();
    }
  }

  void _onMaidCafeMetricEvent(MaidCafeStreamEvent event) {
    if (!mounted) return;
    if (event.type == MaidCafeStreamEventType.hello) {
      _sseActive = true;
      _lastMetricEvent = DateTime.now();
      final intervals = event.data['intervals'];
      if (intervals is Map) {
        final seconds = intervals['metric'];
        if (seconds is num && seconds > 0) {
          _metricSseIntervalSeconds = seconds.toInt();
        }
      }
      final session = _maidCafeStream;
      if (!_maidCafeHistoryLoaded && session != null) {
        unawaited(_loadMaidCafeHistory(session));
      }
      return;
    }
    if (event.type != MaidCafeStreamEventType.metric) return;
    _lastMetricEvent = DateTime.now();
    final counters = parseMaidCafeMetrics(event.data);
    if (counters == null) return;
    _sseActive = true;
    final sourceChanged =
        _source != null && _source != _ActivityMetricSource.maidCafe;
    final sample = counters.toSample(
      previous: sourceChanged ? null : _previous,
    );
    _previous = counters;
    setState(() {
      _source = _ActivityMetricSource.maidCafe;
      _hasSample = true;
      _error = null;
      if (sourceChanged) _history.clear();
      _history.add(sample);
      while (_history.length > _historyLimit) {
        _history.removeAt(0);
      }
    });
  }

  void _handleMaidCafeSseFailure() {
    _sseAttempted = true;
    _closeMaidCafeSse();
    // A later reconnect back-fills the history gap.
    _maidCafeHistoryLoaded = false;
  }

  /// Manual refresh: re-arm the MaidCafe stream path and poll. Automatic
  /// ticks never re-attempt a stream that already failed once.
  void _refreshNow() {
    if (!_sseActive) {
      _sseAttempted = false;
      _maidCafeStream = null;
      _sessionRegistry.invalidate(widget.server);
    }
    unawaited(_poll());
  }

  void _closeMaidCafeSse() {
    final subscription = _metricSubscription;
    _metricSubscription = null;
    _sseActive = false;
    if (subscription != null) {
      unawaited(subscription.cancel());
    }
  }

  Future<void> _loadMaidCafeHistory(MaidCafeStreamSession stream) async {
    if (_maidCafeHistoryLoaded) return;
    _maidCafeHistoryLoaded = true;
    try {
      final history = await stream.metricsHistory(limit: _historyLimit);
      for (final raw in history) {
        final counters = parseMaidCafeMetrics(raw);
        if (counters == null) continue;
        final sample = counters.toSample(previous: _previous);
        _previous = counters;
        _history.add(sample);
      }
      while (_history.length > _historyLimit) {
        _history.removeAt(0);
      }
      if (mounted) setState(() {});
    } catch (_) {
      // Older MaidCafe daemons may not expose history yet; live metrics still work.
    }
  }

  Future<ActivityCounters> _collectSshCounters() => ref
      .read(connectionManagerProvider)
      .collectActivityCounters(widget.server.id);

  Future<MaidCafeStreamSession?> _ensureMaidCafeStream() async {
    final cached = _maidCafeStream;
    if (cached != null && !cached.isClosed) return cached;
    _maidCafeStream = null;
    final session = await _sessionRegistry.sessionFor(widget.server);
    if (session != null) {
      _maidCafeStream = session;
      if (!identical(session, cached)) {
        // A fresh session (reconnect or daemon restart) warrants a new
        // stream attempt.
        _sseAttempted = false;
      }
    }
    return session;
  }

  void _closeMaidCafeStream() {
    _maidCafeStream = null;
    _sessionRegistry.invalidate(widget.server);
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.connected) {
      return MaidKitEmptyState(
        icon: Symbols.link_off,
        title: widget.connectionError ?? 'activityConnectToStream'.tr(),
        action: FilledButton.tonalIcon(
          onPressed: widget.onConnect,
          icon: const Icon(Symbols.link, size: 18),
          label: Text('detailConnectForMetrics'.tr()),
        ),
      );
    }
    if (!ref.watch(serverMetricsEnabledProvider)) {
      return MaidKitEmptyState(
        icon: Symbols.visibility_off,
        title: 'serversMetricsDisabled'.tr(),
      );
    }
    if (_error != null && _history.isEmpty) {
      return MaidKitEmptyState(
        icon: Symbols.error_outline,
        iconColor: Theme.of(context).colorScheme.error.withValues(alpha: 0.7),
        title: 'activityError'.tr(args: [_error!]),
        action: FilledButton.tonalIcon(
          onPressed: _poll,
          icon: const Icon(Symbols.refresh, size: 18),
          label: Text('commonRetry'.tr()),
        ),
      );
    }
    if (_history.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }

    final latest = _history.last;
    final scheme = Theme.of(context).colorScheme;
    final theme = Theme.of(context);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 10, 8, 10),
          child: Row(
            children: [
              if (_source != null) _SourceBadge(source: _source!),
              if (latest.uptime != null) ...[
                const SizedBox(width: 8),
                Text(
                  'activityUptime'.tr(args: [_formatUptime(latest.uptime!)]),
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
              const Spacer(),
              IconButton(
                tooltip: 'activityRefreshNow'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: _refreshNow,
                icon: const Icon(Symbols.refresh, size: 18),
              ),
            ],
          ),
        ),
        const SizedBox(height: MaidKitSpace.xs),
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(12, 12, 12, 16),
            children: [
              _ChartCard(
                title: 'detailCpu'.tr(),
                subtitle: _cpuSubtitle(latest),
                color: scheme.primary,
                child: _PercentLineChart(
                  history: _history,
                  color: scheme.primary,
                  valueOf: (s) => s.cpuPercent ?? s.loadPercent,
                  maxY: 100,
                ),
              ),
              const SizedBox(height: 8),
              _ChartCard(
                title: 'detailMemory'.tr(),
                subtitle: _memSubtitle(latest),
                color: scheme.tertiary,
                footer: _hasSwap(latest) ? _SwapFooter(sample: latest) : null,
                child: _PercentLineChart(
                  history: _history,
                  color: scheme.tertiary,
                  valueOf: (s) => s.memoryPercent,
                  maxY: 100,
                ),
              ),
              const SizedBox(height: 8),
              // Disk is capacity, not a rate, so it is a gauge in the rail
              // rather than a fourth empty plot.
              _ChartCard(
                title: 'activityNetwork'.tr(),
                // Cool teal for RX vs warm amber for TX — primary/secondary
                // from the seed are too close in hue to read as separate
                // series.
                color: _netRxColor(scheme),
                subtitleWidget: _NetSubtitle(
                  sample: latest,
                  rxColor: _netRxColor(scheme),
                  txColor: _netTxColor(scheme),
                ),
                child: _NetworkLineChart(
                  history: _history,
                  rxColor: _netRxColor(scheme),
                  txColor: _netTxColor(scheme),
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }

  bool _hasSwap(ActivitySample s) =>
      s.swapTotalKb != null && s.swapTotalKb! > 0;

  /// One line per chart header: the current reading, the same figure the
  /// plot's last point carries, plus the context the plot cannot show.
  String _cpuSubtitle(ActivitySample s) => [
    if (s.cpuPercent != null) '${s.cpuPercent!.toStringAsFixed(1)}%',
    if (s.load1 != null) 'load ${s.load1!.toStringAsFixed(2)}',
    if (s.cpuCount != null) 'detailCpuCount'.tr(args: ['${s.cpuCount}']),
  ].join(' · ');

  String _memSubtitle(ActivitySample s) {
    if (s.memoryUsedKb == null || s.memoryTotalKb == null) return '—';
    return '${_formatKb(s.memoryUsedKb!)} / ${_formatKb(s.memoryTotalKb!)}'
        '${s.memoryPercent == null ? '' : ' · ${s.memoryPercent!.toStringAsFixed(0)}%'}';
  }
}

/// The transport the numbers came from, as a chip rather than a banner: one
/// label next to the uptime says the same thing without a ribbon strip.
class _SourceBadge extends StatelessWidget {
  const _SourceBadge({required this.source});

  final _ActivityMetricSource source;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final maidCafe = source == _ActivityMetricSource.maidCafe;
    final color = maidCafe ? scheme.primary : scheme.onSurfaceVariant;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.10),
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              maidCafe ? Symbols.local_cafe : Symbols.terminal,
              size: 14,
              color: color,
            ),
            const SizedBox(width: 6),
            Text(
              (maidCafe
                      ? 'activityDataSourceMaidCafeShort'
                      : 'activityDataSourceSshShort')
                  .tr(),
              style: theme.textTheme.labelSmall?.copyWith(color: color),
            ),
          ],
        ),
      ),
    );
  }
}

/// Download (RX) — cool teal, distinct from warm TX.
Color _netRxColor(ColorScheme scheme) => scheme.brightness == Brightness.dark
    ? const Color(0xFF2DD4BF)
    : const Color(0xFF0F766E);

/// Upload (TX) — warm amber, high hue contrast against RX teal.
Color _netTxColor(ColorScheme scheme) => scheme.brightness == Brightness.dark
    ? const Color(0xFFFBBF24)
    : const Color(0xFFD97706);

class _NetSubtitle extends StatelessWidget {
  const _NetSubtitle({
    required this.sample,
    required this.rxColor,
    required this.txColor,
  });

  final ActivitySample sample;
  final Color rxColor;
  final Color txColor;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final muted = theme.colorScheme.onSurfaceVariant;
    if (sample.netRxBps == null && sample.netTxBps == null) {
      return Text(
        'activityWaitingForRateSample'.tr(),
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        textAlign: TextAlign.end,
        style: theme.textTheme.labelSmall?.copyWith(color: muted),
      );
    }
    final base = theme.textTheme.labelSmall;
    return Text.rich(
      TextSpan(
        style: base?.copyWith(color: muted),
        children: [
          TextSpan(
            text: '↓ ${_formatBps(sample.netRxBps)}',
            style: TextStyle(color: rxColor, fontWeight: FontWeight.w600),
          ),
          const TextSpan(text: '  '),
          TextSpan(
            text: '↑ ${_formatBps(sample.netTxBps)}',
            style: TextStyle(color: txColor, fontWeight: FontWeight.w600),
          ),
        ],
      ),
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
      textAlign: TextAlign.end,
    );
  }
}

class _ChartCard extends StatelessWidget {
  const _ChartCard({
    required this.title,
    required this.color,
    required this.child,
    this.subtitle,
    this.subtitleWidget,
    this.footer,
  }) : assert(
         subtitle != null || subtitleWidget != null,
         'Provide subtitle or subtitleWidget',
       );

  final String title;
  final String? subtitle;
  final Widget? subtitleWidget;
  final Color color;
  final Widget child;
  final Widget? footer;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final trailing =
        subtitleWidget ??
        Text(
          subtitle!,
          textAlign: TextAlign.end,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: theme.textTheme.labelSmall?.copyWith(
            color: scheme.onSurfaceVariant,
          ),
        );
    return DecoratedBox(
      decoration: BoxDecoration(
        color: theme.cardTheme.color ?? scheme.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 8),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Container(
                  width: 8,
                  height: 8,
                  decoration: BoxDecoration(
                    color: color,
                    shape: BoxShape.circle,
                  ),
                ),
                const SizedBox(width: 8),
                Text(title, style: theme.textTheme.titleSmall),
                const Spacer(),
                Flexible(child: trailing),
              ],
            ),
            const SizedBox(height: 6),
            SizedBox(height: 120, child: child),
            if (footer != null) ...[const SizedBox(height: 8), footer!],
          ],
        ),
      ),
    );
  }
}

/// Swap belongs with memory, not root disk.
class _SwapFooter extends StatelessWidget {
  const _SwapFooter({required this.sample});

  final ActivitySample sample;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final progress = ((sample.swapPercent ?? 0) / 100).clamp(0.0, 1.0);
    final used = sample.swapUsedKb;
    final total = sample.swapTotalKb;
    final label = used == null || total == null
        ? 'detailSwap'.tr(args: ['—', '—'])
        : 'detailSwap'.tr(args: [_formatKb(used), _formatKb(total)]);
    final percent = sample.swapPercent == null
        ? ''
        : ' · ${sample.swapPercent!.toStringAsFixed(0)}%';

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                '$label$percent',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 4),
        ClipRRect(
          borderRadius: BorderRadius.circular(2),
          child: LinearProgressIndicator(
            value: progress,
            minHeight: 4,
            backgroundColor: scheme.surfaceContainerHighest,
            color: scheme.tertiary.withValues(alpha: 0.85),
          ),
        ),
      ],
    );
  }
}

class _PercentLineChart extends StatelessWidget {
  const _PercentLineChart({
    required this.history,
    required this.color,
    required this.valueOf,
    required this.maxY,
  });

  final List<ActivitySample> history;
  final Color color;
  final double? Function(ActivitySample) valueOf;
  final double maxY;

  @override
  Widget build(BuildContext context) {
    final spots = <FlSpot>[];
    for (var i = 0; i < history.length; i++) {
      final value = valueOf(history[i]);
      if (value == null) continue;
      spots.add(FlSpot(i.toDouble(), value.clamp(0, maxY)));
    }
    if (spots.isEmpty) {
      return Center(
        child: Text(
          'activityCollectingSamples'.tr(),
          style: Theme.of(context).textTheme.bodySmall
              ?.copyWith(color: Theme.of(context).colorScheme.onSurfaceVariant),
        ),
      );
    }
    final scheme = Theme.of(context).colorScheme;
    return LineChart(
      LineChartData(
        minX: 0,
        maxX: math.max(history.length - 1, 1).toDouble(),
        minY: 0,
        maxY: maxY,
        gridData: FlGridData(
          show: true,
          drawVerticalLine: false,
          horizontalInterval: maxY / 4,
          getDrawingHorizontalLine: (value) => FlLine(
            color: scheme.outlineVariant.withValues(alpha: 0.5),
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
              reservedSize: 36,
              interval: maxY / 2,
              getTitlesWidget: (value, meta) => Text(
                '${value.toInt()}%',
                style: Theme.of(context).textTheme.labelSmall
                    ?.copyWith(color: scheme.onSurfaceVariant, fontSize: 10),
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
              vertical: 6,
            ),
            getTooltipItems: (touched) => touched
                .map(
                  (spot) => LineTooltipItem(
                    '${spot.y.toStringAsFixed(1)}%',
                    TextStyle(
                      color: scheme.onInverseSurface,
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                )
                .toList(),
          ),
        ),
        lineBarsData: [
          LineChartBarData(
            spots: spots,
            isCurved: true,
            curveSmoothness: 0.2,
            color: color,
            barWidth: 2,
            isStrokeCapRound: true,
            dotData: const FlDotData(show: false),
            belowBarData: BarAreaData(
              show: true,
              color: color.withValues(alpha: 0.12),
            ),
          ),
        ],
      ),
      duration: const Duration(milliseconds: 360),
      curve: Curves.easeOutCubic,
    );
  }
}

class _NetworkLineChart extends StatelessWidget {
  const _NetworkLineChart({
    required this.history,
    required this.rxColor,
    required this.txColor,
  });

  final List<ActivitySample> history;
  final Color rxColor;
  final Color txColor;

  @override
  Widget build(BuildContext context) {
    final rxSpots = <FlSpot>[];
    final txSpots = <FlSpot>[];
    var maxRate = 1.0;
    for (var i = 0; i < history.length; i++) {
      final sample = history[i];
      if (sample.netRxBps != null) {
        final kbps = sample.netRxBps! / 1024;
        rxSpots.add(FlSpot(i.toDouble(), kbps));
        maxRate = math.max(maxRate, kbps);
      }
      if (sample.netTxBps != null) {
        final kbps = sample.netTxBps! / 1024;
        txSpots.add(FlSpot(i.toDouble(), kbps));
        maxRate = math.max(maxRate, kbps);
      }
    }
    if (rxSpots.isEmpty && txSpots.isEmpty) {
      return Center(
        child: Text(
          'activityCollectingNetworkRates'.tr(),
          style: Theme.of(context).textTheme.bodySmall
              ?.copyWith(color: Theme.of(context).colorScheme.onSurfaceVariant),
        ),
      );
    }
    final scheme = Theme.of(context).colorScheme;
    final maxY = maxRate * 1.15;
    return LineChart(
      LineChartData(
        minX: 0,
        maxX: math.max(history.length - 1, 1).toDouble(),
        minY: 0,
        maxY: maxY,
        gridData: FlGridData(
          show: true,
          drawVerticalLine: false,
          getDrawingHorizontalLine: (value) => FlLine(
            color: scheme.outlineVariant.withValues(alpha: 0.5),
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
              reservedSize: 44,
              getTitlesWidget: (value, meta) {
                if (value == meta.max || value == meta.min) {
                  return const SizedBox.shrink();
                }
                return Text(
                  _shortRate(value * 1024),
                  style: Theme.of(context).textTheme.labelSmall
                      ?.copyWith(color: scheme.onSurfaceVariant, fontSize: 10),
                );
              },
            ),
          ),
        ),
        borderData: FlBorderData(show: false),
        lineTouchData: LineTouchData(
          touchTooltipData: LineTouchTooltipData(
            getTooltipColor: (_) => scheme.inverseSurface,
            maxContentWidth: 160,
            tooltipPadding: const EdgeInsets.symmetric(
              horizontal: 10,
              vertical: 6,
            ),
            fitInsideHorizontally: true,
            getTooltipItems: (touchedSpots) {
              return touchedSpots.map((spot) {
                final isTx = spot.bar.color == txColor;
                // Chart y is KiB/s; convert back to B/s for shared formatter.
                final bps = spot.y * 1024;
                final prefix = isTx ? '↑' : '↓';
                final seriesColor = isTx ? txColor : rxColor;
                return LineTooltipItem(
                  '$prefix ${_formatBps(bps)}',
                  TextStyle(
                    color: seriesColor,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                );
              }).toList();
            },
          ),
        ),
        lineBarsData: [
          if (rxSpots.isNotEmpty)
            LineChartBarData(
              spots: rxSpots,
              isCurved: true,
              curveSmoothness: 0.2,
              color: rxColor,
              barWidth: 2,
              dotData: const FlDotData(show: false),
              belowBarData: BarAreaData(
                show: true,
                color: rxColor.withValues(alpha: 0.08),
              ),
            ),
          if (txSpots.isNotEmpty)
            LineChartBarData(
              spots: txSpots,
              isCurved: true,
              curveSmoothness: 0.2,
              color: txColor,
              barWidth: 2,
              dotData: const FlDotData(show: false),
            ),
        ],
      ),
      duration: const Duration(milliseconds: 360),
      curve: Curves.easeOutCubic,
    );
  }

  String _shortRate(double bps) {
    if (bps < 1024) return '${bps.toStringAsFixed(0)}B';
    if (bps < 1024 * 1024) return '${(bps / 1024).toStringAsFixed(0)}K';
    return '${(bps / (1024 * 1024)).toStringAsFixed(1)}M';
  }
}

String _formatKb(int value) {
  const kbPerGb = 1024 * 1024;
  return value >= kbPerGb
      ? '${(value / kbPerGb).toStringAsFixed(1)} GB'
      : '${(value / 1024).toStringAsFixed(0)} MB';
}

String _formatBps(double? bps) {
  if (bps == null) return '—';
  if (bps < 1024) return '${bps.toStringAsFixed(0)} B/s';
  if (bps < 1024 * 1024) return '${(bps / 1024).toStringAsFixed(1)} KB/s';
  if (bps < 1024 * 1024 * 1024) {
    return '${(bps / (1024 * 1024)).toStringAsFixed(1)} MB/s';
  }
  return '${(bps / (1024 * 1024 * 1024)).toStringAsFixed(2)} GB/s';
}

String _formatUptime(Duration uptime) {
  if (uptime.inSeconds == 0) return '—';
  final days = uptime.inDays;
  final hours = uptime.inHours.remainder(24);
  final minutes = uptime.inMinutes.remainder(60);
  if (days > 0) return '${days}d ${hours}h';
  if (hours > 0) return '${hours}h ${minutes}m';
  return '${minutes}m';
}
