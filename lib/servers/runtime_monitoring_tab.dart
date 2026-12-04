import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/theme.dart';
import 'maidcafe_service.dart';
import 'maidcafe_stream.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'tab_visibility.dart';

/// Runtimes tab on the server detail page: per-runtime cards (configured
/// daemon runtime list) with process summaries and Java JVM/GC detail, plus
/// the daemon-side watched-process section with usage history. Runtime cards
/// and individual processes can be pinned to the dashboard; toggles, pins
/// and the detected-only filter persist. Watched processes and history
/// require the MaidCafe daemon.
class RuntimeMonitoringTab extends ConsumerStatefulWidget {
  const RuntimeMonitoringTab({
    super.key,
    required this.server,
    required this.connected,
    this.connectionError,
    required this.onConnect,
    required this.snapshot,
    required this.onRefresh,
    this.dataSource,
  });

  final Server server;
  final bool connected;
  final String? connectionError;
  final Future<void> Function() onConnect;
  final AsyncValue<RuntimeSnapshot> snapshot;
  final Future<void> Function() onRefresh;

  /// Which channel produced [snapshot]; null until first data arrives.
  final RuntimeDataSource? dataSource;

  @override
  ConsumerState<RuntimeMonitoringTab> createState() =>
      _RuntimeMonitoringTabState();
}

class _RuntimeMonitoringTabState extends ConsumerState<RuntimeMonitoringTab> {
  Future<void> _setRuntimeEnabled(RuntimeKind kind, bool enabled) {
    return ref
        .read(serverRepositoryProvider)
        .setRuntimeEnabled(widget.server.id, kind, enabled);
  }

  Future<void> _setPinned(String name, bool pinned) {
    return ref
        .read(serverRepositoryProvider)
        .setRuntimePinned(widget.server.id, name, pinned);
  }

  Future<MaidCafeStreamSession?> _daemonSession() {
    final registry = ref.read(maidCafeSessionRegistryProvider);
    return registry.sessionFor(widget.server);
  }

  Future<List<ProcessHistorySample>> _fetchHistory(String name) async {
    final session = await _daemonSession();
    if (session == null) return const [];
    final json = await session.processHistory(name);
    return parseMaidCafeProcessHistory(json).samples;
  }

  Future<void> _addWatchedProcess() async {
    final controller = TextEditingController();
    final name = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('runtimeAddWatched'.tr()),
        content: TextField(
          controller: controller,
          autofocus: true,
          decoration: InputDecoration(
            labelText: 'runtimeWatchedName'.tr(),
            hintText: 'nginx',
          ),
          onSubmitted: (value) => Navigator.of(context).pop(value.trim()),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: Text('commonCancel'.tr()),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(controller.text.trim()),
            child: Text('commonAdd'.tr()),
          ),
        ],
      ),
    );
    if (name == null || name.isEmpty || !mounted) return;
    final session = await _daemonSession();
    if (session == null) {
      if (!mounted) return;
      showStyledSnackBar(
        message: 'runtimeRequiresDaemon'.tr(),
        title: 'runtimeAddWatched'.tr(),
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
      return;
    }
    try {
      await session.addWatchedProcess(name);
      await widget.onRefresh();
    } catch (error) {
      if (mounted) {
        showStyledSnackBar(
          message: '$error',
          title: 'runtimeAddWatchedError'.tr(args: [name]),
          icon: Symbols.error,
          accentColor: Theme.of(context).colorScheme.error,
        );
      }
    }
  }

  Future<void> _removeWatchedProcess(String name) async {
    final session = await _daemonSession();
    if (session == null) {
      if (!mounted) return;
      showStyledSnackBar(
        message: 'runtimeRequiresDaemon'.tr(),
        title: 'runtimeRemoveWatched'.tr(),
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
      return;
    }
    try {
      await session.removeWatchedProcess(name);
      await widget.onRefresh();
    } catch (error) {
      if (mounted) {
        showStyledSnackBar(
          message: '$error',
          title: 'runtimeRemoveWatchedError'.tr(args: [name]),
          icon: Symbols.error,
          accentColor: Theme.of(context).colorScheme.error,
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.connected) {
      return _RuntimeEmptyPanel(
        icon: Symbols.link_off,
        message: widget.connectionError ?? 'detailConnectToCollect'.tr(),
        actionLabel: 'detailConnectForMetrics'.tr(),
        actionIcon: Symbols.link,
        onAction: widget.onConnect,
        filledAction: true,
      );
    }
    final configs =
        ref.watch(runtimeWatchConfigsProvider(widget.server.id)).value ??
        const <RuntimeWatchConfig>[];
    final detectedOnly = ref.watch(runtimeDetectedOnlyProvider);
    final enabledByKind = <RuntimeKind, bool>{
      for (final kind in RuntimeKind.values) kind: true,
    };
    final pinnedNames = <String>{};
    final pinnedPids = <int>{};
    for (final config in configs) {
      final kind = runtimeKindFromWire(config.runtime);
      if (kind != null) enabledByKind[kind] = config.enabled;
      if (!config.pinned) continue;
      if (config.runtime.startsWith('pid:')) {
        final pid = int.tryParse(config.runtime.substring(4));
        if (pid != null) pinnedPids.add(pid);
      } else {
        pinnedNames.add(config.runtime);
      }
    }
    final enabledKinds = RuntimeKind.values
        .where((kind) => enabledByKind[kind] ?? true)
        .toList();
    // The toggle row only lists runtimes detected in the snapshot; until the
    // first snapshot arrives every runtime is offered so nothing disappears
    // transiently.
    final hasSnapshotData =
        widget.snapshot.hasValue && widget.snapshot.value!.groups.isNotEmpty;
    final toggleKinds = hasSnapshotData
        ? [
            for (final kind in RuntimeKind.values)
              if (widget.snapshot.value!.groups.any(
                (group) => group.kind == kind && group.available,
              ))
                kind,
          ]
        : RuntimeKind.values;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 8, 0),
          child: Row(
            children: [
              Expanded(
                child: Wrap(
                  spacing: 8,
                  runSpacing: 4,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    for (final kind in toggleKinds)
                      FilterChip(
                        avatar: Icon(runtimeIdentity(kind).icon, size: 16),
                        label: Text(runtimeIdentity(kind).label),
                        visualDensity: VisualDensity.compact,
                        selected: enabledByKind[kind] ?? true,
                        onSelected: (value) => _setRuntimeEnabled(kind, value),
                      ),
                  ],
                ),
              ),
              IconButton(
                tooltip: 'runtimeRefresh'.tr(),
                onPressed: widget.onRefresh,
                icon: const Icon(Symbols.refresh),
              ),
            ],
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 0),
          child: Row(
            children: [
              if (widget.dataSource != null)
                _DataSourceBanner(source: widget.dataSource!),
              const Spacer(),
              FilterChip(
                label: Text('runtimeDetectedOnly'.tr()),
                visualDensity: VisualDensity.compact,
                selected: detectedOnly,
                onSelected: (value) => ref
                    .read(runtimeDetectedOnlyProvider.notifier)
                    .setDetectedOnly(value),
              ),
            ],
          ),
        ),
        Expanded(
          child: widget.snapshot.when(
            loading: () => const Center(child: CircularProgressIndicator()),
            error: (error, _) => _RuntimeEmptyPanel(
              icon: Symbols.error_outline,
              message: 'detailCouldNotRetrieveRuntimes'.tr(args: ['$error']),
              actionLabel: 'commonRetry'.tr(),
              onAction: widget.onRefresh,
            ),
            data: (snapshot) {
              final byKind = {
                for (final group in snapshot.groups) group.kind: group,
              };
              final cards = [
                for (final kind in enabledKinds)
                  if (byKind[kind] != null &&
                      (!detectedOnly || byKind[kind]!.available))
                    _RuntimeCard(
                      group: byKind[kind]!,
                      pinned: pinnedNames.contains(kind.name),
                      onTogglePin: (pinned) => _setPinned(kind.name, pinned),
                      pinnedPids: pinnedPids,
                      onTogglePidPin: (pid, pinned) =>
                          _setPinned('pid:$pid', pinned),
                      onRefresh: widget.onRefresh,
                    ),
              ];
              return SingleChildScrollView(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (cards.isNotEmpty)
                      Wrap(
                        spacing: 12,
                        runSpacing: 12,
                        children: [
                          for (final card in cards)
                            SizedBox(width: 440, child: card),
                        ],
                      )
                    else
                      _RuntimeEmptyPanel(
                        icon: Symbols.code_blocks,
                        message: 'runtimeNoDetectedRuntimes'.tr(),
                        actionLabel: 'commonRefresh'.tr(),
                        onAction: widget.onRefresh,
                      ),
                    const SizedBox(height: 16),
                    _WatchedSection(
                      watched: snapshot.watched,
                      pinnedNames: pinnedNames,
                      pinnedPids: pinnedPids,
                      detectedOnly: detectedOnly,
                      onAdd: _addWatchedProcess,
                      onRemove: _removeWatchedProcess,
                      onTogglePin: _setPinned,
                      onTogglePidPin: (pid, pinned) =>
                          _setPinned('pid:$pid', pinned),
                      fetchHistory: _fetchHistory,
                    ),
                  ],
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}

/// Display identity for a runtime kind: human label + icon.
({String label, IconData icon}) runtimeIdentity(RuntimeKind kind) =>
    switch (kind) {
      RuntimeKind.java => (label: 'Java', icon: Symbols.coffee),
      RuntimeKind.dotnet => (label: '.NET', icon: Symbols.deployed_code),
      RuntimeKind.python => (label: 'Python', icon: Symbols.code),
      RuntimeKind.node => (label: 'Node.js', icon: Symbols.javascript),
      RuntimeKind.deno => (label: 'Deno', icon: Symbols.code_blocks),
      RuntimeKind.go => (label: 'Go', icon: Symbols.directions_run),
      RuntimeKind.ruby => (label: 'Ruby', icon: Symbols.diamond),
      RuntimeKind.php => (label: 'PHP', icon: Symbols.data_object),
    };

/// Small badge showing which channel produced the data.
class _DataSourceBanner extends StatelessWidget {
  const _DataSourceBanner({required this.source});

  final RuntimeDataSource source;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final daemon = source == RuntimeDataSource.daemon;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(
          daemon ? Symbols.dns : Symbols.terminal,
          size: 14,
          color: scheme.onSurfaceVariant,
        ),
        const SizedBox(width: 4),
        Text(
          daemon ? 'runtimeSourceDaemon'.tr() : 'runtimeSourceSsh'.tr(),
          style: theme.textTheme.labelSmall?.copyWith(
            color: scheme.onSurfaceVariant,
          ),
        ),
      ],
    );
  }
}

/// One runtime's card: availability state, summary tiles, per-process rows and
/// (java only) JDK badge + JVM rows.
class _RuntimeCard extends StatelessWidget {
  const _RuntimeCard({
    required this.group,
    required this.pinned,
    required this.onTogglePin,
    required this.pinnedPids,
    required this.onTogglePidPin,
    required this.onRefresh,
  });

  final RuntimeGroup group;
  final bool pinned;
  final ValueChanged<bool> onTogglePin;
  final Set<int> pinnedPids;
  final void Function(int pid, bool pinned) onTogglePidPin;
  final Future<void> Function() onRefresh;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final identity = runtimeIdentity(group.kind);
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        border: Border.all(color: scheme.outlineVariant),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _RuntimeCardHeader(
              icon: identity.icon,
              title: identity.label,
              available: group.available,
              pinned: pinned,
              onTogglePin: onTogglePin,
            ),
            const SizedBox(height: 10),
            _RuntimeSummaryTiles(processes: group.processes),
            const SizedBox(height: 10),
            if (!group.available)
              _RuntimeUnavailable(error: group.error, hasProcesses: false)
            else ...[
              const _ProcessHeaderRow(),
              const SizedBox(height: 4),
              for (final process in group.processes)
                _RuntimeProcessRow(
                  process: process,
                  pinned: pinnedPids.contains(process.pid),
                  onTogglePin: (value) => onTogglePidPin(process.pid, value),
                ),
            ],
            if (group.java != null) ...[
              const SizedBox(height: 12),
              _JavaSection(java: group.java!, onRefresh: onRefresh),
            ],
          ],
        ),
      ),
    );
  }
}

/// Card header: icon + title, optional pin toggle and trailing actions, and
/// the availability indicator.
class _RuntimeCardHeader extends StatelessWidget {
  const _RuntimeCardHeader({
    required this.icon,
    required this.title,
    required this.available,
    this.pinned = false,
    this.onTogglePin,
    this.trailing,
  });

  final IconData icon;
  final String title;
  final bool available;
  final bool pinned;
  final ValueChanged<bool>? onTogglePin;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Row(
      children: [
        Icon(icon, size: 20, color: scheme.primary),
        const SizedBox(width: 8),
        Expanded(child: Text(title, style: theme.textTheme.titleSmall)),
        if (trailing != null) ...[trailing!, const SizedBox(width: 4)],
        if (onTogglePin != null)
          IconButton(
            tooltip: pinned ? 'runtimeUnpin'.tr() : 'runtimePin'.tr(),
            onPressed: () => onTogglePin!(!pinned),
            iconSize: 18,
            visualDensity: VisualDensity.compact,
            icon: Icon(
              Symbols.push_pin,
              color: pinned ? scheme.primary : scheme.onSurfaceVariant,
            ),
          ),
        if (available)
          Icon(Symbols.check_circle, size: 18, color: scheme.primary)
        else
          Icon(
            Symbols.remove_circle_outline,
            size: 18,
            color: scheme.onSurfaceVariant,
          ),
      ],
    );
  }
}

/// Summary row: process count, Σcpu%, ΣRSS, Σthreads.
class _RuntimeSummaryTiles extends StatelessWidget {
  const _RuntimeSummaryTiles({required this.processes});

  final List<RuntimeProcessInfo> processes;

  @override
  Widget build(BuildContext context) {
    final cpuTotal = processes.fold<double>(
      0,
      (sum, process) => sum + process.cpuPercent,
    );
    final rssTotal = processes.fold<int>(
      0,
      (sum, process) => sum + process.rssKb,
    );
    var threadTotal = 0;
    var threadCount = 0;
    for (final process in processes) {
      if (process.threads != null) {
        threadTotal += process.threads!;
        threadCount++;
      }
    }
    return Row(
      children: [
        Expanded(
          child: _RuntimeStatTile(
            label: 'runtimeProcessCount',
            value: '${processes.length}',
          ),
        ),
        const SizedBox(width: 8),
        Expanded(
          child: _RuntimeStatTile(
            label: 'runtimeCpuTotal',
            value: '${cpuTotal.toStringAsFixed(1)}%',
          ),
        ),
        const SizedBox(width: 8),
        Expanded(
          child: _RuntimeStatTile(
            label: 'runtimeRssTotal',
            value: _formatKb(rssTotal),
          ),
        ),
        const SizedBox(width: 8),
        Expanded(
          child: _RuntimeStatTile(
            label: 'runtimeThreads',
            value: threadCount == 0 ? '—' : '$threadTotal',
          ),
        ),
      ],
    );
  }
}

class _RuntimeUnavailable extends StatelessWidget {
  const _RuntimeUnavailable({required this.error, required this.hasProcesses});

  final String? error;
  final bool hasProcesses;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Icon(Symbols.info, size: 16, color: scheme.onSurfaceVariant),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                hasProcesses
                    ? 'runtimeUnavailable'.tr()
                    : 'runtimeNotDetected'.tr(),
                style: theme.textTheme.labelMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          ],
        ),
        if (error != null) ...[
          const SizedBox(height: 2),
          Text(
            error!,
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ],
    );
  }
}

/// Fixed trailing slot width reserved for per-process pin buttons.
const _processPinSlotWidth = 28.0;

class _ProcessHeaderRow extends StatelessWidget {
  const _ProcessHeaderRow();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final style = theme.textTheme.labelSmall?.copyWith(
      color: theme.colorScheme.onSurfaceVariant,
    );
    return Row(
      children: [
        SizedBox(width: 56, child: Text('detailPid'.tr(), style: style)),
        Expanded(child: Text('detailCommand'.tr(), style: style)),
        SizedBox(
          width: 64,
          child: Text(
            'detailCpu'.tr(),
            textAlign: TextAlign.right,
            style: style,
          ),
        ),
        SizedBox(
          width: 72,
          child: Text(
            'detailRss'.tr(),
            textAlign: TextAlign.right,
            style: style,
          ),
        ),
        SizedBox(
          width: 56,
          child: Text(
            'runtimeThreads'.tr(),
            textAlign: TextAlign.right,
            style: style,
          ),
        ),
        const SizedBox(width: _processPinSlotWidth),
      ],
    );
  }
}

class _RuntimeProcessRow extends StatelessWidget {
  const _RuntimeProcessRow({
    required this.process,
    this.pinned = false,
    this.onTogglePin,
  });

  final RuntimeProcessInfo process;
  final bool pinned;
  final ValueChanged<bool>? onTogglePin;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final style = theme.textTheme.labelMedium?.copyWith(
      fontFeatures: const [FontFeature.tabularFigures()],
    );
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        children: [
          SizedBox(width: 56, child: Text('${process.pid}', style: style)),
          Expanded(
            child: Text(
              process.command,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: style,
            ),
          ),
          SizedBox(
            width: 64,
            child: Text(
              '${process.cpuPercent.toStringAsFixed(1)}%',
              textAlign: TextAlign.right,
              style: style,
            ),
          ),
          SizedBox(
            width: 72,
            child: Text(
              _formatKb(process.rssKb),
              textAlign: TextAlign.right,
              style: style,
            ),
          ),
          SizedBox(
            width: 56,
            child: Text(
              process.threads?.toString() ?? '—',
              textAlign: TextAlign.right,
              style: style,
            ),
          ),
          SizedBox(
            width: _processPinSlotWidth,
            child: onTogglePin == null
                ? null
                : IconButton(
                    tooltip: pinned
                        ? 'runtimeUnpin'.tr()
                        : 'runtimePinProcess'.tr(),
                    onPressed: () => onTogglePin!(!pinned),
                    iconSize: 15,
                    padding: EdgeInsets.zero,
                    visualDensity: VisualDensity.compact,
                    icon: Icon(
                      Symbols.push_pin,
                      size: 15,
                      color: pinned ? scheme.primary : scheme.onSurfaceVariant,
                    ),
                  ),
          ),
        ],
      ),
    );
  }
}

/// Daemon-side watched-process section: one card per watched name with
/// add/remove controls and usage history. Only the MaidCafe channel provides
/// these.
class _WatchedSection extends StatelessWidget {
  const _WatchedSection({
    required this.watched,
    required this.pinnedNames,
    required this.pinnedPids,
    required this.detectedOnly,
    required this.onAdd,
    required this.onRemove,
    required this.onTogglePin,
    required this.onTogglePidPin,
    required this.fetchHistory,
  });

  final List<WatchedProcessGroup> watched;
  final Set<String> pinnedNames;
  final Set<int> pinnedPids;
  final bool detectedOnly;
  final Future<void> Function() onAdd;
  final Future<void> Function(String name) onRemove;
  final Future<void> Function(String name, bool pinned) onTogglePin;
  final void Function(int pid, bool pinned) onTogglePidPin;
  final Future<List<ProcessHistorySample>> Function(String name) fetchHistory;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final visible = [
      for (final group in watched)
        if (!detectedOnly || group.available) group,
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Icon(Symbols.track_changes, size: 18, color: scheme.primary),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                'runtimeWatchedProcesses'.tr(),
                style: theme.textTheme.titleSmall,
              ),
            ),
            IconButton(
              tooltip: 'runtimeAddWatched'.tr(),
              onPressed: onAdd,
              icon: const Icon(Symbols.add, size: 18),
              visualDensity: VisualDensity.compact,
            ),
          ],
        ),
        if (visible.isEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Text(
              'runtimeWatchedHint'.tr(),
              style: theme.textTheme.labelSmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          )
        else
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: [
              for (final group in visible)
                SizedBox(
                  width: 440,
                  child: _WatchedCard(
                    group: group,
                    pinned: pinnedNames.contains(group.name),
                    pinnedPids: pinnedPids,
                    onRemove: () => onRemove(group.name),
                    onTogglePin: (pinned) => onTogglePin(group.name, pinned),
                    onTogglePidPin: onTogglePidPin,
                    fetchHistory: fetchHistory,
                  ),
                ),
            ],
          ),
      ],
    );
  }
}

class _WatchedCard extends StatefulWidget {
  const _WatchedCard({
    required this.group,
    required this.pinned,
    required this.pinnedPids,
    required this.onRemove,
    required this.onTogglePin,
    required this.onTogglePidPin,
    required this.fetchHistory,
  });

  final WatchedProcessGroup group;
  final bool pinned;
  final Set<int> pinnedPids;
  final Future<void> Function() onRemove;
  final ValueChanged<bool> onTogglePin;
  final void Function(int pid, bool pinned) onTogglePidPin;
  final Future<List<ProcessHistorySample>> Function(String name) fetchHistory;

  @override
  State<_WatchedCard> createState() => _WatchedCardState();
}

class _WatchedCardState extends State<_WatchedCard> {
  var _showHistory = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final group = widget.group;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        border: Border.all(color: scheme.outlineVariant),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _RuntimeCardHeader(
              icon: Symbols.visibility,
              title: group.name,
              available: group.available,
              pinned: widget.pinned,
              onTogglePin: widget.onTogglePin,
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  IconButton(
                    tooltip: 'runtimeHistory'.tr(),
                    onPressed: () =>
                        setState(() => _showHistory = !_showHistory),
                    iconSize: 18,
                    visualDensity: VisualDensity.compact,
                    icon: Icon(
                      Symbols.show_chart,
                      color: _showHistory
                          ? scheme.primary
                          : scheme.onSurfaceVariant,
                    ),
                  ),
                  IconButton(
                    tooltip: 'runtimeRemoveWatched'.tr(),
                    onPressed: widget.onRemove,
                    iconSize: 18,
                    visualDensity: VisualDensity.compact,
                    icon: Icon(
                      Symbols.delete_outline,
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 10),
            _RuntimeSummaryTiles(processes: group.processes),
            const SizedBox(height: 10),
            if (!group.available)
              _RuntimeUnavailable(error: group.error, hasProcesses: false)
            else ...[
              const _ProcessHeaderRow(),
              const SizedBox(height: 4),
              for (final process in group.processes)
                _RuntimeProcessRow(
                  process: process,
                  pinned: widget.pinnedPids.contains(process.pid),
                  onTogglePin: (value) =>
                      widget.onTogglePidPin(process.pid, value),
                ),
            ],
            if (_showHistory) ...[
              const SizedBox(height: 10),
              _WatchedHistory(
                name: group.name,
                fetchHistory: widget.fetchHistory,
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// Usage history sparklines (CPU% and RSS) for a watched process, fetched
/// from the daemon's process-history API on mount.
class _WatchedHistory extends StatefulWidget {
  const _WatchedHistory({required this.name, required this.fetchHistory});

  final String name;
  final Future<List<ProcessHistorySample>> Function(String name) fetchHistory;

  @override
  State<_WatchedHistory> createState() => _WatchedHistoryState();
}

class _WatchedHistoryState extends State<_WatchedHistory>
    with TabVisibilityAware<_WatchedHistory> {
  static const _refreshInterval = Duration(seconds: 15);

  late Future<List<ProcessHistorySample>> _future;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    _future = widget.fetchHistory(widget.name);
    // The daemon records a sample every runtimesInterval; refresh the
    // sparklines while the section stays expanded so the charts are live.
    _timer = Timer.periodic(_refreshInterval, (_) {
      if (!mounted || !tabVisible) return;
      setState(() => _future = widget.fetchHistory(widget.name));
    });
  }

  @override
  void onTabVisibilityChanged(bool visible) {
    // The sparklines were frozen while the tab was hidden; refetch at once.
    if (visible && mounted) {
      setState(() => _future = widget.fetchHistory(widget.name));
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return FutureBuilder<List<ProcessHistorySample>>(
      future: _future,
      builder: (context, snapshot) {
        if (snapshot.connectionState != ConnectionState.done) {
          return const Center(
            child: Padding(
              padding: EdgeInsets.all(8),
              child: SizedBox(
                width: 18,
                height: 18,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            ),
          );
        }
        final samples = snapshot.data ?? const <ProcessHistorySample>[];
        if (snapshot.hasError || samples.isEmpty) {
          return Text(
            snapshot.hasError
                ? 'runtimeHistoryError'.tr()
                : 'runtimeHistoryEmpty'.tr(),
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          );
        }
        final cpuValues = [for (final sample in samples) sample.cpuPercent];
        final rssValues = [
          for (final sample in samples) sample.rssKb.toDouble(),
        ];
        final last = samples.last;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _HistoryLine(
              label: 'runtimeCpuTotal',
              value: '${last.cpuPercent.toStringAsFixed(1)}%',
              values: cpuValues,
              color: scheme.primary,
            ),
            const SizedBox(height: 8),
            _HistoryLine(
              label: 'runtimeRssTotal',
              value: _formatKb(last.rssKb),
              values: rssValues,
              color: scheme.tertiary,
            ),
          ],
        );
      },
    );
  }
}

class _HistoryLine extends StatelessWidget {
  const _HistoryLine({
    required this.label,
    required this.value,
    required this.values,
    required this.color,
  });

  final String label;
  final String value;
  final List<double> values;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Text(
              label.tr(),
              style: theme.textTheme.labelSmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            const Spacer(),
            Text(
              value,
              style: theme.textTheme.labelSmall?.copyWith(
                color: scheme.onSurface,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ],
        ),
        const SizedBox(height: 2),
        SizedBox(
          height: 28,
          child: CustomPaint(
            size: const Size(double.infinity, 28),
            painter: _SparklinePainter(values: values, color: color),
          ),
        ),
      ],
    );
  }
}

class _SparklinePainter extends CustomPainter {
  _SparklinePainter({required this.values, required this.color});

  final List<double> values;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (values.length < 2 || size.width <= 0) return;
    final min = values.reduce((a, b) => a < b ? a : b);
    final max = values.reduce((a, b) => a > b ? a : b);
    final range = max - min;
    final path = Path();
    for (var i = 0; i < values.length; i++) {
      final x = size.width * i / (values.length - 1);
      final normalized = range == 0 ? 0.5 : (values[i] - min) / range;
      final y = size.height - 2 - normalized * (size.height - 4);
      if (i == 0) {
        path.moveTo(x, y);
      } else {
        path.lineTo(x, y);
      }
    }
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5
      ..strokeCap = StrokeCap.round;
    canvas.drawPath(path, paint);
    // Last-point dot.
    final lastX = size.width;
    final lastValue = values.last;
    final lastNormalized = range == 0 ? 0.5 : (lastValue - min) / range;
    final lastY = size.height - 2 - lastNormalized * (size.height - 4);
    canvas.drawCircle(Offset(lastX, lastY), 2.5, Paint()..color = color);
  }

  @override
  bool shouldRepaint(_SparklinePainter oldDelegate) =>
      oldDelegate.values != values || oldDelegate.color != color;
}

/// JDK badge plus per-JVM rows (pid, main class, old-gen %, YGC/FGC, GCT).
class _JavaSection extends StatelessWidget {
  const _JavaSection({required this.java, required this.onRefresh});

  final JavaRuntimeInfo java;
  final Future<void> Function() onRefresh;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Icon(
              java.jdkAvailable ? Symbols.verified : Symbols.error_outline,
              size: 16,
              color: java.jdkAvailable
                  ? scheme.primary
                  : scheme.onSurfaceVariant,
            ),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                java.jdkAvailable
                    ? 'runtimeJdkAvailable'.tr()
                    : 'runtimeJdkUnavailable'.tr(),
                style: theme.textTheme.labelMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
            if (java.jdkError != null)
              Tooltip(
                message: java.jdkError!,
                child: Icon(
                  Symbols.info,
                  size: 16,
                  color: scheme.onSurfaceVariant,
                ),
              ),
          ],
        ),
        if (!java.jdkAvailable && java.jdkError != null) ...[
          const SizedBox(height: 2),
          Text(
            java.jdkError!,
            style: theme.textTheme.labelSmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
        if (java.jvms.isNotEmpty) ...[
          const SizedBox(height: 10),
          Row(
            children: [
              SizedBox(
                width: 56,
                child: Text(
                  'detailPid'.tr(),
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
              Expanded(
                child: Text(
                  'runtimeJvmMainClass'.tr(),
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          for (final jvm in java.jvms) _JvmRow(jvm: jvm),
        ],
      ],
    );
  }
}

class _JvmRow extends StatelessWidget {
  const _JvmRow({required this.jvm});

  final JavaJvmInfo jvm;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHighest.withValues(alpha: 0.35),
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              SizedBox(
                width: 56,
                child: Text(
                  '${jvm.pid}',
                  style: theme.textTheme.labelMedium?.copyWith(
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
              ),
              Expanded(
                child: Text(
                  jvm.mainClass?.isNotEmpty == true ? jvm.mainClass! : '—',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelMedium,
                ),
              ),
              if (jvm.error != null)
                Tooltip(
                  message: jvm.error!,
                  child: Icon(
                    Symbols.error_outline,
                    size: 16,
                    color: scheme.error,
                  ),
                ),
            ],
          ),
          if (jvm.error != null) ...[
            const SizedBox(height: 4),
            Text(
              jvm.error!,
              style: theme.textTheme.labelSmall?.copyWith(color: scheme.error),
            ),
          ] else if (jvm.oldPercent != null) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: _RuntimeStatTile(
                    compact: true,
                    label: 'runtimeOldGen',
                    value: '${jvm.oldPercent!.toStringAsFixed(1)}%',
                    progress: (jvm.oldPercent! / 100).clamp(0.0, 1.0),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: _RuntimeStatTile(
                    compact: true,
                    label: 'runtimeGcCount',
                    value: '${jvm.ygc ?? 0} / ${jvm.fgc ?? 0}',
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: _RuntimeStatTile(
                    compact: true,
                    label: 'runtimeGcTime',
                    value: jvm.gctSeconds == null
                        ? '—'
                        : '${jvm.gctSeconds!.toStringAsFixed(2)}s',
                  ),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

/// Tile layout copied from `servers_page.dart` `_StatTile` (private there).
class _RuntimeStatTile extends StatelessWidget {
  const _RuntimeStatTile({
    required this.label,
    required this.value,
    this.compact = false,
    this.progress,
  });

  final String label;
  final String value;
  final bool compact;
  final double? progress;

  @override
  Widget build(BuildContext context) {
    final colorScheme = Theme.of(context).colorScheme;
    final textTheme = Theme.of(context).textTheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: colorScheme.surfaceContainerHighest.withValues(alpha: 0.7),
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Padding(
        padding: EdgeInsets.fromLTRB(
          compact ? 8 : 10,
          compact ? 7 : 10,
          compact ? 8 : 10,
          compact ? 7 : 10,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              label.tr(),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: textTheme.labelSmall?.copyWith(
                color: colorScheme.onSurfaceVariant,
              ),
            ),
            SizedBox(height: compact ? 2 : 4),
            Text(
              value,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: (compact ? textTheme.titleSmall : textTheme.titleMedium)
                  ?.copyWith(
                    color: colorScheme.onSurface,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
            ),
            if (progress != null) ...[
              SizedBox(height: compact ? 4 : 8),
              ClipRRect(
                borderRadius: BorderRadius.circular(MaidKitRadius.pill),
                child: LinearProgressIndicator(
                  value: progress,
                  minHeight: 4,
                  backgroundColor: colorScheme.onSurface.withValues(
                    alpha: 0.08,
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// Connection/empty/error placeholder, mirroring the page's empty state.
class _RuntimeEmptyPanel extends StatelessWidget {
  const _RuntimeEmptyPanel({
    required this.icon,
    required this.message,
    this.actionLabel,
    this.onAction,
    this.actionIcon,
    this.filledAction = false,
  });

  final IconData icon;
  final String message;
  final String? actionLabel;
  final Future<void> Function()? onAction;
  final IconData? actionIcon;
  final bool filledAction;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final content = Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(icon, size: 32, color: scheme.onSurfaceVariant),
        const SizedBox(height: 12),
        Text(
          message,
          textAlign: TextAlign.center,
          style: theme.textTheme.bodyMedium?.copyWith(
            color: scheme.onSurfaceVariant,
          ),
        ),
        if (actionLabel != null && onAction != null) ...[
          const SizedBox(height: 16),
          if (filledAction)
            FilledButton.icon(
              onPressed: onAction,
              icon: Icon(actionIcon ?? Symbols.refresh),
              label: Text(actionLabel!),
            )
          else
            OutlinedButton(onPressed: onAction, child: Text(actionLabel!)),
        ],
      ],
    );
    return Center(
      child: Padding(padding: const EdgeInsets.all(24), child: content),
    );
  }
}

String _formatKb(int value) {
  const kbPerGb = 1024 * 1024;
  return value >= kbPerGb
      ? '${(value / kbPerGb).toStringAsFixed(1)} GB'
      : '${(value / 1024).toStringAsFixed(0)} MB';
}
