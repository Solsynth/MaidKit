import 'dart:async';
import 'dart:collection';

import 'package:easy_localization/easy_localization.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:maid_kit/routing/app_router.dart';
import 'package:maid_kit/shared/presentation/window_chrome.dart';
import 'package:maid_kit/theme.dart';

enum TaskProgressStatus {
  queued,
  inProgress,
  paused,
  completed,
  failed,
  canceled,
}

class AppTaskProgress {
  const AppTaskProgress({
    required this.id,
    required this.title,
    required this.totalBytes,
    required this.transferredBytes,
    required this.speedBytesPerSecond,
    required this.canPause,
    required this.canCancel,
    required this.status,
  });

  final String id;
  final String title;
  final int? totalBytes;
  final int transferredBytes;
  final double? speedBytesPerSecond;
  final bool canPause;
  final bool canCancel;
  final TaskProgressStatus status;

  bool get isActive =>
      status == TaskProgressStatus.queued ||
      status == TaskProgressStatus.inProgress ||
      status == TaskProgressStatus.paused;

  bool get isQueued => status == TaskProgressStatus.queued;

  bool get isPaused => status == TaskProgressStatus.paused;

  double? get progress => totalBytes == null
      ? null
      : (transferredBytes / totalBytes!).clamp(0, 1).toDouble();

  Duration? get eta {
    final total = totalBytes;
    final speed = speedBytesPerSecond;
    if (total == null || speed == null || speed <= 0) return null;
    final remaining = total - transferredBytes;
    if (remaining <= 0) return Duration.zero;
    return Duration(seconds: (remaining / speed).ceil());
  }

  AppTaskProgress copyWith({
    TaskProgressStatus? status,
    int? transferredBytes,
    double? speedBytesPerSecond,
    bool? canPause,
    bool? canCancel,
  }) => AppTaskProgress(
    id: id,
    title: title,
    totalBytes: totalBytes,
    transferredBytes: transferredBytes ?? this.transferredBytes,
    speedBytesPerSecond: speedBytesPerSecond ?? this.speedBytesPerSecond,
    canPause: canPause ?? this.canPause,
    canCancel: canCancel ?? this.canCancel,
    status: status ?? this.status,
  );
}

final taskProgressProvider =
    NotifierProvider<TaskProgressNotifier, List<AppTaskProgress>>(
      TaskProgressNotifier.new,
    );

/// A task the user started that must run one at a time — a file transfer, an
/// archive write, a deploy step. The notifier owns the queue, the progress
/// sampling and the pause/cancel plumbing; the caller only supplies the work.
///
/// [action] reports bytes as it goes and must call [TaskControl.waitIfPaused]
/// where it can block, so pausing a task stops it at the next chunk instead of
/// after the whole file.
class AppTaskRequest {
  const AppTaskRequest({
    required this.title,
    required this.action,
    this.totalBytes,
  });

  final String title;

  /// Total size in bytes, or null when the work has no known size (a recursive
  /// directory, a stream) — the bar then shows an indeterminate sweep.
  final int? totalBytes;

  final Future<void> Function(TaskControl control, TaskProgressReport report)
  action;
}

/// Bytes transferred so far for the running task.
typedef TaskProgressReport = void Function(int transferredBytes);

/// Cooperative pause/cancel handle handed to a running [AppTaskRequest].
///
/// A transfer can only stop where it checks: [waitIfPaused] suspends the action
/// until the user resumes, [throwIfCancelled] aborts it so the queue can clean
/// up the half-written destination.
///
/// Checking is not enough on its own: an action parked on I/O that never
/// returns — an SFTP reply the server stopped answering — never reaches a
/// checkpoint. [cancelled] is for exactly that case. It completes the moment
/// the user cancels, so work that can be aborted from the outside (closing the
/// transport, racing a read against a timer) can do so, and the queue stops
/// waiting.
class TaskControl {
  var _isPaused = false;
  var _isCancelled = false;
  Completer<void>? _resumeCompleter;
  final _cancelled = Completer<void>();
  final _pauseListeners = <void Function(bool isPaused)>[];

  bool get isPaused => _isPaused;

  bool get isCancelled => _isCancelled;

  /// Completes once [cancel] is called. Never completes for a task that is not
  /// cancelled, so a caller can race it against work that may not return.
  Future<void> get cancelled => _cancelled.future;

  void addPauseListener(void Function(bool isPaused) listener) {
    _pauseListeners.add(listener);
  }

  void removePauseListener(void Function(bool isPaused) listener) {
    _pauseListeners.remove(listener);
  }

  void _notifyPauseListeners(bool paused) {
    for (final listener in List<void Function(bool)>.of(_pauseListeners)) {
      listener(paused);
    }
  }

  void pause() {
    if (_isCancelled || _isPaused) return;
    _isPaused = true;
    _resumeCompleter = Completer<void>();
    _notifyPauseListeners(true);
  }

  void resume() {
    if (!_isPaused) return;
    _isPaused = false;
    final completer = _resumeCompleter;
    _resumeCompleter = null;
    if (completer != null && !completer.isCompleted) completer.complete();
    _notifyPauseListeners(false);
  }

  void cancel() {
    if (_isCancelled) return;
    _isCancelled = true;
    resume();
    if (!_cancelled.isCompleted) _cancelled.complete();
  }

  Future<void> waitIfPaused() async {
    throwIfCancelled();
    final completer = _resumeCompleter;
    if (_isPaused && completer != null) await completer.future;
    throwIfCancelled();
  }

  void throwIfCancelled() {
    if (_isCancelled) throw const TaskCancelled();
  }
}

/// Thrown inside a running task once the user cancelled it.
class TaskCancelled implements Exception {
  const TaskCancelled();
}

/// Thrown inside a running task when the work decided to do nothing — a user
/// skipping a conflicting destination, for instance. The task settles as
/// complete without running its success callback, because nothing succeeded.
class TaskSkipped implements Exception {
  const TaskSkipped();
}

class TaskProgressNotifier extends Notifier<List<AppTaskProgress>> {
  final _handlers = <String, _TaskControlHandlers>{};
  final _samples = <String, _TaskProgressSample>{};
  final _pendingRemovalTimers = <String, Timer>{};
  final _queue = Queue<_QueuedTask>();
  var _isDraining = false;

  @override
  List<AppTaskProgress> build() {
    ref.onDispose(() {
      for (final task in _queue) {
        task.control.cancel();
      }
      _queue.clear();
      // A task that is already running owns its own loop; cancelling its
      // control makes it throw at its next checkpoint.
      for (final handler in _handlers.values.toList()) {
        handler.onCancel?.call();
      }
    });
    return const [];
  }

  /// Queues [request] and returns the id its progress is reported under.
  ///
  /// Tasks run strictly one at a time: a second file dropped while the first
  /// transfers sits in the queue with [TaskProgressStatus.queued] until the
  /// running one settles.
  String run(
    AppTaskRequest request, {
    bool pauseable = true,
    FutureOr<void> Function()? onSuccess,
    FutureOr<void> Function()? onComplete,
    FutureOr<void> Function()? onFinish,
    void Function(Object error)? onError,
  }) {
    final control = TaskControl();
    final id = 'task-${DateTime.now().microsecondsSinceEpoch}';
    _handlers[id] = _TaskControlHandlers(
      onPause: control.pause,
      onResume: control.resume,
      onCancel: control.cancel,
    );
    _publish([
      ..._current,
      AppTaskProgress(
        id: id,
        title: request.title,
        totalBytes: request.totalBytes,
        transferredBytes: 0,
        speedBytesPerSecond: null,
        // A queued task cannot be paused: nothing is running to hold. It gains
        // the control when the queue starts it.
        canPause: false,
        canCancel: true,
        status: TaskProgressStatus.queued,
      ),
    ]);
    _queue.add(
      _QueuedTask(
        id: id,
        request: request,
        control: control,
        pauseable: pauseable,
        onSuccess: onSuccess,
        onComplete: onComplete,
        onFinish: onFinish,
        onError: onError,
      ),
    );
    _drain();
    return id;
  }

  void _drain() {
    if (_isDraining) return;
    _isDraining = true;
    // Starting in a microtask lets [run] return its id before the task begins,
    // so a caller that keys its own bookkeeping on that id (a file browser
    // marking itself busy) is registered first — even for work that would
    // otherwise settle synchronously and finish before the caller saw the id.
    unawaited(Future.microtask(_runQueue));
  }

  Future<void> _runQueue() async {
    try {
      while (_queue.isNotEmpty) {
        final task = _queue.removeFirst();
        if (task.control.isCancelled) {
          // Cancelled while queued: it never ran, so `_execute` never settles
          // it or calls its finish hook. Do both here.
          _finish(task.id, TaskProgressStatus.canceled);
          await task.onFinish?.call();
          continue;
        }
        await _execute(task);
      }
    } finally {
      _isDraining = false;
      if (_queue.isNotEmpty) _drain();
    }
  }

  Future<void> _execute(_QueuedTask task) async {
    final id = task.id;
    _startRunning(
      id,
      onPause: task.control.pause,
      onResume: task.control.resume,
      onCancel: task.control.cancel,
      canPause: task.pauseable,
    );
    Timer? flushTimer;
    var pendingBytes = 0;
    var hasPendingProgress = false;
    var lastFlushAt = DateTime.fromMillisecondsSinceEpoch(0);

    void flush() {
      flushTimer?.cancel();
      flushTimer = null;
      if (!hasPendingProgress) return;
      hasPendingProgress = false;
      lastFlushAt = DateTime.now();
      _update(id, pendingBytes);
    }

    // A 64 KB chunk makes an SFTP copy emit hundreds of updates a second;
    // rebuilding the task list that often would repaint the bar per chunk.
    void report(int transferredBytes) {
      pendingBytes = transferredBytes;
      hasPendingProgress = true;
      final elapsed = DateTime.now().difference(lastFlushAt);
      if (elapsed >= const Duration(milliseconds: 250)) {
        flush();
        return;
      }
      flushTimer ??= Timer(const Duration(milliseconds: 250) - elapsed, flush);
    }

    final work = Future<void>.sync(
      () => task.request.action(task.control, report),
    );
    try {
      // The action only unwinds where it checks [TaskControl], so work parked
      // on a reply that never arrives would hold the queue's single slot for
      // the rest of the session — every later transfer sits queued behind one
      // the user already cancelled. Cancelling settles the task here instead.
      // The abandoned action is left to unwind on its own once its transport
      // is closed; `Future.any` has already attached a handler to it, so
      // whatever it throws afterwards is dropped rather than escaping.
      await Future.any<void>([work, task.control.cancelled]);
      task.control.throwIfCancelled();
      flush();
      await task.onSuccess?.call();
      await task.onComplete?.call();
      _complete(id);
    } on TaskSkipped {
      // Nothing ran: settle quietly, without the success callback.
      flush();
      _complete(id);
    } on TaskCancelled {
      flush();
      cancel(id);
    } catch (error) {
      flush();
      _fail(id);
      task.onError?.call(error);
    } finally {
      flushTimer?.cancel();
      await task.onFinish?.call();
    }
  }

  void _startRunning(
    String id, {
    FutureOr<void> Function()? onPause,
    FutureOr<void> Function()? onResume,
    FutureOr<void> Function()? onCancel,
    bool canPause = true,
  }) {
    _handlers[id] = _TaskControlHandlers(
      onPause: onPause,
      onResume: onResume,
      onCancel: onCancel,
    );
    _samples[id] = _TaskProgressSample(
      bytes:
          _current
              .where((task) => task.id == id)
              .firstOrNull
              ?.transferredBytes ??
          0,
      timestamp: DateTime.now(),
    );
    _publish(
      _current.map((task) {
        if (task.id != id || !task.isActive) return task;
        return task.copyWith(
          status: TaskProgressStatus.inProgress,
          canPause: canPause && onPause != null && onResume != null,
          canCancel: onCancel != null,
        );
      }).toList(),
    );
  }

  void _update(String id, int transferredBytes) {
    final now = DateTime.now();
    final previous = _samples[id];
    var speed = previous == null
        ? null
        : _speed(previous, transferredBytes, now);
    _samples[id] = _TaskProgressSample(bytes: transferredBytes, timestamp: now);
    _publish(
      _current.map((task) {
        if (task.id != id || !task.isActive) return task;
        speed ??= task.speedBytesPerSecond;
        return task.copyWith(
          transferredBytes: transferredBytes,
          speedBytesPerSecond: speed,
        );
      }).toList(),
    );
  }

  Future<void> pause(String id) async {
    final handler = _handlers[id]?.onPause;
    if (handler == null) return;
    _publish(
      _current.map((task) {
        if (task.id != id || !task.isActive) return task;
        return task.copyWith(status: TaskProgressStatus.paused);
      }).toList(),
    );
    await handler();
  }

  Future<void> resume(String id) async {
    final handler = _handlers[id]?.onResume;
    if (handler == null) return;
    await handler();
    _samples[id] = _TaskProgressSample(
      bytes:
          _current
              .where((task) => task.id == id)
              .firstOrNull
              ?.transferredBytes ??
          0,
      timestamp: DateTime.now(),
    );
    _publish(
      _current.map((task) {
        if (task.id != id || task.status != TaskProgressStatus.paused) {
          return task;
        }
        return task.copyWith(status: TaskProgressStatus.inProgress);
      }).toList(),
    );
  }

  /// Cancels a queued or running task. A queued one never starts; a running one
  /// aborts at its next checkpoint, then settles as cancelled.
  Future<void> cancel(String id) async {
    final handler = _handlers[id]?.onCancel;
    handler?.call();
    _finish(id, TaskProgressStatus.canceled);
  }

  void _complete(String id) => _finish(id, TaskProgressStatus.completed);

  void _fail(String id) => _finish(id, TaskProgressStatus.failed);

  void _finish(String id, TaskProgressStatus status) {
    final task = _current.where((task) => task.id == id).firstOrNull;
    if (task == null ||
        task.status == TaskProgressStatus.completed ||
        task.status == TaskProgressStatus.failed ||
        task.status == TaskProgressStatus.canceled) {
      return;
    }
    _handlers.remove(id);
    _samples.remove(id);
    _pendingRemovalTimers.remove(id)?.cancel();
    _publish(
      _current.map((task) {
        if (task.id != id) return task;
        return task.copyWith(
          status: status,
          transferredBytes: status == TaskProgressStatus.completed
              ? (task.totalBytes ?? task.transferredBytes)
              : task.transferredBytes,
          canPause: false,
          canCancel: false,
        );
      }).toList(),
    );
    _pendingRemovalTimers[id] = Timer(const Duration(seconds: 3), () {
      _pendingRemovalTimers.remove(id);
      if (!ref.mounted) return;
      _publish(_current.where((task) => task.id != id).toList());
    });
  }

  double? _speed(
    _TaskProgressSample previous,
    int transferredBytes,
    DateTime now,
  ) {
    final elapsedMs = now.difference(previous.timestamp).inMilliseconds;
    final delta = transferredBytes - previous.bytes;
    if (elapsedMs <= 0 || delta <= 0) return null;
    return delta * 1000 / elapsedMs;
  }

  /// Publishes a task list unless the provider is already disposed.
  ///
  /// Work that outlives the container — a transfer that is mid-copy when the
  /// app shuts down — still tries to settle, and writing `state` then throws.
  /// The committed task list, or an empty one once the provider is disposed.
  List<AppTaskProgress> get _current => ref.mounted ? state : const [];

  /// Publishes a task list unless the provider is already disposed.
  void _publish(List<AppTaskProgress> next) {
    if (ref.mounted) state = next;
  }
}

class _QueuedTask {
  const _QueuedTask({
    required this.id,
    required this.request,
    required this.control,
    required this.pauseable,
    this.onSuccess,
    this.onComplete,
    this.onFinish,
    this.onError,
  });

  final String id;
  final AppTaskRequest request;
  final TaskControl control;
  final bool pauseable;
  final FutureOr<void> Function()? onSuccess;
  final FutureOr<void> Function()? onFinish;
  final FutureOr<void> Function()? onComplete;
  final void Function(Object error)? onError;
}

class _TaskControlHandlers {
  const _TaskControlHandlers({this.onPause, this.onResume, this.onCancel});

  final FutureOr<void> Function()? onPause;
  final FutureOr<void> Function()? onResume;
  final FutureOr<void> Function()? onCancel;
}

class _TaskProgressSample {
  const _TaskProgressSample({required this.bytes, required this.timestamp});

  final int bytes;
  final DateTime timestamp;
}

/// The capsule's own height: the 36px status ring plus the 6px padding that
/// wraps it.
const double _taskPillHeight = 48;

/// Clear space the capsule keeps from the window's bottom edge, so it never
/// sits flush against it.
const double _taskOverlayBottomMargin = 16;

/// Height of the lane the task pill floats in, above the system bottom inset.
const double taskOverlayHeight = _taskPillHeight + _taskOverlayBottomMargin * 2;

/// Floating Live-Activity-style task progress overlay.
///
/// Sits in a bottom-anchored lane inside a [Stack] so appearing/disappearing
/// never resizes the workspace or terminals behind it. The centered capsule
/// rises from the bottom edge as a progress ring, unfolds its title, speed and
/// controls beside that ring once landed, and retracts back into the ring as
/// the lane closes.
class TaskProgressOverlay extends ConsumerStatefulWidget {
  const TaskProgressOverlay({super.key});

  @override
  ConsumerState<TaskProgressOverlay> createState() =>
      _TaskProgressOverlayState();
}

class _TaskProgressOverlayState extends ConsumerState<TaskProgressOverlay>
    with SingleTickerProviderStateMixin {
  static const Duration _laneDuration = Duration(milliseconds: 320);

  late final AnimationController _lane = AnimationController(
    vsync: this,
    duration: _laneDuration,
    reverseDuration: const Duration(milliseconds: 260),
  );
  late final CurvedAnimation _laneCurve = CurvedAnimation(
    parent: _lane,
    curve: Curves.easeOutCubic,
    reverseCurve: Curves.easeInCubic,
  );

  AppTaskProgress? _retainedPrimary;
  int _retainedOtherCount = 0;

  @override
  void dispose() {
    _lane.dispose();
    _laneCurve.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final tasks = ref.watch(taskProgressProvider);
    final activeTasks = tasks.where((task) => task.isActive).toList();
    final visibleTasks = activeTasks.isEmpty ? tasks : activeTasks;
    final primaryTask = visibleTasks.isEmpty
        ? null
        : visibleTasks.where((task) => !task.isQueued).firstOrNull ??
              visibleTasks.first;
    final isVisible = primaryTask != null;
    if (isVisible) {
      _retainedPrimary = primaryTask;
      _retainedOtherCount = visibleTasks.length - 1;
    }

    final shownTask = primaryTask ?? _retainedPrimary;
    final otherCount = isVisible
        ? visibleTasks.length - 1
        : _retainedOtherCount;
    final laneHeight = taskOverlayHeight + MediaQuery.paddingOf(context).bottom;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final isDesktop = ref.watch(desktopWindowProvider);

    if (!reduceMotion) {
      if (isVisible) {
        if (!_lane.isAnimating && !_lane.isCompleted) _lane.forward();
      } else if (!_lane.isDismissed) {
        _lane.reverse();
      }
    }

    final shut = reduceMotion ? !isVisible : _lane.isDismissed;
    if (!isVisible && shut) return const SizedBox.shrink();
    if (shownTask == null) return const SizedBox.shrink();

    return AnimatedBuilder(
      animation: _laneCurve,
      builder: (context, child) {
        final t = reduceMotion ? (isVisible ? 1.0 : 0.0) : _laneCurve.value;
        return SizedBox(
          height: laneHeight * t,
          child: ClipRect(
            child: OverflowBox(
              alignment: Alignment.bottomCenter,
              minHeight: laneHeight,
              maxHeight: laneHeight,
              child: Opacity(opacity: t, child: child),
            ),
          ),
        );
      },
      child: SizedBox(
        height: laneHeight,
        child: _TaskOverlayPillHost(
          task: shownTask,
          otherCount: otherCount,
          isVisible: isVisible,
          isDesktop: isDesktop,
        ),
      ),
    );
  }
}

class _TaskOverlayPillHost extends StatefulWidget {
  const _TaskOverlayPillHost({
    required this.task,
    required this.otherCount,
    required this.isVisible,
    required this.isDesktop,
  });

  final AppTaskProgress task;
  final int otherCount;
  final bool isVisible;
  final bool isDesktop;

  @override
  State<_TaskOverlayPillHost> createState() => _TaskOverlayPillHostState();
}

class _TaskOverlayPillHostState extends State<_TaskOverlayPillHost>
    with SingleTickerProviderStateMixin {
  static const Duration _unfoldDelay = Duration(milliseconds: 200);
  static const Duration _unfoldDuration = Duration(milliseconds: 300);
  static const Duration _retractDuration = Duration(milliseconds: 160);

  late final AnimationController _unfold = AnimationController(
    vsync: this,
    duration: _unfoldDuration,
    reverseDuration: _retractDuration,
  );
  late final CurvedAnimation _unfoldCurve = CurvedAnimation(
    parent: _unfold,
    curve: Curves.easeOutCubic,
    reverseCurve: Curves.easeInCubic,
  );
  Timer? _unfoldTimer;
  var _initialized = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    _unfold.duration = reduceMotion ? Duration.zero : _unfoldDuration;
    _unfold.reverseDuration = reduceMotion ? Duration.zero : _retractDuration;
    if (!_initialized) {
      _initialized = true;
      if (reduceMotion) {
        _unfold.value = widget.isVisible ? 1.0 : 0.0;
      } else if (widget.isVisible) {
        _scheduleUnfold();
      }
    }
  }

  @override
  void didUpdateWidget(covariant _TaskOverlayPillHost oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.isVisible == oldWidget.isVisible) return;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    if (reduceMotion) {
      _unfoldTimer?.cancel();
      _unfold.value = widget.isVisible ? 1.0 : 0.0;
      return;
    }
    if (widget.isVisible) {
      _scheduleUnfold();
    } else {
      _unfoldTimer?.cancel();
      _unfold.reverse();
    }
  }

  void _scheduleUnfold() {
    _unfoldTimer?.cancel();
    _unfoldTimer = Timer(_unfoldDelay, () {
      if (!mounted) return;
      if (_unfold.status == AnimationStatus.dismissed) {
        _unfold.forward();
      }
    });
  }

  @override
  void dispose() {
    _unfoldTimer?.cancel();
    _unfold.dispose();
    _unfoldCurve.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Align(
      alignment: Alignment.bottomCenter,
      child: Padding(
        padding: EdgeInsets.only(
          bottom:
              _taskOverlayBottomMargin + MediaQuery.paddingOf(context).bottom,
        ),
        child: _TaskOverlayPill(
          task: widget.task,
          otherCount: widget.otherCount,
          unfold: _unfoldCurve,
          isDesktop: widget.isDesktop,
        ),
      ),
    );
  }
}

/// Slides a pill's payload out of its leading progress ring so the capsule
/// unfolds horizontally after landing and retracts into the bare ring on exit.
class _UnfoldReveal extends StatelessWidget {
  const _UnfoldReveal({
    required this.animation,
    required this.child,
    this.inset = 0,
  });

  final Animation<double> animation;
  final Widget child;
  final double inset;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: animation,
      builder: (context, child) {
        final t = animation.value.clamp(0.0, 1.0);
        return ClipRect(
          child: Align(
            alignment: Alignment.centerLeft,
            widthFactor: t,
            heightFactor: 1,
            child: Opacity(opacity: t, child: child),
          ),
        );
      },
      child: Padding(
        padding: EdgeInsets.only(left: inset),
        child: child,
      ),
    );
  }
}

class _TaskOverlayPill extends StatelessWidget {
  const _TaskOverlayPill({
    required this.task,
    required this.otherCount,
    required this.unfold,
    required this.isDesktop,
  });

  final AppTaskProgress task;
  final int otherCount;
  final Animation<double> unfold;
  final bool isDesktop;

  static const double _ringSize = 36;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colorScheme = theme.colorScheme;
    final label = _taskLabel(task);
    final subtitle = _pillSubtitle(task, otherCount);
    final statusColor = _taskColor(task, colorScheme);
    final progress = task.progress;
    final ringProgress = _ringProgress(task);
    final fill = Color.alphaBlend(
      statusColor.withValues(
        alpha: theme.brightness == Brightness.dark ? 0.20 : 0.12,
      ),
      colorScheme.surfaceContainerHigh,
    );

    return Material(
      color: fill,
      elevation: 4,
      shadowColor: colorScheme.shadow.withValues(alpha: 0.22),
      surfaceTintColor: Colors.transparent,
      shape: const StadiumBorder(),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () => _showTaskProgressSheet(context),
        customBorder: const StadiumBorder(),
        child: Padding(
          padding: const EdgeInsets.all(6),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              _TaskRing(
                task: task,
                progress: ringProgress,
                color: statusColor,
                size: _ringSize,
              ),
              _UnfoldReveal(
                animation: unfold,
                inset: 10,
                child: Padding(
                  padding: const EdgeInsets.only(right: 8),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      ConstrainedBox(
                        constraints: BoxConstraints(
                          maxWidth: isDesktop ? 260 : 190,
                        ),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              label,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.labelLarge?.copyWith(
                                fontWeight: FontWeight.w700,
                                color: colorScheme.onSurface,
                              ),
                            ),
                            Text(
                              subtitle,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.labelSmall?.copyWith(
                                color: colorScheme.onSurfaceVariant,
                              ),
                            ),
                          ],
                        ),
                      ),
                      if (progress != null) ...[
                        const SizedBox(width: 10),
                        Text(
                          '${(progress * 100).round()}%',
                          style: theme.textTheme.labelLarge?.copyWith(
                            color: statusColor,
                            fontWeight: FontWeight.w800,
                            fontFeatures: const [FontFeature.tabularFigures()],
                          ),
                        ),
                      ],
                      _TaskProgressActions(task: task),
                      const SizedBox(width: 2),
                      Icon(
                        Symbols.expand_less_rounded,
                        size: 18,
                        color: colorScheme.onSurfaceVariant,
                      ),
                    ],
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Progress ring with the status glyph centered in its hole.
class _TaskRing extends StatelessWidget {
  const _TaskRing({
    required this.task,
    required this.progress,
    required this.color,
    required this.size,
  });

  final AppTaskProgress task;
  final double? progress;
  final Color color;
  final double size;

  @override
  Widget build(BuildContext context) {
    final progress = this.progress;
    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        alignment: Alignment.center,
        children: [
          SizedBox.expand(
            child: progress == null
                ? CircularProgressIndicator(
                    strokeWidth: 3,
                    valueColor: AlwaysStoppedAnimation<Color>(color),
                  )
                : TweenAnimationBuilder<double>(
                    tween: Tween<double>(begin: 0, end: progress),
                    duration: const Duration(milliseconds: 260),
                    curve: Curves.easeOutCubic,
                    builder: (context, value, _) {
                      return CircularProgressIndicator(
                        value: value,
                        strokeWidth: 3,
                        strokeCap: StrokeCap.round,
                        valueColor: AlwaysStoppedAnimation<Color>(color),
                      );
                    },
                  ),
          ),
          Icon(_taskIcon(task), size: size * 0.5, color: color),
        ],
      ),
    );
  }
}

class _TaskProgressActions extends ConsumerWidget {
  const _TaskProgressActions({required this.task});

  final AppTaskProgress task;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (!task.isActive) return const SizedBox.shrink();
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (task.canPause) ...[
          const SizedBox(width: 4),
          IconButton(
            visualDensity: VisualDensity.compact,
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints.tightFor(width: 28, height: 28),
            tooltip: task.isPaused
                ? 'taskProgressResume'.tr()
                : 'taskProgressPause'.tr(),
            iconSize: 18,
            onPressed: () {
              final notifier = ref.read(taskProgressProvider.notifier);
              if (task.isPaused) {
                unawaited(notifier.resume(task.id));
              } else {
                unawaited(notifier.pause(task.id));
              }
            },
            icon: Icon(task.isPaused ? Symbols.play_arrow : Symbols.pause),
          ),
        ],
        if (task.canCancel) ...[
          const SizedBox(width: 2),
          IconButton(
            visualDensity: VisualDensity.compact,
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints.tightFor(width: 28, height: 28),
            tooltip: 'taskProgressCancel'.tr(),
            iconSize: 18,
            onPressed: () {
              unawaited(
                ref.read(taskProgressProvider.notifier).cancel(task.id),
              );
            },
            icon: const Icon(Symbols.close),
          ),
        ],
      ],
    );
  }
}

class _TaskProgressSheet extends ConsumerWidget {
  const _TaskProgressSheet();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tasks = ref.watch(taskProgressProvider);
    final activeCount = tasks.where((task) => task.isActive).length;
    final title = activeCount == 0
        ? 'taskProgressTransfers'.tr()
        : 'taskProgressTransfersCount'.tr(args: ['$activeCount']);
    final colorScheme = Theme.of(context).colorScheme;

    return SheetScaffold(
      titleText: title,
      heightFactor: 0.56,
      child: tasks.isEmpty
          ? Center(
              child: Text(
                'taskProgressNoTransfers'.tr(),
                style: Theme.of(context).textTheme.bodyMedium
                    ?.copyWith(color: colorScheme.onSurfaceVariant),
              ),
            )
          : ListView.separated(
              padding: const EdgeInsets.fromLTRB(12, 8, 12, 20),
              itemCount: tasks.length,
              separatorBuilder: (_, _) =>
                  const SizedBox(height: MaidKitSpace.xs),
              itemBuilder: (context, index) => _TaskProgressListTile(
                key: ValueKey(tasks[index].id),
                task: tasks[index],
              ),
            ),
    );
  }
}

class _TaskProgressListTile extends StatelessWidget {
  const _TaskProgressListTile({super.key, required this.task});

  final AppTaskProgress task;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colorScheme = theme.colorScheme;
    final progress = task.progress;
    final details = _transferDetails(task, includeFinished: true);
    final color = _taskColor(task, colorScheme);

    return Material(
      color: colorScheme.surfaceContainerLow,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
        side: BorderSide(
          color: colorScheme.outlineVariant.withValues(alpha: 0.5),
        ),
      ),
      clipBehavior: Clip.antiAlias,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                _TaskRing(
                  task: task,
                  progress: _ringProgress(task),
                  color: color,
                  size: 34,
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        task.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        details == null
                            ? _taskStatusText(task)
                            : '${_taskStatusText(task)} · $details',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontFamily: details != null
                              ? MaidKitFonts.mono
                              : null,
                          color: colorScheme.onSurfaceVariant,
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
                _TaskProgressActions(task: task),
              ],
            ),
            if (progress != null) ...[
              const SizedBox(height: 10),
              LinearProgressIndicator(
                value: progress,
                minHeight: 3,
                color: color,
                backgroundColor: colorScheme.surfaceContainerHighest,
              ),
            ] else if (task.status == TaskProgressStatus.inProgress) ...[
              const SizedBox(height: 10),
              LinearProgressIndicator(
                minHeight: 3,
                color: color,
                backgroundColor: colorScheme.surfaceContainerHighest,
              ),
            ],
          ],
        ),
      ),
    );
  }
}

void _showTaskProgressSheet(BuildContext context) {
  // TaskProgressOverlay lives in MaidKitWindowScaffold (outside the router
  // Navigator), so prefer the app navigator key when available.
  final navigatorContext =
      maidKitNavigatorKey.currentContext ??
      (Navigator.maybeOf(context) != null ? context : null);
  if (navigatorContext == null) return;

  showModalBottomSheet<void>(
    context: navigatorContext,
    showDragHandle: false,
    useSafeArea: true,
    isScrollControlled: true,
    builder: (_) => const _TaskProgressSheet(),
  );
}

double? _ringProgress(AppTaskProgress task) {
  return switch (task.status) {
    TaskProgressStatus.completed => 1.0,
    TaskProgressStatus.failed ||
    TaskProgressStatus.canceled => task.progress ?? 1.0,
    TaskProgressStatus.queued => 0.0,
    TaskProgressStatus.inProgress || TaskProgressStatus.paused => task.progress,
  };
}

String _pillSubtitle(AppTaskProgress task, int otherCount) {
  final details = _transferDetails(task);
  final base = details ?? _taskStatusText(task);
  if (otherCount <= 0) return base;
  return '$base · +$otherCount';
}

String _taskLabel(AppTaskProgress task) {
  return switch (task.status) {
    TaskProgressStatus.queued => 'taskProgressQueued'.tr(args: [task.title]),
    TaskProgressStatus.inProgress => task.title,
    TaskProgressStatus.paused => 'taskProgressPaused'.tr(args: [task.title]),
    TaskProgressStatus.completed => 'taskProgressComplete'.tr(
      args: [task.title],
    ),
    TaskProgressStatus.failed => 'taskProgressFailed'.tr(args: [task.title]),
    TaskProgressStatus.canceled => 'taskProgressCanceled'.tr(
      args: [task.title],
    ),
  };
}

String _taskStatusText(AppTaskProgress task) {
  return switch (task.status) {
    TaskProgressStatus.queued => 'taskProgressStatusQueued'.tr(),
    TaskProgressStatus.inProgress => 'taskProgressStatusRunning'.tr(),
    TaskProgressStatus.paused => 'taskProgressStatusPaused'.tr(),
    TaskProgressStatus.completed => 'taskProgressStatusCompleted'.tr(),
    TaskProgressStatus.failed => 'taskProgressStatusFailed'.tr(),
    TaskProgressStatus.canceled => 'taskProgressStatusCanceled'.tr(),
  };
}

Color _taskColor(AppTaskProgress task, ColorScheme colorScheme) {
  return switch (task.status) {
    TaskProgressStatus.queued => colorScheme.secondary,
    TaskProgressStatus.inProgress => colorScheme.primary,
    TaskProgressStatus.paused => colorScheme.tertiary,
    TaskProgressStatus.completed => Colors.green,
    TaskProgressStatus.failed => colorScheme.error,
    TaskProgressStatus.canceled => colorScheme.onSurfaceVariant,
  };
}

IconData _taskIcon(AppTaskProgress task) {
  return switch (task.status) {
    TaskProgressStatus.queued => Symbols.schedule_rounded,
    TaskProgressStatus.inProgress => Symbols.sync_rounded,
    TaskProgressStatus.paused => Symbols.pause_rounded,
    TaskProgressStatus.completed => Symbols.check_rounded,
    TaskProgressStatus.failed => Symbols.error_rounded,
    TaskProgressStatus.canceled => Symbols.cancel_rounded,
  };
}

String? _transferDetails(AppTaskProgress task, {bool includeFinished = false}) {
  if (!task.isActive && !includeFinished) return null;
  final showLiveDetails = task.isActive && !task.isPaused && !task.isQueued;
  final speed = task.speedBytesPerSecond == null
      ? null
      : _formatBytes(task.speedBytesPerSecond!.round());
  final eta = task.eta == null ? null : _formatDuration(task.eta!);
  final size = task.totalBytes == null
      ? _formatBytes(task.transferredBytes)
      : '${_formatBytes(task.transferredBytes)} / ${_formatBytes(task.totalBytes!)}';
  final parts = [
    size,
    if (speed != null && showLiveDetails) '$speed/s',
    if (eta != null && showLiveDetails) 'ETA $eta',
  ];
  return parts.join(' · ');
}

String _formatBytes(int bytes) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  var value = bytes.toDouble();
  var unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  final precision = value >= 10 || unit == 0 ? 0 : 1;
  return '${value.toStringAsFixed(precision)} ${units[unit]}';
}

String _formatDuration(Duration duration) {
  if (duration.inSeconds <= 0) return 'now';
  final hours = duration.inHours;
  final minutes = duration.inMinutes.remainder(60);
  final seconds = duration.inSeconds.remainder(60);
  if (hours > 0) return '${hours}h ${minutes}m';
  if (minutes > 0) return '${minutes}m ${seconds}s';
  return '${seconds}s';
}
